package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Staff requests over HTTP (docs/STAFF_REQUEST_DESIGN.md §17.2): a person
// asks for a day off on the workbench with a photo, the manager sees it in
// "申请审批" and agrees; who may see and change what.
func TestStaffRequestsOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := func(p string) string { return fmt.Sprintf("%s?branch=%d", p, f.branchID) }

	mgrName, linName := uniq("m"), uniq("l")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "老王", "role": "manager"})
	linID := owner.want(200, "", "POST", base+"/staff", map[string]any{"username": linName, "password": "password1", "display_name": "小林",
		"role": "staff", "posts": []map[string]any{{"kind": "packing"}}})["id"]
	hired := time.Now().AddDate(-2, 0, 0).Format("2006-01-02")
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, linID), map[string]any{"hired_on": hired})
	owner.want(422, "VALIDATION", "PATCH", fmt.Sprintf("%s/staff/%v", base, linID), map[string]any{"hired_on": "2026-13-40"})
	for _, s := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := s.(map[string]any); m["id"] == linID && m["hired_on"] != hired {
			t.Fatalf("the hire date: %v", m)
		}
	}
	mgr, lin := login(t, mgrName), login(t, linName)

	// the workbench block, and the kinds of leave with what is left
	mine := lin.want(200, "", "GET", work("/work/requests"), nil)
	if len(mine["kinds"].([]any)) != 9 || len(mine["items"].([]any)) != 0 || mine["owner"] != false {
		t.Fatalf("my requests: %v", mine)
	}
	bal := lin.want(200, "", "GET", work("/work/leave-balance"), nil)["balances"].([]any)
	var personal any
	for _, b := range bal {
		typ := b.(map[string]any)["type"].(map[string]any)
		if typ["code"] == "personal" {
			personal = typ["id"]
		}
	}
	if personal == nil {
		t.Fatalf("the balances: %v", bal)
	}
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format("2006-01-02") }
	pv := lin.want(200, "", "GET", fmt.Sprintf("/work/leave-preview?branch=%d&type=%v&unit=day&from=%s&to=%s", f.branchID, personal, day(10), day(11)), nil)
	if pv["amount"] != 2.0 {
		t.Fatalf("the preview: %v", pv)
	}

	// asking; someone else cannot read it
	ask := map[string]any{"branch_id": f.branchID, "kind": "leave", "body": "回老家",
		"leave": map[string]any{"type_id": personal, "unit": "day", "from": day(10), "to": day(11)}}
	r := lin.want(200, "", "POST", "/work/requests", ask)
	id := r["id"]
	if r["no"] != "QJ-0001" || r["status"] != "pending" || r["can_withdraw"] != true {
		t.Fatalf("asked: %v", r)
	}
	lin.want(409, "LEAVE_OVERLAP", "POST", "/work/requests", ask)
	login(t, f.rider).want(404, "NOT_FOUND", "GET", fmt.Sprintf("/work/requests/%v", id), nil)

	// a photo, raw JPEG; not a GIF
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
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{9}, 3000)...)
	if st, _ := send(lin, fmt.Sprintf("/work/requests/%v/files", id), []byte("GIF89a")); st != 422 {
		t.Fatalf("a GIF: %d", st)
	}
	st, o := send(lin, fmt.Sprintf("/work/requests/%v/files", id), jpeg)
	if st != 200 {
		t.Fatalf("the photo: %d %v", st, o)
	}
	fid := o["id"]
	if st, _ := send(mgr, fmt.Sprintf("/work/requests/%v/files", id), jpeg); st != 403 && st != 404 {
		t.Fatalf("someone else's photo: %d", st)
	}
	for _, x := range []struct {
		c    *client
		path string
		want int
	}{{lin, "/work/request-files/%v", 200}, {mgr, base + "/request-files/%v", 200}, {desk, base + "/request-files/%v", 403}} {
		if st, _, b := x.c.raw(fmt.Sprintf(x.path, fid)); st != x.want || (st == 200 && !bytes.Equal(b, jpeg)) {
			t.Fatalf("%s: %d", x.path, st)
		}
	}

	// the order taker has no request.approve; the manager has it
	desk.want(403, "FORBIDDEN", "GET", base+"/requests", nil)
	if b := desk.want(200, "", "GET", base+"/badges?parts=requests", nil); b["requests"] != 0.0 {
		t.Fatalf("the order taker's badge: %v", b)
	}
	if b := mgr.want(200, "", "GET", base+"/badges?parts=requests", nil); b["requests"] != 1.0 {
		t.Fatalf("the manager's badge: %v", b)
	}
	box := mgr.want(200, "", "GET", base+"/requests?box=todo", nil)
	if len(box["items"].([]any)) != 1 || box["todo"] != 1.0 {
		t.Fatalf("the box: %v", box)
	}
	one := mgr.want(200, "", "GET", fmt.Sprintf("%s/requests/%v", base, id), nil)
	if one["can_decide"] != true || one["file_count"] != 1.0 || one["leave"].(map[string]any)["look"] == nil {
		t.Fatalf("one: %v", one)
	}
	mgr.want(200, "", "POST", fmt.Sprintf("%s/requests/%v/comment", base, id), map[string]any{"note": "谁顶你的班？"})
	lin.want(200, "", "POST", fmt.Sprintf("/work/requests/%v/comment", id), map[string]any{"note": "阿成"})
	mgr.want(422, "VALIDATION", "POST", fmt.Sprintf("%s/requests/%v/decide", base, id), map[string]any{"action": "return"})
	d := mgr.want(200, "", "POST", fmt.Sprintf("%s/requests/%v/decide", base, id), map[string]any{"action": "approve", "note": "好"})
	if d["status"] != "approved" || d["decided_by"] != "老王" {
		t.Fatalf("decided: %v", d)
	}
	lin.want(409, "INVALID_STATE", "POST", fmt.Sprintf("/work/requests/%v/withdraw", id), nil)
	got := lin.want(200, "", "GET", fmt.Sprintf("/work/requests/%v", id), nil)
	if got["status"] != "approved" || got["can_revoke"] != true || len(got["steps"].([]any)) < 4 {
		t.Fatalf("mine after: %v", got)
	}
	// once decided the photo stays
	if st, _ := lin.do("DELETE", fmt.Sprintf("/work/request-files/%v", fid), nil); st != 404 {
		t.Fatalf("deleting a photo after: %d", st)
	}

	// the owner's settings and kinds of leave; the manager reads them only
	mgr.want(200, "", "GET", base+"/request-settings", nil)
	set := map[string]any{"notice_days": 5, "punch_flag": 3, "proof_days": 90, "day_hours": 8}
	mgr.want(403, "OWNER_ONLY", "PUT", base+"/request-settings", set)
	if s := owner.want(200, "", "PUT", base+"/request-settings", set); s["notice_days"] != 5.0 {
		t.Fatalf("settings: %v", s)
	}
	typ := map[string]any{"name": "调班假", "unit": "day", "grant_on": "jan1", "active": true}
	mgr.want(403, "OWNER_ONLY", "POST", base+"/leave-types", typ)
	owner.want(200, "", "POST", base+"/leave-types", typ)
	if ts := mgr.want(200, "", "GET", base+"/leave-types", nil)["types"].([]any); len(ts) < 5 {
		t.Fatalf("kinds of leave: %v", ts)
	}

	// filing for someone: agreed at once
	filed := mgr.want(200, "", "POST", base+"/requests", map[string]any{"user_id": linID, "kind": "other", "title": "调到晚班"})
	if filed["status"] != "approved" || filed["filed_by"] != "老王" {
		t.Fatalf("filed: %v", filed)
	}
	mgr.want(422, "VALIDATION", "POST", base+"/requests", map[string]any{"kind": "other", "title": "x"})

	// the people's leave; the owner adds days by hand
	people := mgr.want(200, "", "GET", base+"/leave", nil)
	if len(people["people"].([]any)) < 2 {
		t.Fatalf("people: %v", people)
	}
	adj := map[string]any{"user_id": linID, "type_id": personal, "amount": 1, "reason": "补"}
	mgr.want(403, "OWNER_ONLY", "POST", base+"/leave-adjust", adj)
	rec := mgr.want(200, "", "GET", fmt.Sprintf("%s/leave/%v", base, linID), nil)
	if e := rec["entries"].([]any); len(e) != 1 || e[0].(map[string]any)["amount"] != -2.0 || e[0].(map[string]any)["no"] != "QJ-0001" {
		t.Fatalf("the two days used: %v", rec)
	}
	if mine = lin.want(200, "", "GET", work("/work/requests"), nil); len(mine["items"].([]any)) != 2 {
		t.Fatalf("mine: %v", mine)
	}
}
