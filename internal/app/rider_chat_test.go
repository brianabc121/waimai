package app_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/orderno"
)

func smallJPEG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil))
	return b.Bytes()
}

// riderChatOrder places a delivery order and hands it to rider1.
func riderChatOrder(t *testing.T, s *store) (*app.Order, int64) {
	t.Helper()
	ctx := context.Background()
	o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	// the order of a customer who signed in
	cid, _ := customer(t)
	_, err := testApp.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, cid)
	noErr(t, err)
	o, err = testApp.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	o, err = testApp.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	if _, err := testApp.RiderChat(ctx, app.RiderChatViewer{Admin: true}, o.ID, 0); err == nil {
		t.Fatal("a conversation before a rider has the order")
	}
	o, err = testApp.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	return o, cid
}

func TestRiderChat(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := testApp
	o, customer := riderChatOrder(t, s)
	cu, r1, r2 := app.RiderChatViewer{CustomerID: customer}, app.RiderChatViewer{RiderID: s.rider1}, app.RiderChatViewer{RiderID: s.rider2}
	desk := app.RiderChatViewer{BranchID: s.branchID}

	v, err := a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	if !v.Open || !v.Delivering || !v.CanSend || v.Peer.Name != "R1" || v.Token == "" || len(v.Quick) != 6 {
		t.Fatalf("customer's view: %+v", v)
	}
	// nobody else's
	_, err = a.RiderChat(ctx, app.RiderChatViewer{CustomerID: customer + 999}, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.RiderChat(ctx, r2, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.RiderChat(ctx, app.RiderChatViewer{BranchID: s.branchID + 999}, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")

	m, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: " gate code 1234 ", ClientID: "c1"})
	noErr(t, err)
	if m.Body != "gate code 1234" || m.Sender != "customer" {
		t.Fatalf("message: %+v", m)
	}
	// the same message sent again is the same message
	again, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "gate code 1234", ClientID: "c1"})
	noErr(t, err)
	if again.ID != m.ID {
		t.Fatalf("sent twice: %d and %d", m.ID, again.ID)
	}
	var jobs int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='rider_chat_alert' AND (payload->>'order_id')::bigint=$1`, o.ID).Scan(&jobs))
	if jobs != 1 {
		t.Fatalf("reminders queued: %d", jobs)
	}
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "  "})
	wantCode(t, err, "VALIDATION")
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "quick", Code: "arrived"}) // a rider's sentence
	wantCode(t, err, "VALIDATION")
	_, err = a.RiderChatSend(ctx, desk, o.ID, app.RiderChatInput{Kind: "text", Text: "hello"})
	wantCode(t, err, "RIDER_CHAT_READONLY")

	rv, err := a.RiderChat(ctx, r1, o.ID, 0)
	noErr(t, err)
	if rv.Unread != 1 || len(rv.Messages) != 1 || rv.Peer.Phone == "" || rv.PeerReadID != m.ID {
		t.Fatalf("rider's view: %+v", rv)
	}
	_, err = a.RiderChatRead(ctx, r1, o.ID, 0)
	noErr(t, err)
	q, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "quick", Code: "arrived"})
	noErr(t, err)
	token, err := a.AddRiderChatImage(ctx, r1, o.ID, smallJPEG(t))
	noErr(t, err)
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "image", Token: token}) // the rider's file
	wantCode(t, err, "VALIDATION")
	pic, err := a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "image", Token: token})
	noErr(t, err)
	if pic.URL == "" {
		t.Fatalf("picture: %+v", pic)
	}
	f, err := a.OpenRiderMedia(ctx, token)
	noErr(t, err)
	if f.Mime != "image/jpeg" || f.Size == 0 {
		t.Fatalf("file: %+v", f)
	}
	// the file opens for the sides only (docs/SECURITY_DESIGN.md SEC-7)
	owner := userByLogin(t, s.ownerName)
	for name, fv := range map[string]app.FileViewer{"customer": {CustomerID: customer}, "rider": {Staff: &app.User{ID: s.rider1}},
		"store": {Staff: owner}, "platform": {Platform: true}} {
		if _, err := a.OpenRiderMediaFor(ctx, token, fv); err != nil {
			t.Fatalf("%s opens the rider's picture: %v", name, err)
		}
	}
	for name, fv := range map[string]app.FileViewer{"another customer": {CustomerID: customer + 999},
		"another rider": {Staff: &app.User{ID: s.rider2}}, "nobody": {}} {
		if _, err := a.OpenRiderMediaFor(ctx, token, fv); err == nil {
			t.Fatalf("%s opens the rider's picture", name)
		}
	}
	v, err = a.RiderChat(ctx, cu, o.ID, m.ID)
	noErr(t, err)
	if v.Unread != 2 || len(v.Messages) != 2 || v.Messages[0].ID != q.ID || v.PeerReadID != pic.ID {
		t.Fatalf("customer after the rider's answers: %+v", v)
	}
	list, err := a.RiderChats(ctx, cu)
	noErr(t, err)
	if len(list) != 1 || list[0].Unread != 2 || list[0].LastKind != "image" || !list[0].Open {
		t.Fatalf("customer's list: %+v", list)
	}
	// the order pages know
	noErr(t, a.RiderChatBriefs(ctx, "customer", o))
	if o.RiderChat == nil || o.RiderChat.Unread != 2 {
		t.Fatalf("on the order: %+v", o.RiderChat)
	}

	// another rider takes over: the first one only reads what was written until then
	o, err = a.AssignRider(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "text", Text: "still me"})
	wantCode(t, err, "RIDER_CHAT_REPLACED")
	late, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "quick", Code: "coming"})
	noErr(t, err)
	old, err := a.RiderChat(ctx, r1, o.ID, 0)
	noErr(t, err)
	if old.CanSend || old.Why != "replaced" || old.Peer.Phone != "" {
		t.Fatalf("replaced rider: %+v", old)
	}
	for _, x := range old.Messages {
		if x.ID == late.ID {
			t.Fatal("a replaced rider reads what was written after")
		}
	}
	nv, err := a.RiderChat(ctx, r2, o.ID, 0)
	noErr(t, err)
	// three messages, the note that the rider changed, and the new one
	if !nv.CanSend || nv.Unread != 1 || len(nv.Messages) != 5 || nv.Messages[1].RiderName != "R1" || nv.Messages[3].Body != "rider_changed" {
		t.Fatalf("new rider: %+v", nv)
	}
	lists, err := a.RiderChats(ctx, r1)
	noErr(t, err)
	if len(lists) != 0 {
		t.Fatalf("replaced rider's list: %+v", lists)
	}

	// delivered: the conversation stays open for a while
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider2)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider2, o.Totals.Total)
	noErr(t, err)
	v, err = a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	if !v.Open || v.Delivering || v.ClosesAt == nil || v.WindowHours != 3 || v.Messages[len(v.Messages)-1].Body != "delivered" {
		t.Fatalf("after delivery: %+v", v)
	}
	_, err = a.RiderChatSend(ctx, r2, o.ID, app.RiderChatInput{Kind: "text", Text: "left it at the door"})
	noErr(t, err)
	rv, err = a.RiderChat(ctx, r2, o.ID, 0)
	noErr(t, err)
	if rv.Peer.Phone != "" {
		t.Fatal("the rider keeps the customer's number after delivery")
	}

	// three hours later both only read
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET ended_at = now() - interval '3 hours 1 minute' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "hello?"})
	wantCode(t, err, "RIDER_CHAT_CLOSED")
	_, err = a.AddRiderChatImage(ctx, r2, o.ID, smallJPEG(t))
	wantCode(t, err, "RIDER_CHAT_CLOSED")
	v, err = a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	if v.Open || v.CanSend || v.Why != "closed" || v.Peer.Phone != "" || len(v.Messages) != 7 {
		t.Fatalf("closed: %+v", v)
	}
	noErr(t, a.RiderChatBriefs(ctx, "customer", o))
	if o.RiderChat.Open || o.Delivery.RiderPhone != "" {
		t.Fatalf("closed, on the order: %+v", o.RiderChat)
	}
	dv, err := a.RiderChat(ctx, desk, o.ID, 0)
	noErr(t, err)
	if dv.CanSend || dv.Customer == nil || dv.Rider.Name != "R2" || len(dv.Messages) != 7 {
		t.Fatalf("the store's view: %+v", dv)
	}
}

// An order nobody signed in for, or one the store keyed in, has no conversation.
func TestRiderChatOnlyForOwnOrders(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	o, _ := riderChatOrder(t, s)
	_, err := testApp.DB.Exec(ctx, `DELETE FROM rider_threads WHERE order_id=$1`, o.ID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET order_type='staff' WHERE id=$1`, o.ID)
	noErr(t, err)
	_, err = testApp.AssignRider(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	_, err = testApp.RiderChat(ctx, app.RiderChatViewer{Admin: true}, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")
}

// sample makes a recording with ffmpeg, as a phone would upload it.
func sample(t *testing.T, args ...string) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	out := filepath.Join(t.TempDir(), args[len(args)-1])
	cmd := exec.Command("ffmpeg", append(append([]string{"-v", "error", "-y"}, args[:len(args)-1]...), out)...)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot make the sample: %v %s", err, b)
	}
	b, err := os.ReadFile(out)
	noErr(t, err)
	return b
}

func TestRiderChatVoiceAndVideo(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := testApp
	o, customer := riderChatOrder(t, s)
	cu, r1 := app.RiderChatViewer{CustomerID: customer}, app.RiderChatViewer{RiderID: s.rider1}

	// a voice message as Android records it: Opus in WebM
	voice := sample(t, "-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-c:a", "libopus", "voice.webm")
	token, err := a.AddRiderChatVoice(ctx, cu, o.ID, voice)
	noErr(t, err)
	m, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "voice", Token: token})
	noErr(t, err)
	if m.Sec != 3 || m.URL == "" {
		t.Fatalf("voice message: %+v", m)
	}
	f, err := a.OpenRiderMedia(ctx, token)
	noErr(t, err)
	head := make([]byte, 12)
	_, err = f.Read(head)
	noErr(t, err)
	if f.Mime != "audio/mp4" || string(head[4:8]) != "ftyp" {
		t.Fatalf("voice file: %s %q", f.Mime, head)
	}

	// a video from a phone's camera: 1080p, turned into at most 1280 wide with a still picture
	video := sample(t, "-f", "lavfi", "-i", "testsrc=duration=2:size=1920x1080:rate=15", "-f", "lavfi", "-i", "sine=duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", "clip.mp4")
	token, err = a.AddRiderChatVideo(ctx, r1, o.ID, video)
	noErr(t, err)
	m, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "video", Token: token})
	noErr(t, err)
	if m.Sec != 2 || m.PosterURL == "" {
		t.Fatalf("video message: %+v", m)
	}
	poster, err := a.RiderMediaPoster(ctx, token)
	noErr(t, err)
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(poster))
	noErr(t, err)
	if cfg.Width != 480 || cfg.Height != 270 {
		t.Fatalf("poster is %dx%d", cfg.Width, cfg.Height)
	}
	var size int
	noErr(t, a.DB.QueryRow(ctx, `SELECT size FROM rider_media WHERE token=$1`, token).Scan(&size))
	if size == 0 || size >= len(video)*2 {
		t.Fatalf("video of %d bytes became %d", len(video), size)
	}

	// too long, and not a recording at all
	long := sample(t, "-f", "lavfi", "-i", "sine=duration=70", "-c:a", "libopus", "-b:a", "16k", "long.webm")
	_, err = a.AddRiderChatVoice(ctx, cu, o.ID, long)
	wantCode(t, err, "VALIDATION")
	_, err = a.AddRiderChatVoice(ctx, cu, o.ID, []byte("#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:0\n/etc/passwd\n"))
	wantCode(t, err, "VALIDATION")
	_, err = a.AddRiderChatVideo(ctx, cu, o.ID, smallJPEG(t))
	wantCode(t, err, "VALIDATION")
}

func TestRiderChatTranslateBlockReport(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := app.New(testApp.DB, "test-secret")
	o, customer := riderChatOrder(t, s)
	// jobs waiting from before (a new store's catalog translation) read the
	// saved settings again, which would put the test translator away: run them first
	noErr(t, a.RunJobs(ctx))
	a.Translator = &markTranslator{}
	cu := app.RiderChatViewer{CustomerID: customer, Lang: "zh"}
	r1 := app.RiderChatViewer{RiderID: s.rider1, Lang: "en"}

	m, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "请放前台"})
	noErr(t, err)
	jobs := func() int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='rider_chat_tr' AND (payload->>'order_id')::bigint=$1`, o.ID).Scan(&n))
		return n
	}
	// reading translates nothing (as in WeChat, the reader asks: docs/IM_UX_DESIGN.md §6.13)
	v, err := a.RiderChat(ctx, r1, o.ID, 0)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if v.Messages[0].Tr != "" || jobs() != 0 {
		t.Fatalf("translated without being asked: %d %+v", jobs(), v.Messages[0])
	}
	// the rider asks: made in the background, the next read has it
	st, err := a.RiderChatTranslate(ctx, r1, o.ID, m.ID)
	noErr(t, err)
	if !st.Pending || st.Tr != "" {
		t.Fatalf("asked: %+v", st)
	}
	noErr(t, a.RunJobs(ctx))
	v, err = a.RiderChat(ctx, r1, o.ID, m.ID)
	noErr(t, err)
	if v.Translations[m.ID] != "en:请放前台" {
		t.Fatalf("translations for a page that has the message: %+v", v.Translations)
	}
	v, err = a.RiderChat(ctx, r1, o.ID, 0)
	noErr(t, err)
	if v.Messages[0].Tr != "en:请放前台" {
		t.Fatalf("translation: %+v", v.Messages[0])
	}
	if st, err = a.RiderChatTranslate(ctx, r1, o.ID, m.ID); err != nil || st.Tr != "en:请放前台" || jobs() != 1 {
		t.Fatalf("asked again: %d %+v %v", jobs(), st, err)
	}
	// the writer may not ask, and gets none; someone who reads the other Chinese script needs none
	_, err = a.RiderChatTranslate(ctx, cu, o.ID, m.ID)
	wantCode(t, err, "NOT_FOUND")
	v, err = a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	if v.Messages[0].Tr != "" {
		t.Fatalf("the writer got a translation: %+v", v.Messages[0])
	}
	if st, err := a.RiderChatTranslate(ctx, app.RiderChatViewer{RiderID: s.rider1, Lang: "zh-Hant"}, o.ID, m.ID); err != nil || st.Pending || st.Tr != "" || jobs() != 1 {
		t.Fatalf("a translation between the Chinese scripts: %d %+v %v", jobs(), st, err)
	}
	// the store's read-only page asks for none
	_, err = a.RiderChatTranslate(ctx, app.RiderChatViewer{BranchID: s.branchID, Lang: "en"}, o.ID, m.ID)
	wantCode(t, err, "NOT_FOUND")

	// the rider blocks the customer: the customer's messages no longer arrive, and nobody tells them why
	noErr(t, a.RiderChatBlock(ctx, r1, o.ID, true))
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "在吗"})
	wantCode(t, err, "RIDER_CHAT_BLOCKED")
	v, err = a.RiderChat(ctx, cu, o.ID, 0)
	noErr(t, err)
	if !v.CanSend || v.IBlocked {
		t.Fatalf("the blocked customer's view: %+v", v)
	}
	v, err = a.RiderChat(ctx, r1, o.ID, 0)
	noErr(t, err)
	if v.CanSend || !v.IBlocked || v.Why != "blocked" {
		t.Fatalf("the blocking rider's view: %+v", v)
	}
	noErr(t, a.RiderChatBlock(ctx, r1, o.ID, false))
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "在吗"})
	noErr(t, err)

	// a report, once per side while it is open
	wantCode(t, a.RiderChatReport(ctx, cu, o.ID, "nonsense", ""), "VALIDATION")
	wantCode(t, a.RiderChatReport(ctx, cu, o.ID, "other", " "), "VALIDATION")
	noErr(t, a.RiderChatReport(ctx, cu, o.ID, "harassment", "rude"))
	noErr(t, a.RiderChatReport(ctx, cu, o.ID, "harassment", "again"))
	noErr(t, a.RiderChatReport(ctx, r1, o.ID, "abuse", ""))
	var reports int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM rider_reports WHERE order_id=$1`, o.ID).Scan(&reports))
	if reports != 2 {
		t.Fatalf("reports: %d", reports)
	}
}

// TestRiderChatDesk: the store's and the platform's read-only pages.
func TestRiderChatDesk(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := testApp
	o, customer := riderChatOrder(t, s)
	cu, r1 := app.RiderChatViewer{CustomerID: customer}, app.RiderChatViewer{RiderID: s.rider1}
	_, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "门口有只黑狗，别怕"})
	noErr(t, err)

	l, err := a.StoreRiderChats(ctx, app.RiderChatFilter{BranchID: s.branchID})
	noErr(t, err)
	if l.Total != 1 || l.Chats[0].OrderID != o.ID || l.Chats[0].State != "delivering" || l.Chats[0].LastText != "门口有只黑狗，别怕" || len(l.Riders) != 1 {
		t.Fatalf("the store's list: %+v", l)
	}
	// by the order and the people: the words are kept sealed, so they are not
	// searched (docs/SECURITY_DESIGN.md §6.2.3)
	// and by the order number, spaces and all (docs/ORDER_NO_DESIGN.md §6.3)
	wrong := o.OrderNo[:19] + string('0'+(o.OrderNo[19]-'0'+1)%10)
	for q, want := range map[string]int{"黑狗": 0, o.PublicNo: 1, "R1": 1, "nothing like this": 0, o.OrderNo: 1, orderno.Format(o.OrderNo): 1, wrong: 0} {
		if l, err = a.StoreRiderChats(ctx, app.RiderChatFilter{BranchID: s.branchID, Q: q}); err != nil || l.Total != want {
			t.Fatalf("search %q: %+v %v", q, l, err)
		}
	}
	if l, err = a.StoreRiderChats(ctx, app.RiderChatFilter{BranchID: s.branchID, State: "closed"}); err != nil || l.Total != 0 {
		t.Fatalf("closed ones: %+v %v", l, err)
	}
	// a desk limited to other brands sees nothing
	if l, err = a.StoreRiderChats(ctx, app.RiderChatFilter{BranchID: s.branchID, Brands: []int64{}}); err != nil || l.Total != 0 {
		t.Fatalf("no brands: %+v %v", l, err)
	}
	_, err = a.RiderChat(ctx, app.RiderChatViewer{BranchID: s.branchID, Brands: []int64{}}, o.ID, 0)
	wantCode(t, err, "NOT_FOUND")

	// the store reads: both names, the customer's number masked, and nobody's unread changes
	v, err := a.RiderChat(ctx, app.RiderChatViewer{BranchID: s.branchID}, o.ID, 0)
	noErr(t, err)
	if v.CanSend || v.Why != "readonly" || v.Customer == nil || v.Rider == nil || !strings.Contains(v.Customer.Phone, "•") || len(v.Messages) != 1 {
		t.Fatalf("the store's view: %+v", v)
	}
	_, err = a.RiderChatRead(ctx, app.RiderChatViewer{BranchID: s.branchID}, o.ID, 0)
	noErr(t, err)
	if rv, err := a.RiderChat(ctx, r1, o.ID, 0); err != nil || rv.Unread != 1 {
		t.Fatalf("the store's reading touched the rider's unread: %+v %v", rv, err)
	}

	// the platform: each opening is logged, complaints are dealt with, a rider can be stopped
	admin := adminActor(t)
	noErr(t, a.RiderChatReport(ctx, cu, o.ID, "harassment", ""))
	al, err := a.AdminRiderChats(ctx, app.RiderChatFilter{Reported: true, BranchID: s.branchID})
	noErr(t, err)
	if al.Total != 1 || al.Reported != 1 || al.Chats[0].Reports != 1 {
		t.Fatalf("reported ones: %+v", al)
	}
	var before, after int
	count := func() int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action='rider_chat.view' AND target_id=$1`, o.ID).Scan(&n))
		return n
	}
	before = count()
	av, err := a.AdminRiderChat(ctx, admin, o.ID, 0, time.Time{})
	noErr(t, err)
	if len(av.Reports) != 1 || av.Reports[0].Reason != "harassment" || av.Customer == nil || strings.Contains(av.Customer.Phone, "•") {
		t.Fatalf("the platform's view: %+v", av)
	}
	_, err = a.AdminRiderChat(ctx, admin, o.ID, av.Messages[len(av.Messages)-1].ID, time.Time{})
	noErr(t, err)
	if after = count(); after != before+1 {
		t.Fatalf("openings logged: %d then %d", before, after)
	}
	noErr(t, a.AdminResolveRiderReports(ctx, admin, o.ID))
	if al, err = a.AdminRiderChats(ctx, app.RiderChatFilter{Reported: true, BranchID: s.branchID}); err != nil || al.Total != 0 {
		t.Fatalf("after dealing with it: %+v %v", al, err)
	}
	noErr(t, a.AdminRiderChatOff(ctx, admin, o.ID, true))
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "quick", Code: "arrived"})
	wantCode(t, err, "CHAT_MUTED")
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "还在吗"})
	noErr(t, err)
	noErr(t, a.AdminRiderChatOff(ctx, admin, o.ID, false))
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "quick", Code: "arrived"})
	noErr(t, err)
}

// The customer knows a rider chat by its order's number, never by our running
// id (docs/ORDER_NO_DESIGN.md §5.2): their view, their list, their inbox; the
// rider still by the id. A number of someone else's order is not found.
func TestRiderChatByOrderNo(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := testApp
	o, cust := riderChatOrder(t, s)
	_, err := a.RiderChatSend(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, app.RiderChatInput{Kind: "text", Text: "到楼下了"})
	noErr(t, err)

	v, err := a.RiderChat(ctx, app.RiderChatViewer{CustomerID: cust}, o.ID, 0)
	noErr(t, err)
	if v.OrderID != 0 || v.OrderNo != o.OrderNo {
		t.Fatalf("the customer's view: %d %q", v.OrderID, v.OrderNo)
	}
	// at the counter the rider has not the last 3 digits of it, which are
	// on the bag's ticket (docs/HANDOFF_CHECK_DESIGN.md Q7); on the way the
	// whole number
	r, err := a.RiderChat(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, 0)
	noErr(t, err)
	if r.OrderID != o.ID || r.OrderNo != "" {
		t.Fatalf("the rider's view at the counter: %d %q", r.OrderID, r.OrderNo)
	}
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	r, err = a.RiderChat(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, 0)
	noErr(t, err)
	if r.OrderID != o.ID || r.OrderNo != o.OrderNo {
		t.Fatalf("the rider's view on the way: %d %q", r.OrderID, r.OrderNo)
	}
	cards, err := a.RiderChats(ctx, app.RiderChatViewer{CustomerID: cust})
	noErr(t, err)
	if len(cards) != 1 || cards[0].OrderID != 0 || cards[0].OrderNo != o.OrderNo {
		t.Fatalf("the customer's list: %+v", cards)
	}
	in, err := a.CustomerInbox(ctx, cust, nil)
	noErr(t, err)
	var row *app.InboxRow
	for _, r := range in.Rows {
		if r.Kind == app.InboxRider {
			row = r
		}
	}
	if row == nil || row.ID != 0 || row.Key != o.OrderNo || row.Rider.OrderID != 0 {
		t.Fatalf("the customer's inbox: %+v", row)
	}

	id, err := a.CustomerOrderOfNo(ctx, cust, o.OrderNo[:8]+" "+o.OrderNo[8:])
	noErr(t, err)
	if id != o.ID {
		t.Fatalf("their own order by its number: %d", id)
	}
	other, _ := customer(t)
	for _, c := range []struct {
		who int64
		no  string
	}{{other, o.OrderNo}, {cust, "20261215123541482912"}, {cust, fmt.Sprint(o.ID)}} {
		if _, err := a.CustomerOrderOfNo(ctx, c.who, c.no); err != app.ErrNotFound {
			t.Fatalf("%d %s: %v", c.who, c.no, err)
		}
	}
}
