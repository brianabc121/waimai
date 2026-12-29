package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The platform's "slow queries" page (docs/PERFORMANCE_DESIGN.md P5): what
// the database spends its time on, as pg_stat_statements counts it since it
// was last started afresh. The texts are the program's own, their values
// replaced by $1, $2…: nothing of a customer or a store is in them.

// SlowQuery is one query and what it took.
type SlowQuery struct {
	// ID is the database's own name of the query: two long ones can read the
	// same in what is shown of them
	ID      string  `json:"id"`
	Query   string  `json:"query"`
	Calls   int64   `json:"calls"`
	MeanMS  float64 `json:"mean_ms"`
	MaxMS   float64 `json:"max_ms"`
	TotalMS float64 `json:"total_ms"`
	// Share of all the time the database spent on queries, 0–1
	Share float64 `json:"share"`
	// Rows it returned or changed, a call
	Rows float64 `json:"rows"`
	// CompileMS is the part of MeanMS the database spent compiling the query
	// (JIT) before it ran: a page's query that has any asks for too much at
	// once (P18)
	CompileMS float64 `json:"compile_ms"`
}

// SlowQueries is the page's answer.
type SlowQueries struct {
	// On: the database counts its queries. Off, the page says how to turn it on.
	On bool `json:"on"`
	// JIT: the database compiles queries it guesses to be costly before it
	// runs them; it should be on (P2), migrate sees to it.
	JIT   bool        `json:"jit"`
	Since *time.Time  `json:"since"`
	Items []SlowQuery `json:"items"`
	// Tables are the biggest tables, Cache the memory the database counts on
	// for files: a table past it is slow to go over (docs/RECOMPUTE_DESIGN.md CF18).
	Tables []TableSize `json:"tables"`
	Cache  int64       `json:"cache"`
}

// TableSize is how big a table is, and was.
type TableSize struct {
	Name string `json:"name"`
	// Bytes with its indexes, without pictures and files kept in it; Total
	// with those
	Bytes int64 `json:"bytes"`
	Total int64 `json:"total"`
	// Rows as the database guesses them
	Rows int64 `json:"rows"`
	// Before is Total on the day Since: a month ago, or as far back as the
	// nightly notes go
	Before *int64  `json:"before"`
	Since  *string `json:"since"`
}

const (
	slowQueriesShown = 20
	// a query's text is cut there: the longest are the orders' 150 columns
	slowQueryText = 4000
	// "slowest a call" leaves out what ran only once or twice: the first run
	// of a query reads the disk
	slowQueryCalls = 5
	tablesShown    = 12
)

// SlowQueries lists the queries that took the most time in all (by "total",
// the default), the most a call (by "mean") or the most to compile (by
// "compile": only those that were).
func (a *App) SlowQueries(ctx context.Context, by string) (*SlowQueries, error) {
	order, least, only := "total", 1, ""
	switch by {
	case "", "total":
	case "mean":
		order, least = "mean", slowQueryCalls
	case "compile":
		order, only = "compile", `WHERE compile > 0`
	default:
		return nil, ErrValidation("by must be total, mean or compile")
	}
	out := &SlowQueries{Items: []SlowQuery{}}
	var schema string
	var timed bool // the compiling is timed since version 1.10 (PostgreSQL 15)
	err := a.DB.QueryRow(ctx, `SELECT current_setting('jit') = 'on', coalesce(e.schema, ''), coalesce(EXISTS (SELECT 1 FROM pg_attribute
			WHERE attrelid = to_regclass(e.schema || '.pg_stat_statements') AND attname = 'jit_generation_time'), false)
		FROM (SELECT 1) one LEFT JOIN (SELECT quote_ident(n.nspname) AS schema
			FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE e.extname = 'pg_stat_statements') e ON true`).
		Scan(&out.JIT, &schema, &timed)
	if err != nil {
		return nil, err
	}
	if out.Tables, out.Cache, err = a.biggestTables(ctx); err != nil {
		return nil, err
	}
	if schema == "" {
		return out, nil
	}
	compile := `0::float8`
	if timed {
		compile = `sum(jit_generation_time + jit_inlining_time + jit_optimization_time + jit_emission_time)`
	}
	rows, err := a.DB.Query(ctx, `WITH q AS (
			SELECT queryid::text AS id, min(query) AS query, sum(calls)::bigint AS calls, sum(total_exec_time) AS total,
				sum(total_exec_time) / sum(calls) AS mean, max(max_exec_time) AS most, sum(rows)::float8 / sum(calls) AS rows,
				`+compile+` AS compile
			FROM `+schema+`.pg_stat_statements
			WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database()) AND calls > 0
				AND query ~* '^\s*(--[^\n]*\n\s*)*(select|insert|update|delete|with)\y'
				AND query !~ 'pg_stat_statements'
			GROUP BY queryid)
		SELECT id, left(query, $1), calls, mean, most, total, coalesce(total / nullif((SELECT sum(total) FROM q), 0), 0), rows, compile / calls
		FROM q `+only+` ORDER BY calls >= $2 DESC, CASE $3 WHEN 'mean' THEN mean WHEN 'compile' THEN compile ELSE total END DESC LIMIT $4`,
		slowQueryText, least, order, slowQueriesShown)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var q SlowQuery
			if err := rows.Scan(&q.ID, &q.Query, &q.Calls, &q.MeanMS, &q.MaxMS, &q.TotalMS, &q.Share, &q.Rows, &q.CompileMS); err != nil {
				return nil, err
			}
			q.Query = strings.Join(strings.Fields(q.Query), " ")
			out.Items = append(out.Items, q)
		}
		err = rows.Err()
	}
	if err != nil {
		// added, but the server was not started with it (55000), or this user
		// may not read it (42501): the page is off, not broken
		var pe *pgconn.PgError
		if errors.As(err, &pe) && (pe.Code == "55000" || pe.Code == "42501") {
			return out, nil
		}
		return nil, err
	}
	out.On = true
	return out, a.DB.QueryRow(ctx, `SELECT stats_reset FROM `+schema+`.pg_stat_statements_info`).Scan(&out.Since)
}

// biggestTables are the biggest tables as they are now, and what the worker
// noted of them a month ago (CheckGrowth).
func (a *App) biggestTables(ctx context.Context) ([]TableSize, int64, error) {
	out := []TableSize{}
	var cache int64
	err := rowsEach(ctx, a.DB, `SELECT s.tbl, s.bytes, s.total_bytes, s.row_count, b.total_bytes, b.day::text, pg_size_bytes(current_setting('effective_cache_size'))
		FROM (`+tableSizes+`) s LEFT JOIN LATERAL (SELECT t.total_bytes, t.day FROM table_sizes t WHERE t.tbl = s.tbl AND t.day < current_date
			ORDER BY abs(current_date - 30 - t.day), t.day LIMIT 1) b ON true
		ORDER BY s.total_bytes DESC, s.tbl LIMIT $1`, []any{tablesShown}, func(r pgx.Rows) error {
		var t TableSize
		if err := r.Scan(&t.Name, &t.Bytes, &t.Total, &t.Rows, &t.Before, &t.Since, &cache); err != nil {
			return err
		}
		out = append(out, t)
		return nil
	})
	return out, cache, err
}
