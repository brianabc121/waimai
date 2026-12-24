package app

import (
	"context"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// salesKeep is how old the sales shown on a store's page may be. They are a
// hint of what is popular and nothing is reckoned from them; prices, stock,
// sold out and opening hours are read afresh each time
// (docs/PERFORMANCE_DESIGN.md P7, Q3).
const salesKeep = 5 * time.Minute

// salesCache keeps what salesCounts added up: it goes over every order the
// store ever had, which used to happen at each opening of the page.
type salesCache struct {
	mu     sync.Mutex
	m      map[salesKey]storeSales
	adding singleflight.Group
}

type salesKey struct{ branch, brand int64 }

type storeSales struct {
	at     time.Time
	sold   map[int64]int // by item; shared, never written to
	orders int
}

// storeSales returns how many of each item were ordered and how many orders
// the store took, up to salesKeep old. Requests that come together wait for
// one adding up.
func (a *App) storeSales(ctx context.Context, branchID, brandID int64) (map[int64]int, int, error) {
	c, k := a.sales, salesKey{branchID, brandID}
	c.mu.Lock()
	s, ok := c.m[k]
	c.mu.Unlock()
	if ok && time.Since(s.at) < salesKeep {
		return s.sold, s.orders, nil
	}
	ch := c.adding.DoChan(strconv.FormatInt(branchID, 10)+"/"+strconv.FormatInt(brandID, 10), func() (any, error) {
		// the others waiting get their answer even if the first one leaves
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		s := storeSales{at: time.Now()}
		var err error
		if s.sold, s.orders, err = salesCounts(ctx, a.DB, branchID, brandID); err != nil {
			return nil, err
		}
		c.put(k, s)
		return s, nil
	})
	select {
	case r := <-ch:
		if r.Err != nil {
			return nil, 0, r.Err
		}
		s := r.Val.(storeSales)
		return s.sold, s.orders, nil
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
}

// put keeps the numbers, and lets go of the old ones now and then so that
// stores nobody opens any more take no room.
func (c *salesCache) put(k salesKey, s storeSales) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[salesKey]storeSales{}
	}
	if len(c.m) >= 500 {
		for k, old := range c.m {
			if time.Since(old.at) >= salesKeep {
				delete(c.m, k)
			}
		}
	}
	c.m[k] = s
}
