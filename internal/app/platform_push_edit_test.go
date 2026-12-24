package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform changes the delivery of an order the store delivers
// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §6, rule KF11, sample KF-S11).

// platformChanges is the order's changes the platform made, oldest first.
type platformChange struct {
	id                                 int64
	fields                             []app.FieldChange
	riderID                            *int64
	seen                               *time.Time
	feeFrom, feeTo, totalFrom, totalTo *int64
	note                               string
}

func platformChanges(t *testing.T, orderID int64) []platformChange {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT id, fields, rider_id, rider_seen_at, fee_from, fee_to, total_from,
		total_to, reason_note FROM order_changes WHERE order_id=$1 AND actor_type='platform' AND reason='platform' ORDER BY id`, orderID)
	noErr(t, err)
	defer rows.Close()
	var out []platformChange
	for rows.Next() {
		var c platformChange
		var raw []byte
		noErr(t, rows.Scan(&c.id, &raw, &c.riderID, &c.seen, &c.feeFrom, &c.feeTo, &c.totalFrom, &c.totalTo, &c.note))
		noErr(t, json.Unmarshal(raw, &c.fields))
		out = append(out, c)
	}
	noErr(t, rows.Err())
	return out
}

func changeOf(c platformChange, field string) (from, to string, ok bool) {
	for _, f := range c.fields {
		if f.Field == field {
			return f.From, f.To, true
		}
	}
	return "", "", false
}

func wantClosed(t *testing.T, err error, why string) {
	t.Helper()
	var ae *app.Error
	if !errors.As(err, &ae) || ae.Code != "EDIT_CLOSED" {
		t.Fatalf("want EDIT_CLOSED (%s), got %v", why, err)
	}
	if d, _ := ae.Details.(map[string]any); d["why"] != why {
		t.Fatalf("EDIT_CLOSED why %v, want %s", ae.Details, why)
	}
}

// KF-S11 on KF-S9's order, KF11: the unit and the number before a rider has
// it, the promise until the kitchen starts, then another address with
// another fee once the rider has left; a fee alone; what the customer paid
// said again; nothing once delivered; who received it hidden after 30 days.
func TestPlatformChangeDelivery(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "auto")
	f.storeDelivers(t)
	moneyKey(t, f.s.branchID, 100000) // the store's own system listens: its events are written
	no := uniq("KN-")
	r, err := a.PushOrder(ctx, p, f.kfs9(no), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "KF-S11 推单（KF-S9）", id)
	ref := app.PushRef{No: no}
	t0 := time.Now().Add(-10 * time.Minute).Truncate(time.Second)

	// nothing said, or said badly
	for field, in := range map[string]app.PushDeliveryChange{
		"address":         {Reason: "顾客改了"},
		"address.line":    {Address: &app.PushAddressChange{Line: sp(" ")}},
		"address.lat":     {Address: &app.PushAddressChange{Lat: f64p(14.5)}},
		"recipient.phone": {Recipient: &app.PushRecipientChange{Phone: sp("")}},
		"fee":             {Fee: i64p(-1), CustomerPaid: i64p(1)},
		"deliver_by":      {DeliverBy: sp("tomorrow")},
		// a new fee comes with what the customer paid
		"customer_paid": {Fee: i64p(6900)},
	} {
		_, err := a.PushChangeDelivery(ctx, p, ref, in, nil)
		var ae *app.Error
		if !errors.As(err, &ae) || ae.Code != "VALIDATION" {
			t.Fatalf("%s: %v", field, err)
		}
		if d, _ := ae.Details.(map[string]any); d["field"] != field {
			t.Fatalf("%s: said %v", field, ae.Details)
		}
	}

	// before anyone has it: the unit, the way in, the number with another
	// extension. No money moves: 329.00 still, payout 289.00
	r, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{
		Address:   &app.PushAddressChange{Unit: sp("15C"), Note: sp("后门进")},
		Recipient: &app.PushRecipientChange{Phone: sp("+63 2 8888 0199"), PhonePin: sp("7001")},
		Reason:    "顾客在平台改了门牌", OccurredAt: &t0}, []byte(`{"address":{"unit":"15C"}}`))
	noErr(t, err)
	checked(t, "KF-S11 派骑手前改门牌和电话", id)
	if r.Ignored || r.Total != 32900 || r.Payout != 28900 || r.AmountCheck != "ok" || r.Delivery.Fee != 4900 ||
		r.Delivery.ChangedAt == nil || !r.Delivery.ChangedAt.Equal(t0) {
		t.Fatalf("the unit changed: %+v", r)
	}
	var line, unit, note, raw, contact, pin string
	var lat *float64
	read := func() {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT address_line, address_unit, address_note, customer_phone_raw, contact_phone, contact_pin,
			dest_lat FROM orders WHERE id=$1`, id).Scan(&line, &unit, &note, &raw, &contact, &pin, &lat))
	}
	read()
	if line != "Ayala Ave 6789, Makati" || unit != "15C" || note != "后门进" || raw != "+63 2 8888 0199" || contact != "+63288880199" ||
		pin != "7001" || lat == nil {
		t.Fatalf("kept: %q %q %q raw %q contact %q pin %q", line, unit, note, raw, contact, pin)
	}
	cs := platformChanges(t, id)
	if len(cs) != 1 || cs[0].riderID != nil || cs[0].feeTo != nil || cs[0].note != "顾客在平台改了门牌" {
		t.Fatalf("written down: %+v", cs)
	}
	if from, to, ok := changeOf(cs[0], app.FieldPhone); !ok || from != "+63 2 8888 0142 #5521" || to != "+63 2 8888 0199 #7001" {
		t.Fatalf("the number written down: %q → %q", from, to)
	}
	if from, to, ok := changeOf(cs[0], app.FieldUnit); !ok || from != "12F-B" || to != "15C" {
		t.Fatalf("the unit written down: %q → %q", from, to)
	}
	// what came is kept as it came, sealed
	var kept int
	var sealed bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), bool_and(body IS NOT NULL AND position('15C'::bytea in body) = 0)
		FROM platform_push_changes WHERE order_id=$1 AND outcome='applied'`, id).Scan(&kept, &sealed))
	if kept != 1 || !sealed {
		t.Fatalf("kept %d changes as they came, sealed %v", kept, sealed)
	}

	// the platform's people read it back as it came
	d, err := a.AdminPushDetail(ctx, app.AdminActor{ID: 1}, id)
	noErr(t, err)
	if len(d.Changes) != 1 || d.Changes[0].Outcome != "applied" || string(d.Changes[0].Body) != `{"address":{"unit":"15C"}}` ||
		d.Changes[0].Reason != "顾客在平台改了门牌" || !d.Changes[0].OccurredAt.Equal(t0) {
		t.Fatalf("read back by the platform's people: %+v", d.Changes)
	}
	// the same again changes nothing; an older one is ignored
	r, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{Address: &app.PushAddressChange{Unit: sp("15C")}, OccurredAt: &t0}, nil)
	noErr(t, err)
	if r.Ignored || len(platformChanges(t, id)) != 1 {
		t.Fatalf("the same again: %+v", r)
	}
	older := t0.Add(-time.Minute)
	r, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{Address: &app.PushAddressChange{Unit: sp("9Z")}, OccurredAt: &older}, nil)
	noErr(t, err)
	read()
	if !r.Ignored || unit != "15C" || len(platformChanges(t, id)) != 1 {
		t.Fatalf("an older change: ignored %v unit %q", r.Ignored, unit)
	}
	d, err = a.AdminPushDetail(ctx, app.AdminActor{ID: 1}, id)
	noErr(t, err)
	if len(d.Changes) != 3 || d.Changes[1].Outcome != "same" || d.Changes[2].Outcome != "ignored" {
		t.Fatalf("all three kept: %+v", d.Changes)
	}

	// the promise moves until the kitchen starts
	by := time.Now().Add(80 * time.Minute).Truncate(time.Second)
	r, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{DeliverBy: sp(by.Format(time.RFC3339))}, nil)
	noErr(t, err)
	if r.Delivery.DeliverBy == nil || !r.Delivery.DeliverBy.Equal(by) {
		t.Fatalf("the promise: %+v", r.Delivery)
	}
	checked(t, "KF-S11 改答应的时间", id)

	// packed, given to a rider, taken out
	o, err := a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, id, f.s.rider1, f.s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, f.s.rider1)
	noErr(t, err)
	checked(t, "KF-S11 骑手取餐", id)
	_, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{DeliverBy: sp("")}, nil)
	wantClosed(t, err, "kitchen_started")

	// KF-S11 by hand: the rider has left; another address, the fee 49.00 →
	// 69.00, the customer paid 349.00. To pay 330.00 − 30.00 − 20.00 + 69.00
	// = 349.00; the tax stays 32.14 (the fee carries none); the platform
	// owes 349.00 + 20.00 = 369.00; the commission stays 20% × 300.00 =
	// 60.00 (KF9); payout 369.00 − 60.00 = 309.00
	r, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{
		Address: &app.PushAddressChange{Line: sp("Paseo de Roxas 8747"), Unit: sp("3F")},
		Fee:     i64p(6900), CustomerPaid: i64p(34900), Reason: "顾客在平台改了地址"}, nil)
	noErr(t, err)
	checked(t, "KF-S11 骑手出发后改地址，配送费 69", id)
	if r.Total != 34900 || r.OurTotal != 34900 || r.PlatformPaid != 34900 || r.AmountCheck != "ok" || r.Commission != 6000 ||
		r.Payout != 30900 || r.Delivery.Fee != 6900 || r.Status != "delivering" {
		t.Fatalf("KF-S11: %+v", r)
	}
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.Subtotal != 33000 || o.Totals.DeliveryFee != 6900 || o.Totals.TaxAmount != 3214 || o.Totals.Total != 34900 ||
		o.Platform.Receivable != 36900 || o.Platform.Payout != 30900 {
		t.Fatalf("KF-S11 order: %+v %+v", o.Totals, o.Platform)
	}
	read()
	// the new line came without a point: the old place's is not kept
	if line != "Paseo de Roxas 8747" || unit != "3F" || lat != nil {
		t.Fatalf("the new address: %q %q point %v", line, unit, lat)
	}
	cs = platformChanges(t, id)
	last := cs[len(cs)-1]
	if last.riderID == nil || *last.riderID != f.s.rider1 || last.seen != nil || last.feeFrom == nil || *last.feeFrom != 4900 ||
		*last.feeTo != 6900 || *last.totalFrom != 32900 || *last.totalTo != 34900 {
		t.Fatalf("KF-S11 written down: %+v", last)
	}
	// the desk and the rider see the address before, marked out until the
	// rider says they saw it
	if o.OldAddress == nil || o.OldAddress.Line != "Ayala Ave 6789, Makati" || o.OldAddress.Unit != "15C" ||
		o.OldAddress.RiderID != f.s.rider1 || o.OldAddress.RiderSeenAt != nil {
		t.Fatalf("the address before: %+v", o.OldAddress)
	}
	// its line in the ledger is the change's (GZ6)
	var ledger int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM order_money_events WHERE order_id=$1 AND kind='address' AND ref_id=$2
		AND total = 34900 AND delta_total = 2000`, id, last.id).Scan(&ledger))
	if ledger != 1 {
		t.Fatalf("%d lines in the ledger for the change", ledger)
	}
	// staff still cannot change the platform's order themselves
	_, err = a.EditOrderDetails(ctx, id, uniq("k"), app.OrderDetailsInput{AddressUnit: sp("4F"), Reason: "call"}, f.s.staff)
	wantClosed(t, err, "platform")

	// the fee alone, 69.00 → 59.00, and the platform says its customer paid
	// 340.00: we come to 330.00 − 30.00 − 20.00 + 59.00 = 339.00, so the
	// amounts are apart by 1.00; payout 339.00 + 20.00 − 60.00 = 299.00
	r, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{Fee: i64p(5900), CustomerPaid: i64p(34000), Reason: "配送费调整"}, nil)
	noErr(t, err)
	checked(t, "KF-S11 只改配送费，金额不符", id)
	if r.Total != 33900 || r.OurTotal != 33900 || r.PlatformPaid != 34000 || r.AmountCheck != "mismatch" || r.Difference != -100 ||
		r.Payout != 29900 || r.Delivery.Fee != 5900 {
		t.Fatalf("the fee alone: %+v", r)
	}
	cs = platformChanges(t, id)
	last = cs[len(cs)-1]
	// the fee alone is not the rider's to mind, but the address before it
	// still waits for them: the latest change must not hide that
	if from, to, ok := changeOf(last, app.FieldFee); !ok || from != "6900" || to != "5900" || len(last.fields) != 1 ||
		last.riderID == nil || *last.riderID != f.s.rider1 || last.seen != nil {
		t.Fatalf("the fee alone written down: %+v", last)
	}
	o, err = a.RiderChangesSeen(ctx, o.Delivery.ID, f.s.rider1)
	noErr(t, err)
	if o.OldAddress == nil || o.OldAddress.RiderSeenAt == nil || o.Changed == nil || o.Changed.RiderSeenAt == nil {
		t.Fatalf("the rider saw it: %+v %+v", o.OldAddress, o.Changed)
	}
	// the store's own systems hear of each change, with the names of what
	// changed, and of the amounts being apart
	var heard, apart int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE type='order.details_changed'),
		count(*) FILTER (WHERE type='order.amount_mismatch' AND (previous->>'platform_paid')::bigint = 34000
			AND (previous->>'our_total')::bigint = 33900)
		FROM open_events WHERE object_id=$1 AND object_kind='order'`, id).Scan(&heard, &apart))
	if heard != len(cs) || apart != 1 {
		t.Fatalf("the store heard of %d changes of %d, and %d times that the amounts are apart", heard, len(cs), apart)
	}
	// it says again what the customer paid: 339.00, the same as ours
	r, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{CustomerPaid: i64p(33900)}, nil)
	noErr(t, err)
	checked(t, "KF-S11 平台重报实付", id)
	if r.AmountCheck != "ok" || r.PlatformPaid != 33900 || r.Total != 33900 || len(platformChanges(t, id)) != len(cs) {
		t.Fatalf("paid said again: %+v", r)
	}

	// KF3 and KF11 catch amounts nobody moved
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET our_total = our_total + 100, platform_paid = platform_paid + 100 WHERE order_id=$1`, id)
	noErr(t, err)
	problems, err := a.CheckOrderMoney(ctx, id)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE platform_pushes SET our_total = our_total - 100, platform_paid = platform_paid - 100 WHERE order_id=$1`, id)
	noErr(t, err)
	if !hasProblem(problems, "KF3 ") {
		t.Fatalf("our total moved by nobody gave %v, want KF3", problems)
	}
	_, err = a.DB.Exec(ctx, `UPDATE orders SET delivery_fee = delivery_fee + 100 WHERE id=$1`, id)
	noErr(t, err)
	problems, err = a.CheckOrderMoney(ctx, id)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET delivery_fee = delivery_fee - 100 WHERE id=$1`, id)
	noErr(t, err)
	if !hasProblem(problems, "KF11 ") || !hasProblem(problems, "KF8 ") {
		t.Fatalf("a fee moved by nobody gave %v, want KF8 and KF11", problems)
	}
	checked(t, "KF-S11 改回", id)

	// delivered: nothing changes any more
	_, err = a.RiderDeliver(ctx, o.Delivery.ID, f.s.rider1, 0)
	noErr(t, err)
	checked(t, "KF-S11 送达", id)
	_, err = a.PushChangeDelivery(ctx, p, ref, app.PushDeliveryChange{Address: &app.PushAddressChange{Unit: sp("5F")}}, nil)
	wantClosed(t, err, "delivered")

	// the accounts with the platform: it owes 339.00 + 20.00 = 359.00, of
	// which 59.00 is the delivery fee; payout 299.00
	manila, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	today := time.Now().In(manila).Format("2006-01-02")
	rc, err := a.Reconciliation(ctx, f.s.branchID, nil, today, today)
	noErr(t, err)
	if len(rc.Platforms) != 1 || rc.Platforms[0].Receivable != 35900 || rc.Platforms[0].DeliveryFee != 5900 ||
		rc.Platforms[0].Commission != 6000 || rc.Platforms[0].Payout != 29900 {
		t.Fatalf("the accounts with the platform: %+v", rc.Platforms)
	}

	// 30 days on, who received it is hidden in the changes too: the number,
	// the unit, the way in; the street stays
	_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - interval '31 days', closed_at = now() - interval '31 days' WHERE id=$1`, id)
	noErr(t, err)
	_, err = a.MaskPushContacts(ctx)
	noErr(t, err)
	cs = platformChanges(t, id)
	if from, to, _ := changeOf(cs[0], app.FieldPhone); from != "" || to != "" {
		t.Fatalf("the number in the change after 30 days: %q → %q", from, to)
	}
	if from, to, _ := changeOf(cs[0], app.FieldUnit); from != "" || to != "" {
		t.Fatalf("the unit in the change after 30 days: %q → %q", from, to)
	}
	var streets int
	for _, c := range cs {
		if from, to, ok := changeOf(c, app.FieldAddress); ok && from == "Ayala Ave 6789, Makati" && to == "Paseo de Roxas 8747" {
			streets++
		}
	}
	if streets != 1 {
		t.Fatalf("the street in the changes after 30 days: %+v", cs)
	}
	// nothing else of a change may be rewritten
	if _, err := a.DB.Exec(ctx, `UPDATE order_changes SET fields = '[{"field": "address_line", "from": "", "to": ""}]' WHERE id=$1`, cs[0].id); err == nil {
		t.Fatal("a change was rewritten")
	}
	checked(t, "KF-S11 30 天后隐去收货人", id)
}

// An order the store does not deliver has no address of ours to change;
// one called off is closed; one that could not be delivered takes another
// address before it goes again.
func TestPlatformChangeDeliveryClosed(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "auto")
	f.storeDelivers(t)

	// for the platform's rider
	no := uniq("KN-")
	in := f.kfs9(no)
	in.Delivery.By, in.CustomerPaid = "platform", i64p(28000)
	_, err := a.PushOrder(ctx, p, in, nil)
	noErr(t, err)
	_, err = a.PushChangeDelivery(ctx, p, app.PushRef{No: no}, app.PushDeliveryChange{Address: &app.PushAddressChange{Unit: sp("3F")}}, nil)
	wantCode(t, err, "NOT_STORE_DELIVERY")
	_, err = a.PushChangeDelivery(ctx, p, app.PushRef{No: uniq("KN-")}, app.PushDeliveryChange{Address: &app.PushAddressChange{Unit: sp("3F")}}, nil)
	wantCode(t, err, "ORDER_NOT_FOUND")

	// could not be delivered: back at the store, the platform gives another
	// address (with its point, in the store's area) and the same fee; the
	// money stays 329.00
	no2 := uniq("KN-")
	r, err := a.PushOrder(ctx, p, f.kfs9(no2), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	o, err := a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, id, f.s.rider1, f.s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, f.s.rider1)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE delivery_tasks SET wait_started_at = now() - interval '40 minutes', calls = 2 WHERE id=$1`, o.Delivery.ID)
	noErr(t, err)
	_, err = a.RiderFail(ctx, o.Delivery.ID, f.s.rider1, app.FailInput{Code: "address", PhotoLater: true})
	noErr(t, err)
	checked(t, "送失败", id)
	r, err = a.PushChangeDelivery(ctx, p, app.PushRef{No: no2}, app.PushDeliveryChange{
		Address: &app.PushAddressChange{Line: sp("Ayala Ave 6801, Makati"), Lat: f64p(14.5551), Lng: f64p(121.0240)},
		Fee:     i64p(4900), CustomerPaid: i64p(32900), Reason: "顾客给了新地址"}, nil)
	noErr(t, err)
	checked(t, "送失败后平台改地址", id)
	if r.Total != 32900 || r.Payout != 28900 || r.AmountCheck != "ok" || r.Delivery.Status != "failed" {
		t.Fatalf("another address after it failed: %+v", r)
	}
	cs := platformChanges(t, id)
	if len(cs) != 1 || cs[0].feeTo != nil {
		t.Fatalf("the same fee moved money: %+v", cs)
	}
	var line string
	var lat *float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT address_line, dest_lat FROM orders WHERE id=$1`, id).Scan(&line, &lat))
	if line != "Ayala Ave 6801, Makati" || lat == nil || *lat != 14.5551 {
		t.Fatalf("the address after: %q %v", line, lat)
	}

	// the fee alone, 49.00 → 59.00, with nobody carrying it: 330.00 − 30.00 −
	// 20.00 + 59.00 = 339.00; the platform owes 359.00, payout 359.00 −
	// 60.00 = 299.00; no rider's to see
	r, err = a.PushChangeDelivery(ctx, p, app.PushRef{No: no2}, app.PushDeliveryChange{Fee: i64p(5900), CustomerPaid: i64p(33900)}, nil)
	noErr(t, err)
	checked(t, "送失败后只改配送费", id)
	cs = platformChanges(t, id)
	if r.Total != 33900 || r.Payout != 29900 || r.AmountCheck != "ok" || len(cs) != 2 || cs[1].riderID != nil ||
		cs[1].feeFrom == nil || *cs[1].feeFrom != 4900 || *cs[1].feeTo != 5900 || *cs[1].totalFrom != 32900 || *cs[1].totalTo != 33900 {
		t.Fatalf("the fee alone after it failed: %+v %+v", r, cs)
	}

	// called off: closed
	_, err = a.PushCancel(ctx, p, app.PushRef{No: no2}, "顾客取消", nil)
	noErr(t, err)
	_, err = a.PushChangeDelivery(ctx, p, app.PushRef{No: no2}, app.PushDeliveryChange{Address: &app.PushAddressChange{Unit: sp("3F")}}, nil)
	wantClosed(t, err, "closed")
	checked(t, "送失败后平台取消", id)
}
