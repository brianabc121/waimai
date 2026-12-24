package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Customer groups, scheduled messages and the perks calendar
// (docs/CUSTOMER_GROUP_DESIGN.md §9.5): a message or a perk sent at a time
// of the store's day, once or every week on some days. An offer is checked
// against the day's offers and the night hours when it is set, and again
// when it goes out; what cannot go is skipped and the calendar says why.

const (
	// scheduleLate: a send this much past its time (the worker was down) is skipped, not sent late
	scheduleLate = 30 * time.Minute
	scheduleMax  = 100
)

// ScheduleWhat is what a schedule sends: words, cards, or a perk.
type ScheduleWhat struct {
	Kind  string       `json:"kind"` // text, cards, perk
	Body  string       `json:"body,omitempty"`
	Cards []CardRef    `json:"cards,omitempty"`
	Perk  *GroupPerkIn `json:"perk,omitempty"`
}

// GroupScheduleIn is a schedule as the desk sets it: At on the store's
// clock, and OnceOn (a day) or Weekdays (1 Monday … 7 Sunday).
type GroupScheduleIn struct {
	BrandID  int64        `json:"brand_id"`
	GroupIDs []int64      `json:"group_ids"`
	What     ScheduleWhat `json:"what"`
	At       string       `json:"at"`
	OnceOn   string       `json:"once_on"`
	Weekdays []int        `json:"weekdays"`
}

// ScheduleSkip is a group a schedule did not reach the last time, and why:
// quiet, day_limit, paused, auto_paused, closed (the store is not taking
// orders), card_gone, dissolved, polls, late, sender_gone, error.
type ScheduleSkip struct {
	GroupID int64  `json:"group_id"`
	Why     string `json:"why"`
}

// GroupSchedule is a schedule in the calendar.
type GroupSchedule struct {
	ID         int64          `json:"id"`
	BrandID    int64          `json:"brand_id"`
	GroupIDs   []int64        `json:"group_ids"`
	What       ScheduleWhat   `json:"what"`
	Offer      bool           `json:"offer"`
	At         string         `json:"at"`
	OnceOn     string         `json:"once_on,omitempty"`
	Weekdays   []int          `json:"weekdays"`
	NextAt     *time.Time     `json:"next_at"`
	Status     string         `json:"status"`
	LastAt     *time.Time     `json:"last_at"`
	LastResult string         `json:"last_result"`
	LastSkips  []ScheduleSkip `json:"last_skips"`
	By         string         `json:"by"`
}

func isoWeekday(t time.Time) int {
	if d := int(t.Weekday()); d != 0 {
		return d
	}
	return 7
}

// nextRun is the first time after `after` a schedule comes, on the store's clock.
func nextRun(after time.Time, loc *time.Location, at string, once *time.Time, weekdays []int) *time.Time {
	hm, err := time.Parse("15:04", at)
	if err != nil {
		return nil
	}
	l := after.In(loc)
	if once != nil {
		t := time.Date(once.Year(), once.Month(), once.Day(), hm.Hour(), hm.Minute(), 0, 0, loc)
		if t.After(after) {
			return &t
		}
		return nil
	}
	for i := 0; i <= 7; i++ {
		d := l.AddDate(0, 0, i)
		t := time.Date(d.Year(), d.Month(), d.Day(), hm.Hour(), hm.Minute(), 0, 0, loc)
		if t.After(after) && slices.Contains(weekdays, isoWeekday(t)) {
			return &t
		}
	}
	return nil
}

// inQuiet says whether an hour of the store's day is in the night hours.
func inQuiet(h, from, to int) bool {
	return from < to && h >= from && h < to || from > to && (h >= from || h < to)
}

// offer says whether a schedule sends an offer.
func (w *ScheduleWhat) offer() bool {
	switch w.Kind {
	case "cards":
		return cardsAreOffer(w.Cards)
	case "perk":
		return w.Perk != nil && w.Perk.offer()
	}
	return false
}

func errSchedule(code, msg string, d map[string]any) *Error {
	e := Err(http.StatusUnprocessableEntity, code, msg)
	e.Details = d
	return e
}

// cleanSchedule checks a schedule and works out when it first comes.
func (a *App) cleanSchedule(ctx context.Context, q Querier, branchID int64, u *User, id int64, in *GroupScheduleIn,
	rules GroupRules) (offer bool, next *time.Time, once *time.Time, err error) {
	br, err := loadBrand(ctx, q, branchID, in.BrandID)
	if err != nil {
		return false, nil, nil, err
	}
	in.BrandID = br.ID
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return false, nil, nil, err
	}
	in.GroupIDs = uniqIDs(in.GroupIDs)
	if len(in.GroupIDs) == 0 {
		return false, nil, nil, ErrValidation("choose the groups")
	}
	var first *chatGroup
	for _, gid := range in.GroupIDs {
		g, err := storeGroup(ctx, q, branchID, gid, false)
		if err == ErrNotFound || err == nil && (g.BrandID != br.ID || !g.active()) {
			return false, nil, nil, ErrValidation("a group is not open, or not of this brand")
		} else if err != nil {
			return false, nil, nil, err
		}
		if first == nil {
			first = g
		}
	}
	w := &in.What
	w.Body = strings.TrimSpace(w.Body)
	switch w.Kind {
	case "text":
		if w.Body == "" {
			return false, nil, nil, ErrValidation("write something")
		}
		if err := a.groupTextOK(ctx, w.Body, groupTextMax); err != nil {
			return false, nil, nil, err
		}
		w.Cards, w.Perk = nil, nil
	case "cards":
		refs, err := readCards(w.Cards)
		if err != nil {
			return false, nil, nil, err
		}
		if err := a.groupTextOK(ctx, w.Body, cardNoteMax); err != nil {
			return false, nil, nil, err
		}
		if w.Cards, err = a.groupCardsOK(ctx, q, first, "store", 0, refs); err != nil {
			return false, nil, nil, err
		}
		w.Perk = nil
	case "perk":
		if w.Perk == nil {
			return false, nil, nil, ErrValidation("set the perk")
		}
		// a 商家拼单 has its own deadline; it is sent by hand (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ10)
		if w.Perk.Kind == "run" {
			return false, nil, nil, Err(http.StatusUnprocessableEntity, "SCHEDULE_RUN", "a group order cannot be scheduled")
		}
		w.Perk.BrandID, w.Perk.GroupIDs = br.ID, in.GroupIDs
		if err := a.cleanPerk(ctx, q, branchID, w.Perk); err != nil {
			return false, nil, nil, err
		}
		w.Perk.DryRun, w.Body, w.Cards = false, "", nil
	default:
		return false, nil, nil, ErrValidation("kind must be text, cards or perk")
	}
	hm, perr := time.Parse("15:04", in.At)
	if perr != nil {
		return false, nil, nil, ErrValidation("the time is HH:MM")
	}
	b, err := scanBranch(q.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
	if err != nil {
		return false, nil, nil, err
	}
	loc := b.location()
	if in.OnceOn != "" {
		d, err := time.ParseInLocation("2006-01-02", in.OnceOn, loc)
		if err != nil {
			return false, nil, nil, ErrValidation("the day is YYYY-MM-DD")
		}
		once, in.Weekdays = &d, []int{}
	} else {
		in.Weekdays = slices.Compact(slices.Sorted(slices.Values(in.Weekdays)))
		if len(in.Weekdays) == 0 || in.Weekdays[0] < 1 || in.Weekdays[len(in.Weekdays)-1] > 7 {
			return false, nil, nil, ErrValidation("choose the days of the week")
		}
	}
	next = nextRun(time.Now(), loc, in.At, once, in.Weekdays)
	if next == nil {
		return false, nil, nil, ErrValidation("that time has passed")
	}
	if next.After(time.Now().AddDate(0, 3, 0)) {
		return false, nil, nil, ErrValidation("set it at most three months ahead")
	}
	offer = w.offer()
	if !offer {
		return false, next, once, nil
	}
	if inQuiet(hm.Hour(), rules.QuietFrom, rules.QuietTo) {
		return false, nil, nil, errSchedule("SCHEDULE_QUIET", "no offers at night", map[string]any{"from": rules.QuietFrom, "to": rules.QuietTo})
	}
	// the day's offers: this one and the others set for the same days stay within the limit
	lim, err := storeGroupLimits(ctx, q, rules, branchID)
	if err != nil {
		return false, nil, nil, err
	}
	days := in.Weekdays
	var onceArg any
	if once != nil {
		days, onceArg = []int{isoWeekday(*once)}, in.OnceOn
	}
	for _, gid := range in.GroupIDs {
		for _, d := range days {
			var n int
			// weekly schedules on that weekday, and once-only ones on that weekday in the next week (or on the very day)
			err := q.QueryRow(ctx, `SELECT count(*) FROM group_schedules s WHERE s.branch_id=$1 AND s.status='active' AND s.offer AND s.id <> $2
				AND $3 = ANY(s.group_ids) AND (($4 = ANY(s.weekdays))
					OR (s.once_on IS NOT NULL AND CASE WHEN $5::date IS NULL THEN extract(isodow FROM s.once_on) = $4 AND s.once_on < current_date + 7
						ELSE s.once_on = $5::date END))`, branchID, id, gid, d, onceArg).Scan(&n)
			if err != nil {
				return false, nil, nil, err
			}
			if n+1 > lim.OffersDay {
				return false, nil, nil, errSchedule("SCHEDULE_TOO_MANY", "too many offers that day",
					map[string]any{"group_id": gid, "weekday": d, "day": lim.OffersDay})
			}
		}
	}
	return true, next, once, nil
}

// SaveGroupSchedule sets a schedule (id 0: a new one).
func (a *App) SaveGroupSchedule(ctx context.Context, branchID int64, u *User, id int64, in GroupScheduleIn) (int64, error) {
	if u == nil {
		return 0, ErrNotFound
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return 0, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if id != 0 {
			var brand int64
			err := tx.QueryRow(ctx, `SELECT brand_id FROM group_schedules WHERE id=$1 AND branch_id=$2 AND status='active' FOR UPDATE`, id, branchID).
				Scan(&brand)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if err := groupMayUse(u, branchID, brand); err != nil {
				return err
			}
			// a schedule stays with its brand: its groups and offers are
			// checked against it, and it runs and is listed under it
			if in.BrandID != 0 && in.BrandID != brand {
				return ErrValidation("a schedule stays with its brand")
			}
			in.BrandID = brand
		} else {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM group_schedules WHERE branch_id=$1 AND status='active'`, branchID).Scan(&n); err != nil {
				return err
			}
			if n >= scheduleMax {
				return ErrValidation(fmt.Sprintf("at most %d scheduled messages", scheduleMax))
			}
		}
		offer, next, _, err := a.cleanSchedule(ctx, tx, branchID, u, id, &in, rules)
		if err != nil {
			return err
		}
		var once any
		if in.OnceOn != "" {
			once = in.OnceOn
		}
		what, _ := json.Marshal(in.What)
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO group_schedules (branch_id, brand_id, group_ids, what, offer, at_time, once_on, weekdays, next_at, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7::date,$8,$9,$10) RETURNING id`, branchID, in.BrandID, in.GroupIDs, what, offer, in.At, once, in.Weekdays,
				next, u.ID).Scan(&id); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE group_schedules SET group_ids=$2, what=$3, offer=$4, at_time=$5, once_on=$6::date, weekdays=$7, next_at=$8,
				updated_at=now() WHERE id=$1`, id, in.GroupIDs, what, offer, in.At, once, in.Weekdays, next); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group.schedule_saved", map[string]any{"schedule_id": id, "input": in})
	})
	return id, err
}

// CancelGroupSchedule stops a schedule.
func (a *App) CancelGroupSchedule(ctx context.Context, branchID int64, u *User, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var brand int64
		err := tx.QueryRow(ctx, `SELECT brand_id FROM group_schedules WHERE id=$1 AND branch_id=$2 FOR UPDATE`, id, branchID).Scan(&brand)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := groupMayUse(u, branchID, brand); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE group_schedules SET status='cancelled', next_at=NULL, updated_at=now() WHERE id=$1 AND status='active'`, id); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group.schedule_cancelled", map[string]any{"schedule_id": id})
	})
}

// GroupSchedules lists a brand's schedules: running ones, and those done or
// stopped in the last two weeks.
func (a *App) GroupSchedules(ctx context.Context, branchID int64, u *User, brandID int64) ([]GroupSchedule, error) {
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT s.id, s.brand_id, s.group_ids, s.what, s.offer, s.at_time, coalesce(to_char(s.once_on, 'YYYY-MM-DD'), ''),
			s.weekdays, s.next_at, s.status, s.last_at, s.last_result, s.last_skips, coalesce(nullif(u.display_name, ''), u.username, '')
		FROM group_schedules s LEFT JOIN users u ON u.id = s.created_by
		WHERE s.branch_id=$1 AND s.brand_id=$2 AND (s.status = 'active' OR s.updated_at > now() - interval '14 days' OR s.last_at > now() - interval '14 days')
		ORDER BY s.status <> 'active', s.at_time, s.id`, branchID, br.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GroupSchedule{}
	for rows.Next() {
		var s GroupSchedule
		var what, skips []byte
		if err := rows.Scan(&s.ID, &s.BrandID, &s.GroupIDs, &what, &s.Offer, &s.At, &s.OnceOn, &s.Weekdays, &s.NextAt, &s.Status,
			&s.LastAt, &s.LastResult, &skips, &s.By); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(what, &s.What)
		s.LastSkips = []ScheduleSkip{}
		_ = json.Unmarshal(skips, &s.LastSkips)
		out = append(out, s)
	}
	return out, rows.Err()
}

// whySkipped turns a refusal into the reason the calendar shows.
func whySkipped(err error) string {
	var e *Error
	if !errors.As(err, &e) {
		return "error"
	}
	switch e.Code {
	case "GROUP_NO_OFFERS":
		if d, ok := e.Details.(map[string]any); ok {
			if w, ok := d["why"].(string); ok {
				return w
			}
		}
	case "CARD_NOT_HERE":
		return "card_gone"
	case "GROUP_GONE":
		return "dissolved"
	case "GROUPS_CLOSED":
		return "closed_country"
	}
	return "error"
}

// RunGroupSchedules sends the schedules whose time came (the worker, every
// few seconds). Each is moved on to its next time first, so that a second
// worker never sends it twice.
func (a *App) RunGroupSchedules(ctx context.Context) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT id FROM group_schedules WHERE status='active' AND next_at <= now() ORDER BY next_at LIMIT 20`)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		sent, err := a.runSchedule(ctx, id)
		if err != nil {
			return n, err
		}
		n += sent
	}
	return n, nil
}

type dueSchedule struct {
	id, branchID, brandID, by int64
	groups                    []int64
	what                      ScheduleWhat
	offer                     bool
	due                       time.Time
}

func (a *App) runSchedule(ctx context.Context, id int64) (int, error) {
	var s dueSchedule
	took := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var what []byte
		var at string
		var once *time.Time
		var weekdays []int
		var by *int64
		err := tx.QueryRow(ctx, `SELECT branch_id, brand_id, group_ids, what, offer, at_time, once_on, weekdays, next_at, created_by
			FROM group_schedules WHERE id=$1 AND status='active' AND next_at <= now() FOR UPDATE SKIP LOCKED`, id).
			Scan(&s.branchID, &s.brandID, &s.groups, &what, &s.offer, &at, &once, &weekdays, &s.due, &by)
		if isNoRows(err) {
			return nil
		} else if err != nil {
			return err
		}
		took, s.id = true, id
		if by != nil {
			s.by = *by
		}
		_ = json.Unmarshal(what, &s.what)
		// a once-only one is done once it came; a weekly one moves to its next day
		var next *time.Time
		if once == nil {
			b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, s.branchID))
			if err != nil {
				return err
			}
			next = nextRun(time.Now(), b.location(), at, nil, weekdays)
		}
		if next == nil {
			_, err = tx.Exec(ctx, `UPDATE group_schedules SET status='done', next_at=NULL, updated_at=now() WHERE id=$1`, id)
		} else {
			_, err = tx.Exec(ctx, `UPDATE group_schedules SET next_at=$2 WHERE id=$1`, id, next)
		}
		return err
	})
	if err != nil || !took {
		return 0, err
	}
	skips := []ScheduleSkip{}
	skipAll := func(why string) {
		for _, g := range s.groups {
			skips = append(skips, ScheduleSkip{GroupID: g, Why: why})
		}
	}
	var u *User
	if s.by != 0 {
		u, err = a.loadUser(ctx, s.by)
		if err != nil && err != ErrNotFound {
			return 0, err
		}
	}
	closed := false
	if s.offer {
		var paused bool
		var opened *time.Time
		if err := a.DB.QueryRow(ctx, `SELECT paused, opened_at FROM branches WHERE id=$1`, s.branchID).Scan(&paused, &opened); err != nil {
			return 0, err
		}
		closed = paused || opened == nil
	}
	// a merchant that can only look for what it owes the platform sends
	// nothing by itself either (docs/PLATFORM_FEE_DESIGN.md §4.9): this one
	// is passed over, as for a closed store
	if !closed {
		if err := a.DB.QueryRow(ctx, `SELECT fee_locked(merchant_id) IS NOT NULL FROM branches WHERE id=$1`, s.branchID).Scan(&closed); err != nil {
			return 0, err
		}
	}
	sent := 0
	key := fmt.Sprintf("sch-%d-%d", s.id, s.due.Unix())
	switch {
	case time.Since(s.due) > scheduleLate:
		skipAll("late")
	case u == nil || !u.MayUseBrand(s.branchID, s.brandID):
		skipAll("sender_gone")
	case closed:
		skipAll("closed")
	case s.what.Kind == "perk" && s.what.Perk != nil:
		in := *s.what.Perk
		in.BrandID, in.GroupIDs, in.Key, in.skipBlocked, in.scheduleID, in.DryRun = s.brandID, s.groups, key, true, s.id, false
		out, err := a.SendGroupPerk(ctx, s.branchID, u, in)
		switch {
		case err != nil && whySkipped(err) == "error":
			var e *Error
			if errors.As(err, &e) && e.Code == "GROUP_PERK_BLOCKED" {
				if d, ok := e.Details.(map[string]any); ok {
					if cs, ok := d["checks"].([]PerkCheck); ok {
						for _, c := range cs {
							skips = append(skips, ScheduleSkip{GroupID: c.GroupID, Why: c.Why})
						}
						break
					}
				}
			}
			skipAll("error")
		case err != nil:
			skipAll(whySkipped(err))
		default:
			sent = len(out.Sent)
			for _, c := range out.Checks {
				if !c.OK {
					skips = append(skips, ScheduleSkip{GroupID: c.GroupID, Why: c.Why})
				}
			}
		}
	default:
		for _, g := range s.groups {
			_, err := a.GroupStaffSend(ctx, s.branchID, u, g, GroupSendIn{Kind: s.what.Kind, Body: s.what.Body, Cards: s.what.Cards, ClientID: key})
			if err != nil {
				skips = append(skips, ScheduleSkip{GroupID: g, Why: whySkipped(err)})
				continue
			}
			sent++
		}
	}
	result := "sent"
	switch {
	case sent == 0:
		result = "skipped"
	case len(skips) > 0:
		result = "partly"
	}
	sk, _ := json.Marshal(skips)
	_, err = a.DB.Exec(ctx, `UPDATE group_schedules SET last_at=now(), last_result=$2, last_skips=$3 WHERE id=$1`, s.id, result, sk)
	return sent, err
}
