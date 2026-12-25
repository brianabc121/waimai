package httpapi

import (
	"context"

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

	// paying the fees (§4.7): the merchant says what it sent, the platform
	// confirms what arrived
	auth.GET("/merchant/branches/:bid/fees/pay-accounts", s.feePayAccounts)
	auth.GET("/merchant/branches/:bid/fees/pay-accounts/:id/qr", s.feePayAccountQR)
	auth.POST("/merchant/branches/:bid/fees/proofs", s.addFeeProof)
	auth.GET("/merchant/branches/:bid/fees/payments", s.feePayments)
	auth.POST("/merchant/branches/:bid/fees/payments", s.submitFeePayment)
	auth.POST("/merchant/branches/:bid/fees/payments/:id/withdraw", s.withdrawFeePayment)
	auth.GET("/merchant/branches/:bid/fees/payments/:id/proof", s.feePaymentProof)
	auth.GET("/merchant/branches/:bid/fees/statements", s.feeStatements)
	admin.GET("/fees/pay-accounts", s.adminFeePayAccounts)
	admin.POST("/fees/pay-accounts", s.adminSaveFeePayAccount)
	admin.POST("/fees/pay-accounts/:id", s.adminSaveFeePayAccount)
	admin.GET("/fees/pay-accounts/:id/qr", s.adminFeePayAccountQR)
	admin.POST("/fees/files", s.adminAddFeeFile)
	admin.GET("/fees/files/:id", s.adminFeeFile)
	admin.GET("/fees/payments", s.adminFeePayments)
	admin.POST("/fees/payments/:id/confirm", s.adminConfirmFeePayment)
	admin.POST("/fees/payments/:id/reject", s.adminRejectFeePayment)
	admin.POST("/fees/payments/:id/revoke", s.adminRevokeFeePayment)
	admin.GET("/fees/payments/:id/proof", s.adminFeePaymentProof)
	admin.GET("/fees/merchants/:mid/statements", s.adminFeeStatements)
	admin.POST("/fees/merchants/:mid/receipt", s.adminFeeReceipt)
	admin.POST("/fees/merchants/:mid/waive", s.adminFeeChange((*app.App).WaiveFee))
	admin.POST("/fees/merchants/:mid/adjust", s.adminFeeChange((*app.App).AdjustFee))
	admin.POST("/fees/merchants/:mid/refund", s.adminFeeChange((*app.App).RefundFeePrepaid))

	// the limits, who is stopped and who is let through (§4.4, §4.8–§4.11)
	// what the store's link page says of the rates (§4.13): anyone of the store
	auth.GET("/merchant/branches/:bid/fees/rates", func(c *gin.Context) {
		if bid, ok := branchScope(c, pAny); ok {
			out, err := s.App.FeeLinkRates(c, bid)
			reply(c, out, err)
		}
	})
	auth.GET("/merchant/branches/:bid/fees/state", s.feeState)
	auth.GET("/merchant/branches/:bid/fees/lock", s.feeLockNow)
	auth.GET("/hq/:mid/fees/state", s.withHQ("", func(c *gin.Context, sc *app.HQScope) {
		out, err := s.App.HQFeeState(c, sc.MerchantID)
		reply(c, out, err)
	}))
	s.hqFeeRoutes(auth)
	// where each merchant's orders are placed, for a look (Q5, §13.4)
	admin.GET("/fees/sources", s.adminFeeSources)
	admin.GET("/fees/limits", s.adminFeeLimits)
	admin.PUT("/fees/limits/:currency", s.adminSaveFeeLimit)
	admin.PUT("/fees/merchants/:mid/limit", s.adminSaveFeeOwnLimit)
	admin.POST("/fees/merchants/:mid/pass", s.adminFeePass)
	admin.DELETE("/fees/merchants/:mid/pass", s.adminEndFeePass)
}

// feeState is what the top of a store's pages says of its merchant's fees:
// stopped, let through, near a limit. For those who see the bills; that the
// store is stopped everyone at it knows from their sign-in (fee_lock).
func (s *Server) feeState(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.FeeStateOf(c, bid)
	reply(c, out, err)
}

// feeLockNow is whether the store's merchant can only look now, for anyone
// at the store. Their sign-in says so too (fee_lock); a page with no stream
// of its own asks this now and then, so that the bar on top of it follows
// without the page being loaded again (§4.9).
func (s *Server) feeLockNow(c *gin.Context) {
	bid, ok := branchScope(c, pAny)
	if !ok {
		return
	}
	c.JSON(200, gin.H{"fee_lock": currentUser(c).FeeLockIn(bid)})
}

func (s *Server) adminFeeLimits(c *gin.Context) {
	out, err := s.App.FeeLimits(c)
	reply(c, out, err)
}

func (s *Server) adminSaveFeeLimit(c *gin.Context) {
	var in app.FeeLimitInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveFeeLimit(c, adminActor(c), c.Param("currency"), in)
	reply(c, out, err)
}

func (s *Server) adminSaveFeeOwnLimit(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	var in app.FeeOwnLimitInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveFeeOwnLimit(c, adminActor(c), mid, in)
	reply(c, out, err)
}

func (s *Server) adminFeePass(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	var in app.FeePassInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetFeePass(c, adminActor(c), mid, in)
	reply(c, out, err)
}

func (s *Server) adminEndFeePass(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	out, err := s.App.EndFeePass(c, adminActor(c), mid)
	reply(c, out, err)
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
	read := func(f app.FeeLineFilter) (*app.FeeLineList, error) { return s.App.FeeLines(c, bid, f) }
	if wantsXLSX(c) {
		b, err := s.App.BranchByID(c, bid)
		if err != nil {
			fail(c, err)
			return
		}
		lines, err := allFeeLines(read, feeLineFilter(c))
		if err != nil {
			fail(c, err)
			return
		}
		sendFeeLines(c, lines, b.Timezone, false, false)
		return
	}
	out, err := read(feeLineFilter(c))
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
	q := c.Query("q")
	if !wantsXLSX(c) {
		s.kept(c, s.overviews, func(ctx context.Context) (any, error) { return s.App.AdminFees(ctx, q) })
		return
	}
	// a file is of the moment it is asked for
	out, err := s.App.AdminFees(c, q)
	if err != nil {
		fail(c, err)
		return
	}
	sendAdminFees(c, out)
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
	read := func(f app.FeeLineFilter) (*app.FeeLineList, error) { return s.App.AdminFeeLines(c, f) }
	if wantsXLSX(c) {
		lines, err := allFeeLines(read, feeLineFilter(c))
		if err != nil {
			fail(c, err)
			return
		}
		tz := "UTC"
		if mid := queryInt(c, "merchant_id"); mid != 0 {
			tz = s.App.FeeBookZone(c, mid)
		}
		sendFeeLines(c, lines, tz, true, true)
		return
	}
	out, err := read(feeLineFilter(c))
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

// ---- paying the fees ----

func (s *Server) feePayAccounts(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.FeePayAccounts(c, bid, c.Query("currency"))
	reply(c, gin.H{"accounts": out}, err)
}

func (s *Server) feePayAccountQR(c *gin.Context) {
	if bid, ok := branchScope(c, pBills); ok {
		s.feePayAccountQROf(c, bid)
	}
}

func (s *Server) feePayAccountQROf(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.FeePayAccountQR(c, bid, id)
	sendPhoto(c, f, err)
}

// addFeeProof keeps the photo of a transfer before the payment is sent: the
// JPEG as the body, or ?upload= when it went straight to the object store.
// Paying is the owner's (as the store's bank details are).
func (s *Server) addFeeProof(c *gin.Context) {
	if bid, ok := branchScope(c, pOwner); ok {
		s.addFeeProofOf(c, bid)
	}
}

func (s *Server) addFeeProofOf(c *gin.Context, bid int64) {
	up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	id, err := s.App.AddFeeFile(c, "proof", bid, currentUser(c).ID, up)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) feePayments(c *gin.Context) {
	if bid, ok := branchScope(c, pBills); ok {
		s.feePaymentsOf(c, bid)
	}
}

func (s *Server) feePaymentsOf(c *gin.Context, bid int64) {
	if wantsXLSX(c) {
		b, err := s.App.BranchByID(c, bid)
		if err != nil {
			fail(c, err)
			return
		}
		ps, err := allFeePayments(func(before int64) (*app.FeePaymentList, error) { return s.App.FeePayments(c, bid, before) })
		if err != nil {
			fail(c, err)
			return
		}
		sendFeePayments(c, ps, b.Timezone, false)
		return
	}
	out, err := s.App.FeePayments(c, bid, queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) submitFeePayment(c *gin.Context) {
	if bid, ok := branchScope(c, pOwner); ok {
		s.submitFeePaymentOf(c, bid)
	}
}

func (s *Server) submitFeePaymentOf(c *gin.Context, bid int64) {
	var in app.FeePayInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SubmitFeePayment(c, currentUser(c), bid, c.GetHeader("Idempotency-Key"), in)
	reply(c, gin.H{"payment": out}, err)
}

func (s *Server) withdrawFeePayment(c *gin.Context) {
	if bid, ok := branchScope(c, pOwner); ok {
		s.withdrawFeePaymentOf(c, bid)
	}
}

func (s *Server) withdrawFeePaymentOf(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.WithdrawFeePayment(c, currentUser(c), bid, id)
	reply(c, gin.H{"payment": out}, err)
}

func (s *Server) feePaymentProof(c *gin.Context) {
	if bid, ok := branchScope(c, pBills); ok {
		s.feePaymentProofOf(c, bid)
	}
}

func (s *Server) feePaymentProofOf(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.FeePaymentProof(c, bid, id)
	sendPhoto(c, f, err)
}

func (s *Server) feeStatements(c *gin.Context) {
	if bid, ok := branchScope(c, pBills); ok {
		s.feeStatementsOf(c, bid)
	}
}

func (s *Server) feeStatementsOf(c *gin.Context, bid int64) {
	out, err := s.App.FeeStatements(c, bid, c.Query("currency"))
	if err == nil && wantsXLSX(c) {
		sendFeeStatements(c, out)
		return
	}
	reply(c, gin.H{"statements": out}, err)
}

func (s *Server) adminFeePayAccounts(c *gin.Context) {
	out, err := s.App.AdminFeePayAccounts(c)
	reply(c, gin.H{"accounts": out}, err)
}

func (s *Server) adminSaveFeePayAccount(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.FeePayAccountInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveFeePayAccount(c, adminActor(c), id, in)
	reply(c, gin.H{"account": out}, err)
}

func (s *Server) adminFeePayAccountQR(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.FeePayAccountQR(c, 0, id)
	sendPhoto(c, f, err)
}

func (s *Server) adminAddFeeFile(c *gin.Context) {
	up, ok := incoming(c, uploadActor(c, "admin"), app.ProofMaxBytes, "the picture is larger than 600 KB")
	if !ok {
		return
	}
	id, err := s.App.AddFeeFile(c, "qr", 0, currentUser(c).ID, up)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) adminFeeFile(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.FeeFile(c, id)
	sendPhoto(c, f, err)
}

func (s *Server) adminFeePayments(c *gin.Context) {
	status, mid := c.Query("status"), queryInt(c, "merchant_id")
	if wantsXLSX(c) {
		ps, err := allFeePayments(func(before int64) (*app.FeePaymentList, error) { return s.App.AdminFeePayments(c, status, mid, before) })
		if err != nil {
			fail(c, err)
			return
		}
		tz := "UTC"
		if mid != 0 {
			tz = s.App.FeeBookZone(c, mid)
		}
		sendFeePayments(c, ps, tz, true)
		return
	}
	out, err := s.App.AdminFeePayments(c, status, mid, queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminConfirmFeePayment(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Amount int64  `json:"amount"` // 0: what the merchant said
		Note   string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.ConfirmFeePayment(c, adminActor(c), id, in.Amount, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"payment": out}, err)
}

func (s *Server) adminRejectFeePayment(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RejectFeePayment(c, adminActor(c), id, in.Note)
	reply(c, gin.H{"payment": out}, err)
}

func (s *Server) adminRevokeFeePayment(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RevokeFeePayment(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"payment": out}, err)
}

func (s *Server) adminFeePaymentProof(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.FeePaymentProof(c, 0, id)
	sendPhoto(c, f, err)
}

func (s *Server) adminFeeStatements(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	out, err := s.App.AdminFeeStatements(c, mid, c.Query("currency"))
	if err == nil && wantsXLSX(c) {
		sendFeeStatements(c, out)
		return
	}
	reply(c, gin.H{"statements": out}, err)
}

func (s *Server) adminFeeReceipt(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	var in app.FeeReceiptInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RecordFeeReceipt(c, adminActor(c), mid, in, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"payment": out}, err)
}

// adminFeeChange is one of the platform's own changes to what a merchant
// owes: taking some off, correcting what was charged, paying back what was
// paid ahead. Each needs its reason and is done once per key.
func (s *Server) adminFeeChange(do func(*app.App, context.Context, app.AdminActor, int64, app.FeeChangeInput, string) (*app.FeeSummary, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		mid, ok := idParam(c, "mid")
		if !ok {
			return
		}
		var in app.FeeChangeInput
		if !bind(c, &in) {
			return
		}
		out, err := do(s.App, c, adminActor(c), mid, in, c.GetHeader("Idempotency-Key"))
		reply(c, out, err)
	}
}

func (s *Server) adminFeeSources(c *gin.Context) {
	days, q := int(queryInt(c, "days")), c.Query("q")
	if !wantsXLSX(c) {
		s.kept(c, s.overviews, func(ctx context.Context) (any, error) { return s.App.AdminFeeSources(ctx, days, q) })
		return
	}
	out, err := s.App.AdminFeeSources(c, days, q)
	if err != nil {
		fail(c, err)
		return
	}
	sendFeeSources(c, out)
}
