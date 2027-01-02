package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Runs after the other tests of the package, over the orders they made: the
// ones that took in too much are found through an index of those that may
// have (docs/PERFORMANCE_DESIGN.md P10), the same as without it.
func TestOverpaidAreTheSame(t *testing.T) {
	need(t)
	var n, wrong int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE x.now), count(*) FILTER (WHERE x.now IS DISTINCT FROM x.before)
		FROM (SELECT `+app.OwedBackSQL+` AS now, `+app.OwedBackPlain+` AS before FROM orders o WHERE o.created_at >= $1) x`, pkgStart).Scan(&n, &wrong))
	if wrong != 0 {
		t.Errorf("%d orders differ", wrong)
	}
	t.Logf("%d orders have money to give back", n)
}

// Runs after the other tests of the package, over the stores they made: the
// screens of what is going on find their orders through small indexes, and
// must show exactly the orders the plain conditions name, as they were before
// (docs/PERFORMANCE_DESIGN.md P6).
func TestLiveOrdersAreTheSame(t *testing.T) {
	need(t)
	ctx := context.Background()
	ids := func(sql string, args ...any) []int64 {
		t.Helper()
		var out []int64
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT COALESCE(array_agg(x.id ORDER BY x.id), '{}') FROM (`+sql+`) x`, args...).Scan(&out))
		return out
	}
	of := func(orders []*app.Order) []int64 {
		out := []int64{}
		for _, o := range orders {
			out = append(out, o.ID)
		}
		slices.Sort(out)
		return out
	}
	// the stores with the most different orders, and every one with an
	// after-sales request, a delivery on the way or an outside courier
	// (written down and coming, or on the way: docs/COURIER_PICKUP_DESIGN.md §15.3)
	stores := ids(`(SELECT branch_id AS id FROM orders WHERE created_at >= $1 GROUP BY 1
			ORDER BY count(DISTINCT acceptance_status || fulfillment_status) DESC, count(*) DESC LIMIT 60)
		UNION (SELECT o.branch_id FROM order_aftersales s JOIN orders o ON o.id = s.order_id
			WHERE s.status = 'open' AND o.created_at >= $1 LIMIT 20)
		UNION (SELECT o.branch_id FROM delivery_tasks k JOIN orders o ON o.id = k.order_id
			WHERE k.status IN ('assigned','picked_up','arrived') AND o.created_at >= $1 LIMIT 40)
		UNION (SELECT o.branch_id FROM courier_jobs c JOIN orders o ON o.id = c.order_id
			WHERE c.status IN ('booked','active') AND o.created_at >= $1 LIMIT 20)`, pkgStart)
	var active, out, done int
	for _, b := range stores {
		got, err := testApp.ListOrders(ctx, b, "active")
		noErr(t, err)
		want := ids(`SELECT o.id FROM orders o WHERE o.branch_id = $1 AND o.kind = 'goods' AND o.service_type <> 'dine_in'
			AND (o.acceptance_status = 'pending' OR (o.acceptance_status = 'accepted'
				AND o.fulfillment_status NOT IN ('delivered','picked_up'))
				OR EXISTS (SELECT 1 FROM order_aftersales s WHERE s.order_id = o.id AND s.status = 'open'))
			AND NOT (o.group_run_id IS NOT NULL AND o.acceptance_status = 'pending'
				AND EXISTS (SELECT 1 FROM group_runs gr WHERE gr.id = o.group_run_id AND gr.status = 'open'))
			AND NOT o.awaiting_payer`, b)
		if !slices.Equal(of(got), want) {
			t.Errorf("store %d: on the desk %v, want %v", b, of(got), want)
		}
		past, err := testApp.ListOrders(ctx, b, "history")
		noErr(t, err)
		for _, o := range past {
			if slices.Contains(want, o.ID) {
				t.Errorf("store %d: order %d is in progress and among the finished ones", b, o.ID)
			}
		}
		active += len(got)

		bar, err := testApp.OrdersOut(ctx, b)
		noErr(t, err)
		if want := ids(`SELECT o.id FROM orders o WHERE o.branch_id = $1 AND (
			EXISTS (SELECT 1 FROM delivery_tasks k WHERE k.order_id = o.id AND k.status IN ('assigned','picked_up','arrived'))
			OR EXISTS (SELECT 1 FROM courier_jobs c WHERE c.order_id = o.id AND c.status IN ('booked','active')))`, b); !slices.Equal(of(bar), want) {
			t.Errorf("store %d: out for delivery %v, want %v", b, of(bar), want)
		}
		out += len(bar)

		from, to := pkgStart, time.Now()
		made, err := testApp.OrdersMade(ctx, b, from, to)
		noErr(t, err)
		if want := ids(`SELECT o.id FROM orders o WHERE o.branch_id = $1 AND EXISTS (SELECT 1 FROM order_items i
			WHERE i.order_id = o.id AND i.ready_at >= $2 AND i.ready_at < $3)`, b, from, to); !slices.Equal(of(made), want) {
			t.Errorf("store %d: made %v, want %v", b, of(made), want)
		}
		done += len(made)
	}
	t.Logf("%d stores: %d on the desk, %d out, %d made", len(stores), active, out, done)
}
