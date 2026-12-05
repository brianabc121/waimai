package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// The models tab and the debug page (docs/MESSAGE_ASSISTANT_COST_DESIGN.md
// §5, §10.7) with the stand-in models: "stub-x" answers like "stub" with
// "（x）" after it, so that sets can be told apart.

func TestAssistantDebugPage(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	admin := adminClient(t)
	assistOn(t, admin, nil)
	clean := func() {
		for _, q := range []string{`DELETE FROM assist_model_configs`, `DELETE FROM assist_debug_runs`, `DELETE FROM assist_eval_cases`,
			`DELETE FROM ai_calls WHERE feature='assistant_debug'`} {
			if _, err := a.DB.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	clean()
	t.Cleanup(clean)
	bid := f.branchID
	owner := login(t, f.owner)
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/assistant", bid), map[string]any{"enabled": true, "mode": "instant",
		"idle_minutes": 3, "intents": []string{"order_status", "aftersale", "change_order", "product", "booking", "invoice", "store_info", "other"}})

	// the tab: the stand-in everywhere while ASSISTANT_MODEL is "stub"
	v := admin.want(200, "", "GET", "/admin/assistant/models", nil)
	cfg := v["config"].(map[string]any)
	if v["version"].(float64) != 0 || cfg["route"].(map[string]any)["model"] != "stub" || cfg["judge"].(map[string]any)["model"] != "stub-judge" {
		t.Fatalf("the tab: %v", v)
	}
	// a typed name is kept; nonsense is refused
	bad := map[string]any{"tiers": 1, "route": map[string]any{"model": "no spaces please"}}
	admin.want(422, "VALIDATION", "PUT", "/admin/assistant/models", map[string]any{"models": bad})
	cfg["tiers"] = 3
	saved := admin.want(200, "", "PUT", "/admin/assistant/models", map[string]any{"models": cfg, "note": "三档"})
	if saved["version"].(float64) == 0 || saved["config"].(map[string]any)["tiers"].(float64) != 3 {
		t.Fatalf("saved: %v", saved)
	}
	if h := list(admin.want(200, "", "GET", "/admin/assistant/models/history", nil), "versions"); len(h) != 1 || h[0].(map[string]any)["note"] != "三档" {
		t.Fatalf("history: %v", h)
	}

	setTiers := func(label, model string, tiers int) map[string]any {
		m := map[string]any{}
		for k, val := range cfg {
			m[k] = val
		}
		m["tiers"] = tiers
		m["route"] = map[string]any{"model": model}
		m["reply"] = map[string]any{"s": map[string]any{"model": model}, "m": map[string]any{"model": model}, "l": map[string]any{"model": model}}
		return map[string]any{"label": label, "models": m}
	}
	set := func(label, model string) map[string]any { return setTiers(label, model, 1) }

	// one conversation under three sets, side by side
	var msgsBefore, casesBefore int
	count := func() (int, int) {
		var m, c int
		_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_messages`).Scan(&m)
		_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_cases`).Scan(&c)
		return m, c
	}
	msgsBefore, casesBefore = count()
	run := admin.want(200, "", "POST", "/admin/assistant/debug/one", map[string]any{"kind": "store", "branch_id": bid, "source": "typed",
		"messages": []map[string]string{{"from": "customer", "text": "你们今天营业到几点？"}},
		"configs":  []any{set("现在", "stub"), set("B", "stub-b"), set("C", "stub-c")}, "blind": true})
	rows := list(run, "rows")
	if run["status"] != "done" || run["blind"] != true || len(rows) != 1 {
		t.Fatalf("the comparison: %v", run)
	}
	item := rows[0].(map[string]any)
	res := list(item, "results")
	// the same outcome in other words is no difference
	if len(res) != 3 || item["differs"] != false {
		t.Fatalf("three answers: %v", item)
	}
	for i, r := range res {
		r := r.(map[string]any)
		reply := r["reply"].(string)
		if reply == "" || (i == 1) != strings.HasSuffix(reply, "（b）") || r["tier"] != "m" || len(list(r, "calls")) != 2 {
			t.Fatalf("answer %d: %v", i, r)
		}
		if r["route"].(map[string]any)["intent"] != "store_info" {
			t.Fatalf("understood: %v", r["route"])
		}
	}
	if m, c := count(); m != msgsBefore || c != casesBefore {
		t.Fatalf("nothing reaches a customer: messages %d→%d, inquiries %d→%d", msgsBefore, m, casesBefore, c)
	}
	runID := int64(run["id"].(float64))
	var feature, refKind string
	var branch *int64
	if err := a.DB.QueryRow(ctx, `SELECT feature, ref_kind, branch_id FROM ai_calls WHERE ref_kind='assist_debug_run' AND ref_id=$1 LIMIT 1`, runID).
		Scan(&feature, &refKind, &branch); err != nil {
		t.Fatal(err)
	}
	if feature != "assistant_debug" || branch != nil {
		t.Fatalf("the platform's calls, not the store's: %s %v", feature, branch)
	}

	// rating, the blind pick, and keeping it in the evaluation set
	second := int64(res[1].(map[string]any)["id"].(float64))
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/assistant/debug/results/%d/rating", second), map[string]any{"rating": "good", "note": "简短"})
	admin.want(422, "VALIDATION", "PUT", fmt.Sprintf("/admin/assistant/debug/results/%d/rating", second), map[string]any{"rating": "great"})
	itemID := int64(item["id"].(float64))
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/assistant/debug/items/%d/pick", itemID), map[string]any{"pick": 1})
	admin.want(422, "VALIDATION", "PUT", fmt.Sprintf("/admin/assistant/debug/items/%d/pick", itemID), map[string]any{"pick": 7})
	got := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/runs/%d", runID), nil)
	it := list(got, "rows")[0].(map[string]any)
	if it["pick"].(float64) != 1 || list(it, "results")[1].(map[string]any)["rating"] != "good" {
		t.Fatalf("rated and picked: %v", it)
	}
	ec := admin.want(200, "", "POST", "/admin/assistant/eval-cases", map[string]any{"item": itemID, "result": second, "tags": []string{"营业时间"},
		"expect": map[string]any{"handoff": false, "intent": "store_info"}})
	if ec["source"] != "debug" || !strings.HasSuffix(ec["reference"].(string), "（b）") || ec["kind"] != "store" {
		t.Fatalf("kept as an evaluation case: %v", ec)
	}

	// the seeded set is there, with the one just kept
	cases := list(admin.want(200, "", "GET", "/admin/assistant/eval-cases?kind=store", nil), "cases")
	if len(cases) != 69 { // 58 seeded, 10 of the learning's and the one kept
		t.Fatalf("store cases: %d", len(cases))
	}
	if all := list(admin.want(200, "", "GET", "/admin/assistant/eval-cases", nil), "cases"); len(all) != 76 {
		t.Fatalf("all cases: %d", len(all))
	}
	firstSeed := int64(cases[0].(map[string]any)["id"].(float64))
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/assistant/eval-cases/%d", firstSeed), nil)
	if n := len(list(admin.want(200, "", "GET", "/admin/assistant/eval-cases?kind=store", nil), "cases")); n != 68 {
		t.Fatalf("a seed taken out stays out: %d", n)
	}

	// a whole set, scored by the judge; the judge is no model compared
	sameJudge := set("裁判", "stub-judge")
	admin.want(422, "ASSIST_JUDGE_SAME", "POST", "/admin/assistant/debug/batch", map[string]any{"kind": "store", "branch_id": bid, "all": true,
		"judge": true, "configs": []any{set("现在", "stub"), sameJudge}})
	batch := admin.want(200, "", "POST", "/admin/assistant/debug/batch", map[string]any{"kind": "store", "branch_id": bid, "all": true,
		"judge": true, "configs": []any{set("现在", "stub"), setTiers("三档", "stub-b", 3)}})
	batchID := int64(batch["id"].(float64))
	if batch["status"] != "running" || batch["items"].(float64) != 58 {
		t.Fatalf("the set starts: %v", batch)
	}
	for i := 0; i < 20; i++ {
		if err := a.RunJobs(ctx); err != nil {
			t.Fatal(err)
		}
		if r := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/runs/%d", batchID), nil); r["status"] == "done" {
			break
		}
		if _, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='assist_debug_batch' AND status='pending'`); err != nil {
			t.Fatal(err)
		}
	}
	done := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/runs/%d", batchID), nil)
	totals := list(done, "totals")
	if done["status"] != "done" || done["items_done"].(float64) != 58 || len(totals) != 2 || done["rows_total"].(float64) != 58 {
		t.Fatalf("the set: %v", done["status"])
	}
	t0 := totals[0].(map[string]any)
	if t0["items"].(float64) != 58 || t0["judge_avg"] == nil {
		t.Fatalf("totals: %v", t0)
	}
	// the gate answered "谢谢" without a model, and the handovers were kept
	var gated int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_debug_results WHERE run_id=$1 AND stage='gate'`, batchID).Scan(&gated)
	var handed int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_debug_results WHERE run_id=$1 AND handed='sensitive'`, batchID).Scan(&handed)
	if gated != 2 || handed < 6 {
		t.Fatalf("the code first: gated %d, sensitive %d", gated, handed)
	}
	differs := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/runs/%d?differs=1", batchID), nil)
	if n := differs["rows_total"].(float64); n == 0 || n >= 58 || differs["differs_n"].(float64) != n {
		t.Fatalf("only the ones answered differently: %v", n)
	}
	var sampled int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_debug_items WHERE run_id=$1 AND sampled`, batchID).Scan(&sampled)
	if sampled != 20 {
		t.Fatalf("20 shown blind: %d", sampled)
	}
	blind := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/runs/%d?blind=1", batchID), nil)
	if blind["rows_total"].(float64) != 20 || blind["blind_n"].(float64) != 20 || blind["blind_todo"].(float64) != 20 {
		t.Fatalf("the ones shown blind: %v %v %v", blind["rows_total"], blind["blind_n"], blind["blind_todo"])
	}
	first := list(blind, "rows")[0].(map[string]any)
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/assistant/debug/items/%d/pick", int64(first["id"].(float64))), map[string]any{"pick": -1})
	if again := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/runs/%d?blind=1", batchID), nil); again["blind_todo"].(float64) != 19 {
		t.Fatalf("one picked: %v", again["blind_todo"])
	}
	if rs := list(admin.want(200, "", "GET", "/admin/assistant/debug/runs", nil), "runs"); len(rs) != 2 || int64(rs[0].(map[string]any)["id"].(float64)) != batchID {
		t.Fatalf("the list: %v", rs)
	}

	// the day's budget: a price typed for the stand-in, a small cap
	admin.want(200, "", "PUT", "/admin/ai/model-prices", map[string]any{"prices": map[string]any{"stub": map[string]any{"in": 5000, "out": 5000}}})
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/ai/model-prices", map[string]any{"prices": map[string]any{}})
	})
	admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"ASSISTANT_DEBUG_DAILY_USD": "1"}})
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"ASSISTANT_DEBUG_DAILY_USD": ""}})
	})
	one := map[string]any{"kind": "store", "branch_id": bid, "source": "typed", "messages": []map[string]string{{"from": "customer", "text": "有停车位吗"}},
		"configs": []any{set("现在", "stub"), set("B", "stub-b")}}
	priced := admin.want(200, "", "POST", "/admin/assistant/debug/one", one)
	r0 := list(list(priced, "rows")[0].(map[string]any), "results")[0].(map[string]any)
	if r0["priced"] != true || r0["cost_usd"] == nil || r0["cost_usd"].(float64) < 1 {
		t.Fatalf("priced: %v", r0)
	}
	admin.want(429, "ASSIST_DEBUG_CAP", "POST", "/admin/assistant/debug/one", one)

	// a real conversation comes in masked
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), fmt.Sprintf("b_%d", bid)
	if why := talk(t, cIM, bIM, "我电话 0917 555 1234，单号 GF-77881 还没到", "", "dbg-1"); why != "" {
		t.Fatal(why)
	}
	thread := threadOf(t, bid, custID)
	c := caseOf(t, "store", thread)
	threads := list(admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/threads?kind=store&branch_id=%d", bid), nil), "threads")
	if len(threads) == 0 || int64(threads[0].(map[string]any)["case_id"].(float64)) != c.id {
		t.Fatalf("the latest inquiries: %v", threads)
	}
	msgs := list(admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/cases/%d?reason=other&note=debug", c.id), nil), "messages")
	text := msgs[0].(map[string]any)["text"].(string)
	if strings.Contains(text, "555") || strings.Contains(text, "77881") || !strings.Contains(text, "还没到") {
		t.Fatalf("masked: %q", text)
	}
}
