package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 买卖会话 (docs/SECONDHAND_JOBS_DESIGN.md §6.4, §8.4): the one place where
// two customers talk, so it is kept narrow. A conversation starts only from
// a listing, by the buyer, with their first message; one per listing and
// buyer. Words, a picture of a detail, and the card to meet; never a link. A
// message that looks like a scam puts a warning under it for the other side;
// an account that looks like a scammer waits for the platform before it
// starts another conversation. The conversations themselves are deals.go's.

var (
	errDealPaused = Err(http.StatusForbidden, "DEAL_PAUSED", "starting conversations waits for the platform to look at your account")
	errNotListing = Err(http.StatusNotFound, "DEAL_NOT_FOUND", "no such conversation")
)

// dealRiskDays: the risk of an account counts what it wrote in these days (§8.4).
const (
	dealRiskMoneyThreads = 5
	dealRiskBlockedBy    = 2
)

// StartedDeal is the conversation a buyer's first message opened.
type StartedDeal struct {
	ID int64 `json:"id"`
	SentDeal
}

// StartListingDeal opens the conversation of a listing with the buyer's first
// message, or writes in the one they have (§6.4). Anyone signed in can ask;
// the counts of a day, the platform's decisions and the country's rules hold.
func (a *App) StartListingDeal(ctx context.Context, customerID, listingID int64, in DealIn) (*StartedDeal, error) {
	tags, err := a.dealText(ctx, &in)
	if err != nil {
		return nil, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &StartedDeal{SentDeal: SentDeal{Tips: []string{}}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var seller int64
		var status, phase, country string
		var plazaID *int64
		var current bool
		err := tx.QueryRow(ctx, `SELECT customer_id, status, phase, country_code, plaza_id, expires_at > now() FROM market_listings WHERE id=$1 FOR NO KEY UPDATE`,
			listingID).Scan(&seller, &status, &phase, &country, &plazaID, &current)
		if isNoRows(err) {
			return errListingNotFound
		}
		if err != nil {
			return err
		}
		if seller == customerID {
			return ErrValidation("this is your own listing")
		}
		var threadID int64
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT id FROM deal_threads WHERE listing_id=$1 AND customer_id=$2), 0)`, listingID, customerID).
			Scan(&threadID); err != nil {
			return err
		}
		p := DealParty{CustomerID: customerID}
		isNew := threadID == 0
		if isNew {
			if err := a.mayStartDeal(ctx, tx, rules, cr, customerID, seller, status, phase, country, plazaID, current); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO deal_threads (kind, listing_id, customer_id, seller_id, delete_at)
				VALUES ('listing', $1, $2, $3, now() + make_interval(days => $4)) RETURNING id`, listingID, customerID, seller, rules.DealKeepDays).Scan(&threadID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE market_listings SET deals = deals + 1 WHERE id=$1`, listingID); err != nil {
				return err
			}
		}
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		out.ID = threadID
		m := dealMsg{Kind: "text", Body: in.Body, Lang: in.Lang, Client: in.ClientID}
		if isNew {
			m.AlertKey = "new_deal"
		}
		return a.sendDealIn(ctx, tx, rules, p, t, m, tags, &out.SentDeal)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// mayStartDeal checks a buyer may open a conversation now (§6.4, §8.4, §9, §11).
func (a *App) mayStartDeal(ctx context.Context, tx pgx.Tx, rules ChannelRules, cr CommunityRules, customerID, seller int64,
	status, phase, country string, plazaID *int64, current bool) error {
	switch {
	case status == "removed" || status == "deleted":
		return errListingNotFound
	case status != "published" || (phase != "selling" && phase != "reserved") || !current:
		return errListingEnded
	case cr.Paused:
		return errCommunityPaused
	}
	var blocked bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
		customerID, seller).Scan(&blocked); err != nil {
		return err
	}
	if blocked {
		return errListingNotFound
	}
	c, err := a.channelCountry(ctx, country)
	if err != nil {
		return err
	}
	switch c.Market {
	case "off":
		return errMarketOff
	case "view":
		return errMarketView
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('market:' || $1::bigint::text))`, customerID); err != nil {
		return err
	}
	w, err := a.marketWriter(ctx, tx, customerID)
	if err != nil {
		return err
	}
	switch {
	case w.off:
		return errCommunityOff
	case w.offUntil != nil:
		return errMarketStopped(*w.offUntil)
	case c.LocalPhone && !phoneIn(w.phone, c.Code):
		return errMarketPhone("+" + dialCodes[c.Code])
	}
	if plazaID != nil {
		place, err := loadPlaza(ctx, tx, *plazaID)
		if err != nil && err != errPlazaNotFound {
			return err
		}
		if place != nil && place.State() == "readonly" {
			return errPlazaReadonly(place.Name)
		}
	}
	paused, err := dealPaused(ctx, tx, customerID)
	if err != nil {
		return err
	}
	if paused {
		return errDealPaused
	}
	limit := rules.DealsDay.of(w.level(cr))
	if !w.hasOrder {
		limit = min(limit, rules.DealsDayNoOrder)
	}
	var today int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM deal_threads WHERE customer_id=$1 AND kind='listing' AND opened_at > now() - interval '1 day'`,
		customerID).Scan(&today); err != nil {
		return err
	}
	if today >= limit {
		return errDailyLimit("deals", limit)
	}
	return nil
}

// dealPaused says whether the account waits for the platform before it
// opens another conversation: a case of its risk is open (§8.4).
func dealPaused(ctx context.Context, q Querier, customerID int64) (bool, error) {
	var paused bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM moderation_cases WHERE customer_id=$1 AND status='open' AND 'risk' = ANY(sources))`,
		customerID).Scan(&paused)
	return paused, err
}

// dealRiskCase puts an account in the platform's queue, and pauses its new
// conversations, when what it wrote looks like a scammer (§8.4): a new
// account whose first message gives a contact elsewhere, or money asked of
// five people or more in a day.
func (a *App) dealRiskCase(ctx context.Context, tx pgx.Tx, t *dealThread, writer, msgID int64, tags []string) error {
	if len(tags) == 0 || msgID == 0 {
		return nil
	}
	why := ""
	if hasAny(tags, "contact") {
		var first, young bool
		if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM deal_messages m JOIN deal_threads d ON d.id = m.thread_id
				WHERE m.id <> $2 AND m.sender <> 'system' AND d.kind IN ('listing', 'house')
				AND ((d.customer_id=$1 AND m.sender='customer') OR (d.seller_id=$1 AND m.sender='other'))),
			(SELECT created_at > now() - interval '7 days' FROM customers WHERE id=$1)`, writer, msgID).Scan(&first, &young); err != nil {
			return err
		}
		if first && young {
			why = "新号第一条消息就给站外联系方式"
		}
	}
	if why == "" && hasAny(tags, "money", "fakebuyer", "abroad") {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(DISTINCT m.thread_id) FROM deal_messages m JOIN deal_threads d ON d.id = m.thread_id
			WHERE d.kind IN ('listing', 'house') AND m.sent_at > now() - interval '1 day' AND (m.risk && ARRAY['money', 'fakebuyer', 'abroad'])
				AND ((d.customer_id=$1 AND m.sender='customer') OR (d.seller_id=$1 AND m.sender='other'))`, writer).Scan(&n); err != nil {
			return err
		}
		if n >= dealRiskMoneyThreads {
			why = fmt.Sprintf("一天内对 %d 个人提定金或收款链接", n)
		}
	}
	if why == "" {
		return nil
	}
	return openRiskCase(ctx, tx, writer, msgID, why)
}

// openRiskCase opens the case of an account's risk on one of its messages.
func openRiskCase(ctx context.Context, tx pgx.Tx, writer, msgID int64, why string) error {
	id, err := openCase(ctx, tx, caseIn{Kind: "deal", ID: msgID, CustomerID: writer, Source: "risk", Priority: 1})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE moderation_cases SET ai_reason = CASE WHEN ai_reason = '' THEN $2 ELSE ai_reason END WHERE id=$1`, id, why)
	return err
}

func hasAny(list []string, want ...string) bool {
	for _, x := range list {
		for _, y := range want {
			if x == y {
				return true
			}
		}
	}
	return false
}

// blockedRisk is the third sign (§8.4): someone blocked by two people or
// more waits for the platform.
func blockedRisk(ctx context.Context, tx pgx.Tx, who int64) error {
	var n int
	var msg int64
	// people, not conversations: one buyer blocking two of a seller's
	// listings is one (review 5b80f72 B25-4)
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(DISTINCT CASE WHEN customer_id=$1 THEN seller_id ELSE customer_id END) FROM deal_threads
			WHERE kind IN ('listing', 'house') AND ((customer_id=$1 AND other_blocked_at IS NOT NULL) OR (seller_id=$1 AND customer_blocked_at IS NOT NULL))),
		coalesce((SELECT max(m.id) FROM deal_messages m JOIN deal_threads d ON d.id = m.thread_id WHERE d.kind IN ('listing', 'house')
			AND ((d.customer_id=$1 AND m.sender='customer') OR (d.seller_id=$1 AND m.sender='other'))), 0)`, who).Scan(&n, &msg); err != nil {
		return err
	}
	if n < dealRiskBlockedBy || msg == 0 {
		return nil
	}
	return openRiskCase(ctx, tx, who, msg, fmt.Sprintf("在买卖会话里被 %d 个人拉黑", n))
}

// ---- pictures and the card to meet ----

// DealPhotoIn is a picture of a detail, uploaded first like a post's.
type DealPhotoIn struct {
	Photo    PostPhoto `json:"photo"`
	ClientID string    `json:"client_id"`
}

// SendDealPhoto sends a picture in the conversation of a listing (§6.4).
func (a *App) SendDealPhoto(ctx context.Context, customerID, threadID int64, in DealPhotoIn) (*SentDeal, error) {
	if utf8.RuneCountInString(in.ClientID) > 64 {
		return nil, ErrValidation("client id too long")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SentDeal{Tips: []string{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		p, t, err := listingThread(ctx, tx, customerID, threadID, true)
		if err != nil {
			return err
		}
		photos, _, err := listingPhotos(ctx, tx, customerID, []PostPhoto{in.Photo})
		if err != nil {
			return err
		}
		return a.sendDealIn(ctx, tx, rules, p, t, dealMsg{Kind: "photo", Data: photos[0], Client: in.ClientID}, nil, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// listingThread is a conversation of a listing, or of a home (homes_contact.go:
// the same page, without the card to meet and the reviews), that the
// customer is a side of.
func listingThread(ctx context.Context, q Querier, customerID, threadID int64, lock bool) (DealParty, *dealThread, error) {
	p := DealParty{CustomerID: customerID}
	t, err := loadDealThread(ctx, q, threadID, lock)
	if err != nil {
		return p, nil, err
	}
	if (t.Kind != "listing" && t.Kind != "house") || !t.belongs(p) {
		return p, nil, errNotListing
	}
	return p, t, nil
}

// saleThread is a conversation of a listing only: the card to meet, the
// places to meet and the reviews of a sale are not a home's.
func saleThread(ctx context.Context, q Querier, customerID, threadID int64, lock bool) (DealParty, *dealThread, error) {
	p, t, err := listingThread(ctx, q, customerID, threadID, lock)
	if err == nil && t.Kind != "listing" {
		return p, nil, errNotListing
	}
	return p, t, err
}

// MeetIn is the card to meet (§6.4): a time, and a public place by its name.
type MeetIn struct {
	At       time.Time `json:"at"`
	Place    string    `json:"place"`
	ClientID string    `json:"client_id"`
	// Spot: a store that is a place to meet (§6.5); Place is its name when empty
	Spot int64 `json:"spot"`
}

// meetCard is what a meet message holds in the clear; where they meet (its
// place, and the store named, spot) is sealed beside it (chat_seal.go).
type meetCard struct {
	At time.Time `json:"at"`
	// State: asked, ok, no, replaced (a newer card came)
	State    string `json:"state"`
	By       string `json:"by"`
	Reminded bool   `json:"reminded,omitempty"`
}

// ProposeMeet sends the card to meet; the other side says yes or no. A new
// card replaces the one still asked.
func (a *App) ProposeMeet(ctx context.Context, customerID, threadID int64, in MeetIn) (*SentDeal, error) {
	in.Place = strings.TrimSpace(in.Place)
	var spot *MeetSpot
	if in.Spot != 0 {
		if _, _, err := saleThread(ctx, a.DB, customerID, threadID, false); err != nil {
			return nil, err
		}
		s, err := meetSpotFor(ctx, a.DB, threadID, in.Spot)
		if err != nil {
			return nil, err
		}
		s.Km = 0
		spot = s
		if in.Place == "" {
			in.Place = cutText(s.Name, 60)
		}
	}
	switch {
	case in.Place == "" || utf8.RuneCountInString(in.Place) > 60:
		return nil, ErrValidation("say where, in at most 60 characters")
	case in.At.Before(time.Now().Add(10 * time.Minute)):
		return nil, ErrValidation("a time from now on")
	case in.At.After(time.Now().AddDate(0, 0, 30)):
		return nil, ErrValidation("a time within 30 days")
	case utf8.RuneCountInString(in.ClientID) > 64:
		return nil, ErrValidation("client id too long")
	}
	tags, link := dealRisk(in.Place)
	if link {
		return nil, errDealLink
	}
	tc, err := a.checkText(ctx, in.Place, true)
	if err != nil {
		return nil, err
	}
	if tc.Block {
		return nil, errBlocked(tc.BlockRule)
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SentDeal{Tips: []string{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		p, t, err := saleThread(ctx, tx, customerID, threadID, true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE deal_messages SET data = data || '{"state":"replaced"}' WHERE thread_id=$1 AND kind='meet' AND data->>'state'='asked'`,
			t.ID); err != nil {
			return err
		}
		card := meetCard{At: in.At.UTC(), State: "asked", By: t.sideOf(p)}
		where := map[string]any{"place": in.Place}
		if spot != nil {
			where["spot"] = spot
		}
		return a.sendDealIn(ctx, tx, rules, p, t, dealMsg{Kind: "meet", Body: in.Place, Data: card, Private: where, Client: in.ClientID, AlertKey: "meet"}, tags, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func otherSide(side string) string {
	if side == "other" {
		return "customer"
	}
	return "other"
}

// ReplyMeet is the other side's answer to the card to meet.
func (a *App) ReplyMeet(ctx context.Context, customerID, threadID, msgID int64, ok bool) error {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		p, t, err := saleThread(ctx, tx, customerID, threadID, true)
		if err != nil {
			return err
		}
		if err := a.mayDeal(ctx, tx, rules, p, t); err != nil {
			return err
		}
		var data []byte
		if err := tx.QueryRow(ctx, `SELECT data FROM deal_messages WHERE id=$1 AND thread_id=$2 AND kind='meet' AND status <> 'removed' FOR UPDATE`, msgID, t.ID).
			Scan(&data); isNoRows(err) {
			return Err(http.StatusNotFound, "NOT_FOUND", "no such card")
		} else if err != nil {
			return err
		}
		var card meetCard
		_ = json.Unmarshal(data, &card)
		side := t.sideOf(p)
		switch {
		case card.By == side:
			return ErrValidation("the other side answers your card")
		case card.State != "asked":
			return Err(http.StatusConflict, "MEET_ANSWERED", "this card was answered, or a newer one came")
		}
		state, ev := "no", "meet_no"
		if ok {
			state, ev = "ok", "meet_ok"
			if card.At.Before(time.Now()) {
				return Err(http.StatusConflict, "MEET_PAST", "the time of this card has passed")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE deal_messages SET data = data || jsonb_build_object('state', $2::text) WHERE id=$1`, msgID, state); err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: side, Kind: "event", Data: map[string]any{"event": ev, "about": msgID}}); err != nil {
			return err
		}
		return enqueue(ctx, tx, "deal_alert", dealAlertJob{ThreadID: t.ID, To: otherSide(side), Key: ev})
	})
}

// ---- reading ----

// ListingPin is the listing a conversation is about, pinned on top (§6.4).
type ListingPin struct {
	ID       int64      `json:"id"`
	Title    string     `json:"title"`
	Price    int64      `json:"price"`
	Currency string     `json:"currency"`
	Free     bool       `json:"free"`
	Phase    string     `json:"phase"`
	Cover    *PostPhoto `json:"cover,omitempty"`
	// Gone: deleted by the seller or taken down by the platform
	Gone bool `json:"gone,omitempty"`
	// SoldToMe: sold to the buyer of this conversation
	SoldToMe bool `json:"sold_to_me,omitempty"`
}

const listingPinCols = `l.id, l.title, l.price, l.currency, l.free, l.phase, l.photos, l.status, l.expires_at > now(), coalesce(l.sold_to, 0)`

func scanListingPin(r pgx.Row, pin *ListingPin, buyer int64) error {
	var photos []byte
	var status string
	var current bool
	var soldTo int64
	if err := r.Scan(&pin.ID, &pin.Title, &pin.Price, &pin.Currency, &pin.Free, &pin.Phase, &photos, &status, &current, &soldTo); err != nil {
		return err
	}
	pin.fill(photos, status, current, soldTo, buyer)
	return nil
}

func (pin *ListingPin) fill(photos []byte, status string, current bool, soldTo, buyer int64) {
	var list []PostPhoto
	_ = json.Unmarshal(photos, &list)
	pin.Gone = status == "removed" || status == "deleted"
	if len(list) > 0 && !pin.Gone {
		c := list[0]
		pin.Cover = &c
	}
	if (pin.Phase == "selling" || pin.Phase == "reserved") && !current {
		pin.Phase = "expired"
	}
	pin.SoldToMe = pin.Phase == "sold" && soldTo != 0 && soldTo == buyer
}

// ListingDealView is a conversation of a listing for one of its sides.
type ListingDealView struct {
	*DealView
	// Side: buyer or seller
	Side    string     `json:"side"`
	Listing ListingPin `json:"listing"`
	// Kind: listing, or house with House the home it is about (homes_contact.go)
	Kind  string    `json:"kind"`
	House *HousePin `json:"house,omitempty"`
	Other PostFace  `json:"other"`
	// Review: the reviews of the sale, once it was sold to this buyer (§6.7)
	Review *DealReview `json:"review,omitempty"`
	// Buyer: what sellers said of the buyer, for the seller only
	Buyer *BuyerRecord `json:"buyer,omitempty"`
}

// ListingDealOf reads a conversation of a listing, up to 200 messages before an id.
func (a *App) ListingDealOf(ctx context.Context, customerID, threadID, before int64) (*ListingDealView, error) {
	p, t, err := listingThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return nil, err
	}
	v, err := a.dealView(ctx, p, t, before)
	if err != nil {
		return nil, err
	}
	out := &ListingDealView{DealView: v, Side: "buyer", Kind: t.Kind}
	other := t.SellerID
	if t.sideOf(p) == "other" {
		out.Side, other = "seller", t.CustomerID
	}
	if t.Kind == "house" {
		out.House = &HousePin{}
		if err := scanHousePin(a.DB.QueryRow(ctx, `SELECT `+housePinCols+` FROM house_listings h JOIN deal_threads t ON t.house_id = h.id WHERE t.id=$1`, t.ID),
			out.House); err != nil {
			return nil, err
		}
		if t.BranchID != 0 {
			// a store's home: the store's brand (homes_store.go)
			var brand int64
			if err := a.DB.QueryRow(ctx, `SELECT coalesce(h.brand_id, 0) FROM house_listings h JOIN deal_threads t ON t.house_id = h.id WHERE t.id=$1`, t.ID).
				Scan(&brand); err != nil {
				return nil, err
			}
			faces, err := brandFaces(ctx, a.DB, []int64{brand})
			if err != nil {
				return nil, err
			}
			out.Other = faces[brand]
			return out, nil
		}
		faces, err := customerFaces(ctx, a.DB, []int64{other})
		if err != nil {
			return nil, err
		}
		out.Other = faces[other]
		return out, nil
	}
	if err := scanListingPin(a.DB.QueryRow(ctx, `SELECT `+listingPinCols+` FROM market_listings l JOIN deal_threads t ON t.listing_id = l.id WHERE t.id=$1`, t.ID),
		&out.Listing, t.CustomerID); err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, []int64{other})
	if err != nil {
		return nil, err
	}
	out.Other = faces[other]
	if out.Review, err = reviewOf(ctx, a.DB, t, t.sideOf(p)); err != nil {
		return nil, err
	}
	if out.Side == "seller" {
		if out.Buyer, err = buyerRecord(ctx, a.DB, t.CustomerID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// DealRow is a conversation of a listing in a customer's list.
type DealRow struct {
	ID      int64      `json:"id"`
	Side    string     `json:"side"` // buyer, seller
	Listing ListingPin `json:"listing"`
	// Kind: listing, or house with House the home (homes_contact.go)
	Kind       string    `json:"kind"`
	House      *HousePin `json:"house,omitempty"`
	Other      PostFace  `json:"other"`
	LastText   string    `json:"last_text"`
	LastSender string    `json:"last_sender"`
	LastAt     time.Time `json:"last_at"`
	Unread     int       `json:"unread"`
	Open       bool      `json:"open"`
	Blocked    bool      `json:"blocked"`
	otherID    int64
	// otherBrand: a store's home, asked about (homes_store.go)
	otherBrand int64
}

// dealListed: a conversation (t) closed for more than 30 days is on nobody's list.
const dealListed = `(t.closes_at IS NULL OR t.closes_at > now() - interval '30 days')`

// MyDeals are a customer's conversations of listings, buying and selling,
// newest first; those closed more than 30 days ago are left out. With a
// listing, only the seller's conversations of it (to pick whom it was sold
// to); with ids, only those.
func (a *App) MyDeals(ctx context.Context, customerID, listingID int64, only ...int64) ([]*DealRow, error) {
	where := `(t.customer_id=$1 OR t.seller_id=$1) AND $2::bigint = 0 AND ` + dealListed
	if listingID != 0 {
		where = `t.seller_id=$1 AND t.listing_id=$2`
	}
	rows, err := a.DB.Query(ctx, `SELECT t.id, t.customer_id, coalesce(t.seller_id, 0), t.last_text, t.last_sender, t.last_at, t.customer_unread, t.other_unread,
			t.closes_at IS NULL OR t.closes_at > now(), t.customer_blocked_at IS NOT NULL, t.other_blocked_at IS NOT NULL, `+listingPinCols+`, t.last_sealed
		FROM deal_threads t JOIN market_listings l ON l.id = t.listing_id
		WHERE t.kind='listing' AND `+where+onlyThese("t.id", 3)+` ORDER BY t.last_at DESC LIMIT 200`, customerID, listingID, only)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*DealRow, error) {
		d := &DealRow{Kind: "listing"}
		var buyer, seller int64
		var cu, ou int
		var cb, ob, current bool
		var photos []byte
		var status string
		var soldTo int64
		var sealed []byte
		pin := &d.Listing
		err := r.Scan(&d.ID, &buyer, &seller, &d.LastText, &d.LastSender, &d.LastAt, &cu, &ou, &d.Open, &cb, &ob,
			&pin.ID, &pin.Title, &pin.Price, &pin.Currency, &pin.Free, &pin.Phase, &photos, &status, &current, &soldTo, &sealed)
		if err != nil {
			return nil, err
		}
		d.LastText = a.lastWords(ctx, "deal_threads", d.ID, d.LastText, sealed)
		pin.fill(photos, status, current, soldTo, buyer)
		if buyer == customerID {
			d.Side, d.Unread, d.Blocked, d.otherID = "buyer", cu, cb, seller
			d.LastSender = map[string]string{"customer": "me", "other": "them"}[d.LastSender]
		} else {
			d.Side, d.Unread, d.Blocked, d.otherID = "seller", ou, ob, buyer
			d.LastSender = map[string]string{"customer": "them", "other": "me"}[d.LastSender]
		}
		return d, nil
	})
	if err != nil {
		return nil, err
	}
	if listingID == 0 {
		// and the conversations of homes, in the same list (docs/HOMES_DESIGN.md §8)
		houses, err := a.houseDeals(ctx, customerID, only...)
		if err != nil {
			return nil, err
		}
		if len(houses) > 0 {
			list = append(list, houses...)
			slices.SortStableFunc(list, func(x, y *DealRow) int { return y.LastAt.Compare(x.LastAt) })
			if len(list) > 200 {
				list = list[:200]
			}
		}
	}
	ids := make([]int64, 0, len(list))
	var brands []int64
	for _, d := range list {
		ids = append(ids, d.otherID)
		if d.otherBrand != 0 {
			brands = append(brands, d.otherBrand)
		}
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	stores, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		d.Other = faces[d.otherID]
		if d.otherBrand != 0 {
			d.Other = stores[d.otherBrand]
		}
	}
	if list == nil {
		list = []*DealRow{}
	}
	return list, nil
}

// BlockListingDeal blocks the other side of a conversation of a listing:
// they write no more here, and the two no longer see each other's listings
// (§6.4, §13: blocking is the same everywhere).
func (a *App) BlockListingDeal(ctx context.Context, customerID, threadID int64, on bool) error {
	_, t, err := listingThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return err
	}
	if err := a.BlockDeal(ctx, DealParty{CustomerID: customerID}, threadID, on); err != nil {
		return err
	}
	if t.BranchID != 0 {
		// a store's home: the conversation only (no customer to block)
		return nil
	}
	other := t.SellerID
	if other == customerID {
		other = t.CustomerID
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if !on {
			_, err := tx.Exec(ctx, `DELETE FROM customer_blocks WHERE customer_id=$1 AND blocked_id=$2`, customerID, other)
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, customerID, other); err != nil {
			return err
		}
		return blockedRisk(ctx, tx, other)
	})
}

// ---- reminders ----

// runListingAlert reminds a side of a conversation of a listing on their
// devices: a new message, a card to meet, its answer, the time near.
func (a *App) runListingAlert(ctx context.Context, t *dealThread, j dealAlertJob) error {
	var custUnread, otherUnread int
	var title string
	if err := a.DB.QueryRow(ctx, `SELECT t.customer_unread, t.other_unread, l.title FROM deal_threads t JOIN market_listings l ON l.id = t.listing_id
		WHERE t.id=$1`, t.ID).Scan(&custUnread, &otherUnread, &title); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	to, unread, blocked, key := t.CustomerID, custUnread, t.CustBlocked, "sys.push.market.seller_wrote"
	if j.To == "other" {
		to, unread, blocked, key = t.SellerID, otherUnread, t.OtherBlocked, "sys.push.market.buyer_wrote"
	}
	if to == 0 || blocked {
		return nil
	}
	if j.Key != "" {
		key = "sys.push.market." + j.Key
	} else if unread == 0 {
		return nil
	}
	return a.pushConv(ctx, to, InboxDeal, t.ID, PushMessage{TitleKey: key, Body: title, Tag: fmt.Sprintf("deal-%d", t.ID), URL: fmt.Sprintf("/me/deals/%d", t.ID)})
}

// MyListingThread checks the conversation is one of a listing the customer
// is a side of.
func (a *App) MyListingThread(ctx context.Context, customerID, threadID int64) (int64, error) {
	_, t, err := listingThread(ctx, a.DB, customerID, threadID, false)
	if err != nil {
		return 0, err
	}
	return t.ID, nil
}
