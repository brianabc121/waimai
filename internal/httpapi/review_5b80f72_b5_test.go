package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Review 5b80f72, batch 5, middle part: the routes of placing and fulfilling
// orders, the platforms, the exports and the rest of httpapi.

// approvalFor sets the owner's approval code and has the order taker ask
// the owner for perm, giving back the one-off approval.
func approvalFor(t *testing.T, owner, desk *client, branchID int64, perm string) string {
	t.Helper()
	owner.want(200, "", "PUT", "/auth/approve-pin", map[string]string{"password": "password1", "pin": "246810"})
	ownerID := owner.want(200, "", "GET", "/auth/me", nil)["id"]
	ok := desk.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/approvals", branchID),
		map[string]any{"approver_id": ownerID, "perm": perm, "pin": "246810"})
	return ok["token"].(string)
}

// startedLine places a delivery order of two, accepts it and has the kitchen
// start its line: the line's id.
func startedLine(t *testing.T, f *fixture, owner, desk *client) (orderID int64, line string) {
	t.Helper()
	cust := verifiedCustomer(t)
	qt := cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"zone_id": f.zoneID, "items": []map[string]any{{"item_id": f.itemID, "qty": 2}}})
	out := cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": qt["id"],
		"customer_name": "Ann", "address_line": "1 Main"}, "Idempotency-Key", uniq("key"))
	orderID = int64(out["order_id"].(float64))
	o := desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", orderID), nil)
	o = desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", orderID), map[string]any{"expected_version": o["version"]})
	line = fmt.Sprint(int64(o["items"].([]any)[0].(map[string]any)["id"].(float64)))
	owner.want(200, "", "POST", "/kitchen/items/"+line+"/start", map[string]any{})
	return orderID, line
}

// B32-6: the void's quote does not spend the manager's approval brought
// with it; the void itself does.
func TestVoidQuoteKeepsTheApproval(t *testing.T) {
	f := newFixture(t)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	_, line := startedLine(t, f, owner, desk)
	tok := approvalFor(t, owner, desk, f.branchID, "order.void")
	desk.want(200, "", "POST", "/merchant/order-items/"+line+"/void-quote", map[string]any{"qty": 1}, "X-Approval", tok)
	desk.want(200, "", "POST", "/merchant/order-items/"+line+"/void", map[string]any{"qty": 1, "reason": "上太慢"}, "X-Approval", tok)
}

// B30-2: the table bill's void refuses a line of a delivery order before
// anything is written.
func TestTableVoidRefusesADeliveryLine(t *testing.T) {
	f := newFixture(t)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	orderID, line := startedLine(t, f, owner, desk)
	before := desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", orderID), nil)
	tok := approvalFor(t, owner, desk, f.branchID, "order.void")
	desk.want(409, "INVALID_STATE", "POST", "/merchant/bill-items/"+line+"/void", map[string]any{"qty": 1, "reason": "上太慢"}, "X-Approval", tok)
	after := desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", orderID), nil)
	if v, _ := after["voids"].([]any); len(v) != 0 || after["version"] != before["version"] {
		t.Fatalf("refused, yet voided: voids %v, version %v → %v", after["voids"], before["version"], after["version"])
	}
}

// B30-10: forgetting what a store's assistant remembers needs a store's id;
// one that is not a number is refused, not taken for the platform's (0).
func TestForgetMemoriesBadBranch(t *testing.T) {
	cust := verifiedCustomer(t)
	for _, b := range []string{"abc", "undefined", "-1"} {
		cust.want(422, "VALIDATION", "DELETE", "/customer/assistant-memories?branch="+b, nil)
	}
}

// B30-12, B31-11: NaN is not a place.
func TestNaNIsNotAPlace(t *testing.T) {
	c := newClient(t)
	c.want(422, "VALIDATION", "GET", "/jobs?lat=NaN&lng=NaN", nil)
	c.want(422, "VALIDATION", "GET", "/jobs/home?lat=NaN&lng=121", nil)
}

// B30-14: the checklist workbook is named by the days it holds, the last 7
// when none are asked for.
func TestChecklistExportNamedByItsDays(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	st, h, _ := owner.raw(fmt.Sprintf("/merchant/branches/%d/checklists/records?format=xlsx", f.branchID))
	cd := h.Get("Content-Disposition")
	if st != 200 || strings.Contains(cd, "checklists--") || !strings.Contains(cd, "checklists-20") {
		t.Fatalf("%d %q", st, cd)
	}
}

// B31-8: a PUT to a platform that is not a number is a 404, not a new one.
func TestPlatformPutBadID(t *testing.T) {
	admin := adminClient(t)
	ctx := context.Background()
	count := func() (n int) {
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM delivery_platforms`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	n := count()
	body := map[string]any{"name": uniq("Plat"), "prefix": "Zz", "countries": []string{"PH"}}
	for _, id := range []string{"undefined", "0"} {
		admin.want(404, "NOT_FOUND", "PUT", "/admin/platforms/"+id, body)
	}
	if count() != n {
		t.Fatal("a platform was added")
	}
}

// B31-7: the platform's changes to a store's option templates are written
// down once made, with what was changed: a change refused is not, a new
// template is with its id, putting them in order is.
func TestOptionTemplateAuditAfterTheChange(t *testing.T) {
	f := newFixture(t)
	admin := adminClient(t)
	ctx := context.Background()
	base := fmt.Sprintf("/admin/branches/%d", f.branchID)
	logged := func(action string, target int64) (n int) {
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action=$1 AND target_id IS NOT DISTINCT FROM NULLIF($2::bigint, 0)
			AND detail->>'branch_id' = $3`, action, target, fmt.Sprint(f.branchID)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	tplIn := map[string]any{"purpose": "addon", "name": "加料", "title": "加料", "priced": true,
		"items": []map[string]any{{"name": "蛋", "price": 1500}}}
	admin.want(404, "NOT_FOUND", "PUT", base+"/option-templates/999999999", tplIn)
	if logged("option_template.update", 999999999) != 0 {
		t.Fatal("a refused change was written down")
	}
	tid := int64(admin.want(200, "", "POST", base+"/option-templates", tplIn)["id"].(float64))
	if logged("option_template.create", tid) != 1 || logged("option_template.create", 0) != 0 {
		t.Fatal("the new template is written down by its id")
	}
	admin.want(200, "", "PUT", base+"/option-template-order", map[string]any{"ids": []int64{tid}})
	if logged("option_template.reorder", 0) != 1 {
		t.Fatal("putting them in order is not written down")
	}
}
