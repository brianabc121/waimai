package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// 消息助手下发 over HTTP (docs/CHAIN_DESIGN.md §24.21): the head office's
// questions written, listed, changed and deleted, shown on a store's
// knowledge tab and not editable there; the assistant's switch locked
// through the hand-down and the store's assistant page refused; the area
// manager may not see it, the platform only looks.
func TestHQAssistRoutes(t *testing.T) {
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

	l := owner.want(200, "", "GET", base+"/assist-faqs", nil)
	if len(l["faqs"].([]any)) != 0 || l["can_edit"] != true || l["max"].(float64) != 100 {
		t.Fatalf("the list before: %v", l)
	}
	owner.want(422, "VALIDATION", "POST", base+"/assist-faqs", map[string]any{"question": "", "answer": "x"})
	q := owner.want(200, "", "POST", base+"/assist-faqs", map[string]any{"question": "会员卡全连锁通用吗？", "answer": "通用"})
	id := int64(q["id"].(float64))
	owner.want(200, "", "PUT", fmt.Sprintf("%s/assist-faqs/%d", base, id), map[string]any{"question": "会员卡全连锁通用吗？", "answer": "通用，每家店都能用"})
	k := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/assistant/knowledge", b2), nil)
	hq := k["hq"].([]any)
	if len(hq) != 1 || hq[0].(map[string]any)["answer"] != "通用，每家店都能用" {
		t.Fatalf("the store's knowledge tab: %v", k["hq"])
	}
	owner.want(404, "NOT_FOUND", "PUT", fmt.Sprintf("/merchant/branches/%d/assistant/faqs/%d", b2, id), map[string]any{"question": "x", "answer": "y"})
	owner.want(404, "NOT_FOUND", "DELETE", fmt.Sprintf("/merchant/branches/%d/assistant/faqs/%d", b2, id), nil)

	// the switch locked off
	owner.want(200, "", "PUT", base+"/settings", map[string]any{"rows": []map[string]any{
		{"key": "assist", "mode": "lock", "value": map[string]any{"on": false, "when": "instant"}}}})
	owner.want(200, "", "POST", base+"/settings/publish", map[string]any{"override": false})
	st := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/assistant", b2), nil)
	set := st["settings"].(map[string]any)
	if set["enabled"] != false {
		t.Fatalf("the store's assistant after the hand-down: %v", set)
	}
	set["enabled"] = true
	owner.want(409, "HQ_SETTING", "PUT", fmt.Sprintf("/merchant/branches/%d/assistant", b2), set)
	set["enabled"], set["name"] = false, "小河"
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/assistant", b2), set)

	// the area manager has no 下发设置; the platform reads and may not write
	g := owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})
	var cashier int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.cashier).Scan(&cashier); err != nil {
		t.Fatal(err)
	}
	owner.want(200, "", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []int64{int64(g["id"].(float64))}})
	login(t, f.cashier).want(403, "FORBIDDEN", "GET", base+"/assist-faqs", nil)
	if l := admin.want(200, "", "GET", base+"/assist-faqs", nil); l["can_edit"] != false {
		t.Fatalf("the platform's view: %v", l)
	}
	admin.want(403, "READ_ONLY", "DELETE", fmt.Sprintf("%s/assist-faqs/%d", base, id), nil)
	owner.want(200, "", "DELETE", fmt.Sprintf("%s/assist-faqs/%d", base, id), nil)
	if l := owner.want(200, "", "GET", base+"/assist-faqs", nil); len(l["faqs"].([]any)) != 0 {
		t.Fatalf("deleted: %v", l)
	}
}
