package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's 开放平台 and the owner's own records (docs/OPEN_API_DESIGN.md
// §9.1, §9.2, §9.6): what keys called, by whom, how it went; the platform
// pauses a key with a reason; the limit rules take effect at once; the API
// monitor tells the open API from the pages.
func TestOpenMonitor(t *testing.T) {
	ctx := context.Background()
	f, other := newFixture(t), newFixture(t)
	b := fmt.Sprint(f.branchID)
	owner := twoStepOwner(t, f)
	kid, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	otherOwner := twoStepOwner(t, other)
	otherKid, otherToken := newOpenKey(t, otherOwner, other.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}

	// the key's count of these 15 minutes starts again on the quarter hour: what the usage says of it is only
	// asked when the calls and the reading fell in the same quarter (the test failed when a run crossed :00, :15,
	// :30 or :45 between them, reading the new quarter's count)
	quarterEnds := httpSrv.OpenStats.QuarterEnds()
	erp := newOpenCall(t, token)
	erp.want(200, "", "GET", "/me")
	erp.want(200, "", "GET", "/stores/"+b+"/orders")
	erp.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/stores/%d/orders", other.branchID))
	erp.want(422, "VALIDATION", "GET", "/stores/"+b+"/orders?limit=500")
	newOpenCall(t, otherToken).want(200, "", "GET", "/me")
	if err := httpSrv.OpenStats.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	admin := adminClient(t)
	// the overview: this key among the callers, its errors counted
	ov := admin.want(200, "", "GET", "/admin/open-api/overview?range=1h", nil)
	if ov["totals"].(map[string]any)["calls"].(float64) < 5 || ov["active_keys"].(float64) < 2 || len(ov["series"].([]any)) != 60 {
		t.Fatalf("overview: %v", ov["totals"])
	}
	// the rankings: the most first, at most ten (other tests' keys are in them too)
	for _, top := range [][2]string{{"top_calls", "calls"}, {"top_errors", "errors"}, {"top_limited", "limited"}} {
		l := ov[top[0]].([]any)
		if len(l) > 10 || top[0] != "top_limited" && len(l) == 0 {
			t.Fatalf("%s: %v", top[0], l)
		}
		for i := 1; i < len(l); i++ {
			if l[i].(map[string]any)[top[1]].(float64) > l[i-1].(map[string]any)[top[1]].(float64) {
				t.Fatalf("%s out of order: %v", top[0], l)
			}
		}
	}
	admin.want(422, "VALIDATION", "GET", "/admin/open-api/overview?range=1y", nil)
	admin.want(200, "", "GET", "/admin/open-api/overview?range=30d", nil)
	admin.want(200, "", "GET", "/admin/open-api/overview?range=7d", nil)

	// the callers: one merchant's, by name
	cl := admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/callers?range=1h&merchant_id=%d", mid), nil)
	row := cl["items"].([]any)[0].(map[string]any)
	if cl["total"].(float64) != 1 || row["key_id"].(float64) != float64(kid) || row["calls"].(float64) != 4 ||
		row["c4"].(float64) != 2 || row["state"] != "active" || row["stores"].(float64) != 1 {
		t.Fatalf("callers: %v", cl)
	}
	one := admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/callers/%d", kid), nil)
	cv := one["caller"].(map[string]any)
	if len(cv["series"].([]any)) != 168 || len(cv["stores"].([]any)) != 1 || len(cv["codes"].([]any)) != 2 ||
		one["use"].(map[string]any)["limits"].(map[string]any)["read"].(map[string]any)["rate"].(float64) != 10 {
		t.Fatalf("one caller: %v", one)
	}
	routes := admin.want(200, "", "GET", "/admin/open-api/routes?range=1h", nil)["routes"].([]any)
	if len(routes) == 0 {
		t.Fatal("no routes")
	}

	// the request log: by key, by status class, never the bodies
	rl := admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/requests?key_id=%d&status=4", kid), nil)
	if rl["total"].(float64) != 2 {
		t.Fatalf("requests: %v", rl)
	}
	r0 := rl["items"].([]any)[0].(map[string]any)
	if r0["field"] != "limit" || r0["key_name"] == "" || r0["merchant"] == "" {
		t.Fatalf("a request: %v", r0)
	}

	// the owner sees their own keys' calls only, and their usage today
	mine := owner.want(200, "", "GET", "/merchant/branches/"+b+"/open-requests", nil)
	if mine["total"].(float64) != 4 {
		t.Fatalf("the owner's records: %v", mine)
	}
	for _, x := range mine["items"].([]any) {
		if m := x.(map[string]any); m["key_id"].(float64) != float64(kid) || m["message"] != nil {
			t.Fatalf("an owner's record: %v", m)
		}
	}
	if l := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/open-requests?key_id=%d", b, otherKid), nil); l["total"].(float64) != 0 {
		t.Fatalf("another merchant's key: %v", l)
	}
	login(t, f.cashier).want(403, "OWNER_ONLY", "GET", "/merchant/branches/"+b+"/open-requests", nil)
	use := owner.want(200, "", "GET", "/merchant/branches/"+b+"/open-usage", nil)
	if k := use["keys"].([]any); len(k) != 1 || k[0].(map[string]any)["calls"].(float64) != 4 ||
		time.Now().Before(quarterEnds) && use["use"].(map[string]any)[fmt.Sprint(kid)].(map[string]any)["quarter_used"].(float64) < 4 {
		t.Fatalf("usage: %v", use)
	}
	newClient(t).want(401, "UNAUTHENTICATED", "GET", "/admin/open-api/overview", nil)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/open-api/callers", nil)

	// the platform pauses a key, with a reason the owner sees; then lets it go
	admin.want(422, "VALIDATION", "POST", fmt.Sprintf("/admin/open-api/callers/%d/pause", kid), map[string]any{"reason": ""})
	admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/callers/%d/pause", kid), map[string]any{"reason": "calls in a loop"})
	erp.want(403, "KEY_PAUSED", "GET", "/me")
	keys := owner.want(200, "", "GET", "/merchant/branches/"+b+"/open-keys", nil)["keys"].([]any)
	if k := keys[0].(map[string]any); k["state"] != "paused" || k["pause_reason"] != "calls in a loop" {
		t.Fatalf("the owner's key: %v", k)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/callers/%d/resume", kid), map[string]any{"reason": "fixed"})
	erp.want(200, "", "GET", "/me")
	var logged int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE target_type='api_key' AND target_id=$1`, kid).Scan(&logged)
	if logged != 2 {
		t.Fatalf("logged: %d", logged)
	}

	// the rules: a key's own read limit, in force at once, then removed
	defer func() {
		_, _ = a.DB.Exec(ctx, `DELETE FROM api_limit_rules WHERE scope='key' AND scope_id=$1`, kid)
		_ = httpSrv.ReloadOpenLimits(ctx)
	}()
	lim := admin.want(200, "", "GET", "/admin/open-limits", nil)
	if len(lim["layers"].([]any)) != 8 || lim["design"].(map[string]any)["read"].(map[string]any)["rate"].(float64) != 10 {
		t.Fatalf("limits: %v", lim)
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/open-limits", map[string]any{"scope": "key", "scope_id": kid, "layer": "read", "rate": 0})
	admin.want(404, "NOT_FOUND", "PUT", "/admin/open-limits", map[string]any{"scope": "key", "scope_id": 999999999, "layer": "read", "rate": 1})
	admin.want(200, "", "PUT", "/admin/open-limits", map[string]any{"scope": "key", "scope_id": kid, "layer": "read", "rate": 1,
		"burst": 1, "note": "test"})
	erp.want(200, "", "GET", "/me")
	erp.want(429, "RATE_LIMITED", "GET", "/me")
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/open-limits?scope=key&scope_id=%d&layer=read", kid), nil)
	one = admin.want(200, "", "GET", fmt.Sprintf("/admin/open-api/callers/%d", kid), nil)
	if one["use"].(map[string]any)["limits"].(map[string]any)["read"].(map[string]any)["rate"].(float64) != 10 {
		t.Fatalf("back to the default: %v", one["use"])
	}

	// the API monitor: the open API and the platforms' apart from the pages
	if err := httpSrv.Metrics.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	for src, open := range map[string]bool{"open": true, "pages": false} {
		m := admin.want(200, "", "GET", "/admin/metrics/api?range=1h&source="+src, nil)
		for _, x := range m["routes"].([]any) {
			route := x.(map[string]any)["route"].(string)
			if (strings.HasPrefix(route, "/open/") || strings.HasPrefix(route, "/platform/")) != open {
				t.Fatalf("source %s: %s", src, route)
			}
		}
	}
	admin.want(422, "VALIDATION", "GET", "/admin/metrics/api?range=1h&source=nope", nil)
	admin.want(200, "", "GET", "/admin/metrics/errors?source=open", nil)
}

// The alerts over HTTP (docs/OPEN_API_DESIGN.md §9.5): a revoked key tried
// is logged under the key (not against its merchant) with the country the
// CDN says; the worker's look opens the alert, the platform sees it with its
// red dot and clicks 知道了.
func TestOpenAlertsOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	owner := twoStepOwner(t, f)
	kid, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM open_alerts WHERE key_id=$1`, kid)
	})
	// the site says every call comes through Cloudflare (review a8647ba A-12)
	httpSrv.Cfg.CFCountryTrusted = true
	t.Cleanup(func() { httpSrv.Cfg.CFCountryTrusted = false })
	erp := newOpenCall(t, token)
	erp.want(200, "", "GET", "/me", "CF-IPCountry", "sg")
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/open-keys/%d/revoke", f.branchID, kid),
		map[string]any{"reason": "换了", "password": "password1"})
	httpSrv.ForgetOpenKey(kid)
	erp.want(401, "KEY_REVOKED", "GET", "/me", "CF-IPCountry", "T1")
	if err := httpSrv.OpenStats.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var got []string
	rows, err := a.DB.Query(ctx, `SELECT code || ':' || country || ':' || merchant_id FROM open_api_requests WHERE key_id=$1 ORDER BY id`, kid)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	rows.Close()
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM api_keys WHERE id=$1`, kid).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != fmt.Sprintf(":SG:%d,KEY_REVOKED::%d", mid, mid) {
		t.Fatalf("the log: %v", got)
	}
	if _, err := a.OpenAlertsCheck(ctx); err != nil {
		t.Fatal(err)
	}

	admin := adminClient(t)
	v := admin.want(200, "", "GET", "/admin/open-api/alerts", nil)
	var id float64
	for _, x := range v["open"].([]any) {
		al := x.(map[string]any)
		if al["kind"] == app.AlertRevokedTried && al["key_id"] == float64(kid) {
			id = al["id"].(float64)
			if al["merchant_id"] != float64(mid) || al["key_name"] == "" || al["facts"].(map[string]any)["tries"] != 1.0 || al["noted_at"] == nil {
				t.Fatalf("the alert: %v", al)
			}
		}
	}
	if id == 0 {
		t.Fatalf("no alert: %v", v["open"])
	}
	before := admin.want(200, "", "GET", "/admin/open-api/alerts/unread", nil)["unread"].(float64)
	admin.want(200, "", "POST", fmt.Sprintf("/admin/open-api/alerts/%d/read", int64(id)), nil)
	if after := admin.want(200, "", "GET", "/admin/open-api/alerts/unread", nil)["unread"].(float64); after != before-1 {
		t.Fatalf("unread %v → %v", before, after)
	}
	admin.want(404, "NOT_FOUND", "POST", "/admin/open-api/alerts/999999999/read", nil)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/open-api/alerts", nil)
}
