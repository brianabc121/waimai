package fx

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9*math.Max(1, math.Abs(b)) }

// HL15: the smallest of 1, 100, 10 000, 1 000 000 that makes the right side
// at least 1, or the unit the platform fixed (the yen at 100).
func TestUnit(t *testing.T) {
	for _, c := range []struct {
		v     float64
		fixed int
		want  int
	}{
		{0.3963, 0, 100},     // 100 yen = 39.63 pesos
		{0.04797, 0, 100},    // 100 won = 4.797 pesos
		{0.002463, 0, 10000}, // 10 000 dong = 24.63 pesos
		{1.886, 0, 1},        // 1 baht = 1.886 pesos
		{0.1043, 0, 100},     // 100 pesos = 10.43 yuan
		{0.0000004, 0, 1000000},
		{2.5, 100, 100},  // fixed wins even when 1 would do
		{0.3963, 7, 100}, // a unit not allowed is ignored
	} {
		if got := Unit(c.v, c.fixed); got != c.want {
			t.Errorf("Unit(%v, %d) = %d, want %d", c.v, c.fixed, got, c.want)
		}
	}
}

// HL42: the pair is quote's per-dollar price over base's, on the days both
// have one; the dollar has 1 every day.
func TestPair(t *testing.T) {
	cny := []Rate{{"2026-12-22", "CNY", 6.7}, {"2026-12-23", "CNY", 6.69}, {"2026-12-24", "CNY", 6.692}, {"2026-12-25", "CNY", 6.6904}}
	php := []Rate{{"2026-12-22", "PHP", 64.2}, {"2026-12-23", "PHP", 64.13}, {"2026-12-24", "PHP", 64.168}}
	got := Pair(cny, php)
	if len(got) != 3 { // 12-25: the peso had no price (Christmas), so no point
		t.Fatalf("points %+v", got)
	}
	// 64.168 / 6.692 = 9.58876...
	if got[2].Day != "2026-12-24" || !near(got[2].V, 64.168/6.692) {
		t.Fatalf("last %+v", got[2])
	}
	usd := Pair(nil, php)
	if len(usd) != 3 || usd[0].V != 64.2 {
		t.Fatalf("usd %+v", usd)
	}
	inv := Pair(php, nil)
	if !near(inv[0].V, 1/64.2) {
		t.Fatalf("inverse %+v", inv)
	}
}

// HL24: more than three trading days without a price break the line.
func TestPairGap(t *testing.T) {
	a := []Rate{{"2026-12-01", "KHR", 4100}, {"2026-12-02", "KHR", 4101}, {"2026-12-09", "KHR", 4102}, {"2026-12-10", "KHR", 4103}}
	got := Pair(nil, a)
	if got[1].Gap || !got[2].Gap || got[3].Gap {
		t.Fatalf("gaps %+v", got)
	}
	// a long weekend is not a gap: Friday to the Tuesday after is one day
	b := []Rate{{"2026-12-18", "PHP", 64}, {"2026-12-22", "PHP", 64.1}}
	if g := Pair(nil, b); g[1].Gap {
		t.Fatalf("weekend gap %+v", g)
	}
}

// HL22: highest, lowest, average, change from the first day to the last.
func TestStats(t *testing.T) {
	p := []Point{{"2026-12-01", 9.5, false}, {"2026-12-02", 9.7, false}, {"2026-12-03", 9.4, false}, {"2026-12-04", 9.6, false}}
	s := StatsOf(p)
	// average (9.5+9.7+9.4+9.6)/4 = 9.55; change 9.6/9.5 - 1 = 1.0526%
	if s.Hi != 9.7 || s.HiDay != "2026-12-02" || s.Lo != 9.4 || s.LoDay != "2026-12-03" || !near(s.Avg, 9.55) ||
		!near(s.Change, (9.6/9.5-1)*100) || s.Count != 4 || s.From != "2026-12-01" || s.To != "2026-12-04" {
		t.Fatalf("stats %+v", s)
	}
	if z := StatsOf(nil); z.Count != 0 {
		t.Fatal(z)
	}
}

// HL19: five years go by weeks, the last point of each.
func TestWeekly(t *testing.T) {
	p := []Point{{"2026-12-14", 1, false}, {"2026-12-16", 2, false}, {"2026-12-18", 3, false}, {"2026-12-21", 4, false}, {"2026-12-24", 5, false}}
	w := Weekly(p)
	if len(w) != 2 || w[0].Day != "2026-12-18" || w[1].Day != "2026-12-24" {
		t.Fatalf("weekly %+v", w)
	}
}

func TestWeekdaysAndClean(t *testing.T) {
	// Friday 18th to Thursday 24th: 21, 22, 23, 24
	if n := Weekdays("2026-12-18", "2026-12-24"); n != 4 {
		t.Fatal(n)
	}
	if n := Weekdays("2026-12-24", "2026-12-24"); n != 0 {
		t.Fatal(n)
	}
	rows := Clean([]Rate{{"2026-12-26", "PHP", 64}, {"2026-12-24", "php", 64.1}, {"2026-12-24", "PHP", 64.2}, {"2026-12-24", "XX", 1}, {"2026-12-23", "CNY", -1}})
	if len(rows) != 1 || rows[0].Ccy != "PHP" || rows[0].PerUSD != 64.2 {
		t.Fatalf("clean %+v", rows)
	}
}

// HL26: the yuan and the peso from 100; the dong times 1000.
func TestDefaultAmounts(t *testing.T) {
	if a := DefaultAmounts(64.17, true); a[0] != 100 || a[5] != 50000 {
		t.Fatal(a)
	}
	if a := DefaultAmounts(6.69, false); a[0] != 100 || a[5] != 10000 {
		t.Fatal(a)
	}
	if a := DefaultAmounts(26050, true); a[0] != 100000 || a[5] != 50000000 {
		t.Fatal(a)
	}
}

func TestJump(t *testing.T) {
	if !near(Jump(100, 103.5), 0.035) || !near(Jump(100, 96), 0.04) || Jump(0, 5) != 0 {
		t.Fatal("jump")
	}
	if !IsMajor("CNY") || IsMajor("PHP") || JumpLimit(true) != 0.03 || JumpLimit(false) != 0.08 {
		t.Fatal("majors")
	}
}

// The public Frankfurter's answers: crypto and metals dropped, weekends
// dropped, only base USD.
func TestFrankfurter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/currencies":
			w.Write([]byte(`[{"iso_code":"PHP","name":"Philippine Peso","type":"currency","start_date":"1999-01-04"},
				{"iso_code":"CNY","name":"Chinese Renminbi Yuan","type":"currency","start_date":"1999-01-04"},
				{"iso_code":"BTC","name":"Bitcoin","type":"crypto","start_date":"2010-01-01"},
				{"iso_code":"XAU","name":"Gold","type":"metal","start_date":"2000-01-01"}]`))
		case "/v2/rates":
			if r.URL.Query().Get("base") != "USD" {
				w.WriteHeader(422)
				w.Write([]byte(`{"status":422,"message":"want USD"}`))
				return
			}
			if r.URL.Query().Get("providers") == "BSP" {
				w.Write([]byte(`[{"date":"2026-12-23","base":"USD","quote":"PHP","rate":64.25}]`))
				return
			}
			w.Write([]byte(`[{"date":"2026-12-24","base":"USD","quote":"PHP","rate":64.168},
				{"date":"2026-12-24","base":"USD","quote":"CNY","rate":6.692},
				{"date":"2026-12-24","base":"USD","quote":"BTC","rate":0.00001},
				{"date":"2026-12-26","base":"USD","quote":"CNY","rate":6.69},
				{"date":"2026-12-24","base":"USD","quote":"XAU","rate":0.0004}]`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	f := NewFrankfurter(srv.URL + "/v2/")
	if f.Kind() != "url" {
		t.Fatal(f.Kind())
	}
	rows, err := f.Recent(context.Background(), time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Ccy != "CNY" || rows[1].Ccy != "PHP" || rows[1].PerUSD != 64.168 {
		t.Fatalf("rows %+v", rows)
	}
	off, err := f.Official(context.Background(), "BSP", time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), []string{"PHP", "CNY"})
	if err != nil || len(off) != 1 || off[0].PerUSD != 64.25 {
		t.Fatalf("official %+v %v", off, err)
	}
	cs, err := f.Currencies(context.Background())
	if err != nil || len(cs) != 2 {
		t.Fatalf("currencies %+v %v", cs, err)
	}
	if NewFrankfurter("").Kind() != "frankfurter" {
		t.Fatal("public")
	}
}

func TestOXR(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("app_id") != "k1" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":true,"status":401,"description":"Invalid App ID"}`))
			return
		}
		// 2026-12-24 05:00 UTC, a Thursday
		w.Write([]byte(`{"timestamp":1798088400,"base":"USD","rates":{"PHP":64.17,"CNY":6.6921,"USD":1}}`))
	}))
	defer srv.Close()
	o := NewOXR("k1")
	o.Base = srv.URL
	rows, err := o.Recent(context.Background(), time.Time{})
	if err != nil || len(rows) != 2 || rows[0].Day != "2026-12-24" {
		t.Fatalf("%+v %v", rows, err)
	}
	o.AppID = "bad"
	if _, err := o.Recent(context.Background(), time.Time{}); err == nil || strings.Contains(err.Error(), "bad") {
		t.Fatalf("want an error without the key: %v", err)
	}
}

// Review bea0966 B53-1: read on a Saturday, the prices are the market's of
// before: nothing to keep, and not a failure.
func TestOXRWeekend(t *testing.T) {
	at := time.Date(2026, 12, 25, 23, 0, 0, 0, time.UTC) // a Friday
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"timestamp":%d,"base":"USD","rates":{"PHP":64.17,"USD":1}}`, at.Unix())
	}))
	defer srv.Close()
	o := NewOXR("k1")
	o.Base = srv.URL
	for i, want := range []error{nil, ErrNoTrading, ErrNoTrading, nil} { // Friday … Monday
		rows, err := o.Recent(context.Background(), time.Time{})
		if !errors.Is(err, want) || (want == nil) != (len(rows) == 1) {
			t.Fatalf("day %d: %+v %v", i, rows, err)
		}
		at = at.Add(24 * time.Hour)
	}
}

// Review bea0966 B53-8: the list of currencies cannot be read again: the
// one it has stays in use for the prices, the list itself is not said to be
// read, and it is not asked for each time.
func TestFrankfurterKeepsItsList(t *testing.T) {
	broken, lists := false, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/currencies":
			if lists++; broken {
				w.WriteHeader(500)
				return
			}
			w.Write([]byte(`[{"iso_code":"PHP","name":"Philippine Peso","type":"currency","start_date":"1999-01-04"}]`))
		default:
			w.Write([]byte(`[{"date":"2026-12-24","base":"USD","quote":"PHP","rate":64.168},{"date":"2026-12-24","base":"USD","quote":"BTC","rate":0.00001}]`))
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	f := NewFrankfurter(srv.URL + "/v2")
	read := func() {
		t.Helper()
		if rows, err := f.Recent(ctx, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)); err != nil || len(rows) != 1 {
			t.Fatalf("%+v %v", rows, err)
		}
	}
	read()
	broken, f.fiatAt = true, time.Now().Add(-13*time.Hour)
	read()
	read()
	if lists != 2 {
		t.Fatalf("the list asked for %d times", lists)
	}
	if _, err := f.Currencies(ctx); err == nil {
		t.Fatal("a list 13 hours old given as today's")
	}
	broken, f.fiatTry = false, time.Now().Add(-11*time.Minute)
	read()
	if cs, err := f.Currencies(ctx); err != nil || len(cs) != 1 || time.Since(f.fiatAt) > time.Minute {
		t.Fatalf("read again: %+v %v", cs, err)
	}
	// none yet: the prices cannot be told from the crypto's
	broken = true
	if _, err := NewFrankfurter(srv.URL+"/v2").Recent(ctx, time.Now()); err == nil {
		t.Fatal("prices without a list")
	}
}

func TestStub(t *testing.T) {
	s := Stub{}
	from := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	rows, _ := s.Range(context.Background(), from, to, []string{"PHP"})
	if len(rows) != 5 { // Monday to Friday
		t.Fatalf("%+v", rows)
	}
	again, _ := s.Range(context.Background(), from, to, []string{"PHP"})
	if rows[0] != again[0] {
		t.Fatal("not steady")
	}
	SetStubTweak(func(day, ccy string, v float64) float64 { return v * 2 })
	tw, _ := s.Range(context.Background(), from, to, []string{"PHP"})
	SetStubTweak(nil)
	if !near(tw[0].PerUSD, roundSig(rows[0].PerUSD*2, 6)) {
		t.Fatalf("tweak %v %v", tw[0], rows[0])
	}
}
