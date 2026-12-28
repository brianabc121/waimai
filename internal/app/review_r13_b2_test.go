package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The second batch of review bea0966 (docs/reviews/R13-bea0966.md §7.2): the
// rest of the amounts, the balances and the stock. The amounts are worked by
// hand in PRICING_CHECK.md (PS-S20, KC-S39).

// B58-1: orders that cannot be read are looked at again side by side, and
// more than twenty of them stopped the whole night's check: nothing was
// written down, nobody told, and it began again every ten minutes.
//
//	45 orders, every other one broken: 22 unreadable, and one more of the
//	readable ones 1.00 too much. The night writes 23 down.
func TestR13NightOfUnreadableOrders(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	var ids []int64
	for range 45 {
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{ServiceType: "pickup",
			Member: app.MemberInput{Phone: "+639172230058", Source: "wechat"}, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}})
		noErr(t, err)
		ids = append(ids, out.Order.ID)
	}
	var broken []int64
	for i := 1; i < len(ids); i += 2 {
		broken = append(broken, ids[i])
	}
	var total int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT total FROM orders WHERE id = $1`, ids[0]).Scan(&total))
	mend := func() {
		_, err := a.DB.Exec(ctx, `DELETE FROM order_discounts WHERE order_id = ANY($1)`, broken)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE orders SET total = $2 WHERE id = $1`, ids[0], total)
		noErr(t, err)
	}
	t.Cleanup(mend)
	// a share no number of cents: the order cannot be worked out again
	_, err := a.DB.Exec(ctx, `INSERT INTO order_discounts (order_id, branch_id, kind, funded_by, name, amount, per_line)
		SELECT x, $2, 'promotion', 'store', 'x', 0, '{"1": 0.5}' FROM unnest($1::bigint[]) x`, broken, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET total = $2 WHERE id = $1`, ids[0], total+100)
	noErr(t, err)

	n, err := a.RecheckOrders(ctx, ids)
	noErr(t, err)
	if n != len(broken)+1 || len(broken) != 22 {
		t.Fatalf("%d orders written down, want 22 that cannot be read and one that does not add up", n)
	}
	var unread, wrong, runs int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE live LIKE '查不了：%'), count(*) FILTER (WHERE live NOT LIKE '查不了：%')
		FROM stored_faults WHERE kind = 'order_money' AND fixed_at IS NULL AND ref_id = ANY($1)`, ids).Scan(&unread, &wrong))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stored_checks WHERE kind = 'order_money' AND checked = 45 AND wrong = 23`).Scan(&runs))
	if unread != 22 || wrong != 1 || runs != 1 {
		t.Fatalf("written down: %d unread, %d wrong, %d runs noted", unread, wrong, runs)
	}
	// put right, the next night closes them
	mend()
	n, err = a.RecheckOrders(ctx, ids)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("%d wrong once put right", n)
	}
}

// PS-S20 (F14-5): the sheet of the first courier, left open at desk B while
// desk A wrote that one down as failed and booked a second one.
//
//	E 251.00 + 49.00 = 300.00 cash on delivery
//	Ben takes it for 90.00 and hands over 300.00: the counter +300.00
//	A: refused, 90.00 → Ben has 300.00 back: the counter +0
//	Ana takes it for 60.00 and hands over 300.00: the counter +300.00
//	B, still on Ben: nothing (it was Ana's delivery failed, her 300.00 given
//	  back and 90.00 for her 60.00)
//	Ana delivers: 300.00 taken, couriers 90.00 + 60.00 = 150.00
func TestPricingSamplePSS20_SheetOfTheCourierBefore(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	before := reconToday(t, p.store)
	counter := func(step string, want int64) {
		t.Helper()
		if r := reconToday(t, p.store); r.Cash.Counter != before.Cash.Counter+want {
			t.Fatalf("PS-S20 %s: the counter %d → %d, hand-worked %+d", step, before.Cash.Counter, r.Cash.Counter, want)
		}
	}
	job := func(id int64) int64 {
		t.Helper()
		b, err := a.Dispatch(ctx, p.branchID)
		noErr(t, err)
		if b.Couriers[id] == nil {
			t.Fatalf("no courier has order %d", id)
		}
		return b.Couriers[id].ID
	}
	o := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	o, err := withCourier(t, a, o.ID, 30000, "Ben", 9000, p.staff)
	noErr(t, err)
	checked(t, "PS-S20 with Ben", o.ID)
	counter("Ben hands over 300.00", 30000)
	ben := job(o.ID)

	refused := app.CourierFailInput{JobID: ben, Code: "refused", Fee: i64(9000)}
	o, err = a.CourierFail(ctx, o.ID, refused, p.staff)
	noErr(t, err)
	checked(t, "PS-S20 Ben back", o.ID)
	counter("Ben has it back", 0)
	// the very same tap again is said yes to, anything else of it is not lost
	o, err = a.CourierFail(ctx, o.ID, refused, p.staff)
	noErr(t, err)
	_, err = a.CourierFail(ctx, o.ID, app.CourierFailInput{JobID: ben, Code: "address", Fee: i64(0)}, p.staff)
	wantCode(t, err, "COURIER_ENDED")

	o, err = withCourier(t, a, o.ID, 30000, "Ana", 6000, p.staff)
	noErr(t, err)
	checked(t, "PS-S20 with Ana", o.ID)
	counter("Ana hands over 300.00", 30000)
	ana := job(o.ID)

	// desk B confirms what it had open, and taps the other two of Ben's too
	_, err = a.CourierFail(ctx, o.ID, refused, p.staff)
	wantCode(t, err, "COURIER_ENDED")
	if d := detailsOf(err); d["service"] != "Lalamove" || d["status"] != "failed" {
		t.Fatalf("what came of Ben: %v", d)
	}
	_, err = a.CourierDone(ctx, o.ID, p.staff, ben)
	wantCode(t, err, "COURIER_ENDED")
	_, err = a.CourierCancel(ctx, o.ID, i64(0), "", p.staff, ben)
	wantCode(t, err, "COURIER_ENDED")
	// a courier of another order is none of this one's
	_, err = a.CourierDone(ctx, o.ID, p.staff, ana+1_000_000)
	wantCode(t, err, "VALIDATION")
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.FulfillmentStatus != "out_for_delivery" || o.PaymentStatus != "paid" || o.Totals.Total != 30000 {
		t.Fatalf("PS-S20 after desk B: %s %s %d; hand-worked on the way, paid, 300.00", o.FulfillmentStatus, o.PaymentStatus, o.Totals.Total)
	}
	checked(t, "PS-S20 after desk B", o.ID)
	counter("desk B changes nothing", 30000)

	for range 2 {
		o, err = a.CourierDone(ctx, o.ID, p.staff, ana)
		noErr(t, err)
	}
	checked(t, "PS-S20 delivered by Ana", o.ID)
	counter("delivered", 30000)
	r := reconToday(t, p.store)
	if fee, n := r.Couriers.Fee-before.Couriers.Fee, r.Couriers.Count-before.Couriers.Count; fee != 15000 || n != 2 {
		t.Fatalf("PS-S20 the couriers: %d for %d, hand-worked 150.00 for 2", n, fee)
	}
	if r.Total != before.Total+30000 {
		t.Fatalf("PS-S20 takings %d → %d, hand-worked +300.00", before.Total, r.Total)
	}
}

// F14-5, the other way out: called off, and the same tap again.
func TestR13CourierCalledOffTwice(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	o := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	o, err := withCourier(t, a, o.ID, 30000, "Ben", 9000, p.staff)
	noErr(t, err)
	b, err := a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	ben := b.Couriers[o.ID].ID
	for range 2 {
		o, err = a.CourierCancel(ctx, o.ID, i64(0), "没来", p.staff, ben)
		noErr(t, err)
		if o.FulfillmentStatus != "awaiting_handoff" || o.PaymentStatus != "unpaid" || o.Due != 30000 {
			t.Fatalf("called off: %s %s due %d", o.FulfillmentStatus, o.PaymentStatus, o.Due)
		}
	}
	checked(t, "called off twice", o.ID)
	_, err = a.CourierCancel(ctx, o.ID, i64(4000), "没来", p.staff, ben)
	wantCode(t, err, "COURIER_ENDED")
	_, err = a.CourierFail(ctx, o.ID, app.CourierFailInput{JobID: ben, Code: "refused"}, p.staff)
	wantCode(t, err, "COURIER_ENDED")
	_, err = a.CourierDone(ctx, o.ID, p.staff, ben)
	wantCode(t, err, "COURIER_ENDED")
}

// KC-S39 (B01…B08-1, F05a+F05b-6): a receipt whose answer was lost, sent
// again from its draft with the price put right, is not said to be all in.
//
//	milk 1,000 ml for 95.00 sent; 95.00 is in the books
//	the same with 90.00: refused, the goods the same, the books not: 95.00 stays
func TestStockSampleKCS39_SentAgainAtAnotherPrice(t *testing.T) {
	b := buying(t)
	s := b.stockStore
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	milk, tea := s.ids["milk"], s.ids["tea"]
	line := func(item, qty, amount int64) app.ReceiptLineInput {
		return app.ReceiptLineInput{StockItemID: item, UnitQty: qty * milli, Amount: &amount}
	}
	is := func(step string, err error, goods, books bool) {
		t.Helper()
		wantCode(t, err, "STOCK_DOC_SENT")
		if d := details(t, err); d["same_goods"] != goods || d["same_books"] != books {
			t.Fatalf("KC-S39 %s: the same goods %v, the same books %v; want %v and %v", step, d["same_goods"], d["same_books"], goods, books)
		}
	}
	key := uniq("r")
	post := func(in app.ReceiptInput) error {
		_, err := a.PostReceipt(ctx, nil, s.branchID, in, key, sys)
		return err
	}
	in := func(fee int64, lines ...app.ReceiptLineInput) app.ReceiptInput {
		return app.ReceiptInput{SupplierName: "乳业", Fee: fee, Lines: lines}
	}
	first := in(0, line(milk, 1000, 9500), line(tea, 200, 4000))
	first.Note = "早上到的"
	first.Lines[0].InvoiceName, first.Lines[0].NoteUnit = "鲜奶", "ml"
	noErr(t, post(first))
	is("no note, no names off the paper, the other way round", post(in(0, line(tea, 200, 4000), line(milk, 1000, 9500))), true, true)
	is("another price", post(in(0, line(milk, 1000, 9000), line(tea, 200, 4000))), true, false)
	is("a delivery fee", post(in(500, line(milk, 1000, 9500), line(tea, 200, 4000))), true, false)
	gift := line(milk, 1000, 0)
	gift.Gift = true
	is("the milk given for nothing", post(in(0, gift, line(tea, 200, 4000))), true, false)
	is("another quantity", post(in(0, line(milk, 900, 9500), line(tea, 200, 4000))), false, false)
	if q, v := s.level(t, "milk"); q != 1000*milli || v != 9500 {
		t.Fatalf("KC-S39 the milk: %d for %d, hand-worked 1,000 ml for 95.00", q, v)
	}

	// given back to the supplier at another price
	sup := b.supplier(t, app.SupplierInput{Name: "退货乳业", Terms: "month", TermsDays: 30})
	amt := int64(1900)
	_, err := a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{
		{StockItemID: milk, UnitQty: 200 * milli, Amount: &amt}}}, uniq("r"), sys)
	noErr(t, err)
	key = uniq("t")
	back := func(amount int64, note string) error {
		_, err := a.PostReturn(ctx, nil, s.branchID, app.ReturnInput{SupplierID: sup, Note: note, Lines: []app.ReturnLineInput{
			{StockItemID: milk, UnitQty: 100 * milli, Bill: &amount, Reason: "broken"}}}, key, sys)
		return err
	}
	noErr(t, back(950, "坏了"))
	is("a return without its note", back(950, ""), true, true)
	is("a return at another price", back(900, "坏了"), true, false)
	s.clean(t, "KC-S39")
	walletClean(t)
}

// F18+F19-2: what a customer paid for an order of a run that is off, and
// what of it went back: the list says what is still to go back.
//
//	160.00 paid, the run called off: 160.00 to give back
//	60.00 given back: 160.00 − 60.00 = 100.00; the rest: nothing
func TestR13RunOwesBackWhatIsLeft(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, r.branchID)
	noErr(t, err)
	gc := r.payCode(t)
	lat, lng := r.lat, r.lng
	run, err := a.StartGroupRun(ctx, r.branchID, r.owner, app.GroupRunIn{Mode: "drop", PlaceName: "Tower", PlaceLat: &lat, PlaceLng: &lng,
		ServeAt: r.serve, Fee: 1000, Pay: "first"})
	noErr(t, err)
	ann, phone := customer(t)
	o := r.place(t, run, phone, runLine(r.rice, 1))
	tok := r.token
	_, err = a.ClaimRunPay(ctx, tok, ann, app.RunPayIn{ChannelID: gc, ProofID: proof(t, tok, ann), Amount: i64(16000)})
	noErr(t, err)
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, true), r.owner)
	noErr(t, err)
	owes := func(step string, want int64) {
		t.Helper()
		rows, err := a.GroupRunOrders(ctx, r.branchID, run.ID, r.owner)
		noErr(t, err)
		if len(rows) != 1 || rows[0].OwedBack != want {
			t.Fatalf("%s: the list %s, want %d to give back", step, toJSON(t, rows), want)
		}
		checked(t, step, o.ID)
	}
	owes("paid", 0)
	_, err = a.CancelGroupRun(ctx, r.branchID, run.ID, r.owner, "厨房停电")
	noErr(t, err)
	owes("called off", 16000)
	_, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{Amount: i64(6000), Note: "GCash 转回", IdemKey: uniq("k")}, r.staff)
	noErr(t, err)
	owes("60.00 went back", 10000)
	_, err = a.RefundOverpaid(ctx, o.ID, app.OverpaidInput{Note: "GCash 转回", IdemKey: uniq("k")}, r.staff)
	noErr(t, err)
	owes("all of it went back", 0)
}

// F18+F19-4: the rate stays 5% and the most an order goes: a merchant who is
// charged 50.00 of a 4,200.00 order pays 210.00 then, and the note a week
// before said "5%" as today.
func TestR13FeeRateLosesItsMost(t *testing.T) {
	s, other := plainFeeStore(t, nil), plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	notes := feeTexts(t)
	bp, admin := 500, adminActor(t)
	set := func(x *feeStore, cap int64, starts *time.Time) {
		t.Helper()
		in := app.FeeRateInput{Scope: "merchant", MerchantID: x.merchantID, Kinds: []string{"goods"}, Source: "mall", RateBP: &bp, StartsAt: starts}
		if cap > 0 {
			in.Cap, in.CapCurrency = cap, "PHP"
		}
		_, err := a.SaveFeeRate(ctx, admin, uniq("rate"), in)
		noErr(t, err)
	}
	set(s, 5000, nil)
	set(other, 5000, nil)
	_, err := a.FeeRateNotes(ctx) // whatever other tests left to tell is told first
	noErr(t, err)
	feeNotesSent(t)
	clear(notes)
	starts := time.Now().Add(8 * 24 * time.Hour)
	set(s, 0, &starts)
	set(other, 8000, &starts)
	_, err = a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	if n := notes[s.branchID]; len(n) != 1 || !strings.Contains(n[0], "5%（每单不再封顶）") || !strings.Contains(n[0], "no longer a most an order") {
		t.Fatalf("the most is gone: %q", n)
	}
	if n := notes[other.branchID]; len(n) != 1 || !strings.Contains(n[0], "每单最多 ₱80") || strings.Contains(n[0], "不再封顶") {
		t.Fatalf("a higher most: %q", n)
	}
}
