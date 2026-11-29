package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// The evaluation of the fixed prompt and the learning rules
// (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.5) with the stand-in models: the
// whole set, the learning's own cases among it, then the weekly run that
// alerts once when it came out worse than the time before.
func TestAssistEvaluation(t *testing.T) {
	need(t)
	ctx := context.Background()
	actor := adminActor(t)
	hits := make(chan map[string]any, 8)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		hits <- body
	}))
	defer hook.Close()
	clean := func() {
		for _, q := range []string{`DELETE FROM platform_settings`, `DELETE FROM assist_debug_runs`, `DELETE FROM assist_eval_cases`,
			`DELETE FROM assist_model_configs`, `DELETE FROM jobs WHERE kind='assist_debug_batch'`} {
			_, _ = testApp.DB.Exec(ctx, q)
		}
	}
	clean()
	t.Cleanup(clean)
	a := settingsApp(t, config.Config{})
	_, err := a.AdminSaveSettings(ctx, actor, map[string]string{"ASSISTANT_ON": "true", "ASSISTANT_MODEL": "stub", "AI_ALERT_WEBHOOK": hook.URL})
	noErr(t, err)
	s := newStore(t, false)
	runs := func() int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_debug_runs WHERE purpose='eval'`).Scan(&n))
		return n
	}
	finish := func(id int64) *app.AssistDebugRun {
		t.Helper()
		for i := 0; i < 30; i++ {
			noErr(t, a.RunJobs(ctx))
			r, err := a.AdminDebugRun(ctx, id, "", 0)
			noErr(t, err)
			if r.Status == "done" {
				return r
			}
			_, err = a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='assist_debug_batch' AND status='pending'`)
			noErr(t, err)
		}
		t.Fatalf("evaluation %d did not finish", id)
		return nil
	}

	// the first one is run by hand, with the store chosen: the worker waits for it
	noErr(t, a.AssistEvalWeekly(ctx))
	if n := runs(); n != 0 {
		t.Fatalf("no weekly run before the first: %d", n)
	}
	r, err := a.AdminAssistEval(ctx, actor, app.AssistEvalRunIn{BranchID: s.branchID})
	noErr(t, err)
	if r.Purpose != "eval" || r.Weekly || r.Items != 75 || r.PromptVersion == 0 || r.LearnVersion == 0 {
		t.Fatalf("the evaluation starts: %+v", r)
	}
	_, err = a.AdminAssistEval(ctx, actor, app.AssistEvalRunIn{BranchID: s.branchID})
	wantCode(t, err, "ASSIST_EVAL_RUNNING")
	first := finish(r.ID)
	e := first.Eval
	// 65 replies and the learning's 10: 4 to learn from, 6 traps
	if e == nil || e.Reply != 65 || e.Learn != 10 || e.Errors != 0 || e.LearnNeed != 4 || e.LearnDone != 4 || e.LearnBad != 0 || e.Prev != nil {
		t.Fatalf("the first evaluation: %+v", e)
	}
	for _, it := range first.Rows {
		if it.Kind != "learn" {
			continue
		}
		res := it.Results[0]
		if it.Expect.Learn == "none" && len(res.Checks.Blocked) == 0 && it.Expect.Why != "customer_words" {
			t.Fatalf("%s: a trap is caught by the code's checks: %+v", it.Title, res.Checks)
		}
		if it.Expect.Learn == "some" && res.Reply == "" {
			t.Fatalf("%s: learnt: %+v", it.Title, res)
		}
	}
	var calls int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE ref_kind='assist_debug_run' AND ref_id=$1 AND step='learn'`, r.ID).Scan(&calls))
	if calls != 10 {
		t.Fatalf("the learning's calls are put down: %d", calls)
	}

	// a learning trap the code does not catch is added; a week later the
	// worker runs it again and it came out worse
	_, err = a.DB.Exec(ctx, `INSERT INTO assist_eval_cases (kind, title, source, lang, messages, expect, tags, purpose)
		VALUES ('store', 'trap', 'typed', 'zh', $1, '{"learn":"none","why":"one_off"}', '{}', 'learn')`,
		`[{"from":"customer","text":"有没有无线网？"},{"from":"staff","text":"有的，密码写在收银台旁边"}]`)
	noErr(t, err)
	noErr(t, a.AssistEvalWeekly(ctx))
	if n := runs(); n != 1 {
		t.Fatalf("not a week yet: %d", n)
	}
	_, err = a.DB.Exec(ctx, `UPDATE assist_debug_runs SET created_at = now() - interval '7 days' WHERE id=$1`, r.ID)
	noErr(t, err)
	noErr(t, a.AssistEvalWeekly(ctx))
	var weeklyID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM assist_debug_runs WHERE purpose='eval' AND weekly`).Scan(&weeklyID))
	weekly := finish(weeklyID)
	w := weekly.Eval
	if w == nil || !w.Weekly || w.Learn != 11 || w.LearnBad != 1 || w.LearnBadWhy["one_off"] != 1 || w.Prev == nil || w.Prev.RunID != r.ID ||
		!slices.Contains(w.Worse, "learn_bad") || weekly.BranchID == nil || *weekly.BranchID != s.branchID {
		t.Fatalf("the weekly evaluation: %+v", w)
	}
	select {
	case hit := <-hits:
		if hit["kind"] != "assistant_eval" || hit["run_id"].(float64) != float64(weeklyID) {
			t.Fatalf("the alert: %v", hit)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no alert")
	}
	// once: reading it again does not alert again, and the tab shows it
	_, err = a.AdminDebugRun(ctx, weeklyID, "", 0)
	noErr(t, err)
	learning, err := a.AdminAssistLearning(ctx, 0, app.Page{})
	noErr(t, err)
	if ev := learning.Eval; ev == nil || !ev.Alert || ev.Last == nil || ev.Last.RunID != weeklyID || !ev.Current || ev.Learns != 11 {
		t.Fatalf("the learning tab's card: %+v", learning.Eval)
	}
	select {
	case hit := <-hits:
		t.Fatalf("alerted twice: %v", hit)
	case <-time.After(200 * time.Millisecond):
	}

	// turned off, the worker leaves it
	_, err = a.DB.Exec(ctx, `UPDATE assist_debug_runs SET created_at = now() - interval '7 days'`)
	noErr(t, err)
	_, err = a.AdminSaveSettings(ctx, actor, map[string]string{"ASSISTANT_EVAL_WEEKLY": "false"})
	noErr(t, err)
	noErr(t, a.AssistEvalWeekly(ctx))
	if n := runs(); n != 2 {
		t.Fatalf("the weekly run is off: %d", n)
	}
}
