package app

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"math"
	"math/rand"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/brianabc121/waimai/internal/config"
)

// The relay pool (docs/AI_RELAY_POOL_DESIGN.md §5–§7): every model call
// goes through modelGateway, which picks one of its lines (a relay and one
// of its keys), and moves to another line at once when the one it picked is
// rate limited, down or its key stopped working. Callers do not change:
// withAIUse, then Call.
//
// What the pool learns of each key (cooling, turned off, the limits, how
// much it used this minute) is kept in relayRuntime, which outlives every
// rebuild of the pool, and shared with the other processes through
// ai_relay_keys and ai_calls (SyncRelayPool, every few seconds).

type modelGateway struct {
	lines []*relayLine
	// pooled: the lines come from ai_relays; false is the one line of the
	// server's environment (or none), used while the pool has no relay.
	pooled bool
	rules  routeRules
	rt     *relayRuntime
	// rec writes a request down and gives back its id; nil for a pool that
	// only names the service.
	rec func(context.Context, *aiCallRecord) int64
	// event keeps what happened to a line: the line record, the key's row.
	event func(context.Context, lineEvent)
	// merchantOf finds a store's merchant, for the merchant's share.
	merchantOf func(context.Context, int64) int64
	// backoff, when set, replaces the wait before a resend (tests).
	backoff time.Duration
}

// routeRules are the pool's rules (§8.3), from the AI_ROUTE_* settings.
type routeRules struct {
	Strategy      string `json:"strategy"` // smart, weighted, round_robin, least_used, fastest
	Sticky        bool   `json:"sticky"`   // the calls that use the cache keep a store on one line
	MaxSwitch     int    `json:"max_switch"`
	RateCool      int    `json:"rate_cool"`  // seconds a rate limited line rests, doubling
	ErrorCool     int    `json:"error_cool"` // seconds a failing line rests, doubling
	Reserve       int    `json:"reserve"`    // percent of each line kept for customers' messages
	BusyAt        int    `json:"busy_at"`    // percent of the pool that counts as busy
	MerchantShare int    `json:"merchant_share"`
	CheckMinutes  int    `json:"check_minutes"` // how often a key out of quota is tried again
	Mismatch      int    `json:"mismatch"`      // percent of answers by another model that is flagged
	Webhook       string `json:"-"`
}

var routeStrategies = []string{"smart", "weighted", "round_robin", "least_used", "fastest"}

func routeRulesOf(cfg config.Config) routeRules {
	num := func(v string, def, lo, hi int) int {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < lo || n > hi {
			return def
		}
		return n
	}
	r := routeRules{Strategy: "smart", Sticky: cfg.AIRouteSticky != "off",
		MaxSwitch: num(cfg.AIRouteMaxSwitch, 3, 0, 10), RateCool: num(cfg.AIRouteRateCool, 30, 1, 3600),
		ErrorCool: num(cfg.AIRouteErrorCool, 60, 1, 3600), Reserve: num(cfg.AIRouteReserve, 20, 0, 90),
		BusyAt: num(cfg.AIRouteBusyAt, 80, 10, 100), MerchantShare: num(cfg.AIRouteMerchantShare, 30, 1, 100),
		CheckMinutes: num(cfg.AIRelayCheckMinutes, 10, 1, 1440), Mismatch: num(cfg.AIModelMismatch, 20, 1, 100),
		Webhook: strings.TrimSpace(cfg.AIAlertWebhook)}
	for _, s := range routeStrategies {
		if cfg.AIRouteStrategy == s {
			r.Strategy = s
		}
	}
	return r
}

// newPool builds a pool from its lines. A line that cannot be built is
// left out of a pool from ai_relays (it was checked when saved); the
// environment's one line fails the whole build, as before.
func newPool(specs []lineSpec, pooled bool, rules routeRules, rt *relayRuntime) (*modelGateway, error) {
	if rt == nil {
		rt = newRelayRuntime()
	}
	g := &modelGateway{pooled: pooled, rules: rules, rt: rt}
	for _, s := range specs {
		l, err := newRelayLine(s)
		if err != nil {
			if !pooled {
				return nil, err
			}
			log.Printf("ai pool: relay %d key %d left out: %v", s.RelayID, s.KeyID, err)
			continue
		}
		l.idx = len(g.lines)
		g.lines = append(g.lines, l)
		rt.seed(s)
	}
	return g, nil
}

// newModelGateway is the pool of the environment's one line (tests, and the
// fallback while the pool has no relay).
func newModelGateway(cfg config.Config) (*modelGateway, error) {
	s, ok, err := envLineSpec(cfg)
	if err != nil {
		return nil, err
	}
	var specs []lineSpec
	if ok {
		specs = []lineSpec{s}
	}
	return newPool(specs, false, routeRulesOf(cfg), nil)
}

// on says a model service is set up: a line the administrator has on.
func (g *modelGateway) on() bool {
	if g == nil {
		return false
	}
	for _, l := range g.lines {
		if l.on() && !l.webOnly {
			return true
		}
	}
	return false
}

// chatOn says a line may take customers' chats (aiPrivate, Q13): without
// one the message assistant leaves every message to the staff.
func (g *modelGateway) chatOn() bool {
	if g == nil {
		return false
	}
	for _, l := range g.lines {
		if l.on() && !l.webOnly && l.chatOK {
			return true
		}
	}
	return false
}

// readsPDF says PDF files can be read: a line in use takes them.
func (g *modelGateway) readsPDF() bool {
	if g == nil {
		return false
	}
	for _, l := range g.lines {
		if l.on() && !l.webOnly && l.readsPDF() {
			return true
		}
	}
	return false
}

// line is the line of a key, nil when the pool has none.
func (g *modelGateway) line(keyID int64) *relayLine {
	if g == nil {
		return nil
	}
	for _, l := range g.lines {
		if l.keyID == keyID {
			return l
		}
	}
	return nil
}

// BatchLine is a line for a batch of the model (§9): a batch is sent and
// read back on the same line, so its key (KeyID) is kept with the batch.
// Only a line whose test found the batch endpoint is taken, and only of the
// Anthropic format: the batches are sent in it alone (review 5b80f72 B23-1).
func (g *modelGateway) BatchLine(model string, private bool) *relayLine {
	if g == nil {
		return nil
	}
	var best *relayLine
	for _, l := range g.lines {
		if !l.on() || l.webOnly || l.protocol != "anthropic" || (private && !l.chatOK) || !l.serves(model) || l.canBatch == nil || !*l.canBatch ||
			!g.rt.usable(l.keyID) {
			continue
		}
		if best == nil || l.tier < best.tier || (l.tier == best.tier && l.weight > best.weight) {
			best = l
		}
	}
	return best
}

// ---- what is learned of each key ----

type relayRuntime struct {
	mu   sync.Mutex
	keys map[int64]*keyRun
	// off: a relay's model that the relay said it does not have, until when
	off map[string]time.Time
	rr  map[int]uint64
	// merchant: each merchant's tokens in the last minute, at the last sync
	merchant map[int64]int64
	// branchMerchant remembers the merchant of a store
	branchMerchant map[int64]int64
	syncedAt       time.Time
	rnd            *rand.Rand
	now            func() time.Time
}

type keyRun struct {
	state, stateReason string // ok, auth, quota
	// stateAt is when this process last changed state (wall clock): a sync
	// that read the row before then does not put the old state back
	stateAt          time.Time
	coolUntil        time.Time
	coolReason       string
	coolStep         int  // how many times in a row it was sent to rest
	probing          bool // a request is finding out whether it is back
	streak           int  // failures in a row
	streakStart      time.Time
	ring             [20]bool // the last outcomes, true for a failure
	ringN, ringI     int
	dbReq, dbTok     int64   // the last minute in ai_calls, at the last sync
	todayUSD         float64 // today, at the last sync
	marks            []*useMark
	inflight         int
	learnedRPM       int // what the response headers said
	learnedTPM       int
	softRPM, softTPM int // what a 429 taught, for a while
	softUntil        time.Time
	latency          float64 // ms, a moving average of the successes
}

// useMark is one request of this process since the last sync.
type useMark struct {
	at       time.Time
	tok      int64
	usd      float64
	merchant int64
	// doneAt is when the request ended: its ai_calls row was written by
	// then. Zero while it is still out.
	doneAt time.Time
}

// synced says whether the sync at the time read the request from ai_calls:
// it had ended and been recorded before. A request still out is in no row
// yet, so this process keeps counting it (review 58fcf7d M33).
func (m *useMark) synced(at time.Time) bool {
	return !m.doneAt.IsZero() && m.doneAt.Before(at)
}

// syncMarks are the marks kept at a sync: those the sync did not read, and
// those of the last minute (counted when the sync gets old).
func syncMarks(marks []*useMark, at time.Time) []*useMark {
	out := marks[:0]
	for _, m := range marks {
		if !m.synced(at) || m.at.After(at.Add(-time.Minute)) {
			out = append(out, m)
		}
	}
	return out
}

func newRelayRuntime() *relayRuntime {
	return &relayRuntime{keys: map[int64]*keyRun{}, off: map[string]time.Time{}, rr: map[int]uint64{},
		merchant: map[int64]int64{}, branchMerchant: map[int64]int64{}, rnd: rand.New(rand.NewSource(time.Now().UnixNano())),
		now: time.Now}
}

func (rt *relayRuntime) key(id int64) *keyRun {
	k := rt.keys[id]
	if k == nil {
		k = &keyRun{state: "ok"}
		rt.keys[id] = k
	}
	return k
}

// seed takes what ai_relay_keys holds of a key when the pool is built.
func (rt *relayRuntime) seed(s lineSpec) {
	if s.KeyID == 0 {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	k := rt.key(s.KeyID)
	if s.State != "" {
		k.state, k.stateReason = s.State, s.StateReason
	}
	if s.CoolUntil != nil && s.CoolUntil.After(k.coolUntil) {
		k.coolUntil, k.coolReason = *s.CoolUntil, s.CoolReason
		if k.coolStep == 0 {
			k.coolStep = 1
		}
	}
	if s.LearnedRPM > 0 {
		k.learnedRPM = s.LearnedRPM
	}
	if s.LearnedTPM > 0 {
		k.learnedTPM = s.LearnedTPM
	}
}

// reset forgets everything learned of a key: a new key in its place, or
// the administrator turned it back on.
func (rt *relayRuntime) reset(id int64) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.keys, id)
}

func (rt *relayRuntime) usable(id int64) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	k := rt.key(id)
	return k.state == "ok" && !k.coolUntil.After(rt.now())
}

// used is what the key took in the last minute: the other processes' and
// this one's, as of the last sync, and this one's since.
func (rt *relayRuntime) used(k *keyRun, now time.Time) (req, tok int64) {
	from := now.Add(-time.Minute)
	fresh := now.Sub(rt.syncedAt) < 15*time.Second
	if fresh {
		req, tok = k.dbReq, k.dbTok
	}
	for _, m := range k.marks {
		if m.at.After(from) && !(fresh && m.synced(rt.syncedAt)) {
			req++
			tok += m.tok
		}
	}
	return
}

// limits are a line's limits a minute: the administrator's, else what the
// relay said, lowered for a while by a 429.
func (rt *relayRuntime) limits(l *relayLine, k *keyRun, now time.Time) (rpm, tpm int) {
	rpm, tpm = l.rpm, l.tpm
	if rpm == 0 {
		rpm = k.learnedRPM
	}
	if tpm == 0 {
		tpm = k.learnedTPM
	}
	if now.Before(k.softUntil) {
		if k.softRPM > 0 && (rpm == 0 || k.softRPM < rpm) {
			rpm = k.softRPM
		}
		if k.softTPM > 0 && (tpm == 0 || k.softTPM < tpm) {
			tpm = k.softTPM
		}
	}
	return
}

// headroom is the share of the line's minute left, 1 without limits.
func (rt *relayRuntime) headroom(l *relayLine, k *keyRun, now time.Time) float64 {
	rpm, tpm := rt.limits(l, k, now)
	req, tok := rt.used(k, now)
	use := 0.0
	if rpm > 0 {
		use = float64(req) / float64(rpm)
	}
	if tpm > 0 {
		use = math.Max(use, float64(tok)/float64(tpm))
	}
	return math.Max(0, math.Min(1, 1-use))
}

// fits says one more request of est tokens stays within the line's limits,
// of which a call that is not a customer's message gets factor.
func (rt *relayRuntime) fits(l *relayLine, k *keyRun, now time.Time, est int64, factor float64) bool {
	rpm, tpm := rt.limits(l, k, now)
	req, tok := rt.used(k, now)
	if rpm > 0 && float64(req+1) > float64(rpm)*factor {
		return false
	}
	if tpm > 0 && tok > 0 && float64(tok+est) > float64(tpm)*factor {
		return false
	}
	if rt.full(l, k) {
		return false
	}
	return !rt.spentOut(l, k)
}

// full: the key has as many requests out as its line takes at once.
func (rt *relayRuntime) full(l *relayLine, k *keyRun) bool {
	return l.maxInflight > 0 && k.inflight >= l.maxInflight
}

// spentOut: the key spent its day's budget. Both are limits the
// administrator set, never passed: a key past them is not sent to, even as
// the only line (review 5b80f72 B23-3).
func (rt *relayRuntime) spentOut(l *relayLine, k *keyRun) bool {
	if l.dailyUSD <= 0 {
		return false
	}
	spent := k.todayUSD
	for _, m := range k.marks {
		if !m.synced(rt.syncedAt) {
			spent += m.usd
		}
	}
	return spent >= l.dailyUSD
}

// phase is where a key stands: ok, cooling, probe (rested, the next request
// finds out), probing (one is finding out), off (turned off by the pool).
func (k *keyRun) phase(now time.Time) string {
	switch {
	case k.state != "ok":
		return "off"
	case k.coolUntil.After(now):
		return "cooling"
	case k.coolStep > 0 && k.probing:
		return "probing"
	case k.coolStep > 0:
		return "probe"
	}
	return "ok"
}

func offKey(relayID int64, model string) string {
	return strconv.FormatInt(relayID, 10) + "\x00" + model
}

// ---- picking a line ----

// aiPriority is a call's place when the pool is busy (§6.1): realtime (a
// customer is waiting), normal, or background (a job that can wait).
func aiPriority(u AIUse) string {
	if u.Priority != "" {
		return u.Priority
	}
	switch u.Feature {
	case "chat_assistant", "support_assistant":
		if u.Step == "summary" {
			return "normal"
		}
		return "realtime"
	case "relay_test":
		return "realtime"
	case "translate_menu", "translate_platform", "translate_ui", "relay_check", "assistant_debug",
		"assistant_learn", "assistant_compress", "assistant_batch", "geo_check",
		// the nightly look at the interest tags (docs/PLAZA_RECO_DESIGN.md §25.11)
		"reco_grow":
		return "background"
	}
	return "normal"
}

// aiPrivate are the uses whose requests carry what customers wrote or
// their personal details: the message assistant and its learning, chats
// translated, the debug page's real conversations, pictures of a fan
// group, parcel labels, pasted addresses (docs/SECURITY_DESIGN.md §6.4, Q12, Q13). They go
// only to lines marked for chats (chatOK), with the details hidden (aiVeil).
func aiPrivate(u AIUse) bool {
	switch u.Feature {
	case "chat_assistant", "support_assistant", "assistant_debug", "chat_translate", "support_translate", "parcel_label",
		// a pasted address (docs/ADDRESS_PASTE_DESIGN.md section 8)
		"address_parse",
		// what a store wrote about one of its staff (docs/STAFF_REQUEST_DESIGN.md §14)
		"staff_translate",
		// a question asked of the floating helper (docs/HELPER_DESIGN.md §10)
		"helper":
		return true
	case "community_review":
		return u.RefKind == "group"
	}
	return false
}

// aiCacheable are the uses that send the same opening every time, so that
// a store kept on one line reads it from the cache (§5.3 A).
func aiCacheable(u AIUse) bool {
	return u.Feature == "chat_assistant" || u.Feature == "support_assistant"
}

// estimateTokens is what a request may take before it is sent: the text
// at three characters a token, pictures at about 1,600, and all of the
// answer it may give.
func estimateTokens(req aiRequest) int64 {
	n := int64(utf8.RuneCountInString(req.System))
	var media int64
	for _, p := range req.Parts {
		if p.Data != nil {
			if p.MediaType == "application/pdf" {
				media += int64(len(p.Data)) / 20
			} else {
				media += 1600
			}
			continue
		}
		n += int64(utf8.RuneCountInString(p.Text))
	}
	out := int64(req.MaxTokens)
	if out <= 0 {
		out = 4096
	}
	return n/3 + media + out
}

func needsPDF(req aiRequest) bool {
	for _, p := range req.Parts {
		if p.Data != nil && p.MediaType == "application/pdf" {
			return true
		}
	}
	return false
}

// candidates are the lines that can take the request at all (§5.1): on,
// not turned off by the pool, with the model and what the request needs.
func (g *modelGateway) candidates(model string, pdf, private bool, tried map[int]bool, skipRelay map[int64]bool, now time.Time) []*relayLine {
	var out []*relayLine
	for _, l := range g.lines {
		// a relay kept to web search questions takes no other call: those
		// are sent to its line by name (docs/GEO_DESIGN.md §8.3)
		if tried[l.idx] || skipRelay[l.relayID] || !l.on() || l.webOnly || (private && !l.chatOK) || !l.serves(model) || (pdf && !l.readsPDF()) {
			continue
		}
		if k := g.rt.key(l.keyID); k.state != "ok" || g.rt.spentOut(l, k) {
			continue
		}
		if until, ok := g.rt.off[offKey(l.relayID, model)]; ok && until.After(now) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// noLine is the error of a request no line can take.
func (g *modelGateway) noLine(model string, pdf, private bool) *aiError {
	serves, on, chat := false, false, false
	for _, l := range g.lines {
		if l.on() {
			on = true
			if l.serves(model) && (!pdf || l.readsPDF()) {
				serves = true
				if l.chatOK {
					chat = true
				}
			}
		}
	}
	msg := "every line that has this model is turned off, out of quota or spent its day's budget"
	switch {
	case !on:
		msg = "every relay and key is turned off"
	case serves && private && !chat:
		msg = "no relay marked to take customers' chats has the model " + model
	case !serves && pdf:
		msg = "no relay that takes PDF files has the model " + model
	case !serves:
		msg = "no relay has the model " + model
	}
	return &aiError{Code: "no_line", Msg: msg}
}

// pick chooses the line for the next request of a call (§5.1–§5.5). The
// route says why: only, pinned, sticky (sticky:2 for the store's second
// line), weighted, round_robin, least_used, fastest, probe, soonest or over.
func (g *modelGateway) pick(u AIUse, req aiRequest, prio string, est int64, pdf bool, tried map[int]bool, skipRelay map[int64]bool) (*relayLine, string, error) {
	g.rt.mu.Lock()
	defer g.rt.mu.Unlock()
	now := g.rt.now()
	private := aiPrivate(u)
	if req.Line != 0 {
		l := g.line(req.Line)
		if l == nil || tried[l.idx] {
			return nil, "", &aiError{Code: "no_line", Msg: "that key is not in the pool"}
		}
		if private && !l.chatOK {
			return nil, "", &aiError{Code: "no_line", Msg: "that relay is not marked to take customers' chats"}
		}
		return l, "pinned", nil
	}
	all := g.candidates(req.Model, pdf, private, nil, nil, now)
	cands := g.candidates(req.Model, pdf, private, tried, skipRelay, now)
	if len(cands) == 0 {
		return nil, "", g.noLine(req.Model, pdf, private)
	}
	if len(all) == 1 && len(tried) == 0 && !g.rt.full(cands[0], g.rt.key(cands[0].keyID)) {
		return cands[0], "only", nil
	}
	factor := 1.0
	if prio != "realtime" {
		factor = 1 - float64(g.rules.Reserve)/100
	}
	for tier := 1; tier <= 3; tier++ {
		var in, avail []*relayLine
		for _, l := range cands {
			if l.tier != tier {
				continue
			}
			in = append(in, l)
			k := g.rt.key(l.keyID)
			switch k.phase(now) {
			case "ok", "probe":
				if g.rt.fits(l, k, now, est, factor) {
					avail = append(avail, l)
				}
			}
		}
		if len(avail) == 0 {
			continue
		}
		l, route := g.choose(u, req.Model, tier, in, avail, now)
		if k := g.rt.key(l.keyID); k.phase(now) == "probe" {
			k.probing = true
			route = "probe"
		}
		return l, route, nil
	}
	// Nothing is free: the line whose rest ends first (§5.5), else the one
	// with the most of its minute left; never one with as many requests out
	// as it takes (B23-3)
	cands = slices.DeleteFunc(cands, func(l *relayLine) bool { return g.rt.full(l, g.rt.key(l.keyID)) })
	if len(cands) == 0 {
		return nil, "", &aiError{Code: "busy", Transient: true, Msg: "every line that has this model has as many requests out as it takes"}
	}
	var best *relayLine
	var bestAt time.Time
	for _, l := range cands {
		k := g.rt.key(l.keyID)
		if ph := k.phase(now); ph == "cooling" && (best == nil || k.coolUntil.Before(bestAt)) {
			best, bestAt = l, k.coolUntil
		}
	}
	if best != nil {
		return best, "soonest", nil
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].tier != cands[j].tier {
			return cands[i].tier < cands[j].tier
		}
		return g.rt.headroom(cands[i], g.rt.key(cands[i].keyID), now) > g.rt.headroom(cands[j], g.rt.key(cands[j].keyID), now)
	})
	return cands[0], "over", nil
}

// shareOf is a line's weight within its tier: the relay's weight, shared by
// its keys that are in the running.
func shareOf(l *relayLine, among []*relayLine) float64 {
	n := 0
	for _, o := range among {
		if o.relayID == l.relayID {
			n++
		}
	}
	return float64(l.weight) / float64(max(n, 1))
}

// stickyOrder is a store's own order of the lines (weighted rendezvous
// hashing): the same in every process, and a line added or taken out only
// moves the stores whose first line it was.
func stickyOrder(u AIUse, model string, in []*relayLine) []*relayLine {
	who := "f:" + u.Feature
	if u.BranchID > 0 {
		who = "b:" + strconv.FormatInt(u.BranchID, 10)
	} else if u.MerchantID > 0 {
		who = "m:" + strconv.FormatInt(u.MerchantID, 10)
	}
	type scored struct {
		l *relayLine
		s float64
	}
	out := make([]scored, len(in))
	for i, l := range in {
		h := fnv.New64a()
		_, _ = fmt.Fprintf(h, "%s\x00%s\x00%d\x00%d", who, model, l.relayID, l.keyID)
		v := (float64(mix64(h.Sum64())>>11) + 0.5) / float64(uint64(1)<<53)
		out[i] = scored{l, -shareOf(l, in) / math.Log(v)}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].s > out[j].s })
	lines := make([]*relayLine, len(out))
	for i, x := range out {
		lines[i] = x.l
	}
	return lines
}

// mix64 spreads a hash's bits (splitmix64's finish), so that keys that
// differ in one character land far apart.
func mix64(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// choose picks among the free lines of one tier (§5.3).
func (g *modelGateway) choose(u AIUse, model string, tier int, in, avail []*relayLine, now time.Time) (*relayLine, string) {
	free := map[int]bool{}
	for _, l := range avail {
		free[l.idx] = true
	}
	if g.rules.Sticky && aiCacheable(u) {
		order := stickyOrder(u, model, in)
		pick := -1
		for i, l := range order {
			if free[l.idx] && g.rt.headroom(l, g.rt.key(l.keyID), now) >= 0.10 {
				pick = i
				break
			}
		}
		if pick < 0 {
			for i, l := range order {
				if free[l.idx] {
					pick = i
					break
				}
			}
		}
		if pick == 0 {
			return order[0], "sticky"
		}
		return order[pick], "sticky:" + strconv.Itoa(pick+1)
	}
	sort.SliceStable(avail, func(i, j int) bool {
		return avail[i].keyID < avail[j].keyID || (avail[i].keyID == avail[j].keyID && avail[i].idx < avail[j].idx)
	})
	switch g.rules.Strategy {
	case "round_robin":
		n := g.rt.rr[tier]
		g.rt.rr[tier] = n + 1
		return avail[n%uint64(len(avail))], "round_robin"
	case "least_used":
		best, bestH, bestReq := avail[0], -1.0, int64(math.MaxInt64)
		for _, l := range avail {
			k := g.rt.key(l.keyID)
			h := g.rt.headroom(l, k, now)
			req, _ := g.rt.used(k, now)
			if h > bestH || (h == bestH && req < bestReq) {
				best, bestH, bestReq = l, h, req
			}
		}
		return best, "least_used"
	case "fastest":
		best := avail[0]
		for _, l := range avail[1:] {
			if g.rt.key(l.keyID).latency < g.rt.key(best.keyID).latency {
				best = l
			}
		}
		return best, "fastest"
	}
	// smart and weighted: a weighted draw, smart also by what is left
	ws := make([]float64, len(avail))
	sum := 0.0
	for i, l := range avail {
		w := shareOf(l, avail)
		if g.rules.Strategy == "smart" {
			w *= math.Max(g.rt.headroom(l, g.rt.key(l.keyID), now), 0.05)
		}
		ws[i] = w
		sum += w
	}
	x := g.rt.rnd.Float64() * sum
	for i, w := range ws {
		if x < w {
			return avail[i], "weighted"
		}
		x -= w
	}
	return avail[len(avail)-1], "weighted"
}

// ---- busy ----

// aiBusyWait is how long a normal call waits for a busy pool (§6.1).
var aiBusyWait = 30 * time.Second

// load is how full the pool is this minute, of the lines with known limits
// (0 without), and the share of it a merchant took.
func (g *modelGateway) load(merchant int64) (pool, mine float64) {
	g.rt.mu.Lock()
	defer g.rt.mu.Unlock()
	now := g.rt.now()
	var req, tok, rpm, tpm int64
	for _, l := range g.lines {
		if !l.on() || l.webOnly {
			continue
		}
		k := g.rt.key(l.keyID)
		if k.state != "ok" {
			continue
		}
		r, t := g.rt.used(k, now)
		lr, lt := g.rt.limits(l, k, now)
		if lr > 0 {
			req, rpm = req+r, rpm+int64(lr)
		}
		if lt > 0 {
			tok, tpm = tok+t, tpm+int64(lt)
		}
	}
	if rpm > 0 {
		pool = float64(req) / float64(rpm)
	}
	if tpm > 0 {
		pool = math.Max(pool, float64(tok)/float64(tpm))
		if merchant > 0 {
			m := g.rt.merchant[merchant]
			fresh := now.Sub(g.rt.syncedAt) < 15*time.Second
			if !fresh {
				m = 0
			}
			for _, k := range g.rt.keys {
				for _, mk := range k.marks {
					if mk.merchant == merchant && mk.at.After(now.Add(-time.Minute)) && !(fresh && mk.synced(g.rt.syncedAt)) {
						m += mk.tok
					}
				}
			}
			mine = float64(m) / float64(tpm)
		}
	}
	return
}

// merchantFor is the merchant of a use that may name only its store.
func (g *modelGateway) merchantFor(ctx context.Context, u AIUse) int64 {
	merchant := u.MerchantID
	if merchant == 0 && u.BranchID > 0 && g.merchantOf != nil {
		g.rt.mu.Lock()
		merchant = g.rt.branchMerchant[u.BranchID]
		g.rt.mu.Unlock()
		if merchant == 0 {
			merchant = g.merchantOf(ctx, u.BranchID)
			g.rt.mu.Lock()
			g.rt.branchMerchant[u.BranchID] = merchant
			g.rt.mu.Unlock()
		}
	}
	return merchant
}

// gate holds back a call that is not a customer's message while the pool
// is busy (§6): background work waits for the job queue's next turn, a
// normal call up to aiBusyWait.
func (g *modelGateway) gate(ctx context.Context, u AIUse, prio string) error {
	if prio == "realtime" {
		return nil
	}
	merchant := g.merchantFor(ctx, u)
	start := time.Now()
	for {
		pool, mine := g.load(merchant)
		if pool*100 < float64(g.rules.BusyAt) {
			return nil
		}
		if prio == "background" {
			return &aiError{Code: "busy", Transient: true, Msg: "the relay pool is busy: background work waits"}
		}
		// A normal call waits up to aiBusyWait and then goes anyway; one of
		// a merchant over its share waits for the next minute (§6.2).
		limit := aiBusyWait
		if mine*100 > float64(g.rules.MerchantShare) {
			limit = 2 * aiBusyWait
		}
		if time.Since(start) >= limit {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(time.Second, aiBusyWait)):
		}
	}
}

// ---- a call ----

func newCallGroup() string { return hex.EncodeToString(randomBytes(8)) }

// Call asks the model. Each request sent is written down; a request that
// failed on one line goes on to the next at once (§5.4).
func (g *modelGateway) Call(ctx context.Context, req aiRequest) (*aiResult, error) {
	if g == nil || (req.Line == 0 && !g.on()) {
		return nil, &aiError{Code: "off", Msg: "no model service is set up"}
	}
	u := aiUseFrom(ctx)
	prio := aiPriority(u)
	if req.Line == 0 {
		if err := g.gate(ctx, u, prio); err != nil {
			return nil, err
		}
	}
	// the marks of this process name the merchant of a use that names only
	// its store, as gate counts them (review 5b80f72 B23-14)
	mu := u
	if req.Line == 0 && mu.MerchantID == 0 {
		mu.MerchantID = g.merchantFor(ctx, u)
	}
	// a customer's details stay here (Q12): the answer gets them back
	var veil *aiVeil
	if aiPrivate(u) {
		veil = newAIVeil(aiVeilWords(ctx))
		req = veil.cover(req)
	}
	tr := callTrace{group: newCallGroup(), asked: req.Model}
	est, pdf := estimateTokens(req), needsPDF(req)
	attempt, switches := 0, 0
	tried, skipRelay := map[int]bool{}, map[int64]bool{}
	var lastErr error
	for {
		l, route, err := g.pick(u, req, prio, est, pdf, tried, skipRelay)
		if err != nil {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, err
		}
		tried[l.idx] = true
		tr.route = route
		for try := 0; ; try++ {
			res, last, out, err := g.sendOn(ctx, l, req, &attempt, tr, est, mu)
			next := false
			if err != nil && out.switchable && ctx.Err() == nil && route != "pinned" && switches < g.rules.MaxSwitch {
				g.rt.mu.Lock()
				t := map[int]bool{l.idx: true}
				for i := range tried {
					t[i] = true
				}
				sk := map[int64]bool{}
				for id := range skipRelay {
					sk[id] = true
				}
				if out.skipRelay {
					sk[l.relayID] = true
				}
				next = len(g.candidates(req.Model, pdf, aiPrivate(u), t, sk, g.rt.now())) > 0
				g.rt.mu.Unlock()
			}
			if last != nil {
				last.Switched = next
				id := int64(0)
				if g.rec != nil {
					id = g.rec(ctx, last)
				}
				for _, ev := range out.events {
					ev.CallID = id
					if g.event != nil {
						g.event(ctx, ev)
					}
				}
			}
			if err == nil {
				res.RelayID, res.KeyID, res.RelayName, res.KeyHint = l.relayID, l.keyID, l.relayName, l.hint
				if veil != nil {
					res.Text = veil.show(res.Text, req.Schema != nil)
				}
				return res, nil
			}
			if next {
				if out.skipRelay {
					skipRelay[l.relayID] = true
				}
				lastErr = err
				switches++
				break
			}
			// The pool's only line: wait and send again, as before there
			// was a pool (§5.5).
			ae := asAIError(err)
			if route != "only" || !ae.Transient || try >= req.Retries || ctx.Err() != nil || out.off {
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
}

// outcome is what one request told of its line.
type outcome struct {
	switchable bool // another line may do better
	skipRelay  bool // and not on the same relay
	off        bool // the key was turned off
	events     []lineEvent
}

// lineEvent is what happened to a line, kept by the App: a line record
// (Kind) and the change to the key's row.
type lineEvent struct {
	RelayID, KeyID int64
	Kind           string // cool, probe_ok, probe_fail, disabled, recovered, model_off, limit_learned; "" changes the row only
	Detail         string
	Model          string
	CallID         int64
	// the key's row
	Cool        *time.Time // a zero time clears it
	CoolReason  string
	State       string // ok, auth, quota
	StateReason string
	NextCheck   *time.Time
	LearnedRPM  int
	LearnedTPM  int
	ModelOff    *time.Time
}

// sendOn sends the request on one line and learns from the answer.
func (g *modelGateway) sendOn(ctx context.Context, l *relayLine, req aiRequest, attempt *int, tr callTrace, est int64, u AIUse) (*aiResult, *aiCallRecord, outcome, error) {
	g.rt.mu.Lock()
	k := g.rt.key(l.keyID)
	k.inflight++
	mark := &useMark{at: g.rt.now(), tok: est, merchant: u.MerchantID}
	k.marks = append(k.marks, mark)
	g.rt.mu.Unlock()
	start := time.Now()
	res, meta, last, err := l.send(ctx, req, attempt, tr, g.rec)
	g.rt.mu.Lock()
	defer g.rt.mu.Unlock()
	k = g.rt.key(l.keyID)
	k.inflight = max(k.inflight-1, 0)
	if res != nil && res.UsageKnown {
		mark.tok = res.promptTokens() + res.OutputTokens
	} else if err != nil {
		mark.tok = 0
	}
	if last != nil && last.Cost != nil {
		mark.usd = *last.Cost
	}
	mark.doneAt = g.rt.now()
	k.marks = recentMarks(k.marks, g.rt.now().Add(-time.Minute), g.rt.syncedAt)
	return res, last, g.observe(l, k, req.Model, tr.route, meta, time.Since(start), err, ctx.Err()), err
}

// recentMarks keeps the marks of the last minute, and those the last sync
// did not read (today's spending, the requests still out).
func recentMarks(marks []*useMark, from, synced time.Time) []*useMark {
	out := marks[:0]
	for _, m := range marks {
		if m.at.After(from) || !m.synced(synced) {
			out = append(out, m)
		}
	}
	return out
}

// observe learns from one answer (§5.4): rest a line that is rate limited
// or failing, turn off a key that is wrong or out of quota, leave out a
// model the relay does not have.
func (g *modelGateway) observe(l *relayLine, k *keyRun, model, route string, meta callMeta, took time.Duration, err, ctxErr error) outcome {
	now := g.rt.now()
	var out outcome
	ev := func(e lineEvent) {
		e.RelayID, e.KeyID = l.relayID, l.keyID
		if e.Model == "" {
			e.Model = model
		}
		out.events = append(out.events, e)
	}
	// limits the relay told
	if meta.limitReq > 0 || meta.limitTok > 0 {
		changed := func(old, now int) bool { return now > 0 && (old == 0 || math.Abs(float64(now-old)) > float64(old)/10) }
		if changed(k.learnedRPM, meta.limitReq) || changed(k.learnedTPM, meta.limitTok) {
			if meta.limitReq > 0 {
				k.learnedRPM = meta.limitReq
			}
			if meta.limitTok > 0 {
				k.learnedTPM = meta.limitTok
			}
			ev(lineEvent{Kind: "limit_learned", Detail: fmt.Sprintf("rpm %d · tpm %d", k.learnedRPM, k.learnedTPM),
				LearnedRPM: k.learnedRPM, LearnedTPM: k.learnedTPM})
		}
	}
	probe := route == "probe" || k.probing
	k.probing = false
	k.ring[k.ringI] = err != nil
	k.ringI = (k.ringI + 1) % len(k.ring)
	k.ringN = min(k.ringN+1, len(k.ring))
	if err == nil {
		k.streak = 0
		ms := float64(took.Milliseconds())
		if k.latency == 0 {
			k.latency = ms
		} else {
			k.latency = 0.8*k.latency + 0.2*ms
		}
		if k.coolStep > 0 || !k.coolUntil.IsZero() {
			k.coolStep, k.coolUntil, k.coolReason = 0, time.Time{}, ""
			zero := time.Time{}
			ev(lineEvent{Kind: "probe_ok", Detail: fmt.Sprintf("%dms", took.Milliseconds()), Cool: &zero})
		}
		if k.state != "ok" && l.keyID != 0 {
			// a key turned off answered (its test, the worker's try): back on
			k.state, k.stateReason, k.stateAt = "ok", "", time.Now()
			ev(lineEvent{Kind: "recovered", Detail: "answered " + route, State: "ok"})
		}
		return out
	}
	ae := asAIError(err)
	cool := func(d, most time.Duration, reason string) {
		if d > most {
			d = most
		}
		k.coolStep++
		k.coolUntil, k.coolReason = now.Add(d), reason
		until := k.coolUntil
		kind := "cool"
		if probe {
			kind = "probe_fail"
		}
		ev(lineEvent{Kind: kind, Detail: fmt.Sprintf("%s · %ds", reason, int(d.Seconds())), Cool: &until, CoolReason: reason})
	}
	doubling := func(base time.Duration) time.Duration {
		return base * time.Duration(1<<min(k.coolStep, 10))
	}
	reason := ae.Code
	if ae.Status != 0 {
		reason += " " + strconv.Itoa(ae.Status)
	}
	switch ae.Code {
	case "rate":
		req, tok := g.rt.used(k, now)
		if req > 1 {
			// what this minute held before the relay said no
			k.softRPM, k.softTPM, k.softUntil = int(req), int(tok), now.Add(10*time.Minute)
		}
		d := doubling(time.Duration(g.rules.RateCool) * time.Second)
		if meta.retryAfter > 0 {
			d = meta.retryAfter
		}
		cool(d, 5*time.Minute, reason)
		out.switchable = true
	case "quota", "auth":
		if l.keyID == 0 {
			// the environment's line cannot be turned off: it rests
			cool(doubling(time.Duration(g.rules.ErrorCool)*time.Second), 10*time.Minute, reason)
		} else {
			e := lineEvent{Kind: "disabled", State: ae.Code, StateReason: firstRunes(reason+": "+ae.Msg, 200)}
			if k.state == ae.Code {
				e.Kind = "" // already off for the same reason (the worker's try): the row only
			}
			k.state, k.stateReason, k.stateAt = ae.Code, e.StateReason, time.Now()
			e.Detail = e.StateReason
			if ae.Code == "quota" {
				next := now.Add(time.Duration(g.rules.CheckMinutes) * time.Minute)
				e.NextCheck = &next
			}
			ev(e)
		}
		out.switchable, out.off = true, true
	case "overloaded":
		// Anthropic itself is busy: not the key's fault, but the relay's
		// other keys reach the same place
		out.switchable, out.skipRelay = true, true
	case "not_found":
		until := now.Add(time.Hour)
		g.rt.off[offKey(l.relayID, model)] = until
		ev(lineEvent{Kind: "model_off", Detail: firstRunes(reason+": "+ae.Msg, 200), ModelOff: &until})
		out.switchable = true
	case "server", "network", "timeout":
		if errors.Is(ctxErr, context.Canceled) {
			// the caller gave up: says nothing of the line
			return out
		}
		if k.streak == 0 || now.Sub(k.streakStart) > time.Minute {
			k.streak, k.streakStart = 0, now
		}
		k.streak++
		failed := 0
		for i := 0; i < k.ringN; i++ {
			if k.ring[i] {
				failed++
			}
		}
		if probe || k.streak >= 3 || (k.ringN >= 10 && failed*2 > k.ringN) {
			cool(doubling(time.Duration(g.rules.ErrorCool)*time.Second), 10*time.Minute, reason)
			k.streak = 0
		}
		out.switchable = true
	default:
		// bad_request, bad_reply, refusal: the request, not the line
		if probe {
			k.coolUntil = time.Time{}
		}
	}
	return out
}
