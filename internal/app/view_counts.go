package app

import (
	"context"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// How often an entry of the directory and a job were opened is added up in
// memory and written every few seconds, all of them in one statement
// (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP19): writing it was the dearest part
// of opening one, and everybody opening the same one waited for the others.
// A server that dies loses the last seconds of it.
const viewsEvery = 10 * time.Second

// viewed is what is opened, by its table.
type viewed string

const (
	viewedYp   viewed = "yp_entries"
	viewedHire viewed = "hire_posts"
)

type viewCounts struct {
	// on: added up; else each is written at once (PAGE_CACHE_SECONDS is 0)
	on atomic.Bool
	mu sync.Mutex
	n  map[viewed]map[int64]int
}

func (c *viewCounts) add(what viewed, id int64, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = map[viewed]map[int64]int{}
	}
	if c.n[what] == nil {
		c.n[what] = map[int64]int{}
	}
	c.n[what][id] += n
}

func (c *viewCounts) take() map[viewed]map[int64]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.n
	c.n = nil
	return n
}

// countView adds one opening.
func (a *App) countView(ctx context.Context, what viewed, id int64) error {
	if a.views.on.Load() {
		a.views.add(what, id, 1)
		return nil
	}
	_, err := a.DB.Exec(ctx, `UPDATE `+string(what)+` SET views = views + 1 WHERE id=$1`, id)
	return err
}

// SaveViews writes what was added up since the last time; what could not be
// written waits for the next.
func (a *App) SaveViews(ctx context.Context) error {
	var failed error
	for what, n := range a.views.take() {
		ids := slices.Sorted(maps.Keys(n))
		by := make([]int, len(ids))
		for i, id := range ids {
			by[i] = n[id]
		}
		// held in one order: two servers may write the same ones at once
		if _, err := a.DB.Exec(ctx, `WITH held AS (SELECT id FROM `+string(what)+` WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE)
			UPDATE `+string(what)+` x SET views = x.views + v.n FROM unnest($1::bigint[], $2::int[]) v(id, n), held
			WHERE x.id = v.id AND held.id = v.id`, ids, by); err != nil {
			failed = err
			for id, k := range n {
				a.views.add(what, id, k)
			}
		}
	}
	return failed
}

// RunViews writes them every few seconds until ctx is cancelled, then once more.
func (a *App) RunViews(ctx context.Context, logf func(string, ...any)) {
	tick := time.NewTicker(viewsEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := a.SaveViews(last); err != nil {
				logf("views: last save: %v", err)
			}
			return
		case <-tick.C:
			if err := a.SaveViews(ctx); err != nil && ctx.Err() == nil {
				logf("views: save: %v", err)
			}
		}
	}
}
