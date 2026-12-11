package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

var openingHead = []any{"名称 Name", "种类 Kind", "分类 Category", "基本单位 Base unit", "包装单位 Packing units", "条码 Barcodes",
	"存放位置 Place", "期初数量 Opening qty", "数量单位 Qty unit", "单价 Price", "预警量 Alert below", "标准量 Usual"}

func openingResults(o *app.StockOpening) []string {
	out := make([]string, len(o.Rows))
	for i, r := range o.Rows {
		out[i] = r.Result
		if r.Code != "" {
			out[i] += ":" + r.Code
		}
	}
	return out
}

// KC-S14: the opening stock from a sheet (docs/INVENTORY_DESIGN.md §5.6),
// one 期初单 whose lines come in like goods bought, undone as a whole:
//
//	t-milk (there is one, ml): 24 盒 of 1,000 ml at 95.00 = 24,000 ml, 2,280.00
//	t-抹茶粉 (new, g): 3 罐 of 500 g at 250.00 = 1,500 g, 750.00
//	t-可乐 (new, pc): 2 箱 of 24 at 288.00 = 48, 576.00
//	t-手套 (new, pc): 100 at 0.50 = 50.00
//	t-tea: no quantity, nothing taken
//	the document: 2,280.00 + 750.00 + 576.00 + 50.00 = 3,656.00
//
// Then 10,000 ml of milk come in at 1,000.00: 34,000 ml, 3,280.00. Undoing
// the opening takes 24,000 ml back out at the average:
// 24,000 × 3,280.00 ÷ 34,000 = 2,315.294… = 2,315.29, leaving 10,000 ml,
// 964.71; each new item back to 0.
func TestStockSampleKCS14_Opening(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	// a code another stock item has
	_, err := a.SaveStockItem(ctx, s.branchID, s.ids["straw"], app.StockItemInput{Class: "pack", Name: "t-straw", Unit: "pc",
		Barcodes: []string{"6900000000001"}}, sys)
	noErr(t, err)

	// a sheet with mistakes: nothing is taken
	bad := sheetOf(t, openingHead,
		[]any{"t-new1", "原料", "", "", "", "", "", 1, "", 1, "", ""},                // a new item without its base unit
		[]any{"t-new2", "调料", "", "g", "", "", "", 1, "", 1, "", ""},               // no such kind
		[]any{"t-milk", "", "", "g", "", "", "", 1, "", 1, "", ""},                 // milk is in ml
		[]any{"t-new3", "原料", "", "g", "", "", "", 1, "桶", 1, "", ""},              // no such unit
		[]any{"t-new4", "成品", "", "pc", "", "6900000000001", "", 1, "", 1, "", ""}, // the straws' code
		[]any{"t-new5", "原料", "", "g", "盒=x", "", "", 1, "", 1, "", ""},            // a packing unit wrong
		[]any{"t-new6", "原料", "", "g", "", "", "", -2, "", 1, "", ""},              // below zero
		[]any{"t-new6", "原料", "", "g", "", "", "", 2, "", 1, "", ""},               // the same name again
	)
	read, err := a.ImportStockOpening(ctx, nil, s.branchID, bad, true, uniq("op"), sys)
	noErr(t, err)
	want := []string{"error:unit", "error:class", "error:unit_differs", "error:qty_unit", "error:barcode_taken", "error:units",
		"error:qty", "error:same"}
	if got := openingResults(read); read.Done || len(got) != len(want) || read.Total == nil || *read.Total != 0 {
		t.Fatalf("the wrong sheet: done %v %v, worth %v (wrong rows count for nothing)", read.Done, got, read.Total)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("row %d: %s, want %s (%v)", i+2, got[i], want[i], got)
			}
		}
	}
	var made int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_items WHERE name LIKE 't-new%'`).Scan(&made))
	if made != 0 {
		t.Fatalf("a wrong sheet made %d stock items", made)
	}

	good := sheetOf(t, openingHead,
		[]any{"t-milk", "", "", "", "盒=1000", "", "冷藏柜", 24, "盒", 95, "", ""},
		[]any{"t-抹茶粉", "原料", "粉类", "g", "罐=500", "6901234567892", "干货架", 3, "罐", 250, 200, 1000},
		[]any{"t-可乐", "成品", "饮料", "pc", "箱=24", "4800000000017", "", 2, "箱", 288, "", ""},
		[]any{"t-手套", "耗材", "", "pc", "", "", "", 100, "", 0.5, "", ""},
		[]any{"t-tea", "", "", "", "", "", "", "", "", "", "", ""},
	)
	read, err = a.ImportStockOpening(ctx, nil, s.branchID, good, false, "", sys)
	noErr(t, err)
	if got := openingResults(read); read.Done || read.Total == nil || *read.Total != 365600 ||
		got[0] != "exists" || got[1] != "new" || got[2] != "new" || got[3] != "new" || got[4] != "exists" {
		t.Fatalf("KC-S14 read: %v total %v", got, read.Total)
	}
	if r := read.Rows[1]; r.Qty != 1500*milli || *r.Amount != 75000 || r.UnitName != "罐" {
		t.Fatalf("KC-S14 抹茶粉 %+v", r)
	}
	key := uniq("op")
	done, err := a.ImportStockOpening(ctx, nil, s.branchID, good, true, key, sys)
	noErr(t, err)
	if !done.Done || done.Doc == nil || done.Doc.Kind != "opening" || *done.Doc.Total != 365600 || len(done.Doc.Lines) != 4 ||
		done.Doc.UndoUntil == nil || done.Doc.No[:3] != "QC-" {
		t.Fatalf("KC-S14 taken: %+v", done.Doc)
	}
	again, err := a.ImportStockOpening(ctx, nil, s.branchID, good, true, key, sys)
	noErr(t, err)
	if again.Doc == nil || again.Doc.ID != done.Doc.ID {
		t.Fatalf("the same key took the sheet twice")
	}
	s.clean(t, "KC-S14 taken")
	for _, k := range []string{"抹茶粉", "可乐", "手套"} {
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM stock_items WHERE name=$1 AND merchant_id=(SELECT merchant_id FROM branches WHERE id=$2)`,
			"t-"+k, s.branchID).Scan(&id))
		s.ids[k] = id
	}
	if q, v := s.level(t, "milk"); q != 24000*milli || v != 228000 {
		t.Fatalf("KC-S14 milk %d / %d", q, v)
	}
	if q, v := s.level(t, "抹茶粉"); q != 1500*milli || v != 75000 {
		t.Fatalf("KC-S14 抹茶粉 %d / %d", q, v)
	}
	if q, v := s.level(t, "可乐"); q != 48*milli || v != 57600 {
		t.Fatalf("KC-S14 可乐 %d / %d", q, v)
	}
	if q, v := s.level(t, "手套"); q != 100*milli || v != 5000 {
		t.Fatalf("KC-S14 手套 %d / %d", q, v)
	}
	// what the sheet set: the class, category, units, code, place, alert and usual level
	it := s.stockLevel(t, "抹茶粉")
	if it.AlertQty == nil || *it.AlertQty != 200*milli || it.ParQty == nil || *it.ParQty != 1000*milli || len(it.Places) != 1 {
		t.Fatalf("KC-S14 抹茶粉's settings %+v", it)
	}
	one, err := a.StockItemOne(ctx, nil, s.branchID, s.ids["可乐"])
	noErr(t, err)
	if one.Class != "product" || !one.StopDefault || len(one.Units) != 1 || one.Units[0].Factor != 24*milli || len(one.Barcodes) != 1 {
		t.Fatalf("KC-S14 可乐 %+v", one)
	}
	if hit, err := a.StockBarcode(ctx, s.branchID, "6901234567892"); err != nil || hit.StockItemID != s.ids["抹茶粉"] {
		t.Fatalf("the code of 抹茶粉: %+v %v", hit, err)
	}

	// more milk, then the opening is undone at the average of the moment
	s.receive(t, "milk", 10000, 100000)
	undone, err := a.UndoStockOpening(ctx, nil, s.branchID, done.Doc.ID, sys)
	noErr(t, err)
	if undone.Status != "voided" || undone.VoidedAt == nil || undone.UndoUntil != nil {
		t.Fatalf("KC-S14 undone %+v", undone)
	}
	if q, v := s.level(t, "milk"); q != 10000*milli || v != 96471 {
		t.Fatalf("KC-S14 milk after the undo %d / %d, want 10,000 ml / 964.71", q, v)
	}
	for _, k := range []string{"抹茶粉", "可乐", "手套"} {
		if q, v := s.level(t, k); q != 0 || v != 0 {
			t.Fatalf("KC-S14 %s after the undo %d / %d", k, q, v)
		}
	}
	s.clean(t, "KC-S14 undone")
	_, err = a.UndoStockOpening(ctx, nil, s.branchID, done.Doc.ID, sys)
	wantCode(t, err, "DOC_UNDONE")

	// after 7 days it stays
	late, err := a.ImportStockOpening(ctx, nil, s.branchID, sheetOf(t, openingHead,
		[]any{"t-手套", "", "", "", "", "", "", 10, "", 0.5, "", ""}), true, uniq("op"), sys)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE stock_docs SET created_at = now() - interval '8 days' WHERE id=$1`, late.Doc.ID)
	noErr(t, err)
	_, err = a.UndoStockOpening(ctx, nil, s.branchID, late.Doc.ID, sys)
	wantCode(t, err, "UNDO_TOO_LATE")
	// a receipt is no opening document
	r := s.receive(t, "tea", 10, 800)
	_, err = a.UndoStockOpening(ctx, nil, s.branchID, r.ID, sys)
	wantCode(t, err, "NOT_FOUND")
	s.clean(t, "KC-S14 end")
}
