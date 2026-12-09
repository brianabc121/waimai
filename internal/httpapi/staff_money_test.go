package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// The staff's money over HTTP (docs/STAFF_REQUEST_DESIGN.md §7, §17.2): 小林
// borrows on the workbench, the owner approves, the manager pays with an
// Idempotency-Key and 小林 says he got it; a claim with a receipt photo,
// the manager approves it; who may pay and who may see the accounts.
func TestStaffMoneyOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := func(p string) string { return fmt.Sprintf("%s?branch=%d", p, f.branchID) }
	mgrName, linName := uniq("m"), uniq("l")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "老王", "role": "manager"})
	linID := owner.want(200, "", "POST", base+"/staff", map[string]any{"username": linName, "password": "password1", "display_name": "小林",
		"role": "staff"})["id"]
	mgr, lin := login(t, mgrName), login(t, linName)

	// the owner's money rules
	set := owner.want(200, "", "GET", base+"/request-settings", nil)
	set["owner_over"], set["advance_cap"] = 50000, 300000
	got := owner.want(200, "", "PUT", base+"/request-settings", set)
	if got["owner_over"] != 50000.0 || got["advance_cap"] != 300000.0 {
		t.Fatalf("the settings: %v", got)
	}
	mgr.want(403, "OWNER_ONLY", "PUT", base+"/request-settings", set)

	adv := lin.want(200, "", "POST", "/work/requests", map[string]any{"branch_id": f.branchID, "kind": "advance", "body": "房租",
		"advance": map[string]any{"amount": 100000, "repay": "payroll", "per_month": 50000}})
	if adv["no"].(string)[:3] != "JK-" || adv["approver"] != "owner" || adv["amount"] != 100000.0 {
		t.Fatalf("the borrowing: %v", adv)
	}
	id := adv["id"]
	mgr.want(403, "CANNOT_DECIDE", "POST", fmt.Sprintf("%s/requests/%v/decide", base, id), map[string]any{"action": "approve"})
	r := owner.want(200, "", "POST", fmt.Sprintf("%s/requests/%v/decide", base, id), map[string]any{"action": "approve"})
	if r["can_pay"] != true || r["money"].(map[string]any)["to_pay"] != 100000.0 {
		t.Fatalf("approved: %v", r)
	}
	box := mgr.want(200, "", "GET", base+"/requests?box=topay", nil)
	if box["to_pay"] != 1.0 || len(box["items"].([]any)) != 1 {
		t.Fatalf("to pay: %v", box)
	}

	pay := map[string]any{"request_id": id, "amount": 100000, "way": "cash"}
	mgr.want(422, "VALIDATION", "POST", base+"/staff-money/pay", pay)
	desk.want(403, "FORBIDDEN", "POST", base+"/staff-money/pay", pay, "Idempotency-Key", "hp-1")
	m := mgr.want(200, "", "POST", base+"/staff-money/pay", pay, "Idempotency-Key", "hp-1")
	m2 := mgr.want(200, "", "POST", base+"/staff-money/pay", pay, "Idempotency-Key", "hp-1")
	if m["kind"] != "advance" || m2["id"] != m["id"] {
		t.Fatalf("paid: %v, again %v", m, m2)
	}
	pay["amount"] = 1
	mgr.want(409, "IDEMPOTENCY_CONFLICT", "POST", base+"/staff-money/pay", pay, "Idempotency-Key", "hp-1")

	mine := lin.want(200, "", "GET", work("/work/ledger"), nil)
	if mine["due"] != -100000.0 || mine["unconfirmed"] != 100000.0 || len(mine["entries"].([]any)) != 1 {
		t.Fatalf("my account: %v", mine)
	}
	mgr.want(404, "NOT_FOUND", "POST", fmt.Sprintf("/work/money/%v/answer", m["id"]), map[string]any{"got": true})
	lin.want(200, "", "POST", fmt.Sprintf("/work/money/%v/answer", m["id"]), map[string]any{"got": true})

	// a claim: the receipt first, its photo after
	// a day the store has had in any time zone; the drawer looked at
	// around it (the store keeps its own time zone)
	day := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	from, to := time.Now().AddDate(0, 0, -2).Format("2006-01-02"), time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	cl := lin.want(200, "", "POST", "/work/requests", map[string]any{"branch_id": f.branchID, "kind": "expense",
		"expense": map[string]any{"receipts": []map[string]any{{"amount": 30000, "day": day, "vendor": "菜市场", "category": "food"}}}})
	rc := cl["receipts"].([]any)[0].(map[string]any)
	mgr.want(409, "RECEIPT_PHOTO", "POST", fmt.Sprintf("%s/requests/%v/decide", base, cl["id"]), map[string]any{"action": "approve"})
	send := func(c *client, path string, body []byte) int {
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
		return resp.StatusCode
	}
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{9}, 3000)...)
	photo := fmt.Sprintf("/work/requests/%v/receipts/%v/photo", cl["id"], rc["id"])
	if st := send(mgr, photo, jpeg); st != 404 {
		t.Fatalf("someone else's receipt: %d", st)
	}
	if st := send(lin, photo, jpeg); st != 200 {
		t.Fatalf("the receipt photo: %d", st)
	}
	for _, x := range []struct {
		c    *client
		path string
		want int
	}{{lin, "/work/receipts/%v/photo", 200}, {mgr, base + "/receipts/%v/photo", 200}, {desk, base + "/receipts/%v/photo", 403}} {
		if st, _ := x.c.do("GET", fmt.Sprintf(x.path, rc["id"]), nil); st != x.want {
			t.Fatalf("%s: %d, want %d", x.path, st, x.want)
		}
	}
	// 300.00, under the line of 500.00: the manager's word is enough
	done := mgr.want(200, "", "POST", fmt.Sprintf("%s/requests/%v/decide", base, cl["id"]), map[string]any{"action": "approve",
		"receipts": []map[string]any{{"id": rc["id"], "ok": true}}})
	if done["status"] != "approved" || done["money"].(map[string]any)["due"] != -70000.0 {
		t.Fatalf("the claim: %v", done)
	}

	// handing back
	mgr.want(409, "NOTHING_OWED", "POST", base+"/staff-money/receive", map[string]any{"user_id": linID, "amount": 80000, "way": "cash"},
		"Idempotency-Key", "hp-2")
	mgr.want(200, "", "POST", base+"/staff-money/receive", map[string]any{"user_id": linID, "amount": 70000, "way": "bank", "ref": "GCash"},
		"Idempotency-Key", "hp-3")

	// the accounts: the owner, not a manager (no "员工往来" by default)
	mgr.want(403, "FORBIDDEN", "GET", base+"/staff-ledger", nil)
	led := owner.want(200, "", "GET", base+"/staff-ledger", nil)
	var line map[string]any
	for _, x := range led["lines"].([]any) {
		if x.(map[string]any)["user_id"] == linID {
			line = x.(map[string]any)
		}
	}
	if line == nil || line["due"] != 0.0 || led["can_pay"] != true {
		t.Fatalf("the accounts: %v", led)
	}
	one := owner.want(200, "", "GET", fmt.Sprintf("%s/staff-ledger/%v", base, linID), nil)
	if len(one["entries"].([]any)) != 3 || len(one["moves"].([]any)) != 2 {
		t.Fatalf("小林's account: %v", one)
	}
	// the drawer of the day: out 1,000.00, nothing back in cash
	rec := owner.want(200, "", "GET", fmt.Sprintf("%s/reconcile?from=%s&to=%s", base, from, to), nil)
	if st := rec["staff"].(map[string]any); st["cash_out"] != 100000.0 || st["bank_in"] != 70000.0 {
		t.Fatalf("the reconciliation: %v", rec["staff"])
	}
}
