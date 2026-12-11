package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// countLine is a line of a count by its stock item.
func countLine(t *testing.T, c *app.StockCount, id int64) app.StockCountLine {
	t.Helper()
	for _, l := range c.Lines {
		if l.StockItemID == id {
			return l
		}
	}
	t.Fatalf("no line of stock item %d in %s", id, c.No)
	return app.StockCountLine{}
}

func ptr64(v int64) *int64 { return &v }

func val(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

// KC-S5 (the count; the report of 理论 vs 实际 comes with the reports):
// chicken legs 20 at 18.00 and 30 at 19.00: 50, 930.00 (18.60 each). 36
// sold and made, 2 sold not made yet: 12, 223.20. Counted 11 while the 2 are
// still in the fridge: it should be 12 + 2 = 14, short 3 (−21.4%, over the
// 10% line). Tea 1,000 g for 120.00, 300 g sold: 700 g, 84.00; counted
// 750 g: +50 g worth 6.00 (7.1%). Milk 1,000 ml for 95.00 and 1,000 ml for
// 98.00, 333 ml sold for 32.13 (333 × 19,300 ÷ 2,000 = 3,213.45): 1,667 ml,
// 160.87; counted 1,520 ml: −147 ml (8.8%). Lids 10 for 5.00, 20 sold: −10,
// −5.00; counted 20: +30 (over). Two more legs sold after the count was
// written: 10, 186.00. Taken: legs −3 at 18.60 = −55.80 (7, 130.20); tea
// +50 at 84.00 ÷ 700 = 6.00 (750 g, 90.00); milk −147 at 160.87 ÷ 1,667 =
// 14.19 (14.1859…; 1,520 ml, 146.68); lids +30 at the last price 0.50 =
// 15.00 (20, 10.00, nothing to make good). Loss −69.99, gain 21.00.
func TestStockSampleKCS5_Count(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	leg, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "raw", Name: "t-鸡腿", Unit: "pc"}, sys)
	noErr(t, err)
	s.ids["leg"] = leg
	s.receive(t, "leg", 20, 36000)
	s.receive(t, "leg", 30, 57000)
	s.receive(t, "tea", 1000, 12000)
	s.receive(t, "milk", 1000, 9500, "milk", 1000, 9800)
	s.receive(t, "lid", 10, 500)
	rice := s.recipeItem(t, "鸡腿饭", 15000, app.RecipeRow{StockItemID: leg, Qty: milli})
	tea := s.recipeItem(t, "红茶", 3000, app.RecipeRow{StockItemID: s.ids["tea"], Qty: 100 * milli})
	milk := s.recipeItem(t, "鲜奶", 6000, app.RecipeRow{StockItemID: s.ids["milk"], Qty: 111 * milli})
	lid := s.recipeItem(t, "杯盖", 100, app.RecipeRow{StockItemID: s.ids["lid"], Qty: milli})
	made := func(o *app.Order) {
		_, err := a.DB.Exec(ctx, `UPDATE order_items SET prep_status='ready' WHERE order_id=$1`, o.ID)
		noErr(t, err)
	}
	made(s.place(t, "pickup", []app.QuoteLineInput{{ItemID: rice, Qty: 36}, {ItemID: tea, Qty: 3}, {ItemID: milk, Qty: 3},
		{ItemID: lid, Qty: 20}}))
	waiting := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: rice, Qty: 2}})
	checked(t, "KC-S5 two not made", waiting.ID)
	for _, x := range []struct {
		key      string
		qty, amt int64
	}{{"leg", 12, 22320}, {"tea", 700, 8400}, {"milk", 1667, 16087}, {"lid", -10, -500}} {
		if q, v := s.level(t, x.key); q != x.qty*milli || v != x.amt {
			t.Fatalf("KC-S5 before the count, %s: %d / %d, want %d / %d", x.key, q, v, x.qty*milli, x.amt)
		}
	}
	s.clean(t, "KC-S5 sold")

	yes := true
	sheet, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "收档：贵的几样", Blind: &yes, AutoPost: true,
		ItemIDs: []int64{leg, s.ids["tea"], s.ids["milk"], s.ids["lid"]}}, sys)
	noErr(t, err)
	if sheet.Items != 4 || !sheet.Blind {
		t.Fatalf("the sheet %+v", sheet)
	}
	c, err := a.StartCount(ctx, nil, s.branchID, sheet.ID, s.staff)
	noErr(t, err)
	again, err := a.StartCount(ctx, nil, s.branchID, sheet.ID, s.staff)
	noErr(t, err)
	if again.ID != c.ID || c.Status != "counting" || len(c.Lines) != 4 || c.No[:3] != "PD-" {
		t.Fatalf("KC-S5 the count %+v / %d", c.StockCountBrief, again.ID)
	}
	count := func(id, qty int64) *app.StockCount {
		t.Helper()
		c, err := a.CountLine(ctx, nil, s.branchID, c.ID, id, app.CountLineInput{Qty: ptr64(qty * milli)}, s.staff)
		noErr(t, err)
		return c
	}
	count(leg, 11)
	count(s.ids["tea"], 750)
	count(s.ids["milk"], 1520)
	c = count(s.ids["lid"], 20)
	// blind: nobody sees the book while it is counted
	if l := countLine(t, c, leg); c.SeeBook || l.Book != nil || l.Diff != nil || *l.Qty != 11*milli {
		t.Fatalf("KC-S5 a blind count shows the book: %+v", l)
	}
	_, err = a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff)
	noErr(t, err)
	// who checks counts hears of it; later the one asked again does
	pushes := func(id int64, key string, to *int64) (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='push' AND payload->'message'->>'title_key'=$1
			AND payload->'message'->>'tag'=$2 AND ($3::bigint IS NULL OR (payload->>'user_id')::bigint = $3)`,
			key, fmt.Sprintf("stock-count-%d", id), to).Scan(&n))
		return n
	}
	if pushes(c.ID, "sys.push.kc.count", nil) == 0 {
		t.Fatal("KC-S5 handed in: nobody heard of it")
	}
	// two more sold after the count was written: no difference
	more := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: rice, Qty: 2}})
	made(more)
	c, err = a.StockCountOne(ctx, nil, s.branchID, c.ID)
	noErr(t, err)
	want := map[int64][5]any{ // book, pending, diff, ‰, amount
		leg:           {int64(12 * milli), int64(2 * milli), int64(-3 * milli), int64(-214), int64(-5580)},
		s.ids["tea"]:  {int64(700 * milli), int64(0), int64(50 * milli), int64(71), int64(600)},
		s.ids["milk"]: {int64(1667 * milli), int64(0), int64(-147 * milli), int64(-88), int64(-1419)},
		s.ids["lid"]:  {int64(-10 * milli), int64(0), int64(30 * milli), int64(3000), int64(1500)},
	}
	for id, w := range want {
		l := countLine(t, c, id)
		if got := [5]any{val(l.Book), val(l.Pending), val(l.Diff), val(l.Pct), val(l.Amount)}; got != w {
			t.Fatalf("KC-S5 %s handed in: %v, want %v", l.Name, got, w)
		}
	}
	// over the line (10% or 500.00): the legs and the lids; it waits
	if c.Status != "submitted" || c.Over != 2 || !countLine(t, c, leg).Over || !countLine(t, c, s.ids["lid"]).Over ||
		countLine(t, c, s.ids["milk"]).Over {
		t.Fatalf("KC-S5 waits with 2 lines over: %s %d", c.Status, c.Over)
	}
	if _, err := a.StartCount(ctx, nil, s.branchID, sheet.ID, s.staff); codeOf(err) != "COUNT_WAITING" {
		t.Fatalf("a sheet with a count waiting began another: %v", err)
	}

	// the lids counted again (复盘), blind, by someone else: 20 again
	c, err = a.RecountCount(ctx, nil, s.branchID, c.ID, []int64{s.ids["lid"]}, &s.rider1, s.staff)
	noErr(t, err)
	if l := countLine(t, c, s.ids["lid"]); c.Status != "counting" || !c.Recounting || l.Qty != nil || !l.Recount || c.SeeBook {
		t.Fatalf("KC-S5 the recount %+v", l)
	}
	if pushes(c.ID, "sys.push.kc.recount", &s.rider1) != 1 {
		t.Fatal("KC-S5 the one asked to count again did not hear of it")
	}
	if _, err := a.CountLine(ctx, nil, s.branchID, c.ID, leg, app.CountLineInput{Qty: ptr64(12 * milli)}, s.staff); codeOf(err) != "COUNT_CLOSED" {
		t.Fatalf("a line not asked again was counted again: %v", err)
	}
	if _, err := a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff); codeOf(err) != "COUNT_UNFINISHED" {
		t.Fatalf("handed in before the recount: %v", err)
	}
	count(s.ids["lid"], 20)
	c, err = a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff)
	noErr(t, err)
	if l := countLine(t, c, s.ids["lid"]); c.Status != "submitted" || val(l.FirstQty) != int64(20*milli) || val(l.Diff) != int64(30*milli) {
		t.Fatalf("KC-S5 recounted %s %+v", c.Status, l)
	}
	checked(t, "KC-S5 sold after the count", more.ID)

	c, err = a.PostCount(ctx, nil, s.branchID, c.ID, s.staff)
	noErr(t, err)
	if c.Status != "posted" || val(c.Loss) != int64(-6999) || val(c.Gain) != int64(2100) {
		t.Fatalf("KC-S5 taken: %s loss %v gain %v", c.Status, val(c.Loss), val(c.Gain))
	}
	for _, x := range []struct {
		key      string
		qty, amt int64
	}{{"leg", 7, 13020}, {"tea", 750, 9000}, {"milk", 1520, 14668}, {"lid", 20, 1000}} {
		if q, v := s.level(t, x.key); q != x.qty*milli || v != x.amt {
			t.Fatalf("KC-S5 taken, %s: %d / %d, want %d / %d", x.key, q, v, x.qty*milli, x.amt)
		}
	}
	var adj int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE doc_id=$1 AND kind='cost_adjust'`, c.ID).Scan(&adj))
	if adj != 0 {
		t.Fatalf("KC-S5 the lids had nothing to make good: %d", adj)
	}
	if _, err := a.PostCount(ctx, nil, s.branchID, c.ID, s.staff); codeOf(err) != "COUNT_NOT_WAITING" {
		t.Fatalf("a count taken twice: %v", err)
	}
	s.clean(t, "KC-S5 taken")
	made(waiting)
	checked(t, "KC-S5 the two made", waiting.ID)
	s.clean(t, "KC-S5 the two made")

	// a sheet with nothing over the line takes itself when handed in
	tsheet, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "茶叶", Blind: &yes, AutoPost: true,
		ItemIDs: []int64{s.ids["tea"]}}, sys)
	noErr(t, err)
	tc, err := a.StartCount(ctx, nil, s.branchID, tsheet.ID, s.staff)
	noErr(t, err)
	_, err = a.CountLine(ctx, nil, s.branchID, tc.ID, s.ids["tea"], app.CountLineInput{Qty: ptr64(740 * milli)}, s.staff)
	noErr(t, err)
	tc, err = a.SubmitCount(ctx, nil, s.branchID, tc.ID, s.staff)
	noErr(t, err)
	// −10 g at 90.00 ÷ 750 = 1.20 (1.3%)
	if tc.Status != "posted" || val(tc.Loss) != int64(-120) || pushes(tc.ID, "sys.push.kc.count", nil) != 0 {
		t.Fatalf("交了就生效: %s %v", tc.Status, val(tc.Loss))
	}
	s.clean(t, "KC-S5 交了就生效")

	// a count left a day is dropped
	stale, err := a.StartCount(ctx, nil, s.branchID, tsheet.ID, s.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE stock_docs SET created_at = now() - interval '25 hours' WHERE id=$1`, stale.ID)
	noErr(t, err)
	list, err := a.StockCounts(ctx, nil, s.branchID)
	noErr(t, err)
	for _, b := range list {
		if b.ID == stale.ID && b.Status != "voided" {
			t.Fatalf("a count of yesterday is still open: %s", b.Status)
		}
	}

	// ABC by what went out in 30 days: legs 744.00 of 822.13 are A; tea
	// (starting at 90.5%) and milk (94.9%) B; lids (98.8%) and the rest C
	abc, err := a.StockABC(ctx, nil, s.branchID)
	noErr(t, err)
	class := map[int64]string{}
	for _, r := range abc {
		class[r.StockItemID] = r.Class
	}
	if class[leg] != "A" || class[s.ids["tea"]] != "B" || class[s.ids["milk"]] != "B" || class[s.ids["lid"]] != "C" || class[s.ids["rice"]] != "C" {
		t.Fatalf("ABC %v", class)
	}
}
