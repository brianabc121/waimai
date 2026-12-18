package httpapi_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// checkedPickup is the rider taking the order out after typing the ticket's
// last 3 digits, as every store checks it (docs/HANDOFF_CHECK_DESIGN.md Q2).
func checkedPickup(a *app.App, ctx context.Context, taskID, riderID int64) (*app.Order, error) {
	var no string
	if err := a.DB.QueryRow(ctx, `SELECT o.order_no FROM delivery_tasks t JOIN orders o ON o.id = t.order_id WHERE t.id=$1`,
		taskID).Scan(&no); err == nil {
		_, _ = a.RiderCheckTask(ctx, taskID, riderID, no[len(no)-3:])
	}
	return a.RiderPickup(ctx, taskID, riderID)
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// The store's switch on the dispatch desk (Q2) and the ticket printed (Q12).
func TestHandoffCheckOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk, kitchen, rider := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen), login(t, f.rider)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)
	if b := desk.want(200, "", "GET", board, nil); b["handoff_check"] != true {
		t.Fatalf("on for every store: %v", b["handoff_check"])
	}
	// the owner's, as the most a trip holds
	desk.want(403, "FORBIDDEN", "PUT", board+"/settings", map[string]any{"handoff_check": false})
	if r := owner.want(200, "", "PUT", board+"/settings", map[string]any{"handoff_check": false}); r["handoff_check"] != false {
		t.Fatalf("turned off: %v", r)
	}
	if b := desk.want(200, "", "GET", board, nil); b["handoff_check"] != false {
		t.Fatal("off on the board")
	}
	owner.want(200, "", "PUT", board+"/settings", map[string]any{"handoff_check": true})

	id, _ := f.order(t, verifiedCustomer(t))
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	packed(t, id)
	desk.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID,
		"orders": []map[string]any{{"id": id, "was": 0}}}, "Idempotency-Key", uniq("k"))
	task := rider.want(200, "", "GET", "/rider/tasks", nil)["tasks"].([]any)[0].(map[string]any)
	if task["check"].(map[string]any)["printed"] != false {
		t.Fatalf("no ticket yet: %v", task["check"])
	}
	// whoever reads the whole order prints its ticket (/ticket/:id); a station or a rider does not
	rider.want(403, "FORBIDDEN", "POST", fmt.Sprintf("/merchant/orders/%d/printed", id), nil)
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("/merchant/orders/%d/printed", id), nil)
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/printed", id), nil)
	task = rider.want(200, "", "GET", "/rider/tasks", nil)["tasks"].([]any)[0].(map[string]any)
	if task["check"].(map[string]any)["printed"] != true {
		t.Fatalf("printed: %v", task["check"])
	}
	if o := desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", id), nil); o["ticket_printed_at"] == nil || o["order_no"] == "" {
		t.Fatalf("the desk sees when, and the whole number: %v %v", o["ticket_printed_at"], o["order_no"])
	}
}
