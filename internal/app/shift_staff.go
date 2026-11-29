package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Who worked which shift (docs/SHIFT_DESIGN.md §5.2). There is no roster:
// a person belongs to the shifts their attendance overlaps. A few minutes do
// not count, so that arriving early is not working the shift before.

const workShiftMinOverlap = 15 // minutes

// WorkShiftSpan is the part of a stretch of work that fell in one shift.
type WorkShiftSpan struct {
	Day     string `json:"day"` // the shift day
	ShiftID int64  `json:"shift_id"`
	Name    string `json:"name"`
	Color   string `json:"color"`
	Minutes int    `json:"minutes"`
}

// workShiftPlans returns every version of a store's shifts, oldest first.
func workShiftPlans(ctx context.Context, q Querier, branchID int64) ([]*WorkShiftPlan, error) {
	rows, err := q.Query(ctx, `SELECT id FROM work_shift_plans WHERE branch_id=$1 ORDER BY effective_day`, branchID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	out := make([]*WorkShiftPlan, 0, len(ids))
	for _, id := range ids {
		p, err := scanWorkShiftPlan(ctx, q, `p.id=$1`, id)
		if err != nil {
			return nil, err
		}
		if p != nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// workShiftSpans cuts the stretch start..end into the shifts it overlaps by
// at least workShiftMinOverlap minutes, in the order of time. Each shift day
// uses the version in force on it.
func workShiftSpans(plans []*WorkShiftPlan, loc *time.Location, start, end time.Time) []WorkShiftSpan {
	out := []WorkShiftSpan{}
	if len(plans) == 0 || !end.After(start) {
		return out
	}
	first := start.In(loc).AddDate(0, 0, -1)
	day := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, loc)
	for ; !day.After(end); day = day.AddDate(0, 0, 1) {
		d := day.Format("2006-01-02")
		var p *WorkShiftPlan
		for _, x := range plans {
			if x.EffectiveDay <= d {
				p = x
			}
		}
		if p == nil || !p.Enabled {
			continue
		}
		ds := hhmmMin(p.DayStart)
		for _, s := range p.Shifts {
			from := time.Date(day.Year(), day.Month(), day.Day(), 0, ds+s.StartOff, 0, 0, loc)
			to := time.Date(day.Year(), day.Month(), day.Day(), 0, ds+s.EndOff, 0, 0, loc)
			if from.Before(start) {
				from = start
			}
			if to.After(end) {
				to = end
			}
			if m := int(to.Sub(from) / time.Minute); m >= workShiftMinOverlap {
				out = append(out, WorkShiftSpan{Day: d, ShiftID: s.ID, Name: s.Name, Color: s.Color, Minutes: m})
			}
		}
	}
	return out
}

// ShiftStaff is one person of a shift: when they were clocked on within it,
// and what they did in it.
type ShiftStaff struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	// From and To are the first clocking-on and the last clocking-off within
	// the shift (To nil: still at work); Minutes the time clocked on in it.
	// Someone who did things without clocking on has none of the three.
	From    *time.Time `json:"from"`
	To      *time.Time `json:"to"`
	Minutes int        `json:"minutes"`
	// Orders they placed for customers, goods they marked ready, and
	// deliveries they made, in the shift.
	Orders    int `json:"orders"`
	Ready     int `json:"ready"`
	Delivered int `json:"delivered"`
}

// shiftStaff lists who worked in the stretch from..to: everyone clocked on in
// it for at least workShiftMinOverlap minutes, and everyone who did something
// in it (a store that does not use attendance still sees its people).
func shiftStaff(ctx context.Context, q Querier, branchID int64, from, to, now time.Time) ([]ShiftStaff, error) {
	rows, err := q.Query(ctx, `WITH att AS (
			SELECT s.user_id, min(GREATEST(s.started_at, $2::timestamptz)) AS f,
				CASE WHEN bool_or(s.ended_at IS NULL AND $4::timestamptz < $3::timestamptz) THEN NULL ELSE max(LEAST(COALESCE(s.ended_at, $4::timestamptz), $3::timestamptz)) END AS t,
				sum(GREATEST(0, floor(extract(epoch FROM LEAST(COALESCE(s.ended_at, $4::timestamptz), $3::timestamptz) - GREATEST(s.started_at, $2::timestamptz)) / 60)))::int AS mins
			FROM staff_shifts s
			WHERE s.branch_id = $1 AND NOT s.voided AND s.started_at < $3::timestamptz AND COALESCE(s.ended_at, $4::timestamptz) > $2::timestamptz
			GROUP BY s.user_id
		), placed AS (
			SELECT o.placed_by AS user_id, count(*)::int AS n FROM orders o
			WHERE o.branch_id = $1 AND o.placed_by IS NOT NULL AND o.created_at >= $2::timestamptz AND o.created_at < $3::timestamptz
				AND `+shiftSold+` GROUP BY 1
		), ready AS (
			SELECT i.ready_by AS user_id, count(*)::int AS n FROM order_items i
			WHERE i.branch_id = $1 AND i.ready_by IS NOT NULL AND i.ready_at >= $2::timestamptz AND i.ready_at < $3::timestamptz GROUP BY 1
		), sent AS (
			SELECT t.rider_id AS user_id, count(*)::int AS n FROM delivery_tasks t
			WHERE t.branch_id = $1 AND t.status = 'delivered' AND t.delivered_at >= $2::timestamptz AND t.delivered_at < $3::timestamptz GROUP BY 1
		), who AS (
			SELECT user_id FROM att WHERE mins >= $5::int UNION SELECT user_id FROM placed
			UNION SELECT user_id FROM ready UNION SELECT user_id FROM sent
		)
		SELECT u.id, u.display_name, a.f, a.t, COALESCE(a.mins, 0), COALESCE(p.n, 0), COALESCE(r.n, 0), COALESCE(d.n, 0)
		FROM who w JOIN users u ON u.id = w.user_id
			LEFT JOIN att a ON a.user_id = u.id AND a.mins >= $5::int
			LEFT JOIN placed p ON p.user_id = u.id LEFT JOIN ready r ON r.user_id = u.id LEFT JOIN sent d ON d.user_id = u.id
		ORDER BY a.f NULLS LAST, u.id`, branchID, from, to, now, workShiftMinOverlap)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShiftStaff{}
	for rows.Next() {
		var s ShiftStaff
		if err := rows.Scan(&s.UserID, &s.Name, &s.From, &s.To, &s.Minutes, &s.Orders, &s.Ready, &s.Delivered); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// workShiftNamed is the shift filter of the work summaries (§7): it returns
// a condition, for queries whose $1 is the store, that the time in a column
// fell in a shift of that name. Versions of the shifts keep their names, so
// the filter holds across a change of times. An empty name filters nothing.
func workShiftNamed(ctx context.Context, q Querier, branchID int64, name string) (func(col string) string, error) {
	if name == "" {
		return func(string) string { return "" }, nil
	}
	rows, err := q.Query(ctx, `SELECT d.id FROM work_shift_defs d JOIN work_shift_plans p ON p.id = d.plan_id
		WHERE p.branch_id=$1 AND d.name=$2 ORDER BY d.id`, branchID, name)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return func(string) string { return " AND false" }, nil
	}
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = fmt.Sprint(id)
	}
	in := strings.Join(list, ",")
	return func(col string) string {
		return fmt.Sprintf(" AND (work_shift_at($1, %s)).def_id IN (%s)", col, in)
	}, nil
}

// shiftMinutesNamed is shiftMinutes for one shift: how long each person was
// clocked on within shifts of that name, for work that started in the period.
func shiftMinutesNamed(ctx context.Context, q Querier, b *Branch, start, end time.Time, name string) (map[int64]int, error) {
	if name == "" {
		return shiftMinutes(ctx, q, b.ID, start, end)
	}
	plans, err := workShiftPlans(ctx, q, b.ID)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT user_id, started_at, coalesce(ended_at, now()) FROM staff_shifts
		WHERE branch_id=$1 AND NOT voided AND started_at >= $2 AND started_at < $3`, b.ID, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, loc := map[int64]int{}, b.location()
	for rows.Next() {
		var id int64
		var f, t time.Time
		if err := rows.Scan(&id, &f, &t); err != nil {
			return nil, err
		}
		for _, sp := range workShiftSpans(plans, loc, f, t) {
			if sp.Name == name {
				out[id] += sp.Minutes
			}
		}
	}
	return out, rows.Err()
}
