package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The market's last parts (docs/STORE_THEME_DESIGN.md §7.1, §8.6, §17.14):
// owners who ask to try new templates see which are coming and come first
// when the platform picks a trial's stores; the stores put on a trial are
// told; a listed template is "新" for 30 days and shows what the platform's
// checks measured on a phone; the platform sees a trial next to classic.
func TestStoreThemeMarketNew(t *testing.T) {
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	s := newStore(t, false)
	other := newStore(t, false) // newer: before s when nobody asked
	var ownerID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, s.ownerName).Scan(&ownerID))

	tm := app.Themes[0]
	tm.Key, tm.Version, tm.Name = "marketme", "0.1.0", "上新"
	app.Themes = append(app.Themes, tm)
	at := len(app.Themes) - 1
	clean := func() {
		for _, q := range []string{`DELETE FROM themes WHERE key = 'marketme'`,
			`DELETE FROM store_themes WHERE published->>'theme' = 'marketme' OR draft->>'theme' = 'marketme'`} {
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
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM theme_volunteers WHERE branch_id = ANY($1)`, []int64{s.branchID, other.branchID})
	})
	noErr(t, a.SyncThemes(ctx))

	// 抢先用新模板: off at first; the templates waiting for review are coming
	vol, err := a.ThemeVolunteer(ctx, s.branchID)
	noErr(t, err)
	if vol.On || !slices.Contains(vol.Coming, "marketme") || slices.Contains(vol.Coming, "classic") {
		t.Fatalf("not asked yet: %+v", vol)
	}
	order := func() (int, int, bool) {
		t.Helper()
		cands, err := a.AdminThemeCandidates(ctx, "marketme", "")
		noErr(t, err)
		si, oi := slices.IndexFunc(cands, func(c app.ThemeTrialCandidate) bool { return c.BranchID == s.branchID }),
			slices.IndexFunc(cands, func(c app.ThemeTrialCandidate) bool { return c.BranchID == other.branchID })
		if si < 0 || oi < 0 {
			t.Fatalf("both stores are candidates: %+v", cands)
		}
		return si, oi, cands[si].Volunteer
	}
	if si, oi, v := order(); si < oi || v {
		t.Fatalf("nobody asked: the newest first (%d, %d, %v)", si, oi, v)
	}
	noErr(t, a.SetThemeVolunteer(ctx, s.branchID, ownerID, true))
	noErr(t, a.SetThemeVolunteer(ctx, s.branchID, ownerID, true)) // again: nothing changes
	if vol, err = a.ThemeVolunteer(ctx, s.branchID); err != nil || !vol.On {
		t.Fatalf("asked: %+v %v", vol, err)
	}
	if si, oi, v := order(); si > oi || !v {
		t.Fatalf("the one who asked first (%d, %d, %v)", si, oi, v)
	}

	// passed with its report, on trial at s: s is told, the other not
	shot := "shots/marketme/T01.phone.orange.png"
	entry := map[string]any{"key": "marketme", "version": "0.1.0", "quick": false, "pass": true,
		"runs": []any{map[string]any{"fixture": "T01", "device": "phone", "shot": shot, "diffShot": ""}}, "found": []any{},
		"quality": map[string]any{"mobile": map[string]any{"perf": 88, "a11y": 96, "bp": 100, "lcp": 1830, "cls": 0.02, "failed": []any{}}}}
	_, err = a.AdminThemeReport(ctx, admin, "marketme", "0.1.0", themeReportZip(t, entry, shot))
	noErr(t, err)
	full := app.ThemeReviewInput{Pass: true, Checks: map[string]string{}}
	for _, c := range app.ThemeReviewChecks {
		full.Checks[c] = "ok"
	}
	noErr(t, a.AdminReviewTheme(ctx, admin, "marketme", "0.1.0", full))
	noErr(t, a.AdminTrialTheme(ctx, admin, "marketme", []int64{s.branchID}))
	noErr(t, a.AdminTrialTheme(ctx, admin, "marketme", []int64{s.branchID})) // again: not told twice
	if len(notes[s.branchID]) != 1 || !strings.Contains(notes[s.branchID][0], "「上新」") || !strings.Contains(notes[s.branchID][0], "试用") || len(notes[other.branchID]) != 0 {
		t.Fatalf("the trial's store is told once: %v", notes)
	}
	if vol, err = a.ThemeVolunteer(ctx, s.branchID); err != nil || slices.Contains(vol.Coming, "marketme") {
		t.Fatalf("on trial: no longer coming: %+v %v", vol, err)
	}

	entryOf := func(st *store) *app.ThemeMarketEntry {
		t.Helper()
		m, err := a.ThemeMarket(ctx, st.branchID)
		noErr(t, err)
		for i := range m {
			if m[i].Key == "marketme" {
				return &m[i]
			}
		}
		return nil
	}
	// on trial: tested, not new (not listed yet)
	if e := entryOf(s); e == nil || !e.Trial || e.New || e.ListedAt != nil || e.Tested == nil || e.Tested.Perf != 88 || e.Tested.LCP != 1830 || e.Tested.CLS != 0.02 {
		t.Fatalf("on trial in its market: %+v", e)
	}

	// the platform sees the trial next to classic's same 7 days
	d, err := a.AdminTheme(ctx, "marketme")
	noErr(t, err)
	week, err := a.AdminTheme(ctx, "classic")
	noErr(t, err)
	if d.ClassicWeek != week.Week {
		t.Fatalf("classic's week: %+v, not %+v", d.ClassicWeek, week.Week)
	}

	// listed: new for 30 days, in every market; classic never new
	noErr(t, a.AdminListTheme(ctx, admin, "marketme"))
	e := entryOf(other)
	if e == nil || !e.New || e.ListedAt == nil || e.Trial || e.Tested == nil || e.Tested.A11y != 96 {
		t.Fatalf("listed: %+v", e)
	}
	m, err := a.ThemeMarket(ctx, other.branchID)
	noErr(t, err)
	if m[0].Key != "classic" || m[0].New {
		t.Fatalf("classic is never new: %+v", m[0])
	}
	_, err = a.DB.Exec(ctx, `UPDATE themes SET listed_at = now() - interval '31 days' WHERE key = 'marketme'`)
	noErr(t, err)
	if e := entryOf(other); e == nil || e.New || e.ListedAt == nil {
		t.Fatalf("listed 31 days ago: %+v", e)
	}

	// off: asked no more
	noErr(t, a.SetThemeVolunteer(ctx, s.branchID, ownerID, false))
	if vol, err = a.ThemeVolunteer(ctx, s.branchID); err != nil || vol.On {
		t.Fatalf("off: %+v %v", vol, err)
	}
	if _, _, v := order(); v {
		t.Fatal("off: not marked any more")
	}
}
