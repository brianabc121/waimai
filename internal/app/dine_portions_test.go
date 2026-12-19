package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// S73 (brian 2026-12-19): at a table, staff add one extra more than once, as
// on the delivery desk (九层塔 ×3). The store includes tax 12%, service 5%,
// no packaging at a table. 盐酥鸡 169.00, spice required (mild free), extras
// at most two kinds: basil +10.00, garlic +5.00.
//
//	round 1: 盐酥鸡 × 2, mild, basil × 3, garlic × 1:
//	  a portion 169.00 + 3 × 10.00 + 5.00 = 204.00, the line 2 × 204.00 = 408.00
//	  service 408.00 × 5% = 20.40; payable 408.00 + 20.40 = 428.40
//	  tax (included) 428.40 × 12/112 = 45.90
//	the guests send one back before it is made (their reason):
//	  204.00, service 10.20; payable 214.20, tax 214.20 × 12/112 = 22.95
//	closed in cash with 220.00: change 5.80
func TestPricingSampleS73_TableExtraPortions(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cat, err := a.SaveCategory(ctx, s.branchID, 0, app.CategoryInput{Name: "炸物"})
	noErr(t, err)
	id, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Code: "A1", Name: "盐酥鸡", Price: 16900,
		Published: true, NeedsPrep: true, Groups: []app.OptionGroupInput{
			{Name: "辣度", MinSelect: 1, MaxSelect: 1, Options: []app.OptionInput{{Name: "微辣"}, {Name: "大辣"}}},
			{Name: "加料", MinSelect: 0, MaxSelect: 2, Options: []app.OptionInput{
				{Name: "加九层塔", PriceDelta: 1000}, {Name: "加蒜", PriceDelta: 500}}}}})
	noErr(t, err)
	it := adminItem(t, s.branchID, id)
	mild := optionOf(groupOf(it, "辣度"), "微辣").ID
	extras := groupOf(it, "加料")
	basil, garlic := optionOf(extras, "加九层塔").ID, optionOf(extras, "加蒜").ID
	if extras.Qty {
		t.Fatal("the item's own extras do not allow portions by themselves; only staff take several")
	}
	tbl, _ := s.table(t, "S73")
	bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	sid := bill.SessionID

	// guests ordering at the table still name an extra once
	dup := app.QuoteLineInput{ItemID: id, Qty: 1, OptionIDs: []int64{mild, basil, basil}}
	_, err = a.AddBatch(ctx, sid, "qr", uniq("k"), batch(dup), app.Actor{Type: "guest"})
	wantCode(t, err, "VALIDATION")
	// staff: at most 20 portions of one extra
	many := app.QuoteLineInput{ItemID: id, Qty: 1, OptionIDs: []int64{mild}}
	for range 21 {
		many.OptionIDs = append(many.OptionIDs, basil)
	}
	_, err = a.AddBatch(ctx, sid, "staff", uniq("k"), batch(many), s.staff)
	wantCode(t, err, "OPTIONS_INVALID")

	// round 1 from the desk: basil three times, garlic once, two portions
	bill, err = a.AddBatch(ctx, sid, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: id, Qty: 2,
		OptionIDs: []int64{mild, basil, basil, basil, garlic}}), s.staff)
	noErr(t, err)
	o := bill.Order
	checked(t, "S73 round 1 with basil ×3", o.ID)
	if len(o.Items) != 1 {
		t.Fatalf("one line: %+v", o.Items)
	}
	line := o.Items[0]
	if line.UnitPrice != 20400 || line.LineTotal != 40800 {
		t.Fatalf("S73 line %d × 2 = %d, hand-worked 204.00 × 2 = 408.00", line.UnitPrice, line.LineTotal)
	}
	var b3, g1 bool
	for _, op := range line.Options {
		switch op.OptionID {
		case basil:
			b3 = op.Qty == 3 && op.PriceDelta == 3000 && op.Name == "加九层塔 ×3"
		case garlic:
			g1 = op.Qty == 0 && op.PriceDelta == 500 && op.Name == "加蒜"
		}
	}
	if !b3 || !g1 {
		t.Fatalf("the extras as kept on the line: %+v", line.Options)
	}
	if tt := o.Totals; tt.Subtotal != 40800 || tt.ServiceCharge != 2040 || tt.TaxAmount != 4590 || tt.Total != 42840 {
		t.Fatalf("S73 round 1: %+v, hand-worked 408.00 + 20.40 = 428.40, tax 45.90 included", tt)
	}

	// one sent back before the kitchen made it, the guests' reason
	r, err := a.VoidLine(ctx, line.ID, app.VoidInput{Qty: 1, Reason: "点多了", ReasonKind: "customer"}, s.staff, true)
	noErr(t, err)
	checked(t, "S73 one sent back", r.Order.ID)
	if tt := r.Order.Totals; tt.Subtotal != 20400 || tt.ServiceCharge != 1020 || tt.TaxAmount != 2295 || tt.Total != 21420 {
		t.Fatalf("S73 after the void: %+v, hand-worked 204.00 + 10.20 = 214.20, tax 22.95 included", tt)
	}

	// made, served, paid in cash
	for _, x := range r.Order.Items {
		if x.PrepStatus == "cancelled" {
			continue
		}
		_, err = a.SetItemStatus(ctx, o.ID, x.ID, "ready", s.staff)
		noErr(t, err)
	}
	bill, err = a.GetBill(ctx, sid)
	noErr(t, err)
	closed, err := a.CloseTable(ctx, sid, app.CloseInput{ExpectedManifest: bill.Order.ManifestVersion, AmountReceived: 22000}, s.staff)
	noErr(t, err)
	checked(t, "S73 closed in cash", closed.Order.ID)
	if co := closed.Order; co.PaymentStatus != "paid" || co.Totals.Total != 21420 || co.AmountReceived == nil || *co.AmountReceived != 22000 {
		t.Fatalf("S73 closed: %s %+v received %v", co.PaymentStatus, co.Totals, co.AmountReceived)
	}
}
