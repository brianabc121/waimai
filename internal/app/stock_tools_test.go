package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// The fifth batch's second half (docs/INVENTORY_DESIGN.md §9.3, §19, Q16):
// the starter sets the platform edits, delivery notes read off a photo,
// recipes from a sheet. No money moves in any of them: a note read is a
// draft of a receipt, and the receipt is taken in as before (KC1, KC2).

// TestStockStarterSets: the platform's sets (§19) are what a merchant gets
// the first time stock is on, in its menu's language; a kind of store is in
// one set at most; a set's parts are its own items, with no loops; what a
// merchant got stays its own when the set changes.
func TestStockStarterSets(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	page, err := a.AdminStockTemplates(ctx)
	noErr(t, err)
	var tea *app.StockStarterSet
	for i, s := range page.Sets {
		for _, x := range s.Types {
			if x == "tea" {
				tea = &page.Sets[i]
			}
		}
	}
	if tea == nil || len(tea.Items) < 10 || page.Platform.InvoiceOn || len(page.Types) == 0 {
		t.Fatalf("the sets as the migration gave them: %+v", page)
	}

	pet := app.StockStarterSet{Name: "宠物店", Types: []string{"pet"}, Sort: 90,
		Cats: []app.StockStarterCat{{Key: "food", ZH: "宠物粮", EN: "Pet food"}},
		Items: []app.StockStarterItem{
			{Key: "kibble", Class: "raw", ZH: "狗粮", EN: "Dog food", Cat: "food", Unit: "g",
				Packs: []app.StockStarterPack{{ZH: "袋", EN: "bag", Factor: 10_000 * milli}, {ZH: "箱", EN: "case", Factor: 40_000 * milli}}},
			{Key: "broth", Class: "raw", ZH: "骨汤", EN: "Bone broth", Cat: "food", Unit: "ml"},
			{Key: "mix", Class: "semi", ZH: "拌饭", EN: "Mixed meal", Cat: "food", Unit: "g", Batch: 1_000 * milli,
				Parts: []app.StockStarterPart{{Key: "kibble", Qty: 800 * milli}, {Key: "broth", Qty: 300 * milli}}}},
		Reasons: []app.StockStarterReason{{ZH: "被宠物咬坏", EN: "Chewed by pets", Photo: true, Wasted: true}}}

	// a kind another set has; a part not in the set; a loop; a unit of its own
	bad := pet
	bad.Types = []string{"pet", "tea"}
	_, err = a.AdminSaveStockTemplate(ctx, admin, 0, bad)
	wantCode(t, err, "STARTER_TYPE_TAKEN")
	bad = pet
	bad.Items = append([]app.StockStarterItem{}, pet.Items...)
	bad.Items[2].Parts = []app.StockStarterPart{{Key: "nothing", Qty: milli}}
	_, err = a.AdminSaveStockTemplate(ctx, admin, 0, bad)
	wantCode(t, err, "VALIDATION")
	bad.Items = append([]app.StockStarterItem{}, pet.Items...)
	bad.Items = append(bad.Items, app.StockStarterItem{Key: "mix2", Class: "semi", ZH: "拌饭二", EN: "Mix 2", Unit: "g", Batch: milli,
		Parts: []app.StockStarterPart{{Key: "mix3", Qty: milli}}},
		app.StockStarterItem{Key: "mix3", Class: "semi", ZH: "拌饭三", EN: "Mix 3", Unit: "g", Batch: milli,
			Parts: []app.StockStarterPart{{Key: "mix2", Qty: milli}}})
	_, err = a.AdminSaveStockTemplate(ctx, admin, 0, bad)
	wantCode(t, err, "STOCK_SEMI_LOOP")
	bad = pet
	bad.Items = []app.StockStarterItem{{Key: "x", Class: "raw", ZH: "x", EN: "x", Unit: "斤"}}
	_, err = a.AdminSaveStockTemplate(ctx, admin, 0, bad)
	wantCode(t, err, "VALIDATION")

	saved, err := a.AdminSaveStockTemplate(ctx, admin, 0, pet)
	noErr(t, err)
	t.Cleanup(func() { _ = a.AdminDeleteStockTemplate(context.Background(), admin, saved.ID) })
	if saved.ID == 0 || len(saved.Items) != 3 || saved.Items[1].Packs == nil || saved.Used != 0 {
		t.Fatalf("saved: %+v", saved)
	}

	// a pet shop writing its menu in English gets the set in English
	s := newStore(t, false)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET business_type='pet', menu_lang='en' WHERE id=$1`, s.branchID)
	noErr(t, err)
	sys := app.Actor{Type: "system"}
	_, err = a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{Enabled: true, LeftHint: 5}, sys)
	noErr(t, err)
	ov, err := a.StockOverview(ctx, nil, s.branchID)
	noErr(t, err)
	got := map[string]app.StockItem{}
	for _, x := range ov.Items {
		if x.ForItem == nil {
			got[x.Name] = x
		}
	}
	food, mix := got["Dog food"], got["Mixed meal"]
	if len(got) != 3 || len(ov.Categories) != 1 || ov.Categories[0].Name != "Pet food" || len(food.Units) != 2 ||
		food.Units[0].Name != "bag" || food.Units[0].Factor != 10_000*milli || !food.Units[0].BuyDefault || food.Units[1].BuyDefault {
		t.Fatalf("the pet shop's stock items: %+v %+v", got, ov.Categories)
	}
	if mix.Class != "semi" || len(mix.Parts) != 2 || mix.BatchQty != 1_000*milli {
		t.Fatalf("the prepared item: %+v", mix)
	}
	reasons, err := a.WasteReasons(ctx, s.branchID, false)
	noErr(t, err)
	found := false
	for _, r := range reasons {
		if r.Name == "Chewed by pets" && r.Photo && r.Wasted && r.Code == "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the set's reason: %+v", reasons)
	}

	// the set changed: the store keeps what it got; the next store gets the new
	pet.Items[0].EN = "Cat food"
	saved, err = a.AdminSaveStockTemplate(ctx, admin, saved.ID, pet)
	noErr(t, err)
	if saved.Used != 1 {
		t.Fatalf("one merchant got the set: %d", saved.Used)
	}
	ov, err = a.StockOverview(ctx, nil, s.branchID)
	noErr(t, err)
	for _, x := range ov.Items {
		if x.Name == "Cat food" {
			t.Fatalf("a set changed a merchant's stock items")
		}
	}
	noErr(t, a.AdminDeleteStockTemplate(ctx, admin, saved.ID))
	if err := a.AdminDeleteStockTemplate(ctx, admin, saved.ID); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("deleted twice: %v", err)
	}
	// a pet shop with no set: the categories of supplies
	s2 := newStore(t, false)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET business_type='pet' WHERE id=$1`, s2.branchID)
	noErr(t, err)
	_, err = a.SaveInventorySettings(ctx, s2.branchID, app.InventorySettings{Enabled: true, LeftHint: 5}, sys)
	noErr(t, err)
	ov, err = a.StockOverview(ctx, nil, s2.branchID)
	noErr(t, err)
	if len(ov.Categories) != 2 || ov.Categories[0].Name != "耗材" {
		t.Fatalf("no set: %+v", ov.Categories)
	}
}

// fakeJPEG is a picture the stand-in reader reads the words after.
func fakeJPEG(words string) app.Upload {
	return app.Upload{Data: append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 16, 'J', 'F', 'I', 'F', 0, 0xFF, 0xD9, ' '}, words...)}
}

func setInvoiceReading(t *testing.T, on bool, day int) {
	t.Helper()
	_, err := testApp.AdminSaveStockPlatform(context.Background(), adminActor(t), app.StockPlatform{InvoiceOn: on, InvoiceDay: day})
	noErr(t, err)
}

// TestStockInvoiceRead (§9.3, Q16): a photo of a delivery note read into the
// lines of a receipt. Off until the platform turns it on and a picture model
// is set up; each line put to the stock item it was taken in as the last
// time, else to one of its name; the supplier of the name printed; so many
// a merchant a day; every call on the Token usage page. The reading takes
// nothing in.
func TestStockInvoiceRead(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	stub := settingsApp(t, config.Config{MenuVisionModel: "stub"})
	t.Cleanup(func() { setInvoiceReading(t, false, 20) })
	sup := b.supplier(t, app.SupplierInput{Name: "t-Dairy", Terms: "cash"})
	note := "LINE=Fresh Milk 1L|12|box|95;LINE=t-tea|2|kg|800|1600;LINE=Mystery Powder|3||50;SUP=t-Dairy Trading Co;TOTAL=2,980"
	photo, err := a.AddStockPhoto(ctx, b.owner, b.branchID, fakeJPEG(note))
	noErr(t, err)

	// the platform has it off; on, but with no picture model: still off
	setInvoiceReading(t, false, 20)
	r, err := stub.ReadStockInvoice(ctx, b.owner, b.branchID, photo, nil, b.oa)
	noErr(t, err)
	if r.Failed != "off" || r.Read != nil {
		t.Fatalf("off: %+v", r)
	}
	if ov, _ := stub.StockOverview(ctx, b.owner, b.branchID); ov.InvoiceRead {
		t.Fatal("the overview says a note can be read")
	}
	setInvoiceReading(t, true, 20)
	if r, err = a.ReadStockInvoice(ctx, b.owner, b.branchID, photo, nil, b.oa); err != nil || r.Failed != "off" {
		t.Fatalf("no picture model: %+v %v", r, err)
	}
	if ov, _ := stub.StockOverview(ctx, b.owner, b.branchID); !ov.InvoiceRead {
		t.Fatal("the overview says no note can be read")
	}

	// read: t-tea by its name (in kg, not one of its units: not sure), the
	// others found by nothing; the supplier of the name printed; the total
	r, err = stub.ReadStockInvoice(ctx, b.owner, b.branchID, photo, nil, b.oa)
	noErr(t, err)
	if r.Failed != "" || r.Read == nil || r.Read.Kind != "invoice" || len(r.Lines) != 3 || r.Total == nil || *r.Total != 298000 ||
		r.SupplierID == nil || *r.SupplierID != sup || r.Left != 19 {
		t.Fatalf("read: %+v", r)
	}
	milk, tea, powder := r.Lines[0], r.Lines[1], r.Lines[2]
	if milk.StockItemID != 0 || milk.Match != "" || milk.UnitQty != 12*milli || milk.UnitText != "box" || *milk.Price != 9500 {
		t.Fatalf("Fresh Milk 1L: %+v", milk)
	}
	if tea.StockItemID != b.ids["tea"] || tea.Match != "name" || tea.UnitSure || tea.UnitID != nil || *tea.Price != 80000 || *tea.Amount != 160000 {
		t.Fatalf("t-tea: %+v", tea)
	}
	if powder.StockItemID != 0 || *powder.Price != 5000 || powder.Amount != nil || powder.UnitQty != 3*milli {
		t.Fatalf("Mystery Powder: %+v", powder)
	}
	var moves int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE branch_id=$1 AND kind='receive'`, b.branchID).Scan(&moves))
	if moves != 0 {
		t.Fatalf("the reading took goods in: %d", moves)
	}

	// taken in as checked: Fresh Milk 1L is t-milk by the 盒; remembered
	d, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, PhotoIDs: []int64{photo}, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 12 * milli, Price: 9500, InvoiceName: " Fresh Milk 1L "},
		{StockItemID: b.ids["tea"], UnitQty: 2000 * milli, Price: 80, InvoiceName: "t-tea"}}}, uniq("r"), b.oa)
	noErr(t, err)
	if d.Lines[0].InvoiceName != "Fresh Milk 1L" || *d.Total != 12*9500+160000 {
		t.Fatalf("the receipt: %+v", d)
	}
	// the same note again, and for another supplier: Fresh Milk 1L is t-milk
	// by the 盒, sure; t-tea in g, remembered
	other := b.supplier(t, app.SupplierInput{Name: "t-Other", Terms: "cash"})
	for _, s := range []*int64{&sup, &other} {
		r, err = stub.ReadStockInvoice(ctx, b.owner, b.branchID, photo, s, b.oa)
		noErr(t, err)
		milk, tea = r.Lines[0], r.Lines[1]
		if milk.StockItemID != b.ids["milk"] || milk.Match != "remembered" || milk.UnitID == nil || *milk.UnitID != b.box || !milk.UnitSure {
			t.Fatalf("remembered for %d: %+v", *s, milk)
		}
		if tea.Match != "remembered" || tea.UnitID != nil || !tea.UnitSure || r.SupplierID != nil {
			t.Fatalf("t-tea remembered for %d: %+v %v", *s, tea, r.SupplierID)
		}
	}
	mid, _ := merchantOf(t, b.branchID)
	var calls int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE merchant_id=$1 AND feature='stock_invoice' AND ref_kind='stock_photo' AND ref_id=$2`,
		mid, photo).Scan(&calls))
	if calls != 3 {
		t.Fatalf("every reading on the usage page: %d", calls)
	}

	// not a note; a photo of someone else's; so many a day
	other2, err := a.AddStockPhoto(ctx, b.owner, b.branchID, fakeJPEG("NOT=1"))
	noErr(t, err)
	r, err = stub.ReadStockInvoice(ctx, b.owner, b.branchID, other2, nil, b.oa)
	noErr(t, err)
	if r.Read == nil || r.Read.Kind != "not_invoice" || len(r.Lines) != 0 {
		t.Fatalf("not a note: %+v", r)
	}
	if _, err := stub.ReadStockInvoice(ctx, b.owner, b.branchID+1_000_000, photo, nil, b.oa); err == nil {
		t.Fatal("another store's photo was read")
	}
	setInvoiceReading(t, true, 4)
	r, err = stub.ReadStockInvoice(ctx, b.owner, b.branchID, photo, nil, b.oa)
	noErr(t, err)
	if r.Failed != "limit" || r.Left != 0 {
		t.Fatalf("four a day: %+v", r)
	}
	setInvoiceReading(t, false, 20)
}

// recipeHead is the head of the recipes sheet.
var recipeHead = []any{"商品编号 Code", "商品 Item", "规格 Spec", "用料 Stock item", "用量 Qty", "单位 Unit", "出成率% Yield", "只在 Only"}

func recipeResults(o *app.RecipeSheet) []string {
	out := make([]string, len(o.Rows))
	for i, r := range o.Rows {
		out[i] = r.Result
		if r.Error != "" {
			out[i] += ":" + r.Error
		}
	}
	return out
}

// TestStockRecipeSheet (§6, 配方 Excel): the store's recipes as a sheet and
// back. A row a stock item; nothing is taken while a row is wrong; taken,
// each item listed takes stock by recipe, its rows those of the sheet; an
// item with nothing in it is left as it is; the same sheet twice is the same.
func TestStockRecipeSheet(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	m := s.milkTea(t, true)
	_, err := a.SaveStockItem(ctx, s.branchID, s.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
		Units: []app.StockUnit{{Name: "盒", Factor: 1000 * milli, BuyDefault: true}}}, sys)
	noErr(t, err)

	// the sheet given out: the milk tea's 11 rows, a row for each item with
	// no recipe; the item sold by the piece left out
	file, err := a.RecipeSheetFile(ctx, s.branchID)
	noErr(t, err)
	x, err := excelize.OpenReader(bytes.NewReader(file))
	noErr(t, err)
	rows, err := x.GetRows(x.GetSheetName(0))
	noErr(t, err)
	byItem := map[string][][]string{}
	for _, r := range rows[1:] {
		byItem[r[1]] = append(byItem[r[1]], r)
	}
	tea := byItem["鲜奶茶"]
	if len(tea) != 11 || len(byItem["chicken"]) != 1 || len(byItem["water"]) != 1 || byItem["limited"] != nil {
		t.Fatalf("the sheet given out: %v", rows)
	}
	if r := tea[0]; r[2] != "中杯" || r[3] != "t-tea" || r[4] != "8" || r[5] != "g" {
		t.Fatalf("the first row: %v", r)
	}
	if r := tea[10]; r[3] != "t-bag" || r[7] != "外卖" {
		t.Fatalf("the bag, for takeout only: %v", r)
	}

	// wrong rows: nothing is taken
	bad := sheetOf(t, recipeHead,
		[]any{"", "nothing here", "", "t-tea", 1, "", "", ""},
		[]any{"", "limited", "", "t-tea", 1, "", "", ""},
		[]any{"", "chicken", "", "t-nothing", 1, "", "", ""},
		[]any{"", "鲜奶茶", "超大杯", "t-tea", 1, "", "", ""},
		[]any{"", "chicken", "", "t-rice", 0, "", "", ""},
		[]any{"", "chicken", "", "t-rice", 1, "箱", "", ""},
		[]any{"", "chicken", "", "t-rice", 1, "", 120, ""},
		[]any{"", "chicken", "", "t-rice", 1, "", "", "早上"},
		[]any{"", "chicken", "", "t-lid", 1, "", "", ""},
		[]any{"", "chicken", "", "t-lid", 2, "", "", ""},
	)
	read, err := a.ImportRecipeSheet(ctx, s.branchID, bad, true, sys)
	noErr(t, err)
	want := []string{"error:item", "error:count", "error:stock", "error:spec", "error:qty", "error:unit", "error:yield", "error:only", "ok", "error:same"}
	if read.Done || fmt.Sprint(recipeResults(read)) != fmt.Sprint(want) {
		t.Fatalf("the wrong sheet: %v %v", read.Done, recipeResults(read))
	}
	tab, err := a.ItemStockTab(ctx, nil, s.branchID, s.chicken)
	noErr(t, err)
	if tab.Mode != "" || len(tab.Lines) != 0 {
		t.Fatalf("a wrong sheet changed the chicken: %+v", tab)
	}

	// the chicken: 150 g of rice and a bag for takeout; the milk tea: tea by
	// the spec, 0.09 盒 of milk (90 ml) at 90%, a lid; water: nothing (left)
	good := sheetOf(t, recipeHead,
		[]any{"", "chicken", "", "t-rice", 150, "g", "", ""},
		[]any{"", "chicken", "", "t-bag", 1, "", "", "外卖"},
		[]any{"", "鲜奶茶", "中杯", "t-tea", 9, "", "", ""},
		[]any{"", "鲜奶茶", "大杯", "t-tea", 12, "", "", ""},
		[]any{"", "鲜奶茶", "", "t-milk", 0.09, "盒", 90, "全部"},
		[]any{"", "鲜奶茶", "", "t-lid", 1, "", "", ""},
		[]any{"", "water", "", "", "", "", "", ""},
	)
	pre, err := a.ImportRecipeSheet(ctx, s.branchID, good, false, sys)
	noErr(t, err)
	if pre.Done || pre.Items != 2 || pre.Counts["ok"] != 6 || pre.Counts["skip"] != 1 || pre.Rows[4].Qty != 90*milli {
		t.Fatalf("the preview: %+v", pre)
	}
	for range 2 {
		done, err := a.ImportRecipeSheet(ctx, s.branchID, good, true, sys)
		noErr(t, err)
		if !done.Done || done.Items != 2 {
			t.Fatalf("taken: %+v", done)
		}
		tab, err = a.ItemStockTab(ctx, nil, s.branchID, s.chicken)
		noErr(t, err)
		if tab.Mode != "recipe" || len(tab.Lines) != 2 || tab.Lines[0].StockItemID != s.ids["rice"] || tab.Lines[0].Qty != 150*milli ||
			tab.Lines[1].Only != "takeout" {
			t.Fatalf("the chicken's recipe: %+v", tab.Lines)
		}
		tab, err = a.ItemStockTab(ctx, nil, s.branchID, m.id)
		noErr(t, err)
		if len(tab.Lines) != 4 || tab.Lines[0].SpecID == nil || *tab.Lines[0].SpecID != m.specM || tab.Lines[2].Qty != 90*milli ||
			tab.Lines[2].YieldPct == nil || *tab.Lines[2].YieldPct != 90 {
			t.Fatalf("the milk tea's recipe: %+v", tab.Lines)
		}
	}
	// what the template's 加珍珠 adds is the template's: still there
	pearl := false
	for _, c := range tab.Choices {
		for _, l := range c.Lines {
			if c.ID == m.tplPearl && l.StockItemID == s.ids["pearl"] {
				pearl = true
			}
		}
	}
	if !pearl {
		t.Fatalf("加珍珠 lost its pearls: %+v", tab.Choices)
	}
	tab, err = a.ItemStockTab(ctx, nil, s.branchID, s.water)
	noErr(t, err)
	if tab.Mode != "" {
		t.Fatalf("water was left as it is: %+v", tab)
	}
}
