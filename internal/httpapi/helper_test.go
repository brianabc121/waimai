package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestHelperCatalog: every side's catalog is open to all, says whether the
// platform switched the helper on there and what it looks like, and is asked
// again with its ETag (docs/HELPER_DESIGN.md §16.3, §16.4).
func TestHelperCatalog(t *testing.T) {
	anon, admin := newClient(t), adminClient(t)
	keepIntegrations(t)
	for _, side := range []string{"customer", "merchant", "hq", "work"} {
		out := anon.want(200, "", "GET", "/help/catalog?side="+side, nil)
		es, _ := out["entries"].([]any)
		if out["side"] != side || out["on"] != true || out["look"] != "pet" || len(es) < 8 || len(out["version"].(string)) != 12 {
			t.Fatalf("%s: %v %v %v %d entries", side, out["side"], out["on"], out["look"], len(es))
		}
	}
	anon.want(422, "VALIDATION", "GET", "/help/catalog?side=admin", nil)
	etag := func(side, have string) (int, string) {
		req, _ := http.NewRequest("GET", server.URL+"/api/v1/help/catalog?side="+side, nil)
		if have != "" {
			req.Header.Set("If-None-Match", have)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("ETag")
	}
	st, tag := etag("customer", "")
	if st != 200 || !strings.HasPrefix(tag, `W/"`) {
		t.Fatalf("first: %d %q", st, tag)
	}
	if st, _ := etag("customer", tag); st != http.StatusNotModified {
		t.Fatalf("again with its ETag: %d", st)
	}
	// switched off on the customers' side, and the simple button for all: a new ETag
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_CUSTOMER_ON": "false", "HELPER_LOOK": "plain"}})
	if st, tag2 := etag("customer", tag); st != 200 || tag2 == tag {
		t.Fatalf("after the switch: %d %q", st, tag2)
	}
	if out := anon.want(200, "", "GET", "/help/catalog?side=customer", nil); out["on"] != false || out["look"] != "plain" {
		t.Fatalf("customers' side off: %v %v", out["on"], out["look"])
	}
	if out := anon.want(200, "", "GET", "/help/catalog?side=merchant", nil); out["on"] != true || out["look"] != "plain" {
		t.Fatalf("the back office stays on: %v %v", out["on"], out["look"])
	}
	// every page knows from /config whether to download the helper at all (§5)
	conf := anon.want(200, "", "GET", "/config", nil)
	if h, _ := conf["helper"].(map[string]any); h["customer"] != false || h["merchant"] != true || h["hq"] != true || h["work"] != true {
		t.Fatalf("/config's helper: %v", h)
	}
	// and the look, for the first button before the catalog has come
	if conf["helper_look"] != "plain" {
		t.Fatalf("/config's helper_look: %v", conf["helper_look"])
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_WORK_ON": "yes"}})
	admin.want(422, "VALIDATION", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_LOOK": "cat"}})
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"HELPER_CUSTOMER_ON": "", "HELPER_LOOK": ""}})
	if out := anon.want(200, "", "GET", "/help/catalog?side=customer", nil); out["on"] != true || out["look"] != "pet" {
		t.Fatalf("back to the defaults: %v %v", out["on"], out["look"])
	}
}

// TestHelperPrefs: a person's switch, place and look (ZS7–ZS9): a customer's
// by their account, the staff's by theirs; "today off" comes back by itself;
// closing the account takes them away.
func TestHelperPrefs(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/helper", nil)
	newClient(t).want(401, "UNAUTHENTICATED", "GET", "/help/me", nil)
	cust := verifiedCustomer(t)
	if p := cust.want(200, "", "GET", "/customer/helper", nil); p["state"] != "on" || p["saved"] != false || p["side"] != "" || p["y"] != nil {
		t.Fatalf("never chose: %v", p)
	}
	if p := cust.want(200, "", "PUT", "/customer/helper", map[string]any{"side": "left", "y": 0.4242, "look": "plain"}); p["side"] != "left" ||
		p["y"] != 0.424 || p["look"] != "plain" || p["state"] != "on" || p["saved"] != true {
		t.Fatalf("moved: %v", p)
	}
	cust.want(422, "VALIDATION", "PUT", "/customer/helper", map[string]any{"state": "today_off"})
	cust.want(422, "VALIDATION", "PUT", "/customer/helper", map[string]any{"state": "today_off", "off_until": time.Now().Add(48 * time.Hour)})
	cust.want(422, "VALIDATION", "PUT", "/customer/helper", map[string]any{"y": 1.5})
	cust.want(422, "VALIDATION", "PUT", "/customer/helper", map[string]any{"state": "maybe"})
	if p := cust.want(200, "", "PUT", "/customer/helper", map[string]any{"state": "today_off", "off_until": time.Now().Add(5 * time.Hour)}); p["state"] != "today_off" ||
		p["off_until"] == nil || p["side"] != "left" {
		t.Fatalf("today off: %v", p)
	}
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if _, err := a.DB.Exec(ctx, `UPDATE helper_prefs SET off_until = now() - interval '1 minute' WHERE account_kind='customer' AND account_id=$1`, custID); err != nil {
		t.Fatal(err)
	}
	if p := cust.want(200, "", "GET", "/customer/helper", nil); p["state"] != "on" || p["off_until"] != nil {
		t.Fatalf("the next day: %v", p)
	}
	if p := cust.want(200, "", "PUT", "/customer/helper", map[string]any{"state": "off", "clear_y": true}); p["state"] != "off" || p["y"] != nil || p["look"] != "plain" {
		t.Fatalf("off: %v", p)
	}

	// the staff: one row for the back office, the head office and the workbench
	owner := login(t, f.owner)
	if p := owner.want(200, "", "GET", "/help/me", nil); p["state"] != "on" || p["saved"] != false {
		t.Fatalf("the owner never chose: %v", p)
	}
	owner.want(200, "", "PUT", "/help/me", map[string]any{"look": "pet", "side": "right"})
	if p := login(t, f.owner).want(200, "", "GET", "/help/me", nil); p["look"] != "pet" || p["side"] != "right" {
		t.Fatalf("on another device: %v", p)
	}
	if p := login(t, f.cashier).want(200, "", "GET", "/help/me", nil); p["saved"] != false {
		t.Fatalf("each their own: %v", p)
	}

	// closing the account
	cust.want(200, "", "POST", "/customer/close", map[string]any{"confirm": "注销"})
	var left int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM helper_prefs WHERE account_kind='customer' AND account_id=$1`, custID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("closed: %d rows, %v", left, err)
	}
}
