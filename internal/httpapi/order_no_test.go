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

// What a customer's pages get never carries our running number of an order
// (docs/ORDER_NO_DESIGN.md §5.2, Q9): not the answer to placing it, not the
// order page or the list, not the chat with the store or support, not the
// store credit lines. They know an order by its number and its link.
func TestCustomerSeesNoOrderIDs(t *testing.T) {
	f := newFixture(t)
	cust := verifiedCustomer(t)
	q := cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"zone_id": f.zoneID, "items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
	placed := cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"],
		"customer_name": "Ann", "address_line": "1 Main"}, "Idempotency-Key", uniq("key"))
	id := placedID(t, placed)
	token := placed["access_token"].(string)
	if !orderno.Valid(fmt.Sprint(placed["order_no"])) {
		t.Fatalf("the answer to placing it: %v", placed)
	}
	pages := map[string]map[string]any{
		"placed":     placed,
		"order page": cust.want(200, "", "GET", "/customer/orders/"+token, nil),
		"orders":     cust.want(200, "", "GET", "/customer/orders", nil),
		"chat":       cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil),
		"chats":      cust.want(200, "", "GET", "/customer/chats", nil),
		"support":    cust.want(200, "", "GET", "/customer/support", nil),
	}
	if pages["order page"]["order_no"] != placed["order_no"] {
		t.Fatalf("the order page's number: %v", pages["order page"]["order_no"])
	}
	for name, page := range pages {
		if where := orderIDIn(page, id, ""); where != "" {
			t.Fatalf("the customer's %s carries the order's id at %s: %v", name, where, page)
		}
	}
	if _, ok := pages["order page"]["id"]; ok {
		t.Fatalf("the order page has an id: %v", pages["order page"]["id"])
	}
}

// orderIDIn says where in v an order id shows: under order_id, order or
// object_id anywhere, or as the id of the page itself.
func orderIDIn(v any, id int64, at string) string {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			path := at + "." + k
			if n, ok := e.(float64); ok && int64(n) == id && (k == "order_id" || k == "order" || k == "object_id" || (k == "id" && at == "")) {
				return path
			}
			if w := orderIDIn(e, id, path); w != "" {
				return w
			}
		}
	case []any:
		for i, e := range x {
			if w := orderIDIn(e, id, fmt.Sprintf("%s[%d]", at, i)); w != "" {
				return w
			}
		}
	}
	return ""
}
