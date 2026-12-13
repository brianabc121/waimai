package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 常报的 (docs/INVENTORY_FORM_DESIGN.md §8, Q7): the pinned first, then what
// the store wrote off most in the last 30 days, 8 at most, each stock item
// with its usual amounts (the most written first, 3 at most). 报错了自己撤
// (Q8): the person's of today listed; who wrote one undoes it for 10
// minutes, nobody else on the workbench; then a manager, for 7 days.
func TestStockWasteQuick(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	worker, wa := b.worker(t, 0)
	b.receive(t, "milk", 5000, 47500)
	b.receive(t, "syrup", 3000, 30000)
	write := func(key string, unit *int64, qty int64) *app.Waste {
		w, err := a.CreateWaste(ctx, worker, b.branchID, app.WasteInput{ReasonID: b.reason,
			Lines: []app.WasteLineInput{{StockItemID: b.ids[key], UnitID: unit, UnitQty: qty}}}, uniq("w"), wa)
		noErr(t, err)
		return w
	}
	// milk 300 ml three times and a box once; syrup 100 ml twice
	w1 := write("milk", nil, 300*milli)
	write("milk", nil, 300*milli)
	write("syrup", nil, 100*milli)
	write("milk", &b.box, 1*milli)
	write("milk", nil, 300*milli)
	last := write("syrup", nil, 100*milli)
	q, err := a.WasteQuick(ctx, worker, b.branchID)
	noErr(t, err)
	if len(q.Cells) != 2 || q.Cells[0].StockItemID == nil || *q.Cells[0].StockItemID != b.ids["milk"] || *q.Cells[1].StockItemID != b.ids["syrup"] {
		t.Fatalf("1. the cells %+v", q.Cells)
	}
	am := q.Cells[0].Amounts
	if len(am) != 2 || am[0].UnitID != nil || am[0].UnitQty != 300*milli || am[0].UnitName != "ml" || am[1].UnitID == nil || *am[1].UnitID != b.box ||
		am[1].UnitQty != 1*milli || am[1].UnitName != "盒" {
		t.Fatalf("1. milk's amounts %+v", am)
	}
	if len(q.Mine) != 6 || q.Mine[0].ID != last.ID || q.Mine[0].UndoUntil == nil || !q.Mine[0].Mine {
		t.Fatalf("1. the worker's of today %+v", q.Mine)
	}

	// pinned: a product, then sugar; first
	var product int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM menu_items WHERE branch_id=$1 AND NOT archived ORDER BY id LIMIT 1`, b.branchID).Scan(&product))
	pins := []app.WastePin{{ItemID: &product}, {StockItemID: i64p(b.ids["sugar"])}}
	noErr(t, a.SaveWastePins(ctx, b.branchID, pins))
	q, err = a.WasteQuick(ctx, worker, b.branchID)
	noErr(t, err)
	if len(q.Cells) != 4 || q.Cells[0].ItemID == nil || *q.Cells[0].ItemID != product || !q.Cells[0].Pinned ||
		*q.Cells[1].StockItemID != b.ids["sugar"] || !q.Cells[1].Pinned || *q.Cells[2].StockItemID != b.ids["milk"] || q.Cells[2].Pinned {
		t.Fatalf("2. pinned first %+v", q.Cells)
	}
	other := stocked(t)
	wantCode(t, a.SaveWastePins(ctx, b.branchID, []app.WastePin{{StockItemID: i64p(other.ids["milk"])}}), "VALIDATION")
	wantCode(t, a.SaveWastePins(ctx, b.branchID, []app.WastePin{{StockItemID: i64p(b.ids["milk"]), ItemID: &product}}), "VALIDATION")
	wantCode(t, a.SaveWastePins(ctx, b.branchID, []app.WastePin{{ItemID: &product}, {ItemID: &product}}), "VALIDATION")
	many := make([]app.WastePin, 9)
	wantCode(t, a.SaveWastePins(ctx, b.branchID, many), "VALIDATION")
	noErr(t, a.SaveWastePins(ctx, b.branchID, nil))

	// the worker undoes the last at once: milk and syrup back
	before, _ := b.level(t, "syrup")
	u, err := a.UndoWaste(ctx, worker, b.branchID, last.ID, wa)
	noErr(t, err)
	if after, _ := b.level(t, "syrup"); u.Status != "voided" || after != before+100*milli {
		t.Fatalf("3. undone %s, syrup %d → %d", u.Status, before, after)
	}
	cleanAt(t, "3. undone", b.branchID)
	// another on the workbench may not
	other2, oa2 := b.worker(t, 0)
	_, err = a.UndoWaste(ctx, other2, b.branchID, w1.ID, oa2)
	wantCode(t, err, "FORBIDDEN")
	// 11 minutes on: the worker may not, the owner may
	_, err = a.DB.Exec(ctx, `UPDATE stock_docs SET created_at = now() - interval '11 minutes' WHERE id=$1`, w1.ID)
	noErr(t, err)
	if w, _ := a.WasteOne(ctx, worker, b.branchID, w1.ID); w.UndoUntil != nil {
		t.Fatalf("4. past 10 minutes %+v", w.UndoUntil)
	}
	_, err = a.UndoWaste(ctx, worker, b.branchID, w1.ID, wa)
	wantCode(t, err, "WASTE_UNDO_LATE")
	if w, _ := a.WasteOne(ctx, b.owner, b.branchID, w1.ID); w.UndoUntil == nil || w.UndoUntil.Sub(*w.PostedAt) < 6*24*time.Hour {
		t.Fatalf("4. the owner's 7 days %+v", w.UndoUntil)
	}
	_, err = a.UndoWaste(ctx, b.owner, b.branchID, w1.ID, b.oa)
	noErr(t, err)
	cleanAt(t, "4. the owner undid it", b.branchID)
}
