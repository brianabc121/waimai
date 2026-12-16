package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// packed makes every item of the order and packs it, as the kitchen would,
// and returns the order as the desk reads it.
func packed(t *testing.T, id int64) map[string]any {
	t.Helper()
	ctx := context.Background()
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	for _, it := range o.Items {
		if it.PrepStatus != "ready" {
			o, err = a.SetItemStatus(ctx, id, it.ID, "ready", app.Actor{Type: "system"})
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, id, 1, o.ManifestVersion, app.Actor{Type: "system"})
	noErr(t, err)
	raw, _ := json.Marshal(o)
	var out map[string]any
	noErr(t, json.Unmarshal(raw, &out))
	return out
}

// The dispatch desk over HTTP (docs/DISPATCH_DESIGN.md §5, §14): who reads
// the board and who acts on it, giving packed orders to a rider in one tap,
// taking them back and the most a trip holds.
func TestDispatchOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)

	cust := verifiedCustomer(t)
	id1, _ := f.order(t, cust)
	id2, _ := f.order(t, cust)
	for _, id := range []int64{id1, id2} {
		desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	}

	// the board: order takers have it by default, the kitchen not
	kitchen.want(403, "FORBIDDEN", "GET", board, nil)
	b := desk.want(200, "", "GET", board, nil)
	if len(b["orders"].([]any)) != 2 || b["trip_max"].(float64) != 3 || len(b["promise"].(map[string]any)) != 2 {
		t.Fatalf("board %v", b)
	}
	riders := b["riders"].([]any)
	if len(riders) == 0 || riders[0].(map[string]any)["state"] == nil {
		t.Fatalf("riders %v", riders)
	}

	// not before they are packed
	pick := func(ids ...int64) []map[string]any {
		out := []map[string]any{}
		for _, id := range ids {
			out = append(out, map[string]any{"id": id, "was": 0})
		}
		return out
	}
	desk.want(409, "ITEMS_NOT_READY", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1, id2)},
		"Idempotency-Key", uniq("k"))
	packed(t, id1)
	packed(t, id2)
	kitchen.want(403, "FORBIDDEN", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1, id2)},
		"Idempotency-Key", uniq("k"))
	key := uniq("k")
	out := desk.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1, id2)},
		"Idempotency-Key", key)
	for _, x := range out["orders"].([]any) {
		if d := x.(map[string]any)["delivery"].(map[string]any); d["rider_id"].(float64) != float64(f.riderID) {
			t.Fatalf("assigned %v", d)
		}
	}
	desk.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1, id2)},
		"Idempotency-Key", key)
	// the screen was out of date: somebody gave it away meanwhile
	e := desk.want(409, "TAKEN", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1)},
		"Idempotency-Key", uniq("k"))
	if d := e["error"].(map[string]any)["details"].(map[string]any); d["order_id"].(float64) != float64(id1) {
		t.Fatalf("taken %v", d)
	}

	// taking back
	o := desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/unassign", id1), map[string]any{})
	if o["delivery"] != nil {
		t.Fatalf("unassigned %v", o["delivery"])
	}
	desk.want(409, "NO_RIDER", "POST", fmt.Sprintf("/merchant/orders/%d/unassign", id1), map[string]any{})
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/handoff", id2), map[string]any{})
	b = desk.want(200, "", "GET", board, nil)
	if !slices.Contains(b["at_store"].([]any), any(float64(id2))) {
		t.Fatalf("at the store %v", b["at_store"])
	}
	o = desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/undo-handoff", id2), map[string]any{})
	if o["fulfillment_status"] != "awaiting_handoff" {
		t.Fatalf("undone %v", o["fulfillment_status"])
	}
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/handoff", id2), map[string]any{})
	desk.want(422, "VALIDATION", "POST", fmt.Sprintf("/merchant/orders/%d/staff-fail", id2), map[string]any{"reason": ""})
	o = desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/staff-fail", id2), map[string]any{"reason": "phone died"})
	if o["fulfillment_status"] != "delivery_failed" {
		t.Fatalf("failed %v", o["fulfillment_status"])
	}
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("/merchant/orders/%d/unassign", id2), map[string]any{})

	// the most a trip holds is a store setting
	desk.want(403, "FORBIDDEN", "PUT", board+"/settings", map[string]any{"trip_max": 4})
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"trip_max": 0})
	owner.want(200, "", "PUT", board+"/settings", map[string]any{"trip_max": 4})
	if b = desk.want(200, "", "GET", board, nil); b["trip_max"].(float64) != 4 {
		t.Fatalf("trip max %v", b["trip_max"])
	}

	// the owner can take the page away from order takers
	tb := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), nil)
	if !slices.Contains(tb["cashier"].([]any), any(app.PermDeliveryDispatch)) ||
		!slices.Contains(tb["manager"].([]any), any(app.PermDeliveryDispatch)) {
		t.Fatalf("order takers and managers have it by default: %v", tb)
	}
	cashier := []string{}
	for _, p := range tb["cashier"].([]any) {
		if p != app.PermDeliveryDispatch {
			cashier = append(cashier, p.(string))
		}
	}
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), map[string]any{"cashier": cashier,
		"manager": tb["manager"]})
	desk.want(403, "FORBIDDEN", "GET", board, nil)
}
