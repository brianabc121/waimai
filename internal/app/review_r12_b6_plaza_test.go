package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review R12 (main d70f746), the sixth batch: the plaza, how far a hot post
// is read, and what the platform decides of it (docs/reviews/R12-d70f746.md §7.6).

// actionOf is the last decision of a kind about a post.
func actionOf(t *testing.T, kind string, postID int64) (id int64) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM moderation_actions WHERE kind=$1 AND target_kind='post' AND target_id=$2
		ORDER BY id DESC LIMIT 1`, kind, postID).Scan(&id))
	return id
}

// B24-1: an appeal upheld about how far a post is read, or about the plaza,
// does not put back a post removed for something else.
func TestReviewR12B6ReachAppealLeavesRemoved(t *testing.T) {
	ctx, a := context.Background(), need(t)
	admin := adminActor(t)
	_, s, writer := heatCity(t)
	reachOn(t, nil)
	post, err := customerPost(t, writer, s, "先被压住、后来违规被删 "+word("r"))
	noErr(t, err)
	noErr(t, a.SetPostReach(ctx, admin, post.ID, app.ReachIn{Do: "hold", Note: "评论区在吵架"}))
	hold := actionOf(t, "reach_hold", post.ID)
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: eater(t, s)}, app.ReportIn{Kind: "post", ID: post.ID, Reason: "illegal"}))
	id, _ := caseFor(t, post.ID)
	noErr(t, a.DecideCase(ctx, admin, id, app.DecideIn{Decision: "remove", Rule: 1}))
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: writer}, hold, app.AppealIn{Text: "只是在讨论"}))
	noErr(t, a.DecideAppeal(ctx, admin, hold, app.AppealDecision{Overturn: true}))
	if st := postStatus(t, "post", post.ID); st != "removed" {
		t.Fatalf("the appeal about its reach put a removed post back: %s", st)
	}
}

// B24-2: a city whose newest posts are nearly all hot ones from afar still
// shows its own: "附近" has them alone, and in "推荐" half of the first ten
// are the city's own, though every one from afar scores higher (RC10).
func TestReviewR12B6OwnPostsUnderManyFromAfar(t *testing.T) {
	ctx, a := context.Background(), need(t)
	p, s, writer := heatCity(t)
	reachOn(t, nil)
	_, there := reachCity(t, p, p.cc, 1.35)
	mine := map[int64]bool{}
	for range 5 {
		post, err := customerPost(t, writer, s, "本城的早茶 "+word("h"))
		noErr(t, err)
		tamper(t, `UPDATE posts SET publish_at = now() - interval '2 days' WHERE id=$1`, post.ID)
		mine[post.ID] = true
	}
	hot, err := customerPost(t, eater(t, there), there, "外地的热门 "+word("w"))
	noErr(t, err)
	tamper(t, `INSERT INTO posts (author, customer_id, body, lang, media, status, plaza_id, plaza, topic, tag_items, lat, lng, area, heat, heat_tier, reach_km, reach_mode)
		SELECT author, customer_id, body || n, lang, media, status, plaza_id, plaza, topic, tag_items, lat, lng, area, 300, 1, 100, 'manual'
		FROM posts, generate_series(1, 90) n WHERE id=$1`, hot.ID)
	city := plazaOf(t, s)
	all, by := plazaPosts(t, city, "new")
	if len(all) != 5 || len(by) != 5 {
		t.Fatalf("附近: %d posts; want the city's own 5", len(all))
	}
	for _, f := range all {
		if !mine[f.ID] || f.Far {
			t.Fatalf("附近: post %d is not the city's own", f.ID)
		}
	}
	page, err := a.PlazaFeed(ctx, app.PostViewer{}, city, app.PlazaQuery{Tab: "rec"})
	noErr(t, err)
	own := 0
	for _, f := range page.Posts {
		if mine[f.ID] {
			own++
		}
	}
	if own != 5 || len(page.Posts) != 10 || !page.More {
		t.Fatalf("推荐: %d of the city's own 5 posts among the first %d, more %v", own, len(page.Posts), page.More)
	}
	// ten after ten, each once; the card "本城的看完了" after the city's last
	list, end := recoRead(t, app.PostViewer{}, city, app.PlazaQuery{})
	if len(list) != 95 || end != 10 {
		t.Fatalf("推荐: %d posts, the city's own end at %d; want 95 and 10", len(list), end)
	}
}

// B24-3: a customer's post of a group order at a store that is not on the
// map is of the store's city, its middle; never where the customer is.
func TestReviewR12B6GroupOrderPostIsOfTheStoresCity(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	communityRules(t, func(c *app.CommunityRules) { c.PostGapMinutes, c.NewHeld, c.New.Posts = 0, 0, 20 })
	p := newPlace(t)
	p.in(t, g.store, 0)
	near := newStore(t, false)
	p.in(t, near, 0.01)
	openCity(t, near, p)
	plaza := plazaOf(t, g.store)
	elsewhere := newPlace(t)
	far := newStore(t, false)
	elsewhere.in(t, far, 0)
	openCity(t, far, elsewhere)
	_, err := a.JoinCommunity(ctx, g.ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	v := g.storeStart(t, func(in *app.GOrderIn) { in.Note = "中午一起点" })
	tamper(t, `UPDATE branches SET lat=NULL, lng=NULL WHERE id=$1`, g.branchID)
	post, err := a.CreateCustomerPost(ctx, g.ann, app.CustomerPostIn{GoCode: v.Code, Body: "谁一起？", At: &app.LatLng{elsewhere.lat, elsewhere.lng}}, uniq("k"))
	noErr(t, err)
	var at int64
	var lat, lng float64
	var area string
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(plaza_id, 0), coalesce(lat, 0), coalesce(lng, 0), area FROM posts WHERE id=$1`, post.ID).Scan(&at, &lat, &lng, &area))
	if at != plaza || lat != p.lat+0.01 || lng != p.lng || area != p.city {
		t.Fatalf("in city %d at %v,%v (%q); want the store's %d at %v,%v (%q)", at, lat, lng, area, plaza, p.lat+0.01, p.lng, p.city)
	}
}

// B24-5: a message of an own group the platform looked at and kept is not
// folded again by one more report: those it answered are not counted.
func TestReviewR12B6KeptMessageNeedsNewReports(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, func(r *app.OwnRules) { r.FoldReports, r.StopPct = 3, 100 })
	ann := old(t)
	gid := ownGroup(t, ann)
	var who []int64
	for range 7 {
		who = append(who, old(t))
	}
	comeIn(t, gid, ann, who...)
	m, err := say(who[0], gid, "周末去爬山的来报名 "+word("k"))
	noErr(t, err)
	report := func(c int64) {
		t.Helper()
		noErr(t, a.Report(ctx, app.Reporter{CustomerID: c}, app.ReportIn{Kind: "gmsg", ID: m.ID, Reason: "spam"}))
	}
	status := func() (st string) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM chat_group_messages WHERE id=$1`, m.ID).Scan(&st))
		return st
	}
	for _, c := range who[1:4] {
		report(c)
	}
	if st := status(); st != "folded" {
		t.Fatalf("three reports: %s", st)
	}
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='gmsg' AND target_id=$1 AND status='open'`, m.ID).Scan(&id))
	noErr(t, a.DecideCase(ctx, adminActor(t), id, app.DecideIn{Decision: "keep"}))
	report(who[4])
	if st := status(); st != "published" {
		t.Fatalf("kept by the platform, one more report: %s", st)
	}
	report(who[5])
	report(who[6])
	if st := status(); st != "folded" {
		t.Fatalf("three new reports: %s", st)
	}
}

// B24-6: kept in its city for a time, the store no longer reads "只在本城"
// once the time is over.
func TestReviewR12B6KeptLocalIsOver(t *testing.T) {
	ctx, a := context.Background(), need(t)
	admin := adminActor(t)
	_, s, _ := heatCity(t)
	reachOn(t, nil)
	post := storePost(t, s, "店里的新品 "+word("s"))
	noErr(t, a.SetPostReach(ctx, admin, post, app.ReachIn{Do: "local", Days: 1, Note: "和本地活动有关"}))
	row := func() *app.FeedPost {
		t.Helper()
		list, err := a.StorePosts(ctx, s.branchID, 0, nil, "", 0)
		noErr(t, err)
		for i := range list.Posts {
			if list.Posts[i].ID == post {
				return &list.Posts[i]
			}
		}
		t.Fatal("not on the store's list")
		return nil
	}
	if f := row(); f.HeatAction == nil || f.HeatAction.Kind != "reach_local" {
		t.Fatalf("kept in its city: %+v", f.HeatAction)
	}
	tamper(t, `UPDATE posts SET reach_until = now() - interval '1 minute' WHERE id=$1`, post)
	tamper(t, `UPDATE moderation_actions SET until = now() - interval '1 minute' WHERE id=$1`, actionOf(t, "reach_local", post))
	runHeat(t)
	if f := row(); f.HeatAction != nil {
		t.Fatalf("over, the store still reads it is kept in its city: %+v", f.HeatAction)
	}
}

// B24-7: pushed by hand and given back, a post is read no further than it
// may by itself: the look a tier asks for is not skipped.
func TestReviewR12B6PushOverWaitsForALook(t *testing.T) {
	ctx, a := context.Background(), need(t)
	admin := adminActor(t)
	p, s, writer := heatCity(t)
	reachOn(t, func(r *app.HeatRules) { r.NewShare = 50 })
	reachCity(t, p, p.cc, 1.35)
	for _, how := range []string{"time", "auto"} {
		post, err := customerPost(t, writer, s, "全是新号在评论 "+word("n"))
		noErr(t, err)
		did(t, "comment", post.ID, crowd(t, 24, true))
		if r := reachOf(t, post.ID); r.tier < 1 || r.km != 0 || r.wait != "new" {
			t.Fatalf("%s: before the push: %+v", how, r)
		}
		noErr(t, a.SetPostReach(ctx, admin, post.ID, app.ReachIn{Do: "manual", Km: 400, Days: 1}))
		if r := reachNow(t, post.ID); r.km != 400 {
			t.Fatalf("%s: pushed: %+v", how, r)
		}
		if how == "time" {
			tamper(t, `UPDATE posts SET reach_until = now() - interval '1 minute' WHERE id=$1`, post.ID)
		} else {
			noErr(t, a.SetPostReach(ctx, admin, post.ID, app.ReachIn{Do: "auto"}))
		}
		if r := reachOf(t, post.ID); r.km != 0 || r.wait != "new" || r.mode != "auto" {
			t.Fatalf("%s: the push over: %+v; want 0 km, waiting for a look", how, r)
		}
	}
}

// B24-8: a hot post from across the border is marked as from afar in a city
// whose circle it is in.
func TestReviewR12B6HotFromAcrossTheBorder(t *testing.T) {
	ctx, a := context.Background(), need(t)
	admin := adminActor(t)
	p, s, writer := heatCity(t)
	q := placeAbroad(t, p, 0.5) // 56 km, in both circles
	st := newStore(t, false)
	q.in(t, st, 0)
	q.mode(t, "open", "")
	openCity(t, st, q)
	abroad := plazaOf(t, st)
	// (what is read everywhere crosses borders, for those who read its
	// language: docs/PLAZA_RECO_DESIGN.md RC15, RC16)
	reachOn(t, nil)
	post, err := customerPost(t, writer, s, "隔着边境也能看到 "+word("b"))
	noErr(t, err)
	tamper(t, `UPDATE posts SET lang = 'zh' WHERE id=$1`, post.ID)
	if _, by := plazaPostsIn(t, abroad, "rec", "zh"); by[post.ID].ID != 0 {
		t.Fatalf("not hot, it is read across the border: %v", by[post.ID])
	}
	// pushed by kilometres it stays in its country, though the city is 56 km off
	noErr(t, a.SetPostReach(ctx, admin, post.ID, app.ReachIn{Do: "manual", Km: 100, Days: 1}))
	if _, by := plazaPostsIn(t, abroad, "rec", "zh"); by[post.ID].ID != 0 {
		t.Fatalf("pushed 100 km, it is read across the border: %v", by[post.ID])
	}
	noErr(t, a.SetPostReach(ctx, admin, post.ID, app.ReachIn{Do: "manual", Scope: "world", Days: 1}))
	_, by := plazaPostsIn(t, abroad, "rec", "zh")
	if f, ok := by[post.ID]; !ok || !f.Far || f.Hot != "" {
		t.Fatalf("across the border: there %v, far %v, marked %q", ok, f.Far, f.Hot)
	}
	one, err := a.PostDetailIn(ctx, app.PostViewer{}, post.ID, abroad, nil)
	noErr(t, err)
	if !one.Far {
		t.Fatalf("opened from there: %+v", one)
	}
	d, err := a.HeatPostOf(ctx, post.ID)
	noErr(t, err)
	there := false
	for _, c := range d.CityList {
		there = there || (c.ID == abroad && c.Now && !c.Home)
	}
	if !there || d.Cities < 1 || !d.ReachWorld {
		t.Fatalf("read in %d cities from afar, the one across the border among them: %v", d.Cities, there)
	}
	if _, by := plazaPosts(t, plazaOf(t, s), "rec"); by[post.ID].ID == 0 || by[post.ID].Far {
		t.Fatal("at home it is not from afar")
	}
}

// B24-9: a store takes back what it said under a customer's meetup at it.
func TestReviewR12B6StoreTakesBackItsWordUnderAMeetup(t *testing.T) {
	ctx, a := context.Background(), need(t)
	c := newMeetupCity(t)
	m, err := c.start(t, meetupHost(t), func(in *app.MeetupIn) {
		in.PlaceKind, in.PlaceName, in.At, in.StoreBrand = "store", "", nil, brandOf(t, c.s.branchID)
		in.Category = "food"
	})
	noErr(t, err)
	r, err := a.StoreComment(ctx, c.s.branchID, 0, m.PostID, app.CommentIn{Body: "给大家留了靠窗的位子"})
	noErr(t, err)
	other := newStore(t, false)
	if err := a.DeleteStoreComment(ctx, other.branchID, r.ID); err == nil {
		t.Fatal("another store took it back")
	}
	noErr(t, a.DeleteStoreComment(ctx, c.s.branchID, r.ID))
	if st := postStatus(t, "comment", r.ID); st != "deleted" {
		t.Fatalf("taken back: %s", st)
	}
}

// B24-10: a store's post removed while its video was held, given back on an
// appeal: it goes out as one does, to the plaza too.
func TestReviewR12B6HeldPostGivenBackGoesToThePlaza(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	_, s, _ := heatCity(t)
	by, admin := sender(t, s), adminActor(t)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	in := vidIn("local", 1<<20, 3, 1)
	in.Source.Name = "stubviolation.mov"
	v, err := a.BeginStoreVideo(ctx, by, in)
	noErr(t, err)
	sendPieces(t, by, v.ID, vidClip(t, 3))
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	post := videoPost(t, s, "后厨怎么做的 "+word("v"), v.ID, nil)
	noErr(t, a.RunJobs(ctx))
	id, _ := caseFor(t, post)
	noErr(t, a.DecideCase(ctx, admin, id, app.DecideIn{Decision: "remove", Rule: 1}))
	act := actionOf(t, "remove", post)
	noErr(t, a.Appeal(ctx, app.Reporter{BranchID: s.branchID}, act, app.AppealIn{Text: "是我们自己的后厨"}))
	noErr(t, a.DecideAppeal(ctx, admin, act, app.AppealDecision{Overturn: true}))
	if st, pl := postStatus(t, "post", post), plazaState(t, post); st != "published" || pl != "in" && pl != "held" {
		t.Fatalf("given back: %s, plaza %q", st, pl)
	}
}

// B24-12: the number of an account stopped on the market and on hiring for
// ever signs up again: both stops are on record for the new account, by the
// rule they went by, to be read and appealed.
func TestReviewR12B6CarriedStopsAreOnRecord(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	s := newStore(t, false)
	admin := adminActor(t)
	ann := eater(t, s)
	var phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, ann).Scan(&phone))
	noErr(t, a.MarketOffCustomer(ctx, admin, ann, app.MuteIn{Days: -1, Rule: 3}))
	noErr(t, a.StopPersonHiring(ctx, admin, ann, app.MuteIn{Days: -1, Rule: 4, Note: "收押金"}))
	noErr(t, a.CloseAccount(ctx, ann, "注销"))
	code, err := a.RequestOTP(ctx, phone, "")
	noErr(t, err)
	token, _, err := a.VerifyOTP(ctx, phone, code)
	noErr(t, err)
	c, err := a.CustomerBySession(ctx, token)
	noErr(t, err)
	for kind, rule := range map[string]int{"market_off": 3, "hire_off_customer": 4} {
		var id int64
		var got, days int
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(max(id), 0), coalesce(max(rule), 0), coalesce(max(days), 0) FROM moderation_actions
			WHERE customer_id=$1 AND kind=$2 AND lifted_at IS NULL`, c.ID, kind).Scan(&id, &got, &days))
		if id == 0 || got != rule || days != -1 {
			t.Fatalf("%s on record: %d for rule %d, %d days; want rule %d for ever", kind, id, got, days, rule)
		}
		noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: c.ID}, id, app.AppealIn{Text: "号码是新办的，不是我"}))
		noErr(t, a.DecideAppeal(ctx, admin, id, app.AppealDecision{Overturn: true}))
	}
	var market, hire *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT market_off_until FROM community_profiles WHERE customer_id=$1), (SELECT hire_off_until FROM customers WHERE id=$1)`,
		c.ID).Scan(&market, &hire))
	if market != nil || hire != nil {
		t.Fatalf("appealed: still stopped until %v and %v", market, hire)
	}
}

// B24-13: saved with nothing changed, a hot post stays where it is read.
func TestReviewR12B6SavedUnchangedStaysFar(t *testing.T) {
	ctx, a := context.Background(), need(t)
	_, s, writer := heatCity(t)
	reachOn(t, nil)
	post, err := customerPost(t, writer, s, "三小时的烧鹅 "+word("u"))
	noErr(t, err)
	var body string
	noErr(t, a.DB.QueryRow(ctx, `SELECT body FROM posts WHERE id=$1`, post.ID).Scan(&body))
	noErr(t, a.SetPostReach(ctx, adminActor(t), post.ID, app.ReachIn{Do: "manual", Km: 100, Days: 1}))
	_, err = a.EditCustomerPost(ctx, writer, post.ID, app.CustomerPostIn{Body: body, Topic: "ask"})
	noErr(t, err)
	if r := reachNow(t, post.ID); r.km != 100 || r.mode != "manual" {
		t.Fatalf("another topic only: %+v", r)
	}
	_, err = a.EditCustomerPost(ctx, writer, post.ID, app.CustomerPostIn{Body: body + " 改了", Topic: "ask"})
	noErr(t, err)
	if r := reachNow(t, post.ID); r.km != 0 || r.mode != "auto" {
		t.Fatalf("other words: %+v", r)
	}
}

// B24-15: hot with no other city to read it, nobody is told; with one, once
// it is hotter, the writer is.
func TestReviewR12B6NotToldWithNoCityAfar(t *testing.T) {
	need(t)
	p, s, writer := heatCity(t)
	reachOn(t, nil)
	post, err := customerPost(t, writer, s, "附近只有一座城市 "+word("o"))
	noErr(t, err)
	did(t, "comment", post.ID, crowd(t, 6, false))
	if r := reachOf(t, post.ID); r.km != 100 {
		t.Fatalf("hot: %+v", r)
	}
	if n := heatTold(t, writer, "community.heat_up%"); n != 0 {
		t.Fatal("told that cities further away read it: there is none")
	}
	reachCity(t, p, p.cc, 1.35)
	did(t, "comment", post.ID, crowd(t, 10, false))
	if r := reachOf(t, post.ID); r.km != 300 {
		t.Fatalf("hotter: %+v", r)
	}
	if n := heatTold(t, writer, "community.heat_up"); n != 1 {
		t.Fatalf("a city reads it now: told %d times", n)
	}
}

// B24-16: a heat found made up is nothing on every line, today's too.
func TestReviewR12B6GamedHasNoToday(t *testing.T) {
	ctx, a := context.Background(), need(t)
	_, s, writer := heatCity(t)
	reachOn(t, nil)
	post, err := customerPost(t, writer, s, "刷出来的热度 "+word("z"))
	noErr(t, err)
	did(t, "comment", post.ID, crowd(t, 12, false))
	runHeat(t)
	noErr(t, a.SetPostReach(ctx, adminActor(t), post.ID, app.ReachIn{Do: "gamed", Note: "同一批号码"}))
	d, err := a.HeatPostOf(ctx, post.ID)
	noErr(t, err)
	if !d.Gamed || d.Heat != 0 || d.Today != 0 || len(d.Curve) == 0 || d.Curve[len(d.Curve)-1].Heat != 0 {
		t.Fatalf("made up: heat %d, today %d, the line %+v", d.Heat, d.Today, d.Curve)
	}
	for _, l := range d.Lines {
		if l.Heat != 0 || l.Kind == "comment" && l.People != 12 {
			t.Fatalf("what it was made of: %+v", l)
		}
	}
}

// B24-17: a store's post not out yet takes another video: the first one,
// still on its way, is given up; one another post waits for goes on.
func TestReviewR12B6SwappedVideoIsGivenUp(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	s := newStore(t, false)
	by := sender(t, s)
	communityRules(t, nil)
	videoRules(t, func(r *app.VideoRules) {})
	begin := func() int64 {
		t.Helper()
		v, err := a.BeginStoreVideo(ctx, by, vidIn("local", 1<<20, 3, 1))
		noErr(t, err)
		return v.ID
	}
	first := begin()
	post := videoPost(t, s, "换一条视频 "+word("x"), first, nil)
	tamper(t, `UPDATE videos SET created_at = created_at - interval '1 hour' WHERE id=$1`, first)
	sendPieces(t, by, first, vidClip(t, 3))
	_, err := a.FinishVideo(ctx, by, first, app.VideoSent{})
	noErr(t, err)
	second := begin()
	t.Cleanup(func() { tamper(t, `UPDATE videos SET state='failed' WHERE id=$1`, second) }) // not in the way of the next test's
	noErr(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "换好了", Media: []app.PostMedia{{T: "video", Video: second}}}))
	var state, why string
	noErr(t, a.DB.QueryRow(ctx, `SELECT state, error FROM videos WHERE id=$1`, first).Scan(&state, &why))
	if state != "failed" || why != "cancelled" {
		t.Fatalf("the video it had: %s %q", state, why)
	}
	// kept while another post waits for it
	other := videoPost(t, s, "同一条视频 "+word("y"), second, nil)
	noErr(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "不要视频了"}))
	noErr(t, a.DB.QueryRow(ctx, `SELECT state FROM videos WHERE id=$1`, second).Scan(&state))
	if state == "failed" {
		t.Fatal("given up while another post waits for it")
	}
	_ = other
}
