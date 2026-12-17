package httpapi_test

import (
	"context"
	"fmt"
	"net/url"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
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

// The customer's rider chat goes by the order's number (docs/ORDER_NO_DESIGN.md
// §5.2): the chat, the list, the inbox row, the search and the settings; the
// order's internal id there is not found.
func TestCustomerRiderChatByOrderNo(t *testing.T) {
	f := newFixture(t)
	owner, rider := login(t, f.owner), login(t, f.rider)
	cust := verifiedCustomer(t)
	id, token := f.order(t, cust)
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{"expected_version": 1})
	o := packed(t, id)
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/assign-rider", id), map[string]any{"rider_id": f.riderID, "expected_version": o["version"]})
	no := o["order_no"].(string)
	rider.want(200, "", "POST", fmt.Sprintf("/rider/chat/%d/messages", id), map[string]any{"kind": "text", "text": "到楼下了"})

	pages := map[string]map[string]any{
		"chat":  cust.want(200, "", "GET", "/customer/rider-chat/"+token, nil),
		"chats": cust.want(200, "", "GET", "/customer/rider-chats", nil),
		"inbox": cust.want(200, "", "GET", "/customer/inbox", nil),
		"find":  cust.want(200, "", "GET", "/customer/inbox/rider/"+no+"/find?q="+url.QueryEscape("楼下"), nil),
	}
	for name, page := range pages {
		if where := orderIDIn(page, id, ""); where != "" {
			t.Fatalf("the customer's %s carries the order's id at %s: %v", name, where, page)
		}
	}
	if pages["chat"]["order_no"] != no {
		t.Fatalf("the chat's order: %v", pages["chat"]["order_no"])
	}
	var row map[string]any
	for _, r := range pages["inbox"]["rows"].([]any) {
		if r := r.(map[string]any); r["kind"] == "rider" {
			row = r
		}
	}
	if row == nil || row["key"] != no || row["id"] != float64(0) {
		t.Fatalf("the inbox row: %v", row)
	}
	if hits := pages["find"]["hits"].([]any); len(hits) != 1 || hits[0].(map[string]any)["key"] != no {
		t.Fatalf("found in the chat: %v", hits)
	}
	cust.want(200, "", "PUT", "/customer/inbox/rider/"+no, map[string]any{"pin": true})
	cust.want(200, "", "GET", "/customer/inbox/rider/"+no+"/media", nil)
	cust.want(404, "NOT_FOUND", "PUT", fmt.Sprintf("/customer/inbox/rider/%d", id), map[string]any{"pin": true})
	verifiedCustomer(t).want(404, "NOT_FOUND", "GET", "/customer/inbox/rider/"+no+"/media", nil)
}

// The open API, its webhooks and the delivery platforms name an order by
// its number (docs/ORDER_NO_DESIGN.md §5.2, §6.4): a path takes it, spaces
// and all; our running number, a number with a wrong check digit and
// another store's order are not there; a review's brief, a stock move and
// a member's order history name the order by it too.
func TestOpenNamesOrdersByNumber(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermInventoryDaily}})
	erp := newOpenCall(t, token)
	_, theirs := newOpenKey(t, twoStepOwner(t, other), other.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	id, _ := f.order(t, verifiedCustomer(t))
	no := orderNo(t, id)

	_, got := erp.want(200, "", "GET", "/orders/"+no)
	if d := got["data"].(map[string]any); d["id"] != no || d["number"] == no {
		t.Fatalf("the order: id %v, number %v", d["id"], d["number"])
	}
	erp.want(200, "", "GET", "/orders/"+no[:8]+"%20"+no[8:14]+"%20"+no[14:])
	erp.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/orders/%d", id))
	erp.want(404, "NOT_FOUND", "GET", "/orders/"+no[:19]+string('0'+(no[19]-'0'+1)%10))
	newOpenCall(t, theirs).want(404, "NOT_FOUND", "GET", "/orders/"+no)

	// a review's brief (review.created)
	var rid int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, comment, display_name)
		VALUES ($1, $2, 5, 5, 5, '好喝', 'A') RETURNING id`, f.branchID, id).Scan(&rid); err != nil {
		t.Fatal(err)
	}
	if brief, _, err := a.OpenBrief(ctx, "review", rid, f.branchID); err != nil || brief["order_id"] != no {
		t.Fatalf("the review's brief: %v %v", brief, err)
	}

	// a stock move the order made: the order as the paths take it, and the
	// store's own number of it
	var stock int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO stock_items (merchant_id, class, name, unit)
		SELECT merchant_id, 'raw', 'milk', 'ml' FROM branches WHERE id=$1 RETURNING id`, f.branchID).Scan(&stock); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO stock_moves (branch_id, stock_item_id, kind, qty, amount, order_id)
		VALUES ($1, $2, 'sale', -200, 0, $3)`, f.branchID, stock, id); err != nil {
		t.Fatal(err)
	}
	_, moves := erp.want(200, "", "GET", fmt.Sprintf("/stores/%d/stock/moves", f.branchID))
	var public string
	_ = a.DB.QueryRow(ctx, `SELECT public_no FROM orders WHERE id=$1`, id).Scan(&public)
	if mv := moves["data"].([]any)[0].(map[string]any); mv["order_id"] != no || mv["order_number"] != public || mv["order_no"] != nil {
		t.Fatalf("the stock move: %v", mv)
	}
}
