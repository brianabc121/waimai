package httpapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
)

// The open API's door (docs/OPEN_API_DESIGN.md §5.5, §8, §9.4): every call to
// /open/v1 is signed in with a merchant's key, checked against the key's
// state, address and stores, limited in five layers and recorded. The
// handlers behind it call the same functions as the back office.

const (
	// openAuthFails wrong keys from one address in a minute lock it out for
	// openAuthLock (§5.5 防猜).
	openAuthFails = 10
	openAuthLock  = 15 * time.Minute
	// openCallerTTL is how long a key's lookup is kept: a key revoked or
	// paused on another process stops working within it.
	openCallerTTL = 10 * time.Second
	// openTimeout stops a call that runs too long (§8.1).
	openTimeout = 10 * time.Second
	// openShedWait is what a call turned away while the server is busy is
	// told to wait (§8.5).
	openShedWait = 5
)

// Classes of the open API's routes: what bucket a call takes from.
const (
	classRead  = "read"
	classWrite = "write"
	classHeavy = "heavy"
	classNone  = "" // the description of the API itself: no key, no limit
)

// openRoute is one route of the stable API, for the limits and the
// description (openapi.json).
type openRoute struct {
	Method, Path, Class, Summary, Tag string
	Perms                             []string
	Body                              map[string]any // a write's JSON body, for the description
	// Money: a write that moves money, for a key with 动钱 on (§6.6)
	Money bool
	// Retiring: on its way out; its answers say so (open_retire.go)
	Retiring *openRetiring
	// Reads: no GET, and yet it changes nothing of the store (asking for an
	// export): a read-only key may call it
	Reads bool
}

// openGate is the state of the door: the buckets, the counts of calls at
// work, the wrong keys by address and the keys looked up lately.
type openGate struct {
	routes map[string]openRoute // by "METHOD /full/path"
	list   []openRoute
	// platform is the delivery platforms' routes (/platform/v1)
	platform map[string]platformRoute
	// ops is the platform's own routes (/ops/v1, docs/OPS_API_DESIGN.md)
	ops     map[string]opsRoute
	opsList []opsRoute
	opsKeys map[[32]byte]opsCached
	// opsRules: the platform's numbers of the ops keys, read each half minute
	opsRules   atomic.Pointer[app.OpsRules]
	opsRulesAt atomic.Int64

	buckets *rateBuckets
	fails   *authFails

	mu       sync.Mutex
	callers  map[[32]byte]openCached
	partners map[[32]byte]partnerCached
	// touched and running are by key, and by partner under its id made
	// negative
	touched map[int64]time.Time
	running map[int64]int
	total   int

	limits    atomic.Pointer[app.OpenLimitTable]
	limitsAt  atomic.Int64
	forceBusy atomic.Bool
	// forcePushBusy: even pushed orders wait (tests)
	forcePushBusy atomic.Bool
	latency       *latencyWindow
	// the database's connections all in use and staying so: as the calls
	// with a key find it, and as the pushed orders do, who wait longer
	poolOpen, poolPush poolWatch
	sweepAfter         time.Time
}

type openCached struct {
	caller *app.OpenCaller
	err    error
	at     time.Time
}

type partnerCached struct {
	partner *app.OpenPartner
	err     error
	at      time.Time
}

func newOpenGate() *openGate {
	return &openGate{routes: map[string]openRoute{}, platform: map[string]platformRoute{}, ops: map[string]opsRoute{},
		opsKeys: map[[32]byte]opsCached{}, buckets: newRateBuckets(),
		fails: newAuthFails(), callers: map[[32]byte]openCached{}, partners: map[[32]byte]partnerCached{},
		touched: map[int64]time.Time{}, running: map[int64]int{}, latency: newLatencyWindow()}
}

// SetOpenBusy makes the door act as if the server were busy (tests).
func (s *Server) SetOpenBusy(on bool) { s.open.forceBusy.Store(on) }

// ReloadOpenLimits reads the limit rules again at once; the platform's rules
// page calls it after a change, and every process reads them each minute.
func (s *Server) ReloadOpenLimits(ctx context.Context) error {
	t, err := s.App.OpenLimitTable(ctx)
	if err != nil {
		return err
	}
	s.open.limits.Store(t)
	s.open.limitsAt.Store(time.Now().UnixNano())
	return nil
}

// ForgetOpenKey drops what this process remembers of a key, after its owner
// changed, renewed or revoked it, or the platform paused it.
func (s *Server) ForgetOpenKey(keyID int64) {
	s.open.mu.Lock()
	defer s.open.mu.Unlock()
	for h, c := range s.open.callers {
		// a key refused (paused, revoked) is remembered without its id:
		// every refusal goes, which costs a lookup each at most
		if c.caller == nil || c.caller.Key.ID == keyID {
			delete(s.open.callers, h)
		}
	}
}

// ForgetOpenStore drops what this process remembers of the keys that reach
// a store, after one of its features was switched
// (docs/MERCHANT_FEATURES_DESIGN.md GJ8); another process follows within
// openCallerTTL.
func (s *Server) ForgetOpenStore(branchID int64) {
	s.open.mu.Lock()
	defer s.open.mu.Unlock()
	for h, c := range s.open.callers {
		if c.caller == nil || c.caller.User == nil || c.caller.User.RoleIn(branchID) != "" || slices.Contains(c.caller.Off, branchID) {
			delete(s.open.callers, h)
		}
	}
}

// limitTable is the rules, read again when older than a minute.
func (s *Server) limitTable(ctx context.Context) *app.OpenLimitTable {
	t := s.open.limits.Load()
	if t == nil || time.Since(time.Unix(0, s.open.limitsAt.Load())) > time.Minute {
		if err := s.ReloadOpenLimits(ctx); err != nil {
			if t == nil {
				return &app.OpenLimitTable{Defaults: app.DefaultOpenLimits}
			}
			return t
		}
		t = s.open.limits.Load()
	}
	return t
}

// openRoutes registers the stable API's routes; the class names the bucket
// a call takes from.
func (s *Server) openHandle(g *gin.RouterGroup, method, path, class, tag, summary string, perms []string, h gin.HandlerFunc) {
	r := openRoute{Method: method, Path: "/open/v1" + path, Class: class, Summary: summary, Tag: tag, Perms: perms}
	s.open.routes[method+" "+r.Path] = r
	s.open.list = append(s.open.list, r)
	g.Handle(method, path, h)
}

// openContext is what the door found out about a call, for its record.
type openContext struct {
	caller  *app.OpenCaller
	partner *app.OpenPartner
	// ops: a platform's ops key (/ops/v1); opsRefused one of ours that may
	// not be used now
	ops        *app.OpsKey
	opsRefused *app.OpsKeyRefusal
	layer      string
	remaining  *int
	replayed   bool
	// refused is the key of ours that may not be used now (revoked, …)
	refused *app.KeyRefusal
	// heavy: a report or an export, slow by what it is; it says nothing of
	// how busy the server is (openBusy)
	heavy bool
	done  func()
}

func openCtx(c *gin.Context) *openContext {
	v, _ := c.Get("open")
	oc, _ := v.(*openContext)
	return oc
}

func openCaller(c *gin.Context) *app.OpenCaller {
	if oc := openCtx(c); oc != nil {
		return oc.caller
	}
	return nil
}

// openDoor is the middleware of /open/v1: record, sign in, limit.
func (s *Server) openDoor(c *gin.Context) {
	start := time.Now()
	c.Header("Hippo-Api-Version", "v1")
	c.Header("Cache-Control", "no-store")
	route := c.FullPath()
	r, known := s.open.routes[c.Request.Method+" "+route]
	retiringHeaders(c, r)
	oc := s.openRecord(c, start, route)
	defer oc.done()
	if !known || r.Class == classNone {
		c.Next()
		return
	}
	release, ok := s.openAdmit(c, oc, bearer(c), r.Class, start)
	if !ok {
		return
	}
	defer release()
	// the merchant can only look for what it owes the platform: so can its
	// key (402 FEE_LOCKED, docs/PLATFORM_FEE_DESIGN.md §4.14)
	if !s.feeGate(c) {
		return
	}
	// a write of the stable API needs its Idempotency-Key (§6.5)
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		finish, ok := s.openIdem(c, oc)
		if !ok {
			return
		}
		defer finish()
	}
	c.Next()
}

// openRecord starts the record of a call with a key, the stable API's or
// the back office's (§9.4); done() writes it when the call is over.
func (s *Server) openRecord(c *gin.Context, start time.Time, route string) *openContext {
	oc := &openContext{}
	c.Set("open", oc)
	c.Set(app.StaffContactsOff, true)
	oc.done = func() {
		d := time.Since(start)
		if !oc.heavy {
			s.open.latency.observe(start, d)
		}
		rec := app.OpenRequest{At: start, RequestID: c.GetString("request_id"), Method: c.Request.Method, Route: route,
			Status: c.Writer.Status(), Code: c.GetString(errorCodeKey), Field: c.GetString(errorFieldKey),
			DurationMS: int(d.Milliseconds()), IP: c.ClientIP(), IdemKey: truncateRunes(c.GetHeader("Idempotency-Key"), 100),
			LimitLayer: oc.layer, Remaining: oc.remaining, Message: c.GetString(errorMessageKey), BranchID: c.GetInt64("open_branch"),
			Replayed: oc.replayed, Country: s.callCountry(c)}
		if oc.caller != nil {
			rec.KeyID, rec.MerchantID = oc.caller.Key.ID, oc.caller.Key.MerchantID
		} else if oc.refused != nil {
			// a key of ours refused (revoked, expired, paused): logged under
			// it, though not against its merchant's quotas (§9.5)
			rec.KeyID, rec.MerchantID, rec.NoQuota = oc.refused.KeyID, oc.refused.MerchantID, true
		}
		if oc.partner != nil {
			rec.PartnerID = oc.partner.ID
		}
		if oc.ops != nil {
			rec.OpsKeyID = oc.ops.ID
		} else if oc.opsRefused != nil {
			rec.OpsKeyID, rec.NoQuota = oc.opsRefused.KeyID, true
		}
		if s.OpenStats != nil {
			s.OpenStats.Record(rec)
		}
	}
	return oc
}

// callCountry is the country the CDN in front says the call came from
// (Cloudflare's CF-IPCountry), two letters or "": "XX" (unknown) and "T1"
// (Tor) say nothing of a place. Only when the site says every call comes
// through Cloudflare (CF_IPCOUNTRY_TRUSTED) and this one came through the
// proxies in front of us; else the caller could write any country, or
// none, past the alert of a key used from 3 countries (review a8647ba
// A-12, F-5).
func (s *Server) callCountry(c *gin.Context) string {
	if !s.Cfg.CFCountryTrusted || !fromOurProxy(c) {
		return ""
	}
	cc := strings.ToUpper(strings.TrimSpace(c.GetHeader("CF-IPCountry")))
	if len(cc) != 2 || cc == "XX" || cc == "T1" || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
		return ""
	}
	return cc
}

// fromOurProxy: the connection came from the proxies in front (this
// machine or the private network: nginx, Caddy), as the router trusts
// their X-Forwarded-For.
func fromOurProxy(c *gin.Context) bool {
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		host = c.Request.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// bearer is the request's Authorization: Bearer token.
func bearer(c *gin.Context) string {
	if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(h[len("Bearer "):])
	}
	return ""
}

// openAdmit signs the call in with its key and takes it from the limits, in
// the order of §8.1; it answers and returns false when the call may not go
// on. release ends the call's place among those at work.
func (s *Server) openAdmit(c *gin.Context, oc *openContext, token, class string, start time.Time) (release func(), ok bool) {
	oc.heavy = class == classHeavy
	// 1. who: the key, unless this address guessed too often
	ip := c.ClientIP()
	if wait := s.open.fails.locked(ip, start); wait > 0 {
		oc.layer = "auth"
		openTooMany(c, "auth", wait, "too many wrong keys from this address; try again later")
		return nil, false
	}
	if token == "" {
		s.open.fails.add(ip, start)
		fail(c, app.Err(http.StatusUnauthorized, "UNAUTHENTICATED", "send your key as Authorization: Bearer hm_live_…"))
		return nil, false
	}
	caller, err := s.openCallerFor(c, token)
	if err != nil {
		var kr *app.KeyRefusal
		if errors.As(err, &kr) {
			oc.refused = kr
		}
		// only a key that is none of ours is a guess: a real one that
		// expired, was revoked or is of the other site is a program to be
		// fixed, and must not lock out the address's other keys (review
		// a8647ba A-3)
		var ae *app.Error
		if errors.As(err, &ae) && ae.Code == app.ErrKeyInvalid.Code {
			s.open.fails.add(ip, start)
		}
		fail(c, err)
		return nil, false
	}
	// 2. its state and where it is called from
	if !caller.Key.AllowsIP(ip) {
		fail(c, app.ErrD(http.StatusForbidden, "IP_NOT_ALLOWED", "the key may not be used from this address", map[string]any{"ip": ip}))
		return nil, false
	}
	oc.caller = caller
	c.Set("user", caller.User)
	s.touchKey(c, caller.Key.ID, ip, start)
	// a store the key was made for, whose 商家 API is off: the address names
	// it, so say why it is not reached (GJ32)
	if bid := pathStore(c); slices.Contains(caller.Off, bid) {
		c.Set("open_branch", bid)
		fail(c, app.ErrOpenAPIOff)
		return nil, false
	}
	// a key that only reads: a write is refused here, whatever its
	// permissions, at the stable API and at the back office's routes alike
	// (评估 96a6f25 第 6 批). Asking for an export is no write of the
	// store's (openRoute.Reads, 第 7 批).
	if caller.Key.ReadOnly && c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead &&
		!s.open.routes[c.Request.Method+" "+c.FullPath()].Reads {
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "this key is read-only: it reads (GET) and changes nothing",
			map[string]any{"why": keyReadOnly}))
		return nil, false
	}

	// 5. the server first: when it is busy the open API waits (§8.5)
	if s.openBusy(c.Request.Context()) {
		oc.layer = "busy"
		c.Header("Retry-After", strconv.Itoa(openShedWait))
		fail(c, app.ErrD(http.StatusServiceUnavailable, "SERVER_BUSY", "the server is busy; try again in a few seconds",
			map[string]any{"retry_after": openShedWait}))
		return nil, false
	}
	// 3. the limits: quotas, the key's bucket, the merchant's, at once
	lim := s.limitTable(c).For(caller.Key.ID, caller.Key.MerchantID)
	if caller.Key.Mode == "test" {
		lim = lim.Halved()
	}
	if !s.openLimit(c, oc, caller, class, lim, start) {
		return nil, false
	}
	running, ok := s.openRun(c, oc, caller.Key.ID, lim)
	if !ok {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), openTimeout)
	c.Request = c.Request.WithContext(ctx)
	return func() { cancel(); running() }, true
}

// pathStore is the store the address names, the stable API's or the back
// office's; 0 when it names none.
func pathStore(c *gin.Context) int64 {
	for _, p := range []string{"store", "bid"} {
		if id, err := strconv.ParseInt(c.Param(p), 10, 64); err == nil {
			return id
		}
	}
	return 0
}

// openCallerFor looks the key up, or takes what was looked up lately.
func (s *Server) openCallerFor(ctx context.Context, token string) (*app.OpenCaller, error) {
	h := sha256.Sum256([]byte(token))
	now := time.Now()
	s.open.mu.Lock()
	if cached, ok := s.open.callers[h]; ok && now.Sub(cached.at) < openCallerTTL {
		s.open.mu.Unlock()
		return cached.caller, cached.err
	}
	s.open.mu.Unlock()
	caller, err := s.App.OpenCallerByKey(ctx, token)
	var ae *app.Error
	if err != nil && !errors.As(err, &ae) {
		return nil, err // the database, not the key: nothing to remember
	}
	if errors.Is(err, app.ErrKeyInvalid) {
		// none of ours: not kept, so that made-up keys cannot fill the
		// cache and push out the real ones (review a8647ba A-11); a wrong
		// shape never reaches the database, and guessing is counted by
		// address
		return nil, err
	}
	s.open.mu.Lock()
	if now.After(s.open.sweepAfter) {
		for k, v := range s.open.callers {
			if now.Sub(v.at) >= openCallerTTL {
				delete(s.open.callers, k)
			}
		}
		s.open.sweepAfter = now.Add(time.Minute)
	}
	if len(s.open.callers) < 10000 {
		s.open.callers[h] = openCached{caller: caller, err: err, at: now}
	}
	s.open.mu.Unlock()
	return caller, err
}

// touchKey notes the key's last use, at most once a minute.
func (s *Server) touchKey(ctx context.Context, keyID int64, ip string, now time.Time) {
	s.open.mu.Lock()
	last := s.open.touched[keyID]
	due := now.Sub(last) >= time.Minute
	if due {
		s.open.touched[keyID] = now
	}
	s.open.mu.Unlock()
	if due {
		_ = s.App.TouchOpenKey(context.WithoutCancel(ctx), keyID, ip)
	}
}

// openBusy says the server is busy: the database's connections all in use
// with none coming free within openPoolWait, or the last minute's calls
// slow (§8.5): their 95th percentile over a second, and openBusySlow of
// them at least that slow.
func (s *Server) openBusy(ctx context.Context) bool {
	if s.open.forceBusy.Load() {
		return true
	}
	if s.open.poolOpen.stuck(ctx, s.App.DB, openPoolWait) {
		return true
	}
	return s.open.latency.slowOver(time.Now(), time.Second)
}

// openPoolWait and pushPoolWait are how long a call with a key, and a
// platform's pushed order, wait for a connection of the database when all
// are in use, before the server is taken as busy, and as very busy (§8.5).
// poolStuckFor is how long the calls after one that waited in vain are
// turned away at once, without each waiting again.
var (
	openPoolWait = 300 * time.Millisecond
	pushPoolWait = 2 * time.Second
	poolStuckFor = time.Second
)

// poolWatch says when the database's connections are all in use and stay
// so. One look at the pool does not say it: a page of the back office asks
// some thirty things as it loads, six at a time, and takes every connection
// of a small pool (pgx makes max(4, CPUs)) for as long as it loads. A call
// that looked in those moments was turned away with 503 though nothing was
// slow: on 2026-12-24 CI's e2e/open_platform.cjs lost its first pushed
// order 4 ms after the desk's page was reloaded, and a store's own staff
// would do the same to a platform's order. The design's measure is calls
// that wait for a connection (§8.5), so the call waits for one itself: when
// it comes in time nothing is stuck, and the call goes on.
type poolWatch struct {
	until atomic.Int64 // unix nanoseconds until which the pool is taken as stuck
}

func (w *poolWatch) stuck(ctx context.Context, pool *pgxpool.Pool, wait time.Duration) bool {
	if time.Now().UnixNano() < w.until.Load() {
		return true
	}
	st := pool.Stat()
	if max := st.MaxConns(); max <= 0 || st.AcquiredConns() < max {
		return false
	}
	wctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	conn, err := pool.Acquire(wctx)
	if err == nil {
		conn.Release()
		return false
	}
	// the caller went away, or the database cannot be reached: the call
	// itself says that, it is not the server being busy
	if ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	w.until.Store(time.Now().Add(poolStuckFor).UnixNano())
	return true
}

// openBusySlow is how many of the last minute's calls must have been slow
// before the open API, or a platform's pushes, wait for it. The 95th
// percentile alone made everybody wait for one caller's two slow calls
// among twenty: that is a caller's work, not a busy server (评估 96a6f25
// 第 4 批). Reports and exports, slow by what they are, are not counted
// at all (openContext.heavy).
const openBusySlow = 10

// openLimit takes the call from the key's quotas and buckets; it answers 429
// and returns false when one is used up. It also writes the RateLimit headers.
func (s *Server) openLimit(c *gin.Context, oc *openContext, caller *app.OpenCaller, class string, lim app.OpenLimits, now time.Time) bool {
	share := float64(1)
	if s.OpenStats != nil {
		share = float64(s.OpenStats.Instances())
	}
	keyID, mid := caller.Key.ID, caller.Key.MerchantID
	// quotas: the key's 15 minutes and the merchant's day (§8.2)
	quarter, day := 0, 0
	if s.OpenStats != nil {
		quarter, day = s.OpenStats.Used(keyID, mid)
	}
	quarterLeft := lim.Quarter.Rate - quarter
	untilQuarter := int(math.Ceil(time.Until(s.openQuarterEnds()).Seconds()))
	if lim.Quarter.Rate > 0 && quarterLeft <= 0 {
		oc.layer, oc.remaining = "15m", intp(0)
		openTooMany(c, "15m", untilQuarter, "this key used its calls of these 15 minutes")
		return false
	}
	if lim.MerchantDaily.Rate > 0 && day >= lim.MerchantDaily.Rate {
		oc.layer, oc.remaining = "daily", intp(0)
		openTooMany(c, "daily", secondsToMidnight(caller.Timezone, now), "the merchant used its calls of today")
		return false
	}
	// the key's bucket for the class
	var b app.OpenLimit
	perSec := 0.0
	switch class {
	case classWrite:
		b, perSec = lim.Write, float64(lim.Write.Rate)
	case classHeavy:
		b, perSec = lim.Heavy, float64(lim.Heavy.Rate)/60
	default:
		b, perSec = lim.Read, float64(lim.Read.Rate)
	}
	rate, burst := perSec/share, math.Max(1, float64(b.Burst)/share)
	ok, left, wait, full := s.open.buckets.take(fmt.Sprintf("k%d:%s", keyID, class), rate, burst, now)
	if !ok {
		oc.layer, oc.remaining = class, intp(0)
		openTooMany(c, class, wait, "too many requests, slow down")
		return false
	}
	// the merchant's, all its keys together (§8.1 ③)
	mrate, mburst := float64(lim.Merchant.Rate)/share, math.Max(1, float64(lim.Merchant.Burst)/share)
	if ok, _, mwait, _ := s.open.buckets.take(fmt.Sprintf("m%d", mid), mrate, mburst, now); !ok {
		oc.layer, oc.remaining = "merchant", intp(0)
		openTooMany(c, "merchant", mwait, "the merchant's keys together call too often, slow down")
		return false
	}
	if class == classHeavy {
		hrate := float64(lim.MerchantHeavy.Rate) / 60 / share
		hburst := math.Max(1, float64(lim.MerchantHeavy.Burst)/share)
		if ok, _, hwait, _ := s.open.buckets.take(fmt.Sprintf("mh%d", mid), hrate, hburst, now); !ok {
			oc.layer, oc.remaining = "merchant", intp(0)
			openTooMany(c, "merchant", hwait, "the merchant's keys together run too many reports, slow down")
			return false
		}
	}
	oc.remaining = intp(left)
	// RateLimit-Policy: "read";q=20;w=2, "15m";q=5000;w=900 (§8.3)
	window := 1
	if rate > 0 {
		window = max(1, int(math.Ceil(burst/rate)))
	}
	policy := fmt.Sprintf(`"%s";q=%d;w=%d`, class, int(burst), window)
	state := rateLimitItem(class, left, full)
	if lim.Quarter.Rate > 0 {
		policy += fmt.Sprintf(`, "15m";q=%d;w=900`, lim.Quarter.Rate)
		state += ", " + rateLimitItem("15m", max(0, quarterLeft-1), untilQuarter)
	}
	c.Header("RateLimit-Policy", policy)
	c.Header("RateLimit", state)
	return true
}

// rateLimitItem is one policy's state in the RateLimit header: what is
// left of it and in how many seconds it is whole again. a and w are the
// names of draft-ietf-httpapi-ratelimit-headers-12 (the available quota and
// the effective window: no more than a in the next w seconds). The seconds
// until a policy is whole serve as its window: a caller that keeps to it is
// never limited, and a bucket that fills again meanwhile only gives more. r
// and t are what the drafts before it called the two and what this API sent
// from its first day, kept beside them: /v1 only gains (评估 96a6f25 第 6 批).
func rateLimitItem(policy string, left, seconds int) string {
	return fmt.Sprintf(`"%s";r=%d;t=%d;a=%d;w=%d`, policy, left, seconds, left, seconds)
}

func (s *Server) openQuarterEnds() time.Time {
	if s.OpenStats != nil {
		return s.OpenStats.QuarterEnds()
	}
	return time.Now().UTC().Truncate(15 * time.Minute).Add(15 * time.Minute)
}

// openRun counts the call as at work: at most the key's share at once, and
// the whole open API at most half the database's connections (§8.1 ④).
func (s *Server) openRun(c *gin.Context, oc *openContext, keyID int64, lim app.OpenLimits) (func(), bool) {
	share := 1
	if s.OpenStats != nil {
		share = s.OpenStats.Instances()
	}
	release, full := s.open.enter(keyID, max(1, lim.Concurrent.Rate/share), max(1, int(s.App.DB.Config().MaxConns)/2))
	switch full {
	case "concurrent":
		oc.layer, oc.remaining = "concurrent", intp(0)
		openTooMany(c, "concurrent", 1, "too many calls of this key at once; wait for one to finish")
		return nil, false
	case "busy":
		oc.layer = "busy"
		c.Header("Retry-After", "1")
		fail(c, app.ErrD(http.StatusServiceUnavailable, "SERVER_BUSY", "the server is busy; try again in a second",
			map[string]any{"retry_after": 1}))
		return nil, false
	}
	return release, true
}

// enter counts a call of the key as at work, unless the key already has
// perKey at work ("concurrent") or the open API all ("busy").
func (g *openGate) enter(keyID int64, perKey, all int) (release func(), full string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running[keyID] >= perKey {
		return nil, "concurrent"
	}
	if g.total >= all {
		return nil, "busy"
	}
	g.running[keyID]++
	g.total++
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.running[keyID]--
		if g.running[keyID] <= 0 {
			delete(g.running, keyID)
		}
		g.total--
	}, ""
}

// openTooMany answers 429 naming the layer and how long to wait (§8.3).
func openTooMany(c *gin.Context, layer string, wait int, msg string) {
	wait = max(1, wait)
	c.Header("Retry-After", strconv.Itoa(wait))
	fail(c, app.ErrD(http.StatusTooManyRequests, "RATE_LIMITED", msg, map[string]any{"limit": layer, "retry_after": wait}))
}

func intp(n int) *int { return &n }

// secondsToMidnight is how long until the next day starts on a clock.
func secondsToMidnight(tz string, now time.Time) int {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	t := now.In(loc)
	next := time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
	return int(math.Ceil(next.Sub(now).Seconds()))
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// ---- token buckets whose rate each call gives ----

// rateBuckets are token buckets held in memory, like limiter, but each call
// says the rate: a key's and a merchant's rates come from the rules.
type rateBuckets struct {
	mu    sync.Mutex
	m     map[string]*bucket
	sweep time.Time
}

func newRateBuckets() *rateBuckets { return &rateBuckets{m: map[string]*bucket{}} }

// take takes one token. It returns whether it could, the whole tokens left,
// how many seconds until the next one when it could not, and until full.
func (r *rateBuckets) take(key string, perSec, burst float64, now time.Time) (ok bool, left, wait, full int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now.Sub(r.sweep) > 5*time.Minute {
		for k, b := range r.m {
			if now.Sub(b.last) > 30*time.Minute {
				delete(r.m, k)
			}
		}
		r.sweep = now
	}
	b, found := r.m[key]
	if !found {
		b = &bucket{tokens: burst, last: now}
		r.m[key] = b
	}
	if perSec > 0 {
		b.tokens = math.Min(burst, b.tokens+now.Sub(b.last).Seconds()*perSec)
	}
	if b.tokens > burst {
		b.tokens = burst // the rule was lowered
	}
	b.last = now
	refill := func(need float64) int {
		if need <= 0 {
			return 0
		}
		if perSec <= 0 {
			return 3600
		}
		return int(math.Ceil(need / perSec))
	}
	if b.tokens < 1 {
		return false, 0, max(1, refill(1-b.tokens)), refill(burst - b.tokens)
	}
	b.tokens--
	return true, int(b.tokens), 0, refill(burst - b.tokens)
}

// ---- wrong keys by address ----

type authFails struct {
	mu sync.Mutex
	m  map[string]*failCount
}

type failCount struct {
	from  time.Time // the minute counted
	n     int
	until time.Time // locked until
}

func newAuthFails() *authFails { return &authFails{m: map[string]*failCount{}} }

// locked is how many seconds the address is still locked out, 0 when not.
func (a *authFails) locked(ip string, now time.Time) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.m[ip]
	if f == nil || !now.Before(f.until) {
		return 0
	}
	return int(math.Ceil(f.until.Sub(now).Seconds()))
}

func (a *authFails) add(ip string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.m) > 50000 {
		for k, f := range a.m {
			if now.Sub(f.from) > time.Minute && !now.Before(f.until) {
				delete(a.m, k)
			}
		}
	}
	f := a.m[ip]
	if f == nil || now.Sub(f.from) >= time.Minute {
		f = &failCount{from: now}
		a.m[ip] = f
	}
	f.n++
	if f.n >= openAuthFails {
		f.until = now.Add(openAuthLock)
	}
}

// ---- how slow the last minute was ----

// latencyWindow keeps the durations of the last minute's calls, in six
// slots of ten seconds, as counts by bucket (like the request metrics).
type latencyWindow struct {
	mu    sync.Mutex
	slots [6]latencySlot
}

type latencySlot struct {
	at     int64 // the slot's start, unix seconds / 10
	counts [len(app.LatencyBuckets) + 1]int
}

func newLatencyWindow() *latencyWindow { return &latencyWindow{} }

func (w *latencyWindow) observe(at time.Time, d time.Duration) {
	slot := at.Unix() / 10
	ms := int(d.Milliseconds())
	i := sort.SearchInts(app.LatencyBuckets[:], ms)
	w.mu.Lock()
	defer w.mu.Unlock()
	s := &w.slots[slot%6]
	if s.at != slot {
		*s = latencySlot{at: slot}
	}
	s.counts[i]++
}

// lastMinute is the last minute's calls by bucket, and how many.
func (w *latencyWindow) lastMinute(now time.Time) (counts [len(app.LatencyBuckets) + 1]int, total int) {
	cur := now.Unix() / 10
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.slots {
		if cur-s.at < 6 {
			for i, n := range s.counts {
				counts[i] += n
				total += n
			}
		}
	}
	return counts, total
}

// slowOver says the last minute's calls were slow: their 95th percentile
// over d, and at least openBusySlow of them in the buckets over d (as p95
// reads a bucket, at its upper bound).
func (w *latencyWindow) slowOver(now time.Time, d time.Duration) bool {
	if w.p95(now) <= d {
		return false
	}
	counts, _ := w.lastMinute(now)
	slow := 0
	for i, n := range counts {
		if i >= len(app.LatencyBuckets) || time.Duration(app.LatencyBuckets[i])*time.Millisecond > d {
			slow += n
		}
	}
	return slow >= openBusySlow
}

// p95 is the 95th percentile of the last minute, at the upper bound of its
// bucket; 0 with fewer than 20 calls (too few to say).
func (w *latencyWindow) p95(now time.Time) time.Duration {
	counts, total := w.lastMinute(now)
	if total < 20 {
		return 0
	}
	need := int(math.Ceil(0.95 * float64(total)))
	seen := 0
	for i, n := range counts {
		seen += n
		if seen >= need {
			if i < len(app.LatencyBuckets) {
				return time.Duration(app.LatencyBuckets[i]) * time.Millisecond
			}
			return time.Duration(2*app.LatencyBuckets[len(app.LatencyBuckets)-1]) * time.Millisecond
		}
	}
	return 0
}
