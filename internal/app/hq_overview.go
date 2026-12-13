package app

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The head office's home (docs/CHAIN_DESIGN.md §12.1): today (or yesterday,
// this week, this month) of every store in reach, side by side; the totals
// by currency (pesos and Singapore dollars are not added up or converted);
// and what needs the boss's eye.
//
// Each store's takings, orders and refunds are its own reconciliation of the
// period (Reconciliation, the store's 对账 page), and a total is those
// stores' figures added up (LS6): nothing is worked out a second way. The
// change on last week compares the period so far with as long a stretch of
// the period before, both by what the paid orders came to, so that 14:20
// today is held against 14:20 a week ago, not against all of that day.

type HQStoreDay struct {
	BranchID    int64      `json:"branch_id"`
	Name        string     `json:"name"`
	City        string     `json:"city"`
	Currency    string     `json:"currency"`
	Status      string     `json:"status"`
	PausedAt    *time.Time `json:"paused_at"`
	Groups      []int64    `json:"groups"`
	From        string     `json:"from"`
	To          string     `json:"to"`
	Sales       int64      `json:"sales"`
	Orders      int        `json:"orders"`
	Avg         int64      `json:"avg"`
	Refunds     int64      `json:"refunds"`
	RefundCount int        `json:"refund_count"`
	// ChangeBP is the change of the takings on the stretch before, in basis
	// points (−3400 = 34% down); nil when that stretch took nothing.
	ChangeBP *int64 `json:"change_bp"`
	// InProgress: orders not finished now; Timeouts: orders not accepted
	// in time in the period; BadReviews: reviews of 1 or 2 stars.
	InProgress int `json:"in_progress"`
	Timeouts   int `json:"timeouts"`
	BadReviews int `json:"bad_reviews"`
	Voids      int `json:"voids"`
	// Hours: orders paid in each hour of the store's day (one-day periods).
	Hours     []int `json:"hours,omitempty"`
	now, prev int64
}

type HQTotal struct {
	Currency    string `json:"currency"`
	Stores      int    `json:"stores"`
	Sales       int64  `json:"sales"`
	Orders      int    `json:"orders"`
	Avg         int64  `json:"avg"`
	Refunds     int64  `json:"refunds"`
	RefundCount int    `json:"refund_count"`
	ChangeBP    *int64 `json:"change_bp"`
	InProgress  int    `json:"in_progress"`
	Timeouts    int    `json:"timeouts"`
	BadReviews  int    `json:"bad_reviews"`
	now, prev   int64
}

// HQTodo is one thing that needs the head office (要处理的).
type HQTodo struct {
	// Kind: paused, drop, voids, checklist, requests, transfer_loss, stock
	Kind     string   `json:"kind"`
	BranchID int64    `json:"branch_id"`
	Store    string   `json:"store"`
	N        int      `json:"n"`
	Minutes  int      `json:"minutes,omitempty"`
	Names    []string `json:"names,omitempty"`
	// Warn: red, it is about the customers now; the rest are reminders.
	Warn bool `json:"warn"`
}

type HQOverview struct {
	Period string       `json:"period"`
	Group  int64        `json:"group"`
	Stores []HQStoreDay `json:"stores"`
	Totals []HQTotal    `json:"totals"`
	Todos  []HQTodo     `json:"todos"`
	Groups []HQGroup    `json:"groups"`
	At     time.Time    `json:"at"`
}

// hqPeriod is the store's days of a period, and the stretch of time it has
// run so far with the same stretch before it.
func hqPeriod(period string, now time.Time, loc *time.Location) (from, to string, cur, prev [2]time.Time) {
	local := now.In(loc)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	var start, end time.Time
	switch period {
	case "yesterday":
		start, end = day.AddDate(0, 0, -1), day
	case "week":
		wd := (int(day.Weekday()) + 6) % 7 // Monday first
		start, end = day.AddDate(0, 0, -wd), day.AddDate(0, 0, 1)
	case "month":
		start, end = time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, loc), day.AddDate(0, 0, 1)
	default:
		start, end = day, day.AddDate(0, 0, 1)
	}
	from, to = start.Format(time.DateOnly), end.AddDate(0, 0, -1).Format(time.DateOnly)
	stop := end
	if now.Before(stop) {
		stop = now
	}
	cur = [2]time.Time{start, stop}
	var pstart time.Time
	if period == "month" {
		pstart = start.AddDate(0, -1, 0)
	} else {
		pstart = start.AddDate(0, 0, -7)
	}
	pend := pstart.Add(stop.Sub(start))
	if period == "month" && pend.After(start) {
		pend = start
	}
	prev = [2]time.Time{pstart, pend}
	return
}

// HQOverviewOf is the head office's home for a period: today, yesterday,
// week or month; groupID narrows it to one group.
func (a *App) HQOverviewOf(ctx context.Context, s *HQScope, u *User, period string, groupID int64, now time.Time) (*HQOverview, error) {
	switch period {
	case "today", "yesterday", "week", "month":
	case "":
		period = "today"
	default:
		return nil, ErrValidation("period must be today, yesterday, week or month")
	}
	ids, err := a.storesOf(ctx, s, groupID)
	if err != nil {
		return nil, err
	}
	all, err := a.hqStores(ctx, s)
	if err != nil {
		return nil, err
	}
	out := &HQOverview{Period: period, Group: groupID, Stores: []HQStoreDay{}, Totals: []HQTotal{}, Todos: []HQTodo{}, At: now}
	if out.Groups, err = a.hqGroups(ctx, s.MerchantID); err != nil {
		return nil, err
	}
	for _, st := range all {
		if !slices.Contains(ids, st.ID) {
			continue
		}
		d, err := a.hqStoreDay(ctx, st, period, now)
		if err != nil {
			return nil, err
		}
		out.Stores = append(out.Stores, *d)
	}
	// totals by currency, in the order the currencies first come
	for _, d := range out.Stores {
		i := slices.IndexFunc(out.Totals, func(t HQTotal) bool { return t.Currency == d.Currency })
		if i < 0 {
			out.Totals = append(out.Totals, HQTotal{Currency: d.Currency})
			i = len(out.Totals) - 1
		}
		t := &out.Totals[i]
		t.Stores++
		t.Sales += d.Sales
		t.Orders += d.Orders
		t.Refunds += d.Refunds
		t.RefundCount += d.RefundCount
		t.InProgress += d.InProgress
		t.Timeouts += d.Timeouts
		t.BadReviews += d.BadReviews
		t.now += d.now
		t.prev += d.prev
	}
	for i := range out.Totals {
		t := &out.Totals[i]
		if t.Orders > 0 {
			t.Avg = mulDivRound(t.Sales, 1, int64(t.Orders))
		}
		t.ChangeBP = changeBP(t.now, t.prev)
	}
	// what needs the head office: from today's figures, whatever period
	// the page shows
	for _, st := range all {
		if !slices.Contains(ids, st.ID) {
			continue
		}
		todos, err := a.hqTodos(ctx, st, u, period, out, now)
		if err != nil {
			return nil, err
		}
		out.Todos = append(out.Todos, todos...)
	}
	slices.SortStableFunc(out.Todos, func(x, y HQTodo) int {
		if x.Warn != y.Warn {
			if x.Warn {
				return -1
			}
			return 1
		}
		return 0
	})
	return out, nil
}

func changeBP(now, prev int64) *int64 {
	if prev <= 0 {
		return nil
	}
	bp := (now - prev) * 10000 / prev
	return &bp
}

// paidTakings is what the paid orders of a stretch of time came to, as the
// reconciliation counts them (an order a platform or the store cancelled
// after it was paid in advance brings nothing).
const paidTakings = `SELECT COALESCE(sum(` + receivableSQL + `), 0) FROM orders o
	WHERE o.branch_id = $1 AND o.payment_status = 'paid' AND o.paid_at >= $2 AND o.paid_at < $3
	AND NOT (o.acceptance_status IN ('cancelled', 'rejected') AND (o.order_type = 'platform' OR ` + prepaidSQL + `))`

func (a *App) hqStoreDay(ctx context.Context, st HQStore, period string, now time.Time) (*HQStoreDay, error) {
	loc := (&Branch{Timezone: st.Timezone}).location()
	from, to, cur, prev := hqPeriod(period, now, loc)
	d := &HQStoreDay{BranchID: st.ID, Name: st.Name, City: st.City, Currency: st.Currency, Status: st.Status, PausedAt: st.PausedAt,
		Groups: st.Groups, From: from, To: to}
	r, err := a.Reconciliation(ctx, st.ID, nil, from, to)
	if err != nil {
		return nil, err
	}
	d.Sales, d.Orders, d.Refunds, d.RefundCount = r.Total, r.Count, r.Refunds.Total, r.Refunds.Count
	if d.Orders > 0 {
		d.Avg = mulDivRound(d.Sales, 1, int64(d.Orders))
	}
	if err := a.DB.QueryRow(ctx, paidTakings, st.ID, cur[0], cur[1]).Scan(&d.now); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, paidTakings, st.ID, prev[0], prev[1]).Scan(&d.prev); err != nil {
		return nil, err
	}
	d.ChangeBP = changeBP(d.now, d.prev)
	start, end := cur[0], cur[0]
	if t, err := time.ParseInLocation(time.DateOnly, to, loc); err == nil {
		end = t.AddDate(0, 0, 1)
	}
	if err := a.DB.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM orders o WHERE o.branch_id = $1 AND o.acceptance_status IN ('pending', 'accepted')
				AND o.completed_at IS NULL AND o.closed_at IS NULL),
			(SELECT count(*) FROM orders o WHERE o.branch_id = $1 AND o.close_reason = 'accept_timeout' AND o.created_at >= $2 AND o.created_at < $3),
			(SELECT count(*) FROM reviews r WHERE r.branch_id = $1 AND r.rating <= 2 AND r.created_at >= $2 AND r.created_at < $3),
			(SELECT count(DISTINCT v.order_id) FROM order_voids v WHERE v.branch_id = $1 AND v.created_at >= $2 AND v.created_at < $3)`,
		st.ID, start, end).Scan(&d.InProgress, &d.Timeouts, &d.BadReviews, &d.Voids); err != nil {
		return nil, err
	}
	if period != "today" {
		d.InProgress = 0
	}
	if period == "today" || period == "yesterday" {
		d.Hours = make([]int, 24)
		if err := rowsEach(ctx, a.DB, `SELECT extract(hour FROM o.paid_at AT TIME ZONE $4)::int, count(*) FROM orders o
			WHERE o.branch_id = $1 AND o.payment_status = 'paid' AND o.paid_at >= $2 AND o.paid_at < $3
			AND NOT (o.acceptance_status IN ('cancelled', 'rejected') AND (o.order_type = 'platform' OR `+prepaidSQL+`))
			GROUP BY 1`, []any{st.ID, start, end, st.Timezone}, func(r pgx.Rows) error {
			var h, n int
			if err := r.Scan(&h, &n); err != nil {
				return err
			}
			if h >= 0 && h < 24 {
				d.Hours[h] = n
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// The thresholds of 要处理的 (§12.1).
const (
	hqPausedMinutes = 60   // paused for more than an hour
	hqDropBP        = 3000 // takings 30% or more below last week so far
	hqDropMinPrev   = 5    // ... when last week had at least this many orders by now
	hqVoidsMin      = 3    // three orders or more with goods taken off today
)

func (a *App) hqTodos(ctx context.Context, st HQStore, u *User, period string, ov *HQOverview, now time.Time) ([]HQTodo, error) {
	var out []HQTodo
	if st.Status == "paused" && st.PausedAt != nil {
		if m := int(now.Sub(*st.PausedAt) / time.Minute); m >= hqPausedMinutes {
			out = append(out, HQTodo{Kind: "paused", BranchID: st.ID, Store: st.Name, Minutes: m, Warn: true})
		}
	}
	// today's figures: from the page when it shows today, read otherwise
	var day *HQStoreDay
	if period == "today" {
		for i := range ov.Stores {
			if ov.Stores[i].BranchID == st.ID {
				day = &ov.Stores[i]
			}
		}
	}
	if day == nil {
		var err error
		if day, err = a.hqStoreDay(ctx, st, "today", now); err != nil {
			return nil, err
		}
	}
	if st.Status == "open" && day.ChangeBP != nil && *day.ChangeBP <= -hqDropBP {
		loc := (&Branch{Timezone: st.Timezone}).location()
		_, _, _, prev := hqPeriod("today", now, loc)
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM orders o WHERE o.branch_id = $1 AND o.payment_status = 'paid'
			AND o.paid_at >= $2 AND o.paid_at < $3`, st.ID, prev[0], prev[1]).Scan(&n); err != nil {
			return nil, err
		}
		if n >= hqDropMinPrev {
			out = append(out, HQTodo{Kind: "drop", BranchID: st.ID, Store: st.Name, N: int(-*day.ChangeBP / 100), Warn: true})
		}
	}
	if day.Voids >= hqVoidsMin {
		out = append(out, HQTodo{Kind: "voids", BranchID: st.ID, Store: st.Name, N: day.Voids, Warn: true})
	}
	ck, err := a.ChecklistBadge(ctx, st.ID, now)
	if err != nil {
		return nil, err
	}
	if ck.Overdue > 0 {
		out = append(out, HQTodo{Kind: "checklist", BranchID: st.ID, Store: st.Name, N: ck.Overdue})
	}
	if u != nil && u.RoleIn(st.ID) != "" {
		n, err := a.RequestBadge(ctx, u, st.ID)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			out = append(out, HQTodo{Kind: "requests", BranchID: st.ID, Store: st.Name, N: n})
		}
	}
	// transfers sent from here that came short and the store did not agree
	// to bear: the head office says who bears it (G1)
	var disputed int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_docs WHERE branch_id=$1 AND kind='transfer' AND loss_state='disputed'`,
		st.ID).Scan(&disputed); err != nil {
		return nil, err
	}
	if disputed > 0 {
		out = append(out, HQTodo{Kind: "transfer_loss", BranchID: st.ID, Store: st.Name, N: disputed, Warn: true})
	}
	var low []string
	if err := rowsEach(ctx, a.DB, `SELECT s.name FROM stock_levels l
		JOIN stock_items s ON s.id = l.stock_item_id
		JOIN inventory_settings i ON i.branch_id = l.branch_id AND i.enabled
		WHERE l.branch_id = $1 AND NOT s.archived AND NOT l.unused
			AND ((l.alert_qty IS NOT NULL AND l.qty - l.held < l.alert_qty)
				OR (l.alert_days IS NOT NULL AND l.daily_use > 0 AND l.qty - l.held < l.alert_days * l.daily_use))
		ORDER BY l.qty - l.held, s.name`, []any{st.ID}, func(r pgx.Rows) error {
		var n string
		if err := r.Scan(&n); err != nil {
			return err
		}
		low = append(low, n)
		return nil
	}); err != nil {
		return nil, err
	}
	if len(low) > 0 {
		t := HQTodo{Kind: "stock", BranchID: st.ID, Store: st.Name, N: len(low)}
		t.Names = low[:min(3, len(low))]
		out = append(out, t)
	}
	return out, nil
}
