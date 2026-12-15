package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Tips (rule G8, docs/SERVICE_DESIGN.md §5.12): given at checkout to one of
// the people who served, on top of the bill. A tip is not the store's
// takings: it is not part of the order's amount, takes no promotion, no tax
// and no commission. It is kept in order_tips; the reconciliation and the
// shift report show it apart ("代收小费") with what each person got, and the
// cash ones are in the drawer. A refund of the order leaves its tips alone;
// the store gives a tip back as a step of its own, which is recorded.

// TipInput is a tip given at checkout.
type TipInput struct {
	StaffID int64 `json:"staff_id"`
	Amount  int64 `json:"amount"`
}

// OrderTip is a tip on an order.
type OrderTip struct {
	ID         int64      `json:"id"`
	StaffID    *int64     `json:"staff_id"`
	StaffName  string     `json:"staff_name"`
	Amount     int64      `json:"amount"`
	PayType    string     `json:"pay_type"`
	PayMethod  string     `json:"pay_method"`
	CreatedAt  time.Time  `json:"created_at"`
	RefundedAt *time.Time `json:"refunded_at"`
	RefundNote string     `json:"refund_note"`
}

// loadTips puts the tips on the orders (G8): only service orders have any.
func loadTips(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	rows, err := q.Query(ctx, `SELECT order_id, id, staff_id, staff_name, amount, pay_type, pay_method, created_at, refunded_at, refund_note
		FROM order_tips WHERE order_id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var t OrderTip
		var orderID int64
		if err := rows.Scan(&orderID, &t.ID, &t.StaffID, &t.StaffName, &t.Amount, &t.PayType, &t.PayMethod, &t.CreatedAt,
			&t.RefundedAt, &t.RefundNote); err != nil {
			return err
		}
		if o := byID[orderID]; o != nil {
			o.Tips = append(o.Tips, t)
		}
	}
	return rows.Err()
}

// checkTips checks the tips given at checkout: each to one of the store's
// people, more than 0, and in all no more than ten times the bill (a typo
// guard; a bill paid in full by a card or balance has no limit but 100,000).
func checkTips(ctx context.Context, tx pgx.Tx, branchID int64, tips []TipInput, total int64) (map[int64]string, int64, error) {
	names := map[int64]string{}
	var sum int64
	if len(tips) > 5 {
		return nil, 0, ErrValidation("at most 5 tips")
	}
	for _, t := range tips {
		if t.Amount <= 0 || t.Amount > 100000000 {
			return nil, 0, ErrValidation("a tip is more than 0")
		}
		var name string
		if err := tx.QueryRow(ctx, `SELECT name FROM service_staff WHERE id=$1 AND branch_id=$2`, t.StaffID, branchID).
			Scan(&name); isNoRows(err) {
			return nil, 0, ErrValidation("a tip goes to one of the store's people")
		} else if err != nil {
			return nil, 0, err
		}
		names[t.StaffID] = name
		sum += t.Amount
	}
	if sum > max(10*total, 10000000) {
		return nil, 0, Err(http.StatusUnprocessableEntity, "TIP_TOO_LARGE", "the tips are much more than the bill: check the amount")
	}
	return names, sum, nil
}

// saveTips writes the tips of a payment.
func saveTips(ctx context.Context, tx pgx.Tx, orderID, branchID int64, currency string, tips []TipInput, names map[int64]string,
	payType, method string, channel *int64, actor Actor) error {
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	for _, t := range tips {
		if _, err := tx.Exec(ctx, `INSERT INTO order_tips (order_id, branch_id, staff_id, staff_name, amount, currency, pay_type,
			pay_method, pay_channel_id, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, orderID, branchID, t.StaffID,
			names[t.StaffID], t.Amount, currency, payType, method, channel, by); err != nil {
			return err
		}
	}
	return nil
}

// RefundTip records a tip the store gave back (in the way it came in; cash
// leaves the drawer that day).
func (a *App) RefundTip(ctx context.Context, branchID, tipID int64, note string, actor Actor) error {
	note = strings.TrimSpace(note)
	if note == "" || len([]rune(note)) > 200 {
		return ErrValidation("say why the tip is given back")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var orderID, amount int64
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		err := tx.QueryRow(ctx, `UPDATE order_tips SET refunded_at=now(), refunded_by=$3, refund_note=$4
			WHERE id=$1 AND branch_id=$2 AND refunded_at IS NULL RETURNING order_id, amount`, tipID, branchID, by, note).
			Scan(&orderID, &amount)
		if isNoRows(err) {
			return ErrInvalidState("the tip was given back already")
		} else if err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "tip.refunded", map[string]any{"tip": tipID, "amount": amount,
			"note": note}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}

// ReconTips is the period's tips (G8): kept apart from the takings, by how
// they were paid and by person. Tips count on the day they were given,
// tips given back on the day they went back.
type ReconTips struct {
	Count        int             `json:"count"`
	Total        int64           `json:"total"`
	Cash         int64           `json:"cash"`
	Card         int64           `json:"card"`
	Online       int64           `json:"online"`
	Refunded     int64           `json:"refunded"`
	RefundedCash int64           `json:"refunded_cash"`
	ByStaff      []ReconTipStaff `json:"by_staff"`
}

// ReconTipStaff is what one person got in tips in the period (Count,
// Amount: the tips given in it, whatever became of them later) and what of
// their tips was given back in it (Refunded): the people add up to the
// period's Total and Refunded (review 5b80f72 B13-11).
type ReconTipStaff struct {
	StaffID  *int64 `json:"staff_id"`
	Name     string `json:"name"`
	Count    int    `json:"count"`
	Amount   int64  `json:"amount"`
	Refunded int64  `json:"refunded"`
}

func tipRecon(ctx context.Context, q Querier, branchID int64, brands []int64, w reconWin, out *ReconTips) error {
	out.ByStaff = []ReconTipStaff{}
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+w.in("t.created_at")+`),
			COALESCE(sum(t.amount) FILTER (WHERE `+w.in("t.created_at")+`), 0),
			COALESCE(sum(t.amount) FILTER (WHERE `+w.in("t.created_at")+` AND t.pay_type = 'cash'), 0),
			COALESCE(sum(t.amount) FILTER (WHERE `+w.in("t.created_at")+` AND t.pay_type = 'card'), 0),
			COALESCE(sum(t.amount) FILTER (WHERE `+w.in("t.created_at")+` AND t.pay_type = 'online'), 0),
			COALESCE(sum(t.amount) FILTER (WHERE t.refunded_at IS NOT NULL AND `+w.in("t.refunded_at")+`), 0),
			COALESCE(sum(t.amount) FILTER (WHERE t.refunded_at IS NOT NULL AND `+w.in("t.refunded_at")+` AND t.pay_type = 'cash'), 0)
		FROM order_tips t JOIN branches b ON b.id = t.branch_id JOIN orders o ON o.id = t.order_id
		WHERE t.branch_id = $1 AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))`, branchID, w.from, w.to, brands).
		Scan(&out.Count, &out.Total, &out.Cash, &out.Card, &out.Online, &out.Refunded, &out.RefundedCash); err != nil {
		return err
	}
	rows, err := q.Query(ctx, `SELECT t.staff_id, max(t.staff_name), (count(*) FILTER (WHERE `+w.in("t.created_at")+`))::int,
			COALESCE(sum(t.amount) FILTER (WHERE `+w.in("t.created_at")+`), 0),
			COALESCE(sum(t.amount) FILTER (WHERE t.refunded_at IS NOT NULL AND `+w.in("t.refunded_at")+`), 0)
		FROM order_tips t JOIN branches b ON b.id = t.branch_id JOIN orders o ON o.id = t.order_id
		WHERE t.branch_id = $1 AND (`+w.in("t.created_at")+` OR t.refunded_at IS NOT NULL AND `+w.in("t.refunded_at")+`)
			AND ($4::bigint[] IS NULL OR o.brand_id = ANY($4))
		GROUP BY t.staff_id ORDER BY 4 DESC, 5 DESC, t.staff_id`, branchID, w.from, w.to, brands)
	if err != nil {
		return err
	}
	staff, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReconTipStaff, error) {
		var s ReconTipStaff
		return s, r.Scan(&s.StaffID, &s.Name, &s.Count, &s.Amount, &s.Refunded)
	})
	if err != nil {
		return err
	}
	if staff != nil {
		out.ByStaff = staff
	}
	return nil
}
