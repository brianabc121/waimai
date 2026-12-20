package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// TestPresenceOverHTTP: the pages say they are in view, and the other side
// of a conversation sees "在线" (docs/IM_UX_DESIGN.md §6.18). The store is
// online while someone who answers its customers has its back office in
// view: not its kitchen, not the platform looking at it.
func TestPresenceOverHTTP(t *testing.T) {
	f, f2 := newFixture(t), newFixture(t)
	cust, admin := verifiedCustomer(t), adminClient(t)
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if _, err := a.DB.Exec(context.Background(), `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1, $2)`, custID, f.branchID); err != nil {
		t.Fatal(err)
	}
	chatPath := fmt.Sprintf("/merchant/branches/%d/chats/%d", f.branchID, custID)
	online := func(v map[string]any) any {
		p, _ := v["presence"].(map[string]any)
		if p == nil {
			return nil
		}
		return p["online"]
	}

	// nobody signed in is nobody
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/presence", map[string]any{})
	if got := online(owner.want(200, "", "GET", chatPath, nil)); got != nil {
		t.Fatalf("a customer never seen: %v", got)
	}
	cust.want(200, "", "POST", "/customer/presence", map[string]any{})
	if got := online(owner.want(200, "", "GET", chatPath, nil)); got != true {
		t.Fatalf("the customer's page in view: %v", got)
	}
	if got := online(cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)); got != nil {
		t.Fatalf("the store never seen: %v", got)
	}
	// the kitchen answers no messages; the platform looking at a store is
	// not the store, nor is another store's owner
	kitchen.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/presence", f.branchID), map[string]any{})
	admin.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/presence", f.branchID), map[string]any{})
	login(t, f2.owner).want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/presence", f.branchID), map[string]any{})
	if got := online(cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)); got != nil {
		t.Fatalf("the kitchen, the platform or another store made the store online: %v", got)
	}
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/presence", f.branchID), map[string]any{})
	if got := online(cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)); got != true {
		t.Fatalf("the owner's back office in view: %v", got)
	}
	// the platform
	admin.want(200, "", "POST", "/admin/presence", map[string]any{})
	if got := online(cust.want(200, "", "GET", "/customer/support", nil)); got != true {
		t.Fatalf("the platform's back office in view: %v", got)
	}
	// the order popup asks for one order's customer (beside 联系顾客)
	oid, _ := f.order(t, cust)
	orderPath := fmt.Sprintf("/merchant/branches/%d/orders/%d/presence", f.branchID, oid)
	if got := owner.want(200, "", "GET", orderPath, nil); got["registered"] != true || online(got) != true {
		t.Fatalf("the order's customer here: %v", got)
	}
	if _, err := a.DB.Exec(context.Background(), `UPDATE orders SET customer_id=NULL WHERE id=$1`, oid); err != nil {
		t.Fatal(err)
	}
	if got := owner.want(200, "", "GET", orderPath, nil); got["registered"] != false || got["presence"] != nil {
		t.Fatalf("an order without an account: %v", got)
	}
	login(t, f2.owner).want(404, "NOT_FOUND", "GET", orderPath, nil)
	// the customer puts the page away; then hides theirs
	cust.want(200, "", "POST", "/customer/presence", map[string]any{"away": true})
	if got := online(owner.want(200, "", "GET", chatPath, nil)); got != false {
		t.Fatalf("the customer's page away: %v", got)
	}
	set := cust.want(200, "", "PUT", "/customer/message-settings", map[string]any{"show_online": false})
	if set["show_online"] != false {
		t.Fatalf("message settings: %v", set)
	}
	if got := online(owner.want(200, "", "GET", chatPath, nil)); got != nil {
		t.Fatalf("a customer who hides theirs: %v", got)
	}
	// the workbench
	login(t, f.rider).want(200, "", "POST", "/work/presence", map[string]any{})
}
