package httpapi_test

import (
	"fmt"
	"strings"
	"testing"
)

// Buying over HTTP (docs/INVENTORY_DESIGN.md §9, §16): 进货付款 is the
// owner's (a manager has none by default) and does suppliers, orders,
// returns and the books; a manager takes goods in against an order and
// corrects a receipt, without amounts; the workbench sees the orders
// waiting for goods and takes them in, quantities only.
func TestStockPurchaseOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	work := fmt.Sprintf("/work/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鲜奶"), "unit": "ml"})
	sup := owner.want(200, "", "POST", base+"/stock/suppliers", map[string]any{"name": "马尼拉乳业", "terms": "month", "terms_days": 30,
		"lang": "zh", "items": []map[string]any{{"stock_item_id": item["id"], "name": "鲜奶 1L", "main": true}}})
	mgrName := uniq("m")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "Chen", "role": "manager"})
	mgr := login(t, mgrName)

	// the manager: no 进货付款
	mgr.want(403, "FORBIDDEN", "POST", base+"/stock/suppliers", map[string]any{"name": "x", "terms": "cash"})
	mgr.want(403, "FORBIDDEN", "GET", base+"/stock/suggest", nil)
	mgr.want(403, "FORBIDDEN", "POST", base+"/stock/orders", map[string]any{})
	mgr.want(403, "FORBIDDEN", "GET", fmt.Sprintf("%s/stock/suppliers/%v/book", base, sup["id"]), nil)
	mgr.want(403, "FORBIDDEN", "POST", base+"/stock/returns", map[string]any{})
	if l := mgr.want(200, "", "GET", base+"/stock/suppliers", nil)["suppliers"].([]any); len(l) != 2 || l[0].(map[string]any)["due"] != nil {
		t.Fatalf("the manager's suppliers: %v", l)
	}

	// the owner orders 3 L at ₱0.10 a ml and sends it
	o := owner.want(200, "", "POST", base+"/stock/orders", map[string]any{"supplier_id": sup["id"],
		"lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 3000000, "price": 10}}})
	if o["status"] != "draft" || o["total"] != 30000.0 {
		t.Fatalf("the order %v", o)
	}
	path := fmt.Sprintf("%s/stock/orders/%v", base, o["id"])
	if txt := owner.want(200, "", "GET", path+"/text", nil)["text"].(string); !strings.Contains(txt, "鲜奶 1L × 3000 毫升") {
		t.Fatalf("the text %q", txt)
	}
	owner.want(200, "", "POST", path+"/send", nil)

	// the workbench: the order waiting, no amounts; takes 2 L in at the order's price
	var kid any
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["username"] == f.kitchen {
			kid = m["id"]
		}
	}
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", base, kid), map[string]any{"stock_acts": allStockActs})
	kitchen := login(t, f.kitchen)
	open := kitchen.want(200, "", "GET", work+"/stock/orders", nil)["docs"].([]any)
	if len(open) != 1 || open[0].(map[string]any)["total"] != nil {
		t.Fatalf("the workbench's orders: %v", open)
	}
	line := open[0].(map[string]any)["lines"].([]any)[0].(map[string]any)
	if line["price"] != nil || line["amount"] != nil {
		t.Fatalf("the workbench sees prices: %v", line)
	}
	rk := kitchen.want(200, "", "POST", work+"/stock/receipts", map[string]any{"order_id": o["id"],
		"lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 2000000, "order_line": line["id"]}}}, "Idempotency-Key", uniq("r"))
	if rk["total"] != nil || rk["order_no"] != o["no"] {
		t.Fatalf("taken in on the workbench: %v", rk)
	}
	if d := owner.want(200, "", "GET", path, nil); d["status"] != "partial" {
		t.Fatalf("the order after: %v", d)
	}
	// at the order's price: owed 200.00
	if b := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/suppliers/%v/book", base, sup["id"]), nil); b["due"] != 20000.0 {
		t.Fatalf("the book %v", b)
	}

	// the manager corrects it (1.8 L came), sees no amounts
	fix := mgr.want(200, "", "POST", fmt.Sprintf("%s/stock/receipts/%v/correct", base, rk["id"]), map[string]any{"order_id": o["id"],
		"lines": []map[string]any{{"stock_item_id": item["id"], "unit_qty": 1800000, "order_line": line["id"]}}}, "Idempotency-Key", uniq("f"))
	if fix["total"] != nil || fix["corrects_no"] != rk["no"] {
		t.Fatalf("corrected: %v", fix)
	}
	if b := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/suppliers/%v/book", base, sup["id"]), nil); b["due"] != 18000.0 {
		t.Fatalf("the book after the correction %v", b)
	}
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/receipts/%v/correct", base, fix["id"]), map[string]any{})

	// the owner returns 0.5 L; the supplier still owed is not stopped
	owner.want(200, "", "POST", base+"/stock/returns", map[string]any{"supplier_id": sup["id"], "lines": []map[string]any{
		{"stock_item_id": item["id"], "unit_qty": 500000, "reason": "broken"}}}, "Idempotency-Key", uniq("t"))
	if b := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/suppliers/%v/book", base, sup["id"]), nil); b["due"] != 13000.0 {
		t.Fatalf("the book after the return %v", b)
	}
	owner.want(409, "SUPPLIER_OWED", "DELETE", fmt.Sprintf("%s/stock/suppliers/%v", base, sup["id"]), nil)
	owner.want(200, "", "POST", path+"/close", nil)
}
