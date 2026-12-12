package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// The chain's one wallet over HTTP (docs/CHAIN_DESIGN.md §9.2, §24.17): the
// boss reads and changes it, asked again with the same key it is the same
// change, the area manager may not look and the platform only looks.
func TestHQWalletRoutes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := adminClient(t)
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/hq/%d", mid)
	b := admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid), map[string]any{"name": "Two", "slug": uniq("two")})
	b2 := int64(b["id"].(float64))
	owner := login(t, f.owner)

	view := owner.want(200, "", "GET", base+"/wallet", nil)
	cur := view["currencies"].([]any)[0].(map[string]any)
	if cur["mode"] != "store" || cur["blocked"] != "" || len(cur["stores"].([]any)) != 2 {
		t.Fatalf("the wallet page: %v", view)
	}
	owner.want(422, "VALIDATION", "POST", base+"/wallet", map[string]any{"currency": cur["currency"], "mode": "chain"})
	key := uniq("k")
	mv := owner.want(200, "", "POST", base+"/wallet", map[string]any{"currency": cur["currency"], "mode": "chain"}, "Idempotency-Key", key)
	again := owner.want(200, "", "POST", base+"/wallet", map[string]any{"currency": cur["currency"], "mode": "chain"}, "Idempotency-Key", key)
	if mv["mode"] != "chain" || again["id"] != mv["id"] {
		t.Fatalf("the change, and asked again: %v %v", mv, again)
	}
	if cw := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/stored", b2), nil); cw["chain"] == nil {
		t.Fatalf("the second store's stored value page says it is the chain's: %v", cw)
	}

	// the area manager has no wallet; the platform only looks
	g := owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	var cashier int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier); err != nil {
		t.Fatal(err)
	}
	owner.want(200, "", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{int64(g["id"].(float64))}})
	desk := login(t, f.cashier)
	desk.want(403, "FORBIDDEN", "GET", base+"/wallet", nil)
	admin.want(200, "", "GET", base+"/wallet", nil)
	admin.want(403, "READ_ONLY", "POST", base+"/wallet", map[string]any{"currency": cur["currency"], "mode": "store"}, "Idempotency-Key", uniq("k"))

	back := owner.want(200, "", "POST", base+"/wallet", map[string]any{"currency": cur["currency"], "mode": "store"}, "Idempotency-Key", uniq("k"))
	if back["mode"] != "store" {
		t.Fatalf("back apart: %v", back)
	}
}
