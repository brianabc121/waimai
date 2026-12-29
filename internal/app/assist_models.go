package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Which model does each step of the message assistant
// (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5): the platform's administrators
// choose them freely on the "models" tab, from the built-in Claude models,
// the relay's list or a typed name. Every save is a version; the newest is
// in use and any older one can be put back. Whatever the models, the code's
// checks run the same (§5.3).

// AssistStep is the model of one step.
type AssistStep struct {
	Model string `json:"model"`
	// Effort is low, medium, high or "" (the model's own); only the
	// Anthropic format takes it.
	Effort string `json:"effort"`
	MaxOut int    `json:"max_out"`
	// Batch: the step runs at night in a batch, at half price (learning,
	// memory, trial answers, upkeep).
	Batch bool `json:"batch,omitempty"`
}

// AssistModels is the whole set (§5.1).
type AssistModels struct {
	Route AssistStep `json:"route"` // understanding the customer
	// Tiers is how many reply models there are: 1 (one for everything), 2
	// (normal, hard) or 3 (simple, normal, hard).
	Tiers    int                   `json:"tiers"`
	Reply    map[string]AssistStep `json:"reply"` // s, m, l
	Summary  AssistStep            `json:"summary"`
	Learn    AssistStep            `json:"learn"`    // learning and customer memory
	Trial    AssistStep            `json:"trial"`    // model "": the tier that would answer
	Compress AssistStep            `json:"compress"` // knowledge upkeep, compression, weekly report
	Judge    AssistStep            `json:"judge"`    // scores answers on the debug page
	// Helper answers the floating helper's questions (docs/HELPER_DESIGN.md
	// §10): it only picks among the catalog's entries, so the cheapest does.
	Helper AssistStep `json:"helper"`
	// HelperWrite writes the answers the helper learns each night
	// (docs/HELPER_GROW_DESIGN.md ZS59, Q8: Sonnet, in a batch).
	HelperWrite AssistStep `json:"helper_write"`
	// Rules switch the tier rules of §4.2 on and off.
	Rules map[string]bool `json:"rules"`
}

// The tier rules (§4.2), in the page's order.
var assistTierRules = []string{"faq_simple", "info_simple", "upset_hard", "multi_up", "repeat_up", "check_rewrite", "usage_simple"}

var assistTierNames = []string{"s", "m", "l"}

const (
	assistModelHaiku  = "claude-haiku-5-5"
	assistModelSonnet = "claude-sonnet-5-5"
	assistModelOpus   = "claude-opus-5-5"
	// assistModelWriter writes the helper's answers (Q8 of HELPER_GROW_DESIGN)
	assistModelWriter = "claude-sonnet-5-6"
)

// defaultAssistModels is the set before anyone saved one: understanding with
// Haiku, every reply with Sonnet until the evaluation shows the cheaper
// tiers hold up (Q20). The first version's ASSISTANT_MODEL, when it was
// set, is the reply's model; "stub" makes every step the stand-in.
func defaultAssistModels(legacy string) AssistModels {
	m := AssistModels{
		Route: AssistStep{Model: assistModelHaiku, Effort: "low", MaxOut: 300},
		Tiers: 1,
		Reply: map[string]AssistStep{
			"s": {Model: assistModelHaiku, Effort: "low", MaxOut: 1000},
			"m": {Model: assistModelSonnet, Effort: "low", MaxOut: 1000},
			"l": {Model: assistModelOpus, Effort: "low", MaxOut: 1000},
		},
		Summary:     AssistStep{Model: assistModelSonnet, Effort: "low", MaxOut: 1000},
		Learn:       AssistStep{Model: assistModelHaiku, Effort: "low", MaxOut: 800, Batch: true},
		Trial:       AssistStep{Effort: "low", MaxOut: 1000, Batch: true},
		Compress:    AssistStep{Model: assistModelHaiku, Effort: "low", MaxOut: 2000, Batch: true},
		Judge:       AssistStep{Model: assistModelOpus, Effort: "low", MaxOut: 1500},
		Helper:      AssistStep{Model: assistModelHaiku, Effort: "low", MaxOut: 400},
		HelperWrite: AssistStep{Model: assistModelWriter, Effort: "low", MaxOut: 600, Batch: true},
		Rules:       map[string]bool{},
	}
	for _, r := range assistTierRules {
		m.Rules[r] = true
	}
	switch legacy = strings.TrimSpace(legacy); {
	case isStubModel(legacy):
		for _, s := range []*AssistStep{&m.Route, &m.Summary, &m.Learn, &m.Compress, &m.Helper, &m.HelperWrite} {
			s.Model = legacy
		}
		for k, s := range m.Reply {
			s.Model = legacy
			m.Reply[k] = s
		}
		m.Judge.Model = "stub-judge"
	case legacy != "":
		s := m.Reply["m"]
		s.Model = legacy
		m.Reply["m"] = s
	}
	return m
}

// isStubModel: the stand-in that answers without a network call (tests).
// "stub-…" are more of them, answering a little differently, so that the
// debug page has something to compare.
func isStubModel(name string) bool { return name == "stub" || strings.HasPrefix(name, "stub-") }

// replyFor is the tier that answers a question of tier t, and its model:
// with fewer tiers the missing ones go to the next one up.
func (m AssistModels) replyFor(t string) (string, AssistStep) {
	switch {
	case m.Tiers <= 1:
		t = "m"
	case m.Tiers == 2 && t == "s":
		t = "m"
	}
	if !slices.Contains(assistTierNames, t) {
		t = "m"
	}
	return t, m.Reply[t]
}

// upTier is the next tier up that has a model of its own, or "".
func (m AssistModels) upTier(t string) string {
	cur, _ := m.replyFor(t)
	for _, n := range assistTierNames[slices.Index(assistTierNames, cur)+1:] {
		if got, _ := m.replyFor(n); got != cur {
			return got
		}
	}
	return ""
}

func (m AssistModels) rule(name string) bool {
	on, ok := m.Rules[name]
	return !ok || on
}

// allStub: every step that talks is the stand-in.
func (m AssistModels) allStub() bool {
	if !isStubModel(m.Route.Model) || !isStubModel(m.Summary.Model) {
		return false
	}
	for _, t := range assistTierNames {
		if _, s := m.replyFor(t); !isStubModel(s.Model) {
			return false
		}
	}
	return true
}

// clean checks a set typed on the page and fills what was left out.
func (m AssistModels) clean() (AssistModels, error) {
	def := defaultAssistModels("")
	if m.Tiers < 1 || m.Tiers > 3 {
		return m, ErrValidation("tiers must be 1, 2 or 3")
	}
	if m.Reply == nil {
		m.Reply = map[string]AssistStep{}
	}
	if m.Rules == nil {
		m.Rules = map[string]bool{}
	}
	for k := range m.Rules {
		if !slices.Contains(assistTierRules, k) {
			return m, ErrValidation("unknown rule " + k)
		}
	}
	for _, r := range assistTierRules {
		if _, ok := m.Rules[r]; !ok {
			m.Rules[r] = true
		}
	}
	check := func(what string, s *AssistStep, d AssistStep, needModel bool) error {
		s.Model, s.Effort = strings.TrimSpace(s.Model), strings.TrimSpace(s.Effort)
		if s.Model == "" && needModel {
			s.Model = d.Model
		}
		if s.Model != "" && !isStubModel(s.Model) && !validModelName(s.Model) {
			return ErrValidation(what + ": " + s.Model + " is not a model name")
		}
		if s.Effort != "" && s.Effort != "low" && s.Effort != "medium" && s.Effort != "high" {
			return ErrValidation(what + ": effort must be low, medium or high")
		}
		if s.MaxOut == 0 {
			s.MaxOut = d.MaxOut
		}
		if s.MaxOut < 50 || s.MaxOut > 16000 {
			return ErrValidation(what + ": the longest answer is 50 to 16000 tokens")
		}
		return nil
	}
	steps := []struct {
		what string
		s    *AssistStep
		d    AssistStep
		need bool
	}{{"route", &m.Route, def.Route, true}, {"summary", &m.Summary, def.Summary, true}, {"learn", &m.Learn, def.Learn, true},
		{"trial", &m.Trial, def.Trial, false}, {"compress", &m.Compress, def.Compress, true}, {"judge", &m.Judge, def.Judge, true},
		{"helper", &m.Helper, def.Helper, true}, {"helper_write", &m.HelperWrite, def.HelperWrite, true}}
	for _, st := range steps {
		if err := check(st.what, st.s, st.d, st.need); err != nil {
			return m, err
		}
	}
	for k := range m.Reply {
		if !slices.Contains(assistTierNames, k) {
			return m, ErrValidation("unknown tier " + k)
		}
	}
	for _, t := range assistTierNames {
		s := m.Reply[t]
		if err := check("reply "+t, &s, def.Reply[t], true); err != nil {
			return m, err
		}
		m.Reply[t] = s
	}
	return m, nil
}

// talkKey is what the debug page compares: understanding and replying.
func (m AssistModels) talkKey() string {
	b, _ := json.Marshal([]any{m.Route.Model, m.Tiers, m.Reply})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// assistModelsNow is the set in use: the newest saved one, else the default.
func (a *App) assistModelsNow(ctx context.Context, q Querier) (AssistModels, int64, error) {
	var raw []byte
	var ver int64
	err := q.QueryRow(ctx, `SELECT id, config FROM assist_model_configs ORDER BY id DESC LIMIT 1`).Scan(&ver, &raw)
	if isNoRows(err) {
		return defaultAssistModels(a.assistCfg().Model), 0, nil
	}
	if err != nil {
		return AssistModels{}, 0, err
	}
	m := defaultAssistModels("")
	if err := json.Unmarshal(raw, &m); err != nil {
		return AssistModels{}, 0, err
	}
	if m, err = m.clean(); err != nil {
		return defaultAssistModels(a.assistCfg().Model), ver, nil
	}
	return m, ver, nil
}

// ---- the "models" tab ----

// AssistModelsView is the tab: the set in use, what the drop-downs offer,
// what each step cost this week and whether the debug page compared it.
type AssistModelsView struct {
	Config   AssistModels            `json:"config"`
	Version  int64                   `json:"version"` // 0: the default, never saved
	SavedAt  *time.Time              `json:"saved_at"`
	SavedBy  string                  `json:"saved_by"`
	Defaults AssistModels            `json:"defaults"`
	Rules    []string                `json:"rules"`
	Builtin  []AIModelOpt            `json:"builtin"`
	Relay    []string                `json:"relay"` // the relay's own list, as last read
	Prices   map[string]AIModelPrice `json:"prices"`
	Service  AIServiceState          `json:"service"`
	// Compared: when the debug page last compared each step's model, by
	// step (route, reply_s, reply_m, reply_l); missing is never.
	Compared map[string]time.Time      `json:"compared"`
	Week     map[string]AssistStepWeek `json:"week"`
}

// AIModelOpt is a built-in model with its list price.
type AIModelOpt struct {
	Model string       `json:"model"`
	Price AIModelPrice `json:"price"`
}

var assistBuiltinModels = []string{assistModelHaiku, assistModelSonnet, assistModelOpus, "claude-fable-5-2", "claude-sonnet-5", "claude-opus-5"}

// AIServiceState is what the page needs of the model service: where calls go
// and what it takes.
type AIServiceState struct {
	On       bool   `json:"on"`
	Source   string `json:"source"`   // pool, relay, anthropic
	Protocol string `json:"protocol"` // anthropic, openai
	// Batch: yes, no or "" (not tested yet).
	Batch     string     `json:"batch"`
	CheckedAt *time.Time `json:"checked_at"`
}

// AssistStepWeek is a step's last seven days.
type AssistStepWeek struct {
	Calls   int     `json:"calls"`
	CostUSD float64 `json:"cost_usd"`
	Tokens  int64   `json:"tokens"`
}

func (a *App) AdminAssistModels(ctx context.Context) (*AssistModelsView, error) {
	m, ver, err := a.assistModelsNow(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	v := &AssistModelsView{Config: m, Version: ver, Defaults: defaultAssistModels(a.assistCfg().Model), Rules: assistTierRules,
		Relay: []string{}, Prices: map[string]AIModelPrice{}, Compared: map[string]time.Time{}, Week: map[string]AssistStepWeek{}}
	if ver > 0 {
		var at time.Time
		if err := a.DB.QueryRow(ctx, `SELECT c.created_at, COALESCE(NULLIF(u.display_name,''), u.username, '')
			FROM assist_model_configs c LEFT JOIN users u ON u.id = c.created_by WHERE c.id=$1`, ver).Scan(&at, &v.SavedBy); err != nil {
			return nil, err
		}
		v.SavedAt = &at
	}
	for _, name := range assistBuiltinModels {
		p, _ := priceOf(name)
		v.Builtin = append(v.Builtin, AIModelOpt{Model: name, Price: AIModelPrice{In: p.in, Out: p.out, CacheRead: p.cacheRead}})
	}
	if prices, err := parseModelPrices(a.settingValue("AI_MODEL_PRICES")); err == nil {
		v.Prices = prices
	}
	if v.Relay, v.Service, err = a.relayModelList(ctx); err != nil {
		return nil, err
	}
	if err := a.assistCompared(ctx, v.Compared, m); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT CASE WHEN step IN ('reply','try') AND tier <> '' THEN 'reply_' || tier ELSE step END,
			count(*), COALESCE(sum(cost_usd), 0)::float8, COALESCE(sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0)
		FROM ai_calls WHERE (feature IN `+assistFeatures+` OR feature = 'helper') AND created_at > now() - interval '7 days' GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var w AssistStepWeek
		if err := rows.Scan(&k, &w.Calls, &w.CostUSD, &w.Tokens); err != nil {
			return nil, err
		}
		v.Week[k] = w
	}
	return v, rows.Err()
}

// settingValue is a platform setting as in use now.
func (a *App) settingValue(key string) string {
	d := settingDefByKey(key)
	if d == nil {
		return ""
	}
	a.mu.RLock()
	cfg := a.effective
	a.mu.RUnlock()
	if cfg == nil {
		cfg = &a.base
	}
	c := *cfg
	return *d.field(&c)
}

// assistCompared finds when the debug page last compared each step's model.
func (a *App) assistCompared(ctx context.Context, into map[string]time.Time, m AssistModels) error {
	rows, err := a.DB.Query(ctx, `SELECT configs, COALESCE(finished_at, created_at) FROM assist_debug_runs WHERE status='done'
		ORDER BY id DESC LIMIT 300`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var at time.Time
		if err := rows.Scan(&raw, &at); err != nil {
			return err
		}
		var cfgs []AssistDebugConfig
		if json.Unmarshal(raw, &cfgs) != nil {
			continue
		}
		mark := func(k string) {
			if _, ok := into[k]; !ok {
				into[k] = at
			}
		}
		for _, c := range cfgs {
			if c.Models.Route.Model == m.Route.Model {
				mark("route")
			}
			for _, t := range assistTierNames {
				if _, mine := m.replyFor(t); slices.ContainsFunc(assistTierNames, func(x string) bool {
					_, s := c.Models.replyFor(x)
					return s.Model == mine.Model
				}) {
					mark("reply_" + t)
				}
			}
		}
	}
	return rows.Err()
}

// AdminSaveAssistModels saves a new version and puts it in use at once
// (Q29: no comparison is required; the page says when there was none).
func (a *App) AdminSaveAssistModels(ctx context.Context, actor AdminActor, m AssistModels, note string) (*AssistModelsView, error) {
	m, err := m.clean()
	if err != nil {
		return nil, err
	}
	if err := a.saveAssistModels(ctx, actor, m, note, 0); err != nil {
		return nil, err
	}
	return a.AdminAssistModels(ctx)
}

func (a *App) saveAssistModels(ctx context.Context, actor AdminActor, m AssistModels, note string, from int64) error {
	before, ver, err := a.assistModelsNow(ctx, a.DB)
	if err != nil {
		return err
	}
	note = cutText(strings.TrimSpace(note), 300)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO assist_model_configs (config, note, reverted_from, created_by) VALUES ($1,$2,$3,$4) RETURNING id`,
			jsonOf(m), note, nullID(from), nullID(actor.ID)).Scan(&id); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "assistant.models", "assistant", id, map[string]any{"from": ver, "before": before, "after": m, "reverted_from": from})
	})
}

// AssistModelVersion is one saved set, for the list of changes.
type AssistModelVersion struct {
	Version      int64        `json:"version"`
	Config       AssistModels `json:"config"`
	Note         string       `json:"note"`
	RevertedFrom *int64       `json:"reverted_from"`
	By           string       `json:"by"`
	At           time.Time    `json:"at"`
	Current      bool         `json:"current"`
}

func (a *App) AdminAssistModelHistory(ctx context.Context) ([]AssistModelVersion, error) {
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.config, c.note, c.reverted_from, COALESCE(NULLIF(u.display_name,''), u.username, ''), c.created_at
		FROM assist_model_configs c LEFT JOIN users u ON u.id = c.created_by ORDER BY c.id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssistModelVersion, error) {
		var v AssistModelVersion
		var raw []byte
		if err := r.Scan(&v.Version, &raw, &v.Note, &v.RevertedFrom, &v.By, &v.At); err != nil {
			return v, err
		}
		v.Config = defaultAssistModels("")
		_ = json.Unmarshal(raw, &v.Config)
		return v, nil
	})
	if len(out) > 0 {
		out[0].Current = true
	}
	return out, err
}

// AdminRevertAssistModels puts an older version back: saved again as the
// newest, so that the list keeps what happened.
func (a *App) AdminRevertAssistModels(ctx context.Context, actor AdminActor, ver int64) (*AssistModelsView, error) {
	var raw []byte
	if err := a.DB.QueryRow(ctx, `SELECT config FROM assist_model_configs WHERE id=$1`, ver).Scan(&raw); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	m := defaultAssistModels("")
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	m, err := m.clean()
	if err != nil {
		return nil, err
	}
	if err := a.saveAssistModels(ctx, actor, m, fmt.Sprintf("v%d", ver), ver); err != nil {
		return nil, err
	}
	return a.AdminAssistModels(ctx)
}

// ---- prices ----

// AdminSaveModelPrices saves the prices typed for models; a model with a
// price of 0 for everything is taken off.
func (a *App) AdminSaveModelPrices(ctx context.Context, actor AdminActor, in map[string]AIModelPrice) (map[string]AIModelPrice, error) {
	out := map[string]AIModelPrice{}
	for k, p := range in {
		if k = strings.TrimSpace(k); k != "" && (p.In != 0 || p.Out != 0 || p.CacheRead != 0) {
			out[k] = p
		}
	}
	v := ""
	if len(out) > 0 {
		v = string(jsonOf(out))
	}
	if _, err := parseModelPrices(v); err != nil {
		return nil, ErrValidation(err.Error())
	}
	if _, err := a.AdminSaveSettings(ctx, actor, map[string]string{"AI_MODEL_PRICES": v}); err != nil {
		return nil, err
	}
	return out, nil
}

// ---- what the service offers ----

// readServiceInfo asks the service for its models and whether it takes
// batches, and keeps the answers for the page (§5.2, §4.4). It runs when an
// administrator tests the connection; what fails to read is left as it was.
func (a *App) readServiceInfo(ctx context.Context) {
	g := a.aiGateway()
	if !g.on() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if g.pooled || len(g.lines) == 0 {
		return // a relay's own test reads its models and batches
	}
	l := g.lines[0]
	models, merr := l.listModels(ctx)
	batch := probeBatchOf(ctx, l)
	if merr != nil && batch == "" {
		return
	}
	if models == nil {
		models = []string{}
	}
	_, _ = a.DB.Exec(context.WithoutCancel(ctx), `INSERT INTO ai_service_info (service, models, batch, checked_at) VALUES ($1,$2,$3, now())
		ON CONFLICT (service) DO UPDATE SET models = CASE WHEN $4 THEN EXCLUDED.models ELSE ai_service_info.models END,
			batch = COALESCE(NULLIF(EXCLUDED.batch, ''), ai_service_info.batch), checked_at = now()`,
		l.serviceID(), models, batch, merr == nil)
}

// AdminReadServiceInfo is the page's "read the list again".
func (a *App) AdminReadServiceInfo(ctx context.Context) (*AssistModelsView, error) {
	if !a.aiGateway().on() {
		return nil, Err(http.StatusServiceUnavailable, "AI_OFF", "no model service is set up")
	}
	a.readServiceInfo(ctx)
	return a.AdminAssistModels(ctx)
}

// relayModelList is what the drop-downs offer of the service in use, as last
// read, and what the service takes.
func (a *App) relayModelList(ctx context.Context) ([]string, AIServiceState, error) {
	g := a.aiGateway()
	st := AIServiceState{On: g.on()}
	models := []string{}
	if !g.on() {
		return models, st, nil
	}
	if g.pooled {
		// the relays' own tests read their models and batches (docs/AI_RELAY_POOL_DESIGN.md §9)
		st.Source, st.Batch = "pool", "no"
		v, err := a.AIModelUnion(ctx)
		if err != nil {
			return nil, st, err
		}
		for _, m := range v.Items {
			models = append(models, m.Model)
		}
		for _, l := range g.lines {
			if l.on() && !l.webOnly && l.protocol == "anthropic" && l.canBatch != nil && *l.canBatch {
				st.Batch = "yes"
			}
		}
		return models, st, nil
	}
	l := g.lines[0]
	st.Source, st.Protocol = l.source, l.protocol
	var at time.Time
	err := a.DB.QueryRow(ctx, `SELECT models, batch, checked_at FROM ai_service_info WHERE service=$1`, l.serviceID()).Scan(&models, &st.Batch, &at)
	if isNoRows(err) {
		return []string{}, st, nil
	}
	if err != nil {
		return nil, st, err
	}
	st.CheckedAt = &at
	return models, st, nil
}
