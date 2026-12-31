package app_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/app"
)

// Runs after the other tests of the package (files go in name order) over
// every order they made — placed, by staff, at tables, with add-ons, voids,
// refunds, discounts at checkout, coupons and dish promotions — and checks
// each against docs/PRICING_CHECK.md §2, replay included. A test that adds a
// new way to change an order's money is checked here without more code.
func TestPricingCheckOverAllOrders(t *testing.T) {
	need(t)
	n, broken, err := testApp.CheckAllOrderMoney(context.Background(), pkgStart)
	noErr(t, err)
	for id, bad := range broken {
		t.Errorf("order %d:\n  %s", id, strings.Join(bad, "\n  "))
	}
	if n < 50 {
		t.Errorf("only %d orders to check: run the whole package", n)
	}
	t.Logf("%d orders checked, %d broken", n, len(broken))
}

// The bill of every store read page by page: the sums on a page are what the
// whole file's rows add up to, and the pages one after another are its rows
// (docs/MERCHANT_PERF_DESIGN.md SD9) — with services, parcels, orders of
// delivery platforms and platform fees, whatever the other tests made.
func TestBillPagesOverAllStores(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	defer app.SetBillPage(7)()
	from, to := time.Now().AddDate(0, 0, -300).Format(time.DateOnly), time.Now().AddDate(0, 0, 60).Format(time.DateOnly)
	rows, err := a.DB.Query(ctx, `(SELECT branch_id FROM orders WHERE service_type <> 'dine_in' GROUP BY 1 ORDER BY count(*) DESC LIMIT 25)
		UNION (SELECT branch_id FROM orders WHERE kind <> 'goods' GROUP BY 1 ORDER BY count(*) DESC LIMIT 25)
		UNION (SELECT branch_id FROM orders WHERE order_type = 'platform' GROUP BY 1 ORDER BY count(*) DESC LIMIT 25)
		UNION (SELECT o.branch_id FROM order_fees f JOIN orders o ON o.id = f.order_id GROUP BY 1 ORDER BY count(*) DESC LIMIT 25)`)
	noErr(t, err)
	stores, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	noErr(t, err)
	orders := 0
	for _, id := range stores {
		file, err := a.BillsFile(ctx, id, nil, from, to, "")
		noErr(t, err)
		orders += len(file.Orders)
		var all []app.BillOrder
		for page := 1; ; page++ {
			l, err := a.BillsPage(ctx, id, nil, from, to, "", page)
			noErr(t, err)
			if !reflect.DeepEqual(l.Sum, file.Sum) || l.Count != file.Count || l.Done != file.Done {
				t.Fatalf("store %d page %d: %d of %d, %+v\nthe file: %d of %d, %+v", id, page, l.Done, l.Count, l.Sum, file.Done, file.Count, file.Sum)
			}
			if all = append(all, l.Orders...); len(l.Orders) < l.Size {
				break
			}
		}
		if len(all) != len(file.Orders) || len(all) > 0 && !reflect.DeepEqual(all, file.Orders) {
			t.Fatalf("store %d: the pages have %d orders, the file %d, or others", id, len(all), len(file.Orders))
		}
	}
	t.Logf("%d orders of %d stores", orders, len(stores))
}

// The store-credit books as a whole (docs/PRICING_CHECK.md §2, W1 and W2).
func TestWalletCheckOverAll(t *testing.T) {
	need(t)
	bad, err := testApp.CheckWallet(context.Background())
	noErr(t, err)
	if len(bad) > 0 {
		t.Errorf("wallet:\n  %s", strings.Join(bad, "\n  "))
	}
}

// The check of the books looks at many orders at once: it must say of each
// what it says of that order alone (docs/RECOMPUTE_DESIGN.md CF7).
func TestBooksTogetherAsAlone(t *testing.T) {
	need(t)
	booksTogetherAsAlone(t)
}

// What is kept of every member is what their orders say
// (docs/RECOMPUTE_DESIGN.md CF8).
func TestMemberTotalsOverAll(t *testing.T) {
	need(t)
	memberTotalsOverAll(t)
}

// The months of the merchants' fee books that are over, kept, and the
// stores' ledgers read by store (docs/RECOMPUTE_DESIGN.md CF5, CF9).
func TestFeeMonthsOverAll(t *testing.T) {
	need(t)
	feeMonthsOverAll(t)
	storeLedgersOverAll(t)
}

// The stores read together for the head office are what they are alone
// (docs/RECOMPUTE_DESIGN.md CF12, rule LS6).
func TestHQStoresOverAll(t *testing.T) {
	need(t)
	hqTogetherAsAlone(t)
}

// Every store's books that the tests of the package moved (docs/PRICING_CHECK.md
// §2.2g, KC1–KC5): the sums, the worth of a book, and the replay.
func TestStockCheckOverAll(t *testing.T) {
	need(t)
	ctx := context.Background()
	rows, err := testApp.DB.Query(ctx, `SELECT DISTINCT branch_id FROM stock_moves WHERE created_at >= $1`, pkgStart)
	noErr(t, err)
	var branches []int64
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		branches = append(branches, id)
	}
	rows.Close()
	broken, err := testApp.CheckAllStock(ctx, branches)
	noErr(t, err)
	for id, bad := range broken {
		t.Errorf("store %d:\n  %s", id, strings.Join(bad, "\n  "))
	}
	t.Logf("%d stores' books checked, %d broken", len(branches), len(broken))
}

// Every store's copies of head office goods the tests of the package handed
// down (docs/PRICING_CHECK.md §2.2h, LS1): each sells at its own price or the
// plan price, its own price is allowed, and the plan price is what the last
// hand-down worked out.
func TestHQPricesOverAll(t *testing.T) {
	need(t)
	bad, err := testApp.CheckHQPrices(context.Background())
	noErr(t, err)
	if len(bad) > 0 {
		t.Errorf("head office goods:\n  %s", strings.Join(bad, "\n  "))
	}
}
