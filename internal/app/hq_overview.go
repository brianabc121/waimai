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
// period (the sums of the store's 对账 page, read for every store at once:
// hq_recon.go), and a total is those stores' figures added up (LS6): nothing
// is worked out a second way. However many stores there are, the page asks
// the same number of questions (docs/RECOMPUTE_DESIGN.md CF12). The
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
	all = slices.DeleteFunc(all, func(st HQStore) bool { return !slices.Contains(ids, st.ID) })
	if out.Stores, err = a.hqStoreDays(ctx, all, period, now); err != nil {
		return nil, err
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
	if out.Todos, err = a.hqTodos(ctx, all, u, period, out.Stores, now); err != nil {
		return nil, err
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

// storeSpan is a store and a stretch of time.
type storeSpan struct {
	Branch   int64
	From, To time.Time
}

// spanArgs are the stretches as $1 to $5 of a query: w(store, f, t) of
// storeSpans, and from the first moment to the last of any of them, known
// when the query is planned (inSpan).
func spanArgs(spans []storeSpan) []any {
	ids, from, to := make([]int64, len(spans)), make([]time.Time, len(spans)), make([]time.Time, len(spans))
	for i, x := range spans {
		ids[i], from[i], to[i] = x.Branch, x.From, x.To
	}
	return []any{ids, from, to, slices.MinFunc(from, time.Time.Compare), slices.MaxFunc(to, time.Time.Compare)}
}

const storeSpans = `unnest($1::bigint[], $2::timestamptz[], $3::timestamptz[]) w(store, f, t)`

// inSpan: the time col is in the store's stretch.
func inSpan(col string) string {
	return `(` + col + ` >= $4 AND ` + col + ` < $5 AND ` + col + ` >= w.f AND ` + col + ` < w.t)`
}

// paidIn is what the paid orders of a stretch of time came to, as the
// reconciliation counts them (an order a platform or the store cancelled
// after it was paid in advance brings nothing); orders is how many were
// paid, those too.
type paidIn struct {
	took   int64
	orders int
}

func paidSpans(ctx context.Context, q Querier, spans []storeSpan) (map[int64]paidIn, error) {
	return sumsByStore(ctx, q, `SELECT o.branch_id, COALESCE(sum(`+receivableSQL+`) FILTER (WHERE NOT `+noTakingsSQL+`), 0), count(*)
		FROM `+storeSpans+` JOIN orders o ON o.branch_id = w.store AND o.payment_status = 'paid' AND `+inSpan("o.paid_at")+`
		GROUP BY o.branch_id`, spanArgs(spans), func(x *paidIn) []any { return []any{&x.took, &x.orders} })
}

// voidedOrders is how many orders had goods taken off in each stretch.
func voidedOrders(ctx context.Context, q Querier, spans []storeSpan) (map[int64]int, error) {
	return sumsByStore(ctx, q, `SELECT v.branch_id, count(DISTINCT v.order_id)
		FROM `+storeSpans+` JOIN order_voids v ON v.branch_id = w.store AND `+inSpan("v.created_at")+`
		GROUP BY v.branch_id`, spanArgs(spans), func(n *int) []any { return []any{n} })
}

// hqSpans is the stretches of a period of the stores, each by its own clock:
// so far, as long a stretch before, and the whole days of it.
func hqSpans(stores []HQStore, period string, now time.Time) (days []storeDays, cur, prev, whole []storeSpan) {
	for _, st := range stores {
		loc := (&Branch{Timezone: st.Timezone}).location()
		from, to, c, p := hqPeriod(period, now, loc)
		end := c[0]
		if t, err := time.ParseInLocation(time.DateOnly, to, loc); err == nil {
			end = t.AddDate(0, 0, 1)
		}
		days = append(days, storeDays{st.ID, from, to})
		cur = append(cur, storeSpan{st.ID, c[0], c[1]})
		prev = append(prev, storeSpan{st.ID, p[0], p[1]})
		whole = append(whole, storeSpan{st.ID, c[0], end})
	}
	return
}

// hqStoreDays is every store's line for the period.
func (a *App) hqStoreDays(ctx context.Context, stores []HQStore, period string, now time.Time) ([]HQStoreDay, error) {
	out := []HQStoreDay{}
	if len(stores) == 0 {
		return out, nil
	}
	days, cur, prev, whole := hqSpans(stores, period, now)
	took, err := a.hqTakings(ctx, days, nil)
	if err != nil {
		return nil, err
	}
	so, err := paidSpans(ctx, a.DB, cur)
	if err != nil {
		return nil, err
	}
	before, err := paidSpans(ctx, a.DB, prev)
	if err != nil {
		return nil, err
	}
	voids, err := voidedOrders(ctx, a.DB, whole)
	if err != nil {
		return nil, err
	}
	type counts struct{ timeouts, bad, open int }
	n, err := sumsByStore(ctx, a.DB, `SELECT w.store,
			(SELECT count(*) FROM orders o WHERE o.branch_id = w.store AND o.close_reason = 'accept_timeout' AND `+inSpan("o.created_at")+`),
			(SELECT count(*) FROM reviews r WHERE r.branch_id = w.store AND r.rating <= 2 AND `+inSpan("r.created_at")+`),
			CASE WHEN $6 THEN (SELECT count(*) FROM orders o WHERE o.branch_id = w.store AND o.acceptance_status IN ('pending', 'accepted')
				AND o.completed_at IS NULL AND o.closed_at IS NULL) ELSE 0 END
		FROM `+storeSpans, append(spanArgs(whole), period == "today"),
		func(x *counts) []any { return []any{&x.timeouts, &x.bad, &x.open} })
	if err != nil {
		return nil, err
	}
	// orders paid in each hour of the store's day
	hours := map[int64][]int{}
	if period == "today" || period == "yesterday" {
		for _, st := range stores {
			hours[st.ID] = make([]int, 24)
		}
		if err := rowsEach(ctx, a.DB, `SELECT o.branch_id, extract(hour FROM o.paid_at AT TIME ZONE b.timezone)::int, count(*)
			FROM `+storeSpans+` JOIN branches b ON b.id = w.store
				JOIN orders o ON o.branch_id = b.id AND o.payment_status = 'paid' AND `+inSpan("o.paid_at")+`
			WHERE NOT `+noTakingsSQL+` GROUP BY 1, 2`, spanArgs(whole), func(r pgx.Rows) error {
			var id int64
			var h, n int
			if err := r.Scan(&id, &h, &n); err != nil {
				return err
			}
			if h >= 0 && h < 24 {
				hours[id][h] = n
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	for i, st := range stores {
		r, c := took[st.ID], n[st.ID]
		d := HQStoreDay{BranchID: st.ID, Name: st.Name, City: st.City, Currency: st.Currency, Status: st.Status, PausedAt: st.PausedAt,
			Groups: st.Groups, From: days[i].From, To: days[i].To, Sales: r.Total, Orders: r.Count, Refunds: r.Refunds, RefundCount: r.RefundCount,
			InProgress: c.open, Timeouts: c.timeouts, BadReviews: c.bad, Voids: voids[st.ID], Hours: hours[st.ID],
			now: so[st.ID].took, prev: before[st.ID].took}
		if d.Orders > 0 {
			d.Avg = mulDivRound(d.Sales, 1, int64(d.Orders))
		}
		d.ChangeBP = changeBP(d.now, d.prev)
		out = append(out, d)
	}
	return out, nil
}

// The thresholds of 要处理的 (§12.1).
const (
	hqPausedMinutes = 60   // paused for more than an hour
	hqDropBP        = 3000 // takings 30% or more below last week so far
	hqDropMinPrev   = 5    // ... when last week had at least this many orders by now
	hqVoidsMin      = 3    // three orders or more with goods taken off today
)

// hqTodos is what needs the head office, store by store: from today's
// figures, whatever period the page shows (days: the page's lines).
func (a *App) hqTodos(ctx context.Context, stores []HQStore, u *User, period string, days []HQStoreDay, now time.Time) ([]HQTodo, error) {
	out := []HQTodo{}
	if len(stores) == 0 {
		return out, nil
	}
	ids := make([]int64, len(stores))
	for i, st := range stores {
		ids[i] = st.ID
	}
	_, cur, prev, whole := hqSpans(stores, "today", now)
	before, err := paidSpans(ctx, a.DB, prev)
	if err != nil {
		return nil, err
	}
	change, voids := map[int64]*int64{}, map[int64]int{}
	if period == "today" {
		for _, d := range days {
			change[d.BranchID], voids[d.BranchID] = d.ChangeBP, d.Voids
		}
	} else {
		so, err := paidSpans(ctx, a.DB, cur)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			change[id] = changeBP(so[id].took, before[id].took)
		}
		if voids, err = voidedOrders(ctx, a.DB, whole); err != nil {
			return nil, err
		}
	}
	count := func(n *int) []any { return []any{n} }
	overdue, err := sumsByStore(ctx, a.DB, `SELECT r.branch_id, count(*) FROM checklist_marks m JOIN checklist_runs r ON r.id = m.run_id
		WHERE r.branch_id = ANY($1) AND `+ckOverdueSQL+` GROUP BY r.branch_id`, []any{ids, now}, count)
	if err != nil {
		return nil, err
	}
	// the stores with anything for someone to decide: the others need no look
	asked, err := sumsByStore(ctx, a.DB, `SELECT s, count(*) FROM (
			SELECT r.branch_id AS s FROM staff_requests r WHERE r.branch_id = ANY($1) AND `+requestTodoSQL+`
			UNION ALL SELECT x.branch_id FROM staff_actions x WHERE x.branch_id = ANY($1) AND x.status IN ('review', 'explaining', 'pending_owner')) t
		GROUP BY s`, []any{ids}, count)
	if err != nil {
		return nil, err
	}
	// transfers sent from here that came short and the store did not agree
	// to bear: the head office says who bears it (G1)
	disputed, err := sumsByStore(ctx, a.DB, `SELECT branch_id, count(*) FROM stock_docs
		WHERE branch_id = ANY($1) AND kind='transfer' AND loss_state='disputed' GROUP BY branch_id`, []any{ids}, count)
	if err != nil {
		return nil, err
	}
	low := map[int64][]string{}
	if err := rowsEach(ctx, a.DB, `SELECT l.branch_id, s.name FROM stock_levels l
		JOIN stock_items s ON s.id = l.stock_item_id
		JOIN inventory_settings i ON i.branch_id = l.branch_id AND i.enabled
		WHERE l.branch_id = ANY($1) AND NOT s.archived AND NOT l.unused
			AND ((l.alert_qty IS NOT NULL AND l.qty - l.held < l.alert_qty)
				OR (l.alert_days IS NOT NULL AND l.daily_use > 0 AND l.qty - l.held < l.alert_days * l.daily_use))
		ORDER BY l.qty - l.held, s.name`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var n string
		if err := r.Scan(&id, &n); err != nil {
			return err
		}
		low[id] = append(low[id], n)
		return nil
	}); err != nil {
		return nil, err
	}
	for _, st := range stores {
		add := func(kind string, n int, warn bool) *HQTodo {
			out = append(out, HQTodo{Kind: kind, BranchID: st.ID, Store: st.Name, N: n, Warn: warn})
			return &out[len(out)-1]
		}
		if st.Status == "paused" && st.PausedAt != nil {
			if m := int(now.Sub(*st.PausedAt) / time.Minute); m >= hqPausedMinutes {
				add("paused", 0, true).Minutes = m
			}
		}
		if bp := change[st.ID]; st.Status == "open" && bp != nil && *bp <= -hqDropBP && before[st.ID].orders >= hqDropMinPrev {
			add("drop", int(-*bp/100), true)
		}
		if n := voids[st.ID]; n >= hqVoidsMin {
			add("voids", n, true)
		}
		if n := overdue[st.ID]; n > 0 {
			add("checklist", n, false)
		}
		if u != nil && asked[st.ID] > 0 && u.RoleIn(st.ID) != "" {
			n, err := a.RequestBadge(ctx, u, st.ID)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				add("requests", n, false)
			}
		}
		if n := disputed[st.ID]; n > 0 {
			add("transfer_loss", n, true)
		}
		if l := low[st.ID]; len(l) > 0 {
			add("stock", len(l), false).Names = l[:min(3, len(l))]
		}
	}
	return out, nil
}
