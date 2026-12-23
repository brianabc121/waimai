package app

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Where each merchant's orders are placed (docs/PLATFORM_FEE_DESIGN.md Q5,
// §13.4). An order is charged by where it was placed, with no tracing of how
// the customer found the store, so a store could show itself in the mall and
// send its customers to its own link for the lower rate. The platform does
// not stop that; it looks: the completed orders of each merchant by source
// over the last days and the days before, and a mark on the merchants whose
// mall orders gave way to link orders, for a person to look at. Counts of
// orders and their totals only: nothing here is charged or booked.

// FeeSourcePeriods are the lengths of the two periods compared, in days.
var FeeSourcePeriods = []int{7, 30, 90}

const (
	// feeSourceMinMall: mall orders in the period before, below which a
	// merchant's shares say too little to mark it.
	feeSourceMinMall = 10
	// feeSourceDrop: by how many points the mall's share of the orders
	// customers placed themselves (mall and link) fell, for the mark.
	feeSourceDrop = 20
)

// FeeSourceCount is a merchant's completed orders of a period by where they
// were placed. Own: entered by the store's people (staff, tables, walk-ins);
// Apps: the delivery apps'. The amounts are the orders' totals.
type FeeSourceCount struct {
	Mall       int   `json:"mall"`
	MallAmount int64 `json:"mall_amount"`
	Web        int   `json:"web"`
	WebAmount  int64 `json:"web_amount"`
	Own        int   `json:"own"`
	Apps       int   `json:"apps"`
	// MallShare: the mall's part of the orders customers placed themselves
	// (mall and link), in percent; nil when there were none.
	MallShare *int `json:"mall_share"`
}

func (c *FeeSourceCount) share() {
	if n := c.Mall + c.Web; n > 0 {
		s := (c.Mall*100 + n/2) / n
		c.MallShare = &s
	}
}

// FeeSourceRow is a merchant's orders of one currency, now and before.
type FeeSourceRow struct {
	MerchantID   int64          `json:"merchant_id"`
	MerchantName string         `json:"merchant_name"`
	Stores       int            `json:"stores"`
	Currency     string         `json:"currency"`
	Now          FeeSourceCount `json:"now"`
	Before       FeeSourceCount `json:"before"`
	// Drop: by how many points the mall's share fell (below 0: it rose);
	// nil when one of the periods has no share. Watch: marked for a look.
	Drop  *int `json:"drop"`
	Watch bool `json:"watch"`
}

// FeeSourceBoard is the platform's 来源占比 list.
type FeeSourceBoard struct {
	Days int            `json:"days"`
	Rows []FeeSourceRow `json:"rows"`
	// Watched: how many rows are marked. MinMall and DropPoints: the rule
	// of the mark, for the page to say.
	Watched    int `json:"watched"`
	MinMall    int `json:"min_mall"`
	DropPoints int `json:"drop_points"`
}

// AdminFeeSources lists the merchants with completed orders in the last
// 2 × days days by where the orders were placed: the marked first, then
// those with the most orders customers placed themselves. q finds a
// merchant by its name.
func (a *App) AdminFeeSources(ctx context.Context, days int, q string) (*FeeSourceBoard, error) {
	if days == 0 {
		days = 30
	}
	if !slices.Contains(FeeSourcePeriods, days) {
		return nil, ErrValidation("days is 7, 30 or 90")
	}
	out := &FeeSourceBoard{Days: days, Rows: []FeeSourceRow{}, MinMall: feeSourceMinMall, DropPoints: feeSourceDrop}
	err := rowsEach(ctx, a.DB, `SELECT f.merchant_id, m.name,
			(SELECT count(*) FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL)::int, f.currency,
			count(*) FILTER (WHERE w.cur AND f.source = 'mall')::int, COALESCE(sum(o.total) FILTER (WHERE w.cur AND f.source = 'mall'), 0)::bigint,
			count(*) FILTER (WHERE w.cur AND f.source = 'web')::int, COALESCE(sum(o.total) FILTER (WHERE w.cur AND f.source = 'web'), 0)::bigint,
			count(*) FILTER (WHERE w.cur AND f.source IN ('staff', 'dine_in', 'walk_in'))::int,
			count(*) FILTER (WHERE w.cur AND f.source = 'platform')::int,
			count(*) FILTER (WHERE NOT w.cur AND f.source = 'mall')::int, COALESCE(sum(o.total) FILTER (WHERE NOT w.cur AND f.source = 'mall'), 0)::bigint,
			count(*) FILTER (WHERE NOT w.cur AND f.source = 'web')::int, COALESCE(sum(o.total) FILTER (WHERE NOT w.cur AND f.source = 'web'), 0)::bigint,
			count(*) FILTER (WHERE NOT w.cur AND f.source IN ('staff', 'dine_in', 'walk_in'))::int,
			count(*) FILTER (WHERE NOT w.cur AND f.source = 'platform')::int
		FROM order_fees f JOIN orders o ON o.id = f.order_id JOIN merchants m ON m.id = f.merchant_id
			CROSS JOIN LATERAL (SELECT o.completed_at > now() - make_interval(days => $1) AS cur) w
		WHERE o.completed_at > now() - make_interval(days => 2 * $1) AND ($2 = '' OR m.name ILIKE '%' || $2 || '%')
		GROUP BY f.merchant_id, m.id, m.name, f.currency`, []any{days, strings.TrimSpace(q)}, func(r pgx.Rows) error {
		var x FeeSourceRow
		if err := r.Scan(&x.MerchantID, &x.MerchantName, &x.Stores, &x.Currency,
			&x.Now.Mall, &x.Now.MallAmount, &x.Now.Web, &x.Now.WebAmount, &x.Now.Own, &x.Now.Apps,
			&x.Before.Mall, &x.Before.MallAmount, &x.Before.Web, &x.Before.WebAmount, &x.Before.Own, &x.Before.Apps); err != nil {
			return err
		}
		x.Now.share()
		x.Before.share()
		x.Drop, x.Watch = feeSourceMark(x.Now, x.Before)
		if x.Watch {
			out.Watched++
		}
		out.Rows = append(out.Rows, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(out.Rows, func(x, y FeeSourceRow) int {
		if x.Watch != y.Watch {
			if x.Watch {
				return -1
			}
			return 1
		}
		if d := (y.Now.Mall + y.Now.Web) - (x.Now.Mall + x.Now.Web); d != 0 {
			return d
		}
		if x.MerchantID != y.MerchantID {
			return int(x.MerchantID - y.MerchantID)
		}
		return strings.Compare(x.Currency, y.Currency)
	})
	return out, nil
}

// feeSourceMark says by how many points the mall's share fell from one
// period to the next, and whether that is worth a look: the merchant had
// enough mall orders before to judge by, the share fell by feeSourceDrop
// points or more, and its link orders grew.
func feeSourceMark(now, before FeeSourceCount) (*int, bool) {
	if now.MallShare == nil || before.MallShare == nil {
		return nil, false
	}
	drop := *before.MallShare - *now.MallShare
	return &drop, before.Mall >= feeSourceMinMall && drop >= feeSourceDrop && now.Web > before.Web
}
