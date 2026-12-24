package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 店铺拼单码 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ31): one code a brand, a
// new one that puts the old out, printed under receipts, scanned and
// counted; a group order started from it is a group order started on the
// store's page, its money as ever (checked at each step).

func runCodeOf(t *testing.T, bid int64, u *app.User, brand int64) *app.RunCode {
	t.Helper()
	list, err := testApp.RunCodes(context.Background(), bid, u)
	noErr(t, err)
	for _, c := range list {
		if c.BrandID == brand {
			return c
		}
	}
	t.Fatalf("no code for brand %d: %s", brand, toJSON(t, list))
	return nil
}

func TestGroupRunStoreCode(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	owner := userByLogin(t, g.ownerName)
	rice := g.goods(t, "卤肉饭", 15000)
	var slug string
	var storeNo int
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug, store_no FROM brands WHERE id=$1`, g.brand).Scan(&slug, &storeNo))

	// one a brand, made the first time the desk asks, the same after
	c := runCodeOf(t, g.branchID, owner, g.brand)
	code := c.Code
	if len(code) != 8 || c.Receipt || c.Scans != 0 || c.Starts != 0 || c.Orders != 0 || c.Slug != slug || c.StoreNo != storeNo || c.Brand == "" {
		t.Fatalf("the brand's code: %s", toJSON(t, c))
	}
	if again := runCodeOf(t, g.branchID, owner, g.brand); again.Code != code {
		t.Fatalf("a second look made another code: %s, %s", code, again.Code)
	}

	// under the receipts only when the store says so
	r, err := a.RunCodeReceipt(ctx, g.branchID, g.brand)
	noErr(t, err)
	if r.Code != "" {
		t.Fatalf("printed before it was turned on: %s", toJSON(t, r))
	}
	c, err = a.SetRunCodeReceipt(ctx, g.branchID, owner, g.brand, true)
	noErr(t, err)
	if !c.Receipt || c.Code != code {
		t.Fatalf("turned on: %s", toJSON(t, c))
	}
	r, err = a.RunCodeReceipt(ctx, g.branchID, g.brand)
	noErr(t, err)
	if r.Code != code || r.Slug != slug || r.StoreNo != storeNo {
		t.Fatalf("the receipt's code: %s", toJSON(t, r))
	}

	// scanned: whose it is, counted
	s, err := a.ScanRunCode(ctx, " "+strings.ToUpper(code)+" ", false)
	noErr(t, err)
	if s.BrandID != g.brand || s.Slug != slug || s.StoreNo != storeNo {
		t.Fatalf("the code scanned: %s", toJSON(t, s))
	}
	_, err = a.ScanRunCode(ctx, code, false)
	noErr(t, err)
	// back from signing in, the same visit: whose it is, not counted again
	s, err = a.ScanRunCode(ctx, code, true)
	noErr(t, err)
	if s.BrandID != g.brand {
		t.Fatalf("the code again: %s", toJSON(t, s))
	}
	_, err = a.ScanRunCode(ctx, "nothing1", false)
	wantCode(t, err, "RUN_CODE_NOT_FOUND")

	// a group order started from it is one started on the page (FX1), counted
	v := g.storeStart(t, func(in *app.GOrderIn) { in.Code = code })
	if v.Origin != "store" || v.GroupID != 0 || v.State != "open" {
		t.Fatalf("started from the code: %s", toJSON(t, v))
	}
	if c := runCodeOf(t, g.branchID, owner, g.brand); c.Scans != 2 || c.Starts != 1 || c.Orders != 0 {
		t.Fatalf("after two scans and a start: %s", toJSON(t, c))
	}
	g.add(t, g.ann, v.ID, one(rice))
	o := g.order(t, v.ID)
	checked(t, "从店铺拼单码发起的拼单下单", o.ID)
	// 卤肉饭 150.00 + the area's fee 49.00: nothing of the code in its money
	if o.Totals.Subtotal != 15000 || o.Totals.DeliveryFee != 4900 || o.Totals.Total != 19900 {
		t.Fatalf("the order of a group order from the code: %+v", o.Totals)
	}
	if c := runCodeOf(t, g.branchID, owner, g.brand); c.Starts != 1 || c.Orders != 1 {
		t.Fatalf("after its order: %s", toJSON(t, c))
	}

	// 换一个码: the old one opens nothing more, and starts count for nothing
	c, err = a.ResetRunCode(ctx, g.branchID, owner, g.brand)
	noErr(t, err)
	if c.Code == code || len(c.Code) != 8 || !c.Receipt {
		t.Fatalf("a new code: %s (old %s)", toJSON(t, c), code)
	}
	_, err = a.ScanRunCode(ctx, code, true)
	wantCode(t, err, "RUN_CODE_NOT_FOUND")
	old := g.storeStart(t, func(in *app.GOrderIn) { in.Code = code })
	var from bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT from_code FROM group_carts WHERE id=$1`, old.ID).Scan(&from))
	if from {
		t.Fatalf("a group order from the old code was counted")
	}
	if r, err := a.RunCodeReceipt(ctx, g.branchID, g.brand); err != nil || r.Code != c.Code {
		t.Fatalf("the receipt after a new code: %v %v", r, err)
	}

	// another store's brand is none of this desk's; off the receipts again
	other := newGShop(t, 4900, nil)
	_, err = a.ResetRunCode(ctx, g.branchID, owner, other.brand)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.SetRunCodeReceipt(ctx, g.branchID, owner, other.brand, true)
	wantCode(t, err, "NOT_FOUND")
	c, err = a.SetRunCodeReceipt(ctx, g.branchID, owner, g.brand, false)
	noErr(t, err)
	if r, _ := a.RunCodeReceipt(ctx, g.branchID, g.brand); c.Receipt || r.Code != "" {
		t.Fatalf("turned off: %s, %s", toJSON(t, c), toJSON(t, r))
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE branch_id=$1 AND action LIKE 'group_run.code_%'`, g.branchID).Scan(&n))
	if n != 3 {
		t.Fatalf("audit lines %d", n)
	}
}
