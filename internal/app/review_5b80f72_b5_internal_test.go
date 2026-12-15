package app

import (
	"strings"
	"testing"
	"time"
)

// Review 5b80f72, batch 5: the wording that needs no database.

// B01-15: the English threshold coupon reads "₱50 off over ₱300".
func TestReviewB5CouponWords(t *testing.T) {
	zh, en := couponWords(CouponStoreThreshold, 5000, 30000, "PHP")
	if zh != "满₱300减₱50券" || en != "₱50 off over ₱300" {
		t.Fatalf("threshold coupon: %q %q", zh, en)
	}
}

// B04-14: the membership reminder says when by the store's calendar.
func TestReviewB5MembershipReminderText(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Manila")
	if err != nil {
		t.Skip(err)
	}
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, loc)
	for _, c := range []struct {
		end        time.Time
		zh, en     string
		notInclude string
	}{
		{time.Date(2026, 12, 18, 10, 0, 0, 0, loc), "3 天后", "in 3 days", "7 天后"},
		{time.Date(2026, 12, 22, 8, 0, 0, 0, loc), "7 天后", "in 7 days", ""},
		{time.Date(2026, 12, 16, 23, 0, 0, 0, loc), "明天", "tomorrow", ""},
		{time.Date(2026, 12, 15, 22, 0, 0, 0, loc), "今天", "today", "明天"},
	} {
		got := membershipReminderText(c.end, now, "Asia/Manila")
		if !strings.Contains(got, "商家会员"+c.zh+"（") || !strings.Contains(got, "ends "+c.en+" (") ||
			(c.notInclude != "" && strings.Contains(got, c.notInclude)) {
			t.Fatalf("ends %v: %s", c.end, got)
		}
	}
}
