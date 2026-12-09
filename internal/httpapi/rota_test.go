package httpapi_test

import (
	"fmt"
	"testing"
	"time"
)

// The rota over HTTP (docs/STAFF_REQUEST_DESIGN.md §6.2): the owner makes a
// week from the template, changes a day and sends it; the person sees their
// week on the workbench; the cashier has no rota.manage.

func TestRotaOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d/rota", f.branchID)
	linName := uniq("l")
	linID := owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/staff", f.branchID), map[string]any{"username": linName,
		"password": "password1", "display_name": "小林", "role": "staff", "posts": []map[string]any{{"kind": "packing"}}})["id"]
	lin := login(t, linName)
	who := fmt.Sprintf("u%v", linID)

	d := time.Now().AddDate(0, 0, 21)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, -1)
	}
	mon, tue := d.Format("2006-01-02"), d.AddDate(0, 0, 1).Format("2006-01-02")

	// the cashier has no rota.manage; 小林 neither
	login(t, f.cashier).want(403, "FORBIDDEN", "GET", base+"?week="+mon, nil)
	lin.want(403, "FORBIDDEN", "GET", base+"?week="+mon, nil)

	// the template: Mondays 9–17 packing
	day := []map[string]any{{"start": 540, "end": 1020, "label": "早班", "post": "packing"}}
	owner.want(200, "", "PUT", base+"/template/cell", map[string]any{"weekday": 1, "who": who, "shifts": day})
	owner.want(422, "VALIDATION", "PUT", base+"/template/cell", map[string]any{"weekday": 9, "who": who, "shifts": day})
	tp := owner.want(200, "", "GET", base+"/template", nil)
	if len(tp["week"].(map[string]any)[who].([]any)[1].([]any)) != 1 {
		t.Fatalf("the template: %v", tp["week"])
	}
	w := owner.want(200, "", "GET", base+"?week="+mon, nil)
	if w["made"] != false || len(w["shifts"].([]any)) != 1 || w["monday"] != mon {
		t.Fatalf("the week: %v", w)
	}

	// Tuesday too, the least two packers, a cap; sent to 小林
	owner.want(200, "", "PUT", base+"/cell", map[string]any{"day": tue, "who": who, "shifts": day})
	owner.want(200, "", "PUT", base+"/mins", map[string]any{"mins": []map[string]any{{"post": "packing", "days": 127, "start": 600,
		"end": 1000, "min": 2}}})
	owner.want(200, "", "PUT", base+"/settings", map[string]any{"hours_max": 40})
	if sent := owner.want(200, "", "POST", base+"/publish", map[string]any{"week": mon})["sent"]; sent != 1.0 {
		t.Fatalf("sent to %v", sent)
	}
	w = owner.want(200, "", "GET", base+"?week="+mon, nil)
	if w["made"] != true || len(w["shifts"].([]any)) != 2 || len(w["short"].([]any)) != 7 || w["changes"] != 0.0 {
		t.Fatalf("the week sent: %v", w)
	}

	// 小林's week on the workbench
	my := lin.want(200, "", "GET", fmt.Sprintf("/work/rota?branch=%d&week=%s", f.branchID, mon), nil)
	if my["published"] != true || len(my["mine"].([]any)) != 2 || my["hours"] != 16.0 {
		t.Fatalf("小林's week: %v", my)
	}

	// Monday given up; next week copied
	var id any
	for _, s := range w["shifts"].([]any) {
		if m := s.(map[string]any); m["day"] == mon {
			id = m["id"]
		}
	}
	owner.want(200, "", "POST", fmt.Sprintf("%s/shifts/%v/open", base, id), map[string]any{})
	owner.want(409, "INVALID_STATE", "POST", fmt.Sprintf("%s/shifts/%v/open", base, id), map[string]any{})
	owner.want(200, "", "POST", base+"/week/copy", map[string]any{"week": d.AddDate(0, 0, 7).Format("2006-01-02")})
	next := owner.want(200, "", "GET", base+"?week="+d.AddDate(0, 0, 7).Format("2006-01-02"), nil)
	if len(next["shifts"].([]any)) != 2 {
		t.Fatalf("next week: %v", next["shifts"])
	}
}

// Swaps and overtime over HTTP (§6.7, §6.8): 小林 gives her Monday to 阿成,
// he says yes, the owner approves; 阿成 cannot answer twice, the cashier
// cannot answer at all; overtime as time off; the rota's grace minutes;
// the attendance lists the shifts sent.
func TestRotaSwapOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	base := fmt.Sprintf("/merchant/branches/%d/rota", f.branchID)
	staff := func(name string) (any, *client) {
		user := uniq("p")
		id := owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/staff", f.branchID), map[string]any{"username": user,
			"password": "password1", "display_name": name, "role": "staff", "posts": []map[string]any{{"kind": "packing"}}})["id"]
		return id, login(t, user)
	}
	linID, lin := staff("小林")
	chengID, cheng := staff("阿成")

	d := time.Now().AddDate(0, 0, 21)
	for d.Weekday() != time.Monday {
		d = d.AddDate(0, 0, -1)
	}
	mon := d.Format("2006-01-02")
	day := []map[string]any{{"start": 540, "end": 1020, "label": "早班", "post": "packing"}}
	owner.want(200, "", "PUT", base+"/cell", map[string]any{"day": mon, "who": fmt.Sprintf("u%v", linID), "shifts": day})
	owner.want(200, "", "POST", base+"/publish", map[string]any{"week": mon})
	my := lin.want(200, "", "GET", fmt.Sprintf("/work/rota?branch=%d&week=%s", f.branchID, mon), nil)
	shift := my["mine"].([]any)[0].(map[string]any)["id"]
	if my["swaps"] != true || shift == 0.0 {
		t.Fatalf("小林's week: %v", my)
	}

	r := lin.want(200, "", "POST", "/work/requests", map[string]any{"branch_id": f.branchID, "kind": "swap",
		"swap": map[string]any{"mode": "give", "shift_id": shift, "to": chengID}})
	if r["status"] != "peer" || r["swap"].(map[string]any)["to_name"] != "阿成" {
		t.Fatalf("asked: %v", r)
	}
	id := r["id"]
	login(t, f.cashier).want(404, "NOT_FOUND", "POST", fmt.Sprintf("/work/requests/%v/answer", id), map[string]any{"yes": true})
	asks := cheng.want(200, "", "GET", fmt.Sprintf("/work/requests?branch=%d", f.branchID), nil)["asks"].([]any)
	if len(asks) != 1 || asks[0].(map[string]any)["can_answer"] != true {
		t.Fatalf("阿成's asks: %v", asks)
	}
	cheng.want(200, "", "GET", fmt.Sprintf("/work/requests/%v", id), nil)
	cheng.want(200, "", "POST", fmt.Sprintf("/work/requests/%v/answer", id), map[string]any{"yes": true})
	cheng.want(409, "INVALID_STATE", "POST", fmt.Sprintf("/work/requests/%v/answer", id), map[string]any{"yes": true})
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/requests/%v/decide", f.branchID, id), map[string]any{"action": "approve"})
	my = cheng.want(200, "", "GET", fmt.Sprintf("/work/rota?branch=%d&week=%s", f.branchID, mon), nil)
	if len(my["mine"].([]any)) != 1 {
		t.Fatalf("阿成's week: %v", my)
	}

	// overtime as time off
	r = lin.want(200, "", "POST", "/work/requests", map[string]any{"branch_id": f.branchID, "kind": "overtime",
		"overtime": map[string]any{"day": mon, "start": "18:00", "end": "20:30", "pay": "comp"}})
	if r["no"].(string)[:3] != "JB-" || r["overtime"].(map[string]any)["hours"] != 2.5 {
		t.Fatalf("overtime: %v", r)
	}
	lin.want(422, "VALIDATION", "POST", "/work/requests", map[string]any{"branch_id": f.branchID, "kind": "overtime",
		"overtime": map[string]any{"day": mon, "start": "18:00", "end": "18:05", "pay": "comp"}})

	// the grace minutes; the attendance lists the shifts as sent
	owner.want(200, "", "PUT", base+"/settings", map[string]any{"hours_max": 48, "grace": 10})
	owner.want(422, "VALIDATION", "PUT", base+"/settings", map[string]any{"hours_max": 48, "grace": 99})
	if w := owner.want(200, "", "GET", base+"?week="+mon, nil); w["grace"] != 10.0 {
		t.Fatalf("grace: %v", w["grace"])
	}
	att := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/attendance?from=%s&to=%s", f.branchID, mon, mon), nil)
	plans := att["plans"].([]any)
	if len(plans) != 1 || plans[0].(map[string]any)["user_id"] != chengID || att["grace"] != 10.0 {
		t.Fatalf("plans: %v", att["plans"])
	}
}
