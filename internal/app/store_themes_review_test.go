package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// themeReportZip is a report as CI keeps it: theme-report.json and the
// screenshots it names, in a folder of the zip.
func themeReportZip(t *testing.T, entry map[string]any, shots ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	rep, err := json.Marshal(map[string]any{"at": "2026-12-20T15:00:00Z", "quick": false, "themes": []any{entry},
		"classic": map[string]any{"phone": map[string]any{"performance": 95}}})
	noErr(t, err)
	w, err := zw.Create("theme-report/theme-report.json")
	noErr(t, err)
	_, err = w.Write(rep)
	noErr(t, err)
	img := image.NewRGBA(image.Rect(0, 0, 39, 84))
	for x := 0; x < 39; x++ {
		img.Set(x, x, color.RGBA{200, 30, 30, 255})
	}
	for _, p := range shots {
		w, err := zw.Create("theme-report/" + p)
		noErr(t, err)
		noErr(t, png.Encode(w, img))
	}
	noErr(t, zw.Close())
	return buf.Bytes()
}

// The platform's review of a template (docs/STORE_THEME_DESIGN.md §8.5,
// §8.6, §10): in the build but closed until reviewed with its report, then
// on trial at a few stores, listed for all, blocked back to classic; a new
// version of a listed one is open at once and waits to be looked over.
func TestStoreThemeReview(t *testing.T) {
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	trying, other := newStore(t, false), newStore(t, false)
	var ownerID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, trying.ownerName).Scan(&ownerID))
	owner := app.Actor{Type: "staff", ID: ownerID}

	tm := app.Themes[0]
	tm.Key, tm.Version = "reviewme", "0.1.0"
	app.Themes = append(app.Themes, tm)
	at := len(app.Themes) - 1
	t.Cleanup(func() {
		app.Themes = app.Themes[:at]
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM themes WHERE key='reviewme'`)
	})
	noErr(t, a.SyncThemes(ctx))
	noErr(t, a.SyncThemes(ctx)) // again: nothing changes

	row := func() app.AdminThemeRow {
		t.Helper()
		d, err := a.AdminTheme(ctx, "reviewme")
		noErr(t, err)
		return d.AdminThemeRow
	}
	if r := row(); r.State != app.ThemeNew || r.Review != "waiting" || r.Report != nil || r.Version != "0.1.0" {
		t.Fatalf("a template just come with the build: %+v", r)
	}
	inMarket := func(s *store) (bool, bool) {
		t.Helper()
		m, err := a.ThemeMarket(ctx, s.branchID)
		noErr(t, err)
		for _, e := range m {
			if e.Key == "reviewme" {
				return true, e.Trial
			}
		}
		return false, false
	}
	look := app.ThemeLook{Theme: "reviewme"}
	guest := func(s *store) string {
		t.Helper()
		sf, err := a.Storefront(ctx, s.slug)
		noErr(t, err)
		return sf.Theme.Key
	}

	// closed: not in the market, not to be picked; one forced in shows classic
	if in, _ := inMarket(trying); in {
		t.Fatal("a template waiting for review is in the market")
	}
	wantCode(t, a.SaveThemeDraft(ctx, trying.branchID, 0, "delivery", look), "THEME_CLOSED")
	_, err := a.PreviewTheme(ctx, trying.branchID, 0, "delivery", look, owner)
	wantCode(t, err, "THEME_CLOSED")

	// passing needs the report, of this version, a full run, its screenshots
	full := app.ThemeReviewInput{Pass: true, Checks: map[string]string{}}
	for _, c := range app.ThemeReviewChecks {
		full.Checks[c] = "ok"
	}
	wantCode(t, a.AdminReviewTheme(ctx, admin, "reviewme", "0.1.0", full), "THEME_NO_REPORT")
	shot := "shots/reviewme/T01.phone.orange.png"
	entry := func(version string, quick, pass bool) map[string]any {
		return map[string]any{"key": "reviewme", "version": version, "quick": quick, "pass": pass,
			"runs": []any{map[string]any{"fixture": "T01", "device": "phone", "shot": shot, "diffShot": ""}}, "found": []any{}}
	}
	_, err = a.AdminThemeReport(ctx, admin, "reviewme", "0.1.0", themeReportZip(t, entry("0.0.9", false, true), shot))
	wantCode(t, err, "THEME_REPORT_VERSION")
	_, err = a.AdminThemeReport(ctx, admin, "reviewme", "0.1.0", themeReportZip(t, entry("0.1.0", true, true), shot))
	wantCode(t, err, "THEME_REPORT_QUICK")
	_, err = a.AdminThemeReport(ctx, admin, "reviewme", "0.1.0", themeReportZip(t, entry("0.1.0", false, true)))
	wantCode(t, err, "THEME_REPORT_SHOT")
	_, err = a.AdminThemeReport(ctx, admin, "reviewme", "0.1.0", []byte("not a zip"))
	wantCode(t, err, "THEME_REPORT")
	_, err = a.AdminThemeReport(ctx, admin, "reviewme", "0.0.9", themeReportZip(t, entry("0.0.9", false, true), shot))
	wantCode(t, err, "THEME_OLD")

	// a report that failed: kept, but nothing passes on it
	saved, err := a.AdminThemeReport(ctx, admin, "reviewme", "0.1.0", themeReportZip(t, entry("0.1.0", false, false), shot))
	noErr(t, err)
	if saved.Pass || saved.Shots != 1 {
		t.Fatalf("a failed report kept: %+v", saved)
	}
	wantCode(t, a.AdminReviewTheme(ctx, admin, "reviewme", "0.1.0", full), "THEME_REPORT_FAILED")
	saved, err = a.AdminThemeReport(ctx, admin, "reviewme", "0.1.0", themeReportZip(t, entry("0.1.0", false, true), shot))
	noErr(t, err)
	if !saved.Pass {
		t.Fatal("the report passed")
	}
	jpg, err := a.AdminThemeShot(ctx, "reviewme", "0.1.0", shot)
	noErr(t, err)
	if len(jpg) < 3 || jpg[0] != 0xFF || jpg[1] != 0xD8 {
		t.Fatal("a screenshot is kept as a JPEG")
	}
	_, err = a.AdminThemeShot(ctx, "reviewme", "0.1.0", "shots/reviewme/none.png")
	wantCode(t, err, "NOT_FOUND")

	// the reviewer: every item looked at; a problem returns it
	half := app.ThemeReviewInput{Pass: true, Checks: map[string]string{"MB10": "ok"}}
	wantCode(t, a.AdminReviewTheme(ctx, admin, "reviewme", "0.1.0", half), "THEME_REVIEW_UNCHECKED")
	bad := app.ThemeReviewInput{Checks: map[string]string{}}
	for _, c := range app.ThemeReviewChecks {
		bad.Checks[c] = "ok"
	}
	bad.Checks["MB21"], bad.Checks["MB23"] = "the cover is another platform's", "typos in Thai"
	bad.Pass = true
	wantCode(t, a.AdminReviewTheme(ctx, admin, "reviewme", "0.1.0", bad), "THEME_REVIEW_PROBLEMS")
	bad.Pass = false
	noErr(t, a.AdminReviewTheme(ctx, admin, "reviewme", "0.1.0", bad))
	if r := row(); r.Review != "returned" {
		t.Fatalf("returned: %+v", r)
	}
	wantCode(t, a.AdminTrialTheme(ctx, admin, "reviewme", []int64{trying.branchID}), "THEME_NOT_PASSED")
	wantCode(t, a.AdminReviewTheme(ctx, admin, "reviewme", "0.1.0", app.ThemeReviewInput{}), "VALIDATION")
	noErr(t, a.AdminReviewTheme(ctx, admin, "reviewme", "0.1.0", full))
	d, err := a.AdminTheme(ctx, "reviewme")
	noErr(t, err)
	v := d.Versions[0]
	if v.Review != "passed" || v.ReviewedBy == "" || len(v.Shots) != 1 || !v.Live || v.Checks["MB24"] != "ok" || v.Report == nil {
		t.Fatalf("the version passed: %+v", v)
	}

	// on trial at one store: its market marks it, it may use it; the other store not
	noErr(t, a.AdminTrialTheme(ctx, admin, "reviewme", []int64{trying.branchID}))
	if r := row(); r.State != app.ThemeTrial || r.Trials != 1 {
		t.Fatalf("on trial: %+v", r)
	}
	if in, trial := inMarket(trying); !in || !trial {
		t.Fatal("the store on trial finds it in its market, marked")
	}
	if in, _ := inMarket(other); in {
		t.Fatal("a store not on trial does not")
	}
	noErr(t, a.SaveThemeDraft(ctx, trying.branchID, 0, "delivery", look))
	noErr(t, a.PublishTheme(ctx, trying.branchID, 0, "delivery", owner))
	if k := guest(trying); k != "reviewme" {
		t.Fatalf("its guests see %s", k)
	}
	wantCode(t, a.SaveThemeDraft(ctx, other.branchID, 0, "delivery", look), "THEME_CLOSED")
	if d, err := a.AdminTheme(ctx, "reviewme"); err != nil || len(d.Trials) != 1 || !d.Trials[0].Uses {
		t.Fatalf("the trial's stores: %+v %v", d, err)
	}

	// blocked: back to classic at once, the look kept; unblocked: back on trial
	wantCode(t, a.AdminBlockTheme(ctx, admin, "reviewme", " "), "VALIDATION")
	wantCode(t, a.AdminBlockTheme(ctx, admin, "classic", "no"), "THEME_FALLBACK")
	noErr(t, a.AdminBlockTheme(ctx, admin, "reviewme", "the cart bar hides the last goods"))
	if k := guest(trying); k != "classic" {
		t.Fatalf("blocked: its guests see %s", k)
	}
	chans, err := a.StoreThemes(ctx, trying.branchID, 0)
	noErr(t, err)
	if chans[0].Published.Theme != "reviewme" || !chans[0].Closed {
		t.Fatalf("the owner sees the look kept and closed: %+v", chans[0])
	}
	wantCode(t, a.AdminListTheme(ctx, admin, "reviewme"), "THEME_BLOCKED")
	noErr(t, a.AdminUnblockTheme(ctx, admin, "reviewme"))
	wantCode(t, a.AdminUnblockTheme(ctx, admin, "reviewme"), "THEME_NOT_BLOCKED")
	if r := row(); r.State != app.ThemeTrial || r.BlockedReason != "" {
		t.Fatalf("unblocked: %+v", r)
	}
	if k := guest(trying); k != "reviewme" {
		t.Fatalf("unblocked: its guests see %s", k)
	}

	// off the trial: classic again, and with no store left the trial is over
	noErr(t, a.AdminEndTrial(ctx, admin, "reviewme", trying.branchID))
	wantCode(t, a.AdminEndTrial(ctx, admin, "reviewme", trying.branchID), "NOT_FOUND")
	if r := row(); r.State != app.ThemeNew || r.Trials != 0 {
		t.Fatalf("the trial over: %+v", r)
	}
	if k := guest(trying); k != "classic" {
		t.Fatalf("off the trial: its guests see %s", k)
	}

	// listed: every store
	noErr(t, a.AdminListTheme(ctx, admin, "reviewme"))
	noErr(t, a.AdminListTheme(ctx, admin, "reviewme")) // again: nothing changes
	if r := row(); r.State != app.ThemeListed || r.ListedVersion != "0.1.0" || r.ListedAt == nil {
		t.Fatalf("listed: %+v", r)
	}
	if in, trial := inMarket(other); !in || trial {
		t.Fatal("listed: in every market, not marked")
	}
	if k := guest(trying); k != "reviewme" {
		t.Fatalf("listed: its guests see %s", k)
	}
	wantCode(t, a.AdminTrialTheme(ctx, admin, "reviewme", []int64{other.branchID}), "THEME_LISTED")

	// a new version of a listed template: open at once, waiting to be looked over
	app.Themes[at].Version = "0.1.1"
	noErr(t, a.SyncThemes(ctx))
	if r := row(); r.State != app.ThemeListed || r.Review != "waiting" || r.ListedVersion != "0.1.0" || r.Version != "0.1.1" {
		t.Fatalf("a new version: %+v", r)
	}
	noErr(t, a.SaveThemeDraft(ctx, other.branchID, 0, "delivery", look))
	wantCode(t, a.AdminReviewTheme(ctx, admin, "reviewme", "0.1.0", full), "THEME_OLD")
	_, err = a.AdminThemeReport(ctx, admin, "reviewme", "0.1.1", themeReportZip(t, entry("0.1.1", false, true), shot))
	noErr(t, err)
	noErr(t, a.AdminReviewTheme(ctx, admin, "reviewme", "0.1.1", full))
	if r := row(); r.ListedVersion != "0.1.1" {
		t.Fatalf("the new version looked over: %+v", r)
	}
	d, err = a.AdminTheme(ctx, "reviewme")
	noErr(t, err)
	if len(d.Versions) != 2 || d.Versions[0].Version != "0.1.1" || d.Versions[1].Live || d.Versions[1].Review != "passed" {
		t.Fatalf("the versions, newest first: %+v", d.Versions)
	}

	// the list: classic first, this one listed
	list, err := a.AdminThemes(ctx)
	noErr(t, err)
	if list[0].Key != "classic" || list[0].State != app.ThemeListed || list[at].Key != "reviewme" || list[at].Stores < 1 || list[0].Stores < 1 {
		t.Fatalf("the platform's list: %+v", list)
	}
	_, err = a.AdminTheme(ctx, "nosuch")
	wantCode(t, err, "NOT_FOUND")
}
