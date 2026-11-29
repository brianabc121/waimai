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
}

func aiUsageFilter(c *gin.Context) app.AIUsageFilter {
	return app.AIUsageFilter{From: queryTime(c, "from"), To: queryTime(c, "to"), Merchant: c.Query("merchant"),
		BranchID: queryInt(c, "branch_id"), Feature: c.Query("feature"), Model: c.Query("model"), Status: c.Query("status"),
		Source: c.Query("source"), RefKind: c.Query("ref_kind"), RefID: queryInt(c, "ref_id"), Page: int(queryInt(c, "page")),
		TZ: c.Query("tz")}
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

func (s *Server) adminAIModels(c *gin.Context) {
	list, err := s.App.RelayModels(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"models": list})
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
	d, err := s.App.AICallDetail(c, id)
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
