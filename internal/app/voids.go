package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Voiding dishes on any order, and refunds by dish once paid
// (docs/VOID_ITEM_DESIGN.md). A void takes portions of one line off an order
// that is still in the store: a delivery until the rider takes it, a pickup
// until it is collected, a table until it pays. What was sent to the kitchen
// is never deleted: the portions go to a cancelled line with the reason.
// A dish the kitchen had already started is lost: its stock is not returned,
// the kitchen has to acknowledge the void, and voiding it needs the
// "void dishes already made" permission or a manager's approval.

// OrderVoid is one void as the order pages show it.
type OrderVoid struct {
	ID         int64      `json:"id"`
	ItemID     int64      `json:"item_id"`
	BatchSeq   int        `json:"batch_seq"`
	Name       string     `json:"name"`
	Qty        int        `json:"qty"`
	Amount     int64      `json:"amount"`
	Reason     string     `json:"reason"`
	ReasonKind string     `json:"reason_kind"`
	WasStatus  string     `json:"was_status"`
	Wasted     bool       `json:"wasted"`
	StationID  *int64     `json:"station_id"`
	Before     int64      `json:"total_before"`
	After      int64      `json:"total_after"`
	By         string     `json:"by,omitempty"`
	ApprovedBy string     `json:"approved_by,omitempty"`
	NeedsAck   bool       `json:"needs_ack"`
	AckAt      *time.Time `json:"ack_at"`
	AckBy      string     `json:"ack_by,omitempty"`
	At         time.Time  `json:"at"`
}

// RefundLine is one dish of a refund.
type RefundLine struct {
	ItemID int64  `json:"item_id"`
	Name   string `json:"name"`
	Qty    int    `json:"qty"`
	Amount int64  `json:"amount"`
}

// OrderRefund is money given back by dish after the customer paid.
type OrderRefund struct {
	ID         int64        `json:"id"`
	Lines      []RefundLine `json:"lines"`
	Amount     int64        `json:"amount"`
	Method     string       `json:"method"`
	Reason     string       `json:"reason"`
	ReasonKind string       `json:"reason_kind"`
	By         string       `json:"by,omitempty"`
	ApprovedBy string       `json:"approved_by,omitempty"`
	At         time.Time    `json:"at"`
	// ToCredit is how much went into the customer's store balance; the rest
	// was given back as Method says (docs/REFUND_BALANCE_DESIGN.md §6).
	ToCredit int64  `json:"to_credit"`
	PayType  string `json:"pay_type"`
	// PackPart is what went back to session cards as uses (BK6).
	PackPart int64 `json:"pack_part,omitempty"`
}

// VoidInput is what the void sheet sends.
type VoidInput struct {
	// Qty is how many portions; 0 means the whole line.
	Qty    int    `json:"qty"`
	Reason string `json:"reason"`
	// ReasonKind is store (the store's fault: the promotion stays) or
	// customer (the promotion is worked out again on what is left).
	ReasonKind string `json:"reason_kind"`
	// ExpectedVersion is the order version the sheet was priced on; 0 skips the check.
	ExpectedVersion int `json:"expected_version"`
	// cascade marks the void of a gift that follows the void of the line
	// that earned it (gifts.go): the customer and the rider were told once.
	cascade bool
	// tableOnly: the table bill's void takes only a dine-in line, refused
	// before anything is written (review 5b80f72 B02-8, B30-2)
	tableOnly bool
	// noPrice: the caller prices the order itself once every line is as it
	// is to be (the platform changing its order, PushReplace): the line is
	// taken off, its stock and the kitchen dealt with, the amounts left
	// alone and no customer told. voidID is the return it made.
	noPrice bool
	// askGifts: the gifts that go with what is taken off need the same word
	// as any other dish when the kitchen already started them: a whole table
	// called off changes nothing without it (ZT2; review 1184f67 B58-1)
	askGifts bool
	voidID   *int64
}

// VoidQuote is what a void would do, before it is done.
type VoidQuote struct {
	Name   string `json:"name"`
	Qty    int    `json:"qty"`
	MaxQty int    `json:"max_qty"`
	Amount int64  `json:"amount"`
	// WasStatus is how far the dish has got: pending, preparing, ready, served, packed.
	WasStatus string     `json:"was_status"`
	StartedAt *time.Time `json:"started_at"`
	Wasted    bool       `json:"wasted"`
	// NeedsApproval is set when this person may not void a dish already made.
	NeedsApproval bool   `json:"needs_approval"`
	Before        Totals `json:"before"`
	After         Totals `json:"after"`
	// Less is how much less the customer pays.
	Less int64 `json:"less"`
	// The promotion before and after, when it changes.
	PromoBefore string `json:"promo_before"`
	PromoAfter  string `json:"promo_after"`
	PromoDown   bool   `json:"promo_down"`
	Rider       string `json:"rider"`
	Packed      bool   `json:"packed"`
	Version     int    `json:"version"`
}

// VoidResult is the order (or table bill) after a void.
type VoidResult struct {
	Quote     *VoidQuote `json:"quote"`
	Order     *Order     `json:"order"`
	SessionID *int64     `json:"session_id"`
	// AccessToken opens the customer's order page, for the message the desk sends.
	AccessToken string `json:"access_token,omitempty"`
}

var (
	errVoidClosed = Err(http.StatusConflict, "VOID_CLOSED",
		"the order has left the store; dishes can no longer be voided (refund them once delivered)")
	errLastDish = Err(http.StatusConflict, "LAST_DISH",
		"this is the last dish of the order; cancel the order instead")
	errVoidApproval = ErrD(http.StatusForbidden, "VOID_NEEDS_APPROVAL",
		"the kitchen already started this dish; voiding it needs a manager", map[string]any{"perm": PermOrderVoid})
	errDryRun = errors.New("dry run")
)

// voidOpen is the cut-off for voiding: like adding dishes, but a table too.
func voidOpen(o *lockedOrder) bool {
	switch {
	case o.Acceptance != "pending" && o.Acceptance != "accepted":
		return false
	case o.Kind == KindParcel:
		// a parcel order's fees change only by quoting again before it is
		// paid (JY9); after that, by a refund
		return false
	case o.ServiceType == "dine_in":
		return o.Fulfillment != "dined"
	case o.ServiceType == "delivery":
		return o.Fulfillment == "none" || o.Fulfillment == "awaiting_handoff"
	case o.ServiceType == "pickup":
		return o.Fulfillment == "none" || o.Fulfillment == "awaiting_pickup"
	}
	return false
}

// QuoteVoid works out a void without doing it: the void runs in a
// transaction that is rolled back.
func (a *App) QuoteVoid(ctx context.Context, itemID int64, in VoidInput, canMade bool) (*VoidQuote, error) {
	var q *VoidQuote
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		q, err = a.voidLine(ctx, tx, itemID, in, Actor{Type: "staff"}, canMade, true)
		if err != nil {
			return err
		}
		return errDryRun
	})
	if err != nil && !errors.Is(err, errDryRun) {
		return nil, err
	}
	return q, nil
}

// VoidLine takes portions of a line off its order. canMade says the person
// may void a dish the kitchen already started (permission or approval).
func (a *App) VoidLine(ctx context.Context, itemID int64, in VoidInput, actor Actor, canMade bool) (*VoidResult, error) {
	var q *VoidQuote
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		q, err = a.voidLine(ctx, tx, itemID, in, actor, canMade, false)
		return err
	})
	if err != nil {
		return nil, err
	}
	var orderID int64
	if err := a.DB.QueryRow(ctx, `SELECT order_id FROM order_items WHERE id=$1`, itemID).Scan(&orderID); err != nil {
		return nil, err
	}
	o, err := loadOrder(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	r := &VoidResult{Quote: q, Order: o, SessionID: o.SessionID}
	if o.SessionID == nil {
		r.AccessToken = a.orderToken(o.tokenNonce)
	}
	return r, nil
}

// VoidItem is the table bill's void (PR #105): a reason the desk tapped,
// counted as the store's, by someone who may void anything on the table.
func (a *App) VoidItem(ctx context.Context, itemID int64, reason string, qty int, actor Actor) (*Bill, error) {
	r, err := a.VoidTableLine(ctx, itemID, VoidInput{Qty: qty, Reason: reason, ReasonKind: "store"}, actor, true)
	if err != nil {
		return nil, err
	}
	return loadBill(ctx, a.DB, *r.SessionID)
}

// VoidTableLine is VoidLine for a table's bill: a line of another kind of
// order is refused before anything is done.
func (a *App) VoidTableLine(ctx context.Context, itemID int64, in VoidInput, actor Actor, canMade bool) (*VoidResult, error) {
	in.tableOnly = true
	return a.VoidLine(ctx, itemID, in, actor, canMade)
}

func (a *App) voidLine(ctx context.Context, tx pgx.Tx, itemID int64, in VoidInput, actor Actor, canMade, dry bool) (*VoidQuote, error) {
	if in.Qty < 0 {
		return nil, ErrValidation("qty must be positive")
	}
	reason := strings.TrimSpace(in.Reason)
	if !dry && (reason == "" || utf8.RuneCountInString(reason) > 200) {
		return nil, ErrValidation("reason is required")
	}
	if reason == "" {
		reason = "-"
	}
	if in.ReasonKind == "" {
		in.ReasonKind = "store"
	}
	if in.ReasonKind != "store" && in.ReasonKind != "customer" {
		return nil, ErrValidation("reason_kind is store or customer")
	}
	// Lock order first (and the table, for a dine-in line), then the line.
	var orderID int64
	var sessionID *int64
	if err := tx.QueryRow(ctx, `SELECT i.order_id, o.session_id FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.id=$1`, itemID).Scan(&orderID, &sessionID); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if in.tableOnly && sessionID == nil {
		return nil, ErrInvalidState("this is not a dine-in item")
	}
	if sessionID != nil {
		s, err := lockSession(ctx, tx, *sessionID)
		if err != nil {
			return nil, err
		}
		if s.Status != "open" {
			return nil, ErrSessionClosed
		}
	}
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return nil, err
	}
	if !voidOpen(o) {
		return nil, errVoidClosed
	}
	if err := checkVersion(o, in.ExpectedVersion); err != nil {
		return nil, err
	}
	var (
		status, name            string
		menuItem, unit, batchID int64
		lineQty                 int
		needsPrep, isGift, bag  bool
		served, started         *time.Time
		stationID               *int64
	)
	if err := tx.QueryRow(ctx, `SELECT prep_status, name, item_id, qty, unit_price, batch_id, needs_prep, served_at,
		prep_started_at, station_id, is_gift, packed FROM order_items WHERE id=$1 FOR UPDATE`, itemID).
		Scan(&status, &name, &menuItem, &lineQty, &unit, &batchID, &needsPrep, &served, &started, &stationID, &isGift, &bag); err != nil {
		return nil, err
	}
	b, err := readBranch(ctx, tx, o.BranchID)
	if err != nil {
		return nil, err
	}
	if status == "cancelled" {
		if dry {
			return nil, ErrInvalidState("this dish was already voided")
		}
		return &VoidQuote{Name: name}, nil // already voided: harmless
	}
	qty := in.Qty
	if qty == 0 || qty > lineQty {
		qty = lineQty
	}
	// what is bought, not what comes free with it: an order of gifts alone
	// is not an order (the gifts go with the line that earned them)
	if o.ServiceType != "dine_in" && !isGift {
		var left int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(qty), 0) FROM order_items WHERE order_id=$1 AND prep_status <> 'cancelled'
			AND NOT is_gift`, o.ID).Scan(&left); err != nil {
			return nil, err
		}
		if left-qty <= 0 {
			return nil, errLastDish
		}
	}
	was := status
	switch {
	case served != nil:
		was = "served"
	case o.ServiceType != "dine_in" && (o.Packing == "packed" || bag):
		// packed with the order, also once the order is open again: the first
		// line taken off opened it, and the second one was put back on the
		// shelf although both had been in the bag (review d70f746 B34-10)
		was = "packed"
	}
	// A dish that needs no cooking (a bottle from the fridge) is never lost
	// unless it already went out with the order.
	wasted := was != "pending" && (needsPrep || was == "served" || was == "packed")
	q := &VoidQuote{Name: name, Qty: qty, MaxQty: lineQty, Amount: unit * int64(qty), WasStatus: was,
		StartedAt: started, Wasted: wasted, NeedsApproval: wasted && !canMade, Packed: was == "packed",
		Version: o.Version}
	if !dry && q.NeedsApproval {
		return nil, errVoidApproval
	}
	before, err := loadOrder(ctx, tx, o.ID)
	if err != nil {
		return nil, err
	}
	q.Before = before.Totals
	if before.Delivery != nil && (before.Delivery.Status == "assigned") {
		q.Rider = before.Delivery.RiderName
	}
	q.PromoBefore = before.Totals.PromotionName
	var promoBefore int64
	for _, d := range before.Discounts {
		if d.Kind == "promotion" {
			promoBefore += d.Amount
		}
	}
	if o.ServiceType == "dine_in" && before.Totals.PromotionID != 0 && promoBefore == 0 {
		promoBefore = before.Totals.MerchantDiscount
	}

	// The line: all of it, or split with the voided portions on a new line.
	voidedLine := itemID
	if qty >= lineQty {
		if _, err := tx.Exec(ctx, `UPDATE order_items SET prep_status='cancelled', void_reason=$2 WHERE id=$1`, itemID, reason); err != nil {
			return nil, err
		}
	} else {
		if err := tx.QueryRow(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name, name_en,
			unit_price, qty, line_total, options, note, needs_prep, prep_status, name_customer, note_tags,
			station_id, station_name, served_at, void_reason, basket_no, prep_started_at, prep_started_by, ready_at, ready_by, base_name,
			is_gift, gift_promo_id, gift_for, gift_per, gift_value, ready_via, undo_count, rush_at, price_source, added_by, packed)
			SELECT order_id, branch_id, batch_id, item_id, name, name_en, unit_price, $2::int, unit_price * $2::int, options, note,
			needs_prep, 'cancelled', name_customer, note_tags, station_id, station_name, served_at, $3, basket_no,
			prep_started_at, prep_started_by, ready_at, ready_by, base_name, is_gift, gift_promo_id, gift_for, gift_per, gift_value,
			ready_via, undo_count, rush_at, price_source, added_by, packed
			FROM order_items WHERE id=$1 RETURNING id`, itemID, qty, reason).Scan(&voidedLine); err != nil {
			return nil, wrap("split voided line", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE order_items SET qty = qty - $2::int, line_total = unit_price * (qty - $2::int) WHERE id=$1`,
			itemID, qty); err != nil {
			return nil, err
		}
	}
	// stock: not made comes back as it was taken; made stays out as 退货损耗
	// (docs/INVENTORY_DESIGN.md §7.1, KC6)
	if err := stockGiveBack(ctx, tx, itemID, qty, lineQty, fmt.Sprintf("void:%d", voidedLine), wasteKind(wasted), nil, actor); err != nil {
		return nil, err
	}

	// The money: everything is priced again on what is left
	// (docs/VOID_ITEM_DESIGN.md §6); a percentage off at checkout carries
	// over, a round-off or a typed amount to pay is dropped.
	// A gift was free: taking it off changes no amount, and nothing is
	// priced again (a round-off given at checkout stays; D16).
	after := before.Totals
	switch {
	case isGift, in.noPrice:
	case o.ServiceType == "dine_in":
		if err := moneyEvent(ctx, tx, "void", itemID, actor); err != nil {
			return nil, err
		}
		if after, err = repriceTable(ctx, tx, b, o.ID, in.ReasonKind == "store", false); err != nil {
			return nil, err
		}
	default:
		if err := moneyEvent(ctx, tx, "void", itemID, actor); err != nil {
			return nil, err
		}
		if after, err = a.repriceAfterVoid(ctx, tx, b, o, in.ReasonKind); err != nil {
			return nil, err
		}
	}
	if o.ServiceType != "dine_in" && o.Acceptance == "accepted" {
		// A packed order is checked again without the dish.
		if o.Packing == "packed" {
			if _, err := tx.Exec(ctx, `UPDATE orders SET packing_status='waiting_items', fulfillment_status='none'
				WHERE id=$1`, o.ID); err != nil {
				return nil, err
			}
		}
		if err := recomputePacking(ctx, tx, o.ID); err != nil {
			return nil, err
		}
	}
	q.After = after
	q.Less = q.Before.Total - after.Total
	q.PromoAfter = after.PromotionName
	// a gift changes no amount, so no promotion went down (review 58fcf7d J19)
	q.PromoDown = !isGift && after.PromotionDiscount < promoBefore
	if dry {
		return q, nil
	}

	var by, approvedBy *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	if actor.ApprovedBy != 0 {
		approvedBy = &actor.ApprovedBy
	}
	needsAck := wasted && needsPrep && (was == "preparing" || was == "ready")
	// 厨房 off: no screen to see it on (GJ26)
	if needsAck {
		if err := tx.QueryRow(ctx, `SELECT feature_on($1, 'kitchen')`, o.BranchID).Scan(&needsAck); err != nil {
			return nil, err
		}
	}
	var voidID int64
	if err := tx.QueryRow(ctx, `INSERT INTO order_voids (order_id, branch_id, batch_id, item_id, name, qty, amount, reason,
		reason_kind, was_status, wasted, station_id, total_before, total_after, voided_by, approved_by, needs_ack)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`,
		o.ID, o.BranchID, batchID, voidedLine, name, qty, q.Amount, reason, in.ReasonKind, was, wasted, stationID,
		q.Before.Total, after.Total, by, approvedBy, needsAck).Scan(&voidID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE order_items SET void_id=$2 WHERE id=$1`, voidedLine, voidID); err != nil {
		return nil, err
	}
	if in.voidID != nil {
		*in.voidID = voidID
	}
	// a table's bill moved on when it was priced again; a gift taken off a
	// table is not priced again, and the bill changed all the same (review
	// 5b80f72 B02-10)
	if o.ServiceType != "dine_in" || isGift {
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, manifest_version=manifest_version+1,
			updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return nil, err
		}
	}
	action := "order.item_voided"
	if o.ServiceType == "dine_in" {
		action = "table.item_voided" // as PR #105 logged it
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, action, map[string]any{"item_id": itemID, "void_id": voidID,
		"name": name, "qty": qty, "reason": reason, "kind": in.ReasonKind, "was": was, "wasted": wasted,
		"total_before": q.Before.Total, "total": after.Total}); err != nil {
		return nil, err
	}
	// the gifts the voided portions had earned go with them
	if !isGift {
		over, err := giftExcess(ctx, tx, itemID, lineQty-qty)
		if err != nil {
			return nil, err
		}
		for _, id := range sortedKeys(over) {
			if _, err := a.voidLine(ctx, tx, id, VoidInput{Qty: over[id], Reason: reason, ReasonKind: in.ReasonKind,
				cascade: true}, actor, canMade || !in.askGifts, false); err != nil {
				return nil, err
			}
		}
	}
	riders := []int64{}
	if o.ServiceType != "dine_in" && !in.cascade {
		var riderID int64
		err := tx.QueryRow(ctx, `SELECT rider_id FROM delivery_tasks WHERE order_id=$1 AND status='assigned'`, o.ID).Scan(&riderID)
		if err == nil {
			riders = append(riders, riderID)
			if err := a.pushRider(ctx, tx, riderID, o.ID, "voided"); err != nil {
				return nil, err
			}
		} else if !isNoRows(err) {
			return nil, err
		}
		if !in.noPrice {
			if err := a.notifyCustomer(ctx, tx, o.ID, "item_voided"); err != nil {
				return nil, err
			}
		}
	}
	// what a key's void took off the order counts against its cap (KF6);
	// the gifts that follow change no amount
	if !in.cascade {
		if err := keyMoneyMove(ctx, tx, actor, o.BranchID, MoveVoid, q.Less, o.ID, voidID); err != nil {
			return nil, err
		}
	}
	return q, notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: riders})
}

// sortedKeys are m's keys in ascending order.
func sortedKeys(m map[int64]int) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// voidPolicy is how a void or a refund of a delivery or pickup order
// decides the promotion (docs/VOID_ITEM_DESIGN.md §6): the store's fault
// keeps it, scaled to the share of the dishes still bought (brian,
// 2026-11-24: a big void must not leave the rest almost free); the
// customer's works it out again on what is left,
// with the promotion hours of when they ordered, and may move to another
// promotion that now saves more (pick).
func voidPolicy(m *orderMoney, kind string, pick bool) promoPolicy {
	if kind == "store" {
		return promoPolicy{keep: true, prorate: true}
	}
	return promoPolicy{at: m.Created, current: true, pick: pick}
}

// refundPolicy is how a refund by dish (after the customer has the food, or
// the table has paid) decides the promotion: always the order's own, never
// another one. A promotion made or changed after the order must not move
// what an old order gives back (docs/PRICING_CHECK.md D7c). A table bill
// checks its promotion's hours at when the table was opened, and keeps its
// share of it when the store is at fault, as when a dish is voided; so does
// a service order (rule BK7).
func refundPolicy(m *orderMoney, service, kind string) promoPolicy {
	// a service order is a bill paid at the store, as a table's: its
	// promotion's hours are those of when it was booked for (K6)
	if service == "dine_in" || isService(service) {
		store := kind == "store"
		return promoPolicy{at: m.Opened, current: true, floor: store, prorate: store}
	}
	return voidPolicy(m, kind, false)
}

// repriceAfterVoid writes a delivery or pickup order's new amounts after its
// dishes changed (the voided line is already cancelled). Coupons stay but
// never take off more than the promotion left of the dishes.
func (a *App) repriceAfterVoid(ctx context.Context, tx pgx.Tx, b *Branch, o *lockedOrder, kind string) (Totals, error) {
	m, err := loadMoney(ctx, tx, o.ID)
	if err != nil {
		return Totals{}, err
	}
	p, switched, err := m.reprice(ctx, tx, b, nil, voidPolicy(m, kind, true))
	if err != nil {
		return Totals{}, err
	}
	if switched {
		if err := switchPromotion(ctx, tx, b.ID, p.Promo.ID, o.ID, m.Phone, p.Totals.PromotionDiscount); err != nil {
			if !isCode(err, "QUOTE_CHANGED") {
				return Totals{}, err
			}
			// The other promotion ran out meanwhile: the order's own, if it still applies.
			if p, _, err = m.reprice(ctx, tx, b, nil, voidPolicy(m, kind, false)); err != nil {
				return Totals{}, err
			}
		}
	}
	if p.Promo == nil && m.Promo != nil {
		// Nothing applies any more: the promotion's use is given back.
		if err := releasePromotion(ctx, tx, o.ID); err != nil {
			return Totals{}, err
		}
	}
	return p.Totals, saveMoney(ctx, tx, b, o.ID, p, false)
}

// ---- the kitchen ----

// VoidBranch resolves a void to its branch for permission checks.
func (a *App) VoidBranch(ctx context.Context, voidID int64) (int64, error) {
	var b int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id FROM order_voids WHERE id=$1`, voidID).Scan(&b)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return b, err
}

// AckVoid records that the kitchen saw a void of a dish it had started.
func (a *App) AckVoid(ctx context.Context, voidID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var orderID, branchID int64
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		err := tx.QueryRow(ctx, `UPDATE order_voids SET kitchen_ack_at = COALESCE(kitchen_ack_at, now()),
			kitchen_ack_by = COALESCE(kitchen_ack_by, $2) WHERE id=$1 RETURNING order_id, branch_id`, voidID, by).
			Scan(&orderID, &branchID)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}

// ---- loading ----

const voidCols = `v.id, v.order_id, v.item_id, COALESCE(b.seq, 1), v.name, v.qty, v.amount, v.reason, v.reason_kind,
	v.was_status, v.wasted, v.station_id, v.total_before, v.total_after,
	COALESCE((SELECT u.display_name FROM users u WHERE u.id = v.voided_by), ''),
	COALESCE((SELECT u.display_name FROM users u WHERE u.id = v.approved_by), ''),
	v.needs_ack, v.kitchen_ack_at, COALESCE((SELECT u.display_name FROM users u WHERE u.id = v.kitchen_ack_by), ''),
	v.created_at`

func scanVoid(row interface{ Scan(...any) error }, orderID *int64) (OrderVoid, error) {
	var v OrderVoid
	err := row.Scan(&v.ID, orderID, &v.ItemID, &v.BatchSeq, &v.Name, &v.Qty, &v.Amount, &v.Reason, &v.ReasonKind,
		&v.WasStatus, &v.Wasted, &v.StationID, &v.Before, &v.After, &v.By, &v.ApprovedBy, &v.NeedsAck, &v.AckAt,
		&v.AckBy, &v.At)
	return v, err
}

// loadVoids fills in each order's voids and refunds.
func loadVoids(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	rows, err := q.Query(ctx, `SELECT `+voidCols+` FROM order_voids v LEFT JOIN order_batches b ON b.id = v.batch_id
		WHERE v.order_id = ANY($1) ORDER BY v.id`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var orderID int64
		v, err := scanVoid(rows, &orderID)
		if err != nil {
			rows.Close()
			return err
		}
		byID[orderID].Voids = append(byID[orderID].Voids, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = q.Query(ctx, `SELECT r.id, r.order_id, r.lines, r.amount, r.method, r.reason, r.reason_kind,
		COALESCE((SELECT u.display_name FROM users u WHERE u.id = r.refunded_by), ''),
		COALESCE((SELECT u.display_name FROM users u WHERE u.id = r.approved_by), ''), r.created_at, r.to_credit, r.pay_type, r.pack_part
		FROM order_refunds r WHERE r.order_id = ANY($1) ORDER BY r.id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r OrderRefund
		var orderID int64
		var lines []byte
		if err := rows.Scan(&r.ID, &orderID, &lines, &r.Amount, &r.Method, &r.Reason, &r.ReasonKind, &r.By,
			&r.ApprovedBy, &r.At, &r.ToCredit, &r.PayType, &r.PackPart); err != nil {
			return err
		}
		r.Lines = []RefundLine{}
		_ = json.Unmarshal(lines, &r.Lines)
		byID[orderID].Refunds = append(byID[orderID].Refunds, r)
	}
	return rows.Err()
}

// orderVoidState fills in whether dishes can still be voided, or refunded.
func (o *Order) voidState() {
	lo := &lockedOrder{ServiceType: o.ServiceType, Kind: o.Kind, Acceptance: o.AcceptanceStatus, Fulfillment: o.FulfillmentStatus}
	o.VoidOpen = voidOpen(lo)
	var refunded int64
	for _, r := range o.Refunds {
		refunded += r.Amount
	}
	o.Refunded = refunded
	o.RefundOpen = o.AcceptanceStatus == "accepted" && refunded < o.Totals.Total &&
		(o.FulfillmentStatus == "delivered" || o.FulfillmentStatus == "picked_up" || o.FulfillmentStatus == "dined")
	if o.Kind == KindService {
		// a service order paid at the store (BK7): while a line is left, as a
		// line a session card paid for gives back a use, not money
		back := map[int64]int{}
		for _, r := range o.Refunds {
			for _, l := range r.Lines {
				back[l.ItemID] += l.Qty
			}
		}
		o.RefundOpen = false
		for _, it := range o.Items {
			if it.PrepStatus != "cancelled" && !it.Gift && it.Qty > back[it.ID] {
				o.RefundOpen = o.Service != nil && o.Service.Status == SvcDone
			}
		}
	}
}

// ---- refunds by dish ----

// RefundInput is what the refund sheet sends.
type RefundInput struct {
	Lines []struct {
		ItemID int64 `json:"item_id"`
		Qty    int   `json:"qty"`
	} `json:"lines"`
	// Amount is what was given back; nil takes the suggested amount. It may
	// be less than suggested, never more.
	Amount *int64 `json:"amount"`
	Method string `json:"method"`
	// PayType is how the money went back: cash (out of the drawer),
	// transfer, online or other. Empty works it out from Method.
	PayType    string `json:"pay_type"`
	Reason     string `json:"reason"`
	ReasonKind string `json:"reason_kind"`
	// Dry only works the amount out.
	Dry bool `json:"dry"`
	// ToCredit puts the part the customer paid in cash into their store
	// balance instead (docs/REFUND_BALANCE_DESIGN.md §6.3); Consent is how
	// they agreed: in_person, phone or chat. What was paid from the balance
	// always goes back to it.
	ToCredit bool   `json:"to_credit"`
	Consent  string `json:"consent"`
	// Verify is a code the customer was texted (§5.3), for an order the
	// staff entered: it names whose balance takes the refund.
	Verify *CreditVerify `json:"verify"`
	// Expect is the amount the caller saw (the open API, §6.6): another
	// amount now answers 409 QUOTE_CHANGED and refunds nothing.
	Expect *int64 `json:"expect"`
	// IdemKey (the Idempotency-Key header) makes a retried refund record nothing twice.
	IdemKey string `json:"-"`
}

// RefundQuote is the suggested amount of a refund.
type RefundQuote struct {
	Lines     []RefundLine `json:"lines"`
	Dishes    int64        `json:"dishes"`
	Suggested int64        `json:"suggested"`
	Left      int64        `json:"left"`
	// Received is what the order actually took in; Left is what of it is
	// not refunded yet.
	Received int64 `json:"received"`
	// The order's split (§6.1): what it paid from the store balance, and
	// whether the cash part may go into a balance without a texted code.
	CreditPaid int64 `json:"credit_paid"`
	CanCredit  bool  `json:"can_credit"`
	// CashPart and CreditPart split the suggested (or given) amount: the
	// credit part goes back to the balance it came from.
	CashPart   int64 `json:"cash_part"`
	CreditPart int64 `json:"credit_part"`
	// StoredPart is the part of CreditPart that goes back to stored value
	// (docs/STORED_VALUE_DESIGN.md §8.2).
	StoredPart int64 `json:"stored_part"`
	// PackPart is what session cards paid for the lines: it goes back to
	// the cards as uses, besides the money (BK6).
	PackPart int64 `json:"pack_part"`
	// SubsidyBack is what this refund takes back of what the platform's
	// coupons paid the merchant for the order: it leaves the merchant's
	// balance with the refund (BT1, W72).
	SubsidyBack int64 `json:"subsidy_back"`
	// Refund is the refund recorded (not on a dry run).
	RefundID int64 `json:"refund_id,omitempty"`
}

type refundRecord struct {
	RefundID int64 `json:"refund_id"`
}

// Refund records money given back by dish once the customer paid. The
// amount follows the void rules (§6): the dishes' share of what was paid,
// less any promotion the rest no longer earns when the customer is at fault.
func (a *App) Refund(ctx context.Context, orderID int64, in RefundInput, actor Actor) (*RefundQuote, *Order, error) {
	in.Method = strings.TrimSpace(in.Method)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.ReasonKind == "" {
		in.ReasonKind = "store"
	}
	if in.ReasonKind != "store" && in.ReasonKind != "customer" {
		return nil, nil, ErrValidation("reason_kind is store or customer")
	}
	if in.ToCredit {
		if in.Method == "" {
			in.Method = "店铺余额"
		}
		in.PayType = "store_credit"
		if in.Verify != nil {
			in.Consent = "sms"
		}
		if !in.Dry && in.Consent != "in_person" && in.Consent != "phone" && in.Consent != "chat" && in.Consent != "sms" {
			return nil, nil, Err(http.StatusUnprocessableEntity, "CREDIT_CONSENT", "say how the customer agreed to a store balance")
		}
	} else {
		in.Consent = ""
	}
	if !in.Dry && (in.Reason == "" || utf8.RuneCountInString(in.Reason) > 200 || in.Method == "" || utf8.RuneCountInString(in.Method) > 20) {
		return nil, nil, ErrValidation("reason and method are required")
	}
	if len(in.Lines) == 0 {
		return nil, nil, ErrValidation("pick at least one dish")
	}
	if in.PayType == "" {
		in.PayType = refundPayType(in.Method)
	}
	if in.PayType != "cash" && in.PayType != "transfer" && in.PayType != "online" && in.PayType != "other" &&
		in.PayType != "store_credit" {
		return nil, nil, ErrValidation("pay_type is cash, transfer, online or other")
	}
	// the customer's texted code is looked at before the refund begins, in
	// a transaction of its own (code_gate.go)
	if !in.Dry {
		if err := a.codeGate(ctx, in.Verify, codeFor{purpose: "refund", orderID: orderID}); err != nil {
			return nil, nil, err
		}
	}
	var out *RefundQuote
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("refund:%d", orderID)
		if !in.Dry {
			var rec refundRecord
			replayed, err := idemBegin(ctx, tx, scope, in.IdemKey, hashJSON(in), &rec)
			if err != nil {
				return err
			}
			if replayed {
				out = &RefundQuote{Lines: []RefundLine{}, RefundID: rec.RefundID}
				return nil
			}
		}
		// 退款存店铺余额 off: refunds go back the way they came or in cash;
		// the balances are spent and paid back as before (F20, GJ7)
		if in.ToCredit {
			if err := needFeature(ctx, tx, o.BranchID, "store_credit"); err != nil {
				return err
			}
		}
		var isPlatform, serviceDone, parcelLost bool
		if err := tx.QueryRow(ctx, `SELECT order_type = 'platform', kind = 'service' AND service_status = 'done',
			kind = 'parcel' AND payment_status = 'paid' AND EXISTS (SELECT 1 FROM parcel_claims c WHERE c.order_id = o.id
				AND c.kind = 'lost' AND c.status IN ('open', 'paid'))
			FROM orders o WHERE id=$1`, o.ID).Scan(&isPlatform, &serviceDone, &parcelLost); err != nil {
			return err
		}
		// a service order is refunded once it was paid (done); a paid
		// shipment lost on the way once it is claimed for (JY12)
		if o.Acceptance != "accepted" || (!serviceDone && !parcelLost &&
			o.Fulfillment != "delivered" && o.Fulfillment != "picked_up" && o.Fulfillment != "dined") {
			return Err(http.StatusConflict, "REFUND_NOT_YET", "refunds by dish are for orders the customer has received; void dishes before that")
		}
		if isPlatform {
			return ErrInvalidState("the platform refunds its customers; record what it took back instead")
		}
		b, err := readBranch(ctx, tx, o.BranchID)
		if err != nil {
			return err
		}
		// What each line still has that was not refunded.
		refunded := map[int64]int{}
		var paidBack, cashBack, prinBack, bonusBack int64
		rows, err := tx.Query(ctx, `SELECT lines, amount, cash_part, principal_part, bonus_part FROM order_refunds WHERE order_id=$1`, o.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var raw []byte
			var amt, cashPart, prinPart, bonusPart int64
			if err := rows.Scan(&raw, &amt, &cashPart, &prinPart, &bonusPart); err != nil {
				rows.Close()
				return err
			}
			cashBack += cashPart
			prinBack += prinPart
			bonusBack += bonusPart
			var ls []RefundLine
			_ = json.Unmarshal(raw, &ls)
			for _, l := range ls {
				refunded[l.ItemID] += l.Qty
			}
			paidBack += amt
		}
		rows.Close()
		q := &RefundQuote{Lines: []RefundLine{}}
		less := map[int64]int64{}
		seen := map[int64]bool{}
		for _, l := range in.Lines {
			if l.Qty <= 0 || seen[l.ItemID] {
				return ErrValidation("each dish once, with a quantity")
			}
			seen[l.ItemID] = true
			var name string
			var qty int
			var unit int64
			var gift bool
			err := tx.QueryRow(ctx, `SELECT name, qty, unit_price, is_gift FROM order_items WHERE id=$1 AND order_id=$2
				AND prep_status <> 'cancelled'`, l.ItemID, o.ID).Scan(&name, &qty, &unit, &gift)
			if isNoRows(err) {
				return ErrValidation("a dish is not on this order")
			} else if err != nil {
				return err
			}
			if gift {
				// nothing was paid for it
				return Err(http.StatusUnprocessableEntity, "GIFT_NO_REFUND", "a gift was free; there is nothing to refund for it")
			}
			if l.Qty > qty-refunded[l.ItemID] {
				return ErrValidation("more portions than are left to refund")
			}
			q.Lines = append(q.Lines, RefundLine{ItemID: l.ItemID, Name: name, Qty: l.Qty, Amount: unit * int64(l.Qty)})
			q.Dishes += unit * int64(l.Qty)
			less[l.ItemID] += unit * int64(l.Qty)
		}
		// Price the order as if these dishes had been voided, with everything
		// the order had: its promotion (kept when the store is at fault), its
		// coupons, the percentage off and the round-off given at checkout
		// (docs/PRICING_REVIEW.md, problems 1 and 2). No other promotion is
		// taken for a refund.
		m, err := loadMoney(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		pol := refundPolicy(m, o.ServiceType, in.ReasonKind)
		// The dishes refunded before are gone as well: a refund is the
		// difference between the order without them and the order without
		// them and these, so that refunding dish by dish gives back what
		// refunding them together does (docs/PRICING_CHECK.md D7a, samples
		// S12 and S13). Until 2026-11 each refund was priced against the
		// whole order, and a second one took a promotion's change again.
		before := o.Total
		gone := map[int64]int64{}
		for _, l := range m.Lines {
			if n := refunded[l.ID]; n > 0 {
				gone[l.ID] = l.Unit * int64(n)
			}
		}
		if len(gone) > 0 {
			pb, _, err := m.reprice(ctx, tx, b, m.without(gone), pol)
			if err != nil {
				return err
			}
			before = m.refundTotal(pb.Totals.Total)
			for id, amt := range less {
				gone[id] += amt
			}
		} else {
			gone = less
		}
		p, _, err := m.reprice(ctx, tx, b, m.without(gone), pol)
		if err != nil {
			return err
		}
		after := p.Totals
		after.Total = m.refundTotal(after.Total)
		// Only what was received can be given back (brian, 2026-11-28;
		// sample S14): a delivery the rider collected less for is refunded
		// up to what the rider collected and a store balance paid.
		q.Received, err = orderReceived(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		q.Left = max(0, q.Received-paidBack)
		// What a session card paid for these lines goes back to the card as
		// whole uses (BK6), apart from the money: the money suggested is the
		// rest of what the lines come to (docs/BOOKING_DESIGN.md §11).
		lineIDs := make([]int64, 0, len(q.Lines))
		for _, l := range q.Lines {
			lineIDs = append(lineIDs, l.ItemID)
		}
		if q.PackPart, err = packValueOf(ctx, tx, o.ID, lineIDs); err != nil {
			return err
		}
		q.Suggested = max(0, min(before-after.Total-q.PackPart, q.Left))
		// The last dish refunded gives back everything left of what was paid:
		// the packaging fee, its tax, the delivery fee and any cent the
		// dishes' shares left over (brian, 2026-11-27; sample S11). A dish's
		// share never holds the fees, so without this an order with no
		// promotion kept them once every dish was refunded. The staff can
		// still give back less.
		last, err := refundEmptiesOrder(ctx, tx, o.ID, refunded, in.Lines)
		if err != nil {
			return err
		}
		if last {
			q.Suggested = max(0, q.Left)
		}
		// what the platform's coupons still take off the order priced
		// without these dishes stays the merchant's; the rest goes back (BT1)
		subsidy, err := orderSubsidyNow(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		subsidyNow := pricing.SubsidyKept(subsidy, p.Result.Totals, last)
		q.SubsidyBack = subsidy - subsidyNow
		out = q
		oc, err := readOrderCredit(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		q.CreditPaid = oc.CreditPaid
		// what a friend paid is theirs to have back, never of the one who
		// placed the order (docs/PAY_FOR_ME_DESIGN.md DF12)
		payer, err := orderPayer(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		// Only an order the customer placed themselves names whose balance
		// it is; one the staff entered needs the customer's texted code.
		q.CanCredit = oc.CreditCustomer != 0 || payer != 0 || ((oc.Type == TypeMall || oc.Type == TypeWeb) && oc.CustomerID != 0)
		amount := q.Suggested
		if in.Amount != nil && *in.Amount > 0 && *in.Amount <= q.Suggested {
			amount = *in.Amount
		}
		q.CashPart = refundSplit(q.Received, oc.CreditPaid, paidBack, cashBack, amount)
		q.CreditPart = amount - q.CashPart
		split := func(amount, cashPart int64) storedParts {
			return storedRefundSplit(q.Received, oc, paidBack, cashBack, prinBack, bonusBack, amount, amount-cashPart)
		}
		dry := split(amount, q.CashPart)
		q.StoredPart = dry.Principal + dry.Bonus
		if in.Dry {
			return nil
		}
		if in.Amount != nil {
			amount = *in.Amount
		}
		if q.Left <= 0 && q.PackPart == 0 {
			return Err(http.StatusConflict, "REFUND_NOT_PAID", "nothing was received for this order that is not refunded yet")
		}
		if amount < 0 || (amount == 0 && q.PackPart == 0) || amount > q.Suggested {
			return ErrValidation("the amount must be more than 0 and at most the suggested amount")
		}
		if in.Expect != nil && *in.Expect != amount {
			return ErrD(http.StatusConflict, "QUOTE_CHANGED", "the refund comes to another amount now",
				map[string]any{"expected": *in.Expect, "amount": amount, "suggested": q.Suggested})
		}
		cashPart := refundSplit(q.Received, oc.CreditPaid, paidBack, cashBack, amount)
		creditPart := amount - cashPart
		parts := split(amount, cashPart)
		toCredit := creditPart
		if in.ToCredit {
			toCredit = amount
		}
		// whose balance: the one the order was paid from, or the friend who
		// paid it, or the customer who placed it, or the one whose texted code
		// the staff entered
		creditCustomer := oc.CreditCustomer
		if toCredit > 0 && creditCustomer == 0 {
			switch {
			case payer != 0:
				creditCustomer = payer
			case in.Verify != nil:
				if creditCustomer, err = a.useCreditVerify(ctx, tx, o.ID, "refund", *in.Verify); err != nil {
					return err
				}
			case q.CanCredit:
				creditCustomer = oc.CustomerID
			default:
				return Err(http.StatusConflict, "CREDIT_NO_CUSTOMER",
					"this order has no customer account: text the customer a code first")
			}
		}
		if in.ToCredit && cashPart > 0 {
			if err := creditRefundLimits(ctx, tx, o.BranchID, cashPart, actor); err != nil {
				return err
			}
		}
		var by, approvedBy *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if actor.ApprovedBy != 0 {
			approvedBy = &actor.ApprovedBy
		}
		var asID *int64
		if err := tx.QueryRow(ctx, `SELECT id FROM order_aftersales WHERE order_id=$1`, o.ID).Scan(&asID); err != nil && !isNoRows(err) {
			return err
		}
		lines, _ := json.Marshal(q.Lines)
		var refundID int64
		if err := tx.QueryRow(ctx, `INSERT INTO order_refunds (order_id, branch_id, lines, amount, method, reason, reason_kind,
			refunded_by, approved_by, aftersale_id, pay_type, cash_part, to_credit, consent, principal_part, bonus_part, pack_part)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`, o.ID, o.BranchID, lines,
			amount, in.Method, in.Reason, in.ReasonKind, by, approvedBy, asID, in.PayType, cashPart, toCredit, in.Consent,
			parts.Principal, parts.Bonus, q.PackPart).
			Scan(&refundID); err != nil {
			return err
		}
		q.RefundID, q.CashPart, q.CreditPart, q.StoredPart = refundID, cashPart, creditPart, parts.Principal+parts.Bonus
		// the cards' uses go back first: their accounts are locked before
		// the store's balance accounts (service_packs.go)
		if q.PackPart > 0 {
			back, err := returnPackUses(ctx, tx, o.ID, refundID, lineIDs, actor)
			if err != nil {
				return err
			}
			if back != q.PackPart {
				return fmt.Errorf("refund %d: cards took back %d of %d", refundID, back, q.PackPart)
			}
		}
		// what came from stored value goes back to it, principal and bonus
		// apart; the rest of what goes to a balance, to the refund balance.
		// The refund balance first: the store's accounts are locked in the
		// order store_sales, store_refund, store_stored_sales everywhere.
		if rest := toCredit - parts.Principal - parts.Bonus; rest > 0 {
			share := creditPart - parts.Principal - parts.Bonus
			if err := creditRefund(ctx, tx, o.ID, refundID, creditCustomer, rest, share, actor); err != nil {
				return err
			}
		}
		if parts.Principal+parts.Bonus > 0 {
			if err := storedRefund(ctx, tx, o.ID, refundID, creditCustomer, parts, actor); err != nil {
				return err
			}
		}
		// a key's refund counts against its cap for the day (KF6); over
		// it, nothing of this refund stays
		if err := keyMoneyMove(ctx, tx, actor, o.BranchID, MoveRefund, amount, o.ID, refundID); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, in.IdemKey, refundRecord{RefundID: refundID}); err != nil {
			return err
		}
		if asID != nil {
			// The customer's after-sales request is answered by the refund.
			var names []string
			for _, l := range q.Lines {
				names = append(names, fmt.Sprintf("%s ×%d", l.Name, l.Qty))
			}
			// the amount in the currency's units, not its hundredths
			// (review 5b80f72 B02-1: "PHP 12050" for 120.50)
			reply := fmt.Sprintf("%s %s %d.%02d (%s)", strings.Join(names, ", "), b.Currency, amount/100, amount%100, in.Method)
			if _, err := tx.Exec(ctx, `UPDATE order_aftersales SET status='resolved', handled_by=$2, handled_at=now(),
				reply = CASE WHEN reply = '' THEN left($3, 500) ELSE reply END WHERE id=$1 AND status='open'`,
				*asID, by, reply); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.refunded", map[string]any{"amount": amount,
			"method": in.Method, "reason": in.Reason, "lines": q.Lines}); err != nil {
			return err
		}
		if o.ServiceType != "dine_in" {
			if err := a.notifyCustomer(ctx, tx, o.ID, "refunded"); err != nil {
				return err
			}
		}
		// what the platform's coupons paid for the dishes given back leaves
		// the merchant's balance (W72): before the fee book, as everywhere
		if err := returnOrderSubsidy(ctx, tx, o.ID, refundID, subsidyNow, actor); err != nil {
			return err
		}
		// the platform's fee follows what is left of the order (FW7), last
		if err := refundOrderFee(ctx, tx, o.ID, refundID, m.refundFeeBase(p.Result.Totals, last), actor); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
	if err != nil {
		return nil, nil, err
	}
	if in.Dry {
		return out, nil, nil
	}
	o, err := loadOrder(ctx, a.DB, orderID)
	return out, o, err
}

// ---- the void log ----

// VoidLogRow is one void or refund on the void log page.
type VoidLogRow struct {
	Kind       string     `json:"kind"` // void or refund
	ID         int64      `json:"id"`
	OrderID    int64      `json:"order_id"`
	PublicNo   string     `json:"public_no"`
	Service    string     `json:"service_type"`
	TableName  string     `json:"table_name"`
	Name       string     `json:"name"`
	Qty        int        `json:"qty"`
	Amount     int64      `json:"amount"`
	Reason     string     `json:"reason"`
	ReasonKind string     `json:"reason_kind"`
	WasStatus  string     `json:"was_status"`
	Wasted     bool       `json:"wasted"`
	Method     string     `json:"method,omitempty"`
	By         string     `json:"by"`
	ApprovedBy string     `json:"approved_by"`
	AckAt      *time.Time `json:"ack_at"`
	AckBy      string     `json:"ack_by"`
	At         time.Time  `json:"at"`
}

// VoidSum is one line of a breakdown.
type VoidSum struct {
	Key    string `json:"key"`
	Count  int    `json:"count"`
	Qty    int    `json:"qty"`
	Amount int64  `json:"amount"`
	// Approved counts the voids a manager approved (by staff only).
	Approved int `json:"approved"`
}

// VoidLog is a day of voids and refunds in one store.
type VoidLog struct {
	Date         string       `json:"date"`
	Currency     string       `json:"currency"`
	Timezone     string       `json:"timezone"`
	Voids        int          `json:"voids"`
	VoidQty      int          `json:"void_qty"`
	VoidAmount   int64        `json:"void_amount"`
	WastedAmount int64        `json:"wasted_amount"`
	RefundAmount int64        `json:"refund_amount"`
	RefundOrders int          `json:"refund_orders"`
	ByReason     []VoidSum    `json:"by_reason"`
	ByStaff      []VoidSum    `json:"by_staff"`
	ByDish       []VoidSum    `json:"by_dish"`
	Rows         []VoidLogRow `json:"rows"`
}

// VoidLog lists a day's voids and refunds (the store's own day), newest first.
func (a *App) VoidLog(ctx context.Context, branchID int64, date string) (*VoidLog, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	loc := b.location()
	day := time.Now().In(loc)
	if date != "" {
		d, err := time.ParseInLocation("2006-01-02", date, loc)
		if err != nil {
			return nil, ErrValidation("date is YYYY-MM-DD")
		}
		day = d
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	out := &VoidLog{Date: start.Format("2006-01-02"), Currency: b.Currency, Timezone: loc.String(),
		ByReason: []VoidSum{}, ByStaff: []VoidSum{}, ByDish: []VoidSum{}, Rows: []VoidLogRow{}}
	rows, err := a.DB.Query(ctx, `SELECT `+voidCols+`, o.public_no, o.service_type, o.table_name
		FROM order_voids v LEFT JOIN order_batches b ON b.id = v.batch_id JOIN orders o ON o.id = v.order_id
		WHERE v.branch_id=$1 AND v.created_at >= $2 AND v.created_at < $3 ORDER BY v.created_at DESC`, branchID, start, end)
	if err != nil {
		return nil, err
	}
	sums := map[string]map[string]*VoidSum{"reason": {}, "staff": {}, "dish": {}}
	add := func(group, key string, qty int, amount int64, approved bool) {
		s := sums[group][key]
		if s == nil {
			s = &VoidSum{Key: key}
			sums[group][key] = s
		}
		s.Count++
		s.Qty += qty
		s.Amount += amount
		if approved {
			s.Approved++
		}
	}
	for rows.Next() {
		var orderID int64
		var r VoidLogRow
		v, err := scanVoidWith(rows, &orderID, &r)
		if err != nil {
			rows.Close()
			return nil, err
		}
		r.Kind, r.ID, r.OrderID, r.Name, r.Qty, r.Amount = "void", v.ID, orderID, v.Name, v.Qty, v.Amount
		r.Reason, r.ReasonKind, r.WasStatus, r.Wasted = v.Reason, v.ReasonKind, v.WasStatus, v.Wasted
		r.By, r.ApprovedBy, r.AckAt, r.AckBy, r.At = v.By, v.ApprovedBy, v.AckAt, v.AckBy, v.At
		out.Rows = append(out.Rows, r)
		out.Voids++
		out.VoidQty += v.Qty
		out.VoidAmount += v.Amount
		if v.Wasted {
			out.WastedAmount += v.Amount
		}
		add("reason", v.Reason, v.Qty, v.Amount, false)
		add("staff", v.By, v.Qty, v.Amount, v.ApprovedBy != "")
		add("dish", v.Name, v.Qty, v.Amount, false)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rr, err := a.DB.Query(ctx, `SELECT r.id, r.order_id, o.public_no, o.service_type, o.table_name, r.lines, r.amount,
		r.method, r.reason, r.reason_kind, COALESCE((SELECT u.display_name FROM users u WHERE u.id = r.refunded_by), ''),
		COALESCE((SELECT u.display_name FROM users u WHERE u.id = r.approved_by), ''), r.created_at
		FROM order_refunds r JOIN orders o ON o.id = r.order_id
		WHERE r.branch_id=$1 AND r.created_at >= $2 AND r.created_at < $3 ORDER BY r.created_at DESC`, branchID, start, end)
	if err != nil {
		return nil, err
	}
	defer rr.Close()
	orders := map[int64]bool{}
	for rr.Next() {
		var r VoidLogRow
		var raw []byte
		if err := rr.Scan(&r.ID, &r.OrderID, &r.PublicNo, &r.Service, &r.TableName, &raw, &r.Amount, &r.Method, &r.Reason,
			&r.ReasonKind, &r.By, &r.ApprovedBy, &r.At); err != nil {
			return nil, err
		}
		var ls []RefundLine
		_ = json.Unmarshal(raw, &ls)
		var names []string
		for _, l := range ls {
			names = append(names, fmt.Sprintf("%s ×%d", l.Name, l.Qty))
			r.Qty += l.Qty
		}
		r.Kind, r.Name = "refund", strings.Join(names, "、")
		out.Rows = append(out.Rows, r)
		out.RefundAmount += r.Amount
		orders[r.OrderID] = true
	}
	if err := rr.Err(); err != nil {
		return nil, err
	}
	out.RefundOrders = len(orders)
	for _, g := range []struct {
		key string
		to  *[]VoidSum
	}{{"reason", &out.ByReason}, {"staff", &out.ByStaff}, {"dish", &out.ByDish}} {
		for _, s := range sums[g.key] {
			*g.to = append(*g.to, *s)
		}
		sortSums(*g.to)
	}
	sortRows(out.Rows)
	return out, nil
}

func scanVoidWith(row interface{ Scan(...any) error }, orderID *int64, r *VoidLogRow) (OrderVoid, error) {
	var v OrderVoid
	err := row.Scan(&v.ID, orderID, &v.ItemID, &v.BatchSeq, &v.Name, &v.Qty, &v.Amount, &v.Reason, &v.ReasonKind,
		&v.WasStatus, &v.Wasted, &v.StationID, &v.Before, &v.After, &v.By, &v.ApprovedBy, &v.NeedsAck, &v.AckAt,
		&v.AckBy, &v.At, &r.PublicNo, &r.Service, &r.TableName)
	return v, err
}

func sortSums(s []VoidSum) {
	sort.Slice(s, func(i, j int) bool {
		if s[i].Amount != s[j].Amount {
			return s[i].Amount > s[j].Amount
		}
		return s[i].Key < s[j].Key
	})
}

func sortRows(r []VoidLogRow) {
	sort.SliceStable(r, func(i, j int) bool { return r[i].At.After(r[j].At) })
}

// ItemDineIn says whether a line is on a table bill.
func (a *App) ItemDineIn(ctx context.Context, itemID int64) (bool, error) {
	var dine bool
	err := a.DB.QueryRow(ctx, `SELECT o.service_type = 'dine_in' FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE i.id=$1`, itemID).Scan(&dine)
	if isNoRows(err) {
		return false, ErrNotFound
	}
	return dine, err
}

// cashWords are "cash" as the refund sheet offers it in each language.
var cashWords = map[string]bool{"现金": true, "現金": true, "cash": true, "efectivo": true, "espèces": true,
	"наличные": true, "tiền mặt": true, "เงินสด": true, "نقدًا": true, "ငွေသား": true, "សាច់ប្រាក់": true}

// refundPayType works out how a refund went back from its method's name.
func refundPayType(method string) string {
	if cashWords[strings.ToLower(strings.TrimSpace(method))] {
		return "cash"
	}
	return "other"
}

// receivedSQL is the money order o actually took in: all of it once it is
// paid, less what the store decided not to collect; before that what a
// store balance paid, what was paid in advance and what the rider collected
// at the door, never more than the order's amount. What session cards paid
// is not money and is left out (it goes back to the cards as uses, BK6).
const receivedSQL = `(CASE WHEN o.payment_status = 'paid' THEN o.total - o.short_waived - o.pack_paid
	ELSE LEAST(o.total - o.pack_paid, o.credit_paid + COALESCE(o.amount_received, 0) + COALESCE((SELECT c.amount_collected
		FROM cash_collections c WHERE c.order_id = o.id), 0)) END)`

// orderReceived is the money an order actually took in: all of it once it
// is paid, and before that what a store balance paid and what the rider
// collected at the door, never more than the order's amount.
func orderReceived(ctx context.Context, q Querier, orderID int64) (int64, error) {
	var got int64
	err := q.QueryRow(ctx, `SELECT `+receivedSQL+` FROM orders o WHERE o.id=$1`, orderID).Scan(&got)
	return got, err
}

// refundEmptiesOrder says whether a refund of these lines leaves no portion
// of any dish on the order unrefunded. Gifts were free and are never
// refunded: an order whose bought dishes are all refunded is empty.
func refundEmptiesOrder(ctx context.Context, tx pgx.Tx, orderID int64, refunded map[int64]int, lines []struct {
	ItemID int64 `json:"item_id"`
	Qty    int   `json:"qty"`
}) (bool, error) {
	now := map[int64]int{}
	for _, l := range lines {
		now[l.ItemID] += l.Qty
	}
	rows, err := tx.Query(ctx, `SELECT id, qty FROM order_items WHERE order_id=$1 AND prep_status <> 'cancelled' AND NOT is_gift`, orderID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var qty int
		if err := rows.Scan(&id, &qty); err != nil {
			return false, err
		}
		if qty-refunded[id]-now[id] > 0 {
			return false, nil
		}
	}
	return true, rows.Err()
}
