package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The head office's 平台服务费 page (docs/PLATFORM_FEE_DESIGN.md §4.6, §4.13, §13.4):
// what any store of the merchant reads and does, served through one of the
// stores in reach (the books are the merchant's whichever it is), and the
// lines with the fees of every store. Reading is for those who see the
// stores' bills there (hq.finance); paying is the boss's, as it is the
// owner's at a store. The platform looks, read only.
func (s *Server) hqFeeRoutes(auth *gin.RouterGroup) {
	read := func(h func(*gin.Context, *app.HQScope, int64)) gin.HandlerFunc {
		return s.withHQ(app.PermHQFinance, s.hqFeeStore(h))
	}
	pay := func(h func(*gin.Context, *app.HQScope, int64)) gin.HandlerFunc {
		return s.withHQ(hqBoss, s.hqFeeStore(h))
	}
	auth.GET("/hq/:mid/fees", read(func(c *gin.Context, _ *app.HQScope, bid int64) {
		out, err := s.App.FeeSummary(c, bid)
		reply(c, out, err)
	}))
	auth.GET("/hq/:mid/fees/lines", read(s.hqFeeLines))
	auth.GET("/hq/:mid/fees/statements", read(func(c *gin.Context, _ *app.HQScope, bid int64) { s.feeStatementsOf(c, bid) }))
	auth.GET("/hq/:mid/fees/payments", read(func(c *gin.Context, _ *app.HQScope, bid int64) { s.feePaymentsOf(c, bid) }))
	auth.GET("/hq/:mid/fees/payments/:id/proof", read(func(c *gin.Context, _ *app.HQScope, bid int64) { s.feePaymentProofOf(c, bid) }))
	auth.GET("/hq/:mid/fees/pay-accounts", read(func(c *gin.Context, _ *app.HQScope, bid int64) {
		out, err := s.App.FeePayAccounts(c, bid, c.Query("currency"))
		reply(c, gin.H{"accounts": out}, err)
	}))
	auth.GET("/hq/:mid/fees/pay-accounts/:id/qr", read(func(c *gin.Context, _ *app.HQScope, bid int64) { s.feePayAccountQROf(c, bid) }))
	auth.POST("/hq/:mid/fees/proofs", pay(func(c *gin.Context, _ *app.HQScope, bid int64) { s.addFeeProofOf(c, bid) }))
	auth.POST("/hq/:mid/fees/payments", pay(func(c *gin.Context, _ *app.HQScope, bid int64) { s.submitFeePaymentOf(c, bid) }))
	auth.POST("/hq/:mid/fees/payments/:id/withdraw", pay(func(c *gin.Context, _ *app.HQScope, bid int64) { s.withdrawFeePaymentOf(c, bid) }))
}

// hqFeeStore gives a handler the store the head office's fee pages are
// served through.
func (s *Server) hqFeeStore(h func(*gin.Context, *app.HQScope, int64)) func(*gin.Context, *app.HQScope) {
	return func(c *gin.Context, sc *app.HQScope) {
		bid, err := s.App.HQFeeStore(c, sc)
		if err != nil {
			fail(c, err)
			return
		}
		h(c, sc, bid)
	}
}

// hqFeeLines: ?branch_id= one store's fees, none every store's in reach.
func (s *Server) hqFeeLines(c *gin.Context, sc *app.HQScope, office int64) {
	f := feeLineFilter(c)
	f.BranchID = queryInt(c, "branch_id")
	read := func(f app.FeeLineFilter) (*app.FeeLineList, error) { return s.App.HQFeeLines(c, sc, office, f) }
	if wantsXLSX(c) {
		b, err := s.App.BranchByID(c, office)
		if err != nil {
			fail(c, err)
			return
		}
		lines, err := allFeeLines(read, f)
		if err != nil {
			fail(c, err)
			return
		}
		sendFeeLines(c, lines, b.Timezone, true, false)
		return
	}
	out, err := read(f)
	reply(c, out, err)
}
