package app_test

import (
	"context"
	"math"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 同时发到动态 (docs/YELLOW_PAGES_DESIGN.md HY26, §22.8): an entry's post
// goes to the feed when its lister says, as the day's post; later, once;
// a strict city's waits for the platform, the entry out meanwhile. A
// store's is its plaza post of the day, and not sent when that is out.
func TestYpFeed(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts = 0, 0, 1, 1 })
	feed := func() []int64 { return feedIDs(t, app.PostViewer{Lang: "zh"}, c.plaza, app.PlazaQuery{Tab: "new"}) }
	mineOf := func(who int64, code string) *app.YpMineCard {
		t.Helper()
		m, err := testApp.MyYp(ctx, who, "PH")
		noErr(t, err)
		for _, e := range m.Entries {
			if e.Code == code {
				return e
			}
		}
		t.Fatalf("not in 我的黄页: %s", code)
		return nil
	}

	// not said: its page only, and not the day's post
	a := old(t)
	shop, err := c.ypShop(t, a, nil)
	noErr(t, err)
	if shop.Feed != "" || slices.Contains(feed(), shop.PostID) {
		t.Fatalf("not sent: %+v", shop)
	}
	if m := mineOf(a, shop.Code); m.Feed != "" || !m.Feedable {
		t.Fatalf("may send it later: %+v", m)
	}
	_, err = customerPost(t, a, c.s, "今天的一条 "+wordOf("w", 6))
	noErr(t, err)
	// sent later, it is a post of the day: past the day's, refused
	_, err = testApp.YpToFeed(ctx, a, shop.Code)
	wantCode(t, err, "DAILY_LIMIT")
	noErr(t, testApp.PauseYp(ctx, a, shop.Code, true))
	_, err = testApp.YpToFeed(ctx, a, shop.Code)
	wantCode(t, err, "YP_NOT_LIVE")
	if m := mineOf(a, shop.Code); m.Feedable {
		t.Fatalf("a paused one is not sent: %+v", m)
	}
	// nor by anyone else
	_, err = testApp.YpToFeed(ctx, old(t), shop.Code)
	wantCode(t, err, "YP_NOT_FOUND")

	// said as it is listed: in the feed, with its card, and the day's post
	b := old(t)
	sent, err := c.ypShop(t, b, func(in *app.YpIn) { in.ToFeed = true })
	noErr(t, err)
	if sent.Feed != "in" || sent.Status != "live" || !slices.Contains(feed(), sent.PostID) {
		t.Fatalf("sent: %+v", sent)
	}
	if st, pl := plazaRow(t, sent.PostID); st != "published" || pl != "in" {
		t.Fatalf("its post: %s %s", st, pl)
	}
	_, err = customerPost(t, b, c.s, "又一条 "+wordOf("w", 6))
	wantCode(t, err, "DAILY_LIMIT")
	_, err = testApp.YpToFeed(ctx, b, sent.Code)
	wantCode(t, err, "YP_FED")
	if m := mineOf(b, sent.Code); m.Feed != "in" || m.Feedable {
		t.Fatalf("sent already: %+v", m)
	}
	// paused, it leaves the feed; back, it is there again
	noErr(t, testApp.PauseYp(ctx, b, sent.Code, true))
	if slices.Contains(feed(), sent.PostID) {
		t.Fatal("a paused one is not in the feed")
	}
	noErr(t, testApp.PauseYp(ctx, b, sent.Code, false))
	if !slices.Contains(feed(), sent.PostID) {
		t.Fatal("back in the feed")
	}
	// liked in the feed is recommended in the directory: the same post
	reader := old(t)
	_, err = testApp.LikePost(ctx, reader, sent.PostID, true)
	noErr(t, err)
	if card := ypListed(t, app.YpQuery{Viewer: reader, PlazaID: c.plaza, Category: "chinese-restaurant"}, sent.Code); card == nil || card.Recs != 1 {
		t.Fatalf("its recommendations: %+v", card)
	}
	// past the day's posts, it is not listed either
	d := old(t)
	_, err = customerPost(t, d, c.s, "今天的 "+wordOf("w", 6))
	noErr(t, err)
	_, err = c.ypShop(t, d, func(in *app.YpIn) { in.ToFeed = true })
	wantCode(t, err, "DAILY_LIMIT")

	// later, once
	e := old(t)
	later, err := c.ypShop(t, e, nil)
	noErr(t, err)
	got, err := testApp.YpToFeed(ctx, e, later.Code)
	noErr(t, err)
	if got.Feed != "in" || !slices.Contains(feed(), later.PostID) {
		t.Fatalf("sent later: %+v", got)
	}
	_, err = testApp.YpToFeed(ctx, e, later.Code)
	wantCode(t, err, "YP_FED")

	// a strict city: the feed waits for the platform, the entry is out
	state := func(st string) {
		t.Helper()
		noErr(t, testApp.SetPlazaState(ctx, adminActor(t), c.plaza, app.PlazaStateIn{State: st}))
	}
	t.Cleanup(func() { state("normal") })
	state("strict")
	f := old(t)
	held, err := c.ypShop(t, f, func(in *app.YpIn) { in.ToFeed = true })
	noErr(t, err)
	if held.Feed != "held" || held.Status != "live" || openCases(t, held.PostID) != 1 {
		t.Fatalf("held for the feed: %+v", held)
	}
	if st, pl := plazaRow(t, held.PostID); st != "published" || pl != "held" {
		t.Fatalf("its post: %s %s", st, pl)
	}
	if ypListed(t, app.YpQuery{PlazaID: c.plaza, Category: "chinese-restaurant"}, held.Code) == nil {
		t.Fatal("the entry is out meanwhile")
	}
	g := old(t)
	waits, err := c.ypShop(t, g, nil)
	noErr(t, err)
	got, err = testApp.YpToFeed(ctx, g, waits.Code)
	noErr(t, err)
	if got.Feed != "held" || openCases(t, waits.PostID) != 1 {
		t.Fatalf("sent later in a strict city: %+v", got)
	}
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, held.PostID).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, adminActor(t), caseID, app.DecideIn{Decision: "keep"}))
	state("normal")
	if _, pl := plazaRow(t, held.PostID); pl != "in" || !slices.Contains(feed(), held.PostID) {
		t.Fatalf("kept: %s", pl)
	}
	state("readonly")
	_, err = c.ypShop(t, old(t), func(in *app.YpIn) { in.ToFeed = true })
	wantCode(t, err, "PLAZA_READONLY")
	state("normal")
}

// A store's entry to the feed is its one plaza post of the day: the day's
// out already, it is not sent (and may be another day); sent, the store's
// own post of the day stays out of the plaza.
func TestYpStoreFeed(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	s := c.s
	_, own := ypStore(t, c)
	if own.Feed != "" {
		t.Fatalf("not sent: %+v", own)
	}
	got, err := testApp.StoreYpToFeed(ctx, s.branchID, 0, own.Code)
	noErr(t, err)
	// a new store's waits for the platform first (FEED_PLAZA_DESIGN Q7)
	if got.Feed != "in" && got.Feed != "held" {
		t.Fatalf("sent: %+v", got)
	}
	if e := storeYpOf(t, s.branchID, own.Code); e.Feed != got.Feed {
		t.Fatalf("its feed: %+v", e)
	}
	_, err = testApp.StoreYpToFeed(ctx, s.branchID, 0, own.Code)
	wantCode(t, err, "YP_FED")
	// the store's post of the day is out
	post := storePost(t, s, "今天上新 "+wordOf("w", 6))
	if _, pl := plazaRow(t, post); pl != "out" {
		t.Fatalf("the store's post after it: %s", pl)
	}
	ex, err := testApp.CreateStoreYp(ctx, s.branchID, 0, app.StoreYpIn{BrandID: own.BrandID, Name: "川味宴会外烩", Category: "catering", ToFeed: true}, uniq("k"))
	noErr(t, err)
	if ex.Feed != "full" {
		t.Fatalf("over the day's: %+v", ex)
	}
	if _, pl := plazaRow(t, ex.PostID); pl != "" {
		t.Fatalf("left to send another day: %q", pl)
	}
	_, err = testApp.StoreYpToFeed(ctx, s.branchID, 0, ex.Code)
	wantCode(t, err, "YP_FEED_FULL")
	// another day it goes
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET plaza_day = plaza_day - 1 WHERE branch_id=$1 AND plaza IN ('in', 'held', 'out')`, s.branchID)
	noErr(t, err)
	got, err = testApp.StoreYpToFeed(ctx, s.branchID, 0, ex.Code)
	noErr(t, err)
	if got.Feed != "in" && got.Feed != "held" {
		t.Fatalf("another day: %+v", got)
	}
	// none of another store
	_, err = testApp.StoreYpToFeed(ctx, c.stores[1].branchID, 0, ex.Code)
	wantCode(t, err, "YP_NOT_FOUND")
}

// The list's map and its 咨询 (效果图 02, HY5): a shop at its address; one who
// goes to people only a round about where they start, never their door; one
// online not on it. 咨询 for an entry its keeper takes messages of, never
// one's own nor one nobody keeps.
func TestYpListPins(t *testing.T) {
	need(t)
	c := ypCity(t)
	a := old(t)
	shop, err := c.ypShop(t, a, nil)
	noErr(t, err)
	home := app.LatLng{c.p.lat + 0.0137, c.p.lng - 0.0071}
	visits, err := c.ypShop(t, a, func(in *app.YpIn) {
		in.Name, in.Category, in.PlaceMode, in.VisitKm, in.At, in.Address = "上门搬家 "+wordOf("v", 4), "movers", "visit", 10, &home, ""
	})
	noErr(t, err)
	online, err := c.ypShop(t, a, func(in *app.YpIn) {
		in.Name, in.Category, in.PlaceMode, in.At, in.Address, in.Plaza = "线上中文课 "+wordOf("o", 4), "language", "online", nil, "", c.plaza
	})
	noErr(t, err)
	reader := old(t)
	q := func(cat string) app.YpQuery {
		return app.YpQuery{Viewer: reader, PlazaID: c.plaza, At: &home, Category: cat}
	}
	sc := ypListed(t, q("chinese-restaurant"), shop.Code)
	want := app.LatLng{c.p.lat + 0.01, c.p.lng + 0.01}
	if sc == nil || sc.Pin == nil || sc.Pin.Lat != want[0] || sc.Pin.Lng != want[1] || sc.Pin.AreaM != 0 || !sc.Ask {
		t.Fatalf("a shop's pin: %+v", sc)
	}
	vc := ypListed(t, q("movers"), visits.Code)
	if vc == nil || vc.Pin == nil || vc.Pin.AreaM != 10000 || vc.Pin.Lat == home[0] || vc.Pin.Lng == home[1] {
		t.Fatalf("a round, not their door: %+v", vc)
	}
	if r := vc.Pin.Lat / 0.02; math.Abs(r-math.Round(r)) > 1e-6 {
		t.Fatalf("its middle on the 2 km grid: %v", vc.Pin.Lat)
	}
	if oc := ypListed(t, q("language"), online.Code); oc == nil || oc.Pin != nil {
		t.Fatalf("online, no pin: %+v", oc)
	}
	// one's own: no 咨询
	if own := ypListed(t, app.YpQuery{Viewer: a, PlazaID: c.plaza, Category: "chinese-restaurant"}, shop.Code); own == nil || own.Ask {
		t.Fatalf("one's own: %+v", own)
	}
	// one recommended, nobody keeps it: no 咨询
	rec, err := c.ypShop(t, old(t), func(in *app.YpIn) { in.Own = false; in.Name = "好吃面馆 " + wordOf("r", 4) })
	noErr(t, err)
	if rc := ypListed(t, q("chinese-restaurant"), rec.Code); rc == nil || rc.Ask || rc.Pin == nil {
		t.Fatalf("one nobody keeps: %+v", rc)
	}
}
