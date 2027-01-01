package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 调拨 over HTTP (docs/INVENTORY_DESIGN.md §12): the owner sends from one
// store; the other store's workbench, ticked for stock, sees what is coming
// with no amounts and takes in what came; the owner sees the amount lost on
// the way; the order taker may do none of it; 全部门店 lists both stores.
// What came short is taken in with a photo, the sending store says it bears
// it or not, the head office decides (G1); the head office sends what a
// store has left to another before it closes (G2).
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
		owner.want(200, "", "POST", b+"/features/stock", map[string]any{"on": true})
		owner.want(200, "", "PUT", b+"/stock/settings", map[string]any{"left_hint": 5})
	}
	pearl := owner.want(200, "", "POST", hq+"/stock/items", map[string]any{"class": "raw", "name": uniq("t-生珍珠"), "unit": "g"})
	// 1,000 g at ₱0.12 a gram
	owner.want(200, "", "POST", hq+"/stock/receipts", map[string]any{"supplier_name": "t",
		"lines": []map[string]any{{"stock_item_id": pearl["id"], "unit_qty": 1000000, "price": 12}}}, "Idempotency-Key", uniq("ktr"))

	desk.want(403, "FORBIDDEN", "GET", hq+"/stock/transfers", nil)
	desk.want(403, "FORBIDDEN", "POST", hq+"/stock/transfers", map[string]any{"to_branch": b2})
	list := owner.want(200, "", "GET", hq+"/stock/transfers", nil)
	if st := list["stores"].([]any); len(st) != 1 || st[0].(map[string]any)["id"] != float64(b2) || st[0].(map[string]any)["enabled"] != true {
		t.Fatalf("the other stores: %v", list["stores"])
	}
	body := map[string]any{"to_branch": b2, "lines": []map[string]any{{"stock_item_id": pearl["id"], "unit_qty": 500000}}}
	key := uniq("kt")
	d := owner.want(200, "", "POST", hq+"/stock/transfers", body, "Idempotency-Key", key)
	d2 := owner.want(200, "", "POST", hq+"/stock/transfers", body, "Idempotency-Key", key)
	if d["id"] != d2["id"] || d["no"] != "DB-0001" || d["status"] != "sent" || d["total"] != 6000.0 || d["estimated"] != true {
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
	short := map[string]any{"lines": []map[string]any{{"line_id": line["id"], "got": 450000}}}
	kitchen.want(422, "TRANSFER_PHOTO", "POST", fmt.Sprintf("%s/stock/transfers/%v/receive", work, d["id"]), short)
	code, ph := raw(t, kitchen, work+"/stock/photos", append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{7}, 2000)...))
	if code != 200 {
		t.Fatalf("the photo of what came: %d %v", code, ph)
	}
	short["photo_ids"] = []any{ph["id"]}
	got := kitchen.want(200, "", "POST", fmt.Sprintf("%s/stock/transfers/%v/receive", work, d["id"]), short)
	if got["status"] != "done" || got["got_total"] != nil || got["lines"].([]any)[0].(map[string]any)["got"] != 450000.0 ||
		got["loss_state"] != "asked" || len(got["photos"].([]any)) != 1 {
		t.Fatalf("taken in on the workbench: %v", got)
	}
	kitchen.want(409, "TRANSFER_CLOSED", "POST", fmt.Sprintf("%s/stock/transfers/%v/receive", work, d["id"]), map[string]any{})
	// the owner sees 60.00 = 54.00 + 6.00 (KC10)
	seen := owner.want(200, "", "GET", fmt.Sprintf("%s/stock/transfers/%v", hq, d["id"]), nil)
	if seen["total"] != 6000.0 || seen["estimated"] != nil || seen["got_total"] != 5400.0 || seen["loss_total"] != 600.0 || seen["loss_by"] != "from" {
		t.Fatalf("the transfer taken in: %v", seen)
	}
	owner.want(409, "TRANSFER_CLOSED", "POST", fmt.Sprintf("%s/stock/transfers/%v/back", hq, d["id"]), nil)

	// 总店 does not agree, and says why; the boss says 总店 bears it
	loss := fmt.Sprintf("%s/stock/transfers/%v/loss", hq, d["id"])
	if ov := owner.want(200, "", "GET", hq+"/stock", nil); ov["counts"].(map[string]any)["transfer_short"] != 1.0 {
		t.Fatalf("总店 is asked: %v", ov["counts"])
	}
	desk.want(403, "FORBIDDEN", "POST", loss, map[string]any{"agree": true})
	owner.want(422, "VALIDATION", "POST", loss, map[string]any{"agree": false})
	ans := owner.want(200, "", "POST", loss, map[string]any{"agree": false, "note": "装车称过"})
	if ans["loss_state"] != "disputed" || ans["loss_note"] != "装车称过" {
		t.Fatalf("not agreed: %v", ans)
	}
	owner.want(409, "TRANSFER_LOSS_CLOSED", "POST", loss, map[string]any{"agree": true})
	if l := owner.want(200, "", "GET", bgc+"/stock/transfers", nil); l["can_decide"] != true {
		t.Fatalf("the boss decides: %v", l["can_decide"])
	}
	dec := owner.want(200, "", "POST", fmt.Sprintf("%s/stock/transfers/%v/loss-decide", bgc, d["id"]), map[string]any{"by": "from"})
	if dec["loss_state"] != "decided" || dec["loss_by"] != "from" || dec["loss_total"] != 600.0 {
		t.Fatalf("decided: %v", dec)
	}

	// 全部门店
	st := owner.want(200, "", "GET", hq+"/stock/stores", nil)["stores"].([]any)
	if len(st) != 2 || st[0].(map[string]any)["amount"] != 6000.0 || st[1].(map[string]any)["amount"] != 5400.0 ||
		st[0].(map[string]any)["waste"] != 600.0 {
		t.Fatalf("全部门店: %v", st)
	}
	desk.want(403, "FORBIDDEN", "GET", hq+"/stock/stores", nil)

	// closing BGC 店: its 450 g go back to 总店 first (G2)
	closeURL := fmt.Sprintf("/hq/%d/stores/%d/close", mid, b2)
	blk := owner.want(200, "", "GET", closeURL, nil)
	if blk["stock_items"] != 1.0 || blk["stock_amount"] != 5400.0 || blk["movable"] != 1.0 || len(blk["targets"].([]any)) != 1 {
		t.Fatalf("BGC 店 has stock left: %v", blk)
	}
	owner.want(409, "CLOSE_BLOCKED", "POST", closeURL, nil)
	out := owner.want(200, "", "POST", fmt.Sprintf("/hq/%d/stores/%d/stock-out", mid, b2), map[string]any{"to_branch": f.branchID},
		"Idempotency-Key", uniq("out"))["transfers"].([]any)
	back := out[0].(map[string]any)
	if len(out) != 1 || back["status"] != "sent" || back["lines"].([]any)[0].(map[string]any)["qty"] != 450000.0 {
		t.Fatalf("剩货全部调走: %v", out)
	}
	owner.want(200, "", "POST", fmt.Sprintf("%s/stock/transfers/%v/receive", hq, back["id"]), map[string]any{})
	if blk := owner.want(200, "", "GET", closeURL, nil); blk["stock_items"] != 0.0 || blk["transfers"] != 0.0 {
		t.Fatalf("nothing left at BGC 店: %v", blk)
	}
	owner.want(200, "", "POST", closeURL, nil)
}
