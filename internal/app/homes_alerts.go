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

// 找房提醒 and 降价提醒 (docs/HOMES_DESIGN.md FY9, FY44, FY49). A search of
// the channel is kept (five a person) and the homes first out after it was
// last looked at are told, three times a day at most and not at night in
// the city; one who wants a home hears of the new ones that fit it the
// same way; those who keep a home hear it got cheaper, once in 7 days.

// HouseAlertQuery is the filters of the channel a search keeps.
type HouseAlertQuery struct {
	Tab       string   `json:"tab,omitempty"`
	BizDeal   string   `json:"biz_deal,omitempty"`
	Kinds     []string `json:"kinds,omitempty"`
	MinPrice  int64    `json:"min_price,omitempty"`
	MaxPrice  int64    `json:"max_price,omitempty"`
	Beds      []int    `json:"beds,omitempty"`
	Furnish   string   `json:"furnish,omitempty"`
	Pets      bool     `json:"pets,omitempty"`
	Cook      bool     `json:"cook,omitempty"`
	Short     bool     `json:"short,omitempty"`
	MoveBy    string   `json:"move_by,omitempty"`
	Video     bool     `json:"video,omitempty"`
	ForeignOK bool     `json:"foreign_ok,omitempty"`
	Checked   bool     `json:"checked,omitempty"`
	Q         string   `json:"q,omitempty"`
}

func (q *HouseAlertQuery) clean() error {
	if q.Tab != "sale" && q.Tab != "biz" {
		q.Tab = "rent"
	}
	if q.Tab != "biz" || !slices.Contains(houseBizDeals, q.BizDeal) {
		q.BizDeal = ""
	}
	// only what the channel filters by: it is read back every round (review
	// bea0966 B51c-27)
	known := map[string][]string{"rent": houseRentKinds, "sale": houseStoreSales, "biz": houseBizKinds}[q.Tab]
	q.Kinds = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(q.Kinds))), func(k string) bool { return !slices.Contains(known, k) })
	q.Beds = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(q.Beds))), func(b int) bool { return b < 0 || b > 3 })
	if q.MinPrice < 0 || q.MaxPrice < 0 || q.MaxPrice > 0 && q.MinPrice > q.MaxPrice {
		return ErrValidation("a price range from low to high")
	}
	if !slices.Contains([]string{"full", "half", "none"}, q.Furnish) {
		q.Furnish = ""
	}
	if !slices.Contains([]string{"now", "month", "next"}, q.MoveBy) {
		q.MoveBy = ""
	}
	q.Q = strings.TrimSpace(q.Q)
	if utf8.RuneCountInString(q.Q) > 40 {
		return ErrValidation("words of 40 characters at most")
	}
	return nil
}

func (q HouseAlertQuery) houseQuery(plazaID int64) HouseQuery {
	return HouseQuery{PlazaID: plazaID, Tab: q.Tab, BizDeal: q.BizDeal, Kinds: q.Kinds, MinPrice: q.MinPrice, MaxPrice: q.MaxPrice, Beds: q.Beds,
		Furnish: q.Furnish, Pets: q.Pets, Cook: q.Cook, Short: q.Short, MoveBy: q.MoveBy, Video: q.Video, ForeignOK: q.ForeignOK,
		Checked: q.Checked, Q: q.Q}
}

// HouseAlert is a search kept.
type HouseAlert struct {
	ID      int64           `json:"id"`
	PlazaID int64           `json:"plaza_id"`
	City    string          `json:"city"`
	Query   HouseAlertQuery `json:"query"`
	Name    string          `json:"name"`
	SeenAt  time.Time       `json:"seen_at"`
	At      time.Time       `json:"created_at"`
	// New: homes first out since it was last looked at
	New int `json:"new"`
}

var errHouseAlertNotFound = Err(http.StatusNotFound, "HOUSE_ALERT_NOT_FOUND", "no such search kept")

// HouseAlertIn is a search to keep.
type HouseAlertIn struct {
	PlazaID int64           `json:"plaza_id"`
	Query   HouseAlertQuery `json:"query"`
	Name    string          `json:"name"`
}

// KeepHouseSearch keeps a search of the channel (FY9), five at most.
func (a *App) KeepHouseSearch(ctx context.Context, customerID int64, in HouseAlertIn) (*HouseAlert, error) {
	if err := in.Query.clean(); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(in.Name) > 60 {
		return nil, ErrValidation("a name is 60 characters at most")
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	city, err := circleOf(ctx, a.DB, in.PlazaID)
	if err != nil {
		return nil, err
	}
	if city == nil {
		return nil, ErrValidation("pick a city")
	}
	q, _ := json.Marshal(in.Query)
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house_alerts:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM house_alerts WHERE customer_id=$1`, customerID).Scan(&n); err != nil {
			return err
		}
		if n >= r.AlertsMax {
			return ErrD(http.StatusConflict, "HOUSE_ALERTS_FULL", "five searches kept at most", map[string]any{"limit": r.AlertsMax})
		}
		return tx.QueryRow(ctx, `INSERT INTO house_alerts (customer_id, plaza_id, query, name) VALUES ($1,$2,$3,$4) RETURNING id`,
			customerID, in.PlazaID, q, in.Name).Scan(&id)
	})
	if err != nil {
		return nil, err
	}
	list, err := a.HouseSearches(ctx, customerID)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		if x.ID == id {
			return x, nil
		}
	}
	return nil, errHouseAlertNotFound
}

// HouseSearches are the searches a customer keeps, with how many homes are
// new to each.
func (a *App) HouseSearches(ctx context.Context, customerID int64) ([]*HouseAlert, error) {
	rows, err := a.DB.Query(ctx, `SELECT a.id, a.plaza_id, p.name, a.query, a.name, a.seen_at, a.created_at FROM house_alerts a JOIN plazas p ON p.id = a.plaza_id
		WHERE a.customer_id=$1 ORDER BY a.id`, customerID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*HouseAlert, error) {
		x := &HouseAlert{}
		var q []byte
		err := r.Scan(&x.ID, &x.PlazaID, &x.City, &q, &x.Name, &x.SeenAt, &x.At)
		_ = json.Unmarshal(q, &x.Query)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		homes, err := a.houseAlertNew(ctx, customerID, x.Query.houseQuery(x.PlazaID), x.SeenAt, time.Time{})
		if err != nil {
			return nil, err
		}
		x.New = len(homes)
	}
	return list, nil
}

// houseAlertNew are the homes of a search first out after a time (and, when
// there is one, not after until), the newest first: all of them, not those on the channel's first page (review bea0966
// B51c-18: 45 new ones were told as 20).
func (a *App) houseAlertNew(ctx context.Context, customerID int64, q HouseQuery, since, until time.Time) ([]*HouseCard, error) {
	q.Viewer, q.since, q.until = customerID, since, until
	s, err := a.houseSearch(ctx, &q, false)
	if err != nil {
		return nil, err
	}
	return s.list, nil
}

// SeeHouseSearch is a kept search opened: what is new to it is seen.
func (a *App) SeeHouseSearch(ctx context.Context, customerID, id int64) error {
	tag, err := a.DB.Exec(ctx, `UPDATE house_alerts SET seen_at=now() WHERE id=$1 AND customer_id=$2`, id, customerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errHouseAlertNotFound
	}
	return nil
}

// DropHouseSearch forgets a kept search.
func (a *App) DropHouseSearch(ctx context.Context, customerID, id int64) error {
	tag, err := a.DB.Exec(ctx, `DELETE FROM house_alerts WHERE id=$1 AND customer_id=$2`, id, customerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errHouseAlertNotFound
	}
	return nil
}

// houseQuietNow says whether it is night (22:00–08:00) at a place.
func houseQuietNow(now time.Time, cc string, lat, lng float64) bool {
	loc, err := time.LoadLocation(TimezoneOf(cc, lat, lng))
	if err != nil {
		loc = time.UTC
	}
	return inQuiet(now.In(loc).Hour(), 22, 8)
}

// houseTold counts a reminder of the day, the city's day: false when the
// day's are used up.
func houseTold(sentDay *time.Time, sentN, limit int, today time.Time) (bool, int) {
	if sentDay == nil || !houseSameDay(*sentDay, today) {
		return true, 1
	}
	if sentN >= limit {
		return false, sentN
	}
	return true, sentN + 1
}

func houseSameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// houseAlertPage: so many searches or wants are read at a time
const houseAlertPage = 500

// houseAlertRound tells the searches kept and the wants of homes new to
// them (FY9, FY44), as if it were now: run with the homes' round. Each is
// looked through up to a few minutes ago (looked_at): what fits is told, what
// does not is not read again for the same homes. seen_at is their owner's,
// when they last opened it (SeeHouseSearch).
//
// settle: a home's first_published_at is when its saving began, and it is
// seen once that ends: of two saved at once the one begun first may be seen
// last. Homes younger than settle are left for the next round, or the later
// one was looked through and the other never told of (review 1184f67 B51a-10).
func (a *App) houseAlertRound(ctx context.Context, now time.Time, settle time.Duration) (int, error) {
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	var upto time.Time
	if err := a.DB.QueryRow(ctx, `SELECT now() - $1::interval`, settle).Scan(&upto); err != nil {
		return 0, err
	}
	n, err := a.houseSearchRound(ctx, now, r, upto)
	if err != nil {
		return n, err
	}
	m, err := a.houseWantFitRound(ctx, now, r, upto)
	return n + m, err
}

// houseTellNow says whether one may be told now of new homes at a place: not
// at night, nor past the day's reminders; and which of the day's it would be.
func houseTellNow(now time.Time, r HouseRules, cc string, at LatLng, day *time.Time, sent int) (ok bool, today string, n int) {
	if houseQuietNow(now, cc, at[0], at[1]) {
		return false, "", 0
	}
	loc, _ := time.LoadLocation(TimezoneOf(cc, at[0], at[1]))
	if loc == nil {
		loc = time.UTC
	}
	ok, n = houseTold(day, sent, r.AlertsDay, now.In(loc))
	return ok, now.In(loc).Format(time.DateOnly), n
}

// houseSearchRound tells the searches kept, those with a home of their
// country first out since they were looked through, all of them page by page
// (review bea0966 B51c-4: past 500 that nothing fitted, the rest never were).
func (a *App) houseSearchRound(ctx context.Context, now time.Time, r HouseRules, upto time.Time) (int, error) {
	type due struct {
		id, customer, plaza int64
		q                   HouseAlertQuery
		name                string
		since               time.Time
		day                 *time.Time
		sent                int
	}
	n := 0
	// the middle of each city: the platform's, else that of its stores
	cities := map[int64]*plazaInfo{}
	for last := int64(0); ; {
		rows, err := a.DB.Query(ctx, `SELECT a.id, a.customer_id, a.plaza_id, a.query, a.name, greatest(a.seen_at, a.looked_at), a.sent_day, a.sent_n
			FROM house_alerts a JOIN plazas p ON p.id = a.plaza_id JOIN customers c ON c.id = a.customer_id AND c.closed_at IS NULL
			WHERE a.id > $1 AND EXISTS (SELECT 1 FROM house_listings h WHERE h.status='published' AND h.country_code = p.country_code
				AND h.first_published_at > greatest(a.seen_at, a.looked_at) AND h.first_published_at <= $3) ORDER BY a.id LIMIT $2`, last, houseAlertPage, upto)
		if err != nil {
			return n, err
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
			var d due
			var q []byte
			err := row.Scan(&d.id, &d.customer, &d.plaza, &q, &d.name, &d.since, &d.day, &d.sent)
			_ = json.Unmarshal(q, &d.q)
			return d, err
		})
		if err != nil {
			return n, err
		}
		for _, d := range list {
			last = d.id
			city, known := cities[d.plaza]
			if !known {
				if city, err = circleOf(ctx, a.DB, d.plaza); err != nil {
					return n, err
				}
				cities[d.plaza] = city
			}
			if city == nil {
				continue
			}
			ok, today, sent := houseTellNow(now, r, city.Country, *city.Center, d.day, d.sent)
			if !ok {
				continue
			}
			homes, err := a.houseAlertNew(ctx, d.customer, d.q.houseQuery(d.plaza), d.since, upto)
			if err != nil {
				return n, err
			}
			if len(homes) == 0 {
				if _, err := a.DB.Exec(ctx, `UPDATE house_alerts SET looked_at=greatest(looked_at, $2) WHERE id=$1`, d.id, upto); err != nil {
					return n, err
				}
				continue
			}
			name := d.name
			if name == "" {
				name = homesAlertName(d.q)
			}
			link, told := fmt.Sprintf("/homes?alert=%d", d.id), false
			err = a.inTx(ctx, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `UPDATE house_alerts SET looked_at=greatest(looked_at, $5), sent_day=$2, sent_n=$3
					WHERE id=$1 AND greatest(seen_at, looked_at)=$4`, d.id, today, sent, d.since, upto)
				if err != nil || tag.RowsAffected() == 0 {
					return err
				}
				told = true
				return tell(ctx, tx, d.customer, Message{Kind: "community", Title: fmt.Sprintf("找房提醒：%d 套新房源", len(homes)),
					TitleEn: fmt.Sprintf("%d new homes for your search", len(homes)), Body: name, BodyEn: name, Link: link,
					Key: "homes.alert", Args: map[string]string{"n": fmt.Sprint(len(homes)), "name": name}})
			})
			if err != nil {
				return n, err
			}
			if !told {
				continue // opened meanwhile
			}
			_ = a.pushCustomer(ctx, d.customer, PushMessage{TitleKey: "sys.push.homes.alert", Body: name, Tag: fmt.Sprintf("house-alert-%d", d.id), URL: link})
			n++
		}
		if len(list) < houseAlertPage {
			return n, nil
		}
	}
}

// houseWantFitRound tells the wants still open of the new homes that fit
// them (FY44), as houseSearchRound does the searches kept.
func (a *App) houseWantFitRound(ctx context.Context, now time.Time, r HouseRules, upto time.Time) (int, error) {
	type want struct {
		id, customer, plaza int64
		code, deal, cc      string
		kinds               []string
		budget              int64
		beds, sent          int
		since               time.Time
		day                 *time.Time
		at                  LatLng
	}
	n := 0
	for last := int64(0); ; {
		rows, err := a.DB.Query(ctx, `SELECT w.id, w.customer_id, coalesce(w.plaza_id, 0), w.code, w.deal, w.kinds, w.budget, coalesce(w.beds, 0),
				greatest(w.seen_at, w.looked_at), w.sent_day, w.sent_n, w.country_code, w.lat, w.lng
			FROM house_wants w JOIN customers c ON c.id = w.customer_id AND c.closed_at IS NULL
			WHERE w.id > $1 AND `+houseWantLiveSQL+` AND w.plaza_id IS NOT NULL AND EXISTS (SELECT 1 FROM house_listings h WHERE h.status='published'
				AND h.country_code = w.country_code AND h.deal = w.deal AND h.first_published_at > greatest(w.seen_at, w.looked_at)
				AND h.first_published_at <= $3) ORDER BY w.id LIMIT $2`, last, houseAlertPage, upto)
		if err != nil {
			return n, err
		}
		wants, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (want, error) {
			var w want
			return w, row.Scan(&w.id, &w.customer, &w.plaza, &w.code, &w.deal, &w.kinds, &w.budget, &w.beds, &w.since, &w.day, &w.sent, &w.cc, &w.at[0], &w.at[1])
		})
		if err != nil {
			return n, err
		}
		for _, w := range wants {
			last = w.id
			ok, today, sent := houseTellNow(now, r, w.cc, w.at, w.day, w.sent)
			if !ok {
				continue
			}
			homes, err := a.houseAlertNew(ctx, w.customer, houseWantQuery(w.plaza, w.deal, w.kinds, w.budget, w.beds), w.since, upto)
			if err != nil {
				return n, err
			}
			if len(homes) == 0 {
				if _, err := a.DB.Exec(ctx, `UPDATE house_wants SET looked_at=greatest(looked_at, $2) WHERE id=$1`, w.id, upto); err != nil {
					return n, err
				}
				continue
			}
			link, told := "/homes/wanted/"+w.code+"?fit=1", false
			err = a.inTx(ctx, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `UPDATE house_wants SET looked_at=greatest(looked_at, $5), sent_day=$2, sent_n=$3
					WHERE id=$1 AND greatest(seen_at, looked_at)=$4`, w.id, today, sent, w.since, upto)
				if err != nil || tag.RowsAffected() == 0 {
					return err
				}
				told = true
				return tell(ctx, tx, w.customer, Message{Kind: "community", Title: fmt.Sprintf("有 %d 套新房源符合你的求租求购", len(homes)),
					TitleEn: fmt.Sprintf("%d new homes fit what you look for", len(homes)), Body: homes[0].Title, BodyEn: homes[0].Title, Link: link,
					Key: "homes.want_fit", Args: map[string]string{"n": fmt.Sprint(len(homes)), "title": homes[0].Title}})
			})
			if err != nil {
				return n, err
			}
			if !told {
				continue
			}
			_ = a.pushCustomer(ctx, w.customer, PushMessage{TitleKey: "sys.push.homes.alert", Body: homes[0].Title, Tag: "house-want-" + w.code, URL: link})
			n++
		}
		if len(wants) < houseAlertPage {
			return n, nil
		}
	}
}

// houseWantQuery is the channel's search of a want: at least the bedrooms it
// asks for, five too (review bea0966 B51c-10: told of homes of three).
func houseWantQuery(plaza int64, deal string, kinds []string, budget int64, beds int) HouseQuery {
	return HouseQuery{PlazaID: plaza, Tab: deal, Kinds: kinds, MaxPrice: budget, BedsMin: beds}
}

// homesAlertName is a search kept without a name, as its reminder says it.
func homesAlertName(q HouseAlertQuery) string {
	parts := []string{map[string]string{"rent": "租房", "sale": "买房", "biz": "商铺写字楼"}[q.Tab]}
	for _, k := range q.Kinds {
		if z := houseKindZh[k]; z != "" {
			parts = append(parts, z)
		}
	}
	if q.Q != "" {
		parts = append(parts, q.Q)
	}
	return strings.Join(parts, " · ")
}

// HouseFitWant are the homes that fit one's want (the reminder's link).
func (a *App) HouseFitWant(ctx context.Context, customerID int64, code string) ([]*HouseCard, error) {
	var plaza int64
	var deal string
	var kinds []string
	var budget int64
	var beds int
	err := a.DB.QueryRow(ctx, `SELECT coalesce(plaza_id, 0), deal, kinds, budget, coalesce(beds, 0) FROM house_wants WHERE code=$1 AND customer_id=$2 AND status <> 'deleted'`,
		code, customerID).Scan(&plaza, &deal, &kinds, &budget, &beds)
	if isNoRows(err) {
		return nil, errHouseWantNotFound
	}
	if err != nil {
		return nil, err
	}
	out := []*HouseCard{}
	if plaza == 0 {
		// its city is no more
		return out, nil
	}
	q := houseWantQuery(plaza, deal, kinds, budget, beds)
	q.Viewer = customerID
	page, err := a.Houses(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, h := range page.Homes {
		if h.Phase != "done" {
			out = append(out, h)
		}
	}
	return out, nil
}

// ---- 降价提醒 (FY49) ----

// houseCheaper tells those who keep a home that it got cheaper: once in 7
// days, never its lister, never one blocked either way.
func houseCheaper(ctx context.Context, tx pgx.Tx, id int64, code, title, currency string, was, now int64) error {
	var owner int64
	if err := tx.QueryRow(ctx, `UPDATE house_listings SET cut_told_at=now() WHERE id=$1 AND (cut_told_at IS NULL OR cut_told_at < now() - interval '7 days')
		RETURNING coalesce(customer_id, 0)`, id).Scan(&owner); isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT f.customer_id FROM house_favs f JOIN customers c ON c.id = f.customer_id AND c.closed_at IS NULL
		WHERE f.house_id=$1 AND f.customer_id <> $2
		  AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = f.customer_id AND k.blocked_id = $2)
			OR (k.customer_id = $2 AND k.blocked_id = f.customer_id))`, id, owner)
	if err != nil {
		return err
	}
	who, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	w, n := fmtMoney(was, currency), fmtMoney(now, currency)
	body := fmt.Sprintf("“%s” %s → %s", title, w, n)
	m := Message{Kind: "community", Title: "你收藏的房源降价了", TitleEn: "A home you saved got cheaper", Body: body, BodyEn: body, Link: "/homes/" + code,
		Key: "homes.cheaper", Args: map[string]string{"title": title, "was": w, "now": n}}
	for _, c := range who {
		if err := tell(ctx, tx, c, m); err != nil {
			return err
		}
	}
	return nil
}
