package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/help"
)

// Every Monday (docs/HELPER_GROW_DESIGN.md §10, 7.7, 第三批下), after 04:00
// in Manila:
//
//   - the weekly check (ZS78): the server's search runs the test set of the
//     code and the live sentences (ZS62), the first one and the first three
//     right, and the model's evaluation runs by itself (helper_eval.go,
//     marked auto, its cost the evaluation's, not people's budget); either
//     two points worse than the week before, or five sentences that were
//     right and are not, and the learning stops for a while (frozen): the
//     night only watches what is in use, the 成长 tab shows it in red, AI_ALERT_WEBHOOK
//     hears it, until the platform says 看过了，继续学. The sentences lost are
//     listed with the things learned since that lose them (each tried
//     without), to take back at a press;
//   - the list for the people who write the code (ZS64): ways that broke,
//     buttons not where they were said to be, the hardest to find, the live
//     sentences to copy into questions.json, what people want that is not
//     here; each marked done or ignored, a done one that comes again listed
//     again.
//
// The weekly report (ZS79) is read from these and the weeks' counts
// (helper_grow.go). Nothing here is money but the evaluation's cost (§15).

const (
	// the check runs Mondays from this time of day in Manila
	helperWeeklyAt = 4 * 60
	// worse: so many points, or so many sentences right a week ago and not now
	helperWorsePoints = 2.0
	helperWorseLost   = 5
	// the sentences lost that are listed, and the things learned tried for them
	helperWeeklyLost     = 20
	helperWeeklyCulprits = 60
	// the list: so many people a week for a way that broke or a button not
	// there; so many of the hardest and of the wishes, so many sentences
	helperFixPeople = 3
	helperFixList   = 10
	helperFixTests  = 20
)

// HelperWeekSearch is how the server's search did on the test set.
type HelperWeekSearch struct {
	N    int `json:"n"`
	Top1 int `json:"top1"`
	Top3 int `json:"top3"`
}

// HelperWeekModel is how the model's evaluation of the week did.
type HelperWeekModel struct {
	EvalID int64 `json:"eval_id"`
	N      int   `json:"n"`
	Right  int   `json:"right"`
	Choose int   `json:"choose"`
	None   int   `json:"none"`
	Wrong  int   `json:"wrong"`
	Failed int   `json:"failed"`
	// Lost: right a week ago and not now
	Lost int `json:"lost"`
}

// HelperWeekLost is a sentence the search found a week ago and does not, and
// the things learned since without which it does.
type HelperWeekLost struct {
	Side     string             `json:"side"`
	Lang     string             `json:"lang"`
	Q        string             `json:"q"`
	Want     []HelperEntryRef   `json:"want"`
	Top      []HelperEntryRef   `json:"top"`
	Culprits []HelperWeekLearnt `json:"culprits"`
}

// HelperWeekLearnt is a thing learned, as the check names it.
type HelperWeekLearnt struct {
	ID      int64            `json:"id"`
	Kind    string           `json:"kind"`
	Phrase  string           `json:"phrase"`
	Status  string           `json:"status"`
	Entries []HelperEntryRef `json:"entries"`
}

// HelperWeekCheck is what the check found.
type HelperWeekCheck struct {
	Search HelperWeekSearch  `json:"search"`
	Before *HelperWeekSearch `json:"before,omitempty"`
	// Lost: the first sentences lost; LostN all of them
	Lost  []HelperWeekLost `json:"lost"`
	LostN int              `json:"lost_n"`
	// Model, ModelBefore: the evaluations, once this week's is done;
	// ModelWhy: why there is none (no_model, running, failed)
	Model       *HelperWeekModel `json:"model,omitempty"`
	ModelBefore *HelperWeekModel `json:"model_before,omitempty"`
	ModelWhy    string           `json:"model_why,omitempty"`
	// Worse: what came out worse: top1, top3, lost, model_right,
	// model_wrong, model_lost
	Worse []string `json:"worse"`
	// Fixes: how many the week's list put down new
	Fixes int `json:"fixes"`
	// Hit: the sentences one of the first three found, for next week's
	// (kept, not served)
	Hit []string `json:"hit,omitempty"`
}

// HelperWeekly is a Monday's check.
type HelperWeekly struct {
	ID        int64           `json:"id"`
	Day       string          `json:"day"`
	Started   time.Time       `json:"started_at"`
	Ended     *time.Time      `json:"ended_at"`
	Check     HelperWeekCheck `json:"check"`
	Frozen    bool            `json:"frozen"`
	ResumedAt *time.Time      `json:"resumed_at"`
	ResumedBy string          `json:"resumed_by"`
}

// helperWeekOf is the Monday of a day's week, in Manila.
func helperWeekOf(t time.Time) time.Time {
	t = t.In(manilaZone())
	d := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day()-d, 0, 0, 0, 0, t.Location())
}

// HelperWeeklyDue runs the week's check once, from Monday 04:00 in Manila
// (a server down then runs it when it is up again that week).
func (a *App) HelperWeeklyDue(ctx context.Context) (int, error) {
	if a.helperCfg().HelperLearnOn == "false" {
		return 0, nil
	}
	now := time.Now().In(manilaZone())
	monday := helperWeekOf(now)
	if now.Before(monday.Add(helperWeeklyAt * time.Minute)) {
		return 0, nil
	}
	var id int64
	err := a.DB.QueryRow(ctx, `INSERT INTO helper_learn_runs (kind, day) VALUES ('weekly', $1) ON CONFLICT (kind, day) DO NOTHING RETURNING id`,
		monday.Format(time.DateOnly)).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	w, err := a.helperWeeklyRun(ctx, id)
	if err != nil {
		return 0, err
	}
	return w.Check.Fixes, nil
}

// HelperWeeklyNow runs the check at once (the platform's 立刻体检一次, the
// tests), as this week's.
func (a *App) HelperWeeklyNow(ctx context.Context) (*HelperWeekly, error) {
	var id int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO helper_learn_runs (kind, day) VALUES ('weekly', $1)
		ON CONFLICT (kind, day) DO UPDATE SET started_at = now(), ended_at = NULL RETURNING id`, helperWeekOf(time.Now()).Format(time.DateOnly)).Scan(&id); err != nil {
		return nil, err
	}
	return a.helperWeeklyRun(ctx, id)
}

// helperSearchKey names a test sentence from one week to the next.
func helperSearchKey(q help.Question) string {
	return q.Side + "|" + q.Lang + "|" + q.Q + "|" + strings.Join(q.Want, ",")
}

// helperFound3: one of the search's first three is a sentence's.
func helperFound3(ov *help.Overlay, q help.Question) bool {
	for _, f := range help.FindIn(ov, q.Side, q.Q, q.Lang, "", 3) {
		if slices.Contains(q.Want, f.E.ID) {
			return true
		}
	}
	return false
}

func (a *App) helperWeeklyRun(ctx context.Context, id int64) (*HelperWeekly, error) {
	conn, err := a.DB.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	var mine bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, helperLearnLock).Scan(&mine); err != nil {
		return nil, err
	}
	if !mine {
		return nil, Err(http.StatusConflict, "HELPER_LEARNING", "the helper is learning already")
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, helperLearnLock) //nolint:errcheck // the session ends with it too

	var day time.Time
	var wasFrozen bool
	var wasB []byte
	if err := a.DB.QueryRow(ctx, `SELECT day, frozen, checks FROM helper_learn_runs WHERE id = $1`, id).Scan(&day, &wasFrozen, &wasB); err != nil {
		return nil, err
	}
	// what this week's check found before, when it runs again
	var was HelperWeekCheck
	_ = json.Unmarshal(wasB, &was)
	// the week before's
	var before *HelperWeekCheck
	var since time.Time
	{
		var b []byte
		err := a.DB.QueryRow(ctx, `SELECT checks, started_at FROM helper_learn_runs WHERE kind = 'weekly' AND day < $1 AND ended_at IS NOT NULL
			ORDER BY day DESC LIMIT 1`, day).Scan(&b, &since)
		switch {
		case isNoRows(err):
			since = time.Now().AddDate(0, 0, -7)
		case err != nil:
			return nil, err
		default:
			before = &HelperWeekCheck{}
			if err := json.Unmarshal(b, before); err != nil {
				before = nil
			}
		}
	}

	// 1. the server's search on the code's sentences and the live ones
	a.helperStale()
	ov := a.helperOverlay(ctx)
	qs, err := help.Questions()
	if err != nil {
		return nil, err
	}
	live, err := a.helperLiveTests(ctx)
	if err != nil {
		return nil, err
	}
	qs = append(slices.Clone(qs), live...)
	ch := HelperWeekCheck{Lost: []HelperWeekLost{}, Worse: []string{}}
	keys := map[string]help.Question{}
	for _, q := range qs {
		k := helperSearchKey(q)
		if _, dup := keys[k]; dup {
			continue
		}
		keys[k] = q
		ch.Search.N++
		fs := help.FindIn(ov, q.Side, q.Q, q.Lang, "", 3)
		for i, f := range fs {
			if slices.Contains(q.Want, f.E.ID) {
				if i == 0 {
					ch.Search.Top1++
				}
				ch.Search.Top3++
				ch.Hit = append(ch.Hit, k)
				break
			}
		}
	}
	// 2. against the week before
	var lost []help.Question
	if before != nil {
		b := before.Search
		ch.Before = &b
		if points(ch.Search.Top1, ch.Search.N)-points(b.Top1, b.N) <= -helperWorsePoints {
			ch.Worse = append(ch.Worse, "top1")
		}
		if points(ch.Search.Top3, ch.Search.N)-points(b.Top3, b.N) <= -helperWorsePoints {
			ch.Worse = append(ch.Worse, "top3")
		}
		now := map[string]bool{}
		for _, k := range ch.Hit {
			now[k] = true
		}
		for _, k := range before.Hit {
			if q, ok := keys[k]; ok && !now[k] {
				lost = append(lost, q)
			}
		}
		ch.LostN = len(lost)
		if len(lost) >= helperWorseLost {
			ch.Worse = append(ch.Worse, "lost")
		}
		// the model's of the week before, until this week's is done
		ch.ModelBefore = before.Model
	}
	if len(lost) > 0 {
		if ch.Lost, err = a.helperWeekLost(ctx, ov, lost, since); err != nil {
			return nil, err
		}
	}
	// 3. the list for the people who write the code
	if ch.Fixes, err = a.helperFixesMake(ctx, day); err != nil {
		return nil, err
	}
	frozen := len(ch.Worse) > 0
	b, _ := json.Marshal(ch)
	if _, err := a.DB.Exec(ctx, `UPDATE helper_learn_runs SET checks = $2, frozen = frozen OR $3, ended_at = now(),
		resumed_at = CASE WHEN $3 AND NOT frozen THEN NULL ELSE resumed_at END WHERE id = $1`, id, b, frozen); err != nil {
		return nil, err
	}
	if frozen && !wasFrozen {
		a.helperFrozenAlert(ctx, ch.Worse)
	}
	// 4. the model's evaluation, by itself; its end compares it
	if why := a.helperWeeklyEval(ctx, id); why != "" {
		if was.Model != nil {
			// this week's evaluation, done before: it stands
			ch.Model, ch.ModelBefore = was.Model, was.ModelBefore
			for _, w := range was.Worse {
				if strings.HasPrefix(w, "model_") && !slices.Contains(ch.Worse, w) {
					ch.Worse = append(ch.Worse, w)
				}
			}
		} else {
			ch.ModelWhy = why
		}
		b, _ := json.Marshal(ch)
		if _, err := a.DB.Exec(ctx, `UPDATE helper_learn_runs SET checks = $2 WHERE id = $1`, id, b); err != nil {
			return nil, err
		}
	}
	return a.helperWeeklyOf(ctx, id)
}

// points is a count of n in points of a hundred.
func points(k, n int) float64 {
	if n == 0 {
		return 0
	}
	return float64(k) * 100 / float64(n)
}

// helperWeekLost names the sentences lost (the first of them), and tries
// each thing learned since the week before without it: those that give a
// sentence back are what lost it.
func (a *App) helperWeekLost(ctx context.Context, ov *help.Overlay, lost []help.Question, since time.Time) ([]HelperWeekLost, error) {
	if len(lost) > helperWeeklyLost {
		lost = lost[:helperWeeklyLost]
	}
	out := make([]HelperWeekLost, len(lost))
	for i, q := range lost {
		l := HelperWeekLost{Side: q.Side, Lang: q.Lang, Q: q.Q, Want: []HelperEntryRef{}, Top: []HelperEntryRef{}, Culprits: []HelperWeekLearnt{}}
		for _, w := range q.Want {
			l.Want = append(l.Want, a.helperRef(ctx, q.Side, w))
		}
		for _, f := range help.FindIn(ov, q.Side, q.Q, q.Lang, "", 3) {
			l.Top = append(l.Top, a.helperRef(ctx, q.Side, f.E.ID))
		}
		out[i] = l
	}
	// what the server's search reads of what was learned: the words and the
	// orders (an answer is the model's, the evaluation's to judge)
	rows, err := a.DB.Query(ctx, `SELECT id, side, kind, phrase, status, entries FROM helper_learned
		WHERE status IN ('watch', 'live') AND kind IN ('word', 'order') AND live_at >= $1
		ORDER BY live_at DESC LIMIT $2`, since, helperWeeklyCulprits)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id                         int64
		side, kind, phrase, status string
		entries                    []string
	}
	cands, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cand, error) {
		var c cand
		return c, r.Scan(&c.id, &c.side, &c.kind, &c.phrase, &c.status, &c.entries)
	})
	if err != nil {
		return nil, err
	}
	for _, c := range cands {
		if !slices.ContainsFunc(lost, func(q help.Question) bool { return q.Side == c.side }) {
			continue
		}
		without, err := a.readHelperOverlaySkip(ctx, c.id)
		if err != nil {
			return nil, err
		}
		for i, q := range lost {
			if q.Side != c.side || !helperFound3(without, q) {
				continue
			}
			t := HelperWeekLearnt{ID: c.id, Kind: c.kind, Phrase: c.phrase, Status: c.status, Entries: []HelperEntryRef{}}
			for _, e := range c.entries {
				t.Entries = append(t.Entries, a.helperRef(ctx, c.side, e))
			}
			out[i].Culprits = append(out[i].Culprits, t)
		}
	}
	return out, nil
}

// helperWeeklyEval starts the week's model evaluation, and says why not
// when it does not.
func (a *App) helperWeeklyEval(ctx context.Context, runID int64) string {
	_, err := a.helperStartEval(ctx, 0, runID)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errHelperEvalRunning):
		return "running"
	}
	var e *Error
	if errors.As(err, &e) && e.Code == "HELPER_NO_MODEL" {
		return "no_model"
	}
	log.Printf("helper weekly: the evaluation: %v", err)
	return "failed"
}

// helperEvalWeekly compares a weekly check's evaluation, once it is done,
// with the one of the week before (ZS78), and stops the learning when it
// came out worse.
func (a *App) helperEvalWeekly(ctx context.Context, evalID int64) error {
	var runID int64
	var b []byte
	var wasFrozen bool
	err := a.DB.QueryRow(ctx, `SELECT id, checks, frozen FROM helper_learn_runs WHERE kind = 'weekly' AND eval_id = $1`, evalID).Scan(&runID, &b, &wasFrozen)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var ch HelperWeekCheck
	if err := json.Unmarshal(b, &ch); err != nil {
		return err
	}
	now, err := a.HelperEvalOf(ctx, evalID)
	if err != nil {
		return err
	}
	if now.Status != "done" {
		ch.ModelWhy = "failed"
	} else {
		ch.ModelWhy = ""
		m := helperWeekModelOf(now)
		ch.Model = &m
		var prev int64
		err := a.DB.QueryRow(ctx, `SELECT id FROM helper_evals WHERE auto AND status = 'done' AND id < $1 ORDER BY id DESC LIMIT 1`, evalID).Scan(&prev)
		if err != nil && !isNoRows(err) {
			return err
		}
		if prev > 0 {
			was, err := a.HelperEvalOf(ctx, prev)
			if err != nil {
				return err
			}
			p := helperWeekModelOf(was)
			right := map[string]bool{}
			for _, r := range was.Results {
				if r.Right {
					right[r.Side+"|"+r.Lang+"|"+r.Q] = true
				}
			}
			for _, r := range now.Results {
				if right[r.Side+"|"+r.Lang+"|"+r.Q] && !r.Right {
					m.Lost++
				}
			}
			ch.Model, ch.ModelBefore = &m, &p
			if points(m.Right+m.Choose, m.N)-points(p.Right+p.Choose, p.N) <= -helperWorsePoints {
				ch.Worse = append(ch.Worse, "model_right")
			}
			if points(m.Wrong, m.N)-points(p.Wrong, p.N) >= helperWorsePoints {
				ch.Worse = append(ch.Worse, "model_wrong")
			}
			if m.Lost >= helperWorseLost {
				ch.Worse = append(ch.Worse, "model_lost")
			}
		}
	}
	frozen := slices.ContainsFunc(ch.Worse, func(w string) bool { return strings.HasPrefix(w, "model_") })
	nb, _ := json.Marshal(ch)
	if _, err := a.DB.Exec(ctx, `UPDATE helper_learn_runs SET checks = $2, frozen = frozen OR $3,
		resumed_at = CASE WHEN $3 AND NOT frozen THEN NULL ELSE resumed_at END WHERE id = $1`, runID, nb, frozen); err != nil {
		return err
	}
	if frozen && !wasFrozen {
		a.helperFrozenAlert(ctx, ch.Worse)
	}
	return nil
}

func helperWeekModelOf(e *HelperEval) HelperWeekModel {
	return HelperWeekModel{EvalID: e.ID, N: e.Done, Right: e.Right, Choose: e.Choose, None: e.None, Wrong: e.Wrong, Failed: e.Failed}
}

// helperFrozenWhy says what came out worse, as the alert says it.
var helperFrozenWhy = map[string]string{
	"top1": "本地搜索第一条就对的比上周少", "top3": "本地搜索前 3 条里有的比上周少", "lost": "上周搜得到的测试句这周有 5 句以上搜不到了",
	"model_right": "模型答对的比上周少", "model_wrong": "模型答错的比上周多", "model_lost": "上周模型答对的这周有 5 句以上答错了",
}

// helperFrozenAlert tells AI_ALERT_WEBHOOK the learning stopped for a while.
func (a *App) helperFrozenAlert(ctx context.Context, worse []string) {
	url := a.alertWebhook()
	if url == "" {
		return
	}
	var says []string
	for _, w := range worse {
		says = append(says, helperFrozenWhy[w])
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		a.postAlert(ctx, url, fmt.Sprintf("河马点餐：功能助手每周一体检比上周差（%s），自动学先停一停了：已经学会的照常用，夜里不再学新的。请到平台后台“功能助手 → 成长”看是哪几句，看过了点“看过了，继续学”。", strings.Join(says, "；")),
			map[string]any{"kind": "helper_weekly", "worse": worse})
	}()
}

// helperFrozen: a weekly check came out worse and the platform has not
// said to go on (ZS78).
func (a *App) helperFrozen(ctx context.Context) (bool, error) {
	var f bool
	err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM helper_learn_runs WHERE kind = 'weekly' AND frozen AND resumed_at IS NULL)`).Scan(&f)
	return f, err
}

// HelperLearnResume is the platform's 看过了，继续学.
func (a *App) HelperLearnResume(ctx context.Context, by int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE helper_learn_runs SET resumed_at = now(), resumed_by = $1 WHERE kind = 'weekly' AND frozen AND resumed_at IS NULL`, nullID(by))
	return err
}

// helperWeeklyOf is one check, without what it keeps for the next.
func (a *App) helperWeeklyOf(ctx context.Context, id int64) (*HelperWeekly, error) {
	var w HelperWeekly
	var b []byte
	err := a.DB.QueryRow(ctx, `SELECT r.id, r.day::text, r.started_at, r.ended_at, r.checks, r.frozen, r.resumed_at, COALESCE(u.display_name, '')
		FROM helper_learn_runs r LEFT JOIN users u ON u.id = r.resumed_by WHERE r.id = $1`, id).
		Scan(&w.ID, &w.Day, &w.Started, &w.Ended, &b, &w.Frozen, &w.ResumedAt, &w.ResumedBy)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(b, &w.Check)
	w.Check.Hit = nil
	if w.Check.Lost == nil {
		w.Check.Lost = []HelperWeekLost{}
	}
	if w.Check.Worse == nil {
		w.Check.Worse = []string{}
	}
	return &w, nil
}

// helperLastWeekly is the last check, nil before the first.
func (a *App) helperLastWeekly(ctx context.Context) (*HelperWeekly, error) {
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM helper_learn_runs WHERE kind = 'weekly' ORDER BY day DESC, id DESC LIMIT 1`).Scan(&id)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return a.helperWeeklyOf(ctx, id)
}

// ---- the list for the people who write the code (ZS64) ----

// HelperFix is a thing of the list.
type HelperFix struct {
	ID     int64  `json:"id"`
	Week   string `json:"week"`
	Kind   string `json:"kind"`
	Side   string `json:"side"`
	Key    string `json:"key"`
	Entry  string `json:"entry"`
	Title  string `json:"title"`
	People int    `json:"people"`
	// Status: new, done, ignored; Again: done once, and here again
	Status string         `json:"status"`
	Again  bool           `json:"again"`
	Detail map[string]any `json:"detail"`
	// Asked: of the hardest, how people asked (the newest of the last 30
	// days, the words are kept no longer)
	Asked     []string  `json:"asked,omitempty"`
	By        string    `json:"by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// fixCand is a thing the week would list.
type fixCand struct {
	kind, side, key, entry string
	people                 int
	detail                 map[string]any
}

// helperFixCands are what the week lists, of each kind.
func (a *App) helperFixCands(ctx context.Context) ([]fixCand, error) {
	var out []fixCand
	const who = `count(DISTINCT COALESCE(account_kind || ':' || account_id, 'd:' || NULLIF(device, ''), 'x:' || id))`
	list := func(kind, sql string) error {
		rows, err := a.DB.Query(ctx, sql, helperFixPeople, helperFixList)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var side, entry, anchor string
			var n, people int
			if err := rows.Scan(&side, &entry, &anchor, &n, &people); err != nil {
				return err
			}
			key := entry
			if anchor != "" {
				key += "|" + anchor
			}
			out = append(out, fixCand{kind: kind, side: side, key: key, entry: entry, people: people, detail: map[string]any{"anchor": anchor, "n": n}})
		}
		return rows.Err()
	}
	if err := list("broken_step", `SELECT side, entry_id, anchor, count(*), `+who+` FROM helper_walks
		WHERE created_at >= now() - interval '7 days' AND ended = 'missing' GROUP BY 1, 2, 3 HAVING `+who+` >= $1 ORDER BY 5 DESC, 2, 3 LIMIT $2`); err != nil {
		return nil, err
	}
	if err := list("no_button", `SELECT side, entries[1], '', count(*), `+who+` FROM helper_asks
		WHERE created_at >= now() - interval '7 days' AND wrong = 'no_button' AND COALESCE(entries[1], '') <> '' GROUP BY 1, 2 HAVING `+who+` >= $1 ORDER BY 5 DESC, 2 LIMIT $2`); err != nil {
		return nil, err
	}
	hard, err := a.HelperHardest(ctx, 7, "")
	if err != nil {
		return nil, err
	}
	// the hardest that so many people had to ask for (one person is no
	// sign the button is in the wrong place)
	listed := 0
	for _, h := range hard {
		if listed >= helperFixList || h.People < helperFixPeople {
			break
		}
		listed++
		out = append(out, fixCand{kind: "hard", side: h.Side, key: h.Entry, entry: h.Entry, people: h.People,
			detail: map[string]any{"where": h.Where, "asks": h.Asks, "found": h.Found}})
	}
	trows, err := a.DB.Query(ctx, `SELECT id, side, lang, q, want FROM helper_tests WHERE NOT in_file ORDER BY id DESC LIMIT $1`, helperFixTests)
	if err != nil {
		return nil, err
	}
	for trows.Next() {
		var id int64
		var side, lang, q, want string
		if err := trows.Scan(&id, &side, &lang, &q, &want); err != nil {
			trows.Close()
			return nil, err
		}
		out = append(out, fixCand{kind: "test", side: side, key: strconv.FormatInt(id, 10), entry: want, detail: map[string]any{"q": q, "lang": lang}})
	}
	trows.Close()
	if err := trows.Err(); err != nil {
		return nil, err
	}
	wrows, err := a.DB.Query(ctx, `SELECT id, side, lang, phrase, people, stores, status FROM helper_wishes WHERE status IN ('new', 'planned')
		ORDER BY people DESC, stores DESC, id LIMIT $1`, helperFixList)
	if err != nil {
		return nil, err
	}
	for wrows.Next() {
		var id int64
		var side, lang, phrase, status string
		var people float64
		var stores int
		if err := wrows.Scan(&id, &side, &lang, &phrase, &people, &stores, &status); err != nil {
			wrows.Close()
			return nil, err
		}
		out = append(out, fixCand{kind: "wish", side: side, key: strconv.FormatInt(id, 10), people: int(people + 0.5),
			detail: map[string]any{"phrase": phrase, "lang": lang, "stores": stores, "planned": status == "planned"}})
	}
	wrows.Close()
	return out, wrows.Err()
}

// helperFixesMake puts the week's list down (ZS64): a thing listed and not
// done yet moves to this week; one done that comes again is listed again;
// one ignored is not. It answers how many it put down new.
func (a *App) helperFixesMake(ctx context.Context, week time.Time) (int, error) {
	cands, err := a.helperFixCands(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range cands {
		if e := a.helperEntry(ctx, c.side, c.entry); e != nil {
			c.detail["title"] = help.TitleOf(e, "zh")
		}
		d, _ := json.Marshal(c.detail)
		var id int64
		var status string
		var at time.Time
		err := a.DB.QueryRow(ctx, `SELECT id, status, week FROM helper_fixes WHERE kind = $1 AND side = $2 AND key = $3 ORDER BY week DESC, id DESC LIMIT 1`,
			c.kind, c.side, c.key).Scan(&id, &status, &at)
		switch {
		case isNoRows(err), err == nil && status == "done" && at.Before(week):
			again := err == nil
			tag, err := a.DB.Exec(ctx, `INSERT INTO helper_fixes (week, kind, side, key, entry_id, people, again, detail) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (kind, side, key, week) DO NOTHING`, week, c.kind, c.side, c.key, c.entry, c.people, again, d)
			if err != nil {
				return n, err
			}
			n += int(tag.RowsAffected())
		case err != nil:
			return n, err
		case status == "new":
			if _, err := a.DB.Exec(ctx, `UPDATE helper_fixes SET week = $2, people = $3, detail = $4, updated_at = now() WHERE id = $1`, id, week, c.people, d); err != nil {
				return n, err
			}
		}
	}
	return n, nil
}

// HelperFixesOf is the list: what is not done yet, the newest week first,
// then what was done or ignored in the last four weeks.
func (a *App) HelperFixesOf(ctx context.Context, side string) ([]HelperFix, error) {
	rows, err := a.DB.Query(ctx, `SELECT f.id, f.week::text, f.kind, f.side, f.key, f.entry_id, f.people, f.status, f.again, f.detail, COALESCE(u.display_name, ''), f.updated_at
		FROM helper_fixes f LEFT JOIN users u ON u.id = f.by_admin
		WHERE ($1 = '' OR f.side = $1) AND (f.status = 'new' OR f.updated_at >= now() - interval '28 days')
		ORDER BY f.status <> 'new', f.week DESC, array_position(ARRAY['broken_step', 'no_button', 'hard', 'test', 'wish'], f.kind), f.people DESC, f.id
		LIMIT 200`, side)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (HelperFix, error) {
		var f HelperFix
		var d []byte
		err := r.Scan(&f.ID, &f.Week, &f.Kind, &f.Side, &f.Key, &f.Entry, &f.People, &f.Status, &f.Again, &d, &f.By, &f.UpdatedAt)
		f.Detail = map[string]any{}
		_ = json.Unmarshal(d, &f.Detail)
		f.Title, _ = f.Detail["title"].(string)
		if f.Title == "" {
			f.Title = f.Entry
		}
		return f, err
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		if f := &out[i]; f.Kind == "hard" && f.Status == "new" {
			asked, err := a.HelperAsked(ctx, 30, f.Side, f.Entry)
			if err != nil {
				return nil, err
			}
			f.Asked = asked[:min(len(asked), 3)]
		}
	}
	return out, nil
}

// HelperFixAct marks a thing of the list: done, ignored, or new again. A
// live sentence done is one copied into questions.json.
func (a *App) HelperFixAct(ctx context.Context, by, id int64, act string) error {
	if act != "done" && act != "ignored" && act != "new" {
		return ErrValidation("act is one of done, ignored, new")
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var kind, key string
	err = tx.QueryRow(ctx, `UPDATE helper_fixes SET status = $2, by_admin = $3, updated_at = now() WHERE id = $1 RETURNING kind, key`, id, act, nullID(by)).Scan(&kind, &key)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if kind == "test" {
		if _, err := tx.Exec(ctx, `UPDATE helper_tests SET in_file = $2 WHERE id = $1::bigint`, key, act == "done"); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
