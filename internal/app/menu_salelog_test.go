package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func saleRows(t *testing.T, branchID int64, f app.SaleLogFilter) *app.SaleLog {
	t.Helper()
	l, err := testApp.ItemSaleLog(context.Background(), branchID, f)
	noErr(t, err)
	return l
}

// 上下架记录 (docs/BULK_OFFSALE_DESIGN.md §12): every change of on sale, sold
// out and deleted, by whom and from where (one good, bulk, the form, the
// platform, the head office's hand-down and 在门店下架), searched and one
// line a good; the newest 5000 a store, however old.
func TestItemSaleLog(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	s := c.branchID
	owner := ownerOf(t, s)
	start := saleRows(t, s, app.SaleLogFilter{}).Total

	// one good off sale, then the store's bulk 上架: the one already on sale changes nothing
	noErr(t, a.PatchItem(ctx, s, c.chicken, app.ItemPatch{Published: &noB}, owner))
	_, err := a.BulkItems(ctx, s, []int64{c.chicken, c.tea}, "publish", owner)
	noErr(t, err)
	noErr(t, a.PatchItem(ctx, s, c.water, app.ItemPatch{SoldOut: &yesB}, owner))
	_, err = a.BulkItems(ctx, s, []int64{c.water}, "archive", owner)
	noErr(t, err)
	_, err = a.BulkItems(ctx, s, []int64{c.water}, "restore", owner)
	noErr(t, err)
	// a new good from the form, and the platform's 下架
	var cat int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT category_id FROM menu_items WHERE id=$1`, c.chicken).Scan(&cat))
	soup, err := a.SaveItem(ctx, s, 0, app.ItemInput{CategoryID: cat, Name: "例汤", Price: 5000, Published: true, PickupAvailable: true, By: owner.ID})
	noErr(t, err)
	_, err = a.AdminBulkItems(ctx, adminActor(t), s, []int64{soup}, "unpublish")
	noErr(t, err)

	l := saleRows(t, s, app.SaleLogFilter{})
	if l.Total != start+7 || l.Max != 5000 {
		t.Fatalf("7 changes: %d (from %d)", l.Total, start)
	}
	want := []struct {
		item          int64
		change, via   string
		platform, who bool
	}{
		{soup, "off", "platform", true, false},
		{soup, "new_on", "form", false, true},
		{c.water, "restore", "bulk", false, true},
		{c.water, "delete", "bulk", false, true},
		{c.water, "sold_out", "item", false, true},
		{c.chicken, "on", "bulk", false, true},
		{c.chicken, "off", "item", false, true},
	}
	for i, w := range want {
		r := l.Rows[i]
		if r.ItemID != w.item || r.Change != w.change || r.Via != w.via || r.Platform != w.platform || (r.By != "") != w.who {
			t.Fatalf("line %d: want %+v, got %+v", i, w, r)
		}
	}
	if r := l.Rows[0]; r.Name != "例汤" || r.Published || r.Archived {
		t.Fatalf("the good as it is now: %+v", r)
	}
	if r := l.Rows[2]; r.Published || !r.SoldOut || r.Archived {
		t.Fatalf("water now: back off sale, still sold out: %+v", r)
	}

	// search, a kind of change, one line a good
	if f := saleRows(t, s, app.SaleLogFilter{Change: "off"}); len(f.Rows) < 2 || f.Rows[0].ItemID != soup || f.Rows[1].ItemID != c.chicken {
		t.Fatalf("off sale only: %+v", f.Rows)
	}
	if f := saleRows(t, s, app.SaleLogFilter{Q: "例汤"}); f.Total != 2 {
		t.Fatalf("by name: %+v", f.Rows)
	}
	if f := saleRows(t, s, app.SaleLogFilter{Latest: true, Q: "例汤"}); f.Total != 1 || f.Rows[0].Change != "off" {
		t.Fatalf("one line a good: %+v", f.Rows)
	}
	_, err = a.ItemSaleLog(ctx, s, app.SaleLogFilter{Change: "x"})
	wantCode(t, err, "VALIDATION")

	// the head office: a hand-down by the boss, 在门店下架 at this store
	boss := c.scope(t, c.boss)
	hc, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	beef, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: hc, Code: "Z1", Name: "黄牛肉", Price: 38000,
		PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	_, err = a.HQStoreSale(ctx, boss, c.boss, false, app.HQStoreSaleInput{ItemIDs: []int64{beef}, Scope: app.HQItemScope{Stores: []int64{s}}})
	noErr(t, err)
	l = saleRows(t, s, app.SaleLogFilter{Q: "黄牛肉"})
	if l.Total != 2 || l.Rows[0].Via != "hq_store_off" || l.Rows[0].Change != "off" || !l.Rows[0].HQOff || l.Rows[0].By == "" ||
		l.Rows[1].Via != "hq_publish" || l.Rows[1].Change != "new_on" || l.Rows[1].By == "" {
		t.Fatalf("the head office's lines: %+v", l.Rows)
	}
	if b2 := saleRows(t, c.b2, app.SaleLogFilter{Q: "黄牛肉"}); b2.Total != 1 {
		t.Fatalf("the other store: only the hand-down: %+v", b2.Rows)
	}

	// no time limit, the newest 5000 (brian 2026-12-14 09:43): a line of 40
	// days ago is listed; past 5000 the oldest go
	var oldID int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO item_sale_log (branch_id, item_id, change, at) VALUES ($1,$2,'off', now() - interval '40 days') RETURNING id`,
		s, c.tea).Scan(&oldID))
	if f := saleRows(t, s, app.SaleLogFilter{Q: "tea"}); f.Total != 2 || f.Rows[0].ID != oldID {
		t.Fatalf("an old line is listed (tea made, then off 40 days ago): %+v", f.Rows)
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO item_sale_log (branch_id, item_id, change) SELECT $1, $2, 'sold_out' FROM generate_series(1, 5000)`, s, c.tea)
	noErr(t, err)
	if l := saleRows(t, s, app.SaleLogFilter{}); l.Total != 5000 || l.Pages != 100 || len(l.Rows) != 50 {
		t.Fatalf("at most 5000: %d %d %d", l.Total, l.Pages, len(l.Rows))
	}
	noErr(t, a.Cleanup(ctx))
	var n, old int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE id <= $2) FROM item_sale_log WHERE branch_id=$1`, s, oldID).Scan(&n, &old))
	if n != 5000 || old != 0 {
		t.Fatalf("kept %d, as old as the 40 days' line %d", n, old)
	}
	// the other store keeps its own
	if saleRows(t, c.b2, app.SaleLogFilter{Q: "黄牛肉"}).Total != 1 {
		t.Fatal("the other store's lines stay")
	}
}
