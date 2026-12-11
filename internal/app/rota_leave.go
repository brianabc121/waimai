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
			WHERE branch_id=$1 AND status='approved' AND last_day >= $2::date AND first_day <= $3::date AND request_id <> $4`,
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

// applyLeaveShifts does what the approver chose for each shift of a leave
// being approved; a shift not named is given up for the post (open).
func applyLeaveShifts(ctx context.Context, tx pgx.Tx, b *rqBranch, r *requestRow, l *leaveRow, choices []ShiftChoice, by *User) error {
	if err := makeWeeksFor(ctx, tx, b.id, b.loc, mustDay(b, l.first), mustDay(b, l.last), &by.ID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id, to_char(day, 'YYYY-MM-DD'), start_min, end_min, starts_at, ends_at FROM rota_shifts
		WHERE branch_id=$1 AND user_id=$2 AND starts_at < $4 AND ends_at > $3 FOR UPDATE`, b.id, r.userID, l.starts, l.ends)
	if err != nil {
		return err
	}
	type sh struct {
		id           int64
		day          string
		start, end   int
		starts, ends time.Time
	}
	shifts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (sh, error) {
		var s sh
		return s, row.Scan(&s.id, &s.day, &s.start, &s.end, &s.starts, &s.ends)
	})
	if err != nil {
		return err
	}
	var people *rotaPeople
	for _, s := range shifts {
		c := ShiftChoice{How: "open"}
		for _, x := range choices {
			if x.ID == s.id {
				c = x
			}
		}
		switch c.How {
		case "open":
			if _, err := tx.Exec(ctx, `UPDATE rota_shifts SET open=true, user_id=NULL, from_user_id=$2, leave_request_id=$3, source='leave'
				WHERE id=$1`, s.id, r.userID, r.id); err != nil {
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
		return notify(ctx, tx, Event{BranchID: b.id})
	}
	return nil
}

// releaseLeaveShifts: a leave called off takes its mark off the shifts it
// kept; shifts given up or given to someone stay as they are (§6.6: the
// manager puts them back on the rota if need be).
func releaseLeaveShifts(ctx context.Context, tx pgx.Tx, r *requestRow) error {
	_, err := tx.Exec(ctx, `UPDATE rota_shifts SET leave_request_id=NULL WHERE leave_request_id=$1 AND user_id=$2`, r.id, r.userID)
	return err
}
