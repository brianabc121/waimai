package httpapi_test

import (
	"fmt"
	"testing"
)

// 员工 off over HTTP (docs/MERCHANT_FEATURES_DESIGN.md §22.5): adding people
// answers FEATURE_OFF, the list is still read, and the owner changes their
// own account; the sign-in says it is off.
func TestStaffOffOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	feature := func(status int, code, key string, on bool) map[string]any {
		t.Helper()
		return owner.want(status, code, "POST", base+"/features/"+key, map[string]any{"on": on})
	}
	feature(409, "FEATURE_NEEDED", "staff", false)
	for _, k := range []string{"dispatch", "handoff_check", "rider_chat", "riders", "own_riders", "training", "checklists", "rota", "requests", "attendance", "roles"} {
		feature(200, "", k, false)
	}
	feature(409, "FEATURE_IN_USE", "staff", false)
	me := owner.want(200, "", "GET", "/auth/me", nil)
	id := int64(me["id"].(float64))
	for _, x := range owner.want(200, "", "GET", base+"/staff", nil)["staff"].([]any) {
		m := x.(map[string]any)
		if m["role"] != "owner" && m["active"] == true {
			owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%.0f", base, m["id"]), map[string]any{"active": false})
		}
	}
	feature(200, "", "staff", false)

	nu := map[string]any{"username": uniq("nu"), "password": "password1", "display_name": "Nu", "role": "cashier", "posts": []any{}}
	owner.want(403, "FEATURE_OFF", "POST", base+"/staff", nu)
	owner.want(200, "", "GET", base+"/staff", nil)
	owner.want(200, "", "PATCH", fmt.Sprintf("%s/staff/%d", base, id), map[string]any{"display_name": "Ana"})
	owner.want(200, "", "POST", fmt.Sprintf("%s/staff/%d/password", base, id), map[string]any{"password": "password1", "current": "password1"})
	if fs := owner.want(200, "", "GET", "/auth/me", nil)["roles"].([]any)[0].(map[string]any)["features"].(map[string]any); !inList(fs["off"], "staff") {
		t.Fatalf("the sign-in: %v", fs["off"])
	}
	feature(200, "", "staff", true)
	owner.want(200, "", "POST", base+"/staff", nu)
}

func inList(v any, s string) bool {
	xs, _ := v.([]any)
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
