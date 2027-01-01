package httpapi_test

import (
	"fmt"
	"testing"
)

// 加工单 and batches over HTTP (docs/INVENTORY_DESIGN.md §6.3, §13): the
// back office makes and undoes a batch and sees its cost; a workbench person
// ticked for stock makes one with no cost shown, the same key once, and
// cannot undo; the order taker may do neither; a stock item's batches are
// read by both.
func TestStockMakeOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := fmt.Sprintf("/work/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	rawName := uniq("t-生珍珠")
	raw := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": rawName, "unit": "g"})
	// 1,000 g at ₱0.12 a gram
	owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_name": "t",
		"lines": []map[string]any{{"stock_item_id": raw["id"], "unit_qty": 1000000, "price": 12}}}, "Idempotency-Key", uniq("kmr"))
	pearl := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "semi", "name": uniq("t-熟珍珠"), "unit": "g",
		"semi_mode": "stock", "batch_qty": 2000000, "parts": []map[string]any{{"stock_item_id": raw["id"], "qty": 900000}}})

	list := owner.want(200, "", "GET", base+"/stock/makes", nil)
	found := false
	for _, x := range list["semis"].([]any) {
		found = found || x.(map[string]any)["id"] == pearl["id"]
	}
	if !found {
		t.Fatalf("the semi-finished items to make: %v", list["semis"])
	}
	d := owner.want(200, "", "POST", base+"/stock/makes", map[string]any{"stock_item_id": pearl["id"], "batches": 1000, "qty": 1900000},
		"Idempotency-Key", uniq("km"))
	if d["no"] == nil || d["total"] != 10800.0 || d["yield_bp"] != 9500.0 || d["status"] != "posted" {
		t.Fatalf("the batch: %v", d)
	}
	desk.want(403, "FORBIDDEN", "POST", base+"/stock/makes", map[string]any{"stock_item_id": pearl["id"], "batches": 1000})
	desk.want(403, "FORBIDDEN", "GET", fmt.Sprintf("%s/stock/items/%v/batches", base, raw["id"]), nil)
	desk.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/makes/%v/undo", base, d["id"]), nil)
	un := owner.want(200, "", "POST", fmt.Sprintf("%s/stock/makes/%v/undo", base, d["id"]), nil)
	if un["status"] != "voided" {
		t.Fatalf("undone: %v", un)
	}
	owner.want(409, "DOC_UNDONE", "POST", fmt.Sprintf("%s/stock/makes/%v/undo", base, d["id"]), nil)
	// a raw item is not made
	owner.want(422, "VALIDATION", "POST", base+"/stock/makes", map[string]any{"stock_item_id": raw["id"], "batches": 1000})

	// the kitchen, ticked for stock on the staff page
	var kid any
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["username"] == f.kitchen {
			kid = m["id"]
		}
	}
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": allStockActs})
	kitchen := login(t, f.kitchen)
	key := uniq("kmw")
	body := map[string]any{"stock_item_id": pearl["id"], "batches": 1000}
	w1 := kitchen.want(200, "", "POST", work+"/stock/makes", body, "Idempotency-Key", key)
	w2 := kitchen.want(200, "", "POST", work+"/stock/makes", body, "Idempotency-Key", key)
	if w1["id"] != w2["id"] || w1["total"] != nil || w1["qty"] != 2000000.0 {
		t.Fatalf("a batch on the workbench: %v / %v", w1, w2)
	}
	for _, x := range w1["lines"].([]any) {
		if x.(map[string]any)["amount"] != nil {
			t.Fatalf("the workbench shows what was used cost: %v", x)
		}
	}
	mine := kitchen.want(200, "", "GET", work+"/stock/makes", nil)
	if docs := mine["docs"].([]any); len(docs) != 1 || docs[0].(map[string]any)["id"] != w1["id"] {
		t.Fatalf("the kitchen's own batches: %v", mine["docs"])
	}
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/makes/%v/undo", base, w1["id"]), nil)
	seen := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/makes/%v", base, w1["id"]), nil)
	if seen["total"] != 10800.0 {
		t.Fatalf("the owner sees the cost of the kitchen's batch: %v", seen)
	}

	// kept by its expiry: what was on the book is one batch with no date
	owner.want(200, "", "PUT", fmt.Sprintf("%s/stock/items/%v", base, raw["id"]), map[string]any{"class": "raw", "name": rawName,
		"unit": "g", "expiry": true, "near_days": 3})
	for _, c := range []*client{owner, kitchen} {
		path := fmt.Sprintf("%s/stock/items/%v/batches", base, raw["id"])
		if c == kitchen {
			path = fmt.Sprintf("%s/stock/items/%v/batches", work, raw["id"])
		}
		bs := c.want(200, "", "GET", path, nil)["batches"].([]any)
		if len(bs) != 1 || bs[0].(map[string]any)["expires_on"] != "" || bs[0].(map[string]any)["left"] != 100000.0 {
			t.Fatalf("the batches: %v", bs)
		}
	}
}
