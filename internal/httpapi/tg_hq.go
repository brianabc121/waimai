package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The head office's 竞价推广 (docs/MALL_ADS_DESIGN.md §18.7): its head office
// brands' plans, their clicks at every outlet, the data and the month's
// bill, and the merchant's one 推广金, served through one of its stores as
// its 平台服务费 page is (hqFeeStore). Reading, stopping a plan and appealing
// a click are for those who see the stores' bills there (hq.finance), as a
// store's are for those who see its bills; opening or changing a plan,
// paying in and asking the money back are the boss's, as they are the
// owner's at a store (TG14). The platform looks, read only.
func (s *Server) hqTgRoutes(auth *gin.RouterGroup) {
	read := func(h func(*gin.Context, *app.HQScope, int64)) gin.HandlerFunc {
		return s.withHQ(app.PermHQFinance, s.hqFeeStore(h))
	}
	boss := func(h func(*gin.Context, *app.HQScope, int64)) gin.HandlerFunc {
		return s.withHQ(hqBoss, s.hqFeeStore(h))
	}
	auth.GET("/hq/:mid/tg/plans", read(func(c *gin.Context, sc *app.HQScope, bid int64) {
		out, err := s.App.HQTgPlans(c, sc, bid)
		reply(c, out, err)
	}))
	auth.PUT("/hq/:mid/tg/plans/:brand", boss(func(c *gin.Context, sc *app.HQScope, bid int64) {
		brand, ok := idParam(c, "brand")
		if !ok {
			return
		}
		var in app.TgPlanInput
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SaveHQTgPlan(c, currentUser(c), sc, bid, brand, in)
		reply(c, out, err)
	}))
	auth.POST("/hq/:mid/tg/plans/:brand/stop", read(func(c *gin.Context, sc *app.HQScope, bid int64) {
		brand, ok := idParam(c, "brand")
		if !ok {
			return
		}
		out, err := s.App.StopHQTgPlan(c, currentUser(c), sc, bid, brand)
		reply(c, out, err)
	}))
	auth.POST("/hq/:mid/tg/plans/:brand/estimate", read(func(c *gin.Context, sc *app.HQScope, bid int64) {
		brand, ok := idParam(c, "brand")
		if !ok {
			return
		}
		var in app.TgPlanInput
		if !bind(c, &in) {
			return
		}
		out, err := s.App.HQTgEstimate(c, sc, bid, brand, in)
		reply(c, out, err)
	}))
	auth.GET("/hq/:mid/tg/ideas", read(func(c *gin.Context, _ *app.HQScope, bid int64) {
		out, err := s.App.TgWordIdeas(c, bid)
		reply(c, gin.H{"ideas": out}, err)
	}))
	auth.GET("/hq/:mid/tg/clicks", read(func(c *gin.Context, sc *app.HQScope, _ int64) {
		out, err := s.App.HQTgClicks(c, sc, queryInt(c, "brand"), c.Query("day"), c.Query("paid"), queryInt(c, "before"))
		reply(c, out, err)
	}))
	auth.POST("/hq/:mid/tg/clicks/:id/appeal", read(func(c *gin.Context, sc *app.HQScope, _ int64) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		var in tgNoteIn
		if !bind(c, &in) {
			return
		}
		out, err := s.App.AppealHQTgClick(c, currentUser(c), sc, id, in.Note, c.GetHeader("Idempotency-Key"))
		reply(c, gin.H{"click": out}, err)
	}))
	auth.GET("/hq/:mid/tg/data", read(func(c *gin.Context, sc *app.HQScope, bid int64) {
		out, err := s.App.HQTgData(c, sc, bid, queryInt(c, "brand"), c.Query("from"), c.Query("to"), c.Query("by"), c.Query("channel"))
		if err != nil || c.Query("format") != "xlsx" {
			reply(c, out, err)
			return
		}
		sendTgData(c, out)
	}))
	auth.GET("/hq/:mid/tg/bill", read(func(c *gin.Context, sc *app.HQScope, bid int64) {
		out, err := s.App.HQTgBill(c, sc, bid, c.Query("month"))
		if err != nil || c.Query("format") != "xlsx" {
			reply(c, out, err)
			return
		}
		sendTgBill(c, out)
	}))
	auth.GET("/hq/:mid/tg/rules", read(func(c *gin.Context, _ *app.HQScope, bid int64) {
		out, err := s.App.MerchantTgRules(c, bid)
		reply(c, out, err)
	}))
	// the 推广金 is the merchant's one book: what any of its stores reads
	// and does, through the store the page is served through
	auth.GET("/hq/:mid/tg/wallet", read(func(c *gin.Context, _ *app.HQScope, bid int64) {
		out, err := s.App.MerchantTg(c, bid, c.Query("currency"), tgBefore(c))
		reply(c, out, err)
	}))
	auth.GET("/hq/:mid/tg/topups/:id/proof", read(func(c *gin.Context, _ *app.HQScope, bid int64) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		f, err := s.App.TgTopupProof(c, bid, id)
		sendPhoto(c, f, err)
	}))
	auth.POST("/hq/:mid/tg/topups", boss(func(c *gin.Context, _ *app.HQScope, bid int64) {
		var in app.TgTopupInput
		if !bind(c, &in) {
			return
		}
		out, err := s.App.SubmitTgTopup(c, currentUser(c), bid, c.GetHeader("Idempotency-Key"), in)
		reply(c, gin.H{"topup": out}, err)
	}))
	auth.POST("/hq/:mid/tg/topups/:id/withdraw", boss(func(c *gin.Context, _ *app.HQScope, bid int64) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		out, err := s.App.WithdrawTgTopup(c, currentUser(c), bid, id)
		reply(c, gin.H{"topup": out}, err)
	}))
	auth.POST("/hq/:mid/tg/refunds", boss(func(c *gin.Context, _ *app.HQScope, bid int64) {
		var in app.TgRefundAsk
		if !bind(c, &in) {
			return
		}
		out, err := s.App.AskTgRefund(c, currentUser(c), bid, c.GetHeader("Idempotency-Key"), in)
		reply(c, gin.H{"refund": out}, err)
	}))
	auth.POST("/hq/:mid/tg/refunds/:id/withdraw", boss(func(c *gin.Context, _ *app.HQScope, bid int64) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		out, err := s.App.WithdrawTgRefund(c, currentUser(c), bid, id)
		reply(c, gin.H{"refund": out}, err)
	}))
}
