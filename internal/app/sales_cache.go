package app

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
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
	month  brandSales
	adding singleflight.Group
}

// brandSales are the orders each brand took in the last 30 days, "月售" on
// the mall's cards; shared, never written to.
type brandSales struct {
	at time.Time
	n  map[int64]int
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
	r, err := addUp(ctx, c, strconv.FormatInt(branchID, 10)+"/"+strconv.FormatInt(brandID, 10), func(ctx context.Context) (storeSales, error) {
		s := storeSales{at: time.Now()}
		var err error
		if s.sold, s.orders, err = salesCounts(ctx, a.DB, branchID, brandID); err != nil {
			return s, err
		}
		c.put(k, s)
		return s, nil
	})
	return r.sold, r.orders, err
}

// monthSales returns how many orders each brand took in the last 30 days, up
// to salesKeep old: every opening of the mall used to count them for each of
// the stores around (docs/PERFORMANCE_DESIGN.md P18).
func (a *App) monthSales(ctx context.Context) (map[int64]int, error) {
	c := a.sales
	c.mu.Lock()
	s := c.month
	c.mu.Unlock()
	if s.n != nil && time.Since(s.at) < salesKeep {
		return s.n, nil
	}
	s, err := addUp(ctx, c, "month", func(ctx context.Context) (brandSales, error) {
		s := brandSales{at: time.Now(), n: map[int64]int{}}
		err := rowsEach(ctx, a.DB, `SELECT brand_id, count(*) FROM orders WHERE acceptance_status = 'accepted'
			AND created_at > now() - interval '30 days' AND brand_id IS NOT NULL GROUP BY brand_id`, nil, func(row pgx.Rows) error {
			var brand int64
			var n int
			if err := row.Scan(&brand, &n); err != nil {
				return err
			}
			s.n[brand] = n
			return nil
		})
		if err != nil {
			return s, err
		}
		c.mu.Lock()
		c.month = s
		c.mu.Unlock()
		return s, nil
	})
	return s.n, err
}

// addUp runs f once for the requests that ask for the same key together.
func addUp[T any](ctx context.Context, c *salesCache, key string, f func(context.Context) (T, error)) (T, error) {
	var none T
	ch := c.adding.DoChan(key, func() (any, error) {
		// the others waiting get their answer even if the first one leaves
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return f(ctx)
	})
	select {
	case r := <-ch:
		if r.Err != nil {
			return none, r.Err
		}
		return r.Val.(T), nil
	case <-ctx.Done():
		return none, ctx.Err()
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
