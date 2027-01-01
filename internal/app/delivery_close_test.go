package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// sbShop is the store of docs/DELIVERY_FAIL_DESIGN.md §8.2 (GZ-S1's: 马卡蒂
// CBD 49.00, no tax, service charge, packaging fee or promotion; the cash
// table not checked): 珍珠奶茶 165.50, two of them 380.00 delivered. Its
// stock (SB-S6): a cup takes milk 200 ml (0.10 / ml) 20.00 + pearls 50 g
// (0.12 / g) 6.00 + a cup 3.00 = 29.00; every takeout order a bag, 2.00.
type sbShop struct {
	*psShop
	tea, q, r int64
	stock     map[string]int64
}

func newSBShop(t *testing.T) *sbShop {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	s := &sbShop{psShop: newPSShop(t), stock: map[string]int64{}}
	s.tea, s.q, s.r = s.item(t, "珍珠奶茶", 16550), s.item(t, "Q", 23100), s.item(t, "R", 10000)
	sys := app.Actor{Type: "system"}
	for _, x := range [][3]string{{"milk", "raw", "ml"}, {"pearl", "raw", "g"}, {"cup", "pack", "pc"}, {"bag", "pack", "pc"}} {
		id, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: x[1], Name: "sb-" + x[0], Unit: x[2]}, sys)
		noErr(t, err)
		s.stock[x[0]] = id
	}
	switchStock(t, s.branchID, true)
	_, err := a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{
		TakeoutExtras: []app.StockPart{{StockItemID: s.stock["bag"], Qty: milli}}}, sys)
	noErr(t, err)
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.tea, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{
		{StockItemID: s.stock["milk"], Qty: 200 * milli}, {StockItemID: s.stock["pearl"], Qty: 50 * milli},
		{StockItemID: s.stock["cup"], Qty: milli}}}, sys))
	amt := func(v int64) *int64 { return &v }
	_, err = a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: s.stock["milk"], UnitQty: 10000 * milli, Amount: amt(100000)},
		{StockItemID: s.stock["pearl"], UnitQty: 1000 * milli, Amount: amt(12000)},
		{StockItemID: s.stock["cup"], UnitQty: 100 * milli, Amount: amt(30000)},
		{StockItemID: s.stock["bag"], UnitQty: 100 * milli, Amount: amt(20000)}}}, uniq("r"), sys)
	noErr(t, err)
	return s
}

// failed has the order packed, given to Rommel (rider1), taken and
// reported undelivered by the desk for him.
func (s *sbShop) failed(t *testing.T, o *app.Order, code string) *app.Order {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	if o.PackingStatus != "packed" {
		o = s.packed(t, o)
	}
	_, err := a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: s.rider1,
		Orders: []app.DispatchPick{{ID: o.ID}}}, s.staff)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	o, err = a.StaffFail(ctx, o.ID, app.FailInput{Code: code, Reason: map[bool]string{true: "说不清", false: ""}[code == "other"]}, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "delivery_failed" {
		t.Fatalf("failed: %s", o.FulfillmentStatus)
	}
	checked(t, "failed "+o.PublicNo, o.ID)
	return o
}

// told gives the order's customer an account, so the customer's messages
// can be read.
func told(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	cust, _ := customer(t)
	_, err := testApp.DB.Exec(context.Background(), `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, cust)
	noErr(t, err)
	return o
}

// stockOf is an order's stock moves of a kind: quantity and amount.
func stockOf(t *testing.T, orderID int64, kind string) (int64, int64) {
	t.Helper()
	var q, amt int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(qty), 0), COALESCE(sum(amount), 0) FROM stock_moves
		WHERE order_id=$1 AND kind=$2`, orderID, kind).Scan(&q, &amt))
	return q, amt
}

// stockBook is the store's book of all its stock: quantity and amount.
func (s *sbShop) stockBook(t *testing.T) (int64, int64) {
	t.Helper()
	var q, amt int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(qty), 0), COALESCE(sum(amount), 0) FROM stock_levels
		WHERE branch_id=$1`, s.branchID).Scan(&q, &amt))
	return q, amt
}

func (s *sbShop) stockClean(t *testing.T, step string) {
	t.Helper()
	bad, err := testApp.CheckStock(context.Background(), s.branchID)
	noErr(t, err)
	if len(bad) > 0 {
		t.Fatalf("%s: the stock check\n  %v", step, bad)
	}
}

func closeIn(code string, kept int64, paid *int64) app.CloseFailInput {
	return app.CloseFailInput{Code: code, Kept: kept, ExpectPaid: paid}
}

// SB-S1 (rules SB1, SB3, SB5, LQ9, PS9): cash on delivery 380.00, the
// customer said ₱500: 120.00 of change out of the drawer. Undelivered: still
// unpaid, 380.00 at the door, no takings; Rommel owes the 120.00 back.
// Closed for the customer's fault: nothing was paid, nothing to keep;
// 60.00 of stock goes out on a waste of 送失败带回; Rommel hands the 120.00 back.
func TestPricingSampleSBS1_CashOnDeliveryClosed(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	r0 := s.recon(t)
	q0, amt0 := s.stockBook(t)
	o := cashOrder(t, s.gzShop, 50000, app.StaffLine{ItemID: s.tea, Qty: 2})
	if o.Totals.Total != 38000 || o.Due != 38000 {
		t.Fatalf("SB-S1: %d due %d; hand-worked 165.50 × 2 + 49.00 = 380.00", o.Totals.Total, o.Due)
	}
	if _, amt := stockOf(t, o.ID, "sale"); amt != -6000 {
		t.Fatalf("SB-S6 the order took %d of stock, hand-worked 29.00 × 2 + 2.00 = 60.00", -amt)
	}
	checked(t, "SB-S1 placed", o.ID)
	o = s.failed(t, o, "unreachable")
	if o.PaymentStatus != "unpaid" || o.Due != 38000 || o.FailFault != "customer" {
		t.Fatalf("SB-S1 failed: %s due %d %q; unpaid, 380.00 at the door, the customer's", o.PaymentStatus, o.Due, o.FailFault)
	}
	r1 := s.recon(t)
	if r1.Total != r0.Total || r1.Cash.FloatOut != r0.Cash.FloatOut+12000 || r1.Cash.Expected != r0.Cash.Expected-12000 {
		t.Fatalf("SB-S1 failed: takings %d → %d, change out %d → %d, drawer %d → %d; hand-worked the same, +120.00, −120.00",
			r0.Total, r1.Total, r0.Cash.FloatOut, r1.Cash.FloatOut, r0.Cash.Expected, r1.Cash.Expected)
	}

	quote, err := a.FailCloseQuote(ctx, nil, o.ID)
	noErr(t, err)
	if quote.Paid != 0 || quote.Fee != 4900 || quote.Code != "unreachable" || quote.Fault != "customer" || !quote.Stock ||
		quote.Waste == nil || *quote.Waste != 6000 {
		t.Fatalf("SB-S1 the close dialog %+v; nothing paid, 49.00 fee, 60.00 of stock", quote)
	}
	_, err = a.CloseFailed(ctx, o.ID, closeIn("unreachable", 1, i64(0)), s.staff)
	wantCode(t, err, "KEPT_OVER")
	o, err = a.CloseFailed(ctx, o.ID, closeIn("unreachable", 0, i64(0)), s.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || o.PaymentStatus != "unpaid" || o.FailFault != "customer" || o.FailKept != 0 ||
		o.CloseReason != "fail_unreachable" || o.Totals.Total != 38000 {
		t.Fatalf("SB-S1 closed: %s %s %q kept %d %q %d", o.AcceptanceStatus, o.PaymentStatus, o.FailFault, o.FailKept, o.CloseReason,
			o.Totals.Total)
	}
	checked(t, "SB-S1 closed", o.ID)
	if q, amt := stockOf(t, o.ID, "fail_waste"); amt != -6000 || q >= 0 {
		t.Fatalf("SB-S6 送失败损耗 %d / %d, hand-worked 60.00", q, amt)
	}
	if _, amt := stockOf(t, o.ID, "sale_back"); amt != 6000 {
		t.Fatalf("SB-S6 back %d, hand-worked 60.00", amt)
	}
	if q, amt := s.stockBook(t); amt != amt0-6000 || q >= q0 {
		t.Fatalf("SB-S6 the book %d / %d → %d / %d; hand-worked 60.00 less since the order, the close changing nothing", q0, amt0, q, amt)
	}
	s.stockClean(t, "SB-S1 closed")
	r2 := s.recon(t)
	if r2.Total != r0.Total || r2.Cash.Expected != r1.Cash.Expected {
		t.Fatalf("SB-S1 closed: takings %d → %d, drawer %d → %d; hand-worked no change", r0.Total, r2.Total, r1.Cash.Expected, r2.Cash.Expected)
	}
	rep, err := a.WasteReport(ctx, nil, s.branchID, time.Now())
	noErr(t, err)
	found := false
	for _, x := range rep.Reasons {
		if x.Reason.Code == "failed_delivery" {
			found = x.N == 1 && x.Amount != nil && *x.Amount == 6000
		}
	}
	if !found {
		t.Fatalf("SB-S6 the waste report: %+v; 送失败带回 1 waste 60.00", rep.Reasons)
	}

	// Rommel back at the store: the 120.00 of change is all he owes
	h, err := a.HandIn(ctx, s.branchID, s.rider1, uniq("k"), app.HandInInput{Returned: 12000}, s.staff)
	noErr(t, err)
	if h.Owed != 12000 {
		t.Fatalf("SB-S1 Rommel owed %d, hand-worked 120.00", h.Owed)
	}
	if r3 := s.recon(t); r3.Cash.Expected != r0.Cash.Expected || r3.Total != r0.Total {
		t.Fatalf("SB-S1 handed in: drawer %d → %d, takings %d → %d; hand-worked back to where it was", r0.Cash.Expected,
			r3.Cash.Expected, r0.Total, r3.Total)
	}
}

// SB-S2 (rules SB3, SB4, P6): a staff order paid 380.00 by GCash, closed
// for the customer's fault keeping 200.00: 200.00 of takings in the GCash
// row, 180.00 to give back, given back.
func TestPricingSampleSBS2_PrepaidKeepsSome(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	r0 := s.recon(t)
	o := told(t, s.staffOrder(t, s.cbd(), s.gcash, app.StaffLine{ItemID: s.tea, Qty: 2}))
	if o.Totals.Total != 38000 || o.PaymentStatus != "paid" {
		t.Fatalf("SB-S2: %d %s; 380.00 paid by GCash", o.Totals.Total, o.PaymentStatus)
	}
	o = s.failed(t, o, "refused")
	if r := s.recon(t); reconRow(r, "online") != reconRow(r0, "online")+38000 {
		t.Fatalf("SB-S2 before closing: GCash %d → %d; hand-worked +380.00", reconRow(r0, "online"), reconRow(r, "online"))
	}
	quote, err := a.FailCloseQuote(ctx, nil, o.ID)
	noErr(t, err)
	if quote.Paid != 38000 || quote.Prepaid != 38000 || quote.Credit != 0 || quote.PayType != "online" || quote.Fault != "customer" {
		t.Fatalf("SB-S2 the close dialog %+v; 380.00 paid by GCash", quote)
	}
	// what the dialog showed is not what was paid, the store's fault keeps
	// nothing, nothing beyond what was paid: nothing done
	_, err = a.CloseFailed(ctx, o.ID, closeIn("refused", 20000, i64(37900)), s.staff)
	wantCode(t, err, "AMOUNT_CHANGED")
	_, err = a.CloseFailed(ctx, o.ID, app.CloseFailInput{Code: "refused", Fault: "store", Kept: 20000, ExpectPaid: i64(38000)}, s.staff)
	wantCode(t, err, "KEPT_STORE_FAULT")
	_, err = a.CloseFailed(ctx, o.ID, closeIn("refused", 38001, i64(38000)), s.staff)
	wantCode(t, err, "KEPT_OVER")
	_, err = a.CloseFailed(ctx, o.ID, closeIn("refused", -1, i64(38000)), s.staff)
	wantCode(t, err, "KEPT_OVER")
	if g, _ := a.GetOrder(ctx, o.ID); g.AcceptanceStatus != "accepted" || g.FailKept != 0 {
		t.Fatalf("SB-S2 after the refusals: %s kept %d", g.AcceptanceStatus, g.FailKept)
	}
	o, err = a.CloseFailed(ctx, o.ID, closeIn("refused", 20000, i64(38000)), s.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || o.PaymentStatus != "paid" || o.PayType != "online" || o.FailKept != 20000 ||
		o.Overpaid != 18000 || o.OverpaidOwed != 18000 || !o.OverpaidOpen || o.Totals.Total != 38000 {
		t.Fatalf("SB-S2 closed: %s %s %s kept %d over %d owed %d open %v total %d; hand-worked kept 200.00, 180.00 to give back",
			o.AcceptanceStatus, o.PaymentStatus, o.PayType, o.FailKept, o.Overpaid, o.OverpaidOwed, o.OverpaidOpen, o.Totals.Total)
	}
	checked(t, "SB-S2 closed", o.ID)
	r1 := s.recon(t)
	if r1.Total != r0.Total+20000 || reconRow(r1, "online") != reconRow(r0, "online")+20000 || r1.Overpaid.In != r0.Overpaid.In+18000 ||
		r1.FailKept != r0.FailKept+20000 {
		t.Fatalf("SB-S2 closed: takings %d → %d, GCash %d → %d, overpaid %d → %d, kept %d → %d; hand-worked +200.00, +200.00, +180.00, +200.00",
			r0.Total, r1.Total, reconRow(r0, "online"), reconRow(r1, "online"), r0.Overpaid.In, r1.Overpaid.In, r0.FailKept, r1.FailKept)
	}
	if key, args := orderMessage(t, o.ID); key != "order.delivery_closed_kept" || args["kept"] != "₱200" || args["back"] != "₱180" {
		t.Fatalf("SB-S2 the customer is told %s %v; the store keeps ₱200.00, ₱180.00 back", key, args)
	}
	o, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{IdemKey: uniq("k")}, s.staff)
	noErr(t, err)
	if o.OverpaidOwed != 0 || o.OverpaidBack != 18000 {
		t.Fatalf("SB-S2 given back: owed %d back %d; hand-worked 0, 180.00", o.OverpaidOwed, o.OverpaidBack)
	}
	checked(t, "SB-S2 given back", o.ID)
	if r2 := s.recon(t); r2.Total != r1.Total || r2.Overpaid.Out != r0.Overpaid.Out+18000 {
		t.Fatalf("SB-S2 given back: takings %d → %d, out %d → %d; hand-worked the same, +180.00", r1.Total, r2.Total,
			r0.Overpaid.Out, r2.Overpaid.Out)
	}
	s.stockClean(t, "SB-S2")
}

// SB-S3 (rules SB3, SB4, W4; BALANCE_CHECK.md B-S63): 380.00 from the store
// balance, closed keeping 100.00: 280.00 back into the balance at once, the
// order paid 100.00 from it, 100.00 of takings in the balance row.
func TestBalanceSampleBS63_BalanceKeepsSome(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	cust, phone := s.withBalanceOf(t, 38000)
	books := storeBooks(t, s.branchID)
	r0 := s.recon(t)
	at := s.cbd()
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	o, err = a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	if o.Totals.Total != 38000 || o.CreditPaid != 38000 || o.Due != 0 || creditAt(t, cust, s.branchID) != 0 {
		t.Fatalf("SB-S3: %d from the balance %d due %d; 380.00 all of it", o.Totals.Total, o.CreditPaid, o.Due)
	}
	checked(t, "B-S63 paid from the balance", o.ID)
	o = s.failed(t, o, "address")
	quote, err := a.FailCloseQuote(ctx, nil, o.ID)
	noErr(t, err)
	if quote.Paid != 38000 || quote.Credit != 38000 || quote.Prepaid != 0 || quote.PayType != "credit" {
		t.Fatalf("SB-S3 the close dialog %+v; 380.00 from the balance", quote)
	}
	o, err = a.CloseFailed(ctx, o.ID, closeIn("address", 10000, i64(38000)), s.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || o.PaymentStatus != "paid" || o.PayType != "credit" || o.CreditPaid != 10000 ||
		o.FailKept != 10000 || o.Overpaid != 0 {
		t.Fatalf("SB-S3 closed: %s %s %s from the balance %d kept %d over %d; hand-worked paid from the balance 100.00",
			o.AcceptanceStatus, o.PaymentStatus, o.PayType, o.CreditPaid, o.FailKept, o.Overpaid)
	}
	if c := creditAt(t, cust, s.branchID); c != 28000 {
		t.Fatalf("SB-S3 the balance %d, hand-worked 280.00 back", c)
	}
	checked(t, "B-S63 closed", o.ID)
	books["store_sales"] += 10000
	wantBooks(t, "B-S63 closed", storeBooks(t, s.branchID), books)
	var spent, back int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'spend'), 0),
			COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'return'), 0)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id = $1 AND w.kind = 'store_credit'`, o.ID).Scan(&spent, &back))
	if spent != -38000 || back != 28000 {
		t.Fatalf("B-S63 the order's vouchers: spend %d, return %d; hand-worked −380.00, +280.00", spent, back)
	}
	r1 := s.recon(t)
	if r1.Total != r0.Total+10000 || reconRow(r1, "store_credit") != reconRow(r0, "store_credit")+10000 || r1.FailKept != r0.FailKept+10000 {
		t.Fatalf("SB-S3 closed: takings %d → %d, balance row %d → %d, kept %d → %d; hand-worked +100.00 each", r0.Total, r1.Total,
			reconRow(r0, "store_credit"), reconRow(r1, "store_credit"), r0.FailKept, r1.FailKept)
	}
	if key, args := orderMessage(t, o.ID); key != "order.delivery_closed_kept" || args["kept"] != "₱100" || args["back"] != "₱280" {
		t.Fatalf("SB-S3 the customer is told %s %v", key, args)
	}
	if !pushQueued(t, cust, "delivery_closed_kept") {
		t.Fatal("SB-S3 the customer's phone is not told")
	}
	walletClean(t)
	s.stockClean(t, "SB-S3")
}

// SB-S4 (rules SB3, P4, P6): 280.00 paid by GCash (Q 231.00 + 49.00), R
// 100.00 added and paid from the balance: 380.00. Closed keeping 200.00: out
// of what was paid in advance first, so the balance gets all its 100.00
// back and 80.00 is to give back; 200.00 of takings in the GCash row.
func TestPricingSampleSBS4_BalanceAndPrepaid(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	cust, phone := s.withBalanceOf(t, 10000)
	r0 := s.recon(t)
	at := s.cbd()
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{Member: app.MemberInput{Phone: phone,
		Source: "wechat", AddressLine: "1 Ayala Ave", Lat: &at[0], Lng: &at[1], PinSource: "staff"}, ServiceType: "delivery",
		Accept: true, Items: []app.StaffLine{{ItemID: s.q, Qty: 1}}, Pay: &app.PayInput{Type: "online", ChannelID: s.gcash}})
	noErr(t, err)
	o := out.Order
	if o.Totals.Total != 28000 || o.PaymentStatus != "paid" {
		t.Fatalf("SB-S4: %d %s; 231.00 + 49.00 = 280.00 paid by GCash", o.Totals.Total, o.PaymentStatus)
	}
	add, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.r, Qty: 1}}}, s.staff)
	noErr(t, err)
	o = add.Order
	sp, err := a.RequestCreditCode(ctx, o.ID, "", "spend", s.staff)
	noErr(t, err)
	o, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, "", s.staff)
	noErr(t, err)
	if o.Totals.Total != 38000 || o.CreditPaid != 10000 || o.PaymentStatus != "paid" || *o.AmountReceived != 28000 {
		t.Fatalf("SB-S4: %d from the balance %d %s received %d; hand-worked 380.00, 100.00, paid, 280.00", o.Totals.Total,
			o.CreditPaid, o.PaymentStatus, *o.AmountReceived)
	}
	checked(t, "SB-S4 paid", o.ID)
	o = s.failed(t, o, "unreachable")
	quote, err := a.FailCloseQuote(ctx, nil, o.ID)
	noErr(t, err)
	if quote.Paid != 38000 || quote.Prepaid != 28000 || quote.Credit != 10000 || quote.PayType != "online" {
		t.Fatalf("SB-S4 the close dialog %+v; 280.00 + 100.00", quote)
	}
	o, err = a.CloseFailed(ctx, o.ID, closeIn("unreachable", 20000, i64(38000)), s.staff)
	noErr(t, err)
	if o.CreditPaid != 0 || o.FailKept != 20000 || o.Overpaid != 8000 || o.PaymentStatus != "paid" || o.PayType != "online" {
		t.Fatalf("SB-S4 closed: from the balance %d kept %d over %d %s %s; hand-worked 0, 200.00, 80.00", o.CreditPaid, o.FailKept,
			o.Overpaid, o.PaymentStatus, o.PayType)
	}
	if c := creditAt(t, cust, s.branchID); c != 10000 {
		t.Fatalf("SB-S4 the balance %d, hand-worked 100.00 all back", c)
	}
	checked(t, "SB-S4 closed", o.ID)
	r1 := s.recon(t)
	if r1.Total != r0.Total+20000 || reconRow(r1, "online") != reconRow(r0, "online")+20000 || r1.Overpaid.In != r0.Overpaid.In+8000 ||
		reconRow(r1, "store_credit") != reconRow(r0, "store_credit") {
		t.Fatalf("SB-S4 closed: takings %d → %d, GCash %d → %d, overpaid %d → %d, balance row %d → %d; hand-worked +200.00, +200.00, +80.00, the same",
			r0.Total, r1.Total, reconRow(r0, "online"), reconRow(r1, "online"), r0.Overpaid.In, r1.Overpaid.In,
			reconRow(r0, "store_credit"), reconRow(r1, "store_credit"))
	}
	walletClean(t)
}

// SB-S5 (rules SB3, SB5, P6): the store's fault (the vehicle), 380.00 paid
// by GCash: nothing may be kept, all 380.00 to give back, no takings; the
// stock still goes out as 送失败损耗 (the store's fault).
func TestPricingSampleSBS5_StoreFault(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	r0 := s.recon(t)
	o := told(t, s.staffOrder(t, s.cbd(), s.gcash, app.StaffLine{ItemID: s.tea, Qty: 2}))
	o = s.failed(t, o, "vehicle")
	if o.FailFault != "store" {
		t.Fatalf("SB-S5 the vehicle: %q, the store's fault", o.FailFault)
	}
	_, err := a.CloseFailed(ctx, o.ID, closeIn("vehicle", 10000, i64(38000)), s.staff)
	wantCode(t, err, "KEPT_STORE_FAULT")
	o, err = a.CloseFailed(ctx, o.ID, closeIn("vehicle", 0, i64(38000)), s.staff)
	noErr(t, err)
	if o.FailFault != "store" || o.FailKept != 0 || o.Overpaid != 38000 || o.CloseReason != "fail_vehicle" {
		t.Fatalf("SB-S5 closed: %q kept %d over %d %q; hand-worked 380.00 to give back", o.FailFault, o.FailKept, o.Overpaid, o.CloseReason)
	}
	checked(t, "SB-S5 closed", o.ID)
	r1 := s.recon(t)
	if r1.Total != r0.Total || r1.Overpaid.In != r0.Overpaid.In+38000 || r1.FailKept != r0.FailKept {
		t.Fatalf("SB-S5 closed: takings %d → %d, overpaid %d → %d; hand-worked the same, +380.00", r0.Total, r1.Total,
			r0.Overpaid.In, r1.Overpaid.In)
	}
	if _, amt := stockOf(t, o.ID, "fail_waste"); amt != -6000 {
		t.Fatalf("SB-S5 送失败损耗 %d, hand-worked 60.00", -amt)
	}
	if key, args := orderMessage(t, o.ID); key != "order.delivery_closed_back" || args["back"] != "₱380" {
		t.Fatalf("SB-S5 the customer is told %s %v", key, args)
	}
	rep, err := a.WasteReport(ctx, nil, s.branchID, time.Now())
	noErr(t, err)
	for _, x := range rep.Reasons {
		if x.Reason.Code == "fail_store" && (x.N != 1 || *x.Amount != 6000) {
			t.Fatalf("SB-S5 the waste report: %+v", x)
		}
	}
	s.stockClean(t, "SB-S5")
}

// The close's edges: why and whose fault must be said; a delivery not
// failed cannot be closed this way; keeping all of it; the fault the staff
// pick over the reason's.
func TestDeliveryCloseEdges(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	o := told(t, s.staffOrder(t, s.cbd(), s.gcash, app.StaffLine{ItemID: s.tea, Qty: 2}))
	_, err := a.CloseFailed(ctx, o.ID, closeIn("unreachable", 0, nil), s.staff)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.FailCloseQuote(ctx, nil, o.ID)
	wantCode(t, err, "INVALID_STATE")
	o = s.failed(t, o, "other")
	if o.FailFault != "" {
		t.Fatalf("other: %q, nobody's yet", o.FailFault)
	}
	for _, in := range []app.CloseFailInput{{}, {Code: "lost"}, {Code: "other", Fault: "customer"}, {Code: "other", Reason: "x"},
		{Code: "late", Fault: "rider"}} {
		_, err = a.CloseFailed(ctx, o.ID, in, s.staff)
		wantCode(t, err, "VALIDATION")
	}
	// 顾客不要了 is the customer's; the staff may say it was the store's
	o, err = a.CloseFailed(ctx, o.ID, app.CloseFailInput{Code: "other", Reason: "顾客改主意", Fault: "customer", Kept: 38000,
		ExpectPaid: i64(38000)}, s.staff)
	noErr(t, err)
	if o.CloseReason != "顾客改主意" || o.FailKept != 38000 || o.Overpaid != 0 {
		t.Fatalf("kept all: %q kept %d over %d", o.CloseReason, o.FailKept, o.Overpaid)
	}
	checked(t, "kept all", o.ID)
	if key, args := orderMessage(t, o.ID); key != "order.delivery_closed_all" || args["kept"] != "₱380" {
		t.Fatalf("kept all: the customer is told %s %v", key, args)
	}
	_, err = a.CloseFailed(ctx, o.ID, closeIn("unreachable", 0, nil), s.staff)
	wantCode(t, err, "INVALID_STATE")

	o2 := s.failed(t, told(t, cashOrder(t, s.gzShop, 0, app.StaffLine{ItemID: s.tea, Qty: 1})), "vehicle")
	o2, err = a.CloseFailed(ctx, o2.ID, app.CloseFailInput{Code: "gone", Fault: "store"}, s.staff)
	noErr(t, err)
	if o2.FailFault != "store" || o2.CloseReason != "fail_gone" {
		t.Fatalf("the staff's fault over the reason's: %q %q", o2.FailFault, o2.CloseReason)
	}
	checked(t, "the store's fault picked", o2.ID)
	if key, _ := orderMessage(t, o2.ID); key != "order.delivery_closed" {
		t.Fatalf("nothing paid: the customer is told %s", key)
	}
	s.stockClean(t, "edges")
}
