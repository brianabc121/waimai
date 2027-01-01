package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Store posts and the community under them (docs/FEED_PLAZA_DESIGN.md,
// first part): the store writes, customers like and comment, the store
// answers and folds, and the platform's checks, cases and decisions.

// communityRules sets the community's numbers for a test and puts the
// defaults back after it.
func communityRules(t *testing.T, mod func(*app.CommunityRules)) {
	t.Helper()
	ctx := context.Background()
	admin := adminActor(t)
	r, err := testApp.CommunityRulesOf(ctx)
	noErr(t, err)
	// the tests read the numbers they set; nothing waits for a model unless asked
	r.CommentGapSecs, r.SamplePct, r.AIOn = 0, 0, false
	if mod != nil {
		mod(&r)
	}
	_, err = testApp.SaveCommunityRules(ctx, admin, r)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveCommunityRules(context.Background(), admin, defaultRules())
		noErr(t, err)
	})
}

func defaultRules() app.CommunityRules {
	return app.CommunityRules{AIOn: true, AIModel: "claude-haiku-5-5", AIWriteModel: "claude-haiku-5-5", AIWriteDay: 30, SamplePct: 10, FoldScore: 3, NewHeld: 3, AgeMin: 16,
		New: app.CommunityLevel{Posts: 2, Comments: 10, Likes: 100}, Normal: app.CommunityLevel{Posts: 5, Comments: 50, Likes: 300},
		Limited: app.CommunityLevel{Posts: 1, Comments: 5, Likes: 100}, NewDays: 7, NewWrites: 3, LimitedDays: 30,
		PostGapMinutes: 5, CommentGapSecs: 10, CommentsPerPost: 10, LikesPerMinute: 30, BrandPostsDay: 10, BrandRepliesMinute: 10,
		ReportAbuseCount: 10, ReportAbusePct: 90, ReportLowWeight: 0.2, AppealDays: 14,
		PlazaOpenStores: 3, SlowPostMinutes: 30, SlowCommentSecs: 60, SameCount: 3, PlazaDayHour: 10, StoreHeldDays: 30}
}

// eater is a customer who had an order at the store and took the rules:
// someone who may write (Q2).
func eater(t *testing.T, s *store) int64 {
	t.Helper()
	id, phone := customer(t)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
	noErr(t, err)
	finishPickup(t, o, s.staff)
	_, err = testApp.JoinCommunity(context.Background(), id, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	return id
}

// word is a word for the list no other test has: letters only, so that
// it never reads as a phone number. The letters a–j can spell "ecig", a
// thing the market does not let anyone sell (market.go): such a word is
// passed over, or a listing named with it is turned down (TestMarketChecks
// failed so on CI, 2026-12-14).
// wordOf is a fresh word cut to n letters (a word can be shorter).
func wordOf(prefix string, n int) string {
	return (word(prefix) + strings.Repeat("z", n))[:n]
}

func word(prefix string) string {
	for {
		n := seq.Add(1) + time.Now().UnixNano()%1e6
		var b strings.Builder
		b.WriteString(prefix)
		for ; n > 0; n /= 10 {
			b.WriteByte(byte('a' + n%10))
		}
		if !strings.Contains(b.String(), "ecig") {
			return b.String()
		}
	}
}

func storePost(t *testing.T, s *store, body string) int64 {
	t.Helper()
	out, err := testApp.CreatePosts(context.Background(), s.branchID, 0, app.PostIn{Body: body}, uniq("k"))
	noErr(t, err)
	return out.IDs[0]
}

func postStatus(t *testing.T, kind string, id int64) string {
	t.Helper()
	table := map[string]string{"post": "posts", "comment": "post_comments"}[kind]
	var st string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status FROM `+table+` WHERE id=$1`, id).Scan(&st))
	return st
}

func lastMessage(t *testing.T, customerID int64) (key, link string) {
	t.Helper()
	err := testApp.DB.QueryRow(context.Background(), `SELECT msg_key, link FROM customer_messages WHERE customer_id=$1 AND kind='community'
		ORDER BY id DESC LIMIT 1`, customerID).Scan(&key, &link)
	if err != nil {
		return "", ""
	}
	return key, link
}

// A store writes a post with pictures and a product card; it shows on the
// store page's tab; it can wait for its time, be pinned, changed and taken down.
func TestStorePosts(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	pic, err := a.AddImage(ctx, app.UploadActor{Type: "staff"}, s.branchID, tinyJPEG)
	noErr(t, err)

	sf, err := a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Feed.Count != 0 {
		t.Fatalf("no posts yet: %+v", sf.Feed)
	}
	key := uniq("k")
	in := app.PostIn{Template: "new", Body: "新品上架：手打柠檬茶，门店电话 0917 123 4567",
		Media: []app.PostMedia{{T: "image", URL: pic, W: 800, H: 600}}, Cards: []app.CardRef{{K: "item", ID: s.tea}}}
	out, err := a.CreatePosts(ctx, s.branchID, 0, in, key)
	noErr(t, err)
	again, err := a.CreatePosts(ctx, s.branchID, 0, in, key)
	noErr(t, err)
	if len(out.IDs) != 1 || again.IDs[0] != out.IDs[0] {
		t.Fatalf("the same key writes once: %v %v", out.IDs, again.IDs)
	}
	first := out.IDs[0]

	// what customers see
	feed, err := a.StoreFeed(ctx, s.slug, 0, app.PostViewer{Lang: "zh"}, 0)
	noErr(t, err)
	if len(feed.Posts) != 1 || feed.Posts[0].Body != in.Body || len(feed.Posts[0].Media) != 1 || len(feed.Posts[0].Cards) != 1 ||
		feed.Posts[0].Cards[0].Name != "tea" || feed.Posts[0].Author.Kind != "brand" || feed.Brand == nil {
		t.Fatalf("feed: %+v", feed)
	}
	sf, err = a.Storefront(ctx, s.slug)
	noErr(t, err)
	if sf.Feed.Count != 1 || sf.Feed.Latest == nil {
		t.Fatalf("the tab shows: %+v", sf.Feed)
	}

	// a store may give its phone, never a link or a WeChat
	_, err = a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "加微信 abc12345 领券"}, uniq("k"))
	wantCode(t, err, "CONTACT_FOUND")
	_, err = a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "详情见 www.example.com"}, uniq("k"))
	wantCode(t, err, "CONTACT_FOUND")
	// pictures are the store's own uploads
	_, err = a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "x", Media: []app.PostMedia{{T: "image", URL: "/api/v1/images/" + strings.Repeat("a", 24)}}}, uniq("k"))
	wantCode(t, err, "VALIDATION")
	// a card of something not on sale
	_, err = a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "x", Cards: []app.CardRef{{K: "item", ID: 999999999}}}, uniq("k"))
	wantCode(t, err, "CARD_NOT_HERE")

	// one waiting for tomorrow, pinned: not on the page until its time
	at := time.Now().Add(24 * time.Hour)
	later, err := a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "明天休息一天", Template: "closed", PublishAt: &at, Pin: true}, uniq("k"))
	noErr(t, err)
	feed, err = a.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	if len(feed.Posts) != 1 {
		t.Fatalf("the waiting post is not out: %d", len(feed.Posts))
	}
	_, err = a.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '1 minute' WHERE id=$1`, later.IDs[0])
	noErr(t, err)
	n, err := a.PublishDuePosts(ctx)
	noErr(t, err)
	if n < 1 || postStatus(t, "post", later.IDs[0]) != "published" {
		t.Fatalf("published %d, status %s", n, postStatus(t, "post", later.IDs[0]))
	}
	feed, err = a.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	if len(feed.Posts) != 2 || feed.Posts[0].ID != later.IDs[0] || !feed.Posts[0].Pinned {
		t.Fatalf("the pinned one first: %+v", feed.Posts)
	}
	// pinning another replaces it
	noErr(t, a.PinPost(ctx, s.branchID, first, true))
	feed, err = a.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	if feed.Posts[0].ID != first || feed.Posts[1].Pinned {
		t.Fatalf("one pinned at a time: %+v", feed.Posts)
	}

	// changed, then taken down
	in.Body = "新品上架：手打柠檬茶（改）"
	noErr(t, a.EditPost(ctx, s.branchID, first, in))
	p, err := a.PostDetail(ctx, app.PostViewer{}, first)
	noErr(t, err)
	if p.Body != in.Body || !p.Edited {
		t.Fatalf("edited: %+v", p)
	}
	noErr(t, a.DeletePost(ctx, s.branchID, first))
	_, err = a.PostDetail(ctx, app.PostViewer{}, first)
	wantCode(t, err, "POST_NOT_FOUND")
	wantCode(t, a.DeletePost(ctx, s.branchID, first), "POST_NOT_FOUND")
	other := newStore(t, false)
	wantCode(t, a.DeletePost(ctx, other.branchID, later.IDs[0]), "POST_NOT_FOUND")

	// the store's own list, with the week
	list, err := a.StorePosts(ctx, s.branchID, 0, nil, "all", 0)
	noErr(t, err)
	if len(list.Posts) != 1 || list.Week.Posts != 1 {
		t.Fatalf("store list: %d posts, week %+v", len(list.Posts), list.Week)
	}

	// ten a day for a brand
	communityRules(t, func(r *app.CommunityRules) { r.BrandPostsDay = 3 })
	_, err = a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "第三条"}, uniq("k"))
	noErr(t, err)
	_, err = a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "第四条"}, uniq("k"))
	wantCode(t, err, "DAILY_LIMIT")
}

// Customers who took the rules write; one who has had no order waits for
// the platform with their first few; the pace and the word list apply; a
// store answers and folds, and cannot delete.
func TestPostComments(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.New.Comments = 3 })
	post := storePost(t, s, "今天特价")

	// the gate (§8.1)
	stranger, _ := customer(t)
	_, err := a.AddComment(ctx, stranger, post, app.CommentIn{Body: "好吃吗"})
	wantCode(t, err, "COMMUNITY_GATE")
	_, err = a.JoinCommunity(ctx, stranger, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	first, err := a.AddComment(ctx, stranger, post, app.CommentIn{Body: "好吃吗"})
	noErr(t, err)
	if first.Status != "pending" {
		t.Fatalf("no order needed; a customer who has had none waits for the platform first: %+v", first)
	}
	noErr(t, a.DeleteMyComment(ctx, stranger, first.ID))
	me, err := a.CommunityOf(ctx, stranger)
	noErr(t, err)
	if !strings.HasPrefix(me.Nickname, "食客 ") || me.HasOrder || me.Handle == "" {
		t.Fatalf("a name that is not the phone: %+v", me)
	}
	// liking needs no order
	likes, err := a.LikePost(ctx, stranger, post, true)
	noErr(t, err)
	if likes != 1 {
		t.Fatalf("likes = %d", likes)
	}
	likes, err = a.LikePost(ctx, stranger, post, true)
	noErr(t, err)
	if likes != 1 {
		t.Fatalf("one like each: %d", likes)
	}

	ann := eater(t, s)
	c1, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: "柠檬茶很好喝"})
	noErr(t, err)
	if c1.Status != "published" {
		t.Fatalf("out straight away: %+v", c1)
	}
	// the store's dot
	n, err := a.StorePostBadge(ctx, s.branchID)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("new comments = %d", n)
	}
	noErr(t, a.SeenStoreComments(ctx, s.branchID))
	if n, _ := a.StorePostBadge(ctx, s.branchID); n != 0 {
		t.Fatalf("seen: %d", n)
	}

	// contacts and words
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: "加我 0917 555 1234"})
	wantCode(t, err, "CONTACT_FOUND")
	admin := adminActor(t)
	block, watch, rude := word("禁词"), word("可疑词"), word("难听词")
	for w, k := range map[string]string{block: "block", watch: "watch", rude: "rude"} {
		_, err := a.AddCommunityWords(ctx, admin, app.WordIn{Words: w, Kind: k, Rule: 2})
		noErr(t, err)
	}
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: "这家 " + block})
	wantCode(t, err, "WORDS_BLOCKED")
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: "老板 " + rude})
	wantCode(t, err, "KINDNESS")
	held, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: "老板 " + rude, Anyway: true})
	noErr(t, err)
	if held.Status != "pending" {
		t.Fatalf("sent anyway, it waits for the platform: %+v", held)
	}
	w2, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: "听说 " + watch})
	noErr(t, err)
	if w2.Status != "pending" {
		t.Fatalf("a word to watch holds it: %+v", w2)
	}
	// the writer sees theirs waiting; others do not
	p, err := a.PostDetail(ctx, app.PostViewer{CustomerID: ann}, post)
	noErr(t, err)
	if len(p.Shown) != 3 || p.Comments != 1 {
		t.Fatalf("the writer sees 3, the count is 1: %d %d", len(p.Shown), p.Comments)
	}
	p, err = a.PostDetail(ctx, app.PostViewer{CustomerID: stranger}, post)
	noErr(t, err)
	if len(p.Shown) != 1 {
		t.Fatalf("others see 1: %d", len(p.Shown))
	}
	// three a day for a new customer (as set above)
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: "再来一杯"})
	wantCode(t, err, "DAILY_LIMIT")

	// the store answers as the brand; the customer is told
	r, err := a.StoreComment(ctx, s.branchID, 0, post, app.CommentIn{Body: "谢谢喜欢，欢迎再来", ReplyTo: c1.ID})
	noErr(t, err)
	p, err = a.PostDetail(ctx, app.PostViewer{CustomerID: stranger}, post)
	noErr(t, err)
	if len(p.Shown) != 2 || p.Shown[1].Author.Kind != "brand" || p.Shown[1].ReplyTo == "" || p.Shown[1].ParentID != c1.ID {
		t.Fatalf("the answer: %+v", p.Shown)
	}
	if k, link := lastMessage(t, ann); k != "community.reply" || link != fmt.Sprintf("/p/%d", post) {
		t.Fatalf("told: %q %q", k, link)
	}
	_ = r

	// folded by the store: hidden behind a line, still there
	noErr(t, a.FoldComment(ctx, s.branchID, c1.ID, true))
	p, err = a.PostDetail(ctx, app.PostViewer{CustomerID: stranger}, post)
	noErr(t, err)
	if p.Folded != 1 {
		t.Fatalf("folded = %d", p.Folded)
	}
	sc, err := a.StorePostComments(ctx, s.branchID, post)
	noErr(t, err)
	found := false
	for _, c := range sc {
		found = found || c.ID == c1.ID && c.Folded
	}
	if !found {
		t.Fatalf("the store sees the folded one: %+v", sc)
	}
	other := newStore(t, false)
	wantCode(t, a.FoldComment(ctx, other.branchID, c1.ID, false), "COMMENT_NOT_FOUND")
	noErr(t, a.FoldComment(ctx, s.branchID, c1.ID, false))

	// the writer deletes their own
	noErr(t, a.DeleteMyComment(ctx, ann, c1.ID))
	wantCode(t, a.DeleteMyComment(ctx, stranger, w2.ID), "COMMENT_NOT_FOUND")
}

// The pace: a gap between comments, a cap under one post.
func TestCommentPace(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.CommentGapSecs = 60 })
	post := storePost(t, s, "活动预告")
	ann := eater(t, s)
	_, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: "第一条"})
	noErr(t, err)
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: "第二条"})
	wantCode(t, err, "TOO_SOON")

	communityRules(t, func(r *app.CommunityRules) { r.CommentsPerPost = 2 })
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: "第二条"})
	noErr(t, err)
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: "第三条"})
	wantCode(t, err, "DAILY_LIMIT")
}

// The model reads what customers write first (§11.2): a pass goes out, a
// violation waits for a person; a store's post goes out and is read after.
func TestCommunityReview(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	post := storePost(t, s, "违规测试 的商家动态")
	ann := eater(t, s)
	ok, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: "很好吃"})
	noErr(t, err)
	bad, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: "违规测试"})
	noErr(t, err)
	if ok.Status != "checking" || bad.Status != "checking" {
		t.Fatalf("waiting for the model: %+v %+v", ok, bad)
	}
	noErr(t, a.RunJobs(ctx))
	if postStatus(t, "comment", ok.ID) != "published" || postStatus(t, "comment", bad.ID) != "pending" {
		t.Fatalf("after the model: %s %s", postStatus(t, "comment", ok.ID), postStatus(t, "comment", bad.ID))
	}
	var verdict string
	var priority int
	noErr(t, a.DB.QueryRow(ctx, `SELECT ai_verdict, priority FROM moderation_cases WHERE target_kind='comment' AND target_id=$1 AND status='open'`,
		bad.ID).Scan(&verdict, &priority))
	if verdict != "violation" || priority != 1 {
		t.Fatalf("case: %s %d", verdict, priority)
	}
	// the store's post stays out; the model puts it in the queue
	if postStatus(t, "post", post) != "published" {
		t.Fatal("the model does not take down what is out")
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT ai_verdict FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`,
		post).Scan(&verdict))
	if verdict != "violation" {
		t.Fatalf("post case: %s", verdict)
	}

	// the platform keeps the comment: it goes out
	cases, _, _, err := a.ModQueue(ctx, app.ModQueueFilter{})
	noErr(t, err)
	var caseID int64
	for _, c := range cases {
		if c.Kind == "comment" && c.TargetID == bad.ID {
			caseID = c.ID
		}
	}
	if caseID == 0 {
		t.Fatal("the case is in the queue")
	}
	noErr(t, a.DecideCase(ctx, adminActor(t), caseID, app.DecideIn{Decision: "keep"}))
	if postStatus(t, "comment", bad.ID) != "published" {
		t.Fatal("kept: out")
	}
	wantCode(t, a.DecideCase(ctx, adminActor(t), caseID, app.DecideIn{Decision: "keep"}), "CASE_CLOSED")
}

// Reports fold at three points, or at once for the severe reasons; the
// platform removes, the writer is told why and appeals once; the reporters
// learn the outcome (§11.3–§11.5).
func TestReportsAndAppeals(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	admin := adminActor(t)
	post := storePost(t, s, "周末满减")
	ann := eater(t, s)
	c, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: "这家老板人品不行"})
	noErr(t, err)

	r1, r2 := eater(t, s), eater(t, s)
	r3, _ := customer(t) // no order: half a point
	wantCode(t, a.Report(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "comment", ID: c.ID, Reason: "harass"}), "VALIDATION")
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: r1}, app.ReportIn{Kind: "comment", ID: c.ID, Reason: "harass"}))
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: r1}, app.ReportIn{Kind: "comment", ID: c.ID, Reason: "harass"})) // once counts
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: r3}, app.ReportIn{Kind: "comment", ID: c.ID, Reason: "harass"}))
	if postStatus(t, "comment", c.ID) != "published" {
		t.Fatal("1.5 points: still out")
	}
	// the store reports under its own post: a point
	noErr(t, a.Report(ctx, app.Reporter{BranchID: s.branchID}, app.ReportIn{Kind: "comment", ID: c.ID, Reason: "harass", Note: "骂人"}))
	if postStatus(t, "comment", c.ID) != "published" {
		t.Fatal("2.5 points: still out")
	}
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: r2}, app.ReportIn{Kind: "comment", ID: c.ID, Reason: "harass"}))
	if postStatus(t, "comment", c.ID) != "folded" {
		t.Fatalf("3.5 points: folded, got %s", postStatus(t, "comment", c.ID))
	}
	p, err := a.PostDetail(ctx, app.PostViewer{CustomerID: ann}, post)
	noErr(t, err)
	if len(p.Shown) != 1 || p.Shown[0].Status != "folded" || p.Comments != 0 {
		t.Fatalf("the writer sees it waiting: %+v", p.Shown)
	}

	var caseID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='comment' AND target_id=$1 AND status='open'`, c.ID).Scan(&caseID))
	d, err := a.ModCaseDetail(ctx, caseID)
	noErr(t, err)
	if d.Priority != 1 || d.Reports != 4 || d.ReportScore != 3.5 || len(d.ReportList) != 4 || d.Content.Body != "这家老板人品不行" || d.Person == nil {
		t.Fatalf("case: %+v", d.ModCase)
	}
	wantCode(t, a.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove"}), "VALIDATION")
	noErr(t, a.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 2, MuteDays: 7}))
	if postStatus(t, "comment", c.ID) != "removed" {
		t.Fatal("removed")
	}
	me, err := a.CommunityOf(ctx, ann)
	noErr(t, err)
	if me.Muted == nil || me.Level != "limited" {
		t.Fatalf("muted a week, limited: %+v", me)
	}
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: "我错了"})
	wantCode(t, err, "MUTED")
	if k, _ := lastMessage(t, r1); k != "community.report_removed" {
		t.Fatalf("the reporter is told: %q", k)
	}
	acts, err := a.MyCommunityActions(ctx, ann)
	noErr(t, err)
	if len(acts) != 2 || acts[1].Kind != "remove" || acts[1].Rule != 2 || acts[1].Excerpt == "" || acts[1].AppealUntil == nil || acts[0].Kind != "mute" {
		t.Fatalf("actions: %+v", acts)
	}

	// one appeal each; overturned, it is back and no longer counts
	other, _ := customer(t)
	wantCode(t, a.Appeal(ctx, app.Reporter{CustomerID: other}, acts[1].ID, app.AppealIn{Text: "x"}), "NOT_FOUND")
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, acts[1].ID, app.AppealIn{Text: "我说的是真实经历"}))
	wantCode(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, acts[1].ID, app.AppealIn{Text: "再说一次"}), "APPEALED")
	open, err := a.Appeals(ctx, "open")
	noErr(t, err)
	if len(open) == 0 {
		t.Fatal("the appeal is listed")
	}
	noErr(t, a.DecideAppeal(ctx, admin, acts[1].ID, app.AppealDecision{Overturn: true, Note: "属于真实评价"}))
	if postStatus(t, "comment", c.ID) != "published" {
		t.Fatal("overturned: back")
	}
	if k, _ := lastMessage(t, ann); k != "community.appeal_overturned" {
		t.Fatalf("told: %q", k)
	}
	wantCode(t, a.DecideAppeal(ctx, admin, acts[1].ID, app.AppealDecision{}), "NO_APPEAL")
	// the mute is its own decision, lifted by hand
	noErr(t, a.UnmuteCustomer(ctx, admin, ann))
	_, err = a.AddComment(ctx, ann, post, app.CommentIn{Body: "谢谢平台"})
	noErr(t, err)

	// a severe reason folds at once
	c2, err := a.AddComment(ctx, r1, post, app.CommentIn{Body: "某些内容"})
	noErr(t, err)
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: r3}, app.ReportIn{Kind: "comment", ID: c2.ID, Reason: "minor"}))
	if postStatus(t, "comment", c2.ID) != "folded" {
		t.Fatal("severe: folded at once")
	}
}

// Cleaning up a person takes down what they wrote lately, with one notice.
func TestCommunityCleanupAndScan(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	admin := adminActor(t)
	post := storePost(t, s, "新品")
	ann := eater(t, s)
	var ids []int64
	for i := range 3 {
		c, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: fmt.Sprintf("刷屏 %d", i)})
		noErr(t, err)
		ids = append(ids, c.ID)
	}
	n, err := a.CleanupCustomer(ctx, admin, ann, app.CleanupIn{Days: 1, Rule: 5})
	noErr(t, err)
	if n != 3 || postStatus(t, "comment", ids[2]) != "removed" {
		t.Fatalf("cleaned %d", n)
	}
	if k, _ := lastMessage(t, ann); k != "community.cleanup" {
		t.Fatalf("one notice: %q", k)
	}
	people, err := a.CommunityPeople(ctx, "", "struck")
	noErr(t, err)
	found := false
	for _, p := range people {
		found = found || p.CustomerID == ann
	}
	if !found {
		t.Fatal("listed among the struck")
	}

	// a word added later finds what is out already
	bob := eater(t, s)
	w := word("新禁词")
	c, err := a.AddComment(ctx, bob, post, app.CommentIn{Body: "说了 " + w})
	noErr(t, err)
	_, err = a.AddCommunityWords(ctx, admin, app.WordIn{Words: w, Kind: "block", Rule: 1})
	noErr(t, err)
	found2, err := a.ScanWords(ctx, admin, nil)
	noErr(t, err)
	var src []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT sources FROM moderation_cases WHERE target_kind='comment' AND target_id=$1 AND status='open'`, c.ID).Scan(&src))
	if found2 < 1 || len(src) != 1 || src[0] != "rescan" {
		t.Fatalf("found %d, sources %v", found2, src)
	}
}

// A store's removed post is told to the store, which may appeal.
func TestStorePostRemoved(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	admin := adminActor(t)
	post := storePost(t, s, "代购护照办理")
	cust := eater(t, s)
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: cust}, app.ReportIn{Kind: "post", ID: post, Reason: "scam"}))
	var caseID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post).Scan(&caseID))
	noErr(t, a.DecideCase(ctx, admin, caseID, app.DecideIn{Decision: "remove", Rule: 6}))
	if postStatus(t, "post", post) != "removed" {
		t.Fatal("removed")
	}
	var notes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='community_store_note' AND payload->>'branch_id' = $1`, fmt.Sprint(s.branchID)).Scan(&notes))
	if notes != 1 {
		t.Fatalf("the store is told: %d", notes)
	}
	list, err := a.StorePosts(ctx, s.branchID, 0, nil, "removed", 0)
	noErr(t, err)
	if len(list.Posts) != 1 || list.Posts[0].Action == nil || list.Posts[0].Action.Rule != 6 || list.Posts[0].Action.Until == nil {
		t.Fatalf("the store's list shows why: %+v", list.Posts)
	}
	noErr(t, a.Appeal(ctx, app.Reporter{BranchID: s.branchID}, list.Posts[0].Action.ID, app.AppealIn{Text: "这是我们店的服务"}))
	noErr(t, a.DecideAppeal(ctx, admin, list.Posts[0].Action.ID, app.AppealDecision{}))
	if postStatus(t, "post", post) != "removed" {
		t.Fatal("upheld: still removed")
	}
}
