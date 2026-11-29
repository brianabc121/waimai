package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/brianabc121/waimai/internal/config"
)

// Every call to a language model goes through one gateway
// (docs/AI_USAGE_DESIGN.md): the token relay the platform set up in the back
// office, or Anthropic itself with the platform's own key. Each request it
// sends, a resend or a failure too, is put down in ai_calls against the
// store and the work it was for, so that the platform sees who used how many
// tokens on what.

// AIUse says what a model call is for. The caller puts it on the context
// (withAIUse) before calling; the gateway writes it on every request it sends.
type AIUse struct {
	// Feature: menu_image_read, vision_test, relay_test, translate_menu,
	// translate_platform, translate_ui, ...
	Feature string
	// MerchantID may be left out when BranchID is given; both empty is the
	// platform's own use.
	MerchantID int64
	BranchID   int64
	BrandID    int64
	ActorKind  string // staff, admin, system
	ActorID    int64
	ActorName  string
	// RefKind, RefID and RefItemID name the record the call was for: a
	// picture import (menu_import, the import, the picture).
	RefKind   string
	RefID     int64
	RefItemID int64
	// Detail is what this one call was, in words: a file name, "zh→en · 50".
	Detail string
	// Step is the part of a larger piece of work: top, bottom (the two halves
	// of a crowded picture).
	Step string
	// Try counts the caller's own tries at the same work, from 1.
	Try int
	// Tier is the message assistant's reply tier: s, m or l.
	Tier string
	// Batch: the call went in a batch, at half price.
	Batch bool
}

type aiUseKey struct{}

func withAIUse(ctx context.Context, u AIUse) context.Context {
	return context.WithValue(ctx, aiUseKey{}, u)
}

func aiUseFrom(ctx context.Context) AIUse {
	u, _ := ctx.Value(aiUseKey{}).(AIUse)
	return u
}

// withAIDetail, withAIStep and withAITry change one field of the use.
func withAIDetail(ctx context.Context, detail string) context.Context {
	u := aiUseFrom(ctx)
	u.Detail = detail
	return withAIUse(ctx, u)
}

func withAIStep(ctx context.Context, step string) context.Context {
	u := aiUseFrom(ctx)
	u.Step = step
	return withAIUse(ctx, u)
}

func withAITry(ctx context.Context, try int) context.Context {
	u := aiUseFrom(ctx)
	u.Try = try
	return withAIUse(ctx, u)
}

// aiPart is a piece of the one user message: a text, or a picture or a PDF.
type aiPart struct {
	Text      string
	Data      []byte
	MediaType string // image/jpeg, image/png, application/pdf
	Filename  string
	// Cache puts a cache point after this part: the next call that starts
	// with the same text reads it from the cache. Only the Anthropic
	// protocol takes it.
	Cache bool
}

// aiRequest is one question to a model.
type aiRequest struct {
	Model     string
	System    string
	Parts     []aiPart
	MaxTokens int
	// Schema, when set, is the shape of the one JSON object the reply is.
	Schema     map[string]any
	SchemaName string
	// Effort is low, medium or high; only the Anthropic protocol takes it.
	Effort string
	// Fallback lets another model answer a request the model declines, inside
	// the same call. Only Anthropic itself takes it.
	Fallback bool
	// Retries is how many times a failure that may pass is sent again.
	Retries int
	// CacheSystem puts a cache point after the system prompt.
	CacheSystem bool
}

// cached reports whether the request asks for a cache point anywhere.
func (r aiRequest) cached() bool {
	if r.CacheSystem {
		return true
	}
	for _, p := range r.Parts {
		if p.Cache {
			return true
		}
	}
	return false
}

// aiResult is the model's answer.
type aiResult struct {
	Text string
	Stop string // end, max_tokens, refusal
	// Model is the model that answered, as the service says; ID the
	// service's number for the answer.
	Model string
	ID    string
	// RequestID is the request's number in the response headers.
	RequestID string
	// InputTokens leaves out what was read from or written to the cache.
	InputTokens  int64
	OutputTokens int64
	CacheRead    int64
	CacheWrite   int64
	UsageKnown   bool
}

// promptTokens is everything the model read.
func (r *aiResult) promptTokens() int64 { return r.InputTokens + r.CacheRead + r.CacheWrite }

// aiError is a failed call.
type aiError struct {
	// Code: off, auth, not_found, rate, server, bad_request, network,
	// timeout, bad_reply, unsupported.
	Code      string
	Status    int
	Transient bool
	Msg       string
	RequestID string
}

func (e *aiError) Error() string {
	s := e.Code
	if e.Status != 0 {
		s += fmt.Sprintf(" (%d)", e.Status)
	}
	if e.Msg != "" {
		s += ": " + e.Msg
	}
	return s
}

func asAIError(err error) *aiError {
	var ae *aiError
	if errors.As(err, &ae) {
		return ae
	}
	return &aiError{Code: "network", Transient: true, Msg: shortError(err.Error())}
}

func aiErrorForStatus(status int, msg, requestID string) *aiError {
	e := &aiError{Status: status, Msg: shortError(msg), RequestID: requestID}
	switch {
	case status == 401 || status == 403:
		e.Code = "auth"
	case status == 404:
		e.Code = "not_found"
	case status == 408 || status == 409 || status == 429:
		e.Code, e.Transient = "rate", true
	case status >= 500:
		e.Code, e.Transient = "server", true
	case status == 400 || status == 413 || status == 422:
		e.Code = "bad_request"
	default:
		e.Code = "server"
	}
	return e
}

// secretLike hides anything that looks like a key in an error message, in
// case a relay echoes one back.
var secretLike = regexp.MustCompile(`(?i)(sk-[a-z0-9_\-]{6,}|bearer\s+[a-z0-9._\-]{8,}|key[=:]\s*[a-z0-9._\-]{8,})`)

func shortError(s string) string {
	s = secretLike.ReplaceAllString(strings.TrimSpace(s), "•••")
	return firstRunes(s, 300)
}

// ---- the gateway ----

// modelGateway is the model service in use. With nothing set up it still
// exists, so that the stand-ins of tests put their calls down too, but
// Call fails with "off".
type modelGateway struct {
	// source: relay, anthropic (Anthropic itself) or "" (nothing set up).
	source   string
	protocol string // anthropic or openai
	baseURL  string // what the paths are added to
	key      string
	anth     anthropic.Client
	http     *http.Client
	// rec writes a call down; nil for a gateway that only names the service.
	rec func(context.Context, *aiCallRecord)
	// backoff, when set, replaces the wait before a resend (tests).
	backoff time.Duration
	// what the service turned down, shared by every gateway the App builds
	// for the same service (see shareLearned)
	*aiLearned
}

// aiLearned is what a service turned down, learned when a request went
// through without it, so that later requests leave it out at once.
type aiLearned struct {
	mu      sync.Mutex
	dropped map[string]bool
	// maxOut caps the answer's length once the service refused a longer one.
	maxOut int
}

func newAILearned() *aiLearned { return &aiLearned{dropped: map[string]bool{}} }

// shareLearned gives g what an earlier gateway to the same service learned.
// Saving any key builds a new gateway, and a reload can put one in place
// while a call on the one before is still running; sharing the state by
// service (address, format and key) means nothing learned is lost either way.
func shareLearned(pool map[string]*aiLearned, g *modelGateway) {
	if !g.on() {
		return
	}
	sum := sha256.Sum256([]byte(g.source + "\x00" + g.protocol + "\x00" + g.baseURL + "\x00" + g.key))
	id := hex.EncodeToString(sum[:])
	if l, ok := pool[id]; ok {
		g.aiLearned = l
	} else {
		pool[id] = g.aiLearned
	}
}

const anthropicBaseURL = "https://api.anthropic.com"

// aiRetryWait, when set, replaces the wait before a resend (tests).
var aiRetryWait time.Duration

func validRelayProtocol(p string) bool { return p == "anthropic" || p == "openai" }

// relayBase turns the address an administrator typed into the one requests
// are built on: for the Anthropic protocol the part before /v1/messages, for
// OpenAI the part before /chat/completions (with /v1 when no path is given).
func relayBase(protocol, raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return "", errors.New("AI_RELAY_BASE_URL must be an http(s) address such as https://relay.example.com")
	}
	u.RawQuery, u.Fragment = "", ""
	p := strings.TrimRight(u.Path, "/")
	if protocol == "openai" {
		p = strings.TrimSuffix(p, "/chat/completions")
		if p == "" {
			p = "/v1"
		}
	} else {
		p = strings.TrimSuffix(p, "/messages")
		p = strings.TrimSuffix(p, "/v1")
	}
	u.Path = p
	return strings.TrimRight(u.String(), "/"), nil
}

// endpointURL is where a question goes, to show on the settings page.
func (g *modelGateway) endpointURL() string {
	if !g.on() {
		return ""
	}
	if g.protocol == "openai" {
		return g.baseURL + "/chat/completions"
	}
	return g.baseURL + "/v1/messages"
}

// host is the service's address without the path, for the usage records.
func (g *modelGateway) host() string {
	if u, err := url.Parse(g.baseURL); err == nil {
		return u.Host
	}
	return ""
}

func newModelGateway(cfg config.Config) (*modelGateway, error) {
	g := &modelGateway{aiLearned: newAILearned(), http: &http.Client{}}
	base, key := strings.TrimSpace(cfg.AIRelayBaseURL), strings.TrimSpace(cfg.AIRelayAPIKey)
	switch {
	case base != "":
		g.source, g.protocol = "relay", strings.ToLower(strings.TrimSpace(cfg.AIRelayProtocol))
		if g.protocol == "" {
			g.protocol = "anthropic"
		}
		if !validRelayProtocol(g.protocol) {
			return nil, errors.New("AI_RELAY_PROTOCOL must be anthropic or openai")
		}
		var err error
		if g.baseURL, err = relayBase(g.protocol, base); err != nil {
			return nil, err
		}
		g.key = key
	case key != "":
		return nil, errors.New("AI_RELAY_API_KEY is set but AI_RELAY_BASE_URL is missing")
	case cfg.AnthropicAPIKey != "":
		g.source, g.protocol, g.baseURL, g.key = "anthropic", "anthropic", anthropicBaseURL, cfg.AnthropicAPIKey
	default:
		return g, nil
	}
	if g.protocol == "anthropic" {
		// Nothing from the server's environment (ANTHROPIC_BASE_URL and the
		// like): the back office says where calls go.
		opts := []option.RequestOption{option.WithoutEnvironmentDefaults(), option.WithBaseURL(g.baseURL + "/"),
			option.WithMaxRetries(0)}
		if g.key != "" {
			opts = append(opts, option.WithAPIKey(g.key))
			if g.source == "relay" {
				// relays read the key from either header
				opts = append(opts, option.WithHeader("x-api-key", g.key))
			}
		}
		g.anth = anthropic.NewClient(opts...)
	}
	return g, nil
}

func (g *modelGateway) on() bool { return g != nil && g.source != "" }

// reqOpts is what a request asks the service for beyond the question.
type reqOpts struct {
	fallback    bool
	effort      string
	schema      string // native (Anthropic) / json_schema / json_object (OpenAI), prompt, or "" for none
	streamUsage bool   // OpenAI: ask for the usage at the end of the stream
	maxTokens   int
	cache       bool // Anthropic: the cache points the request asks for
}

func (o reqOpts) dropped(first reqOpts) string {
	var out []string
	if first.fallback && !o.fallback {
		out = append(out, "fallback")
	}
	if first.effort != "" && o.effort == "" {
		out = append(out, "effort")
	}
	if first.schema != o.schema {
		out = append(out, "schema:"+o.schema)
	}
	if first.streamUsage && !o.streamUsage {
		out = append(out, "stream_usage")
	}
	if first.maxTokens != o.maxTokens {
		out = append(out, fmt.Sprintf("max_tokens:%d", o.maxTokens))
	}
	if first.cache && !o.cache {
		out = append(out, "cache")
	}
	return strings.Join(out, ",")
}

// first is the fullest request this service may take.
func (g *modelGateway) first(req aiRequest) reqOpts {
	g.mu.Lock()
	defer g.mu.Unlock()
	o := reqOpts{maxTokens: req.MaxTokens}
	if o.maxTokens <= 0 {
		o.maxTokens = 4096
	}
	if g.maxOut > 0 && o.maxTokens > g.maxOut {
		o.maxTokens = g.maxOut
	}
	if g.protocol == "anthropic" {
		o.fallback = req.Fallback && g.source == "anthropic" && !g.dropped["fallback"]
		if req.Effort != "" && !g.dropped["effort"] {
			o.effort = req.Effort
		}
		o.cache = req.cached() && !g.dropped["cache"]
		if req.Schema != nil {
			o.schema = "native"
			if g.dropped["schema:native"] {
				o.schema = "prompt"
			}
		}
		return o
	}
	o.streamUsage = !g.dropped["stream_usage"]
	if req.Schema != nil {
		switch {
		case !g.dropped["schema:json_schema"]:
			o.schema = "json_schema"
		case !g.dropped["schema:json_object"]:
			o.schema = "json_object"
		default:
			o.schema = "prompt"
		}
	}
	return o
}

// degrade is the next request to try after the service refused this one as
// malformed: leave out first what the error names, else the next thing in
// order. keys say what was left out; ok is false when nothing is left.
func (g *modelGateway) degrade(o reqOpts, msg string) (next reqOpts, keys []string, ok bool) {
	m := strings.ToLower(msg)
	if g.protocol == "anthropic" {
		if strings.Contains(m, "output_config") && (o.effort != "" || o.schema == "native") {
			// The service takes no output_config at all: later requests
			// leave out both of its parts, whichever this one had.
			o.effort = ""
			if o.schema == "native" {
				o.schema = "prompt"
			}
			return o, []string{"effort", "schema:native"}, true
		}
		switch {
		case o.cache && (strings.Contains(m, "cache_control") || strings.Contains(m, "cache control")):
			o.cache = false
			return o, []string{"cache"}, true
		case o.fallback && strings.Contains(m, "fallback"):
			o.fallback = false
			return o, []string{"fallback"}, true
		case o.effort != "" && strings.Contains(m, "effort"):
			o.effort = ""
			return o, []string{"effort"}, true
		case o.schema == "native" && (strings.Contains(m, "format") || strings.Contains(m, "schema")):
			o.schema = "prompt"
			return o, []string{"schema:native"}, true
		case o.fallback:
			o.fallback = false
			return o, []string{"fallback"}, true
		case o.cache:
			o.cache = false
			return o, []string{"cache"}, true
		case o.effort != "":
			o.effort = ""
			return o, []string{"effort"}, true
		case o.schema == "native":
			o.schema = "prompt"
			return o, []string{"schema:native"}, true
		}
		return o, nil, false
	}
	step := func() (reqOpts, []string, bool) {
		switch o.schema {
		case "json_schema":
			o.schema = "json_object"
			return o, []string{"schema:json_schema"}, true
		case "json_object":
			o.schema = "prompt"
			return o, []string{"schema:json_object"}, true
		}
		return o, nil, false
	}
	switch {
	case (strings.Contains(m, "max_tokens") || strings.Contains(m, "max_completion_tokens")) && o.maxTokens > 4096:
		o.maxTokens = max(4096, min(o.maxTokens/2, 16384))
		return o, []string{fmt.Sprintf("max_tokens:%d", o.maxTokens)}, true
	case o.streamUsage && strings.Contains(m, "stream_options"):
		o.streamUsage = false
		return o, []string{"stream_usage"}, true
	}
	if next, k, ok := step(); ok {
		return next, k, true
	}
	if o.streamUsage {
		o.streamUsage = false
		return o, []string{"stream_usage"}, true
	}
	return o, nil, false
}

func (g *modelGateway) learn(keys []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, k := range keys {
		if n, ok := strings.CutPrefix(k, "max_tokens:"); ok {
			var v int
			if _, err := fmt.Sscanf(n, "%d", &v); err == nil && v > 0 {
				g.maxOut = v
			}
			continue
		}
		g.dropped[k] = true
	}
}

// Call asks the model. Each request sent is written down.
func (g *modelGateway) Call(ctx context.Context, req aiRequest) (*aiResult, error) {
	if !g.on() {
		return nil, &aiError{Code: "off", Msg: "no model service is set up"}
	}
	attempt := 0
	for try := 0; ; try++ {
		res, err := g.send(ctx, req, &attempt)
		if err == nil {
			return res, nil
		}
		ae := asAIError(err)
		if !ae.Transient || try >= req.Retries || ctx.Err() != nil {
			return nil, err
		}
		wait := g.backoff
		if wait == 0 {
			wait = aiRetryWait
		}
		if wait == 0 {
			wait = time.Duration(2<<try) * time.Second
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(wait):
		}
	}
}

// send makes the request, leaving out what the service turns down.
func (g *modelGateway) send(ctx context.Context, req aiRequest, attempt *int) (*aiResult, error) {
	first := g.first(req)
	o := first
	var learned []string
	for {
		*attempt++
		start := time.Now()
		var res *aiResult
		var meta callMeta
		var err error
		if g.protocol == "openai" {
			res, meta, err = g.openaiOnce(ctx, req, o)
		} else {
			res, meta, err = g.anthropicOnce(ctx, req, o)
		}
		g.record(ctx, req, o.dropped(first), *attempt, start, res, meta, err)
		if err == nil {
			if len(learned) > 0 {
				g.learn(learned)
			}
			return res, nil
		}
		ae := asAIError(err)
		if ae.Code != "bad_request" || *attempt >= 6 {
			return nil, err
		}
		next, keys, ok := g.degrade(o, ae.Msg)
		if !ok {
			return nil, err
		}
		o, learned = next, append(learned, keys...)
	}
}

// callMeta is what the HTTP exchange said besides the answer.
type callMeta struct {
	status   int
	upstream string // the request number in a response header
}

func requestIDOf(h http.Header) string {
	for _, k := range []string{"request-id", "x-request-id", "x-oneapi-request-id", "x-new-api-request-id", "cf-ray"} {
		if v := h.Get(k); v != "" {
			return firstRunes(v, 120)
		}
	}
	return ""
}

// jsonInstruction is added to the system prompt when the service cannot be
// held to a schema: the model is asked for the JSON in words.
func jsonInstruction(schema map[string]any) string {
	b, _ := json.Marshal(schema)
	return "\n\nReply with one JSON object and nothing else (no code fence, no explanation). It must match this JSON Schema:\n" + string(b)
}

// replyJSON takes the JSON object out of a reply that may have text or a
// code fence around it.
func replyJSON(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "{") && json.Valid([]byte(s)) {
		return s
	}
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}

// ---- prices, for the estimate on the usage page ----

// aiPrice is what a million tokens cost in US dollars at Anthropic's list
// prices. A relay bills by its own rules: the estimate is a reference.
type aiPrice struct{ in, out, cacheRead float64 }

// aiPrices are matched in order against the model's name, so the longer
// names come first.
var aiPrices = []struct {
	match string
	p     aiPrice
}{
	{"fable-5-2", aiPrice{8, 40, 0.20}}, {"mythos-5-2", aiPrice{8, 40, 0.20}},
	{"fable-5", aiPrice{10, 50, 1}}, {"mythos-5", aiPrice{10, 50, 1}},
	{"opus-5-5", aiPrice{4, 20, 0.20}}, {"opus-5", aiPrice{5, 25, 0.50}},
	{"opus-4", aiPrice{5, 25, 0.50}},
	{"sonnet-5-5", aiPrice{2, 10, 0.10}}, {"sonnet-5", aiPrice{2, 10, 0.20}},
	{"sonnet-4", aiPrice{3, 15, 0.30}},
	{"haiku-5-5", aiPrice{0.10, 0.50, 0.01}}, {"haiku-4", aiPrice{1, 5, 0.10}},
}

// customPrices are the prices administrators typed for models (the setting
// AI_MODEL_PRICES): models of other makers behind a relay, or a relay's own
// prices. They come before the built-in list (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.2).
var customPrices atomic.Pointer[map[string]aiPrice]

// AIModelPrice is one model's price as administrators type it, in US dollars
// a million tokens.
type AIModelPrice struct {
	In        float64 `json:"in"`
	Out       float64 `json:"out"`
	CacheRead float64 `json:"cache_read"`
}

// parseModelPrices reads AI_MODEL_PRICES: {"model": {"in":…, "out":…, "cache_read":…}}.
func parseModelPrices(v string) (map[string]AIModelPrice, error) {
	out := map[string]AIModelPrice{}
	if strings.TrimSpace(v) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		return nil, errors.New("AI_MODEL_PRICES must be JSON such as {\"qwen-max\":{\"in\":1.6,\"out\":6.4,\"cache_read\":0.4}}")
	}
	if len(out) > 200 {
		return nil, errors.New("AI_MODEL_PRICES: 200 models at most")
	}
	for m, p := range out {
		if !validModelName(m) {
			return nil, fmt.Errorf("AI_MODEL_PRICES: %q is not a model name", m)
		}
		for _, v := range []float64{p.In, p.Out, p.CacheRead} {
			if v < 0 || v > 10000 || math.IsNaN(v) {
				return nil, fmt.Errorf("AI_MODEL_PRICES: the prices of %s must be from 0 to 10000 dollars a million tokens", m)
			}
		}
	}
	return out, nil
}

// useModelPrices puts the typed prices in use; a value that does not read
// leaves none.
func useModelPrices(v string) {
	in, err := parseModelPrices(v)
	m := map[string]aiPrice{}
	if err == nil {
		for k, p := range in {
			m[strings.ToLower(k)] = aiPrice{in: p.In, out: p.Out, cacheRead: p.CacheRead}
		}
	}
	customPrices.Store(&m)
}

func priceOf(model string) (aiPrice, bool) {
	if c := customPrices.Load(); c != nil {
		if p, ok := (*c)[strings.ToLower(strings.TrimSpace(model))]; ok {
			return p, true
		}
	}
	m := strings.ReplaceAll(strings.ToLower(model), ".", "-")
	for _, e := range aiPrices {
		if strings.Contains(m, e.match) {
			return e.p, true
		}
	}
	return aiPrice{}, false
}

// aiCost estimates a call; ok is false for a model without a known price.
// Writing to the cache costs a quarter more than reading normally.
func aiCost(model string, in, out, cacheRead, cacheWrite int64) (float64, bool) {
	p, ok := priceOf(model)
	if !ok {
		return 0, false
	}
	return (float64(in)*p.in + float64(out)*p.out + float64(cacheRead)*p.cacheRead + float64(cacheWrite)*p.in*1.25) / 1e6, true
}

// validModelName is a model's name as a relay may spell it.
var modelNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,99}$`)

func validModelName(v string) bool { return modelNameRe.MatchString(v) && utf8.ValidString(v) }
