package httpapi_test

import (
	"fmt"
	"testing"
)

// Work shifts over HTTP (docs/SHIFT_DESIGN.md §4, §8): everyone in the back
// office reads them, only the owner changes them, and the customer never
// sees which shift an order was placed in.
func TestWorkShiftsOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	url := fmt.Sprintf("/merchant/branches/%d/work-shifts", f.branchID)
	mgrName := uniq("mgr")
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/staff", f.branchID),
		map[string]any{"username": mgrName, "password": "password1", "display_name": "M", "role": "manager"})
	mgr := login(t, mgrName)

	if ws := desk.want(200, "", "GET", url, nil); ws["on"] != false || ws["current"] != nil {
		t.Fatalf("off by default: %v", ws)
	}
	body := map[string]any{"shifts": []map[string]any{
		{"name": "早班", "start": "09:00", "end": "21:00"}, {"name": "晚班", "start": "21:00", "end": "09:00"}}}
	desk.want(403, "OWNER_ONLY", "PUT", url, body)
	mgr.want(403, "OWNER_ONLY", "PUT", url, body)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", url, nil)
	// the times are saved once 班次 is on (docs/MERCHANT_FEATURES_DESIGN.md F14)
	owner.want(403, "FEATURE_OFF", "PUT", url, body)
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/features/work_shifts", f.branchID), map[string]any{"on": true})
	owner.want(400, "SHIFT_TIMES_OVERLAP", "PUT", url, map[string]any{"shifts": []map[string]any{
		{"name": "早班", "start": "09:00", "end": "21:00"}, {"name": "晚班", "start": "20:00", "end": "09:00"}}})
	ws := owner.want(200, "", "PUT", url, body)
	if ws["on"] != true || ws["current"] == nil || ws["now"] == nil {
		t.Fatalf("switched on: %v", ws)
	}
	now := ws["now"].(map[string]any)
	shift := now["shift"].(map[string]any)

	// the store sees the shift on the order, the customer does not
	cust := verifiedCustomer(t)
	id, token := f.order(t, cust)
	o := desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", id), nil)
	if o["shift_day"] != now["shift_day"] || o["shift_name"] != shift["name"] {
		t.Fatalf("order at the desk: %v %v, now %v", o["shift_day"], o["shift_name"], now)
	}
	mine := cust.want(200, "", "GET", "/customer/orders/"+token, nil)
	if mine["public_no"] == nil {
		t.Fatalf("the customer's order: %v", mine)
	}
	if mine["shift_day"] != nil || mine["shift_name"] != nil || mine["shift_id"] != nil {
		t.Fatalf("the customer sees the shift: %v %v", mine["shift_day"], mine["shift_name"])
	}

	// the shift report: who reads the reconciliation page reads it
	day := now["shift_day"].(string)
	rep := fmt.Sprintf("/merchant/branches/%d/shift-report", f.branchID)
	rider := login(t, f.rider)
	rider.want(403, "FORBIDDEN", "GET", rep+"/day?day="+day, nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", rep+"/day?day="+day, nil)
	owner.want(422, "VALIDATION", "GET", rep+"/day?day=today", nil)
	r := owner.want(200, "", "GET", rep+"/day?day="+day, nil)
	total := r["total"].(map[string]any)["sales"].(map[string]any)
	if r["enabled"] != true || len(r["shifts"].([]any)) != 2 || total["orders"] != 1.0 || total["total"].(float64) <= 0 {
		t.Fatalf("the day's report: %v", r)
	}
	p := owner.want(200, "", "GET", rep+"/range?from="+day+"&to="+day, nil)
	if p["days_on"] != 1.0 || p["orders"] != 1.0 || p["total"] != total["total"] {
		t.Fatalf("the period's report: %v", p)
	}
	for _, path := range []string{"/day?day=" + day, "/range?from=" + day + "&to=" + day} {
		code, head, data := owner.raw(rep + path + "&format=xlsx")
		if code != 200 || len(data) < 500 || head.Get("Content-Disposition") == "" {
			t.Fatalf("xlsx %s: %d, %d bytes", path, code, len(data))
		}
	}

	// counting the drawer at the end of a shift (§5.5, §8): order takers only
	// once the owner lets them, and a count already made is put right only by
	// who reconciles
	cnt := fmt.Sprintf("/merchant/branches/%d/shift-count", f.branchID)
	sid := shift["id"]
	desk.want(403, "FORBIDDEN", "GET", cnt, nil)
	desk.want(403, "FORBIDDEN", "PUT", cnt, map[string]any{"day": day, "shift_id": sid, "counted": 100})
	rider.want(403, "FORBIDDEN", "GET", cnt, nil)
	permsURL := fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID)
	tbl := owner.want(200, "", "GET", permsURL, nil)
	owner.want(200, "", "PUT", permsURL, map[string]any{"cashier": append(tbl["cashier"].([]any), "cash.count"), "manager": tbl["manager"]})
	sh := desk.want(200, "", "GET", cnt, nil)
	sheet := sh["sheet"].(map[string]any)
	if sh["may_correct"] != false || sheet["day"] != day || len(sheet["shifts"].([]any)) != 2 {
		t.Fatalf("the count sheet at the desk: %v", sh)
	}
	desk.want(422, "VALIDATION", "PUT", cnt, map[string]any{"day": day, "shift_id": 0, "counted": 100})
	desk.want(422, "VALIDATION", "PUT", cnt, map[string]any{"day": day, "shift_id": sid, "counted": -1})
	k := desk.want(200, "", "PUT", cnt, map[string]any{"day": day, "shift_id": sid, "counted": 100, "note": "交班"})["count"].(map[string]any)
	if k["counted"] != 100.0 || k["corrections"] != nil {
		t.Fatalf("the count: %v", k)
	}
	desk.want(403, "SHIFT_COUNTED", "PUT", cnt, map[string]any{"day": day, "shift_id": sid, "counted": 200})
	if sh := mgr.want(200, "", "GET", cnt+"?day="+day, nil); sh["may_correct"] != true {
		t.Fatalf("the manager's sheet: %v", sh["may_correct"])
	}
	k = mgr.want(200, "", "PUT", cnt, map[string]any{"day": day, "shift_id": sid, "counted": 200})["count"].(map[string]any)
	if k["counted"] != 200.0 || k["corrections"] != 1.0 {
		t.Fatalf("the count put right: %v", k)
	}
	// the report shows the count, the reconciliation page adds the shifts' counts up
	r = owner.want(200, "", "GET", rep+"/day?day="+day, nil)
	found := false
	for _, x := range r["shifts"].([]any) {
		if c, _ := x.(map[string]any)["count"].(map[string]any); c != nil && c["counted"] == 200.0 {
			found = true
		}
	}
	rc := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/reconcile?from=%s&to=%s", f.branchID, day, day), nil)
	if sc, _ := rc["shift_counts"].(map[string]any); !found || sc == nil || sc["shifts"] != 1.0 || sc["counted"] != 200.0 {
		t.Fatalf("the count on the report and the reconciliation page: %v, %v", found, rc["shift_counts"])
	}
}
