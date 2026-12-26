package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Review R12 (main d70f746), the sixth batch: what reads nothing of the
// database (docs/reviews/R12-d70f746.md §7.6).

// B09…B23-3: a hire date put right to a month earlier. Given for
// 2026-02-10; hired 2025-01-10 in truth, so the anniversaries are 10
// January. 2027-01-10 comes 11 months after the last grant: not yet; from
// 2027-02-08 (a year less two days) it is given, once.
func TestReviewR12B6LeaveOfAnEarlierHireDate(t *testing.T) {
	const last, key, first = "H2026-02-10", "H2027-01-10", "H2026-01-10"
	day := func(s string) time.Time {
		d, err := time.ParseInLocation("2006-01-02", s, time.FixedZone("Manila", 8*3600))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if !grantTooSoon(last, key, first) {
		t.Fatal("eleven months after the last grant is too soon")
	}
	for d, want := range map[string]bool{"2027-01-10": false, "2027-02-07": false, "2027-02-08": true, "2027-12-31": true} {
		if got := grantYearOn(last, day(d)); got != want {
			t.Errorf("on %s: the year since %s is over = %v, want %v", d, last, got, want)
		}
	}
	// given late for 2027-01-10, the next is on its day
	if grantTooSoon(key, "H2028-01-10", first) {
		t.Error("the anniversary after it is on time")
	}
}

// B09…B23-8: one step of a task that fails keeps none of the others from
// running, and the task still fails.
func TestReviewR12B6TaskSteps(t *testing.T) {
	bad := errors.New("a bad row")
	ran := 0
	n, err := taskSteps(
		func(context.Context) (int, error) { return 2, nil },
		func(context.Context) (int, error) { return 1, bad },
		func(context.Context) (int, error) { ran++; return 4, nil },
	)(context.Background())
	if n != 7 || !errors.Is(err, bad) || ran != 1 {
		t.Fatalf("done %d, %v, the last ran %d times; want 7, the error, once", n, err, ran)
	}
	if n, err := taskSteps(func(context.Context) (int, error) { return 3, nil })(context.Background()); n != 3 || err != nil {
		t.Fatalf("all well: %d %v", n, err)
	}
}
