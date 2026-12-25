package app

import (
	"context"
	"crypto/hmac"
	"errors"

	"github.com/jackc/pgx/v5"
)

// A code a customer gave the staff (the texted code, the balance pay code)
// is looked at before the work that uses it begins, in a transaction of its
// own (review 21f1e0c B02+B03+B04-2, B02+B03+B04-4):
//
//   - the looks at one customer's pay code, and at one texted code, go one
//     at a time (a lock by the customer, by the code), and a wrong try is
//     counted before the next look reads the count. Before, the count was
//     read with no lock: tries sent together on many orders each read "under
//     5" and all were compared;
//   - the wrong try stays though the work fails, without a second
//     connection. Before, it was written on another connection while the
//     work's transaction held its own: with as many requests at once as the
//     pool has connections, none could count its try, and all hung.
//
// The work's own transaction then only takes what the gate found (usePayCode,
// useCreditVerify, checkPackCode, checkTopupCode): a wrong code is refused
// there as before, and a right one is checked once more as it is used up, so
// a code used up or replaced in between is refused too (not counted: no
// guess gets there without the gate).

// codeLook is what the gate found. A request cannot set it.
type codeLook struct {
	done bool
	err  error
}

// codeFor is what a code is given for: to pay an order from the balance
// (orderID, or branchID while the desk's order is being placed), a refund to
// the balance of an order, a card or a top-up of the store branchID.
type codeFor struct {
	purpose  string // spend, refund, pack, topup
	orderID  int64
	branchID int64
	packID   int64
	topupID  int64
}

var errCodeNoGate = errors.New("a customer's code used without its gate (codeGate)")

// gated gives what the gate found for v: nil to go on, the refusal, or a
// fault when the caller forgot the gate.
func (v *CreditVerify) gated() error {
	if v == nil || !v.look.done {
		return errCodeNoGate
	}
	return v.look.err
}

// codeGate looks at the code in v and keeps what it found in v. It fails
// only when the look itself could not be done; a wrong code, a locked one
// or one of nobody is kept for the work to refuse where it would use it (a
// request asked again with its Idempotency-Key never gets there).
func (a *App) codeGate(ctx context.Context, v *CreditVerify, f codeFor) error {
	if v == nil {
		return nil
	}
	v.look = codeLook{}
	if v.Auto {
		// no code: the customer's standing yes, which there is for paying
		// alone (staffCredit asks for it). For a refund, a card or a top-up
		// it went past the count of wrong tries, and the texted code could
		// be guessed at without end (review d70f746 B04…-1)
		if f.purpose == "spend" {
			v.look.done = true
			return nil
		}
		v.Auto = false
	}
	var found error
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if v.PayCode != "" && f.purpose == "spend" {
			found, err = a.lookPayCode(ctx, tx, v, f)
		} else {
			found, err = a.lookTextedCode(ctx, tx, v, f)
		}
		return err
	})
	if err != nil {
		return err
	}
	v.look = codeLook{done: true, err: found}
	return nil
}

// refusal splits what a step answered: a refusal to keep (an *Error), or a
// fault of ours.
func refusal(err error) (error, error) {
	var e *Error
	if errors.As(err, &e) {
		return e, nil
	}
	return nil, err
}

// lookPayCode compares the pay code with the customer's newest and counts a
// wrong one. found is the refusal, nil when it is theirs.
func (a *App) lookPayCode(ctx context.Context, tx pgx.Tx, v *CreditVerify, f codeFor) (found, err error) {
	branchID := f.branchID
	var cust int64
	if f.orderID != 0 {
		if err := tx.QueryRow(ctx, `SELECT branch_id FROM orders WHERE id=$1`, f.orderID).Scan(&branchID); isNoRows(err) {
			return errCodeInvalid, nil
		} else if err != nil {
			return nil, err
		}
		cust, err = creditCustomerOf(ctx, tx, f.orderID, *v)
	} else {
		cust, err = creditCustomerAt(ctx, tx, branchID, v.Phone, errCodeInvalid)
	}
	if err != nil {
		return refusal(err)
	}
	h, err := walletHomeOf(ctx, tx, branchID)
	if err != nil {
		return refusal(err)
	}
	// one look at a time at this customer's codes: the next reads the count
	// this one leaves
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('pay-code:' || $1::bigint::text, 0))`, cust); err != nil {
		return nil, err
	}
	if locked, err := payCodeLocked(ctx, tx, cust); err != nil {
		return nil, err
	} else if locked {
		return errPayCodeLocked, nil
	}
	var id int64
	var hash []byte
	err = tx.QueryRow(ctx, `SELECT c.id, c.code_hash FROM wallet_pay_codes c WHERE c.customer_id=$4 AND `+homeMatch("c")+`
		AND c.consumed_at IS NULL AND c.expires_at > now() ORDER BY c.id DESC LIMIT 1`,
		h.BranchID, h.MerchantID, h.Currency, cust).Scan(&id, &hash)
	if isNoRows(err) {
		return errCodeInvalid, nil
	} else if err != nil {
		return nil, err
	}
	if validPayCode(v.PayCode) && hmac.Equal(hash, a.payCodeHash(id, cust, v.PayCode)) {
		return nil, nil
	}
	// the code they just paid with, sent again because the answer was lost:
	// the work answers it by its Idempotency-Key, and it is no guess at the
	// next one (review d70f746 B04…-6)
	if used, err := a.usedPayCode(ctx, tx, cust, v.PayCode); err != nil {
		return nil, err
	} else if used {
		return errCodeInvalid, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE wallet_pay_codes SET attempts = attempts + 1 WHERE id=$1`, id); err != nil {
		return nil, err
	}
	return errCodeInvalid, nil
}

// usedPayCode is whether code is one the customer paid with in the last
// quarter of an hour.
func (a *App) usedPayCode(ctx context.Context, tx pgx.Tx, cust int64, code string) (bool, error) {
	if !validPayCode(code) {
		return false, nil
	}
	rows, err := tx.Query(ctx, `SELECT id, code_hash FROM wallet_pay_codes WHERE customer_id=$1
		AND consumed_at > now() - interval '15 minutes' ORDER BY id DESC LIMIT 20`, cust)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	used := false
	for rows.Next() {
		var id int64
		var hash []byte
		if err := rows.Scan(&id, &hash); err != nil {
			return false, err
		}
		used = used || hmac.Equal(hash, a.payCodeHash(id, cust, code))
	}
	return used, rows.Err()
}

// textedCodeOf is the condition that wallet_verifications row v is the code
// for f, and what it takes from $2 on.
func textedCodeOf(f codeFor) (string, []any) {
	switch f.purpose {
	case "spend":
		// the order's own, or one the delivery desk sent before the order
		// was placed, of the order's store and not tied to an order yet
		return `(v.order_id = $2 AND v.purpose = 'spend'
			OR v.purpose = 'desk_spend' AND v.order_id IS NULL
				AND v.branch_id = COALESCE((SELECT o.branch_id FROM orders o WHERE o.id = $2), NULLIF($3::bigint, 0)))`,
			[]any{f.orderID, f.branchID}
	case "refund":
		return `v.order_id = $2 AND v.purpose = 'refund'`, []any{f.orderID}
	case "pack":
		return `v.pack_id = $2 AND v.purpose = 'pack'
			AND EXISTS (SELECT 1 FROM customer_packs p WHERE p.id = $2 AND p.branch_id = $3)`, []any{f.packID, f.branchID}
	case "topup":
		return `v.topup_id = $2 AND v.purpose = 'topup'
			AND EXISTS (SELECT 1 FROM topups t WHERE t.id = $2 AND t.branch_id = $3)`, []any{f.topupID, f.branchID}
	}
	return `false`, nil
}

// lookTextedCode compares a texted code and counts a wrong try; five wrong
// and the code is void.
func (a *App) lookTextedCode(ctx context.Context, tx pgx.Tx, v *CreditVerify, f codeFor) (found, err error) {
	// one look at a time at this code
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('credit-code:' || $1::bigint::text, 0))`, v.ID); err != nil {
		return nil, err
	}
	cond, args := textedCodeOf(f)
	var phone string
	var hash []byte
	var attempts int
	err = tx.QueryRow(ctx, `SELECT v.phone, v.code_hash, v.attempts FROM wallet_verifications v WHERE v.id=$1 AND `+cond+`
		AND v.consumed_at IS NULL AND v.expires_at > now()`, append([]any{v.ID}, args...)...).Scan(&phone, &hash, &attempts)
	if isNoRows(err) {
		return errCodeInvalid, nil
	} else if err != nil {
		return nil, err
	}
	if attempts >= otpMaxAttempts {
		return errCodeInvalid, nil
	}
	if hmac.Equal(hash, a.creditCodeHash(v.ID, phone, v.Code)) {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE wallet_verifications SET attempts = attempts + 1 WHERE id=$1`, v.ID); err != nil {
		return nil, err
	}
	return errCodeInvalid, nil
}
