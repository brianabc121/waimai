package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Shelf life (§13): batches by expiry, the first to expire goes first, a
// write-off of a named batch takes it, goods back fill the batch they came
// out of, a book below zero has empty batches; near and expired told once a
// day; the batches always add up to the book (KC2).
func TestStockExpiryBatches(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	on, shelf := true, 7
	milk := s.ids["milk"]
	_, err := a.SaveStockItem(ctx, s.branchID, milk, app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml", Expiry: &on}, sys)
	noErr(t, err)
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	loc, _ := time.LoadLocation(tz)
	// one moment for the whole test: the days below and the telling are of the same day
	now := time.Now()
	today := now.In(loc)
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	// ExpiryAlertsAt counts what every store is told, each batch once a store's day (§13). The batches other
	// tests left in their stores are told of here, before this store has one with a date: what is counted
	// below is this store's alone, also when the tests before this one ran before midnight
	_, err = a.ExpiryAlertsAt(ctx, now)
	noErr(t, err)
	receive := func(qty int64, expires, made string) {
		t.Helper()
		amt := qty * 10
		_, err := a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
			{StockItemID: milk, UnitQty: qty * milli, Amount: &amt, ExpiresOn: expires, MadeOn: made}}}, uniq("r"), sys)
		noErr(t, err)
	}
	batches := func(step string, want ...any) []app.StockBatch {
		t.Helper()
		bs, err := a.StockItemBatches(ctx, nil, s.branchID, milk)
		noErr(t, err)
		if len(bs) != len(want)/2 {
			t.Fatalf("%s: %d batches %+v, want %v", step, len(bs), bs, want)
		}
		for i := range bs {
			if bs[i].ExpiresOn != want[2*i].(string) || bs[i].Left != int64(want[2*i+1].(int))*milli {
				t.Fatalf("%s: batch %d is %s %d, want %v", step, i, bs[i].ExpiresOn, bs[i].Left/milli, want)
			}
		}
		s.clean(t, step)
		return bs
	}
	waste := func(qty int64, batch *int64) *app.Waste {
		t.Helper()
		w, err := a.CreateWaste(ctx, nil, s.branchID, app.WasteInput{ReasonID: s.wasteReason(t, "botched"),
			Lines: []app.WasteLineInput{{StockItemID: milk, UnitQty: qty * milli, BatchID: batch}}}, uniq("w"), sys)
		noErr(t, err)
		return w
	}

	receive(1000, day(10), "")
	receive(1000, day(2), "") // came later, expires sooner
	batches("two receipts", day(2), 1000, day(10), 1000)
	waste(300, nil)
	batches("the first to expire goes first", day(2), 700, day(10), 1000)

	ov, err := a.StockOverview(ctx, nil, s.branchID)
	noErr(t, err)
	if ov.Counts["near"] != 1 || len(ov.Expiring) != 1 || ov.Expiring[0].Days != 2 || ov.Expiring[0].Status != "near" ||
		ov.Expiring[0].Left != 700*milli || ov.Expiring[0].DocNo == "" {
		t.Fatalf("near: %v %+v", ov.Counts, ov.Expiring)
	}

	// kept 7 days: made 5 days ago → 2 days left; nothing written → 7
	_, err = a.SaveStockItem(ctx, s.branchID, milk, app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml", Expiry: &on,
		ShelfDays: &shelf}, sys)
	noErr(t, err)
	receive(100, "", day(-5))
	receive(100, "", "")
	batches("by the shelf days", day(2), 700, day(2), 100, day(7), 100, day(10), 1000)

	// an expired batch, written off by itself
	receive(50, day(-1), "")
	bs := batches("expired", day(-1), 50, day(2), 700, day(2), 100, day(7), 100, day(10), 1000)
	n, err := a.ExpiryAlertsAt(ctx, now)
	noErr(t, err)
	if n != 2 { // 1 expired (one name), 1 near name (two batches of it)
		t.Fatalf("told %d", n)
	}
	if n, err = a.ExpiryAlertsAt(ctx, now); err != nil || n != 0 {
		t.Fatalf("told again %d %v", n, err)
	}
	ten := bs[4].ID
	waste(200, &ten)
	batches("a named batch", day(-1), 50, day(2), 700, day(2), 100, day(7), 100, day(10), 800)
	w := waste(50, &bs[0].ID)
	batches("the expired one written off", day(2), 700, day(2), 100, day(7), 100, day(10), 800)
	_, err = a.UndoWaste(ctx, nil, s.branchID, w.ID, sys)
	noErr(t, err)
	batches("back where it came from", day(-1), 50, day(2), 700, day(2), 100, day(7), 100, day(10), 800)

	// below zero: every batch empty; goods in fill a new one with what the
	// book has
	waste(2000, nil)
	if q, _ := s.level(t, "milk"); q != -250*milli {
		t.Fatalf("the book %d", q)
	}
	batches("below zero")
	receive(1000, day(30), "")
	batches("in again", day(30), 750)

	// off: the batches go; on again: the book in one of no date
	off := false
	_, err = a.SaveStockItem(ctx, s.branchID, milk, app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml", Expiry: &off}, sys)
	noErr(t, err)
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_batches WHERE stock_item_id=$1`, milk).Scan(&left))
	if left != 0 {
		t.Fatalf("%d batches left of an item not kept by its expiry", left)
	}
	_, err = a.SaveStockItem(ctx, s.branchID, milk, app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml", Expiry: &on}, sys)
	noErr(t, err)
	batches("on again", "", 750)
	// written without the setting: it stays on
	_, err = a.SaveStockItem(ctx, s.branchID, milk, app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml"}, sys)
	noErr(t, err)
	batches("left as it was", "", 750)
}
