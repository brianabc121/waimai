package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 设置下发 (docs/CHAIN_DESIGN.md §13, §24.20, §24.21): the head office's
// template of store settings, its preview and hand-down, the records; what a
// store is handed; the head office's questions for the assistant.
func (s *Server) hqSettingsRoutes(auth *gin.RouterGroup) {
	auth.GET("/hq/:mid/settings", s.withHQ(app.PermHQSettings, s.hqSettings))
	auth.PUT("/hq/:mid/settings", s.withHQ(app.PermHQSettings, s.hqSaveSettings))
	auth.GET("/hq/:mid/settings/preview", s.withHQ(app.PermHQSettings, s.hqSettingsPreview))
	auth.POST("/hq/:mid/settings/publish", s.withHQ(app.PermHQSettings, s.hqPublishSettings))
	auth.GET("/hq/:mid/settings/publishes/:id", s.withHQ(app.PermHQSettings, s.hqSettingsPublished))
	auth.GET("/merchant/branches/:bid/hq-settings", s.withBranch(pAny, s.storeHQSettings))
	// the head office's questions for every store's assistant (§24.21)
	auth.GET("/hq/:mid/assist-faqs", s.withHQ(app.PermHQSettings, s.hqAssistFAQs))
	auth.POST("/hq/:mid/assist-faqs", s.withHQ(app.PermHQSettings, s.hqSaveAssistFAQ))
	auth.PUT("/hq/:mid/assist-faqs/:id", s.withHQ(app.PermHQSettings, s.hqSaveAssistFAQ))
	auth.DELETE("/hq/:mid/assist-faqs/:id", s.withHQ(app.PermHQSettings, s.hqDeleteAssistFAQ))
}

func (s *Server) hqAssistFAQs(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQAssistFAQsOf(c, sc)
	reply(c, out, err)
}

func (s *Server) hqSaveAssistFAQ(c *gin.Context, sc *app.HQScope) {
	var in app.AssistFAQ
	if !bind(c, &in) {
		return
	}
	in.ID = 0
	if c.Param("id") != "" {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		in.ID = id
	}
	out, err := s.App.HQSaveAssistFAQ(c, sc, currentUser(c).ID, in)
	reply(c, out, err)
}

func (s *Server) hqDeleteAssistFAQ(c *gin.Context, sc *app.HQScope) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.HQDeleteAssistFAQ(c, sc, currentUser(c).ID, id))
	}
}

func (s *Server) hqSettings(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQSettingsOf(c, sc)
	reply(c, out, err)
}

func (s *Server) hqSaveSettings(c *gin.Context, sc *app.HQScope) {
	var in struct {
		Rows []app.HQSettingInput `json:"rows"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQSaveSettings(c, sc, currentUser(c), in.Rows))
}

func (s *Server) hqSettingsPreview(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQSettingsPreview(c, sc, c.Query("override") == "1")
	reply(c, out, err)
}

func (s *Server) hqPublishSettings(c *gin.Context, sc *app.HQScope) {
	var in struct {
		Override bool `json:"override"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQPublishSettings(c, sc, currentUser(c), in.Override)
	reply(c, out, err)
}

func (s *Server) hqSettingsPublished(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.HQSettingsPublished(c, sc, id)
	reply(c, out, err)
}

func (s *Server) storeHQSettings(c *gin.Context, bid int64) {
	out, err := s.App.StoreHQSettingsOf(c, bid)
	reply(c, out, err)
}
