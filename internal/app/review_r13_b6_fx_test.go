package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/fx"
)

// Review bea0966, batch 6: 汇率 (B53, F28-1).

// fxHook is an alert hook that answers with status and keeps what it was sent.
type fxHook struct {
	mu     sync.Mutex
	status int
	kinds  []string
}

func newFxHook(t *testing.T) *fxHook {
	t.Helper()
	h := &fxHook{status: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		h.mu.Lock()
		defer h.mu.Unlock()
		w.WriteHeader(h.status)
		if h.status == http.StatusOK {
			h.kinds = append(h.kinds, fmt.Sprint(m["kind"]))
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("FX_ALERT_WEBHOOK", srv.URL)
	return h
}

func (h *fxHook) answer(status int) {
	h.mu.Lock()
	h.status = status
	h.mu.Unlock()
}

func (h *fxHook) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.kinds)
}

func fxRead(t *testing.T, a *app.App) error {
	t.Helper()
	fxDue(t, a)
	_, err := a.FxFetchDue(context.Background())
	return err
}

// fxJumps has one money of the stub off by the factor on the day.
func fxJumps(ccy, day string, factor float64) {
	fx.SetStubTweak(func(d, c string, v float64) float64 {
		if c == ccy && d == day {
			return v * factor
		}
		return v
	})
}

func fxStoreIn(t *testing.T, cc string) {
	t.Helper()
	s := newStore(t, false)
	_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET country_code=$2 WHERE id=$1`, s.branchID, cc)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE branches SET country_code='PH' WHERE id=$1`, s.branchID)
		app.FxForgetForTest()
	})
	app.FxForgetForTest()
}

// B53-1: a source of only the latest prices, on a Saturday: read, nothing to
// keep, no failure and no alert; on Monday it goes on.
func TestR13FxWeekendIsNoFailure(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	hook := newFxHook(t)
	var mu sync.Mutex
	var at time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/latest.json" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(w, `{"timestamp":%d,"base":"USD","rates":{"PHP":64.17,"CNY":6.6921,"EUR":0.92}}`, at.Unix())
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(app.FxPublicForTest(srv.URL))
	t.Setenv("FX_SOURCE", "oxr")
	t.Setenv("FX_OXR_APP_ID", "k1")
	_, err := a.DB.Exec(ctx, `UPDATE fx_meta SET currencies_at = now(), fail_since = now() - interval '7 hours', tries = 3`)
	noErr(t, err)
	day, ok := fx.ParseDay(fxLastWeekday(0))
	if !ok {
		t.Fatal("no day")
	}
	sat := day
	for sat.Weekday() != time.Saturday {
		sat = sat.AddDate(0, 0, -1)
	}
	for i, x := range []struct {
		at   time.Time
		kept int
	}{{sat.Add(5 * time.Minute), 0}, {sat.Add(30 * time.Hour), 0}, {day.Add(6 * time.Hour), 3}} {
		mu.Lock()
		at = x.at
		mu.Unlock()
		noErr(t, fxRead(t, a))
		var tries, kept int
		var failing bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT tries, fail_since IS NOT NULL, (SELECT count(*) FROM fx_rates WHERE src='blend') FROM fx_meta`).Scan(&tries, &failing, &kept))
		if tries != 0 || failing || kept != x.kept {
			t.Fatalf("%d: tries %d failing %v kept %d", i, tries, failing, kept)
		}
	}
	if n := countOf(t, `SELECT count(*) FROM fx_fetches WHERE NOT ok`); n != 0 {
		t.Fatalf("%d failed reads", n)
	}
	if got := hook.got(); slices.Contains(got, "fx_fail") {
		t.Fatalf("alerts: %v", got)
	}
}

// B53-2, B53-9: a money the source has newly has its five years read, again
// later when that failed, not each minute.
func TestR13FxNewMoneysHistory(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	const code = "NZD"
	var row []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT to_jsonb(c) FROM fx_currencies c WHERE code=$1`, code).Scan(&row))
	_, err := a.DB.Exec(ctx, `DELETE FROM fx_currencies WHERE code=$1`, code)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.DB.Exec(context.Background(), `DELETE FROM fx_currencies WHERE code=$1`, code)
		noErr(t, err)
		_, err = a.DB.Exec(context.Background(), `INSERT INTO fx_currencies SELECT * FROM jsonb_populate_record(NULL::fx_currencies, $1)`, row)
		noErr(t, err)
	})
	_, err = a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_done = true`)
	noErr(t, err)
	noErr(t, fxRead(t, a))
	due := func() int {
		return countOf(t, `SELECT count(*) FROM fx_currencies WHERE history_due AND code=$1`, code)
	}
	if due() != 1 {
		t.Fatal("its history is not asked for")
	}

	var mu sync.Mutex
	asked := 0
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked++
		mu.Unlock()
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(broken.Close)
	t.Setenv("FX_SOURCE", "url")
	t.Setenv("FX_SOURCE_URL", broken.URL)
	turn := func(want time.Duration) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_next = now()`)
		noErr(t, err)
		if _, err := a.FxBackfillDue(ctx); err == nil {
			t.Fatal("read from a broken source")
		}
		mu.Lock()
		was := asked
		mu.Unlock()
		for range 3 { // the worker's next minutes
			_, err := a.FxBackfillDue(ctx)
			noErr(t, err)
		}
		mu.Lock()
		defer mu.Unlock()
		if asked != was {
			t.Fatalf("asked %d times more", asked-was)
		}
		var next time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT backfill_next FROM fx_meta`).Scan(&next))
		if math.Abs((time.Until(next) - want).Seconds()) > 30 {
			t.Fatalf("again in %v, want %v", time.Until(next), want)
		}
	}
	for _, want := range []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, time.Hour} {
		turn(want)
	}
	if n := countOf(t, `SELECT count(*) FROM fx_fetches WHERE kind='backfill' AND NOT ok`); n != 4 || due() != 1 {
		t.Fatalf("%d failures kept, due %d", n, due())
	}
	t.Setenv("FX_SOURCE", "stub")
	_, err = a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_next = now()`)
	noErr(t, err)
	_, err = a.FxBackfillDue(ctx)
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM fx_rates WHERE src='blend' AND ccy=$1 AND day < current_date - 1800`, code); n == 0 || due() != 0 {
		t.Fatalf("its history: %d prices of five years ago, due %d", n, due())
	}
	if n := countOf(t, `SELECT count(*) FROM fx_rates WHERE src='blend' AND ccy='AUD' AND day < current_date - 1800`); n != 0 {
		t.Fatal("the others' read again")
	}
	if n, err := a.FxBackfillDue(ctx); err != nil || n != 0 {
		t.Fatalf("nothing more is due: %d %v", n, err)
	}
}

// B53-3: the hook did not take an alert: told with the next read, once.
func TestR13FxAlertToldLater(t *testing.T) {
	a := fxReset(t)
	hook := newFxHook(t)
	noErr(t, fxRead(t, a))
	hook.answer(http.StatusBadGateway)
	fxJumps("SGD", fxLastWeekday(0), 1.1)
	noErr(t, fxRead(t, a))
	if n := countOf(t, `SELECT count(*) FROM fx_held WHERE status='pending' AND NOT told`); n != 1 || len(hook.got()) != 0 {
		t.Fatalf("waiting: %d, told %v", n, hook.got())
	}
	if n := countOf(t, `SELECT count(*) FROM fx_meta WHERE alerted ? 'held'`); n != 0 {
		t.Fatal("counted as told")
	}
	hook.answer(http.StatusOK)
	for range 3 {
		noErr(t, fxRead(t, a))
	}
	if got := hook.got(); len(got) != 1 || got[0] != "fx_held" {
		t.Fatalf("told: %v", got)
	}
	// another within the six hours is told after them, not never
	fx.SetStubTweak(func(d, c string, v float64) float64 {
		if (c == "SGD" || c == "THB") && d == fxLastWeekday(0) {
			return v * 1.1
		}
		return v
	})
	noErr(t, fxRead(t, a))
	if len(hook.got()) != 1 {
		t.Fatalf("told within the six hours: %v", hook.got())
	}
	_, err := a.DB.Exec(context.Background(), `UPDATE fx_meta SET alerted = jsonb_build_object('held', now() - interval '7 hours')`)
	noErr(t, err)
	for range 2 {
		noErr(t, fxRead(t, a))
	}
	if got := hook.got(); len(got) != 2 {
		t.Fatalf("told after them: %v", got)
	}
}

// B53-4: two reads, or two keys' reports, at once: neither fails.
func TestR13FxAtOnce(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	admin := adminActor(t)
	noErr(t, fxRead(t, a))
	day := fxLastWeekday(0)
	fxJumps("SGD", day, 1.1)
	for range 8 {
		_, err := a.DB.Exec(ctx, `TRUNCATE fx_held`)
		noErr(t, err)
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(func() { _, _ = a.FxFetchNow(ctx, admin) })
		}
		wg.Wait()
	}
	if n := countOf(t, `SELECT count(*) FROM fx_fetches WHERE NOT ok`); n != 0 {
		t.Fatalf("%d of the reads failed", n)
	}
	if n := countOf(t, `SELECT count(*) FROM fx_held WHERE status='pending'`); n != 1 {
		t.Fatalf("waiting: %d", n)
	}
	fx.SetStubTweak(nil)
	now := fxKept(t, a, "THB", day)
	k1, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"fx"}})
	k2, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"fx"}})
	for range 5 {
		_, err := a.DB.Exec(ctx, `TRUNCATE fx_held`)
		noErr(t, err)
		fxRested(t, a, k1)
		fxRested(t, a, k2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i, k := range []*app.OpsKey{k1, k2} {
			wg.Go(func() {
				_, errs[i] = a.FxOpsFix(ctx, k, app.FxFixIn{Ccy: "THB", Day: day, PerUSD: now * (1.01 + 0.01*float64(i)), Reason: "泰国央行牌价"})
			})
		}
		wg.Wait()
		noErr(t, errs[0])
		noErr(t, errs[1])
	}
}

// B53-7: prices kept by a read that failed after are shown at once.
func TestR13FxVersionWithThePrices(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	fxStoreIn(t, "PH")
	noErr(t, fxRead(t, a))
	board := func() float64 {
		t.Helper()
		b, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", Lang: "zh"})
		noErr(t, err)
		return b.Hero.V
	}
	was := board()
	_, err := a.DB.Exec(ctx, `CREATE OR REPLACE FUNCTION b6_boom() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'boom'; END $$;
		CREATE OR REPLACE TRIGGER b6_boom BEFORE INSERT ON fx_rates FOR EACH ROW WHEN (NEW.src <> 'blend') EXECUTE FUNCTION b6_boom()`)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.DB.Exec(context.Background(), `DROP TRIGGER IF EXISTS b6_boom ON fx_rates; DROP FUNCTION IF EXISTS b6_boom()`)
		noErr(t, err)
	})
	v := countOf(t, `SELECT version FROM fx_meta`)
	fxJumps("PHP", fxLastWeekday(0), 1.01)
	_, err = a.DB.Exec(ctx, `UPDATE fx_meta SET next_at = now()`)
	noErr(t, err)
	if _, err := a.FxFetchDue(ctx); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("the read did not fail: %v", err)
	}
	if now := countOf(t, `SELECT version FROM fx_meta`); now <= v {
		t.Fatalf("version %d, was %d", now, v)
	}
	app.FxForgetForTest()
	if now := board(); math.Abs(now/was-1.01) > 0.0001 {
		t.Fatalf("shown %v, was %v", now, was)
	}
}

// B53-11: a money that stopped for seven weeks is told against its last
// price. B53-14: a push that changes one waiting says it is held, and how
// many are.
func TestR13FxPushes(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	noErr(t, fxRead(t, a))
	k, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"fx"}})
	fxPushed(t, a, "MMK", nil)
	fxPushed(t, a, "THB", nil)
	day := fxLastWeekday(0)
	_, err := a.DB.Exec(ctx, `DELETE FROM fx_rates WHERE ccy='MMK'`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO fx_rates (src, ccy, day, per_usd) VALUES ('blend','MMK',$1,2100)`, fxLastWeekday(35))
	noErr(t, err)
	push := func(ccy string, v float64, held int, status string) {
		t.Helper()
		fxRested(t, a, k)
		out, err := a.FxOpsPush(ctx, k, app.FxPushIn{Day: day, Rates: []app.FxPushRate{{Ccy: ccy, PerUSD: v}}})
		noErr(t, err)
		if out.Held != held || out.Rates[0].Status != status {
			t.Fatalf("%s %v: %+v", ccy, v, out)
		}
		if n := countOf(t, `SELECT held FROM fx_fetches WHERE kind='push' ORDER BY id DESC LIMIT 1`); n != held {
			t.Fatalf("%s %v: the read says %d held", ccy, v, n)
		}
	}
	push("MMK", 210, 1, "held")
	push("MMK", 2150, 0, "saved") // 2.4% off
	thb := fxKept(t, a, "THB", fxLastWeekday(1))
	push("THB", thb*1.2, 1, "held")
	push("THB", thb*1.15, 1, "held")
	push("THB", thb*1.15, 1, "held")
}

// B53-10: the back office shows the list China's page has.
func TestR13FxChinasList(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	noErr(t, fxRead(t, a))
	fxStoreIn(t, "ID")
	fxStoreIn(t, "SG")
	b, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "CN", Lang: "zh"})
	noErr(t, err)
	rows, err := a.FxCountries(ctx)
	noErr(t, err)
	i := slices.IndexFunc(rows, func(r app.FxCountryRow) bool { return r.Country == "CN" })
	if i < 0 {
		t.Fatal("no China")
	}
	var page []string
	for _, r := range b.Rows {
		page = append(page, r.Base)
	}
	list := slices.DeleteFunc(slices.Clone(rows[i].Codes), func(c string) bool { return !slices.Contains(page, c) })
	slices.Sort(page)
	slices.Sort(list)
	if !slices.Equal(page, list) || !slices.Contains(page, "IDR") || !slices.Contains(rows[i].Codes, "SGD") {
		t.Fatalf("the page has %v, the back office %v", page, rows[i].Codes)
	}
}

// B53-12, B53-13: the first screen of a pair says who gave its prices and
// what they are not; a money without a price for 15 days has no pair in the
// sitemap.
func TestR13FxPushedPages(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	noErr(t, fxRead(t, a))
	_, err := a.FxBackfillDue(ctx)
	noErr(t, err)
	fxStoreIn(t, "MM")
	fxPushed(t, a, "MMK", map[string]string{"zh": "平台整理的参考价，来源：仰光市面牌价"})
	set := fxSetOf(t, a, "MMK")
	was := set.Note
	set.Note = map[string]string{"zh": "市面上实际能换到的可能差很多"}
	noErr(t, a.FxSaveCurrency(ctx, adminActor(t), "MMK", set))
	t.Cleanup(func() {
		set.Note = was
		noErr(t, a.FxSaveCurrency(context.Background(), adminActor(t), "MMK", set))
	})
	app.FxForgetForTest()
	s := seoApp(t)
	for uri, bank := range map[string]bool{"/rates/usd-mmk": false, "/rates/cny-mmk": true, "/rates/cny-php": true} {
		h := pageAt(t, s, uri)
		mine := strings.Contains(uri, "mmk")
		if h.Status != http.StatusOK || strings.Contains(h.Body, "frankfurter.dev") != bank || strings.Contains(h.Body, "仰光市面牌价") != mine ||
			strings.Contains(h.Body, "市面上实际能换到的可能差很多") != mine {
			t.Fatalf("%s: %d %s", uri, h.Status, h.Body)
		}
		if mine && strings.Contains(h.Tags(), "Frankfurter") {
			t.Fatalf("%s says its prices are the central banks': %s", uri, h.Tags())
		}
	}
	const pair = "https://order.test/rates/cny-mmk</loc>"
	if doc := sitemapDoc(t, s, "/sitemap-rates.xml"); !strings.Contains(doc, pair) {
		t.Fatal("not in the sitemap")
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM fx_rates WHERE ccy='MMK' AND day > current_date - 21`)
	noErr(t, err)
	app.FxForgetForTest()
	if h := pageAt(t, s, "/rates/cny-mmk"); !strings.Contains(h.Robots, "noindex") {
		t.Fatalf("three weeks old: %q", h.Robots)
	}
	if doc := sitemapDoc(t, s, "/sitemap-rates.xml"); strings.Contains(doc, "mmk") || !strings.Contains(doc, "/rates/cny-php</loc>") {
		t.Fatal("in the sitemap though its page is not to be listed")
	}
}

// F28-1: the big card shows no price of over 15 days ago either.
func TestR13FxOldHero(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	noErr(t, fxRead(t, a))
	_, err := a.FxBackfillDue(ctx)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `DELETE FROM fx_rates WHERE ccy='PHP' AND day > current_date - 20`)
	noErr(t, err)
	app.FxForgetForTest()
	b, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "PH", Lang: "zh"})
	noErr(t, err)
	if b.Hero != nil {
		t.Fatalf("the big card: %+v", b.Hero)
	}
}
