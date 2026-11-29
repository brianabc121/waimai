package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Giving back what an order paid in advance took in too much
// (docs/PRICING_CHECK.md P6): who may, with a key, and the cash page lists it
// until it went back.
func TestOverpaidRefundOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	opts, err := a.PayOptions(ctx, f.branchID)
	if err != nil {
		t.Fatal(err)
	}
	var gcash int64
	for _, c := range opts.Channels {
		if c.Name == "GCash" {
			gcash = c.ID
		}
	}
	var ownerID int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.owner).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	out, err := a.PlaceStaffOrder(ctx, f.branchID, app.Actor{Type: "staff", ID: ownerID}, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{Phone: "+639181120301", Source: "wechat"},
		ServiceType: "pickup", Items: []app.StaffLine{{ItemID: f.itemID, Qty: 1}},
		Pay: &app.PayInput{Type: "online", ChannelID: gcash}})
	if err != nil {
		t.Fatal(err)
	}
	oid := fmt.Sprint(out.Order.ID)
	owner.want(200, "", "POST", "/merchant/orders/"+oid+"/reject", map[string]any{"reason": "售罄", "expected_version": out.Order.Version})

	cash := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/cash-collections", f.branchID), nil)
	list := cash["overpaid"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["order_id"].(float64) != float64(out.Order.ID) || list[0].(map[string]any)["open"] != true {
		t.Fatalf("cash page: %v", list)
	}
	url := "/merchant/orders/" + oid + "/overpaid-refunds"
	kitchen.want(403, "FORBIDDEN", "POST", url, map[string]any{}, "Idempotency-Key", uniq("k"))
	owner.want(422, "VALIDATION", "POST", url, map[string]any{})
	o := owner.want(200, "", "POST", url, map[string]any{"note": "GCash 转回"}, "Idempotency-Key", uniq("k"))
	if o["overpaid_owed"].(float64) != 0 || len(o["overpaid_refunds"].([]any)) != 1 {
		t.Fatalf("given back: %v %v", o["overpaid_owed"], o["overpaid_refunds"])
	}
	owner.want(409, "NOT_OVERPAID", "POST", url, map[string]any{}, "Idempotency-Key", uniq("k"))
	cash = owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/cash-collections", f.branchID), nil)
	if len(cash["overpaid"].([]any)) != 0 {
		t.Fatalf("still listed: %v", cash["overpaid"])
	}
}
