package httpapi_test

import (
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/orderno"
)

// The order number on the customer's order page and the store's order, and
// the store's lookup by number (docs/ORDER_NO_DESIGN.md §4.6, §6.1, §6.2):
// staff of the store find it; a wrong check digit is 422; to another store's
// staff the store is not there.
func TestOrderNoRoutes(t *testing.T) {
	f := newFixture(t)
	cust := verifiedCustomer(t)
	id, token := f.order(t, cust)
	page := cust.want(200, "", "GET", "/customer/orders/"+token, nil)
	no, _ := page["order_no"].(string)
	if !orderno.Valid(no) {
		t.Fatalf("customer's order page: order_no %v", page["order_no"])
	}
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	o := owner.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", id), nil)
	if o["order_no"] != no {
		t.Fatalf("store's order: %v, customer's %s", o["order_no"], no)
	}

	path := fmt.Sprintf("/merchant/branches/%d/order-lookup?q=", f.branchID)
	for _, q := range []string{no, no[:8] + "%20" + no[8:14] + "%20" + no[14:], no[14:]} {
		hits := cashier.want(200, "", "GET", path+q, nil)["orders"].([]any)
		if len(hits) != 1 || hits[0].(map[string]any)["id"] != float64(id) || hits[0].(map[string]any)["order_no"] != no {
			t.Fatalf("lookup %s: %v", q, hits)
		}
	}
	wrong := no[:19] + string('0'+(no[19]-'0'+1)%10)
	cashier.want(422, "ORDER_NO_WRONG", "GET", path+wrong, nil)
	if hits := cashier.want(200, "", "GET", path+"Hippo-1", nil)["orders"].([]any); len(hits) != 0 {
		t.Fatalf("a store number looked up: %v", hits)
	}

	// another store's owner (the store is not theirs to see), and someone not signed in
	other := newFixture(t)
	login(t, other.owner).want(404, "NOT_FOUND", "GET", path+no, nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", path+no, nil)
}
