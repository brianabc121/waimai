package app_test

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// KC-S17 (docs/PRICING_CHECK.md; the report of KC-S5 in
// docs/INVENTORY_DESIGN.md §20): 鸡腿 between two counts, while selling.
//
//	counted 200 (₱18.00 each)                         200   3,600.00
//	in 300 × ₱19.00                                   500   9,300.00 (₱18.60)
//	380 鸡腿饭 sold (₱150.00, one leg each), 380 × 18.60  120   2,232.00
//	6 spilled, 6 × 18.60 = 111.60                     114   2,120.40
//	counted 105: the book then 114, −9 × 18.60 = −167.40
//	2 more sold after it was written, before it was taken: not in it
//	taken: 114 − 2 − 9 = 103; 2,120.40 − 37.20 − 167.40 = 1,915.80
//
// 理论 vs 实际: 实际 = 200 + 300 − 105 = 395, 3,600.00 + 5,700.00 − 1,953.00
// = 7,347.00; 理论 380, 7,068.00; 损耗 6, 111.60; 说不清 9, 167.40, of 386
// it should have used: 2.33% (233). Sold 380 × 150.00 = 57,000.00 in the span
// (no tax, no discount): 理论成本率 7,068 ÷ 57,000 = 12.40% (1240), 实际
// 7,347 ÷ 57,000 = 12.889% (1289). 7,068.00 + 111.60 + 167.40 = 7,347.00.
//
// 进销存 of the day: 入库 500, 9,300.00; 销售 −382, −7,105.20 (7,068.00 +
// 37.20); 损耗 −6, −111.60; 盘亏 −9, −167.40; 期末 103, 1,915.80 (KC13).
// 毛利: 鸡腿饭 382 portions, 57,300.00, cost 7,105.20, margin 50,194.80,
// 12.40% (7,105.20 ÷ 57,300 = 12.4000%); a portion costs 18.60 now, of
// 150.00: 12.40%.
func TestStockSampleKCS17_Reports(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	leg, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "raw", Name: "t-鸡腿", Unit: "pc"}, sys)
	noErr(t, err)
	s.ids["leg"] = leg
	rice := s.recipeItem(t, "鸡腿饭", 15000, app.RecipeRow{StockItemID: leg, Qty: milli})
	made := func(o *app.Order) {
		_, err := a.DB.Exec(ctx, `UPDATE order_items SET prep_status='ready' WHERE order_id=$1`, o.ID)
		noErr(t, err)
	}
	sheet, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "t-收档", AutoPost: true, ItemIDs: []int64{leg}}, sys)
	noErr(t, err)
	countIt := func(step string, qty int64, between func()) *app.StockCount {
		t.Helper()
		c, err := a.StartCount(ctx, nil, s.branchID, sheet.ID, s.staff)
		noErr(t, err)
		_, err = a.CountLine(ctx, nil, s.branchID, c.ID, leg, app.CountLineInput{Qty: ptr64(qty * milli)}, s.staff)
		noErr(t, err)
		if between != nil {
			between()
		}
		c, err = a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff)
		noErr(t, err)
		if c.Status != "posted" {
			t.Fatalf("KC-S17 %s: the count is %s, not taken", step, c.Status)
		}
		return c
	}
	level := func(step string, qty, amt int64) {
		t.Helper()
		if q, v := s.level(t, "leg"); q != qty*milli || v != amt {
			t.Fatalf("KC-S17 %s: %d / %d, want %d / %d", step, q, v, qty*milli, amt)
		}
	}

	s.receive(t, "leg", 200, 360000)
	first := countIt("the first count", 200, nil)
	s.receive(t, "leg", 300, 570000)
	level("in", 500, 930000)
	// a line takes up to 99: 4 × 95
	sold := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: rice, Qty: 95}, {ItemID: rice, Qty: 95}, {ItemID: rice, Qty: 95},
		{ItemID: rice, Qty: 95}})
	made(sold)
	checked(t, "KC-S17 380 sold", sold.ID)
	level("sold", 120, 223200)
	reasons, err := a.WasteReasons(ctx, s.branchID, false)
	noErr(t, err)
	var spilled int64
	for _, r := range reasons {
		if r.Code == "spilled" {
			spilled = r.ID
		}
	}
	w, err := a.CreateWaste(ctx, nil, s.branchID, app.WasteInput{ReasonID: spilled,
		Lines: []app.WasteLineInput{{StockItemID: leg, UnitQty: 6 * milli}}}, uniq("w"), sys)
	noErr(t, err)
	if w.Status != "posted" {
		t.Fatalf("KC-S17 the waste is %s", w.Status)
	}
	level("spilled", 114, 212040)
	var after *app.Order
	second := countIt("the second count", 105, func() {
		after = s.place(t, "pickup", []app.QuoteLineInput{{ItemID: rice, Qty: 2}})
		made(after)
	})
	checked(t, "KC-S17 2 more sold", after.ID)
	level("counted", 103, 191580)
	s.clean(t, "KC-S17")

	// 理论 vs 实际: by default the last count and the one before it
	g, err := a.StockGapReport(ctx, nil, s.branchID, 0, 0, false)
	noErr(t, err)
	if g.From == nil || g.To == nil || g.From.ID != first.ID || g.To.ID != second.ID || len(g.Rows) != 1 {
		t.Fatalf("KC-S17 the counts %+v → %+v, %d rows", g.From, g.To, len(g.Rows))
	}
	r := g.Rows[0]
	for _, x := range []struct {
		name     string
		got      app.QtyAmt
		qty, amt int64
	}{{"期初", r.Open, 200, 360000}, {"进来的", r.In, 300, 570000}, {"期末", r.Close, 105, 195300},
		{"实际", r.Actual, 395, 734700}, {"理论", r.Theory, 380, 706800}, {"损耗", r.Waste, 6, 11160},
		{"说不清", r.Unknown, 9, 16740}} {
		if x.got.Qty != x.qty*milli || x.got.Amount == nil || *x.got.Amount != x.amt {
			t.Fatalf("KC-S17 %s: %d / %v, want %d / %d", x.name, x.got.Qty, x.got.Amount, x.qty*milli, x.amt)
		}
	}
	if r.PctBP == nil || *r.PctBP != 233 || r.Flag {
		t.Fatalf("KC-S17 说不清 of what it should have used: %v (flag %v), want 2.33%%", r.PctBP, r.Flag)
	}
	if v := *g.Theory + *g.Waste + *g.Unknown; v != *g.Actual {
		t.Fatalf("KC-S17 %d + %d + %d is not %d", *g.Theory, *g.Waste, *g.Unknown, *g.Actual)
	}
	if g.Sales == nil || *g.Sales != 5700000 || *g.TheoryBP != 1240 || *g.ActualBP != 1289 {
		t.Fatalf("KC-S17 sales %v, rates %v / %v; want 57,000.00, 12.40%% / 12.89%%", g.Sales, g.TheoryBP, g.ActualBP)
	}
	if len(g.Windows) != 1 || *g.Windows[0].TheoryBP != 1240 || *g.Windows[0].ActualBP != 1289 {
		t.Fatalf("KC-S17 the spans %+v", g.Windows)
	}
	if h := g.Top; h == nil || h.StockItemID != leg || h.Receipts != 1 || h.Products != 1 || len(h.Sheets) != 1 {
		t.Fatalf("KC-S17 where to look %+v", h)
	}
	// counts the wrong way round
	if _, err := a.StockGapReport(ctx, nil, s.branchID, second.ID, first.ID, false); codeOf(err) != "VALIDATION" {
		t.Fatalf("the second count before the first: %v", err)
	}

	// 进销存 of the day (KC13)
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	loc, _ := time.LoadLocation(tz)
	today := time.Now().In(loc).Format("2006-01-02")
	f, err := a.StockFlowReport(ctx, nil, s.branchID, today, today)
	noErr(t, err)
	var row *app.StockFlowRow
	for i := range f.Rows {
		x := &f.Rows[i]
		sum := x.Open.Qty
		amt := *x.Open.Amount
		for _, c := range f.Cols {
			sum += x.Cols[c].Qty
			amt += *x.Cols[c].Amount
		}
		if sum != x.Close.Qty || amt != *x.Close.Amount {
			t.Fatalf("KC13 %s: %d / %d, closing %d / %d", x.Name, sum, amt, x.Close.Qty, *x.Close.Amount)
		}
		var lq, la int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT qty, amount FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`,
			s.branchID, x.StockItemID).Scan(&lq, &la))
		if lq != x.Close.Qty || la != *x.Close.Amount {
			t.Fatalf("KC13 %s closes at %d / %d, the book is %d / %d", x.Name, x.Close.Qty, *x.Close.Amount, lq, la)
		}
		if x.StockItemID == leg {
			row = x
		}
	}
	if row == nil {
		t.Fatal("KC-S17 no 鸡腿 in 进销存")
	}
	for _, x := range []struct {
		col      string
		qty, amt int64
	}{{"in", 500, 930000}, {"sale", -382, -710520}, {"waste", -6, -11160}, {"count", -9, -16740}, {"import", 0, 0},
		{"back", 0, 0}, {"adjust", 0, 0}, {"cost", 0, 0}} {
		if c := row.Cols[x.col]; c.Qty != x.qty*milli || *c.Amount != x.amt {
			t.Fatalf("KC-S17 进销存 %s: %d / %d, want %d / %d", x.col, c.Qty, *c.Amount, x.qty*milli, x.amt)
		}
	}
	if row.Open.Qty != 0 || row.Close.Qty != 103*milli || *row.Close.Amount != 191580 {
		t.Fatalf("KC-S17 进销存 %+v → %+v", row.Open, row.Close)
	}
	// yesterday: nothing had happened yet
	y := time.Now().In(loc).AddDate(0, 0, -1).Format("2006-01-02")
	if f, err := a.StockFlowReport(ctx, nil, s.branchID, y, y); err != nil || len(f.Rows) != 0 {
		t.Fatalf("yesterday %v %+v", err, f)
	}

	// 商品成本和毛利 of the day
	m, err := a.StockMarginReport(ctx, nil, s.branchID, today, today, 0)
	noErr(t, err)
	var mr *app.StockMarginRow
	for i := range m.Rows {
		if m.Rows[i].ItemID == rice {
			mr = &m.Rows[i]
		}
	}
	if mr == nil || mr.Qty != 382 || mr.Sales != 5730000 || mr.SoldCost != 710520 || mr.Margin != 5019480 || *mr.RateBP != 1240 ||
		*mr.Cost != 1860 || *mr.CostBP != 1240 {
		t.Fatalf("KC-S17 毛利 %+v", mr)
	}
	if m.Sales != 5730000 || m.SoldCost != 710520 || m.Extras != 0 || m.Margin != 5019480 {
		t.Fatalf("KC-S17 毛利 total %+v", m)
	}

	// 损耗 of the day; 进货和进价
	wr, err := a.WasteRange(ctx, nil, s.branchID, today, today)
	noErr(t, err)
	if *wr.Total != 11160 || *wr.Purchases != 930000 || len(wr.Items) != 1 || wr.Items[0].Qty != 6*milli || wr.Days != 1 {
		t.Fatalf("KC-S17 损耗 %+v", wr)
	}
	b, err := a.StockBuyReport(ctx, nil, s.branchID, today, today)
	noErr(t, err)
	var pr *app.StockPriceRow
	for i := range b.Items {
		if b.Items[i].StockItemID == leg {
			pr = &b.Items[i]
		}
	}
	// ₱18.00 then ₱19.00 a piece: 1,800,000 and 1,900,000 thousandths of a cent, +5.56%
	if pr == nil || len(pr.Points) != 2 || pr.First != 1800000 || pr.Last != 1900000 || *pr.ChangeBP != 556 || pr.Spent != 930000 {
		t.Fatalf("KC-S17 进价 %+v", pr)
	}
	if len(b.Suppliers) != 1 || b.Suppliers[0].Receipts < 2 || b.Goods != b.Suppliers[0].Goods {
		t.Fatalf("KC-S17 进货 by supplier %+v", b.Suppliers)
	}
}

// KC13: every kind of move the database takes has its column in 进销存 and
// its place in 理论 vs 实际, so none can drop out of either.
func TestStockMoveKindsReported(t *testing.T) {
	var def string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conname = 'stock_moves_kind_check'`).Scan(&def))
	kinds := regexp.MustCompile(`'([a-z_]+)'`).FindAllStringSubmatch(def, -1)
	if len(kinds) < 13 {
		t.Fatalf("the kinds of stock moves: %s", def)
	}
	for _, k := range append(kinds, []string{"", "opening"}) {
		if _, _, ok := app.StockMoveRole(k[1]); !ok {
			t.Errorf("KC13: stock move kind %q is in no report", k[1])
		}
	}
}
