package httpapi

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The model service and its usage (docs/AI_USAGE_DESIGN.md): trying the
// service set up on the keys page, the models it offers, and the token usage
// page with every call.

func (s *Server) aiUsageRoutes(admin *gin.RouterGroup) {
	admin.POST("/ai/test", s.adminAITest)
	admin.GET("/ai/models", s.adminAIModels)
	admin.GET("/ai-usage", s.adminAIUsage)
	admin.GET("/ai-usage/calls", s.adminAICalls)
	admin.GET("/ai-usage/calls/:id", s.adminAICall)
	admin.GET("/ai-usage/export", s.adminAIExport)

	// the relay pool (docs/AI_RELAY_POOL_DESIGN.md §11.5)
	admin.GET("/ai/relays", s.adminAIPool)
	admin.GET("/ai/relays/alerts", s.adminAIPoolAlerts)
	admin.POST("/ai/relays", s.adminAIRelayCreate)
	admin.PUT("/ai/relays/:id", s.adminAIRelayUpdate)
	admin.DELETE("/ai/relays/:id", s.adminAIRelayDelete)
	admin.POST("/ai/relays/:id/keys", s.adminAIRelayKeys)
	admin.POST("/ai/relays/:id/test", s.adminAIRelayTest)
	admin.PUT("/ai/relay-keys/:id", s.adminAIKeyUpdate)
	admin.DELETE("/ai/relay-keys/:id", s.adminAIKeyDelete)
	admin.POST("/ai/relay-keys/:id/enable", s.adminAIKeyEnable)
	admin.GET("/ai/relay-keys/:id/minutes", s.adminAIKeyMinutes)
	admin.GET("/ai/relay-events", s.adminAIRelayEvents)
	admin.GET("/ai/route", s.adminAIRoute)
	admin.PUT("/ai/route", s.adminAIRouteSave)
}

func aiUsageFilter(c *gin.Context) app.AIUsageFilter {
	return app.AIUsageFilter{From: queryTime(c, "from"), To: queryTime(c, "to"), Merchant: c.Query("merchant"),
		BranchID: queryInt(c, "branch_id"), Feature: c.Query("feature"), Model: c.Query("model"), Status: c.Query("status"),
		Source: c.Query("source"), RefKind: c.Query("ref_kind"), RefID: queryInt(c, "ref_id"), Page: int(queryInt(c, "page")),
		RelayID: queryInt(c, "relay_id"), KeyID: queryInt(c, "key_id"), Group: c.Query("call_group"), TZ: c.Query("tz")}
}

func (s *Server) adminAITest(c *gin.Context) {
	var body struct {
		Model string `json:"model"`
	}
	if !bind(c, &body) {
		return
	}
	res, err := s.App.TryModelService(c, adminActor(c), body.Model)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, res)
}

// adminAIModels lists the pool's models: models are the names (as before
// the pool), items say how many lines serve each and which uses ask for it.
func (s *Server) adminAIModels(c *gin.Context) {
	list, err := s.App.RelayModels(c)
	if err != nil {
		fail(c, err)
		return
	}
	out := gin.H{"models": list}
	if u, err := s.App.AIModelUnion(c); err == nil {
		out["items"], out["open"] = u.Items, u.Open
	}
	c.JSON(200, out)
}

func (s *Server) adminAIUsage(c *gin.Context) {
	u, err := s.App.AIUsage(c, aiUsageFilter(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, u)
}

func (s *Server) adminAICalls(c *gin.Context) {
	l, err := s.App.AICalls(c, aiUsageFilter(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, l)
}

func (s *Server) adminAICall(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	d, err := s.App.AICallDetail(c, id, reqLang(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, d)
}

func (s *Server) adminAIExport(c *gin.Context) {
	b, err := s.App.AICallsCSV(c, aiUsageFilter(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="token-usage-`+time.Now().Format("20060102-1504")+`.csv"`)
	c.Data(200, "text/csv; charset=utf-8", b)
}

func (s *Server) adminAIPool(c *gin.Context) {
	v, err := s.App.AIPool(c, c.Query("tz"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIPoolAlerts(c *gin.Context) {
	n, err := s.App.AIPoolProblems(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"problems": n})
}

func (s *Server) adminAIRelayCreate(c *gin.Context) {
	var body app.AIRelayInput
	if !bind(c, &body) {
		return
	}
	v, err := s.App.AdminCreateRelay(c, adminActor(c), body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIRelayUpdate(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var body app.AIRelayInput
	if !bind(c, &body) {
		return
	}
	v, err := s.App.AdminUpdateRelay(c, adminActor(c), id, body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIRelayDelete(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.AdminDeleteRelay(c, adminActor(c), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIRelayKeys(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var body struct {
		Keys []app.AIRelayKeyInput `json:"keys"`
	}
	if !bind(c, &body) {
		return
	}
	v, err := s.App.AdminAddRelayKeys(c, adminActor(c), id, body.Keys)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIRelayTest(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var body struct {
		Model string `json:"model"`
	}
	if !bind(c, &body) {
		return
	}
	v, err := s.App.AdminTestRelay(c, adminActor(c), id, body.Model)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIKeyUpdate(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var body app.AIRelayKeyInput
	if !bind(c, &body) {
		return
	}
	v, err := s.App.AdminUpdateRelayKey(c, adminActor(c), id, body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIKeyDelete(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.AdminDeleteRelayKey(c, adminActor(c), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIKeyEnable(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.AdminEnableRelayKey(c, adminActor(c), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIKeyMinutes(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.AIKeyDetail(c, id, c.Query("tz"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIRelayEvents(c *gin.Context) {
	v, err := s.App.AIRelayEvents(c, app.AIRelayEventFilter{RelayID: queryInt(c, "relay_id"), KeyID: queryInt(c, "key_id"),
		Kind: c.Query("kind"), Page: int(queryInt(c, "page"))})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIRoute(c *gin.Context) {
	v, err := s.App.AIRoute(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}

func (s *Server) adminAIRouteSave(c *gin.Context) {
	var body app.AIRouteInput
	if !bind(c, &body) {
		return
	}
	v, err := s.App.AdminSaveRoute(c, adminActor(c), body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, v)
}
