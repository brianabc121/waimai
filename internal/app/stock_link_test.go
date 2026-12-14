package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A received stock item sold as it is (docs/INVENTORY_DESIGN.md §27.19,
// docs/PRICING_CHECK.md KC-S32): the good picks which stock item it is
// sold by the piece out of; its own empty count is stopped when it goes
// over; the stock pages hang a good on a stock item.

// coconut is 椰子水: a 成品 in 瓶 bought by the 箱 of 24, and a good of the
// same name at 45.00.
func (s *stockStore) coconut(t *testing.T) (stockItem, unit, item int64) {
	t.Helper()
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	stop := true
	stockItem, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "product", Name: "椰子水", Unit: "瓶",
		StopDefault: true, Stop: &stop, Units: []app.StockUnit{{Name: "箱", Factor: 24 * milli, BuyDefault: true}}}, sys)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM stock_units WHERE stock_item_id=$1 AND name='箱'`, stockItem).Scan(&unit))
	cat := findItem(mustStorefront(t, s.slug), s.water).CategoryID
	item, err = a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "椰子水", Price: 4500, Published: true,
		PickupAvailable: true, DeliveryAvailable: true})
	noErr(t, err)
	s.ids["coconut"] = stockItem
	return stockItem, unit, item
}

// ownOf is the stock item made for an item sold by the piece: its id and
// whether it is stopped (0 when there is none).
func ownOf(t *testing.T, item int64) (int64, bool) {
	t.Helper()
	var id int64
	var archived bool
	err := testApp.DB.QueryRow(context.Background(), `SELECT id, archived FROM stock_items WHERE for_item=$1`, item).Scan(&id, &archived)
	if err != nil {
		return 0, false
	}
	return id, archived
}

// KC-S32: 2 箱 × 600.00 = 48 瓶, 1,200.00 (25.00 a bottle). Sold by the
// piece the old way the good counts its own (0) and is sold out; over to
// the received 椰子水 it sells, its own count is stopped. Two bottles
// picked up: the order is the engine's 117.04 (KC7), stock −2 瓶 −50.00 →
// 46 瓶 1,150.00; rejected: +2 瓶 +50.00 → 48 瓶 1,200.00.
func TestStockSampleKCS32_SoldAsReceived(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	sid, box, item := s.coconut(t)
	d, err := a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: sid, UnitID: &box, UnitQty: 2 * milli, Price: 60000}}}, uniq("r"), sys)
	noErr(t, err)
	if d.Status != "posted" {
		t.Fatalf("KC-S32 received: %s", d.Status)
	}
	if q, amt := s.level(t, "coconut"); q != 48*milli || amt != 120000 {
		t.Fatalf("KC-S32 48 瓶 1,200.00: %d / %d", q, amt)
	}

	// the old way: its own count, empty, so sold out
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count"}, sys))
	own, stopped := ownOf(t, item)
	if own == 0 || stopped {
		t.Fatalf("KC-S32 its own count: %d %v", own, stopped)
	}
	if it := findItem(mustStorefront(t, s.slug), item); !it.AutoOut {
		t.Fatalf("KC-S32 its own count is empty, so it is sold out: %+v", it)
	}

	// the tab offers its own and the received one, named as the good
	tab, err := a.ItemStockTab(ctx, nil, s.branchID, item)
	noErr(t, err)
	var mine, named *app.CountPick
	for i := range tab.Counts {
		c := &tab.Counts[i]
		switch {
		case c.Own:
			mine = c
		case c.ID == sid:
			named = c
		}
	}
	if mine == nil || mine.ID != own || named == nil || named.Qty != 48*milli || named.Unit != "瓶" || !named.Stop || tab.Counts[0].ID != own {
		t.Fatalf("KC-S32 what it can be sold out of: %+v", tab.Counts)
	}
	for _, c := range tab.Counts {
		if c.ID != own && c.ID != sid && c.Name == "t-pearl" {
			t.Fatalf("KC-S32 a semi-finished item made as it is used is offered: %+v", c)
		}
	}

	// over to the received one: its own count stops (empty, nothing open)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: sid}, sys))
	if _, stopped := ownOf(t, item); !stopped {
		t.Fatalf("KC-S32 its own empty count is still there")
	}
	tab, err = a.ItemStockTab(ctx, nil, s.branchID, item)
	noErr(t, err)
	if tab.Mode != "count" || tab.StockItemID == nil || *tab.StockItemID != sid || tab.Qty != 48*milli {
		t.Fatalf("KC-S32 sold out of 椰子水: %+v", tab)
	}
	if it := findItem(mustStorefront(t, s.slug), item); it.AutoOut || it.SoldOut {
		t.Fatalf("KC-S32 48 bottles, not sold out: %+v", it)
	}
	if l := adminLeft(t, s.branchID, item); l == nil || *l != 48 {
		t.Fatalf("KC-S32 仅剩 48: %v", l)
	}

	// 2 × 45.00 = 90.00, service 5% 4.50, packaging 10.00, tax 104.50 × 12% = 12.54: 117.04
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: item, Qty: 2}})
	if o.Totals.Subtotal != 9000 || o.Totals.Total != 11704 {
		t.Fatalf("KC-S32 the order: %+v", o.Totals)
	}
	checked(t, "KC-S32 two bottles", o.ID)
	line := itemByName(o, "椰子水").ID
	if got := s.moves(t, line, "sale")["coconut"]; got != [2]int64{-2 * milli, -5000} {
		t.Fatalf("KC-S32 sold %v, want −2 瓶 −50.00", got)
	}
	if q, amt := s.level(t, "coconut"); q != 46*milli || amt != 115000 {
		t.Fatalf("KC-S32 46 瓶 1,150.00: %d / %d", q, amt)
	}
	_, err = a.Reject(ctx, o.ID, 0, "x", s.staff)
	noErr(t, err)
	checked(t, "KC-S32 rejected", o.ID)
	if got := s.moves(t, line, "sale_back")["coconut"]; got != [2]int64{2 * milli, 5000} {
		t.Fatalf("KC-S32 back %v, want +2 瓶 +50.00", got)
	}
	if q, amt := s.level(t, "coconut"); q != 48*milli || amt != 120000 {
		t.Fatalf("KC-S32 back to 48 瓶 1,200.00: %d / %d", q, amt)
	}

	// back to its own count: made again (the same one), the received one untouched
	three := int64(3)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: 0, Qty: &three}, sys))
	if again, stopped := ownOf(t, item); again != own || stopped {
		t.Fatalf("KC-S32 its own count again: %d %v", again, stopped)
	}
	if l := adminLeft(t, s.branchID, item); l == nil || *l != 3 {
		t.Fatalf("KC-S32 its own 3: %v", l)
	}
	if q, amt := s.level(t, "coconut"); q != 48*milli || amt != 120000 {
		t.Fatalf("KC-S32 the received one is left as it was: %d / %d", q, amt)
	}
	s.clean(t, "KC-S32")
}

// What a good may be sold by the piece out of, and when its own count stops.
func TestStockCountSourceRules(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	sid, _, item := s.coconut(t)

	// not another good's own count (s.limited is sold by the piece, its own)
	other, _ := ownOf(t, s.limited)
	wantCode(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: other}, sys), "STOCK_ITEM_OWN")
	// not a semi-finished item made as it is used: it has no book
	wantCode(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: s.ids["pearl"]}, sys), "STOCK_SEMI_EXPAND")
	// not a stopped one, nor one of another merchant
	gone, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "product", Name: "t-gone", Unit: "pc"}, sys)
	noErr(t, err)
	noErr(t, a.ArchiveStockItem(ctx, s.branchID, gone))
	wantCode(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: gone}, sys), "VALIDATION")
	far := stocked(t)
	wantCode(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: far.ids["tea"]}, sys), "VALIDATION")
	// its own named by its id is its own
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count"}, sys))
	own, _ := ownOf(t, item)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: own}, sys))
	if tab, err := a.ItemStockTab(ctx, nil, s.branchID, item); err != nil || *tab.StockItemID != own {
		t.Fatalf("its own by id: %v %+v", err, tab)
	}
	// a 原料 kept in stock is fine (a raw item sold as it is)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: s.ids["milk"]}, sys))
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: sid}, sys))

	// going over to the milk stopped its own empty count; back to it, it is made again
	if _, stopped := ownOf(t, item); !stopped {
		t.Fatalf("its own empty count stays when it went over to the milk")
	}
	two := int64(2)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", Qty: &two}, sys))
	own2, stopped := ownOf(t, item)
	if own2 != own || stopped {
		t.Fatalf("its own count again: %d %v", own2, stopped)
	}

	// its own count with something in it stays; empty and nothing open, it stops
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: item, Qty: 2}})
	checked(t, "its own two sold", o.ID)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: ""}, sys))
	if _, stopped := ownOf(t, item); stopped {
		t.Fatalf("an open order took from its own count: it stays (rejecting gives back to it)")
	}
	_, err = a.Reject(ctx, o.ID, 0, "x", s.staff)
	noErr(t, err)
	checked(t, "rejected: back to its own count", o.ID)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "recipe"}, sys))
	if _, stopped := ownOf(t, item); stopped {
		t.Fatalf("2 left in its own count: it stays")
	}
	// the overview shows it with no item taking it; stopped by hand
	ov, err := a.StockOverview(ctx, nil, s.branchID)
	noErr(t, err)
	for _, x := range ov.Items {
		if x.ID == own && (x.ForItem == nil || x.Used != 0) {
			t.Fatalf("its own count, no item taking it: %+v", x)
		}
	}
	noErr(t, a.ArchiveStockItem(ctx, s.branchID, own))

	// the quick 限量 cleared on an empty own count stops it too
	noErr(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{LimitSet: true, Limit: new(int64)}, s.staff))
	water, _ := ownOf(t, s.water)
	noErr(t, a.PatchItem(ctx, s.branchID, s.water, app.ItemPatch{LimitSet: true}, s.staff))
	if _, stopped := ownOf(t, s.water); water == 0 || !stopped {
		t.Fatalf("an empty own count cleared: %d %v", water, stopped)
	}
	s.clean(t, "rules")
}

// Hanging a good on a stock item from the stock pages: only a store good
// that takes nothing from stock yet; a new stock item named as a good
// takes it along (sell_items), all or nothing.
func TestStockSellStockItem(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	sid, _, item := s.coconut(t)

	goods, err := a.SellGoods(ctx, s.branchID, " 椰子水 ")
	noErr(t, err)
	if len(goods) != 1 || goods[0].ID != item || goods[0].Mode != "" || goods[0].HQ {
		t.Fatalf("the goods named 椰子水: %+v", goods)
	}
	all, err := a.SellGoods(ctx, s.branchID, "")
	noErr(t, err)
	if len(all) < 5 {
		t.Fatalf("all the goods: %+v", all)
	}
	for i, g := range all {
		if g.Mode != "" && i+1 < len(all) && all[i+1].Mode == "" {
			t.Fatalf("those taking nothing come first: %+v", all)
		}
	}

	noErr(t, a.SellStockItem(ctx, s.branchID, sid, item, sys))
	if tab, _ := a.ItemStockTab(ctx, nil, s.branchID, item); tab.Mode != "count" || *tab.StockItemID != sid {
		t.Fatalf("hung on 椰子水: %+v", tab)
	}
	if own, _ := ownOf(t, item); own != 0 {
		t.Fatalf("no own count made: %d", own)
	}
	wantCode(t, a.SellStockItem(ctx, s.branchID, sid, item, sys), "ITEM_TAKES_STOCK")
	wantCode(t, a.SellStockItem(ctx, s.branchID, sid, s.limited, sys), "ITEM_TAKES_STOCK")
	if goods, _ := a.SellGoods(ctx, s.branchID, "椰子水"); goods[0].Mode != "count" || goods[0].Stock != "椰子水" {
		t.Fatalf("now taken by the piece: %+v", goods)
	}
	wantCode(t, a.SellStockItem(ctx, s.branchID, s.ids["pearl"], s.tea, sys), "STOCK_SEMI_EXPAND")
	if tab, _ := a.ItemStockTab(ctx, nil, s.branchID, s.tea); tab.Mode != "" {
		t.Fatalf("a refused one is left as it was: %+v", tab)
	}
	wantCode(t, a.SellStockItem(ctx, s.branchID, sid, 999999999, sys), "NOT_FOUND")

	// a new stock item named as a good, sold out of from the start
	cat := findItem(mustStorefront(t, s.slug), s.water).CategoryID
	cake, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "芒果蛋糕", Price: 12000, Published: true, PickupAvailable: true})
	noErr(t, err)
	stop := true
	made, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "product", Name: "芒果蛋糕", Unit: "pc", StopDefault: true,
		Stop: &stop, SellItems: []int64{cake, cake}}, sys)
	noErr(t, err)
	if tab, _ := a.ItemStockTab(ctx, nil, s.branchID, cake); tab.Mode != "count" || *tab.StockItemID != made {
		t.Fatalf("the new one sells 芒果蛋糕: %+v", tab)
	}
	if it := findItem(mustStorefront(t, s.slug), cake); !it.AutoOut {
		t.Fatalf("none yet, so sold out: %+v", it)
	}
	// a good taking stock already: nothing is made
	_, err = a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "product", Name: "芒果蛋糕 2", Unit: "pc", SellItems: []int64{cake}}, sys)
	wantCode(t, err, "ITEM_TAKES_STOCK")
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_items WHERE name='芒果蛋糕 2'`).Scan(&n))
	if n != 0 {
		t.Fatalf("made though the good was refused")
	}
	s.clean(t, "sell")
}
