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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/safeurl"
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
	// Priority, when set, replaces the use's place when the relay pool is
	// busy: realtime, normal or background (aiPriority).
	Priority string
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
	// Retries is how many times a failure that may pass is sent again. With
	// more than one line in the pool the call moves to another line instead.
	Retries int
	// CacheSystem puts a cache point after the system prompt.
	CacheSystem bool
	// Line, when set, is the key (ai_relay_keys.id) the request must go
	// through: a relay's test, the debug page's comparisons, a batch.
	Line int64
	// WebSearch lets the model search the web and say which pages it read
	// (docs/GEO_DESIGN.md §8.3): Anthropic's web search tool, or
	// web_search_options in the OpenAI format (OpenAI's search models,
	// Perplexity's Sonar). It is never left out to get an answer: a service
	// that turns it down fails the call. Place is where the asker is.
	WebSearch bool
	Place     aiPlace
}

// aiPlace is where the one asking is, for answers about a place.
type aiPlace struct {
	City     string
	Country  string // two letters
	Timezone string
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
	// the line that answered
	RelayID   int64
	KeyID     int64
	RelayName string
	KeyHint   string
	// Citations are the pages a web search answer says it read, in the
	// order first cited, each once; Searches the searches the service says
	// it made (0 when it does not say).
	Citations []aiCitation
	Searches  int
}

// aiCitation is a page an answer cites.
type aiCitation struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

// maxCitations is the most citations kept of one answer.
const maxCitations = 40

// cite adds a page to the answer's citations, once, if it is a web address.
func (r *aiResult) cite(raw, title string) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(raw) > 2000 || len(r.Citations) >= maxCitations {
		return
	}
	for i, c := range r.Citations {
		if c.URL == raw {
			if c.Title == "" && title != "" {
				r.Citations[i].Title = firstRunes(strings.TrimSpace(title), 200)
			}
			return
		}
	}
	r.Citations = append(r.Citations, aiCitation{URL: raw, Title: firstRunes(strings.TrimSpace(title), 200)})
}

// promptTokens is everything the model read.
func (r *aiResult) promptTokens() int64 { return r.InputTokens + r.CacheRead + r.CacheWrite }

// aiError is a failed call.
type aiError struct {
	// Code: off, auth, quota, not_found, rate, overloaded, server,
	// bad_request, network, timeout, bad_reply, unsupported, and of the
	// pool: no_line (no line can take it), busy (a background call waits).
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

// quotaWords are in the errors of a key whose money or quota ran out.
var quotaWords = regexp.MustCompile(`(?i)(insufficient|quota|credit balance|balance is too low|out of credit|billing|余额|额度|欠费)`)

// rateWords: a 429 about requests per minute is a rest of seconds, though
// it says "quota" (review 5b80f72 B23-6).
var rateWords = regexp.MustCompile(`(?i)(per (minute|second|hour|min|sec)|rate.?limit|requests? per|tokens? per|\b[rt]pm\b|too many requests|try again in|retry after|每分钟|每秒|频率|限流|过于频繁)`)

// noModelWords are in the errors of a relay that does not have the model.
var noModelWords = regexp.MustCompile(`(?i)(model[^.]{0,60}(not found|does not exist|not exist|not supported|is not available)|no such model|unknown model|invalid model|模型不存在|不支持该模型|无此模型)`)

func aiErrorForStatus(status int, msg, requestID string) *aiError {
	e := &aiError{Status: status, Msg: shortError(msg), RequestID: requestID}
	switch {
	case status == 402 || ((status == 400 || status == 403 || status == 429) && quotaWords.MatchString(msg) && !(status == 429 && rateWords.MatchString(msg))):
		e.Code = "quota"
	case status == 529:
		e.Code, e.Transient = "overloaded", true
	case status == 404 || ((status == 400 || status == 422 || status == 503) && noModelWords.MatchString(msg)):
		e.Code = "not_found"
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
	if e.Code == "server" && strings.Contains(strings.ToLower(msg), "overloaded") {
		e.Code = "overloaded"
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

// ---- one line: a relay and one of its keys ----

// relayLine is one way to reach a model: a relay (or Anthropic itself) and
// one of its keys (docs/AI_RELAY_POOL_DESIGN.md §4). The pool picks a line
// for every request; a line only knows how to speak to its service.
type relayLine struct {
	// idx is the line's place in the pool it was built for.
	idx int
	// relayID and keyID are the rows it was built from; both 0 for the line
	// from the server's environment, used while the pool has no relay.
	relayID, keyID int64
	relayName      string
	hint           string // the key's last four characters
	// source: relay or anthropic (Anthropic itself).
	source   string
	protocol string // anthropic or openai
	baseURL  string // what the paths are added to
	key      string
	anth     anthropic.Client
	http     *http.Client
	tier     int // 1 main, 2 standby, 3 last resort
	weight   int // the relay's weight; its keys share it
	ratio    float64
	// modelsAll: the relay serves any model; else only models.
	modelsAll bool
	models    map[string]bool
	modelMap  map[string]string
	canPDF    *bool
	canBatch  *bool
	// the administrator's limits; 0 is none
	rpm, tpm, maxInflight int
	dailyUSD              float64
	// relayOn and keyOn are the administrator's switches.
	relayOn, keyOn bool
	// webModel is the model the relay answers web search questions with
	// (docs/GEO_DESIGN.md §8.3), "" for none; webOnly keeps the relay to
	// those: no other call is sent to it.
	webModel string
	webOnly  bool
	// chatOK: the line may be sent customers' chats and personal details
	// (aiPrivate): Anthropic itself, or a relay the administrator marked as
	// the model maker's own or as keeping nothing (docs/SECURITY_DESIGN.md Q13)
	chatOK bool
	// what the service turned down, shared by every line the App builds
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

// serviceID names a service by address, format and key.
func (l *relayLine) serviceID() string {
	sum := sha256.Sum256([]byte(l.source + "\x00" + l.protocol + "\x00" + l.baseURL + "\x00" + l.key))
	return hex.EncodeToString(sum[:])
}

// shareLearned gives the lines of g what earlier lines to the same service
// learned. Saving any key builds a new pool, and a reload can put one in
// place while a call on the one before is still running; sharing the state
// by service (address, format and key) means nothing learned is lost either way.
func shareLearned(pool map[string]*aiLearned, g *modelGateway) {
	if g == nil {
		return
	}
	for _, l := range g.lines {
		id := l.serviceID()
		if s, ok := pool[id]; ok {
			l.aiLearned = s
		} else {
			pool[id] = l.aiLearned
		}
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
		return "", errors.New("the relay's address must be an http(s) address such as https://relay.example.com")
	}
	// chats and the key go to it: https unless it is on this machine or network (SEC-13)
	if err := safeurl.HTTPS(u.String()); err != nil {
		return "", errors.New("the relay's address must be an https:// address: http:// sends the chats and the key in plain text over the internet")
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

// endpointURL is where a question goes, to show on the back office pages.
func endpointURL(protocol, base string) string {
	if protocol == "openai" {
		return base + "/chat/completions"
	}
	return base + "/v1/messages"
}

func (l *relayLine) endpointURL() string { return endpointURL(l.protocol, l.baseURL) }

// host is the service's address without the path, for the usage records.
func (l *relayLine) host() string {
	if u, err := url.Parse(l.baseURL); err == nil {
		return u.Host
	}
	return ""
}

// lineSpec is what a line is built from: a relay, one of its keys, and
// what the pool knows of the key.
type lineSpec struct {
	RelayID, KeyID int64
	RelayName      string
	Hint           string
	Kind           string // relay, anthropic
	Protocol       string
	BaseURL        string
	Key            string
	Tier, Weight   int
	Ratio          float64
	ModelsAll      bool
	Models         []string
	ModelMap       map[string]string
	CanPDF         *bool
	CanBatch       *bool
	RPM, TPM       int
	MaxInflight    int
	DailyUSD       float64
	RelayOn, KeyOn bool
	// the pool's own record of the key, from ai_relay_keys
	State                  string
	StateReason            string
	CoolUntil              *time.Time
	CoolReason             string
	LearnedRPM, LearnedTPM int
	// the relay's web search model (docs/GEO_DESIGN.md §8.3)
	WebModel string
	WebOnly  bool
	// ChatOK: the administrator's "may take customers' chats"
	ChatOK bool
}

func newRelayLine(s lineSpec) (*relayLine, error) {
	l := &relayLine{relayID: s.RelayID, keyID: s.KeyID, relayName: s.RelayName, hint: s.Hint, source: s.Kind,
		protocol: s.Protocol, key: strings.TrimSpace(s.Key), http: &http.Client{}, tier: s.Tier, weight: s.Weight, ratio: s.Ratio,
		modelsAll: s.ModelsAll, models: map[string]bool{}, modelMap: map[string]string{}, canPDF: s.CanPDF, canBatch: s.CanBatch,
		rpm: s.RPM, tpm: s.TPM, maxInflight: s.MaxInflight, dailyUSD: s.DailyUSD, relayOn: s.RelayOn, keyOn: s.KeyOn,
		webModel: s.WebModel, webOnly: s.WebOnly && s.WebModel != "", chatOK: s.ChatOK, aiLearned: newAILearned()}
	if l.source == "" {
		l.source = "relay"
	}
	if l.source == "anthropic" {
		l.chatOK = true // the model maker itself
	}
	if l.tier < 1 || l.tier > 3 {
		l.tier = 1
	}
	if l.weight < 1 {
		l.weight = 1
	}
	if l.ratio <= 0 {
		l.ratio = 1
	}
	for _, m := range s.Models {
		l.models[m] = true
	}
	for k, v := range s.ModelMap {
		if k != "" && v != "" {
			l.modelMap[k] = v
		}
	}
	if l.source == "anthropic" {
		l.protocol, l.baseURL = "anthropic", anthropicBaseURL
	} else {
		if l.protocol == "" {
			l.protocol = "anthropic"
		}
		if !validRelayProtocol(l.protocol) {
			return nil, errors.New("the relay's format must be anthropic or openai")
		}
		var err error
		if l.baseURL, err = relayBase(l.protocol, s.BaseURL); err != nil {
			return nil, err
		}
	}
	if l.protocol == "anthropic" {
		// Nothing from the server's environment (ANTHROPIC_BASE_URL and the
		// like): the back office says where calls go.
		opts := []option.RequestOption{option.WithoutEnvironmentDefaults(), option.WithBaseURL(l.baseURL + "/"),
			option.WithMaxRetries(0)}
		if l.key != "" {
			opts = append(opts, option.WithAPIKey(l.key))
			if l.source == "relay" {
				// relays read the key from either header
				opts = append(opts, option.WithHeader("x-api-key", l.key))
			}
		}
		l.anth = anthropic.NewClient(opts...)
	}
	return l, nil
}

// envLineSpec is the line the server's environment sets up (AI_RELAY_* or
// ANTHROPIC_API_KEY), used while the pool has no relay; ok is false when
// it sets up none.
func envLineSpec(cfg config.Config) (lineSpec, bool, error) {
	s := lineSpec{Tier: 1, Weight: 100, Ratio: 1, ModelsAll: true, RelayOn: true, KeyOn: true}
	base, key := strings.TrimSpace(cfg.AIRelayBaseURL), strings.TrimSpace(cfg.AIRelayAPIKey)
	switch {
	case base != "":
		s.Kind, s.Protocol, s.BaseURL, s.Key = "relay", strings.ToLower(strings.TrimSpace(cfg.AIRelayProtocol)), base, key
		if s.Protocol == "" {
			s.Protocol = "anthropic"
		}
		if !validRelayProtocol(s.Protocol) {
			return s, false, errors.New("AI_RELAY_PROTOCOL must be anthropic or openai")
		}
		if _, err := relayBase(s.Protocol, base); err != nil {
			return s, false, errors.New("AI_RELAY_BASE_URL must be an http(s) address such as https://relay.example.com")
		}
		s.RelayName = "AI_RELAY_BASE_URL"
		s.ChatOK = cfg.AIRelayChatOK || makerHost(base)
	case key != "":
		return s, false, errors.New("AI_RELAY_API_KEY is set but AI_RELAY_BASE_URL is missing")
	case strings.TrimSpace(cfg.AnthropicAPIKey) != "":
		s.Kind, s.Protocol, s.Key, s.RelayName = "anthropic", "anthropic", strings.TrimSpace(cfg.AnthropicAPIKey), "ANTHROPIC_API_KEY"
	default:
		return s, false, nil
	}
	s.Hint = keyHint(s.Key)
	return s, true, nil
}

// makerHost says an address is a model maker's own service (Anthropic,
// OpenAI), which may be sent customers' chats without being marked so.
func makerHost(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "api.anthropic.com", "api.openai.com":
		return true
	}
	return false
}

// keyHint is the part of a key that is shown: its last four characters.
func keyHint(key string) string {
	key = strings.TrimSpace(key)
	if len(key) < 8 {
		return ""
	}
	return key[len(key)-4:]
}

// serves says whether the line's relay offers a model.
func (l *relayLine) serves(model string) bool { return l.modelsAll || l.models[model] }

// sentName is the model's name as the relay knows it.
func (l *relayLine) sentName(model string) string {
	if v, ok := l.modelMap[model]; ok {
		return v
	}
	return model
}

// on says the administrator has the line on.
func (l *relayLine) on() bool { return l.relayOn && l.keyOn }

// readsPDF says the line's service takes PDF files: only the Anthropic
// format is sure to, unless a test found it does not.
func (l *relayLine) readsPDF() bool {
	return l.protocol == "anthropic" && (l.canPDF == nil || *l.canPDF)
}

// label names the line in a few characters: "A · …8a2f".
func (l *relayLine) label() string {
	if l.hint == "" {
		return l.relayName
	}
	return l.relayName + " · …" + l.hint
}

// reqOpts is what a request asks the service for beyond the question.
type reqOpts struct {
	fallback    bool
	effort      string
	schema      string // native (Anthropic) / json_schema / json_object (OpenAI), prompt, or "" for none
	streamUsage bool   // OpenAI: ask for the usage at the end of the stream
	maxTokens   int
	cache       bool // Anthropic: the cache points the request asks for
	web         bool // the web search the request asks for (never left out)
	// completionTokens: OpenAI, the limit goes as max_completion_tokens (the
	// reasoning models take no max_tokens)
	completionTokens bool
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
	if o.completionTokens && !first.completionTokens {
		out = append(out, "max_completion_tokens")
	}
	return strings.Join(out, ",")
}

// first is the fullest request this service may take.
func (l *relayLine) first(req aiRequest) reqOpts {
	l.mu.Lock()
	defer l.mu.Unlock()
	o := reqOpts{maxTokens: req.MaxTokens, web: req.WebSearch}
	if o.maxTokens <= 0 {
		o.maxTokens = 4096
	}
	if l.maxOut > 0 && o.maxTokens > l.maxOut {
		o.maxTokens = l.maxOut
	}
	if l.protocol == "anthropic" {
		o.fallback = req.Fallback && l.source == "anthropic" && !l.dropped["fallback"]
		if req.Effort != "" && !l.dropped["effort"] {
			o.effort = req.Effort
		}
		o.cache = req.cached() && !l.dropped["cache"]
		if req.Schema != nil {
			o.schema = "native"
			if l.dropped["schema:native"] {
				o.schema = "prompt"
			}
		}
		return o
	}
	o.streamUsage = !l.dropped["stream_usage"]
	// by model: one model of the service asking for the new name says
	// nothing of its other models, which may not know it (review 21f1e0c
	// B22b…B27-9)
	o.completionTokens = l.dropped["max_completion_tokens:"+l.sentName(req.Model)]
	if req.Schema != nil {
		switch {
		case !l.dropped["schema:json_schema"]:
			o.schema = "json_schema"
		case !l.dropped["schema:json_object"]:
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
func (l *relayLine) degrade(o reqOpts, msg string) (next reqOpts, keys []string, ok bool) {
	m := strings.ToLower(msg)
	if l.protocol == "anthropic" {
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
	case !o.completionTokens && strings.Contains(m, "max_completion_tokens") && strings.Contains(m, "max_tokens"):
		// "max_tokens is not supported with this model, use
		// max_completion_tokens": the same limit under the other name,
		// remembered for this model of the service (review 5b80f72 B23-16)
		o.completionTokens = true
		return o, []string{"max_completion_tokens"}, true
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

func (l *relayLine) learn(keys []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		if n, ok := strings.CutPrefix(k, "max_tokens:"); ok {
			var v int
			if _, err := fmt.Sscanf(n, "%d", &v); err == nil && v > 0 {
				l.maxOut = v
			}
			continue
		}
		l.dropped[k] = true
	}
}

// callTrace is what every request of one call carries into its record.
type callTrace struct {
	group string // the call's number
	route string // why this line
	asked string // the model as the caller named it
}

// send makes the request on this line, leaving out what the service turns
// down. Each request is written down with rec, except the last: its record
// comes back unwritten, so that the pool can mark it before writing it.
func (l *relayLine) send(ctx context.Context, req aiRequest, attempt *int, tr callTrace,
	rec func(context.Context, *aiCallRecord) int64) (*aiResult, callMeta, *aiCallRecord, error) {
	first := l.first(req)
	o := first
	sent := req
	sent.Model = l.sentName(req.Model)
	var learned []string
	for {
		*attempt++
		start := time.Now()
		var res *aiResult
		var meta callMeta
		var err error
		if l.protocol == "openai" {
			res, meta, err = l.openaiOnce(ctx, sent, o)
		} else {
			res, meta, err = l.anthropicOnce(ctx, sent, o)
		}
		r := l.record(ctx, tr, o.dropped(first), *attempt, start, res, meta, err)
		if err == nil {
			if len(learned) > 0 {
				// the name of the limit is the model's, not the service's
				for i, k := range learned {
					if k == "max_completion_tokens" {
						learned[i] = k + ":" + sent.Model
					}
				}
				l.learn(learned)
			}
			return res, meta, r, nil
		}
		ae := asAIError(err)
		if ae.Code != "bad_request" || *attempt >= 6 {
			return nil, meta, r, err
		}
		next, keys, ok := l.degrade(o, ae.Msg)
		if !ok {
			return nil, meta, r, err
		}
		if rec != nil {
			rec(ctx, r)
		}
		o, learned = next, append(learned, keys...)
	}
}

// callMeta is what the HTTP exchange said besides the answer.
type callMeta struct {
	status   int
	upstream string // the request number in a response header
	// what the response headers said of the key's limits (0: nothing)
	limitReq, limitTok int
	retryAfter         time.Duration
}

// readLimits takes the rate limit headers of Anthropic and of the OpenAI
// format: the limits a minute, and how long to wait after a 429.
func (m *callMeta) readLimits(h http.Header) {
	num := func(keys ...string) int {
		for _, k := range keys {
			if v := strings.TrimSpace(h.Get(k)); v != "" {
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					return n
				}
			}
		}
		return 0
	}
	m.limitReq = num("anthropic-ratelimit-requests-limit", "x-ratelimit-limit-requests")
	m.limitTok = num("anthropic-ratelimit-tokens-limit", "x-ratelimit-limit-tokens")
	if m.limitTok == 0 {
		if in, out := num("anthropic-ratelimit-input-tokens-limit"), num("anthropic-ratelimit-output-tokens-limit"); in > 0 {
			m.limitTok = in + out
		}
	}
	if v := strings.TrimSpace(h.Get("retry-after-ms")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			m.retryAfter = time.Duration(n) * time.Millisecond
		}
	} else if n := num("retry-after"); n > 0 {
		m.retryAfter = time.Duration(n) * time.Second
	}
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
		if hasModel(m, e.match) {
			return e.p, true
		}
	}
	return aiPrice{}, false
}

// hasModel says whether the model's name holds the family name as a whole:
// "claude-fable-5-20261001" is fable-5 of that date, not fable-5-2 (review
// 58fcf7d L49), so a digit may not follow the name.
func hasModel(model, family string) bool {
	for i := 0; ; {
		j := strings.Index(model[i:], family)
		if j < 0 {
			return false
		}
		end := i + j + len(family)
		if end == len(model) || model[end] < '0' || model[end] > '9' {
			return true
		}
		i += j + 1
	}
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
