package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// The customer's say-so for an order the staff entered (a table, a WeChat
// order): the store texts the customer a code, the customer reads it out, and
// only then may the staff spend their store balance on the order or refund
// into it (docs/REFUND_BALANCE_DESIGN.md §5.3, §6.3). These codes are kept
// apart from the login codes, so a code told to the staff logs nobody in.

// CreditVerify is the customer's say-so for the staff to use their store
// balance: a texted code (ID says which request, Code is what the customer
// read out), the six digits of their balance pay code (PayCode), or their
// standing yes for orders the staff place for them (Auto)
// (docs/BALANCE_FIRST_DESIGN.md §4.7, Q7, Q8). With a pay code or Auto the
// staff say whose balance: a guest at the table (GuestID), a number (Phone),
// or else the order's customer.
type CreditVerify struct {
	ID      int64  `json:"id"`
	Code    string `json:"code"`
	PayCode string `json:"pay_code,omitempty"`
	Auto    bool   `json:"auto,omitempty"`
	Phone   string `json:"phone,omitempty"`
	GuestID int64  `json:"guest_id,omitempty"`
	// Expect is what the staff's page says the balance pays (the button's
	// amount): exactly that is taken, or nothing and CREDIT_CHANGED. nil
	// (the order page): as much as the balance holds of what is to pay.
	Expect *int64 `json:"expect,omitempty"`
	// Due is what the staff's page shows is still to pay, where it names no
	// amount for the balance (the customer's balance is not known yet): no
	// more than it is taken. A discount chosen and not saved yet makes it
	// less than the bill as saved.
	Due *int64 `json:"due,omitempty"`
	// look: what the gate found of the code (code_gate.go)
	look codeLook
}

// CreditCodeSent is what the staff see after asking for a code.
type CreditCodeSent struct {
	ID    int64  `json:"id"`
	Phone string `json:"phone"` // masked
	// Balance is what the customer holds at the store (spend only), Bonus
	// the part of it that is stored-value bonus; Chain the chain whose
	// stores all take it, when the balance is its shared wallet
	// (docs/BALANCE_FIRST_DESIGN.md §4.1, §4.8).
	Balance int64        `json:"balance"`
	Bonus   int64        `json:"bonus"`
	Chain   *ChainWallet `json:"chain,omitempty"`
	// DevCode is the code itself, only with OTP_DEV_ECHO (development).
	DevCode string `json:"dev_code,omitempty"`
}

const creditCodesPerOrder = 5

// A store texts a number a code (to sell it a card, top it up, spend its
// balance on an order or refund into it) at most once a minute and
// storeCodesPerDay times a day, and storeCodesPerHour codes an hour to all
// numbers (docs/SECURITY_REVIEW_NEW_MODULES.md R9), so that the button
// cannot flood someone's phone. A code the customer read out does not count:
// a second card sold at once, or paying from the balance right after topping
// it up, is a sale, not a flood. The codes of an order count like the rest
// (review 5b80f72 B04-12): they go to a number the staff type, and five an
// order over as many table orders as one likes was no limit.
const (
	storeCodesPerDay  = 10
	storeCodesPerHour = 60
)

// storeCodeAllowed checks those limits. The store's codes are taken one at
// a time (a lock of the store until the transaction ends), so that two at
// once cannot both pass.
func storeCodeAllowed(ctx context.Context, tx pgx.Tx, branchID int64, phone string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('store_code:' || $1::bigint::text, 0))`, branchID); err != nil {
		return err
	}
	const ofStore = ` FROM wallet_verifications v LEFT JOIN customer_packs p ON p.id = v.pack_id LEFT JOIN topups t ON t.id = v.topup_id
		LEFT JOIN orders o ON o.id = v.order_id
		WHERE v.consumed_at IS NULL AND COALESCE(v.branch_id, p.branch_id, t.branch_id, o.branch_id) = $1`
	var recent bool
	var today, hour int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(bool_or(v.created_at > now() - make_interval(secs => $3)), false), count(*)`+ofStore+`
		AND v.phone=$2 AND v.created_at > now() - interval '24 hours'`, branchID, phone, otpResendInterval.Seconds()).Scan(&recent, &today); err != nil {
		return err
	}
	if recent {
		return Err(http.StatusTooManyRequests, "OTP_WAIT", "please wait a minute before requesting another code")
	}
	if today >= storeCodesPerDay {
		return Err(http.StatusTooManyRequests, "OTP_DAILY_LIMIT", "too many codes for this number today")
	}
	if err := tx.QueryRow(ctx, `SELECT count(*)`+ofStore+` AND v.created_at > now() - interval '1 hour'`, branchID).Scan(&hour); err != nil {
		return err
	}
	if hour >= storeCodesPerHour {
		return Err(http.StatusTooManyRequests, "OTP_STORE_LIMIT", "the store has sent many codes this hour: try again later")
	}
	return nil
}

func (a *App) creditCodeHash(id int64, phone, code string) []byte {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte(fmt.Sprintf("credit:%d:%s:%s", id, phone, code)))
	return m.Sum(nil)
}

// RequestCreditCode texts the customer of an order (or the phone given, for a
// table without one) a code to use or fill their store balance.
func (a *App) RequestCreditCode(ctx context.Context, orderID int64, phone, purpose string, actor Actor) (*CreditCodeSent, error) {
	if purpose != "spend" && purpose != "refund" {
		return nil, ErrValidation("purpose is spend or refund")
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return nil, err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	out := &CreditCodeSent{}
	var storeName string
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		oc, err := readOrderCredit(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if oc.Type == TypePlatform {
			return ErrInvalidState("a delivery platform's order is paid on the platform")
		}
		// a number typed at the counter is checked as typed (PHONE_TOO_SHORT …);
		// the order's own that cannot take a text (a landline) asks for one
		if phone != "" {
			if phone, err = phoneAt(ctx, tx, o.BranchID, phone, forSMS); err != nil {
				return err
			}
		} else {
			if err := tx.QueryRow(ctx, `SELECT customer_phone FROM orders WHERE id=$1`, o.ID).Scan(&phone); err != nil {
				return err
			}
			if phone, err = normalizeCustomerPhone(phone); err != nil {
				return Err(http.StatusUnprocessableEntity, "CREDIT_PHONE", "enter the customer's mobile number")
			}
		}
		var recent bool
		var today int
		if err := tx.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM wallet_verifications WHERE order_id=$1 AND created_at > now() - make_interval(secs => $2)),
			(SELECT count(*) FROM wallet_verifications WHERE order_id=$1 AND created_at > now() - interval '24 hours')`,
			o.ID, otpResendInterval.Seconds()).Scan(&recent, &today); err != nil {
			return err
		}
		if recent {
			return Err(http.StatusTooManyRequests, "OTP_WAIT", "please wait a minute before requesting another code")
		}
		if today >= creditCodesPerOrder {
			return Err(http.StatusTooManyRequests, "OTP_DAILY_LIMIT", "too many codes for this order today")
		}
		if purpose == "spend" && oc.AtDoor {
			return errCreditAtDoor
		}
		if purpose == "spend" {
			// what the order can be paid with: the refund balance and the
			// stored value, as spending counts them (storeCreditParts)
			bal, bonus, err := storeCreditParts(ctx, tx, oc.BranchID, phone, oc.Currency)
			if err != nil {
				return err
			}
			if out.Balance, out.Bonus = bal, bonus; out.Balance <= 0 {
				return Err(http.StatusConflict, "CREDIT_NONE", "this customer has no balance at the store")
			}
			if out.Chain, err = chainWalletOf(ctx, tx, oc.BranchID); err != nil {
				return err
			}
		}
		// the store's and the number's limits, over all the store's orders
		if err := storeCodeAllowed(ctx, tx, oc.BranchID, phone); err != nil {
			return err
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if err := tx.QueryRow(ctx, `INSERT INTO wallet_verifications (order_id, phone, purpose, code_hash, requested_by, expires_at)
			VALUES ($1,$2,$3,'\x00',$4,$5) RETURNING id`, o.ID, phone, purpose, by, time.Now().Add(otpTTL)).Scan(&out.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE wallet_verifications SET code_hash=$2 WHERE id=$1`, out.ID,
			a.creditCodeHash(out.ID, phone, code)); err != nil {
			return err
		}
		out.Phone = maskPhone(phone)
		return tx.QueryRow(ctx, `SELECT COALESCE(NULLIF(o.brand_name, ''), b.name) FROM orders o JOIN branches b ON b.id = o.branch_id
			WHERE o.id=$1`, o.ID).Scan(&storeName)
	})
	if err != nil {
		return nil, err
	}
	what := map[string][2]string{"spend": {"用你的店铺余额付款", "pay from your store balance"},
		"refund": {"把退款存入你的店铺余额", "put a refund into your store balance"}}[purpose]
	msg := fmt.Sprintf("%s 要%s，验证码 %s，5 分钟内有效，只告诉本店店员。%s asks to %s: code %s, valid 5 minutes. Only tell the store's staff.",
		storeName, what[0], code, storeName, what[1], code)
	if err := a.smsSender().Send(ctx, phone, msg); err != nil {
		log.Printf("store credit code: send: %v", err)
		return nil, Err(http.StatusBadGateway, "SMS_FAILED", "the code could not be sent")
	}
	if a.OTPDevEcho {
		out.DevCode = code
	}
	return out, nil
}

// useCreditVerify uses up a texted code for the order (the order row locked;
// the code was compared at the gate, codeGate, before the transaction)
// and returns the customer whose balance it names. A refund opens the
// customer's account if they have none yet; spending needs one. To spend, a
// code the delivery desk sent before the order was placed (desk_spend, of
// the order's store, not used yet) does too, and is tied to the order
// (docs/BALANCE_FIRST_DESIGN.md §4.6: the code is not sent again).
func (a *App) useCreditVerify(ctx context.Context, tx pgx.Tx, orderID int64, purpose string, v CreditVerify) (int64, error) {
	bad := Err(http.StatusUnprocessableEntity, "OTP_INVALID", "the code is wrong or expired")
	// compared, and a wrong try counted, at the gate before this
	// transaction began (code_gate.go)
	if err := v.gated(); err != nil {
		return 0, err
	}
	var phone string
	var hash []byte
	var attempts int
	err := tx.QueryRow(ctx, `SELECT v.phone, v.code_hash, v.attempts FROM wallet_verifications v WHERE v.id=$1
		AND (v.order_id=$2 AND v.purpose=$3
			OR $3 = 'spend' AND v.purpose = 'desk_spend' AND v.order_id IS NULL
				AND v.branch_id = (SELECT o.branch_id FROM orders o WHERE o.id = $2))
		AND v.consumed_at IS NULL AND v.expires_at > now()`, v.ID, orderID, purpose).
		Scan(&phone, &hash, &attempts)
	if isNoRows(err) {
		return 0, bad
	} else if err != nil {
		return 0, err
	}
	if attempts >= otpMaxAttempts || !hmac.Equal(hash, a.creditCodeHash(v.ID, phone, v.Code)) {
		return 0, bad
	}
	tag, err := tx.Exec(ctx, `UPDATE wallet_verifications SET consumed_at=now(), order_id=$3 WHERE id=$1 AND consumed_at IS NULL
		AND attempts < $2`, v.ID, otpMaxAttempts, orderID)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, bad
	}
	var cust int64
	if purpose == "refund" {
		err = tx.QueryRow(ctx, `INSERT INTO customers (phone) VALUES ($1)
			ON CONFLICT (phone) DO UPDATE SET phone = EXCLUDED.phone RETURNING id`, phone).Scan(&cust)
		if err == nil {
			err = a.carryStops(ctx, tx, cust, phone)
		}
	} else {
		err = tx.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&cust)
		if isNoRows(err) {
			return 0, Err(http.StatusConflict, "CREDIT_NONE", "this customer has no balance at the store")
		}
	}
	if err != nil {
		return 0, err
	}
	// whose word the code was, for the check of the books (W55): the number
	// alone no longer finds a customer who closed their account
	_, err = tx.Exec(ctx, `UPDATE wallet_verifications SET customer_id=$2 WHERE id=$1`, v.ID, cust)
	return cust, err
}

// SpendCreditByCode pays an order the staff entered from the store balance
// of the customer whose texted code they typed in: as much as the balance
// holds, up to what is still to pay. Asked again with the same
// Idempotency-Key (the answer was lost) it gives the order as it is, instead
// of refusing the code that was used (review 58fcf7d J7).
func (a *App) SpendCreditByCode(ctx context.Context, orderID int64, v CreditVerify, idemKey string, actor Actor) (*Order, error) {
	if err := a.codeGate(ctx, &v, codeFor{purpose: "spend", orderID: orderID}); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("credit-spend:%d", o.ID)
		var done bool
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(v), &done); err != nil || replayed {
			return err
		}
		if o.Payment == "paid" || o.Acceptance == "rejected" || o.Acceptance == "cancelled" {
			return ErrInvalidState("the order is already paid or closed")
		}
		// a texted code, a pay code or the customer's standing yes; the
		// customer hears of it (Q11). With the amount the staff's page said
		// (Expect), that and no more: the table's panel said 900.00 of a bill
		// with a discount not saved yet, this took 1,000.00 of the bill as
		// saved, and the discount was gone (review 21f1e0c F02-3).
		want := o.Total
		if v.Due != nil {
			if *v.Due <= 0 {
				return ErrValidation("due is what the page shows is still to pay")
			}
			want = min(want, *v.Due)
		}
		if v.Expect != nil {
			if *v.Expect <= 0 {
				return ErrValidation("expect is the amount the balance pays")
			}
			want = *v.Expect
		}
		used, err := a.staffCredit(ctx, tx, o.ID, v, want, actor)
		if err != nil {
			return err
		}
		if v.Expect != nil && used != *v.Expect {
			// nothing is taken: the code, the pay code and the standing yes
			// are as they were (this transaction is undone)
			return ErrD(http.StatusConflict, "CREDIT_CHANGED", "the customer's balance or the bill changed, please confirm again",
				map[string]any{"credit": used})
		}
		if used == 0 {
			return Err(http.StatusConflict, "CREDIT_NONE", "this customer has no balance at the store")
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.credit_used", map[string]any{"amount": used, "via": v.via()}); err != nil {
			return err
		}
		// 余额待确认 is done (docs/BALANCE_FIRST_DESIGN.md §4.6)
		if _, err := tx.Exec(ctx, `UPDATE orders SET credit_wanted=0 WHERE id=$1 AND credit_wanted > 0`, o.ID); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, idemKey, true); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
	if err != nil {
		return nil, err
	}
	return a.GetOrder(ctx, orderID)
}
