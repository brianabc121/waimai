package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The money pages find a day's rows through an index first and then say which
// of them are of the store's day (app.onDays, docs/PERFORMANCE_DESIGN.md P10).
// The answer must be what it was: in every time zone PostgreSQL knows, around
// nights its clocks change and nights they do not, whatever the time zone of
// the connection.
func TestOnDaysIsTheStoresDay(t *testing.T) {
	need(t)
	ctx := context.Background()
	for _, session := range []string{"UTC", "Pacific/Kiritimati", "Etc/GMT+12"} {
		tx, err := testApp.DB.Begin(ctx)
		noErr(t, err)
		_, err = tx.Exec(ctx, `SELECT set_config('timezone', $1, true)`, session)
		noErr(t, err)
		// every 35 minutes of six days around the period, and the moments
		// right at a midnight, of an ordinary order and of a service order
		// booked for that time and placed long before
		const rows = `WITH z AS (SELECT name FROM pg_timezone_names WHERE name !~ '^(posix|right)/'
				AND ($3::text = 'UTC' OR name IN ('Asia/Manila', 'America/Havana', 'Atlantic/Azores', 'Pacific/Kiritimati', 'Etc/GMT+12'))),
			d AS (SELECT * FROM (VALUES ('2025-03-30'::date), ('2025-10-26'), ('2025-11-02')) v(day)),
			ts AS (SELECT z.name, d.day, g.at FROM z CROSS JOIN d CROSS JOIN LATERAL (
				SELECT generate_series(d.day::timestamp AT TIME ZONE 'UTC' - interval '2 days', d.day::timestamp AT TIME ZONE 'UTC' + interval '4 days', '35 minutes') AS at
				UNION ALL SELECT ((d.day + n)::timestamp AT TIME ZONE z.name) + e * interval '1 microsecond'
					FROM generate_series(-1, 2) n, generate_series(-1, 1) e) g),
			o AS (SELECT ts.name AS timezone, ts.day, ts.at, k.kind, CASE WHEN k.kind = 'service' THEN ts.at - interval '20 days' ELSE ts.at END AS created_at,
					CASE WHEN k.kind = 'service' THEN ts.at END AS starts_at
				FROM ts CROSS JOIN (VALUES ('goods'), ('service')) k(kind)),
			b AS (SELECT 0 AS id)`
		for _, days := range []int{0, 1} {
			var n, of, wrong, bill int
			from, to := "o.day", "(o.day + $1::int + $2::int * 0)"
			noErr(t, tx.QueryRow(ctx, rows+` SELECT count(*), count(*) FILTER (WHERE x.old),
					count(*) FILTER (WHERE x.old IS DISTINCT FROM x.new), count(*) FILTER (WHERE x.old IS DISTINCT FROM x.bill)
				FROM (SELECT (o.at AT TIME ZONE o.timezone)::date BETWEEN `+from+` AND `+to+` AS old,
						`+app.OnDays("o.at", "o.timezone", from, to)+` AS new,
						`+app.BillOnDays(from, to)+` AS bill
					FROM (SELECT o.*, o.timezone AS tz FROM o) o JOIN LATERAL (SELECT o.tz AS timezone) b ON true) x`,
				days, 0, session).Scan(&n, &of, &wrong, &bill))
			if wrong != 0 || bill != 0 || of == 0 || of == n {
				t.Errorf("connection in %s, %d days: %d of %d times differ, %d on the bill", session, days+1, wrong, n, bill)
			}
			t.Logf("connection in %s: %d times, %d on the days", session, n, of)
		}
		noErr(t, tx.Rollback(ctx))
	}
}

// Sample S79 (docs/PRICING_CHECK.md): four teas delivered, 161.34 each
// (sample S17), cash on delivery, paid at the first and the last moment of a
// day D and right before and after it. The rider hands the cash of three in,
// one of them a day later. Worked out by hand:
//
//	order  placed and paid             handed in                 given back
//	  4    D−1 23:59:59.999999         D   00:00:00              –
//	  1    D   00:00:00                D   23:59:59.999999       –
//	  2    D   23:59:59.999999         D+1 00:00:00              20.00, D 23:59:59.999999
//	  3    D+1 00:00:00                not yet                   10.00, D+1 00:00:00
//
//	day   orders  paid     collected  handed in         before   not in   given back  drawer
//	D−1   1       161.34   161.34     0                 0        161.34   0           0
//	D     2       322.68   322.68     161.34 × 2=322.68 161.34   161.34   20.00       302.68
//	D+1   1       161.34   161.34     161.34            161.34   161.34   10.00       151.34
//	all   4       645.36   645.36     161.34 × 3=484.02 0        161.34   30.00       454.02
//
// Once in Manila, and once in Havana on the 2nd of November 2025, a day of 25
// hours: at 1:00 its clocks went back to 0:00, so its midnight came twice and
// both hours are of that day.
func TestPricingSampleS79_FirstAndLastMomentOfADay(t *testing.T) {
	for _, x := range []struct{ zone, before, day, after, start, end string }{
		{"Asia/Manila", "2026-12-09", "2026-12-10", "2026-12-11", "2026-12-09T16:00:00Z", "2026-12-10T16:00:00Z"},
		{"America/Havana", "2025-11-01", "2025-11-02", "2025-11-03", "2025-11-02T04:00:00Z", "2025-11-03T05:00:00Z"},
	} {
		t.Run(x.zone, func(t *testing.T) {
			s := newStore(t, false)
			ctx, a := context.Background(), testApp
			_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone=$2 WHERE id=$1`, s.branchID, x.zone)
			noErr(t, err)
			start, err := time.Parse(time.RFC3339, x.start)
			noErr(t, err)
			end, err := time.Parse(time.RFC3339, x.end)
			noErr(t, err)
			last := func(at time.Time) time.Time { return at.Add(-time.Microsecond) }

			tea := []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}
			order := func(name string, paid, handed time.Time, back int64, backAt time.Time) {
				t.Helper()
				o := deliverCollect(t, s, s.place(t, "delivery", tea), 16134)
				if o.PaymentStatus != "paid" || o.Totals.Total != 16134 {
					t.Fatalf("order %s: %s %+v", name, o.PaymentStatus, o.Totals)
				}
				checked(t, "S79 collected "+name, o.ID)
				var cash int64
				noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM cash_collections WHERE order_id=$1`, o.ID).Scan(&cash))
				if !handed.IsZero() {
					_, err := a.Reconcile(ctx, cash, 16134, "", s.staff)
					noErr(t, err)
					tamper(t, `UPDATE cash_collections SET reconciled_at=$2 WHERE id=$1`, cash, handed)
					checked(t, "S79 handed in "+name, o.ID)
				}
				if back > 0 {
					q, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(o.Items[0].ID, 1), Amount: i64(back), Method: "现金",
						Reason: "x"}, ownerOf(t, s.branchID))
					noErr(t, err)
					tamper(t, `UPDATE order_refunds SET created_at=$2 WHERE id=$1`, q.RefundID, backAt)
					checked(t, "S79 given back "+name, o.ID)
				}
				tamper(t, `UPDATE orders SET created_at=$2, paid_at=$2 WHERE id=$1`, o.ID, paid)
				tamper(t, `UPDATE cash_collections SET created_at=$2 WHERE id=$1`, cash, paid)
				checked(t, "S79 at its time "+name, o.ID)
			}
			order("4", last(start), start, 0, start)
			order("1", start, last(end), 0, start)
			order("2", last(end), end, 2000, last(end))
			order("3", end, time.Time{}, 1000, end)

			type row struct {
				orders                                                int
				paid, collected, handed, before, notIn, given, drawer int64
			}
			for _, w := range []struct {
				name, from, to string
				days           int
				row
			}{
				{"D-1", x.before, x.before, 1, row{1, 16134, 16134, 0, 0, 16134, 0, 0}},
				{"D", x.day, x.day, 1, row{2, 32268, 32268, 32268, 16134, 16134, 2000, 30268}},
				{"D+1", x.after, x.after, 1, row{1, 16134, 16134, 16134, 16134, 16134, 1000, 15134}},
				{"all", x.before, x.after, 3, row{4, 64536, 64536, 48402, 0, 16134, 3000, 45402}},
			} {
				rc, err := a.Reconciliation(ctx, s.branchID, nil, w.from, w.to)
				noErr(t, err)
				bs, err := a.BillSummary(ctx, s.branchID, nil, w.from, w.to)
				noErr(t, err)
				got := row{bs.Orders, reconRow(rc, "cash"), rc.Cash.RiderCollected, rc.Cash.RiderReturned, rc.Cash.RiderEarlier,
					rc.Cash.RiderPending, rc.Cash.Refunded, rc.Cash.Expected}
				if got != w.row {
					t.Errorf("S79 %s:\n got  %+v\n want %+v", w.name, got, w.row)
				}
				// the refunds by their day, and by brand (rule R)
				var brands int64
				for _, b := range rc.Brands {
					brands += b.Refunds
				}
				if rc.Refunds.Total != w.given || brands != w.given {
					t.Errorf("S79 %s: refunds %d, by brand %d, want %d", w.name, rc.Refunds.Total, brands, w.given)
				}
				// the bill, its days and its list, the store's and the platform's
				list, err := a.Bills(ctx, s.branchID, nil, w.from, w.to, "")
				noErr(t, err)
				if bs.Paid != w.paid || len(bs.Days) != w.days || list.Count != w.orders {
					t.Errorf("S79 %s: the bill %d on %d days, %d orders listed; want %d, %d, %d", w.name, bs.Paid, len(bs.Days), list.Count,
						w.paid, w.days, w.orders)
				}
				if w.days == 1 && (bs.Days[0].Day != w.from || bs.Days[0].Orders != w.orders || bs.Days[0].Paid != w.paid) {
					t.Errorf("S79 %s: the bill's day %+v", w.name, bs.Days[0])
				}
				all, err := a.StoreBills(ctx, w.from, w.to)
				noErr(t, err)
				var mine app.StoreBill
				for _, b := range all {
					if b.BranchID == s.branchID {
						mine = b
					}
				}
				if mine.Orders != w.orders || mine.Paid != w.paid {
					t.Errorf("S79 %s: on the platform's page %d orders, %d", w.name, mine.Orders, mine.Paid)
				}
			}
		})
	}
	walletClean(t)
}

// Sample B-S89 (docs/BALANCE_CHECK.md): the store of B-S73, a mall order of
// one rice 120.00 and two noodles 130.00, 5% fee; the rice is given back into
// the customer's balance. By hand: fee 380.00 + packaging 10.00 = 390.00 × 5%
// = 19.50; back 120.00 into the balance, 6.00 of the fee returned, 13.50 left.
//
// The entries cannot be moved to another time (the chain says when each was
// written), so the store's clock is: at one moment it is a day or two later on
// Kiritimati (UTC+14) than in Pago Pago (UTC−11). Each time the entries are
// all on the day it was there, and none on the day before or after.
func TestBalanceSampleBS89_TheStoresDay(t *testing.T) {
	s := newFeeStore(t)
	ctx, a := context.Background(), testApp
	o := s.deliver(t, s.order(t, false, s.basket()))
	var rice int64
	for _, it := range o.Items {
		if it.ItemID == s.rice {
			rice = it.ID
		}
	}
	checked(t, "B-S89 delivered", o.ID)
	_, _, err := a.Refund(ctx, o.ID, app.RefundInput{Lines: refundLines(rice, 1), ReasonKind: "customer", Reason: "x",
		ToCredit: true, Consent: "in_person"}, ownerOf(t, s.branchID))
	noErr(t, err)
	checked(t, "B-S89 given back into the balance", o.ID)

	type page struct{ in, charged, returned, net, refund, fee int64 }
	want := page{in: 12000, charged: 1950, returned: 600, net: 1350, refund: 2, fee: 2}
	for _, zone := range []string{"Pacific/Kiritimati", "Asia/Manila", "Pacific/Pago_Pago"} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone=$2 WHERE id=$1`, s.branchID, zone)
		noErr(t, err)
		var day time.Time
		var days int
		noErr(t, a.DB.QueryRow(ctx, `SELECT max((created_at AT TIME ZONE $2)::date), count(DISTINCT (created_at AT TIME ZONE $2)::date)
			FROM wallet_journals WHERE branch_id=$1`, s.branchID, zone).Scan(&day, &days))
		if days != 1 {
			t.Skip("midnight came between the order and its refund")
		}
		for _, d := range []int{-1, 0, 1} {
			on := day.AddDate(0, 0, d).Format("2006-01-02")
			var got page
			credit, err := a.BranchCredit(ctx, s.branchID, app.CreditFilter{From: on, To: on})
			noErr(t, err)
			fees, err := a.FeePeriod(ctx, s.branchID, on, on)
			noErr(t, err)
			lines, err := a.FeeLines(ctx, s.branchID, app.FeeLineFilter{From: on, To: on})
			noErr(t, err)
			book, err := a.WalletLedger(ctx, app.LedgerFilter{BranchID: s.branchID, From: on, To: on, Kind: "refund"})
			noErr(t, err)
			got = page{credit.In, fees.Charged, fees.Returned, fees.Net, int64(len(book.Rows)), int64(len(lines.Lines))}
			exp := page{}
			if d == 0 {
				exp = want
			}
			if got != exp {
				t.Errorf("B-S89 %s, %+d day:\n got  %+v\n want %+v", zone, d, got, exp)
			}
		}
	}
	_, err = a.DB.Exec(ctx, `UPDATE branches SET timezone='Asia/Manila' WHERE id=$1`, s.branchID)
	noErr(t, err)
	walletClean(t)
}
