package app

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// Closing a failed delivery (docs/DELIVERY_FAIL_DESIGN.md §4.4, §8, rules
// SB3–SB5): why, whose fault, and for the customer's fault what the store
// keeps of what was paid. The order is cancelled; what it kept is its
// takings, and what it held of the stock went out as 送失败损耗.

// CloseCodes are why a failed delivery is closed: cannot reach the
// customer, refused, a wrong address, the customer no longer wants it (the
// customer's fault); the vehicle, too late (the store's); another reason,
// either.
var CloseCodes = []string{"unreachable", "refused", "address", "gone", "vehicle", "late", "other"}

// closeFault is whose fault a reason to close is taken to be: "" for other,
// which the staff choose.
func closeFault(code string) string {
	switch code {
	case "unreachable", "refused", "address", "gone":
		return "customer"
	case "vehicle", "late":
		return "store"
	}
	return ""
}

// CloseFailInput is how the staff close a failed delivery. Reason is the
// words for other. Kept is what is kept of what was paid (the customer's
// fault only); ExpectPaid what the dialog showed as paid: when it changed
// meanwhile nothing is done (AMOUNT_CHANGED).
type CloseFailInput struct {
	Code       string `json:"code"`
	Reason     string `json:"reason"`
	Fault      string `json:"fault"`
	Kept       int64  `json:"kept"`
	ExpectPaid *int64 `json:"expect_paid"`
	// what came back (docs/FAIL_WASTE_STATS_DESIGN.md §3): how many
	// portions of each line go back into stock (none given: all of it is
	// wasted), and the photos of the waste
	Back     []FailBackLine `json:"back"`
	PhotoIDs []int64        `json:"photo_ids"`
}

// FailCloseQuote is what the close dialog shows before the staff close: what
// was paid and how (§4.4 point 3), the delivery fee ("扣配送费"), whose fault
// the rider's reason makes it, and what of the stock goes out as waste.
type FailCloseQuote struct {
	Paid    int64  `json:"paid"`
	Prepaid int64  `json:"prepaid"`
	Credit  int64  `json:"credit"`
	PayType string `json:"pay_type"`
	Method  string `json:"method"`
	Fee     int64  `json:"fee"`
	Code    string `json:"code"`
	Fault   string `json:"fault"`
	// Stock says the order took stock (inventory on); Waste is what it
	// still holds, when the person may see costs.
	Stock bool   `json:"stock"`
	Waste *int64 `json:"waste,omitempty"`
	// the order's lines, to waste or put back (§3.1), and what the order
	// itself holds (a bag, wasted with them) for who may see costs
	Lines  []FailGoodsLine `json:"lines"`
	Extras bool            `json:"extras"`
	Extra  *int64          `json:"extra,omitempty"`
	// KeepFee is the "keep the delivery fee" choice: the fee, when it is
	// part of what was paid and not all of it (0: no such choice)
	KeepFee int64 `json:"keep_fee"`
	// Plan is what the close would do with what the staff picked
	Plan FailClosePlan `json:"plan"`
}

// FailClosePlan is what a close would do with what the staff picked (whose
// side, how much is kept, what goes back into stock), for the dialog to show
// before they close. The page shows these numbers and works out none itself
// (PRICING_CHECK §5 point 6; review 21f1e0c F17-16: the dialog split what is
// kept and shared the cost of what goes back on its own, and a line of three
// stock items showed ₱0.10 back where the waste wrote ₱0.09).
type FailClosePlan struct {
	Fault string `json:"fault"`
	// Kept is what was asked; KeptOK false: the close would refuse it (below
	// 0, more than was paid, or any on the store's side), and nothing of the
	// money below is said
	Kept   int64 `json:"kept"`
	KeptOK bool  `json:"kept_ok"`
	// GiveBack goes back the way it was paid (P6), CreditBack into the store
	// balance (SB3); Back is the two
	GiveBack   int64 `json:"give_back"`
	CreditBack int64 `json:"credit_back"`
	Back       int64 `json:"back"`
	// the goods (SB5, KC4): portions wasted and put back, whether the bag
	// goes back with them, whether a waste is written, and for who may see
	// costs what the waste takes and what goes back
	Lines    []FailPlanLine `json:"lines"`
	Wasted   int            `json:"wasted"`
	PutBack  int            `json:"put_back"`
	BagBack  bool           `json:"bag_back"`
	Wastes   bool           `json:"wastes"`
	Cost     *int64         `json:"cost,omitempty"`
	CostBack *int64         `json:"cost_back,omitempty"`
}

// failPaidSQL is what order o has taken in that a close may keep: paid in
// advance (a staff order marked paid, P6; what came in cash after dishes
// were added is no part of it) and from a store balance (SB3).
const failPaidSQL = `CASE WHEN ` + prepaidSQL + ` THEN GREATEST(0, o.amount_received - o.topup_cash) ELSE 0 END, o.credit_paid`

// FailCloseQuote is what the close dialog of a failed delivery shows, with
// the plan of a close that keeps nothing and puts nothing back.
func (a *App) FailCloseQuote(ctx context.Context, u *User, orderID int64) (*FailCloseQuote, error) {
	return a.FailCloseQuoteFor(ctx, u, orderID, CloseFailInput{})
}

// errParcelNotClosed: a parcel shipment brought to the door is not closed as
// a failed delivery of goods (docs/DELIVERY_FAIL_DESIGN.md §5: not changed).
// Closed so, the order was cancelled and its money settled while the
// customer's parcels stayed on it, shipped, in no shipment they could ask
// for again (review 21f1e0c B37-4); as StaffCancel refuses a shipment. It is
// sent again, or handed over at the store.
var errParcelNotClosed = Err(http.StatusConflict, "PARCEL_NOT_CLOSED",
	"a parcel shipment is not closed as a failed delivery: send it again")

// FailCloseQuoteFor is the quote with the plan of the close the staff are
// about to make: pick's fault (none: the rider's reason's), kept and back.
func (a *App) FailCloseQuoteFor(ctx context.Context, u *User, orderID int64, pick CloseFailInput) (*FailCloseQuote, error) {
	pick.Fault = strings.TrimSpace(pick.Fault)
	if pick.Fault != "" && pick.Fault != "customer" && pick.Fault != "store" {
		return nil, ErrValidation("say whose fault it was: the customer's or the store's")
	}
	var q FailCloseQuote
	var branchID int64
	var acceptance, fulfillment, kind string
	var waste int64
	err := a.DB.QueryRow(ctx, `SELECT `+failPaidSQL+`, `+payTypeSQL+`, COALESCE(NULLIF(o.pay_method, ''), ''), o.delivery_fee,
			`+failCodeSQL+`, o.fail_fault, o.branch_id,
			o.acceptance_status, o.fulfillment_status, o.kind,
			EXISTS (SELECT 1 FROM stock_moves m WHERE m.order_id = o.id),
			COALESCE((SELECT -sum(m.amount) FROM stock_moves m WHERE m.order_id = o.id AND m.kind IN ('sale', 'sale_back')), 0)
		FROM orders o WHERE o.id = $1`, orderID).Scan(&q.Prepaid, &q.Credit, &q.PayType, &q.Method, &q.Fee, &q.Code, &q.Fault,
		&branchID, &acceptance, &fulfillment, &kind, &q.Stock, &waste)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if acceptance != "accepted" || fulfillment != "delivery_failed" {
		return nil, ErrInvalidState("only a failed delivery can be closed this way")
	}
	if kind == KindParcel {
		return nil, errParcelNotClosed
	}
	q.Paid = q.Prepaid + q.Credit
	// the rider's "address" and "other" leave it open (§13.1 point 2): the
	// close takes it from the reason, as CloseFailed does
	if q.Fault == "" {
		q.Fault = closeFault(q.Code)
	}
	if q.Credit > 0 && q.Prepaid == 0 {
		q.PayType, q.Method = "credit", ""
	}
	costs := q.Stock && canCost(u, branchID)
	if costs {
		q.Waste = &waste
	}
	if q.Lines, q.Extras, q.Extra, err = failGoods(ctx, a.DB, orderID, costs); err != nil {
		return nil, err
	}
	if !q.Stock {
		q.Extra = nil
	}
	if q.Fee > 0 && q.Fee < q.Paid {
		q.KeepFee = q.Fee
	}
	// the plan: the split of what is kept as the close makes it (SB3)
	p := FailClosePlan{Fault: pick.Fault, Kept: pick.Kept}
	if p.Fault == "" {
		p.Fault = q.Fault
	}
	if kp, kc, ok := pricing.FailKept(pick.Kept, q.Prepaid, q.Credit); ok && (pick.Kept == 0 || p.Fault == "customer") {
		p.KeptOK, p.GiveBack, p.CreditBack = true, q.Prepaid-kp, q.Credit-kc
		p.Back = p.GiveBack + p.CreditBack
	}
	if p.Lines, p.Wasted, p.PutBack, p.BagBack, p.Wastes, p.Cost, p.CostBack, err = failPlanGoods(ctx, a.DB, orderID, pick.Back, costs); err != nil {
		return nil, err
	}
	q.Plan = p
	return &q, nil
}

// CloseFailed ends a failed delivery without another attempt (§4.4). The
// goods were made and went to the door, so what the order holds of the
// stock goes out as 送失败损耗 on a waste of its own, but what the staff put
// back (SB5, docs/FAIL_WASTE_STATS_DESIGN.md §3). For the store's fault everything paid
// goes back, as for any order closed; for the customer's the store may keep
// some of it (SB3): kept comes out of what was paid in advance first, then
// out of the balance, which gets the rest back at once; what was paid in
// advance beyond it is to go back the way it was paid (P6). What is kept is
// the order's takings (SB4). The promotion's use and the coupons go back
// either way.
func (a *App) CloseFailed(ctx context.Context, orderID int64, in CloseFailInput, actor Actor) (*Order, error) {
	in.Code, in.Reason, in.Fault = strings.TrimSpace(in.Code), strings.TrimSpace(in.Reason), strings.TrimSpace(in.Fault)
	if !slices.Contains(CloseCodes, in.Code) {
		return nil, ErrValidation("why is one of " + strings.Join(CloseCodes, ", "))
	}
	if in.Code == "other" && in.Reason == "" {
		return nil, ErrValidation("say why in a word")
	}
	if len([]rune(in.Reason)) > 200 {
		return nil, ErrValidation("the reason is too long")
	}
	if in.Fault == "" {
		in.Fault = closeFault(in.Code)
	}
	if in.Fault != "customer" && in.Fault != "store" {
		return nil, ErrValidation("say whose fault it was: the customer's or the store's")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" || o.Fulfillment != "delivery_failed" {
			return ErrInvalidState("only a failed delivery can be closed this way")
		}
		if o.Kind == KindParcel {
			return errParcelNotClosed
		}
		var prepaid, credit int64
		var currency string
		if err := tx.QueryRow(ctx, `SELECT `+failPaidSQL+`, o.currency FROM orders o WHERE o.id=$1`, o.ID).
			Scan(&prepaid, &credit, &currency); err != nil {
			return err
		}
		paid := prepaid + credit
		if in.ExpectPaid != nil && *in.ExpectPaid != paid {
			return ErrD(http.StatusConflict, "AMOUNT_CHANGED", "what was paid changed, look again", map[string]any{"paid": paid})
		}
		if in.Fault == "store" && in.Kept != 0 {
			return Err(http.StatusUnprocessableEntity, "KEPT_STORE_FAULT", "the store's fault keeps nothing: all of it goes back")
		}
		kp, kc, ok := pricing.FailKept(in.Kept, prepaid, credit)
		if !ok {
			return ErrD(http.StatusUnprocessableEntity, "KEPT_OVER", "keep from 0 to what was paid", map[string]any{"paid": paid})
		}
		if err := releasePromotion(ctx, tx, o.ID); err != nil {
			return err
		}
		if err := releaseCoupons(ctx, tx, o.ID); err != nil {
			return err
		}
		// the balance gets back all but what is kept of it (W4)
		if err := giveCreditBack(ctx, tx, o.ID, credit-kc, actor, "order closed after a failed delivery"); err != nil {
			return err
		}
		if err := a.endPendingAddons(ctx, tx, o.ID, "cancelled"); err != nil {
			return err
		}
		// what came back: put back, or wasted on a waste of its own (SB5)
		doc, wasteNo, wasted, err := stockFailBack(ctx, tx, o.BranchID, o.ID, in.Back, in.PhotoIDs, actor)
		if err != nil {
			return err
		}
		reason := "fail_" + in.Code
		if in.Code == "other" {
			reason = in.Reason
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET acceptance_status='cancelled', close_reason=$2, closed_at=now(),
			fail_fault=$3, fail_kept=$4, version=version+1, updated_at=now() WHERE id=$1`, o.ID, reason, in.Fault, in.Kept); err != nil {
			return err
		}
		if in.Kept > 0 {
			// what is kept is takings (SB4): the order counts as paid, on
			// the day it was paid; kept out of the balance only, the
			// balance paid it
			if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='paid',
				pay_type = CASE WHEN $2 = 0 THEN 'credit' ELSE pay_type END,
				amount_received = CASE WHEN $2 = 0 THEN 0 ELSE amount_received END WHERE id=$1`, o.ID, kp); err != nil {
				return err
			}
		}
		// a courier booked to bring it again is called off with it, as with
		// any order that closes: it stayed "waiting for the courier" for
		// good, with nothing left to say of it (review 1184f67 B34…-1)
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		off, err := courierOffTx(ctx, tx, o.ID, by)
		if err != nil {
			return err
		}
		detail := map[string]any{"reason": reason,
			"code": in.Code, "fault": in.Fault, "paid": paid, "kept": in.Kept, "kept_prepaid": kp, "kept_credit": kc,
			"credit_back": credit - kc, "to_give_back": prepaid - kp, "waste_doc": doc, "waste_no": wasteNo, "wasted": wasted, "back": putBack(in.Back)}
		if off {
			detail["courier_cancelled"] = true
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.closed_after_failed_delivery", detail); err != nil {
			return err
		}
		if err := a.notifyCustomerWith(ctx, tx, o.ID, closeNews(paid, in.Kept), closeArgs(paid, in.Kept, currency)); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// closeNews is the customer's message on a failed delivery closed: what
// happens to what they paid (§4.2, Q4).
func closeNews(paid, kept int64) string {
	switch {
	case paid <= 0:
		return "delivery_closed"
	case kept <= 0:
		return "delivery_closed_back"
	case kept >= paid:
		return "delivery_closed_all"
	}
	return "delivery_closed_kept"
}

func closeArgs(paid, kept int64, currency string) *orderNews {
	if paid <= 0 {
		return nil
	}
	return &orderNews{Args: []string{"kept", fmtMoney(kept, currency), "back", fmtMoney(paid-kept, currency)}}
}
