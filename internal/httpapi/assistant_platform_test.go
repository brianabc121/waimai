package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The platform's side of the assistant's learning
// (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.5, §10): the "learning" tab with
// every store's week and log, the store that stopped learning for the day,
// the platform's default for mentioning offers, the hard cases taken from
// the stores without who or where, and a new set of models tried on one
// store first (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.3).

func TestAssistantPlatform(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	clean := func() {
		for _, q := range []string{`DELETE FROM assist_hard_cases`, `DELETE FROM assist_model_trials`, `DELETE FROM assist_model_configs`,
			`DELETE FROM assist_debug_runs`, `DELETE FROM assist_eval_cases`, `DELETE FROM assist_hard_gone`} {
			if _, err := a.DB.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	clean()
	t.Cleanup(clean)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	bid := fmt.Sprint(f.branchID)
	bIM := "b_" + bid
	cashierID := int64(cashier.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	staffEx := fmt.Sprintf(`{"uid":%d}`, cashierID)
	// names long enough to be told apart from other words, and a kind of store
	branchName := "河马小馆" + bid
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET name=$2, business_type='tea' WHERE id=$1`, f.branchID, branchName); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE merchants SET name=$2 WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, f.branchID, "河马商户"+bid); err != nil {
		t.Fatal(err)
	}
	var cashierName string
	if err := a.DB.QueryRow(ctx, `SELECT display_name FROM users WHERE id=$1`, cashierID).Scan(&cashierName); err != nil {
		t.Fatal(err)
	}
	seq := 0
	ask := func(branchID int64, text string) (string, *assistCaseRow) {
		t.Helper()
		c := verifiedCustomer(t)
		id := int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
		cIM := fmt.Sprintf("c_%d", id)
		seq++
		if why := talk(t, cIM, fmt.Sprintf("b_%d", branchID), text, "", fmt.Sprintf("pq-%d", seq)); why != "" {
			t.Fatal(why)
		}
		assistDue(t)
		return cIM, caseOf(t, "store", threadOf(t, branchID, id))
	}
	staffSays := func(cIM, text string) {
		t.Helper()
		seq++
		if why := talk(t, bIM, cIM, text, staffEx, fmt.Sprintf("ps-%d", seq)); why != "" {
			t.Fatal(why)
		}
	}
	storeRow := func(v map[string]any) map[string]any {
		for _, s := range list(v, "stores") {
			if s := s.(map[string]any); s["branch_id"].(float64) == float64(f.branchID) {
				return s
			}
		}
		t.Fatalf("the store is not on the tab: %v", v["stores"])
		return nil
	}

	// 1. the store learns one answer and refuses two
	ci, _ := ask(f.branchID, "可以带宠物吗")
	staffSays(ci, "可以带宠物，小型猫狗都可以，请牵好绳子")
	room := "有没有包间（" + bid + "）" // this store's, of all the stores the test database has
	ci, _ = ask(f.branchID, room)
	staffSays(ci, "有包间，打 09171234567 找"+cashierName+"订，就在"+branchName+"二楼")
	ci, _ = ask(f.branchID, "能开发票吗")
	staffSays(ci, "stuboneoff 你的单这次我先帮你开好")
	learnDue(t)
	if got := learntOf(t, f.branchID); len(got) != 1 {
		t.Fatalf("learnt one: %+v", got)
	}

	// the tab: every store's week, by reason, and the latest, without phone numbers
	v := admin.want(200, "", "GET", "/admin/assistant/learning?branch_id="+bid, nil)
	k := v["kpi"].(map[string]any)
	why := k["blocked_why"].(map[string]any)
	if k["learned"].(float64) < 1 || k["blocked"].(float64) < 2 || why["personal"].(float64) < 1 || why["one_off"].(float64) < 1 || k["cases"].(float64) < 3 {
		t.Fatalf("the week's totals: %v", k)
	}
	if s := storeRow(v); s["learned"].(float64) != 1 || s["blocked"].(float64) != 2 || s["cases"].(float64) != 3 || s["state"] != "ok" {
		t.Fatalf("the store's week: %v", s)
	}
	sw := v["switches"].(map[string]any)
	if sw["learn"] != true || sw["memory"] != true || sw["promote"] != true || sw["eval_weekly"] != true || sw["daily_learn"].(float64) != 20 {
		t.Fatalf("the switches: %v", sw)
	}
	if ev := v["eval"].(map[string]any); ev["cases"].(float64) != 75 || ev["learns"].(float64) != 10 || ev["last"] != nil {
		t.Fatalf("the evaluation card: %v", ev)
	}
	b, _ := json.Marshal(v["recent"])
	if !strings.Contains(string(b), "牵好绳子") || strings.Contains(string(b), "09171234567") {
		t.Fatalf("the latest, masked: %s", b)
	}
	one := admin.want(200, "", "GET", "/admin/assistant/learning/stores/"+bid, nil)
	if one["state"] != "ok" || len(list(one, "events")) < 3 || one["week"].(map[string]any)["learned"].(float64) != 1 || one["usage"] == nil {
		t.Fatalf("one store: %v", one)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/assistant/learning/stores/999999999", nil)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/assistant/learning", nil) // a merchant token is no admin's

	// 2. learnt its day's share: the tab says so, the owner's log does not
	admin.want(200, "", "PUT", "/admin/assistant/kb-limits/"+bid, map[string]any{"preset": "custom", "max_faqs": 200, "max_tokens": 20000,
		"max_answer_chars": 200, "max_rules": 30, "brief_tokens": 1500, "max_styles": 5, "daily_learn": 1, "compress_at": 80, "compress_to": 60})
	ci, _ = ask(f.branchID, "有充电宝可以借吗")
	staffSays(ci, "有的，前台可以借充电宝")
	learnDue(t)
	ci, _ = ask(f.branchID, "有儿童座椅吗")
	staffSays(ci, "有的，跟店员说一声就拿给你")
	learnDue(t)
	var stops int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_learn_events WHERE branch_id=$1 AND kind='stopped' AND reason='daily_max'`, f.branchID).Scan(&stops)
	if stops != 1 {
		t.Fatalf("stopped for the day, put down once: %d", stops)
	}
	v = admin.want(200, "", "GET", "/admin/assistant/learning?branch_id="+bid, nil)
	if s := storeRow(v); s["state"] != "daily_max" || v["stores_total"].(float64) != 1 {
		t.Fatalf("the platform sees it stopped: %v", s)
	}
	for _, e := range list(owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/knowledge", nil), "events") {
		if e.(map[string]any)["kind"] == "stopped" {
			t.Fatalf("the owner's log has no platform lines: %v", e)
		}
	}
	admin.want(200, "", "PUT", "/admin/assistant/kb-limits/"+bid, map[string]any{"reset": true})

	// 3. the platform's default for mentioning offers reaches the stores that never chose
	set := func() map[string]any {
		return owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant", nil)
	}
	if s := set()["settings"].(map[string]any); s["promote"] != true || s["promote_default"] != true {
		t.Fatalf("on by default: %v", s)
	}
	// saving settings rebuilds the services; the shared test App gets its own back
	platform := func(v string) {
		sms, push, router, mapsOff, tr := a.SMS, a.Push, a.Router, a.MapsOff, a.Translator
		admin.want(200, "", "PUT", "/admin/assistant", map[string]any{"settings": map[string]string{"ASSISTANT_PROMOTE_DEFAULT": v}})
		a.SMS, a.Push, a.Router, a.MapsOff, a.Translator = sms, push, router, mapsOff, tr
	}
	platform("false")
	t.Cleanup(func() { platform("") })
	got := set()
	if s := got["settings"].(map[string]any); s["promote"] != false || s["promote_default"] != true || got["platform"].(map[string]any)["promote"] != false {
		t.Fatalf("the platform turned it off: %v", got)
	}
	s := got["settings"].(map[string]any)
	s["promote"] = true
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", s)
	if s := set()["settings"].(map[string]any); s["promote"] != true || s["promote_default"] != false {
		t.Fatalf("the owner's own choice stays: %v", s)
	}
	platform("true")
	if s := set()["settings"].(map[string]any); s["promote"] != true || s["promote_default"] != false {
		t.Fatalf("once chosen, the platform's default no longer moves it: %v", s)
	}

	// 4. the hard cases: the refusals, as the kind of store, names and numbers masked, once each
	added := 0
	for i := 0; i < 10; i++ {
		n := admin.want(200, "", "POST", "/admin/assistant/hard-cases/collect", nil)["added"].(float64)
		if n == 0 {
			break
		}
		added += int(n)
	}
	if again := admin.want(200, "", "POST", "/admin/assistant/hard-cases/collect", nil)["added"].(float64); again != 0 || added == 0 {
		t.Fatalf("each once: %d then %v", added, again)
	}
	// the test database has other stores' too: page through
	var hard map[string]any
	for page := 1; hard == nil && page <= 20; page++ {
		hc := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/hard-cases?filter=learn&page=%d&page_size=100", page), nil)
		for _, h := range list(hc, "cases") {
			h := h.(map[string]any)
			if b, _ := json.Marshal(h["messages"]); strings.Contains(string(b), room) {
				hard = h
			}
		}
		if len(list(hc, "cases")) < 100 {
			break
		}
	}
	if hard == nil {
		t.Fatalf("the refusal is a hard case")
	}
	b, _ = json.Marshal(hard)
	if hard["store_type"] != "tea" || hard["source"] != "blocked" || hard["reason"] != "personal" || hard["purpose"] != "learn" ||
		hard["expect"].(map[string]any)["learn"] != "none" || strings.Contains(string(b), "09171234567") || strings.Contains(string(b), cashierName) ||
		strings.Contains(string(b), branchName) || strings.Contains(string(b), "河马商户") || !strings.Contains(string(b), "[phone]") {
		t.Fatalf("a hard case, masked: %s", b)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/assistant/hard-cases?filter=odd", nil)
	roomID := int64(hard["id"].(float64))
	in := admin.want(200, "", "POST", fmt.Sprintf("/admin/assistant/hard-cases/%d/eval", roomID), nil)
	if in["eval_case"] == nil || in["added_by"] == "" {
		t.Fatalf("added to the set: %v", in)
	}
	if again := admin.want(200, "", "POST", fmt.Sprintf("/admin/assistant/hard-cases/%d/eval", roomID), nil); again["eval_case"].(float64) != in["eval_case"].(float64) {
		t.Fatalf("added once: %v", again)
	}
	var hardInSet int
	_ = a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_eval_cases WHERE source='hard' AND purpose='learn'`).Scan(&hardInSet)
	if hardInSet != 1 {
		t.Fatalf("one hard case in the set: %d", hardInSet)
	}
	if v := admin.want(200, "", "GET", "/admin/assistant/learning", nil); v["eval"].(map[string]any)["hard"].(float64) != 1 {
		t.Fatalf("the card counts it: %v", v["eval"])
	}
	for i := 0; i < 20; i++ {
		news := list(admin.want(200, "", "GET", "/admin/assistant/hard-cases?filter=new&page_size=100", nil), "cases")
		if len(news) == 0 {
			break
		}
		for _, h := range news {
			admin.want(200, "", "DELETE", fmt.Sprintf("/admin/assistant/hard-cases/%d", int64(h.(map[string]any)["id"].(float64))), nil)
		}
	}
	if n := admin.want(200, "", "GET", "/admin/assistant/hard-cases", nil)["total"].(float64); n != 1 {
		t.Fatalf("the one in the set stays: %v", n)
	}
	admin.want(404, "NOT_FOUND", "DELETE", "/admin/assistant/hard-cases/999999999", nil)
	// what was deleted is not taken again while its inquiry is still in the
	// two days looked at (review 5b80f72 B22b-22)
	if back := admin.want(200, "", "POST", "/admin/assistant/hard-cases/collect", nil)["added"].(float64); back != 0 {
		t.Fatalf("the deleted hard cases came back: %v", back)
	}

	// 5. an evaluation by hand: the set with the hard case, under the models in use
	run := admin.want(200, "", "POST", "/admin/assistant/eval", map[string]any{"branch_id": f.branchID})
	if run["purpose"] != "eval" || run["items"].(float64) != 76 {
		t.Fatalf("the evaluation: %v", run)
	}
	admin.want(409, "ASSIST_EVAL_RUNNING", "POST", "/admin/assistant/eval", map[string]any{"branch_id": f.branchID})
	runID := int64(run["id"].(float64))
	for i := 0; i < 30; i++ {
		if err := a.RunJobs(ctx); err != nil {
			t.Fatal(err)
		}
		if r := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/runs/%d", runID), nil); r["status"] == "done" {
			break
		}
		if _, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='assist_debug_batch' AND status='pending'`); err != nil {
			t.Fatal(err)
		}
	}
	done := admin.want(200, "", "GET", fmt.Sprintf("/admin/assistant/debug/runs/%d", runID), nil)
	e, _ := done["eval"].(map[string]any)
	if done["status"] != "done" || e == nil || e["hard"].(float64) != 1 || e["learn"].(float64) != 11 || e["learn_bad"].(float64) != 0 ||
		e["learn_done"].(float64) != 4 {
		t.Fatalf("the evaluation's totals: %v", e)
	}
	if ev := admin.want(200, "", "GET", "/admin/assistant/learning", nil)["eval"].(map[string]any); ev["last"] == nil || ev["current"] != true {
		t.Fatalf("the card shows the last one: %v", ev)
	}

	// 6. a new set of models on this store first; another store keeps the set in use
	models := admin.want(200, "", "GET", "/admin/assistant/models", nil)
	cfg := models["config"].(map[string]any)
	try := map[string]any{}
	for key, val := range cfg {
		try[key] = val
	}
	try["route"] = map[string]any{"model": "stub-x"}
	try["reply"] = map[string]any{"s": map[string]any{"model": "stub-x"}, "m": map[string]any{"model": "stub-x"}, "l": map[string]any{"model": "stub-x"}}
	if c := admin.want(200, "", "POST", "/admin/assistant/models/compared", map[string]any{"models": try}); c["run"] != nil {
		t.Fatalf("never compared: %v", c)
	}
	if tr := admin.want(200, "", "GET", "/admin/assistant/models/trial", nil); tr["trial"] != nil {
		t.Fatalf("no trial yet: %v", tr)
	}
	admin.want(422, "VALIDATION", "POST", "/admin/assistant/models/trial", map[string]any{"config": try, "branch_ids": []int64{}})
	admin.want(404, "NOT_FOUND", "POST", "/admin/assistant/models/trial", map[string]any{"config": try, "branch_ids": []int64{999999999}})
	tr := admin.want(200, "", "POST", "/admin/assistant/models/trial", map[string]any{"config": try, "note": "试 x", "branch_ids": []int64{f.branchID}})["trial"].(map[string]any)
	if tr["status"] != "running" || len(list(tr, "stores")) != 1 || tr["note"] != "试 x" {
		t.Fatalf("the trial: %v", tr)
	}
	trialID := int64(tr["id"].(float64))
	admin.want(409, "ASSIST_TRIAL_RUNNING", "POST", "/admin/assistant/models/trial", map[string]any{"config": try, "branch_ids": []int64{f.branchID}})
	_, c := ask(f.branchID, "你们今天营业到几点？")
	if body := lastBotText(t, "store", c.thread); !strings.HasSuffix(body, "（x）") {
		t.Fatalf("the store on trial answers with the new set: %q", body)
	}
	f2 := newFixture(t)
	_, c2 := ask(f2.branchID, "你们今天营业到几点？")
	if body := lastBotText(t, "store", c2.thread); body == "" || strings.HasSuffix(body, "（x）") {
		t.Fatalf("another store keeps the set in use: %q", body)
	}
	tr = admin.want(200, "", "GET", "/admin/assistant/models/trial", nil)["trial"].(map[string]any)
	sides := list(tr, "sides")
	if len(sides) != 2 || sides[0].(map[string]any)["side"] != "trial" || sides[0].(map[string]any)["cases"].(float64) != 1 ||
		sides[0].(map[string]any)["stores"].(float64) != 1 || sides[1].(map[string]any)["cases"].(float64) < 1 {
		t.Fatalf("the two sides: %v", sides)
	}
	// adopted: the newest version, for everyone
	tr = admin.want(200, "", "POST", fmt.Sprintf("/admin/assistant/models/trial/%d/adopt", trialID), nil)["trial"].(map[string]any)
	if tr["status"] != "adopted" || tr["adopted_version"] == nil {
		t.Fatalf("adopted: %v", tr)
	}
	admin.want(409, "ASSIST_TRIAL_ENDED", "POST", fmt.Sprintf("/admin/assistant/models/trial/%d/stop", trialID), nil)
	now := admin.want(200, "", "GET", "/admin/assistant/models", nil)
	if now["version"].(float64) != tr["adopted_version"].(float64) || now["config"].(map[string]any)["route"].(map[string]any)["model"] != "stub-x" {
		t.Fatalf("in use everywhere: %v", now["config"])
	}
	if h := list(admin.want(200, "", "GET", "/admin/assistant/models/history", nil), "versions"); h[0].(map[string]any)["note"] != fmt.Sprintf("trial #%d", trialID) {
		t.Fatalf("the history says where it came from: %v", h[0])
	}
	_, c2 = ask(f2.branchID, "你们几点关门")
	if body := lastBotText(t, "store", c2.thread); !strings.HasSuffix(body, "（x）") {
		t.Fatalf("every store answers with it now: %q", body)
	}
	// stopped: the stores go back
	tr = admin.want(200, "", "POST", "/admin/assistant/models/trial", map[string]any{"config": cfg, "branch_ids": []int64{f.branchID}})["trial"].(map[string]any)
	tr = admin.want(200, "", "POST", fmt.Sprintf("/admin/assistant/models/trial/%d/stop", int64(tr["id"].(float64))), nil)["trial"].(map[string]any)
	if tr["status"] != "stopped" || tr["adopted_version"] != nil {
		t.Fatalf("stopped: %v", tr)
	}
	if again := admin.want(200, "", "GET", "/admin/assistant/models", nil); again["version"].(float64) != now["version"].(float64) {
		t.Fatalf("a stopped trial saves nothing: %v", again["version"])
	}

	// a set the debug page compared is named with its result before saving
	cfgs, _ := json.Marshal([]map[string]any{{"label": "现在", "models": cfg}, {"label": "全 x", "models": now["config"]}})
	if _, err := a.DB.Exec(ctx, `INSERT INTO assist_debug_runs (kind, source, configs, status, items, items_done, finished_at)
		VALUES ('batch', 'eval', $1, 'done', 0, 0, now())`, cfgs); err != nil {
		t.Fatal(err)
	}
	cmp := admin.want(200, "", "POST", "/admin/assistant/models/compared", map[string]any{"models": now["config"]})
	if r, _ := cmp["run"].(map[string]any); r == nil || r["label"] != "全 x" || r["base_label"] != "现在" || cmp["compared"].(map[string]any)["route"] == nil {
		t.Fatalf("compared before: %v", cmp)
	}
}
