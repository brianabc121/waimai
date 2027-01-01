package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 粉丝 in the store's back office (docs/FOLLOW_DESIGN.md §14): the numbers,
// the days, where they came from, the list with nothing of a phone, the dot,
// who saw a post on the page "关注", and a follower's card.
func TestStoreFans(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.BrandPostsDay = 0, 0, 100 })
	followRules(t, `{}`)
	s := newStore(t, false)
	other := newStore(t, false)
	// ann ordered here and has a page; bob and cat only follow; dan follows nothing
	ann := eater(t, s)
	bob, _ := customer(t)
	cat, _ := customer(t)
	dan, _ := customer(t)
	annName, catName := named(t, ann, "粉丝安"), named(t, cat, "粉丝猫")

	page := func(q string) *app.StoreFans {
		t.Helper()
		out, err := a.StoreFans(ctx, s.branchID, 0, nil, q, 0)
		noErr(t, err)
		return out
	}
	if f := page(""); f.Followers != 0 || f.Here != 0 || len(f.Rows) != 0 || len(f.Days) != 30 || f.New != 0 || f.NewFans != 0 || f.Chain {
		t.Fatalf("a store nobody follows: %+v", f)
	}

	for who, src := range map[int64]string{ann: "store", bob: "post", cat: "suggest"} {
		_, err := a.FollowStore(ctx, who, s.slug, src, true)
		noErr(t, err)
	}
	_, err := a.FollowStore(ctx, dan, other.slug, "store", true)
	noErr(t, err)
	// bob lets go, follows again by a link and lets go once more: one came, one went
	for _, on := range []bool{false, true, false} {
		_, err := a.FollowStore(ctx, bob, s.slug, "link", on)
		noErr(t, err)
	}

	f := page("")
	if f.Followers != 2 || f.Here != 2 || f.New != 3 || f.Gone != 1 || f.NewFans != 2 {
		t.Fatalf("two follow, three came in the days and one went: %+v", f)
	}
	today := f.Days[len(f.Days)-1]
	if today.New != 3 || today.Gone != 1 || f.Days[0].New != 0 {
		t.Fatalf("today's line: %+v, the first day's %+v", today, f.Days[0])
	}
	got := map[string]int{}
	for _, x := range f.Sources {
		got[x.K] = x.N
	}
	// bob came twice the same day, by a post and by a link
	if got["store"] != 1 || got["post"] != 1 || got["suggest"] != 1 || got["link"] != 1 || len(got) != 4 {
		t.Fatalf("where they came from: %+v", f.Sources)
	}
	if len(f.Rows) != 2 || f.More {
		t.Fatalf("the list: %+v", f.Rows)
	}
	byID := map[int64]app.StoreFan{}
	for _, r := range f.Rows {
		byID[r.CustomerID] = r
		if !r.New {
			t.Fatalf("a line is new to a store that never looked: %+v", r)
		}
	}
	if byID[ann].Face.Name != annName || byID[ann].Source != "store" || byID[cat].Face.Name != catName || byID[cat].Source != "suggest" {
		t.Fatalf("the two lines: %+v", f.Rows)
	}
	if _, ok := byID[bob]; ok {
		t.Fatal("one who let go is not in the list")
	}
	// looked for by name
	if f := page(catName); len(f.Rows) != 1 || f.Rows[0].CustomerID != cat || f.Followers != 2 {
		t.Fatalf("looked for by name: %+v", f.Rows)
	}
	if f := page("没有这个人"); len(f.Rows) != 0 {
		t.Fatalf("nobody of that name: %+v", f.Rows)
	}

	// the dot: gone once the list is read, back with the next follower
	list, err := a.StorePosts(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	if list.Fans == nil || list.Fans.Followers != 2 || list.Fans.New != 2 || list.Week.Fans != 3 || list.Week.FansGone != 1 || list.LastWeek.Fans != 0 {
		t.Fatalf("the posts' page says who follows: %+v, the week %+v", list.Fans, list.Week)
	}
	noErr(t, a.StoreFansSeen(ctx, s.branchID, 0, nil))
	if f := page(""); f.NewFans != 0 || f.Rows[0].New {
		t.Fatalf("read: nothing is new: %+v", f)
	}
	_, err = a.FollowStore(ctx, dan, s.slug, "card", true)
	noErr(t, err)
	if f := page(""); f.NewFans != 1 || f.Rows[0].CustomerID != dan || !f.Rows[0].New || f.Rows[1].New || f.Rows[0].Source != "card" || f.Followers != 3 {
		t.Fatalf("dan came since: %+v", f.Rows)
	}

	// who saw a post on "关注": its own number, beside every view
	post := storePost(t, s, "给粉丝看的 "+word("sf"))
	noErr(t, a.RecordPostEvents(ctx, ann, app.PostEventsIn{Events: []app.PostEvent{{ID: post, K: "view", Src: "follow"}}}))
	noErr(t, a.RecordPostEvents(ctx, cat, app.PostEventsIn{Events: []app.PostEvent{{ID: post, K: "view", Src: "store"}, {ID: post, K: "open", Src: "follow"}}}))
	list, err = a.StorePosts(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	if st := list.Posts[0].Stats; list.Posts[0].ID != post || st == nil || st.Views != 2 || st.FollowViews != 1 || st.Opens != 1 {
		t.Fatalf("the post's numbers: %+v", list.Posts[0].Stats)
	}
	if f := page(""); f.FollowViews != 1 {
		t.Fatalf("seen on 关注 in the days: %d", f.FollowViews)
	}

	// a follower's card: the store's customer by the follow alone, with
	// nothing of a number unless they ordered here
	card, err := a.CustomerCardOf(ctx, s.branchID, cat, app.CardFrom{From: "fan"}, "zh")
	noErr(t, err)
	if card.Store.PhoneTail != "" || card.Store.Orders != 0 {
		t.Fatalf("a follower who never ordered: %+v", card.Store)
	}
	card, err = a.CustomerCardOf(ctx, s.branchID, ann, app.CardFrom{From: "fan"}, "zh")
	noErr(t, err)
	if card.Store.PhoneTail == "" || card.Store.Orders != 1 {
		t.Fatalf("a follower who ordered: %+v", card.Store)
	}
	_, err = a.CustomerCardOf(ctx, s.branchID, bob, app.CardFrom{From: "fan"}, "zh")
	wantCode(t, err, "CUSTOMER_NOT_HERE")
	_, err = a.CustomerCardOf(ctx, other.branchID, cat, app.CardFrom{From: "fan"}, "zh")
	wantCode(t, err, "CUSTOMER_NOT_HERE")

	// another store's brand is not this store's to read
	var theirs int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, other.branchID).Scan(&theirs))
	if _, err := a.StoreFans(ctx, s.branchID, theirs, nil, "", 0); err != app.ErrNotFound {
		t.Fatalf("another store's brand: %v", err)
	}
	// one whose account closed is gone from the list and the number
	noErr(t, a.CloseAccount(ctx, cat, "注销"))
	if f := page(""); f.Followers != 2 || len(f.Rows) != 2 {
		t.Fatalf("cat closed her account: %+v", f)
	}
}

// A head office brand's followers are every outlet's together; "here" is who
// followed at this store (GS78).
func TestStoreFansOfChain(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	followRules(t, `{}`)
	c := newChain(t)
	tID, sID := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	_, err := a.SaveSettings(ctx, sID, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
		DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	var mainT int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, tID).Scan(&mainT))
	chainID, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "一品湘", NameEn: "Yi Pin Xiang " + uniq(""), Code: brandCode("H"),
		FromBrandID: mainT})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, chainID, app.OutletInput{BranchID: sID, How: "main", Name: "一品湘", Delivery: true, DineIn: true})
	noErr(t, err)
	var tSlug, sSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, tID).Scan(&tSlug))
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, sID).Scan(&sSlug))
	ann, _ := customer(t)
	bob, _ := customer(t)
	cat, _ := customer(t)
	for who, slug := range map[int64]string{ann: tSlug, bob: tSlug, cat: sSlug} {
		_, err := a.FollowStore(ctx, who, slug, "store", true)
		noErr(t, err)
	}
	f, err := a.StoreFans(ctx, tID, 0, nil, "", 0)
	noErr(t, err)
	if f.Followers != 3 || f.Here != 2 || !f.Chain || len(f.Rows) != 2 {
		t.Fatalf("the first outlet: three follow the brand, two of them here: %+v", f)
	}
	f, err = a.StoreFans(ctx, sID, 0, nil, "", 0)
	noErr(t, err)
	if f.Followers != 3 || f.Here != 1 || len(f.Rows) != 1 || f.Rows[0].CustomerID != cat {
		t.Fatalf("the second outlet: %+v", f)
	}
}
