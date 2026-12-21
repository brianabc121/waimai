package app

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// 扫码点单“用余额买单”（docs/BALANCE_FIRST_DESIGN.md §4.4, Q4、Q5; rules
// W57, W58): a guest who scanned the table's code on a phone signed in pays
// what the bill still has to pay from their own store balance, as often as
// the bill grows, while the table is open. Nothing is taken when a round
// goes to the kitchen: the guests are still eating and ordering.

// TableCredit is a signed-in phone's store balance at the table it scanned:
// what it holds (Bonus of it stored-value bonus; Chain the chain whose
// stores all take it), what the bill paid from a balance and whether it was
// this guest's (Other is the masked phone whose it was otherwise), and what
// is still to pay.
type TableCredit struct {
	SignedIn bool         `json:"signed_in"`
	Balance  int64        `json:"balance"`
	Bonus    int64        `json:"bonus"`
	Chain    *ChainWallet `json:"chain,omitempty"`
	Paid     int64        `json:"paid"`
	Mine     bool         `json:"mine"`
	Other    string       `json:"other,omitempty"`
	Due      int64        `json:"due"`
}

// TableCredit is the store balance of the guest signed in on the phone at
// the sitting (customerID 0: nobody is signed in).
func (a *App) TableCredit(ctx context.Context, sessionID, customerID int64) (*TableCredit, error) {
	out := &TableCredit{}
	if customerID == 0 {
		return out, nil
	}
	out.SignedIn = true
	var branchID, total, paid int64
	var payer *int64
	var currency, phone string
	var payerPhone *string
	err := a.DB.QueryRow(ctx, `SELECT o.branch_id, o.currency, o.total, o.credit_paid, o.credit_customer_id, pc.phone,
			(SELECT c.phone FROM customers c WHERE c.id = $2)
		FROM dining_sessions s JOIN orders o ON o.id = s.order_id
		LEFT JOIN customers pc ON pc.id = o.credit_customer_id
		WHERE s.id=$1`, sessionID, customerID).Scan(&branchID, &currency, &total, &paid, &payer, &payerPhone, &phone)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if out.Balance, out.Bonus, err = storeCreditParts(ctx, a.DB, branchID, phone, currency); err != nil {
		return nil, err
	}
	if out.Chain, err = chainWalletOf(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	out.Paid, out.Due = paid, max(0, total-paid)
	if payer != nil {
		if *payer == customerID {
			out.Mine = true
		} else if payerPhone != nil {
			out.Other = maskPhone(*payerPhone)
		}
	}
	return out, nil
}

// addTableGuest notes that a signed-in customer is at the sitting: they sent
// a round from their phone, or pay its bill from it (rule W57).
func addTableGuest(ctx context.Context, tx pgx.Tx, sessionID, customerID int64) error {
	if customerID == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO table_guests (session_id, customer_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		sessionID, customerID)
	return err
}

// PayTableFromCredit pays what the table's bill still has to pay from the
// signed-in guest's store balance: their own money on their own word, so no
// code (as at checkout). expected is the amount the guest confirmed; another
// one (the bill or the balance moved) is CREDIT_CHANGED and nothing is
// taken. Only one customer's balance pays a bill (CREDIT_OTHER_CUSTOMER).
// A retry with the same Idempotency-Key gives the bill as it is. The caller
// checked that the phone holds the sitting's table code.
func (a *App) PayTableFromCredit(ctx context.Context, sessionID, customerID, expected int64, idemKey string) (*Bill, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	if customerID == 0 {
		return nil, Err(http.StatusForbidden, "PHONE_NOT_VERIFIED", "verify your phone number first")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockSession(ctx, tx, sessionID)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("table-credit:%d", s.ID)
		var done bool
		replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON([2]int64{customerID, expected}), &done)
		if err != nil || replayed {
			return err
		}
		if s.Status != "open" {
			return ErrSessionClosed
		}
		if _, err := lockOrder(ctx, tx, s.OrderID); err != nil {
			return err
		}
		if err := addTableGuest(ctx, tx, s.ID, customerID); err != nil {
			return err
		}
		var total int64
		if err := tx.QueryRow(ctx, `SELECT total FROM orders WHERE id=$1`, s.OrderID).Scan(&total); err != nil {
			return err
		}
		used, err := useCredit(ctx, tx, s.OrderID, customerID, total, Actor{Type: "customer", ID: customerID})
		if err != nil {
			return err
		}
		if used == 0 {
			return Err(http.StatusConflict, "CREDIT_NONE", "there is nothing to pay from your store balance")
		}
		if used != expected {
			return ErrD(http.StatusConflict, "CREDIT_CHANGED", "your store balance or the bill changed, please confirm again",
				map[string]any{"credit": used})
		}
		if err := audit(ctx, tx, s.BranchID, s.OrderID, Actor{Type: "customer", ID: customerID}, "order.credit_used",
			map[string]any{"amount": used, "via": "table"}); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, idemKey, true); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.OrderID})
	})
	if err != nil {
		return nil, err
	}
	return loadBill(ctx, a.DB, sessionID)
}
