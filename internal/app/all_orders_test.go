package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The 全部订单 page has every kind of order (docs/ORDER_TYPES_DESIGN.md §8.1,
// brian 2026-12-29); the delivery desk's own list stays as it was.

func orderIDs(orders []*app.Order) []int64 {
	out := []int64{}
	for _, o := range orders {
		out = append(out, o.ID)
	}
	return out
}

func allOrders(t *testing.T, branchID int64, scope string, k app.AllKinds, ids ...int64) []*app.Order {
	t.Helper()
	out, err := testApp.ListAllOrders(context.Background(), branchID, scope, k, ids...)
	noErr(t, err)
	return out
}

func TestAllOrdersDineIn(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	tableID, _ := s.table(t, "08")
	bill, err := a.OpenTable(ctx, tableID, 2, nil, s.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 1}), s.staff)
	noErr(t, err)
	pickup := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})

	on := allOrders(t, s.branchID, "active", app.AllKinds{})
	if !slices.Equal(orderIDs(on), []int64{bill.Order.ID, pickup.ID}) {
		t.Fatalf("in progress: %v", orderIDs(on))
	}
	if on[0].TableName != "08" || on[0].TableID != tableID || on[1].TableID != 0 {
		t.Fatalf("the table of the bill: %q %d, of a pickup %d", on[0].TableName, on[0].TableID, on[1].TableID)
	}
	if got := allOrders(t, s.branchID, "active", app.AllKinds{}, bill.Order.ID); !slices.Equal(orderIDs(got), []int64{bill.Order.ID}) {
		t.Fatalf("read again by its id: %v", orderIDs(got))
	}
	if got := allOrders(t, s.branchID, "history", app.AllKinds{}); len(got) != 0 {
		t.Fatalf("history before the check-out: %v", orderIDs(got))
	}
	// the desk's list has no dine-in bill, as before
	desk, err := a.ListOrders(ctx, s.branchID, "active")
	noErr(t, err)
	if !slices.Equal(orderIDs(desk), []int64{pickup.ID}) {
		t.Fatalf("desk: %v", orderIDs(desk))
	}

	_, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{ExpectedManifest: bill.Order.ManifestVersion, AmountReceived: bill.Order.Totals.Total}, s.staff)
	noErr(t, err)
	if got := allOrders(t, s.branchID, "active", app.AllKinds{}); !slices.Equal(orderIDs(got), []int64{pickup.ID}) {
		t.Fatalf("in progress after the check-out: %v", orderIDs(got))
	}
	past := allOrders(t, s.branchID, "history", app.AllKinds{})
	if !slices.Equal(orderIDs(past), []int64{bill.Order.ID}) || past[0].TableName != "08" || past[0].TableID != 0 {
		t.Fatalf("history after the check-out: %v", orderIDs(past))
	}
	if got := allOrders(t, s.branchID, "deleted", app.AllKinds{Service: true, Parcel: true}); len(got) != 0 {
		t.Fatalf("deleted: %v", orderIDs(got))
	}
}

func TestAllOrdersService(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	line := app.ServiceLineInput{Guest: 1, ItemID: s.cut}
	kept, gone := s.book(t, phone, s.at(2, 11, 0), line), s.book(t, phone, s.at(3, 11, 0), line)
	noErr(t, a.CancelService(ctx, gone.ID, "store", "x", s.staff0()))
	all := app.AllKinds{Service: true}
	if got := allOrders(t, s.branchID, "active", all); !slices.Equal(orderIDs(got), []int64{kept.ID}) || got[0].Service == nil {
		t.Fatalf("in progress: %v", orderIDs(got))
	}
	if got := allOrders(t, s.branchID, "history", all); !slices.Equal(orderIDs(got), []int64{gone.ID}) {
		t.Fatalf("history: %v", orderIDs(got))
	}
	// not for who may not see service orders
	for _, scope := range []string{"active", "history"} {
		if got := allOrders(t, s.branchID, scope, app.AllKinds{Parcel: true}); len(got) != 0 {
			t.Fatalf("%s without the permission: %v", scope, orderIDs(got))
		}
	}
}

func TestAllOrdersParcel(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Lin")
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{s.stored(t, c, 1000, 10000, 0)},
		LineID: s.air, How: "pickup", PointID: s.point})
	noErr(t, err)
	o := s.shipment(t, placed.AccessToken)
	if got := allOrders(t, s.branchID, "active", app.AllKinds{Parcel: true}); !slices.Equal(orderIDs(got), []int64{o.ID}) || got[0].Parcel == nil {
		t.Fatalf("in progress: %v", orderIDs(got))
	}
	if got := allOrders(t, s.branchID, "active", app.AllKinds{Service: true}); len(got) != 0 {
		t.Fatalf("without the permission: %v", orderIDs(got))
	}
}
