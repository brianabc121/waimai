package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// A store's knowledge (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7,
// docs/MESSAGE_ASSISTANT_COST_DESIGN.md §8): the questions and answers the
// owner wrote and the ones learnt from the staff, the staff's corrections
// ("rules": an answer without a question), a few samples of how the staff
// write, and the size limits the platform sets. assist_learn.go fills it,
// assist_compress.go keeps it small; this file is what reads it and what the
// owner may do with it (nothing of which they have to).

// The states of a piece of knowledge.
const (
	kbActive   = "active"
	kbWatch    = "watch"  // learnt: its first 14 days or 20 uses
	kbReview   = "review" // waits for the owner ("先给我看再用")
	kbPaused   = "paused"
	kbArchived = "archived"
)

// kbLive are the states the assistant answers from; kbCounted those the
// limits count.
const (
	kbLive    = `('active','watch')`
	kbCounted = `('active','watch','review')`
)

// kbTokensSQL estimates a piece's tokens the way kbTokens does: a quarter
// of a token for a Latin letter, one for a character of another script
// (taken as three bytes).
const kbTokensSQL = `(((char_length(%[1]s) - (octet_length(%[1]s) - char_length(%[1]s)) / 2) + 3) / 4 + (octet_length(%[1]s) - char_length(%[1]s)) / 2)`

func kbTokensOf(col string) string { return fmt.Sprintf(kbTokensSQL, col) }

// kbText is what of a row counts toward the knowledge's size.
const kbText = `(question || ' ' || answer || ' ' || array_to_string(variants, ' '))`

// kbTokens is kbTokensSQL in Go.
func kbTokens(s string) int {
	n := utf8.RuneCountInString(s)
	other := (len(s) - n) / 2
	return (n-other+3)/4 + other
}

// ---- the limits ----

// AssistKBLimits are the sizes a store's knowledge keeps to (cost design §8.2).
type AssistKBLimits struct {
	Preset         string `json:"preset"` // small, normal, large, custom
	MaxFAQs        int    `json:"max_faqs"`
	MaxTokens      int    `json:"max_tokens"`
	MaxAnswerChars int    `json:"max_answer_chars"`
	MaxRules       int    `json:"max_rules"`
	BriefTokens    int    `json:"brief_tokens"`
	MaxStyles      int    `json:"max_styles"`
	DailyLearn     int    `json:"daily_learn"`
	CompressAt     int    `json:"compress_at"`
	CompressTo     int    `json:"compress_to"`
	CompressManual bool   `json:"compress_manual"`
	// MemoryItems is what the assistant remembers of one customer at most
	// (and one summary); MaxPeople how many customers a store remembers
	// (cost design §8.4). The presets leave them as they are.
	MemoryItems int `json:"memory_items"`
	MaxPeople   int `json:"max_people"`
}

// kbPresets set the number of questions and the total; the rest stays.
var kbPresets = map[string][2]int{"small": {100, 10000}, "normal": {200, 20000}, "large": {500, 50000}}

var kbDefaultLimits = AssistKBLimits{Preset: "normal", MaxFAQs: 200, MaxTokens: 20000, MaxAnswerChars: 200, MaxRules: 30,
	BriefTokens: 1500, MaxStyles: 5, DailyLearn: 20, CompressAt: 80, CompressTo: 60, MemoryItems: 20, MaxPeople: 500}

const kbLimitCols = `preset, max_faqs, max_tokens, max_answer_chars, max_rules, brief_tokens, max_styles, daily_learn, compress_at,
	compress_to, compress_manual, memory_items, max_people`

// kbRow is a row of assist_kb_limits: nil is "as the platform's".
type kbRow struct {
	preset                                                   string
	faqs, tokens, chars, rules, brief, styles, daily, at, to *int
	memItems, people                                         *int
	manual                                                   *bool
	fullSince                                                *time.Time
	updatedBy                                                *int64
	updatedAt                                                time.Time
	found                                                    bool
}

func readKBRow(ctx context.Context, q Querier, branchID int64) (kbRow, error) {
	var r kbRow
	err := q.QueryRow(ctx, `SELECT `+kbLimitCols+`, full_since, updated_by, updated_at FROM assist_kb_limits WHERE branch_id=$1`, branchID).
		Scan(&r.preset, &r.faqs, &r.tokens, &r.chars, &r.rules, &r.brief, &r.styles, &r.daily, &r.at, &r.to, &r.manual, &r.memItems, &r.people,
			&r.fullSince, &r.updatedBy, &r.updatedAt)
	if isNoRows(err) {
		return r, nil
	}
	r.found = err == nil
	return r, err
}

func (r kbRow) over(l AssistKBLimits) AssistKBLimits {
	set := func(dst *int, v *int) {
		if v != nil {
			*dst = *v
		}
	}
	set(&l.MaxFAQs, r.faqs)
	set(&l.MaxTokens, r.tokens)
	set(&l.MaxAnswerChars, r.chars)
	set(&l.MaxRules, r.rules)
	set(&l.BriefTokens, r.brief)
	set(&l.MaxStyles, r.styles)
	set(&l.DailyLearn, r.daily)
	set(&l.CompressAt, r.at)
	set(&l.CompressTo, r.to)
	set(&l.MemoryItems, r.memItems)
	set(&l.MaxPeople, r.people)
	if r.manual != nil {
		l.CompressManual = *r.manual
	}
	if r.preset != "" {
		l.Preset = r.preset
	}
	return l
}

// kbDefaults are the platform's limits.
func kbDefaults(ctx context.Context, q Querier) (AssistKBLimits, error) {
	r, err := readKBRow(ctx, q, 0)
	if err != nil {
		return kbDefaultLimits, err
	}
	return r.over(kbDefaultLimits), nil
}

// kbLimits are a store's limits: its own over the platform's.
func kbLimits(ctx context.Context, q Querier, branchID int64) (AssistKBLimits, error) {
	l, err := kbDefaults(ctx, q)
	if err != nil {
		return l, err
	}
	r, err := readKBRow(ctx, q, branchID)
	if err != nil || !r.found {
		return l, err
	}
	return r.over(l), nil
}

func (l *AssistKBLimits) check() error {
	in := func(v, lo, hi int, what string) error {
		if v < lo || v > hi {
			return ErrValidation(fmt.Sprintf("%s must be from %d to %d", what, lo, hi))
		}
		return nil
	}
	for _, c := range []error{
		in(l.MaxFAQs, 10, 5000, "max_faqs"), in(l.MaxTokens, 1000, 1_000_000, "max_tokens"),
		in(l.MaxAnswerChars, 50, 1000, "max_answer_chars"), in(l.MaxRules, 0, 500, "max_rules"),
		in(l.BriefTokens, 300, 10000, "brief_tokens"), in(l.MaxStyles, 0, 20, "max_styles"), in(l.DailyLearn, 0, 500, "daily_learn"),
		in(l.CompressAt, 50, 100, "compress_at"), in(l.CompressTo, 20, 95, "compress_to"),
		in(l.MemoryItems, 0, 100, "memory_items"), in(l.MaxPeople, 0, 100000, "max_people"),
	} {
		if c != nil {
			return c
		}
	}
	if l.CompressTo >= l.CompressAt {
		return ErrValidation("compress_to must be below compress_at")
	}
	switch l.Preset {
	case "small", "normal", "large", "custom":
	default:
		l.Preset = "custom"
	}
	if p, ok := kbPresets[l.Preset]; ok && (p[0] != l.MaxFAQs || p[1] != l.MaxTokens) {
		l.Preset = "custom"
	}
	return nil
}

// AdminSaveKBDefaults saves the platform's limits.
func (a *App) AdminSaveKBDefaults(ctx context.Context, actor AdminActor, l AssistKBLimits) (*AssistKBLimits, error) {
	if err := l.check(); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO assist_kb_limits (branch_id, `+kbLimitCols+`, updated_by, updated_at)
				VALUES (0,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$13,$14,$12, now())
			ON CONFLICT (branch_id) DO UPDATE SET preset=$1, max_faqs=$2, max_tokens=$3, max_answer_chars=$4, max_rules=$5, brief_tokens=$6,
				max_styles=$7, daily_learn=$8, compress_at=$9, compress_to=$10, compress_manual=$11, memory_items=$13, max_people=$14,
				updated_by=$12, updated_at=now()`,
			l.Preset, l.MaxFAQs, l.MaxTokens, l.MaxAnswerChars, l.MaxRules, l.BriefTokens, l.MaxStyles, l.DailyLearn, l.CompressAt, l.CompressTo,
			l.CompressManual, actor.ID, l.MemoryItems, l.MaxPeople); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "assist.kb_limits", "", 0, l)
	})
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// KBStoreLimitsIn is one store's limits from the platform's page: Reset
// takes the store back to the platform's.
type KBStoreLimitsIn struct {
	AssistKBLimits
	Reset bool `json:"reset"`
}

// AdminSaveKBStore saves one store's limits (only what differs from the
// platform's is kept, so a later change of the default still reaches it).
func (a *App) AdminSaveKBStore(ctx context.Context, actor AdminActor, branchID int64, in KBStoreLimitsIn) (*AssistKBLimits, error) {
	if _, err := a.BranchByID(ctx, branchID); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if in.Reset {
			if _, err := tx.Exec(ctx, `UPDATE assist_kb_limits SET preset='', max_faqs=NULL, max_tokens=NULL, max_answer_chars=NULL,
					max_rules=NULL, brief_tokens=NULL, max_styles=NULL, daily_learn=NULL, compress_at=NULL, compress_to=NULL,
					compress_manual=NULL, memory_items=NULL, max_people=NULL, updated_by=$2, updated_at=now() WHERE branch_id=$1`, branchID, actor.ID); err != nil {
				return err
			}
			return adminAudit(ctx, tx, actor, "assist.kb_limits", "branch", branchID, map[string]any{"reset": true})
		}
		l := in.AssistKBLimits
		if err := l.check(); err != nil {
			return err
		}
		d, err := kbDefaults(ctx, tx)
		if err != nil {
			return err
		}
		own := func(v, def int) *int {
			if v == def {
				return nil
			}
			return &v
		}
		var manual *bool
		if l.CompressManual != d.CompressManual {
			manual = &l.CompressManual
		}
		if _, err := tx.Exec(ctx, `INSERT INTO assist_kb_limits (branch_id, `+kbLimitCols+`, updated_by, updated_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$14,$15,$13, now())
			ON CONFLICT (branch_id) DO UPDATE SET preset=$2, max_faqs=$3, max_tokens=$4, max_answer_chars=$5, max_rules=$6, brief_tokens=$7,
				max_styles=$8, daily_learn=$9, compress_at=$10, compress_to=$11, compress_manual=$12, memory_items=$14, max_people=$15,
				updated_by=$13, updated_at=now()`,
			branchID, l.Preset, own(l.MaxFAQs, d.MaxFAQs), own(l.MaxTokens, d.MaxTokens), own(l.MaxAnswerChars, d.MaxAnswerChars),
			own(l.MaxRules, d.MaxRules), own(l.BriefTokens, d.BriefTokens), own(l.MaxStyles, d.MaxStyles), own(l.DailyLearn, d.DailyLearn),
			own(l.CompressAt, d.CompressAt), own(l.CompressTo, d.CompressTo), manual, actor.ID, own(l.MemoryItems, d.MemoryItems),
			own(l.MaxPeople, d.MaxPeople)); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "assist.kb_limits", "branch", branchID, l)
	})
	if err != nil {
		return nil, err
	}
	l, err := kbLimits(ctx, a.DB, branchID)
	return &l, err
}

// ---- how full it is ----

// AssistKBUsage is how much of its limits a store's knowledge uses.
type AssistKBUsage struct {
	FAQs    int `json:"faqs"`
	Manual  int `json:"manual"`
	Learned int `json:"learned"`
	Rules   int `json:"rules"`
	Tokens  int `json:"tokens"`
	Styles  int `json:"styles"`
	// Pct is the fullest of questions, total and rules, in percent.
	Pct    int            `json:"pct"`
	Limits AssistKBLimits `json:"limits"`
	// Full: still over a limit after compressing, so nothing new is learnt.
	Full      bool       `json:"full"`
	FullSince *time.Time `json:"full_since"`
	// People: the customers the store remembers; PeopleDropped: how many
	// were forgotten in the last 7 days because it was full (a count only).
	People        int `json:"people"`
	PeopleDropped int `json:"people_dropped"`
}

func kbUsage(ctx context.Context, q Querier, branchID int64) (*AssistKBUsage, error) {
	u := &AssistKBUsage{}
	var err error
	if u.Limits, err = kbLimits(ctx, q, branchID); err != nil {
		return nil, err
	}
	err = q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind='faq'), count(*) FILTER (WHERE kind='faq' AND origin='manual'),
			count(*) FILTER (WHERE kind='rule'), COALESCE(sum(`+kbTokensOf(kbText)+`), 0)::int,
			(SELECT count(*) FROM assist_styles WHERE branch_id=$1), (SELECT full_since FROM assist_kb_limits WHERE branch_id=$1),
			(SELECT count(*) FROM assist_memory_people WHERE scope=$1),
			(SELECT COALESCE(sum(n), 0) FROM assist_memory_drops WHERE scope=$1 AND day > current_date - 7)::int
		FROM assist_faqs WHERE branch_id=$1 AND status IN `+kbCounted, branchID).Scan(&u.FAQs, &u.Manual, &u.Rules, &u.Tokens, &u.Styles, &u.FullSince,
		&u.People, &u.PeopleDropped)
	if err != nil {
		return nil, err
	}
	u.Learned = u.FAQs - u.Manual
	// full: still over a limit after the last compression (raising the limit
	// lets it learn again at once)
	u.Full = u.FullSince != nil && u.over()
	u.Pct = u.Limits.pct(u.FAQs, u.Tokens, u.Rules)
	return u, nil
}

func (l AssistKBLimits) pct(faqs, tokens, rules int) int {
	p := 0
	for _, f := range [][2]int{{faqs, l.MaxFAQs}, {tokens, l.MaxTokens}, {rules, l.MaxRules}} {
		if f[1] > 0 {
			p = max(p, f[0]*100/f[1])
		}
	}
	return p
}

// ---- the pieces ----

// AssistKBItem is one piece of a store's knowledge as its page shows it.
type AssistKBItem struct {
	ID           int64           `json:"id"`
	Kind         string          `json:"kind"` // faq, rule
	Question     string          `json:"question"`
	Answer       string          `json:"answer"`
	Variants     []string        `json:"variants"`
	Origin       string          `json:"origin"` // manual, learned, corrected
	Status       string          `json:"status"`
	PausedReason string          `json:"paused_reason"`
	PausedAt     *time.Time      `json:"paused_at"`
	BrandID      int64           `json:"brand_id"`
	SourceCase   int64           `json:"source_case"`
	CustomerID   int64           `json:"customer_id"` // whose conversation it was learnt in, for "看会话"
	TaughtBy     string          `json:"taught_by"`
	Checks       json.RawMessage `json:"checks"`
	WatchUntil   *time.Time      `json:"watch_until"`
	UsedCount    int             `json:"used_count"`
	UsedWeek     int             `json:"used_week"`
	LastUsedAt   *time.Time      `json:"last_used_at"`
	CanUndo      bool            `json:"can_undo"`
	Sort         int             `json:"sort"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

const kbItemCols = `f.id, f.kind, f.question, f.answer, f.variants, f.origin, f.status, f.paused_reason, f.paused_at, COALESCE(f.brand_id, 0),
	COALESCE(f.source_case_id, 0), COALESCE(c.customer_id, 0), COALESCE(NULLIF(u.display_name,''), u.username, ''), f.checks, f.watch_until,
	f.used_count, (SELECT count(*) FROM assist_cases uc WHERE uc.kind='store' AND uc.branch_id=f.branch_id AND f.id = ANY(uc.kb_used)
		AND uc.started_at > now() - interval '7 days')::int,
	f.last_used_at, f.prev IS NOT NULL AND f.updated_at > now() - interval '30 days' OR (f.origin <> 'manual' AND f.created_at > now() - interval '30 days'),
	f.sort, f.created_at, f.updated_at`

const kbItemFrom = ` FROM assist_faqs f LEFT JOIN assist_cases c ON c.id = f.source_case_id LEFT JOIN users u ON u.id = f.taught_by`

func scanKBItem(r pgx.CollectableRow) (AssistKBItem, error) {
	var it AssistKBItem
	err := r.Scan(&it.ID, &it.Kind, &it.Question, &it.Answer, &it.Variants, &it.Origin, &it.Status, &it.PausedReason, &it.PausedAt, &it.BrandID,
		&it.SourceCase, &it.CustomerID, &it.TaughtBy, &it.Checks, &it.WatchUntil, &it.UsedCount, &it.UsedWeek, &it.LastUsedAt, &it.CanUndo,
		&it.Sort, &it.CreatedAt, &it.UpdatedAt)
	if it.Variants == nil {
		it.Variants = []string{}
	}
	return it, err
}

func (a *App) kbItems(ctx context.Context, where string, args ...any) ([]AssistKBItem, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+kbItemCols+kbItemFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanKBItem)
}

// AssistLearnEvent is one line of the knowledge's timeline.
type AssistLearnEvent struct {
	ID         int64           `json:"id"`
	Kind       string          `json:"kind"`
	ItemID     int64           `json:"item_id"`
	ItemKind   string          `json:"item_kind"`
	Reason     string          `json:"reason"`
	Question   string          `json:"question"`
	Answer     string          `json:"answer"`
	CaseID     int64           `json:"case_id"`
	CustomerID int64           `json:"customer_id"`
	Staff      string          `json:"staff"`
	Actor      string          `json:"actor"`
	Detail     json.RawMessage `json:"detail"`
	At         time.Time       `json:"at"`
	// the piece as it is now, when it still is
	Status  string `json:"status"`
	CanUndo bool   `json:"can_undo"`
}

func (a *App) kbEvents(ctx context.Context, branchID int64, where string, limit int, args ...any) ([]AssistLearnEvent, error) {
	args = append([]any{branchID}, args...)
	rows, err := a.DB.Query(ctx, `SELECT e.id, e.kind, COALESCE(e.item_id, 0), e.item_kind, e.reason, e.question, e.answer, COALESCE(e.case_id, 0),
			COALESCE(c.customer_id, 0), COALESCE(NULLIF(su.display_name,''), su.username, ''), COALESCE(NULLIF(au.display_name,''), au.username, ''),
			e.detail, e.at, COALESCE(f.status, ''),
			COALESCE(f.prev IS NOT NULL AND f.updated_at > now() - interval '30 days' OR (f.origin <> 'manual' AND f.created_at > now() - interval '30 days'), false)
		FROM assist_learn_events e LEFT JOIN assist_cases c ON c.id = e.case_id LEFT JOIN users su ON su.id = e.staff_id
			LEFT JOIN users au ON au.id = e.actor_id LEFT JOIN assist_faqs f ON f.id = e.item_id
		WHERE e.branch_id=$1 `+where+fmt.Sprintf(` ORDER BY e.id DESC LIMIT %d`, limit), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssistLearnEvent, error) {
		var e AssistLearnEvent
		return e, r.Scan(&e.ID, &e.Kind, &e.ItemID, &e.ItemKind, &e.Reason, &e.Question, &e.Answer, &e.CaseID, &e.CustomerID, &e.Staff, &e.Actor,
			&e.Detail, &e.At, &e.Status, &e.CanUndo)
	})
}

// learnEvent puts one change down on the timeline.
type learnEvent struct {
	BranchID, BrandID, ItemID, CaseID, StaffID, ActorID int64
	Kind, ItemKind, Reason, Question, Answer            string
	MsgIDs                                              []int64
	Detail                                              any
}

func addLearnEvent(ctx context.Context, q Querier, e learnEvent) error {
	if e.ItemKind == "" {
		e.ItemKind = "faq"
	}
	if e.Detail == nil {
		e.Detail = map[string]any{}
	}
	if e.MsgIDs == nil {
		e.MsgIDs = []int64{}
	}
	_, err := q.Exec(ctx, `INSERT INTO assist_learn_events (branch_id, brand_id, kind, item_id, item_kind, reason, question, answer, case_id,
			msg_ids, staff_id, actor_id, detail) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		e.BranchID, nullID(e.BrandID), e.Kind, nullID(e.ItemID), e.ItemKind, e.Reason, cutText(e.Question, 1000), cutText(e.Answer, 2000),
		nullID(e.CaseID), e.MsgIDs, nullID(e.StaffID), nullID(e.ActorID), jsonOf(e.Detail))
	return err
}

// AssistStyle is a sample of how the staff write.
type AssistStyle struct {
	ID    int64     `json:"id"`
	Text  string    `json:"text"`
	Staff string    `json:"staff"`
	At    time.Time `json:"at"`
}

func (a *App) kbStyles(ctx context.Context, branchID int64, n int) ([]AssistStyle, error) {
	rows, err := a.DB.Query(ctx, `SELECT s.id, s.text, COALESCE(NULLIF(u.display_name,''), u.username, ''), s.at
		FROM assist_styles s LEFT JOIN users u ON u.id = s.staff_id WHERE s.branch_id=$1 ORDER BY s.id DESC LIMIT $2`, branchID, n)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssistStyle, error) {
		var s AssistStyle
		return s, r.Scan(&s.ID, &s.Text, &s.Staff, &s.At)
	})
}

// AssistKnowledge is the knowledge tab of a store's assistant page.
type AssistKnowledge struct {
	Items  []AssistKBItem     `json:"items"`
	Events []AssistLearnEvent `json:"events"`
	Styles []AssistStyle      `json:"styles"`
	Usage  *AssistKBUsage     `json:"usage"`
	Runs   []AssistKBRun      `json:"runs"`
	// Week counts this week's changes; Blocked why things were not learnt.
	Week struct {
		Learned int            `json:"learned"`
		Updated int            `json:"updated"`
		Paused  int            `json:"paused"`
		Blocked int            `json:"blocked"`
		Reasons map[string]int `json:"reasons"`
	} `json:"week"`
	LearnOn bool `json:"learn_on"`
	// HQ: the head office's questions, read as well and not the store's to
	// change (docs/CHAIN_DESIGN.md §24.21)
	HQ     []AssistFAQ `json:"hq"`
	Review bool        `json:"review"`
}

// AssistKnowledgeOf reads a store's knowledge tab.
func (a *App) AssistKnowledgeOf(ctx context.Context, branchID int64) (*AssistKnowledge, error) {
	k := &AssistKnowledge{LearnOn: a.learnOn()}
	var err error
	if k.HQ, err = storeHQFAQs(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if k.Items, err = a.kbItems(ctx, `f.branch_id=$1 ORDER BY f.kind, CASE f.status WHEN 'review' THEN 0 WHEN 'watch' THEN 1
			WHEN 'active' THEN 2 WHEN 'paused' THEN 3 ELSE 4 END, f.sort, f.id DESC`, branchID); err != nil {
		return nil, err
	}
	// the day's stop is the platform's to see (cost design §8.3: the owner is not told)
	if k.Events, err = a.kbEvents(ctx, branchID, `AND e.kind <> 'stopped'`, 60); err != nil {
		return nil, err
	}
	if k.Usage, err = kbUsage(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if k.Styles, err = a.kbStyles(ctx, branchID, max(k.Usage.Limits.MaxStyles, 1)); err != nil {
		return nil, err
	}
	if k.Runs, err = a.kbRuns(ctx, `r.branch_id=$1`, 5, branchID); err != nil {
		return nil, err
	}
	s, err := assistSettingsOf(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	k.Review = s.LearnReview
	k.Week.Reasons = map[string]int{}
	rows, err := a.DB.Query(ctx, `SELECT kind, reason, count(*) FROM assist_learn_events WHERE branch_id=$1 AND at > now() - interval '7 days'
		AND kind IN ('learned','updated','paused','blocked') GROUP BY kind, reason`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, reason string
		var n int
		if err := rows.Scan(&kind, &reason, &n); err != nil {
			return nil, err
		}
		switch kind {
		case "learned":
			k.Week.Learned += n
		case "updated":
			k.Week.Updated += n
		case "paused":
			k.Week.Paused += n
		case "blocked":
			k.Week.Blocked += n
			k.Week.Reasons[reason] += n
		}
	}
	return k, rows.Err()
}

// ---- what the owner may do ----

// KBAction is what the owner chose on a piece: edit (with the new words),
// pause, resume, undo, delete; adopt and reject one that waits for them.
type KBAction struct {
	Do       string `json:"do"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// kbPrev is a piece as it was, for undo.
type kbPrev struct {
	Question     string    `json:"question"`
	Answer       string    `json:"answer"`
	Origin       string    `json:"origin"`
	Status       string    `json:"status"`
	PausedReason string    `json:"paused_reason"`
	TaughtBy     *int64    `json:"taught_by"`
	At           time.Time `json:"at"`
}

// kbPrevOf reads a piece's prev; nil when it has none.
func kbPrevOf(raw []byte) *kbPrev {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	p := &kbPrev{}
	if json.Unmarshal(raw, p) != nil {
		return nil
	}
	return p
}

// ActOnKB does what the owner chose; it is written in the audit log too.
func (a *App) ActOnKB(ctx context.Context, branchID, id, userID int64, in KBAction) (*AssistKBItem, error) {
	deleted := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var kind, q, ans, origin, status, reason string
		var taught *int64
		var brand int64
		var prev []byte
		var createdAt time.Time
		var watch *time.Time
		err := tx.QueryRow(ctx, `SELECT kind, question, answer, origin, status, paused_reason, taught_by, COALESCE(brand_id,0), prev, created_at,
				watch_until FROM assist_faqs WHERE id=$1 AND branch_id=$2 FOR UPDATE`, id, branchID).
			Scan(&kind, &q, &ans, &origin, &status, &reason, &taught, &brand, &prev, &createdAt, &watch)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		ev := learnEvent{BranchID: branchID, BrandID: brand, ItemID: id, ItemKind: kind, ActorID: userID, Question: q, Answer: ans}
		save := jsonOf(kbPrev{Question: q, Answer: ans, Origin: origin, Status: status, PausedReason: reason, TaughtBy: taught, At: time.Now()})
		live := kbActive
		if watch != nil && watch.After(time.Now()) {
			live = kbWatch
		}
		switch in.Do {
		case "edit":
			nq, na := strings.TrimSpace(in.Question), strings.TrimSpace(in.Answer)
			if kind == "rule" {
				nq = ""
			}
			if (kind == "faq" && (nq == "" || utf8.RuneCountInString(nq) > 200)) || na == "" || utf8.RuneCountInString(na) > 1000 {
				return ErrValidation("a question has 1 to 200 characters and its answer 1 to 1000")
			}
			// the owner's words are the owner's: learning never changes them
			_, err = tx.Exec(ctx, `UPDATE assist_faqs SET question=$2, answer=$3, origin='manual', prev=$4, updated_by=$5, updated_at=now(),
					status = CASE WHEN status IN ('review','watch') THEN 'active' ELSE status END
				WHERE id=$1`, id, nq, na, save, userID)
			ev.Kind, ev.Question, ev.Answer = "edited", nq, na
		case "pause":
			if status == kbPaused || status == kbArchived {
				return Err(http.StatusConflict, "KB_STATE", "it is not in use")
			}
			_, err = tx.Exec(ctx, `UPDATE assist_faqs SET status='paused', paused_reason='owner', paused_at=now(), prev=$2, updated_by=$3,
				updated_at=now() WHERE id=$1`, id, save, userID)
			ev.Kind, ev.Reason = "paused", "owner"
		case "resume":
			if status != kbPaused && status != kbArchived {
				return Err(http.StatusConflict, "KB_STATE", "it is in use")
			}
			_, err = tx.Exec(ctx, `UPDATE assist_faqs SET status=$2, paused_reason='', paused_at=NULL, prev=$3, updated_by=$4, updated_at=now()
				WHERE id=$1`, id, live, save, userID)
			ev.Kind = "resumed"
		case "adopt":
			if status != kbReview {
				return Err(http.StatusConflict, "KB_STATE", "it is not waiting")
			}
			_, err = tx.Exec(ctx, `UPDATE assist_faqs SET status='watch', watch_until=now() + make_interval(days => $2), updated_by=$3,
				updated_at=now() WHERE id=$1`, id, learnWatchDays, userID)
			ev.Kind = "adopted"
		case "reject", "delete":
			if in.Do == "reject" && status != kbReview {
				return Err(http.StatusConflict, "KB_STATE", "it is not waiting")
			}
			ev.Kind = map[string]string{"reject": "rejected", "delete": "deleted"}[in.Do]
			// an answer in use that the learning wanted to change: rejecting
			// the change keeps the answer as it was (review 5b80f72 B22b-18)
			if p := kbPrevOf(prev); in.Do == "reject" && p != nil {
				_, err = tx.Exec(ctx, `UPDATE assist_faqs SET question=$2, answer=$3, origin=$4, status=$5, paused_reason=$6,
						paused_at = CASE WHEN $5 IN ('paused','archived') THEN now() END, taught_by=$7, prev=NULL, updated_by=$8, updated_at=now()
					WHERE id=$1`, id, p.Question, p.Answer, p.Origin, p.Status, p.PausedReason, p.TaughtBy, userID)
				ev.Question, ev.Answer = p.Question, p.Answer
				break
			}
			_, err = tx.Exec(ctx, `DELETE FROM assist_faqs WHERE id=$1`, id)
			deleted = true
		case "undo":
			p := kbPrevOf(prev)
			switch {
			case p != nil && time.Since(p.At) < learnUndoDays*24*time.Hour:
				_, err = tx.Exec(ctx, `UPDATE assist_faqs SET question=$2, answer=$3, origin=$4, status=$5, paused_reason=$6,
						paused_at = CASE WHEN $5 IN ('paused','archived') THEN now() END, taught_by=$7, prev=NULL, updated_by=$8, updated_at=now()
					WHERE id=$1`, id, p.Question, p.Answer, p.Origin, p.Status, p.PausedReason, p.TaughtBy, userID)
				ev.Question, ev.Answer = p.Question, p.Answer
			case origin != "manual" && time.Since(createdAt) < learnUndoDays*24*time.Hour:
				// newly learnt: undoing it is not knowing it; the question goes to the staff again
				_, err = tx.Exec(ctx, `DELETE FROM assist_faqs WHERE id=$1`, id)
				deleted = true
			default:
				return Err(http.StatusConflict, "KB_UNDO", "nothing to undo")
			}
			ev.Kind = "undone"
		default:
			return ErrValidation("do must be edit, pause, resume, undo, delete, adopt or reject")
		}
		if err != nil {
			return err
		}
		if err := addLearnEvent(ctx, tx, ev); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "assist.kb."+in.Do, map[string]any{"id": id, "kind": kind})
	})
	if err != nil || deleted {
		return nil, err
	}
	items, err := a.kbItems(ctx, `f.id=$1`, id)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// ---- what a reply reads ----

// kbPiece is a piece of knowledge the reply may use.
type kbPiece struct {
	id       int64
	kind     string
	q, a     string
	variants []string
	origin   string
	used     int
	taughtBy string
	at       time.Time
}

// assistKB reads what the assistant answers from: the store's live
// questions and rules for the brand the customer wrote to and its head
// office's questions (总部通用问答, docs/CHAIN_DESIGN.md §24.21), or the
// platform's questions (branchID 0).
func (a *App) assistKB(ctx context.Context, branchID, brandID int64) ([]kbPiece, error) {
	where, args := `f.branch_id IS NULL AND f.merchant_id IS NULL AND f.kind='faq'`, []any{}
	if branchID != 0 {
		where, args = `(f.branch_id=$1 AND f.status IN `+kbLive+` AND (f.brand_id IS NULL OR f.brand_id=$2))
			OR f.merchant_id = (SELECT merchant_id FROM branches WHERE id=$1)`, []any{branchID, brandID}
	}
	rows, err := a.DB.Query(ctx, `SELECT f.id, f.kind, f.question, f.answer, f.variants, f.origin, f.used_count,
			COALESCE(NULLIF(u.display_name,''), u.username, ''), COALESCE(f.created_at, f.updated_at)
		FROM assist_faqs f LEFT JOIN users u ON u.id = f.taught_by WHERE `+where+` ORDER BY f.sort, f.id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (kbPiece, error) {
		var p kbPiece
		return p, r.Scan(&p.id, &p.kind, &p.q, &p.a, &p.variants, &p.origin, &p.used, &p.taughtBy, &p.at)
	})
}

// kbScore is how close a question (or one of its other wordings) is to the
// customer's words.
func kbScore(p kbPiece, text map[string]bool) float64 {
	s := faqScore(p.q, text)
	for _, v := range p.variants {
		s = max(s, faqScore(v, text))
	}
	return s
}

// noteScore is how close a correction is to the customer's words: the
// share of its words they used, or of theirs it has (a correction is often
// longer than the question).
func noteScore(note string, text map[string]bool) float64 {
	s := faqScore(note, text)
	if len(text) == 0 {
		return s
	}
	nt, n := faqTokens(note), 0
	for t := range text {
		if nt[t] {
			n++
		}
	}
	return max(s, float64(n)/float64(len(text)))
}

// assistRuleNote is a staff correction as the reply's model reads it.
type assistRuleNote struct {
	Note string `json:"note"`

	id int64
}

// pickRules are the corrections a reply reads: the most used few in the
// store's brief, and the ones close to what the customer wrote.
func pickRules(all []kbPiece, text map[string]bool, brief int) (top, near []assistRuleNote) {
	rules := slices.DeleteFunc(slices.Clone(all), func(p kbPiece) bool { return p.kind != "rule" })
	slices.SortStableFunc(rules, func(x, y kbPiece) int { return y.used - x.used })
	for i, r := range rules {
		if i < brief {
			top = append(top, assistRuleNote{Note: r.a, id: r.id})
		} else if noteScore(r.a, text) >= 0.2 && len(near) < 3 {
			near = append(near, assistRuleNote{Note: r.a, id: r.id})
		}
	}
	return top, near
}

// AssistKBSource is where a piece the assistant used came from, for the line
// under its message on the desk: "学到的 · 小林 11-28 的回复".
type AssistKBSource struct {
	ID       int64     `json:"id"`
	Origin   string    `json:"origin"`
	TaughtBy string    `json:"taught_by"`
	At       time.Time `json:"at"`
	Question string    `json:"question"`
}

// KBSources reads them for the desk.
func (a *App) KBSources(ctx context.Context, branchID int64, ids []int64) (map[string]AssistKBSource, error) {
	out := map[string]AssistKBSource{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT f.id, f.origin, COALESCE(NULLIF(u.display_name,''), u.username, ''), f.created_at, f.question
		FROM assist_faqs f LEFT JOIN users u ON u.id = f.taught_by WHERE f.branch_id=$1 AND f.id = ANY($2::bigint[]) AND f.origin <> 'manual'`,
		branchID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s AssistKBSource
		if err := rows.Scan(&s.ID, &s.Origin, &s.TaughtBy, &s.At, &s.Question); err != nil {
			return nil, err
		}
		out[fmt.Sprint(s.ID)] = s
	}
	return out, rows.Err()
}

// ---- the platform's "知识库上限" tab ----

// AdminKBStore is one store's line on the platform's limits tab.
type AdminKBStore struct {
	BranchID     int64          `json:"branch_id"`
	Branch       string         `json:"branch"`
	Merchant     string         `json:"merchant"`
	Usage        *AssistKBUsage `json:"usage"`
	Own          bool           `json:"own"` // the store has limits of its own
	LastRun      *time.Time     `json:"last_run"`
	State        string         `json:"state"` // ok, near (compressed tonight), full (learns nothing new)
	LearnedToday int            `json:"learned_today"`
	DailyStopped bool           `json:"daily_stopped"`
}

// AdminKBLimitsView is the tab: the platform's limits and every store that
// has knowledge or used the assistant lately.
type AdminKBLimitsView struct {
	Defaults AssistKBLimits    `json:"defaults"`
	Presets  map[string][2]int `json:"presets"`
	Stores   []AdminKBStore    `json:"stores"`
}

func (a *App) AdminKBLimits(ctx context.Context) (*AdminKBLimitsView, error) {
	d, err := kbDefaults(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &AdminKBLimitsView{Defaults: d, Presets: kbPresets, Stores: []AdminKBStore{}}
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.name, m.name, (SELECT max(started_at) FROM assist_kb_runs r WHERE r.branch_id=b.id)
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE EXISTS (SELECT 1 FROM assist_faqs f WHERE f.branch_id=b.id) OR EXISTS (SELECT 1 FROM assist_settings s WHERE s.branch_id=b.id)
		   OR EXISTS (SELECT 1 FROM assist_kb_limits l WHERE l.branch_id=b.id AND l.preset <> '')
		ORDER BY b.id LIMIT 300`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminKBStore, error) {
		var s AdminKBStore
		return s, r.Scan(&s.BranchID, &s.Branch, &s.Merchant, &s.LastRun)
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		s := &list[i]
		if s.Usage, err = kbUsage(ctx, a.DB, s.BranchID); err != nil {
			return nil, err
		}
		r, err := readKBRow(ctx, a.DB, s.BranchID)
		if err != nil {
			return nil, err
		}
		s.Own = r.preset != "" || r.faqs != nil || r.tokens != nil || r.chars != nil || r.rules != nil || r.brief != nil || r.styles != nil ||
			r.daily != nil || r.at != nil || r.to != nil || r.manual != nil || r.memItems != nil || r.people != nil
		if s.LearnedToday, err = a.learntToday(ctx, a.DB, s.BranchID); err != nil {
			return nil, err
		}
		s.DailyStopped = s.LearnedToday >= s.Usage.Limits.DailyLearn
		switch {
		case s.Usage.Full:
			s.State = "full"
		case s.Usage.Pct >= s.Usage.Limits.CompressAt:
			s.State = "near"
		default:
			s.State = "ok"
		}
	}
	out.Stores = list
	return out, nil
}
