package app

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform's "learning" tab of the message assistant
// (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.5, §10): what every store learnt,
// refused and paused this week (by reason), how often the assistant answered
// alone and how often the staff rated it "not right", the stores that
// stopped learning today, the latest of it across the platform, the switches,
// and the evaluation of the fixed prompt and the learning rules. The
// platform sees the numbers and each store's log, never a customer.

// assistLearnSteps are the calls of learning and upkeep (for the tokens).
const assistLearnSteps = `('learn','learn_judge','trial','memory','compress','replay','gaps')`

// AssistLearning is the tab.
type AssistLearning struct {
	Days int               `json:"days"`
	KPI  AssistLearnKPI    `json:"kpi"`
	Shop []AssistLearnShop `json:"stores"`
	// ShopTotal: the stores with anything this week, for the pages.
	ShopTotal int                   `json:"stores_total"`
	Recent    []AssistPlatformEvent `json:"recent"`
	Switches  AssistLearnSwitches   `json:"switches"`
	Eval      *AssistEvalState      `json:"eval"`
	HardNew   int                   `json:"hard_new"` // hard cases not in the set yet
	HardAll   int                   `json:"hard_all"`
}

// AssistLearnKPI is the week's totals over every store, with the week before.
type AssistLearnKPI struct {
	Learned     int            `json:"learned"`
	LearnedFAQ  int            `json:"learned_faq"`
	LearnedRule int            `json:"learned_rule"`
	Blocked     int            `json:"blocked"`
	BlockedWhy  map[string]int `json:"blocked_why"`
	Paused      int            `json:"paused"`
	PausedWhy   map[string]int `json:"paused_why"`
	Cases       int            `json:"cases"`
	Direct      int            `json:"direct"`
	Bad         int            `json:"bad"`
	PrevCases   int            `json:"prev_cases"`
	PrevDirect  int            `json:"prev_direct"`
	PrevBad     int            `json:"prev_bad"`
	Tokens      int64          `json:"tokens"`
	CostUSD     float64        `json:"cost_usd"`
}

// AssistLearnShop is one store's week.
type AssistLearnShop struct {
	BranchID   int64  `json:"branch_id"`
	Name       string `json:"name"`
	Merchant   string `json:"merchant"`
	Learned    int    `json:"learned"`
	Blocked    int    `json:"blocked"`
	Paused     int    `json:"paused"`
	Cases      int    `json:"cases"`
	Direct     int    `json:"direct"`
	PrevCases  int    `json:"prev_cases"`
	PrevDirect int    `json:"prev_direct"`
	Bad        int    `json:"bad"`
	// State is how its learning goes: ok, daily_max (learnt its day's
	// share), kb_full, review (the owner looks first), off (the store's
	// assistant is off), platform_off (learning is off for everyone).
	State string `json:"state"`
}

// AssistPlatformEvent is a line of the platform's log of learning.
type AssistPlatformEvent struct {
	AssistLearnEvent
	BranchID int64  `json:"branch_id"`
	Store    string `json:"store"`
	Merchant string `json:"merchant"`
}

// AssistLearnSwitches are the tab's switches.
type AssistLearnSwitches struct {
	Learn      bool `json:"learn"`
	Memory     bool `json:"memory"`
	Promote    bool `json:"promote"`
	DailyLearn int  `json:"daily_learn"` // every store's default
	EvalWeekly bool `json:"eval_weekly"`
}

// AdminAssistLearning is the tab: the last seven days, a page of stores
// (only one with branchID).
func (a *App) AdminAssistLearning(ctx context.Context, branchID int64, page Page) (*AssistLearning, error) {
	out := &AssistLearning{Days: 7, Shop: []AssistLearnShop{}, Recent: []AssistPlatformEvent{},
		KPI: AssistLearnKPI{BlockedWhy: map[string]int{}, PausedWhy: map[string]int{}}}
	since := time.Now().Add(-7 * 24 * time.Hour)
	k := &out.KPI
	rows, err := a.DB.Query(ctx, `SELECT kind, item_kind, reason, count(*) FROM assist_learn_events WHERE at >= $1
		AND kind IN ('learned','blocked','paused') GROUP BY 1, 2, 3`, since)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var kind, item, reason string
		var n int
		if err := rows.Scan(&kind, &item, &reason, &n); err != nil {
			rows.Close()
			return nil, err
		}
		switch kind {
		case "learned":
			k.Learned += n
			if item == "rule" {
				k.LearnedRule += n
			} else {
				k.LearnedFAQ += n
			}
		case "blocked":
			k.Blocked += n
			k.BlockedWhy[reason] += n
		case "paused":
			k.Paused += n
			k.PausedWhy[reason] += n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE started_at >= $1),
			count(*) FILTER (WHERE started_at >= $1 AND handoff_reason='' AND status IN ('answered','done')),
			count(*) FILTER (WHERE started_at >= $1 AND rating='bad'),
			count(*) FILTER (WHERE started_at < $1),
			count(*) FILTER (WHERE started_at < $1 AND handoff_reason='' AND status IN ('answered','done')),
			count(*) FILTER (WHERE started_at < $1 AND rating='bad')
		FROM assist_cases WHERE kind='store' AND started_at >= $1 - interval '7 days'`, since).
		Scan(&k.Cases, &k.Direct, &k.Bad, &k.PrevCases, &k.PrevDirect, &k.PrevBad); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0),
			COALESCE(sum(cost_usd), 0)::float8 FROM ai_calls WHERE feature IN `+assistFeatures+` AND step IN `+assistLearnSteps+`
		AND created_at >= $1`, since).Scan(&k.Tokens, &k.CostUSD); err != nil {
		return nil, err
	}
	// the stores with anything this week, the busiest first
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT branch_id FROM assist_learn_events WHERE at >= $1
		UNION SELECT branch_id FROM assist_cases WHERE kind='store' AND started_at >= $1) x WHERE $2 = 0 OR x.branch_id = $2`, since, branchID).
		Scan(&out.ShopTotal); err != nil {
		return nil, err
	}
	limit, offset := page.limitOffset()
	rows, err = a.DB.Query(ctx, `WITH ev AS (
			SELECT branch_id, count(*) FILTER (WHERE kind='learned') AS learned, count(*) FILTER (WHERE kind='blocked') AS blocked,
				count(*) FILTER (WHERE kind='paused') AS paused
			FROM assist_learn_events WHERE at >= $1 GROUP BY 1),
		cs AS (
			SELECT branch_id, count(*) FILTER (WHERE started_at >= $1) AS cases,
				count(*) FILTER (WHERE started_at >= $1 AND handoff_reason='' AND status IN ('answered','done')) AS direct,
				count(*) FILTER (WHERE started_at < $1) AS prev_cases,
				count(*) FILTER (WHERE started_at < $1 AND handoff_reason='' AND status IN ('answered','done')) AS prev_direct,
				count(*) FILTER (WHERE started_at >= $1 AND rating='bad') AS bad
			FROM assist_cases WHERE kind='store' AND started_at >= $1 - interval '7 days' GROUP BY 1),
		ids AS (SELECT branch_id FROM (SELECT branch_id FROM ev UNION SELECT branch_id FROM cs WHERE cases > 0) x WHERE $4 = 0 OR x.branch_id = $4)
		SELECT b.id, b.name, m.name, COALESCE(ev.learned, 0), COALESCE(ev.blocked, 0), COALESCE(ev.paused, 0), COALESCE(cs.cases, 0),
			COALESCE(cs.direct, 0), COALESCE(cs.prev_cases, 0), COALESCE(cs.prev_direct, 0), COALESCE(cs.bad, 0)
		FROM ids JOIN branches b ON b.id = ids.branch_id JOIN merchants m ON m.id = b.merchant_id
			LEFT JOIN ev ON ev.branch_id = b.id LEFT JOIN cs ON cs.branch_id = b.id
		ORDER BY COALESCE(cs.cases, 0) DESC, COALESCE(ev.learned, 0) DESC, b.id LIMIT $2 OFFSET $3`, since, limit, offset, branchID)
	if err != nil {
		return nil, err
	}
	if out.Shop, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssistLearnShop, error) {
		var s AssistLearnShop
		return s, r.Scan(&s.BranchID, &s.Name, &s.Merchant, &s.Learned, &s.Blocked, &s.Paused, &s.Cases, &s.Direct, &s.PrevCases,
			&s.PrevDirect, &s.Bad)
	}); err != nil {
		return nil, err
	}
	for i := range out.Shop {
		if out.Shop[i].State, err = a.learnState(ctx, out.Shop[i].BranchID); err != nil {
			return nil, err
		}
	}
	if out.Recent, err = a.platformEvents(ctx, 0, 20); err != nil {
		return nil, err
	}
	sw := &out.Switches
	sw.Learn, sw.Memory, sw.Promote = a.learnOn(), a.memoryOn(), a.promoteDefault()
	if d, err := kbDefaults(ctx, a.DB); err == nil {
		sw.DailyLearn = d.DailyLearn
	} else {
		return nil, err
	}
	if out.Eval, err = a.assistEvalState(ctx); err != nil {
		return nil, err
	}
	sw.EvalWeekly = out.Eval.Weekly
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE eval_case_id IS NULL), count(*) FROM assist_hard_cases`).
		Scan(&out.HardNew, &out.HardAll); err != nil {
		return nil, err
	}
	return out, nil
}

// learnState says how a store's learning goes now.
func (a *App) learnState(ctx context.Context, branchID int64) (string, error) {
	if !a.learnOn() {
		return "platform_off", nil
	}
	s, err := assistSettingsOf(ctx, a.DB, branchID)
	if err != nil {
		return "", err
	}
	if !s.Enabled {
		return "off", nil
	}
	stop, err := a.learnStopped(ctx, branchID)
	if err != nil || stop != "" {
		return stop, err
	}
	if s.LearnReview {
		return "review", nil
	}
	return "ok", nil
}

// platformEvents is the latest of the learning: every store's (branch 0)
// or one store's. The customer's words never show; what the staff taught does.
func (a *App) platformEvents(ctx context.Context, branchID int64, limit int) ([]AssistPlatformEvent, error) {
	rows, err := a.DB.Query(ctx, `SELECT e.id, e.kind, COALESCE(e.item_id, 0), e.item_kind, e.reason, e.question, e.answer, COALESCE(e.case_id, 0),
			COALESCE(NULLIF(su.display_name,''), su.username, ''), e.at, e.branch_id, b.name, m.name
		FROM assist_learn_events e JOIN branches b ON b.id = e.branch_id JOIN merchants m ON m.id = b.merchant_id
			LEFT JOIN users su ON su.id = e.staff_id
		WHERE ($1 = 0 OR e.branch_id = $1) AND e.kind IN ('learned','updated','blocked','paused','resumed','archived','stopped')
		ORDER BY e.id DESC LIMIT $2`, branchID, limit)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssistPlatformEvent, error) {
		var e AssistPlatformEvent
		err := r.Scan(&e.ID, &e.Kind, &e.ItemID, &e.ItemKind, &e.Reason, &e.Question, &e.Answer, &e.CaseID, &e.Staff, &e.At, &e.BranchID, &e.Store,
			&e.Merchant)
		// phone numbers, order numbers and e-mails never reach the platform's page
		e.Question, e.Answer = maskPII(e.Question, nil), maskPII(e.Answer, nil)
		e.Detail = []byte("{}")
		return e, err
	})
	if out == nil {
		out = []AssistPlatformEvent{}
	}
	return out, err
}

// AssistLearnStore is one store on the learning tab: its week so far, the
// state of its learning and knowledge, and its log.
type AssistLearnStore struct {
	BranchID int64                 `json:"branch_id"`
	Name     string                `json:"name"`
	Merchant string                `json:"merchant"`
	State    string                `json:"state"`
	Week     *AssistWeek           `json:"week"`
	Usage    *AssistKBUsage        `json:"usage"`
	Events   []AssistPlatformEvent `json:"events"`
}

// AdminAssistLearnStore is one store's learning, for the platform.
func (a *App) AdminAssistLearnStore(ctx context.Context, branchID int64) (*AssistLearnStore, error) {
	s := &AssistLearnStore{BranchID: branchID}
	if err := a.DB.QueryRow(ctx, `SELECT b.name, m.name FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`, branchID).
		Scan(&s.Name, &s.Merchant); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var err error
	if s.State, err = a.learnState(ctx, branchID); err != nil {
		return nil, err
	}
	monday, err := a.thisMonday(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if s.Week, err = a.weekStats(ctx, branchID, monday); err != nil {
		return nil, err
	}
	if s.Usage, err = kbUsage(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if s.Events, err = a.platformEvents(ctx, branchID, 50); err != nil {
		return nil, err
	}
	return s, nil
}

// ---- the platform's own night ----

// platformNight runs once a day after 03:00 in Manila (the platform's
// time): the support's memory keeps to its number of customers, the hard
// cases of the day are taken, and on Monday the evaluation runs.
func (a *App) platformNight(ctx context.Context) {
	loc, err := time.LoadLocation("Asia/Manila")
	if err != nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	if now.Hour() < 3 {
		return
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	// the platform's row of the limits marks the night it ran (one worker takes it)
	var last *time.Time
	err = a.DB.QueryRow(ctx, `WITH old AS (SELECT checked_on FROM assist_kb_limits WHERE branch_id=0 FOR UPDATE)
		UPDATE assist_kb_limits l SET checked_on=$1 FROM old WHERE l.branch_id=0 AND (old.checked_on IS NULL OR old.checked_on < $1)
		RETURNING old.checked_on`, day).Scan(&last)
	if isNoRows(err) {
		return
	}
	if err != nil {
		log.Printf("assist nightly: platform: %v", err)
		return
	}
	if err := a.memoryNight(ctx, 0); err != nil {
		log.Printf("assist nightly: support memory: %v", err)
	}
	since := time.Now().Add(-48 * time.Hour)
	if n, err := a.collectHardCases(ctx, since); err != nil {
		log.Printf("assist nightly: hard cases: %v", err)
	} else if n > 0 {
		log.Printf("assist nightly: %d new hard cases", n)
	}
	if now.Weekday() == time.Monday {
		if err := a.assistEvalWeekly(ctx); err != nil {
			log.Printf("assist nightly: weekly evaluation: %v", err)
		}
	}
}
