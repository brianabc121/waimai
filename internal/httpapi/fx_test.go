package httpapi_test

import (
	"context"
	"net/http"
	"testing"
)

// 汇率页 over HTTP (docs/EXCHANGE_RATE_DESIGN.md §11.3, §12): the three
// answers are open to all and say how long they may be kept; the back
// office's are the platform's. The prices are the stub's (TestMain).

func fxCacheControl(t *testing.T, path string) string {
	t.Helper()
	req, _ := http.NewRequest("GET", server.URL+"/api/v1"+path, nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.77")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("%s: %d", path, resp.StatusCode)
	}
	return resp.Header.Get("Cache-Control")
}

func TestRatesOverHTTP(t *testing.T) {
	ctx := context.Background()
	if _, err := a.DB.Exec(ctx, `UPDATE fx_meta SET next_at = now()`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.FxFetchDue(ctx); err != nil {
		t.Fatal(err)
	}
	anon, cust, admin := newClient(t), verifiedCustomer(t), adminClient(t)

	b := anon.want(200, "", "GET", "/rates/board?country=PH&lang=zh", nil)
	hero, _ := b["hero"].(map[string]any)
	if b["local"] != "PHP" || b["from"] != "asked" || hero == nil || hero["base"] != "CNY" || len(b["rows"].([]any)) == 0 {
		t.Fatalf("board: %v", b)
	}
	if cc := fxCacheControl(t, "/rates/board?country=PH&lang=zh"); cc != "public, max-age=600" {
		t.Fatalf("board asked with its country: %q", cc)
	}
	// without a country the answer is the visit's own
	if cc := fxCacheControl(t, "/rates/board?lang=zh"); cc != "private, max-age=600" {
		t.Fatalf("board by the visit: %q", cc)
	}
	h := anon.want(200, "", "GET", "/rates/history?base=CNY&quote=PHP&range=1w&lang=en", nil)
	if pts, _ := h["points"].([]any); len(pts) == 0 || h["row"] == nil {
		t.Fatalf("history: %v", h)
	}
	anon.want(422, "VALIDATION", "GET", "/rates/history?base=CNY&quote=PHP&range=9y", nil)
	anon.want(404, "NOT_FOUND", "GET", "/rates/history?base=CNY&quote=QQQ&range=1m", nil)
	cs := anon.want(200, "", "GET", "/rates/currencies?lang=en", nil)
	if list, _ := cs["currencies"].([]any); len(list) < 20 {
		t.Fatalf("currencies: %v", cs)
	}
	if cc := fxCacheControl(t, "/rates/currencies?lang=en"); cc != "public, max-age=600" {
		t.Fatalf("currencies: %q", cc)
	}

	// the back office: the platform's only
	anon.want(401, "UNAUTHENTICATED", "GET", "/admin/fx/status", nil)
	if st, _ := cust.do("GET", "/admin/fx/status", nil); st != 401 && st != 403 {
		t.Fatalf("a customer reads the rates' back office: %d", st)
	}
	st := admin.want(200, "", "GET", "/admin/fx/status", nil)
	if st["source"] != "stub" {
		t.Fatalf("status: %v", st)
	}
	f := admin.want(200, "", "POST", "/admin/fx/fetch", nil)
	if f["kind"] != "manual" || f["ok"] != true {
		t.Fatalf("fetch now: %v", f)
	}
	admin.want(200, "", "GET", "/admin/fx/held", nil)
	admin.want(200, "", "GET", "/admin/fx/fetches?limit=5", nil)
	admin.want(404, "NOT_FOUND", "GET", "/admin/fx/held/999999999/providers", nil)
	admin.want(409, "INVALID_STATE", "POST", "/admin/fx/held/999999999/confirm", nil)
	if list, _ := admin.want(200, "", "GET", "/admin/fx/currencies", nil)["currencies"].([]any); len(list) < 150 {
		t.Fatalf("currencies of the back office: %d", len(list))
	}
	admin.want(404, "NOT_FOUND", "PUT", "/admin/fx/currencies/QQQ", map[string]any{"shown": true})
	admin.want(422, "VALIDATION", "PUT", "/admin/fx/currencies/PHP", map[string]any{"shown": true, "unit": 3})
	c := admin.want(200, "", "GET", "/admin/fx/countries", nil)
	if banks, _ := c["banks"].([]any); len(banks) < 10 {
		t.Fatalf("banks: %v", c["banks"])
	}
	admin.want(200, "", "PUT", "/admin/fx/countries/SG", map[string]any{"entry_on": true, "codes": []string{"MYR", "CNY"}})
	sg := anon.want(200, "", "GET", "/rates/board?country=SG&lang=zh", nil)
	if rows := sg["rows"].([]any); len(rows) != 1 || rows[0].(map[string]any)["base"] != "MYR" {
		t.Fatalf("Singapore as set: %v", sg["rows"])
	}
	admin.want(200, "", "PUT", "/admin/fx/countries/SG", map[string]any{"entry_on": true})
}
