package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Buying for the store, the month's sheet and leaving
// (docs/STAFF_REQUEST_DESIGN.md §7.3, §7.6, §7.7; BALANCE_CHECK.md §2
// staff_payroll, W28–W34, samples B-S27–B-S30; PRICING_CHECK.md P7 and
// sample S62). The numbers below are worked out by hand.

func (f *rqFixture) purchase(t *testing.T, who *app.User, what string, budget int64, how string, now time.Time) *app.StaffRequest {
	t.Helper()
	r, err := testApp.NewRequest(context.Background(), who, app.RequestInput{BranchID: f.s.branchID, Kind: "purchase", Title: what,
		Purchase: &app.PurchaseAsk{Amount: budget, How: how}}, now)
	noErr(t, err)
	return r
}

// bought hands in a purchase's receipts with a photo each and settles it.
func (f *rqFixture) bought(t *testing.T, who *app.User, id int64, receipts []app.ReceiptIn, now time.Time) *app.StaffRequest {
	t.Helper()
	ctx := context.Background()
	r, err := testApp.SavePurchaseReceipts(ctx, who, id, app.ExpenseAsk{Receipts: receipts}, now)
	noErr(t, err)
	for _, x := range r.Receipts {
		noErr(t, testApp.AddReceiptPhoto(ctx, who, id, x.ID, app.Upload{Data: tinyJPEG}))
	}
	r, err = testApp.SettlePurchase(ctx, who, id, now)
	noErr(t, err)
	return r
}

// B-S27 (YG-S3 of the design): money given first for a purchase, then
// "多退少补". 阿成 is given 1,500.00 from the drawer and spends 1,180.00
// (700.00 + 480.00): he hands 320.00 back. 小林 is given 1,500.00 and spends
// 1,620.00 (8% over, within the store's 10%: no second look): the store
// makes up 120.00 from the drawer.
//
//	阿成 given    staff_advance 1,500.00  阿成 −1,500.00  store_staff_cash +1,500.00
//	阿成 settled  staff_expense 1,180.00  阿成   −320.00  store_staff_cost −1,180.00
//	阿成 back     staff_receive   320.00  阿成      0.00  store_staff_cash   −320.00
//	小林 given    staff_advance 1,500.00  小林 −1,500.00  store_staff_cash +1,500.00
//	小林 settled  staff_expense 1,620.00  小林   +120.00  store_staff_cost −1,620.00
//	小林 made up  staff_pay       120.00  小林      0.00  store_staff_cash   +120.00
//
// store: cash 1,500.00 − 320.00 + 1,500.00 + 120.00 = +2,800.00, cost
// −1,180.00 − 1,620.00 = −2,800.00: together 0 = −(阿成 + 小林); the drawer
// that day −2,800.00 = what was spent.
func TestBalanceSamplePurchaseAdvance(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	day := f.day(0)
	before, err := a.Reconciliation(ctx, f.s.branchID, nil, day, day)
	noErr(t, err)

	p := f.purchase(t, f.cheng, "鸡蛋两箱、油一桶", 150000, "advance", now)
	if p.No[:3] != "CG-" || p.Purchase == nil || p.Purchase.Budget != 150000 || p.Purchase.Line != 165000 || p.Money == nil {
		t.Fatalf("the purchase: %+v %+v", p, p.Purchase)
	}
	// a budget above the store's line goes on to the owner after a manager
	p, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, p.ID, "approve", "", now)
	noErr(t, err)
	if p.Status != "pending" || p.Approver != "owner" {
		t.Fatalf("on to the owner: %+v", p)
	}
	p, err = a.DecideRequest(ctx, f.owner, f.s.branchID, p.ID, "approve", "", now)
	noErr(t, err)
	if p.Status != "approved" || p.Money.ToPay != 150000 || !p.CanPay || p.Purchase.Settle != "" || !p.Purchase.MayCallOff {
		t.Fatalf("approved: %+v money %+v %+v", p, p.Money, p.Purchase)
	}
	// nothing is handed in before money was given: none of it
	_, err = a.PayStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{RequestID: p.ID, Amount: 150001, Way: "cash"}, "bs27-0", now)
	wantCode(t, err, "PAY_TOO_MUCH")
	m := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: p.ID, Amount: 150000, Way: "cash"}, "bs27-1", now)
	if m.Kind != "advance" || m.RequestNo != p.No || staffDueOf(t, f.s.branchID, f.chengID) != -150000 {
		t.Fatalf("given: %+v", m)
	}
	staffChecked(t, "B-S27 given to 阿成")
	// given money: no calling off now
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, p.ID, "revoke", "", now)
	wantCode(t, err, "INVALID_STATE")
	// the receipts need their photos
	_, err = a.SavePurchaseReceipts(ctx, f.cheng, p.ID, app.ExpenseAsk{Receipts: []app.ReceiptIn{
		{Amount: 70000, Day: day, Vendor: "菜市场", Category: "food"}}}, now)
	noErr(t, err)
	_, err = a.SettlePurchase(ctx, f.cheng, p.ID, now)
	wantCode(t, err, "RECEIPT_PHOTO")
	p = f.bought(t, f.cheng, p.ID, []app.ReceiptIn{{Amount: 70000, Day: day, Vendor: "菜市场", Category: "food"},
		{Amount: 48000, Day: day, Vendor: "超市", Category: "food"}}, now)
	if p.Purchase.Settle != "done" || p.Purchase.Spent == nil || *p.Purchase.Spent != 118000 || p.Purchase.Advanced != 150000 ||
		p.Money.MayPay != 0 || p.CanPay {
		t.Fatalf("settled at 1,180.00: %+v money %+v", p.Purchase, p.Money)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != -32000 {
		t.Fatalf("阿成 after settling: %d, hand-worked −320.00", d)
	}
	staffChecked(t, "B-S27 阿成 settled")
	_, err = a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.chengID, Amount: 32000, Way: "cash"}, "bs27-2", now)
	noErr(t, err)
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("阿成 at the end: %d", d)
	}
	staffChecked(t, "B-S27 阿成 handed back")

	q := f.purchase(t, f.lin, "冷冻虾", 150000, "advance", now)
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, q.ID, "approve", "", now)
	noErr(t, err)
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: q.ID, Amount: 150000, Way: "cash"}, "bs27-3", now)
	q = f.bought(t, f.lin, q.ID, []app.ReceiptIn{{Amount: 162000, Day: day, Vendor: "S&R", Category: "food"}}, now)
	if q.Purchase.Settle != "done" || *q.Purchase.Spent != 162000 || q.Money.ToPay != 12000 || q.Money.MayPay != 12000 {
		t.Fatalf("settled at 1,620.00: %+v money %+v", q.Purchase, q.Money)
	}
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 12000 {
		t.Fatalf("小林 after settling: %d, hand-worked +120.00", d)
	}
	box, err := a.RequestBoxOf(ctx, f.mgr, f.s.branchID, app.RequestQuery{Box: "topay"}, "", now)
	noErr(t, err)
	if box.ToPay != 1 || box.Items[0].ID != q.ID {
		t.Fatalf("to pay: %d %+v", box.ToPay, box.Items)
	}
	_, err = a.PayStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{RequestID: q.ID, Amount: 12001, Way: "cash"}, "bs27-4", now)
	wantCode(t, err, "PAY_TOO_MUCH")
	made := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: q.ID, Amount: 12000, Way: "cash"}, "bs27-5", now)
	if made.Kind != "pay" || staffDueOf(t, f.s.branchID, f.linID) != 0 {
		t.Fatalf("made up: %+v", made)
	}
	wantBooks(t, "B-S27", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": 280000, "store_staff_cost": -280000})
	staffChecked(t, "B-S27 小林 made up")
	rc, err := a.Reconciliation(ctx, f.s.branchID, nil, day, day)
	noErr(t, err)
	if rc.Cash.StaffOut != 312000 || rc.Cash.StaffIn != 32000 || rc.Cash.Expected != before.Cash.Expected-280000 {
		t.Fatalf("the drawer: %+v (before %d)", rc.Cash, before.Cash.Expected)
	}
	walletClean(t)
}

// B-S28: spent over the line, the approver looks first; and a purchase the
// store pays the supplier for. 小林 buys cleaning things himself (budget
// 500.00, line 550.00) and hands in 450.00 + 150.00 = 600.00: over the
// line, nothing is booked until the manager looks; the manager refuses the
// 150.00 ("不是这次要买的") and it is settled at 450.00, paid by transfer.
//
//	settled  staff_expense 450.00  小林 +450.00  store_staff_cost −450.00
//	paid     staff_pay     450.00  小林    0.00  store_staff_bank +450.00
//
// 阿成's packaging (budget 3,000.00, line 3,300.00) the store pays the
// supplier: 2,000.00 from the drawer, 1,200.00 by transfer (written down
// wrong and undone), 1,300.00 by transfer; 3,300.00 in all, no more.
// Nothing of it goes through 阿成 or the books; the drawer −2,000.00.
func TestBalanceSamplePurchaseCheckAndSupplier(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	day := f.day(0)
	before, err := a.Reconciliation(ctx, f.s.branchID, nil, day, day)
	noErr(t, err)

	p := f.purchase(t, f.lin, "清洁剂", 50000, "self", now)
	p, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, p.ID, "approve", "", now)
	noErr(t, err)
	if p.Status != "approved" || p.Money.ToPay != 0 || p.CanPay {
		t.Fatalf("paid by himself: nothing to give first %+v", p.Money)
	}
	_, err = a.PayStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{RequestID: p.ID, Amount: 100, Way: "cash"}, "bs28-0", now)
	wantCode(t, err, "INVALID_STATE")
	// paying it himself, he hands in at least one receipt
	_, err = a.SettlePurchase(ctx, f.lin, p.ID, now)
	wantCode(t, err, "VALIDATION")
	p = f.bought(t, f.lin, p.ID, []app.ReceiptIn{{Amount: 45000, Day: day, Vendor: "超市", Category: "supplies"},
		{Amount: 15000, Day: day, Vendor: "超市", Category: "other"}}, now)
	if p.Purchase.Settle != "check" || staffDueOf(t, f.s.branchID, f.linID) != 0 {
		t.Fatalf("over the line: %+v", p.Purchase)
	}
	staffChecked(t, "B-S28 waiting for a look")
	box, err := a.RequestBoxOf(ctx, f.mgr, f.s.branchID, app.RequestQuery{}, "", now)
	noErr(t, err)
	if box.Todo != 1 || box.Items[0].ID != p.ID || !box.Items[0].Purchase.CanCheck {
		t.Fatalf("the manager's to-do: %+v", box.Items)
	}
	// returned to put right, handed in again
	_, err = a.CheckPurchase(ctx, f.mgr, f.s.branchID, p.ID, app.DecideInput{Action: "return", Note: "第二张看不清"}, now)
	noErr(t, err)
	p = f.bought(t, f.lin, p.ID, []app.ReceiptIn{{ID: p.Receipts[0].ID, Amount: 45000, Day: day, Vendor: "超市", Category: "supplies"},
		{ID: p.Receipts[1].ID, Amount: 15000, Day: day, Vendor: "超市", Category: "other"}}, now)
	if p.Purchase.Settle != "check" {
		t.Fatalf("handed in again: %+v", p.Purchase)
	}
	_, err = a.CheckPurchase(ctx, f.lin, f.s.branchID, p.ID, app.DecideInput{Action: "approve"}, now)
	wantCode(t, err, "CANNOT_DECIDE")
	p, err = a.CheckPurchase(ctx, f.mgr, f.s.branchID, p.ID, app.DecideInput{Action: "approve",
		Receipts: []app.ReceiptCall{{ID: p.Receipts[1].ID, OK: false, Note: "不是这次要买的"}}}, now)
	noErr(t, err)
	if p.Purchase.Settle != "done" || *p.Purchase.Spent != 45000 || p.Money.ToPay != 45000 {
		t.Fatalf("settled at 450.00: %+v %+v", p.Purchase, p.Money)
	}
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 45000 {
		t.Fatalf("小林: %d, hand-worked +450.00", d)
	}
	staffChecked(t, "B-S28 looked at")
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: p.ID, Amount: 45000, Way: "bank", Ref: "GCash"}, "bs28-1", now)
	staffChecked(t, "B-S28 paid")

	// called off while nothing moved
	off := f.purchase(t, f.cheng, "一次性手套", 20000, "supplier", now)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, off.ID, "approve", "", now)
	noErr(t, err)
	off, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, off.ID, "revoke", "不用买了", now)
	noErr(t, err)
	if off.Status != "revoked" {
		t.Fatalf("called off: %+v", off)
	}

	s := f.purchase(t, f.cheng, "外卖盒一批", 300000, "supplier", now)
	s, err = a.DecideRequest(ctx, f.owner, f.s.branchID, s.ID, "approve", "", now)
	noErr(t, err)
	if !s.Purchase.MaySupplier || s.Purchase.SupplierLeft != 330000 || !s.CanPay {
		t.Fatalf("to pay the supplier: %+v", s.Purchase)
	}
	// money is not given to 阿成 for it
	_, err = a.PayStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{RequestID: s.ID, Amount: 100, Way: "cash"}, "bs28-2", now)
	wantCode(t, err, "INVALID_STATE")
	sp, err := a.PaySupplier(ctx, f.mgr, f.s.branchID, app.SupplierPayInput{RequestID: s.ID, Amount: 200000, Way: "cash",
		Vendor: "包装厂"}, "bs28-3", now)
	noErr(t, err)
	again, err := a.PaySupplier(ctx, f.mgr, f.s.branchID, app.SupplierPayInput{RequestID: s.ID, Amount: 200000, Way: "cash",
		Vendor: "包装厂"}, "bs28-3", now)
	noErr(t, err)
	if again.ID != sp.ID {
		t.Fatalf("the same button twice: %+v %+v", sp, again)
	}
	wrong, err := a.PaySupplier(ctx, f.mgr, f.s.branchID, app.SupplierPayInput{RequestID: s.ID, Amount: 120000, Way: "bank"}, "bs28-4", now)
	noErr(t, err)
	_, err = a.PaySupplier(ctx, f.mgr, f.s.branchID, app.SupplierPayInput{RequestID: s.ID, Amount: 20000, Way: "bank"}, "bs28-5", now)
	wantCode(t, err, "PAY_TOO_MUCH")
	noErr(t, a.CancelSupplierPay(ctx, f.mgr, f.s.branchID, wrong.ID, now))
	noErr(t, a.CancelSupplierPay(ctx, f.mgr, f.s.branchID, wrong.ID, now))
	_, err = a.PaySupplier(ctx, f.mgr, f.s.branchID, app.SupplierPayInput{RequestID: s.ID, Amount: 130000, Way: "bank"}, "bs28-6", now)
	noErr(t, err)
	_, err = a.PaySupplier(ctx, f.mgr, f.s.branchID, app.SupplierPayInput{RequestID: s.ID, Amount: 1, Way: "owner"}, "bs28-7", now)
	wantCode(t, err, "PAY_TOO_MUCH")
	s, err = a.SettlePurchase(ctx, f.cheng, s.ID, now)
	noErr(t, err)
	if s.Purchase.Settle != "done" || s.Purchase.SupplierPaid != 330000 || s.Purchase.Spent != nil || len(s.Purchase.Supplier) != 3 {
		t.Fatalf("it came: %+v", s.Purchase)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("阿成 is not in it: %d", d)
	}
	wantBooks(t, "B-S28", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cost": -45000, "store_staff_bank": 45000})
	staffChecked(t, "B-S28 supplier")
	rc, err := a.Reconciliation(ctx, f.s.branchID, nil, day, day)
	noErr(t, err)
	if rc.Staff.SupplierCash != 200000 || rc.Staff.SupplierBank != 250000 || rc.Staff.SupplierBack != 0 || rc.Cash.SupplierOut != 200000 ||
		rc.Staff.SupplierCount != 3 || rc.Cash.Expected != before.Cash.Expected-200000 {
		t.Fatalf("the reconciliation: %+v drawer %+v (before %d)", rc.Staff, rc.Cash, before.Cash.Expected)
	}
	walletClean(t)
}

// B-S29 (YG-S1 of the design without the fine of the fourth batch): 小林
// borrows 2,000.00 to come off his pay at 1,000.00 a month, claims 350.00,
// hands back 650.00; the month's sheet says 1,000.00 off the pay, the
// owner settles it. Settled twice is refused; undone and settled again at
// 600.00. 阿成's claim of 300.00 goes with his pay.
//
//	borrowing  staff_advance 2,000.00  小林 −2,000.00  store_staff_cash    +2,000.00
//	claim      staff_expense   350.00  小林 −1,650.00  store_staff_cost      −350.00
//	back       staff_receive   650.00  小林 −1,000.00  store_staff_cash      −650.00
//	settled    staff_payroll 1,000.00  小林      0.00  store_staff_payroll −1,000.00
//	undone     staff_reverse 1,000.00  小林 −1,000.00  store_staff_payroll      0.00
//	settled    staff_payroll   600.00  小林   −400.00  store_staff_payroll   −600.00
//	阿成 claim staff_expense   300.00  阿成   +300.00  store_staff_cost      −300.00
//	with pay   staff_payroll  −300.00  阿成      0.00  store_staff_payroll   +300.00
//
// store: cash +1,350.00, cost −650.00, payroll −300.00: together +400.00 =
// −(小林 −400.00 + 阿成 0).
func TestBalanceSamplePayroll(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	day := f.day(0)
	month := now.In(f.loc).Format("2006-01")

	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "advance",
		Advance: &app.AdvanceAsk{Amount: 200000, Repay: "payroll", PerMonth: 100000}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	f.pay(t, f.owner, app.StaffMoveInput{RequestID: r.ID, Amount: 200000, Way: "cash"}, "bs29-1", now)
	c := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 23000, Day: day, Vendor: "菜市场", Category: "food"},
		{Amount: 12000, Day: day, Vendor: "五金店", Category: "supplies"}}, nil, now)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)
	_, err = a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.linID, Amount: 65000, Way: "cash"}, "bs29-2", now)
	noErr(t, err)
	c2 := f.claim(t, f.cheng, []app.ReceiptIn{{Amount: 30000, Day: day, Vendor: "Ace", Category: "repair"}}, nil, now)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c2.ID, "approve", "", now)
	noErr(t, err)
	staffChecked(t, "B-S29 before the sheet")

	line := func(sh *app.PayrollSheet, id int64) app.PayrollLine {
		t.Helper()
		for _, x := range sh.Lines {
			if x.UserID == id {
				return x
			}
		}
		t.Fatalf("nobody %d on the sheet", id)
		return app.PayrollLine{}
	}
	// the manager may not see it; next month is not there yet
	_, err = a.PayrollSheetOf(ctx, f.mgr, f.s.branchID, month, now)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.PayrollSheetOf(ctx, f.owner, f.s.branchID, now.In(f.loc).AddDate(0, 1, 0).Format("2006-01"), now)
	wantCode(t, err, "VALIDATION")
	sh, err := a.PayrollSheetOf(ctx, f.owner, f.s.branchID, month, now)
	noErr(t, err)
	lin, cheng := line(sh, f.linID), line(sh, f.chengID)
	if lin.Deduct != 100000 || lin.Due != -100000 || lin.MonthEnd != -100000 || lin.Settled != nil || cheng.Deduct != 0 || cheng.Due != 30000 ||
		!sh.CanSettle {
		t.Fatalf("the sheet: %+v / %+v", lin, cheng)
	}
	settle := func(user, deduct, with int64, key string) (*app.PayrollSettled, error) {
		return a.SettlePayroll(ctx, f.owner, f.s.branchID, month, app.PayrollInput{UserID: user, Deduct: deduct, WithPay: with}, key, now)
	}
	_, err = settle(f.linID, 100001, 0, "bs29-3")
	wantCode(t, err, "NOTHING_OWED")
	s1, err := settle(f.linID, 100000, 0, "bs29-4")
	noErr(t, err)
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 0 {
		t.Fatalf("小林 settled: %d", d)
	}
	staffChecked(t, "B-S29 settled")
	again, err := settle(f.linID, 100000, 0, "bs29-4")
	noErr(t, err)
	if again.ID != s1.ID {
		t.Fatalf("the same button twice: %+v / %+v", s1, again)
	}
	_, err = settle(f.linID, 0, 0, "bs29-5")
	wantCode(t, err, "PAYROLL_SETTLED")
	noErr(t, a.UndoPayroll(ctx, f.owner, f.s.branchID, s1.ID, now))
	noErr(t, a.UndoPayroll(ctx, f.owner, f.s.branchID, s1.ID, now))
	if d := staffDueOf(t, f.s.branchID, f.linID); d != -100000 {
		t.Fatalf("小林 undone: %d", d)
	}
	staffChecked(t, "B-S29 undone")
	_, err = settle(f.linID, 60000, 0, "bs29-6")
	noErr(t, err)
	_, err = settle(f.chengID, 100, 0, "bs29-7")
	wantCode(t, err, "NOTHING_OWED")
	_, err = settle(f.chengID, 0, 30001, "bs29-8")
	wantCode(t, err, "PAY_TOO_MUCH")
	_, err = settle(f.chengID, 0, 30000, "bs29-9")
	noErr(t, err)
	if d := staffDueOf(t, f.s.branchID, f.linID); d != -40000 {
		t.Fatalf("小林 at the end: %d, hand-worked −400.00", d)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("阿成 at the end: %d", d)
	}
	wantBooks(t, "B-S29", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": 135000, "store_staff_cost": -65000,
		"store_staff_payroll": -30000})
	staffChecked(t, "B-S29 settled again")
	sh, err = a.PayrollSheetOf(ctx, f.owner, f.s.branchID, month, now)
	noErr(t, err)
	if lin := line(sh, f.linID); lin.Settled == nil || lin.Settled.Deduct != 60000 || sh.Settled != 2 || sh.Deducted != 60000 ||
		sh.PaidWith != 30000 {
		t.Fatalf("the sheet settled: %+v", sh)
	}
	mine, err := a.MyLedger(ctx, f.lin, f.s.branchID, now)
	noErr(t, err)
	if mine.Entries[0].Kind != "staff_payroll" || mine.Entries[0].Amount != 60000 || mine.Entries[0].Note != month {
		t.Fatalf("小林's account: %+v", mine.Entries[0])
	}
	walletClean(t)
}

// B-S30: leaving. 阿成 owes 300.00 (borrowed, from the drawer) and leaves on
// a day; the day after he is off the store with "离职未结" −300.00 written
// down, his shifts after the day given up; he hands the 300.00 back later.
// 小林 is owed a claim of 200.00 and is taken off by hand: refused until
// the owner says so, then written down as leaving +200.00, paid later.
//
//	阿成 borrowing  staff_advance 300.00  阿成 −300.00  store_staff_cash +300.00
//	阿成 back       staff_receive 300.00  阿成    0.00  store_staff_cash −300.00
//	小林 claim      staff_expense 200.00  小林 +200.00  store_staff_cost −200.00
//	小林 paid       staff_pay     200.00  小林    0.00  store_staff_bank +200.00
func TestBalanceSampleLeaving(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	day := f.day(0)
	b := f.advance(t, f.cheng, 30000, now)
	_, err := a.DecideRequest(ctx, f.owner, f.s.branchID, b.ID, "approve", "", now)
	noErr(t, err)
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: b.ID, Amount: 30000, Way: "cash"}, "bs30-1", now)
	// 阿成 on the rota today and in three days
	cheng := "u" + itoa(f.chengID)
	noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: day, Who: cheng, Shifts: []app.RotaSpan{{Start: 600, End: 1080}}}))
	noErr(t, a.SetRotaCell(ctx, f.owner, f.s.branchID, app.RotaCellInput{Day: f.day(3), Who: cheng,
		Shifts: []app.RotaSpan{{Start: 600, End: 1080}}}))

	r, err := a.NewRequest(ctx, f.cheng, app.RequestInput{BranchID: f.s.branchID, Kind: "resign", Body: "回老家",
		Resign: &app.ResignAsk{LastDay: day}}, now)
	noErr(t, err)
	if r.No[:3] != "LZ-" || r.Approver != "owner" || r.Resign == nil || r.Resign.Due != -30000 || r.Resign.Shifts != 1 {
		t.Fatalf("the leaving: %+v %+v", r, r.Resign)
	}
	_, err = a.NewRequest(ctx, f.cheng, app.RequestInput{BranchID: f.s.branchID, Kind: "resign", Resign: &app.ResignAsk{LastDay: day}}, now)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	wantCode(t, err, "CANNOT_DECIDE")
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	// on the day itself he still works there
	n, err := a.CarryOutResignsAt(ctx, now)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("carried out on the last day: %d", n)
	}
	next := now.Add(26 * time.Hour)
	n, err = a.CarryOutResignsAt(ctx, next)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("not carried out the day after: %d", n)
	}
	r, err = a.RequestOf(ctx, f.owner, r.ID, "", next)
	noErr(t, err)
	if r.Resign.Done == nil || r.Resign.Unsettled == nil || *r.Resign.Unsettled != -30000 || r.CanDecide {
		t.Fatalf("carried out: %+v", r.Resign)
	}
	var role int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2`, f.s.branchID, f.chengID).Scan(&role))
	var mine, open int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE user_id=$2), count(*) FILTER (WHERE open AND from_user_id=$2)
		FROM rota_shifts WHERE branch_id=$1`, f.s.branchID, f.chengID).Scan(&mine, &open))
	if role != 0 || mine != 1 || open != 1 || pushes(t, f.owner.ID, "sys.push.rq.left_unsettled") != 1 {
		t.Fatalf("off the store: role %d, his shifts %d, given up %d", role, mine, open)
	}
	staffChecked(t, "B-S30 阿成 left owing")
	l, err := a.StaffLedgerOf(ctx, f.owner, f.s.branchID)
	noErr(t, err)
	var gone *app.LedgerLine
	for i := range l.Lines {
		if l.Lines[i].UserID == f.chengID {
			gone = &l.Lines[i]
		}
	}
	if gone == nil || !gone.Gone || gone.Due != -30000 {
		t.Fatalf("the accounts keep him: %+v", l.Lines)
	}
	_, err = a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.chengID, Amount: 30000, Way: "cash"}, "bs30-2", next)
	noErr(t, err)
	staffChecked(t, "B-S30 阿成 paid back")

	c := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 20000, Day: day, Vendor: "店", Category: "other"}}, nil, now)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)
	err = a.DeleteStaffWith(ctx, f.s.branchID, f.linID, f.owner, false, now)
	wantCode(t, err, "STAFF_UNSETTLED")
	noErr(t, a.DeleteStaffWith(ctx, f.s.branchID, f.linID, f.owner, true, now))
	var unsettled int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT unsettled FROM staff_requests WHERE branch_id=$1 AND user_id=$2 AND kind='resign'`,
		f.s.branchID, f.linID).Scan(&unsettled))
	if unsettled != 20000 {
		t.Fatalf("小林's leaving: %d", unsettled)
	}
	staffChecked(t, "B-S30 小林 left owed")
	f.pay(t, f.owner, app.StaffMoveInput{UserID: f.linID, Amount: 20000, Way: "bank"}, "bs30-3", now)
	_, err = a.PayStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{UserID: f.linID, Amount: 1, Way: "bank"}, "bs30-4", now)
	wantCode(t, err, "NOT_FOUND")
	wantBooks(t, "B-S30", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": 0, "store_staff_cost": -20000,
		"store_staff_bank": 20000})
	staffChecked(t, "B-S30 小林 paid")
	walletClean(t)
}

// S62 (PRICING_CHECK.md, rule P7): purchases' cash in the shifts' counts.
// Shifts 00:00–16:00 and 16:00–24:00. In the morning 阿成 is given 1,500.00
// for a purchase from the drawer and a supplier is paid 800.00 from it; in
// the evening the 800.00 is undone (back in the drawer then) and 780.00 paid
// instead, 阿成 settles at 1,180.00 (no cash) and hands back 320.00:
//
//	morning  −1,500.00 − 800.00            = −2,300.00
//	evening  +800.00 − 780.00 + 320.00     =   +340.00
//	the day                                = −1,960.00 (= −1,180.00 spent by 阿成 − 780.00 to the supplier)
func TestPricingSampleS62_PurchaseCashInShifts(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	ws, err := a.SaveWorkShifts(ctx, f.s.branchID, app.WorkShiftInput{On: true, Shifts: []app.WorkShiftEntry{
		{Name: "早班", Start: "00:00", End: "16:00"}, {Name: "晚班", Start: "16:00", End: "00:00"}}}, f.s.staff)
	noErr(t, err)
	day := ws.Now.ShiftDay
	d0, err := time.ParseInLocation("2006-01-02", day, f.loc)
	noErr(t, err)
	at := func(h, m int) time.Time { return d0.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }

	p := f.purchase(t, f.cheng, "鸡蛋", 150000, "advance", at(9, 0))
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, p.ID, "approve", "", at(9, 10))
	noErr(t, err)
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: p.ID, Amount: 150000, Way: "cash"}, "s62-1", at(10, 0))
	s := f.purchase(t, f.lin, "外卖盒", 80000, "supplier", at(11, 0))
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, s.ID, "approve", "", at(11, 10))
	noErr(t, err)
	sp, err := a.PaySupplier(ctx, f.mgr, f.s.branchID, app.SupplierPayInput{RequestID: s.ID, Amount: 80000, Way: "cash"}, "s62-2", at(12, 0))
	noErr(t, err)
	noErr(t, a.CancelSupplierPay(ctx, f.mgr, f.s.branchID, sp.ID, at(17, 0)))
	_, err = a.PaySupplier(ctx, f.mgr, f.s.branchID, app.SupplierPayInput{RequestID: s.ID, Amount: 78000, Way: "cash"}, "s62-3", at(17, 30))
	noErr(t, err)
	f.bought(t, f.cheng, p.ID, []app.ReceiptIn{{Amount: 118000, Day: day, Vendor: "菜市场", Category: "food"}}, at(18, 0))
	_, err = a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.chengID, Amount: 32000, Way: "cash"}, "s62-4", at(19, 0))
	noErr(t, err)

	r, err := a.ShiftDay(ctx, f.s.branchID, nil, day)
	noErr(t, err)
	want := map[string]int64{"早班": -230000, "晚班": 34000}
	for _, c := range r.Shifts {
		w, ok := want[c.Name]
		if !ok {
			if c.Takings.Staff.Count != 0 || c.Takings.Staff.SupplierCount != 0 {
				t.Fatalf("outside the shifts: %+v", c.Takings.Staff)
			}
			continue
		}
		k := c.Takings.Cash
		if got := k.StaffIn - k.StaffOut - k.SupplierOut; got != w {
			t.Fatalf("%s: the staff's and suppliers' cash %d, hand-worked %d (%+v)", c.Name, got, w, c.Takings.Staff)
		}
	}
	k := r.Total.Takings
	if k.Cash.StaffIn-k.Cash.StaffOut-k.Cash.SupplierOut != -196000 || k.Staff.SupplierCash != 158000 || k.Staff.SupplierBack != 80000 ||
		k.Cash.SupplierOut != 78000 {
		t.Fatalf("the day: %+v drawer %+v", k.Staff, k.Cash)
	}
	shiftsAddUp(t, r)
	rc, err := a.Reconciliation(ctx, f.s.branchID, nil, day, day)
	noErr(t, err)
	if rc.Cash != k.Cash || rc.Staff != k.Staff {
		t.Fatalf("the reconciliation page %+v / %+v, the shift day %+v / %+v", rc.Cash, rc.Staff, k.Cash, k.Staff)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("阿成: %d", d)
	}
	wantBooks(t, "S62", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": 118000, "store_staff_cost": -118000})
	walletClean(t)
}

// The money reminders go once each: paid out and not said got in 3 days;
// a borrowing to pay back by tomorrow; a claim owed 3 days.
func TestStaffMoneyReminders(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	// paid back in 3 days: an hour later is still more than a day before it,
	// also when that hour passes midnight at the store (from 23:00 a by-day 2
	// days off would be due by tomorrow already)
	r, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "advance",
		Advance: &app.AdvanceAsk{Amount: 50000, Repay: "cash", ByDay: f.day(3)}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: r.ID, Amount: 50000, Way: "cash"}, "rem-1", now)
	c := f.claim(t, f.cheng, []app.ReceiptIn{{Amount: 10000, Day: f.day(0), Vendor: "店", Category: "food"}}, nil, now)
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)

	_, err = a.RemindRequestsAt(ctx, now.Add(time.Hour))
	noErr(t, err)
	if pushes(t, f.linID, "sys.push.jc.unconfirmed") != 0 || pushes(t, f.linID, "sys.push.jc.repay_due") != 0 ||
		pushes(t, f.mgr.ID, "sys.push.jc.unpaid") != 0 {
		t.Fatal("reminded too soon")
	}
	later := now.Add(3*24*time.Hour + time.Hour)
	for range 2 {
		_, err = a.RemindRequestsAt(ctx, later)
		noErr(t, err)
	}
	if pushes(t, f.linID, "sys.push.jc.unconfirmed") != 1 || pushes(t, f.linID, "sys.push.jc.repay_due") != 1 ||
		pushes(t, f.mgr.ID, "sys.push.jc.unpaid") != 1 || pushes(t, f.owner.ID, "sys.push.jc.unpaid") != 1 {
		t.Fatalf("each once: unconfirmed %d, repay %d, unpaid %d", pushes(t, f.linID, "sys.push.jc.unconfirmed"),
			pushes(t, f.linID, "sys.push.jc.repay_due"), pushes(t, f.mgr.ID, "sys.push.jc.unpaid"))
	}
}

// The staff's books catch a purchase settled at another number (W28, W30),
// a settlement changed (W28, W33) and someone taken off with money owed
// and nothing written down (W34).
func TestStaffMoney2CheckCatchesTampering(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	p := f.purchase(t, f.lin, "纸巾", 10000, "self", now)
	_, err := a.DecideRequest(ctx, f.mgr, f.s.branchID, p.ID, "approve", "", now)
	noErr(t, err)
	f.bought(t, f.lin, p.ID, []app.ReceiptIn{{Amount: 9000, Day: f.day(0), Vendor: "店", Category: "supplies"}}, now)
	s, err := a.SettlePayroll(ctx, f.owner, f.s.branchID, now.In(f.loc).Format("2006-01"), app.PayrollInput{UserID: f.linID, WithPay: 9000},
		"tamper2-1", now)
	noErr(t, err)
	walletClean(t)
	expect := func(step string, codes ...string) {
		t.Helper()
		bad, err := a.CheckWallet(ctx)
		noErr(t, err)
		all := strings.Join(bad, "\n")
		for _, c := range codes {
			if !strings.Contains(all, c+" ") {
				t.Fatalf("%s: want %s in %v", step, c, bad)
			}
		}
	}
	tamper(t, `UPDATE staff_requests SET spent = 9500 WHERE id=$1`, p.ID)
	expect("a purchase settled bigger", "W28", "W30")
	tamper(t, `UPDATE staff_requests SET spent = 9000 WHERE id=$1`, p.ID)
	tamper(t, `UPDATE staff_payroll_lines SET with_pay = 8000 WHERE id=$1`, s.ID)
	expect("a settlement changed", "W28", "W33")
	tamper(t, `UPDATE staff_payroll_lines SET with_pay = 9000 WHERE id=$1`, s.ID)
	walletClean(t)
	c := f.claim(t, f.cheng, []app.ReceiptIn{{Amount: 5000, Day: f.day(0), Vendor: "店", Category: "food"}}, nil, now)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)
	tamper(t, `DELETE FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2`, f.s.branchID, f.chengID)
	expect("taken off owed", "W34")
	tamper(t, `INSERT INTO user_branch_roles (branch_id, user_id, role) VALUES ($1, $2, 'staff')`, f.s.branchID, f.chengID)
	walletClean(t)
}
