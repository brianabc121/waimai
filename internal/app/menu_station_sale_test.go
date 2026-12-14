package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 按工作台上下架 (docs/BULK_OFFSALE_DESIGN.md §13): the stations with who
// works them and who is in, the goods of those picked, 下架 then 上架 the
// ones this page took off.
func TestStationSale(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), need(t)
	grill, err := a.SaveStation(ctx, s.branchID, 0, app.StationInput{Name: "烧烤台", Active: true, Sort: 1})
	noErr(t, err)
	bar, err := a.SaveStation(ctx, s.branchID, 0, app.StationInput{Name: "水吧", Active: true, Sort: 2})
	noErr(t, err)
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	good := func(name string, station int64, published bool) int64 {
		id, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: name, Price: 5000, Published: published,
			NeedsPrep: true, PickupAvailable: true, DeliveryAvailable: true, StationID: &station})
		noErr(t, err)
		return id
	}
	wings, skewer, chop := good("烤鸡翅", grill, true), good("烤串", grill, true), good("烤排骨", grill, false)
	lemon := good("柠檬茶", bar, true)
	cook := func(name string, station int64, in bool) {
		id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("k"), Password: "password1", DisplayName: name, Role: "staff"})
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind, station_id) VALUES ($1, $2, 'station', $3)`, id, s.branchID, station)
		noErr(t, err)
		if in {
			_, err = a.DB.Exec(ctx, `INSERT INTO staff_shifts (user_id, branch_id, started_at) VALUES ($1, $2, now() - interval '1 hour')`, id, s.branchID)
			noErr(t, err)
		}
	}
	cook("阿明", grill, false)
	cook("小芳", bar, true)

	v, err := a.StationGoods(ctx, s.branchID, nil)
	noErr(t, err)
	if !v.Clocks || len(v.Goods) != 0 {
		t.Fatalf("no station picked; the store clocks in: %+v", v)
	}
	by := map[int64]app.StationSaleBrief{}
	for _, x := range v.Stations {
		by[x.ID] = x
	}
	if g := by[grill]; g.Goods != 3 || g.OnSale != 2 || len(g.People) != 1 || g.People[0] != (app.StationPerson{Name: "阿明"}) {
		t.Fatalf("烧烤台: %+v", g)
	}
	if b := by[bar]; b.Goods != 1 || len(b.People) != 1 || !b.People[0].In {
		t.Fatalf("水吧: %+v", b)
	}

	// 阿明 is not in: the grill's goods, the one off sale already too
	v, err = a.StationGoods(ctx, s.branchID, []int64{grill})
	noErr(t, err)
	if len(v.Goods) != 3 || v.Goods[0].ID != wings || v.Goods[2].ID != chop || v.Goods[2].Published || v.Goods[0].OffHere {
		t.Fatalf("烧烤台's goods: %+v", v.Goods)
	}
	_, err = a.StationSale(ctx, s.branchID, []int64{wings}, nil, "unpublish", s.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.StationSale(ctx, s.branchID, []int64{wings}, []int64{grill}, "archive", s.staff)
	wantCode(t, err, "VALIDATION")
	res, err := a.StationSale(ctx, s.branchID, []int64{wings, skewer}, []int64{grill}, "unpublish", s.staff)
	noErr(t, err)
	if res.Changed != 2 {
		t.Fatalf("taken off sale: %+v", res)
	}
	sf := mustStorefront(t, s.slug)
	if findItem(sf, wings) != nil || findItem(sf, skewer) != nil || findItem(sf, lemon) == nil {
		t.Fatalf("烤鸡翅 and 烤串 off sale, 柠檬茶 on")
	}

	// back: the two this took off are offered ticked, 烤排骨 (off before) is not
	v, err = a.StationGoods(ctx, s.branchID, []int64{grill, bar})
	noErr(t, err)
	off := map[int64]bool{}
	for _, g := range v.Goods {
		off[g.ID] = g.OffHere
	}
	if len(v.Goods) != 4 || !off[wings] || !off[skewer] || off[chop] || off[lemon] {
		t.Fatalf("taken off here: %v", off)
	}
	res, err = a.StationSale(ctx, s.branchID, []int64{wings, skewer}, []int64{grill}, "publish", s.staff)
	noErr(t, err)
	if res.Changed != 2 {
		t.Fatalf("back on sale: %+v", res)
	}
	var via string
	noErr(t, a.DB.QueryRow(ctx, `SELECT via FROM item_sale_log WHERE item_id=$1 AND change='on' ORDER BY id DESC LIMIT 1`, wings).Scan(&via))
	if via != "station" {
		t.Fatalf("上下架记录 says from %q", via)
	}
	v, err = a.StationGoods(ctx, s.branchID, []int64{grill})
	noErr(t, err)
	for _, g := range v.Goods {
		if g.OffHere || (g.ID != chop && !g.Published) {
			t.Fatalf("back on sale: %+v", g)
		}
	}
}
