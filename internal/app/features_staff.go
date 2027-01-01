package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The 进阶功能 of the staff that touch money (docs/MERCHANT_FEATURES_DESIGN.md
// F13, F14, F16, §16, GJ6, GJ7). 申请审批和奖惩 is turned off once nothing
// waits and the money between the store and its people is settled: then
// there is nothing left to keep. 班次 is turned off once the counts of a
// shift day begun are finished; what was done in the shifts stays in the
// orders and the counts. 业绩提成 is a report: it has nothing in use.

// staffRequestsOpen (F13): the requests waiting for someone (to decide, a
// leave asked to be called off, a purchase's receipts to check, one sent
// back to its person, a swap waiting for the colleague), the letters sent
// and not in effect yet, the money approved and not all paid out, and the
// people whose account is not at zero or who still hand in a fine in cash
// (staffMoneyOpen, W44).
func staffRequestsOpen(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	waiting, err := countItems(ctx, q, "requests_waiting", `SELECT `+numberSQL(requestPrefix, "r.kind", "r.no")+` FROM staff_requests r WHERE r.branch_id = $1
		AND (`+requestTodoSQL+` OR r.status IN ('returned', 'peer')) ORDER BY r.id`, branchID)
	if err != nil {
		return nil, err
	}
	letters, err := countItems(ctx, q, "actions_waiting", `SELECT `+numberSQL(actionPrefix, "kind", "no")+` FROM staff_actions WHERE branch_id = $1
		AND status IN ('explaining', 'review', 'pending_owner') ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	pay, err := toPayRows(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	toPay := FeatureBlock{Kind: "requests_to_pay", Count: len(pay), Items: []string{}}
	for i, r := range pay {
		if i < 5 {
			toPay.Items = append(toPay.Items, requestNo(r.kind, r.no))
		}
	}
	owed, err := countItems(ctx, q, "staff_money_open", `SELECT u.display_name FROM users u WHERE u.id IN (
			SELECT w.staff_user_id FROM wallet_accounts w WHERE w.kind = 'staff_due' AND w.branch_id = $1 AND w.balance <> 0
			UNION SELECT x.user_id FROM staff_actions x WHERE x.branch_id = $1 AND x.level = 'fine' AND x.how = 'cash'
				AND x.status = 'effective' AND x.amount > COALESCE((SELECT sum(m.amount) FROM staff_money_moves m
					WHERE m.action_id = x.id AND m.cancelled_at IS NULL), 0))
		ORDER BY u.id`, branchID)
	if err != nil {
		return nil, err
	}
	out := append(waiting, letters...)
	out = append(out, toPay)
	return append(out, owed...), nil
}

// numberSQL is a request's or a letter's number as requestNo and actionNo
// write it (QJ-0012), from its kind and its count.
func numberSQL(prefix map[string]string, kind, no string) string {
	ks := make([]string, 0, len(prefix))
	for k := range prefix {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	var b strings.Builder
	b.WriteString("(CASE " + kind)
	for _, k := range ks {
		b.WriteString(" WHEN '" + k + "' THEN '" + prefix[k] + "'")
	}
	b.WriteString(" END || '-' || lpad(" + no + "::text, GREATEST(4, length(" + no + "::text)), '0'))")
	return b.String()
}

// shiftCountsLeft (F14): the shifts that ended without a count on a shift
// day whose counting was begun, the one running or the one before (the
// night shift is counted in the morning). A day nobody counted is no
// handover half done: counting is never a must (docs/SHIFT_DESIGN.md §5.5).
func shiftCountsLeft(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	b := FeatureBlock{Kind: "shift_counts_left", Items: []string{}}
	var day *time.Time
	var tz string
	if err := q.QueryRow(ctx, `SELECT s.shift_day, b.timezone FROM branches b LEFT JOIN work_shift_at(b.id, now()) s ON true
		WHERE b.id = $1`, branchID).Scan(&day, &tz); err != nil || day == nil {
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	now := time.Now()
	for _, d := range []time.Time{day.AddDate(0, 0, -1), *day} {
		ds := d.Format("2006-01-02")
		_, p, _, err := workShiftPlanOn(ctx, q, branchID, ds)
		if err != nil {
			return nil, err
		}
		if p == nil || !p.Enabled {
			continue
		}
		counts, err := shiftCounts(ctx, q, branchID, ds)
		if err != nil {
			return nil, err
		}
		if len(counts) == 0 {
			continue
		}
		start := hhmmMin(p.DayStart)
		for _, s := range p.Shifts {
			end := time.Date(d.Year(), d.Month(), d.Day(), 0, start+s.EndOff, 0, 0, loc)
			if counts[s.ID] == nil && !now.Before(end) {
				b.Count++
				if len(b.Items) < 5 {
					b.Items = append(b.Items, ds+" "+s.Name)
				}
			}
		}
	}
	return []FeatureBlock{b}, nil
}

// workShiftsOn (F14): the times the store had last are back, from the shift
// day running now (§5.4); a store that never had shifts sets them first in
// 设置 → 班次, the card's first step.
func workShiftsOn(_ *App, ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error {
	p, err := scanWorkShiftPlan(ctx, tx, `p.branch_id=$1 AND p.enabled ORDER BY p.effective_day DESC, p.id DESC LIMIT 1`, branchID)
	if err != nil || p == nil {
		return err
	}
	in := make([]WorkShiftEntry, len(p.Shifts))
	for i, s := range p.Shifts {
		in[i] = WorkShiftEntry{Name: s.Name, Color: s.Color, Start: s.Start, End: s.End}
	}
	return setWorkShifts(ctx, tx, branchID, in, false, actor)
}

// workShiftsOff (F14): no shifts from the next shift day; the one running
// ends as it was set (§5.4).
func workShiftsOff(_ *App, ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error {
	return setWorkShifts(ctx, tx, branchID, nil, false, actor)
}
