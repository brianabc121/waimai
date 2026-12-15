package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Paying for a shipment (docs/PARCEL_DESIGN.md §4.7): the quote with the
// customer's coupons (K3, JY10), then the store balance and stored value,
// and the rest by transfer (the store sees the money and confirms it) or,
// for members the store lets, when the boxes come (到付). Paid or promised,
// the price is fixed (JY9) and the shipment waits to leave.

// ParcelCheckout is the quote as the customer pays it.
type ParcelCheckout struct {
	Totals  Totals          `json:"totals"`
	Coupons []CouponChoice  `json:"coupons"`
	Applied []AppliedCoupon `json:"applied"`
	// Balance is what the customer holds at the store; COD says they may
	// pay when the boxes come; Channels are the store's ways to transfer.
	Balance  StoredBalance `json:"balance"`
	COD      bool          `json:"cod"`
	Channels []PayChannel  `json:"channels"`
}

// A quote paid before the boxes leave (from a balance, a transfer the store
// saw, or at the store) is paid in advance (payment_method prepaid): when
// the shipment is cancelled what came in goes back (P6, overpaid.go).

// parcelPayPolicy keeps the quote's promotion on its own terms (JY9): the
// price was fixed when quoted.
func parcelPayPolicy() promoPolicy { return promoPolicy{at: time.Now(), current: true} }

// parcelCoupons prices a quote with the customer's coupons ids: those of
// them that can be used on it, one of each kind.
func parcelCoupons(ctx context.Context, q Querier, b *Branch, orderID int64, ids []int64) (*priced, *couponPick, error) {
	m, err := loadMoney(ctx, q, orderID)
	if err != nil {
		return nil, nil, err
	}
	m.Coupons = slices.DeleteFunc(m.Coupons, func(c orderCoupon) bool { return c.CouponID != nil })
	p, _, err := m.reprice(ctx, q, b, nil, parcelPayPolicy())
	if err != nil {
		return nil, nil, err
	}
	own, err := ownSiteOrder(ctx, q, orderID)
	if err != nil {
		return nil, nil, err
	}
	wallet, err := walletFor(ctx, q, m.Phone, b, m.BrandID, own)
	if err != nil {
		return nil, nil, err
	}
	var promoD Discount
	if p.Promo != nil {
		promoD = promoOn(p.Promo.Kind, p.Totals.PromotionDiscount)
	}
	pick, err := pickCoupons(wallet, ids, false, m.promo(), m.sum(), m.DeliveryFee, promoD)
	if err != nil {
		return nil, nil, err
	}
	m.Coupons = append(m.Coupons, pick.used()...)
	if len(pick.applied) > 0 || pick.platform != nil {
		if p, _, err = m.reprice(ctx, q, b, nil, parcelPayPolicy()); err != nil {
			return nil, nil, err
		}
	}
	return p, pick, nil
}

// parcelByToken is the shipment a customer's link names, checked to be theirs.
func parcelByToken(ctx context.Context, q Querier, token, phone string) (int64, error) {
	var id int64
	var owner string
	err := q.QueryRow(ctx, `SELECT id, customer_phone FROM orders WHERE access_token_hash=$1 AND kind='parcel'`, hashToken(token)).Scan(&id, &owner)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if phone == "" || phone != owner {
		return 0, Err(http.StatusForbidden, "NOT_YOURS", "sign in with the number the shipment is for")
	}
	return id, nil
}

// ParcelOrderByToken is the parcel order behind a customer's link, when the
// signed-in number is the one it is for.
func (a *App) ParcelOrderByToken(ctx context.Context, token, phone string) (int64, error) {
	return parcelByToken(ctx, a.DB, token, phone)
}

// PreviewParcelPay is the quote with coupons ids, before paying.
func (a *App) PreviewParcelPay(ctx context.Context, token, phone string, ids []int64) (*ParcelCheckout, error) {
	orderID, err := parcelByToken(ctx, a.DB, token, phone)
	if err != nil {
		return nil, err
	}
	var branchID int64
	var customerID *int64
	if err := a.DB.QueryRow(ctx, `SELECT branch_id, customer_id FROM orders WHERE id=$1`, orderID).Scan(&branchID, &customerID); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	var kind string
	if err := a.DB.QueryRow(ctx, `SELECT kind FROM parcel_shipments WHERE order_id=$1`, orderID).Scan(&kind); err != nil {
		return nil, err
	}
	if kind == shipReturn {
		ids = nil // sending a parcel back takes no coupon (JY6)
	}
	p, pick, err := parcelCoupons(ctx, a.DB, b, orderID, ids)
	if err != nil {
		return nil, err
	}
	out := &ParcelCheckout{Totals: p.Totals, Coupons: pick.choices, Applied: []AppliedCoupon{}, Channels: []PayChannel{}}
	if kind == shipReturn {
		out.Coupons = []CouponChoice{}
	}
	for _, c := range p.Coupons {
		if c.CouponID != nil && c.Amount > 0 {
			out.Applied = append(out.Applied, AppliedCoupon{ID: *c.CouponID, Kind: c.Kind, Name: c.Name, NameEn: c.NameEn,
				Amount: c.Amount, FundedBy: c.FundedBy})
		}
	}
	if customerID != nil {
		if out.Balance, err = customerBalance(ctx, a.DB, branchID, *customerID, b.Currency); err != nil {
			return nil, err
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT m.parcel_cod AND COALESCE((b.parcel_settings->>'cod')::boolean, false)
		FROM parcel_shipments s JOIN store_members m ON m.id = s.member_id JOIN branches b ON b.id = s.branch_id
		WHERE s.order_id=$1`, orderID).Scan(&out.COD); err != nil {
		return nil, err
	}
	out.COD = out.COD && kind != shipReturn
	opts, err := payOptions(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out.Channels = opts.Channels
	return out, nil
}

// ParcelPayInput is how the customer pays a quote.
type ParcelPayInput struct {
	CouponIDs []int64 `json:"coupon_ids"`
	// UseBalance pays from the store balance and stored value first.
	UseBalance bool `json:"use_balance"`
	// Way is how the rest is paid: "transfer" (ChannelID, Ref: what the
	// transfer says) or "cod" (when the boxes come). Nothing left: "".
	Way           string `json:"way"`
	ChannelID     int64  `json:"channel_id"`
	Ref           string `json:"ref"`
	ExpectedTotal *int64 `json:"expected_total"`
}

// PayParcel is the customer paying a quote, or promising to (到付).
func (a *App) PayParcel(ctx context.Context, token, phone string, in ParcelPayInput) (*Order, error) {
	in.Ref = strings.TrimSpace(in.Ref)
	if len([]rune(in.Ref)) > 60 {
		return nil, ErrValidation("reference too long")
	}
	orderID, err := parcelByToken(ctx, a.DB, token, phone)
	if err != nil {
		return nil, err
	}
	var customerID int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&customerID); err != nil {
		return nil, wrap("customer", err)
	}
	actor := Actor{Type: "customer", ID: customerID}
	out, err := a.payParcel(ctx, orderID, customerID, in, actor)
	if errors.Is(err, errParcelPromoGone) {
		return nil, a.parcelPromoGone(ctx, orderID, actor)
	}
	return out, err
}

func (a *App) payParcel(ctx context.Context, orderID, customerID int64, in ParcelPayInput, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if o.Acceptance != "accepted" || s.Status != "quoted" {
			return ErrInvalidState("there is no quote to pay")
		}
		if s.CommittedAt != nil {
			return ErrInvalidState("the quote is paid already")
		}
		if s.expired(time.Now()) {
			return Err(http.StatusConflict, "QUOTE_EXPIRED", "the quote expired: ask for a new one")
		}
		if s.Kind == shipReturn && (len(in.CouponIDs) > 0 || in.Way == "cod") {
			return ErrValidation("sending a parcel back is paid now, without coupons")
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		total, err := commitParcel(ctx, tx, b, s, in.CouponIDs, in.ExpectedTotal, actor)
		if err != nil {
			return err
		}
		if in.UseBalance {
			if _, err := useCredit(ctx, tx, orderID, customerID, total, actor); err != nil {
				return err
			}
		}
		var credit int64
		if err := tx.QueryRow(ctx, `SELECT credit_paid FROM orders WHERE id=$1`, orderID).Scan(&credit); err != nil {
			return err
		}
		due := total - credit
		var event string
		switch {
		case due <= 0:
			if err := paidFromBalance(ctx, tx, s, actor); err != nil {
				return err
			}
			event = "paid"
		case in.Way == "transfer":
			opts, err := payOptions(ctx, tx, s.BranchID)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(opts.Channels, func(c PayChannel) bool { return c.ID == in.ChannelID })
			if i < 0 {
				return ErrValidation("choose one of the store's ways to pay")
			}
			claim, _ := json.Marshal(ParcelPayClaim{ChannelID: in.ChannelID, Method: opts.Channels[i].Name, Ref: in.Ref, Amount: due,
				At: time.Now()})
			if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET pay_claim=$2 WHERE order_id=$1`, orderID, claim); err != nil {
				return err
			}
			if err := bump(ctx, tx, orderID); err != nil {
				return err
			}
			event = "claimed"
		case in.Way == "cod":
			if err := codAllowed(ctx, tx, s); err != nil {
				return err
			}
			if err := shipReady(ctx, tx, s, actor, "cod"); err != nil {
				return err
			}
			event = "cod"
		default:
			return ErrValidation("say how the rest is paid")
		}
		if err := audit(ctx, tx, s.BranchID, orderID, actor, "parcel.pay", map[string]any{"total": total, "credit": credit,
			"way": in.Way, "coupons": in.CouponIDs, "event": event}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: orderID})
	})
}

// commitParcel fixes a quote's price (JY9): the customer's coupons are
// taken, the promotion's use counted. It answers the total.
func commitParcel(ctx context.Context, tx pgx.Tx, b *Branch, s *shipRow, couponIDs []int64, expected *int64, actor Actor) (int64, error) {
	if err := moneyEvent(ctx, tx, "parcel_pay", 0, actor); err != nil {
		return 0, err
	}
	if len(couponIDs) > 0 {
		p, _, err := parcelCoupons(ctx, tx, b, s.OrderID, couponIDs)
		if err != nil {
			return 0, err
		}
		if err := saveMoney(ctx, tx, b, s.OrderID, p, false); err != nil {
			return 0, err
		}
		for _, c := range p.Coupons {
			if c.CouponID == nil {
				continue
			}
			tag, err := tx.Exec(ctx, `UPDATE customer_coupons SET status='used', order_id=$2, used_at=now()
				WHERE id=$1 AND status='unused' AND expires_at > now()
					AND customer_id = (SELECT id FROM customers WHERE phone=$3)`, *c.CouponID, s.OrderID, s.Phone)
			if err != nil {
				return 0, err
			}
			if tag.RowsAffected() == 0 {
				return 0, Err(http.StatusConflict, "VERSION_CONFLICT", "a coupon is no longer available")
			}
		}
	}
	var total, promoID, discount int64
	if err := tx.QueryRow(ctx, `SELECT total, COALESCE(promotion_id, 0),
		COALESCE((SELECT sum(d.amount) FROM order_discounts d WHERE d.order_id = o.id AND d.kind = 'promotion'), 0)
		FROM orders o WHERE o.id=$1`, s.OrderID).Scan(&total, &promoID, &discount); err != nil {
		return 0, err
	}
	if expected != nil && *expected != total {
		return 0, ErrD(http.StatusConflict, "QUOTE_CHANGED", "the amount changed, please confirm the new amount",
			map[string]any{"total": total})
	}
	if promoID != 0 && discount > 0 {
		if err := claimPromotionAs(ctx, tx, s.BranchID, promoID, s.OrderID, s.Phone, discount, true); err != nil {
			if isCode(err, "QUOTE_CHANGED") {
				return 0, errParcelPromoGone
			}
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET committed_at=now() WHERE order_id=$1`, s.OrderID); err != nil {
		return 0, err
	}
	s.CommittedAt = ptr(time.Now())
	return total, nil
}

func ptr[T any](v T) *T { return &v }

// errParcelPromoGone is commitParcel finding the quote's promotion cannot be
// taken any more: its places are used up, or this customer has had their
// uses of it (on another quote paid first).
var errParcelPromoGone = Err(http.StatusConflict, "QUOTE_CHANGED", "the promotion is no longer available, please confirm the new amount")

// parcelPromoGone prices a quote again once its promotion cannot be taken
// (errParcelPromoGone): the payment was undone whole, and the quote would
// keep the promotion and be refused the same way every time it is paid
// (review 5b80f72 B15a-3). The best promotion still open to the customer is
// chosen, or none (as another line or a new quote chooses, JY10), the new
// amount is saved, and the answer is QUOTE_CHANGED with it: the customer or
// the store sees the new amount and pays that.
func (a *App) parcelPromoGone(ctx context.Context, orderID int64, actor Actor) error {
	changed := *errParcelPromoGone
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		changed.Details = map[string]any{"total": o.Total}
		// paid, cancelled or run out meanwhile: nothing to price again
		if o.Acceptance != "accepted" || s.Status != "quoted" || s.CommittedAt != nil || s.expired(time.Now()) {
			return nil
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		if err := moneyEvent(ctx, tx, "parcel_requote", 0, actor); err != nil {
			return err
		}
		had := o.Total
		t, err := repriceParcel(ctx, tx, b, orderID, quotePolicy(), true)
		if err != nil {
			return err
		}
		changed.Details = map[string]any{"total": t.Total}
		if err := audit(ctx, tx, s.BranchID, orderID, actor, "parcel.promotion_gone", map[string]any{"from": had, "total": t.Total}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: orderID})
	})
	if err != nil {
		return err
	}
	return &changed
}

// unpayParcel undoes commitParcel for a quote whose transfer the store did
// not see (docs/PARCEL_DESIGN.md §21.1): the quote is unpaid again, as it
// was before the customer paid. The coupons go back to the customer, the
// store balance and stored value used on it come back (the existing return
// and stored_return entries), the promotion's use is given back while the
// order keeps the promotion it was quoted with (JY9), and the price is
// worked out again without the coupons. The customer then pays again, with
// the coupons and balance they choose then; a quote that expired meanwhile
// has to be quoted again first.
func unpayParcel(ctx context.Context, tx pgx.Tx, b *Branch, o *lockedOrder, actor Actor) error {
	if err := moneyEvent(ctx, tx, "parcel_unpay", 0, actor); err != nil {
		return err
	}
	// the use given back and its row gone, so that paying again takes it
	// anew (one row per order, as switchPromotion does)
	if err := releasePromotion(ctx, tx, o.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM promotion_redemptions WHERE order_id=$1`, o.ID); err != nil {
		return err
	}
	if err := releaseCoupons(ctx, tx, o.ID); err != nil {
		return err
	}
	if err := giveCreditBack(ctx, tx, o.ID, o.Total, actor, "transfer not seen"); err != nil {
		return err
	}
	p, _, err := parcelCoupons(ctx, tx, b, o.ID, nil)
	if err != nil {
		return err
	}
	if err := saveMoney(ctx, tx, b, o.ID, p, false); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE parcel_shipments SET committed_at=NULL, pay_claim=NULL WHERE order_id=$1`, o.ID)
	return err
}

// paidFromBalance is a quote the balance paid all of (or that came to
// nothing): paid in advance, waiting to leave.
func paidFromBalance(ctx context.Context, tx pgx.Tx, s *shipRow, actor Actor) error {
	if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='paid', pay_type='credit', amount_received=0,
		payment_method='prepaid', version=version+1, updated_at=now() WHERE id=$1`, s.OrderID); err != nil {
		return err
	}
	return shipReady(ctx, tx, s, actor, "paid")
}

// shipReady makes a paid (or promised) shipment wait to leave, and tells the customer.
func shipReady(ctx context.Context, tx pgx.Tx, s *shipRow, actor Actor, note string) error {
	if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET status='ready', pay_claim=NULL WHERE order_id=$1`, s.OrderID); err != nil {
		return err
	}
	return parcelEvent(ctx, tx, s.BranchID, "order", s.OrderID, "paid", note, actor)
}

// ConfirmParcelPay is the store seeing (ok) the transfer a customer said
// they made, or not: then the customer is asked to pay again.
func (a *App) ConfirmParcelPay(ctx context.Context, branchID, orderID int64, ok bool, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.BranchID != branchID {
			return ErrNotFound
		}
		if len(s.PayClaim) == 0 || string(s.PayClaim) == "null" || s.Status != "quoted" || o.Acceptance != "accepted" {
			return ErrInvalidState("there is no transfer to confirm")
		}
		var claim ParcelPayClaim
		if err := json.Unmarshal(s.PayClaim, &claim); err != nil {
			return err
		}
		if !ok {
			b, err := readBranch(ctx, tx, branchID)
			if err != nil {
				return err
			}
			if err := unpayParcel(ctx, tx, b, o, actor); err != nil {
				return err
			}
			if err := parcelEvent(ctx, tx, branchID, "order", orderID, "note", "transfer_not_seen", actor); err != nil {
				return err
			}
			if err := a.notifyCustomer(ctx, tx, orderID, "parcel_transfer_refused"); err != nil {
				return err
			}
		} else {
			var due int64
			if err := tx.QueryRow(ctx, `SELECT total - credit_paid FROM orders WHERE id=$1`, orderID).Scan(&due); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='paid', pay_type='online', pay_method=$2, pay_channel_id=$3,
				amount_received=$4, payment_note=$5, payment_method='prepaid', version=version+1, updated_at=now() WHERE id=$1`,
				orderID, claim.Method, claim.ChannelID, due, claim.Ref); err != nil {
				return err
			}
			if err := shipReady(ctx, tx, s, actor, "paid"); err != nil {
				return err
			}
			if err := a.notifyCustomer(ctx, tx, orderID, "parcel_ready"); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "parcel.transfer_checked", map[string]any{"ok": ok, "claim": claim}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}

// codAllowed refuses paying when the boxes come (到付, Q9) unless the store
// has it on and lets the shipment's member; a return is paid first.
func codAllowed(ctx context.Context, q Querier, s *shipRow) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT m.parcel_cod AND COALESCE((b.parcel_settings->>'cod')::boolean, false)
		FROM store_members m JOIN branches b ON b.id = m.branch_id WHERE m.id=$1`, s.MemberID).Scan(&ok); err != nil {
		return err
	}
	if !ok || s.Kind == shipReturn {
		return Err(http.StatusForbidden, "NO_COD", "the store has not let you pay when the boxes come")
	}
	return nil
}

// ParcelStaffPay is the store recording a quote paid (cash, card or online:
// the customer paid in the shop or on WeChat), or promised when the boxes
// come ("cod").
type ParcelStaffPay struct {
	Type          string `json:"type"`
	ChannelID     int64  `json:"channel_id"`
	Note          string `json:"note"`
	ExpectedTotal *int64 `json:"expected_total"`
}

// RecordParcelPay records a quote paid at the store.
func (a *App) RecordParcelPay(ctx context.Context, branchID, orderID int64, in ParcelStaffPay, actor Actor) (*Order, error) {
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("note too long")
	}
	out, err := a.recordParcelPay(ctx, branchID, orderID, in, actor)
	if errors.Is(err, errParcelPromoGone) {
		return nil, a.parcelPromoGone(ctx, orderID, actor)
	}
	return out, err
}

func (a *App) recordParcelPay(ctx context.Context, branchID, orderID int64, in ParcelStaffPay, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.BranchID != branchID {
			return ErrNotFound
		}
		// paying when the boxes come, paid on the way or once they are here
		// (transferred before a courier takes them, which does not collect):
		// the store records it as paid (review 5b80f72 B15a-7)
		later := s.CommittedAt != nil && o.Payment != "paid" && slices.Contains([]string{"ready", "departed", "arrived"}, s.Status)
		if o.Acceptance != "accepted" || (s.Status != "quoted" && !later) {
			return ErrInvalidState("there is no quote to pay")
		}
		if later {
			if in.Type == "" || in.Type == "cod" {
				return ErrValidation("say how it was paid")
			}
			if in.ExpectedTotal != nil && *in.ExpectedTotal != o.Total {
				return ErrVersion
			}
			ch, name, err := resolvePay(ctx, tx, branchID, PayInput{Type: in.Type, ChannelID: in.ChannelID})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='paid', pay_type=$2, pay_method=$3, pay_channel_id=$4,
				amount_received = total - credit_paid, payment_note=$5, payment_method='prepaid', version=version+1,
				updated_at=now() WHERE id=$1`,
				orderID, in.Type, name, ch, in.Note); err != nil {
				return err
			}
			if err := parcelEvent(ctx, tx, branchID, "order", orderID, "paid", "", actor); err != nil {
				return err
			}
			if err := audit(ctx, tx, branchID, orderID, actor, "parcel.pay_recorded", map[string]any{"type": in.Type,
				"total": o.Total, "later": true}); err != nil {
				return err
			}
			return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
		}
		if s.expired(time.Now()) {
			return Err(http.StatusConflict, "QUOTE_EXPIRED", "the quote expired: quote it again first")
		}
		b, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		total := o.Total
		if s.CommittedAt == nil {
			if total, err = commitParcel(ctx, tx, b, s, nil, in.ExpectedTotal, actor); err != nil {
				return err
			}
		}
		if in.Type == "cod" {
			// paying when the boxes come is only for the members the store
			// lets, with it turned on, as the customer's own choice is (R13)
			if err := codAllowed(ctx, tx, s); err != nil {
				return err
			}
			if err := shipReady(ctx, tx, s, actor, "cod"); err != nil {
				return err
			}
		} else {
			ch, name, err := resolvePay(ctx, tx, branchID, PayInput{Type: in.Type, ChannelID: in.ChannelID})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='paid', pay_type=$2, pay_method=$3, pay_channel_id=$4,
				amount_received = total - credit_paid, payment_note=$5, payment_method='prepaid', version=version+1,
				updated_at=now() WHERE id=$1`,
				orderID, in.Type, name, ch, in.Note); err != nil {
				return err
			}
			if err := shipReady(ctx, tx, s, actor, "paid"); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "parcel.pay_recorded", map[string]any{"type": in.Type, "total": total}); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, orderID, "parcel_ready"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}
