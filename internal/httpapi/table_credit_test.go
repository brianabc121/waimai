package httpapi_test

import (
	"fmt"
	"testing"
)

// 扫码点单“用余额买单” over HTTP (docs/BALANCE_FIRST_DESIGN.md §4.4): the
// table's page says whose balance the phone holds; paying needs the
// sitting's code and a signed-in guest. The amounts are the app tests'
// (TestBalanceSampleTablePaysTwice).
func TestTableCreditOverHTTP(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	tid := fmt.Sprint(int64(owner.want(200, "", "POST", "/merchant/branches/"+b+"/tables", map[string]any{"name": "08", "active": true})["id"].(float64)))
	qr := cashier.want(200, "", "GET", "/merchant/branches/"+b+"/tables", nil)["tables"].([]any)[0].(map[string]any)["qr_token"].(string)
	cashier.want(200, "", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 2})

	// a phone not signed in: told to sign in, cannot pay
	anon := newClient(t)
	anon.want(200, "", "POST", "/table-sessions/exchange", map[string]any{"code": qr})
	cur := anon.want(200, "", "GET", "/table-sessions/current", nil)
	if cr := cur["credit"].(map[string]any); cr["signed_in"] != false {
		t.Fatalf("credit for a phone not signed in: %v", cr)
	}
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/table-sessions/current/credit", map[string]any{"expected": 0}, "Idempotency-Key", uniq("k"))

	// signed in, with nothing to spend: the round goes, the bill cannot be paid from a balance
	guest := verifiedCustomer(t)
	guest.want(409, "TABLE_SESSION_CLOSED", "POST", "/table-sessions/current/credit", map[string]any{"expected": 0}, "Idempotency-Key", uniq("k"))
	guest.want(200, "", "POST", "/table-sessions/exchange", map[string]any{"code": qr})
	guest.want(200, "", "POST", "/table-sessions/current/batches",
		map[string]any{"items": []map[string]any{{"item_id": f.itemID, "qty": 2}}, "expected_total": 13800}, "Idempotency-Key", uniq("k"))
	cur = guest.want(200, "", "GET", "/table-sessions/current", nil)
	cr := cur["credit"].(map[string]any)
	if cr["signed_in"] != true || cr["balance"].(float64) != 0 || cr["due"].(float64) <= 0 || cr["mine"] != false {
		t.Fatalf("credit for a signed-in guest: %v", cr)
	}
	guest.want(422, "VALIDATION", "POST", "/table-sessions/current/credit", map[string]any{"expected": 0})
	guest.want(409, "CREDIT_NONE", "POST", "/table-sessions/current/credit", map[string]any{"expected": 0}, "Idempotency-Key", uniq("k"))
}
