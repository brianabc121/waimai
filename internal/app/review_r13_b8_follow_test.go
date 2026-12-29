package app_test

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 8: following (docs/FOLLOW_DESIGN.md) and what is
// around a post (docs/FEED_PLAZA_DESIGN.md).

// followTalk is a city with a store where customers write, and the rules of
// following by themselves.
func followTalk(t *testing.T) (s *store, plaza int64) {
	t.Helper()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts, r.BrandPostsDay = 0, 0, 100, 100, 100
	})
	followRules(t, `{}`)
	p := newPlace(t)
	s = newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	return s, plazaOf(t, s)
}

// enrol takes the community's rules for a customer: they have a page then.
func enrol(t *testing.T, id int64) int64 {
	t.Helper()
	_, err := testApp.JoinCommunity(context.Background(), id, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	return id
}

// B56-2, B56-3: a button pressed twice at once follows once and is written
// down once, so that the one followed is told of a new follower; and of
// many who follow, or let go, in the same moment none is missed.
func TestR13FollowsAtOnce(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _ := followTalk(t)
	ann, bob := eater(t, s), joiner(t)
	bobH := handleOf(t, bob)
	for _, err := range atOnce(4, func(int) error {
		_, err := a.FollowPerson(ctx, ann, bobH, "page", true)
		return err
	}) {
		noErr(t, err)
	}
	for _, err := range atOnce(4, func(int) error {
		_, err := a.FollowStore(ctx, ann, s.slug, "page", true)
		return err
	}) {
		noErr(t, err)
	}
	var people, stores int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE target_customer = $2), count(*) FILTER (WHERE target_brand = $3) FROM follow_log
		WHERE customer_id = $1 AND followed`, ann, bob, brandOf(t, s.branchID)).Scan(&people, &stores))
	if people != 1 || stores != 1 {
		t.Fatalf("pressed four times at once: written down %d times for the person and %d for the store, want 1 and 1", people, stores)
	}
	_, err := a.FollowSweepAt(ctx, time.Now())
	noErr(t, err)
	if k, _ := lastMessage(t, bob); k != "fo.fan1" {
		t.Fatalf("bob is told of the new follower: %q", k)
	}

	// twelve at once
	var fans []int64
	for range 12 {
		fans = append(fans, joiner(t))
	}
	cat := joiner(t)
	catH := handleOf(t, cat)
	for _, err := range atOnce(12, func(i int) error {
		if _, err := a.FollowPerson(ctx, fans[i], catH, "page", true); err != nil {
			return err
		}
		_, err := a.FollowStore(ctx, fans[i], s.slug, "page", true)
		return err
	}) {
		noErr(t, err)
	}
	wantNumbers(t, "twelve followed cat at once", cat, 12, 0)
	if n := storeFollowers(t, s); n != 13 {
		t.Fatalf("the store's followers: %d, want 12 and ann", n)
	}
	// one who lets eight go at once
	dan := joiner(t)
	for _, f := range fans[:8] {
		follow(t, dan, f)
	}
	for _, err := range atOnce(8, func(i int) error {
		_, err := a.FollowPerson(ctx, dan, handleOf(t, fans[i]), "", false)
		return err
	}) {
		noErr(t, err)
	}
	wantNumbers(t, "dan let eight go at once", dan, 0, 0)
}

// B56-9, B56-7: "特别关注" stops at its limit when two are marked at once,
// and a store that closed holds none of the places.
func TestR13StarRoom(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _ := followTalk(t)
	followRules(t, `{"star": 3}`)
	ann := eater(t, s)
	var who []string
	for range 4 {
		x := joiner(t)
		follow(t, ann, x)
		who = append(who, handleOf(t, x))
	}
	ok := 0
	for _, err := range atOnce(4, func(i int) error { return a.StarPerson(ctx, ann, who[i], true) }) {
		if err == nil {
			ok++
			continue
		}
		wantCode(t, err, "FOLLOW_STAR_MAX")
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_follows WHERE follower_id=$1 AND starred`, ann).Scan(&n))
	if ok != 3 || n != 3 {
		t.Fatalf("four marked at once where three may be: %d went through, %d are marked", ok, n)
	}
	// a store marked, then closed: its place is free again
	bob := eater(t, s)
	other := newStore(t, false)
	for _, st := range []*store{s, other} {
		_, err := a.FollowStore(ctx, bob, st.slug, "page", true)
		noErr(t, err)
		noErr(t, a.StarStore(ctx, bob, st.slug, true))
	}
	x, y := joiner(t), joiner(t)
	follow(t, bob, x)
	follow(t, bob, y)
	noErr(t, a.StarPerson(ctx, bob, handleOf(t, x), true))
	wantCode(t, a.StarPerson(ctx, bob, handleOf(t, y), true), "FOLLOW_STAR_MAX")
	tamper(t, `UPDATE branches SET deleted_at = now() WHERE id=$1`, other.branchID)
	noErr(t, a.StarPerson(ctx, bob, handleOf(t, y), true))
}

// B56-1, B56-12, B56-15, B56-16: the pushes of "特别关注" are so many a day
// however many go out in one turn; who had theirs does not stand in the way
// of others; and an account whose notice fails keeps nobody else waiting.
func TestR13StarPushes(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _ := followTalk(t)
	web := &fakePush{}
	a.Push = map[string]app.PushSender{"web": web}
	defer func() { a.Push = nil }()
	ann, bob := eater(t, s), eater(t, s)
	loc, err := a.CustomerZoneOf(ctx, ann)
	noErr(t, err)
	n := time.Now().In(loc).AddDate(0, 0, 1)
	noon := time.Date(n.Year(), n.Month(), n.Day(), 12, 0, 0, 0, loc)
	for _, c := range []int64{ann, bob} {
		tamper(t, `INSERT INTO customer_devices (customer_id, token, lang) VALUES ($1, $2, 'zh')`, c, uniq("push-token"))
	}
	stores := []*store{s}
	for range 4 {
		stores = append(stores, newStore(t, false))
	}
	post := func(st *store, at time.Time) int64 {
		t.Helper()
		id := storePost(t, st, "店里的新动态 "+word("fp"))
		tamper(t, `UPDATE posts SET publish_at=$2 WHERE id=$1`, id, at)
		return id
	}
	for _, st := range stores {
		_, err := a.FollowStore(ctx, ann, st.slug, "page", true)
		noErr(t, err)
		noErr(t, a.StarStore(ctx, ann, st.slug, true))
	}
	_, err = a.FollowStore(ctx, bob, stores[3].slug, "page", true)
	noErr(t, err)
	noErr(t, a.StarStore(ctx, bob, stores[3].slug, true))
	tamper(t, `UPDATE customer_favorites SET starred_at=$2, pushed_at=NULL WHERE customer_id = ANY($1)`, []int64{ann, bob}, noon.Add(-10*time.Hour))
	mine := map[string]bool{}
	sweep := func(at time.Time) (got []string) {
		t.Helper()
		_, err := a.FollowSweepAt(ctx, at)
		noErr(t, err)
		for _, m := range web.take() {
			if mine[m.URL] {
				got = append(got, m.URL)
			}
		}
		return got
	}
	for _, st := range stores[:3] {
		mine["/p/"+itoa(post(st, noon.Add(-time.Hour)))] = true
	}
	if got := sweep(noon); len(got) != 3 {
		t.Fatalf("three stores' new posts: %v", got)
	}
	// two more in the afternoon: ann had her three; bob, who follows one of
	// the two, is pushed his
	last := []string{"/p/" + itoa(post(stores[3], noon.Add(2*time.Hour))), "/p/" + itoa(post(stores[4], noon.Add(2*time.Hour)))}
	mine[last[0]], mine[last[1]] = true, true
	if got := sweep(noon.Add(3 * time.Hour)); !slices.Equal(got, last[:1]) {
		t.Fatalf("in the afternoon: %v, want bob's alone (%s); three a day", got, last[0])
	}

	// one account's notice fails: the next account's is written, and the
	// starred posts go out
	cat, dan := joiner(t), joiner(t)
	follow(t, ann, cat)
	follow(t, ann, dan)
	name := "r13_bad_tell_" + strconv.FormatInt(cat, 10)
	tamper(t, `CREATE FUNCTION `+name+`() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.customer_id = `+strconv.FormatInt(cat, 10)+` THEN RAISE EXCEPTION 'broken on purpose'; END IF; RETURN NEW; END $$`)
	tamper(t, `CREATE TRIGGER `+name+` BEFORE INSERT ON customer_messages FOR EACH ROW EXECUTE FUNCTION `+name+`()`)
	drop := func() { _, _ = testApp.DB.Exec(context.Background(), `DROP FUNCTION IF EXISTS `+name+`() CASCADE`) }
	t.Cleanup(drop)
	fresh := "/p/" + itoa(post(stores[3], noon.Add(47*time.Hour)))
	mine[fresh] = true
	_, err = a.FollowSweepAt(ctx, noon.Add(48*time.Hour))
	if err == nil || !strings.Contains(err.Error(), "broken on purpose") {
		t.Fatalf("the sweep says what went wrong: %v", err)
	}
	if k, _ := lastMessage(t, dan); k != "fo.fan1" {
		t.Fatalf("the account behind it is told: %q", k)
	}
	sent := 0
	for _, m := range web.take() {
		if m.URL == fresh {
			sent++
		}
	}
	if sent != 2 {
		t.Fatalf("the starred store's post went out to %d, want ann and bob", sent)
	}
	drop()
	_, err = a.FollowSweepAt(ctx, noon.Add(49*time.Hour))
	noErr(t, err)
	if k, _ := lastMessage(t, cat); k != "fo.fan1" {
		t.Fatalf("told in the next turn: %q", k)
	}
}

// B56-5: followers found made up, and the platform takes it back of itself:
// the account may be suggested again, with no appeal needed.
func TestR13FakeTakenBackIsSuggested(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, plaza := followTalk(t)
	followRules(t, `{"suspect_day": 5, "suspect_share": 60, "suspect_ring": 3, "fake_days": 30}`)
	admin := adminActor(t)
	ann, bob := eater(t, s), eater(t, s)
	post, err := customerPost(t, bob, s, "阿波的动态 "+word("fo"))
	noErr(t, err)
	postAt(t, post.ID, time.Hour)
	follow(t, bob, ann)
	has := func() bool {
		t.Helper()
		out, err := a.FollowSuggest(ctx, app.PostViewer{CustomerID: ann}, plaza, 0)
		noErr(t, err)
		return slices.ContainsFunc(out.Rows, func(r app.FollowSuggestion) bool { return r.Face.Handle == handleOf(t, bob) })
	}
	fans := hollowFans(t, 6, bob, nil)
	_, err = a.FollowScan(ctx)
	noErr(t, err)
	sp := suspectOf(t, bob, 0)
	if sp == nil || !has() {
		t.Fatalf("listed for the platform (%+v), and suggested until it decides", sp)
	}
	noErr(t, a.DecideFollowSuspect(ctx, admin, sp.ID, app.SuspectIn{Verdict: "fake"}))
	if has() {
		t.Fatal("found made up: suggested all the same")
	}
	// F30b-20: the page of the case after the followers let go or closed:
	// they are in it without a time they followed at
	one, err := a.FollowSuspectOf(ctx, admin, sp.ID)
	noErr(t, err)
	if len(one.Sample) != 6 || one.Sample[0].At == nil {
		t.Fatalf("the followers it is about: %+v", one.Sample)
	}
	unfollow(t, fans[0], bob)
	one, err = a.FollowSuspectOf(ctx, admin, sp.ID)
	noErr(t, err)
	none := 0
	for _, f := range one.Sample {
		if f.At == nil {
			none++
		}
	}
	if len(one.Sample) != 6 || none != 1 {
		t.Fatalf("one of them follows no more: %d of %d without a time", none, len(one.Sample))
	}
	noErr(t, a.UndoFollowSuspect(ctx, admin, sp.ID))
	if !has() {
		t.Fatal("taken back by the platform, with no appeal: still not suggested")
	}
}

// F30b-19: one kept out of "推荐关注" is let in again by its number: the
// store's second brand, and not the first.
func TestR13UnsuggestedByNumber(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	followRules(t, `{}`)
	admin := adminActor(t)
	bob, s := joiner(t), newStore(t, false)
	other, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "另一个牌子", Code: brandCode("OB"), Delivery: true, MallVisible: true})
	noErr(t, err)
	mine := brandOf(t, s.branchID)
	out := func(brand int64) bool {
		t.Helper()
		l, err := a.UnsuggestedList(ctx)
		noErr(t, err)
		return slices.ContainsFunc(l, func(u app.Unsuggested) bool { return u.BrandID == brand })
	}
	for _, id := range []int64{mine, other.ID} {
		noErr(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "store", ID: id, Off: true}))
	}
	noErr(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "store", ID: other.ID}))
	if !out(mine) || out(other.ID) {
		t.Fatalf("the second brand let in: the first is out %v, the second %v; want true, false", out(mine), out(other.ID))
	}
	noErr(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "person", Key: handleOf(t, bob), Off: true}))
	noErr(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "person", ID: bob}))
	l, err := a.UnsuggestedList(ctx)
	noErr(t, err)
	if slices.ContainsFunc(l, func(u app.Unsuggested) bool { return u.CustomerID == bob }) {
		t.Fatal("the person let in by number is still out")
	}
}

// B56-8: with five or fewer left to suggest, "换一批" shows them all.
func TestR13SuggestedRoundOfFew(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _ := followTalk(t)
	ann := eater(t, s)
	enrol(t, ann)
	var who []int64
	for range 6 {
		x := eater(t, s)
		post, err := customerPost(t, x, s, "写一条 "+word("fo"))
		noErr(t, err)
		postAt(t, post.ID, time.Hour)
		follow(t, x, ann)
		who = append(who, x)
	}
	// of people alone: the store she ordered at is put away
	noErr(t, a.SetUnsuggested(ctx, adminActor(t), app.UnsuggestIn{Kind: "store", Key: s.slug, Off: true}))
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE brands SET no_suggest_until = NULL WHERE id=$1`, brandOf(t, s.branchID))
	})
	round := func(n int) *app.FollowSuggestions {
		t.Helper()
		out, err := a.FollowSuggest(ctx, app.PostViewer{CustomerID: ann}, 0, n)
		noErr(t, err)
		return out
	}
	if out := round(0); len(out.Rows) != 5 || !out.More {
		t.Fatalf("six to suggest: %d in the first round, more %v", len(out.Rows), out.More)
	}
	follow(t, ann, who[0])
	follow(t, ann, who[1])
	if out := round(1); len(out.Rows) != 4 || out.More {
		t.Fatalf("four left, the next round: %d, more %v; want all four", len(out.Rows), out.More)
	}
}

// B56-13, F30a-11: the followers past the first page are as new as when it
// was read, and one removed in between hides none.
func TestR13NewFansPastAPage(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	followRules(t, `{}`)
	ann := joiner(t)
	hollowFans(t, 33, ann, nil)
	page := func(q app.FollowListQuery) *app.FollowList {
		t.Helper()
		q.Tab = "fans"
		l, err := a.MyFollows(ctx, ann, q)
		noErr(t, err)
		return l
	}
	first := page(app.FollowListQuery{})
	if len(first.Rows) != 30 || !first.Rows[29].New || first.NewFans != 33 || first.Next == "" {
		t.Fatalf("the first page: %d, new %v, %d new in all", len(first.Rows), first.Rows[29].New, first.NewFans)
	}
	// two of the page are taken off the list; then the rest is asked for
	seen := map[string]bool{}
	for _, r := range first.Rows {
		seen[r.Face.Handle] = true
	}
	noErr(t, a.RemoveFan(ctx, ann, first.Rows[3].Face.Handle))
	noErr(t, a.RemoveFan(ctx, ann, first.Rows[7].Face.Handle))
	second := page(app.FollowListQuery{After: first.Next, Gone: 2})
	if len(second.Rows) != 3 || second.NewFans != 31 {
		t.Fatalf("the second page: %d, %d new in all; want 3 and 31", len(second.Rows), second.NewFans)
	}
	for _, r := range second.Rows {
		if !r.New || seen[r.Face.Handle] {
			t.Fatalf("of the second page: new %v, on the first too %v", r.New, seen[r.Face.Handle])
		}
	}
	// read again from the top, none is new
	if again := page(app.FollowListQuery{}); again.NewFans != 0 || again.Rows[0].New {
		t.Fatalf("read before: %d new", again.NewFans)
	}
	_, err := a.MyFollows(ctx, ann, app.FollowListQuery{Tab: "fans", After: "30.x"})
	wantCode(t, err, "VALIDATION")
}

// B56-14: jobs of another brand of the same store do not push the followed
// brand's off the page "关注".
func TestR13FollowedBrandsJob(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	m := newMarket(t)
	followRules(t, `{}`)
	tamper(t, `UPDATE branches SET address='1 Rizal St', district='D', opened_at=now() - interval '90 days', created_at=now() - interval '90 days' WHERE id=$1`, m.s.branchID)
	job := postJob(t, m.s, waiterJob())
	tamper(t, `UPDATE hire_posts SET status='published', published_at=now() - interval '1 hour' WHERE id=$1`, job.ID)
	other, err := a.CreateBrand(ctx, m.s.branchID, m.s.staff, app.BrandInput{Name: "另一个牌子", Code: brandCode("OB"), Delivery: true, MallVisible: true})
	noErr(t, err)
	tamper(t, `INSERT INTO hire_posts SELECT (jsonb_populate_record(NULL::hire_posts, to_jsonb(h) || jsonb_build_object(
			'id', nextval(pg_get_serial_sequence('hire_posts', 'id')), 'brand_id', $2::bigint, 'published_at', now() - make_interval(mins => i)))).*
		FROM hire_posts h, generate_series(1, 35) i WHERE h.id = $1`, job.ID, other.ID)
	ann := eater(t, m.s)
	_, err = a.FollowStore(ctx, ann, m.s.slug, "page", true)
	noErr(t, err)
	if got := followingPage(t, ann, app.FollowingQuery{}).Notes; noteKeys(got) != "job:"+itoa(job.ID) {
		t.Fatalf("the followed brand's job under 35 of another's: %q, want job:%d", noteKeys(got), job.ID)
	}
}

// F30a-18: the followers of one brand read, the other brand's stay new.
func TestR13FansSeenByBrand(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	followRules(t, `{}`)
	s := newStore(t, false)
	other, err := a.CreateBrand(ctx, s.branchID, s.staff, app.BrandInput{Name: "另一个牌子", Code: brandCode("OB"), Delivery: true, MallVisible: true})
	noErr(t, err)
	mine := brandOf(t, s.branchID)
	for _, slug := range []string{s.slug, other.Slug} {
		_, err := a.FollowStore(ctx, joiner(t), slug, "store", true)
		noErr(t, err)
	}
	fresh := func(brand int64) int {
		t.Helper()
		f, err := a.StoreFans(ctx, s.branchID, brand, nil, "", 0)
		noErr(t, err)
		return f.NewFans
	}
	if fresh(mine) != 1 || fresh(other.ID) != 1 || fresh(0) != 2 {
		t.Fatalf("one new of each: %d, %d, %d in all", fresh(mine), fresh(other.ID), fresh(0))
	}
	noErr(t, a.StoreFansSeen(ctx, s.branchID, mine, nil))
	if fresh(mine) != 0 || fresh(other.ID) != 1 || fresh(0) != 1 {
		t.Fatalf("the first brand's read: %d, %d, %d in all; want 0, 1, 1", fresh(mine), fresh(other.ID), fresh(0))
	}
}

// B24-6: homes stopped for ever go with the number to the next account, on
// record there and open to appeal, as the market's stop is.
func TestR13HouseStopCarried(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	admin := adminActor(t)
	ann := eater(t, s)
	enrol(t, ann)
	var phone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, ann).Scan(&phone))
	noErr(t, a.HouseOffCustomer(ctx, admin, ann, app.MuteIn{Days: -1, Rule: 3, Note: "假房源"}))
	noErr(t, a.CloseAccount(ctx, ann, "注销"))
	code, err := a.RequestOTP(ctx, phone, "")
	noErr(t, err)
	token, _, err := a.VerifyOTP(ctx, phone, code)
	noErr(t, err)
	c, err := a.CustomerBySession(ctx, token)
	noErr(t, err)
	acts, err := a.MyCommunityActions(ctx, c.ID)
	noErr(t, err)
	if len(acts) != 1 || acts[0].Kind != "house_off" || acts[0].Rule != 3 || acts[0].AppealUntil == nil {
		t.Fatalf("the new account's record: %+v; want the homes' stop, for rule 3, with an appeal", acts)
	}
	off := func() bool {
		t.Helper()
		var off bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(house_off_until > now(), false) FROM community_profiles WHERE customer_id=$1`, c.ID).Scan(&off))
		return off
	}
	if !off() {
		t.Fatal("the new account may put up homes")
	}
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: c.ID}, acts[0].ID, app.AppealIn{Text: "不是我"}))
	noErr(t, a.DecideAppeal(ctx, admin, acts[0].ID, app.AppealDecision{Overturn: true}))
	if off() {
		t.Fatal("the appeal won: still stopped")
	}
}

// B24-3: who saw a post is kept for as long as "试算" looks back at.
func TestR13SeenKeptForTheTrial(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, home, writer := recoTalk(t)
	post := recoPost(t, writer, s, "一个多月前看过", "publish_at = now() - interval '61 days'")
	ann, bob := eater(t, s), eater(t, s)
	metVia(t, ann, "", home, "view", "plaza", "city", post)
	marksBack(t, 45, post)
	metVia(t, bob, "", home, "view", "plaza", "city", post)
	marksBack(t, 62, post)
	tamper(t, `UPDATE post_seen SET day = current_date - 45 WHERE post_id=$1 AND who = 'c:' || $2::bigint::text`, post, ann)
	noErr(t, a.Cleanup(ctx))
	var who []string
	rows, err := a.DB.Query(ctx, `SELECT who FROM post_seen WHERE post_id=$1`, post)
	noErr(t, err)
	for rows.Next() {
		var w string
		noErr(t, rows.Scan(&w))
		who = append(who, w)
	}
	noErr(t, rows.Err())
	if !slices.Equal(who, []string{"c:" + itoa(ann)}) {
		t.Fatalf("kept: %v, want the one of 45 days ago, not that of 62", who)
	}
}

// B24-4: the cities a writer is told of are those of the people told of: a
// passer-by in another city is in neither number.
func TestR13DigestCities(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	near, _ := reachCity(t, p, p.cc, 1.35)
	post := recoPost(t, writer, s, "昨天的", "")
	shop := storePost(t, s, "店里昨天的动态 "+uniq("d"))
	ann := eater(t, s)
	for _, id := range []int64{post, shop} {
		met(t, ann, "", home, id)
		met(t, 0, "dev"+strings.ReplaceAll(uniq("x"), "-", ""), near, id)
	}
	yesterday(t, post, shop)
	tamper(t, `DELETE FROM post_digest_days WHERE day = current_date - 1`)
	_, err := a.RunPostDigest(ctx)
	noErr(t, err)
	if _, bodies, args := digests(t, writer); len(bodies) != 1 || bodies[0] != "昨天你的 1 条动态被 1 人看到。" || args[0]["cities"] == "2" {
		t.Fatalf("the writer was told: %v %v", bodies, args)
	}
	if n := storeNotes(t, s); len(n) != 1 || strings.Contains(n[0], "城市") {
		t.Fatalf("the store was told: %v", n)
	}
}

// B24-5: a card met is told of before its opening is. Opened after all, it
// was not passed over: the points a run of them took come back.
func TestR13OpenedAfterMet(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, home, writer := recoTalk(t)
	recoRulesAs(t, `{"skip_run":3}`)
	ann := eater(t, s)
	_, err := a.RecoPick(ctx, enrol(t, ann), []int{int(tagID(t, "hotpot"))}, "zh")
	noErr(t, err)
	hot := tagID(t, "hotpot")
	var ids []int64
	for range 3 {
		id := recoPost(t, writer, s, "火锅", "")
		facets(t, id, map[string]float64{"hotpot": 1})
		ids = append(ids, id)
	}
	metVia(t, ann, "", home, "view", "plaza", "rec:city", ids...)
	if i := interestOf(t, ann, "tag", hot); !about(i.long, 9.5) {
		t.Fatalf("three passed over: %v (10 - 0.5)", i.long)
	}
	metVia(t, ann, "", home, "open", "plaza", "rec:city", ids[1])
	if i := interestOf(t, ann, "tag", hot); !about(i.long, 11) || i.skips != 0 {
		t.Fatalf("the second one opened a moment later: %v (10 + 1), a run of %d", i.long, i.skips)
	}
	// another post of the kind opened does not give it back
	other := recoPost(t, writer, s, "火锅", "")
	facets(t, other, map[string]float64{"hotpot": 1})
	var more []int64
	for range 3 {
		id := recoPost(t, writer, s, "火锅", "")
		facets(t, id, map[string]float64{"hotpot": 1})
		more = append(more, id)
	}
	metVia(t, ann, "", home, "view", "plaza", "rec:city", more...)
	metVia(t, ann, "", home, "open", "plaza", "rec:city", other)
	if i := interestOf(t, ann, "tag", hot); !about(i.long, 11.5) {
		t.Fatalf("three more passed over, another opened: %v (11 - 0.5 + 1)", i.long)
	}
}

// B24-8: a post opened between two pages of "更多推荐" hides none.
func TestR13MoreAfterOneOpened(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	tamper(t, `UPDATE posts SET plaza = 'out' WHERE plaza = 'in' AND abs(lat - $1) < 3 AND abs(lng - $2) < 6`, p.lat, p.lng)
	base := recoPost(t, writer, s, "这一条", "")
	all := map[int64]bool{}
	for range 15 {
		all[recoPost(t, eater(t, s), s, "别的事", "")] = true
	}
	ann := app.PostViewer{CustomerID: eater(t, s)}
	page, err := a.PostMore(ctx, ann, base, 0, 0, nil)
	noErr(t, err)
	var shown []int64
	for _, x := range page.Posts {
		shown = append(shown, x.ID)
	}
	noErr(t, a.RecordPostEvents(ctx, ann.CustomerID, app.PostEventsIn{Events: []app.PostEvent{{ID: shown[2], K: "open", Src: "more"}}}))
	next, err := a.PostMore(ctx, ann, base, 10, 0, nil, shown...)
	noErr(t, err)
	for _, x := range next.Posts {
		if slices.Contains(shown, x.ID) {
			t.Fatalf("%d is on both pages", x.ID)
		}
		shown = append(shown, x.ID)
	}
	n := 0
	for _, id := range shown {
		if all[id] {
			n++
		}
	}
	if n != 15 || next.More {
		t.Fatalf("two pages show %d of the fifteen, more %v", n, next.More)
	}
}

// B24-9: a post kept already is answered as kept, with no room left and as
// fast as one likes.
func TestR13SavedAgain(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.LikesPerMinute, r.New.Posts = 0, 0, 2, 20 })
	_, s, writer := heatCity(t)
	var ids []int64
	for range 3 {
		post, err := customerPost(t, writer, s, "收藏 "+word("s"))
		noErr(t, err)
		ids = append(ids, post.ID)
	}
	ann, _ := customer(t)
	for _, id := range ids[:2] {
		_, err := a.SavePost(ctx, ann, id, true)
		noErr(t, err)
	}
	_, err := a.SavePost(ctx, ann, ids[2], true)
	wantCode(t, err, "TOO_SOON")
	if n, err := a.SavePost(ctx, ann, ids[0], true); err != nil || n != 1 {
		t.Fatalf("kept already: %d, %v", n, err)
	}
}
