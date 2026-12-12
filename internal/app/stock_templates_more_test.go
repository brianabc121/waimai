package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

func suggestionOf(t *testing.T, b *buyer, kind, target string) *app.TemplateSuggestion {
	t.Helper()
	list, err := testApp.TemplateSuggestions(context.Background(), b.owner, b.branchID, time.Now())
	noErr(t, err)
	for i := range list {
		if list[i].Kind == kind && list[i].Target == target {
			return &list[i]
		}
	}
	return nil
}

func suggestLine(s *app.TemplateSuggestion, id int64) *app.FillLine {
	for i := range s.Lines {
		if s.Lines[i].StockItemID == id {
			return &s.Lines[i]
		}
	}
	return nil
}

// 存成模板？ (docs/INVENTORY_FORM_DESIGN.md §13.4): the same kind of
// document to the same one three times in four weeks, each with eight in ten
// of the latest's stock items, and no template for it yet. The template is
// the latest as 照上次 fills it, a write-off's blank. Kept a template of, or
// turned down (不用), it is not asked again.
func TestStockTemplateSuggestions(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	dairy := b.supplier(t, app.SupplierInput{Name: "Dairy Co", Terms: "cash",
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"], UnitID: &b.box, Main: true}, {StockItemID: b.ids["syrup"]}, {StockItemID: b.ids["sugar"]}}})
	_, err := a.SaveStockItem(ctx, b.branchID, b.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
		Units: []app.StockUnit{{ID: b.box, Name: "盒", Factor: 1000 * milli, BuyDefault: true}}, ParQty: i64p(20000 * milli)}, b.oa)
	noErr(t, err)
	order := func(lines ...app.OrderLineInput) int64 {
		d, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, Lines: lines}, b.oa)
		noErr(t, err)
		return d.ID
	}
	milk := app.OrderLineInput{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 12 * milli}
	syrup := app.OrderLineInput{StockItemID: b.ids["syrup"], UnitQty: 2000 * milli}
	sugar := app.OrderLineInput{StockItemID: b.ids["sugar"], UnitQty: 1000 * milli}
	target := "s:" + itoa(dairy)

	// twice, and once of other stock items: not yet
	order(milk, syrup)
	order(sugar)
	order(milk, syrup)
	if s := suggestionOf(t, b, "order", target); s != nil {
		t.Fatalf("1. twice the same: %+v", s)
	}
	// the third: milk up to its usual level, syrup as it was (none kept)
	order(milk, syrup)
	s := suggestionOf(t, b, "order", target)
	if s == nil || s.Docs != 3 || s.SupplierID == nil || *s.SupplierID != dairy || s.SupplierName != "Dairy Co" || len(s.Lines) != 2 {
		t.Fatalf("2. three times: %+v", s)
	}
	if l := suggestLine(s, b.ids["milk"]); l == nil || l.How != "par" || l.UnitID == nil || *l.UnitID != b.box {
		t.Fatalf("2. milk %+v", l)
	}
	if l := suggestLine(s, b.ids["syrup"]); l == nil || l.How != "fixed" || l.UnitQty == nil || *l.UnitQty != 2000*milli {
		t.Fatalf("2. syrup %+v", l)
	}

	// write-offs of one reason: blank, written each time
	waste := func() {
		_, err := a.CreateWaste(ctx, b.owner, b.branchID, app.WasteInput{ReasonID: b.reason,
			Lines: []app.WasteLineInput{{StockItemID: b.ids["milk"], UnitQty: 1 * milli}, {StockItemID: b.ids["syrup"], UnitQty: 1 * milli}}}, uniq("w"), b.oa)
		noErr(t, err)
	}
	b.receive(t, "milk", 3000, 30000)
	b.receive(t, "syrup", 3000, 30000)
	waste()
	waste()
	waste()
	wt := "r:" + itoa(b.reason)
	w := suggestionOf(t, b, "waste", wt)
	if w == nil || w.ReasonID == nil || *w.ReasonID != b.reason || len(w.Lines) != 2 {
		t.Fatalf("3. the write-offs: %+v", w)
	}
	for _, l := range w.Lines {
		if l.How != "blank" || l.UnitQty != nil {
			t.Fatalf("3. a write-off's line %+v", l)
		}
	}

	// kept a template of: not asked again
	_, err = a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "order", Name: "Dairy", SupplierID: &dairy,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["milk"], &b.box, "par", 0)}}, b.oa)
	noErr(t, err)
	if s := suggestionOf(t, b, "order", target); s != nil {
		t.Fatalf("4. with a template: %+v", s)
	}
	// 不用: not asked again
	wantCode(t, a.DismissTemplateSuggestion(ctx, b.owner, b.branchID, "count", wt), "VALIDATION")
	noErr(t, a.DismissTemplateSuggestion(ctx, b.owner, b.branchID, "waste", wt))
	noErr(t, a.DismissTemplateSuggestion(ctx, b.owner, b.branchID, "waste", wt))
	if w := suggestionOf(t, b, "waste", wt); w != nil {
		t.Fatalf("5. turned down: %+v", w)
	}

	// goods in from the market three times, one of them five weeks ago: not yet
	market := func() int64 {
		d, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierName: "菜市场", Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["rice"], UnitQty: 5000 * milli, Amount: i64p(25000)}}}, uniq("r"), b.oa)
		noErr(t, err)
		return d.ID
	}
	old := market()
	market()
	market()
	if s := suggestionOf(t, b, "receive", "n:菜市场"); s == nil || s.Docs != 3 || s.SupplierID != nil || s.SupplierName != "菜市场" ||
		len(s.Lines) != 1 || s.Lines[0].How != "fixed" || *s.Lines[0].UnitQty != 5000*milli {
		t.Fatalf("6. the market %+v", s)
	}
	_, err = a.DB.Exec(ctx, `UPDATE stock_docs SET created_at = now() - interval '35 days' WHERE id=$1`, old)
	noErr(t, err)
	if s := suggestionOf(t, b, "receive", "n:菜市场"); s != nil {
		t.Fatalf("7. one of them five weeks ago: %+v", s)
	}
	// the workbench keeps no templates: asked nothing
	worker, _ := b.worker(t, 0)
	list, err := a.TemplateSuggestions(ctx, worker, b.branchID, time.Now())
	noErr(t, err)
	if len(list) != 0 {
		t.Fatalf("8. the workbench: %+v", list)
	}
}

// 复制到别的店 (§13.7): a template copied to other stores of the merchant
// keeps its stock items, units and numbers; up to the usual level only where
// that store keeps one (blank there otherwise). A store with a template of
// that name, and the other store of a transfer itself, are left as they are;
// a store of another merchant is refused.
func TestStockTemplateCopy(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	bgc := b.secondStore(t, "BGC")
	ortigas := b.secondStore(t, "Ortigas")
	// the owner as signed in now, with the new stores
	_, owner, err := a.LoginTo(ctx, b.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	b.owner = owner
	dairy := b.supplier(t, app.SupplierInput{Name: "Dairy Co", Terms: "cash",
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"], UnitID: &b.box, Main: true}, {StockItemID: b.ids["syrup"]}}})
	for _, at := range []int64{b.branchID, ortigas} {
		_, err = a.SaveStockItem(ctx, at, b.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
			Units: []app.StockUnit{{ID: b.box, Name: "盒", Factor: 1000 * milli, BuyDefault: true}}, ParQty: i64p(20000 * milli)}, b.oa)
		noErr(t, err)
	}
	yes := true
	tpl, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "order", Name: "Dairy · 周一", SupplierID: &dairy,
		Remind: &yes, Lines: []app.StockTemplateLineInput{tplLine(b.ids["milk"], &b.box, "par", 0), tplLine(b.ids["syrup"], nil, "fixed", 1000*milli)}}, b.oa)
	noErr(t, err)

	// BGC keeps no usual level of milk: blank there; Ortigas does
	out, err := a.CopyStockTemplate(ctx, b.owner, b.branchID, tpl.ID, []int64{b.branchID, bgc, ortigas, bgc}, b.oa)
	noErr(t, err)
	if len(out) != 2 || out[0].BranchID != bgc || out[0].Name != "BGC" || out[0].ID == 0 || out[0].Blank != 1 || out[0].Code != "" ||
		out[1].BranchID != ortigas || out[1].ID == 0 || out[1].Blank != 0 {
		t.Fatalf("1. copied %+v", out)
	}
	at := func(branchID, id int64) *app.StockTemplate {
		list, err := a.StockTemplates(ctx, b.owner, branchID, "order", false)
		noErr(t, err)
		for i := range list {
			if list[i].ID == id {
				return &list[i]
			}
		}
		t.Fatalf("no template %d at %d", id, branchID)
		return nil
	}
	c := at(bgc, out[0].ID)
	if c.Name != tpl.Name || c.SupplierID == nil || *c.SupplierID != dairy || !c.Remind || len(c.Lines) != 2 ||
		c.Lines[0].How != "blank" || c.Lines[0].UnitID == nil || *c.Lines[0].UnitID != b.box ||
		c.Lines[1].How != "fixed" || *c.Lines[1].UnitQty != 1000*milli {
		t.Fatalf("1. BGC's copy %+v", c)
	}
	if c := at(ortigas, out[1].ID); c.Lines[0].How != "par" {
		t.Fatalf("1. Ortigas's copy %+v", c)
	}
	// again: the stores have one by that name
	out, err = a.CopyStockTemplate(ctx, b.owner, b.branchID, tpl.ID, []int64{bgc}, b.oa)
	noErr(t, err)
	if len(out) != 1 || out[0].Code != "TEMPLATE_EXISTS" || out[0].ID != 0 {
		t.Fatalf("2. again %+v", out)
	}
	// a store of another merchant
	other := stocked(t)
	_, err = a.CopyStockTemplate(ctx, b.owner, b.branchID, tpl.ID, []int64{other.branchID}, b.oa)
	wantCode(t, err, "VALIDATION")

	// a transfer to BGC: not to BGC itself
	_, err = a.SaveStockItem(ctx, bgc, b.ids["rawPearl"], app.StockItemInput{Class: "raw", Name: "t-rawPearl", Unit: "g", ParQty: i64p(3500 * milli)}, b.oa)
	noErr(t, err)
	tr, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "transfer", Name: "每天给 BGC", OtherBranch: &bgc,
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rawPearl"], nil, "par", 0)}}, b.oa)
	noErr(t, err)
	out, err = a.CopyStockTemplate(ctx, b.owner, b.branchID, tr.ID, []int64{bgc, ortigas}, b.oa)
	noErr(t, err)
	if len(out) != 2 || out[0].Code != "VALIDATION" || out[1].ID == 0 || out[1].Blank != 0 {
		t.Fatalf("3. the transfer %+v", out)
	}
	list, err := a.StockTemplates(ctx, b.owner, ortigas, "transfer", false)
	noErr(t, err)
	if len(list) != 1 || list[0].OtherBranch == nil || *list[0].OtherBranch != bgc || list[0].Lines[0].How != "par" {
		t.Fatalf("3. Ortigas's transfer %+v", list)
	}
	// the workbench sees an order's template not at all, keeps none it sees
	worker, wa := b.worker(t, 0)
	_, err = a.CopyStockTemplate(ctx, worker, b.branchID, tpl.ID, []int64{ortigas}, wa)
	wantCode(t, err, "NOT_FOUND")
	rc, err := a.SaveStockTemplate(ctx, b.owner, b.branchID, 0, app.StockTemplateInput{Kind: "receive", Name: "菜市场", SupplierName: "菜市场",
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rice"], nil, "fixed", 5000*milli)}}, b.oa)
	noErr(t, err)
	_, err = a.CopyStockTemplate(ctx, worker, b.branchID, rc.ID, []int64{ortigas}, wa)
	wantCode(t, err, "FORBIDDEN")
}
