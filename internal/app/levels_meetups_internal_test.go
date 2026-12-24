package app

import (
	"slices"
	"testing"
	"time"
)

// The same people again within a week: only the first meetup counts
// (docs/USER_LEVEL_DESIGN.md §12.3, §22.6). By hand, by the day each was
// held on:
//
//	day 0   A, B, C, D     the first
//	day 3   A, B, E        2 of 3 were at day 0's: held again
//	day 5   E, F, G, H     1 of 4 was at day 3's, which does not count, none at day 0's: a first
//	day 6   E, F, X, Y     2 of 4 (half) were at day 5's: held again
//	day 9   A, B, C        day 0's is more than a week before, day 3's did not count: a first
//	day 9   nobody         neither
//	day 12  A, B           both at day 9's: held again
//	day 16  A, B, C        day 9's is seven days before, the same day of the week: a first
//	day 16  A, B, C        the same day again: held again
func TestLevelMeetupRepeats(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n) }
	const a, b, c, d, e, f, g, h, x, y = 1, 2, 3, 4, 5, 6, 7, 8, 9, 10
	days := []time.Time{day(0), day(3), day(5), day(6), day(9), day(9), day(12), day(16), day(16)}
	people := [][]int64{{a, b, c, d}, {a, b, e}, {e, f, g, h}, {e, f, x, y}, {a, b, c}, {}, {a, b}, {a, b, c}, {a, b, c}}
	want := []bool{false, true, false, true, false, false, true, false, true}
	if got := levelMeetupRepeats(days, people); !slices.Equal(got, want) {
		t.Fatalf("held again: %v, by hand %v", got, want)
	}
}

// The day a meetup is held on is the date where it is. By hand: badminton
// every Saturday in Manila, 14:00 on the 5th and 13:00 on the 12th, is
// seven days apart though 6 days 23 hours went by; 00:30 on a Saturday in
// Manila is still Friday in UTC and Saturday's all the same; in New York
// that moment (11:30 on Friday) is Friday's; a clock nobody knows reads
// as Manila's.
func TestLevelMeetupDay(t *testing.T) {
	manila := time.FixedZone("PHT", 8*3600)
	sat := levelMeetupDay(time.Date(2026, 12, 5, 14, 0, 0, 0, manila), "Asia/Manila")
	next := levelMeetupDay(time.Date(2026, 12, 12, 13, 0, 0, 0, manila), "Asia/Manila")
	if sat != time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) || next.Sub(sat) != 7*24*time.Hour {
		t.Fatalf("two Saturdays: %s and %s", sat, next)
	}
	night := time.Date(2026, 12, 5, 0, 30, 0, 0, manila)
	if got := levelMeetupDay(night, "Asia/Manila"); got != sat {
		t.Fatalf("half past midnight in Manila: %s", got)
	}
	if got := levelMeetupDay(night, "America/New_York"); got != time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC) {
		t.Fatalf("the same moment in New York: %s", got)
	}
	if levelMeetupDay(night, "") != sat || levelMeetupDay(night, "Nowhere/None") != sat {
		t.Fatal("a clock nobody knows is Manila's")
	}
}
