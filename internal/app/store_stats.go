package app

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 店铺统计 (docs/FAIL_WASTE_STATS_DESIGN.md §4): a store's statistics in the
// back office, by the store's days. 报损 (§4.2) and 送失败 (§4.3) are the
// second batch, 概况 (§4.4) the third. Reading only: nothing here writes.

// PermReportView sees the store's statistics (Q6); costs need
// PermInventoryCost as well, takings PermReconcile.
const PermReportView = "report.view"

// StatsPeriod is the store's days a statistic covers, From..To, and the days
// it is set against, PrevFrom..PrevTo (rule TJ1, §4.5).
type StatsPeriod struct {
	Period   string `json:"period"`
	From     string `json:"from"`
	To       string `json:"to"`
	PrevFrom string `json:"prev_from"`
	PrevTo   string `json:"prev_to"`
	Days     int    `json:"days"`
	Timezone string `json:"timezone"`
	// the store's name and money
	Store    string `json:"store"`
	Currency string `json:"currency"`

	from, to, pfrom, pto time.Time
	loc                  *time.Location
}

// StatsPeriods are the periods offered; custom takes from and to.
var StatsPeriods = []string{"today", "yesterday", "week", "month", "last_month", "custom"}

const statsMaxDays = 366

// statsPeriod is TJ1: today against yesterday; this week, this month against
// as many days of the one before; last month against the month before it;
// days picked against as many days before them.
func statsPeriod(loc *time.Location, now time.Time, period, from, to string) (*StatsPeriod, error) {
	l := now.In(loc)
	today := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
	first := time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, loc)
	p := &StatsPeriod{Period: period, loc: loc, Timezone: loc.String()}
	switch period {
	case "today":
		p.from, p.to = today, today.AddDate(0, 0, 1)
		p.pfrom, p.pto = today.AddDate(0, 0, -1), today
	case "yesterday":
		p.from, p.to = today.AddDate(0, 0, -1), today
		p.pfrom, p.pto = today.AddDate(0, 0, -2), p.from
	case "week":
		p.from, p.to = weekStart(now, loc), today.AddDate(0, 0, 1)
		p.pfrom, p.pto = p.from.AddDate(0, 0, -7), p.to.AddDate(0, 0, -7)
	case "", "month":
		// 12-01..12-22 against 11-01..11-22; the 31st against a month of 30
		// days is all of it
		p.Period = "month"
		p.from, p.to = first, today.AddDate(0, 0, 1)
		p.pfrom = first.AddDate(0, -1, 0)
		p.pto = p.pfrom.AddDate(0, 0, today.Day())
		if p.pto.After(first) {
			p.pto = first
		}
	case "last_month":
		p.from, p.to = first.AddDate(0, -1, 0), first
		p.pfrom, p.pto = first.AddDate(0, -2, 0), p.from
	case "custom":
		f, t, err := dayRange(loc, from, to, statsMaxDays-1)
		if err != nil {
			return nil, err
		}
		n := dayCount(f, t)
		p.from, p.to, p.pfrom, p.pto = f, t, f.AddDate(0, 0, -n), f
	default:
		return nil, ErrValidation("period is today, yesterday, week, month, last_month or custom")
	}
	const d = "2006-01-02"
	p.From, p.To = p.from.Format(d), p.to.AddDate(0, 0, -1).Format(d)
	p.PrevFrom, p.PrevTo = p.pfrom.Format(d), p.pto.AddDate(0, 0, -1).Format(d)
	p.Days = dayCount(p.from, p.to)
	return p, nil
}

// dayCount is how many of the store's days from..to holds (a day of 23 or
// 25 hours is one day).
func dayCount(from, to time.Time) int {
	return int(math.Round(to.Sub(from).Hours() / 24))
}

// days are the period's days, the first first.
func (p *StatsPeriod) days() []string {
	out := []string{}
	for d := p.from; d.Before(p.to); d = d.AddDate(0, 0, 1) {
		out = append(out, d.Format("2006-01-02"))
	}
	return out
}

func (a *App) statsPeriodOf(ctx context.Context, branchID int64, period, from, to string) (*StatsPeriod, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	p, err := statsPeriod(b.location(), time.Now(), period, from, to)
	if err == nil {
		p.Store, p.Currency = b.Name, b.Currency
	}
	return p, err
}

// ---- 报损 (§4.2) ----

// StatsWaste is what the store lost in the period (TJ2): the wastes of its
// reasons that are waste (送失败带回 among them), what was voided after it
// was made and what got lost on the way, at what it went out at, an undoing
// taking its waste away. The reasons that are not waste (staff meals,
// tastings, supplies used) are listed apart and not in the total.
type StatsWaste struct {
	Period StatsPeriod `json:"period"`
	// Stock: the store keeps stock; Costs: the person may see what it cost
	// (amounts are null otherwise and counts are what there is)
	Stock bool `json:"stock"`
	Costs bool `json:"costs"`

	Total     *int64 `json:"total"`
	PrevTotal *int64 `json:"prev_total"`
	Purchases *int64 `json:"purchases"`
	// Other is the reasons that are not waste; with the total it is what
	// 库存 → 损耗 adds up
	Other *int64        `json:"other"`
	Fail  StatsFailBack `json:"fail"`
	Voids StatsCount    `json:"voids"`

	Days    []StatsWasteDay  `json:"days"`
	Reasons []WasteReportRow `json:"reasons"`
	Others  []WasteReportRow `json:"others"`
	Items   []WasteItemRow   `json:"items"`
	People  []WastePersonRow `json:"people"`
	// a store keeping no stock (§4.2): what came back with failed deliveries
	// and was voided after it was made, in portions at its price
	Goods *StatsGoods `json:"goods,omitempty"`
}

// StatsFailBack is 送失败带回: the wastes written, the portions wasted and
// put back, what it cost.
type StatsFailBack struct {
	N      int    `json:"n"`
	Wasted int    `json:"wasted"`
	Back   int    `json:"back"`
	Amount *int64 `json:"amount"`
	// the wastes standing, by whose side the close put it on
	Customer int `json:"customer"`
	Store    int `json:"store"`
}

// StatsCount is so many, so much.
type StatsCount struct {
	N      int    `json:"n"`
	Amount *int64 `json:"amount"`
}

// StatsWasteDay is a day's waste by where it came from: wastes, 送失败带回,
// voids after made, lost on the way. Amounts for who may see costs, else
// the wastes and portions.
type StatsWasteDay struct {
	Day     string `json:"day"`
	Docs    int64  `json:"docs"`
	Fail    int64  `json:"fail"`
	Void    int64  `json:"void"`
	Transit int64  `json:"transit"`
}

// StatsGoods is, for a store keeping no stock, the goods of the failed
// deliveries closed and of the voids after made, at what they sold for: of
// the orders of the brands the person works on, and the amounts only for one
// who may see takings, as the other two pages (review d70f746 B37-5). The
// raw stock's figures are the whole store's: a stock item is of no brand.
type StatsGoods struct {
	FailOrders   int    `json:"fail_orders"`
	FailPortions int    `json:"fail_portions"`
	FailValue    *int64 `json:"fail_value"`
	VoidPortions int    `json:"void_portions"`
	VoidValue    *int64 `json:"void_value"`
}

// wasteKinds are the moves of a waste or an undoing of one.
const statsWasteMoves = `m.kind IN ('waste', 'waste_back', 'fail_waste')`

// failClosedSQL says order o was closed after a delivery that failed: by
// what it is, not by the words of its reason, which for "other" are the
// staff's own (CloseFailed; review 21f1e0c B37-3: those were left out of the
// closed orders and of the goods that came back).
const failClosedSQL = `(o.acceptance_status = 'cancelled' AND o.fulfillment_status = 'delivery_failed')`

// StoreWasteStats is 店铺统计 · 报损.
func (a *App) StoreWasteStats(ctx context.Context, u *User, branchID int64, period, from, to string) (*StatsWaste, error) {
	p, err := a.statsPeriodOf(ctx, branchID, period, from, to)
	if err != nil {
		return nil, err
	}
	stock, err := stockEnabled(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	costs := canCost(u, branchID)
	show := func(v int64) *int64 {
		if !costs {
			return nil
		}
		return &v
	}
	r := &StatsWaste{Period: *p, Stock: stock, Costs: costs, Days: []StatsWasteDay{}, Reasons: []WasteReportRow{},
		Others: []WasteReportRow{}, Items: []WasteItemRow{}, People: []WastePersonRow{}}
	tz := p.loc.String()

	// the total and the one before (TJ2)
	total, prev, err := a.statsLost(ctx, branchID, p)
	if err != nil {
		return nil, err
	}
	var purchases, other int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(m.amount), 0) FROM stock_moves m JOIN stock_docs d ON d.id = m.doc_id
		WHERE m.branch_id=$1 AND m.kind='receive' AND m.qty > 0 AND d.kind='receive' AND m.created_at >= $2 AND m.created_at < $3`,
		branchID, p.from, p.to).Scan(&purchases); err != nil {
		return nil, err
	}
	r.Total, r.PrevTotal, r.Purchases = show(total), show(prev), show(purchases)

	// by reason: a waste counts once while it stands
	if err := rowsEach(ctx, a.DB, `SELECT rs.id, COALESCE(rs.code, ''), rs.name, rs.photo, rs.wasted, rs.archived,
			count(DISTINCT d.id) FILTER (WHERE d.status = 'posted' AND m.kind IN ('waste', 'fail_waste')), -sum(m.amount)
		FROM stock_moves m JOIN stock_docs d ON d.id = m.doc_id JOIN waste_reasons rs ON rs.id = d.reason_id
		WHERE m.branch_id=$1 AND `+statsWasteMoves+` AND m.created_at >= $2 AND m.created_at < $3
		GROUP BY rs.id ORDER BY 8 DESC, rs.sort`, []any{branchID, p.from, p.to}, func(row pgx.Rows) error {
		var x WasteReportRow
		var amt int64
		if err := row.Scan(&x.Reason.ID, &x.Reason.Code, &x.Reason.Name, &x.Reason.Photo, &x.Reason.Wasted, &x.Reason.Archived,
			&x.N, &amt); err != nil {
			return err
		}
		x.Amount = show(amt)
		if x.Reason.Wasted {
			r.Reasons = append(r.Reasons, x)
		} else {
			other += amt
			r.Others = append(r.Others, x)
		}
		if x.Reason.Code == "failed_delivery" {
			r.Fail.N, r.Fail.Amount = x.N, show(amt)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	r.Other = show(other)
	var voidAmt int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(v.qty), 0), COALESCE(sum(x.amt), 0)
		FROM (SELECT split_part(m.idem, ':', 3)::bigint AS line, max(m.order_id) AS order_id, -sum(m.amount) AS amt FROM stock_moves m
			WHERE m.branch_id=$1 AND m.kind='void_waste' AND m.created_at >= $2 AND m.created_at < $3 GROUP BY 1) x
		LEFT JOIN order_voids v ON v.item_id = x.line AND v.order_id = x.order_id`, branchID, p.from, p.to).Scan(&r.Voids.N, &voidAmt); err != nil {
		return nil, err
	}
	r.Voids.Amount = show(voidAmt)
	if r.Voids.N > 0 || voidAmt != 0 {
		r.Reasons = append(r.Reasons, WasteReportRow{Reason: WasteReason{Code: "void", Wasted: true}, N: r.Voids.N, Amount: show(voidAmt)})
	}
	var transitN int
	var transitAmt int64
	if err := a.DB.QueryRow(ctx, `SELECT count(*), COALESCE(sum(x.lost), 0) FROM stock_docs d JOIN LATERAL (
			SELECT sum(l.amount - l.got_amount) AS lost, sum(l.qty - l.got) AS gone FROM stock_doc_lines l WHERE l.doc_id = d.id) x ON x.gone > 0
		WHERE d.kind = 'transfer' AND d.status = 'done' AND (CASE d.loss_by WHEN 'to' THEN d.other_branch ELSE d.branch_id END) = $1
		AND d.received_at >= $2 AND d.received_at < $3`, branchID, p.from, p.to).Scan(&transitN, &transitAmt); err != nil {
		return nil, err
	}
	if transitN > 0 {
		r.Reasons = append(r.Reasons, WasteReportRow{Reason: WasteReason{Code: "transit", Wasted: true}, N: transitN, Amount: show(transitAmt)})
	}
	if costs {
		slices.SortStableFunc(r.Reasons, func(x, y WasteReportRow) int { return cmpDesc(*x.Amount, *y.Amount) })
	} else {
		slices.SortStableFunc(r.Reasons, func(x, y WasteReportRow) int { return y.N - x.N })
	}

	// 送失败带回: the portions wasted (its wastes' goods) and put back (the
	// closes, a close putting all back writing no waste)
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(x.qty), 0), count(*) FILTER (WHERE o.fail_fault = 'customer'),
			count(*) FILTER (WHERE o.fail_fault = 'store')
		FROM stock_docs d JOIN orders o ON o.id = d.fail_order_id
		CROSS JOIN LATERAL (SELECT COALESCE(sum((g->>'qty')::int), 0) AS qty FROM jsonb_array_elements(d.goods) g) x
		WHERE d.branch_id=$1 AND d.status = 'posted' AND d.posted_at >= $2 AND d.posted_at < $3`,
		branchID, p.from, p.to).Scan(&r.Fail.Wasted, &r.Fail.Customer, &r.Fail.Store); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(v::int), 0) FROM audit_logs l, jsonb_each_text(COALESCE(l.detail->'back', '{}')) b(k, v)
		WHERE l.branch_id=$1 AND l.action = 'order.closed_after_failed_delivery' AND l.created_at >= $2 AND l.created_at < $3`,
		branchID, p.from, p.to).Scan(&r.Fail.Back); err != nil {
		return nil, err
	}

	// each day by where it came from
	byDay := map[string]*StatsWasteDay{}
	for _, d := range p.days() {
		r.Days = append(r.Days, StatsWasteDay{Day: d})
	}
	for i := range r.Days {
		byDay[r.Days[i].Day] = &r.Days[i]
	}
	// a void counts its portions once, however many stock items it took
	if err := rowsEach(ctx, a.DB, `SELECT to_char(m.created_at AT TIME ZONE $4, 'YYYY-MM-DD'),
			CASE WHEN d.fail_order_id IS NOT NULL THEN 'fail' ELSE 'docs' END,
			-sum(m.amount), count(DISTINCT d.id) FILTER (WHERE m.kind <> 'waste_back' AND d.status = 'posted')
		FROM stock_moves m JOIN stock_docs d ON d.id = m.doc_id JOIN waste_reasons rs ON rs.id = d.reason_id
		WHERE m.branch_id=$1 AND m.created_at >= $2 AND m.created_at < $3 AND `+statsWasteMoves+` AND rs.wasted
		GROUP BY 1, 2
		UNION ALL
		SELECT x.day, 'void', sum(x.amt), COALESCE(sum(v.qty), 0)
		FROM (SELECT to_char(min(m.created_at) AT TIME ZONE $4, 'YYYY-MM-DD') AS day, split_part(m.idem, ':', 3)::bigint AS line,
				max(m.order_id) AS order_id, -sum(m.amount) AS amt FROM stock_moves m
			WHERE m.branch_id=$1 AND m.kind='void_waste' AND m.created_at >= $2 AND m.created_at < $3 GROUP BY 2) x
		LEFT JOIN order_voids v ON v.item_id = x.line AND v.order_id = x.order_id
		GROUP BY 1`, []any{branchID, p.from, p.to, tz}, func(row pgx.Rows) error {
		var day, kind string
		var amt, n int64
		if err := row.Scan(&day, &kind, &amt, &n); err != nil {
			return err
		}
		x := byDay[day]
		if x == nil {
			return nil
		}
		v := amt
		if !costs {
			v = n
		}
		switch kind {
		case "void":
			x.Void += v
		case "fail":
			x.Fail += v
		default:
			x.Docs += v
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT to_char(d.received_at AT TIME ZONE $4, 'YYYY-MM-DD'), sum(x.lost), count(*)
		FROM stock_docs d JOIN LATERAL (SELECT sum(l.amount - l.got_amount) AS lost, sum(l.qty - l.got) AS gone FROM stock_doc_lines l
			WHERE l.doc_id = d.id) x ON x.gone > 0
		WHERE d.kind = 'transfer' AND d.status = 'done' AND (CASE d.loss_by WHEN 'to' THEN d.other_branch ELSE d.branch_id END) = $1
		AND d.received_at >= $2 AND d.received_at < $3 GROUP BY 1`, []any{branchID, p.from, p.to, tz}, func(row pgx.Rows) error {
		var day string
		var amt, n int64
		if err := row.Scan(&day, &amt, &n); err != nil {
			return err
		}
		if x := byDay[day]; x != nil {
			x.Transit += map[bool]int64{true: amt, false: n}[costs]
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// the stock items that lost the most, and who wrote the wastes
	order := "5 DESC"
	if !costs {
		order = "count(*) DESC"
	}
	if err := rowsEach(ctx, a.DB, `SELECT m.stock_item_id, s.name, s.unit, -sum(m.qty), -sum(m.amount)
		FROM stock_moves m JOIN stock_items s ON s.id = m.stock_item_id LEFT JOIN stock_docs d ON d.id = m.doc_id
		LEFT JOIN waste_reasons rs ON rs.id = d.reason_id
		WHERE m.branch_id=$1 AND m.created_at >= $2 AND m.created_at < $3 AND (m.kind = 'void_waste' OR (`+statsWasteMoves+` AND rs.wasted))
		GROUP BY 1, 2, 3 HAVING sum(m.qty) <> 0 OR sum(m.amount) <> 0 ORDER BY `+order+`, 1 LIMIT 10`, []any{branchID, p.from, p.to},
		func(row pgx.Rows) error {
			var x WasteItemRow
			var amt int64
			if err := row.Scan(&x.StockItemID, &x.Name, &x.Unit, &x.Qty, &amt); err != nil {
				return err
			}
			x.Amount = show(amt)
			r.Items = append(r.Items, x)
			return nil
		}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT `+fmt.Sprintf(personName, "u")+`, count(DISTINCT d.id) FILTER (WHERE d.status = 'posted'
			AND m.kind IN ('waste', 'fail_waste')), -sum(m.amount)
		FROM stock_moves m JOIN stock_docs d ON d.id = m.doc_id JOIN waste_reasons rs ON rs.id = d.reason_id
		LEFT JOIN users u ON u.id = d.created_by
		WHERE m.branch_id=$1 AND `+statsWasteMoves+` AND rs.wasted AND m.created_at >= $2 AND m.created_at < $3
		GROUP BY d.created_by, 1 ORDER BY 3 DESC, 2 DESC LIMIT 10`, []any{branchID, p.from, p.to}, func(row pgx.Rows) error {
		var x WastePersonRow
		var amt int64
		if err := row.Scan(&x.Name, &x.N, &amt); err != nil {
			return err
		}
		x.Amount = show(amt)
		r.People = append(r.People, x)
		return nil
	}); err != nil {
		return nil, err
	}

	if !stock {
		g, brands := &StatsGoods{}, statsBrands(u, branchID)
		var failed, voided int64
		if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT o.id), COALESCE(sum(oi.qty), 0), COALESCE(sum(oi.line_total), 0)
			FROM orders o JOIN order_items oi ON oi.order_id = o.id AND oi.prep_status <> 'cancelled'
			WHERE o.branch_id=$1 AND `+failClosedSQL+` AND o.closed_at >= $2 AND o.closed_at < $3`+brandOrders(4, "o.id"),
			branchID, p.from, p.to, brands).Scan(&g.FailOrders, &g.FailPortions, &failed); err != nil {
			return nil, err
		}
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(qty), 0), COALESCE(sum(amount), 0) FROM order_voids
			WHERE branch_id=$1 AND wasted AND created_at >= $2 AND created_at < $3`+brandOrders(4, "order_id"), branchID, p.from, p.to, brands).
			Scan(&g.VoidPortions, &voided); err != nil {
			return nil, err
		}
		if u == nil || u.Can(branchID, PermReconcile) {
			g.FailValue, g.VoidValue = &failed, &voided
		}
		r.Goods = g
	}
	return r, nil
}

// StatsWasteDocs are the wastes of a reason that took effect in the period
// (点一行看单子), those undone since among them, newest first.
type StatsWasteDocs struct {
	Period StatsPeriod `json:"period"`
	Wastes []Waste     `json:"wastes"`
}

const statsDocsMax = 200

// StoreWasteDocs is 店铺统计 · 报损, a reason's row opened.
func (a *App) StoreWasteDocs(ctx context.Context, u *User, branchID, reasonID int64, period, from, to string) (*StatsWasteDocs, error) {
	p, err := a.statsPeriodOf(ctx, branchID, period, from, to)
	if err != nil {
		return nil, err
	}
	ws, err := wasteDocs(ctx, a.DB, u, branchID, "d.reason_id=$2 AND d.posted_at >= $3 AND d.posted_at < $4", statsDocsMax,
		reasonID, p.from, p.to)
	if err != nil {
		return nil, err
	}
	return &StatsWasteDocs{Period: *p, Wastes: ws}, nil
}

// statsLost is TJ2 for the period and the one before: the wastes of the
// reasons that are waste, the voids after made, the losses on the way.
func (a *App) statsLost(ctx context.Context, branchID int64, p *StatsPeriod) (int64, int64, error) {
	var now, prev, tNow, tPrev int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(-sum(m.amount) FILTER (WHERE m.created_at >= $2 AND m.created_at < $3), 0),
			COALESCE(-sum(m.amount) FILTER (WHERE m.created_at >= $4 AND m.created_at < $5), 0)
		FROM stock_moves m LEFT JOIN stock_docs d ON d.id = m.doc_id LEFT JOIN waste_reasons rs ON rs.id = d.reason_id
		WHERE m.branch_id=$1 AND (m.kind = 'void_waste' OR (`+statsWasteMoves+` AND rs.wasted))
			AND ((m.created_at >= $2 AND m.created_at < $3) OR (m.created_at >= $4 AND m.created_at < $5))`,
		branchID, p.from, p.to, p.pfrom, p.pto).Scan(&now, &prev); err != nil {
		return 0, 0, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(x.lost) FILTER (WHERE d.received_at >= $2 AND d.received_at < $3), 0),
			COALESCE(sum(x.lost) FILTER (WHERE d.received_at >= $4 AND d.received_at < $5), 0)
		FROM stock_docs d JOIN LATERAL (SELECT sum(l.amount - l.got_amount) AS lost, sum(l.qty - l.got) AS gone FROM stock_doc_lines l
			WHERE l.doc_id = d.id) x ON x.gone > 0
		WHERE d.kind = 'transfer' AND d.status = 'done' AND (CASE d.loss_by WHEN 'to' THEN d.other_branch ELSE d.branch_id END) = $1
		AND ((d.received_at >= $2 AND d.received_at < $3) OR (d.received_at >= $4 AND d.received_at < $5))`,
		branchID, p.from, p.to, p.pfrom, p.pto).Scan(&tNow, &tPrev); err != nil {
		return 0, 0, err
	}
	return now + tNow, prev + tPrev, nil
}

func cmpDesc(x, y int64) int {
	switch {
	case x > y:
		return -1
	case x < y:
		return 1
	}
	return 0
}

// ---- 送失败 (§4.3) ----

// StatsFailed is the failed deliveries of the period: each one (a delivery
// tried again and failed again is two), what became of their orders, why,
// by whom, and what the closes kept, gave back and wasted.
type StatsFailed struct {
	Period StatsPeriod `json:"period"`
	// Money: the person may see takings (对账); Costs: what was wasted
	Money bool `json:"money"`
	Costs bool `json:"costs"`

	Fails     int `json:"fails"`
	PrevFails int `json:"prev_fails"`
	// Orders failed, of Out delivery orders that went out
	Orders int `json:"orders"`
	Out    int `json:"out"`
	// what became of the orders that failed: delivered in the end, closed
	// (by whose side), out again, still waiting for the store
	Delivered      int `json:"delivered"`
	Closed         int `json:"closed"`
	ClosedCustomer int `json:"closed_customer"`
	ClosedStore    int `json:"closed_store"`
	Again          int `json:"again"`
	Open           int `json:"open"`
	// the closes of the period: kept (takings), to give back and back to a
	// balance, the wastes of what came back
	Kept     *int64 `json:"kept"`
	GaveBack *int64 `json:"gave_back"`
	Wasted   *int64 `json:"wasted"`

	Reasons []StatsFailReason `json:"reasons"`
	Who     []StatsFailWho    `json:"who"`
	Rows    []StatsFailRow    `json:"rows"`
}

// StatsFailReason is so many failed deliveries for a reason.
type StatsFailReason struct {
	Code string `json:"code"`
	N    int    `json:"n"`
}

// StatsFailWho is a rider (or a courier service): their failed deliveries
// and the orders they took out in the period.
type StatsFailWho struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Fails int    `json:"fails"`
	Out   int    `json:"out"`
}

// StatsFailRow is a failed delivery, with what became of its order.
type StatsFailRow struct {
	At      time.Time `json:"at"`
	OrderID int64     `json:"order_id"`
	No      string    `json:"no"`
	Who     string    `json:"who"`
	Kind    string    `json:"kind"`
	Code    string    `json:"code"`
	Words   string    `json:"words,omitempty"`
	// Result: delivered, closed, again (out again) or open
	Result  string  `json:"result"`
	Fault   string  `json:"fault,omitempty"`
	Kept    *int64  `json:"kept,omitempty"`
	WasteID *int64  `json:"waste_id,omitempty"`
	WasteNo string  `json:"waste_no,omitempty"`
	Waste   *int64  `json:"waste,omitempty"`
	Closed  *string `json:"closed_reason,omitempty"`
}

const statsFailRowsMax = 500

// statsBrands are the brands whose orders a person's statistics add up:
// nil all of the store's (everyone who works on every brand, the platform,
// a job of the system's), else the brands they work on.
func statsBrands(u *User, branchID int64) []int64 {
	if u == nil || u.AllBrands(branchID) {
		return nil
	}
	return append([]int64{}, u.BrandsOf(branchID)...)
}

// brandOrders narrows a query to the orders of the brands in its
// parameter n (NULL: every order); col is its column of the order's id.
func brandOrders(n int, col string) string {
	return fmt.Sprintf(` AND ($%d::bigint[] IS NULL OR %s IN (SELECT bo.id FROM orders bo WHERE bo.brand_id = ANY($%d)))`, n, col, n)
}

// StoreFailedStats is 店铺统计 · 送失败.
func (a *App) StoreFailedStats(ctx context.Context, u *User, branchID int64, period, from, to string) (*StatsFailed, error) {
	p, err := a.statsPeriodOf(ctx, branchID, period, from, to)
	if err != nil {
		return nil, err
	}
	money := u == nil || u.Can(branchID, PermReconcile)
	costs := canCost(u, branchID)
	r := &StatsFailed{Period: *p, Money: money, Costs: costs, Reasons: []StatsFailReason{}, Who: []StatsFailWho{}, Rows: []StatsFailRow{}}
	// the orders of the brands the person works on (B31+B32-4, as the overview)
	brands := statsBrands(u, branchID)

	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE at >= $2 AND at < $3), count(DISTINCT order_id) FILTER (WHERE at >= $2 AND at < $3),
			count(*) FILTER (WHERE at >= $4 AND at < $5)
		FROM delivery_fails WHERE branch_id=$1 AND ((at >= $2 AND at < $3) OR (at >= $4 AND at < $5))`+brandOrders(6, "order_id"),
		branchID, p.from, p.to, p.pfrom, p.pto, brands).Scan(&r.Fails, &r.Orders, &r.PrevFails); err != nil {
		return nil, err
	}
	// the delivery orders that went out: taken by a rider, handed to a courier
	// (on the day it took the bag: one only booked, that never came, took
	// nothing out, review 1184f67 B34…-7)
	if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT order_id) FROM (
			SELECT order_id FROM delivery_tasks WHERE branch_id=$1 AND picked_up_at >= $2 AND picked_up_at < $3
			UNION SELECT order_id FROM courier_jobs WHERE branch_id=$1 AND handed_at >= $2 AND handed_at < $3) x
		WHERE true`+brandOrders(4, "x.order_id"),
		branchID, p.from, p.to, brands).Scan(&r.Out); err != nil {
		return nil, err
	}
	// what became of the orders that failed. Whose side a close was on is
	// counted of these same orders: it was counted of the closes written in
	// the period, so an order that failed yesterday and was closed today
	// showed "closed 0 (customer's side 1)" today and "closed 1 (0, 0)"
	// for yesterday (review 21f1e0c B37-11).
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE o.fulfillment_status = 'delivered'),
			count(*) FILTER (WHERE `+failClosedSQL+`),
			count(*) FILTER (WHERE `+failClosedSQL+` AND o.fail_fault = 'customer'),
			count(*) FILTER (WHERE `+failClosedSQL+` AND o.fail_fault = 'store'),
			count(*) FILTER (WHERE o.acceptance_status <> 'cancelled' AND o.fulfillment_status = 'delivery_failed'),
			count(*) FILTER (WHERE o.acceptance_status <> 'cancelled' AND o.fulfillment_status NOT IN ('delivered', 'delivery_failed'))
		FROM orders o WHERE o.id IN (SELECT order_id FROM delivery_fails WHERE branch_id=$1 AND at >= $2 AND at < $3)
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`,
		branchID, p.from, p.to, brands).Scan(&r.Delivered, &r.Closed, &r.ClosedCustomer, &r.ClosedStore, &r.Open, &r.Again); err != nil {
		return nil, err
	}
	// the money of the closes made in the period, as they were recorded
	// (kept is turnover of the day of the close)
	var kept, gave int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum((detail->>'kept')::bigint), 0),
			COALESCE(sum(COALESCE((detail->>'to_give_back')::bigint, 0) + COALESCE((detail->>'credit_back')::bigint, 0)), 0)
		FROM audit_logs WHERE branch_id=$1 AND action = 'order.closed_after_failed_delivery' AND created_at >= $2 AND created_at < $3`+
		brandOrders(4, "order_id"), branchID, p.from, p.to, brands).Scan(&kept, &gave); err != nil {
		return nil, err
	}
	var wasted int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(-sum(m.amount), 0) FROM stock_moves m JOIN stock_docs d ON d.id = m.doc_id
		WHERE m.branch_id=$1 AND d.fail_order_id IS NOT NULL AND m.kind IN ('fail_waste', 'waste_back') AND m.created_at >= $2 AND m.created_at < $3`+
		brandOrders(4, "d.fail_order_id"), branchID, p.from, p.to, brands).Scan(&wasted); err != nil {
		return nil, err
	}
	if money {
		r.Kept, r.GaveBack = &kept, &gave
	}
	if costs {
		r.Wasted = &wasted
	}

	if err := rowsEach(ctx, a.DB, `SELECT CASE WHEN code = '' THEN 'other' ELSE code END, count(*) FROM delivery_fails
		WHERE branch_id=$1 AND at >= $2 AND at < $3`+brandOrders(4, "order_id")+` GROUP BY 1 ORDER BY 2 DESC, 1`,
		[]any{branchID, p.from, p.to, brands}, func(row pgx.Rows) error {
			var x StatsFailReason
			if err := row.Scan(&x.Code, &x.N); err != nil {
				return err
			}
			r.Reasons = append(r.Reasons, x)
			return nil
		}); err != nil {
		return nil, err
	}
	// by rider and courier service: their failures, what they took out
	if err := rowsEach(ctx, a.DB, `WITH f AS (SELECT f.rider_id, j.service, count(*) AS n FROM delivery_fails f
				LEFT JOIN courier_jobs j ON j.id = f.courier_job_id
			WHERE f.branch_id=$1 AND f.at >= $2 AND f.at < $3`+brandOrders(4, "f.order_id")+` GROUP BY 1, 2),
		o AS (SELECT rider_id, NULL::text AS service, count(*) AS n FROM delivery_tasks
				WHERE branch_id=$1 AND picked_up_at >= $2 AND picked_up_at < $3`+brandOrders(4, "order_id")+` GROUP BY 1
			UNION ALL SELECT NULL, service, count(DISTINCT order_id) FROM courier_jobs
				WHERE branch_id=$1 AND handed_at >= $2 AND handed_at < $3`+brandOrders(4, "order_id")+` GROUP BY 2)
		SELECT CASE WHEN f.rider_id IS NULL THEN COALESCE(f.service, '') ELSE `+fmt.Sprintf(personName, "u")+` END,
			CASE WHEN f.rider_id IS NULL THEN 'courier' ELSE 'rider' END,
			f.n, COALESCE(o.n, 0)
		FROM f LEFT JOIN o ON o.rider_id IS NOT DISTINCT FROM f.rider_id AND o.service IS NOT DISTINCT FROM f.service
		LEFT JOIN users u ON u.id = f.rider_id
		ORDER BY 3 DESC, 1`, []any{branchID, p.from, p.to, brands}, func(row pgx.Rows) error {
		var x StatsFailWho
		if err := row.Scan(&x.Name, &x.Kind, &x.Fails, &x.Out); err != nil {
			return err
		}
		r.Who = append(r.Who, x)
		return nil
	}); err != nil {
		return nil, err
	}

	// each failure, newest first
	err = rowsEach(ctx, a.DB, `SELECT f.at, o.id, o.public_no,
			CASE WHEN f.rider_id IS NULL THEN COALESCE(j.service, '') ELSE `+fmt.Sprintf(personName, "u")+` END,
			CASE WHEN f.rider_id IS NULL THEN 'courier' ELSE 'rider' END, f.code, f.words,
			CASE WHEN o.fulfillment_status = 'delivered' THEN 'delivered'
				WHEN o.acceptance_status = 'cancelled' THEN 'closed'
				WHEN o.fulfillment_status = 'delivery_failed' THEN 'open' ELSE 'again' END,
			o.fail_fault, o.fail_kept, o.close_reason, d.id, d.seq, d.total
		FROM delivery_fails f JOIN orders o ON o.id = f.order_id
		LEFT JOIN users u ON u.id = f.rider_id LEFT JOIN courier_jobs j ON j.id = f.courier_job_id
		LEFT JOIN stock_docs d ON d.fail_order_id = o.id AND d.status = 'posted'
		WHERE f.branch_id=$1 AND f.at >= $2 AND f.at < $3 AND ($5::bigint[] IS NULL OR o.brand_id = ANY($5))
		ORDER BY f.at DESC, f.id DESC LIMIT $4`,
		[]any{branchID, p.from, p.to, statsFailRowsMax, brands}, func(row pgx.Rows) error {
			var x StatsFailRow
			var kept int64
			var reason string
			var docID, seq, total *int64
			if err := row.Scan(&x.At, &x.OrderID, &x.No, &x.Who, &x.Kind, &x.Code, &x.Words, &x.Result, &x.Fault, &kept, &reason,
				&docID, &seq, &total); err != nil {
				return err
			}
			if x.Result == "closed" {
				if money {
					x.Kept = &kept
				}
				if len(reason) > 5 && reason[:5] == "fail_" {
					c := reason[5:]
					x.Closed = &c
				} else {
					x.Closed = &reason
				}
			} else {
				x.Fault = ""
			}
			if docID != nil {
				x.WasteID, x.WasteNo = docID, docNo("waste", int(*seq))
				if costs {
					x.Waste = total
				}
			}
			r.Rows = append(r.Rows, x)
			return nil
		})
	return r, err
}

// ---- 概况 (§4.4) ----

// StatsOverview is 店铺统计 · 概况. The takings are the takings page's
// (TJ3): the same Reconciliation of the whole store, by the day the orders
// were paid, so they are what 财务 → 对账 adds up for these days and what
// the head office's sales report gives for the store; the orders by how
// they were served, the days, the channels and the goods split that same
// set of orders as the sales report does (salesCells, goodsSold), so each
// adds up to it. What was lost: TJ2 at cost, the orders that failed to be
// delivered, the money given back for goods. Money is for who may
// reconcile, the waste's cost for who may see costs: null otherwise.
type StatsOverview struct {
	Period StatsPeriod `json:"period"`
	Money  bool        `json:"money"`
	Costs  bool        `json:"costs"`
	Stock  bool        `json:"stock"`

	Count     int    `json:"count"`
	PrevCount int    `json:"prev_count"`
	Total     *int64 `json:"total"`
	PrevTotal *int64 `json:"prev_total"`
	// Average is the takings per order (客单价, HQFinRecon.Average)
	Average *int64 `json:"average"`
	// Refunds is the money given back for goods in the period (退货退款),
	// Net the takings less it
	Refunds *int64 `json:"refunds"`
	Net     *int64 `json:"net"`

	// Serves is the orders by how they were served: delivery, dine_in,
	// pickup, service, parcel (only those there are)
	Serves   []StatsCell `json:"serves"`
	Days     []StatsCell `json:"days"`
	Channels []StatsCell `json:"channels"`
	Items    []StatsItem `json:"items"`

	// Lost is TJ2 (a store keeping stock, for who may see costs);
	// FailOrders the orders that failed to be delivered in the period
	Lost       *int64 `json:"lost"`
	FailOrders int    `json:"fail_orders"`
}

// StatsCell is so many orders and what they came to, under a key.
type StatsCell struct {
	Key    string `json:"key"`
	Count  int    `json:"count"`
	Amount *int64 `json:"amount"`
}

// StatsItem is a good sold: portions, and what they brought in 不含税
// (BK5, as the sales report and the margin report).
type StatsItem struct {
	ItemID int64  `json:"item_id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Qty    int    `json:"qty"`
	Amount *int64 `json:"amount"`
}

// statsServeSQL is how an order was served, one each.
const statsServeSQL = `(CASE WHEN o.kind = 'parcel' THEN 'parcel' WHEN o.kind = 'service' THEN 'service'
	WHEN o.service_type = 'dine_in' THEN 'dine_in' WHEN o.service_type = 'pickup' THEN 'pickup' ELSE 'delivery' END)`

// StatsServes are the ways an order is served, as the page lists them.
var StatsServes = []string{"delivery", "dine_in", "pickup", "service", "parcel"}

// StoreOverview is 店铺统计 · 概况.
func (a *App) StoreOverview(ctx context.Context, u *User, branchID int64, period, from, to string) (*StatsOverview, error) {
	p, err := a.statsPeriodOf(ctx, branchID, period, from, to)
	if err != nil {
		return nil, err
	}
	stock, err := stockEnabled(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	money := u == nil || u.Can(branchID, PermReconcile)
	costs := canCost(u, branchID)
	show := func(v int64) *int64 {
		if !money {
			return nil
		}
		return &v
	}
	r := &StatsOverview{Period: *p, Money: money, Costs: costs, Stock: stock, Serves: []StatsCell{}, Days: []StatsCell{},
		Channels: []StatsCell{}, Items: []StatsItem{}}
	// someone who works on some of the store's brands is given those, as on
	// the takings page (docs/MULTI_BRAND_DESIGN.md §13): they were given
	// the whole store's takings, channels and goods here (review 21f1e0c
	// B31+B32-4)
	brands := statsBrands(u, branchID)

	// TJ3: the takings page, these days and the days before
	now, err := a.Reconciliation(ctx, branchID, brands, p.From, p.To)
	if err != nil {
		return nil, err
	}
	prev, err := a.Reconciliation(ctx, branchID, brands, p.PrevFrom, p.PrevTo)
	if err != nil {
		return nil, err
	}
	sum := finRecon(now)
	r.Count, r.PrevCount = sum.Count, prev.Count
	r.Total, r.PrevTotal, r.Average = show(sum.Total), show(prev.Total), show(sum.Average())
	r.Refunds, r.Net = show(sum.Refunds), show(sum.Net)

	// every key that has orders; every day, with orders or not
	w := reconWin{from: p.From, to: p.To}
	cells := func(key string, keys []string, every bool) ([]StatsCell, error) {
		got, err := salesCells(ctx, a.DB, w, branchID, brands, "", key)
		if err != nil {
			return nil, err
		}
		out := []StatsCell{}
		for _, k := range keys {
			if c, ok := got[branchID][k]; ok || every {
				out = append(out, StatsCell{Key: k, Count: c.Count, Amount: show(c.Amount)})
			}
		}
		return out, nil
	}
	if r.Serves, err = cells(statsServeSQL, StatsServes, false); err != nil {
		return nil, err
	}
	if r.Channels, err = cells(hqChannelSQL, HQChannels, false); err != nil {
		return nil, err
	}
	if r.Days, err = cells(`((o.paid_at AT TIME ZONE b.timezone)::date)::text`, p.days(), true); err != nil {
		return nil, err
	}

	// the goods: a head office good as one, the store's own by its good, a
	// line of no good by its name
	lines, err := goodsSold(ctx, a.DB, w, branchID, brands, "")
	if err != nil {
		return nil, err
	}
	type item struct {
		StatsItem
		amount int64
	}
	byKey := map[string]*item{}
	var items []*item
	for _, l := range lines[branchID] {
		key := "line:" + l.name
		switch {
		case l.hq > 0:
			key = fmt.Sprintf("hq:%d", l.hq)
		case l.item > 0:
			key = fmt.Sprintf("item:%d", l.item)
		}
		it := byKey[key]
		if it == nil {
			it = &item{StatsItem: StatsItem{ItemID: l.item, Code: l.code, Name: l.name}}
			byKey[key] = it
			items = append(items, it)
		}
		it.Qty += l.qty
		it.amount += l.base
	}
	// the most portions first; then what they brought in; then by name
	slices.SortStableFunc(items, func(x, y *item) int {
		if c := cmpDesc(int64(x.Qty), int64(y.Qty)); c != 0 {
			return c
		}
		if c := cmpDesc(x.amount, y.amount); c != 0 {
			return c
		}
		return strings.Compare(x.Name, y.Name)
	})
	for _, it := range items {
		it.Amount = show(it.amount)
		r.Items = append(r.Items, it.StatsItem)
	}

	// what was lost
	if stock && costs {
		lost, _, err := a.statsLost(ctx, branchID, p)
		if err != nil {
			return nil, err
		}
		r.Lost = &lost
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT order_id) FROM delivery_fails WHERE branch_id=$1 AND at >= $2 AND at < $3`+
		brandOrders(4, "order_id"), branchID, p.from, p.to, brands).Scan(&r.FailOrders); err != nil {
		return nil, err
	}
	return r, nil
}
