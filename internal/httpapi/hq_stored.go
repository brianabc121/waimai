package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The head office's top-up offers (docs/CHAIN_DESIGN.md §9.2, §24.18).
func (s *Server) hqStoredRoutes(auth *gin.RouterGroup) {
	auth.GET("/hq/:mid/stored", s.withHQ(app.PermHQPromos, s.hqStored))
	auth.POST("/hq/:mid/stored/terms", s.withHQ(app.PermHQPromos, s.hqStoredTerms))
	auth.POST("/hq/:mid/stored-campaigns", s.withHQ(app.PermHQPromos, s.hqSaveStoredCampaign))
	auth.PUT("/hq/:mid/stored-campaigns/:id", s.withHQ(app.PermHQPromos, s.hqSaveStoredCampaign))
	auth.POST("/hq/:mid/stored-campaigns/:id/status", s.withHQ(app.PermHQPromos, s.hqStoredCampaignStatus))
}

func (s *Server) hqStored(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQStoredOf(c, sc)
	reply(c, out, err)
}

func (s *Server) hqStoredTerms(c *gin.Context, sc *app.HQScope) {
	var in struct {
		Currency string `json:"currency"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQAcceptStoredTerms(c, sc, currentUser(c), in.Currency))
}

func (s *Server) hqSaveStoredCampaign(c *gin.Context, sc *app.HQScope) {
	var in struct {
		app.StoredCampaignInput
		Currency string `json:"currency"`
	}
	if !bind(c, &in) {
		return
	}
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	id, err := s.App.HQSaveStoredCampaign(c, sc, currentUser(c), in.Currency, id, in.StoredCampaignInput)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) hqStoredCampaignStatus(c *gin.Context, sc *app.HQScope) {
	var in struct {
		Status string `json:"status"`
	}
	if !bind(c, &in) {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQSetStoredCampaignStatus(c, sc, currentUser(c), id, in.Status))
}
