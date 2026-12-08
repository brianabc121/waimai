package httpapi_test

import (
	"bytes"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Buying for the store, the month's sheet and leaving over HTTP
// (docs/STAFF_REQUEST_DESIGN.md §7.3, §7.6, §7.7, §17.2): a purchase the
// store pays the supplier for, with an Idempotency-Key; one 小林 pays
// himself, hands the receipt in and is paid; the sheet only for whoever may
// see the accounts, settled and undone; taking 小林 off while the store owes
// him.
func TestStaffMoney2OverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	mgrName, linName := uniq("m"), uniq("l")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "老王", "role": "manager"})
	linID := owner.want(200, "", "POST", base+"/staff", map[string]any{"username": linName, "password": "password1", "display_name": "小林",
		"role": "staff"})["id"]
	mgr, lin := login(t, mgrName), login(t, linName)

	// the store pays the supplier
	sp := lin.want(200, "", "POST", "/work/requests", map[string]any{"branch_id": f.branchID, "kind": "purchase", "title": "外卖盒",
		"purchase": map[string]any{"amount": 50000, "how": "supplier", "vendor": "包装厂"}})
	if sp["no"].(string)[:3] != "CG-" || sp["purchase"].(map[string]any)["line"] != 55000.0 {
		t.Fatalf("the purchase: %v", sp)
	}
	lin.want(422, "VALIDATION", "POST", "/work/requests", map[string]any{"branch_id": f.branchID, "kind": "purchase",
		"purchase": map[string]any{"amount": 50000, "how": "supplier"}})
	mgr.want(200, "", "POST", fmt.Sprintf("%s/requests/%v/decide", base, sp["id"]), map[string]any{"action": "approve"})
	box := mgr.want(200, "", "GET", base+"/requests?box=topay", nil)
	if box["to_pay"] != 1.0 {
		t.Fatalf("to pay the supplier: %v", box)
	}
	pay := map[string]any{"request_id": sp["id"], "amount": 48000, "way": "cash"}
	mgr.want(422, "VALIDATION", "POST", base+"/staff-money/supplier", pay)
	desk.want(403, "FORBIDDEN", "POST", base+"/staff-money/supplier", pay, "Idempotency-Key", "hs-1")
	p1 := mgr.want(200, "", "POST", base+"/staff-money/supplier", pay, "Idempotency-Key", "hs-1")
	p2 := mgr.want(200, "", "POST", base+"/staff-money/supplier", pay, "Idempotency-Key", "hs-1")
	if p1["id"] != p2["id"] || p1["vendor"] != "包装厂" {
		t.Fatalf("paid: %v, again %v", p1, p2)
	}
	mgr.want(409, "PAY_TOO_MUCH", "POST", base+"/staff-money/supplier", map[string]any{"request_id": sp["id"], "amount": 7001, "way": "bank"},
		"Idempotency-Key", "hs-2")
	mgr.want(200, "", "POST", fmt.Sprintf("%s/staff-money/supplier/%v/cancel", base, p1["id"]), nil)
	got := lin.want(200, "", "POST", fmt.Sprintf("/work/requests/%v/settle", sp["id"]), nil)
	if got["purchase"].(map[string]any)["settle"] != "done" {
		t.Fatalf("it came: %v", got["purchase"])
	}

	// 小林 pays himself: the receipt, its photo, settled, paid
	own := lin.want(200, "", "POST", "/work/requests", map[string]any{"branch_id": f.branchID, "kind": "purchase", "title": "抹布",
		"purchase": map[string]any{"amount": 20000, "how": "self"}})
	lin.want(409, "INVALID_STATE", "PUT", fmt.Sprintf("/work/requests/%v/receipts", own["id"]), map[string]any{"receipts": []any{}})
	mgr.want(200, "", "POST", fmt.Sprintf("%s/requests/%v/decide", base, own["id"]), map[string]any{"action": "approve"})
	day := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	withR := lin.want(200, "", "PUT", fmt.Sprintf("/work/requests/%v/receipts", own["id"]), map[string]any{"receipts": []map[string]any{
		{"amount": 18000, "day": day, "vendor": "超市", "category": "supplies"}}})
	rc := withR["receipts"].([]any)[0].(map[string]any)
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{9}, 3000)...)
	req, _ := http.NewRequest("POST", server.URL+"/api/v1"+fmt.Sprintf("/work/requests/%v/receipts/%v/photo", own["id"], rc["id"]),
		bytes.NewReader(jpeg))
	req.Header.Set("X-Requested-With", "test")
	req.Header.Set("X-Forwarded-For", lin.ip)
	req.Header.Set("Content-Type", "application/octet-stream")
	for k, v := range lin.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("the photo: %d", resp.StatusCode)
	}
	done := lin.want(200, "", "POST", fmt.Sprintf("/work/requests/%v/settle", own["id"]), nil)
	if done["purchase"].(map[string]any)["spent"] != 18000.0 || done["money"].(map[string]any)["to_pay"] != 18000.0 {
		t.Fatalf("settled: %v %v", done["purchase"], done["money"])
	}
	// still owed 180.00: not taken off without saying so
	owner.want(409, "STAFF_UNSETTLED", "DELETE", fmt.Sprintf("%s/staff/%v", base, linID), nil)

	// the month's sheet: whoever may see the accounts
	month := time.Now().Format("2006-01")
	mgr.want(403, "FORBIDDEN", "GET", base+"/payroll?month="+month, nil)
	owner.want(422, "VALIDATION", "GET", base+"/payroll?month=2026-13", nil)
	sh := owner.want(200, "", "GET", base+"/payroll?month="+month, nil)
	var line map[string]any
	for _, x := range sh["lines"].([]any) {
		if x.(map[string]any)["user_id"] == linID {
			line = x.(map[string]any)
		}
	}
	if line == nil || line["due"] != 18000.0 || sh["can_settle"] != true {
		t.Fatalf("the sheet: %v", sh)
	}
	if st, _ := owner.do("GET", base+"/payroll?format=xlsx&month="+month, nil); st != 200 {
		t.Fatalf("the sheet as Excel: %d", st)
	}
	settle := map[string]any{"user_id": linID, "with_pay": 18000}
	owner.want(422, "VALIDATION", "POST", base+"/payroll/"+month+"/settle", settle)
	s1 := owner.want(200, "", "POST", base+"/payroll/"+month+"/settle", settle, "Idempotency-Key", "hy-1")
	owner.want(409, "PAYROLL_SETTLED", "POST", base+"/payroll/"+month+"/settle", map[string]any{"user_id": linID}, "Idempotency-Key", "hy-2")
	owner.want(200, "", "POST", fmt.Sprintf("%s/payroll/lines/%v/undo", base, s1["id"]), nil)
	owner.want(200, "", "POST", base+"/payroll/"+month+"/settle", settle, "Idempotency-Key", "hy-3")

	// square now: taken off without a word
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/staff/%v", base, linID), nil)
}
