package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The record of model calls (ai_calls) and the platform's usage page
// (docs/AI_USAGE_DESIGN.md §5): tokens per merchant, store, feature, model
// and day, and every call back to the work it was for.

// aiCallRecord is one request as it is written down.
type aiCallRecord struct {
	Use        AIUse
	StartedAt  time.Time
	Millis     int
	Attempt    int
	Source     string
	Protocol   string
	Endpoint   string
	Model      string
	Served     string
	ResponseID string
	RequestID  string
	In, Out    int64
	CacheRead  int64
	CacheWrite int64
	UsageKnown bool
	Cost       *float64
	Status     string
	Stop       string
	HTTPStatus int
	ErrorCode  string
	Error      string
	Degraded   string
	// the line (docs/AI_RELAY_POOL_DESIGN.md §11.1)
	RelayID, KeyID int64
	RelayName      string
	KeyHint        string
	Route          string
	Group          string
	Switched       bool
	Ratio          float64
}

// record is one request on this line, not yet written down. The cost is
// the list price times the relay's ratio.
func (l *relayLine) record(ctx context.Context, tr callTrace, degraded string, attempt int, start time.Time,
	res *aiResult, meta callMeta, err error) *aiCallRecord {
	model := tr.asked
	r := &aiCallRecord{Use: aiUseFrom(ctx), StartedAt: start, Millis: int(time.Since(start).Milliseconds()), Attempt: attempt,
		Source: l.source, Protocol: l.protocol, Endpoint: l.host(), Model: model, HTTPStatus: meta.status,
		RequestID: meta.upstream, Degraded: degraded, Status: "ok", RelayID: l.relayID, KeyID: l.keyID, RelayName: l.relayName,
		KeyHint: l.hint, Route: tr.route, Group: tr.group, Ratio: l.ratio}
	if res != nil {
		res.RequestID = meta.upstream
		r.Served, r.ResponseID, r.Stop = res.Model, res.ID, res.Stop
		r.In, r.Out, r.CacheRead, r.CacheWrite, r.UsageKnown = res.InputTokens, res.OutputTokens, res.CacheRead, res.CacheWrite, res.UsageKnown
		priced := res.Model
		if _, ok := priceOf(priced); !ok {
			priced = model
		}
		if c, ok := aiCost(priced, r.In, r.Out, r.CacheRead, r.CacheWrite); ok {
			c *= l.ratio
			if r.Use.Batch {
				c /= 2 // batches are half price
			}
			r.Cost = &c
		}
	}
	if err != nil {
		ae := asAIError(err)
		r.Status, r.ErrorCode, r.Error, r.UsageKnown = "failed", ae.Code, ae.Msg, false
		if ae.Status != 0 {
			r.HTTPStatus = ae.Status
		}
		if r.RequestID == "" {
			r.RequestID = ae.RequestID
		}
	}
	return r
}

// recordStub puts down a call of a test stand-in, which sends nothing.
func (g *modelGateway) recordStub(ctx context.Context, model string, in, out int64, failed bool) {
	if g == nil || g.rec == nil {
		return
	}
	r := &aiCallRecord{Use: aiUseFrom(ctx), StartedAt: time.Now(), Attempt: 1, Source: "stub", Model: model, Served: model,
		ResponseID: fmt.Sprintf("stub-%d", time.Now().UnixNano()), In: in, Out: out, UsageKnown: true, Status: "ok", Stop: "end"}
	if failed {
		r.Status, r.ErrorCode, r.Error, r.In, r.Out, r.UsageKnown = "failed", "server", "stub failure", 0, 0, false
	} else if c, ok := aiCost(model, in, out, 0, 0); ok {
		// a price typed for the stand-in shows on the pages like a real one
		if r.Use.Batch {
			c /= 2
		}
		r.Cost = &c
	}
	g.rec(ctx, r)
}

// recordAICall writes a call down and gives back its id. A failure to
// write is logged, never passed on: the call itself went through.
func (a *App) recordAICall(ctx context.Context, r *aiCallRecord) int64 {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	u := r.Use
	if u.Feature == "" {
		u.Feature = "other"
	}
	if u.ActorKind != "staff" && u.ActorKind != "admin" {
		u.ActorKind = "system"
	}
	var ratio *float64
	if r.Ratio > 0 {
		ratio = &r.Ratio
	}
	var id int64
	err := a.DB.QueryRow(ctx, `INSERT INTO ai_calls (started_at, feature, merchant_id, branch_id, brand_id, actor_kind, actor_id,
			actor_name, ref_kind, ref_id, ref_item_id, detail, step, try, attempt, source, protocol, endpoint, model, served_model,
			response_id, request_id, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, usage_known, cost_usd,
			millis, status, stop_reason, http_status, error_code, error, degraded, relay_id, relay_key_id, relay_name, key_hint,
			route, call_group, switched, price_ratio, tier, batch)
		VALUES ($1, $2, COALESCE($3, (SELECT merchant_id FROM branches WHERE id = $4)), $4, $5, $6, $7, $8, $9, $10, $11, $12,
			$13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, $32, $33, $34, $35,
			$36, $37, $38, $39, $40, $41, $42, $43, $44, $45)
		RETURNING id`,
		r.StartedAt, firstRunes(u.Feature, 40), nullID(u.MerchantID), nullID(u.BranchID), nullID(u.BrandID), u.ActorKind,
		nullID(u.ActorID), firstRunes(u.ActorName, 80), firstRunes(u.RefKind, 40), nullID(u.RefID), nullID(u.RefItemID),
		firstRunes(u.Detail, 200), firstRunes(u.Step, 20), u.Try, r.Attempt, r.Source, r.Protocol, firstRunes(r.Endpoint, 200),
		firstRunes(r.Model, 100), firstRunes(r.Served, 100), firstRunes(r.ResponseID, 120), firstRunes(r.RequestID, 120),
		r.In, r.Out, r.CacheRead, r.CacheWrite, r.UsageKnown, r.Cost, r.Millis, r.Status, firstRunes(r.Stop, 20), r.HTTPStatus,
		firstRunes(r.ErrorCode, 40), shortError(r.Error), firstRunes(r.Degraded, 200), nullID(r.RelayID), nullID(r.KeyID),
		firstRunes(r.RelayName, 80), firstRunes(r.KeyHint, 8), firstRunes(r.Route, 20), r.Group, r.Switched, ratio,
		firstRunes(u.Tier, 4), u.Batch).Scan(&id)
	if err != nil {
		log.Printf("ai usage: %v", err)
	}
	return id
}

// ---- the usage page ----

// AIUsageFilter narrows the usage page. Merchant is a merchant's id,
// "platform" (the platform's own use) or "" (all).
type AIUsageFilter struct {
	From, To *time.Time
	Merchant string
	BranchID int64
	Feature  string
	Model    string
	Status   string
	Source   string
	// RefKind and RefID: the calls for one record, such as one picture import.
	RefKind string
	RefID   int64
	// RelayID and KeyID: the calls of one relay or one of its keys; Group
	// the requests of one call.
	RelayID int64
	KeyID   int64
	Group   string
	Page    int
	// TZ is the time zone the days are counted in.
	TZ string
}

func (f AIUsageFilter) where() (string, []any, error) {
	var conds []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if f.From != nil {
		add("c.created_at >= ?", *f.From)
	}
	if f.To != nil {
		add("c.created_at < ?", *f.To)
	}
	switch f.Merchant {
	case "":
	case "platform":
		conds = append(conds, "c.merchant_id IS NULL")
	default:
		id, err := strconv.ParseInt(f.Merchant, 10, 64)
		if err != nil || id <= 0 {
			return "", nil, ErrValidation("merchant must be a merchant's id or platform")
		}
		add("c.merchant_id = ?", id)
	}
	if f.BranchID > 0 {
		add("c.branch_id = ?", f.BranchID)
	}
	if f.Feature != "" {
		add("c.feature = ?", f.Feature)
	}
	if f.Model != "" {
		add("c.model = ?", f.Model)
	}
	switch f.Status {
	case "":
	case "ok", "failed":
		add("c.status = ?", f.Status)
	default:
		return "", nil, ErrValidation("status must be ok or failed")
	}
	if f.Source != "" {
		add("c.source = ?", f.Source)
	}
	if f.RefKind != "" && f.RefID > 0 {
		add("c.ref_kind = ?", f.RefKind)
		add("c.ref_id = ?", f.RefID)
	}
	if f.RelayID > 0 {
		add("c.relay_id = ?", f.RelayID)
	}
	if f.KeyID > 0 {
		add("c.relay_key_id = ?", f.KeyID)
	}
	if f.Group != "" {
		add("c.call_group = ?", f.Group)
	}
	if len(conds) == 0 {
		return "true", args, nil
	}
	return strings.Join(conds, " AND "), args, nil
}

// AIUsageTotals adds up calls. Tokens is everything: input, output and the cache.
type AIUsageTotals struct {
	Calls        int64      `json:"calls"`
	Failed       int64      `json:"failed"`
	InputTokens  int64      `json:"input_tokens"`
	OutputTokens int64      `json:"output_tokens"`
	CacheRead    int64      `json:"cache_read_tokens"`
	CacheWrite   int64      `json:"cache_write_tokens"`
	Tokens       int64      `json:"tokens"`
	CostUSD      float64    `json:"cost_usd"`
	Unpriced     int64      `json:"unpriced"` // calls of a model without a known price
	LastAt       *time.Time `json:"last_at,omitempty"`
}

const aiAgg = `count(*), count(*) FILTER (WHERE c.status = 'failed'), COALESCE(sum(c.input_tokens), 0),
	COALESCE(sum(c.output_tokens), 0), COALESCE(sum(c.cache_read_tokens), 0), COALESCE(sum(c.cache_write_tokens), 0),
	COALESCE(sum(c.cost_usd), 0)::float8, count(*) FILTER (WHERE c.cost_usd IS NULL AND c.input_tokens + c.output_tokens > 0),
	max(c.created_at)`

func (t *AIUsageTotals) dest() []any {
	return []any{&t.Calls, &t.Failed, &t.InputTokens, &t.OutputTokens, &t.CacheRead, &t.CacheWrite, &t.CostUSD, &t.Unpriced, &t.LastAt}
}

func (t *AIUsageTotals) sum() { t.Tokens = t.InputTokens + t.OutputTokens + t.CacheRead + t.CacheWrite }

// AIUsageGroup is one merchant, store, feature or model.
type AIUsageGroup struct {
	Key    string `json:"key"`
	ID     int64  `json:"id,omitempty"`
	Name   string `json:"name"`
	Stores int    `json:"stores,omitempty"`
	AIUsageTotals
}

// AIAssistUsage is the message assistant's side of the usage page.
type AIAssistUsage struct {
	// Inquiries had a model's answer; Gated were closed by the code alone
	// (a "thanks" that needs no answer).
	Inquiries int64 `json:"inquiries"`
	Gated     int64 `json:"gated"`
	// CacheRatio is the share of the input read from the cache.
	CacheRatio float64 `json:"cache_ratio"`
	BatchCalls int64   `json:"batch_calls"`
	CostUSD    float64 `json:"cost_usd"`
	PerInquiry float64 `json:"per_inquiry_usd"`
}

// AIUsageDay is one day.
type AIUsageDay struct {
	Day          string  `json:"day"`
	Calls        int64   `json:"calls"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	Tokens       int64   `json:"tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

// AIUsageSummary is the top of the usage page.
type AIUsageSummary struct {
	Totals    AIUsageTotals  `json:"totals"`
	Merchants []AIUsageGroup `json:"merchants"`
	Stores    []AIUsageGroup `json:"stores"`
	Features  []AIUsageGroup `json:"features"`
	Models    []AIUsageGroup `json:"models"`
	Days      []AIUsageDay   `json:"days"`
	// Steps are the message assistant's calls by step and reply tier
	// (route, reply_s, reply_m, reply_l, summary, try, judge...), and
	// Assistant what one inquiry cost (docs/MESSAGE_ASSISTANT_COST_DESIGN.md
	// §5.7).
	Steps     []AIUsageGroup `json:"steps"`
	Assistant *AIAssistUsage `json:"assistant"`
	// Lines are the relays' keys the calls went through (§8.4).
	Lines []AIUsageLine `json:"lines"`
	// Months are the calls of the period too old to be listed one by one
	// (retention.go): in none of the sums above.
	Months []AIUsageMonth `json:"months"`
	// Service is the model service in use now.
	Service struct {
		Source   string `json:"source"` // pool, relay, anthropic, or "" for none
		Protocol string `json:"protocol"`
		Endpoint string `json:"endpoint"`
		Lines    int    `json:"lines"`
	} `json:"service"`
}

// AIUsageLine is one line on the usage page. A call from before the pool
// has no line: it is listed by the address it went to.
type AIUsageLine struct {
	RelayID   *int64 `json:"relay_id"`
	KeyID     *int64 `json:"key_id"`
	RelayName string `json:"relay_name"`
	KeyHint   string `json:"key_hint"`
	Endpoint  string `json:"endpoint"`
	AIUsageTotals
	Rate     int64 `json:"rate"`     // rate limited
	Switched int64 `json:"switched"` // the call went on to another line
	Millis   int   `json:"millis"`   // on average
}

func (a *App) aiGateway() *modelGateway {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.gateway
}

func usageTZ(tz string) string {
	if tz == "" {
		return "UTC"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return "UTC"
	}
	return tz
}

// AIUsage sums the calls the filter takes in.
func (a *App) AIUsage(ctx context.Context, f AIUsageFilter) (*AIUsageSummary, error) {
	where, args, err := f.where()
	if err != nil {
		return nil, err
	}
	out := &AIUsageSummary{Merchants: []AIUsageGroup{}, Stores: []AIUsageGroup{}, Features: []AIUsageGroup{}, Models: []AIUsageGroup{},
		Days: []AIUsageDay{}, Lines: []AIUsageLine{}, Steps: []AIUsageGroup{}}
	if g := a.aiGateway(); g.on() {
		out.Service.Lines = len(g.lines)
		if g.pooled {
			out.Service.Source = "pool"
		} else {
			l := g.lines[0]
			out.Service.Source, out.Service.Protocol, out.Service.Endpoint = l.source, l.protocol, l.host()
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT `+aiAgg+` FROM ai_calls c WHERE `+where, args...).Scan(out.Totals.dest()...); err != nil {
		return nil, err
	}
	out.Totals.sum()
	groups := func(sel, from, group string, limit int, into *[]AIUsageGroup, extra func(*AIUsageGroup) []any) error {
		rows, err := a.DB.Query(ctx, `SELECT `+sel+`, `+aiAgg+` FROM ai_calls c `+from+` WHERE `+where+
			` GROUP BY `+group+` ORDER BY sum(c.input_tokens + c.output_tokens + c.cache_read_tokens + c.cache_write_tokens) DESC, count(*) DESC LIMIT `+strconv.Itoa(limit), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var g AIUsageGroup
			if err := rows.Scan(append(extra(&g), g.dest()...)...); err != nil {
				return err
			}
			g.sum()
			*into = append(*into, g)
		}
		return rows.Err()
	}
	if err := groups(`COALESCE(c.merchant_id, 0), COALESCE(m.name, ''), count(DISTINCT c.branch_id)`,
		`LEFT JOIN merchants m ON m.id = c.merchant_id`, `1, 2`, 300, &out.Merchants,
		func(g *AIUsageGroup) []any { return []any{&g.ID, &g.Name, &g.Stores} }); err != nil {
		return nil, err
	}
	for i := range out.Merchants {
		out.Merchants[i].Key = strconv.FormatInt(out.Merchants[i].ID, 10)
		if out.Merchants[i].ID == 0 {
			out.Merchants[i].Key = "platform"
		}
	}
	if f.Merchant != "" || f.BranchID > 0 {
		if err := groups(`COALESCE(c.branch_id, 0), COALESCE(b.name, '')`, `LEFT JOIN branches b ON b.id = c.branch_id`, `1, 2`, 300,
			&out.Stores, func(g *AIUsageGroup) []any { return []any{&g.ID, &g.Name} }); err != nil {
			return nil, err
		}
	}
	if err := groups(`c.feature`, ``, `1`, 50, &out.Features, func(g *AIUsageGroup) []any { return []any{&g.Key} }); err != nil {
		return nil, err
	}
	if err := groups(`c.model`, ``, `1`, 50, &out.Models, func(g *AIUsageGroup) []any { return []any{&g.Key} }); err != nil {
		return nil, err
	}
	lines, err := a.DB.Query(ctx, `SELECT c.relay_id, c.relay_key_id, max(c.relay_name), max(c.key_hint),
			CASE WHEN c.relay_key_id IS NULL THEN c.endpoint ELSE '' END, `+aiAgg+`,
			count(*) FILTER (WHERE c.error_code = 'rate'), count(*) FILTER (WHERE c.switched), COALESCE(avg(c.millis) FILTER (WHERE NOT c.batch), 0)::int
		FROM ai_calls c WHERE `+where+` AND c.source <> 'stub'
		GROUP BY 1, 2, 5 ORDER BY count(*) DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	for lines.Next() {
		var l AIUsageLine
		if err := lines.Scan(append(append([]any{&l.RelayID, &l.KeyID, &l.RelayName, &l.KeyHint, &l.Endpoint}, l.dest()...),
			&l.Rate, &l.Switched, &l.Millis)...); err != nil {
			lines.Close()
			return nil, err
		}
		l.sum()
		out.Lines = append(out.Lines, l)
	}
	lines.Close()
	if err := lines.Err(); err != nil {
		return nil, err
	}
	if out.Months, err = a.aiMonths(ctx, f); err != nil {
		return nil, err
	}
	if err := a.assistUsage(ctx, f, where, args, out); err != nil {
		return nil, err
	}
	dayArgs := append(append([]any{}, args...), usageTZ(f.TZ))
	rows, err := a.DB.Query(ctx, `SELECT to_char(c.created_at AT TIME ZONE $`+strconv.Itoa(len(dayArgs))+`, 'YYYY-MM-DD'), count(*),
			COALESCE(sum(c.input_tokens + c.cache_read_tokens + c.cache_write_tokens), 0), COALESCE(sum(c.output_tokens), 0),
			COALESCE(sum(c.cost_usd), 0)::float8
		FROM ai_calls c WHERE `+where+` GROUP BY 1 ORDER BY 1`, dayArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d AIUsageDay
		if err := rows.Scan(&d.Day, &d.Calls, &d.InputTokens, &d.OutputTokens, &d.CostUSD); err != nil {
			return nil, err
		}
		d.Tokens = d.InputTokens + d.OutputTokens
		out.Days = append(out.Days, d)
	}
	return out, rows.Err()
}

// assistUsage fills the steps and the cost of an inquiry.
func (a *App) assistUsage(ctx context.Context, f AIUsageFilter, where string, args []any, out *AIUsageSummary) error {
	aw := where + ` AND c.feature IN ` + assistFeaturesAll
	rows, err := a.DB.Query(ctx, `SELECT CASE WHEN c.tier <> '' AND c.step <> 'try' THEN c.step || '_' || c.tier ELSE COALESCE(NULLIF(c.step, ''), 'other') END,
			`+aiAgg+` FROM ai_calls c WHERE `+aw+` GROUP BY 1 ORDER BY 1`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var g AIUsageGroup
		if err := rows.Scan(append([]any{&g.Key}, g.dest()...)...); err != nil {
			rows.Close()
			return err
		}
		g.sum()
		out.Steps = append(out.Steps, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	u := &AIAssistUsage{}
	var in, cached int64
	if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT split_part(c.detail, ' · ', 1)) FILTER (WHERE c.detail LIKE 'case %'),
			COALESCE(sum(c.input_tokens + c.cache_read_tokens + c.cache_write_tokens), 0), COALESCE(sum(c.cache_read_tokens), 0),
			count(*) FILTER (WHERE c.batch), COALESCE(sum(c.cost_usd) FILTER (WHERE c.feature <> 'assistant_debug'), 0)::float8
		FROM ai_calls c WHERE `+aw, args...).Scan(&u.Inquiries, &in, &cached, &u.BatchCalls, &u.CostUSD); err != nil {
		return err
	}
	// the inquiries the code closed alone, in the same stores and days
	var conds []string
	var gargs []any
	add := func(cond string, v any) {
		gargs = append(gargs, v)
		conds = append(conds, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(gargs))))
	}
	if f.From != nil {
		add("l.created_at >= ?", *f.From)
	}
	if f.To != nil {
		add("l.created_at < ?", *f.To)
	}
	switch {
	case f.Merchant == "platform":
		conds = append(conds, "k.kind = 'support'")
	case f.Merchant != "":
		id, _ := strconv.ParseInt(f.Merchant, 10, 64)
		add("b.merchant_id = ?", id)
	}
	if f.BranchID > 0 {
		add("k.branch_id = ?", f.BranchID)
	}
	gw := "l.step = 'gate'"
	if len(conds) > 0 {
		gw += " AND " + strings.Join(conds, " AND ")
	}
	if f.Feature == "" || f.Feature == "chat_assistant" || f.Feature == "support_assistant" {
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_call_logs l JOIN assist_cases k ON k.id = l.case_id
			LEFT JOIN branches b ON b.id = k.branch_id WHERE `+gw, gargs...).Scan(&u.Gated); err != nil {
			return err
		}
	}
	if len(out.Steps) == 0 && u.Gated == 0 {
		return nil
	}
	if in > 0 {
		u.CacheRatio = float64(cached) / float64(in)
	}
	if u.Inquiries > 0 {
		u.PerInquiry = u.CostUSD / float64(u.Inquiries)
	}
	out.Assistant = u
	return nil
}

// AICall is one call on the usage page.
type AICall struct {
	ID           int64     `json:"id"`
	StartedAt    time.Time `json:"started_at"`
	CreatedAt    time.Time `json:"created_at"`
	Feature      string    `json:"feature"`
	MerchantID   *int64    `json:"merchant_id"`
	MerchantName string    `json:"merchant_name"`
	BranchID     *int64    `json:"branch_id"`
	BranchName   string    `json:"branch_name"`
	BrandID      *int64    `json:"brand_id"`
	ActorKind    string    `json:"actor_kind"`
	ActorID      *int64    `json:"actor_id"`
	ActorName    string    `json:"actor_name"`
	RefKind      string    `json:"ref_kind"`
	RefID        *int64    `json:"ref_id"`
	RefItemID    *int64    `json:"ref_item_id"`
	Detail       string    `json:"detail"`
	Step         string    `json:"step"`
	Try          int       `json:"try"`
	Attempt      int       `json:"attempt"`
	Source       string    `json:"source"`
	Protocol     string    `json:"protocol"`
	Endpoint     string    `json:"endpoint"`
	Model        string    `json:"model"`
	ServedModel  string    `json:"served_model"`
	ResponseID   string    `json:"response_id"`
	RequestID    string    `json:"request_id"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
	CacheRead    int64     `json:"cache_read_tokens"`
	CacheWrite   int64     `json:"cache_write_tokens"`
	Tokens       int64     `json:"tokens"`
	UsageKnown   bool      `json:"usage_known"`
	CostUSD      *float64  `json:"cost_usd"`
	Millis       int       `json:"millis"`
	Status       string    `json:"status"`
	StopReason   string    `json:"stop_reason"`
	HTTPStatus   int       `json:"http_status"`
	ErrorCode    string    `json:"error_code"`
	Error        string    `json:"error"`
	Degraded     string    `json:"degraded"`
	RelayID      *int64    `json:"relay_id"`
	KeyID        *int64    `json:"key_id"`
	RelayName    string    `json:"relay_name"`
	KeyHint      string    `json:"key_hint"`
	Route        string    `json:"route"`
	CallGroup    string    `json:"call_group"`
	Switched     bool      `json:"switched"`
	PriceRatio   *float64  `json:"price_ratio"`
	// Switches is how many times the call moved to another line before
	// this request, on the usage page's list.
	Switches int `json:"switches"`
}

const aiCallCols = `c.id, c.started_at, c.created_at, c.feature, c.merchant_id, COALESCE(m.name, ''), c.branch_id, COALESCE(b.name, ''),
	c.brand_id, c.actor_kind, c.actor_id, c.actor_name, c.ref_kind, c.ref_id, c.ref_item_id, c.detail, c.step, c.try, c.attempt,
	c.source, c.protocol, c.endpoint, c.model, c.served_model, c.response_id, c.request_id, c.input_tokens, c.output_tokens,
	c.cache_read_tokens, c.cache_write_tokens, c.usage_known, c.cost_usd::float8, c.millis, c.status, c.stop_reason, c.http_status,
	c.error_code, c.error, c.degraded, c.relay_id, c.relay_key_id, c.relay_name, c.key_hint, c.route, c.call_group, c.switched,
	c.price_ratio::float8, CASE WHEN c.call_group = '' THEN 0 ELSE (SELECT count(*) FROM ai_calls p
		WHERE p.call_group = c.call_group AND p.id < c.id AND p.switched) END`

const aiCallFrom = ` FROM ai_calls c LEFT JOIN merchants m ON m.id = c.merchant_id LEFT JOIN branches b ON b.id = c.branch_id `

func scanAICall(row pgx.Row) (AICall, error) {
	var c AICall
	err := row.Scan(&c.ID, &c.StartedAt, &c.CreatedAt, &c.Feature, &c.MerchantID, &c.MerchantName, &c.BranchID, &c.BranchName,
		&c.BrandID, &c.ActorKind, &c.ActorID, &c.ActorName, &c.RefKind, &c.RefID, &c.RefItemID, &c.Detail, &c.Step, &c.Try, &c.Attempt,
		&c.Source, &c.Protocol, &c.Endpoint, &c.Model, &c.ServedModel, &c.ResponseID, &c.RequestID, &c.InputTokens, &c.OutputTokens,
		&c.CacheRead, &c.CacheWrite, &c.UsageKnown, &c.CostUSD, &c.Millis, &c.Status, &c.StopReason, &c.HTTPStatus,
		&c.ErrorCode, &c.Error, &c.Degraded, &c.RelayID, &c.KeyID, &c.RelayName, &c.KeyHint, &c.Route, &c.CallGroup, &c.Switched,
		&c.PriceRatio, &c.Switches)
	c.Tokens = c.InputTokens + c.OutputTokens + c.CacheRead + c.CacheWrite
	return c, err
}

func (a *App) queryAICalls(ctx context.Context, sql string, args ...any) ([]AICall, error) {
	rows, err := a.DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AICall{}
	for rows.Next() {
		c, err := scanAICall(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const aiCallsPage = 50

// AICallList is a page of calls, newest first.
type AICallList struct {
	Items []AICall `json:"items"`
	Total int64    `json:"total"`
}

func (a *App) AICalls(ctx context.Context, f AIUsageFilter) (*AICallList, error) {
	where, args, err := f.where()
	if err != nil {
		return nil, err
	}
	out := &AICallList{}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls c WHERE `+where, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	page := max(f.Page, 1)
	out.Items, err = a.queryAICalls(ctx, `SELECT `+aiCallCols+aiCallFrom+` WHERE `+where+
		fmt.Sprintf(` ORDER BY c.id DESC LIMIT %d OFFSET %d`, aiCallsPage, (page-1)*aiCallsPage), args...)
	return out, err
}

// AIImportTrace is the picture import a call read a picture for.
type AIImportTrace struct {
	ID           int64             `json:"id"`
	BranchID     int64             `json:"branch_id"`
	Status       string            `json:"status"`
	CreatedAt    time.Time         `json:"created_at"`
	AppliedAt    *time.Time        `json:"applied_at"`
	UndoneAt     *time.Time        `json:"undone_at"`
	Uploader     string            `json:"uploader"`
	CreatedCount int               `json:"created_count"`
	UpdatedCount int               `json:"updated_count"`
	Images       []AIImportPicture `json:"images"`
}

// AIImportPicture is one picture of that import.
type AIImportPicture struct {
	ID         int64  `json:"id"`
	Seq        int    `json:"seq"`
	Filename   string `json:"filename"`
	Status     string `json:"status"`
	Error      string `json:"error"`
	ItemCount  int    `json:"item_count"`
	Cached     bool   `json:"cached"`
	HasContent bool   `json:"has_content"`
}

// AICallDetail is one call with everything it can be traced back to.
type AICallDetail struct {
	Call AICall `json:"call"`
	// Trail are the requests of the same call, oldest first: the lines it
	// went through (§8.4).
	Trail []AICall `json:"trail"`
	// Related are all calls for the same record (the whole import), oldest first.
	Related       []AICall       `json:"related"`
	RelatedTotals *AIUsageTotals `json:"related_totals,omitempty"`
	Import        *AIImportTrace `json:"import,omitempty"`
	// Helper: the question of the helper the call answered (helper_support.go)
	Helper *HelperAskTrace `json:"helper,omitempty"`
}

func (a *App) AICallDetail(ctx context.Context, id int64, lang string) (*AICallDetail, error) {
	c, err := scanAICall(a.DB.QueryRow(ctx, `SELECT `+aiCallCols+aiCallFrom+` WHERE c.id = $1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	out := &AICallDetail{Call: c, Related: []AICall{}, Trail: []AICall{}}
	if c.CallGroup != "" {
		if out.Trail, err = a.queryAICalls(ctx, `SELECT `+aiCallCols+aiCallFrom+` WHERE c.call_group = $1 ORDER BY c.id LIMIT 50`,
			c.CallGroup); err != nil {
			return nil, err
		}
	}
	if c.RefKind == "" || c.RefID == nil {
		return out, nil
	}
	if out.Related, err = a.queryAICalls(ctx, `SELECT `+aiCallCols+aiCallFrom+` WHERE c.ref_kind = $1 AND c.ref_id = $2
		ORDER BY c.id LIMIT 500`, c.RefKind, *c.RefID); err != nil {
		return nil, err
	}
	var t AIUsageTotals
	if err := a.DB.QueryRow(ctx, `SELECT `+aiAgg+` FROM ai_calls c WHERE c.ref_kind = $1 AND c.ref_id = $2`, c.RefKind, *c.RefID).
		Scan(t.dest()...); err != nil {
		return nil, err
	}
	t.sum()
	out.RelatedTotals = &t
	if c.RefKind == "helper_ask" {
		out.Helper, err = a.helperAskTrace(ctx, *c.RefID, lang)
		return out, err
	}
	if c.RefKind != "menu_import" {
		return out, nil
	}
	im := &AIImportTrace{Images: []AIImportPicture{}}
	err = a.DB.QueryRow(ctx, `SELECT m.id, m.branch_id, m.status, m.created_at, m.applied_at, m.undone_at,
			CASE WHEN m.uploader <> '' THEN m.uploader ELSE COALESCE((SELECT display_name FROM users WHERE id = m.uploaded_by), '') END,
			m.created_count, m.updated_count
		FROM menu_imports m WHERE m.id = $1`, *c.RefID).
		Scan(&im.ID, &im.BranchID, &im.Status, &im.CreatedAt, &im.AppliedAt, &im.UndoneAt, &im.Uploader, &im.CreatedCount, &im.UpdatedCount)
	if isNoRows(err) {
		return out, nil // the import is gone; the calls stay
	} else if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id, seq, filename, status, error, item_count, cached, content IS NOT NULL
		FROM menu_import_images WHERE import_id = $1 ORDER BY seq`, im.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p AIImportPicture
		if err := rows.Scan(&p.ID, &p.Seq, &p.Filename, &p.Status, &p.Error, &p.ItemCount, &p.Cached, &p.HasContent); err != nil {
			return nil, err
		}
		im.Images = append(im.Images, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.Import = im
	return out, nil
}

// aiExportMax is the most rows one export holds.
const aiExportMax = 100000

// AICallsCSV writes the calls the filter takes in, for checking against the
// relay's own bill. Opens in Excel (UTF-8 with a byte order mark).
func (a *App) AICallsCSV(ctx context.Context, f AIUsageFilter) ([]byte, error) {
	where, args, err := f.where()
	if err != nil {
		return nil, err
	}
	calls, err := a.queryAICalls(ctx, `SELECT `+aiCallCols+aiCallFrom+` WHERE `+where+fmt.Sprintf(` ORDER BY c.id LIMIT %d`, aiExportMax), args...)
	if err != nil {
		return nil, err
	}
	loc, _ := time.LoadLocation(usageTZ(f.TZ))
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"编号", "时间", "商户", "门店", "用途", "操作人", "关联", "说明", "第几次", "模型", "实际模型",
		"输入", "输出", "缓存读", "缓存写", "合计", "估算费用(USD)", "用时(ms)", "状态", "错误", "回复编号", "请求号", "来源", "协议", "服务地址",
		"中转站", "密钥后四位", "挑选原因", "调用编号", "倍率"})
	id := func(p *int64) string {
		if p == nil {
			return ""
		}
		return strconv.FormatInt(*p, 10)
	}
	for _, c := range calls {
		merchant := c.MerchantName
		if c.MerchantID == nil {
			merchant = "平台"
		}
		ref := ""
		if c.RefKind != "" {
			ref = c.RefKind + "#" + id(c.RefID)
			if c.RefItemID != nil {
				ref += "/" + id(c.RefItemID)
			}
		}
		cost := ""
		if c.CostUSD != nil {
			cost = strconv.FormatFloat(*c.CostUSD, 'f', 6, 64)
		}
		errText := c.ErrorCode
		if c.Error != "" {
			errText += " " + c.Error
		}
		_ = w.Write(csvRow([]string{strconv.FormatInt(c.ID, 10), c.CreatedAt.In(loc).Format("2006-01-02 15:04:05"), merchant, c.BranchName,
			c.Feature, c.ActorName, ref, c.Detail, fmt.Sprintf("%d/%d", max(c.Try, 1), c.Attempt), c.Model, c.ServedModel,
			strconv.FormatInt(c.InputTokens, 10), strconv.FormatInt(c.OutputTokens, 10), strconv.FormatInt(c.CacheRead, 10),
			strconv.FormatInt(c.CacheWrite, 10), strconv.FormatInt(c.Tokens, 10), cost, strconv.Itoa(c.Millis), c.Status,
			strings.TrimSpace(errText), c.ResponseID, c.RequestID, c.Source, c.Protocol, c.Endpoint,
			c.RelayName, c.KeyHint, c.Route, c.CallGroup, ratioText(c.PriceRatio)}))
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func ratioText(p *float64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatFloat(*p, 'f', -1, 64)
}

// ---- trying the service out ----

// AITestResult is what the settings page's test button shows.
type AITestResult struct {
	OK           bool     `json:"ok"`
	Error        string   `json:"error"`
	ErrorCode    string   `json:"error_code"`
	HTTPStatus   int      `json:"http_status"`
	Source       string   `json:"source"`
	Protocol     string   `json:"protocol"`
	URL          string   `json:"url"`
	Model        string   `json:"model"`
	ServedModel  string   `json:"served_model"`
	Reply        string   `json:"reply"`
	ResponseID   string   `json:"response_id"`
	RequestID    string   `json:"request_id"`
	Millis       int64    `json:"millis"`
	InputTokens  int64    `json:"input_tokens"`
	OutputTokens int64    `json:"output_tokens"`
	CostUSD      *float64 `json:"cost_usd"`
	// the line that answered (or was tried)
	KeyID     int64  `json:"key_id,omitempty"`
	RelayName string `json:"relay_name,omitempty"`
	KeyHint   string `json:"key_hint,omitempty"`
}

func (a *App) adminName(ctx context.Context, id int64) string {
	var name string
	_ = a.DB.QueryRow(ctx, `SELECT display_name FROM users WHERE id = $1`, id).Scan(&name)
	return name
}

// adminUse is a call an administrator made from the back office.
func (a *App) adminUse(ctx context.Context, actor AdminActor, feature string) context.Context {
	return withAIUse(ctx, AIUse{Feature: feature, ActorKind: "admin", ActorID: actor.ID, ActorName: a.adminName(ctx, actor.ID)})
}

// TryModelService asks the model service in use for a one-word answer, so
// that an administrator sees whether the relays, the keys and the model's
// name work. model "" is the model pictures are read with. line, when set,
// is the one key to try (a relay's test).
func (a *App) TryModelService(ctx context.Context, actor AdminActor, model string) (*AITestResult, error) {
	return a.tryLine(ctx, actor, model, 0, "relay_test")
}

func (a *App) tryLine(ctx context.Context, actor AdminActor, model string, line int64, feature string) (*AITestResult, error) {
	g := a.aiGateway()
	if !g.on() && line == 0 {
		return nil, Err(http.StatusServiceUnavailable, "AI_OFF", "no model service is set up")
	}
	model = strings.TrimSpace(model)
	if model == "" {
		if r, ok := a.menuReader().(*modelMenuReader); ok {
			model = r.model
		} else {
			model = defaultVisionModel
		}
	}
	if !validModelName(model) {
		return nil, ErrValidation("model is not a model name")
	}
	uctx := withAIUse(ctx, AIUse{Feature: feature, ActorKind: "system"})
	if actor.ID != 0 {
		uctx = a.adminUse(ctx, actor, feature)
	}
	cctx, cancel := context.WithTimeout(uctx, 90*time.Second)
	defer cancel()
	out := &AITestResult{Model: model, KeyID: line}
	if l := g.line(line); l != nil {
		out.Source, out.Protocol, out.URL, out.RelayName, out.KeyHint = l.source, l.protocol, l.endpointURL(), l.relayName, l.hint
	} else if g != nil && g.pooled {
		out.Source = "pool"
	} else if g != nil && len(g.lines) > 0 {
		out.Source, out.Protocol, out.URL = g.lines[0].source, g.lines[0].protocol, g.lines[0].endpointURL()
	}
	start := time.Now()
	res, err := g.Call(cctx, aiRequest{Model: model, MaxTokens: 1024, Effort: "low", Line: line,
		System: "You check that a connection works. Reply with the single word OK.",
		Parts:  []aiPart{{Text: "Reply with OK."}}})
	out.Millis = time.Since(start).Milliseconds()
	if err != nil {
		ae := asAIError(err)
		out.Error, out.ErrorCode, out.HTTPStatus, out.RequestID = ae.Msg, ae.Code, ae.Status, ae.RequestID
	} else {
		out.OK = true
		out.ServedModel, out.ResponseID, out.RequestID = res.Model, res.ID, res.RequestID
		out.Reply = firstRunes(strings.TrimSpace(res.Text), 200)
		out.InputTokens, out.OutputTokens = res.promptTokens(), res.OutputTokens
		if l := g.line(res.KeyID); l != nil {
			out.KeyID, out.RelayName, out.KeyHint = l.keyID, l.relayName, l.hint
			out.Source, out.Protocol, out.URL = l.source, l.protocol, l.endpointURL()
			if c, ok := aiCost(model, res.InputTokens, res.OutputTokens, res.CacheRead, res.CacheWrite); ok {
				c *= l.ratio
				out.CostUSD = &c
			}
		}
		if res.Stop == "refusal" {
			out.OK, out.ErrorCode = false, "refused"
		}
	}
	if out.OK && g != nil && !g.pooled {
		// what the environment's service offers, for the drop-downs of the
		// models tab and the batches (docs/MESSAGE_ASSISTANT_COST_DESIGN.md
		// §5.2); a relay's test reads its own
		a.readServiceInfo(context.WithoutCancel(ctx))
	}
	if actor.ID == 0 {
		return out, nil
	}
	return out, adminAudit(context.WithoutCancel(ctx), a.DB, actor, "ai.test", "settings", 0, map[string]any{
		"ok": out.OK, "model": model, "source": out.Source, "relay": out.RelayName, "key": out.KeyHint, "error": out.ErrorCode})
}

// RelayModels lists the models of the pool (§9): with relays, what their
// tests read and what the administrator listed; with the environment's
// line, what it offers now.
func (a *App) RelayModels(ctx context.Context) ([]string, error) {
	g := a.aiGateway()
	if g != nil && g.pooled {
		v, err := a.AIModelUnion(ctx)
		if err != nil {
			return nil, err
		}
		out := []string{}
		for _, m := range v.Items {
			out = append(out, m.Model)
		}
		return out, nil
	}
	if !g.on() {
		return nil, Err(http.StatusServiceUnavailable, "AI_OFF", "no model service is set up")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	list, err := g.lines[0].listModels(ctx)
	if err != nil {
		ae := asAIError(err)
		return nil, ErrD(http.StatusBadGateway, "AI_MODELS_FAILED", ae.Error(), map[string]any{"status": ae.Status, "code": ae.Code})
	}
	if list == nil {
		list = []string{}
	}
	return list, nil
}

// csvRow keeps a spreadsheet from taking a cell for a formula
// (docs/SECURITY_REVIEW_NEW_MODULES.md R38): text that starts with = + - @
// or a tab gets an apostrophe in front; numbers stay numbers.
func csvRow(cells []string) []string {
	for i, c := range cells {
		if c != "" && strings.ContainsRune("=+-@\t\r", rune(c[0])) {
			if _, err := strconv.ParseFloat(c, 64); err != nil {
				cells[i] = "'" + c
			}
		}
	}
	return cells
}
