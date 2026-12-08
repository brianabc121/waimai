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
