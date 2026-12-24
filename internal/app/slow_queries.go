package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// The platform's "slow queries" page (docs/PERFORMANCE_DESIGN.md P5): what
// the database spends its time on, as pg_stat_statements counts it since it
// was last started afresh. The texts are the program's own, their values
// replaced by $1, $2…: nothing of a customer or a store is in them.

// SlowQuery is one query and what it took.
type SlowQuery struct {
	Query   string  `json:"query"`
	Calls   int64   `json:"calls"`
	MeanMS  float64 `json:"mean_ms"`
	MaxMS   float64 `json:"max_ms"`
	TotalMS float64 `json:"total_ms"`
	// Share of all the time the database spent on queries, 0–1
	Share float64 `json:"share"`
	// Rows it returned or changed, a call
	Rows float64 `json:"rows"`
}

// SlowQueries is the page's answer.
type SlowQueries struct {
	// On: the database counts its queries. Off, the page says how to turn it on.
	On bool `json:"on"`
	// JIT: the database compiles queries it guesses to be costly, which makes
	// the order pages of a busy store slow (P2); it should be off.
	JIT   bool        `json:"jit"`
	Since *time.Time  `json:"since"`
	Items []SlowQuery `json:"items"`
}

const (
	slowQueriesShown = 20
	// a query's text is cut there: the longest are the orders' 150 columns
	slowQueryText = 4000
	// "slowest a call" leaves out what ran only once or twice: the first run
	// of a query reads the disk
	slowQueryCalls = 5
)

// SlowQueries lists the queries that took the most time in all (by "total",
// the default) or a call (by "mean").
func (a *App) SlowQueries(ctx context.Context, by string) (*SlowQueries, error) {
	order, least := "total", 1
	switch by {
	case "", "total":
	case "mean":
		order, least = "mean", slowQueryCalls
	default:
		return nil, ErrValidation("by must be total or mean")
	}
	out := &SlowQueries{Items: []SlowQuery{}}
	var schema string
	err := a.DB.QueryRow(ctx, `SELECT current_setting('jit') = 'on', coalesce((SELECT quote_ident(n.nspname)
		FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE e.extname = 'pg_stat_statements'), '')`).Scan(&out.JIT, &schema)
	if err != nil {
		return nil, err
	}
	if schema == "" {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `WITH q AS (
			SELECT min(query) AS query, sum(calls)::bigint AS calls, sum(total_exec_time) AS total,
				sum(total_exec_time) / sum(calls) AS mean, max(max_exec_time) AS most, sum(rows)::float8 / sum(calls) AS rows
			FROM `+schema+`.pg_stat_statements
			WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database()) AND calls > 0
				AND query ~* '^\s*(--[^\n]*\n\s*)*(select|insert|update|delete|with)\y'
				AND query !~ 'pg_stat_statements'
			GROUP BY queryid)
		SELECT left(query, $1), calls, mean, most, total, coalesce(total / nullif(sum(total) OVER (), 0), 0), rows
		FROM q ORDER BY calls >= $2 DESC, CASE WHEN $3 = 'mean' THEN mean ELSE total END DESC LIMIT $4`,
		slowQueryText, least, order, slowQueriesShown)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var q SlowQuery
			if err := rows.Scan(&q.Query, &q.Calls, &q.MeanMS, &q.MaxMS, &q.TotalMS, &q.Share, &q.Rows); err != nil {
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
