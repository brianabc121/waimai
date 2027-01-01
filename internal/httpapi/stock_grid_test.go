package httpapi_test

import (
	"fmt"
	"testing"
)

// The grid's tools over HTTP (docs/INVENTORY_FORM_DESIGN.md §14.4–14.5):
// a stock item's own code, rows pasted put to stock items, a name put by
// hand remembered, what a stock item has on the way and its last prices.
func TestStockGridToolsOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	code := uniq("G")
	if len(code) > 20 {
		code = code[len(code)-20:]
	}
	milk := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鲜奶"), "unit": "ml", "code": code})
	if milk["code"] != code {
		t.Fatalf("the code kept: %v", milk)
	}
	owner.want(409, "STOCK_CODE_TAKEN", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-糖"), "unit": "g", "code": code})
	owner.want(422, "VALIDATION", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-糖"), "unit": "g", "code": "A B"})
	sugar := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-白糖"), "unit": "g"})
	supName := uniq("t-乳业")
	sup := owner.want(200, "", "POST", base+"/stock/suppliers", map[string]any{"name": supName, "terms": "cash"})

	// pasted: by the code, and a name nobody knows
	odd := uniq("t-白砂糖一号")
	lines := owner.want(200, "", "POST", base+"/stock/paste", map[string]any{"supplier_id": sup["id"], "rows": []map[string]any{
		{"name": code, "qty": "3", "price": "95"}, {"name": odd, "qty": "2"},
	}})["lines"].([]any)
	if a, b := lines[0].(map[string]any), lines[1].(map[string]any); a["stock_item_id"] != milk["id"] || a["match"] != "code" ||
		a["unit_qty"] != 3000.0 || a["price"] != 9500.0 || b["stock_item_id"] != 0.0 || b["match"] != "" {
		t.Fatalf("the rows pasted: %v", lines)
	}
	owner.want(422, "VALIDATION", "POST", base+"/stock/paste", map[string]any{"rows": []any{}})
	// put by hand: the next paste finds it
	owner.want(200, "", "POST", base+"/stock/paste/names", map[string]any{"supplier_id": sup["id"],
		"names": []map[string]any{{"name": odd, "stock_item_id": sugar["id"]}}})
	again := owner.want(200, "", "POST", base+"/stock/paste", map[string]any{"rows": []map[string]any{{"name": odd, "qty": "1"}}})["lines"].([]any)
	if a := again[0].(map[string]any); a["stock_item_id"] != sugar["id"] || a["match"] != "remembered" {
		t.Fatalf("remembered: %v", again)
	}

	// the last prices: a receipt of 2,000 ml at ₱0.12
	owner.want(200, "", "POST", base+"/stock/receipts", map[string]any{"supplier_id": sup["id"],
		"lines": []map[string]any{{"stock_item_id": milk["id"], "unit_qty": 2000000, "price": 12}}}, "Idempotency-Key", uniq("kcg"))
	b := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/items/%v/buying", base, milk["id"]), nil)
	ps := b["prices"].([]any)
	if len(ps) != 1 || b["costs"] != true {
		t.Fatalf("the prices: %v", b)
	}
	if p := ps[0].(map[string]any); p["price"] != 12.0 || p["supplier"] != supName {
		t.Fatalf("the last price: %v", p)
	}
	owner.want(404, "NOT_FOUND", "GET", base+"/stock/items/999999999/buying", nil)

	// the overview says what was used lately and each stock item's code
	for _, x := range owner.want(200, "", "GET", base+"/stock", nil)["items"].([]any) {
		if m := x.(map[string]any); m["id"] == milk["id"] && (m["recent"] != true || m["code"] != code) {
			t.Fatalf("in the overview: %v", m)
		}
	}
}
