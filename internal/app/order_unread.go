package app

import "context"

// OrderUnread says which of some orders of a store are of a customer who
// wrote to it and was not read yet (docs/ORDER_UNREAD_DESIGN.md): the order's
// id and how many of their messages are unread, the number beside them on
// 客户消息, or 0 when someone marked the conversation unread by hand. The
// conversation is the customer's, not the order's, so that each of their
// orders has it. An order placed without an account has nobody who could
// write; brands as in ChatCustomerOfOrder: those whose conversation the
// person may open from the order.
func (a *App) OrderUnread(ctx context.Context, branchID int64, ids, brands []int64) (map[int64]int, error) {
	out := map[int64]int{}
	if len(ids) == 0 {
		return out, nil
	}
	mine, args := "", []any{branchID, ids}
	if brands != nil {
		mine, args = ` AND o.brand_id = ANY($3)`, append(args, brands)
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, t.store_unread FROM orders o
		JOIN chat_threads t ON t.branch_id = o.branch_id AND t.customer_id = o.customer_id
		WHERE o.id = ANY($2) AND o.branch_id = $1 AND (t.store_unread > 0 OR t.store_marked_at IS NOT NULL)`+mine, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
