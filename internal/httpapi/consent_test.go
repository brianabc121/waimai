package httpapi_test

import (
	"fmt"
	"net/url"
	"testing"
	"time"
)

// The balance pay code and the standing yes over HTTP
// (docs/BALANCE_FIRST_DESIGN.md §4.7, Q7, Q8): only the signed-in customer
// gets a pay code or opens a standing yes, up to what the store allows; the
// staff who take orders see it and close it on the customer's word, never
// open it; the kitchen does none of it. The amounts are the app tests'
// (TestBalanceSampleAutoSpend).
func TestConsentOverHTTP(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	cashier, kitchen := login(t, f.cashier), login(t, f.kitchen)
	phone := fmt.Sprintf("+6392%08d", time.Now().UnixNano()%1e8)
	cust := newClient(t)
	sent := cust.want(200, "", "POST", "/otp/request", map[string]string{"phone": phone})
	cust.want(200, "", "POST", "/otp/verify", map[string]string{"phone": phone, "code": sent["dev_code"].(string)})
	anon := newClient(t)

	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/store-credits/"+b+"/pay-code", nil)
	anon.want(403, "PHONE_NOT_VERIFIED", "PUT", "/customer/store-credits/"+b+"/auto", map[string]any{"on": true, "cap": 100000})
	// nothing to pay with: no code
	cust.want(409, "CREDIT_NONE", "POST", "/customer/store-credits/"+b+"/pay-code", nil)
	auto := cust.want(200, "", "GET", "/customer/store-credits/"+b+"/auto", nil)
	if auto["on"] != false || auto["store_max"].(float64) != 200000 || auto["plain"].(float64) != 100000 {
		t.Fatalf("the standing yes %v", auto)
	}
	cust.want(422, "AUTO_OVER_MAX", "PUT", "/customer/store-credits/"+b+"/auto", map[string]any{"on": true, "cap": 250000})
	if on := cust.want(200, "", "PUT", "/customer/store-credits/"+b+"/auto", map[string]any{"on": true, "cap": 100000}); on["on"] != true ||
		on["cap"].(float64) != 100000 {
		t.Fatalf("opened %v", on)
	}
	look := "/merchant/branches/" + b + "/customer-balance?phone=" + url.QueryEscape(phone)
	if bal := cashier.want(200, "", "GET", look, nil); bal["auto_cap"].(float64) != 100000 {
		t.Fatalf("the desk sees %v", bal)
	}

	// a staff order: a pay code is six digits; the standing yes needs a balance
	order := map[string]any{"member": map[string]any{"phone": phone, "source": "wechat"}, "service_type": "pickup",
		"items": []map[string]any{{"item_id": f.itemID, "qty": 1}}, "credit": map[string]any{"pay_code": "12"}}
	cashier.want(422, "VALIDATION", "POST", "/merchant/branches/"+b+"/staff-orders", order, "Idempotency-Key", uniq("k"))
	order["credit"] = map[string]any{"auto": true}
	cashier.want(409, "CREDIT_NONE", "POST", "/merchant/branches/"+b+"/staff-orders", order, "Idempotency-Key", uniq("k"))

	// the staff close it, the kitchen cannot
	closeIt := "/merchant/branches/" + b + "/customer-auto/close"
	kitchen.want(403, "FORBIDDEN", "POST", closeIt, map[string]any{"phone": phone})
	cashier.want(200, "", "POST", closeIt, map[string]any{"phone": phone})
	if auto := cust.want(200, "", "GET", "/customer/store-credits/"+b+"/auto", nil); auto["on"] != false {
		t.Fatalf("still on after the staff closed it: %v", auto)
	}
	// the owner's highest goes with the other limits
	owner := login(t, f.owner)
	lim := owner.want(200, "", "GET", "/merchant/branches/"+b+"/credit", nil)
	if lim["auto_max"].(float64) != 200000 {
		t.Fatalf("the store's highest %v", lim["auto_max"])
	}
}
