package app

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// 竞价推广's numbers (docs/MALL_ADS_DESIGN.md §10 数据, §12 总览, §14,
// §18.6): what a store's ads did, by day or by place, with the orders they
// brought (TG51); the month's bill (TG49); the platform's day; and the
// clicks that forget who clicked them after 13 months (TG59). Read only:
// amounts are what the clicks and the orders keep (their snapshots), none
// is worked out again.

// tgDataDays is the longest stretch the numbers are read for at once.
const tgDataDays = 92

// tgForgetAfter is how long a click keeps who clicked it (TG59).
const tgForgetAfter = "13 months"

// tgBrought is how long after a click an order counts as brought by it
// (TG51).
const tgBrought = 24 * time.Hour

// TgDataRow is the numbers of a day, or of a place (a kind and, in a
// search, a word), or all of them.
type TgDataRow struct {
	Day    string `json:"day,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Term   string `json:"term,omitempty"`
	Shows  int    `json:"shows"`
	Clicks int    `json:"clicks"`
	// Paid: the clicks paid for and not given back; Spent what they took
	Paid  int   `json:"paid"`
	Spent int64 `json:"spent"`
	// Avg: Spent ÷ Paid, half up; none without a paid click
	Avg *int64 `json:"avg"`
	// Orders brought (TG51) and what they come to now (their own total)
	Orders int   `json:"orders"`
	Amount int64 `json:"amount"`
	// Return: Amount ÷ Spent in hundredths, half up (投入产出比); none
	// without spending
	Return *int64 `json:"return"`
}

// TgData is a store's numbers over days, by day or by place.
type TgData struct {
	Currency string      `json:"currency"`
	From     string      `json:"from"`
	To       string      `json:"to"`
	By       string      `json:"by"`
	BrandID  int64       `json:"brand_id"`
	Rows     []TgDataRow `json:"rows"`
	Total    TgDataRow   `json:"total"`
}

// halfUp is a ÷ b rounded half up, for b > 0.
func halfUp(a, b int64) int64 { return (2*a + b) / (2 * b) }

func (r *TgDataRow) finish() {
	if r.Paid > 0 {
		v := halfUp(r.Spent, int64(r.Paid))
		r.Avg = &v
	}
	if r.Spent > 0 {
		v := halfUp(r.Amount*100, r.Spent)
		r.Return = &v
	}
}

// tgDays reads a stretch of the store's days: to is today when none, from
// is 6 days before to when none; at most tgDataDays.
func tgDays(from, to string, today time.Time) (time.Time, time.Time, error) {
	t := today
	if to != "" {
		var err error
		if t, err = time.Parse("2006-01-02", to); err != nil {
			return t, t, ErrValidation("a day is like 2026-12-25")
		}
	}
	f := t.AddDate(0, 0, -6)
	if from != "" {
		var err error
		if f, err = time.Parse("2006-01-02", from); err != nil {
			return f, t, ErrValidation("a day is like 2026-12-25")
		}
	}
	if f.After(t) {
		return f, t, ErrValidation("from is not after to")
	}
	if t.Sub(f) >= tgDataDays*24*time.Hour {
		return f, t, ErrValidation(fmt.Sprintf("at most %d days at once", tgDataDays))
	}
	return f, t, nil
}

// MerchantTgData is a store's ads over days (§10 数据), of a brand or all
// its brands, a row a day or a row a place: shown, clicked, paid for (not
// given back) and spent, and the orders they brought (TG51): a mall order
// of the brand, not refused or cancelled, by a customer who clicked its ad
// signed in (paid for or not) within the 24 hours before; the last such
// click brings it. Clicks of people not signed in bring none (who placed
// an order is an account).
func (a *App) MerchantTgData(ctx context.Context, branchID, brandID int64, from, to, by string) (*TgData, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	return a.tgData(ctx, tgScope{branch: branchID}, b, brandID, from, to, by)
}

// tgData is a store's data, or its head office's (its head office brands
// at all their outlets, brandID one of them; an order brought is one of
// the brand at any outlet, §18.7), in the days and currency of the store b.
func (a *App) tgData(ctx context.Context, sc tgScope, b *Branch, brandID int64, from, to, by string) (*TgData, error) {
	if by == "" {
		by = "day"
	}
	if by != "day" && by != "place" {
		return nil, ErrValidation("by is day or place")
	}
	loc := zoneOf(b.Timezone)
	today, _ := time.Parse("2006-01-02", time.Now().In(loc).Format("2006-01-02"))
	f, t, err := tgDays(from, to, today)
	if err != nil {
		return nil, err
	}
	out := &TgData{Currency: b.Currency, From: f.Format("2006-01-02"), To: t.Format("2006-01-02"), By: by, BrandID: brandID, Rows: []TgDataRow{}}
	keyOf := func(day, kind, term string) string {
		if by == "day" {
			return day
		}
		return kind + "\x00" + term
	}
	rows := map[string]*TgDataRow{}
	row := func(day, kind, term string) *TgDataRow {
		k := keyOf(day, kind, term)
		r := rows[k]
		if r == nil {
			r = &TgDataRow{}
			if by == "day" {
				r.Day = day
			} else {
				r.Kind, r.Term = kind, term
			}
			rows[k] = r
		}
		return r
	}
	if by == "day" { // every day of the stretch, even an empty one
		for d := f; !d.After(t); d = d.AddDate(0, 0, 1) {
			row(d.Format("2006-01-02"), "", "")
		}
	}
	brand := "true"
	args := []any{sc.id(), out.From, out.To, b.Currency}
	if brandID > 0 {
		brand = sc.brand(5)
		args = append(args, brandID)
	}
	err = rowsEach(ctx, a.DB, `SELECT s.day::text, s.kind, s.term, sum(s.shows)::int FROM tg_shows s JOIN tg_plans p ON p.id = s.plan_id
		WHERE `+sc.plans(1)+` AND s.day BETWEEN $2::date AND $3::date AND p.currency = $4 AND `+brand+` GROUP BY 1, 2, 3`, args, func(r pgx.Rows) error {
		var day, kind, term string
		var n int
		if err := r.Scan(&day, &kind, &term, &n); err != nil {
			return err
		}
		row(day, kind, term).Shows += n
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT c.day::text, c.kind, c.term, count(*)::int, (count(*) FILTER (WHERE c.charged AND c.backed_at IS NULL))::int,
			COALESCE(sum(c.price) FILTER (WHERE c.charged AND c.backed_at IS NULL), 0)::bigint
		FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id
		WHERE `+sc.clicks(1)+` AND c.day BETWEEN $2::date AND $3::date AND c.currency = $4 AND `+brand+` GROUP BY 1, 2, 3`, args, func(r pgx.Rows) error {
		var day, kind, term string
		var n, paid int
		var spent int64
		if err := r.Scan(&day, &kind, &term, &n, &paid, &spent); err != nil {
			return err
		}
		x := row(day, kind, term)
		x.Clicks += n
		x.Paid += paid
		x.Spent += spent
		return nil
	})
	if err != nil {
		return nil, err
	}
	// the orders brought: the clicks signed in of the stretch, and the
	// orders of their brands up to a day after it
	start := time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, loc)
	end := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	type click struct {
		at              time.Time
		day, kind, term string
	}
	clicks := map[string][]click{} // brand (a head office brand) and person → clicks, the oldest first
	err = rowsEach(ctx, a.DB, `SELECT COALESCE(p.chain_brand_id, c.brand_id), c.viewer, c.created_at, c.day::text, c.kind, c.term
		FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id
		WHERE `+sc.clicks(1)+` AND c.day BETWEEN $2::date AND $3::date AND c.currency = $4 AND c.viewer <> '' AND `+brand+` ORDER BY c.created_at, c.id`, args,
		func(r pgx.Rows) error {
			var brand int64
			var viewer string
			var x click
			if err := r.Scan(&brand, &viewer, &x.at, &x.day, &x.kind, &x.term); err != nil {
				return err
			}
			k := fmt.Sprintf("%d:%s", brand, viewer)
			clicks[k] = append(clicks[k], x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	if len(clicks) > 0 {
		oargs := []any{sc.id(), start, end.Add(tgBrought), b.Currency}
		// a store's orders of its brands; a head office's, of its head
		// office brands at any outlet
		okey, oscope := "o.brand_id", "o.branch_id = $1"
		if sc.branch == 0 {
			okey, oscope = "obr.chain_brand_id", "ob.merchant_id = $1 AND obr.chain_brand_id IS NOT NULL"
		}
		obrand := "true"
		if brandID > 0 {
			obrand = okey + " = $5"
			oargs = append(oargs, brandID)
		}
		seen := map[int64]string{} // customer → its hash
		err = rowsEach(ctx, a.DB, `SELECT `+okey+`, o.customer_id, o.created_at, o.total FROM orders o
			JOIN brands obr ON obr.id = o.brand_id JOIN branches ob ON ob.id = o.branch_id
			WHERE `+oscope+` AND o.order_type = 'mall' AND o.customer_id IS NOT NULL AND o.created_at >= $2 AND o.created_at < $3
				AND o.currency = $4 AND o.acceptance_status NOT IN ('rejected', 'cancelled') AND `+obrand, oargs, func(r pgx.Rows) error {
			var brand, customer, total int64
			var at time.Time
			if err := r.Scan(&brand, &customer, &at, &total); err != nil {
				return err
			}
			h, ok := seen[customer]
			if !ok {
				h = a.tgHash("viewer", fmt.Sprintf("c%d", customer))
				seen[customer] = h
			}
			cs := clicks[fmt.Sprintf("%d:%s", brand, h)]
			// the last click before the order, within 24 hours
			i := sort.Search(len(cs), func(i int) bool { return cs[i].at.After(at) }) - 1
			if i < 0 || at.Sub(cs[i].at) > tgBrought {
				return nil
			}
			x := row(cs[i].day, cs[i].kind, cs[i].term)
			x.Orders++
			x.Amount += total
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, r := range rows {
		out.Total.Shows += r.Shows
		out.Total.Clicks += r.Clicks
		out.Total.Paid += r.Paid
		out.Total.Spent += r.Spent
		out.Total.Orders += r.Orders
		out.Total.Amount += r.Amount
		r.finish()
		out.Rows = append(out.Rows, *r)
	}
	out.Total.finish()
	sort.Slice(out.Rows, func(i, j int) bool {
		x, y := out.Rows[i], out.Rows[j]
		if by == "day" {
			return x.Day > y.Day
		}
		if tgKindOrder[x.Kind] != tgKindOrder[y.Kind] {
			return tgKindOrder[x.Kind] < tgKindOrder[y.Kind]
		}
		if x.Spent != y.Spent {
			return x.Spent > y.Spent
		}
		return x.Term < y.Term
	})
	return out, nil
}

var tgKindOrder = map[string]int{"nearby": 0, "search": 1, "services": 2}

// zoneOf is the store's time zone, UTC when it cannot be read.
func zoneOf(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.UTC
}

// ---- the month's bill (TG49) ----

// TgBillRow is a day and a brand of the month: clicks, paid for, what was
// taken, what was given back of it, and what that leaves.
type TgBillRow struct {
	Day       string `json:"day"`
	BrandID   int64  `json:"brand_id"`
	BrandName string `json:"brand_name"`
	Shows     int    `json:"shows"`
	Clicks    int    `json:"clicks"`
	Paid      int    `json:"paid"`
	Taken     int64  `json:"taken"`
	Back      int64  `json:"back"`
	Spent     int64  `json:"spent"`
}

// TgBill is a store's month of ads (TG49): a row a day and brand that had
// any, and the month's sums. Tax and invoices wait for the platform's
// company (§19).
type TgBill struct {
	Month    string      `json:"month"`
	Currency string      `json:"currency"`
	Rows     []TgBillRow `json:"rows"`
	Total    TgBillRow   `json:"total"`
	// Open: the month is not over yet
	Open bool `json:"open"`
}

// MerchantTgBill is a store's bill of a month (2026-12), this month when
// none.
func (a *App) MerchantTgBill(ctx context.Context, branchID int64, month string) (*TgBill, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	return a.tgBill(ctx, tgScope{branch: branchID}, b, month)
}

// tgBill is a store's bill, or its head office's (a row a day and head
// office brand, §18.7), in the days and currency of the store b.
func (a *App) tgBill(ctx context.Context, sc tgScope, b *Branch, month string) (*TgBill, error) {
	now := time.Now().In(zoneOf(b.Timezone))
	if month == "" {
		month = now.Format("2006-01")
	}
	m, err := time.Parse("2006-01", month)
	if err != nil {
		return nil, ErrValidation("a month is like 2026-12")
	}
	first, last := m.Format("2006-01-02"), m.AddDate(0, 1, -1).Format("2006-01-02")
	out := &TgBill{Month: month, Currency: b.Currency, Rows: []TgBillRow{}, Open: now.Format("2006-01") <= month}
	rows := map[string]*TgBillRow{}
	row := func(day string, brand int64, name string) *TgBillRow {
		k := fmt.Sprintf("%s:%d", day, brand)
		if rows[k] == nil {
			rows[k] = &TgBillRow{Day: day, BrandID: brand, BrandName: name}
		}
		return rows[k]
	}
	err = rowsEach(ctx, a.DB, `SELECT s.day::text, COALESCE(p.chain_brand_id, p.brand_id), COALESCE(cb.name, br.name), sum(s.shows)::int
		FROM tg_shows s JOIN tg_plans p ON p.id = s.plan_id LEFT JOIN brands br ON br.id = p.brand_id LEFT JOIN chain_brands cb ON cb.id = p.chain_brand_id
		WHERE `+sc.plans(1)+` AND s.day BETWEEN $2::date AND $3::date AND p.currency = $4 GROUP BY 1, 2, 3`,
		[]any{sc.id(), first, last, b.Currency}, func(r pgx.Rows) error {
			var day, name string
			var brand int64
			var n int
			if err := r.Scan(&day, &brand, &name, &n); err != nil {
				return err
			}
			row(day, brand, name).Shows += n
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT c.day::text, COALESCE(p.chain_brand_id, c.brand_id), COALESCE(cb.name, br.name), count(*)::int,
			(count(*) FILTER (WHERE c.charged))::int,
			COALESCE(sum(c.price) FILTER (WHERE c.charged), 0)::bigint, COALESCE(sum(c.price) FILTER (WHERE c.backed_at IS NOT NULL), 0)::bigint
		FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id JOIN brands br ON br.id = c.brand_id LEFT JOIN chain_brands cb ON cb.id = p.chain_brand_id
		WHERE `+sc.clicks(1)+` AND c.day BETWEEN $2::date AND $3::date AND c.currency = $4 GROUP BY 1, 2, 3`,
		[]any{sc.id(), first, last, b.Currency}, func(r pgx.Rows) error {
			var day, name string
			var brand, taken, back int64
			var n, paid int
			if err := r.Scan(&day, &brand, &name, &n, &paid, &taken, &back); err != nil {
				return err
			}
			x := row(day, brand, name)
			x.Clicks += n
			x.Paid += paid
			x.Taken += taken
			x.Back += back
			return nil
		})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		r.Spent = r.Taken - r.Back
		out.Total.Shows += r.Shows
		out.Total.Clicks += r.Clicks
		out.Total.Paid += r.Paid
		out.Total.Taken += r.Taken
		out.Total.Back += r.Back
		out.Total.Spent += r.Spent
		out.Rows = append(out.Rows, *r)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		if out.Rows[i].Day != out.Rows[j].Day {
			return out.Rows[i].Day < out.Rows[j].Day
		}
		return out.Rows[i].BrandID < out.Rows[j].BrandID
	})
	return out, nil
}

// ---- the platform's day (§12 总览) ----

// TgCountryDay is a country's ads today (each store's day): plans that
// can show, merchants with 推广金, what they hold, the clicks and what
// they took, and what waits for the platform.
type TgCountryDay struct {
	Country  string `json:"country"`
	Currency string `json:"currency"`
	On       bool   `json:"on"`
	Plans    int    `json:"plans"`
	Funded   int    `json:"funded"`
	Credit   int64  `json:"credit"`
	Clicks   int    `json:"clicks"`
	Paid     int    `json:"paid"`
	Spent    int64  `json:"spent"`
	// Free: clicks not paid for, in tenths of a percent of all (无效点击占比)
	Free *int64 `json:"free"`
}

// TgOverview is the platform's 竞价推广 总览.
type TgOverview struct {
	Enabled   bool           `json:"enabled"`
	Countries []TgCountryDay `json:"countries"`
	Appeals   int            `json:"appeals"`
	Reports   int            `json:"reports"`
	Words     int            `json:"words"`
	Blocks    int            `json:"blocks"`
}

// AdminTgOverview is the platform's day of ads, by country.
func (a *App) AdminTgOverview(ctx context.Context) (*TgOverview, error) {
	out := &TgOverview{Countries: []TgCountryDay{}}
	err := a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT enabled FROM tg_setup), false),
			(SELECT count(*) FROM tg_appeals WHERE status = 'asked')::int, (SELECT count(*) FROM tg_reports WHERE done_at IS NULL)::int,
			(SELECT count(*) FROM tg_bids WHERE status = 'review')::int,
			(SELECT count(*) FROM tg_blocks WHERE lifted_at IS NULL AND (until IS NULL OR until > now()))::int`).
		Scan(&out.Enabled, &out.Appeals, &out.Reports, &out.Words, &out.Blocks)
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `WITH c AS (SELECT b.country_code AS cc, p.currency AS cur, count(*) AS n,
				count(*) FILTER (WHERE x.charged AND x.backed_at IS NULL) AS paid,
				COALESCE(sum(x.price) FILTER (WHERE x.charged AND x.backed_at IS NULL), 0) AS spent
			FROM tg_clicks x JOIN tg_plans p ON p.id = x.plan_id JOIN branches b ON b.id = x.branch_id
			WHERE x.day = (now() AT TIME ZONE b.timezone)::date GROUP BY 1, 2),
		p AS (SELECT b.country_code AS cc, p.currency AS cur, count(*) FILTER (WHERE p.active AND p.paused_at IS NULL AND NOT tg_blocked(p.merchant_id)) AS plans
			FROM tg_plans p JOIN branches b ON b.id = p.branch_id GROUP BY 1, 2),
		w AS (SELECT DISTINCT ON (w.merchant_id, w.currency) w.merchant_id, w.currency, w.balance,
				(SELECT b.country_code FROM branches b WHERE b.merchant_id = w.merchant_id AND b.currency = w.currency AND b.deleted_at IS NULL
					ORDER BY b.id LIMIT 1) AS cc
			FROM wallet_accounts w WHERE w.kind = 'tg_balance' AND w.balance > 0 ORDER BY w.merchant_id, w.currency, w.id),
		f AS (SELECT cc, currency AS cur, count(DISTINCT merchant_id) AS funded, sum(balance) AS credit FROM w WHERE cc IS NOT NULL GROUP BY 1, 2),
		k AS (SELECT cc, cur FROM c UNION SELECT cc, cur FROM p UNION SELECT cc, cur FROM f
			UNION SELECT country_code, currency FROM tg_floors)
		SELECT k.cc, k.cur, COALESCE((SELECT t.enabled FROM tg_countries t WHERE t.country_code = k.cc), false),
			COALESCE(p.plans, 0)::int, COALESCE(f.funded, 0)::int, COALESCE(f.credit, 0)::bigint,
			COALESCE(c.n, 0)::int, COALESCE(c.paid, 0)::int, COALESCE(c.spent, 0)::bigint
		FROM k LEFT JOIN c ON c.cc = k.cc AND c.cur = k.cur LEFT JOIN p ON p.cc = k.cc AND p.cur = k.cur LEFT JOIN f ON f.cc = k.cc AND f.cur = k.cur
		ORDER BY 1, 2`, nil, func(r pgx.Rows) error {
		var x TgCountryDay
		if err := r.Scan(&x.Country, &x.Currency, &x.On, &x.Plans, &x.Funded, &x.Credit, &x.Clicks, &x.Paid, &x.Spent); err != nil {
			return err
		}
		if x.Clicks > 0 {
			v := halfUp(int64(x.Clicks-x.Paid)*1000, int64(x.Clicks))
			x.Free = &v
		}
		out.Countries = append(out.Countries, x)
		return nil
	})
	return out, err
}

// ---- forgetting who clicked (TG59) ----

// tgForget takes who clicked (the person's and the network's hashes) off
// the clicks older than 13 months, and off the reports: the clicks stay,
// with their amounts and journals, for the books (W74, W75) and the days'
// numbers. A run does at most 5000 of each.
func (a *App) tgForget(ctx context.Context) error {
	if _, err := a.DB.Exec(ctx, `UPDATE tg_clicks SET viewer = '', net = '', forgot_at = now()
		WHERE id IN (SELECT id FROM tg_clicks WHERE forgot_at IS NULL AND created_at < now() - $1::interval ORDER BY created_at LIMIT 5000)`,
		tgForgetAfter); err != nil {
		return err
	}
	// the people's 推一推 the same (docs/LISTING_ADS_DESIGN.md TG59)
	if _, err := a.DB.Exec(ctx, `UPDATE tgc_clicks SET viewer = NULL, net = '', forgot_at = now()
		WHERE id IN (SELECT id FROM tgc_clicks WHERE forgot_at IS NULL AND created_at < now() - $1::interval ORDER BY created_at LIMIT 5000)`,
		tgForgetAfter); err != nil {
		return err
	}
	_, err := a.DB.Exec(ctx, `UPDATE tg_reports SET viewer = ''
		WHERE id IN (SELECT id FROM tg_reports WHERE viewer <> '' AND created_at < now() - $1::interval ORDER BY id LIMIT 5000)`, tgForgetAfter)
	return err
}
