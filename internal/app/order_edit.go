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
)

// Changing an order's details after it was placed (docs/ORDER_EDIT_DESIGN.md),
// batch 1: staff change who to reach, the unit and the way in, the place
// within the same delivery area, the note and the time, each until its own
// cut-off (§4). Nothing of the money moves: another delivery area, which
// changes the delivery fee, is batch 2. The order's account and member stay
// (Q2). Each change is written down (order_changes, only ever added to) with
// why; the rider on the order is pushed, the customer is told which fields
// changed but never their values (Q7).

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

// OrderDetailsInput is a change of an order's details: a field left out
// stays as it is.
type OrderDetailsInput struct {
	CustomerName    *string `json:"customer_name"`
	ContactPhone    *string `json:"contact_phone"`
	ContactWechat   *string `json:"contact_wechat"`
	ContactTelegram *string `json:"contact_telegram"`
	ContactLine     *string `json:"contact_line"`
	ContactWhatsapp *string `json:"contact_whatsapp"`
	// AddressLine is another place in the same delivery area: Lat and Lng its
	// pin (a store that finds the area on the map needs it), PlaceName and
	// PlaceID the place it names, PinSource who put the pin (PinSources).
	AddressLine *string  `json:"address_line"`
	PlaceName   string   `json:"place_name"`
	PlaceID     string   `json:"place_id"`
	Lat         *float64 `json:"lat"`
	Lng         *float64 `json:"lng"`
	PinSource   string   `json:"pin_source"`
	AddressUnit *string  `json:"address_unit"`
	AddressNote *string  `json:"address_note"`
	Note        *string  `json:"note"`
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
	add(FieldNote, in.Note != nil)
	add(FieldTime, in.ScheduledFor != nil)
	return out
}

// OrderEdit says what of an order's details can be changed now (§4).
type OrderEdit struct {
	// Why is set when nothing can: platform (the platform's order), dine_in
	// (tables are moved instead), parcel (batch 2), closed.
	Why string `json:"why,omitempty"`
	// Fields gives each field "" when it can be changed, otherwise why not:
	// delivered, picked_up (the rider or the customer has it), packed,
	// kitchen_started, service_started, departed (the home visit is on its
	// way), not_delivery (no address on this order), no_zone (the order is
	// outside the delivery areas: another area is batch 2), failed (a new
	// address after a failed delivery is batch 2), scheduling_off (the store
	// takes no orders for later), use_move (a booking is moved instead),
	// not_yet (a home visit's address: batch 2).
	Fields map[string]string `json:"fields"`
	// MapZone: the store finds the delivery area from the pin, so a new
	// address needs one in the order's area (ZoneName).
	MapZone  bool   `json:"map_zone"`
	ZoneName string `json:"zone_name"`
	// ContactFields are the other ways to reach a customer the store asks
	// for, with any the order already has.
	ContactFields []string `json:"contact_fields"`
	// Slots are the times the order can be moved to.
	Slots []time.Time `json:"slots"`
	// Reasons are why a change can be made (ChangeReasons).
	Reasons []string `json:"reasons"`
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
			EXISTS (SELECT 1 FROM service_trips t WHERE t.order_id = o.id AND t.departed_at IS NOT NULL)
		FROM orders o WHERE o.id=$1`, o.ID).Scan(&n.orderType, &n.serviceStatus, &n.closed, &n.name, &n.phone, &n.wechat,
		&n.telegram, &n.line, &n.whatsapp, &n.address, &n.placeName, &n.placeID, &n.unit, &n.wayIn, &n.note, &n.lat, &n.lng,
		&n.zoneID, &n.zoneName, &n.scheduledFor, &n.memberID, &n.customerID, &n.kitchenStarted, &n.departed)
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
	e := &OrderEdit{Fields: map[string]string{}, MapZone: mapZone, ZoneName: n.zoneName, Reasons: ChangeReasons}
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
	case o.Kind == KindParcel:
		e.Why = "parcel"
	case o.Acceptance != "pending" && o.Acceptance != "accepted",
		o.Kind == KindService && slices.Contains([]string{"done", "cancelled", "no_show"}, n.serviceStatus),
		o.Fulfillment == "delivery_failed" && n.closed:
		e.Why = "closed"
	}
	if e.Why != "" {
		all(e.Why)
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
			// the unit and the way in until someone sets off; the address
			// itself changes the visit's fee (batch 2)
			switch {
			case started != "":
				set(started, FieldUnit, FieldWayIn)
			case n.departed:
				set("departed", FieldUnit, FieldWayIn)
			default:
				set("", FieldUnit, FieldWayIn)
			}
			set("not_yet", FieldAddress)
		} else {
			set("not_delivery", FieldAddress, FieldUnit, FieldWayIn)
		}
		return e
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
		set(gone, FieldUnit, FieldWayIn)
		switch {
		case o.Fulfillment == "delivery_failed":
			set("failed", FieldAddress)
		case o.Fulfillment != "none" && o.Fulfillment != "awaiting_handoff":
			// the rider took it (Q4)
			set("picked_up", FieldAddress)
		case mapZone && n.zoneID == nil:
			set("no_zone", FieldAddress)
		default:
			set("", FieldAddress)
		}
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
	return e, nil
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
			return a.editDetails(ctx, tx, o, in, actor)
		})
	})
}

func (a *App) editDetails(ctx context.Context, tx pgx.Tx, o *lockedOrder, in OrderDetailsInput, actor Actor) error {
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
	if in.ContactPhone != nil {
		p := memberPhone(*in.ContactPhone)
		if !memberPhoneRe.MatchString(p) {
			return Err(http.StatusUnprocessableEntity, "PHONE_REQUIRED", "a phone number is required")
		}
		if err := text(FieldPhone, &p, 20, "contact_phone"); err != nil {
			return err
		}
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
	// the place: the line, its pin and the place it names, all together
	var moved *placeMove
	if in.AddressLine != nil {
		if moved, err = n.newPlace(ctx, tx, b, in, win); err != nil {
			return err
		}
		if moved != nil {
			changes = append(changes, FieldChange{Field: FieldAddress, From: n.address, To: moved.line})
			put("address_line", moved.line)
			put("place_name", moved.placeName)
			put("place_id", moved.placeID)
			put("dest_lat", moved.lat)
			put("dest_lng", moved.lng)
			put("pin_source", moved.pin)
			put("zone_distance_m", moved.distance)
			// the photo of the door was of the old address
			sets = append(sets, "address_id=NULL")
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
		return Err(http.StatusUnprocessableEntity, "NOTHING_CHANGED", "nothing was changed")
	}
	sets = append(sets, "details_changed_at=now()", "version=version+1", "updated_at=now()")
	if _, err := tx.Exec(ctx, `UPDATE orders SET `+strings.Join(sets, ", ")+` WHERE id=$1`, args...); err != nil {
		return wrap("change order details", err)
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
	var changeID int64
	if err := tx.QueryRow(ctx, `INSERT INTO order_changes (order_id, branch_id, actor_type, actor_id, reason, reason_note, fields,
			rider_id, told_customer)
		VALUES ($1, $2, CASE WHEN (SELECT kind FROM users WHERE id = $3) = 'api' THEN 'key' ELSE 'staff' END, $3, $4, $5, $6,
			NULLIF($7::bigint, 0), $8) RETURNING id`,
		o.ID, o.BranchID, actor.ID, in.Reason, in.ReasonNote, diff, riderID, told).Scan(&changeID); err != nil {
		return wrap("write order change", err)
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "order.details_changed",
		map[string]any{"fields": fields, "reason": in.Reason, "change_id": changeID}); err != nil {
		return err
	}
	if err := a.notifyCustomerWith(ctx, tx, o.ID, "details_changed", &orderNews{Fields: fields}); err != nil {
		return err
	}
	if err := a.pushRiderChange(ctx, tx, riderID, o.ID, n.b, changes); err != nil {
		return err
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
}

// newPlace is the place the input moves the order to, nil when it is the
// one it has: in the order's delivery area, where the store finds areas on
// the map (Q4); another area changes the fee (batch 2, ZONE_CHANGE).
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
	if line == n.address && samePin && placeName == n.placeName {
		return nil, nil
	}
	if why := win.Fields[FieldAddress]; why != "" {
		return nil, errEditClosed(FieldAddress, why)
	}
	if b.ZoneMode != "map" {
		// the store picked the area from a list: the order stays in it
		return m, nil
	}
	if m.lat == nil {
		return nil, Err(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "locate the delivery address on the map")
	}
	loc, err := locate(ctx, tx, b, LatLng{*m.lat, *m.lng})
	if err != nil {
		return nil, err
	}
	if loc.Zone == nil {
		return nil, ErrD(http.StatusUnprocessableEntity, "OUT_OF_ZONE", "this location is outside the delivery area",
			map[string]any{"nearest": loc.Nearest})
	}
	if n.zoneID == nil || loc.Zone.ID != *n.zoneID {
		return nil, ErrD(http.StatusConflict, "ZONE_CHANGE",
			"this location is in another delivery area: changing the area changes the delivery fee",
			map[string]any{"zone": loc.Zone.Name, "zone_en": loc.Zone.NameEn, "from": n.zoneName})
	}
	if loc.DistanceM > 0 {
		m.distance = &loc.DistanceM
	}
	return m, nil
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
	if n.orderType != TypeStaff || n.memberID == nil || n.o.ServiceType != "delivery" {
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
func (a *App) pushRiderChange(ctx context.Context, tx pgx.Tx, riderID, orderID int64, b *Branch, changes []FieldChange) error {
	if riderID == 0 {
		return nil
	}
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_devices WHERE user_id=$1)`, riderID).Scan(&has); err != nil || !has {
		return err
	}
	var no, brand string
	if err := tx.QueryRow(ctx, `SELECT o.public_no,
			CASE WHEN (SELECT count(*) FROM brands x WHERE x.branch_id=o.branch_id) > 1 THEN o.brand_name ELSE '' END
		FROM orders o WHERE o.id=$1`, orderID).Scan(&no, &brand); err != nil {
		return err
	}
	parts := []string{strings.TrimSpace(brand + " " + no)}
	for _, c := range changes {
		v := c.To
		if c.Field == FieldTime {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				v = t.In(b.location()).Format("01-02 15:04")
			}
		}
		if v != "" {
			parts = append(parts, v)
		}
	}
	body := strings.Join(parts, " · ")
	if r := []rune(body); len(r) > 160 {
		body = string(r[:159]) + "…"
	}
	return enqueue(ctx, tx, "push", pushJob{UserID: riderID, Message: PushMessage{
		TitleKey: "sys.push.rider.details_changed", Body: body, Tag: fmt.Sprintf("order-%d", orderID), URL: "/work"}})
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
}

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

// loadChanged puts each changed order's latest change on it, and the address
// before its latest change of address.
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
			count(*) OVER (PARTITION BY order_id)
		FROM order_changes WHERE order_id = ANY($1) ORDER BY order_id, id DESC`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID int64
		var raw []byte
		c := &OrderChanged{}
		if err := rows.Scan(&orderID, &c.ID, &c.At, &raw, &c.RiderID, &c.RiderSeenAt, &c.Count); err != nil {
			return err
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
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.created_at, c.actor_type, COALESCE(u.display_name, ''),
			COALESCE((SELECT role FROM user_branch_roles r WHERE r.user_id = c.actor_id AND r.branch_id = c.branch_id), ''),
			c.reason, c.reason_note, c.fields, COALESCE((SELECT x.display_name FROM users x WHERE x.id = c.rider_id), ''),
			c.rider_seen_at, c.told_customer
		FROM order_changes c LEFT JOIN users u ON u.id = c.actor_id WHERE c.order_id=$1`, orderID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var e OrderLogEntry
		ch := &OrderChange{}
		var raw []byte
		if err := rows.Scan(&ch.ID, &e.At, &ch.ByType, &e.By, &e.Role, &ch.Reason, &ch.ReasonNote, &raw, &ch.Rider,
			&ch.RiderSeenAt, &ch.ToldCustomer); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(raw, &ch.Fields)
		e.Action, e.ByType, e.Change, e.id = "order.details_changed", ch.ByType, ch, ch.ID
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the audit log's own line of each change is the change above
	rows, err = a.DB.Query(ctx, `SELECT l.id, l.created_at, l.action, l.actor_type, COALESCE(u.kind, ''),
			COALESCE(u.display_name, ''), COALESCE(l.actor_role, ''), l.detail,
			COALESCE((SELECT x.display_name FROM users x WHERE jsonb_typeof(l.detail->'rider_id') = 'number'
				AND x.id = (l.detail->>'rider_id')::bigint), '')
		FROM audit_logs l LEFT JOIN users u ON u.id = l.actor_id
		WHERE l.order_id=$1 AND l.action <> 'order.details_changed'`, orderID)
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
