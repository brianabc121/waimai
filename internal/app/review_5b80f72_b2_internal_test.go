package app

import "testing"

// Review 5b80f72 B04-11: the line above which a payback of stored value
// needs the owner is ₱2,000.00, and about as much in the store's currency,
// to two figures. Worked by hand from the rough rates (58 pesos to the US
// dollar: 2,000 / 58 = 34.48 dollars):
//
//	USD 34.48             → 34
//	VND 34.48 × 25,000  = 862,069 → 860,000
//	JPY 34.48 × 150     = 5,172   → 5,200
//	IDR 34.48 × 16,000  = 551,724 → 550,000
//	KRW 34.48 × 1,380   = 47,586  → 48,000
//	SGD 34.48 × 1.35    = 46.55   → 47
//	THB 34.48 × 35      = 1,206.9 → 1,200
func TestStoredCashoutApprovalByCurrency(t *testing.T) {
	for cur, want := range map[string]int64{
		"PHP": 200000, "USD": 3400, "VND": 86000000, "JPY": 520000, "IDR": 55000000, "KRW": 4800000, "SGD": 4700, "THB": 120000,
		// a currency the rough rates do not know keeps 2,000.00
		"XXX": 200000,
	} {
		if got := storedCashoutApprovalOf(cur); got != want {
			t.Errorf("%s: the owner's line is %d, hand-worked %d", cur, got, want)
		}
	}
}
