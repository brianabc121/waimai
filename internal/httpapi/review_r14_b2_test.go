package httpapi_test

import (
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 1184f67 (R14), batch 2 (permissions and privacy), over HTTP.

// B58-3: the 已删除 list is for who may cancel an order, a person's or a
// key's; who only sees the orders is refused, whichever page asks.
func TestR14DeletedListNeedsCancel(t *testing.T) {
	f := newFixture(t)
	owner, desk := twoStepOwner(t, f), login(t, f.cashier)
	path := fmt.Sprintf("/merchant/branches/%d/orders", f.branchID)
	lists := []string{path + "?scope=deleted", path + "?all=1&scope=deleted"}
	for _, p := range lists {
		desk.want(200, "", "GET", p, nil)
	}
	tb := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), nil)
	cashier := []string{}
	for _, p := range tb["cashier"].([]any) {
		if p != "order.cancel" {
			cashier = append(cashier, p.(string))
		}
	}
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), map[string]any{"cashier": cashier, "manager": tb["manager"]})
	for _, p := range lists {
		desk.want(403, "FORBIDDEN", "GET", p, nil)
		owner.want(200, "", "GET", p, nil)
	}
	desk.want(200, "", "GET", path+"?scope=history", nil)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}, "pii": true})
	key := keyed(t, token)
	key.want(200, "", "GET", path+"?scope=history", nil, "Authorization", "Bearer "+token, "X-Requested-With", "")
	if st, out := key.do("GET", lists[0], nil, "Authorization", "Bearer "+token, "X-Requested-With", ""); st != 403 {
		t.Fatalf("a key without order.cancel reads what was deleted: %d %v", st, out)
	}
}

// B28b-3: the kitchen sees that a courier comes and who, not the link to
// follow them by: it ends at the customer's door.
func TestR14KitchenHasNoTrackingLink(t *testing.T) {
	f := newFixture(t)
	desk := login(t, f.cashier)
	id, _ := f.order(t, verifiedCustomer(t))
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	const link = "https://share.lalamove.com/r14"
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/courier", id), map[string]any{"service": "Lalamove", "rider": "Jun", "track_url": link},
		"Idempotency-Key", uniq("k"))
	courier := func(c *client, path string) map[string]any {
		t.Helper()
		for _, o := range c.want(200, "", "GET", fmt.Sprintf(path, f.branchID), nil)["orders"].([]any) {
			if o := o.(map[string]any); o["id"] == float64(id) {
				if c, ok := o["courier"].(map[string]any); ok {
					return c
				}
			}
		}
		t.Fatalf("no courier on the order at %s", path)
		return nil
	}
	if c := courier(desk, "/merchant/branches/%d/orders"); c["track_url"] != link || c["rider"] != "Jun" {
		t.Fatalf("the desk reads %v", c)
	}
	if c := courier(login(t, f.kitchen), "/kitchen/branches/%d/board"); c["track_url"] != "" && c["track_url"] != nil || c["rider"] != "Jun" || c["service"] != "Lalamove" {
		t.Fatalf("the kitchen reads %v", c)
	}
}
