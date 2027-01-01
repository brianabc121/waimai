package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// The second batch of change kept as a balance
// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.4, §4.5, §4.9, §4.10, §14.2; rules
// LQ13, LQ14 of docs/PRICING_CHECK.md, W61 of docs/BALANCE_CHECK.md): staff
// choose the way for a customer who ordered by message, the door stores
// more than was chosen when the customer says yes there, the customer may
// say what was stored is not right, and the store corrects what a rider
// wrote down at the door until the cash is counted.

// changeCustomer is the account change of an order is stored for: the
// order's customer, or, for an order under a number alone (taken by staff,
// or placed without logging in), the account of that number, made now and
// given to the order. The money is the customer's: they see it once they
// log in with the number (§4.9). 0: no number to keep it under.
func (a *App) changeCustomer(ctx context.Context, tx pgx.Tx, orderID int64) (int64, error) {
	var cust *int64
	var phone string
	if err := tx.QueryRow(ctx, `SELECT customer_id, customer_phone FROM orders WHERE id=$1`, orderID).Scan(&cust, &phone); err != nil {
		return 0, err
	}
	if cust != nil {
		return *cust, nil
	}
	// only a whole number, as an account is kept under
	if !strings.HasPrefix(phone, "+") {
		return 0, nil
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO customers (phone) VALUES ($1)
		ON CONFLICT (phone) DO UPDATE SET phone = EXCLUDED.phone RETURNING id`, phone).Scan(&id); err != nil {
		return 0, err
	}
	if err := a.carryStops(ctx, tx, id, phone); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, orderID, id); err != nil {
		return 0, err
	}
	return id, nil
}

// staffChangeTo keeps the way staff chose for the customer's change
// (setChangeTo), for the customer of the order's number; a way that stores
// is said to the customer, who did not tap it themselves.
func (a *App) staffChangeTo(ctx context.Context, tx pgx.Tx, orderID int64, to string) error {
	if to == "" {
		return nil
	}
	rank, ok := changeWays[to]
	if !ok {
		return ErrValidation("change_to is cash, credit or notes")
	}
	if rank > 0 {
		// no account is made for an order whose note leaves no change: there
		// is nothing to keep under it (review d70f746 B35+B41-3)
		var tender *int64
		if err := tx.QueryRow(ctx, `SELECT cash_tender FROM orders WHERE id=$1`, orderID).Scan(&tender); err != nil {
			return err
		}
		if tender == nil {
			return nil
		}
		if due, err := cashDoorDue(ctx, tx, orderID); err != nil || *tender <= due {
			return err
		}
		if _, err := a.changeCustomer(ctx, tx, orderID); err != nil {
			return err
		}
	}
	if err := setChangeTo(ctx, tx, orderID, to); err != nil {
		return err
	}
	if rank == 0 {
		return nil
	}
	return a.tellChangeAsked(ctx, tx, orderID)
}

// tellChangeAsked tells the customer of an order that the store wrote down
// for them that their change goes into their balance: what the note they
// said comes to now, and that they may still say otherwise (nothing when
// the order keeps no way that stores, or no change is left).
func (a *App) tellChangeAsked(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var cust, tender *int64
	var to *string
	var branchID int64
	var currency, no, store string
	var nonce []byte
	if err := tx.QueryRow(ctx, `SELECT o.customer_id, o.cash_tender, o.change_to, o.branch_id, o.currency, o.public_no, b.name, o.token_nonce
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE o.id=$1`, orderID).
		Scan(&cust, &tender, &to, &branchID, &currency, &no, &store, &nonce); err != nil {
		return err
	}
	if cust == nil || tender == nil || to == nil || changeWays[*to] == 0 {
		return nil
	}
	due, err := cashDoorDue(ctx, tx, orderID)
	if err != nil || *tender <= due {
		return err
	}
	// written down already: chosen
	r, err := changeRuleOf(ctx, tx, branchID, *cust, true)
	if err != nil {
		return err
	}
	back, in, err := r.plan(*to, *tender-due)
	if err != nil {
		return err
	}
	args := map[string]string{"store": store, "no": no, "tender": fmtMoney(*tender, currency), "due": fmtMoney(due, currency),
		"back": fmtMoney(back, currency), "amount": fmtMoney(in, currency)}
	return tell(ctx, tx, *cust, Message{Kind: "wallet", Key: "store_change_asked", Link: "/o/" + a.orderToken(nonce), Args: args,
		Title:   fmt.Sprintf("%s 替你记下了：这单的找零存进余额", store),
		TitleEn: fmt.Sprintf("%s wrote down: the change of this order goes into your balance", store),
		Body: fmt.Sprintf("订单 %s：店员记的是你用 %s 付，应付 %s，找回现金 %s，存进你在本店的余额 %s。不是你要的？在订单里改，或者当面和骑手说。",
			no, args["tender"], args["due"], args["back"], args["amount"]),
		BodyEn: fmt.Sprintf("Order %s: the staff wrote down that you pay with %s for %s due, %s back in cash and %s into your balance at the store. Not what you asked for? Change it in the order, or tell the rider at the door.",
			no, args["tender"], args["due"], args["back"], args["amount"])})
}

// tellChangeCourier tells the customer of an order that leaves with an
// outside courier that the change they chose to have stored comes back in
// cash instead: the courier paid the store what was due at the door (due)
// and takes it from them. It returns the way they chose, "" when they chose
// none that stores or the note they said leaves no change.
func (a *App) tellChangeCourier(ctx context.Context, tx pgx.Tx, orderID, due int64) (string, error) {
	var cust, tender *int64
	var to *string
	var currency, no, store string
	var nonce []byte
	if err := tx.QueryRow(ctx, `SELECT o.customer_id, o.cash_tender, o.change_to, o.currency, o.public_no, b.name, o.token_nonce
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE o.id=$1`, orderID).
		Scan(&cust, &tender, &to, &currency, &no, &store, &nonce); err != nil {
		return "", err
	}
	if to == nil || changeWays[*to] == 0 || tender == nil || due <= 0 || *tender <= due {
		return "", nil
	}
	if cust == nil {
		return *to, nil
	}
	args := map[string]string{"store": store, "no": no, "tender": fmtMoney(*tender, currency), "due": fmtMoney(due, currency),
		"back": fmtMoney(*tender-due, currency)}
	return *to, tell(ctx, tx, *cust, Message{Kind: "wallet", Key: "store_change_courier", Link: "/o/" + a.orderToken(nonce), Args: args,
		Title:   fmt.Sprintf("订单 %s 的找零这次不存余额，改成找现金", no),
		TitleEn: fmt.Sprintf("The change of order %s comes back in cash this time", no),
		Body: fmt.Sprintf("%s 把这单交给了外部跑腿配送，跑腿不能替你把找零存进余额：你用 %s 付，应付 %s，跑腿找回现金 %s。",
			store, args["tender"], args["due"], args["back"]),
		BodyEn: fmt.Sprintf("%s sent this order with an outside courier, who cannot put change into your balance: you pay with %s for %s due, and the courier gives %s back in cash.",
			store, args["tender"], args["due"], args["back"])})
}

// tellChangeUndone tells the customer whose change was to go into their
// balance that the store wrote down cash instead: they did not tap it
// themselves (review d70f746 B35+B41-8).
func (a *App) tellChangeUndone(ctx context.Context, tx pgx.Tx, orderID, due int64) error {
	var cust, tender *int64
	var currency, no, store string
	var nonce []byte
	if err := tx.QueryRow(ctx, `SELECT o.customer_id, o.cash_tender, o.currency, o.public_no, b.name, o.token_nonce
		FROM orders o JOIN branches b ON b.id = o.branch_id WHERE o.id=$1`, orderID).
		Scan(&cust, &tender, &currency, &no, &store, &nonce); err != nil {
		return err
	}
	if cust == nil || tender == nil || *tender <= due {
		return nil
	}
	args := map[string]string{"store": store, "no": no, "tender": fmtMoney(*tender, currency), "due": fmtMoney(due, currency),
		"back": fmtMoney(*tender-due, currency)}
	return tell(ctx, tx, *cust, Message{Kind: "wallet", Key: "store_change_undone", Link: "/o/" + a.orderToken(nonce), Args: args,
		Title:   fmt.Sprintf("订单 %s 的找零改成找现金，不存余额了", no),
		TitleEn: fmt.Sprintf("The change of order %s comes back in cash, not into your balance", no),
		Body: fmt.Sprintf("%s 的店员把你选的“找零存进余额”改成了找现金：你用 %s 付，应付 %s，找回现金 %s。不是你要的？在订单里改，或者联系店铺。",
			store, args["tender"], args["due"], args["back"]),
		BodyEn: fmt.Sprintf("The staff of %s changed how you get your change, from your balance to cash: you pay with %s for %s due and get %s back in cash. Not what you asked for? Change it in the order, or contact the store.",
			store, args["tender"], args["due"], args["back"])})
}

// withRiderSQL: the order o is given to a rider (or an outside courier), or
// was: the change to carry went with it.
const withRiderSQL = `(EXISTS (SELECT 1 FROM delivery_tasks d WHERE d.order_id = o.id AND d.status IN ('assigned', 'picked_up', 'arrived', 'delivered'))
	OR EXISTS (SELECT 1 FROM rider_floats f WHERE f.order_id = o.id AND f.status = 'out')
	OR EXISTS (SELECT 1 FROM courier_jobs j WHERE j.order_id = o.id AND j.status = 'active'))`

// StaffChange is what the desk's "改给法" shows of an order: what the rider
// takes in cash at the door, the note the customer said and the way kept,
// whether the desk may still change them (StaffSetChange: not once the
// order is given to a rider), and the rule for the order's customer, as a
// rider gets it (the most this order stores, not what the customer holds).
//
// Why says what closed it: "rider" (given to one), "paid", "over" (rejected
// or cancelled, or no delivery of the store's own) or "nothing" (nothing
// left to take at the door, review 1184f67 F18-2); none while it is open.
type StaffChange struct {
	Open       bool        `json:"open"`
	Why        string      `json:"why,omitempty"`
	Due        int64       `json:"due"`
	CashTender *int64      `json:"cash_tender,omitempty"`
	ChangeTo   string      `json:"change_to"`
	Rule       *ChangeRule `json:"rule"`
}

// StaffChange reads that for one order.
func (a *App) StaffChange(ctx context.Context, orderID int64) (*StaffChange, error) {
	v := &StaffChange{ChangeTo: pricing.ChangeCash}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var branchID int64
		var cust *int64
		var to *string
		var phone, service, orderType, payment, acceptance, fulfillment string
		var gone bool
		err := tx.QueryRow(ctx, `SELECT o.branch_id, o.customer_id, o.customer_phone, o.service_type, o.order_type, o.payment_status,
				o.acceptance_status, o.fulfillment_status, o.cash_tender, o.change_to, `+withRiderSQL+`
			FROM orders o WHERE o.id=$1`, orderID).Scan(&branchID, &cust, &phone, &service, &orderType, &payment,
			&acceptance, &fulfillment, &v.CashTender, &to, &gone)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if to != nil {
			v.ChangeTo = *to
		}
		if v.Due, err = cashDoorDue(ctx, tx, orderID); err != nil {
			return err
		}
		switch { // as StaffSetChange refuses
		case service != "delivery" || orderType == TypePlatform || acceptance == "rejected" || acceptance == "cancelled":
			v.Why = "over"
		case payment != "unpaid":
			v.Why = "paid"
		case gone || (fulfillment != "none" && fulfillment != "awaiting_handoff"):
			v.Why = "rider"
		case v.Due <= 0:
			v.Why = "nothing"
		}
		v.Open = v.Why == ""
		var c int64
		if cust != nil {
			c = *cust
		} else if c, err = customerOfPhone(ctx, tx, phone); err != nil {
			return err
		}
		r, err := changeRuleKept(ctx, tx, branchID, c, v.ChangeTo)
		if err != nil {
			return err
		}
		// nobody to keep a balance for: a number that is not a whole one
		if c == 0 && !strings.HasPrefix(phone, "+") && r.Allowed {
			r.Allowed, r.Why = false, "customer"
		}
		v.Rule = r.forDoor()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return v, nil
}

// StaffChangeInput is staff saying, after the order is placed, what the
// customer pays the rider with (nil: as it is) and how they want the change.
type StaffChangeInput struct {
	CashTender *int64 `json:"cash_tender"`
	ChangeTo   string `json:"change_to"`
}

// StaffSetChange is the desk writing down for the customer what they pay
// the rider with and how they want the change (§4.4: asked by message, no
// code: the money goes to the customer, not from them, and they are told),
// until the order is given to a rider: the change to carry is handed over
// with it, worked out for the way kept then (LQ15, PS8). Given to a rider
// already, the desk takes it back from them first.
func (a *App) StaffSetChange(ctx context.Context, orderID int64, in StaffChangeInput, actor Actor) (*Order, error) {
	if _, ok := changeWays[in.ChangeTo]; !ok {
		return nil, ErrValidation("change_to is cash, credit or notes")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		var orderType string
		var was *string
		var wasTender *int64
		var gone bool
		if err := tx.QueryRow(ctx, `SELECT o.order_type, o.change_to, o.cash_tender, `+withRiderSQL+`
			FROM orders o WHERE o.id=$1`, o.ID).Scan(&orderType, &was, &wasTender, &gone); err != nil {
			return err
		}
		switch {
		case o.ServiceType != "delivery" || orderType == TypePlatform || o.Payment != "unpaid" ||
			o.Acceptance == "rejected" || o.Acceptance == "cancelled":
			return ErrInvalidState("only a delivery of the store's own still to be paid at the door")
		case gone || (o.Fulfillment != "none" && o.Fulfillment != "awaiting_handoff"):
			return errChangeWayClosed
		}
		if err := setCashTender(ctx, tx, o.ID, in.CashTender); err != nil {
			return err
		}
		var tender *int64
		if err := tx.QueryRow(ctx, `SELECT cash_tender FROM orders WHERE id=$1`, o.ID).Scan(&tender); err != nil {
			return err
		}
		if tender == nil {
			return ErrInvalidState("say what the customer pays with first")
		}
		due, err := cashDoorDue(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		before := pricing.ChangeCash
		if was != nil {
			before = *was
		}
		sameTender := wasTender != nil && *wasTender == *tender
		switch {
		case *tender <= due && in.ChangeTo != pricing.ChangeCash:
			return ErrInvalidState("the note said leaves no change")
		case sameTender && (*tender <= due || before == in.ChangeTo):
			return nil
		case *tender <= due:
			// another note, and no change of it: nothing to give any way
		case changeWays[in.ChangeTo] > 0:
			// held to the rule as it stands, and said to the customer,
			// with what the note comes to now
			err = a.staffChangeTo(ctx, tx, o.ID, in.ChangeTo)
		default:
			if err = setChangeTo(ctx, tx, o.ID, in.ChangeTo); err == nil && changeWays[before] > 0 {
				err = a.tellChangeUndone(ctx, tx, o.ID, due)
			}
		}
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.change_to",
			map[string]any{"from": before, "to": in.ChangeTo, "tender": *tender, "due": due, "by": "staff"}); err != nil {
			return err
		}
		return bumpAndTell(ctx, tx, o)
	})
}

// ---- the customer says it is not right (§4.9) ----

// changeDisputeDays is how long after the delivery the customer may say
// the change stored for them is not right.
const changeDisputeDays = 30

// DisputeChange is the customer of an order saying that what was stored of
// their change is not right ("不是我同意的"): the store sees it on the order
// and where it counts the cash, and looks into it. Once an order.
func (a *App) DisputeChange(ctx context.Context, token string) (*Order, error) {
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id FROM orders WHERE access_token_hash=$1`, hashToken(token)).Scan(&id); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		var cashID, in int64
		var agreed, disputed, fixed, old bool
		err = tx.QueryRow(ctx, `SELECT c.id, c.change_in, c.change_agreed, c.change_disputed_at IS NOT NULL,
				EXISTS (SELECT 1 FROM cash_change_fixes f WHERE f.collection_id = c.id),
				c.created_at < now() - make_interval(days => $2)
			FROM cash_collections c WHERE c.order_id=$1 AND c.amount_given IS NOT NULL FOR UPDATE OF c`, id, changeDisputeDays).
			Scan(&cashID, &in, &agreed, &disputed, &fixed, &old)
		if isNoRows(err) {
			return ErrInvalidState("no change of this order was stored")
		}
		if err != nil {
			return err
		}
		switch {
		case disputed:
			return nil
		case in == 0 && !agreed && !fixed:
			return ErrInvalidState("no change of this order was stored")
		case old:
			return Err(http.StatusConflict, "CHANGE_DISPUTE_LATE", "too long ago to say so here: contact the store")
		}
		if _, err := tx.Exec(ctx, `UPDATE cash_collections SET change_disputed_at=now() WHERE id=$1`, cashID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, id, Actor{Type: "customer"}, "order.change_disputed",
			map[string]any{"change_in": in, "agreed": agreed}); err != nil {
			return err
		}
		return bumpAndTell(ctx, tx, o)
	})
	if err != nil {
		return nil, wrap("dispute change", err)
	}
	return loadOrder(ctx, a.DB, id)
}

// CloseChangeDispute is the store saying it looked into what the customer
// said about their change, and what it found (note): the customer is told.
// A correction closes it by itself (FixChange).
func (a *App) CloseChangeDispute(ctx context.Context, cashID int64, note string, actor Actor) (*CashCollection, error) {
	note = strings.TrimSpace(note)
	if note == "" || len([]rune(note)) > 200 {
		return nil, ErrValidation("say what you found, in at most 200 characters")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var orderID int64
		if err := tx.QueryRow(ctx, `SELECT order_id FROM cash_collections WHERE id=$1`, cashID).Scan(&orderID); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE cash_collections SET change_dispute_done_at=now(), change_dispute_done_by=$2,
			change_dispute_note=$3 WHERE id=$1 AND change_disputed_at IS NOT NULL AND change_dispute_done_at IS NULL`,
			cashID, nz64(actor.ID), note)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrInvalidState("nothing the customer said is waiting here")
		}
		if err := audit(ctx, tx, o.BranchID, orderID, actor, "cash.change_dispute_done", map[string]any{"note": note}); err != nil {
			return err
		}
		if err := a.tellChangeChecked(ctx, tx, orderID, note); err != nil {
			return err
		}
		return bumpAndTell(ctx, tx, o)
	})
	if err != nil {
		return nil, err
	}
	return cashByID(ctx, a.DB, cashID)
}

// nz64 is nil for 0, for a column that names a user or nobody.
func nz64(v int64) *int64 {
	if v == 0 {
		return nil
	}
	return &v
}

func cashByID(ctx context.Context, q Querier, id int64) (*CashCollection, error) {
	out, err := queryCash(ctx, q, `c.id=$1`, id)
	if err != nil || len(out) == 0 {
		return nil, wrap("load cash", err)
	}
	return out[0], nil
}

// tellChangeChecked tells the customer what the store found about the
// change they said was not right.
func (a *App) tellChangeChecked(ctx context.Context, tx pgx.Tx, orderID int64, note string) error {
	var cust *int64
	var no, store string
	var nonce []byte
	if err := tx.QueryRow(ctx, `SELECT o.customer_id, o.public_no, b.name, o.token_nonce FROM orders o
		JOIN branches b ON b.id = o.branch_id WHERE o.id=$1`, orderID).Scan(&cust, &no, &store, &nonce); err != nil || cust == nil {
		return err
	}
	return tell(ctx, tx, *cust, Message{Kind: "wallet", Key: "store_change_checked", Link: "/o/" + a.orderToken(nonce),
		Args:    map[string]string{"store": store, "no": no, "note": note},
		Title:   fmt.Sprintf("%s 核实了订单 %s 的找零", store, no),
		TitleEn: fmt.Sprintf("%s looked into the change of order %s", store, no),
		Body:    fmt.Sprintf("店铺的答复：%s。还有问题请联系店铺。", note),
		BodyEn:  fmt.Sprintf("The store's answer: %s. Contact the store if this is still not right.", note)})
}

// ---- correcting what the rider wrote down, before the cash is counted (§4.10) ----

// ChangeFixInput corrects what a rider wrote down at the door: what the
// customer really handed over and the way the change was really given, and
// why (rider_typo, customer_gave, way, not_agreed, other: with a note).
type ChangeFixInput struct {
	Given    int64  `json:"given"`
	ChangeTo string `json:"change_to"`
	Reason   string `json:"reason"`
	Note     string `json:"note"`
}

var changeFixReasons = map[string]bool{"rider_typo": true, "customer_gave": true, "way": true, "not_agreed": true, "other": true}

func (in *ChangeFixInput) check() error {
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case in.Given < 0 || in.Given > 100_000_000_00:
		return ErrValidation("given must not be negative")
	case !changeFixReasons[in.Reason]:
		return ErrValidation("reason is rider_typo, customer_gave, way, not_agreed or other")
	case len([]rune(in.Note)) > 200:
		return ErrValidation("note is too long")
	case in.Reason == "other" && in.Note == "":
		return ErrValidation("say why it is corrected")
	}
	if _, ok := changeWays[in.ChangeTo]; !ok {
		return ErrValidation("change_to is cash, credit or notes")
	}
	return nil
}

// ChangeFix is what a correction comes to: the collection as it stands
// after it, what it moves in the customer's balance (Moved: + added, −
// taken back) and what it cannot take back because the customer spent it
// (Lost: the rider still owes the store the cash for it, §4.10). Balance is
// what the customer may be taken back from (their stored principal now).
type ChangeFix struct {
	Cash    *CashCollection `json:"cash"`
	Given   int64           `json:"given"`
	Back    int64           `json:"back"`
	Store   int64           `json:"store"`
	Moved   int64           `json:"moved"`
	Lost    int64           `json:"lost"`
	Balance int64           `json:"balance"`
}

var errChangeFixClosed = Err(http.StatusConflict, "CHANGE_FIX_CLOSED",
	"the cash of this order was counted already: pay the customer back from their balance instead")

// FixChange corrects what was written down as handed over at the door of
// one order and how its change was given, while the rider has not handed
// the cash in yet. What was stored too much is taken back from the
// customer's stored principal (journal change_revoke), as far as they still
// hold it; what was stored too little is added (a second change_in). The
// customer is told. Every correction is a row of cash_change_fixes (W61).
func (a *App) FixChange(ctx context.Context, cashID int64, idemKey string, in ChangeFixInput, actor Actor) (*ChangeFix, error) {
	return a.fixChange(ctx, cashID, idemKey, in, actor, false)
}

// PreviewChangeFix is what FixChange would come to, and does nothing.
func (a *App) PreviewChangeFix(ctx context.Context, cashID int64, in ChangeFixInput) (*ChangeFix, error) {
	if in.Reason == "" {
		in.Reason = "rider_typo"
	}
	return a.fixChange(ctx, cashID, "", in, Actor{Type: "system"}, true)
}

func (a *App) fixChange(ctx context.Context, cashID int64, idemKey string, in ChangeFixInput, actor Actor, dry bool) (*ChangeFix, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	if !dry && (idemKey == "" || len(idemKey) > 100) {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	out := &ChangeFix{}
	scope := fmt.Sprintf("change-fix:%d", cashID)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		*out = ChangeFix{}
		if !dry {
			if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
				return err
			}
		}
		if err := a.fixChangeTx(ctx, tx, cashID, in, actor, out); err != nil {
			return err
		}
		if dry {
			// the collection as it would stand, read before it is undone
			var err error
			if out.Cash, err = cashByID(ctx, tx, cashID); err != nil {
				return err
			}
			return errDryRun
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil && !(dry && errors.Is(err, errDryRun)) {
		return nil, err
	}
	if !dry {
		if out.Cash, err = cashByID(ctx, a.DB, cashID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (a *App) fixChangeTx(ctx context.Context, tx pgx.Tx, cashID int64, in ChangeFixInput, actor Actor, out *ChangeFix) error {
	var orderID int64
	if err := tx.QueryRow(ctx, `SELECT order_id FROM cash_collections WHERE id=$1`, cashID).Scan(&orderID); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return err
	}
	var status, currency string
	var riderID, due, collected, in0, cash0, lost0 int64
	var given0, cap *int64
	var way0 *string
	var disputeOpen bool
	if err := tx.QueryRow(ctx, `SELECT c.reconcile_status, c.rider_id, c.amount_due, c.amount_collected, c.amount_given, c.change_in,
			c.change_cash, c.change_lost, c.change_to, c.change_cap,
			c.change_disputed_at IS NOT NULL AND c.change_dispute_done_at IS NULL, o.currency
		FROM cash_collections c JOIN orders o ON o.id = c.order_id WHERE c.id=$1 FOR UPDATE OF c`, cashID).
		Scan(&status, &riderID, &due, &collected, &given0, &in0, &cash0, &lost0, &way0, &cap, &disputeOpen, &currency); err != nil {
		return err
	}
	switch {
	case status != "pending":
		return errChangeFixClosed
	case collected != due || riderID == 0:
		return ErrInvalidState("only cash a rider took in full at the door is corrected here")
	case in.Given < due:
		return ErrValidation("given is at least what was due: an order paid short is settled where the cash is counted")
	}
	change := in.Given - due
	way := in.ChangeTo
	if change == 0 {
		way = pricing.ChangeCash
	}
	// whose balance: the order's customer. An order under a number alone gets
	// its account only when some of the change is to be kept in it: putting a
	// slip of cash right makes nobody an account (review d70f746 B35+B41-3)
	var has *int64
	if err := tx.QueryRow(ctx, `SELECT customer_id FROM orders WHERE id=$1`, orderID).Scan(&has); err != nil {
		return err
	}
	cust, stores := int64(0), changeWays[way] > 0
	if has != nil {
		cust = *has
	} else if stores {
		r, err := changeRuleOf(ctx, tx, o.BranchID, 0, true)
		if err != nil {
			return err
		}
		if _, some := pricing.ChangeSplit(change, way, r.notes); some == 0 {
			stores = false
		} else if cust, err = a.changeCustomer(ctx, tx, orderID); err != nil {
			return err
		}
	}
	// the truth as it is said now: back in cash, want in the balance
	back, want := change, int64(0)
	if stores {
		if cust == 0 {
			return errChangeOff("customer")
		}
		if err := lockCustomer(ctx, tx, cust); err != nil {
			return err
		}
		r, err := changeRuleOf(ctx, tx, o.BranchID, cust, true)
		if err != nil {
			return err
		}
		// what this order put into the balance is no part of what the
		// customer holds besides it
		if r.Room != nil {
			room := *r.Room + in0
			r.Room = &room
			if r.Why == "cap" && room > 0 {
				r.Why, r.Allowed = "", true
			}
		}
		// taking back is no storing: only more than the order put in is
		// held to what may be stored now (W60, W61). A customer or a store
		// frozen since, the country's switch or a lower most an order may
		// store does not keep in the balance what should not be there.
		if back, want = pricing.ChangeSplit(change, way, r.notes); want > in0 {
			if back, want, err = r.plan(way, change); err != nil {
				return err
			}
			cap = &r.Max
		}
	} else if cust != 0 {
		if err := lockCustomer(ctx, tx, cust); err != nil {
			return err
		}
	}
	// the books hold in0 for this order; they are to hold want
	var posted, balance int64
	var prin *walletAcct
	if cust != 0 && (want != in0 || in0 > 0) {
		if prin, err = walletAccount(ctx, tx, acctPrincipal, o.BranchID, cust, currency); err != nil {
			return err
		}
		balance = prin.Balance
	}
	in1, lost1 := in0, int64(0)
	switch {
	case want > in0:
		posted, in1 = want-in0, want
	case want < in0:
		// taken back as far as the customer still holds it; the rest they
		// spent: it stays stored, the rider's to make good
		can := min(in0-want, max(0, balance))
		posted, in1 = -can, in0-can
		lost1 = in1 - want
	}
	var wayNew *string
	if in1 > 0 || back > 0 {
		wayNew = &way
	}
	if given0 != nil && *given0 == in.Given && in1 == in0 && back == cash0 && lost1 == lost0 &&
		((way0 == nil) == (wayNew == nil)) && (way0 == nil || *way0 == *wayNew) {
		return Err(http.StatusConflict, "CHANGE_FIX_SAME", "this is what is written down already")
	}
	*out = ChangeFix{Given: in.Given, Back: back, Store: in1, Moved: posted, Lost: lost1, Balance: balance}
	var seq int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(seq), 0) + 1 FROM cash_change_fixes WHERE collection_id=$1`, cashID).Scan(&seq); err != nil {
		return err
	}
	var journalID *int64
	if posted != 0 {
		// the customer's account first, then the store's (the lock order)
		if posted > 0 && prin.Frozen {
			return errChangeOff("frozen")
		}
		side, err := walletAccount(ctx, tx, acctChange, o.BranchID, 0, currency)
		if err != nil {
			return err
		}
		kind := "change_in"
		if posted < 0 {
			kind = "change_revoke"
		}
		id, fresh, err := postJournal(ctx, tx, journal{Kind: kind, Idem: fmt.Sprintf("%s:%d:%d", kind, orderID, seq), BranchID: o.BranchID,
			Currency: currency, OrderID: orderID, Actor: actor}, posting{prin.ID, posted}, posting{side.ID, -posted})
		if err != nil {
			return err
		}
		if !fresh {
			return Err(http.StatusConflict, "WALLET_DUPLICATE", "this balance change was already booked: look again")
		}
		journalID = &id
	}
	if _, err := tx.Exec(ctx, `UPDATE cash_collections SET amount_given=$2, change_in=$3, change_cash=$4, change_lost=$5,
		change_to=$6, change_cap=$7 WHERE id=$1`, cashID, in.Given, in1, back, lost1, wayNew, cap); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cash_change_fixes (collection_id, order_id, branch_id, seq, reason, note, given_from, given_to,
		in_from, in_to, cash_from, cash_to, lost_from, lost_to, way_from, way_to, journal_id, by_user)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
		cashID, orderID, o.BranchID, seq, in.Reason, in.Note, given0, in.Given, in0, in1, cash0, back, lost0, lost1, way0, wayNew,
		journalID, nz64(actor.ID)); err != nil {
		return err
	}
	if disputeOpen {
		if _, err := tx.Exec(ctx, `UPDATE cash_collections SET change_dispute_done_at=now(), change_dispute_done_by=$2,
			change_dispute_note=$3 WHERE id=$1`, cashID, nz64(actor.ID), "fix:"+in.Reason); err != nil {
			return err
		}
	}
	detail := map[string]any{"seq": seq, "reason": in.Reason, "given": in.Given, "change_to": way, "change_in": in1, "change_cash": back,
		"was_in": in0, "was_cash": cash0, "moved": posted}
	if given0 != nil {
		detail["was_given"] = *given0
	}
	if lost1 > 0 {
		detail["lost"] = lost1
	}
	if in.Note != "" {
		detail["note"] = in.Note
	}
	if err := audit(ctx, tx, o.BranchID, orderID, actor, "cash.change_fixed", detail); err != nil {
		return err
	}
	// and whoever said it was not right hears what came of it, though no
	// balance moved (review d70f746 B35+B41-10)
	if cust != 0 && (posted != 0 || in0 > 0 || disputeOpen) {
		if err := a.tellChangeFixed(ctx, tx, o, cust, currency, in.Given, due, back, in1, in0, posted); err != nil {
			return err
		}
	}
	return bumpAndTell(ctx, tx, o)
}

// tellChangeFixed tells the customer the store corrected what went into
// their balance from an order's change.
func (a *App) tellChangeFixed(ctx context.Context, tx pgx.Tx, o *lockedOrder, cust int64, currency string, given, due, back, in, was, moved int64) error {
	var no, store, phone string
	var nonce []byte
	if err := tx.QueryRow(ctx, `SELECT o.public_no, b.name, o.token_nonce, c.phone FROM orders o JOIN branches b ON b.id = o.branch_id
		JOIN customers c ON c.id = $2 WHERE o.id=$1`, o.ID, cust).Scan(&no, &store, &nonce, &phone); err != nil {
		return err
	}
	balance, _, err := storeCreditParts(ctx, tx, o.BranchID, phone, currency)
	if err != nil {
		return err
	}
	args := map[string]string{"store": store, "no": no, "given": fmtMoney(given, currency), "due": fmtMoney(due, currency),
		"back": fmtMoney(back, currency), "amount": fmtMoney(in, currency), "was": fmtMoney(was, currency),
		"balance": fmtMoney(balance, currency)}
	m := Message{Kind: "wallet", Key: "store_change_fixed", Link: fmt.Sprintf("/me/store-credit/%d", o.BranchID), Args: args,
		Title:   fmt.Sprintf("更正：订单 %s 的找零存入改为 %s", no, args["amount"]),
		TitleEn: fmt.Sprintf("Corrected: %s of the change of order %s is in your balance", args["amount"], no),
		Body: fmt.Sprintf("%s 更正了订单 %s 门口收的钱：你给了 %s，应付 %s，找回现金 %s，存进余额 %s（原来记的是 %s）。现在余额 %s。不对的话请联系店铺。",
			store, no, args["given"], args["due"], args["back"], args["amount"], args["was"], args["balance"]),
		BodyEn: fmt.Sprintf("%s corrected what was taken at the door for order %s: you handed over %s for %s due, %s came back in cash and %s is in your balance (it was written down as %s). Your balance is now %s. Not right? Contact the store.",
			store, no, args["given"], args["due"], args["back"], args["amount"], args["was"], args["balance"])}
	if moved > 0 {
		args["more"] = fmtMoney(moved, currency)
	}
	return tell(ctx, tx, cust, m)
}

// ChangeFixRow is one correction of an order's change, for the order's
// page and where the cash is counted.
type ChangeFixRow struct {
	Seq       int       `json:"seq"`
	Reason    string    `json:"reason"`
	Note      string    `json:"note,omitempty"`
	GivenFrom *int64    `json:"given_from"`
	GivenTo   int64     `json:"given_to"`
	InFrom    int64     `json:"in_from"`
	InTo      int64     `json:"in_to"`
	CashFrom  int64     `json:"cash_from"`
	CashTo    int64     `json:"cash_to"`
	Lost      int64     `json:"lost"`
	WayFrom   string    `json:"way_from,omitempty"`
	WayTo     string    `json:"way_to,omitempty"`
	By        string    `json:"by,omitempty"`
	At        time.Time `json:"at"`
}

// ChangeFixes lists the corrections of one collection, oldest first.
func (a *App) ChangeFixes(ctx context.Context, cashID int64) ([]ChangeFixRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT f.seq, f.reason, f.note, f.given_from, f.given_to, f.in_from, f.in_to, f.cash_from, f.cash_to,
			f.lost_to, COALESCE(f.way_from, ''), COALESCE(f.way_to, ''), COALESCE(u.display_name, ''), f.created_at
		FROM cash_change_fixes f LEFT JOIN users u ON u.id = f.by_user WHERE f.collection_id=$1 ORDER BY f.seq`, cashID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChangeFixRow, error) {
		var x ChangeFixRow
		return x, r.Scan(&x.Seq, &x.Reason, &x.Note, &x.GivenFrom, &x.GivenTo, &x.InFrom, &x.InTo, &x.CashFrom, &x.CashTo, &x.Lost,
			&x.WayFrom, &x.WayTo, &x.By, &x.At)
	})
	if out == nil {
		out = []ChangeFixRow{}
	}
	return out, err
}

// ---- the platform's look by rider (§4.5, §4.12) ----

// ChangeRider is how one rider of a store gave change into balances over
// the days looked at: Orders with change stored and how much, how many of
// them at the door on the customer's yes (Agreed), how many the customer
// said were not right (Disputed) and how many the store corrected (Fixed).
type ChangeRider struct {
	RiderID  int64  `json:"rider_id"`
	Rider    string `json:"rider"`
	BranchID int64  `json:"branch_id"`
	Store    string `json:"store"`
	Currency string `json:"currency"`
	Orders   int    `json:"orders"`
	Stored   int64  `json:"stored"`
	Agreed   int    `json:"agreed"`
	Disputed int    `json:"disputed"`
	Fixed    int    `json:"fixed"`
}

// ChangeRiders lists, for a country, the riders who gave change into
// balances in the last days, those who did so at the door most first: a
// rider who "has no change" order after order shows here (Q6).
func (a *App) ChangeRiders(ctx context.Context, country string, days int) ([]ChangeRider, error) {
	if days < 1 || days > 366 {
		return nil, ErrValidation("days is 1 to 366")
	}
	rows, err := a.DB.Query(ctx, `SELECT c.rider_id, COALESCE(u.display_name, ''), c.branch_id, b.name, b.currency,
			count(*) FILTER (WHERE c.change_in > 0), COALESCE(sum(c.change_in), 0)::bigint,
			count(*) FILTER (WHERE c.change_agreed), count(*) FILTER (WHERE c.change_disputed_at IS NOT NULL),
			count(*) FILTER (WHERE EXISTS (SELECT 1 FROM cash_change_fixes f WHERE f.collection_id = c.id))
		FROM cash_collections c JOIN branches b ON b.id = c.branch_id LEFT JOIN users u ON u.id = c.rider_id
		WHERE upper(b.country_code) = upper($1) AND c.created_at >= now() - make_interval(days => $2) AND c.amount_given IS NOT NULL
			AND (c.change_in > 0 OR c.change_agreed OR c.change_disputed_at IS NOT NULL
				OR EXISTS (SELECT 1 FROM cash_change_fixes f WHERE f.collection_id = c.id))
		GROUP BY c.rider_id, u.display_name, c.branch_id, b.name, b.currency
		ORDER BY 8 DESC, 9 DESC, 10 DESC, 6 DESC, c.rider_id LIMIT 200`, country, days)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChangeRider, error) {
		var x ChangeRider
		return x, r.Scan(&x.RiderID, &x.Rider, &x.BranchID, &x.Store, &x.Currency, &x.Orders, &x.Stored, &x.Agreed, &x.Disputed, &x.Fixed)
	})
	if out == nil {
		out = []ChangeRider{}
	}
	return out, err
}
