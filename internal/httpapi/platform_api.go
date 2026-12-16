package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The delivery platforms' API (docs/OPEN_API_DESIGN.md §5.3, §5.4, §7): a
// partner the platform's admin made signs in with its client id and secret
// for a token of an hour, connects a store with the code the store's owner
// gave it, and pushes the orders its customers placed. The door is the open
// API's: the same wrong-key lock, request log and busy check, with the
// partner's own buckets (§7.9): pushes apart from everything else, each
// store's pushes a minute, and pushes the last to be turned away.

// Classes of the partner's routes.
const (
	classToken = "token" // signing in: no partner yet, by address
	classCalls = "calls" // reads, bindings, status updates
	classPush  = "push"  // a pushed order
)

// pushShedP95 is how slow the last minute's calls are before even pushed
// orders are turned away (§8.5: 非常忙).
const pushShedP95 = 3 * time.Second

// platformRoute is one route of the partner's API.
type platformRoute struct {
	Method, Path, Class, Summary string
}

func (s *Server) pushRoutes(r *gin.Engine) {
	g := r.Group("/platform/v1", s.platformDoor)
	s.platformHandle(g, "POST", "/oauth/token", classToken, "Your client id and secret for a token of an hour", s.platformToken)
	s.platformHandle(g, "POST", "/bindings", classCalls, "Connect your shop to a store with the code its owner gave you", s.platformBind)
	s.platformHandle(g, "DELETE", "/bindings/:shop", classCalls, "Take your shop off: its orders are no longer taken", s.platformUnbind)
	s.platformHandle(g, "GET", "/stores/:shop/status", classCalls, "Open, paused or closed", s.platformStoreStatus)
	s.platformHandle(g, "POST", "/orders", classPush, "Push an order your customer placed", s.platformPush)
	s.platformHandle(g, "GET", "/orders/:no", classCalls, "One of your orders: its state and our amounts", s.pushedOrder)
	s.platformHandle(g, "POST", "/orders/:no/cancel", classCalls, "The customer or the platform called the order off", s.platformCancel)
	s.platformHandle(g, "POST", "/orders/:no/rider", classCalls, "Your rider: assigned, arrived, picked up, delivered or failed", s.platformRider)
	s.platformHandle(g, "POST", "/orders/:no/adjustments", classCalls, "Money you took back from the store after the order", s.platformAdjust)
}

func (s *Server) platformHandle(g *gin.RouterGroup, method, path, class, summary string, h gin.HandlerFunc) {
	full := "/platform/v1" + path
	s.open.platform[method+" "+full] = platformRoute{Method: method, Path: full, Class: class, Summary: summary}
	g.Handle(method, path, h)
}

// partnerOf is the partner signed in for the call.
func partnerOf(c *gin.Context) *app.OpenPartner {
	if oc := openCtx(c); oc != nil {
		return oc.partner
	}
	return nil
}

// platformDoor is the middleware of /platform/v1: record, sign in, limit.
func (s *Server) platformDoor(c *gin.Context) {
	start := time.Now()
	c.Header("Hippo-Api-Version", "v1")
	c.Header("Cache-Control", "no-store")
	route := c.FullPath()
	r, known := s.open.platform[c.Request.Method+" "+route]
	oc := s.openRecord(c, start, route)
	defer oc.done()
	if !known {
		c.Next()
		return
	}
	ip := c.ClientIP()
	if wait := s.open.fails.locked(ip, start); wait > 0 {
		oc.layer = "auth"
		openTooMany(c, "auth", wait, "too many wrong credentials from this address; try again later")
		return
	}
	if r.Class == classToken {
		// signing in: at most a few a second from an address, the token
		// lives an hour and is to be kept (§5.3)
		if ok, _, wait, _ := s.open.buckets.take("tok:"+ip, 2, 10, start); !ok {
			oc.layer = "token"
			openTooMany(c, "token", wait, "too many sign-ins; keep the token for its hour")
			return
		}
		c.Next()
		return
	}
	token := bearer(c)
	if token == "" {
		s.open.fails.add(ip, start)
		fail(c, app.Err(http.StatusUnauthorized, "UNAUTHENTICATED", "send your token as Authorization: Bearer hp_tok_…; POST /platform/v1/oauth/token gives one"))
		return
	}
	p, err := s.partnerFor(c, token)
	if err != nil {
		var ae *app.Error
		if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
			s.open.fails.add(ip, start)
		}
		fail(c, err)
		return
	}
	if !p.AllowsIP(ip) {
		fail(c, app.ErrD(http.StatusForbidden, "IP_NOT_ALLOWED", "the partner may not call from this address", map[string]any{"ip": ip}))
		return
	}
	oc.partner = p
	s.touchPartner(c, p.ID, ip, start)

	// busy: the platform's calls wait like the open API's; its pushed
	// orders only when the server is very busy (§8.5)
	if r.Class == classPush && s.pushBusy() || r.Class != classPush && s.openBusy() {
		oc.layer = "busy"
		c.Header("Retry-After", strconv.Itoa(openShedWait))
		fail(c, app.ErrD(http.StatusServiceUnavailable, "SERVER_BUSY", "the server is busy; try again in a few seconds",
			map[string]any{"retry_after": openShedWait}))
		return
	}
	lim := s.limitTable(c).ForPartner(p.ID)
	if p.Mode == "test" {
		lim = lim.Halved()
	}
	if !s.partnerLimit(c, oc, p, r.Class, lim, start) {
		return
	}
	share := 1
	if s.OpenStats != nil {
		share = s.OpenStats.Instances()
	}
	// a partner's calls at once; pushes may use more of the database than
	// the open API's half, so that they are the last to wait (§7.9)
	all := max(1, int(s.App.DB.Config().MaxConns)/2)
	if r.Class == classPush {
		all = max(1, int(s.App.DB.Config().MaxConns)*3/4)
	}
	release, full := s.open.enter(-p.ID, max(1, lim.Concurrent.Rate/share), all)
	switch full {
	case "concurrent":
		oc.layer, oc.remaining = "concurrent", intp(0)
		openTooMany(c, "concurrent", 1, "too many of your calls at once; wait for one to finish")
		return
	case "busy":
		oc.layer = "busy"
		c.Header("Retry-After", "1")
		fail(c, app.ErrD(http.StatusServiceUnavailable, "SERVER_BUSY", "the server is busy; try again in a second",
			map[string]any{"retry_after": 1}))
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(c.Request.Context(), openTimeout)
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	c.Next()
}

// pushBusy says the server is so busy that even pushed orders wait.
func (s *Server) pushBusy() bool {
	if s.open.forcePushBusy.Load() {
		return true
	}
	st := s.App.DB.Stat()
	if max := st.MaxConns(); max > 0 && st.AcquiredConns() >= max {
		return true
	}
	return s.open.latency.p95(time.Now()) > pushShedP95
}

// SetPushBusy makes the door act as if the server were very busy (tests).
func (s *Server) SetPushBusy(on bool) { s.open.forcePushBusy.Store(on) }

// partnerLimit takes the call from the partner's buckets and quota.
func (s *Server) partnerLimit(c *gin.Context, oc *openContext, p *app.OpenPartner, class string, lim app.PartnerLimits, now time.Time) bool {
	share := float64(1)
	if s.OpenStats != nil {
		share = float64(s.OpenStats.Instances())
	}
	b := lim.Calls
	quarterLeft, untilQuarter := 0, 0
	if class == classPush {
		b = lim.Push
	} else if lim.Quarter.Rate > 0 {
		used := 0
		if s.OpenStats != nil {
			used = s.OpenStats.PartnerUsed(p.ID)
		}
		quarterLeft = lim.Quarter.Rate - used
		untilQuarter = int(math.Ceil(time.Until(s.openQuarterEnds()).Seconds()))
		if quarterLeft <= 0 {
			oc.layer, oc.remaining = "15m", intp(0)
			openTooMany(c, "15m", untilQuarter, "you used your calls of these 15 minutes; pushed orders still go through")
			return false
		}
	}
	rate, burst := float64(b.Rate)/share, math.Max(1, float64(b.Burst)/share)
	ok, left, wait, full := s.open.buckets.take(fmt.Sprintf("p%d:%s", p.ID, class), rate, burst, now)
	if !ok {
		oc.layer, oc.remaining = class, intp(0)
		openTooMany(c, class, wait, "too many requests, slow down")
		return false
	}
	oc.remaining = intp(left)
	window := 1
	if rate > 0 {
		window = max(1, int(math.Ceil(burst/rate)))
	}
	policy := fmt.Sprintf(`"%s";q=%d;w=%d`, class, int(burst), window)
	state := fmt.Sprintf(`"%s";r=%d;t=%d`, class, left, full)
	if class != classPush && lim.Quarter.Rate > 0 {
		policy += fmt.Sprintf(`, "15m";q=%d;w=900`, lim.Quarter.Rate)
		state += fmt.Sprintf(`, "15m";r=%d;t=%d`, max(0, quarterLeft-1), untilQuarter)
	}
	c.Header("RateLimit-Policy", policy)
	c.Header("RateLimit", state)
	return true
}

// pushStoreLimit takes a pushed order from its store's minute (§7.9): one
// store far past any real kitchen's orders is a loop on the platform's side.
func (s *Server) pushStoreLimit(c *gin.Context, p *app.OpenPartner, shopRef string) bool {
	oc := openCtx(c)
	lim := s.limitTable(c).ForPartner(p.ID)
	if p.Mode == "test" {
		lim = lim.Halved()
	}
	share := float64(1)
	if s.OpenStats != nil {
		share = float64(s.OpenStats.Instances())
	}
	rate := float64(lim.PushStore.Rate) / 60 / share
	burst := math.Max(1, float64(lim.PushStore.Burst)/share)
	h := sha256.Sum256([]byte(shopRef))
	if ok, _, wait, _ := s.open.buckets.take(fmt.Sprintf("ps%d:%x", p.ID, h[:8]), rate, burst, time.Now()); !ok {
		oc.layer, oc.remaining = "push_store", intp(0)
		openTooMany(c, "push_store", wait, "too many orders for one store this minute")
		return false
	}
	return true
}

// partnerFor looks the token up, or takes what was looked up lately.
func (s *Server) partnerFor(ctx context.Context, token string) (*app.OpenPartner, error) {
	h := sha256.Sum256([]byte("p:" + token))
	now := time.Now()
	s.open.mu.Lock()
	if cached, ok := s.open.partners[h]; ok && now.Sub(cached.at) < openCallerTTL {
		s.open.mu.Unlock()
		return cached.partner, cached.err
	}
	s.open.mu.Unlock()
	p, err := s.App.PartnerByToken(ctx, token)
	var ae *app.Error
	if err != nil && !errors.As(err, &ae) {
		return nil, err
	}
	s.open.mu.Lock()
	if len(s.open.partners) >= 10000 {
		for k, v := range s.open.partners {
			if now.Sub(v.at) >= openCallerTTL {
				delete(s.open.partners, k)
			}
		}
	}
	if len(s.open.partners) < 10000 {
		s.open.partners[h] = partnerCached{partner: p, err: err, at: now}
	}
	s.open.mu.Unlock()
	return p, err
}

// ForgetPartner drops what this process remembers of a partner's tokens,
// after the platform changed, paused or stopped it.
func (s *Server) ForgetPartner(id int64) {
	s.open.mu.Lock()
	defer s.open.mu.Unlock()
	for h, c := range s.open.partners {
		if c.partner == nil || c.partner.ID == id {
			delete(s.open.partners, h)
		}
	}
}

// touchPartner notes the partner's last call, at most once a minute.
func (s *Server) touchPartner(ctx context.Context, id int64, ip string, now time.Time) {
	s.open.mu.Lock()
	last := s.open.touched[-id]
	due := now.Sub(last) >= time.Minute
	if due {
		s.open.touched[-id] = now
	}
	s.open.mu.Unlock()
	if due {
		_ = s.App.TouchPartner(context.WithoutCancel(ctx), id, ip)
	}
}

// ---- the routes ----

// platformToken trades the client id and secret for a token (OAuth 2.0
// client credentials): in the form, as JSON, or as HTTP Basic.
func (s *Server) platformToken(c *gin.Context) {
	var in struct {
		GrantType    string `json:"grant_type" form:"grant_type"`
		ClientID     string `json:"client_id" form:"client_id"`
		ClientSecret string `json:"client_secret" form:"client_secret"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if strings.HasPrefix(c.ContentType(), "application/json") {
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body"))
			return
		}
	} else if err := c.ShouldBind(&in); err != nil {
		fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid form"))
		return
	}
	if id, secret, ok := c.Request.BasicAuth(); ok {
		in.ClientID, in.ClientSecret = id, secret
	}
	if in.GrantType != "" && in.GrantType != "client_credentials" {
		fail(c, app.OpenFieldError("grant_type", "client_credentials"))
		return
	}
	ip := c.ClientIP()
	tok, p, err := s.App.PartnerSignIn(c, in.ClientID, in.ClientSecret, ip)
	if p != nil {
		openCtx(c).partner = p
	}
	if err != nil {
		var ae *app.Error
		if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
			s.open.fails.add(ip, time.Now())
		}
		fail(c, err)
		return
	}
	s.touchPartner(c, p.ID, ip, time.Now())
	c.JSON(200, tok)
}

func (s *Server) platformBind(c *gin.Context) {
	var in struct {
		Code    string `json:"code"`
		ShopRef string `json:"shop_ref"`
	}
	if !bind(c, &in) {
		return
	}
	shop, err := s.App.BindShop(c, partnerOf(c), in.Code, in.ShopRef)
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("open_branch", shop.Branch())
	c.JSON(201, gin.H{"data": shop})
}

func (s *Server) platformUnbind(c *gin.Context) {
	if err := s.App.PartnerUnbind(c, partnerOf(c), c.Param("shop")); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Server) platformStoreStatus(c *gin.Context) {
	st, err := s.App.PartnerShopStatus(c, partnerOf(c), c.Param("shop"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": st})
}

// platformPush takes a pushed order: 201 the first time, 200 and the same
// order when it comes again (§7.7).
func (s *Server) platformPush(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "TOO_LARGE", "the order is at most 1 MB"))
		return
	}
	var in app.PushInput
	if err := json.Unmarshal(raw, &in); err != nil {
		fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body"))
		return
	}
	p := partnerOf(c)
	if !s.pushStoreLimit(c, p, strings.TrimSpace(in.ShopRef)) {
		return
	}
	r, err := s.App.PushOrder(c, p, in, raw)
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("open_branch", r.BranchID)
	status := http.StatusCreated
	if r.Replayed {
		status = http.StatusOK
		openCtx(c).replayed = true
	}
	c.JSON(status, gin.H{"data": r})
}

func (s *Server) pushReply(c *gin.Context, r *app.PushResult, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("open_branch", r.BranchID)
	c.JSON(200, gin.H{"data": r})
}

func (s *Server) pushedOrder(c *gin.Context) {
	r, err := s.App.PushedOrder(c, partnerOf(c), c.Param("no"))
	s.pushReply(c, r, err)
}

func (s *Server) platformCancel(c *gin.Context) {
	var in struct {
		Reason     string     `json:"reason"`
		OccurredAt *time.Time `json:"occurred_at"`
	}
	if !bind(c, &in) {
		return
	}
	r, err := s.App.PushCancel(c, partnerOf(c), c.Param("no"), in.Reason, in.OccurredAt)
	s.pushReply(c, r, err)
}

func (s *Server) platformRider(c *gin.Context) {
	var in app.PushRiderInput
	if !bind(c, &in) {
		return
	}
	r, err := s.App.PushRider(c, partnerOf(c), c.Param("no"), in)
	s.pushReply(c, r, err)
}

func (s *Server) platformAdjust(c *gin.Context) {
	var in app.PushAdjustInput
	if !bind(c, &in) {
		return
	}
	r, err := s.App.PushAdjust(c, partnerOf(c), c.Param("no"), in)
	s.pushReply(c, r, err)
}

// ---- the platform's admin: partners (§5.3) ----

func (s *Server) partnerAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/open-api/partners", s.adminPartners)
	admin.POST("/open-api/partners", s.adminCreatePartner)
	admin.GET("/open-api/partners/:pid", s.adminPartner)
	admin.PUT("/open-api/partners/:pid", s.adminUpdatePartner)
	admin.POST("/open-api/partners/:pid/secret", s.adminRenewPartnerSecret)
	admin.POST("/open-api/partners/:pid/:action", s.adminPartnerAction) // pause, resume, disable
}

func (s *Server) adminPartners(c *gin.Context) {
	l, err := s.App.AdminOpenPartners(c)
	reply(c, gin.H{"partners": l, "mode": s.App.OpenKeyMode()}, err)
}

func (s *Server) adminPartner(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	p, err := s.App.AdminOpenPartner(c, id)
	reply(c, gin.H{"partner": p}, err)
}

// The secret is in the answer this once; only its HMAC is kept.
func (s *Server) adminCreatePartner(c *gin.Context) {
	var in app.OpenPartnerInput
	if !bind(c, &in) {
		return
	}
	p, secret, err := s.App.AdminCreatePartner(c, adminActor(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(201, gin.H{"partner": p, "client_secret": secret})
}

func (s *Server) adminUpdatePartner(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	var in app.OpenPartnerInput
	if !bind(c, &in) {
		return
	}
	p, err := s.App.AdminUpdatePartner(c, adminActor(c), id, in)
	s.ForgetPartner(id)
	reply(c, gin.H{"partner": p}, err)
}

func (s *Server) adminRenewPartnerSecret(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	p, secret, err := s.App.AdminRenewPartnerSecret(c, adminActor(c), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"partner": p, "client_secret": secret})
}

func (s *Server) adminPartnerAction(c *gin.Context) {
	id, ok := idParam(c, "pid")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	p, err := s.App.AdminPartnerAction(c, adminActor(c), id, c.Param("action"), in.Reason)
	s.ForgetPartner(id)
	reply(c, gin.H{"partner": p}, err)
}

// ---- the store's owner: connecting the store (§5.4) ----

func (s *Server) platformBindingRoutes(auth *gin.RouterGroup) {
	base := "/merchant/branches/:bid/platform-bindings"
	auth.GET(base, s.listPlatformBindings)
	auth.POST(base+"/code", s.limit(s.openKeyLimit), s.newBindingCode)
	auth.DELETE(base+"/:brand/:platform", s.limit(s.openKeyLimit), s.unbindPlatformShop)
}

func (s *Server) listPlatformBindings(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	l, err := s.App.PlatformBindings(c, bid)
	reply(c, gin.H{"bindings": l}, err)
}

func (s *Server) newBindingCode(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	var in struct {
		BrandID    int64  `json:"brand_id"`
		PlatformID int64  `json:"platform_id"`
		Password   string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	code, err := s.App.NewBindingCode(c, currentUser(c), bid, in.BrandID, in.PlatformID, in.Password)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(201, code)
}

func (s *Server) unbindPlatformShop(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	brand, ok := idParam(c, "brand")
	if !ok {
		return
	}
	platform, ok := idParam(c, "platform")
	if !ok {
		return
	}
	if err := s.App.UnbindShop(c, currentUser(c), bid, brand, platform); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
