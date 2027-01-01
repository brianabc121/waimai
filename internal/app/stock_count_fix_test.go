package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The four fixes of the counts brian chose on 2026-12-13
// (docs/INVENTORY_DESIGN.md 27.17).

// KC-S26 (two counts of the same tea, KC9): tea 1,000 g for 120.00
// (0.12 / g); 900 g on the shelf. 每天收档 and 每周全盘 are both being
// counted and both write 900 g against the book of 1,000 g: −100 g each.
// 每天收档 taken: −100 g × 0.12 = −12.00, the book 900 g, 108.00.
// 每周全盘 handed in after that: its tea line was counted first by 每天收档,
// so it waits for who checks it (交了就生效 or not) and, taken, leaves the
// book as it is: 900 g, 108.00 (before the fix: −12.00 again, 800 g,
// 96.00, 100 g short of the shelf). A third count written after 每天收档
// was taken finds 850 g: −50 g at 108.00 ÷ 900 = 0.12, −6.00: 850 g,
// 102.00. In all −18.00 for 150 g gone.
func TestStockSampleKCS26_TwoCounts(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	tea := s.ids["tea"]
	s.receive(t, "tea", 1000, 12000)
	no := false
	sheet := func(name string, auto bool) int64 {
		t.Helper()
		sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: name, Blind: &no, AutoPost: auto,
			ItemIDs: []int64{tea, s.ids["milk"]}}, sys)
		noErr(t, err)
		return sh.ID
	}
	start := func(sheet int64) *app.StockCount {
		t.Helper()
		c, err := a.StartCount(ctx, nil, s.branchID, sheet, s.staff)
		noErr(t, err)
		return c
	}
	write := func(c *app.StockCount, g int64) *app.StockCount {
		t.Helper()
		c, err := a.CountLine(ctx, nil, s.branchID, c.ID, tea, app.CountLineInput{Qty: ptr64(g * milli)}, s.staff)
		noErr(t, err)
		return c
	}
	daily, weekly := start(sheet("每天收档", false)), start(sheet("每周全盘", true))
	write(daily, 900)
	write(weekly, 900)
	_, err := a.SubmitCount(ctx, nil, s.branchID, daily.ID, s.staff)
	noErr(t, err)
	daily, err = a.PostCount(ctx, nil, s.branchID, daily.ID, s.staff)
	noErr(t, err)
	if l := countLine(t, daily, tea); val(l.Diff) != int64(-100*milli) || val(l.Amount) != int64(-1200) || l.Overtaken != "" {
		t.Fatalf("KC-S26 每天收档 taken: %+v", l)
	}
	if q, v := s.level(t, "tea"); q != 900*milli || v != 10800 {
		t.Fatalf("KC-S26 每天收档 taken: %d / %d, want 900 g / 108.00", q, v)
	}

	// 每周全盘: its tea was counted first by 每天收档; 交了就生效 waits
	weekly, err = a.SubmitCount(ctx, nil, s.branchID, weekly.ID, s.staff)
	noErr(t, err)
	l := countLine(t, weekly, tea)
	if weekly.Status != "submitted" || weekly.Overtaken != 1 || l.Overtaken != daily.No || l.Over || l.Diff != nil || l.Amount != nil ||
		val(weekly.Loss) != int64(0) {
		t.Fatalf("KC-S26 每周全盘 handed in: %s %d %+v loss %v", weekly.Status, weekly.Overtaken, l, val(weekly.Loss))
	}
	weekly, err = a.PostCount(ctx, nil, s.branchID, weekly.ID, s.staff)
	noErr(t, err)
	if l := countLine(t, weekly, tea); weekly.Status != "posted" || l.Diff != nil || l.Amount != nil ||
		l.Overtaken != daily.No || val(weekly.Loss) != int64(0) {
		t.Fatalf("KC-S26 每周全盘 taken: %+v, loss %v", l, val(weekly.Loss))
	}
	if q, v := s.level(t, "tea"); q != 900*milli || v != 10800 {
		t.Fatalf("KC-S26 每周全盘 taken twice: %d / %d, want 900 g / 108.00", q, v)
	}
	var moves int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE doc_id=$1`, weekly.ID).Scan(&moves))
	if moves != 0 {
		t.Fatalf("KC-S26 每周全盘 moved the book %d times", moves)
	}
	s.clean(t, "KC-S26 two counts")

	// written after 每天收档 was taken: its own difference
	third := start(sheet("再盘一次", true))
	write(third, 850)
	third, err = a.SubmitCount(ctx, nil, s.branchID, third.ID, s.staff)
	noErr(t, err)
	if l := countLine(t, third, tea); third.Status != "posted" || l.Overtaken != "" || val(l.Diff) != int64(-50*milli) ||
		val(l.Amount) != int64(-600) {
		t.Fatalf("KC-S26 the third count: %s %+v", third.Status, l)
	}
	if q, v := s.level(t, "tea"); q != 850*milli || v != 10200 {
		t.Fatalf("KC-S26 the third count: %d / %d, want 850 g / 102.00", q, v)
	}
	s.clean(t, "KC-S26 the third count")
}

// KC-S27 (a takeout order's bag, §5.4): 100 bags for 15.00 (0.15 each),
// every takeout order takes one; a cup of red tea takes 10 g of tea (1,000 g
// for 120.00). Three pickup orders not made yet: the books 97 bags (14.55)
// and 970 g (116.40), the shelves 100 bags and 1,000 g. Counted so, both
// differences are 0 (what the orders hold is added back: 3 bags, 30 g;
// before the fix the bags came 3 over, +0.45, and 3 short once packed).
// Made: no bag or tea is held; 97 and 970 g counted, 0 again.
func TestStockSampleKCS27_TakeoutBag(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	s.receive(t, "bag", 100, 1500, "tea", 1000, 12000)
	switchStock(t, s.branchID, true)
	_, err := a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5,
		TakeoutExtras: []app.StockPart{{StockItemID: s.ids["bag"], Qty: milli}}}, sys)
	noErr(t, err)
	red := s.recipeItem(t, "红茶", 3000, app.RecipeRow{StockItemID: s.ids["tea"], Qty: 10 * milli})
	var orders []*app.Order
	for range 3 {
		orders = append(orders, s.place(t, "pickup", []app.QuoteLineInput{{ItemID: red, Qty: 1}}))
	}
	if q, v := s.level(t, "bag"); q != 97*milli || v != 1455 {
		t.Fatalf("KC-S27 three orders: bags %d / %d", q, v)
	}
	no := false
	sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "袋子和茶叶", Blind: &no,
		ItemIDs: []int64{s.ids["bag"], s.ids["tea"]}}, sys)
	noErr(t, err)
	count := func(step string, bags, tea, wantPending int64) {
		t.Helper()
		c, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
		noErr(t, err)
		// not written yet: the book of now and what orders not made yet hold
		if l := countLine(t, c, s.ids["bag"]); val(l.Book) != bags*milli || val(l.Pending) != nilIfZero(wantPending*milli) {
			t.Fatalf("%s: the bags before they are counted: %v + %v", step, val(l.Book), val(l.Pending))
		}
		for _, x := range [][2]int64{{s.ids["bag"], 100}, {s.ids["tea"], 1000}} {
			c, err = a.CountLine(ctx, nil, s.branchID, c.ID, x[0], app.CountLineInput{Qty: ptr64(x[1] * milli)}, s.staff)
			noErr(t, err)
		}
		c, err = a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff)
		noErr(t, err)
		b, tl := countLine(t, c, s.ids["bag"]), countLine(t, c, s.ids["tea"])
		if val(b.Book) != bags*milli || val(b.Pending) != wantPending*milli || val(b.Diff) != int64(0) ||
			val(tl.Book) != tea*milli || val(tl.Diff) != int64(0) {
			t.Fatalf("%s: bags %v + %v → %v, tea %v + %v → %v", step, val(b.Book), val(b.Pending), val(b.Diff),
				val(tl.Book), val(tl.Pending), val(tl.Diff))
		}
		c, err = a.PostCount(ctx, nil, s.branchID, c.ID, s.staff)
		noErr(t, err)
		if val(c.Loss) != int64(0) || val(c.Gain) != int64(0) {
			t.Fatalf("%s: taken %v / %v", step, val(c.Loss), val(c.Gain))
		}
		s.clean(t, step)
	}
	count("KC-S27 three not made", 97, 970, 3)
	if q, v := s.level(t, "bag"); q != 97*milli || v != 1455 {
		t.Fatalf("KC-S27 counted: bags %d / %d, want 97 / 14.55", q, v)
	}
	for _, o := range orders {
		_, err := a.DB.Exec(ctx, `UPDATE order_items SET prep_status='ready' WHERE order_id=$1`, o.ID)
		noErr(t, err)
		checked(t, "KC-S27 made", o.ID)
	}
	// made and packed: 97 bags on the shelf
	c, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
	noErr(t, err)
	c, err = a.CountLine(ctx, nil, s.branchID, c.ID, s.ids["bag"], app.CountLineInput{Qty: ptr64(97 * milli)}, s.staff)
	noErr(t, err)
	if l := countLine(t, c, s.ids["bag"]); val(l.Pending) != int64(0) || val(l.Diff) != int64(0) {
		t.Fatalf("KC-S27 made: the bags %v → %v", val(l.Pending), val(l.Diff))
	}
	_, err = a.VoidCount(ctx, nil, s.branchID, c.ID, s.staff)
	noErr(t, err)
}

func nilIfZero(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// A count asked again (复盘) a day after it was begun is not dropped with
// what was counted: a count is dropped a day after it was last touched.
func TestStockCountRecountLate(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	s.receive(t, "tea", 1000, 12000, "milk", 1000, 9500)
	sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "两样", ItemIDs: []int64{s.ids["tea"], s.ids["milk"]}}, sys)
	noErr(t, err)
	status := func(id int64) string {
		t.Helper()
		_, err := a.StockCounts(ctx, nil, s.branchID) // drops what is stale
		noErr(t, err)
		var st string
		noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM stock_docs WHERE id=$1`, id).Scan(&st))
		return st
	}
	back := func(id int64, sql string) {
		t.Helper()
		_, err := a.DB.Exec(ctx, sql, id)
		noErr(t, err)
	}
	c, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
	noErr(t, err)
	for _, id := range []int64{s.ids["tea"], s.ids["milk"]} {
		_, err = a.CountLine(ctx, nil, s.branchID, c.ID, id, app.CountLineInput{Qty: ptr64(1000 * milli)}, s.staff)
		noErr(t, err)
	}
	_, err = a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff)
	noErr(t, err)
	// begun, counted and handed in 25 hours ago; asked again now
	back(c.ID, `UPDATE stock_docs SET created_at = created_at - interval '25 hours', submitted_at = submitted_at - interval '25 hours' WHERE id=$1`)
	back(c.ID, `UPDATE stock_count_lines SET counted_at = counted_at - interval '25 hours' WHERE doc_id=$1`)
	_, err = a.RecountCount(ctx, nil, s.branchID, c.ID, []int64{s.ids["tea"]}, nil, s.staff)
	noErr(t, err)
	if st := status(c.ID); st != "counting" {
		t.Fatalf("a count asked again a day late was dropped: %s", st)
	}
	var milk *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT qty FROM stock_count_lines WHERE doc_id=$1 AND stock_item_id=$2`, c.ID, s.ids["milk"]).Scan(&milk))
	if val(milk) != int64(1000*milli) {
		t.Fatalf("what was counted went: %v", val(milk))
	}
	// asked again, then nobody touched it for a day: dropped
	back(c.ID, `UPDATE stock_docs SET recount_at = recount_at - interval '25 hours' WHERE id=$1`)
	if st := status(c.ID); st != "voided" {
		t.Fatalf("a count asked again and left for a day: %s", st)
	}

	// begun a day ago, a line written an hour ago: kept; untouched: dropped
	c2, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
	noErr(t, err)
	_, err = a.CountLine(ctx, nil, s.branchID, c2.ID, s.ids["tea"], app.CountLineInput{Qty: ptr64(1000 * milli)}, s.staff)
	noErr(t, err)
	back(c2.ID, `UPDATE stock_docs SET created_at = created_at - interval '25 hours' WHERE id=$1`)
	back(c2.ID, `UPDATE stock_count_lines SET counted_at = counted_at - interval '1 hour' WHERE doc_id=$1`)
	if st := status(c2.ID); st != "counting" {
		t.Fatalf("a count being counted was dropped: %s", st)
	}
	back(c2.ID, `UPDATE stock_count_lines SET counted_at = counted_at - interval '24 hours' WHERE doc_id=$1`)
	if st := status(c2.ID); st != "voided" {
		t.Fatalf("a count nobody touched for a day: %s", st)
	}
}

// A blind count being counted: who may count it does not see how much is
// left of its stock items in 查库存, the overview, an item or its batches;
// who checks counts (in the back office) does. Handed in, it shows again.
func TestStockCountBlindHides(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	s.receive(t, "tea", 1000, 12000, "milk", 1000, 9500)
	name := uniq("w")
	wid, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "阿明", Role: "rider"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET stock_acts='{view,count}' WHERE user_id=$1 AND branch_id=$2`, wid, s.branchID)
	noErr(t, err)
	_, worker, err := a.LoginTo(ctx, name, "password1", app.EntryWork)
	noErr(t, err)
	_, owner, err := a.LoginTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	wa := app.Actor{Type: "staff", ID: worker.ID}
	shown := func(u *app.User, id int64) bool {
		t.Helper()
		ov, err := a.StockOverview(ctx, u, s.branchID)
		noErr(t, err)
		for _, x := range ov.Items {
			if x.ID == id {
				if (x.Level == nil) != x.Counting {
					t.Fatalf("%s: level %v, counting %v", x.Name, x.Level, x.Counting)
				}
				one, err := a.StockItemOne(ctx, u, s.branchID, id)
				noErr(t, err)
				bs, err := a.StockItemBatches(ctx, u, s.branchID, id)
				noErr(t, err)
				if (one.Level != nil) != (x.Level != nil) || one.Counting != x.Counting || x.Counting && len(bs) != 0 {
					t.Fatalf("%s: the item %v / %v, %d batches", x.Name, one.Level, one.Counting, len(bs))
				}
				return x.Level != nil
			}
		}
		t.Fatalf("no stock item %d", id)
		return false
	}
	yes, no := true, false
	blind, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "盲盘茶叶", Blind: &yes, ItemIDs: []int64{s.ids["tea"]}}, sys)
	noErr(t, err)
	open, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "明盘牛奶", Blind: &no, ItemIDs: []int64{s.ids["milk"]}}, sys)
	noErr(t, err)
	c, err := a.StartCount(ctx, worker, s.branchID, blind.ID, wa)
	noErr(t, err)
	_, err = a.StartCount(ctx, worker, s.branchID, open.ID, wa)
	noErr(t, err)
	if shown(worker, s.ids["tea"]) || !shown(worker, s.ids["milk"]) || !shown(owner, s.ids["tea"]) {
		t.Fatal("a blind count's tea shows to who counts it, or the milk or the owner's view is hidden")
	}
	_, err = a.CountLine(ctx, worker, s.branchID, c.ID, s.ids["tea"], app.CountLineInput{Qty: ptr64(1000 * milli)}, wa)
	noErr(t, err)
	_, err = a.SubmitCount(ctx, worker, s.branchID, c.ID, wa)
	noErr(t, err)
	if !shown(worker, s.ids["tea"]) {
		t.Fatal("handed in, the tea still does not show")
	}
}
