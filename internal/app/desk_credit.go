package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"math"
	"math/big"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// 付款时优先用余额第二批（docs/BALANCE_FIRST_DESIGN.md §4.5, §4.6, Q2, Q3,
// Q9; rule W55): the staff see a customer's store balance at the table's
// checkout panel and at the delivery desk, and pay an order from it on the
// customer's word, a code texted to them. At the delivery desk the code
// goes out before the order exists and is used as it is placed, so what
// the rider collects is right from the start.

// DeskBalance is a customer's store balance as the staff see it (Q2): what
// they hold, Bonus of it stored-value bonus, Chain the chain whose stores
// all take it; Phone is the number, masked.
type DeskBalance struct {
	Phone   string       `json:"phone"`
	Balance int64        `json:"balance"`
	Bonus   int64        `json:"bonus"`
	Chain   *ChainWallet `json:"chain,omitempty"`
	// AutoCap is what the customer lets the store take an order without a
	// code (their standing yes, 第三批 Q8), 0 when they did not.
	AutoCap int64 `json:"auto_cap,omitempty"`
	// CustomerID is the customer the number is, 0 when it has kept no money
	// here (or is none yet): the checkout panel tells them from whoever's
	// balance paid the bill (W58)
	CustomerID int64 `json:"customer_id,omitempty"`
}

// DeskBalance is the store balance of the number the staff typed or the
// member they found. Every look is in the audit log (Q2).
func (a *App) DeskBalance(ctx context.Context, branchID int64, raw string, actor Actor) (*DeskBalance, error) {
	out := &DeskBalance{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		phone, err := phoneAt(ctx, tx, branchID, raw, forContact)
		if err != nil {
			return err
		}
		var currency string
		if err := tx.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, branchID).Scan(&currency); err != nil {
			return wrap("branch", err)
		}
		if out.Balance, out.Bonus, err = storeCreditParts(ctx, tx, branchID, phone, currency); err != nil {
			return err
		}
		if out.Chain, err = chainWalletOf(ctx, tx, branchID); err != nil {
			return err
		}
		if out.AutoCap, err = deskAuto(ctx, tx, branchID, phone); err != nil {
			return err
		}
		// who they are only once they have kept money here: for any other
		// number the desk was told who has an account on the platform
		// (review d70f746 B04…-4)
		if err := tx.QueryRow(ctx, `SELECT c.id FROM customers c WHERE c.phone=$1
				AND EXISTS (SELECT 1 FROM wallet_accounts w WHERE w.customer_id = c.id AND w.currency = $3 AND `+inBook("w", "$2")+`)`,
			phone, branchID, currency).Scan(&out.CustomerID); err != nil && !isNoRows(err) {
			return err
		}
		out.Phone = maskPhone(phone)
		return audit(ctx, tx, branchID, 0, actor, "wallet.balance_viewed", map[string]any{"phone": out.Phone, "balance": out.Balance})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RequestDeskCreditCode texts the number a code to pay an order not placed
// yet from its store balance (Q3): the code names the store and the number,
// and pays the order it is used with. The store's limits on codes apply
// (storeCodeAllowed).
func (a *App) RequestDeskCreditCode(ctx context.Context, branchID int64, raw string, actor Actor) (*CreditCodeSent, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return nil, err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	out := &CreditCodeSent{}
	var phone, storeName string
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if phone, err = phoneAt(ctx, tx, branchID, raw, forSMS); err != nil {
			return err
		}
		var currency string
		if err := tx.QueryRow(ctx, `SELECT currency, name FROM branches WHERE id=$1`, branchID).Scan(&currency, &storeName); err != nil {
			return wrap("branch", err)
		}
		if out.Balance, out.Bonus, err = storeCreditParts(ctx, tx, branchID, phone, currency); err != nil {
			return err
		}
		if out.Balance <= 0 {
			return Err(http.StatusConflict, "CREDIT_NONE", "this customer has no balance at the store")
		}
		if out.Chain, err = chainWalletOf(ctx, tx, branchID); err != nil {
			return err
		}
		if err := storeCodeAllowed(ctx, tx, branchID, phone); err != nil {
			return err
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if err := tx.QueryRow(ctx, `INSERT INTO wallet_verifications (branch_id, phone, purpose, code_hash, requested_by, expires_at)
			VALUES ($1,$2,'desk_spend','\x00',$3,$4) RETURNING id`, branchID, phone, by, time.Now().Add(otpTTL)).Scan(&out.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE wallet_verifications SET code_hash=$2 WHERE id=$1`, out.ID,
			a.creditCodeHash(out.ID, phone, code)); err != nil {
			return err
		}
		out.Phone = maskPhone(phone)
		return audit(ctx, tx, branchID, 0, actor, "wallet.desk_code", map[string]any{"phone": out.Phone})
	})
	if err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("%s 要用你的店铺余额付款，验证码 %s，5 分钟内有效，只告诉本店店员。%s asks to pay from your store balance: code %s, valid 5 minutes. Only tell the store's staff.",
		storeName, code, storeName, code)
	if err := a.smsSender().Send(ctx, phone, msg); err != nil {
		log.Printf("desk credit code: send: %v", err)
		return nil, Err(http.StatusBadGateway, "SMS_FAILED", "the code could not be sent")
	}
	if a.OTPDevEcho {
		out.DevCode = code
	}
	return out, nil
}

// deskCodeOf is a desk code of the store not used yet (the number it went
// to), or OTP_INVALID.
func deskCodeOf(ctx context.Context, q Querier, branchID, id int64) (string, error) {
	var phone string
	err := q.QueryRow(ctx, `SELECT phone FROM wallet_verifications WHERE id=$1 AND branch_id=$2 AND purpose='desk_spend'
		AND consumed_at IS NULL`, id, branchID).Scan(&phone)
	if isNoRows(err) {
		return "", errCodeInvalid
	}
	return phone, err
}

var errCodeInvalid = Err(http.StatusUnprocessableEntity, "OTP_INVALID", "the code is wrong or expired")

// deskCredit pays a staff order being placed from the balance of the
// customer whose code the staff typed (Q3): as much as it holds, up to the
// total; expected is what the staff saw it would pay (CREDIT_CHANGED when
// it is not). The customer hears of it (Q11).
func (a *App) deskCredit(ctx context.Context, tx pgx.Tx, branchID, orderID int64, v CreditVerify, expected *int64, actor Actor) error {
	// a code sent before the order existed is the order's now
	// (useCreditVerify); the customer hears of it (Q11)
	used, err := a.staffCredit(ctx, tx, orderID, v, math.MaxInt64, actor)
	if err != nil {
		return err
	}
	if used == 0 {
		return Err(http.StatusConflict, "CREDIT_NONE", "this customer has no balance at the store")
	}
	if expected != nil && *expected != used {
		return ErrD(http.StatusConflict, "CREDIT_CHANGED", "the customer's balance changed, please confirm again",
			map[string]any{"credit": used})
	}
	return audit(ctx, tx, branchID, orderID, actor, "order.credit_used", map[string]any{"amount": used, "via": "desk " + v.via()})
}

// creditLater marks a staff order the customer's balance is to pay once
// they read out the code (余额待确认, Q3): what it would pay now, and the
// code sent for it if any, so the order's page takes the code without
// sending another.
func creditLater(ctx context.Context, tx pgx.Tx, branchID, orderID int64, phone string, codeID int64) error {
	var total int64
	var currency string
	if err := tx.QueryRow(ctx, `SELECT total, currency FROM orders WHERE id=$1`, orderID).Scan(&total, &currency); err != nil {
		return err
	}
	if codeID != 0 {
		p, err := deskCodeOf(ctx, tx, branchID, codeID)
		if err != nil {
			return err
		}
		phone = p
	}
	bal, _, err := storeCreditParts(ctx, tx, branchID, phone, currency)
	if err != nil {
		return err
	}
	if bal <= 0 {
		return Err(http.StatusConflict, "CREDIT_NONE", "this customer has no balance at the store")
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET credit_wanted=$2, credit_verify_id=NULLIF($3::bigint, 0) WHERE id=$1`,
		orderID, min(bal, total), codeID)
	return err
}

// DeskGuest is a guest at a table who sent a round or paid from their
// phone signed in (table_guests), as the store's checkout panel shows them
// (§4.5): their number masked, their balance, and what of the bill their
// balance paid.
type DeskGuest struct {
	CustomerID int64        `json:"customer_id"`
	Phone      string       `json:"phone"`
	Balance    int64        `json:"balance"`
	Bonus      int64        `json:"bonus"`
	Chain      *ChainWallet `json:"chain,omitempty"`
	Paid       int64        `json:"paid"`
}

// DeskPayer is the customer whose balance has paid of a bill: only theirs
// pays more of it (W58). Phone is masked.
type DeskPayer struct {
	CustomerID int64  `json:"customer_id"`
	Phone      string `json:"phone"`
	Paid       int64  `json:"paid"`
}

// TableGuests are the sitting's guests with a balance, and whose balance
// has paid of the bill. The payer is named whoever they are: one whose
// number the cashier looked up is no guest, and the panel, seeing no guest
// who had paid, offered every balance at the table a payment the server
// then refused (review 21f1e0c F02-5).
type TableGuests struct {
	Guests []DeskGuest `json:"guests"`
	Payer  *DeskPayer  `json:"payer,omitempty"`
}

// TableCreditGuests lists the sitting's guests with their store balance:
// the store knows them by the phone they ordered from (§4.5).
func (a *App) TableCreditGuests(ctx context.Context, sessionID int64) (*TableGuests, error) {
	var branchID, paid int64
	var payer *int64
	var payerPhone *string
	var currency string
	err := a.DB.QueryRow(ctx, `SELECT o.branch_id, o.currency, o.credit_paid, o.credit_customer_id, pc.phone
		FROM dining_sessions s JOIN orders o ON o.id = s.order_id LEFT JOIN customers pc ON pc.id = o.credit_customer_id
		WHERE s.id=$1`, sessionID).Scan(&branchID, &currency, &paid, &payer, &payerPhone)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.phone FROM table_guests g JOIN customers c ON c.id = g.customer_id
		WHERE g.session_id=$1 ORDER BY g.first_at, c.id`, sessionID)
	if err != nil {
		return nil, err
	}
	type guest struct {
		id    int64
		phone string
	}
	gs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (guest, error) {
		var g guest
		return g, r.Scan(&g.id, &g.phone)
	})
	if err != nil {
		return nil, err
	}
	chain, err := chainWalletOf(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := []DeskGuest{}
	for _, g := range gs {
		d := DeskGuest{CustomerID: g.id, Phone: maskPhone(g.phone), Chain: chain}
		if d.Balance, d.Bonus, err = storeCreditParts(ctx, a.DB, branchID, g.phone, currency); err != nil {
			return nil, err
		}
		if payer != nil && *payer == g.id {
			d.Paid = paid
		}
		if d.Balance > 0 || d.Paid > 0 {
			out = append(out, d)
		}
	}
	res := &TableGuests{Guests: out}
	if payer != nil && paid > 0 {
		res.Payer = &DeskPayer{CustomerID: *payer, Paid: paid}
		if payerPhone != nil {
			res.Payer.Phone = maskPhone(*payerPhone)
		}
	}
	return res, nil
}

// RequestGuestCreditCode texts a code to pay a table's bill to a guest who
// ordered at it from their phone (table_guests): the checkout panel knows
// them by their masked number only, so it names them by who they are.
func (a *App) RequestGuestCreditCode(ctx context.Context, orderID, customerID int64, actor Actor) (*CreditCodeSent, error) {
	var phone string
	err := a.DB.QueryRow(ctx, `SELECT c.phone FROM dining_sessions s JOIN table_guests g ON g.session_id = s.id
		JOIN customers c ON c.id = g.customer_id WHERE s.order_id=$1 AND g.customer_id=$2`, orderID, customerID).Scan(&phone)
	if isNoRows(err) {
		return nil, Err(http.StatusUnprocessableEntity, "CREDIT_PHONE", "enter the customer's mobile number")
	} else if err != nil {
		return nil, err
	}
	return a.RequestCreditCode(ctx, orderID, phone, "spend", actor)
}
