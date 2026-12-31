package app_test

import (
	"context"
	"sync"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// How often an entry was opened is added up and written in one go
// (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP19): nothing is lost with several at
// once, its keeper's own opening is not counted, and nothing is written twice.
func TestOpeningsAddedUp(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	owner := old(t)
	shop, err := c.ypShop(t, owner, nil)
	noErr(t, err)
	other, err := c.ypShop(t, old(t), nil)
	noErr(t, err)
	// an app of its own: what is added up is of the app
	a := app.New(testApp.DB, "test-secret")
	a.KeepPlaza(true)
	open := func(who int64, code string, times int) {
		t.Helper()
		var wg sync.WaitGroup
		for range times {
			wg.Go(func() {
				if _, err := a.YpByCode(ctx, who, code, "zh", nil); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	}
	views := func(code string) (n int) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT views FROM yp_entries WHERE code=$1`, code).Scan(&n))
		return n
	}
	open(0, shop.Code, 12)
	open(old(t), shop.Code, 3)
	open(0, other.Code, 1)
	open(owner, shop.Code, 5)
	if views(shop.Code) != 0 {
		t.Fatal("written before its time")
	}
	noErr(t, a.SaveViews(ctx))
	if views(shop.Code) != 15 || views(other.Code) != 1 {
		t.Fatalf("written: %d and %d", views(shop.Code), views(other.Code))
	}
	noErr(t, a.SaveViews(ctx))
	if views(shop.Code) != 15 {
		t.Fatal("written twice")
	}
	// what could not be written waits for the next
	open(0, shop.Code, 2)
	gone, stop := context.WithCancel(ctx)
	stop()
	if a.SaveViews(gone) == nil {
		t.Fatal("written with nothing to write to")
	}
	noErr(t, a.SaveViews(ctx))
	if views(shop.Code) != 17 {
		t.Fatalf("after a failure: %d", views(shop.Code))
	}
	// with nothing kept each is written at once
	a.KeepPlaza(false)
	open(0, shop.Code, 1)
	if views(shop.Code) != 18 {
		t.Fatalf("not added up: %d", views(shop.Code))
	}
}
