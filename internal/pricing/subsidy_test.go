package pricing

import "testing"

// BT-S1 (docs/PRICING_CHECK.md, rule BT1): what the platform's coupons keep
// paying the merchant for an order after a refund by dish. The engine's
// side of the same sample is in TestPricingCheckSamples.
//
//	A: 380.00 with a coupon of 50.00. The rice goes back: the order without it is 260.00, the
//	   coupon still takes 50.00 off it: 50.00 stays, nothing comes back.
//	   Then the noodles, the last dishes: nothing is left of the order: 0 stays, 50.00 comes back.
//	B: 230.00 with a coupon of 50.00. The cake goes back: only the tea's 30.00 is left, the
//	   coupon takes 30.00: 30.00 stays, 20.00 comes back.
//	Never more than before: a coupon that kept 30.00 does not go back up to 50.00.
func TestPricingCheckSubsidyKept(t *testing.T) {
	cases := []struct {
		name     string
		before   int64
		platform int64
		last     bool
		want     int64
	}{
		{"A the rice back: the coupon still fits", 5000, 5000, false, 5000},
		{"A the last dishes back: nothing stays", 5000, 5000, true, 0},
		{"B the cake back: only 30.00 is left to take off", 5000, 3000, false, 3000},
		{"never more than before", 3000, 5000, false, 3000},
		{"an order the platform's coupons took nothing off", 0, 0, false, 0},
		{"nothing below nothing", 5000, -1, false, 0},
	}
	for _, c := range cases {
		if got := SubsidyKept(c.before, Totals{PlatformDiscount: c.platform}, c.last); got != c.want {
			t.Errorf("%s: kept %d, want %d", c.name, got, c.want)
		}
	}
}
