package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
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

// TestChatVoiceMessages: with this system as the chat engine, a customer and
// a store, and the platform's support, send voice messages (docs/IM_UX_DESIGN.md
// §6.11): recorded, turned into what every phone plays, sent with the token;
// nobody else's recording goes out, and a video needs an object store.
func TestChatVoiceMessages(t *testing.T) {
	f := newFixture(t)
	a.IM = nil
	cust, other, admin := verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	set := func(v string) {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": v}})
	}
	voice := recording(t, "-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-c:a", "libopus", "voice.webm")

	// with OpenIM, nothing to record into
	if st, out := raw(t, cust, "/customer/im/"+bIM+"/voice", voice); st == 200 {
		t.Fatalf("recorded with OpenIM: %v", out)
	}
	keepIntegrations(t)
	set("own")
	t.Cleanup(func() { set("") })
	if l := cust.want(200, "", "POST", "/customer/chats/login", nil); l["voice"] != true || l["video"] == true {
		t.Fatalf("the page may record voice, and no video without an object store: %v", l)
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

	// no video without an object store; not a recording at all
	if st, out := raw(t, cust, "/customer/im/"+bIM+"/video", voice); st != 503 || errCode(out) != "CHAT_NO_VIDEO" {
		t.Fatalf("video without an object store: %d %v", st, out)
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
	a.IM = nil
	cust, admin := verifiedCustomer(t), adminClient(t)
	owner := login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	keepIntegrations(t)
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": "own"}})
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": ""}})
	})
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
