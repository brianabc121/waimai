package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Paying suppliers, the third batch's second part (docs/INVENTORY_DESIGN.md
// §9.5, §20.3, §20.4; docs/BALANCE_CHECK.md W37, W40–W43 and sample B-S34;
// docs/PRICING_CHECK.md KC15 and sample KC-S9). The numbers were worked by
// hand.

func (b *buyer) money(t *testing.T, sup int64, in app.SupplierMoveInput) *app.SupplierMove {
	t.Helper()
	in.SupplierID = sup
	m, err := testApp.MoveSupplierMoney(context.Background(), b.owner, b.branchID, in, uniq("m"), b.oa)
	noErr(t, err)
	return m
}

// manager adds a manager at the store and logs them in.
func (b *buyer) manager(t *testing.T) (int64, *app.User) {
	t.Helper()
	name := uniq("mgr")
	id, err := testApp.CreateStaff(context.Background(), b.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "店长", Role: "manager"})
	noErr(t, err)
	return id, userByLogin(t, name)
}

func (b *buyer) accounts(t *testing.T) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	var p, c, k, d int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT
			COALESCE(sum(balance) FILTER (WHERE kind = 'store_purchase'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'store_supplier_cash'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'store_supplier_bank'), 0),
			COALESCE(sum(balance) FILTER (WHERE kind = 'supplier_due'), 0)
		FROM wallet_accounts WHERE branch_id=$1`, b.branchID).Scan(&p, &c, &k, &d))
	out["store_purchase"], out["store_supplier_cash"], out["store_supplier_bank"], out["supplier_due"] = p, c, k, d
	return out
}

// B-S34 (KC-S8, the whole month): 马尼拉乳业, paid by the month.
//
//  1. RK 24 盒 × ₱95 = 2,280.00: owed 2,280.00.
//  2. TG 2 盒 at ₱95 = 190.00: owed 2,090.00.
//  3. RK 24 盒 × ₱98 = 2,352.00: owed 4,442.00. What is owed is the newest
//     receipts': the second 2,352.00 all of it, the first 4,442.00 −
//     2,352.00 = 2,090.00 of its 2,280.00.
//  4. A discount of 4,500.00 is more than is owed: refused. The supplier
//     writes off 42.00: owed 4,400.00; the store's purchases −2,280.00 +
//     190.00 − 2,352.00 + 42.00 = −4,400.00.
//  5. 4,000.00 paid from the drawer by mistake: owed 400.00, the drawer's
//     account +4,000.00.
//  6. Undone: owed 4,400.00, the drawer's account 0. Not twice.
//  7. 4,400.00 by transfer, the two receipts ticked: owed 0, the rest
//     +4,400.00.
//  8. Paid 100.00 too much from the drawer: owed −100.00 (the supplier owes
//     the store); it gives back 100.00 by transfer: owed 0. Giving back
//     1.00 more is refused. The drawer +100.00, the rest 4,400.00 − 100.00
//     = 4,300.00.
//
// The store: purchases −4,400.00 + the drawer 100.00 + the rest 4,300.00 +
// owed 0 = 0. The month's statement: from 0, bought 4,632.00, back 190.00,
// written off 42.00, paid 4,400.00 (4,000.00 − 4,000.00 + 4,400.00 + 100.00
// − 100.00), to 0.
func TestBalanceSampleSupplierPay(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "month", TermsDays: 30,
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"], UnitID: &b.box, Main: true}}})
	receive := func(price int64) *app.StockDoc {
		d, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &dairy, Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 24 * milli, Price: price}}}, uniq("r"), b.oa)
		noErr(t, err)
		return d
	}
	expect := func(step string, want map[string]int64) {
		t.Helper()
		b.books(t, step)
		wantBooks(t, step, b.accounts(t), want)
	}

	rk1 := receive(9500)
	_, err := a.PostReturn(ctx, b.owner, b.branchID, app.ReturnInput{SupplierID: dairy, Lines: []app.ReturnLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Reason: "broken"}}}, uniq("t"), b.oa)
	noErr(t, err)
	rk3 := receive(9800)
	expect("B-S34 3", map[string]int64{"supplier_due": 444200, "store_purchase": -444200})
	book, err := a.SupplierBookOf(ctx, b.branchID, dairy)
	noErr(t, err)
	if len(book.Bills) != 2 || book.Bills[0].No != rk1.No || book.Bills[0].Amount != 228000 || book.Bills[0].Open != 209000 ||
		book.Bills[1].No != rk3.No || book.Bills[1].Open != 235200 || book.Bills[0].Late || book.Bills[0].Soon {
		t.Fatalf("B-S34 3 the open receipts %+v", book.Bills)
	}
	loc, _ := time.LoadLocation("Asia/Manila")
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, b.branchID).Scan(&tz))
	if l, err := time.LoadLocation(tz); err == nil {
		loc = l
	}
	today := time.Now().In(loc)
	if due := today.AddDate(0, 0, 30).Format(time.DateOnly); book.Bills[0].DueOn != due {
		t.Fatalf("B-S34 3 due on %s, want %s", book.Bills[0].DueOn, due)
	}

	// 4. a discount at most what is owed
	_, err = a.MoveSupplierMoney(ctx, b.owner, b.branchID, app.SupplierMoveInput{SupplierID: dairy, Kind: "discount", Amount: 450000},
		uniq("m"), b.oa)
	wantCode(t, err, "SUPPLIER_DISCOUNT_OVER")
	off := b.money(t, dairy, app.SupplierMoveInput{Kind: "discount", Amount: 4200, Note: "抹零"})
	if off.Way != "" || off.Amount != 4200 {
		t.Fatalf("B-S34 4 %+v", off)
	}
	expect("B-S34 4 written off", map[string]int64{"supplier_due": 440000, "store_purchase": -440000})

	// 5. from the drawer by mistake, 6. undone
	wrong := b.money(t, dairy, app.SupplierMoveInput{Kind: "pay", Amount: 400000, Way: "cash", Docs: []int64{rk1.ID}})
	if len(wrong.DocNos) != 1 || wrong.DocNos[0] != rk1.No || !wrong.MayUndo {
		t.Fatalf("B-S34 5 %+v", wrong)
	}
	expect("B-S34 5 paid wrong", map[string]int64{"supplier_due": 40000, "store_purchase": -440000, "store_supplier_cash": 400000})
	u, err := a.UndoSupplierMove(ctx, b.owner, b.branchID, wrong.ID, b.oa)
	noErr(t, err)
	if u.UndoneAt == nil || u.MayUndo {
		t.Fatalf("B-S34 6 %+v", u)
	}
	_, err = a.UndoSupplierMove(ctx, b.owner, b.branchID, wrong.ID, b.oa)
	wantCode(t, err, "INVALID_STATE")
	expect("B-S34 6 undone", map[string]int64{"supplier_due": 440000, "store_purchase": -440000})

	// 7. by transfer, the same key twice is one payment
	in := app.SupplierMoveInput{SupplierID: dairy, Kind: "pay", Amount: 440000, Way: "bank", Ref: "GCash 0917", Docs: []int64{rk1.ID, rk3.ID}}
	key := uniq("m")
	p1, err := a.MoveSupplierMoney(ctx, b.owner, b.branchID, in, key, b.oa)
	noErr(t, err)
	p2, err := a.MoveSupplierMoney(ctx, b.owner, b.branchID, in, key, b.oa)
	noErr(t, err)
	if p1.ID != p2.ID {
		t.Fatal("B-S34 7 paid twice for one key")
	}
	expect("B-S34 7 paid", map[string]int64{"store_purchase": -440000, "store_supplier_bank": 440000})
	if book, err = a.SupplierBookOf(ctx, b.branchID, dairy); err != nil || len(book.Bills) != 0 || book.Due != 0 {
		t.Fatalf("B-S34 7 nothing owed: %+v %v", book, err)
	}

	// 8. too much, given back
	b.money(t, dairy, app.SupplierMoveInput{Kind: "pay", Amount: 10000, Way: "cash"})
	_, err = a.MoveSupplierMoney(ctx, b.owner, b.branchID, app.SupplierMoveInput{SupplierID: dairy, Kind: "refund", Amount: 10001, Way: "bank"},
		uniq("m"), b.oa)
	wantCode(t, err, "SUPPLIER_REFUND_OVER")
	_, err = a.MoveSupplierMoney(ctx, b.owner, b.branchID, app.SupplierMoveInput{SupplierID: dairy, Kind: "refund", Amount: 100, Way: "owner"},
		uniq("m"), b.oa)
	wantCode(t, err, "VALIDATION")
	b.money(t, dairy, app.SupplierMoveInput{Kind: "refund", Amount: 10000, Way: "bank"})
	_, err = a.MoveSupplierMoney(ctx, b.owner, b.branchID, app.SupplierMoveInput{SupplierID: dairy, Kind: "refund", Amount: 100, Way: "cash"},
		uniq("m"), b.oa)
	wantCode(t, err, "SUPPLIER_REFUND_OVER")
	expect("B-S34 8 given back", map[string]int64{"store_purchase": -440000, "store_supplier_cash": 10000, "store_supplier_bank": 430000})

	day := today.Format(time.DateOnly)
	st, err := a.SupplierStatementOf(ctx, b.branchID, dairy, day, day)
	noErr(t, err)
	if st.Opening != 0 || st.Closing != 0 || st.Bought != 463200 || st.Back != 19000 || st.Off != 4200 || st.Paid != 440000 ||
		len(st.Entries) != 9 || st.Entries[0].Kind != "supplier_bill" || st.Entries[0].Balance != 228000 {
		t.Fatalf("B-S34 the statement %+v", st)
	}

	// only within 7 days
	_, err = a.DB.Exec(ctx, `UPDATE supplier_moves SET created_at = now() - interval '8 days' WHERE id=$1`, p1.ID)
	noErr(t, err)
	_, err = a.UndoSupplierMove(ctx, b.owner, b.branchID, p1.ID, b.oa)
	wantCode(t, err, "SUPPLIER_UNDO_LATE")
	// not on the workbench
	_, work, err := a.LoginTo(ctx, b.ownerName, "password1", app.EntryWork)
	noErr(t, err)
	_, err = a.MoveSupplierMoney(ctx, work, b.branchID, app.SupplierMoveInput{SupplierID: dairy, Kind: "pay", Amount: 100, Way: "cash"},
		uniq("m"), b.oa)
	wantCode(t, err, "FORBIDDEN")
	walletClean(t)
}

// KC-S9 (PRICING_CHECK.md, rule KC15): the suppliers' cash in the shifts'
// counts. Shifts 00:00–16:00 and 16:00–24:00.
//
//	09:00 the market's greens 600.00, paid on the spot from the drawer
//	11:00 2 kg back to the market, it takes them back at 60.00 (owes the store 60.00)
//	12:00 100.00 paid to the dairy from the drawer by mistake
//	17:00 that undone: back in the drawer now
//	18:20 the market's greens 850.00, paid on the spot from the drawer
//	19:05 the market gives back its 60.00 in cash
//	20:00 the dairy's milk 2,280.00, 1,000.00 of it by transfer (not the drawer)
//
//	morning  −600.00 − 100.00            = −700.00
//	evening  +100.00 − 850.00 + 60.00    = −690.00
//	the day  −1,390.00 = −(600.00 + 850.00 − 60.00), the drawer's account
//
// Paid out 1,550.00 less 100.00 undone = 1,450.00; given back 60.00;
// listed by transfer 1,000.00.
func TestPricingSampleKCS9_SupplierCashInShifts(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	setFeature(t, b.branchID, "work_shifts", true)
	ws, err := a.SaveWorkShifts(ctx, b.branchID, app.WorkShiftInput{Shifts: []app.WorkShiftEntry{
		{Name: "早班", Start: "00:00", End: "16:00"}, {Name: "晚班", Start: "16:00", End: "00:00"}}}, b.staff)
	noErr(t, err)
	day := ws.Now.ShiftDay
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, b.branchID).Scan(&tz))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	d0, err := time.ParseInLocation(time.DateOnly, day, loc)
	noErr(t, err)
	at := func(h, m int) time.Time { return d0.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	sups, err := a.Suppliers(ctx, b.owner, b.branchID, false, time.Now())
	noErr(t, err)
	var market int64
	for _, s := range sups {
		if s.Market {
			market = s.ID
		}
	}
	dairy := b.supplier(t, app.SupplierInput{Name: "Dairy", Terms: "month", TermsDays: 30})
	moved := func(m int64, when time.Time) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE supplier_moves SET created_at=$2 WHERE id=$1`, m, when)
		noErr(t, err)
	}
	lastMove := func() int64 {
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT max(id) FROM supplier_moves WHERE branch_id=$1`, b.branchID).Scan(&id))
		return id
	}
	greens := func(amount int64, when time.Time) {
		t.Helper()
		d, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &market, Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["rice"], UnitQty: 10000 * milli, Amount: &amount}}, Pay: &app.ReceiptPay{Way: "cash", Amount: amount}},
			uniq("r"), b.oa)
		noErr(t, err)
		if *d.Paid != amount {
			t.Fatalf("paid on the spot %d", *d.Paid)
		}
		moved(lastMove(), when)
	}
	greens(60000, at(9, 0))
	_, err = a.PostReturn(ctx, b.owner, b.branchID, app.ReturnInput{SupplierID: market, Lines: []app.ReturnLineInput{
		{StockItemID: b.ids["rice"], UnitQty: 2000 * milli, Bill: i64p(6000), Reason: "quality"}}}, uniq("t"), b.oa)
	noErr(t, err)
	wrong := b.money(t, dairy, app.SupplierMoveInput{Kind: "pay", Amount: 10000, Way: "cash"})
	moved(wrong.ID, at(12, 0))
	_, err = a.UndoSupplierMove(ctx, b.owner, b.branchID, wrong.ID, b.oa)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE supplier_moves SET undone_at=$2 WHERE id=$1`, wrong.ID, at(17, 0))
	noErr(t, err)
	greens(85000, at(18, 20))
	back := b.money(t, market, app.SupplierMoveInput{Kind: "refund", Amount: 6000, Way: "cash"})
	moved(back.ID, at(19, 5))
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &dairy, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 24 * milli, Price: 9500}}, Pay: &app.ReceiptPay{Way: "bank", Amount: 100000, Ref: "BPI"}},
		uniq("r"), b.oa)
	noErr(t, err)
	moved(lastMove(), at(20, 0))

	r, err := a.ShiftDay(ctx, b.branchID, nil, day)
	noErr(t, err)
	want := map[string]int64{"早班": -70000, "晚班": -69000}
	for _, c := range r.Shifts {
		w, ok := want[c.Name]
		if !ok {
			if c.Takings.Suppliers.Count != 0 {
				t.Fatalf("outside the shifts: %+v", c.Takings.Suppliers)
			}
			continue
		}
		k := c.Takings.Cash
		if got := k.SupplierIn - k.SupplierOut; got != w {
			t.Fatalf("%s: the suppliers' cash %d, hand-worked %d (%+v)", c.Name, got, w, c.Takings.Suppliers)
		}
	}
	k := r.Total.Takings
	if k.Cash.SupplierIn-k.Cash.SupplierOut != -139000 || k.Suppliers.PayCash != 155000 || k.Suppliers.PayBack != 10000 ||
		k.Cash.SupplierOut != 145000 || k.Cash.SupplierIn != 6000 || k.Suppliers.PayBank != 100000 || k.Suppliers.Count != 5 {
		t.Fatalf("the day: %+v drawer %+v", k.Suppliers, k.Cash)
	}
	shiftsAddUp(t, r)
	rc, err := a.Reconciliation(ctx, b.branchID, nil, day, day)
	noErr(t, err)
	if rc.Cash != k.Cash || rc.Suppliers != k.Suppliers {
		t.Fatalf("the reconciliation page %+v / %+v, the shift day %+v / %+v", rc.Cash, rc.Suppliers, k.Cash, k.Suppliers)
	}
	b.books(t, "KC-S9")
	if got := b.accounts(t); got["store_supplier_cash"] != 139000 || got["store_supplier_bank"] != 100000 {
		t.Fatalf("KC-S9 the store's accounts %v", got)
	}
}

// A month's supplier's receipts are told of 3 days before they fall due,
// once each; a receipt paid is not; a supplier paid on the spot never is.
func TestSupplierDueTold(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "Due Co", Terms: "month", TermsDays: 30})
	rk := func(amount int64, daysAgo int) *app.StockDoc {
		d, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["lid"], UnitQty: 100 * milli, Amount: &amount}}}, uniq("r"), b.oa)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE stock_docs SET created_at = now() - make_interval(days => $2) WHERE id=$1`, d.ID, daysAgo)
		noErr(t, err)
		return d
	}
	old := rk(5000, 29)
	fresh := rk(3000, 1)
	now := time.Now()
	_, err := a.StockDailyAt(ctx, now)
	noErr(t, err)
	if n := pushes(t, b.owner.ID, "sys.push.kc.due"); n != 1 {
		t.Fatalf("told %d times, want once", n)
	}
	_, err = a.StockDailyAt(ctx, now)
	noErr(t, err)
	if n := pushes(t, b.owner.ID, "sys.push.kc.due"); n != 1 {
		t.Fatalf("told again: %d", n)
	}
	var told1, told2 *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT due_told_at FROM stock_docs WHERE id=$1), (SELECT due_told_at FROM stock_docs WHERE id=$2)`,
		old.ID, fresh.ID).Scan(&told1, &told2))
	if told1 == nil || told2 != nil {
		t.Fatalf("told of the old one only: %v %v", told1, told2)
	}
	sups, err := a.Suppliers(ctx, b.owner, b.branchID, false, now)
	noErr(t, err)
	for _, s := range sups {
		if s.ID == sup && (s.DueSoon != 5000 || s.DueLate != 0 || *s.Due != 8000) {
			t.Fatalf("the supplier's dues %+v", s)
		}
	}
	// a month on, the newer one: paid, so nothing is told
	b.money(t, sup, app.SupplierMoveInput{Kind: "pay", Amount: 8000, Way: "bank"})
	_, err = a.StockDailyAt(ctx, now.Add(29*24*time.Hour))
	noErr(t, err)
	if n := pushes(t, b.owner.ID, "sys.push.kc.due"); n != 1 {
		t.Fatalf("a paid receipt told: %d", n)
	}
	b.books(t, "due told")
}

// What a staff purchase bought is taken in with it (一并入库): no supplier,
// no bill (the money is the purchase's), once; a correction keeps it.
func TestStockReceiveStaffPurchase(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	_, mgr := b.manager(t)
	r, err := a.NewRequest(ctx, mgr, app.RequestInput{BranchID: b.branchID, Kind: "purchase", Title: "鸡蛋",
		Purchase: &app.PurchaseAsk{Amount: 20000, How: "self", Vendor: "菜市场"}}, now)
	noErr(t, err)
	in := app.ReceiptInput{StaffRequestID: &r.ID, Lines: []app.ReceiptLineInput{{StockItemID: b.ids["lid"], UnitQty: 100 * milli, Amount: i64p(18000)}}}
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, in, uniq("r"), b.oa)
	wantCode(t, err, "VALIDATION") // not approved yet
	_, err = a.DecideRequest(ctx, b.owner, b.branchID, r.ID, "approve", "", now)
	noErr(t, err)
	waiting := func() int {
		ps, err := a.StaffPurchases(ctx, b.owner, b.branchID)
		noErr(t, err)
		n := 0
		for _, p := range ps {
			if p.ID == r.ID {
				n++
			}
		}
		return n
	}
	if waiting() != 1 {
		t.Fatal("the approved purchase is not waiting to be taken in")
	}
	// on the workbench only one's own
	_, work, err := a.LoginTo(ctx, b.ownerName, "password1", app.EntryWork)
	noErr(t, err)
	if ps, err := a.StaffPurchases(ctx, work, b.branchID); err != nil || len(ps) != 0 {
		t.Fatalf("another's purchase on the workbench: %+v %v", ps, err)
	}
	_, err = a.PostReceipt(ctx, work, b.branchID, in, uniq("r"), b.oa)
	wantCode(t, err, "VALIDATION")
	d, err := a.PostReceipt(ctx, b.owner, b.branchID, in, uniq("r"), b.oa)
	noErr(t, err)
	if waiting() != 0 {
		t.Fatal("taken in, still waiting")
	}
	if d.StaffRequestID == nil || *d.StaffRequestID != r.ID || !strings.HasPrefix(d.SupplierName, "CG-") || d.SupplierID != nil {
		t.Fatalf("taken in with the purchase %+v", d)
	}
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, in, uniq("r"), b.oa)
	wantCode(t, err, "PURCHASE_TAKEN_IN")
	sup := b.supplier(t, app.SupplierInput{Name: "X", Terms: "cash"})
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{StaffRequestID: &r.ID, SupplierID: &sup, Lines: in.Lines}, uniq("r"), b.oa)
	wantCode(t, err, "VALIDATION")
	fixed, err := a.CorrectReceipt(ctx, b.owner, b.branchID, d.ID, app.ReceiptInput{Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["lid"], UnitQty: 100 * milli, Amount: i64p(17500)}}}, uniq("f"), b.oa)
	noErr(t, err)
	if fixed.StaffRequestID == nil || *fixed.StaffRequestID != r.ID {
		t.Fatalf("the correction keeps the purchase %+v", fixed)
	}
	if acc := b.accounts(t); acc["supplier_due"] != 0 || acc["store_purchase"] != 0 {
		t.Fatalf("a purchase's goods owe no supplier: %v", acc)
	}
	b.books(t, "taken in with a purchase")
}

// 让员工去买: the person gets a push that opens the purchase form filled in;
// never the owner.
func TestAskToBuy(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	mid, _ := b.manager(t)
	people, err := a.BuyPeople(ctx, b.branchID)
	noErr(t, err)
	found := false
	for _, p := range people {
		found = found || p.UserID == mid
		if p.Role == "owner" {
			t.Fatalf("the owner listed: %+v", people)
		}
	}
	if !found {
		t.Fatalf("the manager not listed: %+v", people)
	}
	noErr(t, a.AskToBuy(ctx, b.owner, b.branchID, app.BuyAskInput{UserID: mid, Title: "青菜 2 kg", Amount: 12000, Vendor: "菜市场"}))
	if pushes(t, mid, "sys.push.kc.buy") != 1 {
		t.Fatal("no push")
	}
	var link string
	noErr(t, a.DB.QueryRow(ctx, `SELECT payload->'message'->>'url' FROM jobs WHERE kind='push' AND (payload->>'user_id')::bigint=$1
		ORDER BY id DESC LIMIT 1`, mid).Scan(&link))
	if !strings.HasPrefix(link, "/work?") || !strings.Contains(link, "buy=1") || !strings.Contains(link, "amount=12000") {
		t.Fatalf("the link %s", link)
	}
	err = a.AskToBuy(ctx, b.owner, b.branchID, app.BuyAskInput{UserID: b.owner.ID, Title: "x"})
	wantCode(t, err, "BUY_PERSON")
}

// The checks catch money moved that does not add up: an amount changed
// (W37, W41, W42), a payment undone by hand (W41), a ticked receipt of
// another supplier (W43).
func TestSupplierMoveChecksCatchTampering(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "Tamper Pay", Terms: "month", TermsDays: 15})
	other := b.supplier(t, app.SupplierInput{Name: "Other", Terms: "cash"})
	rk, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 1000 * milli, Amount: i64p(9500)}}}, uniq("r"), b.oa)
	noErr(t, err)
	ro, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &other, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 100 * milli, Amount: i64p(950)}}}, uniq("r"), b.oa)
	noErr(t, err)
	pay := b.money(t, sup, app.SupplierMoveInput{Kind: "pay", Amount: 5000, Way: "cash", Docs: []int64{rk.ID}})
	b.books(t, "before")
	bad := func(what, rule string, change, undo string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, change, args...)
		noErr(t, err)
		msgs, err := a.CheckWallet(ctx)
		noErr(t, err)
		if all := strings.Join(msgs, "\n"); !strings.Contains(all, rule) {
			t.Fatalf("%s: %s not caught\n%s", what, rule, all)
		}
		_, err = a.DB.Exec(ctx, undo, args...)
		noErr(t, err)
	}
	bad("the amount changed", "W41", `UPDATE supplier_moves SET amount = amount + 1 WHERE id=$1`, `UPDATE supplier_moves SET amount = amount - 1 WHERE id=$1`, pay.ID)
	bad("the amount changed", "W42", `UPDATE supplier_moves SET amount = amount + 1 WHERE id=$1`, `UPDATE supplier_moves SET amount = amount - 1 WHERE id=$1`, pay.ID)
	bad("the amount changed", "W37", `UPDATE supplier_moves SET amount = amount + 1 WHERE id=$1`, `UPDATE supplier_moves SET amount = amount - 1 WHERE id=$1`, pay.ID)
	bad("the way changed", "W42", `UPDATE supplier_moves SET way = 'bank' WHERE id=$1`, `UPDATE supplier_moves SET way = 'cash' WHERE id=$1`, pay.ID)
	bad("undone by hand", "W41", `UPDATE supplier_moves SET undone_at = now(), undo_journal = journal_id WHERE id=$1`,
		`UPDATE supplier_moves SET undone_at = NULL, undo_journal = NULL WHERE id=$1`, pay.ID)
	bad("another's receipt ticked", "W43", `UPDATE supplier_moves SET docs = ARRAY[$2::bigint] WHERE id=$1 AND $3::bigint > 0`,
		`UPDATE supplier_moves SET docs = ARRAY[$3::bigint] WHERE id=$1 AND $2::bigint > 0`, pay.ID, ro.ID, rk.ID)
	b.books(t, "after")
}

// Paid on the spot as the goods came in, and the money back on the spot as
// one goes back: 10 boxes at 95.00 paid from the drawer, owed 0, the drawer
// 950.00; one box back at its last price 95.00, all of it back into the
// drawer: owed 0, the drawer 950.00 − 95.00 = 855.00, purchases −855.00.
func TestStockReturnMoneyBackAll(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "现结干货", Terms: "cash"})
	rk, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Pay: &app.ReceiptPay{Way: "cash", Amount: 95000},
		Lines: []app.ReceiptLineInput{{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 10 * milli, Price: 9500}}}, uniq("r"), b.oa)
	noErr(t, err)
	if rk.Paid == nil || *rk.Paid != 95000 {
		t.Fatalf("paid on the spot %+v", rk.Paid)
	}
	wantBooks(t, "paid", b.accounts(t), map[string]int64{"store_purchase": -95000, "store_supplier_cash": 95000})
	_, err = a.PostReturn(ctx, b.owner, b.branchID, app.ReturnInput{SupplierID: sup, Refund: &app.ReceiptPay{Way: "cash"},
		Lines: []app.ReturnLineInput{{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 1 * milli, Reason: "broken"}}}, uniq("t"), b.oa)
	noErr(t, err)
	wantBooks(t, "back", b.accounts(t), map[string]int64{"store_purchase": -85500, "store_supplier_cash": 85500})
	b.books(t, "money back all")
	walletClean(t)
}
