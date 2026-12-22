package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// PS-S17 (rules PS8, PS9; review 21f1e0c B34+B35-6, F14-4): an order paid
// from the customer's balance after its change was given goes to another
// rider.
//
// M: 331.00 + 49.00 of delivery = 380.00, cash on delivery, ₱500 said:
// 500 − 380 = 120.00 of change. N: 306.00 + 49.00 = 355.00, ₱400 said:
// 45.00 of change. The customer of M holds 380.00 of store balance.
//
//   - M given to Rommel with its 120.00: the drawer −120.00.
//   - The customer pays M from the balance, 380.00: nothing to take at the
//     door (the order is written paid when it is delivered), the balance
//     0. The desk shows M's change as given, 120.00, to bring back
//     0 + 120.00.
//   - The desk gives M and N to Juan in one tap, with what it shows (M:
//     change 120.00, 0 at the door; N: 45.00, 355.00): Rommel's 120.00 is
//     back in the drawer, Juan gets none for M and 45.00 for N: out
//     120.00 + 45.00 = 165.00, in 120.00, the drawer −45.00. (Before: the
//     tap was refused, "an order with nothing to take at the door gets no
//     change", and neither order went to Juan.)
//
// Change typed for an order with nothing to take and none given stays
// refused (PS-S12's K).
func TestPricingSamplePSS17_PaidSinceGoesToAnotherRider(t *testing.T) {
	p := newPSShop(t)
	g := p.gzShop
	ctx, a := context.Background(), mapsOn()
	cust, phone := p.withBalanceOf(t, 38000)
	at := g.cbd()
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: g.item(t, "M", 33100), Qty: 1}}}, phone)
	noErr(t, err)
	tender := int64(50000)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", CashTender: &tender})
	noErr(t, err)
	m, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	m, err = a.Accept(ctx, m.ID, 0, g.staff)
	noErr(t, err)
	n := cashOrder(t, g, 40000, app.StaffLine{ItemID: g.item(t, "N", 30600), Qty: 1})
	if m.Totals.Total != 38000 || m.Due != 38000 || m.CreditPaid != 0 || creditAt(t, cust, g.branchID) != 38000 {
		t.Fatalf("M: %d due %d, balance paid %d; hand-worked 331 + 49 = 380.00 at the door, the balance not touched", m.Totals.Total, m.Due, m.CreditPaid)
	}
	if n.Totals.Total != 35500 || n.Due != 35500 {
		t.Fatalf("N: %d due %d; hand-worked 306 + 49 = 355.00", n.Totals.Total, n.Due)
	}
	m, n = g.packed(t, m), g.packed(t, n)
	checked(t, "PS-S17 M packed", m.ID)
	checked(t, "PS-S17 N packed", n.ID)
	if c, ok := g.board(t, m.ID); !ok || c.Change != 12000 || c.Given || c.Back != 50000 {
		t.Fatalf("M on the desk %+v; hand-worked 500 − 380 = 120.00, 500.00 back", c)
	}
	if c, ok := g.board(t, n.ID); !ok || c.Change != 4500 || c.Given || c.Back != 40000 {
		t.Fatalf("N on the desk %+v; hand-worked 400 − 355 = 45.00, 400.00 back", c)
	}
	r0 := g.recon(t)
	give := func(rider int64, picks ...app.DispatchPick) error {
		_, err := a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: rider, Orders: picks}, g.staff)
		return err
	}

	// M to Rommel with its change
	noErr(t, give(g.rider1, app.DispatchPick{ID: m.ID, Change: i64(12000), Due: i64(38000)}))
	checked(t, "PS-S17 M given to Rommel", m.ID)
	if r := g.recon(t); r.Cash.FloatOut != 12000 || r.Cash.FloatIn != 0 || r.Cash.Expected != r0.Cash.Expected-12000 {
		t.Fatalf("M given: out %d in %d expected %d (was %d); hand-worked 120.00 out of the drawer", r.Cash.FloatOut, r.Cash.FloatIn,
			r.Cash.Expected, r0.Cash.Expected)
	}

	// the customer pays M from the balance: nothing at the door
	sp, err := a.RequestCreditCode(ctx, m.ID, "", "spend", g.staff)
	noErr(t, err)
	m, err = a.SpendCreditByCode(ctx, m.ID, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, uniq("k"), g.staff)
	noErr(t, err)
	if m.CreditPaid != 38000 || m.Due != 0 || creditAt(t, cust, g.branchID) != 0 {
		t.Fatalf("M from the balance: balance paid %d, due %d, the customer holds %d; hand-worked 380.00, 0, 0", m.CreditPaid, m.Due,
			creditAt(t, cust, g.branchID))
	}
	checked(t, "PS-S17 M paid from the balance", m.ID)
	if c, ok := g.board(t, m.ID); !ok || c.Change != 12000 || !c.Given || c.Back != 12000 {
		t.Fatalf("M paid, on the desk %+v; hand-worked the 120.00 given, 0 + 120.00 back", c)
	}

	// the desk still showing 380.00 to take is told to read again
	err = give(g.rider2, app.DispatchPick{ID: m.ID, Was: g.rider1, Change: i64(12000), Due: i64(38000)},
		app.DispatchPick{ID: n.ID, Change: i64(4500), Due: i64(35500)})
	wantCode(t, err, "AMOUNT_CHANGED")
	// change typed for N beyond what its customer pays with is refused as before, and nothing of the tap is given
	err = give(g.rider2, app.DispatchPick{ID: m.ID, Was: g.rider1, Change: i64(12000), Due: i64(0)},
		app.DispatchPick{ID: n.ID, Change: i64(40100), Due: i64(35500)})
	wantCode(t, err, "CHANGE_OVER")
	if r := g.recon(t); r.Cash.FloatOut != 12000 || r.Cash.FloatIn != 0 {
		t.Fatalf("refused, yet the drawer moved: out %d in %d", r.Cash.FloatOut, r.Cash.FloatIn)
	}

	// M and N to Juan in one tap, as the desk shows them
	noErr(t, give(g.rider2, app.DispatchPick{ID: m.ID, Was: g.rider1, Change: i64(12000), Due: i64(0)},
		app.DispatchPick{ID: n.ID, Change: i64(4500), Due: i64(35500)}))
	checked(t, "PS-S17 M to Juan", m.ID)
	checked(t, "PS-S17 N to Juan", n.ID)
	r := g.recon(t)
	if r.Cash.FloatOut != 16500 || r.Cash.FloatIn != 12000 || r.Cash.Expected != r0.Cash.Expected-4500 {
		t.Fatalf("to Juan: out %d in %d expected %d (was %d); hand-worked 120.00 + 45.00 out, 120.00 in, the drawer −45.00",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, r0.Cash.Expected)
	}
	if d := auditOf(t, m.ID, "cash.float_in"); d["why"] != "reassigned" || fmt.Sprint(d["returned"]) != "12000" {
		t.Fatalf("M's change back from Rommel: %v", d)
	}
	if c := g.held(t, g.rider1); c.Float != 0 || c.Held != 0 {
		t.Fatalf("Rommel %+v; hand-worked nothing", c)
	}
	if c := g.held(t, g.rider2); c.Float != 4500 || c.Held != 4500 {
		t.Fatalf("Juan %+v; hand-worked N's 45.00", c)
	}
	if c, ok := g.board(t, m.ID); ok {
		t.Fatalf("M with Juan, paid: no change on the desk, %+v", c)
	}
	if c, ok := g.board(t, n.ID); !ok || c.Change != 4500 || !c.Given || c.Back != 40000 {
		t.Fatalf("N with Juan %+v; hand-worked 45.00 given, 400.00 back", c)
	}
	tasks, err := a.RiderTasks(ctx, g.rider2)
	noErr(t, err)
	want := map[int64]int64{m.ID: 0, n.ID: 4500}
	seen := 0
	for _, o := range tasks {
		if w, ok := want[o.ID]; ok {
			seen++
			if o.Delivery == nil || o.Delivery.Change != w {
				t.Fatalf("Juan's phone: %s change %+v; hand-worked %d", o.PublicNo, o.Delivery, w)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("Juan's phone shows %d of the 2 orders", seen)
	}
	// the page that knows sends 0 for M: the same answer, nothing moves
	noErr(t, give(g.rider2, app.DispatchPick{ID: m.ID, Was: g.rider2, Change: i64(0), Due: i64(0)}))
	if r := g.recon(t); r.Cash.FloatOut != 16500 || r.Cash.FloatIn != 12000 {
		t.Fatalf("given again: out %d in %d; hand-worked the same", r.Cash.FloatOut, r.Cash.FloatIn)
	}
	checked(t, "PS-S17 end M", m.ID)
	checked(t, "PS-S17 end N", n.ID)
	walletClean(t)
}
