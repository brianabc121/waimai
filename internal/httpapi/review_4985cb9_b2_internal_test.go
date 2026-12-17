package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 4985cb9 A-1: the service worker's workbench never has the guest's
// phone or other ways to reach them before or after a change, nor the
// customer's request; the place before and after goes with the place, once
// the visit is over (docs/SECURITY_REVIEW_NEW_MODULES.md R5).
func TestReview4985WorkerViewOfAChange(t *testing.T) {
	visit := func(status string) *app.Order {
		return &app.Order{CustomerName: "Ann", AddressLine: "Other Tower", AddressUnit: "9F", Service: &app.ServiceInfo{Status: status},
			Changed: &app.OrderChanged{Fields: []string{"customer_name", "contact_phone", "contact_wechat", "address_line", "address_unit", "note"},
				Diff: []app.FieldChange{
					{Field: app.FieldName, From: "Ann", To: "Ann B"},
					{Field: app.FieldPhone, From: "+639952725202", To: "+639179876543"},
					{Field: app.FieldWechat, From: "", To: "wx_ann_2026"},
					{Field: app.FieldAddress, From: "Garden Tower", To: "Other Tower"},
					{Field: app.FieldUnit, From: "8F-2", To: "9F"},
					{Field: app.FieldNote, From: "", To: "bring towels"}}},
			OldAddress:    &app.OrderOldAddress{Line: "Garden Tower", Unit: "8F-2", At: time.Now()},
			ChangeRequest: &app.OrderChangeRequest{ID: 7, Fields: []app.FieldChange{{Field: app.FieldPhone, From: "+639952725202", To: "+639175550001"}}}}
	}
	fields := func(o *app.Order) string {
		var l []string
		for _, d := range o.Changed.Diff {
			l = append(l, d.Field)
		}
		return strings.Join(l, " ")
	}
	text := func(o *app.Order) string {
		raw, _ := json.Marshal(o)
		return string(raw)
	}

	o := workerView(visit("booked"))
	if got := fields(o); got != "customer_name address_line address_unit note" {
		t.Fatalf("before the visit, the change: %s", got)
	}
	if o.OldAddress == nil || o.OldAddress.Line != "Garden Tower" || o.ChangeRequest != nil {
		t.Fatalf("before the visit, the old place %+v, the request %+v", o.OldAddress, o.ChangeRequest)
	}
	for _, whole := range []string{"9952725202", "9179876543", "9175550001", "wx_ann_2026"} {
		if strings.Contains(text(o), whole) {
			t.Errorf("before the visit, %s is there", whole)
		}
	}
	for _, st := range []string{"to_pay", "done"} {
		o := workerView(visit(st))
		if got := fields(o); got != "customer_name note" || o.OldAddress != nil {
			t.Fatalf("%s: the change %s, the old place %+v", st, got, o.OldAddress)
		}
		for _, whole := range []string{"9952725202", "9179876543", "Garden Tower", "Other Tower", "8F-2"} {
			if strings.Contains(text(o), whole) {
				t.Errorf("%s: %s is there", st, whole)
			}
		}
	}
}

// Review 4985cb9 A-2: the customer's page has the address before a change,
// without the rider who had the order then.
func TestReview4985CustomerOldAddress(t *testing.T) {
	seen := time.Now()
	o := customerView(&app.Order{ID: 9, OldAddress: &app.OrderOldAddress{Line: "1 Main", Unit: "3F", At: seen, RiderID: 12345, RiderSeenAt: &seen}})
	if oa := o.OldAddress; oa == nil || oa.Line != "1 Main" || oa.Unit != "3F" || oa.RiderID != 0 || oa.RiderSeenAt != nil {
		t.Fatalf("the old address: %+v", o.OldAddress)
	}
}
