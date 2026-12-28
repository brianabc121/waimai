package app

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// What is not built until there is enough of everything to need it
// (docs/RECOMPUTE_DESIGN.md CF11, CF18): the stores' takings of each day kept
// in a table, the orders split by month. Once a night the worker looks
// whether that time has come and says so on the platform's pages, each thing
// once; whoever read it is told again after three months if it is still so.
// The thing is "one store has this many orders", whichever store: the line
// names the busiest one now, and another store past the limit, or a new
// busiest one, is the same line and is not told again (review bea0966 B58-9).

const (
	faultGrowStore  = "grow_store"  // one store's orders in 30 days
	faultGrowChain  = "grow_chain"  // one merchant's stores
	faultGrowRead   = "grow_read"   // how long the takings pages take, by part: recon, stats, hq
	faultGrowOrders = "grow_orders" // all orders there are
	faultGrowTable  = "grow_table"  // one table, by part: its name

	growthRun   = "growth"
	growthQuiet = 90 * 24 * time.Hour
	// tableSizesKept is how long the sizes of the tables are kept.
	tableSizesKept = 400
)

// GrowthLimits are the numbers from which the worker speaks up.
type GrowthLimits struct {
	StoreOrders int           // a store's orders in 30 days
	ChainStores int           // a merchant's stores
	Read        time.Duration // a store's or a head office's takings page
	Orders      int64
	// Table is the size of one table with its indexes, bytes; 0 goes by the
	// database's own idea of the memory it has for files, which is set to
	// half of the server's (docs/DEPLOY.md 10.6).
	Table int64
}

// growthLimits are the plan's (docs/RECOMPUTE_DESIGN.md 5.2 CF11, 7).
var growthLimits = GrowthLimits{StoreOrders: 15000, ChainStores: 50, Read: time.Second, Orders: 10_000_000}

// GrowthDue looks at it once a night and answers how many things are past
// their limit.
func (a *App) GrowthDue(ctx context.Context) (int, error) {
	return a.atNight(ctx, growthRun, func(ctx context.Context, _ nightRun) (int, error) {
		return a.CheckGrowth(ctx, growthLimits)
	})
}

// tableSizes are the tables, each with its size: without the long values
// kept apart (pictures, files), and with them.
const tableSizes = `SELECT c.relname::text AS tbl, pg_relation_size(c.oid) + pg_indexes_size(c.oid) AS bytes,
		pg_total_relation_size(c.oid) AS total_bytes, greatest(c.reltuples, 0)::bigint AS row_count
	FROM pg_class c WHERE c.relkind = 'r' AND c.relnamespace = current_schema()::regnamespace`

// CheckGrowth writes the sizes of the tables down and compares what there is
// with the limits.
func (a *App) CheckGrowth(ctx context.Context, lim GrowthLimits) (int, error) {
	if _, err := a.DB.Exec(ctx, `INSERT INTO table_sizes (day, tbl, bytes, total_bytes, row_count)
		SELECT current_date, s.* FROM (`+tableSizes+`) s WHERE s.total_bytes >= 1024 * 1024
		ON CONFLICT (day, tbl) DO UPDATE SET bytes = EXCLUDED.bytes, total_bytes = EXCLUDED.total_bytes, row_count = EXCLUDED.row_count`); err != nil {
		return 0, err
	}
	if _, err := a.DB.Exec(ctx, `DELETE FROM table_sizes WHERE day < current_date - $1::int`, tableSizesKept); err != nil {
		return 0, err
	}
	var found []storedFault
	add := func(kind string, scope int64, part string, limit, now int64) {
		if now > limit {
			found = append(found, storedFault{Kind: kind, ScopeID: scope, Part: part, Stored: strconv.FormatInt(limit, 10), Live: strconv.FormatInt(now, 10)})
		}
	}
	// a page is as slow as the quicker of two readings: the first one also
	// reads the disk
	read := func(scope int64, part string, page func() error) error {
		var took time.Duration
		for i := range 2 {
			start := time.Now()
			if err := page(); err != nil {
				return wrap("time "+part, err)
			}
			if d := time.Since(start); i == 0 || d < took {
				took = d
			}
		}
		add(faultGrowRead, scope, part, lim.Read.Milliseconds(), took.Milliseconds())
		return nil
	}

	// the busiest store, the biggest chain
	var store, storeOrders, chain, chainStores int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id, count(*) FROM orders WHERE created_at > now() - interval '30 days'
		GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 1`).Scan(&store, &storeOrders)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	add(faultGrowStore, store, "", int64(lim.StoreOrders), storeOrders)
	err = a.DB.QueryRow(ctx, `SELECT merchant_id, count(*) FROM branches WHERE deleted_at IS NULL GROUP BY 1
		ORDER BY 2 DESC, 1 LIMIT 1`).Scan(&chain, &chainStores)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	add(faultGrowChain, chain, "", int64(lim.ChainStores), chainStores)

	// how long their pages take: 30 days of the busiest store's takings and
	// statistics, 30 days of all the stores of the biggest chain
	to := time.Now().AddDate(0, 0, -1)
	from, day := to.AddDate(0, 0, -29).Format(time.DateOnly), to.Format(time.DateOnly)
	if store > 0 {
		if err := read(store, "recon", func() error {
			_, err := a.Reconciliation(ctx, store, nil, from, day)
			return err
		}); err != nil {
			return 0, err
		}
		if err := read(store, "stats", func() error {
			_, err := a.StoreOverview(ctx, nil, store, "custom", from, day)
			return err
		}); err != nil {
			return 0, err
		}
	}
	if chainStores > 1 {
		rows, err := a.DB.Query(ctx, `SELECT id FROM branches WHERE merchant_id = $1 AND deleted_at IS NULL`, chain)
		if err != nil {
			return 0, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return 0, err
		}
		if err := read(chain, "hq", func() error {
			_, err := a.hqRecons(ctx, sameDays(ids, from, day), nil)
			return err
		}); err != nil {
			return 0, err
		}
	}

	// what there is of everything, the biggest first
	if err := rowsEach(ctx, a.DB, `SELECT s.tbl, s.bytes, s.row_count, CASE WHEN $1::bigint > 0 THEN $1 ELSE
			pg_size_bytes(current_setting('effective_cache_size')) END FROM (`+tableSizes+`) s ORDER BY 2 DESC, 1`, []any{lim.Table}, func(r pgx.Rows) error {
		var name string
		var bytes, rows, limit int64
		if err := r.Scan(&name, &bytes, &rows, &limit); err != nil {
			return err
		}
		add(faultGrowTable, 0, name, limit, bytes)
		if name == "orders" {
			add(faultGrowOrders, 0, "", lim.Orders, rows)
		}
		return nil
	}); err != nil {
		return 0, err
	}

	for _, kind := range []string{faultGrowStore, faultGrowChain, faultGrowRead, faultGrowOrders, faultGrowTable} {
		var of []storedFault
		for _, f := range found {
			if f.Kind == kind {
				of = append(of, f)
			}
		}
		if err := a.keepNightFaults(ctx, kind, of, growthQuiet, ""); err != nil {
			return 0, err
		}
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO stored_checks (kind, checked, wrong) VALUES ($1, 5, $2)`, growthRun, len(found)); err != nil {
		return 0, err
	}
	return len(found), a.tellFaults(ctx)
}
