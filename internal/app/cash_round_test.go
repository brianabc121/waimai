package app_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Cash taken to the smallest unit of the country's money when the rider takes
// it (docs/CASH_CHANGE_DESIGN.md §5.2, batch 2 below ①; docs/PRICING_CHECK.md
// LQ4–LQ6, samples LQ-S3, LQ-S4, LQ-S5). Every number here was worked out by
// hand in those sections; never copy a number from the program's output into
// this file. Every step is checked.
//
// The store is the order-edit samples' (gzShop): 马卡蒂 CBD 49.00, 满 300 减
// 30, no tax, service charge or packaging; a 379.00 set besides the 380.00
// one, so that 10% off leaves centavos.

// cashRuleOn has the platform check the Philippines' cash table with unit and
// mode for the test, as it was after.
func cashRuleOn(t *testing.T, unit int64, mode string) {
	t.Helper()
	ctx := context.Background()
	var was int64
	var how string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT min_unit, rounding FROM cash_rules WHERE country='PH'`).Scan(&was, &how))
	_, err := testApp.DB.Exec(ctx, `UPDATE cash_rules SET min_unit=$1, rounding=$2, verified_at=now() WHERE country='PH'`, unit, mode)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.DB.Exec(context.Background(), `UPDATE cash_rules SET min_unit=$1, rounding=$2, verified_by=NULL,
			verified_at=NULL WHERE country='PH'`, was, how)
		noErr(t, err)
	})
}

// item adds a published delivery item to the shop.
func (g *gzShop) item(t *testing.T, name string, price int64) int64 {
	t.Helper()
	ctx := context.Background()
	var cat int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM menu_categories WHERE branch_id=$1 ORDER BY id LIMIT 1`, g.branchID).Scan(&cat))
	id, err := testApp.SaveItem(ctx, g.branchID, 0, app.ItemInput{Name: name, Price: price, CategoryID: cat, Published: true,
		DeliveryAvailable: true, PickupAvailable: true})
	noErr(t, err)
	return id
}

// dueChanged is the amount an AMOUNT_CHANGED answer says to collect now.
func dueChanged(t *testing.T, err error) string {
	t.Helper()
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != "AMOUNT_CHANGED" {
		t.Fatalf("want AMOUNT_CHANGED, got %v", err)
	}
	return fmt.Sprint(ae.Details.(map[string]any)["due"])
}

// LQ-S3 (LQ4, LQ5, LQ6): 10% off after the rider set off leaves 363.10; the
// rider takes 363.00 in cash, 0.10 rounded off by the store. Paid online at
// the door, 363.10 as it is.
func TestPricingSampleLQS3_CashRound(t *testing.T) {
	g := newLQShop(t)
	cashRuleOn(t, 100, "down")
	ctx, a := context.Background(), mapsOn()
	set379 := g.item(t, "set379", 37900)
	nine := app.Adjust{PercentBP: 9000, Reason: "店里算错了"}
	out := func() *app.Order {
		t.Helper()
		o := g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: set379, Qty: 1})
		// 379.00 − 30.00 + 49.00 = 398.00: no centavos, nothing to round
		if o.Totals.Total != 39800 || o.Due != 39800 || o.CashDue != nil || o.CashOff != 0 {
			t.Fatalf("placed: total %d due %d cash %v off %d; hand-worked 398.00, nothing rounded", o.Totals.Total, o.Due,
				o.CashDue, o.CashOff)
		}
		checked(t, "LQ-S3 placed", o.ID)
		o = g.readyAndOut(t, o)
		pv, err := a.PreviewOrderAdjust(ctx, o.ID, nine)
		noErr(t, err)
		// the sheet says what the rider will take: 363.00
		if d := pv.Door; pv.Total != 36310 || pv.StaffDiscount != 3490 || d == nil || d.CollectFrom != 39800 || d.CollectTo != 36300 {
			t.Fatalf("preview %d %d %+v; hand-worked 363.10, 34.90 off, 398.00 → 363.00 at the door", pv.Total, pv.StaffDiscount, pv.Door)
		}
		o, err = a.SetOrderAdjust(ctx, o.ID, 0, nine, g.staff)
		noErr(t, err)
		if o.Totals.Total != 36310 || o.Totals.StaffDiscount != 3490 || o.Due != 36310 || o.CashDue == nil || *o.CashDue != 36300 ||
			o.CashOff != 10 || o.Totals.CashRound != 0 {
			t.Fatalf("10%% off: total %d off %d due %d cash %v off %d round %d; hand-worked 363.10, 34.90, 363.00 in cash, 0.10",
				o.Totals.Total, o.Totals.StaffDiscount, o.Due, o.CashDue, o.CashOff, o.Totals.CashRound)
		}
		if kind, delta := lastMoney(t, o.ID); kind != "adjust" || delta != -3490 {
			t.Fatalf("ledger %s %d, hand-worked adjust −34.90", kind, delta)
		}
		checked(t, "LQ-S3 10% off on the way", o.ID)
		return o
	}

	o := out()
	// the rider is told what to take: 398.00 → 363.00
	if ch := o.Changed; ch == nil || ch.Amount == nil || ch.Amount.CollectFrom != 39800 || ch.Amount.CollectTo != 36300 {
		t.Fatalf("change %+v", o.Changed)
	}
	var pushes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='push' AND (payload->>'user_id')::bigint = $1
		AND payload->'message'->>'body' LIKE '%💵 ₱398 → ₱363 · 店里算错了'`, g.rider1).Scan(&pushes))
	if pushes != 1 {
		t.Fatalf("the rider was told 363.00 %d times", pushes)
	}
	tasks, err := a.RiderTasks(ctx, g.rider1)
	noErr(t, err)
	if len(tasks) != 1 || tasks[0].CashDue == nil || *tasks[0].CashDue != 36300 || tasks[0].CashOff != 10 {
		t.Fatalf("rider's task: %+v", tasks)
	}
	// the page saying 363.10 in cash is refused: 363.00 is what is taken
	_, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 36310, nil, 36310)
	if due := dueChanged(t, err); due != "36300" {
		t.Fatalf("to take %s, hand-worked 363.00", due)
	}
	checked(t, "LQ-S3 363.10 refused", o.ID)
	// the customer gives 400.00: 363.00 kept, 37.00 change
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 36300, nil, 36300)
	noErr(t, err)
	if o.Totals.Total != 36300 || o.Totals.CashRound != 10 || o.Totals.StaffDiscount != 3490 || o.PaymentStatus != "paid" ||
		o.Cash == nil || o.Cash.AmountDue != 36300 || o.Cash.AmountCollected != 36300 || o.CashDue != nil {
		t.Fatalf("delivered: total %d round %d off %d %s cash %+v; hand-worked 363.00, 0.10, 34.90, 363.00 taken", o.Totals.Total,
			o.Totals.CashRound, o.Totals.StaffDiscount, o.PaymentStatus, o.Cash)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "cash_round" || delta != -10 {
		t.Fatalf("ledger %s %d, hand-worked cash_round −0.10", kind, delta)
	}
	checked(t, "LQ-S3 363.00 taken in cash", o.ID)
	// taken: it is not rounded again
	_, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 36300, nil, 36300)
	noErr(t, err)
	checked(t, "LQ-S3 delivered twice", o.ID)

	// the same order paid by GCash at the door: 363.10, as it is
	ch := payPH(t, g.store)
	on := out()
	pay := &app.PayInput{Type: "online", ChannelID: ch}
	_, err = a.RiderDeliverChecked(ctx, on.Delivery.ID, g.rider1, 0, pay, 36300)
	if due := dueChanged(t, err); due != "36310" {
		t.Fatalf("online %s, hand-worked 363.10", due)
	}
	on, err = a.RiderDeliverChecked(ctx, on.Delivery.ID, g.rider1, 0, pay, 36310)
	noErr(t, err)
	if on.Totals.Total != 36310 || on.Totals.CashRound != 0 || on.PaymentStatus != "paid" || on.Cash != nil {
		t.Fatalf("paid online: total %d round %d %s cash %+v; hand-worked 363.10, nothing rounded", on.Totals.Total,
			on.Totals.CashRound, on.PaymentStatus, on.Cash)
	}
	if kind, _ := lastMoney(t, on.ID); kind == "cash_round" {
		t.Fatal("an online payment rounded")
	}
	checked(t, "LQ-S3 363.10 paid online", on.ID)

	// LQ6: the reconciliation has it on its own line, the store's
	br, err := a.BranchByID(ctx, g.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(br.Timezone)
	today := time.Now().In(loc).Format("2006-01-02")
	r, err := a.Reconciliation(ctx, g.branchID, nil, today, today)
	noErr(t, err)
	if r.Discounts.CashRound != 10 || r.Discounts.Staff != 6980 || r.Total != 72610 {
		t.Fatalf("reconciliation: cash rounding %d staff %d total %d; hand-worked 0.10, 69.80, 363.00 + 363.10 = 726.10",
			r.Discounts.CashRound, r.Discounts.Staff, r.Total)
	}
}

// LQ-S4 (LQ4): only the cash part is rounded: 40.00 from the store balance
// leaves 323.10 in cash, taken as 323.00; 40.10 from it leaves 323.00, nothing
// to round.
func TestPricingSampleLQS4_BalanceThenCash(t *testing.T) {
	g := newLQShop(t)
	cashRuleOn(t, 100, "down")
	ctx, a := context.Background(), mapsOn()
	set379 := g.item(t, "set379", 37900)
	run := func(balance, wantDue, wantCash, wantRound, wantTotal int64) {
		t.Helper()
		cust, phone := customer(t)
		// the balance from a refund of an earlier pickup (380.00 − 30.00 = 350.00)
		q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 1}}}, phone)
		noErr(t, err)
		placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
		noErr(t, err)
		first, err := a.OrderByToken(ctx, placed.AccessToken)
		noErr(t, err)
		first = finishPickup(t, first, g.staff)
		_, _, err = a.Refund(ctx, first.ID, app.RefundInput{Lines: refundLines(itemByName(first, "set").ID, 1), Reason: "x",
			ToCredit: true, Consent: "phone", Amount: i64(balance)}, g.staff)
		noErr(t, err)
		if c := creditAt(t, cust, g.branchID); c != balance {
			t.Fatalf("balance %d, %d given", c, balance)
		}
		at := g.cbd()
		q, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
			Items: []app.QuoteLineInput{{ItemID: set379, Qty: 1}}}, phone)
		noErr(t, err)
		placed, err = a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
			AddressLine: "Ayala Tower", UseCredit: true})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, placed.AccessToken)
		noErr(t, err)
		if o.Totals.Total != 39800 || o.CreditPaid != balance || creditAt(t, cust, g.branchID) != 0 {
			t.Fatalf("placed: total %d from the balance %d; hand-worked 398.00, %d", o.Totals.Total, o.CreditPaid, balance)
		}
		o, err = a.Accept(ctx, o.ID, 0, g.staff)
		noErr(t, err)
		checked(t, "LQ-S4 placed", o.ID)
		o = g.readyAndOut(t, o)
		o, err = a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{PercentBP: 9000, Reason: "店里算错了"}, g.staff)
		noErr(t, err)
		cash := o.Due
		if o.CashDue != nil {
			cash = *o.CashDue
		}
		if o.Totals.Total != 36310 || o.CreditPaid != balance || o.Due != wantDue || cash != wantCash || o.CashOff != wantRound {
			t.Fatalf("10%% off: total %d from the balance %d due %d cash %d off %d; hand-worked 363.10, %d, %d, %d, %d",
				o.Totals.Total, o.CreditPaid, o.Due, cash, o.CashOff, balance, wantDue, wantCash, wantRound)
		}
		checked(t, "LQ-S4 10% off on the way", o.ID)
		o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, wantCash, nil, wantCash)
		noErr(t, err)
		if o.Totals.Total != wantTotal || o.Totals.CashRound != wantRound || o.CreditPaid != balance || o.Cash == nil ||
			o.Cash.AmountDue != wantCash || o.PaymentStatus != "paid" || creditAt(t, cust, g.branchID) != 0 {
			t.Fatalf("delivered: total %d round %d from the balance %d cash %+v %s; hand-worked %d, %d, %d, %d taken",
				o.Totals.Total, o.Totals.CashRound, o.CreditPaid, o.Cash, o.PaymentStatus, wantTotal, wantRound, balance, wantCash)
		}
		checked(t, "LQ-S4 delivered", o.ID)
	}
	// 363.10 − 40.00 = 323.10 → 323.00 taken, 0.10 rounded off, 363.00 to pay
	run(4000, 32310, 32300, 10, 36300)
	// 363.10 − 40.10 = 323.00: nothing to round, 363.10 to pay
	run(4010, 32300, 32300, 0, 36310)
	walletClean(t)
}

// LQ-S5 (LQ4, Q10): to 5 centavos as Malaysia's 5 sen, down and to the
// nearest (the PH store's table set so for the test): 223.48 and 223.47 at
// the door (a 174.48 and a 174.47 item, 49.00 delivery, no promotion).
func TestPricingSampleLQS5_FiveCents(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	at48, at47 := g.item(t, "a48", 17448), g.item(t, "a47", 17447)
	take := func(item, wantCash, wantRound int64) {
		t.Helper()
		o := g.readyAndOut(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: item, Qty: 1}))
		if o.CashDue == nil || *o.CashDue != wantCash || o.CashOff != wantRound {
			t.Fatalf("on the way: due %d cash %v off %d; hand-worked %d, %d", o.Due, o.CashDue, o.CashOff, wantCash, wantRound)
		}
		o, err := a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, wantCash, nil, wantCash)
		noErr(t, err)
		if o.Totals.Total != wantCash || o.Totals.CashRound != wantRound || o.Cash == nil || o.Cash.AmountDue != wantCash {
			t.Fatalf("taken: total %d round %d cash %+v; hand-worked %d, %d", o.Totals.Total, o.Totals.CashRound, o.Cash,
				wantCash, wantRound)
		}
		if kind, delta := lastMoney(t, o.ID); kind != "cash_round" || delta != -wantRound {
			t.Fatalf("ledger %s %d, hand-worked cash_round %d", kind, delta, -wantRound)
		}
		checked(t, fmt.Sprintf("LQ-S5 %d taken", wantCash), o.ID)
	}
	cashRuleOn(t, 5, "down")
	take(at47, 22345, 2) // 223.47 → 223.45
	take(at48, 22345, 3) // 223.48 → 223.45
	_, err := a.DB.Exec(ctx, `UPDATE cash_rules SET rounding='nearest' WHERE country='PH'`)
	noErr(t, err)
	take(at47, 22345, 2)  // 1, 2, 6, 7 down
	take(at48, 22350, -2) // 3, 4, 8, 9 up: 0.02 more, 223.50 to pay

	// the store turns it off: taken to the centavo
	noErr(t, a.SavePaySettings(ctx, g.branchID, app.PaySettingsInput{Cash: true, Card: true, CashRounding: new(bool)}, g.staff))
	po, err := a.PayOptions(ctx, g.branchID)
	noErr(t, err)
	if po.CashRounding || po.CashUnit != 5 || po.CashMode != "nearest" || po.Currency != "PHP" {
		t.Fatalf("pay options %+v", po)
	}
	o := g.readyAndOut(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: at48, Qty: 1}))
	if o.CashDue != nil || o.Due != 22348 {
		t.Fatalf("switched off: due %d cash %v", o.Due, o.CashDue)
	}
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 22348, nil, 22348)
	noErr(t, err)
	if o.Totals.Total != 22348 || o.Totals.CashRound != 0 || o.Cash.AmountDue != 22348 {
		t.Fatalf("switched off: total %d round %d", o.Totals.Total, o.Totals.CashRound)
	}
	checked(t, "LQ-S5 switched off", o.ID)

	// the platform's table not checked: nothing, whatever the store says
	on := true
	noErr(t, a.SavePaySettings(ctx, g.branchID, app.PaySettingsInput{Cash: true, Card: true, CashRounding: &on}, g.staff))
	_, err = a.DB.Exec(ctx, `UPDATE cash_rules SET verified_at=NULL WHERE country='PH'`)
	noErr(t, err)
	po, err = a.PayOptions(ctx, g.branchID)
	noErr(t, err)
	if !po.CashRounding || po.CashUnit != 0 {
		t.Fatalf("not checked: %+v", po)
	}
	o = g.readyAndOut(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: at48, Qty: 1}))
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 22348, nil, 22348)
	noErr(t, err)
	if o.Totals.Total != 22348 || o.Totals.CashRound != 0 {
		t.Fatalf("not checked: total %d round %d", o.Totals.Total, o.Totals.CashRound)
	}
	checked(t, "LQ-S5 not checked", o.ID)
}

// A refund after the cash was rounded (LQ5, D7a, D7b): the 0.20 rounded off
// stays with the order like a round-off; dish by dish it gives back all that
// was taken.
func TestCashRoundRefund(t *testing.T) {
	g := newLQShop(t)
	cashRuleOn(t, 100, "down")
	ctx, a := context.Background(), mapsOn()
	set379 := g.item(t, "set379", 37900)
	o := g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: set379, Qty: 1}, app.StaffLine{ItemID: g.rice, Qty: 1})
	// 379.00 + 159.00 − 30.00 + 49.00 = 557.00
	if o.Totals.Total != 55700 {
		t.Fatalf("placed %d, hand-worked 557.00", o.Totals.Total)
	}
	o = g.readyAndOut(t, o)
	// 10% off 508.00 = 50.80: 457.20 + 49.00 = 506.20, 506.00 in cash
	o, err := a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{PercentBP: 9000, Reason: "店里算错了"}, g.staff)
	noErr(t, err)
	if o.Totals.Total != 50620 || o.CashDue == nil || *o.CashDue != 50600 {
		t.Fatalf("10%% off: %d, cash %v; hand-worked 506.20, 506.00", o.Totals.Total, o.CashDue)
	}
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 50600, nil, 50600)
	noErr(t, err)
	if o.Totals.Total != 50600 || o.Totals.CashRound != 20 {
		t.Fatalf("taken: %d round %d; hand-worked 506.00, 0.20", o.Totals.Total, o.Totals.CashRound)
	}
	checked(t, "refund: 506.00 taken", o.ID)
	// the rice back, the store's fault: the promotion keeps its share of
	// what is left, 30.00 × 379 / 538 = 21.13; 379.00 − 21.13 = 357.87, 10%
	// off 35.79: 322.08 + 49.00 = 371.08, less the 0.20 that stays: 370.88;
	// 506.00 − 370.88 = 135.12 (the rice's own: 159.00 − 8.87 − 15.01)
	rice := itemByName(o, "rice").ID
	q, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(rice, 1), Dry: true}, g.staff)
	noErr(t, err)
	if q.Suggested != 13512 || q.Received != 50600 {
		t.Fatalf("rice back: %d of %d; hand-worked 135.12 of 506.00", q.Suggested, q.Received)
	}
	_, o, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(rice, 1), Method: "现金", Reason: "凉了"}, g.staff)
	noErr(t, err)
	checked(t, "refund: rice 135.12", o.ID)
	// the last one gives back the rest: 506.00 − 135.12 = 370.88
	q, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "set379").ID, 1), Dry: true}, g.staff)
	noErr(t, err)
	if q.Suggested != 37088 || q.Left != 37088 {
		t.Fatalf("the last one: %d, left %d; hand-worked 370.88", q.Suggested, q.Left)
	}
	_, o, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "set379").ID, 1), Method: "现金", Reason: "凉了"}, g.staff)
	noErr(t, err)
	checked(t, "refund: all 506.00 back", o.ID)
}

// LQ4, LQ5 with the dispatch desk (PS1, PS2): Jun carries PS-S1's three
// orders; ₱1, down: A 379.00 has no centavos, C's 148.50 at the door (248.50
// less 100.00 of balance) is 148.00 in cash. The desk's column says 379.00 +
// 148.00 = 527.00; confirming C at 148.50 is AMOUNT_CHANGED (148.00) and
// nothing is recorded; at 148.00 C is paid 248.00 (0.50 rounded off) and Jun
// holds 379.00 + 148.00 = 527.00.
func TestCashRoundRiderBack(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	oa, ob, oc, _ := p.threeOut(t)
	cashRuleOn(t, 100, "down")
	if _, _, right := boardCash(t, p.branchID, p.rider1); right != 52700 {
		t.Fatalf("on the road %d; hand-worked 379.00 + 148.00 = 527.00", right)
	}
	back := func(dueC int64) error {
		_, err := a.RiderBack(ctx, p.branchID, p.rider1, uniq("k"), app.RiderBackInput{Orders: []app.BackOrder{
			{OrderID: oa.ID, Outcome: "delivered", Due: 37900, Collected: 37900},
			{OrderID: ob.ID, Outcome: "delivered", Due: 0},
			{OrderID: oc.ID, Outcome: "delivered", Due: dueC, Collected: dueC},
		}}, p.staff)
		return err
	}
	err := back(14850)
	wantCode(t, err, "AMOUNT_CHANGED")
	if d := detailOf(t, err); d["order_id"] != oc.ID || d["detail"].(map[string]any)["due"] != int64(14800) {
		t.Fatalf("named: %+v; hand-worked C, 148.00", d)
	}
	if cashOf(t, p.branchID, oa.ID) != nil || cashOf(t, p.branchID, oc.ID) != nil {
		t.Fatal("nothing is recorded when one order's amount changed")
	}
	noErr(t, back(14800))
	c, err := a.GetOrder(ctx, oc.ID)
	noErr(t, err)
	if c.PaymentStatus != "paid" || c.Totals.Total != 24800 || c.Totals.CashRound != 50 || cashSum(t, oc.ID) != -50 {
		t.Fatalf("C: %s total %d round %d; hand-worked paid 248.00, 0.50 rounded off", c.PaymentStatus, c.Totals.Total,
			c.Totals.CashRound)
	}
	if cc := cashOf(t, p.branchID, oc.ID); cc == nil || cc.AmountDue != 14800 || cc.AmountCollected != 14800 {
		t.Fatalf("C's cash: %+v; hand-worked 148.00", cc)
	}
	a0, err := a.GetOrder(ctx, oa.ID)
	noErr(t, err)
	if a0.Totals.CashRound != 0 || a0.Totals.Total != 37900 {
		t.Fatalf("A: %d round %d; hand-worked 379.00, nothing to round", a0.Totals.Total, a0.Totals.CashRound)
	}
	for _, o := range []*app.Order{oa, ob, oc} {
		checked(t, "LQ4 rider back at the desk", o.ID)
	}
	if held, _, _ := boardCash(t, p.branchID, p.rider1); held != 52700 {
		t.Fatalf("Jun holds %d; hand-worked 527.00", held)
	}
}

// cashSum is what the order's money ledger lines cash_round add up to.
func cashSum(t *testing.T, orderID int64) int64 {
	t.Helper()
	var sum int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(delta_total), 0) FROM order_money_events
		WHERE order_id=$1 AND kind='cash_round'`, orderID).Scan(&sum))
	return sum
}
