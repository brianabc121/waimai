package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func itemState(t *testing.T, id int64) (published, soldOut, archived bool) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT published, sold_out, archived FROM menu_items WHERE id=$1`, id).
		Scan(&published, &soldOut, &archived))
	return
}

func skipsOf(r *app.BulkResult) map[int64]string {
	out := map[int64]string{}
	for _, s := range r.Skipped {
		out[s.ID] = s.Why
	}
	return out
}

// Bulk on and off sale (docs/BULK_OFFSALE_DESIGN.md §4.3, §4.4, §5): one
// transaction, every good done or skipped with its reason, the same rules
// for the store and the platform; deleted goods listed with who and when and
// brought back off sale.
func TestBulkItems(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	owner := ownerOf(t, c.branchID)

	// two head office goods at the first store: one every store must sell
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	in := app.HQItemInput{CategoryID: cat, Code: "H1", Name: "黄牛肉", Price: 38000, PickupAvailable: true,
		Scope: app.HQItemScope{All: true}, MustSell: true}
	mustHQ, err := a.HQSaveItem(ctx, boss, c.boss, 0, in)
	noErr(t, err)
	in.Code, in.Name, in.MustSell = "H2", "米粉", false
	plainHQ, err := a.HQSaveItem(ctx, boss, c.boss, 0, in)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	must, plain := hqCopy(t, c.branchID, mustHQ).ID, hqCopy(t, c.branchID, plainHQ).ID
	if p, _, _ := itemState(t, must); !p {
		t.Fatal("a handed-down good is on sale")
	}
	other := newStore(t, true)

	// 下架: the must-sell good is skipped, the others go off sale; another
	// store's good is not found here
	r, err := a.BulkItems(ctx, c.branchID, []int64{c.chicken, c.tea, must, plain, other.tea, c.tea}, "unpublish", owner)
	noErr(t, err)
	if r.Changed != 3 || r.Same != 0 || len(r.Skipped) != 2 || skipsOf(r)[must] != "hq_must_sell" || skipsOf(r)[other.tea] != "gone" {
		t.Fatalf("unpublish: %+v", r)
	}
	if r.Skipped[0].ID != must || r.Skipped[0].Name != "黄牛肉" || r.Skipped[0].Code != "H1" {
		t.Fatalf("a skip names the good: %+v", r.Skipped[0])
	}
	if p, _, _ := itemState(t, c.chicken); p {
		t.Fatal("chicken is off sale")
	}
	if p, _, _ := itemState(t, other.tea); !p {
		t.Fatal("another store's good is untouched")
	}
	// again: those off sale already are the same, not skipped
	r, err = a.BulkItems(ctx, c.branchID, []int64{c.chicken, c.tea, c.water}, "unpublish", owner)
	noErr(t, err)
	if r.Changed != 1 || r.Same != 2 || len(r.Skipped) != 0 {
		t.Fatalf("unpublish again: %+v", r)
	}
	// 上架 brings them back
	r, err = a.BulkItems(ctx, c.branchID, []int64{c.chicken, c.tea, c.water, plain, must}, "publish", owner)
	noErr(t, err)
	if r.Changed != 4 || r.Same != 1 {
		t.Fatalf("publish: %+v", r)
	}
	// 售罄 / 恢复供应 reach the head office's goods too
	r, err = a.BulkItems(ctx, c.branchID, []int64{must, plain, c.water}, "sold_out", owner)
	noErr(t, err)
	if r.Changed != 3 {
		t.Fatalf("sold out: %+v", r)
	}
	if _, s, _ := itemState(t, must); !s {
		t.Fatal("a must-sell good can sell out")
	}
	r, err = a.BulkItems(ctx, c.branchID, []int64{must, plain, c.water, c.chicken}, "in_stock", owner)
	noErr(t, err)
	if r.Changed != 3 || r.Same != 1 {
		t.Fatalf("in stock: %+v", r)
	}

	// 删除: the head office's goods are skipped; the store's own keep who and when
	var ownCat int64
	noErr(t, a.DB.QueryRow(ctx, `UPDATE menu_items SET code='W1' WHERE id=$1 RETURNING category_id`, c.water).Scan(&ownCat))
	r, err = a.BulkItems(ctx, c.branchID, []int64{c.water, c.tea, must, plain}, "archive", owner)
	noErr(t, err)
	if r.Changed != 2 || skipsOf(r)[must] != "hq_item" || skipsOf(r)[plain] != "hq_item" {
		t.Fatalf("archive: %+v", r)
	}
	// a deleted good cannot be put on sale: it is gone
	r, err = a.BulkItems(ctx, c.branchID, []int64{c.water}, "publish", owner)
	noErr(t, err)
	if r.Changed != 0 || skipsOf(r)[c.water] != "gone" {
		t.Fatalf("publish a deleted good: %+v", r)
	}
	del, err := a.DeletedItems(ctx, c.branchID)
	noErr(t, err)
	if len(del) != 2 || del[0].By != "Owner" || del[0].ByPlatform || del[0].At == nil {
		t.Fatalf("deleted: %+v", del)
	}

	// another good takes W1 meanwhile: water comes back only once it is free
	w2, err := a.SaveItem(ctx, c.branchID, 0, app.ItemInput{CategoryID: ownCat, Code: "w1", Name: "new water", Price: 3500, Published: true, PickupAvailable: true})
	noErr(t, err)
	r, err = a.BulkItems(ctx, c.branchID, []int64{c.water, c.tea, c.chicken, must}, "restore", owner)
	noErr(t, err)
	if r.Changed != 1 || r.Same != 2 || len(r.Skipped) != 1 || r.Skipped[0].Why != "code_taken" || r.Skipped[0].Other != "new water" {
		t.Fatalf("restore: %+v", r)
	}
	if p, _, ar := itemState(t, c.tea); p || ar {
		t.Fatal("a good brought back is off sale (已下架)")
	}
	noErr(t, a.PatchItem(ctx, c.branchID, w2, app.ItemPatch{Archived: &yesB}, owner))
	r, err = a.BulkItems(ctx, c.branchID, []int64{c.water, w2}, "restore", owner)
	noErr(t, err)
	if r.Changed != 1 || len(r.Skipped) != 1 || r.Skipped[0].ID != w2 || r.Skipped[0].Other != "water" {
		t.Fatalf("two deleted goods with one code: the first comes back: %+v", r)
	}

	// the platform: the same function, its own audit, who deleted is "the platform"
	admin := adminActor(t)
	ar, err := a.AdminBulkItems(ctx, admin, c.branchID, []int64{c.tea, c.chicken}, "archive")
	noErr(t, err)
	if ar.Changed != 2 {
		t.Fatalf("admin archive: %+v", ar)
	}
	del, err = a.DeletedItems(ctx, c.branchID)
	noErr(t, err)
	if len(del) != 3 || !del[0].ByPlatform || del[0].By != "" {
		t.Fatalf("deleted by the platform: %+v", del)
	}
	for _, d := range del {
		if d.ID == must || d.ID == plain {
			t.Fatal("the head office's goods are not under 已删除")
		}
	}
	_, err = a.AdminBulkItems(ctx, admin, c.branchID, []int64{c.tea}, "explode")
	wantCode(t, err, "VALIDATION")
	many := make([]int64, app.BulkMax+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	_, err = a.BulkItems(ctx, c.branchID, many, "publish", owner)
	wantCode(t, err, "VALIDATION")

	// one log line for each request, with what was skipped
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE branch_id=$1 AND action LIKE 'item.bulk_%'`, c.branchID).Scan(&n))
	if n != 9 {
		t.Fatalf("want 9 bulk audit entries, got %d", n)
	}

	// a single delete keeps who and when too; a single restore is off sale
	noErr(t, a.PatchItem(ctx, c.branchID, c.limited, app.ItemPatch{Archived: &yesB}, owner))
	del, err = a.DeletedItems(ctx, c.branchID)
	noErr(t, err)
	if del[0].ID != c.limited || del[0].By != "Owner" {
		t.Fatalf("single delete: %+v", del[0])
	}
	noErr(t, a.PatchItem(ctx, c.branchID, c.limited, app.ItemPatch{Archived: &noB}, owner))
	if p, _, ar := itemState(t, c.limited); p || ar {
		t.Fatal("a single restore is off sale")
	}
	var at *string
	noErr(t, a.DB.QueryRow(ctx, `SELECT archived_at::text FROM menu_items WHERE id=$1`, c.limited).Scan(&at))
	if at != nil {
		t.Fatal("a restored good has no delete time")
	}
}

var yesB, noB = true, false
