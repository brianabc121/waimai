package app_test

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/app"
)

// brokenBooks runs fn on books somebody changed with the owner's rights, and
// puts everything back.
func brokenBooks(t *testing.T, fn func(ctx context.Context, tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := testApp.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx) //nolint:errcheck
	_, err = tx.Exec(ctx, `SET LOCAL session_replication_role = replica`)
	noErr(t, err)
	fn(ctx, tx)
}

// B-S91: the orders are checked together (docs/RECOMPUTE_DESIGN.md CF7), and
// what is said of one is only of that one. Worked by hand:
//
//	A 338.00 cash by X, one chicken 169.00 back into the balance: X has 169.00
//	B tea 69.00 + water 30.00 = 99.00 by X, all from the balance: X has 70.00
//	C 338.00 cash by Y, one chicken 169.00 back into the balance: Y has 169.00
//
// Nothing is wrong with them. Then B's order is made to say 98.00, and C's
// refund 168.00: the books still took 99.00 for B (W4) and gave 169.00 for C
// (W7); A, of the same customer as B, stays sound.
func TestBalanceSampleBS91_OrdersCheckedTogether(t *testing.T) {
	s := newStore(t, false)
	plainStore(t, s)
	x, phoneX := customer(t)
	y, phoneY := customer(t)
	chicken := []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}}
	back := func(phone string) *app.Order {
		t.Helper()
		o, err := s.placeAs(t, phone, "pickup", chicken, false, nil)
		noErr(t, err)
		o = finishPickup(t, o, s.staff)
		_, _, err = testApp.Refund(context.Background(), o.ID, app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1),
			Reason: "x", ToCredit: true, Consent: "in_person"}, s.staff)
		noErr(t, err)
		checked(t, "B-S91 refunded into the balance", o.ID)
		return o
	}
	a := back(phoneX)
	b, err := s.placeAs(t, phoneX, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}, true, nil)
	noErr(t, err)
	checked(t, "B-S91 paid from the balance", b.ID)
	c := back(phoneY)
	if a.Totals.Total != 33800 || b.Totals.Total != 9900 || b.CreditPaid != 9900 || c.Totals.Total != 33800 {
		t.Fatalf("A %d, B %d (balance %d), C %d; hand-worked 33800, 9900 (9900), 33800", a.Totals.Total, b.Totals.Total, b.CreditPaid, c.Totals.Total)
	}
	if gx, gy := creditAt(t, x, s.branchID), creditAt(t, y, s.branchID); gx != 7000 || gy != 16900 {
		t.Fatalf("balances %d and %d, hand-worked 7000 and 16900", gx, gy)
	}
	walletClean(t)

	brokenBooks(t, func(ctx context.Context, tx pgx.Tx) {
		look := func(step string, want map[int64][]string) {
			t.Helper()
			for _, ids := range [][]int64{{a.ID, b.ID, c.ID}, {c.ID, a.ID, b.ID}, {a.ID}, {b.ID}, {c.ID}} {
				got, err := app.CheckOrdersBooks(ctx, tx, ids)
				noErr(t, err)
				exp := map[int64][]string{}
				for _, id := range ids {
					if w := want[id]; w != nil {
						exp[id] = w
					}
				}
				if !reflect.DeepEqual(got, exp) {
					t.Errorf("%s, orders %v:\n got  %v\n want %v", step, ids, got, exp)
				}
			}
		}
		look("as they are", nil)
		_, err := tx.Exec(ctx, `UPDATE orders SET credit_paid = 9800 WHERE id = $1`, b.ID)
		noErr(t, err)
		_, err = tx.Exec(ctx, `UPDATE order_refunds SET to_credit = 16800 WHERE order_id = $1`, c.ID)
		noErr(t, err)
		look("B and C changed", map[int64][]string{
			b.ID: {"W4 the books took 9900 from the refund balance, the order says 9800"},
			c.ID: {"W7 refunds say 16800 went into balances, the books 16900"},
		})
	})
	walletClean(t)
}

// The lane of the money books holds nothing back (CF7): while what it runs
// first waits for a table, the housekeeping goes round, and runs none of it.
func TestBooksLaneHoldsNothingBack(t *testing.T) {
	a := need(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(context.Background()) //nolint:errcheck
	_, err = tx.Exec(ctx, `LOCK TABLE platform_settlements, wallet_check_runs IN ACCESS EXCLUSIVE MODE`)
	noErr(t, err)
	runs := func() map[string]int {
		out := map[string]int{}
		rows, err := a.DB.Query(ctx, `SELECT task, runs FROM worker_tasks`)
		noErr(t, err)
		defer rows.Close()
		for rows.Next() {
			var task string
			var n int
			noErr(t, rows.Scan(&task, &n))
			out[task] = n
		}
		noErr(t, rows.Err())
		return out
	}
	before := runs()
	a.NewWorker(t.Logf, false).TickSlowForTest(ctx)
	noErr(t, ctx.Err())
	after := runs()
	for _, task := range []string{"publish_posts", "cleanup", "opening_reminders", "meetup_clock"} {
		if after[task] != before[task]+1 {
			t.Errorf("%s ran %d times beside the books, want once", task, after[task]-before[task])
		}
	}
	for _, task := range []string{"settlements", "fee_notes", "fee_watch", "tg_charge", "wallet_check"} {
		if after[task] != before[task] {
			t.Errorf("%s ran in the housekeeping's lane", task)
		}
	}
}

// booksOf is what is wrong with each order, checked together or one by one.
func booksOf(ctx context.Context, t *testing.T, tx pgx.Tx, ids []int64, batch int) map[int64][]string {
	t.Helper()
	out := map[int64][]string{}
	for some := range slices.Chunk(ids, batch) {
		got, err := app.CheckOrdersBooks(ctx, tx, some)
		noErr(t, err)
		maps.Copy(out, got)
	}
	return out
}

// Runs over the orders the other tests of the package made (files go in name
// order, and this one is called from zz_pricecheck_test.go): broken all over,
// the books say the same of every order whether it is checked with the others
// or alone. A sum taken over the wrong order's lines would show here.
func booksTogetherAsAlone(t *testing.T) {
	// W85 and W86 are of orders a friend paid: there are some, whichever part
	// of the package's tests ran before (the newest is broken in every way)
	for range 3 {
		friendPaysOne(t)
	}
	brokenBooks(t, func(ctx context.Context, tx pgx.Tx) {
		var ids []int64
		noErr(t, tx.QueryRow(ctx, `SELECT array_agg(x.id ORDER BY x.id) FROM (SELECT DISTINCT o.id FROM wallet_journals j
			JOIN orders o ON o.id = j.order_id WHERE o.created_at >= $1) x`, pkgStart).Scan(&ids))
		// the tables' own rules refuse most of what follows: they stand aside
		// until everything is put back
		_, err := tx.Exec(ctx, `DO $$ DECLARE c record; BEGIN
			FOR c IN SELECT conrelid::regclass AS tab, conname FROM pg_constraint WHERE contype = 'c' AND conrelid IN ('orders'::regclass,
					'order_refunds'::regclass, 'order_fees'::regclass, 'order_fee_returns'::regclass, 'order_subsidy_returns'::regclass,
					'pack_uses'::regclass, 'wallet_auto_uses'::regclass, 'wallet_postings'::regclass, 'wallet_journals'::regclass) LOOP
				EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', c.tab, c.conname);
			END LOOP;
			ALTER TABLE wallet_auto_uses ALTER COLUMN message_id DROP NOT NULL;
		END $$`)
		noErr(t, err)
		// Each line breaks some orders: what they say, or what the books hold;
		// the newest row that fits, and from there every so many.
		for _, x := range []struct {
			table, key string
			every      int
			set, where string
		}{
			{"wallet_postings", "id", 5, `amount = amount + 7`, ``},
			{"wallet_journals", "id", 6, `actor_type = 'customer', actor_id = 1`, `kind IN ('spend', 'stored_spend')`},
			{"wallet_journals", "id", 7, `actor_type = 'staff'`, `actor_type = 'customer'`},
			{"wallet_verifications", "id", 3, `consumed_at = consumed_at - interval '1 day'`, `consumed_at IS NOT NULL`},
			{"wallet_auto_uses", "id", 2, `message_id = NULL`, ``},
			{"wallet_auto_uses", "id", 3, `amount = amount + 1`, ``},
			{"wallet_auto_uses", "id", 4, `cap = 1`, ``},
			{"dining_sessions", "id", 2, `opened_at = opened_at + interval '1 day'`, ``},
			{"orders", "id", 9, `credit_customer_id = NULL`, `credit_customer_id IS NOT NULL`},
			{"orders", "id", 8, `credit_paid = credit_paid - 3`, `credit_paid > 3`},
			{"orders", "id", 10, `stored_bonus_paid = stored_bonus_paid + 2`, `credit_paid > 0`},
			{"orders", "id", 13, `currency = CASE currency WHEN 'PHP' THEN 'CNY' ELSE 'PHP' END`, `credit_paid > 0`},
			{"orders", "id", 3, `platform_subsidy = platform_subsidy + 5`, `platform_subsidy > 0`},
			{"orders", "id", 4, `pack_paid = pack_paid + 1`, `pack_paid > 0`},
			{"order_refunds", "id", 12, `amount = amount + 1000000`, ``},
			{"order_refunds", "id", 5, `to_credit = to_credit - 1`, `to_credit > 0`},
			{"order_refunds", "id", 7, `cash_part = cash_part - 1`, `cash_part > 0`},
			{"order_refunds", "id", 6, `principal_part = principal_part + 1`, ``},
			{"orders", "id", 2, `payer_customer_id = customer_id`, `payer_customer_id IS NOT NULL AND credit_paid > 0`},
			{"pay_asks", "id", 2, `paid_amount = paid_amount + 1`, `paid_how = 'credit'`},
			{"pack_uses", "id", 3, `principal = principal + 1`, ``},
			{"pack_uses", "id", 5, `returned_at = now()`, `returned_at IS NULL`},
			{"order_fees", "order_id", 7, `charged = charged + 1, fee = fee + 1`, `charged_at IS NOT NULL`},
			{"order_fees", "order_id", 8, `base = base + 1`, `charged_at IS NOT NULL`},
			{"order_fees", "order_id", 9, `adjusted = adjusted + 1, fee = fee + 1`, ``},
			{"order_fees", "order_id", 10, `charged_at = NULL, charged = 0, base = 0, base_paid = 0, returned = 0, fee = adjusted`, ``},
			{"order_fee_returns", "refund_id", 3, `fee_after = fee_after + 1`, ``},
			{"order_subsidy_returns", "refund_id", 2, `subsidy_after = subsidy_after + 1`, ``},
			{"order_subsidy_returns", "refund_id", 3, `booked_at = NULL`, ``},
		} {
			if x.where == "" {
				x.where = "true"
			}
			sql := fmt.Sprintf(`UPDATE %[1]s SET %[2]s WHERE %[3]s IN (SELECT k FROM (SELECT %[3]s AS k,
				row_number() OVER (ORDER BY %[3]s DESC) AS n FROM %[1]s WHERE %[4]s) y WHERE n %% %[5]d = 1)`, x.table, x.set, x.key, x.where, x.every)
			tag, err := tx.Exec(ctx, sql)
			if err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
			t.Logf("%s: %s, %d rows", x.table, x.set, tag.RowsAffected())
		}
		alone := booksOf(ctx, t, tx, ids, 1)
		for _, batch := range []int{37, len(ids)} {
			together := booksOf(ctx, t, tx, ids, batch)
			if reflect.DeepEqual(alone, together) {
				continue
			}
			for _, id := range ids {
				if !slices.Equal(alone[id], together[id]) {
					t.Errorf("order %d, %d at a time:\n alone    %v\n together %v", id, batch, alone[id], together[id])
				}
			}
		}
		rules := map[string]int{}
		for _, msgs := range alone {
			for _, m := range msgs {
				rules[regexp.MustCompile(`^[A-Z]+[0-9]+`).FindString(m)]++
			}
		}
		t.Logf("%d orders, %d with a problem: %v", len(ids), len(alone), rules)
		if len(ids) < 500 {
			t.Skipf("only %d orders: every rule shows over those of the whole package", len(ids))
		}
		for _, r := range []string{"W3", "W4", "W5", "W6", "W7", "W10", "W11", "W12", "W13", "W22", "W55", "W56", "W57", "W58", "W85", "W86",
			"FW3", "FW5", "FW7", "FW15", "W64", "W70", "W72", "BT1"} {
			if rules[r] == 0 {
				t.Errorf("nothing broken shows rule %s: break it above", r)
			}
		}
	})
}
