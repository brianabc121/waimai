package httpapi

import (
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 21f1e0c (R11), batch 3: what the kitchen and a rider are sent of
// an order.

// B28a…B30-11, B37-8, B37-6: the kitchen reads no money (the balance
// waiting on the customer's word, what a courier was paid) and, of a change
// of rider, only that there is one; a rider is never sent the digits a bag
// is taken over by.
func TestReviewR11B3KitchenAndRiderViews(t *testing.T) {
	swap := func() *app.SwapLine {
		return &app.SwapLine{ID: 1, Mode: "remake", Status: "going", Tail: "919", NoHead: "20261222180243492", Address: "1 Ayala Ave",
			FromName: "Jun", FromPhone: "+639170000002", ToName: "Rommel", ToPhone: "+639170000003", MeetNote: "7-Eleven"}
	}
	o := staffOrder()
	o.CreditWanted, o.CreditVerifyID = 5000, 7
	o.CourierFail = &app.CourierFailInfo{Fee: 3000}
	o.Swap = swap()
	k := kitchenView(o)
	if k.CreditWanted != 0 || k.CreditVerifyID != 0 || k.CourierFail == nil || k.CourierFail.Fee != 0 {
		t.Fatalf("the kitchen reads money: wanted %d by code %d, the courier's %+v", k.CreditWanted, k.CreditVerifyID, k.CourierFail)
	}
	if k.Swap == nil || *k.Swap != (app.SwapLine{Mode: "remake", Status: "going"}) {
		t.Fatalf("the kitchen's change of rider: %+v; the way and the state only", k.Swap)
	}

	r := staffOrder()
	r.Swap = swap()
	r = riderView(r)
	if r.Swap == nil || r.Swap.Tail != "" {
		t.Fatalf("a rider is sent the ticket's digits: %+v", r.Swap)
	}
	if r.Swap.Address != "1 Ayala Ave" || r.Swap.MeetNote != "7-Eleven" || r.Swap.NoHead == "" {
		t.Fatalf("what the rider needs of the change went too: %+v", r.Swap)
	}
}
