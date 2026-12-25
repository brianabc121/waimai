package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform changes where an order the store delivers goes
// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §6, batch 3, rule KF11):
// PATCH /platform/v1/orders/{no}/delivery, until the order is delivered. It
// is written down with the order's other changes (order_changes, only ever
// added to), so the desk, the order's details and the rider's task show the
// address before, and a rider who has the order is pushed and says they saw
// it, as for a change the store made itself (docs/ORDER_EDIT_DESIGN.md §5.3;
// brian 2026-12-16). The delivery fee follows the platform alone: a new fee
// when it gives one, with what its customer paid then; otherwise the fee
// stays, wherever the new address is (Q7). Staff still cannot change a
// platform's order themselves.

// FieldDeliverBy is when the platform promised its customer the order: a
// field only a platform's change touches.
const FieldDeliverBy = "deliver_by"

// FieldFee is the delivery fee, in cents: the one field of a platform's
// change that moves the fee and nothing else (a change of the address
// carries the fee it moved beside its fields, as the store's own do).
const FieldFee = "delivery_fee"

// ReasonPlatform is why a platform's change was made: the platform said so
// (its own words are the change's reason_note).
const ReasonPlatform = "platform"

// PushDeliveryChange is what a platform changes of a delivery: a part left
// out stays as it is.
type PushDeliveryChange struct {
	Address   *PushAddressChange   `json:"address"`
	Recipient *PushRecipientChange `json:"recipient"`
	// Fee is the delivery fee its customer pays now, CustomerPaid what they
	// paid in all then: a new fee comes with it (KF11, KF3).
	Fee          *int64 `json:"fee"`
	CustomerPaid *int64 `json:"customer_paid"`
	// DeliverBy is when the customer was promised the order now (RFC 3339);
	// "" takes the promise off. Until the kitchen starts.
	DeliverBy  *string    `json:"deliver_by"`
	Reason     string     `json:"reason"`
	OccurredAt *time.Time `json:"occurred_at"`
}

// PushAddressChange is the new place: a new line comes with its own point
// (none: the rider goes by the words, the old point is not the new place's).
type PushAddressChange struct {
	Line *string  `json:"line"`
	Unit *string  `json:"unit"`
	Note *string  `json:"note"`
	Lat  *float64 `json:"lat"`
	Lng  *float64 `json:"lng"`
}

// PushRecipientChange is who receives it now: a new number comes with its
// own extension (none: it has none).
type PushRecipientChange struct {
	Name     *string `json:"name"`
	Phone    *string `json:"phone"`
	PhonePin *string `json:"phone_pin"`
}

// check puts the change in shape, field by field.
func (in *PushDeliveryChange) check() error {
	var err error
	if in.Reason, err = pushText(in.Reason, 180, "reason"); err != nil {
		return err
	}
	trim := func(v *string, max int, field string) error {
		if v == nil {
			return nil
		}
		s, err := pushText(*v, max, field)
		*v = s
		return err
	}
	if a := in.Address; a != nil {
		if err := trim(a.Line, 200, "address.line"); err != nil {
			return err
		}
		if a.Line != nil && *a.Line == "" {
			return OpenFieldError("address.line", "where the store delivers the order to")
		}
		if err := trim(a.Unit, 60, "address.unit"); err != nil {
			return err
		}
		if err := trim(a.Note, 200, "address.note"); err != nil {
			return err
		}
		if (a.Lat == nil) != (a.Lng == nil) {
			return OpenFieldError("address.lat", "lat and lng together, or neither")
		}
		if a.Lat != nil && (*a.Lat < -90 || *a.Lat > 90 || *a.Lng < -180 || *a.Lng > 180 || (*a.Lat == 0 && *a.Lng == 0)) {
			return OpenFieldError("address.lat", "the point of the address: lat -90 to 90, lng -180 to 180")
		}
	}
	if r := in.Recipient; r != nil {
		if err := trim(r.Name, 60, "recipient.name"); err != nil {
			return err
		}
		if r.Phone != nil {
			// the number as it came, as when it was pushed
			p := truncRunes(strings.TrimSpace(*r.Phone), 40)
			if p == "" {
				return OpenFieldError("recipient.phone", "the number the store's rider calls")
			}
			r.Phone = &p
		}
		if err := trim(r.PhonePin, 12, "recipient.phone_pin"); err != nil {
			return err
		}
	}
	if in.Fee != nil && (*in.Fee < 0 || *in.Fee > 100_000_000) {
		return OpenFieldError("fee", "what the customer pays for the delivery now, in cents: 0 for none")
	}
	if in.CustomerPaid != nil && (*in.CustomerPaid < 0 || *in.CustomerPaid > 10_000_000_000) {
		return OpenFieldError("customer_paid", "what the customer paid in all, in cents")
	}
	if in.DeliverBy != nil {
		s := strings.TrimSpace(*in.DeliverBy)
		if s != "" {
			if _, err := time.Parse(time.RFC3339, s); err != nil {
				return OpenFieldError("deliver_by", "a time (RFC 3339), or \"\" for none")
			}
		}
		in.DeliverBy = &s
	}
	if in.Address == nil && in.Recipient == nil && in.Fee == nil && in.CustomerPaid == nil && in.DeliverBy == nil {
		return OpenFieldError("address", "say what changes: address, recipient, fee, customer_paid or deliver_by")
	}
	return nil
}

// phoneWithPin is a number and its extension as a change writes them down.
func phoneWithPin(phone, pin string) string {
	if pin == "" {
		return phone
	}
	return phone + " #" + pin
}

// PushChangeDelivery changes the delivery of an order the store delivers
// itself, as its platform says (§6). An order the platform's rider or the
// customer comes for: 409 NOT_STORE_DELIVERY. Delivered, or called off: 409
// EDIT_CLOSED. A change older than one already made is ignored (they may
// arrive out of order), one that changes nothing answers the order as it is.
func (a *App) PushChangeDelivery(ctx context.Context, p *OpenPartner, no PushRef, in PushDeliveryChange, raw []byte) (*PushResult, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	id, err := pushOrderOf(ctx, a.DB, p, no)
	if err != nil {
		return nil, err
	}
	at := time.Now()
	if in.OccurredAt != nil && !in.OccurredAt.After(at.Add(pushClockSkew)) {
		at = *in.OccurredAt
	}
	ignored := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		ignored, err = a.changePushDelivery(ctx, tx, p, id, in, raw, at)
		return err
	})
	if err != nil {
		return nil, err
	}
	r, err := a.pushResult(ctx, a.DB, p, id)
	if err != nil {
		return nil, err
	}
	r.Ignored = ignored
	return r, nil
}

// changePushDelivery makes a platform's change of a delivery (said at at) on
// the order; ignored says a later change was made already.
func (a *App) changePushDelivery(ctx context.Context, tx pgx.Tx, p *OpenPartner, id int64, in PushDeliveryChange, raw []byte,
	at time.Time) (ignored bool, err error) {
	actor := partnerActor(p)
	o, err := lockOrder(ctx, tx, id)
	if err != nil {
		return false, err
	}
	b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, o.BranchID))
	if err != nil {
		return false, err
	}
	var pickup, name, phoneRaw, pin, line, unit, note, zoneName, currency string
	var lat, lng *float64
	var closed, cooking bool
	var fee, paid, ours int64
	var deliverBy, last *time.Time
	if err := tx.QueryRow(ctx, `SELECT o.platform_pickup, o.customer_name, o.customer_phone_raw, o.contact_pin, o.address_line,
			o.address_unit, o.address_note, o.dest_lat, o.dest_lng, o.zone_name, o.currency, o.closed_at IS NOT NULL,
			EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id AND i.needs_prep AND i.prep_status IN ('preparing', 'ready')),
			o.delivery_fee, pp.platform_paid, pp.our_total, pp.deliver_by,
			(SELECT max(c.occurred_at) FROM platform_push_changes c WHERE c.order_id = o.id AND c.kind = 'delivery' AND c.outcome IN ('applied', 'same'))
		FROM orders o JOIN platform_pushes pp ON pp.order_id = o.id WHERE o.id=$1 FOR UPDATE OF pp`, id).
		Scan(&pickup, &name, &phoneRaw, &pin, &line, &unit, &note, &lat, &lng, &zoneName, &currency, &closed, &cooking,
			&fee, &paid, &ours, &deliverBy, &last); err != nil {
		return false, err
	}
	if pickup != PickupStore {
		return false, Err(http.StatusConflict, "NOT_STORE_DELIVERY", "the store does not deliver this order: its address is your rider's or your customer's")
	}
	switch {
	case o.Acceptance != "pending" && o.Acceptance != "accepted", o.Fulfillment == "delivery_failed" && closed:
		return false, ErrD(http.StatusConflict, "EDIT_CLOSED", "this order's delivery can no longer be changed", map[string]any{"why": "closed"})
	case o.Fulfillment == "delivered":
		return false, ErrD(http.StatusConflict, "EDIT_CLOSED", "this order's delivery can no longer be changed", map[string]any{"why": "delivered"})
	}
	// what the platform sent, kept as it came (sealed, 30 days)
	keep := func(outcome string, changeID *int64) error {
		var cid int64
		if err := tx.QueryRow(ctx, `INSERT INTO platform_push_changes (order_id, partner_id, branch_id, kind, occurred_at, outcome,
				change_id, reason, fee, paid) VALUES ($1, $2, $3, 'delivery', $4, $5, $6, $7, $8, $9) RETURNING id`,
			id, p.ID, o.BranchID, at, outcome, changeID, in.Reason, in.Fee, in.CustomerPaid).Scan(&cid); err != nil {
			return wrap("keep the platform's change", err)
		}
		if len(raw) == 0 {
			return nil
		}
		body, err := a.seal(ctx, "platform_push", pushChangeWhat(cid), raw)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE platform_push_changes SET body=$2 WHERE id=$1`, cid, body)
		return err
	}
	if last != nil && at.Before(*last) {
		ignored = true
		return true, keep("ignored", nil)
	}

	var changes []FieldChange
	sets := []string{}
	args := []any{id}
	put := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s=$%d", col, len(args)))
	}
	text := func(field, col, now string, v *string) {
		if v == nil || *v == now {
			return
		}
		changes = append(changes, FieldChange{Field: field, From: now, To: *v})
		put(col, *v)
	}
	if r := in.Recipient; r != nil {
		text(FieldName, "customer_name", name, r.Name)
		// the number and its extension are one thing to the rider: a new
		// number has the extension that came with it, or none
		newPhone, newPin := phoneRaw, pin
		if r.Phone != nil {
			newPhone, newPin = *r.Phone, ""
		}
		if r.PhonePin != nil {
			newPin = *r.PhonePin
		}
		if newPhone != phoneRaw || newPin != pin {
			changes = append(changes, FieldChange{Field: FieldPhone, From: phoneWithPin(phoneRaw, pin), To: phoneWithPin(newPhone, newPin)})
			put("customer_phone_raw", newPhone)
			put("contact_phone", keptPhone(newPhone, b.CountryCode))
			put("contact_pin", newPin)
		}
	}
	moved := false
	if ad := in.Address; ad != nil {
		// a new line's point is the one that came with it (none: the
		// rider goes by the words, the old point was the old place's);
		// a point alone puts the same words elsewhere on the map
		lineChanged := ad.Line != nil && *ad.Line != line
		newLat, newLng := lat, lng
		if lineChanged || ad.Lat != nil {
			newLat, newLng = ad.Lat, ad.Lng
		}
		samePin := (newLat == nil && lat == nil) || (newLat != nil && lat != nil && *newLat == *lat && *newLng == *lng)
		if lineChanged {
			changes = append(changes, FieldChange{Field: FieldAddress, From: line, To: *ad.Line})
			put("address_line", *ad.Line)
			// the place the old line named is not this one's
			put("place_name", "")
			put("place_id", "")
			moved = true
		} else if !samePin {
			// the same words, pinned elsewhere: the address moved all the same
			changes = append(changes, FieldChange{Field: FieldAddress, From: line, To: line})
			moved = true
		}
		if moved {
			// in which of the store's areas it lies now, for the desk's
			// colours and minutes; outside every one it is delivered
			// all the same (Q4), at the fee the platform says (Q7)
			d, err := pushDelivery(ctx, tx, b, &PushDelivery{Address: PushAddress{Lat: newLat, Lng: newLng}, Fee: &fee})
			if err != nil {
				return false, err
			}
			put("dest_lat", newLat)
			put("dest_lng", newLng)
			put("pin_source", "")
			put("zone_id", d.ZoneID)
			put("zone_name", d.ZoneName)
			put("zone_distance_m", d.ZoneDistanceM)
			zoneName = d.ZoneName
		}
		text(FieldUnit, "address_unit", unit, ad.Unit)
		text(FieldWayIn, "address_note", note, ad.Note)
	}
	var by *time.Time
	byChanged := false
	if in.DeliverBy != nil {
		if *in.DeliverBy != "" {
			t, _ := time.Parse(time.RFC3339, *in.DeliverBy)
			by = &t
		}
		if timeValue(by) != timeValue(deliverBy) {
			if cooking || o.Packing == "packed" || (o.Fulfillment != "none" && o.Fulfillment != "awaiting_handoff") {
				// the kitchen made it for the time it knew (§6)
				return false, errEditClosed(FieldDeliverBy, "kitchen_started")
			}
			changes = append(changes, FieldChange{Field: FieldDeliverBy, From: timeValue(deliverBy), To: timeValue(by)})
			byChanged = true
		}
	}
	// the money (KF11): the fee the platform gives now, nothing else
	feeTo := fee
	if in.Fee != nil {
		feeTo = *in.Fee
	}
	if feeTo != fee && in.CustomerPaid == nil {
		return false, OpenFieldError("customer_paid", "a new fee comes with what the customer paid in all")
	}
	if len(changes) == 0 && feeTo == fee && (in.CustomerPaid == nil || *in.CustomerPaid == paid) {
		return false, keep("same", nil)
	}
	var pr *priced
	if feeTo != fee {
		m, err := loadMoney(ctx, tx, id)
		if err != nil {
			return false, err
		}
		if pr, err = m.withFee(feeTo); err != nil {
			return false, err
		}
	}
	// the store's rider on the order now, while it is theirs to carry
	var riderID int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(rider_id), 0) FROM delivery_tasks WHERE order_id=$1
		AND status IN ('assigned', 'picked_up', 'arrived')`, id).Scan(&riderID); err != nil {
		return false, err
	}
	var changeID *int64
	if len(changes) > 0 || pr != nil {
		tell := riderID
		if len(changes) == 0 {
			// the fee alone is nothing for the rider, who collects none
			// of it: it is theirs only while an earlier change still
			// waits for them, which this one, the latest, must not hide
			changes = append(changes, FieldChange{Field: FieldFee, From: fmt.Sprint(fee), To: fmt.Sprint(feeTo)})
			var waits bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM order_changes WHERE order_id=$1 AND rider_id=$2
				AND rider_seen_at IS NULL)`, id, riderID).Scan(&waits); err != nil {
				return false, err
			}
			if !waits {
				riderID = 0
			}
			tell = 0
		}
		sets = append(sets, "details_changed_at=now()", "version=version+1", "updated_at=now()")
		if _, err := tx.Exec(ctx, `UPDATE orders SET `+strings.Join(sets, ", ")+` WHERE id=$1`, args...); err != nil {
			return false, wrap("change the delivery", err)
		}
		if byChanged {
			if _, err := tx.Exec(ctx, `UPDATE platform_pushes SET deliver_by=$2 WHERE order_id=$1`, id, by); err != nil {
				return false, err
			}
		}
		diff, _ := json.Marshal(changes)
		var feeFrom, feeNow, totalFrom, totalTo *int64
		if pr != nil {
			feeFrom, feeNow, totalFrom, totalTo = &fee, &feeTo, &o.Total, &pr.Totals.Total
		}
		var cid int64
		if err := tx.QueryRow(ctx, `INSERT INTO order_changes (order_id, branch_id, actor_type, reason, reason_note, fields, rider_id,
				zone_from, zone_to, fee_from, fee_to, total_from, total_to)
			VALUES ($1, $2, 'platform', $3, $4, $5, NULLIF($6::bigint, 0), '', '', $7, $8, $9, $10) RETURNING id`,
			id, o.BranchID, ReasonPlatform, in.Reason, diff, riderID, feeFrom, feeNow, totalFrom, totalTo).Scan(&cid); err != nil {
			return false, wrap("write the platform's change", err)
		}
		changeID = &cid
		fields := make([]string, len(changes))
		for i, c := range changes {
			fields[i] = c.Field
		}
		detail := map[string]any{"fields": fields, "reason": ReasonPlatform, "change_id": cid, "partner_id": p.ID, "partner": p.Name}
		if pr != nil {
			// the money moves with the place (GZ6): its own kind in the ledger
			if err := moneyEvent(ctx, tx, "address", cid, actor); err != nil {
				return false, err
			}
			if err := saveMoney(ctx, tx, b, id, pr, false); err != nil {
				return false, err
			}
			detail["fee_from"], detail["fee_to"] = fee, feeTo
			detail["total_before"], detail["total_after"] = o.Total, pr.Totals.Total
		}
		if err := audit(ctx, tx, o.BranchID, id, actor, "order.details_changed", detail); err != nil {
			return false, err
		}
		if err := a.pushRiderChange(ctx, tx, tell, id, b, changes, false); err != nil {
			return false, err
		}
	}
	// what the platform says its customer paid now against what the
	// order comes to for it (KF3): the order as it was pushed, with the
	// fee as it is now. Lines the store took off since are the store's
	// to settle, as before.
	oursTo, paidTo := ours+feeTo-fee, paid
	if in.CustomerPaid != nil {
		paidTo = *in.CustomerPaid
	}
	if oursTo != ours || paidTo != paid {
		check := "ok"
		if oursTo != paidTo {
			check = "mismatch"
		}
		if _, err := tx.Exec(ctx, `UPDATE platform_pushes SET our_total=$2, platform_paid=$3, amount_check=$4, delivery_fee=$5
			WHERE order_id=$1`, id, oursTo, paidTo, check, feeTo); err != nil {
			return false, wrap("check the platform's amount again", err)
		}
	}
	if err := keep("applied", changeID); err != nil {
		return false, err
	}
	ev := Event{BranchID: o.BranchID, OrderID: id}
	if riderID != 0 {
		ev.RiderIDs = []int64{riderID}
	}
	return false, notify(ctx, tx, ev)
}

func pushChangeWhat(id int64) string {
	return fmt.Sprintf("platform_push_changes.body:%d", id)
}
