package httpapi_test

import (
	"fmt"
	"testing"
)

// Review 5b80f72 B31-1: handing a shipment over at a pickup point with a
// discount, a round-off or a set amount needs what it needs at any checkout:
// the checkout discount permission, or a manager's approval code. The pickup
// permission alone (an order taker has it, a pickup point's account too) set
// a collect shipment's amount to anything, 0 as well.
func TestParcelHandOverAdjustNeedsTheDiscountPermission(t *testing.T) {
	f := newFixture(t)
	desk := login(t, f.cashier)
	url := fmt.Sprintf("/merchant/branches/%d/parcel/shipments/1/hand-over", f.branchID)
	for _, adj := range []map[string]any{{"mode": "set_total", "amount": 0, "reason": "x"}, {"mode": "round", "amount": 450},
		{"percent_bp": 5000}} {
		desk.want(403, "FORBIDDEN", "POST", url, map[string]any{"code": "123456", "pay_type": "cash", "adjust": adj})
	}
	// handing over at the amount as it is stays the pickup desk's own work:
	// past the gate, the shipment is looked for (there is none here)
	desk.want(404, "NOT_FOUND", "POST", url, map[string]any{"code": "123456", "pay_type": "cash"})
	// the owner may change the amount
	login(t, f.owner).want(404, "NOT_FOUND", "POST", url, map[string]any{"code": "123456", "pay_type": "cash",
		"adjust": map[string]any{"mode": "round", "amount": 450}})
}
