package httpapi_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// 全部订单 says whose customer wrote and was not read (docs/ORDER_UNREAD_DESIGN.md):
// the number of 客户消息, on every order of theirs, and on nobody else's.
func TestOrdersUnread(t *testing.T) {
	f := newFixture(t)
	ann, bob, owner := verifiedCustomer(t), verifiedCustomer(t), login(t, f.owner)
	me := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	annID := me(ann)
	cIM, bIM := fmt.Sprintf("c_%d", annID), fmt.Sprintf("b_%d", f.branchID)
	first, _ := f.order(t, ann)
	second, _ := f.order(t, ann)
	bobs, _ := f.order(t, bob)
	guest, _ := f.order(t, bob)
	if _, err := a.DB.Exec(context.Background(), `UPDATE orders SET customer_id = NULL WHERE id = $1`, guest); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	path := fmt.Sprintf("%s/chats/of-orders?ids=%d,%d,%d,%d", base, first, second, bobs, guest)
	check := func(what string, c *client, want map[string]any) {
		t.Helper()
		if got := c.want(200, "", "GET", path, nil)["unread"]; !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
	annsOrders := func(n float64) map[string]any {
		return map[string]any{fmt.Sprint(first): n, fmt.Sprint(second): n}
	}

	check("nobody wrote", owner, map[string]any{})
	for i := range 3 {
		if why := say(t, cIM, bIM, fmt.Sprintf("少放辣 %d", i), 0); why != "" {
			t.Fatalf("Ann writes: %q", why)
		}
	}
	check("Ann wrote 3", owner, annsOrders(3))
	if row := list(owner.want(200, "", "GET", base+"/chats", nil), "chats")[0].(map[string]any); row["unread"] != 3.0 {
		t.Fatalf("客户消息 has another number: %v", row["unread"])
	}
	// the store's own words are not unread to it, and its answer reads hers
	owner.want(200, "", "POST", fmt.Sprintf("%s/chats/%d/read", base, annID), nil)
	check("read", owner, map[string]any{})
	owner.want(200, "", "PUT", fmt.Sprintf("%s/chats/%d/mark", base, annID), map[string]any{"unread": true})
	check("marked unread by hand", owner, annsOrders(0))

	// for who may answer customers, at their own store
	login(t, f.kitchen).want(403, "FORBIDDEN", "GET", path, nil)
	login(t, newFixture(t).owner).want(404, "NOT_FOUND", "GET", path, nil)
	if got := owner.want(200, "", "GET", base+"/chats/of-orders", nil)["unread"]; !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("about no orders: %v", got)
	}
	owner.want(422, "VALIDATION", "GET", base+"/chats/of-orders?ids="+strings.Repeat("1,", 500)+"1", nil)

	// of another store's order nothing is said, and a person kept to some
	// brands is told of those whose conversation the order opens for them
	other := newFixture(t)
	theirs, _ := other.order(t, ann)
	if got := owner.want(200, "", "GET", fmt.Sprintf("%s/chats/of-orders?ids=%d", base, theirs), nil)["unread"]; !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("another store's order: %v", got)
	}
	var main int64
	if err := a.DB.QueryRow(context.Background(), `SELECT brand_id FROM orders WHERE id = $1`, first).Scan(&main); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		brand int64
		want  int
	}{{main, 2}, {main + 1_000_000, 0}} {
		got, err := a.OrderUnread(context.Background(), f.branchID, []int64{first, second, bobs, guest}, []int64{x.brand})
		if err != nil || len(got) != x.want {
			t.Fatalf("brand %d: %v, %v", x.brand, got, err)
		}
	}
}
