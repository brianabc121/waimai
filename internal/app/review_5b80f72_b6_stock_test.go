package app_test

// Review 5b80f72, batch 6 (stock): settings and suppliers saved in part,
// an opening sent twice, 下架 by stock items of the merchant's own.

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// B06-21: the settings saved with the takeout extras left out keep them.
func TestReviewB6StockSettingsKept(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	was, err := a.InventorySettings(ctx, b.branchID)
	noErr(t, err)
	was.Enabled, was.LeftHint = true, 5
	was.TakeoutExtras = []app.StockPart{{StockItemID: b.ids["milk"], Qty: 10 * milli}}
	_, err = a.SaveInventorySettings(ctx, b.branchID, was, b.oa)
	noErr(t, err)
	was.TakeoutExtras = nil // left out
	got, err := a.SaveInventorySettings(ctx, b.branchID, was, b.oa)
	noErr(t, err)
	if len(got.TakeoutExtras) != 1 || got.TakeoutExtras[0].StockItemID != b.ids["milk"] || got.LeftHint != 5 {
		t.Fatalf("the takeout extras went when left out: %+v", got)
	}
	was.TakeoutExtras = []app.StockPart{} // emptied on purpose
	got, err = a.SaveInventorySettings(ctx, b.branchID, was, b.oa)
	noErr(t, err)
	if len(got.TakeoutExtras) != 0 {
		t.Fatalf("emptied: %+v", got.TakeoutExtras)
	}
}

// B07-6: a supplier whose list is refused is not made (saved again, it was a
// second one of the same name). B07-17: paid on the spot with days left over
// from 月结 saves.
func TestReviewB6SupplierInOneGo(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	name := uniq("供应商")
	count := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM suppliers WHERE name=$1`, name).Scan(&n))
		return
	}
	_, err := a.SaveSupplier(ctx, b.branchID, 0, app.SupplierInput{Name: name, Terms: "month", TermsDays: 30,
		Items: []app.SupplierItemInput{{StockItemID: 999_999_999}}}, b.oa)
	wantCode(t, err, "VALIDATION")
	if n := count(); n != 0 {
		t.Fatalf("a supplier whose list was refused was made: %d", n)
	}
	id, err := a.SaveSupplier(ctx, b.branchID, 0, app.SupplierInput{Name: name, Terms: "cash", TermsDays: 150,
		Items: []app.SupplierItemInput{{StockItemID: b.ids["milk"]}}}, b.oa)
	noErr(t, err)
	if n := count(); n != 1 || id == 0 {
		t.Fatalf("one supplier: %d (%d)", n, id)
	}
}

// B08-13: 下架 by stock items names only the merchant's own; none of them is
// no reason to take goods off.
func TestReviewB6GoodsOffOwnStock(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	_, err := a.GoodsOff(ctx, b.branchID, []int64{b.tea}, []int64{999_999_999, 999_999_999}, b.oa)
	wantCode(t, err, "VALIDATION")
	res, err := a.GoodsOff(ctx, b.branchID, []int64{b.tea}, []int64{b.ids["milk"], b.ids["milk"], 999_999_999}, b.oa)
	noErr(t, err)
	if res.Changed != 1 {
		t.Fatalf("taken off: %+v", res)
	}
	var logged []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT ARRAY(SELECT jsonb_array_elements_text(detail->'stock_item_ids')::bigint) FROM audit_logs
		WHERE branch_id=$1 AND action='item.bulk_unpublish' ORDER BY id DESC LIMIT 1`, b.branchID).Scan(&logged))
	if len(logged) != 1 || logged[0] != b.ids["milk"] {
		t.Fatalf("the log names %v, want only milk", logged)
	}
}

// B06-18: an opening sent twice at once with the same key (a double tap) is
// the one done for both, not a server error or a second count of the stock.
func TestReviewB6OpeningTwice(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sheet := sheetOf(t, openingHead, []any{"t-milk", "", "", "", "", "", "", 10, "盒", 95, "", ""})
	key := uniq("op")
	type res struct {
		r   *app.StockOpening
		err error
	}
	got := make(chan res, 2)
	for range 2 {
		go func() {
			r, err := a.ImportStockOpening(ctx, b.owner, b.branchID, sheet, true, key, b.oa)
			got <- res{r, err}
		}()
	}
	first, again := <-got, <-got
	noErr(t, first.err)
	noErr(t, again.err)
	if first.r.Doc == nil || again.r.Doc == nil || again.r.Doc.ID != first.r.Doc.ID {
		t.Fatalf("the same key, the same opening: %+v %+v", first.r.Doc, again.r.Doc)
	}
	if q, v := b.level(t, "milk"); q != 10000*milli || v != 95000 {
		t.Fatalf("milk %d / %d, want 10,000 ml / 950.00 once", q, v)
	}
	b.clean(t, "an opening sent twice")
}
