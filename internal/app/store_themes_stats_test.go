package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A store template once stores show it (docs/STORE_THEME_DESIGN.md §9,
// §17.13): the pages' counts kept by hour, what makes no sense left out; a
// template more than 1% of whose 200 or more opens broke blocked by the
// watch (the stores show classic, their owners are told, the platform is
// told), not again for the hours before once unblocked; a drop from the cart
// to checkout told but not blocked; the platform's numbers.
func TestStoreThemeWatch(t *testing.T) {
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	s := newStore(t, false)
	var ownerID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, s.ownerName).Scan(&ownerID))
	owner := app.Actor{Type: "staff", ID: ownerID}

	tm := app.Themes[0]
	tm.Key, tm.Version, tm.Name = "watchme", "0.1.0", "盯着"
	app.Themes = append(app.Themes, tm)
	at := len(app.Themes) - 1
	clean := func() {
		for _, q := range []string{`DELETE FROM theme_stats_hourly WHERE theme = 'watchme'`, `DELETE FROM themes WHERE key = 'watchme'`,
			`DELETE FROM store_themes WHERE published->>'theme' = 'watchme' OR draft->>'theme' = 'watchme'`} {
			_, _ = a.DB.Exec(context.Background(), q)
		}
	}
	clean()
	notes := map[int64][]string{}
	a.SendTap = func(from, to, kind, text, ex string, send func() error) error {
		if strings.HasPrefix(to, "s_") && strings.Contains(text, "模板") {
			var bid int64
			for _, c := range to[2:] {
				bid = bid*10 + int64(c-'0')
			}
			notes[bid] = append(notes[bid], text)
		}
		return send()
	}
	t.Cleanup(func() {
		a.SendTap = nil
		app.Themes = app.Themes[:at]
		clean()
	})
	noErr(t, a.SyncThemes(ctx))
	_, err := a.DB.Exec(ctx, `UPDATE themes SET state = 'listed', state_before = 'listed', listed_version = '0.1.0', listed_at = now() WHERE key = 'watchme'`)
	noErr(t, err)
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "watchme"}))
	noErr(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", owner))
	guest := func() string {
		t.Helper()
		sf, err := a.Storefront(ctx, s.slug)
		noErr(t, err)
		return sf.Theme.Key
	}
	if k := guest(); k != "watchme" {
		t.Fatalf("its guests see %s", k)
	}

	// the counts: by hour, what makes no sense left out
	hour := time.Now().UTC().Truncate(time.Hour)
	st := a.NewThemeStats(t.Logf)
	st.Now = func() time.Time { return hour.Add(-30 * time.Minute) }
	e := app.ThemeBeaconEntry{Theme: "watchme", Version: "0.1.0", Opens: 50, Fallbacks: 1, Adds: 20, Checkouts: 10, MS: []int{200, 800, 1200, 2600, 999999}}
	if n := st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{e,
		{Theme: "watchme", Version: "0.0.9", Opens: 5}, // a page open since before the deploy
		{Theme: "nosuch", Opens: 5},
		{Theme: "watchme", Opens: 51},         // more than a beacon tells of
		{Theme: "watchme", Opens: 2, Adds: 3}, // more added than opened
		{Theme: "watchme", Opens: 0},
	}}, "203.0.113.1"); n != 1 {
		t.Fatalf("counted %d entries", n)
	}
	noErr(t, st.Flush(ctx))
	noErr(t, st.Flush(ctx)) // nothing more to write
	e.MS = nil
	st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{e}}, "203.0.113.2")
	e.Version = "" // the build's version
	st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{e}}, "203.0.113.3")
	noErr(t, st.Flush(ctx))
	var opens, fallbacks, adds, checkouts int
	var ms []int32
	noErr(t, a.DB.QueryRow(ctx, `SELECT opens, fallbacks, adds, checkouts, ms FROM theme_stats_hourly WHERE theme = 'watchme' AND version = '0.1.0' AND hour = $1`,
		hour.Add(-time.Hour)).Scan(&opens, &fallbacks, &adds, &checkouts, &ms))
	// 200 in the first bucket (≤250), 800 ≤1000, 1200 ≤1500, 2600 ≤3000, 999999 dropped
	want := []int32{1, 0, 0, 1, 1, 0, 0, 1, 0, 0, 0, 0}
	if opens != 150 || fallbacks != 3 || adds != 60 || checkouts != 30 || len(ms) != len(want) {
		t.Fatalf("the hour's row: %d opens, %d fallbacks, %d adds, %d checkouts, ms %v", opens, fallbacks, adds, checkouts, ms)
	}
	for i := range want {
		if ms[i] != want[i] {
			t.Fatalf("first screen buckets %v, want %v", ms, want)
		}
	}

	// the watch: under 200 opens, nothing
	now := hour.Add(10 * time.Minute)
	n, err := a.ThemeWatchAt(ctx, now)
	noErr(t, err)
	if n != 0 || guest() != "watchme" {
		t.Fatalf("150 opens, 2%% broken: %d alerts, guests see %s", n, guest())
	}
	// 50 more this hour, none broken: 200 opens, 3 broken (1.5%), over the
	// line. But the broken ones came from 3 addresses: anyone can send the
	// page's beacon, so so few switch nothing off; the platform is told
	// (review 21f1e0c B31+B32-2, B39-1)
	st.Now = func() time.Time { return now }
	st.Note(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{{Theme: "watchme", Version: "0.1.0", Opens: 50, Adds: 10, Checkouts: 5}}})
	noErr(t, st.Flush(ctx))
	n, err = a.ThemeWatchAt(ctx, now)
	noErr(t, err)
	if n != 1 || guest() != "watchme" {
		t.Fatalf("200 opens, 1.5%% broken from 3 addresses: %d alerts, guests see %s", n, guest())
	}
	d, err := a.AdminTheme(ctx, "watchme")
	noErr(t, err)
	if d.State == app.ThemeBlocked || len(d.Alerts) != 1 || d.Alerts[0].Kind != "few_sources" || d.Alerts[0].Facts["bad"] != float64(3) ||
		d.Alerts[0].Facts["sources"] != float64(3) || d.Alerts[0].Facts["need"] != float64(5) || !strings.Contains(d.Alerts[0].Text(), "只来自 3 个网络地址") {
		t.Fatalf("too few addresses: %s, %+v", d.State, d.Alerts)
	}
	if len(notes[s.branchID]) != 0 {
		t.Fatalf("the owner told of a template still on: %q", notes[s.branchID])
	}
	if n, err := a.ThemeWatchAt(ctx, now); err != nil || n != 0 {
		t.Fatalf("told again within the hour: %d %v", n, err)
	}
	// one address telling of many broken pages is still one, and so are two
	// addresses of one IPv6 /64
	for range 4 {
		st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{{Theme: "watchme", Opens: 1, Errors: 1, Fallbacks: 1}}}, "203.0.113.1")
	}
	st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{{Theme: "watchme", Opens: 1, Fallbacks: 1}}}, "2001:db8:1:2::a")
	st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{{Theme: "watchme", Opens: 1, Fallbacks: 1}}}, "2001:db8:1:2::b")
	noErr(t, st.Flush(ctx))
	if n, err := a.ThemeWatchAt(ctx, now); err != nil || n != 0 || guest() != "watchme" {
		t.Fatalf("206 opens, 9 broken from 2 addresses this hour: %d %v, guests see %s", n, err, guest())
	}
	// broken pages from 5 addresses in the hour: 210 opens, 13 broken — blocked
	for _, from := range []string{"198.51.100.7", "198.51.100.8", "198.51.100.9", "2001:db8:9::1"} {
		st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{{Theme: "watchme", Opens: 1, Fallbacks: 1}}}, from)
	}
	noErr(t, st.Flush(ctx))
	n, err = a.ThemeWatchAt(ctx, now)
	noErr(t, err)
	if n != 1 || guest() != "classic" {
		t.Fatalf("210 opens, 13 broken from 6 addresses: %d alerts, guests see %s", n, guest())
	}
	d, err = a.AdminTheme(ctx, "watchme")
	noErr(t, err)
	if d.State != app.ThemeBlocked || !d.BlockedAuto || !strings.Contains(d.BlockedReason, "自动停用") || !strings.Contains(d.BlockedReason, "210 次打开里 13 次") {
		t.Fatalf("blocked by the watch: %+v", d.AdminThemeRow)
	}
	var told *app.ThemeAlert
	for i := range d.Alerts {
		if d.Alerts[i].Kind == "blocked" {
			told = &d.Alerts[i]
		}
	}
	if len(d.Alerts) != 2 || told == nil || told.Facts["opens"] != float64(210) || told.Facts["bad"] != float64(13) ||
		told.Facts["stores"] != float64(1) || !strings.Contains(told.Text(), "盯着（watchme） 0.1.0 自动停用") {
		t.Fatalf("the platform told: %+v", d.Alerts)
	}
	if got := notes[s.branchID]; len(got) != 1 || !strings.Contains(got[0], "「盯着」") || !strings.Contains(got[0], "暂时停用") {
		t.Fatalf("the owner told: %q", got)
	}
	chans, err := a.StoreThemes(ctx, s.branchID, 0)
	noErr(t, err)
	if chans[0].Published.Theme != "watchme" || !chans[0].Closed {
		t.Fatalf("the owner's look kept: %+v", chans[0])
	}
	// looked at again: nothing new
	if n, err := a.ThemeWatchAt(ctx, now); err != nil || n != 0 || len(notes[s.branchID]) != 1 {
		t.Fatalf("again: %d %v, %d notes", n, err, len(notes[s.branchID]))
	}

	// unblocked: the owner told it is back; the hours it broke in do not count again
	noErr(t, a.AdminUnblockTheme(ctx, admin, "watchme"))
	if got := notes[s.branchID]; len(got) != 2 || !strings.Contains(got[1], "恢复了") {
		t.Fatalf("the owner told it is back: %q", got)
	}
	if n, err := a.ThemeWatchAt(ctx, now); err != nil || n != 0 || guest() != "watchme" {
		t.Fatalf("unblocked: the watch blocked it again on the same hours (%d, %v)", n, err)
	}
	// a person blocking it tells the owner once, whatever the reason said after
	noErr(t, a.AdminBlockTheme(ctx, admin, "watchme", "the cart bar hides the goods"))
	noErr(t, a.AdminBlockTheme(ctx, admin, "watchme", "the cart bar hides the last goods"))
	if got := notes[s.branchID]; len(got) != 3 || !strings.Contains(got[2], "暂时停用") {
		t.Fatalf("blocked by a person: %q", got)
	}
	if d, _ := a.AdminTheme(ctx, "watchme"); d.BlockedAuto {
		t.Fatal("blocked by a person is not the watch's")
	}
	noErr(t, a.AdminUnblockTheme(ctx, admin, "watchme"))

	// the cart to checkout: the hour before 50% (30 of 60), the same hour a
	// week before 50% — nothing; 25% this week — told, not blocked
	weekAgo := hour.Add(-time.Hour - 7*24*time.Hour)
	_, err = a.DB.Exec(ctx, `INSERT INTO theme_stats_hourly (theme, version, hour, opens, adds, checkouts) VALUES ('watchme', '0.0.9', $1, 100, 40, 20)`, weekAgo)
	noErr(t, err)
	if n, err := a.ThemeWatchAt(ctx, now); err != nil || n != 0 {
		t.Fatalf("the same conversion: %d %v", n, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE theme_stats_hourly SET checkouts = 15 WHERE theme = 'watchme' AND hour = $1`, hour.Add(-time.Hour))
	noErr(t, err)
	if n, err := a.ThemeWatchAt(ctx, now); err != nil || n != 1 || guest() != "watchme" {
		t.Fatalf("half the conversion: %d %v, guests see %s", n, err, guest())
	}
	if n, err := a.ThemeWatchAt(ctx, now); err != nil || n != 0 {
		t.Fatalf("told once: %d %v", n, err)
	}
	alerts, err := a.AdminThemeAlerts(ctx)
	noErr(t, err)
	var conv *app.ThemeAlert
	for i := range alerts {
		if alerts[i].Theme == "watchme" && alerts[i].Kind == "conversion" {
			conv = &alerts[i]
		}
	}
	if conv == nil || conv.Facts["drop"] != float64(50) || !strings.Contains(conv.Text(), "25.0%") || !strings.Contains(conv.Text(), "只提醒") {
		t.Fatalf("the drop told: %+v", conv)
	}
	noErr(t, a.ReadThemeAlert(ctx, admin, conv.ID))
	wantCode(t, a.ReadThemeAlert(ctx, admin, -1), "NOT_FOUND")

	// the platform's numbers: the last 7 days, all versions
	list, err := a.AdminThemes(ctx)
	noErr(t, err)
	w := list[at].Week
	if list[at].Key != "watchme" || w.Opens != 210 || w.Errors != 4 || w.Fallbacks != 13 || w.Adds != 70 || w.Checkouts != 20 || w.P75 == 0 {
		t.Fatalf("the week: %+v", list[at])
	}
	d, err = a.AdminTheme(ctx, "watchme")
	noErr(t, err)
	var days int
	for _, day := range d.Days {
		days += day.Opens
	}
	if days != 210 || len(d.Days) == 0 {
		t.Fatalf("by day: %+v", d.Days)
	}
}
