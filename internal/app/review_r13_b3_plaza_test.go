package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 3 (permissions and privacy): "推荐", following,
// posts and an account closed.

func pageHas(page *app.PlazaPage, id int64) bool {
	return slices.ContainsFunc(page.Posts, func(f app.FeedPost) bool { return f.ID == id })
}

// setReco is the platform's hand on a post (§12.5).
func setReco(t *testing.T, id int64, in app.RecoPostIn) {
	t.Helper()
	_, err := testApp.SaveRecoPost(context.Background(), adminActor(t), id, in, "zh")
	noErr(t, err)
}

// B55a-1: what the reader blocked, and what the platform kept out, since the
// list was made is not in its next batch.
func TestR13RecoPoolAsNow(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, _ := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	writers := append([]int64{eater(t, s)}, crowd(t, 24, false)...)
	first := recoPost(t, writers[0], s, "城里的动态", "")
	all := append([]int64{first}, recoCopies(t, first, writers[1:])...)
	ann := eater(t, s)
	me := app.PostViewer{CustomerID: ann}
	one, err := a.PlazaFeed(ctx, me, home, app.PlazaQuery{})
	noErr(t, err)
	var left []int // of those not shown yet
	for i, id := range all {
		if !pageHas(one, id) {
			left = append(left, i)
		}
	}
	if len(one.Posts) != 10 || len(left) != 15 {
		t.Fatalf("the first ten: %d, left %d", len(one.Posts), len(left))
	}
	blocked, back, gone := left[0], left[1], left[2]
	_, err = a.DB.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1, $2), ($3, $1)`, ann, writers[blocked], writers[back])
	noErr(t, err)
	off := true
	setReco(t, all[gone], app.RecoPostIn{Off: &off})
	seen := 0
	for page := one; page.More; {
		page, err = a.PlazaFeed(ctx, me, home, app.PlazaQuery{Cursor: one.Cursor})
		noErr(t, err)
		seen += len(page.Posts)
		for _, i := range []int{blocked, back, gone} {
			if pageHas(page, all[i]) {
				t.Fatalf("shown though blocked, blocking or kept out: %d of %v", i, []int{blocked, back, gone})
			}
		}
	}
	if seen != 12 {
		t.Fatalf("the rest of the reading: %d, want 12", seen)
	}
}

// B55b-1: "use my orders" off, a store ordered from is liked no more for
// it, and no reason says so.
func TestR13RecoOrdersOff(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	recoPost(t, writer, s, "随便写写", "")
	ann := eater(t, s) // ordered at s
	tamper(t, `UPDATE orders SET completed_at = coalesce(completed_at, now()) WHERE customer_id = $1`, ann)
	_, err := testApp.RecoPick(ctx, ann, []int{int(tagID(t, "hotpot"))}, "zh")
	noErr(t, err)
	post := storePost(t, s, "今天上新 "+word("p"))
	me := app.PostViewer{CustomerID: ann, Lang: "zh"}
	says := func() bool {
		t.Helper()
		why, err := testApp.PostWhyOf(ctx, me, post, home, nil)
		noErr(t, err)
		return slices.ContainsFunc(why.Reasons, func(r app.WhyLine) bool { return r.K == "store" })
	}
	if !says() {
		t.Fatal("ordered there: said, with the switch on")
	}
	no := false
	_, err = testApp.SaveRecoMine(ctx, ann, app.RecoMineIn{Orders: &no}, "zh")
	noErr(t, err)
	if says() {
		t.Fatal("said still, with the switch off")
	}
}

// B55b-23: "按我的兴趣推荐" switched off, the list being read is made again.
func TestR13RecoOffPool(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	recoPost(t, writer, s, "城里的动态", "")
	ann := eater(t, s)
	_, err := testApp.PlazaFeed(ctx, app.PostViewer{CustomerID: ann}, plazaOf(t, s), app.PlazaQuery{})
	noErr(t, err)
	if countOf(t, `SELECT count(*) FROM reco_pools WHERE customer_id=$1`, ann) == 0 {
		t.Fatal("a list was made")
	}
	no := false
	_, err = testApp.SaveRecoMine(ctx, ann, app.RecoMineIn{On: &no}, "zh")
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM reco_pools WHERE customer_id=$1`, ann); n != 0 {
		t.Fatalf("%d lists of their liking go on", n)
	}
}

// B55b-2, B24-2, M3-7: an account closed leaves nothing of what it liked,
// kept, or did not want; a post's count of those who kept it comes down.
func TestR13ClosedAccountForgotten(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	post := recoPost(t, writer, s, "红烧肉不放一滴水的做法", "")
	facets(t, post, map[string]float64{"cooking": 1}, word("hongshaorou"))
	other := recoPost(t, eater(t, s), s, "不想看的", "")
	ann, _ := customer(t)
	_, err := testApp.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	_, err = testApp.LikePost(ctx, ann, post, true)
	noErr(t, err)
	n, err := testApp.SavePost(ctx, ann, post, true)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("kept by one: %d", n)
	}
	_, err = testApp.RecoPick(ctx, ann, []int{int(tagID(t, "hotpot"))}, "zh")
	noErr(t, err)
	noErr(t, testApp.PostFeedback(ctx, ann, other, "author", 0, true))
	_, err = testApp.PlazaFeed(ctx, app.PostViewer{CustomerID: ann}, home, app.PlazaQuery{})
	noErr(t, err)
	forgotten := []string{"customer_interests", "customer_affinity", "customer_recent_acts", "post_feedback", "customer_quiet_authors", "reco_pools", "post_saves"}
	kept := 0
	for _, table := range forgotten {
		kept += countOf(t, `SELECT count(*) FROM `+table+` WHERE customer_id=$1`, ann)
	}
	if kept < 4 {
		t.Fatalf("what is known of her before: %d rows", kept)
	}
	noErr(t, testApp.CloseAccount(ctx, ann, "注销"))
	for _, table := range forgotten {
		if n := countOf(t, `SELECT count(*) FROM `+table+` WHERE customer_id=$1`, ann); n != 0 {
			t.Errorf("%s: %d rows stay", table, n)
		}
	}
	if n := countOf(t, `SELECT saves FROM posts WHERE id=$1`, post); n != 0 {
		t.Errorf("the post is still kept by %d", n)
	}
}

// B24-1: narrowed by its writer and let go again, a post goes as far as the
// platform had said, not as the rules do.
func TestR13NearOnlyKeepsThePlatformsWord(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, _, writer := heatCity(t)
	body := "楼下新开的小店 " + word("n")
	post, err := testApp.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: body, Topic: "show", At: &app.LatLng{p.lat, p.lng}}, uniq("k"))
	noErr(t, err)
	staysHome(t, []int64{post.ID})
	is := func(what, travel, by string) {
		t.Helper()
		var got [2]string
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT travel, travel_by FROM posts WHERE id=$1`, post.ID).Scan(&got[0], &got[1]))
		if got != [2]string{travel, by} {
			t.Fatalf("%s: %v, want %s by %s", what, got, travel, by)
		}
	}
	near := func(on bool) {
		t.Helper()
		_, err := testApp.EditCustomerPost(ctx, writer, post.ID, app.CustomerPostIn{Body: body, Topic: "show", NearOnly: on})
		noErr(t, err)
	}
	setReco(t, post.ID, app.RecoPostIn{Travel: "country"})
	is("the platform's word", "country", "admin")
	near(true)
	near(true)
	is("narrowed", "local_only", "author")
	near(false)
	is("let go again", "country", "admin")
	// back to the rules, and the same: the rules'
	setReco(t, post.ID, app.RecoPostIn{TravelAuto: true})
	near(true)
	near(false)
	var by string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT travel_by FROM posts WHERE id=$1`, post.ID).Scan(&by))
	if by != "rule" {
		t.Fatalf("with no word of the platform's: by %s", by)
	}
}

// B38…-5: the post of a meetup for those with its link is not liked or
// commented on by one who may not read it.
func TestR13MeetupPostNotForAll(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	host := meetupHost(t)
	open, err := c.start(t, host, nil)
	noErr(t, err)
	shut, err := c.start(t, host, func(in *app.MeetupIn) { in.Audience, in.ToFeed = "link", false })
	noErr(t, err)
	if shut.PostID == 0 {
		t.Fatalf("it has a post: %+v", shut)
	}
	out := old(t)
	if _, err := testApp.PostDetail(ctx, app.PostViewer{CustomerID: out}, shut.PostID); err == nil {
		t.Fatal("not theirs to read")
	}
	if _, err := testApp.LikePost(ctx, out, shut.PostID, true); err == nil || ypCode(t, err) != "POST_NOT_FOUND" {
		t.Fatalf("liked: %v", err)
	}
	if _, err := testApp.AddComment(ctx, out, shut.PostID, app.CommentIn{Body: "我也想去 " + wordOf("m", 5)}); err == nil || ypCode(t, err) != "POST_NOT_FOUND" {
		t.Fatalf("commented on: %v", err)
	}
	_, err = testApp.LikePost(ctx, out, open.PostID, true)
	noErr(t, err)
	_, err = testApp.AddComment(ctx, out, open.PostID, app.CommentIn{Body: "我也想去 " + wordOf("m", 5)})
	noErr(t, err)
}

// B56-4: an appeal won takes back the one decision: another still running
// keeps them from following.
func TestR13FollowStopOneAppeal(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	followRules(t, `{}`)
	s := newStore(t, false)
	ann, bob := eater(t, s), eater(t, s)
	noErr(t, a.FollowStopCustomer(ctx, admin, ann, app.FollowStopIn{Days: 7}))
	noErr(t, a.FollowStopCustomer(ctx, admin, ann, app.FollowStopIn{Days: 30, Note: "又来了"}))
	acts, err := a.MyCommunityActions(ctx, ann)
	noErr(t, err)
	var week int64
	for _, x := range acts {
		if x.Days == 7 {
			week = x.ID
		}
	}
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, week, app.AppealIn{Text: "第一次是手滑"}))
	noErr(t, a.DecideAppeal(ctx, admin, week, app.AppealDecision{Overturn: true}))
	var until *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT follow_stop_until FROM community_profiles WHERE customer_id=$1`, ann).Scan(&until))
	if until == nil || time.Until(*until) < 29*24*time.Hour {
		t.Fatalf("the 30 days stand: %v", until)
	}
	_, err = a.FollowPerson(ctx, ann, handleOf(t, bob), "page", true)
	wantCode(t, err, "FOLLOW_STOPPED")
	if countOf(t, `SELECT count(*) FROM moderation_actions WHERE customer_id=$1 AND kind='follow_stop' AND lifted_at IS NULL`, ann) != 1 {
		t.Fatal("the other decision is still on record as running")
	}
}

// B56-6: past 5,000 (the most followers one line keeps) the rules would
// find nobody: not taken.
func TestR13FollowRulesReach(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	followRules(t, `{}`)
	page, err := a.FollowRulesOf(ctx)
	noErr(t, err)
	r := page.Rules
	for _, mod := range []func(*app.FollowRules){func(r *app.FollowRules) { r.SuspectDay = 5001 }, func(r *app.FollowRules) { r.SuspectRing = 5001 }} {
		x := r
		mod(&x)
		_, err := a.SaveFollowRules(ctx, adminActor(t), x)
		wantCode(t, err, "VALIDATION")
	}
	r.SuspectDay, r.SuspectRing = 5000, 5000
	_, err = a.SaveFollowRules(ctx, adminActor(t), r)
	noErr(t, err)
}

// B56-10, B56-11: one of two decisions of made-up followers taken back, the
// other's days stand; and a head office's other outlets are not suggested
// in the place of the one decided against.
func TestR13FansFakeDays(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	followRules(t, `{"suspect_day": 5, "suspect_share": 60, "suspect_ring": 3, "fake_days": 30}`)
	ann := joiner(t)
	var decided []int64
	for range 2 {
		hollowFans(t, 5, ann, nil)
		_, err := a.FollowScan(ctx)
		noErr(t, err)
		sp := suspectOf(t, ann, 0)
		if sp == nil {
			t.Fatal("listed")
		}
		noErr(t, a.DecideFollowSuspect(ctx, admin, sp.ID, app.SuspectIn{Verdict: "fake"}))
		decided = append(decided, sp.ID)
	}
	kept := func() bool {
		t.Helper()
		var out bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(no_suggest_until > now() + interval '29 days', false) FROM community_profiles WHERE customer_id=$1`, ann).Scan(&out))
		return out
	}
	noErr(t, a.UndoFollowSuspect(ctx, admin, decided[0]))
	if !kept() {
		t.Fatal("the second decision's days stand")
	}
	noErr(t, a.UndoFollowSuspect(ctx, admin, decided[1]))
	if kept() {
		t.Fatal("both taken back")
	}

	// two outlets of one head office's brand
	c := newChain(t)
	b1, b2 := brandOf(t, c.branchID), brandOf(t, c.b2)
	var chain int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chain_brands (merchant_id, name, code, slug) VALUES ($1, $2, $3, $4) RETURNING id`,
		c.mid, word("总部"), brandCode("Z"), uniq("cb")).Scan(&chain))
	tamper(t, `UPDATE brands SET chain_brand_id=$1 WHERE id = ANY($2)`, chain, []int64{b1, b2})
	hollowFans(t, 5, 0, c.store)
	_, err := a.FollowScan(ctx)
	noErr(t, err)
	sp := suspectOf(t, 0, b1)
	if sp == nil {
		t.Fatal("the outlet is listed")
	}
	noErr(t, a.DecideFollowSuspect(ctx, admin, sp.ID, app.SuspectIn{Verdict: "fake"}))
	out := func() int {
		return countOf(t, `SELECT count(*) FROM brands WHERE id = ANY($1) AND no_suggest_until > now() + interval '29 days'`, []int64{b1, b2})
	}
	if out() != 2 {
		t.Fatalf("%d of the two outlets kept out", out())
	}
	noErr(t, a.UndoFollowSuspect(ctx, admin, sp.ID))
	if out() != 0 {
		t.Fatalf("taken back: %d still kept out", out())
	}
}
