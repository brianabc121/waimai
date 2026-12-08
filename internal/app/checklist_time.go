package app

import (
	"slices"
	"sort"
	"time"
)

// The times of a checklist on a day (docs/CHECKLIST_DESIGN.md §5.2): when
// each time of it starts, is due and closes. Pure functions of the rule, the
// store's opening hours and its work shifts, so that the planner, the
// workbench and the tests work them out the same way.

// ckRule is what a checklist says about time.
type ckRule struct {
	DaysKind  string
	Weekdays  []int
	Monthdays []int
	OnceDay   string // YYYY-MM-DD
	Anchor    string // fixed, open, close, shift_start, shift_end
	StartAt   string // HH:MM, for fixed
	Offset    int    // minutes after the anchor (negative: before)
	Shift     string // the work shift's name
	Times     []string
	EveryMin  int
	Until     string // HH:MM
	DueMin    int
	DueAnchor bool // due at the opening or closing time itself
	CloseMin  int
}

// ckStore is what of a store the times depend on.
type ckStore struct {
	loc        *time.Location
	open, shut string // HH:MM; equal means open all day
	plans      []*WorkShiftPlan
}

// ckSlot is one time of a checklist on a day.
type ckSlot struct {
	Seq   int
	Start time.Time
	Due   time.Time
	Close time.Time
}

// ckMaxSlots keeps "every 15 minutes" from making a day of hundreds.
const ckMaxSlots = 48

// atMin is the time of day hh:mm minutes after midnight of day, in the store's zone.
func atMin(day time.Time, loc *time.Location, min int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, min, 0, 0, loc)
}

// onDay says whether the checklist runs on day (the store's date).
func (r ckRule) onDay(day time.Time) bool {
	switch r.DaysKind {
	case "weekly":
		return slices.Contains(r.Weekdays, int(day.Weekday()))
	case "monthly":
		d := day.Day()
		if slices.Contains(r.Monthdays, d) {
			return true
		}
		// the 31st of a month of 30 days is its last day
		last := time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
		if d == last {
			for _, m := range r.Monthdays {
				if m > last {
					return true
				}
			}
		}
		return false
	case "once":
		return r.OnceDay == day.Format("2006-01-02")
	}
	return true
}

// openingOf is the store's opening and closing on day; ok false when it is
// open all day (there is no opening to be before).
func (s ckStore) openingOf(day time.Time) (open, shut time.Time, ok bool) {
	if s.open == s.shut {
		return time.Time{}, time.Time{}, false
	}
	o, c := hhmmMin(s.open), hhmmMin(s.shut)
	open = atMin(day, s.loc, o)
	if c <= o {
		c += 1440 // closes after midnight
	}
	return open, atMin(day, s.loc, c), true
}

// shiftOf is the start and end of the named work shift on day.
func (s ckStore) shiftOf(day time.Time, name string) (from, to time.Time, ok bool) {
	d := day.Format("2006-01-02")
	var p *WorkShiftPlan
	for _, x := range s.plans {
		if x.EffectiveDay <= d {
			p = x
		}
	}
	if p == nil || !p.Enabled {
		return time.Time{}, time.Time{}, false
	}
	ds := hhmmMin(p.DayStart)
	for _, sh := range p.Shifts {
		if sh.Name == name {
			return atMin(day, s.loc, ds+sh.StartOff), atMin(day, s.loc, ds+sh.EndOff), true
		}
	}
	return time.Time{}, time.Time{}, false
}

// base is the first start on day and the time "due at the anchor" means.
func (r ckRule) base(day time.Time, s ckStore) (start, anchor time.Time, ok bool) {
	switch r.Anchor {
	case "fixed":
		t := atMin(day, s.loc, hhmmMin(r.StartAt))
		return t, time.Time{}, true
	case "open", "close":
		open, shut, ok := s.openingOf(day)
		if !ok {
			return time.Time{}, time.Time{}, false
		}
		a := open
		if r.Anchor == "close" {
			a = shut
		}
		return a.Add(time.Duration(r.Offset) * time.Minute), a, true
	case "shift_start", "shift_end":
		from, to, ok := s.shiftOf(day, r.Shift)
		if !ok {
			return time.Time{}, time.Time{}, false
		}
		a := from
		if r.Anchor == "shift_end" {
			a = to
		}
		return a.Add(time.Duration(r.Offset) * time.Minute), a, true
	}
	return time.Time{}, time.Time{}, false
}

// slots works out the times of the checklist on day (midnight, the store's
// date). Times of the day that start after midnight still belong to it.
func (r ckRule) slots(day time.Time, s ckStore) []ckSlot {
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, s.loc)
	if !r.onDay(day) {
		return nil
	}
	first, anchor, ok := r.base(day, s)
	if !ok {
		return nil
	}
	var starts []time.Time
	switch {
	case r.Anchor == "fixed" && len(r.Times) > 0:
		for _, t := range r.Times {
			starts = append(starts, atMin(day, s.loc, hhmmMin(t)))
		}
		sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
		starts = slices.CompactFunc(starts, func(a, b time.Time) bool { return a.Equal(b) })
	case r.EveryMin > 0 && r.Until != "":
		until := atMin(day, s.loc, hhmmMin(r.Until))
		for until.Before(first) {
			until = until.Add(24 * time.Hour)
		}
		for t := first; !t.After(until) && len(starts) < ckMaxSlots; t = t.Add(time.Duration(r.EveryMin) * time.Minute) {
			starts = append(starts, t)
		}
	default:
		starts = []time.Time{first}
	}
	if len(starts) > ckMaxSlots {
		starts = starts[:ckMaxSlots]
	}
	out := make([]ckSlot, 0, len(starts))
	for i, st := range starts {
		due := st.Add(time.Duration(r.DueMin) * time.Minute)
		if r.DueAnchor && !anchor.IsZero() && anchor.After(st) && len(starts) == 1 {
			due = anchor
		}
		closes := due.Add(time.Duration(r.CloseMin) * time.Minute)
		// a time of several closes when the next one starts
		if i+1 < len(starts) && closes.After(starts[i+1]) {
			closes = starts[i+1]
			if closes.Before(due) {
				closes = due
			}
		}
		out = append(out, ckSlot{Seq: i + 1, Start: st, Due: due, Close: closes})
	}
	return out
}

// itemTimes is when an item with its own clock time is to be done in a slot,
// and when it is due: that time and the grace after it, never after the
// slot closes. An item without one is due with the slot.
func itemTimes(sl ckSlot, atMinutes *int, grace int) (at *time.Time, due time.Time) {
	if atMinutes == nil {
		return nil, sl.Due
	}
	t := sl.Start.Add(time.Duration(*atMinutes) * time.Minute)
	due = t.Add(time.Duration(grace) * time.Minute)
	if due.After(sl.Close) {
		due = sl.Close
	}
	if t.After(due) {
		t = due
	}
	return &t, due
}
