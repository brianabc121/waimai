package app

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// Attendance against the rota (docs/STAFF_REQUEST_DESIGN.md §6.9, Q8): the
// shifts of the weeks sent to the people mark who came late, left early or
// did not come. Only marked for the owner to see — nothing comes off anyone's
// pay — and only where the store clocks in at all. Someone on leave then is
// not marked.

// rotaAbsentAfter: a shift without any clocking is absent this long after it ended.
const rotaAbsentAfter = 30 * time.Minute

// AttendancePlan is a shift of the rota as sent, on the attendance page.
type AttendancePlan struct {
	UserID int64  `json:"user_id"`
	Day    string `json:"day"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Label  string `json:"label"`
	// Late, Early: minutes (0: not marked); Absent: no clocking at all
	Late   int  `json:"late"`
	Early  int  `json:"early"`
	Absent bool `json:"absent"`
	Leave  bool `json:"leave"`
}

type rotaCheck struct {
	plans []AttendancePlan
	// clocks: the store clocks in (its marks mean something)
	clocks bool
	grace  int
}

// attendanceAgainstRota reads the shifts of [start, end) as sent to the
// people and marks each against the clockings.
func attendanceAgainstRota(ctx context.Context, q Querier, branchID int64, loc *time.Location, start, end, now time.Time) (*rotaCheck, error) {
	out := &rotaCheck{plans: []AttendancePlan{}}
	first := time.Date(start.In(loc).Year(), start.In(loc).Month(), start.In(loc).Day(), 0, 0, 0, 0, loc)
	m0, m1 := mondayOf(first).Format(dayFmt), mondayOf(end.Add(-time.Second).In(loc)).Format(dayFmt)
	type planAt struct {
		p            AttendancePlan
		starts, ends time.Time
	}
	var plans []planAt
	if err := rowsEach(ctx, q, `SELECT published FROM rota_weeks WHERE branch_id=$1 AND monday BETWEEN $2::date AND $3::date
		AND published_at IS NOT NULL`, []any{branchID, m0, m1}, func(r pgx.Rows) error {
		var snap map[string][]string
		if err := r.Scan(&snap); err != nil {
			return err
		}
		for who, list := range snap {
			w, ok := parseWho(who)
			if !ok || w.user == 0 {
				continue
			}
			for _, e := range list {
				s, ok := parseEntry(e)
				if !ok {
					continue
				}
				d, err := time.ParseInLocation(dayFmt, s.Day, loc)
				if err != nil || d.Before(first) || !d.Before(end) {
					continue
				}
				plans = append(plans, planAt{AttendancePlan{UserID: w.user, Day: s.Day, Start: s.Start, End: s.End, Label: s.Label},
					rotaAt(d, s.Start, loc), rotaAt(d, s.End, loc)})
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Slice(plans, func(i, j int) bool {
		if !plans[i].starts.Equal(plans[j].starts) {
			return plans[i].starts.Before(plans[j].starts)
		}
		return plans[i].p.UserID < plans[j].p.UserID
	})
	if len(plans) == 0 {
		return out, nil
	}
	var err error
	if out.grace, err = rotaGrace(ctx, q, branchID); err != nil {
		return nil, err
	}
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_shifts WHERE branch_id=$1 AND started_at >= $2::timestamptz - interval '60 days'
		AND started_at < $3)`, branchID, start, end).Scan(&out.clocks); err != nil {
		return nil, err
	}
	type span struct {
		starts time.Time
		ends   *time.Time
	}
	leave := map[int64][]span{}
	// a leave approved at another of the merchant's stores is a leave here
	// too (review 5b80f72 B16-2)
	if err := rowsEach(ctx, q, `SELECT user_id, starts_at, ends_at FROM staff_leaves WHERE status='approved'
		AND branch_id IN (SELECT id FROM branches WHERE merchant_id = (SELECT merchant_id FROM branches WHERE id=$1))
		AND starts_at < $3 AND ends_at > $2`, []any{branchID, start.Add(-24 * time.Hour), end.Add(24 * time.Hour)}, func(r pgx.Rows) error {
		var uid int64
		var s span
		var e time.Time
		if err := r.Scan(&uid, &s.starts, &e); err != nil {
			return err
		}
		s.ends = &e
		leave[uid] = append(leave[uid], s)
		return nil
	}); err != nil {
		return nil, err
	}
	clock := map[int64][]span{}
	if out.clocks {
		if err := rowsEach(ctx, q, `SELECT user_id, started_at, ended_at FROM staff_shifts WHERE branch_id=$1 AND NOT voided
			AND started_at < $3 AND (ended_at IS NULL OR ended_at > $2)`, []any{branchID, start.Add(-24 * time.Hour), end.Add(24 * time.Hour)},
			func(r pgx.Rows) error {
				var uid int64
				var s span
				if err := r.Scan(&uid, &s.starts, &s.ends); err != nil {
					return err
				}
				clock[uid] = append(clock[uid], s)
				return nil
			}); err != nil {
			return nil, err
		}
	}
	grace := time.Duration(out.grace) * time.Minute
	for _, x := range plans {
		p := x.p
		for _, l := range leave[p.UserID] {
			if l.starts.Before(x.ends) && l.ends.After(x.starts) {
				p.Leave = true
			}
		}
		if p.Leave || !out.clocks {
			out.plans = append(out.plans, p)
			continue
		}
		var firstOn, lastOff *time.Time
		running := false
		for _, c := range clock[p.UserID] {
			if !c.starts.Before(x.ends) || (c.ends != nil && !c.ends.After(x.starts)) {
				continue
			}
			if firstOn == nil || c.starts.Before(*firstOn) {
				v := c.starts
				firstOn = &v
			}
			if c.ends == nil {
				running = true
			} else if lastOff == nil || c.ends.After(*lastOff) {
				v := *c.ends
				lastOff = &v
			}
		}
		switch {
		case firstOn == nil:
			p.Absent = now.After(x.ends.Add(rotaAbsentAfter))
		default:
			if firstOn.After(x.starts.Add(grace)) {
				p.Late = int(firstOn.Sub(x.starts).Minutes())
			}
			if !running && lastOff != nil && now.After(x.ends) && lastOff.Before(x.ends.Add(-grace)) {
				p.Early = int(x.ends.Sub(*lastOff).Minutes())
			}
		}
		out.plans = append(out.plans, p)
	}
	return out, nil
}

// StaffTally is what the work summaries add per person (§6.5, §6.9): days
// of leave in the period, and the times late, early, absent.
type StaffTally struct {
	LeaveDays float64 `json:"leave_days"`
	Late      int     `json:"late"`
	Early     int     `json:"early"`
	Absent    int     `json:"absent"`
}

// staffTallies adds up the leave and the marks of [start, end) per person.
func (a *App) staffTallies(ctx context.Context, branchID int64, loc *time.Location, start, end, now time.Time) (map[int64]*StaffTally, error) {
	out := map[int64]*StaffTally{}
	of := func(id int64) *StaffTally {
		if out[id] == nil {
			out[id] = &StaffTally{}
		}
		return out[id]
	}
	rc, err := attendanceAgainstRota(ctx, a.DB, branchID, loc, start, end, now)
	if err != nil {
		return nil, err
	}
	for _, p := range rc.plans {
		t := of(p.UserID)
		if p.Late > 0 {
			t.Late++
		}
		if p.Early > 0 {
			t.Early++
		}
		if p.Absent {
			t.Absent++
		}
	}
	// leave: what each took in the period, in days (hours of time off by the
	// store's working day)
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	s, err := requestSettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	type leave struct {
		user, typ    int64
		unit, half   string
		first, last  string
		starts, ends time.Time
		amount       float64
	}
	rows, err := a.DB.Query(ctx, `SELECT user_id, type_id, unit, half, to_char(first_day, 'YYYY-MM-DD'), to_char(last_day, 'YYYY-MM-DD'),
		starts_at, ends_at, amount::float8 FROM staff_leaves WHERE branch_id=$1 AND status='approved' AND starts_at < $3 AND ends_at > $2`,
		branchID, start, end)
	if err != nil {
		return nil, err
	}
	leaves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (leave, error) {
		var l leave
		return l, r.Scan(&l.user, &l.typ, &l.unit, &l.half, &l.first, &l.last, &l.starts, &l.ends, &l.amount)
	})
	if err != nil {
		return nil, err
	}
	types := map[int64]*LeaveType{}
	firstDay := start.In(loc).Format(dayFmt)
	lastDay := end.Add(-time.Second).In(loc).Format(dayFmt)
	for _, l := range leaves {
		t := types[l.typ]
		if t == nil {
			if t, err = scanLeaveType(a.DB.QueryRow(ctx, `SELECT `+leaveTypeCols+` FROM leave_types WHERE id=$1`, l.typ)); err != nil {
				return nil, err
			}
			types[l.typ] = t
		}
		days := l.amount
		if t.Unit == "hour" {
			days = l.amount / s.DayHours
		}
		if l.unit == "day" && (l.first < firstDay || l.last > lastDay) {
			// partly in the period: the days of it inside, counted as the leave was
			from, to := max(l.first, firstDay), min(l.last, lastDay)
			if sp, err := spanLeave(ctx, a.DB, b, l.user, t, LeaveAsk{TypeID: t.ID, Unit: "day", From: from, To: to}, s.DayHours); err == nil {
				days = sp.days
			}
		}
		of(l.user).LeaveDays = round2(of(l.user).LeaveDays + days)
	}
	return out, nil
}
