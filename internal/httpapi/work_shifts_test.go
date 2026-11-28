package httpapi_test

import (
	"fmt"
	"testing"
)

// Work shifts over HTTP (docs/SHIFT_DESIGN.md §4, §8): everyone in the back
// office reads them, only the owner changes them, and the customer never
// sees which shift an order was placed in.
func TestWorkShiftsOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	url := fmt.Sprintf("/merchant/branches/%d/work-shifts", f.branchID)
	mgrName := uniq("mgr")
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/staff", f.branchID),
		map[string]any{"username": mgrName, "password": "password1", "display_name": "M", "role": "manager"})
	mgr := login(t, mgrName)

	if ws := desk.want(200, "", "GET", url, nil); ws["on"] != false || ws["current"] != nil {
		t.Fatalf("off by default: %v", ws)
	}
	body := map[string]any{"on": true, "shifts": []map[string]any{
		{"name": "早班", "start": "09:00", "end": "21:00"}, {"name": "晚班", "start": "21:00", "end": "09:00"}}}
	desk.want(403, "OWNER_ONLY", "PUT", url, body)
	mgr.want(403, "OWNER_ONLY", "PUT", url, body)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", url, nil)
	owner.want(400, "SHIFT_TIMES_OVERLAP", "PUT", url, map[string]any{"on": true, "shifts": []map[string]any{
		{"name": "早班", "start": "09:00", "end": "21:00"}, {"name": "晚班", "start": "20:00", "end": "09:00"}}})
	ws := owner.want(200, "", "PUT", url, body)
	if ws["on"] != true || ws["current"] == nil || ws["now"] == nil {
		t.Fatalf("switched on: %v", ws)
	}
	now := ws["now"].(map[string]any)
	shift := now["shift"].(map[string]any)

	// the store sees the shift on the order, the customer does not
	cust := verifiedCustomer(t)
	id, token := f.order(t, cust)
	o := desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", id), nil)
	if o["shift_day"] != now["shift_day"] || o["shift_name"] != shift["name"] {
		t.Fatalf("order at the desk: %v %v, now %v", o["shift_day"], o["shift_name"], now)
	}
	mine := cust.want(200, "", "GET", "/customer/orders/"+token, nil)
	if mine["public_no"] == nil {
		t.Fatalf("the customer's order: %v", mine)
	}
	if mine["shift_day"] != nil || mine["shift_name"] != nil || mine["shift_id"] != nil {
		t.Fatalf("the customer sees the shift: %v %v", mine["shift_day"], mine["shift_name"])
	}
}
