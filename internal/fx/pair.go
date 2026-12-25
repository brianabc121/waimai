package fx

import (
	"fmt"
	"math"
)

// Point is a pair's price on a day: how much of the quote one of the base
// buys. Gap says the source had no price for some trading days before it
// (HL24): the line breaks there.
type Point struct {
	Day string  `json:"day"`
	V   float64 `json:"v"`
	Gap bool    `json:"gap,omitempty"`
}

// gapDays is how many trading days without a price break the line (HL24):
// one bank's holiday of a day or two does not.
const gapDays = 3

// Pair is how much of the quote one of the base bought on each day both
// had a price (HL42): quote's per-dollar price over base's. A nil series is
// the US dollar's, 1 every day. Both series are in the order of their days.
func Pair(base, quote []Rate) []Point {
	if base == nil && quote == nil {
		return nil
	}
	var out []Point
	add := func(day string, v float64) {
		p := Point{Day: day, V: v}
		if n := len(out); n > 0 && Weekdays(out[n-1].Day, day) > gapDays {
			p.Gap = true
		}
		out = append(out, p)
	}
	switch {
	case base == nil:
		for _, q := range quote {
			add(q.Day, q.PerUSD)
		}
	case quote == nil:
		for _, b := range base {
			add(b.Day, 1/b.PerUSD)
		}
	default:
		i, j := 0, 0
		for i < len(base) && j < len(quote) {
			switch {
			case base[i].Day < quote[j].Day:
				i++
			case base[i].Day > quote[j].Day:
				j++
			default:
				add(base[i].Day, quote[j].PerUSD/base[i].PerUSD)
				i++
				j++
			}
		}
	}
	return out
}

// Weekly keeps the last point of each week (Monday to Sunday): five years
// in about 260 points (HL19).
func Weekly(points []Point) []Point {
	var out []Point
	lastWeek := ""
	for _, p := range points {
		t, ok := ParseDay(p.Day)
		if !ok {
			continue
		}
		y, w := t.ISOWeek()
		week := fmt.Sprintf("%d-%02d", y, w)
		if week == lastWeek && len(out) > 0 {
			gap := out[len(out)-1].Gap
			out[len(out)-1] = p
			out[len(out)-1].Gap = gap || p.Gap
			continue
		}
		out = append(out, p)
		lastWeek = week
	}
	return out
}

// Stats are a stretch's highest, lowest, average and change (HL22).
type Stats struct {
	Hi     float64 `json:"hi"`
	HiDay  string  `json:"hi_day"`
	Lo     float64 `json:"lo"`
	LoDay  string  `json:"lo_day"`
	Avg    float64 `json:"avg"`
	First  float64 `json:"first"`
	Last   float64 `json:"last"`
	From   string  `json:"from"`
	To     string  `json:"to"`
	Change float64 `json:"change"` // percent, first to last
	Count  int     `json:"count"`
}

// StatsOf works the stretch out; the zero Stats when there are no points.
func StatsOf(points []Point) Stats {
	if len(points) == 0 {
		return Stats{}
	}
	s := Stats{Hi: points[0].V, HiDay: points[0].Day, Lo: points[0].V, LoDay: points[0].Day,
		First: points[0].V, From: points[0].Day, Count: len(points)}
	sum := 0.0
	for _, p := range points {
		sum += p.V
		if p.V > s.Hi {
			s.Hi, s.HiDay = p.V, p.Day
		}
		if p.V < s.Lo {
			s.Lo, s.LoDay = p.V, p.Day
		}
	}
	last := points[len(points)-1]
	s.Last, s.To = last.V, last.Day
	s.Avg = sum / float64(len(points))
	if s.First > 0 {
		s.Change = (s.Last/s.First - 1) * 100
	}
	return s
}

// Units are what one side of "A = B" may be scaled to (HL15): 1, 100,
// 10 000 and 1 000 000 of the money.
var Units = []int{1, 100, 10000, 1000000}

// Unit is how many of the base "A = B" is written with: the fixed one the
// platform set, else the smallest that makes the quote side at least 1
// (100 yen = 39.63 pesos, 10 000 dong = 24.63 pesos, HL15).
func Unit(v float64, fixed int) int {
	for _, u := range Units {
		if u == fixed && fixed > 0 {
			return fixed
		}
	}
	for _, u := range Units {
		if v*float64(u) >= 1 {
			return u
		}
	}
	return Units[len(Units)-1]
}

// ValidUnit says whether u is one the platform may fix: 0 is "work it out".
func ValidUnit(u int) bool {
	if u == 0 {
		return true
	}
	for _, x := range Units {
		if x == u {
			return true
		}
	}
	return false
}

// amountScale is the power of ten the amounts of a money are multiplied by:
// 1 for the peso (64 to the dollar), 1000 for the dong (26 000).
func amountScale(perUSD float64) float64 {
	if perUSD <= 0 {
		return 1
	}
	k := math.Round(math.Log10(perUSD) - 1.8)
	if k < 0 {
		k = 0
	}
	return math.Pow(10, k)
}

// DefaultAmounts is the common amounts of a money the tables show when the
// platform set none (HL26): as the money typed in, 100 to 10 000 of a money
// like the yuan or the peso; as the local money, 100 to 50 000; times 1000
// for the dong, and so on by its size.
func DefaultAmounts(perUSD float64, local bool) []float64 {
	base := []float64{100, 500, 1000, 2000, 5000, 10000}
	if local {
		base = []float64{100, 500, 1000, 5000, 10000, 50000}
	}
	k := amountScale(perUSD)
	out := make([]float64, len(base))
	for i, b := range base {
		out[i] = b * k
	}
	return out
}
