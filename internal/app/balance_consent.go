package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"fmt"
	"math/big"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// 付款时优先用余额第三批（docs/BALANCE_FIRST_DESIGN.md §4.7, Q7, Q8; rules
// W55, W56): two more ways for the customer to say yes when the staff use
// their store balance, besides the texted code. A balance pay code: six
// digits on the customer's phone, good for a minute and one use, shown to
// the staff face to face. A standing yes for orders the staff place for
// them: only the customer opens it, up to a cap an order no higher than the
// store allows; every use is told to them at once, and they or the staff
// close it.

const (
	payCodeTTL   = 60 * time.Second
	payCodeTries = 5                // wrong tries...
	payCodeLock  = 10 * time.Minute // ...in this long lock the customer's codes this long
	autoCapPlain = 100000           // the cap a customer is offered first: 1,000.00
)

// validPayCode is six digits.
func validPayCode(s string) bool {
	if len(s) != 6 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// via names the kind of say-so, for the audit log.
func (v CreditVerify) via() string {
	switch {
	case v.Auto:
		return "auto"
	case v.PayCode != "":
		return "pay_code"
	}
	return "code"
}

// walletHome is the wallet a store's balances are kept in: the store's own
// (BranchID), or its chain's when the merchant shares one (MerchantID).
type walletHome struct {
	BranchID, MerchantID int64
	Currency             string
}

func walletHomeOf(ctx context.Context, tx pgx.Tx, branchID int64) (walletHome, error) {
	var h walletHome
	if err := tx.QueryRow(ctx, `SELECT currency FROM branches WHERE id=$1`, branchID).Scan(&h.Currency); isNoRows(err) {
		// a store that is not there is not the server's fault (review 21f1e0c B31+B32-15)
		return h, ErrNotFound
	} else if err != nil {
		return h, wrap("branch", err)
	}
	m, chain, err := walletBook(ctx, tx, branchID, h.Currency)
	if err != nil {
		return h, err
	}
	if chain {
		h.MerchantID = m
	} else {
		h.BranchID = branchID
	}
	return h, nil
}

// homeMatch is the condition that table t's row is for wallet home h, with
// h's store, merchant and currency as $1, $2, $3.
func homeMatch(t string) string {
	return fmt.Sprintf(`COALESCE(%[1]s.branch_id, 0) = $1 AND COALESCE(%[1]s.merchant_id, 0) = $2 AND %[1]s.currency = $3`, t)
}

// creditCustomerOf is the customer whose balance the staff mean with a pay
// code or a standing yes: a guest at the order's table, the number typed, or
// else the order's own customer.
func creditCustomerOf(ctx context.Context, tx pgx.Tx, orderID int64, v CreditVerify) (int64, error) {
	var cust int64
	var err error
	switch {
	case v.GuestID != 0:
		err = tx.QueryRow(ctx, `SELECT g.customer_id FROM dining_sessions s JOIN table_guests g ON g.session_id = s.id
			WHERE s.order_id=$1 AND g.customer_id=$2`, orderID, v.GuestID).Scan(&cust)
		if isNoRows(err) {
			return 0, Err(http.StatusUnprocessableEntity, "CREDIT_PHONE", "enter the customer's mobile number")
		}
	case v.Phone != "":
		var branchID int64
		if err := tx.QueryRow(ctx, `SELECT branch_id FROM orders WHERE id=$1`, orderID).Scan(&branchID); err != nil {
			return 0, wrap("order", err)
		}
		if v.Auto {
			return creditCustomerAt(ctx, tx, branchID, v.Phone, errNoAutoSpend)
		}
		return creditCustomerAt(ctx, tx, branchID, v.Phone, errCodeInvalid)
	default:
		var c *int64
		err = tx.QueryRow(ctx, `SELECT customer_id FROM orders WHERE id=$1`, orderID).Scan(&c)
		if err == nil && c == nil {
			return 0, Err(http.StatusUnprocessableEntity, "CREDIT_PHONE", "enter the customer's mobile number")
		}
		if c != nil {
			cust = *c
		}
	}
	return cust, err
}

// creditCustomerAt is the customer of the number typed at a store. none is
// what is answered for a number nobody signed up with: the same as for one
// with an account and no such code or yes, so that trying numbers does not
// tell who has an account (docs/BALANCE_FIRST_DESIGN.md §13.5; review
// d70f746 B04…-5).
func creditCustomerAt(ctx context.Context, tx pgx.Tx, branchID int64, typed string, none error) (int64, error) {
	if typed == "" {
		return 0, Err(http.StatusUnprocessableEntity, "CREDIT_PHONE", "enter the customer's mobile number")
	}
	phone, err := phoneAt(ctx, tx, branchID, typed, forContact)
	if err != nil {
		return 0, err
	}
	var cust int64
	err = tx.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&cust)
	if isNoRows(err) {
		return 0, none
	}
	return cust, err
}

// staffCredit pays up to want of an order (its row locked) from a
// customer's store balance on their say-so v, and tells them (Q11). With
// their standing yes it takes no more than what the cap leaves the order,
// and keeps what it took under it (W56). It gives how much it took.
func (a *App) staffCredit(ctx context.Context, tx pgx.Tx, orderID int64, v CreditVerify, want int64, actor Actor) (int64, error) {
	var cust, autoID, autoCap int64
	var err error
	switch {
	case v.Auto:
		if cust, err = creditCustomerOf(ctx, tx, orderID, v); err != nil {
			return 0, err
		}
		var left int64
		if autoID, autoCap, left, err = autoFor(ctx, tx, orderID, cust); err != nil {
			return 0, err
		}
		want = min(want, left)
	case v.PayCode != "":
		if cust, err = creditCustomerOf(ctx, tx, orderID, v); err != nil {
			return 0, err
		}
		if err := a.usePayCode(ctx, tx, orderID, cust, v); err != nil {
			return 0, err
		}
	default:
		if cust, err = a.useCreditVerify(ctx, tx, orderID, "spend", v); err != nil {
			return 0, err
		}
	}
	used, err := useCredit(ctx, tx, orderID, cust, want, actor)
	if err != nil || used == 0 {
		return used, err
	}
	msg, err := creditSpentNote(ctx, tx, orderID, cust, used)
	if err != nil {
		return 0, err
	}
	if autoID != 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO wallet_auto_uses (auto_id, order_id, customer_id, amount, cap, message_id)
			VALUES ($1,$2,$3,$4,$5,$6)`, autoID, orderID, cust, used, autoCap, msg); err != nil {
			return 0, err
		}
	}
	return used, nil
}

// ---- the balance pay code (Q7) ----

// PayCode is a customer's balance pay code: show it to the staff before
// ExpiresAt.
type PayCode struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
	Seconds   int       `json:"seconds"`
}

var errPayCodeLocked = Err(http.StatusTooManyRequests, "PAY_CODE_LOCKED",
	"too many wrong pay codes: try again in ten minutes")

// payCodeLocked: five wrong pay codes of the customer's in ten minutes.
func payCodeLocked(ctx context.Context, q Querier, customerID int64) (bool, error) {
	var wrong int
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(attempts), 0) FROM wallet_pay_codes
		WHERE customer_id=$1 AND created_at > now() - make_interval(secs => $2)`,
		customerID, payCodeLock.Seconds()).Scan(&wrong)
	return wrong >= payCodeTries, err
}

// customerCredit is what the customer holds in wallet home h, not frozen.
func customerCredit(ctx context.Context, q Querier, branchID, customerID int64, currency string) (int64, error) {
	var bal int64
	err := q.QueryRow(ctx, `SELECT COALESCE(sum(w.balance), 0) FROM wallet_accounts w
		WHERE w.customer_id=$2 AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus') AND `+inBook("w", "$1")+`
			AND w.currency=$3 AND NOT w.frozen`, branchID, customerID, currency).Scan(&bal)
	return bal, err
}

// MyPayCode gives the customer a new pay code for their balance at the
// store (or its chain's, when shared); the one before stops working.
func (a *App) MyPayCode(ctx context.Context, customerID, branchID int64) (*PayCode, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return nil, err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	out := &PayCode{Code: code, Seconds: int(payCodeTTL.Seconds())}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		h, err := walletHomeOf(ctx, tx, branchID)
		if err != nil {
			return err
		}
		bal, err := customerCredit(ctx, tx, branchID, customerID, h.Currency)
		if err != nil {
			return err
		}
		if bal <= 0 {
			return Err(http.StatusConflict, "CREDIT_NONE", "no balance at this store")
		}
		if locked, err := payCodeLocked(ctx, tx, customerID); err != nil {
			return err
		} else if locked {
			return errPayCodeLocked
		}
		if _, err := tx.Exec(ctx, `UPDATE wallet_pay_codes c SET expires_at = now() WHERE c.customer_id=$4 AND `+homeMatch("c")+`
			AND c.consumed_at IS NULL AND c.expires_at > now()`, h.BranchID, h.MerchantID, h.Currency, customerID); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO wallet_pay_codes (customer_id, branch_id, merchant_id, currency, code_hash, expires_at)
			VALUES ($1, NULLIF($2::bigint, 0), NULLIF($3::bigint, 0), $4, '\x00', now() + make_interval(secs => $5))
			RETURNING id, expires_at`, customerID, h.BranchID, h.MerchantID, h.Currency, payCodeTTL.Seconds()).
			Scan(&id, &out.ExpiresAt); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE wallet_pay_codes SET code_hash=$2 WHERE id=$1`, id, a.payCodeHash(id, customerID, code))
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) payCodeHash(id, customerID int64, code string) []byte {
	return a.creditCodeHash(id, fmt.Sprintf("pay:%d", customerID), code)
}

// usePayCode uses up the customer's pay code for the order (its row
// locked): their newest, good for the wallet the order's store keeps, not
// used and not expired. It was compared, and a wrong one counted against the
// customer's codes, at the gate before this transaction began (codeGate):
// what the gate refused is refused here.
func (a *App) usePayCode(ctx context.Context, tx pgx.Tx, orderID, customerID int64, v CreditVerify) error {
	if err := v.gated(); err != nil {
		return err
	}
	if locked, err := payCodeLocked(ctx, tx, customerID); err != nil {
		return err
	} else if locked {
		return errPayCodeLocked
	}
	var branchID int64
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM orders WHERE id=$1`, orderID).Scan(&branchID); err != nil {
		return wrap("order", err)
	}
	h, err := walletHomeOf(ctx, tx, branchID)
	if err != nil {
		return err
	}
	var id int64
	var hash []byte
	err = tx.QueryRow(ctx, `SELECT c.id, c.code_hash FROM wallet_pay_codes c WHERE c.customer_id=$4 AND `+homeMatch("c")+`
		AND c.consumed_at IS NULL AND c.expires_at > now() ORDER BY c.id DESC LIMIT 1`,
		h.BranchID, h.MerchantID, h.Currency, customerID).Scan(&id, &hash)
	if isNoRows(err) {
		return errCodeInvalid
	} else if err != nil {
		return err
	}
	// the one the gate saw, unless the customer took a new one since
	if !validPayCode(v.PayCode) || !hmac.Equal(hash, a.payCodeHash(id, customerID, v.PayCode)) {
		return errCodeInvalid
	}
	tag, err := tx.Exec(ctx, `UPDATE wallet_pay_codes SET consumed_at=now(), order_id=$2 WHERE id=$1 AND consumed_at IS NULL`,
		id, orderID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errCodeInvalid
	}
	return nil
}

// ---- the standing yes (Q8) ----

// AutoSpend is a customer's standing yes at a store (or its chain): On, up
// to Cap an order; the store lets a customer set no more than StoreMax
// (0: the store takes no standing yes); Plain is the cap offered first.
type AutoSpend struct {
	On       bool         `json:"on"`
	Cap      int64        `json:"cap"`
	StoreMax int64        `json:"store_max"`
	Plain    int64        `json:"plain"`
	Since    *time.Time   `json:"since,omitempty"`
	Currency string       `json:"currency"`
	Chain    *ChainWallet `json:"chain,omitempty"`
	Uses     []AutoUse    `json:"uses"`
}

// AutoUse is one time the staff took from the balance under it.
type AutoUse struct {
	OrderNo string    `json:"order_no"`
	Amount  int64     `json:"amount"`
	At      time.Time `json:"at"`
}

// openAuto is the customer's open standing yes in wallet home h: its id and
// cap, 0 when there is none.
func openAuto(ctx context.Context, q Querier, h walletHome, customerID int64) (id, cap int64, since time.Time, err error) {
	err = q.QueryRow(ctx, `SELECT a.id, a.cap, a.opened_at FROM wallet_auto_spend a WHERE a.customer_id=$4 AND `+homeMatch("a")+`
		AND a.closed_at IS NULL`, h.BranchID, h.MerchantID, h.Currency, customerID).Scan(&id, &cap, &since)
	if isNoRows(err) {
		return 0, 0, since, nil
	}
	return id, cap, since, err
}

// MyAutoSpend is the customer's standing yes at the store, with the last
// times it was used.
func (a *App) MyAutoSpend(ctx context.Context, customerID, branchID int64) (*AutoSpend, error) {
	out := &AutoSpend{Uses: []AutoUse{}}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return autoSpendOf(ctx, tx, customerID, branchID, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func autoSpendOf(ctx context.Context, tx pgx.Tx, customerID, branchID int64, out *AutoSpend) error {
	h, err := walletHomeOf(ctx, tx, branchID)
	if err != nil {
		return err
	}
	out.Currency = h.Currency
	lim, err := readBalanceLimits(ctx, tx, branchID)
	if err != nil {
		return err
	}
	out.StoreMax = lim.AutoMax
	// offered first: ₱1,000.00, or about as much in the store's money (M3-12)
	out.Plain = min(aboutPesos(autoCapPlain, lim.Currency), out.StoreMax)
	if out.Chain, err = chainWalletOf(ctx, tx, branchID); err != nil {
		return err
	}
	id, cap, since, err := openAuto(ctx, tx, h, customerID)
	if err != nil {
		return err
	}
	if id != 0 {
		out.On, out.Cap, out.Since = true, cap, &since
	}
	rows, err := tx.Query(ctx, `SELECT o.public_no, u.amount, u.created_at FROM wallet_auto_uses u
		JOIN wallet_auto_spend a ON a.id = u.auto_id JOIN orders o ON o.id = u.order_id
		WHERE a.customer_id=$4 AND `+homeMatch("a")+` ORDER BY u.id DESC LIMIT 20`,
		h.BranchID, h.MerchantID, h.Currency, customerID)
	if err != nil {
		return err
	}
	uses, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AutoUse, error) {
		var u AutoUse
		return u, r.Scan(&u.OrderNo, &u.Amount, &u.At)
	})
	if err != nil {
		return err
	}
	out.Uses = append(out.Uses, uses...)
	return nil
}

// SetMyAutoSpend opens the customer's standing yes at the store with cap an
// order (a new cap closes the one before), or closes it. Only the customer
// opens it (Q8).
func (a *App) SetMyAutoSpend(ctx context.Context, customerID, branchID int64, on bool, cap int64) (*AutoSpend, error) {
	out := &AutoSpend{Uses: []AutoUse{}}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// the wallet's lock before the customer's row, as everywhere (autoFor,
		// stored.go): the other way round, the merchant putting its stores'
		// wallets together at that moment and this waited for each other
		// (review 21f1e0c B02+B03+B04-6)
		h, err := walletHomeOf(ctx, tx, branchID)
		if err != nil {
			return err
		}
		if err := lockCustomer(ctx, tx, customerID); err != nil {
			return err
		}
		lim, err := readBalanceLimits(ctx, tx, branchID)
		if err != nil {
			return err
		}
		storeMax := lim.AutoMax
		id, was, _, err := openAuto(ctx, tx, h, customerID)
		if err != nil {
			return err
		}
		if on {
			if storeMax <= 0 {
				return Err(http.StatusConflict, "AUTO_OFF_AT_STORE", "this store takes no standing yes")
			}
			if cap <= 0 || cap > storeMax {
				return ErrD(http.StatusUnprocessableEntity, "AUTO_OVER_MAX", "the cap is over what the store allows",
					map[string]any{"limit": storeMax, "currency": h.Currency})
			}
			if id != 0 && was == cap {
				return autoSpendOf(ctx, tx, customerID, branchID, out)
			}
		}
		if id != 0 {
			if _, err := tx.Exec(ctx, `UPDATE wallet_auto_spend SET closed_at=now(), closed_by='customer' WHERE id=$1`, id); err != nil {
				return err
			}
		}
		action := "wallet.auto_off"
		if on {
			action = "wallet.auto_on"
			if _, err := tx.Exec(ctx, `INSERT INTO wallet_auto_spend (customer_id, branch_id, merchant_id, currency, cap)
				VALUES ($1, NULLIF($2::bigint, 0), NULLIF($3::bigint, 0), $4, $5)`, customerID, h.BranchID, h.MerchantID, h.Currency, cap); err != nil {
				return err
			}
		} else if id == 0 {
			return autoSpendOf(ctx, tx, customerID, branchID, out)
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "customer", ID: customerID}, action, map[string]any{"cap": cap}); err != nil {
			return err
		}
		return autoSpendOf(ctx, tx, customerID, branchID, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CloseAutoSpend closes the standing yes of the customer with this number
// at the store, on their word (Q8: the staff close it, never open it).
func (a *App) CloseAutoSpend(ctx context.Context, branchID int64, raw string, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		phone, err := phoneAt(ctx, tx, branchID, raw, forContact)
		if err != nil {
			return err
		}
		// a number with no account has nothing to close: the same answer as
		// one with, so that the desk is not told which numbers are accounts
		// (it answered 500 and was logged as the server's fault, review
		// 21f1e0c B31+B32-15)
		var cust int64
		if err := tx.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&cust); isNoRows(err) {
			return nil
		} else if err != nil {
			return wrap("customer", err)
		}
		// the wallet's lock before the customer's row (B02+B03+B04-6)
		h, err := walletHomeOf(ctx, tx, branchID)
		if err != nil {
			return err
		}
		if err := lockCustomer(ctx, tx, cust); err != nil {
			return err
		}
		id, _, _, err := openAuto(ctx, tx, h, cust)
		if err != nil {
			return err
		}
		if id == 0 {
			return nil
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `UPDATE wallet_auto_spend SET closed_at=now(), closed_by='staff', closed_user=$2 WHERE id=$1`,
			id, by); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "wallet.auto_closed", map[string]any{"phone": maskPhone(phone)})
	})
}

var errNoAutoSpend = Err(http.StatusConflict, "CREDIT_NO_CONSENT",
	"the customer has not let the store use their balance without a code")

// autoFor is the customer's open standing yes for the order's store (its
// id), the cap the order is under (theirs, no more than the store's
// highest) and what of it the order has left.
func autoFor(ctx context.Context, tx pgx.Tx, orderID, customerID int64) (id, cap, left int64, err error) {
	var branchID int64
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM orders WHERE id=$1`, orderID).Scan(&branchID); err != nil {
		return 0, 0, 0, wrap("order", err)
	}
	lim, err := readBalanceLimits(ctx, tx, branchID)
	if err != nil {
		return 0, 0, 0, err
	}
	storeMax := lim.AutoMax
	h, err := walletHomeOf(ctx, tx, branchID)
	if err != nil {
		return 0, 0, 0, err
	}
	// the customer's row is locked (lockCustomer), so the yes cannot close
	// while it is used
	if err := lockCustomer(ctx, tx, customerID); err != nil {
		return 0, 0, 0, err
	}
	id, cap, _, err = openAuto(ctx, tx, h, customerID)
	if err != nil {
		return 0, 0, 0, err
	}
	if id == 0 || storeMax <= 0 {
		return 0, 0, 0, errNoAutoSpend
	}
	cap = min(cap, storeMax)
	var taken int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM wallet_auto_uses WHERE order_id=$1 AND customer_id=$2`,
		orderID, customerID).Scan(&taken); err != nil {
		return 0, 0, 0, err
	}
	left = max(cap-taken, 0)
	if left == 0 {
		return 0, 0, 0, ErrD(http.StatusConflict, "CREDIT_AUTO_USED",
			"the order already took all the customer lets it without a code", map[string]any{"cap": cap})
	}
	return id, cap, left, nil
}

// deskAuto is the customer's standing yes as the staff see it: the cap an
// order of this store is under, 0 when there is none.
func deskAuto(ctx context.Context, tx pgx.Tx, branchID int64, phone string) (int64, error) {
	var cust int64
	err := tx.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&cust)
	if isNoRows(err) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	h, err := walletHomeOf(ctx, tx, branchID)
	if err != nil {
		return 0, err
	}
	id, cap, _, err := openAuto(ctx, tx, h, cust)
	if err != nil || id == 0 {
		return 0, err
	}
	lim, err := readBalanceLimits(ctx, tx, branchID)
	if err != nil {
		return 0, err
	}
	return min(cap, lim.AutoMax), nil
}
