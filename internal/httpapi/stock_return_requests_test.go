package httpapi_test

import (
	"bytes"
	"fmt"
	"testing"
)

// 店员申请退货 over HTTP (docs/INVENTORY_FORM_DESIGN.md §11, Q13): only a
// workbench person ticked 申请退货 asks; a manager (确认店员的退货申请 by
// default, no 进货) sees the asks without amounts and sends one back or
// says no, but still may not write a return of their own.
func TestStockReturnAskOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := fmt.Sprintf("/work/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鲜奶"), "unit": "ml"})
	sup := owner.want(200, "", "POST", base+"/stock/suppliers", map[string]any{"name": "鲜奶行", "terms": "month", "terms_days": 30,
		"items": []map[string]any{{"stock_item_id": item["id"], "main": true}}})
	rk := owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_id": sup["id"],
		"lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 5000000, "price": 10}}}, "Idempotency-Key", uniq("rk"))
	mgrName := uniq("m")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "Chen", "role": "manager"})
	mgr := login(t, mgrName)

	var kid any
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["username"] == f.kitchen {
			kid = m["id"]
		}
	}
	// not ticked 申请退货: no asks
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": []string{"view", "receive", "waste"}})
	kitchen := login(t, f.kitchen)
	kitchen.want(403, "FORBIDDEN", "GET", work+"/stock/return-requests", nil)
	kitchen.want(403, "FORBIDDEN", "POST", work+"/stock/return-requests", map[string]any{})
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": allStockActs})
	kitchen = login(t, f.kitchen)
	list := kitchen.want(200, "", "GET", work+"/stock/return-requests", nil)
	rcs := list["receipts"].([]any)
	if len(rcs) != 1 || rcs[0].(map[string]any)["no"] != rk["no"] {
		t.Fatalf("the goods-in to ask from: %v", list)
	}
	line := rcs[0].(map[string]any)["lines"].([]any)[0].(map[string]any)
	if line["left"] != 5000000.0 || line["price"] != nil {
		t.Fatalf("the line %v", line)
	}
	photo := func() any {
		jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{7}, 2000)...)
		st, ph := raw(t, kitchen, work+"/stock/photos", jpeg)
		if st != 200 {
			t.Fatalf("the photo: %d %v", st, ph)
		}
		return ph["id"]
	}
	ask := func(qty int) map[string]any {
		return map[string]any{"line_id": line["id"], "unit_qty": qty, "reason": "broken", "photo_ids": []any{photo()}}
	}
	kitchen.want(422, "PHOTO_REQUIRED", "POST", work+"/stock/return-requests", map[string]any{"line_id": line["id"], "unit_qty": 1000000,
		"reason": "broken"}, "Idempotency-Key", uniq("ra"))
	kitchen.want(422, "RETURN_ASK_MORE", "POST", work+"/stock/return-requests", ask(6000000), "Idempotency-Key", uniq("ra"))
	k1 := kitchen.want(200, "", "POST", work+"/stock/return-requests", ask(1000000), "Idempotency-Key", uniq("ra"))
	k2 := kitchen.want(200, "", "POST", work+"/stock/return-requests", ask(2000000), "Idempotency-Key", uniq("ra"))
	if k1["status"] != "pending" || k1["bill"] != nil {
		t.Fatalf("the ask %v", k1)
	}
	// the workbench person may not decide it
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/return-requests/%v/return", base, k1["id"]), map[string]any{})

	// the manager: the asks without amounts; still no returns of their own
	mgr.want(403, "FORBIDDEN", "GET", base+"/stock/returns", nil)
	mgr.want(403, "FORBIDDEN", "POST", base+"/stock/returns", map[string]any{})
	got := mgr.want(200, "", "GET", base+"/stock/return-requests", nil)
	if got["pending"] != 2.0 || got["asks"].([]any)[0].(map[string]any)["bill"] != nil {
		t.Fatalf("the manager's asks %v", got)
	}
	if got := owner.want(200, "", "GET", base+"/stock/return-requests", nil); got["asks"].([]any)[1].(map[string]any)["bill"] != 10000.0 {
		t.Fatalf("the owner sees what the supplier takes off: %v", got)
	}
	back := mgr.want(200, "", "POST", fmt.Sprintf("%s/stock/return-requests/%v/return", base, k1["id"]), map[string]any{},
		"Idempotency-Key", uniq("rt"))
	if back["status"] != "returned" || back["doc_no"] == "" {
		t.Fatalf("sent back %v", back)
	}
	mgr.want(409, "RETURN_ASK_CLOSED", "POST", fmt.Sprintf("%s/stock/return-requests/%v/reject", base, k1["id"]), map[string]any{"note": "x"})
	mgr.want(422, "NOTE_REQUIRED", "POST", fmt.Sprintf("%s/stock/return-requests/%v/reject", base, k2["id"]), map[string]any{"note": ""})
	no := mgr.want(200, "", "POST", fmt.Sprintf("%s/stock/return-requests/%v/reject", base, k2["id"]), map[string]any{"note": "包装脏了，不是坏的"})
	if no["status"] != "rejected" || no["reject_note"] != "包装脏了，不是坏的" {
		t.Fatalf("refused %v", no)
	}
	mgr.want(404, "NOT_FOUND", "POST", base+"/stock/return-requests/x/waste", map[string]any{})
	mgr.want(404, "NOT_FOUND", "POST", base+"/stock/return-requests/999999999/waste", map[string]any{})

	// the asker sees what became of them
	mine := kitchen.want(200, "", "GET", work+"/stock/return-requests", nil)
	if as := mine["asks"].([]any); len(as) != 2 || as[0].(map[string]any)["status"] != "rejected" || as[1].(map[string]any)["status"] != "returned" {
		t.Fatalf("the asker's list %v", mine)
	}
	// a manager without 确认店员的退货申请 may not
	perms := owner.want(200, "", "GET", base+"/role-perms", nil)
	var mperms []any
	for _, p := range perms["manager"].([]any) {
		if p != "inventory.return_confirm" {
			mperms = append(mperms, p)
		}
	}
	owner.want(200, "", "PUT", base+"/role-perms", map[string]any{"cashier": perms["cashier"], "manager": mperms})
	mgr.want(403, "FORBIDDEN", "GET", base+"/stock/return-requests", nil)
}
