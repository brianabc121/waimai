package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 4 (who may do and see what), the last part: the
// plaza, the market, jobs, news, addresses, locations, the website's leads,
// the mall's banners.

// openPlace is a city of its own with three stores, open to customers.
func openPlace(t *testing.T) (plazaPlace, *store) {
	t.Helper()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	return p, s
}

// B24-2: a group, or a message of it, is reported only by its members (one
// who left: what was said while they were in it), through any door.
func TestGroupReportedOnlyByItsMembers(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	communityRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	everyone := "all"
	gid, _, code := newGroup(t, s, owner, app.GroupIn{Speak: &everyone})
	ann, stranger := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	said := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "今天上新品"})
	var msg int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM chat_group_messages WHERE group_id=$1 AND seq=$2`, gid, said.Seq).Scan(&msg))
	wantCode(t, a.Report(ctx, app.Reporter{CustomerID: stranger}, app.ReportIn{Kind: "gmsg", ID: msg, Reason: "scam"}), "NOT_MEMBER")
	wantCode(t, a.Report(ctx, app.Reporter{CustomerID: stranger}, app.ReportIn{Kind: "group", ID: gid, Reason: "scam"}), "NOT_MEMBER")
	var cases int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM content_reports WHERE customer_id=$1`, stranger).Scan(&cases))
	if cases != 0 {
		t.Fatalf("an outsider's reports kept: %d", cases)
	}
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "gmsg", ID: msg, Reason: "spam"}))
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: ann}, app.ReportIn{Kind: "group", ID: gid, Reason: "spam"}))
}

// B24-3: overturning one mute leaves another still running.
func TestOverturnedMuteKeepsTheOthers(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	admin := adminActor(t)
	s := newStore(t, false)
	ann := eater(t, s)
	noErr(t, a.MuteCustomer(ctx, admin, ann, app.MuteIn{Days: 30, Rule: 2}))
	noErr(t, a.MuteCustomer(ctx, admin, ann, app.MuteIn{Days: 7, Rule: 3}))
	var short int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE customer_id=$1 AND kind='mute' AND days=7`, ann).Scan(&short))
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, short, app.AppealIn{Text: "这次是误会"}))
	noErr(t, a.DecideAppeal(ctx, admin, short, app.AppealDecision{Overturn: true}))
	var until *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT muted_until FROM community_profiles WHERE customer_id=$1`, ann).Scan(&until))
	if until == nil || until.Before(time.Now().Add(29*24*time.Hour)) {
		t.Fatalf("the 30 days' mute still runs: %v", until)
	}
	// overturning that one too: free to write
	var long int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE customer_id=$1 AND kind='mute' AND days=30`, ann).Scan(&long))
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, long, app.AppealIn{Text: "也是误会"}))
	noErr(t, a.DecideAppeal(ctx, admin, long, app.AppealDecision{Overturn: true}))
	noErr(t, a.DB.QueryRow(ctx, `SELECT muted_until FROM community_profiles WHERE customer_id=$1`, ann).Scan(&until))
	if until != nil {
		t.Fatalf("both overturned: %v", until)
	}
}

// B24-4: an account the platform stopped is not closed until the stop ends
// (the number would sign up again with none).
func TestStoppedAccountWaitsToClose(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	s := newStore(t, false)
	ann := eater(t, s)
	noErr(t, a.MuteCustomer(ctx, adminActor(t), ann, app.MuteIn{Days: 7, Rule: 2}))
	wantCode(t, a.CloseAccount(ctx, ann, "注销"), "ACCOUNT_STOPPED")
	bob := eater(t, s)
	_, err := a.DB.Exec(ctx, `UPDATE customers SET hire_off_until = now() + interval '3 days' WHERE id=$1`, bob)
	noErr(t, err)
	wantCode(t, a.CloseAccount(ctx, bob, "注销"), "ACCOUNT_STOPPED")
	_, err = a.DB.Exec(ctx, `UPDATE customers SET hire_off_until = now() - interval '1 minute' WHERE id=$1`, bob)
	noErr(t, err)
	noErr(t, a.CloseAccount(ctx, bob, "注销"))
}

// B24-5: closing an account takes down the news' comments and what was
// said in the stores' groups, and leaves the groups.
func TestClosedAccountLeavesNewsAndGroups(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	s := newStore(t, false)
	ann := eater(t, s)

	ed, _ := newsEditor(t, true)
	id, err := a.SaveNews(ctx, ed, 0, newsReport(t, ed, "local", newsCountry(), "注销测试新闻"))
	noErr(t, err)
	_, err = a.PublishNews(ctx, ed, id)
	noErr(t, err)
	c, err := a.AddNewsComment(ctx, ann, id, app.CommentIn{Body: "谢谢提醒 " + word("w"), Lang: "zh"})
	noErr(t, err)

	owner := userByLogin(t, s.ownerName)
	everyone := "all"
	gid, _, code := newGroup(t, s, owner, app.GroupIn{Speak: &everyone})
	joinGroup(t, ann, code)
	_, err = say(ann, gid, "大家好")
	noErr(t, err)

	noErr(t, a.CloseAccount(ctx, ann, "注销"))
	var status string
	var comments int
	noErr(t, a.DB.QueryRow(ctx, `SELECT c.status, n.comments FROM news_comments c JOIN news_articles n ON n.id = c.article_id WHERE c.id=$1`, c.ID).
		Scan(&status, &comments))
	if status != "deleted" || comments != 0 {
		t.Fatalf("the news' comment: %s, the news counts %d", status, comments)
	}
	var live int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE customer_id=$1 AND status NOT IN ('deleted', 'removed')`, ann).Scan(&live))
	if live != 0 {
		t.Fatalf("what they said in the group stays: %d", live)
	}
	var left *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT left_at FROM chat_group_members WHERE group_id=$1 AND customer_id=$2`, gid, ann).Scan(&left))
	if left == nil {
		t.Fatal("still in the group")
	}
}

// B24-9: one picture used again and again counts as the same picture.
func TestSamePictureUsedAgain(t *testing.T) {
	need(t)
	ctx := context.Background()
	_, s := openPlace(t)
	ann := eater(t, s)
	ph := upload(t, ann, marketPic(t))
	var lat, lng float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lat, lng FROM branches WHERE id=$1`, s.branchID).Scan(&lat, &lng))
	for i := range 3 {
		out, err := testApp.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: "同一张图 " + word("p"), Topic: "show",
			Photos: []app.PostPhoto{ph}, At: &app.LatLng{lat, lng}}, uniq("k"))
		noErr(t, err)
		if want := map[bool]string{true: "pending", false: "published"}[i == 2]; out.Status != want {
			t.Fatalf("post %d with the same picture: %s", i+1, out.Status)
		}
	}
}

// B24-11: no reply to one who blocked them, or whom they blocked.
func TestNoReplyAcrossABlock(t *testing.T) {
	need(t)
	ctx := context.Background()
	_, s := openPlace(t)
	post := storePost(t, s, "新品上架")
	bob, cara := eater(t, s), eater(t, s)
	c, err := testApp.AddComment(ctx, bob, post, app.CommentIn{Body: "看起来不错 " + word("c")})
	noErr(t, err)
	bobMe, err := testApp.CommunityOf(ctx, bob)
	noErr(t, err)
	noErr(t, testApp.Block(ctx, bob, mustHandle(t, cara), true))
	_, err = testApp.AddComment(ctx, cara, post, app.CommentIn{Body: "我也想买 " + word("r"), ReplyTo: c.ID})
	wantCode(t, err, "COMMENT_NOT_FOUND")
	noErr(t, testApp.Block(ctx, bob, mustHandle(t, cara), false))
	// and the other way
	noErr(t, testApp.Block(ctx, cara, bobMe.Handle, true))
	_, err = testApp.AddComment(ctx, cara, post, app.CommentIn{Body: "我也想买 " + word("r"), ReplyTo: c.ID})
	wantCode(t, err, "COMMENT_NOT_FOUND")
	noErr(t, testApp.Block(ctx, cara, bobMe.Handle, false))
	_, err = testApp.AddComment(ctx, cara, post, app.CommentIn{Body: "我也想买 " + word("r"), ReplyTo: c.ID})
	noErr(t, err)
}

func imOf(kind string, id int64) string { return fmt.Sprintf("%s_%d", kind, id) }

func mustHandle(t *testing.T, customerID int64) string {
	t.Helper()
	me, err := testApp.CommunityOf(context.Background(), customerID)
	noErr(t, err)
	return me.Handle
}

// B24-17: a city turned off is not read by its number, and a customer's
// post in it takes no comments.
func TestClosedCityNotReadByNumber(t *testing.T) {
	need(t)
	ctx := context.Background()
	p, s := openPlace(t)
	plaza := plazaOf(t, s)
	ann, bob := eater(t, s), eater(t, s)
	post, err := customerPost(t, ann, s, "这家店好吃")
	noErr(t, err)
	noErr(t, testApp.SavePlaza(ctx, adminActor(t), plaza, app.PlazaIn{Name: p.city, Open: "off"}))
	_, err = testApp.PlazaFeed(ctx, app.PostViewer{CustomerID: bob}, plaza, app.PlazaQuery{Tab: "new"})
	wantCode(t, err, "PLAZA_CLOSED")
	_, err = testApp.AddComment(ctx, bob, post.ID, app.CommentIn{Body: "同意 " + word("c")})
	wantCode(t, err, "PLAZA_CLOSED")
	// the platform still reads it
	_, err = testApp.PlazaFeed(ctx, app.PostViewer{Platform: true}, plaza, app.PlazaQuery{Tab: "new"})
	noErr(t, err)
}

// B24-21: a name the platform took down is not changed back the next minute.
func TestNameTakenDownWaits(t *testing.T) {
	need(t)
	ctx := context.Background()
	_, s := openPlace(t)
	ann, bob := eater(t, s), eater(t, s)
	_, err := testApp.SaveNickname(ctx, ann, "坏名字"+word("n"))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET name_at = now() - interval '8 days' WHERE customer_id=$1`, ann)
	noErr(t, err)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "person", Handle: mustHandle(t, ann), Reason: "harass"}))
	var caseID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM moderation_cases WHERE target_kind='person' AND target_id=$1 AND status='open'`, ann).Scan(&caseID))
	noErr(t, testApp.DecideCase(ctx, adminActor(t), caseID, app.DecideIn{Decision: "remove", Rule: 2}))
	_, err = testApp.SaveNickname(ctx, ann, "坏名字"+word("n"))
	wantCode(t, err, "NAME_TOO_SOON")
}

// B25-2: applying again after taking it back does not open a conversation
// the store blocked.
func TestReapplyAfterABlock(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	owner := hireOwner(t, s)
	job := postJob(t, s, waiterJob())
	cust := seeker(t)
	applied, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true, Note: "周末都可以"}, uniq("k"))
	noErr(t, err)
	noErr(t, testApp.BlockDeal(ctx, app.DealParty{BranchID: s.branchID, UserID: owner.ID}, applied.ThreadID, true))
	noErr(t, testApp.WithdrawApplication(ctx, cust, applied.ID))
	_, err = testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true, Note: "再试一次"}, uniq("k"))
	wantCode(t, err, "DEAL_BLOCKED")
	if mustApplication(t, applied.ID) != "withdrawn" {
		t.Fatal("the application came back")
	}
}

// B25-3: a listing that ran out comes back on sale only as a new one would.
func TestRenewedListingCheckedAsNew(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann := m.seller(t)
	a := m.list(t, ann, "微波炉")
	b := m.list(t, ann, "电风扇")
	_, err := testApp.DB.Exec(ctx, `UPDATE market_listings SET expires_at = now() - interval '1 minute' WHERE id = ANY($1)`, []int64{a.ID, b.ID})
	noErr(t, err)
	_, err = testApp.MarketSweep(ctx)
	noErr(t, err)
	if _, ph := listingState(t, b.ID); ph != "expired" {
		t.Fatalf("past its days: %s", ph)
	}
	noErr(t, testApp.MuteCustomer(ctx, adminActor(t), ann, app.MuteIn{Days: 1, Rule: 2}))
	wantCode(t, testApp.RenewListing(ctx, ann, b.ID), "MUTED")
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET muted_until = NULL WHERE customer_id=$1`, ann)
	noErr(t, err)
	// one on sale at once
	channelRules(t, func(r *app.ChannelRules) { r.ListingsLive = app.ChannelLevel{New: 1, Normal: 1, Limited: 1} })
	noErr(t, testApp.RenewListing(ctx, ann, a.ID))
	err = testApp.RenewListing(ctx, ann, b.ID)
	wantCode(t, err, "DAILY_LIMIT")
	if _, ph := listingState(t, b.ID); ph != "expired" {
		t.Fatalf("over the number on sale: %s", ph)
	}
}

// B25-4: blocked by two people, not by one person twice.
func TestBlockedRiskCountsPeople(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann := m.seller(t)
	sofa := m.list(t, ann, "布艺沙发")
	lamp := m.list(t, ann, "落地灯")
	bob, _ := customer(t)
	t1, err := testApp.StartListingDeal(ctx, bob, sofa.ID, app.DealIn{Body: "沙发还在吗"})
	noErr(t, err)
	t2, err := testApp.StartListingDeal(ctx, bob, lamp.ID, app.DealIn{Body: "灯还在吗"})
	noErr(t, err)
	_, err = testApp.SendDeal(ctx, app.DealParty{CustomerID: ann}, t1.ID, app.DealIn{Body: "在的"})
	noErr(t, err)
	noErr(t, testApp.BlockListingDeal(ctx, bob, t1.ID, true))
	noErr(t, testApp.BlockListingDeal(ctx, bob, t2.ID, true))
	risk := func() int {
		var n int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM moderation_cases WHERE customer_id=$1 AND 'risk' = ANY(sources)`, ann).Scan(&n))
		return n
	}
	if n := risk(); n != 0 {
		t.Fatalf("one buyer blocking twice: %d cases", n)
	}
	cara, _ := customer(t)
	t3, err := testApp.StartListingDeal(ctx, cara, sofa.ID, app.DealIn{Body: "沙发多少钱"})
	noErr(t, err)
	noErr(t, testApp.BlockListingDeal(ctx, cara, t3.ID, true))
	if n := risk(); n == 0 {
		t.Fatal("two buyers blocking: no case")
	}
}

// B25-10: half a year after a job the platform took down, the applications
// keep only that someone applied.
func TestTakenDownJobsCardsCleared(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	job := postJob(t, s, waiterJob())
	cust := seeker(t)
	applied, err := testApp.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true, Note: "周末都可以"}, uniq("k"))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE hire_posts SET status='removed', closed_at=NULL, gone_at = now() - interval '181 days' WHERE id=$1`, job.ID)
	noErr(t, err)
	_, err = testApp.HireSweep(ctx)
	noErr(t, err)
	var card, note string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT card::text, note FROM hire_applications WHERE id=$1`, applied.ID).Scan(&card, &note))
	if card != "{}" || note != "" {
		t.Fatalf("kept: %s %q", card, note)
	}
}

// B25-11: the very same picture in another listing of the day is the same
// thing listed again.
func TestListingSamePictureAgain(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	ann := m.seller(t)
	in := m.listingIn(t, ann, "实木书架")
	_, err := testApp.CreateListing(ctx, ann, in, uniq("k"))
	noErr(t, err)
	again := m.listingIn(t, ann, "置物架")
	again.Photos = in.Photos
	_, err = testApp.CreateListing(ctx, ann, again, uniq("k"))
	wantCode(t, err, "LISTING_REPEAT")
}

// B26-1: a news a reviewer marked to push keeps it when its writer saves
// it again; the writer cannot mark it.
func TestWriterSavesAMarkedNews(t *testing.T) {
	need(t)
	ctx := context.Background()
	writer, _ := newsEditor(t, false)
	in := newsReport(t, writer, "local", newsCountry(), "推送标记测试")
	id, err := testApp.SaveNews(ctx, writer, 0, in)
	noErr(t, err)
	in.Push = true
	_, err = testApp.SaveNews(ctx, writer, id, in)
	wantCode(t, err, "NEWS_REVIEWER_ONLY")
	_, err = testApp.DB.Exec(ctx, `UPDATE news_articles SET push=true WHERE id=$1`, id)
	noErr(t, err)
	in.Title = "推送标记测试（改）"
	_, err = testApp.SaveNews(ctx, writer, id, in)
	noErr(t, err)
	var push bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT push FROM news_articles WHERE id=$1`, id).Scan(&push))
	if !push {
		t.Fatal("the reviewer's mark went")
	}
}

// B26-2: a comment held because the news reads its comments first is the
// news' editors' to read, not the model's.
func TestNewsReviewedCommentsSkipTheModel(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	ed, _ := newsEditor(t, true)
	id, err := testApp.SaveNews(ctx, ed, 0, newsReport(t, ed, "local", newsCountry(), "先审评论测试"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, ed, id)
	noErr(t, err)
	noErr(t, testApp.SetNewsComments(ctx, ed, id, app.NewsCommentsIn{Mode: "review"}))
	s := newStore(t, false)
	c, err := testApp.AddNewsComment(ctx, eater(t, s), id, app.CommentIn{Body: "请问在哪里办 " + word("q"), Lang: "zh"})
	noErr(t, err)
	if c.Status != "pending" {
		t.Fatalf("held for the editors: %+v", c)
	}
	var jobs int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='community_review' AND payload->>'kind'='news_comment'
		AND (payload->>'id')::bigint=$1`, c.ID).Scan(&jobs))
	if jobs != 0 {
		t.Fatalf("sent to the model: %d", jobs)
	}
}

// B26-8: no answer to a news comment across a block.
func TestNewsNoReplyAcrossABlock(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	ed, _ := newsEditor(t, true)
	id, err := testApp.SaveNews(ctx, ed, 0, newsReport(t, ed, "local", newsCountry(), "拉黑回复测试"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, ed, id)
	noErr(t, err)
	s := newStore(t, false)
	bob, cara := eater(t, s), eater(t, s)
	c, err := testApp.AddNewsComment(ctx, bob, id, app.CommentIn{Body: "谢谢提醒 " + word("w"), Lang: "zh"})
	noErr(t, err)
	noErr(t, testApp.Block(ctx, bob, mustHandle(t, cara), true))
	_, err = testApp.AddNewsComment(ctx, cara, id, app.CommentIn{Body: "我也去 " + word("r"), Lang: "zh", ReplyTo: c.ID})
	wantCode(t, err, "COMMENT_NOT_FOUND")
	noErr(t, testApp.Block(ctx, bob, mustHandle(t, cara), false))
	_, err = testApp.AddNewsComment(ctx, cara, id, app.CommentIn{Body: "我也去 " + word("r"), Lang: "zh", ReplyTo: c.ID})
	noErr(t, err)
}

// B26-9: the byline's switch is not the account's: saving a name lets no
// one stopped elsewhere in, and switching a byline off does not stop one
// who also works at a store.
func TestNewsBylineIsNotTheAccount(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	_, u := newsEditor(t, false)
	list, err := testApp.NewsEditors(ctx)
	noErr(t, err)
	var e app.NewsEditor
	for _, x := range list {
		if x.UserID == u.ID {
			e = x
		}
	}
	in := app.NewsEditorIn{Name: e.Name + "改", Slug: e.Slug, Bio: "测试编辑"}
	// stopped elsewhere: a new name does not let them in again
	_, err = testApp.DB.Exec(ctx, `UPDATE users SET active=false WHERE id=$1`, u.ID)
	noErr(t, err)
	noErr(t, testApp.SaveNewsEditor(ctx, admin, u.ID, in))
	var active bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT active FROM users WHERE id=$1`, u.ID).Scan(&active))
	if active {
		t.Fatal("saving a name let a stopped account in")
	}
	// one who works at a store too: the byline goes off, the account stays
	_, err = testApp.DB.Exec(ctx, `UPDATE users SET active=true WHERE id=$1`, u.ID)
	noErr(t, err)
	s := newStore(t, false)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1, $2, 'cashier')`, u.ID, s.branchID)
	noErr(t, err)
	off := false
	in.Active = &off
	noErr(t, testApp.SaveNewsEditor(ctx, admin, u.ID, in))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT active FROM users WHERE id=$1`, u.ID).Scan(&active))
	if !active {
		t.Fatal("the byline stopped the store account")
	}
}

// B27-5: a deleted address's photo of the door goes, and no store opens it.
func TestDeletedAddressDropsItsDoorPhoto(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newStore(t, false)
	cust, phone := customer(t)
	lat, lng := 14.5547, 121.0244
	ad, err := testApp.SaveAddress(ctx, cust, 0, app.AddressInput{ContactName: "Ann", Phone: phone, PlaceName: uniq("Tower"),
		PlaceAddress: "Ayala Ave, Makati", Lat: &lat, Lng: &lng, Unit: "1803"})
	noErr(t, err)
	_, err = testApp.SaveAddressPhoto(ctx, cust, ad.ID, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET address_id=$2 WHERE id=$1`, o.ID, ad.ID)
	noErr(t, err)
	_, err = testApp.OrderAddressPhoto(ctx, o.ID)
	noErr(t, err)
	noErr(t, testApp.DeleteAddress(ctx, cust, ad.ID))
	_, err = testApp.OrderAddressPhoto(ctx, o.ID)
	wantCode(t, err, "NOT_FOUND")
	var n int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_address_photos WHERE address_id=$1`, ad.ID).Scan(&n))
	if n != 0 {
		t.Fatal("the photo is kept")
	}
}

// B27-8: a location a customer sent one store is not another store's to
// open, nor to send to another store.
func TestLocationOnlyForItsStore(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	s, other := newStore(t, false), newStore(t, false)
	for _, b := range []int64{s.branchID, other.branchID} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=14.5547, lng=121.0244 WHERE id=$1`, b)
		noErr(t, err)
	}
	cust, _ := customer(t)
	cIM := imOf("c", cust)
	id, err := a.AddChatLocation(ctx, cust, s.slug, app.ChatLocation{Lat: 14.5560, Lng: 121.0230, Name: "Greenbelt 5", Note: "门口等"})
	noErr(t, err)
	card := []app.CardRef{{K: "loc", ID: id}}
	// talking with both stores
	chatText(t, cIM, imOf("b", s.branchID), "在吗", "")
	chatText(t, cIM, imOf("b", other.branchID), "在吗", "")
	_, err = chatCards(t, cIM, imOf("b", other.branchID), card, "")
	wantCode(t, err, "CARD_NOT_HERE")
	_, err = chatCards(t, cIM, imOf("b", s.branchID), card, "")
	noErr(t, err)
	vs, err := a.CardViews(ctx, app.CardViewer{Kind: "store", BranchID: other.branchID}, card, "zh")
	noErr(t, err)
	if vs[0].Loc != nil || vs[0].State == "ok" {
		t.Fatalf("another store the customer talks to opens it: %+v", vs[0])
	}
	vs, err = a.CardViews(ctx, app.CardViewer{Kind: "store", BranchID: s.branchID}, card, "zh")
	noErr(t, err)
	if vs[0].State != "ok" || vs[0].Loc == nil {
		t.Fatalf("its store: %+v", vs[0])
	}
}

// B28b-11: a banner's link to a page of this site has no backslash, which
// browsers read as a slash to another site.
func TestBannerLinkStaysOnSite(t *testing.T) {
	need(t)
	ctx := context.Background()
	title := "B" + wordOf("t", 5)
	t.Cleanup(func() { _, _ = testApp.DB.Exec(context.Background(), `DELETE FROM mall_banners WHERE title=$1`, title) })
	for _, link := range []string{`/\evil.example/path`, `/\\evil.example`, "/menu\\x", "/a\tb"} {
		_, err := testApp.AdminSaveBanner(ctx, adminActor(t), 0, app.MallBannerInput{Title: title, LinkURL: link})
		wantCode(t, err, "VALIDATION")
	}
}
