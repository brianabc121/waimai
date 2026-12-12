package app_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The grid on a computer, second batch (docs/INVENTORY_FORM_DESIGN.md
// §14.4–14.5): a stock item's own code (no two alike, either case), the
// initials of its pinyin, the ones written lately first; rows pasted put
// to stock items by the name remembered, the name, the code, a barcode, and
// a row put by hand remembered; what the row's stock item has on the way
// and its last three prices; the code on the opening and recipe sheets.
func TestStockGridFinding(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	save := func(key, name, code string, units ...app.StockUnit) error {
		c := code
		_, err := a.SaveStockItem(ctx, b.branchID, b.ids[key], app.StockItemInput{Class: "raw", Name: name, Unit: "g", Code: &c,
			Units: units}, b.oa)
		return err
	}
	// 1. codes: R-01 for the rice; r-01 again for the sugar is the same code
	noErr(t, save("rice", "t-rice", " R-01 "))
	var e *app.Error
	if err := save("sugar", "t-sugar", "r-01"); !errors.As(err, &e) || e.Code != "STOCK_CODE_TAKEN" || e.Details.(map[string]any)["name"] != "t-rice" {
		t.Fatalf("1. r-01 is the rice's: %v", err)
	}
	if err := save("sugar", "t-sugar", "A 1"); !errors.As(err, &e) || e.Code != "VALIDATION" {
		t.Fatalf("1. no spaces in a code: %v", err)
	}
	noErr(t, save("sugar", "芋圆粉", "S-01"))
	// left out (nil), the code stays
	_, err := a.SaveStockItem(ctx, b.branchID, b.ids["sugar"], app.StockItemInput{Class: "raw", Name: "芋圆粉", Unit: "g"}, b.oa)
	noErr(t, err)
	ov, err := a.StockOverview(ctx, b.owner, b.branchID)
	noErr(t, err)
	item := func(id int64) app.StockItem {
		for _, x := range ov.Items {
			if x.ID == id {
				return x
			}
		}
		t.Fatalf("no item %d", id)
		return app.StockItem{}
	}
	if x := item(b.ids["sugar"]); x.Code != "S-01" || x.Py != "yyf" || x.Recent {
		t.Fatalf("1. 芋圆粉: S-01, yyf, nothing written yet: %+v", x)
	}
	if x := item(b.ids["rice"]); x.Code != "R-01" {
		t.Fatalf("1. the rice's code without the spaces: %q", x.Code)
	}

	// 2. a receipt of the rice: it is written lately
	sup := b.supplier(t, app.SupplierInput{Name: "粮油行", Terms: "cash"})
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["rice"], UnitQty: 2000 * milli, Price: 6}}}, uniq("r"), b.oa)
	noErr(t, err)
	ov, err = a.StockOverview(ctx, b.owner, b.branchID)
	noErr(t, err)
	if !item(b.ids["rice"]).Recent || item(b.ids["tea"]).Recent {
		t.Fatalf("2. the rice written lately, the tea not")
	}

	// 3. pasting: the rice by its code (either case), the milk by its
	// name, the tea by a barcode, a box of milk by the box's barcode; a
	// name of nothing is left for a person
	noErr(t, save("tea", "t-tea", "", app.StockUnit{Name: "包", Factor: 500 * milli, BuyDefault: true}))
	_, err = a.SaveStockItem(ctx, b.branchID, b.ids["tea"], app.StockItemInput{Class: "raw", Name: "t-tea", Unit: "g",
		Barcodes: []string{"480001"}, Units: []app.StockUnit{{Name: "包", Factor: 500 * milli, BuyDefault: true}}}, b.oa)
	noErr(t, err)
	_, err = a.SaveStockItem(ctx, b.branchID, b.ids["milk"], app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml",
		Units: []app.StockUnit{{ID: b.box, Name: "盒", Factor: 1000 * milli, BuyDefault: true, Barcode: "480002"}}}, b.oa)
	noErr(t, err)
	rows := []app.InvoiceReadLine{{Name: "r-01", Qty: "5", Price: "6"}, {Name: "T-Milk", Qty: "2", Unit: "盒", Price: "95"},
		{Name: "480001", Qty: "3"}, {Name: "480002", Qty: "1"}, {Name: "白砂糖", Qty: "10"}}
	got, err := a.PasteRows(ctx, b.branchID, &sup, rows)
	noErr(t, err)
	want := []string{
		fmt.Sprintf("%d code 5000", b.ids["rice"]), fmt.Sprintf("%d name 2000 box", b.ids["milk"]),
		fmt.Sprintf("%d barcode 3000", b.ids["tea"]), fmt.Sprintf("%d barcode 1000 box", b.ids["milk"]), "0  10000",
	}
	for i, l := range got {
		s := fmt.Sprintf("%d %s %d", l.StockItemID, l.Match, l.UnitQty)
		if l.UnitID != nil && *l.UnitID == b.box {
			s += " box"
		}
		if s != want[i] {
			t.Fatalf("3. row %d: %s, want %s", i, s, want[i])
		}
	}
	if *got[0].Price != 600 || *got[1].Price != 9500 {
		t.Fatalf("3. the prices: %v %v", *got[0].Price, *got[1].Price)
	}
	// 白砂糖 put to the sugar by hand: remembered for this supplier
	noErr(t, a.RememberPasteNames(ctx, b.branchID, &sup, []app.PasteName{{Name: "白砂糖", StockItemID: b.ids["sugar"]}}))
	got, err = a.PasteRows(ctx, b.branchID, &sup, rows[4:])
	noErr(t, err)
	if got[0].StockItemID != b.ids["sugar"] || got[0].Match != "remembered" {
		t.Fatalf("3. 白砂糖 remembered: %+v", got[0])
	}
	if err := a.RememberPasteNames(ctx, b.branchID, &sup, []app.PasteName{{Name: "x", StockItemID: b.ids["sugar"], UnitID: &b.box}}); !errors.As(err, &e) ||
		e.Code != "VALIDATION" {
		t.Fatalf("3. the milk's box is not the sugar's unit: %v", err)
	}
	if _, err := a.PasteRows(ctx, b.branchID, nil, nil); !errors.As(err, &e) || e.Code != "VALIDATION" {
		t.Fatalf("3. nothing pasted: %v", err)
	}

	// 4. the milk: 10 boxes ordered and sent, 4 came (6 on the way); taken
	// in at 95.00, 98.00, given, then 100.00 a box: the last three are
	// 100.00, 98.00, 95.00 (the gift left out), newest first
	dairy := b.supplier(t, app.SupplierInput{Name: "乳业", Terms: "month", TermsDays: 30})
	d, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 10 * milli, Price: i64p(9500)}}}, b.oa)
	noErr(t, err)
	d, err = a.OrderAct(ctx, b.owner, b.branchID, d.ID, "send")
	noErr(t, err)
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{OrderID: &d.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 4 * milli, OrderLine: &d.Lines[0].ID}}}, uniq("r"), b.oa)
	noErr(t, err)
	for _, p := range []int64{9800, 0, 10000} {
		time.Sleep(5 * time.Millisecond)
		_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &dairy, Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: milli, Price: p, Gift: p == 0}}}, uniq("r"), b.oa)
		noErr(t, err)
	}
	by, err := a.StockItemBuying(ctx, b.owner, b.branchID, b.ids["milk"])
	noErr(t, err)
	if by.OnWay != 6000*milli || len(by.Prices) != 3 {
		t.Fatalf("4. 6 boxes (6,000 ml) on the way, three prices: %+v", by)
	}
	for i, p := range []int64{10000, 9800, 9500} {
		if by.Prices[i].Price != p || by.Prices[i].UnitName != "盒" || by.Prices[i].Supplier != "乳业" {
			t.Fatalf("4. price %d: %+v", i, by.Prices[i])
		}
	}
	worker, _ := b.worker(t, 0)
	by, err = a.StockItemBuying(ctx, worker, b.branchID, b.ids["milk"])
	noErr(t, err)
	if by.OnWay != 6000*milli || len(by.Prices) != 0 || by.Costs {
		t.Fatalf("4. the workbench sees no prices: %+v", by)
	}
	other := newStore(t, false)
	if _, err := a.StockItemBuying(ctx, b.owner, other.branchID, b.ids["milk"]); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("4. another merchant's: %v", err)
	}
}

// The code on the opening sheet: a row is the stock item of its code
// before the one of its name; a new one takes its code; one with no code
// takes the sheet's; another's code, a code twice, a code of an item with
// another one are wrong. And the recipe sheet's 用料编号.
func TestStockCodeOnSheets(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	code := func(key, c string) {
		_, err := a.SaveStockItem(ctx, s.branchID, s.ids[key], app.StockItemInput{Class: "raw", Name: "t-" + key, Unit: "g", Code: &c}, sys)
		noErr(t, err)
	}
	code("rice", "R-01")
	head := append([]any{"编号 Code"}, openingHead...)
	bad := sheetOf(t, head,
		[]any{"R-01", "t-tea", "", "", "", "", "", "", 1, "", 1, "", ""},    // the rice's code on the tea
		[]any{"X 1", "t-x1", "原料", "", "g", "", "", "", 1, "", 1, "", ""},   // a space
		[]any{"N-1", "t-new1", "原料", "", "g", "", "", "", 1, "", 1, "", ""}, // fine
		[]any{"n-1", "t-new2", "原料", "", "g", "", "", "", 1, "", 1, "", ""}, // the same code again
		[]any{"R-02", "t-rice", "", "", "", "", "", "", 1, "", 1, "", ""},   // the rice has R-01
	)
	read, err := a.ImportStockOpening(ctx, nil, s.branchID, bad, false, "", sys)
	noErr(t, err)
	want := []string{"error:code_taken", "error:item_code", "new", "error:same", "error:code_differs"}
	if fmt.Sprint(openingResults(read)) != fmt.Sprint(want) {
		t.Fatalf("the wrong sheet: %v", openingResults(read))
	}
	good := sheetOf(t, head,
		[]any{"r-01", "白米", "", "", "", "", "", "", 1000, "", 0.06, "", ""},    // the rice by its code
		[]any{"S-9", "t-sugar", "", "", "", "", "", "", 500, "", 0.02, "", ""}, // the sugar takes S-9
		[]any{"P-1", "t-paper", "物料", "", "pc", "", "", "", 10, "", 1, "", ""}, // a new one with P-1
	)
	done, err := a.ImportStockOpening(ctx, nil, s.branchID, good, true, uniq("op"), sys)
	noErr(t, err)
	if !done.Done || fmt.Sprint(openingResults(done)) != "[exists exists new]" || done.Rows[0].Name != "t-rice" {
		t.Fatalf("taken: %v %+v", openingResults(done), done.Rows[0])
	}
	ov, err := a.StockOverview(ctx, nil, s.branchID)
	noErr(t, err)
	codes := map[string]string{}
	for _, x := range ov.Items {
		codes[x.Name] = x.Code
	}
	if codes["t-rice"] != "R-01" || codes["t-sugar"] != "S-9" || codes["t-paper"] != "P-1" {
		t.Fatalf("the codes: %v", codes)
	}

	// the recipe sheet: 用料编号 first, a name written as well the same one's
	rhead := append(append([]any{}, recipeHead...), "用料编号 Stock code")
	sheet := sheetOf(t, rhead,
		[]any{"", "chicken", "", "", 150, "g", "", "", "r-01"},
		[]any{"", "chicken", "", "t-bag", 1, "", "", "", "R-01"},
		[]any{"", "chicken", "", "", 1, "", "", "", "Z-9"},
	)
	rs, err := a.ImportRecipeSheet(ctx, s.branchID, sheet, false, sys)
	noErr(t, err)
	if fmt.Sprint(recipeResults(rs)) != "[ok error:stock_code_name error:stock_code]" {
		t.Fatalf("the recipe sheet by code: %v", recipeResults(rs))
	}
	file, err := a.RecipeSheetFile(ctx, s.branchID)
	noErr(t, err)
	if len(file) == 0 {
		t.Fatal("no recipe sheet")
	}
}
