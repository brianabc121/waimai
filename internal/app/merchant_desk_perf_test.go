package app_test

// docs/MERCHANT_PERF_DESIGN.md SD2: the queries of the merchant's desk that
// were written another way answer as before.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
)

// The cash page: 200 rows, those to check first however old, then the newest
// checked, the same as one sort of everything gives.
func TestCashListTheNewest200(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newStore(t, true)
	o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	ids := copies(t, "orders", o.ID, 215, `jsonb_build_object('order_no', (8000000000000000000 + l.id * 1000 + n) || order_no_check((8000000000000000000 + l.id * 1000 + n)::text)::text,
		'public_no', 'CASH-' || n, 'access_token_hash', '\x' || encode(sha256(('cash' || l.id || '-' || n)::bytea), 'hex'), 'quote_id', null)`)
	// every seventh still to check, the oldest five too; 20 at a time taken at one moment
	_, err := testApp.DB.Exec(ctx, `INSERT INTO cash_collections (order_id, branch_id, rider_id, amount_due, amount_collected, reconcile_status, reconciled_at, created_at)
		SELECT x.id, $2, $3, 100, 100, CASE WHEN x.n % 7 = 0 OR x.n > 210 THEN 'pending' WHEN x.n % 3 = 0 THEN 'discrepancy' ELSE 'reconciled' END,
			CASE WHEN x.n % 7 = 0 OR x.n > 210 THEN NULL ELSE now() END, now() - (x.n / 20) * interval '1 hour'
		FROM unnest($1::bigint[]) WITH ORDINALITY x(id, n)`, ids, s.branchID, s.rider1)
	noErr(t, err)
	// orders without a dish: none may be left for the check of every order at
	// the end of the run (zz_ledger_test.go, zz_pricecheck_test.go). Placing
	// one writes its money events, which a delete does not take along
	t.Cleanup(func() {
		tamper(t, `WITH c AS (DELETE FROM cash_collections WHERE order_id = ANY($1)), e AS (DELETE FROM order_money_events WHERE order_id = ANY($1))
			DELETE FROM orders WHERE id = ANY($1)`, ids)
	})
	rows, err := testApp.DB.Query(ctx, `SELECT id FROM cash_collections WHERE branch_id=$1
		ORDER BY (reconcile_status = 'pending') DESC, created_at DESC, id DESC LIMIT 200`, s.branchID)
	noErr(t, err)
	want, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	noErr(t, err)
	list, err := testApp.ListCash(ctx, s.branchID)
	noErr(t, err)
	var got []int64
	pending := 0
	for i, c := range list {
		got = append(got, c.ID)
		if c.ReconcileStatus == "pending" {
			if pending++; pending != i+1 {
				t.Fatalf("one to check comes %d. after one that was", i+1)
			}
		}
	}
	// 215/7 = 30 by the week, 5 of the oldest (none of 211–215 a seventh)
	if len(got) != 200 || pending != 35 || !slices.Equal(got, want) {
		t.Fatalf("%d rows, %d to check; not what one sort gives:\n%v\n%v", len(got), pending, got, want)
	}
}

type postQueries struct{ n, cities atomic.Int64 }

func (q *postQueries) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q.n.Add(1)
	if strings.Contains(d.SQL, "post_city_daily") {
		q.cities.Add(1)
	}
	return ctx
}
func (q *postQueries) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// A store's list of posts asks what the cities saw once for all of them, and
// sends no more statements with nine posts than with three.
func TestStorePostsAskTheCitiesOnce(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, _ := heatCity(t)
	home := plazaOf(t, s)
	cfg, err := pgxpool.ParseConfig(testApp.DB.Config().ConnString())
	noErr(t, err)
	q := &postQueries{}
	cfg.ConnConfig.Tracer = q
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	noErr(t, err)
	t.Cleanup(pool.Close)
	watched := app.New(pool, "test-secret")
	posts := func(n int) (list []app.FeedPost, all, cities int64) {
		t.Helper()
		for i := range n {
			id := storePost(t, s, fmt.Sprintf("今天的例汤 %d %s", i, word("q")))
			// (a store has only so many a day in the plaza)
			_, err := testApp.DB.Exec(ctx, `UPDATE posts SET plaza = 'in', plaza_id = $2 WHERE id = $1`, id, home)
			noErr(t, err)
			_, err = testApp.DB.Exec(ctx, `INSERT INTO post_city_daily (post_id, plaza_id, day, views, opens, enters) VALUES ($1, $2, current_date, $3, 1, 0)`, id, home, id%100+1)
			noErr(t, err)
		}
		// twice: what is kept for a while is there the second time
		for range 2 {
			q.n.Store(0)
			q.cities.Store(0)
			l, err := watched.StorePosts(ctx, s.branchID, 0, nil, "", 0)
			noErr(t, err)
			list = l.Posts
		}
		return list, q.n.Load(), q.cities.Load()
	}
	_, few, _ := posts(3)
	list, many, cities := posts(6)
	if len(list) != 9 || cities != 1 || many > few {
		t.Fatalf("%d posts: the cities asked for %d times, %d statements (%d with three posts)", len(list), cities, many, few)
	}
	for _, f := range list {
		if f.Reach == nil || len(f.Reach.Cities) == 0 || !f.Reach.Cities[0].Home || int64(f.Reach.Cities[0].Views) != f.ID%100+1 {
			t.Fatalf("post %d has the numbers of another: %+v", f.ID, f.Reach)
		}
	}
}
