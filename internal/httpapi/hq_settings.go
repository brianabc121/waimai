package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 设置下发 (docs/CHAIN_DESIGN.md §13, §24.20): the head office's template of
// store settings, its preview and hand-down, the records; and what a store
// is handed.
func (s *Server) hqSettingsRoutes(auth *gin.RouterGroup) {
	auth.GET("/hq/:mid/settings", s.withHQ(app.PermHQSettings, s.hqSettings))
	auth.PUT("/hq/:mid/settings", s.withHQ(app.PermHQSettings, s.hqSaveSettings))
	auth.GET("/hq/:mid/settings/preview", s.withHQ(app.PermHQSettings, s.hqSettingsPreview))
	auth.POST("/hq/:mid/settings/publish", s.withHQ(app.PermHQSettings, s.hqPublishSettings))
	auth.GET("/hq/:mid/settings/publishes/:id", s.withHQ(app.PermHQSettings, s.hqSettingsPublished))
	auth.GET("/merchant/branches/:bid/hq-settings", s.withBranch(pAny, s.storeHQSettings))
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
