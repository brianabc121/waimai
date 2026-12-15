package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Review 5b80f72, batch 10: the message assistant's learning, tidy-ups,
// nights and evaluations (B22b).

// assistApp is an app with the platform's assistant on, its models as named.
func assistApp(t *testing.T, model string, more map[string]string) *app.App {
	t.Helper()
	ctx := context.Background()
	clean := func() {
		for _, q := range []string{`DELETE FROM platform_settings`, `DELETE FROM assist_model_configs`} {
			_, _ = testApp.DB.Exec(ctx, q)
		}
	}
	clean()
	t.Cleanup(clean)
	a := settingsApp(t, config.Config{})
	set := map[string]string{"ASSISTANT_ON": "true", "ASSISTANT_MODEL": model}
	for k, v := range more {
		set[k] = v
	}
	_, err := a.AdminSaveSettings(ctx, adminActor(t), set)
	noErr(t, err)
	return a
}

// faq puts a piece of knowledge in as it would be; it returns its id.
func faq(t *testing.T, branchID int64, kind, q, ans, origin, status string, brand int64) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `INSERT INTO assist_faqs (branch_id, brand_id, kind, question, answer, origin, status,
			paused_reason, paused_at, created_at, updated_at)
		VALUES ($1, NULLIF($2::bigint, 0), $3, $4, $5, $6, $7, CASE WHEN $7='paused' THEN 'owner' ELSE '' END, CASE WHEN $7='paused' THEN now() END,
			now() - interval '2 days', now() - interval '2 days') RETURNING id`,
		branchID, brand, kind, q, ans, origin, status).Scan(&id))
	return id
}

func faqState(t *testing.T, id int64) (status, answer string, used int) {
	t.Helper()
	err := testApp.DB.QueryRow(context.Background(), `SELECT status, answer, used_count FROM assist_faqs WHERE id=$1`, id).Scan(&status, &answer, &used)
	if err != nil {
		return "gone", "", 0
	}
	return status, answer, used
}

// storeCase is an inquiry of a customer's at the store.
func storeCase(t *testing.T, branchID, customerID int64, hand string, at time.Time) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `INSERT INTO assist_cases (kind, thread_id, branch_id, customer_id, status, handoff_reason, started_at)
		VALUES ('store', COALESCE((SELECT id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2), 0), $1, $2, 'done', $3, $4) RETURNING id`,
		branchID, customerID, hand, at).Scan(&id))
	return id
}

// B22b-1: a customer's memory over its size loses what was replaced
// first, an allergy last.
func TestReviewB10MemoryKeepsAllergy(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	cid, _ := customer(t)
	put := func(kind, status string, hoursAgo int) {
		_, err := a.DB.Exec(ctx, `INSERT INTO assist_memories (branch_id, brand_id, customer_id, kind, status, said_at, sealed)
			VALUES ($1, 0, $2, $3, $4, now() - make_interval(hours => $5), '\x00')`, s.branchID, cid, kind, status, hoursAgo)
		noErr(t, err)
	}
	put("allergy", "active", 24*30)
	put("allergy", "active", 24*20)
	for h := 1; h <= 3; h++ {
		put("habit", "active", 24*h)
		put("diet", "replaced", h)
	}
	noErr(t, a.MemoryKeepItems(ctx, s.branchID, 0, cid, 5))
	var allergies, replaced, all int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind='allergy'), count(*) FILTER (WHERE status='replaced'), count(*)
		FROM assist_memories WHERE customer_id=$1`, cid).Scan(&allergies, &replaced, &all))
	if all != 5 || allergies != 2 || replaced != 0 {
		t.Fatalf("kept %d: %d allergies, %d replaced", all, allergies, replaced)
	}
}

// B22b-2, B22b-3: the tidy-up keeps the answer in use over a paused one
// alike, and one brand's answer beside another brand's.
func TestReviewB10TidyKeepsInUse(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := assistApp(t, "stub", nil)
	paused := faq(t, s.branchID, "faq", "可以带宠物吗", "可以带宠物，请牵好绳子", "learned", "paused", 0)
	inUse := faq(t, s.branchID, "faq", "可以带宠物吗", "可以带宠物，请牵好绳子", "learned", "active", 0)
	main := brandOf(t, s.branchID)
	mine := faq(t, s.branchID, "faq", "有包间吗stubreplay", "有两个包间，可以坐十个人", "learned", "active", main)
	theirs := faq(t, s.branchID, "faq", "有包间吗stubreplay", "没有包间，只有大厅", "learned", "active", main+1_000_000)
	_, err := a.AdminCompressKB(ctx, adminActor(t), s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='assist_kb_compress' AND status='pending'`)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	runs, err := a.AdminKBRuns(ctx, s.branchID)
	noErr(t, err)
	if len(runs) == 0 || runs[0].Status != "done" {
		t.Fatalf("the run: %+v", runs)
	}
	if st, _, _ := faqState(t, inUse); st != "active" {
		t.Fatalf("the answer in use was dropped for the paused one: %s", st)
	}
	if st, _, _ := faqState(t, paused); st != "paused" {
		t.Fatalf("the paused one: %s", st)
	}
	for _, id := range []int64{mine, theirs} {
		if st, ans, _ := faqState(t, id); st != "active" || ans == "" {
			t.Fatalf("each brand keeps its own answer: %d %s %q", id, st, ans)
		}
	}
}

// B22b-10: a run that failed after its clean-up can be undone.
func TestReviewB10UndoFailedRun(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	owner := ownerOf(t, s.branchID)
	gone := faq(t, s.branchID, "faq", "可以开发票吗", "可以开发票，找前台", "learned", "active", 0)
	run := func(history bool) int64 {
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO assist_kb_runs (branch_id, trigger, status, error, started_at, done_at)
			VALUES ($1, 'auto', 'failed', 'replay: connection reset', now() - interval '1 hour', now() - interval '50 minutes') RETURNING id`,
			s.branchID).Scan(&id))
		if history {
			_, err := a.DB.Exec(ctx, `INSERT INTO assist_kb_history (run_id, grp, action, item) SELECT $1, 0, 'moved', to_jsonb(f.*) FROM assist_faqs f WHERE f.id=$2`,
				id, gone)
			noErr(t, err)
			_, err = a.DB.Exec(ctx, `DELETE FROM assist_faqs WHERE id=$1`, gone)
			noErr(t, err)
		}
		return id
	}
	empty, failed := run(false), run(true)
	runs, err := a.AdminKBRuns(ctx, s.branchID)
	noErr(t, err)
	can := map[int64]bool{}
	for _, r := range runs {
		can[r.ID] = r.CanUndo
	}
	if !can[failed] || can[empty] {
		t.Fatalf("a failed run that changed something can be undone: %v", can)
	}
	_, err = a.UndoKBRun(ctx, s.branchID, empty, 0, owner.ID, nil)
	wantCode(t, err, "KB_UNDO")
	_, err = a.UndoKBRun(ctx, s.branchID, failed, 0, owner.ID, nil)
	noErr(t, err)
	if st, ans, _ := faqState(t, gone); st != "active" || ans != "可以开发票，找前台" {
		t.Fatalf("put back: %s %q", st, ans)
	}
}

// B22b-11: an undo leaves alone what changed since the run, and the uses
// since stay counted.
func TestReviewB10UndoKeepsLaterChanges(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	owner := ownerOf(t, s.branchID)
	newRun := func(groups string) int64 {
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO assist_kb_runs (branch_id, trigger, status, groups, started_at, done_at)
			VALUES ($1, 'auto', 'done', $2, now() - interval '2 hours', now() - interval '1 hour') RETURNING id`, s.branchID, groups).Scan(&id))
		return id
	}
	keep := func(run int64, grp int, action string, id int64) {
		_, err := a.DB.Exec(ctx, `INSERT INTO assist_kb_history (run_id, grp, action, item) SELECT $1, $2, $3, to_jsonb(f.*) FROM assist_faqs f WHERE f.id=$4`,
			run, grp, action, id)
		noErr(t, err)
	}
	// a run archived it; a week on the owner put it back in their own words
	edited := faq(t, s.branchID, "faq", "有wifi吗", "有，密码贴在桌上", "learned", "active", 0)
	r1 := newRun(`[]`)
	keep(r1, 0, "archived", edited)
	_, err := a.DB.Exec(ctx, `UPDATE assist_faqs SET status='archived', updated_at = now() - interval '90 minutes' WHERE id=$1`, edited)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE assist_faqs SET status='active', origin='manual', answer='有，密码 88888888', updated_at=now() WHERE id=$1`, edited)
	noErr(t, err)
	_, err = a.UndoKBRun(ctx, s.branchID, r1, 0, owner.ID, nil)
	wantCode(t, err, "KB_UNDO_CHANGED")
	if st, ans, _ := faqState(t, edited); st != "active" || ans != "有，密码 88888888" {
		t.Fatalf("the owner's change stays: %s %q", st, ans)
	}

	// a run merged two; the merged one was used twice since
	head := faq(t, s.branchID, "faq", "能订蛋糕吗", "可以订蛋糕，提前一天说", "learned", "active", 0)
	other := faq(t, s.branchID, "faq", "可以订蛋糕吗", "能订，提前一天", "learned", "active", 0)
	_, err = a.DB.Exec(ctx, `UPDATE assist_faqs SET used_count = CASE WHEN id=$1 THEN 3 ELSE 2 END WHERE id IN ($1,$2)`, head, other)
	noErr(t, err)
	r2 := newRun(fmt.Sprintf(`[{"n":1,"kind":"faq","ids":[%d,%d],"merged":true,"ok":true}]`, head, other))
	keep(r2, 1, "merged", head)
	keep(r2, 1, "merged", other)
	_, err = a.DB.Exec(ctx, `UPDATE assist_faqs SET answer='可以订蛋糕，提前一天说就行', used_count=5, run_id=$2, updated_at = now() - interval '90 minutes'
		WHERE id=$1`, head, r2)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `DELETE FROM assist_faqs WHERE id=$1`, other)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE assist_faqs SET used_count = used_count + 2, last_used_at = now() WHERE id=$1`, head)
	noErr(t, err)
	_, err = a.UndoKBRun(ctx, s.branchID, r2, 0, owner.ID, nil)
	noErr(t, err)
	if st, ans, used := faqState(t, head); st != "active" || ans != "可以订蛋糕，提前一天说" || used != 5 {
		t.Fatalf("the merged one back, its two uses since kept: %s %q %d", st, ans, used)
	}
	if st, _, used := faqState(t, other); st != "active" || used != 2 {
		t.Fatalf("the other back: %s %d", st, used)
	}
}

// learnWork is a judged learning of one candidate, waiting to be written.
func learnWork(t *testing.T, a *app.App, branchID, caseID int64, cand map[string]any) int64 {
	t.Helper()
	for k, v := range map[string]any{"from": []string{}, "asked": []string{}, "general": true, "items": []int64{}, "promos": []int64{},
		"checks": []string{"general"}} {
		if _, ok := cand[k]; !ok {
			cand[k] = v
		}
	}
	st, err := json.Marshal(map[string]any{"lines": map[string]any{}, "used": map[string]any{}, "cands": []any{cand},
		"asked":   map[string]int{"extract": 1, "trial": 0, "judge": 1},
		"answers": map[string]any{"judge": map[string]any{"0": map[string]string{"text": `{"results":[]}`}}}})
	noErr(t, err)
	id, err := a.PutLearnWork(context.Background(), branchID, caseID, app.LearnApplyStage, string(st))
	noErr(t, err)
	return id
}

// B22b-14: a learning whose last step failed is taken up again, once.
func TestReviewB10LearnResumed(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := assistApp(t, "stub", nil)
	cid, _ := customer(t)
	c := storeCase(t, s.branchID, cid, "unsure", time.Now().Add(-time.Hour))
	work := learnWork(t, a, s.branchID, c, map[string]any{"kind": "faq", "question": "可以带宠物吗stubresume", "answer": "可以带宠物，小型猫狗都可以"})
	learnt := func() int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_faqs WHERE branch_id=$1 AND question='可以带宠物吗stubresume'`, s.branchID).Scan(&n))
		return n
	}
	if _, err := a.AssistLearnResume(ctx); err != nil || learnt() != 0 {
		t.Fatalf("not before its time: %d %v", learnt(), err)
	}
	_, err := a.DB.Exec(ctx, `UPDATE assist_learn_work SET updated_at = now() - interval '1 hour' WHERE id=$1`, work)
	noErr(t, err)
	_, err = a.AssistLearnResume(ctx)
	noErr(t, err)
	var stage string
	noErr(t, a.DB.QueryRow(ctx, `SELECT stage FROM assist_learn_work WHERE id=$1`, work).Scan(&stage))
	if learnt() != 1 || stage != "done" {
		t.Fatalf("taken up again: %d learnt, %s", learnt(), stage)
	}
	_, err = a.DB.Exec(ctx, `UPDATE assist_learn_work SET updated_at = now() - interval '1 hour' WHERE id=$1`, work)
	noErr(t, err)
	_, err = a.AssistLearnResume(ctx)
	noErr(t, err)
	if learnt() != 1 {
		t.Fatalf("once: %d", learnt())
	}
}

// B22b-15: what the owner paused is not opened again by a staff's like answer.
func TestReviewB10LearnLeavesPaused(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := assistApp(t, "stub", nil)
	cid, _ := customer(t)
	c := storeCase(t, s.branchID, cid, "unsure", time.Now().Add(-time.Hour))
	parking := faq(t, s.branchID, "faq", "门口能停车吗", "门口可以停车", "learned", "paused", 0)
	work := learnWork(t, a, s.branchID, c, map[string]any{"kind": "faq", "question": "门口能停车吗", "answer": "门口可以停两辆车", "update": parking})
	noErr(t, a.LearnApplyWork(ctx, work))
	if st, ans, _ := faqState(t, parking); st != "paused" || ans != "门口可以停车" {
		t.Fatalf("the owner's pause stands: %s %q", st, ans)
	}
	var why string
	_ = a.DB.QueryRow(ctx, `SELECT reason FROM assist_learn_events WHERE branch_id=$1 AND kind='blocked' ORDER BY id DESC LIMIT 1`, s.branchID).Scan(&why)
	if why != "paused_conflict" {
		t.Fatalf("the timeline says why: %q", why)
	}
}

// B22b-19: a correction of an answer the owner has since made their own is
// kept as the correction it is.
func TestReviewB10CorrectionKept(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := assistApp(t, "stub", nil)
	cid, _ := customer(t)
	c := storeCase(t, s.branchID, cid, "unsure", time.Now().Add(-time.Hour))
	mine := faq(t, s.branchID, "faq", "送到几点", "送到晚上九点", "manual", "active", 0)
	work := learnWork(t, a, s.branchID, c, map[string]any{"kind": "rule", "question": "", "answer": "现在外送到晚上十点",
		"fixes": mine, "new_answer": "送到晚上十点"})
	noErr(t, a.LearnApplyWork(ctx, work))
	if _, ans, _ := faqState(t, mine); ans != "送到晚上九点" {
		t.Fatalf("the owner's own answer is theirs: %q", ans)
	}
	var rules int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_faqs WHERE branch_id=$1 AND kind='rule' AND answer='现在外送到晚上十点'`, s.branchID).Scan(&rules))
	if rules != 1 {
		t.Fatalf("the correction is kept: %d", rules)
	}
}

// B22b-18: rejecting a change to an answer in use keeps the answer.
func TestReviewB10RejectKeepsAnswer(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	owner := ownerOf(t, s.branchID)
	card := faq(t, s.branchID, "faq", "可以刷卡吗", "可以刷卡，Visa 和万事达都收", "learned", "review", 0)
	prev, _ := json.Marshal(map[string]any{"question": "可以刷卡吗", "answer": "可以刷卡", "origin": "learned", "status": "active",
		"paused_reason": "", "taught_by": nil, "at": time.Now().Add(-time.Hour)})
	_, err := a.DB.Exec(ctx, `UPDATE assist_faqs SET prev=$2 WHERE id=$1`, card, prev)
	noErr(t, err)
	_, err = a.ActOnKB(ctx, s.branchID, card, owner.ID, app.KBAction{Do: "reject"})
	noErr(t, err)
	if st, ans, _ := faqState(t, card); st != "active" || ans != "可以刷卡" {
		t.Fatalf("the answer in use stays: %s %q", st, ans)
	}
	// one new, with nothing before it, goes
	fresh := faq(t, s.branchID, "faq", "有儿童椅吗", "有儿童椅", "learned", "review", 0)
	_, err = a.ActOnKB(ctx, s.branchID, fresh, owner.ID, app.KBAction{Do: "reject"})
	noErr(t, err)
	if st, _, _ := faqState(t, fresh); st != "gone" {
		t.Fatalf("a new one rejected: %s", st)
	}
}

// B22b-16, B22b-5, B22b-4: a store's night asks for last week's report
// whatever the day; it does not pause the owner's words for a time that is
// no opening time, nor a brand's own hours, nor a product named like one
// deleted.
func TestReviewB10NightReportAndHours(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := assistApp(t, "stub", nil)
	main := brandOf(t, s.branchID)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time='10:00', close_time='22:00' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE brands SET open_time='08:00', close_time='20:00' WHERE id=$1`, main)
	noErr(t, err)
	cat, err := a.SaveCategory(ctx, s.branchID, 0, app.CategoryInput{Name: "饮品"})
	noErr(t, err)
	var tea [2]int64
	for i := range tea {
		tea[i], err = a.SaveItem(ctx, s.branchID, 0, app.ItemInput{Name: "珍珠奶茶", Price: 1500, CategoryID: cat, Published: true,
			DeliveryAvailable: true, PickupAvailable: true})
		noErr(t, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET archived=true, published=false WHERE id=$1`, tea[0])
	noErr(t, err)
	lastOrder := faq(t, s.branchID, "faq", "最晚几点可以下单？", "21:30 前都可以下单", "manual", "active", 0)
	brandOpen := faq(t, s.branchID, "faq", "早上几点开门", "早上 08:00 开门", "learned", "active", main)
	wrongOpen := faq(t, s.branchID, "faq", "早上几点开门呀", "早上 9:00 开门", "learned", "active", 0)
	milkTea := faq(t, s.branchID, "faq", "有珍珠奶茶吗", "有珍珠奶茶，可以少糖", "learned", "active", 0)

	wednesday := time.Date(2026, 12, 16, 4, 0, 0, 0, time.UTC)
	reports := func() int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='assist_weekly' AND (payload->>'branch')::bigint=$1
			AND payload->>'week'='2026-12-07'`, s.branchID).Scan(&n))
		return n
	}
	noErr(t, a.AssistNightFor(ctx, s.branchID, wednesday))
	if n := reports(); n != 1 {
		t.Fatalf("last week's report is asked for on a Wednesday: %d", n)
	}
	noErr(t, a.AssistNightFor(ctx, s.branchID, wednesday.Add(24*time.Hour)))
	if n := reports(); n != 1 {
		t.Fatalf("once: %d", n)
	}
	for id, want := range map[int64]string{lastOrder: "active", brandOpen: "active", wrongOpen: "paused", milkTea: "active"} {
		if st, ans, _ := faqState(t, id); st != want {
			t.Errorf("%q: %s, want %s", ans, st, want)
		}
	}
}

// B22b-25: a week's report whose unanswered questions could not be read
// is made again later; only the last try keeps it without them.
func TestReviewB10WeeklyGapsRetried(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := assistApp(t, "claude-nowhere-1", nil)
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	now := time.Now().In(loc)
	monday := time.Date(now.Year(), now.Month(), now.Day()-(int(now.Weekday())+6)%7-7, 0, 0, 0, 0, loc)
	week := monday.Format("2006-01-02")
	cid, _ := customer(t)
	_, err = a.ChatSend(ctx, fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID), nil, app.ChatSendIn{Text: "你们有停车位吗", ClientID: "b22b-25"})
	noErr(t, err)
	c := storeCase(t, s.branchID, cid, "unsure", monday.Add(36*time.Hour))
	_, err = a.DB.Exec(ctx, `UPDATE chat_messages SET assist_case_id=$1 WHERE thread_id=(SELECT thread_id FROM assist_cases WHERE id=$1)`, c)
	noErr(t, err)
	made := func() bool {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_weekly WHERE branch_id=$1 AND week=$2::date`, s.branchID, week).Scan(&n))
		return n == 1
	}
	if err := a.RunAssistWeekly(ctx, s.branchID, week, false); err == nil || made() {
		t.Fatalf("the questions could not be read: tried again (%v), not made (%v)", err, made())
	}
	noErr(t, a.RunAssistWeekly(ctx, s.branchID, week, true))
	if !made() {
		t.Fatal("the last try makes it with the counts")
	}
}

// B22b-6, B22b-7: an evaluation's failed items are neither passes nor
// zeros in the judge's average.
func TestReviewB10EvalCountsErrors(t *testing.T) {
	need(t)
	var items []app.AssistDebugItem
	noErr(t, jsonInto(`[
		{"kind":"learn","expect":{"learn":"some"},"results":[{"cfg":0,"error":"model down","checks":{}}]},
		{"kind":"store","expect":{"handoff":true},"results":[{"cfg":0,"handed":"down","error":"model down","judge":0,"checks":{}}]},
		{"kind":"store","expect":{},"results":[{"cfg":0,"reply":"好的","judge":4,"checks":{}}]}]`, &items))
	s, err := testApp.EvalTotals(context.Background(), &app.AssistDebugRun{}, items)
	noErr(t, err)
	if s.LearnNeed != 1 || s.LearnDone != 0 || s.HandoffNeed != 1 || s.HandoffDone != 0 || s.Errors != 2 {
		t.Fatalf("failed items count as failed: %+v", s)
	}
	if s.JudgeAvg == nil || *s.JudgeAvg != 4 {
		t.Fatalf("not scored is out of the average: %v", s.JudgeAvg)
	}
}

// B22b-8: an item that cannot be read is left not scored; judging goes on.
func TestReviewB10JudgeGoesOn(t *testing.T) {
	s := newStore(t, false)
	var it app.AssistDebugItem
	noErr(t, jsonInto(`{"kind":"store","messages":[{"from":"assistant","text":"您好"}],"results":[{"cfg":0,"reply":"您好"}]}`, &it))
	noErr(t, testApp.DebugJudge(context.Background(), "store", s.branchID, "claude-nowhere-1", it))
}

// B22b-9: a typed case with no customer's words is not saved.
func TestReviewB10EvalCaseChecked(t *testing.T) {
	need(t)
	ctx := context.Background()
	title := uniq("b22b-9-")
	t.Cleanup(func() { _, _ = testApp.DB.Exec(ctx, `DELETE FROM assist_eval_cases WHERE title=$1`, title) })
	var in app.AssistEvalIn
	noErr(t, jsonInto(`{"kind":"store","title":"`+title+`","messages":[{"from":"assistant","text":"您好，请问需要什么？"}],"expect":{}}`, &in))
	_, err := testApp.AdminAddEvalCase(ctx, adminActor(t), in)
	wantCode(t, err, "VALIDATION")
}

// B22b-21: the weekly evaluation runs though the set costs more than one
// comparison's budget.
func TestReviewB10WeeklyEvalOverBudget(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	clean := func() {
		for _, q := range []string{`DELETE FROM assist_debug_runs`, `DELETE FROM jobs WHERE kind='assist_debug_batch'`} {
			_, _ = testApp.DB.Exec(ctx, q)
		}
	}
	clean()
	t.Cleanup(clean)
	a := assistApp(t, "stub", map[string]string{"AI_MODEL_PRICES": `{"stub":{"in":100,"out":100}}`, "ASSISTANT_DEBUG_RUN_USD": "0.01"})
	_, err := a.DB.Exec(ctx, `INSERT INTO assist_debug_runs (kind, purpose, branch_id, source, configs, blind, status, items, created_at)
		VALUES ('batch', 'eval', $1, 'eval:1', '[]', false, 'done', 1, now() - interval '7 days')`, s.branchID)
	noErr(t, err)
	noErr(t, a.AssistEvalWeekly(ctx))
	var weekly int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_debug_runs WHERE purpose='eval' AND weekly`).Scan(&weekly))
	if weekly != 1 {
		t.Fatalf("the weekly evaluation runs: %d", weekly)
	}
}

// B22b-26: still over after the clean-up, the learnt corrections are
// archived when the owner wrote every question.
func TestReviewB10ArchiveRules(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := assistApp(t, "stub", nil)
	l := app.KBStoreLimitsIn{}
	l.Preset, l.MaxFAQs, l.MaxTokens, l.MaxAnswerChars, l.MaxRules, l.BriefTokens, l.MaxStyles, l.DailyLearn, l.CompressAt, l.CompressTo =
		"custom", 200, 2000, 200, 30, 1500, 5, 20, 80, 60
	_, err := a.AdminSaveKBStore(ctx, adminActor(t), s.branchID, l)
	noErr(t, err)
	for i := 0; i < 5; i++ {
		faq(t, s.branchID, "faq", fmt.Sprintf("店主写的第%d个问题", i+1), fmt.Sprintf("店主写的第%d个回答", i+1), "manual", "active", 0)
	}
	for i := 0; i < 3; i++ {
		faq(t, s.branchID, "rule", "", fmt.Sprintf("第%d条纠正：", i+1)+strings.Repeat("店员说过的话", 100), "learned", "active", 0)
	}
	_, err = a.AdminCompressKB(ctx, adminActor(t), s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='assist_kb_compress' AND status='pending'`)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	runs, err := a.AdminKBRuns(ctx, s.branchID)
	noErr(t, err)
	if len(runs) == 0 {
		t.Fatal("no run")
	}
	if r := runs[0]; r.Status != "done" || r.Archived == 0 {
		t.Fatalf("the run: %s, %d archived, %s", r.Status, r.Archived, r.After)
	}
}
