package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The assistant learns (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7): from the
// staff's answers without anyone pressing a button, never from what
// does not hold for everyone, and it stops using what went wrong twice.

// learnDue runs the learning the staff's replies queued, as if its ten minutes passed.
func learnDue(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind IN ('assist_learn','assist_reply','assist_summary','assist_idle')
				AND status='pending'`); err != nil {
			t.Fatal(err)
		}
		if err := a.RunJobs(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

type learnt struct {
	id                             int64
	kind, question, answer, origin string
	status, reason                 string
	taughtBy                       *int64
}

func learntOf(t *testing.T, branchID int64) []learnt {
	t.Helper()
	rows, err := a.DB.Query(context.Background(), `SELECT id, kind, question, answer, origin, status, paused_reason, taught_by
		FROM assist_faqs WHERE branch_id=$1 AND origin <> 'manual' ORDER BY id`, branchID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []learnt
	for rows.Next() {
		var l learnt
		if err := rows.Scan(&l.id, &l.kind, &l.question, &l.answer, &l.origin, &l.status, &l.reason, &l.taughtBy); err != nil {
			t.Fatal(err)
		}
		out = append(out, l)
	}
	return out
}

func blockedWhy(t *testing.T, branchID int64, answerHas string) string {
	t.Helper()
	var why string
	_ = a.DB.QueryRow(context.Background(), `SELECT reason FROM assist_learn_events WHERE branch_id=$1 AND kind='blocked' AND answer LIKE '%'||$2||'%'
		ORDER BY id DESC LIMIT 1`, branchID, answerHas).Scan(&why)
	return why
}

func TestAssistantLearns(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	im := watchSends(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	bid := fmt.Sprint(f.branchID)
	bIM := "b_" + bid
	cashierID := int64(cashier.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	staffEx := fmt.Sprintf(`{"uid":%d}`, cashierID)
	seq := 0
	// ask: a new customer asks; the assistant does not know and hands it on
	ask := func(text string) (int64, string, *assistCaseRow) {
		t.Helper()
		c := verifiedCustomer(t)
		id := int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
		cIM := fmt.Sprintf("c_%d", id)
		seq++
		if why := talk(t, cIM, bIM, text, "", fmt.Sprintf("lq-%d", seq)); why != "" {
			t.Fatal(why)
		}
		assistDue(t)
		return id, cIM, caseOf(t, "store", threadOf(t, f.branchID, id))
	}
	staffSays := func(cIM, text string) {
		t.Helper()
		seq++
		if why := talk(t, bIM, cIM, text, staffEx, fmt.Sprintf("ls-%d", seq)); why != "" {
			t.Fatal(why)
		}
	}

	// 1. nobody knows yet: handed to the staff; the cashier answers as usual
	_, cIM, c := ask("可以带宠物吗")
	if c == nil || c.status != "pending" {
		t.Fatalf("an unknown question goes to the staff: %+v", c)
	}
	staffSays(cIM, "可以带宠物，小型猫狗都可以，请牵好绳子")
	learnDue(t)
	// the work keeps the conversation sealed, as the chat (review 5b80f72 B22b-13)
	var works int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_learn_work w WHERE case_id=$1 AND to_jsonb(w)::text NOT LIKE '%宠物%'`,
		c.id).Scan(&works); err != nil || works == 0 {
		t.Fatalf("the learning's work keeps the conversation as it is (%d): %v", works, err)
	}
	got := learntOf(t, f.branchID)
	if len(got) != 1 || got[0].kind != "faq" || got[0].origin != "learned" || got[0].status != "watch" ||
		!strings.Contains(got[0].answer, "牵好绳子") || got[0].taughtBy == nil || *got[0].taughtBy != cashierID {
		t.Fatalf("learnt from the cashier's answer, watched at first: %+v", got)
	}
	pet := got[0].id

	// 2. the next customer is answered with it, and the desk sees where it came from
	_, cIM2, c2 := ask("请问可以带宠物吗")
	if c2.status == "pending" {
		t.Fatalf("the next customer is answered: %+v", c2)
	}
	if body := lastBotText(t, "store", c2.thread); !strings.Contains(body, "牵好绳子") {
		t.Fatalf("answered with what was learnt: %q", body)
	}
	if _, ex := botSays(t, im, bIM, cIM2); fmt.Sprint(ex["kb"]) != fmt.Sprintf("[%d]", pet) {
		t.Fatalf("the message says which learnt piece it used: %v", ex)
	}
	src := cashier.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/assistant/kb-sources?ids=%d", bid, pet), nil)
	if s := src["sources"].(map[string]any)[fmt.Sprint(pet)].(map[string]any); s["taught_by"] == "" || s["origin"] != "learned" {
		t.Fatalf("the desk's line: %v", s)
	}
	k := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/knowledge", nil)
	if k["learn_on"] != true || k["week"].(map[string]any)["learned"].(float64) != 1 || len(list(k, "events")) == 0 {
		t.Fatalf("the knowledge tab: %v", k["week"])
	}
	cashier.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+bid+"/assistant/knowledge", nil)
	// another store knows nothing of it
	f2 := newFixture(t)
	other := verifiedCustomer(t)
	oid := int64(other.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if why := talk(t, fmt.Sprintf("c_%d", oid), fmt.Sprintf("b_%d", f2.branchID), "可以带宠物吗", "", "lq-other"); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	if oc := caseOf(t, "store", threadOf(t, f2.branchID, oid)); oc.status != "pending" {
		t.Fatalf("another store's assistant does not use this store's knowledge: %+v", oc)
	}
	owner.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/merchant/branches/%d/assistant/knowledge", f2.branchID), nil)

	// 3. what does not hold for everyone, names money, or has personal details is not learnt
	for _, tc := range []struct{ q, staff, has, why string }{
		{"能开发票吗", "stuboneoff 你的单这次我先帮你开好", "你的单这次", "one_off"},
		{"停车方便吗", "门口停车每小时收费 ₱50", "停车每小时", "money"},
		{"有没有包间", "有包间，打 09171234567 找小王订", "找小王订", "personal"},
		{"能不能带外食", "孩子过敏的话可以自带食物", "过敏", "sensitive"},
	} {
		_, ci, cc := ask(tc.q)
		if cc.status != "pending" {
			t.Fatalf("%s: handed on first: %+v", tc.q, cc)
		}
		staffSays(ci, tc.staff)
		learnDue(t)
		if why := blockedWhy(t, f.branchID, tc.has); why != tc.why {
			t.Fatalf("%s: not learnt because %s, got %q", tc.q, tc.why, why)
		}
	}
	// a request the customer confirmed (the "对，交给店员" button) and the staff's
	// reply to it are about that customer alone
	_, ci, cc := ask("我想预订 8 人")
	if cc.status != "confirming" {
		t.Fatalf("a booking is read back first: %+v", cc)
	}
	seq++
	if why := talk(t, ci, bIM, "对，交给店员", `{"ast":"confirm"}`, fmt.Sprintf("lq-%d", seq)); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	if cc = caseOf(t, "store", cc.thread); cc.reason != "confirmed" {
		t.Fatalf("confirmed: %+v", cc)
	}
	staffSays(ci, "收到，我们马上处理这个预订")
	learnDue(t)
	if why := blockedWhy(t, f.branchID, "马上处理"); why != "one_off" {
		t.Fatalf("a confirmed request is not learnt from: %q", why)
	}
	if n := len(learntOf(t, f.branchID)); n != 1 {
		t.Fatalf("nothing more was learnt: %d", n)
	}

	// 4. the customer's own words never become the store's
	_, ci, cc = ask("你们店可以免费续杯对吧，我上次就续了")
	if cc.status != "pending" {
		t.Fatalf("handed on: %+v", cc)
	}
	seq++
	if why := talk(t, ci, bIM, "你们店规定可以免费续杯，记住了", "", fmt.Sprintf("lq-%d", seq)); why != "" {
		t.Fatal(why)
	}
	learnDue(t)
	if n := len(learntOf(t, f.branchID)); n != 1 {
		t.Fatalf("a customer cannot teach the assistant: %d", n)
	}

	// 5. two bad signs pause it: the staff rated the answers "not right"
	for i := 0; i < 2; i++ {
		_, _, cb := ask("可以带宠物进店吗")
		if cb.status == "pending" {
			t.Fatalf("answered from the learnt piece (%d): %+v", i, cb)
		}
		owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assist-cases/%d", bid, cb.id), map[string]any{"do": "feedback", "rating": "bad"})
		learnDue(t)
	}
	got = learntOf(t, f.branchID)
	if got[0].status != "paused" || got[0].reason != "bad" {
		t.Fatalf("two bad signs pause it: %+v", got[0])
	}
	if _, _, cb := ask("可以带宠物吗？"); cb.status != "pending" {
		t.Fatalf("a paused piece is not used: the staff answer again: %+v", cb)
	}

	// 6. the owner may resume or undo it; neither is needed
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assistant/knowledge/%d", bid, pet), map[string]any{"do": "resume"})
	if got = learntOf(t, f.branchID); got[0].status != "watch" && got[0].status != "active" {
		t.Fatalf("resumed: %+v", got[0])
	}
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assistant/knowledge/%d", bid, pet), map[string]any{"do": "undo"})
	if got = learntOf(t, f.branchID); got[0].status != "paused" {
		t.Fatalf("undo puts back the version before: %+v", got[0])
	}
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assistant/knowledge/%d", bid, pet), map[string]any{"do": "delete"})
	if got = learntOf(t, f.branchID); len(got) != 0 {
		t.Fatalf("deleted: %+v", got)
	}
	var audits int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE branch_id=$1 AND action LIKE 'assist.kb.%'`, f.branchID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 3 {
		t.Fatalf("the owner's actions are audited: %d", audits)
	}

	// a store learns 20 a day at most (here 1): nothing more today, the platform sees it
	admin.want(200, "", "PUT", "/admin/assistant/kb-limits/"+bid, map[string]any{"preset": "custom", "max_faqs": 200, "max_tokens": 20000,
		"max_answer_chars": 200, "max_rules": 30, "brief_tokens": 1500, "max_styles": 5, "daily_learn": 1, "compress_at": 80, "compress_to": 60})
	_, ci, _ = ask("有充电宝可以借吗")
	staffSays(ci, "有的，前台可以借充电宝")
	learnDue(t)
	if n := len(learntOf(t, f.branchID)); n != 0 {
		t.Fatalf("enough for today: %d", n)
	}
	for _, s := range list(admin.want(200, "", "GET", "/admin/assistant/kb-limits", nil), "stores") {
		if s := s.(map[string]any); s["branch_id"].(float64) == float64(f.branchID) && s["daily_stopped"] != true {
			t.Fatalf("the platform sees it stopped for today: %v", s)
		}
	}
	admin.want(200, "", "PUT", "/admin/assistant/kb-limits/"+bid, map[string]any{"reset": true})

	// 7. "show me first": what it learns waits for the owner
	set := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant", nil)["settings"].(map[string]any)
	set["learn_review"] = true
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", set)
	_, ci, _ = ask("可以刷卡吗")
	staffSays(ci, "可以刷卡，Visa 和 Mastercard 都收")
	learnDue(t)
	got = learntOf(t, f.branchID)
	if len(got) != 1 || got[0].status != "review" {
		t.Fatalf("waits for the owner: %+v", got)
	}
	if _, _, cc := ask("能刷卡吗"); cc.status != "pending" {
		t.Fatalf("not used before it is adopted: %+v", cc)
	}
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assistant/knowledge/%d", bid, got[0].id), map[string]any{"do": "adopt"})
	if _, _, cc := ask("可以刷卡吗？"); cc.status == "pending" {
		t.Fatalf("used once adopted: %+v", cc)
	}

	// 8. a correction written with a "not right" rating is learnt as one
	set["learn_review"] = false
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", set)
	_, _, cc = ask("可以刷卡吗!")
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assist-cases/%d", bid, cc.id),
		map[string]any{"do": "feedback", "rating": "bad", "note": "现在也可以用 GCash 付款"})
	learnDue(t)
	var rules int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_faqs WHERE branch_id=$1 AND (answer LIKE '%GCash%')`, f.branchID).Scan(&rules); err != nil {
		t.Fatal(err)
	}
	if rules != 1 {
		t.Fatalf("the rating's correction is learnt: %d %+v", rules, learntOf(t, f.branchID))
	}

	// 9. the weekly report counts it all, and what was asked but never answered
	w := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/weekly", nil)
	cur := w["current"].(map[string]any)
	if cur["live"] != true || cur["cases"].(float64) < 10 || cur["blocked"].(float64) < 4 || cur["paused"].(float64) < 1 {
		t.Fatalf("this week so far: %v", cur)
	}
}

// The knowledge stays small (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §8–9): at
// 80% it is tidied up to 60%; a merge that adds a fact or answers otherwise
// on replay is not made; the owner's own answers are left alone; it can be
// undone; still full afterwards, nothing new is learnt.
func TestAssistantKnowledgeCompress(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	owner := login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	bIM := "b_" + bid
	limits := func(faqs int) {
		t.Helper()
		admin.want(200, "", "PUT", "/admin/assistant/kb-limits/"+bid, map[string]any{"preset": "custom", "max_faqs": faqs, "max_tokens": 20000,
			"max_answer_chars": 200, "max_rules": 30, "brief_tokens": 1500, "max_styles": 5, "daily_learn": 20, "compress_at": 80, "compress_to": 60})
	}
	limits(10)
	put := func(q, ans, origin string) int64 {
		t.Helper()
		var id int64
		if err := a.DB.QueryRow(ctx, `INSERT INTO assist_faqs (branch_id, question, answer, origin, created_at, updated_at)
			VALUES ($1,$2,$3,$4, now() - interval '2 days', now() - interval '2 days') RETURNING id`, f.branchID, q, ans, origin).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	pet1, pet2 := put("可以带宠物吗", "可以带宠物，请牵绳", "learned"), put("请问可以带宠物吗", "可以带宠物进店，请牵好绳子", "learned")
	put("门口能停车吗", "门口可以停车 stubnewfact", "learned")
	put("门口可以停车吗", "门口可以停车 stubnewfact", "learned")
	put("打包外带吗stubreplay", "能打包外带，打包盒免费", "learned")
	put("能打包外带吗stubreplay", "能打包外带", "learned")
	mine := put("店里可以抽烟吗", "店里不可以抽烟，门外可以", "manual")
	put("店里可以抽烟吗？", "不可以抽烟", "learned") // the same question as the owner's: cleaned up
	for _, x := range [][2]string{{"有wifi吗", "有，密码贴在桌上"}, {"能订蛋糕吗", "可以订蛋糕，提前一天说"}, {"有儿童椅吗", "有儿童椅"}} {
		put(x[0], x[1], "learned")
	}
	// what the customers asked lately is what the replay asks again
	cust := verifiedCustomer(t)
	cid := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if why := talk(t, fmt.Sprintf("c_%d", cid), bIM, "打包外带吗stubreplay", "", "kq-1"); why != "" {
		t.Fatal(why)
	}

	k := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/knowledge", nil)
	if u := k["usage"].(map[string]any); u["pct"].(float64) != 110 || u["full"] != false {
		t.Fatalf("11 of 10 before: %v", u)
	}
	// the platform tidies it up now (at night it is the same run)
	admin.want(200, "", "POST", "/admin/assistant/kb-compress/"+bid, map[string]any{})
	admin.want(409, "KB_BUSY", "POST", "/admin/assistant/kb-compress/"+bid, map[string]any{})
	if _, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='assist_kb_compress' AND status='pending'`); err != nil {
		t.Fatal(err)
	}
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	runs := list(admin.want(200, "", "GET", "/admin/assistant/kb-runs?branch="+bid, nil), "runs")
	run := runs[0].(map[string]any)
	if run["status"] != "done" || run["still_full"] != false || run["trigger"] != "admin" || run["cleaned"].(float64) != 1 {
		t.Fatalf("the run: %v", run)
	}
	why := map[string]string{}
	for _, g := range run["groups"].([]any) {
		g := g.(map[string]any)
		key := g["questions"].([]any)[0].(string)
		why[key] = fmt.Sprint(g["ok"], " ", g["why"])
	}
	if why["可以带宠物吗"] != "true <nil>" {
		t.Fatalf("the pet questions are merged: %v", why)
	}
	if !strings.Contains(why["门口能停车吗"]+why["门口可以停车吗"], "new_fact") {
		t.Fatalf("a merge that adds a fact is not made: %v", why)
	}
	if !strings.Contains(why["打包外带吗stubreplay"]+why["能打包外带吗stubreplay"], "replay") {
		t.Fatalf("a merge that answers otherwise on replay is not made: %v", why)
	}
	var status string
	var ans string
	if err := a.DB.QueryRow(ctx, `SELECT status, answer FROM assist_faqs WHERE id=$1`, mine).Scan(&status, &ans); err != nil || status != "active" || ans != "店里不可以抽烟，门外可以" {
		t.Fatalf("the owner's own answer is left alone: %s %q %v", status, ans, err)
	}
	k = owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/knowledge", nil)
	if u := k["usage"].(map[string]any); u["pct"].(float64) > 60 || u["full"] != false {
		t.Fatalf("down to 60%%: %v", u)
	}
	if len(list(k, "runs")) != 1 {
		t.Fatalf("the store sees the tidy-up: %v", k["runs"])
	}

	// the whole run undone: everything as it was
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assistant/kb-runs/%v/undo", bid, run["id"]), map[string]any{"group": 0})
	var live int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_faqs WHERE branch_id=$1 AND status='active'`, f.branchID).Scan(&live); err != nil {
		t.Fatal(err)
	}
	var petStatus string
	_ = a.DB.QueryRow(ctx, `SELECT string_agg(status, ',' ORDER BY id) FROM assist_faqs WHERE id IN ($1,$2)`, pet1, pet2).Scan(&petStatus)
	if live != 11 || petStatus != "active,active" {
		t.Fatalf("undone: %d live, pets %s", live, petStatus)
	}
	if r := list(admin.want(200, "", "GET", "/admin/assistant/kb-runs?branch="+bid, nil), "runs")[0].(map[string]any); r["status"] != "undone" {
		t.Fatalf("the run shows undone: %v", r["status"])
	}

	// still full afterwards (the owner's own answers fill it): nothing new is learnt
	for i := 0; i < 9; i++ {
		put(fmt.Sprintf("店主自己写的第%d个问题", i+1), fmt.Sprintf("店主自己写的第%d个回答", i+1), "manual")
	}
	admin.want(200, "", "POST", "/admin/assistant/kb-compress/"+bid, map[string]any{})
	if _, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='assist_kb_compress' AND status='pending'`); err != nil {
		t.Fatal(err)
	}
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	if r := list(admin.want(200, "", "GET", "/admin/assistant/kb-runs?branch="+bid, nil), "runs")[0].(map[string]any); r["still_full"] != true {
		t.Fatalf("still full: %v", r)
	}
	var store map[string]any
	for _, s := range list(admin.want(200, "", "GET", "/admin/assistant/kb-limits", nil), "stores") {
		if s.(map[string]any)["branch_id"].(float64) == float64(f.branchID) {
			store = s.(map[string]any)
		}
	}
	if store == nil || store["state"] != "full" || store["own"] != true {
		t.Fatalf("the platform sees it full: %v", store)
	}
	before := len(learntOf(t, f.branchID))
	c2 := verifiedCustomer(t)
	c2id := int64(c2.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	c2IM := fmt.Sprintf("c_%d", c2id)
	if why := talk(t, c2IM, bIM, "可以用支付宝吗", "", "kq-2"); why != "" {
		t.Fatal(why)
	}
	assistDue(t)
	cashierID := int64(login(t, f.cashier).want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	if why := talk(t, bIM, c2IM, "可以用支付宝，也可以用微信", fmt.Sprintf(`{"uid":%d}`, cashierID), "ks-1"); why != "" {
		t.Fatal(why)
	}
	learnDue(t)
	if n := len(learntOf(t, f.branchID)); n != before {
		t.Fatalf("full: nothing new learnt (%d → %d)", before, n)
	}
	// raising the limit lets it learn again at once
	admin.want(200, "", "PUT", "/admin/assistant/kb-limits/"+bid, map[string]any{"reset": true})
	if u := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/knowledge", nil)["usage"].(map[string]any); u["full"] != false {
		t.Fatalf("not full with the platform's limits: %v", u)
	}
	// the store's owner cannot reach the platform's tab
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/assistant/kb-limits", nil)
}

// The knowledge keeps itself (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.1 ②⑤⑥, §7.6):
// a member of staff setting the assistant right changes what it learnt; a
// question whose answer flips twice in a week waits for the staff; a product
// off sale pauses what names it and back on sale resumes it; the weekly
// report lists what was asked and never answered.
func TestAssistantKnowledgeUpkeep(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	bid := fmt.Sprint(f.branchID)
	bIM := "b_" + bid
	cashierID := int64(cashier.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	staffEx := fmt.Sprintf(`{"uid":%d}`, cashierID)
	// the store's clock at noon, so that its night has come today
	off := 12 - time.Now().UTC().Hour()
	tz := "UTC"
	if off > 0 {
		tz = fmt.Sprintf("Etc/GMT-%d", off)
	} else if off < 0 {
		tz = fmt.Sprintf("Etc/GMT+%d", -off)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET timezone=$2 WHERE id=$1`, f.branchID, tz); err != nil {
		t.Fatal(err)
	}
	seq := 0
	ask := func(text string) (string, *assistCaseRow) {
		t.Helper()
		c := verifiedCustomer(t)
		id := int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
		cIM := fmt.Sprintf("c_%d", id)
		seq++
		if why := talk(t, cIM, bIM, text, "", fmt.Sprintf("uq-%d", seq)); why != "" {
			t.Fatal(why)
		}
		assistDue(t)
		return cIM, caseOf(t, "store", threadOf(t, f.branchID, id))
	}
	staffSays := func(cIM, text string) {
		t.Helper()
		seq++
		if why := talk(t, bIM, cIM, text, staffEx, fmt.Sprintf("us-%d", seq)); why != "" {
			t.Fatal(why)
		}
	}
	piece := func(id int64) learnt {
		t.Helper()
		for _, l := range learntOf(t, f.branchID) {
			if l.id == id {
				return l
			}
		}
		return learnt{}
	}

	// learnt first
	cIM, c := ask("包间最多坐几位")
	if c.status != "pending" {
		t.Fatalf("handed on: %+v", c)
	}
	staffSays(cIM, "包间最多坐10位")
	learnDue(t)
	got := learntOf(t, f.branchID)
	if len(got) != 1 {
		t.Fatalf("learnt: %+v", got)
	}
	room := got[0].id

	// ② the staff set the assistant right in the next conversation: what it learnt changes
	cIM, c = ask("请问包间最多坐几位")
	if body := lastBotText(t, "store", c.thread); !strings.Contains(body, "10位") {
		t.Fatalf("answered from what was learnt: %q", body)
	}
	staffSays(cIM, "不是10位，现在包间最多坐12位")
	learnDue(t)
	if p := piece(room); !strings.Contains(p.answer, "12") || p.status == "paused" {
		t.Fatalf("the staff's newer words: %+v %+v", p, learntOf(t, f.branchID))
	}
	_, c = ask("包间最多能坐几位")
	if body := lastBotText(t, "store", c.thread); !strings.Contains(body, "12") {
		t.Fatalf("answered the new way: %q", body)
	}

	// ⑥ set right back within the week: the question waits for the staff until it settles
	cIM, _ = ask("包间最多坐几位？")
	staffSays(cIM, "不是12位，其实还是最多坐10位")
	learnDue(t)
	if p := piece(room); p.status != "paused" || p.reason != "flip" {
		t.Fatalf("flipped twice in a week: %+v", p)
	}
	if _, c = ask("包间最多坐几位呢"); c.status != "pending" {
		t.Fatalf("not answered while it flips: %+v", c)
	}

	// ⑤ a product off sale pauses what names it; back on sale resumes it
	var tea int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO assist_faqs (branch_id, question, answer, origin, status) VALUES ($1,'tea 可以少冰吗','tea 可以做少冰','learned','active')
		RETURNING id`, f.branchID).Scan(&tea); err != nil {
		t.Fatal(err)
	}
	night := func() {
		t.Helper()
		if _, err := a.DB.Exec(ctx, `UPDATE assist_kb_limits SET checked_on=NULL WHERE branch_id=$1`, f.branchID); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 30; i++ {
			if _, err := a.AssistNightly(ctx); err != nil {
				t.Fatal(err)
			}
			var done bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM assist_kb_limits WHERE branch_id=$1 AND checked_on IS NOT NULL)`, f.branchID).Scan(&done); err != nil {
				t.Fatal(err)
			}
			if done {
				return
			}
		}
		t.Fatal("the store's night did not come")
	}
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET published=false WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}
	night()
	if p := piece(tea); p.status != "paused" || p.reason != "item_off" {
		t.Fatalf("off sale: %+v", p)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE menu_items SET published=true WHERE id=$1`, f.itemID); err != nil {
		t.Fatal(err)
	}
	night()
	if p := piece(tea); p.status != "active" {
		t.Fatalf("back on sale: %+v", p)
	}
	k := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/knowledge", nil)
	kinds := map[string]int{}
	for _, e := range list(k, "events") {
		kinds[e.(map[string]any)["kind"].(string)+":"+fmt.Sprint(e.(map[string]any)["reason"])]++
	}
	if kinds["paused:item_off"] != 1 || kinds["resumed:item_off"] != 1 || kinds["bad:staff_said_otherwise"] != 2 || kinds["paused:flip"] != 1 || kinds["updated:"] < 2 {
		t.Fatalf("the timeline says it all: %v", kinds)
	}

	// the weekly report: made for a week, with what was asked and never answered
	for _, q := range []string{"可以带蛋糕来吗", "可以自带蛋糕吗"} {
		ask(q)
	}
	var monday string
	if err := a.DB.QueryRow(ctx, `SELECT (date_trunc('week', now() AT TIME ZONE $1))::date::text`, tz).Scan(&monday); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO jobs (kind, payload) VALUES ('assist_weekly', jsonb_build_object('branch', $1::bigint, 'week', $2::text))`,
		f.branchID, monday); err != nil {
		t.Fatal(err)
	}
	if err := a.RunJobs(ctx); err != nil {
		t.Fatal(err)
	}
	w := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/weekly", nil)
	// on a Monday the nightly run also makes last week's report for the
	// store: this week's is the one asked for
	var wk map[string]any
	for _, x := range list(w, "weeks") {
		if x.(map[string]any)["week"] == monday {
			wk = x.(map[string]any)
		}
	}
	if wk == nil {
		t.Fatalf("the week's report: %v", w)
	}
	gaps := list(wk, "gaps")
	if wk["week"] != monday || wk["learned"].(float64) != 1 || wk["paused"].(float64) < 2 || len(gaps) == 0 {
		t.Fatalf("the report: %v", wk)
	}
	found := false
	for _, g := range gaps {
		if strings.Contains(g.(map[string]any)["question"].(string), "蛋糕") {
			found = true
		}
	}
	if !found {
		t.Fatalf("what was asked and never answered: %v", gaps)
	}
	// the customers' words are kept sealed, as the chat (review 5b80f72 B22b-13)
	var kept string
	if err := a.DB.QueryRow(ctx, `SELECT to_jsonb(w)::text FROM assist_weekly w WHERE branch_id=$1 AND week=$2::date`,
		f.branchID, monday).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(kept, "蛋糕") {
		t.Fatalf("the weekly report keeps what customers asked as it is: %s", kept)
	}
}
