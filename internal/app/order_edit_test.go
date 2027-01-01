package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Changing an order's details after it was placed, batch 1
// (docs/ORDER_EDIT_DESIGN.md §4, §5): each field until its cut-off, the
// place only within its delivery area, the rider pushed and their "seen",
// the customer told which fields but not the values, the change log. No
// amount moves: every step is checked against the order's own snapshot.

func sp(s string) *string { return &s }

// editLog is the order's change rows: reason, fields, rider, seen.
type editRow struct {
	actorType, reason string
	fields            []app.FieldChange
	riderID           *int64
	seen              *time.Time
	told              bool
}

func editRows(t *testing.T, orderID int64) []editRow {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT actor_type, reason, fields, rider_id, rider_seen_at, told_customer
		FROM order_changes WHERE order_id=$1 ORDER BY id`, orderID)
	noErr(t, err)
	defer rows.Close()
	var out []editRow
	for rows.Next() {
		var r editRow
		var raw []byte
		noErr(t, rows.Scan(&r.actorType, &r.reason, &raw, &r.riderID, &r.seen, &r.told))
		noErr(t, json.Unmarshal(raw, &r.fields))
		out = append(out, r)
	}
	return out
}

func fieldsOf(l []app.FieldChange) []string {
	out := []string{}
	for _, f := range l {
		out = append(out, f.Field)
	}
	return out
}

func TestOrderEditStaffDelivery(t *testing.T) {
	p := placeShop(t)
	ctx, a := context.Background(), mapsOn()
	phone := "+639175550123"
	m := app.MemberInput{Phone: phone, Source: "wechat", Contact: "ann_wx", Name: "Ann", AddressLine: "Tower A, Ayala Ave",
		AddressUnit: "12B", AddressNote: "lobby", PinSource: "staff"}
	at := p.at(0, 0)
	m.Lat, m.Lng = &at[0], &at[1]
	placed, err := a.PlaceStaffOrder(ctx, p.branchID, p.staff, uniq("k"), app.StaffOrderInput{Member: m,
		ServiceType: "delivery", Items: []app.StaffLine{{ItemID: p.tea, Qty: 1}}})
	noErr(t, err)
	o := placed.Order
	checked(t, "placed", o.ID)
	total, fee := o.Totals.Total, o.Totals.DeliveryFee

	// what can be changed before the store takes it: everything but the time
	// (the store takes no orders for later)
	w, err := a.OrderEditWindow(ctx, o.ID)
	noErr(t, err)
	for _, f := range app.EditFields {
		want := ""
		if f == app.FieldTime {
			want = "scheduling_off"
		}
		if w.Fields[f] != want {
			t.Fatalf("pending order: %s = %q, want %q (%+v)", f, w.Fields[f], want, w.Fields)
		}
	}
	if !w.MapZone || w.ZoneName != "Z" || w.Why != "" {
		t.Fatalf("window %+v", w)
	}

	// a reason is needed; "other" says it in a word
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressUnit: sp("15C")}, p.staff)
	wantCode(t, err, "REASON_REQUIRED")
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressUnit: sp("15C"), Reason: "other"}, p.staff)
	wantCode(t, err, "REASON_REQUIRED")
	// the same values are no change
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressUnit: sp(" 12B "), Reason: "typo"}, p.staff)
	wantCode(t, err, "NOTHING_CHANGED")
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ContactPhone: sp("12"), Reason: "typo"}, p.staff)
	wantCode(t, err, "PHONE_TOO_SHORT")

	o, err = a.Accept(ctx, o.ID, 0, p.staff)
	noErr(t, err)

	// the phone, the unit and the place nearby in the same area
	b := p.at(800, 600)
	in := app.OrderDetailsInput{ContactPhone: sp("+63 918-222-3344"), AddressUnit: sp("15C"), AddressLine: sp("Tower B, Ayala Ave"),
		PlaceName: "Tower B", Lat: &b[0], Lng: &b[1], PinSource: "google", Reason: "message", ExpectedVersion: o.Version}
	key := uniq("edit")
	o2, err := a.EditOrderDetails(ctx, o.ID, key, in, p.staff)
	noErr(t, err)
	checked(t, "details changed", o.ID)
	if o2.ContactPhone != "+639182223344" || o2.AddressUnit != "15C" || o2.AddressLine != "Tower B, Ayala Ave" ||
		o2.PlaceName != "Tower B" || *o2.DestLat != b[0] || o2.ZoneName != "Z" || o2.AddressNote != "lobby" {
		t.Fatalf("changed order: %+v", o2)
	}
	// the account that ordered, its member and the money stay (Q2)
	if o2.CustomerPhone != phone || *o2.MemberNo != *o.MemberNo || o2.Totals.Total != total || o2.Totals.DeliveryFee != fee ||
		o2.Version != o.Version+1 || o2.DetailsChangedAt == nil {
		t.Fatalf("changed order kept: %s member %v total %d fee %d v%d→%d at %v", o2.CustomerPhone, o2.MemberNo,
			o2.Totals.Total, o2.Totals.DeliveryFee, o.Version, o2.Version, o2.DetailsChangedAt)
	}
	if ch := o2.Changed; ch == nil || ch.Count != 1 || !slices.Equal(ch.Fields, []string{"contact_phone", "address_line", "address_unit"}) ||
		ch.Diff[0].From != phone || ch.Diff[0].To != "+639182223344" || ch.Diff[2].From != "12B" || ch.RiderID != 0 {
		t.Fatalf("changed: %+v", o2.Changed)
	}
	// the old address stays in sight; no rider had it, so nothing is marked out
	if old := o2.OldAddress; old == nil || old.Line != "Tower A, Ayala Ave" || old.Unit != "12B" || old.RiderID != 0 {
		t.Fatalf("old address %+v", o2.OldAddress)
	}
	var addrID *int64
	var pin string
	noErr(t, a.DB.QueryRow(ctx, `SELECT address_id, pin_source FROM orders WHERE id=$1`, o.ID).Scan(&addrID, &pin))
	if addrID != nil || pin != "google" {
		t.Fatalf("address id %v pin %s", addrID, pin)
	}
	// sent again with its key: the same order, one change
	again, err := a.EditOrderDetails(ctx, o.ID, key, in, p.staff)
	noErr(t, err)
	if again.Version != o2.Version || len(editRows(t, o.ID)) != 1 {
		t.Fatalf("replayed change: v%d, %d rows", again.Version, len(editRows(t, o.ID)))
	}
	in2 := in
	in2.AddressUnit = sp("16C")
	_, err = a.EditOrderDetails(ctx, o.ID, key, in2, p.staff)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	// made on the order as it was before: someone changed it since
	_, err = a.EditOrderDetails(ctx, o.ID, "", in2, p.staff)
	wantCode(t, err, "VERSION_CONFLICT")

	// the member keeps the corrected address; the platform's book gets it
	var books, current int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE address_line='Tower B, Ayala Ave' AND address_unit='15C'),
			(SELECT count(*) FROM store_members m WHERE m.id = $1 AND m.address_line='Tower B, Ayala Ave' AND m.address_unit='15C')
		FROM store_member_addresses WHERE member_id=$1`, placed.Member.ID).Scan(&books, &current))
	if books != 1 || current != 1 {
		t.Fatalf("member addresses %d, member's own %d", books, current)
	}

	// another area changes the fee: not for an API key yet (batch 2 has
	// staff move it, order_edit_money_test.go); outside every area only at
	// a fee typed
	c := p.at(4500, 0)
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressLine: sp("Far Tower"), Lat: &c[0], Lng: &c[1],
		Reason: "call", NoMoney: true}, p.staff)
	wantCode(t, err, "ZONE_CHANGE")
	out := p.at(20000, 20000)
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressLine: sp("Nowhere"), Lat: &out[0], Lng: &out[1],
		Reason: "call"}, p.staff)
	wantCode(t, err, "OUT_OF_ZONE")
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressLine: sp("No pin"), Reason: "call"}, p.staff)
	wantCode(t, err, "OUT_OF_ZONE")

	// packed and given to rider1, whose phone can be pushed
	o, err = a.SetItemStatus(ctx, o.ID, o.Items[0].ID, "ready", app.Actor{Type: "system"})
	noErr(t, err)
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, p.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, 'web', $2)`, p.rider1, uniq("tok"))
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, p.rider1, p.staff)
	noErr(t, err)
	task := o.Delivery.ID
	// packed: the note is the kitchen's no more
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{Note: sp("no ice"), Reason: "call"}, p.staff)
	wantCode(t, err, "EDIT_CLOSED")
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressNote: sp("ring twice"), Reason: "call"}, p.staff)
	noErr(t, err)
	rows := editRows(t, o.ID)
	if len(rows) != 2 || rows[1].riderID == nil || *rows[1].riderID != p.rider1 || rows[1].reason != "call" || rows[1].actorType != "staff" {
		t.Fatalf("change rows %+v", rows)
	}
	// told that it changed; to what only once they typed the ticket's digits
	// (docs/RIDER_VERIFY_DESIGN.md §3.2)
	pushes := func(what string) (n, with int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE payload->'message'->>'body' LIKE '%' || $2 || '%') FROM jobs
			WHERE kind='push' AND (payload->>'user_id')::bigint = $1 AND payload->'message'->>'title_key' = 'sys.push.rider.details_changed'`,
			p.rider1, what).Scan(&n, &with))
		return
	}
	if n, with := pushes("ring twice"); n != 1 || with != 0 {
		t.Fatalf("rider pushes at the counter %d, %d with the note", n, with)
	}
	// the rider's task shows it until they open it
	tasks, err := a.RiderTasks(ctx, p.rider1)
	noErr(t, err)
	if len(tasks) != 1 || tasks[0].Changed == nil || tasks[0].Changed.RiderID != p.rider1 || tasks[0].Changed.RiderSeenAt != nil ||
		tasks[0].Changed.Diff[0].To != "ring twice" {
		t.Fatalf("rider task %+v", tasks[0].Changed)
	}
	seen, err := a.RiderChangesSeen(ctx, task, p.rider1)
	noErr(t, err)
	if seen.Changed.RiderSeenAt == nil {
		t.Fatalf("seen %+v", seen.Changed)
	}
	_, err = a.RiderChangesSeen(ctx, task, p.rider2)
	wantCode(t, err, "NOT_ASSIGNED")
	if old := seen.OldAddress; old == nil || old.Line != "Tower A, Ayala Ave" || old.RiderID != 0 {
		t.Fatalf("old address after a note %+v", seen.OldAddress)
	}
	// the unit while rider1 has it: marked out until the rider says they saw it
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressUnit: sp("15D"), Reason: "message"}, p.staff)
	noErr(t, err)
	if old := o.OldAddress; old == nil || old.Line != "Tower B, Ayala Ave" || old.Unit != "15C" || old.RiderID != p.rider1 ||
		old.RiderSeenAt != nil {
		t.Fatalf("old address with a rider %+v", o.OldAddress)
	}
	seen, err = a.RiderChangesSeen(ctx, task, p.rider1)
	noErr(t, err)
	if seen.OldAddress == nil || seen.OldAddress.RiderSeenAt == nil {
		t.Fatalf("old address seen %+v", seen.OldAddress)
	}
	// written once, and nothing else of a change is ever rewritten
	_, err = a.DB.Exec(ctx, `UPDATE order_changes SET rider_seen_at=now() + interval '1 minute' WHERE order_id=$1`, o.ID)
	if err == nil {
		t.Fatal("rider_seen_at written twice")
	}
	_, err = a.DB.Exec(ctx, `UPDATE order_changes SET reason='typo' WHERE order_id=$1`, o.ID)
	if err == nil {
		t.Fatal("a change was rewritten")
	}

	// the rider took it: the place only at a fee typed (GZ9, brian
	// 2026-12-16; batch 2), never by a key; the contacts until delivered (Q3)
	_, err = checkedPickup(a, ctx, task, p.rider1)
	noErr(t, err)
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressLine: sp("Tower C"), Lat: &b[0], Lng: &b[1],
		Reason: "call"}, p.staff)
	wantCode(t, err, "FEE_REQUIRED")
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressLine: sp("Tower C"), Lat: &b[0], Lng: &b[1],
		Reason: "call", NoMoney: true}, p.staff)
	wantCode(t, err, "EDIT_CLOSED")
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{CustomerName: sp("Ann Cruz"), Reason: "call"}, p.staff)
	noErr(t, err)
	if _, with := pushes("Ann Cruz"); with != 1 {
		t.Fatalf("rider pushes on the way with the name: %d", with)
	}
	checked(t, "name changed on the way", o.ID)
	w, err = a.OrderEditWindow(ctx, o.ID)
	noErr(t, err)
	if w.Fields[app.FieldAddress] != "" || !w.FeeTyped || w.Fields[app.FieldPhone] != "" || w.Fields[app.FieldNote] != "packed" {
		t.Fatalf("window on the way %+v", w.Fields)
	}
	_, err = a.RiderArrive(ctx, task, p.rider1)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, task, p.rider1, o.Totals.Total)
	noErr(t, err)
	checked(t, "delivered", o.ID)
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ContactPhone: sp("+639180000000"), Reason: "call"}, p.staff)
	wantCode(t, err, "EDIT_CLOSED")
	if o.Totals.Total != total || o.Totals.DeliveryFee != fee {
		t.Fatalf("money moved: %d %d", o.Totals.Total, o.Totals.DeliveryFee)
	}

	// the change log: the changes with before and after, and the order's steps
	log, err := a.OrderChangeLog(ctx, o.ID)
	noErr(t, err)
	var actions []string
	var assigned *app.OrderLogEntry
	for i, e := range log {
		actions = append(actions, e.Action)
		if e.Action == "delivery.assigned" {
			assigned = &log[i]
		}
		if i > 0 && e.At.After(log[i-1].At) {
			t.Fatalf("log not newest first: %v", actions)
		}
	}
	changes := 0
	for _, x := range actions {
		if x == "order.details_changed" {
			changes++
		}
	}
	if changes != 4 || !slices.Contains(actions, "order.placed_by_staff") || !slices.Contains(actions, "order.accepted") ||
		assigned == nil || assigned.Rider != "R1" || log[len(log)-1].Action != "order.placed_by_staff" {
		t.Fatalf("log %v", actions)
	}
	for _, e := range log {
		if e.Action == "order.details_changed" && e.Change.Reason == "message" && len(e.Change.Fields) == 3 {
			if e.Change.ByType != "staff" || !slices.Equal(fieldsOf(e.Change.Fields), []string{"contact_phone", "address_line", "address_unit"}) ||
				e.Change.Fields[1].From != "Tower A, Ayala Ave" || e.Change.Fields[1].To != "Tower B, Ayala Ave" {
				t.Fatalf("first change in the log %+v", e.Change)
			}
		}
	}
}

// placeFor places a delivery (zone named, the store picks areas from a list)
// or a pickup for a customer with an account.
func (s *store) placeFor(t *testing.T, phone, service string, scheduled *time.Time) *app.Order {
	t.Helper()
	in := app.QuoteInput{ServiceType: service, Items: s.cart(), ScheduledFor: scheduled}
	if service == "delivery" {
		in.ZoneID = &s.zoneID
	}
	q, err := testApp.CreateQuote(context.Background(), s.slug, in, phone)
	noErr(t, err)
	pl, err := testApp.PlaceOrder(context.Background(), s.slug, phone, uniq("k"),
		app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", AddressLine: "1 Main St", AddressUnit: "3F"})
	noErr(t, err)
	o, err := testApp.OrderByToken(context.Background(), pl.AccessToken)
	noErr(t, err)
	return o
}

func TestOrderEditCustomerToldAndTime(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	setFeature(t, s.branchID, "scheduled", true)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET notify_sms=true, prep_minutes=30 WHERE id=$1`, s.branchID)
	noErr(t, err)
	customerID, phone := customer(t)
	o := s.placeFor(t, phone, "delivery", nil)
	checked(t, "placed", o.ID)
	total := o.Totals.Total

	// the store has no map here: the address moves within the order's area
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ContactPhone: sp("+639189998877"), AddressUnit: sp("5F"),
		AddressLine: sp("2 Main St"), Reason: "message"}, s.staff)
	noErr(t, err)
	checked(t, "changed", o.ID)
	if o.AddressLine != "2 Main St" || o.ZoneName != "Z" || o.Totals.Total != total {
		t.Fatalf("changed %+v", o)
	}
	// the customer is told which fields, never the new number or address
	var title, body, key string
	var args map[string]string
	noErr(t, a.DB.QueryRow(ctx, `SELECT title, body, msg_key, msg_args FROM customer_messages WHERE customer_id=$1
		ORDER BY id DESC LIMIT 1`, customerID).Scan(&title, &body, &key, &args))
	if key != "order.details_changed" || title != "商家修改了订单资料" || args["fields"] != "contact_phone,address_line,address_unit" ||
		!strings.Contains(body, "联系电话、送货地址、门牌") || strings.Contains(body, "9998877") || strings.Contains(body, "2 Main") {
		t.Fatalf("message %q %q %q %v", key, title, body, args)
	}
	var sms string
	noErr(t, a.DB.QueryRow(ctx, `SELECT payload->>'message' FROM jobs WHERE kind='sms' AND payload->>'phone' = $1
		ORDER BY id DESC LIMIT 1`, phone).Scan(&sms))
	if !strings.Contains(sms, "Contact phone, Delivery address, Unit") || strings.Contains(sms, "9998877") {
		t.Fatalf("sms %q", sms)
	}
	if r := editRows(t, o.ID); len(r) != 1 || !r[0].told {
		t.Fatalf("rows %+v", r)
	}

	// the time: checked as at checkout, the kitchen's time follows
	w, err := a.OrderEditWindow(ctx, o.ID)
	noErr(t, err)
	if w.Fields[app.FieldTime] != "" || len(w.Slots) == 0 {
		t.Fatalf("time window %q, %d slots", w.Fields[app.FieldTime], len(w.Slots))
	}
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ScheduledFor: sp(time.Now().Add(5 * time.Minute).Format(time.RFC3339)),
		Reason: "call"}, s.staff)
	wantCode(t, err, "SCHEDULE_INVALID")
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ScheduledFor: sp("tomorrow"), Reason: "call"}, s.staff)
	wantCode(t, err, "VALIDATION")
	slot := w.Slots[len(w.Slots)/2]
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ScheduledFor: sp(slot.Format(time.RFC3339)), Note: sp("no chili"),
		Reason: "call"}, s.staff)
	noErr(t, err)
	if o.ScheduledFor == nil || !o.ScheduledFor.Equal(slot) || o.ReleaseAt == nil || !o.ReleaseAt.Equal(slot.Add(-30*time.Minute)) ||
		o.Note != "no chili" {
		t.Fatalf("scheduled %v release %v note %q", o.ScheduledFor, o.ReleaseAt, o.Note)
	}
	// and back to as soon as possible
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ScheduledFor: sp(""), Reason: "call"}, s.staff)
	noErr(t, err)
	if o.ScheduledFor != nil || o.ReleaseAt != nil {
		t.Fatalf("asap %v %v", o.ScheduledFor, o.ReleaseAt)
	}
	o, err = a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	o, err = a.SetItemStatus(ctx, o.ID, itemByName(o, "tea").ID, "start", s.staff)
	noErr(t, err)
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ScheduledFor: sp(slot.Format(time.RFC3339)), Reason: "call"}, s.staff)
	wantCode(t, err, "EDIT_CLOSED")
	// the note until it is packed
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{Note: sp("less chili"), Reason: "call"}, s.staff)
	noErr(t, err)
	checked(t, "note changed", o.ID)
	if o.Totals.Total != total {
		t.Fatalf("money moved %d", o.Totals.Total)
	}
}

func TestOrderEditPickupAndClosed(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	o := s.placeFor(t, phone, "pickup", nil)
	w, err := a.OrderEditWindow(ctx, o.ID)
	noErr(t, err)
	if w.Fields[app.FieldAddress] != "not_delivery" || w.Fields[app.FieldName] != "" || w.Fields[app.FieldPhone] != "" {
		t.Fatalf("pickup window %+v", w.Fields)
	}
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressUnit: sp("9F"), Reason: "typo"}, s.staff)
	wantCode(t, err, "EDIT_CLOSED")
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{CustomerName: sp("Bea"), Reason: "typo"}, s.staff)
	noErr(t, err)
	checked(t, "pickup name changed", o.ID)
	if o.CustomerName != "Bea" || o.Changed == nil || o.Changed.RiderID != 0 {
		t.Fatalf("pickup changed %+v", o.Changed)
	}

	// cancelled: nothing
	o2 := s.placeFor(t, phone, "delivery", nil)
	_, err = a.Reject(ctx, o2.ID, 0, "busy", s.staff)
	noErr(t, err)
	_, err = a.EditOrderDetails(ctx, o2.ID, "", app.OrderDetailsInput{CustomerName: sp("Bea"), Reason: "typo"}, s.staff)
	wantCode(t, err, "EDIT_CLOSED")
	w, err = a.OrderEditWindow(ctx, o2.ID)
	noErr(t, err)
	if w.Why != "closed" {
		t.Fatalf("rejected window %+v", w)
	}
	// a platform's order: the platform's customer and address stand
	o3 := s.placeFor(t, phone, "delivery", nil)
	var was string
	noErr(t, a.DB.QueryRow(ctx, `SELECT order_type FROM orders WHERE id=$1`, o3.ID).Scan(&was))
	_, err = a.DB.Exec(ctx, `UPDATE orders SET order_type='platform' WHERE id=$1`, o3.ID)
	noErr(t, err)
	_, err = a.EditOrderDetails(ctx, o3.ID, "", app.OrderDetailsInput{CustomerName: sp("Bea"), Reason: "typo"}, s.staff)
	wantCode(t, err, "EDIT_CLOSED")
	if w, err = a.OrderEditWindow(ctx, o3.ID); err != nil || w.Why != "platform" || w.Fields[app.FieldName] != "platform" {
		t.Fatalf("platform window %+v %v", w, err)
	}
	// put back: a platform order's money has rules of its own (D10, D11) that
	// this one, placed in the store, does not follow
	_, err = a.DB.Exec(ctx, `UPDATE orders SET order_type=$2 WHERE id=$1`, o3.ID, was)
	noErr(t, err)
	checked(t, "put back", o3.ID)
}

func TestOrderEditService(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	o := s.book(t, phone, s.at(2, 15, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	w, err := a.OrderEditWindow(ctx, o.ID)
	noErr(t, err)
	if w.Fields[app.FieldPhone] != "" || w.Fields[app.FieldNote] != "" || w.Fields[app.FieldTime] != "use_move" ||
		w.Fields[app.FieldUnit] != "not_delivery" {
		t.Fatalf("booking window %+v", w.Fields)
	}
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ContactPhone: sp("+639171112222"), Note: sp("short at the back"),
		Reason: "message"}, s.staff0())
	noErr(t, err)
	checked(t, "booking changed", o.ID)
	if o.ContactPhone != "+639171112222" || o.CustomerPhone != phone || o.Note != "short at the back" {
		t.Fatalf("booking %s %s %q", o.ContactPhone, o.CustomerPhone, o.Note)
	}
	noErr(t, a.ArriveService(ctx, o.ID, s.staff0()))
	_, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{Note: sp("long"), Reason: "message"}, s.staff0())
	wantCode(t, err, "EDIT_CLOSED")
}

// The store's order details count the changes by card (docs/ORDER_EDIT_POPUP_DESIGN.md
// Q5): a change of the unit and the way in counts once on the place, one of
// the note on the order, one of the phone on the person.
func TestOrderChangedParts(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	o := s.placeFor(t, phone, "delivery", nil)
	var err error
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{AddressUnit: sp("9F"), Reason: "typo", ExpectedVersion: o.Version}, s.staff)
	noErr(t, err)
	if p := o.Changed.Parts; o.Changed.Count != 1 || p != (app.ChangeParts{Place: 1}) {
		t.Fatalf("after the unit: %d %+v", o.Changed.Count, p)
	}
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{ContactPhone: sp("+63 918 222 3344"), Reason: "message", ExpectedVersion: o.Version}, s.staff)
	noErr(t, err)
	o, err = a.EditOrderDetails(ctx, o.ID, "", app.OrderDetailsInput{Note: sp("less ice"), AddressNote: sp("ring twice"), Reason: "call",
		ExpectedVersion: o.Version}, s.staff)
	noErr(t, err)
	checked(t, "three changes", o.ID)
	if p := o.Changed.Parts; o.Changed.Count != 3 || p != (app.ChangeParts{Place: 2, Contact: 1, Order: 1}) {
		t.Fatalf("after three changes: %d %+v", o.Changed.Count, p)
	}
	// the list the desk reads says the same
	got, err := a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if got.Changed == nil || got.Changed.Parts != o.Changed.Parts {
		t.Fatalf("loaded %+v", got.Changed)
	}
}
