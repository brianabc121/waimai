package app

import (
	"math"
	"testing"
)

// The owner's changes to a colour scheme and the colours check before they
// go live (docs/STORE_THEME_DESIGN.md §7.3, §7.4): no database needed.

func TestThemeContrast(t *testing.T) {
	// WCAG's figures, as web/tests/themecheck.test.mjs has them
	for _, c := range []struct {
		a, b string
		lo   float64
		hi   float64
	}{
		{"#000000", "#ffffff", 20.99, 21.01},
		{"#ffffff", "#ffffff", 0.99, 1.01},
		{"#767676", "#ffffff", 4.5, 4.6},
		{"#777777", "#ffffff", 4.4, 4.5},
		{"#c2410c", "#ffffff", 5.17, 5.19},
	} {
		if r := contrastRatio(c.a, c.b); r < c.lo || r >= c.hi {
			t.Errorf("%s on %s: %.3f", c.a, c.b, r)
		}
	}
	if contrastRatio("red", "#ffffff") != 0 {
		t.Error("not a colour")
	}
}

func TestThemeOwnerTokens(t *testing.T) {
	d := classicTheme
	for _, bad := range []map[string]any{
		{"brand": "red"}, {"brand": "#abc"}, {"accent": 12},
		{"font": "serif"}, // classic only has the platform's fonts
		{"radius": 33}, {"radius": -1}, {"radius": 3.5}, {"radius": "8"},
		{"density": "tight"},
		{"bg": "#000000"}, {"on_brand": "#000000"}, // the template's
	} {
		l := ThemeLook{Theme: "classic", Tokens: bad}
		if err := l.normalize("delivery"); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
	l := ThemeLook{Theme: "classic", Preset: "teal", Tokens: map[string]any{"brand": "#1A5FB4", "radius": float64(0), "density": "airy", "font": "system"}}
	if err := l.normalize("delivery"); err != nil {
		t.Fatal(err)
	}
	if l.Tokens["brand"] != "#1a5fb4" || l.Tokens["radius"] != 0 || l.Tokens["density"] != "airy" {
		t.Fatalf("normalized %v", l.Tokens)
	}
	// the scheme's tokens with the owner's changes on top
	tk := l.tokens(d)
	if tk["brand"] != "#1a5fb4" || tk["radius"] != 0 || tk["density"] != "airy" || tk["bg"] != "#f6f6f4" || tk["accent"] != "#c2410c" {
		t.Fatalf("tokens %v", tk)
	}
	if p, _ := d.preset("teal"); p.Tokens["brand"] != "#0b7285" || p.Tokens["radius"] != 12 {
		t.Fatalf("the scheme itself changed: %v", p.Tokens)
	}
	// nothing changed: no tokens kept
	l = ThemeLook{Theme: "classic", Tokens: map[string]any{}}
	if err := l.normalize("delivery"); err != nil || l.Tokens != nil {
		t.Fatalf("empty changes: %v %v", l.Tokens, err)
	}
}

func TestThemeContrastFindings(t *testing.T) {
	scheme := func(brand, accent string) map[string]any {
		tk := classicTokens(brand)
		tk["accent"] = accent
		return tk
	}
	if f := contrastFindings(scheme("#a02c20", "#c2410c")); len(f) != 0 {
		t.Fatalf("classic red: %+v", f)
	}
	// a light yellow: white on it, and it on white, cannot be read
	f := contrastFindings(scheme("#ffd43b", "#c2410c"))
	if len(f) != 2 {
		t.Fatalf("yellow: %+v", f)
	}
	for _, x := range f {
		if x.Rule != "MB11" || !x.Block || x.Token != "brand" || x.Need != 3 || x.Ratio >= 1.5 || x.Suggest == "" {
			t.Fatalf("yellow finding %+v", x)
		}
	}
	if f[0].Against != "on_brand" || f[1].Against != "surface" || f[0].Suggest != f[1].Suggest {
		t.Fatalf("yellow findings %+v", f)
	}
	// the suggestion is darker, as yellow as it can be and readable: one
	// step back towards the owner's colour is not
	s := f[0].Suggest
	if r := contrastRatio(s, "#ffffff"); r < 3 || r > 3.3 {
		t.Fatalf("suggested %s: %.2f", s, r)
	}
	c, _ := hexRGB(s)
	if !(c[0] > c[1] && c[1] > c[2]) {
		t.Fatalf("suggested %s is not a yellow", s)
	}
	// the accent colour writes the offers' small tags: 4.5:1
	f = contrastFindings(scheme("#a02c20", "#ffa94d"))
	if len(f) != 1 || f[0].Token != "accent" || f[0].Against != "surface" || f[0].Need != 4.5 || contrastRatio(f[0].Suggest, "#ffffff") < 4.5 {
		t.Fatalf("light accent: %+v", f)
	}
	// on a dark page a main colour too dark for its cards gets a lighter one,
	// still dark enough for its white text
	tk := scheme("#1a1a1a", "#ff8a5c")
	tk["surface"], tk["bg"], tk["ink"], tk["muted"], tk["on_brand"] = "#111111", "#000000", "#ffffff", "#cccccc", "#ffffff"
	f = contrastFindings(tk)
	if len(f) != 1 || f[0].Token != "brand" || f[0].Against != "surface" {
		t.Fatalf("dark page: %+v", f)
	}
	s = f[0].Suggest
	if contrastRatio(s, "#111111") < 3 || contrastRatio("#ffffff", s) < 3 || contrastRatio(s, "#000000") <= contrastRatio("#1a1a1a", "#000000") {
		t.Fatalf("dark page suggested %s", s)
	}
}

func TestThemeNeeds(t *testing.T) {
	fit := &ThemeFit{Items: 12, ItemPhotos: 2, Media: 0, Intro: false}
	if f := needsFindings(ThemeNeeds{}, fit); len(f) != 0 {
		t.Fatalf("needs nothing: %+v", f)
	}
	f := needsFindings(ThemeNeeds{ItemPhotos: 6, Items: 10, Intro: true}, fit)
	if len(f) != 2 || f[0].What != "item_photos" || *f[0].Have != 2 || *f[0].Want != 6 || f[0].Block ||
		f[1].What != "intro" || *f[1].Have != 0 || *f[1].Want != 1 {
		t.Fatalf("needs: %+v", f)
	}
	if math.IsNaN(contrastRatio("#000000", "#000000")) {
		t.Fatal("same colour")
	}
}
