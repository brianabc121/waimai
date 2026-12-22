package httpapi_test

import (
	"fmt"
	"testing"
	"time"
)

// The store balance at the desk and the table over HTTP
// (docs/BALANCE_FIRST_DESIGN.md §4.5, §4.6): who takes orders looks a
// number up and texts it a code before the order exists; the checkout panel
// lists the table's guests who ordered from their phone. The kitchen does
// none of it. The amounts are the app tests' (TestBalanceSampleDeskCodeBeforeOrder).
func TestDeskCreditOverHTTP(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner, cashier, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	phone := fmt.Sprintf("+6392%08d", time.Now().UnixNano()%1e8)
	guest := newClient(t)
	sent := guest.want(200, "", "POST", "/otp/request", map[string]string{"phone": phone})
	guest.want(200, "", "POST", "/otp/verify", map[string]string{"phone": phone, "code": sent["dev_code"].(string)})

	look := "/merchant/branches/" + b + "/customer-balance"
	kitchen.want(403, "FORBIDDEN", "POST", look, map[string]any{"phone": phone})
	bal := cashier.want(200, "", "POST", look, map[string]any{"phone": phone})
	if bal["balance"].(float64) != 0 || bal["phone"] == phone {
		t.Fatalf("the desk sees %v", bal)
	}
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/branches/"+b+"/credit-code", map[string]any{"phone": phone})
	cashier.want(409, "CREDIT_NONE", "POST", "/merchant/branches/"+b+"/credit-code", map[string]any{"phone": phone})

	// a staff order: the code goes with the balance, not with a payment online
	order := map[string]any{"member": map[string]any{"phone": phone, "source": "wechat"}, "service_type": "pickup",
		"items": []map[string]any{{"item_id": f.itemID, "qty": 1}}, "credit": map[string]any{"id": 1}}
	cashier.want(422, "VALIDATION", "POST", "/merchant/branches/"+b+"/staff-orders", order, "Idempotency-Key", uniq("k"))
	order["credit"], order["credit_later"] = nil, true
	cashier.want(409, "CREDIT_NONE", "POST", "/merchant/branches/"+b+"/staff-orders", order, "Idempotency-Key", uniq("k"))

	// the table: a guest who ordered from their phone is listed with a balance only
	tid := fmt.Sprint(int64(owner.want(200, "", "POST", "/merchant/branches/"+b+"/tables", map[string]any{"name": "08", "active": true})["id"].(float64)))
	qr := cashier.want(200, "", "GET", "/merchant/branches/"+b+"/tables", nil)["tables"].([]any)[0].(map[string]any)["qr_token"].(string)
	bill := cashier.want(200, "", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 2})
	sid := fmt.Sprint(int64(bill["session_id"].(float64)))
	oid := fmt.Sprint(int64(bill["order"].(map[string]any)["id"].(float64)))
	guest.want(200, "", "POST", "/table-sessions/exchange", map[string]any{"code": qr})
	guest.want(200, "", "POST", "/table-sessions/current/batches",
		map[string]any{"items": []map[string]any{{"item_id": f.itemID, "qty": 1}}, "expected_total": 6900}, "Idempotency-Key", uniq("k"))
	kitchen.want(403, "FORBIDDEN", "GET", "/merchant/table-sessions/"+sid+"/credit-guests", nil)
	if gs := cashier.want(200, "", "GET", "/merchant/table-sessions/"+sid+"/credit-guests", nil)["guests"].([]any); len(gs) != 0 {
		t.Fatalf("guests with nothing to spend: %v", gs)
	}
	// a code to a guest goes to someone at the table only
	cashier.want(422, "CREDIT_PHONE", "POST", "/merchant/orders/"+oid+"/credit-code", map[string]any{"purpose": "spend", "guest_id": 1})
}
