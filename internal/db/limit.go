package db

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// How long a query may run (docs/IM_PERF_DESIGN.md LT4). A website request
// whose query runs away (IM-1: one reply in a long conversation, minutes of
// it) held its connection and a processor until it was done, though the page
// had long given up; a few of them and nobody was served. So the database
// stops the queries of the API after APILimit. It is said on the connections
// of the API alone: the worker, migrations and backups take as long as they
// take, and an export asks for ExportLimit with WithLimit.
const (
	APILimit    = 30 * time.Second
	ExportLimit = 2 * time.Minute // nginx waits ten seconds more for an answer (deploy/nginx.conf, location /api/)
)

type limitKey struct{}

// WithLimit lets what is asked of the pool with ctx run for d at most
// instead of what the pool is set to; 0: as long as it takes. A pool without
// a limit (ConnectMax) has none to change.
func WithLimit(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, limitKey{}, d)
}

// ConnectAPI is ConnectMax with every query stopped after limit. Not
// through a transaction-mode pooler (pooled): what is set on a connection
// there is set on whichever the pooler gives, and is met by others; its own
// query_timeout is for that (docs/DEPLOY.md §10.6).
func ConnectAPI(ctx context.Context, url string, max int, limit time.Duration, pooled bool) (*pgxpool.Pool, error) {
	if pooled {
		log.Print("database: through a pooler, queries are not stopped by this process; set the pooler's query_timeout (docs/DEPLOY.md §10.6)")
		return connect(ctx, url, max, func(cfg *pgxpool.Config) { cfg.ConnConfig.Tracer = stopped{} })
	}
	return connect(ctx, url, max, func(cfg *pgxpool.Config) {
		cfg.ConnConfig.RuntimeParams["statement_timeout"] = fmt.Sprint(limit.Milliseconds())
		cfg.ConnConfig.Tracer = stopped{}
		cfg.PrepareConn = func(ctx context.Context, c *pgx.Conn) (bool, error) {
			if err := setLimit(ctx, c.PgConn(), limit); err != nil {
				// It broke while it was told: whoever asked left at that
				// moment, or the database had closed it. false: it is thrown
				// away, never put back for the next one to get; who still
				// waits is given another.
				return false, ctx.Err()
			}
			return true, nil
		}
	})
}

// limitIs is where a connection keeps the limit it was given last, when it
// is not the pool's.
const limitIs = "statement_timeout"

// setLimit gives a connection taken from the pool the limit ctx asks for:
// nothing is sent when it has it already, as it nearly always does.
func setLimit(ctx context.Context, c *pgconn.PgConn, usual time.Duration) error {
	want, ok := ctx.Value(limitKey{}).(time.Duration)
	if !ok {
		want = usual
	}
	have, ok := c.CustomData()[limitIs].(time.Duration)
	if !ok {
		have = usual
	}
	if want == have {
		return nil
	}
	if _, err := c.Exec(ctx, fmt.Sprintf("SET statement_timeout = %d", want.Milliseconds())).ReadAll(); err != nil {
		return err
	}
	c.CustomData()[limitIs] = want
	return nil
}

// Stopped says that the database stopped a query: it ran past its limit, or
// an administrator cancelled it.
func Stopped(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "57014"
}

// stopped writes each query the database stopped to the log, whatever its
// caller makes of the error: the words of it, without the values.
type stopped struct{}

type askedKey struct{}

func (stopped) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, askedKey{}, d.SQL)
}

func (stopped) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	if d.Err != nil && Stopped(d.Err) {
		sql, _ := ctx.Value(askedKey{}).(string)
		logStopped(sql, d.Err)
	}
}

func (stopped) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return ctx
}

func (stopped) TraceBatchQuery(_ context.Context, _ *pgx.Conn, d pgx.TraceBatchQueryData) {
	if d.Err != nil && Stopped(d.Err) {
		logStopped(d.SQL, d.Err)
	}
}

func (stopped) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

func logStopped(sql string, err error) {
	sql = strings.Join(strings.Fields(sql), " ")
	if r := []rune(sql); len(r) > 400 {
		sql = string(r[:400]) + "…"
	}
	log.Printf("database: a query was stopped (%v): %s", err, sql)
}
