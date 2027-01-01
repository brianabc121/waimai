package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/phone"
)

// Changing an order's details after it was placed (docs/ORDER_EDIT_DESIGN.md),
// batch 1: staff change who to reach, the unit and the way in, the place
// within the same delivery area, the note and the time, each until its own
// cut-off (§4). Batch 2 above moves the money: another delivery area changes
// the delivery fee to the area's (GZ1–GZ8), a place outside every area or a
// new address after the rider set off takes a fee staff type (GZ9, brian
// 2026-12-16), and an address after a failed delivery is priced by its area
// before it goes again (Q12). The order's account and member stay (Q2). Each
// change is written down (order_changes, only ever added to) with why; the
// rider on the order is pushed, the customer is told which fields changed but
// never their values (Q7), and what the order costs now when that moved.
// Batch 2 below: a parcel order's address until its boxes go out for
// delivery, at the home fee of its area (JY11, GZ11), or its pickup point
// until the boxes are there; a home visit's address until someone sets off,
// at the fee of its area (G7, GZ12). Neither takes a fee typed: the place is
// always in one of the store's areas, as when it was booked (findHome).

// The fields a change can touch, as the order's JSON names them, in the
// order the store's panel shows them.
const (
	FieldName     = "customer_name"
	FieldPhone    = "contact_phone"
	FieldWechat   = "contact_wechat"
	FieldTelegram = "contact_telegram"
	FieldLine     = "contact_line"
	FieldWhatsapp = "contact_whatsapp"
	FieldAddress  = "address_line"
	FieldUnit     = "address_unit"
	FieldWayIn    = "address_note"
	FieldNote     = "note"
	FieldTime     = "scheduled_for"
	// FieldPoint is a parcel order's pickup point (GZ11): only a parcel
	// order picked up at a point has it.
	FieldPoint = "parcel_point"
)

// EditFields are the fields of an order's details, in their order.
var EditFields = []string{FieldName, FieldPhone, FieldWechat, FieldTelegram, FieldLine, FieldWhatsapp,
	FieldAddress, FieldUnit, FieldWayIn, FieldNote, FieldTime}

// ChangeReasons are why the details were changed (§5.2): the customer said
// so in a message or on the phone, it was typed wrong, or something else
// (said in a word).
var ChangeReasons = []string{"message", "call", "typo", "other"}

// contactFields are the fields a key needs the customer's contacts for:
// everything but the name, the note and the time (§10).
var contactFields = map[string]bool{FieldPhone: true, FieldWechat: true, FieldTelegram: true, FieldLine: true,
	FieldWhatsapp: true, FieldAddress: true, FieldUnit: true, FieldWayIn: true}

// ContactField says whether a field is one of the customer's contacts or
// their address, which a key without the customer's contacts may not see.
func ContactField(f string) bool { return contactFields[f] }

// PlaceField says whether a field is of the address: the place, its unit
// and the way in.
func PlaceField(f string) bool { return f == FieldAddress || f == FieldUnit || f == FieldWayIn }

// OrderDetailsInput is a change of an order's details: a field left out
// stays as it is.
type OrderDetailsInput struct {
	CustomerName    *string `json:"customer_name"`
	ContactPhone    *string `json:"contact_phone"`
	ContactWechat   *string `json:"contact_wechat"`
	ContactTelegram *string `json:"contact_telegram"`
	ContactLine     *string `json:"contact_line"`
	ContactWhatsapp *string `json:"contact_whatsapp"`
	// AddressLine is another place: Lat and Lng its pin (a store that finds
	// the area on the map needs it), PlaceName and PlaceID the place it
	// names, PinSource who put the pin (PinSources). ZoneID is its delivery
	// area where the store picks areas from a list (none: the order's).
	AddressLine *string  `json:"address_line"`
	ZoneID      *int64   `json:"zone_id"`
	PlaceName   string   `json:"place_name"`
	PlaceID     string   `json:"place_id"`
	Lat         *float64 `json:"lat"`
	Lng         *float64 `json:"lng"`
	PinSource   string   `json:"pin_source"`
	AddressUnit *string  `json:"address_unit"`
	AddressNote *string  `json:"address_note"`
	// PointID is another pickup point of the store, for a parcel order
	// picked up at one (GZ11).
	PointID *int64  `json:"point_id"`
	Note    *string `json:"note"`
	// ScheduledFor is the time asked for: "" as soon as possible, else an
	// RFC 3339 time.
	ScheduledFor *string `json:"scheduled_for"`
	// Reason is one of ChangeReasons; ReasonNote says it in a word, needed
	// for "other".
	Reason     string `json:"reason"`
	ReasonNote string `json:"reason_note"`
	// ExpectedVersion is the order's version the change was made on; another
	// is VERSION_CONFLICT. 0 skips the check.
	ExpectedVersion int `json:"expected_version"`
	// DeliveryFee is the fee staff type for a new address: after the rider
	// set off (GZ9) or outside every delivery area; elsewhere the fee is the
	// area's and none may be typed.
	DeliveryFee *int64 `json:"delivery_fee"`
	// ExpectedTotal is the amount to pay the quote showed; another answers
	// 409 QUOTE_CHANGED and changes nothing.
	ExpectedTotal *int64 `json:"expected_total"`
	// NoMoney: the caller may not move money (an API key without 动钱); a
	// change that would answers ZONE_CHANGE. A key with it moves money
	// against its cap for the day (KF6, GZ13).
	NoMoney bool `json:"-"`
	// the customer's own change (§7), never read from a body: byCustomer
	// says so, request is the request the store accepted, addressID the
	// customer's saved address the order moves to
	byCustomer bool
	request    int64
	addressID  *int64
}

// Fields are the fields the input names, whatever their values.
func (in *OrderDetailsInput) Fields() []string {
	var out []string
	add := func(f string, set bool) {
		if set {
			out = append(out, f)
		}
	}
	add(FieldName, in.CustomerName != nil)
	add(FieldPhone, in.ContactPhone != nil)
	add(FieldWechat, in.ContactWechat != nil)
	add(FieldTelegram, in.ContactTelegram != nil)
	add(FieldLine, in.ContactLine != nil)
	add(FieldWhatsapp, in.ContactWhatsapp != nil)
	add(FieldAddress, in.AddressLine != nil)
	add(FieldUnit, in.AddressUnit != nil)
	add(FieldWayIn, in.AddressNote != nil)
	add(FieldPoint, in.PointID != nil)
	add(FieldNote, in.Note != nil)
	add(FieldTime, in.ScheduledFor != nil)
	return out
}

// OrderEdit says what of an order's details can be changed now (§4).
type OrderEdit struct {
	// Why is set when nothing can: platform (the platform's order), dine_in
	// (tables are moved instead), parcel_return (a parcel going back to its
	// seller), closed.
	Why string `json:"why,omitempty"`
	// Fields gives each field "" when it can be changed, otherwise why not:
	// delivered, picked_up (the rider or the customer has it), packed,
	// kitchen_started, service_started, departed (the home visit is on its
	// way), not_delivery (no address on this order), scheduling_off (the
	// store takes no orders for later), use_move (a booking is moved
	// instead), parcel (a parcel's note and time), sent_out (a parcel out
	// for delivery), at_point (a parcel at its pickup point), no_point (no
	// pickup point on this order). A
	// delivery's address changes until it is delivered: on the way, at a fee
	// staff type (FeeTyped, GZ9).
	Fields map[string]string `json:"fields"`
	// MapZone: the store finds the delivery area from the pin, so a new
	// address needs one; ZoneID and ZoneName are the order's area (none: it
	// is outside every area, at a fee typed).
	MapZone  bool   `json:"map_zone"`
	ZoneID   *int64 `json:"zone_id"`
	ZoneName string `json:"zone_name"`
	// DeliveryFee is the order's fee now; FeeTyped says a new address takes
	// a fee staff type: the rider set off with it (GZ9).
	DeliveryFee int64 `json:"delivery_fee"`
	FeeTyped    bool  `json:"fee_typed"`
	// Zones are the store's delivery areas a new address can be in (with
	// their fees), while the address can change.
	Zones []Zone `json:"zones"`
	// ContactFields are the other ways to reach a customer the store asks
	// for, with any the order already has.
	ContactFields []string `json:"contact_fields"`
	// Slots are the times the order can be moved to.
	Slots []time.Time `json:"slots"`
	// Reasons are why a change can be made (ChangeReasons).
	Reasons []string `json:"reasons"`
	// PointID is a parcel order's pickup point now; Points the store's
	// points it can move to, while it can (GZ11).
	PointID *int64         `json:"point_id,omitempty"`
	Points  []*ParcelPoint `json:"points,omitempty"`
}

// orderNow is what an order's details are and what decides their cut-offs.
type orderNow struct {
	o                                             *lockedOrder
	b                                             *Branch
	orderType, serviceStatus                      string
	closed                                        bool
	name, phone, wechat, telegram, line, whatsapp string
	address, placeName, placeID, unit, wayIn      string
	note                                          string
	lat, lng                                      *float64
	zoneID                                        *int64
	zoneName                                      string
	scheduledFor                                  *time.Time
	memberID, customerID                          *int64
	kitchenStarted, departed                      bool
	// runMode: the way of serving of the 商家拼单 the order is of, "" none
	runMode string
	// the money: the fee now, the order's currency and its discount at
	// checkout (a typed amount to pay keeps the area, GZ5); paidAtDoor: the
	// rider took cash at the door (GZ7)
	deliveryFee, subtotal int64
	currency, adjMode     string
	paidAtDoor            bool
	// a parcel order's shipment: ship or return, its status and pickup
	// point (GZ11)
	shipKind, shipStatus string
	pointID              *int64
	pointName            string
	// startsAt is a booking's start: the customer changes a home visit up
	// to the store's ChangeMin before it (Q14)
	startsAt *time.Time
}

// homeFee says the order's place always lies in one of the store's areas,
// whose fee it pays for coming (as when it was booked, findHome): a parcel
// delivered to the door (JY11) and a home visit (G7). Its fee is never typed.
func (n *orderNow) homeFee() bool {
	return n.o.Kind == KindParcel || n.o.Kind == KindService
}

func loadOrderNow(ctx context.Context, q Querier, o *lockedOrder) (*orderNow, error) {
	b, err := scanBranch(q.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, o.BranchID))
	if err != nil {
		return nil, err
	}
	n := &orderNow{o: o, b: b}
	err = q.QueryRow(ctx, `SELECT o.order_type, COALESCE(o.service_status, ''), o.closed_at IS NOT NULL, o.customer_name,
			o.contact_phone, o.contact_wechat, o.contact_telegram, o.contact_line, o.contact_whatsapp, o.address_line,
			o.place_name, o.place_id, o.address_unit, o.address_note, o.note, o.dest_lat, o.dest_lng, o.zone_id, o.zone_name,
			o.scheduled_for, o.member_id, o.customer_id,
			EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id AND i.needs_prep AND i.prep_status IN ('preparing', 'ready')),
			EXISTS (SELECT 1 FROM service_trips t WHERE t.order_id = o.id AND t.departed_at IS NOT NULL),
			o.delivery_fee, o.subtotal, o.currency, o.adj_mode,
			EXISTS (SELECT 1 FROM cash_collections c WHERE c.order_id = o.id),
			COALESCE(s.kind, ''), COALESCE(s.status, ''), s.point_id, COALESCE(p.name, ''), o.starts_at,
			COALESCE((SELECT r.mode FROM group_runs r WHERE r.id = o.group_run_id), '')
		FROM orders o LEFT JOIN parcel_shipments s ON s.order_id = o.id LEFT JOIN parcel_points p ON p.id = s.point_id
		WHERE o.id=$1`, o.ID).Scan(&n.orderType, &n.serviceStatus, &n.closed, &n.name, &n.phone, &n.wechat,
		&n.telegram, &n.line, &n.whatsapp, &n.address, &n.placeName, &n.placeID, &n.unit, &n.wayIn, &n.note, &n.lat, &n.lng,
		&n.zoneID, &n.zoneName, &n.scheduledFor, &n.memberID, &n.customerID, &n.kitchenStarted, &n.departed,
		&n.deliveryFee, &n.subtotal, &n.currency, &n.adjMode, &n.paidAtDoor, &n.shipKind, &n.shipStatus, &n.pointID,
		&n.pointName, &n.startsAt, &n.runMode)
	return n, err
}

// value is a field's value now, as a change writes it down.
func (n *orderNow) value(f string) string {
	switch f {
	case FieldName:
		return n.name
	case FieldPhone:
		return n.phone
	case FieldWechat:
		return n.wechat
	case FieldTelegram:
		return n.telegram
	case FieldLine:
		return n.line
	case FieldWhatsapp:
		return n.whatsapp
	case FieldAddress:
		return n.address
	case FieldUnit:
		return n.unit
	case FieldWayIn:
		return n.wayIn
	case FieldNote:
		return n.note
	case FieldTime:
		return timeValue(n.scheduledFor)
	case FieldPoint:
		return n.pointName
	}
	return ""
}

func timeValue(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// window is the cut-off of each field (§4.1, §4.2).
func (n *orderNow) window(mapZone bool) *OrderEdit {
	o := n.o
	e := &OrderEdit{Fields: map[string]string{}, MapZone: mapZone, ZoneID: n.zoneID, ZoneName: n.zoneName,
		DeliveryFee: n.deliveryFee, Reasons: ChangeReasons, PointID: n.pointID}
	if n.homeFee() {
		// the place is found on the map, as when it was booked (findHome)
		e.MapZone = true
	}
	all := func(why string) {
		for _, f := range EditFields {
			e.Fields[f] = why
		}
	}
	switch {
	case n.orderType == TypePlatform:
		// the platform's address and customer stand (§4.3)
		e.Why = "platform"
	case o.ServiceType == "dine_in":
		e.Why = "dine_in"
	case o.Kind == KindParcel && n.shipKind == "return":
		// a parcel going back to its seller goes where the seller is
		e.Why = "parcel_return"
	case o.Acceptance != "pending" && o.Acceptance != "accepted",
		o.Kind == KindService && slices.Contains([]string{"done", "cancelled", "no_show"}, n.serviceStatus),
		o.Kind == KindParcel && (n.shipStatus == "cancelled" || n.shipStatus == "returned"),
		o.Fulfillment == "delivery_failed" && n.closed:
		e.Why = "closed"
	}
	if e.Why != "" {
		all(e.Why)
		if o.Kind == KindParcel && o.ServiceType == "pickup" {
			e.Fields[FieldPoint] = e.Why
		}
		return e
	}
	contacts := []string{FieldName, FieldPhone, FieldWechat, FieldTelegram, FieldLine, FieldWhatsapp}
	set := func(why string, fields ...string) {
		for _, f := range fields {
			e.Fields[f] = why
		}
	}
	if o.Kind == KindService {
		// before the service starts (§4.2); its time is moved with the booking
		started := ""
		if n.serviceStatus != "pending" && n.serviceStatus != "booked" {
			started = "service_started"
		}
		set(started, contacts...)
		set(started, FieldNote)
		set("use_move", FieldTime)
		if o.ServiceType == "home" {
			// the place until someone sets off, at the fee of its area (G7,
			// GZ12)
			switch {
			case started != "":
				set(started, FieldAddress, FieldUnit, FieldWayIn)
			case n.departed:
				set("departed", FieldAddress, FieldUnit, FieldWayIn)
			default:
				set("", FieldAddress, FieldUnit, FieldWayIn)
			}
		} else {
			set("not_delivery", FieldAddress, FieldUnit, FieldWayIn)
		}
		return e
	}
	if o.Kind == KindParcel {
		return n.parcelWindow(e)
	}
	// goods: delivery or pickup
	gone := "" // the contacts, until the order is the customer's
	switch {
	case o.ServiceType == "delivery" && o.Fulfillment == "delivered":
		gone = "delivered"
	case o.ServiceType == "pickup" && o.Fulfillment == "picked_up":
		gone = "picked_up"
	}
	set(gone, contacts...)
	if o.ServiceType == "delivery" {
		// the address too, until delivered: in another area at its fee
		// (GZ1), outside every area or once the rider set off with it at a
		// fee staff type (GZ9, brian 2026-12-16), after a failed delivery
		// before it goes again (Q12)
		set(gone, FieldUnit, FieldWayIn, FieldAddress)
		e.FeeTyped = gone == "" && (o.Fulfillment == "out_for_delivery" || o.Fulfillment == "arrived")
	} else {
		set("not_delivery", FieldAddress, FieldUnit, FieldWayIn)
	}
	packed := o.Packing == "packed" || (o.Fulfillment != "none" && o.Fulfillment != "awaiting_handoff" && o.Fulfillment != "awaiting_pickup")
	switch {
	case packed:
		set("packed", FieldNote)
	default:
		set("", FieldNote)
	}
	switch {
	case packed:
		set("packed", FieldTime)
	case n.kitchenStarted:
		set("kitchen_started", FieldTime)
	case n.scheduledFor == nil && !n.b.SchedulingEnabled:
		set("scheduling_off", FieldTime)
	default:
		set("", FieldTime)
	}
	// an order of a 商家拼单 goes with the others: to its place, at its time
	// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ12, SJ19, SJ35); the time moves
	// with the run (PostponeGroupRun)
	if n.runMode != "" {
		if e.Fields[FieldTime] == "" {
			set("group_run", FieldTime)
		}
		if n.runMode == "drop" && e.Fields[FieldAddress] == "" {
			set("group_run", FieldAddress, FieldUnit)
		}
	}
	return e
}

// parcelWindow is a parcel order's (Q13, GZ11): who gets it until it is
// theirs; the address until the boxes go out for delivery (the unit and the
// way in until delivered, as a delivery's); the pickup point until the
// boxes are there. Its note is what the warehouse packs by and it has no
// time: neither changes here.
func (n *orderNow) parcelWindow(e *OrderEdit) *OrderEdit {
	o := n.o
	set := func(why string, fields ...string) {
		for _, f := range fields {
			e.Fields[f] = why
		}
	}
	gone := ""
	switch o.Fulfillment {
	case "delivered":
		gone = "delivered"
	case "picked_up":
		gone = "picked_up"
	}
	set(gone, FieldName, FieldPhone, FieldWechat, FieldTelegram, FieldLine, FieldWhatsapp)
	set("parcel", FieldNote, FieldTime)
	if o.ServiceType == "delivery" {
		set(gone, FieldUnit, FieldWayIn)
		out := gone
		if out == "" && o.Fulfillment != "none" && o.Fulfillment != "awaiting_handoff" {
			out = "sent_out"
		}
		set(out, FieldAddress)
		return e
	}
	set("not_delivery", FieldAddress, FieldUnit, FieldWayIn)
	at := gone
	if at == "" && (n.shipStatus == "arrived" || o.Fulfillment != "none") {
		at = "at_point"
	}
	set(at, FieldPoint)
	return e
}

// OrderEditWindow says what of the order's details staff can change now.
func (a *App) OrderEditWindow(ctx context.Context, orderID int64) (*OrderEdit, error) {
	o, err := peekOrder(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	n, err := loadOrderNow(ctx, a.DB, o)
	if err != nil {
		return nil, err
	}
	e := n.window(a.forCustomer(n.b).ZoneMode == "map")
	e.ContactFields = []string{}
	have := map[string]string{"wechat": n.wechat, "telegram": n.telegram, "line": n.line, "whatsapp": n.whatsapp}
	for _, f := range []string{"wechat", "telegram", "line", "whatsapp"} {
		if have[f] != "" || slices.Contains(n.b.ContactFields, f) {
			e.ContactFields = append(e.ContactFields, f)
		}
	}
	e.Slots = []time.Time{}
	if e.Fields[FieldTime] == "" {
		e.Slots = n.b.Slots(time.Now())
	}
	e.Zones = []Zone{}
	if e.Why == "" && (o.ServiceType == "delivery" || o.ServiceType == "home") && e.Fields[FieldAddress] == "" {
		if e.Zones, err = loadZones(ctx, a.DB, o.BranchID, true); err != nil {
			return nil, err
		}
	}
	if why, ok := e.Fields[FieldPoint]; ok && why == "" {
		if e.Points, err = activePoints(ctx, a.DB, o.BranchID); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// activePoints are the store's pickup points a parcel can go to.
func activePoints(ctx context.Context, q Querier, branchID int64) ([]*ParcelPoint, error) {
	rows, err := q.Query(ctx, `SELECT `+pointCols+` FROM parcel_points WHERE branch_id=$1 AND active ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ParcelPoint{}
	for rows.Next() {
		p, err := scanPoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// peekOrder reads the order's state the way lockOrder does, without holding
// it: what can be changed is only a look.
func peekOrder(ctx context.Context, q Querier, id int64) (*lockedOrder, error) {
	var o lockedOrder
	err := q.QueryRow(ctx, `SELECT id, branch_id, service_type, acceptance_status, packing_status,
		fulfillment_status, payment_status, version, manifest_version, total, kind FROM orders WHERE id=$1`, id).
		Scan(&o.ID, &o.BranchID, &o.ServiceType, &o.Acceptance, &o.Packing, &o.Fulfillment, &o.Payment,
			&o.Version, &o.ManifestVersion, &o.Total, &o.Kind)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &o, err
}

// FieldChange is one field of a change: before and after. A time is RFC
// 3339, "" as soon as possible.
type FieldChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
	// Masked: the values are the customer's contacts, not shown to a key
	// without them.
	Masked bool `json:"masked,omitempty"`
}

var errEditClosed = func(field, why string) error {
	return ErrD(http.StatusConflict, "EDIT_CLOSED", "this can no longer be changed on the order",
		map[string]any{"field": field, "why": why})
}

// EditOrderDetails changes an order's details (§5): each field before its
// cut-off, the place within the order's delivery area. idemKey answers a
// change sent again with the order as it is.
func (a *App) EditOrderDetails(ctx context.Context, orderID int64, idemKey string, in OrderDetailsInput, actor Actor) (*Order, error) {
	if len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key is too long")
	}
	in.Reason, in.ReasonNote = strings.TrimSpace(in.Reason), strings.TrimSpace(in.ReasonNote)
	if !slices.Contains(ChangeReasons, in.Reason) {
		return nil, Err(http.StatusUnprocessableEntity, "REASON_REQUIRED", "say why the details are changed")
	}
	if utf8.RuneCountInString(in.ReasonNote) > 200 {
		return nil, ErrValidation("reason_note is too long")
	}
	if in.Reason == "other" && in.ReasonNote == "" {
		return nil, Err(http.StatusUnprocessableEntity, "REASON_REQUIRED", "say in a word why the details are changed")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		return idemOnce(ctx, tx, fmt.Sprintf("order-details:%d", orderID), idemKey, in, func() error {
			if err := checkVersion(o, in.ExpectedVersion); err != nil {
				return err
			}
			return a.editDetails(ctx, tx, o, in, actor, nil)
		})
	})
}

// OrderEditQuote is what a change would do (§6): the fields before and after
// and, when the place moves, its area and the money.
type OrderEditQuote struct {
	Changes []FieldChange `json:"changes"`
	Money   *EditMoney    `json:"money,omitempty"`
}

// EditMoney is the money of a new place, before and after (§6): the area,
// the delivery fee (typed or the area's) and what discounts take off it, the
// amount to pay, the area's minimum against the goods (GZ4: Short is what is
// missing), what is still to collect at the door, what goes back to the
// customer's store balance (P4) and what was paid in advance beyond the
// amount (P6).
type EditMoney struct {
	ZoneFrom     string `json:"zone_from"`
	ZoneTo       string `json:"zone_to"`
	FeeFrom      int64  `json:"fee_from"`
	FeeTo        int64  `json:"fee_to"`
	FeeTyped     bool   `json:"fee_typed"`
	FeeOffFrom   int64  `json:"fee_off_from"`
	FeeOffTo     int64  `json:"fee_off_to"`
	TotalFrom    int64  `json:"total_from"`
	TotalTo      int64  `json:"total_to"`
	MinOrder     int64  `json:"min_order"`
	Short        int64  `json:"short"`
	CollectFrom  int64  `json:"collect_from"`
	CollectTo    int64  `json:"collect_to"`
	CreditBack   int64  `json:"credit_back"`
	OverpaidFrom int64  `json:"overpaid_from"`
	OverpaidTo   int64  `json:"overpaid_to"`
	// CourierOverFrom, CourierOverTo: what the outside courier handed over
	// as it left beyond what the order comes to, to give back to the courier
	// once it delivered (PS12).
	CourierOverFrom int64  `json:"courier_over_from"`
	CourierOverTo   int64  `json:"courier_over_to"`
	Currency        string `json:"currency"`
}

// errQuoted ends a quote's transaction: nothing of it is kept.
var errQuoted = fmt.Errorf("quoted")

// QuoteOrderDetails is what EditOrderDetails would do with in, without doing
// it: the order is changed in a transaction that is rolled back.
func (a *App) QuoteOrderDetails(ctx context.Context, orderID int64, in OrderDetailsInput) (*OrderEditQuote, error) {
	q := &OrderEditQuote{Changes: []FieldChange{}}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if err := a.editDetails(ctx, tx, o, in, Actor{Type: "staff"}, q); err != nil {
			return err
		}
		return errQuoted
	})
	if err != nil && err != errQuoted {
		return nil, err
	}
	return q, nil
}

// paySide is what is still to collect on the order and what it took in
// advance beyond its amount (P1, P6).
func paySide(ctx context.Context, tx pgx.Tx, orderID int64) (collect, credit, overpaid int64, err error) {
	err = tx.QueryRow(ctx, `SELECT CASE WHEN o.payment_status = 'paid' THEN 0
			ELSE GREATEST(0, o.total - o.credit_paid - COALESCE(o.amount_received, 0)) END, o.credit_paid, `+overpaidSQL+`
		FROM orders o WHERE o.id=$1`, orderID).Scan(&collect, &credit, &overpaid)
	return
}

// courierOverOf is what the order's outside courier handed over as it left
// beyond what the order comes to now (PS12).
func courierOverOf(ctx context.Context, tx pgx.Tx, orderID int64) (over int64, err error) {
	err = tx.QueryRow(ctx, `SELECT `+courierOverSQL+` FROM orders o WHERE o.id=$1`, orderID).Scan(&over)
	return
}

// withFee is the order priced again at another delivery fee (GZ1): its own
// lines, dish promotions and checkout discount as they are; its promotion
// keeps what it took off the goods, and free delivery takes off the new fee
// whole (C3); a coupon takes off no more than it did (GZ3, Q8 A); a
// round-off stays (GZ5).
func (m *orderMoney) withFee(fee int64) (*priced, error) {
	mm := *m
	mm.DeliveryFee = fee
	var promo *Promotion
	var off Discount
	if mm.Promo != nil && mm.PromoAmount > 0 {
		promo, off = mm.Promo, promoOn(mm.Promo.Kind, mm.PromoAmount)
		if mm.Promo.Kind == "free_delivery" {
			off = Discount{Delivery: fee}
		}
	}
	in := mm.input(nil, mm.Dish, promo, off)
	if mm.AdjMode == "round" {
		in.Round = &Adjust{Mode: "round", Amount: mm.RoundOff}
	}
	return priceMoney(in)
}

func (a *App) editDetails(ctx context.Context, tx pgx.Tx, o *lockedOrder, in OrderDetailsInput, actor Actor, quote *OrderEditQuote) error {
	n, err := loadOrderNow(ctx, tx, o)
	if err != nil {
		return err
	}
	b := a.forCustomer(n.b)
	mapZone := b.ZoneMode == "map"
	win := n.window(mapZone)
	if win.Why != "" {
		return ErrD(http.StatusConflict, "EDIT_CLOSED", "this order's details cannot be changed", map[string]any{"why": win.Why})
	}
	if in.byCustomer {
		n.customerFields(win, mapZone)
	}
	var changes []FieldChange
	sets := []string{}
	args := []any{o.ID}
	put := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s=$%d", col, len(args)))
	}
	// text changes a field to the trimmed text, when it is another
	text := func(field string, v *string, limit int, col string) error {
		if v == nil {
			return nil
		}
		s := strings.TrimSpace(*v)
		if utf8.RuneCountInString(s) > limit {
			return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "text too long", map[string]any{"field": field})
		}
		if s == n.value(field) {
			return nil
		}
		if why := win.Fields[field]; why != "" {
			return errEditClosed(field, why)
		}
		changes = append(changes, FieldChange{Field: field, From: n.value(field), To: s})
		put(col, s)
		return nil
	}
	if err := text(FieldName, in.CustomerName, 80, "customer_name"); err != nil {
		return err
	}
	// numbers as they are kept; one without its code is of the store's country
	cc := ""
	if in.ContactPhone != nil || in.ContactWhatsapp != nil {
		var err error
		if cc, err = storeCountry(ctx, tx, o.BranchID); err != nil {
			return err
		}
	}
	if in.ContactPhone != nil {
		p, err := phoneOf(*in.ContactPhone, cc, phone.Contact)
		if err != nil {
			return err
		}
		if err := text(FieldPhone, &p, 20, "contact_phone"); err != nil {
			return err
		}
	}
	if in.ContactWhatsapp != nil && strings.TrimSpace(*in.ContactWhatsapp) != "" {
		p, err := phoneOf(*in.ContactWhatsapp, cc, phone.WhatsApp)
		if err != nil {
			return phoneField(err, "contact_whatsapp")
		}
		in.ContactWhatsapp = &p
	}
	for _, x := range []struct {
		field, col string
		v          *string
	}{{FieldWechat, "contact_wechat", in.ContactWechat}, {FieldTelegram, "contact_telegram", in.ContactTelegram},
		{FieldLine, "contact_line", in.ContactLine}, {FieldWhatsapp, "contact_whatsapp", in.ContactWhatsapp}} {
		if err := text(x.field, x.v, 100, x.col); err != nil {
			return err
		}
	}
	// the place: the line, its pin and the place it names, all together,
	// with its area and fee
	var moved *placeMove
	var fm *feeMove
	if in.AddressLine != nil {
		if moved, err = n.newPlace(ctx, tx, b, in, win); err != nil {
			return err
		}
		if moved != nil {
			if fm, err = n.feeFor(b, moved, in, win); err != nil {
				return err
			}
			changes = append(changes, FieldChange{Field: FieldAddress, From: n.address, To: moved.line})
			put("address_line", moved.line)
			put("place_name", moved.placeName)
			put("place_id", moved.placeID)
			put("dest_lat", moved.lat)
			put("dest_lng", moved.lng)
			put("pin_source", moved.pin)
			put("zone_distance_m", moved.distance)
			put("zone_id", fm.zoneID)
			put("zone_name", fm.zoneTo)
			// the photo of the door was of the old address; the customer's
			// own saved address brings its own (§7)
			put("address_id", in.addressID)
		}
	}
	if in.DeliveryFee != nil && fm == nil {
		return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "the delivery fee changes with the address only",
			map[string]any{"field": "delivery_fee"})
	}
	// a parcel's pickup point: another of the store's, no money (GZ11)
	var pointTo *int64
	if in.PointID != nil {
		why, has := win.Fields[FieldPoint]
		if !has {
			return errEditClosed(FieldPoint, "no_point")
		}
		if n.pointID == nil || *in.PointID != *n.pointID {
			if why != "" {
				return errEditClosed(FieldPoint, why)
			}
			var name string
			err := tx.QueryRow(ctx, `SELECT name FROM parcel_points WHERE id=$1 AND branch_id=$2 AND active`, *in.PointID,
				o.BranchID).Scan(&name)
			if isNoRows(err) {
				return ErrValidation("choose one of the pickup points")
			} else if err != nil {
				return err
			}
			changes = append(changes, FieldChange{Field: FieldPoint, From: n.pointName, To: name})
			pointTo = in.PointID
		}
	}
	if in.byCustomer && in.request == 0 && fm != nil && fm.zoneTo != fm.zoneFrom && n.subtotal < fm.minOrder {
		// the customer's own change meets the new area's minimum (GZ4);
		// staff may still say yes to a request that does not
		return ErrD(http.StatusUnprocessableEntity, "BELOW_MINIMUM", "order is below the minimum amount",
			map[string]any{"minimum": fm.minOrder, "subtotal": n.subtotal})
	}
	// the money of the new place (§6, §12): priced before anything is written
	var m *orderMoney
	var p *priced
	if fm.money() {
		switch {
		case in.NoMoney:
			return ErrD(http.StatusConflict, "ZONE_CHANGE",
				"this location is in another delivery area: changing the area changes the delivery fee",
				map[string]any{"zone": fm.zoneTo, "from": fm.zoneFrom})
		case n.adjMode == "set_total":
			// the amount to pay was typed (GZ5): take it off first
			return Err(http.StatusConflict, "SET_TOTAL", "the amount to pay was typed: take it off before the delivery fee changes")
		case n.paidAtDoor:
			// the rider took the money at the door (GZ7)
			return Err(http.StatusConflict, "COLLECTED", "the rider already took the money at the door")
		}
		if m, err = loadMoney(ctx, tx, o.ID); err != nil {
			return err
		}
		if p, err = m.withFee(fm.feeTo); err != nil {
			return err
		}
	}
	if in.ExpectedTotal != nil && quote == nil {
		total := o.Total
		if p != nil {
			total = p.Totals.Total
		}
		if *in.ExpectedTotal != total {
			return ErrD(http.StatusConflict, "QUOTE_CHANGED", "the order comes to another amount now",
				map[string]any{"expected_total": *in.ExpectedTotal, "total": total})
		}
	}
	if err := text(FieldUnit, in.AddressUnit, 100, "address_unit"); err != nil {
		return err
	}
	if err := text(FieldWayIn, in.AddressNote, 300, "address_note"); err != nil {
		return err
	}
	if err := text(FieldNote, in.Note, 300, "note"); err != nil {
		return err
	}
	if in.ScheduledFor != nil {
		at, err := n.newTime(*in.ScheduledFor)
		if err != nil {
			return err
		}
		if timeValue(at) != timeValue(n.scheduledFor) {
			if why := win.Fields[FieldTime]; why != "" {
				return errEditClosed(FieldTime, why)
			}
			if at != nil {
				if err := n.b.checkSchedule(time.Now(), *at); err != nil {
					return err
				}
			}
			changes = append(changes, FieldChange{Field: FieldTime, From: timeValue(n.scheduledFor), To: timeValue(at)})
			put("scheduled_for", at)
			if at == nil {
				sets = append(sets, "release_at=NULL")
			} else {
				put("release_at", at.Add(-time.Duration(n.b.PrepMinutes)*time.Minute))
				// the kitchen is told again when its time comes
				sets = append(sets, "release_notified=false")
			}
		}
	}
	if len(changes) == 0 {
		if quote != nil {
			return nil
		}
		return Err(http.StatusUnprocessableEntity, "NOTHING_CHANGED", "nothing was changed")
	}
	var collect0, credit0, over0, courier0 int64
	if fm != nil {
		if collect0, credit0, over0, err = paySide(ctx, tx, o.ID); err != nil {
			return err
		}
		if courier0, err = courierOverOf(ctx, tx, o.ID); err != nil {
			return err
		}
	}
	sets = append(sets, "details_changed_at=now()", "version=version+1", "updated_at=now()")
	if _, err := tx.Exec(ctx, `UPDATE orders SET `+strings.Join(sets, ", ")+` WHERE id=$1`, args...); err != nil {
		return wrap("change order details", err)
	}
	// a pre-order moved to another business day takes that day's number (docs/ORDER_SEQ_DESIGN.md §3.3)
	if slices.ContainsFunc(changes, func(c FieldChange) bool { return c.Field == FieldTime }) {
		if err := moveDaySeq(ctx, tx, n.b, o.ID); err != nil {
			return err
		}
	}
	if pointTo != nil {
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET point_id=$2 WHERE order_id=$1`, o.ID, *pointTo); err != nil {
			return err
		}
	}
	if quote != nil {
		quote.Changes = changes
		if fm == nil {
			return nil
		}
		em := &EditMoney{ZoneFrom: fm.zoneFrom, ZoneTo: fm.zoneTo, FeeFrom: fm.feeFrom, FeeTo: fm.feeTo, FeeTyped: fm.typed,
			TotalFrom: o.Total, TotalTo: o.Total, MinOrder: fm.minOrder, Short: max(0, fm.minOrder-n.subtotal),
			CollectFrom: collect0, CollectTo: collect0, OverpaidFrom: over0, OverpaidTo: over0,
			CourierOverFrom: courier0, CourierOverTo: courier0, Currency: n.currency}
		if p != nil {
			before, err := m.withFee(fm.feeFrom)
			if err != nil {
				return err
			}
			em.FeeOffFrom, em.FeeOffTo = before.Result.Totals.DeliveryDiscount, p.Result.Totals.DeliveryDiscount
			em.TotalTo = p.Totals.Total
			if err := saveMoney(ctx, tx, b, o.ID, p, false); err != nil {
				return err
			}
			var credit int64
			if em.CollectTo, credit, em.OverpaidTo, err = paySide(ctx, tx, o.ID); err != nil {
				return err
			}
			if em.CourierOverTo, err = courierOverOf(ctx, tx, o.ID); err != nil {
				return err
			}
			em.CreditBack = credit0 - credit
		} else if m, err := loadMoney(ctx, tx, o.ID); err != nil {
			return err
		} else if now, err := m.withFee(fm.feeFrom); err != nil {
			return err
		} else {
			em.FeeOffFrom, em.FeeOffTo = now.Result.Totals.DeliveryDiscount, now.Result.Totals.DeliveryDiscount
		}
		quote.Money = em
		return nil
	}
	if err := n.keepAddress(ctx, tx, changes, moved); err != nil {
		return err
	}
	// the rider on the order now, while it is theirs to carry
	var riderID int64
	if o.ServiceType == "delivery" {
		if err := tx.QueryRow(ctx, `SELECT COALESCE(max(rider_id), 0) FROM delivery_tasks WHERE order_id=$1
			AND status IN ('assigned', 'picked_up', 'arrived')`, o.ID).Scan(&riderID); err != nil {
			return err
		}
	}
	fields := make([]string, len(changes))
	for i, c := range changes {
		fields[i] = c.Field
	}
	told := n.customerID != nil || n.b.NotifySMS
	diff, _ := json.Marshal(changes)
	// the area and the money before and after, when the place moved
	var zoneFrom, zoneTo string
	var feeFrom, feeTo, totalFrom, totalTo *int64
	typed := false
	if fm != nil {
		zoneFrom, zoneTo = fm.zoneFrom, fm.zoneTo
	}
	if p != nil {
		feeFrom, feeTo, totalFrom, totalTo, typed = &fm.feeFrom, &fm.feeTo, &o.Total, &p.Totals.Total, fm.typed
	}
	// the customer's own change is theirs (no account of the store's), and
	// they are told only when the store said yes to their request
	event := "details_changed"
	var by *int64
	if in.byCustomer {
		event, told = "", false
		if in.request != 0 {
			event, told = "change_accepted", true
		}
	} else if actor.ID != 0 {
		by = &actor.ID
	}
	var changeID int64
	if err := tx.QueryRow(ctx, `INSERT INTO order_changes (order_id, branch_id, actor_type, actor_id, reason, reason_note, fields,
			rider_id, told_customer, zone_from, zone_to, fee_from, fee_to, total_from, total_to, fee_typed, request_id)
		VALUES ($1, $2, CASE WHEN $16 THEN 'customer' WHEN (SELECT kind FROM users WHERE id = $3) = 'api' THEN 'key' ELSE 'staff' END,
			$3, $4, $5, $6, NULLIF($7::bigint, 0), $8, $9, $10, $11, $12, $13, $14, $15, NULLIF($17::bigint, 0)) RETURNING id`,
		o.ID, o.BranchID, by, in.Reason, in.ReasonNote, diff, riderID, told, zoneFrom, zoneTo, feeFrom, feeTo,
		totalFrom, totalTo, typed, in.byCustomer, in.request).Scan(&changeID); err != nil {
		return wrap("write order change", err)
	}
	news := &orderNews{Fields: fields}
	detail := map[string]any{"fields": fields, "reason": in.Reason, "change_id": changeID}
	if in.request != 0 {
		detail["request_id"] = in.request
	}
	if p != nil {
		// the money moves with the place (GZ6): its own kind in the ledger
		if err := moneyEvent(ctx, tx, "address", changeID, actor); err != nil {
			return err
		}
		if err := saveMoney(ctx, tx, b, o.ID, p, false); err != nil {
			return err
		}
		news.Money = &orderNewsMoney{FeeFrom: fm.feeFrom, FeeTo: fm.feeTo, Total: p.Totals.Total, Currency: n.currency}
		detail["fee_from"], detail["fee_to"], detail["fee_typed"] = fm.feeFrom, fm.feeTo, fm.typed
		detail["total_before"], detail["total_after"] = o.Total, p.Totals.Total
	}
	if fm != nil && fm.zoneTo != fm.zoneFrom {
		detail["zone_from"], detail["zone_to"] = fm.zoneFrom, fm.zoneTo
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.details_changed", detail); err != nil {
		return err
	}
	if event != "" {
		if err := a.notifyCustomerWith(ctx, tx, o.ID, event, news); err != nil {
			return err
		}
	}
	if err := a.pushRiderChange(ctx, tx, riderID, o.ID, n.b, changes, p != nil); err != nil {
		return err
	}
	// a key's move of money counts against its cap for the day, last in
	// the transaction (KF6, GZ13): what the customer pays less, more
	// counting 0; a person or the customer is never counted
	if p != nil {
		if err := keyMoneyMove(ctx, tx, actor, o.BranchID, MoveAddress, o.Total-p.Totals.Total, o.ID, changeID); err != nil {
			return err
		}
	}
	ev := Event{BranchID: o.BranchID, OrderID: o.ID}
	if riderID != 0 {
		ev.RiderIDs = []int64{riderID}
	}
	return notify(ctx, tx, ev)
}

// placeMove is the order's new place.
type placeMove struct {
	line, placeName, placeID, pin string
	lat, lng                      *float64
	distance                      *int
	// zone is the new place's delivery area; nil outside every area (a
	// store that finds areas on the map), where staff type the fee (GZ9)
	zone *Zone
	// stays: the pin is the order's, outside every area as the order is
	// (only its words change): the fee it has stays
	stays bool
}

// newPlace is the place the input moves the order to, nil when it is the
// one it has, with its delivery area: from the pin where the store finds
// areas on the map, else the one picked (the order's when none is).
func (n *orderNow) newPlace(ctx context.Context, tx pgx.Tx, b *Branch, in OrderDetailsInput, win *OrderEdit) (*placeMove, error) {
	line := strings.TrimSpace(*in.AddressLine)
	if line == "" {
		return nil, Err(http.StatusUnprocessableEntity, "ADDRESS_REQUIRED", "an address is required")
	}
	if utf8.RuneCountInString(line) > 300 {
		return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "text too long", map[string]any{"field": FieldAddress})
	}
	if (in.Lat == nil) != (in.Lng == nil) || (in.Lat != nil && !validLatLng(LatLng{*in.Lat, *in.Lng})) {
		return nil, ErrValidation("invalid coordinates")
	}
	placeName, placeID, err := cleanPlace(line, in.PlaceName, in.PlaceID)
	if err != nil {
		return nil, err
	}
	m := &placeMove{line: line, placeName: placeName, placeID: placeID, lat: in.Lat, lng: in.Lng}
	if in.Lat != nil {
		m.pin = in.PinSource
		if m.pin == "" {
			m.pin = "staff"
		}
		if !slices.Contains(PinSources, m.pin) {
			return nil, ErrValidation("unknown pin_source")
		}
	}
	samePin := (m.lat == nil && n.lat == nil) || (m.lat != nil && n.lat != nil && *m.lat == *n.lat && *m.lng == *n.lng)
	sameZone := n.homeFee() || b.ZoneMode == "map" || in.ZoneID == nil || (n.zoneID != nil && *in.ZoneID == *n.zoneID)
	if line == n.address && samePin && placeName == n.placeName && sameZone {
		return nil, nil
	}
	if why := win.Fields[FieldAddress]; why != "" {
		return nil, errEditClosed(FieldAddress, why)
	}
	if n.homeFee() {
		// a parcel to the door or a home visit: on the map, in one of the
		// store's areas, at its fee (JY11, G7; findHome)
		if in.DeliveryFee != nil {
			return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "the fee follows the delivery area",
				map[string]any{"field": "delivery_fee"})
		}
		if m.lat == nil {
			return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "locate the address on the map")
		}
		loc, err := locate(ctx, tx, b, LatLng{*m.lat, *m.lng})
		if err != nil {
			return nil, err
		}
		if loc.Zone == nil {
			return nil, ErrD(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this address is outside the area the store comes to",
				map[string]any{"nearest": loc.Nearest})
		}
		m.zone = loc.Zone
		if loc.DistanceM > 0 {
			m.distance = &loc.DistanceM
		}
		return m, nil
	}
	if b.ZoneMode != "map" {
		// the store picks the area from a list: the one named, else the
		// order's own
		id := in.ZoneID
		if id == nil {
			id = n.zoneID
		}
		if id == nil {
			return m, nil
		}
		var z Zone
		err := tx.QueryRow(ctx, `SELECT id, name, name_en, fee, min_order FROM delivery_zones
			WHERE id=$1 AND branch_id=$2 AND (active OR id = $3)`, *id, b.ID, n.zoneID).Scan(&z.ID, &z.Name, &z.NameEn, &z.Fee, &z.MinOrder)
		if isNoRows(err) {
			return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this area is not served")
		} else if err != nil {
			return nil, err
		}
		m.zone = &z
		return m, nil
	}
	if m.lat == nil {
		return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "locate the delivery address on the map")
	}
	loc, err := locate(ctx, tx, b, LatLng{*m.lat, *m.lng})
	if err != nil {
		return nil, err
	}
	if loc.Zone == nil && in.DeliveryFee == nil && samePin && n.zoneID == nil && !win.FeeTyped {
		// the words of an address outside the areas change, the place
		// does not: the fee typed for it stays
		m.stays = true
		return m, nil
	}
	if loc.Zone == nil && in.DeliveryFee == nil {
		// staff may still deliver outside the areas, at a fee they type
		return nil, ErrD(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this location is outside the delivery area",
			map[string]any{"nearest": loc.Nearest, "fee_typed": true})
	}
	m.zone = loc.Zone
	if loc.DistanceM > 0 {
		m.distance = &loc.DistanceM
	}
	return m, nil
}

// feeMove is what a new place does to the order's money: its delivery area
// and fee before and after.
type feeMove struct {
	zoneFrom, zoneTo string
	zoneID           *int64
	feeFrom, feeTo   int64
	typed            bool
	minOrder         int64
}

// money says the fee changes, so the order is priced again (GZ2: the same
// fee moves nothing).
func (f *feeMove) money() bool { return f != nil && f.feeTo != f.feeFrom }

// feeFor is the fee at the new place (GZ1, GZ9): the area's, or typed by
// staff after the rider set off with the order or outside every area.
func (n *orderNow) feeFor(b *Branch, moved *placeMove, in OrderDetailsInput, win *OrderEdit) (*feeMove, error) {
	f := &feeMove{zoneFrom: n.zoneName, feeFrom: n.deliveryFee, minOrder: b.MinOrderAmount}
	if moved.zone != nil {
		f.zoneID, f.zoneTo, f.minOrder = &moved.zone.ID, moved.zone.Name, max(b.MinOrderAmount, moved.zone.MinOrder)
	} else if b.ZoneMode != "map" {
		// no area to pick from a list: it stays where it was
		f.zoneID, f.zoneTo = n.zoneID, n.zoneName
	}
	if n.o.Kind != KindGoods {
		// a minimum is the goods' (GZ4): a parcel or a visit has none
		f.minOrder = 0
	}
	if in.DeliveryFee != nil && (*in.DeliveryFee < 0 || *in.DeliveryFee > 100000000) {
		return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "invalid delivery fee", map[string]any{"field": "delivery_fee"})
	}
	if in.byCustomer && !moved.stays && (win.FeeTyped || (moved.zone == nil && b.ZoneMode == "map")) {
		// nobody types a fee for the customer's own change: the place is
		// one the store delivers to (§7)
		return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this location is outside the delivery area")
	}
	switch {
	case moved.stays:
		f.feeTo = n.deliveryFee
	case win.FeeTyped || (moved.zone == nil && b.ZoneMode == "map"):
		switch {
		case in.NoMoney && win.FeeTyped:
			// a key moves no money yet (§10): the place stays once the
			// rider has the order
			return nil, errEditClosed(FieldAddress, "picked_up")
		case in.NoMoney:
			return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this location is outside the delivery area")
		}
		if in.DeliveryFee == nil {
			return nil, ErrD(http.StatusUnprocessableEntity, "FEE_REQUIRED",
				"the rider has set off: type the delivery fee for the new address", map[string]any{"fee": n.deliveryFee})
		}
		f.feeTo, f.typed = *in.DeliveryFee, true
	case in.DeliveryFee != nil:
		return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "the delivery fee follows the delivery area",
			map[string]any{"field": "delivery_fee"})
	case moved.zone != nil && (n.zoneID == nil || moved.zone.ID != *n.zoneID):
		f.feeTo = moved.zone.Fee
	default:
		// the same area: the fee the order has, whatever the area costs now
		// (GZ2)
		f.feeTo = n.deliveryFee
	}
	return f, nil
}

// newTime reads the time asked for: "" as soon as possible.
func (n *orderNow) newTime(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "scheduled_for is not a time", map[string]any{"field": FieldTime})
	}
	return &t, nil
}

// keepAddress keeps a staff order's new address as the store's books keep
// one when the order is placed (§11): in the member's addresses, as the
// member's address when it was the order's, and with its pin in the
// platform's address book. A customer's own address book is never written.
func (n *orderNow) keepAddress(ctx context.Context, tx pgx.Tx, changes []FieldChange, moved *placeMove) error {
	if n.orderType != TypeStaff || n.memberID == nil || n.o.ServiceType != "delivery" || n.o.Kind != KindGoods {
		// a parcel's or a visit's address is kept as when it was placed:
		// on the order only
		return nil
	}
	m := &Member{ID: *n.memberID, AddressLine: n.address, AddressUnit: n.unit, AddressNote: n.wayIn, Lat: n.lat, Lng: n.lng,
		PlaceName: n.placeName, PlaceID: n.placeID}
	touched := false
	for _, c := range changes {
		switch c.Field {
		case FieldUnit:
			m.AddressUnit, touched = c.To, true
		case FieldWayIn:
			m.AddressNote, touched = c.To, true
		case FieldAddress:
			touched = true
		}
	}
	if !touched {
		return nil
	}
	if moved != nil {
		m.AddressLine, m.Lat, m.Lng, m.PlaceName, m.PlaceID, m.PinSource = moved.line, moved.lat, moved.lng, moved.placeName,
			moved.placeID, moved.pin
	} else {
		if err := tx.QueryRow(ctx, `SELECT pin_source FROM orders WHERE id=$1`, n.o.ID).Scan(&m.PinSource); err != nil {
			return err
		}
	}
	if err := keepMemberAddress(ctx, tx, m, true); err != nil {
		return err
	}
	// the member's address, when it was this order's, is the corrected one
	if _, err := tx.Exec(ctx, `UPDATE store_members SET address_line=$2, address_unit=$3, address_note=$4, lat=$5, lng=$6,
			place_name=$7, place_id=$8, pin_source=$9
		WHERE id=$1 AND lower(btrim(address_line)) = lower(btrim($10)) AND lower(btrim(address_unit)) = lower(btrim($11))`,
		m.ID, m.AddressLine, m.AddressUnit, m.AddressNote, m.Lat, m.Lng, m.PlaceName, m.PlaceID, m.PinSource,
		n.address, n.unit); err != nil {
		return err
	}
	if moved == nil {
		return nil
	}
	return rememberAddress(ctx, tx, n.b, m.AddressLine, m.AddressUnit, m.PlaceName, m.PlaceID, m.PinSource, m.Lat, m.Lng)
}

// pushRiderChange tells the order's rider what changed: the new values, on
// the order's number (the rider already has the customer's contacts).
func (a *App) pushRiderChange(ctx context.Context, tx pgx.Tx, riderID, orderID int64, b *Branch, changes []FieldChange, money bool) error {
	if riderID == 0 {
		return nil
	}
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_devices WHERE user_id=$1)`, riderID).Scan(&has); err != nil || !has {
		return err
	}
	var no, brand, currency string
	if err := tx.QueryRow(ctx, `SELECT o.public_no,
			CASE WHEN (SELECT count(*) FROM brands x WHERE x.branch_id=o.branch_id) > 1 THEN o.brand_name ELSE '' END,
			o.currency FROM orders o WHERE o.id=$1`, orderID).Scan(&no, &brand, &currency); err != nil {
		return err
	}
	// the rider has not typed the digits yet: that it changed, not to what
	// (docs/RIDER_VERIFY_DESIGN.md §3.2)
	locked, err := riderLocked(ctx, tx, orderID, riderID)
	if err != nil {
		return err
	}
	title := "sys.push.rider.details_changed"
	var collect int64
	if money {
		// what to take at the door now, as the rider's page has it (GZ9, LQ3)
		var err error
		if collect, err = cashDoorDue(ctx, tx, orderID); err != nil {
			return err
		}
		if short, err := tenderShort(ctx, tx, orderID, collect); err != nil {
			return err
		} else if short {
			title = "sys.push.rider.tender_short" // LQ7, LQ-S9
		}
	}
	parts := []string{strings.TrimSpace(brand + " " + no)}
	for _, c := range changes {
		v := c.To
		if c.Field == FieldTime || c.Field == FieldDeliverBy {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				v = t.In(b.location()).Format("01-02 15:04")
			}
		} else if locked {
			continue
		}
		if v != "" {
			parts = append(parts, v)
		}
	}
	if money {
		// what to take at the door now (GZ9): the money moved with the place
		parts = append(parts, "💵 "+fmtMoney(collect, currency))
	}
	body := strings.Join(parts, " · ")
	if r := []rune(body); len(r) > 160 {
		body = string(r[:159]) + "…"
	}
	return enqueue(ctx, tx, "push", pushJob{UserID: riderID, Message: PushMessage{
		TitleKey: title, Body: body, Tag: fmt.Sprintf("order-%d", orderID), URL: "/work"}})
}

// OrderChanged is the order's latest change of its details (§5.3): when,
// which fields and, for the store and the rider, before and after; how many
// changes there were; whether the rider on the order then saw it.
type OrderChanged struct {
	ID          int64         `json:"id"`
	At          time.Time     `json:"at"`
	Count       int           `json:"count"`
	Fields      []string      `json:"fields"`
	Diff        []FieldChange `json:"diff,omitempty"`
	RiderID     int64         `json:"rider_id,omitempty"`
	RiderSeenAt *time.Time    `json:"rider_seen_at"`
	// Money is the delivery fee and the amount to pay before and after,
	// when the change moved them (GZ6): the rider collects the new amount.
	Money *ChangeMoney `json:"money,omitempty"`
	// Amount is a discount given after the rider set off: what is left to
	// take at the door and the amount to pay before and after, and why
	// (docs/CASH_CHANGE_DESIGN.md §4.3).
	Amount *ChangeAmount `json:"amount,omitempty"`
	// Parts is how many of all the changes touched each card of the store's
	// order details (docs/ORDER_EDIT_POPUP_DESIGN.md Q5): its 已改 n 次.
	Parts ChangeParts `json:"parts"`
}

// ChangeParts counts an order's changes by the card they touched: the place
// (address, unit, way in, pickup point), the person (name, phone, chat
// accounts), the order (note, time). A change of several counts on each; a
// discount at the door (FieldAmount) counts on none.
type ChangeParts struct {
	Place   int `json:"place"`
	Contact int `json:"contact"`
	Order   int `json:"order"`
}

// the fields of each part, as jsonpath filters on order_changes.fields
const (
	partPlace   = `$[*] ? (@.field == "address_line" || @.field == "address_unit" || @.field == "address_note" || @.field == "parcel_point")`
	partContact = `$[*] ? (@.field == "customer_name" || @.field starts with "contact_")`
	partOrder   = `$[*] ? (@.field == "note" || @.field == "scheduled_for")`
)

// OrderOldAddress is the address before the latest change of the order's
// place or unit (brian 2026-12-16: every order whose address changed shows
// the old one). RiderID is set when a rider had the order then: the change
// is marked out, and the rider has to say they saw it (RiderSeenAt).
type OrderOldAddress struct {
	Line        string     `json:"line"`
	Unit        string     `json:"unit"`
	At          time.Time  `json:"at"`
	RiderID     int64      `json:"rider_id,omitempty"`
	RiderSeenAt *time.Time `json:"rider_seen_at"`
}

// OrderNoteChange is the order's note before and after its latest change.
type OrderNoteChange struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
}

// loadChanged puts each changed order's latest change on it, the address
// before its latest change of address and the note's latest change.
func loadChanged(ctx context.Context, q Querier, byID map[int64]*Order) error {
	var ids []int64
	for id, o := range byID {
		if o.DetailsChangedAt != nil {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (order_id) order_id, id, created_at, fields, COALESCE(rider_id, 0), rider_seen_at,
			count(*) OVER (PARTITION BY order_id), fee_from, fee_to, total_from, total_to, fee_typed,
			count(*) FILTER (WHERE actor_type = 'customer') OVER (PARTITION BY order_id), reason, reason_note,
			count(*) FILTER (WHERE fields @? $2::jsonpath) OVER (PARTITION BY order_id),
			count(*) FILTER (WHERE fields @? $3::jsonpath) OVER (PARTITION BY order_id),
			count(*) FILTER (WHERE fields @? $4::jsonpath) OVER (PARTITION BY order_id)
		FROM order_changes WHERE order_id = ANY($1) ORDER BY order_id, id DESC`, ids, partPlace, partContact, partOrder)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID int64
		var raw []byte
		c := &OrderChanged{}
		var feeFrom, feeTo, totalFrom, totalTo *int64
		var typed bool
		var mine int
		var reason, note string
		if err := rows.Scan(&orderID, &c.ID, &c.At, &raw, &c.RiderID, &c.RiderSeenAt, &c.Count, &feeFrom, &feeTo, &totalFrom,
			&totalTo, &typed, &mine, &reason, &note, &c.Parts.Place, &c.Parts.Contact, &c.Parts.Order); err != nil {
			return err
		}
		byID[orderID].CustomerEdits = mine
		if feeFrom != nil {
			c.Money = &ChangeMoney{FeeFrom: *feeFrom, FeeTo: *feeTo, FeeTyped: typed, TotalFrom: *totalFrom, TotalTo: *totalTo}
		}
		if reason == "discount" {
			c.Amount = amountChange(raw, totalFrom, totalTo, note)
		}
		_ = json.Unmarshal(raw, &c.Diff)
		c.Fields = make([]string, len(c.Diff))
		for i, d := range c.Diff {
			c.Fields[i] = d.Field
		}
		byID[orderID].Changed = c
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	// the parts the latest change of address left alone are as they are now:
	// no later change touched them
	rows, err = q.Query(ctx, `SELECT DISTINCT ON (order_id) order_id, created_at, fields, COALESCE(rider_id, 0), rider_seen_at
		FROM order_changes WHERE order_id = ANY($1)
			AND (fields @> '[{"field": "address_line"}]' OR fields @> '[{"field": "address_unit"}]')
		ORDER BY order_id, id DESC`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID int64
		var raw []byte
		var diff []FieldChange
		old := &OrderOldAddress{}
		if err := rows.Scan(&orderID, &old.At, &raw, &old.RiderID, &old.RiderSeenAt); err != nil {
			return err
		}
		_ = json.Unmarshal(raw, &diff)
		o := byID[orderID]
		old.Line, old.Unit = o.AddressLine, o.AddressUnit
		for _, d := range diff {
			switch d.Field {
			case FieldAddress:
				old.Line = d.From
			case FieldUnit:
				old.Unit = d.From
			}
		}
		o.OldAddress = old
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	// the note's latest change, whatever changed after it (备注已改)
	rows, err = q.Query(ctx, `SELECT DISTINCT ON (order_id) order_id, created_at, fields
		FROM order_changes WHERE order_id = ANY($1) AND fields @> '[{"field": "note"}]'
		ORDER BY order_id, id DESC`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID int64
		var raw []byte
		var diff []FieldChange
		nc := &OrderNoteChange{}
		if err := rows.Scan(&orderID, &nc.At, &raw); err != nil {
			return err
		}
		_ = json.Unmarshal(raw, &diff)
		for _, d := range diff {
			if d.Field == FieldNote {
				nc.From, nc.To = d.From, d.To
			}
		}
		byID[orderID].NoteChange = nc
	}
	return rows.Err()
}

// RiderChangesSeen notes that the rider opened the task after the store
// changed the order's details: the desk sees when (§5.3).
func (a *App) RiderChangesSeen(ctx context.Context, taskID, riderID int64) (*Order, error) {
	var orderID, branchID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT order_id, branch_id FROM delivery_tasks WHERE id=$1 AND rider_id=$2 AND status <> 'cancelled'`,
			taskID, riderID).Scan(&orderID, &branchID)
		if isNoRows(err) {
			return Err(http.StatusNotFound, "NOT_ASSIGNED", "this delivery is not assigned to you")
		} else if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE order_changes SET rider_seen_at=now()
			WHERE order_id=$1 AND rider_id=$2 AND rider_seen_at IS NULL`, orderID, riderID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	return loadOrder(ctx, a.DB, orderID)
}

// OrderChange is a change of the order's details as the change log shows it.
type OrderChange struct {
	ID int64 `json:"id"`
	// ByType: staff, key (an API key) or customer.
	ByType       string        `json:"by_type"`
	Reason       string        `json:"reason"`
	ReasonNote   string        `json:"reason_note"`
	Fields       []FieldChange `json:"fields"`
	Rider        string        `json:"rider"`
	RiderSeenAt  *time.Time    `json:"rider_seen_at"`
	ToldCustomer bool          `json:"told_customer"`
	// ZoneFrom and ZoneTo are the delivery area before and after when the
	// place moved to another; Money the fee and the amount to pay before and
	// after when it moved them (§6).
	ZoneFrom string       `json:"zone_from,omitempty"`
	ZoneTo   string       `json:"zone_to,omitempty"`
	Money    *ChangeMoney `json:"money,omitempty"`
	// Amount is a discount given after the rider set off
	// (docs/CASH_CHANGE_DESIGN.md §4.3).
	Amount *ChangeAmount `json:"amount,omitempty"`
}

// ChangeMoney is the money a change of place moved: the delivery fee (typed
// by staff or the area's) and the amount to pay, before and after.
type ChangeMoney struct {
	FeeFrom   int64 `json:"fee_from"`
	FeeTo     int64 `json:"fee_to"`
	FeeTyped  bool  `json:"fee_typed"`
	TotalFrom int64 `json:"total_from"`
	TotalTo   int64 `json:"total_to"`
}

// OrderLogEntry is one line of an order's change log (§5.4): a change of
// its details, or what the order's audit log has (accepted, a rider
// assigned, dishes added or returned, a discount at checkout, a booking
// moved, a table changed …).
type OrderLogEntry struct {
	At time.Time `json:"at"`
	// Action is order.details_changed for a change of the details, else the
	// audit log's action.
	Action string `json:"action"`
	// ByType: staff, key, customer, rider or system; By their name, Role
	// the staff role they had then.
	ByType string `json:"by_type"`
	By     string `json:"by"`
	Role   string `json:"role,omitempty"`
	// Rider is the rider an assignment names.
	Rider  string         `json:"rider,omitempty"`
	Detail map[string]any `json:"detail,omitempty"`
	Change *OrderChange   `json:"change,omitempty"`
	id     int64
}

// OrderChangeLog lists everything done to the order, newest first.
func (a *App) OrderChangeLog(ctx context.Context, orderID int64) ([]OrderLogEntry, error) {
	out := []OrderLogEntry{}
	// a delivery platform's change of its own order (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §6) is by the platform, by name
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.created_at, c.actor_type, CASE WHEN c.actor_type = 'platform' THEN COALESCE((SELECT d.name
				FROM platform_pushes pp JOIN delivery_platforms d ON d.id = pp.platform_id WHERE pp.order_id = c.order_id), '')
				ELSE COALESCE(u.display_name, '') END,
			COALESCE((SELECT role FROM user_branch_roles r WHERE r.user_id = c.actor_id AND r.branch_id = c.branch_id), ''),
			c.reason, c.reason_note, c.fields, COALESCE((SELECT x.display_name FROM users x WHERE x.id = c.rider_id), ''),
			c.rider_seen_at, c.told_customer, c.zone_from, c.zone_to, c.fee_from, c.fee_to, c.total_from, c.total_to, c.fee_typed
		FROM order_changes c LEFT JOIN users u ON u.id = c.actor_id WHERE c.order_id=$1`, orderID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e OrderLogEntry
		ch := &OrderChange{}
		var raw []byte
		var feeFrom, feeTo, totalFrom, totalTo *int64
		var typed bool
		if err := rows.Scan(&ch.ID, &e.At, &ch.ByType, &e.By, &e.Role, &ch.Reason, &ch.ReasonNote, &raw, &ch.Rider,
			&ch.RiderSeenAt, &ch.ToldCustomer, &ch.ZoneFrom, &ch.ZoneTo, &feeFrom, &feeTo, &totalFrom, &totalTo, &typed); err != nil {
			rows.Close()
			return nil, err
		}
		if ch.ZoneFrom == ch.ZoneTo {
			ch.ZoneFrom, ch.ZoneTo = "", ""
		}
		if feeFrom != nil {
			ch.Money = &ChangeMoney{FeeFrom: *feeFrom, FeeTo: *feeTo, FeeTyped: typed, TotalFrom: *totalFrom, TotalTo: *totalTo}
		}
		_ = json.Unmarshal(raw, &ch.Fields)
		e.Action, e.ByType, e.Change, e.id = "order.details_changed", ch.ByType, ch, ch.ID
		if ch.Reason == "discount" {
			// a discount after the rider set off: its own line, not a change of the details
			ch.Amount = amountChange(raw, totalFrom, totalTo, ch.ReasonNote)
			e.Action = "order.amount_changed"
		}
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the audit log's own line of each change is the change above (a
	// discount after the rider set off too)
	rows, err = a.DB.Query(ctx, `SELECT l.id, l.created_at, l.action, l.actor_type, COALESCE(u.kind, ''),
			COALESCE(u.display_name, ''), COALESCE(l.actor_role, ''), l.detail,
			COALESCE((SELECT x.display_name FROM users x WHERE jsonb_typeof(l.detail->'rider_id') = 'number'
				AND x.id = (l.detail->>'rider_id')::bigint), '')
		FROM audit_logs l LEFT JOIN users u ON u.id = l.actor_id
		WHERE l.order_id=$1 AND l.action <> 'order.details_changed' AND NOT (l.action = 'order.adjusted' AND l.detail ? 'change_id')`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e OrderLogEntry
		var kind string
		var raw []byte
		if err := rows.Scan(&e.id, &e.At, &e.Action, &e.ByType, &kind, &e.By, &e.Role, &raw, &e.Rider); err != nil {
			return nil, err
		}
		if kind == "api" {
			e.ByType = "key"
		}
		if e.ByType == "customer" {
			// the customer's own name stays on the order
			e.By = ""
		}
		_ = json.Unmarshal(raw, &e.Detail)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].id > out[j].id
	})
	return out, nil
}
