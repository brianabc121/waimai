package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 11 (the plaza, second-hand, jobs, news, the mall,
// SEO and addresses): the posts, the plaza and its moderation (B24).

// B24-6: a store's post kept out of the plaza that was never in it (the
// day's one taken) goes back to that when the decision is overturned.
func TestReviewB11PlazaOutGoesBack(t *testing.T) {
	need(t)
	ctx := context.Background()
	p, s := openPlace(t)
	_ = p
	admin := adminActor(t)
	first := storePost(t, s, "今天的第一条 "+word("a"))
	second := storePost(t, s, "今天的第二条 "+word("b"))
	if plazaState(t, first) != "in" || plazaState(t, second) != "out" {
		t.Fatalf("one a day in the plaza: %s %s", plazaState(t, first), plazaState(t, second))
	}
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: eater(t, s)}, app.ReportIn{Kind: "post", ID: second, Reason: "spam"}))
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, second).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "out", Rule: 5}))
	var act int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE kind='plaza_out' AND target_id=$1`, second).Scan(&act))
	noErr(t, testApp.Appeal(ctx, app.Reporter{BranchID: s.branchID}, act, app.AppealIn{Text: "没有违规"}))
	noErr(t, testApp.DecideAppeal(ctx, admin, act, app.AppealDecision{Overturn: true}))
	if got := plazaState(t, second); got != "out" {
		t.Fatalf("overturned, it is what it was before (out, the day's one taken): %s", got)
	}
}

// B24-7: a reader's news city goes with the city merged into another.
func TestReviewB11MergeKeepsNewsCity(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	admin := adminActor(t)
	p := newPlace(t)
	big, small := newStore(t, false), newStore(t, false)
	p.cityAt(t, big, p.city+"-Big", 0)
	p.cityAt(t, small, p.city+"-Small", 1)
	into, from := plazaOf(t, big), plazaOf(t, small)
	if into == from {
		t.Fatal("two cities")
	}
	reader, _ := customer(t)
	_, err := testApp.DB.Exec(ctx, `INSERT INTO news_prefs (customer_id, plaza_id) VALUES ($1,$2)`, reader, from)
	noErr(t, err)
	noErr(t, testApp.MergePlazas(ctx, admin, into, []int64{from}))
	var got *int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT plaza_id FROM news_prefs WHERE customer_id=$1`, reader).Scan(&got))
	if got == nil || *got != into {
		t.Fatalf("the reader's city is the one merged into (%d): %v", into, got)
	}
}

// B24-12: the open appeals oldest first.
func TestReviewB11AppealsOldestFirst(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	admin := adminActor(t)
	s := newStore(t, false)
	ann, bob := eater(t, s), eater(t, s)
	noErr(t, testApp.MuteCustomer(ctx, admin, ann, app.MuteIn{Days: 7, Rule: 2}))
	noErr(t, testApp.MuteCustomer(ctx, admin, bob, app.MuteIn{Days: 7, Rule: 2}))
	var actA, actB int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE customer_id=$1 AND kind='mute'`, ann).Scan(&actA))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE customer_id=$1 AND kind='mute'`, bob).Scan(&actB))
	noErr(t, testApp.Appeal(ctx, app.Reporter{CustomerID: ann}, actA, app.AppealIn{Text: "先申诉"}))
	noErr(t, testApp.Appeal(ctx, app.Reporter{CustomerID: bob}, actB, app.AppealIn{Text: "后申诉"}))
	list, err := testApp.Appeals(ctx, "open")
	noErr(t, err)
	ia := slices.IndexFunc(list, func(m app.ModAction) bool { return m.ID == actA })
	ib := slices.IndexFunc(list, func(m app.ModAction) bool { return m.ID == actB })
	if ia < 0 || ib < 0 || ia > ib {
		t.Fatalf("the first appealed comes first: %d, %d", ia, ib)
	}
	t.Cleanup(func() {
		for _, id := range []int64{actA, actB} {
			_ = testApp.DecideAppeal(ctx, admin, id, app.AppealDecision{Overturn: true})
		}
	})
}

// B24-14: an edit does not pass on a news: a plain post cannot be emptied.
func TestReviewB11EditKeepsNoNews(t *testing.T) {
	need(t)
	ctx := context.Background()
	_, s := openPlace(t)
	ann := eater(t, s)
	post, err := customerPost(t, ann, s, "原来的话 "+word("x"))
	noErr(t, err)
	var news int64
	if err := testApp.DB.QueryRow(ctx, `SELECT id FROM news_articles ORDER BY id LIMIT 1`).Scan(&news); err != nil {
		news = 1
	}
	_, err = testApp.EditCustomerPost(ctx, ann, post.ID, app.CustomerPostIn{Body: "", NewsID: news})
	wantCode(t, err, "VALIDATION")
	var body string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT body FROM posts WHERE id=$1`, post.ID).Scan(&body))
	if body == "" {
		t.Fatal("emptied")
	}
}

// B24-15: a post the platform kept is not opened again by a scan of the
// words, nor counted.
func TestReviewB11ScanSkipsKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	admin := adminActor(t)
	s := newStore(t, false)
	w := word("扫词")
	post := storePost(t, s, "今天说到 "+w)
	_, err := testApp.AddCommunityWords(ctx, admin, app.WordIn{Words: w, Kind: "watch", Rule: 2})
	noErr(t, err)
	var wid int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM community_words WHERE word=$1`, w).Scan(&wid))
	n, err := testApp.ScanWords(ctx, admin, []int64{wid})
	noErr(t, err)
	if n != 1 {
		t.Fatalf("one post with the word: %d", n)
	}
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "keep"}))
	n, err = testApp.ScanWords(ctx, admin, []int64{wid})
	noErr(t, err)
	var open int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post).Scan(&open))
	if n != 0 || open != 0 {
		t.Fatalf("kept: not found again (%d), no case (%d)", n, open)
	}
}

// B24-16: a customer's edit in a slow city is not held to the comments' gap.
func TestReviewB11EditNotSlowed(t *testing.T) {
	need(t)
	ctx := context.Background()
	_, s := openPlace(t)
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.SlowCommentSecs = 0, 0, 20, 600
	})
	ann := eater(t, s)
	post, err := customerPost(t, ann, s, "原来的话 "+word("x"))
	noErr(t, err)
	noErr(t, testApp.SetPlazaState(ctx, adminActor(t), plazaOf(t, s), app.PlazaStateIn{State: "slow"}))
	_, err = testApp.AddComment(ctx, ann, post.ID, app.CommentIn{Body: "补充一句"})
	noErr(t, err)
	_, err = testApp.EditCustomerPost(ctx, ann, post.ID, app.CustomerPostIn{Body: "改了错别字 " + word("y"), Topic: "show"})
	noErr(t, err)
}

// B24-18: a pinned post set for later leaves the pinned one where it is
// till it goes out.
func TestReviewB11ScheduledPinWaits(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	now, err := testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "置顶 " + word("a"), Pin: true}, word("k"))
	noErr(t, err)
	at := time.Now().Add(48 * time.Hour)
	_, err = testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "下周置顶 " + word("b"), Pin: true, PublishAt: &at}, word("k"))
	noErr(t, err)
	var pinned bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT pinned_at IS NOT NULL FROM posts WHERE id=$1`, now.IDs[0]).Scan(&pinned))
	if !pinned {
		t.Fatal("the pinned post stays pinned till the other goes out")
	}
}

// B24-19: what its writer took down closes its case and tells those who
// reported it.
func TestReviewB11GoneContentTells(t *testing.T) {
	need(t)
	ctx := context.Background()
	_, s := openPlace(t)
	post := storePost(t, s, "动态 "+word("a"))
	answer, err := testApp.StoreComment(ctx, s.branchID, 0, post, app.CommentIn{Body: "店家的回复 " + word("b")})
	noErr(t, err)
	ann := eater(t, s)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "comment", ID: answer.ID, Reason: "spam"}))
	noErr(t, testApp.DeleteStoreComment(ctx, s.branchID, answer.ID))
	var open int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM moderation_cases WHERE target_kind='comment' AND target_id=$1 AND status='open'`, answer.ID).Scan(&open))
	if open != 0 {
		t.Fatal("the store's deleted answer leaves no open case")
	}
	var outcome string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT outcome FROM content_reports WHERE target_kind='comment' AND target_id=$1 AND customer_id=$2`, answer.ID, ann).Scan(&outcome))
	if outcome != "removed" {
		t.Fatalf("the reporter is told: %q", outcome)
	}
	// a customer's own post taken down by them
	bob := eater(t, s)
	mine, err := customerPost(t, bob, s, "我的动态 "+word("c"))
	noErr(t, err)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "post", ID: mine.ID, Reason: "spam"}))
	noErr(t, testApp.DeleteMyPost(ctx, bob, mine.ID))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT outcome FROM content_reports WHERE target_kind='post' AND target_id=$1 AND customer_id=$2`, mine.ID, ann).Scan(&outcome))
	if outcome != "removed" {
		t.Fatalf("the reporter of a post its writer deleted is told: %q", outcome)
	}
}

// B24-20: a reply put back after an appeal does not tell the one answered
// again.
func TestReviewB11CommentToldOnce(t *testing.T) {
	need(t)
	ctx := context.Background()
	_, s := openPlace(t)
	admin := adminActor(t)
	post := storePost(t, s, "动态 "+word("a"))
	ann, bob := eater(t, s), eater(t, s)
	first, err := testApp.AddComment(ctx, ann, post, app.CommentIn{Body: "好吃吗 " + word("q")})
	noErr(t, err)
	reply, err := testApp.AddComment(ctx, bob, post, app.CommentIn{Body: "好吃 " + word("r"), ReplyTo: first.ID})
	noErr(t, err)
	told := func() int {
		var n int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND kind='community' AND msg_key LIKE '%repl%'`, ann).Scan(&n))
		return n
	}
	if told() != 1 {
		t.Fatalf("ann is told of the reply once: %d", told())
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE customer_messages SET read_at=now() WHERE customer_id=$1`, ann)
	noErr(t, err)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "comment", ID: reply.ID, Reason: "harass"}))
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='comment' AND target_id=$1 AND status='open'`, reply.ID).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 2}))
	var act int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE target_kind='comment' AND target_id=$1 AND kind='remove'`, reply.ID).Scan(&act))
	noErr(t, testApp.Appeal(ctx, app.Reporter{CustomerID: bob}, act, app.AppealIn{Text: "没有骚扰"}))
	noErr(t, testApp.DecideAppeal(ctx, admin, act, app.AppealDecision{Overturn: true}))
	if postStatus(t, "comment", reply.ID) != "published" {
		t.Fatal("put back")
	}
	if told() != 1 {
		t.Fatalf("put back, not told again: %d", told())
	}
}

// B24-23: lifting a mute leaves a severe removal with no mute as it is.
func TestReviewB11UnmuteKeepsSevere(t *testing.T) {
	need(t)
	ctx := context.Background()
	_, s := openPlace(t)
	admin := adminActor(t)
	ann := eater(t, s)
	post, err := customerPost(t, ann, s, "动态 "+word("a"))
	noErr(t, err)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: eater(t, s)}, app.ReportIn{Kind: "post", ID: post.ID, Reason: "scam"}))
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post.ID).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "severe", Rule: 3}))
	_, err = testApp.DB.Exec(ctx, `UPDATE moderation_actions SET until=NULL WHERE customer_id=$1 AND kind='severe'`, ann)
	noErr(t, err)
	noErr(t, testApp.MuteCustomer(ctx, admin, ann, app.MuteIn{Days: 7, Rule: 3}))
	noErr(t, testApp.UnmuteCustomer(ctx, admin, ann))
	var lifted bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lifted_at IS NOT NULL FROM moderation_actions WHERE customer_id=$1 AND kind='severe'`, ann).Scan(&lifted))
	if lifted {
		t.Fatal("the removal is not lifted with the mute")
	}
}

// B24-24: an order booked days after its post was opened, finished now,
// is the post's.
func TestReviewB11LateFinishedOrderCounted(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	post := storePost(t, s, "预订的动态 "+word("a"))
	ann, phone := customer(t)
	events(t, ann, "", app.PostEvent{ID: post, K: "open", Src: "store"})
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	back(t, ann, o.ID, 97*time.Hour, 96*time.Hour)
	_, err = testApp.AttributePostOrders(ctx)
	noErr(t, err)
	var got int64
	if err := testApp.DB.QueryRow(ctx, `SELECT post_id FROM post_orders WHERE order_id=$1`, o.ID).Scan(&got); err != nil || got != post {
		t.Fatalf("ordered an hour after opening the post 4 days ago, finished now: %d %v", got, err)
	}
}

// B24-26: a store's post rewritten in another language is of that language.
func TestReviewB11EditPostLang(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	out, err := testApp.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "今天上新 " + word("a"), Lang: "zh"}, word("k"))
	noErr(t, err)
	noErr(t, testApp.EditPost(ctx, s.branchID, out.IDs[0], app.PostIn{Body: "New today " + word("b"), Lang: "en"}))
	var lang string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lang FROM posts WHERE id=$1`, out.IDs[0]).Scan(&lang))
	if lang != "en" {
		t.Fatalf("rewritten in English: %q", lang)
	}
}

// B24-27: one's own page shows the stores one hides from others.
func TestReviewB11OwnPageStores(t *testing.T) {
	need(t)
	ctx := context.Background()
	_, s := openPlace(t)
	ann := eater(t, s)
	_, err := testApp.SavePrivacy(ctx, ann, app.Privacy{Visibility: "all", ShowCity: false, ShowStores: false})
	noErr(t, err)
	me, err := testApp.CommunityOf(ctx, ann)
	noErr(t, err)
	mine, err := testApp.PersonPageOf(ctx, app.PostViewer{CustomerID: ann}, me.Handle, 0)
	noErr(t, err)
	if !mine.Mine || len(mine.Stores) != 1 {
		t.Fatalf("their own page lists their store: %+v", mine.Stores)
	}
	other, err := testApp.PersonPageOf(ctx, app.PostViewer{}, me.Handle, 0)
	noErr(t, err)
	if len(other.Stores) != 0 {
		t.Fatal("hidden from others")
	}
}

// B24-28: a city's orders of the month count one booked long before.
func TestReviewB11OverviewOldOrders(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	p.mode(t, "open", "")
	openCity(t, s, p)
	plaza := plazaOf(t, s)
	_, phone := customer(t)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
	noErr(t, err)
	finishPickup(t, o, s.staff)
	// finished now, not a minute ago: that was last month in the month's first minute
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET created_at = now() - interval '45 days', completed_at = now() WHERE id=$1`, o.ID)
	noErr(t, err)
	ov, err := testApp.CommunityOverview(ctx, "")
	noErr(t, err)
	for _, c := range ov.Cities {
		if c.ID == plaza {
			if c.AllOrders != 1 {
				t.Fatalf("the order finished this month, booked 45 days ago: %d", c.AllOrders)
			}
			return
		}
	}
	t.Fatal("the city is listed")
}
