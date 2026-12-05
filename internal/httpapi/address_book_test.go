package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

func TestAddressBookOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	if err := a.EnsurePlatformAdmin(context.Background(), "admin-test", "password1"); err != nil {
		t.Fatal(err)
	}
	admin := adminLogin(t, "admin-test")
	city := fmt.Sprintf("Town-%d", f.branchID)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/addresses", nil)
	owner.want(401, "UNAUTHENTICATED", "POST", "/admin/addresses", map[string]any{"line": "x"})

	in := map[string]any{"country_code": "PH", "country": "Philippines", "province": "Cebu", "city": city,
		"line": "IT Park Tower 2", "lat": 10.33, "lng": 123.90}
	x := admin.want(200, "", "POST", "/admin/addresses", in)
	id := fmt.Sprint(x["id"])
	admin.want(409, "DUPLICATE_ADDRESS", "POST", "/admin/addresses", in)
	in["line"] = "IT Park Tower Two"
	admin.want(200, "", "PUT", "/admin/addresses/"+id, in)
	l := admin.want(200, "", "GET", "/admin/addresses?country_code=PH&province=Cebu&city="+city+"&q=tower+two", nil)
	if l["total"].(float64) != 1 {
		t.Fatalf("list: %v", l)
	}
	if l := admin.want(200, "", "GET", "/admin/addresses?city=", nil); l["total"].(float64) < 0 {
		t.Fatalf("unknown region: %v", l)
	}
	r := admin.want(200, "", "GET", "/admin/address-regions", nil)
	if len(r["regions"].([]any)) == 0 {
		t.Fatalf("regions: %v", r)
	}

	// "Is this place wrong?" (docs/ADDRESS_PICK_DESIGN.md 10.4): customers
	// signed in report; the platform lists what to check, reads the reports
	// and says it checked.
	anon := newClient(t)
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/address-book/"+id+"/report", map[string]any{"reason": "name"})
	cust := verifiedCustomer(t)
	cust.want(422, "VALIDATION", "POST", "/address-book/"+id+"/report", map[string]any{"reason": "nope"})
	cust.want(404, "NOT_FOUND", "POST", "/address-book/999999999/report", map[string]any{"reason": "name"})
	cust.want(200, "", "POST", "/address-book/"+id+"/report", map[string]any{"reason": "place", "note": "it is across the road",
		"lat": 10.331, "lng": 123.901})
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/addresses/"+id+"/reports", nil)
	l = admin.want(200, "", "GET", "/admin/addresses?city="+city+"&check=1", nil)
	if items := l["items"].([]any); len(items) != 1 || items[0].(map[string]any)["reports"] != float64(1) {
		t.Fatalf("to check: %v", l)
	}
	rs := admin.want(200, "", "GET", "/admin/addresses/"+id+"/reports", nil)["reports"].([]any)
	if len(rs) != 1 || rs[0].(map[string]any)["note"] != "it is across the road" || rs[0].(map[string]any)["customer_id"] != nil {
		t.Fatalf("reports: %v", rs)
	}
	if done := admin.want(200, "", "POST", "/admin/addresses/"+id+"/checked", nil); done["reports"] != float64(0) || done["held"] != false {
		t.Fatalf("checked: %v", done)
	}
	// the list under the map: nothing typed, a point
	near := anon.want(200, "", "GET", "/address-suggest?lat=10.33&lng=123.90", nil)["addresses"].([]any)
	found := false
	for _, h := range near {
		found = found || h.(map[string]any)["book_id"] == x["id"]
	}
	if !found {
		t.Fatalf("nearby: %v", near)
	}

	admin.want(200, "", "DELETE", "/admin/addresses/"+id, nil)
	admin.want(404, "NOT_FOUND", "DELETE", "/admin/addresses/"+id, nil)
}
