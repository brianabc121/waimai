package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// wasteReason is the id of a built-in waste reason of the test store.
func (s *stockStore) wasteReason(t *testing.T, code string) int64 {
	t.Helper()
	rs, err := testApp.WasteReasons(context.Background(), s.branchID, false)
	noErr(t, err)
	for _, r := range rs {
		if r.Code == code {
			return r.ID
		}
	}
	t.Fatalf("no waste reason %s", code)
	return 0
}

// KC-S7 (docs/PRICING_CHECK.md, KC11): 熟珍珠 kept in stock. One batch
// (2,000 g) takes 生珍珠 900 g and 黑糖 120 g.
//
//	生珍珠 1,000 g for 120.00, 黑糖 1,000 g for 100.00
//	1 cup sold before any batch: −40 g at 0 (never made)
//	SC-0001: 900 g × 0.12 = 108.00 + 120 g × 0.10 = 12.00 → 2,000 g at 120.00
//	         on −40 g: 1,960 g at 0.06 = 117.60, 成本补差 −2.40
//	29 cups × 40 g × 0.06 = 69.60             800 g   48.00
//	800 g thrown away                         0       0
//	120.00 = 72.00 (2.40 + 69.60) + 48.00
//
// SC-0002 makes only 1,900 g of the same 120.00 (生珍珠 900 g more for
// 108.00 first): yield 95%, a cup 40 × 120.00 ÷ 1,900 = 2.53. SC-0003 is
// undone: everything back where it was.
func TestStockSampleKCS7_Make(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	_, err := a.SaveStockItem(ctx, s.branchID, s.ids["pearl"], app.StockItemInput{Class: "semi", Name: "t-pearl", Unit: "g",
		SemiMode: "stock", BatchQty: 2000 * milli, Parts: []app.StockPart{{StockItemID: s.ids["rawPearl"], Qty: 900 * milli},
			{StockItemID: s.ids["sugar"], Qty: 120 * milli}}}, sys)
	noErr(t, err)
	level := func(step, key string, qty, amt int64) {
		t.Helper()
		if q, v := s.level(t, key); q != qty*milli || v != amt {
			t.Fatalf("KC-S7 %s: %s %d / %d, want %d / %d", step, key, q, v, qty*milli, amt)
		}
	}
	s.receive(t, "rawPearl", 1000, 12000, "sugar", 1000, 10000)
	tea := s.recipeItem(t, "珍珠奶茶", 10000, app.RecipeRow{StockItemID: s.ids["pearl"], Qty: 40 * milli})

	list, err := a.StockMakes(ctx, nil, s.branchID, false)
	noErr(t, err)
	if len(list.Semis) != 1 || list.Semis[0].ID != s.ids["pearl"] || len(list.Semis[0].Parts) != 2 ||
		list.Semis[0].Parts[0].Qty != 900*milli || list.Semis[0].Parts[1].Qty != 120*milli {
		t.Fatalf("KC-S7 the semi-finished items %+v", list.Semis)
	}

	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea, Qty: 1}})
	checked(t, "KC-S7 a cup before the batch", o.ID)
	level("a cup before the batch", "pearl", -40, 0)

	d, err := a.MakeBatch(ctx, nil, s.branchID, app.MakeInput{StockItemID: s.ids["pearl"], Batches: milli}, uniq("m"), s.staff)
	noErr(t, err)
	if d.No != "SC-0001" || d.Status != "posted" || d.Plan != 2000*milli || d.Qty != 2000*milli || d.YieldBP != 10000 ||
		d.Total == nil || *d.Total != 12000 || len(d.Lines) != 2 || *d.Lines[0].Amount != 10800 || *d.Lines[1].Amount != 1200 {
		t.Fatalf("KC-S7 SC-0001 %+v", d)
	}
	level("SC-0001", "pearl", 1960, 11760)
	level("SC-0001", "rawPearl", 100, 1200)
	level("SC-0001", "sugar", 880, 8800)
	// the same key: the same batch
	again, err := a.MakeBatch(ctx, nil, s.branchID, app.MakeInput{StockItemID: s.ids["pearl"], Batches: milli}, "", s.staff)
	noErr(t, err)
	if again.ID == d.ID {
		t.Fatalf("KC-S7 no key, a new batch")
	}
	_, err = a.UndoMake(ctx, nil, s.branchID, again.ID, s.staff)
	noErr(t, err)
	level("a batch undone", "pearl", 1960, 11760)
	level("a batch undone", "rawPearl", 100, 1200)
	level("a batch undone", "sugar", 880, 8800)
	_, err = a.UndoMake(ctx, nil, s.branchID, again.ID, s.staff)
	wantCode(t, err, "DOC_UNDONE")
	s.clean(t, "KC-S7 SC-0001")

	o = s.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea, Qty: 29}})
	checked(t, "KC-S7 29 cups", o.ID)
	level("29 cups", "pearl", 800, 4800)
	w, err := a.CreateWaste(ctx, nil, s.branchID, app.WasteInput{ReasonID: s.wasteReason(t, "other"), Note: "4 小时到了",
		Lines: []app.WasteLineInput{{StockItemID: s.ids["pearl"], UnitQty: 800 * milli}}}, uniq("w"), sys)
	noErr(t, err)
	if w.Total == nil || *w.Total != 4800 {
		t.Fatalf("KC-S7 thrown away %+v", w.Total)
	}
	level("thrown away", "pearl", 0, 0)
	// what went into the batch = what was sold of it + what was thrown away
	var sold, adj int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(-sum(amount) FILTER (WHERE kind IN ('sale', 'sale_back')), 0),
		COALESCE(-sum(amount) FILTER (WHERE kind = 'cost_adjust'), 0) FROM stock_moves WHERE branch_id=$1 AND stock_item_id=$2`,
		s.branchID, s.ids["pearl"]).Scan(&sold, &adj))
	if sold != 6960 || adj != 240 || sold+adj+4800 != 12000 {
		t.Fatalf("KC-S7 sold %d, adjusted %d", sold, adj)
	}

	// SC-0003 (SC-0002 was undone): 1,900 g of 2,000 g
	s.receive(t, "rawPearl", 900, 10800)
	d, err = a.MakeBatch(ctx, nil, s.branchID, app.MakeInput{StockItemID: s.ids["pearl"], Batches: milli, Qty: 1900 * milli,
		Note: "火大了"}, uniq("m"), s.staff)
	noErr(t, err)
	if d.No != "SC-0003" || d.YieldBP != 9500 || *d.Total != 12000 {
		t.Fatalf("KC-S7 SC-0003 %+v", d)
	}
	o = s.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea, Qty: 1}})
	checked(t, "KC-S7 a cup of 1,900 g", o.ID)
	level("a cup of 1,900 g", "pearl", 1860, 12000-253)

	// half a batch, what was used written by hand: 500 g 生珍珠 (not 450)
	d, err = a.MakeBatch(ctx, nil, s.branchID, app.MakeInput{StockItemID: s.ids["pearl"], Batches: 500, Lines: []app.MakeLineInput{
		{StockItemID: s.ids["rawPearl"], Qty: 500 * milli}, {StockItemID: s.ids["sugar"], Qty: 60 * milli}}}, uniq("m"), s.staff)
	noErr(t, err)
	// 生珍珠 only 100 g on the book (12.00): 500 g is that and 400 g at the
	// last price 0.12, 48.00 → 60.00; 黑糖 760 g for 76.00 → 60 g 6.00
	if d.Plan != 1000*milli || d.Qty != 1000*milli || *d.Total != 6600 || len(d.Lines) != 2 || d.Lines[0].Qty != 500*milli {
		t.Fatalf("KC-S7 half a batch %+v", d)
	}
	level("half a batch", "pearl", 2860, 11747+6600)
	s.clean(t, "KC-S7")

	// refused: not kept in stock, itself, a semi-finished item taken apart,
	// nothing
	for name, in := range map[string]app.MakeInput{
		"a raw item":   {StockItemID: s.ids["sugar"], Batches: milli},
		"no batches":   {StockItemID: s.ids["pearl"]},
		"itself":       {StockItemID: s.ids["pearl"], Batches: milli, Lines: []app.MakeLineInput{{StockItemID: s.ids["pearl"], Qty: 1}}},
		"nothing used": {StockItemID: s.ids["pearl"], Batches: milli, Lines: []app.MakeLineInput{{StockItemID: s.ids["sugar"]}}},
	} {
		if _, err := a.MakeBatch(ctx, nil, s.branchID, in, "", s.staff); err == nil {
			t.Fatalf("KC-S7 %s: made", name)
		}
	}
	// the reports: the columns, and 理论 vs 实际 does not count a batch twice
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	loc, _ := time.LoadLocation(tz)
	now := time.Now().In(loc)
	f, err := a.StockFlowReport(ctx, nil, s.branchID, now.AddDate(0, 0, -1).Format("2006-01-02"), now.Format("2006-01-02"))
	noErr(t, err)
	seen := 0
	for _, r := range f.Rows {
		if r.StockItemID == s.ids["pearl"] && (r.Cols["make_in"].Qty != (2000+1900+1000)*milli || *r.Cols["make_in"].Amount != 12000+12000+6600) {
			t.Fatalf("KC-S7 进销存 加工入 %+v", r.Cols["make_in"])
		}
		if r.StockItemID == s.ids["rawPearl"] && (r.Cols["make_out"].Qty != -(900+900+500)*milli) {
			t.Fatalf("KC-S7 进销存 加工用掉 %+v", r.Cols["make_out"])
		}
		if r.StockItemID == s.ids["pearl"] || r.StockItemID == s.ids["rawPearl"] {
			seen++
		}
	}
	if seen != 2 {
		t.Fatalf("KC-S7 进销存 %d rows", len(f.Rows))
	}
}

// A recipe card's table from the good's recipe (Q20): a column a size, a row
// a stock item (a size it is not in blank), takeout-only marked, then the
// choices' stock; the signature changes with the recipe.
func TestItemRecipeTable(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	m := s.milkTea(t, true)
	tb, err := a.ItemRecipeTable(ctx, s.branchID, m.id)
	noErr(t, err)
	if len(tb.Cols) != 2 || tb.Cols[0] != "中杯" || tb.Cols[1] != "大杯" || len(tb.Rows) != 11 || tb.Sig == "" {
		t.Fatalf("the table %+v", tb)
	}
	q := func(p *int64) any {
		if p == nil {
			return nil
		}
		return *p / milli
	}
	want := []struct {
		name, only, choice string
		m, l               any
		pct                any
	}{{"t-tea", "", "", int64(8), int64(10), nil}, {"t-milk", "", "", int64(80), int64(120), nil}, {"t-syrup", "", "", int64(20), int64(30), nil},
		{"t-cupM", "", "", int64(1), nil, nil}, {"t-cupL", "", "", nil, int64(1), nil}, {"t-lid", "", "", int64(1), int64(1), nil},
		{"t-straw", "", "", int64(1), int64(1), nil}, {"t-bag", "takeout", "", int64(1), int64(1), nil},
		{"t-syrup", "", "少糖", nil, nil, -50}, {"t-syrup", "", "无糖", nil, nil, -100}, {"t-pearl", "", "加珍珠", int64(40), int64(40), nil}}
	for i, w := range want {
		r := tb.Rows[i]
		var pct any
		if r.Pct != nil {
			pct = *r.Pct
		}
		if r.Name != w.name || r.Only != w.only || r.Choice != w.choice || q(r.Qty[0]) != w.m || q(r.Qty[1]) != w.l || pct != w.pct {
			t.Fatalf("row %d: %+v (%v %v %v), want %+v", i, r, q(r.Qty[0]), q(r.Qty[1]), pct, w)
		}
	}
	// the same recipe, the same signature; changed, another
	again, err := a.ItemRecipeTable(ctx, s.branchID, m.id)
	noErr(t, err)
	if again.Sig != tb.Sig {
		t.Fatalf("the signature moved: %s → %s", tb.Sig, again.Sig)
	}
	noErr(t, a.SaveItemStock(ctx, s.branchID, m.id, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{
		{StockItemID: s.ids["tea"], Qty: 9 * milli}}}, app.Actor{Type: "system"}))
	changed, err := a.ItemRecipeTable(ctx, s.branchID, m.id)
	noErr(t, err)
	if changed.Sig == tb.Sig || len(changed.Cols) != 0 || len(changed.Rows[0].Qty) != 1 || *changed.Rows[0].Qty[0] != 9*milli {
		t.Fatalf("a changed recipe %+v", changed)
	}
	// a good taken by the piece, or not at all: no recipe
	_, err = a.ItemRecipeTable(ctx, s.branchID, s.chicken)
	wantCode(t, err, "RECIPE_NONE")
}
