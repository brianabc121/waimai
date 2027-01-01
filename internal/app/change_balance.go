package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Change kept as a balance (docs/CHANGE_TO_BALANCE_DESIGN.md; rules
// LQ13–LQ16 of docs/PRICING_CHECK.md, W59, W60, W62 of
// docs/BALANCE_CHECK.md): a customer who pays a delivery at the door with a
// note bigger than what is due may have the change put into their balance
// at the store instead of getting it back in cash: all of it, or the notes
// back and the coins stored. It goes into their stored principal (their own
// money: spent like it, paid back like it, never expiring, no bonus on it)
// the moment the rider confirms the delivery, for what the customer really
// handed over. It is no money of the order: the order's amounts, the
// takings and the bills never read it (LQ13). The rider carries no change
// for what is stored (LQ15) and hands the cash in with the order's (LQ16).

// acctChange is the store's side of change stored into balances: the cash
// it took for it (≤ 0).
const acctChange = "store_change"

func init() { bookKinds[acctChange] = true }

// ChangeRule is whether the change of a note may go into a customer's
// balance at a store as things stand, and how much of it (LQ14, W60).
type ChangeRule struct {
	Allowed bool `json:"allowed"`
	// Why not: country (not on there, or the store keeps another money), store (the store has
	// 退款和找零存店铺余额 off, docs/MERCHANT_FEATURES_DESIGN.md F20), new_store,
	// frozen (the store's balances or this customer's), customer (nobody to
	// store it for), cap (the customer holds all one may at a store).
	Why string `json:"why,omitempty"`
	// Max is the most one order stores; Notes the country's notes, by
	// which "the notes back, the rest stored" is worked out (empty: not
	// offered, as in a country whose cash table was not checked yet); Room what the customer may still hold at the store under
	// the country's cap (nil: no cap).
	Max   int64   `json:"max"`
	Notes []int64 `json:"notes"`
	Room  *int64  `json:"room,omitempty"`
	// Last is how the customer had their change the last time (the
	// checkout page starts from it, Q2).
	Last string `json:"last,omitempty"`
	// CashUnit and CashMode are how cash is rounded at the store's door
	// now (LQ4; a unit of 0: not rounded): the change of a note is what is
	// over what is taken at the door, rounded so.
	CashUnit int64  `json:"cash_unit"`
	CashMode string `json:"cash_mode,omitempty"`
	// UpTo: the store turned the switch off after the customer chose this
	// way: not Allowed (store), yet it and what stores less may still be
	// written down, nothing that stores more (§4.11).
	UpTo string `json:"up_to,omitempty"`
	// notes is the country's notes even where "the notes back" is no longer
	// offered: what was given that way is still worked out by them.
	notes []int64
}

// changeRuleOf reads the rule for a store and a customer (0: nobody yet,
// only the store's side is looked at). chosen: for an order whose customer
// chose it already; the store's switch is for new choices, what was chosen
// is still done once it is turned off (§4.11). All the change into the
// balance needs no notes, so the country's cash table need not be checked
// (brian 2026-12-28, §14.2 item 9); "the notes back" does.
func changeRuleOf(ctx context.Context, q Querier, branchID, customerID int64, chosen bool) (*ChangeRule, error) {
	var country, currency string
	var storeOn, storeFrozen, stored, countryOn, notesOn, custFrozen bool
	var cap, setMax, unit, held int64
	var notes []int64
	err := q.QueryRow(ctx, `SELECT upper(b.country_code), b.currency, feature_on(b.id, 'store_credit'), b.credit_frozen,
			COALESCE(sc.enabled, false), COALESCE(sc.cap, 0),
			COALESCE(r.change_credit, false), COALESCE(r.change_max, 0),
			COALESCE(r.change_notes AND r.verified_at IS NOT NULL, false), COALESCE(r.notes, '{}'), COALESCE(r.min_unit, 1),
			COALESCE((SELECT sum(w.balance) FROM wallet_accounts w WHERE w.customer_id = $2 AND w.currency = b.currency
				AND ((`+inBook("w", "b.id")+` AND w.kind IN ('stored_principal', 'stored_bonus'))
					OR (w.branch_id = b.id AND w.kind = 'pack_principal'))), 0)::bigint,
			EXISTS (SELECT 1 FROM wallet_accounts w WHERE w.customer_id = $2 AND w.currency = b.currency AND w.frozen
				AND ((`+inBook("w", "b.id")+` AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus'))
					OR (w.branch_id = b.id AND w.kind = 'pack_principal')))
		FROM branches b LEFT JOIN stored_countries sc ON sc.country_code = upper(b.country_code)
			LEFT JOIN cash_rules r ON r.country = upper(b.country_code)
		WHERE b.id = $1`, branchID, customerID).Scan(&country, &currency, &storeOn, &storeFrozen, &stored, &cap,
		&countryOn, &setMax, &notesOn, &notes, &unit, &held, &custFrozen)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r := &ChangeRule{Max: pricing.ChangeMax(setMax, notes, unit), Notes: []int64{}, notes: notes}
	if notesOn {
		r.Notes = notes
	}
	if r.CashUnit, r.CashMode, err = branchCashRule(ctx, q, branchID); err != nil {
		return nil, err
	}
	if cap > 0 {
		room := max(0, cap-held)
		r.Room = &room
	}
	switch {
	case !stored || !countryOn || CurrencyOf(country) != currency || r.Max <= 0:
		r.Why = "country"
	case !storeOn && !chosen:
		r.Why = "store"
	case storeFrozen || custFrozen:
		r.Why = "frozen"
	case r.Room != nil && *r.Room <= 0:
		r.Why = "cap"
	default:
		// a new store does not sell stored value, nor takes change into it (Q9, B-S10)
		ns, err := newStoreOf(ctx, q, branchID)
		if err != nil {
			return nil, err
		}
		if ns != nil && !ns.set.NewStoredValue {
			r.Why = "new_store"
		}
	}
	r.Allowed = r.Why == ""
	if customerID != 0 {
		var last *string
		if err := q.QueryRow(ctx, `SELECT (SELECT o.change_to FROM orders o WHERE o.customer_id = $1 AND o.change_to IS NOT NULL
			ORDER BY o.id DESC LIMIT 1)`, customerID).Scan(&last); err != nil {
			return nil, err
		}
		if last != nil {
			r.Last = *last
		}
	}
	return r, nil
}

// changeRuleKept is changeRuleOf for writing down another way for an order
// that keeps the way was already ("" for none): a new choice, but the
// store's switch alone, turned off since, does not take back what the
// customer chose: that way and those that store less still count (UpTo).
func changeRuleKept(ctx context.Context, q Querier, branchID, customerID int64, was string) (*ChangeRule, error) {
	r, err := changeRuleOf(ctx, q, branchID, customerID, false)
	if err != nil || r.Why != "store" || changeWays[was] == 0 {
		return r, err
	}
	if r, err = changeRuleOf(ctx, q, branchID, customerID, true); err != nil || !r.Allowed {
		return r, err
	}
	r.Allowed, r.Why, r.UpTo = false, "store", was
	return r, nil
}

// customerOfPhone is the account of a number, 0 when it has none: whose
// balance counts for an order placed under the number alone.
func customerOfPhone(ctx context.Context, q Querier, phone string) (id int64, err error) {
	if phone == "" {
		return 0, nil
	}
	err = q.QueryRow(ctx, `SELECT COALESCE((SELECT id FROM customers WHERE phone=$1), 0)`, phone).Scan(&id)
	return id, err
}

func errChangeOff(why string) error {
	return ErrD(http.StatusConflict, "CHANGE_OFF", "change cannot go into the balance here now: give it back in cash",
		map[string]any{"why": why})
}

// changeWays ranks the ways by what they store: the door may give the
// change a way that stores no more than the customer chose without asking
// them again (to store more, the customer says yes at the door: batch 2).
var changeWays = map[string]int{pricing.ChangeCash: 0, pricing.ChangeNotes: 1, pricing.ChangeCredit: 2}

// plan works out how change is given the way to under the rule: what the
// rider gives back in cash and what is stored. CHANGE_OFF when nothing may
// be stored now, CHANGE_TOO_BIG (with max) when it is more than one order
// may store, STORED_CAP when the customer would hold more than one may.
func (r *ChangeRule) plan(to string, change int64) (back, store int64, err error) {
	if change <= 0 {
		return 0, 0, nil
	}
	if to != pricing.ChangeCredit && to != pricing.ChangeNotes {
		return change, 0, nil
	}
	if !r.Allowed && r.UpTo == "" {
		return 0, 0, errChangeOff(r.Why)
	}
	if to == pricing.ChangeNotes && len(r.Notes) == 0 {
		return 0, 0, errChangeOff("notes")
	}
	if r.UpTo != "" && changeWays[to] > changeWays[r.UpTo] {
		return 0, 0, errChangeOff("store")
	}
	back, store = pricing.ChangeSplit(change, to, r.Notes)
	if store > r.Max {
		return 0, 0, ErrD(http.StatusUnprocessableEntity, "CHANGE_TOO_BIG", "more change than one order may put into the balance",
			map[string]any{"max": r.Max, "store": store})
	}
	if r.Room != nil && store > *r.Room {
		return 0, 0, ErrD(http.StatusConflict, "STORED_CAP", "this would hold more than the most one customer may hold at a store",
			map[string]any{"room": *r.Room, "store": store})
	}
	return back, store, nil
}

// setChangeTo keeps how the customer wants the change of the note they said
// they pay with (orders.change_to): only with a note said that is more than
// what is to take at the door (setCashTender before this); a way that
// stores is held to the rule as it stands now, and again at the door. The
// store's switch, turned off since, does not refuse a way that stores no
// more than the one the order keeps (§4.11: what was chosen is still done).
func setChangeTo(ctx context.Context, tx pgx.Tx, orderID int64, to string) error {
	if to == "" {
		return nil
	}
	if _, ok := changeWays[to]; !ok {
		return ErrValidation("change_to is cash, credit or notes")
	}
	var tender, cust *int64
	var branchID int64
	var was string
	if err := tx.QueryRow(ctx, `SELECT cash_tender, customer_id, branch_id, COALESCE(change_to, '') FROM orders WHERE id=$1`, orderID).
		Scan(&tender, &cust, &branchID, &was); err != nil {
		return err
	}
	if tender == nil {
		return nil
	}
	due, err := cashDoorDue(ctx, tx, orderID)
	if err != nil || *tender <= due {
		return err
	}
	if to != pricing.ChangeCash {
		if cust == nil {
			return errChangeOff("customer")
		}
		r, err := changeRuleKept(ctx, tx, branchID, *cust, was)
		if err != nil {
			return err
		}
		if _, _, err := r.plan(to, *tender-due); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET change_to=$2 WHERE id=$1`, orderID, to)
	return err
}

// DoorCash is what the customer handed over at the door in cash and, when
// the way the change is given was changed there, the new way ("" as the
// customer chose).
type DoorCash struct {
	Given    int64  `json:"given"`
	ChangeTo string `json:"change_to"`
	// Agreed: the customer said yes at the door to a way that stores more
	// than they chose when they ordered (§4.5, Q6); the rider vouches for
	// it, the customer is told at once and may say it was not so.
	Agreed bool `json:"agreed"`
}

func (d *DoorCash) check() error {
	if d == nil {
		return nil
	}
	if d.Given < 0 || d.Given > 100_000_000_00 {
		return ErrValidation("given must not be negative")
	}
	if _, ok := changeWays[d.ChangeTo]; !ok && d.ChangeTo != "" {
		return ErrValidation("change_to is cash, credit or notes")
	}
	return nil
}

// givenNeeded refuses cash taken at the door of an order whose customer
// chose to have their change stored by a page that does not say what they
// handed over (due is what is to take): nothing could be stored for them,
// nor would they be told.
func givenNeeded(ctx context.Context, q Querier, orderID, due int64) error {
	var to *string
	var tender *int64
	if err := q.QueryRow(ctx, `SELECT change_to, cash_tender FROM orders WHERE id=$1`, orderID).Scan(&to, &tender); err != nil {
		return err
	}
	if to == nil || changeWays[*to] == 0 || tender == nil || *tender <= due {
		return nil
	}
	return ErrD(http.StatusUnprocessableEntity, "GIVEN_NEEDED",
		"say what the customer handed over: they chose to have their change put into their balance", map[string]any{"change_to": *to})
}

// ChangeRuleOf is the rule of change kept as a balance at a store, for a
// customer (0: the store's side alone).
func (a *App) ChangeRuleOf(ctx context.Context, branchID, customerID int64) (*ChangeRule, error) {
	return changeRuleOf(ctx, a.DB, branchID, customerID, false)
}

// doorChange is the change of one delivery as it was given at the door.
type doorChange struct {
	To          string
	Back, Store int64
	Cap         *int64
	Customer    int64
	Chosen      string // what the customer chose when they ordered
	// Agreed: given a way that stores more than chosen, on the customer's
	// yes at the door
	Agreed bool
}

// changeAtDoor works out how change (what the customer handed over less
// what was due; none: nothing is given either way) of the locked order is
// given: the way the
// customer chose when they ordered, or doorTo when the door gives it
// another way: one that stores no more, or one that stores more when the
// customer said yes to it at the door (agreed; CHANGE_NOT_ASKED otherwise).
// Storing more than was chosen is a new choice: the store's switch counts,
// and a customer known by the order's number alone gets their account now.
// The customer's row is locked first, so what they hold stands still until
// it is stored.
func (a *App) changeAtDoor(ctx context.Context, tx pgx.Tx, o *lockedOrder, change int64, doorTo string, agreed bool) (*doorChange, error) {
	var chosen *string
	var cust *int64
	if err := tx.QueryRow(ctx, `SELECT change_to, customer_id FROM orders WHERE id=$1`, o.ID).Scan(&chosen, &cust); err != nil {
		return nil, err
	}
	d := &doorChange{To: pricing.ChangeCash, Chosen: pricing.ChangeCash}
	if chosen != nil {
		d.To, d.Chosen = *chosen, *chosen
	}
	if doorTo != "" {
		if changeWays[doorTo] > changeWays[d.Chosen] {
			if !agreed {
				return nil, ErrD(http.StatusConflict, "CHANGE_NOT_ASKED", "the customer did not ask for this much of the change to be stored",
					map[string]any{"chosen": d.Chosen})
			}
			d.Agreed = true
		}
		d.To = doorTo
	}
	if cust != nil {
		d.Customer = *cust
	}
	if change <= 0 {
		d.Agreed = false
		return d, nil
	}
	if d.To == pricing.ChangeCash {
		d.Back = change
		return d, nil
	}
	if d.Customer == 0 && d.Agreed {
		var err error
		if d.Customer, err = a.changeCustomer(ctx, tx, o.ID); err != nil {
			return nil, err
		}
	}
	if d.Customer == 0 {
		return nil, errChangeOff("customer")
	}
	if err := lockCustomer(ctx, tx, d.Customer); err != nil {
		return nil, err
	}
	r, err := changeRuleOf(ctx, tx, o.BranchID, d.Customer, !d.Agreed)
	if err != nil {
		return nil, err
	}
	if d.Back, d.Store, err = r.plan(d.To, change); err != nil {
		return nil, err
	}
	d.Cap = &r.Max
	return d, nil
}

// storeChange books change stored for the locked order (journal change_in:
// the customer's stored principal +x, the store's store_change −x, in the
// merchant's book when its stores share one wallet) and tells the customer.
// One an order: the key is the order's.
func (a *App) storeChange(ctx context.Context, tx pgx.Tx, o *lockedOrder, d *doorChange, given, due int64, actor Actor) error {
	var currency, no, store string
	if err := tx.QueryRow(ctx, `SELECT o.currency, o.public_no, b.name FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.id=$1`, o.ID).Scan(&currency, &no, &store); err != nil {
		return err
	}
	var balance int64
	if d.Store > 0 {
		// the customer's account first, then the store's (the lock order)
		prin, err := walletAccount(ctx, tx, acctPrincipal, o.BranchID, d.Customer, currency)
		if err != nil {
			return err
		}
		if prin.Frozen {
			return errChangeOff("frozen")
		}
		side, err := walletAccount(ctx, tx, acctChange, o.BranchID, 0, currency)
		if err != nil {
			return err
		}
		if err := postNew(ctx, tx, journal{Kind: "change_in", Idem: fmt.Sprintf("change_in:%d", o.ID), BranchID: o.BranchID,
			Currency: currency, OrderID: o.ID, Actor: actor}, posting{prin.ID, d.Store}, posting{side.ID, -d.Store}); err != nil {
			return err
		}
	}
	// the customer is told whenever they asked for change to be stored,
	// stored or not: what the rider wrote down they handed over, what came
	// back in cash, what went into the balance (§4.9)
	if d.Customer == 0 || (d.Store == 0 && changeWays[d.Chosen] == 0) {
		return nil
	}
	phone := ""
	if err := tx.QueryRow(ctx, `SELECT phone FROM customers WHERE id=$1`, d.Customer).Scan(&phone); err != nil {
		return err
	}
	var err error
	if balance, _, err = storeCreditParts(ctx, tx, o.BranchID, phone, currency); err != nil {
		return err
	}
	args := map[string]string{"store": store, "no": no, "given": fmtMoney(given, currency), "due": fmtMoney(due, currency),
		"back": fmtMoney(d.Back, currency), "amount": fmtMoney(d.Store, currency), "balance": fmtMoney(balance, currency)}
	body, bodyEn, err := walletNote(ctx, tx, o.BranchID, "", args)
	if err != nil {
		return err
	}
	// the page's words for it: its own, with the chain's line when the
	// balance is good at all its stores
	if _, chain := args["_body"]; chain && d.Store > 0 {
		args["_body"] = "msg.store_change_in.body_chain"
	} else {
		delete(args, "_body")
	}
	said := fmt.Sprintf("订单 %s：骑手记的是你给了 %s，应付 %s，找回现金 %s，存进余额 %s。", no, args["given"], args["due"], args["back"], args["amount"])
	saidEn := fmt.Sprintf("Order %s: the rider wrote down %s handed over for %s due, %s given back in cash, %s put into your balance.",
		no, args["given"], args["due"], args["back"], args["amount"])
	m := Message{Kind: "wallet", Link: fmt.Sprintf("/me/store-credit/%d", o.BranchID), Args: args}
	if d.Agreed && d.Store > 0 {
		// stored at the door on the customer's yes, more than they chose
		// when they ordered: said so, with the way to say it was not so
		// (the order's page, §4.9)
		var rider string
		var nonce []byte
		if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT u.display_name FROM cash_collections c JOIN users u ON u.id = c.rider_id
			WHERE c.order_id = o.id), ''), o.token_nonce FROM orders o WHERE o.id=$1`, o.ID).Scan(&rider, &nonce); err != nil {
			return err
		}
		args["rider"] = rider
		if args["_body"] == "" {
			args["_body"] = "msg.store_change_in.body_door"
		} else {
			args["_body"] = "msg.store_change_in.body_door_chain"
		}
		m.Link = "/o/" + a.orderToken(nonce)
		said += fmt.Sprintf("骑手 %s 在门口改成了存余额（你当面同意的）；不是你同意的，请打开订单点“不是我同意的”。", rider)
		saidEn += fmt.Sprintf(" The rider %s changed it to your balance at the door (you said yes there); if you did not, open the order and tap \"I did not agree\".", rider)
	}
	if d.Store > 0 {
		m.Key = "store_change_in"
		m.Title = fmt.Sprintf("找零 %s 已存进你在 %s 的余额", args["amount"], store)
		m.TitleEn = fmt.Sprintf("%s of change went into your balance at %s", args["amount"], store)
		m.Body = said + fmt.Sprintf("现在余额 %s，下次下单会自动先用，也可以随时到店退现金。%s不对的话请联系店铺。", args["balance"], body)
		m.BodyEn = saidEn + fmt.Sprintf(" Your balance is now %s: it pays your next order first, and the store pays it back in cash whenever you ask. %s Not right? Contact the store.",
			args["balance"], bodyEn)
	} else {
		m.Key = "store_change_none"
		m.Title = fmt.Sprintf("这单的找零没有存进 %s 的余额", store)
		m.TitleEn = fmt.Sprintf("No change went into your balance at %s", store)
		m.Body = said + "不对的话请联系店铺。"
		m.BodyEn = saidEn + " Not right? Contact the store."
	}
	return tell(ctx, tx, d.Customer, m)
}

// TenderChange is how the change of an order paid at the door is given: To
// is the way the customer chose when they ordered. Until the cash is taken,
// Back and Store are what the note they said comes to that way (when the
// way cannot be done as things stand, all of it back in cash and Why says
// why not) and Rule is the rule, for the rider's page to work out what
// another note comes to. Once taken (Done), Given is what they handed over,
// Back what came back in cash, Store what went into their balance and To
// the way it was given at the door (Order.ChangeTo stays what they chose).
type TenderChange struct {
	To    string      `json:"to"`
	Rule  *ChangeRule `json:"rule,omitempty"`
	Why   string      `json:"why,omitempty"`
	Given *int64      `json:"given,omitempty"`
	Back  int64       `json:"back"`
	Store int64       `json:"store"`
	Done  bool        `json:"done"`
	// Once taken: Agreed says the door stored more than the customer chose,
	// on their yes there; Fixed that the store corrected what the rider
	// wrote down. Disputed: the customer said it is not right (DisputeOpen:
	// they still may say so), and what the store found once it looked
	// (DisputeDone, DisputeNote) (§4.9, §4.10).
	Agreed      bool       `json:"agreed,omitempty"`
	Fixed       bool       `json:"fixed,omitempty"`
	DisputeOpen bool       `json:"dispute_open,omitempty"`
	DisputedAt  *time.Time `json:"disputed_at,omitempty"`
	DisputeDone bool       `json:"dispute_done,omitempty"`
	DisputeNote string     `json:"dispute_note,omitempty"`
}

// ForRider leaves the rider what the door needs of the rule: the most this
// order stores is no more than the customer has room for, without saying
// what they hold; nothing of what they chose before.
func (c *TenderChange) ForRider() {
	if c == nil {
		return
	}
	// what the customer said afterwards is between them and the store
	c.DisputeOpen, c.DisputedAt, c.DisputeDone, c.DisputeNote = false, nil, false, ""
	if c.Rule != nil {
		c.Rule = c.Rule.forDoor()
	}
}

// forDoor is the rule as a rider's phone gets it: the most the order stores
// is no more than the customer has room for, without saying what they hold;
// nothing of what they chose before.
func (r *ChangeRule) forDoor() *ChangeRule {
	c := *r
	if c.Room != nil {
		c.Max, c.Room = min(c.Max, *c.Room), nil
	}
	c.Last = ""
	return &c
}

// forStaff is the rule as the store's people get it with an order, n being
// how many orders read with it put change into the same balance: the same as
// the rider's. What the customer still has room for says what they hold
// (the country's cap is known), and a look at a customer's balance is one
// of the desk's own, written down each time (docs/CHANGE_TO_BALANCE_DESIGN.md
// §14.2; review d70f746 B35+B41-4). Only when the orders of one customer
// could together be over it does the desk's sheet of a rider back need it,
// to give the change of the last of them in cash.
func (r *ChangeRule) forStaff(n int64) *ChangeRule {
	c := r.forDoor()
	if n > 1 && r.Room != nil && *r.Room < n*r.Max {
		c.Room = r.Room
	}
	return c
}

// doorRules gives a rider's orders still to be paid for at the door the
// rule for change stored on the customer's yes there (Order.DoorRule, §4.4,
// LQ14): a new choice, so the store's switch counts. None when it cannot be
// done as things stand, nor for an order whose customer chose all of it
// stored already (nothing stores more). An order under a number alone goes
// by the account of that number, which the change is stored in; with none
// yet, it gets the store's side of the rule: the account is made when the
// change is stored (changeCustomer).
func (a *App) doorRules(ctx context.Context, orders []*Order) error {
	byID := map[int64]*Order{}
	var ids []int64
	for _, o := range orders {
		if o == nil || o.Delivery == nil || o.ServiceType != "delivery" || boardDue(o) <= 0 || o.ChangeTo == pricing.ChangeCredit {
			continue
		}
		switch o.Delivery.Status {
		case "assigned", "picked_up", "arrived":
			byID[o.ID] = o
			ids = append(ids, o.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	type row struct {
		id, cust int64
		phone    string
	}
	rows, err := a.DB.Query(ctx, `SELECT id, COALESCE(customer_id, 0), customer_phone FROM orders WHERE id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.cust, &x.phone)
	})
	if err != nil {
		return err
	}
	for _, x := range list {
		if x.cust == 0 && !strings.HasPrefix(x.phone, "+") {
			continue
		}
		o := byID[x.id]
		if x.cust == 0 {
			if x.cust, err = customerOfPhone(ctx, a.DB, x.phone); err != nil {
				return err
			}
		}
		r, err := changeRuleOf(ctx, a.DB, o.BranchID, x.cust, false)
		if err != nil {
			return err
		}
		if r.Allowed {
			o.DoorRule = r.forDoor()
		}
	}
	return nil
}

// loadTenderChange gives the orders the way their customers chose
// (Order.ChangeTo) and their change (Order.TenderChange): those whose
// customer asked for change to be stored and that are still to be paid at
// the door, and those paid at the door with what was handed over written
// down.
func loadTenderChange(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	type row struct {
		id, branch int64
		to         *string
		cust       *int64
		given      *int64
		in, back   int64
		doorTo     *string
		taken      bool
		shown      bool
		agreed     bool
		fixed      bool
		recent     bool
		disputed   *time.Time
		done       bool
		note       string
	}
	rows, err := q.Query(ctx, `SELECT o.id, o.branch_id, o.change_to, o.customer_id, c.amount_given, COALESCE(c.change_in, 0),
			COALESCE(c.change_cash, 0), c.change_to, c.amount_given IS NOT NULL,
			c.amount_given IS NOT NULL OR (o.change_to IN ('credit', 'notes') AND c.id IS NULL
				AND o.payment_status = 'unpaid' AND o.acceptance_status NOT IN ('rejected', 'cancelled')),
			COALESCE(c.change_agreed, false), EXISTS (SELECT 1 FROM cash_change_fixes f WHERE f.collection_id = c.id),
			COALESCE(c.created_at >= now() - make_interval(days => $2), false), c.change_disputed_at,
			c.change_dispute_done_at IS NOT NULL, COALESCE(c.change_dispute_note, '')
		FROM orders o LEFT JOIN cash_collections c ON c.order_id = o.id
		WHERE o.id = ANY($1) AND (c.amount_given IS NOT NULL OR o.change_to IS NOT NULL)`, ids, changeDisputeDays)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.branch, &x.to, &x.cust, &x.given, &x.in, &x.back, &x.doorTo, &x.taken, &x.shown,
			&x.agreed, &x.fixed, &x.recent, &x.disputed, &x.done, &x.note)
	})
	if err != nil {
		return err
	}
	// how many of these orders put change into one balance
	same := map[[2]int64]int64{}
	for _, x := range list {
		if x.shown && !x.taken && x.cust != nil {
			same[[2]int64{x.branch, *x.cust}]++
		}
	}
	for _, x := range list {
		o := byID[x.id]
		if o == nil {
			continue
		}
		c := &TenderChange{To: pricing.ChangeCash}
		if x.to != nil {
			c.To, o.ChangeTo = *x.to, *x.to
		}
		if !x.shown {
			continue
		}
		o.TenderChange = c
		if x.taken {
			c.Given, c.Back, c.Store, c.Done = x.given, x.back, x.in, true
			// the way it was given at the door
			if x.doorTo != nil {
				c.To = *x.doorTo
			}
			c.Agreed, c.Fixed, c.DisputedAt, c.DisputeDone = x.agreed, x.fixed, x.disputed, x.done
			// a correction closes it with its reason, which is the store's own
			if x.done && !strings.HasPrefix(x.note, "fix:") {
				c.DisputeNote = x.note
			}
			c.DisputeOpen = x.disputed == nil && x.recent && (x.in > 0 || x.agreed || x.fixed)
			continue
		}
		var cust int64
		if x.cust != nil {
			cust = *x.cust
		}
		rule, err := changeRuleOf(ctx, q, x.branch, cust, true)
		if err != nil {
			return err
		}
		c.Rule = rule.forStaff(same[[2]int64{x.branch, cust}])
		due := boardDue(o)
		if o.CashTender == nil || *o.CashTender <= due {
			continue
		}
		change := *o.CashTender - due
		var perr error
		if cust == 0 {
			perr = errChangeOff("customer")
		} else {
			c.Back, c.Store, perr = rule.plan(c.To, change)
		}
		if perr != nil {
			c.Back, c.Store, c.Why = change, 0, errCode(perr)
			if ae, ok := perr.(*Error); ok && ae.Code == "CHANGE_OFF" {
				if d, ok := ae.Details.(map[string]any); ok {
					c.Why, _ = d["why"].(string)
				}
			}
		}
	}
	return nil
}

// errCode is the code of one of our errors, "" for another.
func errCode(err error) string {
	if ae, ok := err.(*Error); ok {
		return ae.Code
	}
	return ""
}

// changeToCarry is the change the store gives the rider to carry for an
// order whose customer said what they pay with (tender ≥ due): only the
// part the rider gives back in cash (LQ15). What is to be stored needs no
// change; when it cannot be stored as things stand, all of it is carried.
func changeToCarry(ctx context.Context, q Querier, orderID, branchID, due int64, tender *int64) (int64, bool, error) {
	if tender == nil || *tender <= due {
		return 0, false, nil
	}
	var to *string
	var cust *int64
	if err := q.QueryRow(ctx, `SELECT change_to, customer_id FROM orders WHERE id=$1`, orderID).Scan(&to, &cust); err != nil {
		return 0, false, err
	}
	if to == nil || changeWays[*to] == 0 || cust == nil {
		return 0, false, nil
	}
	r, err := changeRuleOf(ctx, q, branchID, *cust, true)
	if err != nil {
		return 0, false, err
	}
	back, _, perr := r.plan(*to, *tender-due)
	if perr != nil {
		return 0, false, nil
	}
	return back, true, nil
}

// ---- the checks ----

// checkOrderChange checks the change of one order against what was taken at
// its door and the books (LQ13, LQ14, W59, W60): what the customer handed
// over is what was taken, stored and given back; nothing is stored but for
// a delivery's customer who handed over more than was due, the way it was
// given at the door, no more than one order could store then; and the books
// hold exactly what the collection says was stored, for that customer, at
// the order's store.
func checkOrderChange(ctx context.Context, q Querier, orderID int64) []string {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var has, agreed bool
	var due, collected, in, cash, lost, booked, storeSide int64
	var given, cap, cust *int64
	var to, chosen *string
	var service, otype string
	var journals, others, fixes int
	err := q.QueryRow(ctx, `SELECT c.id IS NOT NULL, COALESCE(c.amount_due, 0), COALESCE(c.amount_collected, 0), c.amount_given,
			COALESCE(c.change_in, 0), COALESCE(c.change_cash, 0), c.change_to, c.change_cap, o.customer_id, o.service_type, o.order_type,
			COALESCE(c.change_lost, 0), COALESCE(c.change_agreed, false), o.change_to,
			(SELECT count(*) FROM cash_change_fixes f WHERE f.order_id = o.id),
			COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
				JOIN wallet_accounts w ON w.id = p.account_id
				WHERE j.order_id = o.id AND j.kind IN ('change_in', 'change_revoke') AND w.kind = 'stored_principal'), 0)::bigint,
			COALESCE((SELECT sum(p.amount) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
				JOIN wallet_accounts w ON w.id = p.account_id
				WHERE j.order_id = o.id AND j.kind IN ('change_in', 'change_revoke') AND w.kind = 'store_change'), 0)::bigint,
			(SELECT count(*) FROM wallet_journals j WHERE j.order_id = o.id AND j.kind IN ('change_in', 'change_revoke')),
			(SELECT count(*) FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
				JOIN wallet_accounts w ON w.id = p.account_id
				WHERE j.order_id = o.id AND j.kind IN ('change_in', 'change_revoke')
					AND (j.branch_id <> o.branch_id OR w.currency <> o.currency
						OR (w.customer_id IS NOT NULL AND w.customer_id IS DISTINCT FROM o.customer_id)))
		FROM orders o LEFT JOIN cash_collections c ON c.order_id = o.id WHERE o.id=$1`, orderID).
		Scan(&has, &due, &collected, &given, &in, &cash, &to, &cap, &cust, &service, &otype, &lost, &agreed, &chosen, &fixes,
			&booked, &storeSide, &journals, &others)
	if err != nil {
		return []string{"LQ13 read: " + err.Error()}
	}
	// LQ13 what was handed over is what was taken, stored and given back;
	// what a correction could not take back from the customer stays stored
	// and is no part of what they handed over
	switch {
	case given == nil && (in != 0 || cash != 0 || lost != 0):
		fail("LQ13 nothing written down as handed over, yet %d stored and %d given back", in, cash)
	case given != nil && *given >= due && (collected != due || *given+lost != collected+in+cash || lost > in):
		fail("LQ13 handed over %d for %d due: taken %d, stored %d (%d of it not taken back), given back %d", *given, due, collected, in, lost, cash)
	case given != nil && *given < due && (collected != *given || in != 0 || cash != 0 || lost != 0):
		fail("LQ13 handed over %d, short of %d due: taken %d, stored %d, given back %d", *given, due, collected, in, cash)
	}
	// LQ14 the way it was given at the door
	if in > 0 || cash > 0 {
		switch {
		case to == nil:
			fail("LQ14 change given (%d stored, %d back) and no way written down", in, cash)
		case *to == pricing.ChangeCash && in != lost:
			fail("LQ14 change given back in cash, yet %d stored", in-lost)
		case *to == pricing.ChangeCredit && cash != 0:
			fail("LQ14 change all stored, yet %d given back", cash)
		}
	}
	// LQ14 more is stored than the way the customer chose only on their yes
	// at the door, or by a correction of the store's (each in its row)
	was := pricing.ChangeCash
	if chosen != nil {
		was = *chosen
	}
	if to != nil && in > lost && changeWays[*to] > changeWays[was] && !agreed && fixes == 0 {
		fail("LQ14 change stored the way %s, the customer chose %s and no yes at the door is written down", *to, was)
	}
	if agreed && (to == nil || changeWays[*to] <= changeWays[was]) && fixes == 0 {
		way := ""
		if to != nil {
			way = *to
		}
		fail("LQ14 a yes at the door written down for the way %q, which stores no more than the %s chosen", way, was)
	}
	// W60 only a delivery's customer stores change, no more than one order could
	if in > 0 {
		if service != "delivery" || otype == TypePlatform || cust == nil {
			fail("W60 %d of change stored for a %s order (%s) of customer %v", in, service, otype, cust)
		}
		if in > lost && (cap == nil || in-lost > *cap) {
			fail("W60 %d of change stored, one order could store %v", in-lost, cap)
		}
	}
	// W59 the books hold what the collection says, for the order's customer at its store
	if booked != in || storeSide != -in {
		fail("W59 the collection says %d of change stored, the books %d for the customer and %d for the store (%d journals)",
			in, booked, storeSide, journals)
	}
	if !has && journals != 0 {
		fail("W59 %d journals of change and no cash taken at the door", journals)
	}
	if others != 0 {
		fail("W59 %d postings of change at another store, in another currency or for another customer", others)
	}
	if fixes > 0 || journals > 1 {
		bad = append(bad, checkOrderFixes(ctx, q, orderID)...)
	}
	return bad
}

// checkOrderFixes checks the corrections of one order's change (W61): each
// moved the books by exactly what it says (a change_revoke taking back, a
// second change_in adding, none when nothing moved), one follows from the
// one before, the last is what the collection says now, every journal of
// the order's change but the first is a correction's, and all were made
// before the cash was counted.
func checkOrderFixes(ctx context.Context, q Querier, orderID int64) []string {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	type fix struct {
		seq                                int
		givenFrom                          *int64
		givenTo, inFrom, inTo              int64
		cashFrom, cashTo, lostFrom, lostTo int64
		wayFrom, wayTo                     string
		kind                               string
		moved, due                         int64
		sameOrder, late                    bool
	}
	rows, err := q.Query(ctx, `SELECT f.seq, f.given_from, f.given_to, f.in_from, f.in_to, f.cash_from, f.cash_to, f.lost_from, f.lost_to,
			COALESCE(f.way_from, ''), COALESCE(f.way_to, ''), COALESCE(j.kind, ''),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = j.id AND w.kind = 'stored_principal'), 0)::bigint,
			j.id IS NULL OR j.order_id = f.order_id,
			c.reconciled_at IS NOT NULL AND f.created_at > c.reconciled_at, c.amount_due
		FROM cash_change_fixes f JOIN cash_collections c ON c.id = f.collection_id
			LEFT JOIN wallet_journals j ON j.id = f.journal_id
		WHERE f.order_id = $1 ORDER BY f.seq`, orderID)
	if err != nil {
		return []string{"W61 read: " + err.Error()}
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fix, error) {
		var x fix
		return x, r.Scan(&x.seq, &x.givenFrom, &x.givenTo, &x.inFrom, &x.inTo, &x.cashFrom, &x.cashTo, &x.lostFrom, &x.lostTo,
			&x.wayFrom, &x.wayTo, &x.kind, &x.moved, &x.sameOrder, &x.late, &x.due)
	})
	if err != nil {
		return []string{"W61 read: " + err.Error()}
	}
	for i, x := range list {
		want := ""
		switch {
		case x.inTo > x.inFrom:
			want = "change_in"
		case x.inTo < x.inFrom:
			want = "change_revoke"
		}
		if x.moved != x.inTo-x.inFrom || x.kind != want || !x.sameOrder {
			fail("W61 correction %d: stored %d → %d, its journal (%s) moved %d", x.seq, x.inFrom, x.inTo, x.kind, x.moved)
		}
		if x.lostTo > x.inTo || x.givenTo+x.lostTo != x.due+x.inTo+x.cashTo {
			fail("W61 correction %d: handed over %d for %d due, stored %d (%d of it not taken back), given back %d",
				x.seq, x.givenTo, x.due, x.inTo, x.lostTo, x.cashTo)
		}
		if x.late {
			fail("W61 correction %d was made after the cash was counted", x.seq)
		}
		if i > 0 {
			p := list[i-1]
			if x.seq != p.seq+1 || x.givenFrom == nil || *x.givenFrom != p.givenTo || x.inFrom != p.inTo || x.cashFrom != p.cashTo ||
				x.lostFrom != p.lostTo || x.wayFrom != p.wayTo {
				fail("W61 correction %d does not start where correction %d ended", x.seq, p.seq)
			}
		}
	}
	var given *int64
	var in, cash, lost int64
	var way string
	var more int
	if err := q.QueryRow(ctx, `SELECT c.amount_given, c.change_in, c.change_cash, c.change_lost, COALESCE(c.change_to, ''),
			(SELECT count(*) FROM wallet_journals j WHERE j.order_id = c.order_id AND (j.kind = 'change_revoke'
				OR (j.kind = 'change_in' AND j.idem_key <> 'change_in:' || c.order_id))
				AND NOT EXISTS (SELECT 1 FROM cash_change_fixes f WHERE f.journal_id = j.id))
		FROM cash_collections c WHERE c.order_id=$1`, orderID).Scan(&given, &in, &cash, &lost, &way, &more); err != nil {
		if isNoRows(err) {
			if len(list) > 0 {
				fail("W61 %d corrections and no cash taken at the door", len(list))
			}
			return bad
		}
		return append(bad, "W61 read: "+err.Error())
	}
	if n := len(list); n > 0 {
		l := list[n-1]
		if given == nil || *given != l.givenTo || in != l.inTo || cash != l.cashTo || lost != l.lostTo || way != l.wayTo {
			fail("W61 the collection says handed over %v, stored %d, given back %d (%s), its last correction %d, %d, %d (%s)",
				given, in, cash, way, l.givenTo, l.inTo, l.cashTo, l.wayTo)
		}
	} else if lost != 0 {
		fail("W61 %d of change not taken back and no correction", lost)
	}
	if more != 0 {
		fail("W61 %d journals of the order's change belong to no correction", more)
	}
	return bad
}

// checkChangeBooks checks the stores' side of change stored (W62, W59):
// each book's store_change is what its orders' collections say was stored,
// taken negative; and every journal of change belongs to an order.
func checkChangeBooks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	if err := rowsEach(ctx, q, `SELECT COALESCE(w.scope_id, c.scope_id), COALESCE(w.currency, c.currency), COALESCE(w.balance, 0),
			COALESCE(c.stored, 0)
		FROM (SELECT scope_id, currency, sum(balance)::bigint AS balance FROM wallet_accounts WHERE kind = 'store_change' GROUP BY 1, 2) w
		FULL JOIN (SELECT x.scope_id, x.currency, sum(x.amount)::bigint AS stored FROM (
				SELECT w2.scope_id, w2.currency, p.amount FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
					JOIN wallet_accounts w2 ON w2.id = p.account_id
				WHERE j.kind IN ('change_in', 'change_revoke') AND w2.kind = 'stored_principal') x GROUP BY 1, 2) c
			ON c.scope_id = w.scope_id AND c.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> -COALESCE(c.stored, 0)`, nil, func(r pgx.Rows) error {
		var scope, bal, stored int64
		var cur string
		if err := r.Scan(&scope, &cur, &bal, &stored); err != nil {
			return err
		}
		bad = append(bad, fmt.Sprintf("W62 book %d (%s): store_change %d, change stored for customers %d", scope, cur, bal, stored))
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j WHERE j.kind IN ('change_in', 'change_revoke')
		AND (j.order_id IS NULL OR NOT EXISTS (SELECT 1 FROM cash_collections c WHERE c.order_id = j.order_id))`, nil,
		func(r pgx.Rows) error {
			var id int64
			var kind string
			if err := r.Scan(&id, &kind); err != nil {
				return err
			}
			bad = append(bad, fmt.Sprintf("W59 journal %d (%s) belongs to no order with cash taken at the door", id, kind))
			return nil
		}); err != nil {
		return nil, err
	}
	// W61 every taking back, and every storing after an order's first, is a
	// correction's
	if err := rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j WHERE (j.kind = 'change_revoke'
			OR (j.kind = 'change_in' AND j.idem_key <> 'change_in:' || j.order_id))
		AND NOT EXISTS (SELECT 1 FROM cash_change_fixes f WHERE f.journal_id = j.id)`, nil,
		func(r pgx.Rows) error {
			var id int64
			var kind string
			if err := r.Scan(&id, &kind); err != nil {
				return err
			}
			bad = append(bad, fmt.Sprintf("W61 journal %d (%s) belongs to no correction", id, kind))
			return nil
		}); err != nil {
		return nil, err
	}
	// every collection with change stored is in the books (the orders the
	// journals name are checked one by one; this finds one with no journal)
	if err := rowsEach(ctx, q, `SELECT c.order_id, c.change_in FROM cash_collections c WHERE c.change_in > 0
		AND NOT EXISTS (SELECT 1 FROM wallet_journals j WHERE j.order_id = c.order_id AND j.kind = 'change_in')`, nil,
		func(r pgx.Rows) error {
			var id, in int64
			if err := r.Scan(&id, &in); err != nil {
				return err
			}
			bad = append(bad, fmt.Sprintf("W59 order %d: %d of change stored and no journal", id, in))
			return nil
		}); err != nil {
		return nil, err
	}
	return bad, nil
}

// errChangeWayClosed: the order is with a rider (or on the road), the change
// to carry was worked out for the way chosen then (LQ15): another way is
// said at the door.
var errChangeWayClosed = Err(http.StatusConflict, "CHANGE_WAY_CLOSED",
	"the order is with the rider: tell them at the door how you want your change")

// CustomerSetChangeTo is the customer choosing another way for the change
// of the note they said they pay with, after ordering (§4.3): until the
// order is given to a rider. The rule is held as for a new choice.
func (a *App) CustomerSetChangeTo(ctx context.Context, token, to string) (*Order, error) {
	if _, ok := changeWays[to]; !ok {
		return nil, ErrValidation("change_to is cash, credit or notes")
	}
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
		var tender *int64
		var was *string
		var busy bool
		if err := tx.QueryRow(ctx, `SELECT o.cash_tender, o.change_to,
				EXISTS (SELECT 1 FROM delivery_tasks d WHERE d.order_id = o.id AND d.status IN ('assigned', 'picked_up', 'arrived', 'delivered'))
				OR EXISTS (SELECT 1 FROM rider_floats f WHERE f.order_id = o.id AND f.status = 'out')
				OR EXISTS (SELECT 1 FROM courier_jobs j WHERE j.order_id = o.id AND j.status = 'active')
			FROM orders o WHERE o.id=$1`, id).Scan(&tender, &was, &busy); err != nil {
			return err
		}
		switch {
		case o.ServiceType != "delivery" || o.Payment != "unpaid" || o.Acceptance == "rejected" || o.Acceptance == "cancelled":
			return ErrInvalidState("only a delivery still to be paid at the door")
		case busy || (o.Fulfillment != "none" && o.Fulfillment != "awaiting_handoff"):
			return errChangeWayClosed
		case tender == nil:
			return ErrInvalidState("say what you pay with first")
		}
		due, err := cashDoorDue(ctx, tx, id)
		if err != nil {
			return err
		}
		if *tender <= due {
			return ErrInvalidState("the note you said leaves no change")
		}
		if was != nil && *was == to {
			return nil
		}
		if err := setChangeTo(ctx, tx, id, to); err != nil {
			return err
		}
		if err := bump(ctx, tx, id); err != nil {
			return err
		}
		before := pricing.ChangeCash
		if was != nil {
			before = *was
		}
		if err := audit(ctx, tx, o.BranchID, id, Actor{Type: "customer"}, "order.change_to",
			map[string]any{"from": before, "to": to, "tender": *tender, "due": due}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: id})
	})
	if err != nil {
		return nil, wrap("change to", err)
	}
	return loadOrder(ctx, a.DB, id)
}

// changeOpenOf gives the customer's page of an order the rule under which
// they may still choose another way for the change of the note they said
// (Order.ChangeOpen): a delivery still to be paid at the door with a note
// said that leaves change, not with a rider yet. None when storing is off
// and nothing was chosen to be stored: there is nothing to choose.
func changeOpenOf(ctx context.Context, q Querier, o *Order) error {
	if o.ServiceType != "delivery" || o.PaymentStatus != "unpaid" || o.AcceptanceStatus == "rejected" ||
		o.AcceptanceStatus == "cancelled" || (o.FulfillmentStatus != "none" && o.FulfillmentStatus != "awaiting_handoff") ||
		o.CashTender == nil || *o.CashTender <= boardDue(o) {
		return nil
	}
	var cust *int64
	var busy bool
	if err := q.QueryRow(ctx, `SELECT o.customer_id,
			EXISTS (SELECT 1 FROM delivery_tasks d WHERE d.order_id = o.id AND d.status IN ('assigned', 'picked_up', 'arrived', 'delivered'))
			OR EXISTS (SELECT 1 FROM rider_floats f WHERE f.order_id = o.id AND f.status = 'out')
			OR EXISTS (SELECT 1 FROM courier_jobs j WHERE j.order_id = o.id AND j.status = 'active')
		FROM orders o WHERE o.id=$1`, o.ID).Scan(&cust, &busy); err != nil {
		return err
	}
	if busy || cust == nil {
		return nil
	}
	r, err := changeRuleKept(ctx, q, o.BranchID, *cust, o.ChangeTo)
	if err != nil {
		return err
	}
	if r.Allowed || changeWays[o.ChangeTo] > 0 {
		o.ChangeOpen = r
	}
	return nil
}
