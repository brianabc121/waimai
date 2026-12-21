package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The discount at checkout after the rider set off, and what the rider
// collects at the door (docs/CASH_CHANGE_DESIGN.md §4, batch 1;
// docs/PRICING_CHECK.md LQ1–LQ3, LQ11, samples LQ-S1, LQ-S2, LQ-S8;
// docs/BALANCE_CHECK.md B-S58). Every number here was worked out by hand in
// those sections; never copy a number from the program's output into this
// file. Every step is checked.
//
// The store is the order-edit samples' (gzShop): 马卡蒂 CBD 49.00, a 380.00
// set, 满 300 减 30, no tax, service charge or packaging.

func newLQShop(t *testing.T) *gzShop {
	t.Helper()
	g := newGZShop(t, &app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	// the rider's phone takes pushes
	_, err := testApp.DB.Exec(context.Background(), `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, 'web', $2)`,
		g.rider1, uniq("tok"))
	noErr(t, err)
	return g
}

// LQ-S1 (LQ1, LQ2) and LQ-S2 (LQ3): cash on delivery, 10% off after the rider
// set off; the rider's page still saying 399.00 is refused at the door.
func TestPricingSampleLQS1_DiscountOnTheWay(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	moneyKey(t, g.branchID, 100000) // someone listens: the event is written
	o := g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1})
	if o.Totals.Total != 39900 || !o.AdjustOpen || o.AdjustDeparted {
		t.Fatalf("placed: total %d open %v departed %v; hand-worked 380 − 30 + 49 = 399.00", o.Totals.Total, o.AdjustOpen,
			o.AdjustDeparted)
	}
	checked(t, "LQ-S1 placed", o.ID)
	o = g.readyAndOut(t, o)
	if !o.AdjustOpen || !o.AdjustDeparted || o.Due != 39900 {
		t.Fatalf("on the way: open %v departed %v due %d", o.AdjustOpen, o.AdjustDeparted, o.Due)
	}
	checked(t, "LQ-S1 on the way", o.ID)

	// the sheet: 350.00 of goods after the promotion, 10% off 35.00, 364.00 at the door
	nine := app.Adjust{PercentBP: 9000, Reason: "送晚了"}
	pv, err := a.PreviewOrderAdjust(ctx, o.ID, nine)
	noErr(t, err)
	if d := pv.Door; pv.Total != 36400 || pv.StaffDiscount != 3500 || d == nil || !d.Departed || d.TotalFrom != 39900 ||
		d.CollectFrom != 39900 || d.CollectTo != 36400 || d.CreditBack != 0 || d.Rider != "R1" || d.SetOffAt == nil || d.RiderCash != 0 {
		t.Fatalf("preview %d %d %+v; hand-worked 364.00, 35.00 off, 399.00 → 364.00 at the door", pv.Total, pv.StaffDiscount, pv.Door)
	}
	// the preview changed nothing
	if kind, _ := lastMoney(t, o.ID); kind == "adjust" {
		t.Fatal("the preview saved the discount")
	}
	checked(t, "LQ-S1 previewed", o.ID)

	// after the rider set off a reason is needed
	_, err = a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{PercentBP: 9000}, g.staff)
	wantCode(t, err, "REASON_REQUIRED")
	o, err = a.SetOrderAdjust(ctx, o.ID, 0, nine, g.staff)
	noErr(t, err)
	if o.Totals.Total != 36400 || o.Totals.StaffDiscount != 3500 || o.Due != 36400 || o.AdjReason != "送晚了" {
		t.Fatalf("10%% off on the way: total %d off %d due %d why %q; hand-worked 364.00, 35.00", o.Totals.Total,
			o.Totals.StaffDiscount, o.Due, o.AdjReason)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "adjust" || delta != -3500 {
		t.Fatalf("ledger %s %d, hand-worked adjust −35.00", kind, delta)
	}
	checked(t, "LQ-S1 10% off on the way", o.ID)

	// written down for the rider: 399.00 → 364.00 at the door, why, pushed
	ch := o.Changed
	if ch == nil || ch.Amount == nil || ch.RiderID != g.rider1 || ch.RiderSeenAt != nil || ch.Amount.CollectFrom != 39900 ||
		ch.Amount.CollectTo != 36400 || ch.Amount.TotalFrom != 39900 || ch.Amount.TotalTo != 36400 || ch.Amount.Why != "送晚了" ||
		len(ch.Fields) != 1 || ch.Fields[0] != app.FieldAmount {
		t.Fatalf("change %+v", ch)
	}
	var pushes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='push' AND (payload->>'user_id')::bigint = $1
		AND payload->'message'->>'title_key' = 'sys.push.rider.amount_changed'
		AND payload->'message'->>'body' LIKE '%💵 ₱399 → ₱364 · 送晚了'`, g.rider1).Scan(&pushes))
	if pushes != 1 {
		t.Fatalf("the rider was told the new amount %d times", pushes)
	}
	var events int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM open_events WHERE object_id=$1 AND type='order.amount_changed'
		AND previous->>'total' = '39900'`, o.ID).Scan(&events))
	if events != 1 {
		t.Fatalf("%d order.amount_changed events", events)
	}
	// once on its way the amount only goes down: taking the discount away is refused
	_, err = a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{}, g.staff)
	wantCode(t, err, "AMOUNT_UP")
	// the change log: one line for it, not the audit's too
	log, err := a.OrderChangeLog(ctx, o.ID)
	noErr(t, err)
	var mine, adjusted int
	for _, e := range log {
		switch e.Action {
		case "order.amount_changed":
			mine++
			if e.Change == nil || e.Change.Amount == nil || e.Change.Amount.CollectTo != 36400 {
				t.Fatalf("log line %+v", e.Change)
			}
		case "order.adjusted":
			adjusted++
		}
	}
	if mine != 1 || adjusted != 0 {
		t.Fatalf("change log: %d amount lines, %d audit lines", mine, adjusted)
	}

	// the rider's task shows it until they say they saw it
	tasks, err := a.RiderTasks(ctx, g.rider1)
	noErr(t, err)
	if len(tasks) != 1 || tasks[0].Changed == nil || tasks[0].Changed.Amount == nil || tasks[0].Due != 36400 {
		t.Fatalf("rider's task %+v", tasks)
	}
	o, err = a.RiderChangesSeen(ctx, o.Delivery.ID, g.rider1)
	noErr(t, err)
	if o.Changed.RiderSeenAt == nil {
		t.Fatal("the rider saw it")
	}

	// LQ-S2: the page still said 399.00: refused, nothing recorded
	_, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 39900, nil, 39900)
	wantCode(t, err, "AMOUNT_CHANGED")
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.Cash != nil || o.FulfillmentStatus != "out_for_delivery" || o.PaymentStatus != "unpaid" {
		t.Fatalf("refused delivery recorded: cash %+v %s %s", o.Cash, o.FulfillmentStatus, o.PaymentStatus)
	}
	checked(t, "LQ-S2 the old amount refused", o.ID)
	// the customer hands over 1,000.00: the rider keeps 364.00 and gives 636.00 change (P13)
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 36400, nil, 36400)
	noErr(t, err)
	if o.Cash == nil || o.Cash.AmountDue != 36400 || o.Cash.AmountCollected != 36400 || o.PaymentStatus != "paid" {
		t.Fatalf("delivered: %+v %s; hand-worked 364.00 due and collected", o.Cash, o.PaymentStatus)
	}
	checked(t, "LQ-S1 delivered, 364.00 collected", o.ID)
	// delivered: too late
	if o.AdjustOpen {
		t.Fatal("a delivered order's discount still open")
	}
	_, err = a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{Mode: "round", Amount: 400, Reason: "x"}, g.staff)
	wantCode(t, err, "INVALID_STATE")
}

// LQ-S8 (LQ11; BALANCE_CHECK B-S58): paid from the store balance in full,
// 350.00 typed after the rider set off: 49.00 back to the balance, nothing at
// the door. Then the same order paid in advance by GCash: 49.00 owed back (P6).
func TestBalanceSampleLQS8_PaidThenLowerOnTheWay(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	cust, phone := customer(t)
	// 500.00 in the balance from a refund of an earlier pickup
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 2}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	first, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	first = finishPickup(t, first, g.staff)
	_, _, err = a.Refund(ctx, first.ID, app.RefundInput{Lines: refundLines(itemByName(first, "set").ID, 2), Reason: "x",
		ToCredit: true, Consent: "phone", Amount: i64(50000)}, g.staff)
	noErr(t, err)
	if c := creditAt(t, cust, g.branchID); c != 50000 {
		t.Fatalf("balance %d, 500.00 given", c)
	}
	wantBooks(t, "B-S58 refunded", storeBooks(t, g.branchID), map[string]int64{"store_refund": -50000})

	at := g.cbd()
	q, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err = a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	if o.Totals.Total != 39900 || o.CreditPaid != 39900 || creditAt(t, cust, g.branchID) != 10100 {
		t.Fatalf("placed: total %d from the balance %d, left %d; hand-worked 399.00, 399.00, 101.00", o.Totals.Total,
			o.CreditPaid, creditAt(t, cust, g.branchID))
	}
	o, err = a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	checked(t, "LQ-S8 placed from the balance", o.ID)
	wantBooks(t, "B-S58 spent", storeBooks(t, g.branchID), map[string]int64{"store_refund": -50000, "store_sales": 39900})
	o = g.readyAndOut(t, o)
	checked(t, "LQ-S8 on the way", o.ID)

	typed := app.Adjust{Mode: "set_total", Amount: 35000, Reason: "顾客投诉"}
	pv, err := a.PreviewOrderAdjust(ctx, o.ID, typed)
	noErr(t, err)
	if d := pv.Door; pv.Total != 35000 || d == nil || !d.Departed || d.CollectFrom != 0 || d.CollectTo != 0 || d.CreditBack != 4900 {
		t.Fatalf("preview %d %+v; hand-worked 350.00, nothing at the door, 49.00 back", pv.Total, pv.Door)
	}
	if c := creditAt(t, cust, g.branchID); c != 10100 {
		t.Fatalf("the preview moved the balance: %d", c)
	}
	o, err = a.SetOrderAdjust(ctx, o.ID, 0, typed, g.staff)
	noErr(t, err)
	if o.Totals.Total != 35000 || o.CreditPaid != 35000 || o.Due != 0 || creditAt(t, cust, g.branchID) != 15000 {
		t.Fatalf("typed 350.00: total %d from the balance %d due %d left %d; hand-worked 350.00, 350.00, 0, 150.00",
			o.Totals.Total, o.CreditPaid, o.Due, creditAt(t, cust, g.branchID))
	}
	if kind, delta := lastMoney(t, o.ID); kind != "adjust" || delta != -4900 {
		t.Fatalf("ledger %s %d, hand-worked adjust −49.00", kind, delta)
	}
	var back int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(p.amount), 0) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
		JOIN wallet_accounts w ON w.id = p.account_id WHERE j.order_id=$1 AND j.kind = 'return' AND w.customer_id IS NOT NULL`, o.ID).Scan(&back))
	if back != 4900 {
		t.Fatalf("voucher back %d, hand-worked 49.00", back)
	}
	if c := o.Changed; c == nil || c.Amount == nil || c.Amount.CollectFrom != 0 || c.Amount.CollectTo != 0 ||
		c.Amount.TotalFrom != 39900 || c.Amount.TotalTo != 35000 {
		t.Fatalf("change %+v", o.Changed)
	}
	// the customer is told what they pay now, never why
	var title, body string
	noErr(t, a.DB.QueryRow(ctx, `SELECT title, body FROM customer_messages WHERE customer_id=$1 AND msg_key='order.amount_changed'`,
		cust).Scan(&title, &body))
	if title != "商家调整了订单金额" || !strings.HasSuffix(body, "应付 ₱399 → ₱350") || strings.Contains(body, "投诉") {
		t.Fatalf("customer's message %q %q", title, body)
	}
	checked(t, "LQ-S8 350.00 typed on the way", o.ID)
	walletClean(t)
	wantBooks(t, "B-S58 given back", storeBooks(t, g.branchID), map[string]int64{"store_refund": -50000, "store_sales": 35000})
	// nothing at the door
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 0, nil, 0)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.Cash != nil || o.CreditPaid != 35000 {
		t.Fatalf("delivered: %s cash %+v from the balance %d", o.PaymentStatus, o.Cash, o.CreditPaid)
	}
	checked(t, "LQ-S8 delivered", o.ID)
	walletClean(t)

	// paid in advance by GCash: 49.00 paid too much, owed back once delivered (P6)
	gcash := payPH(t, g.store)
	o = g.staffOrder(t, g.cbd(), gcash, app.StaffLine{ItemID: g.set, Qty: 1})
	if o.Totals.Total != 39900 || o.PaymentStatus != "paid" || !o.AdjustOpen {
		t.Fatalf("prepaid: %d %s open %v", o.Totals.Total, o.PaymentStatus, o.AdjustOpen)
	}
	o = g.readyAndOut(t, o)
	pv, err = a.PreviewOrderAdjust(ctx, o.ID, typed)
	noErr(t, err)
	if d := pv.Door; d == nil || d.CollectFrom != 0 || d.CollectTo != 0 || d.OverpaidFrom != 0 || d.OverpaidTo != 4900 {
		t.Fatalf("prepaid preview %+v; hand-worked 49.00 paid too much", pv.Door)
	}
	o, err = a.SetOrderAdjust(ctx, o.ID, 0, typed, g.staff)
	noErr(t, err)
	if o.Totals.Total != 35000 || o.PaymentStatus != "paid" || o.Overpaid != 4900 {
		t.Fatalf("prepaid typed: total %d %s overpaid %d; hand-worked 350.00 paid, 49.00 too much",
			o.Totals.Total, o.PaymentStatus, o.Overpaid)
	}
	checked(t, "LQ-S8 prepaid, 350.00 typed on the way", o.ID)
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 0, nil, 0)
	noErr(t, err)
	if o.Cash != nil || o.OverpaidOwed != 4900 || !o.OverpaidOpen {
		t.Fatalf("prepaid delivered: cash %+v owed %d open %v", o.Cash, o.OverpaidOwed, o.OverpaidOpen)
	}
	checked(t, "LQ-S8 prepaid delivered", o.ID)
}

// Paid in advance, before it leaves (Q4 A): lower is fine, higher is not; a
// failed delivery takes a discount until it goes again; money taken at the
// door closes it; a pickup and a platform's order as before.
func TestCashChangeEdges(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	gcash := payPH(t, g.store)

	// prepaid, still in the store: 10% off, no reason needed
	o := g.staffOrder(t, g.cbd(), gcash, app.StaffLine{ItemID: g.set, Qty: 1})
	o, err := a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{PercentBP: 9000}, g.staff)
	noErr(t, err)
	if o.Totals.Total != 36400 || o.PaymentStatus != "paid" || o.Overpaid != 3500 || o.Changed != nil {
		t.Fatalf("prepaid in the store: total %d %s overpaid %d change %+v; hand-worked 364.00, 35.00 too much",
			o.Totals.Total, o.PaymentStatus, o.Overpaid, o.Changed)
	}
	checked(t, "prepaid 10% off in the store", o.ID)
	_, err = a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{}, g.staff)
	wantCode(t, err, "AMOUNT_UP")

	// a failed delivery takes a discount before it goes again; the new
	// amount is the one collected on the second trip (LQ12)
	o = g.readyAndOut(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1}))
	o, err = a.RiderFail(ctx, o.Delivery.ID, g.rider1, app.FailInput{Code: "other", Reason: "nobody home"})
	noErr(t, err)
	if !o.AdjustOpen || !o.AdjustDeparted {
		t.Fatalf("failed: open %v departed %v", o.AdjustOpen, o.AdjustDeparted)
	}
	o, err = a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{Mode: "round", Amount: 900, Reason: "让顾客等了"}, g.staff)
	noErr(t, err)
	if o.Totals.Total != 39000 || o.Due != 39000 {
		t.Fatalf("round-off after the failure: %d %d; hand-worked 399 − 9 = 390.00", o.Totals.Total, o.Due)
	}
	if o.Changed == nil || o.Changed.Amount == nil || o.Changed.RiderID != 0 {
		t.Fatalf("after the failure nobody carries it: %+v", o.Changed)
	}
	checked(t, "round-off after the failure", o.ID)
	o, err = a.Redeliver(ctx, o.ID, g.rider1, g.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, g.rider1)
	noErr(t, err)
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 39000, nil, 39000)
	noErr(t, err)
	checked(t, "delivered after the failure", o.ID)

	// money taken at the door closes it (as the order-edit rule GZ7)
	o = g.readyAndOut(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1}))
	_, err = a.DB.Exec(ctx, `INSERT INTO cash_collections (order_id, branch_id, rider_id, amount_due, amount_collected)
		VALUES ($1, $2, $3, 39900, 39900)`, o.ID, g.branchID, g.rider1)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.AdjustOpen {
		t.Fatal("open after money was taken at the door")
	}
	_, err = a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{PercentBP: 9000, Reason: "x"}, g.staff)
	wantCode(t, err, "COLLECTED")

	// a pickup: until it is taken, as before, and no rider to tell
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 1}}}, "")
	noErr(t, err)
	_, phone := customer(t)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Bo"})
	noErr(t, err)
	p, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	p, err = a.SetOrderAdjust(ctx, p.ID, 0, app.Adjust{PercentBP: 9000}, g.staff)
	noErr(t, err)
	if p.Totals.Total != 31500 || p.AdjustDeparted || p.Changed != nil {
		t.Fatalf("pickup: %d departed %v; hand-worked (380 − 30) × 0.9 = 315.00", p.Totals.Total, p.AdjustDeparted)
	}
	checked(t, "pickup 10% off", p.ID)
	p = finishPickup(t, p, g.staff)
	_, err = a.SetOrderAdjust(ctx, p.ID, 0, app.Adjust{PercentBP: 8000}, g.staff)
	wantCode(t, err, "INVALID_STATE")

	// a platform's order: never (D10)
	grab := grabFor(t, g.store)
	po, err := a.PlacePlatformOrder(ctx, g.branchID, g.staff, uniq("k"), app.PlatformOrderInput{PlatformID: grab,
		PlatformNo: uniq("GF-"), CustomerName: "Cy", Items: []app.StaffLine{{ItemID: g.set, Qty: 1}}})
	noErr(t, err)
	if po.AdjustOpen {
		t.Fatal("a platform's order is open to a discount")
	}
	_, err = a.SetOrderAdjust(ctx, po.ID, 0, app.Adjust{PercentBP: 9000}, g.staff)
	wantCode(t, err, "INVALID_STATE")
}
