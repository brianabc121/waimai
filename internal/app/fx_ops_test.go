package app_test

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/fx"
)

// 平台运营接口第四批上③ (docs/OPS_API_DESIGN.md §12): a key pushes the
// prices of a currency set to 接口推送 and reports wrong ones; the checks
// are the reads' own and a person confirms what waits. The prices are the
// stub's (fx.StubPrice) times a factor worked out here.

func fxSetOf(t *testing.T, a *app.App, code string) app.FxCurrencySet {
	t.Helper()
	all, err := a.FxCurrencySettings(context.Background())
	noErr(t, err)
	for _, c := range all {
		if c.Code == code {
			return c
		}
	}
	t.Fatalf("no %s", code)
	return app.FxCurrencySet{}
}

func fxPushed(t *testing.T, a *app.App, code string, note map[string]string) {
	t.Helper()
	ctx := context.Background()
	set := fxSetOf(t, a, code)
	set.Feed, set.PushNote = "push", note
	noErr(t, a.FxSaveCurrency(ctx, adminActor(t), code, set))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE fx_currencies SET feed='auto', push_note='{}' WHERE code=$1`, code)
		app.FxForgetForTest()
	})
}

func fxKept(t *testing.T, a *app.App, code, day string) float64 {
	t.Helper()
	var v float64
	noErr(t, a.DB.QueryRow(context.Background(), `SELECT per_usd FROM fx_rates WHERE src='blend' AND ccy=$1 AND day=$2`, code, day).Scan(&v))
	return v
}

// fxWeekdayFrom is the first weekday from today (UTC) plus n days.
func fxWeekdayFrom(n int) string {
	d := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, n)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, 1)
	}
	return fx.Day(d)
}

// fxRested lets a key push again at once (YY88: two a minute).
func fxRested(t *testing.T, a *app.App, k *app.OpsKey) {
	t.Helper()
	_, err := a.DB.Exec(context.Background(), `UPDATE ops_actions SET at = at - interval '2 minutes'
		WHERE key_id=$1 AND action IN ('fx.push', 'fx.fix') AND at > now() - interval '2 minutes'`, k.ID)
	noErr(t, err)
}

func TestFxOpsPush(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	actor := adminActor(t)
	_, err := a.FxFetchDue(ctx)
	noErr(t, err)
	k, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"fx"}})
	day, prev := fxLastWeekday(0), fxLastWeekday(1)

	// only a currency set to 接口推送 is pushed
	_, err = a.FxOpsPush(ctx, k, app.FxPushIn{Day: day, Rates: []app.FxPushRate{{Ccy: "MMK", PerUSD: 2100}}})
	ypCodeIs(t, err, "FX_NOT_PUSH")
	fxPushed(t, a, "MMK", map[string]string{"zh": "平台整理的参考价，来源：仰光市面牌价"})
	sat := time.Now().UTC().Truncate(24 * time.Hour)
	for sat.Weekday() != time.Saturday {
		sat = sat.AddDate(0, 0, -1)
	}
	for _, c := range []struct{ name, day, field string }{
		{"a Saturday", fx.Day(sat), "day"},
		{"a day to come", fxWeekdayFrom(2), "day"},
		{"too long ago", fxWeekdayFrom(-15), "day"},
		{"not a date", "26/12/2026", "day"},
	} {
		_, err := a.FxOpsPush(ctx, k, app.FxPushIn{Day: c.day, Rates: []app.FxPushRate{{Ccy: "MMK", PerUSD: 2100}}})
		if f := errDetailsOf(t, err, "VALIDATION"); f["field"] != c.field {
			t.Fatalf("%s: %v", c.name, f)
		}
	}
	for _, c := range []struct {
		name  string
		rates []app.FxPushRate
		field string
	}{
		{"none", nil, "rates"},
		{"twice", []app.FxPushRate{{Ccy: "MMK", PerUSD: 2100}, {Ccy: "mmk", PerUSD: 2101}}, "rates[1].ccy"},
		{"no price", []app.FxPushRate{{Ccy: "MMK"}}, "rates[0].per_usd"},
		{"not a currency", []app.FxPushRate{{Ccy: "MM"}}, "rates[0].ccy"},
		{"none such", []app.FxPushRate{{Ccy: "QQQ", PerUSD: 1}}, "rates[0].ccy"},
	} {
		_, err := a.FxOpsPush(ctx, k, app.FxPushIn{Day: day, Rates: c.rates})
		if f := errDetailsOf(t, err, "VALIDATION"); f["field"] != c.field {
			t.Fatalf("%s: %v", c.name, f)
		}
	}

	// 5% from the trading day before: below the 8% of a money not major, kept
	before := fxKept(t, a, "MMK", prev)
	v := math.Round(before*1.05*100) / 100
	out, err := a.FxOpsPush(ctx, k, app.FxPushIn{Day: day, Rates: []app.FxPushRate{{Ccy: "MMK", PerUSD: v}}, SourceNote: "仰光市面"})
	noErr(t, err)
	if out.Saved != 1 || out.Held != 0 || len(out.Rates) != 1 || out.Rates[0].Status != "saved" || fxKept(t, a, "MMK", day) != v {
		t.Fatalf("pushed: %+v, kept %v", out, fxKept(t, a, "MMK", day))
	}
	// the same again: nothing new
	out, err = a.FxOpsPush(ctx, k, app.FxPushIn{Day: day, Rates: []app.FxPushRate{{Ccy: "MMK", PerUSD: v}}})
	noErr(t, err)
	if out.Saved != 0 || out.Rates[0].Status != "same" {
		t.Fatalf("again: %+v", out)
	}
	// two a minute
	_, err = a.FxOpsPush(ctx, k, app.FxPushIn{Day: day, Rates: []app.FxPushRate{{Ccy: "MMK", PerUSD: v}}})
	if f := errDetailsOf(t, err, "OPS_LIMIT"); f["limit"] != "fx_minute" {
		t.Fatalf("a third in a minute: %v", f)
	}
	fxRested(t, a, k)

	// the hourly read leaves a pushed currency (YY81)
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	if fxKept(t, a, "MMK", day) != v {
		t.Fatalf("the read wrote over the pushed price: %v", fxKept(t, a, "MMK", day))
	}
	// the page says where it is from
	b, err := a.FxBoardOf(ctx, app.FxBoardIn{Country: "MM", Lang: "zh"})
	noErr(t, err)
	if b.Pushed["MMK"] != "平台整理的参考价，来源：仰光市面牌价" {
		t.Fatalf("the board's line: %+v", b.Pushed)
	}

	// 50% up: held as the key's, the page keeps the price before (YY83)
	jumped := math.Round(before*1.5*100) / 100
	out, err = a.FxOpsPush(ctx, k, app.FxPushIn{Day: day, Rates: []app.FxPushRate{{Ccy: "MMK", PerUSD: jumped}}})
	noErr(t, err)
	if out.Held != 1 || out.Rates[0].Status != "held" || fxKept(t, a, "MMK", day) != v {
		t.Fatalf("jumped: %+v", out)
	}
	held, err := a.FxHeldList(ctx)
	noErr(t, err)
	i := slices.IndexFunc(held, func(h app.FxHeld) bool { return h.Ccy == "MMK" && h.Status == "pending" })
	if i < 0 || held[i].Kind != "push" || held[i].Key != k.Name || held[i].PrevDay != prev || math.Abs(held[i].Jump-0.5) > 0.01 {
		t.Fatalf("held: %+v", held)
	}
	mine, more, err := a.FxOpsHeld(ctx, k, "pending", 0)
	noErr(t, err)
	if more || len(mine) != 1 || mine[0].ID != held[i].ID {
		t.Fatalf("the key's held: %+v", mine)
	}
	// a person confirms it; the key could not
	noErr(t, a.FxDecideHeld(ctx, actor, held[i].ID, true))
	if fxKept(t, a, "MMK", day) != jumped {
		t.Fatalf("confirmed: %v", fxKept(t, a, "MMK", day))
	}

	// what was pushed is in the reads' list
	fs, err := a.FxFetches(ctx, 50, 0)
	noErr(t, err)
	n := 0
	for _, f := range fs {
		if f.Kind == "push" && f.Key == k.Name {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("three pushes recorded, got %d: %+v", n, fs)
	}

	// a pushed currency without a price for over four trading days (YY85)
	fxPushed(t, a, "KHR", nil)
	_, err = a.DB.Exec(ctx, `DELETE FROM fx_rates WHERE ccy='KHR'`)
	noErr(t, err)
	st, err := a.FxAdminStatus(ctx)
	noErr(t, err)
	if !slices.Contains(st.StalePushed, "KHR") || slices.Contains(st.StalePushed, "MMK") {
		t.Fatalf("stale pushed: %v", st.StalePushed)
	}
}

func TestFxOpsFix(t *testing.T) {
	a := fxReset(t)
	ctx := context.Background()
	actor := adminActor(t)
	_, err := a.FxFetchDue(ctx)
	noErr(t, err)
	k, _ := opsKey(t, app.OpsKeyInput{Perms: []string{"fx"}})
	prev := fxLastWeekday(1)
	kept := fxKept(t, a, "EUR", prev)

	for _, c := range []struct {
		name  string
		in    app.FxFixIn
		field string
	}{
		{"no reason", app.FxFixIn{Ccy: "EUR", Day: prev, PerUSD: kept * 1.01}, "reason"},
		{"the dollar", app.FxFixIn{Ccy: "USD", Day: prev, PerUSD: 1, Reason: "x"}, "ccy"},
		{"a day to come", app.FxFixIn{Ccy: "EUR", Day: fxWeekdayFrom(2), PerUSD: 1, Reason: "x"}, "day"},
	} {
		_, err := a.FxOpsFix(ctx, k, c.in)
		if f := errDetailsOf(t, err, "VALIDATION"); f["field"] != c.field {
			t.Fatalf("%s: %v", c.name, f)
		}
	}
	_, err = a.FxOpsFix(ctx, k, app.FxFixIn{Ccy: "EUR", Day: prev, PerUSD: kept, Reason: "欧洲央行当天的参考价"})
	ypCodeIs(t, err, "NO_CHANGE")

	// a 1% fix of an automatic currency: held whatever it is (YY84)
	right := math.Round(kept*1.01*1e6) / 1e6
	h, err := a.FxOpsFix(ctx, k, app.FxFixIn{Ccy: "eur", Day: prev, PerUSD: right, Reason: "欧洲央行当天的参考价是这个"})
	noErr(t, err)
	if h.Kind != "fix" || h.Status != "pending" || h.Key != k.Name || h.PrevDay != prev || h.PrevPerUSD != kept ||
		math.Abs(h.Jump-0.01) > 0.001 || h.Reason != "欧洲央行当天的参考价是这个" || fxKept(t, a, "EUR", prev) != kept {
		t.Fatalf("fix held: %+v", h)
	}
	// the reads leave the day while a person is asked, and after
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	mine, _, err := a.FxOpsHeld(ctx, k, "", 0)
	noErr(t, err)
	if len(mine) != 1 || mine[0].Status != "pending" {
		t.Fatalf("the fix after a read: %+v", mine)
	}
	noErr(t, a.FxDecideHeld(ctx, actor, h.ID, true))
	if fxKept(t, a, "EUR", prev) != right {
		t.Fatalf("fixed: %v", fxKept(t, a, "EUR", prev))
	}
	fxRested(t, a, k)
	fxDue(t, a)
	_, err = a.FxFetchDue(ctx)
	noErr(t, err)
	if fxKept(t, a, "EUR", prev) != right {
		t.Fatalf("the read wrote over the fix: %v", fxKept(t, a, "EUR", prev))
	}

	// a second report of a day replaces the one waiting
	day := fxLastWeekday(0)
	now := fxKept(t, a, "THB", day)
	first, err := a.FxOpsFix(ctx, k, app.FxFixIn{Ccy: "THB", Day: day, PerUSD: now * 1.02, Reason: "泰国央行牌价"})
	noErr(t, err)
	second, err := a.FxOpsFix(ctx, k, app.FxFixIn{Ccy: "THB", Day: day, PerUSD: now * 1.03, Reason: "泰国央行牌价（更正）"})
	noErr(t, err)
	replaced, _, err := a.FxOpsHeld(ctx, k, "replaced", 0)
	noErr(t, err)
	if len(replaced) != 1 || replaced[0].ID != first.ID || second.Status != "pending" {
		t.Fatalf("replaced: %+v", replaced)
	}
	// discarded: the price stays
	noErr(t, a.FxDecideHeld(ctx, actor, second.ID, false))
	if fxKept(t, a, "THB", day) != now {
		t.Fatalf("discarded, kept %v", fxKept(t, a, "THB", day))
	}
}
