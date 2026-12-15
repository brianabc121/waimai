package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 4: who may change which goods.

// B11-6: a store's own template is not put on a good of the head office; the
// good's form refuses that already, and so does "apply to items". The
// store's own goods take it as before.
func TestStoreTemplateStaysOffHeadOfficeGoods(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "奶茶"})
	noErr(t, err)
	hqID, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Name: "总部红茶", Price: 8000, DineInAvailable: true,
		DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{Stores: []int64{c.branchID}}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	theirs := hqCopy(t, c.branchID, hqID).ID
	add, err := a.SaveOptionTemplate(ctx, c.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeSpec, Name: "杯型", Title: "杯型",
		Priced: true, MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "中杯", Preset: true}, {Name: "大杯", Price: 2000}}})
	noErr(t, err)
	groups := func(item int64) int {
		t.Helper()
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM menu_item_option_templates WHERE item_id=$1 AND template_id=$2`, item, add).Scan(&n))
		return n
	}
	wantCode(t, a.SetOptionTemplateItems(ctx, c.branchID, add, []int64{c.tea, theirs}), "HQ_ITEM")
	if groups(theirs) != 0 || groups(c.tea) != 0 {
		t.Fatal("the refused request put the template on a good")
	}
	noErr(t, a.SetOptionTemplateItems(ctx, c.branchID, add, []int64{c.tea}))
	if groups(c.tea) != 1 {
		t.Fatal("the store's own good did not take its template")
	}
}

// B11-18: 按工作台上下架 changes the goods made at the stations it was
// given, of this store, and nothing else: not a good made at no station, not
// one of a station that was not named, not for another store's station.
func TestStationSaleKeepsToItsStations(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), need(t)
	grill, err := a.SaveStation(ctx, s.branchID, 0, app.StationInput{Name: "烧烤台", Active: true, Sort: 1})
	noErr(t, err)
	bar, err := a.SaveStation(ctx, s.branchID, 0, app.StationInput{Name: "水吧", Active: true, Sort: 2})
	noErr(t, err)
	other := newStore(t, false)
	theirs, err := a.SaveStation(ctx, other.branchID, 0, app.StationInput{Name: "别家的台", Active: true, Sort: 1})
	noErr(t, err)
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	wings, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "烤鸡翅", Price: 5000, Published: true,
		NeedsPrep: true, PickupAvailable: true, DeliveryAvailable: true, StationID: &grill})
	noErr(t, err)
	lemon, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "柠檬茶", Price: 3000, Published: true,
		NeedsPrep: true, PickupAvailable: true, DeliveryAvailable: true, StationID: &bar})
	noErr(t, err)
	water, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "瓶装矿泉水", Price: 2000, Published: true,
		PickupAvailable: true, DeliveryAvailable: true})
	noErr(t, err)
	onSale := func(id int64) bool {
		t.Helper()
		var p bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT published FROM menu_items WHERE id=$1`, id).Scan(&p))
		return p
	}
	for name, c := range map[string]struct {
		ids, stations []int64
		code          string
	}{
		"a good made at no station":             {[]int64{water}, []int64{grill}, "STATION_GOODS_CHANGED"},
		"a good of a station that is not named": {[]int64{wings, lemon}, []int64{grill}, "STATION_GOODS_CHANGED"},
		"a station that is not there":           {[]int64{wings}, []int64{grill, 999_999_999}, "NOT_FOUND"},
		"another store's station":               {[]int64{wings}, []int64{theirs}, "NOT_FOUND"},
	} {
		_, err := a.StationSale(ctx, s.branchID, c.ids, c.stations, "unpublish", s.staff)
		wantCode(t, err, c.code)
		if !onSale(water) || !onSale(wings) || !onSale(lemon) {
			t.Fatalf("%s: refused, and a good went off sale all the same", name)
		}
	}
	res, err := a.StationSale(ctx, s.branchID, []int64{wings, lemon, wings}, []int64{bar, grill, bar}, "unpublish", s.staff)
	noErr(t, err)
	if res.Changed != 2 || onSale(wings) || onSale(lemon) || !onSale(water) {
		t.Fatalf("both stations' goods off sale: %+v", res)
	}
}

// B11-21: where the head office lets the stores sell only its goods, a good
// of the store's own that was deleted does not come back, one at a time or
// many at once (it says why); the ones the store still has stay, and with
// the switch on again the deleted one comes back.
func TestDeletedOwnGoodStaysDeletedWhenOwnGoodsAreOff(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	cat := findItem(mustStorefront(t, c.slug), c.tea).CategoryID
	old, err := a.SaveItem(ctx, c.branchID, 0, app.ItemInput{CategoryID: cat, Name: "上周删掉的", Price: 5000, Published: true,
		PickupAvailable: true, DeliveryAvailable: true})
	noErr(t, err)
	yes, no := true, false
	noErr(t, a.PatchItem(ctx, c.branchID, old, app.ItemPatch{Archived: &yes}, c.staff))
	noErr(t, a.HQSaveItemsSettings(ctx, boss, c.boss, app.HQItemsSettingsInput{LocalItems: false}))
	archived := func() bool {
		t.Helper()
		var g bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT archived FROM menu_items WHERE id=$1`, old).Scan(&g))
		return g
	}
	wantCode(t, a.PatchItem(ctx, c.branchID, old, app.ItemPatch{Archived: &no}, c.staff), "HQ_LOCAL_OFF")
	res, err := a.BulkItems(ctx, c.branchID, []int64{old}, "restore", c.staff)
	noErr(t, err)
	if res.Changed != 0 || len(res.Skipped) != 1 || res.Skipped[0].Why != "hq_local_off" || !archived() {
		t.Fatalf("brought back many at once: %+v", res)
	}
	// the goods the store still has are sold and changed as before
	noErr(t, a.PatchItem(ctx, c.branchID, c.tea, app.ItemPatch{SoldOut: &yes}, c.staff))
	noErr(t, a.PatchItem(ctx, c.branchID, c.tea, app.ItemPatch{SoldOut: &no}, c.staff))
	noErr(t, a.HQSaveItemsSettings(ctx, boss, c.boss, app.HQItemsSettingsInput{LocalItems: true}))
	res, err = a.BulkItems(ctx, c.branchID, []int64{old}, "restore", c.staff)
	noErr(t, err)
	if res.Changed != 1 || archived() {
		t.Fatalf("with own goods allowed again: %+v", res)
	}
}
