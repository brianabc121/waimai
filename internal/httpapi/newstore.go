package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// New stores and the platform's checks on them (docs/MERCHANT_SIGNUP_DESIGN.md
// §8, §9): the platform's list of new stores, the self-service sign-up's
// settings and funnel, and an archived store brought back by its owner.

func (s *Server) newStoreRoutes(auth, admin *gin.RouterGroup) {
	admin.GET("/new-stores", s.adminNewStores)
	admin.GET("/new-stores/:id", s.adminNewStore)
	admin.POST("/merchants/:id/reviewed", s.adminMarkReviewed)
	admin.POST("/merchants/:id/approve-open", s.adminApproveOpen)
	admin.POST("/merchant-flags/:id/clear", s.adminClearFlag)
	admin.GET("/signup-settings", s.adminSignupSettings)
	admin.PUT("/signup-settings", s.adminSaveSignupSettings)
	admin.GET("/signup-funnel", s.adminSignupFunnel)
	// 进阶功能 of new stores, closed ones, how many use each
	// (docs/MERCHANT_FEATURES_DESIGN.md §11, §21.8)
	admin.GET("/features", s.adminFeatures)
	admin.PUT("/features", s.adminSaveFeatures)
	auth.POST("/merchant/branches/:bid/restore", s.restoreArchived)
}

func (s *Server) adminNewStores(c *gin.Context) {
	l, err := s.App.AdminNewStores(c, app.NewStoreFilter{Q: c.Query("q"), Show: c.Query("show"), Page: queryPage(c)})
	reply(c, l, err)
}

func (s *Server) adminNewStore(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	d, err := s.App.AdminNewStore(c, id)
	reply(c, d, err)
}

func (s *Server) adminMarkReviewed(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MarkReviewed(c, adminActor(c), id))
}

func (s *Server) adminApproveOpen(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	n, err := s.App.ApproveOpen(c, adminActor(c), id)
	reply(c, gin.H{"ok": true, "opened": n}, err)
}

func (s *Server) adminClearFlag(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ClearFlag(c, adminActor(c), id))
}

func (s *Server) adminSignupSettings(c *gin.Context) {
	v, err := s.App.AdminSignupSettings(c)
	reply(c, v, err)
}

func (s *Server) adminSaveSignupSettings(c *gin.Context) {
	var in app.SignupSettings
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminSaveSignupSettings(c, adminActor(c), in)
	reply(c, v, err)
}

func (s *Server) adminSignupFunnel(c *gin.Context) {
	f, err := s.App.AdminSignupFunnel(c)
	reply(c, f, err)
}

// restoreArchived brings back a store the system archived because it never
// opened. Only its owner may.
func (s *Server) restoreArchived(c *gin.Context) {
	bid, ok := branchScope(c, []string{"owner"})
	if !ok {
		return
	}
	if err := s.App.RestoreArchived(c, bid, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	p, err := s.App.StorePrep(c, bid)
	reply(c, p, err)
}

func (s *Server) adminFeatures(c *gin.Context) {
	v, err := s.App.PlatformFeaturesOf(c)
	reply(c, v, err)
}

func (s *Server) adminSaveFeatures(c *gin.Context) {
	var in struct {
		Features []app.PlatformFeatureInput `json:"features"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SavePlatformFeatures(c, adminActor(c), in.Features)
	if err == nil {
		// the stores switched read their open-API answers again
		for _, bid := range v.Touched {
			s.ForgetOpenStore(bid)
		}
	}
	reply(c, v, err)
}
