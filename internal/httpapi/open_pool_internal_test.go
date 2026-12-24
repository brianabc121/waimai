package httpapi

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// TestPoolWatch: the database's connections all in use is "busy" only when
// they stay in use (docs/OPEN_API_DESIGN.md §8.5). A look at one moment
// turned a platform's pushed order away while a page of the back office was
// loading (CI 2026-12-24, e2e/open_platform.cjs).
func TestPoolWatch(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// hold takes every connection, as a loading page's requests do
	hold := func() (free func()) {
		t.Helper()
		var held []*pgxpool.Conn
		for i := 0; i < int(cfg.MaxConns); i++ {
			c, err := pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			held = append(held, c)
		}
		return func() {
			for _, c := range held {
				c.Release()
			}
		}
	}
	var w poolWatch

	// connections to spare: not busy, and nothing waited for
	began := time.Now()
	if w.stuck(ctx, pool, time.Second) || time.Since(began) > 200*time.Millisecond {
		t.Fatalf("an idle pool is stuck, or was waited for (%v)", time.Since(began))
	}

	// all in use, one free again 50 ms later: the call waits for it and goes on
	free := hold()
	time.AfterFunc(50*time.Millisecond, free)
	began = time.Now()
	if w.stuck(ctx, pool, 2*time.Second) {
		t.Fatal("a pool full for 50 ms is stuck")
	}
	if d := time.Since(began); d < 40*time.Millisecond || d > time.Second {
		t.Fatalf("waited %v for the connection, it came after 50 ms", d)
	}
	if w.until.Load() != 0 {
		t.Fatal("remembered as stuck")
	}

	// all in use and staying so: stuck once the wait is over, and the calls
	// after it are told so at once, without each waiting
	free = hold()
	began = time.Now()
	if !w.stuck(ctx, pool, 80*time.Millisecond) || time.Since(began) < 80*time.Millisecond {
		t.Fatalf("a pool that stays full is not stuck, or was not waited for (%v)", time.Since(began))
	}
	began = time.Now()
	if !w.stuck(ctx, pool, 5*time.Second) || time.Since(began) > 200*time.Millisecond {
		t.Fatalf("the next call is not told at once (%v)", time.Since(began))
	}
	free()
	// told so until poolStuckFor is over, then the pool is looked at again
	if !w.stuck(ctx, pool, time.Second) {
		t.Fatal("forgotten before its time")
	}
	w.until.Store(time.Now().UnixNano() - 1)
	if w.stuck(ctx, pool, time.Second) {
		t.Fatal("still stuck with every connection free")
	}

	// a caller that goes away while waiting says nothing about the server
	w.until.Store(0)
	free = hold()
	gone, cancel := context.WithCancel(ctx)
	time.AfterFunc(30*time.Millisecond, cancel)
	if w.stuck(gone, pool, 5*time.Second) || w.until.Load() != 0 {
		t.Fatal("a caller that left made the server busy")
	}
	free()
}
