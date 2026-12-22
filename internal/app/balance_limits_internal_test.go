package app

import "testing"

// Review 21f1e0c M3-12: the lines around balances in a store's own money,
// about as much as the pesos meant, to two figures. Worked by hand from the
// rough rates (usdRate: a dollar is ₱58, S$1.35, ₫25,000, ¥150, RM4.6):
//
//	₱2,000.00 ÷ 58 = US$34.48 → US$34;  × 1.35 = S$46.55 → S$47
//	  × 25,000 = ₫862,069 → ₫860,000;  × 150 = ¥5,172 → ¥5,200;  × 4.6 = RM158.62 → RM160
//	₱5,000.00 ÷ 58 = US$86.21 → US$86;  S$116.38 → S$120;  ₫2,155,172 → ₫2,200,000
//	₱1,000.00 → S$23.28 → S$23
func TestAboutPesos(t *testing.T) {
	for _, c := range []struct {
		php  int64
		cur  string
		want int64
	}{
		{200000, "PHP", 200000}, {200000, "USD", 3400}, {200000, "SGD", 4700},
		{200000, "VND", 86000000}, {200000, "JPY", 520000}, {200000, "MYR", 16000},
		{500000, "USD", 8600}, {500000, "SGD", 12000}, {500000, "VND", 220000000},
		{100000, "SGD", 2300},
		// a currency the rates do not know keeps the number; nothing stays nothing
		{200000, "XXX", 200000}, {0, "SGD", 0},
	} {
		if got := aboutPesos(c.php, c.cur); got != c.want {
			t.Errorf("₱%d.00 in %s: %d, hand-worked %d", c.php/100, c.cur, got, c.want)
		}
	}
	seven, zero := int64(700), int64(0)
	if limitOr(&seven, 200000, "SGD") != 700 || limitOr(&zero, 200000, "SGD") != 0 || limitOr(nil, 200000, "SGD") != 4700 {
		t.Error("the owner's number stays, 0 too; only one never set takes the default")
	}
}
