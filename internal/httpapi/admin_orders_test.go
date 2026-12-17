package httpapi_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// The platform's 订单查询 page (docs/ORDER_NO_DESIGN.md §6.3, Q10): a whole
// order number finds the order over the platform, spaces and all; a wrong
// check digit is 422; its last 6 digits or the store's own number need the
// day, the store or the phone; the order reads with the customer's phone
// cut, and whole only once the platform said why (查看记录). Stores do not
// reach the page.
func TestAdminFindsOrders(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cust := verifiedCustomer(t)
	id, _ := f.order(t, cust)
	no := orderNo(t, id)
	var store, public, phone string
	if err := a.DB.QueryRow(ctx, `SELECT b.name, o.public_no, o.customer_phone FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.id=$1`, id).Scan(&store, &public, &phone); err != nil {
		t.Fatal(err)
	}
	admin := adminClient(t)
	find := func(status int, code string, q url.Values) []any {
		t.Helper()
		out := admin.want(status, code, "GET", "/admin/orders?"+q.Encode(), nil)
		l, _ := out["orders"].([]any)
		return l
	}
	only := func(l []any, what string) map[string]any {
		t.Helper()
		for _, x := range l {
			if h := x.(map[string]any); int64(h["id"].(float64)) == id {
				return h
			}
		}
		t.Fatalf("%s: order %d not found in %v", what, id, l)
		return nil
	}

	h := only(find(200, "", url.Values{"q": {no}}), "the whole number")
	if h["order_no"] != no || h["store"] != store || !strings.Contains(h["phone"].(string), "•") || h["phone"] == phone {
		t.Fatalf("a hit: %v", h)
	}
	only(find(200, "", url.Values{"q": {no[:8] + " " + no[8:14] + " " + no[14:]}}), "with spaces")
	find(422, "ORDER_NO_WRONG", url.Values{"q": {no[:19] + string('0'+(no[19]-'0'+1)%10)}})
	tail := no[14:]
	find(422, "ORDER_NEED_MORE", url.Values{"q": {tail}})
	find(422, "ORDER_NEED_MORE", url.Values{"q": {public}})
	day := no[:4] + "-" + no[4:6] + "-" + no[6:8] // the store's day the number starts with
	only(find(200, "", url.Values{"q": {tail}, "date": {day}}), "the tail on its day")
	only(find(200, "", url.Values{"q": {tail}, "store": {store}}), "the tail at its store")
	only(find(200, "", url.Values{"q": {tail}, "phone": {phone[len(phone)-8:]}}), "the tail with the phone")
	only(find(200, "", url.Values{"q": {public}, "store": {store}}), "the store's number at the store")
	only(find(200, "", url.Values{"phone": {phone}}), "the phone alone")
	if l := find(200, "", url.Values{"q": {tail}, "date": {"2020-01-01"}}); len(l) != 0 {
		t.Fatalf("another day: %v", l)
	}
	find(422, "VALIDATION", url.Values{"q": {tail}, "date": {"15/12/2026"}})
	find(422, "VALIDATION", url.Values{"q": {tail}, "phone": {"123"}})

	// the order: the customer's phone cut, its store, its conversations
	card := admin.want(200, "", "GET", fmt.Sprintf("/admin/orders/%d", id), nil)
	o := card["order"].(map[string]any)
	st := card["store"].(map[string]any)
	if o["order_no"] != no || o["public_no"] != public || o["customer_phone"] == phone || !strings.Contains(o["customer_phone"].(string), "•") ||
		st["name"] != store || int64(st["branch_id"].(float64)) != f.branchID || card["chats"] == nil {
		t.Fatalf("the order: %v", card)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/orders/999999999", nil)

	// the phone whole: say why first; the look is kept
	admin.want(400, "VIEW_REASON", "GET", fmt.Sprintf("/admin/orders/%d/contacts", id), nil)
	got := admin.want(200, "", "GET", fmt.Sprintf("/admin/orders/%d/contacts?reason=support", id), nil)
	if got["phone"] != phone {
		t.Fatalf("contacts: %v", got)
	}
	var kept int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_view_logs WHERE kind='order' AND target_id=$1 AND reason='support'`, id).
		Scan(&kept); err != nil || kept != 1 {
		t.Fatalf("the look kept %d times: %v", kept, err)
	}

	// a store's people do not reach it
	login(t, f.owner).want(401, "UNAUTHENTICATED", "GET", "/admin/orders?q="+no, nil) // the platform signs in apart
	newClient(t).want(401, "UNAUTHENTICATED", "GET", "/admin/orders?q="+no, nil)
}
