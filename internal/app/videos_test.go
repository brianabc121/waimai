package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// The long videos of posts (docs/PLAZA_VIDEO_DESIGN.md): sent a piece at a
// time, joined or converted, looked at, and the posts that waited for them.

var vidClips sync.Map // the clips made by ffmpeg, once a run

// vidClip is an MP4 of secs seconds of a moving picture with a tone.
func vidClip(t *testing.T, secs float64, more ...string) []byte {
	t.Helper()
	needFFmpeg(t)
	key := fmt.Sprint(secs, more)
	if b, ok := vidClips.Load(key); ok {
		return b.([]byte)
	}
	out := filepath.Join(t.TempDir(), "clip.mp4")
	args := []string{"-nostdin", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=15", "-f", "lavfi", "-i", "sine=f=440:r=48000",
		"-t", fmt.Sprint(secs), "-c:v", "libx264", "-preset", "ultrafast", "-g", "15", "-pix_fmt", "yuv420p", "-c:a", "aac", "-ac", "2"}
	if b, err := exec.Command("ffmpeg", append(append(args, more...), "-movflags", "+faststart", out)...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, b)
	}
	b, err := os.ReadFile(out)
	noErr(t, err)
	vidClips.Store(key, b)
	return b
}

// sender is a person of the store who sends videos.
func sender(t *testing.T, s *store) app.UploadActor {
	t.Helper()
	return app.UploadActor{Type: "staff", ID: s.staff.ID, Branch: s.branchID}
}

func vidIn(route string, size int64, secs float64, parts int) app.VideoIn {
	return app.VideoIn{Route: route, Start: 0, End: secs, Parts: parts, Source: app.VideoSource{Name: "clip.mov", Size: size, Secs: secs, W: 1920, H: 1080,
		Codec: "hevc", Print: fmt.Sprintf("%016x", time.Now().UnixNano())}}
}

// videoRules sets the videos' numbers for a test and puts them back after it.
func videoRules(t *testing.T, mod func(*app.VideoRules)) {
	t.Helper()
	ctx := context.Background()
	p, err := testApp.VideoRulesOf(ctx)
	noErr(t, err)
	r := p.Defaults
	mod(&r)
	_, err = testApp.SaveVideoRules(ctx, adminActor(t), r)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveVideoRules(context.Background(), adminActor(t), p.Defaults)
		noErr(t, err)
	})
}

// sendPieces sends pieces as the phone does: each to its own address.
func sendPieces(t *testing.T, by app.UploadActor, id int64, pieces ...[]byte) {
	t.Helper()
	ctx := context.Background()
	for i, b := range pieces {
		tk, err := testApp.VideoParts(ctx, by, id, []app.VideoPart{{N: i + 1, Size: int64(len(b))}})
		noErr(t, err)
		if tk[0].Done {
			continue
		}
		if st := put(t, &tk[0].UploadTicket, "application/octet-stream", b); st != http.StatusOK {
			t.Fatalf("piece %d: %d", i+1, st)
		}
		noErr(t, testApp.VideoPartDone(ctx, by, id, i+1))
	}
}

func theVideo(t *testing.T, by app.UploadActor, id int64) *app.VideoView {
	t.Helper()
	v, err := testApp.Video(context.Background(), by, id)
	noErr(t, err)
	return v
}

func videoPost(t *testing.T, s *store, body string, id int64, mod func(*app.PostIn)) int64 {
	t.Helper()
	in := app.PostIn{Body: body, Media: []app.PostMedia{{T: "video", Video: id, W: 1280, H: 720}}}
	if mod != nil {
		mod(&in)
	}
	out, err := testApp.CreatePosts(context.Background(), s.branchID, 0, in, uniq("k"))
	noErr(t, err)
	return out.IDs[0]
}

func storeNotes(t *testing.T, s *store) []string {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT payload->>'text' FROM jobs WHERE kind='community_store_note' AND payload->>'branch_id'=$1 ORDER BY id`,
		fmt.Sprint(s.branchID))
	noErr(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var x string
		noErr(t, rows.Scan(&x))
		out = append(out, x)
	}
	return out
}

// vidStored counts the objects under a prefix.
func vidStored(t *testing.T, m *storage.Mem, b storage.Bucket, prefix string) int {
	t.Helper()
	n := 0
	noErr(t, m.List(context.Background(), b, prefix, func(storage.Object) bool { n++; return true }))
	return n
}

// Two minutes made on the phone: sent in pieces while the post is written
// already, joined, and the post goes out by itself.
func TestStoreVideoSentAndOut(t *testing.T) {
	m := useMem(t)
	s := newStore(t, false)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	communityRules(t, nil)
	one, two := vidClip(t, 3), vidClip(t, 2)

	room, err := a.StoreVideoRoom(ctx, s.branchID, by)
	noErr(t, err)
	if !room.On || room.MaxSecs != 1800 || room.LeftDay != 5 || room.LeftSecs != 7200 || room.Open != nil {
		t.Fatalf("room: %+v", room)
	}
	in := vidIn("local", 500<<20, 118.2, 2)
	v, err := a.BeginStoreVideo(ctx, s.branchID, by, in)
	noErr(t, err)
	if v.State != "uploading" || v.Parts != 2 || len(v.Got) != 0 || !v.Mine {
		t.Fatalf("begun: %+v", v)
	}
	// written while it is still being sent
	post := videoPost(t, s, "今天的新品", v.ID, func(in *app.PostIn) { in.Pin = true })
	if st := postStatus(t, "post", post); st != "preparing" {
		t.Fatalf("written: %s", st)
	}
	feed, err := a.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	if len(feed.Posts) != 0 {
		t.Fatal("nobody sees it before its video is ready")
	}
	if _, err := a.PostDetail(ctx, app.PostViewer{}, post); err == nil {
		t.Fatal("nor by its number")
	}

	// one piece, then the page is closed; the same file picked again goes on
	sendPieces(t, by, v.ID, one)
	again, err := a.BeginStoreVideo(ctx, s.branchID, by, in)
	noErr(t, err)
	if again.ID != v.ID || len(again.Got) != 1 || again.Got[0] != 1 {
		t.Fatalf("picked again: %+v", again)
	}
	room, err = a.StoreVideoRoom(ctx, s.branchID, by)
	noErr(t, err)
	if room.Open == nil || room.Open.ID != v.ID || room.Open.Post != post || room.LeftDay != 4 || room.Open.Source.Name != "clip.mov" {
		t.Fatalf("room with one half sent: %+v", room)
	}
	// not before every piece is here
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	wantCode(t, err, "VIDEO_MISSING")
	sendPieces(t, by, v.ID, one, two)
	v, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{Client: []byte(`{"fps": 93}`)})
	noErr(t, err)
	if v.State != "joining" {
		t.Fatalf("handed over: %+v", v)
	}
	// asked again it says how far it is
	v, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	list, err := a.StorePosts(ctx, s.branchID, 0, "held", 0)
	noErr(t, err)
	if len(list.Posts) != 1 || list.Posts[0].Media[0].Way == nil || list.Posts[0].Media[0].Way.State != "joining" {
		t.Fatalf("the store's list: %+v", list.Posts)
	}

	noErr(t, a.RunJobs(ctx))
	v = theVideo(t, by, v.ID)
	if v.State != "ready" || v.Held || v.W != 320 || v.H != 180 || v.Secs < 4.8 || v.Secs > 5.2 || v.Size == 0 {
		t.Fatalf("made: %+v", v)
	}
	if st := postStatus(t, "post", post); st != "published" {
		t.Fatalf("the post: %s", st)
	}
	feed, err = a.StoreFeed(ctx, s.slug, 0, app.PostViewer{}, 0)
	noErr(t, err)
	p := feed.Posts[0]
	if got := p.Media[0]; got.T != "video" || got.URL != v.URL || got.Poster != v.URL+"/poster" || got.Secs != 5 || got.W != 320 || got.H != 180 || got.Way != nil {
		t.Fatalf("in the feed: %+v", got)
	}
	if !p.Pinned || time.Since(p.At) > time.Minute {
		t.Fatalf("pinned, and new when it goes out: %+v", p)
	}
	// no model is set up: a person is asked to look
	var source string
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_to_string(sources, ',') FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post).Scan(&source))
	if source != "sample" {
		t.Fatalf("case: %s", source)
	}
	// what it is watched from, and nothing of the pieces is left
	for _, poster := range []bool{false, true} {
		url, err := a.VideoLocation(ctx, strings.TrimPrefix(v.URL, "/api/v1/videos/"), poster)
		noErr(t, err)
		if want := map[bool]string{true: ".jpg", false: ".mp4"}[poster]; !strings.HasSuffix(url, want) {
			t.Fatalf("read from %s", url)
		}
	}
	if n := vidStored(t, m, storage.Private, storage.TmpPrefix+"v"); n != 0 {
		t.Fatalf("%d pieces left", n)
	}
	if n := vidStored(t, m, storage.Private, "f/video_sheet/"); n == 0 {
		t.Fatal("the sheets of frames are kept")
	}
	// in use, it stays; the clean-up leaves it
	_, err = a.DB.Exec(ctx, `UPDATE videos SET created_at = now() - interval '9 days' WHERE id=$1`, v.ID)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	theVideo(t, by, v.ID)
	// the post gone for good, so is the video
	_, err = a.DB.Exec(ctx, `DELETE FROM posts WHERE id=$1`, post)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	_, err = a.Video(ctx, by, v.ID)
	wantCode(t, err, "VIDEO_NOT_FOUND")
}

// A file sent as it is: converted in the lane of the slow ones, cut to the
// part chosen; one to the format already is only copied.
func TestStoreVideoSentWhole(t *testing.T) {
	useMem(t)
	s := newStore(t, false)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	communityRules(t, nil)
	file := vidClip(t, 5, "-c:v", "mpeg4")
	in := vidIn("raw", int64(len(file)), 5, 1)
	in.Start, in.End = 1, 4
	v, err := a.BeginStoreVideo(ctx, s.branchID, by, in)
	noErr(t, err)
	sendPieces(t, by, v.ID, file)
	v, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	if v.State != "rendering" {
		t.Fatalf("straight to the slow lane: %+v", v)
	}
	noErr(t, a.RunJobs(ctx))
	v = theVideo(t, by, v.ID)
	if v.State != "ready" || v.Secs < 2.8 || v.Secs > 3.2 {
		t.Fatalf("converted: %+v", v)
	}
	page, err := a.VideoRulesOf(ctx)
	noErr(t, err)
	if r := page.Latest[0]; r.ID != v.ID || !r.Rendered || r.Route != "raw" || r.SentAt == nil || r.MadeAt == nil || r.ReadyAt == nil || page.SentToday < int64(len(file)) {
		t.Fatalf("the platform's page: %+v", r)
	}

	file = vidClip(t, 4)
	v, err = a.BeginStoreVideo(ctx, s.branchID, by, vidIn("copy", int64(len(file)), 4, 1))
	noErr(t, err)
	sendPieces(t, by, v.ID, file)
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	page, err = a.VideoRulesOf(ctx)
	noErr(t, err)
	if r := page.Latest[0]; r.State != "ready" || r.Rendered {
		t.Fatalf("copied: %+v", r)
	}
	// said to be to the format and is not: the job goes on to convert it
	file = vidClip(t, 4, "-c:v", "mpeg4")
	v, err = a.BeginStoreVideo(ctx, s.branchID, by, vidIn("copy", int64(len(file)), 4, 1))
	noErr(t, err)
	sendPieces(t, by, v.ID, file)
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	page, err = a.VideoRulesOf(ctx)
	noErr(t, err)
	if r := page.Latest[0]; r.State != "ready" || !r.Rendered {
		t.Fatalf("converted after all: %+v", r)
	}
}

// The model looks at the frames first: what it lets out goes out, the rest
// waits for a person, who lets it out or takes it down.
func TestStoreVideoLookedAt(t *testing.T) {
	useMem(t)
	s := newStore(t, false)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	clip := vidClip(t, 3)
	send := func(name string) int64 {
		in := vidIn("local", 1<<20, 3, 1)
		in.Source.Name = name
		v, err := a.BeginStoreVideo(ctx, s.branchID, by, in)
		noErr(t, err)
		sendPieces(t, by, v.ID, clip)
		_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
		noErr(t, err)
		return v.ID
	}
	fine := send("fine.mov")
	post := videoPost(t, s, "没有问题的", fine, nil)
	noErr(t, a.RunJobs(ctx))
	if st := postStatus(t, "post", post); st != "published" {
		t.Fatalf("let out: %s", st)
	}

	bad := send("stubviolation.mov")
	first := videoPost(t, s, "被拦下的", bad, func(in *app.PostIn) { in.Pin = true })
	second := videoPost(t, s, "", bad, nil)
	noErr(t, a.RunJobs(ctx))
	if v := theVideo(t, by, bad); !v.Held {
		t.Fatalf("held: %+v", v)
	}
	caseOf := func(post int64) (id int64) {
		t.Helper()
		var verdict, reason string
		var rule int
		noErr(t, a.DB.QueryRow(ctx, `SELECT id, ai_verdict, ai_rule, ai_reason FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, post).
			Scan(&id, &verdict, &rule, &reason))
		if verdict != "violation" || rule != 1 || !strings.Contains(reason, "视频：") || !strings.Contains(reason, "0:01") {
			t.Fatalf("case: %s %d %s", verdict, rule, reason)
		}
		return id
	}
	for _, p := range []int64{first, second} {
		if st := postStatus(t, "post", p); st != "pending" {
			t.Fatalf("waits for a person: %s", st)
		}
		caseOf(p)
	}
	if n := storeNotes(t, s); len(n) != 2 || !strings.Contains(n[0], "先给平台看一下") || !strings.Contains(n[1], "只有视频") {
		t.Fatalf("the store is told: %v", n)
	}
	// one that is out does not take a video that is held
	wantCode(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "换视频", Media: []app.PostMedia{{T: "video", Video: bad}}}), "VIDEO_HELD")
	// written again with the same video it waits at once
	third := videoPost(t, s, "再写一条", bad, nil)
	if st := postStatus(t, "post", third); st != "pending" {
		t.Fatalf("held at once: %s", st)
	}

	noErr(t, a.DecideCase(ctx, adminActor(t), caseOf(first), app.DecideIn{Decision: "keep"}))
	noErr(t, a.DecideCase(ctx, adminActor(t), caseOf(second), app.DecideIn{Decision: "remove", Rule: 1}))
	noErr(t, a.RunJobs(ctx))
	if x, y := postStatus(t, "post", first), postStatus(t, "post", second); x != "published" || y != "removed" {
		t.Fatalf("decided: %s %s", x, y)
	}
	var pinned bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT pinned_at IS NOT NULL AND NOT held AND publish_at > now() - interval '1 minute' FROM posts WHERE id=$1`, first).Scan(&pinned))
	if !pinned {
		t.Fatal("let out it is pinned and new")
	}
	// a person looked at it: it is not held again
	fourth := videoPost(t, s, "又一条", bad, nil)
	if st := postStatus(t, "post", fourth); st != "published" {
		t.Fatalf("looked at already: %s", st)
	}
	// the one held takes another video and goes out; its case closes
	noErr(t, a.EditPost(ctx, s.branchID, third, app.PostIn{Body: "换了视频", Media: []app.PostMedia{{T: "video", Video: fine}}}))
	var open int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM moderation_cases WHERE target_kind='post' AND target_id=$1 AND status='open'`, third).Scan(&open))
	if st := postStatus(t, "post", third); st != "published" || open != 0 {
		t.Fatalf("another video: %s, %d cases", st, open)
	}
}

// The model that cannot say has a person look, once it was asked enough.
func TestStoreVideoModelDown(t *testing.T) {
	useMem(t)
	s := newStore(t, false)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	in := vidIn("local", 1<<20, 3, 1)
	in.Source.Name = "stuberror.mov"
	v, err := a.BeginStoreVideo(ctx, s.branchID, by, in)
	noErr(t, err)
	sendPieces(t, by, v.ID, vidClip(t, 3))
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	post := videoPost(t, s, "模型没有回答", v.ID, nil)
	noErr(t, a.RunJobs(ctx))
	if v := theVideo(t, by, v.ID); v.State != "checking" {
		t.Fatalf("asked again later: %+v", v)
	}
	_, err = a.DB.Exec(ctx, `UPDATE jobs SET attempts=4, run_at=now() WHERE kind='video_check' AND status='pending' AND (payload->>'video')::bigint=$1`, v.ID)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if v := theVideo(t, by, v.ID); v.State != "ready" || !v.Held {
		t.Fatalf("a person looks: %+v", v)
	}
	if st := postStatus(t, "post", post); st != "pending" {
		t.Fatalf("the post: %s", st)
	}
}

// What is refused: over the day's number and minutes, a second one at once,
// pieces of the wrong size, no object store, switched off.
func TestStoreVideoLimits(t *testing.T) {
	m := useMem(t)
	s := newStore(t, false)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	begin := func(in app.VideoIn) (*app.VideoView, error) { return a.BeginStoreVideo(ctx, s.branchID, by, in) }
	for _, c := range []struct {
		code string
		mod  func(*app.VideoIn)
	}{
		{"VIDEO_LONG", func(in *app.VideoIn) { in.End, in.Source.Secs, in.Parts = 1900, 1900, 32 }},
		{"VIDEO_SHORT", func(in *app.VideoIn) { in.End = 0.4 }},
		{"VIDEO_BIG", func(in *app.VideoIn) { in.Route, in.Source.Size, in.Parts = "raw", 5<<30, 160 }},
		{"VALIDATION", func(in *app.VideoIn) { in.Parts = 9 }},
		{"VALIDATION", func(in *app.VideoIn) { in.Source.Print = "no" }},
		{"VALIDATION", func(in *app.VideoIn) { in.Start, in.End = 50, 20 }},
		{"VALIDATION", func(in *app.VideoIn) { in.Route = "multipart" }},
	} {
		in := vidIn("local", 1<<30, 100, 2)
		c.mod(&in)
		_, err := begin(in)
		wantCode(t, err, c.code)
	}

	first := vidIn("local", 1<<30, 100, 2)
	v, err := begin(first)
	noErr(t, err)
	// another person's, another store's, a piece too many or too large
	other := by
	other.ID++
	_, err = a.VideoParts(ctx, other, v.ID, []app.VideoPart{{N: 1, Size: 10}})
	wantCode(t, err, "VIDEO_NOT_FOUND")
	else1 := by
	else1.Branch++
	_, err = a.Video(ctx, else1, v.ID)
	wantCode(t, err, "VIDEO_NOT_FOUND")
	_, err = a.VideoParts(ctx, by, v.ID, []app.VideoPart{{N: 3, Size: 10}})
	wantCode(t, err, "VALIDATION")
	_, err = a.VideoParts(ctx, by, v.ID, []app.VideoPart{{N: 1, Size: app.VideoPartMax + 1}})
	wantCode(t, err, "FILE_TOO_LARGE")
	_, err = a.VideoParts(ctx, by, v.ID, make([]app.VideoPart, 5))
	wantCode(t, err, "VALIDATION")
	// told it is there when it is not
	tk, err := a.VideoParts(ctx, by, v.ID, []app.VideoPart{{N: 1, Size: 10}})
	noErr(t, err)
	wantCode(t, a.VideoPartDone(ctx, by, v.ID, 1), "UPLOAD_MISSING")
	if st := put(t, &tk[0].UploadTicket, "application/octet-stream", []byte("too long by some")); st == http.StatusOK {
		t.Fatal("the address takes the size asked for only")
	}
	// through this server
	noErr(t, a.PutVideoPart(ctx, by, v.ID, app.VideoPart{N: 1, Size: 10}, strings.NewReader("0123456789")))
	if got := theVideo(t, by, v.ID).Got; len(got) != 1 {
		t.Fatalf("here: %v", got)
	}

	// one at a time: another file is asked about, or takes its place
	second := vidIn("local", 2<<30, 60, 1)
	_, err = begin(second)
	wantCode(t, err, "VIDEO_BUSY")
	second.Replace = true
	w, err := begin(second)
	noErr(t, err)
	if old := theVideo(t, by, v.ID); old.State != "failed" || old.Error != "cancelled" || w.ID == v.ID {
		t.Fatalf("given up: %+v", old)
	}
	if n := vidStored(t, m, storage.Private, storage.TmpPrefix+"v"); n != 0 {
		t.Fatalf("%d pieces of the one given up are left", n)
	}
	_, err = a.VideoParts(ctx, by, v.ID, []app.VideoPart{{N: 2, Size: 10}})
	wantCode(t, err, "VIDEO_STATE")

	// sent as it is after all: the same video, its pieces are other ones
	raw, err := a.VideoToRaw(ctx, by, w.ID)
	noErr(t, err)
	if raw.ID != w.ID || raw.Route != "raw" || raw.Parts != 64 || len(raw.Got) != 0 {
		t.Fatalf("over to the file: %+v", raw)
	}
	_, err = a.VideoParts(ctx, by, w.ID, []app.VideoPart{{N: 1, Size: 10}})
	wantCode(t, err, "VALIDATION")
	noErr(t, a.CancelVideo(ctx, by, w.ID))

	// the day's number and minutes; those given up are not counted
	videoRules(t, func(r *app.VideoRules) { r.StoreCount, r.StoreMins = 2, 3 })
	_, err = begin(vidIn("local", 1<<30, 200, 4))
	wantCode(t, err, "VIDEO_DAY")
	for range 2 {
		v, err := begin(vidIn("local", 1<<30, 60, 1))
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE videos SET state='ready', ai_verdict='pass' WHERE id=$1`, v.ID)
		noErr(t, err)
	}
	_, err = begin(vidIn("local", 1<<30, 10, 1))
	wantCode(t, err, "VIDEO_DAY")
	room, err := a.StoreVideoRoom(ctx, s.branchID, by)
	noErr(t, err)
	if room.LeftDay != 0 || room.LeftSecs != 60 {
		t.Fatalf("left: %+v", room)
	}
	videoRules(t, func(r *app.VideoRules) { r.Off = true })
	_, err = begin(vidIn("local", 1<<30, 10, 1))
	wantCode(t, err, "VIDEO_OFF")
	videoRules(t, func(r *app.VideoRules) {})
	testApp.UseObjects(nil)
	_, err = begin(vidIn("local", 1<<30, 10, 1))
	wantCode(t, err, "VIDEO_NO_STORE")
	if room, err = a.StoreVideoRoom(ctx, s.branchID, by); err != nil || room.On || room.PlainSecs != 60 {
		t.Fatalf("room without a store: %+v %v", room, err)
	}
	// numbers that make no sense
	_, err = a.SaveVideoRules(ctx, adminActor(t), app.VideoRules{})
	wantCode(t, err, "VALIDATION")
}

// noLong is the media service while it cannot make videos.
type noLong struct{ media.Worker }

func (noLong) Long(context.Context, io.Reader, media.LongIn) (*media.LongVideo, error) {
	return nil, errors.New("the media service is down")
}

// What goes wrong is told to the store, the post keeps waiting for another
// video, and nothing stays "being made" for good.
func TestStoreVideoFails(t *testing.T) {
	useMem(t)
	s := newStore(t, false)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	communityRules(t, nil)
	send := func(b []byte) int64 {
		t.Helper()
		v, err := a.BeginStoreVideo(ctx, s.branchID, by, vidIn("raw", int64(len(b)), 5, 1))
		noErr(t, err)
		sendPieces(t, by, v.ID, b)
		_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
		noErr(t, err)
		return v.ID
	}
	needFFmpeg(t)
	junk := send(bytes.Repeat([]byte("not a video "), 100))
	post := videoPost(t, s, "坏的视频", junk, nil)
	noErr(t, a.RunJobs(ctx))
	if v := theVideo(t, by, junk); v.State != "failed" || v.Error != "bad" {
		t.Fatalf("not a video: %+v", v)
	}
	if n := storeNotes(t, s); len(n) != 1 || !strings.Contains(n[0], "坏的视频") || !strings.Contains(n[0], "换一个视频") {
		t.Fatalf("told: %v", n)
	}
	if st := postStatus(t, "post", post); st != "preparing" {
		t.Fatalf("the post waits for another: %s", st)
	}
	_, err := a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "x", Media: []app.PostMedia{{T: "video", Video: junk}}}, uniq("k"))
	wantCode(t, err, "VIDEO_FAILED")

	// the server's own trouble: tried again, then said; run again by the
	// platform it comes out
	id := send(vidClip(t, 5))
	noErr(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "换一个", Media: []app.PostMedia{{T: "video", Video: id}}}))
	var job int64
	noErr(t, a.DB.QueryRow(ctx, `UPDATE jobs SET attempts=4 WHERE kind='video_render' AND (payload->>'video')::bigint=$1 RETURNING id`, id).Scan(&job))
	back := a.SetMedia(noLong{a.MediaWorker()})
	noErr(t, a.RunJobs(ctx))
	back()
	if v := theVideo(t, by, id); v.State != "failed" || v.Error != "server" {
		t.Fatalf("the server's trouble: %+v", v)
	}
	noErr(t, a.RetryJob(ctx, adminActor(t), job))
	noErr(t, a.RunJobs(ctx))
	if st := postStatus(t, "post", post); st != "published" {
		t.Fatalf("run again: %s, %+v", st, theVideo(t, by, id))
	}
	// one of junk is not tried again
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO jobs (kind, payload, status) VALUES ('video_render', jsonb_build_object('video', $1::bigint), 'failed') RETURNING id`, junk).Scan(&job))
	wantCode(t, a.RetryJob(ctx, adminActor(t), job), "VIDEO_RESEND")
	_, err = a.RetryFailedJobs(ctx, adminActor(t), "video_render")
	noErr(t, err)
	var st string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM jobs WHERE id=$1`, job).Scan(&st))
	if st != "failed" {
		t.Fatalf("a job with nothing to do is left: %s", st)
	}

	// not all sent in a day
	v, err := a.BeginStoreVideo(ctx, s.branchID, by, vidIn("local", 1<<30, 60, 1))
	noErr(t, err)
	late := videoPost(t, s, "没有传完", v.ID, nil)
	_, err = a.DB.Exec(ctx, `UPDATE videos SET created_at = now() - interval '25 hours' WHERE id=$1`, v.ID)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	if v := theVideo(t, by, v.ID); v.State != "failed" || v.Error != "expired" {
		t.Fatalf("a day on: %+v", v)
	}
	if n := storeNotes(t, s); len(n) == 0 || !strings.Contains(n[len(n)-1], "24 小时") {
		t.Fatalf("told: %v", n)
	}
	noErr(t, a.DeletePost(ctx, s.branchID, late))

	// its job given up by the platform
	id = send(vidClip(t, 5))
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM jobs WHERE kind='video_render' AND status='pending' AND (payload->>'video')::bigint=$1`, id).Scan(&job))
	noErr(t, a.DiscardJob(ctx, adminActor(t), job))
	if v := theVideo(t, by, id); v.State != "failed" || v.Error != "server" {
		t.Fatalf("given up: %+v", v)
	}

	// the post deleted, the video on its way is given up, unless another
	// post waits for it
	id = send(vidClip(t, 5))
	p1, p2 := videoPost(t, s, "一", id, nil), videoPost(t, s, "二", id, nil)
	noErr(t, a.DeletePost(ctx, s.branchID, p1))
	if v := theVideo(t, by, id); v.State != "rendering" {
		t.Fatalf("another post waits for it: %+v", v)
	}
	noErr(t, a.DeletePost(ctx, s.branchID, p2))
	if v := theVideo(t, by, id); v.State != "failed" || v.Error != "cancelled" {
		t.Fatalf("nobody waits for it: %+v", v)
	}
	noErr(t, a.RunJobs(ctx)) // finds nothing to do
}

// A post set for later whose video is not ready then goes out when it is;
// one changed meanwhile keeps the rules of a post still waiting.
func TestStoreVideoScheduled(t *testing.T) {
	useMem(t)
	s := newStore(t, false)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	communityRules(t, nil)
	v, err := a.BeginStoreVideo(ctx, s.branchID, by, vidIn("local", 1<<30, 3, 1))
	noErr(t, err)
	cover, err := a.AddImage(ctx, app.UploadActor{Type: "staff"}, s.branchID, realJPEG(t, 640, 360))
	noErr(t, err)
	at := time.Now().Add(2 * time.Hour)
	media := []app.PostMedia{{T: "video", Video: v.ID, Poster: cover, W: 1280, H: 720}}
	out, err := a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "晚上发", Media: media, PublishAt: &at}, uniq("k"))
	noErr(t, err)
	post := out.IDs[0]
	if st := postStatus(t, "post", post); st != "scheduled" {
		t.Fatalf("for later: %s", st)
	}
	_, err = a.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '1 second' WHERE id=$1`, post)
	noErr(t, err)
	_, err = a.PublishDuePosts(ctx)
	noErr(t, err)
	if st := postStatus(t, "post", post); st != "preparing" {
		t.Fatalf("its time came, its video did not: %s", st)
	}
	// changed while it waits: still waiting, not marked as edited
	noErr(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "晚上发，改了", Media: media}))
	if st := postStatus(t, "post", post); st != "preparing" {
		t.Fatalf("changed: %s", st)
	}
	sendPieces(t, by, v.ID, vidClip(t, 3))
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	p, err := a.PostDetail(ctx, app.PostViewer{}, post)
	noErr(t, err)
	if p.Edited || p.Body != "晚上发，改了" || p.Media[0].Poster != cover || p.Media[0].Secs != 3 {
		t.Fatalf("out: %+v", p)
	}
	// a post that is out does not take one still on its way
	w, err := a.BeginStoreVideo(ctx, s.branchID, by, vidIn("local", 1<<30, 3, 1))
	noErr(t, err)
	wantCode(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "换", Media: []app.PostMedia{{T: "video", Video: w.ID}}}), "VIDEO_NOT_READY")
	// words changed, the same video: fine
	noErr(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "又改了", Media: media}))
	// somebody else's picture is no cover
	wantCode(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "又改了", Media: []app.PostMedia{{T: "video", Video: v.ID,
		Poster: "/api/v1/images/" + strings.Repeat("ab", 16)}}}), "VALIDATION")
	noErr(t, a.CancelVideo(ctx, by, w.ID))
}
