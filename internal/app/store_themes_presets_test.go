package app_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The colour schemes the platform adds to its templates
// (docs/STORE_THEME_DESIGN.md §10, §17.15): the template's tokens with
// other colours, refused while a pair of MB11 is too close, named in
// Chinese and English; offered to every store at once and painted on its
// page; put away, no longer offered while the stores that use it keep it;
// 12 to a template.
func TestStoreThemePresets(t *testing.T) {
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	s := newStore(t, false)
	var ownerID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, s.ownerName).Scan(&ownerID))
	owner := app.Actor{Type: "staff", ID: ownerID}

	tm := app.Themes[0]
	tm.Key, tm.Version, tm.Name = "presetme", "0.1.0", "配色"
	app.Themes = append(app.Themes, tm)
	at := len(app.Themes) - 1
	clean := func() {
		for _, q := range []string{`DELETE FROM themes WHERE key = 'presetme'`,
			`DELETE FROM store_themes WHERE published->>'theme' = 'presetme' OR draft->>'theme' = 'presetme'`} {
			_, _ = a.DB.Exec(context.Background(), q)
		}
		_ = a.LoadThemePresets(context.Background())
	}
	clean()
	t.Cleanup(func() {
		app.Themes = app.Themes[:at]
		clean()
	})
	noErr(t, a.SyncThemes(ctx))
	_, err := a.DB.Exec(ctx, `UPDATE themes SET state = 'listed', state_before = 'listed', listed_version = '0.1.0', listed_at = now() WHERE key = 'presetme'`)
	noErr(t, err)

	base := tm.Presets[0].Tokens
	with := func(o map[string]any) map[string]any {
		out := maps.Clone(base)
		maps.Copy(out, o)
		return out
	}
	name := map[string]string{"zh": "森林绿", "en": "Forest"}
	forest := with(map[string]any{"brand": "#2B8A3E", "accent": "#a5480b"})

	// MB11 pair by pair, before it is added
	pairs, err := app.AdminCheckThemePreset("presetme", forest)
	noErr(t, err)
	if len(pairs) != 7 || slices.ContainsFunc(pairs, func(p app.ThemeContrast) bool { return !p.OK }) {
		t.Fatalf("forest reads well: %+v", pairs)
	}
	pale := with(map[string]any{"brand": "#ffd8a8"})
	pairs, err = app.AdminCheckThemePreset("presetme", pale)
	noErr(t, err)
	var bad []string
	for _, p := range pairs {
		if !p.OK {
			bad = append(bad, p.FG+"/"+p.BG)
		}
	}
	if !slices.Equal(bad, []string{"on_brand/brand", "brand/surface"}) {
		t.Fatalf("a pale main colour: %v", bad)
	}
	_, err = app.AdminCheckThemePreset("nosuch", forest)
	wantCode(t, err, "NOT_FOUND")

	// what is refused
	_, err = a.AdminAddThemePreset(ctx, admin, "presetme", app.ThemePresetInput{Name: map[string]string{"zh": "森林绿"}, Tokens: forest})
	wantCode(t, err, "VALIDATION")
	_, err = a.AdminAddThemePreset(ctx, admin, "presetme", app.ThemePresetInput{Name: map[string]string{"zh": "一个很长很长很长很长很长很长很长很长的名字", "en": "Long"}, Tokens: forest})
	wantCode(t, err, "VALIDATION")
	missing := maps.Clone(forest)
	delete(missing, "ink")
	for _, tokens := range []map[string]any{missing, with(map[string]any{"glow": "#ffffff"}), with(map[string]any{"font": "comic"}),
		with(map[string]any{"radius": 40}), with(map[string]any{"line": "grey"}), with(map[string]any{"density": "tight"})} {
		_, err = a.AdminAddThemePreset(ctx, admin, "presetme", app.ThemePresetInput{Name: name, Tokens: tokens})
		wantCode(t, err, "VALIDATION")
	}
	_, err = a.AdminAddThemePreset(ctx, admin, "presetme", app.ThemePresetInput{Name: name, Tokens: pale})
	wantCode(t, err, "THEME_CONTRAST")
	var e *app.Error
	if !errors.As(err, &e) || e.Details == nil {
		t.Fatalf("the pairs too close are told: %v", err)
	}
	_, err = a.AdminAddThemePreset(ctx, admin, "nosuch", app.ThemePresetInput{Name: name, Tokens: forest})
	wantCode(t, err, "NOT_FOUND")

	// added: every store's market has it, with its name, after the template's own
	p, err := a.AdminAddThemePreset(ctx, admin, "presetme", app.ThemePresetInput{Name: map[string]string{"zh": " 森林绿 ", "en": "Forest"}, Tokens: forest})
	noErr(t, err)
	if p.Key == "" || p.Key[0] != 'p' || p.Name["zh"] != "森林绿" || p.Tokens["brand"] != "#2b8a3e" || p.Hidden || p.Stores != 0 || p.By == "" {
		t.Fatalf("the scheme added: %+v", p)
	}
	offered := func() *app.ThemePreset {
		t.Helper()
		m, err := a.ThemeMarket(ctx, s.branchID)
		noErr(t, err)
		for _, d := range m {
			if d.Key == "presetme" {
				if len(d.Presets) != len(tm.Presets)+1 {
					t.Fatalf("the template's own and the platform's: %+v", d.Presets)
				}
				last := d.Presets[len(d.Presets)-1]
				return &last
			}
		}
		t.Fatal("the template is in the market")
		return nil
	}
	if o := offered(); o.Key != p.Key || !o.Platform || o.Name["en"] != "Forest" || o.Hidden {
		t.Fatalf("in the market: %+v", o)
	}
	if !slices.ContainsFunc(app.ThemePresetNames(), func(n app.ThemePresetName) bool {
		return n.Theme == "presetme" && n.Key == p.Key && n.Name["zh"] == "森林绿"
	}) {
		t.Fatalf("its name for every page: %+v", app.ThemePresetNames())
	}

	// a store painted with it
	look := app.ThemeLook{Theme: "presetme", Preset: p.Key}
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "qr", look))
	noErr(t, a.PublishTheme(ctx, s.branchID, 0, "qr", owner))
	painted := func() any {
		t.Helper()
		th, err := a.StoreThemeFor(ctx, s.branchID, nil, "qr")
		noErr(t, err)
		if th.Key != "presetme" || th.Preset != p.Key {
			t.Fatalf("the page's look: %+v", th)
		}
		return th.Tokens["brand"]
	}
	if b := painted(); b != "#2b8a3e" {
		t.Fatalf("painted %v", b)
	}
	d, err := a.AdminTheme(ctx, "presetme")
	noErr(t, err)
	if len(d.Presets) != 1 || d.Presets[0].Stores != 1 {
		t.Fatalf("the platform's schemes and their stores: %+v", d.Presets)
	}

	// put away: no longer offered, the store keeps it; renamed
	wantCode(t, a.AdminSetThemePreset(ctx, admin, "presetme", p.Key, app.ThemePresetInput{Name: map[string]string{"zh": "绿"}}), "VALIDATION")
	wantCode(t, a.AdminSetThemePreset(ctx, admin, "presetme", "p0", app.ThemePresetInput{Name: name, Hidden: true}), "NOT_FOUND")
	noErr(t, a.AdminSetThemePreset(ctx, admin, "presetme", p.Key, app.ThemePresetInput{Name: map[string]string{"zh": "深林绿", "en": "Deep forest"}, Hidden: true}))
	if o := offered(); !o.Hidden || o.Name["zh"] != "深林绿" {
		t.Fatalf("put away: %+v", o)
	}
	if b := painted(); b != "#2b8a3e" {
		t.Fatalf("put away: the store's page keeps it, painted %v", b)
	}
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "qr", look))

	// 12 to a template
	for i := 1; i < 12; i++ {
		_, err := a.AdminAddThemePreset(ctx, admin, "presetme", app.ThemePresetInput{Name: name, Tokens: forest})
		noErr(t, err)
	}
	_, err = a.AdminAddThemePreset(ctx, admin, "presetme", app.ThemePresetInput{Name: name, Tokens: forest})
	wantCode(t, err, "THEME_PRESETS_FULL")
}
