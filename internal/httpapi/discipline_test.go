package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// The store's rules, warnings and praise over HTTP
// (docs/STAFF_REQUEST_DESIGN.md §17.2): the owner writes the rules, the
// person reads them on the workbench; the manager writes a warning with a
// photo, the person signs for it and explains; who may see what.
func TestDisciplineOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := func(p string) string { return fmt.Sprintf("%s?branch=%d", p, f.branchID) }

	mgrName, linName, chengName := uniq("m"), uniq("l"), uniq("c")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "老王", "role": "manager"})
	linID := owner.want(200, "", "POST", base+"/staff", map[string]any{"username": linName, "password": "password1", "display_name": "小林",
		"role": "staff"})["id"]
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": chengName, "password": "password1", "display_name": "阿成", "role": "staff"})
	mgr, lin, cheng := login(t, mgrName), login(t, linName), login(t, chengName)

	// the rules: the owner writes them, the manager reads them
	rules := []map[string]any{{"cat": "attendance", "body": "按排班准时到店", "level": "note"}, {"cat": "grooming", "body": "戴帽子"}}
	mgr.want(403, "OWNER_ONLY", "POST", base+"/store-rules", map[string]any{"rules": rules})
	ids := owner.want(200, "", "POST", base+"/store-rules", map[string]any{"rules": rules})["ids"].([]any)
	if got := mgr.want(200, "", "GET", base+"/store-rules", nil)["rules"].([]any); len(got) != 2 {
		t.Fatalf("rules: %v", got)
	}
	lin.want(403, "FORBIDDEN", "GET", base+"/store-rules", nil)
	mine := lin.want(200, "", "GET", work("/work/store-rules"), nil)
	if mine["unread"] != 2.0 {
		t.Fatalf("my rules: %v", mine)
	}
	if r := lin.want(200, "", "POST", work("/work/store-rules/read"), map[string]any{}); r["read"] != 2.0 {
		t.Fatalf("read: %v", r)
	}
	owner.want(200, "", "PUT", base+"/discipline-settings", map[string]any{"note_months": 3, "written_months": 12, "final_months": 12})
	if s := mgr.want(200, "", "GET", base+"/discipline-settings", nil); s["note_months"] != 3.0 {
		t.Fatalf("settings: %v", s)
	}

	// a warning: the order taker cannot, the manager can
	in := map[string]any{"kind": "warning", "level": "note", "user_id": linID, "rule_id": ids[0], "facts": "12-02 迟到 12 分钟"}
	desk.want(403, "FORBIDDEN", "POST", base+"/staff-actions", in)
	desk.want(403, "FORBIDDEN", "GET", base+"/staff-actions", nil)
	w := mgr.want(200, "", "POST", base+"/staff-actions", in)
	id := w["id"]
	if w["no"] != "JG-0001" || w["state"] != "draft" || w["months"] != 3.0 {
		t.Fatalf("draft: %v", w)
	}
	h := mgr.want(200, "", "GET", fmt.Sprintf("%s/staff-actions/hint?user=%v&rule=%v", base, linID, ids[0]), nil)
	if h["level"] != "note" || h["rule"].(map[string]any)["read_at"] == nil {
		t.Fatalf("hint: %v", h)
	}
	// a photo, raw JPEG
	send := func(c *client, path string, body []byte) (int, map[string]any) {
		req, _ := http.NewRequest("POST", server.URL+"/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("X-Requested-With", "test")
		req.Header.Set("X-Forwarded-For", c.ip)
		req.Header.Set("Content-Type", "application/octet-stream")
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{7}, 2000)...)
	st, o := send(mgr, fmt.Sprintf("%s/staff-actions/%v/files", base, id), jpeg)
	if st != 200 {
		t.Fatalf("photo: %d %v", st, o)
	}
	fid := o["id"]
	// the draft is not the person's yet
	lin.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/work/actions/%v", id), nil)
	if st, _, _ := lin.raw(fmt.Sprintf("/staff-action-files/%v", fid)); st != 404 {
		t.Fatalf("a draft's photo: %d", st)
	}
	in["send"] = true
	w = mgr.want(200, "", "PUT", fmt.Sprintf("%s/staff-actions/%v", base, id), in)
	if w["state"] != "effective" || len(w["files"].([]any)) != 1 {
		t.Fatalf("sent: %v", w)
	}

	// the person: reads, sees the photo, signs, explains; a colleague cannot
	my := lin.want(200, "", "GET", work("/work/actions"), nil)
	if my["to_ack"] != 1.0 {
		t.Fatalf("mine: %v", my)
	}
	for _, x := range []struct {
		c    *client
		want int
	}{{lin, 200}, {mgr, 200}, {cheng, 404}, {desk, 404}} {
		if st, _, b := x.c.raw(fmt.Sprintf("/staff-action-files/%v", fid)); st != x.want || (st == 200 && !bytes.Equal(b, jpeg)) {
			t.Fatalf("the photo to %s: %d", x.c.ip, st)
		}
	}
	cheng.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/work/actions/%v", id), nil)
	cheng.want(404, "NOT_FOUND", "POST", fmt.Sprintf("/work/actions/%v/ack", id), nil)
	if a := lin.want(200, "", "POST", fmt.Sprintf("/work/actions/%v/ack", id), nil); a["ack_at"] == nil {
		t.Fatalf("ack: %v", a)
	}
	if e := lin.want(200, "", "POST", fmt.Sprintf("/work/actions/%v/explain", id), map[string]any{"text": "爆胎"}); e["explain"] != "爆胎" {
		t.Fatalf("explain: %v", e)
	}
	// no machine translation set up here: said so, not a failure of ours
	cheng.want(404, "NOT_FOUND", "POST", fmt.Sprintf("/staff-actions/%v/translate", id), map[string]any{"lang": "en"})
	mgr.want(503, "TRANSLATE_OFF", "POST", fmt.Sprintf("/staff-actions/%v/translate", id), map[string]any{"lang": "en"})
	// photos come off a draft only; revoked with a reason
	mgr.want(409, "INVALID_STATE", "DELETE", fmt.Sprintf("%s/action-files/%v", base, fid), nil)
	mgr.want(422, "VALIDATION", "POST", fmt.Sprintf("%s/staff-actions/%v/revoke", base, id), map[string]any{})
	if r := mgr.want(200, "", "POST", fmt.Sprintf("%s/staff-actions/%v/revoke", base, id), map[string]any{"note": "看错了"}); r["state"] != "revoked" {
		t.Fatalf("revoked: %v", r)
	}
	if box := mgr.want(200, "", "GET", base+"/staff-actions?kind=warning", nil); len(box["items"].([]any)) != 1 {
		t.Fatalf("box: %v", box)
	}
}
