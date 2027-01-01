package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The open API's stock documents, batch 2 下 (docs/OPEN_API_DESIGN.md §6.2
// 库存): goods in, write-offs and their approval, a count from its sheet to
// posted, a transfer between two stores of the merchant; each the stock
// page's function, with its ids as strings.
func TestOpenStockWrites(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if err := a.EnsurePlatformAdmin(ctx, "admin-test", "password1"); err != nil {
		t.Fatal(err)
	}
	var adminID, mid int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username='admin-test'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	b2, err := a.CreateBranch(ctx, app.AdminActor{ID: adminID}, mid, app.BranchInput{Name: "BGC", Slug: uniq("h2")})
	if err != nil {
		t.Fatal(err)
	}
	owner := twoStepOwner(t, f)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	for _, b := range []int64{f.branchID, b2} {
		owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/features/stock", b), map[string]any{"on": true})
		owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/stock/settings", b), map[string]any{"left_hint": 5})
	}
	milk := owner.want(200, "", "POST", base+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-鲜奶"), "unit": "ml"})
	milkID := fmt.Sprint(milk["id"])
	_, mgrKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermInventoryDaily, app.PermInventoryManage,
		app.PermInventoryCost}})
	_, dailyKey := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermInventoryDaily}})
	o, daily := newOpenCall(t, mgrKey), newOpenCall(t, dailyKey)
	w := func(oc *openCall, status int, code, method, path string, body any) map[string]any {
		t.Helper()
		_, out, _ := oc.write(status, code, method, path, body, "Idempotency-Key", uniq("idem"))
		if d, ok := out["data"].(map[string]any); ok {
			return d
		}
		return out
	}
	store := fmt.Sprintf("/stores/%d", f.branchID)

	// goods in: 10,000 ml at ₱0.10; paying for them is money; sent twice, one receipt
	in := map[string]any{"supplier_name": "t", "lines": []map[string]any{{"stock_item_id": milkID, "unit_qty": 10000000, "price": 10}}}
	key := uniq("idem")
	_, first, raw := o.write(201, "", "POST", store+"/stock/receipts", in, "Idempotency-Key", key)
	_, _, again := o.write(201, "", "POST", store+"/stock/receipts", in, "Idempotency-Key", key)
	r := first["data"].(map[string]any)
	if string(again) != string(raw) || r["total"].(float64) != 100000 || r["lines"].([]any)[0].(map[string]any)["stock_item_id"] != milkID {
		t.Fatalf("receipt: %s", raw)
	}
	if _, ok := r["id"].(string); !ok {
		t.Fatalf("ids are strings: %v", r)
	}
	w(o, 403, "KEY_NOT_ALLOWED", "POST", store+"/stock/receipts", map[string]any{"supplier_name": "t",
		"lines": in["lines"], "pay": map[string]any{"way": "cash", "amount": 100000}})
	w(newOpenCall(t, func() string {
		_, k := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
		return k
	}()), 403, "FORBIDDEN", "POST", store+"/stock/receipts", in)

	// write-offs: a small one goes at once; a big one waits for a manager
	reason := map[string]string{}
	for _, x := range owner.want(200, "", "GET", base+"/stock/waste-reasons", nil)["reasons"].([]any) {
		m := x.(map[string]any)
		reason[m["code"].(string)] = fmt.Sprint(m["id"])
	}
	waste := func(ml int) map[string]any {
		return map[string]any{"reason_id": reason["spilled"], "lines": []map[string]any{{"stock_item_id": milkID, "unit_qty": ml * 1000}}}
	}
	small := w(daily, 201, "", "POST", store+"/stock/wastes", waste(100))
	if small["status"] == "waiting" {
		t.Fatalf("a small write-off waits: %v", small)
	}
	// a manager turns one down: nothing leaves the books
	no := w(daily, 201, "", "POST", store+"/stock/wastes", waste(5500))
	if no = w(o, 200, "", "POST", store+"/stock/wastes/"+no["id"].(string)+"/reject", map[string]any{"note": "量不对，重新报"}); no["status"] != "rejected" {
		t.Fatalf("turned down: %v", no)
	}
	big := w(daily, 201, "", "POST", store+"/stock/wastes", waste(6000)) // ₱600.00, over the ₱500.00 line
	if big["status"] != "waiting" {
		t.Fatalf("a big write-off goes at once: %v", big)
	}
	w(daily, 403, "FORBIDDEN", "POST", store+"/stock/wastes/"+big["id"].(string)+"/approve", map[string]any{})
	if big = w(o, 200, "", "POST", store+"/stock/wastes/"+big["id"].(string)+"/approve", map[string]any{}); big["status"] == "waiting" {
		t.Fatalf("approved: %v", big)
	}

	// a count: 3,900 ml left on the books, 3,500 counted, posted by the manager key
	sheet := owner.want(200, "", "POST", base+"/stock/count-sheets", map[string]any{"name": uniq("每天"), "item_ids": []any{milk["id"]}})
	cnt := w(daily, 201, "", "POST", store+"/stock/counts", map[string]any{"sheet_id": fmt.Sprint(sheet["id"])})
	cid := cnt["id"].(string)
	line := fmt.Sprintf("%s/stock/counts/%s/lines/%s", store, cid, milkID)
	w(daily, 422, "VALIDATION", "PUT", line, map[string]any{"qty": -1})
	w(daily, 200, "", "PUT", line, map[string]any{"qty": 3500000})
	if cnt = w(daily, 200, "", "POST", fmt.Sprintf("%s/stock/counts/%s/submit", store, cid), map[string]any{}); cnt["status"] != "submitted" {
		t.Fatalf("handed in: %v", cnt)
	}
	w(daily, 403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/counts/%s/post", store, cid), map[string]any{})
	if cnt = w(o, 200, "", "POST", fmt.Sprintf("%s/stock/counts/%s/post", store, cid), map[string]any{}); cnt["status"] != "posted" {
		t.Fatalf("posted: %v", cnt)
	}
	var left int64
	if err := a.DB.QueryRow(ctx, `SELECT qty FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`, f.branchID, mustID(milkID)).Scan(&left); err != nil || left != 3500000 {
		t.Fatalf("milk after the count: %d %v", left, err)
	}

	// a transfer to the other store, taken in there by the same key
	w(daily, 403, "FORBIDDEN", "POST", store+"/stock/transfers", map[string]any{"to_branch": fmt.Sprint(b2)})
	tr := w(o, 201, "", "POST", store+"/stock/transfers", map[string]any{"to_branch": fmt.Sprint(b2),
		"lines": []map[string]any{{"stock_item_id": milkID, "unit_qty": 100000}}})
	if tr["status"] != "sent" || tr["to_id"] != fmt.Sprint(b2) {
		t.Fatalf("sent: %v", tr)
	}
	if got := w(o, 200, "", "POST", fmt.Sprintf("/stores/%d/stock/transfers/%s/receive", b2, tr["id"]), map[string]any{}); got["status"] != "done" || got["got_total"].(float64) != 1000 {
		t.Fatalf("taken in: %v", got)
	}

	_, doc := o.want(200, "", "GET", "/openapi.json")
	paths := doc["paths"].(map[string]any)
	for _, pth := range []string{"/stores/{store}/stock/receipts", "/stores/{store}/stock/wastes/{waste}/approve",
		"/stores/{store}/stock/counts/{count}/lines/{stock_item}", "/stores/{store}/stock/transfers/{transfer}/receive"} {
		if paths[pth] == nil {
			t.Fatalf("openapi.json has no %s", pth)
		}
	}
}
