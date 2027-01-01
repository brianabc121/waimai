package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Inventory, first batch (docs/INVENTORY_DESIGN.md, docs/PRICING_CHECK.md
// §2.2g and the samples KC-S1 to KC-S4, KC-S10). Quantities are in
// thousandths of a base unit, amounts in cents; the numbers below were
// worked by hand.

const milli = 1000

type stockStore struct {
	*store
	ids map[string]int64
}

// stocked opens inventory in a test store and adds the stock items of a
// milk tea shop.
func stocked(t *testing.T) *stockStore {
	t.Helper()
	s := &stockStore{store: newStore(t, false), ids: map[string]int64{}}
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	switchStock(t, s.branchID, true)
	_, err := a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5}, sys)
	noErr(t, err)
	mk := func(key, class, unit string, parts []app.StockPart, batch int64) {
		id, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: class, Name: "t-" + key, Unit: unit,
			Parts: parts, BatchQty: batch}, sys)
		noErr(t, err)
		s.ids[key] = id
	}
	for _, x := range [][3]string{{"tea", "raw", "g"}, {"milk", "raw", "ml"}, {"syrup", "raw", "ml"}, {"rawPearl", "raw", "g"},
		{"sugar", "raw", "g"}, {"cupM", "pack", "pc"}, {"cupL", "pack", "pc"}, {"lid", "pack", "pc"}, {"straw", "pack", "pc"},
		{"bag", "pack", "pc"}, {"rice", "raw", "g"}} {
		mk(x[0], x[1], x[2], nil, 0)
	}
	mk("pearl", "semi", "g", []app.StockPart{{StockItemID: s.ids["rawPearl"], Qty: 900 * milli},
		{StockItemID: s.ids["sugar"], Qty: 120 * milli}}, 2000*milli)
	return s
}

// receive takes goods in: name, base units, what the line cost.
func (s *stockStore) receive(t *testing.T, lines ...any) *app.StockDoc {
	t.Helper()
	in := app.ReceiptInput{SupplierName: "t"}
	for i := 0; i < len(lines); i += 3 {
		amt := int64(lines[i+2].(int))
		in.Lines = append(in.Lines, app.ReceiptLineInput{StockItemID: s.ids[lines[i].(string)],
			UnitQty: int64(lines[i+1].(int)) * milli, Amount: &amt})
	}
	d, err := testApp.PostReceipt(context.Background(), nil, s.branchID, in, uniq("r"), app.Actor{Type: "system"})
	noErr(t, err)
	return d
}

// level is the book of a stock item: quantity and amount.
func (s *stockStore) level(t *testing.T, key string) (int64, int64) {
	t.Helper()
	var q, amt int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(qty), 0), COALESCE(sum(amount), 0) FROM stock_moves
		WHERE branch_id=$1 AND stock_item_id=$2`, s.branchID, s.ids[key]).Scan(&q, &amt))
	var lq, la int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT qty, amount FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`,
		s.branchID, s.ids[key]).Scan(&lq, &la))
	if lq != q || la != amt {
		t.Fatalf("%s: the level %d / %d is not the sum of its moves %d / %d", key, lq, la, q, amt)
	}
	return q, amt
}

// moves sums an order line's moves of a kind: by stock item key, quantity
// and amount.
func (s *stockStore) moves(t *testing.T, lineID int64, kind string) map[string][2]int64 {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT stock_item_id, sum(qty), sum(amount) FROM stock_moves
		WHERE order_item_id=$1 AND kind=$2 GROUP BY stock_item_id`, lineID, kind)
	noErr(t, err)
	defer rows.Close()
	key := map[int64]string{}
	for k, id := range s.ids {
		key[id] = k
	}
	out := map[string][2]int64{}
	for rows.Next() {
		var id, q, amt int64
		noErr(t, rows.Scan(&id, &q, &amt))
		out[key[id]] = [2]int64{q, amt}
	}
	return out
}

func sumAmt(m map[string][2]int64) int64 {
	var n int64
	for _, v := range m {
		n += v[1]
	}
	return n
}

func (s *stockStore) clean(t *testing.T, step string) {
	t.Helper()
	bad, err := testApp.CheckStock(context.Background(), s.branchID)
	noErr(t, err)
	if len(bad) > 0 {
		t.Fatalf("%s: the stock check\n  %v", step, bad)
	}
}

// setStop turns 卖完就停 on or off for a stock item in the test store.
func (s *stockStore) setStop(t *testing.T, key, class, unit string, stop bool) {
	t.Helper()
	_, err := testApp.SaveStockItem(context.Background(), s.branchID, s.ids[key], app.StockItemInput{Class: class, Name: "t-" + key,
		Unit: unit, Stop: &stop}, app.Actor{Type: "system"})
	noErr(t, err)
}

// milkTea is 鲜奶茶: 中杯 100.00, 大杯 +20.00; 加珍珠 +15.00 (more than
// one allowed); sweetness 少糖 / 无糖; and its recipe (KC-S1).
type milkTeaItem struct {
	id int64
	// the template choices (the recipe's specs) and the menu's options
	specM, specL, tplPearl, less int64
	medium, large, pearl         int64
}

func (s *stockStore) milkTea(t *testing.T, bag bool) milkTeaItem {
	t.Helper()
	ctx, a := context.Background(), testApp
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	size, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "杯型", Title: "杯型",
		Priced: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "中杯"}, {Name: "大杯", Price: 2000}}})
	noErr(t, err)
	top, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeAddon, Name: "加料", Title: "加料",
		Priced: true, AllowQty: true, Items: []app.OptionItemInput{{Name: "加珍珠", Price: 1500}}})
	noErr(t, err)
	sweet, err := a.SaveOptionTemplate(ctx, s.branchID, 0, flavor("甜度", false, "少糖", "无糖"))
	noErr(t, err)
	order := []int64{size, sweet, top}
	id, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "鲜奶茶", Price: 10000, Published: true,
		PickupAvailable: true, DeliveryAvailable: true, NeedsPrep: true, TemplateIDs: &order})
	noErr(t, err)
	sizes, tops, sweets := tplItems(t, s.branchID, size), tplItems(t, s.branchID, top), tplItems(t, s.branchID, sweet)
	m := milkTeaItem{id: id, specM: sizes["中杯"], specL: sizes["大杯"], tplPearl: tops["加珍珠"], less: sweets["少糖"]}
	row := func(key string, spec *int64, qty int64) app.RecipeRow {
		return app.RecipeRow{StockItemID: s.ids[key], SpecID: spec, Qty: qty * milli}
	}
	lines := []app.RecipeRow{
		row("tea", &m.specM, 8), row("tea", &m.specL, 10), row("milk", &m.specM, 80), row("milk", &m.specL, 120),
		row("syrup", &m.specM, 20), row("syrup", &m.specL, 30), row("cupM", &m.specM, 1), row("cupL", &m.specL, 1),
		row("lid", nil, 1), row("straw", nil, 1)}
	if bag {
		lines = append(lines, app.RecipeRow{StockItemID: s.ids["bag"], Qty: milli, Only: "takeout"})
	}
	sys := app.Actor{Type: "system"}
	noErr(t, a.SaveItemStock(ctx, s.branchID, id, app.ItemStockInput{Mode: "recipe", Lines: lines}, sys))
	noErr(t, a.SaveTemplateStock(ctx, s.branchID, sweet, []app.TemplateStockChoice{
		{ID: sweets["少糖"], Lines: []app.OptionStockRow{{StockItemID: s.ids["syrup"], Mode: "adjust", Pct: -50}}},
		{ID: sweets["无糖"], Lines: []app.OptionStockRow{{StockItemID: s.ids["syrup"], Mode: "adjust", Pct: -100}}}}))
	noErr(t, a.SaveTemplateStock(ctx, s.branchID, top, []app.TemplateStockChoice{
		{ID: tops["加珍珠"], Lines: []app.OptionStockRow{{StockItemID: s.ids["pearl"], Mode: "add", Qty: 40 * milli}}}}))
	for _, g := range findItem(mustStorefront(t, s.slug), id).Groups {
		for _, o := range g.Options {
			switch o.Name {
			case "中杯":
				m.medium = o.ID
			case "大杯":
				m.large = o.ID
			case "加珍珠":
				m.pearl = o.ID
			}
		}
	}
	if m.medium == 0 || m.large == 0 || m.pearl == 0 {
		t.Fatalf("the menu's options %+v", m)
	}
	return m
}

// the averages of KC-S1, all in whole cents: 0.80 / g tea, 0.095 / ml milk,
// 0.06 / ml syrup, 3.20 a large cup, 2.80 a medium, 0.90 a lid, 0.30 a
// straw, 0.12 / g raw pearls, 0.10 / g sugar, 0.15 a bag
func (s *stockStore) receiveKCS1(t *testing.T) {
	s.receive(t, "tea", 1000, 80000, "milk", 10000, 95000, "syrup", 1000, 6000, "cupL", 100, 32000, "cupM", 100, 28000,
		"lid", 100, 9000, "straw", 100, 3000, "rawPearl", 1000, 12000, "sugar", 1000, 10000, "bag", 100, 1500)
}

// KC-S1: a 大杯 · 加珍珠 · 少糖 and a 中杯 (docs/PRICING_CHECK.md §4):
//
//	大杯: tea 10 g 8.00 + milk 120 ml 11.40 + syrup 30 ml × 50% = 15 ml 0.90 + cup 3.20 + lid 0.90 + straw 0.30
//	      + 40 g cooked pearls = 18 g raw pearls 2.16 + 2.4 g sugar 0.24 (900 g + 120 g a 2,000 g batch) = 27.10
//	中杯: tea 8 g 6.40 + milk 80 ml 7.60 + syrup 20 ml 1.20 + cup 2.80 + lid 0.90 + straw 0.30 = 19.20
//
// The order is 135.00 + 100.00 = 235.00, "200 off 20": 215.00, priced by
// the engine; stock does not touch it (KC1). For pickup each cup also takes
// the bag written "外卖才扣": 0.15.
func TestStockSampleKCS1_RecipeSale(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	s.settings(t, func(in *app.SettingsInput) { in.TaxRateBP, in.ServiceChargeBP, in.PackagingFee = 0, 0, 0 })
	s.promo(t, app.PromotionInput{Kind: "amount_off", Threshold: 20000, Value: 2000, AppliesDelivery: true, AppliesPickup: true})
	tea := s.milkTea(t, true)
	s.receiveKCS1(t)
	s.clean(t, "the receipt")

	o := s.place(t, "pickup", []app.QuoteLineInput{
		{ItemID: tea.id, Qty: 1, OptionIDs: []int64{tea.large, tea.pearl}, NoteTagIDs: []int64{tea.less}},
		{ItemID: tea.id, Qty: 1, OptionIDs: []int64{tea.medium}}})
	if o.Totals.Subtotal != 23500 || o.Totals.Discount != 2000 || o.Totals.Total != 21500 {
		t.Fatalf("KC-S1 the order's money %+v", o.Totals)
	}
	checked(t, "KC-S1 placed", o.ID)
	bigLine, midLine := o.Items[0], o.Items[1]
	if bigLine.UnitPrice != 13500 {
		bigLine, midLine = midLine, bigLine
	}
	big, mid := s.moves(t, bigLine.ID, "sale"), s.moves(t, midLine.ID, "sale")
	if sumAmt(big) != -(2710+15) || sumAmt(mid) != -(1920+15) {
		t.Fatalf("KC-S1 the lines took %d and %d, want 27.10 and 19.20 and a bag each: %v / %v", -sumAmt(big), -sumAmt(mid), big, mid)
	}
	want := map[string][2]int64{"tea": {-10 * milli, -800}, "milk": {-120 * milli, -1140}, "syrup": {-15 * milli, -90},
		"cupL": {-milli, -320}, "lid": {-milli, -90}, "straw": {-milli, -30}, "rawPearl": {-18 * milli, -216},
		"sugar": {-2400, -24}, "bag": {-milli, -15}}
	if len(big) != len(want) {
		t.Fatalf("KC-S1 大杯 took %v", big)
	}
	for k, v := range want {
		if big[k] != v {
			t.Fatalf("KC-S1 大杯 %s took %v, want %v", k, big[k], v)
		}
	}
	if mid["syrup"] != [2]int64{-20 * milli, -120} || mid["cupM"] != [2]int64{-milli, -280} || len(mid) != 7 {
		t.Fatalf("KC-S1 中杯 took %v", mid)
	}
	if q, amt := s.level(t, "milk"); q != 9800*milli || amt != 95000-1140-760 {
		t.Fatalf("milk left %d / %d", q, amt)
	}
	s.clean(t, "KC-S1 sold")

	// the 用料 tab: what a portion costs per size (no bag: priced for the table)
	tab, err := a.ItemStockTab(ctx, nil, s.branchID, tea.id)
	noErr(t, err)
	if tab.Cost[jsonKey(tea.specL)] != 2560 || tab.Cost[jsonKey(tea.specM)] != 1920 {
		t.Fatalf("配方页 大杯 25.60 中杯 19.20: %v", tab.Cost)
	}
	for _, c := range tab.Choices {
		if c.ID == tea.tplPearl && (c.Cost == nil || *c.Cost != 240) {
			t.Fatalf("加珍珠 2.40: %+v", c)
		}
	}

	// rejecting gives everything back at what it was taken at: net nothing (KC6)
	_, err = a.Reject(ctx, o.ID, 0, "x", s.staff)
	noErr(t, err)
	checked(t, "KC-S1 rejected", o.ID)
	if q, amt := s.level(t, "milk"); q != 10000*milli || amt != 95000 {
		t.Fatalf("milk after the rejection %d / %d", q, amt)
	}
	var held int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT stock_item_id FROM stock_moves WHERE order_id=$1
		GROUP BY stock_item_id HAVING sum(qty) <> 0 OR sum(amount) <> 0) x`, o.ID).Scan(&held))
	if held != 0 {
		t.Fatalf("a rejected order still holds %d stock items", held)
	}
	s.clean(t, "KC-S1 rejected")
}

func jsonKey(id int64) string { return fmt.Sprint(id) }

// 卖完就停 on a raw material: how many can still be made, per cup size;
// the customer sees 仅剩 N 份 only at 5 or fewer; an order for more than
// there is is refused and takes nothing (KC8); the item sells out by
// itself and comes back with a receipt; a topping whose material ran out
// is sold out on its own while the tea still sells.
func TestStockStopAndLeft(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	tea := s.milkTea(t, false)
	s.receive(t, "tea", 1000, 80000, "milk", 1000, 9500, "syrup", 1000, 6000, "cupL", 100, 32000, "cupM", 100, 28000,
		"lid", 100, 9000, "straw", 100, 3000, "rawPearl", 30, 360, "sugar", 1000, 10000)
	if it := findItem(mustStorefront(t, s.slug), tea.id); it.Left != nil || it.AutoOut {
		t.Fatalf("nothing stops it yet: %+v", it)
	}
	s.setStop(t, "milk", "raw", "ml", true)
	// 1,000 ml: 12 中杯 (80 ml) or 8 大杯 (120 ml); the item shows the most
	if l := adminLeft(t, s.branchID, tea.id); l == nil || *l != 12 {
		t.Fatalf("还能做 %v, want 12", l)
	}
	if it := findItem(mustStorefront(t, s.slug), tea.id); it.Left != nil {
		t.Fatalf("the customer sees 仅剩 only at 5 or fewer: %v", *it.Left)
	}
	tab, err := a.ItemStockTab(ctx, nil, s.branchID, tea.id)
	noErr(t, err)
	if tab.Left[jsonKey(tea.specM)] != 12 || tab.Left[jsonKey(tea.specL)] != 8 {
		t.Fatalf("还能做 per size %v", tab.Left)
	}

	// 9 大杯 need 1,080 ml: refused when placed, nothing taken
	err = s.tryPlace(t, []app.QuoteLineInput{{ItemID: tea.id, Qty: 9, OptionIDs: []int64{tea.large}}})
	wantCode(t, err, "ITEM_UNAVAILABLE")
	if q, _ := s.level(t, "milk"); q != 1000*milli {
		t.Fatalf("a refused order took milk: %d", q)
	}
	// 7 大杯 take 840 ml: 160 ml is 2 中杯, and the customer sees 仅剩 2
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea.id, Qty: 7, OptionIDs: []int64{tea.large}}})
	checked(t, "seven large cups", o.ID)
	if it := findItem(mustStorefront(t, s.slug), tea.id); it.Left == nil || *it.Left != 2 || it.AutoOut {
		t.Fatalf("仅剩 2: %+v", it)
	}
	// three is more than there is, even at the quote
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{
		{ItemID: tea.id, Qty: 3, OptionIDs: []int64{tea.medium}}}}, "")
	wantCode(t, err, "ITEM_UNAVAILABLE")
	o2 := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea.id, Qty: 2, OptionIDs: []int64{tea.medium}}})
	checked(t, "two medium cups", o2.ID)
	// customers see it sold out, the store sees why
	if it := findItem(mustStorefront(t, s.slug), tea.id); !it.SoldOut || it.OutWhy != "" || it.Left != nil {
		t.Fatalf("sold out for customers: %+v", it)
	}
	if it := adminItem(t, s.branchID, tea.id); !it.AutoOut || it.OutWhy != "t-milk" || it.Left == nil || *it.Left != 0 {
		t.Fatalf("sold out by itself, for the milk: %+v", it)
	}
	ov, err := a.StockOverview(ctx, nil, s.branchID)
	noErr(t, err)
	listed := false
	for _, x := range ov.SoldOut {
		listed = listed || x.ItemID == tea.id
	}
	if !listed {
		t.Fatalf("the overview lists what sold out by itself: %+v", ov.SoldOut)
	}
	s.receive(t, "milk", 1000, 9500)
	if it := findItem(mustStorefront(t, s.slug), tea.id); it.AutoOut {
		t.Fatalf("back after the receipt: %+v", it)
	}

	// raw pearls stop: 30 g is one portion of 加珍珠 (18 g)
	s.setStop(t, "rawPearl", "raw", "g", true)
	err = s.tryPlace(t, []app.QuoteLineInput{{ItemID: tea.id, Qty: 1, OptionIDs: []int64{tea.medium, tea.pearl, tea.pearl}}})
	wantCode(t, err, "ITEM_UNAVAILABLE")
	o3 := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea.id, Qty: 1, OptionIDs: []int64{tea.medium, tea.pearl}}})
	checked(t, "one with pearls", o3.ID)
	it := findItem(mustStorefront(t, s.slug), tea.id)
	var pearl *app.Option
	for gi := range it.Groups {
		for oi := range it.Groups[gi].Options {
			if it.Groups[gi].Options[oi].ID == tea.pearl {
				pearl = &it.Groups[gi].Options[oi]
			}
		}
	}
	if it.SoldOut || pearl == nil || !pearl.SoldOut {
		t.Fatalf("加珍珠 is out, the tea is not: %+v / %+v", it, pearl)
	}
	err = s.tryPlace(t, []app.QuoteLineInput{{ItemID: tea.id, Qty: 1, OptionIDs: []int64{tea.medium, tea.pearl}}})
	wantCode(t, err, "ITEM_UNAVAILABLE")
	s.clean(t, "stop and left")
}

func adminItem(t *testing.T, branchID, itemID int64) *app.Item {
	t.Helper()
	menu, err := testApp.AdminMenu(context.Background(), branchID)
	noErr(t, err)
	for _, c := range menu.Categories {
		for i := range c.Items {
			if c.Items[i].ID == itemID {
				return &c.Items[i]
			}
		}
	}
	t.Fatalf("item %d not on the menu", itemID)
	return nil
}

func adminLeft(t *testing.T, branchID, itemID int64) *int64 {
	t.Helper()
	return adminItem(t, branchID, itemID).Left
}

func (s *stockStore) tryPlace(t *testing.T, lines []app.QuoteLineInput) error {
	t.Helper()
	ctx := context.Background()
	q, err := testApp.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: lines}, "+639170000001")
	if err != nil {
		return err
	}
	_, err = testApp.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	return err
}

// recipeItem is a goods item taken by its recipe.
func (s *stockStore) recipeItem(t *testing.T, name string, price int64, rows ...app.RecipeRow) int64 {
	t.Helper()
	ctx, a := context.Background(), testApp
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	id, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: name, Price: price, Published: true,
		PickupAvailable: true, DeliveryAvailable: true, NeedsPrep: true})
	noErr(t, err)
	noErr(t, a.SaveItemStock(ctx, s.branchID, id, app.ItemStockInput{Mode: "recipe", Lines: rows}, app.Actor{Type: "system"}))
	return id
}

// How many of the store's items take each stock item: an item counts once
// whether by the piece, by its recipe or in two lines of it, and no longer
// once it is taken off the menu for good.
func TestStockUsedBy(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	used := func(key string) int {
		t.Helper()
		it, err := a.StockItemOne(ctx, nil, s.branchID, s.ids[key])
		noErr(t, err)
		all, err := a.StockOverview(ctx, nil, s.branchID)
		noErr(t, err)
		for _, x := range all.Items {
			if x.ID == s.ids[key] && x.Used != it.Used {
				t.Fatalf("%s: %d on the list, %d on its own", key, x.Used, it.Used)
			}
		}
		return it.Used
	}
	straw, cup := used("straw"), used("tea")
	a1 := s.recipeItem(t, "柠檬水", 5000, app.RecipeRow{StockItemID: s.ids["straw"], Qty: milli}, app.RecipeRow{StockItemID: s.ids["tea"], Qty: milli})
	s.recipeItem(t, "橙汁", 5000, app.RecipeRow{StockItemID: s.ids["straw"], Qty: 2 * milli, Only: "takeout"}, app.RecipeRow{StockItemID: s.ids["tea"], Qty: milli})
	if n, m := used("straw"), used("tea"); n != straw+2 || m != cup+2 {
		t.Fatalf("straws taken by %d, tea by %d, want %d and %d", n, m, straw+2, cup+2)
	}
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET archived = true WHERE id = $1`, a1)
	noErr(t, err)
	if n, m := used("straw"), used("tea"); n != straw+1 || m != cup+1 {
		t.Fatalf("after one is gone: straws %d, tea %d, want %d and %d", n, m, straw+1, cup+1)
	}
}

// KC-S3: straws at 0.30, 卖完就停 off. 50 on the book (15.00), 80 sold:
// the first 50 take 15.00, the other 30 the last price, 9.00: 24.00, the
// book −30 and −9.00. A box of 500 for 175.00: 470 should be worth
// 470 × 0.35 = 164.50, so the cost is made good by −1.50.
// 15.00 + 175.00 = 24.00 + 1.50 + 164.50.
func TestStockSampleKCS3_BelowZero(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	cup := s.recipeItem(t, "柠檬水", 5000, app.RecipeRow{StockItemID: s.ids["straw"], Qty: milli})
	s.receive(t, "straw", 50, 1500)
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: cup, Qty: 80}})
	checked(t, "KC-S3 eighty sold", o.ID)
	if got := s.moves(t, o.Items[0].ID, "sale")["straw"]; got != [2]int64{-80 * milli, -2400} {
		t.Fatalf("KC-S3 sold %v, want 80 for 24.00", got)
	}
	if q, amt := s.level(t, "straw"); q != -30*milli || amt != -900 {
		t.Fatalf("KC-S3 the book %d / %d, want −30 / −9.00", q, amt)
	}
	s.clean(t, "KC-S3 below zero")
	d := s.receive(t, "straw", 500, 17500)
	var adj int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM stock_moves WHERE doc_id=$1 AND kind='cost_adjust'`, d.ID).Scan(&adj))
	if adj != -150 {
		t.Fatalf("KC-S3 成本补差 %d, want −1.50", adj)
	}
	if q, amt := s.level(t, "straw"); q != 470*milli || amt != 16450 {
		t.Fatalf("KC-S3 after the receipt %d / %d, want 470 / 164.50", q, amt)
	}
	s.clean(t, "KC-S3 made good")
	// the order still holds what it took, at what it took it for
	checked(t, "KC-S3 after the receipt", o.ID)
}

// KC-S4: three cups of milk (120 ml each) at 0.095: 34.20. One not made
// comes back, 120 ml and 11.40 (a third); new milk comes in at another
// price; one made is voided: 120 ml and 11.40 (a half of 22.80) come back
// and go out again as 退货损耗; rejecting the order gives back the last
// one, 11.40. The line ends with 0 sold, 120 ml and 11.40 of waste.
func TestStockSampleKCS4_Voids(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	cup := s.recipeItem(t, "鲜奶", 8000, app.RecipeRow{StockItemID: s.ids["milk"], Qty: 120 * milli})
	s.receive(t, "milk", 10000, 95000)
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: cup, Qty: 3}, {ItemID: s.water, Qty: 1}})
	checked(t, "KC-S4 three cups", o.ID)
	line := itemByName(o, "鲜奶").ID
	if got := s.moves(t, line, "sale")["milk"]; got != [2]int64{-360 * milli, -3420} {
		t.Fatalf("KC-S4 sold %v", got)
	}
	_, err := a.VoidLine(ctx, line, app.VoidInput{Qty: 1, Reason: "不要了", ReasonKind: "customer"}, s.staff, false)
	noErr(t, err)
	checked(t, "KC-S4 one not made voided", o.ID)
	if got := s.moves(t, line, "sale_back")["milk"]; got != [2]int64{120 * milli, 1140} {
		t.Fatalf("KC-S4 back %v, want 120 ml 11.40", got)
	}
	s.receive(t, "milk", 12000, 116760)
	_, err = a.DB.Exec(ctx, `UPDATE order_items SET prep_status='preparing', prep_started_at=now() WHERE id=$1`, line)
	noErr(t, err)
	_, err = a.VoidLine(ctx, line, app.VoidInput{Qty: 1, Reason: "做错了", ReasonKind: "store"}, s.staff, true)
	noErr(t, err)
	checked(t, "KC-S4 one made voided", o.ID)
	if back, waste := s.moves(t, line, "sale_back")["milk"], s.moves(t, line, "void_waste")["milk"]; back != [2]int64{240 * milli, 2280} ||
		waste != [2]int64{-120 * milli, -1140} {
		t.Fatalf("KC-S4 back %v waste %v", back, waste)
	}
	_, err = a.Reject(ctx, o.ID, 0, "x", s.staff)
	noErr(t, err)
	checked(t, "KC-S4 rejected", o.ID)
	if sale, back, waste := s.moves(t, line, "sale")["milk"], s.moves(t, line, "sale_back")["milk"], s.moves(t, line, "void_waste")["milk"]; sale[0]+back[0] != 0 || sale[1]+back[1] != 0 || waste != [2]int64{-120 * milli, -1140} {
		t.Fatalf("KC-S4 the end: sold %v back %v waste %v", sale, back, waste)
	}
	// 10,000 + 12,000 − 120 ml; 950.00 + 1,167.60 − 11.40
	if q, amt := s.level(t, "milk"); q != 21880*milli || amt != 95000+116760-1140 {
		t.Fatalf("KC-S4 milk %d / %d", q, amt)
	}
	s.clean(t, "KC-S4")
}

// KC-S10: buy a tea, get a water (S20). Water by the piece, 卖完就停 on:
// with 1 bottle a line of 2 teas gives none and the money is S20's without
// the gift lines; with 2 bottles both are given and taken from stock.
func TestStockSampleKCS10_GiftShort(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	s.gift(t, s.tea, s.water, 1, "")
	sys := app.Actor{Type: "system"}
	one := int64(1)
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.water, app.ItemStockInput{Mode: "count", Qty: &one}, sys))
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}})
	// 2 teas 138.00, service 6.90, packaging 10.00, tax 154.90 × 12% = 18.59: 173.49
	if len(o.Items) != 1 || o.Totals.Subtotal != 13800 || o.Totals.Total != 17349 {
		t.Fatalf("KC-S10 no gift: %+v %+v", o.Items, o.Totals)
	}
	checked(t, "KC-S10 short: no gift", o.ID)
	if l := adminLeft(t, s.branchID, s.water); l == nil || *l != 1 {
		t.Fatalf("water left %v", l)
	}
	two := int64(2)
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.water, app.ItemStockInput{Mode: "count", Qty: &two}, sys))
	o2 := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}})
	if len(o2.Items) != 2 || o2.Totals.Total != 17349 {
		t.Fatalf("KC-S10 the gift: %+v %+v", o2.Items, o2.Totals)
	}
	checked(t, "KC-S10 given", o2.ID)
	if l := adminLeft(t, s.branchID, s.water); l == nil || *l != 0 {
		t.Fatalf("water after the gift %v", l)
	}
	if it := findItem(mustStorefront(t, s.slug), s.water); !it.AutoOut {
		t.Fatalf("water is out: %+v", it)
	}
	s.clean(t, "KC-S10")
}

// 限量 (by the piece) through the menu's quick edit: setting it moves the
// book and leaves a record; clearing it takes the item off stock.
func TestStockItemLimit(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	five := int64(5)
	noErr(t, a.PatchItem(ctx, s.branchID, s.tea, app.ItemPatch{LimitSet: true, Limit: &five}, s.staff))
	if l := adminLeft(t, s.branchID, s.tea); l == nil || *l != 5 {
		t.Fatalf("limit 5: %v", l)
	}
	if it := findItem(mustStorefront(t, s.slug), s.tea); it.Left == nil || *it.Left != 5 {
		t.Fatalf("the customer sees 仅剩 5: %+v", it)
	}
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}})
	checked(t, "two of five", o.ID)
	if l := adminLeft(t, s.branchID, s.tea); *l != 3 {
		t.Fatalf("left %d", *l)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves m JOIN stock_items i ON i.id = m.stock_item_id
		WHERE i.for_item=$1 AND m.kind='adjust'`, s.tea).Scan(&n))
	if n != 1 {
		t.Fatalf("the limit leaves one record: %d", n)
	}
	noErr(t, a.PatchItem(ctx, s.branchID, s.tea, app.ItemPatch{LimitSet: true}, s.staff))
	if l := adminLeft(t, s.branchID, s.tea); l != nil {
		t.Fatalf("no limit: %v", *l)
	}
	_, err := a.Reject(ctx, o.ID, 0, "x", s.staff)
	noErr(t, err)
	checked(t, "rejected after the limit was cleared", o.ID)
	s.clean(t, "limits")
}

// TestStockStarter: turning stock on the first time gives the store the
// starter set of its kind (§19), even when an item was already limited by
// the piece; turning it off and on again adds nothing more.
func TestStockStarter(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	three := int64(3)
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.water, app.ItemStockInput{Mode: "count", Qty: &three}, sys))
	count := func() (all, forItem, cats int) {
		ov, err := a.StockOverview(ctx, nil, s.branchID)
		noErr(t, err)
		for _, x := range ov.Items {
			if x.ForItem != nil {
				forItem++
			}
		}
		return len(ov.Items), forItem, len(ov.Categories)
	}
	before, pieces, _ := count()
	if before != pieces || pieces == 0 {
		t.Fatalf("before stock is on: %d stock items, %d by the piece", before, pieces)
	}
	switchStock(t, s.branchID, true)
	_, err := a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5}, sys)
	noErr(t, err)
	all, forItem, cats := count()
	if forItem != pieces || all < pieces+5 || cats == 0 {
		t.Fatalf("the starter set was not added: %d stock items, %d categories", all, cats)
	}
	for _, on := range []bool{false, true} {
		switchStock(t, s.branchID, on)
		_, err := a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5}, sys)
		noErr(t, err)
	}
	if again, _, cats2 := count(); again != all || cats2 != cats {
		t.Fatalf("turning it on again added more: %d → %d items, %d → %d categories", all, again, cats, cats2)
	}
}

// switchStock turns 库存 on or off as the store's owner does on the 进阶功能
// page (F17 of docs/MERCHANT_FEATURES_DESIGN.md): turned on the first time,
// the starter stock items.
func switchStock(t *testing.T, branchID int64, on bool) {
	t.Helper()
	_, err := testApp.SetFeature(context.Background(), &app.User{}, branchID, "stock", on)
	noErr(t, err)
}
