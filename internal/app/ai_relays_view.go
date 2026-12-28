package app

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The relay pool's page (docs/AI_RELAY_POOL_DESIGN.md §8): the relays and
// their keys as they stand now, the rules, the line record and the models.

// AIPoolView is the page.
type AIPoolView struct {
	Relays  []AIRelayView `json:"relays"`
	Summary AIPoolSummary `json:"summary"`
	Alerts  []AIPoolAlert `json:"alerts"`
	// Env is the environment's line in use while the pool has no relay.
	Env *struct {
		Source   string `json:"source"`
		Protocol string `json:"protocol"`
		URL      string `json:"url"`
	} `json:"env,omitempty"`
	Rules routeRules `json:"rules"`
}

// AIPoolSummary is the line at the top.
type AIPoolSummary struct {
	Lines   int `json:"lines"`
	OK      int `json:"ok"`
	Cooling int `json:"cooling"`
	Off     int `json:"off"`
	// this minute, of the lines with known limits
	MinuteTokens int64 `json:"minute_tokens"`
	MinuteLimit  int64 `json:"minute_limit"`
	BusyPct      int   `json:"busy_pct"`
	// today
	Calls    int64   `json:"calls"`
	Switched int64   `json:"switched"` // calls that moved to another line and went through
	Failed   int64   `json:"failed"`   // calls that failed on every line they tried
	CostUSD  float64 `json:"cost_usd"`
	// the busiest minute of the last 7 days (§7.4)
	PeakTokens int64 `json:"peak_tokens"`
	PeakLimit  int64 `json:"peak_limit"`
	Headroom   *int  `json:"headroom"` // percent; nil without known limits
	Suggest    bool  `json:"suggest"`  // add a key
}

// AIRelayView is one relay with its keys.
type AIRelayView struct {
	ID            int64             `json:"id"`
	Name          string            `json:"name"`
	Kind          string            `json:"kind"`
	Protocol      string            `json:"protocol"`
	BaseURL       string            `json:"base_url"`
	URL           string            `json:"url"`
	Plain         bool              `json:"plain"`
	Tier          int               `json:"tier"`
	Weight        int               `json:"weight"`
	ModelsMode    string            `json:"models_mode"`
	Models        []string          `json:"models"`
	ModelMap      map[string]string `json:"model_map"`
	FetchedModels []string          `json:"fetched_models"`
	FetchedAt     *time.Time        `json:"fetched_at"`
	PriceRatio    float64           `json:"price_ratio"`
	CanPDF        *bool             `json:"can_pdf"`
	CanBatch      *bool             `json:"can_batch"`
	TestedAt      *time.Time        `json:"tested_at"`
	TestOK        *bool             `json:"test_ok"`
	// the web search model and what its test found (docs/GEO_DESIGN.md §8.3)
	WebModel string `json:"web_model"`
	WebOnly  bool   `json:"web_only"`
	WebOK    *bool  `json:"web_ok"`
	// ChatOK: may be sent customers' chats (Q13); always for Anthropic itself
	ChatOK    bool      `json:"chat_ok"`
	Enabled   bool      `json:"enabled"`
	Note      string    `json:"note"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by"`
	// Mismatch is the percent of last day's answers by another model than
	// the one asked for (§7.2), nil with too few answers.
	Mismatch *int             `json:"mismatch"`
	Keys     []AIRelayKeyView `json:"keys"`
}

// AIRelayKeyView is one key: what it is set to, where it stands, what it
// did today.
type AIRelayKeyView struct {
	ID          int64      `json:"id"`
	Hint        string     `json:"hint"`
	Note        string     `json:"note"`
	RPM         *int       `json:"rpm"`
	TPM         *int       `json:"tpm"`
	DailyUSD    *float64   `json:"daily_usd"`
	MaxInflight *int       `json:"max_inflight"`
	Enabled     bool       `json:"enabled"`
	State       string     `json:"state"`
	StateReason string     `json:"state_reason"`
	StateAt     *time.Time `json:"state_at"`
	NextCheckAt *time.Time `json:"next_check_at"`
	CoolUntil   *time.Time `json:"cool_until"`
	CoolReason  string     `json:"cool_reason"`
	LearnedRPM  *int       `json:"learned_rpm"`
	LearnedTPM  *int       `json:"learned_tpm"`
	Unreadable  bool       `json:"unreadable"`
	// Status: ok, cooling, probe, off (the administrator's), relay_off,
	// auth, quota, unreadable
	Status     string  `json:"status"`
	CoolLeft   int     `json:"cool_left"` // seconds
	MinuteReq  int64   `json:"minute_requests"`
	MinuteTok  int64   `json:"minute_tokens"`
	LimitRPM   int     `json:"limit_rpm"`
	LimitTPM   int     `json:"limit_tpm"`
	Inflight   int     `json:"inflight"`
	Calls      int64   `json:"calls"`
	Failed     int64   `json:"failed"`
	CostUSD    float64 `json:"cost_usd"`
	Millis     int     `json:"millis"`
	CacheHit   *int    `json:"cache_hit"` // percent of the input read from the cache
	TodaySpent float64 `json:"today_spent"`
}

// AIPoolAlert is a red or yellow line at the top (§7.2).
type AIPoolAlert struct {
	Kind     string   `json:"kind"` // disabled, unreadable, no_line, busy, mismatch, suggest
	Relay    string   `json:"relay,omitempty"`
	RelayID  int64    `json:"relay_id,omitempty"`
	KeyID    int64    `json:"key_id,omitempty"`
	Hint     string   `json:"hint,omitempty"`
	State    string   `json:"state,omitempty"`
	Reason   string   `json:"reason,omitempty"`
	Model    string   `json:"model,omitempty"`
	Features []string `json:"features,omitempty"`
	Pct      int      `json:"pct,omitempty"`
}

func dayStart(tz string) time.Time {
	loc, _ := time.LoadLocation(usageTZ(tz))
	now := time.Now().In(loc)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
}

// AIPool is the relay pool's page.
func (a *App) AIPool(ctx context.Context, tz string) (*AIPoolView, error) {
	g := a.aiGateway()
	out := &AIPoolView{Relays: []AIRelayView{}, Alerts: []AIPoolAlert{}}
	if g != nil {
		out.Rules = g.rules
	} else {
		out.Rules = routeRulesOf(a.base)
	}
	if g != nil && !g.pooled && len(g.lines) > 0 {
		l := g.lines[0]
		out.Env = &struct {
			Source   string `json:"source"`
			Protocol string `json:"protocol"`
			URL      string `json:"url"`
		}{l.source, l.protocol, l.endpointURL()}
	}
	rows, err := a.DB.Query(ctx, `SELECT r.id, r.name, r.kind, r.protocol, r.base_url, r.tier, r.weight, r.models_mode, r.models,
			r.model_map, r.fetched_models, r.fetched_at, r.price_ratio::float8, r.can_pdf, r.can_batch, r.tested_at, r.test_ok,
			r.web_model, r.web_only, r.web_ok, r.chat_ok OR r.kind = 'anthropic', r.enabled, r.note, r.updated_at, COALESCE(u.display_name, '')
		FROM ai_relays r LEFT JOIN users u ON u.id = r.updated_by WHERE r.deleted_at IS NULL ORDER BY r.tier, r.id`)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*AIRelayView{}
	for rows.Next() {
		var r AIRelayView
		var mm []byte
		if err := rows.Scan(&r.ID, &r.Name, &r.Kind, &r.Protocol, &r.BaseURL, &r.Tier, &r.Weight, &r.ModelsMode, &r.Models, &mm,
			&r.FetchedModels, &r.FetchedAt, &r.PriceRatio, &r.CanPDF, &r.CanBatch, &r.TestedAt, &r.TestOK, &r.WebModel, &r.WebOnly, &r.WebOK,
			&r.ChatOK, &r.Enabled, &r.Note,
			&r.UpdatedAt, &r.UpdatedBy); err != nil {
			rows.Close()
			return nil, err
		}
		r.ModelMap = map[string]string{}
		_ = json.Unmarshal(mm, &r.ModelMap)
		if base, err := relayBase(r.Protocol, r.BaseURL); err == nil {
			r.URL = endpointURL(r.Protocol, base)
			r.Plain = strings.HasPrefix(base, "http://")
		}
		if r.Models == nil {
			r.Models = []string{}
		}
		if r.FetchedModels == nil {
			r.FetchedModels = []string{}
		}
		r.Keys = []AIRelayKeyView{}
		out.Relays = append(out.Relays, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out.Relays {
		byID[out.Relays[i].ID] = &out.Relays[i]
	}
	type stat struct {
		calls, failed     int64
		cost              float64
		millis            int
		cacheRead, prompt int64
	}
	stats := map[int64]stat{}
	srows, err := a.DB.Query(ctx, `SELECT relay_key_id, count(*), count(*) FILTER (WHERE status = 'failed'), COALESCE(sum(cost_usd), 0)::float8,
			COALESCE(avg(millis) FILTER (WHERE status = 'ok' AND NOT batch), 0)::int, COALESCE(sum(cache_read_tokens), 0),
			COALESCE(sum(input_tokens + cache_read_tokens + cache_write_tokens), 0)
		FROM ai_calls WHERE relay_key_id IS NOT NULL AND created_at >= $1 GROUP BY 1`, dayStart(tz))
	if err != nil {
		return nil, err
	}
	for srows.Next() {
		var id int64
		var s stat
		if err := srows.Scan(&id, &s.calls, &s.failed, &s.cost, &s.millis, &s.cacheRead, &s.prompt); err != nil {
			srows.Close()
			return nil, err
		}
		stats[id] = s
	}
	srows.Close()
	krows, err := a.DB.Query(ctx, `SELECT k.id, k.relay_id, k.hint, k.note, k.rpm, k.tpm, k.daily_usd::float8, k.max_inflight, k.enabled,
			k.state, k.state_reason, k.state_at, k.next_check_at, k.cool_until, k.cool_reason, k.learned_rpm, k.learned_tpm
		FROM ai_relay_keys k JOIN ai_relays r ON r.id = k.relay_id
		WHERE k.deleted_at IS NULL AND r.deleted_at IS NULL ORDER BY k.id`)
	if err != nil {
		return nil, err
	}
	var keys []AIRelayKeyView
	var keyRelay []int64
	for krows.Next() {
		var k AIRelayKeyView
		var relayID int64
		if err := krows.Scan(&k.ID, &relayID, &k.Hint, &k.Note, &k.RPM, &k.TPM, &k.DailyUSD, &k.MaxInflight, &k.Enabled, &k.State,
			&k.StateReason, &k.StateAt, &k.NextCheckAt, &k.CoolUntil, &k.CoolReason, &k.LearnedRPM, &k.LearnedTPM); err != nil {
			krows.Close()
			return nil, err
		}
		keys, keyRelay = append(keys, k), append(keyRelay, relayID)
	}
	krows.Close()
	if err := krows.Err(); err != nil {
		return nil, err
	}
	sum := &out.Summary
	var now time.Time
	if g != nil {
		g.rt.mu.Lock()
		now = g.rt.now()
	} else {
		now = time.Now()
	}
	for i, k := range keys {
		r := byID[keyRelay[i]]
		if r == nil {
			continue
		}
		s := stats[k.ID]
		k.Calls, k.Failed, k.CostUSD, k.Millis = s.calls, s.failed, s.cost, s.millis
		if s.prompt > 0 {
			pct := int(s.cacheRead * 100 / s.prompt)
			k.CacheHit = &pct
		}
		var l *relayLine
		if g != nil {
			l = g.line(k.ID)
		}
		k.Status = "ok"
		switch {
		case l == nil:
			k.Status, k.Unreadable = "unreadable", true
			out.Alerts = append(out.Alerts, AIPoolAlert{Kind: "unreadable", Relay: r.Name, RelayID: r.ID, KeyID: k.ID, Hint: k.Hint})
		case !r.Enabled:
			k.Status = "relay_off"
		case !k.Enabled:
			k.Status = "off"
		}
		if l != nil {
			run := g.rt.key(k.ID)
			k.MinuteReq, k.MinuteTok = g.rt.used(run, now)
			k.LimitRPM, k.LimitTPM = g.rt.limits(l, run, now)
			k.Inflight = run.inflight
			k.TodaySpent = s.cost
			if k.Status == "ok" {
				switch ph := run.phase(now); ph {
				case "off":
					k.Status = run.state
				case "cooling":
					k.Status, k.CoolLeft = "cooling", int(run.coolUntil.Sub(now).Seconds()+0.999)
				case "probe", "probing":
					k.Status = "probe"
				}
				if run.state != "ok" {
					k.State, k.StateReason = run.state, run.stateReason
				}
			}
			if k.Status == "auth" || k.Status == "quota" {
				out.Alerts = append(out.Alerts, AIPoolAlert{Kind: "disabled", Relay: r.Name, RelayID: r.ID, KeyID: k.ID, Hint: k.Hint,
					State: k.Status, Reason: k.StateReason})
			}
			if k.Status != "off" && k.Status != "relay_off" && k.Status != "unreadable" {
				if k.LimitTPM > 0 {
					sum.MinuteTokens += k.MinuteTok
					sum.MinuteLimit += int64(k.LimitTPM)
				}
			}
		}
		sum.Lines++
		switch k.Status {
		case "ok", "probe":
			sum.OK++
		case "cooling":
			sum.Cooling++
		default:
			sum.Off++
		}
		r.Keys = append(r.Keys, k)
	}
	if g != nil {
		g.rt.mu.Unlock()
	}
	if sum.MinuteLimit > 0 {
		sum.BusyPct = int(sum.MinuteTokens * 100 / sum.MinuteLimit)
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT call_group) FILTER (WHERE call_group <> ''),
			count(*) FILTER (WHERE switched AND EXISTS (SELECT 1 FROM ai_calls n WHERE n.call_group = c.call_group AND n.id > c.id AND n.status = 'ok')),
			count(*) FILTER (WHERE status = 'failed' AND NOT switched AND (call_group = ''
				OR attempt = (SELECT max(attempt) FROM ai_calls n WHERE n.call_group = c.call_group))),
			COALESCE(sum(cost_usd), 0)::float8
		FROM ai_calls c WHERE relay_key_id IS NOT NULL AND created_at >= $1`, dayStart(tz)).
		Scan(&sum.Calls, &sum.Switched, &sum.Failed, &sum.CostUSD); err != nil {
		return nil, err
	}
	// the busiest minute of the last week, against the limits known now
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(max(t), 0) FROM (SELECT sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens) t
		FROM ai_calls WHERE relay_key_id IS NOT NULL AND created_at > now() - interval '7 days'
		GROUP BY date_trunc('minute', created_at)) x`).Scan(&sum.PeakTokens); err != nil {
		return nil, err
	}
	if sum.MinuteLimit > 0 {
		sum.PeakLimit = sum.MinuteLimit
		h := int(100 - sum.PeakTokens*100/sum.PeakLimit)
		sum.Headroom = &h
		sum.Suggest = h < 20
	}
	var limited int64
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE relay_key_id IS NOT NULL AND created_at > now() - interval '7 days'
		AND route = 'soonest' AND status = 'failed'`).Scan(&limited); err != nil {
		return nil, err
	}
	if limited > 0 {
		sum.Suggest = true
	}
	if sum.Suggest {
		out.Alerts = append(out.Alerts, AIPoolAlert{Kind: "suggest"})
	}
	if busy, err := a.poolBusyTenMinutes(ctx, sum.MinuteLimit, out.Rules.BusyAt); err != nil {
		return nil, err
	} else if busy {
		out.Alerts = append(out.Alerts, AIPoolAlert{Kind: "busy", Pct: out.Rules.BusyAt})
	}
	if err := a.relayMismatch(ctx, byID, out); err != nil {
		return nil, err
	}
	if out.Env == nil || len(out.Relays) > 0 {
		u, err := a.AIModelUnion(ctx)
		if err != nil {
			return nil, err
		}
		for _, m := range u.Items {
			if m.Lines == 0 && len(m.Features) > 0 {
				out.Alerts = append(out.Alerts, AIPoolAlert{Kind: "no_line", Model: m.Model, Features: m.Features})
			}
		}
	}
	return out, nil
}

// poolBusyTenMinutes says each of the last ten minutes used more than
// busyAt percent of the pool.
func (a *App) poolBusyTenMinutes(ctx context.Context, limit int64, busyAt int) (bool, error) {
	if limit <= 0 {
		return false, nil
	}
	var n int
	err := a.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT date_trunc('minute', created_at) m,
			sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens) t
		FROM ai_calls WHERE relay_key_id IS NOT NULL AND created_at > date_trunc('minute', now()) - interval '10 minutes'
			AND created_at < date_trunc('minute', now())
		GROUP BY 1) x WHERE t * 100 >= $1::bigint * $2::int`, limit, busyAt).Scan(&n)
	return n >= 10, err
}

var (
	modelDate    = regexp.MustCompile(`[-@](20\d{6}|\d{4}-\d{2}-\d{2}|latest)$`)
	modelVersion = regexp.MustCompile(`-v\d+(:\d+)?$`)
	modelVendor  = regexp.MustCompile(`^(anthropic|openai|google|meta|mistral)\.`)
)

// sameModel says the model that answered is the one asked for, give or
// take a relay's prefix ("openai/", "anthropic."), a date or a version at the
// end and dots for dashes. Anything more is another model: claude-opus-5
// for claude-opus-5-5, gpt-4o-mini for gpt-4o (review 58fcf7d M35).
func sameModel(asked, served string) bool {
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		if i := strings.LastIndex(s, "/"); i >= 0 {
			s = s[i+1:]
		}
		s = modelVendor.ReplaceAllString(s, "")
		s = modelVersion.ReplaceAllString(s, "")
		s = modelDate.ReplaceAllString(s, "")
		return strings.ReplaceAll(s, ".", "-")
	}
	return norm(asked) == norm(served)
}

// relayMismatch flags a relay whose answers of the last day came from
// another model than asked for, more often than the rule allows (Q15).
func (a *App) relayMismatch(ctx context.Context, byID map[int64]*AIRelayView, out *AIPoolView) error {
	rows, err := a.DB.Query(ctx, `SELECT relay_id, model, served_model, count(*) FROM ai_calls
		WHERE relay_id IS NOT NULL AND status = 'ok' AND served_model <> '' AND created_at > now() - interval '24 hours'
		GROUP BY 1, 2, 3`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type tally struct{ all, off int64 }
	t := map[int64]*tally{}
	for rows.Next() {
		var id, n int64
		var asked, served string
		if err := rows.Scan(&id, &asked, &served, &n); err != nil {
			return err
		}
		if t[id] == nil {
			t[id] = &tally{}
		}
		t[id].all += n
		if !sameModel(asked, served) {
			t[id].off += n
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for id, x := range t {
		r := byID[id]
		if r == nil || x.all < 20 {
			continue
		}
		pct := int(x.off * 100 / x.all)
		r.Mismatch = &pct
		if pct > out.Rules.Mismatch {
			out.Alerts = append(out.Alerts, AIPoolAlert{Kind: "mismatch", Relay: r.Name, RelayID: r.ID, Pct: pct})
		}
	}
	return nil
}

// AIPoolProblems counts what needs the administrator, for the red dot in
// the side bar: keys turned off or unreadable, models in use without a line.
func (a *App) AIPoolProblems(ctx context.Context) (int, error) {
	g := a.aiGateway()
	if g == nil || !g.pooled {
		return 0, nil
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_relay_keys k JOIN ai_relays r ON r.id = k.relay_id
		WHERE k.deleted_at IS NULL AND r.deleted_at IS NULL AND k.enabled AND r.enabled AND k.state <> 'ok'`).Scan(&n); err != nil {
		return 0, err
	}
	u, err := a.AIModelUnion(ctx)
	if err != nil {
		return 0, err
	}
	for _, m := range u.Items {
		if m.Lines == 0 && len(m.Features) > 0 {
			n++
		}
	}
	return n, nil
}

// ---- one key's minutes (§8.5) ----

// AIKeyMinute is one minute of a key.
type AIKeyMinute struct {
	At       time.Time `json:"at"`
	Requests int64     `json:"requests"`
	Tokens   int64     `json:"tokens"`
	Failed   int64     `json:"failed"`
}

// AIKeyDetail is a key's last hour and its line record.
type AIKeyDetail struct {
	Key     AIRelayKeyView `json:"key"`
	Relay   string         `json:"relay"`
	RelayID int64          `json:"relay_id"`
	Minutes []AIKeyMinute  `json:"minutes"`
	Events  []AIRelayEvent `json:"events"`
}

func (a *App) AIKeyDetail(ctx context.Context, keyID int64, tz string) (*AIKeyDetail, error) {
	pool, err := a.AIPool(ctx, tz)
	if err != nil {
		return nil, err
	}
	out := &AIKeyDetail{Minutes: []AIKeyMinute{}}
	found := false
	for _, r := range pool.Relays {
		for _, k := range r.Keys {
			if k.ID == keyID {
				out.Key, out.Relay, out.RelayID, found = k, r.Name, r.ID, true
			}
		}
	}
	if !found {
		return nil, ErrNotFound
	}
	rows, err := a.DB.Query(ctx, `SELECT m, COALESCE(x.n, 0), COALESCE(x.t, 0), COALESCE(x.f, 0)
		FROM generate_series(date_trunc('minute', now()) - interval '59 minutes', date_trunc('minute', now()), interval '1 minute') m
		LEFT JOIN (SELECT date_trunc('minute', created_at) mm, count(*) n,
				sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens) t, count(*) FILTER (WHERE status = 'failed') f
			FROM ai_calls WHERE relay_key_id = $1 AND created_at > now() - interval '61 minutes' GROUP BY 1) x ON x.mm = m
		ORDER BY m`, keyID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m AIKeyMinute
		if err := rows.Scan(&m.At, &m.Requests, &m.Tokens, &m.Failed); err != nil {
			rows.Close()
			return nil, err
		}
		out.Minutes = append(out.Minutes, m)
	}
	rows.Close()
	ev, err := a.AIRelayEvents(ctx, AIRelayEventFilter{KeyID: keyID})
	if err != nil {
		return nil, err
	}
	out.Events = ev.Items
	if len(out.Events) > 20 {
		out.Events = out.Events[:20]
	}
	return out, nil
}

// ---- the line record (§7.3) ----

// AIRelayEvent is one line of the line record.
type AIRelayEvent struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	RelayID   *int64    `json:"relay_id"`
	RelayName string    `json:"relay_name"`
	KeyID     *int64    `json:"key_id"`
	KeyHint   string    `json:"key_hint"`
	Kind      string    `json:"kind"`
	Detail    string    `json:"detail"`
	Model     string    `json:"model"`
	CallID    *int64    `json:"call_id"`
	ActorName string    `json:"actor_name"`
}

type AIRelayEventFilter struct {
	RelayID, KeyID int64
	Kind           string
	Page           int
}

type AIRelayEventList struct {
	Items []AIRelayEvent `json:"items"`
	Total int64          `json:"total"`
}

const aiEventsPage = 50

func (a *App) AIRelayEvents(ctx context.Context, f AIRelayEventFilter) (*AIRelayEventList, error) {
	var conds []string
	var args []any
	add := func(c string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(c, "?", "$"+strconv.Itoa(len(args))))
	}
	if f.RelayID > 0 {
		add("e.relay_id = ?", f.RelayID)
	}
	if f.KeyID > 0 {
		add("e.key_id = ?", f.KeyID)
	}
	if f.Kind != "" {
		add("e.kind = ?", f.Kind)
	}
	where := "true"
	if len(conds) > 0 {
		where = strings.Join(conds, " AND ")
	}
	out := &AIRelayEventList{Items: []AIRelayEvent{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_relay_events e WHERE `+where, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	page := max(f.Page, 1)
	rows, err := a.DB.Query(ctx, `SELECT e.id, e.at, e.relay_id, COALESCE(r.name, ''), e.key_id, COALESCE(k.hint, ''), e.kind, e.detail,
			e.model, e.call_id, e.actor_name
		FROM ai_relay_events e LEFT JOIN ai_relays r ON r.id = e.relay_id LEFT JOIN ai_relay_keys k ON k.id = e.key_id
		WHERE `+where+fmt.Sprintf(` ORDER BY e.id DESC LIMIT %d OFFSET %d`, aiEventsPage, (page-1)*aiEventsPage), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e AIRelayEvent
		if err := rows.Scan(&e.ID, &e.At, &e.RelayID, &e.RelayName, &e.KeyID, &e.KeyHint, &e.Kind, &e.Detail, &e.Model, &e.CallID,
			&e.ActorName); err != nil {
			return nil, err
		}
		out.Items = append(out.Items, e)
	}
	return out, rows.Err()
}

// ---- the rules (§8.3) ----

// AIRouteView is the rules page: the rules, each use's place, and which
// relays serve each model in use.
type AIRouteView struct {
	Rules      routeRules     `json:"rules"`
	WebhookSet bool           `json:"webhook_set"`
	Webhook    string         `json:"webhook"` // masked
	Features   []AIRouteUse   `json:"features"`
	Models     *AIModelUnion  `json:"models"`
	Relays     []AIRelayBrief `json:"relays"`
}

type AIRouteUse struct {
	Feature   string `json:"feature"`
	Priority  string `json:"priority"`
	Cacheable bool   `json:"cacheable"`
}

type AIRelayBrief struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Tier       int    `json:"tier"`
	ModelsMode string `json:"models_mode"`
	Lines      int    `json:"lines"`
}

// aiRouteUses are the uses the rules page lists, with their place.
var aiRouteUses = []AIUse{{Feature: "chat_assistant"}, {Feature: "support_assistant"}, {Feature: "relay_test"},
	{Feature: "chat_assistant", Step: "summary"}, {Feature: "menu_image_read"}, {Feature: "vision_test"},
	{Feature: "translate_menu"}, {Feature: "translate_platform"}, {Feature: "translate_ui"}, {Feature: "assistant_debug"},
	{Feature: "relay_check"}, {Feature: "community_review"}, {Feature: "translate_post"}, {Feature: "sticker_suggest"}, {Feature: "post_write"},
	{Feature: "news_tag"}, {Feature: "news_draft"}, {Feature: "translate_news"}, {Feature: "parcel_label"}, {Feature: "address_parse"},
	{Feature: "training_write"}, {Feature: "stock_invoice"}, {Feature: "reco_grow"}}

func (a *App) AIRoute(ctx context.Context) (*AIRouteView, error) {
	g := a.aiGateway()
	out := &AIRouteView{Features: []AIRouteUse{}, Relays: []AIRelayBrief{}}
	if g != nil {
		out.Rules = g.rules
	} else {
		out.Rules = routeRulesOf(a.base)
	}
	if out.Rules.Webhook != "" {
		out.WebhookSet, out.Webhook = true, maskSecret("AI_ALERT_WEBHOOK", out.Rules.Webhook)
	}
	for _, u := range aiRouteUses {
		f := u.Feature
		if u.Step != "" {
			f += ":" + u.Step
		}
		out.Features = append(out.Features, AIRouteUse{Feature: f, Priority: aiPriority(u), Cacheable: aiCacheable(u) && u.Step == ""})
	}
	m, err := a.AIModelUnion(ctx)
	if err != nil {
		return nil, err
	}
	out.Models = m
	out.Relays = m.Relays
	return out, nil
}

// AIRouteInput is what the rules page saves. Webhook "" keeps it; ClearWebhook removes it.
type AIRouteInput struct {
	Strategy      string `json:"strategy"`
	Sticky        bool   `json:"sticky"`
	MaxSwitch     int    `json:"max_switch"`
	RateCool      int    `json:"rate_cool"`
	ErrorCool     int    `json:"error_cool"`
	Reserve       int    `json:"reserve"`
	BusyAt        int    `json:"busy_at"`
	MerchantShare int    `json:"merchant_share"`
	CheckMinutes  int    `json:"check_minutes"`
	Mismatch      int    `json:"mismatch"`
	Webhook       string `json:"webhook"`
	ClearWebhook  bool   `json:"clear_webhook"`
}

func (a *App) AdminSaveRoute(ctx context.Context, actor AdminActor, in AIRouteInput) (*AIRouteView, error) {
	sticky := "off"
	if in.Sticky {
		sticky = "on"
	}
	values := map[string]string{
		"AI_ROUTE_STRATEGY": in.Strategy, "AI_ROUTE_STICKY": sticky, "AI_ROUTE_MAX_SWITCH": strconv.Itoa(in.MaxSwitch),
		"AI_ROUTE_RATE_COOL": strconv.Itoa(in.RateCool), "AI_ROUTE_ERROR_COOL": strconv.Itoa(in.ErrorCool),
		"AI_ROUTE_RESERVE_REALTIME": strconv.Itoa(in.Reserve), "AI_ROUTE_BUSY_AT": strconv.Itoa(in.BusyAt),
		"AI_ROUTE_MERCHANT_SHARE": strconv.Itoa(in.MerchantShare), "AI_RELAY_CHECK_MINUTES": strconv.Itoa(in.CheckMinutes),
		"AI_MODEL_MISMATCH_ALERT": strconv.Itoa(in.Mismatch),
	}
	switch {
	case in.ClearWebhook:
		values["AI_ALERT_WEBHOOK"] = ""
	case strings.TrimSpace(in.Webhook) != "":
		values["AI_ALERT_WEBHOOK"] = in.Webhook
	}
	if _, err := a.AdminSaveSettings(ctx, actor, values); err != nil {
		return nil, err
	}
	if err := a.adminRelayEvent(ctx, a.DB, actor, 0, 0, "admin", "rules changed: "+in.Strategy); err != nil {
		return nil, err
	}
	return a.AIRoute(ctx)
}

// ---- the models (§9) ----

// AIModelUnion is every model of the pool: listed by a relay, read from a
// relay's model list, or in use, with how many lines serve it.
type AIModelUnion struct {
	Items []AIModelLines `json:"items"`
	// Open are the relays that take any model.
	Open   []string       `json:"open"`
	Relays []AIRelayBrief `json:"relays"`
}

type AIModelLines struct {
	Model string `json:"model"`
	// Lines is how many lines in use can serve it (for a model of a private
	// use, those that may take customers' chats); Relays which relays.
	Lines  int     `json:"lines"`
	Relays []int64 `json:"relays"`
	// Listed: a relay lists it (or its model list has it).
	Listed bool `json:"listed"`
	// Features are the uses that ask for it: set up, or in the last week.
	Features []string `json:"features"`
}

// modelsInUse are the models the platform's settings use, by use.
func (a *App) modelsInUse() map[string][]string {
	out := map[string][]string{}
	if r, ok := a.menuReader().(*modelMenuReader); ok {
		out[r.model] = append(out[r.model], "menu_image_read", "parcel_label", "stock_invoice")
	}
	if t, ok := a.translator().(*modelTranslator); ok {
		out[t.model] = append(out[t.model], "translate_menu")
	}
	if c := a.assistCfg(); c.Model != "stub" && (c.On || c.SupportOn) {
		out[c.Model] = append(out[c.Model], "chat_assistant")
	}
	return out
}

func (a *App) AIModelUnion(ctx context.Context) (*AIModelUnion, error) {
	g := a.aiGateway()
	out := &AIModelUnion{Items: []AIModelLines{}, Open: []string{}, Relays: []AIRelayBrief{}}
	items := map[string]*AIModelLines{}
	item := func(m string) *AIModelLines {
		if items[m] == nil {
			items[m] = &AIModelLines{Model: m, Relays: []int64{}, Features: []string{}}
		}
		return items[m]
	}
	rows, err := a.DB.Query(ctx, `SELECT id, name, tier, models_mode, models, fetched_models FROM ai_relays
		WHERE deleted_at IS NULL ORDER BY tier, id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b AIRelayBrief
		var models, fetched []string
		if err := rows.Scan(&b.ID, &b.Name, &b.Tier, &b.ModelsMode, &models, &fetched); err != nil {
			rows.Close()
			return nil, err
		}
		list := models
		if b.ModelsMode == "all" {
			list = fetched
		}
		for _, m := range list {
			item(m).Listed = true
		}
		out.Relays = append(out.Relays, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	used := a.modelsInUse()
	frows, err := a.DB.Query(ctx, `SELECT DISTINCT model, feature FROM ai_calls
		WHERE created_at > now() - interval '7 days' AND source <> 'stub' AND model <> '' AND model <> 'stub'`)
	if err != nil {
		return nil, err
	}
	for frows.Next() {
		var m, f string
		if err := frows.Scan(&m, &f); err != nil {
			frows.Close()
			return nil, err
		}
		if !strings.HasSuffix(f, "_test") && f != "relay_check" && !slicesContains(used[m], f) {
			used[m] = append(used[m], f)
		}
	}
	frows.Close()
	for m, fs := range used {
		if validModelName(m) {
			it := item(m)
			it.Features = append(it.Features, fs...)
			sort.Strings(it.Features)
		}
	}
	lines := map[int64]int{}
	if g != nil {
		g.rt.mu.Lock()
		now := g.rt.now()
		for _, l := range g.lines {
			if l.on() && g.rt.key(l.keyID).state == "ok" {
				lines[l.relayID]++
			}
		}
		for m, it := range items {
			seen := map[int64]bool{}
			// a model a private use asks for counts only the lines that may
			// take customers' chats: the others never carry that use
			// (review 5b80f72 B23-8)
			private := slices.ContainsFunc(it.Features, func(f string) bool { return aiPrivate(AIUse{Feature: f}) })
			for _, l := range g.lines {
				if !l.on() || l.webOnly || !l.serves(m) || g.rt.key(l.keyID).state != "ok" || (private && !l.chatOK) {
					continue
				}
				if until, ok := g.rt.off[offKey(l.relayID, m)]; ok && until.After(now) {
					continue
				}
				it.Lines++
				if !seen[l.relayID] {
					seen[l.relayID] = true
					it.Relays = append(it.Relays, l.relayID)
				}
			}
		}
		g.rt.mu.Unlock()
	}
	for i := range out.Relays {
		out.Relays[i].Lines = lines[out.Relays[i].ID]
		if out.Relays[i].ModelsMode == "all" {
			out.Open = append(out.Open, out.Relays[i].Name)
		}
	}
	for _, it := range items {
		out.Items = append(out.Items, *it)
	}
	sort.Slice(out.Items, func(i, j int) bool {
		if (len(out.Items[i].Features) > 0) != (len(out.Items[j].Features) > 0) {
			return len(out.Items[i].Features) > 0
		}
		return out.Items[i].Model < out.Items[j].Model
	})
	return out, nil
}

func slicesContains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
