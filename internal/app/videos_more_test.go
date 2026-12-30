package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// A video of a minute and more, larger than 480p, has a smaller copy made
// once its post is out; the posts say how large each is. Taken down, neither
// is given out.
func TestVideoSmall(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.BrandPostsDay = 0, 50 })
	s := newStore(t, false)
	by := sender(t, s)
	clip := vidClip(t, 61, "-vf", "scale=960:540,noise=alls=30:allf=t", "-b:v", "3M", "-minrate", "3M", "-maxrate", "3M", "-bufsize", "3M", "-r", "10", "-g", "20")
	// send has a post with the clip out, and answers the token of its video
	send := func(secs float64, clip []byte) (post int64, token string) {
		v, err := a.BeginStoreVideo(ctx, by, vidIn("copy", int64(len(clip)), secs, 1))
		noErr(t, err)
		sendPieces(t, by, v.ID, clip)
		_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
		noErr(t, err)
		post = videoPost(t, s, letters(uniq("看清楚一点")), v.ID, nil)
		noErr(t, a.RunJobs(ctx))
		v = theVideo(t, by, v.ID)
		if v.State != "ready" {
			t.Fatalf("made: %+v", v)
		}
		return post, strings.TrimPrefix(v.URL, "/api/v1/videos/")
	}
	media := func(post int64) app.PostMedia {
		p, err := a.PostDetail(ctx, app.PostViewer{}, post)
		noErr(t, err)
		return p.Media[0]
	}
	post, token := send(61, clip)
	m := media(post)
	if m.W != 960 || m.H != 540 || m.Small == 0 || m.Small > m.Size*4/5 {
		t.Fatalf("the sizes: %+v", m)
	}
	small, err := a.VideoLocation(ctx, token, "small", app.FileViewer{})
	noErr(t, err)
	if full, err := a.VideoLocation(ctx, token, "", app.FileViewer{}); err != nil || full == small || !strings.HasSuffix(small, ".mp4") {
		t.Fatalf("a file of its own: %s, %s, %v", small, full, err)
	}
	// posted again, it is there at once, and not made again
	jobs := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='video_small'`).Scan(&n))
		return n
	}
	was := jobs()
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM videos WHERE token=$1`, token).Scan(&id))
	again := videoPost(t, s, letters(uniq("再发一次")), id, nil)
	noErr(t, a.RunJobs(ctx))
	if got := media(again); got.Small != m.Small || got.Size != m.Size || jobs() != was {
		t.Fatalf("posted again: %+v, %d jobs after %d", got, jobs(), was)
	}

	// short, or the platform turned it off: only the one
	short, token2 := send(4, vidClip(t, 4))
	if got := media(short); got.Small != 0 || got.Size == 0 {
		t.Fatalf("a short one: %+v", got)
	}
	_, err = a.VideoLocation(ctx, token2, "small", app.FileViewer{})
	wantCode(t, err, "VIDEO_NOT_FOUND")
	videoRules(t, func(r *app.VideoRules) { r.Small = false })
	if off, _ := send(61, clip); media(off).Small != 0 {
		t.Fatal("turned off")
	}

	_, err = a.DB.Exec(ctx, `UPDATE posts SET status='removed' WHERE id = ANY($1)`, []int64{post, again})
	noErr(t, err)
	for _, file := range []string{"", "small", "poster"} {
		_, err := a.VideoLocation(ctx, token, file, app.FileViewer{})
		wantCode(t, err, "VIDEO_NOT_FOUND")
	}
}

// The plaza's "视频": customers' and stores' alike, and nothing else.
func TestPlazaVideosOnly(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	videoRules(t, func(r *app.VideoRules) { r.HeldFirst, r.PersonCount = 0, 20 })
	ann, s, plaza := watcher(t)
	clip, err := peoplePost(t, ann, s, letters(uniq("看视频")), peopleVideo(t, ann, plaza, "one.mov", true))
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if st := postStatus(t, "post", clip.ID); st == "pending" { // no model looks: let out by hand
		cid, _ := caseFor(t, clip.ID)
		noErr(t, a.DecideCase(ctx, adminActor(t), cid, app.DecideIn{Decision: "keep"}))
	}
	var at app.LatLng
	noErr(t, a.DB.QueryRow(ctx, `SELECT lat, lng FROM branches WHERE id=$1`, s.branchID).Scan(&at[0], &at[1]))
	words, err := a.CreateCustomerPost(ctx, ann, app.CustomerPostIn{Body: letters(uniq("只有字")), Topic: "show", At: &at}, uniq("k"))
	noErr(t, err)
	all := feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new"})
	if !has(all, clip.ID) || !has(all, words.ID) {
		t.Fatalf("both are out: %v", all)
	}
	only := feedIDs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "new", Topic: "video"})
	if !has(only, clip.ID) || has(only, words.ID) {
		t.Fatalf("videos only: %v of %v", only, all)
	}
}

// The page of how much is sent: what came out, what did not and why, which
// ways, who sent most, and what there is by now.
func TestVideoUse(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	was, err := a.VideoUseOf(ctx, 30, "Asia/Manila")
	noErr(t, err)
	s := newStore(t, false)
	by := sender(t, s)
	clip := vidClip(t, 4)
	v, err := a.BeginStoreVideo(ctx, by, vidIn("copy", int64(len(clip)), 4, 1))
	noErr(t, err)
	sendPieces(t, by, v.ID, clip)
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	// one that did not come out, and one its sender gave up
	bad, err := a.BeginStoreVideo(ctx, by, vidIn("raw", 1<<20, 4, 1))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE videos SET state='failed', error='bad', detail='moov atom not found' WHERE id=$1`, bad.ID)
	noErr(t, err)
	gone, err := a.BeginStoreVideo(ctx, by, vidIn("local", 1<<20, 4, 1))
	noErr(t, err)
	noErr(t, a.CancelVideo(ctx, by, gone.ID))
	_, err = a.DB.Exec(ctx, `UPDATE videos SET client='{"x": 3.5}', route='local', secs=3600, sent_bytes=$2, ready_at=created_at + interval '90 seconds' WHERE id=$1`, v.ID, int64(900)<<30)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.DB.Exec(context.Background(), `UPDATE videos SET sent_bytes=0, secs=4 WHERE id=$1`, v.ID)
		noErr(t, err)
	})

	u, err := a.VideoUseOf(ctx, 30, "Asia/Manila")
	noErr(t, err)
	if u.Store != was.Store+3 || u.Ready != was.Ready+1 || u.Failed != was.Failed+1 || u.Cancelled != was.Cancelled+1 || u.Active != was.Active ||
		u.Hours < was.Hours+0.99 || u.Hours > was.Hours+1.01 || u.SentBytes < was.SentBytes+900<<30 {
		t.Fatalf("counted: %+v, before: %+v", u, was)
	}
	if u.Kept.Videos != was.Kept.Videos+1 || u.Kept.Bytes <= was.Kept.Bytes || u.WaitHalf <= 0 || u.WaitMost < u.WaitHalf {
		t.Fatalf("kept: %+v, before: %+v", u.Kept, was.Kept)
	}
	if i := slices.IndexFunc(u.Routes, func(w app.VideoUseWay) bool { return w.Route == "local" }); i < 0 || u.Routes[i].Speed <= 0 || u.Routes[i].Ready == 0 {
		t.Fatalf("the ways: %+v", u.Routes)
	}
	if i := slices.IndexFunc(u.Faults, func(f app.VideoFault) bool { return f.Error == "bad" }); i < 0 || u.Faults[i].Detail != "moov atom not found" {
		t.Fatalf("why: %+v", u.Faults)
	}
	if slices.ContainsFunc(u.Faults, func(f app.VideoFault) bool { return f.Error == "cancelled" }) {
		t.Fatal("given up is not a fault")
	}
	if len(u.Heavy) == 0 || u.Heavy[0].Bytes < 900<<30 || u.Heavy[0].Store == "" || u.Heavy[0].N != 3 {
		t.Fatalf("who sent most: %+v", u.Heavy)
	}
	if len(u.ByDay) == 0 || u.ByDay[len(u.ByDay)-1].N < 3 {
		t.Fatalf("by day: %+v", u.ByDay)
	}
	_, err = a.VideoUseOf(ctx, 0, "")
	wantCode(t, err, "VALIDATION")
}

// Four fifths of what everybody may send in a day: the platform is told,
// once a day.
func TestVideoDayNearlyFull(t *testing.T) {
	useMem(t)
	ctx := context.Background()
	a := relayApp(t, config.Config{})
	hook := newHook(t)
	_, err := a.AdminSaveRoute(ctx, adminActor(t), app.AIRouteInput{Strategy: "smart", Sticky: true, MaxSwitch: 3, RateCool: 30,
		ErrorCool: 60, Reserve: 20, BusyAt: 80, MerchantShare: 30, CheckMinutes: 10, Mismatch: 20, Webhook: hook.srv.URL + "/hook-video"})
	noErr(t, err)
	videoRules(t, func(r *app.VideoRules) { r.PlatformGB, r.StoreCount = 2, 20 })
	_, err = a.DB.Exec(ctx, `INSERT INTO community_settings (id) VALUES (true) ON CONFLICT (id) DO UPDATE SET video_full_at=NULL`)
	noErr(t, err)
	s := newStore(t, false)
	by := sender(t, s)
	v, err := testApp.BeginStoreVideo(ctx, by, vidIn("local", 1<<20, 600, 10))
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.DB.Exec(context.Background(), `UPDATE videos SET sent_bytes=0 WHERE id=$1`, v.ID)
		noErr(t, err)
		noErr(t, testApp.CancelVideo(context.Background(), by, v.ID))
	})
	told := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='video_full'`).Scan(&n))
		return n
	}
	was := told()
	ask := func(n int) {
		_, err := testApp.VideoParts(ctx, by, v.ID, []app.VideoPart{{N: n, Size: 1 << 20}})
		noErr(t, err)
	}
	ask(1)
	if told() != was {
		t.Fatal("far from it yet")
	}
	_, err = a.DB.Exec(ctx, `UPDATE videos SET sent_bytes=$2 WHERE id=$1`, v.ID, int64(1700)<<20)
	noErr(t, err)
	ask(2)
	ask(3)
	if n := told() - was; n != 1 {
		t.Fatalf("told once: %d", n)
	}
	noErr(t, a.RunJobs(ctx))
	if body := hook.wait(t, 1); !strings.Contains(body, "video_full") || !strings.Contains(body, fmt.Sprintf("%d GB", 2)) {
		t.Fatalf("the webhook: %s", body)
	}
}

// A post with a video tells search engines of the video: its name, its cover,
// how long, when it went out, and its file, none of them under /api/, which
// robots.txt keeps closed. Shared, its card says how long it is.
func TestVideoSearched(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	was, domain := a.PublicBaseURL, a.SiteDomain
	a.PublicBaseURL, a.SiteDomain = "https://order.test", "shops.test"
	t.Cleanup(func() { a.PublicBaseURL, a.SiteDomain = was, domain })
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	videoRules(t, func(r *app.VideoRules) { r.HeldFirst, r.PersonCount = 0, 20 })
	ann, s, plaza := watcher(t)
	body := letters(uniq("马尼拉唐人街夜市逛吃一整晚"))
	post, err := peoplePost(t, ann, s, body, peopleVideo(t, ann, plaza, "one.mov", true))
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	cid, _ := caseFor(t, post.ID)
	noErr(t, a.DecideCase(ctx, adminActor(t), cid, app.DecideIn{Decision: "keep"}))
	_, err = a.DB.Exec(ctx, `UPDATE posts SET media = jsonb_set(media, '{0,secs}', '1696') WHERE id=$1`, post.ID)
	noErr(t, err)

	h := pageAt(t, a, fmt.Sprintf("/p/%d", post.ID))
	if h.Status != 200 || h.Robots != "" || !strings.HasPrefix(h.OGDescription, "▶ 28:16 · ") {
		t.Fatalf("the page: %d %q %q", h.Status, h.Robots, h.OGDescription)
	}
	film, _ := pageLD(t, h)["video"].(map[string]any)
	if film == nil || film["@type"] != "VideoObject" || film["name"] != body || film["duration"] != "PT28M16S" {
		t.Fatalf("its video: %v", film)
	}
	if at, err := time.Parse(time.RFC3339, film["uploadDate"].(string)); err != nil || time.Since(at) > time.Minute {
		t.Fatalf("when it went out: %v", film["uploadDate"])
	}
	file, cover := film["contentUrl"].(string), film["thumbnailUrl"].([]any)[0].(string)
	if !strings.HasSuffix(file, ".mp4") || !strings.HasSuffix(cover, ".jpg") || strings.Contains(file+cover, "/api/") || h.OGImage != cover {
		t.Fatalf("its files: %s, %s, %s", file, cover, h.OGImage)
	}
	if !strings.Contains(h.Body, `<video class="fs-pic" src="`+file+`"`) {
		t.Fatalf("on the page itself: %s", h.Body)
	}
}

// A post's comments fly over its video (docs/VIDEO_DANMAKU_DESIGN.md §9): the
// post says so where it is read on its own, not where its comments are off,
// not for one without a video, and nowhere once the platform switched it off.
func TestVideoDanmaku(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	s := newStore(t, false)
	by, clip := sender(t, s), vidClip(t, 4)
	v, err := a.BeginStoreVideo(ctx, by, vidIn("copy", int64(len(clip)), 4, 1))
	noErr(t, err)
	sendPieces(t, by, v.ID, clip)
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	off := false
	open, shut := videoPost(t, s, "有评论", v.ID, nil), videoPost(t, s, "不让评论", v.ID, func(in *app.PostIn) { in.CommentsOn = &off })
	words, err := a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "只有字"}, uniq("k"))
	noErr(t, err)
	flies := func(id int64) bool {
		t.Helper()
		p, err := a.PostDetail(ctx, app.PostViewer{}, id)
		noErr(t, err)
		return p.Danmaku
	}
	if !flies(open) || flies(shut) || flies(words.IDs[0]) {
		t.Fatalf("on by itself: %v; comments off: %v; no video: %v", flies(open), flies(shut), flies(words.IDs[0]))
	}
	// a list does not have all the comments, and does not say so
	feed, err := a.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	if slices.ContainsFunc(feed.Posts, func(p app.FeedPost) bool { return p.Danmaku }) {
		t.Fatal("not in a list")
	}
	videoRules(t, func(r *app.VideoRules) { r.Danmaku = false })
	if flies(open) {
		t.Fatal("the platform switched it off")
	}
	// numbers saved before there was such a thing: it is on
	_, err = a.DB.Exec(ctx, `UPDATE community_settings SET video_rules = video_rules - 'danmaku'`)
	noErr(t, err)
	if !flies(open) {
		t.Fatal("on unless switched off")
	}
}

// A comment keeps the second of the video it was written at (docs/
// VIDEO_DANMAKU_DESIGN.md DK16): not an answer, not past the end, not under a
// post without a video, which are kept all the same; -1 stays among the
// comments. Another video, and the seconds are gone.
func TestCommentVideoAt(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) {
		r.CommentGapSecs, r.NewHeld, r.Normal.Comments, r.New.Comments = 0, 0, 50, 50
	})
	s := newStore(t, false)
	by, clip := sender(t, s), vidClip(t, 4)
	long := func() int64 {
		v, err := a.BeginStoreVideo(ctx, by, vidIn("copy", int64(len(clip)), 4, 1))
		noErr(t, err)
		sendPieces(t, by, v.ID, clip)
		_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
		noErr(t, err)
		noErr(t, a.RunJobs(ctx))
		return v.ID
	}
	one, two := long(), long()
	post := videoPost(t, s, "边看边写", one, nil)
	words, err := a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "只有字"}, uniq("k"))
	noErr(t, err)
	ann := eater(t, s)
	say := func(post int64, at *int, to int64) int64 {
		t.Helper()
		c, err := a.AddComment(ctx, ann, post, app.CommentIn{Body: letters(uniq("香")), VideoAt: at, ReplyTo: to})
		noErr(t, err)
		return c.ID
	}
	sec := func(n int) *int { return &n }
	first := say(post, sec(2), 0)
	want := map[int64]*int{first: sec(2), say(post, sec(0), 0): sec(0), say(post, sec(-1), 0): sec(-1), say(post, nil, 0): nil,
		say(post, sec(4), 0): nil, say(post, sec(-2), 0): nil, say(post, sec(9999999999), 0): nil, say(post, sec(1), first): nil}
	read := func(id int64, want map[int64]*int) {
		t.Helper()
		p, err := a.PostDetail(ctx, app.PostViewer{CustomerID: ann}, id)
		noErr(t, err)
		if len(p.Shown) != len(want) {
			t.Fatalf("%d comments, want %d", len(p.Shown), len(want))
		}
		for _, c := range p.Shown {
			if w := want[c.ID]; (w == nil) != (c.VideoAt == nil) || w != nil && *w != *c.VideoAt {
				t.Fatalf("comment %d: %v, want %v", c.ID, c.VideoAt, w)
			}
		}
	}
	read(post, want)
	plain := say(words.IDs[0], sec(1), 0)
	read(words.IDs[0], map[int64]*int{plain: nil})
	// its words changed, the same video: they stay
	noErr(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "改了字", Media: []app.PostMedia{{T: "video", Video: one}}}))
	read(post, want)
	noErr(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "换了视频", Media: []app.PostMedia{{T: "video", Video: two}}}))
	for id, w := range want {
		if w != nil && *w >= 0 {
			want[id] = nil
		}
	}
	read(post, want)
}
