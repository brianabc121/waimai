package app

import (
	"os"
	"regexp"
	"testing"
)

// The migration that moved existing stores to their country's money holds
// the same table as currencyByCountry.
func TestCurrencyTableMatchesMigration(t *testing.T) {
	sql, err := os.ReadFile("../db/migrations/00040_currency_by_country.sql")
	if err != nil {
		t.Fatal(err)
	}
	pairs := regexp.MustCompile(`\('([A-Z]{2})','([A-Z]{3})'\)`).FindAllStringSubmatch(string(sql), -1)
	if len(pairs) != len(currencyByCountry) {
		t.Fatalf("migration has %d countries, the map %d", len(pairs), len(currencyByCountry))
	}
	for _, p := range pairs {
		if currencyByCountry[p[1]] != p[2] {
			t.Errorf("%s: migration %s, map %s", p[1], p[2], currencyByCountry[p[1]])
		}
	}
	for cc, want := range map[string]string{"PH": "PHP", "SG": "SGD", "MY": "MYR", "TH": "THB", "CN": "CNY", "US": "USD", "XX": ""} {
		if got := CurrencyOf(cc); got != want {
			t.Errorf("CurrencyOf(%s) = %q, want %q", cc, got, want)
		}
	}
}

// A shortfall prints with its sign in front of the symbol, never as "₱-0.-5"
// (review 58fcf7d J23).
func TestFmtMoneyNegative(t *testing.T) {
	for _, c := range []struct {
		v         int64
		cur, want string
	}{
		{0, "PHP", "₱0"}, {5, "PHP", "₱0.05"}, {1650, "PHP", "₱16.50"}, {-1650, "PHP", "-₱16.50"}, {1205, "PHP", "₱12.05"},
		{-5, "PHP", "-₱0.05"}, {-10000, "PHP", "-₱100"}, {-12345, "XYZ", "-XYZ 123.45"},
	} {
		if got := fmtMoney(c.v, c.cur); got != c.want {
			t.Errorf("fmtMoney(%d, %s) = %q, want %q", c.v, c.cur, got, c.want)
		}
	}
}
