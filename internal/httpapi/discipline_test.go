package httpapi_test

import (
	"bytes"
	"context"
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
	var seen []map[string]any
	for _, x := range mine["rules"].([]any) {
		r := x.(map[string]any)
		seen = append(seen, map[string]any{"id": r["id"], "version": r["version"]})
	}
	if r := lin.want(200, "", "POST", work("/work/store-rules/read"), map[string]any{"seen": seen}); r["read"] != 2.0 {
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

// Fines and bonuses over HTTP (docs/STAFF_REQUEST_DESIGN.md §8.3, §8.4):
// the manager's bonus waits for the owner, then is paid against; a fine
// lessened on review and handed in; the platform turns fines' money off
// for a country.
func TestDisciplineMoneyOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='KH' WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	mgrName, linName := uniq("m"), uniq("l")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "老王", "role": "manager"})
	linID := owner.want(200, "", "POST", base+"/staff", map[string]any{"username": linName, "password": "password1", "display_name": "小林",
		"role": "staff"})["id"]
	mgr, lin := login(t, mgrName), login(t, linName)
	rule := owner.want(200, "", "POST", base+"/store-rules", map[string]any{"rules": []map[string]any{{"cat": "cash", "body": "收钱当面点清"}}})["ids"].([]any)[0]

	// the manager's bonus: waits, hidden from 小林; the owner confirms; paid
	b := mgr.want(200, "", "POST", base+"/staff-actions", map[string]any{"kind": "reward", "level": "bonus", "user_id": linID,
		"facts": "顶班", "amount": 10000, "how": "cash", "send": true})
	if b["state"] != "confirm" || b["no"] != "JL-0001" {
		t.Fatalf("bonus: %v", b)
	}
	lin.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/work/actions/%v", b["id"]), nil)
	if box := owner.want(200, "", "GET", base+"/staff-actions", nil); box["review"] != 1.0 || box["decides_money"] != true {
		t.Fatalf("the owner's box: %v", box)
	}
	mgr.want(409, "INVALID_STATE", "POST", fmt.Sprintf("%s/staff-actions/%v/confirm", base, b["id"]), map[string]any{"ok": true})
	if v := owner.want(200, "", "POST", fmt.Sprintf("%s/staff-actions/%v/confirm", base, b["id"]), map[string]any{"ok": true}); v["state"] != "effective" ||
		v["can_pay"] != true {
		t.Fatalf("confirmed: %v", v)
	}
	pay := map[string]any{"action_id": b["id"], "amount": 10000, "way": "cash"}
	mgr.want(200, "", "POST", base+"/staff-money/pay", pay, "Idempotency-Key", "dm-h1")
	mgr.want(409, "PAY_TOO_MUCH", "POST", base+"/staff-money/pay", pay, "Idempotency-Key", "dm-h2")

	// a fine: explained, lessened, handed in
	fn := owner.want(200, "", "POST", base+"/staff-actions", map[string]any{"kind": "fine", "level": "fine", "user_id": linID, "rule_id": rule,
		"facts": "少收 50", "amount": 5000, "how": "cash", "send": true})
	if fn["state"] != "explaining" || fn["no"] != "FK-0001" {
		t.Fatalf("fine: %v", fn)
	}
	lin.want(200, "", "POST", fmt.Sprintf("/work/actions/%v/explain", fn["id"]), map[string]any{"text": "找错钱了"})
	v := owner.want(200, "", "POST", fmt.Sprintf("%s/staff-actions/%v/review", base, fn["id"]), map[string]any{"result": "lessen",
		"note": "第一次", "amount": 3000})
	if v["state"] != "effective" || v["amount"] != 3000.0 || v["from_amount"] != 5000.0 || v["can_collect"] != true {
		t.Fatalf("lessened: %v", v)
	}
	mgr.want(200, "", "POST", base+"/staff-money/receive", map[string]any{"action_id": fn["id"], "amount": 3000, "way": "cash"},
		"Idempotency-Key", "dm-h3")
	if my := lin.want(200, "", "GET", fmt.Sprintf("/work/actions?branch=%d", f.branchID), nil); len(my["items"].([]any)) != 2 {
		t.Fatalf("mine: %v", my)
	}

	// the platform: by country; not for the store's people
	admin := adminClient(t)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/discipline-countries", nil)
	admin.want(200, "", "PUT", "/admin/discipline-countries/kh", map[string]any{"fine_money": false, "law_note": "柬埔寨劳动法不许扣工资罚款"})
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/discipline-countries/KH", map[string]any{"fine_money": true})
	})
	found := false
	for _, c := range admin.want(200, "", "GET", "/admin/discipline-countries", nil)["countries"].([]any) {
		if c := c.(map[string]any); c["country"] == "KH" && c["fine_money"] == false {
			found = true
		}
	}
	if !found {
		t.Fatal("KH not listed")
	}
	owner.want(422, "FINE_NO_MONEY", "POST", base+"/staff-actions", map[string]any{"kind": "fine", "level": "fine", "user_id": linID,
		"rule_id": rule, "facts": "x", "amount": 1000, "how": "cash", "send": true})
	if box := owner.want(200, "", "GET", base+"/staff-actions", nil); box["law"].(map[string]any)["fine_money"] != false {
		t.Fatalf("the law: %v", box["law"])
	}
}

// Suggestions, the honour board and a person's file over HTTP
// (docs/STAFF_REQUEST_DESIGN.md §8.2, §8.4, §8.5).
func TestDisciplineHintsAndFileOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	mgrName, linName := uniq("m"), uniq("l")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "老王", "role": "manager"})
	linID := owner.want(200, "", "POST", base+"/staff", map[string]any{"username": linName, "password": "password1", "display_name": "小林",
		"role": "staff"})["id"]
	mgr, lin := login(t, mgrName), login(t, linName)

	// the suggestions: the manager reads them and sets one aside
	if h := mgr.want(200, "", "GET", base+"/staff-actions/hints", nil); h["hints"] == nil {
		t.Fatalf("hints: %v", h)
	}
	desk.want(403, "FORBIDDEN", "GET", base+"/staff-actions/hints", nil)
	mgr.want(200, "", "POST", base+"/staff-actions/hints/drop", map[string]any{"key": fmt.Sprintf("attendance:%v:2026-09", linID)})
	mgr.want(422, "VALIDATION", "POST", base+"/staff-actions/hints/drop", map[string]any{"key": "x"})

	// the honour board: on, praise sent, 小林 puts it there
	owner.want(200, "", "PUT", base+"/discipline-settings", map[string]any{"note_months": 6, "written_months": 12, "final_months": 12,
		"late_hint": 3, "honor_board": true})
	p := owner.want(200, "", "POST", base+"/staff-actions", map[string]any{"kind": "reward", "level": "praise", "user_id": linID,
		"facts": "顾客点名表扬", "send": true})
	work := fmt.Sprintf("/work/actions?branch=%d", f.branchID)
	if m := lin.want(200, "", "GET", work, nil); m["honor"] == nil || m["items"].([]any)[0].(map[string]any)["can_public"] != true {
		t.Fatalf("mine: %v", m)
	}
	if x := lin.want(200, "", "POST", fmt.Sprintf("/work/actions/%v/public", p["id"]), map[string]any{"on": true}); x["public"] != true {
		t.Fatalf("public: %v", x)
	}
	mgr.want(404, "NOT_FOUND", "POST", fmt.Sprintf("/work/actions/%v/public", p["id"]), map[string]any{"on": false})
	if b := lin.want(200, "", "GET", work, nil)["honor"].(map[string]any)["items"].([]any); len(b) != 1 {
		t.Fatalf("board: %v", b)
	}

	// the file: the owner sees the money, the manager not, the desk nothing
	file := fmt.Sprintf("%s/staff/%v/file", base, linID)
	if x := owner.want(200, "", "GET", file, nil); x["name"] != "小林" || x["money"] == nil || len(x["actions"].([]any)) != 1 {
		t.Fatalf("owner's file: %v", x)
	}
	if x := mgr.want(200, "", "GET", file, nil); x["money"] != nil || x["requests"] == nil {
		t.Fatalf("manager's file: %v", x)
	}
	desk.want(403, "FORBIDDEN", "GET", file, nil)
	lin.want(403, "FORBIDDEN", "GET", file, nil)
}
