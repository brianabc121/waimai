package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Getting in touch about a home (docs/HOMES_DESIGN.md §8): 聊一聊, the
// conversation of a home (deal_threads kind house, one per home and asker,
// the conversations of listings' way: the warnings under a message that
// looks like a scam, no links, pictures and videos, blocking, reporting);
// 看电话, the number its owner gives, one home at a time to those signed
// in; keeping a home (收藏); reporting one (FY63).

var errNotHouseDeal = Err(http.StatusNotFound, "DEAL_NOT_FOUND", "no such conversation")

// StartHouseDeal opens the conversation of a home with the asker's first
// message, or writes in the one they have (FY33).
func (a *App) StartHouseDeal(ctx context.Context, customerID int64, code string, in DealIn) (*StartedDeal, error) {
	if !houseCodeOK(code) {
		return nil, errHouseNotFound
	}
	tags, err := a.dealText(ctx, &in)
	if err != nil {
		return nil, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &StartedDeal{SentDeal: SentDeal{Tips: []string{}}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var id, owner, store int64
		var status, phase, country string
		var plazaID *int64
		var current, live bool
		err := tx.QueryRow(ctx, `SELECT id, coalesce(customer_id, 0), coalesce(branch_id, 0), status, phase, country_code, plaza_id, expires_at > now(),
				branch_id IS NULL OR `+houseStoreLiveSQL+` FROM house_listings h WHERE code=$1
			FOR NO KEY UPDATE`, code).Scan(&id, &owner, &store, &status, &phase, &country, &plazaID, &current, &live)
		if isNoRows(err) || err == nil && (owner == 0 && store == 0 || !live) {
			return errHouseNotFound
		}
		if err != nil {
			return err
		}
		if owner == customerID {
			return ErrValidation("this is your own home")
		}
		var threadID int64
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT id FROM deal_threads WHERE house_id=$1 AND customer_id=$2), 0)`, id, customerID).
			Scan(&threadID); err != nil {
			return err
		}
		isNew := threadID == 0
		if isNew {
			if err := a.mayStartHouseDeal(ctx, tx, r, cr, customerID, owner, status, phase, country, plazaID, current); err != nil {
				return err
			}
			// a person's home: the two of them; a store's: the asker and the store (FY54)
			if err := tx.QueryRow(ctx, `INSERT INTO deal_threads (kind, house_id, customer_id, seller_id, branch_id, delete_at)
				VALUES ('house', $1, $2, nullif($3, 0), nullif($4, 0), now() + make_interval(days => $5)) RETURNING id`,
				id, customerID, owner, store, rules.DealKeepDays).Scan(&threadID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE house_listings SET chats = chats + 1 WHERE id=$1`, id); err != nil {
				return err
			}
		}
		t, err := loadDealThread(ctx, tx, threadID, true)
		if err != nil {
			return err
		}
		out.ID = threadID
		m := dealMsg{Kind: "text", Body: in.Body, Lang: in.Lang, Client: in.ClientID, Reply: in.Reply}
		if isNew {
			m.AlertKey = "new_deal"
		}
		return a.sendDealIn(ctx, tx, rules, DealParty{CustomerID: customerID}, t, m, tags, &out.SentDeal)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// mayStartHouseDeal checks one may ask about a home now: it is out, the
// two did not block each other, the country is open, the platform did not
// stop them, the city is not read only, the counts of the day.
func (a *App) mayStartHouseDeal(ctx context.Context, tx pgx.Tx, r HouseRules, cr CommunityRules, customerID, owner int64,
	status, phase, country string, plazaID *int64, current bool) error {
	switch {
	case status == "removed" || status == "deleted" || status == "pending":
		return errHouseNotFound
	case status != "published" || (phase != "open" && phase != "talking") || !current:
		return errHouseEnded
	case cr.Paused:
		return errCommunityPaused
	}
	if owner != 0 {
		var blocked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
			customerID, owner).Scan(&blocked); err != nil {
			return err
		}
		if blocked {
			return errHouseNotFound
		}
	}
	if err := houseTalksOn(ctx, tx, country, plazaID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house:' || $1::bigint::text))`, customerID); err != nil {
		return err
	}
	w, err := a.houseWriter(ctx, tx, customerID)
	if err != nil {
		return err
	}
	switch {
	case w.off:
		return errCommunityOff
	case w.offUntil != nil:
		return errHouseStopped(*w.offUntil)
	}
	paused, err := dealPaused(ctx, tx, customerID)
	if err != nil {
		return err
	}
	if paused {
		return errDealPaused
	}
	limit := r.ChatsDay
	if w.newbie(r) {
		limit = r.ChatsNew
	}
	// those they opened: one a lister opened to answer their want is not theirs
	// (review bea0966 B51c-15)
	var today int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM deal_threads WHERE customer_id=$1 AND kind='house' AND house_want_id IS NULL
			AND opened_at > now() - interval '1 day'`,
		customerID).Scan(&today); err != nil {
		return err
	}
	if today >= limit {
		return errDailyLimit("house_chats", limit)
	}
	return nil
}

// houseTalksOn: new conversations about homes start in this country and this
// city (FY72, a city kept read only), whoever starts them: one who asks about
// a home, or a lister who answers a want.
func houseTalksOn(ctx context.Context, tx pgx.Tx, country string, plazaID *int64) error {
	c, err := houseCountry(ctx, tx, country)
	if err != nil {
		return err
	}
	switch c.Mode {
	case "off":
		return errHouseOff
	case "view":
		return errHouseView
	}
	if plazaID == nil {
		return nil
	}
	place, err := loadPlaza(ctx, tx, *plazaID)
	if err != nil && err != errPlazaNotFound {
		return err
	}
	if place != nil && place.State() == "readonly" {
		return errPlazaReadonly(place.Name)
	}
	return nil
}

// HousePin is the home a conversation is about, pinned on top (FY33).
type HousePin struct {
	Code     string     `json:"code"`
	Deal     string     `json:"deal"`
	BizDeal  string     `json:"biz_deal,omitempty"` // a shop's: rented and handed over are priced by the month
	Kind     string     `json:"kind"`
	Title    string     `json:"title"`
	Price    int64      `json:"price"`
	Currency string     `json:"currency"`
	Phase    string     `json:"phase"`
	Cover    *PostPhoto `json:"cover,omitempty"`
	Gone     bool       `json:"gone,omitempty"`
}

const housePinCols = `h.code, h.deal, h.biz_deal, h.kind, h.title, h.price, h.currency, h.phase, h.photos || h.renders, h.status, h.expires_at > now()`

func (pin *HousePin) fill(photos []byte, status string, current bool) {
	var list []PostPhoto
	_ = json.Unmarshal(photos, &list)
	pin.Gone = status == "removed" || status == "deleted"
	if len(list) > 0 && !pin.Gone {
		c := list[0]
		pin.Cover = &c
	}
	if (pin.Phase == "open" || pin.Phase == "talking") && !current {
		pin.Phase = "expired"
	}
}

func scanHousePin(r pgx.Row, pin *HousePin) error {
	var photos []byte
	var status string
	var current bool
	if err := r.Scan(&pin.Code, &pin.Deal, &pin.BizDeal, &pin.Kind, &pin.Title, &pin.Price, &pin.Currency, &pin.Phase, &photos, &status, &current); err != nil {
		return err
	}
	pin.fill(photos, status, current)
	return nil
}

// houseDeals are a customer's conversations of homes, asking and asked,
// for MyDeals (market_deal.go).
func (a *App) houseDeals(ctx context.Context, customerID int64) ([]*DealRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT t.id, t.customer_id, coalesce(t.seller_id, 0), t.last_text, t.last_sender, t.last_at, t.customer_unread, t.other_unread,
			t.closes_at IS NULL OR t.closes_at > now(), t.customer_blocked_at IS NOT NULL, t.other_blocked_at IS NOT NULL, `+housePinCols+`, t.last_sealed,
			CASE WHEN t.branch_id IS NOT NULL THEN coalesce(h.brand_id, 0) ELSE 0 END
		FROM deal_threads t JOIN house_listings h ON h.id = t.house_id
		WHERE t.kind='house' AND (t.customer_id=$1 OR t.seller_id=$1) AND (t.closes_at IS NULL OR t.closes_at > now() - interval '30 days')
		ORDER BY t.last_at DESC LIMIT 200`, customerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*DealRow, error) {
		d := &DealRow{Kind: "house", House: &HousePin{}}
		var asker, owner int64
		var cu, ou int
		var cb, ob, current bool
		var photos, sealed []byte
		var status string
		pin := d.House
		err := r.Scan(&d.ID, &asker, &owner, &d.LastText, &d.LastSender, &d.LastAt, &cu, &ou, &d.Open, &cb, &ob,
			&pin.Code, &pin.Deal, &pin.BizDeal, &pin.Kind, &pin.Title, &pin.Price, &pin.Currency, &pin.Phase, &photos, &status, &current, &sealed, &d.otherBrand)
		if err != nil {
			return nil, err
		}
		d.LastText = a.lastWords(ctx, "deal_threads", d.ID, d.LastText, sealed)
		pin.fill(photos, status, current)
		if asker == customerID {
			d.Side, d.Unread, d.Blocked, d.otherID = "buyer", cu, cb, owner
			d.LastSender = map[string]string{"customer": "me", "other": "them"}[d.LastSender]
		} else {
			d.Side, d.Unread, d.Blocked, d.otherID = "seller", ou, ob, asker
			d.LastSender = map[string]string{"customer": "them", "other": "me"}[d.LastSender]
		}
		return d, nil
	})
}

// runHouseAlert reminds a side of a home's conversation on their devices.
func (a *App) runHouseAlert(ctx context.Context, t *dealThread, j dealAlertJob) error {
	var custUnread, otherUnread int
	var title string
	if err := a.DB.QueryRow(ctx, `SELECT t.customer_unread, t.other_unread, h.title FROM deal_threads t JOIN house_listings h ON h.id = t.house_id
		WHERE t.id=$1`, t.ID).Scan(&custUnread, &otherUnread, &title); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	to, unread, blocked, key := t.CustomerID, custUnread, t.CustBlocked, "sys.push.homes.owner_wrote"
	if j.To == "other" {
		to, unread, blocked, key = t.SellerID, otherUnread, t.OtherBlocked, "sys.push.homes.asker_wrote"
	}
	switch j.Key {
	case "viewing": // 约看房 (homes_viewings.go)
		key = "sys.push.homes.viewing"
	case "viewing_soon": // to a store: a visitor comes in two hours
		key = "sys.push.homes.viewing_soon"
	case "house_want": // a home for one's want (homes_wants.go)
		key = "sys.push.homes.want_answer"
	}
	if j.To == "other" && t.BranchID != 0 {
		// a store's home: who handles it, else those who may list homes there
		if blocked || unread == 0 && j.Key != "new_deal" && j.Key != "viewing_soon" {
			return nil
		}
		if j.Key == "new_deal" {
			key = "sys.push.homes.new_deal"
		}
		return a.pushHouseStore(ctx, t, PushMessage{TitleKey: key, Body: title, Tag: fmt.Sprintf("deal-%d", t.ID),
			URL: fmt.Sprintf("/merchant/homes/talks?t=%d", t.ID)})
	}
	if to == 0 || blocked {
		return nil
	}
	if j.Key == "new_deal" {
		key = "sys.push.homes.new_deal"
	} else if unread == 0 {
		return nil
	}
	return a.pushConv(ctx, to, InboxDeal, t.ID, PushMessage{TitleKey: key, Body: title, Tag: fmt.Sprintf("deal-%d", t.ID), URL: fmt.Sprintf("/me/deals/%d", t.ID)})
}

// pushHouseStore reminds the store of a message about one of its homes: the
// member of staff who handles it when they have a device, else those of the
// store who may list homes.
func (a *App) pushHouseStore(ctx context.Context, t *dealThread, m PushMessage) error {
	var agent int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(h.agent_user_id, 0) FROM deal_threads t JOIN house_listings h ON h.id = t.house_id WHERE t.id=$1`, t.ID).
		Scan(&agent); err != nil {
		return err
	}
	users, err := permUsers(ctx, a.DB, t.BranchID, PermHouseWrite)
	if err != nil {
		return err
	}
	if agent != 0 {
		var reach bool
		// still working here, as permUsers asks of the others (review bea0966 B51c-20)
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id=$1)
			AND EXISTS (SELECT 1 FROM user_branch_roles r JOIN users u ON u.id = r.user_id WHERE r.user_id=$1 AND r.branch_id=$2
				AND u.active AND u.deleted_at IS NULL)`, agent, t.BranchID).Scan(&reach); err != nil {
			return err
		}
		if reach {
			users = []int64{agent}
		}
	}
	for _, u := range users {
		// one that fails does not keep the others from hearing
		if err := a.sendPush(ctx, pushJob{UserID: u, Message: m}); err != nil && err != ErrNotFound {
			log.Printf("home push: conversation %d, user %d: %v", t.ID, u, err)
		}
	}
	return nil
}

// ---- the number, one home at a time (FY34) ----

// HouseNumber is the number a home's owner gives, and the apps it is on.
type HouseNumber struct {
	Phone      string            `json:"phone"`
	Messengers map[string]string `json:"messengers"`
	// Left: numbers they may still look at today
	Left *int `json:"left,omitempty"`
}

type houseStopErr struct{ until time.Time }

func (e *houseStopErr) Error() string { return "homes: numbers looked at too fast" }

// RevealHouse shows a home's number to one signed in: RevealsDay homes a
// day (the same one again that day is free, apart from the directory's);
// RevealsHour in an hour and they see none for RevealStopHours. Who saw
// which is kept 30 days only to stop numbers being copied (§16).
func (a *App) RevealHouse(ctx context.Context, customerID int64, code string) (*HouseNumber, error) {
	if !houseCodeOK(code) {
		return nil, errHouseNotFound
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	var out *HouseNumber
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var owner *int64
		var status, phase, phone string
		var msgrs []byte
		var show, current, live bool
		err := tx.QueryRow(ctx, `SELECT id, customer_id, status, phase, phone, messengers, show_phone, expires_at > now(),
				`+houseOpenSQL+` FROM house_listings h WHERE code=$1`, code).
			Scan(&id, &owner, &status, &phase, &phone, &msgrs, &show, &current, &live)
		if isNoRows(err) {
			return errHouseNotFound
		}
		if err != nil {
			return err
		}
		num := &HouseNumber{Phone: phone, Messengers: map[string]string{}}
		_ = json.Unmarshal(msgrs, &num.Messengers)
		if owner != nil && *owner == customerID && status != "deleted" {
			out = num
			return nil
		}
		if status != "published" || (phase != "open" && phase != "talking") || !current || !show || phone == "" || !live {
			return errHouseNotFound
		}
		if owner != nil {
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
				customerID, *owner).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return errHouseNotFound
			}
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house_reveal:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		var stop *time.Time
		var seen bool
		var today, hour int
		err = tx.QueryRow(ctx, `SELECT (SELECT house_reveal_stop FROM community_profiles WHERE customer_id=$1),
				EXISTS (SELECT 1 FROM house_reveals WHERE customer_id=$1 AND house_id=$2 AND day = current_date),
				(SELECT count(*) FROM house_reveals WHERE customer_id=$1 AND day = current_date),
				(SELECT count(*) FROM house_reveals WHERE customer_id=$1 AND at > now() - interval '1 hour')`, customerID, id).Scan(&stop, &seen, &today, &hour)
		if err != nil {
			return err
		}
		if seen {
			left := max(0, r.RevealsDay-today)
			num.Left, out = &left, num
			return nil
		}
		if stop != nil && stop.After(time.Now()) {
			return ErrD(http.StatusTooManyRequests, "HOUSE_REVEAL_STOP", "too many numbers looked at; try again later", map[string]any{"until": stop})
		}
		if hour >= r.RevealsHour {
			// kept, though the answer is no: it says why to the next ask too
			return &houseStopErr{until: time.Now().Add(time.Duration(r.RevealStopHours) * time.Hour)}
		}
		if today >= r.RevealsDay {
			return ErrD(http.StatusTooManyRequests, "HOUSE_REVEAL_LIMIT", fmt.Sprintf("%d numbers a day; more tomorrow", r.RevealsDay),
				map[string]any{"max": r.RevealsDay})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO house_reveals (customer_id, house_id, day) VALUES ($1, $2, current_date) ON CONFLICT DO NOTHING`,
			customerID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE house_listings SET reveals = reveals + 1 WHERE id=$1`, id); err != nil {
			return err
		}
		left := max(0, r.RevealsDay-today-1)
		num.Left, out = &left, num
		return nil
	})
	if err != nil {
		var stopped *houseStopErr
		if errors.As(err, &stopped) {
			// the stop is kept: done outside the refused transaction. One who
			// never used the community has no profile yet: it is made (review
			// bea0966 B51c-5: the stop of a day was not kept for them)
			if _, xerr := communityProfile(ctx, a.DB, customerID); xerr != nil {
				return nil, xerr
			}
			if _, xerr := a.DB.Exec(ctx, `UPDATE community_profiles SET house_reveal_stop=$2 WHERE customer_id=$1`, customerID, stopped.until); xerr != nil {
				return nil, xerr
			}
			return nil, ErrD(http.StatusTooManyRequests, "HOUSE_REVEAL_STOP", "too many numbers looked at; try again later",
				map[string]any{"until": stopped.until})
		}
		return nil, err
	}
	return out, nil
}

// ---- keeping a home (收藏) ----

// FavHouse keeps a home, or lets it go; the count shows to its owner.
func (a *App) FavHouse(ctx context.Context, customerID int64, code string, on bool) error {
	if !houseCodeOK(code) {
		return errHouseNotFound
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var status string
		if err := tx.QueryRow(ctx, `SELECT id, status FROM house_listings WHERE code=$1`, code).Scan(&id, &status); isNoRows(err) {
			return errHouseNotFound
		} else if err != nil {
			return err
		}
		if !on {
			_, err := tx.Exec(ctx, `WITH d AS (DELETE FROM house_favs WHERE house_id=$1 AND customer_id=$2 RETURNING 1)
				UPDATE house_listings SET favs = greatest(favs - (SELECT count(*) FROM d), 0) WHERE id=$1`, id, customerID)
			return err
		}
		if status != "published" && status != "folded" {
			return errHouseNotFound
		}
		_, err := tx.Exec(ctx, `WITH i AS (INSERT INTO house_favs (house_id, customer_id) VALUES ($1, $2) ON CONFLICT DO NOTHING RETURNING 1)
			UPDATE house_listings SET favs = favs + (SELECT count(*) FROM i) WHERE id=$1`, id, customerID)
		return err
	})
}

// MyHouseFavs are the homes a customer keeps, newest kept first; those
// taken down are left out, those ended say so.
func (a *App) MyHouseFavs(ctx context.Context, customerID int64) ([]*HouseCard, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+houseCardCols+`, h.status, h.expires_at > now() FROM house_favs f JOIN house_listings h ON h.id = f.house_id
		WHERE f.customer_id=$1 AND h.status IN ('published', 'folded') ORDER BY f.created_at DESC LIMIT 200`, customerID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*HouseCard, error) {
		var status string
		var current bool
		c, err := scanHouseCardWith(r, &status, &current)
		if err != nil {
			return nil, err
		}
		if (c.Phase == "open" || c.Phase == "talking") && !current {
			c.Phase = "expired"
		}
		return c, nil
	})
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []*HouseCard{}
	}
	return list, dressHouses(ctx, a.DB, customerID, list)
}

// ---- reporting (FY63) ----

// houseReasons are what a report on a home can say (FY63): it does not
// exist or its pictures are not of it (fake), money asked first (fee), a
// bait price (untrue), an agent passing for its owner (impersonate), let
// already (sold), not to be listed (banned), discrimination, harassment,
// someone's details, other.
var houseReasons = []string{"fake", "fee", "untrue", "impersonate", "sold", "banned", "discrim", "harass", "privacy", "other"}

// houseFoldReasons: FoldReports people saying one of these in 30 days fold
// the home until the platform looks (FY63).
var houseFoldReasons = []string{"fake", "fee", "impersonate"}

// houseReported folds a home that FoldReports people said does not exist,
// asked money first or is an agent's, in 30 days.
func houseReported(ctx context.Context, tx pgx.Tx, t *modTarget, caseID int64) error {
	if t.Status != "published" {
		return nil
	}
	r, err := houseRules(ctx, tx)
	if err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(DISTINCT customer_id) FROM content_reports WHERE target_kind='house' AND target_id=$1
		AND reason = ANY($2) AND created_at > now() - interval '30 days'`, t.ID, houseFoldReasons).Scan(&n); err != nil {
		return err
	}
	if n < r.FoldReports {
		return nil
	}
	if err := setTargetStatus(ctx, tx, t, "folded"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE moderation_cases SET priority=1 WHERE id=$1`, caseID)
	return err
}

// HouseIDOf is the id of a home by its link, for a report.
func (a *App) HouseIDOf(ctx context.Context, code string) (int64, error) {
	if !houseCodeOK(code) {
		return 0, errHouseNotFound
	}
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM house_listings WHERE code=$1 AND status <> 'deleted'`, code).Scan(&id)
	if isNoRows(err) {
		return 0, errHouseNotFound
	}
	return id, err
}
