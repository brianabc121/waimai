package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 二手闲置第三批 (docs/SECONDHAND_JOBS_DESIGN.md §6.3, §6.5, §6.6, §6.7):
// stores that say they are a public place to meet, suggested on the card to
// meet; the two sides of a sale reviewing each other; the model filling a
// listing in from its first picture; and those who want a listing hearing
// it got cheaper.

// ---- 见面点 (§6.5) ----

// meetSpotKm: how far from a listing a store is suggested as a place to meet.
const meetSpotKm = 5

// MeetSpot is a store that is a place to meet, near a listing.
type MeetSpot struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Address string  `json:"address"`
	Slug    string  `json:"slug"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Km      float64 `json:"km,omitempty"`
}

var errMeetSpotPlace = Err(http.StatusConflict, "MEET_SPOT_NO_PLACE", "set where the store is on the map first")

// SetMeetSpot is the store's switch "做二手交易见面点": off by default, and
// only for a store that is on the map.
func (a *App) SetMeetSpot(ctx context.Context, branchID, actorID int64, on bool) error {
	var placed bool
	if err := a.DB.QueryRow(ctx, `SELECT lat IS NOT NULL AND lng IS NOT NULL FROM branches WHERE id=$1 AND deleted_at IS NULL`, branchID).Scan(&placed); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	if on && !placed {
		return errMeetSpotPlace
	}
	// 见面点 is a feature (docs/MERCHANT_FEATURES_DESIGN.md F30)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		return a.switchFeature(ctx, tx, branchID, "meet_spot", on, actorID, "owner")
	})
}

// meetSpotsNear are the open stores that are a place to meet within km of a
// point, nearest first.
func meetSpotsNear(ctx context.Context, q Querier, at LatLng, km float64, limit int) ([]MeetSpot, error) {
	d := km/111.0 + 0.01
	dl := d / math.Max(math.Cos(at[0]*math.Pi/180), 0.1)
	rows, err := q.Query(ctx, `SELECT b.id, b.name, b.address, b.slug, b.lat, b.lng FROM branches b
		JOIN merchants m ON m.id = b.merchant_id AND m.status <> 'suspended'
		-- 见面点 was off by default: only a store that turned it on has it (feature_on)
		JOIN branch_features f ON f.branch_id = b.id AND f.feature = 'meet_spot' AND f.enabled
		WHERE b.deleted_at IS NULL AND b.opened_at IS NOT NULL
		  AND b.lat BETWEEN $1 AND $2 AND b.lng BETWEEN $3 AND $4`, at[0]-d, at[0]+d, at[1]-dl, at[1]+dl)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (MeetSpot, error) {
		var s MeetSpot
		return s, r.Scan(&s.ID, &s.Name, &s.Address, &s.Slug, &s.Lat, &s.Lng)
	})
	if err != nil {
		return nil, err
	}
	out := []MeetSpot{}
	for _, s := range list {
		m := metresBetween(at, LatLng{s.Lat, s.Lng})
		if m > km*1000 {
			continue
		}
		s.Km = math.Round(m/100) / 10
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Km < out[j].Km })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// listingShownAt is where a conversation's listing is shown (never the real point).
func listingShownAt(ctx context.Context, q Querier, threadID int64) (LatLng, error) {
	var at LatLng
	err := q.QueryRow(ctx, `SELECT l.shown_lat, l.shown_lng FROM market_listings l JOIN deal_threads t ON t.listing_id = l.id WHERE t.id=$1`, threadID).
		Scan(&at[0], &at[1])
	return at, err
}

// MeetSpotsFor are the places to meet suggested on the card to meet of a
// conversation: up to five stores near the listing.
func (a *App) MeetSpotsFor(ctx context.Context, customerID, threadID int64) ([]MeetSpot, error) {
	if _, _, err := saleThread(ctx, a.DB, customerID, threadID, false); err != nil {
		return nil, err
	}
	at, err := listingShownAt(ctx, a.DB, threadID)
	if err != nil {
		return nil, err
	}
	return meetSpotsNear(ctx, a.DB, at, meetSpotKm, 5)
}

// meetSpotFor is the store a card to meet names: one that is a place to
// meet, not far from the listing.
func meetSpotFor(ctx context.Context, q Querier, threadID, spotID int64) (*MeetSpot, error) {
	at, err := listingShownAt(ctx, q, threadID)
	if err != nil {
		return nil, err
	}
	list, err := meetSpotsNear(ctx, q, at, meetSpotKm*2, 50)
	if err != nil {
		return nil, err
	}
	for _, s := range list {
		if s.ID == spotID {
			return &s, nil
		}
	}
	return nil, ErrValidation("this store is not a place to meet near here")
}

// ---- 成交互评 (§6.7) ----

// reviewDays: after the seller says who bought it, the two sides review each other within these days.
const reviewDays = 14

var reviewRatings = []string{"good", "ok", "bad"}

// reviewReasons are what a review is reported for.
var reviewReasons = []string{"untrue", "harass", "privacy", "other"}

var (
	errReviewClosed = Err(http.StatusConflict, "REVIEW_CLOSED", "reviews are for a sale to this buyer, within 14 days")
	errReviewed     = Err(http.StatusConflict, "REVIEWED", "you reviewed this already")
)

// ReviewIn is one side's review of the other.
type ReviewIn struct {
	Rating string `json:"rating"`
	Body   string `json:"body"`
}

// ReviewLine is a review as it is shown.
type ReviewLine struct {
	ID     int64     `json:"id"`
	Rating string    `json:"rating"`
	Body   string    `json:"body"`
	At     time.Time `json:"at"`
	// the listing's title, and who wrote it (on the seller's card)
	Title string    `json:"title,omitempty"`
	From  *PostFace `json:"from,omitempty"`
}

// DealReview is the reviews of a conversation's sale, for one side.
type DealReview struct {
	// Can: this side may still write theirs, until Until
	Can   bool       `json:"can"`
	Until *time.Time `json:"until,omitempty"`
	// Mine: what this side wrote; Theirs: what the other side wrote of them
	Mine   *ReviewLine `json:"mine,omitempty"`
	Theirs *ReviewLine `json:"theirs,omitempty"`
}

// BuyerRecord is what sellers say of a buyer, shown to sellers only (§6.7).
type BuyerRecord struct {
	Bought int `json:"bought"`
	Good   int `json:"good"`
	Ok     int `json:"ok"`
	Bad    int `json:"bad"`
}

// saleOf is the sale a conversation ended in: the listing sold to its buyer,
// and when.
func saleOf(ctx context.Context, q Querier, t *dealThread) (listingID int64, soldAt *time.Time, err error) {
	var phase string
	var soldTo int64
	err = q.QueryRow(ctx, `SELECT l.id, l.phase, coalesce(l.sold_to, 0), l.sold_at FROM market_listings l JOIN deal_threads t ON t.listing_id = l.id WHERE t.id=$1`, t.ID).
		Scan(&listingID, &phase, &soldTo, &soldAt)
	if err != nil {
		return 0, nil, err
	}
	if phase != "sold" || soldTo != t.CustomerID || soldAt == nil {
		return listingID, nil, nil
	}
	return listingID, soldAt, nil
}

// reviewOf reads the reviews of a conversation's sale for one side.
func reviewOf(ctx context.Context, q Querier, t *dealThread, side string) (*DealReview, error) {
	listingID, soldAt, err := saleOf(ctx, q, t)
	if err != nil || soldAt == nil {
		return nil, err
	}
	me, them := t.CustomerID, t.SellerID
	if side == "other" {
		me, them = t.SellerID, t.CustomerID
	}
	out := &DealReview{}
	rows, err := q.Query(ctx, `SELECT id, from_id, rating, body, created_at FROM market_reviews
		WHERE listing_id=$1 AND ((from_id=$2 AND to_id=$3) OR (from_id=$3 AND to_id=$2 AND status='published'))`, listingID, me, them)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r ReviewLine
		var from int64
		if err := rows.Scan(&r.ID, &from, &r.Rating, &r.Body, &r.At); err != nil {
			return nil, err
		}
		if from == me {
			out.Mine = &r
		} else {
			out.Theirs = &r
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	until := soldAt.AddDate(0, 0, reviewDays)
	if out.Mine == nil && until.After(time.Now()) {
		out.Can, out.Until = true, &until
	}
	return out, nil
}

// buyerRecord is what sellers said of a buyer.
func buyerRecord(ctx context.Context, q Querier, buyer int64) (*BuyerRecord, error) {
	r := &BuyerRecord{}
	err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM market_listings WHERE sold_to=$1 AND phase='sold'),
		count(*) FILTER (WHERE rating='good'), count(*) FILTER (WHERE rating='ok'), count(*) FILTER (WHERE rating='bad')
		FROM market_reviews WHERE to_id=$1 AND role='buyer' AND status='published'`, buyer).Scan(&r.Bought, &r.Good, &r.Ok, &r.Bad)
	return r, err
}

// ReviewDeal is one side's review of the other after the sale: once, within
// the days, never deleted by its writer (§6.7).
func (a *App) ReviewDeal(ctx context.Context, customerID, threadID int64, in ReviewIn) (*DealReview, error) {
	in.Body = strings.TrimSpace(in.Body)
	switch {
	case !slices.Contains(reviewRatings, in.Rating):
		return nil, ErrValidation("pick good, ok or bad")
	case utf8.RuneCountInString(in.Body) > 100:
		return nil, ErrValidation("at most 100 characters")
	}
	if in.Body != "" {
		if _, link := dealRisk(in.Body); link {
			return nil, errDealLink
		}
		tc, err := a.checkText(ctx, in.Body, false)
		if err != nil {
			return nil, err
		}
		if tc.Contact != "" {
			return nil, errContact(tc.Contact)
		}
		if tc.Block {
			return nil, errBlocked(tc.BlockRule)
		}
	}
	var out *DealReview
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		p, t, err := saleThread(ctx, tx, customerID, threadID, true)
		if err != nil {
			return err
		}
		side := t.sideOf(p)
		listingID, soldAt, err := saleOf(ctx, tx, t)
		if err != nil {
			return err
		}
		if soldAt == nil || soldAt.AddDate(0, 0, reviewDays).Before(time.Now()) {
			return errReviewClosed
		}
		// the role is what the reviewed one was
		role, to := "seller", t.SellerID
		if side == "other" {
			role, to = "buyer", t.CustomerID
		}
		var id int64
		err = tx.QueryRow(ctx, `INSERT INTO market_reviews (listing_id, thread_id, from_id, to_id, role, rating, body)
			VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (listing_id, from_id) DO NOTHING RETURNING id`,
			listingID, t.ID, customerID, to, role, in.Rating, in.Body).Scan(&id)
		if isNoRows(err) {
			return errReviewed
		}
		if err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: side, Kind: "event", ForSide: otherSide(side),
			Data: map[string]any{"event": "reviewed", "about": id}}); err != nil {
			return err
		}
		out, err = reviewOf(ctx, tx, t, side)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// sellerReviews fills a seller's card: the count of reviews of them as a
// seller, the good ones, and the last three.
func (a *App) sellerReviews(ctx context.Context, s *SellerCard, sellerID int64) error {
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE rating='good') FROM market_reviews
		WHERE to_id=$1 AND role='seller' AND status='published'`, sellerID).Scan(&s.Reviews, &s.Good); err != nil {
		return err
	}
	s.Recent = []ReviewLine{}
	if s.Reviews == 0 {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT r.id, r.rating, r.body, r.created_at, l.title, r.from_id FROM market_reviews r
		JOIN market_listings l ON l.id = r.listing_id
		WHERE r.to_id=$1 AND r.role='seller' AND r.status='published' ORDER BY r.id DESC LIMIT 3`, sellerID)
	if err != nil {
		return err
	}
	var from []int64
	for rows.Next() {
		var r ReviewLine
		var f int64
		if err := rows.Scan(&r.ID, &r.Rating, &r.Body, &r.At, &r.Title, &f); err != nil {
			rows.Close()
			return err
		}
		s.Recent = append(s.Recent, r)
		from = append(from, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	faces, err := customerFaces(ctx, a.DB, from)
	if err != nil {
		return err
	}
	for i := range s.Recent {
		f := faces[from[i]]
		s.Recent[i].From = &f
	}
	return nil
}

// loadReviewTarget is a review as the platform handles it: its writer is
// the one a decision is about; a stop is in the market (§8.6).
func loadReviewTarget(ctx context.Context, q Querier, t *modTarget, forUpdate string) error {
	var rating string
	err := q.QueryRow(ctx, `SELECT status, from_id, rating, body, created_at, listing_id FROM market_reviews WHERE id=$1`+forUpdate, t.ID).
		Scan(&t.Status, &t.CustomerID, &rating, &t.Body, &t.At, &t.PostID)
	if err != nil {
		return err
	}
	t.Author, t.Market = "customer", true
	t.Body = strings.TrimSpace(reviewRatingZh[rating] + " " + t.Body)
	return nil
}

var reviewRatingZh = map[string]string{"good": "好评", "ok": "一般", "bad": "差评"}

// setReviewStatus takes a review down, or puts it back.
func setReviewStatus(ctx context.Context, q Querier, t *modTarget, status string) error {
	s := "published"
	if status == "removed" || status == "deleted" {
		s = "removed"
	}
	_, err := q.Exec(ctx, `UPDATE market_reviews SET status=$2 WHERE id=$1`, t.ID, s)
	t.Status = s
	return err
}

// reviewModContent is a review in the platform's queue.
func (a *App) reviewModContent(ctx context.Context, id int64, out *ModContent) (int64, error) {
	var rating, role, body, title string
	var from, listingID int64
	err := a.DB.QueryRow(ctx, `SELECT r.status, r.rating, r.role, r.body, r.created_at, r.from_id, r.listing_id, l.title
		FROM market_reviews r JOIN market_listings l ON l.id = r.listing_id WHERE r.id=$1`, id).
		Scan(&out.Status, &rating, &role, &body, &out.At, &from, &listingID, &title)
	if isNoRows(err) {
		out.Gone = true
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	who := "买家评价卖家"
	if role == "buyer" {
		who = "卖家评价买家"
	}
	out.Body = strings.TrimSpace(fmt.Sprintf("【%s · %s】%s\n%s", who, reviewRatingZh[rating], title, body))
	out.Link = fmt.Sprintf("/market/%d", listingID)
	return from, nil
}

// ---- 降价提醒 (§6.6) ----

// listingCheaper tells those who want a listing that it got cheaper, or is
// now given away: at most once a day, never the seller, never one blocked
// either way. A message only, no push (§14).
func listingCheaper(ctx context.Context, tx pgx.Tx, id, seller int64, title, currency string, was, now int64, free bool) error {
	var due bool
	if err := tx.QueryRow(ctx, `UPDATE market_listings SET cheaper_at=now() WHERE id=$1 AND (cheaper_at IS NULL OR cheaper_at < now() - interval '1 day')
		RETURNING true`, id).Scan(&due); isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT w.customer_id FROM market_wants w JOIN customers c ON c.id = w.customer_id AND c.closed_at IS NULL
		WHERE w.listing_id=$1 AND w.customer_id <> $2
		  AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = w.customer_id AND k.blocked_id = $2)
			OR (k.customer_id = $2 AND k.blocked_id = w.customer_id))`, id, seller)
	if err != nil {
		return err
	}
	who, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	m := Message{Kind: "market", Link: fmt.Sprintf("/market/%d", id), Body: title, BodyEn: title}
	if free {
		m.Title, m.TitleEn, m.Key = "你想要的闲置改成免费送了", "Something you want is now free", "market.free_now"
		m.Args = map[string]string{"title": title}
	} else {
		w, n := fmtMoney(was, currency), fmtMoney(now, currency)
		m.Title, m.TitleEn, m.Key = "你想要的闲置降价了", "Something you want got cheaper", "market.cheaper"
		m.Body, m.BodyEn = fmt.Sprintf("“%s” %s → %s", title, w, n), fmt.Sprintf("“%s” %s → %s", title, w, n)
		m.Args = map[string]string{"title": title, "was": w, "now": n}
	}
	for _, c := range who {
		if err := tell(ctx, tx, c, m); err != nil {
			return err
		}
	}
	return nil
}

// ---- AI 帮填 (§6.3, Q14) ----

var errFillOff = Err(http.StatusConflict, "AI_FILL_OFF", "filling in from the picture is not set up")
var errFillLimit = Err(http.StatusTooManyRequests, "AI_FILL_LIMIT", "the help of today is used up")

// FillIn is the first picture of a listing.
type FillIn struct {
	Photo string `json:"photo"`
	Lang  string `json:"lang"`
}

// ListingDraft is what the model saw in the picture: a draft to change, never a price.
type ListingDraft struct {
	Category  string `json:"category"`
	Title     string `json:"title"`
	Condition string `json:"condition"`
	Body      string `json:"body"`
}

const marketFillPrompt = `You help someone sell a used thing of their own on a second-hand board of a food ordering app.
Look at the picture and write a draft listing in the language you are told. Answer as JSON only.
category: one of the codes you are given. condition: new, like_new, light, worn or broken, from what you can see; light when unsure.
title: what it is, at most 20 characters for Chinese or Japanese, 30 for other languages, with the brand only if you can read it.
body: 2 to 3 short sentences on what it is and what can be seen of its state, at most 150 characters; do not make up a price, an age, a reason for selling or anything you cannot see.
No phone numbers, WeChat, Telegram, LINE, WhatsApp, links or other ways to reach anyone. If the picture is not a thing to sell, answer with an empty title.`

var fillSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"category":  map[string]any{"type": "string"},
		"title":     map[string]any{"type": "string"},
		"condition": map[string]any{"type": "string", "enum": []string{"new", "like_new", "light", "worn", "broken"}},
		"body":      map[string]any{"type": "string"},
	},
	"required":             []string{"category", "title", "condition", "body"},
	"additionalProperties": false,
}

// marketFillModel is the model that fills in, "" when off: the writing
// help's model, MarketFillDay times a customer a day.
func (a *App) marketFillModel(cr CommunityRules, rules ChannelRules) string {
	m := cr.AIWriteModel
	if rules.MarketFillDay <= 0 || m == "" || (!isStubModel(m) && !a.aiGateway().on()) {
		return ""
	}
	return m
}

// FillListing reads the first picture of a listing and drafts the rest.
// The seller changes it and lists it themselves; nothing goes out here.
func (a *App) FillListing(ctx context.Context, customerID int64, in FillIn) (*ListingDraft, error) {
	m := postPhotoRe.FindStringSubmatch(in.Photo)
	if m == nil {
		return nil, ErrValidation("a picture uploaded here")
	}
	var mine bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_photos WHERE token=$1 AND customer_id=$2)`, m[1], customerID).Scan(&mine); err != nil {
		return nil, err
	}
	if !mine {
		return nil, ErrValidation("a picture uploaded here")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	model := a.marketFillModel(cr, rules)
	if model == "" {
		return nil, errFillOff
	}
	// the picture is read first: one that cannot be read asks nothing and
	// counts nothing (review 58fcf7d M36)
	var data []byte
	if !isStubModel(model) {
		if data = a.postImageBytes(ctx, in.Photo); len(data) == 0 {
			return nil, errAIWriteFailed
		}
	}
	// the day's cap, counted before asking: a call that fails counts too
	var n int
	err = a.DB.QueryRow(ctx, `INSERT INTO market_fills (customer_id, day, n) VALUES ($1, current_date, 1)
		ON CONFLICT (customer_id, day) DO UPDATE SET n = market_fills.n + 1 WHERE market_fills.n < $2 RETURNING n`,
		customerID, rules.MarketFillDay).Scan(&n)
	if isNoRows(err) {
		return nil, errFillLimit
	}
	if err != nil {
		return nil, err
	}
	cats := rules.MarketCategories
	ctx = withAIUse(ctx, AIUse{Feature: "market_fill", ActorKind: "system", RefKind: "customer", RefID: customerID,
		Detail: fmt.Sprintf("customer %d", customerID)})
	if isStubModel(model) {
		// the tests' stand-in: the same draft every time
		a.aiGateway().recordStub(ctx, model, 1200, 60, false)
		d := &ListingDraft{Category: "home", Title: "九成新台灯", Condition: "light", Body: "白色台灯，三档亮度，灯罩没有裂。"}
		if !slices.Contains(cats, d.Category) && len(cats) > 0 {
			d.Category = cats[0]
		}
		return d, nil
	}
	lang := langNames[in.Lang]
	if lang == "" {
		lang = langNames["zh"]
	}
	ask, _ := json.Marshal(map[string]any{"language": lang, "categories": cats})
	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	res, err := a.aiGateway().Call(cctx, aiRequest{Model: model, System: marketFillPrompt,
		Parts:     []aiPart{{Data: data, MediaType: http.DetectContentType(data)}, {Text: string(ask)}},
		MaxTokens: 400, Schema: fillSchema, SchemaName: "listing", Retries: 1, CacheSystem: true})
	if err != nil || res.Stop == "refusal" {
		return nil, errAIWriteFailed
	}
	var d ListingDraft
	if err := json.Unmarshal([]byte(replyJSON(res.Text)), &d); err != nil {
		return nil, errAIWriteFailed
	}
	d.Title = cutText(strings.TrimSpace(d.Title), 30)
	d.Body = cutText(strings.TrimSpace(d.Body), 300)
	if d.Title == "" {
		return nil, Err(http.StatusUnprocessableEntity, "AI_FILL_UNSURE", "could not tell what it is: fill it in yourself")
	}
	if !slices.Contains(cats, d.Category) {
		d.Category = ""
	}
	if !slices.Contains([]string{"new", "like_new", "light", "worn", "broken"}, d.Condition) {
		d.Condition = "light"
	}
	// what the model wrote goes through the same checks when listed; a
	// contact it made up is taken out here
	if c := contactIn(d.Body, false); c != "" {
		d.Body = strings.TrimSpace(strings.ReplaceAll(d.Body, c, ""))
	}
	return &d, nil
}
