package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// The review of the new code at main d70f746 (R12), second batch: each test
// here failed before its fix.

// B28a…B32-4: at a merchant stopped for its fees a customer's balance is
// still looked up by phone (a POST only to keep the number out of the
// address), and a customer's yes to paying from it still taken back; the
// platform's view of a store looks it up like it reads everything else, and
// takes nothing back.
func TestReviewR12B2BalanceLookedUpWhileStopped(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, cashier, admin := twoStepOwner(t, f), login(t, f.cashier), adminClient(t)
	bo := "/merchant/branches/" + fmt.Sprint(f.branchID)
	look, take := bo+"/customer-balance", bo+"/customer-auto/close"
	phone := map[string]any{"phone": newPhone()}
	admin.want(200, "", "POST", look, phone)
	admin.want(403, "READ_ONLY", "POST", take, phone)

	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&merchant))
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/fees/merchants/%d/limit", merchant), map[string]any{"currency": "PHP", "limit": 300, "note": "低上限"})
	_, _ = feeDelivered(t, f) // 69.00 × 5% = 3.45 owed of 3.00
	owner.want(402, "FEE_LOCKED", "POST", bo+"/categories", map[string]any{"name": uniq("cat")})
	for _, c := range []*client{owner, cashier} {
		c.want(200, "", "POST", look, phone)
		if st, out := c.do("POST", take, phone); st == 402 {
			t.Fatalf("taking the yes back at a stopped merchant: %v", out)
		}
	}
	login(t, f.kitchen).want(403, "FORBIDDEN", "POST", look, phone)
}
