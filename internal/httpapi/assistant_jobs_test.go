package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// A customer asks a store whether it is hiring: the assistant answers with
// the store's open jobs as cards (docs/SECONDHAND_JOBS_DESIGN.md §13).
func TestAssistantJobs(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	admin := adminClient(t)
	assistOn(t, admin, nil)
	owner := login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	try := func(text string) map[string]any {
		t.Helper()
		return owner.want(200, "", "POST", "/merchant/branches/"+bid+"/assistant/try", map[string]any{"messages": []map[string]string{{"from": "customer", "text": text}}})
	}
	if out := try("你们招人吗"); !strings.Contains(out["reply"].(string), "没有在招") || len(list(out, "cards")) != 0 {
		t.Fatalf("no job open: %v", out)
	}
	var job int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO hire_posts (branch_id, category, title, kind, headcount, pay_min, pay_max, pay_unit, currency, permit,
			status, expires_at, published_at) VALUES ($1, 'waiter', '午市服务员', 'part', 1, 60000, 80000, 'day', 'PHP', 'have', 'published', now() + interval '30 days', now())
		RETURNING id`, f.branchID).Scan(&job); err != nil {
		t.Fatal(err)
	}
	// a job waiting for the platform is not said
	if _, err := a.DB.Exec(ctx, `INSERT INTO hire_posts (branch_id, category, title, kind, headcount, pay_min, pay_max, pay_unit, currency, permit,
			status, expires_at) VALUES ($1, 'cook', '炒锅师傅', 'full', 1, 2000000, 2500000, 'month', 'PHP', 'have', 'pending', now() + interval '30 days')`, f.branchID); err != nil {
		t.Fatal(err)
	}
	out := try("你们招人吗")
	cards := list(out, "cards")
	if !strings.Contains(out["reply"].(string), "午市服务员") || strings.Contains(out["reply"].(string), "炒锅") || len(cards) != 1 ||
		cards[0].(map[string]any)["k"] != "job" || fmt.Sprint(cards[0].(map[string]any)["id"]) != fmt.Sprint(job) {
		t.Fatalf("the open job, as a card: %v", out)
	}
	// asking about something else brings no job
	if out := try("几点开门"); len(list(out, "cards")) != 0 {
		t.Fatalf("a job for the hours: %v", out)
	}
}
