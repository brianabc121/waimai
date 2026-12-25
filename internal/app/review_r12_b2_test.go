package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// PS-S19 L (PS5, PS6, LQ5): the same with an order paid in advance. 159.00 +
// 49.00 = 208.00 by GCash, 251.40 more goods: 459.40, 251.40 at the door, in
// cash 251.00 as the courier leaves, 0.40 rounded off. The 208.00 was by
// card after all: the 251.00 in cash is what it is, so are its 0.40 off and
// what the courier paid (all three moved by 0.40, and the card's 208.00 read
// 208.40). Called off: 251.00 back to the courier, 208.00 paid in advance,
// 251.40 due again.
func TestPricingSamplePSS19_PrepaidWithACourierPaidByCard(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	gcash := payPH(t, g.store)
	cashRuleOn(t, 100, "down")
	f := g.item(t, "f251.40", 25140)
	before := g.recon(t)
	o := g.staffOrder(t, g.cbd(), gcash, app.StaffLine{ItemID: g.rice, Qty: 1})
	r, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: f, Qty: 1}}}, g.staff)
	noErr(t, err)
	o = g.packed(t, r.Order)
	if o.Totals.Total != 45940 || o.Due != 25140 || courierDue(t, o.ID) != 25100 {
		t.Fatalf("L: %d due %d cash %d; hand-worked 208.00 + 251.40 = 459.40, 251.40, 251.00", o.Totals.Total, o.Due, courierDue(t, o.ID))
	}
	o, err = withCourier(t, a, o.ID, 25100, "Rico", 9000, g.staff)
	noErr(t, err)
	at := func(step, way string) {
		t.Helper()
		rc := g.recon(t)
		if o.Totals.Total != 45900 || o.Totals.CashRound != 40 || jobCash(t, o.ID) != 25100 || reconRow(rc, way)-reconRow(before, way) != 20800 ||
			reconRow(rc, "cash")-reconRow(before, "cash") != 25100 || rc.Cash.Expected-before.Cash.Expected != 25100 {
			t.Fatalf("L %s: %d rounded %d, the courier %d, %s +%d, cash +%d, drawer +%d; hand-worked 459.00, 0.40, 251.00, +208.00, +251.00, +251.00",
				step, o.Totals.Total, o.Totals.CashRound, jobCash(t, o.ID), way, reconRow(rc, way)-reconRow(before, way),
				reconRow(rc, "cash")-reconRow(before, "cash"), rc.Cash.Expected-before.Cash.Expected)
		}
		checked(t, "PS-S19 L "+step, o.ID)
	}
	at("with the courier", "online")
	o, err = a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "card"}, g.staff)
	noErr(t, err)
	at("by card after all", "card")
	o, err = a.CourierCancel(ctx, o.ID, nil, "", g.staff)
	noErr(t, err)
	if o.PaymentStatus != "unpaid" || o.PayType != "card" || o.Totals.Total != 45940 || o.AmountReceived == nil || *o.AmountReceived != 20800 ||
		o.Due != 25140 {
		t.Fatalf("L called off: %s %q %d received %v due %d; hand-worked unpaid, card, 459.40, 208.00, 251.40", o.PaymentStatus, o.PayType,
			o.Totals.Total, o.AmountReceived, o.Due)
	}
	if d := auditOf(t, o.ID, "courier.cancelled"); d["paid_back"] != float64(25100) {
		t.Fatalf("L's call-off's audit: %+v; 251.00 back to the courier", d)
	}
	checked(t, "PS-S19 L called off", o.ID)
}
