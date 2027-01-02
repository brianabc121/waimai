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

// A video in a conversation of two people over HTTP (第 2 批): a private chat
// of group mates at its own address (the conversation :id, its video
// :video); the one who never wrote reads it covered, opens it, reports it as
// a video not fit; nobody else has it.
func TestChatVideoDealsOverHTTP(t *testing.T) {
	m := storage.NewMem()
	a.UseObjects(m)
	t.Cleanup(func() { a.UseObjects(nil); m.Close() })
	ctx := context.Background()
	ann, bob, cat := verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	for _, c := range []*client{ann, bob, cat} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
	}
	var handle string
	if err := a.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, id(bob)).Scan(&handle); err != nil {
		t.Fatal(err)
	}
	name := "qun " + strings.ReplaceAll(uniq("g"), "-", " ")
	gid := int64(ann.want(200, "", "POST", "/customer/own-groups", map[string]any{"name": name, "notes_ok": true, "anyway": true})["id"].(float64))
	code := ann.want(200, "", "GET", fmt.Sprintf("/customer/own-groups/%d/link", gid), nil)["code"].(string)
	bob.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code})
	chat := int64(ann.want(200, "", "POST", "/customer/dms", map[string]any{"handle": handle})["id"].(float64))
	at := fmt.Sprintf("/customer/dms/%d", chat)
	ann.want(200, "", "POST", at+"/messages", map[string]any{"body": "你好", "client_id": uniq("c")})
	clip := recording(t, "-f", "lavfi", "-i", "testsrc2=s=320x180:r=15:d=2", "-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", "-movflags", "+faststart", "clip.mp4")

	cat.want(404, "DEAL_NOT_FOUND", "GET", at+"/videos", nil)
	// words only until bob takes the chat (docs/CONTACTS_DESIGN.md LX19)
	ann.want(409, "DM_TEXT_ONLY", "GET", at+"/videos", nil)
	bob.want(200, "", "POST", at+"/accept", nil)
	if room := ann.want(200, "", "GET", at+"/videos", nil); room["off"] == true || room["max_secs"].(float64) != 1800 {
		t.Fatalf("what ann may send: %v", room)
	}
	token := sentVideo(t, ann, at, clip, uniq("dv"))
	v := bob.want(200, "", "GET", at, nil)
	if v["video"] != true {
		t.Fatalf("the chat takes videos: %v", v["video"])
	}
	msgs := v["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)
	if d, _ := last["data"].(map[string]any); last["kind"] != "video" || last["blur"] != true || d["token"] != token {
		t.Fatalf("bob reads: %v", last)
	}
	if st, _, b := bob.raw("/chat-media/" + token); st != 200 || string(b[4:8]) != "ftyp" {
		t.Fatalf("bob opens it: %d", st)
	}
	if st, _, _ := bob.raw("/chat-media/" + token + "/poster"); st != 200 {
		t.Fatalf("its still: %d", st)
	}
	if st, _, _ := cat.raw("/chat-media/" + token); st != 404 {
		t.Fatalf("someone else opens it: %d", st)
	}
	bob.want(200, "", "POST", at+"/report", map[string]any{"message_id": last["id"], "reason": "video", "note": ""})
	// "正在发送视频…" at the chat's own address
	ann.want(200, "", "POST", at+"/typing?act=video", nil)
	// the other conversations of two people take videos at their addresses
	cat.want(404, "DEAL_NOT_FOUND", "GET", "/customer/deals/999999999/videos", nil)
	cat.want(404, "APPLICATION_NOT_FOUND", "GET", "/customer/job-applications/999999999/videos", nil)
	cat.want(404, "APPLICATION_NOT_FOUND", "GET", "/customer/hire/applications/999999999/videos", nil)
}
