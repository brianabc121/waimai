package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 调拨 and 要货 over HTTP (docs/INVENTORY_DESIGN.md §12): the owner sends
// from one store; the other store's workbench, ticked for stock, sees what
// is coming with no amounts and takes in what came; the owner sees the
// amount lost on the way; a request is said no to with why; the order
// taker may do none of it; 全部门店 lists both stores.
func TestStockTransferOverHTTP(t *testing.T) {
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
	cook := uniq("k2")
	if _, err := a.CreateStaff(ctx, b2, app.NewUser{Username: cook, Password: "password1", DisplayName: "cook", Role: "kitchen"}); err != nil {
		t.Fatal(err)
	}
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	hq := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	bgc := fmt.Sprintf("/merchant/branches/%d", b2)
	for _, b := range []string{hq, bgc} {
		owner.want(200, "", "PUT", b+"/stock/settings", map[string]any{"enabled": true, "left_hint": 5})
	}
	raw := owner.want(200, "", "POST", hq+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-生珍珠"), "unit": "g"})
	// 1,000 g at ₱0.12 a gram
	owner.want(200, "", "POST", hq+"/stock/receipts", map[string]any{"supplier_name": "t",
		"lines": []map[string]any{{"stock_item_id": raw["id"], "unit_qty": 1000000, "price": 12}}}, "Idempotency-Key", uniq("ktr"))

	desk.want(403, "FORBIDDEN", "GET", hq+"/stock/transfers", nil)
	desk.want(403, "FORBIDDEN", "POST", hq+"/stock/transfers", map[string]any{"to_branch": b2})
	list := owner.want(200, "", "GET", hq+"/stock/transfers", nil)
	if st := list["stores"].([]any); len(st) != 1 || st[0].(map[string]any)["id"] != float64(b2) || st[0].(map[string]any)["enabled"] != true {
		t.Fatalf("the other stores: %v", list["stores"])
	}
	body := map[string]any{"to_branch": b2, "lines": []map[string]any{{"stock_item_id": raw["id"], "unit_qty": 500000}}}
	key := uniq("kt")
	d := owner.want(200, "", "POST", hq+"/stock/transfers", body, "Idempotency-Key", key)
	d2 := owner.want(200, "", "POST", hq+"/stock/transfers", body, "Idempotency-Key", key)
	if d["id"] != d2["id"] || d["no"] != "DB-0001" || d["status"] != "sent" || d["total"] != 6000.0 {
		t.Fatalf("the transfer: %v / %v", d, d2)
	}

	// BGC 店's cook, ticked for stock, takes it in on the workbench
	var cid any
	for _, x := range owner.want(200, "", "GET", bgc+"/staff", nil)["staff"].([]any) {
		if m := x.(map[string]any); m["username"] == cook {
			cid = m["id"]
		}
	}
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%v", bgc, cid), map[string]any{"stock_acts": allStockActs})
	kitchen := login(t, cook)
	work := fmt.Sprintf("/work/branches/%d", b2)
	coming := kitchen.want(200, "", "GET", work+"/stock/transfers", nil)["docs"].([]any)
	if len(coming) != 1 {
		t.Fatalf("on the way to BGC 店: %v", coming)
	}
	c := coming[0].(map[string]any)
	line := c["lines"].([]any)[0].(map[string]any)
	if c["total"] != nil || line["amount"] != nil || line["qty"] != 500000.0 {
		t.Fatalf("the workbench sees amounts: %v", c)
	}
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/stock/transfers/%v/back", bgc, d["id"]), nil)
	got := kitchen.want(200, "", "POST", fmt.Sprintf("%s/stock/transfers/%v/receive", work, d["id"]),
		map[string]any{"lines": []map[string]any{{"line_id": line["id"], "got": 450000}}})
	if got["status"] != "done" || got["got_total"] != nil || got["lines"].([]any)[0].(map[string]any)["got"] != 450000.0 {
		t.Fatalf("taken in on the workbench: %v", got)
	}
	kitchen.want(409, "TRANSFER_CLOSED", "POST", fmt.Sprintf("%s/stock/transfers/%v/receive", work, d["id"]), map[string]any{})
	// the owner sees 60.00 = 54.00 + 6.00 (KC10)
	seen := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/transfers/%v", hq, d["id"]), nil)
	if seen["total"] != 6000.0 || seen["got_total"] != 5400.0 || seen["loss_total"] != 600.0 || seen["loss_by"] != "from" {
		t.Fatalf("the transfer taken in: %v", seen)
	}
	owner.want(409, "TRANSFER_CLOSED", "POST", fmt.Sprintf("%s/stock/transfers/%v/back", hq, d["id"]), nil)

	// a request from BGC 店, said no to with why
	rq := owner.want(200, "", "POST", bgc+"/stock/requests", map[string]any{"from_branch": f.branchID,
		"lines": []map[string]any{{"stock_item_id": raw["id"], "unit_qty": 100000}}}, "Idempotency-Key", uniq("ky"))
	if rq["no"] != "YH-0001" || rq["status"] != "sent" || rq["from_id"] != float64(f.branchID) {
		t.Fatalf("the request: %v", rq)
	}
	owner.want(422, "VALIDATION", "POST", fmt.Sprintf("%s/stock/requests/%v/close", hq, rq["id"]), map[string]any{})
	no := owner.want(200, "", "POST", fmt.Sprintf("%s/stock/requests/%v/close", hq, rq["id"]), map[string]any{"note": "不够了"})
	if no["status"] != "rejected" || no["reject_note"] != "不够了" {
		t.Fatalf("said no to: %v", no)
	}

	// 全部门店
	st := owner.want(200, "", "GET", hq+"/stock/stores", nil)["stores"].([]any)
	if len(st) != 2 || st[0].(map[string]any)["amount"] != 6000.0 || st[1].(map[string]any)["amount"] != 5400.0 ||
		st[0].(map[string]any)["waste"] != 600.0 {
		t.Fatalf("全部门店: %v", st)
	}
	desk.want(403, "FORBIDDEN", "GET", hq+"/stock/stores", nil)
}
