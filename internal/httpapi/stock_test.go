package httpapi_test

import (
	"fmt"
	"testing"
)

// Inventory over HTTP (docs/INVENTORY_DESIGN.md §17, §21.2): who may see and
// change what; goods in once for one key; a manager sees no costs by default.
func TestStockOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)

	// the order taker has neither permission by default
	desk.want(403, "FORBIDDEN", "GET", base+"/stock", nil)
	desk.want(403, "FORBIDDEN", "PUT", base+"/stock/settings", map[string]any{"enabled": true, "left_hint": 5})

	ov := owner.want(200, "", "GET", base+"/stock", nil)
	if ov["settings"].(map[string]any)["enabled"] != false || ov["can_cost"] != true {
		t.Fatalf("before it is on: %v", ov)
	}
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"enabled": true, "left_hint": 5})
	item := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": "t-抹茶粉", "unit": "g",
		"units": []map[string]any{{"name": "罐", "factor": 500000, "buy_default": true}}})
	id := item["id"]
	one := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/items/%v", base, id), nil)
	unit := one["units"].([]any)[0].(map[string]any)["id"]

	// two tins at ₱250 a tin, sent twice with one key: taken in once
	body := map[string]any{"supplier_name": "t", "lines": []map[string]any{{"stock_item_id": id, "unit_id": unit, "unit_qty": 2000, "price": 25000}}}
	d1 := owner.want(200, "", "POST", base+"/stock/receipts", body, "Idempotency-Key", "kc-http-1-"+uniq("k"))
	key := uniq("kc")
	d2 := owner.want(200, "", "POST", base+"/stock/receipts", body, "Idempotency-Key", key)
	d3 := owner.want(200, "", "POST", base+"/stock/receipts", body, "Idempotency-Key", key)
	if d2["id"] != d3["id"] || d1["id"] == d2["id"] || d1["total"] != 50000.0 {
		t.Fatalf("goods in: %v / %v / %v", d1, d2, d3)
	}
	one = owner.want(200, "", "GET", fmt.Sprintf("%s/stock/items/%v", base, id), nil)
	lv := one["level"].(map[string]any)
	if lv["qty"] != 2000000.0 || lv["amount"] != 100000.0 || lv["avg_price"] != 50000.0 {
		t.Fatalf("four tins are 2000 g at ₱0.50 a gram: %v", lv)
	}

	// a manager may take goods in and manage, but sees no costs by default
	mgrName := uniq("mgr")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": mgrName, "password": "password1", "display_name": "Chen", "role": "manager"})
	mgr := login(t, mgrName)
	mov := mgr.want(200, "", "GET", base+"/stock", nil)
	if mov["can_cost"] != false || mov["amount"] != nil {
		t.Fatalf("a manager sees costs: %v", mov)
	}
	for _, x := range mov["items"].([]any) {
		l := x.(map[string]any)["level"].(map[string]any)
		if l["amount"] != nil || l["avg_price"] != nil || l["last_price"] != nil {
			t.Fatalf("a manager sees what %v cost: %v", x.(map[string]any)["name"], l)
		}
	}
	md := mgr.want(200, "", "POST", base+"/stock/receipts", body, "Idempotency-Key", uniq("kc"))
	if md["total"] != nil {
		t.Fatalf("a manager sees the total of goods in: %v", md)
	}
	mgr.want(200, "", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "count", "qty": 4})
	desk.want(403, "FORBIDDEN", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "count", "qty": 1})

	// an item still in a recipe cannot be stopped
	owner.want(200, "", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "recipe",
		"lines": []map[string]any{{"stock_item_id": id, "qty": 5000}}})
	owner.want(409, "STOCK_ITEM_USED", "DELETE", fmt.Sprintf("%s/stock/items/%v", base, id), nil)
	tab := owner.want(200, "", "GET", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), nil)
	if tab["mode"] != "recipe" || len(tab["lines"].([]any)) != 1 {
		t.Fatalf("the item's stock: %v", tab)
	}
}

// 仍然卖 over HTTP (docs/INVENTORY_DESIGN.md §7.3): selling what sold out by
// its stock anyway takes the permission to set items sold out.
func TestStockForceOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"enabled": true, "left_hint": 5})
	owner.want(200, "", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "count", "qty": 1})
	quote := func(force bool) map[string]any {
		return map[string]any{"service_type": "pickup", "force_stock": force,
			"items": []any{map[string]any{"item_id": f.itemID, "qty": 2}}}
	}
	desk := login(t, f.cashier)
	desk.want(409, "ITEM_UNAVAILABLE", "POST", base+"/staff-quotes", quote(false))
	q := desk.want(200, "", "POST", base+"/staff-quotes", quote(true))
	if q["total"] == nil && q["totals"] == nil {
		t.Fatalf("sold anyway, a quote: %v", q)
	}
	// without 设置售罄 the order taker cannot
	tb := owner.want(200, "", "GET", base+"/role-perms", nil)
	cashier := []string{}
	for _, p := range tb["cashier"].([]any) {
		if p != "menu.soldout" {
			cashier = append(cashier, p.(string))
		}
	}
	owner.want(200, "", "PUT", base+"/role-perms", map[string]any{"cashier": cashier, "manager": tb["manager"]})
	desk = login(t, f.cashier)
	desk.want(403, "FORBIDDEN", "POST", base+"/staff-quotes", quote(true))
	desk.want(403, "FORBIDDEN", "POST", base+"/staff-orders", map[string]any{"service_type": "pickup", "force_stock": true,
		"member": map[string]any{"phone": "+639171230001", "source": "wechat"},
		"items":  []any{map[string]any{"item_id": f.itemID, "qty": 2}}}, "Idempotency-Key", uniq("kc"))
}
