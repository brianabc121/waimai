package httpapi_test

import (
	"fmt"
	"testing"
)

// The platform's review of the store page's templates over HTTP
// (docs/STORE_THEME_DESIGN.md §10): the list, one template, the report's
// upload, classic not blocked; none of it for a store's owner.
func TestStoreThemeReviewOverHTTP(t *testing.T) {
	f := newFixture(t)
	admin := adminClient(t)
	out := admin.want(200, "", "GET", "/admin/themes", nil)
	themes := list(out, "themes")
	if len(themes) == 0 || themes[0].(map[string]any)["key"] != "classic" || themes[0].(map[string]any)["state"] != "listed" ||
		len(list(out, "checks")) != 6 {
		t.Fatalf("the platform's list: %v", out)
	}
	d := admin.want(200, "", "GET", "/admin/themes/classic", nil)
	if vs := list(d, "versions"); len(vs) == 0 || vs[0].(map[string]any)["version"] != "1.0.0" {
		t.Fatalf("classic: %v", d)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/themes/nosuch", nil)
	admin.want(409, "THEME_FALLBACK", "POST", "/admin/themes/classic/block", map[string]any{"reason": "no"})
	admin.want(404, "NOT_FOUND", "POST", "/admin/themes/classic/promote", nil)
	if st, body := admin.postFile("/admin/themes/classic/versions/1.0.0/report", []byte("not a zip")); st != 422 || errCode(body) != "THEME_REPORT" {
		t.Fatalf("a report that is not a zip: %d %v", st, body)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/themes/classic/versions/1.0.0/shot?path=shots/classic/x.png", nil)
	admin.want(422, "VALIDATION", "POST", "/admin/themes/classic/trial", map[string]any{"branch_ids": []int64{}})
	// the stores to try a template at, by name
	st := admin.want(200, "", "GET", "/admin/themes/classic/stores?q="+f.slug, nil)
	if c := list(st, "stores"); len(c) != 1 || c[0].(map[string]any)["fits"] != true || c[0].(map[string]any)["trial"] != false {
		t.Fatalf("the stores to try it at: %v", st)
	}

	owner := login(t, f.owner)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/themes", nil)
	// the owner's market has only what the platform opened to the store
	m := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/themes", f.branchID), nil)
	for _, e := range list(m, "themes") {
		if k := e.(map[string]any)["key"]; k != "classic" && k != "starter" {
			t.Fatalf("the market has %v", k)
		}
	}
}
