package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The customer changes their own order (docs/ORDER_EDIT_DESIGN.md §7), batch
// 2 middle: who to reach, another of their saved addresses, the unit, the
// way in and, before the store accepts the order, the note and the time.
// Before the store accepts it the change counts at once; after, until the
// rider takes the order, it is a request the store says yes or no to within
// the store's add-on confirmation time (Q10), dropped when that passes, the
// rider takes the order or it closes. A new address is priced as the store's
// own change prices it (GZ1–GZ8), the customer never types a fee and meets
// the new area's minimum (GZ4); when the store says yes the order is priced
// again as it is then (GZ10). Each order takes two of the customer's own
// changes (Q11).

// CustomerEditLimit is how many of their own changes a customer makes on an
// order: at once, or a request the store said yes to (Q11).
const CustomerEditLimit = 2

// RejectReasons are why the store says no to a request (§7): too far,
// already on its way, or in a word.
var RejectReasons = []string{"far", "on_way", "other"}

// CustomerDetailsInput is the customer's change of their order: a field left
// out stays as it is. AddressID is another of their saved addresses, with
// its unit and way in unless those are sent too.
type CustomerDetailsInput struct {
	CustomerName    *string `json:"customer_name"`
	ContactPhone    *string `json:"contact_phone"`
	ContactWechat   *string `json:"contact_wechat"`
	ContactTelegram *string `json:"contact_telegram"`
	ContactLine     *string `json:"contact_line"`
	ContactWhatsapp *string `json:"contact_whatsapp"`
	AddressID       *int64  `json:"address_id"`
	AddressUnit     *string `json:"address_unit"`
	AddressNote     *string `json:"address_note"`
	// PointID is another of the store's pickup points, for a parcel picked
	// up at one (GZ11).
	PointID      *int64  `json:"point_id"`
	Note         *string `json:"note"`
	ScheduledFor *string `json:"scheduled_for"`
	// ExpectedTotal is the amount to pay the quote showed; another answers
	// 409 QUOTE_CHANGED.
	ExpectedTotal *int64 `json:"expected_total"`
}

// CustomerEdit says what the customer can change of their order now (§7).
type CustomerEdit struct {
	// Mode: direct (the store has not accepted the order, or it is a parcel
	// or a home visit: a change counts at once) or request (the store says
	// yes first); "" when nothing can be changed, Why says why: platform,
	// dine_in, parcel_return, not_goods (a visit at the store), too_late (a
	// home visit within ChangeMin of its start, or on the way), closed,
	// on_the_way (tell the rider), delivered,
	// picked_up, pending (a request waits), limit (no changes left: contact
	// the store).
	Mode string `json:"mode"`
	Why  string `json:"why,omitempty"`
	// Fields gives each field "" when it can be changed, otherwise why not
	// (as OrderEdit's, and accepted: the store has the order, no_map: the
	// store finds no area on a map).
	Fields map[string]string `json:"fields"`
	// Left is how many of their own changes the customer still has.
	Left int `json:"left"`
	// ConfirmMinutes is how long the store has to say yes to a request.
	ConfirmMinutes int `json:"confirm_minutes"`
	// ContactFields are the other ways to reach the customer the store asks
	// for; Slots the times the order can be moved to.
	ContactFields []string    `json:"contact_fields"`
	Slots         []time.Time `json:"slots"`
	// AddressID is the customer's saved address the order goes to, if it
	// still is one.
	AddressID *int64 `json:"address_id"`
	// Country is the store's (ISO 3166-1 alpha-2): a number typed without
	// its code is taken as one of there (review 21f1e0c F14-19).
	Country string `json:"country,omitempty"`
	// PointID is a parcel's pickup point; Points the store's points it can
	// move to (GZ11).
	PointID *int64         `json:"point_id,omitempty"`
	Points  []*ParcelPoint `json:"points,omitempty"`
}

// customerFields closes what the customer may not change themselves (§4.1):
// the note and the time once the store has the order, the place where the
// store finds no area on a map.
func (n *orderNow) customerFields(win *OrderEdit, mapZone bool) {
	if n.o.Acceptance != "pending" {
		for _, f := range []string{FieldNote, FieldTime} {
			if win.Fields[f] == "" {
				win.Fields[f] = "accepted"
			}
		}
	}
	if !mapZone && !n.homeFee() && win.Fields[FieldAddress] == "" {
		win.Fields[FieldAddress] = "no_map"
	}
}

// visitTooLate says a home visit is past what its customer changes
// themselves: the store's ChangeMin before it starts, or someone set off
// (Q14).
func (n *orderNow) visitTooLate(b *Branch) bool {
	if n.serviceStatus != SvcPending && n.serviceStatus != SvcBooked {
		return true
	}
	return n.departed || n.startsAt == nil ||
		!time.Now().Add(time.Duration(b.booking().ChangeMin)*time.Minute).Before(*n.startsAt)
}

// customerEdit is what the customer can change of the order now.
func (a *App) customerEdit(ctx context.Context, q Querier, n *orderNow) (*CustomerEdit, error) {
	b := a.forCustomer(n.b)
	mapZone := b.ZoneMode == "map"
	win := n.window(mapZone)
	o := n.o
	e := &CustomerEdit{Fields: win.Fields, ConfirmMinutes: max(1, b.AddonConfirmMinutes), ContactFields: []string{},
		Slots: []time.Time{}, Country: strings.ToUpper(b.CountryCode)}
	var used int
	var pending bool
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM order_changes WHERE order_id=$1 AND actor_type='customer'),
			EXISTS (SELECT 1 FROM order_change_requests WHERE order_id=$1 AND status='pending'),
			(SELECT address_id FROM orders WHERE id=$1)`, o.ID).Scan(&used, &pending, &e.AddressID); err != nil {
		return nil, err
	}
	e.Left = max(0, CustomerEditLimit-used)
	switch {
	case win.Why != "":
		e.Why = win.Why
	case o.Kind == KindService && o.ServiceType != "home", o.Kind != KindGoods && o.Kind != KindParcel && o.Kind != KindService:
		// a visit at the store has no place to change
		e.Why = "not_goods"
	case o.Kind == KindService && n.visitTooLate(b):
		e.Why = "too_late"
	case o.ServiceType == "delivery" && (o.Fulfillment == "out_for_delivery" || o.Fulfillment == "arrived"):
		e.Why = "on_the_way"
	case o.Fulfillment == "delivered":
		e.Why = "delivered"
	case o.Fulfillment == "picked_up":
		e.Why = "picked_up"
	case pending:
		e.Why = "pending"
	case e.Left == 0:
		e.Why = "limit"
	}
	if e.Why != "" {
		for _, f := range EditFields {
			e.Fields[f] = e.Why
		}
		if _, has := e.Fields[FieldPoint]; has {
			e.Fields[FieldPoint] = e.Why
		}
		return e, nil
	}
	n.customerFields(win, mapZone)
	e.Mode = "request"
	if o.Acceptance == "pending" || o.Kind != KindGoods {
		// a parcel or a home visit changes at once while it can (Q13, Q14):
		// nobody cooks it or carries it yet
		e.Mode = "direct"
	}
	e.PointID = n.pointID
	if e.Fields[FieldPoint] == "" && o.Kind == KindParcel && o.ServiceType == "pickup" {
		var err error
		if e.Points, err = activePoints(ctx, q, o.BranchID); err != nil {
			return nil, err
		}
	}
	have := map[string]string{"wechat": n.wechat, "telegram": n.telegram, "line": n.line, "whatsapp": n.whatsapp}
	for _, f := range ContactFields {
		if have[f] != "" || slices.Contains(n.b.ContactFields, f) {
			e.ContactFields = append(e.ContactFields, f)
		}
	}
	if e.Fields[FieldTime] == "" {
		e.Slots = n.b.Slots(time.Now())
	}
	return e, nil
}

// customerOrderID is the order the link names, when it is the logged-in
// customer's: a link alone does not move where an order goes.
func (a *App) customerOrderID(ctx context.Context, q Querier, token, phone string) (int64, error) {
	if phone == "" {
		return 0, Err(http.StatusForbidden, "PHONE_NOT_VERIFIED", "log in to change your order")
	}
	id, err := a.orderIDByToken(ctx, q, token)
	if err != nil {
		return 0, err
	}
	var mine bool
	if err := q.QueryRow(ctx, `SELECT COALESCE(o.customer_id = (SELECT id FROM customers WHERE phone=$2), false)
		FROM orders o WHERE o.id=$1`, id, phone).Scan(&mine); err != nil {
		return 0, err
	}
	if !mine {
		return 0, Err(http.StatusForbidden, "NOT_YOUR_ORDER", "log in with the number that placed this order")
	}
	return id, nil
}

// CustomerEditWindow says what the customer can change of their order now.
func (a *App) CustomerEditWindow(ctx context.Context, token, phone string) (*CustomerEdit, error) {
	id, err := a.customerOrderID(ctx, a.DB, token, phone)
	if err != nil {
		return nil, err
	}
	o, err := peekOrder(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	n, err := loadOrderNow(ctx, a.DB, o)
	if err != nil {
		return nil, err
	}
	return a.customerEdit(ctx, a.DB, n)
}

// customerInput is the customer's change as the store's own change takes
// it: another saved address brings its line, pin and place, and its unit
// and way in unless those were sent.
func customerInput(ctx context.Context, q Querier, phone string, in CustomerDetailsInput) (OrderDetailsInput, error) {
	d := OrderDetailsInput{CustomerName: in.CustomerName, ContactPhone: in.ContactPhone, ContactWechat: in.ContactWechat,
		ContactTelegram: in.ContactTelegram, ContactLine: in.ContactLine, ContactWhatsapp: in.ContactWhatsapp,
		AddressUnit: in.AddressUnit, AddressNote: in.AddressNote, PointID: in.PointID, Note: in.Note, ScheduledFor: in.ScheduledFor,
		ExpectedTotal: in.ExpectedTotal, Reason: "customer", byCustomer: true}
	if in.AddressID == nil {
		return d, nil
	}
	ad, err := addressOf(ctx, q, phone, *in.AddressID)
	if err != nil {
		return d, err
	}
	if ad.Lat == nil || ad.Lng == nil {
		return d, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "locate the delivery address on the map")
	}
	line := ad.line()
	d.AddressLine, d.PlaceName, d.PlaceID, d.Lat, d.Lng, d.PinSource = &line, ad.placeOfLine(), ad.PlaceID, ad.Lat, ad.Lng, "mine"
	d.addressID = &ad.ID
	if d.AddressUnit == nil {
		d.AddressUnit = &ad.Unit
	}
	if d.AddressNote == nil {
		d.AddressNote = &ad.Note
	}
	return d, nil
}

// CustomerEditResult is what the customer's change did: Mode direct (it
// counts now) or request (the store says yes first).
type CustomerEditResult struct {
	Mode  string `json:"mode"`
	Order *Order `json:"order"`
}

// QuoteCustomerDetails is what the customer's change would do: the fields
// before and after and, when the address moves, the money (never the area,
// the store's business).
func (a *App) QuoteCustomerDetails(ctx context.Context, token, phone string, in CustomerDetailsInput) (*OrderEditQuote, error) {
	id, err := a.customerOrderID(ctx, a.DB, token, phone)
	if err != nil {
		return nil, err
	}
	q := &OrderEditQuote{Changes: []FieldChange{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		n, err := loadOrderNow(ctx, tx, o)
		if err != nil {
			return err
		}
		ce, err := a.customerEdit(ctx, tx, n)
		if err != nil {
			return err
		}
		if ce.Why != "" {
			return ErrD(http.StatusConflict, "EDIT_CLOSED", "this order's details cannot be changed", map[string]any{"why": ce.Why})
		}
		d, err := customerInput(ctx, tx, phone, in)
		if err != nil {
			return err
		}
		if err := a.editDetails(ctx, tx, o, d, Actor{Type: "customer"}, q); err != nil {
			return err
		}
		return errQuoted
	})
	if err != nil && err != errQuoted {
		return nil, err
	}
	if q.Money != nil {
		q.Money.ZoneFrom, q.Money.ZoneTo = "", ""
	}
	return q, nil
}

// storedRequest is a request's change as it is applied when the store says
// yes: the store's own input and the saved address it moves to.
type storedRequest struct {
	Details   OrderDetailsInput `json:"details"`
	AddressID *int64            `json:"address_id,omitempty"`
}

// CustomerEditDetails is the customer's change of their own order: at once
// before the store accepts it, else a request the store says yes or no to
// (§7). idemKey answers a change sent again with the order as it is.
func (a *App) CustomerEditDetails(ctx context.Context, token, phone, idemKey string, in CustomerDetailsInput) (*CustomerEditResult, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	id, err := a.customerOrderID(ctx, a.DB, token, phone)
	if err != nil {
		return nil, err
	}
	var rec struct {
		Mode string `json:"mode"`
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("order-details-c:%d", o.ID)
		replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &rec)
		if err != nil || replayed {
			return err
		}
		n, err := loadOrderNow(ctx, tx, o)
		if err != nil {
			return err
		}
		ce, err := a.customerEdit(ctx, tx, n)
		if err != nil {
			return err
		}
		if ce.Why != "" {
			return ErrD(http.StatusConflict, "EDIT_CLOSED", "this order's details cannot be changed", map[string]any{"why": ce.Why})
		}
		d, err := customerInput(ctx, tx, phone, in)
		if err != nil {
			return err
		}
		rec.Mode = ce.Mode
		actor := Actor{Type: "customer"}
		if ce.Mode == "direct" {
			if err := a.editDetails(ctx, tx, o, d, actor, nil); err != nil {
				return err
			}
		} else if err := a.requestChange(ctx, tx, o, n, d, ce); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, rec)
	})
	if err != nil {
		return nil, err
	}
	o, err := loadOrder(ctx, a.DB, id)
	if err != nil {
		return nil, err
	}
	return &CustomerEditResult{Mode: rec.Mode, Order: o}, nil
}

// requestChange writes the customer's change down for the store to say yes
// or no to: what it would do now, quoted in a savepoint that is rolled back.
func (a *App) requestChange(ctx context.Context, tx pgx.Tx, o *lockedOrder, n *orderNow, d OrderDetailsInput, ce *CustomerEdit) error {
	q := &OrderEditQuote{Changes: []FieldChange{}}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	err = a.editDetails(ctx, sp, o, d, Actor{Type: "customer"}, q)
	if rerr := sp.Rollback(ctx); err == nil {
		err = rerr
	}
	if err != nil {
		return err
	}
	if len(q.Changes) == 0 {
		return Err(http.StatusUnprocessableEntity, "NOTHING_CHANGED", "nothing was changed")
	}
	if d.ExpectedTotal != nil && q.Money != nil && *d.ExpectedTotal != q.Money.TotalTo {
		return quoteChanged(q.Money.TotalTo)
	}
	stored, _ := json.Marshal(storedRequest{Details: d, AddressID: d.addressID})
	diff, _ := json.Marshal(q.Changes)
	var zoneFrom, zoneTo string
	var feeFrom, feeTo, totalFrom, totalTo *int64
	if m := q.Money; m != nil {
		zoneFrom, zoneTo = m.ZoneFrom, m.ZoneTo
		if m.FeeFrom != m.FeeTo {
			feeFrom, feeTo, totalFrom, totalTo = &m.FeeFrom, &m.FeeTo, &m.TotalFrom, &m.TotalTo
		}
	}
	var rid int64
	if err := tx.QueryRow(ctx, `INSERT INTO order_change_requests (order_id, branch_id, customer_id, input, fields, zone_from,
			zone_to, fee_from, fee_to, total_from, total_to, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now() + make_interval(mins => $12)) RETURNING id`,
		o.ID, o.BranchID, n.customerID, stored, diff, zoneFrom, zoneTo, feeFrom, feeTo, totalFrom, totalTo,
		ce.ConfirmMinutes).Scan(&rid); err != nil {
		return wrap("write change request", err)
	}
	if err := bump(ctx, tx, o.ID); err != nil {
		return err
	}
	fields := make([]string, len(q.Changes))
	for i, c := range q.Changes {
		fields[i] = c.Field
	}
	detail := map[string]any{"request_id": rid, "fields": fields}
	if totalTo != nil {
		detail["total_before"], detail["total_after"] = *totalFrom, *totalTo
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, Actor{Type: "customer"}, "order.change_requested", detail); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
}

// OrderChangeRequest is the customer's latest request to change their order
// (§7) as the store and the customer see it.
type OrderChangeRequest struct {
	ID     int64         `json:"id"`
	Status string        `json:"status"`
	Fields []FieldChange `json:"fields"`
	// ZoneFrom and ZoneTo are the delivery area before and after, for the
	// store; Money the fee and the amount to pay as quoted when it moved.
	ZoneFrom     string       `json:"zone_from,omitempty"`
	ZoneTo       string       `json:"zone_to,omitempty"`
	Money        *ChangeMoney `json:"money,omitempty"`
	RejectReason string       `json:"reject_reason,omitempty"`
	RejectNote   string       `json:"reject_note,omitempty"`
	EndReason    string       `json:"end_reason,omitempty"`
	ExpiresAt    time.Time    `json:"expires_at"`
	At           time.Time    `json:"at"`
	DecidedAt    *time.Time   `json:"decided_at"`
	// DecidedBy is who in the store answered, for the store.
	DecidedBy string `json:"decided_by,omitempty"`
}

// loadChangeRequests puts each order's latest request on it.
func loadChangeRequests(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (r.order_id) r.order_id, r.id, r.status, r.fields, r.zone_from, r.zone_to,
			r.fee_from, r.fee_to, r.total_from, r.total_to, r.reject_reason, r.reject_note, r.end_reason, r.expires_at,
			r.created_at, r.decided_at, COALESCE(u.display_name, '')
		FROM order_change_requests r LEFT JOIN users u ON u.id = r.decided_by
		WHERE r.order_id = ANY($1) ORDER BY r.order_id, r.id DESC`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID int64
		var raw []byte
		var feeFrom, feeTo, totalFrom, totalTo *int64
		r := &OrderChangeRequest{}
		if err := rows.Scan(&orderID, &r.ID, &r.Status, &raw, &r.ZoneFrom, &r.ZoneTo, &feeFrom, &feeTo, &totalFrom, &totalTo,
			&r.RejectReason, &r.RejectNote, &r.EndReason, &r.ExpiresAt, &r.At, &r.DecidedAt, &r.DecidedBy); err != nil {
			return err
		}
		if r.ZoneFrom == r.ZoneTo {
			r.ZoneFrom, r.ZoneTo = "", ""
		}
		if feeFrom != nil {
			r.Money = &ChangeMoney{FeeFrom: *feeFrom, FeeTo: *feeTo, TotalFrom: *totalFrom, TotalTo: *totalTo}
		}
		_ = json.Unmarshal(raw, &r.Fields)
		byID[orderID].ChangeRequest = r
	}
	return rows.Err()
}

// ForCustomer is the request as its customer sees it: the store's areas and
// people stay in the store.
func (r *OrderChangeRequest) ForCustomer() {
	r.ZoneFrom, r.ZoneTo, r.DecidedBy = "", "", ""
}

// lockWaitingRequest is the order's request rid, when it still waits.
func lockWaitingRequest(ctx context.Context, tx pgx.Tx, orderID, rid int64) (*storedRequest, *OrderChangeRequest, error) {
	var raw []byte
	var feeTo, totalTo *int64
	r := &OrderChangeRequest{ID: rid}
	err := tx.QueryRow(ctx, `SELECT status, input, fee_to, total_to FROM order_change_requests WHERE id=$1 AND order_id=$2
		FOR UPDATE`, rid, orderID).Scan(&r.Status, &raw, &feeTo, &totalTo)
	if isNoRows(err) {
		return nil, nil, ErrNotFound
	} else if err != nil {
		return nil, nil, err
	}
	if r.Status != "pending" {
		return nil, nil, Err(http.StatusConflict, "REQUEST_DECIDED", "this request was already answered or has ended")
	}
	if totalTo != nil {
		r.Money = &ChangeMoney{FeeTo: *feeTo, TotalTo: *totalTo}
	}
	var s storedRequest
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, nil, err
	}
	return &s, r, nil
}

// AcceptChangeRequest applies the customer's waiting request to the order as
// it is now (GZ10): another amount than the one quoted to the customer (an
// add-on since, say) answers QUOTE_CHANGED unless expectedTotal names it.
// noMoney: the caller may not move money (an API key), so a request that
// would answers ZONE_CHANGE.
func (a *App) AcceptChangeRequest(ctx context.Context, orderID, rid int64, expectedTotal *int64, noMoney bool, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		s, r, err := lockWaitingRequest(ctx, tx, o.ID, rid)
		if err != nil {
			return err
		}
		d := s.Details
		d.byCustomer, d.request, d.addressID, d.Reason, d.ReasonNote = true, rid, s.AddressID, "customer", ""
		d.NoMoney = noMoney
		switch {
		case expectedTotal != nil:
			d.ExpectedTotal = expectedTotal
		case r.Money != nil:
			d.ExpectedTotal = &r.Money.TotalTo
		default:
			// the money stayed when it was asked: it stays now too
			d.ExpectedTotal = &o.Total
		}
		if _, err := tx.Exec(ctx, `UPDATE order_change_requests SET status='accepted', decided_by=$2, decided_at=now()
			WHERE id=$1`, rid, nullID(actor.ID)); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.change_accepted", map[string]any{"request_id": rid}); err != nil {
			return err
		}
		err = a.editDetails(ctx, tx, o, d, actor, nil)
		if isCode(err, "NOTHING_CHANGED") {
			// everything asked for is already so: the request is done
			if err := a.notifyCustomer(ctx, tx, o.ID, "change_accepted"); err != nil {
				return err
			}
			return bumpAndTell(ctx, tx, o)
		}
		return err
	})
}

func bumpAndTell(ctx context.Context, tx pgx.Tx, o *lockedOrder) error {
	if err := bump(ctx, tx, o.ID); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
}

// RejectChangeRequest turns the customer's waiting request down: the order
// stays as it is, the customer is told why.
func (a *App) RejectChangeRequest(ctx context.Context, orderID, rid int64, reason, note string, actor Actor) (*Order, error) {
	note = strings.TrimSpace(note)
	if !slices.Contains(RejectReasons, reason) {
		return nil, Err(http.StatusUnprocessableEntity, "REASON_REQUIRED", "say why")
	}
	if utf8.RuneCountInString(note) > 200 {
		return nil, ErrValidation("the reason is up to 200 characters")
	}
	if reason == "other" && note == "" {
		return nil, Err(http.StatusUnprocessableEntity, "REASON_REQUIRED", "say in a word why")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if _, _, err := lockWaitingRequest(ctx, tx, o.ID, rid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE order_change_requests SET status='rejected', reject_reason=$3, reject_note=$4,
			decided_by=$2, decided_at=now() WHERE id=$1`, rid, nullID(actor.ID), reason, note); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.change_rejected",
			map[string]any{"request_id": rid, "reason": reason, "note": note}); err != nil {
			return err
		}
		if err := a.notifyCustomerWith(ctx, tx, o.ID, "change_rejected", &orderNews{Reason: reason, ReasonNote: note}); err != nil {
			return err
		}
		return bumpAndTell(ctx, tx, o)
	})
}

// WithdrawChangeRequest takes back the customer's waiting request.
func (a *App) WithdrawChangeRequest(ctx context.Context, token, phone string) (*Order, error) {
	id, err := a.customerOrderID(ctx, a.DB, token, phone)
	if err != nil {
		return nil, err
	}
	return a.command(ctx, id, func(tx pgx.Tx, o *lockedOrder) error {
		var rid int64
		err := tx.QueryRow(ctx, `UPDATE order_change_requests SET status='withdrawn', decided_at=now()
			WHERE order_id=$1 AND status='pending' RETURNING id`, o.ID).Scan(&rid)
		if isNoRows(err) {
			return ErrInvalidState("no request is waiting")
		} else if err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, Actor{Type: "customer"}, "order.change_withdrawn",
			map[string]any{"request_id": rid}); err != nil {
			return err
		}
		return bumpAndTell(ctx, tx, o)
	})
}

// endChangeRequests drops the order's waiting request when the rider takes
// the order or the customer picks it up (picked_up: the customer is told,
// the rider is who to tell now) or it closes (closed). The order is locked.
func (a *App) endChangeRequests(ctx context.Context, tx pgx.Tx, orderID int64, why string) error {
	var rid, branchID int64
	err := tx.QueryRow(ctx, `UPDATE order_change_requests SET status='expired', end_reason=$2, decided_at=now()
		WHERE order_id=$1 AND status='pending' RETURNING id, branch_id`, orderID, why).Scan(&rid, &branchID)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	if err := audit(ctx, tx, branchID, orderID, Actor{Type: "system"}, "order.change_expired",
		map[string]any{"request_id": rid, "why": why}); err != nil {
		return err
	}
	if why == "closed" {
		return nil
	}
	return a.notifyCustomerWith(ctx, tx, orderID, "change_expired", &orderNews{Reason: why})
}

// ExpireChangeRequests drops the requests the store did not answer in time.
func (a *App) ExpireChangeRequests(ctx context.Context) (int, error) {
	n := 0
	for {
		done := false
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			var orderID int64
			err := tx.QueryRow(ctx, `SELECT order_id FROM order_change_requests WHERE status='pending' AND expires_at < now()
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
			var due bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM order_change_requests WHERE order_id=$1
				AND status='pending' AND expires_at < now())`, o.ID).Scan(&due); err != nil || !due {
				return err
			}
			if err := a.endChangeRequests(ctx, tx, o.ID, "timeout"); err != nil {
				return err
			}
			n++
			return bumpAndTell(ctx, tx, o)
		})
		if err != nil {
			return n, err
		}
		if done {
			return n, nil
		}
	}
}
