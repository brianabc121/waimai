package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 营业中盘点 (docs/INVENTORY_DESIGN.md 27.18; brian chose Q1–Q7 A on
// 2026-12-13): KC-S28 a waste waiting to be approved, KC-S29 a line written
// with no network, KC-S30 a stock item kept in two places, KC-S31 理论 vs
// 实际 each item by its own last two counts.

// minutesAgo moves what happened now back so many minutes: moves, orders,
// documents (by the SQL given, $1 the id). Stock moves are never changed
// (KC1): their time is moved with the triggers off, as tamper does.
func minutesAgo(t *testing.T, min int, sql string, id int64) {
	t.Helper()
	ctx := context.Background()
	tx, err := testApp.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `SET LOCAL session_replication_role = replica`)
	noErr(t, err)
	_, err = tx.Exec(ctx, fmt.Sprintf(sql, fmt.Sprintf("interval '%d minutes'", min)), id)
	noErr(t, err)
	noErr(t, tx.Commit(ctx))
}

// sameNow: the book of a moment gone by, rebuilt from the moves, is the
// book of now when the moment is now (the same sums as a line written now).
func sameNow(t *testing.T, step string, branchID, item int64) {
	t.Helper()
	ctx := context.Background()
	live, err := testApp.CountSnapshot(ctx, branchID, item, nil)
	noErr(t, err)
	at := time.Now().Add(time.Second)
	then, err := testApp.CountSnapshot(ctx, branchID, item, &at)
	noErr(t, err)
	if live != then {
		t.Fatalf("%s: now %v, rebuilt %v", step, live, then)
	}
}

// KC-S28 (G1, Q1 A): tea 1,000 g for 1,200.00 (1.20 / g). 小林 on the
// workbench spills 500 g and writes it down: 600.00 is over the store's
// ₱500 line, so BS-0001 waits for the owner; the book stays 1,000 g /
// 1,200.00, the shelf has 500 g. Counted while it waits: 500 g against
// 1,000 + 0 − 500 = 500, a difference of 0 (before the fix: −500 g,
// −600.00, then approving BS-0001 took 600.00 again: 0 g / 0.00 with 500 g
// on the shelf). BS-0001 approved: 500 g out at 1.20, −600.00: 500 g /
// 600.00, the shelf. 小林 spills 450 g more, BS-0002 waits (540.00): counted
// 50 g against 500 − 450 = 50, 0 again. The owner refuses BS-0002 (it was
// not so): the book 500 g, the shelf 50 g; the next count finds 50 g against
// 500: −450 g × 1.20 = −540.00, 50 g / 60.00. In all 950 g gone, 1,140.00 =
// 600.00 + 540.00.
func TestStockSampleKCS28_WasteWaiting(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	tea := s.ids["tea"]
	s.receive(t, "tea", 1000, 120000)
	name := uniq("w")
	wid, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "小林", Role: "rider"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET stock_acts='{view,waste,count}' WHERE user_id=$1 AND branch_id=$2`, wid, s.branchID)
	noErr(t, err)
	_, worker, err := a.LoginTo(ctx, name, "password1", app.EntryWork)
	noErr(t, err)
	_, owner, err := a.LoginTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	wa, oa := app.Actor{Type: "staff", ID: worker.ID}, app.Actor{Type: "staff", ID: owner.ID}
	reasons, err := a.WasteReasons(ctx, s.branchID, false)
	noErr(t, err)
	var spilled int64
	for _, r := range reasons {
		if r.Code == "spilled" {
			spilled = r.ID
		}
	}
	spill := func(step string, g int64) *app.Waste {
		t.Helper()
		w, err := a.CreateWaste(ctx, worker, s.branchID, app.WasteInput{ReasonID: spilled,
			Lines: []app.WasteLineInput{{StockItemID: tea, UnitQty: g * milli}}}, uniq("k"), wa)
		noErr(t, err)
		if w.Status != "waiting" {
			t.Fatalf("KC-S28 %s: the waste is %s, not waiting", step, w.Status)
		}
		return w
	}
	level := func(step string, qty, amt int64) {
		t.Helper()
		if q, v := s.level(t, "tea"); q != qty*milli || v != amt {
			t.Fatalf("KC-S28 %s: %d / %d, want %d g / %d", step, q, v, qty, amt)
		}
	}
	no := false
	sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "茶叶", Blind: &no, AutoPost: true, ItemIDs: []int64{tea}}, sys)
	noErr(t, err)
	// counted: what is written, what there should have been, what it came to
	count := func(step string, g, wantWaiting, wantDiff, wantAmt int64, hint string) *app.StockCount {
		t.Helper()
		c, err := a.StartCount(ctx, owner, s.branchID, sh.ID, oa)
		noErr(t, err)
		l := countLine(t, c, tea)
		var hints []string
		for _, h := range l.Hints {
			hints = append(hints, fmt.Sprintf("%s %s %v", h.Kind, h.No, val(h.Qty)))
		}
		if fmt.Sprint(hints) != hint || val(l.Waiting) != nilIfZero(wantWaiting*milli) {
			t.Fatalf("KC-S28 %s, before it is counted: hints %v, waiting %v", step, hints, val(l.Waiting))
		}
		if hint != "[]" && (len(c.Cutoff) != 1 || c.Cutoff[0].Kind != "waste" || c.Cutoff[0].Items != 1) {
			t.Fatalf("KC-S28 %s: what to look at first %+v", step, c.Cutoff)
		}
		c, err = a.CountLine(ctx, worker, s.branchID, c.ID, tea, app.CountLineInput{Qty: ptr64(g * milli)}, wa)
		noErr(t, err)
		c, err = a.SubmitCount(ctx, owner, s.branchID, c.ID, oa)
		noErr(t, err)
		if c.Status == "submitted" && c.Over > 0 { // past the store's line: the owner takes it
			c, err = a.PostCount(ctx, owner, s.branchID, c.ID, oa)
			noErr(t, err)
		}
		l = countLine(t, c, tea)
		if c.Status != "posted" || val(l.Waiting) != wantWaiting*milli || val(l.Diff) != wantDiff*milli || val(l.Amount) != wantAmt {
			t.Fatalf("KC-S28 %s: %s, waiting %v, off by %v, %v", step, c.Status, val(l.Waiting), val(l.Diff), val(l.Amount))
		}
		s.clean(t, "KC-S28 "+step)
		return c
	}

	// 1. BS-0001 waits: the book as it was
	bs1 := spill("BS-0001", 500)
	level("BS-0001 waits", 1000, 120000)
	sameNow(t, "KC-S28 BS-0001 waits", s.branchID, tea)
	count("1. counted while BS-0001 waits", 500, 500, 0, 0, fmt.Sprintf("[waste %s %d]", bs1.No, 500*milli))
	level("1. counted", 1000, 120000)
	// 2. approved: off the book now, at 1.20
	_, err = a.ApproveWaste(ctx, owner, s.branchID, bs1.ID, oa)
	noErr(t, err)
	level("2. BS-0001 approved", 500, 60000)
	s.clean(t, "KC-S28 2")
	// 3. BS-0002 waits, counted: 0 again
	bs2 := spill("BS-0002", 450)
	count("3. counted while BS-0002 waits", 50, 450, 0, 0, fmt.Sprintf("[waste %s %d]", bs2.No, 450*milli))
	// 4. refused: the next count finds it short
	_, err = a.RejectWaste(ctx, owner, s.branchID, bs2.ID, "没有洒这么多", oa)
	noErr(t, err)
	level("4. BS-0002 refused", 500, 60000)
	count("4. counted after BS-0002 was refused", 50, 0, -450, -54000, "[]")
	level("4. counted", 50, 6000)
}

// KC-S29 (G3, Q3 A; G6): tea 1,000 g for 120.00 (0.12 / g); a cup of red
// tea takes 10 g.
//
//	−120 分 1,000 g in                        book 1,000 g / 120.00
//	 −50 分 five cups ordered (A–E)           book 950 g / 114.00, shelf 1,000 g
//	 −45 分 A and B begun
//	 −40 分 PD written on a phone with no network: 1,000 g
//	 −30 分 A–D made (40 g off the shelf); F and G ordered: book 930 g / 111.60
//	 now   it comes in, written 40 minutes ago
//
// Its book is of −40 分: 950 g, not made 50 g (of it 20 g being made, A and
// B), what there should have been 1,000 g: 0. Written now instead (before
// the fix), the same 1,000 g found 930 + 30 = 960: +40 g, +4.80 that never
// was. Taken: nothing moves, 930 g / 111.60.
//
//	−20 分 E, F, G made; 5 g spilled, not written down: shelf 925 g
//	−15 分 PD-B written with no network: 925 g
//	now   PD-C counted now: 925 g against 930: −5 g × 0.12 = −0.60,
//	      taken: 925 g / 111.00; then PD-B comes in, written 15 minutes ago
//
// PD-B's book is of −15 分: 930 g (PD-C's −5 g came after), so it is −5 g
// too, the same 5 g: PD-C changed its book after it was written (KC9), it
// waits and, taken, changes nothing: 925 g / 111.00. Before the fix it was
// written against the book of now and the count_seq of now. In all 75 g
// out, 9.00: 70 g sold (8.40), 5 g short (0.60).
//
// Written a day and more before it comes in, the book is of when it came
// in, and the line says so (late).
func TestStockSampleKCS29_Offline(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	tea := s.ids["tea"]
	red := s.recipeItem(t, "红茶", 3000, app.RecipeRow{StockItemID: tea, Qty: 10 * milli})
	s.receive(t, "tea", 1000, 12000)
	minutesAgo(t, 120, `UPDATE stock_moves SET created_at = created_at - %s WHERE stock_item_id = $1`, tea)
	no, yes := false, true
	sheet := func(name string) int64 {
		t.Helper()
		sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: name, Blind: &no, AutoPost: true, ItemIDs: []int64{tea}}, sys)
		noErr(t, err)
		return sh.ID
	}
	order := func(step string, min int) *app.Order {
		t.Helper()
		o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: red, Qty: 1}})
		checked(t, "KC-S29 "+step, o.ID)
		minutesAgo(t, min, `UPDATE orders SET created_at = created_at - %s WHERE id = $1`, o.ID)
		minutesAgo(t, min, `UPDATE stock_moves SET created_at = created_at - %s WHERE order_id = $1`, o.ID)
		return o
	}
	items := func(sql string, min int, os ...*app.Order) {
		t.Helper()
		for _, o := range os {
			minutesAgo(t, min, sql, o.ID)
		}
	}
	level := func(step string, qty, amt int64) {
		t.Helper()
		if q, v := s.level(t, "tea"); q != qty*milli || v != amt {
			t.Fatalf("KC-S29 %s: %d / %d, want %d g / %d", step, q, v, qty, amt)
		}
	}
	write := func(c *app.StockCount, g int64, ago time.Duration) *app.StockCount {
		t.Helper()
		in := app.CountLineInput{Qty: ptr64(g * milli)}
		if ago > 0 {
			ms := ago.Milliseconds()
			in.Ago = &ms
		}
		c, err := a.CountLine(ctx, nil, s.branchID, c.ID, tea, in, s.staff)
		noErr(t, err)
		return c
	}
	near := func(at *time.Time, ago time.Duration) bool {
		return at != nil && time.Since(*at) > ago-time.Minute && time.Since(*at) < ago+time.Minute
	}

	cA, err := a.StartCount(ctx, nil, s.branchID, sheet("收档"), s.staff)
	noErr(t, err)
	minutesAgo(t, 60, `UPDATE stock_docs SET created_at = created_at - %s WHERE id = $1`, cA.ID)
	var os []*app.Order
	for _, k := range []string{"A", "B", "C", "D", "E"} {
		os = append(os, order(k+" ordered", 50))
	}
	items(`UPDATE order_items SET prep_status='preparing', prep_started_at = now() - %s WHERE order_id = $1`, 45, os[0], os[1])
	items(`UPDATE order_items SET prep_status='ready', ready_at = now() - %s WHERE order_id = $1`, 30, os[:4]...)
	os = append(os, order("F ordered", 30), order("G ordered", 30))
	level("seven ordered", 930, 11160)
	sameNow(t, "KC-S29 seven ordered", s.branchID, tea)

	// written 40 minutes ago, with no network
	cA = write(cA, 1000, 40*time.Minute)
	l := countLine(t, cA, tea)
	if val(l.Book) != int64(950*milli) || val(l.Pending) != int64(50*milli) || val(l.Making) != int64(20*milli) ||
		val(l.Waiting) != int64(0) || val(l.Diff) != int64(0) || val(l.Amount) != int64(0) || l.Late || !near(l.WrittenAt, 40*time.Minute) ||
		!near(l.CountedAt, 40*time.Minute) {
		t.Fatalf("KC-S29 written 40 minutes ago: book %v, not made %v (being made %v), waiting %v → %v, %v; written %v, late %v",
			val(l.Book), val(l.Pending), val(l.Making), val(l.Waiting), val(l.Diff), val(l.Amount), l.WrittenAt, l.Late)
	}
	// the same written now: what was on the shelf then is not now
	now, err := a.StartCount(ctx, nil, s.branchID, sheet("现在写"), s.staff)
	noErr(t, err)
	now = write(now, 1000, 0)
	if l := countLine(t, now, tea); val(l.Book) != int64(930*milli) || val(l.Pending) != int64(30*milli) || val(l.Making) != int64(0) ||
		val(l.Diff) != int64(40*milli) || val(l.Amount) != int64(480) || l.WrittenAt != nil {
		t.Fatalf("KC-S29 written now: book %v, not made %v → %v, %v", val(l.Book), val(l.Pending), val(l.Diff), val(l.Amount))
	}
	_, err = a.VoidCount(ctx, nil, s.branchID, now.ID, s.staff)
	noErr(t, err)
	cA, err = a.SubmitCount(ctx, nil, s.branchID, cA.ID, s.staff)
	noErr(t, err)
	if cA.Status != "posted" || val(cA.Loss) != int64(0) || val(cA.Gain) != int64(0) {
		t.Fatalf("KC-S29 PD-A taken: %s %v / %v", cA.Status, val(cA.Loss), val(cA.Gain))
	}
	level("PD-A taken", 930, 11160)
	s.clean(t, "KC-S29 PD-A")

	// PD-B written 15 minutes ago; PD-C counted now and taken first
	cB, err := a.StartCount(ctx, nil, s.branchID, sheet("B"), s.staff)
	noErr(t, err)
	minutesAgo(t, 25, `UPDATE stock_docs SET created_at = created_at - %s WHERE id = $1`, cB.ID)
	items(`UPDATE order_items SET prep_status='ready', ready_at = now() - %s WHERE order_id = $1`, 20, os[4:]...)
	for _, o := range os {
		checked(t, "KC-S29 made", o.ID)
	}
	cC, err := a.StartCount(ctx, nil, s.branchID, sheet("C"), s.staff)
	noErr(t, err)
	cC = write(cC, 925, 0)
	cC, err = a.SubmitCount(ctx, nil, s.branchID, cC.ID, s.staff)
	noErr(t, err)
	if l := countLine(t, cC, tea); cC.Status != "posted" || val(l.Diff) != int64(-5*milli) || val(l.Amount) != int64(-60) {
		t.Fatalf("KC-S29 PD-C: %s %v %v", cC.Status, val(l.Diff), val(l.Amount))
	}
	level("PD-C taken", 925, 11100)
	sameNow(t, "KC-S29 PD-C taken", s.branchID, tea)
	cB = write(cB, 925, 15*time.Minute)
	if l := countLine(t, cB, tea); val(l.Book) != int64(930*milli) || val(l.Pending) != int64(0) || l.Overtaken != cC.No ||
		cB.Overtaken != 1 || l.Diff != nil || !near(l.WrittenAt, 15*time.Minute) {
		t.Fatalf("KC-S29 PD-B written before PD-C was taken: book %v, not made %v, overtaken %q (%d), off by %v",
			val(l.Book), val(l.Pending), l.Overtaken, cB.Overtaken, val(l.Diff))
	}
	cB, err = a.SubmitCount(ctx, nil, s.branchID, cB.ID, s.staff)
	noErr(t, err)
	if cB.Status != "submitted" {
		t.Fatalf("KC-S29 PD-B was taken at once: %s", cB.Status)
	}
	cB, err = a.PostCount(ctx, nil, s.branchID, cB.ID, s.staff)
	noErr(t, err)
	if val(cB.Loss) != int64(0) || val(cB.Gain) != int64(0) {
		t.Fatalf("KC-S29 PD-B taken: %v / %v", val(cB.Loss), val(cB.Gain))
	}
	level("PD-B taken", 925, 11100)
	s.clean(t, "KC-S29 PD-B")

	// a day and more: the book of when it came in, and late
	_, err = a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "盲盘", Blind: &yes, ItemIDs: []int64{tea}}, sys)
	noErr(t, err)
	cD, err := a.StartCount(ctx, nil, s.branchID, sheet("D"), s.staff)
	noErr(t, err)
	minutesAgo(t, 26*60, `UPDATE stock_docs SET created_at = created_at - %s WHERE id = $1`, cD.ID)
	cD = write(cD, 925, 25*time.Hour)
	if l := countLine(t, cD, tea); !l.Late || !near(l.WrittenAt, 25*time.Hour) || !near(l.CountedAt, 0) ||
		val(l.Book) != int64(925*milli) || val(l.Diff) != int64(0) {
		t.Fatalf("KC-S29 written a day before: late %v, written %v, counted %v, book %v → %v", l.Late, l.WrittenAt, l.CountedAt,
			val(l.Book), val(l.Diff))
	}
	// within a minute is now; never before the count was begun
	cE, err := a.StartCount(ctx, nil, s.branchID, sheet("E"), s.staff)
	noErr(t, err)
	minutesAgo(t, 5, `UPDATE stock_docs SET created_at = created_at - %s WHERE id = $1`, cE.ID)
	cE = write(cE, 925, 30*time.Second)
	if l := countLine(t, cE, tea); l.WrittenAt != nil || !near(l.CountedAt, 0) {
		t.Fatalf("KC-S29 written 30 seconds ago: %v %v", l.WrittenAt, l.CountedAt)
	}
	// (5 minutes ago PD-C was not taken yet: the book 930 g, PD-C took it first)
	cE = write(cE, 925, 2*time.Hour)
	if l := countLine(t, cE, tea); !near(l.WrittenAt, 5*time.Minute) || val(l.Book) != int64(930*milli) || l.Overtaken != cC.No {
		t.Fatalf("KC-S29 written before the count was begun: %v, book %v, overtaken %q", l.WrittenAt, val(l.Book), l.Overtaken)
	}
	for _, c := range []*app.StockCount{cD, cE} {
		_, err = a.VoidCount(ctx, nil, s.branchID, c.ID, s.staff)
		noErr(t, err)
	}
}

// Written with no network, the book of then is less what transfers on the
// way held then: sent before it was written and taken in after (KC10).
func TestStockCountOfflineTransfer(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	tea := s.ids["tea"]
	bgc := s.secondStore(t, "BGC")
	s.receive(t, "tea", 1000, 12000)
	minutesAgo(t, 120, `UPDATE stock_moves SET created_at = created_at - %s WHERE stock_item_id = $1`, tea)
	no := false
	sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "茶叶", Blind: &no, ItemIDs: []int64{tea}}, sys)
	noErr(t, err)
	c, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
	noErr(t, err)
	minutesAgo(t, 60, `UPDATE stock_docs SET created_at = created_at - %s WHERE id = $1`, c.ID)
	d, err := a.SendTransfer(ctx, nil, s.branchID, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: tea, UnitQty: 200 * milli}}}, "", sys)
	noErr(t, err)
	minutesAgo(t, 30, `UPDATE stock_docs SET created_at = created_at - %s WHERE id = $1`, d.ID)
	sameNow(t, "the transfer on the way", s.branchID, tea)
	// on the way: what to look at first
	c, err = a.StockCountOne(ctx, nil, s.branchID, c.ID)
	noErr(t, err)
	if l := countLine(t, c, tea); len(l.Hints) != 1 || l.Hints[0].Kind != "transfer_out" || l.Hints[0].No != d.No ||
		val(l.Hints[0].Qty) != int64(200*milli) || l.Hints[0].Who == "" || len(c.Cutoff) != 1 {
		t.Fatalf("the transfer on the way: %+v / %+v", l.Hints, c.Cutoff)
	}
	_, err = a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{}, sys)
	noErr(t, err)
	ms := (20 * time.Minute).Milliseconds()
	c, err = a.CountLine(ctx, nil, s.branchID, c.ID, tea, app.CountLineInput{Qty: ptr64(800 * milli), Ago: &ms}, s.staff)
	noErr(t, err)
	if l := countLine(t, c, tea); val(l.Book) != int64(800*milli) || val(l.Diff) != int64(0) || len(l.Hints) != 0 {
		t.Fatalf("written while the transfer was on the way: book %v → %v, hints %+v", val(l.Book), val(l.Diff), l.Hints)
	}
	_, err = a.VoidCount(ctx, nil, s.branchID, c.ID, s.staff)
	noErr(t, err)
}

// KC-S30 (G4, Q4 A): milk 3,000 ml for 285.00 (0.095 / ml), kept in 吧台冰箱
// and 后仓. A count has milk under both places. 吧台冰箱 counted, 1,000 ml:
// the line is not counted yet (后仓 is not). 后仓 counted, 1,800 ml: the
// line is 2,800 ml against the book of then, 3,000 ml: −200 ml × 0.095 =
// −19.00, taken: 2,800 ml / 266.00. Written as one line, it is refused.
func TestStockSampleKCS30_Places(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	milk := s.ids["milk"]
	bar, err := a.SaveStockPlace(ctx, s.branchID, 0, "吧台冰箱", false)
	noErr(t, err)
	back, err := a.SaveStockPlace(ctx, s.branchID, 0, "后仓", false)
	noErr(t, err)
	_, err = a.SaveStockItem(ctx, s.branchID, milk, app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml", Places: []int64{bar, back}}, sys)
	noErr(t, err)
	_, err = a.SaveStockItem(ctx, s.branchID, s.ids["tea"], app.StockItemInput{Class: "raw", Name: "t-tea", Unit: "g", Places: []int64{bar}}, sys)
	noErr(t, err)
	s.receive(t, "milk", 3000, 28500, "tea", 1000, 12000)
	no := false
	sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "吧台", Blind: &no, AutoPost: true, PlaceIDs: []int64{bar}}, sys)
	noErr(t, err)
	c, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
	noErr(t, err)
	l := countLine(t, c, milk)
	var places []string
	for _, p := range c.Places {
		places = append(places, fmt.Sprintf("%s %d/%d", p.Name, p.Counted, p.Lines))
	}
	if len(l.Parts) != 2 || l.Parts[0].PlaceID != bar || l.Parts[1].PlaceID != back || l.Parts[1].Place != "后仓" ||
		!slices.Equal(places, []string{"吧台冰箱 0/2", "后仓 0/1"}) || len(countLine(t, c, s.ids["tea"]).Parts) != 0 {
		t.Fatalf("KC-S30 milk in two places: %+v, places %v", l.Parts, places)
	}
	_, err = a.CountLine(ctx, nil, s.branchID, c.ID, milk, app.CountLineInput{Qty: ptr64(2800 * milli)}, s.staff)
	wantCode(t, err, "COUNT_PARTS")
	part := func(place, ml int64) {
		t.Helper()
		c, err = a.CountLine(ctx, nil, s.branchID, c.ID, milk, app.CountLineInput{Qty: ptr64(ml * milli), PlaceID: &place}, s.staff)
		noErr(t, err)
	}
	part(bar, 1000)
	if l := countLine(t, c, milk); l.Qty != nil || val(l.Parts[0].Qty) != int64(1000*milli) || l.Parts[1].Qty != nil || l.Diff != nil {
		t.Fatalf("KC-S30 吧台冰箱 counted: %v %+v", val(l.Qty), l.Parts)
	}
	part(back, 1800)
	l = countLine(t, c, milk)
	if val(l.Qty) != int64(2800*milli) || val(l.Book) != int64(3000*milli) || val(l.Diff) != int64(-200*milli) || val(l.Amount) != int64(-1900) {
		t.Fatalf("KC-S30 both counted: %v against %v → %v, %v", val(l.Qty), val(l.Book), val(l.Diff), val(l.Amount))
	}
	places = nil
	for _, p := range c.Places {
		places = append(places, fmt.Sprintf("%s %d/%d", p.Name, p.Counted, p.Lines))
	}
	if !slices.Equal(places, []string{"吧台冰箱 1/2", "后仓 1/1"}) {
		t.Fatalf("KC-S30 the places: %v", places)
	}
	part(bar, 1000) // written again: the same
	_, err = a.CountLine(ctx, nil, s.branchID, c.ID, s.ids["tea"], app.CountLineInput{Qty: ptr64(1000 * milli)}, s.staff)
	noErr(t, err)
	c, err = a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff)
	noErr(t, err)
	if c.Status != "posted" || val(c.Loss) != int64(-1900) {
		t.Fatalf("KC-S30 taken: %s %v", c.Status, val(c.Loss))
	}
	if q, v := s.level(t, "milk"); q != 2800*milli || v != 26600 {
		t.Fatalf("KC-S30 milk %d / %d, want 2,800 ml / 266.00", q, v)
	}
	s.clean(t, "KC-S30")

	// asked again: both places again
	sh2, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "吧台复盘", Blind: &no, PlaceIDs: []int64{bar}}, sys)
	noErr(t, err)
	c2, err := a.StartCount(ctx, nil, s.branchID, sh2.ID, s.staff)
	noErr(t, err)
	for _, p := range []int64{bar, back} {
		c2, err = a.CountLine(ctx, nil, s.branchID, c2.ID, milk, app.CountLineInput{Qty: ptr64(1400 * milli), PlaceID: &p}, s.staff)
		noErr(t, err)
	}
	c2, err = a.SubmitCount(ctx, nil, s.branchID, c2.ID, s.staff)
	noErr(t, err)
	c2, err = a.RecountCount(ctx, nil, s.branchID, c2.ID, []int64{milk}, nil, s.staff)
	noErr(t, err)
	if l := countLine(t, c2, milk); l.Qty != nil || l.Parts[0].Qty != nil || l.Parts[1].Qty != nil || val(l.FirstQty) != int64(2800*milli) {
		t.Fatalf("KC-S30 asked again: %v %+v first %v", val(l.Qty), l.Parts, val(l.FirstQty))
	}
	_, err = a.VoidCount(ctx, nil, s.branchID, c2.ID, s.staff)
	noErr(t, err)
}

// KC-S31 (G5, Q5 A): tea 1,000 g for 120.00 (0.12 / g), milk 1,000 ml for
// 95.00 (0.095 / ml), counted in turn. PD-1 counts tea (1,000 g, 0); ten
// red teas sold (10 g each, 100 g, 12.00); PD-2 counts milk (1,000 ml, 0);
// two fresh milks sold (200 ml each, 400 ml, 38.00); PD-3 counts both: tea
// 880 g against 900 (−20 g, −2.40), milk 580 ml against 600 (−20 ml,
// −1.90). No two counts have both; each by its own last two:
//
//	tea  PD-1→PD-3: open 1,000 g / 120.00, in 0, close 880 g / 105.60,
//	     theory 100 g / 12.00, actual 120 g / 14.40, unexplained 20 g /
//	     2.40, 20% of what it should have used
//	milk PD-2→PD-3: open 1,000 ml / 95.00, close 580 ml / 55.10, theory
//	     400 ml / 38.00, actual 420 ml / 39.90, unexplained 20 ml / 1.90, 5%
func TestStockSampleKCS31_GapByItem(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	tea, milk := s.ids["tea"], s.ids["milk"]
	red := s.recipeItem(t, "红茶", 3000, app.RecipeRow{StockItemID: tea, Qty: 10 * milli})
	fresh := s.recipeItem(t, "鲜奶", 6000, app.RecipeRow{StockItemID: milk, Qty: 200 * milli})
	s.receive(t, "tea", 1000, 12000, "milk", 1000, 9500)
	no := false
	count := func(step string, lines map[int64]int64) *app.StockCount {
		t.Helper()
		var ids []int64
		for id := range lines {
			ids = append(ids, id)
		}
		sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: step, Blind: &no, AutoPost: true, ItemIDs: ids}, sys)
		noErr(t, err)
		c, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
		noErr(t, err)
		for id, q := range lines {
			c, err = a.CountLine(ctx, nil, s.branchID, c.ID, id, app.CountLineInput{Qty: ptr64(q * milli)}, s.staff)
			noErr(t, err)
		}
		c, err = a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff)
		noErr(t, err)
		if c.Status != "posted" {
			t.Fatalf("KC-S31 %s: %s", step, c.Status)
		}
		return c
	}
	sell := func(step string, item int64, n int) {
		t.Helper()
		o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: item, Qty: n}})
		_, err := a.DB.Exec(ctx, `UPDATE order_items SET prep_status='ready', ready_at=now() WHERE order_id=$1`, o.ID)
		noErr(t, err)
		checked(t, "KC-S31 "+step, o.ID)
	}
	p1 := count("PD-1", map[int64]int64{tea: 1000})
	sell("ten red teas", red, 10)
	p2 := count("PD-2", map[int64]int64{milk: 1000})
	sell("two fresh milks", fresh, 2)
	p3 := count("PD-3", map[int64]int64{tea: 880, milk: 580})
	if val(p3.Loss) != int64(-430) {
		t.Fatalf("KC-S31 PD-3 came to %v, want −4.30", val(p3.Loss))
	}
	s.clean(t, "KC-S31")
	// two counts: one stock item each
	g, err := a.StockGapReport(ctx, nil, s.branchID, p2.ID, p3.ID, false)
	noErr(t, err)
	if len(g.Rows) != 1 || g.Rows[0].StockItemID != milk {
		t.Fatalf("KC-S31 PD-2→PD-3: %+v", g.Rows)
	}
	g, err = a.StockGapReport(ctx, nil, s.branchID, 0, 0, true)
	noErr(t, err)
	if !g.ByItem || len(g.Rows) != 2 || g.Sales != nil || len(g.Windows) != 0 {
		t.Fatalf("KC-S31 by item: %d rows %+v", len(g.Rows), g)
	}
	type want struct {
		from, to                                   string
		open, close, theory, actual, unknown, oamt int64
		camt, tamt, aamt, uamt                     int64
		bp                                         int
	}
	wants := map[int64]want{
		tea:  {p1.No, p3.No, 1000, 880, 100, 120, 20, 12000, 10560, 1200, 1440, 240, 2000},
		milk: {p2.No, p3.No, 1000, 580, 400, 420, 20, 9500, 5510, 3800, 3990, 190, 500},
	}
	for _, r := range g.Rows {
		w := wants[r.StockItemID]
		if r.FromNo != w.from || r.ToNo != w.to || r.FromAt == nil || r.ToAt == nil || r.Open.Qty != w.open*milli ||
			r.Close.Qty != w.close*milli || r.Theory.Qty != w.theory*milli || r.Actual.Qty != w.actual*milli ||
			r.Unknown.Qty != w.unknown*milli || val(r.Open.Amount) != w.oamt || val(r.Close.Amount) != w.camt ||
			val(r.Theory.Amount) != w.tamt || val(r.Actual.Amount) != w.aamt || val(r.Unknown.Amount) != w.uamt ||
			r.PctBP == nil || *r.PctBP != w.bp || r.In.Qty != 0 || r.Waste.Qty != 0 {
			t.Fatalf("KC-S31 %s: %+v", r.Name, r)
		}
	}
	// the most unexplained first: tea (2.40), then milk (1.90)
	if g.Rows[0].StockItemID != tea || val(g.Unknown) != int64(430) || g.Top == nil || g.Top.StockItemID != tea {
		t.Fatalf("KC-S31 by item: first %s, unexplained %v", g.Rows[0].Name, val(g.Unknown))
	}
}

// 轮着盘 (G5, Q5 A): a sheet of five stock items counted in turn in 3 days:
// its A item every time, and of the other four the longest not counted, 2 a
// day (⌈4 ÷ 3⌉), never counted first, in the order one walks the store. The
// overview says when each was last counted.
func TestStockCountRotate(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	tea := s.ids["tea"]
	red := s.recipeItem(t, "红茶", 3000, app.RecipeRow{StockItemID: tea, Qty: 10 * milli})
	s.receive(t, "tea", 1000, 12000, "milk", 1000, 9500, "syrup", 1000, 600, "sugar", 1000, 1000, "lid", 100, 900)
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: red, Qty: 2}})
	checked(t, "rotate: tea sold", o.ID)
	five := []int64{tea, s.ids["milk"], s.ids["syrup"], s.ids["sugar"], s.ids["lid"]}
	days, no := 1, false
	_, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "轮着", ItemIDs: five, RotateDays: &days}, sys)
	wantCode(t, err, "VALIDATION")
	days = 3
	sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "轮着", Blind: &no, ItemIDs: five, RotateDays: &days}, sys)
	noErr(t, err)
	if sh.Items != 5 || sh.PerDay != 3 || sh.RotateDays == nil || *sh.RotateDays != 3 {
		t.Fatalf("the sheet counted in turn: %d items, %d a day", sh.Items, sh.PerDay)
	}
	var walk []int64 // the order one walks: as a count of everything has it
	all, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "全部", ItemIDs: five}, sys)
	noErr(t, err)
	c, err := a.StartCount(ctx, nil, s.branchID, all.ID, s.staff)
	noErr(t, err)
	for _, l := range c.Lines {
		walk = append(walk, l.StockItemID)
	}
	_, err = a.VoidCount(ctx, nil, s.branchID, c.ID, s.staff)
	noErr(t, err)
	others := slices.DeleteFunc(slices.Clone(walk), func(id int64) bool { return id == tea })
	day := func(step string, want ...int64) {
		t.Helper()
		c, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
		noErr(t, err)
		var got []int64
		for _, l := range c.Lines {
			got = append(got, l.StockItemID)
			c, err = a.CountLine(ctx, nil, s.branchID, c.ID, l.StockItemID, app.CountLineInput{Qty: l.Book}, s.staff)
			noErr(t, err)
		}
		var order []int64
		for _, id := range walk {
			if slices.Contains(want, id) {
				order = append(order, id)
			}
		}
		if !slices.Equal(got, order) {
			t.Fatalf("%s: counted %v, want %v", step, got, order)
		}
		_, err = a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff)
		noErr(t, err)
		_, err = a.PostCount(ctx, nil, s.branchID, c.ID, s.staff)
		noErr(t, err)
	}
	day("day 1", tea, others[0], others[1])
	day("day 2", tea, others[2], others[3])
	day("day 3", tea, others[0], others[1])
	ov, err := a.StockOverview(ctx, nil, s.branchID)
	noErr(t, err)
	for _, x := range ov.Items {
		if slices.Contains(five, x.ID) && (x.Level == nil || x.Level.LastCounted == nil || time.Since(*x.Level.LastCounted) > time.Minute) {
			t.Fatalf("%s: last counted %v", x.Name, x.Level)
		}
	}
}
