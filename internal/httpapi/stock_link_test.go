package httpapi_test

import (
	"fmt"
	"testing"
)

// Selling a stock item as it is (docs/INVENTORY_DESIGN.md §27.19) over
// HTTP: the goods named so, hanging one on it, a new stock item taking a
// good along, and the 用料 tab's 按件 out of a stock item the store has.
func TestStockSellOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})

	// who manages stock only
	desk.want(403, "FORBIDDEN", "GET", base+"/stock/sell-goods?q=tea", nil)
	desk.want(403, "FORBIDDEN", "POST", base+"/stock/items/1/sell", map[string]any{"item_id": f.itemID})
	goods := owner.want(200, "", "GET", base+"/stock/sell-goods?q=TEA", nil)["goods"].([]any)
	if len(goods) != 1 || goods[0].(map[string]any)["mode"] != "" || goods[0].(map[string]any)["name"] != "tea" {
		t.Fatalf("the goods named tea: %v", goods)
	}

	// a new 成品 named as the good takes it along
	made := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "product", "name": "tea", "unit": "瓶",
		"stop": true, "stop_default": true, "sell_items": []any{f.itemID}})
	sid := fmt.Sprint(made["id"])
	tab := owner.want(200, "", "GET", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), nil)
	if tab["mode"] != "count" || fmt.Sprint(tab["stock_item_id"]) != sid {
		t.Fatalf("tea sold out of the new one: %v", tab)
	}
	counts := tab["counts"].([]any)
	if len(counts) == 0 || fmt.Sprint(counts[0].(map[string]any)["id"]) != sid || counts[0].(map[string]any)["unit"] != "瓶" {
		t.Fatalf("what tea can be sold out of: %v", counts)
	}
	owner.want(409, "ITEM_TAKES_STOCK", "POST", base+"/stock/items/"+sid+"/sell", map[string]any{"item_id": f.itemID})
	owner.want(404, "NOT_FOUND", "POST", base+"/stock/items/"+sid+"/sell", map[string]any{"item_id": 999999999})

	// the 用料 tab: back to its own count, then to the stock item by its id
	tab = owner.want(200, "", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "count", "stock_item_id": 0, "qty": 4})
	if tab["qty"] != 4000.0 || fmt.Sprint(tab["stock_item_id"]) == sid {
		t.Fatalf("its own count of 4: %v", tab)
	}
	tab = owner.want(200, "", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "count", "stock_item_id": made["id"]})
	if fmt.Sprint(tab["stock_item_id"]) != sid || tab["qty"] != 0.0 {
		t.Fatalf("back on the 瓶: %v", tab)
	}
	// with nothing taking it, the overview still lists it; the goods list says how tea is taken
	if g := owner.want(200, "", "GET", base+"/stock/sell-goods?q=tea", nil)["goods"].([]any)[0].(map[string]any); g["mode"] != "count" || g["stock"] != "tea" {
		t.Fatalf("tea now: %v", g)
	}
}

// 下架用到它们的商品 over HTTP (docs/INVENTORY_DESIGN.md 27.21): who sees
// stock sees the goods using a stock item; only who edits the menu takes
// them off sale.
func TestStockGoodsOffOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	owner.want(200, "", "POST", base+"/features/stock", map[string]any{"on": true})
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	tab := owner.want(200, "", "PUT", fmt.Sprintf("%s/items/%d/stock", base, f.itemID), map[string]any{"mode": "count", "qty": 4})
	sid := fmt.Sprint(tab["stock_item_id"])

	// the order taker has no stock permission by default; with 日常 they look but cannot 下架
	desk := login(t, f.cashier)
	desk.want(403, "FORBIDDEN", "GET", base+"/stock/goods-using?ids="+sid, nil)
	tb := owner.want(200, "", "GET", base+"/role-perms", nil)
	cashier := []string{"inventory.daily"}
	for _, p := range tb["cashier"].([]any) {
		if p != "menu.edit" {
			cashier = append(cashier, p.(string))
		}
	}
	owner.want(200, "", "PUT", base+"/role-perms", map[string]any{"cashier": cashier, "manager": tb["manager"]})
	desk = login(t, f.cashier)
	out := desk.want(200, "", "GET", base+"/stock/goods-using?ids="+sid+",x", nil)
	goods := out["goods"].([]any)
	if len(goods) != 1 || fmt.Sprint(goods[0].(map[string]any)["id"]) != fmt.Sprint(f.itemID) ||
		goods[0].(map[string]any)["uses"].([]any)[0].(map[string]any)["how"] != "count" || len(out["items"].([]any)) != 1 {
		t.Fatalf("the goods using it: %v", out)
	}
	off := map[string]any{"item_ids": []int64{f.itemID}, "stock_item_ids": []any{tab["stock_item_id"]}}
	desk.want(403, "FORBIDDEN", "POST", base+"/stock/goods-off", off)
	owner.want(422, "VALIDATION", "GET", base+"/stock/goods-using?ids=", nil)
	res := owner.want(200, "", "POST", base+"/stock/goods-off", off)
	if res["changed"] != 1.0 || res["action"] != "unpublish" {
		t.Fatalf("taken off sale: %v", res)
	}
	if g := owner.want(200, "", "GET", base+"/stock/goods-using?ids="+sid, nil)["goods"].([]any)[0].(map[string]any); g["published"] != false {
		t.Fatalf("now off sale: %v", g)
	}
}
