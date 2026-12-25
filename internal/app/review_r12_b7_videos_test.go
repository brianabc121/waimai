package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review d70f746, batch 7: the long videos on the server.

// chatWith is a customer and a store that have talked, as the customer sends
// a video there.
func chatWith(t *testing.T, s *store) (cid int64, to app.ChatVideoTo) {
	t.Helper()
	cid, _ = customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	_, err := testApp.ChatSend(context.Background(), cIM, bIM, nil, app.ChatSendIn{Text: "在吗", ClientID: uniq("cv")})
	noErr(t, err)
	return cid, app.ChatVideoTo{Kind: "store", By: app.UploadActor{Type: "customer", ID: cid}, Self: cIM, Peer: bIM}
}

// failsOn makes the database refuse one change of a video, as it does while
// it is away for a moment: when is what the row must be becoming.
func failsOn(t *testing.T, id int64, when string) {
	t.Helper()
	ctx, name := context.Background(), strings.ReplaceAll(uniq("vfail"), "-", "_")
	_, err := testApp.DB.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'away for a moment'; END $$`, name))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, fmt.Sprintf(`CREATE TRIGGER %[1]s BEFORE UPDATE ON videos FOR EACH ROW WHEN (NEW.id = %[2]d AND %[3]s) EXECUTE FUNCTION %[1]s()`, name, id, when))
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.DB.Exec(ctx, fmt.Sprintf(`DROP TRIGGER %[1]s ON videos; DROP FUNCTION %[1]s()`, name))
		noErr(t, err)
	})
}

// lastTry has the job of a video run for the last time.
func lastTry(t *testing.T, id int64, kind string) {
	t.Helper()
	tag, err := testApp.DB.Exec(context.Background(), `UPDATE jobs SET attempts=4, run_at=now() WHERE kind=$2 AND status='pending' AND (payload->>'video')::bigint=$1`, id, kind)
	noErr(t, err)
	if tag.RowsAffected() != 1 {
		t.Fatalf("no %s of video %d", kind, id)
	}
}

// B49-5: the database away at the last try, wherever in the job: the video
// is not "being made" for good.
func TestReviewR12B7VideoJobsEnd(t *testing.T) {
	useMem(t)
	s := newStore(t, true)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	clip := vidClip(t, 3)

	// joined, and not written down
	v, err := a.BeginStoreVideo(ctx, by, vidIn("local", 1<<20, 3, 1))
	noErr(t, err)
	post := videoPost(t, s, "接好了没存下", v.ID, nil)
	sendPieces(t, by, v.ID, clip)
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	failsOn(t, v.ID, "NEW.made_at IS NOT NULL")
	lastTry(t, v.ID, "video_join")
	noErr(t, a.RunJobs(ctx))
	if w := theVideo(t, by, v.ID); w.State != "failed" || w.Error != "server" {
		t.Fatalf("not joined: %+v", w)
	}
	if n := storeNotes(t, s); len(n) != 1 || !strings.Contains(n[0], "接好了没存下") {
		t.Fatalf("told: %v", n)
	}
	noErr(t, a.DeletePost(ctx, s.branchID, post))

	// the model's look at it: a person looks instead
	v, err = a.BeginStoreVideo(ctx, by, vidIn("local", 1<<20, 3, 1))
	noErr(t, err)
	sendPieces(t, by, v.ID, clip)
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	failsOn(t, v.ID, "NEW.state = 'ready' AND NEW.ai_verdict <> 'error'")
	noErr(t, a.RunJobs(ctx))
	if w := theVideo(t, by, v.ID); w.State != "checking" {
		t.Fatalf("looked at: %+v", w)
	}
	lastTry(t, v.ID, "video_check")
	noErr(t, a.RunJobs(ctx))
	if w := theVideo(t, by, v.ID); w.State != "ready" {
		t.Fatalf("looked at for the last time: %+v", w)
	}
	var verdict string
	noErr(t, a.DB.QueryRow(ctx, `SELECT ai_verdict FROM videos WHERE id=$1`, v.ID).Scan(&verdict))
	if verdict != "error" {
		t.Fatalf("a person is to look: %q", verdict)
	}

	// a chat's, that could not be put down as sent
	_, to := chatWith(t, s)
	v, err = a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("cv")))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, clip)
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	failsOn(t, v.ID, "NEW.state = 'ready'")
	noErr(t, a.RunJobs(ctx))
	if w := theVideo(t, to.By, v.ID); w.State != "sending" {
		t.Fatalf("sent: %+v", w)
	}
	lastTry(t, v.ID, "video_send")
	noErr(t, a.RunJobs(ctx))
	if w := theVideo(t, to.By, v.ID); w.State != "failed" || w.Error != "server" {
		t.Fatalf("sent for the last time: %+v", w)
	}
}

// B49-7: a chat's video goes over to the file as it is under its chat's
// longest, not the plaza's.
func TestReviewR12B7ChatFileAsItIs(t *testing.T) {
	useMem(t)
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	videoRules(t, func(r *app.VideoRules) { r.MaxMins = 10 })
	_, to := chatWith(t, s)
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(20*60, 20, uniq("cv")))
	noErr(t, err)
	v, err = a.VideoToRaw(ctx, to.By, v.ID)
	noErr(t, err)
	if v.Route != "raw" {
		t.Fatalf("as it is: %+v", v)
	}
	// a post's is still the plaza's ten minutes
	by := sender(t, s)
	_, err = a.BeginStoreVideo(ctx, by, vidIn("local", 1<<30, 20*60, 20))
	wantCode(t, err, "VIDEO_LONG")
}

// B49-8: what a phone says of how it went is numbers in bounds, or nothing;
// a number the database cannot hold stopped the platform's page.
func TestReviewR12B7WhatThePhoneSays(t *testing.T) {
	useMem(t)
	s := newStore(t, false)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	communityRules(t, nil)
	for _, x := range []struct{ said, kept string }{
		{`{"x":1e400}`, `{}`},
		{`{"x":3.5,"mbps":12.5,"around":true,"name":"家里.mov"}`, `{"x": 3.5, "mbps": 12.5, "around": true}`},
		{`{"x":1e300,"mbps":-4}`, `{"x": 1000, "mbps": 0, "around": false}`},
		{`"x"`, `{}`},
	} {
		v, err := a.BeginStoreVideo(ctx, by, vidIn("local", 1<<20, 3, 1))
		noErr(t, err)
		sendPieces(t, by, v.ID, vidClip(t, 3))
		_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{Client: json.RawMessage(x.said)})
		noErr(t, err)
		var same bool
		var kept string
		noErr(t, a.DB.QueryRow(ctx, `SELECT client = $2::jsonb, client::text FROM videos WHERE id=$1`, v.ID, x.kept).Scan(&same, &kept))
		if !same {
			t.Errorf("%s is kept as %s", x.said, kept)
		}
	}
	_, err := a.VideoUseOf(ctx, 7, "Asia/Manila")
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
}

// B49-11: "不发了" pressed as it goes: either it does not go, or its sender
// is told that it went.
func TestReviewR12B7CalledOffAsItGoes(t *testing.T) {
	useMem(t)
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, to := chatWith(t, s)
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("cv")))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	// the conversation is held: the sending waits half way
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM chat_threads WHERE customer_id=$1 AND branch_id=$2 FOR UPDATE`, cid, s.branchID)
	noErr(t, err)
	ran, called := make(chan error, 1), make(chan error, 1)
	go func() { ran <- a.RunJobs(ctx) }()
	for i := 0; ; i++ {
		var waits bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM videos WHERE id=$1 AND state='sending')
			AND EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query ILIKE '%chat_threads%')`, v.ID).Scan(&waits))
		if waits {
			break
		}
		if i > 200 {
			t.Fatal("the sending does not wait")
		}
		time.Sleep(50 * time.Millisecond)
	}
	go func() { called <- a.CancelVideo(ctx, to.By, v.ID) }()
	time.Sleep(200 * time.Millisecond)
	noErr(t, tx.Rollback(ctx))
	noErr(t, <-ran)
	said := <-called
	list, _, err := a.ChatMessages(ctx, to.Peer, to.Self, app.ChatQuery{})
	noErr(t, err)
	went := false
	for _, m := range list {
		went = went || m.CustomElem != nil && strings.Contains(m.CustomElem.Data, "video")
	}
	if went {
		wantCode(t, said, "CHAT_VIDEO_SENT")
	} else {
		noErr(t, said)
	}
	if w := theVideo(t, to.By, v.ID); went != (w.State == "ready") {
		t.Fatalf("in the chat: %v; the video: %+v", went, w)
	}
	// called off before it goes, it does not
	v, err = a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("cv")))
	noErr(t, err)
	noErr(t, a.CancelVideo(ctx, to.By, v.ID))
	if w := theVideo(t, to.By, v.ID); w.State != "failed" || w.Error != "cancelled" {
		t.Fatalf("called off: %+v", w)
	}
}

// B49-12: the conversation is closed to its sender: they still find the
// video that did not go for that, and why, and put it away.
func TestReviewR12B7ShutChatSaysWhy(t *testing.T) {
	useMem(t)
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, cid := riderChatOrder(t, s)
	to := app.ChatVideoTo{Kind: "rider", Rider: app.RiderChatViewer{RiderID: s.rider1}, Order: o.ID, By: app.UploadActor{Type: "rider", ID: s.rider1}}
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("rv")))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RiderChatBlock(ctx, app.RiderChatViewer{CustomerID: cid}, o.ID, true))
	noErr(t, a.RunJobs(ctx))
	room, err := a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if !room.Off || len(room.Mine) != 1 || room.Mine[0].ID != v.ID || room.Mine[0].Error != "refused" {
		t.Fatalf("a shut chat's room: off %v, %+v", room.Off, room.Mine)
	}
	noErr(t, a.CancelVideo(ctx, to.By, v.ID))
	// nothing of theirs there: it says no as before
	_, err = a.ChatVideoRoomOf(ctx, to)
	wantCode(t, err, "RIDER_CHAT_BLOCKED")
	// and whoever has nothing to do with it still learns nothing
	other := to
	other.By.ID, other.Rider.RiderID = s.rider2, s.rider2
	if _, err = a.ChatVideoRoomOf(ctx, other); err == nil {
		t.Fatal("another rider reads the room")
	}
}

// slowly gives a piece's bytes once it is let.
type slowly struct {
	at  chan struct{}
	let chan struct{}
	r   io.Reader
	one sync.Once
}

func (s *slowly) Read(p []byte) (int, error) {
	s.one.Do(func() { close(s.at); <-s.let })
	return s.r.Read(p)
}

// B49-13: gone over to the file as it is, a piece of before still on its
// way is not taken for a piece of the new.
func TestReviewR12B7PieceOfBefore(t *testing.T) {
	for _, plain := range []bool{false, true} {
		if plain {
			testApp.UseObjects(nil)
		} else {
			useMem(t)
		}
		s := newStore(t, true)
		ctx, a := context.Background(), testApp
		_, to := chatWith(t, s)
		clip := vidClip(t, 3)
		in := chatVidIn(3, 1, uniq("cv"))
		in.Source.Size = int64(len(clip))
		v, err := a.BeginChatVideo(ctx, to, in)
		noErr(t, err)
		old := bytes.Repeat([]byte("x"), 5000)
		slow := &slowly{at: make(chan struct{}), let: make(chan struct{}), r: bytes.NewReader(old)}
		late := make(chan error, 1)
		go func() { late <- a.PutVideoPart(ctx, to.By, v.ID, app.VideoPart{N: 1, Size: int64(len(old))}, slow) }()
		<-slow.at
		_, err = a.VideoToRaw(ctx, to.By, v.ID)
		noErr(t, err)
		_, err = a.VideoParts(ctx, to.By, v.ID, []app.VideoPart{{N: 1, Size: int64(len(clip))}})
		noErr(t, err)
		close(slow.let)
		wantCode(t, <-late, "VIDEO_STATE")
		if w := theVideo(t, to.By, v.ID); len(w.Got) != 0 {
			t.Fatalf("a piece of before is one of the new (plain %v): %v", plain, w.Got)
		}
		noErr(t, a.PutVideoPart(ctx, to.By, v.ID, app.VideoPart{N: 1, Size: int64(len(clip))}, bytes.NewReader(clip)))
		_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
		noErr(t, err)
		noErr(t, a.RunJobs(ctx))
		if w := theVideo(t, to.By, v.ID); w.State != "ready" {
			t.Fatalf("sent as it is (plain %v): %+v", plain, w)
		}
	}
}

// B49-14: the clean-up of those not all sent in a day leaves one alone whose
// last piece came while it was at it.
func TestReviewR12B7SentAtTheLastMinute(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), testApp
	one, two := newStore(t, false), newStore(t, false)
	var ids [2]int64
	var by [2]app.UploadActor
	for i, s := range []*store{one, two} {
		by[i] = app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID, Branch: s.branchID}
		v, err := a.BeginStoreVideo(ctx, by[i], vidIn("local", 1<<20, 3, 1))
		noErr(t, err)
		sendPieces(t, by[i], v.ID, vidClip(t, 3))
		ids[i] = v.ID
	}
	_, err := a.DB.Exec(ctx, `UPDATE videos SET created_at = now() - interval '25 hours' WHERE id = ANY($1)`, ids[:])
	noErr(t, err)
	// the first is held, so that the clean-up stops at it with its list read
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM videos WHERE id=$1 FOR UPDATE`, ids[0])
	noErr(t, err)
	swept := make(chan error, 1)
	go func() { swept <- a.Cleanup(ctx) }()
	for i := 0; ; i++ {
		var waits bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query ILIKE '%videos%')`).Scan(&waits))
		if waits {
			break
		}
		if i > 200 {
			t.Fatal("the clean-up does not wait")
		}
		time.Sleep(50 * time.Millisecond)
	}
	_, err = a.FinishVideo(ctx, by[1], ids[1], app.VideoSent{})
	noErr(t, err)
	noErr(t, tx.Rollback(ctx))
	noErr(t, <-swept)
	if v := theVideo(t, by[0], ids[0]); v.State != "failed" || v.Error != "expired" {
		t.Fatalf("not sent in a day: %+v", v)
	}
	noErr(t, a.RunJobs(ctx))
	if v := theVideo(t, by[1], ids[1]); v.State != "ready" {
		t.Fatalf("sent at the last minute: %+v", v)
	}
}

// B49-16: no model looks at the frames: a video put into a post that is out
// goes before a person as one in a new post does.
func TestReviewR12B7NewVideoIsLookedAt(t *testing.T) {
	useMem(t)
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.SamplePct = 0 })
	out, err := a.CreatePosts(ctx, s.branchID, 0, app.PostIn{Body: "今天的菜"}, uniq("k"))
	noErr(t, err)
	post := out.IDs[0]
	if n := openCases(t, post); n != 0 {
		t.Fatalf("%d cases of a post in words", n)
	}
	v := storeVideo(t, s, "a.mov")
	noErr(t, a.EditPost(ctx, s.branchID, post, app.PostIn{Body: "今天的菜", Media: []app.PostMedia{{T: "video", Video: v.ID}}}))
	if n := openCases(t, post); n != 1 {
		t.Fatalf("%d cases once it has a video", n)
	}
	var source string
	noErr(t, a.DB.QueryRow(ctx, `SELECT sources[1] FROM moderation_cases WHERE target_kind='post' AND target_id=$1`, post).Scan(&source))
	if source != "sample" {
		t.Fatalf("put before a person as %q", source)
	}
}

// B49-17: a store's staff begin videos at the same time: the hour's number
// of a conversation holds for all of them.
func TestReviewR12B7HourForAllStaff(t *testing.T) {
	useMem(t)
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	videoRules(t, func(r *app.VideoRules) { r.Chat.HourCount = 1 })
	for range 6 {
		_, to := chatWith(t, s)
		staff := []int64{s.staff.ID, s.staff.ID + 1e9, s.staff.ID + 2e9}
		var wg sync.WaitGroup
		var mu sync.Mutex
		begun := map[int64]bool{}
		from := make(chan struct{})
		for _, id := range staff {
			wg.Go(func() {
				by := app.UploadActor{Type: "staff", ID: id, Branch: s.branchID}
				back := app.ChatVideoTo{Kind: "store", By: by, Staff: &app.ChatStaff{ID: id, Name: "店员"}, Self: to.Peer, Peer: to.Self}
				<-from
				_, err := a.BeginChatVideo(ctx, back, chatVidIn(3, 1, uniq("cv")))
				if err != nil {
					wantCode(t, err, "CHAT_TOO_FAST")
					return
				}
				mu.Lock()
				begun[id] = true
				mu.Unlock()
			})
		}
		close(from)
		wg.Wait()
		if len(begun) != 1 {
			t.Fatalf("%d begun in an hour of one", len(begun))
		}
		_, err := a.DB.Exec(ctx, `UPDATE videos SET state='failed', error='cancelled' WHERE branch_id=$1 AND state='uploading'`, s.branchID)
		noErr(t, err)
	}
}

// B49-19: the pieces kept in the database go with the video they were for,
// not a month later.
func TestReviewR12B7PiecesDoNotStay(t *testing.T) {
	testApp.UseObjects(nil)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	to := app.ChatVideoTo{Kind: "support", By: app.UploadActor{Type: "customer", ID: cid}, Self: fmt.Sprintf("c_%d", cid), Peer: app.PlatformParty}
	held := func(id int64) (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM video_parts WHERE video_id=$1 AND content IS NOT NULL`, id).Scan(&n))
		return n
	}
	begin := func() int64 {
		t.Helper()
		v, err := a.BeginChatVideo(ctx, to, chatVidIn(30, 1, uniq("nv")))
		noErr(t, err)
		chatPieces(t, to.By, v.ID, 1, bytes.Repeat([]byte("not a video "), 100))
		if held(v.ID) != 1 {
			t.Fatal("the piece is kept")
		}
		return v.ID
	}
	// left half sent, another begun a day later
	first := begin()
	_, err := a.DB.Exec(ctx, `UPDATE videos SET created_at = now() - interval '25 hours' WHERE id=$1`, first)
	noErr(t, err)
	second := begin()
	if n := held(first); n != 0 {
		t.Fatalf("%d pieces of one given up", n)
	}
	// one that is no video
	_, err = a.FinishVideo(ctx, to.By, second, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if v := theVideo(t, to.By, second); v.State != "failed" || v.Error != "bad" {
		t.Fatalf("no video: %+v", v)
	}
	noErr(t, a.Cleanup(ctx))
	if n := held(second); n != 0 {
		t.Fatalf("%d pieces of one that is no video", n)
	}
	// the server's own trouble: they stay a day, for the platform to run it again
	third := begin()
	_, err = a.DB.Exec(ctx, `UPDATE videos SET state='failed', error='server' WHERE id=$1`, third)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	if held(third) != 1 {
		t.Fatal("gone before it could be run again")
	}
	_, err = a.DB.Exec(ctx, `UPDATE videos SET created_at = now() - interval '25 hours' WHERE id=$1`, third)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	if n := held(third); n != 0 {
		t.Fatalf("%d pieces after a day", n)
	}
	// an account closed takes its own along
	fourth := begin()
	noErr(t, a.CloseAccount(ctx, cid, "注销"))
	noErr(t, a.Cleanup(ctx))
	if n := held(fourth); n != 0 {
		t.Fatalf("%d pieces of a closed account", n)
	}
}

// B28…-10: a version without a cover, gone back to, has none; it got the
// cover of now.
func TestReviewR12B7VersionWithNoCover(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", cc, uniq("没有封面的一版"))
	cover := in.Cover
	if cover == nil {
		t.Fatal("the report has a cover")
	}
	// a brief may do without one
	in.Kind, in.Cover, in.Impact = "brief", nil, nil
	in.Body = in.Body[:1]
	id, err := a.SaveNews(ctx, d, 0, in)
	noErr(t, err)
	_, err = a.PublishNews(ctx, d, id)
	noErr(t, err)
	ch := in
	ch.Cover, ch.Dek = cover, "换了导语，也加了封面"
	_, err = a.SaveNews(ctx, d, id, ch)
	noErr(t, err)
	_, err = a.UpdateNews(ctx, d, id, app.NewsUpdateIn{Note: "加封面"})
	noErr(t, err)
	art, err := a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	noErr(t, a.RestoreNewsVersion(ctx, d, id, art.Versions[len(art.Versions)-1].ID, 0))
	art, err = a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if art.Pending == nil || art.Pending.Dek != in.Dek || art.Pending.Cover != nil || art.Cover == nil {
		t.Fatalf("gone back to: %+v", art.Pending)
	}
}

// F22-33: the last seven days are today and the six before it, as the days
// under them are drawn: one of the evening a week ago is in neither.
func TestReviewR12B7UseIsOfWholeDays(t *testing.T) {
	useMem(t)
	s := newStore(t, true)
	ctx, a, by := context.Background(), testApp, sender(t, s)
	in := func(at string) (n, drawn int) {
		t.Helper()
		v, err := a.BeginStoreVideo(ctx, by, vidIn("local", 1<<20, 4, 1))
		noErr(t, err)
		// that many minutes before the first day begins, or after
		_, err = a.DB.Exec(ctx, `UPDATE videos SET state='failed', error='cancelled',
			created_at=((now() AT TIME ZONE 'Asia/Manila')::date - 6)::timestamp AT TIME ZONE 'Asia/Manila' + $2::interval WHERE id=$1`, v.ID, at)
		noErr(t, err)
		u, err := a.VideoUseOf(ctx, 7, "Asia/Manila")
		noErr(t, err)
		for _, d := range u.ByDay {
			drawn += d.N
		}
		return u.Store + u.Customer, drawn
	}
	was, _ := in("-1 day")
	if n, drawn := in("-1 minute"); n != was || n != drawn {
		t.Fatalf("a minute before the first of the seven days: %d, then %d, and %d in the days", was, n, drawn)
	}
	if n, drawn := in("1 minute"); n != was+1 || n != drawn {
		t.Fatalf("a minute into it: %d, then %d, and %d in the days", was, n, drawn)
	}
}
