package app_test

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The videos of the conversations of two people (docs/CHAT_VIDEO_DESIGN.md
// §8, §11, 第 2 批): a private chat of two group mates, a listing's and an
// application's. A video goes in as a message of kind 'video'; whoever never
// wrote to its sender gets it covered (陌生人先模糊); its file opens for the
// two sides, for the platform only once reported; whatever stops a message
// stops it.

// dealVideo sends a short video into a conversation of two people as its
// page does, and answers it once the server tried to send it.
func dealVideo(t *testing.T, to app.ChatVideoTo, client string) *app.VideoView {
	t.Helper()
	ctx := context.Background()
	v, err := testApp.BeginChatVideo(ctx, to, chatVidIn(3, 1, client))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	_, err = testApp.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, testApp.RunJobs(ctx))
	return theVideo(t, to.By, v.ID)
}

// dealVideoMsg is the message that carried a video, as a side reads it.
func dealVideoMsg(t *testing.T, list []app.DealMessage, v *app.VideoView) app.DealMessage {
	t.Helper()
	if v.Chat == nil || v.Chat.Message == "" {
		t.Fatalf("not sent: %+v", v)
	}
	for _, m := range list {
		if strconv.FormatInt(m.ID, 10) == v.Chat.Message {
			if m.Kind != "video" {
				t.Fatalf("the message: %+v", m)
			}
			return m
		}
	}
	t.Fatalf("message %s not read", v.Chat.Message)
	return app.DealMessage{}
}

func customerTo(kind string, who, thread int64) app.ChatVideoTo {
	return app.ChatVideoTo{Kind: kind, By: app.UploadActor{Type: "customer", ID: who}, Deal: app.DealParty{CustomerID: who}, Thread: thread}
}

// Two group mates: a video goes as one of the few first messages, comes
// covered to the one who never wrote, opens for the two only (and for the
// platform once reported); a block stops one on its way.
func TestChatVideoMemberChat(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat := old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	thread := dmStart(t, ann, bob)
	noErr(t, dmSay(ann, thread, "你好"))
	to := customerTo("member", ann, thread)

	// not one of theirs, or not this kind: no such conversation
	_, err := a.ChatVideoRoomOf(ctx, customerTo("member", cat, thread))
	wantCode(t, err, "DEAL_NOT_FOUND")
	_, err = a.ChatVideoRoomOf(ctx, customerTo("listing", ann, thread))
	wantCode(t, err, "DEAL_NOT_FOUND")
	// words only until bob takes the chat (docs/CONTACTS_DESIGN.md LX19)
	_, err = a.ChatVideoRoomOf(ctx, to)
	wantCode(t, err, "DM_TEXT_ONLY")
	_, err = a.BeginChatVideo(ctx, to, chatVidIn(3, 1, "dmv0"))
	wantCode(t, err, "DM_TEXT_ONLY")
	noErr(t, a.TakeDM(ctx, bob, thread))
	room, err := a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if room.Off || room.MaxSecs != 1800 || room.HourLeft != 5 {
		t.Fatalf("room: %+v", room)
	}

	one := dealVideo(t, to, "dmv1")
	if one.State != "ready" {
		t.Fatalf("sent: %+v", one)
	}
	// bob never wrote: covered for him, not for ann
	dv, err := a.DMOf(ctx, bob, thread, 0)
	noErr(t, err)
	m := dealVideoMsg(t, dv.Messages, one)
	var data struct {
		Token string `json:"token"`
		Sec   int    `json:"sec"`
		W     int    `json:"w"`
		Size  int64  `json:"size"`
	}
	noErr(t, json.Unmarshal(m.Data, &data))
	if !m.Blur || m.Mine || data.Token == "" || data.Sec != 3 || data.W != 320 || data.Size <= 0 || !dv.Video {
		t.Fatalf("bob reads: %+v %+v", m, data)
	}
	dv, err = a.DMOf(ctx, ann, thread, 0)
	noErr(t, err)
	if m := dealVideoMsg(t, dv.Messages, one); m.Blur || !m.Mine {
		t.Fatalf("ann reads her own: %+v", m)
	}
	if row := dmRowOf(t, bob, thread); row == nil || row.DM == nil || row.DM.LastText != "[video]" {
		t.Fatalf("bob's inbox: %+v", row)
	}

	// the file: the two of them, not a third, not the platform yet
	_, err = a.OpenChatMediaFor(ctx, data.Token, app.FileViewer{CustomerID: bob})
	noErr(t, err)
	_, err = a.OpenChatMediaFor(ctx, data.Token, app.FileViewer{CustomerID: ann})
	noErr(t, err)
	_, err = a.OpenChatMediaFor(ctx, data.Token, app.FileViewer{CustomerID: cat})
	wantCode(t, err, "NOT_FOUND")
	_, err = a.OpenChatMediaFor(ctx, data.Token, app.FileViewer{Platform: true})
	wantCode(t, err, "NOT_FOUND")

	// bob answers: the next one shows, the first stays covered until tapped
	noErr(t, dmSay(bob, thread, "收到"))
	two := dealVideo(t, to, "dmv2")
	dv, err = a.DMOf(ctx, bob, thread, 0)
	noErr(t, err)
	if !dealVideoMsg(t, dv.Messages, one).Blur || dealVideoMsg(t, dv.Messages, two).Blur {
		t.Fatal("covered: the one before bob wrote only")
	}

	// reported as a video not fit: the platform opens it now, and sees it with the report
	noErr(t, a.ReportHire(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "deal", ID: m.ID, Reason: "video"}))
	_, err = a.OpenChatMediaFor(ctx, data.Token, app.FileViewer{Platform: true})
	noErr(t, err)
	mc, err := modContentOf(t, "deal", m.ID)
	noErr(t, err)
	if len(mc.Media) != 1 || mc.Media[0].T != "video" || mc.Media[0].URL != "/api/v1/chat-media/"+data.Token || mc.Media[0].Secs != 3 {
		t.Fatalf("what the platform sees: %+v", mc.Media)
	}
	// the one not reported stays the two's
	var tok2 string
	noErr(t, a.DB.QueryRow(ctx, `SELECT data->>'token' FROM deal_messages WHERE id=$1`, dealVideoMsg(t, dv.Messages, two).ID).Scan(&tok2))
	_, err = a.OpenChatMediaFor(ctx, tok2, app.FileViewer{Platform: true})
	wantCode(t, err, "NOT_FOUND")

	// taken back within 15 minutes
	noErr(t, a.DealRecall(ctx, app.DealParty{CustomerID: ann}, thread, dealVideoMsg(t, dv.Messages, two).ID))

	// blocked meanwhile: it does not go, and its sender is told
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(3, 1, "dmv3"))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	noErr(t, a.BlockDM(ctx, bob, thread, true))
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if v = theVideo(t, to.By, v.ID); v.State != "failed" || v.Error != "refused" || v.Chat.Why != "DEAL_BLOCKED" {
		t.Fatalf("blocked on its way: %+v", v)
	}
	// and a new one does not begin
	_, err = a.BeginChatVideo(ctx, to, chatVidIn(3, 1, "dmv4"))
	wantCode(t, err, "DEAL_BLOCKED")
}

// A listing's conversation: the buyer's video comes covered to a seller who
// never wrote; the seller's comes plain to the buyer, who wrote first.
// Covering is the platform's to switch off.
func TestChatVideoListingDeal(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	m := newMarket(t)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.DealsDayNoOrder = 0, 0, 2 })
	seller := m.seller(t)
	pram := m.list(t, seller, "婴儿推车")
	buyer, _ := customer(t)
	st, err := a.StartListingDeal(ctx, buyer, pram.ID, app.DealIn{Body: "还在吗？", ClientID: "c1"})
	noErr(t, err)

	mine := dealVideo(t, customerTo("listing", buyer, st.ID), "lv1")
	theirs := dealVideo(t, customerTo("listing", seller, st.ID), "lv2")
	ld, err := a.ListingDealOf(ctx, seller, st.ID, 0)
	noErr(t, err)
	if !dealVideoMsg(t, ld.Messages, mine).Blur || dealVideoMsg(t, ld.Messages, theirs).Blur {
		t.Fatal("the seller: the buyer's covered, their own not")
	}
	ld, err = a.ListingDealOf(ctx, buyer, st.ID, 0)
	noErr(t, err)
	if dealVideoMsg(t, ld.Messages, theirs).Blur {
		t.Fatal("the buyer wrote first: the seller's is plain")
	}
	// someone else's conversation takes none of theirs
	other, _ := customer(t)
	_, err = a.BeginChatVideo(ctx, customerTo("listing", other, st.ID), chatVidIn(3, 1, "lv3"))
	wantCode(t, err, "DEAL_NOT_FOUND")

	videoRules(t, func(r *app.VideoRules) {
		k := r.Chat.Kinds["listing"]
		k.Blur = false
		r.Chat.Kinds["listing"] = k
	})
	ld, err = a.ListingDealOf(ctx, seller, st.ID, 0)
	noErr(t, err)
	if dealVideoMsg(t, ld.Messages, mine).Blur {
		t.Fatal("covering switched off")
	}
	// the daily clean-up keeps a sent video's file as long as the rules say,
	// not the day a recording never sent is kept
	peer := "d_" + strconv.FormatInt(st.ID, 10)
	_, err = a.DB.Exec(ctx, `UPDATE chat_media SET created_at = now() - interval '2 days' WHERE peer = $1`, peer)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	if n := countOf(t, `SELECT count(*) FROM chat_media WHERE peer = $1 AND kind = 'video'`, peer); n != 2 {
		t.Fatalf("the clean-up took sent videos: %d left", n)
	}
	// a kind switched off takes none
	videoRules(t, func(r *app.VideoRules) {
		k := r.Chat.Kinds["listing"]
		k.On = false
		r.Chat.Kinds["listing"] = k
	})
	_, err = a.BeginChatVideo(ctx, customerTo("listing", buyer, st.ID), chatVidIn(3, 1, "lv4"))
	wantCode(t, err, "CHAT_VIDEO_OFF")
}

// An application: the store's people who hire send for the store, out of
// the store's day; the applicant reached out first, so the store's video is
// plain to them, while theirs comes covered to a store that never wrote.
func TestChatVideoApplication(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	job := postJob(t, s, waiterJob())
	cust := seeker(t)
	applied, err := a.Apply(ctx, cust, job.ID, app.ApplyIn{PermitOK: true}, uniq("k"))
	noErr(t, err)
	owner := hireOwner(t, s)
	store := app.DealParty{BranchID: s.branchID, UserID: owner.ID}
	storeTo := app.ChatVideoTo{Kind: "application", By: app.UploadActor{Type: "staff", ID: owner.ID, Branch: s.branchID}, Deal: store, Thread: applied.ThreadID}

	theirs := dealVideo(t, customerTo("application", cust, applied.ThreadID), "av1")
	room, err := a.ChatVideoRoomOf(ctx, storeTo)
	noErr(t, err)
	if room.DaySecs != 300*60 {
		t.Fatalf("the store's day: %+v", room)
	}
	ours := dealVideo(t, storeTo, "av2")
	dv, err := a.DealOf(ctx, store, applied.ThreadID, 0)
	noErr(t, err)
	if !dealVideoMsg(t, dv.Messages, theirs).Blur || dealVideoMsg(t, dv.Messages, ours).Blur {
		t.Fatal("the store: the applicant's covered until it wrote")
	}
	dv, err = a.DealOf(ctx, app.DealParty{CustomerID: cust}, applied.ThreadID, 0)
	noErr(t, err)
	if dealVideoMsg(t, dv.Messages, ours).Blur {
		t.Fatal("the applicant reached out first: the store's is plain")
	}
	// the store answered: the application is being talked about
	if st := mustApplication(t, applied.ID); st != "talking" {
		t.Fatalf("status %s", st)
	}
	// another store's people see no such conversation
	other := hiringStore(t, newHirePlace(), uniq("city"))
	oo := hireOwner(t, other)
	_, err = a.ChatVideoRoomOf(ctx, app.ChatVideoTo{Kind: "application", By: app.UploadActor{Type: "staff", ID: oo.ID, Branch: other.branchID},
		Deal: app.DealParty{BranchID: other.branchID, UserID: oo.ID}, Thread: applied.ThreadID})
	wantCode(t, err, "DEAL_NOT_FOUND")
}
