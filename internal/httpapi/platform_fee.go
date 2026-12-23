package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's fees (docs/PLATFORM_FEE_DESIGN.md): what a store sees of
// its merchant's fee book, and the platform's rates and books. A store only
// reads here: the fees are booked when its orders are completed.

func (s *Server) platformFeeRoutes(auth, admin *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/fees", s.feeSummary)
	auth.GET("/merchant/branches/:bid/fees/lines", s.feeLines)
	auth.GET("/merchant/branches/:bid/fees/period", s.feePeriod)
	auth.GET("/merchant/orders/:id/fee", s.orderFee)
	admin.GET("/fees/merchants", s.adminFees)
	admin.GET("/fees/merchants/:mid", s.adminFeeMerchant)
	admin.GET("/fees/lines", s.adminFeeLines)
	admin.GET("/fees/rates", s.adminFeeRates)
	admin.POST("/fees/rates", s.adminSaveFeeRate)
	admin.POST("/fees/rates/:id/cancel", s.adminCancelFeeRate)
}

func feeLineFilter(c *gin.Context) app.FeeLineFilter {
	return app.FeeLineFilter{MerchantID: queryInt(c, "merchant_id"), Currency: c.Query("currency"), Kind: c.Query("kind"),
		From: c.Query("from"), To: c.Query("to"), Before: queryInt(c, "before"), Limit: int(queryInt(c, "limit"))}
}

func (s *Server) feeSummary(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.FeeSummary(c, bid)
	reply(c, out, err)
}

func (s *Server) feeLines(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.FeeLines(c, bid, feeLineFilter(c))
	reply(c, out, err)
}

func (s *Server) feePeriod(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.FeePeriod(c, bid, c.Query("from"), c.Query("to"))
	reply(c, out, err)
}

// orderFee is the platform's fee of one order, for those who see the
// store's bills: it is not part of the order the customer reads.
func (s *Server) orderFee(c *gin.Context) {
	id, ok := s.orderScope(c, pBills)
	if !ok {
		return
	}
	bid, err := s.App.OrderBranch(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	f, err := s.App.OrderFeeOf(c, bid, id)
	reply(c, gin.H{"fee": f}, err)
}

func (s *Server) adminFees(c *gin.Context) {
	out, err := s.App.AdminFees(c, c.Query("q"))
	reply(c, out, err)
}

func (s *Server) adminFeeMerchant(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	out, err := s.App.AdminFeeMerchant(c, mid)
	reply(c, out, err)
}

func (s *Server) adminFeeLines(c *gin.Context) {
	out, err := s.App.AdminFeeLines(c, feeLineFilter(c))
	reply(c, out, err)
}

func (s *Server) adminFeeRates(c *gin.Context) {
	out, err := s.App.FeeRates(c)
	reply(c, out, err)
}

func (s *Server) adminSaveFeeRate(c *gin.Context) {
	var in app.FeeRateInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveFeeRate(c, adminActor(c), c.GetHeader("Idempotency-Key"), in)
	reply(c, gin.H{"rates": out}, err)
}

func (s *Server) adminCancelFeeRate(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.CancelFeeRate(c, adminActor(c), id))
}
