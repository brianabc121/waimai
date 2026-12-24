package app

import (
	"slices"
	"testing"
	"time"
)

// The same people again within a week: only the first meetup counts
// (docs/USER_LEVEL_DESIGN.md §12.3). By hand:
//
//	day 0   A, B, C, D     the first
//	day 3   A, B, E        2 of 3 were at day 0's: held again
//	day 5   E, F, G, H     1 of 4 was at day 3's, which does not count, none at day 0's: a first
//	day 6   E, F, X, Y     2 of 4 (half) were at day 5's: held again
//	day 9   A, B, C        day 0's is more than a week before, day 3's did not count: a first
//	day 9   nobody         neither
//	day 12  A, B           both at day 9's: held again
//	day 16  A, B, C        day 9's is exactly a week before: a first
func TestLevelMeetupRepeats(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC).AddDate(0, 0, n) }
	const a, b, c, d, e, f, g, h, x, y = 1, 2, 3, 4, 5, 6, 7, 8, 9, 10
	ends := []time.Time{day(0), day(3), day(5), day(6), day(9), day(9), day(12), day(16)}
	people := [][]int64{{a, b, c, d}, {a, b, e}, {e, f, g, h}, {e, f, x, y}, {a, b, c}, {}, {a, b}, {a, b, c}}
	want := []bool{false, true, false, true, false, false, true, false}
	if got := levelMeetupRepeats(ends, people); !slices.Equal(got, want) {
		t.Fatalf("held again: %v, by hand %v", got, want)
	}
}
