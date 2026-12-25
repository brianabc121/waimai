package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// The videos of the chats (docs/CHAT_VIDEO_DESIGN.md): the posts' way of a
// long video, each piece sealed here on its way, the video kept sealed with
// the conversation's files and sent into it by the server.

// chatPieces sends pieces as a page does to a chat: each through this server.
func chatPieces(t *testing.T, by app.UploadActor, id int64, from int, pieces ...[]byte) {
	t.Helper()
	ctx := context.Background()
	for i, b := range pieces {
		n := from + i
		tk, err := testApp.VideoParts(ctx, by, id, []app.VideoPart{{N: n, Size: int64(len(b))}})
		noErr(t, err)
		if tk[0].Done {
			continue
		}
		if tk[0].Mode != "proxy" {
			t.Fatalf("a chat's piece goes through the server: %+v", tk[0])
		}
		noErr(t, testApp.PutVideoPart(ctx, by, id, app.VideoPart{N: n, Size: int64(len(b))}, bytes.NewReader(b)))
	}
}

func chatVidIn(secs float64, parts int, client string) app.ChatVideoIn {
	return app.ChatVideoIn{VideoIn: vidIn("local", 40<<20, secs, parts), ClientID: client}
}

// videoCard is the video card of a chat's message, as the page reads it.
func videoCard(t *testing.T, w app.ChatWire) map[string]any {
	t.Helper()
	if w.CustomElem == nil {
		t.Fatalf("not a card: %+v", w)
	}
	var outer struct {
		Data string `json:"data"`
	}
	noErr(t, json.Unmarshal([]byte(w.CustomElem.Data), &outer))
	card := map[string]any{}
	if outer.Data != "" {
		noErr(t, json.Unmarshal([]byte(outer.Data), &card))
	} else {
		noErr(t, json.Unmarshal([]byte(w.CustomElem.Data), &card))
	}
	return card
}

// A customer sends the store a video of two minutes' pieces: each piece is
// sealed in the bucket, it goes once "send" is pressed and the last piece is
// here, the store reads it in ranges; nobody else has it.
func TestChatVideoStoreChat(t *testing.T) {
	m := useMem(t)
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	_, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "在吗", ClientID: uniq("cv")})
	noErr(t, err)
	to := app.ChatVideoTo{Kind: "store", By: app.UploadActor{Type: "customer", ID: cid}, Self: cIM, Peer: bIM}
	one, two := vidClip(t, 3), vidClip(t, 2)

	room, err := a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	// a customer who signed up today: half an hour a day (§12)
	if !room.On || room.Plain || room.Off || room.MaxSecs != 1800 || room.DaySecs != 1800 || room.LeftSecs != 1800 || room.HourLeft != 5 ||
		room.Open != nil || len(room.Mine) != 0 {
		t.Fatalf("room: %+v", room)
	}
	client := uniq("cvid")
	in := chatVidIn(70, 2, client)
	v, err := a.BeginChatVideo(ctx, to, in)
	noErr(t, err)
	if v.State != "uploading" || v.Parts != 2 || v.Chat == nil || v.Chat.Kind != "store" || v.Chat.Peer != bIM || v.Chat.ClientID != client ||
		v.Chat.Asked || v.URL != "" {
		t.Fatalf("begun: %+v %+v", v, v.Chat)
	}
	chatPieces(t, to.By, v.ID, 1, one)
	// sealed where it waits, never as it was sent
	var token string
	noErr(t, a.DB.QueryRow(ctx, `SELECT token FROM videos WHERE id=$1`, v.ID).Scan(&token))
	held, err := m.Get(ctx, storage.Private, storage.TmpPrefix+"c"+token+"/local/1.bin", 64<<20, "")
	noErr(t, err)
	if !app.IsSealedFile(held) || bytes.Contains(held, one[:64]) || bytes.Contains(held, one[len(one)-64:]) {
		t.Fatalf("the piece in the bucket: %d bytes", len(held))
	}
	// a piece straight to the bucket is not taken
	wantCode(t, a.VideoPartDone(ctx, to.By, v.ID, 1), "VALIDATION")

	// "send" before the last piece: it waits for it
	v, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	if v.State != "uploading" || !v.Chat.Asked {
		t.Fatalf("asked: %+v", v)
	}
	room, err = a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if room.Open == nil || room.Open.ID != v.ID || len(room.Mine) != 1 || room.Mine[0].ID != v.ID || room.HourLeft != 4 {
		t.Fatalf("room with one on its way: %+v", room)
	}
	// the same file picked again goes on with it; another waits
	_, err = a.BeginChatVideo(ctx, to, chatVidIn(70, 2, uniq("other")))
	wantCode(t, err, "VIDEO_BUSY")
	in.ClientID = uniq("other")
	again, err := a.BeginChatVideo(ctx, to, in)
	noErr(t, err)
	if again.ID != v.ID || len(again.Got) != 1 || again.Chat.ClientID != client {
		t.Fatalf("picked again: %+v", again)
	}
	// nobody else has it
	other, _ := customer(t)
	_, err = a.Video(ctx, app.UploadActor{Type: "customer", ID: other}, v.ID)
	wantCode(t, err, "VIDEO_NOT_FOUND")
	wantCode(t, a.PutVideoPart(ctx, app.UploadActor{Type: "customer", ID: other}, v.ID, app.VideoPart{N: 2, Size: int64(len(two))}, bytes.NewReader(two)),
		"VIDEO_NOT_FOUND")

	chatPieces(t, to.By, v.ID, 2, two)
	v = theVideo(t, to.By, v.ID)
	if v.State != "joining" {
		t.Fatalf("handed over with its last piece: %+v", v)
	}
	noErr(t, a.RunJobs(ctx))
	v = theVideo(t, to.By, v.ID)
	if v.State != "ready" || v.W != 320 || v.H != 180 || v.Secs < 4.8 || v.Secs > 5.2 || v.Chat.Message == "" {
		t.Fatalf("made and sent: %+v %+v", v, v.Chat)
	}
	if n := vidStored(t, m, storage.Private, storage.TmpPrefix+"c"+token); n != 0 {
		t.Fatalf("%d pieces left", n)
	}

	// in the conversation, from the customer, for both sides
	list, _, err := a.ChatMessages(ctx, bIM, cIM, app.ChatQuery{})
	noErr(t, err)
	last := list[len(list)-1]
	card := videoCard(t, last)
	if last.SendID != cIM || last.ClientMsgID != client || card["t"] != "video" || card["sec"] != float64(5) || card["w"] != float64(320) ||
		card["h"] != float64(180) || card["size"] != float64(v.Size) {
		t.Fatalf("the store reads: %+v %v", last, card)
	}
	file := card["token"].(string)
	f, err := a.OpenChatMediaFor(ctx, file, app.FileViewer{CustomerID: cid})
	noErr(t, err)
	whole, err := io.ReadAll(f)
	noErr(t, err)
	if int64(len(whole)) != v.Size || string(whole[4:8]) != "ftyp" {
		t.Fatalf("read whole: %d bytes, %q", len(whole), whole[4:8])
	}
	// a range, as a player asks for it
	f, err = a.OpenChatMedia(ctx, file)
	noErr(t, err)
	at := int64(len(whole) / 2)
	_, err = f.Seek(at, io.SeekStart)
	noErr(t, err)
	part := make([]byte, 70000)
	n, err := io.ReadFull(f, part)
	if err != nil && err != io.ErrUnexpectedEOF {
		t.Fatal(err)
	}
	if !bytes.Equal(part[:n], whole[at:at+int64(n)]) {
		t.Fatal("a range reads what the whole has there")
	}
	// kept sealed in the bucket
	var key string
	noErr(t, a.DB.QueryRow(ctx, `SELECT u.key FROM chat_media c JOIN uploads u ON u.token = c.object WHERE c.token=$1 AND c.content IS NULL
		AND c.width=320`, file).Scan(&key))
	kept, err := m.Get(ctx, storage.Private, key, 64<<20, "")
	noErr(t, err)
	if !app.IsSealedFile(kept) || bytes.Contains(kept, whole[100:164]) {
		t.Fatalf("kept as it is: %s", key)
	}
	if _, err := a.OpenChatMediaFor(ctx, file, app.FileViewer{CustomerID: other}); err == nil {
		t.Fatal("another customer reads it")
	}
	// the posts' page of the platform does not list it
	page, err := a.VideoRulesOf(ctx)
	noErr(t, err)
	for _, r := range page.Latest {
		if r.ID == v.ID {
			t.Fatal("a chat's video among the posts'")
		}
	}
	room, err = a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if room.Open != nil || len(room.Mine) != 0 || room.LeftSecs > 1800-4 {
		t.Fatalf("room after: %+v", room)
	}

	// as many an hour as the rules say
	videoRules(t, func(r *app.VideoRules) { r.Chat.HourCount = 1 })
	_, err = a.BeginChatVideo(ctx, to, chatVidIn(10, 1, uniq("cv")))
	wantCode(t, err, "CHAT_TOO_FAST")
	// a kind of chat switched off takes none
	videoRules(t, func(r *app.VideoRules) { r.Chat.Kinds["store"] = app.ChatVideoKind{MaxMins: 30} })
	_, err = a.BeginChatVideo(ctx, to, chatVidIn(10, 1, uniq("cv")))
	wantCode(t, err, "CHAT_VIDEO_OFF")
}

// The store answers with a video: a staff member's, sent as the store with
// who wrote it; the store's own day counts all its staff (§12).
func TestChatVideoStoreAnswers(t *testing.T) {
	useMem(t)
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID)
	_, err := a.ChatSend(ctx, cIM, bIM, nil, app.ChatSendIn{Text: "有图吗", ClientID: uniq("cv")})
	noErr(t, err)
	owner := ownerOf(t, s.branchID)
	staff := app.UploadActor{Type: "staff", ID: owner.ID, Branch: s.branchID}
	to := app.ChatVideoTo{Kind: "store", By: staff, Staff: &app.ChatStaff{ID: owner.ID, Name: "阿明"}, Self: bIM, Peer: cIM}
	room, err := a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if room.DaySecs != 300*60 {
		t.Fatalf("a store's day: %+v", room)
	}
	clip := vidClip(t, 3)
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("cv")))
	noErr(t, err)
	chatPieces(t, staff, v.ID, 1, clip)
	_, err = a.FinishVideo(ctx, staff, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if v = theVideo(t, staff, v.ID); v.State != "ready" {
		t.Fatalf("sent: %+v", v)
	}
	list, _, err := a.ChatMessages(ctx, cIM, bIM, app.ChatQuery{})
	noErr(t, err)
	last := list[len(list)-1]
	if last.SendID != bIM || videoCard(t, last)["t"] != "video" || last.Ex != "" {
		t.Fatalf("the customer reads: %+v", last)
	}
	// the store reads who of it sent it
	list, _, err = a.ChatMessages(ctx, bIM, cIM, app.ChatQuery{})
	noErr(t, err)
	if last = list[len(list)-1]; !strings.Contains(last.Ex, "阿明") {
		t.Fatalf("the store reads: %+v", last)
	}
	// a conversation that is not: nothing begins
	_, err = a.BeginChatVideo(ctx, app.ChatVideoTo{Kind: "store", By: staff, Self: bIM, Peer: "c_999999999"}, chatVidIn(3, 1, uniq("cv")))
	wantCode(t, err, "NOT_FOUND")
}

// The rider chat's video, when the conversation would not take it any more:
// it does not go, its sender is told why until they put it away.
func TestChatVideoRiderRefused(t *testing.T) {
	useMem(t)
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, cid := riderChatOrder(t, s)
	rider := app.RiderChatViewer{RiderID: s.rider1}
	to := app.ChatVideoTo{Kind: "rider", Rider: rider, Order: o.ID, By: app.UploadActor{Type: "rider", ID: s.rider1}}
	clip := vidClip(t, 3)

	room, err := a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if room.DaySecs != 30*60 || room.MaxSecs != 1800 {
		t.Fatalf("a rider's room: %+v", room)
	}
	// one that goes
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("rv")))
	noErr(t, err)
	if v.Chat.Order != o.ID || v.Chat.OrderNo == "" {
		t.Fatalf("where it goes: %+v", v.Chat)
	}
	chatPieces(t, to.By, v.ID, 1, clip)
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	chat, err := a.RiderChat(ctx, app.RiderChatViewer{CustomerID: cid}, o.ID, 0)
	noErr(t, err)
	last := chat.Messages[len(chat.Messages)-1]
	if last.Kind != "video" || last.Sender != "rider" || last.W != 320 || last.H != 180 || last.Size == 0 || last.Sec != 3 {
		t.Fatalf("the customer reads: %+v", last)
	}
	f, err := a.OpenRiderMedia(ctx, strings.TrimPrefix(last.URL, "/api/v1/rider-media/"))
	noErr(t, err)
	if b, err := io.ReadAll(f); err != nil || int64(len(b)) != last.Size {
		t.Fatalf("read: %d, %v", len(b), err)
	}

	// one sent while the customer blocks the rider: it does not go
	v, err = a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("rv")))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, clip)
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RiderChatBlock(ctx, app.RiderChatViewer{CustomerID: cid}, o.ID, true))
	noErr(t, a.RunJobs(ctx))
	v = theVideo(t, to.By, v.ID)
	if v.State != "failed" || v.Error != "refused" {
		t.Fatalf("refused: %+v", v)
	}
	chat, err = a.RiderChat(ctx, app.RiderChatViewer{CustomerID: cid}, o.ID, 0)
	noErr(t, err)
	if n := len(chat.Messages); chat.Messages[n-1].ID != last.ID {
		t.Fatal("a refused video is in the conversation")
	}
	// told, until put away
	noErr(t, a.RiderChatBlock(ctx, app.RiderChatViewer{CustomerID: cid}, o.ID, false))
	room, err = a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if len(room.Mine) != 1 || room.Mine[0].ID != v.ID || room.Mine[0].Error != "refused" {
		t.Fatalf("the rider's room: %+v", room.Mine)
	}
	noErr(t, a.CancelVideo(ctx, to.By, v.ID))
	room, err = a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if len(room.Mine) != 0 {
		t.Fatalf("put away: %+v", room.Mine)
	}
	if v = theVideo(t, to.By, v.ID); v.Error != "refused" {
		t.Fatalf("put away, it still says why: %+v", v)
	}
}

// Without an object store a chat takes a minute, kept sealed in the
// database (Q10); the platform's support, both ways.
func TestChatVideoNoStore(t *testing.T) {
	testApp.UseObjects(nil)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	cIM := fmt.Sprintf("c_%d", cid)
	to := app.ChatVideoTo{Kind: "support", By: app.UploadActor{Type: "customer", ID: cid}, Self: cIM, Peer: app.PlatformParty}
	room, err := a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if !room.On || !room.Plain || room.MaxSecs != 60 {
		t.Fatalf("room without a store: %+v", room)
	}
	_, err = a.BeginChatVideo(ctx, to, chatVidIn(70, 2, uniq("nv")))
	wantCode(t, err, "VIDEO_LONG")
	clip := vidClip(t, 3)
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(50, 1, uniq("nv")))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, clip)
	var piece []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT content FROM video_parts WHERE video_id=$1 AND n=1`, v.ID).Scan(&piece))
	if !app.IsSealedFile(piece) || bytes.Contains(piece, clip[:64]) {
		t.Fatal("the piece is kept sealed")
	}
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if v = theVideo(t, to.By, v.ID); v.State != "ready" {
		t.Fatalf("sent: %+v", v)
	}
	list, _, err := a.ChatMessages(ctx, app.PlatformParty, cIM, app.ChatQuery{})
	noErr(t, err)
	file := videoCard(t, list[len(list)-1])["token"].(string)
	var content []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT content FROM chat_media WHERE token=$1 AND object IS NULL AND poster IS NOT NULL`, file).Scan(&content))
	if !app.IsSealedFile(content) {
		t.Fatal("kept sealed in the database")
	}
	f, err := a.OpenChatMedia(ctx, file)
	noErr(t, err)
	if b, err := io.ReadAll(f); err != nil || string(b[4:8]) != "ftyp" {
		t.Fatalf("read: %v", err)
	}
	var left *int
	noErr(t, a.DB.QueryRow(ctx, `SELECT octet_length(content) FROM video_parts WHERE video_id=$1 AND n=1`, v.ID).Scan(&left))
	if left != nil {
		t.Fatal("the piece is dropped once the video is made")
	}

	// the platform answers with one
	admin := adminActor(t)
	back := app.ChatVideoTo{Kind: "support", By: app.UploadActor{Type: "admin", ID: admin.ID}, Staff: &app.ChatStaff{ID: admin.ID, Name: "客服"},
		Self: app.PlatformParty, Peer: cIM}
	room, err = a.ChatVideoRoomOf(ctx, back)
	noErr(t, err)
	if room.DaySecs != 0 {
		t.Fatalf("the platform's day has no limit: %+v", room)
	}
	w, err := a.BeginChatVideo(ctx, back, chatVidIn(3, 1, uniq("nv")))
	noErr(t, err)
	chatPieces(t, back.By, w.ID, 1, clip)
	_, err = a.FinishVideo(ctx, back.By, w.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	list, _, err = a.ChatMessages(ctx, cIM, app.PlatformParty, app.ChatQuery{})
	noErr(t, err)
	if last := list[len(list)-1]; last.SendID != app.PlatformParty || videoCard(t, last)["t"] != "video" {
		t.Fatalf("the customer reads: %+v", last)
	}
}

// The chats' numbers: a page that says nothing of them keeps them; a chat's
// video goes after the days the rules keep it.
func TestChatVideoRules(t *testing.T) {
	ctx, a := context.Background(), testApp
	videoRules(t, func(r *app.VideoRules) { r.Chat.KeepDays = 30 })
	p, err := a.VideoRulesOf(ctx)
	noErr(t, err)
	r := p.Rules
	r.Chat = app.ChatVideoRules{}
	saved, err := a.SaveVideoRules(ctx, adminActor(t), r)
	noErr(t, err)
	if saved.Chat.KeepDays != 30 || !saved.Chat.Kinds["rider"].On {
		t.Fatalf("kept: %+v", saved.Chat)
	}
	r.Chat = saved.Chat
	r.Chat.Kinds = map[string]app.ChatVideoKind{"group": {On: true, MaxMins: 5}}
	_, err = a.SaveVideoRules(ctx, adminActor(t), r)
	wantCode(t, err, "VALIDATION")
	r.Chat.Kinds = map[string]app.ChatVideoKind{"store": {On: true, MaxMins: 31}}
	_, err = a.SaveVideoRules(ctx, adminActor(t), r)
	wantCode(t, err, "VALIDATION")

	// kept 30 days now: two sent in a store's chat
	s := newStore(t, true)
	cid, _ := customer(t)
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1, $2) RETURNING id`, cid, s.branchID).Scan(&thread))
	tok := uniq("cvk")
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_media (token, owner, peer, kind, mime, size, sec, content, created_at) VALUES
		($1 || 'old', 'p_1', 'c_1', 'video', 'video/mp4', 1, 1, '\x00', now() - interval '31 days'),
		($1 || 'new', 'p_1', 'c_1', 'video', 'video/mp4', 1, 1, '\x00', now() - interval '29 days')`, tok)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO chat_messages (thread_id, sender, kind, body, im_msg_id, client_msg_id, sent_at)
		SELECT $1, 'customer', 'video', $2 || x, $2 || x, $2 || x, now() FROM unnest(ARRAY['old', 'new']) x`, thread, tok)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM chat_media WHERE token LIKE $1 || '%'`, tok)
	})
	noErr(t, a.Cleanup(ctx))
	var left []string
	rows, err := a.DB.Query(ctx, `SELECT token FROM chat_media WHERE token LIKE $1 || '%' ORDER BY token`, tok)
	noErr(t, err)
	for rows.Next() {
		var x string
		noErr(t, rows.Scan(&x))
		left = append(left, strings.TrimPrefix(x, tok))
	}
	if len(left) != 1 || left[0] != "new" {
		t.Fatalf("after the clean-up: %v", left)
	}
}
