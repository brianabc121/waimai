package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The videos of customers' posts (docs/PLAZA_VIDEO_DESIGN.md §10, §11): who
// may send one, what is looked at first, what happens to one that is not
// the writer's own.

// watcher is a customer who has written here before, in a city of their own
// with a store, and signed up long ago: held back by nothing but the rules
// of the videos.
func watcher(t *testing.T) (customerID int64, s *store, plaza int64) {
	t.Helper()
	p := newPlace(t)
	s = newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	customerID = eater(t, s)
	_, err := testApp.DB.Exec(context.Background(), `UPDATE customers SET created_at = now() - interval '60 days' WHERE id=$1`, customerID)
	noErr(t, err)
	return customerID, s, plazaOf(t, s)
}

func ofCustomer(id int64) app.UploadActor { return app.UploadActor{Type: "customer", ID: id} }

// peopleVideo begins a customer's video and, unless it is to wait, sends it.
func peopleVideo(t *testing.T, customerID, plaza int64, name string, send bool) int64 {
	t.Helper()
	ctx := context.Background()
	in := vidIn("local", 1<<20, 3, 1)
	in.Source.Name, in.PlazaID = name, plaza
	v, err := testApp.BeginCustomerVideo(ctx, customerID, in)
	noErr(t, err)
	if send {
		sendVideo(t, customerID, v.ID)
	}
	return v.ID
}

func sendVideo(t *testing.T, customerID, id int64) {
	t.Helper()
	ctx, by := context.Background(), ofCustomer(customerID)
	sendPieces(t, by, id, vidClip(t, 3))
	_, err := testApp.FinishVideo(ctx, by, id, app.VideoSent{})
	noErr(t, err)
}

func peoplePost(t *testing.T, customerID int64, s *store, body string, video int64) (*app.SavedPost, error) {
	t.Helper()
	var at app.LatLng
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT lat, lng FROM branches WHERE id=$1`, s.branchID).Scan(&at[0], &at[1]))
	return testApp.CreateCustomerPost(context.Background(), customerID, app.CustomerPostIn{Body: body, Topic: "show", At: &at,
		Video: &app.PostMedia{T: "video", Video: video, W: 720, H: 1280}}, uniq("k"))
}

// caseFor is the open case of a post: its number and why it is there.
func caseFor(t *testing.T, post int64) (id int64, sources []string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id, sources FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post).
		Scan(&id, &sources))
	return id, sources
}

func messageKeys(t *testing.T, customerID int64) []string {
	t.Helper()
	var out []string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT coalesce(array_agg(msg_key ORDER BY id), '{}') FROM customer_messages WHERE customer_id=$1 AND kind='community'`,
		customerID).Scan(&out))
	return out
}

// Written while it is on its way, a customer's first video waits for the
// platform, then is out and new; the next goes out by itself, a long one or
// one the model is not sure of does not.
func TestCustomerVideoOut(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	videoRules(t, func(r *app.VideoRules) { r.HeldFirst, r.PersonCount = 1, 20 })
	ann, s, plaza := watcher(t)

	room, err := a.CustomerVideoRoom(ctx, ann, plaza)
	noErr(t, err)
	if !room.On || room.Why != "" || room.First != 1 || !room.Unseen || room.HeldSecs != 600 || room.PlainSecs != 0 || room.Day != 20 || room.LeftDay != 20 {
		t.Fatalf("what they may send: %+v", room)
	}
	id := peopleVideo(t, ann, plaza, "one.mov", false)
	first, err := peoplePost(t, ann, s, "第一条视频", id)
	noErr(t, err)
	if first.Status != "preparing" {
		t.Fatalf("on its way: %s", first.Status)
	}
	// its writer sees it and how far it is, nobody else does
	mine, err := a.PlazaFeed(ctx, app.PostViewer{CustomerID: ann}, plaza, app.PlazaQuery{Tab: "new"})
	noErr(t, err)
	i := slices.IndexFunc(mine.Posts, func(p app.FeedPost) bool { return p.ID == first.ID })
	if i < 0 || mine.Posts[i].Media[0].Way == nil || mine.Posts[i].Media[0].Way.State != "uploading" || mine.Posts[i].EditUntil == nil {
		t.Fatalf("its writer sees it: %+v", mine.Posts)
	}
	if has(feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"}), first.ID) {
		t.Fatal("nobody else does")
	}
	_, err = a.DB.Exec(ctx, `UPDATE posts SET created_at = now() - interval '3 hours', publish_at = now() - interval '3 hours' WHERE id=$1`, first.ID)
	noErr(t, err)
	sendVideo(t, ann, id)
	noErr(t, a.RunJobs(ctx))
	if st := postStatus(t, "post", first.ID); st != "pending" {
		t.Fatalf("a first one waits: %s", st)
	}
	// made a moment before its post is out it is still on its way for its
	// writer, whose page reads the post once it is ready; not for long
	if v := theVideo(t, app.UploadActor{Type: "customer", ID: ann}, id); v.State != "ready" {
		t.Fatalf("made, and its post with it: %s", v.State)
	}
	_, err = a.DB.Exec(ctx, `UPDATE posts SET status='preparing' WHERE id=$1`, first.ID)
	noErr(t, err)
	if v := theVideo(t, app.UploadActor{Type: "customer", ID: ann}, id); v.State != "checking" {
		t.Fatalf("made, its post not out yet: %s", v.State)
	}
	_, err = a.DB.Exec(ctx, `UPDATE videos SET ready_at = now() - interval '2 minutes' WHERE id=$1`, id)
	noErr(t, err)
	if v := theVideo(t, app.UploadActor{Type: "customer", ID: ann}, id); v.State != "ready" {
		t.Fatalf("a post that may not go out yet: %s", v.State)
	}
	_, err = a.DB.Exec(ctx, `UPDATE posts SET status='pending' WHERE id=$1`, first.ID)
	noErr(t, err)
	cid, src := caseFor(t, first.ID)
	if !slices.Equal(src, []string{"video_unseen", "video_new"}) {
		t.Fatalf("why it waits: %v", src)
	}
	if got := messageKeys(t, ann); !slices.Equal(got, []string{"community.video_held"}) {
		t.Fatalf("told it waits: %v", got)
	}
	noErr(t, a.DecideCase(ctx, adminActor(t), cid, app.DecideIn{Decision: "keep"}))
	var fresh bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT status='published' AND NOT held AND publish_at > now() - interval '1 minute' FROM posts WHERE id=$1`, first.ID).Scan(&fresh))
	if !fresh || !has(feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"}), first.ID) {
		t.Fatal("let out it is new")
	}
	if got := messageKeys(t, ann); !slices.Equal(got, []string{"community.video_held", "community.video_out"}) {
		t.Fatalf("told it is out: %v", got)
	}

	// the model on, the next goes out by itself once its words are read too
	communityRules(t, func(r *app.CommunityRules) {
		r.AIOn, r.AIModel, r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = true, "stub", 0, 0, 50, 50
	})
	id = peopleVideo(t, ann, plaza, "two.mov", true)
	second, err := peoplePost(t, ann, s, "", id)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if st := postStatus(t, "post", second.ID); st != "published" {
		t.Fatalf("the next: %s", st)
	}
	if key, link := lastMessage(t, ann); key != "community.video_out" || link != fmt.Sprintf("/p/%d", second.ID) {
		t.Fatalf("told: %s %s", key, link)
	}
	// longer than ten minutes
	id = peopleVideo(t, ann, plaza, "three.mov", true)
	noErr(t, a.RunJobs(ctx))
	_, err = a.DB.Exec(ctx, `UPDATE videos SET secs=700 WHERE id=$1`, id)
	noErr(t, err)
	third, err := peoplePost(t, ann, s, "长一点的", id)
	noErr(t, err)
	if third.Status != "pending" {
		t.Fatalf("a long one: %s", third.Status)
	}
	if _, src := caseFor(t, third.ID); !slices.Equal(src, []string{"video_long"}) {
		t.Fatalf("why: %v", src)
	}
	// the model marks a second; its fine words do not cover that up
	id = peopleVideo(t, ann, plaza, "stubviolation.mov", true)
	fourth, err := peoplePost(t, ann, s, "看着没事", id)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	cid, src = caseFor(t, fourth.ID)
	d, err := a.ModCaseDetail(ctx, cid)
	noErr(t, err)
	if !slices.Equal(src, []string{"ai"}) || d.AIVerdict != "violation" || d.Priority != 1 || d.Video == nil || len(d.Video.Sheets) == 0 || d.Video.URL == "" ||
		len(d.Video.Marks) == 0 || len(d.Video.Grid.Times) == 0 || d.Video.Verdict != "violation" {
		t.Fatalf("the case: %v %+v %+v", src, d.ModCase, d.Video)
	}
	list, _, counts, err := a.ModQueue(ctx, app.ModQueueFilter{Status: "open", Kind: "video", Page: app.Page{Page: 1, PageSize: 100}})
	noErr(t, err)
	if counts["video"] < 2 || !slices.ContainsFunc(list, func(c app.ModCase) bool { return c.ID == cid }) {
		t.Fatalf("the queue of videos: %d %v", len(list), counts)
	}
	for _, c := range list {
		if c.Kind != "post" {
			t.Fatalf("videos only: %+v", c)
		}
	}
}

// Who may send none, and how many a day.
func TestCustomerVideoRoom(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts = 0, 0, 50 })
	videoRules(t, nil2)
	ann, s, plaza := watcher(t)
	in := vidIn("local", 1<<20, 3, 1)
	in.PlazaID = plaza

	// somebody who has not taken the rules
	bob, _ := customer(t)
	_, err := a.BeginCustomerVideo(ctx, bob, in)
	wantCode(t, err, "COMMUNITY_GATE")

	// the country takes no customers' videos, stores' it does
	var cc string
	noErr(t, a.DB.QueryRow(ctx, `SELECT country_code FROM branches WHERE id=$1`, s.branchID).Scan(&cc))
	no, yes := false, true
	noErr(t, a.SavePlazaCountry(ctx, adminActor(t), cc, app.PlazaCountryIn{Mode: "open", CustomerVideo: &no}))
	room, err := a.CustomerVideoRoom(ctx, ann, plaza)
	noErr(t, err)
	if room.Why != "country" {
		t.Fatalf("the country: %+v", room)
	}
	_, err = a.BeginCustomerVideo(ctx, ann, in)
	wantCode(t, err, "VIDEO_WHY")
	if sr, err := a.StoreVideoRoom(ctx, sender(t, s)); err != nil || sr.Why != "" {
		t.Fatalf("the stores: %+v %v", sr, err)
	}
	noErr(t, a.SavePlazaCountry(ctx, adminActor(t), cc, app.PlazaCountryIn{Mode: "open", CustomerVideo: &yes, StoreVideo: &no}))
	if sr, err := a.StoreVideoRoom(ctx, sender(t, s)); err != nil || sr.Why != "country" {
		t.Fatalf("the stores: %+v %v", sr, err)
	}
	_, err = a.BeginStoreVideo(ctx, sender(t, s), in)
	wantCode(t, err, "VIDEO_WHY")
	_, err = a.AddPostVideo(ctx, s.branchID, app.Upload{Data: vidClip(t, 3)})
	wantCode(t, err, "VIDEO_WHY")
	// kept when the page of the countries says nothing of them
	noErr(t, a.SavePlazaCountry(ctx, adminActor(t), cc, app.PlazaCountryIn{Mode: "open"}))
	if sr, _ := a.StoreVideoRoom(ctx, sender(t, s)); sr.Why != "country" {
		t.Fatalf("kept: %+v", sr)
	}

	// three a day, one who signed up this week one
	for i := range 3 {
		peopleVideo(t, ann, plaza, fmt.Sprintf("%d.mov", i), true)
	}
	noErr(t, a.RunJobs(ctx))
	_, err = a.BeginCustomerVideo(ctx, ann, in)
	wantCode(t, err, "VIDEO_DAY")
	_, err = a.DB.Exec(ctx, `UPDATE customers SET created_at = now() WHERE id=$1`, ann)
	noErr(t, err)
	if room, err = a.CustomerVideoRoom(ctx, ann, plaza); err != nil || room.Day != 1 || room.DaySecs != 1800 {
		t.Fatalf("a new one: %+v %v", room, err)
	}
	// decided against lately: none
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET struck_at = now() WHERE customer_id=$1`, ann)
	noErr(t, err)
	if room, err = a.CustomerVideoRoom(ctx, ann, plaza); err != nil || room.Why != "limited" {
		t.Fatalf("limited: %+v %v", room, err)
	}
}

func nil2(*app.VideoRules) {}

// The video of a post on its way may be another, or pictures; one that is
// out stays. A post taken back gives its video up.
func TestCustomerVideoChanged(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	videoRules(t, func(r *app.VideoRules) { r.HeldFirst, r.PersonCount = 0, 20 })
	ann, s, plaza := watcher(t)
	bob, _, _ := watcher(t)
	edit := func(post int64, in app.CustomerPostIn) (*app.SavedPost, error) {
		in.Topic = "show"
		return a.EditCustomerPost(ctx, ann, post, in)
	}
	of := func(id int64) *app.PostMedia { return &app.PostMedia{T: "video", Video: id} }

	one := peopleVideo(t, ann, plaza, "one.mov", false)
	_, err := peoplePost(t, bob, s, "别人的视频", one)
	wantCode(t, err, "VALIDATION")
	post, err := peoplePost(t, ann, s, "先写一句", one)
	noErr(t, err)
	_, err = peoplePost(t, ann, s, "再发一次同一个", one)
	wantCode(t, err, "VALIDATION")
	_, err = a.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '2 hours', created_at = now() - interval '2 hours' WHERE id=$1`, post.ID)
	noErr(t, err)
	if got, err := edit(post.ID, app.CustomerPostIn{Body: "改一句", Video: of(one)}); err != nil || got.Status != "preparing" {
		t.Fatalf("changed while it waits: %+v %v", got, err)
	}
	// lost on the way: its writer is told, and picks another
	_, err = a.DB.Exec(ctx, `UPDATE videos SET created_at = now() - interval '25 hours' WHERE id=$1`, one)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	if key, link := lastMessage(t, ann); key != "community.video_expired" || link != fmt.Sprintf("/p/%d", post.ID) {
		t.Fatalf("told: %s %s", key, link)
	}
	_, err = edit(post.ID, app.CustomerPostIn{Body: "还是它", Video: of(one)})
	wantCode(t, err, "VIDEO_FAILED")
	two := peopleVideo(t, ann, plaza, "two.mov", true)
	if got, err := edit(post.ID, app.CustomerPostIn{Body: "换一个", Video: of(two)}); err != nil || got.Status != "preparing" {
		t.Fatalf("another: %+v %v", got, err)
	}
	noErr(t, a.RunJobs(ctx))
	// nobody looked at it, the model being off: a person does
	cid, src := caseFor(t, post.ID)
	if !slices.Equal(src, []string{"video_unseen"}) {
		t.Fatalf("why: %v", src)
	}
	noErr(t, a.DecideCase(ctx, adminActor(t), cid, app.DecideIn{Decision: "keep"}))
	if got, err := edit(post.ID, app.CustomerPostIn{Body: fmt.Sprintf("出去以后改字 %d", post.ID), Video: of(two)}); err != nil || got.Status != "published" {
		t.Fatalf("its words: %+v %v", got, err)
	}
	three := peopleVideo(t, ann, plaza, "three.mov", false)
	_, err = edit(post.ID, app.CustomerPostIn{Body: "换视频", Video: of(three)})
	wantCode(t, err, "VIDEO_STAYS")
	_, err = edit(post.ID, app.CustomerPostIn{Body: "不要视频了"})
	wantCode(t, err, "VIDEO_STAYS")
	noErr(t, a.CancelVideo(ctx, ofCustomer(ann), three))

	// to words alone while it waits: out at once, the video given up
	four := peopleVideo(t, ann, plaza, "four.mov", false)
	waits, err := peoplePost(t, ann, s, "等视频", four)
	noErr(t, err)
	if got, err := edit(waits.ID, app.CustomerPostIn{Body: "只发文字"}); err != nil || got.Status != "published" {
		t.Fatalf("words alone: %+v %v", got, err)
	}
	if v := theVideo(t, ofCustomer(ann), four); v.State != "failed" {
		t.Fatalf("given up: %+v", v)
	}
	// taken back; and a clean-up of what they wrote takes one that waits
	five := peopleVideo(t, ann, plaza, "five.mov", false)
	gone, err := peoplePost(t, ann, s, "不发了", five)
	noErr(t, err)
	noErr(t, a.DeleteMyPost(ctx, ann, gone.ID))
	if v := theVideo(t, ofCustomer(ann), five); v.State != "failed" {
		t.Fatalf("taken back: %+v", v)
	}
	six := peopleVideo(t, ann, plaza, "six.mov", false)
	last, err := peoplePost(t, ann, s, "被清理的", six)
	noErr(t, err)
	_, err = a.CleanupCustomer(ctx, adminActor(t), ann, app.CleanupIn{Days: 1, Rule: 5})
	noErr(t, err)
	if v, st := theVideo(t, ofCustomer(ann), six), postStatus(t, "post", last.ID); v.State != "failed" || st != "removed" {
		t.Fatalf("cleaned up: %+v %s", v, st)
	}
}

// A video taken down is given out no more, and its writer reads at which
// second; two that were not their own stop their videos for thirty days,
// until an appeal is won.
func TestVideoCopied(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	videoRules(t, func(r *app.VideoRules) { r.HeldFirst, r.PersonCount = 0, 20 })
	ann, s, plaza := watcher(t)
	down := func(post int64, in app.DecideIn) {
		t.Helper()
		id, err := a.OpenPostCase(ctx, adminActor(t), app.OpenCaseIn{Link: fmt.Sprintf("https://example.test/zh/p/%d?from=x", post), Note: "有人来说是他拍的"})
		noErr(t, err)
		noErr(t, a.DecideCase(ctx, adminActor(t), id, in))
		// not limited for it here, or that is why
		_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET struck_at = NULL WHERE customer_id=$1`, ann)
		noErr(t, err)
	}
	var tokens []string
	send := func(name string) int64 {
		t.Helper()
		v := peopleVideo(t, ann, plaza, name, true)
		tokens = append(tokens, strings.TrimPrefix(theVideo(t, ofCustomer(ann), v).URL, "/api/v1/videos/"))
		noErr(t, a.RunJobs(ctx))
		p, err := peoplePost(t, ann, s, "", v)
		noErr(t, err)
		return p.ID
	}
	sec := 83
	first := send("a.mov")
	if _, err := a.VideoLocation(ctx, tokens[0], "", app.FileViewer{CustomerID: ann}); err != nil {
		t.Fatalf("its writer watches it: %v", err)
	}
	down(first, app.DecideIn{Decision: "remove", Rule: 1, AtSecs: &sec})
	_, err := a.VideoLocation(ctx, tokens[0], "", app.FileViewer{CustomerID: ann})
	wantCode(t, err, "VIDEO_NOT_FOUND")
	var key, body string
	noErr(t, a.DB.QueryRow(ctx, `SELECT msg_key, body FROM customer_messages WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, ann).Scan(&key, &body))
	if key != "community.removed.video" || !strings.Contains(body, "1:23") || !strings.Contains(body, "▶ 0:03") {
		t.Fatalf("told where: %s %s", key, body)
	}
	_, err = a.OpenPostCase(ctx, adminActor(t), app.OpenCaseIn{Link: fmt.Sprint("/p/", first)})
	wantCode(t, err, "POST_GONE")
	_, err = a.OpenPostCase(ctx, adminActor(t), app.OpenCaseIn{Link: "https://example.test/plaza"})
	wantCode(t, err, "VALIDATION")

	why := func() string {
		t.Helper()
		r, err := a.CustomerVideoRoom(ctx, ann, plaza)
		noErr(t, err)
		if r.Why == "copied" && (r.Until == nil || time.Until(*r.Until) < 29*24*time.Hour) {
			t.Fatalf("until: %v", r.Until)
		}
		return r.Why
	}
	down(send("b.mov"), app.DecideIn{Decision: "remove", Rule: 4, Copied: true})
	if key, _ := lastMessage(t, ann); key != "community.removed.copied" || why() != "" {
		t.Fatalf("one: %s %q", key, why())
	}
	down(send("c.mov"), app.DecideIn{Decision: "remove", Rule: 4, Copied: true})
	if got := messageKeys(t, ann); why() != "copied" || !slices.Contains(got, "community.video_stop") {
		t.Fatalf("two: %q %v", why(), got)
	}
	in := vidIn("local", 1<<20, 3, 1)
	in.PlazaID = plaza
	_, err = a.BeginCustomerVideo(ctx, ann, in)
	wantCode(t, err, "VIDEO_WHY")
	acts, err := a.MyCommunityActions(ctx, ann)
	noErr(t, err)
	i := slices.IndexFunc(acts, func(m app.ModAction) bool { return m.Copied })
	noErr(t, a.Appeal(ctx, app.Reporter{CustomerID: ann}, acts[i].ID, app.AppealIn{Text: "是我自己拍的，有原片"}))
	noErr(t, a.DecideAppeal(ctx, adminActor(t), acts[i].ID, app.AppealDecision{Overturn: true}))
	if why() != "" {
		t.Fatal("an appeal won")
	}

	// a store's: the same, told in its messages from the platform
	by := sender(t, s)
	for i := range 2 {
		v, err := a.BeginStoreVideo(ctx, by, vidIn("local", 1<<20, 3, 1))
		noErr(t, err)
		sendPieces(t, by, v.ID, vidClip(t, 3))
		_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
		noErr(t, err)
		noErr(t, a.RunJobs(ctx))
		down(videoPost(t, s, fmt.Sprint("搬来的", i), v.ID, nil), app.DecideIn{Decision: "remove", Rule: 4, Copied: true, AtSecs: &sec})
	}
	notes := storeNotes(t, s)
	if len(notes) != 2 || !strings.Contains(notes[0], "不是自己拍的（视频第 1:23）") || strings.Contains(notes[0], "30 天") || !strings.Contains(notes[1], "30 天内不能发视频") {
		t.Fatalf("the store is told: %v", notes)
	}
	if r, err := a.StoreVideoRoom(ctx, by); err != nil || r.Why != "copied" {
		t.Fatalf("the store: %+v %v", r, err)
	}
}

// Two reasons of a report are about pictures and videos alone; being filmed
// hides the post at once.
func TestReportFilmed(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	videoRules(t, func(r *app.VideoRules) { r.HeldFirst = 0 })
	ann, s, plaza := watcher(t)
	bob := eater(t, s)
	words, err := customerPost(t, ann, s, "只有字")
	noErr(t, err)
	for _, r := range []string{"copied", "filmed"} {
		wantCode(t, a.Report(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "post", ID: words.ID, Reason: r}), "VALIDATION")
	}
	v := peopleVideo(t, ann, plaza, "a.mov", true)
	noErr(t, a.RunJobs(ctx))
	p, err := peoplePost(t, ann, s, "街上拍的", v)
	noErr(t, err)
	cid, _ := caseFor(t, p.ID)
	noErr(t, a.DecideCase(ctx, adminActor(t), cid, app.DecideIn{Decision: "keep"}))
	noErr(t, a.Report(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "post", ID: p.ID, Reason: "filmed", Note: "拍到我了"}))
	if st := postStatus(t, "post", p.ID); st != "folded" {
		t.Fatalf("hidden at once: %s", st)
	}
}
