package db

import (
	"bytes"
	"context"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// LT4 (docs/IM_PERF_DESIGN.md): the database stops a query of the API past
// its limit, and the log says which, without its values; WithLimit gives one
// request more, and the next that gets the same connection has the usual
// limit again.
func TestConnectAPIStopsQueries(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	var said bytes.Buffer
	log.SetOutput(&said)
	defer log.SetOutput(os.Stderr)
	ctx := context.Background()
	// one connection, so that every query below gets the same
	p, err := ConnectAPI(ctx, url, 1, 150*time.Millisecond, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	sleep := func(ctx context.Context) error {
		_, err := p.Exec(ctx, `SELECT pg_sleep($1::float8) /* asleep */`, 0.4)
		return err
	}
	if err := sleep(ctx); !Stopped(err) {
		t.Fatalf("past the limit: %v", err)
	}
	if s := said.String(); !strings.Contains(s, "a query was stopped") || !strings.Contains(s, "/* asleep */") || strings.Contains(s, "0.4") {
		t.Fatalf("the log: %q", s)
	}
	if err := sleep(WithLimit(ctx, 10*time.Second)); err != nil {
		t.Fatalf("with more time: %v", err)
	}
	if err := sleep(WithLimit(ctx, 0)); err != nil {
		t.Fatalf("with no limit: %v", err)
	}
	if err := sleep(ctx); !Stopped(err) {
		t.Fatalf("the next one, on the same connection: %v", err)
	}
	// those read in a transaction, and those asked together
	err = pgx.BeginFunc(WithLimit(ctx, 10*time.Second), p, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT pg_sleep(0.4)`)
		return err
	})
	if err != nil {
		t.Fatalf("a transaction with more time: %v", err)
	}
	said.Reset()
	b := &pgx.Batch{}
	b.Queue(`SELECT 1`)
	b.Queue(`SELECT pg_sleep(0.4) /* together */`)
	if err := p.SendBatch(ctx, b).Close(); !Stopped(err) || !strings.Contains(said.String(), "/* together */") {
		t.Fatalf("a batch: %v, the log: %q", err, said.String())
	}
	if err := p.QueryRow(ctx, `SELECT 1/0`).Scan(new(int)); err == nil || Stopped(err) {
		t.Fatalf("another error is not a stop: %v", err)
	}
	// through a pooler nothing is set on its connections
	q, err := ConnectAPI(ctx, url, 1, 150*time.Millisecond, true)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if _, err := q.Exec(ctx, `SELECT pg_sleep(0.3)`); err != nil {
		t.Fatalf("through a pooler: %v", err)
	}
}
