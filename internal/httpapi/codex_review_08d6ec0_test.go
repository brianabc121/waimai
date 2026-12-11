package httpapi_test

import (
	"fmt"
	"testing"
	"time"
)

// codex review 08d6ec0 H03: booking for the store at the desk is for the
// brands the person works on, as ordering for a customer is.
func TestReviewDeskBookingKeepsToBrands(t *testing.T) {
	f := newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	code := fmt.Sprintf("BK%05d", time.Now().UnixNano()/1000%100000)
	br := owner.want(200, "", "POST", "/merchant/branches/"+b+"/brands", map[string]any{"name": "好剪", "code": code, "delivery": true})
	var deskID string
	for _, s := range owner.want(200, "", "GET", "/merchant/branches/"+b+"/staff", nil)["staff"].([]any) {
		if m := s.(map[string]any); m["username"] == f.cashier {
			deskID = fmt.Sprint(m["id"])
		}
	}
	owner.want(200, "", "PUT", "/merchant/branches/"+b+"/staff/"+deskID+"/brands", map[string]any{"brand_ids": []any{br["id"]}})
	in := map[string]any{"brand_id": 0, "walk_in": true}
	desk.want(403, "BRAND_FORBIDDEN", "POST", "/merchant/branches/"+b+"/service-estimate", in)
	desk.want(403, "BRAND_FORBIDDEN", "POST", "/merchant/branches/"+b+"/service-orders", in, "Idempotency-Key", "h03-1")
	// their own brand gets past the brand check (the empty booking is then refused for itself)
	in["brand_id"] = br["id"]
	if st, out := desk.do("POST", "/merchant/branches/"+b+"/service-estimate", in); st == 403 {
		t.Fatalf("their own brand is refused: %v", out)
	}
	if st, out := owner.do("POST", "/merchant/branches/"+b+"/service-estimate", map[string]any{"brand_id": 0, "walk_in": true}); st == 403 {
		t.Fatalf("the owner is refused: %v", out)
	}
}
