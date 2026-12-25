package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/PRICING_CHECK.md §4 S81 (rule LS6, docs/RECOMPUTE_DESIGN.md CF12):
// the head office reads its stores together, each by its own clock. One
// store is in Manila, one in New York (12 hours behind in May); the home is
// opened on Wednesday 13 May 2026 at 17:30 UTC, which is 01:30 on Thursday
// 14 May in Manila and 13:30 on the 13th in New York. Every figure is worked
// out by hand in the document.
func TestPricingSampleS81_HQStoresTogether(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	m, ny := c.branchID, c.b2
	for _, id := range []int64{m, ny} {
		_, err := a.SaveSettings(ctx, id, app.SettingsInput{Name: uniq("S"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
			OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
	}
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone='America/New_York' WHERE id=$1`, ny)
	noErr(t, err)
	cat, err := a.SaveCategory(ctx, ny, 0, app.CategoryInput{Name: "C"})
	noErr(t, err)
	bagel, err := a.SaveItem(ctx, ny, 0, app.ItemInput{Name: "贝果", Price: 5000, CategoryID: cat, Published: true})
	noErr(t, err)

	// a table of n goods, paid at the moment said
	table := func(store int64, name, pay string, item int64, n int, want int64, at string) *app.Order {
		t.Helper()
		tbl, err := a.SaveTable(ctx, store, 0, app.TableInput{Name: name, Active: true})
		noErr(t, err)
		bill, err := a.OpenTable(ctx, tbl, 1, nil, c.staff)
		noErr(t, err)
		bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: item, Qty: n}), c.staff)
		noErr(t, err)
		bill = finishKitchen(t, bill)
		bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{PayType: pay, AmountReceived: bill.Order.Totals.Total,
			ExpectedManifest: bill.Order.ManifestVersion}, c.staff)
		noErr(t, err)
		if bill.Order.Totals.Total != want {
			t.Fatalf("%s: %d, hand-worked %d", name, bill.Order.Totals.Total, want)
		}
		checked(t, "S81 "+name, bill.Order.ID)
		_, err = a.DB.Exec(ctx, `UPDATE orders SET paid_at=$2 WHERE id=$1`, bill.Order.ID, at)
		noErr(t, err)
		return bill.Order
	}
	// Manila, water 30.00
	table(m, "M1", "cash", c.water, 3, 9000, "2026-05-13T16:10:00Z")       // Thursday 00:10
	table(m, "M2", "cash", c.water, 2, 6000, "2026-05-13T15:50:00Z")       // Wednesday 23:50
	table(m, "M3", "cash", c.water, 4, 12000, "2026-05-06T16:20:00Z")      // the Thursday before, 00:20
	table(m, "M4", "cash", c.water, 5, 15000, "2026-05-06T17:40:00Z")      // the Thursday before, 01:40: later than 01:30
	table(ny, "N1", "card", bagel, 1, 5000, "2026-05-13T03:50:00Z")        // Tuesday 23:50
	n2 := table(ny, "N2", "cash", bagel, 3, 15000, "2026-05-13T04:10:00Z") // Wednesday 00:10
	table(ny, "N3", "card", bagel, 2, 10000, "2026-05-13T16:10:00Z")       // Wednesday 12:10
	table(ny, "N4", "cash", bagel, 8, 40000, "2026-04-08T12:00:00Z")       // Wednesday 8 April 08:00
	table(ny, "N5", "cash", bagel, 4, 20000, "2026-05-06T10:00:00Z")       // the Wednesday before, 06:00
	table(ny, "N6", "cash", bagel, 1, 5000, "2026-05-01T03:30:00Z")        // Thursday 30 April 23:30
	// one bagel of N2 given back on the Wednesday in cash: 50.00
	_, _, err = a.Refund(ctx, n2.ID, app.RefundInput{Lines: refundLines(itemByName(n2, "贝果").ID, 1), Method: "现金", Reason: "凉了"}, c.staff)
	noErr(t, err)
	checked(t, "S81 N2 退一个", n2.ID)
	tamper(t, `UPDATE order_refunds SET created_at='2026-05-13T05:00:00Z' WHERE order_id=$1`, n2.ID)

	now, err := time.Parse(time.RFC3339, "2026-05-13T17:30:00Z")
	noErr(t, err)
	type line struct {
		from, to                    string
		sales, refunds, avg, change int64
		orders, refundCount         int
	}
	const none = int64(1 << 40) // no change shown
	home := func(period string, wm, wny line, total, back, change int64, orders int) {
		t.Helper()
		ov, err := a.HQOverviewOf(ctx, boss, c.boss, period, 0, now)
		noErr(t, err)
		if len(ov.Stores) != 2 || len(ov.Totals) != 1 {
			t.Fatalf("%s: %+v", period, ov)
		}
		bp := func(v *int64) int64 {
			if v == nil {
				return none
			}
			return *v
		}
		for i, want := range []line{wm, wny} {
			d := ov.Stores[i]
			if got := (line{d.From, d.To, d.Sales, d.Refunds, d.Avg, bp(d.ChangeBP), d.Orders, d.RefundCount}); got != want {
				t.Errorf("%s, store %d: %+v, hand-worked %+v", period, i, got, want)
			}
			// and it is what the store's own page says of those days
			r, err := a.Reconciliation(ctx, d.BranchID, nil, d.From, d.To)
			noErr(t, err)
			if r.Total != d.Sales || r.Count != d.Orders || r.Refunds.Total != d.Refunds {
				t.Errorf("%s, store %d: %+v, its own page %d/%d/%d", period, i, d, r.Total, r.Count, r.Refunds.Total)
			}
		}
		if x := ov.Totals[0]; x.Sales != total || x.Refunds != back || x.Orders != orders || bp(x.ChangeBP) != change {
			t.Errorf("%s together: %+v (change %d), hand-worked %d, %d back, %d orders, change %d", period, x, bp(x.ChangeBP), total, back, orders, change)
		}
	}
	home("today",
		line{"2026-05-14", "2026-05-14", 9000, 0, 9000, -2500, 1, 0},
		line{"2026-05-13", "2026-05-13", 25000, 5000, 12500, 2500, 2, 1}, 34000, 5000, 625, 3)
	home("yesterday",
		line{"2026-05-13", "2026-05-13", 6000, 0, 6000, none, 1, 0},
		line{"2026-05-12", "2026-05-12", 5000, 0, 5000, none, 1, 0}, 11000, 0, none, 2)
	home("week",
		line{"2026-05-11", "2026-05-14", 15000, 0, 7500, 2500, 2, 0},
		line{"2026-05-11", "2026-05-13", 30000, 5000, 10000, 5000, 3, 1}, 45000, 5000, 4062, 5)
	home("month",
		line{"2026-05-01", "2026-05-14", 42000, 0, 10500, none, 4, 0},
		line{"2026-05-01", "2026-05-13", 50000, 5000, 12500, 2500, 4, 1}, 92000, 5000, 13000, 8)

	// the finance page and the sales report over the 13th, each store's own
	fin, err := a.HQFinanceOf(ctx, boss, 0, nil, "2026-05-13", "2026-05-13")
	noErr(t, err)
	if x, y, z := fin.Stores[0].Recon, fin.Stores[1].Recon, fin.Sums[0].Recon; x.Total != 6000 || x.Net != 6000 || x.Count != 1 ||
		y.Total != 25000 || y.Refunds != 5000 || y.Net != 20000 || y.Count != 2 || z.Total != 31000 || z.Net != 26000 || z.Count != 3 {
		t.Errorf("finance on the 13th: %+v, %+v, together %+v; hand-worked 60.00, 250.00 − 50.00, 310.00 − 50.00", x, y, z)
	}
	rep, err := a.HQSalesOf(ctx, boss, 0, nil, "2026-05-13", "2026-05-13", "", 0)
	noErr(t, err)
	// goods: 2 waters at 30.00; bagels 3 + 2 = 5 at 50.00 (one paid for and
	// given back is a refund, it does not change what was sold)
	if len(rep.Items) != 2 || rep.Items[0].Name != "贝果" || rep.Items[0].Qty != 5 || rep.Items[0].Amount != 25000 ||
		rep.Items[1].ItemID != c.water || rep.Items[1].Qty != 2 || rep.Items[1].Amount != 6000 || rep.Sums[0].Recon.Total != 31000 {
		t.Errorf("sold on the 13th: %+v, %+v", rep.Items, rep.Sums)
	}
	bad, err := a.CheckHQViews(ctx, []int64{m, ny}, "2026-05-01", "2026-05-14")
	noErr(t, err)
	if len(bad) > 0 {
		t.Errorf("LS6:\n  %s", strings.Join(bad, "\n  "))
	}
}

// hqTogetherAsAlone reads the stores that the tests of the package used most
// ways of paying, giving and taking back in, all in one go as the head office
// does, and holds each against its own reconciliation and bill, to the cent
// (LS6). They are stores of many merchants: what is asked is whether a store
// read among others is what it is alone.
func hqTogetherAsAlone(t *testing.T) {
	t.Helper()
	a, ctx := testApp, context.Background()
	var ids []int64
	var from, to string
	noErr(t, a.DB.QueryRow(ctx, `WITH s AS (
			SELECT o.branch_id, count(DISTINCT (o.pay_type, o.order_type, o.kind, o.service_type, o.acceptance_status, o.credit_paid > 0,
				o.stored_principal_paid > 0, o.pack_paid > 0, o.topup_cash > 0, o.short_waived > 0, o.fail_kept > 0, o.discount > 0,
				o.platform_subsidy > 0, o.cash_round <> 0)) AS n FROM orders o WHERE o.payment_status = 'paid' GROUP BY 1
			UNION ALL SELECT branch_id, 3 FROM topups WHERE status IN ('paid', 'revoked') GROUP BY 1
			UNION ALL SELECT branch_id, 3 FROM order_refunds GROUP BY 1
			UNION ALL SELECT branch_id, 9 FROM wallet_journals WHERE kind IN ('change_in', 'change_revoke') GROUP BY 1
			UNION ALL SELECT branch_id, 9 FROM payment_checks WHERE status = 'problem' GROUP BY 1
			UNION ALL SELECT o.branch_id, 9 FROM order_discounts d JOIN orders o ON o.id = d.order_id WHERE d.hq_funded GROUP BY 1)
		SELECT array_agg(branch_id ORDER BY branch_id), (now() - interval '40 days')::date::text, (now() + interval '1 day')::date::text
		FROM (SELECT branch_id FROM s WHERE branch_id IS NOT NULL GROUP BY 1 ORDER BY sum(n) DESC, 1 LIMIT 120) x`).Scan(&ids, &from, &to))
	bad, err := a.CheckHQViews(ctx, ids, from, to)
	noErr(t, err)
	if len(bad) > 0 {
		t.Errorf("LS6, %d stores together:\n  %s", len(ids), strings.Join(bad, "\n  "))
	}
	t.Logf("%d stores read together, %d differences", len(ids), len(bad))
}
