package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/storage"
)

// A chat's video over HTTP (docs/CHAT_VIDEO_DESIGN.md §15.2): each chat's
// address, with its own checks of who may write there; the pieces through
// this server; the video sent into the conversation for its sender, and
// kept on the phone by who reads it.
func TestChatVideoOverHTTP(t *testing.T) {
	f := newFixture(t)
	m := storage.NewMem()
	a.UseObjects(m)
	t.Cleanup(func() { a.UseObjects(nil); m.Close() })
	ctx := context.Background()
	cust, other, owner, kitchen, admin := verifiedCustomer(t), verifiedCustomer(t), login(t, f.owner), login(t, f.kitchen), adminClient(t)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	keepIntegrations(t)
	cust.want(200, "", "POST", "/customer/im/"+bIM+"/messages", map[string]any{"text": "在吗"})
	clip := recording(t, "-f", "lavfi", "-i", "testsrc2=s=320x180:r=15:d=3", "-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", "-movflags", "+faststart", "clip.mp4")
	in := func(client string) map[string]any {
		return map[string]any{"route": "copy", "start": 0, "end": 3, "parts": 1, "client_id": client, "source": map[string]any{"name": "clip.mp4",
			"size": len(clip), "secs": 3, "w": 320, "h": 180, "codec": "avc1", "print": fmt.Sprintf("%020x", len(clip)*7+int(custID))}}
	}
	base := "/customer/im/" + bIM + "/videos"

	if st, _ := newClient(t).do("GET", base, nil); st == 200 {
		t.Fatal("no sign-in, no videos")
	}
	if room := cust.want(200, "", "GET", base, nil); room["on"] != true || room["max_secs"].(float64) != 1800 || room["hour_left"].(float64) != 5 {
		t.Fatalf("what the customer may send: %v", room)
	}
	// a cook may not answer customers; another store's staff do not see them
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/branches/"+bid+"/im/"+cIM+"/videos", in("k1"))
	v := cust.want(200, "", "POST", base, in("hv1"))
	one := fmt.Sprintf("%s/%.0f", base, v["id"])
	other.want(404, "VIDEO_NOT_FOUND", "GET", one, nil)
	if st := other.putRaw(one+"/parts/1", clip); st != 404 {
		t.Fatalf("another customer's piece: %d", st)
	}
	// through the server only
	parts := cust.want(200, "", "POST", one+"/parts", map[string]any{"parts": []map[string]any{{"n": 1, "size": len(clip)}}})["parts"].([]any)
	if tk := parts[0].(map[string]any); tk["mode"] != "proxy" || tk["url"] != nil && tk["url"] != "" {
		t.Fatalf("a chat's piece: %v", tk)
	}
	cust.want(404, "NOT_FOUND", "POST", one+"/parts/1/done", nil)
	if st := cust.putRaw(one+"/parts/1", clip); st != 200 {
		t.Fatalf("the piece: %d", st)
	}
	if v := cust.want(200, "", "POST", one+"/finish", map[string]any{}); v["state"] != "joining" {
		t.Fatalf("sent: %v", v)
	}
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	v = cust.want(200, "", "GET", one, nil)
	if c, _ := v["chat"].(map[string]any); v["state"] != "ready" || c["message"] == "" || c["client_id"] != "hv1" {
		t.Fatalf("made and sent: %v", v)
	}

	// the store reads it, and keeps it on the phone
	page := wire(t, owner.want(200, "", "GET", "/merchant/branches/"+bid+"/im/"+cIM+"/messages", nil))
	card := cardOf(t, page[len(page)-1])
	if card["t"] != "video" || card["sec"] != 3.0 || card["w"] != 320.0 {
		t.Fatalf("the store's page: %v", card)
	}
	token := card["token"].(string)
	st, h, b := owner.raw("/chat-media/" + token + "?save=1")
	if st != 200 || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment; filename=\"video-") || string(b[4:8]) != "ftyp" ||
		!strings.Contains(h.Get("Cache-Control"), "no-store") {
		t.Fatalf("saved: %d %v", st, h)
	}
	if st, _, _ := other.raw("/chat-media/" + token + "?save=1"); st != 404 {
		t.Fatalf("another customer keeps it: %d", st)
	}

	// the platform's support, and the store's desk to it
	sup := admin.want(200, "", "GET", "/admin/support/"+cIM+"/videos", nil)
	if sup["day_secs"] != 0.0 {
		t.Fatalf("the platform's day: %v", sup)
	}
	owner.want(200, "", "GET", "/merchant/branches/"+bid+"/support/videos", nil)
	kitchen.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+bid+"/support/videos", nil)
	// "正在发送视频…"
	cust.want(200, "", "POST", "/customer/typing?act=video", map[string]any{"kind": "support", "id": 0})
}

// sentVideo sends a short video into a chat as its page does, in one piece,
// and answers the token of its file once the server has put it in the chat.
func sentVideo(t *testing.T, c *client, base string, clip []byte, cid string) string {
	t.Helper()
	v := c.want(200, "", "POST", base+"/videos", map[string]any{"route": "copy", "start": 0, "end": 2, "parts": 1, "client_id": cid,
		"source": map[string]any{"name": "clip.mp4", "size": len(clip), "secs": 2, "w": 640, "h": 480, "codec": "avc1", "print": fmt.Sprintf("%020x", len(clip))}})
	one := fmt.Sprintf("%s/videos/%.0f", base, v["id"])
	c.want(200, "", "POST", one+"/parts", map[string]any{"parts": []map[string]any{{"n": 1, "size": len(clip)}}})
	if st := c.putRaw(one+"/parts/1", clip); st != 200 {
		t.Fatalf("the piece: %d", st)
	}
	c.want(200, "", "POST", one+"/finish", map[string]any{})
	if err := a.RunJobs(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := c.want(200, "", "GET", one, nil); v["state"] != "ready" {
		t.Fatalf("the video: %v", v)
	}
	var token string
	if err := a.DB.QueryRow(context.Background(), `SELECT chat_file FROM videos WHERE id=$1`, int64(v["id"].(float64))).Scan(&token); err != nil {
		t.Fatal(err)
	}
	return token
}
