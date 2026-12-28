// Package fx reads the exchange rates the rates page shows
// (docs/EXCHANGE_RATE_DESIGN.md): the daily reference prices the central
// banks publish, blended by Frankfurter, as how many of each currency one US
// dollar buys; and the arithmetic of the page (a pair, its points, its
// statistics, the unit it is written in).
//
// Only the page reads it (HL45): no order, refund, statement, balance, fee
// or parcel price may use a rate from here. guard_test.go
// fails when any other file imports this package or calls into the app's
// fx_*.go files.
package fx

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
)

// Rate is one day's price of a currency: how many of it one US dollar buys
// (per_usd), on the day the source gives (its date, not the day it was read).
type Rate struct {
	Day    string  `json:"day"` // YYYY-MM-DD
	Ccy    string  `json:"ccy"`
	PerUSD float64 `json:"per_usd"`
}

// Currency is a money the source has prices of.
type Currency struct {
	Code  string `json:"code"`
	Name  string `json:"name"`  // in English, as the source names it
	Start string `json:"start"` // the first day it has a price
}

// Live gives the latest prices: every hour (HL41).
type Live interface {
	// Kind names the source: frankfurter, url, oxr or stub.
	Kind() string
	// Recent is every currency's per-dollar price on the days since from
	// (from itself included) up to the latest.
	Recent(ctx context.Context, from time.Time) ([]Rate, error)
}

// Archive also gives the history, a central bank's own prices, and the
// list of currencies: a Frankfurter (public or one's own) or the stub.
type Archive interface {
	Live
	// Range is the per-dollar prices from..to (both included) of the codes
	// given, of every currency when there are none.
	Range(ctx context.Context, from, to time.Time, codes []string) ([]Rate, error)
	// Official is one central bank's prices (Frankfurter's provider key, such
	// as BSP) of the codes given, on the days since from.
	Official(ctx context.Context, bank string, from time.Time, codes []string) ([]Rate, error)
	// Currencies is the moneys the source has: no crypto, no metals.
	Currencies(ctx context.Context) ([]Currency, error)
}

// Majors are the currencies whose day-to-day jump of more than 3% is held
// back for the platform to look at; the others' limit is 8% (HL43). They are
// also the list every country starts with after its own money (HL13).
var Majors = []string{"CNY", "USD", "EUR", "HKD", "JPY", "GBP", "SGD", "AUD"}

// IsMajor says whether a code is one of Majors.
func IsMajor(code string) bool {
	for _, m := range Majors {
		if m == code {
			return true
		}
	}
	return false
}

// JumpLimit is how far a new price may be from the one before before it is
// held back (HL43): 3% for the majors, 8% for the others.
func JumpLimit(major bool) float64 {
	if major {
		return 0.03
	}
	return 0.08
}

// Jump is how far v is from prev, as a fraction (0.05 is 5%), either way.
func Jump(prev, v float64) float64 {
	if prev <= 0 {
		return 0
	}
	d := v/prev - 1
	if d < 0 {
		return -d
	}
	return d
}

// Same says whether two prices are the same number as far as the page goes
// (a source gives five or six figures).
func Same(a, b float64) bool { return Jump(a, b) < 1e-9 }

// Day is a date as the rates carry it.
func Day(t time.Time) string { return t.Format(time.DateOnly) }

// ParseDay reads a YYYY-MM-DD date (UTC midnight).
func ParseDay(s string) (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, s)
	return t, err == nil
}

// Weekend says whether a day is a Saturday or a Sunday. The prices of those
// days are not kept: only a few banks publish then, and their blend made the
// line shake (HL19).
func Weekend(day string) bool {
	t, ok := ParseDay(day)
	if !ok {
		return true
	}
	w := t.Weekday()
	return w == time.Saturday || w == time.Sunday
}

// Weekdays counts the Mondays to Fridays after from up to to (to included):
// how many trading days a currency's last price is behind (HL31).
func Weekdays(from, to string) int {
	a, ok1 := ParseDay(from)
	b, ok2 := ParseDay(to)
	if !ok1 || !ok2 || !b.After(a) {
		return 0
	}
	n := 0
	for d := a.AddDate(0, 0, 1); !d.After(b); d = d.AddDate(0, 0, 1) {
		if w := d.Weekday(); w != time.Saturday && w != time.Sunday {
			n++
		}
	}
	return n
}

// ErrNoTrading is a source of only the latest prices read on a Saturday or a
// Sunday: it answered, and has nothing to keep until Monday (review bea0966
// B53-1).
var ErrNoTrading = errors.New("no prices on a Saturday or a Sunday")

// Clean keeps the prices worth keeping: a code of three letters, a
// positive price, a weekday; the last of two for the same day and code.
func Clean(rows []Rate) []Rate {
	seen := map[[2]string]int{}
	out := make([]Rate, 0, len(rows))
	for _, r := range rows {
		r.Ccy = strings.ToUpper(strings.TrimSpace(r.Ccy))
		if len(r.Ccy) != 3 || r.PerUSD <= 0 || r.PerUSD > 1e12 || Weekend(r.Day) {
			continue
		}
		k := [2]string{r.Ccy, r.Day}
		if i, ok := seen[k]; ok {
			out[i] = r
			continue
		}
		seen[k] = len(out)
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ccy != out[j].Ccy {
			return out[i].Ccy < out[j].Ccy
		}
		return out[i].Day < out[j].Day
	})
	return out
}

// Provider is one bank's price inside the blend (the back office shows
// them beside a price held back, §12).
type Provider struct {
	Key    string  `json:"key"`
	Day    string  `json:"day"`
	PerUSD float64 `json:"per_usd"`
}

// Breakdown is a source that tells the banks behind a blended price.
type Breakdown interface {
	Providers(ctx context.Context, day, code string) ([]Provider, error)
}
