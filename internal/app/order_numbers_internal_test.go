package app

import (
	"testing"
	"time"
)

// The business day turns at the store's reset time, in the store's time zone.
func TestBusinessDay(t *testing.T) {
	b := &Branch{Timezone: "Asia/Manila", DayResetTime: "04:00"}
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct{ at, reset, want string }{
		{"2026-11-26T01:30:00+08:00", "04:00", "2026-11-25"}, // after midnight, before the reset
		{"2026-11-26T04:00:00+08:00", "04:00", "2026-11-26"},
		{"2026-11-26T23:59:00+08:00", "04:00", "2026-11-26"},
		{"2026-11-26T00:10:00+08:00", "00:00", "2026-11-26"},
		{"2026-11-25T17:30:00Z", "02:00", "2026-11-25"}, // 01:30 on the 26th in Manila, before 02:00
		{"2026-11-26T07:59:00+08:00", "08:00", "2026-11-25"},
		{"2026-11-26T05:00:00+08:00", "", "2026-11-26"}, // unset: 04:00
	} {
		b.DayResetTime = c.reset
		if got := b.businessDay(at(c.at)).Format("2006-01-02"); got != c.want {
			t.Errorf("%s reset %s: got %s, want %s", c.at, c.reset, got, c.want)
		}
	}
}

// A new reset time takes effect on the next business day, at its own time
// (docs/ORDER_SEQ_DESIGN.md §4.3): the day before runs until then.
func TestBusinessDayNextReset(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, c := range []struct{ next, at, want string }{
		// 04:00 → 05:00 from the 18th: the 17th runs until 05:00 on the 18th
		{"05:00", "2026-12-17T23:00:00+08:00", "2026-12-17"},
		{"05:00", "2026-12-18T03:59:00+08:00", "2026-12-17"},
		{"05:00", "2026-12-18T04:30:00+08:00", "2026-12-17"},
		{"05:00", "2026-12-18T05:00:00+08:00", "2026-12-18"},
		{"05:00", "2026-12-19T04:59:00+08:00", "2026-12-18"},
		{"05:00", "2026-12-19T05:00:00+08:00", "2026-12-19"},
		// 04:00 → 02:00 from the 18th: the 18th starts at 02:00
		{"02:00", "2026-12-18T01:59:00+08:00", "2026-12-17"},
		{"02:00", "2026-12-18T02:00:00+08:00", "2026-12-18"},
		{"02:00", "2026-12-17T03:00:00+08:00", "2026-12-16"}, // the old time before the change
		{"02:00", "2026-12-19T03:00:00+08:00", "2026-12-19"},
	} {
		b := &Branch{Timezone: "Asia/Manila", DayResetTime: "04:00", DayResetNext: c.next, DayResetFrom: "2026-12-18"}
		if got := dateOf(b.businessDay(at(c.at))); got != c.want {
			t.Errorf("%s → %s at %s: got %s, want %s", b.DayResetTime, c.next, c.at, got, c.want)
		}
	}
	// once the new time has begun the store reads it as its own
	b := &Branch{Timezone: "Asia/Manila", DayResetTime: "04:00", DayResetNext: "05:00", DayResetFrom: "2026-12-18"}
	b.settleDayReset(at("2026-12-18T04:59:00+08:00"))
	if b.DayResetTime != "04:00" || b.DayResetNext != "05:00" {
		t.Fatalf("settled too soon: %+v", b)
	}
	b.settleDayReset(at("2026-12-18T05:00:00+08:00"))
	if b.DayResetTime != "05:00" || b.DayResetNext != "" || b.DayResetFrom != "" {
		t.Fatalf("not settled: %q %q %q", b.DayResetTime, b.DayResetNext, b.DayResetFrom)
	}
}

// A pre-order starts being made on its release time's business day; one
// whose time has passed, or none, now's (docs/ORDER_SEQ_DESIGN.md §3.3).
func TestSeqDay(t *testing.T) {
	b := &Branch{Timezone: "Asia/Manila", DayResetTime: "04:00"}
	now, _ := time.Parse(time.RFC3339, "2026-12-17T23:30:00+08:00")
	tomorrow := now.Add(14 * time.Hour) // 13:30 on the 18th
	night := now.Add(4 * time.Hour)     // 03:30 on the 18th: still the 17th
	past := now.Add(-3 * time.Hour)     // passed: now
	if got := b.seqDay(nil, now); got != "2026-12-17" {
		t.Errorf("now: %s", got)
	}
	if got := b.seqDay(&tomorrow, now); got != "2026-12-18" {
		t.Errorf("tomorrow: %s", got)
	}
	if got := b.seqDay(&night, now); got != "2026-12-17" {
		t.Errorf("tonight: %s", got)
	}
	if got := b.seqDay(&past, now); got != "2026-12-17" {
		t.Errorf("past: %s", got)
	}
}
