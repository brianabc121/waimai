package app_test

import (
	"context"
	"encoding/json"
	"maps"
	"strconv"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Code review R11 (main 21f1e0c), batch 5: the store page's templates.

// b5Theme adds a template to the build for a test (a copy of classic) and
// has the server record it. With passed, it has its report and has passed
// review.
type b5Theme struct {
	key  string
	shot string
}

func newB5Theme(t *testing.T, key string, passed bool) b5Theme {
	t.Helper()
	ctx := context.Background()
	a := testApp
	tm := app.Themes[0]
	tm.Key, tm.Version, tm.Name = key, "0.1.0", "审查"+key
	app.Themes = append(app.Themes, tm)
	at := len(app.Themes) - 1
	clean := func() {
		for _, q := range []string{`DELETE FROM themes WHERE key = $1`, `DELETE FROM theme_alerts WHERE theme = $1`,
			`DELETE FROM store_themes WHERE published->>'theme' = $1 OR draft->>'theme' = $1`} {
			_, _ = a.DB.Exec(context.Background(), q, key)
		}
		_ = a.LoadThemePresets(context.Background())
	}
	clean()
	t.Cleanup(func() {
		app.Themes = app.Themes[:at]
		clean()
	})
	noErr(t, a.SyncThemes(ctx))
	x := b5Theme{key: key, shot: "shots/" + key + "/T01.phone.orange.png"}
	if passed {
		x.report(t, true, nil)
		x.pass(t)
	}
	return x
}

func (x b5Theme) entry(pass bool, more map[string]any) map[string]any {
	e := map[string]any{"key": x.key, "version": "0.1.0", "quick": false, "pass": pass,
		"runs": []any{map[string]any{"fixture": "T01", "device": "phone", "shot": x.shot, "diffShot": ""}}, "found": []any{}}
	maps.Copy(e, more)
	return e
}

func (x b5Theme) report(t *testing.T, pass bool, more map[string]any) *app.ThemeReportSaved {
	t.Helper()
	saved, err := testApp.AdminThemeReport(context.Background(), adminActor(t), x.key, "0.1.0", themeReportZip(t, x.entry(pass, more), x.shot))
	noErr(t, err)
	return saved
}

func (x b5Theme) pass(t *testing.T) {
	t.Helper()
	full := app.ThemeReviewInput{Pass: true, Checks: map[string]string{}}
	for _, c := range app.ThemeReviewChecks {
		full.Checks[c] = "ok"
	}
	noErr(t, testApp.AdminReviewTheme(context.Background(), adminActor(t), x.key, "0.1.0", full))
}

func (x b5Theme) row(t *testing.T) app.AdminThemeRow {
	t.Helper()
	d, err := testApp.AdminTheme(context.Background(), x.key)
	noErr(t, err)
	return d.AdminThemeRow
}

func (x b5Theme) state(t *testing.T) (state, before string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT state, state_before FROM themes WHERE key = $1`, x.key).Scan(&state, &before))
	return
}

func b5Owner(t *testing.T, s *store) app.Actor {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM users WHERE username=$1`, s.ownerName).Scan(&id))
	return app.Actor{Type: "staff", ID: id}
}

// B39-5, B39-13: a version that passed review and whose report is replaced
// by one that failed waits for review again: it goes on no trial and is
// listed for nobody. A report of a part of the checks (--only,
// --no-lighthouse) is not taken.
func TestReviewR11B5FailedReportAfterPassWaitsForReviewAgain(t *testing.T) {
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	s := newStore(t, false)
	x := newB5Theme(t, "r11b5rep", true)
	if r := x.row(t); r.Review != "passed" {
		t.Fatalf("passed with its report: %+v", r)
	}
	// the same version, checked again, did not pass
	saved := x.report(t, false, nil)
	if saved.Pass || !saved.ReviewBack {
		t.Fatalf("a failed report on a passed version: %+v; want it back to waiting", saved)
	}
	if r := x.row(t); r.Review != "waiting" {
		t.Fatalf("the review after the failed report: %q; want waiting", r.Review)
	}
	wantCode(t, a.AdminTrialTheme(ctx, admin, x.key, []int64{s.branchID}), "THEME_NOT_PASSED")
	wantCode(t, a.AdminListTheme(ctx, admin, x.key), "THEME_NOT_PASSED")
	// a report that passes does not pass the version by itself
	if saved := x.report(t, true, nil); !saved.Pass || saved.ReviewBack {
		t.Fatalf("a passing report: %+v", saved)
	}
	if r := x.row(t); r.Review != "waiting" {
		t.Fatalf("the review after a passing report: %q; want still waiting for a look", r.Review)
	}
	x.pass(t)
	// a passing report on a passed version leaves it passed
	if saved := x.report(t, true, map[string]any{"lighthouse": true, "only": nil}); saved.ReviewBack {
		t.Fatalf("a passing report sent a passed version back: %+v", saved)
	}
	if r := x.row(t); r.Review != "passed" {
		t.Fatalf("the review: %q; want passed", r.Review)
	}

	// a part of the checks is not a report to review by
	for name, more := range map[string]map[string]any{
		"only a few test stores": {"only": []any{"T01"}},
		"no quality scores":      {"lighthouse": false},
	} {
		_, err := a.AdminThemeReport(ctx, admin, x.key, "0.1.0", themeReportZip(t, x.entry(true, more), x.shot))
		wantCode(t, err, "THEME_REPORT_PART")
		if r := x.row(t); r.Review != "passed" || r.Report == nil {
			t.Fatalf("%s: the report refused changed what is kept: %+v", name, r)
		}
	}
}

// B39-7, B39-9, B39-14: blocking and unblocking a template tells the stores
// it is open to, not one whose trial the platform ended; the last store
// taken off a blocked template's trial ends the trial, so the template
// comes back as new, not as on trial with no store.
func TestReviewR11B5TrialEndedWhileBlocked(t *testing.T) {
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	on, off := newStore(t, false), newStore(t, false)
	x := newB5Theme(t, "r11b5trial", true)
	notes := map[int64][]string{}
	a.SendTap = func(from, to, kind, text, ex string, send func() error) error {
		if id, ok := strings.CutPrefix(to, "s_"); ok && strings.Contains(text, "审查"+x.key) {
			bid, _ := strconv.ParseInt(id, 10, 64)
			notes[bid] = append(notes[bid], text)
		}
		return send()
	}
	t.Cleanup(func() { a.SendTap = nil })

	noErr(t, a.AdminTrialTheme(ctx, admin, x.key, []int64{on.branchID, off.branchID}))
	for _, s := range []*store{on, off} {
		noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: x.key}))
		noErr(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", b5Owner(t, s)))
	}
	// the platform ends one store's trial: its guests see classic
	noErr(t, a.AdminEndTrial(ctx, admin, x.key, off.branchID))
	clear(notes)

	noErr(t, a.AdminBlockTheme(ctx, admin, x.key, "页面打不开"))
	if len(notes[on.branchID]) != 1 || !strings.Contains(notes[on.branchID][0], "暂时停用") {
		t.Fatalf("the store on trial is told of the block once: %q", notes[on.branchID])
	}
	if len(notes[off.branchID]) != 0 {
		t.Fatalf("the store whose trial ended is told of a block that changes nothing for it: %q", notes[off.branchID])
	}
	noErr(t, a.AdminUnblockTheme(ctx, admin, x.key))
	if len(notes[on.branchID]) != 2 || !strings.Contains(notes[on.branchID][1], "恢复") {
		t.Fatalf("the store on trial is told it is back: %q", notes[on.branchID])
	}
	if len(notes[off.branchID]) != 0 {
		t.Fatalf("the store whose trial ended is told its guests see its look again (they see classic): %q", notes[off.branchID])
	}

	// blocked again, and the last store taken off the trial
	noErr(t, a.AdminBlockTheme(ctx, admin, x.key, "又打不开"))
	noErr(t, a.AdminEndTrial(ctx, admin, x.key, on.branchID))
	if st, before := x.state(t); st != app.ThemeBlocked || before != app.ThemeNew {
		t.Fatalf("blocked with no store left on trial: %s, to come back as %s; want blocked, new", st, before)
	}
	clear(notes)
	noErr(t, a.AdminUnblockTheme(ctx, admin, x.key))
	if st, _ := x.state(t); st != app.ThemeNew {
		t.Fatalf("unblocked with no store on trial: %s; want new", st)
	}
	if len(notes) != 0 {
		t.Fatalf("stores told of a template open to none of them: %v", notes)
	}
	// it can go on trial again
	noErr(t, a.AdminTrialTheme(ctx, admin, x.key, []int64{on.branchID}))
	if st, _ := x.state(t); st != app.ThemeTrial {
		t.Fatalf("on trial again: %s", st)
	}
}

// B39-2, B39-10: a colour scheme the platform added through another server
// is known here when a look names it; one the platform put away is kept by
// the store painted with it and picked by nobody anew.
func TestReviewR11B5SchemesAddedElsewhereAndPutAway(t *testing.T) {
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	with, without := newStore(t, false), newStore(t, false)
	x := newB5Theme(t, "r11b5scheme", true)
	noErr(t, a.AdminListTheme(ctx, admin, x.key))
	tokens := maps.Clone(app.Themes[0].Presets[0].Tokens)
	tokens["brand"], tokens["accent"] = "#2B8A3E", "#a5480b"

	// added through another server: only the row is there
	app.ForgetThemePresetAsk()
	name, _ := json.Marshal(map[string]string{"zh": "森林绿", "en": "Forest"})
	tj, _ := json.Marshal(tokens)
	var elsewhere string
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO theme_presets (theme, name, tokens) VALUES ($1,$2,$3) RETURNING key`, x.key, name, tj).Scan(&elsewhere))
	look := app.ThemeLook{Theme: x.key, Preset: elsewhere}
	noErr(t, a.SaveThemeDraft(ctx, with.branchID, 0, "delivery", look))
	noErr(t, a.PublishTheme(ctx, with.branchID, 0, "delivery", b5Owner(t, with)))
	sf, err := a.Storefront(ctx, with.slug)
	noErr(t, err)
	if sf.Theme.Key != x.key || sf.Theme.Preset != elsewhere || !strings.EqualFold(sf.Theme.Tokens["brand"].(string), "#2b8a3e") {
		t.Fatalf("the guests' page with the scheme added elsewhere: %s %s %v", sf.Theme.Key, sf.Theme.Preset, sf.Theme.Tokens["brand"])
	}
	// a scheme there never was is still refused
	app.ForgetThemePresetAsk()
	wantCode(t, a.SaveThemeDraft(ctx, without.branchID, 0, "delivery", app.ThemeLook{Theme: x.key, Preset: "nosuch"}), "VALIDATION")

	// put away: the store painted with it keeps it, also in a new draft
	noErr(t, a.AdminSetThemePreset(ctx, admin, x.key, elsewhere, app.ThemePresetInput{Name: map[string]string{"zh": "森林绿", "en": "Forest"}, Hidden: true}))
	noErr(t, a.SaveThemeDraft(ctx, with.branchID, 0, "delivery", look))
	noErr(t, a.PublishTheme(ctx, with.branchID, 0, "delivery", b5Owner(t, with)))
	// nobody else picks it
	wantCode(t, a.SaveThemeDraft(ctx, without.branchID, 0, "delivery", look), "THEME_PRESET_GONE")
	// nor the same store on another channel, or once it has moved to another scheme
	wantCode(t, a.SaveThemeDraft(ctx, with.branchID, 0, "qr", look), "THEME_PRESET_GONE")
	noErr(t, a.SaveThemeDraft(ctx, with.branchID, 0, "delivery", app.ThemeLook{Theme: x.key}))
	noErr(t, a.PublishTheme(ctx, with.branchID, 0, "delivery", b5Owner(t, with)))
	wantCode(t, a.SaveThemeDraft(ctx, with.branchID, 0, "delivery", look), "THEME_PRESET_GONE")
}

// B39-4: a look is published, or gone back to, only on a template made for
// what the store sells now.
func TestReviewR11B5PublishChecksWhatTheStoreSells(t *testing.T) {
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	s := newStore(t, false)
	owner := b5Owner(t, s)
	x := newB5Theme(t, "r11b5kind", true)
	// a template for goods only
	for i := range app.Themes {
		if app.Themes[i].Key == x.key {
			app.Themes[i].Kinds = []string{"goods"}
		}
	}
	noErr(t, a.AdminListTheme(ctx, admin, x.key))
	look := app.ThemeLook{Theme: x.key}
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", look))
	noErr(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", owner))
	hist, err := a.ThemeHistory(ctx, s.branchID, 0, "delivery")
	noErr(t, err)
	if len(hist) == 0 {
		t.Fatal("the look published is kept")
	}
	was := hist[0].ID
	// back on classic, a draft of the template kept
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.DefaultLook("delivery")))
	noErr(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", owner))
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", look))
	// the store starts taking bookings
	_, err = a.DB.Exec(ctx, `UPDATE branches SET service_modes = array_append(service_modes, 'visit') WHERE id=$1`, s.branchID)
	noErr(t, err)
	wantCode(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", owner), "THEME_KIND")
	wantCode(t, a.RestoreTheme(ctx, s.branchID, 0, "delivery", was, owner), "THEME_KIND")
	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Theme.Key != app.Themes[0].Key {
		t.Fatalf("the guests' page: %s; want classic, which has where to book", sf.Theme.Key)
	}
}

// B39-12: an alert not read is listed before the 50 newest are cut.
func TestReviewR11B5UnreadAlertIsNotCutAway(t *testing.T) {
	ctx := context.Background()
	a := testApp
	x := newB5Theme(t, "r11b5alert", false)
	// one not read, two days old, and 55 read since
	_, err := a.DB.Exec(ctx, `INSERT INTO theme_alerts (theme, version, kind, hour, facts, at)
		VALUES ($1, '0.1.0', 'blocked', date_trunc('hour', now() - interval '2 days'), '{}', now() - interval '2 days')`, x.key)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO theme_alerts (theme, version, kind, hour, facts, at, read_at)
		SELECT $1, '0.1.0', 'conversion', date_trunc('hour', now()) - g * interval '1 hour', '{}', now() - g * interval '1 minute', now()
		FROM generate_series(1, 55) g`, x.key)
	noErr(t, err)
	list, err := a.AdminThemeAlerts(ctx)
	noErr(t, err)
	if len(list) == 0 || len(list) > 50 {
		t.Fatalf("%d alerts listed; want 50 at most", len(list))
	}
	found := false
	seenRead := false
	for _, al := range list {
		if al.ReadAt != nil {
			seenRead = true
			continue
		}
		if seenRead {
			t.Fatal("an alert not read is listed after one read")
		}
		if al.Theme == x.key && al.Kind == "blocked" {
			found = true
		}
	}
	if !found {
		t.Fatal("the alert not read, older than 50 read ones, is not listed")
	}
}

// B39-3: a look the head office locked stays the stores' own to fill in
// after the template's next version adds a setting: the locked look and the
// store's are compared as the template reads them today.
func TestReviewR11B5LockedLookAfterTheTemplateGrows(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	makati, bgc := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	for _, id := range []int64{makati, bgc} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, id)
		noErr(t, err)
	}
	app.SetThemeDev(true)
	starter := app.DevThemes[0]
	t.Cleanup(func() {
		app.DevThemes[0] = starter
		app.SetThemeDev(false)
	})
	// the looks published with the grown template are not left for the
	// other tests' LS14 to find once it is as it was
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM branch_hq_settings WHERE branch_id = ANY($1)`, `DELETE FROM store_themes WHERE branch_id = ANY($1)`} {
			_, _ = a.DB.Exec(context.Background(), q, []int64{makati, bgc})
		}
	})
	owner := app.Actor{Type: "staff", ID: c.boss.ID}
	look := func(items []any) app.ThemeLook {
		return app.ThemeLook{Theme: "starter", Preset: "default", Settings: map[string]any{"columns": "1"},
			Sections: []app.ThemeSection{
				{ID: "hello", Type: "hello", Settings: map[string]any{"title": "欢迎光临"}},
				{ID: "picks", Type: "picks", Settings: map[string]any{"items": items, "category": 0}},
				{ID: "goods", Type: "goods"},
			}}
	}
	locked := look([]any{})
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "theme_delivery", Mode: "lock", Value: app.SettingValue{Look: &locked}}}))
	_, err := a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	noErr(t, a.SaveThemeDraft(ctx, bgc, 0, "delivery", look([]any{201})))
	noErr(t, a.PublishTheme(ctx, bgc, 0, "delivery", owner))

	// the template's next version: one more setting of the page
	grown := starter
	grown.Settings = append(append([]app.ThemeSetting{}, starter.Settings...),
		app.ThemeSetting{ID: "r11b5_more", Type: "select", Options: []string{"a", "b"}, Default: "a"})
	app.DevThemes[0] = grown

	// the store's own picks are still its own
	noErr(t, a.SaveThemeDraft(ctx, bgc, 0, "delivery", look([]any{202, 203})))
	noErr(t, a.PublishTheme(ctx, bgc, 0, "delivery", owner))
	// what the head office locked is still locked
	other := look([]any{202, 203})
	other.Settings["columns"] = "2"
	wantCode(t, a.SaveThemeDraft(ctx, bgc, 0, "delivery", other), "HQ_SETTING")
	more := look([]any{202, 203})
	more.Settings["r11b5_more"] = "b"
	wantCode(t, a.SaveThemeDraft(ctx, bgc, 0, "delivery", more), "HQ_SETTING")
	// LS14 does not say every locked store has drifted
	bad, err := a.CheckHQPrices(ctx)
	noErr(t, err)
	for _, id := range []int64{makati, bgc} {
		if hasPrefix(bad, "LS14 store "+itoa(id)+" ") {
			t.Fatalf("LS14 on a store that changed nothing the head office locks: %v", bad)
		}
	}
	// the head office's next preview has nothing to set at them
	plan, err := a.HQSettingsPreview(ctx, boss, false)
	noErr(t, err)
	for _, l := range plan.Lines {
		if l.Key == "theme_delivery" && l.Action != "same" {
			t.Fatalf("the plan after the template grew: store %d %s; want same", l.BranchID, l.Action)
		}
	}
}
