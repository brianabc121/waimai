package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 下架用到它们的商品 (docs/INVENTORY_DESIGN.md 27.21): the goods that take
// any of the stock items picked on the overview, as they are sold now, and
// taking the ticked ones off sale, marked 库存 in 上下架记录.

// goodsUsing is the goods listed for the stock items, by name.
func (s *stockStore) goodsUsing(t *testing.T, keys ...string) (map[string]*app.GoodUsing, []string) {
	t.Helper()
	ids := make([]int64, 0, len(keys))
	for _, k := range keys {
		ids = append(ids, s.ids[k])
	}
	v, err := testApp.GoodsUsing(context.Background(), s.branchID, ids)
	noErr(t, err)
	if len(v.Items) != len(keys) {
		t.Fatalf("the stock items picked: %+v", v.Items)
	}
	out := map[string]*app.GoodUsing{}
	var order []string
	for _, g := range v.Goods {
		out[g.Name] = g
		order = append(order, g.Name)
	}
	return out, order
}

func TestStockGoodsUsingAndOff(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	tea := s.milkTea(t, false)
	lemon := s.recipeItem(t, "柠檬水", 5000, app.RecipeRow{StockItemID: s.ids["straw"], Qty: milli})
	bowl := s.recipeItem(t, "珍珠碗", 3000, app.RecipeRow{StockItemID: s.ids["pearl"], Qty: 100 * milli})
	sid, _, coco := s.coconut(t)
	noErr(t, a.SaveItemStock(ctx, s.branchID, coco, app.ItemStockInput{Mode: "count", StockItemID: sid}, sys))

	// raw pearls: in 珍珠碗 through the 现做现扣 cooked pearls, in 鲜奶茶 only with 加珍珠 (listed last)
	got, order := s.goodsUsing(t, "rawPearl")
	if len(order) != 2 || order[0] != "珍珠碗" || order[1] != "鲜奶茶" {
		t.Fatalf("goods taking raw pearls: %v", order)
	}
	if b := got["珍珠碗"]; b.ChoiceOnly || len(b.Uses) != 1 || b.Uses[0] != (app.GoodUse{StockItemID: s.ids["rawPearl"], How: "semi", Via: "t-pearl"}) {
		t.Fatalf("珍珠碗 takes raw pearls as cooked ones: %+v", b)
	}
	if m := got["鲜奶茶"]; !m.ChoiceOnly || len(m.Uses) != 1 || m.Uses[0] != (app.GoodUse{StockItemID: s.ids["rawPearl"], How: "choice", Via: "加珍珠"}) {
		t.Fatalf("鲜奶茶 takes raw pearls only with 加珍珠: %+v", m)
	}
	// the cooked pearls themselves: in 珍珠碗's recipe
	if got, _ := s.goodsUsing(t, "pearl"); got["珍珠碗"] == nil || got["珍珠碗"].Uses[0].How != "recipe" || !got["鲜奶茶"].ChoiceOnly {
		t.Fatalf("goods taking cooked pearls: %+v", got)
	}
	// syrup: in the recipe; 少糖 only changes that row, so it says nothing more
	if got, order := s.goodsUsing(t, "syrup"); len(order) != 1 || got["鲜奶茶"].ChoiceOnly || len(got["鲜奶茶"].Uses) != 1 ||
		got["鲜奶茶"].Uses[0].How != "recipe" {
		t.Fatalf("goods taking syrup: %v %+v", order, got["鲜奶茶"])
	}
	// straws and 椰子水: two by their recipes, one by the piece
	got, order = s.goodsUsing(t, "straw", "coconut", "rice")
	if len(order) != 3 || got["柠檬水"] == nil || got["鲜奶茶"] == nil || got["椰子水"] == nil ||
		got["椰子水"].Uses[0] != (app.GoodUse{StockItemID: sid, How: "count"}) || !got["椰子水"].Published {
		t.Fatalf("goods taking straws or 椰子水: %v %+v", order, got)
	}

	// none, too many, or another merchant's
	_, err := a.GoodsUsing(ctx, s.branchID, nil)
	wantCode(t, err, "VALIDATION")
	other := stocked(t)
	_, err = a.GoodsUsing(ctx, s.branchID, []int64{other.ids["tea"]})
	wantCode(t, err, "NOT_FOUND")
	_, err = a.GoodsOff(ctx, s.branchID, []int64{lemon}, nil, s.staff)
	wantCode(t, err, "VALIDATION")

	// 下架 the ticked (鲜奶茶 left on sale), then again: already off
	res, err := a.GoodsOff(ctx, s.branchID, []int64{lemon, coco}, []int64{s.ids["straw"], sid}, s.staff)
	noErr(t, err)
	if res.Action != "unpublish" || res.Changed != 2 || res.Same != 0 || len(res.Skipped) != 0 {
		t.Fatalf("taken off sale: %+v", res)
	}
	for _, id := range []int64{lemon, coco} {
		var change, via string
		noErr(t, a.DB.QueryRow(ctx, `SELECT change, via FROM item_sale_log WHERE item_id=$1 ORDER BY id DESC LIMIT 1`, id).Scan(&change, &via))
		if change != "off" || via != "stock" {
			t.Fatalf("上下架记录 of %d: %s %s", id, change, via)
		}
	}
	sf := mustStorefront(t, s.slug)
	if findItem(sf, tea.id) == nil || findItem(sf, lemon) != nil || findItem(sf, coco) != nil {
		t.Fatalf("柠檬水 and 椰子水 off sale, 鲜奶茶 (not ticked) still on")
	}
	res, err = a.GoodsOff(ctx, s.branchID, []int64{lemon, coco, bowl + 1_000_000}, []int64{s.ids["straw"]}, s.staff)
	noErr(t, err)
	if res.Changed != 0 || res.Same != 2 || len(res.Skipped) != 1 || res.Skipped[0].Why != "gone" {
		t.Fatalf("again: %+v", res)
	}
	// still listed, as off sale
	if got, _ := s.goodsUsing(t, "straw"); got["柠檬水"] == nil || got["柠檬水"].Published {
		t.Fatalf("柠檬水 now: %+v", got["柠檬水"])
	}

	// inventory off: recipes are not taken, so only what is sold by the piece
	switchStock(t, s.branchID, false)
	_, err = a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5}, sys)
	noErr(t, err)
	if _, order := s.goodsUsing(t, "straw", "coconut"); len(order) != 1 || order[0] != "椰子水" {
		t.Fatalf("inventory off: %v", order)
	}
}
