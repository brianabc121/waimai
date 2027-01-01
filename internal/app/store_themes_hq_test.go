package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 店铺模板第二批下 (docs/STORE_THEME_DESIGN.md §6.4, §17.9; docs/CHAIN_DESIGN.md
// §13): the head office hands down the store page's look with the other
// store settings. Its look has none of a store's picks; a hand-down keeps
// each store's own; a locked store may change only its picks, a suggested
// one anything; a store whose template does not fit what it sells is
// skipped; a new store gets the look; LS14 catches a locked look changed
// behind the head office's back.
func TestHQStoreThemes(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	makati, bgc := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	salon, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Salon", Slug: uniq("b")})
	noErr(t, err)
	for _, id := range []int64{makati, bgc, salon} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, id)
		noErr(t, err)
	}
	// the salon takes bookings: the starter template is for goods only
	_, err = a.DB.Exec(ctx, `UPDATE branches SET service_modes = array_append(service_modes, 'visit') WHERE id=$1`, salon)
	noErr(t, err)
	app.SetThemeDev(true)
	t.Cleanup(func() { app.SetThemeDev(false) })
	staff := func(id int64) app.Actor { return app.Actor{Type: "staff", ID: id} }
	owner := staff(c.boss.ID)
	look := func(title string, items []any, picture int) app.ThemeLook {
		if items == nil {
			items = []any{}
		}
		return app.ThemeLook{Theme: "starter", Preset: "default", Settings: map[string]any{"columns": "1"},
			Tokens: map[string]any{"brand": "#b4432a", "radius": 20},
			Sections: []app.ThemeSection{
				{ID: "hello", Type: "hello", Settings: map[string]any{"title": title}},
				{ID: "picks", Type: "picks", Settings: map[string]any{"items": items, "category": 7}},
				{ID: "banner", Type: "banner", Settings: map[string]any{"picture": picture}},
				{ID: "goods", Type: "goods"},
			}}
	}
	publish := func(id int64, l app.ThemeLook) {
		t.Helper()
		noErr(t, a.SaveThemeDraft(ctx, id, 0, "delivery", l))
		noErr(t, a.PublishTheme(ctx, id, 0, "delivery", owner))
	}
	delivery := func(id int64) app.ChannelTheme {
		t.Helper()
		cts, err := a.StoreThemes(ctx, id, 0)
		noErr(t, err)
		return cts[0]
	}
	block := func(l app.ThemeLook, id string) map[string]any {
		for _, s := range l.Sections {
			if s.ID == id {
				return s.Settings
			}
		}
		t.Fatalf("no block %s in %+v", id, l.Sections)
		return nil
	}

	// Makati's look, with its own goods, category and picture
	publish(makati, look("欢迎光临", []any{101, 102}, 9))
	// BGC has its own look, picks of its own and a draft
	publish(bgc, look("BGC 店", []any{201}, 0))
	noErr(t, a.SaveThemeDraft(ctx, bgc, 0, "delivery", look("BGC 草稿", []any{201}, 0)))

	// the page: what the stores have, their picks left out
	p, err := a.HQSettingsOf(ctx, boss)
	noErr(t, err)
	var row app.HQSettingRow
	for _, r := range p.Rows {
		if r.Key == "theme_delivery" {
			row = r
		}
	}
	if row.Key == "" || row.Mode != "" || len(row.Stores) != 3 {
		t.Fatalf("the delivery look as the stores have it: %+v", row)
	}
	from := row.Stores[0]
	if from.Branches[0] != makati || from.Value.Look == nil || from.Value.Look.Theme != "starter" {
		t.Fatalf("Makati's look: %+v", from)
	}
	if pk := block(*from.Value.Look, "picks"); fmt.Sprint(pk["items"]) != "[]" || fmt.Sprint(pk["category"]) != "0" {
		t.Fatalf("a store's picks are its own, not the head office's: %+v", pk)
	}
	if fmt.Sprint(block(*from.Value.Look, "banner")["picture"]) != "0" || from.Value.Look.Tokens["radius"] == nil {
		t.Fatalf("the picture is the store's, the corners the look's: %+v", from.Value.Look)
	}

	// what the head office may hand down
	bad := look("x", nil, 0)
	bad.Tokens = map[string]any{"brand": "#f7f5f2"}
	wantCode(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "theme_delivery", Mode: "lock",
		Value: app.SettingValue{Look: &bad}}}), "THEME_CONTRAST")
	wantCode(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "theme_delivery", Mode: "lock"}}), "VALIDATION")
	wantCode(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "theme_qr", Mode: "lock",
		Value: app.SettingValue{Look: from.Value.Look}}}), "VALIDATION") // starter is for delivery only
	// picks given are dropped
	given := look("欢迎光临", []any{101, 102}, 9)
	// the look shows only with 店铺装修 on (docs/MERCHANT_FEATURES_DESIGN.md §10)
	off := false
	wantCode(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "theme_delivery", Mode: "lock",
		Value: app.SettingValue{Look: &given}}, {Key: "f.decor", Mode: "suggest", Value: app.SettingValue{On: &off}}}), "VALIDATION")
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "theme_delivery", Mode: "lock",
		Value: app.SettingValue{Look: &given}}}))
	p, err = a.HQSettingsOf(ctx, boss)
	noErr(t, err)
	for _, r := range p.Rows {
		if r.Key == "theme_delivery" && (r.Mode != "lock" || r.Value.Look == nil || fmt.Sprint(block(*r.Value.Look, "picks")["items"]) != "[]") {
			t.Fatalf("the template keeps the look without picks: %+v", r)
		}
	}

	// the preview: Makati has it already, BGC changes, the salon is skipped
	plan, err := a.HQSettingsPreview(ctx, boss, false)
	noErr(t, err)
	actions := map[int64]string{}
	for _, l := range plan.Lines {
		if l.Key == "theme_delivery" {
			actions[l.BranchID] = l.Action + "/" + l.Why
		}
	}
	if actions[makati] != "same/" || actions[bgc] != "set/" || actions[salon] != "skipped/kind" {
		t.Fatalf("the plan: %v", actions)
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM jobs WHERE kind='translate_menu' AND payload->>'branch_id' = $1`, itoa(bgc))
	noErr(t, err)
	// 店铺装修 turned off at both: the look handed down turns it on again
	setFeature(t, makati, "decor", false)
	setFeature(t, bgc, "decor", false)
	_, err = a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	for _, id := range []int64{makati, bgc} {
		f, err := a.FeaturesOf(ctx, id)
		noErr(t, err)
		if d := featureState(t, f, "decor"); !d.On || !d.Locked {
			t.Fatalf("店铺装修 at %d with the look locked: %+v", id, d)
		}
	}
	_, err = a.SetFeature(ctx, c.boss, bgc, "decor", false)
	wantCode(t, err, "FEATURE_LOCKED")
	if f, err := a.FeaturesOf(ctx, salon); err != nil || featureState(t, f, "decor").Locked {
		t.Fatalf("the salon skipped: 店铺装修 its own: %v", err)
	}

	// BGC: the head office's look, its own goods kept, its draft gone
	ct := delivery(bgc)
	if ct.HQ != "lock" || ct.Draft != nil || block(ct.Published, "hello")["title"] != "欢迎光临" ||
		fmt.Sprint(block(ct.Published, "picks")["items"]) != "[201]" || ct.Published.Settings["columns"] != "1" {
		t.Fatalf("BGC after the hand-down: %+v", ct)
	}
	if ct := delivery(makati); ct.HQ != "lock" || fmt.Sprint(block(ct.Published, "picks")["items"]) != "[101 102]" {
		t.Fatalf("Makati keeps its picks: %+v", ct)
	}
	if ct := delivery(salon); ct.HQ != "" || ct.Published.Theme != "classic" {
		t.Fatalf("the salon is skipped: %+v", ct)
	}
	var jobs int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='translate_menu' AND payload->>'branch_id' = $1`, itoa(bgc)).Scan(&jobs))
	if jobs != 1 {
		t.Fatalf("the owner's words handed down are translated: %d jobs", jobs)
	}
	var whoBy string
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(published_by::text, '') FROM store_themes WHERE branch_id=$1 AND brand_id=0 AND channel='delivery'`,
		bgc).Scan(&whoBy))
	if whoBy != itoa(c.boss.ID) {
		t.Fatalf("published by the one who handed it down: %q", whoBy)
	}

	// locked: BGC changes only its picks
	mine := ct.Published
	wantCode(t, a.SaveThemeDraft(ctx, bgc, 0, "delivery", look("BGC 店", []any{201}, 0)), "HQ_SETTING")
	other := app.ThemeLook{Theme: "classic"}
	wantCode(t, a.SaveThemeDraft(ctx, bgc, 0, "delivery", other), "HQ_SETTING")
	block(mine, "picks")["items"] = []any{202, 203}
	block(mine, "banner")["picture"] = 5
	publish(bgc, mine)
	if ct := delivery(bgc); fmt.Sprint(block(ct.Published, "picks")["items"]) != "[202 203]" {
		t.Fatalf("BGC's own picks: %+v", ct.Published)
	}
	h, err := a.ThemeHistory(ctx, bgc, 0, "delivery")
	noErr(t, err)
	wantCode(t, a.RestoreTheme(ctx, bgc, 0, "delivery", h[len(h)-1].ID, owner), "HQ_SETTING")
	noErr(t, a.RestoreTheme(ctx, bgc, 0, "delivery", h[1].ID, owner)) // the hand-down's, with the picks it had then ([201])
	// the store's other ways in are its own
	noErr(t, a.SaveThemeDraft(ctx, bgc, 0, "qr", app.ThemeLook{Theme: "classic", Preset: "teal"}))

	// LS14: a locked look changed behind the head office's back
	if bad, err := a.CheckHQPrices(ctx); err != nil || hasPrefix(bad, "LS14 ") {
		t.Fatalf("LS14 before: %v %v", err, bad)
	}
	_, err = a.DB.Exec(ctx, `UPDATE store_themes SET published = jsonb_set(published, '{preset}', '"x"')
		WHERE branch_id=$1 AND brand_id=0 AND channel='delivery'`, bgc)
	noErr(t, err)
	if bad, err := a.CheckHQPrices(ctx); err != nil || !hasPrefix(bad, "LS14 store "+itoa(bgc)+" ") {
		t.Fatalf("LS14 missed the look: %v %v", err, bad)
	}
	_, err = a.DB.Exec(ctx, `UPDATE store_themes SET published = jsonb_set(published, '{preset}', '"default"')
		WHERE branch_id=$1 AND brand_id=0 AND channel='delivery'`, bgc)
	noErr(t, err)

	// suggested: written in, the draft left, the store free; its change kept the next time
	newYear := look("新年快乐", nil, 0)
	noErr(t, a.SaveThemeDraft(ctx, bgc, 0, "delivery", look("欢迎光临", []any{204}, 0)))
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, []app.HQSettingInput{{Key: "theme_delivery", Mode: "suggest",
		Value: app.SettingValue{Look: &newYear}}}))
	_, err = a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	ct = delivery(bgc)
	if ct.HQ != "suggest" || ct.Draft == nil || block(ct.Published, "hello")["title"] != "新年快乐" ||
		fmt.Sprint(block(ct.Published, "picks")["items"]) != "[201]" {
		t.Fatalf("BGC after the suggestion: %+v", ct)
	}
	publish(bgc, look("BGC 自己的", []any{201}, 0))
	plan, err = a.HQSettingsPreview(ctx, boss, false)
	noErr(t, err)
	for _, l := range plan.Lines {
		if l.Key == "theme_delivery" && l.BranchID == bgc && l.Action != "kept" {
			t.Fatalf("BGC's own look is kept: %+v", l)
		}
	}

	// a new store gets the look handed down last
	ortigas, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Ortigas", Slug: uniq("b")})
	noErr(t, err)
	if ct := delivery(ortigas); ct.HQ != "suggest" || block(ct.Published, "hello")["title"] != "新年快乐" {
		t.Fatalf("the new store: %+v", ct)
	}

	// released: the stores keep the look, their own again
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, nil))
	_, err = a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	if ct := delivery(makati); ct.HQ != "" || block(ct.Published, "hello")["title"] != "新年快乐" {
		t.Fatalf("Makati after the release: %+v", ct)
	}
	publish(makati, look("Makati 自己的", nil, 0))
}
