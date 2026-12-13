package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func tplLine(id int64, unit *int64, how string, n int64) app.StockTemplateLineInput {
	l := app.StockTemplateLineInput{StockItemID: id, UnitID: unit, How: how}
	if how == "fixed" {
		l.UnitQty = &n
	}
	return l
}

func fillOf(f *app.TemplateFill, id int64) *app.FillLine {
	for i := range f.Lines {
		if f.Lines[i].StockItemID == id {
			return &f.Lines[i]
		}
	}
	return nil
}

func wantFill(t *testing.T, step string, f *app.TemplateFill, id int64, want *int64) {
	t.Helper()
	l := fillOf(f, id)
	switch {
	case l == nil:
		t.Fatalf("%s: no line of %d in %+v", step, id, f.Lines)
	case want == nil && l.UnitQty != nil, want != nil && (l.UnitQty == nil || *l.UnitQty != *want):
		t.Fatalf("%s: line of %d %+v, want %v", step, id, l, want)
	}
}

func usesOf(t *testing.T, id int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT uses FROM stock_templates WHERE id=$1`, id).Scan(&n))
	return n
}

func docTemplate(t *testing.T, docID int64) *int64 {
	t.Helper()
	var id *int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT template_id FROM stock_docs WHERE id=$1`, docID).Scan(&id))
	return id
}

// Templates (docs/INVENTORY_FORM_DESIGN.md §13): an order's template fills
// up to the usual level less the book and what is on the way, in its unit
// rounded up, at least the supplier's least; so many; blank. A line can be
// filled up only where the stock item has a usual level, never a
// write-off's. A document made from it keeps the template's id, counted
// once. The workbench sees and uses goods in and write-offs only, and keeps
// none.
func TestStockTemplatesOrder(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "Dairy Co", Terms: "cash",
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"], UnitID: &b.box, MinQty: 6 * milli, Main: true}, {StockItemID: b.ids["syrup"]}}})
	// milk: 3,500 ml in the book, par 20,000 ml; syrup: no par
	b.receive(t, "milk", 3500, 33250)
	_, err := a.SaveStockItem(ctx, b.branchID, b.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
		Units: []app.StockUnit{{ID: b.box, Name: "盒", Factor: 1000 * milli, BuyDefault: true}}, ParQty: i64p(20000 * milli)}, b.oa)
	noErr(t, err)

	// syrup has no usual level: not filled up to it
	_, err = a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "order", Name: "Dairy · 周一", SupplierID: &dairy,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["milk"], &b.box, "par", 0), tplLine(b.ids["syrup"], nil, "par", 0)}}, b.oa)
	wantCode(t, err, "TEMPLATE_PAR")
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Details.(map[string]int)["line"] != 1 {
		t.Fatalf("the line without a usual level: %+v", err)
	}
	// an order's template is for a supplier
	_, err = a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "order", Name: "x",
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["milk"], &b.box, "par", 0)}}, b.oa)
	wantCode(t, err, "VALIDATION")
	tpl, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "order", Name: "Dairy · 周一", SupplierID: &dairy,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["milk"], &b.box, "par", 0), tplLine(b.ids["syrup"], nil, "fixed", 1000*milli),
			tplLine(b.ids["sugar"], nil, "blank", 0)}}, b.oa)
	noErr(t, err)
	if tpl.SupplierName != "Dairy Co" || len(tpl.Lines) != 3 || tpl.Lines[0].UnitName != "盒" || tpl.Lines[1].UnitName != "ml" || tpl.Uses != 0 {
		t.Fatalf("the template %+v", tpl)
	}

	// 20,000 − 3,500 = 16,500 ml: 17 boxes; syrup 1,000 ml; sugar to be written
	f, err := a.FillStockTemplate(ctx, b.owner, b.branchID, tpl.ID)
	noErr(t, err)
	if f.TemplateID == nil || *f.TemplateID != tpl.ID || f.SupplierID == nil || *f.SupplierID != dairy {
		t.Fatalf("the fill %+v", f)
	}
	wantFill(t, "1. filled", f, b.ids["milk"], i64p(17*milli))
	wantFill(t, "1. filled", f, b.ids["syrup"], i64p(1000*milli))
	wantFill(t, "1. filled", f, b.ids["sugar"], nil)

	// the order made of it: the template counted once, however often the draft is saved
	in := app.OrderInput{SupplierID: dairy, TemplateID: &tpl.ID, Lines: []app.OrderLineInput{{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 17 * milli},
		{StockItemID: b.ids["syrup"], UnitQty: 1000 * milli}}}
	dh, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, in, b.oa)
	noErr(t, err)
	dh, err = a.SaveOrder(ctx, b.owner, b.branchID, dh.ID, in, b.oa)
	noErr(t, err)
	if got := docTemplate(t, dh.ID); got == nil || *got != tpl.ID || usesOf(t, tpl.ID) != 1 {
		t.Fatalf("2. the order of the template: %v, used %d", got, usesOf(t, tpl.ID))
	}
	_, err = a.OrderAct(ctx, b.owner, b.branchID, dh.ID, "send")
	noErr(t, err)
	// on the way now: nothing more to fill
	f, err = a.FillStockTemplate(ctx, b.owner, b.branchID, tpl.ID)
	noErr(t, err)
	wantFill(t, "3. on the way", f, b.ids["milk"], i64p(0))

	// the order comes; the book is 18,500 ml, 1,500 short of par: 2 boxes, at least 6
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &dairy, OrderID: &dh.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 15 * milli, OrderLine: &dh.Lines[0].ID, Short: 2 * milli},
		{StockItemID: b.ids["syrup"], UnitQty: 1000 * milli, OrderLine: &dh.Lines[1].ID, Price: 6}}, CloseOrder: true}, uniq("r"), b.oa)
	noErr(t, err)
	f, err = a.FillStockTemplate(ctx, b.owner, b.branchID, tpl.ID)
	noErr(t, err)
	wantFill(t, "4. the supplier's least", f, b.ids["milk"], i64p(6*milli))
	b.books(t, "4. the supplier's least")

	// 照上次: the last order to Dairy Co, milk filled up again, syrup as it was
	last, err := a.LastStockDoc(ctx, b.owner, b.branchID, "order", &dairy, "", nil)
	noErr(t, err)
	if last.From != dh.No || last.TemplateID != nil || len(last.Lines) != 2 {
		t.Fatalf("5. the last order %+v", last)
	}
	wantFill(t, "5. the last order", last, b.ids["milk"], i64p(6*milli))
	wantFill(t, "5. the last order", last, b.ids["syrup"], i64p(1000*milli))

	// the workbench: goods in and write-offs only, none kept
	worker, wa := b.worker(t, 0)
	list, err := a.StockTemplates(ctx, worker, b.branchID, "", false)
	noErr(t, err)
	if len(list) != 0 {
		t.Fatalf("6. the workbench sees an order's template %+v", list)
	}
	_, err = a.SaveStockTemplate(ctx, worker, b.branchID, 0, app.StockTemplateInput{Kind: "waste", Name: "收档",
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["milk"], nil, "blank", 0)}}, wa)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.LastStockDoc(ctx, worker, b.branchID, "order", nil, "", nil)
	wantCode(t, err, "FORBIDDEN")

	// a write-off is never filled up to a level
	_, err = a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "waste", Name: "收档",
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["milk"], nil, "par", 0)}}, b.oa)
	wantCode(t, err, "VALIDATION")

	// taken away: not listed, the order keeps it
	noErr(t, a.ArchiveStockTemplate(ctx, b.owner, b.branchID, tpl.ID))
	list, err = a.StockTemplates(ctx, b.owner, b.branchID, "order", false)
	noErr(t, err)
	if len(list) != 0 || *docTemplate(t, dh.ID) != tpl.ID {
		t.Fatalf("7. archived %+v", list)
	}
	_, err = a.FillStockTemplate(ctx, b.owner, b.branchID, tpl.ID)
	wantCode(t, err, "NOT_FOUND")
}

// Goods in from a template (§13, §15): the price rules of goods in are the
// same (a line without a price is refused, KC16) and the books and the
// supplier's are as without it; 照上次 by the name it came from; a unit
// taken away turns a fixed line into the base unit; a stock item not used
// any more is marked and left blank. A write-off's template keeps its
// reason; 照上次 of a write-off is the person's own.
func TestStockTemplatesReceiveWaste(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	worker, wa := b.worker(t, 0)
	tpl, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "receive", Name: "菜市场早上", SupplierName: "菜市场",
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rice"], nil, "fixed", 5000*milli), tplLine(b.ids["milk"], &b.box, "fixed", 2*milli),
			tplLine(b.ids["straw"], nil, "blank", 0)}}, b.oa)
	noErr(t, err)
	// the workbench uses it
	list, err := a.StockTemplates(ctx, worker, b.branchID, "", false)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != tpl.ID || list[0].SupplierName != "菜市场" {
		t.Fatalf("1. the workbench's templates %+v", list)
	}
	f, err := a.FillStockTemplate(ctx, worker, b.branchID, tpl.ID)
	noErr(t, err)
	if f.SupplierID != nil || f.SupplierName != "菜市场" {
		t.Fatalf("1. the fill %+v", f)
	}
	wantFill(t, "1. filled", f, b.ids["rice"], i64p(5000*milli))
	wantFill(t, "1. filled", f, b.ids["milk"], i64p(2*milli))
	wantFill(t, "1. filled", f, b.ids["straw"], nil)

	// a line without a price is refused as ever; written, it goes in
	_, err = a.PostReceipt(ctx, worker, b.branchID, app.ReceiptInput{SupplierName: "菜市场", TemplateID: &tpl.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["rice"], UnitQty: 5000 * milli}}}, uniq("r"), wa)
	wantCode(t, err, "PRICE_REQUIRED")
	if usesOf(t, tpl.ID) != 0 {
		t.Fatal("2. refused and counted")
	}
	before := b.purchases(t)
	d, err := a.PostReceipt(ctx, worker, b.branchID, app.ReceiptInput{SupplierName: "菜市场", TemplateID: &tpl.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["rice"], UnitQty: 5000 * milli, Amount: i64p(25000)},
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Price: 9500}}}, uniq("r"), wa)
	noErr(t, err)
	// the workbench sees no amounts
	if d.Total != nil || *docTemplate(t, d.ID) != tpl.ID || usesOf(t, tpl.ID) != 1 {
		t.Fatalf("3. the receipt %+v, used %d", d, usesOf(t, tpl.ID))
	}
	if q, amt := b.level(t, "rice"); q != 5000*milli || amt != 25000 {
		t.Fatalf("3. rice %d / %d", q, amt)
	}
	if q, amt := b.level(t, "milk"); q != 2000*milli || amt != 19000 {
		t.Fatalf("3. milk %d / %d", q, amt)
	}
	// no supplier of the system: nothing owed, the purchases as without a template
	if after := b.purchases(t); after != before {
		t.Fatalf("3. the purchases moved %d → %d", before, after)
	}
	b.books(t, "3. taken in")

	// 照上次 from 菜市场: as it was
	last, err := a.LastStockDoc(ctx, worker, b.branchID, "receive", nil, "菜市场", nil)
	noErr(t, err)
	if last.From != d.No || last.SupplierName != "菜市场" || len(last.Lines) != 2 {
		t.Fatalf("4. the last %+v", last)
	}
	wantFill(t, "4. the last", last, b.ids["milk"], i64p(2*milli))
	_, err = a.LastStockDoc(ctx, worker, b.branchID, "receive", nil, "便利店", nil)
	wantCode(t, err, "NOT_FOUND")

	// milk's 盒 taken away: 2 盒 of 1,000 ml are 2,000 ml; straws not used any more
	_, err = a.SaveStockItem(ctx, b.branchID, b.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml"}, b.oa)
	noErr(t, err)
	noErr(t, a.ArchiveStockItem(ctx, b.branchID, b.ids["straw"]))
	f, err = a.FillStockTemplate(ctx, b.owner, b.branchID, tpl.ID)
	noErr(t, err)
	if l := fillOf(f, b.ids["milk"]); l.UnitID != nil || *l.UnitQty != 2000*milli {
		t.Fatalf("5. milk in its base unit %+v", l)
	}
	if l := fillOf(f, b.ids["straw"]); !l.Off {
		t.Fatalf("5. straws not used any more %+v", l)
	}
	// a stock item not used any more is not written into a template
	_, err = a.SaveStockTemplate(ctx, b.owner, b.branchID, tpl.ID, app.StockTemplateInput{Name: "菜市场早上", SupplierName: "菜市场",
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["straw"], nil, "blank", 0)}}, b.oa)
	wantCode(t, err, "VALIDATION")

	// a write-off's template keeps its reason; 照上次 is the person's own
	wt, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "waste", Name: "收档 · 吧台", ReasonID: &b.reason,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rice"], nil, "blank", 0), tplLine(b.ids["milk"], nil, "blank", 0)}}, b.oa)
	noErr(t, err)
	f, err = a.FillStockTemplate(ctx, worker, b.branchID, wt.ID)
	noErr(t, err)
	if f.ReasonID == nil || *f.ReasonID != b.reason {
		t.Fatalf("6. the write-off's reason %+v", f)
	}
	w, err := a.CreateWaste(ctx, worker, b.branchID, app.WasteInput{ReasonID: b.reason, TemplateID: &wt.ID,
		Lines: []app.WasteLineInput{{StockItemID: b.ids["rice"], UnitQty: 200 * milli}}}, uniq("w"), wa)
	noErr(t, err)
	if *docTemplate(t, w.ID) != wt.ID || usesOf(t, wt.ID) != 1 {
		t.Fatalf("6. the write-off of the template, used %d", usesOf(t, wt.ID))
	}
	b.books(t, "6. written off")
	last, err = a.LastStockDoc(ctx, worker, b.branchID, "waste", nil, "", nil)
	noErr(t, err)
	if last.From != w.No || *last.ReasonID != b.reason {
		t.Fatalf("7. the worker's last write-off %+v", last)
	}
	wantFill(t, "7. the worker's last write-off", last, b.ids["rice"], i64p(200*milli))
	_, err = a.LastStockDoc(ctx, b.owner, b.branchID, "waste", nil, "", nil)
	wantCode(t, err, "NOT_FOUND")
	// a template of another kind is not the document's
	_, err = a.CreateWaste(ctx, worker, b.branchID, app.WasteInput{ReasonID: b.reason, TemplateID: &tpl.ID,
		Lines: []app.WasteLineInput{{StockItemID: b.ids["rice"], UnitQty: 100 * milli}}}, uniq("w"), wa)
	wantCode(t, err, "VALIDATION")
}

// A transfer's template fills the other store up to its usual level, less
// what it has on the way; a request's, this store's. 照上次 of a request is
// of that store.
func TestStockTemplatesTransfer(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	bgc := b.secondStore(t, "BGC")
	b.receive(t, "rawPearl", 10000, 120000)
	// no usual level at BGC yet
	_, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "transfer", Name: "每天给 BGC", OtherBranch: &bgc,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rawPearl"], nil, "par", 0)}}, b.oa)
	wantCode(t, err, "TEMPLATE_PAR")
	// the same store is not another
	_, err = a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "transfer", Name: "x", OtherBranch: &b.branchID,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rawPearl"], nil, "fixed", 1)}}, b.oa)
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveStockItem(ctx, bgc, b.ids["rawPearl"], app.StockItemInput{Class: "raw", Name: "t-rawPearl", Unit: "g", ParQty: i64p(3500 * milli)}, b.oa)
	noErr(t, err)
	tpl, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "transfer", Name: "每天给 BGC", OtherBranch: &bgc,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rawPearl"], nil, "par", 0)}}, b.oa)
	noErr(t, err)
	if tpl.OtherName != "BGC" {
		t.Fatalf("the template %+v", tpl)
	}
	f, err := a.FillStockTemplate(ctx, b.owner, b.branchID, tpl.ID)
	noErr(t, err)
	wantFill(t, "1. BGC's level", f, b.ids["rawPearl"], i64p(3500*milli))
	d, err := a.SendTransfer(ctx, b.owner, b.branchID, app.TransferInput{ToBranch: bgc, TemplateID: &tpl.ID,
		Lines: []app.TransferLineInput{{StockItemID: b.ids["rawPearl"], UnitQty: 3500 * milli}}}, uniq("t"), b.oa)
	noErr(t, err)
	if *docTemplate(t, d.ID) != tpl.ID || usesOf(t, tpl.ID) != 1 {
		t.Fatal("2. the transfer of the template")
	}
	// on its way to BGC: nothing more
	f, err = a.FillStockTemplate(ctx, b.owner, b.branchID, tpl.ID)
	noErr(t, err)
	wantFill(t, "2. on the way", f, b.ids["rawPearl"], i64p(0))
	cleanAt(t, "2. sent", b.branchID)
	last, err := a.LastStockDoc(ctx, b.owner, b.branchID, "transfer", nil, "", &bgc)
	noErr(t, err)
	if last.From != d.No || last.OtherBranch == nil || *last.OtherBranch != bgc {
		t.Fatalf("3. the last transfer %+v", last)
	}
	wantFill(t, "3. the last transfer", last, b.ids["rawPearl"], i64p(0))
}
