package httpapi

import (
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// docs/SECURITY_REVIEW_NEW_MODULES.md R5: the workbench gives no way to
// reach the guest, and no place of a home visit once it is over.
func TestWorkerView(t *testing.T) {
	lat, lng := 14.55, 121.02
	visit := func(status string) *app.Order {
		return &app.Order{CustomerPhone: "+639170000001", ContactPhone: "+639170000002", ContactWechat: "wx", ContactTelegram: "tg",
			ContactLine: "ln", ContactWhatsapp: "wa", AddressLine: "Tower 1", AddressUnit: "12B", AddressNote: "gate 2", PlaceName: "Tower",
			PlaceID: "g1", AddressPhoto: true, DestLat: &lat, DestLng: &lng, CustomerName: "Lin", Service: &app.ServiceInfo{Status: status}}
	}
	o := workerView(visit("booked"))
	if o.CustomerPhone != "" || o.ContactPhone != "" || o.ContactWechat != "" || o.ContactTelegram != "" || o.ContactLine != "" || o.ContactWhatsapp != "" {
		t.Fatalf("ways to reach the guest: %+v", o)
	}
	if o.AddressLine != "Tower 1" || o.AddressUnit != "12B" || o.DestLat == nil || o.CustomerName != "Lin" {
		t.Fatalf("the visit's place before it: %+v", o)
	}
	for _, st := range []string{"to_pay", "done"} {
		o := workerView(visit(st))
		if o.AddressLine != "" || o.AddressUnit != "" || o.AddressNote != "" || o.PlaceName != "" || o.PlaceID != "" || o.AddressPhoto ||
			o.DestLat != nil || o.DestLng != nil {
			t.Fatalf("%s: the place after the visit: %+v", st, o)
		}
	}
}
