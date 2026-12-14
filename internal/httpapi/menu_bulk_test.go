package httpapi_test

import (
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
