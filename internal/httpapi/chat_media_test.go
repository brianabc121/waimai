package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/brianabc121/waimai/internal/storage"
)

// recording makes a voice message as a phone would upload it.
func recording(t *testing.T, args ...string) []byte {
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
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// cardOf reads what a message of this system carries.
func cardOf(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	ce, _ := m["customElem"].(map[string]any)
	data, _ := ce["data"].(string)
	card := map[string]any{}
	if err := json.Unmarshal([]byte(data), &card); err != nil {
		t.Fatalf("not a card: %v", m)
	}
	return card
}

// TestChatVoiceMessages: a customer and a store, and the platform's support, send voice messages (docs/IM_UX_DESIGN.md
// §6.11): recorded, turned into what every phone plays, sent with the token;
// nobody else's recording goes out, and a video needs an object store.
func TestChatVoiceMessages(t *testing.T) {
	f := newFixture(t)
	cust, other, admin := verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	voice := recording(t, "-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-c:a", "libopus", "voice.webm")
	keepIntegrations(t)
	// videos too without an object store: a minute at most (docs/CHAT_VIDEO_DESIGN.md Q10)
	if l := cust.want(200, "", "POST", "/customer/chats/login", nil); l["voice"] != true || l["video"] != true {
		t.Fatalf("the page may record voice and send videos: %v", l)
	}

	st, up := raw(t, cust, "/customer/im/"+bIM+"/voice", voice)
	if st != 200 || up["token"] == "" {
		t.Fatalf("voice: %d %v", st, up)
	}
	token := up["token"].(string)
	card := fmt.Sprintf(`{"t":"voice","token":%q}`, token)
	mine := "/customer/im/" + bIM + "/messages"
	desk := "/merchant/branches/" + bid + "/im/" + cIM + "/messages"
	// someone else's recording does not go out: another customer, the store
	other.want(403, "FORBIDDEN", "POST", mine, map[string]any{"data": card})
	m := cust.want(200, "", "POST", mine, map[string]any{"data": card, "client_id": "v1"})
	if c := cardOf(t, m); c["t"] != "voice" || c["token"] != token || c["sec"] != 3.0 {
		t.Fatalf("voice message: %v", c)
	}
	owner.want(403, "FORBIDDEN", "POST", desk, map[string]any{"data": card})
	// the store reads it, and plays it from any point
	page := wire(t, owner.want(200, "", "GET", desk, nil))
	if c := cardOf(t, page[len(page)-1]); c["token"] != token || c["sec"] != 3.0 {
		t.Fatalf("the store's page: %v", c)
	}
	// only its sides play it (docs/SECURITY_DESIGN.md SEC-7)
	for _, who := range []*client{newClient(t), other, kitchen} {
		if st, _, _ := who.raw("/chat-media/" + token); st != 404 {
			t.Fatalf("the recording to someone else: %d", st)
		}
	}
	req, _ := http.NewRequest("GET", server.URL+"/api/v1/chat-media/"+token, nil)
	req.Header.Set("Range", "bytes=4-7")
	for k, v := range owner.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 4)
	_, _ = resp.Body.Read(head)
	resp.Body.Close()
	if resp.StatusCode != 206 || resp.Header.Get("Content-Type") != "audio/mp4" || string(head) != "ftyp" {
		t.Fatalf("playing: %d %s %q", resp.StatusCode, resp.Header.Get("Content-Type"), head)
	}
	// the inbox and the desk list show what it is
	chats := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats", nil)
	if row := list(chats, "chats")[0].(map[string]any); row["last_kind"] != "voice" {
		t.Fatalf("the desk's list: %v", row)
	}

	// the store answers by voice; a cook may not
	if st, _ := raw(t, kitchen, "/merchant/branches/"+bid+"/im/"+cIM+"/voice", voice); st != 403 {
		t.Fatalf("a cook recorded: %d", st)
	}
	st, up = raw(t, owner, "/merchant/branches/"+bid+"/im/"+cIM+"/voice", voice)
	if st != 200 {
		t.Fatalf("the store's voice: %d %v", st, up)
	}
	owner.want(200, "", "POST", desk, map[string]any{"data": fmt.Sprintf(`{"t":"voice","token":%q}`, up["token"])})

	// support, both ways
	st, up = raw(t, cust, "/customer/im/p_1/voice", voice)
	if st != 200 {
		t.Fatalf("voice to support: %d %v", st, up)
	}
	// a recording for the store does not go to support
	cust.want(403, "FORBIDDEN", "POST", "/customer/im/p_1/messages", map[string]any{"data": card})
	cust.want(200, "", "POST", "/customer/im/p_1/messages", map[string]any{"data": fmt.Sprintf(`{"t":"voice","token":%q}`, up["token"])})
	st, up = raw(t, admin, "/admin/support/"+cIM+"/voice", voice)
	if st != 200 {
		t.Fatalf("the platform's voice: %d %v", st, up)
	}
	admin.want(200, "", "POST", "/admin/support/"+cIM+"/messages", map[string]any{"data": fmt.Sprintf(`{"t":"voice","token":%q}`, up["token"])})

	// a video goes in pieces (videos_chat_test.go), not whole; not a recording at all
	if st, _ := raw(t, cust, "/customer/im/"+bIM+"/video", voice); st != 404 {
		t.Fatalf("a whole video: %d", st)
	}
	if st, out := raw(t, cust, "/customer/im/"+bIM+"/voice", []byte("#EXTM3U\n/etc/passwd\n")); st != 422 {
		t.Fatalf("not a recording: %d %v", st, out)
	}
	if st, _ := raw(t, cust, "/customer/im/b_999999/voice", voice); st != 404 && st != 403 {
		t.Fatalf("a store that is not there: %d", st)
	}
}

// TestChatQuickAndReplyTime: the customer's one-tap sentences go as a code
// each side reads in their own language, from the customer only, to a store
// only (docs/IM_UX_DESIGN.md §6.5, Q26); "usually replies within minutes"
// shows after 10 answers, and the store can turn it off (§6.3, Q17).
func TestChatQuickAndReplyTime(t *testing.T) {
	f := newFixture(t)
	cust := verifiedCustomer(t)
	owner := login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	keepIntegrations(t)
	mine := "/customer/im/" + bIM + "/messages"
	desk := "/merchant/branches/" + bid + "/im/" + cIM + "/messages"

	// a sentence that is not one of them, and support, take none
	cust.want(422, "VALIDATION", "POST", mine, map[string]any{"data": `{"t":"quick","code":"hurry"}`})
	cust.want(422, "VALIDATION", "POST", "/customer/im/p_1/messages", map[string]any{"data": `{"t":"quick","code":"eta"}`})
	m := cust.want(200, "", "POST", mine, map[string]any{"data": `{"t":"quick","code":"eta"}`})
	if c := cardOf(t, m); c["t"] != "quick" || c["code"] != "eta" {
		t.Fatalf("quick: %v", c)
	}
	// the store reads the code, and may not send one
	page := wire(t, owner.want(200, "", "GET", desk, nil))
	if c := cardOf(t, page[len(page)-1]); c["code"] != "eta" {
		t.Fatalf("the store's page: %v", c)
	}
	chats := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chats", nil)
	if row := list(chats, "chats")[0].(map[string]any); row["last_kind"] != "quick" || row["last_text"] != "eta" {
		t.Fatalf("the desk's list: %v", row)
	}
	owner.want(422, "VALIDATION", "POST", desk, map[string]any{"data": `{"t":"quick","code":"thanks"}`})
	// a quote of it carries its code
	quoted := owner.want(200, "", "POST", desk, map[string]any{"text": "十分钟", "reply": m["clientMsgID"]})
	if r, _ := quoted["reply"].(map[string]any); r == nil || r["kind"] != "quick" || r["text"] != "eta" {
		t.Fatalf("a quote of it: %v", quoted["reply"])
	}

	// nine more asked and answered: ten, all within minutes
	for i := 0; i < 9; i++ {
		cust.want(200, "", "POST", mine, map[string]any{"text": fmt.Sprint("hello ", i)})
		owner.want(200, "", "POST", desk, map[string]any{"text": fmt.Sprint("hi ", i)})
	}
	setup := func(on bool) {
		owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/chat-auto-reply", map[string]any{"on": false, "text": "", "reply_time": on})
	}
	setup(false)
	if c := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil); c["reply_in"] != nil {
		t.Fatalf("turned off: %v", c["reply_in"])
	}
	if s := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/chat-setup", nil); s["reply_time"] != false {
		t.Fatalf("the setting: %v", s)
	}
	setup(true)
	if c := cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil); c["reply_in"] != "minutes" {
		t.Fatalf("ten answered within minutes: %v", c["reply_in"])
	}
}

// TestChatVideoSealed: a video of a store's chat and its still are kept
// sealed in the bucket (docs/SECURITY_DESIGN.md §6.2.3) and played through
// this server, a range at a time, to the sides of the conversation only.
// It went in pieces through here (docs/CHAT_VIDEO_DESIGN.md §9).
func TestChatVideoSealed(t *testing.T) {
	f := newFixture(t)
	m := storage.NewMem()
	a.UseObjects(m)
	t.Cleanup(func() { a.UseObjects(nil); m.Close() })
	ctx := context.Background()
	cust, other, owner := verifiedCustomer(t), verifiedCustomer(t), login(t, f.owner)
	bIM := "b_" + fmt.Sprint(f.branchID)
	// noise: what does not shrink, so the file is more than a few pieces
	video := recording(t, "-f", "lavfi", "-i", "color=c=gray:s=640x480:d=2:r=15,noise=alls=80:allf=t+u", "-f", "lavfi", "-i", "sine=duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", "-movflags", "+faststart", "clip.mp4")
	keepIntegrations(t)
	token := sentVideo(t, cust, "/customer/im/"+bIM, video, "vs1")

	// in the bucket: the video and its still, sealed
	rows, err := a.DB.Query(ctx, `SELECT u.bucket, u.key FROM chat_media c JOIN uploads u ON u.token IN (c.object, c.poster_object)
		WHERE c.token=$1 AND c.content IS NULL AND c.poster IS NULL AND c.sealed_key IS NOT NULL`, token)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for rows.Next() {
		var bucket, key string
		if err := rows.Scan(&bucket, &key); err != nil {
			t.Fatal(err)
		}
		held, err := m.Get(ctx, storage.Bucket(bucket), key, 64<<20, "")
		if err != nil || bucket != "private" || held[0] != 2 || bytes.Contains(held, []byte("ftyp")) || bytes.Contains(held, []byte("JFIF")) {
			t.Fatalf("in the bucket %s %s: %d bytes %v", bucket, key, len(held), err)
		}
		n++
	}
	if n != 2 {
		t.Fatalf("%d files in the bucket", n)
	}

	// played through here, not sent to the bucket
	st, h, whole := owner.raw("/chat-media/" + token)
	if st != 200 || h.Get("Content-Type") != "video/mp4" || string(whole[4:8]) != "ftyp" || len(whole) < 70000 {
		t.Fatalf("the video: %d %s, %d bytes", st, h.Get("Content-Type"), len(whole))
	}
	ranged := func(from, to int) []byte {
		t.Helper()
		req, _ := http.NewRequest("GET", server.URL+"/api/v1/chat-media/"+token, nil)
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
		for k, v := range owner.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 206 {
			t.Fatalf("range %d-%d: %d", from, to, resp.StatusCode)
		}
		return b
	}
	// a range across two pieces of 64 KiB
	if got := ranged(65530, 65545); !bytes.Equal(got, whole[65530:65546]) {
		t.Fatalf("across pieces: %q", got)
	}
	if got := ranged(len(whole)-10, len(whole)-1); !bytes.Equal(got, whole[len(whole)-10:]) {
		t.Fatalf("the end: %q", got)
	}
	if st, h, still := owner.raw("/chat-media/" + token + "/poster"); st != 200 || !bytes.HasPrefix(still, []byte{0xff, 0xd8}) {
		t.Fatalf("the still: %d %v", st, h)
	}
	if st, _, _ := other.raw("/chat-media/" + token); st != 404 {
		t.Fatalf("another customer: %d", st)
	}
	// a video is not kept by the browser, its still is (docs/IM_PERF_DESIGN.md LT12)
	keptBy(t, owner, "/chat-media/"+token, "private, no-store")
	keptBy(t, owner, "/chat-media/"+token+"/poster", "private, max-age=86400")

	// a voice message goes to the bucket too, sealed, and plays the same
	voice := recording(t, "-f", "lavfi", "-i", "sine=frequency=440:duration=2", "-c:a", "libopus", "voice.webm")
	st, up := raw(t, cust, "/customer/im/"+bIM+"/voice", voice)
	if st != 200 || up["token"] == "" {
		t.Fatalf("voice: %d %v", st, up)
	}
	vtok := up["token"].(string)
	var vb, vk string
	if err := a.DB.QueryRow(ctx, `SELECT u.bucket, u.key FROM chat_media c JOIN uploads u ON u.token = c.object
		WHERE c.token=$1 AND c.content IS NULL AND c.sealed_key IS NOT NULL AND u.kind='chat_voice'`, vtok).Scan(&vb, &vk); err != nil {
		t.Fatalf("the voice message is not in the bucket: %v", err)
	}
	if held, err := m.Get(ctx, storage.Bucket(vb), vk, 4<<20, ""); err != nil || vb != "private" || held[0] != 2 || bytes.Contains(held, []byte("ftyp")) {
		t.Fatalf("in the bucket %s %s: %d bytes %v", vb, vk, len(held), err)
	}
	cust.want(200, "", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"data": fmt.Sprintf(`{"t":"voice","token":%q}`, vtok), "client_id": "vs2"})
	if st, h, got := owner.raw("/chat-media/" + vtok); st != 200 || h.Get("Content-Type") != "audio/mp4" || len(got) < 8 || string(got[4:8]) != "ftyp" {
		t.Fatalf("the voice message from the bucket: %d %s, %d bytes", st, h.Get("Content-Type"), len(got))
	}
	keptBy(t, owner, "/chat-media/"+vtok, "private, max-age=86400")
	keptBy(t, adminClient(t), "/chat-media/"+vtok, "private, no-store")
}
