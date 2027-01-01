package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/help"
)

// The helper's model evaluation and its test set from real questions
// (docs/HELPER_DESIGN.md 11.3 item 6 and its last paragraph, 第四批下之二).
//
// The evaluation is run by hand in the back office, as the message
// assistant's is, and never in CI: every question of the test set goes
// through the server's own candidates (help.FindIn) and the model the
// helper asks, and the run keeps what came of each, the model and the
// catalog's version, and what it cost (its calls are on the usage page as
// helper_eval, and not in the day's budget of people's questions).

const (
	// at most this many questions in a run, and this many asked at once
	helperEvalMax  = 400
	helperEvalPool = 4
	// a run still running after this long was cut off (the server restarted)
	helperEvalStale = 2 * time.Hour
)

// HelperEval is one run.
type HelperEval struct {
	ID         int64      `json:"id"`
	By         string     `json:"by"`
	Status     string     `json:"status"` // running, done, failed
	Model      string     `json:"model"`
	Catalog    string     `json:"catalog"`
	PlatformV  int64      `json:"platform_v"`
	N          int        `json:"n"`
	Done       int        `json:"done"`
	Top1       int        `json:"top1"`
	Top3       int        `json:"top3"`
	InCands    int        `json:"in_cands"`
	Right      int        `json:"right"`
	Choose     int        `json:"choose"`
	None       int        `json:"none"`
	Wrong      int        `json:"wrong"`
	Failed     int        `json:"failed"`
	CostUSD    float64    `json:"cost_usd"`
	Calls      int        `json:"calls"`
	Error      string     `json:"error"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
	// Auto: the weekly check ran it (docs/HELPER_GROW_DESIGN.md ZS78)
	Auto bool `json:"auto"`
	// with one run only: each question, in the set's order
	Results []HelperEvalRow `json:"results,omitempty"`
}

// HelperEvalRow is what came of one question.
type HelperEvalRow struct {
	N    int      `json:"n"` // its place in the set, from 1
	Side string   `json:"side"`
	Lang string   `json:"lang"`
	Q    string   `json:"q"`
	Want []string `json:"want"`
	From string   `json:"from,omitempty"`
	// the server's first three, and whether a wanted entry was among the
	// candidates the model saw
	Top     []string `json:"top"`
	InCands bool     `json:"in_cands"`
	// answer, choose, none (the model's), or failed (no answer, or one the
	// check dropped)
	Kind string   `json:"kind"`
	Got  []string `json:"got"`
	// right: the answer, or the choices, have a wanted entry
	Right bool `json:"right"`
}

// HelperEvals is the evaluation's page: the runs, newest first, and what a
// new run would use.
type HelperEvals struct {
	Runs []HelperEval `json:"runs"`
	// the model a run asks now ("" when the helper asks none: off, or no
	// line set up) and how many questions it would ask
	Model     string `json:"model"`
	Questions int    `json:"questions"`
	// the questions people asked that the platform mended, for the test set
	Real int `json:"real"`
}

const helperEvalCols = `e.id, COALESCE(u.display_name, ''), e.status, e.model, e.catalog, e.platform_v, e.n, e.done, e.top1, e.top3, e.in_cands,
	e.right_n, e.choose_n, e.none_n, e.wrong_n, e.failed_n, e.error, e.created_at, e.finished_at,
	(e.old_cost_usd + COALESCE((SELECT sum(cost_usd) FROM ai_calls WHERE ref_kind = 'helper_eval' AND ref_id = e.id), 0))::float8,
	(e.old_calls + (SELECT count(*) FROM ai_calls WHERE ref_kind = 'helper_eval' AND ref_id = e.id))::int, e.auto`

func scanHelperEval(r interface{ Scan(...any) error }, e *HelperEval, more ...any) error {
	return r.Scan(append([]any{&e.ID, &e.By, &e.Status, &e.Model, &e.Catalog, &e.PlatformV, &e.N, &e.Done, &e.Top1, &e.Top3, &e.InCands,
		&e.Right, &e.Choose, &e.None, &e.Wrong, &e.Failed, &e.Error, &e.CreatedAt, &e.FinishedAt, &e.CostUSD, &e.Calls, &e.Auto}, more...)...)
}

// helperEvalCut marks the runs cut off by a restart as failed, and tells the
// weekly check one of them was for: it waited for its end for ever, and said
// nothing came out worse (review 1184f67 B57d-18).
func (a *App) helperEvalCut(ctx context.Context) error {
	rows, err := a.DB.Query(ctx, `UPDATE helper_evals SET status = 'failed', error = 'stopped', finished_at = now()
		WHERE status = 'running' AND created_at < now() - $1::interval RETURNING id`, helperEvalStale.String())
	if err != nil {
		return err
	}
	cut, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range cut {
		if err := a.helperEvalWeekly(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// HelperEvalsOf is the evaluation's page.
func (a *App) HelperEvalsOf(ctx context.Context) (*HelperEvals, error) {
	if err := a.helperEvalCut(ctx); err != nil {
		return nil, err
	}
	out := &HelperEvals{Runs: []HelperEval{}}
	rows, err := a.DB.Query(ctx, `SELECT `+helperEvalCols+` FROM helper_evals e LEFT JOIN users u ON u.id = e.by_admin ORDER BY e.id DESC LIMIT 30`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e HelperEval
		if err := scanHelperEval(rows, &e); err != nil {
			return nil, err
		}
		out.Runs = append(out.Runs, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	model, _, err := a.helperModel(ctx, a.helperCfg())
	if err != nil {
		return nil, err
	}
	out.Model = model
	qs, err := help.Questions()
	if err != nil {
		return nil, err
	}
	out.Questions = min(len(qs), helperEvalMax)
	real, err := a.HelperRealQuestions(ctx)
	if err != nil {
		return nil, err
	}
	out.Real = len(real)
	return out, nil
}

// HelperEvalOf is one run with each question.
func (a *App) HelperEvalOf(ctx context.Context, id int64) (*HelperEval, error) {
	if err := a.helperEvalCut(ctx); err != nil {
		return nil, err
	}
	var e HelperEval
	var results []byte
	err := scanHelperEval(a.DB.QueryRow(ctx, `SELECT `+helperEvalCols+`, e.results FROM helper_evals e LEFT JOIN users u ON u.id = e.by_admin WHERE e.id = $1`, id), &e, &results)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	e.Results = []HelperEvalRow{}
	if err := json.Unmarshal(results, &e.Results); err != nil {
		return nil, err
	}
	return &e, nil
}

// helperCatalogVersion is the version of every side's catalog file, short.
func helperCatalogVersion() string {
	h := sha256.New()
	for _, side := range help.Sides {
		_, v, err := help.JSON(side)
		if err != nil {
			continue
		}
		h.Write([]byte(side + ":" + v + ";"))
	}
	return hex.EncodeToString(h.Sum(nil)[:4])
}

var errHelperEvalRunning = Err(http.StatusConflict, "HELPER_EVAL_RUNNING", "an evaluation is running")

// HelperStartEval starts a run of the test set; it goes on after the
// request, and its page shows how far it is.
func (a *App) HelperStartEval(ctx context.Context, by int64) (*HelperEval, error) {
	return a.helperStartEval(ctx, by, 0)
}

// helperStartEval starts a run; weekly: the weekly check's run of
// helper_learn_runs it is for (helper_weekly.go), which compares it with
// the week before's when it is done.
func (a *App) helperStartEval(ctx context.Context, by, weekly int64) (*HelperEval, error) {
	if err := a.helperEvalCut(ctx); err != nil {
		return nil, err
	}
	model, step, err := a.helperModel(ctx, a.helperCfg())
	if err != nil {
		return nil, err
	}
	if model == "" {
		return nil, Err(http.StatusUnprocessableEntity, "HELPER_NO_MODEL", "the helper asks no model: turn it on and set up a line on 模型接入")
	}
	qs, err := help.Questions()
	if err != nil {
		return nil, err
	}
	if len(qs) > helperEvalMax {
		qs = qs[:helperEvalMax]
	}
	// what the platform added as it is now, and the version of just that:
	// another process may have saved a moment ago (review bea0966 B57b-12)
	a.helperStale()
	ov := a.helperOverlay(ctx)
	var pv int64
	if ov != nil {
		pv, _ = strconv.ParseInt(ov.Version, 10, 64)
	}
	// the run and the weekly check it is for are written together: one that
	// began and was not its check's ran on with nobody waiting for it (review
	// 1184f67 B57a-6)
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var id int64
	// one at a time: helper_evals_running says no to a second, begun in the
	// same moment too (B57b-4)
	err = tx.QueryRow(ctx, `INSERT INTO helper_evals (by_admin, model, catalog, platform_v, n, auto) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		nullID(by), model, helperCatalogVersion(), pv, len(qs), weekly > 0).Scan(&id)
	if isUnique(err, "helper_evals_running") {
		return nil, errHelperEvalRunning
	}
	if err != nil {
		return nil, err
	}
	if weekly > 0 {
		if _, err := tx.Exec(ctx, `UPDATE helper_learn_runs SET eval_id = $2, eval_tries = eval_tries + 1 WHERE id = $1`, weekly, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	// its own context: the request's goes with the request
	go a.runHelperEval(context.Background(), ov, id, by, model, step, qs)
	return a.HelperEvalOf(ctx, id)
}

func (a *App) runHelperEval(ctx context.Context, ov *help.Overlay, id, by int64, model string, step AssistStep, qs []help.Question) {
	// the weekly check's is compared with the week before's once it ends (ZS78)
	defer func() {
		if err := a.helperEvalWeekly(context.WithoutCancel(ctx), id); err != nil {
			log.Printf("helper weekly: %v", err)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, helperEvalStale)
	defer cancel()
	rows := make([]HelperEvalRow, len(qs))
	var mu sync.Mutex
	done := 0
	save := func(final bool) error {
		mu.Lock()
		var c HelperEval
		out := []HelperEvalRow{}
		for i := range rows {
			r := rows[i]
			if r.N == 0 {
				continue
			}
			out = append(out, r)
			c.Done++
			if len(r.Top) > 0 && evalWanted(ov, r, r.Top[0]) {
				c.Top1++
			}
			if slices.ContainsFunc(r.Top, func(x string) bool { return evalWanted(ov, r, x) }) {
				c.Top3++
			}
			if r.InCands {
				c.InCands++
			}
			switch {
			case r.Kind == "failed":
				c.Failed++
			case r.Kind == "none":
				c.None++
			case r.Right && r.Kind == "choose":
				c.Choose++
			case r.Right:
				c.Right++
			default:
				c.Wrong++
			}
		}
		b, _ := json.Marshal(out)
		mu.Unlock()
		status := "running"
		if final {
			status = "done"
		}
		_, err := a.DB.Exec(ctx, `UPDATE helper_evals SET done=$2, top1=$3, top3=$4, in_cands=$5, right_n=$6, choose_n=$7, none_n=$8, wrong_n=$9, failed_n=$10,
			results=$11, status=$12, finished_at = CASE WHEN $12 = 'running' THEN NULL ELSE now() END WHERE id=$1 AND status = 'running' AND done <= $2`,
			id, c.Done, c.Top1, c.Top3, c.InCands, c.Right, c.Choose, c.None, c.Wrong, c.Failed, b, status)
		return err
	}
	work := make(chan int)
	var wg sync.WaitGroup
	for range helperEvalPool {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range work {
				r := a.evalHelperQuestion(ctx, ov, id, by, i+1, model, step, qs[i])
				mu.Lock()
				rows[i] = r
				done++
				n := done
				mu.Unlock()
				if n%10 == 0 {
					_ = save(false)
				}
			}
		}()
	}
	for i := range qs {
		if ctx.Err() != nil {
			break
		}
		work <- i
	}
	close(work)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		_, _ = a.DB.Exec(context.WithoutCancel(ctx), `UPDATE helper_evals SET status='failed', error=$2, finished_at=now() WHERE id=$1`, id, err.Error())
		return
	}
	if err := save(true); err != nil {
		_, _ = a.DB.Exec(context.WithoutCancel(ctx), `UPDATE helper_evals SET status='failed', error=$2, finished_at=now() WHERE id=$1`, id, err.Error())
	}
}

// evalWanted: an entry is one the question wants, or a card of the
// platform's that points to one: that is how the platform mends a question,
// and it counted against the helper (review bea0966 B57b-7).
func evalWanted(ov *help.Overlay, r HelperEvalRow, x string) bool {
	return slices.Contains(r.Want, x) || help.Question{Side: r.Side, Want: r.Want}.Wants(help.EntryIn(ov, r.Side, x))
}

// evalHelperQuestion asks one question as the helper would, with the
// server's own candidates (no browser, no page, nothing asked before).
func (a *App) evalHelperQuestion(ctx context.Context, ov *help.Overlay, id, by int64, n int, model string, step AssistStep, q help.Question) HelperEvalRow {
	r := HelperEvalRow{N: n, Side: q.Side, Lang: q.Lang, Q: q.Q, Want: q.Want, From: q.From, Top: []string{}, Got: []string{}}
	wanted := func(x string) bool { return evalWanted(ov, r, x) }
	cands := []*help.Entry{}
	for _, f := range help.FindIn(ov, q.Side, q.Q, q.Lang, "", helperMaxCands) {
		cands = append(cands, f.E)
		if len(r.Top) < 3 {
			r.Top = append(r.Top, f.E.ID)
		}
		if wanted(f.E.ID) {
			r.InCands = true
		}
	}
	if len(cands) == 0 {
		r.Kind = "none"
		return r
	}
	use := AIUse{Feature: "helper", ActorKind: "admin", ActorID: by, RefKind: "helper_eval", RefID: id, RefItemID: int64(n), Step: "helper",
		Detail: q.Side + " " + q.Lang}
	got, why := a.callHelperModel(withAIUse(ctx, use), model, step, helperAskOf(q.Side, q.Lang, "", q.Q, nil, cands, nil))
	if why != "" || checkHelperSaid(got, len(cands), q.Lang, cands) != "" {
		r.Kind = "failed"
		return r
	}
	r.Kind = got.Kind
	list := got.Entries
	if got.Kind == "choose" {
		list = got.Choices
	}
	for _, k := range list {
		r.Got = append(r.Got, cands[k-1].ID)
	}
	r.Right = got.Kind != "none" && slices.ContainsFunc(r.Got, wanted)
	return r
}

// HelperRealQuestion is a question someone asked that the platform mended
// (a word for an entry, or an answer), as a line of the test set
// (internal/help/testdata/questions.json): what they asked, veiled (ZS26),
// and the entries it was mended with that the catalog's files have.
type HelperRealQuestion struct {
	help.Question
	Ask int64     `json:"ask"`
	At  time.Time `json:"at"`
}

// HelperRealQuestions are the mended questions of the last 30 days (their
// words are gone after that, Q11) that the test set has not got yet, the
// newest first.
func (a *App) HelperRealQuestions(ctx context.Context) ([]HelperRealQuestion, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, side, lang, text_veiled, handled_to, created_at FROM helper_asks
		WHERE handled IN ('word', 'card') AND handled_to <> '{}' AND text_veiled <> '' ORDER BY created_at DESC, id DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HelperRealQuestion{}
	seen := map[string]bool{}
	for rows.Next() {
		var r HelperRealQuestion
		var to []string
		if err := rows.Scan(&r.Ask, &r.Side, &r.Lang, &r.Q, &to, &r.At); err != nil {
			return nil, err
		}
		r.From, r.Want = "asked", []string{}
		for _, x := range to {
			// the platform's own answers are not in the files the set is held to
			if help.EntryOf(r.Side, x) != nil && !slices.Contains(r.Want, x) {
				r.Want = append(r.Want, x)
			}
		}
		k := r.Side + " " + help.Norm(r.Q)
		if len(r.Want) == 0 || seen[k] || help.HasQuestion(r.Side, r.Q) || strings.TrimSpace(r.Q) == "" {
			continue
		}
		seen[k] = true
		out = append(out, r)
	}
	return out, rows.Err()
}
