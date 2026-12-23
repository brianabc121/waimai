package httpapi

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's 开放平台 (docs/OPEN_API_DESIGN.md §9.1, §9.2): 调用监控 —
// overview, callers, routes, the request log — and 额度规则; and the owner's
// own on 设置 → 开放接口 (§9.6): what their keys used and called.

func (s *Server) openAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/open-api/overview", s.adminOpenOverview)
	admin.GET("/open-api/callers", s.adminOpenCallers)
	admin.GET("/open-api/callers/:kid", s.adminOpenCaller)
	admin.POST("/open-api/callers/:kid/:action", s.adminOpenKeyAction) // pause, resume, revoke
	admin.GET("/open-api/routes", s.adminOpenRoutes)
	admin.GET("/open-api/requests", s.adminOpenRequests)
	admin.GET("/open-api/webhooks", s.adminWebhooks)
	admin.GET("/open-api/webhooks/:wid/deliveries", s.adminWebhookDeliveries)
	admin.GET("/open-api/webhooks/:wid/deliveries/:did", s.adminWebhookDelivery)
	admin.POST("/open-api/webhooks/:wid/deliveries/:did/resend", s.adminWebhookResend)
	admin.GET("/open-api/alerts", s.adminOpenAlerts)
	admin.GET("/open-api/alerts/unread", s.adminOpenAlertsUnread)
	admin.POST("/open-api/alerts/:aid/read", s.adminReadOpenAlert)
	admin.GET("/open-limits", s.adminOpenLimits)
	admin.PUT("/open-limits", s.adminSaveOpenLimit)
	admin.DELETE("/open-limits", s.adminRemoveOpenLimit)
}

func (s *Server) openOwnRoutes(auth *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/open-usage", s.openUsage)
	auth.GET("/merchant/branches/:bid/open-requests", s.openOwnRequests)
}

func (s *Server) adminOpenOverview(c *gin.Context) {
	v, err := s.App.OpenOverviewOf(c, c.DefaultQuery("range", "24h"))
	reply(c, v, err)
}

func (s *Server) adminOpenCallers(c *gin.Context) {
	l, err := s.App.OpenCallers(c, app.OpenCallerFilter{Range: c.DefaultQuery("range", "24h"), MerchantID: queryInt(c, "merchant_id"),
		Q: c.Query("q"), State: c.Query("state"), Page: queryPage(c)})
	reply(c, l, err)
}

// openUse is how much of its limits a key used: the 15 minutes and its
// merchant's day as this process counts them (every process's writes and
// its own since), and the limits that apply to it.
type openUse struct {
	Quarter     int            `json:"quarter_used"`
	QuarterEnds time.Time      `json:"quarter_ends"`
	MerchantDay int            `json:"merchant_day_used"`
	Limits      app.OpenLimits `json:"limits"`
	Instances   int            `json:"instances"`
}

func (s *Server) openUseOf(c *gin.Context, k *app.OpenKey) openUse {
	q, d := s.OpenStats.Used(k.ID, k.MerchantID)
	lim := s.limitTable(c).For(k.ID, k.MerchantID)
	if k.Mode == "test" {
		lim = lim.Halved()
	}
	return openUse{Quarter: q, QuarterEnds: s.OpenStats.QuarterEnds(), MerchantDay: d, Limits: lim, Instances: s.OpenStats.Instances()}
}

func (s *Server) adminOpenCaller(c *gin.Context) {
	kid, ok := idParam(c, "kid")
	if !ok {
		return
	}
	v, err := s.App.OpenCallerOf(c, kid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"caller": v, "use": s.openUseOf(c, v.Key)})
}

func (s *Server) adminOpenKeyAction(c *gin.Context) {
	kid, ok := idParam(c, "kid")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !bind(c, &in) {
		return
	}
	k, err := s.App.AdminOpenKeyAction(c, adminActor(c), kid, c.Param("action"), in.Reason)
	s.ForgetOpenKey(kid)
	reply(c, gin.H{"key": k}, err)
}

// adminOpenAlerts is the alerts (§9.5): those open, those closed in a week.
func (s *Server) adminOpenAlerts(c *gin.Context) {
	v, err := s.App.AdminOpenAlerts(c)
	reply(c, v, err)
}

// adminOpenAlertsUnread is the red dot on 调用监控.
func (s *Server) adminOpenAlertsUnread(c *gin.Context) {
	n, err := s.App.OpenAlertsUnread(c)
	reply(c, gin.H{"unread": n}, err)
}

// adminReadOpenAlert is 知道了.
func (s *Server) adminReadOpenAlert(c *gin.Context) {
	aid, ok := idParam(c, "aid")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReadOpenAlert(c, adminActor(c), aid))
}

func (s *Server) adminOpenRoutes(c *gin.Context) {
	l, err := s.App.OpenRoutes(c, c.DefaultQuery("range", "24h"))
	reply(c, gin.H{"routes": l}, err)
}

// openSince is ?range= of the request log: 1h, 24h, 7d (the default) or
// 30d, which is as long as failed calls are kept.
func openSince(c *gin.Context) (time.Time, bool) {
	d := map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}
	r, ok := d[c.DefaultQuery("range", "7d")]
	if !ok {
		fail(c, app.OpenFieldError("range", "1h, 24h, 7d or 30d"))
		return time.Time{}, false
	}
	return time.Now().Add(-r), true
}

func openRequestFilter(c *gin.Context) (app.OpenRequestFilter, bool) {
	since, ok := openSince(c)
	return app.OpenRequestFilter{KeyID: queryInt(c, "key_id"), MerchantID: queryInt(c, "merchant_id"),
		BranchID: queryInt(c, "branch_id"), RequestID: c.Query("request_id"), Route: c.Query("route"), Method: c.Query("method"), Code: c.Query("code"),
		Status: int(queryInt(c, "status")), Since: since, Page: queryPage(c)}, ok
}

func (s *Server) adminOpenRequests(c *gin.Context) {
	f, ok := openRequestFilter(c)
	if !ok {
		return
	}
	l, err := s.App.OpenRequests(c, f)
	reply(c, l, err)
}

// adminOpenLimits is the rules page: the layers, the design's numbers, the
// defaults in force and every rule.
func (s *Server) adminOpenLimits(c *gin.Context) {
	rules, err := s.App.OpenLimitRules(c)
	if err != nil {
		fail(c, err)
		return
	}
	t, err := s.App.OpenLimitTable(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"layers": app.OpenLimitLayers, "design": app.DefaultOpenLimits, "defaults": t.Defaults, "rules": rules,
		"partner_layers": app.PartnerLimitLayers, "partner_design": app.DefaultPartnerLimits, "partner_defaults": t.PartnerDefaults,
		"sandbox": s.App.OpenSandbox})
}

func (s *Server) adminSaveOpenLimit(c *gin.Context) {
	// A number the page could not read ("5,000") is sent as null: no rate is
	// not 0, which is "no limit" on two of the layers (review 21f1e0c F13-1).
	var in struct {
		app.OpenLimitRule
		Rate *int `json:"rate"`
	}
	if !bind(c, &in) {
		return
	}
	if in.Rate == nil {
		fail(c, app.ErrValidation("rate must be a number"))
		return
	}
	in.OpenLimitRule.Rate = *in.Rate
	if err := s.App.SaveOpenLimitRule(c, adminActor(c), in.OpenLimitRule, false); err != nil {
		fail(c, err)
		return
	}
	_ = s.ReloadOpenLimits(c)
	s.adminOpenLimits(c)
}

func (s *Server) adminRemoveOpenLimit(c *gin.Context) {
	r := app.OpenLimitRule{Scope: c.Query("scope"), ScopeID: queryInt(c, "scope_id"), Layer: c.Query("layer")}
	if err := s.App.SaveOpenLimitRule(c, adminActor(c), r, true); err != nil {
		fail(c, err)
		return
	}
	_ = s.ReloadOpenLimits(c)
	s.adminOpenLimits(c)
}

// ---- the owner's own ----

// openUsage is what the owner's keys did today and how much of each limit
// they used (§9.6 今天的额度).
func (s *Server) openUsage(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	mid, rows, err := s.App.OpenUsageOf(c, currentUser(c), bid)
	if err != nil {
		fail(c, err)
		return
	}
	keys, err := s.App.OpenKeys(c, currentUser(c), bid)
	if err != nil {
		fail(c, err)
		return
	}
	use := map[int64]openUse{}
	for _, k := range keys {
		use[k.ID] = s.openUseOf(c, k)
	}
	_, day := s.OpenStats.Used(0, mid)
	merchant := s.limitTable(c).For(0, mid)
	c.JSON(200, gin.H{"keys": rows, "use": use, "merchant_day_used": day, "merchant_limits": merchant})
}

func (s *Server) openOwnRequests(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	f, ok := openRequestFilter(c)
	if !ok {
		return
	}
	f.MerchantID = 0
	l, err := s.App.OpenRequestsOf(c, currentUser(c), bid, f)
	reply(c, l, err)
}
