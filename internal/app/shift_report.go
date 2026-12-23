package app

import (
	"context"
	"time"
)

// The shift report (docs/SHIFT_DESIGN.md §6): one shift day with its shifts
// side by side, and a period's sales by shift.
//
// Two things are told apart on purpose (§5.1). Sales go by when the order
// was placed: the shift the order carries. Takings, refunds and the cash
// drawer go by when the money moved, worked out by the reconciliation's own
// queries over the shift's time (reconWin), so a shift's takings are what
// the reconciliation page would say for that stretch.
//
// The rule that always holds: the shifts of a day and the time outside them
// add up to the day.

// ShiftSalesType is the orders of one type placed in a shift.
type ShiftSalesType struct {
	Type   string `json:"type"` // dine_in, staff, platform, mall, web
	Orders int    `json:"orders"`
	Total  int64  `json:"total"`
}

// ShiftSales is the orders placed in a shift. Orders the store rejected or
// that were cancelled only count in Cancelled.
type ShiftSales struct {
	Orders    int   `json:"orders"`
	Cancelled int   `json:"cancelled"`
	Subtotal  int64 `json:"subtotal"` // goods at full price
	// Discount is everything taken off: promotions, coupons, percentage off
	// at checkout and round-offs.
	Discount int64 `json:"discount"`
	// Total is what the customers were to pay (orders.total).
	Total int64            `json:"total"`
	Types []ShiftSalesType `json:"types"`
}

func (s *ShiftSales) add(typ string, orders, cancelled int, subtotal, discount, total int64) {
	s.Orders += orders
	s.Cancelled += cancelled
	s.Subtotal += subtotal
	s.Discount += discount
	s.Total += total
	if orders == 0 {
		return
	}
	for i := range s.Types {
		if s.Types[i].Type == typ {
			s.Types[i].Orders += orders
			s.Types[i].Total += total
			return
		}
	}
	s.Types = append(s.Types, ShiftSalesType{Type: typ, Orders: orders, Total: total})
}

// ShiftColumn is one shift of a day, the time outside the shifts (ID -1) or
// the whole day (ID 0).
type ShiftColumn struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
	Start string `json:"start"`
	End   string `json:"end"`
	// From and To are the stretch of time, To not included.
	From    time.Time  `json:"from"`
	To      time.Time  `json:"to"`
	Sales   ShiftSales `json:"sales"`
	Takings *Reconcile `json:"takings"`
	// Staff is who worked in the stretch (the store's people, whatever brand
	// is looked at); the time outside the shifts has none.
	Staff []ShiftStaff `json:"staff"`
	// Count is the cash counted at the end of the shift (nil: not counted).
	Count *CashCount `json:"count"`
}

// ShiftDayReport is one shift day.
type ShiftDayReport struct {
	Day      string `json:"day"`
	Timezone string `json:"timezone"`
	Currency string `json:"currency"`
	// Enabled says shifts were in force on that day; without them there is
	// nothing to show.
	Enabled bool `json:"enabled"`
	// FirstDay is the first shift day the store ever had ("" for none).
	FirstDay string `json:"first_day"`
	// Whole is the whole store's view, the only one with the cash drawer.
	Whole  bool          `json:"whole"`
	Shifts []ShiftColumn `json:"shifts"`
	Total  ShiftColumn   `json:"total"`
}

const (
	shiftOutside = -1
	// an order the store did not take, or that was called off, is no sale
	shiftSold = `o.acceptance_status NOT IN ('rejected', 'cancelled')`
)

// workShiftPlanOn returns the version in force on a shift day, with the
// versions before and after it (nil where there is none).
func workShiftPlanOn(ctx context.Context, q Querier, branchID int64, day string) (prev, p, next *WorkShiftPlan, err error) {
	if p, err = scanWorkShiftPlan(ctx, q, `p.branch_id=$1 AND p.effective_day <= $2::date ORDER BY p.effective_day DESC LIMIT 1`,
		branchID, day); err != nil || p == nil {
		return nil, nil, nil, err
	}
	if prev, err = scanWorkShiftPlan(ctx, q, `p.branch_id=$1 AND p.effective_day < $2::date ORDER BY p.effective_day DESC LIMIT 1`,
		branchID, p.EffectiveDay); err != nil {
		return nil, nil, nil, err
	}
	next, err = scanWorkShiftPlan(ctx, q, `p.branch_id=$1 AND p.effective_day > $2::date ORDER BY p.effective_day LIMIT 1`,
		branchID, p.EffectiveDay)
	return prev, p, next, err
}

// shiftFirstDay is the first shift day the store ever had.
func shiftFirstDay(ctx context.Context, q Querier, branchID int64) (string, error) {
	var day string
	err := q.QueryRow(ctx, `SELECT COALESCE(to_char(min(effective_day), 'YYYY-MM-DD'), '') FROM work_shift_plans
		WHERE branch_id=$1 AND enabled`, branchID).Scan(&day)
	return day, err
}

// ShiftDay is the report of one shift day, of the whole store (brands nil)
// or of some of its brands.
func (a *App) ShiftDay(ctx context.Context, branchID int64, brands []int64, day string) (*ShiftDayReport, error) {
	if err := billDays(day, day); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out := &ShiftDayReport{Day: day, Timezone: b.Timezone, Currency: b.Currency, Whole: brands == nil, Shifts: []ShiftColumn{}}
	if out.FirstDay, err = shiftFirstDay(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	prev, p, next, err := workShiftPlanOn(ctx, a.DB, branchID, day)
	if err != nil {
		return nil, err
	}
	if p == nil || !p.Enabled {
		return out, nil
	}
	out.Enabled = true

	// The day's stretch of time, as work_shift_at cuts it: a version that
	// starts later than the one before it leaves its first day the minutes in
	// between; one that starts earlier takes over at its own start.
	loc, err := time.LoadLocation(b.Timezone)
	if err != nil {
		loc = time.UTC
	}
	d, _ := time.ParseInLocation("2006-01-02", day, loc)
	at := func(day time.Time, min int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), 0, min, 0, 0, loc)
	}
	ds := hhmmMin(p.DayStart)
	from, to := ds, ds
	if p.EffectiveDay == day && prev != nil && prev.Enabled {
		from = min(from, hhmmMin(prev.DayStart))
	}
	if next != nil && next.EffectiveDay == d.AddDate(0, 0, 1).Format("2006-01-02") {
		to = min(to, hhmmMin(next.DayStart))
	}
	out.Total = ShiftColumn{From: at(d, from), To: at(d.AddDate(0, 0, 1), to), Start: minHHMM(from), End: minHHMM(to),
		Sales: ShiftSales{Types: []ShiftSalesType{}}}
	covered := 0
	for _, s := range p.Shifts {
		out.Shifts = append(out.Shifts, ShiftColumn{ID: s.ID, Name: s.Name, Color: s.Color, Start: s.Start, End: s.End,
			From: at(d, ds+s.StartOff), To: at(d, ds+s.EndOff), Sales: ShiftSales{Types: []ShiftSalesType{}}})
		covered += s.EndOff - s.StartOff
	}
	outside := ShiftColumn{ID: shiftOutside, From: out.Total.From, To: out.Total.To, Sales: ShiftSales{Types: []ShiftSalesType{}}}

	// sales: the orders that carry this shift day
	// a service order's type is svc_ and where it was booked (docs/ORDER_KIND_DESIGN.md §8.4)
	rows, err := a.DB.Query(ctx, `SELECT COALESCE(o.shift_def_id, -1),
			CASE WHEN o.kind = 'service' THEN 'svc_' ELSE '' END || COALESCE(NULLIF(o.order_type, ''), 'web'),
			count(*) FILTER (WHERE `+shiftSold+`), count(*) FILTER (WHERE NOT `+shiftSold+`),
			COALESCE(sum(o.subtotal) FILTER (WHERE `+shiftSold+`), 0),
			COALESCE(sum(o.discount + o.staff_discount + o.round_off + o.cash_round) FILTER (WHERE `+shiftSold+`), 0),
			COALESCE(sum(o.total) FILTER (WHERE `+shiftSold+`), 0)
		FROM orders o
		WHERE o.branch_id = $1 AND o.shift_day = $2::date AND ($3::bigint[] IS NULL OR o.brand_id = ANY($3))
		GROUP BY 1, 2
		ORDER BY min(o.kind) = 'service', array_position(ARRAY['dine_in','staff','platform','mall','web','walk_in'], min(COALESCE(NULLIF(o.order_type, ''), 'web')))`,
		branchID, day, brands)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var def int64
		var typ string
		var orders, cancelled int
		var subtotal, discount, total int64
		if err := rows.Scan(&def, &typ, &orders, &cancelled, &subtotal, &discount, &total); err != nil {
			rows.Close()
			return nil, err
		}
		col := &outside
		for i := range out.Shifts {
			if out.Shifts[i].ID == def {
				col = &out.Shifts[i]
			}
		}
		col.Sales.add(typ, orders, cancelled, subtotal, discount, total)
		out.Total.Sales.add(typ, orders, cancelled, subtotal, discount, total)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// takings: the reconciliation of each stretch of time
	w := reconWin{from: day, to: day, shift: true}
	if out.Total.Takings, err = a.reconcile(ctx, branchID, brands, w); err != nil {
		return nil, err
	}
	for i := range out.Shifts {
		w.def = out.Shifts[i].ID
		if out.Shifts[i].Takings, err = a.reconcile(ctx, branchID, brands, w); err != nil {
			return nil, err
		}
	}
	w.def = shiftOutside
	if outside.Takings, err = a.reconcile(ctx, branchID, brands, w); err != nil {
		return nil, err
	}
	now := time.Now()
	if out.Total.Staff, err = shiftStaff(ctx, a.DB, branchID, out.Total.From, out.Total.To, now); err != nil {
		return nil, err
	}
	for i := range out.Shifts {
		c := &out.Shifts[i]
		if c.Staff, err = shiftStaff(ctx, a.DB, branchID, c.From, c.To, now); err != nil {
			return nil, err
		}
	}
	outside.Staff = []ShiftStaff{}
	if out.Whole {
		counts, err := shiftCounts(ctx, a.DB, branchID, day)
		if err != nil {
			return nil, err
		}
		for i := range out.Shifts {
			out.Shifts[i].Count = counts[out.Shifts[i].ID]
		}
	}
	// the time outside the shifts has a column when there is such time, or
	// when something fell in it all the same
	t := outside.Takings
	if span := int(out.Total.To.Sub(out.Total.From) / time.Minute); covered < span || outside.Sales.Orders+outside.Sales.Cancelled > 0 ||
		t.Count > 0 || t.Total != 0 || t.Refunds.Count > 0 || t.Stored.Count > 0 || t.Stored.Cashouts > 0 || t.Stored.Revoked != 0 ||
		t.Cash.Expected != 0 || t.Cash.RiderCollected != 0 || t.Staff.Count > 0 || t.Staff.SupplierCount > 0 ||
		t.Cash.FloatOut != 0 || t.Cash.FloatIn != 0 || t.Cash.ChangeTaken != 0 || t.Cash.ChangeIn != 0 || t.Stored.ChangeIn != 0 {
		out.Shifts = append(out.Shifts, outside)
	}
	return out, nil
}

// ShiftRangeShift is one shift's sales of a day or of the whole period.
// Shifts are told apart by name: a store that changed its times keeps one
// line per name.
type ShiftRangeShift struct {
	Name    string `json:"name"` // "" is the time outside the shifts
	Color   string `json:"color"`
	Outside bool   `json:"outside"`
	Orders  int    `json:"orders"`
	Total   int64  `json:"total"`
}

// ShiftRangeDay is one shift day of the period. Enabled false: the store had
// no shifts that day.
type ShiftRangeDay struct {
	Day     string            `json:"day"`
	Enabled bool              `json:"enabled"`
	Orders  int               `json:"orders"`
	Total   int64             `json:"total"`
	Shifts  []ShiftRangeShift `json:"shifts"`
}

// ShiftRangeReport is a period's sales by shift.
type ShiftRangeReport struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Timezone string `json:"timezone"`
	Currency string `json:"currency"`
	FirstDay string `json:"first_day"`
	// DaysOn is how many of the period's days had shifts.
	DaysOn int               `json:"days_on"`
	Orders int               `json:"orders"`
	Total  int64             `json:"total"`
	Shifts []ShiftRangeShift `json:"shifts"`
	Days   []ShiftRangeDay   `json:"days"`
}

// ShiftRange sums up the sales of the shift days from..to by shift.
func (a *App) ShiftRange(ctx context.Context, branchID int64, brands []int64, from, to string) (*ShiftRangeReport, error) {
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out := &ShiftRangeReport{From: from, To: to, Timezone: b.Timezone, Currency: b.Currency, Shifts: []ShiftRangeShift{}, Days: []ShiftRangeDay{}}
	if out.FirstDay, err = shiftFirstDay(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	// the names in the order of the newest version that has them
	rows, err := a.DB.Query(ctx, `SELECT d.name, d.color FROM work_shift_defs d JOIN work_shift_plans p ON p.id = d.plan_id
		WHERE p.branch_id = $1 AND p.enabled AND p.effective_day <= $2::date ORDER BY p.effective_day DESC, d.seq`, branchID, to)
	if err != nil {
		return nil, err
	}
	idx := map[string]int{}
	for rows.Next() {
		var s ShiftRangeShift
		if err := rows.Scan(&s.Name, &s.Color); err != nil {
			rows.Close()
			return nil, err
		}
		if _, ok := idx[s.Name]; !ok {
			idx[s.Name] = len(out.Shifts)
			out.Shifts = append(out.Shifts, s)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// every day of the period, with whether it had shifts
	rows, err = a.DB.Query(ctx, `SELECT to_char(g, 'YYYY-MM-DD'), COALESCE((SELECT p.enabled FROM work_shift_plans p
			WHERE p.branch_id = $1 AND p.effective_day <= g::date ORDER BY p.effective_day DESC LIMIT 1), false)
		FROM generate_series($2::date, $3::date, interval '1 day') g ORDER BY 1`, branchID, from, to)
	if err != nil {
		return nil, err
	}
	days := map[string]int{}
	for rows.Next() {
		d := ShiftRangeDay{Shifts: []ShiftRangeShift{}}
		if err := rows.Scan(&d.Day, &d.Enabled); err != nil {
			rows.Close()
			return nil, err
		}
		if d.Enabled {
			out.DaysOn++
		}
		days[d.Day] = len(out.Days)
		out.Days = append(out.Days, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT to_char(o.shift_day, 'YYYY-MM-DD'), COALESCE(d.name, ''), COALESCE(max(d.color), ''),
			o.shift_def_id IS NULL, count(*), COALESCE(sum(o.total), 0)
		FROM orders o LEFT JOIN work_shift_defs d ON d.id = o.shift_def_id
		WHERE o.branch_id = $1 AND o.shift_day BETWEEN $2::date AND $3::date AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))
			AND `+shiftSold+`
		GROUP BY 1, 2, 4 ORDER BY 1, min(d.seq)`, branchID, from, to, brands)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	outside := ShiftRangeShift{Outside: true}
	for rows.Next() {
		var day string
		var s ShiftRangeShift
		if err := rows.Scan(&day, &s.Name, &s.Color, &s.Outside, &s.Orders, &s.Total); err != nil {
			return nil, err
		}
		i, ok := days[day]
		if !ok {
			continue
		}
		d := &out.Days[i]
		d.Orders += s.Orders
		d.Total += s.Total
		d.Shifts = append(d.Shifts, s)
		out.Orders += s.Orders
		out.Total += s.Total
		if s.Outside {
			outside.Orders += s.Orders
			outside.Total += s.Total
			continue
		}
		j, ok := idx[s.Name]
		if !ok {
			j = len(out.Shifts)
			idx[s.Name] = j
			out.Shifts = append(out.Shifts, ShiftRangeShift{Name: s.Name, Color: s.Color})
		}
		out.Shifts[j].Orders += s.Orders
		out.Shifts[j].Total += s.Total
	}
	if outside.Orders > 0 {
		out.Shifts = append(out.Shifts, outside)
	}
	return out, rows.Err()
}
