package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Fines and bonuses (docs/STAFF_REQUEST_DESIGN.md §8.3, §8.4;
// BALANCE_CHECK.md §2 staff_fine, staff_reward, W35–W36, samples B-S31 and
// B-S32). The numbers below are worked out by hand.

// cashRule is the store's rule a fine stands on.
func (f *rqFixture) cashRule(t *testing.T) int64 {
	t.Helper()
	ids, err := testApp.AddStoreRules(context.Background(), f.owner, f.s.branchID,
		[]app.StoreRuleInput{{Cat: "cash", Body: "收钱当面点清", Level: "written"}})
	noErr(t, err)
	return ids[0]
}

// give sends a fine or a reward at once.
func (f *rqFixture) give(by *app.User, in app.ActionInput, now time.Time) (*app.StaffAction, error) {
	in.Send = true
	if in.Facts == "" {
		in.Facts = "收银少了钱"
	}
	return testApp.NewStaffAction(context.Background(), by, f.s.branchID, in, now)
}

// B-S31: the owner fines 阿成 500.00 in cash on "收钱当面点清"; five days
// to explain (the Philippines). He explains; the owner lessens it to
// 200.00; he hands 200.00 in; the owner revokes it and the drawer gives the
// 200.00 back:
//
//	lessened    staff_fine    200.00  阿成 −200.00  store_staff_fine +200.00
//	handed in   staff_receive 200.00  阿成    0.00  store_staff_cash −200.00
//	revoked     staff_reverse 200.00  阿成 +200.00  store_staff_fine    0.00
//	given back  staff_pay     200.00  阿成    0.00  store_staff_cash    0.00
func TestBalanceSampleFine(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	rule := f.cashRule(t)

	fine, err := f.give(f.owner, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.chengID, RuleID: &rule, Amount: 50000, How: "cash"}, now)
	noErr(t, err)
	if fine.State != "explaining" || fine.No != "FK-0001" || fine.Amount != 50000 || fine.Currency == "" || fine.How != "cash" ||
		fine.ExplainUntil.Sub(*fine.SentAt) != 5*24*time.Hour || pushes(t, f.chengID, "sys.push.jg.fine") != 1 {
		t.Fatalf("sent %+v", fine)
	}
	receive := func(amount int64, key string) (*app.StaffMove, error) {
		return a.ReceiveFromStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{ActionID: fine.ID, Amount: amount, Way: "cash"}, key, now)
	}
	_, err = receive(100, "bs31-0")
	wantCode(t, err, "INVALID_STATE")
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("阿成 explaining: %d", d)
	}
	staffChecked(t, "B-S31 explaining")

	// he explains; lessened, it is less than it was and more than nothing
	_, err = a.ExplainStaffAction(ctx, f.cheng, fine.ID, "那天客人多，找错了钱", now)
	noErr(t, err)
	review := func(amount int64) (*app.StaffAction, error) {
		return a.ReviewStaffAction(ctx, f.owner, f.s.branchID, fine.ID, "lessen", "第一次，少罚一点", amount, now)
	}
	_, err = review(50000)
	wantCode(t, err, "VALIDATION")
	_, err = review(0)
	wantCode(t, err, "VALIDATION")
	v, err := review(20000)
	noErr(t, err)
	if v.State != "effective" || v.Amount != 20000 || v.FromAmount == nil || *v.FromAmount != 50000 || !v.CanCollect ||
		pushes(t, f.chengID, "sys.push.jg.fine_effective") != 1 {
		t.Fatalf("lessened %+v", v)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != -20000 {
		t.Fatalf("阿成 fined: %d, hand-worked −200.00", d)
	}
	wantBooks(t, "B-S31 fined", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_fine": 20000})
	staffChecked(t, "B-S31 fined")

	// handed in: no more than the fine, the same key once
	_, err = receive(20001, "bs31-1")
	wantCode(t, err, "NOTHING_OWED")
	m1, err := receive(20000, "bs31-2")
	noErr(t, err)
	m2, err := receive(20000, "bs31-2")
	noErr(t, err)
	if m1.ID != m2.ID || m1.UserID != f.chengID {
		t.Fatalf("handed in twice: %+v / %+v", m1, m2)
	}
	_, err = receive(1, "bs31-3")
	wantCode(t, err, "NOTHING_OWED")
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("阿成 handed in: %d", d)
	}
	wantBooks(t, "B-S31 handed in", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_fine": 20000, "store_staff_cash": -20000})
	if v, _ = a.StaffActionOf(ctx, f.owner, f.s.branchID, fine.ID, now); v.Moved != 20000 || v.CanCollect {
		t.Fatalf("all in %+v", v)
	}
	staffChecked(t, "B-S31 handed in")

	// revoked: its journal booked back, the money in stays; not twice
	_, err = a.RevokeStaffAction(ctx, f.owner, f.s.branchID, fine.ID, "监控看了，是客人给错了", now)
	noErr(t, err)
	_, err = a.RevokeStaffAction(ctx, f.owner, f.s.branchID, fine.ID, "再撤一次", now)
	wantCode(t, err, "INVALID_STATE")
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 20000 {
		t.Fatalf("阿成 revoked: %d, hand-worked +200.00", d)
	}
	wantBooks(t, "B-S31 revoked", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_cash": -20000})
	staffChecked(t, "B-S31 revoked")

	// the drawer gives it back, no more than the store owes him
	f.pay(t, f.owner, app.StaffMoveInput{UserID: f.chengID, Amount: 20000, Way: "cash"}, "bs31-4", now)
	_, err = a.PayStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{UserID: f.chengID, Amount: 1, Way: "cash"}, "bs31-5", now)
	wantCode(t, err, "PAY_TOO_MUCH")
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("阿成 at the end: %d", d)
	}
	wantBooks(t, "B-S31", staffBooks(t, f.s.branchID), map[string]int64{})
	mine, err := a.MyLedger(ctx, f.cheng, f.s.branchID, now)
	noErr(t, err)
	if len(mine.Entries) != 4 || mine.Entries[3].Kind != "staff_fine" || mine.Entries[3].RequestNo != "FK-0001" ||
		mine.Entries[2].Kind != "staff_receive" || mine.Entries[2].RequestNo != "FK-0001" || mine.Entries[1].Kind != "staff_reverse" {
		t.Fatalf("阿成's account: %+v", mine.Entries)
	}
	staffChecked(t, "B-S31 given back")
	walletClean(t)
}

// B-S32: 老王, a manager without "员工往来", gives 小林 a 300.00 bonus in
// cash: it waits for the owner, who confirms it; paid from the drawer. He
// fines 阿成 150.00 off the pay, keeps it on review: the owner says no. The
// owner fines 阿成 120.00 off the pay and gives 小林 80.00 with it; the
// month's sheet settles both:
//
//	confirmed  staff_reward  300.00  小林 +300.00  store_staff_reward −300.00
//	paid       staff_pay     300.00  小林    0.00  store_staff_cash   +300.00
//	fined      staff_fine    120.00  阿成 −120.00  store_staff_fine   +120.00
//	bonus      staff_reward   80.00  小林  +80.00  store_staff_reward −380.00
//	sheet      staff_payroll 120.00  阿成    0.00  store_staff_payroll −120.00
//	sheet      staff_payroll −80.00  小林    0.00  store_staff_payroll  −40.00
//
// store: −380.00 + 120.00 + 300.00 − 40.00 = 0 = −(小林 + 阿成).
func TestBalanceSampleBonusAndPayroll(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	month := now.In(f.loc).Format("2006-01")
	rule := f.cashRule(t)

	b1, err := f.give(f.mgr, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID, Facts: "一个人顶了两个人的班", Amount: 30000,
		How: "cash"}, now)
	noErr(t, err)
	if b1.State != "confirm" || b1.No != "JL-0001" || b1.CanConfirm || pushes(t, f.linID, "sys.push.jg.bonus") != 0 ||
		pushes(t, f.owner.ID, "sys.push.jg.confirm_ask") != 1 {
		t.Fatalf("waits %+v", b1)
	}
	if n, _ := a.RequestBadge(ctx, f.owner, f.s.branchID); n != 1 {
		t.Fatalf("the owner's badge %d", n)
	}
	if mine, _ := a.MyStaffActionsOf(ctx, f.lin, f.s.branchID, now); len(mine.Items) != 0 {
		t.Fatal("a bonus not confirmed shows to the person")
	}
	_, err = a.MyStaffActionOf(ctx, f.lin, b1.ID, "zh", now)
	wantCode(t, err, "NOT_FOUND")
	// the manager may not confirm it; the owner does
	_, err = a.ConfirmStaffAction(ctx, f.mgr, f.s.branchID, b1.ID, true, "", now)
	wantCode(t, err, "INVALID_STATE")
	staffChecked(t, "B-S32 waiting")
	v, err := a.ConfirmStaffAction(ctx, f.owner, f.s.branchID, b1.ID, true, "", now)
	noErr(t, err)
	if v.State != "effective" || v.ConfirmedBy == "" || !v.CanPay || pushes(t, f.linID, "sys.push.jg.bonus") != 1 {
		t.Fatalf("confirmed %+v", v)
	}
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 30000 {
		t.Fatalf("小林 given: %d, hand-worked +300.00", d)
	}
	staffChecked(t, "B-S32 confirmed")
	_, err = a.PayStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{ActionID: b1.ID, Amount: 30001, Way: "cash"}, "bs32-1", now)
	wantCode(t, err, "PAY_TOO_MUCH")
	// a bonus is paid, not handed in
	_, err = a.ReceiveFromStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{ActionID: b1.ID, Amount: 100, Way: "cash"}, "bs32-2", now)
	wantCode(t, err, "VALIDATION")
	f.pay(t, f.owner, app.StaffMoveInput{ActionID: b1.ID, Amount: 30000, Way: "cash"}, "bs32-3", now)
	if d := staffDueOf(t, f.s.branchID, f.linID); d != 0 {
		t.Fatalf("小林 paid: %d", d)
	}
	wantBooks(t, "B-S32 paid", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_reward": -30000, "store_staff_cash": 30000})
	staffChecked(t, "B-S32 paid")

	// the manager's fine: explained, kept, the owner says no (with why)
	f1, err := f.give(f.mgr, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.chengID, RuleID: &rule, Amount: 15000, How: "payroll"}, now)
	noErr(t, err)
	_, err = a.ExplainStaffAction(ctx, f.cheng, f1.ID, "钱是别人收的", now)
	noErr(t, err)
	v, err = a.ReviewStaffAction(ctx, f.mgr, f.s.branchID, f1.ID, "keep", "", 0, now)
	noErr(t, err)
	if v.State != "confirm" || pushes(t, f.owner.ID, "sys.push.jg.confirm_ask") != 2 {
		t.Fatalf("the manager's fine kept %+v", v)
	}
	_, err = a.ConfirmStaffAction(ctx, f.owner, f.s.branchID, f1.ID, false, "", now)
	wantCode(t, err, "VALIDATION")
	v, err = a.ConfirmStaffAction(ctx, f.owner, f.s.branchID, f1.ID, false, "证据不够", now)
	noErr(t, err)
	if v.State != "revoked" || pushes(t, f.chengID, "sys.push.jg.revoked") != 1 || pushes(t, f.mgr.ID, "sys.push.jg.revoked") != 1 {
		t.Fatalf("said no %+v", v)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("阿成 not fined: %d", d)
	}
	staffChecked(t, "B-S32 said no")

	// the owner's: 阿成 signs (nothing to add), kept; a bonus with the pay
	f2, err := f.give(f.owner, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.chengID, RuleID: &rule, Amount: 12000, How: "payroll"}, now)
	noErr(t, err)
	_, err = a.AckStaffAction(ctx, f.cheng, f2.ID, now)
	noErr(t, err)
	v, err = a.ReviewStaffAction(ctx, f.owner, f.s.branchID, f2.ID, "keep", "", 0, now)
	noErr(t, err)
	if v.State != "effective" || v.CanCollect || v.ConfirmedBy != "" {
		t.Fatalf("the owner's fine %+v", v)
	}
	b2, err := f.give(f.owner, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID, Facts: "顾客表扬", Amount: 8000, How: "payroll"}, now)
	noErr(t, err)
	if b2.State != "effective" || b2.CanPay {
		t.Fatalf("the owner's bonus %+v", b2)
	}
	// with the pay: not in cash
	_, err = a.PayStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{ActionID: b2.ID, Amount: 8000, Way: "cash"}, "bs32-4", now)
	wantCode(t, err, "INVALID_STATE")
	if lin, cheng := staffDueOf(t, f.s.branchID, f.linID), staffDueOf(t, f.s.branchID, f.chengID); lin != 8000 || cheng != -12000 {
		t.Fatalf("before the sheet: 小林 %d, 阿成 %d; hand-worked +80.00, −120.00", lin, cheng)
	}
	wantBooks(t, "B-S32 before the sheet", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_reward": -38000,
		"store_staff_fine": 12000, "store_staff_cash": 30000})
	staffChecked(t, "B-S32 before the sheet")

	// the month's sheet: 阿成's fine off the pay, 小林's bonus with it
	sh, err := a.PayrollSheetOf(ctx, f.owner, f.s.branchID, month, now)
	noErr(t, err)
	lines := map[int64]app.PayrollLine{}
	for _, x := range sh.Lines {
		lines[x.UserID] = x
	}
	lin, cheng := lines[f.linID], lines[f.chengID]
	if cheng.Fines != 12000 || cheng.Deduct != 12000 || cheng.WithPay != 0 || lin.Bonuses != 8000 || lin.WithPay != 8000 || lin.Deduct != 0 ||
		lin.Fines != 0 || cheng.Bonuses != 0 {
		t.Fatalf("the sheet: 小林 %+v / 阿成 %+v", lin, cheng)
	}
	settle := func(user, deduct, with int64, key string) {
		t.Helper()
		_, err := a.SettlePayroll(ctx, f.owner, f.s.branchID, month, app.PayrollInput{UserID: user, Deduct: deduct, WithPay: with}, key, now)
		noErr(t, err)
	}
	settle(f.chengID, 12000, 0, "bs32-5")
	settle(f.linID, 0, 8000, "bs32-6")
	if lin, cheng := staffDueOf(t, f.s.branchID, f.linID), staffDueOf(t, f.s.branchID, f.chengID); lin != 0 || cheng != 0 {
		t.Fatalf("at the end: 小林 %d, 阿成 %d", lin, cheng)
	}
	wantBooks(t, "B-S32", staffBooks(t, f.s.branchID), map[string]int64{"store_staff_reward": -38000, "store_staff_fine": 12000,
		"store_staff_cash": 30000, "store_staff_payroll": -4000})
	staffChecked(t, "B-S32 settled")
	walletClean(t)
}

// Fines per country, who may give and take back fines and bonuses, and
// what a fine or bonus takes.
func TestDisciplineMoneyRules(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	rule := f.cashRule(t)
	fine := func(by *app.User, amount int64, how string) (*app.StaffAction, error) {
		return f.give(by, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.chengID, RuleID: &rule, Amount: amount, How: how}, now)
	}
	// a fine says how much and how; a bonus is not "recorded only"; a
	// bonus stands on no rule
	_, err := fine(f.owner, 0, "cash")
	wantCode(t, err, "VALIDATION")
	_, err = fine(f.owner, 1000, "")
	wantCode(t, err, "VALIDATION")
	_, err = fine(f.owner, 1000, "bank")
	wantCode(t, err, "VALIDATION")
	_, err = f.give(f.owner, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID, Amount: 1000, How: "record"}, now)
	wantCode(t, err, "VALIDATION")
	// warnings and praise carry no money
	p, err := f.give(f.owner, app.ActionInput{Kind: "reward", Level: "praise", UserID: f.linID, Amount: 1000, How: "cash"}, now)
	noErr(t, err)
	if p.Amount != 0 || p.How != "" {
		t.Fatalf("praise with money %+v", p)
	}

	// recorded only: in effect once reviewed, no journal, nothing to hand in
	r, err := fine(f.owner, 0, "record")
	noErr(t, err)
	_, err = a.AckStaffAction(ctx, f.cheng, r.ID, now)
	noErr(t, err)
	r, err = a.ReviewStaffAction(ctx, f.owner, f.s.branchID, r.ID, "keep", "", 0, now)
	noErr(t, err)
	if r.State != "effective" || r.CanCollect {
		t.Fatalf("recorded %+v", r)
	}
	if d := staffDueOf(t, f.s.branchID, f.chengID); d != 0 {
		t.Fatalf("a fine recorded only booked %d", d)
	}

	// the platform turns money off for the Philippines: fines are recorded
	// only, and the law's words show
	_, err = a.SaveDisciplineCountry(ctx, f.owner, "ph", false, "菲律宾劳动法不许从工资里扣罚款。")
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.SaveDisciplineCountry(context.Background(), f.owner, "PH", true, "")
		noErr(t, err)
	})
	_, err = fine(f.owner, 1000, "cash")
	wantCode(t, err, "FINE_NO_MONEY")
	off, err := fine(f.owner, 0, "")
	noErr(t, err)
	if off.How != "record" || off.Amount != 0 {
		t.Fatalf("a fine with money off %+v", off)
	}
	// dropped: nothing left waiting for the reminders of other tests
	_, err = a.AckStaffAction(ctx, f.cheng, off.ID, now)
	noErr(t, err)
	_, err = a.ReviewStaffAction(ctx, f.owner, f.s.branchID, off.ID, "drop", "只是试试", 0, now)
	noErr(t, err)
	mine, err := a.MyStaffActionsOf(ctx, f.cheng, f.s.branchID, now)
	noErr(t, err)
	if mine.Law == nil || mine.Law.FineMoney || !strings.Contains(mine.Law.LawNote, "劳动法") {
		t.Fatalf("the law %+v", mine.Law)
	}
	list, err := a.DisciplineCountries(ctx)
	noErr(t, err)
	var ph *app.DisciplineCountry
	for i := range list {
		if list[i].Country == "PH" {
			ph = &list[i]
		}
	}
	if ph == nil || ph.FineMoney || ph.Stores == 0 {
		t.Fatalf("the countries %+v", list)
	}
	_, err = a.SaveDisciplineCountry(ctx, f.owner, "PHL", true, "")
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveDisciplineCountry(ctx, f.owner, "PH", true, "")
	noErr(t, err)

	// the manager's fine in effect, confirmed: only who decides the
	// staff's money takes it back
	mf, err := fine(f.mgr, 5000, "cash")
	noErr(t, err)
	_, err = a.AckStaffAction(ctx, f.cheng, mf.ID, now)
	noErr(t, err)
	_, err = a.ReviewStaffAction(ctx, f.mgr, f.s.branchID, mf.ID, "keep", "", 0, now)
	noErr(t, err)
	v, err := a.ConfirmStaffAction(ctx, f.owner, f.s.branchID, mf.ID, true, "", now)
	noErr(t, err)
	if v.State != "effective" || v.ConfirmedBy == "" {
		t.Fatalf("confirmed %+v", v)
	}
	if v, _ = a.StaffActionOf(ctx, f.mgr, f.s.branchID, mf.ID, now); v.CanRevoke {
		t.Fatal("the manager may take back money in effect")
	}
	_, err = a.RevokeStaffAction(ctx, f.mgr, f.s.branchID, mf.ID, "算了", now)
	wantCode(t, err, "INVALID_STATE")
	// the manager pays the staff (request.pay): 阿成 hands it in, and the
	// store owing him 0 does not stop it
	_, err = a.ReceiveFromStaff(ctx, f.mgr, f.s.branchID, app.StaffMoveInput{ActionID: mf.ID, Amount: 5000, Way: "cash"}, "dm-1", now)
	noErr(t, err)
	_, err = a.RevokeStaffAction(ctx, f.owner, f.s.branchID, mf.ID, "算了", now)
	noErr(t, err)
	// a manager's bonus taken back before the owner confirms: nobody books,
	// the person is not told
	mb, err := f.give(f.mgr, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID, Facts: "x", Amount: 2000, How: "payroll"}, now)
	noErr(t, err)
	if _, err = a.RevokeStaffAction(ctx, f.mgr, f.s.branchID, mb.ID, "发错人了", now); err != nil {
		t.Fatal(err)
	}
	if pushes(t, f.linID, "sys.push.jg.revoked") != 0 {
		t.Fatal("told of a bonus never seen")
	}
	staffChecked(t, "fines and bonuses")
	walletClean(t)
}

// W35–W36 and W44 catch a fine or bonus changed under the books.
func TestDisciplineMoneyCheckCatchesTampering(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	rule := f.cashRule(t)
	fn, err := f.give(f.owner, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.chengID, RuleID: &rule, Amount: 10000, How: "cash"}, now)
	noErr(t, err)
	_, err = a.AckStaffAction(ctx, f.cheng, fn.ID, now)
	noErr(t, err)
	_, err = a.ReviewStaffAction(ctx, f.owner, f.s.branchID, fn.ID, "keep", "", 0, now)
	noErr(t, err)
	m, err := a.ReceiveFromStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{ActionID: fn.ID, Amount: 6000, Way: "cash"}, "tamper3-1", now)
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
	tamper(t, `UPDATE staff_actions SET amount = 9000 WHERE id=$1`, fn.ID)
	expect("a fine made smaller", "W28", "W35")
	tamper(t, `UPDATE staff_actions SET amount = 10000 WHERE id=$1`, fn.ID)
	tamper(t, `UPDATE staff_actions SET how = 'record' WHERE id=$1`, fn.ID)
	expect("a fine made recorded only", "W35", "W36")
	tamper(t, `UPDATE staff_actions SET how = 'cash' WHERE id=$1`, fn.ID)
	tamper(t, `UPDATE staff_money_moves SET user_id = $2 WHERE id=$1`, m.ID, f.linID)
	expect("handed in by someone else", "W36")
	tamper(t, `UPDATE staff_money_moves SET user_id = $2 WHERE id=$1`, m.ID, f.chengID)
	tamper(t, `UPDATE staff_actions SET currency = 'THB' WHERE id=$1`, fn.ID)
	expect("handed in in another money than the fine's", "W44")
	tamper(t, `UPDATE staff_actions SET currency = 'PHP' WHERE id=$1`, fn.ID)
	walletClean(t)
	tamper(t, `UPDATE staff_actions SET status = 'revoked' WHERE id=$1`, fn.ID)
	expect("revoked without booking back", "W35")
	tamper(t, `UPDATE staff_actions SET status = 'effective' WHERE id=$1`, fn.ID)
	walletClean(t)
}

// B-S36: fines and bonuses keep to the staff's one money (W44, as B-S35 for
// requests). The store is in Manila (PHP). The owner fines 阿成 200.00 in
// cash and keeps a bonus of 100.00 for 小林 as a draft:
//
//	the store moves to Bangkok: refused STAFF_MONEY_OPEN (the fine is out)
//	阿成 signs, kept      staff_fine    200.00 PHP  阿成 PHP −200.00  store_staff_fine PHP +200.00
//	the store moves: refused (阿成 owes, the fine is not handed in)
//	handed in             staff_receive 200.00 PHP  阿成 PHP    0.00  store_staff_cash PHP −200.00
//	the store moves: done, THB (a draft holds nothing)
//	the draft sent        staff_reward  100.00 THB  小林 THB +100.00  store_staff_reward THB −100.00
//	paid in cash          staff_pay     100.00 THB  小林 THB    0.00  store_staff_cash THB +100.00
//
// PHP: 200.00 − 200.00 = 0 = −阿成; THB: −100.00 + 100.00 = 0 = −小林.
// And if the money changed anyway (the old way): a bonus of 50.00 THB in
// effect, the store PHP again; paying it books THB (小林 THB +50.00 → 0),
// nothing in PHP, the store's THB cash +150.00 and reward −150.00.
func TestBalanceSampleFineCurrencyHeld(t *testing.T) {
	f := newRqFixture(t)
	ctx, a, now := context.Background(), testApp, time.Now()
	rule := f.cashRule(t)
	bangkok := app.LocationInput{Lat: 13.7563, Lng: 100.5018, Address: "Bangkok",
		Region: &app.Region{CountryCode: "TH", Country: "Thailand"}}
	cur := func() string {
		b, err := a.BranchByID(ctx, f.s.branchID)
		noErr(t, err)
		return b.Currency
	}
	if cur() != "PHP" {
		t.Fatalf("the store's money: %s", cur())
	}
	fine, err := f.give(f.owner, app.ActionInput{Kind: "fine", Level: "fine", UserID: f.chengID, RuleID: &rule, Amount: 20000, How: "cash"}, now)
	noErr(t, err)
	draft, err := a.NewStaffAction(ctx, f.owner, f.s.branchID, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID,
		Facts: "帮忙盘点到很晚", Amount: 10000, How: "cash"}, now)
	noErr(t, err)
	if fine.Currency != "PHP" || draft.State != "draft" || draft.Currency != "PHP" {
		t.Fatalf("B-S36 written: %+v / %+v", fine, draft)
	}
	_, err = a.SaveLocation(ctx, f.s.branchID, bangkok)
	wantCode(t, err, "STAFF_MONEY_OPEN")
	staffChecked(t, "B-S36 out")

	_, err = a.AckStaffAction(ctx, f.cheng, fine.ID, now)
	noErr(t, err)
	v, err := a.ReviewStaffAction(ctx, f.owner, f.s.branchID, fine.ID, "keep", "", 0, now)
	noErr(t, err)
	if v.State != "effective" {
		t.Fatalf("B-S36 kept %+v", v)
	}
	if d, _ := staffDueIn(t, f.s.branchID, f.chengID, "PHP"); d != -20000 {
		t.Fatalf("B-S36 阿成 %d, hand-worked −200.00", d)
	}
	_, err = a.SaveLocation(ctx, f.s.branchID, bangkok)
	wantCode(t, err, "STAFF_MONEY_OPEN")
	_, err = a.ReceiveFromStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{ActionID: fine.ID, Amount: 20000, Way: "cash"}, "bs36-1", now)
	noErr(t, err)
	if d, _ := staffDueIn(t, f.s.branchID, f.chengID, "PHP"); d != 0 {
		t.Fatalf("B-S36 阿成 handed in: %d", d)
	}
	_, err = a.SaveLocation(ctx, f.s.branchID, bangkok)
	noErr(t, err)
	if cur() != "THB" {
		t.Fatalf("B-S36 moved: %s", cur())
	}
	staffChecked(t, "B-S36 moved")

	sent, err := a.SaveStaffAction(ctx, f.owner, f.s.branchID, draft.ID, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID,
		Facts: "帮忙盘点到很晚", Amount: 10000, How: "cash", Send: true}, now)
	noErr(t, err)
	if sent.State != "effective" || sent.Currency != "THB" {
		t.Fatalf("B-S36 the draft sent: %+v", sent)
	}
	if d, _ := staffDueIn(t, f.s.branchID, f.linID, "THB"); d != 10000 {
		t.Fatalf("B-S36 小林 THB %d, hand-worked +100.00", d)
	}
	m, err := a.PayStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{ActionID: sent.ID, Amount: 10000, Way: "cash"}, "bs36-2", now)
	noErr(t, err)
	if m.Currency != "THB" {
		t.Fatalf("B-S36 paid in %s", m.Currency)
	}
	wantBooks(t, "B-S36", staffBooksIn(t, f.s.branchID), map[string]int64{
		"store_staff_fine PHP": 20000, "store_staff_cash PHP": -20000, "store_staff_reward THB": -10000, "store_staff_cash THB": 10000})
	staffChecked(t, "B-S36 paid")

	// the old way: the money changed under a bonus in effect
	b2, err := f.give(f.owner, app.ActionInput{Kind: "reward", Level: "bonus", UserID: f.linID, Facts: "客人表扬", Amount: 5000, How: "cash"}, now)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET currency='PHP' WHERE id=$1`, f.s.branchID)
	noErr(t, err)
	m, err = a.PayStaff(ctx, f.owner, f.s.branchID, app.StaffMoveInput{ActionID: b2.ID, Amount: 5000, Way: "cash"}, "bs36-3", now)
	noErr(t, err)
	if m.Currency != "THB" {
		t.Fatalf("B-S36 the old way paid in %s, the bonus is THB", m.Currency)
	}
	if d, _ := staffDueIn(t, f.s.branchID, f.linID, "THB"); d != 0 {
		t.Fatalf("B-S36 小林 THB %d", d)
	}
	if d, ok := staffDueIn(t, f.s.branchID, f.linID, "PHP"); ok && d != 0 {
		t.Fatalf("B-S36 小林 PHP %d: the payment went into the other money", d)
	}
	wantBooks(t, "B-S36 the old way", staffBooksIn(t, f.s.branchID), map[string]int64{
		"store_staff_fine PHP": 20000, "store_staff_cash PHP": -20000, "store_staff_reward THB": -15000, "store_staff_cash THB": 15000})
	staffChecked(t, "B-S36 the old way")
	walletClean(t)
}
