package app

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Leave and the rota (docs/STAFF_REQUEST_DESIGN.md §6.4, Q5): the shifts a
// leave takes, how many of the post stay, and — when it is approved — what
// becomes of each: given up for the post to take (open, the default), given
// to someone (assign), or kept under the leave to sort out later (keep).

// LeaveShift is one shift of the person during a leave.
type LeaveShift struct {
	ID  int64  `json:"id"` // 0: from the template (the week not made yet)
	Day string `json:"day"`
	RotaSpan
	// Others: the others of the post at work then; Min: the least the store set
	Others int `json:"others"`
	Min    int `json:"min"`
	// after the decision: open, assign (To: to whom), keep
	How string `json:"how,omitempty"`
	To  string `json:"to,omitempty"`
	// Candidates (for the approver): the people of the post free that day
	Candidates []LeaveCandidate `json:"candidates,omitempty"`
}

// LeaveCandidate is someone who could take a shift.
type LeaveCandidate struct {
	Who   string  `json:"who"`
	Name  string  `json:"name"`
	Hours float64 `json:"hours"` // that week, with this shift
	Over  bool    `json:"over"`
}

// ShiftChoice is what the approver decides for one shift.
type ShiftChoice struct {
	ID  int64  `json:"id"`
	How string `json:"how"` // open, assign, keep
	Who string `json:"who"` // assign: to whom (u<user>)
}

// leaveShifts reads the shifts a leave takes. candidates: who could take
// each (the approver, a leave not decided yet).
func (a *App) leaveShifts(ctx context.Context, q Querier, b *rqBranch, r *requestRow, l *leaveRow, candidates bool) ([]LeaveShift, error) {
	out := []LeaveShift{}
	first, last := mustDay(b, l.first), mustDay(b, l.last)
	// whole weeks: the hours of the week of each candidate
	from, to := mondayOf(first.AddDate(0, 0, -1)), mondayOf(last).AddDate(0, 0, 6)
	rd, err := loadRotaDays(ctx, q, b.id, b.loc, from, to)
	if err != nil {
		return nil, err
	}
	me := rotaWho{user: r.userID}.key()
	if !rd.scheduled(me) {
		return out, nil
	}
	rp, err := loadRotaPeople(ctx, q, b.id)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, p := range rp.people {
		names[p.Who] = p.Name
	}
	mins, err := loadRotaMins(ctx, q, b.id)
	if err != nil {
		return nil, err
	}
	hoursMax := 0
	week := map[string]map[string]float64{} // Monday → who → hours
	var off map[string][]string             // who → days on approved leave
	if candidates {
		if hoursMax, err = rotaHoursMax(ctx, q, b.id); err != nil {
			return nil, err
		}
		for _, s := range rd.shifts {
			if s.Open {
				continue
			}
			d, _ := time.ParseInLocation(dayFmt, s.Day, b.loc)
			m := mondayOf(d).Format(dayFmt)
			if week[m] == nil {
				week[m] = map[string]float64{}
			}
			week[m][s.Who] += float64(s.End-s.Start) / 60
		}
		off = map[string][]string{}
		if err := rowsEach(ctx, q, `SELECT user_id, to_char(first_day, 'YYYY-MM-DD'), to_char(last_day, 'YYYY-MM-DD') FROM staff_leaves
			WHERE branch_id IN (SELECT id FROM branches WHERE merchant_id = (SELECT merchant_id FROM branches WHERE id=$1))
			AND status='approved' AND last_day >= $2::date AND first_day <= $3::date AND request_id <> $4`,
			[]any{b.id, l.first, l.last, r.id}, func(row pgx.Rows) error {
				var uid int64
				var f, t string
				if err := row.Scan(&uid, &f, &t); err != nil {
					return err
				}
				k := rotaWho{user: uid}.key()
				for d := mustDay(b, f); !d.After(mustDay(b, t)); d = d.AddDate(0, 0, 1) {
					off[k] = append(off[k], d.Format(dayFmt))
				}
				return nil
			}); err != nil {
			return nil, err
		}
	}
	at := func(s *RotaShift, m int) time.Time {
		d, _ := time.ParseInLocation(dayFmt, s.Day, b.loc)
		return rotaAt(d, m, b.loc)
	}
	for _, s := range rd.shifts {
		mine := s.Who == me || (s.FromWho == me && s.LeaveRequestID != nil && *s.LeaveRequestID == r.id)
		if !mine || !at(s, s.Start).Before(l.ends) || !l.starts.Before(at(s, s.End)) {
			continue
		}
		x := LeaveShift{ID: s.ID, Day: s.Day, RotaSpan: s.RotaSpan}
		for _, o := range rd.shifts {
			if o != s && o.Day == s.Day && !o.Open && o.Who != me && (s.Post == "" || o.Post == s.Post) &&
				o.Start < s.End && s.Start < o.End {
				x.Others++
			}
		}
		d, _ := time.ParseInLocation(dayFmt, s.Day, b.loc)
		for _, m := range mins {
			if m.Days&(1<<int(d.Weekday())) != 0 && (m.Post == "" || m.Post == s.Post) && m.Start < s.End && s.Start < m.End {
				x.Min = max(x.Min, m.Min)
			}
		}
		if s.LeaveRequestID != nil && *s.LeaveRequestID == r.id {
			switch {
			case s.Open:
				x.How = "open"
			case s.Who != me:
				x.How, x.To = "assign", names[s.Who]
			default:
				x.How = "keep"
			}
		}
		if candidates && x.How == "" {
			m := mondayOf(d).Format(dayFmt)
			for _, p := range rp.people {
				if p.UserID == nil || p.Who == me || len(rd.of(p.Who, s.Day)) > 0 || slices.Contains(off[p.Who], s.Day) {
					continue
				}
				if s.Post != "" && !slices.ContainsFunc(p.Posts, func(x Post) bool { return postKeyOf(x) == s.Post }) {
					continue
				}
				h := round2(week[m][p.Who] + float64(s.End-s.Start)/60)
				x.Candidates = append(x.Candidates, LeaveCandidate{Who: p.Who, Name: p.Name, Hours: h, Over: hoursMax > 0 && h > float64(hoursMax)})
			}
			slices.SortStableFunc(x.Candidates, func(a, b LeaveCandidate) int {
				if a.Over != b.Over {
					if a.Over {
						return 1
					}
					return -1
				}
				return int(a.Hours*100) - int(b.Hours*100)
			})
		}
		out = append(out, x)
	}
	return out, nil
}

// leaveDefault is what becomes of a shift in a leave nobody chose for: given
// up for the post (open) when the leave is of whole days or takes the whole
// shift, kept under the leave when it takes part of it (half a day, some
// hours: the person still works the rest; review 5b80f72 B16-9).
func leaveDefault(unit string, leaveStarts, leaveEnds, starts, ends time.Time) string {
	if unit == "day" || (!starts.Before(leaveStarts) && !ends.After(leaveEnds)) {
		return "open"
	}
	return "keep"
}

// leaveDefaultShifts gives the person's shifts in stores branchIDs during a
// leave that have no mark of it what leaveDefault says: the shifts at the
// merchant's other stores of a leave approved at one (review 5b80f72
// B16-2), a week filled again during an approved leave (B16-1).
func leaveDefaultShifts(ctx context.Context, tx pgx.Tx, branchIDs []int64, requestID, userID int64, unit string, starts, ends time.Time) error {
	rows, err := tx.Query(ctx, `SELECT id, branch_id, starts_at, ends_at FROM rota_shifts WHERE branch_id = ANY($1) AND user_id=$2
		AND leave_request_id IS NULL AND starts_at < $4 AND ends_at > $3 FOR UPDATE`, branchIDs, userID, starts, ends)
	if err != nil {
		return err
	}
	type sh struct {
		id, branch   int64
		starts, ends time.Time
	}
	shifts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (sh, error) {
		var x sh
		return x, row.Scan(&x.id, &x.branch, &x.starts, &x.ends)
	})
	if err != nil {
		return err
	}
	told := map[int64]bool{}
	for _, x := range shifts {
		if leaveDefault(unit, starts, ends, x.starts, x.ends) == "open" {
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET open=true, user_id=NULL, from_user_id=$2, leave_request_id=$3, source='leave',
				announced_at=NULL WHERE id=$1`, x.id, userID, requestID); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET leave_request_id=$2 WHERE id=$1`, x.id, requestID); err != nil {
			return err
		}
		if !told[x.branch] {
			told[x.branch] = true
			if err := notify(ctx, tx, Event{BranchID: x.branch}); err != nil {
				return err
			}
		}
	}
	return nil
}

// personsOtherStores are the merchant's other stores where the person is on the
// staff, with their time zones.
func personsOtherStores(ctx context.Context, q Querier, b *rqBranch, userID int64) (map[int64]*time.Location, error) {
	out := map[int64]*time.Location{}
	err := rowsEach(ctx, q, `SELECT DISTINCT b.id, b.timezone FROM branches b JOIN user_branch_roles r ON r.branch_id = b.id
		WHERE b.merchant_id=$1 AND b.id <> $2 AND b.deleted_at IS NULL AND r.user_id=$3`, []any{b.merchantID, b.id, userID},
		func(r pgx.Rows) error {
			var id int64
			var tz string
			if err := r.Scan(&id, &tz); err != nil {
				return err
			}
			loc, err := time.LoadLocation(tz)
			if err != nil {
				loc = b.loc
			}
			out[id] = loc
			return nil
		})
	return out, err
}

// applyLeaveShifts does what the approver chose for each shift of a leave
// being approved; a shift not named goes the default way (leaveDefault).
func applyLeaveShifts(ctx context.Context, tx pgx.Tx, b *rqBranch, r *requestRow, l *leaveRow, choices []ShiftChoice, by *User) error {
	// from the day before: a night shift then runs into the leave (review
	// 5b80f72 B16-26)
	first, last := mustDay(b, l.first).AddDate(0, 0, -1), mustDay(b, l.last)
	if err := makeWeeksFor(ctx, tx, b.id, b.loc, first, last, &by.ID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id, to_char(monday, 'YYYY-MM-DD'), to_char(day, 'YYYY-MM-DD'), start_min, end_min, starts_at, ends_at,
		label, post FROM rota_shifts WHERE branch_id=$1 AND user_id=$2 AND starts_at < $4 AND ends_at > $3 FOR UPDATE`, b.id, r.userID, l.starts, l.ends)
	if err != nil {
		return err
	}
	shifts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*rotaRow, error) {
		s := &rotaRow{}
		return s, row.Scan(&s.id, &s.monday, &s.day, &s.start, &s.end, &s.starts, &s.ends, &s.label, &s.post)
	})
	if err != nil {
		return err
	}
	var people *rotaPeople
	for _, s := range shifts {
		c := ShiftChoice{How: leaveDefault(l.unit, l.starts, l.ends, s.starts, s.ends)}
		for _, x := range choices {
			if x.ID == s.id {
				c = x
			}
		}
		switch c.How {
		case "open":
			// open again: the post is told again (review 5b80f72 B16-7)
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET open=true, user_id=NULL, from_user_id=$2, leave_request_id=$3, source='leave',
				announced_at=NULL WHERE id=$1`, s.id, r.userID, r.id); err != nil {
				return err
			}
		case "assign":
			who, ok := parseWho(c.Who)
			if !ok || who.user == 0 || who.user == r.userID {
				return ErrValidation("a shift is given to someone else on the staff")
			}
			if people == nil {
				if people, err = loadRotaPeople(ctx, tx, b.id); err != nil {
					return err
				}
			}
			if !people.has(who.key()) {
				return ErrValidation("a shift is given to someone on the staff")
			}
			// as at a swap: not to someone with another shift or on leave
			// then; the approver picks someone else (codex review 08d6ec0 M12)
			if err := freeFor(ctx, tx, who.user, s.starts, s.ends, s.id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET user_id=$4, from_user_id=$2, leave_request_id=$3, source='leave'
				WHERE id=$1`, s.id, r.userID, r.id, who.user); err != nil {
				return err
			}
			// the week they were sent shows it, as the push says (review
			// 5b80f72 B16-25)
			if err := patchPublished(ctx, tx, b.id, []snapMove{{s.monday, s.entry(), rotaWho{user: r.userID}.key(), who.key()}}); err != nil {
				return err
			}
			if err := pushRota(ctx, tx, []int64{who.user}, "sys.push.ro.given", s.day, b.id); err != nil {
				return err
			}
		case "keep":
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET leave_request_id=$2 WHERE id=$1`, s.id, r.id); err != nil {
				return err
			}
		default:
			return ErrValidation("a shift is given up (open), given to someone (assign) or kept (keep)")
		}
	}
	if len(shifts) > 0 {
		if err := notify(ctx, tx, Event{BranchID: b.id}); err != nil {
			return err
		}
	}
	// the person's shifts at the merchant's other stores then (review
	// 5b80f72 B16-2): the default way, those stores told
	others, err := personsOtherStores(ctx, tx, b, r.userID)
	if err != nil || len(others) == 0 {
		return err
	}
	ids := make([]int64, 0, len(others))
	for id, loc := range others {
		if err := makeWeeksFor(ctx, tx, id, loc, first, last, &by.ID); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	return leaveDefaultShifts(ctx, tx, ids, r.id, r.userID, l.unit, l.starts, l.ends)
}

// releaseLeaveShifts: a leave called off takes its mark off the shifts it
// kept; shifts given up or given to someone stay as they are (§6.6: the
// manager puts them back on the rota if need be).
func releaseLeaveShifts(ctx context.Context, tx pgx.Tx, r *requestRow) error {
	_, err := tx.Exec(ctx, `UPDATE rota_shifts SET leave_request_id=NULL WHERE leave_request_id=$1 AND user_id=$2`, r.id, r.userID)
	return err
}
