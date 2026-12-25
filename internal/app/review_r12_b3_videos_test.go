package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review d70f746, batch 3 (permissions and privacy): videos.

// storeVideo sends a store's video as made and answers it, ready.
func storeVideo(t *testing.T, s *store, name string) *app.VideoView {
	t.Helper()
	ctx, by := context.Background(), sender(t, s)
	in := vidIn("local", 1<<20, 3, 1)
	in.Source.Name = name
	v, err := testApp.BeginStoreVideo(ctx, by, in)
	noErr(t, err)
	sendPieces(t, by, v.ID, vidClip(t, 3))
	_, err = testApp.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, testApp.RunJobs(ctx))
	return theVideo(t, by, v.ID)
}

// B49-1: a video not out yet is watched by who sent it, its store's people
// who write posts, and the platform; out in a post by anybody; taken down by
// the platform alone.
func TestReviewR12B3WhoWatchesAVideo(t *testing.T) {
	useMem(t)
	s, other := newStore(t, false), newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	v := storeVideo(t, s, "a.mov")
	token := strings.TrimPrefix(v.URL, "/api/v1/videos/")
	owner, stranger := userByLogin(t, s.ownerName), userByLogin(t, other.ownerName)
	ann := eater(t, s)
	who := []struct {
		name string
		v    app.FileViewer
	}{{"nobody signed in", app.FileViewer{}}, {"a customer", app.FileViewer{CustomerID: ann}}, {"another store", app.FileViewer{Staff: stranger}},
		{"its store", app.FileViewer{Staff: owner}}, {"the platform", app.FileViewer{Platform: true}}}
	see := func(step string, want ...bool) {
		t.Helper()
		for i, x := range who {
			_, err := a.VideoLocation(ctx, token, "", x.v)
			if want[i] && err != nil {
				t.Fatalf("%s: %s does not see it: %v", step, x.name, err)
			}
			if !want[i] {
				wantCode(t, err, "VIDEO_NOT_FOUND")
			}
		}
	}
	see("in no post yet", false, false, false, true, true)
	post := videoPost(t, s, "新菜", v.ID, nil)
	see("out", true, true, true, true, true)
	noErr(t, a.DecideCase(ctx, adminActor(t), openCase(t, post), app.DecideIn{Decision: "remove", Rule: 1}))
	see("taken down", false, false, false, false, true)
}

// openCase has the platform open a post's case.
func openCase(t *testing.T, post int64) int64 {
	t.Helper()
	id, err := testApp.OpenPostCase(context.Background(), adminActor(t), app.OpenCaseIn{Link: "/p/" + itoa(post), Note: "有人来说"})
	noErr(t, err)
	return id
}

// B49-4: a video the platform took down is not posted again, by the store
// or by a customer; an appeal won puts its post out again.
func TestReviewR12B3TakenDownNotPostedAgain(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	videoRules(t, func(r *app.VideoRules) { r.HeldFirst, r.PersonCount = 0, 20 })
	ann, s, plaza := watcher(t)
	media := func(id int64) []app.PostMedia { return []app.PostMedia{{T: "video", Video: id, W: 1280, H: 720}} }

	v := storeVideo(t, s, "a.mov")
	post := videoPost(t, s, "第一条", v.ID, nil)
	plain := storePost(t, s, "没有视频的")
	noErr(t, a.DecideCase(ctx, adminActor(t), openCase(t, post), app.DecideIn{Decision: "remove", Rule: 1}))
	_, err := a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "再发一次", Media: media(v.ID)}, uniq("k"))
	wantCode(t, err, "VIDEO_TAKEN_DOWN")
	wantCode(t, a.EditPost(ctx, s.branchID, plain, app.PostIn{Body: "换成那条视频", Media: media(v.ID)}), "VIDEO_TAKEN_DOWN")
	// another of theirs goes out
	videoPost(t, s, "另一条", storeVideo(t, s, "b.mov").ID, nil)

	av := peopleVideo(t, ann, plaza, "c.mov", true)
	noErr(t, a.RunJobs(ctx))
	p, err := peoplePost(t, ann, s, "我拍的", av)
	noErr(t, err)
	noErr(t, a.DecideCase(ctx, adminActor(t), openCase(t, p.ID), app.DecideIn{Decision: "remove", Rule: 1}))
	tamper(t, `UPDATE community_profiles SET struck_at = NULL WHERE customer_id=$1`, ann)
	_, err = peoplePost(t, ann, s, "再发一次", av)
	wantCode(t, err, "VIDEO_TAKEN_DOWN")
	var act int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM moderation_actions WHERE customer_id=$1 AND kind='remove' ORDER BY id DESC LIMIT 1`, ann).Scan(&act))
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, act, app.AppealIn{Text: "是我自己拍的"}))
	noErr(t, a.DecideAppeal(ctx, adminActor(t), act, app.AppealDecision{Overturn: true}))
	if st := postStatus(t, "post", p.ID); st != "published" {
		t.Fatalf("the appeal won: the post is %s", st)
	}
}

// B49-15: a store stopped from sending videos does not post one it sent
// before the stop; a post that holds one is mended all the same.
func TestReviewR12B3StoppedStorePostsNoVideo(t *testing.T) {
	useMem(t)
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	v, w := storeVideo(t, s, "a.mov"), storeVideo(t, s, "b.mov")
	media := func(id int64) []app.PostMedia { return []app.PostMedia{{T: "video", Video: id, W: 1280, H: 720}} }
	post := videoPost(t, s, "停之前发的", v.ID, nil)
	for range 2 {
		_, err := a.DB.Exec(ctx, `INSERT INTO moderation_actions (branch_id, kind, target_kind, target_id, rule, copied) VALUES ($1, 'remove', 'post', 0, 1, true)`, s.branchID)
		noErr(t, err)
	}
	_, err := a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "停以后发", Media: media(w.ID)}, uniq("k"))
	wantCode(t, err, "VIDEO_WHY")
	noErr(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "只改字", Media: media(v.ID)}))
}

// B49-2: begun as 3 seconds, a file of 12 does not go through: the minutes
// are held against what it was begun with.
func TestReviewR12B3VideoLongerThanSaid(t *testing.T) {
	useMem(t)
	s := newStore(t, false)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	communityRules(t, nil)
	for _, c := range []struct {
		route string
		secs  float64
		state string
	}{{"local", 12, "failed"}, {"copy", 12, "failed"}, {"local", 4, "ready"}} {
		clip := vidClip(t, c.secs)
		v, err := a.BeginStoreVideo(ctx, by, vidIn(c.route, int64(len(clip)), 3, 1))
		noErr(t, err)
		sendPieces(t, by, v.ID, clip)
		_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
		noErr(t, err)
		noErr(t, a.RunJobs(ctx))
		if v = theVideo(t, by, v.ID); v.State != c.state {
			t.Fatalf("said to be 3 seconds, %v long (%s): %s, %v seconds; want %s", c.secs, c.route, v.State, v.Secs, c.state)
		}
	}
}

// B49-6: without an object store a chat's video is a minute, and 64 MB as it
// is, also when the phone goes over to the file. B49-18: how far a chat's
// video is, is read by who sent it, not by the rest of the store.
func TestReviewR12B3ChatVideoOfOnePerson(t *testing.T) {
	testApp.UseObjects(nil)
	s := newStore(t, true)
	ctx, a := context.Background(), need(t)
	cid, _ := customer(t)
	cIM, bIM := "c_"+itoa(cid), "b_"+itoa(s.branchID)
	_, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "有图吗", ClientID: uniq("cv")})
	noErr(t, err)
	owner := ownerOf(t, s.branchID)
	staff := app.UploadActor{Type: "staff", ID: owner.ID, Branch: s.branchID}
	to := app.ChatVideoTo{Kind: "store", By: staff, Staff: &app.ChatStaff{ID: owner.ID, Name: "阿明"}, Self: bIM, Peer: cIM}
	in := chatVidIn(30, 1, uniq("cv"))
	in.Source.Size = 90 << 20
	v, err := a.BeginChatVideo(ctx, to, in)
	noErr(t, err)
	_, err = a.VideoToRaw(ctx, staff, v.ID)
	wantCode(t, err, "VIDEO_BIG")
	if v := theVideo(t, staff, v.ID); v.Route != "local" {
		t.Fatalf("refused, it is still %s", v.Route)
	}
	mate := staff
	mate.ID++
	_, err = a.Video(ctx, mate, v.ID)
	wantCode(t, err, "VIDEO_NOT_FOUND")
	noErr(t, a.CancelVideo(ctx, staff, v.ID))
}

// B43-16, B43-28: a customer's screenshot of a transfer is seen by who works
// for the order's brand; kept while the store has not looked, 90 days after
// it did, a day when no transfer came with it.
func TestReviewR12B3TransfersShown(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	gc := r.payCode(t)
	run := r.drop(t, func(in *app.GroupRunIn) { in.Pay = "first" })
	annID, ann := customer(t)
	o := r.place(t, run, ann, runLine(r.rice, 1))
	tok := r.token
	lost := proof(t, tok, annID)
	pic := proof(t, tok, annID)
	_, err := a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc, ProofID: pic})
	noErr(t, err)

	// a manager of another of the store's brands
	hcd, err := a.CreateBrand(ctx, r.branchID, r.staff, app.BrandInput{Name: "第二品牌", Code: brandCode("HD"), Delivery: true, MallVisible: true})
	noErr(t, err)
	name := uniq("m")
	id, err := a.CreateStaff(ctx, r.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "Mia", Role: "manager"})
	noErr(t, err)
	if _, err := a.StorePayFile(ctx, userByLogin(t, name), r.branchID, pic); err != nil {
		t.Fatalf("a manager of the whole store: %v", err)
	}
	tamper(t, `UPDATE user_branch_roles SET brand_ids=$3 WHERE user_id=$1 AND branch_id=$2`, id, r.branchID, []int64{hcd.ID})
	if _, err := a.StorePayFile(ctx, userByLogin(t, name), r.branchID, pic); err == nil {
		t.Fatal("a manager of another brand sees the customer's transfer")
	}
	// nobody's yet: the one that came with no transfer
	_, err = a.StorePayFile(ctx, r.owner, r.branchID, lost)
	wantCode(t, err, "NOT_FOUND")

	kept := func() (out []bool) {
		t.Helper()
		noErr(t, a.Cleanup(ctx))
		for _, f := range []int64{lost, pic} {
			var ok bool
			noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_pay_files WHERE id=$1)`, f).Scan(&ok))
			out = append(out, ok)
		}
		return out
	}
	want := func(step string, l, p bool) {
		t.Helper()
		if k := kept(); k[0] != l || k[1] != p {
			t.Fatalf("%s: with no transfer kept %v (want %v), the transfer's kept %v (want %v)", step, k[0], l, k[1], p)
		}
	}
	want("today", true, true)
	tamper(t, `UPDATE store_pay_files SET created_at = now() - interval '100 days' WHERE id = ANY($1)`, []int64{lost, pic})
	want("100 days, not looked at", false, true)
	tamper(t, `UPDATE order_pay_claims SET status='refused', decided_at = now() - interval '89 days' WHERE order_id=$1`, o.ID)
	want("looked at 89 days ago", false, true)
	tamper(t, `UPDATE order_pay_claims SET decided_at = now() - interval '91 days' WHERE order_id=$1`, o.ID)
	want("looked at 91 days ago", false, false)
	var claims, file int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), coalesce(max(file_id), 0) FROM order_pay_claims WHERE order_id=$1`, o.ID).Scan(&claims, &file))
	if claims != 1 || file != 0 {
		t.Fatalf("what the store decided stays: %d claims, file %d", claims, file)
	}
}

// B43-19: what a run sold is the store's; its page says how far it is only
// where it goes by an amount: 卤肉饭 150.00 of 300.00.
func TestReviewR12B3RunSaysHowFar(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, ann := customer(t)
	need := int64(30000)
	by := r.drop(t, func(in *app.GroupRunIn) { in.NeedAmount = &need })
	r.place(t, by, ann, runLine(r.rice, 1))
	n := 2
	orders := r.drop(t, func(in *app.GroupRunIn) { in.NeedOrders, in.PlaceName = &n, "Tower Two" })
	r.place(t, orders, ann, runLine(r.rice, 1))
	for _, c := range []struct {
		run  *app.GroupRun
		want int64
	}{{by, 15000}, {orders, 0}} {
		v, err := a.GroupRunByCode(ctx, c.run.Code, 0)
		noErr(t, err)
		if v.CountedGoods != c.want || v.Counted != 1 {
			t.Fatalf("a customer reads %d orders, %d sold; want 1, %d", v.Counted, v.CountedGoods, c.want)
		}
		full, err := a.StoreGroupRun(ctx, r.branchID, c.run.ID, r.owner)
		noErr(t, err)
		if full.Goods != 15000 {
			t.Fatalf("the store reads %d sold, want 15000", full.Goods)
		}
	}
}

// B43-18: the plan of a person who may no longer run group orders starts
// nothing, as the plan of one who left.
func TestReviewR12B3PlanOfOneWhoMayNot(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	loc := dayZone(t, r)
	name := uniq("m")
	id, err := a.CreateStaff(ctx, r.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "Mia", Role: "manager"})
	noErr(t, err)
	mia := userByLogin(t, name)
	lat, lng := r.lat, r.lng
	p, err := a.SaveRunPlace(ctx, r.branchID, 0, mia, app.RunPlaceIn{Name: "Ayala Tower One", Lat: &lat, Lng: &lng})
	noErr(t, err)
	now := time.Now().In(loc)
	_, err = a.SaveRunPlan(ctx, r.branchID, p.ID, mia, app.RunPlan{Days: []int{1, 2, 3, 4, 5, 6, 7}, Serve: now.Add(2 * time.Hour).Format("15:04"),
		CloseBefore: 60, Post: now.Add(-5 * time.Minute).Format("15:04"), Run: app.RunPlanRun{Fee: 1500}})
	noErr(t, err)
	tamper(t, `UPDATE user_branch_roles SET role='cashier' WHERE user_id=$1 AND branch_id=$2`, id, r.branchID)
	planDue(t, p.ID, 5)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	var why string
	noErr(t, a.DB.QueryRow(ctx, `SELECT plan_last_why FROM group_run_places WHERE id=$1`, p.ID).Scan(&why))
	if runs := placeRuns(t, p.ID); len(runs) != 0 || why != "sender_gone" {
		t.Fatalf("made a cashier: %d runs started, why %q; want none, sender_gone", len(runs), why)
	}
}
