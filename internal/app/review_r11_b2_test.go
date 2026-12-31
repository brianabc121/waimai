package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 21f1e0c (R11), batch 2: balances. Each test is the case its finding
// gives, failing before the fix. Every number was worked out by hand in
// docs/BALANCE_CHECK.md §4; never copy one from the program's output.

// B-S71 (F02-3, F02-5): the table's panel says what the balance pays and
// that is what is taken; whose balance paid is known whoever they are.
//
//	the customer holds 1,000.00 + bonus 200.00; the bill is 2 × 500.00 = 1,000.00
//	the cashier chooses 9 折 (saved at checkout only): 900.00 to pay
//	"用余额付 ₱900.00": bonus ⌊90000 × 20000 ÷ 120000⌋ = 150.00, principal 750.00
//	  → the bill as saved 1,000.00, 900.00 of it paid; the customer 250.00 / 50.00
//	another customer's balance: refused (W58); a button still saying 900.00
//	  when 100.00 is to pay: CREDIT_CHANGED, nothing taken
//	checkout with the 9 折: 900.00, all of it from the balance; 250.00 / 50.00
//	a second bill of 200.00 at 9 折, by the row that names no amount: no more
//	  than the 180.00 the panel shows: bonus ⌊18000 × 5000 ÷ 30000⌋ = 30.00,
//	  principal 150.00; the customer 100.00 / 20.00
func TestBalanceSampleBS71_TableBalancePaysWhatThePanelSays(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	set := s.goods(t, "双人套餐", 50000)
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.big)
	other, phone2 := customer(t)
	s.topupByCode(t, other, s.first)
	tableID, _ := s.table(t, "06")
	bill, err := a.OpenTable(ctx, tableID, 2, nil, s.staff)
	noErr(t, err)
	sid := bill.SessionID
	bill, err = a.AddBatch(ctx, sid, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: set, Qty: 2}), s.staff)
	noErr(t, err)
	o := bill.Order
	paidFrom(t, "B-S71 the round", o, 100000, 0, 0, 0)

	adj := app.Adjust{PercentBP: 9000, Reason: "熟客"}
	pv, err := a.PreviewOrderAdjust(ctx, o.ID, adj)
	noErr(t, err)
	if pv.Total != 90000 || pv.StaffDiscount != 10000 {
		t.Fatalf("9 折 of 1,000.00: %d (−%d), hand-worked 900.00", pv.Total, pv.StaffDiscount)
	}
	db, err := a.DeskBalance(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	if db.Balance != 120000 || db.Bonus != 20000 || db.CustomerID != cust {
		t.Fatalf("the number looked up: %+v", db)
	}
	pay := func(c int64, number string, expect int64) (*app.Order, error) {
		t.Helper()
		pc, err := a.MyPayCode(ctx, c, s.branchID)
		noErr(t, err)
		return a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{PayCode: pc.Code, Phone: number, Expect: &expect}, uniq("k"), s.staff)
	}
	got, err := pay(cust, phone, 90000)
	noErr(t, err)
	paidFrom(t, "B-S71 the balance paid", got, 100000, 90000, 75000, 15000)
	holdsStored(t, "B-S71 the balance paid", cust, s.branchID, 25000, 5000)

	// whose balance paid: not a guest at the table, named all the same
	tg, err := a.TableCreditGuests(ctx, sid)
	noErr(t, err)
	if len(tg.Guests) != 0 || tg.Payer == nil || tg.Payer.CustomerID != cust || tg.Payer.Paid != 90000 ||
		!strings.Contains(tg.Payer.Phone, "•") || strings.Contains(tg.Payer.Phone, phone) {
		t.Fatalf("who paid: %+v %+v", tg.Guests, tg.Payer)
	}
	n := journals(t, o.ID)
	_, err = pay(other, phone2, 10000)
	wantCode(t, err, "CREDIT_OTHER_CUSTOMER")
	// the row still said 900.00: 100.00 is to pay, the customer holds 300.00
	_, err = pay(cust, phone, 90000)
	wantCode(t, err, "CREDIT_CHANGED")
	if c := details(t, err)["credit"]; c != int64(10000) {
		t.Fatalf("what the balance pays now: %v, hand-worked 100.00", c)
	}
	_, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{Auto: true, Phone: phone, Expect: new(int64)}, uniq("k"), s.staff)
	wantCode(t, err, "VALIDATION")
	if journals(t, o.ID) != n {
		t.Fatal("B-S71: a refused payment took something")
	}
	holdsStored(t, "B-S71 refused", cust, s.branchID, 25000, 5000)
	holdsStored(t, "B-S71 the other customer", other, s.branchID, 30000, 3000)

	total := int64(90000)
	bill, err = a.CloseTable(ctx, sid, app.CloseInput{ExpectedManifest: got.ManifestVersion, ExpectedTotal: &total, Adjust: &adj}, s.staff)
	noErr(t, err)
	if bill.Status != "closed" || bill.Order.PaymentStatus != "paid" || bill.Order.PayType != "credit" {
		t.Fatalf("closed: %s %s %q", bill.Status, bill.Order.PaymentStatus, bill.Order.PayType)
	}
	paidFrom(t, "B-S71 closed", bill.Order, 90000, 90000, 75000, 15000)
	holdsStored(t, "B-S71 closed", cust, s.branchID, 25000, 5000)

	// another table, by the row that names no amount (the balance is not
	// known until the customer's code is in): no more than the panel shows
	// is to pay. 200.00 at 9 折 is 180.00 of the 300.00 the customer holds:
	// bonus ⌊18000 × 5000 ÷ 30000⌋ = 30.00, principal 150.00; 100.00 / 20.00 left
	snack := s.goods(t, "小食拼盘", 20000)
	table2, _ := s.table(t, "07")
	bill, err = a.OpenTable(ctx, table2, 1, nil, s.staff)
	noErr(t, err)
	sid = bill.SessionID
	bill, err = a.AddBatch(ctx, sid, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: snack, Qty: 1}), s.staff)
	noErr(t, err)
	if pv, err = a.PreviewOrderAdjust(ctx, bill.Order.ID, adj); err != nil || pv.Total != 18000 {
		t.Fatalf("9 折 of 200.00: %+v %v, hand-worked 180.00", pv, err)
	}
	pc, err := a.MyPayCode(ctx, cust, s.branchID)
	noErr(t, err)
	_, err = a.SpendCreditByCode(ctx, bill.Order.ID, app.CreditVerify{PayCode: pc.Code, Phone: phone, Due: new(int64)}, uniq("k"), s.staff)
	wantCode(t, err, "VALIDATION")
	got, err = a.SpendCreditByCode(ctx, bill.Order.ID, app.CreditVerify{PayCode: pc.Code, Phone: phone, Due: &pv.Total}, uniq("k"), s.staff)
	noErr(t, err)
	paidFrom(t, "B-S71 no more than is to pay", got, 20000, 18000, 15000, 3000)
	holdsStored(t, "B-S71 no more than is to pay", cust, s.branchID, 10000, 2000)
	total = 18000
	bill, err = a.CloseTable(ctx, sid, app.CloseInput{ExpectedManifest: got.ManifestVersion, ExpectedTotal: &total, Adjust: &adj}, s.staff)
	noErr(t, err)
	if bill.Status != "closed" || bill.Order.PayType != "credit" {
		t.Fatalf("the second table closed: %s %q", bill.Status, bill.Order.PayType)
	}
	paidFrom(t, "B-S71 the second table closed", bill.Order, 18000, 18000, 15000, 3000)
	holdsStored(t, "B-S71 the second table closed", cust, s.branchID, 10000, 2000)
	walletClean(t)
}

// B02+B03+B04-3: a customer whose last balance paid a bill on a texted code
// closes their account; the bill is still one paid on the customer's word
// (W55). 330.00 = principal 300.00 + bonus 30.00, all of it.
func TestReviewR11W55AfterAccountClosed(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	meal := s.goods(t, "套餐", 33000)
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.first)
	tableID, _ := s.table(t, "03")
	bill, err := a.OpenTable(ctx, tableID, 1, nil, s.staff)
	noErr(t, err)
	sid := bill.SessionID
	bill, err = a.AddBatch(ctx, sid, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: meal, Qty: 1}), s.staff)
	noErr(t, err)
	sp, err := a.RequestCreditCode(ctx, bill.Order.ID, phone, "spend", s.staff)
	noErr(t, err)
	o, err := a.SpendCreditByCode(ctx, bill.Order.ID, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, uniq("k"), s.staff)
	noErr(t, err)
	paidFrom(t, "paid on a code", o, 33000, 33000, 30000, 3000)
	bill, err = a.CloseTable(ctx, sid, app.CloseInput{ExpectedManifest: o.ManifestVersion}, s.staff)
	noErr(t, err)
	if bill.Status != "closed" || bill.Order.PayType != "credit" {
		t.Fatalf("closed: %s %q", bill.Status, bill.Order.PayType)
	}
	holdsStored(t, "all spent", cust, s.branchID, 0, 0)
	walletClean(t)

	noErr(t, a.CloseAccount(ctx, cust, "注销"))
	var now string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, cust).Scan(&now))
	if !strings.HasPrefix(now, "closed:") {
		t.Fatalf("the closed account's number: %q", now)
	}
	checked(t, "after the account closed", o.ID)
	walletClean(t)
}

// B-S72 (B05+B06+B07+B08-1): a loan to come off the pay and, after it, a
// fine to come off the pay. The fine comes off with its own month's wages;
// the months after, what is owed is the loan's.
//
//	小林 borrows 1,000.00 at 500.00 a month, then is fined 100.00: owes 1,100.00
//	month 1: 500.00 of the loan + the month's fine 100.00 = 600.00 → owes 500.00
//	month 2: 500.00 (it was 400.00: the fine was taken off the loan again) → owes 0
//	month 3: nothing
//	阿成 is fined 100.00 first and borrows 1,000.00 after: 600.00, 500.00, nothing
func TestBalanceSampleBS72_LoanThenFineOnThePayroll(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	rule := f.cashRule(t)
	lend := func(who *app.User, key string) {
		t.Helper()
		r, err := a.NewRequest(ctx, who, app.RequestInput{BranchID: f.s.branchID, Kind: "advance",
			Advance: &app.AdvanceAsk{Amount: 100000, Repay: "payroll", PerMonth: 50000}}, now)
		noErr(t, err)
		_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
		noErr(t, err)
		f.pay(t, f.owner, app.StaffMoveInput{RequestID: r.ID, Amount: 100000, Way: "cash"}, key, now)
	}
	fine := func(who *app.User, id int64) {
		t.Helper()
		x, err := f.give(f.owner, app.ActionInput{Kind: "fine", Level: "fine", UserID: id, RuleID: &rule, Amount: 10000, How: "payroll"}, now)
		noErr(t, err)
		_, err = a.ExplainStaffAction(ctx, who, x.ID, "找错了钱", now)
		noErr(t, err)
		v, err := a.ReviewStaffAction(ctx, f.owner, f.s.branchID, x.ID, "keep", "", 0, now)
		noErr(t, err)
		if v.State != "effective" {
			t.Fatalf("the fine: %+v", v)
		}
	}
	lend(f.lin, "bs72-1")
	fine(f.lin, f.linID)
	fine(f.cheng, f.chengID)
	lend(f.cheng, "bs72-2")
	for _, id := range []int64{f.linID, f.chengID} {
		if d := staffDueOf(t, f.s.branchID, id); d != -110000 {
			t.Fatalf("owes %d, hand-worked −1,100.00", d)
		}
	}
	staffChecked(t, "B-S72 lent and fined")

	// the sheet of a month, looked at on its 15th; what it proposes comes off
	here := now.In(f.loc)
	month := func(n int) (string, time.Time) {
		at := time.Date(here.Year(), here.Month()+time.Month(n), 15, 12, 0, 0, 0, f.loc)
		if n == 0 {
			at = here // the store's month: a month's first hours in Manila are the month before by the UTC clock (CI, 2027-01-01 00:21)
		}
		return at.Format("2006-01"), at
	}
	for n, want := range [][2]int64{{60000, -50000}, {50000, 0}, {0, 0}} {
		m, at := month(n)
		sh, err := a.PayrollSheetOf(ctx, f.owner, f.s.branchID, m, at)
		noErr(t, err)
		for _, id := range []int64{f.linID, f.chengID} {
			var line *app.PayrollLine
			for i := range sh.Lines {
				if sh.Lines[i].UserID == id {
					line = &sh.Lines[i]
				}
			}
			if line == nil || line.Deduct != want[0] {
				t.Fatalf("B-S72 month %d, person %d: the sheet proposes %+v, hand-worked %d", n+1, id, line, want[0])
			}
			if want[0] > 0 {
				_, err := a.SettlePayroll(ctx, f.owner, f.s.branchID, m, app.PayrollInput{UserID: id, Deduct: want[0]}, uniq("bs72"), at)
				noErr(t, err)
			}
			if d := staffDueOf(t, f.s.branchID, id); d != want[1] {
				t.Fatalf("B-S72 month %d, person %d: owes %d, hand-worked %d", n+1, id, d, want[1])
			}
		}
		staffChecked(t, "B-S72 a month settled")
	}
	walletClean(t)
}

// F08+F09a+F09b-13: a purchase over its line settled with the button's key;
// the button pressed again (the answer was lost) answers with the purchase
// settled, and nothing is booked twice. 450.00 + 150.00 = 600.00 handed in
// for a budget of 500.00, both receipts taken.
func TestReviewR11PurchaseSettledOncePerKey(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	day := f.day(0)
	p := f.purchase(t, f.lin, "清洁剂", 50000, "self", now)
	p, err := a.DecideRequest(ctx, f.mgr, f.s.branchID, p.ID, "approve", "", now)
	noErr(t, err)
	p = f.bought(t, f.lin, p.ID, []app.ReceiptIn{{Amount: 45000, Day: day, Vendor: "超市", Category: "supplies"},
		{Amount: 15000, Day: day, Vendor: "超市", Category: "other"}}, now)
	if p.Purchase.Settle != "check" {
		t.Fatalf("over the line: %+v", p.Purchase)
	}
	in := app.DecideInput{Action: "approve", IdemKey: uniq("k")}
	p, err = a.CheckPurchase(ctx, f.mgr, f.s.branchID, p.ID, in, now)
	noErr(t, err)
	if p.Purchase.Settle != "done" || *p.Purchase.Spent != 60000 {
		t.Fatalf("settled: %+v", p.Purchase)
	}
	again, err := a.CheckPurchase(ctx, f.mgr, f.s.branchID, p.ID, in, now)
	noErr(t, err)
	if again.Purchase.Settle != "done" || *again.Purchase.Spent != 60000 {
		t.Fatalf("the button again: %+v", again.Purchase)
	}
	// without the key it is what it was: done already
	_, err = a.CheckPurchase(ctx, f.mgr, f.s.branchID, p.ID, app.DecideInput{Action: "approve"}, now)
	wantCode(t, err, "INVALID_STATE")
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 60000 {
		t.Fatalf("小林 is owed %d, hand-worked 600.00 once", d)
	}
	wantBooks(t, "settled once", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cost": -60000})
	staffChecked(t, "settled once")
	walletClean(t)
}

// M3-12 and B02+B03+B04-1: a store's lines around balances are about
// ₱2,000.00 / ₱5,000.00 in its own money until its owner sets them, and the
// owner's numbers stay whatever the currency.
//
//	₱2,000.00 ÷ 58 × 1.35 = S$46.55 → S$47; ₱5,000.00 → S$116.38 → S$120
//	the cap a customer is offered first: ₱1,000.00 → S$23.28 → S$23
func TestReviewR11BalanceLimitsInTheStoresMoney(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	limits := func(step string, over, daily, auto int64) {
		t.Helper()
		v, err := a.BranchCredit(ctx, s.branchID, app.CreditFilter{})
		noErr(t, err)
		if v.ApproveOver != over || v.DailyLimit != daily || v.AutoMax != auto {
			t.Fatalf("%s: %d / %d / %d, hand-worked %d / %d / %d", step, v.ApproveOver, v.DailyLimit, v.AutoMax, over, daily, auto)
		}
	}
	limits("pesos", 200000, 500000, 200000)
	cust, _ := customer(t)
	mine, err := a.MyAutoSpend(ctx, cust, s.branchID)
	noErr(t, err)
	if mine.StoreMax != 200000 || mine.Plain != 100000 {
		t.Fatalf("a customer in pesos is offered %+v", mine)
	}
	_, err = a.DB.Exec(ctx, `UPDATE branches SET currency='SGD' WHERE id=$1`, s.branchID)
	noErr(t, err)
	limits("Singapore dollars", 4700, 12000, 4700)
	if mine, err = a.MyAutoSpend(ctx, cust, s.branchID); err != nil || mine.StoreMax != 4700 || mine.Plain != 2300 {
		t.Fatalf("a customer in Singapore is offered %+v %v", mine, err)
	}
	if ov, err := a.StoredOverview(ctx, s.branchID); err != nil || ov.ApproveOver != 12000 {
		t.Fatalf("a top-up needs a manager above %v %v, hand-worked S$120", ov, err)
	}
	// the owner's numbers: kept as typed, 0 turns the standing yes off
	zero := int64(0)
	noErr(t, a.SaveCreditLimits(ctx, s.branchID, app.CreditLimits{ApproveOver: 3000, DailyLimit: 9000, AutoMax: &zero}, s.owner))
	limits("the owner's", 3000, 9000, 0)
	noErr(t, a.SaveCreditLimits(ctx, s.branchID, app.CreditLimits{ApproveOver: 3000, DailyLimit: 9000}, s.owner))
	limits("auto left out stays", 3000, 9000, 0)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET currency='PHP' WHERE id=$1`, s.branchID)
	noErr(t, err)
	limits("the owner's, back in pesos", 3000, 9000, 0)
}
