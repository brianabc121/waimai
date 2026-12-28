package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's review of the store page's templates over HTTP
// (docs/STORE_THEME_DESIGN.md §10): the list, one template, the report's
// upload, classic not blocked; none of it for a store's owner.
func TestStoreThemeReviewOverHTTP(t *testing.T) {
	f := newFixture(t)
	// what the server does when it starts (app.Setup): this build's templates
	// recorded, so classic's version is this build's on a new database too
	if err := a.SyncThemes(context.Background()); err != nil {
		t.Fatal(err)
	}
	admin := adminClient(t)
	out := admin.want(200, "", "GET", "/admin/themes", nil)
	themes := list(out, "themes")
	if len(themes) == 0 || themes[0].(map[string]any)["key"] != "classic" || themes[0].(map[string]any)["state"] != "listed" ||
		len(list(out, "checks")) != 6 {
		t.Fatalf("the platform's list: %v", out)
	}
	// the version of classic this build carries (app.Themes: classic first)
	ver := app.Themes[0].Version
	d := admin.want(200, "", "GET", "/admin/themes/classic", nil)
	if vs := list(d, "versions"); len(vs) == 0 || vs[0].(map[string]any)["version"] != ver {
		t.Fatalf("classic: %v", d)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/themes/nosuch", nil)
	admin.want(409, "THEME_FALLBACK", "POST", "/admin/themes/classic/block", map[string]any{"reason": "no"})
	admin.want(404, "NOT_FOUND", "POST", "/admin/themes/classic/promote", nil)
	if st, body := admin.postFile("/admin/themes/classic/versions/"+ver+"/report", []byte("not a zip")); st != 422 || errCode(body) != "THEME_REPORT" {
		t.Fatalf("a report that is not a zip: %d %v", st, body)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/themes/classic/versions/"+ver+"/shot?path=shots/classic/x.png", nil)
	admin.want(422, "VALIDATION", "POST", "/admin/themes/classic/trial", map[string]any{"branch_ids": []int64{}})
	// the stores to try a template at, by name
	st := admin.want(200, "", "GET", "/admin/themes/classic/stores?q="+f.slug, nil)
	if c := list(st, "stores"); len(c) != 1 || c[0].(map[string]any)["fits"] != true || c[0].(map[string]any)["trial"] != false {
		t.Fatalf("the stores to try it at: %v", st)
	}

	// the platform's colour schemes (§17.15): MB11 pair by pair; a pale one refused
	classic := admin.want(200, "", "GET", "/admin/themes/classic", nil)
	tokens := classic["def"].(map[string]any)["presets"].([]any)[0].(map[string]any)["tokens"].(map[string]any)
	if ps, ok := classic["presets"].([]any); !ok || ps == nil {
		t.Fatalf("the platform's schemes: %v", classic["presets"])
	}
	if pairs := list(admin.want(200, "", "POST", "/admin/themes/classic/presets/check", map[string]any{"tokens": tokens}), "pairs"); len(pairs) != 7 {
		t.Fatalf("the pairs: %v", pairs)
	}
	tokens["brand"] = "#ffd8a8"
	admin.want(422, "THEME_CONTRAST", "POST", "/admin/themes/classic/presets", map[string]any{"name": map[string]string{"zh": "浅", "en": "Pale"}, "tokens": tokens})
	admin.want(404, "NOT_FOUND", "PUT", "/admin/themes/classic/presets/p0", map[string]any{"name": map[string]string{"zh": "浅", "en": "Pale"}})
	if names := newClient(t).want(200, "", "GET", "/theme-presets", nil); names["presets"] == nil {
		t.Fatalf("their names, for anyone: %v", names)
	}

	owner := login(t, f.owner)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/themes", nil)
	owner.want(401, "UNAUTHENTICATED", "POST", "/admin/themes/classic/presets", map[string]any{})
	// the owner's market has only what the platform opened to the store
	m := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/themes", f.branchID), nil)
	for _, e := range list(m, "themes") {
		if k := e.(map[string]any)["key"]; k != "classic" && k != "starter" {
			t.Fatalf("the market has %v", k)
		}
	}
	// 抢先用新模板: the owner asks, the platform sees it among the stores (§17.14)
	if v, _ := m["volunteer"].(map[string]any); v == nil || v["on"] != false {
		t.Fatalf("not asked yet: %v", m["volunteer"])
	}
	vol := fmt.Sprintf("/merchant/branches/%d/theme-volunteer", f.branchID)
	owner.want(422, "VALIDATION", "PUT", vol, "yes")
	owner.want(200, "", "PUT", vol, map[string]any{"on": true})
	m = owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/themes", f.branchID), nil)
	if v, _ := m["volunteer"].(map[string]any); v == nil || v["on"] != true {
		t.Fatalf("asked: %v", m["volunteer"])
	}
	st = admin.want(200, "", "GET", "/admin/themes/classic/stores?q="+f.slug, nil)
	if c := list(st, "stores"); len(c) != 1 || c[0].(map[string]any)["volunteer"] != true {
		t.Fatalf("the store that asked: %v", st)
	}
	owner.want(200, "", "PUT", vol, map[string]any{"on": false})
	newClient(t).want(401, "UNAUTHENTICATED", "PUT", vol, map[string]any{"on": true})
}

// What the store page tells of its template (docs/STORE_THEME_DESIGN.md §9):
// anyone may send it, counts only, 204 with nothing to read; what cannot be
// read is refused; the platform's list carries the watch's alerts.
func TestThemeBeaconOverHTTP(t *testing.T) {
	guest := newClient(t)
	if st, _ := guest.do("POST", "/theme-beacon", map[string]any{"e": []any{map[string]any{"t": "classic", "v": app.Themes[0].Version, "o": 1, "a": 1, "c": 1, "ms": []int{640}}}}); st != 204 {
		t.Fatalf("the beacon: %d", st)
	}
	if st, _ := guest.do("POST", "/theme-beacon", map[string]any{"e": []any{map[string]any{"t": "nosuch", "o": 1}}}); st != 204 {
		t.Fatalf("a template there is not: %d", st)
	}
	guest.want(422, "VALIDATION", "POST", "/theme-beacon", "not counts")
	if st, _ := guest.do("POST", "/theme-beacon", map[string]any{"e": []any{}}, "X-Requested-With", ""); st != 403 {
		t.Fatalf("without X-Requested-With: %d", st)
	}
	if err := httpSrv.ThemeStats.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	admin := adminClient(t)
	out := admin.want(200, "", "GET", "/admin/themes", nil)
	classic := list(out, "themes")[0].(map[string]any)
	if w := classic["week"].(map[string]any); w["opens"].(float64) < 1 || w["checkouts"].(float64) < 1 {
		t.Fatalf("classic's week: %v", classic)
	}
	if _, ok := out["alerts"].([]any); !ok {
		t.Fatalf("the alerts: %v", out)
	}
	admin.want(404, "NOT_FOUND", "POST", "/admin/theme-alerts/999999999/read", nil)
	newClient(t).want(401, "UNAUTHENTICATED", "POST", "/admin/theme-alerts/1/read", nil)
}
