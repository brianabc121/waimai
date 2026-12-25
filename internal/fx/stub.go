package fx

import (
	"context"
	"hash/fnv"
	"math"
	"sort"
	"sync"
	"time"
)

// Stub is the tests' and demos' source (FX_SOURCE=stub, §21): made-up but
// steady prices of about twenty currencies on every weekday, the same on
// every machine, without the internet.
type Stub struct{}

// stubBase is roughly what one dollar bought at the end of 2026.
var stubBase = map[string]float64{
	"CNY": 6.69, "PHP": 64.17, "EUR": 0.92, "HKD": 7.78, "JPY": 156.5, "GBP": 0.79, "SGD": 1.34, "AUD": 1.53,
	"MYR": 4.16, "THB": 34.02, "VND": 26050, "TWD": 32.6, "KRW": 1445, "IDR": 16300, "KHR": 4100, "LAK": 21800,
	"MMK": 2100, "INR": 85.6, "BND": 1.34, "AED": 3.6725, "CAD": 1.37, "NZD": 1.70, "CHF": 0.80, "MOP": 8.01,
}

// pegged moneys hardly move.
var stubPegged = map[string]bool{"HKD": true, "AED": true, "MOP": true, "BND": true}

var (
	stubMu    sync.Mutex
	stubTweak func(day, ccy string, v float64) float64
)

// SetStubTweak changes the stub's prices (a test's sudden jump); nil puts
// them back.
func SetStubTweak(f func(day, ccy string, v float64) float64) {
	stubMu.Lock()
	stubTweak = f
	stubMu.Unlock()
}

// StubPrice is the stub's price of a code on a day (before any tweak).
func StubPrice(day, ccy string) float64 {
	b, ok := stubBase[ccy]
	if !ok {
		return 0
	}
	t, ok := ParseDay(day)
	if !ok {
		return 0
	}
	n := t.Sub(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)).Hours() / 24
	h := fnv.New32a()
	h.Write([]byte(ccy))
	ph := float64(h.Sum32()%1000) / 1000 * 2 * math.Pi
	amp := 1.0
	if stubPegged[ccy] {
		amp = 0.01
	}
	v := b * (1 + amp*(0.03*math.Sin(n/90+ph)+0.008*math.Sin(n/7.3+2*ph)+0.002*math.Sin(n/1.7+ph)))
	// five figures, as a source gives
	return roundSig(v, 6)
}

func roundSig(v float64, n int) float64 {
	if v == 0 {
		return 0
	}
	p := math.Pow(10, float64(n)-math.Ceil(math.Log10(math.Abs(v))))
	return math.Round(v*p) / p
}

// Kind is stub.
func (Stub) Kind() string { return "stub" }

func (Stub) days(from, to time.Time) []string {
	var out []string
	for d := from.UTC().Truncate(24 * time.Hour); !d.After(to); d = d.AddDate(0, 0, 1) {
		if w := d.Weekday(); w != time.Saturday && w != time.Sunday {
			out = append(out, Day(d))
		}
	}
	return out
}

func (s Stub) make(from, to time.Time, codes []string, factor float64) []Rate {
	if len(codes) == 0 {
		for c := range stubBase {
			codes = append(codes, c)
		}
		sort.Strings(codes)
	}
	stubMu.Lock()
	tweak := stubTweak
	stubMu.Unlock()
	var out []Rate
	for _, day := range s.days(from, to) {
		for _, c := range codes {
			v := StubPrice(day, c)
			if v == 0 {
				continue
			}
			if tweak != nil {
				v = tweak(day, c, v)
			}
			out = append(out, Rate{Day: day, Ccy: c, PerUSD: roundSig(v*factor, 6)})
		}
	}
	return Clean(out)
}

// Recent is the prices since from, up to today (UTC).
func (s Stub) Recent(_ context.Context, from time.Time) ([]Rate, error) {
	return s.make(from, time.Now().UTC(), nil, 1), nil
}

// Range is the prices from..to.
func (s Stub) Range(_ context.Context, from, to time.Time, codes []string) ([]Rate, error) {
	if now := time.Now().UTC(); to.After(now) {
		to = now
	}
	return s.make(from, to, codes, 1), nil
}

// Official is a bank's prices: the blend's, a little off.
func (s Stub) Official(_ context.Context, bank string, from time.Time, codes []string) ([]Rate, error) {
	if bank == "" {
		return nil, nil
	}
	return s.make(from, time.Now().UTC(), codes, 1.0012), nil
}

// Currencies is the stub's moneys, without names or first days (those
// kept stay).
func (Stub) Currencies(context.Context) ([]Currency, error) {
	var out []Currency
	for c := range stubBase {
		out = append(out, Currency{Code: c})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

// Providers is three banks a little off the stub's price.
func (Stub) Providers(_ context.Context, day, code string) ([]Provider, error) {
	v := StubPrice(day, code)
	if v == 0 {
		return nil, nil
	}
	return []Provider{{Key: "ECB", Day: day, PerUSD: v * 0.999}, {Key: "IMF", Day: day, PerUSD: v}, {Key: "BSP", Day: day, PerUSD: v * 1.0012}}, nil
}
