package httpapi

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// fillValue gives a value something in it, so that what a view leaves of it shows.
func fillValue(v reflect.Value, depth int) {
	if !v.CanSet() || depth > 4 {
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(7)
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillValue(v.Elem(), depth+1)
	case reflect.Slice:
		if v.Type() == reflect.TypeOf(json.RawMessage{}) {
			v.SetBytes([]byte(`{"x":1}`))
			return
		}
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fillValue(v.Index(0), depth+1)
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			v.Set(reflect.ValueOf(time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)))
			return
		}
		for i := range v.NumField() {
			fillValue(v.Field(i), depth+1)
		}
	}
}

// kitchenKeeps is what the kitchen gets of an order. A field added to Order
// fails TestReviewR12B3KitchenGetsOnlyThis until it is either taken off in
// kitchenView or, being nothing of the customer's and no money, put here.
var kitchenKeeps = []string{
	"accept_deadline", "acceptance_status", "accepted_at", "addon", "adjust_departed", "adjust_open", "bags", "batches",
	"branch_id", "brand_color", "brand_id", "brand_name", "changed", "channel", "check", "close_reason", "closed_at",
	"completed_at", "courier_fail", "created_at", "currency", "customer_edits", "customer_name", "day_seq", "delivery",
	"courier", "details_changed_at", "dine_source", "display_status", "fail_fault", "fail_record", "fulfillment_status", "group_cart_id",
	"group_people", "group_run_id", "handed_off_at", "id", "items", "kind", "manifest_version", "note", "note_change",
	"note_tags", "order_no", "order_source", "order_type", "packed_at", "packing_status", "parcel", "payment_method",
	"payment_status", "placed_by", "platform", "public_no", "redeliver_asked_at", "release_at", "rider_chat", "run_mode", "run_no",
	"run_trip", "scheduled_for", "sent_back", "seq_day", "seq_today", "service", "service_type", "session_id", "shift_color", "shift_day",
	"shift_id", "shift_name", "staff_note", "store", "swap", "table_name", "table_tags", "ticket_printed_at", "timezone",
	"trouble", "version", "void_open", "voids", "zone_color", "zone_name",
}

// B01…-1, B01…-2, B28a…-2, B28a…-6: the kitchen gets nothing of who the
// customer is and nothing of the money. Each new field was open to it until
// somebody noticed, so what it gets is written down.
func TestReviewR12B3KitchenGetsOnlyThis(t *testing.T) {
	var o app.Order
	fillValue(reflect.ValueOf(&o).Elem(), 0)
	v := reflect.ValueOf(kitchenView(&o)).Elem()
	var kept []string
	for i := range v.NumField() {
		f := v.Type().Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" || !f.IsExported() || v.Field(i).IsZero() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		kept = append(kept, name)
	}
	// and of the parts it does get, nothing of what the order comes to
	k := kitchenView(&o)
	if x := k.Voids[0]; x.Amount != 0 || x.Before != 0 || x.After != 0 || k.Batches[0].Before != nil || k.Batches[0].After != nil || k.Delivery.Change != 0 {
		t.Error("the kitchen reads what the order comes to")
	}
	// a platform's order: its name and colour for the ticket (docs/KITCHEN_SCREEN_DESIGN.md
	// KS9), not the number it gave nor what it pays
	if k.Platform == nil {
		t.Fatal("the kitchen does not get the platform's name")
	}
	pv := reflect.ValueOf(k.Platform).Elem()
	for i := range pv.NumField() {
		f := pv.Type().Field(i)
		if shown := slices.Contains([]string{"PlatformID", "Name", "Names", "Color"}, f.Name); shown == pv.Field(i).IsZero() {
			t.Errorf("the kitchen and the platform's %s: shown %v, has %v", f.Name, shown, !pv.Field(i).IsZero())
		}
	}
	slices.Sort(kept)
	want := slices.Clone(kitchenKeeps)
	slices.Sort(want)
	for _, k := range kept {
		if !slices.Contains(want, k) {
			t.Errorf("the kitchen gets %q", k)
		}
	}
	for _, k := range want {
		if !slices.Contains(kept, k) {
			t.Errorf("the kitchen no longer gets %q: take it off the list", k)
		}
	}
}

// B01…-1, B28a…-6: the number a platform gave for its order, and the code to
// be put through by, go off the rider's page with the rest once the bag is
// handed over or came back.
func TestReviewR12B3RiderNumberGoneAfter(t *testing.T) {
	for status, gone := range map[string]bool{"assigned": false, "picked_up": false, "delivered": true, "failed": true} {
		o := &app.Order{CustomerPhone: "1", CustomerPhoneRaw: "2", ContactPin: "3", ContactPhone: "4", Delivery: &app.DeliveryTask{Status: status}}
		riderView(o)
		for i, s := range []string{o.CustomerPhone, o.CustomerPhoneRaw, o.ContactPin, o.ContactPhone} {
			if (s == "") != gone {
				t.Errorf("%s: number %d is %q", status, i+1, s)
			}
		}
	}
}
