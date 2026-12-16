package app

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Money a key moves (docs/OPEN_API_DESIGN.md §6.6, rule KF6). A key with
// 动钱 on calls the back office's own functions for refunds, voids, the
// discount at checkout and the platform's charges; each of them counts
// what it moved here, in its own transaction, against the key's cap for
// the day in the store's currency. Over the cap the whole operation is
// refused (403 API_MONEY_CAP) and nothing of it stays: no refund, no
// voucher, no count. A person at the back office is never counted.

// What a key's money move was.
const (
	MoveRefund            = "refund"
	MoveVoid              = "void"
	MoveDiscount          = "discount"
	MovePlatformFee       = "platform_fee"
	MovePlatformDeduction = "platform_deduction"
	MoveTopup             = "topup"
	MoveTopupRevoke       = "topup_revoke"
	MoveStoredCashout     = "stored_cashout"
	// MoveAddress: another area of an order's place (docs/ORDER_EDIT_DESIGN.md
	// §10, GZ13), what the customer pays less
	MoveAddress = "address"
)

// keyMoneyMove counts amount against the cap of the key whose account
// actor is; a person passes untouched. Call it last in the transaction: it
// locks the key, and a lock taken last never waits in a circle with the
// order's and the wallet's, which are taken before it everywhere. Money of
// an order is in the order's currency, kept when the store changed its own
// since (review a8647ba C-2); a top-up or a cash-out in the store's.
func keyMoneyMove(ctx context.Context, tx pgx.Tx, actor Actor, branchID int64, kind string, amount, orderID, refID int64) error {
	if actor.ID == 0 || actor.Type != "staff" {
		return nil
	}
	var keyID int64
	var on bool
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT id, money, money_caps FROM api_keys WHERE user_id=$1 FOR UPDATE`, actor.ID).
		Scan(&keyID, &on, &raw)
	if isNoRows(err) {
		return nil // a person
	} else if err != nil {
		return err
	}
	if !on {
		return ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "this moves money: the owner turns on 动钱 on the key",
			map[string]any{"why": "money_off"})
	}
	amount = max(amount, 0)
	var currency string
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT o.currency FROM orders o WHERE o.id = $2), b.currency)
		FROM branches b WHERE b.id=$1`, branchID, orderID).Scan(&currency); err != nil {
		return err
	}
	day, err := storeToday(ctx, tx, branchID, time.Now())
	if err != nil {
		return err
	}
	caps := map[string]int64{}
	_ = json.Unmarshal(raw, &caps)
	limit := caps[currency] // none set = 0: nothing more may move, 0 still may (review a8647ba C2-3)
	var used int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM api_money_moves WHERE key_id=$1 AND currency=$2 AND day=$3`,
		keyID, currency, day).Scan(&used); err != nil {
		return err
	}
	if used+amount > limit {
		return ErrD(http.StatusForbidden, "API_MONEY_CAP", "the key may not move this much money today: the owner sets its daily cap",
			map[string]any{"currency": currency, "cap": limit, "used": used, "amount": amount})
	}
	var order, ref *int64
	if orderID != 0 {
		order = &orderID
	}
	if refID != 0 {
		ref = &refID
	}
	_, err = tx.Exec(ctx, `INSERT INTO api_money_moves (key_id, branch_id, currency, day, kind, amount, order_id, ref_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, keyID, branchID, currency, day, kind, amount, order, ref)
	return err
}

// isKey says whether the actor is an open API key's account, and whether
// the key has perm ticked (perm "" asks only the first). A key brings no
// approval (X-Approval is refused at the door); where a person needs one, a
// key "only looks at whether it has that permission" and is held by its
// daily cap, which only the owner sets (docs/OPEN_API_DESIGN.md §6.6).
func isKey(ctx context.Context, q Querier, actor Actor, perm string) (key, has bool, err error) {
	if actor.ID == 0 || actor.Type != "staff" {
		return false, false, nil
	}
	err = q.QueryRow(ctx, `SELECT true, $2 = '' OR $2 = ANY(perms) FROM api_keys WHERE user_id=$1`, actor.ID, perm).Scan(&key, &has)
	if isNoRows(err) {
		return false, false, nil
	}
	return key, has, err
}

// keyDiscountMove counts a discount at checkout a key gave (KF6): what the
// order takes off at checkout now (the percentage and the round-off or the
// typed amount) beyond what it took off before this transaction. Giving the
// same discount again counts nothing; taking it away gives nothing back.
func keyDiscountMove(ctx context.Context, tx pgx.Tx, orderID int64, t Totals, actor Actor) error {
	if actor.ID == 0 || actor.Type != "staff" {
		return nil
	}
	var branchID, before int64
	if err := tx.QueryRow(ctx, `SELECT o.branch_id, COALESCE((SELECT e.staff_discount + e.round_off FROM order_money_events e
		WHERE e.order_id = o.id AND e.tx <> txid_current() ORDER BY e.id DESC LIMIT 1), 0)
		FROM orders o WHERE o.id=$1`, orderID).Scan(&branchID, &before); err != nil {
		return err
	}
	return keyMoneyMove(ctx, tx, actor, branchID, MoveDiscount, t.StaffDiscount+t.RoundOff-before, orderID, 0)
}

// keyDiscountGrowth counts what an add-on adds to a discount at checkout
// (KF6): the percentage taken off goes on to the new goods (CHECKOUT_DISCOUNT
// §5.4), and a key adding them gives that much more. Only the growth beyond
// what the order took off before this transaction is counted; an add-on
// that takes nothing more off moves no money and needs no 动钱 (review
// a8647ba C2-2).
func keyDiscountGrowth(ctx context.Context, tx pgx.Tx, orderID int64, t Totals, actor Actor) error {
	if actor.ID == 0 || actor.Type != "staff" {
		return nil
	}
	var branchID, before int64
	if err := tx.QueryRow(ctx, `SELECT o.branch_id, COALESCE((SELECT e.staff_discount + e.round_off FROM order_money_events e
		WHERE e.order_id = o.id AND e.tx <> txid_current() ORDER BY e.id DESC LIMIT 1), 0)
		FROM orders o WHERE o.id=$1`, orderID).Scan(&branchID, &before); err != nil {
		return err
	}
	if t.StaffDiscount+t.RoundOff <= before {
		return nil
	}
	return keyMoneyMove(ctx, tx, actor, branchID, MoveDiscount, t.StaffDiscount+t.RoundOff-before, orderID, 0)
}

// keyMoneyToday is what each key moved today (the store's day of each
// move), by currency.
func keyMoneyToday(ctx context.Context, q Querier, keyIDs []int64) (map[int64]map[string]int64, error) {
	out := map[int64]map[string]int64{}
	if len(keyIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT m.key_id, m.currency, sum(m.amount) FROM api_money_moves m JOIN branches b ON b.id = m.branch_id
		WHERE m.key_id = ANY($1) AND m.day >= current_date - 1 AND m.day = (now() AT TIME ZONE b.timezone)::date
		GROUP BY 1, 2`, keyIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, amount int64
		var cur string
		if err := rows.Scan(&id, &cur, &amount); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]int64{}
		}
		out[id][cur] = amount
	}
	return out, rows.Err()
}
