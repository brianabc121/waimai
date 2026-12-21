package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 付款时优先用余额第三批（docs/BALANCE_FIRST_DESIGN.md §4.7, Q7, Q8;
// docs/BALANCE_CHECK.md B-S66, B-S68, rules W55, W56): the customer says
// yes to the staff using their balance with a pay code on their phone, or
// once and for all up to a cap an order. Every number here was worked out by
// hand in BALANCE_CHECK.md §4; never copy one from the program's output.

// B-S66: the customer lets the store take up to 1,000.00 an order without
// a code; the delivery desk places an order of 1,280.00, the standing yes
// pays 1,000.00 of it and a texted code the rest. No tax, service charge or
// packaging fee; delivery 69.00.
//
//	the customer holds principal 1,500.00, bonus 300.00
//	套餐 1,211.00 + delivery 69.00 = 1,280.00
//	the standing yes: min(1,280.00, 1,000.00) = 1,000.00: bonus
//	  ⌊100000 × 30000 ÷ 180000⌋ = ⌊16666.67⌋ = 166.66, principal 833.34;
//	  left 666.66 + 133.34; the rider would collect 280.00
//	the code for the rest, 280.00: bonus ⌊28000 × 13334 ÷ 80000⌋ =
//	  ⌊4666.9⌋ = 46.66, principal 233.34
//	paid 1,280.00 = principal 1,066.68 + bonus 213.32; the rider collects 0;
//	  the customer holds 433.32 + 86.68 = 520.00
//
// The customer is told twice. Then they take the yes back: the next order
// asked to use it is placed with the balance to come and takes nothing (B-S68).
func TestBalanceSampleAutoSpend(t *testing.T) {
	s := tierStore(t, 150000, 30000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	meal := s.goods(t, "套餐", 121100)
	s.topupByCode(t, cust, s.big)

	// only up to what the store allows (2,000.00 unless the owner says so)
	_, err := a.SetMyAutoSpend(ctx, cust, s.branchID, true, 250000)
	wantCode(t, err, "AUTO_OVER_MAX")
	on, err := a.SetMyAutoSpend(ctx, cust, s.branchID, true, 100000)
	noErr(t, err)
	if !on.On || on.Cap != 100000 || on.StoreMax != 200000 || on.Plain != 100000 {
		t.Fatalf("the standing yes is %+v", on)
	}
	bal, err := a.DeskBalance(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	if bal.Balance != 180000 || bal.Bonus != 30000 || bal.AutoCap != 100000 {
		t.Fatalf("the desk sees %+v, hand-worked 1,800.00 (bonus 300.00), up to 1,000.00 without a code", bal)
	}

	in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Main St"},
		ServiceType: "delivery", ZoneID: &s.zoneID, Accept: true, Items: []app.StaffLine{{ItemID: meal, Qty: 1}},
		ExpectedTotal: i64(128000), Credit: &app.CreditVerify{Auto: true}, CreditExpected: i64(128000)}
	// the staff thought it would pay all of it: it pays the cap
	_, err = a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	wantCode(t, err, "CREDIT_CHANGED")
	in.CreditExpected = i64(100000)
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	o := out.Order
	paidFrom(t, "B-S66 the standing yes", o, 128000, 100000, 83334, 16666)
	if o.Due != 28000 || out.CreditNote != "" {
		t.Fatalf("the rider collects %d (%q), hand-worked 280.00", o.Due, out.CreditNote)
	}
	if b := storedAt(t, cust, s.branchID); b.Principal != 66666 || b.Bonus != 13334 {
		t.Fatalf("the customer holds %+v, hand-worked 666.66 + 133.34", b)
	}
	// the order took all the yes lets it
	_, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{Auto: true}, uniq("k"), s.staff)
	wantCode(t, err, "CREDIT_AUTO_USED")

	// the customer reads out a code for the rest
	sent, err := a.RequestCreditCode(ctx, o.ID, phone, "spend", s.staff)
	noErr(t, err)
	o, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sent.ID, Code: sent.DevCode}, uniq("k"), s.staff)
	noErr(t, err)
	paidFrom(t, "B-S66 the code for the rest", o, 128000, 128000, 106668, 21332)
	if o.Due != 0 {
		t.Fatalf("the rider collects %d, hand-worked 0", o.Due)
	}
	if b := storedAt(t, cust, s.branchID); b.Principal != 43332 || b.Bonus != 8668 {
		t.Fatalf("the customer holds %+v, hand-worked 433.32 + 86.68", b)
	}
	msgs, _, err := a.MyMessages(ctx, cust, 0)
	noErr(t, err)
	var told []string
	for _, m := range msgs {
		if m.Key == "store_credit_spent" {
			told = append(told, m.Args["amount"]+" "+m.Args["left"])
		}
	}
	if strings.Join(told, ", ") != "₱280 ₱520, ₱1000 ₱800" {
		t.Fatalf("the customer was told %v", told)
	}
	mine, err := a.MyAutoSpend(ctx, cust, s.branchID)
	noErr(t, err)
	if len(mine.Uses) != 1 || mine.Uses[0].Amount != 100000 || mine.Uses[0].OrderNo != o.PublicNo {
		t.Fatalf("the customer sees the uses %+v", mine.Uses)
	}

	// B-S68: the customer takes the yes back; the next order is placed with
	// the balance to come, and takes nothing
	off, err := a.SetMyAutoSpend(ctx, cust, s.branchID, false, 0)
	noErr(t, err)
	if off.On {
		t.Fatalf("still on: %+v", off)
	}
	in.CreditExpected, in.ExpectedTotal = nil, i64(128000)
	out, err = a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
	noErr(t, err)
	if out.CreditNote != "CREDIT_NO_CONSENT" || out.Order.CreditPaid != 0 || out.Order.CreditWanted != 52000 ||
		journals(t, out.Order.ID) != 0 {
		t.Fatalf("after the yes was taken back: %q, paid %d, wanted %d; hand-worked nothing paid, 520.00 to come",
			out.CreditNote, out.Order.CreditPaid, out.Order.CreditWanted)
	}
	checked(t, "B-S68 the yes taken back", out.Order.ID)
	wantBooks(t, "B-S66", storeBooks(t, s.branchID), map[string]int64{"store_topup": -150000, "store_bonus": -30000,
		"store_stored_sales": 128000})
	walletClean(t)
}

// The balance pay code (Q7): six digits, a minute, one use; five wrong
// tries lock the customer's codes for ten minutes. 饭 281.00 for pickup, the
// customer holds 200.00 + 40.00: the code pays 240.00 (bonus
// ⌊24000 × 4000 ÷ 24000⌋ = 40.00), 41.00 at the counter.
func TestBalanceFirstPayCode(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	rice := s.goods(t, "饭", 28100)
	s.topupByCode(t, cust, s.big)
	order := func(v app.CreditVerify) (*app.StaffOrder, error) {
		return a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup", Accept: true,
			Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: rice, Qty: 1}}, Credit: &v})
	}
	_, err := order(app.CreditVerify{PayCode: "12345"})
	wantCode(t, err, "VALIDATION")
	pc, err := a.MyPayCode(ctx, cust, s.branchID)
	noErr(t, err)
	if len(pc.Code) != 6 || pc.Seconds != 60 {
		t.Fatalf("the pay code %+v", pc)
	}
	_, err = order(app.CreditVerify{PayCode: otherCode(pc.Code)})
	wantCode(t, err, "OTP_INVALID")
	// another store's order does not take it
	s2 := tierStore(t, 20000, 4000)
	_, err = a.PlaceStaffOrder(ctx, s2.branchID, s2.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
		Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: s2.goods(t, "饭", 28100), Qty: 1}},
		Credit: &app.CreditVerify{PayCode: pc.Code}})
	wantCode(t, err, "OTP_INVALID")

	out, err := order(app.CreditVerify{PayCode: pc.Code})
	noErr(t, err)
	paidFrom(t, "the pay code", out.Order, 28100, 24000, 20000, 4000)
	if out.Order.Due != 4100 {
		t.Fatalf("due %d, hand-worked 41.00", out.Order.Due)
	}
	// used: it pays nothing again
	_, err = order(app.CreditVerify{PayCode: pc.Code})
	wantCode(t, err, "OTP_INVALID")
	// nothing left: no code
	_, err = a.MyPayCode(ctx, cust, s.branchID)
	wantCode(t, err, "CREDIT_NONE")

	// another customer: an old code stops when a new one is shown, an
	// expired one pays nothing, five wrong tries lock their codes
	cust2, phone2 := customer(t)
	s.topupByCode(t, cust2, s.big)
	phone = phone2
	first, err := a.MyPayCode(ctx, cust2, s.branchID)
	noErr(t, err)
	pc, err = a.MyPayCode(ctx, cust2, s.branchID)
	noErr(t, err)
	wrong := 0 // wrong tries of this customer's codes
	if first.Code != pc.Code {
		_, err = order(app.CreditVerify{PayCode: first.Code})
		wantCode(t, err, "OTP_INVALID")
		wrong++
	}
	// an expired code is not tried at all
	tamper(t, `UPDATE wallet_pay_codes SET expires_at = now() - interval '1 second' WHERE customer_id=$1`, cust2)
	_, err = order(app.CreditVerify{PayCode: pc.Code})
	wantCode(t, err, "OTP_INVALID")
	pc, err = a.MyPayCode(ctx, cust2, s.branchID)
	noErr(t, err)
	for ; wrong < 5; wrong++ {
		_, err = order(app.CreditVerify{PayCode: otherCode(pc.Code)})
		wantCode(t, err, "OTP_INVALID")
	}
	_, err = order(app.CreditVerify{PayCode: pc.Code})
	wantCode(t, err, "PAY_CODE_LOCKED")
	_, err = a.MyPayCode(ctx, cust2, s.branchID)
	wantCode(t, err, "PAY_CODE_LOCKED")
	if b := storedAt(t, cust2, s.branchID); b.Principal != 20000 || b.Bonus != 4000 {
		t.Fatalf("the customer holds %+v, hand-worked 200.00 + 40.00", b)
	}
	walletClean(t)
}

// The standing yes: the store's highest, a cap the order keeps, the staff
// close it on the customer's word but cannot open it.
func TestBalanceFirstAutoSpendLimits(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	rice := s.goods(t, "饭", 28100)
	s.topupByCode(t, cust, s.big)
	_, err := a.SetMyAutoSpend(ctx, cust, s.branchID, true, 15000)
	noErr(t, err)
	// the owner lowers the store's highest to 100.00: the order is under 100.00
	noErr(t, a.SaveCreditLimits(ctx, s.branchID, app.CreditLimits{ApproveOver: 1000000, DailyLimit: 1000000, AutoMax: i64(10000)}, s.owner))
	place := func() *app.StaffOrder {
		t.Helper()
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup", Accept: true,
			Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: rice, Qty: 1}},
			Credit: &app.CreditVerify{Auto: true}})
		noErr(t, err)
		return out
	}
	// 100.00: bonus ⌊10000 × 4000 ÷ 24000⌋ = ⌊1666.7⌋ = 16.66, principal 83.34
	out := place()
	paidFrom(t, "under the store's highest", out.Order, 28100, 10000, 8334, 1666)
	// the store takes no standing yes: placed, the balance to come
	noErr(t, a.SaveCreditLimits(ctx, s.branchID, app.CreditLimits{ApproveOver: 1000000, DailyLimit: 1000000, AutoMax: i64(0)}, s.owner))
	out = place()
	if out.CreditNote != "CREDIT_NO_CONSENT" || out.Order.CreditPaid != 0 {
		t.Fatalf("a store with no standing yes took %d (%q)", out.Order.CreditPaid, out.CreditNote)
	}
	_, err = a.SetMyAutoSpend(ctx, cust, s.branchID, true, 15000)
	wantCode(t, err, "AUTO_OFF_AT_STORE")
	// the limits saved without the highest leave it as it is
	noErr(t, a.SaveCreditLimits(ctx, s.branchID, app.CreditLimits{ApproveOver: 1000000, DailyLimit: 1000000, AutoMax: i64(200000)}, s.owner))
	noErr(t, a.SaveCreditLimits(ctx, s.branchID, app.CreditLimits{ApproveOver: 1000000, DailyLimit: 1000000}, s.owner))
	// the staff close it on the customer's word
	noErr(t, a.CloseAutoSpend(ctx, s.branchID, phone, s.staff))
	mine, err := a.MyAutoSpend(ctx, cust, s.branchID)
	noErr(t, err)
	if mine.On || mine.StoreMax != 200000 {
		t.Fatalf("after the staff closed it: %+v", mine)
	}
	bal, err := a.DeskBalance(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	if bal.AutoCap != 0 {
		t.Fatalf("the desk still sees a standing yes of %d", bal.AutoCap)
	}
	walletClean(t)
}

// W55 and W56 catch a pay code or a standing yes changed after the fact.
func TestBalanceFirstConsentChecksCatchTampering(t *testing.T) {
	s := tierStore(t, 20000, 4000)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	rice := s.goods(t, "饭", 28100)
	s.topupByCode(t, cust, s.big)
	s.topupByCode(t, cust, s.big)
	_, err := a.SetMyAutoSpend(ctx, cust, s.branchID, true, 10000)
	noErr(t, err)
	place := func(v app.CreditVerify) int64 {
		t.Helper()
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
			Member: app.MemberInput{Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: rice, Qty: 1}}, Credit: &v})
		noErr(t, err)
		checked(t, "placed", out.Order.ID)
		return out.Order.ID
	}
	expect := func(id int64, rule, step string) {
		t.Helper()
		bad, err := a.CheckOrderMoney(ctx, id)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), rule+" ") {
			t.Fatalf("%s: want %s in %v", step, rule, bad)
		}
	}
	auto := place(app.CreditVerify{Auto: true})
	var use int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM wallet_auto_uses WHERE order_id=$1`, auto).Scan(&use))
	tamper(t, `UPDATE wallet_auto_uses SET cap = 5000 WHERE id=$1`, use)
	expect(auto, "W56", "over the cap")
	tamper(t, `UPDATE wallet_auto_uses SET cap = 10000, created_at = created_at - interval '1 day' WHERE id=$1`, use)
	expect(auto, "W56", "before the yes was open")
	tamper(t, `UPDATE wallet_auto_uses SET created_at = created_at + interval '1 day' WHERE id=$1`, use)
	tamper(t, `UPDATE wallet_auto_uses SET amount = 9000 WHERE id=$1`, use)
	expect(auto, "W56", "not the books")
	tamper(t, `UPDATE wallet_auto_uses SET amount = 10000, message_id = (SELECT min(id) FROM customer_messages) WHERE id=$1`, use)
	expect(auto, "W56", "not told")
	var msg int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT max(id) FROM customer_messages WHERE customer_id=$1 AND msg_key='store_credit_spent'`, cust).Scan(&msg))
	tamper(t, `UPDATE wallet_auto_uses SET message_id = $2, order_id = (SELECT min(id) FROM orders) WHERE id=$1`, use, msg)
	expect(auto, "W55", "the yes moved to another order")
	tamper(t, `UPDATE wallet_auto_uses SET order_id = $2 WHERE id=$1`, use, auto)
	checked(t, "put back", auto)

	pc, err := a.MyPayCode(ctx, cust, s.branchID)
	noErr(t, err)
	paid := place(app.CreditVerify{PayCode: pc.Code})
	tamper(t, `UPDATE wallet_pay_codes SET consumed_at = consumed_at - interval '10 minutes' WHERE order_id=$1`, paid)
	expect(paid, "W55", "a pay code used long before")
	tamper(t, `UPDATE wallet_pay_codes SET consumed_at = consumed_at + interval '10 minutes' WHERE order_id=$1`, paid)
	checked(t, "put back", paid)
	walletClean(t)
}
