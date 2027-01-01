package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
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

// leaves has the store's rider set off with a packed order: from then on
// they and the customer can write to each other (docs/RIDER_VERIFY_DESIGN.md §4).
func (f *fixture) leaves(t *testing.T, orderID int64) {
	t.Helper()
	o, err := a.AssignRider(context.Background(), orderID, f.riderID, app.Actor{Type: "staff"})
	if err == nil {
		_, err = checkedPickup(a, context.Background(), o.Delivery.ID, f.riderID)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// ticketTail is the last 3 digits of the order's number, as on its ticket.
func ticketTail(a *app.App, ctx context.Context, orderID int64) string {
	var no string
	if err := a.DB.QueryRow(ctx, `SELECT order_no FROM orders WHERE id=$1`, orderID).Scan(&no); err != nil || len(no) < 3 {
		return ""
	}
	return no[len(no)-3:]
}

// checkedHandoff is the staff handing an order over after typing the last
// 3 digits on its bag's ticket (docs/HANDOFF_CHECK_DESIGN.md §6.1).
func checkedHandoff(a *app.App, ctx context.Context, orderID int64, actor app.Actor) (*app.Order, error) {
	return a.StaffHandoffChecked(ctx, orderID, ticketTail(a, ctx, orderID), actor)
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
	// the owner's, on the 进阶功能 page (F7 of docs/MERCHANT_FEATURES_DESIGN.md)
	feature := fmt.Sprintf("/merchant/branches/%d/features/handoff_check", f.branchID)
	desk.want(403, "OWNER_ONLY", "POST", feature, map[string]any{"on": false})
	owner.want(200, "", "POST", feature, map[string]any{"on": false})
	if b := desk.want(200, "", "GET", board, nil); b["handoff_check"] != false {
		t.Fatal("off on the board")
	}
	// the dispatch settings no longer switch it
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"handoff_check": true})
	owner.want(200, "", "POST", feature, map[string]any{"on": true})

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

// The open API hands a delivery over with the digits too (§6.1): missing,
// wrong (and not whose), right; its description says so.
func TestHandoffCheckOpenAPI(t *testing.T) {
	f := newFixture(t)
	desk := login(t, f.cashier)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderHandle}})
	erp := newOpenCall(t, token)

	id, _ := f.order(t, verifiedCustomer(t))
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	packed(t, id)
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/dispatch/assign", f.branchID), map[string]any{"rider_id": f.riderID,
		"orders": []map[string]any{{"id": id, "was": 0}}}, "Idempotency-Key", uniq("k"))
	path := "/orders/" + orderNo(t, id) + "/handoff"
	tail := ticketTail(a, context.Background(), id)
	wrong := "000"
	for i := 1; wrong == tail; i++ {
		wrong = fmt.Sprintf("%03d", i)
	}

	_, out, _ := erp.write(422, "CHECK_REQUIRED", "POST", path, nil, "Idempotency-Key", uniq("k"))
	if d := out["error"].(map[string]any)["details"].(map[string]any); d["orders"] != nil || d["field"] != "check_digits" {
		t.Fatalf("a key is told the field, not the orders: %v", d)
	}
	_, out, _ = erp.write(422, "CHECK_WRONG", "POST", path, map[string]any{"check_digits": wrong}, "Idempotency-Key", uniq("k"))
	if d := out["error"].(map[string]any)["details"].(map[string]any); d["other"] != nil {
		t.Fatalf("a key is not told whose bag: %v", d)
	}
	_, out, _ = erp.write(200, "", "POST", path, map[string]any{"check_digits": tail}, "Idempotency-Key", uniq("k"))
	if d := out["data"].(map[string]any); d["fulfillment_status"] != "out_for_delivery" {
		t.Fatalf("handed over: %v", d)
	}
	_, _, doc := newOpenCall(t, "").do("GET", "/openapi.json")
	if raw, _ := json.Marshal(doc); !strings.Contains(string(raw), "check_digits") || !strings.Contains(string(raw), "CHECK_REQUIRED") {
		t.Fatal("the description says check_digits")
	}
}
