package httpapi_test

import (
	"context"
	"strings"
	"testing"
)

// The open API's sandbox over HTTP (docs/OPEN_API_DESIGN.md §10, batch
// 6下): the pages learn it from /config; the platforms' description shows
// the store's side played only there, and there it answers; on the live
// site it is 404; the live site names where the sandbox is.
func TestSandboxOverHTTP(t *testing.T) {
	ctx := context.Background()
	var grab int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE prefix='Grab'`).Scan(&grab); err != nil {
		t.Fatal(err)
	}
	admin := adminClient(t)
	out := admin.want(201, "", "POST", "/admin/open-api/partners", map[string]any{"name": uniq("沙箱"), "platform_ids": []int64{grab}})
	partner := out["partner"].(map[string]any)
	pc := newPlatformCall(t)
	_, tok := pc.want(200, "", "POST", "/oauth/token", map[string]any{"client_id": partner["client_id"], "client_secret": out["client_secret"]})
	pc.token = tok["access_token"].(string)

	sandboxPaths := func() (n int, url any) {
		t.Helper()
		_, doc := newPlatformCall(t).want(200, "", "GET", "/openapi.json", nil)
		for p := range doc["paths"].(map[string]any) {
			if strings.HasPrefix(p, "/sandbox/") {
				n++
			}
		}
		return n, doc["info"].(map[string]any)["x-hippo-sandbox-url"]
	}
	cfg := func() any {
		t.Helper()
		return newClient(t).want(200, "", "GET", "/config", nil)["sandbox"]
	}

	// the live site: nothing of it, and where the sandbox is
	httpSrv.Cfg.OpenSandboxURL = "https://sandbox.order.example.com"
	t.Cleanup(func() { httpSrv.Cfg.OpenSandboxURL = "" })
	if n, url := sandboxPaths(); n != 0 || url != "https://sandbox.order.example.com" {
		t.Fatalf("live: %d sandbox routes, sandbox at %v", n, url)
	}
	if cfg() != false {
		t.Fatal("the live site says it is the sandbox")
	}
	pc.want(404, "NOT_FOUND", "POST", "/sandbox/orders/GF-1/accept", nil)

	// the sandbox
	a.OpenSandbox = true
	t.Cleanup(func() { a.OpenSandbox = false })
	// accept, reject, ready, cancel; and of an order the store delivers: rider-assign, rider-pickup, deliver, deliver-fail
	if n, _ := sandboxPaths(); n != 8 {
		t.Fatalf("the sandbox describes %d of the store's actions", n)
	}
	if cfg() != true {
		t.Fatal("the sandbox does not say so")
	}
	pc.want(404, "ORDER_NOT_FOUND", "POST", "/sandbox/orders/GF-1/accept", nil)
	pc.want(404, "ORDER_NOT_FOUND", "POST", "/sandbox/orders/GF-1/reject", map[string]any{"reason": "缺货"})
	pc.want(404, "ORDER_NOT_FOUND", "POST", "/sandbox/orders/GF-1/rider-assign", nil)
	pc.want(404, "ORDER_NOT_FOUND", "POST", "/sandbox/orders/GF-1/deliver-fail", map[string]any{"reason": "refused"})
	pc.want(422, "VALIDATION", "POST", "/sandbox/orders/GF-1/cancel", map[string]any{"reason": strings.Repeat("x", 201)})
	if st, _, _ := pc.raw("POST", "/sandbox/orders/GF-1/cancel", strings.NewReader("{"), "Content-Type", "application/json"); st != 422 {
		t.Fatalf("a broken body: %d", st)
	}
	// a partner's token it is: no token, no sandbox
	newPlatformCall(t).want(401, "UNAUTHENTICATED", "POST", "/sandbox/orders/GF-1/accept", nil)
}
