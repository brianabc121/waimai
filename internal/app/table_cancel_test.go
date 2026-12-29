package app_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A whole table called off (取消整桌), a dine-in bill deleted, and how a
// closed bill was paid put right (docs/ORDER_ACTIONS_DESIGN.md §12;
// docs/PRICING_CHECK.md ZT1–ZT5, samples ZT-S1 and ZT-S3;
// docs/BALANCE_CHECK.md sample ZT-S2). Every number was worked out by hand
// in those sections; never copy one from the program's output.

// ztTable is table 07 of ZT-S1: 鸡 ×2 338.00, 茶 69.00, 限量 100.00, 满 300 减 30,
// 5% service, 12% tax included. The chicken is ready, the tea is being
// made, the limited one not started.
func ztTable(t *testing.T) (*store, *app.Bill) {
	t.Helper()
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	s.promo(t, app.PromotionInput{Scope: "dine_in", Name: "堂食满减", Kind: "amount_off", Threshold: 30000, Value: 3000})
	tbl, _ := s.table(t, "07")
	b, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	b, err = a.AddBatch(ctx, b.SessionID, "staff", uniq("k"), batch(
		app.QuoteLineInput{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}},
		app.QuoteLineInput{ItemID: s.tea, Qty: 1}, app.QuoteLineInput{ItemID: s.limited, Qty: 1}), s.staff)
	noErr(t, err)
	// 338.00 + 69.00 + 100.00 = 507.00; − 30.00 = 477.00; 5% = 23.85; 500.85, 53.66 of it tax
	if tt := b.Order.Totals; tt.Subtotal != 50700 || tt.Discount != 3000 || tt.ServiceCharge != 2385 || tt.TaxAmount != 5366 || tt.Total != 50085 {
		t.Fatalf("ZT-S1 ordered: %+v; hand-worked 507.00 − 30.00 + 23.85 = 500.85, tax 53.66", tt)
	}
	for _, st := range [][2]string{{"chicken", "start"}, {"chicken", "ready"}, {"tea", "start"}} {
		_, err = a.SetItemStatus(ctx, b.Order.ID, itemByName(b.Order, st[0]).ID, st[1], s.staff)
		noErr(t, err)
	}
	b, err = a.GetBill(ctx, b.SessionID)
	noErr(t, err)
	checked(t, "ZT-S1 ordered", b.Order.ID)
	return s, b
}

// ZT-S1: the whole table is called off: every dish off the bill in one
// step, 500.85 down to 0 in one line of the ledger; what was made is the
// store's loss, what was not goes back on sale; the table is free, and
// nothing of it is a sale.
func TestPricingSampleZTS1_CancelTable(t *testing.T) {
	s, b := ztTable(t)
	ctx, a := context.Background(), testApp
	id := b.Order.ID
	day := today()
	sales := func() (int, int64) {
		t.Helper()
		r, err := a.Reconciliation(ctx, s.branchID, nil, day.From, day.To)
		noErr(t, err)
		return r.Count, r.Total
	}

	_, err := a.CancelTable(ctx, id, b.Order.Version, " ", s.staff, true)
	wantCode(t, err, "VALIDATION")
	if _, err = a.CancelTable(ctx, id, b.Order.Version+5, "客人走了", s.staff, true); !errors.Is(err, app.ErrVersion) {
		t.Fatalf("an old version: %v", err)
	}
	// dishes already made, without the permission to void them: nothing is done
	_, err = a.CancelTable(ctx, id, b.Order.Version, "客人走了", s.staff, false)
	wantCode(t, err, "VOID_NEEDS_APPROVAL")
	same, err := a.GetBill(ctx, b.SessionID)
	noErr(t, err)
	if same.Status != "open" || same.Order.Version != b.Order.Version || same.Order.Totals.Total != 50085 || len(live(same.Order)) != 3 {
		t.Fatalf("refused, yet changed: %s %+v", same.Status, same.Order.Totals)
	}
	checked(t, "ZT-S1 refused", id)

	o, err := a.CancelTable(ctx, id, b.Order.Version, "客人走了", s.staff, true)
	noErr(t, err)
	checked(t, "ZT-S1 cancelled", id)
	if tt := o.Totals; tt.Subtotal != 0 || tt.Discount != 0 || tt.ServiceCharge != 0 || tt.TaxAmount != 0 || tt.Total != 0 {
		t.Fatalf("ZT-S1 cancelled: %+v; hand-worked 0", tt)
	}
	if o.AcceptanceStatus != "cancelled" || o.CloseReason != "客人走了" || o.PaymentStatus == "paid" || o.ClosedAt == nil || len(live(o)) != 0 {
		t.Fatalf("ZT-S1 cancelled: %s %q %s %v", o.AcceptanceStatus, o.CloseReason, o.PaymentStatus, o.ClosedAt)
	}
	if kind, delta := lastMoney(t, id); kind != "void" || delta != -50085 {
		t.Fatalf("the ledger %s %d; hand-worked one line, −500.85", kind, delta)
	}
	// the void log: 338.00 + 69.00 + 100.00, the made ones lost, the kitchen told
	want := map[string]struct {
		amount      int64
		was         string
		wasted, ack bool
	}{"chicken": {33800, "ready", true, true}, "tea": {6900, "preparing", true, true}, "limited": {10000, "pending", false, false}}
	if len(o.Voids) != 3 {
		t.Fatalf("%d voids; hand-worked 3", len(o.Voids))
	}
	for _, v := range o.Voids {
		w := want[v.Name]
		if v.Amount != w.amount || v.WasStatus != w.was || v.Wasted != w.wasted || v.NeedsAck != w.ack || v.Reason != "客人走了" ||
			v.Before != 50085 || v.After != 0 {
			t.Fatalf("void %+v; hand-worked %+v, 500.85 to 0", v, w)
		}
	}
	if d := auditOf(t, id, "order.cancelled"); d["reason"] != "客人走了" || d["table"] != "07" {
		t.Fatalf("the log: %v", d)
	}
	if n, total := sales(); n != 0 || total != 0 {
		t.Fatalf("a table called off is no sale: %d orders, %d", n, total)
	}
	// the kitchen still sees it, as called off
	board, err := a.KitchenBoard(ctx, s.branchID)
	noErr(t, err)
	if i := slices.IndexFunc(board, func(x *app.Order) bool { return x.ID == id }); i < 0 || board[i].AcceptanceStatus != "cancelled" {
		t.Fatal("the kitchen's screen does not say the table is called off")
	}

	// a second tap changes nothing
	again, err := a.CancelTable(ctx, id, 0, "客人走了", s.staff, true)
	noErr(t, err)
	if again.Version != o.Version || len(again.Voids) != 3 {
		t.Fatalf("cancelled twice: version %d to %d", o.Version, again.Version)
	}
	_, err = a.AddBatch(ctx, b.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 1}), s.staff)
	wantCode(t, err, "TABLE_SESSION_CLOSED")
	// checked out by a cashier who had not seen it: nothing is charged
	_, err = a.CloseTable(ctx, b.SessionID, app.CloseInput{ExpectedManifest: o.ManifestVersion}, s.staff)
	noErr(t, err)
	if x, err := a.GetOrder(ctx, id); err != nil || x.PaymentStatus == "paid" || x.AcceptanceStatus != "cancelled" {
		t.Fatalf("checked out after it was called off: %v %v", x.PaymentStatus, err)
	}
	// the table opens for the next guests, and the last one of the limited dish is on sale again
	next, err := a.OpenTable(ctx, b.TableID, 2, nil, s.staff)
	noErr(t, err)
	_, err = a.AddBatch(ctx, next.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.limited, Qty: 1}), s.staff)
	noErr(t, err)
	checked(t, "the next guests", next.Order.ID)
}

// Nothing started yet needs no more than to cancel; an opened table with
// nothing ordered is called off too; a paid one and a delivery are not.
func TestCancelTableWhich(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	open := func(name string, lines ...app.QuoteLineInput) *app.Bill {
		t.Helper()
		tbl, _ := s.table(t, name)
		b, err := a.OpenTable(ctx, tbl, 1, nil, s.staff)
		noErr(t, err)
		if len(lines) > 0 {
			b, err = a.AddBatch(ctx, b.SessionID, "staff", uniq("k"), batch(lines...), s.staff)
			noErr(t, err)
		}
		return b
	}
	// a dish not started and a bottle from the fridge: nothing is lost
	b := open("Z1", app.QuoteLineInput{ItemID: s.tea, Qty: 1}, app.QuoteLineInput{ItemID: s.water, Qty: 2})
	o, err := a.CancelTable(ctx, b.Order.ID, b.Order.Version, "点错桌", s.staff, false)
	noErr(t, err)
	checked(t, "not started", o.ID)
	if o.AcceptanceStatus != "cancelled" || o.Totals.Total != 0 || len(o.Voids) != 2 ||
		slices.ContainsFunc(o.Voids, func(v app.OrderVoid) bool { return v.Wasted }) {
		t.Fatalf("not started: %s %d %+v", o.AcceptanceStatus, o.Totals.Total, o.Voids)
	}
	b = open("Z2")
	o, err = a.CancelTable(ctx, b.Order.ID, 0, "点错桌", s.staff, false)
	noErr(t, err)
	checked(t, "nothing ordered", o.ID)
	if o.AcceptanceStatus != "cancelled" || len(o.Voids) != 0 {
		t.Fatalf("nothing ordered: %s", o.AcceptanceStatus)
	}
	b = open("Z3", app.QuoteLineInput{ItemID: s.water, Qty: 1})
	b, err = a.CloseTable(ctx, b.SessionID, app.CloseInput{ExpectedManifest: b.Order.ManifestVersion, AmountReceived: b.Order.Totals.Total}, s.staff)
	noErr(t, err)
	_, err = a.CancelTable(ctx, b.Order.ID, 0, "点错桌", s.staff, true)
	wantCode(t, err, "TABLE_SESSION_CLOSED")
	checked(t, "a paid table", b.Order.ID)
	d := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	_, err = a.CancelTable(ctx, d.ID, 0, "点错桌", s.staff, true)
	wantCode(t, err, "INVALID_STATE")
}

// Gifts go with what earned them, and a dish taken off before keeps the
// amounts of its own void: 2 teas + 2 free waters 138.00 + 6.90 = 144.90,
// one tea off 69.00 + 3.45 = 72.45, the table called off 0.
func TestCancelTableWithGifts(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	s.gift(t, s.tea, s.water, 1, "dine_in")
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET dine_in_available = true WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	tbl, _ := s.table(t, "G2")
	b, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	b, err = a.AddBatch(ctx, b.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 2}), s.staff)
	noErr(t, err)
	b, err = a.VoidItem(ctx, itemByName(b.Order, "tea").ID, "点错", 1, s.staff)
	noErr(t, err)
	if b.Order.Totals.Total != 7245 || giftQty(b.Order) != 1 {
		t.Fatalf("one tea off: %d, %d gifts; hand-worked 72.45, 1", b.Order.Totals.Total, giftQty(b.Order))
	}
	o, err := a.CancelTable(ctx, b.Order.ID, b.Order.Version, "客人走了", s.staff, false)
	noErr(t, err)
	checked(t, "a table with gifts", o.ID)
	if kind, delta := lastMoney(t, o.ID); o.Totals.Total != 0 || len(live(o)) != 0 || kind != "void" || delta != -7245 {
		t.Fatalf("called off: %d, %d dishes left, %s %d; hand-worked 0, none, −72.45", o.Totals.Total, len(live(o)), kind, delta)
	}
	var teas []int64
	for _, v := range o.Voids {
		if v.Name == "tea" {
			teas = append(teas, v.Before, v.After)
		}
	}
	slices.Sort(teas)
	if !slices.Equal(teas, []int64{0, 7245, 7245, 14490}) || len(o.Voids) != 4 {
		t.Fatalf("%d voids, the teas %v; hand-worked 4: 144.90 to 72.45, 72.45 to 0", len(o.Voids), teas)
	}
}

// Called off and checked out at the same moment: one of them, never both.
func TestCancelTableVersusClose(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	for round := 0; round < 10; round++ {
		tbl, _ := s.table(t, uniq("T"))
		b, err := a.OpenTable(ctx, tbl, 1, nil, s.staff)
		noErr(t, err)
		b, err = a.AddBatch(ctx, b.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 1}), s.staff)
		noErr(t, err)
		var wg sync.WaitGroup
		var cancelErr, closeErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, cancelErr = a.CancelTable(ctx, b.Order.ID, b.Order.Version, "客人走了", s.staff, true)
		}()
		go func() {
			defer wg.Done()
			_, closeErr = a.CloseTable(ctx, b.SessionID, app.CloseInput{ExpectedManifest: b.Order.ManifestVersion, AmountReceived: b.Order.Totals.Total}, s.staff)
		}()
		wg.Wait()
		o, err := a.GetOrder(ctx, b.Order.ID)
		noErr(t, err)
		checked(t, "both at once", o.ID)
		paid := o.PaymentStatus == "paid"
		// a check-out that comes second finds the table closed and charges nothing
		if closeErr != nil || paid == (cancelErr == nil) || paid == (o.AcceptanceStatus == "cancelled") {
			t.Fatalf("round %d: cancel %v, close %v: %s %s", round, cancelErr, closeErr, o.AcceptanceStatus, o.PaymentStatus)
		}
		if cancelErr != nil {
			wantCode(t, cancelErr, "TABLE_SESSION_CLOSED")
		}
	}
}

// ZT-S2: the guest paid 456.00 of 579.00 from their stored value (principal
// 380.00, bonus 76.00); the table is called off and all of it goes back in
// one journal: 1,000.00 and 200.00 as before.
func TestBalanceSampleZTS2_CancelTablePaidFromBalance(t *testing.T) {
	s := newStoredStore(t)
	plainStore(t, s.store)
	ctx, a := context.Background(), testApp
	set, ice := s.goods(t, "套餐", 45600), s.goods(t, "芒果冰沙", 12300)
	cust, _ := customer(t)
	s.topupByCode(t, cust, s.big)
	holdsStored(t, "topped up", cust, s.branchID, 100000, 20000)
	tbl, _ := s.table(t, "08")
	b, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	in := batch(app.QuoteLineInput{ItemID: set, Qty: 1})
	in.Customer = cust
	b, err = a.AddBatch(ctx, b.SessionID, "qr", uniq("k"), in, app.Actor{Type: "guest"})
	noErr(t, err)
	b, err = a.PayTableFromCredit(ctx, b.SessionID, cust, 45600, uniq("k"))
	noErr(t, err)
	paidFrom(t, "ZT-S2 paid", b.Order, 45600, 45600, 38000, 7600)
	holdsStored(t, "ZT-S2 paid", cust, s.branchID, 62000, 12400)
	b, err = a.AddBatch(ctx, b.SessionID, "qr", uniq("k"), batch(app.QuoteLineInput{ItemID: ice, Qty: 1}), app.Actor{Type: "guest"})
	noErr(t, err)
	paidFrom(t, "ZT-S2 one more", b.Order, 57900, 45600, 38000, 7600)

	n := journals(t, b.Order.ID)
	o, err := a.CancelTable(ctx, b.Order.ID, b.Order.Version, "客人走了", s.staff, true)
	noErr(t, err)
	paidFrom(t, "ZT-S2 cancelled", o, 0, 0, 0, 0)
	holdsStored(t, "ZT-S2 cancelled", cust, s.branchID, 100000, 20000)
	if got := journals(t, o.ID); got != n+1 {
		t.Fatalf("%d journals; hand-worked one more than %d", got, n)
	}
	_, err = a.CancelTable(ctx, o.ID, 0, "客人走了", s.staff, true)
	noErr(t, err)
	if got := journals(t, o.ID); got != n+1 {
		t.Fatalf("a second tap: %d journals", got)
	}
	walletClean(t)
}

// A dine-in bill is deleted as any order (docs/ORDER_ACTIONS_DESIGN.md §5):
// an open table is called off first, in the same step; one released or
// called off already as it is; one checked out never.
func TestTableDeleteAndRestore(t *testing.T) {
	s, b := ztTable(t)
	ctx, a := context.Background(), testApp
	id := b.Order.ID
	on := func(scope string) bool {
		t.Helper()
		return slices.Contains(orderIDs(allOrders(t, s.branchID, scope, app.AllKinds{})), id)
	}
	_, err := a.DeleteTable(ctx, id, b.Order.Version, " ", s.staff, true)
	wantCode(t, err, "VALIDATION")
	_, err = a.DeleteTable(ctx, id, b.Order.Version, "开错桌", s.staff, false)
	wantCode(t, err, "VOID_NEEDS_APPROVAL")
	if x, err := a.GetOrder(ctx, id); err != nil || x.AcceptanceStatus != "accepted" || x.DeletedAt != nil || x.Version != b.Order.Version {
		t.Fatalf("refused, yet changed: %s %v", x.AcceptanceStatus, err)
	}
	o, err := a.DeleteTable(ctx, id, b.Order.Version, "开错桌", s.staff, true)
	noErr(t, err)
	checked(t, "deleted", id)
	if o.AcceptanceStatus != "cancelled" || o.CloseReason != "开错桌" || o.DeletedAt == nil || o.Totals.Total != 0 {
		t.Fatalf("deleted: %s %q %v %d", o.AcceptanceStatus, o.CloseReason, o.DeletedAt, o.Totals.Total)
	}
	if on("active") || on("history") || !on("deleted") {
		t.Fatal("a deleted table is on the deleted list only")
	}
	if bill, err := a.GetBill(ctx, b.SessionID); err != nil || bill.Status != "closed" {
		t.Fatalf("the table is not free: %v %v", bill.Status, err)
	}
	again, err := a.DeleteTable(ctx, id, 0, "", s.staff, false)
	noErr(t, err)
	if again.Version != o.Version {
		t.Fatalf("deleted twice: version %d to %d", o.Version, again.Version)
	}
	o, err = a.RestoreOrder(ctx, id, s.staff)
	noErr(t, err)
	checked(t, "restored", id)
	if o.AcceptanceStatus != "cancelled" || o.DeletedAt != nil || !on("history") || on("deleted") || on("active") {
		t.Fatalf("restored: %s, in the history only", o.AcceptanceStatus)
	}
	// closed already: no reason needed
	_, err = a.DeleteTable(ctx, id, 0, "", s.staff, false)
	noErr(t, err)

	// released, nothing ordered
	free, err := a.OpenTable(ctx, b.TableID, 2, nil, s.staff)
	noErr(t, err)
	_, err = a.ReleaseTable(ctx, free.SessionID, s.staff)
	noErr(t, err)
	_, err = a.DeleteTable(ctx, free.Order.ID, 0, "", s.staff, false)
	noErr(t, err)
	checked(t, "a released table deleted", free.Order.ID)

	// checked out: the store's takings
	paid, err := a.OpenTable(ctx, b.TableID, 2, nil, s.staff)
	noErr(t, err)
	paid, err = a.AddBatch(ctx, paid.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 1}), s.staff)
	noErr(t, err)
	_, err = a.CloseTable(ctx, paid.SessionID, app.CloseInput{ExpectedManifest: paid.Order.ManifestVersion, AmountReceived: paid.Order.Totals.Total}, s.staff)
	noErr(t, err)
	_, err = a.DeleteTable(ctx, paid.Order.ID, 0, "x", s.staff, true)
	deleteRefused(t, "checked out", err, "done")
	checked(t, "checked out", paid.Order.ID)
	d := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	_, err = a.DeleteTable(ctx, d.ID, 0, "x", s.staff, true)
	wantCode(t, err, "INVALID_STATE")
}

// ZT-S3: a table of 174.48 closed in cash, 200.00 given: 174.00, 26.00 of
// change. It was a card after all: 174.48, received 174.48, no change; the
// drawer 174.00 less. Back to cash: 174.48, not rounded again. Another
// table, 378.00 with 400.00 given, was GCash: 378.00 received.
func TestPricingSampleZTS3_TablePaymentPutRight(t *testing.T) {
	g := newGZShop(t, nil)
	cashRuleOn(t, 100, "down")
	ctx, a := context.Background(), mapsOn()
	table := func(name string, price, cash int64) *app.Order {
		t.Helper()
		tbl, err := a.SaveTable(ctx, g.branchID, 0, app.TableInput{Name: name, Active: true})
		noErr(t, err)
		b, err := a.OpenTable(ctx, tbl, 2, nil, g.staff)
		noErr(t, err)
		b, err = a.AddBatch(ctx, b.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: g.item(t, name, price), Qty: 1}), g.staff)
		noErr(t, err)
		b = finishKitchen(t, b)
		_, err = a.SetOrderPayment(ctx, b.Order.ID, app.PayInput{Type: "card"}, g.staff)
		wantCode(t, err, "INVALID_STATE")
		b, err = a.CloseTable(ctx, b.SessionID, app.CloseInput{ExpectedManifest: b.Order.ManifestVersion, AmountReceived: cash, PayType: "cash"}, g.staff)
		noErr(t, err)
		return b.Order
	}
	drawer := g.recon(t).Cash.Expected
	o := table("P1", 17448, 20000)
	if o.Totals.Total != 17400 || *o.AmountReceived != 20000 {
		t.Fatalf("closed: %d received %d; hand-worked 174.00, 200.00", o.Totals.Total, *o.AmountReceived)
	}
	if e := g.recon(t).Cash.Expected; e != drawer+17400 {
		t.Fatalf("the drawer %d to %d; hand-worked +174.00", drawer, e)
	}
	o, err := a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "card"}, g.staff)
	noErr(t, err)
	checked(t, "ZT-S3 by card after all", o.ID)
	if o.Totals.Total != 17448 || o.Totals.CashRound != 0 || o.PayType != "card" || o.PaymentStatus != "paid" ||
		*o.AmountReceived != 17448 || cashSum(t, o.ID) != 0 {
		t.Fatalf("by card: total %d round %d %s %s received %d; hand-worked 174.48, 0, received 174.48", o.Totals.Total,
			o.Totals.CashRound, o.PayType, o.PaymentStatus, *o.AmountReceived)
	}
	if e := g.recon(t).Cash.Expected; e != drawer {
		t.Fatalf("the drawer %d; hand-worked %d as before the table", e, drawer)
	}
	o, err = a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "cash"}, g.staff)
	noErr(t, err)
	checked(t, "ZT-S3 cash again", o.ID)
	if o.Totals.Total != 17448 || *o.AmountReceived != 17448 || o.PayType != "cash" {
		t.Fatalf("cash again: %d received %d; hand-worked 174.48", o.Totals.Total, *o.AmountReceived)
	}
	if e := g.recon(t).Cash.Expected; e != drawer+17448 {
		t.Fatalf("the drawer %d to %d; hand-worked +174.48", drawer, e)
	}

	o = table("P2", 37800, 40000)
	o, err = a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "online", ChannelID: payPH(t, g.store)}, g.staff)
	noErr(t, err)
	checked(t, "ZT-S3 by GCash", o.ID)
	if o.Totals.Total != 37800 || *o.AmountReceived != 37800 || o.PayMethod != "GCash" {
		t.Fatalf("by GCash: %d received %d %q; hand-worked 378.00, 378.00", o.Totals.Total, *o.AmountReceived, o.PayMethod)
	}
	walletClean(t)
}
