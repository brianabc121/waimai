package app

// A store's meetups (docs/MEETUP_DESIGN.md §9, HZ43–HZ53): a brand holds
// them as a customer does, from the back office's 市场营销 → 活动召集, with
// what only a store has: its goods on the page (HZ46), one of its coupons
// given at check-in (HZ47), a class's session whose seats are the sign-ups
// (HZ50–HZ52, meetup_class.go), the way to its fans' group (HZ43), and the
// meetups customers hold at it (HZ49).
//
// Still no money in a meetup (HZ64–HZ66): the coupon is the store's own as
// it is, given as the joining gift is (issueCouponAt) and used at checkout
// as every coupon; a seat is a service order as any class's.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// goCodeRe: a group order's or a store's run's code (/go/<code>, HZ53)
var goCodeRe = regexp.MustCompile(`^[a-z0-9]{0,16}$`)

// promoRe: words that make a title an offer, not a meetup (HZ45): 满 300
// 减 30, 第二杯半价, 买一送一, 8 折, 50% off. What these miss is for reports
// and the platform's looks.
var promoRe = regexp.MustCompile(`满\s*\d+\s*减\s*\d+|第\s*[二2]\s*[杯件份个瓶]\s*半价|买\s*[一1]\s*送\s*[一1]|\d+(\.\d+)?\s*折(\s|$|[^扣])|(?i:\d+\s*%\s*off|buy\s*(one|1)\s*get\s*(one|1)|\bbogo\b)`)

var (
	errMeetupPromo      = Err(http.StatusUnprocessableEntity, "MEETUP_PROMO", "this reads as an offer: offers go in the store's offers; post it anyway?")
	errMeetupClassHere  = Err(http.StatusConflict, "MEETUP_CLASS_HERE", "you are checked in at the store already: ask its desk to give the seat up")
	errMeetupClassOff   = Err(http.StatusConflict, "MEETUP_CLASS_OFF", "a class's meetup is called off with its session, on the timetable")
	errMeetupClassDesk  = Err(http.StatusConflict, "MEETUP_CLASS_DESK", "a class's sign-ups are its seats: the timetable's desk lets people in")
	errCheckinClass     = Err(http.StatusConflict, "CHECKIN_CLASS", "a class's guests check in at the desk, as any class's")
	errMeetupStorePlace = Err(http.StatusUnprocessableEntity, "MEETUP_STORE_PLACE", "a store's meetup is at the store or at a public place")
	errMeetupStoreGoods = Err(http.StatusUnprocessableEntity, "MEETUP_GOODS", "goods shown are the brand's own, on sale")
	errMeetupCoupon     = Err(http.StatusUnprocessableEntity, "MEETUP_COUPON", "the coupon is one of the brand's own, still given out")
	errMeetupGoCode     = Err(http.StatusUnprocessableEntity, "MEETUP_GO_CODE", "the group order is an open one of the host's")
)

// storeMeetupIn fills in what a store's meetup is besides the form (HZ44):
// the brand that holds it (of m, once it is), the place the store unless
// it said a public one, a class's time and places from its session
// (HZ50); a store's has no series, no "again of" and no group of its own
// (HZ43: its fans' group is there).
func (a *App) storeMeetupIn(ctx context.Context, q Querier, branchID int64, m *meetupRow, in *MeetupIn) error {
	in.byStore = true
	if m != nil {
		in.BrandID = m.BrandID
		if m.ClassID != 0 {
			in.FeeKind, in.ClassID = "class", m.ClassID
		}
	} else {
		br, err := loadBrand(ctx, q, branchID, in.BrandID)
		if err == ErrNotFound {
			return Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "no such brand in this store")
		}
		if err != nil {
			return err
		}
		if br.Status != "active" {
			return Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "the brand is switched off")
		}
		in.BrandID = br.ID
	}
	switch in.PlaceKind {
	case "", "store":
		in.PlaceKind, in.StoreBrand, in.StoreSlug = "store", in.BrandID, ""
	case "public":
	default:
		return errMeetupStorePlace
	}
	if in.Weeks >= 2 {
		return ErrValidation("a store's meetup is held again from its list, not every week")
	}
	// its group is the brand's (HZ89): on the form as a customer's
	in.Weeks, in.AgainOf = 0, 0
	if in.FeeKind != "class" {
		in.ClassID = 0
		return nil
	}
	c, err := readClass(ctx, q, branchID, in.ClassID)
	if err == ErrNotFound {
		return Err(http.StatusUnprocessableEntity, "MEETUP_CLASS_UNKNOWN", "no such session of the store's")
	}
	if err != nil {
		return err
	}
	if m == nil {
		it, err := classItem(ctx, q, branchID, c.ItemID)
		if err != nil {
			return err
		}
		switch {
		case c.Cancelled:
			return errClassGone
		case !it.Published || it.SoldOut || it.Service == nil || !it.Service.OnlineBookable || c.OnlineSeats == 0:
			return errClassNotOnline
		}
	}
	// held when its session is, for as long, for its online seats; a seat
	// is one person, taken until it starts, nobody let in by hand (HZ52)
	in.StartsAt = c.StartsAt
	in.Minutes = int(c.EndsAt.Sub(c.StartsAt) / time.Minute)
	in.MaxPeople = min(max(c.OnlineSeats, 3), 500)
	in.MinPeople, in.PlusMax, in.Approve, in.Questions = nil, 0, false, nil
	in.CloseMinutes = meetupCloseMin
	return nil
}

// storeMeetupPlace: a store's meetup at a store is at its own.
func storeMeetupPlace(branchID int64, in *MeetupIn, place *meetupPlace) error {
	if in.PlaceKind == "store" && place.branchID != branchID {
		return errMeetupStorePlace
	}
	return nil
}

// meetupCloses is when sign-ups close: a class's when it starts, as its
// seats are taken (HZ51).
func (in *MeetupIn) closes() time.Time {
	if in.FeeKind == "class" {
		return in.StartsAt
	}
	return in.StartsAt.Add(-time.Duration(in.CloseMinutes) * time.Minute)
}

// hostGroupsOK checks the groups a meetup is for: a customer's own groups
// they are in, a store's fans' groups of the brand that holds it.
func (a *App) hostGroupsOK(ctx context.Context, tx pgx.Tx, h meetupHost, brandID int64, ids []int64) error {
	if h.branchID == 0 {
		return meetupGroupsOK(ctx, tx, h.customerID, ids)
	}
	groups, err := postGroups(ctx, tx, h.branchID, slices.Clone(ids))
	if err != nil {
		return err
	}
	for _, g := range groups {
		if g.BrandID != brandID {
			return ErrValidation("the groups are fans' groups of the brand that holds it")
		}
	}
	return nil
}

// hostPhotos reads a meetup's pictures: a customer's uploads, or a store's
// pictures as its posts take them (pictures only).
func (a *App) hostPhotos(ctx context.Context, tx pgx.Tx, h meetupHost, in []PostPhoto) ([]PostMedia, error) {
	if h.branchID == 0 {
		media, _, err := readPhotos(ctx, tx, h.customerID, in)
		return media, err
	}
	media := make([]PostMedia, len(in))
	for i, p := range in {
		media[i] = PostMedia{T: "image", URL: p.URL, W: p.W, H: p.H}
	}
	return a.readPostMedia(ctx, tx, h.branchID, media)
}

// goCodeOK: a group order hung on a meetup (HZ53) is an open one of its
// host's: a customer's own group order, a store's run of the same store.
func goCodeOK(ctx context.Context, q Querier, h meetupHost, code string) error {
	if code == "" {
		return nil
	}
	var ok bool
	var err error
	if h.branchID != 0 {
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_runs WHERE code=$1 AND branch_id=$2 AND status='open')`, code, h.branchID).Scan(&ok)
	} else {
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_carts WHERE code=$1 AND customer_id=$2 AND status='open')`, code, h.customerID).Scan(&ok)
	}
	if err != nil {
		return err
	}
	if !ok {
		return errMeetupGoCode
	}
	return nil
}

// meetupExtrasOK checks what hangs on a meetup: its group order (HZ53);
// a store's goods (HZ46), on sale at the brand, and its coupon (HZ47), the
// brand's own and still given out.
func (a *App) meetupExtrasOK(ctx context.Context, tx pgx.Tx, h meetupHost, brandID int64, in *MeetupIn) error {
	if err := goCodeOK(ctx, tx, h, in.GoCode); err != nil {
		return err
	}
	if h.branchID == 0 {
		return nil
	}
	br, err := loadBrand(ctx, tx, h.branchID, brandID)
	if err != nil {
		return err
	}
	var b int64
	if !br.IsMain {
		b = br.ID
	}
	for _, id := range in.Items {
		ok, err := a.cardSendable(ctx, tx, cardScope{Sender: "store", BranchID: h.branchID}, CardRef{K: "item", ID: id, B: b})
		if err != nil {
			return err
		}
		if !ok {
			return errMeetupStoreGoods
		}
	}
	if in.FanGroup {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_groups WHERE brand_id=$1 AND kind='fan' AND status='active' AND meetup_id IS NULL)`,
			brandID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return Err(http.StatusUnprocessableEntity, "MEETUP_NO_FANS", "the brand has no fans' group")
		}
		// its code, which the page gives those going
		if _, err := brandCode(ctx, tx, brandID); err != nil {
			return err
		}
	}
	if in.CouponBatch != 0 {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM coupon_batches WHERE id=$1 AND issuer='store' AND branch_id=$2
			AND brand_id=$3 AND source IN ('claim', 'group') AND status='active')`, in.CouponBatch, h.branchID, brandID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return errMeetupCoupon
		}
	}
	return nil
}

// meetupToPlaza puts a store's meetup post in the feed (HZ13): the brand's
// own, StorePostsDay a store's day, beside its one plaza post a day (which
// it does not take); held for the platform first as a store's plaza post
// is, for a new store or one decided against lately. Once there it stays.
// It answers out when it does not go now (its day's are used, the city is
// not shown, the store is paused): the post is then as one never sent,
// listed with the meetups and sent again another day; its own out is the
// platform's word alone (review d70f746 B47b-4).
func (a *App) meetupToPlaza(ctx context.Context, tx pgx.Tx, rules CommunityRules, mr MeetupRules, postID, branchID, brandID, plazaID int64) (string, error) {
	var now string
	if err := tx.QueryRow(ctx, `SELECT plaza FROM posts WHERE id=$1`, postID).Scan(&now); err != nil {
		return "", err
	}
	if now != "" && now != "out" {
		return now, nil
	}
	if now == "out" {
		// kept out by the platform (FEED_PLAZA_DESIGN §11.4): it comes back by
		// an appeal, not by the store sending it again
		var kept bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM moderation_actions WHERE target_kind='post' AND target_id=$1 AND kind='plaza_out'
			AND lifted_at IS NULL AND appeal <> 'overturned')`, postID).Scan(&kept); err != nil {
			return "", err
		}
		if kept {
			return now, nil
		}
	}
	var day time.Time
	var taken int
	var paused, decided bool
	if err := tx.QueryRow(ctx, `SELECT `+plazaDaySQL+`,
			(SELECT count(*) FROM posts x WHERE x.brand_id = $3 AND x.id <> $4 AND x.meetup_id IS NOT NULL AND x.plaza IN ('in', 'held')
				AND x.status NOT IN ('deleted', 'removed') AND x.plaza_day = `+plazaDaySQL+`),
			EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.kind = 'plaza_pause' AND ma.branch_id = b.id AND ma.until > now()
				AND ma.lifted_at IS NULL AND ma.appeal <> 'overturned'),
			EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.branch_id = b.id AND ma.kind IN ('remove', 'severe', 'plaza_out', 'plaza_pause')
				AND ma.appeal <> 'overturned' AND ma.created_at > now() - make_interval(days => $5))
		FROM branches b WHERE b.id = $1`, branchID, rules.PlazaDayHour, brandID, postID, rules.StoreHeldDays).Scan(&day, &taken, &paused, &decided); err != nil {
		return "", err
	}
	state := "in"
	switch {
	case plazaID == 0 || paused || taken >= mr.StorePostsDay:
		state = "out"
	default:
		if pl, err := loadPlaza(ctx, tx, plazaID); err != nil {
			return "", err
		} else if !pl.shown(rules) {
			state = "out"
			break
		}
		ns, err := newStoreOf(ctx, tx, branchID)
		if err != nil {
			return "", err
		}
		if ns != nil || decided {
			state = "held"
		}
	}
	if state == "out" {
		_, err := tx.Exec(ctx, `UPDATE posts SET plaza='' WHERE id=$1 AND plaza <> ''`, postID)
		return state, err
	}
	if _, err := tx.Exec(ctx, `UPDATE posts SET plaza=$2, plaza_day=$3 WHERE id=$1`, postID, state, day); err != nil {
		return "", err
	}
	if state == "held" {
		if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, BranchID: branchID, Source: "plaza", Priority: 2}); err != nil {
			return "", err
		}
	}
	return state, nil
}

// StoreCreateMeetup is a store starting a meetup as one of its brands
// (HZ44): its post goes out at once, read after as a store's posts are;
// to the feed it is the brand's own (HZ13). Feed on the answer says where
// the post went: in, held (for the platform first) or out (not today).
func (a *App) StoreCreateMeetup(ctx context.Context, branchID, userID int64, in MeetupIn, idemKey string) (*SavedMeetup, error) {
	if err := a.storeMeetupIn(ctx, a.DB, branchID, nil, &in); err != nil {
		return nil, err
	}
	if err := in.clean(); err != nil {
		return nil, err
	}
	if time.Until(in.StartsAt) < meetupLeadMin || time.Until(in.StartsAt) > meetupAheadMax {
		return nil, ErrValidation("it starts an hour from now at the earliest, and within 90 days")
	}
	if !in.closes().After(time.Now()) {
		return nil, ErrValidation("its deadline would be gone already")
	}
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return nil, err
	}
	chk, _, err := a.meetupChecks(ctx, mr, &in)
	if err != nil {
		return nil, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	if rules.Paused {
		return nil, errCommunityPaused
	}
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	h := asStore(branchID, userID)
	out := &SavedMeetup{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("store-meetup:%d", branchID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
			return err
		}
		// one write of the store's at a time: the brand's count holds
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		place, err := a.placeOf(ctx, tx, rules, &in)
		if err != nil {
			return err
		}
		if err := storeMeetupPlace(branchID, &in, place); err != nil {
			return err
		}
		// a country may have meetups of stores only, or none (HZ62)
		if mode, err := meetupMode(ctx, tx, place.country); err != nil {
			return err
		} else if mode == "off" {
			return errMeetupOff
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM meetups WHERE brand_id=$1 AND status IN ('open', 'on') AND ends_at > now()`,
			in.BrandID).Scan(&open); err != nil {
			return err
		}
		if open >= mr.StoreOpen {
			return errMeetupLimit(mr.StoreOpen, false)
		}
		if in.MaxPeople > mr.StoreMaxPeople {
			return ErrValidation(fmt.Sprintf("%d people at most", mr.StoreMaxPeople))
		}
		if in.Audience == "groups" {
			if err := a.hostGroupsOK(ctx, tx, h, in.BrandID, in.Groups); err != nil {
				return err
			}
		}
		if err := a.meetupExtrasOK(ctx, tx, h, in.BrandID, &in); err != nil {
			return err
		}
		media, err := a.hostPhotos(ctx, tx, h, in.Photos)
		if err != nil {
			return err
		}
		code, err := newMeetupCode(ctx, tx)
		if err != nil {
			return err
		}
		listShown := in.ListShown == nil || *in.ListShown
		groupAsk, groupHours := in.groupSet(mr)
		photos, _ := json.Marshal(media)
		questions, _ := json.Marshal(in.Questions)
		ends := in.StartsAt.Add(time.Duration(in.Minutes) * time.Minute)
		tz := TimezoneOf(place.country, place.at[0], place.at[1])
		// nobody is counted for a store: its staff is there as the host (HZ56)
		err = tx.QueryRow(ctx, `INSERT INTO meetups (code, host_kind, brand_id, branch_id, by_user_id, title, intro, lang, category, photos,
				starts_at, ends_at, tz, place_kind, place_name, place_line, lat, lng, area, plaza_id, country_code, at_branch_id, at_brand_id,
				min_people, max_people, plus_max, closes_at, approve, questions, fee_kind, fee_text, audience, list_shown, checkin, going,
				class_id, coupon_batch_id, items, go_code, fan_group, group_ask, group_hours)
			VALUES ($1,'brand',$2,$3,nullif($4,0),$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,left($18, 80),nullif($19,0),$20,
				nullif($21,0),nullif($22,0),$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,0,nullif($34,0),nullif($35,0),coalesce($36::bigint[], '{}'),$37,$38,
				$39,$40) RETURNING id`,
			code, in.BrandID, branchID, userID, in.Title, in.Intro, in.Lang, in.Category, photos,
			in.StartsAt, ends, tz, in.PlaceKind, place.name, in.PlaceLine, place.at[0], place.at[1], place.area, place.plazaID, place.country,
			place.branchID, place.brandID, in.MinPeople, in.MaxPeople, in.PlusMax, in.closes(), in.Approve, questions, in.FeeKind, in.FeeText,
			in.Audience, listShown, in.checkinOn(), in.ClassID, in.CouponBatch, in.Items, in.GoCode, in.FanGroup, groupAsk, groupHours).Scan(&out.ID)
		if isUnique(err, "meetups_one_a_class") {
			return Err(http.StatusConflict, "MEETUP_CLASS_TAKEN", "this session has a meetup already")
		}
		if err != nil {
			return err
		}
		out.Code = code
		for _, g := range in.Groups {
			if _, err := tx.Exec(ctx, `INSERT INTO meetup_groups (meetup_id, group_id) VALUES ($1, $2)`, out.ID, g); err != nil {
				return err
			}
		}
		// its post: the brand's, where the meetup is, out at once
		if err := tx.QueryRow(ctx, `INSERT INTO posts (author, branch_id, brand_id, by_user_id, body, lang, media, status, plaza_id, plaza,
				topic, cards, lat, lng, area, meetup_id)
			VALUES ('brand',$1,$2,nullif($3,0),$4,$5,'[]','published',nullif($6,0),'','meetup',$7,$8,$9,left($10, 80),$11) RETURNING id`,
			branchID, in.BrandID, userID, in.Words, in.Lang, place.plazaID, cardsBody([]CardRef{{K: "meetup", ID: out.ID, N: code}}),
			place.at[0], place.at[1], place.area, out.ID).Scan(&out.PostID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE meetups SET post_id=$2 WHERE id=$1`, out.ID, out.PostID); err != nil {
			return err
		}
		if err := a.afterStorePost(ctx, tx, rules, out.PostID, branchID, chk); err != nil {
			return err
		}
		if in.ToFeed && in.Audience == "public" {
			if out.Feed, err = a.meetupToPlaza(ctx, tx, rules, mr, out.PostID, branchID, in.BrandID, place.plazaID); err != nil {
				return err
			}
		}
		if in.Group != nil && *in.Group {
			m, err := loadMeetup(ctx, tx, out.ID, true)
			if err != nil {
				return err
			}
			if err := a.openMeetupGroup(ctx, tx, m, userID); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "meetup.created", map[string]any{"meetup": out.ID,
			"class": in.ClassID, "coupon": in.CouponBatch}); err != nil {
			return err
		}
		out.Status = "open"
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// The store's hand on its own meetups: as a customer's on theirs.

func (a *App) StoreEditMeetup(ctx context.Context, branchID, userID, id int64, in MeetupIn) error {
	return a.editMeetup(ctx, asStore(branchID, userID), id, in)
}

func (a *App) StoreCancelMeetup(ctx context.Context, branchID, userID, id int64, note string) error {
	return a.cancelMeetup(ctx, asStore(branchID, userID), id, note)
}

func (a *App) StoreGoAnyway(ctx context.Context, branchID, userID, id int64) error {
	return a.goAnyway(ctx, asStore(branchID, userID), id)
}

func (a *App) StoreExtendMeetup(ctx context.Context, branchID, userID, id int64, closesAt time.Time) error {
	return a.extendMeetup(ctx, asStore(branchID, userID), id, closesAt)
}

func (a *App) StoreMeetupLink(ctx context.Context, branchID, userID, id int64) (string, error) {
	return a.newMeetupLink(ctx, asStore(branchID, userID), id)
}

func (a *App) StoreMeetupPeople(ctx context.Context, branchID, id int64) ([]MeetupPerson, error) {
	return a.meetupPeople(ctx, asStore(branchID, 0), id)
}

func (a *App) StoreMeetupDecide(ctx context.Context, branchID, userID, id int64, handle, what string) error {
	return a.meetupDecide(ctx, asStore(branchID, userID), id, handle, what)
}

func (a *App) StoreCheckinCode(ctx context.Context, branchID, id int64) (*MeetupCheckinCode, error) {
	return a.checkinCode(ctx, asStore(branchID, 0), id)
}

func (a *App) StoreCheckInPass(ctx context.Context, branchID, userID, id int64, pass string) (*MeetupPassed, error) {
	return a.checkInPass(ctx, asStore(branchID, userID), id, pass)
}

func (a *App) StoreMeetupMark(ctx context.Context, branchID, userID, id int64, handle, mark string) error {
	return a.meetupMark(ctx, asStore(branchID, userID), id, handle, mark)
}

// StoreMeetupCheckin turns check-in on or off for a store's (HZ69, HZ73).
func (a *App) StoreMeetupCheckin(ctx context.Context, branchID, userID, id int64, on bool) error {
	return a.setMeetupCheckin(ctx, asStore(branchID, userID), id, on)
}

func (a *App) StoreFoldShot(ctx context.Context, branchID, userID, id, postID int64, on bool) error {
	return a.foldShot(ctx, asStore(branchID, userID), id, postID, on)
}

// StoreMeetupFeed puts a store's meetup post in the feed after (HZ13: 之后随时能补发).
func (a *App) StoreMeetupFeed(ctx context.Context, branchID, userID, id int64) (string, error) {
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return "", err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return "", err
	}
	if rules.Paused {
		return "", errCommunityPaused
	}
	var state string
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time, as when one is made: so many a day (review d70f746 B47b-18)
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		m, err := hostMeetup(ctx, tx, asStore(branchID, userID), id)
		if err != nil {
			return err
		}
		if m.Audience != "public" || m.PostID == 0 {
			return Err(http.StatusConflict, "MEETUP_NOT_PUBLIC", "a meetup for everyone goes to the feed")
		}
		state, err = a.meetupToPlaza(ctx, tx, rules, mr, m.PostID, branchID, m.BrandID, m.PlazaID)
		return err
	})
	return state, err
}

// StoreReportMeetup is the store reporting a meetup a customer holds at it
// (HZ49): its post, as a customer reports one.
func (a *App) StoreReportMeetup(ctx context.Context, branchID, id int64, reason, note string) error {
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return err
	}
	if m.HostKind != "customer" || m.AtBranchID != branchID || m.PostID == 0 {
		return errMeetupNotFound
	}
	return a.Report(ctx, Reporter{BranchID: branchID}, ReportIn{Kind: "post", ID: m.PostID, Reason: reason, Note: note})
}

// ---- the store's list (HZ44, HZ49) ----

// StoreMeetupList is the store's meetups on one tab: open (taking sign-ups),
// on (enough came), done, cancelled (and taken down), here (customers'
// meetups held at the store). HereNew: those here since the store last looked.
type StoreMeetupList struct {
	Meetups []*MeetupCard `json:"meetups"`
	HereNew int           `json:"here_new"`
}

var storeMeetupTabs = map[string]string{
	"open":      `m.host_kind = 'brand' AND m.branch_id = $1 AND m.status = 'open' AND m.ends_at > now()`,
	"on":        `m.host_kind = 'brand' AND m.branch_id = $1 AND m.status = 'on' AND m.ends_at > now()`,
	"done":      `m.host_kind = 'brand' AND m.branch_id = $1 AND (m.status = 'done' OR m.status IN ('open', 'on') AND m.ends_at <= now())`,
	"cancelled": `m.host_kind = 'brand' AND m.branch_id = $1 AND m.status IN ('cancelled', 'removed')`,
	"here":      `m.host_kind = 'customer' AND m.at_branch_id = $1 AND m.status <> 'removed' AND coalesce(p.status, '') IN ('published', 'folded')`,
}

// StoreMeetups lists the store's meetups on a tab, the soonest first while
// they are to come, the latest first once over; 100 at most.
func (a *App) StoreMeetups(ctx context.Context, branchID int64, tab string) (*StoreMeetupList, error) {
	where, ok := storeMeetupTabs[tab]
	if !ok {
		return nil, ErrValidation("open, on, done, cancelled or here")
	}
	order := `m.starts_at, m.id`
	if tab == "done" || tab == "cancelled" || tab == "here" {
		order = `m.starts_at DESC, m.id DESC`
	}
	rows, err := a.DB.Query(ctx, `SELECT `+meetupCols+meetupFrom+` WHERE `+where+` ORDER BY `+order+` LIMIT 100`, branchID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanMeetup)
	if err != nil {
		return nil, err
	}
	out := &StoreMeetupList{Meetups: make([]*MeetupCard, len(list))}
	for i, m := range list {
		out.Meetups[i] = m.card()
	}
	if err := dressMeetupCards(ctx, a.DB, list, out.Meetups, 0); err != nil {
		return nil, err
	}
	for i, m := range list {
		if m.HostKind == "brand" {
			out.Meetups[i].Mine = "host"
		}
	}
	if out.HereNew, err = a.StoreMeetupBadge(ctx, branchID); err != nil {
		return nil, err
	}
	return out, nil
}

// StoreMeetupsSeen clears the dot: the store looked at the meetups held at it.
func (a *App) StoreMeetupsSeen(ctx context.Context, branchID int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE branches SET meetups_seen_at=now() WHERE id=$1`, branchID)
	return err
}

// StoreMeetupBadge is the dot on the menu (HZ49): customers' meetups held
// at the store, to come, since the store last looked.
func (a *App) StoreMeetupBadge(ctx context.Context, branchID int64) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT count(*) FROM meetups m JOIN posts p ON p.id = m.post_id JOIN branches b ON b.id = $1
		WHERE m.host_kind = 'customer' AND m.at_branch_id = $1 AND m.status IN ('open', 'on') AND m.ends_at > now()
			AND p.status = 'published' AND m.created_at > coalesce(b.meetups_seen_at, '-infinity')`, branchID).Scan(&n)
	return n, err
}

// MeetupPicks is what a store may hang on a meetup of one brand, for its
// form (HZ43, HZ46, HZ47, HZ50, HZ53): the brand's coupons customers claim
// or its groups get, still given out; the sessions of its classes to come
// that are booked online and no meetup has yet; the store's group orders
// open now; whether the brand has a fans' group. The server checks again.
type MeetupPicks struct {
	BrandID int64             `json:"brand_id"`
	Batches []MeetupPickBatch `json:"batches"`
	Classes []MeetupPickClass `json:"classes"`
	Runs    []MeetupPickRun   `json:"runs"`
	Fans    bool              `json:"fans"`
}

type MeetupPickBatch struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Value     int64  `json:"value"`
	Threshold int64  `json:"threshold"`
	Currency  string `json:"currency"`
	ValidDays int    `json:"valid_days"`
	Source    string `json:"source"`
}

type MeetupPickClass struct {
	SessionID   int64     `json:"session_id"`
	Name        string    `json:"name"`
	StartsAt    time.Time `json:"starts_at"`
	EndsAt      time.Time `json:"ends_at"`
	OnlineSeats int       `json:"online_seats"`
	Online      int       `json:"online"`
	Price       int64     `json:"price"`
	Currency    string    `json:"currency"`
	Staff       string    `json:"staff,omitempty"`
}

type MeetupPickRun struct {
	Code      string    `json:"code"`
	PlaceName string    `json:"place_name"`
	ServeAt   time.Time `json:"serve_at"`
}

// meetupPicksMax: so many of each at most
const meetupPicksMax = 50

func (a *App) StoreMeetupPicks(ctx context.Context, branchID, brandID int64) (*MeetupPicks, error) {
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &MeetupPicks{BrandID: br.ID, Batches: []MeetupPickBatch{}, Classes: []MeetupPickClass{}, Runs: []MeetupPickRun{}}
	rows, err := a.DB.Query(ctx, `SELECT id, name, kind, value, threshold, currency, valid_days, source FROM coupon_batches
		WHERE issuer='store' AND branch_id=$1 AND brand_id=$2 AND source IN ('claim', 'group') AND status='active'
		ORDER BY id DESC LIMIT $3`, branchID, br.ID, meetupPicksMax)
	if err != nil {
		return nil, err
	}
	if out.Batches, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MeetupPickBatch]); err != nil {
		return nil, err
	}
	var currency string
	if err := a.DB.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, branchID).Scan(&currency); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT `+classCols+` FROM `+classFrom+` WHERE s.branch_id=$1 AND s.cancelled_at IS NULL
			AND s.starts_at > now() + interval '1 hour' AND s.online_seats > 0
			AND NOT EXISTS (SELECT 1 FROM meetups x WHERE x.class_id = s.id AND x.status NOT IN ('cancelled', 'removed'))
		ORDER BY s.starts_at, s.id LIMIT $2`, branchID, meetupPicksMax)
	if err != nil {
		return nil, err
	}
	classes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*classRow, error) { return scanClass(r) })
	if err != nil {
		return nil, err
	}
	bookable := map[int64]bool{}
	for _, c := range classes {
		ok, seen := bookable[c.ItemID]
		if !seen {
			it, err := classItem(ctx, a.DB, branchID, c.ItemID)
			if err != nil && err != ErrNotFound {
				return nil, err
			}
			ok = err == nil && it.Published && !it.SoldOut && it.Service != nil && it.Service.OnlineBookable
			bookable[c.ItemID] = ok
		}
		if !ok {
			continue
		}
		out.Classes = append(out.Classes, MeetupPickClass{SessionID: c.ID, Name: c.Name, StartsAt: c.StartsAt, EndsAt: c.EndsAt,
			OnlineSeats: c.OnlineSeats, Online: c.Online, Price: c.Price, Currency: currency, Staff: c.StaffName})
	}
	rows, err = a.DB.Query(ctx, `SELECT code, place_name, serve_at FROM group_runs WHERE branch_id=$1 AND status='open'
		ORDER BY serve_at, id LIMIT $2`, branchID, meetupPicksMax)
	if err != nil {
		return nil, err
	}
	if out.Runs, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MeetupPickRun]); err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_groups WHERE brand_id=$1 AND kind='fan' AND status='active' AND meetup_id IS NULL)`, br.ID).Scan(&out.Fans)
	return out, err
}

// brandMeetupsMax: the store page shows so many of its meetups to come
const brandMeetupsMax = 6

// brandMeetups are a brand's own meetups to come that anyone may see, out
// in its post: the store page's "近期活动" above its posts.
func (a *App) brandMeetups(ctx context.Context, brandID, viewer int64) ([]*MeetupCard, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+meetupCols+meetupFrom+` WHERE m.host_kind = 'brand' AND m.brand_id = $1
		AND m.status IN ('open', 'on') AND m.ends_at > now() AND m.audience = 'public' AND p.status = 'published'
		ORDER BY m.starts_at, m.id LIMIT $2`, brandID, brandMeetupsMax)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanMeetup)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	out := make([]*MeetupCard, len(list))
	for i, m := range list {
		out[i] = m.card()
	}
	return out, dressMeetupCards(ctx, a.DB, list, out, viewer)
}

// ---- what a store's meetup brought (HZ48) ----

// MeetupStats is what a store's meetup brought, read now: its post seen and
// opened; who signed up, was interested, checked in, got the coupon and
// used it; those who went and ordered at the brand from its start to 7
// days after its end, the orders finished and their total (in the store's
// money now, as a post's are). Nothing here is kept, nor changes an order.
type MeetupStats struct {
	Views      int    `json:"views"`
	Opens      int    `json:"opens"`
	Going      int    `json:"going"`
	Interested int    `json:"interested"`
	Arrived    int    `json:"arrived"`
	Coupons    int    `json:"coupons"`
	Used       int    `json:"used"`
	Buyers     int    `json:"buyers"`
	Orders     int    `json:"orders"`
	Amount     int64  `json:"amount"`
	Currency   string `json:"currency"`
}

// meetupOrderDays: orders this long after a meetup are what it brought (HZ48)
const meetupOrderDays = 7

func (a *App) StoreMeetupStats(ctx context.Context, branchID, id int64) (*MeetupStats, error) {
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if !asStore(branchID, 0).hosts(m) {
		return nil, errMeetupNotHost
	}
	out := &MeetupStats{Going: m.Going, Interested: m.Interested}
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(views), 0)::int, coalesce(sum(opens), 0)::int FROM post_stats_daily WHERE post_id=$1`,
		m.PostID).Scan(&out.Views, &out.Opens); err != nil {
		return nil, err
	}
	// people, their friends with them, as going counts them (review d70f746 B47b-20)
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(1 + p.plus) FILTER (WHERE p.arrived_at IS NOT NULL), 0)::int, count(p.coupon_id),
			count(*) FILTER (WHERE c.status = 'used')
		FROM meetup_people p LEFT JOIN customer_coupons c ON c.id = p.coupon_id
		WHERE p.meetup_id=$1 AND p.status = 'going'`, id).Scan(&out.Arrived, &out.Coupons, &out.Used); err != nil {
		return nil, err
	}
	// who went: checked in, or all going not marked 没来 when it had no
	// check-in (HZ71, wentSQL). None checked in where it was held is nobody
	// (review d70f746 B47b-14). A class's own seats are what it sold, not
	// what it brought: left out of a class's, and only of a class's (every
	// other meetup's orders were left out too: no session is not another one)
	if err := a.DB.QueryRow(ctx, `SELECT b.currency, count(DISTINCT o.customer_id)::int, count(o.id)::int,
			coalesce(sum(o.total) FILTER (WHERE o.currency = b.currency), 0)::bigint
		FROM branches b LEFT JOIN orders o ON o.branch_id = b.id AND o.brand_id = $3 AND o.completed_at IS NOT NULL
			AND o.created_at >= $4 AND o.created_at < $5 AND ($6::bigint = 0 OR o.class_session_id IS DISTINCT FROM $6)
			AND o.customer_id IN (SELECT x.customer_id FROM meetup_people x WHERE x.meetup_id = $2 AND x.status = 'going'
				AND (x.arrived_at IS NOT NULL OR NOT $7 AND (x.noshow_at IS NULL OR x.noshow_state = 'lifted')))
		WHERE b.id = $1 GROUP BY b.currency`, branchID, id, m.BrandID, m.StartsAt, m.EndsAt.AddDate(0, 0, meetupOrderDays), m.ClassID,
		m.Checkin).Scan(&out.Currency, &out.Buyers, &out.Orders, &out.Amount); err != nil {
		return nil, err
	}
	return out, nil
}

// ---- the coupon of checking in (HZ47, HZ64) ----

// meetupCoupon gives the store's coupon of a meetup to one who checked in:
// once a meetup (tried once, given or not), as the batch allows (its
// limits, its budget, issueCouponAt), and no more than CouponsDay a day
// from meetups. Not at sign-up: one would sign up for it and leave.
func (a *App) meetupCoupon(ctx context.Context, tx pgx.Tx, id, who int64) error {
	var batch, branchID, brandID int64
	var tried bool
	err := tx.QueryRow(ctx, `SELECT coalesce(m.coupon_batch_id, 0), coalesce(m.branch_id, 0), coalesce(m.brand_id, 0), p.coupon_at IS NOT NULL
		FROM meetups m JOIN meetup_people p ON p.meetup_id = m.id AND p.customer_id = $2
		WHERE m.id = $1 AND p.arrived_at IS NOT NULL FOR UPDATE OF p`, id, who).Scan(&batch, &branchID, &brandID, &tried)
	if isNoRows(err) || err == nil && (batch == 0 || tried) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE meetup_people SET coupon_at=now() WHERE meetup_id=$1 AND customer_id=$2`, id, who); err != nil {
		return err
	}
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return err
	}
	var today int
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM meetup_people WHERE customer_id=$1 AND coupon_id IS NOT NULL
			AND coupon_at > now() - interval '1 day'),
		EXISTS (SELECT 1 FROM coupon_batches WHERE id=$2 AND issuer='store' AND branch_id=$3 AND brand_id=$4
			AND source IN ('claim', 'group') AND status='active')`, who, batch, branchID, brandID).Scan(&today, &ok); err != nil {
		return err
	}
	if today >= mr.CouponsDay || !ok {
		return nil
	}
	b, err := readBranch(ctx, tx, branchID)
	if err != nil {
		return err
	}
	cid, err := issueCouponAt(ctx, tx, batch, who, b, brandID)
	if err != nil || cid == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE meetup_people SET coupon_id=$3 WHERE meetup_id=$1 AND customer_id=$2`, id, who, cid); err != nil {
		return err
	}
	return tellMeetup(ctx, tx, id, nil, "meetup.coupon", "签到领到一张券：%s", "You checked in and got a coupon: %s", who)
}

// ---- what a store's meetup shows (HZ43, HZ46, HZ47, HZ50, HZ53) ----

// MeetupClass is a class's meetup's session as signing up reads it (HZ51):
// the price from the class, the seats left online, whether its waitlist
// takes one now. The page adds nothing to the price (HZ65).
type MeetupClass struct {
	SessionID int64  `json:"session_id"`
	Name      string `json:"name"`
	Price     int64  `json:"price"`
	Currency  string `json:"currency"`
	Left      int    `json:"left"`
	WaitOpen  bool   `json:"wait_open"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// MeetupCoupon is the coupon checking in gives (HZ47): the store's own.
type MeetupCoupon struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Value     int64  `json:"value"`
	Threshold int64  `json:"threshold"`
	Currency  string `json:"currency"`
	ValidDays int    `json:"valid_days"`
	// Given: the one looking got it (Mine is in their coupons)
	Given bool `json:"given,omitempty"`
}

// dressStoreCards puts a store's brand's face and how many it held to
// their end on the cards of its meetups, and a class's price and seats left
// (HZ51: "₱800 · 剩 3 个名额").
func dressStoreCards(ctx context.Context, q Querier, rows []*meetupRow, cards []*MeetupCard) error {
	brands := []int64{}
	for _, m := range rows {
		if m.HostKind == "brand" {
			brands = append(brands, m.BrandID)
		}
	}
	if len(brands) == 0 {
		return nil
	}
	faces, err := brandFaces(ctx, q, brands)
	if err != nil {
		return err
	}
	held := map[int64]int{}
	if err := rowsEach(ctx, q, `SELECT brand_id, count(*)::int FROM meetups WHERE brand_id = ANY($1) AND status = 'done' GROUP BY brand_id`,
		[]any{brands}, func(r pgx.Rows) error {
			var id int64
			var n int
			if err := r.Scan(&id, &n); err != nil {
				return err
			}
			held[id] = n
			return nil
		}); err != nil {
		return err
	}
	for i, m := range rows {
		if m.HostKind != "brand" {
			continue
		}
		c := cards[i]
		c.Host, c.HostHeld = faces[m.BrandID], held[m.BrandID]
		if m.ClassID == 0 {
			continue
		}
		cl, err := meetupClassOf(ctx, q, m)
		if err != nil {
			return err
		}
		c.Class = cl
	}
	return nil
}

// meetupClassOf reads a class's meetup's session as it is now.
func meetupClassOf(ctx context.Context, q Querier, m *meetupRow) (*MeetupClass, error) {
	b, err := readBranch(ctx, q, m.BranchID)
	if err != nil {
		return nil, err
	}
	c, err := readClass(ctx, q, m.BranchID, m.ClassID)
	if err == ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &MeetupClass{SessionID: c.ID, Name: c.Name, Price: c.Price, Currency: b.Currency, Cancelled: c.Cancelled,
		Left: max(0, min(c.OnlineSeats-c.Online, c.Seats-c.Booked)), WaitOpen: c.waitOpen(b.booking(), time.Now())}
	return out, nil
}

// storeMeetupPage fills a store's meetup's page: its goods as cards (HZ46),
// the coupon of checking in (HZ47), the class (HZ50), its fans' group's
// way in once one signed up (HZ43); and a group order hung on any
// meetup (HZ53), for those who see it.
func (a *App) storeMeetupPage(ctx context.Context, m *meetupRow, s *meetupSeen, v CardViewer, lang string, out *MeetupPage) error {
	out.GoCode = m.GoCode
	if m.HostKind != "brand" {
		return nil
	}
	out.FanGroup = m.FanGroup
	if len(m.Items) > 0 {
		br, err := loadBrand(ctx, a.DB, m.BranchID, m.BrandID)
		if err != nil && err != ErrNotFound {
			return err
		}
		var b int64
		if br != nil && !br.IsMain {
			b = br.ID
		}
		refs := make([]CardRef, len(m.Items))
		for i, id := range m.Items {
			refs[i] = CardRef{K: "item", ID: id, B: b}
		}
		cvs, err := a.CardViews(ctx, v, refs, lang)
		if err != nil {
			return err
		}
		for _, c := range cvs {
			if c.State == "ok" || c.State == "sold_out" || c.State == "paused" {
				out.Items = append(out.Items, c)
			}
		}
	}
	if m.CouponBatch != 0 {
		var bt CouponBatch
		err := a.DB.QueryRow(ctx, `SELECT `+batchCols+` FROM coupon_batches WHERE id=$1`, m.CouponBatch).Scan(bt.scan()...)
		if err != nil && !isNoRows(err) {
			return err
		}
		if err == nil {
			name := bt.Name
			if lang != "" && !strings.HasPrefix(lang, "zh") && bt.NameEn != "" {
				name = bt.NameEn
			}
			out.Coupon = &MeetupCoupon{Name: name, Kind: bt.Kind, Value: bt.Value, Threshold: bt.Threshold, Currency: bt.Currency,
				ValidDays: bt.ValidDays}
			if v.CustomerID != 0 {
				if err := a.DB.QueryRow(ctx, `SELECT coupon_id IS NOT NULL FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`,
					m.ID, v.CustomerID).Scan(&out.Coupon.Given); err != nil && !isNoRows(err) {
					return err
				}
			}
		}
	}
	// the fans' group: its code, to those going (HZ43)
	if m.FanGroup && (s.role == "going" || s.host) {
		// the brand's code (/g/<code>): its group as the store's page gives it
		var code string
		err := a.DB.QueryRow(ctx, `SELECT c.code FROM group_codes c WHERE c.brand_id=$1 AND c.group_id IS NULL
			AND EXISTS (SELECT 1 FROM chat_groups g WHERE g.brand_id=$1 AND g.kind='fan' AND g.status='active' AND g.meetup_id IS NULL)`, m.BrandID).Scan(&code)
		if err != nil && !isNoRows(err) {
			return err
		}
		out.FanCode = code
	}
	return nil
}
