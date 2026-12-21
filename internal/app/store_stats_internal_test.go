package app

import (
	"testing"
	"time"
)

// TJ1 (docs/FAIL_WASTE_STATS_DESIGN.md §4.5): the days of a statistic and the
// days set against them, by the store's clock. Worked by hand.
func TestStatsPeriodTJ1(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Manila")
	if err != nil {
		t.Fatal(err)
	}
	// Tuesday 2026-12-22 09:30 in Manila (01:30 UTC)
	now := time.Date(2026, 12, 22, 1, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		period, from, to                     string
		wFrom, wTo, wPrevFrom, wPrevTo, name string
		days                                 int
	}{
		{"today", "", "", "2026-12-22", "2026-12-22", "2026-12-21", "2026-12-21", "today", 1},
		{"yesterday", "", "", "2026-12-21", "2026-12-21", "2026-12-20", "2026-12-20", "yesterday", 1},
		// the week from Monday, against the same two days of the week before
		{"week", "", "", "2026-12-21", "2026-12-22", "2026-12-14", "2026-12-15", "week", 2},
		// 12-01..12-22 against 11-01..11-22; this month when none is asked
		{"month", "", "", "2026-12-01", "2026-12-22", "2026-11-01", "2026-11-22", "month", 22},
		{"", "", "", "2026-12-01", "2026-12-22", "2026-11-01", "2026-11-22", "month", 22},
		{"last_month", "", "", "2026-11-01", "2026-11-30", "2026-10-01", "2026-10-31", "last_month", 30},
		// days picked against as many days before them
		{"custom", "2026-12-10", "2026-12-16", "2026-12-10", "2026-12-16", "2026-12-03", "2026-12-09", "custom", 7},
	} {
		p, err := statsPeriod(loc, now, c.period, c.from, c.to)
		if err != nil {
			t.Fatalf("%s: %v", c.period, err)
		}
		if p.Period != c.name || p.From != c.wFrom || p.To != c.wTo || p.PrevFrom != c.wPrevFrom || p.PrevTo != c.wPrevTo || p.Days != c.days {
			t.Fatalf("%s: %s %s..%s against %s..%s, %d days; hand-worked %s..%s against %s..%s, %d days", c.period, p.Period,
				p.From, p.To, p.PrevFrom, p.PrevTo, p.Days, c.wFrom, c.wTo, c.wPrevFrom, c.wPrevTo, c.days)
		}
		if !p.from.Equal(time.Date(p.from.Year(), p.from.Month(), p.from.Day(), 0, 0, 0, 0, loc)) || len(p.days()) != c.days {
			t.Fatalf("%s: not from the store's midnight: %s, %d days", c.period, p.from, len(p.days()))
		}
	}
	// the 31st against a month of 30 days is all of it
	p, err := statsPeriod(loc, time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC), "month", "", "")
	if err != nil || p.PrevFrom != "2026-11-01" || p.PrevTo != "2026-11-30" || p.Days != 31 {
		t.Fatalf("12-31: %+v %v; hand-worked against 11-01..11-30", p, err)
	}
	// March against the 28 days of February, the 30th and 31st too
	p, err = statsPeriod(loc, time.Date(2027, 3, 30, 4, 0, 0, 0, time.UTC), "month", "", "")
	if err != nil || p.PrevFrom != "2027-02-01" || p.PrevTo != "2027-02-28" {
		t.Fatalf("03-30: %+v %v; hand-worked against 02-01..02-28", p, err)
	}
	// January against December of the year before; late at night UTC is
	// the next day in Manila
	p, err = statsPeriod(loc, time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC), "month", "", "")
	if err != nil || p.From != "2027-01-01" || p.To != "2027-01-01" || p.PrevFrom != "2026-12-01" || p.PrevTo != "2026-12-01" {
		t.Fatalf("01-01 01:00 in Manila: %+v %v", p, err)
	}
	for _, bad := range [][3]string{{"quarter", "", ""}, {"custom", "2026-12-16", "2026-12-10"}, {"custom", "2025-01-01", "2026-12-10"},
		{"custom", "12/10", "12/16"}} {
		if _, err := statsPeriod(loc, now, bad[0], bad[1], bad[2]); err == nil {
			t.Fatalf("%v: no error", bad)
		}
	}
}
