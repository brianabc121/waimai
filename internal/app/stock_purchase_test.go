package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Buying, the third batch's first part (docs/INVENTORY_DESIGN.md §9;
// docs/BALANCE_CHECK.md W37–W40 and sample B-S33; docs/PRICING_CHECK.md KC12
// and samples KC-S8, KC-S16). The numbers were worked by hand.

// buyer is a stocked test store with its owner signed in to the back office.
type buyer struct {
	*stockStore
	owner  *app.User
	oa     app.Actor
	box    int64 // milk's 盒 of 1,000 ml
	reason int64 // the waste reason 用掉 (out at the average cost)
}

func buying(t *testing.T) *buyer {
	t.Helper()
	ctx, a := context.Background(), testApp
	b := &buyer{stockStore: stocked(t)}
	_, owner, err := a.LoginTo(ctx, b.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	b.owner, b.oa = owner, app.Actor{Type: "staff", ID: owner.ID}
	_, err = a.SaveStockItem(ctx, b.branchID, b.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
		Units: []app.StockUnit{{Name: "盒", Factor: 1000 * milli, BuyDefault: true}}}, b.oa)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM stock_units WHERE stock_item_id=$1`, b.ids["milk"]).Scan(&b.box))
	rs, err := a.WasteReasons(ctx, b.branchID, false)
	noErr(t, err)
	for _, r := range rs {
		if r.Code == "use" {
			b.reason = r.ID
		}
	}
	return b
}

// use takes so many base units of a stock item out at the average cost (a
// waste the owner writes: at once).
func (b *buyer) use(t *testing.T, key string, qty int64) int64 {
	t.Helper()
	w, err := testApp.CreateWaste(context.Background(), b.owner, b.branchID, app.WasteInput{ReasonID: b.reason,
		Lines: []app.WasteLineInput{{StockItemID: b.ids[key], UnitQty: qty * milli}}}, uniq("w"), b.oa)
	noErr(t, err)
	if w.Status != "posted" {
		t.Fatalf("the use waits: %+v", w)
	}
	return *w.Total
}

func (b *buyer) supplier(t *testing.T, in app.SupplierInput) int64 {
	t.Helper()
	id, err := testApp.SaveSupplier(context.Background(), b.branchID, 0, in, b.oa)
	noErr(t, err)
	return id
}

func (b *buyer) dues(t *testing.T) map[int64]int64 {
	t.Helper()
	ds, err := testApp.SupplierDues(context.Background(), b.branchID)
	noErr(t, err)
	out := map[int64]int64{}
	for _, d := range ds {
		out[d.SupplierID] = d.Due
	}
	return out
}

func (b *buyer) purchases(t *testing.T) int64 {
	t.Helper()
	var bal int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(balance), 0) FROM wallet_accounts
		WHERE kind='store_purchase' AND branch_id=$1`, b.branchID).Scan(&bal))
	return bal
}

func (b *buyer) books(t *testing.T, step string) {
	t.Helper()
	b.clean(t, step)
	walletClean(t)
}

func i64p(v int64) *int64 { return &v }

// B-S33 (and the first three rows of KC-S8): 马尼拉乳业, paid by the month.
//
//  1. RK 24 盒 × ₱95 = 2,280.00: supplier_bill 2,280.00, owed 2,280.00;
//     milk 24,000 ml 2,280.00.
//  2. TG 2 盒 broken, taken back at what the store last paid it (₱95):
//     supplier_return 190.00, owed 2,090.00; out at the average 0.095 =
//     190.00 (no difference); milk 22,000 ml 2,090.00.
//  3. RK 24 盒 × ₱98 = 2,352.00: owed 4,442.00; milk 46,000 ml 4,442.00.
//  4. The ₱98 was ₱97.50: corrected, supplier_reverse −2,352.00 and the
//     correction's supplier_bill 2,340.00, owed 4,430.00; milk back to
//     22,000 ml 2,090.00, then 46,000 ml 4,430.00. Not twice.
//  5. TG 1 盒 sour, the supplier takes it back at ₱90.00: out at the
//     average 1,000 × 4,430.00 ÷ 46,000 = 96.3043 → 96.30, the difference
//     −6.30 is this period's cost; owed 4,340.00; milk 45,000 ml 4,333.70.
//  6. 菜市场: rice 10 kg for 600.00 and 20.00 of fees: owed 620.00 (the
//     fees are not in the rice: 10,000 g 600.00).
//
// The store's purchases: −(4,340.00 + 620.00) = −4,960.00; every account
// adds up to 0.
func TestBalanceSampleSupplierBooks(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "month", TermsDays: 30, Chat: "whatsapp", ChatID: "+639170000000",
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"], Name: "Fresh milk 1L", Code: "FM1", UnitID: &b.box, Main: true}}})
	sups, err := a.Suppliers(ctx, b.owner, b.branchID, false, time.Now())
	noErr(t, err)
	var market int64
	for _, s := range sups {
		if s.Market {
			market = s.ID
		}
	}
	if market == 0 || len(sups) != 2 {
		t.Fatalf("the market and the dairy: %+v", sups)
	}
	receive := func(price int64) *app.StockDoc {
		d, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &dairy, Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 24 * milli, Price: price}}}, uniq("r"), b.oa)
		noErr(t, err)
		return d
	}
	expect := func(step string, owed, mq, ma int64) {
		t.Helper()
		b.books(t, step)
		if d := b.dues(t)[dairy]; d != owed {
			t.Fatalf("%s: owed %d, want %d", step, d, owed)
		}
		if q, amt := b.level(t, "milk"); q != mq*milli || amt != ma {
			t.Fatalf("%s: milk %d / %d, want %d / %d", step, q/milli, amt, mq, ma)
		}
	}

	// 1.
	rk1 := receive(9500)
	if *rk1.Total != 228000 || rk1.SupplierName != "马尼拉乳业" {
		t.Fatalf("B-S33 1 %+v", rk1)
	}
	expect("B-S33 1 received", 228000, 24000, 228000)

	// 2. taken back at what the store last paid it
	tg1, err := a.PostReturn(ctx, b.owner, b.branchID, app.ReturnInput{SupplierID: dairy, Lines: []app.ReturnLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Reason: "broken"}}}, uniq("t"), b.oa)
	noErr(t, err)
	if *tg1.Total != 19000 || *tg1.Lines[0].Bill != 19000 || !strings.HasPrefix(tg1.No, "TG-") {
		t.Fatalf("B-S33 2 %+v", tg1)
	}
	expect("B-S33 2 returned", 209000, 22000, 209000)

	// 3.
	rk3 := receive(9800)
	expect("B-S33 3 received", 444200, 46000, 444200)

	// 4. corrected
	fix := app.ReceiptInput{SupplierID: &dairy, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 24 * milli, Price: 9750}}}
	key := uniq("f")
	rk4, err := a.CorrectReceipt(ctx, b.owner, b.branchID, rk3.ID, fix, key, b.oa)
	noErr(t, err)
	if *rk4.Total != 234000 || rk4.CorrectsNo != rk3.No {
		t.Fatalf("B-S33 4 %+v", rk4)
	}
	again, err := a.CorrectReceipt(ctx, b.owner, b.branchID, rk3.ID, fix, key, b.oa)
	noErr(t, err)
	if again.ID != rk4.ID {
		t.Fatal("B-S33 4 the same key corrected twice")
	}
	if _, err := a.CorrectReceipt(ctx, b.owner, b.branchID, rk3.ID, fix, uniq("f"), b.oa); err == nil {
		t.Fatal("B-S33 4 a corrected receipt corrected again")
	}
	old, err := a.StockDocOne(ctx, b.owner, b.branchID, rk3.ID)
	noErr(t, err)
	if old.Status != "voided" || old.CorrectedNo != rk4.No || old.FixUntil != nil {
		t.Fatalf("B-S33 4 the old one %+v", old)
	}
	expect("B-S33 4 corrected", 443000, 46000, 443000)

	// 5. the supplier takes it back at less than it is worth
	tg2, err := a.PostReturn(ctx, b.owner, b.branchID, app.ReturnInput{SupplierID: dairy, Lines: []app.ReturnLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 1 * milli, Bill: i64p(9000), Reason: "quality"}}}, uniq("t"), b.oa)
	noErr(t, err)
	if *tg2.Total != 9630 || *tg2.Lines[0].Bill != 9000 {
		t.Fatalf("B-S33 5 %+v", tg2)
	}
	expect("B-S33 5 returned", 434000, 45000, 433370)

	// 6. the market, with fees
	rk6, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &market, Fee: 2000, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["rice"], UnitQty: 10000 * milli, Amount: i64p(60000)}}}, uniq("r"), b.oa)
	noErr(t, err)
	if *rk6.Total != 60000 || *rk6.Fee != 2000 || !rk6.Market {
		t.Fatalf("B-S33 6 %+v", rk6)
	}
	b.books(t, "B-S33 6 the market")
	if q, amt := b.level(t, "rice"); q != 10000*milli || amt != 60000 {
		t.Fatalf("B-S33 6 rice %d / %d", q, amt)
	}
	if d := b.dues(t); d[market] != 62000 || d[dairy] != 434000 {
		t.Fatalf("B-S33 6 owed %v", d)
	}
	if p := b.purchases(t); p != -496000 {
		t.Fatalf("B-S33 the store's purchases %d, want −4,960.00", p)
	}
	book, err := a.SupplierBookOf(ctx, b.branchID, dairy)
	noErr(t, err)
	var kinds []string
	for _, e := range book.Entries {
		kinds = append(kinds, e.Kind+":"+e.DocNo)
	}
	want := "supplier_return:" + tg2.No + " supplier_bill:" + rk4.No + " supplier_reverse:" + rk3.No + " supplier_bill:" + rk3.No +
		" supplier_return:" + tg1.No + " supplier_bill:" + rk1.No
	if got := strings.Join(kinds, " "); got != want || book.Due != 434000 || book.Entries[0].Balance != 434000 {
		t.Fatalf("B-S33 the dairy's book\n%s\n%s (%d)", got, want, book.Due)
	}

	// a supplier still owed is not stopped
	var e *app.Error
	if err := a.ArchiveSupplier(ctx, b.branchID, dairy); !errors.As(err, &e) || e.Code != "SUPPLIER_OWED" {
		t.Fatalf("stopping an owed supplier: %v", err)
	}
}

// KC-S16 on the books: a receipt corrected after part of it was used.
// Milk RK 10 盒 × ₱95 = 950.00, 4,000 ml used at 380.00; the price was ₱98:
// back out 10,000 / 950.00 (−4,000 at 0.095 is −380.00, KC3 holds), the
// correction 980.00 in with a cost adjustment −12.00: 6,000 ml 588.00.
// Straws RK 500 × 0.30, RK 500 × 0.35, 800 used at 260.00; the first was
// 300 for 90.00: back out leaves −300 / −85.00, set to −105.00 (−20.00);
// 300 / 90.00 in brings it to 0 / 0 (+15.00).
func TestStockSampleKCS16_Correction(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	rk := func(key string, qty, amt int64) *app.StockDoc {
		d, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids[key], UnitQty: qty * milli, Amount: &amt}}}, uniq("r"), b.oa)
		noErr(t, err)
		return d
	}
	milk := rk("milk", 10000, 95000)
	if used := b.use(t, "milk", 4000); used != 38000 {
		t.Fatalf("KC-S16 milk used at %d", used)
	}
	_, err := a.CorrectReceipt(ctx, b.owner, b.branchID, milk.ID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 10000 * milli, Amount: i64p(98000)}}}, uniq("f"), b.oa)
	noErr(t, err)
	b.books(t, "KC-S16 milk corrected")
	if q, amt := b.level(t, "milk"); q != 6000*milli || amt != 58800 {
		t.Fatalf("KC-S16 milk %d / %d", q, amt)
	}
	var adj int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM stock_moves WHERE branch_id=$1 AND stock_item_id=$2 AND kind='cost_adjust'`,
		b.branchID, b.ids["milk"]).Scan(&adj))
	if adj != -1200 {
		t.Fatalf("KC-S16 milk adjusted %d, want −12.00", adj)
	}

	s1 := rk("straw", 500, 15000)
	rk("straw", 500, 17500)
	if used := b.use(t, "straw", 800); used != 26000 {
		t.Fatalf("KC-S16 straws used at %d", used)
	}
	_, err = a.CorrectReceipt(ctx, b.owner, b.branchID, s1.ID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["straw"], UnitQty: 300 * milli, Amount: i64p(9000)}}}, uniq("f"), b.oa)
	noErr(t, err)
	b.books(t, "KC-S16 straws corrected")
	if q, amt := b.level(t, "straw"); q != 0 || amt != 0 {
		t.Fatalf("KC-S16 straws %d / %d", q, amt)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM stock_moves WHERE branch_id=$1 AND stock_item_id=$2 AND kind='cost_adjust'`,
		b.branchID, b.ids["straw"]).Scan(&adj))
	if adj != -500 {
		t.Fatalf("KC-S16 straws adjusted %d, want −5.00", adj)
	}

	// too late: 8 days on
	late := rk("lid", 100, 9000)
	_, err = a.DB.Exec(ctx, `UPDATE stock_docs SET created_at = now() - interval '8 days' WHERE id=$1`, late.ID)
	noErr(t, err)
	_, err = a.CorrectReceipt(ctx, b.owner, b.branchID, late.ID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["lid"], UnitQty: 100 * milli, Amount: i64p(8000)}}}, uniq("f"), b.oa)
	var e *app.Error
	if !errors.As(err, &e) || e.Code != "STOCK_FIX_LATE" {
		t.Fatalf("a receipt 8 days old corrected: %v", err)
	}
}

// Orders (§9.2, §9.3): the suggestions fill up to par less the book and
// what is on the way, in the unit bought in rounded up, at least the
// supplier's least; the order goes out as a text in the supplier's
// language; goods come against it (short, something else instead, refused
// at the door), the order goes from sent to partly in to all in; a price
// above the last by 10% is marked.
func TestStockOrders(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	now := time.Now()
	dairy := b.supplier(t, app.SupplierInput{Name: "Dairy Co", Terms: "cash", Lang: "en", MinAmount: 500000,
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"], Name: "Fresh milk 1L", Code: "FM1", UnitID: &b.box, MinQty: 6 * milli, Main: true},
			{StockItemID: b.ids["syrup"], Main: true}}})
	// milk: 3,500 ml in the book at ₱95 a box, alert 5,000, par 20,000
	b.receive(t, "milk", 3500, 33250)
	_, err := a.SaveStockItem(ctx, b.branchID, b.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
		Units:    []app.StockUnit{{ID: b.box, Name: "盒", Factor: 1000 * milli, BuyDefault: true}},
		AlertQty: i64p(5000 * milli), ParQty: i64p(20000 * milli)}, b.oa)
	noErr(t, err)
	// syrup: none, alert 1,000 ml and no par: filled up to the alert
	_, err = a.SaveStockItem(ctx, b.branchID, b.ids["syrup"], app.StockItemInput{Class: "raw", Name: "t-syrup", Unit: "ml",
		AlertQty: i64p(1000 * milli)}, b.oa)
	noErr(t, err)
	groups, err := a.OrderSuggest(ctx, b.owner, b.branchID, now)
	noErr(t, err)
	var g *app.SuggestGroup
	for i := range groups {
		if groups[i].Supplier != nil && groups[i].Supplier.ID == dairy {
			g = &groups[i]
		}
	}
	if g == nil || len(g.Lines) != 2 {
		t.Fatalf("the suggestions %+v", groups)
	}
	got := map[int64]app.SuggestLine{}
	for _, l := range g.Lines {
		got[l.StockItemID] = l
	}
	// 20,000 − 3,500 = 16,500 ml: 17 boxes; syrup 1,000 ml
	if m := got[b.ids["milk"]]; m.UnitQty != 17*milli || m.UnitID == nil || *m.UnitID != b.box || *m.Amount != 161500 {
		t.Fatalf("milk suggested %+v", m)
	}
	if s := got[b.ids["syrup"]]; s.UnitQty != 1000*milli || s.UnitID != nil {
		t.Fatalf("syrup suggested %+v", s)
	}
	if !g.Short {
		t.Fatal("161.50 + nothing is under the least order of 5,000.00")
	}

	// the order: 17 boxes of milk at the last price, 1,000 ml of syrup at ₱0.06
	dh, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, DeliverOn: "2026-12-10", Note: "早上 9 点前",
		Lines: []app.OrderLineInput{{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 17 * milli},
			{StockItemID: b.ids["syrup"], UnitQty: 1000 * milli, Price: i64p(6)}}}, b.oa)
	noErr(t, err)
	if dh.Status != "draft" || !strings.HasPrefix(dh.No, "DH-") || *dh.Total != 161500+6000 || *dh.Lines[0].Price != 9500 {
		t.Fatalf("the order %+v", dh)
	}
	text, err := a.OrderText(ctx, b.branchID, dh.ID, "")
	noErr(t, err)
	for _, w := range []string{"purchase order " + dh.No, "Deliver on: 2026-12-10", "1. [FM1] Fresh milk 1L × 17 盒", "2. t-syrup × 1000 ml",
		"Note: 早上 9 点前"} {
		if !strings.Contains(text, w) {
			t.Fatalf("the order's text lacks %q:\n%s", w, text)
		}
	}
	if strings.Contains(text, "161") {
		t.Fatalf("the order's text tells the price:\n%s", text)
	}
	// in Chinese the base unit is 毫升 (kc.u.*), the merchant's own 盒 as written
	text, err = a.OrderText(ctx, b.branchID, dh.ID, "zh")
	noErr(t, err)
	if !strings.Contains(text, "× 17 盒") || !strings.Contains(text, "2. t-syrup × 1000 毫升") {
		t.Fatalf("the order's text in Chinese:\n%s", text)
	}
	dh, err = a.OrderAct(ctx, b.owner, b.branchID, dh.ID, "send")
	noErr(t, err)
	if dh.Status != "sent" || dh.SentAt == nil {
		t.Fatalf("sent %+v", dh)
	}
	// on the way: nothing more is suggested for milk
	groups, err = a.OrderSuggest(ctx, b.owner, b.branchID, now)
	noErr(t, err)
	for _, x := range groups {
		for _, l := range x.Lines {
			if l.StockItemID == b.ids["milk"] || l.StockItemID == b.ids["syrup"] {
				t.Fatalf("suggested again while on the way: %+v", l)
			}
		}
	}

	// 15 boxes come, 1 refused at the door; ₱105 a box (+10.5%: marked);
	// syrup did not come, the cups came instead of it
	mLine, sLine := dh.Lines[0].ID, dh.Lines[1].ID
	rk, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{OrderID: &dh.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 15 * milli, Rejected: 1 * milli, Price: 10500, OrderLine: &mLine}}},
		uniq("r"), b.oa)
	noErr(t, err)
	if rk.OrderNo != dh.No || rk.SupplierID == nil || *rk.SupplierID != dairy || rk.Lines[0].Rejected != 1000*milli ||
		rk.Lines[0].PriceUp == nil || *rk.Lines[0].PriceUp != 11 {
		t.Fatalf("received against the order %+v", rk)
	}
	o, err := a.StockDocOne(ctx, b.owner, b.branchID, dh.ID)
	noErr(t, err)
	if o.Status != "partial" || *o.Lines[0].Received != 15000*milli || *o.Lines[1].Received != 0 {
		t.Fatalf("partly in %+v", o)
	}
	// the rest: the syrup line filled with cups (something else), at the order's price
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{OrderID: &dh.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, OrderLine: &mLine},
		{StockItemID: b.ids["cupL"], UnitQty: 100 * milli, Amount: i64p(32000), OrderLine: &sLine}}}, uniq("r"), b.oa)
	noErr(t, err)
	o, err = a.StockDocOne(ctx, b.owner, b.branchID, dh.ID)
	noErr(t, err)
	if o.Status != "done" || !o.Lines[1].Subbed {
		t.Fatalf("all in %+v", o)
	}
	b.books(t, "the order came")
	// 3,500 ml 332.50 + 15 boxes 1,575.00 + 2 boxes at the order's ₱95 190.00
	if q, amt := b.level(t, "milk"); q != 20500*milli || amt != 33250+157500+19000 {
		t.Fatalf("milk after the order %d / %d", q, amt)
	}
	if d := b.dues(t)[dairy]; d != 157500+19000+32000 {
		t.Fatalf("owed the dairy %d", d)
	}
	if _, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{OrderID: &dh.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 1 * milli, OrderLine: &mLine}}}, uniq("r"), b.oa); err == nil {
		t.Fatal("received against an order all in")
	}

	// a second order: closed with nothing come; a draft dropped
	dh2, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 5 * milli}}}, b.oa)
	noErr(t, err)
	if _, err := a.OrderAct(ctx, b.owner, b.branchID, dh2.ID, "close"); err == nil {
		t.Fatal("a draft closed")
	}
	_, err = a.OrderAct(ctx, b.owner, b.branchID, dh2.ID, "send")
	noErr(t, err)
	dh2, err = a.OrderAct(ctx, b.owner, b.branchID, dh2.ID, "close")
	noErr(t, err)
	if dh2.Status != "closed" {
		t.Fatalf("closed %+v", dh2)
	}
	dh3, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 5 * milli}}}, b.oa)
	noErr(t, err)
	dh3, err = a.OrderAct(ctx, b.owner, b.branchID, dh3.ID, "drop")
	noErr(t, err)
	if dh3.Status != "voided" {
		t.Fatalf("dropped %+v", dh3)
	}
	b.books(t, "orders closed and dropped")
}

// The checks catch what does not add up: a bill changed, a receipt's line
// changed, a return's bill changed.
func TestSupplierChecksCatchTampering(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "Tamper Co", Terms: "month", TermsDays: 15})
	rk, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Fee: 500, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 1000 * milli, Amount: i64p(9500)}}}, uniq("r"), b.oa)
	noErr(t, err)
	tg, err := a.PostReturn(ctx, b.owner, b.branchID, app.ReturnInput{SupplierID: sup, Lines: []app.ReturnLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 100 * milli, Bill: i64p(1000), Reason: "wrong"}}}, uniq("t"), b.oa)
	noErr(t, err)
	b.books(t, "before")
	bad := func(what, rule string, change, undo string, args ...any) {
		t.Helper()
		_, err := a.DB.Exec(ctx, change, args...)
		noErr(t, err)
		msgs, err := a.CheckWallet(ctx)
		noErr(t, err)
		sb, err := a.CheckStock(ctx, b.branchID)
		noErr(t, err)
		all := strings.Join(append(msgs, sb...), "\n")
		if !strings.Contains(all, rule) {
			t.Fatalf("%s: %s not caught\n%s", what, rule, all)
		}
		_, err = a.DB.Exec(ctx, undo, args...)
		noErr(t, err)
	}
	bad("the fee changed", "W38", `UPDATE stock_docs SET fee = fee + 100 WHERE id=$1`, `UPDATE stock_docs SET fee = fee - 100 WHERE id=$1`, rk.ID)
	bad("a line's amount changed", "KC12", `UPDATE stock_doc_lines SET amount = amount + 1 WHERE doc_id=$1`,
		`UPDATE stock_doc_lines SET amount = amount - 1 WHERE doc_id=$1`, rk.ID)
	bad("a return's bill changed", "W39", `UPDATE stock_doc_lines SET bill = bill + 1 WHERE doc_id=$1`,
		`UPDATE stock_doc_lines SET bill = bill - 1 WHERE doc_id=$1`, tg.ID)
	bad("a receipt voided by hand", "W38", `UPDATE stock_docs SET status='voided' WHERE id=$1`, `UPDATE stock_docs SET status='posted' WHERE id=$1`, rk.ID)
	b.books(t, "after")
}
