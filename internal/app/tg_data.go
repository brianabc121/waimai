package app

import (
	"context"
	"fmt"
	"slices"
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

// TgDataRow is the numbers of a day, of a place (a kind and, in a search,
// a word), of a channel, or of a listing (and the mall's, of no listing);
// or all of them.
type TgDataRow struct {
	Day     string `json:"day,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Term    string `json:"term,omitempty"`
	Channel string `json:"channel,omitempty"`
	// a listing's: which, its number to open it by and its title
	Target   string `json:"target,omitempty"`
	TargetID int64  `json:"target_id,omitempty"`
	Ref      string `json:"ref,omitempty"`
	Item     string `json:"item,omitempty"`
	Shows    int    `json:"shows"`
	Clicks   int    `json:"clicks"`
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
	// Asks brought (带来的咨询, TG99), by kind (chat, phone, viewing, ask,
	// apply); PerAsk: Spent ÷ Asks, half up (每个咨询花了多少); none
	// without an ask
	Asks     int            `json:"asks"`
	AskKinds map[string]int `json:"ask_kinds,omitempty"`
	PerAsk   *int64         `json:"per_ask"`
}

// TgData is a store's numbers over days, by day or by place.
type TgData struct {
	Currency string `json:"currency"`
	From     string `json:"from"`
	To       string `json:"to"`
	By       string `json:"by"`
	// Channel: the one channel read (mall, homes, yp, jobs), none for all
	Channel string      `json:"channel,omitempty"`
	BrandID int64       `json:"brand_id"`
	Rows    []TgDataRow `json:"rows"`
	Total   TgDataRow   `json:"total"`
	// Some: of some of the head office's stores (tgScope.some): no shows
	Some bool `json:"some,omitempty"`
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
	if r.Asks > 0 {
		v := halfUp(r.Spent, int64(r.Asks))
		r.PerAsk = &v
	}
}

// ask adds an ask of the kind.
func (r *TgDataRow) ask(kind string) {
	r.Asks++
	if r.AskKinds == nil {
		r.AskKinds = map[string]int{}
	}
	r.AskKinds[kind]++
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
// its brands, of a channel or all of them, a row a day, a place, a channel
// or a listing: shown, clicked, paid for (not given back) and spent; the
// orders they brought (TG51): a mall order of the brand, not refused or
// cancelled, by a customer who clicked its ad signed in (paid for or not)
// within the 24 hours before, the last such click bringing it; and the
// asks the ads of listings brought (TG99, tgAsks). Clicks of people not
// signed in bring none (who placed an order or asked is an account).
func (a *App) MerchantTgData(ctx context.Context, branchID, brandID int64, from, to, by, channel string) (*TgData, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	return a.tgData(ctx, tgScope{branch: branchID}, b, brandID, from, to, by, channel)
}

// tgDataBy is how the data page's rows go: a day, a place, a channel, a
// listing.
var tgDataBy = []string{"day", "place", "channel", "item"}

// tgData is a store's data, or its head office's (its head office brands
// at all their outlets, brandID one of them; an order brought is one of
// the brand at any outlet, §18.7), in the days and currency of the store b.
func (a *App) tgData(ctx context.Context, sc tgScope, b *Branch, brandID int64, from, to, by, channel string) (*TgData, error) {
	if by == "" {
		by = "day"
	}
	if !slices.Contains(tgDataBy, by) {
		return nil, ErrValidation("by is day, place, channel or item")
	}
	if channel != "" && channel != "mall" && !tgChannelOK(channel) {
		return nil, errTgChannel
	}
	loc := zoneOf(b.Timezone)
	today, _ := time.Parse("2006-01-02", time.Now().In(loc).Format("2006-01-02"))
	f, t, err := tgDays(from, to, today)
	if err != nil {
		return nil, err
	}
	out := &TgData{Currency: b.Currency, From: f.Format("2006-01-02"), To: t.Format("2006-01-02"), By: by, Channel: channel, BrandID: brandID, Some: sc.some,
		Rows: []TgDataRow{}}
	// a row's key: its day, place, channel, or channel and listing
	type key struct {
		day, kind, term, channel, target string
		id                               int64
	}
	keyOf := func(k key) key {
		switch by {
		case "day":
			return key{day: k.day}
		case "place":
			return key{kind: k.kind, term: k.term}
		case "channel":
			return key{channel: k.channel}
		}
		return key{channel: k.channel, target: k.target, id: k.id}
	}
	rows := map[key]*TgDataRow{}
	row := func(k key) *TgDataRow {
		k = keyOf(k)
		r := rows[k]
		if r == nil {
			r = &TgDataRow{Day: k.day, Kind: k.kind, Term: k.term, Channel: k.channel, Target: k.target, TargetID: k.id}
			rows[k] = r
		}
		return r
	}
	if by == "day" { // every day of the stretch, even an empty one
		for d := f; !d.After(t); d = d.AddDate(0, 0, 1) {
			row(key{day: d.Format("2006-01-02")})
		}
	}
	brand := "true"
	args := []any{sc.id(), out.From, out.To, b.Currency, channel}
	if brandID > 0 {
		brand = sc.brand(6)
		args = append(args, brandID)
	}
	// a listing's shows are its own (tg_item_shows: a store's listing is
	// shown by its own plan only); the mall's, its plans'
	shows := `SELECT s.day::text, s.kind, s.term, p.channel, '', 0::bigint, sum(s.shows)::int FROM tg_shows s JOIN tg_plans p ON p.id = s.plan_id
		WHERE ` + sc.plans(1) + ` AND s.day BETWEEN $2::date AND $3::date AND p.currency = $4 AND ($5 = '' OR p.channel = $5) AND ` + brand + `
		GROUP BY 1, 2, 3, 4`
	if by == "item" {
		shows = `SELECT s.day::text, s.kind, s.term, p.channel, '', 0::bigint, sum(s.shows)::int FROM tg_shows s JOIN tg_plans p ON p.id = s.plan_id
			WHERE ` + sc.plans(1) + ` AND s.day BETWEEN $2::date AND $3::date AND p.currency = $4 AND p.channel = 'mall' AND ($5 = '' OR $5 = 'mall')
				AND ` + brand + ` GROUP BY 1, 2, 3, 4`
		if sc.branch != 0 { // a head office has no plans of listings
			lbrand := "true"
			if brandID > 0 {
				lbrand = "l.brand_id = $6"
			}
			shows += `
			UNION ALL SELECT s.day::text, '', '', l.channel, s.target_kind, s.target_id, sum(s.shows)::int FROM tg_item_shows s
				JOIN (SELECT 'house' AS kind, 'homes' AS channel, id, brand_id FROM house_listings WHERE branch_id = $1
					UNION ALL SELECT 'yp', 'yp', id, brand_id FROM yp_entries WHERE branch_id = $1
					UNION ALL SELECT 'job', 'jobs', id, brand_id FROM hire_posts WHERE branch_id = $1) l ON l.kind = s.target_kind AND l.id = s.target_id
				WHERE s.day BETWEEN $2::date AND $3::date AND ($5 = '' OR l.channel = $5) AND ` + lbrand + ` GROUP BY 1, 2, 3, 4, 5, 6`
		}
	}
	err = rowsEach(ctx, a.DB, shows, args, func(r pgx.Rows) error {
		var k key
		var n int
		if err := r.Scan(&k.day, &k.kind, &k.term, &k.channel, &k.target, &k.id, &n); err != nil {
			return err
		}
		row(k).Shows += n
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT c.day::text, c.kind, c.term, c.channel, c.target_kind, COALESCE(c.target_id, 0), count(*)::int,
			(count(*) FILTER (WHERE c.charged AND c.backed_at IS NULL))::int, COALESCE(sum(c.price) FILTER (WHERE c.charged AND c.backed_at IS NULL), 0)::bigint
		FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id
		WHERE `+sc.clicks(1)+` AND c.day BETWEEN $2::date AND $3::date AND c.currency = $4 AND ($5 = '' OR c.channel = $5) AND `+brand+`
		GROUP BY 1, 2, 3, 4, 5, 6`, args, func(r pgx.Rows) error {
		var k key
		var n, paid int
		var spent int64
		if err := r.Scan(&k.day, &k.kind, &k.term, &k.channel, &k.target, &k.id, &n, &paid, &spent); err != nil {
			return err
		}
		x := row(k)
		x.Clicks += n
		x.Paid += paid
		x.Spent += spent
		return nil
	})
	if err != nil {
		return nil, err
	}
	// the orders and asks brought (TG51, TG99): each is given to the last
	// click before it, of every channel and up to a day after the stretch,
	// and only then are the rows of the stretch and the channel asked for
	// kept: else an order would be given to an older click, and counted in
	// two stretches (review bea0966 B50b-3). So too of the stores a head
	// office person looks after: an order is given to the last click of every
	// store, and theirs are the orders of their stores that a click there
	// brought (review 1184f67 B50a-1)
	start := time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, loc)
	end := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	type click struct {
		at time.Time
		k  key
		in bool // of the stretch, the channel, the brand, the stores asked for
	}
	in := `c.day BETWEEN $2::date AND $3::date AND c.currency = $4 AND ($5 = '' OR c.channel = $5) AND ` + brand + sc.stores("c")
	clicks := map[string][]click{} // brand (a head office brand) and person → clicks, the oldest first
	err = rowsEach(ctx, a.DB, `SELECT COALESCE(p.chain_brand_id, c.brand_id), c.viewer, c.created_at, c.day::text, c.kind, c.term, c.channel,
			c.target_kind, COALESCE(c.target_id, 0), `+in+`
		FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id
		WHERE `+sc.every().clicks(1)+` AND c.day BETWEEN $2::date AND $3::date + 1 AND c.viewer <> '' ORDER BY c.created_at, c.id`, args,
		func(r pgx.Rows) error {
			var brand int64
			var viewer string
			var x click
			if err := r.Scan(&brand, &viewer, &x.at, &x.k.day, &x.k.kind, &x.k.term, &x.k.channel, &x.k.target, &x.k.id, &x.in); err != nil {
				return err
			}
			k := fmt.Sprintf("%d:%s", brand, viewer)
			clicks[k] = append(clicks[k], x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	// a person's asks about a listing count once, the first after a click:
	// with their clicks of it before the stretch too
	var listed []tgAskClick
	var at []click // listed[i]'s
	err = rowsEach(ctx, a.DB, `SELECT c.viewer, c.created_at, c.day::text, c.kind, c.term, c.channel, c.target_kind, c.target_id, `+in+`
		FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id
			JOIN (SELECT DISTINCT n.viewer, n.target_kind, n.target_id FROM (SELECT c.viewer, c.target_kind, c.target_id
				FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id
				WHERE `+sc.clicks(1)+` AND `+in+` AND c.viewer <> '' AND c.target_id IS NOT NULL) n) w
				ON w.viewer = c.viewer AND w.target_kind = c.target_kind AND w.target_id = c.target_id
		WHERE `+sc.clicks(1)+` AND c.day <= $3::date + 1 ORDER BY c.created_at, c.id`, args,
		func(r pgx.Rows) error {
			var viewer string
			var x click
			if err := r.Scan(&viewer, &x.at, &x.k.day, &x.k.kind, &x.k.term, &x.k.channel, &x.k.target, &x.k.id, &x.in); err != nil {
				return err
			}
			listed = append(listed, tgAskClick{viewer: viewer, target: x.k.target, id: x.k.id, at: x.at, row: len(at)})
			at = append(at, x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	hits, err := a.tgAsks(ctx, a.DB, listed)
	if err != nil {
		return nil, err
	}
	for _, h := range hits {
		if x := at[h.row]; x.in {
			row(x.k).ask(h.kind)
		}
	}
	if len(clicks) > 0 {
		oargs := []any{sc.id(), start, end.Add(tgBrought), b.Currency}
		// a store's orders of its brands; a head office's, of its head
		// office brands at any outlet
		okey, oscope := "o.brand_id", "o.branch_id = $1"
		if sc.branch == 0 {
			okey, oscope = "obr.chain_brand_id", "ob.merchant_id = $1 AND obr.chain_brand_id IS NOT NULL"+sc.stores("o")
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
			if i < 0 || !cs[i].in || at.Sub(cs[i].at) > tgBrought {
				return nil
			}
			x := row(cs[i].k)
			x.Orders++
			x.Amount += total
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if by == "item" {
		var items []tgItemRef
		for _, r := range rows {
			if r.Target != "" {
				items = append(items, tgItemRef{r.Target, r.TargetID})
			}
		}
		names, err := tgItemNames(ctx, a.DB, items)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if n, ok := names[tgItemRef{r.Target, r.TargetID}]; ok {
				r.Ref, r.Item = n.ref, n.title
			}
		}
	}
	for _, r := range rows {
		out.Total.Shows += r.Shows
		out.Total.Clicks += r.Clicks
		out.Total.Paid += r.Paid
		out.Total.Spent += r.Spent
		out.Total.Orders += r.Orders
		out.Total.Amount += r.Amount
		for k, n := range r.AskKinds {
			for range n {
				out.Total.ask(k)
			}
		}
		r.finish()
		out.Rows = append(out.Rows, *r)
	}
	out.Total.finish()
	sort.Slice(out.Rows, func(i, j int) bool {
		x, y := out.Rows[i], out.Rows[j]
		switch by {
		case "day":
			return x.Day > y.Day
		case "channel":
			return tgChannelOrder[x.Channel] < tgChannelOrder[y.Channel]
		case "item":
			if tgChannelOrder[x.Channel] != tgChannelOrder[y.Channel] {
				return tgChannelOrder[x.Channel] < tgChannelOrder[y.Channel]
			}
			if x.Spent != y.Spent {
				return x.Spent > y.Spent
			}
			return x.TargetID > y.TargetID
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

// tgItemRef is a listing an ad was of: its kind (house, yp, market, job)
// and id.
type tgItemRef struct {
	kind string
	id   int64
}

// tgItemName is a listing's number to open it by (a home's and a directory
// entry's code, the others' id) and its title; gone ones have none.
type tgItemName struct{ ref, title string }

// tgItemNames reads the listings' numbers and titles.
func tgItemNames(ctx context.Context, q Querier, items []tgItemRef) (map[tgItemRef]tgItemName, error) {
	out := map[tgItemRef]tgItemName{}
	ids := map[string][]int64{"house": {}, "yp": {}, "market": {}, "job": {}}
	for _, x := range items {
		if _, ok := ids[x.kind]; ok && x.id > 0 {
			ids[x.kind] = append(ids[x.kind], x.id)
		}
	}
	if len(items) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, q, `SELECT 'house', id, code, title FROM house_listings WHERE id = ANY($1)
		UNION ALL SELECT 'yp', id, code, name FROM yp_entries WHERE id = ANY($2)
		UNION ALL SELECT 'market', id, id::text, title FROM market_listings WHERE id = ANY($3)
		UNION ALL SELECT 'job', id, id::text, title FROM hire_posts WHERE id = ANY($4)`,
		[]any{ids["house"], ids["yp"], ids["market"], ids["job"]}, func(r pgx.Rows) error {
			var k tgItemRef
			var n tgItemName
			if err := r.Scan(&k.kind, &k.id, &n.ref, &n.title); err != nil {
				return err
			}
			out[k] = n
			return nil
		})
	return out, err
}

var tgKindOrder = map[string]int{"nearby": 0, "search": 1, "services": 2, "homes_rent": 3, "homes_sale": 4, "homes_biz": 5, "yp": 6, "jobs": 7}

// tgChannelOrder is the channels' order on a page: the mall, then the
// plaza's as its tabs are.
var tgChannelOrder = map[string]int{"mall": 0, tgChHomes: 1, tgChYp: 2, tgChJobs: 3, tgChMarket: 4}

// zoneOf is the store's time zone, UTC when it cannot be read.
func zoneOf(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.UTC
}

// ---- the month's bill (TG49) ----

// TgBillRow is a day, a brand and a channel of the month: clicks, paid
// for, what was taken, what was given back of it, and what that leaves.
type TgBillRow struct {
	Day       string `json:"day"`
	BrandID   int64  `json:"brand_id"`
	BrandName string `json:"brand_name"`
	// Channel: mall, homes, yp or jobs (docs/LISTING_ADS_DESIGN.md §9.3)
	Channel string `json:"channel,omitempty"`
	Shows   int    `json:"shows"`
	Clicks  int    `json:"clicks"`
	Paid    int    `json:"paid"`
	Taken   int64  `json:"taken"`
	Back    int64  `json:"back"`
	Spent   int64  `json:"spent"`
}

// TgBill is a store's month of ads (TG49): a row a day, brand and channel
// that had any, and the month's sums. Tax and invoices wait for the platform's
// company (§19).
type TgBill struct {
	Month    string      `json:"month"`
	Currency string      `json:"currency"`
	Rows     []TgBillRow `json:"rows"`
	Total    TgBillRow   `json:"total"`
	// Open: the month is not over yet
	Open bool `json:"open"`
	// Some: of some of the head office's stores (tgScope.some): no shows
	Some bool `json:"some,omitempty"`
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
	out := &TgBill{Month: month, Currency: b.Currency, Rows: []TgBillRow{}, Open: now.Format("2006-01") <= month, Some: sc.some}
	rows := map[string]*TgBillRow{}
	row := func(day string, brand int64, name, channel string) *TgBillRow {
		k := fmt.Sprintf("%s:%d:%s", day, brand, channel)
		if rows[k] == nil {
			rows[k] = &TgBillRow{Day: day, BrandID: brand, BrandName: name, Channel: channel}
		}
		return rows[k]
	}
	err = rowsEach(ctx, a.DB, `SELECT s.day::text, COALESCE(p.chain_brand_id, p.brand_id), COALESCE(cb.name, br.name), p.channel, sum(s.shows)::int
		FROM tg_shows s JOIN tg_plans p ON p.id = s.plan_id LEFT JOIN brands br ON br.id = p.brand_id LEFT JOIN chain_brands cb ON cb.id = p.chain_brand_id
		WHERE `+sc.plans(1)+` AND s.day BETWEEN $2::date AND $3::date AND p.currency = $4 GROUP BY 1, 2, 3, 4`,
		[]any{sc.id(), first, last, b.Currency}, func(r pgx.Rows) error {
			var day, name, channel string
			var brand int64
			var n int
			if err := r.Scan(&day, &brand, &name, &channel, &n); err != nil {
				return err
			}
			row(day, brand, name, channel).Shows += n
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT c.day::text, COALESCE(p.chain_brand_id, c.brand_id), COALESCE(cb.name, br.name), c.channel, count(*)::int,
			(count(*) FILTER (WHERE c.charged))::int,
			COALESCE(sum(c.price) FILTER (WHERE c.charged), 0)::bigint, COALESCE(sum(c.price) FILTER (WHERE c.backed_at IS NOT NULL), 0)::bigint
		FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id JOIN brands br ON br.id = c.brand_id LEFT JOIN chain_brands cb ON cb.id = p.chain_brand_id
		WHERE `+sc.clicks(1)+` AND c.day BETWEEN $2::date AND $3::date AND c.currency = $4 GROUP BY 1, 2, 3, 4`,
		[]any{sc.id(), first, last, b.Currency}, func(r pgx.Rows) error {
			var day, name, channel string
			var brand, taken, back int64
			var n, paid int
			if err := r.Scan(&day, &brand, &name, &channel, &n, &paid, &taken, &back); err != nil {
				return err
			}
			x := row(day, brand, name, channel)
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
		x, y := out.Rows[i], out.Rows[j]
		if x.Day != y.Day {
			return x.Day < y.Day
		}
		if x.BrandID != y.BrandID {
			return x.BrandID < y.BrandID
		}
		return tgChannelOrder[x.Channel] < tgChannelOrder[y.Channel]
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

// TgChannelDay is a channel's ads today in a currency (each store's day,
// each 推一推's): the clicks, those paid for and what they took, the
// people's part of them (个人推广金, the rest is the stores' 推广金), the
// plans of stores that can show and the people's 推一推 on
// (docs/LISTING_ADS_DESIGN.md §9.4 总览按频道).
type TgChannelDay struct {
	Channel      string `json:"channel"`
	Currency     string `json:"currency"`
	Clicks       int    `json:"clicks"`
	Paid         int    `json:"paid"`
	Spent        int64  `json:"spent"`
	PersonClicks int    `json:"person_clicks"`
	PersonPaid   int    `json:"person_paid"`
	PersonSpent  int64  `json:"person_spent"`
	Plans        int    `json:"plans"`
	Boosts       int    `json:"boosts"`
	// Free: clicks not paid for, in tenths of a percent of all (无效点击占比)
	Free *int64 `json:"free"`
}

// TgOverview is the platform's 竞价推广 总览.
type TgOverview struct {
	Enabled   bool           `json:"enabled"`
	Countries []TgCountryDay `json:"countries"`
	Channels  []TgChannelDay `json:"channels"`
	Appeals   int            `json:"appeals"`
	Reports   int            `json:"reports"`
	Words     int            `json:"words"`
	Blocks    int            `json:"blocks"`
}

// AdminTgOverview is the platform's day of ads, by country.
func (a *App) AdminTgOverview(ctx context.Context) (*TgOverview, error) {
	out := &TgOverview{Countries: []TgCountryDay{}, Channels: []TgChannelDay{}}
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
			FROM tg_clicks x JOIN tg_plans p ON p.id = x.plan_id JOIN branches b ON b.id = p.branch_id -- the plan's day, as ClickTgAd writes it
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
	if err != nil {
		return nil, err
	}
	// by channel: the stores' clicks and plans, the people's clicks and
	// 推一推 (the people's are given back only when booked, so not taken
	// back here is the same as tg_clicks')
	err = rowsEach(ctx, a.DB, `WITH s AS (SELECT x.channel AS ch, x.currency AS cur, count(*) AS n,
				count(*) FILTER (WHERE x.charged AND x.backed_at IS NULL) AS paid,
				COALESCE(sum(x.price) FILTER (WHERE x.charged AND x.backed_at IS NULL), 0) AS spent
			FROM tg_clicks x JOIN tg_plans p ON p.id = x.plan_id JOIN branches b ON b.id = p.branch_id
			WHERE x.day = (now() AT TIME ZONE b.timezone)::date GROUP BY 1, 2),
		pe AS (SELECT x.channel AS ch, x.currency AS cur, count(*) AS n,
				count(*) FILTER (WHERE x.charged AND x.backed_at IS NULL) AS paid,
				COALESCE(sum(x.price) FILTER (WHERE x.charged AND x.backed_at IS NULL), 0) AS spent
			FROM tgc_clicks x JOIN tg_boosts bo ON bo.id = x.boost_id WHERE x.day = (now() AT TIME ZONE bo.tz)::date GROUP BY 1, 2),
		p AS (SELECT p.channel AS ch, p.currency AS cur, count(*) AS plans FROM tg_plans p
			WHERE p.active AND p.paused_at IS NULL AND NOT tg_blocked(p.merchant_id) GROUP BY 1, 2),
		bo AS (SELECT channel AS ch, currency AS cur, count(*) AS boosts FROM tg_boosts WHERE status = 'on' AND ends_at > now() GROUP BY 1, 2),
		k AS (SELECT ch, cur FROM s UNION SELECT ch, cur FROM pe UNION SELECT ch, cur FROM p UNION SELECT ch, cur FROM bo)
		SELECT k.ch, k.cur, (COALESCE(s.n, 0) + COALESCE(pe.n, 0))::int, (COALESCE(s.paid, 0) + COALESCE(pe.paid, 0))::int,
			(COALESCE(s.spent, 0) + COALESCE(pe.spent, 0))::bigint, COALESCE(pe.n, 0)::int, COALESCE(pe.paid, 0)::int, COALESCE(pe.spent, 0)::bigint,
			COALESCE(p.plans, 0)::int, COALESCE(bo.boosts, 0)::int
		FROM k LEFT JOIN s ON s.ch = k.ch AND s.cur = k.cur LEFT JOIN pe ON pe.ch = k.ch AND pe.cur = k.cur
			LEFT JOIN p ON p.ch = k.ch AND p.cur = k.cur LEFT JOIN bo ON bo.ch = k.ch AND bo.cur = k.cur`, nil, func(r pgx.Rows) error {
		var x TgChannelDay
		if err := r.Scan(&x.Channel, &x.Currency, &x.Clicks, &x.Paid, &x.Spent, &x.PersonClicks, &x.PersonPaid, &x.PersonSpent, &x.Plans,
			&x.Boosts); err != nil {
			return err
		}
		if x.Clicks > 0 {
			v := halfUp(int64(x.Clicks-x.Paid)*1000, int64(x.Clicks))
			x.Free = &v
		}
		out.Channels = append(out.Channels, x)
		return nil
	})
	sort.SliceStable(out.Channels, func(i, j int) bool {
		x, y := out.Channels[i], out.Channels[j]
		if tgChannelOrder[x.Channel] != tgChannelOrder[y.Channel] {
			return tgChannelOrder[x.Channel] < tgChannelOrder[y.Channel]
		}
		return x.Currency < y.Currency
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
	_, err := a.DB.Exec(ctx, `UPDATE tg_reports SET viewer = '', net = ''
		WHERE id IN (SELECT id FROM tg_reports WHERE viewer <> '' AND created_at < now() - $1::interval ORDER BY id LIMIT 5000)`, tgForgetAfter)
	return err
}
