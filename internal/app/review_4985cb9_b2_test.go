package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 4985cb9 A2-1 (docs/PRICING_CHECK.md GZ8, GZ13, sample GZ-S2): an
// order delivered free over 300.00 asked to move to an area of another fee
// moves money, though the amount to pay stays: order.change_requested says
// so, as saying yes to it does (a key without 动钱 is refused 409
// ZONE_CHANGE). Every number was worked out by hand; every step is checked.
func TestReview4985ChangeRequestMovesMoney(t *testing.T) {
	g := newGZShop(t, &app.PromotionInput{Name: "满300免配送费", Kind: "free_delivery", Threshold: 30000})
	ctx, a := context.Background(), mapsOn()
	cust, phone := customer(t)
	home := g.saveAt(t, cust, phone, "Home", g.cbd())
	office := g.saveAt(t, cust, phone, "Office", g.salcedoAt())
	key, keyID := moneyKey(t, g.branchID, 10000) // the webhooks listen once the store has a key

	// the set to 马卡蒂 CBD: 380.00 + 49.00 − 49.00 = 380.00
	o, token := g.customerOrder(t, phone, home, app.QuoteLineInput{ItemID: g.set, Qty: 1})
	if o.Totals.Total != 38000 || o.Totals.DeliveryFee != 4900 || o.Totals.Discount != 4900 {
		t.Fatalf("placed: total %d fee %d discount %d, hand-worked 380.00, 49.00, 49.00", o.Totals.Total, o.Totals.DeliveryFee,
			o.Totals.Discount)
	}
	o, err := a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	checked(t, "A2-1 placed", o.ID)

	// asked: to 萨尔塞多村, the fee 49.00 → 69.00, all of it free, 380.00
	r, err := a.CustomerEditDetails(ctx, token, phone, uniq("k"), app.CustomerDetailsInput{AddressID: &office, ExpectedTotal: i64(38000)})
	noErr(t, err)
	cr := r.Order.ChangeRequest
	if r.Mode != "request" || cr == nil || cr.Money == nil || cr.Money.FeeFrom != 4900 || cr.Money.FeeTo != 6900 ||
		cr.Money.TotalFrom != 38000 || cr.Money.TotalTo != 38000 {
		t.Fatalf("the request: %s %+v", r.Mode, cr)
	}
	checked(t, "A2-1 asked", o.ID)
	var moves bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT (previous->>'moves_money')::boolean FROM open_events
		WHERE type='order.change_requested' AND object_id=$1 ORDER BY id DESC LIMIT 1`, o.ID).Scan(&moves))
	if !moves {
		t.Fatal("order.change_requested says it moves no money: the fee goes 49.00 → 69.00")
	}

	// as the event says: a key without 动钱 is refused, the request waits
	_, err = a.AcceptChangeRequest(ctx, o.ID, cr.ID, nil, true, key)
	wantCode(t, err, "ZONE_CHANGE")
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.ChangeRequest == nil || o.ChangeRequest.Status != "pending" || o.Totals.DeliveryFee != 4900 {
		t.Fatalf("refused: %+v fee %d", o.ChangeRequest, o.Totals.DeliveryFee)
	}
	if _, all := movedToday(t, keyID); all != 0 {
		t.Fatalf("counted %d, nothing moved", all)
	}
	checked(t, "A2-1 refused", o.ID)

	// the desk says yes: 69.00 off for 69.00, 380.00, the ledger 0.00 (GZ-S2)
	o, err = a.AcceptChangeRequest(ctx, o.ID, cr.ID, nil, false, g.staff)
	noErr(t, err)
	if o.Totals.Total != 38000 || o.Totals.DeliveryFee != 6900 || o.Totals.Discount != 6900 {
		t.Fatalf("accepted: total %d fee %d discount %d, hand-worked 380.00, 69.00, 69.00", o.Totals.Total,
			o.Totals.DeliveryFee, o.Totals.Discount)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != 0 {
		t.Fatalf("ledger %s %d, hand-worked address 0.00", kind, delta)
	}
	checked(t, "A2-1 accepted", o.ID)

	// a request that moves no fee says so: the unit only
	r, err = a.CustomerEditDetails(ctx, token, phone, uniq("k"), app.CustomerDetailsInput{AddressUnit: str("12F")})
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT (previous->>'moves_money')::boolean FROM open_events
		WHERE type='order.change_requested' AND object_id=$1 ORDER BY id DESC LIMIT 1`, o.ID).Scan(&moves))
	if r.Mode != "request" || moves {
		t.Fatalf("the unit: %s, moves money %v", r.Mode, moves)
	}
	checked(t, "A2-1 the unit", o.ID)
}
