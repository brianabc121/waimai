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
	if len(q.Kinds) > 8 || len(q.Beds) > 4 {
		return ErrValidation("too many filters")
	}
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
		homes, err := a.houseAlertNew(ctx, customerID, x.PlazaID, x.Query.houseQuery(x.PlazaID), x.SeenAt)
		if err != nil {
			return nil, err
		}
		x.New = len(homes)
	}
	return list, nil
}

// houseAlertNew are the homes of a search first out after a time.
func (a *App) houseAlertNew(ctx context.Context, customerID, plazaID int64, q HouseQuery, since time.Time) ([]*HouseCard, error) {
	q.Viewer = customerID
	page, err := a.Houses(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []*HouseCard
	for _, h := range page.Homes {
		if h.Phase != "done" && h.FirstAt.After(since) {
			out = append(out, h)
		}
	}
	return out, nil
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

// houseAlertRound tells the searches kept and the wants of homes new to
// them (FY9, FY44), as if it were now: run with the homes' round.
func (a *App) houseAlertRound(ctx context.Context, now time.Time) (int, error) {
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	n := 0
	// the searches kept, with a home of their country first out since
	rows, err := a.DB.Query(ctx, `SELECT a.id, a.customer_id, a.plaza_id, a.query, a.name, a.seen_at, a.sent_day, a.sent_n
		FROM house_alerts a JOIN plazas p ON p.id = a.plaza_id JOIN customers c ON c.id = a.customer_id AND c.closed_at IS NULL
		WHERE EXISTS (SELECT 1 FROM house_listings h WHERE h.status='published' AND h.country_code = p.country_code
			AND h.first_published_at > a.seen_at) ORDER BY a.id LIMIT 500`)
	if err != nil {
		return 0, err
	}
	type due struct {
		id, customer, plaza int64
		q                   HouseAlertQuery
		name, cc            string
		seen                time.Time
		day                 *time.Time
		sent                int
		lat, lng            float64
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (due, error) {
		var d due
		var q []byte
		err := row.Scan(&d.id, &d.customer, &d.plaza, &q, &d.name, &d.seen, &d.day, &d.sent)
		_ = json.Unmarshal(q, &d.q)
		return d, err
	})
	if err != nil {
		return 0, err
	}
	// the middle of each city: the platform's, else that of its stores
	cities := map[int64]*plazaInfo{}
	for _, d := range list {
		city, seen := cities[d.plaza]
		if !seen {
			if city, err = circleOf(ctx, a.DB, d.plaza); err != nil {
				return 0, err
			}
			cities[d.plaza] = city
		}
		if city == nil {
			continue
		}
		d.cc, d.lat, d.lng = city.Country, city.Center[0], city.Center[1]
		if houseQuietNow(now, d.cc, d.lat, d.lng) {
			continue
		}
		loc, _ := time.LoadLocation(TimezoneOf(d.cc, d.lat, d.lng))
		if loc == nil {
			loc = time.UTC
		}
		ok, sent := houseTold(d.day, d.sent, r.AlertsDay, now.In(loc))
		if !ok {
			continue
		}
		homes, err := a.houseAlertNew(ctx, d.customer, d.plaza, d.q.houseQuery(d.plaza), d.seen)
		if err != nil {
			return n, err
		}
		if len(homes) == 0 {
			continue
		}
		name := d.name
		if name == "" {
			name = homesAlertName(d.q)
		}
		link := fmt.Sprintf("/homes?alert=%d", d.id)
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE house_alerts SET seen_at=now(), sent_day=$2, sent_n=$3 WHERE id=$1 AND seen_at=$4`,
				d.id, now.In(loc).Format(time.DateOnly), sent, d.seen)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return tell(ctx, tx, d.customer, Message{Kind: "community", Title: fmt.Sprintf("找房提醒：%d 套新房源", len(homes)),
				TitleEn: fmt.Sprintf("%d new homes for your search", len(homes)), Body: name, BodyEn: name, Link: link,
				Key: "homes.alert", Args: map[string]string{"n": fmt.Sprint(len(homes)), "name": name}})
		})
		if err != nil {
			return n, err
		}
		_ = a.pushCustomer(ctx, d.customer, PushMessage{TitleKey: "sys.push.homes.alert", Body: name, Tag: fmt.Sprintf("house-alert-%d", d.id), URL: link})
		n++
	}
	// the wants still open: the new homes that fit them (FY44)
	rows, err = a.DB.Query(ctx, `SELECT w.id, w.customer_id, coalesce(w.plaza_id, 0), w.code, w.deal, w.kinds, w.budget, coalesce(w.beds, -1), w.seen_at, w.sent_day, w.sent_n,
			w.country_code, w.lat, w.lng
		FROM house_wants w JOIN customers c ON c.id = w.customer_id AND c.closed_at IS NULL
		WHERE `+houseWantLiveSQL+` AND w.plaza_id IS NOT NULL AND EXISTS (SELECT 1 FROM house_listings h WHERE h.status='published' AND h.country_code = w.country_code
			AND h.deal = w.deal AND h.first_published_at > w.seen_at) ORDER BY w.id LIMIT 500`)
	if err != nil {
		return n, err
	}
	type want struct {
		id, customer, plaza int64
		code, deal, cc      string
		kinds               []string
		budget              int64
		beds                int
		seen                time.Time
		day                 *time.Time
		sent                int
		lat, lng            float64
	}
	wants, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (want, error) {
		var w want
		return w, row.Scan(&w.id, &w.customer, &w.plaza, &w.code, &w.deal, &w.kinds, &w.budget, &w.beds, &w.seen, &w.day, &w.sent, &w.cc, &w.lat, &w.lng)
	})
	if err != nil {
		return n, err
	}
	for _, w := range wants {
		if houseQuietNow(now, w.cc, w.lat, w.lng) {
			continue
		}
		loc, _ := time.LoadLocation(TimezoneOf(w.cc, w.lat, w.lng))
		if loc == nil {
			loc = time.UTC
		}
		ok, sent := houseTold(w.day, w.sent, r.AlertsDay, now.In(loc))
		if !ok {
			continue
		}
		q := HouseQuery{PlazaID: w.plaza, Tab: w.deal, Kinds: w.kinds, MaxPrice: w.budget}
		if w.beds >= 0 {
			for b := min(w.beds, 3); b <= 3; b++ {
				q.Beds = append(q.Beds, b)
			}
		}
		homes, err := a.houseAlertNew(ctx, w.customer, w.plaza, q, w.seen)
		if err != nil {
			return n, err
		}
		if len(homes) == 0 {
			continue
		}
		link := "/homes/wanted/" + w.code + "?fit=1"
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE house_wants SET seen_at=now(), sent_day=$2, sent_n=$3 WHERE id=$1 AND seen_at=$4`,
				w.id, now.In(loc).Format(time.DateOnly), sent, w.seen)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return tell(ctx, tx, w.customer, Message{Kind: "community", Title: fmt.Sprintf("有 %d 套新房源符合你的求租求购", len(homes)),
				TitleEn: fmt.Sprintf("%d new homes fit what you look for", len(homes)), Body: homes[0].Title, BodyEn: homes[0].Title, Link: link,
				Key: "homes.want_fit", Args: map[string]string{"n": fmt.Sprint(len(homes)), "title": homes[0].Title}})
		})
		if err != nil {
			return n, err
		}
		_ = a.pushCustomer(ctx, w.customer, PushMessage{TitleKey: "sys.push.homes.alert", Body: homes[0].Title, Tag: "house-want-" + w.code, URL: link})
		n++
	}
	return n, nil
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
	err := a.DB.QueryRow(ctx, `SELECT plaza_id, deal, kinds, budget, coalesce(beds, -1) FROM house_wants WHERE code=$1 AND customer_id=$2 AND status <> 'deleted'`,
		code, customerID).Scan(&plaza, &deal, &kinds, &budget, &beds)
	if isNoRows(err) {
		return nil, errHouseWantNotFound
	}
	if err != nil {
		return nil, err
	}
	q := HouseQuery{Viewer: customerID, PlazaID: plaza, Tab: deal, Kinds: kinds, MaxPrice: budget}
	if beds >= 0 {
		for b := min(beds, 3); b <= 3; b++ {
			q.Beds = append(q.Beds, b)
		}
	}
	page, err := a.Houses(ctx, q)
	if err != nil {
		return nil, err
	}
	out := []*HouseCard{}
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
