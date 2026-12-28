package httpapi

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 广场分类信息的竞价推广, its first batch (docs/LISTING_ADS_DESIGN.md §7.1,
// §9.3, §9.4, §14): a store's plans of the plaza's channels (房屋, 黄页),
// the owner's to change and anyone's who reads the store's 推广 to stop;
// 推广先审 for the directory's categories looked at first; the platform's
// switches by country and channel, the categories' rules and the asks.
// The ads' cards come with the channels' lists (?ads=1) and are clicked
// and seen through /mall/tg/click and /mall/tg/shows as the mall's.
func (s *Server) tgChannelRoutes(auth, admin *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/tg/channels/:channel", s.tgChannel)
	auth.PUT("/merchant/branches/:bid/tg/channels/:channel/brands/:brand", s.saveTgChannelPlan)
	auth.POST("/merchant/branches/:bid/tg/channels/:channel/brands/:brand/stop", s.stopTgChannelPlan)
	auth.POST("/merchant/branches/:bid/tg/reviews", s.askTgReview)
	admin.PUT("/tg/countries/:cc/channels/:channel", s.adminSetTgChannel)
	admin.GET("/tg/cat-rules", s.adminTgCatRules)
	admin.PUT("/tg/cat-rules", s.adminSetTgCatRule)
	admin.GET("/tg/reviews", s.adminTgReviews)
	admin.POST("/tg/reviews/:id/ok", s.adminTgReviewOK)
	admin.POST("/tg/reviews/:id/refuse", s.adminTgReviewRefuse)
}

func (s *Server) tgChannel(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.MerchantTgChannel(c, bid, c.Param("channel"))
	reply(c, out, err)
}

func (s *Server) saveTgChannelPlan(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	brand, ok := idParam(c, "brand")
	if !ok {
		return
	}
	var in app.TgChannelPlanInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveTgChannelPlan(c, currentUser(c), bid, c.Param("channel"), brand, in)
	reply(c, out, err)
}

func (s *Server) stopTgChannelPlan(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	brand, ok := idParam(c, "brand")
	if !ok {
		return
	}
	out, err := s.App.StopTgChannelPlan(c, currentUser(c), bid, c.Param("channel"), brand)
	reply(c, out, err)
}

func (s *Server) askTgReview(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	var in app.TgReviewAsk
	if !bind(c, &in) {
		return
	}
	out, err := s.App.AskTgReview(c, currentUser(c), bid, in)
	reply(c, out, err)
}

func (s *Server) adminSetTgChannel(c *gin.Context) {
	var in tgSwitchIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetTgChannel(c, adminActor(c), c.Param("cc"), c.Param("channel"), in.Enabled)
	reply(c, out, err)
}

func (s *Server) adminTgCatRules(c *gin.Context) {
	out, err := s.App.AdminTgCatRules(c)
	reply(c, gin.H{"rules": out}, err)
}

func (s *Server) adminSetTgCatRule(c *gin.Context) {
	var in app.TgCatRule
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetTgCatRule(c, adminActor(c), in)
	reply(c, gin.H{"rules": out}, err)
}

func (s *Server) adminTgReviews(c *gin.Context) {
	out, err := s.App.AdminTgReviews(c, c.Query("status"), queryInt(c, "before"))
	reply(c, out, err)
}

type tgReviewIn struct {
	Answer string `json:"answer"`
}

func (s *Server) adminTgReviewOK(c *gin.Context)     { s.adminTgReviewDecide(c, true) }
func (s *Server) adminTgReviewRefuse(c *gin.Context) { s.adminTgReviewDecide(c, false) }

func (s *Server) adminTgReviewDecide(c *gin.Context, ok bool) {
	id, yes := idParam(c, "id")
	if !yes {
		return
	}
	var in tgReviewIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.DecideTgReview(c, adminActor(c), id, ok, in.Answer)
	reply(c, out, err)
}

// seenQuery is ?seen=, the codes of the ads the pages before showed, the
// first shown first (TG67); the app keeps the last so many of them.
func seenQuery(c *gin.Context) []string {
	var out []string
	for _, s := range strings.Split(c.Query("seen"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out[max(0, len(out)-100):]
}
