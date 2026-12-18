package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Money paid in advance beyond what the order came to (codex review 979ad91,
// N3; docs/PRICING_CHECK.md P6, samples S27 and S28). Every number here was
// worked out by hand; never copy one from the program's output.

// placePrepaid places a staff pickup of tea and water paid by GCash in
// advance: tax 12% on top, service 5%, packaging 10.00 (S27): 127.62.
func placePrepaid(t *testing.T, s *store, phone string) *app.Order {
	t.Helper()
	gcash := payPH(t, s)
	out, err := testApp.PlaceStaffOrder(context.Background(), s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{Phone: phone, Source: "wechat"},
		ServiceType: "pickup", Accept: true, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}},
		Pay: &app.PayInput{Type: "online", ChannelID: gcash}})
	noErr(t, err)
	o := out.Order
	if o.Totals.Total != 12762 || o.PaymentStatus != "paid" || o.AmountReceived == nil || *o.AmountReceived != 12762 {
		t.Fatalf("placed: %d %s, hand-worked 127.62 paid in advance", o.Totals.Total, o.PaymentStatus)
	}
	checked(t, "placed, paid in advance", o.ID)
	return o
}

func overpaidRow(t *testing.T, s *store, orderID int64) *app.OverpaidOrder {
	t.Helper()
	list, err := testApp.OverpaidOrders(context.Background(), s.branchID)
	noErr(t, err)
	for i := range list {
		if list[i].OrderID == orderID {
			return &list[i]
		}
	}
	return nil
}

// S27: the water is taken off before the customer collects the order.
//
//	tea and water 127.62 paid by GCash; the tea alone 92.34; paid too much 35.28
//	before the customer has it: shown, not yet to give back (dishes can still be added)
//	the day's reconciliation: GCash 92.34 (the order), 35.28 taken in beyond it and owed
//	collected: 20.00 given back by GCash, 15.28 owed; then the 15.28: nothing owed
//	the day: GCash 92.34, 35.28 in and 35.28 back, net 92.34
func TestPricingSampleS27_PrepaidVoidGivesBack(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	o := placePrepaid(t, s, "+639181120271")
	r, err := a.VoidLine(ctx, itemByName(o, "water").ID, app.VoidInput{ReasonKind: "customer", Reason: "不要水了",
		ExpectedVersion: o.Version}, s.staff, true)
	noErr(t, err)
	o = r.Order
	if o.Totals.Total != 9234 || o.Overpaid != 3528 || o.OverpaidOwed != 3528 || o.OverpaidOpen || o.PaymentStatus != "paid" {
		t.Fatalf("water off: total %d overpaid %d owed %d open %v %s; hand-worked 92.34, 35.28 owed, not yet",
			o.Totals.Total, o.Overpaid, o.OverpaidOwed, o.OverpaidOpen, o.PaymentStatus)
	}
	checked(t, "S27 water off", o.ID)
	_, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{IdemKey: uniq("k")}, s.staff)
	wantCode(t, err, "OVERPAID_NOT_YET")
	if x := overpaidRow(t, s, o.ID); x == nil || x.Owed != 3528 || x.Open || x.Received != 12762 || x.Total != 9234 {
		t.Fatalf("cash page before collecting: %+v", x)
	}
	rc := reconToday(t, s)
	if reconRow(rc, "online") != 9234 || rc.Total != 9234 || rc.Net != 9234 || rc.Overpaid.In != 3528 || rc.Overpaid.CashIn != 0 ||
		rc.Overpaid.Owed != 3528 || rc.Overpaid.OwedOrders != 1 || rc.Overpaid.Out != 0 || rc.Cash.Expected != 0 {
		t.Fatalf("the day before collecting: rows %+v total %d overpaid %+v drawer %d", rc.Rows, rc.Total, rc.Overpaid, rc.Cash.Expected)
	}

	for _, it := range o.Items {
		if it.PrepStatus != "ready" && it.PrepStatus != "cancelled" {
			o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	o, err = checkedHandoff(a, ctx, o.ID, s.staff)
	noErr(t, err)
	if o.PaymentStatus != "paid" || *o.AmountReceived != 12762 || o.OverpaidOwed != 3528 || !o.OverpaidOpen {
		t.Fatalf("collected: %s received %d owed %d open %v", o.PaymentStatus, *o.AmountReceived, o.OverpaidOwed, o.OverpaidOpen)
	}
	checked(t, "S27 collected", o.ID)

	// part of it, then more than is left, then the rest; the same press twice records it once
	part := int64(2000)
	key := uniq("k")
	o, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{Amount: &part, Note: "GCash 转回", IdemKey: key}, s.staff)
	noErr(t, err)
	if o.OverpaidBack != 2000 || o.OverpaidOwed != 1528 || len(o.OverpaidRefunds) != 1 || o.OverpaidRefunds[0].PayType != "online" ||
		o.OverpaidRefunds[0].Method != "GCash" {
		t.Fatalf("20.00 back: back %d owed %d %+v", o.OverpaidBack, o.OverpaidOwed, o.OverpaidRefunds)
	}
	checked(t, "S27 20.00 back", o.ID)
	o, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{Amount: &part, Note: "GCash 转回", IdemKey: key}, s.staff)
	noErr(t, err)
	if o.OverpaidBack != 2000 || len(o.OverpaidRefunds) != 1 {
		t.Fatalf("pressed again: back %d, %d records", o.OverpaidBack, len(o.OverpaidRefunds))
	}
	tooMuch := int64(1600)
	_, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{Amount: &tooMuch, IdemKey: uniq("k")}, s.staff)
	wantCode(t, err, "VALIDATION")
	o, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{IdemKey: uniq("k")}, s.staff)
	noErr(t, err)
	if o.OverpaidBack != 3528 || o.OverpaidOwed != 0 || o.OverpaidOpen || len(o.OverpaidRefunds) != 2 || o.OverpaidRefunds[1].Amount != 1528 {
		t.Fatalf("the rest back: back %d owed %d %+v", o.OverpaidBack, o.OverpaidOwed, o.OverpaidRefunds)
	}
	checked(t, "S27 all back", o.ID)
	_, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{IdemKey: uniq("k")}, s.staff)
	wantCode(t, err, "NOT_OVERPAID")
	if x := overpaidRow(t, s, o.ID); x != nil {
		t.Fatalf("still on the cash page: %+v", x)
	}
	rc = reconToday(t, s)
	if reconRow(rc, "online") != 9234 || rc.Total != 9234 || rc.Net != 9234 || rc.Refunds.Total != 0 || rc.Overpaid.In != 3528 ||
		rc.Overpaid.Out != 3528 || rc.Overpaid.Owed != 0 || rc.Overpaid.OwedOrders != 0 || rc.Cash.Expected != 0 {
		t.Fatalf("the day after: rows %+v total %d net %d overpaid %+v drawer %d", rc.Rows, rc.Total, rc.Net, rc.Overpaid, rc.Cash.Expected)
	}

	// the tea is refunded by dish afterwards: up to what the order came to, 92.34
	q, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "tea").ID, 1), Reason: "不好喝",
		Method: "GCash", PayType: "online", Dry: true}, s.staff)
	noErr(t, err)
	if q.Received != 9234 || q.Left != 9234 || q.Suggested != 9234 {
		t.Fatalf("refund by dish: received %d left %d suggested %d, hand-worked 92.34", q.Received, q.Left, q.Suggested)
	}
}

// S28: an order paid in advance, put right to cash, then cancelled: it came
// to nothing, so all of it goes back and none of it is takings.
//
//	tea and water 127.62 paid in advance, corrected to cash: the drawer 127.62 (cash 127.62)
//	cancelled: cash row gone, 127.62 taken in beyond what it came to, owed; the drawer still 127.62
//	127.62 given back from the drawer: nothing owed, the drawer 0.00, takings 0.00
func TestPricingSampleS28_PrepaidCancelledGivesAllBack(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	o := placePrepaid(t, s, "+639181120281")
	o, err := a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "cash"}, s.staff)
	noErr(t, err)
	checked(t, "S28 corrected to cash", o.ID)
	rc := reconToday(t, s)
	if reconRow(rc, "cash") != 12762 || rc.Cash.Counter != 12762 || rc.Cash.Expected != 12762 || rc.Overpaid.In != 0 {
		t.Fatalf("paid in cash: rows %+v cash %+v overpaid %+v", rc.Rows, rc.Cash, rc.Overpaid)
	}
	o, err = a.StaffCancel(ctx, o.ID, o.Version, "顾客不要了", s.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || o.Overpaid != 12762 || o.OverpaidOwed != 12762 || !o.OverpaidOpen {
		t.Fatalf("cancelled: %s overpaid %d owed %d open %v; hand-worked all 127.62 owed", o.AcceptanceStatus, o.Overpaid,
			o.OverpaidOwed, o.OverpaidOpen)
	}
	checked(t, "S28 cancelled", o.ID)
	if x := overpaidRow(t, s, o.ID); x == nil || x.Owed != 12762 || !x.Open || !x.Cancelled || x.Total != 0 || x.PayType != "cash" {
		t.Fatalf("cash page: %+v", x)
	}
	rc = reconToday(t, s)
	if reconRow(rc, "cash") != 0 || rc.Total != 0 || rc.Count != 0 || rc.Cash.Counter != 0 || rc.Overpaid.In != 12762 ||
		rc.Overpaid.CashIn != 12762 || rc.Overpaid.Owed != 12762 || rc.Cash.Overpaid != 12762 || rc.Cash.Expected != 12762 {
		t.Fatalf("cancelled: rows %+v total %d cash %+v overpaid %+v", rc.Rows, rc.Total, rc.Cash, rc.Overpaid)
	}
	o, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{Note: "当面退现金", IdemKey: uniq("k")}, s.staff)
	noErr(t, err)
	if o.OverpaidBack != 12762 || o.OverpaidOwed != 0 || o.OverpaidRefunds[0].PayType != "cash" {
		t.Fatalf("given back: back %d owed %d %+v", o.OverpaidBack, o.OverpaidOwed, o.OverpaidRefunds)
	}
	checked(t, "S28 given back", o.ID)
	rc = reconToday(t, s)
	if rc.Total != 0 || rc.Net != 0 || rc.Overpaid.Out != 12762 || rc.Overpaid.CashOut != 12762 || rc.Overpaid.Owed != 0 ||
		rc.Cash.Overpaid != 0 || rc.Cash.Expected != 0 {
		t.Fatalf("given back: total %d cash %+v overpaid %+v", rc.Total, rc.Cash, rc.Overpaid)
	}
}

// A rejected order paid in advance owes all of it back too; an order nobody
// paid in advance owes nothing.
func TestOverpaidOnlyForOrdersPaidInAdvance(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	gcash := payPH(t, s)
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{Phone: "+639181120291", Source: "wechat"},
		ServiceType: "pickup", Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}},
		Pay: &app.PayInput{Type: "online", ChannelID: gcash}})
	noErr(t, err)
	o, err := a.Reject(ctx, out.Order.ID, out.Order.Version, "售罄", s.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "rejected" || o.OverpaidOwed != 9234 || !o.OverpaidOpen {
		t.Fatalf("rejected: %s owed %d open %v; hand-worked 92.34", o.AcceptanceStatus, o.OverpaidOwed, o.OverpaidOpen)
	}
	checked(t, "rejected", o.ID)

	plain := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}})
	r, err := a.VoidLine(ctx, itemByName(plain, "water").ID, app.VoidInput{ReasonKind: "customer", Reason: "不要了",
		ExpectedVersion: plain.Version}, s.staff, true)
	noErr(t, err)
	if r.Order.Overpaid != 0 || r.Order.OverpaidOwed != 0 {
		t.Fatalf("pay at pickup: overpaid %d", r.Order.Overpaid)
	}
	_, err = a.RefundOverpaid(ctx, plain.ID, app.OverpaidInput{IdemKey: uniq("k")}, s.staff)
	wantCode(t, err, "NOT_OVERPAID")
	_, err = a.RefundOverpaid(ctx, plain.ID, app.OverpaidInput{}, s.staff)
	wantCode(t, err, "VALIDATION")
	checked(t, "pay at pickup", plain.ID)
}
