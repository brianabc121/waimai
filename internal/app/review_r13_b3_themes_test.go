package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966 B38…-6: one address that makes up broken pages counts three
// times over the two hours the watch looks at, whichever servers it told and
// though they were started again; it does not switch a template off with four
// real guests.
func TestR13ThemeOneFaker(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	tm := app.Themes[0]
	tm.Key, tm.Version, tm.Name = "fakeme", "0.1.0", "一个人"
	app.Themes = append(app.Themes, tm)
	at := len(app.Themes) - 1
	clean := func() {
		for _, q := range []string{`DELETE FROM theme_stats_hourly WHERE theme = 'fakeme'`, `DELETE FROM theme_bad_opens WHERE theme = 'fakeme'`,
			`DELETE FROM theme_alerts WHERE theme = 'fakeme'`,
			`DELETE FROM themes WHERE key = 'fakeme'`} {
			_, _ = a.DB.Exec(context.Background(), q)
		}
	}
	clean()
	t.Cleanup(func() {
		app.Themes = app.Themes[:at]
		clean()
	})
	noErr(t, a.SyncThemes(ctx))
	_, err := a.DB.Exec(ctx, `UPDATE themes SET state = 'listed', state_before = 'listed', listed_version = '0.1.0', listed_at = now() WHERE key = 'fakeme'`)
	noErr(t, err)

	hour := time.Now().UTC().Truncate(time.Hour)
	tell := func(st *app.ThemeStats, opens, bad int, from string) {
		st.NoteFrom(app.ThemeBeacon{Entries: []app.ThemeBeaconEntry{{Theme: "fakeme", Version: "0.1.0", Opens: opens, Fallbacks: bad}}}, from)
	}
	for _, when := range []time.Time{hour.Add(-30 * time.Minute), hour.Add(5 * time.Minute)} {
		// two servers, each started again within the hour
		for range 4 {
			st := a.NewThemeStats(t.Logf)
			st.Now = func() time.Time { return when }
			for range 3 {
				tell(st, 50, 0, "203.0.113.200") // guests with nothing to tell of
			}
			for range 5 {
				tell(st, 1, 1, "198.51.100.66")
			}
			noErr(t, st.Flush(ctx))
		}
	}
	st := a.NewThemeStats(t.Logf)
	st.Now = func() time.Time { return hour.Add(6 * time.Minute) }
	for _, from := range []string{"203.0.113.1", "203.0.113.2", "203.0.113.3", "203.0.113.4"} {
		tell(st, 1, 1, from)
	}
	noErr(t, st.Flush(ctx))
	if n := countOf(t, `SELECT coalesce(max(n), 0) FROM theme_bad_opens WHERE theme='fakeme'`); n != 3 {
		t.Fatalf("one address in an hour: %d times", n)
	}
	// 1,244 opens, 44 of them broken; five addresses, 4 + 3 broken as counted:
	// 0.6%. The platform is told and looks, nothing is switched off
	n, err := a.ThemeWatchAt(ctx, hour.Add(10*time.Minute))
	noErr(t, err)
	d, err := a.AdminTheme(ctx, "fakeme")
	noErr(t, err)
	if n != 1 || d.State != app.ThemeListed || countOf(t, `SELECT count(*) FROM theme_alerts WHERE theme='fakeme' AND kind='few_sources'`) != 1 {
		t.Fatalf("switched off by one: %d alerts, %s", n, d.State)
	}
	// the addresses are not kept past the hours watched, nor as they are
	_, err = a.ThemeWatchAt(ctx, hour.Add(3*time.Hour))
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM theme_bad_opens WHERE theme='fakeme'`); n != 0 {
		t.Fatalf("%d addresses kept", n)
	}
}
