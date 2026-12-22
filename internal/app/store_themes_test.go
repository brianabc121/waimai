package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The store page's templates (docs/STORE_THEME_DESIGN.md §11, first batch):
// a look for each channel, a draft guests do not see, a brand that shows the
// store's look until it publishes its own, and the store's pictures that
// stay whatever the template.
func TestStoreThemes(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	staff := app.Actor{Type: "staff"}
	layout := func(th *app.StoreTheme) any { return th.Settings["layout"] }

	// until the owner publishes: classic, its first colour scheme, a grid on the tablet
	list, err := a.StoreThemes(ctx, s.branchID, 0)
	noErr(t, err)
	if len(list) != 3 {
		t.Fatalf("one look a channel: %+v", list)
	}
	for _, ct := range list {
		want := "list"
		if ct.Channel == "ipad" {
			want = "grid"
		}
		if ct.Published.Theme != "classic" || ct.Published.Preset != "orange" || ct.Published.Settings["layout"] != want ||
			ct.Draft != nil || ct.PublishedAt != nil {
			t.Fatalf("the default look of %s: %+v", ct.Channel, ct)
		}
	}
	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Theme == nil || sf.Theme.Key != "classic" || sf.Theme.Version != app.Themes[0].Version || sf.Theme.Preset != "orange" ||
		sf.Theme.Tokens["brand"] != "#d9480f" || layout(sf.Theme) != "list" || len(sf.Theme.Sections) != 0 {
		t.Fatalf("the page's default theme: %+v", sf.Theme)
	}

	// only what the template has
	for _, bad := range []app.ThemeLook{
		{Theme: "nope"},
		{Theme: "classic", Version: "9.0.0"},
		{Theme: "classic", Preset: "pink"},
		{Theme: "classic", Settings: map[string]any{"layout": "masonry"}},
		{Theme: "classic", Settings: map[string]any{"layout": 3}},
		{Theme: "classic", Settings: map[string]any{"columns": "4"}},
		{Theme: "classic", Sections: []app.ThemeSection{{Type: "hero"}}},
	} {
		wantCode(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", bad), "VALIDATION")
	}
	wantCode(t, a.SaveThemeDraft(ctx, s.branchID, 0, "kiosk", app.ThemeLook{Theme: "classic"}), "VALIDATION")
	wantCode(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", staff), "NO_DRAFT")

	// a draft: the owner sees it, guests do not; settings left out get their default
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "classic", Preset: "teal"}))
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "classic", Preset: "teal",
		Settings: map[string]any{"layout": "featured"}}))
	list, err = a.StoreThemes(ctx, s.branchID, 0)
	noErr(t, err)
	if d := list[0].Draft; d == nil || d.Preset != "teal" || d.Settings["layout"] != "featured" || list[0].Published.Preset != "orange" {
		t.Fatalf("the delivery draft: %+v", list[0])
	}
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Theme.Preset != "orange" || layout(sf.Theme) != "list" {
		t.Fatalf("guests saw the draft: %+v", sf.Theme)
	}
	noErr(t, a.DiscardThemeDraft(ctx, s.branchID, 0, "delivery"))
	wantCode(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", staff), "NO_DRAFT")

	// published: that channel only
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "classic", Preset: "red",
		Settings: map[string]any{"layout": "grid"}}))
	noErr(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", staff))
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Theme.Preset != "red" || sf.Theme.Tokens["brand"] != "#a02c20" || layout(sf.Theme) != "grid" {
		t.Fatalf("the published look: %+v", sf.Theme)
	}
	ipad, err := a.StoreThemeFor(ctx, s.branchID, sf.Brand, "ipad")
	noErr(t, err)
	if ipad.Preset != "orange" || layout(ipad) != "grid" {
		t.Fatalf("the tablet changed with delivery: %+v", ipad)
	}
	_, err = a.StoreThemeFor(ctx, s.branchID, sf.Brand, "kiosk")
	wantCode(t, err, "VALIDATION")

	// a brand set apart (Q6) shows the store's look until it publishes its own;
	// the main brand is the store
	other, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "好吃党", Code: brandCode("TH"), Delivery: true,
		LogoURL: "/demo/brand-logo.jpg"})
	noErr(t, err)
	main, err := a.MainBrandID(ctx, s.branchID)
	noErr(t, err)
	brandLook := func() *app.StoreTheme {
		t.Helper()
		bsf, err := a.StorefrontOf(ctx, s.slug, other.ID)
		noErr(t, err)
		return bsf.Theme
	}
	if th := brandLook(); th.Preset != "red" || layout(th) != "grid" {
		t.Fatalf("a brand without its own look: %+v", th)
	}
	bl, err := a.StoreThemes(ctx, s.branchID, other.ID)
	noErr(t, err)
	if bl[0].BrandID != other.ID || bl[0].Own || bl[0].Published.Preset != "red" {
		t.Fatalf("the brand's view of delivery: %+v", bl[0])
	}
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, other.ID, "delivery", app.ThemeLook{Theme: "classic", Preset: "violet"}))
	if th := brandLook(); th.Preset != "red" {
		t.Fatalf("a brand's draft reached guests: %+v", th)
	}
	noErr(t, a.PublishTheme(ctx, s.branchID, other.ID, "delivery", staff))
	if th := brandLook(); th.Preset != "violet" || layout(th) != "list" {
		t.Fatalf("the brand's own look: %+v", th)
	}
	bl, err = a.StoreThemes(ctx, s.branchID, other.ID)
	noErr(t, err)
	if !bl[0].Own || bl[0].Published.Preset != "violet" || bl[1].Own {
		t.Fatalf("the brand's looks: %+v", bl)
	}
	ml, err := a.StoreThemes(ctx, s.branchID, main)
	noErr(t, err)
	if ml[0].BrandID != 0 || ml[0].Published.Preset != "red" {
		t.Fatalf("the main brand is the store: %+v", ml[0])
	}
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Theme.Preset != "red" {
		t.Fatalf("the brand's look reached the store: %+v", sf.Theme)
	}
	_, err = a.StoreThemes(ctx, s.branchID, other.ID+1000000)
	wantCode(t, err, "NOT_FOUND")

	// a look the platform no longer has falls back on the default
	_, err = a.DB.Exec(ctx, `UPDATE store_themes SET published = jsonb_set(published, '{preset}', '"gone"')
		WHERE branch_id=$1 AND brand_id=0 AND channel='delivery'`, s.branchID)
	noErr(t, err)
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Theme.Key != "classic" || sf.Theme.Preset != "orange" || layout(sf.Theme) != "list" {
		t.Fatalf("an unknown look: %+v", sf.Theme)
	}

	// the pictures are the store's, whatever the template (Q5); a brand's own come first
	_, err = a.SaveStorePictures(ctx, s.branchID, app.StorePictures{LogoURL: "ftp://x/logo.png"}, staff)
	wantCode(t, err, "VALIDATION")
	pics, err := a.SaveStorePictures(ctx, s.branchID, app.StorePictures{LogoURL: " /demo/logo.jpg ", CoverURL: "/demo/cover.jpg"}, staff)
	noErr(t, err)
	if pics.LogoURL != "/demo/logo.jpg" {
		t.Fatalf("saved %+v", pics)
	}
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Logo != "/demo/logo.jpg" || sf.Cover != "/demo/cover.jpg" || sf.Branch.LogoURL != "/demo/logo.jpg" {
		t.Fatalf("the store's pictures: %q %q", sf.Logo, sf.Cover)
	}
	bsf, err := a.StorefrontOf(ctx, s.slug, other.ID)
	noErr(t, err)
	if bsf.Logo != "/demo/brand-logo.jpg" || bsf.Cover != "/demo/cover.jpg" {
		t.Fatalf("the brand's pictures: %q %q", bsf.Logo, bsf.Cover)
	}
	noErr(t, a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", app.ThemeLook{Theme: "classic", Preset: "teal"}))
	noErr(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", staff))
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Logo != "/demo/logo.jpg" || sf.Cover != "/demo/cover.jpg" {
		t.Fatalf("another look lost the pictures: %q %q", sf.Logo, sf.Cover)
	}
	var mall bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT logo_url = '/demo/logo.jpg' FROM branches WHERE id=$1`, s.branchID).Scan(&mall))
	if !mall {
		t.Fatal("the store's logo is not where the marketplace reads it")
	}
}
