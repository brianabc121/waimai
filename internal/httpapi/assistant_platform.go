package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's side of the message assistant's learning
// (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.5, §10; docs/MESSAGE_ASSISTANT_COST_DESIGN.md
// §5.3): the "learning" tab, the hard cases, the evaluation of the fixed
// prompt and the learning rules, and a new set of models tried on a few
// stores first. Platform administrators only.

func (s *Server) assistPlatformRoutes(admin *gin.RouterGroup) {
	admin.GET("/assistant/learning", s.adminAssistLearning)
	admin.GET("/assistant/learning/stores/:bid", s.adminAssistLearnStore)
	admin.GET("/assistant/hard-cases", s.adminHardCases)
	admin.POST("/assistant/hard-cases/collect", s.adminCollectHardCases)
	admin.POST("/assistant/hard-cases/:id/eval", s.adminHardCaseToEval)
	admin.DELETE("/assistant/hard-cases/:id", s.adminDeleteHardCase)
	admin.POST("/assistant/eval", s.adminAssistEval)

	admin.GET("/assistant/models/trial", s.adminModelTrial)
	admin.POST("/assistant/models/trial", s.adminStartModelTrial)
	admin.POST("/assistant/models/trial/:id/adopt", s.adminEndModelTrial(true))
	admin.POST("/assistant/models/trial/:id/stop", s.adminEndModelTrial(false))
	admin.POST("/assistant/models/compared", s.adminAssistCompared)
}

func (s *Server) adminAssistLearning(c *gin.Context) {
	v, err := s.App.AdminAssistLearning(c, queryInt(c, "branch_id"), queryPage(c))
	reply(c, v, err)
}

func (s *Server) adminAssistLearnStore(c *gin.Context) {
	if bid, ok := idParam(c, "bid"); ok {
		v, err := s.App.AdminAssistLearnStore(c, bid)
		reply(c, v, err)
	}
}

func (s *Server) adminHardCases(c *gin.Context) {
	list, total, err := s.App.AdminHardCases(c, c.Query("filter"), queryPage(c))
	reply(c, gin.H{"cases": list, "total": total}, err)
}

func (s *Server) adminCollectHardCases(c *gin.Context) {
	n, err := s.App.AdminCollectHardCases(c, adminActor(c))
	reply(c, gin.H{"added": n}, err)
}

func (s *Server) adminHardCaseToEval(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		v, err := s.App.AdminHardCaseToEval(c, adminActor(c), id)
		reply(c, v, err)
	}
}

func (s *Server) adminDeleteHardCase(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminDeleteHardCase(c, adminActor(c), id))
	}
}

func (s *Server) adminAssistEval(c *gin.Context) {
	var in app.AssistEvalRunIn
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminAssistEval(c, adminActor(c), in)
	reply(c, v, err)
}

func (s *Server) adminModelTrial(c *gin.Context) {
	v, err := s.App.AdminModelTrial(c)
	reply(c, gin.H{"trial": v}, err)
}

func (s *Server) adminStartModelTrial(c *gin.Context) {
	var in app.AssistTrialIn
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminStartModelTrial(c, adminActor(c), in)
	reply(c, gin.H{"trial": v}, err)
}

func (s *Server) adminEndModelTrial(adopt bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if id, ok := idParam(c, "id"); ok {
			v, err := s.App.AdminEndModelTrial(c, adminActor(c), id, adopt)
			reply(c, gin.H{"trial": v}, err)
		}
	}
}

func (s *Server) adminAssistCompared(c *gin.Context) {
	var in struct {
		Models app.AssistModels `json:"models"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminAssistCompared(c, in.Models)
	reply(c, v, err)
}
