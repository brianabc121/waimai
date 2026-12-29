package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Deleting an order (docs/ORDER_ACTIONS_DESIGN.md §5). It moves no money:
// the numbers here are the store's day before and after, and every step is
// checked against PRICING_CHECK.md and BALANCE_CHECK.md.

func deleteRefused(t *testing.T, step string, err error, why string) {
	t.Helper()
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != "ORDER_DELETE" {
		t.Fatalf("%s: %v; want ORDER_DELETE", step, err)
	}
	if d, _ := ae.Details.(map[string]any); d["why"] != why {
		t.Fatalf("%s: why %v; want %s", step, d["why"], why)
	}
}

func onOrderList(t *testing.T, branchID int64, scope string, id int64) bool {
	t.Helper()
	l, err := testApp.ListOrders(context.Background(), branchID, scope)
	noErr(t, err)
	for _, o := range l {
		if o.ID == id {
			return true
		}
	}
	return false
}

// The customer paid 100.00 of 355.00 from the store balance; the order is
// deleted while still at the store: cancelled, the 100.00 back in the
// balance, off the lists, restored to the history, still cancelled.
func TestOrderDeleteAndRestore(t *testing.T) {
	p := newPSShop(t)
	g := p.gzShop
	ctx, a := context.Background(), mapsOn()
	cust, phone := p.withBalance(t)
	at := g.cbd()
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: g.item(t, "J", 30600), Qty: 1}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	if o.CreditPaid != 10000 || o.Totals.Total != 35500 {
		t.Fatalf("paid %d of %d; hand-worked 100.00 of 355.00", o.CreditPaid, o.Totals.Total)
	}
	balance := func() (n int64) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0) FROM wallet_accounts WHERE customer_id=$1 AND kind='store_credit'`, cust).Scan(&n))
		return n
	}
	was := balance()
	_, err = a.DeleteOrder(ctx, o.ID, 0, "test", g.staff)
	deleteRefused(t, "pending", err, "pending")
	o, err = a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	// no reason, nothing done; an old version neither
	if _, err = a.DeleteOrder(ctx, o.ID, 0, " ", g.staff); err == nil {
		t.Fatal("deleted an order at work without a reason")
	}
	if _, err = a.DeleteOrder(ctx, o.ID, o.Version+5, "test", g.staff); !errors.Is(err, app.ErrVersion) {
		t.Fatalf("an old version: %v", err)
	}
	r0 := g.recon(t)
	d, err := a.DeleteOrder(ctx, o.ID, o.Version, "Ordered twice", g.staff)
	noErr(t, err)
	checked(t, "deleted", o.ID)
	walletClean(t)
	if d.AcceptanceStatus != "cancelled" || d.CloseReason != "Ordered twice" || d.DeletedAt == nil || d.DeletedBy == "" {
		t.Fatalf("deleted: %s %q %v %q", d.AcceptanceStatus, d.CloseReason, d.DeletedAt, d.DeletedBy)
	}
	if got := balance(); got != was+10000 {
		t.Fatalf("the balance went %d to %d; hand-worked +100.00", was, got)
	}
	if onOrderList(t, g.branchID, "active", o.ID) || onOrderList(t, g.branchID, "history", o.ID) || !onOrderList(t, g.branchID, "deleted", o.ID) {
		t.Fatal("a deleted order is on the deleted list only")
	}
	// again: nothing more
	again, err := a.DeleteOrder(ctx, o.ID, 0, "", g.staff)
	noErr(t, err)
	if again.Version != d.Version {
		t.Fatalf("deleted twice: version %d to %d", d.Version, again.Version)
	}
	back, err := a.RestoreOrder(ctx, o.ID, g.staff)
	noErr(t, err)
	checked(t, "restored", o.ID)
	walletClean(t)
	if back.DeletedAt != nil || back.AcceptanceStatus != "cancelled" || !onOrderList(t, g.branchID, "history", o.ID) ||
		onOrderList(t, g.branchID, "deleted", o.ID) || balance() != was+10000 {
		t.Fatal("restored: in the history, still cancelled, no money moved")
	}
	// closed already: no reason needed
	_, err = a.DeleteOrder(ctx, o.ID, 0, "", g.staff)
	noErr(t, err)
	if r := g.recon(t); r.Cash.Expected != r0.Cash.Expected {
		t.Fatalf("the drawer %d to %d; deleting moves no cash", r0.Cash.Expected, r.Cash.Expected)
	}
}

// What came to money, or still may, is not deleted: on the road, delivered,
// failed, kept in part, paid in advance and not given back.
func TestOrderDeleteRefused(t *testing.T) {
	f := newFinishTrip(t)
	ctx, a, g := context.Background(), mapsOn(), f.gzShop
	_, err := a.DeleteOrder(ctx, f.h.ID, 0, "test", g.staff)
	deleteRefused(t, "on the road", err, "left")
	// the rider back with this order alone, 380.00 and its 120.00 of change
	counted := int64(50000)
	r, err := a.Finish(ctx, g.branchID, g.rider1, uniq("k"), app.FinishInput{Counted: &counted,
		Orders: []app.BackOrder{{OrderID: f.h.ID, Outcome: "delivered", Due: 38000, Collected: 38000}}}, g.staff)
	noErr(t, err)
	if r.HandIn == nil || r.HandIn.Returned != 50000 || r.HandIn.Float != 12000 {
		t.Fatalf("one order of three finished: %+v %v; hand-worked 380.00 + 120.00 = 500.00", r.HandIn, r.Diff)
	}
	checked(t, "one finished", f.h.ID)
	_, err = a.DeleteOrder(ctx, f.h.ID, 0, "test", g.staff)
	deleteRefused(t, "delivered", err, "done")
	_, err = a.StaffFail(ctx, f.k.ID, app.FailInput{Code: "refused"}, g.staff)
	noErr(t, err)
	_, err = a.DeleteOrder(ctx, f.k.ID, 0, "test", g.staff)
	deleteRefused(t, "failed", err, "failed")
	// K was paid online, 410.00: the store keeps 49.00
	_, err = a.CloseFailed(ctx, f.k.ID, app.CloseFailInput{Code: "refused", Kept: 4900}, g.staff)
	noErr(t, err)
	_, err = a.DeleteOrder(ctx, f.k.ID, 0, "", g.staff)
	deleteRefused(t, "kept", err, "kept")
	// paid online and still at the store: not cancelled either when refused
	paid := g.staffOrder(t, g.cbd(), f.gcash, app.StaffLine{ItemID: g.item(t, "P", 20000), Qty: 1})
	_, err = a.DeleteOrder(ctx, paid.ID, 0, "test", g.staff)
	deleteRefused(t, "owed", err, "owed")
	if o, err := a.GetOrder(ctx, paid.ID); err != nil || o.AcceptanceStatus != "accepted" || o.DeletedAt != nil {
		t.Fatalf("refused, yet changed: %v %v", o.AcceptanceStatus, err)
	}
	checked(t, "refused", paid.ID)
	walletClean(t)
}

// The bags counted again (docs/ORDER_ACTIONS_DESIGN.md §8): packed and at
// the store only, no amount moves, and once it left the count stays.
func TestSetBags(t *testing.T) {
	p := newPSShop(t)
	g := p.gzShop
	ctx, a := context.Background(), mapsOn()
	o := cashOrder(t, g, 0, app.StaffLine{ItemID: g.item(t, "H", 33100), Qty: 1})
	if _, err := a.SetBags(ctx, o.ID, 0, 2, g.staff); err == nil {
		t.Fatal("bags of an order not packed")
	}
	o = g.packed(t, o)
	total, was := o.Totals.Total, *o.Bags
	for _, n := range []int{0, 51} {
		if _, err := a.SetBags(ctx, o.ID, 0, n, g.staff); err == nil {
			t.Fatalf("%d bags", n)
		}
	}
	if _, err := a.SetBags(ctx, o.ID, o.Version+3, 3, g.staff); !errors.Is(err, app.ErrVersion) {
		t.Fatalf("an old version: %v", err)
	}
	x, err := a.SetBags(ctx, o.ID, o.Version, was+2, g.staff)
	noErr(t, err)
	checked(t, "bags", o.ID)
	if *x.Bags != was+2 || x.Totals.Total != total || x.Version != o.Version+1 {
		t.Fatalf("bags %d total %d version %d", *x.Bags, x.Totals.Total, x.Version)
	}
	if d := auditOf(t, o.ID, "order.bags_changed"); d["from"] != float64(was) || d["to"] != float64(was+2) {
		t.Fatalf("the log: %v", d)
	}
	same, err := a.SetBags(ctx, o.ID, 0, was+2, g.staff)
	noErr(t, err)
	if same.Version != x.Version {
		t.Fatal("the same count changed the order")
	}
	_, err = a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: g.rider1, Orders: []app.DispatchPick{{ID: o.ID}}}, g.staff)
	noErr(t, err)
	_, err = checkedHandoff(a, ctx, o.ID, g.staff)
	noErr(t, err)
	if _, err := a.SetBags(ctx, o.ID, 0, 1, g.staff); err == nil {
		t.Fatal("bags of an order that left")
	}
}

// A step back (docs/ORDER_ACTIONS_DESIGN.md §9), on PS-S9's trip: H 380.00
// at the door with 120.00 of change out. Rommel left the store: refused
// until the bag is said to be back; then H waits for him again, the change
// still his (the drawer as it was). Packed again he keeps it; taken off him,
// the 120.00 comes back. H's amount never moves.
func TestOrderStepsBack(t *testing.T) {
	f := newFinishTrip(t)
	ctx, a, g := context.Background(), mapsOn(), f.gzShop
	out := g.recon(t).Cash.Expected
	_, err := a.Unpack(ctx, f.h.ID, 0, g.staff)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.DB.Exec(ctx, `UPDATE rider_trips SET status='out', left_store_at=now() WHERE rider_id=$1 AND status='loading'`, g.rider1)
	noErr(t, err)
	_, err = a.BackToCounter(ctx, f.h.ID, 0, false, g.staff)
	wantCode(t, err, "RIDER_LEFT")
	h, err := a.GetOrder(ctx, f.h.ID)
	noErr(t, err)
	if _, err = a.BackToCounter(ctx, h.ID, h.Version+4, true, g.staff); !errors.Is(err, app.ErrVersion) {
		t.Fatalf("an old version: %v", err)
	}
	h, err = a.BackToCounter(ctx, h.ID, h.Version, true, g.staff)
	noErr(t, err)
	checked(t, "back to the counter", h.ID)
	if h.FulfillmentStatus != "awaiting_handoff" || h.Delivery.Status != "assigned" || h.Delivery.RiderID != g.rider1 ||
		h.Delivery.PickedUpAt != nil || h.HandedOffAt != nil || h.Totals.Total != 38000 || h.PaymentStatus != "unpaid" {
		t.Fatalf("back: %s %+v %d", h.FulfillmentStatus, h.Delivery, h.Totals.Total)
	}
	if d := auditOf(t, h.ID, "delivery.handoff_undone"); d["returned"] != true {
		t.Fatalf("the log: %v", d)
	}
	if e := g.recon(t).Cash.Expected; e != out {
		t.Fatalf("the drawer %d to %d; the change stays with the rider", out, e)
	}
	b, err := a.Dispatch(ctx, g.branchID)
	noErr(t, err)
	// J 300.00 and K paid are still on the road
	if fin := b.Finish[g.rider1]; fin.Back != 30000 || fin.Count != 2 {
		t.Fatalf("the rest of the trip %+v; hand-worked 300.00 for two orders", fin)
	}
	// packed again: the rider stays, the bags and who packed it are gone
	h, err = a.Unpack(ctx, h.ID, h.Version, g.staff)
	noErr(t, err)
	checked(t, "to packing", h.ID)
	if h.PackingStatus != "ready_to_pack" || h.FulfillmentStatus != "none" || h.Bags != nil || h.PackedAt != nil ||
		h.Delivery == nil || h.Delivery.RiderID != g.rider1 || h.Totals.Total != 38000 {
		t.Fatalf("to packing: %s %s %v %+v", h.PackingStatus, h.FulfillmentStatus, h.Bags, h.Delivery)
	}
	_, err = a.Unpack(ctx, h.ID, 0, g.staff)
	wantCode(t, err, "INVALID_STATE")
	h, err = a.Pack(ctx, h.ID, 2, h.ManifestVersion, g.staff)
	noErr(t, err)
	if h.FulfillmentStatus != "awaiting_handoff" || *h.Bags != 2 {
		t.Fatalf("packed again: %s %v", h.FulfillmentStatus, h.Bags)
	}
	_, err = a.UnassignRider(ctx, h.ID, g.staff)
	noErr(t, err)
	checked(t, "off the rider", h.ID)
	if e := g.recon(t).Cash.Expected; e != out+12000 {
		t.Fatalf("the drawer %d to %d; hand-worked +120.00", out, e)
	}
	// delivered with its cash taken: no way back
	_, err = a.RiderBack(ctx, g.branchID, g.rider1, uniq("k"), app.RiderBackInput{Orders: []app.BackOrder{{OrderID: f.j.ID,
		Outcome: "delivered", Due: 25500, Collected: 25500}}}, g.staff)
	noErr(t, err)
	_, err = a.BackToCounter(ctx, f.j.ID, 0, true, g.staff)
	wantCode(t, err, "INVALID_STATE")
	walletClean(t)
}

// 退回备餐 (docs/ORDER_ACTIONS_DESIGN.md §9): a packed order with its rider and 120.00 of change goes back to being made
// in one step: its dishes to make, its bags opened, the rider and their change kept, 380.00 still due; the kitchen
// makes and packs it again. Not one on the road, nor one of which nothing is ready.
func TestOrderBackToKitchen(t *testing.T) {
	f := newFinishTrip(t)
	ctx, a, g := context.Background(), mapsOn(), f.gzShop
	_, err := a.BackToKitchen(ctx, f.h.ID, 0, g.staff)
	wantCode(t, err, "INVALID_STATE")
	h, err := a.BackToCounter(ctx, f.h.ID, 0, true, g.staff)
	noErr(t, err)
	// goods the kitchen does not make are never sent back there
	_, err = a.BackToKitchen(ctx, h.ID, 0, g.staff)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.DB.Exec(ctx, `UPDATE order_items SET needs_prep=true WHERE order_id=$1`, h.ID)
	noErr(t, err)
	out := g.recon(t).Cash.Expected
	if _, err = a.BackToKitchen(ctx, h.ID, h.Version+4, g.staff); !errors.Is(err, app.ErrVersion) {
		t.Fatalf("an old version: %v", err)
	}
	h, err = a.BackToKitchen(ctx, h.ID, h.Version, g.staff)
	noErr(t, err)
	checked(t, "back to the kitchen", h.ID)
	if h.PackingStatus != "waiting_items" || h.FulfillmentStatus != "none" || h.Bags != nil || h.Totals.Total != 38000 ||
		h.Delivery == nil || h.Delivery.RiderID != g.rider1 {
		t.Fatalf("back: %s %s %v %d %+v", h.PackingStatus, h.FulfillmentStatus, h.Bags, h.Totals.Total, h.Delivery)
	}
	for _, it := range h.Items {
		if it.PrepStatus != "preparing" || it.ReadyAt != nil {
			t.Fatalf("%s is %s", it.Name, it.PrepStatus)
		}
	}
	if d := auditOf(t, h.ID, "order.back_to_kitchen"); d["dishes"] != float64(len(h.Items)) {
		t.Fatalf("the log: %v", d)
	}
	if e := g.recon(t).Cash.Expected; e != out {
		t.Fatalf("the drawer %d to %d; no money moves", out, e)
	}
	// the kitchen's screen marks it and what was made once; not once it is packed again
	onBoard := func() *app.SentBack {
		t.Helper()
		l, err := a.KitchenBoard(ctx, g.branchID)
		noErr(t, err)
		for _, o := range l {
			if o.ID == h.ID {
				return o.SentBack
			}
		}
		t.Fatal("the order is not on the kitchen's screen")
		return nil
	}
	if b := onBoard(); b == nil || b.To != "kitchen" || b.At.IsZero() || len(b.Dishes) != len(h.Items) {
		t.Fatalf("on the kitchen's screen: %+v", b)
	}
	_, err = a.BackToKitchen(ctx, h.ID, 0, g.staff)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.Pack(ctx, h.ID, 1, h.ManifestVersion, g.staff)
	wantCode(t, err, "ITEMS_NOT_READY")
	for _, it := range h.Items {
		h, err = a.SetItemStatus(ctx, h.ID, it.ID, "ready", g.staff)
		noErr(t, err)
	}
	// ready and not packed yet: back too
	h, err = a.BackToKitchen(ctx, h.ID, h.Version, g.staff)
	noErr(t, err)
	for _, it := range h.Items {
		h, err = a.SetItemStatus(ctx, h.ID, it.ID, "ready", g.staff)
		noErr(t, err)
	}
	h, err = a.Pack(ctx, h.ID, 1, h.ManifestVersion, g.staff)
	noErr(t, err)
	checked(t, "made and packed again", h.ID)
	if b := onBoard(); b != nil {
		t.Fatalf("packed again and still marked: %+v", b)
	}
	_, err = a.Unpack(ctx, h.ID, 0, g.staff)
	noErr(t, err)
	if b := onBoard(); b == nil || b.To != "pack" || len(b.Dishes) != 0 {
		t.Fatalf("sent back to packing: %+v", b)
	}
	h, err = a.Pack(ctx, h.ID, 1, h.ManifestVersion+1, g.staff)
	noErr(t, err)
	if h.FulfillmentStatus != "awaiting_handoff" || h.Delivery.RiderID != g.rider1 || h.Totals.Total != 38000 {
		t.Fatalf("again: %s %+v %d", h.FulfillmentStatus, h.Delivery, h.Totals.Total)
	}
	walletClean(t)
}
