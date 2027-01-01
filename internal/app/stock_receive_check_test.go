package app_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Taking goods in as the delivery note says (docs/INVENTORY_FORM_DESIGN.md
// §5–§7, the first batch): a price is never left at nothing unless the line
// is given for nothing (KC16), what came short and what was refused are kept
// apart, and a workbench person may pay a supplier paid on the spot from the
// drawer up to the owner's line (BALANCE_CHECK.md W53). The numbers below
// were worked by hand.

// KC-S21: straws given for nothing.
//
//  1. RK 1,000 pc for ₱300.00: the book 1,000 pc 300.00, the last price
//     300.00 for 1,000 (₱0.30 a piece).
//  2. 500 pc with no price and not marked given: refused (PRICE_REQUIRED),
//     nothing moves; given for nothing with a price: refused.
//  3. 500 pc given for nothing (送的): in at 0.00, the book 1,500 pc 300.00
//     (₱0.20 a piece on average); the last price stays 300.00 for 1,000.
//  4. 300 pc used: out at 300 × 300.00 ÷ 1,500 = 60.00; the book 1,200 pc
//     240.00.
//  5. 1,500 pc used: 1,200 at 240.00 and 300 past zero at the last price
//     ₱0.30 = 90.00, out 240.00 + 90.00 = 330.00; the book −300 pc −90.00.
//  6. 500 pc given for nothing again: in at 0.00 makes the book 200 pc,
//     made good at the price of what came in (0): the book 200 pc 0.00, a
//     cost adjustment of +90.00; the last price still 300.00 for 1,000.
//  7. RK 1,000 pc for ₱280.00: the book 1,200 pc 280.00, the last price
//     280.00 for 1,000.
func TestStockSampleKCS21_GiftAndPrice(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	straw := s.ids["straw"]
	last := func(step string, amt, qty int64) {
		t.Helper()
		var la, lq int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT last_amt, last_qty FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`,
			s.branchID, straw).Scan(&la, &lq))
		if la != amt || lq != qty {
			t.Fatalf("%s: the last price %d for %d, want %d for %d", step, la, lq, amt, qty)
		}
	}
	book := func(step string, q, amt int64) {
		t.Helper()
		if gq, ga := s.level(t, "straw"); gq != q || ga != amt {
			t.Fatalf("%s: straws %d / %d, want %d / %d", step, gq, ga, q, amt)
		}
		s.clean(t, step)
	}
	use := func(n int64) int64 {
		t.Helper()
		rs, err := a.WasteReasons(ctx, s.branchID, false)
		noErr(t, err)
		var reason int64
		for _, r := range rs {
			if r.Code == "use" {
				reason = r.ID
			}
		}
		w, err := a.CreateWaste(ctx, nil, s.branchID, app.WasteInput{ReasonID: reason,
			Lines: []app.WasteLineInput{{StockItemID: straw, UnitQty: n * milli}}}, uniq("w"), sys)
		noErr(t, err)
		return *w.Total
	}

	s.receive(t, "straw", 1000, 30000)
	book("1. bought", 1000*milli, 30000)
	last("1. bought", 30000, 1000*milli)

	_, err := a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: s.ids["tea"], UnitQty: 100 * milli, Price: 8},
		{StockItemID: straw, UnitQty: 500 * milli}}}, uniq("r"), sys)
	wantCode(t, err, "PRICE_REQUIRED")
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Details.(map[string]any)["line"] != 1 {
		t.Fatalf("the line without a price: %+v", err)
	}
	_, err = a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: straw, UnitQty: 500 * milli, Price: 30, Gift: true}}}, uniq("r"), sys)
	wantCode(t, err, "VALIDATION")
	book("2. refused", 1000*milli, 30000)

	d, err := a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: straw, UnitQty: 500 * milli, Gift: true}}}, uniq("r"), sys)
	noErr(t, err)
	if !d.Lines[0].Gift || *d.Lines[0].Amount != 0 || *d.Total != 0 {
		t.Fatalf("given for nothing %+v", d.Lines[0])
	}
	book("3. given", 1500*milli, 30000)
	last("3. given", 30000, 1000*milli)

	if out := use(300); out != 6000 {
		t.Fatalf("4. used at %d, want 6000", out)
	}
	book("4. used", 1200*milli, 24000)
	if out := use(1500); out != 33000 {
		t.Fatalf("5. used at %d, want 33000", out)
	}
	book("5. below zero", -300*milli, -9000)

	d, err = a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: straw, UnitQty: 500 * milli, Gift: true}}}, uniq("r"), sys)
	noErr(t, err)
	var adj int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM stock_moves WHERE doc_id=$1 AND kind='cost_adjust'`, d.ID).Scan(&adj))
	if adj != 9000 {
		t.Fatalf("6. the cost adjustment %d, want 9000", adj)
	}
	book("6. given below zero", 200*milli, 0)
	last("6. given below zero", 30000, 1000*milli)

	s.receive(t, "straw", 1000, 28000)
	book("7. bought again", 1200*milli, 28000)
	last("7. bought again", 28000, 1000*milli)

	// written wrong by hand: a gift that cost something is caught (KC16)
	// (inside a transaction rolled back: the store's books stay right)
	bad, err := a.CheckStockTampered(ctx, s.branchID, `INSERT INTO stock_moves (branch_id, stock_item_id, kind, qty, amount, gift) VALUES ($1, $2, 'receive', 1000, 5, true)`,
		s.branchID, straw)
	noErr(t, err)
	if len(bad) != 1 || !strings.Contains(bad[0], "KC16") {
		t.Fatalf("the tampered gift: %v", bad)
	}
	bad, err = a.CheckStock(ctx, s.branchID)
	noErr(t, err)
	if len(bad) != 0 {
		t.Fatalf("after the rollback: %v", bad)
	}
	_, err = a.DB.Exec(ctx, `UPDATE stock_doc_lines SET amount = 1 WHERE doc_id = $1`, d.ID)
	wantDBCheck(t, err, "stock_doc_lines_gift")
}

// worker is a workbench person of the test store, ticked for the stock,
// signed in to the workbench.
func (b *buyer) worker(t *testing.T, limit int64) (*app.User, app.Actor) {
	t.Helper()
	ctx, a := context.Background(), testApp
	name := uniq("w")
	wid, err := a.CreateStaff(ctx, b.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "阿明", Role: "staff"})
	noErr(t, err)
	allActs := slices.Clone(app.StockActs)
	noErr(t, a.UpdateStaff(ctx, b.branchID, wid, app.StaffPatch{StockActs: &allActs}, b.owner))
	if limit > 0 {
		noErr(t, a.UpdateStaff(ctx, b.branchID, wid, app.StaffPatch{StockPayLimit: &limit}, b.owner))
	}
	_, u, err := a.LoginTo(ctx, name, "password1", app.EntryWork)
	noErr(t, err)
	return u, app.Actor{Type: "staff", ID: wid}
}

func (b *buyer) photo(t *testing.T, u *app.User, what string) int64 {
	t.Helper()
	id, err := testApp.AddStockPhoto(context.Background(), u, b.branchID, fakeJPEG(what))
	noErr(t, err)
	return id
}

// B-S41 and B-S42: 鸿发干货 is paid on the spot.
//
// B-S41, a receipt with goods given for nothing: 生珍珠 2 袋 × ₱120 =
// 240.00, 黑糖 1 袋 ₱115.00, 吸管 1 包 送的 (0.00): supplier_bill 355.00,
// the supplier is owed 355.00; the straws come in at 0.
//
// B-S42, 阿明 pays it from the drawer on the workbench (his line ₱2,000):
// the bill 355.00 then supplier_pay 355.00 from the drawer: owed 0.00,
// store_supplier_cash +355.00 (paid out of the drawer), the store's
// purchases −355.00; the day's drawer is short 355.00 (KC15). Refused, and
// nothing booked: paying from the drawer without the tick, without a photo
// of the receipt, by transfer, other than the whole receipt (₱300.00), more
// than the line (a line of ₱300.00), a supplier paid by the month. The same
// key gives back the same receipt: paid once.
func TestBalanceSampleStaffPaysOnTheSpot(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	setFeature(t, b.branchID, "work_shifts", true)
	ws, err := a.SaveWorkShifts(ctx, b.branchID, app.WorkShiftInput{Shifts: []app.WorkShiftEntry{
		{Name: "早班", Start: "00:00", End: "12:00"}, {Name: "晚班", Start: "12:00", End: "00:00"}}}, b.staff)
	noErr(t, err)
	day := ws.Now.ShiftDay
	hf := b.supplier(t, app.SupplierInput{Name: "鸿发干货", Terms: "cash"})
	dairy := b.supplier(t, app.SupplierInput{Name: "Dairy", Terms: "month", TermsDays: 30})
	_, err = a.SaveStockItem(ctx, b.branchID, b.ids["rawPearl"], app.StockItemInput{Class: "raw", Name: "t-rawPearl", Unit: "g",
		Units: []app.StockUnit{{Name: "袋", Factor: 1000 * milli, BuyDefault: true}}}, b.oa)
	noErr(t, err)
	var pearlBag int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM stock_units WHERE stock_item_id=$1`, b.ids["rawPearl"]).Scan(&pearlBag))
	lines := func() []app.ReceiptLineInput {
		return []app.ReceiptLineInput{
			{StockItemID: b.ids["rawPearl"], UnitID: &pearlBag, UnitQty: 2 * milli, Price: 12000},
			{StockItemID: b.ids["sugar"], UnitQty: 1000 * milli, Amount: i64p(11500)},
			{StockItemID: b.ids["straw"], UnitQty: 100 * milli, Gift: true}}
	}
	cash := func() int64 {
		var v int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0) FROM wallet_accounts WHERE kind='store_supplier_cash' AND branch_id=$1`,
			b.branchID).Scan(&v))
		return v
	}

	// B-S41 in the back office, by the month's supplier: owed what is not given
	rk, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &dairy, Lines: lines()}, uniq("r"), b.oa)
	noErr(t, err)
	if *rk.Total != 35500 || !rk.Lines[2].Gift || *rk.Lines[2].Amount != 0 {
		t.Fatalf("B-S41 the receipt %+v", rk)
	}
	if d := b.dues(t)[dairy]; d != 35500 {
		t.Fatalf("B-S41 owed %d, want 35500", d)
	}
	if q, amt := b.level(t, "straw"); q != 100*milli || amt != 0 {
		t.Fatalf("B-S41 straws %d / %d", q, amt)
	}
	b.books(t, "B-S41")

	// B-S42: the workbench
	amin, aa := b.worker(t, 200000)
	nobody, na := b.worker(t, 0)
	pay := func(u *app.User, ac app.Actor, sup int64, p app.ReceiptPay, key string) (*app.StockDoc, error) {
		return a.PostReceipt(ctx, u, b.branchID, app.ReceiptInput{SupplierID: &sup, Lines: lines(), Pay: &p}, key, ac)
	}
	receipt := b.photo(t, amin, "receipt")
	before := b.purchases(t)
	_, err = pay(nobody, na, hf, app.ReceiptPay{Way: "cash", Amount: 35500, PhotoIDs: []int64{b.photo(t, nobody, "r")}}, uniq("r"))
	wantCode(t, err, "FORBIDDEN")
	_, err = pay(amin, aa, hf, app.ReceiptPay{Way: "cash", Amount: 35500}, uniq("r"))
	wantCode(t, err, "PAY_PHOTO")
	_, err = pay(amin, aa, hf, app.ReceiptPay{Way: "bank", Amount: 35500, PhotoIDs: []int64{receipt}}, uniq("r"))
	wantCode(t, err, "VALIDATION")
	_, err = pay(amin, aa, hf, app.ReceiptPay{Way: "cash", Amount: 30000, PhotoIDs: []int64{receipt}}, uniq("r"))
	wantCode(t, err, "PAY_NOT_TOTAL")
	_, err = pay(amin, aa, dairy, app.ReceiptPay{Way: "cash", Amount: 35500, PhotoIDs: []int64{receipt}}, uniq("r"))
	wantCode(t, err, "VALIDATION")
	small, sa := b.worker(t, 30000)
	_, err = pay(small, sa, hf, app.ReceiptPay{Way: "cash", Amount: 35500, PhotoIDs: []int64{b.photo(t, small, "r")}}, uniq("r"))
	wantCode(t, err, "PAY_OVER_LIMIT")
	if d := b.dues(t)[hf]; d != 0 || cash() != 0 || b.purchases(t) != before {
		t.Fatalf("B-S42 refused but booked: owed %d, the drawer %d", d, cash())
	}

	key := uniq("r")
	d, err := pay(amin, aa, hf, app.ReceiptPay{Way: "cash", Amount: 35500, PhotoIDs: []int64{receipt}}, key)
	noErr(t, err)
	again, err := pay(amin, aa, hf, app.ReceiptPay{Way: "cash", Amount: 35500, PhotoIDs: []int64{receipt}}, key)
	noErr(t, err)
	if again.ID != d.ID {
		t.Fatalf("B-S42 the same key took the goods in twice: %s %s", d.No, again.No)
	}
	if v, err := a.StockDocOne(ctx, b.owner, b.branchID, d.ID); err != nil || *v.Paid != 35500 {
		t.Fatalf("B-S42 paid %+v %v", v, err)
	}
	if dd := b.dues(t)[hf]; dd != 0 {
		t.Fatalf("B-S42 owed %d, want 0", dd)
	}
	if c := cash(); c != 35500 {
		t.Fatalf("B-S42 the drawer's cash account %d, want 35500", c)
	}
	if p := b.purchases(t); p != before-35500 {
		t.Fatalf("B-S42 the purchases %d, want %d", p, before-35500)
	}
	var by, photos int64
	var way string
	noErr(t, a.DB.QueryRow(ctx, `SELECT m.by_user, m.way, (SELECT count(*) FROM stock_photos p WHERE p.move_id = m.id)
		FROM supplier_moves m WHERE m.doc_id=$1`, d.ID).Scan(&by, &way, &photos))
	if by != amin.ID || way != "cash" || photos != 1 {
		t.Fatalf("B-S42 the payment by %d %s with %d photos", by, way, photos)
	}
	r, err := a.ShiftDay(ctx, b.branchID, nil, day)
	noErr(t, err)
	if k := r.Total.Takings; k.Suppliers.PayCash != 35500 || k.Cash.SupplierOut != 35500 {
		t.Fatalf("B-S42 the drawer: %+v %+v", k.Suppliers, k.Cash)
	}
	b.books(t, "B-S42")
}

// Against an order (§5): 36 boxes of milk ordered at ₱95, 34 taken in, 1
// short and 1 refused (broken, its photo); owed 34 × 95.00 = 3,230.00; the
// owner and whoever buys are told; the order waits for the rest, then is
// closed (不要了) with the next receipt. On the workbench the photos are a
// must when something is off.
func TestStockReceiveShortAndRefused(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "month", TermsDays: 30})
	dh, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 36 * milli, Price: i64p(9500)},
		{StockItemID: b.ids["syrup"], UnitQty: 2000 * milli, Price: i64p(0)}}}, b.oa)
	noErr(t, err)
	if !dh.Lines[1].NoPrice || dh.Lines[0].NoPrice {
		t.Fatalf("an order line with no price %+v", dh.Lines)
	}
	dh, err = a.OrderAct(ctx, b.owner, b.branchID, dh.ID, "send")
	noErr(t, err)
	mLine, sLine := dh.Lines[0].ID, dh.Lines[1].ID
	amin, aa := b.worker(t, 0)
	milk := func(photos []int64) app.ReceiptLineInput {
		return app.ReceiptLineInput{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 34 * milli, Short: 1 * milli, Rejected: 1 * milli,
			RejectReason: "broken", PhotoIDs: photos, OrderLine: &mLine}
	}
	post := func(in app.ReceiptInput) (*app.StockDoc, error) {
		in.OrderID = &dh.ID
		return a.PostReceipt(ctx, amin, b.branchID, in, uniq("r"), aa)
	}
	// the syrup's order has no price: the workbench writes the note's
	_, err = post(app.ReceiptInput{Lines: []app.ReceiptLineInput{{StockItemID: b.ids["syrup"], UnitQty: 2000 * milli, OrderLine: &sLine}}})
	wantCode(t, err, "PRICE_REQUIRED")
	_, err = post(app.ReceiptInput{Lines: []app.ReceiptLineInput{milk(nil)}, PhotoIDs: []int64{b.photo(t, amin, "note")}})
	wantCode(t, err, "REJECT_PHOTO")
	_, err = post(app.ReceiptInput{Lines: []app.ReceiptLineInput{milk([]int64{b.photo(t, amin, "box")})}})
	wantCode(t, err, "NOTE_PHOTO")
	before := pushes(t, b.owner.ID, "sys.push.kc.short")
	box := b.photo(t, amin, "box")
	rk, err := post(app.ReceiptInput{Lines: []app.ReceiptLineInput{milk([]int64{box})}, PhotoIDs: []int64{b.photo(t, amin, "note")}})
	noErr(t, err)
	l := rk.Lines[0]
	if l.Qty != 34000*milli || l.Short != 1000*milli || l.Rejected != 1000*milli || l.RejectReason != "broken" || len(l.Photos) != 1 ||
		l.Photos[0] != box || len(rk.Photos) != 1 {
		t.Fatalf("short and refused %+v %+v", l, rk.Photos)
	}
	if d := b.dues(t)[dairy]; d != 34*9500 {
		t.Fatalf("owed %d, want %d", d, 34*9500)
	}
	if pushes(t, b.owner.ID, "sys.push.kc.short") != before+1 || pushes(t, b.owner.ID, "sys.push.kc.short_open") != 1 {
		t.Fatal("the owner was not told")
	}
	if pushes(t, amin.ID, "sys.push.kc.short") != 0 {
		t.Fatal("the workbench person was told")
	}
	o, err := a.StockDocOne(ctx, b.owner, b.branchID, dh.ID)
	noErr(t, err)
	if o.Status != "partial" {
		t.Fatalf("the order %s", o.Status)
	}
	// the syrup comes at the note's price; the rest of the milk will not come
	rk2, err := post(app.ReceiptInput{CloseOrder: true, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["syrup"], UnitQty: 2000 * milli, Price: 12, OrderLine: &sLine}}})
	noErr(t, err)
	if rk2.Total != nil {
		t.Fatal("the workbench sees amounts")
	}
	if v, _ := a.StockDocOne(ctx, b.owner, b.branchID, rk2.ID); *v.Total != 24000 {
		t.Fatalf("the syrup %d", *v.Total)
	}
	o, err = a.StockDocOne(ctx, b.owner, b.branchID, dh.ID)
	noErr(t, err)
	if o.Status != "closed" {
		t.Fatalf("the order not closed: %s", o.Status)
	}
	// the back office is trusted to look: no photo needed there
	dh2, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Price: i64p(9500)}}}, b.oa)
	noErr(t, err)
	_, err = a.OrderAct(ctx, b.owner, b.branchID, dh2.ID, "send")
	noErr(t, err)
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{OrderID: &dh2.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 1 * milli, Rejected: 1 * milli, OrderLine: &dh2.Lines[0].ID}}}, uniq("r"), b.oa)
	noErr(t, err)
	// none of it came this time: said so, nothing taken in, the order still waits
	dh3, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Price: i64p(9500)}}}, b.oa)
	noErr(t, err)
	_, err = a.OrderAct(ctx, b.owner, b.branchID, dh3.ID, "send")
	noErr(t, err)
	milkBefore, _ := b.level(t, "milk")
	none, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{OrderID: &dh3.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, Short: 2 * milli, OrderLine: &dh3.Lines[0].ID}}}, uniq("r"), b.oa)
	noErr(t, err)
	if q, _ := b.level(t, "milk"); q != milkBefore || *none.Total != 0 || none.Lines[0].Short != 2000*milli {
		t.Fatalf("none came: %d → %d, %+v", milkBefore, q, none.Lines[0])
	}
	if o, _ := a.StockDocOne(ctx, b.owner, b.branchID, dh3.ID); o.Status != "sent" {
		t.Fatalf("none came: the order %s", o.Status)
	}
	if _, err := a.PostReceipt(ctx, nil, b.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 10 * milli, Price: 1, Short: 1}}}, uniq("r"), b.oa); err == nil {
		t.Fatal("short without an order")
	}
	b.books(t, "the order")
}

// LastPrices: this supplier's last, else the store's; a gift is no price.
func TestStockLastPrices(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	hf := b.supplier(t, app.SupplierInput{Name: "鸿发干货", Terms: "cash"})
	other := b.supplier(t, app.SupplierInput{Name: "Other", Terms: "cash"})
	get := func(sup *int64) map[int64]app.LastPrice {
		t.Helper()
		ps, err := a.LastPrices(ctx, b.branchID, sup)
		noErr(t, err)
		out := map[int64]app.LastPrice{}
		for _, p := range ps {
			out[p.StockItemID] = p
		}
		return out
	}
	_, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &hf, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Price: 10000}}}, uniq("r"), b.oa)
	noErr(t, err)
	time.Sleep(time.Millisecond)
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &other, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 1000 * milli, Price: 9},
		{StockItemID: b.ids["tea"], UnitQty: 500 * milli, Gift: true}}}, uniq("r"), b.oa)
	noErr(t, err)
	m := get(&hf)
	if p := m[b.ids["milk"]]; !p.Own || p.Amount != 20000 || p.Qty != 2000*milli || p.UnitID == nil || *p.UnitID != b.box {
		t.Fatalf("hf's milk %+v", p)
	}
	if _, ok := m[b.ids["tea"]]; ok {
		t.Fatal("a gift priced the tea")
	}
	if p := get(nil)[b.ids["milk"]]; p.Own || p.Amount != 9000 || p.Qty != 1000*milli {
		t.Fatalf("the store's milk %+v", p)
	}
}

// wantDBCheck: the database refused a write by this check.
func wantDBCheck(t *testing.T, err error, name string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), name) {
		t.Fatalf("want the check %s, got %v", name, err)
	}
}
