package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// Bulk on and off sale over HTTP (docs/BULK_OFFSALE_DESIGN.md §4.3): the
// order taker may sell out and restock many at once but not take goods off
// sale or delete them; that refuses the whole request. Deleted goods are
// listed for those who edit the menu, and come back off sale.
func TestBulkItemsOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	ids := []int64{f.itemID, 999999999}

	out := desk.want(200, "", "POST", base+"/items/bulk", map[string]any{"ids": ids, "action": "sold_out"})
	if out["changed"].(float64) != 1 || len(out["skipped"].([]any)) != 1 || out["skipped"].([]any)[0].(map[string]any)["why"] != "gone" {
		t.Fatalf("cashier sells out: %v", out)
	}
	kitchen.want(200, "", "POST", base+"/items/bulk", map[string]any{"ids": ids, "action": "in_stock"})
	for _, act := range []string{"unpublish", "publish", "archive", "restore"} {
		desk.want(403, "FORBIDDEN", "POST", base+"/items/bulk", map[string]any{"ids": ids, "action": act})
	}
	desk.want(403, "FORBIDDEN", "GET", base+"/items/deleted", nil)
	owner.want(422, "VALIDATION", "POST", base+"/items/bulk", map[string]any{"ids": []int64{}, "action": "unpublish"})
	owner.want(422, "VALIDATION", "POST", base+"/items/bulk", map[string]any{"ids": ids, "action": "explode"})

	out = owner.want(200, "", "POST", base+"/items/bulk", map[string]any{"ids": ids, "action": "archive"})
	if out["changed"].(float64) != 1 || out["action"] != "archive" {
		t.Fatalf("owner deletes: %v", out)
	}
	out = owner.want(200, "", "GET", base+"/items/deleted", nil)
	items := out["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["by"] != "O" || items[0].(map[string]any)["at"] == nil {
		t.Fatalf("deleted: %v", out)
	}
	out = owner.want(200, "", "POST", base+"/items/bulk", map[string]any{"ids": []int64{f.itemID}, "action": "restore"})
	if out["changed"].(float64) != 1 {
		t.Fatalf("restore: %v", out)
	}
	m := owner.want(200, "", "GET", base+"/menu", nil)
	it := m["categories"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)
	if it["published"] != false {
		t.Fatalf("a good brought back is off sale: %v", it)
	}
	// the platform: 选中全部 gets every match of the search in one store, and the
	// bulk answer is the same as the store's
	admin := adminClient(t)
	out = admin.want(200, "", "GET", fmt.Sprintf("/admin/items?branch_id=%d&ids=1", f.branchID), nil)
	if got := out["ids"].([]any); len(got) != 1 || got[0].(float64) != float64(f.itemID) {
		t.Fatalf("ids: %v", out)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/items?ids=1", nil)
	out = admin.want(200, "", "POST", fmt.Sprintf("/admin/branches/%d/items/bulk", f.branchID), map[string]any{"ids": ids, "action": "publish"})
	if out["changed"].(float64) != 1 || out["skipped"].([]any)[0].(map[string]any)["why"] != "gone" {
		t.Fatalf("admin publish: %v", out)
	}
	// another store's owner reaches nothing here
	other := newFixture(t)
	login(t, other.owner).want(404, "NOT_FOUND", "POST", base+"/items/bulk", map[string]any{"ids": ids, "action": "publish"})
}

// 按工作台上下架 over HTTP (docs/BULK_OFFSALE_DESIGN.md §13): only who edits
// the menu; the station's goods, off sale and back.
func TestStationSaleOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	st := owner.want(200, "", "POST", base+"/stations", map[string]any{"name": "烧烤台", "active": true})
	sid := fmt.Sprint(st["id"])
	if _, err := a.DB.Exec(context.Background(), `UPDATE menu_items SET needs_prep = true, station_id = $1 WHERE id = $2`, st["id"], f.itemID); err != nil {
		t.Fatal(err)
	}

	desk.want(403, "FORBIDDEN", "GET", base+"/items/station-goods?ids="+sid, nil)
	desk.want(403, "FORBIDDEN", "POST", base+"/items/station-sale", map[string]any{"item_ids": []int64{f.itemID}, "station_ids": []any{st["id"]}, "action": "unpublish"})
	v := owner.want(200, "", "GET", base+"/items/station-goods?ids="+sid, nil)
	goods := v["goods"].([]any)
	if len(goods) != 1 || fmt.Sprint(goods[0].(map[string]any)["id"]) != fmt.Sprint(f.itemID) || len(v["stations"].([]any)) == 0 {
		t.Fatalf("the station's goods: %v", v)
	}
	for _, act := range []string{"unpublish", "publish"} {
		res := owner.want(200, "", "POST", base+"/items/station-sale", map[string]any{"item_ids": []int64{f.itemID}, "station_ids": []any{st["id"]}, "action": act})
		if res["changed"] != 1.0 || res["action"] != act {
			t.Fatalf("%s: %v", act, res)
		}
	}
	owner.want(422, "VALIDATION", "POST", base+"/items/station-sale", map[string]any{"item_ids": []int64{f.itemID}, "station_ids": []any{}, "action": "unpublish"})
}
