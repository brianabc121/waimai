package app

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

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

// newMonthSales keeps one answer: every brand's orders of the last 30 days,
// "月售" on the mall's cards.
func newMonthSales() *keep.Store[map[int64]int] { return keep.New[map[int64]int](salesKeep, 1) }

// monthSales returns how many orders each brand took in the last 30 days, up
// to salesKeep old: every opening of the mall used to count them for each of
// the stores around (docs/PERFORMANCE_DESIGN.md P18). Shared, never written to.
func (a *App) monthSales(ctx context.Context) (map[int64]int, error) {
	sold, _, err := a.monthly.Get(ctx, "", func(ctx context.Context) (map[int64]int, error) {
		sold := map[int64]int{}
		err := rowsEach(ctx, a.DB, `SELECT brand_id, count(*) FROM orders WHERE acceptance_status = 'accepted'
			AND created_at > now() - interval '30 days' AND brand_id IS NOT NULL GROUP BY brand_id`, nil, func(r pgx.Rows) error {
			var brand int64
			var n int
			if err := r.Scan(&brand, &n); err != nil {
				return err
			}
			sold[brand] = n
			return nil
		})
		return sold, err
	})
	return sold, err
}
