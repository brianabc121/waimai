package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// KC-S15 (waste, docs/PRICING_CHECK.md §4; worked by hand). The KC-S1
// receipts: tea 0.80 / g, milk 0.095 / ml, syrup 0.06 / ml, large cup 3.20,
// medium cup 2.80, lid 0.90, straw 0.30, raw pearls 0.12 / g, sugar
// 0.10 / g, bag 0.15.
//
//  0. A 中杯 sold for pickup (19.20 and a bag 0.15) is voided after it was
//     made: 退货损耗 19.35. Tea 992 g 793.60, milk 9,920 ml 942.40.
//  1. The worker wastes 2 鲜奶茶 · 大杯 · 加珍珠 (做坏了), taken apart by the
//     recipe as made in the store (no bag): a cup is 25.60 + pearls 40 g
//     (18 g raw 2.16 + 2.4 g sugar 0.24) = 28.00, two 56.00. Under ₱500: it
//     takes effect at once. Tea 972 g 777.60, milk 9,680 ml 919.60.
//  2. Tea 700 g 变质: no photo, refused; with one, 700 × 0.80 = 560.00 is
//     over ₱500 and the worker does not manage the stock: it waits, the
//     book does not change, the managers hear of it.
//  3. Milk 6,000 ml 过期: 570.00, waits; sent back ("数量不对") — nothing
//     moves, the worker hears why; written again as 2,000 ml: 190.00, at once.
//     Milk 7,680 ml 729.60.
//  4. Tea 1,000 g comes in at 900.00: 1,972 g 1,677.60. The tea waste is
//     approved at the average of now: 700 × 167,760 ÷ 1,972 = 59,549.70 →
//     595.50 (not the 560.00 it said). Tea 1,272 g 1,082.10.
//  5. The owner wastes milk 6,000 ml 过期: 6,000 × 72,960 ÷ 7,680 = 570.00,
//     over ₱500 but a manager wrote it: at once. Milk 1,680 ml 159.60.
//  6. The owner undoes the waste of step 1: every line back at what it went
//     out at; tea 1,292 g 1,098.10, milk 1,920 ml 182.40. Not twice.
//
// This week: 过期 760.00 (2), 变质 595.50 (1), 做坏了 0.00 (undone),
// 退货损耗 19.35 (1 portion); 1,374.85 in all; bought 2,765.00 + 900.00 =
// 3,665.00. By stock item: milk 8,080 ml 767.60, tea 708 g 601.90, medium
// cup 2.80, syrup 20 ml 1.20, lid 0.90. By person: the worker 785.50 (2),
// the owner 570.00 (1).
func TestStockSampleKCS15_Waste(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	tea := s.milkTea(t, true)
	s.receiveKCS1(t)
	s.clean(t, "KC-S15 bought")

	// 0. a 中杯 voided after it was made: 退货损耗
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea.id, Qty: 1, OptionIDs: []int64{tea.medium}}, {ItemID: s.water, Qty: 1}})
	line := itemByName(o, "鲜奶茶").ID
	_, err := a.DB.Exec(ctx, `UPDATE order_items SET prep_status='preparing', prep_started_at=now() WHERE id=$1`, line)
	noErr(t, err)
	_, err = a.VoidLine(ctx, line, app.VoidInput{Qty: 1, Reason: "做错了", ReasonKind: "store"}, s.staff, true)
	noErr(t, err)
	checked(t, "KC-S15 a made cup voided", o.ID)
	if w := sumAmt(s.moves(t, line, "void_waste")); w != -1935 {
		t.Fatalf("KC-S15 退货损耗 %d, want 19.35", -w)
	}

	// the worker: on the workbench, may do the store's 库存日常
	name := uniq("w")
	wid, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "小林", Role: "rider"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET stock_acts='{view,receive,waste,count,make,return}' WHERE user_id=$1 AND branch_id=$2`, wid, s.branchID)
	noErr(t, err)
	_, worker, err := a.LoginTo(ctx, name, "password1", app.EntryWork)
	noErr(t, err)
	_, owner, err := a.LoginTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	wa, oa := app.Actor{Type: "staff", ID: worker.ID}, app.Actor{Type: "staff", ID: owner.ID}
	reasons, err := a.WasteReasons(ctx, s.branchID, false)
	noErr(t, err)
	reason := map[string]app.WasteReason{}
	for _, r := range reasons {
		reason[r.Code] = r
	}
	if len(reasons) != 8 || !reason["expired"].Photo || !reason["spoiled"].Photo || reason["botched"].Photo ||
		reason["staff_meal"].Wasted || !reason["spilled"].Wasted {
		t.Fatalf("the built-in reasons %+v", reasons)
	}
	photo := func(u *app.User) int64 {
		t.Helper()
		id, err := a.AddStockPhoto(ctx, u, s.branchID, app.Upload{Data: tinyJPEG})
		noErr(t, err)
		return id
	}
	pushes := func(key string, to int64, doc int64) (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='push' AND payload->'message'->>'title_key'=$1
			AND payload->'message'->>'tag'=$2 AND (payload->>'user_id')::bigint = $3`, key, fmt.Sprintf("stock-waste-%d", doc), to).Scan(&n))
		return n
	}
	level := func(step, key string, qty, amt int64) {
		t.Helper()
		if q, v := s.level(t, key); q != qty || v != amt {
			t.Fatalf("KC-S15 %s, %s: %d / %d, want %d / %d", step, key, q, v, qty, amt)
		}
	}
	level("voided", "tea", 992*milli, 79360)
	level("voided", "milk", 9920*milli, 94240)

	// 1. two cups botched, taken apart by the recipe
	in := app.WasteInput{ReasonID: reason["botched"].ID, ItemID: tea.id, ChoiceIDs: []int64{tea.specL, tea.tplPearl}, Portions: 2}
	p, err := a.PreviewWaste(ctx, worker, s.branchID, in)
	noErr(t, err)
	if p.Total != nil || p.Wait || len(p.Lines) != 8 || p.ItemName != "鲜奶茶 · 大杯 · 加珍珠" {
		t.Fatalf("KC-S15 the workbench's preview %+v", p)
	}
	p, err = a.PreviewWaste(ctx, owner, s.branchID, in)
	noErr(t, err)
	if p.Total == nil || *p.Total != 5600 {
		t.Fatalf("KC-S15 the owner's preview %v", val(p.Total))
	}
	key := uniq("k")
	w1, err := a.CreateWaste(ctx, worker, s.branchID, in, key, wa)
	noErr(t, err)
	again, err := a.CreateWaste(ctx, worker, s.branchID, in, key, wa)
	noErr(t, err)
	if again.ID != w1.ID || w1.Status != "posted" || w1.No[:3] != "BS-" || w1.Total != nil {
		t.Fatalf("KC-S15 the cups %+v / %d", w1, again.ID)
	}
	w1, err = a.WasteOne(ctx, owner, s.branchID, w1.ID)
	noErr(t, err)
	want := map[string][2]int64{"tea": {20 * milli, 1600}, "milk": {240 * milli, 2280}, "syrup": {60 * milli, 360},
		"cupL": {2 * milli, 640}, "lid": {2 * milli, 180}, "straw": {2 * milli, 60}, "rawPearl": {36 * milli, 432}, "sugar": {4800, 48}}
	if *w1.Total != 5600 || len(w1.Lines) != len(want) {
		t.Fatalf("KC-S15 the cups cost %d: %+v", *w1.Total, w1.Lines)
	}
	for _, l := range w1.Lines {
		for k, v := range want {
			if s.ids[k] == l.StockItemID && (l.Qty != v[0] || *l.Amount != v[1]) {
				t.Fatalf("KC-S15 the cups took %s %d / %d, want %v", k, l.Qty, *l.Amount, v)
			}
		}
	}
	level("botched", "tea", 972*milli, 77760)
	level("botched", "milk", 9680*milli, 91960)
	s.clean(t, "KC-S15 botched")

	// 2. tea gone off: a photo is a must; over ₱500 it waits
	spoiled := app.WasteInput{ReasonID: reason["spoiled"].ID, Lines: []app.WasteLineInput{{StockItemID: s.ids["tea"], UnitQty: 700 * milli}},
		Note: "冷冻柜门没关严"}
	_, err = a.CreateWaste(ctx, worker, s.branchID, spoiled, uniq("k"), wa)
	wantCode(t, err, "PHOTO_REQUIRED")
	spoiled.PhotoIDs = []int64{photo(worker)}
	w2, err := a.CreateWaste(ctx, worker, s.branchID, spoiled, uniq("k"), wa)
	noErr(t, err)
	if w2.Status != "waiting" || len(w2.Photos) != 1 {
		t.Fatalf("KC-S15 the tea %+v", w2)
	}
	if w2, err = a.WasteOne(ctx, owner, s.branchID, w2.ID); err != nil || *w2.Total != 56000 {
		t.Fatalf("KC-S15 the tea waits at 560.00: %v %v", val(w2.Total), err)
	}
	if pushes("sys.push.kc.waste", owner.ID, w2.ID) != 1 || pushes("sys.push.kc.waste", worker.ID, w2.ID) != 0 {
		t.Fatal("KC-S15 the owner did not hear of the waiting waste")
	}
	level("waiting", "tea", 972*milli, 77760)
	// a photo is used once
	_, err = a.CreateWaste(ctx, worker, s.branchID, spoiled, uniq("k"), wa)
	wantCode(t, err, "VALIDATION")
	s.clean(t, "KC-S15 waiting")

	// 3. milk, sent back, then written again
	expired := app.WasteInput{ReasonID: reason["expired"].ID, Lines: []app.WasteLineInput{{StockItemID: s.ids["milk"], UnitQty: 6000 * milli}},
		PhotoIDs: []int64{photo(worker)}}
	w3, err := a.CreateWaste(ctx, worker, s.branchID, expired, uniq("k"), wa)
	noErr(t, err)
	if w3.Status != "waiting" {
		t.Fatalf("KC-S15 the milk %s", w3.Status)
	}
	_, err = a.RejectWaste(ctx, owner, s.branchID, w3.ID, " ", oa)
	wantCode(t, err, "VALIDATION")
	w3, err = a.RejectWaste(ctx, owner, s.branchID, w3.ID, "数量不对", oa)
	noErr(t, err)
	if w3.Status != "rejected" || w3.RejectNote != "数量不对" || pushes("sys.push.kc.waste_back", worker.ID, w3.ID) != 1 {
		t.Fatalf("KC-S15 sent back %+v", w3)
	}
	_, err = a.ApproveWaste(ctx, owner, s.branchID, w3.ID, oa)
	wantCode(t, err, "WASTE_CLOSED")
	level("sent back", "milk", 9680*milli, 91960)
	expired.Lines[0].UnitQty, expired.PhotoIDs = 2000*milli, []int64{photo(worker)}
	w4, err := a.CreateWaste(ctx, worker, s.branchID, expired, uniq("k"), wa)
	noErr(t, err)
	if w4.Status != "posted" {
		t.Fatalf("KC-S15 the milk again %s", w4.Status)
	}
	level("expired", "milk", 7680*milli, 72960)

	// what waits, in the report
	r, err := a.WasteReport(ctx, owner, s.branchID, time.Now())
	noErr(t, err)
	if r.Waiting != 1 || *r.WaitingAmount != 56000 {
		t.Fatalf("KC-S15 waiting %d / %v", r.Waiting, val(r.WaitingAmount))
	}

	// 4. tea comes in at another price; approved at the average of now
	s.receive(t, "tea", 1000, 90000)
	w2, err = a.ApproveWaste(ctx, owner, s.branchID, w2.ID, oa)
	noErr(t, err)
	if w2.Status != "posted" || *w2.Total != 59550 || *w2.Lines[0].Amount != 59550 || w2.PostedBy == "" {
		t.Fatalf("KC-S15 approved %+v", w2)
	}
	level("approved", "tea", 1272*milli, 108210)
	s.clean(t, "KC-S15 approved")

	// 5. the owner's own waste over ₱500 takes effect at once
	expired.Lines[0].UnitQty, expired.PhotoIDs = 6000*milli, []int64{photo(owner)}
	w5, err := a.CreateWaste(ctx, owner, s.branchID, expired, uniq("k"), oa)
	noErr(t, err)
	if w5.Status != "posted" || *w5.Total != 57000 {
		t.Fatalf("KC-S15 the owner's %s %v", w5.Status, val(w5.Total))
	}
	level("the owner's", "milk", 1680*milli, 15960)

	// 6. undone: every line back at what it went out at
	if w1.UndoUntil == nil {
		t.Fatal("KC-S15 the owner may undo")
	}
	// who wrote it undoes it for 10 minutes (docs/INVENTORY_FORM_DESIGN.md Q8), a manager for 7 days
	if wv, _ := a.WasteOne(ctx, worker, s.branchID, w1.ID); wv.UndoUntil == nil || wv.UndoUntil.Sub(wv.CreatedAt) != 10*time.Minute {
		t.Fatal("KC-S15 the workbench undoes its own for 10 minutes")
	}
	w1, err = a.UndoWaste(ctx, owner, s.branchID, w1.ID, oa)
	noErr(t, err)
	if w1.Status != "voided" || w1.VoidedAt == nil {
		t.Fatalf("KC-S15 undone %+v", w1)
	}
	_, err = a.UndoWaste(ctx, owner, s.branchID, w1.ID, oa)
	wantCode(t, err, "DOC_UNDONE")
	level("undone", "tea", 1292*milli, 109810)
	level("undone", "milk", 1920*milli, 18240)
	level("undone", "cupL", 100*milli, 32000)
	level("undone", "sugar", 1000*milli, 10000)
	s.clean(t, "KC-S15 undone")

	// a waste of 8 days ago is not undone; one waiting is taken back by its maker only
	_, err = a.DB.Exec(ctx, `UPDATE stock_docs SET posted_at = now() - interval '8 days' WHERE id=$1`, w4.ID)
	noErr(t, err)
	_, err = a.UndoWaste(ctx, owner, s.branchID, w4.ID, oa)
	wantCode(t, err, "WASTE_TOO_LATE")
	_, err = a.DB.Exec(ctx, `UPDATE stock_docs SET posted_at = now() WHERE id=$1`, w4.ID)
	noErr(t, err)

	// the report of this week
	r, err = a.WasteReport(ctx, owner, s.branchID, time.Now())
	noErr(t, err)
	if *r.Total != 137485 || *r.Purchases != 366500 || r.Waiting != 0 || r.Voids != 1 || *r.VoidAmount != 1935 {
		t.Fatalf("KC-S15 the week %v bought %v waiting %d voids %d %v", val(r.Total), val(r.Purchases), r.Waiting, r.Voids, val(r.VoidAmount))
	}
	byReason := map[string][2]int64{}
	for _, x := range r.Reasons {
		byReason[x.Reason.Code] = [2]int64{int64(x.N), *x.Amount}
	}
	if byReason["expired"] != [2]int64{2, 76000} || byReason["spoiled"] != [2]int64{1, 59550} || byReason["botched"] != [2]int64{0, 0} ||
		byReason["void"] != [2]int64{1, 1935} || r.Reasons[0].Reason.Code != "expired" {
		t.Fatalf("KC-S15 by reason %v", byReason)
	}
	items := [][3]any{{"milk", int64(8080 * milli), int64(76760)}, {"tea", int64(708 * milli), int64(60190)},
		{"cupM", int64(milli), int64(280)}, {"syrup", int64(20 * milli), int64(120)}, {"lid", int64(milli), int64(90)}}
	if len(r.Items) != 5 {
		t.Fatalf("KC-S15 by stock item %+v", r.Items)
	}
	for i, x := range items {
		if got := r.Items[i]; got.StockItemID != s.ids[x[0].(string)] || got.Qty != x[1] || *got.Amount != x[2] {
			t.Fatalf("KC-S15 stock item %d: %+v, want %v", i, got, x)
		}
	}
	if len(r.People) != 2 || r.People[0].Name != "小林" || r.People[0].N != 2 || *r.People[0].Amount != 78550 || *r.People[1].Amount != 57000 {
		t.Fatalf("KC-S15 by person %+v", r.People)
	}
	// no costs on the workbench
	if r, err := a.WasteReport(ctx, worker, s.branchID, time.Now()); err != nil || r.Total != nil || r.Items[0].Amount != nil {
		t.Fatalf("KC-S15 the workbench sees amounts: %v", err)
	}
	list, err := a.StockWastes(ctx, owner, s.branchID, false)
	noErr(t, err)
	if len(list.Wastes) != 5 || len(list.Voids) != 1 || list.Voids[0].Qty != 1 || *list.Voids[0].Amount != 1935 || list.Waiting != 0 {
		t.Fatalf("KC-S15 the list %d / %+v", len(list.Wastes), list.Voids)
	}
	mine, err := a.StockWastes(ctx, worker, s.branchID, true)
	noErr(t, err)
	if len(mine.Wastes) != 4 || !mine.Wastes[0].Mine {
		t.Fatalf("KC-S15 the worker's %d", len(mine.Wastes))
	}
	s.clean(t, "KC-S15")
	checked(t, "KC-S15 the order did not change", o.ID)
}

// The rest of waste: a product that takes nothing, the choices, a semi-
// finished item taken apart, a note for 其他, taking back what waits, the
// reasons of the merchant, inventory off.
func TestStockWasteRules(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	tea := s.milkTea(t, false)
	s.receiveKCS1(t)
	reasons, err := a.WasteReasons(ctx, s.branchID, false)
	noErr(t, err)
	byCode := map[string]int64{}
	for _, r := range reasons {
		byCode[r.Code] = r.ID
	}
	// a product that takes nothing from stock
	_, err = a.PreviewWaste(ctx, nil, s.branchID, app.WasteInput{ItemID: s.chicken, Portions: 1})
	wantCode(t, err, "WASTE_NO_STOCK")
	// a size is a must; a choice not the product's is refused
	_, err = a.PreviewWaste(ctx, nil, s.branchID, app.WasteInput{ItemID: tea.id, Portions: 1})
	wantCode(t, err, "VALIDATION")
	_, err = a.PreviewWaste(ctx, nil, s.branchID, app.WasteInput{ItemID: tea.id, Portions: 1, ChoiceIDs: []int64{tea.specM, tea.specL}})
	wantCode(t, err, "VALIDATION")
	_, err = a.PreviewWaste(ctx, nil, s.branchID, app.WasteInput{ItemID: tea.id, Portions: 1, ChoiceIDs: []int64{tea.specM, 999999999}})
	wantCode(t, err, "VALIDATION")
	// 少糖 halves the syrup: a 中杯 少糖 takes 10 ml (0.60): 6.40 + 7.60 + 0.60 + 2.80 + 0.90 + 0.30 = 18.60
	p, err := a.PreviewWaste(ctx, nil, s.branchID, app.WasteInput{ItemID: tea.id, Portions: 1, ChoiceIDs: []int64{tea.specM, tea.less}})
	noErr(t, err)
	if *p.Total != 1860 || p.ItemName != "鲜奶茶 · 中杯 · 少糖" {
		t.Fatalf("a 中杯 少糖 %v %s", val(p.Total), p.ItemName)
	}
	// cooked pearls have no book: 1,000 g are 450 g raw pearls 54.00 and 60 g sugar 6.00
	p, err = a.PreviewWaste(ctx, nil, s.branchID, app.WasteInput{Lines: []app.WasteLineInput{{StockItemID: s.ids["pearl"], UnitQty: 1000 * milli}}})
	noErr(t, err)
	if *p.Total != 6000 || len(p.Lines) != 2 || p.Lines[0].StockItemID != s.ids["rawPearl"] || p.Lines[0].Qty != 450*milli {
		t.Fatalf("the pearls %+v", p)
	}
	// in a unit: 2 boxes of 1,000 ml
	_, err = a.SaveStockItem(ctx, s.branchID, s.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
		Units: []app.StockUnit{{Name: "盒", Factor: 1000 * milli}}}, sys)
	noErr(t, err)
	it, err := a.StockItemOne(ctx, nil, s.branchID, s.ids["milk"])
	noErr(t, err)
	box := it.Units[0].ID
	p, err = a.PreviewWaste(ctx, nil, s.branchID, app.WasteInput{Lines: []app.WasteLineInput{{StockItemID: s.ids["milk"], UnitID: &box, UnitQty: 2 * milli}}})
	noErr(t, err)
	if p.Lines[0].Qty != 2000*milli || p.Lines[0].UnitName != "盒" || *p.Total != 19000 {
		t.Fatalf("2 boxes %+v", p.Lines)
	}
	// 其他 needs a note
	other := app.WasteInput{ReasonID: byCode["other"], Lines: []app.WasteLineInput{{StockItemID: s.ids["lid"], UnitQty: 3 * milli}}}
	_, err = a.CreateWaste(ctx, nil, s.branchID, other, uniq("k"), sys)
	wantCode(t, err, "NOTE_REQUIRED")
	other.Note = "老鼠咬了"
	w, err := a.CreateWaste(ctx, nil, s.branchID, other, uniq("k"), sys)
	noErr(t, err)
	if w.Status != "posted" || *w.Total != 270 {
		t.Fatalf("the lids %+v", w)
	}
	_, err = a.DropWaste(ctx, nil, s.branchID, w.ID, sys)
	wantCode(t, err, "WASTE_CLOSED")

	// over the line it waits; a line of 0: nothing waits; the worker takes back their own
	line := int64(30000)
	set, err := a.InventorySettings(ctx, s.branchID)
	noErr(t, err)
	set.WasteApprove = &line
	_, err = a.SaveInventorySettings(ctx, s.branchID, set, sys)
	noErr(t, err)
	name := uniq("w")
	wid, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "W", Role: "rider"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET stock_acts='{view,receive,waste,count,make,return}' WHERE user_id=$1`, wid)
	noErr(t, err)
	_, worker, err := a.LoginTo(ctx, name, "password1", app.EntryWork)
	noErr(t, err)
	wa := app.Actor{Type: "staff", ID: worker.ID}
	big := app.WasteInput{ReasonID: byCode["staff_meal"], Lines: []app.WasteLineInput{{StockItemID: s.ids["cupL"], UnitQty: 100 * milli}}}
	wb, err := a.CreateWaste(ctx, worker, s.branchID, big, uniq("k"), wa)
	noErr(t, err)
	if wb.Status != "waiting" {
		t.Fatalf("320.00 over a line of 300.00 waits: %s", wb.Status)
	}
	zero := int64(0)
	set.WasteApprove = &zero
	_, err = a.SaveInventorySettings(ctx, s.branchID, set, sys)
	noErr(t, err)
	wc, err := a.CreateWaste(ctx, worker, s.branchID, big, uniq("k"), wa)
	noErr(t, err)
	if wc.Status != "posted" {
		t.Fatalf("with no line nothing waits: %s", wc.Status)
	}
	wb, err = a.DropWaste(ctx, worker, s.branchID, wb.ID, wa)
	noErr(t, err)
	if wb.Status != "voided" {
		t.Fatalf("taken back %s", wb.Status)
	}
	s.clean(t, "the rules")

	// the merchant's own reasons
	id, err := a.SaveWasteReason(ctx, s.branchID, 0, app.WasteReasonInput{Name: "停电", Photo: true, Wasted: true})
	noErr(t, err)
	_, err = a.SaveWasteReason(ctx, s.branchID, byCode["use"], app.WasteReasonInput{Name: "领用耗材", Photo: false})
	noErr(t, err)
	_, err = a.SaveWasteReason(ctx, s.branchID, id, app.WasteReasonInput{Name: ""})
	wantCode(t, err, "NOT_FOUND")
	noErr(t, a.ArchiveWasteReason(ctx, s.branchID, byCode["tasting"]))
	reasons, err = a.WasteReasons(ctx, s.branchID, false)
	noErr(t, err)
	names := map[string]string{}
	for _, r := range reasons {
		names[r.Code+"/"+r.Name] = r.Name
	}
	if len(reasons) != 8 || names["use/领用耗材"] == "" || names["/停电"] == "" {
		t.Fatalf("the reasons %+v", reasons)
	}
	_, err = a.CreateWaste(ctx, nil, s.branchID, app.WasteInput{ReasonID: byCode["tasting"], Lines: big.Lines}, uniq("k"), sys)
	wantCode(t, err, "VALIDATION")

	// inventory off: no waste
	set.Enabled = false
	_, err = a.SaveInventorySettings(ctx, s.branchID, set, sys)
	noErr(t, err)
	_, err = a.CreateWaste(ctx, nil, s.branchID, other, uniq("k"), sys)
	wantCode(t, err, "INVENTORY_OFF")
}
