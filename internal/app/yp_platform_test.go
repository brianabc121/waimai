package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 常用电话 (HY60): the platform keeps them for a country, or one of its
// cities; the directory's first page shows the country's first, then the
// city's own, never another city's; one not checked for 90 days is counted
// on the tab until an editor checks it again.
func TestYpHotlines(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	c := ypCity(t)
	other := newMeetupCity(t)
	// the fake countries are the tests' own: an earlier run's numbers go
	_, err := testApp.DB.Exec(ctx, `DELETE FROM yp_hotlines WHERE country_code IN ($1, $2)`, c.p.cc, other.p.cc)
	noErr(t, err)

	all := &app.YpHotline{}
	if _, err := testApp.SaveYpHotline(ctx, admin, 0, app.YpHotlineIn{Country: c.p.cc, Names: map[string]string{"en": "Police"}, Phone: "911"}); ypCode(t, err) != "VALIDATION" {
		t.Fatalf("a name in Chinese, at least: %v", err)
	}
	if _, err := testApp.SaveYpHotline(ctx, admin, 0, app.YpHotlineIn{Country: c.p.cc, Names: map[string]string{"zh": "报警"}, Phone: "call 911"}); ypCode(t, err) != "VALIDATION" {
		t.Fatalf("a number as it is dialled: %v", err)
	}
	if _, err := testApp.SaveYpHotline(ctx, admin, 0, app.YpHotlineIn{Country: c.p.cc, PlazaID: other.plaza, Names: map[string]string{"zh": "报警"}, Phone: "911"}); ypCode(t, err) != "VALIDATION" {
		t.Fatalf("a city of the country: %v", err)
	}
	all, err = testApp.SaveYpHotline(ctx, admin, 0, app.YpHotlineIn{Country: c.p.cc, Names: map[string]string{"zh": "报警 · 急救", "en": "Police · Ambulance"},
		Notes: map[string]string{"zh": "全国紧急电话"}, Phone: "911", Source: "https://example.gov/911", Sort: 10})
	noErr(t, err)
	city, err := testApp.SaveYpHotline(ctx, admin, 0, app.YpHotlineIn{Country: c.p.cc, PlazaID: c.plaza, Names: map[string]string{"zh": "领事馆 领事保护"},
		Phone: "+63 32 343 0008", Sort: 1})
	noErr(t, err)
	if all.CheckedAt == "" || all.Due || city.City == "" {
		t.Fatalf("saved, checked today: %+v %+v", all, city)
	}
	_, err = testApp.SaveYpHotline(ctx, admin, 0, app.YpHotlineIn{Country: other.p.cc, Names: map[string]string{"zh": "别国的"}, Phone: "117"})
	noErr(t, err)

	home, err := testApp.YpHomeOf(ctx, 0, c.plaza, nil)
	noErr(t, err)
	if len(home.Hotlines) != 2 || home.Hotlines[0].ID != all.ID || home.Hotlines[1].ID != city.ID || home.Hotlines[0].Source != "" ||
		home.Hotlines[0].Notes["zh"] != "全国紧急电话" {
		t.Fatalf("the country's first, then the city's, no source: %+v", home.Hotlines)
	}

	// 90 days on, the tab counts it until it is checked again
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_hotlines SET checked_at = current_date - 100 WHERE id=$1`, all.ID)
	noErr(t, err)
	tab, err := testApp.AdminYps(ctx, "all", "", "", 0)
	noErr(t, err)
	list, err := testApp.AdminYpHotlines(ctx, c.p.cc)
	noErr(t, err)
	if tab.Hotlines < 1 || len(list) != 2 || !list[0].Due || list[0].Source == "" {
		t.Fatalf("due: %d %+v", tab.Hotlines, list)
	}
	again, err := testApp.CheckYpHotline(ctx, admin, all.ID)
	noErr(t, err)
	if again.Due {
		t.Fatalf("checked again: %+v", again)
	}
	// changing it without saying it was checked keeps its date
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_hotlines SET checked_at = current_date - 100 WHERE id=$1`, city.ID)
	noErr(t, err)
	moved, err := testApp.SaveYpHotline(ctx, admin, city.ID, app.YpHotlineIn{Country: c.p.cc, PlazaID: c.plaza, Names: map[string]string{"zh": "总领馆 领事保护"},
		Phone: "+63 32 343 0008"})
	noErr(t, err)
	if !moved.Due || moved.Names["zh"] != "总领馆 领事保护" {
		t.Fatalf("changed, not checked: %+v", moved)
	}
	noErr(t, testApp.DeleteYpHotline(ctx, admin, city.ID))
	home, err = testApp.YpHomeOf(ctx, 0, c.plaza, nil)
	noErr(t, err)
	if len(home.Hotlines) != 1 {
		t.Fatalf("taken away: %+v", home.Hotlines)
	}
	if err := testApp.DeleteYpHotline(ctx, admin, city.ID); ypCode(t, err) != "YP_HOTLINE_NOT_FOUND" {
		t.Fatalf("gone: %v", err)
	}
}

// The platform lists what only it lists (HY17, HY61): a consulate, with a
// name nobody else may use, 平台核实 and out at once, its numbers shown at
// once; recommended and talked about through its post, the platform's;
// changed and checked again by its editors, counted on the tab when not
// checked for 90 days; nobody's to claim or ask; deleted by the platform.
func TestYpPlatform(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	c := ypCity(t)
	at := app.LatLng{c.p.lat + 0.005, c.p.lng}
	in := app.AdminYpEntryIn{Kind: "org", Category: "embassy", Name: "中国驻测试国使馆 " + wordOf("e", 4), Tagline: "领事保护",
		Phones: []string{"+63 2 8231 1033"}, Website: "https://embassy.example.gov", PlaceMode: "shop", Address: "Roxas Blvd 2330",
		At: &at, Hours: app.YpHours{Mode: "24h"}, Langs: []string{"zh", "en"}, Note: "照官网核对"}

	// a customer cannot, a person's services are their own, a point is needed
	if _, err := c.ypShop(t, old(t), func(y *app.YpIn) { y.Kind, y.Category, y.Name = "org", "embassy", "使馆 "+wordOf("x", 4) }); err == nil {
		t.Fatal("only the platform lists a consulate")
	}
	p := in
	p.Kind = "person"
	if _, err := testApp.AdminCreateYp(ctx, admin, p); ypCode(t, err) != "VALIDATION" {
		t.Fatalf("a person's are theirs: %v", err)
	}
	p = in
	p.At = nil
	if _, err := testApp.AdminCreateYp(ctx, admin, p); ypCode(t, err) != "VALIDATION" {
		t.Fatalf("on the map: %v", err)
	}
	p = in
	p.Kind = "business"
	if _, err := testApp.AdminCreateYp(ctx, admin, p); ypCode(t, err) != "YP_KIND_CATEGORY" {
		t.Fatalf("its category's kinds: %v", err)
	}

	saved, err := testApp.AdminCreateYp(ctx, admin, in)
	noErr(t, err)
	if saved.Status != "live" || saved.PostID == 0 {
		t.Fatalf("out at once: %+v", saved)
	}
	var author string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT author FROM posts WHERE id=$1`, saved.PostID).Scan(&author))
	if author != "platform" {
		t.Fatalf("its post is the platform's: %q", author)
	}
	reader := old(t)
	page, err := testApp.YpByCode(ctx, reader, saved.Code, "zh", nil)
	noErr(t, err)
	if !page.ByPlatform || page.ByOthers || !slices.Contains(page.Marks, "platform") || page.Numbers == nil || len(page.Numbers.Phones) != 1 ||
		page.Numbers.Phones[0] != "+63282311033" || page.Claim || page.Ask || page.Appeal || page.Post == nil {
		t.Fatalf("its page: %+v", page)
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "embassy"}, saved.Code) == nil {
		t.Fatal("in its category")
	}
	if _, err := testApp.LikePost(ctx, reader, saved.PostID, true); err != nil {
		t.Fatalf("recommended: %v", err)
	}
	cm, err := testApp.AddComment(ctx, reader, saved.PostID, app.CommentIn{Body: "周六也能办护照吗 " + wordOf("c", 6)})
	noErr(t, err)
	if cm.ID == 0 {
		t.Fatal("talked about")
	}

	// the platform's tab: its own, due after 90 days until checked again
	tab, err := testApp.AdminYps(ctx, "platform", saved.Code, "", 0)
	noErr(t, err)
	if len(tab.Entries) != 1 || !tab.Entries[0].ByPlatform || tab.Entries[0].Due {
		t.Fatalf("the platform's own: %+v", tab.Entries)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE yp_entries SET confirmed_at = now() - interval '100 days' WHERE id=$1`, saved.ID)
	noErr(t, err)
	tab, err = testApp.AdminYps(ctx, "platform", saved.Code, "", 0)
	noErr(t, err)
	if !tab.Entries[0].Due || tab.Platform < 1 {
		t.Fatalf("due: %+v %d", tab.Entries[0], tab.Platform)
	}
	noErr(t, testApp.AdminConfirmYp(ctx, admin, saved.ID))
	one, err := testApp.AdminYpOf(ctx, saved.ID)
	noErr(t, err)
	if one.Due {
		t.Fatal("checked again")
	}

	// changed by its editors
	ch := in
	ch.Name, ch.Extra = "中国驻测试国大使馆 "+wordOf("f", 4), []string{"government"}
	_, err = testApp.AdminEditYp(ctx, admin, saved.ID, ch)
	noErr(t, err)
	one, err = testApp.AdminYpOf(ctx, saved.ID)
	noErr(t, err)
	if one.Name != ch.Name || len(one.Extra) != 1 || one.Extra[0] != "government" || !one.Verified {
		t.Fatalf("changed: %+v", one)
	}
	// a customer's entry is theirs to change
	shop, err := c.ypShop(t, old(t), nil)
	noErr(t, err)
	if _, err := testApp.AdminEditYp(ctx, admin, shop.ID, ch); ypCode(t, err) != "YP_NOT_PLATFORM" {
		t.Fatalf("not the platform's: %v", err)
	}
	if err := testApp.AdminDeleteYp(ctx, admin, shop.ID, ""); ypCode(t, err) != "YP_NOT_PLATFORM" {
		t.Fatalf("not the platform's to delete: %v", err)
	}

	noErr(t, testApp.AdminDeleteYp(ctx, admin, saved.ID, "搬走了"))
	if _, err := testApp.YpByCode(ctx, reader, saved.Code, "zh", nil); err == nil {
		t.Fatal("deleted")
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "embassy"}, saved.Code) != nil {
		t.Fatal("off the list")
	}
}
