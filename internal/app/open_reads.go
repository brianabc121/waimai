package app

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What the stable open API reads (docs/OPEN_API_DESIGN.md §6.2, batch 1):
// stores, the catalog and orders. The HTTP layer shapes the answers; the
// reads here only find the rows, with the same loaders the back office uses.

// OpenStatuses are the order statuses the open API filters by: the
// customer-facing display status (DisplayStatus).
var OpenStatuses = []string{"pending_acceptance", "preparing", "awaiting_rider", "ready_for_pickup",
	"out_for_delivery", "rider_arrived", "delivered", "picked_up", "completed", "delivery_failed",
	"rejected", "cancelled"}

// displayStatusSQL is DisplayStatus in SQL, so that a page of orders can be
// filtered by it; TestOpenDisplayStatusSQL keeps the two the same.
const displayStatusSQL = `CASE
	WHEN o.acceptance_status = 'rejected' THEN 'rejected'
	WHEN o.acceptance_status = 'cancelled' THEN 'cancelled'
	WHEN o.acceptance_status = 'pending' THEN 'pending_acceptance'
	WHEN o.fulfillment_status = 'delivered' THEN 'delivered'
	WHEN o.fulfillment_status = 'picked_up' THEN 'picked_up'
	WHEN o.fulfillment_status = 'dined' THEN 'completed'
	WHEN o.fulfillment_status = 'delivery_failed' THEN 'delivery_failed'
	WHEN o.fulfillment_status = 'arrived' THEN 'rider_arrived'
	WHEN o.fulfillment_status = 'out_for_delivery' THEN 'out_for_delivery'
	WHEN o.fulfillment_status = 'awaiting_pickup' THEN 'ready_for_pickup'
	WHEN o.fulfillment_status = 'awaiting_handoff' THEN 'awaiting_rider'
	ELSE 'preparing' END`

// DisplayStatusSQL is exposed for the test that keeps it in step.
func DisplayStatusSQL() string { return displayStatusSQL }

// OpenRangeMax is the longest time range one list reads (§6.4 时间范围).
const OpenRangeMax = 31 * 24 * time.Hour

// OpenFieldError is a 422 naming the field that is wrong (§6.4 错误).
func OpenFieldError(field, msg string) *Error {
	return ErrD(http.StatusUnprocessableEntity, "VALIDATION", msg, map[string]any{"field": field})
}

// OpenCursor is where a page ended: the time it was sorted by and the
// order number. Not the id: the cursor goes to whoever has the key, and the
// ids of two cursors would tell how many orders the platform took between
// them (docs/ORDER_NO_DESIGN.md §5.2, Q9; review 4985cb9 D-4).
type OpenCursor struct {
	At time.Time
	No string
}

// OpenOrderQuery is one page of a store's orders.
type OpenOrderQuery struct {
	BranchID int64
	// Statuses are display statuses (OpenStatuses); none means all.
	Statuses []string
	// Kind is goods, service or parcel; "" means all.
	Kind string
	// UpdatedSince lists what changed at or after it, oldest change first.
	// Otherwise CreatedFrom..CreatedTo, newest first.
	UpdatedSince *time.Time
	CreatedFrom  time.Time
	CreatedTo    time.Time
	Limit        int
	After        *OpenCursor
}

var ErrOpenRange = ErrD(http.StatusUnprocessableEntity, "RANGE_TOO_LONG",
	"a list reads at most 31 days at a time; use an export for longer", map[string]any{"max_days": 31})

// OpenOrderMeta is what the open API says of an order beyond the order: when
// it last changed and the business day it counts in ("" before it had one).
type OpenOrderMeta struct {
	UpdatedAt    time.Time
	BusinessDate string
	// Fee is the platform's fee of the order (docs/PLATFORM_FEE_DESIGN.md
	// §4.14): nil when it has none.
	Fee *OrderFee
}

// OpenOrders reads one page of the store's orders. It returns the orders,
// their meta, and the cursor of the next page (nil at the end).
func (a *App) OpenOrders(ctx context.Context, q OpenOrderQuery) ([]*Order, map[int64]OpenOrderMeta, *OpenCursor, error) {
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 50
	}
	args := []any{q.BranchID}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	// one a friend of the customer pays first is not the store's yet (DF3)
	where := `o.branch_id = $1 AND NOT o.awaiting_payer`
	if len(q.Statuses) > 0 {
		where += ` AND (` + displayStatusSQL + `) = ANY(` + arg(q.Statuses) + `)`
	}
	if q.Kind != "" {
		where += ` AND o.kind = ` + arg(q.Kind)
	}
	col, desc := "o.updated_at", false
	if q.UpdatedSince != nil {
		where += ` AND o.updated_at >= ` + arg(*q.UpdatedSince)
	} else {
		if q.CreatedTo.Sub(q.CreatedFrom) > OpenRangeMax {
			return nil, nil, nil, ErrOpenRange
		}
		if !q.CreatedTo.After(q.CreatedFrom) {
			return nil, nil, nil, OpenFieldError("created_to", "must be after created_from")
		}
		col, desc = "o.created_at", true
		where += ` AND o.created_at >= ` + arg(q.CreatedFrom) + ` AND o.created_at < ` + arg(q.CreatedTo)
	}
	order := ` ORDER BY ` + col + `, o.order_no`
	if desc {
		order = ` ORDER BY ` + col + ` DESC, o.order_no DESC`
	}
	if q.After != nil {
		cmp := ">"
		if desc {
			cmp = "<"
		}
		where += ` AND (` + col + `, o.order_no) ` + cmp + ` (` + arg(q.After.At) + `::timestamptz, ` + arg(q.After.No) + `::text)`
	}
	// the page's ids first: the full loader then reads only those
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.order_no, o.updated_at, COALESCE(o.biz_date::text, ''), `+col+`
		FROM orders o WHERE `+where+order+` LIMIT `+strconv.Itoa(q.Limit+1), args...)
	if err != nil {
		return nil, nil, nil, err
	}
	var ids []int64
	meta := map[int64]OpenOrderMeta{}
	var last OpenCursor
	more := false
	for rows.Next() {
		var id int64
		var no string
		var m OpenOrderMeta
		var at time.Time
		if err := rows.Scan(&id, &no, &m.UpdatedAt, &m.BusinessDate, &at); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		if len(ids) == q.Limit {
			more = true // the extra row only says there is a next page
			continue
		}
		ids = append(ids, id)
		meta[id] = m
		last = OpenCursor{At: at, No: no}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	if len(ids) == 0 {
		return []*Order{}, meta, nil, nil
	}
	list, err := queryOrders(ctx, a.DB, `o.id = ANY($1)`, ids)
	if err != nil {
		return nil, nil, nil, err
	}
	fees, err := a.orderFees(ctx, ids)
	if err != nil {
		return nil, nil, nil, err
	}
	for id, f := range fees {
		m := meta[id]
		m.Fee = f
		meta[id] = m
	}
	byID := map[int64]*Order{}
	for _, o := range list {
		byID[o.ID] = o
	}
	out := make([]*Order, 0, len(ids))
	for _, id := range ids {
		if o := byID[id]; o != nil {
			out = append(out, o)
		}
	}
	var next *OpenCursor
	if more {
		next = &last
	}
	return out, meta, next, nil
}

// OpenOrder reads one order and its meta.
func (a *App) OpenOrder(ctx context.Context, orderID int64) (*Order, OpenOrderMeta, error) {
	var m OpenOrderMeta
	o, err := loadOrder(ctx, a.DB, orderID)
	if err != nil {
		return nil, m, err
	}
	if err = a.DB.QueryRow(ctx, `SELECT updated_at, COALESCE(biz_date::text, '') FROM orders WHERE id=$1`, orderID).
		Scan(&m.UpdatedAt, &m.BusinessDate); err != nil {
		return o, m, err
	}
	fees, err := a.orderFees(ctx, []int64{orderID})
	m.Fee = fees[orderID]
	return o, m, err
}

// OpenMaskPhone keeps only the calling code and the last four digits of a
// phone (§6.7): "+639171234567" is "+63••••••4567".
func OpenMaskPhone(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	dial, local := splitDial(p)
	if dial == "" || len(local) < 6 {
		return "••••"
	}
	return "+" + dial + strings.Repeat("•", len(local)-4) + local[len(local)-4:]
}

// OpenStore is a store as the open API shows it: the store and its brands.
type OpenStore struct {
	Branch *Branch
	Brands []*Brand
}

// OpenStores reads the stores a key reaches, each with its brands; lang, when
// set, fills in the store's name in that language.
func (a *App) OpenStores(ctx context.Context, ids []int64, lang string) ([]OpenStore, error) {
	out := []OpenStore{}
	for _, id := range ids {
		b, err := a.BranchByID(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		if lang != "" {
			if err := localizeBranch(ctx, a.DB, b, lang); err != nil {
				return nil, err
			}
		}
		brands, err := a.ListBrands(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, OpenStore{Branch: b, Brands: brands})
	}
	return out, nil
}

// OpenCatalog is a store's categories and goods, in lang when set; with a
// brand, the brand's own menu with its names and prices when it has one.
func (a *App) OpenCatalog(ctx context.Context, branchID, brandID int64, lang string) ([]Category, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	var cats []Category
	if brandID != 0 {
		br, err := loadBrand(ctx, a.DB, branchID, brandID)
		if err != nil {
			return nil, err
		}
		cats, err = brandMenuCategories(ctx, a.DB, branchID, br, false)
		if err != nil {
			return nil, err
		}
	} else if cats, err = loadMenu(ctx, a.DB, branchID, false); err != nil {
		return nil, err
	}
	if lang == "" {
		return cats, nil
	}
	loc, err := localeFor(ctx, a.DB, b, lang)
	if err != nil || loc == nil {
		return cats, err
	}
	for i := range cats {
		entity := "category"
		if cats[i].brand {
			entity = "brand_category"
		}
		cats[i].NameTr = loc.text(entity, cats[i].ID, "name", cats[i].Name, cats[i].NameEn)
		for j := range cats[i].Items {
			loc.item(&cats[i].Items[j])
		}
	}
	return cats, nil
}

// OpenItemSale is what one good sold in the days asked, on the takings
// page's terms (goodsSold): the lines of orders paid on those days, lines
// given back and gifts left out, each at what it brought in after the
// store's discounts and without tax. Lines whose good is gone keep their
// name and have no item.
type OpenItemSale struct {
	ItemID int64  `json:"item_id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Qty    int    `json:"qty"`
	Amount int64  `json:"amount"`
}

// OpenItemSales sums the store's goods sold over its days from..to
// (YYYY-MM-DD, at most 31 days), the most portions first, as the head
// office's sales report does for one store.
func (a *App) OpenItemSales(ctx context.Context, branchID int64, from, to string) ([]OpenItemSale, error) {
	if err := openDays(from, to); err != nil {
		return nil, err
	}
	lines, err := goodsSold(ctx, a.DB, reconWin{from: from, to: to}, branchID, nil, "")
	if err != nil {
		return nil, err
	}
	out := []OpenItemSale{}
	at := map[string]int{}
	for _, l := range lines[branchID] {
		key := "item:" + strconv.FormatInt(l.item, 10)
		if l.item == 0 {
			key = "line:" + l.name
		}
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key] = i
			out = append(out, OpenItemSale{ItemID: l.item, Code: l.code, Name: l.name})
		}
		out[i].Qty += l.qty
		out[i].Amount += l.base
	}
	slices.SortStableFunc(out, func(x, y OpenItemSale) int {
		if c := cmp.Compare(y.Qty, x.Qty); c != 0 {
			return c
		}
		if c := cmp.Compare(y.Amount, x.Amount); c != 0 {
			return c
		}
		return cmp.Compare(x.Name, y.Name)
	})
	return out, nil
}

// OpenSalesDay is one of the store's days: the orders paid on it and what
// they came to (receivableSQL), so the days add up to the period's takings.
type OpenSalesDay struct {
	Day     string `json:"business_date"`
	Orders  int    `json:"orders"`
	Takings int64  `json:"takings"`
}

// OpenDaily is the store's takings over its days from..to: the takings
// page's reconciliation of the whole period and the same orders day by day.
type OpenDaily struct {
	*Reconcile
	Days []OpenSalesDay
}

// OpenDailySales reads the takings of days from..to (at most 31 days).
func (a *App) OpenDailySales(ctx context.Context, branchID int64, from, to string) (*OpenDaily, error) {
	if err := openDays(from, to); err != nil {
		return nil, err
	}
	r, err := a.Reconciliation(ctx, branchID, nil, from, to)
	if err != nil {
		return nil, err
	}
	cells, err := salesCells(ctx, a.DB, reconWin{from: from, to: to}, branchID, nil, "", `(o.paid_at AT TIME ZONE b.timezone)::date::text`)
	if err != nil {
		return nil, err
	}
	out := &OpenDaily{Reconcile: r, Days: []OpenSalesDay{}}
	for day, c := range cells[branchID] {
		out.Days = append(out.Days, OpenSalesDay{Day: day, Orders: c.Count, Takings: c.Amount})
	}
	slices.SortFunc(out.Days, func(x, y OpenSalesDay) int { return cmp.Compare(x.Day, y.Day) })
	return out, nil
}

// openDays checks a period of the store's days asked over the open API:
// both days, in order, at most 31 days.
func openDays(from, to string) error {
	f, err1 := time.Parse("2006-01-02", from)
	t, err2 := time.Parse("2006-01-02", to)
	switch {
	case err1 != nil:
		return OpenFieldError("from", "a day like 2026-12-15")
	case err2 != nil:
		return OpenFieldError("to", "a day like 2026-12-15")
	case t.Before(f):
		return OpenFieldError("to", "must not be before from")
	case t.Sub(f) >= OpenRangeMax:
		return ErrOpenRange
	}
	return nil
}

// OpenDays is openDays for the handlers.
func OpenDays(from, to string) error { return openDays(from, to) }
