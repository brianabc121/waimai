package app_test

import (
	"context"
	"strings"
	"testing"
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
