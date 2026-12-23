package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/orderno"
)

// Every order gets its platform-wide order number when it is made
// (docs/ORDER_NO_DESIGN.md §4): 20 digits, the store's local time to the
// second, a right check digit, never the same twice and never changed.
func TestOrderNoGiven(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o1 := s.place(t, "pickup", s.cart())
	o2 := s.place(t, "delivery", s.cart())
	checked(t, "two orders with numbers", o1.ID)
	for _, o := range []string{o1.OrderNo, o2.OrderNo} {
		if !orderno.Valid(o) {
			t.Fatalf("order number %q", o)
		}
	}
	if o1.OrderNo == o2.OrderNo {
		t.Fatalf("two orders, one number: %s", o1.OrderNo)
	}

	// the time is the store's own clock, not the server's or UTC (§4.2)
	var tz string
	var created time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT b.timezone, o.created_at FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.id = $1`, o1.ID).Scan(&tz, &created))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	if want := created.In(loc).Format("20060102150405"); o1.OrderNo[:14] != want {
		t.Fatalf("order number %s, made at %s in %s", o1.OrderNo, want, tz)
	}
	// a store on another clock: the same moment is another hour
	_, err = a.DB.Exec(ctx, `UPDATE branches SET timezone = 'Asia/Bangkok' WHERE id = $1`, s.branchID)
	noErr(t, err)
	o3 := s.place(t, "pickup", s.cart())
	noErr(t, a.DB.QueryRow(ctx, `SELECT created_at FROM orders WHERE id = $1`, o3.ID).Scan(&created))
	bkk, _ := time.LoadLocation("Asia/Bangkok")
	if want := created.In(bkk).Format("20060102150405"); o3.OrderNo[:14] != want {
		t.Fatalf("order number %s, made at %s in Bangkok", o3.OrderNo, want)
	}

	// it never changes, and other changes to the order go on as before
	_, err = a.DB.Exec(ctx, `UPDATE orders SET order_no = $2 WHERE id = $1`, o1.ID, o2.OrderNo)
	if err == nil {
		t.Fatal("an order number was changed")
	}
	_, err = a.DB.Exec(ctx, `UPDATE orders SET note = 'x' WHERE id = $1`, o1.ID)
	noErr(t, err)
	// the database's check digit is the same as the pages' and the server's
	var right, wrongOK int
	wrong := o1.OrderNo[:19] + string('0'+(o1.OrderNo[19]-'0'+1)%10)
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_no_check($1), order_no_check($2)`, o1.OrderNo, wrong).Scan(&right, &wrongOK))
	if right != 0 || wrongOK == 0 || orderno.Valid(wrong) {
		t.Fatalf("check of %s: %d; of %s: %d", o1.OrderNo, right, wrong, wrongOK)
	}
}

// Staff find an order of their own store by its number or its last 6 digits
// (§4.6); a number with a wrong check digit is not looked up, another store's
// order is never found, and a tail only looks back 31 days.
func TestOrderNoLookup(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o1 := s.place(t, "pickup", s.cart())
	old := s.place(t, "pickup", s.cart())
	_, err := a.DB.Exec(ctx, `UPDATE orders SET created_at = created_at - interval '40 days' WHERE id = $1`, old.ID)
	noErr(t, err)

	hits, err := a.LookupOrderNo(ctx, s.branchID, orderno.Format(o1.OrderNo))
	noErr(t, err)
	if len(hits) != 1 || hits[0].ID != o1.ID || hits[0].PublicNo != o1.PublicNo || hits[0].OrderNo != o1.OrderNo {
		t.Fatalf("whole number: %+v", hits)
	}
	hits, err = a.LookupOrderNo(ctx, s.branchID, o1.OrderNo[14:])
	noErr(t, err)
	if len(hits) != 1 || hits[0].ID != o1.ID {
		t.Fatalf("tail: %+v", hits)
	}
	// the last digit wrong: "please check it", nothing looked up
	wrong := o1.OrderNo[:19] + string('0'+(o1.OrderNo[19]-'0'+1)%10)
	_, err = a.LookupOrderNo(ctx, s.branchID, wrong)
	wantCode(t, err, "ORDER_NO_WRONG")
	// a whole number finds an order of any day; its tail only the last 31 days'
	hits, err = a.LookupOrderNo(ctx, s.branchID, old.OrderNo)
	noErr(t, err)
	if len(hits) != 1 || hits[0].ID != old.ID {
		t.Fatalf("whole number of an old order: %+v", hits)
	}
	hits, err = a.LookupOrderNo(ctx, s.branchID, old.OrderNo[14:])
	noErr(t, err)
	if len(hits) != 0 {
		t.Fatalf("tail of an order 40 days old: %+v", hits)
	}
	// the store's own numbers are not order numbers
	hits, err = a.LookupOrderNo(ctx, s.branchID, o1.PublicNo)
	noErr(t, err)
	if len(hits) != 0 {
		t.Fatalf("store number: %+v", hits)
	}
	// another store sees nothing of it
	other := newStore(t, true)
	for _, q := range []string{o1.OrderNo, o1.OrderNo[14:]} {
		hits, err = a.LookupOrderNo(ctx, other.branchID, q)
		noErr(t, err)
		if len(hits) != 0 {
			t.Fatalf("another store found %s: %+v", q, hits)
		}
	}
}

// A customer finds their order in "my orders" by its number, typed with the
// spaces or not, or by its tail; the list shows the number (§6.1).
func TestOrderNoCustomerSearch(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	o := s.placeFor(t, phone, "pickup", nil)
	s.placeFor(t, phone, "pickup", nil)
	for _, q := range []string{o.OrderNo, orderno.Format(o.OrderNo), o.OrderNo[14:]} {
		page, err := a.CustomerOrders(ctx, cust, "all", q, 0)
		noErr(t, err)
		if len(page.Orders) != 1 || page.Orders[0].OrderNo != o.OrderNo {
			t.Fatalf("search %q: %+v", q, page.Orders)
		}
	}
	wrong := o.OrderNo[:19] + string('0'+(o.OrderNo[19]-'0'+1)%10)
	page, err := a.CustomerOrders(ctx, cust, "all", wrong, 0)
	noErr(t, err)
	if len(page.Orders) != 0 {
		t.Fatalf("a wrong number found %+v", page.Orders)
	}
	// someone else's number finds nothing of theirs
	other, _ := customer(t)
	page, err = a.CustomerOrders(ctx, other, "all", o.OrderNo, 0)
	noErr(t, err)
	if len(page.Orders) != 0 {
		t.Fatalf("another customer found %+v", page.Orders)
	}
}

// The balance ledger's "find by order" box takes the order number, with its
// spaces or not (docs/ORDER_NO_DESIGN.md §6.3): the store's number is the
// same at every store, the order number names the one order. Read only: the
// refund to the balance is how an order gets rows in the ledger.
func TestOrderNoLedgerSearch(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}}, false, nil)
	noErr(t, err)
	o = finishPickup(t, o, s.staff)
	_, _, err = a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "x",
		ToCredit: true, Consent: "in_person", Amount: i64(5000)}, s.staff)
	noErr(t, err)
	checked(t, "refund to the balance", o.ID)
	walletClean(t)

	rows := func(branch int64, q string) []app.LedgerRow {
		t.Helper()
		l, err := a.WalletLedger(ctx, app.LedgerFilter{BranchID: branch, Order: q})
		noErr(t, err)
		return l.Rows
	}
	whole := rows(s.branchID, o.PublicNo)
	if len(whole) == 0 {
		t.Fatal("the refund's rows by the store's number")
	}
	for _, q := range []string{o.OrderNo, orderno.Format(o.OrderNo), " " + o.OrderNo[:8] + "-" + o.OrderNo[8:] + " ", fmt.Sprint(o.ID)} {
		for _, branch := range []int64{s.branchID, 0} { // the store's page and the platform's
			got := rows(branch, q)
			if branch == 0 {
				// the platform's page lists the platform's fee of the order too
				// (docs/PLATFORM_FEE_DESIGN.md §13.1); a store reads its fees
				// on a page of their own
				got = slices.DeleteFunc(got, func(r app.LedgerRow) bool { return strings.HasPrefix(r.Kind, "fee_") })
			}
			if len(got) != len(whole) {
				t.Fatalf("by %q at %d: %d rows, want %d", q, branch, len(got), len(whole))
			}
			for _, r := range got {
				if r.OrderID != o.ID || r.OrderNo != o.OrderNo || r.PublicNo != o.PublicNo {
					t.Fatalf("by %q: a row of another order or without its number: %+v", q, r)
				}
			}
		}
	}
	wrong := o.OrderNo[:19] + string('0'+(o.OrderNo[19]-'0'+1)%10)
	if got := rows(0, wrong); len(got) != 0 {
		t.Fatalf("a wrong check digit: %d rows", len(got))
	}
}
