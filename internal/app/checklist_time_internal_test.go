package app

import (
	"testing"
	"time"
)

// The times of a checklist (docs/CHECKLIST_DESIGN.md §5.2, §17.5): worked
// out by hand.
func TestChecklistSlots(t *testing.T) {
	loc := time.FixedZone("PH", 8*3600)
	at := func(day, hhmm string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04", day+" "+hhmm, loc)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	mon := at("2026-12-07", "00:00") // a Monday
	store := ckStore{loc: loc, open: "10:00", shut: "22:00"}
	late := ckStore{loc: loc, open: "18:00", shut: "02:00"} // closes after midnight
	allDay := ckStore{loc: loc, open: "00:00", shut: "00:00"}
	shifts := ckStore{loc: loc, open: "10:00", shut: "22:00", plans: []*WorkShiftPlan{
		{EffectiveDay: "2026-01-01", DayStart: "06:00", Enabled: true, Shifts: []WorkShift{
			{Name: "早班", StartOff: 60, EndOff: 540},      // 07:00–15:00
			{Name: "晚班", StartOff: 540, EndOff: 1020}}}}} // 15:00–23:00

	type want struct{ start, due, close string }
	cases := []struct {
		name  string
		rule  ckRule
		s     ckStore
		day   time.Time
		slots []want
	}{
		{"fixed 09:30, due 30, closes 2h after",
			ckRule{Anchor: "fixed", StartAt: "09:30", DueMin: 30, CloseMin: 120}, store, mon,
			[]want{{"2026-12-07 09:30", "2026-12-07 10:00", "2026-12-07 12:00"}}},
		{"an hour before opening, due at the opening itself",
			ckRule{Anchor: "open", Offset: -60, DueMin: 30, DueAnchor: true, CloseMin: 60}, store, mon,
			[]want{{"2026-12-07 09:00", "2026-12-07 10:00", "2026-12-07 11:00"}}},
		{"at closing, after midnight",
			ckRule{Anchor: "close", Offset: 0, DueMin: 30, CloseMin: 0}, late, mon,
			[]want{{"2026-12-08 02:00", "2026-12-08 02:30", "2026-12-08 02:30"}}},
		{"opening of a store open all day: none",
			ckRule{Anchor: "open", DueMin: 30}, allDay, mon, nil},
		{"several clock times: each closes when the next starts",
			ckRule{Anchor: "fixed", StartAt: "11:00", Times: []string{"15:00", "11:00", "11:00"}, DueMin: 30, CloseMin: 600}, store, mon,
			[]want{{"2026-12-07 11:00", "2026-12-07 11:30", "2026-12-07 15:00"}, {"2026-12-07 15:00", "2026-12-07 15:30", "2026-12-08 01:30"}}},
		{"every 2 hours from 10:00 until 14:00",
			ckRule{Anchor: "fixed", StartAt: "10:00", EveryMin: 120, Until: "14:00", DueMin: 15, CloseMin: 60}, store, mon,
			[]want{{"2026-12-07 10:00", "2026-12-07 10:15", "2026-12-07 11:15"}, {"2026-12-07 12:00", "2026-12-07 12:15", "2026-12-07 13:15"},
				{"2026-12-07 14:00", "2026-12-07 14:15", "2026-12-07 15:15"}}},
		{"every 30 minutes with due 45: closes no earlier than due",
			ckRule{Anchor: "fixed", StartAt: "10:00", EveryMin: 30, Until: "10:30", DueMin: 45, CloseMin: 60}, store, mon,
			[]want{{"2026-12-07 10:00", "2026-12-07 10:45", "2026-12-07 10:45"}, {"2026-12-07 10:30", "2026-12-07 11:15", "2026-12-07 12:15"}}},
		{"10 minutes before the late shift ends",
			ckRule{Anchor: "shift_end", Shift: "晚班", Offset: -10, DueMin: 10, CloseMin: 30}, shifts, mon,
			[]want{{"2026-12-07 22:50", "2026-12-07 23:00", "2026-12-07 23:30"}}},
		{"a shift the store does not have: none",
			ckRule{Anchor: "shift_start", Shift: "夜班", DueMin: 10}, shifts, mon, nil},
		{"weekly on Tuesdays and Saturdays: not on Monday",
			ckRule{DaysKind: "weekly", Weekdays: []int{2, 6}, Anchor: "fixed", StartAt: "09:00", DueMin: 30}, store, mon, nil},
		{"weekly on Mondays",
			ckRule{DaysKind: "weekly", Weekdays: []int{1}, Anchor: "fixed", StartAt: "09:00", DueMin: 30, CloseMin: 0}, store, mon,
			[]want{{"2026-12-07 09:00", "2026-12-07 09:30", "2026-12-07 09:30"}}},
		{"monthly on the 31st: the last day of November",
			ckRule{DaysKind: "monthly", Monthdays: []int{31}, Anchor: "fixed", StartAt: "09:00", DueMin: 60, CloseMin: 0}, store,
			at("2026-11-30", "00:00"), []want{{"2026-11-30 09:00", "2026-11-30 10:00", "2026-11-30 10:00"}}},
		{"monthly on the 31st: not the 29th",
			ckRule{DaysKind: "monthly", Monthdays: []int{31}, Anchor: "fixed", StartAt: "09:00", DueMin: 60}, store,
			at("2026-11-29", "00:00"), nil},
		{"once, on its day",
			ckRule{DaysKind: "once", OnceDay: "2026-12-07", Anchor: "fixed", StartAt: "15:00", DueMin: 60, CloseMin: 0}, store, mon,
			[]want{{"2026-12-07 15:00", "2026-12-07 16:00", "2026-12-07 16:00"}}},
		{"once, another day", ckRule{DaysKind: "once", OnceDay: "2026-12-08", Anchor: "fixed", StartAt: "15:00", DueMin: 60}, store, mon, nil},
	}
	for _, c := range cases {
		got := c.rule.slots(c.day, c.s)
		if len(got) != len(c.slots) {
			t.Errorf("%s: %d times, want %d: %+v", c.name, len(got), len(c.slots), got)
			continue
		}
		for i, w := range c.slots {
			g := got[i]
			ws, wd, wc := at(w.start[:10], w.start[11:]), at(w.due[:10], w.due[11:]), at(w.close[:10], w.close[11:])
			if g.Seq != i+1 || !g.Start.Equal(ws) || !g.Due.Equal(wd) || !g.Close.Equal(wc) {
				t.Errorf("%s #%d: %s %s %s, want %s %s %s", c.name, i+1, g.Start.In(loc).Format("01-02 15:04"),
					g.Due.In(loc).Format("01-02 15:04"), g.Close.In(loc).Format("01-02 15:04"), w.start, w.due, w.close)
			}
		}
	}

	// every 15 minutes all day stops at 48 times
	many := ckRule{Anchor: "fixed", StartAt: "00:00", EveryMin: 15, Until: "23:45", DueMin: 15}
	if n := len(many.slots(mon, store)); n != ckMaxSlots {
		t.Fatalf("every 15 minutes: %d times, want %d", n, ckMaxSlots)
	}
}

// An item with its own clock time is due its grace after it, never after
// the time closes (§5.4).
func TestChecklistItemTimes(t *testing.T) {
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	sl := ckSlot{Start: start, Due: start.Add(time.Hour), Close: start.Add(90 * time.Minute)}
	if at, due := itemTimes(sl, nil, 10); at != nil || !due.Equal(sl.Due) {
		t.Fatalf("no own time: %v %v", at, due)
	}
	m := 15
	at, due := itemTimes(sl, &m, 10)
	if !at.Equal(start.Add(15*time.Minute)) || !due.Equal(start.Add(25*time.Minute)) {
		t.Fatalf("at 09:15: %v %v", at, due)
	}
	m = 85 // 10:25 + 10 would be 10:35, past the closing at 10:30
	at, due = itemTimes(sl, &m, 10)
	if !at.Equal(start.Add(85*time.Minute)) || !due.Equal(sl.Close) {
		t.Fatalf("at 10:25: %v %v", at, due)
	}
	m = 120 // after the closing: at and due are the closing
	at, due = itemTimes(sl, &m, 10)
	if !at.Equal(sl.Close) || !due.Equal(sl.Close) {
		t.Fatalf("at 11:00: %v %v", at, due)
	}
}

// What a time and an item show (§6.2).
func TestChecklistStates(t *testing.T) {
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	due := start.Add(30 * time.Minute)
	for _, c := range []struct {
		now    time.Time
		status string
		want   string
	}{
		{start.Add(-time.Minute), "open", "upcoming"},
		{start, "open", "todo"},
		{due.Add(-10 * time.Minute), "open", "soon"},
		{due, "open", "late"},
		{due, "done", "done"},
		{due, "late", "late_done"},
		{due, "missed", "missed"},
		{due, "skipped", "skipped"},
	} {
		if got := runState(c.now, c.status, start, due); got != c.want {
			t.Errorf("%s at %s: %s, want %s", c.status, c.now.Format("15:04"), got, c.want)
		}
	}
	if lateMinutes(due.Add(61*time.Second), due) != 2 || lateMinutes(due, due) != 0 {
		t.Fatal("late minutes are rounded up, and 0 on time")
	}
	own := start.Add(10 * time.Minute)
	m := &CkMark{Status: "todo", AtTime: &own, DueAt: own.Add(10 * time.Minute)}
	if s := markState(start.Add(5*time.Minute), m, start); s != "todo" {
		t.Fatalf("before its own time: %s", s)
	}
	if s := markState(own, m, start); s != "soon" {
		t.Fatalf("at its own time: %s", s)
	}
	if s := markState(own.Add(10*time.Minute), m, start); s != "late" {
		t.Fatalf("past its due: %s", s)
	}
	m.Status, m.LateMin = "done", 3
	if s := markState(own.Add(time.Hour), m, start); s != "late_done" {
		t.Fatalf("done late: %s", s)
	}
}
