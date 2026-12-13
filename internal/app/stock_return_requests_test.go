package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// B-S45 店员申请退货 (docs/INVENTORY_FORM_DESIGN.md §11, Q13;
// docs/BALANCE_CHECK.md W37–W40, PRICING_CHECK.md KC4, KC12). 鲜奶行 is
// paid by the month; milk is bought in 盒 of 1,000 ml. The numbers were
// worked by hand.
//
//  1. RK1 10 盒 × ₱95 = 950.00: owed 950.00; milk 10,000 ml 950.00.
//  2. 阿明 asks on the workbench for 3 盒 of RK1 to go back (broken, a
//     photo): nothing moves, owed 950.00, milk 10,000 ml 950.00. 8 盒 more
//     is refused (7 left); 2 盒 more (quality) is asked: 5 left.
//  3. RK2 10 盒 × ₱98 = 980.00: owed 1,930.00; milk 20,000 ml 1,930.00.
//  4. The manager (no 进货, no costs) sends the first ask back: TG 3 盒 at
//     RK1's price 3 × 95.00 = 285.00 (not the last price, 294.00), out at
//     the average 3,000 × 1,930.00 ÷ 20,000 = 289.50, the difference 4.50
//     this period's cost (KC12); owed 1,930.00 − 285.00 = 1,645.00; milk
//     17,000 ml 1,640.50. The ask's photo goes with the return. Twice: no.
//  5. The second ask is written off instead: BS 2 盒 变质 (the ask's photo
//     is the one the reason needs), out at 2,000 × 1,640.50 ÷ 17,000 =
//     193.00; milk 15,000 ml 1,447.50; owed 1,645.00 still.
//  6. A third ask (1 盒, wrong) is refused with why: nothing moves; RK1's
//     line has 10 − 3 − 2 = 5 left to ask.
func TestBalanceSampleReturnAsk(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "鲜奶行", Terms: "month", TermsDays: 30,
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"], UnitID: &b.box, Main: true}}})
	receive := func(price int64) *app.StockDoc {
		t.Helper()
		d, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 10 * milli, Price: price}}}, uniq("r"), b.oa)
		noErr(t, err)
		return d
	}
	expect := func(step string, owed, mq, ma int64) {
		t.Helper()
		b.books(t, step)
		if d := b.dues(t)[sup]; d != owed {
			t.Fatalf("%s: owed %d, want %d", step, d, owed)
		}
		if q, amt := b.level(t, "milk"); q != mq*milli || amt != ma {
			t.Fatalf("%s: milk %d / %d, want %d / %d", step, q/milli, amt, mq, ma)
		}
	}
	worker, _ := b.worker(t, 0)
	mid, err := a.CreateStaff(ctx, b.branchID, app.NewUser{Username: uniq("m"), Password: "password1", DisplayName: "李经理", Role: "manager"})
	noErr(t, err)
	var mname string
	noErr(t, a.DB.QueryRow(ctx, `SELECT username FROM users WHERE id=$1`, mid).Scan(&mname))
	_, mgr, err := a.LoginTo(ctx, mname, "password1", app.EntryOffice)
	noErr(t, err)
	ma := app.Actor{Type: "staff", ID: mgr.ID}
	if !mgr.Can(b.branchID, app.PermInventoryReturnConfirm) || mgr.Can(b.branchID, app.PermInventoryPurchase) ||
		mgr.Can(b.branchID, app.PermInventoryCost) {
		t.Fatal("a manager confirms the staff's asks, and neither buys nor sees costs")
	}

	// 1.
	rk1 := receive(9500)
	expect("B-S45 1 received", 95000, 10000, 95000)

	// 2. on the workbench: the goods-in of the last 7 days, no prices
	mine, err := a.ReturnAsks(ctx, worker, b.branchID, true, time.Now())
	noErr(t, err)
	if len(mine.Asks) != 0 || len(mine.Receipts) != 1 || mine.Receipts[0].ID != rk1.ID || mine.Receipts[0].Supplier != "鲜奶行" ||
		len(mine.Receipts[0].Lines) != 1 || mine.Receipts[0].Lines[0].Left != 10*milli || mine.Receipts[0].Lines[0].UnitName != "盒" {
		t.Fatalf("B-S45 2 what may be asked %+v", mine)
	}
	line := mine.Receipts[0].Lines[0].ID
	ask := func(qty int64, reason string, photos ...int64) (*app.ReturnAsk, error) {
		return a.AskReturn(ctx, worker, b.branchID, app.ReturnAskInput{LineID: line, UnitQty: qty * milli, Reason: reason, Note: "压扁了",
			PhotoIDs: photos}, uniq("k"), time.Now())
	}
	_, err = ask(3, "broken")
	wantCode(t, err, "PHOTO_REQUIRED")
	_, err = ask(3, "lost", b.photo(t, worker, "p0"))
	wantCode(t, err, "VALIDATION")
	_, err = ask(3, "broken", b.photo(t, b.owner, "not hers"))
	wantCode(t, err, "VALIDATION")
	p1 := b.photo(t, worker, "p1")
	key := uniq("k")
	k1, err := a.AskReturn(ctx, worker, b.branchID, app.ReturnAskInput{LineID: line, UnitQty: 3 * milli, Reason: "broken", Note: "压扁了",
		PhotoIDs: []int64{p1}}, key, time.Now())
	noErr(t, err)
	again, err := a.AskReturn(ctx, worker, b.branchID, app.ReturnAskInput{LineID: line, UnitQty: 3 * milli, Reason: "broken",
		PhotoIDs: []int64{p1}}, key, time.Now())
	noErr(t, err)
	if again.ID != k1.ID || k1.Status != "pending" || k1.Qty != 3000*milli || k1.ReceiptNo != rk1.No || k1.Bill != nil ||
		len(k1.Photos) != 1 || k1.Photos[0] != p1 || !k1.Mine || k1.By != "阿明" {
		t.Fatalf("B-S45 2 the ask %+v", k1)
	}
	if n := pushes(t, mgr.ID, "sys.push.kc.return_ask"); n != 1 {
		t.Fatalf("B-S45 2 the manager told %d times", n)
	}
	if n := pushes(t, worker.ID, "sys.push.kc.return_ask"); n != 0 {
		t.Fatal("B-S45 2 the asker told of their own ask")
	}
	expect("B-S45 2 asked", 95000, 10000, 95000)
	_, err = ask(8, "broken", b.photo(t, worker, "p2"))
	wantCode(t, err, "RETURN_ASK_MORE")
	p3 := b.photo(t, worker, "p3")
	k2, err := ask(2, "quality", p3)
	noErr(t, err)
	mine, err = a.ReturnAsks(ctx, worker, b.branchID, true, time.Now())
	noErr(t, err)
	if len(mine.Asks) != 2 || mine.Pending != 2 || mine.Receipts[0].Lines[0].Left != 5*milli {
		t.Fatalf("B-S45 2 after two asks %+v", mine)
	}
	// someone else's store does not see it; another line is not asked of
	if _, err := a.AskReturn(ctx, worker, b.branchID, app.ReturnAskInput{LineID: line + 100000, UnitQty: milli, Reason: "broken",
		PhotoIDs: []int64{b.photo(t, worker, "p4")}}, uniq("k"), time.Now()); err == nil {
		t.Fatal("B-S45 2 a line of no goods-in of the store asked of")
	}
	// a week later it may not be asked any more
	late, err := a.ReturnAsks(ctx, worker, b.branchID, true, time.Now().Add(8*24*time.Hour))
	noErr(t, err)
	if len(late.Receipts) != 0 {
		t.Fatalf("B-S45 2 eight days on %+v", late.Receipts)
	}
	_, err = a.AskReturn(ctx, worker, b.branchID, app.ReturnAskInput{LineID: line, UnitQty: milli, Reason: "broken",
		PhotoIDs: []int64{b.photo(t, worker, "p5")}}, uniq("k"), time.Now().Add(8*24*time.Hour))
	wantCode(t, err, "VALIDATION")

	// 3.
	receive(9800)
	expect("B-S45 3 received", 193000, 20000, 193000)

	// the owner sees what the supplier would take off; the manager does not
	list, err := a.ReturnAsks(ctx, b.owner, b.branchID, false, time.Now())
	noErr(t, err)
	if list.Pending != 2 || len(list.Asks) != 2 || list.Asks[0].ID != k2.ID || *list.Asks[0].Bill != 19000 || *list.Asks[1].Bill != 28500 {
		t.Fatalf("B-S45 the owner's list %+v", list)
	}
	list, err = a.ReturnAsks(ctx, mgr, b.branchID, false, time.Now())
	noErr(t, err)
	if list.Pending != 2 || list.Asks[0].Bill != nil {
		t.Fatalf("B-S45 the manager's list %+v", list)
	}

	// 4. sent back at RK1's price; the manager may not give money back
	_, err = a.ReturnAskBack(ctx, mgr, b.branchID, k1.ID, app.AskBackInput{UnitQty: 4 * milli}, uniq("t"), ma)
	wantCode(t, err, "VALIDATION")
	_, err = a.ReturnAskBack(ctx, mgr, b.branchID, k1.ID, app.AskBackInput{Refund: &app.ReceiptPay{Way: "cash", Amount: 28500}}, uniq("t"), ma)
	if err == nil {
		t.Fatal("B-S45 4 a manager without 进货 gave money back")
	}
	expect("B-S45 4 not yet", 193000, 20000, 193000)
	back, err := a.ReturnAskBack(ctx, mgr, b.branchID, k1.ID, app.AskBackInput{}, uniq("t"), ma)
	noErr(t, err)
	if back.Status != "returned" || !strings.HasPrefix(back.DocNo, "TG-") || back.DocStatus != "posted" || back.Decider != "李经理" {
		t.Fatalf("B-S45 4 the ask %+v", back)
	}
	tg, err := a.StockDocOne(ctx, b.owner, b.branchID, *back.DocID)
	noErr(t, err)
	if *tg.Total != 28950 || *tg.Lines[0].Bill != 28500 || tg.Lines[0].UnitQty != 3*milli || tg.Lines[0].Reason != "broken" ||
		tg.SupplierName != "鲜奶行" || tg.Note != "压扁了" || len(tg.Photos) != 1 || tg.Photos[0] != p1 {
		t.Fatalf("B-S45 4 the return %+v", tg)
	}
	expect("B-S45 4 returned", 164500, 17000, 164050)
	_, err = a.ReturnAskBack(ctx, mgr, b.branchID, k1.ID, app.AskBackInput{}, uniq("t"), ma)
	wantCode(t, err, "RETURN_ASK_CLOSED")
	_, err = a.ReturnAskWaste(ctx, mgr, b.branchID, k1.ID, app.AskWasteInput{}, uniq("w"), ma)
	wantCode(t, err, "RETURN_ASK_CLOSED")
	_, err = a.RejectReturnAsk(ctx, mgr, b.branchID, k1.ID, "晚了")
	wantCode(t, err, "RETURN_ASK_CLOSED")
	expect("B-S45 4 twice", 164500, 17000, 164050)
	if n := pushes(t, worker.ID, "sys.push.kc.return_returned_body"); n != 1 {
		t.Fatalf("B-S45 4 the asker told %d times", n)
	}

	// 5. written off instead: 变质, the ask's photo
	ws, err := a.ReturnAskWaste(ctx, mgr, b.branchID, k2.ID, app.AskWasteInput{}, uniq("w"), ma)
	noErr(t, err)
	if ws.Status != "wasted" || !strings.HasPrefix(ws.DocNo, "BS-") || ws.DocStatus != "posted" {
		t.Fatalf("B-S45 5 the ask %+v", ws)
	}
	w, err := a.WasteOne(ctx, b.owner, b.branchID, *ws.DocID)
	noErr(t, err)
	if w.Reason.Code != "spoiled" || *w.Total != 19300 || len(w.Photos) != 1 || w.Photos[0] != p3 || w.Lines[0].UnitQty != 2*milli {
		t.Fatalf("B-S45 5 the waste %+v", w)
	}
	expect("B-S45 5 written off", 164500, 15000, 144750)

	// 6. refused, with why
	k3, err := ask(1, "wrong", b.photo(t, worker, "p6"))
	noErr(t, err)
	_, err = a.RejectReturnAsk(ctx, mgr, b.branchID, k3.ID, " ")
	wantCode(t, err, "NOTE_REQUIRED")
	no, err := a.RejectReturnAsk(ctx, mgr, b.branchID, k3.ID, "没坏，是包装脏了")
	noErr(t, err)
	if no.Status != "rejected" || no.NoNote != "没坏，是包装脏了" || no.DocID != nil {
		t.Fatalf("B-S45 6 %+v", no)
	}
	expect("B-S45 6 refused", 164500, 15000, 144750)
	mine, err = a.ReturnAsks(ctx, worker, b.branchID, true, time.Now())
	noErr(t, err)
	if len(mine.Asks) != 3 || mine.Pending != 0 || len(mine.Receipts) != 2 || mine.Receipts[1].ID != rk1.ID ||
		mine.Receipts[1].Lines[0].Left != 5*milli || mine.Receipts[0].Lines[0].Left != 10*milli || mine.Asks[0].NoNote == "" {
		t.Fatalf("B-S45 6 the asker's list %+v", mine)
	}
	if n := pushes(t, worker.ID, "sys.push.kc.return_rejected_body"); n != 1 {
		t.Fatalf("B-S45 6 the asker told %d times", n)
	}
	// another store's ask is not found
	other := buying(t)
	_, err = a.RejectReturnAsk(ctx, other.owner, other.branchID, k2.ID, "不是我的")
	if !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("another store's ask: %v", err)
	}
}

// Two people deciding one ask at once: one wins, the other is told it was
// decided, and only one return is written.
func TestStockReturnAskOnce(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "鲜奶行", Terms: "cash"})
	_, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 5 * milli, Price: 9000}}}, uniq("r"), b.oa)
	noErr(t, err)
	worker, _ := b.worker(t, 0)
	mine, err := a.ReturnAsks(ctx, worker, b.branchID, true, time.Now())
	noErr(t, err)
	k, err := a.AskReturn(ctx, worker, b.branchID, app.ReturnAskInput{LineID: mine.Receipts[0].Lines[0].ID, UnitQty: milli, Reason: "expired",
		PhotoIDs: []int64{b.photo(t, worker, "x")}}, uniq("k"), time.Now())
	noErr(t, err)
	errs := make(chan error, 2)
	go func() {
		_, err := a.ReturnAskBack(ctx, b.owner, b.branchID, k.ID, app.AskBackInput{Bill: i64p(8000)}, uniq("t"), b.oa)
		errs <- err
	}()
	go func() {
		_, err := a.ReturnAskWaste(ctx, b.owner, b.branchID, k.ID, app.AskWasteInput{}, uniq("w"), b.oa)
		errs <- err
	}()
	e1, e2 := <-errs, <-errs
	if (e1 == nil) == (e2 == nil) {
		t.Fatalf("both or neither: %v / %v", e1, e2)
	}
	if e := cmpOr(e1, e2); !strings.Contains(e.Error(), "decided") {
		t.Fatalf("the second: %v", e)
	}
	var docs int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_docs WHERE branch_id=$1 AND kind IN ('return', 'waste')`, b.branchID).Scan(&docs))
	if docs != 1 {
		t.Fatalf("%d docs written", docs)
	}
	b.books(t, "decided once")
}

func cmpOr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
