package app

import (
	"testing"
	"time"
)

// LT4 (docs/IM_PERF_DESIGN.md): how many notifications a second, and the
// most in the last 24 hours.
func TestHintRate(t *testing.T) {
	var r hintRate
	at := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	if now, most := r.now(500, at); now != 0 || most != 0 {
		t.Fatalf("the first look knows no rate: %v %v", now, most)
	}
	step := func(n int64, after time.Duration, now, most float64) {
		t.Helper()
		at = at.Add(after)
		if a, b := r.now(n, at); a != now || b != most {
			t.Fatalf("at %v: %v a second, %v at most, want %v and %v", at, a, b, now, most)
		}
	}
	step(600, 10*time.Second, 10, 10)
	step(620, 10*time.Second, 2, 10)
	step(620, 23*time.Hour, 0, 10)
	step(650, 10*time.Second, 3, 10)
	step(650, time.Hour, 0, 3) // the 10 are a day old
}
