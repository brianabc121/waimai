package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 付款时优先用余额第二批（docs/BALANCE_FIRST_DESIGN.md §4.5、§4.6、§8；
// docs/BALANCE_CHECK.md B-S64, rule W55): the staff see a customer's store
// balance and pay an order from it with the code texted to the customer.
// Every number here was worked out by hand in BALANCE_CHECK.md §4; never
// copy one from the program's output.

// otherCode is a six-digit code that is not code.
func otherCode(code string) string {
	if code == "000000" {
		return "111111"
	}
	return "000000"
}

// B-S64: the delivery desk texts the customer a code before the order
// exists, and the order is placed and paid from the balance at once; the
// balance does not cover it, the rider collects the rest. No tax, service
// charge or packaging fee; delivery 69.00.
//
//	the customer holds refund balance 30.00, principal 200.00, bonus 40.00:
//	  270.00 (cash 230.00 · bonus 40.00)
//	饭 281.00 + 汤 65.50 + delivery 69.00 = 415.50
//	the refund balance first: min(415.50, 30.00) = 30.00; stored value
//	  min(385.50, 240.00) = 240.00: bonus ⌊24000 × 4000 ÷ 24000⌋ = 40.00,
//	  principal 240.00 − 40.00 = 200.00
//	paid 270.00, the rider collects 415.50 − 270.00 = 145.50; the customer
//	  pays with 200.00, change 54.50
//	the 汤 taken off before the rider leaves: 281.00 + 69.00 = 350.00; the
//	  balance's 270.00 ≤ 350.00 stays, the cash shrinks: the rider collects
//	  350.00 − 270.00 = 80.00
//
// The books: refund −30.00, sales 30.00, top-up −200.00, bonus fund −40.00,
// stored sales 240.00; the customer holds 0. The customer is told once.
func TestBalanceSampleDeskCodeBeforeOrder(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	rice := s.goods(t, "饭", 28100)
	soup := s.goods(t, "汤", 6550)

	// a refund balance of 30.00, then a top-up of 200.00 + 40.00
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: rice, Qty: 1}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "饭").ID, 1), Reason: "x",
		ToCredit: true, Consent: "in_person", Amount: i64(3000)}, s.owner)
	noErr(t, err)
	checked(t, "B-S64 refund balance", o.ID)
	s.topupByCode(t, cust, s.big)

	// the desk looks the number up (Q2)
	bal, err := a.DeskBalance(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	if bal.Balance != 27000 || bal.Bonus != 4000 || bal.Chain != nil {
		t.Fatalf("the desk sees %+v, hand-worked 270.00 (bonus 40.00)", bal)
	}
	var looks int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE branch_id=$1 AND action='wallet.balance_viewed'`,
		s.branchID).Scan(&looks))
	if looks != 1 {
		t.Fatalf("%d looks in the audit log, want 1", looks)
	}
	sent, err := a.RequestDeskCreditCode(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	if sent.Balance != 27000 || sent.Bonus != 4000 || sent.DevCode == "" {
		t.Fatalf("the code shows %+v, hand-worked 270.00 (bonus 40.00)", sent)
	}

	in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Main St"},
		ServiceType: "delivery", ZoneID: &s.zoneID, Accept: true,
		Items:         []app.StaffLine{{ItemID: rice, Qty: 1}, {ItemID: soup, Qty: 1}},
		ExpectedTotal: i64(41550), CashTender: i64(20000), CreditExpected: i64(27000)}
	orders := func() int {
		t.Helper()
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM orders WHERE branch_id=$1`, s.branchID).Scan(&n))
		return n
	}
	before := orders()
	// a wrong code places nothing and takes nothing
	in.Credit = &app.CreditVerify{ID: sent.ID, Code: otherCode(sent.DevCode)}
	_, err = a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	wantCode(t, err, "OTP_INVALID")
	// what the staff saw it would pay is not so any more
	in.Credit.Code, in.CreditExpected = sent.DevCode, i64(26000)
	_, err = a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	wantCode(t, err, "CREDIT_CHANGED")
	// the rest is paid at the door, not online
	gcash := payPH(t, s.store)
	in.CreditExpected, in.Pay = i64(27000), &app.PayInput{Type: "online", ChannelID: gcash}
	_, err = a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	wantCode(t, err, "VALIDATION")
	in.Pay = nil
	if orders() != before || storedAt(t, cust, s.branchID).Credit != 3000 {
		t.Fatalf("a refused order was placed or paid")
	}

	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	o, err = a.GetOrder(ctx, out.Order.ID)
	noErr(t, err)
	paidFrom(t, "B-S64 placed", o, 41550, 27000, 20000, 4000)
	if o.Due != 14550 || o.CashTender == nil || *o.CashTender-o.Due != 5450 || o.CreditWanted != 0 {
		t.Fatalf("the rider collects %d with %v, wanted %d; hand-worked 145.50 with 200.00, change 54.50", o.Due, o.CashTender,
			o.CreditWanted)
	}
	if b := storedAt(t, cust, s.branchID); b.Credit != 0 || b.Principal != 0 || b.Bonus != 0 {
		t.Fatalf("the customer holds %+v, hand-worked nothing", b)
	}
	// the code is used: it pays nothing again
	_, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sent.ID, Code: sent.DevCode}, "", s.staff)
	wantCode(t, err, "OTP_INVALID")

	// the 汤 taken off before the rider leaves
	_, err = a.VoidLine(ctx, itemByName(o, "汤").ID, app.VoidInput{ReasonKind: "customer", Reason: "不要了"}, s.staff, true)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	paidFrom(t, "B-S64 汤 taken off", o, 35000, 27000, 20000, 4000)
	if o.Due != 8000 {
		t.Fatalf("the rider collects %d, hand-worked 80.00", o.Due)
	}

	o = readyPack(t, o, s.staff)
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 8000)
	noErr(t, err)
	if o.PaymentStatus != "paid" {
		t.Fatalf("delivered %s", o.PaymentStatus)
	}
	paidFrom(t, "B-S64 delivered", o, 35000, 27000, 20000, 4000)
	if c := cashOf(t, s.branchID, o.ID); c == nil || c.AmountDue != 8000 || c.AmountCollected != 8000 {
		t.Fatalf("cash at the door %+v, hand-worked 80.00", c)
	}

	msgs, _, err := a.MyMessages(ctx, cust, 0)
	noErr(t, err)
	var spent []app.Message
	for _, m := range msgs {
		if m.Key == "store_credit_spent" {
			spent = append(spent, m)
		}
	}
	if len(spent) != 1 || spent[0].Args["amount"] != "₱270" || spent[0].Args["left"] != "₱0" {
		t.Fatalf("the customer was told %+v", spent)
	}
	wantBooks(t, "B-S64", storeBooks(t, s.branchID), map[string]int64{"store_refund": -3000, "store_sales": 3000,
		"store_topup": -20000, "store_bonus": -4000, "store_stored_sales": 24000})
	walletClean(t)
}

// 余额待确认: the desk places the order before the customer reads out the
// code; the order's page takes the same code later. 饭 281.00 for pickup,
// the customer holds 200.00 + 40.00: it pays 240.00 (bonus
// ⌊24000 × 4000 ÷ 24000⌋ = 40.00), 41.00 at the counter.
func TestBalanceFirstDeskCreditLater(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	rice := s.goods(t, "饭", 28100)
	s.topupByCode(t, cust, s.big)
	sent, err := a.RequestDeskCreditCode(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat"}, ServiceType: "pickup", Accept: true,
		Items: []app.StaffLine{{ItemID: rice, Qty: 1}}, Credit: &app.CreditVerify{ID: sent.ID}, CreditLater: true}
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	o := out.Order
	if o.CreditWanted != 24000 || o.CreditVerifyID != sent.ID || o.CreditPaid != 0 || journals(t, o.ID) != 0 {
		t.Fatalf("placed: wanted %d with code %d, paid %d; hand-worked 240.00 wanted, nothing paid", o.CreditWanted,
			o.CreditVerifyID, o.CreditPaid)
	}
	checked(t, "placed, the balance to come", o.ID)
	// no code yet: placed with nothing wanted from a number with no balance
	_, otherPhone := customer(t)
	_, err = a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup", CreditLater: true,
		Member: app.MemberInput{Phone: otherPhone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: rice, Qty: 1}}})
	wantCode(t, err, "CREDIT_NONE")

	// the customer reads out the code: the order's page takes it, none sent again
	o, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sent.ID, Code: sent.DevCode}, uniq("k"), s.staff)
	noErr(t, err)
	paidFrom(t, "the code read out", o, 28100, 24000, 20000, 4000)
	if o.CreditWanted != 0 || o.Due != 4100 {
		t.Fatalf("still wanted %d, due %d; hand-worked 0, 41.00", o.CreditWanted, o.Due)
	}
	o = finishPickup(t, o, s.staff)
	paidFrom(t, "picked up", o, 28100, 24000, 20000, 4000)
	walletClean(t)
}

// A desk code lasts five minutes and is the store's only.
func TestBalanceFirstDeskCodeExpires(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	rice := s.goods(t, "饭", 28100)
	s.topupByCode(t, cust, s.big)
	sent, err := a.RequestDeskCreditCode(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	// another store has nothing of this customer's: no code
	s2 := tierStore(t, 20000, 4000)
	_, err = a.RequestDeskCreditCode(ctx, s2.branchID, phone, s2.staff)
	wantCode(t, err, "CREDIT_NONE")
	// nor does this store's code pay an order of another store
	out, err := a.PlaceStaffOrder(ctx, s2.branchID, s2.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
		Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: s2.goods(t, "饭", 28100), Qty: 1}}})
	noErr(t, err)
	_, err = a.SpendCreditByCode(ctx, out.Order.ID, app.CreditVerify{ID: sent.ID, Code: sent.DevCode}, "", s2.staff)
	wantCode(t, err, "OTP_INVALID")
	_, err = a.DB.Exec(ctx, `UPDATE wallet_verifications SET expires_at = now() - interval '1 second' WHERE id=$1`, sent.ID)
	noErr(t, err)
	_, err = a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
		Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: rice, Qty: 1}},
		Credit: &app.CreditVerify{ID: sent.ID, Code: sent.DevCode}})
	wantCode(t, err, "OTP_INVALID")
	if b := storedAt(t, cust, s.branchID); b.Principal != 20000 || b.Bonus != 4000 {
		t.Fatalf("the customer holds %+v, hand-worked 200.00 + 40.00", b)
	}
	walletClean(t)
}

// W55 catches a balance the staff spent without the customer's code.
func TestBalanceFirstDeskCheckCatchesTampering(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	_, otherPhone := customer(t)
	rice := s.goods(t, "饭", 28100)
	s.topupByCode(t, cust, s.big)
	sent, err := a.RequestDeskCreditCode(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
		Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: rice, Qty: 1}},
		Credit: &app.CreditVerify{ID: sent.ID, Code: sent.DevCode}})
	noErr(t, err)
	id := out.Order.ID
	checked(t, "paid with the code", id)
	expect := func(step string) {
		t.Helper()
		bad, err := a.CheckOrderMoney(ctx, id)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), "W55 ") {
			t.Fatalf("%s: want W55 in %v", step, bad)
		}
	}
	tamper(t, `UPDATE wallet_verifications SET consumed_at = consumed_at - interval '10 minutes' WHERE id=$1`, sent.ID)
	expect("a code used long before")
	tamper(t, `UPDATE wallet_verifications SET consumed_at = consumed_at + interval '10 minutes', phone=$2 WHERE id=$1`,
		sent.ID, otherPhone)
	expect("another number's code")
	tamper(t, `UPDATE wallet_verifications SET phone=$2, order_id=NULL WHERE id=$1`, sent.ID, phone)
	expect("a code of no order")
	tamper(t, `UPDATE wallet_verifications SET order_id=$2 WHERE id=$1`, sent.ID, id)
	checked(t, "put back", id)
	walletClean(t)
}
