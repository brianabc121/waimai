package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 关注 (docs/FOLLOW_DESIGN.md, first batch): following people and stores,
// the limits, the numbers kept, the page "关注" with its row of faces, the
// lists, and what blocking and closing an account do to it all.

// followRules sets the platform's numbers of following for a test (its page
// comes with the second batch) and puts the defaults back.
func followRules(t *testing.T, js string) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `INSERT INTO community_settings (id, follow_rules) VALUES (true, $1::jsonb)
		ON CONFLICT (id) DO UPDATE SET follow_rules = EXCLUDED.follow_rules`, js)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE community_settings SET follow_rules = '{}'`)
	})
}

func follow(t *testing.T, who, whom int64) *app.FollowState {
	t.Helper()
	st, err := testApp.FollowPerson(context.Background(), who, handleOf(t, whom), "page", true)
	noErr(t, err)
	return st
}

func unfollow(t *testing.T, who, whom int64) *app.FollowState {
	t.Helper()
	st, err := testApp.FollowPerson(context.Background(), who, handleOf(t, whom), "", false)
	noErr(t, err)
	return st
}

// followNumbers are the numbers kept on a customer's page.
func followNumbers(t *testing.T, id int64) (followers, following int) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT followers, following FROM community_profiles WHERE customer_id=$1`, id).
		Scan(&followers, &following))
	return
}

func wantNumbers(t *testing.T, what string, id int64, followers, following int) {
	t.Helper()
	if f, g := followNumbers(t, id); f != followers || g != following {
		t.Fatalf("%s: %d followers and %d following, want %d and %d", what, f, g, followers, following)
	}
}

func followingPage(t *testing.T, customerID int64, q app.FollowingQuery) *app.FollowingPage {
	t.Helper()
	page, err := testApp.Following(context.Background(), app.PostViewer{CustomerID: customerID}, q)
	noErr(t, err)
	return page
}

func pageIDs(page *app.FollowingPage) []int64 {
	ids := []int64{}
	for _, p := range page.Posts {
		ids = append(ids, p.ID)
	}
	return ids
}

// postAt moves a post to minutes ago, so that the order of a page is the test's.
func postAt(t *testing.T, id int64, ago time.Duration) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE posts SET publish_at = now() - make_interval(secs => $2) WHERE id=$1`, id, ago.Seconds())
	noErr(t, err)
}

// One follows another without being let; twice is once; the numbers are
// counted on both pages; who may not be followed; "特别关注"; a follower
// taken off; blocking ends the follows both ways.
func TestFollowPeople(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	ann, bob, cat := eater(t, s), eater(t, s), eater(t, s)
	annH, bobH, catH := handleOf(t, ann), handleOf(t, bob), handleOf(t, cat)

	_, err := a.FollowPerson(ctx, ann, annH, "page", true)
	wantCode(t, err, "VALIDATION")
	_, err = a.FollowPerson(ctx, ann, "nobody-here", "page", true)
	wantCode(t, err, "PERSON_NOT_FOUND")

	st := follow(t, ann, bob)
	if !st.Followed || st.FollowsMe || st.Followers != 1 {
		t.Fatalf("ann follows bob: %+v", st)
	}
	// pressed again: the same, and no second line of the record
	st = follow(t, ann, bob)
	var lines int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM follow_log WHERE customer_id=$1`, ann).Scan(&lines))
	if !st.Followed || st.Followers != 1 || lines != 1 {
		t.Fatalf("followed twice is once: %+v, %d lines", st, lines)
	}
	wantNumbers(t, "ann", ann, 0, 1)
	wantNumbers(t, "bob", bob, 1, 0)

	// bob's page as ann reads it, as bob does, and as one not signed in
	page, err := a.PersonPageOf(ctx, app.PostViewer{CustomerID: ann}, bobH, 0)
	noErr(t, err)
	if f := page.Follow; f == nil || f.Followers != 1 || f.Following != 0 || !f.Followed || f.FollowsMe || f.Can != "yes" || f.Lists {
		t.Fatalf("bob's page to ann: %+v", page.Follow)
	}
	page, err = a.PersonPageOf(ctx, app.PostViewer{CustomerID: bob}, bobH, 0)
	noErr(t, err)
	if f := page.Follow; f == nil || f.Followers != 1 || f.Can != "" || !f.Lists {
		t.Fatalf("bob's own page: %+v", page.Follow)
	}
	page, err = a.PersonPageOf(ctx, app.PostViewer{}, bobH, 0)
	noErr(t, err)
	if f := page.Follow; f == nil || f.Followers != 1 || f.Followed || f.Can != "yes" {
		t.Fatalf("bob's page to anyone: %+v", page.Follow)
	}
	card, err := a.PersonCardOf(ctx, app.PostViewer{CustomerID: bob}, annH, 0)
	noErr(t, err)
	if f := card.Follow; f == nil || f.Following != 1 || f.Followed || !f.FollowsMe {
		t.Fatalf("ann's card to bob: she follows him: %+v", card.Follow)
	}

	// back: each follows the other
	st = follow(t, bob, ann)
	if !st.Followed || !st.FollowsMe || st.Followers != 1 {
		t.Fatalf("bob follows back: %+v", st)
	}
	wantNumbers(t, "ann", ann, 1, 1)
	wantNumbers(t, "bob", bob, 1, 1)

	// 特别关注: of those followed only, and the few the rules say
	wantCode(t, a.StarPerson(ctx, ann, catH, true), "NOT_FOLLOWING")
	followRules(t, `{"star": 1}`)
	noErr(t, a.StarPerson(ctx, ann, bobH, true))
	noErr(t, a.StarPerson(ctx, ann, bobH, true))
	follow(t, ann, cat)
	wantCode(t, a.StarPerson(ctx, ann, catH, true), "FOLLOW_STAR_MAX")
	noErr(t, a.StarPerson(ctx, ann, bobH, false))
	noErr(t, a.StarPerson(ctx, ann, catH, true))
	if st = follow(t, ann, cat); !st.Starred {
		t.Fatalf("cat is starred: %+v", st)
	}

	// let go: the numbers follow, and again is nothing
	st = unfollow(t, ann, cat)
	if st.Followed || st.Starred || st.Followers != 0 {
		t.Fatalf("ann lets cat go: %+v", st)
	}
	unfollow(t, ann, cat)
	wantNumbers(t, "ann", ann, 1, 1)
	wantNumbers(t, "cat", cat, 0, 0)

	// cat takes no new followers; her page is hers alone; then open again
	no, yes := false, true
	_, err = a.SavePrivacy(ctx, cat, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, FollowOK: &no})
	noErr(t, err)
	_, err = a.FollowPerson(ctx, ann, catH, "page", true)
	wantCode(t, err, "FOLLOW_CLOSED")
	page, err = a.PersonPageOf(ctx, app.PostViewer{CustomerID: ann}, catH, 0)
	noErr(t, err)
	if page.Follow == nil || page.Follow.Can != "closed" {
		t.Fatalf("the button is grey: %+v", page.Follow)
	}
	pv, err := a.SavePrivacy(ctx, cat, app.Privacy{Visibility: "self", ShowCity: true, ShowStores: true, FollowOK: &yes})
	noErr(t, err)
	if pv.FollowOK == nil || !*pv.FollowOK || pv.ListsPublic == nil || *pv.ListsPublic || pv.SuggestOK == nil || !*pv.SuggestOK ||
		pv.FansNotify == nil || !*pv.FansNotify {
		t.Fatalf("the four switches as they are kept: %+v", pv)
	}
	_, err = a.FollowPerson(ctx, ann, catH, "page", true)
	wantCode(t, err, "FOLLOW_HIDDEN")
	page, err = a.PersonPageOf(ctx, app.PostViewer{CustomerID: ann}, catH, 0)
	noErr(t, err)
	if !page.Hidden || page.Follow != nil {
		t.Fatalf("a page that is theirs alone shows no numbers: %+v", page.Follow)
	}
	_, err = a.SavePrivacy(ctx, cat, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true})
	noErr(t, err)
	follow(t, cat, ann)
	wantNumbers(t, "ann", ann, 2, 1)

	// ann takes cat off her followers: cat is not told, and may follow again
	noErr(t, a.RemoveFan(ctx, ann, catH))
	noErr(t, a.RemoveFan(ctx, ann, catH))
	wantNumbers(t, "ann", ann, 1, 1)
	wantNumbers(t, "cat", cat, 0, 0)
	var removed int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM follow_log WHERE customer_id=$1 AND target_customer=$2 AND NOT followed AND source='removed'`,
		cat, ann).Scan(&removed))
	if removed != 1 {
		t.Fatalf("taken off once in the record: %d", removed)
	}
	follow(t, cat, ann)

	// ann blocks bob: neither follows the other, and neither can
	noErr(t, a.Block(ctx, ann, bobH, true))
	wantNumbers(t, "ann", ann, 1, 0)
	wantNumbers(t, "bob", bob, 0, 0)
	_, err = a.FollowPerson(ctx, bob, annH, "page", true)
	wantCode(t, err, "FOLLOW_BLOCKED")
	_, err = a.FollowPerson(ctx, ann, bobH, "page", true)
	wantCode(t, err, "FOLLOW_BLOCKED")
	noErr(t, a.Block(ctx, ann, bobH, false))
	if st = follow(t, bob, ann); !st.Followed || st.FollowsMe {
		t.Fatalf("unblocked, bob follows again and ann does not follow him: %+v", st)
	}

	// closing an account ends its follows, and the others' numbers follow
	noErr(t, a.CloseAccount(ctx, ann, "注销"))
	wantNumbers(t, "bob", bob, 0, 0)
	wantNumbers(t, "cat", cat, 0, 0)
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM customer_follows WHERE follower_id=$1 OR target_id=$1)
		+ (SELECT count(*) FROM follow_log WHERE customer_id=$1 OR target_customer=$1)`, ann).Scan(&left))
	if left != 0 {
		t.Fatalf("nothing of a closed account's follows is kept: %d", left)
	}
}

// How many one may follow: in all, in a day (fewer for a new account), in
// an hour, the same account again and again; and the platform's pause.
func TestFollowLimits(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	ann := eater(t, s)
	var others []int64
	for range 4 {
		others = append(others, eater(t, s))
	}
	wantLimit := func(err error, code string, limit int) {
		t.Helper()
		wantCode(t, err, code)
		var ae *app.Error
		if errors.As(err, &ae); ae.Status != 429 || fmt.Sprint(ae.Details) != fmt.Sprint(map[string]any{"limit": limit}) {
			t.Fatalf("%s says its limit %d: %d %+v", code, limit, ae.Status, ae.Details)
		}
	}
	clear := func() {
		t.Helper()
		for _, o := range others {
			unfollow(t, ann, o)
		}
		noErr(t, a.SetFavorite(ctx, ann, s.slug, false))
		_, err := a.DB.Exec(ctx, `DELETE FROM follow_log WHERE customer_id=$1`, ann)
		noErr(t, err)
	}
	// in all: people and stores together
	followRules(t, `{"max": 2}`)
	follow(t, ann, others[0])
	noErr(t, a.SetFavorite(ctx, ann, s.slug, true))
	wantNumbers(t, "a person and a store", ann, 0, 2)
	_, err := a.FollowPerson(ctx, ann, handleOf(t, others[1]), "", true)
	wantLimit(err, "FOLLOW_MAX", 2)
	// one already followed is not a new follow
	follow(t, ann, others[0])
	clear()

	// an account of today: the day of a new one
	followRules(t, `{"new_day": 2, "day": 3}`)
	follow(t, ann, others[0])
	follow(t, ann, others[1])
	_, err = a.FollowPerson(ctx, ann, handleOf(t, others[2]), "", true)
	wantLimit(err, "FOLLOW_DAY", 2)
	// a store is one of the day's too
	_, err = a.FollowStore(ctx, ann, s.slug, "store", true)
	wantLimit(err, "FOLLOW_DAY", 2)
	// eight days old: the day of everybody
	_, err = a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '8 days' WHERE id=$1`, ann)
	noErr(t, err)
	follow(t, ann, others[2])
	_, err = a.FollowPerson(ctx, ann, handleOf(t, others[3]), "", true)
	wantLimit(err, "FOLLOW_DAY", 3)
	// yesterday's do not count
	_, err = a.DB.Exec(ctx, `UPDATE follow_log SET at = at - interval '25 hours' WHERE customer_id=$1`, ann)
	noErr(t, err)
	follow(t, ann, others[3])
	clear()

	followRules(t, `{"hour": 1}`)
	follow(t, ann, others[0])
	_, err = a.FollowPerson(ctx, ann, handleOf(t, others[1]), "", true)
	wantLimit(err, "FOLLOW_HOUR", 1)
	clear()

	// the same account, let go and followed again: so many times a day
	followRules(t, `{"again": 2}`)
	for range 2 {
		follow(t, ann, others[0])
		unfollow(t, ann, others[0])
	}
	_, err = a.FollowPerson(ctx, ann, handleOf(t, others[0]), "", true)
	wantLimit(err, "FOLLOW_AGAIN", 2)
	follow(t, ann, others[1])
	clear()

	// paused: nobody new is followed, letting go still works
	followRules(t, `{}`)
	follow(t, ann, others[0])
	followRules(t, `{"paused": true}`)
	_, err = a.FollowPerson(ctx, ann, handleOf(t, others[1]), "", true)
	wantCode(t, err, "FOLLOW_PAUSED")
	wantCode(t, a.SetFavorite(ctx, ann, s.slug, true), "FOLLOW_PAUSED")
	if st := unfollow(t, ann, others[0]); st.Followed {
		t.Fatal("paused, one still lets go")
	}
}

// A store followed is a store kept, as it was: by its brand, a head office
// brand once for all its outlets. Its followers are on its card.
func TestFollowStores(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	tID, sID := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	_, err := a.SaveSettings(ctx, sID, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
		DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	var mainT int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, tID).Scan(&mainT))
	chainID, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "一品湘", NameEn: "Yi Pin Xiang " + uniq(""), Code: brandCode("G"),
		FromBrandID: mainT})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, chainID, app.OutletInput{BranchID: sID, How: "main", Name: "一品湘", Delivery: true, DineIn: true})
	noErr(t, err)
	var tSlug, sSlug string
	var mainS int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, tID).Scan(&tSlug))
	noErr(t, a.DB.QueryRow(ctx, `SELECT b.slug, br.id FROM branches b JOIN brands br ON br.branch_id = b.id AND br.chain_brand_id = $2 WHERE b.id=$1`,
		sID, chainID).Scan(&sSlug, &mainS))
	other := newStore(t, false)
	ann, _ := customer(t)
	bob, _ := customer(t)
	followers := func(slug string, v app.PostViewer) *app.StoreFollow {
		t.Helper()
		card, err := a.StoreCardOf(ctx, slug, 0, v, nil)
		noErr(t, err)
		if card.Follow == nil {
			t.Fatalf("the card of %s says nothing of following", slug)
		}
		return card.Follow
	}

	st, err := a.FollowStore(ctx, ann, sSlug, "store", true)
	noErr(t, err)
	if !st.Followed || st.Followers != 1 {
		t.Fatalf("ann follows the outlet: %+v", st)
	}
	// the other outlet: the brand is followed already, nothing is added
	st, err = a.FollowStore(ctx, ann, tSlug, "store", true)
	noErr(t, err)
	var rows int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_favorites WHERE customer_id=$1`, ann).Scan(&rows))
	if !st.Followed || st.Followers != 1 || rows != 1 {
		t.Fatalf("the brand is followed once: %+v, %d rows", st, rows)
	}
	wantNumbers(t, "ann", ann, 0, 1)
	if f := followers(tSlug, app.PostViewer{CustomerID: ann}); f.Followers != 1 || !f.Followed {
		t.Fatalf("the other outlet's card: the brand's followers, followed: %+v", f)
	}
	if f := followers(tSlug, app.PostViewer{}); f.Followers != 1 || f.Followed {
		t.Fatalf("its card to anyone: %+v", f)
	}
	// bob at the other outlet: the brand has two, on either outlet's page
	noErr(t, a.SetFavorite(ctx, bob, tSlug, true))
	noErr(t, a.SetFavorite(ctx, bob, other.slug, true))
	if f := followers(sSlug, app.PostViewer{CustomerID: bob}); f.Followers != 2 || !f.Followed {
		t.Fatalf("two follow the brand: %+v", f)
	}
	if f := followers(other.slug, app.PostViewer{CustomerID: ann}); f.Followers != 1 || f.Followed {
		t.Fatalf("a store of its own: %+v", f)
	}
	wantNumbers(t, "bob", bob, 0, 2)

	// 特别关注 a store: at whichever outlet, the brand
	wantCode(t, a.StarStore(ctx, ann, other.slug, true), "NOT_FOLLOWING")
	noErr(t, a.StarStore(ctx, ann, tSlug, true))
	if f := followers(sSlug, app.PostViewer{CustomerID: ann}); !f.Starred {
		t.Fatalf("starred at one outlet, the brand is: %+v", f)
	}
	noErr(t, a.StarStore(ctx, ann, sSlug, false))
	if f := followers(tSlug, app.PostViewer{CustomerID: ann}); f.Starred {
		t.Fatalf("the star is off: %+v", f)
	}

	// let go at the outlet it was not followed at: the brand is let go
	st, err = a.FollowStore(ctx, ann, tSlug, "", false)
	noErr(t, err)
	if st.Followed || st.Followers != 1 {
		t.Fatalf("ann lets the brand go: %+v", st)
	}
	wantNumbers(t, "ann", ann, 0, 0)
	on, err := a.IsFavorite(ctx, ann, sSlug)
	noErr(t, err)
	if on {
		t.Fatal("let go at every outlet")
	}
	var kept int
	noErr(t, a.DB.QueryRow(ctx, `SELECT followers FROM brands WHERE id=$1`, mainS).Scan(&kept))
	if kept != 0 {
		t.Fatalf("the outlet's own number is counted again: %d", kept)
	}

	// closing the account: the stores' numbers follow
	noErr(t, a.CloseAccount(ctx, bob, "注销"))
	if f := followers(tSlug, app.PostViewer{}); f.Followers != 0 {
		t.Fatalf("nobody follows the brand now: %+v", f)
	}
	if f := followers(other.slug, app.PostViewer{}); f.Followers != 0 {
		t.Fatalf("nor the other store: %+v", f)
	}
}

// The page "关注": the posts of whom one follows, people and stores, the
// newest first, wherever they are; never a group's own post, nor what its
// writer's page does not show; folded past three in a row; the row of
// faces, the dot, and "上次看到这里".
func TestFollowingPage(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts, r.BrandPostsDay = 0, 0, 100, 100, 100
	})
	groupRules(t, noQuiet)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	plaza := plazaOf(t, s)
	// a store of another country: following does not look at places (GS31)
	q := newPlace(t)
	far := newStore(t, false)
	q.in(t, far, 0)
	ann, bob, cat := eater(t, s), eater(t, s), eater(t, s)
	bobH := handleOf(t, bob)
	var brandS, brandFar int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brandS))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, far.branchID).Scan(&brandFar))

	// not signed in; following nobody
	page, err := a.Following(ctx, app.PostViewer{}, app.FollowingQuery{})
	noErr(t, err)
	if !page.NeedLogin || len(page.Posts) != 0 {
		t.Fatalf("the page is for those signed in: %+v", page)
	}
	if page = followingPage(t, ann, app.FollowingQuery{}); page.NeedLogin || page.Following != 0 || len(page.Posts) != 0 || page.Next != "" || page.Days != 30 {
		t.Fatalf("following nobody: %+v", page)
	}
	strip, err := a.FollowingStrip(ctx, ann)
	noErr(t, err)
	if strip.Dot || len(strip.Accounts) != 0 {
		t.Fatalf("no faces yet: %+v", strip)
	}

	mk := func(who int64, body string, ago time.Duration) int64 {
		t.Helper()
		// a word of its own: the same text again and again waits to be looked at
		post, err := customerPost(t, who, s, body+" "+word("fo"))
		noErr(t, err)
		if post.Status != "published" {
			t.Fatalf("the post went out: %+v", post)
		}
		postAt(t, post.ID, ago)
		return post.ID
	}
	bob1 := mk(bob, "阿波的动态一", 50*time.Minute)
	cat1 := mk(cat, "小猫的动态", 45*time.Minute)
	store1 := storePost(t, s, "店里的新品 "+word("fo"))
	postAt(t, store1, 40*time.Minute)
	far1 := storePost(t, far, "外国的店 "+word("fo"))
	postAt(t, far1, 35*time.Minute)
	bob2 := mk(bob, "阿波的动态二", 30*time.Minute)
	// a group's own post of the store: ann is in the group, and follows the
	// store, and still the page "关注" is not where it is read
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	joinGroup(t, ann, code)
	grp, err := groupPost(t, s, "群友先尝 "+word("fo"), app.PostIn{}, gid)
	noErr(t, err)

	follow(t, ann, bob)
	noErr(t, a.SetFavorite(ctx, ann, s.slug, true))
	_, err = a.FollowStore(ctx, ann, far.slug, "search", true)
	noErr(t, err)

	page = followingPage(t, ann, app.FollowingQuery{})
	if got, want := pageIDs(page), []int64{bob2, far1, store1, bob1}; !slices.Equal(got, want) {
		t.Fatalf("whom ann follows, the newest first, and nothing of a group's own: %v, want %v (the group's %d, cat's %d)", got, want, grp, cat1)
	}
	if page.Following != 3 || page.Next != "" || page.SeenAt != nil {
		t.Fatalf("three followed, all read, never opened before: %+v", page)
	}
	for _, fp := range page.Posts {
		if !fp.Followed || fp.Tucked {
			t.Fatalf("each is of one followed, none tucked away: %+v", fp)
		}
	}
	// the plaza says who is followed too
	feed, err := a.PlazaFeed(ctx, app.PostViewer{CustomerID: ann}, plaza, app.PlazaQuery{Tab: "new"})
	noErr(t, err)
	seen := map[int64]bool{}
	for _, fp := range feed.Posts {
		seen[fp.ID] = true
		if want := fp.ID != cat1; fp.Followed != want && (fp.ID == cat1 || fp.ID == bob1 || fp.ID == store1) {
			t.Fatalf("in the plaza, post %d followed=%v", fp.ID, fp.Followed)
		}
	}
	if !seen[cat1] || !seen[bob1] || !seen[store1] {
		t.Fatalf("the plaza has all three: %v", seen)
	}

	// the filters, and one account's alone
	if got := pageIDs(followingPage(t, ann, app.FollowingQuery{Filter: "people"})); !slices.Equal(got, []int64{bob2, bob1}) {
		t.Fatalf("people: %v", got)
	}
	if got := pageIDs(followingPage(t, ann, app.FollowingQuery{Filter: "stores"})); !slices.Equal(got, []int64{far1, store1}) {
		t.Fatalf("stores: %v", got)
	}
	if got := pageIDs(followingPage(t, ann, app.FollowingQuery{Filter: "starred"})); len(got) != 0 {
		t.Fatalf("nobody starred yet: %v", got)
	}
	noErr(t, a.StarStore(ctx, ann, far.slug, true))
	if got := pageIDs(followingPage(t, ann, app.FollowingQuery{Filter: "starred"})); !slices.Equal(got, []int64{far1}) {
		t.Fatalf("starred: %v", got)
	}
	if got := pageIDs(followingPage(t, ann, app.FollowingQuery{Who: "u:" + bobH})); !slices.Equal(got, []int64{bob2, bob1}) {
		t.Fatalf("bob's alone: %v", got)
	}
	if got := pageIDs(followingPage(t, ann, app.FollowingQuery{Who: fmt.Sprintf("s:%d", brandS)})); !slices.Equal(got, []int64{store1}) {
		t.Fatalf("the store's alone: %v", got)
	}
	// one not followed is not read through the filter
	if got := pageIDs(followingPage(t, ann, app.FollowingQuery{Who: "u:" + handleOf(t, cat)})); len(got) != 0 {
		t.Fatalf("cat is not followed: %v", got)
	}
	_, err = a.Following(ctx, app.PostViewer{CustomerID: ann}, app.FollowingQuery{Filter: "x"})
	wantCode(t, err, "VALIDATION")
	_, err = a.Following(ctx, app.PostViewer{CustomerID: ann}, app.FollowingQuery{After: "x"})
	wantCode(t, err, "VALIDATION")

	// the row of faces: all three wrote since the page was last opened (never)
	strip, err = a.FollowingStrip(ctx, ann)
	noErr(t, err)
	if !strip.Dot || strip.Following != 3 || len(strip.Accounts) != 3 {
		t.Fatalf("three faces and the dot: %+v", strip)
	}
	if f := strip.Accounts[0]; f.Who != "u:"+bobH || !f.Fresh || f.Face.Handle != bobH {
		t.Fatalf("who wrote last is first: %+v", strip.Accounts)
	}
	if f := strip.Accounts[1]; f.Who != fmt.Sprintf("s:%d", brandFar) || !f.Starred || f.Face.Slug != far.slug {
		t.Fatalf("then the store of abroad, starred: %+v", strip.Accounts)
	}
	// the page was opened: nothing is new, the starred is first
	noErr(t, a.FollowingSeen(ctx, ann))
	strip, err = a.FollowingStrip(ctx, ann)
	noErr(t, err)
	if strip.Dot || strip.Accounts[0].Fresh || strip.Accounts[0].Who != fmt.Sprintf("s:%d", brandFar) {
		t.Fatalf("opened, nothing is new: %+v", strip)
	}
	if page = followingPage(t, ann, app.FollowingQuery{}); page.SeenAt == nil || time.Since(*page.SeenAt) > time.Minute {
		t.Fatalf("when it was opened: %+v", page.SeenAt)
	}
	// bob writes: the dot is back, and his face first
	bob3 := mk(bob, "阿波的动态三", 0)
	strip, err = a.FollowingStrip(ctx, ann)
	noErr(t, err)
	if !strip.Dot || strip.Accounts[0].Who != "u:"+bobH || !strip.Accounts[0].Fresh || strip.Accounts[1].Fresh {
		t.Fatalf("bob wrote since: %+v", strip)
	}
	postAt(t, bob3, 10*time.Minute)

	// more than three in a row of one account: the rest are tucked away,
	// and the run goes on over the page's end
	var run []int64
	for i := range 24 {
		run = append(run, mk(bob, fmt.Sprintf("连着发的第 %d 条", i+1), time.Duration(9*60-i*10)*time.Second))
	}
	slices.Reverse(run)
	page = followingPage(t, ann, app.FollowingQuery{})
	if got := pageIDs(page); len(got) != 20 || !slices.Equal(got, run[:20]) || page.Next == "" {
		t.Fatalf("the first twenty of bob's run: %v next %q", got, page.Next)
	}
	for i, fp := range page.Posts {
		if fp.Tucked != (i >= 3) {
			t.Fatalf("three show, the rest are tucked away: %d %v", i, fp.Tucked)
		}
	}
	page2 := followingPage(t, ann, app.FollowingQuery{After: page.Next})
	want := append(slices.Clone(run[20:]), bob3, bob2, far1, store1, bob1)
	if got := pageIDs(page2); !slices.Equal(got, want) || page2.Next != "" {
		t.Fatalf("the rest: %v, want %v, next %q", got, want, page2.Next)
	}
	for i, fp := range page2.Posts {
		// bob's run goes on to bob2 (26 in a row); the two stores' are shown; bob1 begins anew
		if wantTucked := i <= 5; fp.Tucked != wantTucked {
			t.Fatalf("page two, post %d (%d): tucked=%v", i, fp.ID, fp.Tucked)
		}
	}
	// one account's alone is not folded
	for _, fp := range followingPage(t, ann, app.FollowingQuery{Who: "u:" + bobH}).Posts {
		if fp.Tucked {
			t.Fatal("bob's alone shows all")
		}
	}

	// what the page does not read (GS26, GS31)
	all := func() []int64 {
		t.Helper()
		var got []int64
		for after := ""; ; {
			pg := followingPage(t, ann, app.FollowingQuery{After: after})
			got = append(got, pageIDs(pg)...)
			if after = pg.Next; after == "" {
				return got
			}
		}
	}
	gone := func(what string, ids ...int64) {
		t.Helper()
		got := all()
		for _, id := range ids {
			if has(got, id) {
				t.Fatalf("%s: %d is read", what, id)
			}
		}
		if !has(got, far1) {
			t.Fatalf("%s: the rest is still read", what)
		}
	}
	back := func(what string, ids ...int64) {
		t.Helper()
		got := all()
		for _, id := range ids {
			if !has(got, id) {
				t.Fatalf("%s: %d is not read", what, id)
			}
		}
	}
	// older than the days the page reads
	postAt(t, store1, 31*24*time.Hour)
	gone("31 days old", store1)
	postAt(t, store1, 40*time.Minute)
	// bob's page shows its last 30 days only, and the rules read 60
	followRules(t, `{"feed_days": 60}`)
	postAt(t, bob1, 40*24*time.Hour)
	postAt(t, store1, 40*24*time.Hour)
	back("60 days read", bob1, store1)
	_, err = a.SavePrivacy(ctx, bob, app.Privacy{Visibility: "month", ShowCity: true, ShowStores: true})
	noErr(t, err)
	gone("bob shows 30 days", bob1)
	back("a store's are all read", store1)
	// his page is his alone: he stays followed, nothing of his is read
	_, err = a.SavePrivacy(ctx, bob, app.Privacy{Visibility: "self", ShowCity: true, ShowStores: true})
	noErr(t, err)
	gone("bob's page is his alone", bob1, bob2, bob3, run[0])
	if page = followingPage(t, ann, app.FollowingQuery{}); page.Following != 3 {
		t.Fatalf("he is still followed: %d", page.Following)
	}
	_, err = a.SavePrivacy(ctx, bob, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true})
	noErr(t, err)
	back("public again", bob1, bob2)
	// a post taken down; a store ann chose not to see
	_, err = a.DB.Exec(ctx, `UPDATE posts SET status='removed' WHERE id=$1`, bob2)
	noErr(t, err)
	noErr(t, a.HideBrand(ctx, ann, brandS, true))
	gone("taken down, and a store not to be seen", bob2, store1)
	noErr(t, a.HideBrand(ctx, ann, brandS, false))
	back("the store is seen again", store1)
	// bob blocks ann: she follows him no more
	noErr(t, a.Block(ctx, bob, handleOf(t, ann), true))
	gone("blocked", bob1, bob3)
	if page = followingPage(t, ann, app.FollowingQuery{}); page.Following != 2 {
		t.Fatalf("blocked, the follow is over: %d", page.Following)
	}
}

// The lists: one's own, and another's only when they opened them.
func TestFollowLists(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	ann, bob, cat, dan := eater(t, s), eater(t, s), eater(t, s), eater(t, s)
	annH, bobH, catH, danH := handleOf(t, ann), handleOf(t, bob), handleOf(t, cat), handleOf(t, dan)
	for id, name := range map[int64]string{bob: "阿波", cat: "小猫", dan: "阿丹"} {
		_, err := a.DB.Exec(ctx, `UPDATE customers SET nickname=$2 WHERE id=$1`, id, name)
		noErr(t, err)
	}
	list := func(reader int64, q app.FollowListQuery) *app.FollowList {
		t.Helper()
		l, err := a.MyFollows(ctx, reader, q)
		noErr(t, err)
		return l
	}
	handles := func(l *app.FollowList) []string {
		out := []string{}
		for _, r := range l.Rows {
			out = append(out, r.Face.Handle+r.Face.Slug)
		}
		return out
	}

	follow(t, ann, bob)
	follow(t, ann, cat)
	_, err := a.DB.Exec(ctx, `UPDATE customer_follows SET created_at = now() - interval '1 hour' WHERE follower_id=$1 AND target_id=$2`, ann, bob)
	noErr(t, err)
	noErr(t, a.SetFavorite(ctx, ann, s.slug, true))
	follow(t, bob, ann)
	follow(t, dan, ann)
	noErr(t, a.StarPerson(ctx, ann, catH, true))

	l := list(ann, app.FollowListQuery{Tab: "people"})
	if got := handles(l); !slices.Equal(got, []string{catH, bobH}) || l.People != 2 || l.Stores != 1 || l.Fans != 2 || l.NewFans != 2 || !l.Mine || l.Next != "" {
		t.Fatalf("whom ann follows, the last first, and how long each list is: %v %+v", got, l)
	}
	if r := l.Rows[0]; !r.Starred || !r.Followed || r.FollowsMe || r.At == nil || r.Can != "yes" || r.Face.Name != "小猫" {
		t.Fatalf("cat's line: %+v", r)
	}
	if r := l.Rows[1]; r.Starred || !r.Followed || !r.FollowsMe || r.Followers != 1 {
		t.Fatalf("bob's line: each follows the other: %+v", r)
	}
	// by a part of a name; who wrote last first
	if got := handles(list(ann, app.FollowListQuery{Tab: "people", Q: "阿"})); !slices.Equal(got, []string{bobH}) {
		t.Fatalf("by name: %v", got)
	}
	wrote, err := customerPost(t, bob, s, "阿波发了动态 "+word("fo"))
	noErr(t, err)
	if wrote.Status != "published" {
		t.Fatalf("bob's post went out: %+v", wrote)
	}
	if got := handles(list(ann, app.FollowListQuery{Tab: "people", Sort: "posted"})); !slices.Equal(got, []string{bobH, catH}) {
		t.Fatalf("who wrote last: %v", got)
	}
	l = list(ann, app.FollowListQuery{Tab: "stores"})
	if got := handles(l); !slices.Equal(got, []string{s.slug}) {
		t.Fatalf("the stores: %v", got)
	}
	if r := l.Rows[0]; !r.Followed || r.Followers != 1 || r.BrandID == 0 || r.Open == nil || !*r.Open || r.At == nil {
		t.Fatalf("the store's line: %+v", r)
	}
	// who follows her: both new, then read
	l = list(ann, app.FollowListQuery{Tab: "fans"})
	if got := handles(l); !slices.Equal(got, []string{danH, bobH}) {
		t.Fatalf("her followers, the last first: %v", got)
	}
	if d, b := l.Rows[0], l.Rows[1]; !d.New || !b.New || d.Followed || !d.FollowsMe || !b.Followed || !b.FollowsMe || d.Can != "yes" {
		t.Fatalf("both are new; she follows bob back, not dan: %+v %+v", d, b)
	}
	l = list(ann, app.FollowListQuery{Tab: "fans"})
	if l.NewFans != 0 || l.Rows[0].New || l.Rows[1].New {
		t.Fatalf("read once, new no more: %+v", l)
	}
	follow(t, cat, ann)
	if l = list(ann, app.FollowListQuery{Tab: "people"}); l.NewFans != 1 || l.Fans != 3 {
		t.Fatalf("cat is new: %+v", l)
	}
	_, err = a.MyFollows(ctx, ann, app.FollowListQuery{Tab: "x"})
	wantCode(t, err, "VALIDATION")

	// another's lists: closed unless they opened them
	_, err = a.PersonFollows(ctx, app.PostViewer{CustomerID: bob}, annH, app.FollowListQuery{Tab: "people"})
	wantCode(t, err, "FOLLOW_LISTS_PRIVATE")
	_, err = a.PersonFollows(ctx, app.PostViewer{}, annH, app.FollowListQuery{Tab: "fans"})
	wantCode(t, err, "FOLLOW_LISTS_PRIVATE")
	mine, err := a.PersonFollows(ctx, app.PostViewer{CustomerID: ann}, annH, app.FollowListQuery{Tab: "people"})
	noErr(t, err)
	if !mine.Mine || len(mine.Rows) != 2 {
		t.Fatalf("her own, by her page: %+v", mine)
	}
	yes := true
	_, err = a.SavePrivacy(ctx, ann, app.Privacy{Visibility: "all", ShowCity: true, ShowStores: true, ListsPublic: &yes})
	noErr(t, err)
	page, err := a.PersonPageOf(ctx, app.PostViewer{CustomerID: bob}, annH, 0)
	noErr(t, err)
	if page.Follow == nil || !page.Follow.Lists {
		t.Fatalf("her page says the lists are open: %+v", page.Follow)
	}
	theirs, err := a.PersonFollows(ctx, app.PostViewer{CustomerID: bob}, annH, app.FollowListQuery{Tab: "people"})
	noErr(t, err)
	if got := handles(theirs); !slices.Equal(got, []string{catH, bobH}) || theirs.Mine || theirs.NewFans != 0 {
		t.Fatalf("ann's list to bob: %v %+v", got, theirs)
	}
	if c, b := theirs.Rows[0], theirs.Rows[1]; c.Starred || c.At != nil || c.Followed || c.Can != "yes" || b.Can != "" {
		t.Fatalf("no star and no date of hers; a button on cat's line, none on his own: %+v %+v", c, b)
	}
	theirs, err = a.PersonFollows(ctx, app.PostViewer{CustomerID: bob}, annH, app.FollowListQuery{Tab: "fans"})
	noErr(t, err)
	if got := handles(theirs); !slices.Equal(got, []string{catH, danH, bobH}) || theirs.Rows[0].New {
		t.Fatalf("ann's followers to bob: %v", got)
	}
	theirs, err = a.PersonFollows(ctx, app.PostViewer{}, annH, app.FollowListQuery{Tab: "stores"})
	noErr(t, err)
	if got := handles(theirs); !slices.Equal(got, []string{s.slug}) || theirs.Rows[0].Followed {
		t.Fatalf("ann's stores to anyone: %v", got)
	}
	// cat's page is hers alone: not named to others, still in ann's own list
	_, err = a.SavePrivacy(ctx, cat, app.Privacy{Visibility: "self", ShowCity: true, ShowStores: true})
	noErr(t, err)
	theirs, err = a.PersonFollows(ctx, app.PostViewer{CustomerID: bob}, annH, app.FollowListQuery{Tab: "people"})
	noErr(t, err)
	if got := handles(theirs); !slices.Equal(got, []string{bobH}) {
		t.Fatalf("cat is not named: %v", got)
	}
	if l = list(ann, app.FollowListQuery{Tab: "people"}); len(l.Rows) != 2 || !l.Rows[0].Hidden || l.Rows[0].Can != "yes" {
		t.Fatalf("in her own list cat stays, marked: %+v", l.Rows)
	}
	// dan blocked bob: bob does not read dan's name in ann's list
	noErr(t, a.Block(ctx, dan, bobH, true))
	theirs, err = a.PersonFollows(ctx, app.PostViewer{CustomerID: bob}, annH, app.FollowListQuery{Tab: "fans"})
	noErr(t, err)
	if got := handles(theirs); !slices.Equal(got, []string{bobH}) {
		t.Fatalf("to bob, without cat (hers alone) and dan (blocked him): %v", got)
	}
	// ann blocked dan: he reads nothing of her lists
	noErr(t, a.Block(ctx, ann, danH, true))
	_, err = a.PersonFollows(ctx, app.PostViewer{CustomerID: dan}, annH, app.FollowListQuery{Tab: "people"})
	wantCode(t, err, "FOLLOW_LISTS_PRIVATE")

	// the numbers kept are what the rows say; one made wrong is found at
	// night and counted again
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET followers = 9, following = 7 WHERE customer_id=$1`, ann)
	noErr(t, err)
	var brand int64
	noErr(t, a.DB.QueryRow(ctx, `UPDATE brands SET followers = 5 WHERE branch_id=$1 AND is_main RETURNING id`, s.branchID).Scan(&brand))
	lines := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stored_faults WHERE kind='follow_count' AND fixed_at IS NOT NULL
			AND ((ref_id=$1 AND part='person' AND stored='9 7' AND live='2 3') OR (ref_id=$2 AND part='brand' AND stored='5' AND live='1'))`,
			ann, brand).Scan(&n))
		return n
	}
	bad, err := a.CheckStored(ctx, time.Now().Add(-time.Hour), -1)
	noErr(t, err)
	if bad < 2 {
		t.Fatalf("the night finds both: %d", bad)
	}
	wantNumbers(t, "ann, counted again", ann, 2, 3)
	var kept int
	noErr(t, a.DB.QueryRow(ctx, `SELECT followers FROM brands WHERE id=$1`, brand).Scan(&kept))
	if kept != 1 || lines() != 2 {
		t.Fatalf("the store's is counted again, and both left a line: %d, %d lines", kept, lines())
	}
	// right now: the next night finds nothing of them
	_, err = a.CheckStored(ctx, time.Now().Add(-time.Hour), -1)
	noErr(t, err)
	var open int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stored_faults WHERE kind='follow_count' AND ref_id IN ($1, $2) AND found_at > now() - interval '1 hour'`,
		ann, brand).Scan(&open))
	if open != 2 {
		t.Fatalf("nothing more is found: %d lines", open)
	}
}

// What the pages of following read besides the lists (docs/FOLLOW_DESIGN.md
// §23.2): "不在配送范围" beside a store's post on the page "关注" (GS31),
// only where the reader is known and the store delivers at all; the three
// numbers over a store's posts and its followers for anyone (GS50, GS51); a
// post read on the page counted for the post and for no city; the fans on
// the card beside the page.
func TestFollowPagesRead(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts, r.BrandPostsDay = 0, 0, 100, 100, 100
	})
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	plaza := plazaOf(t, s)
	ann, bob := eater(t, s), eater(t, s)
	// the store delivers some two kilometres around itself
	const d = 0.02
	_, err := a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 6900, Active: true,
		Polygon: app.Polygon{{p.lat - d, p.lng - d}, {p.lat - d, p.lng + d}, {p.lat + d, p.lng + d}, {p.lat + d, p.lng - d}}})
	noErr(t, err)
	store1 := storePost(t, s, "店里的新品 "+word("fo"))
	postAt(t, store1, 20*time.Minute)
	bobPost, err := customerPost(t, bob, s, "阿波的动态 "+word("fo"))
	noErr(t, err)
	postAt(t, bobPost.ID, 10*time.Minute)
	follow(t, ann, bob)
	follow(t, bob, ann)
	_, err = a.FollowStore(ctx, ann, s.slug, "store", true)
	noErr(t, err)

	// ---- 不在配送范围 ----
	reach := func(what string, at *app.LatLng, want bool) {
		t.Helper()
		page := followingPage(t, ann, app.FollowingQuery{At: at})
		if got := pageIDs(page); !slices.Equal(got, []int64{bobPost.ID, store1}) {
			t.Fatalf("%s: the page reads %v", what, got)
		}
		if page.Posts[0].NoDelivery {
			t.Fatalf("%s: a person's post says nothing of delivery", what)
		}
		if page.Posts[1].NoDelivery != want {
			t.Fatalf("%s: the store's post: no delivery %v, want %v", what, page.Posts[1].NoDelivery, want)
		}
	}
	reach("at the store", &app.LatLng{p.lat, p.lng}, false)
	reach("a degree away", &app.LatLng{p.lat + 1, p.lng}, true)
	reach("where is not known", nil, false)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET delivery_enabled=false WHERE id=$1`, s.branchID)
	noErr(t, err)
	reach("a store that does not deliver at all", &app.LatLng{p.lat + 1, p.lng}, false)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET delivery_enabled=true WHERE id=$1`, s.branchID)
	noErr(t, err)

	// ---- the store's numbers, for anyone ----
	_, err = a.LikePost(ctx, bob, store1, true)
	noErr(t, err)
	feed, err := a.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	if n := feed.Numbers; n == nil || n.Followers != 1 || n.Posts != 1 || n.Likes != 1 {
		t.Fatalf("the numbers over the store's posts: %+v", n)
	}
	if feed, err = a.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 20); err != nil || feed.Numbers != nil {
		t.Fatalf("a later page carries no numbers: %+v, %v", feed.Numbers, err)
	}
	if f, err := a.StoreFollowBySlug(ctx, 0, s.slug); err != nil || f.Followers != 1 || f.Followed {
		t.Fatalf("the store's followers to somebody not signed in: %+v, %v", f, err)
	}
	if f, err := a.StoreFollowBySlug(ctx, ann, s.slug); err != nil || f.Followers != 1 || !f.Followed {
		t.Fatalf("to ann, who follows it: %+v, %v", f, err)
	}
	if _, err := a.StoreFollowBySlug(ctx, ann, uniq("nostore")); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("no such store: %v", err)
	}

	// ---- a post read on the page "关注": the post's, no city's ----
	noErr(t, a.RecordPostEvents(ctx, ann, app.PostEventsIn{City: plaza, Events: []app.PostEvent{{ID: bobPost.ID, K: "view", Src: "follow"}}}))
	var views, pzViews, cities int
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(sum(views), 0), coalesce(sum(pz_views), 0) FROM post_stats_daily WHERE post_id=$1`, bobPost.ID).Scan(&views, &pzViews))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM post_city_daily WHERE post_id=$1`, bobPost.ID).Scan(&cities))
	if views != 1 || pzViews != 0 || cities != 0 {
		t.Fatalf("read on the page: %d views, %d of the plaza, %d cities", views, pzViews, cities)
	}

	// ---- the card beside the page ----
	strip, err := a.FollowingStrip(ctx, ann)
	noErr(t, err)
	if strip.Following != 2 || strip.Fans != 1 {
		t.Fatalf("ann follows bob and the store, bob follows her: %+v", strip)
	}
}
