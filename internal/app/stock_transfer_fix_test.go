package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// E1 and E2 (brian chose A, 2026-12-13): goods go only between stores of
// the same money, and no more than the store has to use.
//
// KC-S25 (docs/PRICING_CHECK.md, KC10, KC16): 生珍珠 given to 总店 for
// nothing goes to BGC 店.
//
//	总店 1,000 g 送的 (0.00); BGC 店 1,000 g bought for 300.00
//	1,001 g cannot go: 总店 has 1,000 g (TRANSFER_OVER)
//	DB-0001 600 g: 400 g left to use, 500 g cannot go; called back
//	DB-0003 1,000 g: 总店 gives 1,000 g at its average 0.00 → 0 g / 0.00
//	BGC 店 takes in 1,000 g at 0.00 × 1,000 ÷ 1,000 = 0.00, as goods given
//	(KC16): 2,000 g / 300.00 (0.15 / g), its last price still 300.00 for
//	1,000 g, not 0.00
func TestStockSampleKCS25_SameMoneyNoMore(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	hq := s.branchID
	bgc := s.secondStore(t, "BGC")
	sg := s.secondStore(t, "Singapore")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET currency='SGD' WHERE id=$1`, sg)
	noErr(t, err)
	pearl := s.ids["rawPearl"]

	// E1: not to a store of another money, nor a template for it
	l := []app.TransferLineInput{{StockItemID: pearl, UnitQty: 100 * milli}}
	_, err = a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: sg, Lines: l}, "", sys)
	wantCode(t, err, "TRANSFER_CURRENCY")
	_, err = a.SendTransfer(ctx, nil, sg, app.TransferInput{ToBranch: hq, Lines: l}, "", sys)
	wantCode(t, err, "TRANSFER_CURRENCY")
	_, err = a.SaveStockTemplate(ctx, nil, hq, 0, app.StockTemplateInput{Kind: "transfer", Name: "去新加坡", OtherBranch: &sg,
		Lines: []app.StockTemplateLineInput{tplLine(pearl, nil, "fixed", 1)}}, sys)
	wantCode(t, err, "TRANSFER_CURRENCY")
	list, err := a.StockTransfers(ctx, nil, hq)
	noErr(t, err)
	if len(list.Stores) != 2 || list.Stores[0].Currency != "PHP" || list.Stores[1].Currency != "SGD" {
		t.Fatalf("KC-S25 the other stores and their money %+v", list.Stores)
	}
	st, err := a.StockStores(ctx, nil, hq, "", time.Now())
	noErr(t, err)
	for _, r := range st.Stores {
		if want := map[int64]string{hq: "PHP", bgc: "PHP", sg: "SGD"}[r.ID]; r.Currency != want {
			t.Fatalf("KC-S25 全部门店: %s in %q, want %q", r.Name, r.Currency, want)
		}
	}

	// 总店 has 1,000 g given for nothing; BGC 店 bought 1,000 g for 300.00
	_, err = a.PostReceipt(ctx, nil, hq, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{{StockItemID: pearl,
		UnitQty: 1000 * milli, Gift: true}}}, uniq("r"), sys)
	noErr(t, err)
	amt := int64(30000)
	_, err = a.PostReceipt(ctx, nil, bgc, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{{StockItemID: pearl,
		UnitQty: 1000 * milli, Amount: &amt}}}, uniq("r"), sys)
	noErr(t, err)
	level := func(step string, b, qty, amt int64) {
		t.Helper()
		if q, v := levelAt(t, b, pearl); q != qty*milli || v != amt {
			t.Fatalf("KC-S25 %s: store %d %d / %d, want %d / %d", step, b, q, v, qty*milli, amt)
		}
	}
	level("given", hq, 1000, 0)
	level("bought", bgc, 1000, 30000)

	// E2: no more than there is to use
	_, err = a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 1001 * milli}}}, "", sys)
	wantCode(t, err, "TRANSFER_OVER")
	if d := details(t, err); d["have"] != "1000 g" || d["want"] != "1001 g" || d["name"] != "t-rawPearl" {
		t.Fatalf("KC-S25 over: %+v", d)
	}
	d1, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 600 * milli}}}, "", sys)
	noErr(t, err)
	_, err = a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 500 * milli}}}, "", sys)
	wantCode(t, err, "TRANSFER_OVER")
	if d := details(t, err); d["have"] != "400 g" {
		t.Fatalf("KC-S25 400 g left to use: %+v", d)
	}
	_, err = a.CallBackTransfer(ctx, nil, hq, d1.ID, sys)
	noErr(t, err)
	d, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 1000 * milli}}}, "", sys)
	noErr(t, err)
	got, err := a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{}, sys)
	noErr(t, err)
	if *got.Total != 0 || *got.GotTotal != 0 || *got.LossTotal != 0 || got.LossState != "" {
		t.Fatalf("KC-S25 DB-0003 taken in %+v", got)
	}
	level("DB-0003 taken in", hq, 0, 0)
	level("DB-0003 taken in", bgc, 2000, 30000)
	var la, lq int64
	var gift bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_amt, last_qty FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`, bgc, pearl).
		Scan(&la, &lq))
	if la != 30000 || lq != 1000*milli {
		t.Fatalf("KC-S25 BGC 店's last price %d for %d: in at nothing, it stays", la, lq)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT gift FROM stock_moves WHERE branch_id=$1 AND doc_id=$2 AND kind='transfer_in'`, bgc, d.ID).Scan(&gift))
	if !gift {
		t.Fatal("KC-S25 in at nothing is as goods given")
	}
	cleanAt(t, "KC-S25", hq)
	cleanAt(t, "KC-S25", bgc)
}

// G1 (brian chose A, 2026-12-13): what came short is taken in with a
// photo; the sending store, to bear it, agrees or does not, and the head
// office then says who bears it. Nothing of the amounts changes: 总店 sent
// 5,000 g (600.00), BGC 店 took in 4,800 g (576.00), 24.00 lost on the way.
func TestStockTransferShortAsked(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	hq := s.branchID
	bgc := s.secondStore(t, "BGC")
	mid, _ := merchantOf(t, hq)
	pearl := s.ids["rawPearl"]
	s.receive(t, "rawPearl", 10000, 120000)
	send := func(g int64) *app.TransferDoc {
		t.Helper()
		d, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
			Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: g * milli}}}, "", sys)
		noErr(t, err)
		return d
	}
	short := func(d *app.TransferDoc, g int64, by string) *app.TransferDoc {
		t.Helper()
		ph, err := a.AddStockPhoto(ctx, nil, bgc, fakeJPEG("came"))
		noErr(t, err)
		got, err := a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{Lines: []app.TransferGot{{LineID: d.Lines[0].ID,
			Got: g * milli}}, LossBy: by, PhotoIDs: []int64{ph}}, sys)
		noErr(t, err)
		return got
	}
	waste := func(step string, b, want int64) {
		t.Helper()
		w, err := a.WasteReport(ctx, nil, b, time.Now().Add(time.Minute))
		noErr(t, err)
		if *w.Total != want {
			t.Fatalf("%s: store %d's waste %d, want %d", step, b, *w.Total, want)
		}
	}
	counts := func(b int64) map[string]int {
		t.Helper()
		ov, err := a.StockOverview(ctx, nil, b)
		noErr(t, err)
		return ov.Counts
	}

	// the photo is needed only when something came short
	d := send(5000)
	_, err := a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{Lines: []app.TransferGot{{LineID: d.Lines[0].ID,
		Got: 4800 * milli}}}, sys)
	wantCode(t, err, "TRANSFER_PHOTO")
	other, err := a.AddStockPhoto(ctx, nil, hq, fakeJPEG("not here"))
	noErr(t, err)
	_, err = a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{Lines: []app.TransferGot{{LineID: d.Lines[0].ID,
		Got: 4800 * milli}}, PhotoIDs: []int64{other}}, sys)
	wantCode(t, err, "VALIDATION")
	got := short(d, 4800, "from")
	if got.LossState != "asked" || len(got.Photos) != 1 || *got.LossTotal != 2400 {
		t.Fatalf("DB-0001 short: %+v", got)
	}
	// both stores see the photo
	if _, err := a.StockPhotoFile(ctx, hq, got.Photos[0], false); err != nil {
		t.Fatalf("总店 sees the photo: %v", err)
	}
	if c := counts(hq); c["transfer_short"] != 1 {
		t.Fatalf("总店 is asked: %v", c)
	}
	if c := counts(bgc); c["transfer_short"] != 0 {
		t.Fatalf("BGC 店 is not asked: %v", c)
	}
	waste("DB-0001 asked", hq, 2400)

	// only the sending store answers; not agreeing says why
	_, err = a.AnswerTransferLoss(ctx, nil, bgc, d.ID, app.TransferLossAnswer{Agree: true}, sys)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.AnswerTransferLoss(ctx, nil, hq, d.ID, app.TransferLossAnswer{Note: "  "}, sys)
	wantCode(t, err, "VALIDATION")
	ans, err := a.AnswerTransferLoss(ctx, nil, hq, d.ID, app.TransferLossAnswer{Note: "装车时称过是 5000 g"}, sys)
	noErr(t, err)
	if ans.LossState != "disputed" || ans.LossNote != "装车时称过是 5000 g" || ans.LossAnsweredAt == nil || ans.LossBy != "from" {
		t.Fatalf("DB-0001 not agreed: %+v", ans)
	}
	_, err = a.AnswerTransferLoss(ctx, nil, hq, d.ID, app.TransferLossAnswer{Agree: true}, sys)
	wantCode(t, err, "TRANSFER_LOSS_CLOSED")
	if c := counts(hq); c["transfer_short"] != 0 {
		t.Fatalf("总店 answered: %v", c)
	}
	cleanAt(t, "DB-0001 disputed", hq)

	// the head office's 要处理的 has it, at 总店
	boss := ownerUser(t, s.ownerName)
	scope, err := a.HQScopeFor(ctx, boss, mid)
	noErr(t, err)
	ov, err := a.HQOverviewOf(ctx, scope, boss, "", 0, time.Now())
	noErr(t, err)
	var todo *app.HQTodo
	for i, x := range ov.Todos {
		if x.Kind == "transfer_loss" {
			todo = &ov.Todos[i]
		}
	}
	if todo == nil || todo.BranchID != hq || todo.N != 1 || !todo.Warn {
		t.Fatalf("要处理的: %+v", ov.Todos)
	}
	// a store manager does not decide; the boss does, from either store
	mgr := uniq("m")
	_, err = a.CreateStaff(ctx, bgc, app.NewUser{Username: mgr, Password: "password1", DisplayName: "mgr", Role: "manager"})
	noErr(t, err)
	_, err = a.DecideTransferLoss(ctx, ownerUser(t, mgr), bgc, d.ID, "to", sys)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.DecideTransferLoss(ctx, nil, bgc, d.ID, "to", sys)
	wantCode(t, err, "FORBIDDEN")
	list, err := a.StockTransfers(ctx, boss, bgc)
	noErr(t, err)
	if !list.CanDecide {
		t.Fatal("the boss may decide")
	}
	dec, err := a.DecideTransferLoss(ctx, boss, bgc, d.ID, "to", app.Actor{Type: "staff", ID: boss.ID})
	noErr(t, err)
	if dec.LossState != "decided" || dec.LossBy != "to" || dec.LossDecidedAt == nil || *dec.LossTotal != 2400 || *dec.GotTotal != 57600 {
		t.Fatalf("DB-0001 decided: %+v", dec)
	}
	_, err = a.DecideTransferLoss(ctx, boss, hq, d.ID, "from", sys)
	wantCode(t, err, "TRANSFER_LOSS_CLOSED")
	// the 24.00 moves to BGC 店's waste; the books do not move (KC10)
	waste("DB-0001 decided", hq, 0)
	waste("DB-0001 decided", bgc, 2400)
	if q, v := levelAt(t, hq, pearl); q != 5000*milli || v != 60000 {
		t.Fatalf("总店 after deciding %d / %d", q, v)
	}
	if q, v := levelAt(t, bgc, pearl); q != 4800*milli || v != 57600 {
		t.Fatalf("BGC 店 after deciding %d / %d", q, v)
	}
	ov, err = a.HQOverviewOf(ctx, scope, boss, "", 0, time.Now())
	noErr(t, err)
	for _, x := range ov.Todos {
		if x.Kind == "transfer_loss" {
			t.Fatalf("decided, nothing to look at: %+v", x)
		}
	}

	// 总店 agrees to the next; one borne by BGC 店 itself asks nobody
	d2 := short(send(1000), 900, "from")
	ag, err := a.AnswerTransferLoss(ctx, nil, hq, d2.ID, app.TransferLossAnswer{Agree: true}, sys)
	noErr(t, err)
	if ag.LossState != "agreed" || ag.LossBy != "from" || *ag.LossTotal != 1200 {
		t.Fatalf("DB-0002 agreed: %+v", ag)
	}
	d3 := short(send(1000), 900, "to")
	if d3.LossState != "" {
		t.Fatalf("DB-0003 borne by BGC 店: %+v", d3)
	}
	_, err = a.AnswerTransferLoss(ctx, nil, hq, d3.ID, app.TransferLossAnswer{Agree: true}, sys)
	wantCode(t, err, "TRANSFER_LOSS_CLOSED")
	waste("the end", hq, 1200)
	waste("the end", bgc, 2400+1200)
	cleanAt(t, "the end", hq)
	cleanAt(t, "the end", bgc)
}

// G2 (brian chose A, 2026-12-13): a store does not close with transfers on
// the way, a loss not settled, or stock left on its book; what can go goes
// to another store in one go, and the store closes once it is taken in.
func TestHQCloseStoreStock(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	hq := s.branchID
	bgc := s.secondStore(t, "BGC")
	sg := s.secondStore(t, "Singapore")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET currency='SGD' WHERE id=$1`, sg)
	noErr(t, err)
	mid, _ := merchantOf(t, hq)
	boss := ownerUser(t, s.ownerName)
	scope, err := a.HQScopeFor(ctx, boss, mid)
	noErr(t, err)
	amt := func(v int64) *int64 { return &v }
	_, err = a.PostReceipt(ctx, nil, bgc, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: s.ids["rawPearl"], UnitQty: 2000 * milli, Amount: amt(26000)},
		{StockItemID: s.ids["sugar"], UnitQty: 500 * milli, Amount: amt(6500)}}}, uniq("r"), sys)
	noErr(t, err)

	blk, err := a.HQCloseCheck(ctx, scope, bgc)
	noErr(t, err)
	if blk.StockItems != 2 || blk.StockAmount != 32500 || blk.Movable != 2 || blk.Transfers != 0 || len(blk.Targets) != 1 || blk.Targets[0].ID != hq {
		t.Fatalf("BGC 店 has stock left: %+v", blk)
	}
	err = a.HQCloseStore(ctx, scope, bgc)
	wantCode(t, err, "CLOSE_BLOCKED")
	if d := details(t, err); d["stock_items"] != 2 || d["stock_amount"] != int64(32500) || d["movable"] != 2 {
		t.Fatalf("CLOSE_BLOCKED details %+v", d)
	}
	// not to a store of another money; the platform looking only looks
	_, err = a.HQStockOut(ctx, scope, bgc, sg, "")
	wantCode(t, err, "TRANSFER_CURRENCY")
	ro := *scope
	ro.ReadOnly = true
	_, err = a.HQStockOut(ctx, &ro, bgc, hq, "")
	wantCode(t, err, "FORBIDDEN")

	key := uniq("out")
	out, err := a.HQStockOut(ctx, scope, bgc, hq, key)
	noErr(t, err)
	again, err := a.HQStockOut(ctx, scope, bgc, hq, key)
	noErr(t, err)
	if len(again) != 1 || again[0].ID != out[0].ID {
		t.Fatalf("the same key, the same transfer: %+v / %+v", out, again)
	}
	if len(out) != 1 || len(out[0].Lines) != 2 || out[0].Note != "关店，剩货全部调走" || out[0].Status != "sent" {
		t.Fatalf("剩货全部调走: %+v", out)
	}
	blk, err = a.HQCloseCheck(ctx, scope, bgc)
	noErr(t, err)
	if blk.Transfers != 1 || blk.StockItems != 2 || blk.Movable != 0 {
		t.Fatalf("on the way, the book stays until taken in: %+v", blk)
	}
	wantCode(t, a.HQCloseStore(ctx, scope, bgc), "CLOSE_BLOCKED")
	blk, err = a.HQCloseCheck(ctx, scope, hq)
	noErr(t, err)
	if blk.Transfers != 1 {
		t.Fatalf("总店 has it coming: %+v", blk)
	}

	_, err = a.ReceiveTransfer(ctx, nil, hq, out[0].ID, app.TransferReceiveInput{}, sys)
	noErr(t, err)
	if q, v := levelAt(t, hq, s.ids["rawPearl"]); q != 2000*milli || v != 26000 {
		t.Fatalf("总店 took in the pearls %d / %d", q, v)
	}
	blk, err = a.HQCloseCheck(ctx, scope, bgc)
	noErr(t, err)
	if blk.Transfers != 0 || blk.StockItems != 0 || blk.StockAmount != 0 || blk.Movable != 0 {
		t.Fatalf("nothing left at BGC 店: %+v", blk)
	}
	cleanAt(t, "G2 moved", hq)
	cleanAt(t, "G2 moved", bgc)
	_, err = a.HQStockOut(ctx, scope, bgc, hq, "")
	wantCode(t, err, "VALIDATION")
	noErr(t, a.HQCloseStore(ctx, scope, bgc))
}

// details are an error's details.
func details(t *testing.T, err error) map[string]any {
	t.Helper()
	e, ok := err.(*app.Error)
	if !ok {
		t.Fatalf("not an app error: %v", err)
	}
	d, _ := e.Details.(map[string]any)
	return d
}

// ownerUser signs a person in to the back office, with their head office.
func ownerUser(t *testing.T, username string) *app.User {
	t.Helper()
	_, u, err := testApp.LoginTo(context.Background(), username, "password1", app.EntryOffice)
	noErr(t, err)
	return u
}
