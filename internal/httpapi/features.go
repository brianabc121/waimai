package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §5–§7): everyone in the back
// office sees the store's features, only its owner switches them (GJ3).
func (s *Server) featureRoutes(auth *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/features", s.withBranch(pAny, s.features))
	auth.GET("/merchant/branches/:bid/features/:key/off-check", s.withBranch(pAny, s.featureOffCheck))
	auth.POST("/merchant/branches/:bid/features/:key", s.withBranch(pOwner, s.setFeature))
}

func (s *Server) features(c *gin.Context, bid int64) {
	out, err := s.App.FeaturesOf(c, bid)
	reply(c, out, err)
}

// featureOffCheck is what the card of turning one off lists (图 04): the
// features that need it and what is in use.
func (s *Server) featureOffCheck(c *gin.Context, bid int64) {
	out, err := s.App.FeatureOffCheck(c, bid, c.Param("key"))
	reply(c, out, err)
}

func (s *Server) setFeature(c *gin.Context, bid int64) {
	var in struct {
		On *bool `json:"on"`
	}
	if !bind(c, &in) {
		return
	}
	if in.On == nil {
		fail(c, app.ErrValidation("say on: true or false"))
		return
	}
	out, err := s.App.SetFeature(c, currentUser(c), bid, c.Param("key"), *in.On)
	if err == nil {
		// the store's keys are held or let through at once (GJ8)
		s.ForgetOpenStore(bid)
	}
	reply(c, out, err)
}
