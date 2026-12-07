package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// A pasted message read on the server (docs/ADDRESS_PASTE_DESIGN.md): the
// customer's new-address page and the order desk.
func TestAddressParseOverHTTP(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	if err := a.EnsurePlatformAdmin(context.Background(), "admin-test", "password1"); err != nil {
		t.Fatal(err)
	}
	admin := adminLogin(t, "admin-test")
	city := fmt.Sprintf("Paste-%d", f.branchID)
	place := admin.want(200, "", "POST", "/admin/addresses", map[string]any{"country_code": "PH", "country": "Philippines",
		"province": "Cebu", "city": city, "line": "IT Park Tower 2", "lat": 10.33, "lng": 123.90})

	text := "Lisa 0917 555 0123\n4001 IT Park Tower 2\n到了打电话"
	ask := map[string]any{"text": text, "lat": 10.33, "lng": 123.90, "country": "PH"}
	anon := newClient(t)
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/address-parse", ask)
	cust := verifiedCustomer(t)
	cust.want(422, "VALIDATION", "POST", "/address-parse", map[string]any{"text": "  "})

	r := cust.want(200, "", "POST", "/address-parse", ask)
	fs := r["fields"].(map[string]any)
	v := func(k string) any {
		if f, ok := fs[k].(map[string]any); ok {
			return f["v"]
		}
		return nil
	}
	if v("name") != "Lisa" || v("phone") != "+639175550123" || v("unit") != "4001" || v("address") != "IT Park Tower 2" || v("note") != "到了打电话" {
		t.Fatalf("fields: %v", fs)
	}
	// where each part is, for the colours (UTF-16, as the page counts)
	if at := fmt.Sprint(fs["unit"].(map[string]any)["at"]); at != "[[19 23]]" {
		t.Fatalf("the unit is at %s", at)
	}
	places := r["places"].([]any)
	if len(places) == 0 || places[0].(map[string]any)["book_id"] != place["id"] || places[0].(map[string]any)["best"] != true {
		t.Fatalf("places: %v", places)
	}

	// the customer has it saved: "你存过", that one is used
	saved := cust.want(200, "", "POST", "/customer/addresses", map[string]any{"contact_name": "Lisa", "phone": "0917 555 0123",
		"place_name": "IT Park Tower 2", "place_address": "Lahug, Cebu City", "lat": 10.3301, "lng": 123.9001, "unit": "4001"})
	r = cust.want(200, "", "POST", "/address-parse", ask)
	p0 := r["places"].([]any)[0].(map[string]any)
	if p0["mine"] != true || p0["address_id"] != saved["id"] || p0["best"] != true {
		t.Fatalf("saved: %v", r["places"])
	}

	// the person says "4001" is the address's
	ask["kinds"] = []map[string]any{{"at": []int{19, 23}, "kind": "address"}}
	r = cust.want(200, "", "POST", "/address-parse", ask)
	fs = r["fields"].(map[string]any)
	if fs["unit"] != nil || v("address") != "4001 IT Park Tower 2" || fs["address"].(map[string]any)["by"] != "you" {
		t.Fatalf("marked: %v", fs)
	}

	// the order desk: the number is a member of the brand with this address
	m := owner.want(200, "", "PUT", "/merchant/branches/"+b+"/members/0", map[string]any{"phone": "+639175550123", "source": "wechat",
		"name": "Lisa Tan", "address_line": "IT Park Tower 2", "address_unit": "4001", "lat": 10.3302, "lng": 123.9002})
	desk := map[string]any{"text": text}
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/branches/"+b+"/address-parse", desk)
	d := owner.want(200, "", "POST", "/merchant/branches/"+b+"/address-parse", desk)
	fs = d["fields"].(map[string]any)
	mem, _ := d["member"].(map[string]any)
	if mem == nil || mem["no"] != m["no"] || mem["saved"] != true || v("name") != "Lisa Tan" || fs["name"].(map[string]any)["by"] != "member" {
		t.Fatalf("member: %v %v", d["member"], fs["name"])
	}
	d0 := d["places"].([]any)[0].(map[string]any)
	if d0["kind"] != "mine" || d0["best"] != true || d0["lat"] != 10.3302 {
		t.Fatalf("the member's address: %v", d["places"])
	}
}
