package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Training manuals, the fifth batch (docs/TRAINING_DESIGN.md §14, §15): the
// writing help and the templates in the store's back office, and the
// platform's page of templates, space and the writing help's switch.

func (s *Server) trainingPlatformRoutes(auth, admin *gin.RouterGroup) {
	h := trainingHandlers{s}
	b := "/merchant/branches/:bid/training"
	auth.POST(b+"/manuals/:id/ai/steps", h.aiSteps)
	auth.POST(b+"/manuals/:id/ai/quiz", h.aiQuiz)
	auth.GET(b+"/templates", h.templates)
	auth.POST(b+"/templates/:tid/use", h.useTemplate)

	admin.GET("/training/templates", s.adminTrainingTemplates)
	admin.POST("/training/templates", s.adminSaveTrainingTemplate)
	admin.GET("/training/templates/:id", s.adminTrainingTemplate)
	admin.PUT("/training/templates/:id", s.adminSaveTrainingTemplate)
	admin.DELETE("/training/templates/:id", s.adminDeleteTrainingTemplate)
	admin.GET("/training/space", s.adminTrainingSpace)
	admin.PUT("/training/quota/:mid", s.adminSetTrainingQuota)
	admin.GET("/training/settings", s.adminTrainingSettings)
	admin.PUT("/training/settings", s.adminSaveTrainingSettings)
	admin.GET("/training/merchants/:mid", s.adminMerchantTraining)
}

func (h trainingHandlers) aiSteps(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		var in app.TrainingAIIn
		if bind(c, &in) {
			steps, err := h.s.App.TrainingAISteps(c, currentUser(c), bid, id, in)
			reply(c, gin.H{"steps": steps}, err)
		}
	}
}

func (h trainingHandlers) aiQuiz(c *gin.Context) {
	if bid, id, ok := h.manualScope(c, true); ok {
		qs, err := h.s.App.TrainingAIQuiz(c, currentUser(c), bid, id)
		reply(c, gin.H{"questions": qs}, err)
	}
}

func (h trainingHandlers) templates(c *gin.Context) {
	if bid, ok := h.scope(c, true); ok {
		list, err := h.s.App.TrainingTemplates(c, currentUser(c), bid)
		reply(c, gin.H{"templates": list}, err)
	}
}

func (h trainingHandlers) useTemplate(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	tid, ok := idParam(c, "tid")
	var in app.UseTrainingTemplateIn
	if ok && (c.Request.ContentLength == 0 || bind(c, &in)) {
		m, err := h.s.App.UseTrainingTemplate(c, currentUser(c), bid, tid, in)
		reply(c, m, err)
	}
}

func (s *Server) adminTrainingTemplates(c *gin.Context) {
	list, err := s.App.AdminTrainingTemplates(c)
	reply(c, gin.H{"templates": list}, err)
}

func (s *Server) adminTrainingTemplate(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		t, err := s.App.AdminTrainingTemplate(c, id)
		reply(c, t, err)
	}
}

func (s *Server) adminSaveTrainingTemplate(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.TrainingTemplateIn
	if bind(c, &in) {
		t, err := s.App.AdminSaveTrainingTemplate(c, adminActor(c), id, in)
		reply(c, t, err)
	}
}

func (s *Server) adminDeleteTrainingTemplate(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminDeleteTrainingTemplate(c, adminActor(c), id))
	}
}

func (s *Server) adminTrainingSpace(c *gin.Context) {
	out, err := s.App.AdminTrainingSpace(c)
	reply(c, out, err)
}

func (s *Server) adminSetTrainingQuota(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	var in app.TrainingQuotaIn
	if ok && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.AdminSetTrainingQuota(c, adminActor(c), mid, in))
	}
}

func (s *Server) adminTrainingSettings(c *gin.Context) {
	out, err := s.App.AdminTrainingPlatform(c)
	reply(c, out, err)
}

func (s *Server) adminSaveTrainingSettings(c *gin.Context) {
	var in app.TrainingPlatform
	if bind(c, &in) {
		out, err := s.App.AdminSaveTrainingPlatform(c, adminActor(c), in)
		reply(c, out, err)
	}
}

func (s *Server) adminMerchantTraining(c *gin.Context) {
	if mid, ok := idParam(c, "mid"); ok {
		out, err := s.App.AdminMerchantTraining(c, mid)
		reply(c, out, err)
	}
}
