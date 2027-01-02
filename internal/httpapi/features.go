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
	// the system's suggestion and the common sets (§8, GJ9, GJ10): the owner's
	auth.POST("/merchant/branches/:bid/features/tip", s.withBranch(pOwner, s.featureTip))
	auth.POST("/merchant/branches/:bid/features/tip/:act", s.withBranch(pOwner, s.featureTipAct))
	auth.POST("/merchant/branches/:bid/features/combos/:combo", s.withBranch(pOwner, s.featureCombo))
}

// featureTip is today's suggestion, worked out the first time today.
func (s *Server) featureTip(c *gin.Context, bid int64) {
	tip, err := s.App.WorkFeatureTip(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"tip": tip})
}

func (s *Server) featureTipAct(c *gin.Context, bid int64) {
	err := s.App.FeatureTipAct(c, currentUser(c), bid, c.Param("act"))
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) featureCombo(c *gin.Context, bid int64) {
	out, err := s.App.TurnOnCombo(c, currentUser(c), bid, c.Param("combo"))
	if err == nil {
		s.ForgetOpenStore(bid)
	}
	reply(c, out, err)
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
