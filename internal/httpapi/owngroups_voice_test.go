package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Voice messages in a group customers made (docs/USER_GROUP_DESIGN.md §7.4,
// Q13; internal/app/owngroups_voice.go): a member records and sends, the
// members play it, nobody else does; the platform plays only the one that
// was reported; a recording goes out once, from the one who made it; what
// is left of a closed group goes after its 30 days, but for what was
// reported.
func TestOwnGroupVoiceOverHTTP(t *testing.T) {
	ctx := context.Background()
	anon, ann, bob, cat, admin := newClient(t), verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	for _, c := range []*client{ann, bob, cat} {
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	}
	voice := recording(t, "-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-c:a", "libopus", "voice.webm")
	keepIntegrations(t)
	name := "yuyin " + strings.ReplaceAll(uniq("g"), "-", " ")
	gid := int64(ann.want(200, "", "POST", "/customer/own-groups", map[string]any{"name": name, "notes_ok": true, "anyway": true})["id"].(float64))
	g, msgs := fmt.Sprintf("/customer/own-groups/%d", gid), fmt.Sprintf("/customer/groups/%d", gid)
	code := ann.want(200, "", "GET", g+"/link", nil)["code"].(string)
	bob.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code})
	if page := bob.want(200, "", "GET", msgs, nil); page["own"].(map[string]any)["voice"] != true {
		t.Fatalf("the page may record: %v", page["own"])
	}

	// recorded by a member; one who is not in the group records nothing
	if st, out := raw(t, cat, g+"/voice", voice); st != 403 || out["error"].(map[string]any)["code"] != "NOT_MEMBER" {
		t.Fatalf("an outsider recorded: %d %v", st, out)
	}
	if st, _ := raw(t, anon, g+"/voice", voice); st != 403 {
		t.Fatalf("nobody recorded: %d", st)
	}
	if st, out := raw(t, bob, g+"/voice", []byte("not a recording")); st != 422 {
		t.Fatalf("not a recording: %d %v", st, out)
	}
	st, up := raw(t, bob, g+"/voice", voice)
	if st != 200 || up["token"] == "" || up["sec"] != 3.0 {
		t.Fatalf("recorded: %d %v", st, up)
	}
	token := up["token"].(string)
	src := "/api/v1/chat-media/" + token

	// it goes out from the one who recorded it, once
	ann.want(403, "FORBIDDEN", "POST", msgs+"/messages", map[string]any{"kind": "voice", "voice": token})
	bob.want(422, "VALIDATION", "POST", msgs+"/messages", map[string]any{"kind": "voice"})
	sent := bob.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "voice", "voice": token, "client_id": "v1"})
	if v, _ := sent["voice"].(map[string]any); sent["kind"] != "voice" || sent["status"] != "published" || v["src"] != src || v["sec"] != 3.0 {
		t.Fatalf("sent: %v", sent)
	}
	// the same message again is the same message; the recording in another is refused
	if again := bob.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "voice", "voice": token, "client_id": "v1"}); again["seq"] != sent["seq"] {
		t.Fatalf("sent again: %v", again)
	}
	bob.want(422, "VALIDATION", "POST", msgs+"/messages", map[string]any{"kind": "voice", "voice": token, "client_id": "v2"})

	// the others read it, and their list says what it is
	page := list(ann.want(200, "", "GET", msgs, nil), "messages")
	last := page[len(page)-1].(map[string]any)
	if v, _ := last["voice"].(map[string]any); last["kind"] != "voice" || v["src"] != src || v["sec"] != 3.0 || last["image"] != nil {
		t.Fatalf("the owner's page: %v", last)
	}
	var lastKind string
	if err := a.DB.QueryRow(ctx, `SELECT last_kind FROM chat_groups WHERE id=$1`, gid).Scan(&lastKind); err != nil || lastKind != "voice" {
		t.Fatalf("the list's line: %q %v", lastKind, err)
	}

	// looked for by its kind in the conversation: the voice message, with where it plays
	found := list(ann.want(200, "", "GET", fmt.Sprintf("/customer/inbox/group/%d/find?type=voice", gid), nil), "hits")
	if len(found) != 1 || found[0].(map[string]any)["what"] != "voice" || found[0].(map[string]any)["url"] != src {
		t.Fatalf("found by its kind: %v", found)
	}

	// its members play it from any point; nobody else does, the platform neither
	play := func(c *client) (int, string, string) {
		req, _ := http.NewRequest("GET", server.URL+src, nil)
		req.Header.Set("Range", "bytes=4-7")
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		head := make([]byte, 4)
		_, _ = resp.Body.Read(head)
		return resp.StatusCode, resp.Header.Get("Content-Type"), string(head)
	}
	for _, c := range []*client{ann, bob} {
		if st, mime, head := play(c); st != 206 || mime != "audio/mp4" || head != "ftyp" {
			t.Fatalf("a member playing: %d %s %q", st, mime, head)
		}
	}
	for who, c := range map[string]*client{"nobody": anon, "an outsider": cat, "the platform": admin} {
		if st, _, _ := play(c); st != 404 {
			t.Fatalf("%s played it: %d", who, st)
		}
	}

	// reported: now the platform plays it, from the group's page and from the queue
	ann.want(200, "", "POST", msgs+"/report", map[string]any{"seq": sent["seq"], "reason": "harass"})
	if st, _, head := play(admin); st != 206 || head != "ftyp" {
		t.Fatalf("the platform playing what was reported: %d %q", st, head)
	}
	view := admin.want(200, "", "GET", fmt.Sprintf("/admin/community/own-groups/%d", gid), nil)
	rep := list(view, "report_list")
	if len(rep) != 1 || rep[0].(map[string]any)["voice"] != src || rep[0].(map[string]any)["msg_kind"] != "voice" {
		t.Fatalf("the platform's page: %v", rep)
	}

	// a second one, not reported; one who left plays neither, the one who recorded it still plays their own
	cat.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code})
	st, up = raw(t, cat, g+"/voice", voice)
	if st != 200 {
		t.Fatalf("the third recorded: %d %v", st, up)
	}
	second := up["token"].(string)
	cat.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "voice", "voice": second})
	if st, _, _ := play(cat); st != 206 {
		t.Fatalf("a new member playing: %d", st)
	}
	cat.want(200, "", "POST", msgs+"/leave", nil)
	if st, _, _ := play(cat); st != 404 {
		t.Fatalf("one who left played it: %d", st)
	}
	if st, _, _ := cat.raw("/chat-media/" + second); st != 200 {
		t.Fatalf("one's own recording after leaving: %d", st)
	}

	// a recording never sent goes after a day; a sent one stays
	st, up = raw(t, bob, g+"/voice", voice)
	if st != 200 {
		t.Fatalf("recorded again: %d %v", st, up)
	}
	unsent := up["token"].(string)
	if _, err := a.DB.Exec(ctx, `UPDATE chat_media SET created_at = now() - interval '2 days' WHERE token = ANY($1)`, []string{token, second, unsent}); err != nil {
		t.Fatal(err)
	}
	if err := a.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	kept := func() string {
		var got []string
		rows, err := a.DB.Query(ctx, `SELECT token FROM chat_media WHERE token = ANY($1)`, []string{token, second, unsent})
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var x string
			_ = rows.Scan(&x)
			switch x {
			case token:
				got = append(got, "reported")
			case second:
				got = append(got, "second")
			case unsent:
				got = append(got, "unsent")
			}
		}
		return strings.Join(got, " ")
	}
	if k := kept(); !strings.Contains(k, "reported") || !strings.Contains(k, "second") || strings.Contains(k, "unsent") {
		t.Fatalf("after a day: %q", k)
	}

	// the group closed 31 days ago: what was said goes, the reported one stays for the platform
	ann.want(200, "", "POST", g+"/dissolve", map[string]any{"name": name})
	if _, err := a.DB.Exec(ctx, `UPDATE chat_groups SET dissolved_at = now() - interval '31 days' WHERE id=$1`, gid); err != nil {
		t.Fatal(err)
	}
	if err := a.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if k := kept(); k != "reported" {
		t.Fatalf("31 days after the group closed: %q", k)
	}
	var left int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND kind='voice'`, gid).Scan(&left); err != nil || left != 1 {
		t.Fatalf("voice messages left: %d %v", left, err)
	}
	// a message whose file is gone says so
	if _, err := a.DB.Exec(ctx, `DELETE FROM chat_media WHERE token=$1`, token); err != nil {
		t.Fatal(err)
	}
	rep = list(admin.want(200, "", "GET", fmt.Sprintf("/admin/community/own-groups/%d", gid), nil), "report_list")
	if len(rep) != 1 || rep[0].(map[string]any)["voice"] != nil {
		t.Fatalf("the platform's page once the file is gone: %v", rep)
	}
}
