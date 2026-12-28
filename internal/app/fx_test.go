package app_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/fx"
)

// 汇率页 (docs/EXCHANGE_RATE_DESIGN.md §11): the reads from the stub
// source, the prices held back, the pages' answers and the back office.
// The stub's prices are a function of the day (fx.StubPrice), so the
// expected numbers are worked out from it here, not copied from a run.

func fxReset(t *testing.T) *app.App {
	t.Helper()
	a := need(t)
	t.Setenv("FX_SOURCE", "stub")
	t.Setenv("FX_ALERT_WEBHOOK", "")
	fx.SetStubTweak(nil)
	ctx := context.Background()
	_, err := a.DB.Exec(ctx, `TRUNCATE fx_rates, fx_fetches, fx_held, fx_countries`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE fx_meta SET version = version + 1, next_at = now(), tries = 0, last_try_at = NULL,
		last_ok_at = NULL, fail_since = NULL, backfill_done = false, backfill_floor = NULL, currencies_at = NULL, alerted = '{}',
		backfill_tries = 0, backfill_next = '-infinity'`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE fx_currencies SET history_due = false WHERE history_due`)
	noErr(t, err)
	app.FxForgetForTest()
	t.Cleanup(func() { fx.SetStubTweak(nil); app.FxForgetForTest() })
	return a
}

// fxLastWeekday is the last weekday up to today (UTC): the stub's last day.
func fxLastWeekday(back int) string {
	d := time.Now().UTC().Truncate(24 * time.Hour)
	for n := 0; ; d = d.AddDate(0, 0, -1) {
		if w := d.Weekday(); w != time.Saturday && w != time.Sunday {
			if n == back {
				return fx.Day(d)
			}
			n++
		}
	}
}

func fxNear(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }

func fxDue(t *testing.T, a *app.App) {
	t.Helper()
	_, err := a.DB.Exec(context.Background(), `UPDATE fx_meta SET next_at = now()`)
	noErr(t, err)
	app.FxForgetForTest()
}

func TestFxFetchBackfillAndBoard(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()

	n, err := a.FxFetchDue(ctx)
	noErr(t, err)
	if n == 0 {
		t.Fatal("the first read kept no prices")
	}
	// not due again until the next hour
	if n, err := a.FxFetchDue(ctx); err != nil || n != 0 {
		t.Fatalf("read again within the hour: %d %v", n, err)
	}
	var weekend, rows int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE extract(isodow FROM day) > 5), count(*) FROM fx_rates WHERE src='blend'`).
		Scan(&weekend, &rows))
	if weekend != 0 || rows == 0 {
		t.Fatalf("kept %d prices, %d on weekends", rows, weekend)
	}
	var next time.Time
	var tries int
	noErr(t, a.DB.QueryRow(ctx, `SELECT next_at, tries FROM fx_meta`).Scan(&next, &tries))
	if tries != 0 || next.UTC().Minute() != 5 || time.Until(next) > time.Hour+time.Minute {
		t.Fatalf("next read %v (tries %d): want five past the next hour", next, tries)
	}
	var kinds string
	noErr(t, a.DB.QueryRow(ctx, `SELECT string_agg(kind || ':' || ok, ',' ORDER BY id) FROM fx_fetches`).Scan(&kinds))
	if kinds != "currencies:true,hourly:true" {
		t.Fatalf("reads recorded: %s", kinds)
	}

	// the five years read back, a year a turn
	for i := 0; i < 10; i++ {
		_, err := a.FxBackfillDue(ctx)
		noErr(t, err)
	}
	var done bool
	var low time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT backfill_done, (SELECT min(day) FROM fx_rates WHERE src='blend') FROM fx_meta`).Scan(&done, &low))
	if !done || low.After(time.Now().AddDate(-5, 0, 0)) {
		t.Fatalf("history read back to %v (done %v)", low, done)
	}
	if n, err := a.FxBackfillDue(ctx); err != nil || n != 0 {
		t.Fatalf("read back after done: %d %v", n, err)
	}

	// the Philippines: the yuan's card, the majors, the neighbours
	day, prev := fxLastWeekday(0), fxLastWeekday(1)
	b, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "ph", Lang: "zh"})
	noErr(t, err)
	if b.Country != "PH" || b.Local != "PHP" || b.From != "asked" || b.Source != "stub" || b.UpdatedAt == nil {
		t.Fatalf("board: %+v", b)
	}
	h := b.Hero
	if h == nil || h.Base != "CNY" || h.Quote != "PHP" || h.Day != day || b.Day != day {
		t.Fatalf("hero: %+v", h)
	}
	want := fx.StubPrice(day, "PHP") / fx.StubPrice(day, "CNY")
	wantPrev := fx.StubPrice(prev, "PHP") / fx.StubPrice(prev, "CNY")
	if !fxNear(h.V, want) || !fxNear(h.Prev, wantPrev) || h.PrevDay != prev || !fxNear(h.Change, (want/wantPrev-1)*100) {
		t.Fatalf("hero %+v: want %v, before %v", h, want, wantPrev)
	}
	// 1 yuan ≈ 9.6 pesos: 1 yuan, and 100 pesos the other way (HL15)
	if h.Unit != 1 || h.RevUnit != 100 || len(h.Spark) != 22 || h.Spark[21] != h.V || h.YearAgo == 0 || h.Stale {
		t.Fatalf("hero units, line, a year ago: %+v", h)
	}
	var got []string
	for _, r := range b.Rows {
		got = append(got, r.Base+"/"+r.Group)
		if r.Quote != "PHP" {
			t.Fatalf("row %+v is not in pesos", r)
		}
		switch r.Base {
		case "JPY":
			if r.Unit != 100 { // fixed by the platform
				t.Fatalf("yen's unit %d", r.Unit)
			}
		case "VND":
			if r.Unit != 10000 || r.RevUnit != 1 { // 1 dong ≈ 0.0025 pesos; 1 peso ≈ 406 dong
				t.Fatalf("dong's units %d %d", r.Unit, r.RevUnit)
			}
		case "USD":
			if !fxNear(r.V, fx.StubPrice(day, "PHP")) {
				t.Fatalf("dollar %v", r.V)
			}
		}
	}
	if strings.Join(got, ",") != "USD/major,EUR/major,HKD/major,JPY/major,GBP/major,SGD/major,AUD/major,MYR/near,THB/near,VND/near,TWD/near,KRW/near" {
		t.Fatalf("rows: %v", got)
	}
	// the Philippine central bank's own: USD and CNY in pesos (the stub's
	// banks are 0.12% off the blend for every money)
	if len(b.Official) != 2 || b.Official[0].Bank != "BSP" || b.Official[0].Base != "USD" || b.Official[1].Base != "CNY" {
		t.Fatalf("official: %+v", b.Official)
	}
	o := b.Official[0]
	wantBSP := math.Round(fx.StubPrice(o.Day, "PHP")*1.0012*1e6) / 1e6
	if o.BankName != "菲律宾央行" || math.Abs(o.V-wantBSP) > 1e-3 || !fxNear(o.Blend, fx.StubPrice(o.Day, "PHP")) {
		t.Fatalf("BSP %+v, want %v", o, wantBSP)
	}
	if b.Short["CNY"] != "人民币" || b.Short["PHP"] != "比索" {
		t.Fatalf("short names: %v", b.Short)
	}

	// nothing told: the main market, with the red dot; Cloudflare's country
	b, err = a.FxBoardOf(ctx, app.FxBoardIn{Lang: "en"})
	noErr(t, err)
	if b.Country != "PH" || b.From != "default" {
		t.Fatalf("default: %s %s", b.Country, b.From)
	}
	b, err = a.FxBoardOf(ctx, app.FxBoardIn{IPCountry: "TH", Lang: "en"})
	noErr(t, err)
	if b.Country != "TH" || b.Local != "THB" || b.From != "ip" || b.Hero.Base != "CNY" {
		t.Fatalf("by Cloudflare: %+v", b)
	}
	// China: the dollar's card, no yuan or dollar in the list (HL12)
	b, err = a.FxBoardOf(ctx, app.FxBoardIn{Country: "CN", Lang: "zh"})
	noErr(t, err)
	if b.Local != "CNY" || b.Hero.Base != "USD" || b.Hero.Quote != "CNY" || !fxNear(b.Hero.V, fx.StubPrice(day, "CNY")) {
		t.Fatalf("China: %+v", b.Hero)
	}
	for _, r := range b.Rows {
		if r.Base == "USD" || r.Base == "CNY" {
			t.Fatalf("China lists %s", r.Base)
		}
	}
	// a country the table does not know counts in dollars (HL1)
	b, err = a.FxBoardOf(ctx, app.FxBoardIn{Country: "ZZ", Lang: "zh"})
	noErr(t, err)
	if b.Local != "USD" || b.Hero.Base != "CNY" || b.Hero.Quote != "USD" {
		t.Fatalf("unknown country: %+v", b.Hero)
	}
	// the plaza city's country when the page sent no country (HL2 ③)
	var plazaID int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM plazas WHERE country_code='TH' LIMIT 1`).Scan(&plazaID); err == nil {
		b, err = a.FxBoardOf(ctx, app.FxBoardIn{Plaza: plazaID, Lang: "zh"})
		noErr(t, err)
		if b.Country != "TH" || b.From != "asked" {
			t.Fatalf("by the plaza: %s %s", b.Country, b.From)
		}
	}
	opts, err := a.FxCountryOptions(ctx)
	noErr(t, err)
	byCC := map[string]app.FxCountryOption{}
	for _, o := range opts {
		byCC[o.Country] = o
	}
	if byCC["PH"].Local != "PHP" || byCC["CN"].Local != "CNY" || byCC["JP"].Local != "JPY" {
		t.Fatalf("countries: %d, PH %+v", len(opts), byCC["PH"])
	}
	// the customer's own list: known codes once, the local one and the card's left out
	b, err = a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", List: "eur,XXX,EUR,php,cny,JPY", Lang: "zh"})
	noErr(t, err)
	if len(b.Rows) != 2 || b.Rows[0].Base != "EUR" || b.Rows[1].Base != "JPY" || b.Rows[0].Group != "" {
		t.Fatalf("own list: %+v", b.Rows)
	}

	// a month, and five years by week
	hi, err := a.FxHistoryOf(ctx, "cny", "php", "1m", "zh")
	noErr(t, err)
	if hi.NoData || hi.Weekly || hi.Row == nil || !fxNear(hi.Row.V, want) || len(hi.Points) < 20 || len(hi.Points) > 24 {
		t.Fatalf("a month: %d points, %+v", len(hi.Points), hi.Row)
	}
	last := hi.Points[len(hi.Points)-1]
	if last.Day != day || hi.Stats.To != day || hi.Stats.Lo > hi.Stats.Hi || hi.Stats.Count != len(hi.Points) {
		t.Fatalf("a month's stats: %+v", hi.Stats)
	}
	sum := 0.0
	for _, p := range hi.Points {
		sum += p.V
	}
	if !fxNear(hi.Stats.Avg, sum/float64(len(hi.Points))) {
		t.Fatalf("average %v", hi.Stats.Avg)
	}
	hi, err = a.FxHistoryOf(ctx, "CNY", "PHP", "5y", "zh")
	noErr(t, err)
	if !hi.Weekly || len(hi.Points) < 255 || len(hi.Points) > 265 {
		t.Fatalf("five years: %d points", len(hi.Points))
	}
	_, err = a.FxHistoryOf(ctx, "CNY", "PHP", "2y", "zh")
	wantCode(t, err, "VALIDATION")
	_, err = a.FxHistoryOf(ctx, "CNY", "CNY", "1m", "zh")
	wantCode(t, err, "VALIDATION")
	_, err = a.FxHistoryOf(ctx, "CNY", "XXX", "1m", "zh")
	wantCode(t, err, "NOT_FOUND")

	list, err := a.FxCurrencyList(ctx, "zh")
	noErr(t, err)
	byCode := map[string]app.FxCurrency{}
	for _, c := range list {
		byCode[c.Code] = c
	}
	if len(list) != 25 || !byCode["USD"].Major || byCode["VND"].Digits != 0 || byCode["PHP"].Digits != 2 || byCode["JPY"].Unit != 100 {
		t.Fatalf("currencies: %d %+v", len(list), byCode["VND"])
	}
	// pesos are entered as 100 … 50,000; dong as 100,000 … 50,000,000 (HL26)
	if byCode["PHP"].In[5] != 50000 || byCode["VND"].In[0] != 100000 || byCode["EUR"].Out[0] != 100 {
		t.Fatalf("amounts: %v %v %v", byCode["PHP"].In, byCode["VND"].In, byCode["EUR"].Out)
	}
}

func TestFxHeldBack(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	actor := adminActor(t)
	_, err := a.FxFetchDue(ctx)
	noErr(t, err)
	day := fxLastWeekday(0)
	before, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", Lang: "zh"})
	noErr(t, err)
	baht := func(b *app.FxBoard) float64 {
		for _, r := range b.Rows {
			if r.Base == "THB" {
				return r.V
			}
		}
		t.Fatal("no baht")
		return 0
	}
	oldBaht := baht(before)

	// the baht 20% cheaper on the last day (8% for the others), the euro 5%
	// (3% for the majors), the pound 2%: the first two are held back
	var factor sync.Map
	factor.Store("THB", 1.2)
	factor.Store("EUR", 1.05)
	factor.Store("GBP", 1.02)
	fx.SetStubTweak(func(d, ccy string, v float64) float64 {
		if f, ok := factor.Load(ccy); ok && d == day {
			return v * f.(float64)
		}
		return v
	})
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	held, err := a.FxHeldList(ctx)
	noErr(t, err)
	if len(held) != 2 {
		t.Fatalf("held: %+v", held)
	}
	var thb, eur app.FxHeld
	for _, h := range held {
		switch h.Ccy {
		case "THB":
			thb = h
		case "EUR":
			eur = h
		}
	}
	prev := fxLastWeekday(1)
	if thb.Day != day || thb.PrevDay != prev || thb.Status != "pending" || math.Abs(thb.Jump-0.2) > 0.01 {
		t.Fatalf("baht held: %+v", thb)
	}
	if math.Abs(eur.Jump-0.05) > 0.01 {
		t.Fatalf("euro held: %+v", eur)
	}
	var gbp float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT per_usd FROM fx_rates WHERE src='blend' AND ccy='GBP' AND day=$1`, day).Scan(&gbp))
	if math.Abs(gbp/fx.StubPrice(day, "GBP")-1.02) > 1e-5 {
		t.Fatalf("the pound's 2%% was not kept: %v", gbp)
	}
	// the page still shows the baht of before
	b, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", Lang: "zh"})
	noErr(t, err)
	if !fxNear(baht(b), oldBaht) {
		t.Fatalf("held baht shown: %v, before %v", baht(b), oldBaht)
	}
	st, err := a.FxAdminStatus(ctx)
	noErr(t, err)
	if st.Pending != 2 || st.Source != "stub" {
		t.Fatalf("status: %+v", st)
	}
	ps, err := a.FxHeldProviders(ctx, thb.ID)
	noErr(t, err)
	if len(ps) != 3 {
		t.Fatalf("banks: %+v", ps)
	}

	// read again: still two, not four
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	var pending int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM fx_held WHERE status='pending'`).Scan(&pending))
	if pending != 2 {
		t.Fatalf("pending after a second read: %d", pending)
	}

	// confirmed: kept and shown; twice is refused
	noErr(t, a.FxDecideHeld(ctx, actor, thb.ID, true))
	wantCode(t, a.FxDecideHeld(ctx, actor, thb.ID, true), "INVALID_STATE")
	app.FxForgetForTest()
	b, err = a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", Lang: "zh"})
	noErr(t, err)
	wantBaht := fx.StubPrice(day, "PHP") / (fx.StubPrice(day, "THB") * 1.2)
	if math.Abs(baht(b)/wantBaht-1) > 1e-5 {
		t.Fatalf("confirmed baht %v, want %v", baht(b), wantBaht)
	}
	// discarded: not shown, and the same price is not held again
	noErr(t, a.FxDecideHeld(ctx, actor, eur.ID, false))
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM fx_held WHERE status='pending'`).Scan(&pending))
	if pending != 0 {
		t.Fatalf("the discarded euro was held again: %d", pending)
	}
	// a different price of the day is held again; the source going back to
	// the price kept leaves nothing to confirm
	factor.Store("EUR", 1.06)
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM fx_held WHERE status='pending' AND ccy='EUR'`).Scan(&pending))
	if pending != 1 {
		t.Fatalf("the euro's new price: %d pending", pending)
	}
	factor.Delete("EUR")
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	var statuses string
	noErr(t, a.DB.QueryRow(ctx, `SELECT string_agg(status, ',' ORDER BY id) FROM fx_held WHERE ccy='EUR'`).Scan(&statuses))
	if statuses != "discarded,replaced" {
		t.Fatalf("the euro's held prices: %s", statuses)
	}
	if auditCount(t, "fx.held.confirm") == 0 || auditCount(t, "fx.held.discard") == 0 {
		t.Fatal("decisions not in the audit log")
	}
}

func TestFxFailuresAndAlerts(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"status":502,"message":"down"}`))
	}))
	defer broken.Close()
	var mu sync.Mutex
	var alerts []map[string]any
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		alerts = append(alerts, m)
		mu.Unlock()
	}))
	defer hook.Close()
	t.Setenv("FX_SOURCE", "url")
	t.Setenv("FX_SOURCE_URL", broken.URL)
	t.Setenv("FX_ALERT_WEBHOOK", hook.URL)

	// 5 minutes, 15 minutes, then the next hour
	for i, want := range []time.Duration{5 * time.Minute, 15 * time.Minute, 0} {
		fxDue(t, a)
		_, err := a.FxFetchDue(ctx)
		if err == nil {
			t.Fatal("a broken source read fine")
		}
		var next time.Time
		var tries int
		noErr(t, a.DB.QueryRow(ctx, `SELECT next_at, tries FROM fx_meta`).Scan(&next, &tries))
		if tries != i+1 {
			t.Fatalf("tries %d", tries)
		}
		if want > 0 && math.Abs(time.Until(next).Seconds()-want.Seconds()) > 30 {
			t.Fatalf("try %d: next in %v, want %v", i+1, time.Until(next), want)
		}
		if want == 0 && next.UTC().Minute() != 5 {
			t.Fatalf("after three: next at %v", next)
		}
	}
	mu.Lock()
	n := len(alerts)
	mu.Unlock()
	if n != 0 {
		t.Fatal("alerted before 6 hours")
	}
	// 7 hours without a read: one alert, not one each failure
	_, err := a.DB.Exec(ctx, `UPDATE fx_meta SET fail_since = now() - interval '7 hours'`)
	noErr(t, err)
	for i := 0; i < 2; i++ {
		fxDue(t, a)
		_, _ = a.FxFetchDue(ctx)
	}
	mu.Lock()
	got := append([]map[string]any{}, alerts...)
	mu.Unlock()
	if len(got) != 1 || got[0]["kind"] != "fx_fail" || !strings.Contains(got[0]["text"].(string), "取不到汇率") {
		t.Fatalf("alerts: %v", got)
	}
	var fails int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM fx_fetches WHERE NOT ok AND error <> ''`).Scan(&fails))
	if fails != 5 {
		t.Fatalf("failed reads recorded: %d", fails)
	}

	// back to a working source: the count starts again
	t.Setenv("FX_SOURCE", "stub")
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	var tries int
	var failSince *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT tries, fail_since FROM fx_meta`).Scan(&tries, &failSince))
	if tries != 0 || failSince != nil {
		t.Fatalf("after a good read: tries %d, failing since %v", tries, failSince)
	}

	// a price held back is told too
	day := fxLastWeekday(0)
	fx.SetStubTweak(func(d, ccy string, v float64) float64 {
		if ccy == "SGD" && d == day {
			return v * 1.1
		}
		return v
	})
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	mu.Lock()
	got = append([]map[string]any{}, alerts...)
	mu.Unlock()
	if len(got) != 2 || got[1]["kind"] != "fx_held" {
		t.Fatalf("alerts: %v", got)
	}
}

func TestFxStaleAndHidden(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	_, err := a.FxFetchDue(ctx)
	noErr(t, err)
	_, err = a.FxBackfillDue(ctx)
	noErr(t, err)
	// the won stopped 8 days ago (more than 4 trading days), the ringgit 20
	_, err = a.DB.Exec(ctx, `DELETE FROM fx_rates WHERE src='blend' AND
		(ccy='KRW' AND day > current_date - 8 OR ccy='MYR' AND day > current_date - 20)`)
	noErr(t, err)
	app.FxForgetForTest()
	b, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", Lang: "zh"})
	noErr(t, err)
	var krw *app.FxRow
	for i, r := range b.Rows {
		if r.Base == "KRW" {
			krw = &b.Rows[i]
		}
		if r.Base == "MYR" {
			t.Fatal("the ringgit 20 days old is listed")
		}
	}
	if krw == nil || !krw.Stale || strings.Join(b.Hidden, ",") != "MYR" {
		t.Fatalf("won %+v, hidden %v", krw, b.Hidden)
	}
	h, err := a.FxHistoryOf(ctx, "MYR", "PHP", "1m", "zh")
	noErr(t, err)
	if !h.NoData || len(h.Points) != 0 {
		t.Fatalf("ringgit's history: %+v", h)
	}
	st, err := a.FxAdminStatus(ctx)
	noErr(t, err)
	if strings.Join(st.Stale, ",") != "KRW" || len(st.StaleMajors) != 0 {
		t.Fatalf("status stale %v, majors %v", st.Stale, st.StaleMajors)
	}
}

func TestFxBackOffice(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	actor := adminActor(t)
	f, err := a.FxFetchNow(ctx, actor)
	noErr(t, err)
	if f.Kind != "manual" || !f.OK || f.Rows == 0 {
		t.Fatalf("fetched now: %+v", f)
	}
	if auditCount(t, "fx.fetch") == 0 {
		t.Fatal("fetch not in the audit log")
	}

	// currencies
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE fx_currencies SET shown=true, amounts=NULL,
			short = short - 'en', note = '{}' WHERE code IN ('PHP', 'TWD')`)
	})
	php := app.FxCurrencySet{Shown: true, Unit: 0, Short: map[string]string{"zh": "比索", "zh-Hant": "披索", "en": " Peso "}, Amounts: []float64{100, 1000}}
	for _, bad := range []app.FxCurrencySet{
		{Shown: true, Unit: 7},
		{Shown: true, Amounts: []float64{100, 50}},
		{Shown: true, Amounts: []float64{0, 50}},
		{Shown: true, Short: map[string]string{"xx": "?"}},
		{Shown: true, Short: map[string]string{"en": strings.Repeat("p", 21)}},
	} {
		wantCode(t, a.FxSaveCurrency(ctx, actor, "PHP", bad), "VALIDATION")
	}
	wantCode(t, a.FxSaveCurrency(ctx, actor, "USD", app.FxCurrencySet{Shown: false}), "VALIDATION")
	wantCode(t, a.FxSaveCurrency(ctx, actor, "XXX", app.FxCurrencySet{Shown: true}), "NOT_FOUND")
	noErr(t, a.FxSaveCurrency(ctx, actor, "php", php))
	list, err := a.FxCurrencyList(ctx, "en")
	noErr(t, err)
	for _, c := range list {
		if c.Code == "PHP" && (c.Short != "Peso" || len(c.In) != 2 || c.In[1] != 1000 || c.Out[0] != 100) {
			t.Fatalf("saved peso: %+v", c)
		}
	}
	// a currency turned off is not listed, nor charted
	noErr(t, a.FxSaveCurrency(ctx, actor, "TWD", app.FxCurrencySet{Shown: false}))
	b, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", Lang: "zh"})
	noErr(t, err)
	for _, r := range b.Rows {
		if r.Base == "TWD" {
			t.Fatal("a currency turned off is listed")
		}
	}
	_, err = a.FxHistoryOf(ctx, "TWD", "PHP", "1m", "zh")
	wantCode(t, err, "NOT_FOUND")
	if auditCount(t, "fx.currency") == 0 {
		t.Fatal("currency not in the audit log")
	}

	// countries: the list, no official line, the consular number
	bank := ""
	in := app.FxCountryIn{EntryOn: false, Codes: []string{"eur", "JPY", "EUR"}, Bank: &bank, Consular: "+63 2 0000 0000", Checked: "2026-12-25"}
	for _, bad := range []app.FxCountryIn{
		{Codes: strings.Split("USD,EUR,HKD,JPY,GBP,SGD,AUD,MYR,THB,VND,KRW,IDR,KHR,LAK,MMK,INR", ",")},
		{Codes: []string{"XXX"}},
		{Bank: func() *string { s := "bsp!"; return &s }()},
		{Consular: "call us"},
		{Checked: "yesterday"},
	} {
		wantCode(t, a.FxSaveCountry(ctx, actor, "PH", bad), "VALIDATION")
	}
	noErr(t, a.FxSaveCountry(ctx, actor, "ph", in))
	b, err = a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", Lang: "zh"})
	noErr(t, err)
	if b.EntryOn || len(b.Rows) != 2 || b.Rows[0].Base != "EUR" || b.Rows[1].Base != "JPY" || len(b.Official) != 0 ||
		b.Consular != "+63 2 0000 0000" || b.Checked != "2026-12-25" {
		t.Fatalf("PH as set: %+v", b)
	}
	cs, err := a.FxCountries(ctx)
	noErr(t, err)
	found := false
	for _, c := range cs {
		if c.Country == "PH" {
			found = true
			if !c.Custom || !c.BankSet || c.Bank != "" || c.EntryOn || len(c.Codes) != 2 {
				t.Fatalf("PH row: %+v", c)
			}
		}
		if c.Country == "TH" && (c.Custom || c.Bank != "BOT" || !c.EntryOn || len(c.Codes) == 0) {
			t.Fatalf("TH row: %+v", c)
		}
	}
	if !found || auditCount(t, "fx.country") == 0 {
		t.Fatal("PH not listed, or not in the audit log")
	}
	// back to the default list and bank
	noErr(t, a.FxSaveCountry(ctx, actor, "PH", app.FxCountryIn{EntryOn: true}))
	b, err = a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", Lang: "zh"})
	noErr(t, err)
	if !b.EntryOn || len(b.Rows) < 10 || len(b.Official) != 2 {
		t.Fatalf("PH by default again: %d rows, %d official", len(b.Rows), len(b.Official))
	}
	fs, err := a.FxFetches(ctx, 10, 0)
	noErr(t, err)
	if len(fs) == 0 || fs[0].Kind != "manual" {
		t.Fatalf("reads: %+v", fs)
	}
}
