package httpapi_test

import (
	"fmt"
	"slices"
	"testing"
)

func permsOf(t *testing.T, c *client) []string {
	t.Helper()
	me := c.want(200, "", "GET", "/auth/me", nil)
	out := []string{}
	for _, p := range me["roles"].([]any)[0].(map[string]any)["perms"].([]any) {
		out = append(out, p.(string))
	}
	return out
}

// The owner decides what order takers and managers may do
// (docs/STAFF_ACCESS_DESIGN.md §6): the defaults are what the roles could do
// before, a change applies on the next request, and only the owner sees or
// changes the table.
func TestRolePermissions(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	permsURL := fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID)
	staffURL := fmt.Sprintf("/merchant/branches/%d/staff", f.branchID)
	mgrName := uniq("mgr")
	owner.want(200, "", "POST", staffURL, map[string]any{"username": mgrName, "password": "password1", "display_name": "M", "role": "manager"})
	mgr := login(t, mgrName)

	// defaults
	if p := permsOf(t, desk); !slices.Contains(p, "order.cancel") || slices.Contains(p, "bills") {
		t.Fatalf("cashier defaults: %v", p)
	}
	if p := permsOf(t, mgr); !slices.Contains(p, "bills") || !slices.Contains(p, "staff.manage") {
		t.Fatalf("manager defaults: %v", p)
	}
	// store credit (docs/REFUND_BALANCE_DESIGN.md §6.4): managers by default, not order takers
	if p := permsOf(t, desk); slices.Contains(p, "wallet.refund") || slices.Contains(p, "wallet.view") {
		t.Fatalf("cashier has store credit: %v", p)
	}
	if p := permsOf(t, mgr); !slices.Contains(p, "wallet.refund") || !slices.Contains(p, "wallet.view") {
		t.Fatalf("manager lacks store credit: %v", p)
	}
	if !slices.Contains(permsOf(t, mgr), "chat.rider_view") || slices.Contains(permsOf(t, desk), "chat.rider_view") {
		t.Fatalf("rider chats: managers by default, order takers not")
	}
	if !slices.Contains(permsOf(t, mgr), "chat.assistant") || slices.Contains(permsOf(t, desk), "chat.assistant") {
		t.Fatalf("assistant settings: managers by default, order takers not")
	}
	if !slices.Contains(permsOf(t, mgr), "card.send") || slices.Contains(permsOf(t, desk), "card.send") {
		t.Fatalf("sending cards to customers by conditions: managers by default, order takers not")
	}
	if !slices.Contains(permsOf(t, mgr), "hire.manage") || slices.Contains(permsOf(t, desk), "hire.manage") {
		t.Fatalf("hiring: managers by default, order takers not (Q33)")
	}
	// stored value adds stored.topup and stored.cashout (docs/STORED_VALUE_DESIGN.md),
	// work shifts add cash.count (docs/SHIFT_DESIGN.md §8), reading rider chats
	// adds chat.rider_view (docs/RIDER_CHAT_DESIGN.md §7.1), the message
	// assistant's settings add chat.assistant (docs/MESSAGE_ASSISTANT_DESIGN.md §7.5),
	// sending cards to customers by conditions adds card.send (docs/CARD_MESSAGE_DESIGN.md §8),
	// the store's posts add post.write (docs/FEED_PLAZA_DESIGN.md §5.1),
	// hiring adds hire.manage (docs/SECONDHAND_JOBS_DESIGN.md §7.2),
	// customer groups add group.manage (docs/CUSTOMER_GROUP_DESIGN.md §9.1, Q19)
	if !slices.Contains(permsOf(t, mgr), "group.manage") || slices.Contains(permsOf(t, desk), "group.manage") {
		t.Fatalf("managing customer groups: managers by default, order takers not")
	}
	// service orders add service.orders and service.schedule (docs/ORDER_KIND_DESIGN.md §8.5):
	// both for managers, service orders only for order takers
	if !slices.Contains(permsOf(t, desk), "service.orders") || slices.Contains(permsOf(t, desk), "service.schedule") ||
		!slices.Contains(permsOf(t, mgr), "service.schedule") {
		t.Fatalf("service orders: order takers see them, the timetable is the managers'")
	}
	// parcels add parcel.inbound, parcel.pack, parcel.pickup, parcel.batch and
	// parcel.lines (docs/PARCEL_DESIGN.md §16), and parcel.claims (§18):
	// managers by default, order takers not
	if !slices.Contains(permsOf(t, mgr), "parcel.claims") || slices.Contains(permsOf(t, desk), "parcel.claims") {
		t.Fatalf("parcel claims: managers by default, order takers not")
	}
	// training manuals add training.manage and training.signoff
	// (docs/TRAINING_DESIGN.md §14): managers by default, order takers not
	if !slices.Contains(permsOf(t, mgr), "training.manage") || slices.Contains(permsOf(t, desk), "training.manage") ||
		!slices.Contains(permsOf(t, mgr), "training.signoff") {
		t.Fatalf("training manuals: managers by default, order takers not")
	}
	// warnings and praise (docs/STAFF_REQUEST_DESIGN.md §11): managers by
	// default, order takers not
	if !slices.Contains(permsOf(t, mgr), "discipline.manage") || slices.Contains(permsOf(t, desk), "discipline.manage") {
		t.Fatalf("discipline: managers by default, order takers not")
	}
	// confirming staff's asks to send goods back (docs/INVENTORY_FORM_DESIGN.md
	// §11): managers by default, order takers not
	if !slices.Contains(permsOf(t, mgr), "inventory.return_confirm") || slices.Contains(permsOf(t, desk), "inventory.return_confirm") {
		t.Fatalf("return asks: managers by default, order takers not")
	}
	// the store's statistics (docs/FAIL_WASTE_STATS_DESIGN.md §4.1, Q6):
	// managers by default, order takers not
	if !slices.Contains(permsOf(t, mgr), "report.view") || slices.Contains(permsOf(t, desk), "report.view") {
		t.Fatalf("store statistics: managers by default, order takers not")
	}
	// listing homes (docs/HOMES_DESIGN.md FY52): managers by default, order takers not
	if !slices.Contains(permsOf(t, mgr), "house.write") || slices.Contains(permsOf(t, desk), "house.write") {
		t.Fatalf("homes: managers by default, order takers not")
	}
	if p := permsOf(t, owner); len(p) != 74 {
		t.Fatalf("owner: %d perms", len(p))
	}
	mgr.want(403, "OWNER_ONLY", "GET", permsURL, nil)
	desk.want(403, "OWNER_ONLY", "GET", permsURL, nil)
	tbl := owner.want(200, "", "GET", permsURL, nil)
	if tbl["cashier_count"].(float64) != 1 || tbl["manager_count"].(float64) != 1 {
		t.Fatalf("counts: %v", tbl)
	}

	cust := verifiedCustomer(t)
	id, _ := f.order(t, cust)
	o := desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", id), nil)
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{"expected_version": o["version"]})
	billsURL := fmt.Sprintf("/merchant/branches/%d/cash-collections", f.branchID)
	mgr.want(200, "", "GET", billsURL, nil)

	// The owner takes cancelling away from order takers and bills from managers.
	// Order takers keep "see orders" whatever is sent; "manage staff" brings "see staff".
	out := owner.want(200, "", "PUT", permsURL, map[string]any{
		"cashier": []string{"order.handle", "table.use", "member.view"},
		"manager": []string{"order.view", "order.handle", "order.cancel", "staff.manage"},
	})
	cashier := out["cashier"].([]any)
	if len(cashier) != 4 || cashier[0] != "order.view" {
		t.Fatalf("cashier saved: %v", cashier)
	}
	if m := out["manager"].([]any); !slices.Contains(m, any("staff.view")) || slices.Contains(m, any("bills")) {
		t.Fatalf("manager saved: %v", m)
	}
	o = desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", id), nil)
	desk.want(403, "FORBIDDEN", "POST", fmt.Sprintf("/merchant/orders/%d/cancel", id), map[string]any{"expected_version": o["version"], "reason": "x"})
	desk.want(403, "FORBIDDEN", "GET", fmt.Sprintf("/merchant/branches/%d/chats", f.branchID), nil)
	mgr.want(403, "FORBIDDEN", "GET", billsURL, nil)
	mgr.want(200, "", "GET", staffURL, nil)
	mgr.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/cancel", id), map[string]any{"expected_version": o["version"], "reason": "x"})

	// unknown permissions are refused; only the owner saves
	owner.want(422, "VALIDATION", "PUT", permsURL, map[string]any{"cashier": []string{"root"}, "manager": []string{}})
	mgr.want(403, "OWNER_ONLY", "PUT", permsURL, map[string]any{"cashier": []string{}, "manager": []string{"bills"}})

	// restoring the defaults gives everything back
	def := owner.want(200, "", "GET", permsURL, nil)["catalog"].([]any)
	var c, m []string
	for _, d := range def {
		d := d.(map[string]any)
		if d["cashier"] == true {
			c = append(c, d["code"].(string))
		}
		if d["manager"] == true {
			m = append(m, d["code"].(string))
		}
	}
	owner.want(200, "", "PUT", permsURL, map[string]any{"cashier": c, "manager": m})
	mgr.want(200, "", "GET", billsURL, nil)
	desk.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/chats", f.branchID), nil)
}
