package httpapi

import (
	"github.com/gin-gonic/gin"
	"strings"

	"github.com/brianabc121/waimai/internal/app"
)

// 推广金, the money a merchant pays ahead for its ads in the mall
// (docs/MALL_ADS_DESIGN.md §9, §10, §12; the first batch). A store's page
// reads it with the bills; paying in and asking back are the owner's, as
// paying the platform's fees is. The platform confirms what arrived, writes
// what it got itself and what it sent back, and takes back what it wrote
// by mistake. A key never calls these (keyNeverParts): the first version
// has no ads in the open API.
//
// The ads themselves (the second batch, §5–§8, §10, §12): the owner opens a
// brand's plan, anyone who reads the store's 推广 sees its days and clicks
// and may stop it; the platform turns ads on, sets the floors, pauses a
// plan with why, and gives back a click that should not have been paid. A
// customer's browser says when an ad's card was opened (a click) and seen.
func (s *Server) tgRoutes(api, auth, admin *gin.RouterGroup) {
	s.tgChannelRoutes(auth, admin)
	api.POST("/mall/tg/click", s.limit(s.publicWrites), s.clickTgAd)
	api.POST("/mall/tg/shows", s.limit(s.publicWrites), s.seeTgAds)
	auth.GET("/merchant/branches/:bid/tg/plans", s.tgPlans)
	auth.PUT("/merchant/branches/:bid/tg/plans/:brand", s.saveTgPlan)
	auth.POST("/merchant/branches/:bid/tg/plans/:brand/stop", s.stopTgPlan)
	auth.GET("/merchant/branches/:bid/tg/clicks", s.tgClicks)
	admin.GET("/tg/setup", s.adminTgSetup)
	admin.PUT("/tg/setup", s.adminSetTgEnabled)
	admin.PUT("/tg/countries/:cc", s.adminSetTgCountry)
	admin.POST("/tg/floors", s.adminSetTgFloor)
	admin.GET("/tg/plans", s.adminTgPlans)
	admin.POST("/tg/plans/:id/pause", s.adminPauseTgPlan)
	admin.POST("/tg/plans/:id/resume", s.adminResumeTgPlan)
	admin.GET("/tg/clicks", s.adminTgClicks)
	admin.POST("/tg/clicks/:id/back", s.adminBackTgClick)
	// the search's words and 到店服务 (the third batch, §7.2): ideas for
	// the owner, the platform's look at a word, the words it keeps off
	auth.GET("/merchant/branches/:bid/tg/ideas", s.tgWordIdeas)
	// the third batch, its middle part: what a bid would have got, the rules
	auth.POST("/merchant/branches/:bid/tg/plans/:brand/estimate", s.tgEstimate)
	auth.GET("/merchant/branches/:bid/tg/rules", s.tgRules)
	admin.GET("/tg/rules", s.adminTgRules)
	admin.GET("/tg/words", s.adminTgWords)
	admin.POST("/tg/words/:id/ok", s.adminTgWordOK)
	admin.POST("/tg/words/:id/refuse", s.adminTgWordRefuse)
	// the third batch, its last part: appeals, reports, keeping a merchant
	// off, the numbers and the month's bill, the platform's day
	auth.POST("/merchant/branches/:bid/tg/clicks/:id/appeal", s.appealTgClick)
	auth.GET("/merchant/branches/:bid/tg/data", s.tgData)
	auth.GET("/merchant/branches/:bid/tg/bill", s.tgBill)
	api.POST("/mall/tg/report", s.limit(s.publicWrites), s.reportTgAd)
	admin.GET("/tg/overview", s.adminTgOverview)
	admin.GET("/tg/appeals", s.adminTgAppeals)
	admin.POST("/tg/appeals/:id/ok", s.adminTgAppealOK)
	admin.POST("/tg/appeals/:id/refuse", s.adminTgAppealRefuse)
	admin.GET("/tg/reports", s.adminTgReports)
	admin.POST("/tg/reports/:id/done", s.adminTgReportDone)
	admin.GET("/tg/blocks", s.adminTgBlocks)
	admin.POST("/tg/merchants/:mid/block", s.adminTgBlock)
	admin.POST("/tg/blocks/:id/lift", s.adminTgLift)
	admin.GET("/tg/banned", s.adminTgBanned)
	admin.POST("/tg/banned", s.adminBanTgWord)
	admin.DELETE("/tg/banned/:id", s.adminUnbanTgWord)
	auth.GET("/merchant/branches/:bid/tg/wallet", s.tgWallet)
	auth.POST("/merchant/branches/:bid/tg/topups", s.submitTgTopup)
	auth.POST("/merchant/branches/:bid/tg/topups/:id/withdraw", s.withdrawTgTopup)
	auth.GET("/merchant/branches/:bid/tg/topups/:id/proof", s.tgTopupProof)
	auth.POST("/merchant/branches/:bid/tg/refunds", s.askTgRefund)
	auth.POST("/merchant/branches/:bid/tg/refunds/:id/withdraw", s.withdrawTgRefund)
	admin.GET("/tg/wallets", s.adminTgWallets)
	admin.GET("/tg/topups", s.adminTgTopups)
	admin.POST("/tg/topups/:id/confirm", s.adminConfirmTgTopup)
	admin.POST("/tg/topups/:id/reject", s.adminRejectTgTopup)
	admin.POST("/tg/topups/:id/revoke", s.adminRevokeTgTopup)
	admin.GET("/tg/topups/:id/proof", s.adminTgTopupProof)
	admin.POST("/tg/merchants/:mid/receipt", s.adminTgReceipt)
	admin.GET("/tg/refunds", s.adminTgRefunds)
	admin.POST("/tg/refunds/:id/pay", s.adminPayTgRefund)
	admin.POST("/tg/refunds/:id/reject", s.adminRejectTgRefund)
	admin.POST("/tg/refunds/:id/revoke", s.adminRevokeTgRefund)
	s.hqTgRoutes(auth)      // the head office brands' plans (§18.7), tg_hq.go
	s.tgcRoutes(api, admin) // 个人推广金 (docs/LISTING_ADS_DESIGN.md §8.2), tgc.go
}

// tgBefore is where each list of a page of 推广金 goes on from
// (?lines_before=&topups_before=&refunds_before=, the last row's id).
func tgBefore(c *gin.Context) app.TgBefore {
	return app.TgBefore{Lines: queryInt(c, "lines_before"), Topups: queryInt(c, "topups_before"), Refunds: queryInt(c, "refunds_before")}
}

func (s *Server) tgWallet(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.MerchantTg(c, bid, c.Query("currency"), tgBefore(c))
	reply(c, out, err)
}

func (s *Server) submitTgTopup(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	var in app.TgTopupInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SubmitTgTopup(c, currentUser(c), bid, c.GetHeader("Idempotency-Key"), in)
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) withdrawTgTopup(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.WithdrawTgTopup(c, currentUser(c), bid, id)
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) tgTopupProof(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.TgTopupProof(c, bid, id)
	sendPhoto(c, f, err)
}

func (s *Server) askTgRefund(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	var in app.TgRefundAsk
	if !bind(c, &in) {
		return
	}
	out, err := s.App.AskTgRefund(c, currentUser(c), bid, c.GetHeader("Idempotency-Key"), in)
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) withdrawTgRefund(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.WithdrawTgRefund(c, currentUser(c), bid, id)
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) adminTgWallets(c *gin.Context) {
	out, err := s.App.AdminTgWallets(c, c.Query("q"), queryInt(c, "merchant_id"), c.Query("currency"), queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminTgTopups(c *gin.Context) {
	out, err := s.App.AdminTgTopups(c, c.Query("status"), queryInt(c, "merchant_id"), queryInt(c, "before"))
	reply(c, out, err)
}

// tgNoteIn is the platform's reason or note on a decision.
type tgNoteIn struct {
	Note string `json:"note"`
}

func (s *Server) adminConfirmTgTopup(c *gin.Context) {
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
	out, err := s.App.ConfirmTgTopup(c, adminActor(c), id, in.Amount, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminRejectTgTopup(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RejectTgTopup(c, adminActor(c), id, in.Note)
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminRevokeTgTopup(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RevokeTgTopup(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminTgTopupProof(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.TgTopupProof(c, 0, id)
	sendPhoto(c, f, err)
}

func (s *Server) adminTgReceipt(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	var in app.TgReceiptInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RecordTgReceipt(c, adminActor(c), mid, in, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminTgRefunds(c *gin.Context) {
	out, err := s.App.AdminTgRefunds(c, c.Query("status"), queryInt(c, "merchant_id"), queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminPayTgRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.TgRefundPay
	if !bind(c, &in) {
		return
	}
	out, err := s.App.PayTgRefund(c, adminActor(c), id, in, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) adminRejectTgRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RejectTgRefund(c, adminActor(c), id, in.Note)
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) adminRevokeTgRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RevokeTgRefund(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"refund": out}, err)
}

// clickTgAd: the store's page opened from an ad's card. Who it was: a
// customer signed in, else the browser's own mark; a staff sign-in in the
// same browser says it may be the store's own people (TG35).
func (s *Server) clickTgAd(c *gin.Context) {
	var in app.TgClickInput
	if !bind(c, &in) {
		return
	}
	if cu, err := s.customer(c); err == nil {
		in.CustomerID = cu.ID
	}
	if token, _ := readCookie(c, staffCookie); token != "" {
		if u, err := s.App.UserBySession(c, token); err == nil {
			in.StaffID = u.ID
		}
	}
	in.IP = c.ClientIP()
	out, err := s.App.ClickTgAd(c, in)
	reply(c, out, err)
}

func (s *Server) seeTgAds(c *gin.Context) {
	var in app.TgShowsInput
	if !bind(c, &in) {
		return
	}
	in.IP = c.ClientIP()
	n, err := s.App.SeeTgAds(c, in)
	reply(c, gin.H{"seen": n}, err)
}

func (s *Server) tgPlans(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.MerchantTgPlans(c, bid)
	reply(c, out, err)
}

func (s *Server) saveTgPlan(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	brand, ok := idParam(c, "brand")
	if !ok {
		return
	}
	var in app.TgPlanInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveTgPlan(c, currentUser(c), bid, brand, in)
	reply(c, out, err)
}

func (s *Server) stopTgPlan(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	brand, ok := idParam(c, "brand")
	if !ok {
		return
	}
	out, err := s.App.StopTgPlan(c, currentUser(c), bid, brand)
	reply(c, out, err)
}

func (s *Server) tgClicks(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.MerchantTgClicks(c, bid, queryInt(c, "brand"), c.Query("day"), c.Query("paid"), queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminTgSetup(c *gin.Context) {
	out, err := s.App.AdminTgSetup(c)
	reply(c, out, err)
}

// tgSwitchIn turns ads on or off.
type tgSwitchIn struct {
	Enabled bool `json:"enabled"`
}

func (s *Server) adminSetTgEnabled(c *gin.Context) {
	var in tgSwitchIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetTgEnabled(c, adminActor(c), in.Enabled)
	reply(c, out, err)
}

func (s *Server) adminSetTgCountry(c *gin.Context) {
	var in tgSwitchIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetTgCountry(c, adminActor(c), c.Param("cc"), in.Enabled)
	reply(c, out, err)
}

func (s *Server) adminSetTgFloor(c *gin.Context) {
	var in app.TgFloorInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetTgFloor(c, adminActor(c), in)
	reply(c, out, err)
}

func (s *Server) adminTgPlans(c *gin.Context) {
	out, err := s.App.AdminTgPlans(c, c.Query("country"), queryInt(c, "merchant_id"), c.Query("q"), queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminPauseTgPlan(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.PauseTgPlan(c, adminActor(c), id, true, in.Note)
	reply(c, gin.H{"plan": out}, err)
}

func (s *Server) adminResumeTgPlan(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.PauseTgPlan(c, adminActor(c), id, false, "")
	reply(c, gin.H{"plan": out}, err)
}

func (s *Server) adminTgClicks(c *gin.Context) {
	out, err := s.App.AdminTgClicks(c, queryInt(c, "merchant_id"), queryInt(c, "plan_id"), c.Query("viewer"), c.Query("net"), queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminBackTgClick(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.BackTgClick(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"click": out}, err)
}

func (s *Server) tgWordIdeas(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.TgWordIdeas(c, bid)
	reply(c, gin.H{"ideas": out}, err)
}

// tgEstimate is what a plan as the owner typed it would have got in the
// last 7 days (TG30): a look, for anyone who sees the plans; nothing saved.
func (s *Server) tgEstimate(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	brand, ok := idParam(c, "brand")
	if !ok {
		return
	}
	var in app.TgPlanInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.TgEstimate(c, bid, brand, in)
	reply(c, out, err)
}

func (s *Server) tgRules(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.MerchantTgRules(c, bid)
	reply(c, out, err)
}

func (s *Server) adminTgRules(c *gin.Context) {
	out, err := s.App.AdminTgRules(c, strings.ToUpper(c.DefaultQuery("country", "PH")))
	reply(c, out, err)
}

func (s *Server) adminTgWords(c *gin.Context) {
	out, err := s.App.AdminTgWords(c, c.Query("status"), c.Query("country"), c.Query("before"))
	reply(c, out, err)
}

func (s *Server) adminTgWordOK(c *gin.Context)     { s.adminLookAtTgWord(c, true) }
func (s *Server) adminTgWordRefuse(c *gin.Context) { s.adminLookAtTgWord(c, false) }

func (s *Server) adminLookAtTgWord(c *gin.Context, ok bool) {
	id, found := idParam(c, "id")
	if !found {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.LookAtTgWord(c, adminActor(c), id, ok, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"word": out}, err)
}

func (s *Server) adminTgBanned(c *gin.Context) {
	out, err := s.App.AdminTgBanned(c)
	reply(c, gin.H{"banned": out}, err)
}

type tgBanIn struct {
	Country string `json:"country"`
	Word    string `json:"word"`
	Note    string `json:"note"`
}

func (s *Server) adminBanTgWord(c *gin.Context) {
	var in tgBanIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.BanTgWord(c, adminActor(c), in.Country, in.Word, in.Note)
	reply(c, gin.H{"banned": out}, err)
}

func (s *Server) adminUnbanTgWord(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.UnbanTgWord(c, adminActor(c), id)
	reply(c, gin.H{"banned": out}, err)
}

func (s *Server) appealTgClick(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.AppealTgClick(c, currentUser(c), bid, id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"click": out}, err)
}

// tgData is a store's numbers of its ads (?from=&to=&brand=&channel=&by=day|place|channel|item),
// or the same as a file (&format=xlsx).
func (s *Server) tgData(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.MerchantTgData(c, bid, queryInt(c, "brand"), c.Query("from"), c.Query("to"), c.Query("by"), c.Query("channel"))
	if err != nil || c.Query("format") != "xlsx" {
		reply(c, out, err)
		return
	}
	sendTgData(c, out)
}

// tgBill is a store's month of ads (?month=2026-12), or its file.
func (s *Server) tgBill(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.MerchantTgBill(c, bid, c.Query("month"))
	if err != nil || c.Query("format") != "xlsx" {
		reply(c, out, err)
		return
	}
	sendTgBill(c, out)
}

func (s *Server) reportTgAd(c *gin.Context) {
	var in app.TgReportInput
	if !bind(c, &in) {
		return
	}
	if cu, err := s.customer(c); err == nil {
		in.CustomerID = cu.ID
	}
	in.IP = c.ClientIP()
	err := s.App.ReportTgAd(c, in)
	reply(c, gin.H{"ok": err == nil}, err)
}

func (s *Server) adminTgOverview(c *gin.Context) {
	out, err := s.App.AdminTgOverview(c)
	reply(c, out, err)
}

func (s *Server) adminTgAppeals(c *gin.Context) {
	out, err := s.App.AdminTgAppeals(c, c.Query("status"), queryInt(c, "merchant_id"), queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminTgAppealOK(c *gin.Context)     { s.adminDecideTgAppeal(c, true) }
func (s *Server) adminTgAppealRefuse(c *gin.Context) { s.adminDecideTgAppeal(c, false) }

func (s *Server) adminDecideTgAppeal(c *gin.Context, ok bool) {
	id, good := idParam(c, "id")
	if !good {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.DecideTgAppeal(c, adminActor(c), id, ok, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"appeal": out}, err)
}

func (s *Server) adminTgReports(c *gin.Context) {
	out, err := s.App.AdminTgReports(c, c.Query("done") == "1", queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminTgReportDone(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	err := s.App.DoneTgReport(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"ok": err == nil}, err)
}

func (s *Server) adminTgBlocks(c *gin.Context) {
	out, err := s.App.AdminTgBlocks(c, queryInt(c, "merchant_id"))
	reply(c, gin.H{"blocks": out}, err)
}

func (s *Server) adminTgBlock(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	var in app.TgBlockInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.BlockTgMerchant(c, adminActor(c), mid, in)
	reply(c, gin.H{"block": out}, err)
}

func (s *Server) adminTgLift(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.LiftTgBlock(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"block": out}, err)
}
