package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// tableChain is a table served and paid: one tea 69.00, 5% service 3.45,
// 12% tax on top of both 8.69, 81.14 in all; a tenth off when it pays.
func tableChain(t *testing.T) {
	t.Helper()
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	tableID, _ := s.table(t, "Z1")
	bill, err := a.OpenTable(ctx, tableID, 1, nil, s.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "qr", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 1}), app.Actor{Type: "guest"})
	noErr(t, err)
	if bill.Order.Totals.Total != 8114 {
		t.Fatalf("a tea at a table: %d, by hand 69.00 + 3.45 + 8.69 = 81.14", bill.Order.Totals.Total)
	}
	checked(t, "ordered at the table", bill.Order.ID)
	for _, it := range bill.Order.Items {
		_, err = a.SetItemStatus(ctx, bill.Order.ID, it.ID, "ready", s.staff)
		noErr(t, err)
	}
	bill, err = a.GetBill(ctx, bill.SessionID)
	noErr(t, err)
	bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{ExpectedManifest: bill.Order.ManifestVersion,
		AmountReceived: 10000, PayType: "cash", Adjust: &app.Adjust{PercentBP: 9000, Reason: "熟客"}}, s.staff)
	noErr(t, err)
	checked(t, "the table paid", bill.Order.ID)
}

// Runs after the other tests of the package (files go in name order), over
// the orders they made: the money ledger and the dish lines' shares must
// agree with the orders (docs/PRICING_REVIEW.md §5.3).
func TestMoneyLedgerOverAllOrders(t *testing.T) {
	need(t)
	ctx := context.Background()
	// CI cuts the package in three by how many tests there are, and each
	// part runs this one: the rare kinds of change (a discount given at the
	// counter) are made here, not left to whichever tests fall in its part
	moneyChain(t)
	tableChain(t)
	rows, err := testApp.DB.Query(ctx, `SELECT o.id, o.total,
		(SELECT COALESCE(sum(e.delta_total), 0) FROM order_money_events e WHERE e.order_id = o.id),
		o.service_charge, o.tax_amount, o.packaging_fee, o.staff_discount,
		(SELECT COALESCE(sum(i.service_share), 0) FROM order_items i WHERE i.order_id = o.id),
		(SELECT COALESCE(sum(i.tax_share), 0) FROM order_items i WHERE i.order_id = o.id),
		(SELECT COALESCE(sum(i.discount_share), 0) FROM order_items i WHERE i.order_id = o.id),
		(SELECT COALESCE(sum(v.value::bigint), 0) FROM order_discounts d, jsonb_each_text(d.per_line) v
			WHERE d.order_id = o.id),
		(SELECT COALESCE(sum(i.service_share + i.tax_share + i.discount_share), 0) FROM order_items i
			WHERE i.order_id = o.id AND i.void_id IS NOT NULL)
		FROM orders o WHERE o.created_at >= $1`, pkgStart)
	noErr(t, err)
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id, total, ledger, svc, tax, pack, staff, lsvc, ltax, ldisc, perLine, voided int64
		noErr(t, rows.Scan(&id, &total, &ledger, &svc, &tax, &pack, &staff, &lsvc, &ltax, &ldisc, &perLine, &voided))
		n++
		if ledger != total {
			t.Errorf("order %d: ledger %d, total %d", id, ledger, total)
		}
		if lsvc != svc {
			t.Errorf("order %d: line service %d, service charge %d", id, lsvc, svc)
		}
		if ltax > tax || (pack == 0 && ltax != tax) {
			t.Errorf("order %d: line tax %d, tax %d (packaging %d)", id, ltax, tax, pack)
		}
		if ldisc != perLine+staff {
			t.Errorf("order %d: line discounts %d, discount rows %d + staff %d", id, ldisc, perLine, staff)
		}
		if voided != 0 {
			t.Errorf("order %d: voided lines keep shares %d", id, voided)
		}
	}
	noErr(t, rows.Err())
	t.Logf("%d orders checked", n)

	// every kind of change was recorded under its own name
	var kinds []string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT array_agg(DISTINCT kind ORDER BY kind) FROM order_money_events
		WHERE created_at >= $1`, pkgStart).Scan(&kinds))
	for _, k := range []string{"placed", "addon", "void", "refund", "adjust", "table", "close"} {
		if !slices.Contains(kinds, k) {
			t.Errorf("no %q rows in the ledger (have %v)", k, kinds)
		}
	}

	// the history an order page shows: one row per change, ending at the total
	var orderID, total int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT o.id, o.total FROM orders o WHERE EXISTS
		(SELECT 1 FROM order_refunds r WHERE r.order_id = o.id) ORDER BY o.id DESC LIMIT 1`).Scan(&orderID, &total))
	evs, err := testApp.OrderMoneyEvents(ctx, orderID)
	noErr(t, err)
	var sum int64
	refunds := 0
	for _, e := range evs {
		sum += e.DeltaTotal
		if e.Kind == "refund" {
			refunds++
		}
	}
	if sum != total || refunds == 0 || evs[len(evs)-1].Total != total {
		t.Errorf("order %d history %+v, total %d", orderID, evs, total)
	}

	// the ledger cannot be changed
	if _, err := testApp.DB.Exec(ctx, `UPDATE order_money_events SET total = 0
		WHERE id = (SELECT max(id) FROM order_money_events)`); err == nil {
		t.Error("ledger row updated")
	}
	if _, err := testApp.DB.Exec(ctx, `DELETE FROM order_money_events
		WHERE id = (SELECT max(id) FROM order_money_events)`); err == nil {
		t.Error("ledger row deleted")
	}
}
