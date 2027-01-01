package app_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 黄页 (docs/YELLOW_PAGES_DESIGN.md): listing an entry, the same shop
// listed before, the numbers checked, what is looked at first and never
// listed, how many, the lists and the numbers shown one at a time, the
// platform's tab.

// ypNumber is a mobile number no customer has.
func ypNumber() string {
	return fmt.Sprintf("+63977%07d", (time.Now().UnixNano()/1000+seq.Add(1))%1e7)
}

// ypRules sets the platform's numbers of the directory for a test and puts
// the defaults back after it.
func ypRules(t *testing.T, mod func(*app.YpRules)) {
	t.Helper()
	ctx := context.Background()
	admin := adminActor(t)
	base, err := testApp.YpRulesOf(ctx)
	noErr(t, err)
	r := base
	mod(&r)
	_, err = testApp.SaveYpRules(ctx, admin, r)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveYpRules(context.Background(), admin, base)
		noErr(t, err)
	})
}

// ypShop is a shop of the customer's own in the city, its fields changed by mod.
func (c *meetupCity) ypShop(t *testing.T, who int64, mod func(*app.YpIn)) (*app.SavedYp, error) {
	t.Helper()
	at := app.LatLng{c.p.lat + 0.01, c.p.lng + 0.01}
	in := app.YpIn{Kind: "business", Own: true, Category: "chinese-restaurant", Name: "老王川菜 " + wordOf("w", 5), Tagline: "正宗川味",
		Intro: "水煮鱼、回锅肉，二十年老店", Phones: []string{ypNumber()}, PlaceMode: "shop", Address: "Jupiter St 12, Makati", At: &at,
		Hours: app.YpHours{Mode: "24h"}, Langs: []string{"zh", "en"}, NotesOK: true, NotSame: true}
	if mod != nil {
		mod(&in)
	}
	return testApp.CreateYp(context.Background(), who, in, uniq("yp"))
}

func ypCode(t *testing.T, err error) string {
	t.Helper()
	var e *app.Error
	if !errors.As(err, &e) {
		t.Fatalf("want an app error, got %v", err)
	}
	return e.Code
}

func ypListed(t *testing.T, q app.YpQuery, code string) *app.YpCard {
	t.Helper()
	out, err := testApp.YpEntries(context.Background(), q)
	noErr(t, err)
	for _, e := range out.Entries {
		if e.Code == code {
			return e
		}
	}
	return nil
}

func ypCity(t *testing.T) *meetupCity {
	t.Helper()
	c := newMeetupCity(t)
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.AddsDay = 20, 20 })
	return c
}

// A shop listed by its owner goes out at once, in its category, its
// numbers shown one entry at a time; it is recommended and talked about
// through its post, never by its keeper (HY5–HY12, HY28).
func TestYpShop(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	owner := old(t)
	shop, err := c.ypShop(t, owner, nil)
	noErr(t, err)
	if shop.Status != "live" || len(shop.Code) != 8 || shop.PostID == 0 {
		t.Fatalf("listed: %+v", shop)
	}
	reader := old(t)
	q := app.YpQuery{Viewer: reader, PlazaID: c.plaza, Category: "chinese-restaurant"}
	card := ypListed(t, q, shop.Code)
	if card == nil || card.Category.Top != "food" || card.DistanceKm == nil || card.Open.State != "open" || !card.Phones {
		t.Fatalf("its card: %+v", card)
	}
	// the first level holds its own, and search finds the name and the number
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "food"}, shop.Code) == nil {
		t.Fatal("in its first-level category")
	}
	page, err := testApp.YpByCode(ctx, reader, shop.Code, "zh", nil)
	noErr(t, err)
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Q: page.Name[len("老王川菜 "):]}, shop.Code) == nil {
		t.Fatal("search by name")
	}
	mine, err := testApp.YpByCode(ctx, owner, shop.Code, "zh", nil)
	noErr(t, err)
	if mine.Numbers == nil || len(mine.Numbers.Phones) != 1 || mine.Mine == nil {
		t.Fatalf("the keeper sees their numbers: %+v", mine)
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Q: mine.Numbers.Phones[0]}, shop.Code) == nil {
		t.Fatal("a shop is found by its number")
	}
	// the page gives no numbers; one signed in asks for them
	if page.Numbers != nil || page.Lat == nil || page.Address == "" || page.Post == nil {
		t.Fatalf("its page: %+v", page)
	}
	nums, err := testApp.RevealYp(ctx, reader, shop.Code)
	noErr(t, err)
	if len(nums.Phones) != 1 || nums.Left == nil || *nums.Left != 29 {
		t.Fatalf("its numbers: %+v", nums)
	}
	// the same one again that day is not counted
	nums, err = testApp.RevealYp(ctx, reader, shop.Code)
	noErr(t, err)
	if *nums.Left != 29 {
		t.Fatalf("again: %+v", nums)
	}
	// recommended through its post, not by the one who listed it
	n, err := testApp.LikePost(ctx, reader, shop.PostID, true)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("recommended: %d", n)
	}
	if _, err := testApp.LikePost(ctx, owner, shop.PostID, true); ypCode(t, err) != "YP_OWN_REC" {
		t.Fatalf("own: %v", err)
	}
	cm, err := testApp.AddComment(ctx, reader, shop.PostID, app.CommentIn{Body: "水煮鱼很好吃，老板人很好 " + wordOf("p", 6)})
	noErr(t, err)
	// its keeper folds a comment, never takes it down (HY31)
	if err := testApp.DeleteCommentOnMyPost(ctx, owner, cm.ID); ypCode(t, err) != "YP_COMMENT_FOLD" {
		t.Fatalf("taken down: %v", err)
	}
	noErr(t, testApp.FoldYpComment(ctx, owner, cm.ID, true))
	noErr(t, testApp.FoldYpComment(ctx, owner, cm.ID, false))
	if err := testApp.FoldYpComment(ctx, reader, cm.ID, true); err == nil {
		t.Fatal("only its keeper folds")
	}
	// its post is never in the feed, nor changed as a post
	if has(feedIDs(t, app.PostViewer{}, c.plaza, app.PlazaQuery{Tab: "new"}), shop.PostID) {
		t.Fatal("not in the feed")
	}
	if err := testApp.DeleteMyPost(ctx, owner, shop.PostID); ypCode(t, err) != "YP_POST" {
		t.Fatalf("deleted as a post: %v", err)
	}
	home, err := testApp.YpHomeOf(ctx, reader, c.plaza, nil)
	noErr(t, err)
	if home.Total < 1 || len(home.New) < 1 || home.Mode != "open" {
		t.Fatalf("home: %+v", home)
	}
	found := false
	for _, top := range home.Categories {
		for _, s := range top.Subs {
			if s.Slug == "chinese-restaurant" && s.Count >= 1 && top.Count >= 1 {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("counted in its category")
	}
	// paused: out of the list, its page says it is folded; back again
	noErr(t, testApp.PauseYp(ctx, owner, shop.Code, true))
	if ypListed(t, q, shop.Code) != nil {
		t.Fatal("paused is not listed")
	}
	page, err = testApp.YpByCode(ctx, reader, shop.Code, "zh", nil)
	noErr(t, err)
	if page.State != "folded" || page.Post != nil {
		t.Fatalf("paused page: %+v", page)
	}
	if _, err := testApp.RevealYp(ctx, old(t), shop.Code); err == nil {
		t.Fatal("no numbers while paused")
	}
	if _, err := testApp.LikePost(ctx, old(t), shop.PostID, true); err == nil {
		t.Fatal("no recommendation while paused")
	}
	noErr(t, testApp.PauseYp(ctx, owner, shop.Code, false))
	if ypListed(t, q, shop.Code) == nil {
		t.Fatal("back")
	}
	// changed: the name moves a recommended entry not; deleted: gone with its post
	_, err = testApp.EditYp(ctx, owner, shop.Code, app.YpIn{Category: "hotpot-bbq", Name: page.Name, Phones: mine.Numbers.Phones,
		PlaceMode: "shop", Address: "Jupiter St 14, Makati", At: &app.LatLng{c.p.lat + 0.01, c.p.lng + 0.01}, Hours: app.YpHours{Mode: "ask"}})
	noErr(t, err)
	if card := ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "hotpot-bbq"}, shop.Code); card == nil || card.Open.State != "ask" || card.Recs != 1 {
		t.Fatalf("changed: %+v", card)
	}
	noErr(t, testApp.DeleteYp(ctx, owner, shop.Code))
	if _, err := testApp.YpByCode(ctx, owner, shop.Code, "zh", nil); ypCode(t, err) != "YP_NOT_FOUND" {
		t.Fatalf("deleted: %v", err)
	}
	var st string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM posts WHERE id=$1`, shop.PostID).Scan(&st))
	if st != "deleted" {
		t.Fatalf("its post: %s", st)
	}
}

// A person's services: their numbers checked by our code, where they live
// never given; they are seen where they go (HY2, HY21, §15).
func TestYpPersonVisits(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	home := app.LatLng{c.p.lat, c.p.lng + 0.02}
	in := app.YpIn{Kind: "person", Own: true, Category: "aircon", Name: "阿强空调清洗", Intro: "上门清洗挂机柜机", PlaceMode: "visit",
		At: &home, VisitKm: 5, Address: "my home 5F", Hours: app.YpHours{Mode: "week", Days: [][][2]string{{{"08:00", "20:00"}}, {}, {}, {}, {}, {}, {}}},
		NotesOK: true, NotSame: true}
	// another number of theirs takes our code first
	other := ypNumber()
	in.Phones = []string{other}
	if _, err := testApp.CreateYp(ctx, who, in, uniq("yp")); ypCode(t, err) != "YP_PHONE_UNCHECKED" {
		t.Fatalf("unchecked: %v", err)
	}
	dev, err := testApp.YpPhoneCode(ctx, who, other, "PH", "")
	noErr(t, err)
	if dev == "" {
		t.Skip("codes are not echoed here")
	}
	if _, err := testApp.YpPhoneCheck(ctx, who, other, "PH", "000000x"); err == nil {
		t.Fatal("a wrong code")
	}
	dev, err = testApp.YpPhoneCode(ctx, who, other, "PH", "")
	if err != nil {
		// a minute between two codes
		_, err := testApp.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, other)
		noErr(t, err)
		dev, err = testApp.YpPhoneCode(ctx, who, other, "PH", "")
		noErr(t, err)
	}
	_, err = testApp.YpPhoneCheck(ctx, who, other, "PH", dev)
	noErr(t, err)
	in.Phones = []string{other, phoneOf(t, who)}
	got, err := testApp.CreateYp(ctx, who, in, uniq("yp"))
	noErr(t, err)
	// near where they start: listed, with how far they go and no distance
	near := app.LatLng{home[0] + 0.02, home[1]}
	card := ypListed(t, app.YpQuery{PlazaID: c.plaza, At: &near, Category: "aircon"}, got.Code)
	if card == nil || card.VisitKm != 5 || card.DistanceKm != nil || len(card.Marks) == 0 || card.Marks[0] != "phone" {
		t.Fatalf("near: %+v", card)
	}
	// 20 km off, in the same city: not
	far := app.LatLng{home[0] + 0.18, home[1]}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, At: &far, Category: "aircon"}, got.Code) != nil {
		t.Fatal("too far for them")
	}
	page, err := testApp.YpByCode(ctx, old(t), got.Code, "zh", &near)
	noErr(t, err)
	if page.Lat != nil || page.Lng != nil || page.Address != "" || page.DistanceKm != nil {
		t.Fatalf("where they live is not given: %+v", page)
	}
	// nor in its post
	var plat, plng float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lat, lng FROM posts WHERE id=$1`, got.PostID).Scan(&plat, &plng))
	if plat == home[0] && plng == home[1] {
		t.Fatal("its post is near, not at their home")
	}
	// a person's services are listed by that person only
	in.Own = false
	if _, err := testApp.CreateYp(ctx, old(t), in, uniq("yp")); ypCode(t, err) != "YP_PERSON_OWN" {
		t.Fatalf("someone else's person: %v", err)
	}
}

// What is never listed, what only the platform lists, what is looked at
// first, a number of someone else's account, the same shop again, how
// many (HY18–HY25, HY50, HY51).
func TestYpGuards(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	cases := []struct {
		code string
		mod  func(*app.YpIn)
	}{
		{"YP_BANNED", func(in *app.YpIn) { in.Intro = "专业换汇，汇率好" }},
		{"YP_RESERVED_NAME", func(in *app.YpIn) { in.Name = "中国大使馆签证处" }},
		{"YP_PLATFORM_ONLY", func(in *app.YpIn) { in.Kind, in.Category = "org", "embassy" }},
		{"YP_KIND_CATEGORY", func(in *app.YpIn) { in.Kind = "org" }},
		{"YP_LINK", func(in *app.YpIn) { in.Intro = "看菜单 www.example.com" }},
		{"VALIDATION", func(in *app.YpIn) { in.Website = "ftp://x" }},
	}
	for _, k := range cases {
		if _, err := c.ypShop(t, who, k.mod); ypCode(t, err) != k.code {
			t.Fatalf("%s: %v", k.code, err)
		}
	}
	// a category looked at first: waits for the platform
	clinic, err := c.ypShop(t, who, func(in *app.YpIn) { in.Category, in.Name = "clinic", "仁爱诊所 "+wordOf("c", 4) })
	noErr(t, err)
	if clinic.Status != "review" {
		t.Fatalf("held: %+v", clinic)
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "clinic"}, clinic.Code) != nil {
		t.Fatal("not listed while it waits")
	}
	// someone else's account number on a shop one recommends
	friend, _ := customer(t)
	if _, err := c.ypShop(t, who, func(in *app.YpIn) { in.Own, in.Phones = false, []string{phoneOf(t, friend)} }); ypCode(t, err) != "YP_PERSONAL_NUMBER" {
		t.Fatalf("a person's number: %v", err)
	}
	// the same number again: the same shop, unless they say it is not
	first, err := c.ypShop(t, who, nil)
	noErr(t, err)
	page, err := testApp.YpByCode(ctx, who, first.Code, "zh", nil)
	noErr(t, err)
	num := page.Numbers.Phones[0]
	other := old(t)
	_, err = c.ypShop(t, other, func(in *app.YpIn) { in.Own, in.Phones, in.NotSame = false, []string{num}, false })
	if ypCode(t, err) != "YP_SAME" {
		t.Fatalf("the same: %v", err)
	}
	var e *app.Error
	errors.As(err, &e)
	details, _ := e.Details.(map[string]any)
	if list, _ := details["entries"].([]app.YpSame); len(list) != 1 || list[0].Code != first.Code || list[0].Why != "phone" {
		t.Fatalf("which: %+v", e.Details)
	}
	same, err := testApp.YpSameOf(ctx, other, app.YpSameIn{Phones: []string{num}, Country: "PH"})
	noErr(t, err)
	if len(same) != 1 {
		t.Fatalf("asked while filling in: %+v", same)
	}
	// a number on so many entries at most
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.AddsDay, r.PhoneMax = 20, 20, 2 })
	_, err = c.ypShop(t, other, func(in *app.YpIn) { in.Own, in.Phones = false, []string{num} })
	noErr(t, err)
	if _, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own, in.Phones = false, []string{num} }); ypCode(t, err) != "YP_PHONE_FULL" {
		t.Fatalf("full: %v", err)
	}
	// how many of one's own at once; a new account one, and looked at first
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.AddsDay, r.MaxOwn = 20, 20, 2 })
	if _, err := c.ypShop(t, who, nil); ypCode(t, err) != "YP_LIMIT" {
		t.Fatalf("own at once: %v", err)
	}
	newbie := pal(t)
	q, err := testApp.YpQuotaOf(ctx, newbie, "", nil)
	noErr(t, err)
	if !q.Newbie || q.Max != 1 || !q.NeedNotes {
		t.Fatalf("a new account: %+v", q)
	}
	if _, err := c.ypShop(t, newbie, func(in *app.YpIn) { in.NotesOK = false }); ypCode(t, err) != "YP_NOTES" {
		t.Fatalf("the notes: %v", err)
	}
	nb, err := c.ypShop(t, newbie, nil)
	noErr(t, err)
	if nb.Status != "review" {
		t.Fatalf("a new account's waits: %+v", nb)
	}
	// so many a day, whatever they are
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.AddsDay = 1, 20 })
	if _, err := c.ypShop(t, other, func(in *app.YpIn) { in.Own = false }); ypCode(t, err) != "DAILY_LIMIT" {
		t.Fatalf("a day: %v", err)
	}
}

// Numbers shown so many a day, and one looking at too many in an hour
// sees none for a while (HY12, HY55).
func TestYpReveals(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.RevealsDay, r.RevealsHour = 20, 2, 100 })
	var codes []string
	for range 3 {
		e, err := c.ypShop(t, old(t), nil)
		noErr(t, err)
		codes = append(codes, e.Code)
	}
	reader := old(t)
	for _, code := range codes[:2] {
		_, err := testApp.RevealYp(ctx, reader, code)
		noErr(t, err)
	}
	if _, err := testApp.RevealYp(ctx, reader, codes[2]); ypCode(t, err) != "YP_REVEAL_LIMIT" {
		t.Fatalf("a day: %v", err)
	}
	// seen before that day: shown again
	_, err := testApp.RevealYp(ctx, reader, codes[0])
	noErr(t, err)
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.RevealsDay, r.RevealsHour = 20, 100, 2 })
	fast := old(t)
	for _, code := range codes[:2] {
		_, err := testApp.RevealYp(ctx, fast, code)
		noErr(t, err)
	}
	if _, err := testApp.RevealYp(ctx, fast, codes[2]); ypCode(t, err) != "YP_REVEAL_STOP" {
		t.Fatalf("an hour: %v", err)
	}
	// stopped: a number seen today is not shown either, until the stop ends
	var stop *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT yp_reveal_stop FROM community_profiles WHERE customer_id=$1`, fast).Scan(&stop))
	if stop == nil || stop.Before(time.Now().Add(23*time.Hour)) {
		t.Fatalf("stopped until: %v", stop)
	}
	ypRules(t, func(r *app.YpRules) { r.NewDay, r.RevealsDay, r.RevealsHour = 20, 100, 100 })
	if _, err := testApp.RevealYp(ctx, fast, codes[2]); ypCode(t, err) != "YP_REVEAL_STOP" {
		t.Fatalf("still stopped: %v", err)
	}
}

// The platform's tab: what waits, approving it through its post's case,
// 平台核实, folding one, keeping one from listing (HY53, §13).
func TestYpAdmin(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	admin := adminActor(t)
	who := old(t)
	held, err := c.ypShop(t, who, func(in *app.YpIn) { in.Category, in.Name = "dentist", "微笑牙科 "+wordOf("d", 4) })
	noErr(t, err)
	list, err := testApp.AdminYps(ctx, "review", held.Code, "", 0)
	noErr(t, err)
	if len(list.Entries) != 1 || list.Entries[0].CaseID == 0 || list.Entries[0].Keeper == nil || len(list.Entries[0].Phones) != 1 {
		t.Fatalf("waiting: %+v", list)
	}
	noErr(t, testApp.DecideCase(ctx, admin, list.Entries[0].CaseID, app.DecideIn{Decision: "keep"}))
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "dentist"}, held.Code) == nil {
		t.Fatal("out once approved")
	}
	verified := true
	noErr(t, testApp.AdminSetYp(ctx, admin, held.ID, app.AdminYpIn{Verified: &verified}))
	card := ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "dentist", Marked: true}, held.Code)
	if card == nil || card.Marks[len(card.Marks)-1] != "platform" {
		t.Fatalf("平台核实: %+v", card)
	}
	fold := true
	noErr(t, testApp.AdminSetYp(ctx, admin, held.ID, app.AdminYpIn{Fold: &fold, Note: "电话打不通"}))
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "dentist"}, held.Code) != nil {
		t.Fatal("folded is not listed")
	}
	mine, err := testApp.MyYp(ctx, who, "")
	noErr(t, err)
	if len(mine.Entries) != 1 || mine.Entries[0].State != "folded" || mine.Entries[0].FoldWhy != "platform" {
		t.Fatalf("my directory: %+v", mine.Entries)
	}
	// a fold of the platform's is not undone by its keeper
	noErr(t, testApp.PauseYp(ctx, who, held.Code, false))
	if p, _ := testApp.YpByCode(ctx, old(t), held.Code, "zh", nil); p == nil || p.State != "folded" {
		t.Fatalf("still folded: %+v", p)
	}
	noErr(t, testApp.BlockYpKeeper(ctx, admin, held.ID, 7, "冒充"))
	if _, err := c.ypShop(t, who, nil); ypCode(t, err) != "YP_BLOCKED" {
		t.Fatalf("kept from listing: %v", err)
	}
	q, err := testApp.YpQuotaOf(ctx, who, "", nil)
	noErr(t, err)
	if q.Why != "blocked" || q.BlockedUntil == nil {
		t.Fatalf("its quota: %+v", q)
	}
	// the categories: a new one, its slug locked once used
	top, err := testApp.YpCategoriesAll(ctx)
	noErr(t, err)
	if len(top) < 12 {
		t.Fatalf("categories: %d", len(top))
	}
	cat, err := testApp.SaveYpCategory(ctx, admin, 0, app.YpCategoryIn{Parent: top[0].Slug, Slug: wordOf("t", 8), Names: map[string]string{"zh": "测试小类", "en": "Test"},
		Mode: "open", Kinds: []string{"business"}})
	noErr(t, err)
	noErr(t, testApp.DeleteYpCategory(ctx, admin, cat.ID))
	// the country's switch: read only, then off
	noErr(t, testApp.SetYpCountry(ctx, admin, c.p.cc, "off"))
	t.Cleanup(func() { noErr(t, testApp.SetYpCountry(context.Background(), admin, c.p.cc, "open")) })
	home, err := testApp.YpHomeOf(ctx, 0, c.plaza, nil)
	noErr(t, err)
	if home.Mode != "off" || home.Total != 0 {
		t.Fatalf("off: %+v", home)
	}
	noErr(t, testApp.SetYpCountry(ctx, admin, c.p.cc, "view"))
	if _, err := c.ypShop(t, old(t), nil); ypCode(t, err) != "YP_OFF" {
		t.Fatalf("read only: %v", err)
	}
}

// One who closes their account: their own entries go; a shop they
// recommended stays, kept by no one (§15).
func TestYpCloseAccount(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	who := old(t)
	own, err := c.ypShop(t, who, nil)
	noErr(t, err)
	rec, err := c.ypShop(t, who, func(in *app.YpIn) { in.Own = false })
	noErr(t, err)
	noErr(t, testApp.CloseAccount(ctx, who, "注销"))
	if _, err := testApp.YpByCode(ctx, 0, own.Code, "zh", nil); ypCode(t, err) != "YP_NOT_FOUND" {
		t.Fatalf("their own: %v", err)
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, rec.Code) == nil {
		t.Fatal("the shop they recommended stays")
	}
	page, err := testApp.YpByCode(ctx, 0, rec.Code, "zh", nil)
	noErr(t, err)
	if page.Post == nil {
		t.Fatal("with its post")
	}
	var adder *int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT added_by FROM yp_entries WHERE id=$1`, rec.ID).Scan(&adder))
	if adder != nil {
		t.Fatal("no longer theirs")
	}
}
