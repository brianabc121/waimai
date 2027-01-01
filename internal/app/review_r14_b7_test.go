package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/storage"
)

// Review 1184f67 (R14), batch 7: the plaza's lists and "推荐", following,
// meetups, videos in the chat, who is there, small pictures.

// B46-3: the host says no while the platform has the group closed: given
// back, it is the host who put them out, which counts among the hosts who
// did; declined by the clock meanwhile, nobody did.
func TestR14DeclinedWhileTheGroupWasClosed(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newMeetupCity(t)
	on, off := true, false
	how := func(gid, who int64) (left string) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(left_how, '') FROM chat_group_members WHERE group_id=$1 AND customer_id=$2`, gid, who).Scan(&left))
		return left
	}
	admin := adminActor(t)
	for _, byHost := range []bool{true, false} {
		host := meetupHost(t) // (one whose group was closed hosts no more for a while)
		m, err := c.start(t, host, func(in *app.MeetupIn) { in.Group, in.GroupAsk, in.Approve = &on, &off, true })
		noErr(t, err)
		ann := old(t)
		j, err := a.JoinMeetupGroup(ctx, ann, m.ID, app.MeetupGroupIn{})
		noErr(t, err)
		// with one who goes, or it is called off at its deadline
		bob := old(t)
		for _, who := range []int64{ann, bob} {
			_, err = a.JoinMeetup(ctx, who, m.ID, app.MeetupJoinIn{})
			noErr(t, err)
		}
		noErr(t, a.MeetupDecide(ctx, host, m.ID, handleOf(t, bob), "approve"))
		noErr(t, a.ActOnOwnGroup(ctx, admin, j.GroupID, app.AdminOwnAction{Action: "dissolve", Rule: 3, Note: "看错了"}))
		want := "removed"
		if byHost {
			noErr(t, a.MeetupDecide(ctx, host, m.ID, handleOf(t, ann), "decline"))
		} else {
			want = "meetup"
			tamper(t, `UPDATE meetups SET closes_at = now() - interval '1 minute' WHERE id=$1`, m.ID)
			_, err = a.RunMeetupClock(ctx)
			noErr(t, err)
		}
		noErr(t, a.ActOnOwnGroup(ctx, admin, j.GroupID, app.AdminOwnAction{Action: "restore"}))
		if inGroup(t, j.GroupID, ann) || how(j.GroupID, ann) != want {
			t.Errorf("declined by the host %v, the group given back: in it %v, put out %q, want %q", byHost, inGroup(t, j.GroupID, ann), how(j.GroupID, ann), want)
		}
	}
}

// B46-4: the day's messages used up does not shut the conversation for
// videos: choosing one is open, and sending it says the day is used up.
func TestR14DayUsedUpIsNotShut(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { r.CustomerDay, r.LimitedDay = 1, 1 })
	s := newStore(t, false)
	gid, _, code := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	to := memberTo("fan", ann, gid)
	_, err := say(ann, gid, "一")
	noErr(t, err)
	room, err := a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if room.Off {
		t.Fatalf("the day used up: %+v, want the room open", room)
	}
	_, err = a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("r14b7")))
	wantCode(t, err, "DAILY_LIMIT")
}

// B46-5: a video held, whose days in the chat are over: its making is taken
// away like any other's, and there is nothing to appeal for any more.
func TestR14HeldVideoItsDaysOver(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	groupRules(t, nil)
	s := newStore(t, false)
	gid, _, code := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	v := groupVideo(t, memberTo("fan", ann, gid), "stubviolation.mov", uniq("r14b7"))
	held := groupVideoMsg(t, groupPage(t, ann, gid), v)
	if held == nil || held.Status != "pending" || held.Video.Held == nil {
		t.Fatalf("held: %+v", held)
	}
	tamper(t, `UPDATE videos SET created_at = created_at - interval '8 days' WHERE id=$1`, v.ID)
	noErr(t, a.Cleanup(ctx))
	if n := countOf(t, `SELECT count(*) FROM videos WHERE id=$1`, v.ID); n != 1 {
		t.Fatal("its file is there: what says why it is held stays")
	}
	tamper(t, `DELETE FROM chat_media WHERE token = (SELECT chat_file FROM videos WHERE id=$1)`, v.ID)
	if err := a.AppealGroupVideo(ctx, ann, gid, held.Seq, "拍的是海鲜"); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("an appeal for a video that is gone: %v", err)
	}
	noErr(t, a.Cleanup(ctx))
	if n := countOf(t, `SELECT count(*) FROM videos WHERE id=$1`, v.ID); n != 0 {
		t.Fatal("the file is gone, and the making of it stays for good")
	}
}

// B59-1: past the circle, the dearest first is the dearest of the country,
// not of the nearest few hundred; and page after page none is there twice
// nor missing.
func TestR14FarHomesByPrice(t *testing.T) {
	need(t)
	ctx := context.Background()
	defer app.SetListChunk(1)()
	h := newHomesCity(t)
	city := plazaOf(t, h.s)
	who := h.lister(t)
	s := h.listHome(t, who, h.homeIn(t, who))
	id, _, _ := houseRow(t, s.Code)
	// 200 of them from 3 degrees to the north on, each further and dearer
	ids := copies(t, "house_listings", id, 200, `jsonb_build_object('code', upper(substr(md5(l.code || n), 1, 8)), 'shown_lat', l.shown_lat - 3 - n * 0.01,
		'price', 1000000 + 10000 * n, 'phase', 'open', 'first_published_at', now() - make_interval(mins => n))`)
	var codes []string // (the country may have those of other tests)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT array_agg(code) FROM house_listings WHERE id = ANY($1)`, ids).Scan(&codes))
	at := app.LatLng{h.p.lat, h.p.lng}
	for sort, want := range map[string]func(i int) int64{
		"price_desc": func(i int) int64 { return 1000000 + 10000*int64(200-i) },
		"price_asc":  func(i int) int64 { return 1000000 + 10000*int64(i+1) },
	} {
		var got []int64
		for offset := 0; ; {
			p, err := testApp.Houses(ctx, app.HouseQuery{PlazaID: city, At: &at, Far: true, Sort: sort, Offset: offset})
			noErr(t, err)
			for _, c := range p.Homes {
				if slices.Contains(codes, c.Code) {
					got = append(got, c.Price)
				}
			}
			if offset = p.Next; !p.More || len(got) > 400 {
				break
			}
		}
		if len(got) != 200 {
			t.Errorf("%s: %d of the 200 past the circle", sort, len(got))
			continue
		}
		for i, price := range got {
			if price != want(i) {
				t.Errorf("%s: number %d costs %d, want %d", sort, i+1, price, want(i))
				break
			}
		}
	}
}

// B59-3: seen once a moment ago, a post has had its turn, also when it is
// like what the reader just liked.
func TestR14SeenIsNotChased(t *testing.T) {
	need(t)
	ctx := context.Background()
	t.Cleanup(app.SetRecoAgainForTest(10 * time.Minute))
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	// enough for the next opening to go on with what was found
	plain := recoPost(t, eater(t, s), s, "今天吃什么", "")
	facets(t, plain, nil)
	recoCopies(t, plain, crowd(t, 40, false))
	jie := eater(t, s)
	page := feedOf(t, jie, home, "")
	if len(page.Posts) != 10 {
		t.Fatalf("the first batch: %d posts", len(page.Posts))
	}
	// she sees one of them, and likes another post about the same
	seen := page.Posts[0].ID
	seed := recoPost(t, writer, s, "带娃去 Tagaytay 一日游", "")
	tagaytay := word("tagaytay")
	for _, id := range []int64{seen, seed} {
		facets(t, id, map[string]float64{"weekend": 1}, tagaytay)
	}
	noErr(t, testApp.RecordPostEvents(ctx, jie, app.PostEventsIn{City: home, Events: []app.PostEvent{{ID: seen, K: "view", Src: "plaza", Via: "rec:city"}}}))
	_, err := testApp.LikePost(ctx, jie, seed, true)
	noErr(t, err)
	found, _ := recoLast(t, jie)
	page = feedOf(t, jie, home, "")
	if at, ids := recoLast(t, jie); at != found || slices.Contains(ids, seen) {
		t.Errorf("opened again: found at %d, was %d; the one seen is among them: %v", at, found, slices.Contains(ids, seen))
	}
	if slices.ContainsFunc(page.Posts, func(f app.FeedPost) bool { return f.ID == seen }) {
		t.Error("seen a moment ago, and there again for being like the post just liked")
	}
}

// B59-4: a post of a coupon and nothing else, the last of which was taken
// since: opened again within ten minutes, "推荐" has it no more.
func TestR14SpentSinceIsNotShown(t *testing.T) {
	need(t)
	ctx := context.Background()
	t.Cleanup(app.SetRecoAgainForTest(10 * time.Minute))
	reachOn(t, nil)
	_, s, _ := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	plain := recoPost(t, eater(t, s), s, "今天吃什么", "")
	facets(t, plain, nil)
	recoCopies(t, plain, crowd(t, 40, false))
	batch := claimBatch(t, s)
	out, err := testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "限量的券 " + word("q"), Cards: []app.CardRef{{K: "coupon", ID: batch}}}, uniq("k"))
	noErr(t, err)
	jie := eater(t, s)
	// has: when what she reads was found, and whether the post is among it
	has := func() (int64, bool) {
		t.Helper()
		feedOf(t, jie, home, "")
		at, ids := recoLast(t, jie)
		return at, slices.Contains(ids, out.IDs[0])
	}
	found, in := has()
	if !in {
		t.Fatal("there are coupons: the post is in 推荐")
	}
	tamper(t, `UPDATE coupon_batches SET total_quota = 1, issued_count = 1 WHERE id=$1`, batch)
	if at, in := has(); at != found || in {
		t.Fatalf("none is left: found at %d, was %d; the post is still in 推荐: %v", at, found, in)
	}
}

// B59-5: the look for new tags, cut off while the model is asked, still says
// which tags it switched off, and so does the record of who pressed.
func TestR14GrowCutOffSaysWhatItDid(t *testing.T) {
	need(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		leave()
		time.Sleep(50 * time.Millisecond)
		anthropicStream(w, fmt.Sprintf("msg_grow_r14_%d", n), "claude-haiku-5-5", `{"tags":[]}`, 5200, 600, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-test-123456"})
	admin := adminActor(t)
	quiet := func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 }
	communityRules(t, quiet)
	_, s, c1 := heatCity(t)
	writers := []int64{c1, eater(t, s), eater(t, s), eater(t, s)}
	about := wordOf("growrc", 12)
	for i := range 6 {
		_, err := customerPost(t, writers[i%4], s, "都在说 "+about+" "+wordOf("zq", 8))
		noErr(t, err)
	}
	tagNow(t)
	cold := word("gc")
	growClean(t, cold)
	tamper(t, `INSERT INTO reco_tags (code, grp, names, made_by, created_at) SELECT $1, grp, jsonb_build_object('zh', $1::text, 'en', $1::text), 'auto', now() - interval '90 days'
		FROM reco_tags WHERE code = 'hotpot'`, cold)
	communityRules(t, func(r *app.CommunityRules) { quiet(r); r.AIOn, r.AIModel = true, "claude-haiku-5-5" })
	tamper(t, `DELETE FROM reco_tag_grows WHERE day = current_date`)
	run, err := a.RecoGrowNow(ctx, admin)
	if relay.count() != 1 || ctx.Err() == nil {
		t.Fatalf("left while the model was asked: %d asked", relay.count())
	}
	noErr(t, err)
	gone := func(l []app.RecoGrowMade) bool {
		return slices.ContainsFunc(l, func(m app.RecoGrowMade) bool { return m.Code == cold })
	}
	page, err := a.RecoTagsOf(context.Background())
	noErr(t, err)
	if !gone(run.Retired) || page.Grow == nil || page.Grow.Last == nil || !gone(page.Grow.Last.Retired) {
		t.Fatalf("switched off and not said: the run %+v, the day's %+v", run.Retired, page.Grow)
	}
	if n := countOf(t, `SELECT count(*) FROM admin_audit_logs WHERE action = 'community.reco_grow' AND detail->'retired' ? $1`, cold); n != 1 {
		t.Fatalf("%d records of who switched it off", n)
	}
}

// B59-8: the last page of the directory there can be says there is no more,
// and is not followed by a refusal.
func TestR14DirectoryEndsWithoutARefusal(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	shop, err := c.ypShop(t, old(t), nil)
	noErr(t, err)
	var id int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM yp_entries WHERE code = $1`, shop.Code).Scan(&id))
	copies(t, "yp_entries", id, 2100, `jsonb_build_object('code', upper(substr(md5(l.code || n), 1, 8)))`)
	p, err := testApp.YpEntries(ctx, app.YpQuery{PlazaID: c.plaza, Offset: 2000})
	noErr(t, err)
	if len(p.Entries) == 0 || p.More {
		t.Fatalf("at 2,000: %d of them, more %v", len(p.Entries), p.More)
	}
	p, err = testApp.YpEntries(ctx, app.YpQuery{PlazaID: c.plaza, Offset: 1980})
	noErr(t, err)
	if !p.More || p.Next != 2000 {
		t.Fatalf("at 1,980: more %v, next %d", p.More, p.Next)
	}
}

// B59-9: a visitor from nowhere known is not in the first market: what is
// put away there is there for them.
func TestR14NoCountryIsNotTheFirst(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	channelRules(t, nil)
	admin := adminActor(t)
	was, err := a.ChannelCountryOf(ctx, "PH")
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.SaveChannelCountry(context.Background(), admin, was)
		if !was.Saved {
			_, _ = a.DB.Exec(context.Background(), `DELETE FROM channel_countries WHERE country_code = 'PH'`)
		}
		a.PlazaChanged()
	})
	in := was
	in.JobsOn, in.NewsOn, in.Market = false, false, "off"
	_, err = a.SaveChannelCountry(ctx, admin, in)
	noErr(t, err)
	ph, err := a.PlazaChannelsOf(ctx, "PH")
	noErr(t, err)
	if ph.Jobs || ph.News || ph.Market {
		t.Fatalf("put away in PH: %+v", ph)
	}
	if got, err := a.PlazaChannelsOf(ctx, ""); err != nil || !got.Jobs || !got.News || !got.Market {
		t.Fatalf("no country known: %+v %v", got, err)
	}
}

// whileHeld runs f while a transaction holds the pages of these customers,
// as one of them following another does, and then has that transaction take
// what comes next in it: it must not be held by f, or the two wait for each
// other.
func whileHeld(t *testing.T, pages []int64, f func() error, next string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := testApp.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `SELECT 1 FROM community_profiles WHERE customer_id = ANY($1) ORDER BY customer_id FOR NO KEY UPDATE`, pages)
	noErr(t, err)
	done := make(chan error, 1)
	go func() { done <- f() }()
	// it waits for a page held here
	for i := 0; ; i++ {
		if countOf(t, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0 {
			break
		}
		if i > 200 {
			t.Fatal("it does not wait for the pages")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err = tx.Exec(ctx, next, args...); err != nil {
		t.Errorf("the one who holds the pages, going on: %v", err)
	}
	noErr(t, tx.Rollback(ctx))
	noErr(t, <-done)
}

// B55b-1, B55b-5: a customer follows one of the platform's accounts as it
// follows somebody, or as it is closed: nobody holds what the other waits
// for. All take the pages first.
func TestR14FollowsInOneOrder(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, nil)
	s, plaza := opsPlace(t)
	followRules(t, `{}`)
	k, _ := opsKey(t, app.OpsKeyInput{})
	acc := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann, bob, cat := joiner(t), joiner(t), joiner(t)
	bobH := handleOf(t, bob)
	const account = `SELECT 1 FROM customers WHERE id = $1 FOR KEY SHARE NOWAIT` // what the row of a follow needs
	whileHeld(t, []int64{ann, acc.ID}, func() error {
		_, err := a.OpsFollowPerson(ctx, k, acc.ID, bobH, true)
		return err
	}, account, acc.ID)
	byOps := func() int {
		t.Helper()
		return countOf(t, `SELECT count(*) FROM customer_follows WHERE follower_id=$1 AND target_id=$2`, acc.ID, bob)
	}
	if byOps() != 1 {
		t.Fatal("the platform's account does not follow bob")
	}
	whileHeld(t, []int64{ann, acc.ID}, func() error {
		_, err := a.OpsFollowStore(ctx, k, acc.ID, s.slug, true)
		return err
	}, account, acc.ID)

	// cat follows bob, whom the account follows; bob wants no more of the
	// platform's: a follow that is let go holds both pages, then its row
	follow(t, cat, bob)
	const row = `SELECT 1 FROM customer_follows WHERE follower_id = $1 AND target_id = $2 FOR UPDATE NOWAIT`
	no := false
	p, err := a.PrivacyOf(ctx, bob)
	noErr(t, err)
	p.OpsOK = &no
	whileHeld(t, []int64{acc.ID}, func() error {
		_, err := a.SavePrivacy(ctx, bob, *p)
		return err
	}, row, acc.ID, bob)
	if byOps() != 0 {
		t.Fatal("no more of the platform's, and its account still follows bob")
	}
	// bob leaves
	whileHeld(t, []int64{cat}, func() error { return a.CloseAccount(ctx, bob, "注销") }, row, cat, bob)
	wantNumbers(t, "whom cat followed is gone", cat, 0, 0)
	dan := joiner(t)
	follow(t, cat, dan)
	whileHeld(t, []int64{cat, dan}, func() error { return a.CloseAccount(ctx, dan, "注销") }, account, dan)
}

// B55b-2: switched off, "按我的兴趣推荐" keeps nothing to give back: a post
// passed over a moment before, opened now, brings no interest back.
func TestR14ForgottenStaysForgotten(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, home, writer := recoTalk(t)
	ownOnly(t, home)
	hotpot := tagID(t, "hotpot")
	var posts []int64
	for range 4 {
		id := recoPost(t, writer, s, "毛肚七上八下", "")
		facets(t, id, map[string]float64{"hotpot": 1})
		posts = append(posts, id)
	}
	ann := eater(t, s)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	_, err = a.LikePost(ctx, ann, posts[0], true)
	noErr(t, err)
	metVia(t, ann, "", home, "view", "plaza", "rec:city", posts[1:]...)
	if n := countOf(t, `SELECT count(*) FROM customer_interests WHERE customer_id=$1 AND kind='tag' AND ref_id=$2 AND skip_cut_long > 0`, ann, hotpot); n != 1 {
		t.Fatal("three passed over cut the interest")
	}
	noErr(t, a.PostFeedback(ctx, ann, posts[0], "tag", 0, true))
	off := false
	_, err = a.SaveRecoMine(ctx, ann, app.RecoMineIn{On: &off}, "zh")
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM customer_interests WHERE customer_id=$1 AND (skip_cut_at IS NOT NULL OR skip_cut_long <> 0 OR skip_cut_recent <> 0
		OR skip_posts <> '{}' OR skip_cut_posts <> '{}')`, ann); n != 0 {
		t.Fatalf("%d lines still say what was passed over", n)
	}
	noErr(t, a.RecordPostEvents(ctx, ann, app.PostEventsIn{City: home, Events: []app.PostEvent{{ID: posts[1], K: "open", Src: "plaza", Via: "rec:city"}}}))
	if i := interestOf(t, ann, "tag", hotpot); i.long != 0 || i.recent != 0 {
		t.Fatalf("switched off, and the interest came back: %+v", i)
	}
}

// B55b-3: who works on some of a store's brands is told of the new followers
// of those: of another's they could never have read them away.
func TestR14FansOfOnesOwnBrands(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	followRules(t, `{}`)
	s := newStore(t, false)
	other, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "另一个牌子", Code: brandCode("OB"), Delivery: true, MallVisible: true})
	noErr(t, err)
	mine := brandOf(t, s.branchID)
	for range 2 {
		_, err := a.FollowStore(ctx, joiner(t), other.Slug, "store", true)
		noErr(t, err)
	}
	_, err = a.FollowStore(ctx, joiner(t), s.slug, "store", true)
	noErr(t, err)
	note := func(brand int64, of []int64) (fans, fresh int) {
		t.Helper()
		l, err := a.StorePosts(ctx, s.branchID, brand, of, "", 0)
		noErr(t, err)
		return l.Fans.Followers, l.Fans.New
	}
	if n, fresh := note(0, nil); n != 3 || fresh != 3 {
		t.Fatalf("who works on all: %d followers, %d new; want 3 and 3", n, fresh)
	}
	if n, fresh := note(0, []int64{mine}); n != 1 || fresh != 1 {
		t.Fatalf("who works on the first: %d followers, %d new; want 1 and 1", n, fresh)
	}
	noErr(t, a.StoreFansSeen(ctx, s.branchID, 0, []int64{mine}))
	if n, fresh := note(0, []int64{mine}); n != 1 || fresh != 0 {
		t.Fatalf("read: %d followers, %d new; want 1 and 0", n, fresh)
	}
	if n, fresh := note(other.ID, []int64{mine}); n != 0 || fresh != 0 {
		t.Fatalf("another's brand: %d followers, %d new; want none", n, fresh)
	}
}

// B55b-4: a post whose tags cannot be worked out fails the task, so the
// platform sees it, and waits behind those not tried yet.
func TestR14TagsFailingAreSaid(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	bad := recoPost(t, writer, s, "这一条会出错", "")
	next := recoPost(t, eater(t, s), s, "这一条在后面，火锅真好吃", "")
	tagNow(t)
	tamper(t, `UPDATE posts SET tagged_at = NULL WHERE id = ANY($1)`, []int64{bad, next})
	name := fmt.Sprintf("r14_bad_%d", bad)
	tamper(t, `CREATE FUNCTION `+name+`() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.id = `+itoa(bad)+` AND NEW.tagged_at IS NOT NULL THEN RAISE EXCEPTION 'broken on purpose'; END IF; RETURN NEW; END $$`)
	tamper(t, `CREATE TRIGGER `+name+` BEFORE UPDATE ON posts FOR EACH ROW EXECUTE FUNCTION `+name+`()`)
	drop := func() { _, _ = testApp.DB.Exec(context.Background(), `DROP FUNCTION IF EXISTS `+name+`() CASCADE`) }
	t.Cleanup(drop)
	n, err := a.RunPostTags(ctx)
	if err == nil || !strings.Contains(err.Error(), "broken on purpose") || !strings.Contains(err.Error(), itoa(bad)) {
		t.Fatalf("%d done, and it says %v", n, err)
	}
	if !recoOf(t, next).tagged {
		t.Fatal("the one behind it waits for it")
	}
	first := func() (id int64) {
		t.Helper()
		tamper(t, `UPDATE posts SET tagged_at = NULL WHERE id = $1`, next)
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM posts WHERE tagged_at IS NULL AND status = 'published' ORDER BY tag_failed_at NULLS FIRST, id LIMIT 1`).Scan(&id))
		return id
	}
	if got := first(); got != next {
		t.Fatalf("the next to be tried is %d, want the one not tried yet %d", got, next)
	}
	drop()
	tagNow(t)
	if !recoOf(t, bad).tagged || countOf(t, `SELECT count(*) FROM posts WHERE id=$1 AND tag_failed_at IS NOT NULL`, bad) != 0 {
		t.Fatal("once it can be, it is tagged and failed no more")
	}
}

// B55b-6: whoever ends a follow, what it had added to the follower's
// interests goes with it: the one followed taking them off the list, or
// either blocking the other.
func TestR14FollowEndedByAnyone(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	post := recoPost(t, writer, s, "从这条关注的", "")
	facets(t, post, map[string]float64{"travel": 1})
	travel := tagID(t, "travel")
	writerH := handleOf(t, writer)
	for name, end := range map[string]func(ann int64) error{
		"taken off the list":  func(ann int64) error { return a.RemoveFan(ctx, writer, handleOf(t, ann)) },
		"the follower blocks": func(ann int64) error { return a.Block(ctx, ann, writerH, true) },
		"the writer blocks":   func(ann int64) error { return a.Block(ctx, writer, handleOf(t, ann), true) },
	} {
		ann := enrol(t, eater(t, s))
		_, err := a.FollowPerson(ctx, ann, writerH, "post:"+itoa(post), true)
		noErr(t, err)
		if w, i := affinityOf(t, ann, "c", writer), interestOf(t, ann, "tag", travel); !about(w, 6) || !about(i.long, 3) {
			t.Fatalf("followed from the post: %v (6) to the writer, %v (3) of its tag", w, i.long)
		}
		noErr(t, end(ann))
		if w, i := affinityOf(t, ann, "c", writer), interestOf(t, ann, "tag", travel); !about(w, 0) || !about(i.long, 0) {
			t.Errorf("%s: %v (0) to the writer, %v (0) of its tag", name, w, i.long)
		}
	}
	wantNumbers(t, "nobody follows the writer now", writer, 0, 0)
}

// B38-3: a page that said it is there, went out of view at another server
// and is back within twenty seconds: this server believes the rows, not what
// it wrote a moment ago.
func TestR14BackFromAnotherServer(t *testing.T) {
	ctx, a := context.Background(), need(t)
	cid, _ := customer(t)
	seat := app.CustomerSeat(cid)
	away := func() (gone bool) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT away FROM presence WHERE seat=$1`, seat).Scan(&gone))
		return gone
	}
	app.ForgetPresence()
	noErr(t, a.HereOn(ctx, []string{seat}, "phone", false))
	// what another server writes as the page says it goes
	tamper(t, `DELETE FROM presence_pages WHERE seat=$1`, seat)
	tamper(t, `UPDATE presence SET away = true WHERE seat=$1`, seat)
	noErr(t, a.HereOn(ctx, []string{seat}, "phone", false))
	if away() {
		t.Fatal("back in view, and away still")
	}
	// the other way round: gone here, back at the other, gone here again
	noErr(t, a.HereOn(ctx, []string{seat}, "phone", true))
	tamper(t, `INSERT INTO presence_pages (page, seat) VALUES ($1, $2)`, app.PageKey(seat, "phone"), seat)
	tamper(t, `UPDATE presence SET away = false WHERE seat=$1`, seat)
	noErr(t, a.HereOn(ctx, []string{seat}, "phone", true))
	if !away() {
		t.Fatal("gone, and there still")
	}
}

// B38-4: a post whose time comes and one sent at the same moment: the group
// is told of the day's posts once, of one of them.
func TestR14GroupToldOnceOfTwoAtOnce(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	s := newStore(t, false)
	g, _, _ := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	// the day's reminder is of a post for later, which is taken down; the
	// one planned beside it asked for it as well
	later := time.Now().Add(72 * time.Hour)
	first, err := groupPost(t, s, "先排的 "+word("p"), app.PostIn{PublishAt: &later}, g)
	noErr(t, err)
	second, err := groupPost(t, s, "也排在那天 "+word("p"), app.PostIn{PublishAt: &later}, g)
	noErr(t, err)
	noErr(t, a.DeletePost(ctx, s.branchID, first))
	tamper(t, `UPDATE posts SET publish_at = now() - interval '1 second' WHERE id=$1`, second)
	// both are on their way when each asks whether the group was told
	name := fmt.Sprintf("r14_slow_%d", g)
	tamper(t, `CREATE FUNCTION `+name+`() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.group_id = `+itoa(g)+` AND NEW.pinged_at IS NOT NULL THEN PERFORM pg_sleep(0.7); END IF; RETURN NULL; END $$`)
	tamper(t, `CREATE TRIGGER `+name+` AFTER UPDATE ON post_groups FOR EACH ROW EXECUTE FUNCTION `+name+`()`)
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `DROP FUNCTION IF EXISTS `+name+`() CASCADE`) })
	for _, err := range atOnce(2, func(i int) error {
		if i == 0 {
			_, err := a.PublishDuePosts(ctx)
			return err
		}
		_, err := groupPost(t, s, "现在就发 "+word("p"), app.PostIn{}, g)
		return err
	}) {
		noErr(t, err)
	}
	if n := countOf(t, `SELECT count(*) FROM posts p JOIN post_groups pg ON pg.post_id = p.id WHERE pg.group_id=$1 AND p.status='published'`, g); n != 2 {
		t.Fatalf("%d posts out, want 2", n)
	}
	if n := countOf(t, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND kind='post'`, g); n != 1 {
		t.Fatalf("the group is told %d times that day, want once", n)
	}
}

// B38-5: one of a picture's two small copies cleaned away while the store
// kept the other, and the picture is brought back: the one that is missing
// is made again.
func TestR14SmallCopyMadeAgain(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	allSmalls(t)
	m := useMem(t)
	url, err := a.AddImage(ctx, staff, s.branchID, noisyJPEG(t, 800, 600))
	noErr(t, err)
	tok := token(url)
	there := func() (small, mid bool) {
		return m.Has(storage.Public, "p/"+tok+"-s.jpg"), m.Has(storage.Public, "p/"+tok+"-m.jpg")
	}
	for _, stays := range []string{"-m.jpg", "-s.jpg"} {
		a.UseObjects(&badGet{m, func(key string) bool { return strings.Contains(key, tok+stays) }})
		tamper(t, `UPDATE uploads SET state = 'deleted' WHERE token=$1`, tok)
		if err := a.DropSmalls(ctx); err == nil {
			t.Fatal("the store kept one of them")
		}
		if small, mid := there(); small != (stays == "-s.jpg") || mid != (stays == "-m.jpg") {
			t.Fatalf("%s stays: the small one %v, the middle one %v", stays, small, mid)
		}
		// brought back from the trash
		a.UseObjects(m)
		tamper(t, `UPDATE uploads SET state = 'ready' WHERE token=$1`, tok)
		allSmalls(t)
		if small, mid := there(); !small || !mid {
			t.Fatalf("brought back where %s had stayed: the small one %v, the middle one %v", stays, small, mid)
		}
	}
}

// B38-6: a look that names a scheme there is none of has the schemes read
// again once in a while, not for each who opens the store.
func TestR14UnknownSchemeAskedOnce(t *testing.T) {
	noErr(t, need(t).LoadThemePresets(context.Background()))
	app.ForgetThemePresetAsk()
	t.Cleanup(app.ForgetThemePresetAsk)
	none := uniq("none")
	if !app.SchemeAddedElsewhere("classic", none) {
		t.Fatal("the first look reads them")
	}
	for range 3 {
		if app.SchemeAddedElsewhere("classic", none) {
			t.Fatal("read again for the one that is not there")
		}
	}
	if !app.SchemeAddedElsewhere("classic", uniq("other")) {
		t.Fatal("another that is not known has them read at once")
	}
}
