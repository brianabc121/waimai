package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Adding dishes to a delivery or pickup order before it leaves the store
// (docs/ADD_ON_ORDER_DESIGN.md). An add-on is one more batch of the same
// order, like a dine-in round: what was sent to the kitchen stays as it is.
// Staff add-ons take effect at once; the customer's own wait for the store.

// AddonCustomerLimit is how many add-ons a customer may make on one order.
const AddonCustomerLimit = 3

// OrderBatch is one batch of an order as the order pages show it: the
// original order is batch 1, each add-on (or dine-in round) one more.
type OrderBatch struct {
	Seq       int        `json:"seq"`
	Source    string     `json:"source"`
	Status    string     `json:"status"`
	At        time.Time  `json:"at"`
	By        string     `json:"by,omitempty"`
	RoundTags []string   `json:"round_tags"`
	Before    *int64     `json:"total_before"`
	After     *int64     `json:"total_after"`
	Reason    string     `json:"reject_reason,omitempty"`
	ExpiresAt *time.Time `json:"expires_at"`
	// Lines are the dishes of an add-on still waiting for the store (the
	// others are in the order's items).
	Lines []QuoteLine `json:"lines,omitempty"`
}

// AddonState says whether the order can still take dishes and why not.
type AddonState struct {
	Open bool `json:"open"`
	// Why is the reason it is closed: handed_off, closed, dine_in,
	// run_closed (the 商家拼单 it is of took its last order), run_paid (of a
	// 商家拼单 paid first, it is paid or its transfer is being looked at),
	// awaiting_payer, paid_by_friend (docs/PAY_FOR_ME_DESIGN.md DF3, DF10).
	Why string `json:"why,omitempty"`
	// Repack is true when the order is packed: adding means packing again.
	Repack bool `json:"repack"`
	// CustomerLeft is how many more add-ons the customer may make; none on
	// their own page with 客户端下单 off.
	CustomerLeft int `json:"customer_left"`
	// Pending is an add-on of the customer's waiting for the store.
	Pending bool `json:"pending"`
	// ConfirmMinutes is how long the store has to answer the customer's add-on.
	ConfirmMinutes int `json:"confirm_minutes"`
}

var errAddonClosed = Err(http.StatusConflict, "ADDON_CLOSED",
	"the order has left the store; dishes can no longer be added to it")

// addonOpen checks the cut-off: a delivery until the rider takes it, a pickup
// until the customer collects it, and never after the order was closed.
func addonOpen(o *lockedOrder) (bool, string) {
	switch {
	case o.ServiceType == "dine_in":
		return false, "dine_in"
	case isService(o.ServiceType):
		// a service order takes more at the store (docs/ORDER_KIND_DESIGN.md §6)
		return false, "service"
	case o.Kind == KindParcel:
		// a parcel order is what was packed (docs/PARCEL_DESIGN.md §4.7)
		return false, "parcel"
	case o.Acceptance != "pending" && o.Acceptance != "accepted":
		return false, "closed"
	case o.ServiceType == "delivery" && o.Fulfillment != "none" && o.Fulfillment != "awaiting_handoff":
		return false, "handed_off"
	case o.ServiceType == "pickup" && o.Fulfillment != "none" && o.Fulfillment != "awaiting_pickup":
		return false, "handed_off"
	}
	return true, ""
}

func addonState(ctx context.Context, q Querier, o *lockedOrder) (*AddonState, error) {
	open, why := addonOpen(o)
	// an order of a 商家拼单 takes more only before its deadline (SJ22, SJ24)
	if open {
		if run, runOpen, err := runOfOrder(ctx, q, o.ID); err != nil {
			return nil, err
		} else if run != 0 && !runOpen {
			open, why = false, "run_closed"
		} else if run != 0 {
			r, err := loadRun(ctx, q, run, false)
			if err != nil {
				return nil, err
			}
			if err := runPaidTakesNoMore(ctx, q, r, o.ID); err == errRunPaid {
				open, why = false, "run_paid"
			} else if err != nil {
				return nil, err // a fault of ours is not "it is paid" (review d70f746 B01…-9)
			}
		}
	}
	// nothing is added to an order a friend pays first or paid (DF3, DF10)
	if open {
		var paid, waits bool
		if err := q.QueryRow(ctx, `SELECT payer_customer_id IS NOT NULL, awaiting_payer FROM orders WHERE id=$1`, o.ID).Scan(&paid, &waits); err != nil {
			return nil, err
		}
		if paid || waits {
			open, why = false, payAddonWhy(paid)
		}
	}
	st := &AddonState{Open: open, Why: why, Repack: o.Packing == "packed"}
	var used int
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('pending','accepted')),
		count(*) FILTER (WHERE status='pending') > 0 FROM order_batches WHERE order_id=$1 AND source='customer'`, o.ID).
		Scan(&used, &st.Pending); err != nil {
		return nil, err
	}
	st.CustomerLeft = max(0, AddonCustomerLimit-used)
	return st, nil
}

// ---- pricing ----

// addonPrice is the order's amounts with an add-on.
type addonPrice struct {
	*priced
	// switched says the promotion is another one than the order had.
	switched bool
}

// addonPolicy is how an add-on decides the promotion
// (docs/ADD_ON_ORDER_DESIGN.md §5): the order's own is worked out again on
// the new amount but never takes off less than it did, and another live one
// is taken when it saves more. Coupons stay; the delivery and packaging
// fees stay; a percentage off at checkout carries over, a round-off does not.
func addonPolicy(now time.Time, pick bool) promoPolicy {
	return promoPolicy{at: now, current: true, floor: true, pick: pick}
}

// priceWithAddon is the order's amounts with the add-on's lines extra.
func priceWithAddon(ctx context.Context, q Querier, b *Branch, m *orderMoney, extra []QuoteLine, now time.Time) (*addonPrice, error) {
	p, switched, err := m.reprice(ctx, q, b, m.withExtra(extra), addonPolicy(now, true))
	if err != nil {
		return nil, err
	}
	return &addonPrice{priced: p, switched: switched}, nil
}

// AddonQuote is what an add-on would cost, before it is placed.
type AddonQuote struct {
	Currency string      `json:"currency"`
	Lines    []QuoteLine `json:"lines"`
	// Subtotal is the dishes of this add-on.
	Subtotal int64 `json:"subtotal"`
	// Before and After are the whole order's amounts.
	Before Totals `json:"before"`
	After  Totals `json:"after"`
	// Extra is what the customer pays more.
	Extra int64 `json:"extra"`
	// PromoUp is set when the promotion takes off more than before.
	PromoUp bool        `json:"promo_up"`
	State   *AddonState `json:"state"`
	// StoreCredit is what the signed-in customer who placed the order
	// holds in their store balance (StoreCreditBonus of it bonus; CreditChain
	// the chain whose stores all take it), and Credit what of Extra it would
	// pay (docs/BALANCE_FIRST_DESIGN.md §4.3, Q6); 0 for anyone else.
	StoreCredit      int64        `json:"store_credit"`
	StoreCreditBonus int64        `json:"store_credit_bonus"`
	Credit           int64        `json:"credit"`
	CreditChain      *ChainWallet `json:"credit_chain,omitempty"`
}

// AddonInput is the dishes to add. Staff lines may repeat an option.
type AddonInput struct {
	Items     []QuoteLineInput `json:"items"`
	RoundTags []string         `json:"round_tags"`
	// ExpectedTotal is the order total the client showed; a different one
	// means prices moved and the add-on is refused (QUOTE_CHANGED).
	ExpectedTotal *int64 `json:"expected_total"`
	Lang          string `json:"lang"`
	// UseCredit pays what the add-on puts on the order from the store
	// balance of the customer who placed it, signed in (Customer, set by the
	// server); CreditExpected is the amount they saw (CREDIT_CHANGED when it
	// is no longer; docs/BALANCE_FIRST_DESIGN.md §4.3).
	UseCredit      bool   `json:"use_credit"`
	CreditExpected *int64 `json:"credit_expected"`
	Customer       int64  `json:"-"`
}

// StaffAddonInput is AddonInput as the order desk sends it.
type StaffAddonInput struct {
	Items         []StaffLine `json:"items"`
	RoundTags     []string    `json:"round_tags"`
	ExpectedTotal *int64      `json:"expected_total"`
	// ForceStock sells what sold out by its stock anyway (仍然卖); the
	// caller checked the permission.
	ForceStock bool `json:"force_stock"`
}

func (in StaffAddonInput) addon() AddonInput {
	out := AddonInput{RoundTags: in.RoundTags, ExpectedTotal: in.ExpectedTotal}
	for _, l := range in.Items {
		out.Items = append(out.Items, QuoteLineInput{ItemID: l.ItemID, Qty: l.Qty, OptionIDs: l.OptionIDs,
			Note: strings.TrimSpace(l.Note), NoteTagIDs: l.NoteTagIDs, repeat: true, force: in.ForceStock})
	}
	return out
}

func readBranch(ctx context.Context, q Querier, id int64) (*Branch, error) {
	return scanBranch(q.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, id))
}

// quoteAddon prices an add-on against the live menu, inside or outside a
// transaction. The order must still be open for dishes.
func quoteAddon(ctx context.Context, q Querier, b *Branch, o *lockedOrder, in AddonInput, customer bool) (*AddonQuote, error) {
	if open, why := addonOpen(o); !open {
		if why == "dine_in" {
			return nil, ErrInvalidState("add dishes to a table from the dine-in desk")
		}
		return nil, errAddonClosed
	}
	if len(in.Items) == 0 {
		return nil, ErrValidation("add at least one dish")
	}
	// a platform order's dishes are at that platform's prices, with the
	// markup the order was placed with (docs/ORDER_TYPES_DESIGN.md §9.3)
	pp, err := orderPlatformPricer(ctx, q, o.ID)
	if err != nil {
		return nil, err
	}
	service := o.ServiceType
	// a pushed platform order is the platform's: its lines are at the
	// platform's own prices (docs/OPEN_API_DESIGN.md KF1, §7.7), changed only
	// by cancelling and pushing it again
	if pp != nil {
		var pushed bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_pushes WHERE order_id=$1 AND NOT typed_first)`, o.ID).Scan(&pushed); err != nil {
			return nil, err
		}
		if pushed {
			return nil, ErrInvalidState("a pushed platform order is changed on the platform")
		}
	}
	if pp != nil && !customer {
		var pickup string
		if err := q.QueryRow(ctx, `SELECT platform_pickup FROM orders WHERE id=$1`, o.ID).Scan(&pickup); err != nil {
			return nil, err
		}
		if pickup == "rider" {
			service = "delivery"
		}
	} else if pp != nil {
		return nil, ErrInvalidState("a platform order is changed on the platform")
	}
	// dishes are added at the order's brand's names and prices
	brand, err := brandOfOrder(ctx, q, o.ID)
	if err != nil {
		return nil, err
	}
	lines, sub, err := priceLinesOn(ctx, q, b.ID, brand, service, in.Items, pp)
	if err != nil {
		return nil, err
	}
	// a platform order was already sold on the platform; the store's limits
	// are for its own orders
	if pp == nil {
		if err := checkOrderLimits(ctx, q, b, o.ID, service, lines); err != nil {
			return nil, err
		}
	}
	for i := range lines {
		lines[i].Basket = 1
	}
	if customer {
		if err := localizeLines(ctx, q, b, in.Lang, lines); err != nil {
			return nil, err
		}
	}
	// what the added lines come with for free (gifts.go); a platform order's
	// offers are the platform's
	if pp == nil {
		lang := ""
		if customer {
			lang = in.Lang
		}
		if lines, err = withGifts(ctx, q, b, brand.ID, brand, service, lang, lines); err != nil {
			return nil, err
		}
	}
	m, err := loadMoney(ctx, q, o.ID)
	if err != nil {
		return nil, err
	}
	before, err := priceWithAddon(ctx, q, b, m, nil, time.Now())
	if err != nil {
		return nil, err
	}
	// "Before" is what the order says now, not a fresh pricing of it.
	before.Totals.Total = m.Total
	after, err := priceWithAddon(ctx, q, b, m, lines, time.Now())
	if err != nil {
		return nil, err
	}
	st, err := addonState(ctx, q, o)
	if err != nil {
		return nil, err
	}
	switch st.Why { // a friend pays the order as it is (DF3, DF10)
	case payAddonWhy(true):
		return nil, errPaidByFriend
	case payAddonWhy(false):
		return nil, errPayAskWaits
	}
	return &AddonQuote{Currency: b.Currency, Lines: lines, Subtotal: sub, Before: before.Totals, After: after.Totals,
		Extra: after.Totals.Total - m.Total, PromoUp: after.Totals.PromotionDiscount > m.PromoAmount, State: st}, nil
}

// ---- applying an add-on ----

// applyAddon writes the dishes into the order as batch seq (already inserted
// as batchID), reprices the order and tells the kitchen, the packer and the
// rider. The order is locked by the caller.
func (a *App) applyAddon(ctx context.Context, tx pgx.Tx, b *Branch, o *lockedOrder, batchID int64, lines []QuoteLine, actor Actor) (Totals, error) {
	if err := moneyEvent(ctx, tx, "addon", batchID, actor); err != nil {
		return Totals{}, err
	}
	accepted := o.Acceptance == "accepted"
	var sub int64
	lineIDs := []int64{}
	for _, l := range lines {
		sub += l.LineTotal
		opts, _ := json.Marshal(l.Options)
		status := "pending"
		if accepted && !l.NeedsPrep {
			status = "ready"
		}
		var lineID int64
		if err := tx.QueryRow(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name, name_en,
			unit_price, qty, line_total, options, note, needs_prep, prep_status, basket_no, name_customer, note_tags, base_name)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`, o.ID, b.ID, batchID, l.ItemID, l.Name,
			l.NameEn, l.UnitPrice, l.Qty, l.LineTotal, opts, l.Note, l.NeedsPrep, status, max(1, l.Basket), l.NameTr,
			noteTagsJSON(l.NoteTags), l.BaseName).Scan(&lineID); err != nil {
			return Totals{}, wrap("insert add-on item", err)
		}
		lineIDs = append(lineIDs, lineID)
	}
	if err := markGifts(ctx, tx, lines, lineIDs); err != nil {
		return Totals{}, err
	}
	if err := stockSell(ctx, tx, batchID, actor, anyForced(lines)); err != nil {
		return Totals{}, err
	}
	if accepted {
		// An accepted order's kitchen work exists already: send these too.
		if _, err := tx.Exec(ctx, `UPDATE order_items oi SET station_id = st.id, station_name = st.name
			FROM menu_items m JOIN kitchen_stations st ON st.id = m.station_id AND st.active
			WHERE oi.batch_id=$1 AND oi.needs_prep AND m.id = oi.item_id`, batchID); err != nil {
			return Totals{}, err
		}
	}
	// The order's lines now include the add-on.
	m, err := loadMoney(ctx, tx, o.ID)
	if err != nil {
		return Totals{}, err
	}
	before := m.Total
	p, switched, err := m.reprice(ctx, tx, b, nil, addonPolicy(time.Now(), true))
	if err != nil {
		return Totals{}, err
	}
	if switched {
		// Another promotion now saves more: give the old use back and take one
		// of the new. If the new one ran out meanwhile, keep the old one.
		if err := switchPromotion(ctx, tx, b.ID, p.Promo.ID, o.ID, m.Phone, p.Totals.PromotionDiscount); err != nil {
			if !isCode(err, "QUOTE_CHANGED") {
				return Totals{}, err
			}
			if p, _, err = m.reprice(ctx, tx, b, nil, addonPolicy(time.Now(), false)); err != nil {
				return Totals{}, err
			}
		}
	}
	if err := saveMoney(ctx, tx, b, o.ID, p, true); err != nil {
		return Totals{}, err
	}
	t := p.Totals
	if _, err := tx.Exec(ctx, `UPDATE order_batches SET total_before=$2, total_after=$3 WHERE id=$1`,
		batchID, before, t.Total); err != nil {
		return Totals{}, err
	}
	if accepted {
		// A packed order goes back to waiting for its dishes and is packed again.
		if o.Packing == "packed" {
			if _, err := tx.Exec(ctx, `UPDATE orders SET packing_status='waiting_items', fulfillment_status='none'
				WHERE id=$1`, o.ID); err != nil {
				return Totals{}, err
			}
		}
		if err := recomputePacking(ctx, tx, o.ID); err != nil {
			return Totals{}, err
		}
	}
	riders := []int64{}
	var riderID int64
	err = tx.QueryRow(ctx, `SELECT rider_id FROM delivery_tasks WHERE order_id=$1 AND status='assigned'`, o.ID).Scan(&riderID)
	if err == nil {
		riders = append(riders, riderID)
		if err := a.pushRider(ctx, tx, riderID, o.ID, "appended"); err != nil {
			return Totals{}, err
		}
	} else if !isNoRows(err) {
		return Totals{}, err
	}
	if err := audit(ctx, tx, b.ID, o.ID, actor, "order.addon", map[string]any{"batch_id": batchID,
		"lines": len(lines), "batch_total": sub, "total_before": before, "total": t.Total}); err != nil {
		return Totals{}, err
	}
	// a key's add-on that makes the percentage off at checkout take off more
	// counts that much against its cap (KF6); last, it locks the key
	if err := keyDiscountGrowth(ctx, tx, o.ID, t, actor); err != nil {
		return Totals{}, err
	}
	return t, notify(ctx, tx, Event{BranchID: b.ID, OrderID: o.ID, RiderIDs: riders})
}

// switchPromotion moves the order's promotion use to another promotion
// inside a savepoint, so that a promotion that ran out leaves the old use as
// it was and the transaction usable.
func switchPromotion(ctx context.Context, tx pgx.Tx, branchID, promoID, orderID int64, phone string, amount int64) error {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	err = releasePromotion(ctx, sp, orderID)
	if err == nil {
		_, err = sp.Exec(ctx, `DELETE FROM promotion_redemptions WHERE order_id=$1`, orderID)
	}
	if err == nil {
		err = claimPromotion(ctx, sp, branchID, promoID, orderID, phone, amount)
	}
	if err != nil {
		_ = sp.Rollback(ctx)
		return err
	}
	return sp.Commit(ctx)
}

func isCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// creditSkipped says a balance could not pay for a reason of the balance or
// the order, not a fault: what it would have paid is paid as the rest is.
func creditSkipped(err error) bool {
	for _, c := range []string{"CREDIT_FROZEN", "CREDIT_OTHER_CUSTOMER", "CREDIT_AT_DOOR", "INVALID_STATE"} {
		if isCode(err, c) {
			return true
		}
	}
	return false
}

// ---- the order desk ----

func (a *App) addonOrder(ctx context.Context, q Querier, orderID int64) (*Branch, *lockedOrder, error) {
	var o lockedOrder
	err := q.QueryRow(ctx, `SELECT id, branch_id, service_type, acceptance_status, packing_status,
		fulfillment_status, payment_status, version, manifest_version, total, kind FROM orders WHERE id=$1`, orderID).
		Scan(&o.ID, &o.BranchID, &o.ServiceType, &o.Acceptance, &o.Packing, &o.Fulfillment, &o.Payment,
			&o.Version, &o.ManifestVersion, &o.Total, &o.Kind)
	if isNoRows(err) {
		return nil, nil, ErrNotFound
	} else if err != nil {
		return nil, nil, err
	}
	b, err := readBranch(ctx, q, o.BranchID)
	return b, &o, err
}

// StaffAddonQuote prices dishes the store would add to an order.
func (a *App) StaffAddonQuote(ctx context.Context, orderID int64, in StaffAddonInput) (*AddonQuote, error) {
	b, o, err := a.addonOrder(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	return quoteAddon(ctx, a.DB, b, o, in.addon(), false)
}

// StaffAddon adds dishes to an order for the customer (the customer asked on
// the phone or in a chat). It takes effect at once.
func (a *App) StaffAddon(ctx context.Context, orderID int64, idemKey string, in StaffAddonInput, actor Actor) (*StaffAddonResult, error) {
	o, seq, err := a.placeAddon(ctx, orderID, "staff", idemKey, in.addon(), actor)
	if err != nil {
		return nil, err
	}
	return &StaffAddonResult{Order: o, Seq: seq, AccessToken: a.orderToken(o.tokenNonce)}, nil
}

// StaffAddonResult is the order after the add-on, which batch the add-on is
// (for its ticket) and the customer's link to the order (for the message).
type StaffAddonResult struct {
	Order       *Order `json:"order"`
	Seq         int    `json:"seq"`
	AccessToken string `json:"access_token"`
}

// addonCreditFor is what the store balance of the signed-in customer who
// placed the order holds, and would pay of an add-on that puts extra on it
// (the order then coming to total): as far as the balance and what is
// still to pay go (docs/BALANCE_FIRST_DESIGN.md §4.3). Nobody else's
// balance pays: another customer, or one whose balance an earlier payment
// was not from, sees none.
func addonCreditFor(ctx context.Context, q Querier, orderID, customerID, total, extra int64) (bal, bonus, credit int64, chain *ChainWallet, err error) {
	if customerID == 0 {
		return 0, 0, 0, nil, nil
	}
	var branchID, owner, payer, paid, prepaid int64
	var currency, kind, phone string
	if err = q.QueryRow(ctx, `SELECT o.branch_id, o.currency, o.order_type, COALESCE(o.customer_id, 0),
			COALESCE(o.credit_customer_id, 0), o.credit_paid,
			CASE WHEN o.payment_status = 'unpaid' AND o.service_type <> 'dine_in' THEN COALESCE(o.amount_received, 0) ELSE 0 END,
			(SELECT c.phone FROM customers c WHERE c.id = $2)
		FROM orders o WHERE o.id=$1`, orderID, customerID).Scan(&branchID, &currency, &kind, &owner, &payer, &paid, &prepaid, &phone); err != nil {
		return 0, 0, 0, nil, err
	}
	if owner != customerID || (payer != 0 && payer != customerID) || kind == TypePlatform {
		return 0, 0, 0, nil, nil
	}
	if bal, bonus, err = storeCreditParts(ctx, q, branchID, phone, currency); err != nil {
		return 0, 0, 0, nil, err
	}
	if chain, err = chainWalletOf(ctx, q, branchID); err != nil {
		return 0, 0, 0, nil, err
	}
	return bal, bonus, max(0, min(bal, extra, total-paid-prepaid)), chain, nil
}

// addonCredit pays what an add-on put on the order (extra) from the store
// balance of the customer who asked for it: their own word, so no code
// (docs/BALANCE_FIRST_DESIGN.md §4.3, Q6). useCredit keeps it within what is
// still to pay.
func addonCredit(ctx context.Context, tx pgx.Tx, orderID, customerID, extra int64) (int64, error) {
	if customerID == 0 || extra <= 0 {
		return 0, nil
	}
	return useCredit(ctx, tx, orderID, customerID, extra, Actor{Type: "customer", ID: customerID})
}

func quoteChanged(total int64) error {
	return ErrD(http.StatusConflict, "QUOTE_CHANGED", "the amount changed, please check it again",
		map[string]any{"total": total})
}

// placeAddon adds one batch to the order. Staff batches and the customer's on
// an order the store has not accepted yet take effect at once; the customer's
// on an accepted order wait for the store as status pending.
func (a *App) placeAddon(ctx context.Context, orderID int64, source, idemKey string, in AddonInput, actor Actor) (*Order, int, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, 0, ErrValidation("Idempotency-Key header is required")
	}
	if source != "staff" {
		in.RoundTags = nil
	}
	tags, err := cleanTags(in.RoundTags)
	if err != nil {
		return nil, 0, err
	}
	var placedBy *int64
	if source == "staff" && actor.ID != 0 {
		placedBy = &actor.ID
	}
	var rec struct {
		Seq int `json:"seq"`
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		replayed, err := idemBegin(ctx, tx, fmt.Sprintf("order-addon:%d", o.ID), idemKey, hashJSON(in), &rec)
		if err != nil || replayed {
			return err
		}
		b, err := readBranch(ctx, tx, o.BranchID)
		if err != nil {
			return err
		}
		// an order placed before the merchant could only look for its fees
		// is finished as usual, an add-on included (FW13)
		if !b.takesMore() {
			return errStoreClosed
		}
		customer := source == "customer"
		if customer && b.OnlineOff {
			return errOnlineOff
		}
		q, err := quoteAddon(ctx, tx, b, o, in, customer)
		if err != nil {
			return err
		}
		wait := false
		if customer {
			if q.State.Pending {
				return Err(http.StatusConflict, "ADDON_PENDING", "the store has not answered your last add-on yet")
			}
			if q.State.CustomerLeft <= 0 {
				return Err(http.StatusConflict, "ADDON_LIMIT", "this order cannot take more add-ons")
			}
			wait = o.Acceptance == "accepted"
		}
		if in.ExpectedTotal != nil && *in.ExpectedTotal != q.After.Total {
			return quoteChanged(q.After.Total)
		}
		// the customer pays the add-on from their store balance (§4.3)
		useBal := customer && in.UseCredit
		var credit int64
		if useBal {
			if in.Customer == 0 {
				return Err(http.StatusForbidden, "PHONE_NOT_VERIFIED", "verify your phone number first")
			}
			if _, _, credit, _, err = addonCreditFor(ctx, tx, o.ID, in.Customer, q.After.Total, q.Extra); err != nil {
				return err
			}
			if in.CreditExpected != nil && *in.CreditExpected != credit {
				return ErrD(http.StatusConflict, "CREDIT_CHANGED", "your store balance changed, please confirm again",
					map[string]any{"credit": credit})
			}
		}
		var batchCustomer int64
		if customer {
			batchCustomer = in.Customer
		}
		status := "accepted"
		var pending []byte
		var expires *time.Time
		if wait {
			status = "pending"
			pending, _ = json.Marshal(q.Lines)
			t := time.Now().Add(time.Duration(max(1, b.AddonConfirmMinutes)) * time.Minute)
			expires = &t
		}
		var batchID int64
		if err := tx.QueryRow(ctx, `INSERT INTO order_batches (order_id, seq, source, round_tags, placed_by, status,
			pending_lines, total_before, total_after, expires_at, customer_id, use_credit)
			VALUES ($1, (SELECT COALESCE(max(seq), 0) + 1 FROM order_batches WHERE order_id=$1), $2, $3, $4, $5, $6, $7, $8, $9,
				$10, $11)
			RETURNING id, seq`, o.ID, source, tags, placedBy, status, pending, o.Total, q.After.Total, expires,
			nullID(batchCustomer), useBal && credit > 0).
			Scan(&batchID, &rec.Seq); err != nil {
			return err
		}
		if wait {
			if err := bump(ctx, tx, o.ID); err != nil {
				return err
			}
			if err := audit(ctx, tx, b.ID, o.ID, actor, "order.addon_requested", map[string]any{"batch_id": batchID,
				"lines": len(q.Lines), "batch_total": q.Subtotal, "total_after": q.After.Total}); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{BranchID: b.ID, OrderID: o.ID}); err != nil {
				return err
			}
		} else {
			t, err := a.applyAddon(ctx, tx, b, o, batchID, q.Lines, actor)
			if err != nil {
				return err
			}
			if useBal && credit > 0 {
				used, err := addonCredit(ctx, tx, o.ID, in.Customer, t.Total-o.Total)
				if err != nil {
					return err
				}
				if used != credit {
					return ErrD(http.StatusConflict, "CREDIT_CHANGED", "your store balance changed, please confirm again",
						map[string]any{"credit": used})
				}
			}
			if !customer {
				if err := a.notifyCustomer(ctx, tx, o.ID, "appended"); err != nil {
					return err
				}
			}
		}
		return idemSave(ctx, tx, fmt.Sprintf("order-addon:%d", o.ID), idemKey, rec)
	})
	if err != nil {
		return nil, 0, err
	}
	o, err := loadOrder(ctx, a.DB, orderID)
	return o, rec.Seq, err
}

// ---- the customer's own add-ons ----

func (a *App) orderIDByToken(ctx context.Context, q Querier, token string) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM orders WHERE access_token_hash=$1`, hashToken(token)).Scan(&id)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

// CustomerAddonQuote prices dishes the customer would add to their order.
func (a *App) CustomerAddonQuote(ctx context.Context, token string, in AddonInput) (*AddonQuote, error) {
	id, err := a.orderIDByToken(ctx, a.DB, token)
	if err != nil {
		return nil, err
	}
	b, o, err := a.addonOrder(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	if b.OnlineOff {
		return nil, errOnlineOff
	}
	for i := range in.Items {
		in.Items[i].repeat = false
	}
	q, err := quoteAddon(ctx, a.DB, a.forCustomer(b), o, in, true)
	if err != nil {
		return nil, err
	}
	if q.StoreCredit, q.StoreCreditBonus, q.Credit, q.CreditChain, err = addonCreditFor(ctx, a.DB, id, in.Customer,
		q.After.Total, q.Extra); err != nil {
		return nil, err
	}
	return q, nil
}

// CustomerAddon sends the customer's add-on. On an accepted order it waits
// for the store (AddonConfirmMinutes); before that it joins the order at once.
func (a *App) CustomerAddon(ctx context.Context, token, idemKey string, in AddonInput) (*Order, error) {
	id, err := a.orderIDByToken(ctx, a.DB, token)
	if err != nil {
		return nil, err
	}
	for i := range in.Items {
		in.Items[i].repeat = false
	}
	var customerID int64
	_ = a.DB.QueryRow(ctx, `SELECT COALESCE(customer_id, 0) FROM orders WHERE id=$1`, id).Scan(&customerID)
	o, _, err := a.placeAddon(ctx, id, "customer", idemKey, in, Actor{Type: "customer", ID: customerID})
	return o, err
}

// CancelCustomerAddon withdraws the customer's add-on still waiting for the store.
func (a *App) CancelCustomerAddon(ctx context.Context, token string, seq int) (*Order, error) {
	id, err := a.orderIDByToken(ctx, a.DB, token)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE order_batches SET status='cancelled', decided_at=now()
			WHERE order_id=$1 AND seq=$2 AND source='customer' AND status='pending'`, o.ID, seq)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrInvalidState("this add-on is no longer waiting")
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, Actor{Type: "customer"}, "order.addon_withdrawn",
			map[string]any{"seq": seq}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
	if err != nil {
		return nil, err
	}
	return loadOrder(ctx, a.DB, id)
}

// ---- the store answers a customer's add-on ----

type pendingBatch struct {
	ID    int64
	Lines []QuoteLine
	// UseCredit: the customer (Customer) pays it from their store balance
	UseCredit bool
	Customer  int64
}

func lockPendingBatch(ctx context.Context, tx pgx.Tx, orderID int64, seq int) (*pendingBatch, error) {
	var pb pendingBatch
	var raw []byte
	var status string
	err := tx.QueryRow(ctx, `SELECT id, status, pending_lines, use_credit, COALESCE(customer_id, 0)
		FROM order_batches WHERE order_id=$1 AND seq=$2 FOR UPDATE`,
		orderID, seq).Scan(&pb.ID, &status, &raw, &pb.UseCredit, &pb.Customer)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if status != "pending" {
		return nil, Err(http.StatusConflict, "ADDON_DECIDED", "this add-on was already answered or has expired")
	}
	if err := json.Unmarshal(raw, &pb.Lines); err != nil {
		return nil, err
	}
	return &pb, nil
}

// AcceptAddon puts the customer's waiting add-on into the order.
func (a *App) AcceptAddon(ctx context.Context, orderID int64, seq int, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		pb, err := lockPendingBatch(ctx, tx, o.ID, seq)
		if err != nil {
			return err
		}
		if open, _ := addonOpen(o); !open {
			return errAddonClosed
		}
		b, err := readBranch(ctx, tx, o.BranchID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE order_batches SET status='accepted', pending_lines=NULL, decided_by=$2,
			decided_at=now(), created_at=now() WHERE id=$1`, pb.ID, nullID(actor.ID)); err != nil {
			return err
		}
		t, err := a.applyAddon(ctx, tx, b, o, pb.ID, pb.Lines, actor)
		if err != nil {
			return err
		}
		// the customer chose to pay it from their store balance: it pays now
		// what it can (§4.3); a balance frozen or used up meanwhile leaves the
		// rest to be paid as the order is
		if pb.UseCredit {
			if _, err := addonCredit(ctx, tx, o.ID, pb.Customer, t.Total-o.Total); err != nil && !creditSkipped(err) {
				return err
			}
		}
		return a.notifyCustomer(ctx, tx, o.ID, "addon_accepted")
	})
}

// RejectAddon turns the customer's waiting add-on down; the order stays as it was.
func (a *App) RejectAddon(ctx context.Context, orderID int64, seq int, reason string, actor Actor) (*Order, error) {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		return nil, ErrValidation("the reason is up to 200 characters")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		pb, err := lockPendingBatch(ctx, tx, o.ID, seq)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE order_batches SET status='rejected', reject_reason=$3, decided_by=$2,
			decided_at=now() WHERE id=$1`, pb.ID, nullID(actor.ID), reason); err != nil {
			return err
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.addon_rejected",
			map[string]any{"seq": seq, "reason": reason}); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, o.ID, "addon_rejected"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

func nullID(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

// endPendingAddons closes the order's waiting add-ons when the order leaves
// the store (expired) or is closed (cancelled). The order is locked.
func (a *App) endPendingAddons(ctx context.Context, tx pgx.Tx, orderID int64, status string) error {
	// a waiting request to change the order's details ends with it
	// (docs/ORDER_EDIT_DESIGN.md §7)
	why := "picked_up"
	if status == "cancelled" {
		why = "closed"
	}
	if err := a.endChangeRequests(ctx, tx, orderID, why); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE order_batches SET status=$2, decided_at=now()
		WHERE order_id=$1 AND status='pending'`, orderID, status)
	if err != nil || tag.RowsAffected() == 0 || status != "expired" {
		return err
	}
	return a.notifyCustomer(ctx, tx, orderID, "addon_expired")
}

// ExpireAddons drops customer add-ons the store did not answer in time.
func (a *App) ExpireAddons(ctx context.Context) (int, error) {
	n := 0
	for {
		done := false
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			var orderID int64
			err := tx.QueryRow(ctx, `SELECT order_id FROM order_batches WHERE status='pending' AND expires_at < now()
				ORDER BY expires_at LIMIT 1`).Scan(&orderID)
			if isNoRows(err) {
				done = true
				return nil
			} else if err != nil {
				return err
			}
			o, err := lockOrder(ctx, tx, orderID)
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE order_batches SET status='expired', decided_at=now()
				WHERE order_id=$1 AND status='pending' AND expires_at < now()`, o.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return nil
			}
			n += int(tag.RowsAffected())
			if err := bump(ctx, tx, o.ID); err != nil {
				return err
			}
			if err := audit(ctx, tx, o.BranchID, o.ID, Actor{Type: "system"}, "order.addon_expired", nil); err != nil {
				return err
			}
			if err := a.notifyCustomer(ctx, tx, o.ID, "addon_expired"); err != nil {
				return err
			}
			return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
		})
		if err != nil {
			return n, err
		}
		if done {
			return n, nil
		}
	}
}

// loadBatches fills the orders' batches and, for delivery and pickup, whether
// dishes can still be added.
func loadBatches(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	rows, err := q.Query(ctx, `SELECT b.order_id, b.seq, b.source, b.status, b.created_at,
		COALESCE((SELECT u.display_name FROM users u WHERE u.id = b.placed_by), ''), b.round_tags,
		b.total_before, b.total_after, b.reject_reason, b.expires_at, b.pending_lines
		FROM order_batches b WHERE b.order_id = ANY($1) ORDER BY b.order_id, b.seq`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var ob OrderBatch
		var orderID int64
		var raw []byte
		if err := rows.Scan(&orderID, &ob.Seq, &ob.Source, &ob.Status, &ob.At, &ob.By, &ob.RoundTags, &ob.Before,
			&ob.After, &ob.Reason, &ob.ExpiresAt, &raw); err != nil {
			return err
		}
		if raw != nil {
			_ = json.Unmarshal(raw, &ob.Lines)
		}
		if ob.RoundTags == nil {
			ob.RoundTags = []string{}
		}
		o := byID[orderID]
		o.Batches = append(o.Batches, ob)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	minutes := map[int64]int{}
	mrows, err := q.Query(ctx, `SELECT o.id, br.addon_confirm_minutes FROM orders o JOIN branches br ON br.id = o.branch_id
		WHERE o.id = ANY($1) AND o.service_type <> 'dine_in'`, ids)
	if err != nil {
		return err
	}
	for mrows.Next() {
		var id int64
		var n int
		if err := mrows.Scan(&id, &n); err != nil {
			mrows.Close()
			return err
		}
		minutes[id] = n
	}
	mrows.Close()
	if err := mrows.Err(); err != nil {
		return err
	}
	// an order of a 商家拼单 as addonState says it for one: no more after
	// the deadline, nor, paid first, once paid or its transfer is being
	// looked at (SJ22, SJ24, SJ46)
	runWhy := map[int64]string{}
	rrows, err := q.Query(ctx, `SELECT o.id, CASE WHEN r.status <> 'open' THEN 'run_closed'
			WHEN r.pay = 'first' AND (`+runPaidSQL+` OR `+runPayWaitsSQL+`) THEN 'run_paid' ELSE '' END
		FROM orders o JOIN group_runs r ON r.id = o.group_run_id WHERE o.id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	for rrows.Next() {
		var id int64
		var why string
		if err := rrows.Scan(&id, &why); err != nil {
			rrows.Close()
			return err
		}
		runWhy[id] = why
	}
	rrows.Close()
	if err := rrows.Err(); err != nil {
		return err
	}
	for _, o := range byID {
		if o.Batches == nil {
			o.Batches = []OrderBatch{}
		}
		if o.ServiceType == "dine_in" {
			continue
		}
		lo := &lockedOrder{Kind: o.Kind, ServiceType: o.ServiceType, Acceptance: o.AcceptanceStatus, Packing: o.PackingStatus,
			Fulfillment: o.FulfillmentStatus}
		open, why := addonOpen(lo)
		if w := runWhy[o.ID]; open && w != "" {
			open, why = false, w
		}
		if open && (o.AwaitingPayer || o.PayerCustomerID != 0) {
			open, why = false, payAddonWhy(o.PayerCustomerID != 0)
		}
		st := &AddonState{Open: open, Why: why, Repack: o.PackingStatus == "packed", ConfirmMinutes: minutes[o.ID]}
		used := 0
		for _, b := range o.Batches {
			if b.Source == "customer" && (b.Status == "pending" || b.Status == "accepted") {
				used++
			}
			if b.Status == "pending" {
				st.Pending = true
			}
		}
		st.CustomerLeft = max(0, AddonCustomerLimit-used)
		o.Addon = st
	}
	return nil
}
