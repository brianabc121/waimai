package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The models of the message assistant and the debug page
// (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5): which model does each step,
// the prices of the models, and comparing sets of models on the same
// conversations. Platform administrators only.

func (s *Server) assistModelRoutes(admin *gin.RouterGroup) {
	admin.GET("/assistant/models", s.adminAssistModels)
	admin.PUT("/assistant/models", s.adminSaveAssistModels)
	admin.GET("/assistant/models/history", s.adminAssistModelHistory)
	admin.POST("/assistant/models/revert/:ver", s.adminRevertAssistModels)
	admin.POST("/assistant/models/read-service", s.adminReadServiceInfo)
	admin.PUT("/ai/model-prices", s.adminSaveModelPrices)

	admin.POST("/assistant/debug/one", s.adminDebugOne)
	admin.POST("/assistant/debug/batch", s.adminDebugBatch)
	admin.GET("/assistant/debug/runs", s.adminDebugRuns)
	admin.GET("/assistant/debug/runs/:id", s.adminDebugRun)
	admin.PUT("/assistant/debug/results/:id/rating", s.adminRateDebugResult)
	admin.PUT("/assistant/debug/items/:id/pick", s.adminPickDebugItem)
	admin.GET("/assistant/debug/threads", s.adminDebugThreads)
	admin.GET("/assistant/debug/cases/:id", s.looks(app.ViewAssistCase), s.adminDebugCase)
	admin.GET("/assistant/eval-cases", s.adminEvalCases)
	admin.POST("/assistant/eval-cases", s.adminAddEvalCase)
	admin.DELETE("/assistant/eval-cases/:id", s.adminArchiveEvalCase)
}

func (s *Server) adminAssistModels(c *gin.Context) {
	v, err := s.App.AdminAssistModels(c)
	reply(c, v, err)
}

func (s *Server) adminSaveAssistModels(c *gin.Context) {
	var in struct {
		Models app.AssistModels `json:"models"`
		Note   string           `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminSaveAssistModels(c, adminActor(c), in.Models, in.Note)
	reply(c, v, err)
}

func (s *Server) adminAssistModelHistory(c *gin.Context) {
	v, err := s.App.AdminAssistModelHistory(c)
	reply(c, gin.H{"versions": v}, err)
}

func (s *Server) adminRevertAssistModels(c *gin.Context) {
	if ver, ok := idParam(c, "ver"); ok {
		v, err := s.App.AdminRevertAssistModels(c, adminActor(c), ver)
		reply(c, v, err)
	}
}

func (s *Server) adminReadServiceInfo(c *gin.Context) {
	v, err := s.App.AdminReadServiceInfo(c)
	reply(c, v, err)
}

func (s *Server) adminSaveModelPrices(c *gin.Context) {
	var in struct {
		Prices map[string]app.AIModelPrice `json:"prices"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminSaveModelPrices(c, adminActor(c), in.Prices)
	reply(c, gin.H{"prices": v}, err)
}

func (s *Server) adminDebugOne(c *gin.Context) {
	var in app.AssistDebugIn
	if !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	v, err := s.App.AdminDebugOne(c, adminActor(c), in)
	reply(c, v, err)
}

func (s *Server) adminDebugBatch(c *gin.Context) {
	var in app.AssistDebugBatchIn
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminDebugBatch(c, adminActor(c), in)
	reply(c, v, err)
}

func (s *Server) adminDebugRuns(c *gin.Context) {
	list, total, err := s.App.AdminDebugRuns(c, queryPage(c))
	reply(c, gin.H{"runs": list, "total": total}, err)
}

func (s *Server) adminDebugRun(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		filter := ""
		if c.Query("differs") == "1" {
			filter = "differs"
		} else if c.Query("blind") == "1" {
			filter = "blind"
		}
		v, err := s.App.AdminDebugRun(c, id, filter, int(queryInt(c, "page")))
		reply(c, v, err)
	}
}

func (s *Server) adminRateDebugResult(c *gin.Context) {
	var in struct {
		Rating string `json:"rating"`
		Note   string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminRateDebugResult(c, adminActor(c), id, in.Rating, in.Note))
	}
}

func (s *Server) adminPickDebugItem(c *gin.Context) {
	var in struct {
		Pick int `json:"pick"`
	}
	if !bind(c, &in) {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminPickDebugItem(c, adminActor(c), id, in.Pick))
	}
}

func (s *Server) adminDebugThreads(c *gin.Context) {
	v, err := s.App.AdminDebugThreads(c, c.Query("kind"), queryInt(c, "branch_id"))
	reply(c, gin.H{"threads": v}, err)
}

func (s *Server) adminDebugCase(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		v, err := s.App.AdminDebugCase(c, id)
		reply(c, gin.H{"messages": v}, err)
	}
}

func (s *Server) adminEvalCases(c *gin.Context) {
	v, err := s.App.AdminEvalCases(c, c.Query("kind"))
	reply(c, gin.H{"cases": v}, err)
}

func (s *Server) adminAddEvalCase(c *gin.Context) {
	var in app.AssistEvalIn
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminAddEvalCase(c, adminActor(c), in)
	reply(c, v, err)
}

func (s *Server) adminArchiveEvalCase(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminArchiveEvalCase(c, id))
	}
}
