package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of main d70f746, batch 2 (docs/reviews/R12-d70f746.md §7.2):
// the stock, and the balances of customers beside it.

// B34-10: a platform takes two lines off an order packed already, both from
// the shelf: both were in the bag, so both are the store's loss.
//
//	in: 10 colas and 10 waters at 10.00 each, 100.00 of each
//	sold: 1 of each: 9 and 9 left, 90.00 of each
//	taken off, packed: 1 of each lost, 10.00 + 10.00 = 20.00; still 9 and 9
//	(the second went back to the shelf: 10 waters, 10.00 of loss)
func TestReviewR12B2PlatformTakesTwoOffAPackedOrder(t *testing.T) {
	st := stocked(t)
	ctx, a := context.Background(), testApp
	f := pushOn(t, st.store, "auto")
	p := f.listen(t, "auto")
	sys := app.Actor{Type: "system"}
	cola := st.goods(t, "可乐", 3000)
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET code='E07' WHERE id=$1`, cola)
	noErr(t, err)
	for id, key := range map[int64]string{cola: "cupM", st.water: "cupL"} {
		noErr(t, a.SaveItemStock(ctx, st.branchID, id, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{{StockItemID: st.ids[key], Qty: milli}}}, sys))
	}
	st.receive(t, "cupM", 10, 10000, "cupL", 10, 10000)

	line := func(ref, code, name string, unit int64) app.PushLine {
		return app.PushLine{LineRef: ref, Ref: "g-" + code, Code: code, Name: name, Qty: 1, UnitPrice: i64p(unit)}
	}
	meal, coke, water := line("L1", "A12", "辣子鸡", 20000), line("L2", "E07", "可乐", 3600), line("L3", "D03", "矿泉水", 3600)
	no := uniq("B34-")
	// 200.00 + 36.00 + 36.00 = 272.00
	r, err := a.PushOrder(ctx, p, app.PushInput{PlatformOrderNo: no, Platform: "grab", ShopRef: f.shop, Currency: "PHP",
		Customer: app.PushCustomer{Name: "J*** D.", Phone: "+63 917 *** 4567"}, Items: []app.PushLine{meal, coke, water},
		CustomerPaid: i64p(27200)}, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "pushed", id)
	o, err := a.ReadyAll(ctx, id, 1, st.staff)
	noErr(t, err)
	if o.PackingStatus != "packed" {
		t.Fatalf("not packed: %s", o.PackingStatus)
	}
	checked(t, "packed", id)
	left := func(step string, colas, waters int64) {
		t.Helper()
		c, cv := st.level(t, "cupM")
		w, wv := st.level(t, "cupL")
		if c != colas*milli || w != waters*milli || cv != colas*1000 || wv != waters*1000 {
			t.Fatalf("%s: %d colas for %d and %d waters for %d (thousandths); want %d and %d at 10.00", step, c, cv, w, wv, colas, waters)
		}
	}
	left("packed", 9, 9)

	r, err = a.PushReplace(ctx, p, app.PushRef{No: no}, app.PushReplaceInput{Revision: 2, Reason: "顾客在平台改了",
		PushInput: app.PushInput{Items: []app.PushLine{meal}, CustomerPaid: i64p(20000)}}, nil)
	noErr(t, err)
	checked(t, "two taken off", id)
	if r.Total != 20000 {
		t.Fatalf("the total is %d, want 200.00", r.Total)
	}
	left("two taken off", 9, 9)
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	if len(o.Voids) != 2 || !o.Voids[0].Wasted || !o.Voids[1].Wasted {
		t.Fatalf("both were in the bag, both are lost: %+v", o.Voids)
	}
	if rm := o.Platform.Push.Revisions[0].Removed; len(rm) != 2 || !rm[0].Made || !rm[1].Made {
		t.Fatalf("the change written down: %+v", rm)
	}
	var lost int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT -COALESCE(sum(amount), 0) FROM stock_moves WHERE branch_id=$1 AND kind='void_waste'`, st.branchID).Scan(&lost))
	if lost != 2000 {
		t.Fatalf("lost %d, hand-worked 10.00 + 10.00 = 20.00", lost)
	}

	// what is added after that was never in a bag: taken off again, it goes back
	r, err = a.PushReplace(ctx, p, app.PushRef{No: no}, app.PushReplaceInput{Revision: 3, Reason: "又要一瓶水",
		PushInput: app.PushInput{Items: []app.PushLine{meal, line("L4", "D03", "矿泉水", 3600)}, CustomerPaid: i64p(23600)}}, nil)
	noErr(t, err)
	checked(t, "a water added", id)
	left("a water added", 9, 8)
	_, err = a.PushReplace(ctx, p, app.PushRef{No: no}, app.PushReplaceInput{Revision: 4, Reason: "又不要了",
		PushInput: app.PushInput{Items: []app.PushLine{meal}, CustomerPaid: i64p(20000)}}, nil)
	noErr(t, err)
	checked(t, "the water taken off again", id)
	left("the water taken off again", 9, 9)
	st.clean(t, "a packed order changed")
}

// B04…B08-2: a pasted row says kg, the person puts it to flour counted in
// grams: 5 kg on the next delivery note are 5,000 g, never 5 g; and what a
// receipt was told of a unit (1 bag is 25,000 g) is not made one for one by
// a paste.
func TestReviewR12B2PastedUnitIsNotOneForOne(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	stub := noteReader(t)
	sup := b.supplier(t, app.SupplierInput{Name: "t-Hongfa", Terms: "cash"})
	rice := b.ids["rice"] // counted in g, no buying unit
	// a picture of a new note with one line of this name
	read := func(step, name, qty, unit string, item, want int64) {
		t.Helper()
		l := readNote(t, stub, b.owner, b.branchID, b.photo(t, b.owner, "SUP=t-Hongfa;NO="+uniq("DR-")+";LINE="+name+"|"+qty+"|"+unit+"|60|300")).Lines[0]
		if l.StockItemID != item || l.UnitID != nil || l.UnitQty != want*milli {
			t.Fatalf("%s: item %d, unit %v (%s), %d thousandths; want item %d, %d g", step, l.StockItemID, l.UnitID, l.UnitHow, l.UnitQty, item, want)
		}
	}
	remember := func(n app.PasteName) {
		t.Helper()
		noErr(t, a.RememberPasteNames(ctx, b.branchID, &sup, []app.PasteName{n}))
	}

	flour := uniq("Flour ")
	remember(app.PasteName{Name: flour, StockItemID: rice, UnitText: "kg"})
	read("5 kg of flour", flour, "5", "kg", rice, 5000)
	// the quantity written anew by hand (5 made 5000)
	flour = uniq("Flour ")
	remember(app.PasteName{Name: flour, StockItemID: rice, UnitText: "kg", QtyChanged: true})
	read("5 kg of flour, the quantity by hand", flour, "5", "kg", rice, 5000)

	// 25 kg in a bag, told on a receipt; then a row of it pasted twice
	sack := uniq("Rice ")
	_, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{
		{StockItemID: rice, UnitQty: 50000 * milli, Amount: i64p(300000), InvoiceName: sack, NoteUnit: "bag", Ratio: 25000 * milli}}}, uniq("r"), b.oa)
	noErr(t, err)
	read("2 bags as the receipt was told", sack, "2", "bag", rice, 50000)
	remember(app.PasteName{Name: sack, StockItemID: rice, UnitText: "bag"})
	remember(app.PasteName{Name: sack, StockItemID: rice, UnitText: "bag", QtyChanged: true})
	read("2 bags after a paste", sack, "2", "bag", rice, 50000)
	// put to another stock item, what a bag of the old one was says nothing
	remember(app.PasteName{Name: sack, StockItemID: b.ids["sugar"], UnitText: "bag"})
	read("another item", sack, "2", "bag", b.ids["sugar"], 2)
}

// B04…B08-3: 24 bottles ordered in bottles, the base unit: a line that came
// as something else says so (0), where one that fills no order line says
// nothing.
func TestReviewR12B2OrderedInTheBaseUnit(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "饮料行", Terms: "month", TermsDays: 30})
	d, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: sup, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 24 * milli, Price: i64p(10)},
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Price: i64p(9500)}}}, b.oa)
	noErr(t, err)
	d, err = a.OrderAct(ctx, b.owner, b.branchID, d.ID, "send")
	noErr(t, err)
	r, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{OrderID: &d.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 24 * milli, Price: 10, OrderLine: &d.Lines[0].ID},
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Price: 9500, OrderLine: &d.Lines[1].ID},
		{StockItemID: b.ids["tea"], UnitQty: 5 * milli, Price: 10}}}, uniq("r"), b.oa)
	noErr(t, err)
	got, err := a.StockDocOne(ctx, b.owner, b.branchID, r.ID)
	noErr(t, err)
	want := []*int64{new(int64), &b.box, nil}
	for i, l := range got.Lines {
		if (l.OrderUnitID == nil) != (want[i] == nil) || (want[i] != nil && *l.OrderUnitID != *want[i]) {
			t.Fatalf("line %d was ordered in unit %v, want %v (0: the base unit)", i, l.OrderUnitID, want[i])
		}
	}
}

// F05a+F05b-11: a form opened again from its draft sends the same goods
// without the photos or the note it had: the answer says that the goods are
// the same, and that they are not when a line differs.
func TestReviewR12B2SentAlreadyTheSameGoods(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	milk, tea := s.ids["milk"], s.ids["tea"]
	line := func(item, qty, amount int64) app.ReceiptLineInput {
		return app.ReceiptLineInput{StockItemID: item, UnitQty: qty * milli, Amount: &amount}
	}
	receipt := func(name, note string, lines ...app.ReceiptLineInput) app.ReceiptInput {
		return app.ReceiptInput{SupplierName: name, Note: note, Lines: lines}
	}
	same := func(step string, err error, want bool) {
		t.Helper()
		wantCode(t, err, "STOCK_DOC_SENT")
		if got := details(t, err)["same_goods"]; got != want {
			t.Fatalf("%s: the same goods %v, want %v", step, got, want)
		}
	}
	key := uniq("r")
	first, err := a.PostReceipt(ctx, nil, s.branchID, receipt("乳业", "早上到的", line(milk, 1000, 9500), line(tea, 200, 4000)), key, sys)
	noErr(t, err)
	post := func(in app.ReceiptInput) error {
		_, err := a.PostReceipt(ctx, nil, s.branchID, in, key, sys)
		return err
	}
	noErr(t, post(receipt("乳业", "早上到的", line(milk, 1000, 9500), line(tea, 200, 4000)))) // the very same: the same document
	same("without the note", post(receipt("乳业", "", line(milk, 1000, 9500), line(tea, 200, 4000))), true)
	same("in another order", post(receipt("乳业", "", line(tea, 200, 4000), line(milk, 1000, 9500))), true)
	same("another quantity", post(receipt("乳业", "", line(milk, 2000, 9500), line(tea, 200, 4000))), false)
	same("a line fewer", post(receipt("乳业", "", line(milk, 1000, 9500))), false)
	same("another supplier", post(receipt("别家", "", line(milk, 1000, 9500), line(tea, 200, 4000))), false)
	if q, v := s.level(t, "milk"); q != 1000*milli || v != 9500 || first.No == "" {
		t.Fatalf("taken in once: %d for %d", q, v)
	}

	other := s.secondStore(t, "分店")
	third := s.secondStore(t, "三店")
	key = uniq("t")
	send := func(to, qty int64, note string) error {
		_, err := a.SendTransfer(ctx, nil, s.branchID, app.TransferInput{ToBranch: to, Note: note, Lines: []app.TransferLineInput{
			{StockItemID: milk, UnitQty: qty * milli}}}, key, sys)
		return err
	}
	noErr(t, send(other, 100, "下午送"))
	same("a transfer without its note", send(other, 100, ""), true)
	same("a transfer elsewhere", send(third, 100, ""), false)
	s.clean(t, "sent already")
}

// B01…B03-10, M3-7: a store opened from another one takes over whether cash
// is rounded and whether change may go into the balance, with the ways to pay.
func TestReviewR12B2OpenedStoreKeepsTheChangeSwitch(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET cash_rounding=false WHERE id=$1`, c.branchID)
	noErr(t, err)
	setFeature(t, c.branchID, "store_credit", false)
	out, err := a.HQOpenStore(ctx, c.scope(t, c.boss), app.HQOpenInput{Name: "BGC 店", Modes: []string{"pickup"}, Place: manila(),
		From: c.branchID, Copy: app.HQCopy{Settings: true}})
	noErr(t, err)
	var credit, round bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT feature_on(id, 'store_credit'), cash_rounding FROM branches WHERE id=$1`, out.BranchID).Scan(&credit, &round))
	if credit || round {
		t.Fatalf("the new store: change into the balance %v, rounding %v; the old one had both off", credit, round)
	}
}

// B04…B08-7: a balance opened in a store whose balances are frozen says why
// it is frozen, and the platform's list of a customer's balances shows it;
// the customer's own does not.
func TestReviewR12B2FrozenWithTheStoreSaysWhy(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	_, err = a.AdminFreezeBranchCredits(ctx, app.AdminActor{ID: 1}, s.branchID, true, "店已关")
	noErr(t, err)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "凉了", ToCredit: true,
		Amount: i64(5000), Consent: "in_person", IdemKey: uniq("r")}, s.staff)
	noErr(t, err)
	checked(t, "50.00 into a frozen store's balance", o.ID)
	of := func(list []app.StoreCredit, err error) app.StoreCredit {
		t.Helper()
		noErr(t, err)
		if len(list) != 1 || !list[0].Frozen || list[0].Balance != 5000 {
			t.Fatalf("the balances: %+v; want 50.00, frozen", list)
		}
		return list[0]
	}
	if c := of(a.AdminStoreCredits(ctx, cust)); c.FrozenNote != "店已关" {
		t.Fatalf("the platform reads %q, want the store's reason", c.FrozenNote)
	}
	if c := of(a.MyStoreCredits(ctx, cust)); c.FrozenNote != "" {
		t.Fatalf("the customer reads the platform's words: %q", c.FrozenNote)
	}
	walletClean(t)
}
