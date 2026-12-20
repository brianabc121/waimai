package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The store's order details show each item's code before its name (brian
// 2026-12-20): an order's lines carry the code the item has now, none when it
// has none.
func TestOrderLineCode(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET code = 'A1' WHERE id = $1`, s.chicken)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET code = '' WHERE id = $1`, s.tea)
	noErr(t, err)
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{No: 1, Phone: "+639450003333", Source: "wechat"},
		ServiceType: "pickup", Accept: true,
		Items: []app.StaffLine{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}, {ItemID: s.tea, Qty: 1}},
	})
	noErr(t, err)
	codes := map[int64]string{}
	for _, it := range out.Order.Items {
		codes[it.ItemID] = it.Code
	}
	if codes[s.chicken] != "A1" || codes[s.tea] != "" {
		t.Fatalf("line codes: %+v", codes)
	}
	// renumbered later: the order shows the code the item has now
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET code = 'A9' WHERE id = $1`, s.chicken)
	noErr(t, err)
	o, err := a.GetOrder(ctx, out.Order.ID)
	noErr(t, err)
	for _, it := range o.Items {
		if it.ItemID == s.chicken && it.Code != "A9" {
			t.Fatalf("after renumbering: %q", it.Code)
		}
	}
}
