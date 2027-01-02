// Package httpapi is the HTTP layer: authentication, binding, error mapping
// and SSE. Business rules live in internal/app.
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/db"
	"github.com/brianabc121/waimai/internal/keep"
)

const (
	staffCookie    = "sid"
	adminCookie    = "sid_admin" // the platform's own sign-in (docs/STAFF_ACCESS_DESIGN.md §5.5)
	customerCookie = "cs"
	// customerKey is where a request keeps its customer (Server.customer)
	customerKey = "customer"
)

type Server struct {
	App *app.App
	Cfg config.Config
	Hub *Hub
	// Metrics, when set, counts every API request for the back office.
	Metrics *app.Metrics
	// Geo, when set, counts the crawlers' reads of the public pages and the
	// visits AI assistants send (docs/GEO_DESIGN.md §5).
	Geo *app.GeoTally
	// OpenStats counts the open API's calls and keeps its request log
	// (docs/OPEN_API_DESIGN.md §9.4); Run writes it.
	OpenStats *app.OpenStats
	// open is the open API's door: its buckets and what it remembers.
	open *openGate
	// Webhooks sends the merchants' events (docs/OPEN_API_DESIGN.md §6.8);
	// Run sends.
	Webhooks *WebhookSender
	// ThemeStats counts what the store pages' shells tell of their
	// templates (docs/STORE_THEME_DESIGN.md §9); Run writes it.
	ThemeStats *app.ThemeStats

	publicWrites *limiter    // quotes, orders
	reportLimit  *limiter    // reports against a store
	leadLimit    *limiter    // the website's form to join
	helperLimit  *limiter    // questions to the helper's model (docs/HELPER_DESIGN.md §16.3)
	mallLimit    *limiter    // marketplace listings
	browsing     *browseGate // the plaza's pages
	otpLimit     *limiter
	loginLimit   *limiter
	// Approval codes lock after five wrong tries each; this only stops floods.
	approveLimit *limiter
	// Guests at the tables usually share the restaurant's one public address,
	// so the dine-in limit is per address but much wider.
	tableLimit *limiter
	// A customer's messages and "正在输入…": one address can be a shop's
	// Wi-Fi or a phone network full of people, and the app already counts
	// each one's messages (chatRate) and typing (TypingGap), so this only
	// stops floods, like tableLimit.
	chatLimit *limiter
	// heavyLimit: reads that go over many rows (a person's commission, the
	// comparison of parcel stores), per address (review R11, R18)
	heavyLimit *limiter
	// ships keeps the comparisons of parcel stores for a short while
	ships *keep.Store[*app.ShipList]
	// shareLimit: news passed on, per address (review R26)
	shareLimit *limiter
	// pasteLimit: pasted messages read (docs/ADDRESS_PASTE_DESIGN.md section
	// 14), per customer; deskPasteLimit per store
	pasteLimit, deskPasteLimit *limiter
	// openKeyLimit: the owner's changes of open API keys, per address; each
	// asks the password again, which counts like a sign-in.
	openKeyLimit *limiter
	// phoneAskLimit: the order desk asking whether a number is a customer's
	// account, per person (review 4985cb9 D2-4): typing an order asks a few
	// times, going down a list of numbers is stopped
	phoneAskLimit *limiter
	// balanceAskLimit: the desk asking a number's store balance, or closing
	// its standing yes, per person (review 21f1e0c B31+B32-10)
	balanceAskLimit *limiter
	// teleLimit: the keys of Telegram bots tried, per address; each asks Telegram
	teleLimit *limiter
	// beaconLimit: the store pages' template counts, per address (a page
	// sends when it is left, or every minute with something to tell)
	beaconLimit *limiter
	// template is the built index.html the public pages start from (seo.go).
	template *pageTemplate
	pages    *keep.Store[*app.PageHead]
	// home keeps the head offices' home pages, overviews the other pages
	// that add up a lot (kept.go)
	home, overviews *answers
	// keepsNothing: that is off, and there is nothing to forget
	keepsNothing bool
}

func NewServer(a *app.App, cfg config.Config, hub *Hub) *Server {
	s := &Server{App: a, Cfg: cfg, Hub: hub,
		publicWrites: newLimiter(60, 30),
		reportLimit:  newLimiter(3, 3),
		// a few sends of the website's form, then one a minute
		leadLimit:   newLimiter(1, 5),
		helperLimit: newLimiter(20, 10),
		mallLimit:   newLimiter(120, 60),
		browsing:    newBrowseGate(),
		// Everyone who orders logs in, and many customers can share one
		// address; the daily caps in RequestOTP are what limit the cost.
		otpLimit:     newLimiter(20, 20),
		loginLimit:   newLimiter(10, 10),
		approveLimit: newLimiter(30, 30),
		tableLimit:   newLimiter(600, 200),
		chatLimit:    newLimiter(600, 200),
		heavyLimit:   newLimiter(30, 15),
		ships:        keep.New[*app.ShipList](keepSeconds(cfg.PageCacheSeconds), 2000),
		shareLimit:   newLimiter(10, 20),
		pasteLimit:   newLimiter(10, 10),
		// a store's staff, together
		deskPasteLimit:  newLimiter(60, 30),
		openKeyLimit:    newLimiter(30, 20),
		phoneAskLimit:   newLimiter(30, 30),
		balanceAskLimit: newLimiter(30, 30),
		template:        &pageTemplate{},
		pages:           newPages(cfg.PageCacheSeconds),
		home:            newAnswers(keepHome, cfg.PageCacheSeconds),
		overviews:       newAnswers(keepPages, cfg.PageCacheSeconds),
		keepsNothing:    keepSeconds(cfg.PageCacheSeconds) == 0,
		OpenStats:       a.NewOpenStats(log.Printf),
		ThemeStats:      a.NewThemeStats(log.Printf),
		beaconLimit:     newLimiter(120, 60),
		teleLimit:       newLimiter(10, 10),
		open:            newOpenGate(),
	}
	s.Webhooks = newWebhookSender(s)
	hub.tell(s.heard)
	return s
}

// ---- helpers ----

func fail(c *gin.Context, err error) {
	rid := c.GetString("request_id")
	var ae *app.Error
	if errors.As(err, &ae) {
		c.Set(errorCodeKey, ae.Code)
		if d, ok := ae.Details.(map[string]any); ok {
			if f, ok := d["field"].(string); ok {
				c.Set(errorFieldKey, f)
			}
		}
		// in Chinese for a caller of the open API that asks for it (open_errors_zh.go)
		c.AbortWithStatusJSON(ae.Status, gin.H{"error": gin.H{
			"code": ae.Code, "message": openMessage(c, ae.Code, ae.Details, ae.Message), "details": ae.Details, "request_id": rid}})
		return
	}
	log.Printf("request %s %s %s failed: %v", rid, c.Request.Method, c.FullPath(), err)
	c.Set(errorCodeKey, "INTERNAL")
	if db.Stopped(err) {
		// the back office's list of errors says so, and its front page counts them
		c.Set(errorCodeKey, app.CodeDBTimeout)
	}
	c.Set(errorMessageKey, err.Error())
	c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": gin.H{
		"code": "INTERNAL", "message": openMessage(c, "INTERNAL", nil, "internal error"), "request_id": rid}})
}

func bind(c *gin.Context, v any) bool {
	// No JSON command needs more than this; larger bodies are refused unread.
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if err != nil {
		fail(c, app.Err(http.StatusUnprocessableEntity, "VALIDATION", "invalid JSON body"))
		return false
	}
	if err := binding.JSON.BindBody(raw, v); err != nil {
		// where it does not fit (bind_field.go)
		fail(c, bindError(raw, err, strings.HasPrefix(c.FullPath(), "/open/")))
		return false
	}
	return true
}

func idParam(c *gin.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		fail(c, app.ErrNotFound)
		return 0, false
	}
	return id, true
}

func (s *Server) setCookie(c *gin.Context, name, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: cookieName(c, name), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
}

func currentUser(c *gin.Context) *app.User {
	u, _ := c.Get("user")
	user, _ := u.(*app.User)
	return user
}

// replayable marks a request whose action is idempotent by its
// Idempotency-Key: sent again with an approval that it already spent, it is
// let through to find its earlier result (the action itself refuses to do
// anything new, see app.ApprovalReplayOnly).
func replayable(c *gin.Context) { c.Set("approval_replayable", true) }

// useApproval spends the request's X-Approval on one of perms and notes who
// approved. An approval spent on a request that is then refused (4xx) is
// given back by approvalBack.
func (s *Server) useApproval(c *gin.Context, bid int64, perms []string) error {
	key := ""
	if c.GetBool("approval_replayable") {
		key = c.GetHeader("Idempotency-Key")
	}
	u, err := s.App.UseApproval(c, c.GetHeader("X-Approval"), bid, currentUser(c).ID, perms, key)
	if err != nil {
		return err
	}
	if u.Replay {
		c.Set(app.ApprovalReplayOnly, true)
	} else {
		c.Set("approval_spent", u)
	}
	c.Set("approved_by", u.By)
	return nil
}

// approvalBack gives an approval back when the request it was spent on was
// refused: a failed check must not cost the manager's code.
func (s *Server) approvalBack(c *gin.Context) {
	c.Next()
	v, ok := c.Get("approval_spent")
	if !ok || c.Writer.Status() < 400 || c.Writer.Status() >= 500 {
		return
	}
	if err := s.App.RestoreApproval(context.WithoutCancel(c.Request.Context()), c.GetHeader("X-Approval"), v.(*app.ApprovalUse)); err != nil {
		log.Printf("restore approval: %v", err)
	}
}

func staffActor(c *gin.Context) app.Actor {
	u := currentUser(c)
	a := app.Actor{Type: "staff", ID: u.ID, ApprovedBy: c.GetInt64("approved_by")}
	// A key is never a person at a station: what it marks is nobody's own
	// work and clocks nobody on (docs/OPEN_API_DESIGN.md §6.3).
	if u.Entry == app.EntryAPI {
		a.Via = "api"
		return a
	}
	// The workbench and the kitchen screen say which of them is asking.
	if via := c.Query("via"); via == "work" || via == "board" {
		a.Via = via
	}
	return a
}

// What a route needs, as any-of lists of permissions (docs/STAFF_ACCESS_DESIGN.md
// §6). The owner has every permission; a manager or an order taker has what
// the owner allowed; staff without a back-office role have none.
//
// Two words are not permissions: "any" is anyone with a role in the store,
// "kitchen" is anyone who works a station or the packing counter.
const (
	needAny     = "any"
	needKitchen = "kitchen"
)

func need(perms ...string) []string { return perms }

var (
	pAny       = need(needAny)
	pOrderView = need(app.PermOrderView)
	// pOrderRead is who may read one whole order: whoever lists, follows,
	// handles or enters orders at the desk, or runs the tables.
	pOrderRead = need(app.PermOrderView, app.PermOrderProgress, app.PermOrderHandle, app.PermOrderCancel,
		app.PermOrderAftersale, app.PermOrderManual, app.PermOrderPlatform, app.PermTableUse)
	pProgress     = need(app.PermOrderProgress)
	pHandle       = need(app.PermOrderHandle)
	pCancel       = need(app.PermOrderCancel)
	pAftersale    = need(app.PermOrderAftersale)
	pManual       = need(app.PermOrderManual)
	pPlatform     = need(app.PermOrderPlatform)
	pHandoff      = need(app.PermOrderHandle, needKitchen)
	pRiders       = need(app.PermRiderView, app.PermOrderHandle)
	pTable        = need(app.PermTableUse)
	pTableManage  = need(app.PermTableManage)
	pMemberView   = need(app.PermMemberView)
	pMemberLookup = need(app.PermMemberView, app.PermOrderManual)
	pMemberWrite  = need(app.PermMemberEdit, app.PermOrderManual)
	pChat         = need(app.PermChatReply)
	pChatSettings = need(app.PermChatSettings)
	pSupport      = need(app.PermSupport)
	pRiderChat    = need(app.PermRiderChat)
	pSoldOut      = need(app.PermMenuSoldOut, app.PermMenuEdit, needKitchen)
	pMenuEdit     = need(app.PermMenuEdit)
	pTranslate    = need(app.PermMenuTranslate)
	pDesign       = need(app.PermStoreDesign)
	pPictures     = need(app.PermStoreDesign, app.PermSettings)
	pImage        = need(app.PermMenuEdit, app.PermStoreDesign, app.PermSettings, app.PermMall, app.PermPostWrite)
	// a ticket to upload gives nothing by itself: what is done with the file is checked where it is used
	pUpload = need(app.PermMenuEdit, app.PermStoreDesign, app.PermSettings, app.PermMall, app.PermChatReply, app.PermSupport, app.PermPostWrite,
		app.PermParcelInbound, app.PermParcelPack, app.PermChecklistManage, needWarehouse, app.PermTrainingManage)
	pPromo = need(app.PermPromo)
	pMall  = need(app.PermMall)
	pCash  = need(app.PermCash)
	// how the customer wants their change, said for them: whoever takes or
	// handles the store's orders
	pChangeTo    = need(app.PermOrderHandle, app.PermOrderManual)
	pBills       = need(app.PermBills)
	pMap         = need(app.PermDeliveryMap)
	pStaffView   = need(app.PermStaffView)
	pStaffManage = need(app.PermStaffManage)
	pAttend      = need(app.PermStaffAttend)
	pReports     = need(app.PermStaffReports)
	pSettings    = need(app.PermSettings)
	pKitchen     = need(app.PermKitchenScreen, needKitchen)
	pOwner       = need("owner")
)

// allowed checks the user's permissions in a branch. A branch the user has no
// role in is reported as not found, so that ids of other merchants leak nothing.
func allowed(c *gin.Context, branchID int64, perms []string) bool {
	if err := permError(c, branchID, perms); err != nil {
		fail(c, err)
		return false
	}
	return true
}

// viewReads are the reads that are a POST, to keep a phone number out of the
// address: the platform's view of a store has them like the others (review
// d70f746 B28a…B32-4).
var viewReads = map[string]bool{"POST " + bo + "customer-balance": true}

func permError(c *gin.Context, branchID int64, perms []string) error {
	if err := roleError(c, branchID, perms); err != nil {
		return err
	}
	// a write of a feature the store has off (docs/MERCHANT_FEATURES_DESIGN.md
	// GJ8), told only to one who may make it
	return featureHeld(c, currentUser(c), branchID)
}

// roleError is permError's part of who may: the person's role and posts in
// the store, the platform's view, a merchant that owes the platform.
func roleError(c *gin.Context, branchID int64, perms []string) error {
	u := currentUser(c)
	role := u.RoleIn(branchID)
	if role == "" && u.PlatformView() {
		// The platform can look at any store's back office but not act in it:
		// accepting orders or reconciling cash stays with the merchant.
		if c.Request.Method == http.MethodGet || viewReads[c.Request.Method+" "+c.FullPath()] {
			return nil
		}
		return app.Err(http.StatusForbidden, "READ_ONLY", "the platform view of a store is read-only")
	}
	if role == "" {
		return app.ErrNotFound
	}
	// a merchant that owes the platform's fee up to its limit can only look
	// (FW13): the write is about one of its stores and is not an open one
	if err := feeHeld(c, u, branchID); err != nil {
		return err
	}
	// A workbench sign-in reaches only what the workbench uses: the live
	// updates, the menu and stations, and what a station or the packing
	// counter does (docs/STAFF_ACCESS_DESIGN.md §5.4).
	if u.Entry == app.EntryWork {
		for _, p := range perms {
			if p == needAny || p == needKitchen && u.InStore(branchID) || holdsPost(u, branchID, p) {
				return nil
			}
		}
		if role == "staff" {
			return errForbidden
		}
		return app.Err(http.StatusForbidden, "WORK_SESSION", "sign in to the back office for this")
	}
	for _, p := range perms {
		switch {
		case p == needAny,
			p == "owner" && role == "owner",
			p == needKitchen && u.InStore(branchID),
			holdsPost(u, branchID, p),
			u.Can(branchID, p):
			return nil
		}
	}
	if len(perms) == 1 && perms[0] == "owner" {
		return app.Err(http.StatusForbidden, "OWNER_ONLY", "only the owner can do this")
	}
	return errForbidden
}

var errForbidden = app.Err(http.StatusForbidden, "FORBIDDEN", "your role cannot do this")

// holdsPost says p is a post word (the warehouse or the pickup point of a
// parcel store) and the user holds that post in the branch.
func holdsPost(u *app.User, branchID int64, p string) bool {
	switch p {
	case needWarehouse:
		return u.HasPost(branchID, app.PostWarehouse)
	case needPoint:
		return u.HasPost(branchID, app.PostPickup)
	}
	return false
}

// branchScope reads :bid and checks the role.
func branchScope(c *gin.Context, perms []string) (int64, bool) {
	bid, ok := idParam(c, "bid")
	if !ok {
		return 0, false
	}
	return bid, allowed(c, bid, perms)
}

// orderScope reads :id, resolves the order's branch and checks the role.
func (s *Server) orderScope(c *gin.Context, roles []string) (int64, bool) {
	id, ok := idParam(c, "id")
	if !ok {
		return 0, false
	}
	bid, err := s.App.OrderBranch(c, id)
	if err != nil {
		fail(c, err)
		return 0, false
	}
	err = permError(c, bid, roles)
	// What the role may not do, a manager may approve for this one time
	// (docs/STAFF_ACCESS_DESIGN.md §7).
	if err == errForbidden && c.GetHeader("X-Approval") != "" {
		if aerr := s.useApproval(c, bid, roles); aerr != nil {
			fail(c, aerr)
			return 0, false
		}
		return id, true
	}
	if err != nil {
		fail(c, err)
		return 0, false
	}
	return id, true
}

// ---- middleware ----

func requestID(c *gin.Context) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	c.Set("request_id", id)
	c.Header("X-Request-Id", id)
	c.Next()
}

// csrf requires a custom header on every state-changing API call. Browsers do
// not let cross-site forms set it, and the API serves no CORS headers.
func csrf(c *gin.Context) {
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
	default:
		// a key is no cookie a page could be tricked into sending
		if c.GetHeader("X-Requested-With") == "" && keyToken(c) == "" {
			fail(c, app.Err(http.StatusForbidden, "CSRF", "missing X-Requested-With header"))
			return
		}
	}
	c.Next()
}

func (s *Server) limit(l *limiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !l.allow(c.ClientIP()) {
			fail(c, app.Err(http.StatusTooManyRequests, "RATE_LIMITED", "too many requests, slow down"))
			return
		}
		c.Next()
	}
}

// sessionToken reads the staff session: the app sends it in the Authorization
// header, a browser in its cookie.
func sessionToken(c *gin.Context) string {
	if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(h[len("Bearer "):])
	}
	token, _ := readCookie(c, staffCookie)
	return token
}

// sessionFor picks the sign-in a request is made under. The platform's back
// office uses only its own; its read-only view of a store says so with a
// header, or is simply the only sign-in the browser has (pictures and live
// updates cannot send headers). The stores' pages say "staff".
func sessionFor(c *gin.Context) (token string, admin bool) {
	if strings.HasPrefix(c.Request.URL.Path, "/api/v1/admin/") || c.GetHeader("X-Session") == "admin" || c.Query("as") == "admin" {
		token, _ = readCookie(c, adminCookie)
		return token, true
	}
	if token = sessionToken(c); token != "" || c.GetHeader("X-Session") == "staff" {
		return token, false
	}
	token, _ = readCookie(c, adminCookie)
	return token, true
}

func (s *Server) requireUser(c *gin.Context) {
	if key := keyToken(c); key != "" {
		s.keyAtBackOffice(c, key)
		return
	}
	token, admin := sessionFor(c)
	var u *app.User
	var err error
	if token != "" && fromMemory(c) {
		u, err = s.App.UserToRead(c, token)
	} else if token != "" {
		u, err = s.App.UserBySession(c, token)
	}
	if token == "" || err != nil || admin != (u.Entry == app.EntryAdmin) {
		fail(c, app.Err(http.StatusUnauthorized, "UNAUTHENTICATED", "please sign in"))
		return
	}
	// The platform's sign-in ends after 12 hours nobody used it: its pages
	// say X-Active when the person touched them lately, so that what they
	// fetch by themselves (counts, live updates) does not keep it going.
	if admin && c.GetHeader("X-Active") == "1" {
		s.App.TouchSession(c, token)
	}
	c.Set("user", u)
	if !s.feeGate(c) {
		return
	}
	if err := workFeatureHeld(c, u); err != nil {
		fail(c, err)
		return
	}
	if err := riderFeatureHeld(c, u); err != nil {
		fail(c, err)
		return
	}
	if writes(c) {
		defer s.App.StaffWriting(u)()
		defer s.forgetKept(c, u)
	}
	c.Next()
}

// writes says that the request may change something.
func writes(c *gin.Context) bool {
	return c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead
}

// fromMemory says whether who asks may be known from memory
// (docs/PERFORMANCE_DESIGN.md P8): a request that only looks at something. Not
// those that ask just that, who they are and whether their store is stopped,
// nor a stream, which stays open for long.
func fromMemory(c *gin.Context) bool {
	switch route := c.FullPath(); route {
	case "/api/v1/auth/me", "/api/v1/merchant/branches/:bid/fees/lock":
		return false
	default:
		return !writes(c) && !strings.HasSuffix(route, "/events")
	}
}

func requireAdmin(c *gin.Context) {
	if !currentUser(c).IsPlatformAdmin {
		fail(c, app.Err(http.StatusForbidden, "FORBIDDEN", "platform admin only"))
		return
	}
	c.Next()
}

// ---- routes ----

func (s *Server) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.ContextWithFallback = true // lets handlers pass *gin.Context as the request context
	r.Use(gin.Recovery(), requestID, s.securityHeaders, s.metrics, longQueries, s.approvalBack)
	_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"})

	r.GET("/healthz", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	r.GET("/readyz", func(c *gin.Context) {
		if err := s.App.DB.Ping(c); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"ok": false})
			return
		}
		c.JSON(200, gin.H{"ok": true})
	})

	api := r.Group("/api/v1", csrf, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Next()
	}, s.customerSays)

	// customer
	api.GET("/config", s.publicConfig)
	api.GET("/stores/:slug", s.cdnImages, s.storefront)
	// what the store page tells of its template (docs/STORE_THEME_DESIGN.md §9)
	api.POST("/theme-beacon", s.limit(s.beaconLimit), s.themeBeacon)
	api.GET("/theme-presets", s.themePresetNames)
	api.GET("/cash-rules", s.cashRule)
	api.POST("/stores/:slug/locate", s.limit(s.publicWrites), s.locate)
	api.GET("/address-suggest", s.limit(s.mallLimit), s.addressSuggest)
	api.POST("/address-book/:id/report", s.limit(s.publicWrites), s.reportBookAddress)
	api.POST("/address-parse", s.limit(s.publicWrites), s.addressParse)
	api.POST("/otp/request", s.limit(s.otpLimit), s.otpRequest)
	api.POST("/otp/verify", s.limit(s.otpLimit), s.otpVerify)
	api.GET("/customer/session", s.customerSession)
	api.POST("/customer/logout", s.customerLogout)
	api.PUT("/customer/lang", s.limit(s.publicWrites), s.saveCustomerLang)
	api.GET("/customer/addresses", s.listAddresses)
	api.POST("/customer/addresses", s.limit(s.publicWrites), s.saveAddress)
	api.PUT("/customer/addresses/:id", s.limit(s.publicWrites), s.saveAddress)
	api.DELETE("/customer/addresses/:id", s.limit(s.publicWrites), s.deleteAddress)
	api.GET("/customer/addresses/:id/photo", s.addressPhoto)
	api.POST("/customer/addresses/:id/photo", s.limit(s.publicWrites), s.saveAddressPhoto)
	api.DELETE("/customer/addresses/:id/photo", s.limit(s.publicWrites), s.deleteAddressPhoto)
	api.GET("/customer/note-memory", s.customerNoteMemory)
	api.DELETE("/customer/note-memory", s.limit(s.publicWrites), s.forgetCustomerNote)
	api.DELETE("/customer/note-memory/all", s.limit(s.publicWrites), s.forgetAllCustomerNotes)
	api.PUT("/customer/note-memory/settings", s.limit(s.publicWrites), s.customerNoteSettings)
	api.POST("/stores/:slug/quotes", s.limit(s.publicWrites), s.createQuote)
	api.POST("/stores/:slug/orders", s.limit(s.publicWrites), s.placeOrder)
	api.GET("/stores/:slug/orders/placed", s.placedOrder)
	api.GET("/customer/orders", s.customerOrders)
	api.GET("/customer/orders/:token", s.customerOrder)
	api.GET("/customer/orders/:token/reorder", s.customerReorder)
	api.POST("/customer/orders/:token/aftersale", s.limit(s.publicWrites), s.customerAftersale)
	api.POST("/customer/orders/:token/cancel", s.limit(s.publicWrites), s.customerCancel)
	s.customerRunPayRoutes(api)
	s.payAskRoutes(api)
	s.runPlaceRoutes(api)
	api.POST("/customer/orders/:token/redeliver", s.limit(s.publicWrites), s.customerRedeliver)
	api.POST("/customer/orders/:token/change-to", s.limit(s.publicWrites), s.customerChangeTo)
	api.POST("/customer/orders/:token/change-dispute", s.limit(s.publicWrites), s.customerChangeDispute)
	api.POST("/customer/orders/:token/append/quote", s.limit(s.publicWrites), s.customerAddonQuote)
	api.POST("/customer/orders/:token/append", s.limit(s.publicWrites), s.customerAddon)
	api.DELETE("/customer/orders/:token/append/:seq", s.limit(s.publicWrites), s.customerAddonCancel)
	api.GET("/customer/orders/:token/details", s.customerEditWindow)
	api.POST("/customer/orders/:token/details/quote", s.limit(s.publicWrites), s.customerQuoteDetails)
	api.POST("/customer/orders/:token/details", s.limit(s.publicWrites), s.customerEditDetails)
	api.DELETE("/customer/orders/:token/change-request", s.limit(s.publicWrites), s.customerWithdrawChange)
	api.GET("/customer/orders/:token/events", s.customerEvents)
	api.GET("/customer/orders/:token/tracking", s.customerTracking)
	api.GET("/images/:token", s.image)
	api.GET("/images/:token/s", s.smallImage(false))
	api.GET("/images/:token/m", s.smallImage(true))
	api.GET("/media/:token", s.mediaFile)
	// a receipt's photo sent to the supplier (docs/INVENTORY_FORM_DESIGN.md §7)
	api.GET("/stock-photos/:id/:until/:sig", s.limit(s.mallLimit), s.sharedStockPhoto)
	api.GET("/media/:token/poster", s.mediaPoster)
	api.GET("/stores/:slug/reviews", s.storeReviews)
	// the store's group orders its page shows (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ17)
	api.GET("/stores/:slug/runs", s.limit(s.mallLimit), s.storeRuns)
	api.GET("/stores/:slug/coupons", s.storeCoupons)
	api.POST("/stores/:slug/coupons/:id/claim", s.limit(s.publicWrites), s.claimCoupon)
	api.POST("/stores/:slug/reports", s.limit(s.reportLimit), s.reportStore)
	api.GET("/customer/orders/:token/review", s.orderReview)
	api.POST("/customer/orders/:token/review", s.limit(s.publicWrites), s.submitReview)
	// the writer deletes their review: for good, and the order is not reviewed again (docs/STORE_REVIEW_DESIGN.md)
	api.DELETE("/customer/orders/:token/review", s.limit(s.publicWrites), s.removeReview)
	s.meRoutes(api)
	s.chatRoutes(api)
	s.inboxRoutes(api)
	s.cardRoutes(api)
	s.mallRoutes(api)

	// dine-in guests: scanned table code or paired tablet
	api.POST("/table-sessions/exchange", s.limit(s.tableLimit), s.exchangeTableCode)
	api.POST("/table-devices/pair", s.limit(s.loginLimit), s.pairDevice)
	api.GET("/table-sessions/current", s.currentTable)
	api.POST("/table-sessions/current/batches", s.limit(s.tableLimit), s.guestBatch)
	api.POST("/table-sessions/current/credit", s.limit(s.tableLimit), s.tableCredit)
	api.GET("/table-sessions/current/events", s.tableEvents)

	// auth
	api.POST("/auth/login", s.limit(s.loginLimit), s.login)
	api.POST("/auth/token", s.limit(s.loginLimit), s.tokenLogin)
	api.POST("/auth/logout", s.logout)
	api.POST("/admin/auth/login", s.limit(s.loginLimit), s.adminLogin)
	api.POST("/admin/auth/logout", s.adminLogout)

	auth := api.Group("", s.requireUser)
	s.riderChatRoutes(api, auth)
	s.signupRoutes(api, auth)
	auth.GET("/auth/me", func(c *gin.Context) { c.JSON(200, currentUser(c)) })
	s.helperRoutes(api, auth)
	auth.POST("/auth/entry", s.limit(s.loginLimit), s.switchEntry)

	// merchant order desk
	auth.GET("/merchant/branches/:bid/orders", s.listOrders)
	auth.GET("/merchant/branches/:bid/order-lookup", s.orderLookup)
	auth.GET("/merchant/branches/:bid/chats/of-orders", s.ordersUnread)
	auth.GET("/merchant/branches/:bid/events", s.branchEvents)
	auth.GET("/merchant/branches/:bid/riders", s.listRiders)
	auth.GET("/merchant/orders/:id", s.getOrder)
	auth.GET("/merchant/orders/:id/proof", s.orderProofPhoto)
	auth.GET("/merchant/orders/:id/address-photo", s.orderAddressPhoto)
	auth.POST("/merchant/orders/:id/accept", s.acceptOrder)
	auth.POST("/merchant/orders/:id/reject", s.rejectOrder)
	auth.POST("/merchant/orders/:id/pay-ask", s.decidePayAsk)
	auth.POST("/merchant/orders/:id/cancel", s.cancelOrder)
	auth.POST("/merchant/orders/:id/delete", s.deleteOrder)
	auth.POST("/merchant/orders/:id/restore", s.restoreOrder)
	auth.PUT("/merchant/orders/:id/bags", s.setBags)
	auth.POST("/merchant/orders/:id/back-to-counter", s.backToCounter)
	auth.POST("/merchant/orders/:id/unpack", s.unpackOrder)
	auth.POST("/merchant/orders/:id/back-to-kitchen", s.backToKitchen)
	// 做好了 where the store has no kitchen screen (docs/MERCHANT_FEATURES_DESIGN.md §22)
	auth.POST("/merchant/orders/:id/made", s.madeHere)
	auth.POST("/merchant/orders/:id/append/quote", s.staffAddonQuote)
	auth.POST("/merchant/orders/:id/append", s.staffAddon)
	auth.POST("/merchant/orders/:id/batches/:seq/accept", s.acceptAddon)
	auth.POST("/merchant/orders/:id/batches/:seq/reject", s.rejectAddon)
	auth.POST("/merchant/orders/:id/aftersale", s.handleAftersale)
	auth.POST("/merchant/orders/:id/assign-rider", s.assignRider)
	auth.POST("/merchant/orders/:id/handoff", s.handoffOrder)
	auth.POST("/merchant/orders/:id/printed", s.ticketPrinted)
	auth.POST("/merchant/orders/:id/check", s.staffCheckOrder)
	auth.POST("/merchant/orders/:id/redeliver", s.redeliverOrder)
	auth.GET("/merchant/orders/:id/close-failed", s.failCloseQuote)
	auth.POST("/merchant/orders/:id/close-failed", s.closeFailedOrder)
	auth.GET("/merchant/orders/:id/fail-record", s.orderFailRecord)
	// changing the details after it was placed (docs/ORDER_EDIT_DESIGN.md §5)
	auth.GET("/merchant/orders/:id/details", s.orderEditWindow)
	auth.POST("/merchant/orders/:id/details", s.editOrderDetails)
	auth.POST("/merchant/orders/:id/details/quote", s.quoteOrderDetails)
	auth.GET("/merchant/orders/:id/changes", s.orderChanges)
	auth.POST("/merchant/orders/:id/change-requests/:rid/accept", s.acceptChangeRequest)
	auth.POST("/merchant/orders/:id/change-requests/:rid/reject", s.rejectChangeRequest)
	// the dispatch desk (docs/DISPATCH_DESIGN.md §14)
	auth.GET("/merchant/branches/:bid/dispatch", s.dispatchBoard)
	auth.GET("/merchant/branches/:bid/dispatch/delivered", s.dispatchDelivered)
	auth.POST("/merchant/branches/:bid/dispatch/assign", s.dispatchAssign)
	auth.PUT("/merchant/branches/:bid/dispatch/rider-queue", s.dispatchRiderQueue)
	auth.PUT("/merchant/branches/:bid/dispatch/settings", s.dispatchSettings)
	auth.POST("/merchant/orders/:id/unassign", s.unassignRider)
	auth.POST("/merchant/orders/:id/undo-handoff", s.undoHandoff)
	auth.POST("/merchant/orders/:id/staff-fail", s.staffFail)
	// a rider back at the store: the orders they carried, the cash they hold (PS2, PS3)
	auth.POST("/merchant/branches/:bid/riders/:rid/back", s.riderBack)
	auth.POST("/merchant/branches/:bid/riders/:rid/hand-in", s.riderHandIn)
	auth.POST("/merchant/branches/:bid/riders/:rid/finish", s.riderFinish)
	// the change given to riders order by order comes back (LQ8–LQ10, PS8)
	auth.POST("/merchant/branches/:bid/riders/:rid/float/return", s.riderFloatReturn)
	auth.POST("/merchant/rider-floats/:id/settle", s.settleFloat)
	// a rider who broke down on the way: told, another sent, the bags taken over (docs/RIDER_SWAP_DESIGN.md §7)
	auth.POST("/merchant/branches/:bid/riders/:rid/trouble", s.staffTrouble)
	auth.POST("/merchant/branches/:bid/riders/:rid/trouble/fixed", s.staffTroubleFixed)
	auth.GET("/merchant/branches/:bid/riders/:rid/swap-options", s.swapOptions)
	auth.POST("/merchant/branches/:bid/riders/:rid/swap", s.arrangeSwap)
	auth.POST("/merchant/swaps/:id/take", s.staffTakeSwap)
	auth.POST("/merchant/swaps/:id/cancel", s.cancelSwap)
	// an outside courier, how busy the store is (PS5–PS7)
	auth.PUT("/merchant/branches/:bid/dispatch/busy", s.dispatchBusy)
	auth.POST("/merchant/orders/:id/courier", s.courierBook)
	auth.PATCH("/merchant/orders/:id/courier", s.courierEdit)
	auth.POST("/merchant/orders/:id/courier/hand", s.courierHand)
	auth.POST("/merchant/orders/:id/courier/done", s.courierDone)
	auth.POST("/merchant/orders/:id/courier/cancel", s.courierCancel)
	auth.POST("/merchant/orders/:id/courier/fail", s.courierFail)

	// dine-in: tables, sessions, bills
	auth.GET("/merchant/branches/:bid/tables", s.listTables)
	auth.POST("/merchant/branches/:bid/tables", s.saveTable)
	auth.PUT("/merchant/branches/:bid/tables/:id", s.saveTable)
	auth.POST("/merchant/branches/:bid/table-devices/:id/revoke", s.revokeTableDevice)
	auth.POST("/merchant/tables/:id/open", s.openTable)
	auth.POST("/merchant/tables/:id/devices", s.pairTableDevice)
	auth.GET("/merchant/table-sessions/:id", s.getBill)
	auth.POST("/merchant/table-sessions/:id/batches", s.staffBatch)
	auth.POST("/merchant/table-sessions/:id/close", s.closeTable)
	s.checkoutRoutes(auth)
	s.reconcileRoutes(auth)
	s.shiftReportRoutes(auth)
	auth.PATCH("/merchant/table-sessions/:id", s.patchSession)
	auth.POST("/merchant/table-sessions/:id/move", s.moveTable)
	auth.POST("/merchant/table-sessions/:id/release", s.releaseTable)
	// a staff member's own 常用备注 (docs/NOTE_MEMORY_DESIGN.md)
	auth.GET("/merchant/note-memory", s.staffNoteMemory)
	auth.DELETE("/merchant/note-memory", s.forgetStaffNote)
	auth.GET("/merchant/branches/:bid/dine-desk", s.dineDesk)
	auth.PUT("/merchant/branches/:bid/dine-desk", s.saveDinePresets)
	auth.POST("/merchant/bill-items/:id/:action", s.billItem)

	// merchant configuration
	auth.GET("/merchant/branches/:bid/menu", s.adminMenu)
	auth.GET("/merchant/branches/:bid/setup", s.storeSetup)
	auth.GET("/merchant/branches/:bid/good-names", s.goodNames)
	auth.POST("/merchant/branches/:bid/categories", s.menuChanged, s.saveCategory)
	auth.PUT("/merchant/branches/:bid/categories/:id", s.menuChanged, s.saveCategory)
	auth.POST("/merchant/branches/:bid/items", s.menuChanged, s.saveItem)
	auth.PUT("/merchant/branches/:bid/items/:id", s.menuChanged, s.saveItem)
	auth.PATCH("/merchant/branches/:bid/items/:id", s.menuChanged, s.patchItem)
	auth.POST("/merchant/branches/:bid/items/bulk", s.menuChanged, s.bulkItems)
	auth.GET("/merchant/branches/:bid/items/deleted", s.deletedItems)
	auth.GET("/merchant/branches/:bid/items/sale-log", s.saleLog)
	// 按工作台上下架 (docs/BULK_OFFSALE_DESIGN.md §13)
	auth.GET("/merchant/branches/:bid/items/station-goods", s.stationGoods)
	auth.POST("/merchant/branches/:bid/items/station-sale", s.menuChanged, s.stationSale)
	auth.PUT("/merchant/branches/:bid/items/:id/local-price", s.menuChanged, s.setLocalPrice)
	auth.PUT("/merchant/branches/:bid/menu-order", s.menuChanged, s.reorderMenu)
	auth.POST("/merchant/branches/:bid/zones", s.saveZone)
	auth.PUT("/merchant/branches/:bid/zones/:id", s.saveZone)
	auth.DELETE("/merchant/branches/:bid/zones/:id", s.deleteZone)
	auth.PUT("/merchant/branches/:bid/zone-order", s.reorderZones)
	auth.PUT("/merchant/branches/:bid/zone-batch", s.saveZones)
	auth.PUT("/merchant/branches/:bid/location", s.saveLocation)
	auth.PUT("/merchant/branches/:bid/zone-mode", s.saveZoneMode)
	auth.PUT("/merchant/branches/:bid/settings", s.menuChanged, s.saveSettings)
	auth.PUT("/merchant/branches/:bid/order-numbering", s.saveOrderNumbering)
	auth.GET("/merchant/branches/:bid/work-shifts", s.getWorkShifts)
	auth.PUT("/merchant/branches/:bid/work-shifts", s.saveWorkShifts)
	auth.GET("/merchant/branches/:bid/mall", s.mallListing)
	auth.PUT("/merchant/branches/:bid/mall", s.saveMallListing)
	auth.POST("/merchant/branches/:bid/images", s.uploadImage)
	auth.POST("/merchant/branches/:bid/uploads", s.merchantBeginUpload)
	auth.POST("/merchant/branches/:bid/uploads/:token/complete", s.merchantCompleteUpload)
	auth.GET("/merchant/branches/:bid/media", s.listMedia)
	auth.POST("/merchant/branches/:bid/media", s.menuChanged, s.uploadMedia)
	auth.PATCH("/merchant/branches/:bid/media/:id", s.menuChanged, s.updateMedia)
	auth.DELETE("/merchant/branches/:bid/media/:id", s.deleteMedia)
	auth.POST("/merchant/branches/:bid/media/:id/poster", s.uploadMediaPoster)
	auth.PUT("/merchant/branches/:bid/media-order", s.reorderMedia)
	auth.GET("/merchant/branches/:bid/themes", s.listStoreThemes)
	auth.PUT("/merchant/branches/:bid/themes/:channel", s.saveThemeDraft)
	auth.POST("/merchant/branches/:bid/themes/:channel/:action", s.themeAction)
	auth.GET("/merchant/branches/:bid/themes/:channel/history", s.themeHistory)
	auth.POST("/merchant/branches/:bid/themes/:channel/history/:hid/restore", s.restoreTheme)
	auth.GET("/merchant/branches/:bid/theme-fit", s.themeFit)
	auth.PUT("/merchant/branches/:bid/theme-volunteer", s.setThemeVolunteer)
	auth.PUT("/merchant/branches/:bid/pictures", s.saveStorePictures)
	auth.GET("/merchant/branches/:bid/stations", s.listStations)
	auth.POST("/merchant/branches/:bid/stations", s.saveStation)
	auth.PUT("/merchant/branches/:bid/stations/:id", s.saveStation)
	auth.POST("/merchant/branches/:bid/station-assignments", s.assignStation)
	auth.GET("/merchant/branches/:bid/menu-imports", s.listMenuImports)
	auth.POST("/merchant/branches/:bid/menu-imports", s.uploadMenuImport)
	auth.GET("/merchant/branches/:bid/menu-imports/template", s.menuImportTemplate)
	auth.GET("/merchant/branches/:bid/menu-imports/:id", s.getMenuImport)
	auth.POST("/merchant/branches/:bid/menu-imports/:id/apply", s.menuChanged, s.applyMenuImport)
	s.imageImportRoutes(auth.Group("/merchant"), false)
	auth.GET("/merchant/branches/:bid/promotions", s.listPromotions)
	auth.POST("/merchant/branches/:bid/promotions", s.menuChanged, s.savePromotion)
	auth.PUT("/merchant/branches/:bid/promotions/:id", s.menuChanged, s.savePromotion)
	auth.POST("/merchant/branches/:bid/promotions/:id/status", s.menuChanged, s.setPromotionStatus)
	auth.GET("/merchant/branches/:bid/coupons/repurchase", s.repurchaseRule)
	auth.PUT("/merchant/branches/:bid/coupons/repurchase", s.saveRepurchaseRule)
	auth.GET("/merchant/branches/:bid/coupons/batches", s.listStoreBatches)
	auth.POST("/merchant/branches/:bid/coupons/batches", s.menuChanged, s.saveStoreBatch)
	auth.PUT("/merchant/branches/:bid/coupons/batches/:id", s.menuChanged, s.saveStoreBatch)
	auth.POST("/merchant/branches/:bid/coupons/batches/:id/status", s.setStoreBatchStatus)
	auth.POST("/merchant/branches/:bid/promotion-trial", s.trialPromotions)
	auth.GET("/merchant/branches/:bid/staff", s.listStaff)
	auth.POST("/merchant/branches/:bid/staff", s.createStaff)
	auth.PATCH("/merchant/branches/:bid/staff/:id", s.patchStaff)
	auth.DELETE("/merchant/branches/:bid/staff/:id", s.deleteStaff)
	auth.POST("/merchant/branches/:bid/staff/:id/password", s.resetStaffPassword)
	auth.GET("/merchant/branches/:bid/attendance", s.attendance)
	auth.POST("/merchant/branches/:bid/attendance", s.addShift)
	auth.PATCH("/merchant/branches/:bid/attendance/:id", s.editShift)
	auth.GET("/merchant/branches/:bid/reports/kitchen", s.kitchenReport)
	auth.GET("/merchant/branches/:bid/reports/kitchen/:id", s.kitchenDetail)
	auth.GET("/merchant/branches/:bid/reports/riders", s.riderReport)
	auth.GET("/merchant/branches/:bid/reports/riders/:id", s.riderDetail)
	auth.GET("/merchant/branches/:bid/trips/:id", s.tripDetail)
	auth.GET("/merchant/branches/:bid/cash-collections", s.listCash)
	auth.POST("/merchant/cash-collections/:id/reconcile", s.reconcile)
	auth.POST("/merchant/cash-collections/:id/settle-short", s.settleShort)
	auth.POST("/merchant/cash-collections/:id/change-fix", s.changeFix)
	auth.POST("/merchant/cash-collections/:id/change-fix/preview", s.changeFixPreview)
	auth.GET("/merchant/cash-collections/:id/change-fixes", s.changeFixes)
	auth.POST("/merchant/cash-collections/:id/change-dispute/done", s.changeDisputeDone)
	auth.GET("/merchant/orders/:id/change-to", s.staffChange)
	auth.POST("/merchant/orders/:id/change-to", s.staffChangeTo)

	// kitchen and packing
	auth.GET("/kitchen/branches/:bid/board", s.kitchenBoard)
	auth.GET("/merchant/branches/:bid/progress", s.progress)
	auth.GET("/merchant/branches/:bid/progress/done", s.progressDone)
	auth.POST("/merchant/order-items/:id/rush", s.rushDish)
	auth.POST("/kitchen/items/:id/:action", s.itemAction)
	auth.POST("/kitchen/orders/:id/pack", s.packOrder)
	// a ticket's 做好 on the kitchen screen (docs/KITCHEN_SCREEN_DESIGN.md KS11)
	auth.POST("/kitchen/orders/:id/ready-lines", s.readyLines)
	s.voidRoutes(auth)

	// clocking on and off, for everyone who works in a store
	auth.GET("/work/shift", s.shiftState)
	auth.POST("/work/shift", s.setShift)
	auth.GET("/work/attendance", s.myAttendance)

	// rider
	auth.GET("/rider/tasks", s.riderTasks)
	auth.GET("/rider/events", s.riderEvents)
	auth.POST("/rider/tasks/:id/:action", s.riderAction)
	// the ticket checked before a delivery leaves (docs/HANDOFF_CHECK_DESIGN.md §5.2)
	auth.POST("/rider/check", s.riderCheck)
	auth.POST("/rider/trouble", s.riderTrouble)
	auth.POST("/rider/trouble/fixed", s.riderTroubleFixed)
	auth.POST("/rider/swaps/:id/take", s.riderTakeSwap)
	auth.POST("/rider/swaps/:id/missed", s.riderMissedSwap)
	auth.GET("/rider/tasks/:id/proof", s.riderProofPhoto)
	auth.POST("/rider/uploads", s.riderBeginUpload)
	auth.GET("/rider/tasks/:id/address-photo", s.riderAddressPhoto)
	auth.POST("/rider/seen", s.riderSeen)
	auth.GET("/rider/duty", s.riderDuty)
	auth.POST("/rider/duty", s.setRiderDuty)
	auth.POST("/rider/locations", s.riderLocations)
	auth.POST("/rider/devices", s.registerDevice)
	auth.DELETE("/rider/devices/:id", s.removeDevice)

	// platform admin
	admin := auth.Group("/admin", requireAdmin)
	s.adminRoutes(admin)
	s.helperAdminRoutes(admin)
	s.themeAdminRoutes(admin)
	s.adminOrderRoutes(admin)
	s.licenceAdminRoutes(admin)
	s.meAdminRoutes(admin)
	s.mallAdminRoutes(admin)
	s.couponAdminRoutes(admin)
	s.levelAdminRoutes(admin)
	s.siteRoutes(r, api, auth, admin)
	s.platformRoutes(auth, admin)
	s.riderChatDeskRoutes(auth, admin)
	s.billRoutes(auth, admin)
	s.platformFeeRoutes(auth, admin)
	s.tgRoutes(api, auth, admin)
	s.translationRoutes(auth, admin)
	s.optionTemplateRoutes(auth, admin)
	s.serviceRoutes(api, auth)
	s.classRoutes(api, auth)
	s.serviceDeskRoutes(api, auth)
	s.parcelRoutes(api, auth)
	s.parcelMarketRoutes(api, auth)
	s.parcelAdminRoutes(admin)
	s.parcelAftersaleRoutes(api, auth, admin)
	s.twoStepRoutes(api, auth, admin)
	s.viewLogRoutes(admin)
	s.parcelToolRoutes(auth)
	s.permRoutes(auth)
	s.featureRoutes(auth)
	s.hqRoutes(auth)
	s.trainingRoutes(auth)
	s.trainingPlatformRoutes(auth, admin)
	s.queueRoutes(api, auth)
	s.uiTextRoutes(api, admin)
	s.chatAdminRoutes(auth, admin)
	s.typingRoutes(api, auth, admin)
	s.presenceRoutes(api, auth, admin)
	s.chatOwnRoutes(api, auth, admin)
	s.cardAdminRoutes(auth, admin)
	s.stickerRoutes(api, auth, admin)
	s.postRoutes(api, auth, admin)
	s.groupRoutes(api, auth, admin)
	s.groupRunRoutes(auth)
	s.ownGroupRoutes(api, admin)
	s.contactRoutes(api)
	s.telegramRoutes(r, api, auth, admin)
	s.meetupRoutes(api, admin)
	s.ypRoutes(api, auth, admin)
	s.homesRoutes(api, admin)
	s.homesStoreRoutes(api, auth, admin)
	s.fxRoutes(api, admin)
	s.storeMeetupRoutes(auth)
	s.hireRoutes(api, auth, admin)
	s.hirePersonRoutes(api, admin)
	s.plazaRoutes(api, admin)
	s.followRoutes(api, auth, admin)
	s.heatRoutes(api, admin)
	s.recoRoutes(api, admin)
	s.videoRoutes(api, auth, admin)
	s.chatVideoRoutes(api, auth, admin)
	s.levelRoutes(api)
	s.customerCardRoutes(auth, admin)
	s.newsRoutes(api, auth)
	s.opsPublicRoutes(api)
	s.marketRoutes(api, auth, admin)
	s.assistantRoutes(auth, admin)
	s.assistMemoryRoutes(api, auth, admin)
	s.memberRoutes(auth)
	s.pasteRoutes(api, auth, admin)
	s.brandRoutes(auth)
	s.deliveryStatsRoutes(auth)
	s.walletRoutes(api, auth, admin)
	s.storedRoutes(api, auth, admin)
	s.servicePackRoutes(api, auth)
	s.newStoreRoutes(auth, admin)
	s.ratingRoutes(admin)
	s.checklistRoutes(auth)
	auth.GET("/merchant/branches/:bid/badges", s.withBranch(pAny, s.storeBadges))
	s.stockRoutes(auth)
	s.statsRoutes(auth)
	s.stockToolRoutes(auth, admin)
	s.checklistRecordRoutes(auth, admin)
	s.requestRoutes(auth)
	s.disciplineRoutes(auth)
	s.rotaRoutes(auth)
	s.openKeyRoutes(auth)
	s.platformBindingRoutes(auth)
	s.webhookRoutes(auth)
	s.openOwnRoutes(auth)
	s.seoRoutes(r)
	// the open API: merchants' programs, with a key (docs/OPEN_API_DESIGN.md)
	s.openRoutes(r)
	// and the delivery platforms' pushed orders, with a partner's token (§7)
	s.pushRoutes(r)
	// and the platform's own scripts, with an ops key (docs/OPS_API_DESIGN.md)
	s.opsRoutes(r)

	s.static(r)
	return r
}

// static serves the built Vue app with history-mode fallback when STATIC_DIR
// is set (single-binary demos). In production Nginx serves the files.
func (s *Server) static(r *gin.Engine) {
	dir := s.Cfg.StaticDir
	r.NoRoute(func(c *gin.Context) {
		if s.indexNowKeyFile(c) {
			return
		}
		if dir == "" || strings.HasPrefix(c.Request.URL.Path, "/api/") || strings.HasPrefix(c.Request.URL.Path, "/open/") ||
			strings.HasPrefix(c.Request.URL.Path, "/platform/") {
			fail(c, app.ErrNotFound)
			return
		}
		path := filepath.Clean("/" + c.Request.URL.Path)
		clean := filepath.Join(dir, path)
		if st, err := os.Stat(clean); err == nil && !st.IsDir() {
			if path == "/assets/core.js" {
				// but for the one that keeps its name from build to build
				// (web/scripts/core.mjs): asked about each time, by its size
				// and time together, as Nginx does (a build can carry an
				// older time than the one before it)
				c.Header("Cache-Control", "no-cache")
				c.Header("ETag", fmt.Sprintf(`"%x-%x"`, st.ModTime().Unix(), st.Size()))
			} else if strings.HasPrefix(path, "/assets/") {
				// built files carry a hash in their name and never change
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				c.Header("Cache-Control", "no-cache")
			}
			c.File(clean)
			return
		}
		// A built file that is gone (an older build's name) must answer 404,
		// not the page: the browser would otherwise try to run HTML as a
		// script, and the page could not tell that it needs a reload.
		if strings.HasPrefix(path, "/assets/") {
			c.Status(http.StatusNotFound)
			return
		}
		// a public page gets its head and status (docs/SEO_DESIGN.md §6)
		if app.IsPublicPage(path) && s.servePage(c, c.Request.URL.RequestURI()) {
			return
		}
		pageHeaders(c)
		if s.App != nil && s.App.SiteNoIndex() {
			c.Header("X-Robots-Tag", "noindex")
		}
		privateHeaders(c)
		c.File(filepath.Join(dir, "index.html"))
	})
}
