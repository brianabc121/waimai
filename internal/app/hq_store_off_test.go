package app_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

type hqOffRow struct {
	published, soldOut, archived, off bool
	prev                              *bool
}

func hqOffState(t *testing.T, id int64) hqOffRow {
	t.Helper()
	var r hqOffRow
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT published, sold_out, archived, hq_off, hq_off_prev FROM menu_items WHERE id=$1`, id).
		Scan(&r.published, &r.soldOut, &r.archived, &r.off, &r.prev))
	return r
}

// The head office's 批量停用, 在门店下架 and 在门店上架 (docs/BULK_OFFSALE_DESIGN.md
// §6): off sale at once at the stores picked (by group and by store), the
// store cannot put it back, a hand-down keeps it off (must-sell too), 上架
// puts each store's copy back as it was, a store opened later sells it as
// usual, the records keep both, and stopping several opens a hand-down that
// deletes the stores' copies.
func TestHQStoreOff(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	owner := ownerOf(t, c.branchID)
	A, B := c.branchID, c.b2
	C, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Ortigas", Slug: uniq("b")})
	noErr(t, err)
	south, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("南区"), Branches: []int64{B}})
	noErr(t, err)

	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	in := app.HQItemInput{CategoryID: cat, Code: "A01", Name: "招牌黄牛肉", Price: 38000, PickupAvailable: true,
		Scope: app.HQItemScope{All: true}, MustSell: true}
	must, err := a.HQSaveItem(ctx, boss, c.boss, 0, in)
	noErr(t, err)
	plainIn := in
	plainIn.Code, plainIn.Name, plainIn.Price, plainIn.MustSell = "A02", "剁椒鱼头", 52000, false
	plain, err := a.HQSaveItem(ctx, boss, c.boss, 0, plainIn)
	noErr(t, err)
	thirdIn := plainIn
	thirdIn.Code, thirdIn.Name, thirdIn.Price = "D02", "酸梅汤", 6900
	third, err := a.HQSaveItem(ctx, boss, c.boss, 0, thirdIn)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	cp := func(store, item int64) int64 {
		t.Helper()
		x := hqCopy(t, store, item)
		if x == nil {
			t.Fatalf("store %d has no copy of %d", store, item)
		}
		return x.ID
	}
	aPlain := cp(A, plain)
	// B took the plain good off sale itself; A's third is sold out
	noErr(t, a.PatchItem(ctx, B, cp(B, plain), app.ItemPatch{Published: &noB}, owner))
	noErr(t, a.PatchItem(ctx, A, cp(A, third), app.ItemPatch{SoldOut: &yesB}, owner))

	// someone without 总部商品 cannot; nothing picked, no store, another merchant's good
	areaName := uniq("am")
	area, err := a.CreateStaff(ctx, B, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Area", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{south}})
	noErr(t, err)
	pick := app.HQStoreSaleInput{ItemIDs: []int64{must, plain, third}, Scope: app.HQItemScope{Groups: []int64{south}, Stores: []int64{A}}}
	_, err = a.HQStoreSale(ctx, c.scope(t, c.login(t, areaName)), c.boss, false, pick)
	wantCode(t, err, "FORBIDDEN")
	_, err = a.HQStoreSale(ctx, boss, c.boss, false, app.HQStoreSaleInput{Scope: app.HQItemScope{All: true}})
	wantCode(t, err, "VALIDATION")
	_, err = a.HQStoreSale(ctx, boss, c.boss, false, app.HQStoreSaleInput{ItemIDs: []int64{must}})
	wantCode(t, err, "VALIDATION")
	_, err = a.HQStoreSale(ctx, boss, c.boss, false, app.HQStoreSaleInput{ItemIDs: []int64{must, must + 1_000_000}, Scope: app.HQItemScope{All: true}})
	wantCode(t, err, "NOT_FOUND")

	// 在门店下架 at the south group (B) and A: 3 goods × 2 stores at once, the
	// must-sell good too; C is left alone
	r, err := a.HQStoreSale(ctx, boss, c.boss, false, pick)
	noErr(t, err)
	if r.ID == 0 || r.Kind != "store_off" || r.Changed != 6 || r.Items != 3 || r.Stores != 2 || r.Same != 0 || r.Missing != 0 {
		t.Fatalf("store off: %+v", r)
	}
	for _, s := range []int64{A, B} {
		for _, it := range []int64{must, plain, third} {
			if x := hqOffState(t, cp(s, it)); x.published || !x.off || x.prev == nil {
				t.Fatalf("store %d good %d is off sale by the head office: %+v", s, it, x)
			}
		}
	}
	if x := hqOffState(t, cp(B, plain)); *x.prev {
		t.Fatal("B had the plain good off sale itself")
	}
	if x := hqOffState(t, cp(A, third)); !*x.prev || !x.soldOut {
		t.Fatalf("A's third was on sale and sold out: %+v", x)
	}
	if x := hqOffState(t, cp(C, plain)); !x.published || x.off {
		t.Fatalf("C keeps it on sale: %+v", x)
	}
	hqClean(t)
	// again: the same, nothing kept
	r2, err := a.HQStoreSale(ctx, boss, c.boss, false, pick)
	noErr(t, err)
	if r2.ID != 0 || r2.Changed != 0 || r2.Same != 6 {
		t.Fatalf("store off again: %+v", r2)
	}

	// the store cannot put it on sale itself, alone or in bulk; it can still
	// take it off sale, mark it sold out and set its own price
	err = a.PatchItem(ctx, A, cp(A, plain), app.ItemPatch{Published: &yesB}, owner)
	wantCode(t, err, "HQ_OFF")
	br, err := a.BulkItems(ctx, A, []int64{cp(A, plain), cp(A, must), c.chicken}, "publish", owner)
	noErr(t, err)
	if br.Changed != 0 || br.Same != 1 || skipsOf(br)[cp(A, plain)] != "hq_off" || skipsOf(br)[cp(A, must)] != "hq_off" {
		t.Fatalf("bulk publish: %+v", br)
	}
	br, err = a.BulkItems(ctx, A, []int64{cp(A, must), cp(A, plain)}, "unpublish", owner)
	noErr(t, err)
	if br.Same != 2 || len(br.Skipped) != 0 {
		t.Fatalf("off sale already, must-sell or not: %+v", br)
	}
	noErr(t, a.PatchItem(ctx, A, cp(A, must), app.ItemPatch{SoldOut: &yesB}, owner))
	noErr(t, a.PatchItem(ctx, A, cp(A, must), app.ItemPatch{SoldOut: &noB}, owner))
	_, err = a.AdminBulkItems(ctx, adminActor(t), A, []int64{cp(A, plain)}, "publish")
	noErr(t, err)
	if x := hqOffState(t, cp(A, plain)); x.published {
		t.Fatal("nor the platform")
	}
	// the store's menu says so: on each good and in the line on top
	m, err := a.AdminMenu(ctx, A)
	noErr(t, err)
	if m.HQ == nil || len(m.HQ.Off) != 3 {
		t.Fatalf("the line on top: %+v", m.HQ)
	}
	if x := hqCopy(t, A, plain); !x.HQ.Off || x.HQ.OffAt == nil {
		t.Fatalf("the good's lock: %+v", x.HQ)
	}
	if x := hqCopy(t, C, plain); x.HQ.Off {
		t.Fatal("not at C")
	}
	// the head office's page shows each store's copy
	v, err := a.HQItems(ctx, boss)
	noErr(t, err)
	for _, it := range v.Items {
		if it.ID != plain {
			continue
		}
		off := 0
		for _, s := range it.Stores {
			if s.Now != nil && s.Now.HQOff {
				off++
			}
		}
		if off != 2 {
			t.Fatalf("2 stores off sale by the head office: %+v", it.Stores)
		}
	}

	// a hand-down keeps them off: a new price, and the third becomes must-sell
	plainIn.Price = 54000
	_, err = a.HQSaveItem(ctx, boss, c.boss, plain, plainIn)
	noErr(t, err)
	thirdIn.MustSell = true
	_, err = a.HQSaveItem(ctx, boss, c.boss, third, thirdIn)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	if x := hqCopy(t, A, plain); x.Published || !x.HQ.Off || x.Price != 54000 {
		t.Fatalf("A's plain: new price, still off: %+v", x)
	}
	if x := hqOffState(t, cp(B, third)); x.published || !x.off {
		t.Fatalf("B's third: must-sell now, still off: %+v", x)
	}
	if x := hqOffState(t, cp(C, third)); !x.published {
		t.Fatal("C's third is on sale (must-sell)")
	}
	hqClean(t)

	// 在门店上架 at every store: A and B as they were (B's plain stays off,
	// it took it off itself), must-sell goods on sale; C was not off
	r, err = a.HQStoreSale(ctx, boss, c.boss, true, app.HQStoreSaleInput{ItemIDs: []int64{must, plain, third}, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	if r.Kind != "store_on" || r.Changed != 6 || r.Same != 3 || r.Stores != 2 {
		t.Fatalf("store on: %+v", r)
	}
	for _, tc := range []struct {
		store, item int64
		on          bool
	}{{A, must, true}, {A, plain, true}, {A, third, true}, {B, must, true}, {B, plain, false}, {B, third, true}} {
		if x := hqOffState(t, cp(tc.store, tc.item)); x.published != tc.on || x.off || x.prev != nil {
			t.Fatalf("store %d good %d back as it was (%v): %+v", tc.store, tc.item, tc.on, x)
		}
	}
	if x := hqOffState(t, cp(A, third)); !x.soldOut {
		t.Fatal("sold out stays")
	}
	noErr(t, a.PatchItem(ctx, B, cp(B, plain), app.ItemPatch{Published: &yesB}, owner))
	hqClean(t)

	// the records keep both, with their goods and lines; neither goes back
	recs, err := a.HQPublishes(ctx, boss, 0)
	noErr(t, err)
	if recs[0].Kind != "store_on" || recs[0].CanGoBack || len(recs[0].Names) != 3 || recs[0].Lines != 6 || recs[1].Kind != "publish" ||
		recs[2].Kind != "store_off" || recs[2].Stores != 2 {
		t.Fatalf("records: %+v", recs[:3])
	}
	one, err := a.HQPublishes(ctx, boss, recs[2].ID)
	noErr(t, err)
	if len(one[0].Detail) != 6 || one[0].Detail[0].Action != "store_off" {
		t.Fatalf("the lines: %+v", one[0].Detail)
	}
	var before, after struct{ Published bool }
	noErr(t, json.Unmarshal(one[0].Detail[0].Before, &before))
	noErr(t, json.Unmarshal(one[0].Detail[0].After, &after))
	if !before.Published || after.Published {
		t.Fatalf("on sale before, off after: %s %s", one[0].Detail[0].Before, one[0].Detail[0].After)
	}
	_, err = a.HQRollbackPreview(ctx, boss, c.boss, recs[2].ID, nil)
	wantCode(t, err, "NOT_DONE")

	// off sale everywhere, then a store opened later sells it as usual
	r, err = a.HQStoreSale(ctx, boss, c.boss, false, app.HQStoreSaleInput{ItemIDs: []int64{plain}, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	if r.Changed != 3 {
		t.Fatalf("off everywhere: %+v", r)
	}
	D, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Late", Slug: uniq("b")})
	noErr(t, err)
	if x := hqOffState(t, cp(D, plain)); !x.published || x.off {
		t.Fatalf("a store opened later: %+v", x)
	}

	// 停用 two at once: stopped already counts as the same; the hand-down
	// deletes the stores' copies, off sale by the head office or not
	st, err := a.HQArchiveItems(ctx, boss, c.boss, []int64{plain, third, plain})
	noErr(t, err)
	if len(st.IDs) != 2 || st.Same != 0 || st.Names[0] != "剁椒鱼头" {
		t.Fatalf("stopped: %+v", st)
	}
	st, err = a.HQArchiveItems(ctx, boss, c.boss, []int64{plain})
	noErr(t, err)
	if len(st.IDs) != 0 || st.Same != 1 {
		t.Fatalf("stopped already: %+v", st)
	}
	_, err = a.HQArchiveItems(ctx, c.scope(t, c.login(t, areaName)), c.boss, []int64{plain})
	wantCode(t, err, "FORBIDDEN")
	p, err := a.HQPublishPreview(ctx, boss, app.HQPublishInput{ItemIDs: []int64{plain, third}})
	noErr(t, err)
	if len(p.Lines) != 8 || p.Items != 2 || p.Stores != 4 {
		t.Fatalf("the hand-down deletes 2 goods at 4 stores: %+v", p)
	}
	for _, l := range p.Lines {
		if l.Action != "off" {
			t.Fatalf("only deletes: %+v", l)
		}
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{plain, third}})
	noErr(t, err)
	if x := hqOffState(t, aPlain); !x.archived || x.off || x.published || x.prev != nil {
		t.Fatalf("deleted from the store, its lock gone: %+v", x)
	}
	if x := hqOffState(t, cp(A, must)); !x.published {
		t.Fatal("the must-sell good is still on sale")
	}
	hqClean(t)
}
