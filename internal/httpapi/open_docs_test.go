package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/httpapi"
)

// TestOpenDeveloperDocs: the two descriptions the developers' page is made
// from (docs/OPEN_API_DESIGN.md §6.9, batch 6): the merchants' with its
// query parameters, webhooks and limits, the platforms' with its bodies and
// callbacks, both valid where OpenAPI 3.1 wants a list.
func TestOpenDeveloperDocs(t *testing.T) {
	get := func(path string) map[string]any {
		t.Helper()
		res, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, res.StatusCode, raw)
		}
		// OpenAPI wants a list or nothing: "required": null breaks generators
		if strings.Contains(string(raw), `"required":null`) {
			t.Fatalf("%s has a null required", path)
		}
		out := map[string]any{}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	m := func(v any) map[string]any { x, _ := v.(map[string]any); return x }

	// every route a query parameter is written for is one of ours
	for _, k := range httpapi.OpenQueryDocRoutes() {
		if !httpSrv.OpenRouteKnown(k) {
			t.Errorf("query parameters for %s, which is not a route", k)
		}
	}

	doc := get("/open/v1/openapi.json")
	if doc["openapi"] != "3.1.0" || m(m(doc["info"]))["x-hippo-sandbox"] != false {
		t.Fatalf("info: %v", doc["info"])
	}
	orders := m(m(m(doc["paths"])["/stores/{store}/orders"])["get"])
	names := []string{}
	for _, p := range orders["parameters"].([]any) {
		names = append(names, m(p)["in"].(string)+":"+m(p)["name"].(string))
	}
	if !slices.Contains(names, "query:updated_since") || !slices.Contains(names, "query:cursor") || names[0] != "path:store" {
		t.Fatalf("orders' parameters: %v", names)
	}
	hooks := m(doc["webhooks"])
	for _, ty := range app.WebhookTypes {
		if hooks[ty] == nil {
			t.Errorf("webhooks: no %s", ty)
		}
	}
	if len(hooks) != len(app.WebhookTypes) || m(m(m(doc["components"])["schemas"])["Event"]) == nil {
		t.Fatalf("webhooks: %d, event %v", len(hooks), m(doc["components"])["schemas"])
	}
	lim := m(doc["x-hippo-limits"])
	// (the rules page may have changed them: only that they are there)
	if r, _ := m(m(lim["key"])["read"])["rate"].(float64); r < 1 || len(m(lim["key"])) != len(app.OpenLimitLayers) ||
		len(m(lim["partner"])) != len(app.PartnerLimitLayers) || lim["test_keys_halved"] != true {
		t.Fatalf("limits: %v", lim)
	}
	// a write's body says which fields it must have, a body with none says nothing
	accept := m(m(m(m(m(m(m(doc["paths"])["/orders/{order}/accept"])["post"])["requestBody"])["content"])["application/json"])["schema"])
	if _, has := accept["required"]; has {
		t.Fatalf("accept's body: %v", accept)
	}

	plat := get("/platform/v1/openapi.json")
	paths := m(plat["paths"])
	if len(paths) < 9 || m(m(plat["info"]))["title"] == nil {
		t.Fatalf("platform paths: %v", paths)
	}
	token := m(m(paths["/oauth/token"])["post"])
	if sec, ok := token["security"].([]any); !ok || len(sec) != 0 {
		t.Fatalf("the token route signs in with nothing: %v", token)
	}
	push := m(m(m(m(m(m(paths["/orders"])["post"])["requestBody"])["content"])["application/json"])["schema"])
	if req := push["required"].([]any); len(req) != 3 || req[0] != "platform_order_no" {
		t.Fatalf("push body: %v", push["required"])
	}
	if line := m(m(m(push["properties"])["items"])["items"]); len(line["required"].([]any)) != 4 {
		t.Fatalf("push line: %v", line)
	}
	// who delivers, with the address and the number of an order the store delivers
	// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5.1)
	dl := m(m(push["properties"])["delivery"])
	if req, _ := dl["required"].([]any); len(req) != 1 || req[0] != "by" || m(m(dl["properties"])["address"])["properties"] == nil ||
		m(m(m(dl["properties"])["recipient"])["properties"])["phone_pin"] == nil || m(dl["properties"])["fee"] == nil {
		t.Fatalf("push delivery: %v", dl)
	}
	// a number two platforms gave is told apart with ?platform= (review a8647ba E-1)
	for _, pth := range []string{"/orders/{no}", "/orders/{no}/cancel", "/orders/{no}/rider", "/orders/{no}/adjustments"} {
		var names []string
		for _, op := range m(paths[pth]) {
			for _, prm := range m(op)["parameters"].([]any) {
				names = append(names, m(prm)["name"].(string)+"@"+m(prm)["in"].(string))
			}
		}
		if !slices.Contains(names, "platform@query") || !slices.Contains(names, "no@path") {
			t.Fatalf("%s parameters: %v", pth, names)
		}
	}
	callbacks := m(plat["webhooks"])
	for _, ty := range append(slices.Clone(app.PartnerCallbackTypes), "callback.test") {
		if callbacks[ty] == nil {
			t.Errorf("callbacks: no %s", ty)
		}
	}
	if pl := m(plat["x-hippo-limits"]); len(m(pl["partner"])) != len(app.PartnerLimitLayers) || pl["test_partners_halved"] != true {
		t.Fatalf("platform limits: %v", pl)
	}
}
