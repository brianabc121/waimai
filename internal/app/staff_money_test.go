package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The staff's money (docs/STAFF_REQUEST_DESIGN.md §7, §16; BALANCE_CHECK.md
// §2 staff_ accounts, W28–W32, samples B-S24–B-S26; PRICING_CHECK.md P7 and
// sample S61). The numbers below are worked out by hand.

// staffDueOf is a person's account at a store (0 when none).
func staffDueOf(t *testing.T, branchID, userID int64) int64 {
	t.Helper()
	var v int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE((SELECT balance FROM wallet_accounts WHERE kind='staff_due'
		AND branch_id=$1 AND staff_user_id=$2), 0)`, branchID, userID).Scan(&v))
	return v
}

// staffBooks is the store's own side of the staff's books.
func staffBooks(t *testing.T, branchID int64) map[string]int64 {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT kind, balance FROM wallet_accounts
		WHERE branch_id=$1 AND customer_id IS NULL AND staff_user_id IS NULL`, branchID)
	noErr(t, err)
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var k string
		var b int64
		noErr(t, rows.Scan(&k, &b))
		out[k] = b
	}
	noErr(t, rows.Err())
	return out
}

// staffChecked runs the whole books' check after a step (W28–W32 among
// the rest): the staff's money has no order to check, so the step checks
// all of it.
func staffChecked(t *testing.T, step string) {
	t.Helper()
	bad, err := testApp.CheckWallet(context.Background())
	noErr(t, err)
	if len(bad) > 0 {
		t.Fatalf("%s: the books' check: %v", step, bad)
	}
}

func (f *rqFixture) advance(t *testing.T, who *app.User, amount int64, now time.Time) *app.StaffRequest {
	t.Helper()
	r, err := testApp.NewRequest(context.Background(), who, app.RequestInput{BranchID: f.s.branchID, Kind: "advance", Body: "家里急用",
		Advance: &app.AdvanceAsk{Amount: amount, Repay: "cash"}}, now)
	noErr(t, err)
	return r
}

// claim makes a claim and puts a photo on each receipt (photos: one each,
// in order; nil for the small JPEG).
func (f *rqFixture) claim(t *testing.T, who *app.User, receipts []app.ReceiptIn, photos [][]byte, now time.Time) *app.StaffRequest {
	t.Helper()
	ctx := context.Background()
	r, err := testApp.NewRequest(ctx, who, app.RequestInput{BranchID: f.s.branchID, Kind: "expense", Body: "买菜",
		Expense: &app.ExpenseAsk{Receipts: receipts}}, now)
	noErr(t, err)
	if len(r.Receipts) != len(receipts) || r.Amount == 0 {
		t.Fatalf("the claim: %+v", r)
	}
	for i, x := range r.Receipts {
		p := tinyJPEG
		if i < len(photos) && photos[i] != nil {
			p = photos[i]
		}
		noErr(t, testApp.AddReceiptPhoto(ctx, who, r.ID, x.ID, app.Upload{Data: p}))
	}
	r, err = testApp.RequestOf(ctx, who, r.ID, "", now)
	noErr(t, err)
	return r
}

func (f *rqFixture) pay(t *testing.T, by *app.User, in app.StaffMoveInput, key string, now time.Time) *app.StaffMove {
	t.Helper()
	m, err := testApp.PayStaff(context.Background(), by, f.s.branchID, in, key, now)
	noErr(t, err)
	return m
}

// B-S24: 小林 borrows 2,000.00, paid from the drawer; claims 350.00
// (230.00 + 120.00), which goes against what he owes ("冲借款"); hands back
// 850.00 in cash (YG-S1 of the design without the fine and the pay day,
// which come later):
//
//	borrowing paid  staff_advance 2,000.00  小林 −2,000.00  store_staff_cash +2,000.00
//	claim approved  staff_expense   350.00  小林 −1,650.00  store_staff_cost   −350.00
//	handed back     staff_receive   850.00  小林   −800.00  store_staff_cash   −850.00
//
// store: cash +1,150.00, cost −350.00, together +800.00 = −小林 (W15);
// the drawer that day: −2,000.00 + 850.00 = −1,150.00.
func TestBalanceSampleStaffAdvance(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	day := f.day(0)
	before, err := a.Reconciliation(ctx, f.s.branchID, nil, day, day)
	noErr(t, err)

	// the owner lets one person owe at most 2,500.00
	s, err := a.RequestSettingsOf(ctx, f.s.branchID)
	noErr(t, err)
	s.AdvanceCap = i64(250000)
	_, err = a.SaveRequestSettings(ctx, f.owner, f.s.branchID, *s)
	noErr(t, err)

	r := f.advance(t, f.lin, 200000, now)
	if r.No[:3] != "JK-" || r.Approver != "owner" || r.Money == nil || r.Money.Asked != 200000 || r.Money.Cap == nil || *r.Money.Cap != 250000 {
		t.Fatalf("the borrowing: %+v money %+v", r, r.Money)
	}
	// only the owner lends the store's money
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, r.ID, "approve", "", now)
	wantCode(t, err, "CANNOT_DECIDE")
	r, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	if r.Status != "approved" || r.Money.ToPay != 200000 || staffDueOf(t, f.s.branchID, f.linID) != 0 {
		t.Fatalf("approved, nothing paid: %+v", r.Money)
	}
	staffChecked(t, "B-S24 approved")
	// asking 600.00 more would make 2,600.00 owed and asked
	_, err = a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "advance",
		Advance: &app.AdvanceAsk{Amount: 60000, Repay: "cash"}}, now)
	wantCode(t, err, "ADVANCE_CAP")

	// paid from the drawer; the same button twice is one payment
	m := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: r.ID, Amount: 200000, Way: "cash"}, "bs24-1", now)
	again := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: r.ID, Amount: 200000, Way: "cash"}, "bs24-1", now)
	if m.Kind != "advance" || m.UserID != f.linID || again.ID != m.ID {
		t.Fatalf("the payment %+v, again %+v", m, again)
	}
	_, err = a.PayStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{RequestID: r.ID, Amount: 1, Way: "cash"}, "bs24-2", now)
	wantCode(t, err, "PAY_TOO_MUCH")
	if d := staffDueOf(t, f.s.branchID, f.linID); d != -200000 {
		t.Fatalf("小林 after the borrowing: %d, hand-worked −2,000.00", d)
	}
	wantBooks(t, "B-S24 borrowing paid", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": 200000})
	staffChecked(t, "B-S24 borrowing paid")
	noErr(t, a.AnswerMoney(ctx, f.lin, m.ID, true, now))

	// the claim: no approving before every receipt has its photo
	bare, err := a.NewRequest(ctx, f.lin, app.RequestInput{BranchID: f.s.branchID, Kind: "expense",
		Expense: &app.ExpenseAsk{Receipts: []app.ReceiptIn{{Amount: 23000, Day: day, Vendor: "菜市场", Category: "food"},
			{Amount: 12000, Day: day, Vendor: "五金店", Category: "supplies"}}}}, now)
	noErr(t, err)
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, bare.ID, "approve", "", now)
	wantCode(t, err, "RECEIPT_PHOTO")
	for _, x := range bare.Receipts {
		noErr(t, a.AddReceiptPhoto(ctx, f.lin, bare.ID, x.ID, app.Upload{Data: tinyJPEG}))
	}
	c, err := a.DecideRequest(ctx, f.mgr, f.s.branchID, bare.ID, "approve", "", now)
	noErr(t, err)
	if c.No[:3] != "BX-" || c.Status != "approved" || c.Amount != 35000 || c.Money.ToPay != 0 || c.Money.MayPay != 35000 || c.Money.Due != -165000 {
		t.Fatalf("the claim against what he owes: %+v money %+v", c, c.Money)
	}
	if d := staffDueOf(t, f.s.branchID, f.linID); d != -165000 {
		t.Fatalf("小林 after the claim: %d, hand-worked −1,650.00", d)
	}
	staffChecked(t, "B-S24 claim approved")

	// handing back: no more than he owes
	_, err = a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.linID, Amount: 170000, Way: "cash"}, "bs24-3", now)
	wantCode(t, err, "NOTHING_OWED")
	back, err := a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.linID, Amount: 85000, Way: "cash"}, "bs24-4", now)
	noErr(t, err)
	if back.Kind != "receive" {
		t.Fatalf("handed back: %+v", back)
	}
	if d := staffDueOf(t, f.s.branchID, f.linID); d != -80000 {
		t.Fatalf("小林 at the end: %d, hand-worked −800.00", d)
	}
	wantBooks(t, "B-S24", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": 115000, "store_staff_cost": -35000})
	staffChecked(t, "B-S24 handed back")

	// the drawer: paid out 2,000.00, handed back 850.00
	rc, err := a.Reconciliation(ctx, f.s.branchID, nil, day, day)
	noErr(t, err)
	if rc.Staff.CashOut != 200000 || rc.Staff.CashIn != 85000 || rc.Staff.CashBack != 0 || rc.Cash.StaffOut != 200000 ||
		rc.Cash.StaffIn != 85000 || rc.Cash.Expected != before.Cash.Expected-115000 {
		t.Fatalf("the reconciliation: staff %+v drawer %+v (before %d)", rc.Staff, rc.Cash, before.Cash.Expected)
	}

	// the accounts: the owner sees them; a manager without the permission
	// does not
	l, err := a.StaffLedgerOf(ctx, f.owner, f.s.branchID)
	noErr(t, err)
	var line *app.LedgerLine
	for i := range l.Lines {
		if l.Lines[i].UserID == f.linID {
			line = &l.Lines[i]
		}
	}
	if line == nil || line.Due != -80000 || line.ToPay != 0 || l.Owed != 80000 || !l.CanPay {
		t.Fatalf("the accounts: %+v", l)
	}
	_, err = a.StaffLedgerOf(ctx, f.mgr, f.s.branchID)
	wantCode(t, err, "FORBIDDEN")
	mine, err := a.MyLedger(ctx, f.lin, f.s.branchID, now)
	noErr(t, err)
	if mine.Due != -80000 || len(mine.Entries) != 3 || mine.Entries[0].Kind != "staff_receive" || mine.Entries[0].Balance != -80000 ||
		mine.Entries[2].Kind != "staff_advance" || mine.Entries[2].RequestNo != r.No || mine.Unconfirmed != 0 {
		t.Fatalf("小林's own account: %+v", mine)
	}
	walletClean(t)
}

// B-S25: 阿成's claim of three receipts, 800.00 + 450.00 + 300.00; the
// manager refuses the 300.00 (the same receipt as an earlier claim) and
// approves 1,250.00, above the store's line of 1,000.00, so it goes on to
// the owner and nothing is booked yet. The owner approves; paid from the
// drawer; 阿成 says he did not get it, the payer undoes it (the cash is
// back in the drawer); paid again by transfer:
//
//	approved   staff_expense 1,250.00  阿成 +1,250.00  store_staff_cost −1,250.00
//	paid cash  staff_pay     1,250.00  阿成      0.00  store_staff_cash +1,250.00
//	undone     staff_reverse 1,250.00  阿成 +1,250.00  store_staff_cash      0.00
//	transfer   staff_pay     1,250.00  阿成      0.00  store_staff_bank +1,250.00
//
// store: cost −1,250.00 + bank +1,250.00 = 0 = −阿成; the drawer that day:
// out 1,250.00, back 1,250.00, net 0.
func TestBalanceSampleStaffClaim(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	day := f.day(0)
	dup := jpegBytes(t, 40, 30)
	// 小林 claimed the same 300.00 at the same shop, with the same photo
	early := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 30000, Day: day, Vendor: "Puregold", Category: "supplies"}}, [][]byte{dup}, now)

	c := f.claim(t, f.cheng, []app.ReceiptIn{{Amount: 80000, Day: day, Vendor: "S&R", Category: "food"},
		{Amount: 45000, Day: f.day(-1), Vendor: "Ace", Category: "repair"},
		{Amount: 30000, Day: day, Vendor: "puregold", Category: "supplies"}}, [][]byte{nil, nil, dup}, now)
	if c.Amount != 155000 {
		t.Fatalf("the claim: %d", c.Amount)
	}
	c, err := a.RequestOf(ctx, f.mgr, c.ID, "", now)
	noErr(t, err)
	if same := c.Receipts[2].Same; len(same) != 1 || same[0] != early.No || len(c.Receipts[0].Same) != 0 {
		t.Fatalf("the same receipt: %+v", c.Receipts)
	}
	// a refused receipt says why
	_, err = a.DecideRequestFull(ctx, f.mgr, f.s.branchID, c.ID, app.DecideInput{Action: "approve",
		Receipts: []app.ReceiptCall{{ID: c.Receipts[2].ID, OK: false}}}, now)
	wantCode(t, err, "VALIDATION")
	c, err = a.DecideRequestFull(ctx, f.mgr, f.s.branchID, c.ID, app.DecideInput{Action: "approve",
		Receipts: []app.ReceiptCall{{ID: c.Receipts[2].ID, OK: false, Note: "和小林那张是同一张"}}}, now)
	noErr(t, err)
	if c.Status != "pending" || c.Approver != "owner" || c.Amount != 125000 || c.CanDecide {
		t.Fatalf("above the line, on to the owner: %+v", c)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("nothing booked before the owner: %d", d)
	}
	staffChecked(t, "B-S25 handed on")
	c, err = a.DecideRequest(ctx, f.owner, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)
	if c.Status != "approved" || c.Amount != 125000 || c.Money.ToPay != 125000 || c.Receipts[2].OK == nil || *c.Receipts[2].OK {
		t.Fatalf("approved: %+v money %+v receipts %+v", c, c.Money, c.Receipts)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 125000 {
		t.Fatalf("阿成 after the claim: %d, hand-worked +1,250.00", d)
	}
	staffChecked(t, "B-S25 approved")

	m := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c.ID, Amount: 125000, Way: "cash"}, "bs25-1", now)
	if m.Kind != "pay" || staffDueOf(t, f.s.branchID, f.chengID) != 0 {
		t.Fatalf("paid: %+v", m)
	}
	staffChecked(t, "B-S25 paid in cash")
	// he did not get it: the payer undoes it, once
	noErr(t, a.AnswerMoney(ctx, f.cheng, m.ID, false, now))
	err = a.CancelMove(ctx, f.cheng, f.s.branchID, m.ID, now)
	if err == nil {
		t.Fatal("the person undid a payment to himself")
	}
	noErr(t, a.CancelMove(ctx, f.mgr, f.s.branchID, m.ID, now))
	noErr(t, a.CancelMove(ctx, f.mgr, f.s.branchID, m.ID, now))
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 125000 {
		t.Fatalf("阿成 after the undoing: %d, hand-worked +1,250.00", d)
	}
	staffChecked(t, "B-S25 undone")
	t2 := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c.ID, Amount: 125000, Way: "bank", Ref: "GCash 0917"}, "bs25-2", now)
	noErr(t, a.AnswerMoney(ctx, f.cheng, t2.ID, true, now))
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("阿成 at the end: %d", d)
	}
	books := staffBooks(t, f.s.branchID)
	// 小林's claim of 300.00 is still waiting: nothing of it is booked
	wantBooks(t, "B-S25", books, map[string]int64{"store_staff_cost": -125000, "store_staff_bank": 125000})
	staffChecked(t, "B-S25 paid by transfer")

	rc, err := a.Reconciliation(ctx, f.s.branchID, nil, day, day)
	noErr(t, err)
	if rc.Staff.CashOut != 125000 || rc.Staff.CashBack != 125000 || rc.Staff.BankOut != 125000 || rc.Cash.StaffOut != 0 ||
		rc.Staff.Count != 2 {
		t.Fatalf("the reconciliation: %+v drawer %+v", rc.Staff, rc.Cash)
	}
	walletClean(t)
}

// B-S26: a claim of someone who owes the store, paid in cash all the same
// (the approver's choice, §7.2), and a borrowing called off before it was
// paid out. 小林 borrows 1,000.00 (paid by the owner from their own
// pocket), claims 200.00 and is paid it from the drawer:
//
//	borrowing  staff_advance 1,000.00  小林 −1,000.00  store_staff_bank +1,000.00
//	claim      staff_expense   200.00  小林   −800.00  store_staff_cost   −200.00
//	paid cash  staff_pay       200.00  小林 −1,000.00  store_staff_cash   +200.00
//
// store: 1,000.00 − 200.00 + 200.00 = 1,000.00 = −小林. A second borrowing
// of 500.00, approved and called off: no journal at all.
func TestBalanceSampleStaffClaimPaidAnyway(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	r := f.advance(t, f.lin, 100000, now)
	_, err := a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	f.pay(t, f.owner, app.StaffMoveInput{RequestID: r.ID, Amount: 100000, Way: "owner"}, "bs26-1", now)
	c := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 20000, Day: f.day(0), Vendor: "7-Eleven", Category: "other"}}, nil, now)
	c, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)
	if c.Money.ToPay != 0 || c.Money.MayPay != 20000 || !c.CanPay {
		t.Fatalf("against what he owes, may be paid all the same: %+v", c.Money)
	}
	// paying what the store does not owe him, outside a request: refused
	_, err = a.PayStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.linID, Amount: 20000, Way: "cash"}, "bs26-2", now)
	wantCode(t, err, "PAY_TOO_MUCH")
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c.ID, Amount: 20000, Way: "cash"}, "bs26-3", now)
	if d := staffDueOf(t, f.s.branchID, f.linID); d != -100000 {
		t.Fatalf("小林: %d, hand-worked −1,000.00", d)
	}
	wantBooks(t, "B-S26", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_bank": 100000, "store_staff_cost": -20000,
		"store_staff_cash": 20000})
	staffChecked(t, "B-S26 paid anyway")

	r2 := f.advance(t, f.lin, 50000, now)
	r2, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r2.ID, "approve", "", now)
	noErr(t, err)
	if !r2.CanDecide || !r2.CanPay {
		t.Fatalf("an approved borrowing not paid: %+v", r2)
	}
	r2, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r2.ID, "revoke", "不借了", now)
	noErr(t, err)
	if r2.Status != "revoked" || r2.CanPay {
		t.Fatalf("called off: %+v", r2)
	}
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, r.ID, "revoke", "", now)
	wantCode(t, err, "INVALID_STATE")
	if d := staffDueOf(t, f.s.branchID, f.linID); d != -100000 {
		t.Fatalf("小林 after calling off: %d", d)
	}
	walletClean(t)
}

// S61 (PRICING_CHECK.md, rule P7): the staff's cash in the shifts' counts.
// Shifts 00:00–16:00 and 16:00–24:00. In the morning 阿成 is paid a
// borrowing of 500.00 and 小林 a claim of 120.00 from the drawer; in the
// evening 小林 says he did not get the 120.00 and it is undone (back in the
// drawer then), 阿成 is paid a second borrowing of 500.00, 小林 a claim of
// 230.00, 阿成 hands back 200.00 in cash and 100.00 by transfer:
//
//	morning  −500.00 − 120.00                    = −620.00
//	evening  +120.00 − 500.00 − 230.00 + 200.00  = −410.00
//	the day                                       = −1,030.00 (= −620.00 − 410.00)
//
// accounts: 阿成 −500.00 − 500.00 + 200.00 + 100.00 = −700.00; 小林 +120.00
// + 230.00 − 230.00 = +120.00 (the 120.00 is owed him again);
// store_staff_cash +500.00 + 500.00 + 230.00 − 200.00 = +1,030.00,
// store_staff_bank −100.00, store_staff_cost −350.00: together +580.00 =
// −(−700.00 + 120.00).
func TestPricingSampleS61_StaffCashInShifts(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	setFeature(t, f.s.branchID, "work_shifts", true)
	ws, err := a.SaveWorkShifts(ctx, f.s.branchID, app.WorkShiftInput{Shifts: []app.WorkShiftEntry{
		{Name: "早班", Start: "00:00", End: "16:00"}, {Name: "晚班", Start: "16:00", End: "00:00"}}}, f.s.staff)
	noErr(t, err)
	day := ws.Now.ShiftDay
	d0, err := time.ParseInLocation("2006-01-02", day, f.loc)
	noErr(t, err)
	at := func(h, m int) time.Time { return d0.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }

	a1 := f.advance(t, f.cheng, 50000, at(9, 0))
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, a1.ID, "approve", "", at(9, 30))
	noErr(t, err)
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: a1.ID, Amount: 50000, Way: "cash"}, "s61-1", at(10, 0))
	c1 := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 12000, Day: day, Vendor: "菜市场", Category: "food"}}, nil, at(10, 30))
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c1.ID, "approve", "", at(10, 40))
	noErr(t, err)
	m1 := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c1.ID, Amount: 12000, Way: "cash"}, "s61-2", at(11, 0))

	noErr(t, a.AnswerMoney(ctx, f.lin, m1.ID, false, at(16, 10)))
	noErr(t, a.CancelMove(ctx, f.mgr, f.s.branchID, m1.ID, at(16, 30)))
	a2 := f.advance(t, f.cheng, 50000, at(16, 40))
	_, err = a.DecideRequest(ctx, f.owner, f.s.branchID, a2.ID, "approve", "", at(16, 50))
	noErr(t, err)
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: a2.ID, Amount: 50000, Way: "cash"}, "s61-3", at(17, 0))
	c2 := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 23000, Day: day, Vendor: "超市", Category: "supplies"}}, nil, at(17, 30))
	_, err = a.DecideRequest(ctx, f.mgr, f.s.branchID, c2.ID, "approve", "", at(17, 40))
	noErr(t, err)
	f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c2.ID, Amount: 23000, Way: "cash"}, "s61-4", at(18, 0))
	_, err = a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.chengID, Amount: 20000, Way: "cash"}, "s61-5", at(20, 0))
	noErr(t, err)
	_, err = a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{UserID: f.chengID, Amount: 10000, Way: "bank", Ref: "BDO"}, "s61-6",
		at(21, 0))
	noErr(t, err)

	r, err := a.ShiftDay(ctx, f.s.branchID, nil, day)
	noErr(t, err)
	want := map[string]int64{"早班": -62000, "晚班": -41000}
	for _, c := range r.Shifts {
		w, ok := want[c.Name]
		if !ok {
			if c.Takings.Staff.Count != 0 {
				t.Fatalf("outside the shifts: %+v", c.Takings.Staff)
			}
			continue
		}
		if got := c.Takings.Cash.StaffIn - c.Takings.Cash.StaffOut; got != w {
			t.Fatalf("%s: the staff's cash %d, hand-worked %d (%+v)", c.Name, got, w, c.Takings.Staff)
		}
	}
	k := r.Total.Takings
	if k.Cash.StaffIn-k.Cash.StaffOut != -103000 || k.Staff.CashOut != 135000 || k.Staff.CashBack != 12000 || k.Staff.CashIn != 20000 ||
		k.Staff.BankIn != 10000 {
		t.Fatalf("the day: %+v drawer %+v", k.Staff, k.Cash)
	}
	shiftsAddUp(t, r)
	rc, err := a.Reconciliation(ctx, f.s.branchID, nil, day, day)
	noErr(t, err)
	if rc.Cash != k.Cash || rc.Staff != k.Staff {
		t.Fatalf("the reconciliation page %+v / %+v, the shift day %+v / %+v", rc.Cash, rc.Staff, k.Cash, k.Staff)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != -70000 {
		t.Fatalf("阿成: %d, hand-worked −700.00", d)
	}
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 12000 {
		t.Fatalf("小林: %d, hand-worked +120.00", d)
	}
	wantBooks(t, "S61", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": 103000, "store_staff_bank": -10000,
		"store_staff_cost": -35000})
	walletClean(t)
}

// The staff's books catch a move changed behind their back (W29, W31) and
// a claim's amount changed (W28, W30).
func TestStaffMoneyCheckCatchesTampering(t *testing.T) {
	f := newRqFixture(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	c := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 10000, Day: f.day(0), Vendor: "店", Category: "food"}}, nil, now)
	_, err := a.DecideRequest(ctx, f.mgr, f.s.branchID, c.ID, "approve", "", now)
	noErr(t, err)
	m := f.pay(t, f.mgr, app.StaffMoveInput{RequestID: c.ID, Amount: 10000, Way: "cash"}, "tamper-1", now)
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
	tamper(t, `UPDATE staff_money_moves SET amount = 9000 WHERE id=$1`, m.ID)
	expect("a move made smaller", "W29", "W31", "W28")
	tamper(t, `UPDATE staff_money_moves SET amount = 10000 WHERE id=$1`, m.ID)
	tamper(t, `UPDATE staff_requests SET amount = 12000 WHERE id=$1`, c.ID)
	expect("a claim made bigger", "W28", "W30")
	tamper(t, `UPDATE staff_requests SET amount = 10000 WHERE id=$1`, c.ID)
	walletClean(t)
}
