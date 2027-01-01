package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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
//     two points worse than the week before on the sentences both weeks
//     have, or five sentences that were right and are not, and the learning stops for a while (frozen): the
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
	// the model's evaluation: with more than one in so many failed it says
	// nothing of the model; begun again that week, one of them, one cut off by
	// a restart and one that found another running, so many times in all, so
	// long after the one before began
	helperEvalBroken = 5
	helperEvalTries  = 3
	helperEvalAgain  = time.Hour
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
	// Failed: no answer came: neither right nor wrong, and not counted in
	// the rates (review 1184f67 B57d-16)
	Failed int `json:"failed"`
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

// HelperWeekLearnt is a thing learned, as the check names it; its status is
// today's ("gone" when it is no more).
type HelperWeekLearnt struct {
	ID      int64            `json:"id"`
	Kind    string           `json:"kind"`
	Phrase  string           `json:"phrase"`
	Status  string           `json:"status"`
	Entries []HelperEntryRef `json:"entries"`
}

// HelperWeekCheck is what the check found.
type HelperWeekCheck struct {
	Search HelperWeekSearch `json:"search"`
	// Before, Same: the week before's search and this one's on the sentences
	// both weeks have, which is what is compared; New: this one's on those
	// added since. Each week adds live sentences, some of which nothing finds
	// yet: they made the week look worse (review 1184f67 B57d-15)
	Before *HelperWeekSearch `json:"before,omitempty"`
	Same   *HelperWeekSearch `json:"same,omitempty"`
	New    *HelperWeekSearch `json:"new,omitempty"`
	// Lost: the first sentences lost; LostN all of them
	Lost  []HelperWeekLost `json:"lost"`
	LostN int              `json:"lost_n"`
	// Model, ModelBefore: the evaluations, once this week's is done;
	// ModelWhy: why there is none: no_model, running (another one), stopped (a
	// restart), errors (too many got no answer), failed
	Model       *HelperWeekModel `json:"model,omitempty"`
	ModelBefore *HelperWeekModel `json:"model_before,omitempty"`
	ModelWhy    string           `json:"model_why,omitempty"`
	// Worse: what came out worse: top1, top3, lost, model_right,
	// model_wrong, model_lost
	Worse []string `json:"worse"`
	// Fixes: how many the list put down new this week
	Fixes int `json:"fixes"`
	// Hit: each sentence and where of the first three it was found, from 1 (0
	// not), for next week's (kept, not served)
	Hit map[string]int `json:"hit,omitempty"`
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
// (a server down then runs it when it is up again that week). One that did
// not end, by a restart or an error, is begun again, three times at most; one
// that finds a learning at work is, the next time the worker comes by (review
// 1184f67 B57d-14: the row was there, and the week had no check).
func (a *App) HelperWeeklyDue(ctx context.Context) (int, error) {
	return a.helperWeeklyDue(ctx, time.Now())
}

func (a *App) helperWeeklyDue(ctx context.Context, now time.Time) (int, error) {
	if a.helperCfg().HelperLearnOn == "false" {
		return 0, nil
	}
	now = now.In(manilaZone())
	monday := helperWeekOf(now)
	if now.Before(monday.Add(helperWeeklyAt * time.Minute)) {
		return 0, nil
	}
	day := monday.Format(time.DateOnly)
	var did bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM helper_learn_runs WHERE kind = 'weekly' AND day = $1 AND (ended_at IS NOT NULL OR tries >= $2))`,
		day, helperLearnTries).Scan(&did); err != nil {
		return 0, err
	}
	if did {
		return 0, a.helperEvalDue(ctx, day)
	}
	fixes := 0
	err := a.helperLearnAlone(ctx, func() error {
		var id int64
		err := a.DB.QueryRow(ctx, `INSERT INTO helper_learn_runs (kind, day) VALUES ('weekly', $1)
			ON CONFLICT (kind, day) DO UPDATE SET started_at = now(), tries = helper_learn_runs.tries + 1
				WHERE helper_learn_runs.ended_at IS NULL AND helper_learn_runs.tries < $2
			RETURNING id`, day, helperLearnTries).Scan(&id)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		w, err := a.helperWeeklyRun(ctx, id)
		if err != nil {
			return err
		}
		fixes = w.Check.Fixes
		return nil
	})
	if isCode(err, "HELPER_LEARNING") {
		return 0, nil // when it is done
	}
	return fixes, err
}

// helperEvalDue begins the week's model evaluation again when it came to
// nothing: cut off by a restart, mostly without an answer, or not begun as
// another was running (review 1184f67 B57d-16, -18).
func (a *App) helperEvalDue(ctx context.Context, day string) error {
	if err := a.helperEvalCut(ctx); err != nil {
		return err
	}
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT r.id FROM helper_learn_runs r LEFT JOIN helper_evals e ON e.id = r.eval_id
		WHERE r.kind = 'weekly' AND r.day = $1 AND r.ended_at IS NOT NULL AND r.checks->'model' IS NULL AND r.checks->>'model_why' IN ('running', 'stopped', 'errors', 'failed')
			AND r.eval_tries < $2 AND (e.id IS NULL OR e.created_at < now() - $3::interval) AND NOT EXISTS (SELECT 1 FROM helper_evals WHERE status = 'running')`,
		day, helperEvalTries, helperEvalAgain.String()).Scan(&id)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	why := a.helperWeeklyEval(ctx, id)
	_, err = a.DB.Exec(ctx, `UPDATE helper_learn_runs SET checks = CASE WHEN $2 = '' THEN checks - 'model_why' ELSE jsonb_set(checks, '{model_why}', to_jsonb($2::text)) END
		WHERE id = $1 AND checks->'model' IS NULL`, id, why)
	return err
}

// HelperWeeklyNow runs the check at once (the platform's 立刻体检一次, the
// tests), as this week's. Nothing is changed when a learning is at work: the
// week's check done before was left as one that did not end (B57d-14).
func (a *App) HelperWeeklyNow(ctx context.Context) (w *HelperWeekly, err error) {
	err = a.helperLearnAlone(ctx, func() error {
		var id int64
		if err := a.DB.QueryRow(ctx, `INSERT INTO helper_learn_runs (kind, day) VALUES ('weekly', $1)
			ON CONFLICT (kind, day) DO UPDATE SET started_at = now(), ended_at = NULL, tries = 1, eval_tries = 0 RETURNING id`,
			helperWeekOf(time.Now()).Format(time.DateOnly)).Scan(&id); err != nil {
			return err
		}
		w, err = a.helperWeeklyRun(ctx, id)
		return err
	})
	return w, err
}

// helperSearchKey names a test sentence from one week to the next.
func helperSearchKey(q help.Question) string {
	return q.Side + "|" + q.Lang + "|" + q.Q + "|" + strings.Join(q.Want, ",")
}

// helperWeeklyRun does a week's check (helperLearnAlone holds the lock).
func (a *App) helperWeeklyRun(ctx context.Context, id int64) (*HelperWeekly, error) {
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
	if ov != nil {
		if err := a.helperTestsGone(ctx, ov); err != nil {
			return nil, err
		}
	}
	qs, err := help.Questions()
	if err != nil {
		return nil, err
	}
	live, err := a.helperLiveTests(ctx)
	if err != nil {
		return nil, err
	}
	ch := HelperWeekCheck{Lost: []HelperWeekLost{}, Worse: []string{}, Hit: map[string]int{}}
	var asked []help.Question // each once
	for _, q := range append(slices.Clone(qs), live...) {
		k := helperSearchKey(q)
		if _, twice := ch.Hit[k]; twice {
			continue
		}
		asked = append(asked, q)
		ch.Hit[k] = help.RankOf(ov, q)
		ch.Search.add(ch.Hit[k])
	}
	// 2. against the week before, on the sentences both have
	var lost []help.Question
	if before != nil {
		ch.Before, ch.Same, ch.New = &HelperWeekSearch{}, &HelperWeekSearch{}, &HelperWeekSearch{}
		for _, q := range asked {
			k := helperSearchKey(q)
			now := ch.Hit[k]
			was, both := before.Hit[k]
			if !both {
				ch.New.add(now)
				continue
			}
			ch.Before.add(was)
			ch.Same.add(now)
			if was > 0 && now == 0 {
				lost = append(lost, q)
			}
		}
		if points(ch.Same.Top1, ch.Same.N)-points(ch.Before.Top1, ch.Before.N) <= -helperWorsePoints {
			ch.Worse = append(ch.Worse, "top1")
		}
		if points(ch.Same.Top3, ch.Same.N)-points(ch.Before.Top3, ch.Before.N) <= -helperWorsePoints {
			ch.Worse = append(ch.Worse, "top3")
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
		frozen_at = CASE WHEN $3 AND NOT frozen THEN now() ELSE frozen_at END,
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

// add counts a sentence found at a place of the first three (0: not).
func (s *HelperWeekSearch) add(at int) {
	s.N++
	if at == 1 {
		s.Top1++
	}
	if at > 0 {
		s.Top3++
	}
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
	// what the server's search reads of what was learned: the words, the
	// orders and the answers. First those in use since; an order that is
	// another now keeps the day it was first in use, so then the ones changed
	// last (review 1184f67 B57d-20)
	rows, err := a.DB.Query(ctx, `SELECT id, side, kind, phrase, status, entries FROM helper_learned
		WHERE status IN ('watch', 'live') AND kind IN ('word', 'order', 'card', 'choose') AND (live_at >= $1 OR updated_at >= $1)
		ORDER BY live_at >= $1 DESC NULLS LAST, updated_at DESC, id DESC LIMIT $2`, since, helperWeeklyCulprits)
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
			if q.Side != c.side || help.RankOf(without, q) == 0 {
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
	if _, err := a.DB.Exec(ctx, `UPDATE helper_learn_runs SET eval_tries = eval_tries + 1 WHERE id = $1`, runID); err != nil {
		log.Printf("helper weekly: %v", err)
	}
	return "failed"
}

// helperEvalWeekly compares a weekly check's evaluation, once it is done,
// with the last good one of a week before (ZS78), and stops the learning
// when it came out worse. It may be done again: it says the same.
func (a *App) helperEvalWeekly(ctx context.Context, evalID int64) error {
	var runID int64
	var b []byte
	var day time.Time
	var wasFrozen bool
	err := a.DB.QueryRow(ctx, `SELECT id, day, checks, frozen FROM helper_learn_runs WHERE kind = 'weekly' AND eval_id = $1`, evalID).Scan(&runID, &day, &b, &wasFrozen)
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
	ch.Model, ch.ModelWhy = nil, ""
	ch.Worse = slices.DeleteFunc(ch.Worse, func(w string) bool { return strings.HasPrefix(w, "model_") })
	m := helperWeekModelOf(now)
	switch {
	case now.Status == "failed" && now.Error == "stopped":
		ch.ModelWhy = "stopped"
	case now.Status != "done":
		ch.ModelWhy = "failed"
	case m.broken():
		// the relay was down, not the model worse (review 1184f67 B57d-16)
		ch.ModelWhy = "errors"
	default:
		ch.Model = &m
		if err := a.helperEvalAgainst(ctx, &ch, now, day); err != nil {
			return err
		}
	}
	frozen := slices.ContainsFunc(ch.Worse, func(w string) bool { return strings.HasPrefix(w, "model_") })
	nb, _ := json.Marshal(ch)
	if _, err := a.DB.Exec(ctx, `UPDATE helper_learn_runs SET checks = $2, frozen = frozen OR $3,
		frozen_at = CASE WHEN $3 AND NOT frozen THEN now() ELSE frozen_at END,
		resumed_at = CASE WHEN $3 AND NOT frozen THEN NULL ELSE resumed_at END WHERE id = $1`, runID, nb, frozen); err != nil {
		return err
	}
	if frozen && !wasFrozen {
		a.helperFrozenAlert(ctx, ch.Worse)
	}
	return nil
}

// helperEvalAgainst compares an evaluation with a week before's: the last
// that was done and not mostly failed, never one of the same week (B57d-17:
// pressed again the same Monday it was compared with that morning's, and
// what came out worse was gone from the card).
func (a *App) helperEvalAgainst(ctx context.Context, ch *HelperWeekCheck, now *HelperEval, day time.Time) error {
	var prev int64
	err := a.DB.QueryRow(ctx, `SELECT e.id FROM helper_learn_runs r JOIN helper_evals e ON e.id = r.eval_id
		WHERE r.kind = 'weekly' AND r.day < $1 AND e.status = 'done' AND e.failed_n * $2 <= e.done ORDER BY r.day DESC LIMIT 1`, day, helperEvalBroken).Scan(&prev)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	was, err := a.HelperEvalOf(ctx, prev)
	if err != nil {
		return err
	}
	m, p := ch.Model, helperWeekModelOf(was)
	right := map[string]bool{}
	for _, r := range was.Results {
		if r.Right {
			right[r.Side+"|"+r.Lang+"|"+r.Q] = true
		}
	}
	for _, r := range now.Results {
		if right[r.Side+"|"+r.Lang+"|"+r.Q] && !r.Right && r.Kind != "failed" {
			m.Lost++
		}
	}
	ch.ModelBefore = &p
	if points(m.Right+m.Choose, m.answered())-points(p.Right+p.Choose, p.answered()) <= -helperWorsePoints {
		ch.Worse = append(ch.Worse, "model_right")
	}
	if points(m.Wrong, m.answered())-points(p.Wrong, p.answered()) >= helperWorsePoints {
		ch.Worse = append(ch.Worse, "model_wrong")
	}
	if m.Lost >= helperWorseLost {
		ch.Worse = append(ch.Worse, "model_lost")
	}
	return nil
}

// answered is how many got an answer.
func (m HelperWeekModel) answered() int { return m.N - m.Failed }

// broken: too many got none for it to say anything of the model.
func (m HelperWeekModel) broken() bool { return m.N == 0 || m.Failed*helperEvalBroken > m.N }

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
	f, _, err := a.helperFrozenFor(ctx)
	return f, err
}

// helperFrozenFor is whether the learning is stopped, and what had come out
// worse in the checks that stopped it.
func (a *App) helperFrozenFor(ctx context.Context) (bool, []string, error) {
	rows, err := a.DB.Query(ctx, `SELECT checks->'worse' FROM helper_learn_runs WHERE kind = 'weekly' AND frozen AND resumed_at IS NULL ORDER BY day DESC`)
	if err != nil {
		return false, nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([]byte, error) {
		var b []byte
		return b, r.Scan(&b)
	})
	if err != nil {
		return false, nil, err
	}
	why := []string{}
	for _, b := range list {
		var ws []string
		_ = json.Unmarshal(b, &ws)
		for _, w := range ws {
			if !slices.Contains(why, w) {
				why = append(why, w)
			}
		}
	}
	return len(list) > 0, why, nil
}

// HelperLearnResume is the platform's 看过了，继续学. The answers in trial go on
// with the days they had left: none was given while the learning was stopped
// (review 1184f67 B57d-10).
func (a *App) HelperLearnResume(ctx context.Context, by int64) error {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE helper_learned l SET trial_until = l.trial_until + (now() - GREATEST(COALESCE(l.trial_from, l.created_at), s.at))
		FROM (SELECT min(frozen_at) AS at FROM helper_learn_runs WHERE kind = 'weekly' AND frozen AND resumed_at IS NULL) s
		WHERE l.status = 'trial' AND s.at IS NOT NULL`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE helper_learn_runs SET resumed_at = now(), resumed_by = $1 WHERE kind = 'weekly' AND frozen AND resumed_at IS NULL`, nullID(by)); err != nil {
		return err
	}
	return tx.Commit(ctx)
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
	return &w, a.helperCulpritsNow(ctx, w.Check.Lost)
}

// helperCulpritsNow gives the things named what has become of them since:
// one taken back kept its 撤回, which then said it cannot be (review 1184f67
// F31-8).
func (a *App) helperCulpritsNow(ctx context.Context, lost []HelperWeekLost) error {
	var ids []int64
	for _, l := range lost {
		for _, c := range l.Culprits {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT id, status FROM helper_learned WHERE id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	now := map[int64]string{}
	var id int64
	var status string
	if _, err := pgx.ForEachRow(rows, []any{&id, &status}, func() error { now[id] = status; return nil }); err != nil {
		return err
	}
	for _, l := range lost {
		for i := range l.Culprits {
			c := &l.Culprits[i]
			if c.Status = now[c.ID]; c.Status == "" {
				c.Status = "gone"
			}
		}
	}
	return nil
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

// helperFixWho is one person of helper_asks or helper_walks.
const helperFixWho = `count(DISTINCT COALESCE(account_kind || ':' || account_id, 'd:' || NULLIF(device, ''), 'x:' || id))`

// helperFixOf joins x, what people did, to what the list last said of it: one
// ignored is not listed, and does not keep the next from its place (review
// 1184f67 B57d-31); one done counts what happened after it was marked so: it
// came again the next Monday for what had happened before (B57d-21).
func helperFixOf(kind string) string {
	return ` LEFT JOIN (SELECT DISTINCT ON (side, key) side, key, status AS fix, updated_at AS fixed FROM helper_fixes WHERE kind = '` + kind + `'
		ORDER BY side, key, week DESC, id DESC) f USING (side, key) WHERE (fix IS NULL OR fix = 'new' OR fix = 'done' AND x.at > fixed) `
}

// helperFixCands are what the week lists, of each kind.
func (a *App) helperFixCands(ctx context.Context) ([]fixCand, error) {
	var out []fixCand
	list := func(kind, what string) error {
		rows, err := a.DB.Query(ctx, `SELECT side, entry, anchor, count(*), `+helperFixWho+` AS people FROM (`+what+`) x`+helperFixOf(kind)+`
			GROUP BY 1, 2, 3 HAVING `+helperFixWho+` >= $1 ORDER BY 5 DESC, 2, 3 LIMIT $2`, helperFixPeople, helperFixList)
		if err != nil {
			return err
		}
		var side, entry, anchor string
		var n, people int
		_, err = pgx.ForEachRow(rows, []any{&side, &entry, &anchor, &n, &people}, func() error {
			key := entry
			if anchor != "" {
				key += "|" + anchor
			}
			out = append(out, fixCand{kind: kind, side: side, key: key, entry: entry, people: people, detail: map[string]any{"anchor": anchor, "n": n}})
			return nil
		})
		return err
	}
	if err := list("broken_step", `SELECT id, side, entry_id AS entry, anchor, entry_id || CASE WHEN anchor <> '' THEN '|' || anchor ELSE '' END AS key, account_kind, account_id, device, created_at AS at
		FROM helper_walks WHERE created_at >= now() - interval '7 days' AND ended = 'missing'`); err != nil {
		return nil, err
	}
	if err := list("no_button", `SELECT id, side, entries[1] AS entry, '' AS anchor, entries[1] AS key, account_kind, account_id, device, created_at AS at
		FROM helper_asks WHERE created_at >= now() - interval '7 days' AND wrong = 'no_button' AND COALESCE(entries[1], '') <> ''`); err != nil {
		return nil, err
	}
	// the hardest that so many people had to ask for (one person is no sign
	// the button is in the wrong place): of the app's own, an answer of the
	// platform's is no button to move (B57d-33)
	rows, err := a.DB.Query(ctx, `SELECT side, key, count(*), `+helperFixWho+`, count(*) FILTER (WHERE result = 'found')
		FROM (SELECT id, side, `+helperAbout+` AS key, account_kind, account_id, device, result, created_at AS at FROM helper_asks
			WHERE created_at >= now() - interval '7 days') x`+helperFixOf("hard")+` AND key IS NOT NULL
		GROUP BY 1, 2 HAVING `+helperFixWho+` >= $1 ORDER BY 4 DESC, 3 DESC, 2`, helperFixPeople)
	if err != nil {
		return nil, err
	}
	var hard []fixCand
	var side, entry string
	var n, people, found int
	if _, err := pgx.ForEachRow(rows, []any{&side, &entry, &n, &people, &found}, func() error {
		hard = append(hard, fixCand{kind: "hard", side: side, key: entry, entry: entry, people: people, detail: map[string]any{"asks": n, "found": found}})
		return nil
	}); err != nil {
		return nil, err
	}
	ov := a.helperOverlay(ctx)
	listed := 0
	for _, h := range hard {
		e := help.EntryIn(ov, h.side, h.entry)
		if listed >= helperFixList {
			break
		}
		if e == nil || e.Kind == help.KNone || help.PlatformN(h.side, h.entry) > 0 {
			continue
		}
		listed++
		h.detail["where"] = help.WhereOf(e, "zh")
		out = append(out, h)
	}
	// the live sentences to copy into questions.json, but for those it has
	// (B57d-31)
	rows, err = a.DB.Query(ctx, `SELECT x.id, side, x.lang, x.q, x.want FROM (SELECT id, id::text AS key, side, lang, q, want, created_at AS at FROM helper_tests WHERE NOT in_file) x`+
		helperFixOf("test")+`ORDER BY x.id DESC`)
	if err != nil {
		return nil, err
	}
	var id int64
	var lang, q, want string
	listed = 0
	if _, err := pgx.ForEachRow(rows, []any{&id, &side, &lang, &q, &want}, func() error {
		if listed >= helperFixTests || help.HasQuestion(side, q) {
			return nil
		}
		listed++
		out = append(out, fixCand{kind: "test", side: side, key: strconv.FormatInt(id, 10), entry: want, detail: map[string]any{"q": q, "lang": lang}})
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT x.id, side, x.lang, x.phrase, x.people, x.stores, x.status
		FROM (SELECT id, id::text AS key, side, lang, phrase, people, stores, status, last_at AS at FROM helper_wishes WHERE status IN ('new', 'planned')) x`+
		helperFixOf("wish")+`ORDER BY x.people DESC, x.stores DESC, x.id LIMIT $1`, helperFixList)
	if err != nil {
		return nil, err
	}
	var phrase, status string
	var wanted float64
	var stores int
	_, err = pgx.ForEachRow(rows, []any{&id, &side, &lang, &phrase, &wanted, &stores, &status}, func() error {
		out = append(out, fixCand{kind: "wish", side: side, key: strconv.FormatInt(id, 10), people: int(wanted + 0.5),
			detail: map[string]any{"phrase": phrase, "lang": lang, "stores": stores, "planned": status == "planned"}})
		return nil
	})
	return out, err
}

// helperFixesMake puts the week's list down (ZS64): a thing listed and not
// done yet moves to this week; one done that comes again is listed again;
// one ignored is not. It answers how many were put down new this week, by
// this check and those before it (review 1184f67 B57d-32).
func (a *App) helperFixesMake(ctx context.Context, week time.Time) (int, error) {
	cands, err := a.helperFixCands(ctx)
	if err != nil {
		return 0, err
	}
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
			_, err := a.DB.Exec(ctx, `INSERT INTO helper_fixes (week, kind, side, key, entry_id, people, again, detail) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (kind, side, key, week) DO NOTHING`, week, c.kind, c.side, c.key, c.entry, c.people, again, d)
			if err != nil {
				return 0, err
			}
		case err != nil:
			return 0, err
		case status == "new":
			if _, err := a.DB.Exec(ctx, `UPDATE helper_fixes SET week = $2, people = $3, detail = $4, updated_at = now() WHERE id = $1`, id, week, c.people, d); err != nil {
				return 0, err
			}
		}
	}
	var n int
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM helper_fixes WHERE week = $1 AND created_at >= $1::date::timestamp AT TIME ZONE 'Asia/Manila'`, week).Scan(&n)
	return n, err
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
