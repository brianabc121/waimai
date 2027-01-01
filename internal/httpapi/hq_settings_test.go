package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// 设置下发 over HTTP (docs/CHAIN_DESIGN.md §13, §24.20): the template saved,
// previewed and handed down, the record, what a store is handed, the
// store's page refusing a locked setting; the area manager may not see it,
// the platform only looks.
func TestHQSettingsRoutes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := adminClient(t)
	var mid int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, f.branchID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/hq/%d", mid)
	b := admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid), map[string]any{"name": "Two", "slug": uniq("two")})
	b2 := int64(b["id"].(float64))
	owner := login(t, f.owner)

	p := owner.want(200, "", "GET", base+"/settings", nil)
	settings := 0
	for _, r := range p["rows"].([]any) {
		if k := r.(map[string]any)["key"].(string); !strings.HasPrefix(k, "f.") {
			settings++
		}
	}
	if settings != 15 || len(p["rows"].([]any)) <= 15 || p["can_edit"] != true || p["unpublished"] != false {
		t.Fatalf("the page: %d settings, %v", settings, p)
	}
	owner.want(409, "HQ_SETTINGS_EMPTY", "POST", base+"/settings/publish", map[string]any{})
	owner.want(422, "VALIDATION", "PUT", base+"/settings", map[string]any{"rows": []map[string]any{
		{"key": "hours", "mode": "lock", "value": map[string]any{"open": "10:00", "close": "22:00"}}}})
	owner.want(200, "", "PUT", base+"/settings", map[string]any{"rows": []map[string]any{
		{"key": "tax", "mode": "lock", "value": map[string]any{"rate_bp": 1200, "inclusive": true}},
		{"key": "accept", "mode": "suggest", "value": map[string]any{"minutes": 7}},
		// the ticket checked before a delivery leaves, off for every store (docs/HANDOFF_CHECK_DESIGN.md §7),
		// a 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §10)
		{"key": "f.handoff_check", "mode": "lock", "value": map[string]any{"on": false}},
	}})
	pv := owner.want(200, "", "GET", base+"/settings/preview", nil)
	if pv["stores"].(float64) != 2 || len(pv["lines"].([]any)) != 6 {
		t.Fatalf("the preview: %v", pv)
	}
	out := owner.want(200, "", "POST", base+"/settings/publish", map[string]any{"override": false})
	if out["stores"].(float64) != 2 {
		t.Fatalf("handed down: %v", out)
	}
	p = owner.want(200, "", "GET", base+"/settings", nil)
	pubs := p["publishes"].([]any)
	if p["unpublished"] != false || len(pubs) != 1 {
		t.Fatalf("the records: %v", p)
	}
	id := int64(pubs[0].(map[string]any)["id"].(float64))
	r := owner.want(200, "", "GET", fmt.Sprintf("%s/settings/publishes/%d", base, id), nil)
	if len(r["lines"].([]any)) != 6 {
		t.Fatalf("the record: %v", r)
	}

	// the store's side
	s := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/hq-settings", b2), nil)
	if locks := s["locks"].(map[string]any); locks["tax"] == nil || s["suggested"].(map[string]any)["accept"] == nil {
		t.Fatalf("what the store is handed: %v", s)
	}
	owner.want(409, "HQ_SETTING", "PUT", fmt.Sprintf("/merchant/branches/%d/settings", b2), map[string]any{"name": "Two",
		"tax_rate_bp": 0, "accept_timeout_minutes": 7, "open_time": "00:00", "close_time": "00:00"})
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/settings", b2), map[string]any{"name": "Two",
		"tax_rate_bp": 1200, "tax_inclusive": true, "accept_timeout_minutes": 9, "open_time": "00:00", "close_time": "00:00"})
	// the check handed down off, and locked: its switch on the 进阶功能 page cannot turn it on
	dsp := fmt.Sprintf("/merchant/branches/%d/dispatch", b2)
	if d := owner.want(200, "", "GET", dsp, nil); d["handoff_check"] != false {
		t.Fatalf("handed down off: %v", d["handoff_check"])
	}
	check := fmt.Sprintf("/merchant/branches/%d/features/handoff_check", b2)
	owner.want(409, "FEATURE_LOCKED", "POST", check, map[string]any{"on": true})
	owner.want(200, "", "POST", check, map[string]any{"on": false})

	// the area manager has no 下发设置; the platform reads and may not write
	g := owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	var cashier int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier); err != nil {
		t.Fatal(err)
	}
	owner.want(200, "", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{int64(g["id"].(float64))}})
	login(t, f.cashier).want(403, "FORBIDDEN", "GET", base+"/settings", nil)
	if p := admin.want(200, "", "GET", base+"/settings", nil); p["can_edit"] != false {
		t.Fatalf("the platform's view: %v", p["can_edit"])
	}
	admin.want(403, "READ_ONLY", "POST", base+"/settings/publish", map[string]any{})
}
