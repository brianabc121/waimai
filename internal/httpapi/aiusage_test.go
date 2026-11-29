package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The token usage page and the model service's buttons
// (docs/AI_USAGE_DESIGN.md): administrators only; the calls of one store's
// task are found by merchant and by task, traced and exported.
func TestAIUsageOverHTTP(t *testing.T) {
	f := newFixture(t)
	admin, owner := adminClient(t), login(t, f.owner)
	ctx := context.Background()

	for _, r := range [][2]string{{"GET", "/admin/ai-usage"}, {"GET", "/admin/ai-usage/calls"}, {"GET", "/admin/ai-usage/export"},
		{"POST", "/admin/ai/test"}, {"GET", "/admin/ai/models"}} {
		owner.want(401, "UNAUTHENTICATED", r[0], r[1], map[string]any{})
		newClient(t).want(401, "UNAUTHENTICATED", r[0], r[1], map[string]any{})
	}

	// two requests of one task of the store, as the gateway writes them down
	var merchant int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, f.branchID).Scan(&merchant); err != nil {
		t.Fatal(err)
	}
	task := time.Now().UnixNano() % 1e12
	var first int64
	for i, status := range []string{"failed", "ok"} {
		var id int64
		if err := a.DB.QueryRow(ctx, `INSERT INTO ai_calls (started_at, feature, merchant_id, branch_id, actor_kind, actor_name,
				ref_kind, ref_id, detail, attempt, source, protocol, endpoint, model, input_tokens, output_tokens, cost_usd, status, http_status, error_code)
			VALUES (now(), 'menu_image_read', $1, $2, 'staff', '店长', 'http_test', $3, 'menu.jpg', $4, 'relay', 'anthropic', 'relay.example.com',
				'claude-opus-5-5', $5, $6, $7, $8, $9, $10) RETURNING id`,
			merchant, f.branchID, task, i+1, []int{0, 1000}[i], []int{0, 200}[i], []any{nil, 0.008}[i], status, []int{400, 200}[i],
			[]string{"bad_request", ""}[i]).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if first == 0 {
			first = id
		}
	}

	sum := admin.want(200, "", "GET", fmt.Sprintf("/admin/ai-usage?merchant=%d&tz=Asia/Manila", merchant), nil)
	tot := sum["totals"].(map[string]any)
	if tot["calls"].(float64) < 2 || tot["failed"].(float64) < 1 || tot["tokens"].(float64) < 1200 || len(sum["stores"].([]any)) == 0 {
		t.Fatalf("one merchant's usage: %v", sum)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/ai-usage?merchant=somebody", nil)
	admin.want(422, "VALIDATION", "GET", "/admin/ai-usage?status=maybe", nil)

	list := admin.want(200, "", "GET", fmt.Sprintf("/admin/ai-usage/calls?ref_kind=http_test&ref_id=%d", task), nil)
	if list["total"].(float64) != 2 || len(list["items"].([]any)) != 2 {
		t.Fatalf("the task's calls: %v", list)
	}
	d := admin.want(200, "", "GET", fmt.Sprintf("/admin/ai-usage/calls/%d", first), nil)
	if c := d["call"].(map[string]any); c["status"] != "failed" || c["error_code"] != "bad_request" || c["branch_name"] == "" ||
		len(d["related"].([]any)) != 2 || d["related_totals"].(map[string]any)["tokens"].(float64) != 1200 {
		t.Fatalf("the trace: %v", d)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/ai-usage/calls/999999999999", nil)

	st, h, body := admin.raw(fmt.Sprintf("/admin/ai-usage/export?ref_kind=http_test&ref_id=%d", task))
	csv := string(body)
	if st != 200 || !strings.HasPrefix(h.Get("Content-Type"), "text/csv") || !strings.Contains(h.Get("Content-Disposition"), "token-usage-") ||
		!strings.HasPrefix(csv, "\ufeff编号,时间,商户") || strings.Count(strings.TrimSpace(csv), "\n") != 2 || !strings.Contains(csv, "menu.jpg") {
		t.Fatalf("export: %d %v %q", st, h, csv)
	}

	// no model service set up in the tests
	admin.want(503, "AI_OFF", "POST", "/admin/ai/test", map[string]any{"model": "claude-opus-5-5"})
	admin.want(503, "AI_OFF", "GET", "/admin/ai/models", nil)
}
