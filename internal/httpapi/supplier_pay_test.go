package httpapi_test

import (
	"fmt"
	"testing"
	"time"
)

// Paying suppliers over HTTP (docs/INVENTORY_DESIGN.md §9.5, third batch,
// second part): 进货付款 pays, takes money back, writes off and undoes, one
// payment for one key; a manager (none by default) may not; the statement;
// the reconciliation shows the drawer's cash; sending someone to buy.
func TestSupplierPayOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鲜奶"), "unit": "ml"})
	sup := owner.want(200, "", "POST", base+"/stock/suppliers", map[string]any{"name": "马尼拉乳业", "terms": "month", "terms_days": 30})
	mgrName := uniq("m")
	mgr0 := owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "Chen", "role": "manager"})
	mgr := login(t, mgrName)
	money := fmt.Sprintf("%s/stock/suppliers/%v/money", base, sup["id"])
	book := func() map[string]any {
		t.Helper()
		return owner.want(200, "", "GET", fmt.Sprintf("%s/stock/suppliers/%v/book", base, sup["id"]), nil)
	}

	// 2 L at ₱0.10 a ml: owed ₱200
	rk := owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_id": sup["id"], "lines": []map[string]any{
		{"stock_item_id": item["id"], "unit_qty": 2000000, "price": 10}}}, "Idempotency-Key", uniq("r"))
	if b := book(); b["due"] != 20000.0 || len(b["bills"].([]any)) != 1 {
		t.Fatalf("owed %v", b)
	}
	mgr.want(403, "FORBIDDEN", "POST", money, map[string]any{"kind": "pay", "amount": 100, "way": "cash"})
	if ov := mgr.want(200, "", "GET", base+"/stock", nil); ov["can_pay"] != false {
		t.Fatalf("the manager may pay: %v", ov["can_pay"])
	}

	// ₱50 from the drawer, the receipt ticked, sent twice with one key
	key := uniq("p")
	p := owner.want(200, "", "POST", money, map[string]any{"kind": "pay", "amount": 5000, "way": "cash", "docs": []any{rk["id"]}}, "Idempotency-Key", key)
	again := owner.want(200, "", "POST", money, map[string]any{"kind": "pay", "amount": 5000, "way": "cash", "docs": []any{rk["id"]}}, "Idempotency-Key", key)
	if p["id"] != again["id"] || p["doc_nos"].([]any)[0] != rk["no"] {
		t.Fatalf("paid twice, or the receipt not ticked: %v %v", p, again)
	}
	if b := book(); b["due"] != 15000.0 || len(b["moves"].([]any)) != 1 {
		t.Fatalf("after paying %v", b)
	}
	day := func(d int) string { return time.Now().UTC().AddDate(0, 0, d).Format("2006-01-02") }
	rec := owner.want(200, "", "GET", base+"/reconcile?from="+day(-1)+"&to="+day(1), nil)
	if s := rec["suppliers"].(map[string]any); s["count"] != 1.0 || s["pay_cash"] != 5000.0 || rec["cash"].(map[string]any)["supplier_out"] != 5000.0 {
		t.Fatalf("the reconciliation %v %v", rec["suppliers"], rec["cash"])
	}
	// undone: owed ₱200 again, the drawer's cash back
	owner.want(200, "", "POST", fmt.Sprintf("%s/stock/supplier-moves/%v/undo", base, p["id"]), nil)
	owner.want(409, "INVALID_STATE", "POST", fmt.Sprintf("%s/stock/supplier-moves/%v/undo", base, p["id"]), nil)
	if b := book(); b["due"] != 20000.0 {
		t.Fatalf("after undoing %v", b)
	}
	rec = owner.want(200, "", "GET", base+"/reconcile?from="+day(-1)+"&to="+day(1), nil)
	if rec["cash"].(map[string]any)["supplier_out"] != nil && rec["cash"].(map[string]any)["supplier_out"] != 0.0 {
		t.Fatalf("undone, still out of the drawer %v", rec["cash"])
	}

	// a discount at most what is owed; money back only what the supplier owes
	owner.want(409, "SUPPLIER_DISCOUNT_OVER", "POST", money, map[string]any{"kind": "discount", "amount": 20001}, "Idempotency-Key", uniq("p"))
	owner.want(409, "SUPPLIER_REFUND_OVER", "POST", money, map[string]any{"kind": "refund", "amount": 1, "way": "bank"}, "Idempotency-Key", uniq("p"))
	// without a key nothing is booked: a payment has no upper limit to stop a second copy (review 5b80f72 B05-5)
	owner.want(422, "VALIDATION", "POST", money, map[string]any{"kind": "pay", "amount": 100, "way": "cash"})
	owner.want(200, "", "POST", money, map[string]any{"kind": "discount", "amount": 1000, "note": "抹零"}, "Idempotency-Key", uniq("d"))
	owner.want(200, "", "POST", money, map[string]any{"kind": "pay", "amount": 19000, "way": "bank", "ref": "GCash 1"}, "Idempotency-Key", uniq("p"))
	st := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/suppliers/%v/statement", base, sup["id"]), nil)
	if st["closing"] != 0.0 || st["bought"] != 20000.0 || st["off"] != 1000.0 || st["paid"] != 19000.0 {
		t.Fatalf("the statement %v", st)
	}
	owner.want(422, "VALIDATION", "GET", fmt.Sprintf("%s/stock/suppliers/%v/statement?from=%s&to=%s", base, sup["id"], day(1), day(-1)), nil)

	// sending someone to buy: the staff, not the owner
	people := owner.want(200, "", "GET", base+"/stock/buy-ask", nil)["people"].([]any)
	if len(people) == 0 {
		t.Fatal("nobody to send")
	}
	owner.want(200, "", "POST", base+"/stock/buy-ask", map[string]any{"user_id": mgr0["id"], "title": "青菜 2 kg", "amount": 12000, "vendor": "菜市场"})
	owner.want(409, "BUY_PERSON", "POST", base+"/stock/buy-ask", map[string]any{"user_id": 999999999, "title": "x"})
	mgr.want(403, "FORBIDDEN", "POST", base+"/stock/buy-ask", map[string]any{"user_id": mgr0["id"], "title": "x"})
	if l := mgr.want(200, "", "GET", base+"/stock/staff-purchases", nil)["purchases"].([]any); len(l) != 0 {
		t.Fatalf("purchases waiting %v", l)
	}
}
