package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The blocks of a template's page and the owner's words in them
// (docs/STORE_THEME_DESIGN.md §7.3, STORE_THEME_API.md §6.2), on the starter
// template, which only a server with THEME_DEV=true offers.
func TestStoreThemeSections(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	var ownerID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, s.ownerName).Scan(&ownerID))
	owner := app.Actor{Type: "staff", ID: ownerID}
	save := func(l app.ThemeLook) error { return a.SaveThemeDraft(ctx, s.branchID, 0, "delivery", l) }
	draft := func() app.ThemeLook {
		t.Helper()
		cts, err := a.StoreThemes(ctx, s.branchID, 0)
		noErr(t, err)
		if cts[0].Draft == nil {
			t.Fatal("no draft")
		}
		return *cts[0].Draft
	}
	page := func(lang string) *app.StoreTheme {
		t.Helper()
		sf, err := a.Storefront(ctx, s.slug)
		noErr(t, err)
		noErr(t, a.LocalizeTheme(ctx, sf.Branch, sf.Theme, lang))
		return sf.Theme
	}
	order := func(secs []app.ThemeSection) string {
		var out []string
		for _, x := range secs {
			o := x.ID
			if x.Off {
				o += "(off)"
			}
			out = append(out, o)
		}
		return strings.Join(out, " ")
	}

	// a template still being made is offered only on a test server
	wantCode(t, save(app.ThemeLook{Theme: "starter"}), "VALIDATION")
	app.SetThemeDev(true)
	t.Cleanup(func() { app.SetThemeDev(false) })
	market, err := a.ThemeMarket(ctx, s.branchID)
	noErr(t, err)
	if len(market) != 2 || market[1].Key != "starter" || !market[1].Dev || len(market[1].Sections) != 4 {
		t.Fatalf("the market on a test server: %+v", market)
	}

	// no blocks given: the page's own start, the rest put in off
	noErr(t, save(app.ThemeLook{Theme: "starter"}))
	d := draft()
	if got := order(d.Sections); got != "hello goods picks(off) banner(off)" {
		t.Fatalf("the starter's blocks: %s", got)
	}
	if h := d.Sections[0].Settings; h["title"] != "" || h["align"] != "start" || h["boxed"] != true {
		t.Fatalf("hello's defaults: %+v", h)
	}
	if p := d.Sections[2].Settings; p["count"] != float64(4) || p["category"] != float64(0) || len(p["items"].([]any)) != 0 {
		t.Fatalf("picks' defaults: %+v", p)
	}
	// classic has no blocks to arrange
	wantCode(t, save(app.ThemeLook{Theme: "classic", Sections: []app.ThemeSection{{Type: "hello"}}}), "VALIDATION")

	// what the owner may not do
	sec := func(x ...app.ThemeSection) app.ThemeLook { return app.ThemeLook{Theme: "starter", Sections: x} }
	goods := app.ThemeSection{ID: "goods", Type: "goods"}
	hello := func(settings map[string]any) app.ThemeSection {
		return app.ThemeSection{Type: "hello", Settings: settings}
	}
	for name, l := range map[string]app.ThemeLook{
		"a block it has not":       sec(goods, app.ThemeSection{Type: "footer"}),
		"the goods off":            sec(app.ThemeSection{Type: "goods", Off: true}),
		"three hellos":             sec(goods, hello(nil), hello(nil), hello(nil)),
		"two goods":                sec(goods, app.ThemeSection{Type: "goods"}),
		"one name twice":           sec(goods, app.ThemeSection{ID: "x", Type: "hello"}, app.ThemeSection{ID: "x", Type: "picks"}),
		"a bad name":               sec(goods, app.ThemeSection{ID: "Hello!", Type: "hello"}),
		"a title of two lines":     sec(goods, hello(map[string]any{"title": "one\ntwo"})),
		"a title too long":         sec(goods, hello(map[string]any{"title": strings.Repeat("长", 41)})),
		"a choice it has not":      sec(goods, hello(map[string]any{"align": "right"})),
		"a toggle in words":        sec(goods, hello(map[string]any{"boxed": "yes"})),
		"a setting it has not":     sec(goods, hello(map[string]any{"colour": "#ffffff"})),
		"too many picks":           sec(goods, app.ThemeSection{Type: "picks", Settings: map[string]any{"count": 9}}),
		"nine goods":               sec(goods, app.ThemeSection{Type: "picks", Settings: map[string]any{"items": []any{1, 2, 3, 4, 5, 6, 7, 8, 9}}}),
		"one item twice":           sec(goods, app.ThemeSection{Type: "picks", Settings: map[string]any{"items": []any{s.tea, s.tea}}}),
		"a category in words":      sec(goods, app.ThemeSection{Type: "picks", Settings: map[string]any{"category": "C"}}),
		"a picture less than none": sec(goods, app.ThemeSection{Type: "banner", Settings: map[string]any{"picture": -1}}),
	} {
		var ae *app.Error
		if err := save(l); !errors.As(err, &ae) || ae.Code != "VALIDATION" {
			t.Fatalf("%s: %v", name, err)
		}
	}

	// the owner's page: the goods first, two words from the store (the second
	// named by the server), the picks; the picture comes in off
	mine := sec(goods,
		app.ThemeSection{ID: "hello", Type: "hello", Settings: map[string]any{"title": " 本店招牌 ", "body": "每天现做\r\n欢迎品尝", "align": "center"}},
		hello(map[string]any{"boxed": false}),
		app.ThemeSection{Type: "picks", Settings: map[string]any{"items": []any{s.tea, s.water}, "count": 3, "title": "店长推荐"}},
	)
	noErr(t, save(mine))
	d = draft()
	if got := order(d.Sections); got != "goods hello hello-2 picks banner(off)" {
		t.Fatalf("the owner's blocks: %s", got)
	}
	if h := d.Sections[1].Settings; h["title"] != "本店招牌" || h["body"] != "每天现做\n欢迎品尝" || h["boxed"] != true {
		t.Fatalf("the words as kept: %+v", h)
	}
	noErr(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", owner))
	th := page("zh")
	if th.Key != "starter" || order(th.Sections) != "goods hello hello-2 picks banner(off)" || len(th.TextsTr) != 0 {
		t.Fatalf("the guest's page: %s %+v", order(th.Sections), th)
	}
	if items, _ := json.Marshal(th.Sections[3].Settings["items"]); string(items) != "["+itoa(s.tea)+","+itoa(s.water)+"]" {
		t.Fatalf("the picks: %s", items)
	}
	// the owner's view of it is the look as published, not mixed with the default's settings
	cts, err := a.StoreThemes(ctx, s.branchID, 0)
	noErr(t, err)
	if pub := cts[0].Published; pub.Theme != "starter" || len(pub.Settings) != 1 || pub.Settings["columns"] != "2" {
		t.Fatalf("the published look the owner sees: %+v", pub.Settings)
	}
	var queued int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='translate_menu' AND status='pending'
		AND (payload->>'branch_id')::bigint = $1`, s.branchID).Scan(&queued))
	if queued == 0 {
		t.Fatal("the owner's words were not sent to be translated")
	}

	// the owner's words are translated with the store's other texts, in the
	// language window of the channel's look; the blocks that are off are not
	tr := app.New(a.DB, "test-secret")
	tr.Translator = &markTranslator{}
	noErr(t, tr.TranslateMenu(ctx, s.branchID, false))
	win, err := a.MenuTranslations(ctx, s.branchID, "theme/delivery")
	noErr(t, err)
	var texts []string
	for _, f := range win.Fields {
		if f.Entity != "theme_text" || f.ID != s.branchID*3 {
			t.Fatalf("a field of the look: %+v", f)
		}
		texts = append(texts, f.Field+"="+f.Text)
	}
	if strings.Join(texts, "|") != "hello.body=每天现做\n欢迎品尝|hello.title=本店招牌|picks.title=店长推荐" {
		t.Fatalf("the look's words: %q", texts)
	}
	th = page("th")
	if th.TextsTr["hello.title"] != "th:本店招牌" || th.TextsTr["hello.body"] != "th:每天现做\n欢迎品尝" || th.TextsTr["picks.title"] != "th:店长推荐" ||
		len(th.TextsTr) != 3 {
		t.Fatalf("the words for a Thai reader: %+v", th.TextsTr)
	}
	// the store's own language reads them as written
	if th = page("zh"); len(th.TextsTr) != 0 {
		t.Fatalf("the words for a reader of the store's language: %+v", th.TextsTr)
	}

	// the owner corrects a translation by hand: it is what guests read
	var title app.Translation
	for _, x := range win.Translations {
		if x.Lang == "en" && x.Text == "en:本店招牌" {
			title = x
		}
	}
	if title.EntityID == 0 {
		t.Fatalf("no English of the title: %+v", win.Translations)
	}
	noErr(t, a.SaveTranslation(ctx, s.branchID, app.TranslationEdit{Entity: "theme_text", EntityID: title.EntityID, Field: "hello.title", Lang: "en",
		Text: "Our signature"}, owner))
	if th = page("en"); th.TextsTr["hello.title"] != "Our signature" {
		t.Fatalf("the owner's own English: %+v", th.TextsTr)
	}

	// new words: the machine's translation of the old ones is not shown
	mine.Sections[3].Settings["title"] = "今日特价"
	noErr(t, save(mine))
	noErr(t, a.PublishTheme(ctx, s.branchID, 0, "delivery", owner))
	if th = page("th"); th.TextsTr["picks.title"] != "" || th.TextsTr["hello.title"] != "th:本店招牌" {
		t.Fatalf("after the picks' title changed: %+v", th.TextsTr)
	}

	// a server that no longer offers the template shows the default
	app.SetThemeDev(false)
	if th = page("zh"); th.Key != "classic" || len(th.Sections) != 0 {
		t.Fatalf("the page without the template: %+v", th)
	}
}
