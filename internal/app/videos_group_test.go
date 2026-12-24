package app_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The videos of the groups (docs/CHAT_VIDEO_DESIGN.md §8, §11, 第 2 批②):
// a group customers made and a store's customer group. The model looks at a
// member's video before it goes (先看画面): one it says breaks the rules
// stays with its sender, who may appeal; one it is unsure of goes out and
// waits for the platform; with the review or the kind's switch off a video
// goes as it is. The file opens for the sender, the members once it is
// out, the store's staff of its own group, and the platform when it looks.

// groupVideo sends a short video named name into a group as its page does,
// and answers it once the server tried to send it.
func groupVideo(t *testing.T, to app.ChatVideoTo, name, client string) *app.VideoView {
	t.Helper()
	ctx := context.Background()
	in := chatVidIn(3, 1, client)
	in.Source.Name = name
	v, err := testApp.BeginChatVideo(ctx, to, in)
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	_, err = testApp.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, testApp.RunJobs(ctx))
	return theVideo(t, to.By, v.ID)
}

// groupVideoMsg is the message that carried a video, as a reader sees it
// (nil: they do not).
func groupVideoMsg(t *testing.T, page *app.GroupView, v *app.VideoView) *app.GroupMsg {
	t.Helper()
	if v.Chat == nil || v.Chat.Message == "" {
		t.Fatalf("not sent: %+v", v)
	}
	id, err := strconv.ParseInt(v.Chat.Message, 10, 64)
	noErr(t, err)
	m := seesMsg(page, id)
	if m != nil && (m.Kind != "video" || m.Video == nil) {
		t.Fatalf("the message: %+v", m)
	}
	return m
}

func memberTo(kind string, who, gid int64) app.ChatVideoTo {
	return app.ChatVideoTo{Kind: kind, By: app.UploadActor{Type: "customer", ID: who}, Group: gid}
}

// mayPlay: whether a viewer opens a video's file.
func mayPlay(t *testing.T, token string, v app.FileViewer) bool {
	t.Helper()
	_, err := testApp.OpenChatMediaFor(context.Background(), token, v)
	if err != nil && err != app.ErrNotFound {
		t.Fatalf("opening %s: %v", token, err)
	}
	return err == nil
}

func videoToken(src string) string { return src[len("/api/v1/chat-media/"):] }

// A group customers made: what the model lets out goes; what it says breaks
// the rules stays with the sender until an appeal and the platform let it
// out; what it is unsure of goes and waits for the platform; the review off
// or the kind not looked at, a video goes as it is.
func TestChatVideoOwnGroup(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	ownRules(t, nil)
	more := func(r *app.VideoRules) { r.Chat.HourCount = 20 }
	videoRules(t, more)
	ann, bob, cat := old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	to := memberTo("own", ann, gid)

	// not a member, or not this kind: no
	_, err := a.ChatVideoRoomOf(ctx, memberTo("own", cat, gid))
	wantCode(t, err, "NOT_MEMBER")
	_, err = a.ChatVideoRoomOf(ctx, memberTo("fan", ann, gid))
	wantCode(t, err, "NOT_FOUND")
	room, err := a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if room.Off || room.MaxSecs != 1800 {
		t.Fatalf("room: %+v", room)
	}

	// let out: the members see it and play it, nobody else
	ok := groupVideo(t, to, "clip.mov", "gv1")
	if ok.State != "ready" {
		t.Fatalf("sent: %+v", ok)
	}
	m := groupVideoMsg(t, groupPage(t, bob, gid), ok)
	if m == nil || m.Status != "published" || m.Video.Sec != 3 || m.Video.W != 320 || m.Video.Held != nil || m.Video.Poster != m.Video.Src+"/poster" {
		t.Fatalf("bob reads: %+v %+v", m, m.Video)
	}
	if mine, _ := a.MyGroups(ctx, bob); mine[0].LastKind != "video" {
		t.Fatalf("the list: %+v", mine[0])
	}
	tok := videoToken(m.Video.Src)
	if !mayPlay(t, tok, app.FileViewer{CustomerID: bob}) || !mayPlay(t, tok, app.FileViewer{CustomerID: ann}) ||
		mayPlay(t, tok, app.FileViewer{CustomerID: cat}) || mayPlay(t, tok, app.FileViewer{Platform: true}) {
		t.Fatal("who plays a video that went out")
	}

	// the model says it breaks the rules: it stays with ann, saying why
	bad := groupVideo(t, to, "stubviolation.mov", "gv2")
	if bad.State != "ready" {
		t.Fatalf("kept: %+v", bad)
	}
	if groupVideoMsg(t, groupPage(t, bob, gid), bad) != nil {
		t.Fatal("bob sees a video the model held")
	}
	held := groupVideoMsg(t, groupPage(t, ann, gid), bad)
	if held == nil || held.Status != "pending" || held.Video.Held == nil || held.Video.Held.Why != "测试：违规" || held.Video.Held.Rule != 1 ||
		len(held.Video.Held.Marks) != 1 || held.Video.Held.Appealed {
		t.Fatalf("ann reads: %+v %+v", held, held.Video)
	}
	btok := videoToken(held.Video.Src)
	if !mayPlay(t, btok, app.FileViewer{CustomerID: ann}) || mayPlay(t, btok, app.FileViewer{CustomerID: bob}) ||
		mayPlay(t, btok, app.FileViewer{Platform: true}) {
		t.Fatal("who plays a held video")
	}
	// nobody reports it: nobody sees it
	err = a.ReportInGroup(ctx, bob, gid, app.GroupReportIn{Seq: held.Seq, Reason: "video"})
	wantCode(t, err, "NOT_FOUND")
	// ann appeals: the platform looks, and plays it
	wantCode(t, a.AppealGroupVideo(ctx, bob, gid, held.Seq, "不是我的"), "NOT_FOUND")
	wantCode(t, a.AppealGroupVideo(ctx, ann, gid, m.Seq, "放出来"), "NOT_FOUND")
	noErr(t, a.AppealGroupVideo(ctx, ann, gid, held.Seq, "这是我们聚餐拍的"))
	wantCode(t, a.AppealGroupVideo(ctx, ann, gid, held.Seq, "再看看"), "APPEALED")
	if h := groupVideoMsg(t, groupPage(t, ann, gid), bad); !h.Video.Held.Appealed {
		t.Fatalf("appealed: %+v", h.Video.Held)
	}
	cid := openCaseOf(t, "gmsg", held.ID)
	var sources []string
	var verdict, reason string
	noErr(t, a.DB.QueryRow(ctx, `SELECT sources, ai_verdict, ai_reason FROM moderation_cases WHERE id=$1`, cid).Scan(&sources, &verdict, &reason))
	if len(sources) != 1 || sources[0] != "appeal" || verdict != "violation" || reason != "视频：测试：违规；0:01 测试：违规\n申诉：这是我们聚餐拍的" {
		t.Fatalf("the case: %v %s %q", sources, verdict, reason)
	}
	if !mayPlay(t, btok, app.FileViewer{Platform: true}) {
		t.Fatal("the platform plays an appealed video")
	}
	content, err := modContentOf(t, "gmsg", held.ID)
	noErr(t, err)
	if len(content.Media) != 1 || content.Media[0].T != "video" || content.Media[0].URL != held.Video.Src || content.Media[0].Secs != 3 {
		t.Fatalf("the queue shows: %+v", content.Media)
	}
	// let out: bob sees and plays it now
	noErr(t, a.DecideCase(ctx, adminActor(t), cid, app.DecideIn{Decision: "keep"}))
	if now := groupVideoMsg(t, groupPage(t, bob, gid), bad); now == nil || now.Status != "published" || now.Video.Held != nil {
		t.Fatalf("let out: %+v", now)
	}
	if !mayPlay(t, btok, app.FileViewer{CustomerID: bob}) {
		t.Fatal("bob plays what the platform let out")
	}
	// another kept back: its sender deletes it, however long after
	gone := groupVideo(t, to, "stubviolation-2.mov", "gv6")
	gm := groupVideoMsg(t, groupPage(t, ann, gid), gone)
	_, err = a.DB.Exec(ctx, `UPDATE chat_group_messages SET created_at = now() - interval '1 day' WHERE id=$1`, gm.ID)
	noErr(t, err)
	noErr(t, a.GroupRecall(ctx, ann, gid, gm.Seq))
	for _, x := range groupPage(t, ann, gid).Messages {
		if x.Seq == gm.Seq && x.Kind != "deleted" {
			t.Fatalf("deleted: %+v", x)
		}
	}

	// unsure: out, and in the platform's queue
	unsure := groupVideo(t, to, "stubsuspect.mov", "gv3")
	um := groupVideoMsg(t, groupPage(t, bob, gid), unsure)
	if um == nil || um.Status != "published" {
		t.Fatalf("unsure: %+v", um)
	}
	ucid := openCaseOf(t, "gmsg", um.ID)
	noErr(t, a.DB.QueryRow(ctx, `SELECT sources, ai_verdict FROM moderation_cases WHERE id=$1`, ucid).Scan(&sources, &verdict))
	if len(sources) != 1 || sources[0] != "ai" || verdict != "suspect" || !mayPlay(t, videoToken(um.Video.Src), app.FileViewer{Platform: true}) {
		t.Fatalf("the unsure case: %v %s", sources, verdict)
	}

	// reported as not their own, or as not fit: a video's reasons
	noErr(t, a.ReportInGroup(ctx, bob, gid, app.GroupReportIn{Seq: m.Seq, Reason: "copied"}))
	noErr(t, a.ReportInGroup(ctx, bob, gid, app.GroupReportIn{Seq: m.Seq, Reason: "video"}))
	if !mayPlay(t, tok, app.FileViewer{Platform: true}) {
		t.Fatal("the platform plays a reported video")
	}
	t1, err := say(bob, gid, "好的")
	noErr(t, err)
	err = a.ReportInGroup(ctx, ann, gid, app.GroupReportIn{Seq: t1.Seq, Reason: "copied"})
	wantCode(t, err, "VALIDATION")

	// the kind not looked at, or the review off: a video goes as it is
	videoRules(t, func(r *app.VideoRules) { more(r); k := r.Chat.Kinds["own"]; k.Look = false; r.Chat.Kinds["own"] = k })
	plain := groupVideo(t, to, "stubviolation.mov", "gv4")
	if pm := groupVideoMsg(t, groupPage(t, bob, gid), plain); pm == nil || pm.Status != "published" {
		t.Fatalf("not looked at: %+v", pm)
	}
	videoRules(t, more)
	communityRules(t, nil)
	plain = groupVideo(t, to, "stubviolation.mov", "gv5")
	if pm := groupVideoMsg(t, groupPage(t, bob, gid), plain); pm == nil || pm.Status != "published" {
		t.Fatalf("the review off: %+v", pm)
	}

	// a page never sends a video itself
	_, err = a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "video"})
	wantCode(t, err, "VALIDATION")

	// the numbers of the day: a held one, an unsure one, by kind
	use, err := a.ChatVideoUseOf(ctx)
	noErr(t, err)
	var own *app.ChatVideoUseKind
	for i := range use.Kinds {
		if use.Kinds[i].Kind == "own" {
			own = &use.Kinds[i]
		}
	}
	if own == nil || own.Ready < 5 || own.Held < 1 || own.Doubt < 1 || own.Pass < 1 || own.Unlooked < 2 || own.Local < 5 || own.Mins <= 0 ||
		use.All.N < own.N {
		t.Fatalf("the numbers: %+v %+v", own, use.All)
	}

	// the daily clean-up: a sent video's file stays the days the rules say,
	// not the day of one never sent; past them it goes, but for those the
	// platform still deals with (the unsure one, the reported one)
	peer := "g_" + strconv.FormatInt(gid, 10)
	_, err = a.DB.Exec(ctx, `UPDATE chat_media SET created_at = now() - interval '2 days' WHERE peer = $1`, peer)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	if n := countOf(t, `SELECT count(*) FROM chat_media WHERE peer = $1 AND kind = 'video'`, peer); n != 6 {
		t.Fatalf("a day on, the clean-up left %d videos", n)
	}
	_, err = a.DB.Exec(ctx, `UPDATE chat_media SET created_at = now() - interval '200 days' WHERE peer = $1`, peer)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	page := groupPage(t, bob, gid)
	if x := groupVideoMsg(t, page, plain); !x.Video.Gone || x.Video.Src != "" {
		t.Fatalf("expired: %+v", x.Video)
	}
	if x := groupVideoMsg(t, page, unsure); x.Video.Gone {
		t.Fatalf("the platform still deals with it: %+v", x.Video)
	}
}

// A store's customer group: a member's video is looked at as in a group
// customers made; the store's own goes as it is; its staff play the
// members' videos, another store's do not.
func TestChatVideoFanGroup(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	groupRules(t, nil)
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)

	_, err := a.ChatVideoRoomOf(ctx, memberTo("own", ann, gid))
	wantCode(t, err, "NOT_FOUND")
	mine := groupVideo(t, memberTo("fan", ann, gid), "clip.mov", "fv1")
	m := groupVideoMsg(t, groupPage(t, bob, gid), mine)
	if m == nil || m.Status != "published" || m.Who.Kind != "customer" {
		t.Fatalf("bob reads: %+v", m)
	}
	tok := videoToken(m.Video.Src)
	if !mayPlay(t, tok, app.FileViewer{Staff: owner}) {
		t.Fatal("the store plays a video in its group")
	}
	other := newStore(t, false)
	if mayPlay(t, tok, app.FileViewer{Staff: userByLogin(t, other.ownerName)}) {
		t.Fatal("another store plays it")
	}
	held := groupVideo(t, memberTo("fan", ann, gid), "stubviolation.mov", "fv2")
	if groupVideoMsg(t, groupPage(t, bob, gid), held) != nil {
		t.Fatal("bob sees a held video")
	}
	if hm := groupVideoMsg(t, groupPage(t, ann, gid), held); hm == nil || hm.Status != "pending" || hm.Video.Held == nil {
		t.Fatalf("ann reads: %+v", hm)
	}
	if mayPlay(t, videoToken(groupVideoMsg(t, groupPage(t, ann, gid), held).Video.Src), app.FileViewer{Staff: owner}) {
		t.Fatal("the store plays a held video")
	}

	// the store's own: not looked at
	staff := app.ChatVideoTo{Kind: "fan", By: app.UploadActor{Type: "staff", ID: owner.ID, Branch: s.branchID}, Staff: app.ChatStaffOf(owner),
		Group: gid, User: owner}
	sv := groupVideo(t, staff, "stubviolation.mov", "fv3")
	sm := groupVideoMsg(t, groupPage(t, bob, gid), sv)
	if sm == nil || sm.Status != "published" || sm.Who.Kind != "staff" {
		t.Fatalf("the store's: %+v", sm)
	}
	// not the store's group, or a group customers made: none of its
	theirs := staff
	theirs.By.Branch, theirs.User = other.branchID, userByLogin(t, other.ownerName)
	_, err = a.ChatVideoRoomOf(ctx, theirs)
	wantCode(t, err, "NOT_FOUND")
	ownGid := ownGroup(t, old(t))
	ownTo := staff
	ownTo.Group = ownGid
	_, err = a.ChatVideoRoomOf(ctx, ownTo)
	wantCode(t, err, "NOT_FOUND")
}
