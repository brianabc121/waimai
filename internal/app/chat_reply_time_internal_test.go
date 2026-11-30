package app

import (
	"math"
	"testing"
	"time"
)

// TestReplyMedian: fewer than ten says nothing; the median picks the step;
// unanswered ones count as long waits.
func TestReplyMedian(t *testing.T) {
	m := time.Minute
	if _, ok := replyMedian([]time.Duration{m, m, m, m, m, m, m, m, m}); ok {
		t.Fatal("nine are not enough")
	}
	never := time.Duration(math.MaxInt64)
	cases := []struct {
		waits []time.Duration
		want  string
	}{
		{[]time.Duration{m, 2 * m, 3 * m, 4 * m, 5 * m, 6 * m, 7 * m, 8 * m, 9 * m, 10 * m}, ReplyInMinutes},              // 5.5 minutes
		{[]time.Duration{m, m, m, m, m, 20 * m, 20 * m, 20 * m, 20 * m, 20 * m}, ReplyInHour},                             // 10.5 minutes
		{[]time.Duration{m, m, m, m, 2 * time.Hour, never, never, never, never, never, never}, ReplyInHours},              // never answered, mostly
		{[]time.Duration{m, m, m, m, m, never, never, never, never, never}, ReplyInHours},                                 // half and half
		{[]time.Duration{10 * m, 10 * m, 10 * m, 10 * m, 10 * m, 10 * m, 10 * m, 10 * m, 10 * m, 10 * m}, ReplyInMinutes}, // exactly ten minutes
	}
	for i, c := range cases {
		med, ok := replyMedian(c.waits)
		if !ok || replyTier(med) != c.want {
			t.Errorf("case %d: %v → %s, want %s", i, med, replyTier(med), c.want)
		}
	}
}
