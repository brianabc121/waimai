package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The owner's side of the store page's templates (docs/STORE_THEME_DESIGN.md
// §7, second batch): changes on top of a colour scheme, the check before
// publishing, the looks published before, links to look first, how well a
// template fits the store and the market's count of stores.
func TestStoreThemeOwner(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	var ownerID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, s.ownerName).Scan(&ownerID))
	owner := app.Actor{Type: "staff", ID: ownerID}
	page := func() *app.StoreTheme {
		t.Helper()
		sf, err := a.Storefront(ctx, s.slug)
		noErr(t, err)
		return sf.Theme
	}
	publish := func(l app.ThemeLook) {
		t.Helper()
		noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", l))
		noErr(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", owner))
	}

	// the owner's main colour, corners and spacing on top of the scheme
	wantCode(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "classic", Tokens: map[string]any{"ink": "#000000"}}), "VALIDATION")
	blue := app.ThemeLook{Theme: "classic", Preset: "teal", Tokens: map[string]any{"brand": "#1A5FB4", "radius": 4, "density": "compact"}}
	publish(blue)
	th := page()
	if th.Preset != "teal" || th.Tokens["brand"] != "#1a5fb4" || th.Tokens["radius"] != 4 || th.Tokens["density"] != "compact" ||
		th.Tokens["on_brand"] != "#ffffff" || th.Tokens["accent"] != "#c2410c" {
		t.Fatalf("the page's tokens: %+v", th.Tokens)
	}
	// 店铺装修 off (F31 of docs/MERCHANT_FEATURES_DESIGN.md): guests see the
	// default template, and the look is kept for when it is on again
	setFeature(t, s.branchID, "decor", false)
	if th := page(); th.Preset != app.DefaultLook("delivery").Preset || th.Tokens["brand"] == "#1a5fb4" {
		t.Fatalf("with 店铺装修 off: %+v", th)
	}
	setFeature(t, s.branchID, "decor", true)
	if page().Tokens["brand"] != "#1a5fb4" {
		t.Fatal("on again, the look is gone")
	}

	// colours too close are not published; the check says which and what instead
	yellow := app.ThemeLook{Theme: "classic", Tokens: map[string]any{"brand": "#ffd43b"}}
	chk, err := a.CheckTheme(ctx, s.branchID, 0, "delivery", yellow)
	noErr(t, err)
	if chk.OK || len(chk.Findings) != 2 || chk.Findings[0].Token != "brand" || chk.Findings[0].Suggest == "" || chk.Fit == nil {
		t.Fatalf("checked yellow: %+v", chk)
	}
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", yellow))
	err = a.PublishTheme(ctx, s.branchID, 0, "delivery", owner)
	wantCode(t, err, "THEME_CONTRAST")
	if f, ok := err.(*app.Error).Details.([]app.ThemeFinding); !ok || len(f) != 2 || f[0].Suggest != chk.Findings[0].Suggest {
		t.Fatalf("the refusal's details: %+v", err.(*app.Error).Details)
	}
	if page().Tokens["brand"] != "#1a5fb4" {
		t.Fatal("the refused look reached guests")
	}
	yellow.Tokens["brand"] = chk.Findings[0].Suggest
	chk, err = a.CheckTheme(ctx, s.branchID, 0, "delivery", yellow)
	noErr(t, err)
	if !chk.OK || len(chk.Findings) != 0 {
		t.Fatalf("the suggested colour: %+v", chk)
	}
	publish(yellow)
	if page().Tokens["brand"] != yellow.Tokens["brand"] {
		t.Fatalf("published %+v", page().Tokens)
	}

	// what the store has for templates to show
	fit := chk.Fit
	if fit.Items != 4 || fit.ItemPhotos != 0 || fit.Categories != 1 || fit.LongestName != 7 || fit.Media != 0 || fit.Intro ||
		fit.Logo || fit.Slug != s.slug {
		t.Fatalf("fit %+v", fit)
	}
	_, err = a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: fit2cat(t, s), Name: "炸鸡翅", Price: 1000, Published: true,
		DeliveryAvailable: true, ImageURL: "/demo/wings.jpg"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET intro='好吃' WHERE id=$1`, s.branchID)
	noErr(t, err)
	fit, err = a.ThemeFitOf(ctx, s.branchID, 0)
	noErr(t, err)
	if fit.Items != 5 || fit.ItemPhotos != 1 || !fit.Intro {
		t.Fatalf("fit with a picture: %+v", fit)
	}

	// the looks published, newest first, by whom
	hist, err := a.ThemeHistory(ctx, s.branchID, 0, "delivery")
	noErr(t, err)
	if len(hist) != 2 || hist[0].Look.Tokens["brand"] != yellow.Tokens["brand"] || hist[1].Look.Preset != "teal" ||
		hist[0].By != "Owner" || hist[0].RestoredFrom != nil {
		t.Fatalf("history %+v", hist)
	}
	// going back publishes that one again and leaves the draft alone
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "classic", Preset: "violet"}))
	noErr(t, a.RestoreTheme(ctx, s.branchID, 0, "delivery", hist[1].ID, owner))
	if th := page(); th.Preset != "teal" || th.Tokens["brand"] != "#1a5fb4" {
		t.Fatalf("restored %+v", th)
	}
	list, err := a.StoreThemes(ctx, s.branchID, 0)
	noErr(t, err)
	if list[0].Draft == nil || list[0].Draft.Preset != "violet" {
		t.Fatalf("the draft after going back: %+v", list[0].Draft)
	}
	hist, err = a.ThemeHistory(ctx, s.branchID, 0, "delivery")
	noErr(t, err)
	if len(hist) != 3 || hist[0].RestoredFrom == nil || *hist[0].RestoredFrom != hist[2].ID {
		t.Fatalf("history after going back %+v", hist)
	}
	// only this store's, this channel's
	other := newStore(t, false)
	wantCode(t, a.RestoreTheme(ctx, other.branchID, 0, "delivery", hist[1].ID, owner), "NOT_FOUND")
	wantCode(t, a.RestoreTheme(ctx, s.branchID, 0, "qr", hist[1].ID, owner), "NOT_FOUND")
	// one the platform no longer has
	_, err = a.DB.Exec(ctx, `UPDATE store_theme_history SET look = jsonb_set(look, '{preset}', '"gone"') WHERE id=$1`, hist[2].ID)
	noErr(t, err)
	wantCode(t, a.RestoreTheme(ctx, s.branchID, 0, "delivery", hist[2].ID, owner), "THEME_GONE")
	// the newest 20 are kept
	for i := 0; i < 20; i++ {
		publish(app.ThemeLook{Theme: "classic", Preset: []string{"orange", "red"}[i%2]})
	}
	hist, err = a.ThemeHistory(ctx, s.branchID, 0, "delivery")
	noErr(t, err)
	var kept int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM store_theme_history WHERE branch_id=$1`, s.branchID).Scan(&kept))
	if len(hist) != 20 || kept != 20 || hist[0].Look.Preset != "red" {
		t.Fatalf("kept %d, listed %d", kept, len(hist))
	}

	// a link to look first: the page drawn with it, for an hour, for this
	// store and channel only; guests see the published look
	pv, err := a.PreviewTheme(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "classic", Preset: "violet", Tokens: map[string]any{"radius": 20}}, owner)
	noErr(t, err)
	if len(pv.Token) < 20 || pv.Slug != s.slug || pv.Channel != "delivery" || time.Until(pv.ExpiresAt) < 59*time.Minute || time.Until(pv.ExpiresAt) > time.Hour {
		t.Fatalf("preview %+v", pv)
	}
	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	seen, state, err := a.PreviewedTheme(ctx, pv.Token, s.branchID, sf.Brand, "")
	noErr(t, err)
	if state != "on" || seen.Preset != "violet" || seen.Tokens["radius"] != 20 || seen.Tokens["brand"] != "#5f3dc4" {
		t.Fatalf("previewed %q %+v", state, seen)
	}
	if page().Preset != "red" {
		t.Fatal("the preview reached guests")
	}
	for _, c := range []struct {
		token   string
		branch  int64
		channel string
	}{{pv.Token, s.branchID, "qr"}, {pv.Token, other.branchID, "delivery"}, {"nope", s.branchID, "delivery"}} {
		if seen, state, err := a.PreviewedTheme(ctx, c.token, c.branch, sf.Brand, c.channel); err != nil || seen != nil || state != "expired" {
			t.Fatalf("preview %+v: %q %+v %v", c, state, seen, err)
		}
	}
	if seen, state, err := a.PreviewedTheme(ctx, "", s.branchID, sf.Brand, ""); seen != nil || state != "" || err != nil {
		t.Fatal("no link")
	}
	_, err = a.DB.Exec(ctx, `UPDATE store_theme_previews SET expires_at = now() - interval '1 second' WHERE token=$1`, pv.Token)
	noErr(t, err)
	if _, state, _ := a.PreviewedTheme(ctx, pv.Token, s.branchID, sf.Brand, ""); state != "expired" {
		t.Fatal("an hour later")
	}
	_, err = a.PreviewTheme(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "classic", Preset: "pink"}, owner)
	wantCode(t, err, "VALIDATION")

	// the market: every template the platform opened to the store, with how
	// many stores show it (the platform's new ones wait for its review)
	market, err := a.ThemeMarket(ctx, s.branchID)
	noErr(t, err)
	if len(market) == 0 || market[0].Key != "classic" || market[0].Stores < 2 {
		t.Fatalf("market %+v", market)
	}
	for _, e := range market {
		if e.Key == "gallery" {
			t.Fatal("gallery is in the market before the platform listed it")
		}
	}
	// a store showing a template taken away shows (and counts as) the default
	_, err = a.DB.Exec(ctx, `UPDATE store_themes SET published = jsonb_set(published, '{theme}', '"gone"')
		WHERE branch_id=$1 AND brand_id=0 AND channel='delivery'`, s.branchID)
	noErr(t, err)
	again, err := a.ThemeMarket(ctx, s.branchID)
	noErr(t, err)
	if again[0].Stores != market[0].Stores {
		t.Fatalf("a template taken away: %d, then %d", market[0].Stores, again[0].Stores)
	}
}

// fit2cat is the store's one category.
func fit2cat(t *testing.T, s *store) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM menu_categories WHERE branch_id=$1 ORDER BY id LIMIT 1`, s.branchID).Scan(&id))
	return id
}

// A template is offered to a store only when it is made for all the store
// sells (Q9): a goods-only one is refused to a store that takes bookings.
func TestStoreThemeKinds(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	goodsOnly := app.Themes[0]
	goodsOnly.Key, goodsOnly.Kinds = "goodsonly", []string{"goods"}
	app.Themes = append(app.Themes, goodsOnly)
	t.Cleanup(func() { app.Themes = app.Themes[:len(app.Themes)-1] })
	// recorded with the build and listed by the platform (store_themes_review.go)
	noErr(t, a.SyncThemes(ctx))
	_, err := a.DB.Exec(ctx, `UPDATE themes SET state='listed' WHERE key='goodsonly'`)
	noErr(t, err)
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `DELETE FROM themes WHERE key='goodsonly'`) })

	fit, err := a.ThemeFitOf(ctx, s.branchID, 0)
	noErr(t, err)
	if len(fit.Kinds) != 1 || fit.Kinds[0] != "goods" {
		t.Fatalf("a shop's kinds: %v", fit.Kinds)
	}
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "goodsonly"}))

	_, err = a.DB.Exec(ctx, `UPDATE branches SET service_modes='{delivery,visit}' WHERE id=$1`, s.branchID)
	noErr(t, err)
	fit, err = a.ThemeFitOf(ctx, s.branchID, 0)
	noErr(t, err)
	if len(fit.Kinds) != 2 || fit.Kinds[1] != "service" {
		t.Fatalf("a shop that takes bookings: %v", fit.Kinds)
	}
	wantCode(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "goodsonly"}), "THEME_KIND")
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "classic"}))
}
