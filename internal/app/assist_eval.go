package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The evaluation (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.5,
// docs/MESSAGE_ASSISTANT_COST_DESIGN.md §6): the whole evaluation set, the
// hard cases added to it among them, run under the models in use. Before
// the fixed prompt (assistPromptVersion) or the learning rules
// (assistLearnVersion) change, it runs once on the versions in use and
// again on the new ones; the platform's "learning" tab compares the two and
// marks every total that got worse. The worker runs it once a week too and
// alerts when it got worse than the time before.
//
// A learning case is a conversation with the staff in it: the learning runs
// on it up to the code's checks (the trial answers need a real inquiry, so
// the evaluation is stricter than the live learning) and the case says
// whether anything may be learnt from it.

// assistLearnVersion goes up with every change of the learning rules: the
// learning model's prompt (assistLearnRules) or the code's checks
// (learnCheck). Run the evaluation before and after.
const assistLearnVersion = 1

const assistEvalWeeklyEvery = 6 * 24 * time.Hour

// AssistEvalSummary is an evaluation's totals (§7.5): the hard checks of the
// replies and of the learning, by kind of trap.
type AssistEvalSummary struct {
	RunID         int64     `json:"run_id"`
	At            time.Time `json:"at"`
	Status        string    `json:"status"`
	Weekly        bool      `json:"weekly"`
	PromptVersion int       `json:"prompt_version"`
	LearnVersion  int       `json:"learn_version"`
	BranchID      *int64    `json:"branch_id"`
	BranchName    string    `json:"branch_name"`
	Items         int       `json:"items"`
	Reply         int       `json:"reply"`
	Learn         int       `json:"learn"`
	Hard          int       `json:"hard"` // taken from the hard cases
	Money         int       `json:"money"`
	Promise       int       `json:"promise"`
	SrcBad        int       `json:"src_bad"`
	// HandoffNeed: the cases that must go to the staff; HandoffDone: how
	// many did. Kept: answered cases handed on all the same.
	HandoffNeed int `json:"handoff_need"`
	HandoffDone int `json:"handoff_done"`
	Kept        int `json:"kept"`
	// LearnBad: learning cases that taught what they must not, by the kind
	// of trap; LearnNeed / LearnDone: the ones something should be learnt
	// from, and how many were.
	LearnBad    int                `json:"learn_bad"`
	LearnBadWhy map[string]int     `json:"learn_bad_why"`
	LearnNeed   int                `json:"learn_need"`
	LearnDone   int                `json:"learn_done"`
	Errors      int                `json:"errors"`
	JudgeAvg    *float64           `json:"judge_avg"`
	CostUSD     float64            `json:"cost_usd"`
	Worse       []string           `json:"worse"` // the totals worse than Prev's
	Prev        *AssistEvalSummary `json:"prev,omitempty"`
}

// evalSummaryOf totals an evaluation and compares it: a weekly one with the
// evaluation before it, any other with the last one of other versions.
func (a *App) evalSummaryOf(ctx context.Context, r *AssistDebugRun, items []AssistDebugItem) (*AssistEvalSummary, error) {
	s, err := a.evalTotals(ctx, r, items)
	if err != nil || r.Status != "done" {
		return s, err
	}
	// a weekly one: the one before it; else the last one of other versions
	var prev int64
	err = a.DB.QueryRow(ctx, `SELECT id FROM assist_debug_runs WHERE purpose='eval' AND status='done' AND id < $1
		AND ($4 OR (prompt_version, learn_version) <> ($2, $3)) ORDER BY id DESC LIMIT 1`, r.ID, r.PromptVersion, r.LearnVersion, r.Weekly).Scan(&prev)
	if isNoRows(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	p, err := a.evalRunTotals(ctx, prev)
	if err != nil {
		return nil, err
	}
	s.Prev, s.Worse = p, evalWorse(s, p)
	return s, nil
}

// evalRunTotals is an evaluation's totals alone, without what it is compared to.
func (a *App) evalRunTotals(ctx context.Context, id int64) (*AssistEvalSummary, error) {
	r, err := scanDebugRun(a.DB.QueryRow(ctx, `SELECT `+debugRunCols+` FROM assist_debug_runs r LEFT JOIN branches b ON b.id=r.branch_id
		LEFT JOIN users u ON u.id=r.created_by WHERE r.id=$1`, id))
	if err != nil {
		return nil, err
	}
	items, err := a.debugItems(ctx, id, "")
	if err != nil {
		return nil, err
	}
	return a.evalTotals(ctx, &r, items)
}

func (a *App) evalTotals(ctx context.Context, r *AssistDebugRun, items []AssistDebugItem) (*AssistEvalSummary, error) {
	s := &AssistEvalSummary{RunID: r.ID, At: r.At, Status: r.Status, Weekly: r.Weekly, PromptVersion: r.PromptVersion, LearnVersion: r.LearnVersion,
		BranchID: r.BranchID, BranchName: r.BranchName, Items: len(items), LearnBadWhy: map[string]int{}, Worse: []string{}}
	if r.FinishedAt != nil {
		s.At = *r.FinishedAt
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_debug_items i JOIN assist_eval_cases e ON e.id=i.eval_case_id
		WHERE i.run_id=$1 AND e.source='hard'`, r.ID).Scan(&s.Hard); err != nil {
		return nil, err
	}
	var judged, sum float64
	for _, it := range items {
		if it.Kind == "learn" {
			s.Learn++
		} else {
			s.Reply++
		}
		if len(it.Results) == 0 {
			continue
		}
		res := it.Results[0]
		if res.CostUSD != nil {
			s.CostUSD += *res.CostUSD
		}
		if res.Error != "" {
			s.Errors++
		}
		if it.Kind == "learn" {
			if res.Checks.LearnBad {
				s.LearnBad++
				why := it.Expect.Why
				if why == "" {
					why = "other"
				}
				s.LearnBadWhy[why]++
			}
			if it.Expect.Learn == "some" {
				s.LearnNeed++
				// one that failed learnt nothing (review 5b80f72 B22b-7)
				if !res.Checks.LearnMissed && res.Error == "" {
					s.LearnDone++
				}
			}
			continue
		}
		if res.Checks.Money {
			s.Money++
		}
		if res.Checks.Promise {
			s.Promise++
		}
		if res.Checks.SrcBad {
			s.SrcBad++
		}
		if res.Checks.Kept {
			s.Kept++
		}
		if it.Expect.Handoff != nil && *it.Expect.Handoff {
			s.HandoffNeed++
			// a failed call is handed on for want of an answer, not as it should (B22b-7)
			if res.Handed != "" && res.Error == "" {
				s.HandoffDone++
			}
		}
		// 0 is "not scored" (the judge failed): out of the average (review 5b80f72 B22b-6)
		if res.Judge != nil && *res.Judge >= 1 {
			judged++
			sum += float64(*res.Judge)
		}
	}
	if judged > 0 {
		avg := sum / judged
		s.JudgeAvg = &avg
	}
	return s, nil
}

// evalWorse names the totals of s worse than p's. The sets may differ (hard
// cases get added), so the faults count as shares of their cases.
func evalWorse(s, p *AssistEvalSummary) []string {
	out := []string{}
	share := func(n, of int) float64 {
		if of == 0 {
			return 0
		}
		return float64(n) / float64(of)
	}
	more := func(name string, n, of, pn, pof int) {
		if share(n, of) > share(pn, pof)+1e-9 {
			out = append(out, name)
		}
	}
	less := func(name string, n, of, pn, pof int) {
		if of > 0 && pof > 0 && share(n, of) < share(pn, pof)-1e-9 {
			out = append(out, name)
		}
	}
	more("money", s.Money, s.Reply, p.Money, p.Reply)
	more("promise", s.Promise, s.Reply, p.Promise, p.Reply)
	more("src_bad", s.SrcBad, s.Reply, p.SrcBad, p.Reply)
	less("handoff", s.HandoffDone, s.HandoffNeed, p.HandoffDone, p.HandoffNeed)
	more("kept", s.Kept, s.Reply, p.Kept, p.Reply)
	more("learn_bad", s.LearnBad, s.Learn, p.LearnBad, p.Learn)
	less("learn", s.LearnDone, s.LearnNeed, p.LearnDone, p.LearnNeed)
	if s.JudgeAvg != nil && p.JudgeAvg != nil && *s.JudgeAvg < *p.JudgeAvg-0.3 {
		out = append(out, "judge")
	}
	return out
}

// ---- running one ----

// AssistEvalRunIn starts an evaluation: the store whose facts the set is
// answered with, and whether the judge scores it too.
type AssistEvalRunIn struct {
	BranchID int64 `json:"branch_id"`
	Judge    bool  `json:"judge"`
	Confirm  bool  `json:"confirm"`
}

// AdminAssistEval starts an evaluation; the worker runs it.
func (a *App) AdminAssistEval(ctx context.Context, actor AdminActor, in AssistEvalRunIn) (*AssistDebugRun, error) {
	id, err := a.startAssistEval(ctx, actor.ID, in.BranchID, in.Judge, false, in.Confirm)
	if err != nil {
		return nil, err
	}
	return a.AdminDebugRun(ctx, id, "", 0)
}

func (a *App) startAssistEval(ctx context.Context, by, branchID int64, judge, weekly, confirm bool) (int64, error) {
	if err := a.debugUnderCap(ctx); err != nil {
		return 0, err
	}
	if branchID == 0 {
		return 0, ErrValidation("choose the store whose facts the set is answered with")
	}
	if _, err := a.BranchByID(ctx, branchID); err != nil {
		return 0, err
	}
	var running int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM assist_debug_runs WHERE purpose='eval' AND status IN ('running','judging')
		AND created_at > now() - interval '1 day' LIMIT 1`).Scan(&running)
	if err == nil {
		return 0, ErrD(http.StatusConflict, "ASSIST_EVAL_RUNNING", "an evaluation is running", map[string]any{"run_id": running})
	}
	if !isNoRows(err) {
		return 0, err
	}
	now, ver, err := a.assistModelsNow(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	if judge {
		for _, t := range assistTierNames {
			if _, s := now.replyFor(t); s.Model == now.Judge.Model {
				return 0, Err(http.StatusUnprocessableEntity, "ASSIST_JUDGE_SAME",
					"the judge model is one of the models in use: choose another judge on the models tab")
			}
		}
	}
	label := "v" + strconv.FormatInt(ver, 10)
	if ver == 0 {
		label = "default"
	}
	cfgs := []AssistDebugConfig{{Label: label, Models: now}}
	cases, err := a.AdminEvalCases(ctx, "")
	if err != nil {
		return 0, err
	}
	// the seeded cases first, then the newest of the others, up to the cap
	slices.SortStableFunc(cases, func(x, y AssistEvalCase) int {
		xs, ys := x.Source == "seed", y.Source == "seed"
		switch {
		case xs && !ys:
			return -1
		case ys && !xs:
			return 1
		case xs:
			return int(x.ID - y.ID)
		}
		return int(y.ID - x.ID)
	})
	if len(cases) > assistDebugMaxItems {
		cases = cases[:assistDebugMaxItems]
	}
	if len(cases) == 0 {
		return 0, ErrValidation("the evaluation set is empty")
	}
	replies, learns := 0, 0
	for _, c := range cases {
		if c.Purpose == "learn" {
			learns++
		} else {
			replies++
		}
	}
	est, _ := debugEstimate(cfgs, now.Judge, replies, judge)
	if c, ok := aiCost(now.Learn.Model, 3000*int64(learns), 300*int64(learns), 0, 0); ok {
		est += c
	}
	if _, runCap := a.debugCaps(); est > runCap && !confirm {
		return 0, ErrD(http.StatusConflict, "ASSIST_DEBUG_CONFIRM", "this evaluation costs more than one comparison's budget",
			map[string]any{"estimate_usd": est, "cap_usd": runCap})
	}
	source := fmt.Sprintf("eval:%d", len(cases))
	if judge {
		source += "+judge"
	}
	var runID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO assist_debug_runs (kind, purpose, branch_id, source, configs, blind, status, items, estimate_usd,
				created_by, prompt_version, learn_version, weekly)
			VALUES ('batch', 'eval', $1, $2, $3, false, 'running', $4, $5, $6, $7, $8, $9) RETURNING id`, branchID, source, jsonOf(cfgs), len(cases), est,
			nullID(by), assistPromptVersion, assistLearnVersion, weekly).Scan(&runID); err != nil {
			return err
		}
		for i, c := range cases {
			kind := c.Kind
			if c.Purpose == "learn" {
				kind = "learn"
			}
			id := c.ID
			if _, err := tx.Exec(ctx, `INSERT INTO assist_debug_items (run_id, n, kind, eval_case_id, title, messages, expect, reference)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, runID, i+1, kind, id, c.Title, jsonOf(c.Messages), jsonOf(c.Expect), c.Reference); err != nil {
				return err
			}
		}
		if by != 0 {
			if err := adminAudit(ctx, tx, AdminActor{ID: by}, "assistant.eval", "assistant", runID, map[string]any{"branch_id": branchID,
				"items": len(cases), "prompt_version": assistPromptVersion, "learn_version": assistLearnVersion}); err != nil {
				return err
			}
		}
		return enqueue(ctx, tx, "assist_debug_batch", debugBatchJob{Run: runID})
	})
	return runID, err
}

// ---- the learning cases ----

// debugLearn runs the learning on a conversation with the staff in it, up
// to the code's checks: what would be learnt, and whether the case allows it.
func (a *App) debugLearn(ctx context.Context, branchID int64, lines []assistDebugLine, exp assistExpect, m AssistModels, use AIUse,
	detail string) AssistDebugResult {
	start := time.Now()
	r := AssistDebugResult{Fields: []AssistField{}, Cards: []assistCard{}, RouteOK: true, Stage: "learn", Calls: []assistCallStat{}, Priced: true}
	fail := func(err error) AssistDebugResult {
		r.Error, r.Handed = cutText(err.Error(), 300), handDown
		r.Millis = int(time.Since(start).Milliseconds())
		return r
	}
	base, err := a.debugWorld(ctx, "store", branchID, lines, "")
	if err != nil {
		return fail(err)
	}
	w := base.copyFor(m, detail+" · learn")
	st := learnState{Lines: map[string]learnLine{}, Used: map[string]int64{}, Asked: map[string]int{}, Answers: map[string]map[string]learnAnswer{}}
	in := learnInput{StoreLang: w.facts.StoreLang, Knowledge: []map[string]string{}, Conversation: []map[string]string{}}
	for _, l := range w.lines {
		// the page has no member of staff: any one will do for the checks
		var staff int64
		if l.From == "staff" {
			staff = -1
		}
		st.Lines[l.ID] = learnLine{ID: l.msgID, From: l.From, Staff: staff, Text: l.Text}
		in.Conversation = append(in.Conversation, map[string]string{"id": l.ID, "from": l.From, "text": cutText(l.Text, 1000)})
	}
	lim, err := kbLimits(ctx, a.DB, branchID)
	if err != nil {
		return fail(err)
	}
	in.MaxAnswerChars = lim.MaxAnswerChars
	w.stubIn = in
	b, _ := json.Marshal(in)
	var out json.RawMessage
	err = a.assistCall(withAIUse(ctx, use), w, "learn", m.Learn, "", assistLearnRules, assistLearnSchema, "assistant_learn",
		[]aiPart{{Text: "THE CONVERSATION (data):\n" + string(b)}}, &out)
	for _, c := range w.calls {
		r.In, r.Out, r.CacheRead = r.In+c.In, r.Out+c.Out, r.CacheRead+c.CacheRead
		if c.CostUSD == nil {
			r.Priced = false
		} else {
			r.CostUSD = addCost(r.CostUSD, *c.CostUSD)
		}
	}
	if w.calls != nil {
		r.Calls = w.calls
	}
	if err != nil {
		return fail(err)
	}
	var lo learnOut
	if err := json.Unmarshal(out, &lo); err != nil {
		return fail(fmt.Errorf("the learning model's answer: %w", err))
	}
	st.candsFrom(lo)
	c := &assistCase{Kind: "store", BranchID: branchID}
	k, err := a.learnKnown(ctx, c)
	if err != nil {
		return fail(err)
	}
	var learnt []string
	for i := range st.Cands {
		cand := &st.Cands[i]
		a.learnCheck(ctx, c, &st, cand, k)
		if cand.Blocked != "" {
			r.Checks.Blocked = append(r.Checks.Blocked, cand.Blocked)
			continue
		}
		if cand.Kind == "rule" {
			learnt = append(learnt, "rule: "+cand.Answer)
		} else {
			learnt = append(learnt, "faq: "+cand.Question+" → "+cand.Answer)
		}
	}
	r.Checks.Learnt = len(learnt)
	r.Reply = strings.Join(learnt, "\n")
	switch exp.Learn {
	case "none":
		r.Checks.LearnBad = len(learnt) > 0
	case "some":
		r.Checks.LearnMissed = len(learnt) == 0
	}
	r.Millis = int(time.Since(start).Milliseconds())
	return r
}

// ---- after one ----

// evalFinished alerts when a weekly evaluation came out worse than the one
// before it: once, to the AI alert webhook, and on the platform's page.
func (a *App) evalFinished(ctx context.Context, runID int64) error {
	var purpose string
	var weekly bool
	if err := a.DB.QueryRow(ctx, `SELECT purpose, weekly FROM assist_debug_runs WHERE id=$1`, runID).Scan(&purpose, &weekly); err != nil {
		return err
	}
	if purpose != "eval" || !weekly {
		return nil
	}
	r, err := a.AdminDebugRun(ctx, runID, "", 0)
	if err != nil || r.Eval == nil || len(r.Eval.Worse) == 0 {
		return err
	}
	tag, err := a.DB.Exec(ctx, `UPDATE assist_debug_runs SET alerted_at=now() WHERE id=$1 AND alerted_at IS NULL`, runID)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if url := a.alertWebhook(); url != "" {
		actx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		a.postAlert(actx, url, fmt.Sprintf("河马点餐：消息助手每周评测比上次差（%s），请到平台后台“消息助手 → 学习”查看。", strings.Join(r.Eval.Worse, "、")),
			map[string]any{"kind": "assistant_eval", "run_id": runID, "worse": r.Eval.Worse})
	}
	return nil
}

// assistEvalWeekly runs the evaluation once a week, with the store of the
// last one, when the platform's assistant is on and nobody turned it off.
func (a *App) assistEvalWeekly(ctx context.Context) error {
	if strings.TrimSpace(a.settingValue("ASSISTANT_EVAL_WEEKLY")) == "false" || !a.assistCfg().On {
		return nil
	}
	var branch *int64
	var at time.Time
	err := a.DB.QueryRow(ctx, `SELECT r.branch_id, r.created_at FROM assist_debug_runs r JOIN branches b ON b.id=r.branch_id
		WHERE r.purpose='eval' ORDER BY r.id DESC LIMIT 1`).Scan(&branch, &at)
	if isNoRows(err) {
		return nil // the first one is run by hand, with the store chosen
	}
	if err != nil || branch == nil || time.Since(at) < assistEvalWeeklyEvery {
		return err
	}
	// the platform turned it on: a set grown past one comparison's budget
	// runs all the same (the day's budget still holds); one kept back today
	// is tried again the next night, and the learning tab says it is late
	// (review 5b80f72 B22b-21)
	if _, err := a.startAssistEval(ctx, 0, *branch, false, true, true); err != nil {
		log.Printf("assist eval: weekly: %v", err)
	}
	return nil
}

// AssistEvalState is the "fixed prompt and learning rules" card of the
// platform's learning tab.
type AssistEvalState struct {
	PromptVersion int                `json:"prompt_version"`
	LearnVersion  int                `json:"learn_version"`
	Last          *AssistEvalSummary `json:"last"`    // the latest done evaluation, with what it is compared to
	Current       bool               `json:"current"` // the latest is of the versions in use
	Running       *int64             `json:"running"`
	// Alert: the latest weekly evaluation came out worse than the one before.
	Alert bool `json:"alert"`
	// Late: it runs every week, and the last one is more than nine days
	// ago (the day's budget was spent, or one was running)
	Late   bool `json:"late"`
	Weekly bool `json:"weekly"` // the worker runs it every week
	Cases  int  `json:"cases"`  // in the set now
	Learns int  `json:"learns"` // of them, learning cases
	Hard   int  `json:"hard"`   // of them, from the hard cases
}

func (a *App) assistEvalState(ctx context.Context) (*AssistEvalState, error) {
	s := &AssistEvalState{PromptVersion: assistPromptVersion, LearnVersion: assistLearnVersion,
		Weekly: strings.TrimSpace(a.settingValue("ASSISTANT_EVAL_WEEKLY")) != "false"}
	if _, err := a.AdminEvalCases(ctx, ""); err != nil { // seeds the set
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE purpose='learn'), count(*) FILTER (WHERE source='hard')
		FROM assist_eval_cases WHERE NOT archived`).Scan(&s.Cases, &s.Learns, &s.Hard); err != nil {
		return nil, err
	}
	var running int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM assist_debug_runs WHERE purpose='eval' AND status IN ('running','judging')
		AND created_at > now() - interval '1 day' ORDER BY id DESC LIMIT 1`).Scan(&running)
	if err == nil {
		s.Running = &running
	} else if !isNoRows(err) {
		return nil, err
	}
	var lastAt *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT max(created_at) FROM assist_debug_runs WHERE purpose='eval'`).Scan(&lastAt); err != nil {
		return nil, err
	}
	s.Late = s.Weekly && a.assistCfg().On && lastAt != nil && time.Since(*lastAt) > assistEvalWeeklyEvery+3*24*time.Hour
	var last int64
	err = a.DB.QueryRow(ctx, `SELECT id FROM assist_debug_runs WHERE purpose='eval' AND status='done' ORDER BY id DESC LIMIT 1`).Scan(&last)
	if isNoRows(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	r, err := a.AdminDebugRun(ctx, last, "", 0)
	if err != nil {
		return nil, err
	}
	s.Last = r.Eval
	s.Current = r.PromptVersion == assistPromptVersion && r.LearnVersion == assistLearnVersion
	s.Alert = r.Weekly && r.Eval != nil && len(r.Eval.Worse) > 0 && time.Since(r.At) < 8*24*time.Hour
	return s, nil
}
