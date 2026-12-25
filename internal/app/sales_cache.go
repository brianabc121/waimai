package app

import (
	"context"
	"strconv"
	"time"

	"github.com/brianabc121/waimai/internal/keep"
)

// salesKeep is how old the sales shown on a store's page may be. They are a
// hint of what is popular and nothing is reckoned from them; prices, stock,
// sold out and opening hours are read afresh each time
// (docs/PERFORMANCE_DESIGN.md P7, Q3).
const salesKeep = 5 * time.Minute

type storeSales struct {
	sold   map[int64]int // by item; shared, never written to
	orders int
}

func newSales() *keep.Store[storeSales] { return keep.New[storeSales](salesKeep, 5000) }

// storeSales returns how many of each item were ordered and how many orders
// the store took, up to salesKeep old: adding them up goes over every order
// the store ever had.
func (a *App) storeSales(ctx context.Context, branchID, brandID int64) (map[int64]int, int, error) {
	s, _, err := a.sales.Get(ctx, strconv.FormatInt(branchID, 10)+"/"+strconv.FormatInt(brandID, 10), func(ctx context.Context) (s storeSales, err error) {
		s.sold, s.orders, err = salesCounts(ctx, a.DB, branchID, brandID)
		return s, err
	})
	return s.sold, s.orders, err
}
