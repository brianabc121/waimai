package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 社区 → 关注 in the platform's back office (docs/FOLLOW_DESIGN.md §15): the
// rules and their record, followers that look made up and what deciding
// about them does to the numbers, one kept from following, who is left out
// of "推荐关注", and the day's numbers.

func TestFollowRulesPage(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	followRules(t, `{}`)
	page, err := a.FollowRulesOf(ctx)
	noErr(t, err)
	r := page.Rules
	if r != page.Defaults || r.Max != 2000 || r.Mix != 2 || r.SuspectDay != 30 || r.SuspectShare != 70 || r.SuspectRing != 10 || r.FakeDays != 30 || r.Paused {
		t.Fatalf("the rules nobody changed are the defaults: %+v", r)
	}
	// half of "推荐" at least is the city's own; a new account gets no more than the others
	bad := r
	bad.Mix = 4
	_, err = a.SaveFollowRules(ctx, admin, bad)
	wantCode(t, err, "VALIDATION")
	bad = r
	bad.NewDay = r.Day + 1
	_, err = a.SaveFollowRules(ctx, admin, bad)
	wantCode(t, err, "VALIDATION")

	logged := len(page.Log)
	r.Max, r.Mix, r.Paused = 1500, 0, true
	_, err = a.SaveFollowRules(ctx, admin, r)
	noErr(t, err)
	page, err = a.FollowRulesOf(ctx)
	noErr(t, err)
	if page.Rules.Max != 1500 || page.Rules.Mix != 0 || !page.Rules.Paused || len(page.Log) != min(logged+1, 10) {
		t.Fatalf("saved, with a line of the record: %+v, %d lines", page.Rules, len(page.Log))
	}
	got := map[string]bool{}
	for _, c := range page.Log[0].Changes {
		got[c.K] = true
	}
	if len(got) != 3 || !got["max"] || !got["mix"] || !got["paused"] || page.Log[0].By != "admin-apptest" {
		t.Fatalf("the record says what was changed and by whom: %+v", page.Log[0])
	}
	// "暂停新的关注": nobody follows anyone new; what is followed stays
	ann, bob := joiner(t), joiner(t)
	_, err = a.FollowPerson(ctx, ann, handleOf(t, bob), "page", true)
	wantCode(t, err, "FOLLOW_PAUSED")
	r.Paused = false
	_, err = a.SaveFollowRules(ctx, admin, r)
	noErr(t, err)
	follow(t, ann, bob)
}

// joiner is a customer with a page in the community and nothing else: no
// order, no post, no comment.
func joiner(t *testing.T) int64 {
	t.Helper()
	id, _ := customer(t)
	_, err := testApp.JoinCommunity(context.Background(), id, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	return id
}

// hollowFans makes n customers with nothing but an account follow someone
// or a store.
func hollowFans(t *testing.T, n int, person int64, s *store) []int64 {
	t.Helper()
	var ids []int64
	for range n {
		c := joiner(t)
		ids = append(ids, c)
		if person != 0 {
			follow(t, c, person)
		} else {
			_, err := testApp.FollowStore(context.Background(), c, s.slug, "store", true)
			noErr(t, err)
		}
	}
	return ids
}

// suspectOf finds the open line of an account.
func suspectOf(t *testing.T, person, brand int64) *app.FollowSuspect {
	t.Helper()
	l, err := testApp.FollowSuspects(context.Background(), "open")
	noErr(t, err)
	for i, s := range l.Rows {
		if person != 0 && s.CustomerID == person || brand != 0 && s.BrandID == brand {
			return &l.Rows[i]
		}
	}
	return nil
}

func storeFollowers(t *testing.T, s *store) (n int) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT followers FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&n))
	return
}

func TestFollowSuspects(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	followRules(t, `{"suspect_day": 5, "suspect_share": 60, "suspect_ring": 3, "fake_days": 30}`)
	s := newStore(t, false)
	ann := joiner(t)
	// six with nothing but an account, and one who ordered: seven new in a day, six of them hollow
	real := eater(t, s)
	fans := hollowFans(t, 6, ann, nil)
	follow(t, real, ann)
	// five followers of whom two are hollow are no surge
	cat := joiner(t)
	hollowFans(t, 2, cat, nil)
	for range 3 {
		follow(t, eater(t, s), cat)
	}

	_, err := a.FollowScan(ctx)
	noErr(t, err)
	sp := suspectOf(t, ann, 0)
	if sp == nil || sp.Why != "surge" || sp.Fresh != 7 || sp.Hollow != 6 || sp.Fans != 6 || sp.Kind != "person" || sp.Followers != 7 || sp.Face.Handle == "" {
		t.Fatalf("ann's followers look made up: %+v", sp)
	}
	if suspectOf(t, cat, 0) != nil {
		t.Fatal("cat's followers are mostly people who ordered: not listed")
	}
	// looked for again, the same line; and nothing changed meanwhile, nobody told
	found, err := a.FollowScan(ctx)
	noErr(t, err)
	if again := suspectOf(t, ann, 0); found != 0 || again == nil || again.ID != sp.ID {
		t.Fatalf("the same line, not a second one: found %d, %+v", found, again)
	}
	wantNumbers(t, "listed only", ann, 7, 0)
	if k, _ := lastMessage(t, ann); k == "community.fans_fake_surge" {
		t.Fatal("a line in the platform's list tells nobody")
	}
	views := auditCount(t, "community.follow_suspect_view")
	one, err := a.FollowSuspectOf(ctx, admin, sp.ID)
	noErr(t, err)
	if len(one.Sample) != 6 || !one.Sample[0].Hollow || auditCount(t, "community.follow_suspect_view") != views+1 {
		t.Fatalf("the followers it is about, and that the platform looked is written down: %+v", one.Sample)
	}

	// 认定刷粉: the six are not in the number nor in the list; ann is told and out of "推荐关注"
	wantCode(t, a.DecideFollowSuspect(ctx, admin, sp.ID, app.SuspectIn{Verdict: "maybe"}), "VALIDATION")
	noErr(t, a.DecideFollowSuspect(ctx, admin, sp.ID, app.SuspectIn{Verdict: "fake", Note: "同一个设备"}))
	wantCode(t, a.DecideFollowSuspect(ctx, admin, sp.ID, app.SuspectIn{Verdict: "ok"}), "SUSPECT_DECIDED")
	wantNumbers(t, "found made up", ann, 1, 0)
	list, err := a.MyFollows(ctx, ann, app.FollowListQuery{Tab: "fans"})
	noErr(t, err)
	if list.Fans != 1 || len(list.Rows) != 1 || list.NewFans != 1 {
		t.Fatalf("the list has the one who is counted: %+v", list)
	}
	// they still follow her: nothing was unfollowed, and their own numbers stand
	wantNumbers(t, "a follower not counted", fans[0], 0, 1)
	key, link := lastMessage(t, ann)
	acts, err := a.MyCommunityActions(ctx, ann)
	noErr(t, err)
	if key != "community.fans_fake_surge" || len(acts) != 1 || acts[0].Kind != "fans_fake" || acts[0].Removed != 6 || acts[0].Days != 30 ||
		link != "/me/community?action="+itoa(acts[0].ID) || acts[0].AppealUntil == nil {
		t.Fatalf("ann is told, with a decision she may appeal: %q %q %+v", key, link, acts)
	}
	var out bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT no_suggest_until > now() + interval '29 days' FROM community_profiles WHERE customer_id=$1`, ann).Scan(&out))
	if !out {
		t.Fatal("ann is out of 推荐关注 for the rules' days")
	}
	if n, err := a.FollowCountFaults(ctx); err != nil || n != 0 {
		t.Fatalf("the night's check counts as the pages do: %d faults, %v", n, err)
	}
	// one of them lets go and follows again: still not counted
	unfollow(t, fans[0], ann)
	follow(t, fans[0], ann)
	wantNumbers(t, "followed again", ann, 1, 0)
	// decided, the same followers are not listed again
	_, err = a.FollowScan(ctx)
	noErr(t, err)
	if suspectOf(t, ann, 0) != nil {
		t.Fatal("what was decided is not listed again")
	}

	// ann appeals and wins: they count again, she may be suggested again
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, acts[0].ID, app.AppealIn{Text: "都是我的同学"}))
	noErr(t, a.DecideAppeal(ctx, admin, acts[0].ID, app.AppealDecision{Overturn: true}))
	wantNumbers(t, "appeal won", ann, 7, 0)
	var status string
	var until *string
	noErr(t, a.DB.QueryRow(ctx, `SELECT s.status, p.no_suggest_until::text FROM follow_suspects s JOIN community_profiles p ON p.customer_id = s.customer_id
		WHERE s.id=$1`, sp.ID).Scan(&status, &until))
	if status != "undone" || until != nil {
		t.Fatalf("taken back: %s, out of the suggestions until %v", status, until)
	}
	if n, err := a.FollowCountFaults(ctx); err != nil || n != 0 {
		t.Fatalf("after the appeal: %d faults, %v", n, err)
	}

	// a store: 没问题 lets its followers be, and they are not listed again
	s2 := newStore(t, false)
	hollowFans(t, 5, 0, s2)
	_, err = a.FollowScan(ctx)
	noErr(t, err)
	b2 := brandOf(t, s2.branchID)
	sp2 := suspectOf(t, 0, b2)
	if sp2 == nil || sp2.Kind != "store" || sp2.Fresh != 5 || sp2.Hollow != 5 || sp2.Followers != 5 || sp2.Face.Slug != s2.slug {
		t.Fatalf("a store whose followers look made up: %+v", sp2)
	}
	waiting, err := a.FollowWaiting(ctx)
	noErr(t, err)
	noErr(t, a.DecideFollowSuspect(ctx, admin, sp2.ID, app.SuspectIn{Verdict: "ok"}))
	_, err = a.FollowScan(ctx)
	noErr(t, err)
	after, err := a.FollowWaiting(ctx)
	noErr(t, err)
	if suspectOf(t, 0, b2) != nil || storeFollowers(t, s2) != 5 || after != waiting-1 {
		t.Fatalf("没问题: counted as before, not listed again; %d wait, were %d", after, waiting)
	}
	// more of the same the next hour are a new line
	hollowFans(t, 5, 0, s2)
	_, err = a.FollowScan(ctx)
	noErr(t, err)
	sp2 = suspectOf(t, 0, b2)
	if sp2 == nil || sp2.Fresh != 5 || sp2.Fans != 5 {
		t.Fatalf("five more since the platform decided: %+v", sp2)
	}
	// 认定刷粉 of a store: its page says so, with an appeal; the platform takes it back
	noErr(t, a.DecideFollowSuspect(ctx, admin, sp2.ID, app.SuspectIn{Verdict: "fake"}))
	page, err := a.StoreFans(ctx, s2.branchID, 0, nil, "", 0)
	noErr(t, err)
	if storeFollowers(t, s2) != 5 || page.Followers != 5 || len(page.Rows) != 5 || page.Fake == nil || page.Fake.N != 5 || page.Fake.AppealUntil == nil {
		t.Fatalf("five of the store's ten are not counted, and its page says so: %+v, %+v", page, page.Fake)
	}
	noErr(t, a.Appeal(ctx, app.Reporter{BranchID: s2.branchID}, page.Fake.ActionID, app.AppealIn{Text: "开业活动来的客人"}))
	wantCode(t, a.UndoFollowSuspect(ctx, admin, sp.ID), "NOT_FAKE")
	noErr(t, a.UndoFollowSuspect(ctx, admin, sp2.ID))
	page, err = a.StoreFans(ctx, s2.branchID, 0, nil, "", 0)
	noErr(t, err)
	if storeFollowers(t, s2) != 10 || page.Fake != nil || len(page.Rows) != 10 {
		t.Fatalf("taken back: ten again, and the page says nothing: %+v", page)
	}
	// the appeal that waited is not left for someone to decide
	var appeal string
	noErr(t, a.DB.QueryRow(ctx, `SELECT m.appeal FROM moderation_actions m JOIN follow_suspects s ON s.action_id = m.id WHERE s.id=$1`, sp2.ID).Scan(&appeal))
	if appeal != "overturned" {
		t.Fatalf("taken back while an appeal waited: the appeal is %q", appeal)
	}

	// a ring: four who all followed each other the same day
	var ring []int64
	for range 4 {
		ring = append(ring, joiner(t))
	}
	for _, x := range ring {
		for _, y := range ring {
			if x != y {
				follow(t, x, y)
			}
		}
	}
	_, err = a.FollowScan(ctx)
	noErr(t, err)
	for _, x := range ring {
		if sp := suspectOf(t, x, 0); sp == nil || sp.Why != "mutual" || sp.Fresh != 3 || sp.Fans != 3 {
			t.Fatalf("each of the ring is listed with the three others: %+v", sp)
		}
	}
	// one closes their account: gone from the list and from the others' lines
	noErr(t, a.CloseAccount(ctx, ring[0], "注销"))
	if suspectOf(t, ring[0], 0) != nil {
		t.Fatal("a closed account is not in the platform's list")
	}
	if sp := suspectOf(t, ring[1], 0); sp == nil || sp.Fans != 2 {
		t.Fatalf("and not among another's followers: %+v", sp)
	}
}

func TestFollowStop(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	followRules(t, `{}`)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.BrandPostsDay = 0, 0, 100 })
	s := newStore(t, false)
	ann, bob, cat, dan := eater(t, s), eater(t, s), eater(t, s), eater(t, s)
	annH, bobH := handleOf(t, ann), handleOf(t, bob)
	handleOf(t, cat)
	// ann follows bob and lets go, again and again; bob reports her page for it
	for range 2 {
		follow(t, ann, bob)
		unfollow(t, ann, bob)
	}
	follow(t, ann, cat)
	// the reason is for a person's page alone
	post := storePost(t, s, "随便写写 "+word("fo"))
	wantCode(t, a.Report(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "post", ID: post, Reason: "follow_spam"}), "VALIDATION")
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "person", Handle: annH, Reason: "follow_spam", Note: "一直关注又取消"}))

	find := func(who int64) *app.FollowReport {
		t.Helper()
		l, err := a.FollowReports(ctx)
		noErr(t, err)
		for i, r := range l {
			if r.CustomerID == who {
				return &l[i]
			}
		}
		return nil
	}
	r := find(ann)
	if r == nil || r.Reports != 1 || r.Others != 0 || r.Again != 2 || r.Follows != 3 || len(r.Notes) != 1 || r.StoppedUntil != nil || r.Face.Handle != annH {
		t.Fatalf("ann waits for the platform, with what she did: %+v", r)
	}
	wantCode(t, a.DecideFollowReport(ctx, admin, r.CaseID, app.FollowStopIn{Days: 5}), "VALIDATION")
	noErr(t, a.DecideFollowReport(ctx, admin, r.CaseID, app.FollowStopIn{Days: 7}))
	wantCode(t, a.DecideFollowReport(ctx, admin, r.CaseID, app.FollowStopIn{Days: 7}), "CASE_CLOSED")
	if find(ann) != nil {
		t.Fatal("decided: no longer waiting")
	}
	// she follows nobody new for the days, a person or a store; whom she follows stays
	_, err := a.FollowPerson(ctx, ann, bobH, "page", true)
	wantCode(t, err, "FOLLOW_STOPPED")
	_, err = a.FollowStore(ctx, ann, s.slug, "store", true)
	wantCode(t, err, "FOLLOW_STOPPED")
	wantNumbers(t, "kept from following", ann, 0, 1)
	unfollow(t, ann, cat)
	if k, _ := lastMessage(t, ann); k != "community.follow_stop" {
		t.Fatalf("ann is told: %q", k)
	}
	if k, _ := lastMessage(t, bob); k != "community.report_acted" {
		t.Fatalf("bob is told something was done: %q", k)
	}
	var decision string
	var rule int
	noErr(t, a.DB.QueryRow(ctx, `SELECT decision, rule FROM moderation_cases WHERE id=$1 AND status='closed'`, r.CaseID).Scan(&decision, &rule))
	if decision != "follow_stop" || rule != 2 {
		t.Fatalf("the case is closed by it: %s, rule %d", decision, rule)
	}
	p, err := a.CommunityPersonOf(ctx, ann)
	noErr(t, err)
	if p.FollowStop == nil || p.Strikes != 0 || len(p.Actions) != 1 || p.Actions[0].Kind != "follow_stop" || p.Actions[0].Days != 7 {
		t.Fatalf("her page in the back office says so, and it is no strike: %+v", p)
	}
	// she appeals and wins: she follows again
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, p.Actions[0].ID, app.AppealIn{Text: "手滑点错了"}))
	noErr(t, a.DecideAppeal(ctx, admin, p.Actions[0].ID, app.AppealDecision{Overturn: true}))
	follow(t, ann, cat)

	// from her page in the back office, for 30 days; lifted early
	wantCode(t, a.FollowStopCustomer(ctx, admin, ann, app.FollowStopIn{Days: 1}), "VALIDATION")
	noErr(t, a.FollowStopCustomer(ctx, admin, ann, app.FollowStopIn{Days: 30, Note: "又来了"}))
	_, err = a.FollowPerson(ctx, ann, bobH, "page", true)
	wantCode(t, err, "FOLLOW_STOPPED")
	noErr(t, a.FollowGoCustomer(ctx, admin, ann))
	wantCode(t, a.FollowGoCustomer(ctx, admin, ann), "NOT_STOPPED")
	follow(t, ann, bob)
	if k, _ := lastMessage(t, ann); k != "community.follow_go" {
		t.Fatalf("told she may follow again: %q", k)
	}

	// 不处理: nothing is done to cat, and dan is told so
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: dan}, app.ReportIn{Kind: "person", Handle: handleOf(t, cat), Reason: "follow_spam"}))
	rc := find(cat)
	if rc == nil {
		t.Fatal("cat waits for the platform")
	}
	noErr(t, a.DecideFollowReport(ctx, admin, rc.CaseID, app.FollowStopIn{}))
	if k, _ := lastMessage(t, dan); k != "community.report_kept" || find(cat) != nil {
		t.Fatalf("dan is told nothing was found: %q", k)
	}
	follow(t, cat, dan)
}

func TestUnsuggested(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	followRules(t, `{}`)
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts = 0, 0, 100, 100
	})
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	// a city has its plaza once it has three stores
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	plaza := plazaOf(t, s)
	// ann ordered at s; bob wrote something and follows her: both are suggested to her
	ann, bob := eater(t, s), eater(t, s)
	post, err := customerPost(t, bob, s, "阿波的动态 "+word("fo"))
	noErr(t, err)
	postAt(t, post.ID, time.Hour)
	follow(t, bob, ann)
	bobH := handleOf(t, bob)
	has := func() (person, shop bool) {
		t.Helper()
		out, err := a.FollowSuggest(ctx, app.PostViewer{CustomerID: ann}, plaza, 0)
		noErr(t, err)
		for _, r := range out.Rows {
			person = person || r.Face.Handle == bobH
			shop = shop || r.Face.Slug == s.slug
		}
		return
	}
	if p, sh := has(); !p || !sh {
		t.Fatalf("bob and the store are suggested to ann: %v %v", p, sh)
	}
	listed := func() (person, shop bool) {
		t.Helper()
		l, err := a.UnsuggestedList(ctx)
		noErr(t, err)
		for _, u := range l {
			person = person || u.CustomerID == bob && u.Until == nil
			shop = shop || u.Face.Slug == s.slug && u.Until == nil
		}
		return
	}
	wantCode(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "person", Key: "nobody-" + uniq("x"), Off: true}), "NOT_FOUND")
	wantCode(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "group", Key: bobH, Off: true}), "VALIDATION")
	noErr(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "person", Key: bobH, Off: true}))
	noErr(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "store", Key: s.slug, Off: true}))
	if p, sh := has(); p || sh {
		t.Fatalf("kept out of 推荐关注: %v %v", p, sh)
	}
	if p, sh := listed(); !p || !sh {
		t.Fatalf("and in the platform's list of them: %v %v", p, sh)
	}
	// they can still be followed
	follow(t, ann, bob)
	unfollow(t, ann, bob)
	noErr(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "person", Key: bobH}))
	noErr(t, a.SetUnsuggested(ctx, admin, app.UnsuggestIn{Kind: "store", Key: s.slug}))
	if p, sh := has(); !p || !sh {
		t.Fatalf("let in again: %v %v", p, sh)
	}
	if p, sh := listed(); p || sh {
		t.Fatal("and off the list")
	}
	// one the platform decided against is not suggested for 30 days, unless the appeal wins
	noErr(t, a.FollowStopCustomer(ctx, admin, bob, app.FollowStopIn{Days: 7}))
	if p, _ := has(); p {
		t.Fatal("one the platform decided against is not suggested")
	}
	acts, err := a.MyCommunityActions(ctx, bob)
	noErr(t, err)
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: bob}, acts[0].ID, app.AppealIn{Text: "不是我"}))
	noErr(t, a.DecideAppeal(ctx, admin, acts[0].ID, app.AppealDecision{Overturn: true}))
	if p, _ := has(); !p {
		t.Fatal("the appeal won: suggested again")
	}
}

func TestFollowData(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	followRules(t, `{}`)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.BrandPostsDay = 0, 0, 100 })
	s := newStore(t, false)
	ann, bob := eater(t, s), eater(t, s)
	before, err := a.FollowDataOf(ctx)
	noErr(t, err)
	if len(before.Days) != 30 {
		t.Fatalf("thirty days: %d", len(before.Days))
	}
	today := func(d *app.FollowData) app.FollowDay { return d.Days[len(d.Days)-1] }

	follow(t, ann, bob)
	_, err = a.FollowStore(ctx, ann, s.slug, "store", true)
	noErr(t, err)
	_, err = a.FollowStore(ctx, bob, s.slug, "post", true)
	noErr(t, err)
	unfollow(t, ann, bob)
	// ann opens the page "关注" twice today: one person
	for range 2 {
		followingPage(t, ann, app.FollowingQuery{})
	}
	// a post "推荐" showed her for a follow: seen, then opened; seen again is the same view
	post := storePost(t, s, "给粉丝看的 "+word("fo"))
	for _, k := range []string{"view", "view", "open"} {
		noErr(t, a.RecordPostEvents(ctx, ann, app.PostEventsIn{Events: []app.PostEvent{{ID: post, K: k, Src: "mix"}}}))
	}
	// bob's follow of the store was eight days ago, and his order there came the day after
	_, err = a.DB.Exec(ctx, `UPDATE follow_log SET at = now() - interval '8 days' WHERE customer_id=$1 AND target_brand IS NOT NULL`, bob)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET created_at = now() - interval '7 days' WHERE customer_id=$1`, bob)
	noErr(t, err)

	d, err := a.FollowDataOf(ctx)
	noErr(t, err)
	if d.People != before.People || d.Stores != before.Stores+2 || d.Followers != before.Followers+2 {
		t.Fatalf("what stands: %d people (were %d), %d stores (were %d), %d who follow (were %d)", d.People, before.People, d.Stores, before.Stores,
			d.Followers, before.Followers)
	}
	// bob's follow of the store is no longer today's
	if n, o := today(d), today(before); n.New != o.New+2 || n.Gone != o.Gone+1 || n.Opens != o.Opens+1 || n.MixViews != o.MixViews+1 || n.MixOpens != o.MixOpens+1 {
		t.Fatalf("today: %+v, was %+v", n, o)
	}
	if d.MixViews != before.MixViews+1 || d.MixOpens != before.MixOpens+1 || d.OtherViews != before.OtherViews || d.OtherOpens != before.OtherOpens {
		t.Fatalf("the mixed posts apart from the plaza's own: %+v, was %+v", d, before)
	}
	if d.StoreFollows != before.StoreFollows+1 || d.Ordered != before.Ordered+1 {
		t.Fatalf("who followed a store and ordered there within a week: %d of %d, were %d of %d", d.Ordered, d.StoreFollows, before.Ordered, before.StoreFollows)
	}
	// the store's own number of the post is the plaza's, as before
	var pz int
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(sum(pz_views), 0) FROM post_stats_daily WHERE post_id=$1`, post).Scan(&pz))
	if pz != 1 {
		t.Fatalf("seen in the plaza once: %d", pz)
	}
}
