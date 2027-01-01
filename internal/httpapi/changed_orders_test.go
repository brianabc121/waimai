package httpapi_test

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// docs/PERFORMANCE_DESIGN.md P14: the order desk, the dispatch desk and the
// cooking progress read again just the orders a hint named: the same orders
// as in the whole list, none that is not on it any more, none of another
// store; the sums of the dispatch board are of all its orders.
func TestReadChangedOrders(t *testing.T) {
	f, other := newFixture(t), newFixture(t)
	owner, cust := login(t, f.owner), verifiedCustomer(t)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	var ids []int64
	for range 3 {
		id, _ := f.order(t, cust)
		owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
		ids = append(ids, id)
	}
	foreign, _ := other.order(t, verifiedCustomer(t))
	at := func(l any) (out []int64) {
		for _, o := range l.([]any) {
			out = append(out, int64(o.(map[string]any)["id"].(float64)))
		}
		return
	}
	ask := fmt.Sprintf("ids=%d,%d", ids[1], foreign)
	for _, path := range []string{"/orders?scope=active", "/progress?", "/dispatch?"} {
		all := owner.want(200, "", "GET", base+path, nil)
		if got := at(all["orders"]); !reflect.DeepEqual(got, ids) || all["order_ids"] != nil {
			t.Fatalf("%s: %v, order_ids %v", path, got, all["order_ids"])
		}
		some := owner.want(200, "", "GET", base+path+"&"+ask, nil)
		if got := at(some["orders"]); !reflect.DeepEqual(got, ids[1:2]) || !reflect.DeepEqual(some["orders"].([]any)[0], all["orders"].([]any)[1]) {
			t.Fatalf("%s, one order: %v", path, some["orders"])
		}
		if path != "/dispatch?" {
			continue
		}
		var every []int64
		for _, id := range some["order_ids"].([]any) {
			every = append(every, int64(id.(float64)))
		}
		if !reflect.DeepEqual(every, ids) {
			t.Fatalf("the board's orders: %v", every)
		}
		delete(all, "orders")
		delete(some, "orders")
		delete(some, "order_ids")
		for _, k := range []string{"now", "riders"} { // of the moment
			delete(all, k)
			delete(some, k)
		}
		if !reflect.DeepEqual(all, some) {
			t.Fatalf("the rest of the board changed:\n%v\n%v", all, some)
		}
	}
	// the kitchen's board is asked at its own address (docs/MERCHANT_PERF_DESIGN.md
	// SD14); nobody drives, so nothing is said of who is at the store
	board := fmt.Sprintf("/kitchen/branches/%d/board", f.branchID)
	all, some := owner.want(200, "", "GET", board, nil), owner.want(200, "", "GET", board+"?ids="+fmt.Sprint(ids[1]), nil)
	if got := at(some["orders"]); !reflect.DeepEqual(got, ids[1:2]) || !reflect.DeepEqual(some["orders"].([]any)[0], all["orders"].([]any)[1]) ||
		some["target_minutes"] != all["target_minutes"] || some["riders_in"] != nil || all["riders_in"] == nil {
		t.Fatalf("the kitchen, one order: %v", some)
	}
	// one that is not there: with it a rider may have left, so who is there is said
	if some = owner.want(200, "", "GET", board+"?"+ask, nil); len(some["orders"].([]any)) != 1 || some["riders_in"] == nil {
		t.Fatalf("the kitchen, one order and another store's: %v", some)
	}
	// the screen has a rider's order on it, not named: who is there is said
	// again, for one goes and comes without a word (review 1184f67 B28b-2)
	if some = owner.want(200, "", "GET", board+"?ids="+fmt.Sprint(ids[1])+"&riders=1", nil); len(some["orders"].([]any)) != 1 || some["riders_in"] == nil {
		t.Fatalf("the kitchen, one order, with riders on the screen: %v", some)
	}
	owner.want(422, "VALIDATION", "GET", board+"?ids=x", nil)
	// gone from the list: it does not come back
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/cancel", ids[1]), map[string]any{"reason": "test"})
	if got := at(owner.want(200, "", "GET", base+"/orders?scope=active&"+ask, nil)["orders"]); len(got) != 0 {
		t.Fatalf("a cancelled order: %v", got)
	}
	for _, bad := range []string{"x", "1,,2", "0", "-1", strings.Repeat("1,", 20) + "1"} {
		owner.want(422, "VALIDATION", "GET", base+"/orders?scope=active&ids="+bad, nil)
	}
}

// Whom a store's stream tells which order changed: those who may read the
// store's orders, and the kitchen. The rider and the customer hear a plain
// "read again".
func TestStreamNamesOrdersToTheDesk(t *testing.T) {
	f := newFixture(t)
	owner, kitchen, rider, cust := login(t, f.owner), login(t, f.kitchen), login(t, f.rider), verifiedCustomer(t)
	id, token := f.order(t, cust)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	listen := func(c *client, path string) func() string {
		req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/api/v1"+path, nil)
		req.Header.Set("X-Forwarded-For", c.ip)
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, resp, err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		in := bufio.NewScanner(resp.Body)
		next := func(event string) string {
			for in.Scan() {
				if in.Text() == "event: "+event && in.Scan() {
					return strings.TrimPrefix(in.Text(), "data: ")
				}
			}
			t.Fatalf("%s: the stream ended", path)
			return ""
		}
		next("ready")
		return func() string { return next("refresh") }
	}
	desk := listen(owner, fmt.Sprintf("/merchant/branches/%d/events", f.branchID))
	pass := listen(kitchen, fmt.Sprintf("/merchant/branches/%d/events", f.branchID))
	road := listen(rider, fmt.Sprintf("/merchant/branches/%d/events", f.branchID))
	home := listen(cust, "/customer/orders/"+token+"/events")
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	want := fmt.Sprintf(`{"n":1,"orders":[%d]}`, id)
	if a, b := desk(), pass(); a != want || b != want {
		t.Errorf("the desk heard %s, the kitchen %s", a, b)
	}
	if a, b := road(), home(); a != `{"n":1}` || b != `{"n":1}` {
		t.Errorf("the rider heard %s, the customer %s", a, b)
	}
}
