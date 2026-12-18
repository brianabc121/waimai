package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Cash taken to the smallest unit at the counters (docs/CASH_CHANGE_DESIGN.md
// §5.2, batch 2 below ②; docs/PRICING_CHECK.md LQ4, LQ5, sample LQ-S10): a
// table's bill, a pick-up handed over, a service paid; and the rounding taken
// back when the payment is recorded afterwards as made another way. Every
// number here was worked out by hand; every step is checked. The Philippines'
// table is checked for the test: ₱1, down.

// LQ-S10 a table's bill of 174.48 (a 174.48 item, no tax, no service
// charge): in cash 174.00 is enough, 0.48 rounded off; by card 174.48.
func TestPricingSampleLQS10_TableBill(t *testing.T) {
	g := newGZShop(t, nil)
	cashRuleOn(t, 100, "down")
	ctx, a := context.Background(), mapsOn()
	a48 := g.item(t, "a48", 17448)
	bill := func(name string) *app.Bill {
		t.Helper()
		tbl, err := a.SaveTable(ctx, g.branchID, 0, app.TableInput{Name: name, Active: true})
		noErr(t, err)
		b, err := a.OpenTable(ctx, tbl, 2, nil, g.staff)
		noErr(t, err)
		b, err = a.AddBatch(ctx, b.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: a48, Qty: 1}), g.staff)
		noErr(t, err)
		b = finishKitchen(t, b)
		if b.Order.Totals.Total != 17448 || b.Order.CashDue == nil || *b.Order.CashDue != 17400 || b.Order.CashOff != 48 {
			t.Fatalf("the bill: total %d cash %v off %d; hand-worked 174.48, 174.00 in cash", b.Order.Totals.Total,
				b.Order.CashDue, b.Order.CashOff)
		}
		checked(t, "LQ-S10 "+name+" ordered", b.Order.ID)
		return b
	}
	b := bill("R1")
	total := int64(17448)
	close := func(received int64, pay string) (*app.Bill, error) {
		return a.CloseTable(ctx, b.SessionID, app.CloseInput{ExpectedManifest: b.Order.ManifestVersion, ExpectedTotal: &total,
			AmountReceived: received, PayType: pay}, g.staff)
	}
	// 173.99 is short of 174.00
	_, err := close(17399, "cash")
	wantCode(t, err, "VALIDATION")
	b, err = close(20000, "cash")
	noErr(t, err)
	o := b.Order
	if o.Totals.Total != 17400 || o.Totals.CashRound != 48 || o.PaymentStatus != "paid" || o.PayType != "cash" ||
		*o.AmountReceived != 20000 || cashSum(t, o.ID) != -48 {
		t.Fatalf("closed in cash: total %d round %d %s %s received %v ledger %d; hand-worked 174.00, 0.48, 200.00 given",
			o.Totals.Total, o.Totals.CashRound, o.PaymentStatus, o.PayType, o.AmountReceived, cashSum(t, o.ID))
	}
	checked(t, "LQ-S10 R1 closed in cash", o.ID)

	// by card: as it is
	b = bill("R2")
	b, err = a.CloseTable(ctx, b.SessionID, app.CloseInput{ExpectedManifest: b.Order.ManifestVersion, ExpectedTotal: &total,
		PayType: "card"}, g.staff)
	noErr(t, err)
	if o := b.Order; o.Totals.Total != 17448 || o.Totals.CashRound != 0 || cashSum(t, o.ID) != 0 {
		t.Fatalf("closed by card: total %d round %d; hand-worked 174.48", o.Totals.Total, o.Totals.CashRound)
	}
	checked(t, "LQ-S10 R2 closed by card", b.Order.ID)
}

// LQ-S11 a pick-up of 174.48 handed over at the counter: 174.00 taken in
// cash; recorded afterwards as paid by card, it is 174.48 again (+0.48 in the
// ledger, the lines of cash_round adding up to 0).
func TestPricingSampleLQS11_PickupThenCard(t *testing.T) {
	g := newGZShop(t, nil)
	cashRuleOn(t, 100, "down")
	ctx, a := context.Background(), mapsOn()
	a48 := g.item(t, "a48", 17448)
	phone := fmt.Sprintf("+63919%07d", seq.Add(1)%10000000)
	out, err := a.PlaceStaffOrder(ctx, g.branchID, g.staff, uniq("k"), app.StaffOrderInput{Member: app.MemberInput{Phone: phone,
		Source: "wechat"}, ServiceType: "pickup", Accept: true, Items: []app.StaffLine{{ItemID: a48, Qty: 1}}})
	noErr(t, err)
	o := out.Order
	if o.Totals.Total != 17448 || o.CashDue == nil || *o.CashDue != 17400 {
		t.Fatalf("placed: total %d cash %v; hand-worked 174.48, 174.00", o.Totals.Total, o.CashDue)
	}
	checked(t, "LQ-S11 placed", o.ID)
	for _, it := range o.Items {
		o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, g.staff)
	noErr(t, err)
	o, err = checkedHandoff(a, ctx, o.ID, g.staff)
	noErr(t, err)
	if o.Totals.Total != 17400 || o.Totals.CashRound != 48 || o.PaymentStatus != "paid" || o.PayType != "cash" ||
		*o.AmountReceived != 17400 || o.CashDue != nil || cashSum(t, o.ID) != -48 {
		t.Fatalf("handed over: total %d round %d %s %s received %v; hand-worked 174.00, 0.48", o.Totals.Total,
			o.Totals.CashRound, o.PaymentStatus, o.PayType, o.AmountReceived)
	}
	checked(t, "LQ-S11 handed over, cash", o.ID)
	// handed over again: nothing more
	o, err = checkedHandoff(a, ctx, o.ID, g.staff)
	noErr(t, err)
	if o.Totals.Total != 17400 || cashSum(t, o.ID) != -48 {
		t.Fatalf("handed over twice: %d", o.Totals.Total)
	}
	// paid by card after all: the rounding taken back
	o, err = a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "card"}, g.staff)
	noErr(t, err)
	if o.Totals.Total != 17448 || o.Totals.CashRound != 0 || o.PayType != "card" || *o.AmountReceived != 17448 ||
		cashSum(t, o.ID) != 0 {
		t.Fatalf("by card: total %d round %d %s received %v ledger %d; hand-worked 174.48, 0, +0.48 back", o.Totals.Total,
			o.Totals.CashRound, o.PayType, o.AmountReceived, cashSum(t, o.ID))
	}
	if kind, delta := lastMoney(t, o.ID); kind != "cash_round" || delta != 48 {
		t.Fatalf("ledger %s %d, hand-worked cash_round +0.48", kind, delta)
	}
	checked(t, "LQ-S11 paid by card after all", o.ID)
	// and back to cash: recorded as it is, not rounded again (it was not taken now)
	o, err = a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "cash"}, g.staff)
	noErr(t, err)
	if o.Totals.Total != 17448 || o.Totals.CashRound != 0 {
		t.Fatalf("cash again: total %d round %d", o.Totals.Total, o.Totals.CashRound)
	}
	checked(t, "LQ-S11 cash again", o.ID)
}

// LQ-S12 a billiard table of 180.00 (12% tax in it, 19.29), 179.60 typed at
// checkout (0.40 off) and paid in cash: 179.00 taken, 0.60 rounded off; the
// tax stays 19.29.
func TestPricingSampleLQS12_ServiceTyped(t *testing.T) {
	now := time.Now()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, s.branchID)
	noErr(t, err)
	cashRuleOn(t, 100, "down")
	o := s.open(t, "台球1")
	backdate(t, o.ID, now.Add(-40*time.Minute))
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	if o.Totals.Total != 18000 || o.Totals.TaxAmount != 1929 {
		t.Fatalf("40 minutes: %+v; hand-worked two blocks 180.00, 12%% tax in it 19.29", o.Totals)
	}
	tax := o.Totals.TaxAmount
	checked(t, "LQ-S12 stopped", o.ID)
	typed := int64(17960)
	pay := func(received int64) error {
		return testApp.PayService(ctx, o.ID, app.ServicePayInput{CloseInput: app.CloseInput{ExpectedManifest: o.ManifestVersion,
			Adjust: &app.Adjust{Mode: "set_total", Amount: typed, Reason: "熟客"}, ExpectedTotal: &typed,
			AmountReceived: received, PayType: "cash"}}, s.staff0())
	}
	wantCode(t, pay(17899), "VALIDATION")
	noErr(t, pay(17900))
	o = s.order(t, o.ID)
	if o.Totals.Total != 17900 || o.Totals.RoundOff != 40 || o.Totals.CashRound != 60 || o.Totals.TaxAmount != tax ||
		o.PaymentStatus != "paid" || cashSum(t, o.ID) != -60 {
		t.Fatalf("paid: total %d typed off %d round %d tax %d (was %d) %s; hand-worked 179.00, 0.40, 0.60", o.Totals.Total,
			o.Totals.RoundOff, o.Totals.CashRound, o.Totals.TaxAmount, tax, o.PaymentStatus)
	}
	checked(t, "LQ-S12 paid in cash", o.ID)
}
