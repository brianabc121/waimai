package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func tplIn(list []app.StockTemplate, id int64) *app.StockTemplate {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

// 总部模板 (docs/INVENTORY_FORM_DESIGN.md §13.7): the boss keeps a template
// for the stores of a group; a store of it uses it as it is (filled up to
// its own level), its manager cannot change it but copies it (复制一份),
// and the copy takes its place there. A store it is not for neither sees
// nor uses it, but who keeps them sees it from any store. What the head
// office changes is what the stores open next. A head office's order does
// not remind; a transfer to a store is for the others.
func TestStockTemplateHQ(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	bgc := b.secondStore(t, "BGC")
	ortigas := b.secondStore(t, "Ortigas")
	_, boss, err := a.LoginTo(ctx, b.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	mid, _ := merchantOf(t, b.branchID)
	sc, err := a.HQScopeFor(ctx, boss, mid)
	noErr(t, err)
	manila, err := a.SaveStoreGroup(ctx, sc, 0, app.StoreGroupInput{Name: uniq("马尼拉区"), Kind: "area", Branches: []int64{bgc}})
	noErr(t, err)
	mname := uniq("m")
	_, err = a.CreateStaff(ctx, bgc, app.NewUser{Username: mname, Password: "password1", DisplayName: "经理", Role: "manager"})
	noErr(t, err)
	_, manager, err := a.LoginTo(ctx, mname, "password1", app.EntryOffice)
	noErr(t, err)
	ma := app.Actor{Type: "staff", ID: manager.ID}
	ba := app.Actor{Type: "staff", ID: boss.ID}

	// who keeps them: the boss, with the stores and groups
	hq, err := a.TemplateHQOf(ctx, boss, b.branchID)
	noErr(t, err)
	if hq == nil || len(hq.Stores) != 3 || len(hq.Groups) != 1 || hq.Groups[0].ID != manila {
		t.Fatalf("1. the boss's %+v", hq)
	}
	if hq, err := a.TemplateHQOf(ctx, manager, bgc); err != nil || hq != nil {
		t.Fatalf("1. the manager's %+v %v", hq, err)
	}
	line := func(n int64) []app.StockTemplateLineInput {
		return []app.StockTemplateLineInput{tplLine(b.ids["rice"], nil, "fixed", n), tplLine(b.ids["milk"], nil, "par", 0)}
	}
	in := app.StockTemplateInput{Kind: "receive", Name: "菜市场早上", SupplierName: "菜市场", Lines: line(5000 * milli)}
	// the manager keeps none; the stores chosen are the merchant's, at least one
	in.HQ = &app.TemplateScope{All: true}
	_, err = a.SaveStockTemplate(ctx, manager, bgc, 0, in, ma)
	wantCode(t, err, "HQ_STOCK_TEMPLATE")
	in.HQ = &app.TemplateScope{}
	_, err = a.SaveStockTemplate(ctx, boss, b.branchID, 0, in, ba)
	wantCode(t, err, "VALIDATION")
	other := stocked(t)
	in.HQ = &app.TemplateScope{Branches: []int64{other.branchID}}
	_, err = a.SaveStockTemplate(ctx, boss, b.branchID, 0, in, ba)
	wantCode(t, err, "VALIDATION")
	// for 马尼拉区; milk is filled up to each store's own level (none kept here: no TEMPLATE_PAR)
	in.HQ = &app.TemplateScope{Groups: []int64{manila, manila}}
	tpl, err := a.SaveStockTemplate(ctx, boss, b.branchID, 0, in, ba)
	noErr(t, err)
	if !tpl.HQ || tpl.Here || !tpl.Edit || tpl.Scope == nil || tpl.Scope.All || len(tpl.Scope.Groups) != 1 || tpl.Lines[1].How != "par" {
		t.Fatalf("2. the head office's %+v", tpl)
	}

	// 总店 is not of 马尼拉区: not there to use, listed to the boss on 库存 → 模板
	list, err := a.StockTemplates(ctx, boss, b.branchID, "", false)
	noErr(t, err)
	if tplIn(list, tpl.ID) != nil {
		t.Fatal("3. used at 总店")
	}
	list, err = a.StockTemplates(ctx, boss, b.branchID, "", true)
	noErr(t, err)
	if x := tplIn(list, tpl.ID); x == nil || x.Here || !x.Edit {
		t.Fatalf("3. the boss's list at 总店 %+v", x)
	}
	_, err = a.FillStockTemplate(ctx, boss, b.branchID, tpl.ID)
	wantCode(t, err, "NOT_FOUND")
	// BGC uses it as it is
	list, err = a.StockTemplates(ctx, manager, bgc, "", true)
	noErr(t, err)
	if x := tplIn(list, tpl.ID); x == nil || !x.HQ || !x.Here || x.Edit {
		t.Fatalf("4. BGC's %+v", x)
	}
	f, err := a.FillStockTemplate(ctx, manager, bgc, tpl.ID)
	noErr(t, err)
	wantFill(t, "4. BGC's fill", f, b.ids["rice"], i64p(5000*milli))
	wantFill(t, "4. BGC's fill", f, b.ids["milk"], nil)
	_, err = a.SaveStockTemplate(ctx, manager, bgc, tpl.ID, app.StockTemplateInput{Name: "x", Lines: line(1000 * milli)}, ma)
	wantCode(t, err, "HQ_STOCK_TEMPLATE")
	wantCode(t, a.ArchiveStockTemplate(ctx, manager, bgc, tpl.ID), "HQ_STOCK_TEMPLATE")
	d, err := a.PostReceipt(ctx, manager, bgc, app.ReceiptInput{SupplierName: "菜市场", TemplateID: &tpl.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["rice"], UnitQty: 5000 * milli, Amount: i64p(25000)}}}, uniq("r"), ma)
	noErr(t, err)
	if *docTemplate(t, d.ID) != tpl.ID || usesOf(t, tpl.ID) != 1 {
		t.Fatal("4. used at BGC")
	}
	// Ortigas is not of it: not used there
	_, err = a.PostReceipt(ctx, boss, ortigas, app.ReceiptInput{SupplierName: "菜市场", TemplateID: &tpl.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["rice"], UnitQty: 5000 * milli, Amount: i64p(25000)}}}, uniq("r"), ba)
	wantCode(t, err, "VALIDATION")

	// the boss changes it from 总店, the stores kept: BGC opens the new one
	_, err = a.SaveStockTemplate(ctx, boss, b.branchID, tpl.ID, app.StockTemplateInput{Name: "菜市场早上", SupplierName: "菜市场", Lines: line(3000 * milli)}, ba)
	noErr(t, err)
	f, err = a.FillStockTemplate(ctx, manager, bgc, tpl.ID)
	noErr(t, err)
	wantFill(t, "5. changed", f, b.ids["rice"], i64p(3000*milli))

	// 复制一份: BGC's own, in its place there
	out, err := a.CopyStockTemplate(ctx, manager, bgc, tpl.ID, []int64{bgc}, ma)
	noErr(t, err)
	if len(out) != 1 || out[0].ID == 0 || out[0].Name != "BGC" || out[0].Code != "" {
		t.Fatalf("6. copied %+v", out)
	}
	list, err = a.StockTemplates(ctx, manager, bgc, "receive", true)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != out[0].ID || list[0].HQ || !list[0].Edit || list[0].Name != "菜市场早上" || *list[0].Lines[0].UnitQty != 3000*milli {
		t.Fatalf("6. BGC's after the copy %+v", list)
	}
	// the copy is BGC's: milk blank there (it keeps no level of it), changed by its manager
	if out[0].Blank != 1 || list[0].Lines[1].How != "blank" {
		t.Fatalf("6. milk at BGC %+v", list[0].Lines)
	}
	_, err = a.SaveStockTemplate(ctx, manager, bgc, out[0].ID, app.StockTemplateInput{Name: "菜市场早上", SupplierName: "菜市场",
		Lines: []app.StockTemplateLineInput{tplLine(b.ids["rice"], nil, "fixed", 4000*milli)}}, ma)
	noErr(t, err)

	// every store now: Ortigas has it; BGC keeps its own
	_, err = a.SaveStockTemplate(ctx, boss, b.branchID, tpl.ID, app.StockTemplateInput{Name: "菜市场早上", SupplierName: "菜市场", Lines: line(3000 * milli),
		HQ: &app.TemplateScope{All: true}}, ba)
	noErr(t, err)
	list, err = a.StockTemplates(ctx, boss, ortigas, "receive", false)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != tpl.ID || !list[0].Edit {
		t.Fatalf("7. Ortigas's %+v", list)
	}
	list, err = a.StockTemplates(ctx, manager, bgc, "receive", false)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != out[0].ID {
		t.Fatalf("7. BGC keeps its own %+v", list)
	}
	// taken away by the boss: gone at Ortigas
	noErr(t, a.ArchiveStockTemplate(ctx, boss, ortigas, tpl.ID))
	if list, _ := a.StockTemplates(ctx, boss, ortigas, "receive", true); len(list) != 0 {
		t.Fatalf("8. taken away %+v", list)
	}

	// a head office's order does not remind
	dairy := b.supplier(t, app.SupplierInput{Name: "Dairy Co", Terms: "cash", Items: []app.SupplierItemInput{{StockItemID: b.ids["syrup"]}}})
	yes := true
	o, err := a.SaveStockTemplate(ctx, boss, b.branchID, 0, app.StockTemplateInput{Kind: "order", Name: "Dairy", SupplierID: &dairy, Remind: &yes,
		HQ: &app.TemplateScope{All: true}, Lines: []app.StockTemplateLineInput{tplLine(b.ids["syrup"], nil, "fixed", 1000*milli)}}, ba)
	noErr(t, err)
	if o.Remind || !o.Here {
		t.Fatalf("9. the head office's order %+v", o)
	}
	// sending to 总店, for every store: not for 总店 itself
	rq, err := a.SaveStockTemplate(ctx, boss, b.branchID, 0, app.StockTemplateInput{Kind: "transfer", Name: "退回总店", OtherBranch: &b.branchID,
		HQ: &app.TemplateScope{All: true}, Lines: []app.StockTemplateLineInput{tplLine(b.ids["rawPearl"], nil, "fixed", 1000*milli)}}, ba)
	noErr(t, err)
	if rq.Here {
		t.Fatalf("10. sending to itself %+v", rq)
	}
	list, err = a.StockTemplates(ctx, boss, bgc, "transfer", false)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != rq.ID || list[0].OtherName == "" {
		t.Fatalf("10. BGC sends to 总店 %+v", list)
	}
}
