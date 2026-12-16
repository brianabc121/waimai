package app

import (
	"context"
	"net/http"
	"time"

	"github.com/brianabc121/waimai/internal/orderno"
)

// The platform-wide order number (docs/ORDER_NO_DESIGN.md): the database
// gives every order one when it is made (migration 00297); here staff find
// orders by it.

// OrderHit is an order found by its number.
type OrderHit struct {
	ID          int64     `json:"id"`
	OrderNo     string    `json:"order_no"`
	PublicNo    string    `json:"public_no"`
	Kind        string    `json:"kind"`
	OrderType   string    `json:"order_type"`
	ServiceType string    `json:"service_type"`
	Status      string    `json:"display_status"`
	Total       int64     `json:"total"`
	Currency    string    `json:"currency"`
	CreatedAt   time.Time `json:"created_at"`
	Timezone    string    `json:"timezone"`
}

// orderLookupDays is how far back a tail (the last 6 digits) is looked for
// in a store (§4.6): a whole number finds an order of any day.
const orderLookupDays = 31

// ErrOrderNoWrong: 20 digits whose check digit is wrong, looked for nowhere.
var ErrOrderNoWrong = Err(http.StatusUnprocessableEntity, "ORDER_NO_WRONG", "the order number is wrong: please check it")

// LookupOrderNo finds a store's orders by what staff typed: a whole order
// number, or its last 6 digits among the last 31 days' orders. Anything else
// is no order number and finds nothing; 20 digits with a wrong check digit
// are ErrOrderNoWrong.
func (a *App) LookupOrderNo(ctx context.Context, branchID int64, q string) ([]OrderHit, error) {
	kind, d := orderno.Read(q)
	where, args := "", []any{branchID, d}
	switch kind {
	case orderno.Wrong:
		return nil, ErrOrderNoWrong
	case orderno.Whole:
		where = `o.order_no = $2`
	case orderno.Tail:
		where = `o.order_no LIKE '%' || $2 AND o.created_at > now() - make_interval(days => $3)`
		args = append(args, orderLookupDays)
	default:
		return []OrderHit{}, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.order_no, o.public_no, o.kind, o.order_type, o.service_type,
		o.acceptance_status, o.fulfillment_status, o.total, o.currency, o.created_at, b.timezone
		FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.branch_id = $1 AND `+where+` ORDER BY o.created_at DESC LIMIT 20`, args...)
	if err != nil {
		return nil, wrap("order lookup", err)
	}
	defer rows.Close()
	out := []OrderHit{}
	for rows.Next() {
		var h OrderHit
		var acceptance, fulfillment string
		if err := rows.Scan(&h.ID, &h.OrderNo, &h.PublicNo, &h.Kind, &h.OrderType, &h.ServiceType, &acceptance,
			&fulfillment, &h.Total, &h.Currency, &h.CreatedAt, &h.Timezone); err != nil {
			return nil, err
		}
		h.Status = DisplayStatus(acceptance, fulfillment)
		out = append(out, h)
	}
	return out, rows.Err()
}
