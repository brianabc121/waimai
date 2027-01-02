package httpapi

import (
	"strconv"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// Payment methods, discounts at checkout (docs/CHECKOUT_DISCOUNT_DESIGN.md §5, §6).

func (s *Server) payChannelRoutes(admin *gin.RouterGroup) {
	admin.GET("/pay-countries", s.adminPayCountries)
	admin.GET("/pay-channels", s.adminPayChannels)
	admin.POST("/pay-channels", s.adminSavePayChannel)
	admin.PUT("/pay-channels/:id", s.adminSavePayChannel)
	admin.POST("/pay-channels/sort", s.adminSortPayChannels)
	// the cash tables of the countries (docs/CASH_CHANGE_DESIGN.md §5.1)
	admin.GET("/cash-rules", s.adminCashRules)
	admin.PUT("/cash-rules/:country", s.adminSaveCashRule)
	admin.GET("/cash-rules/:country/change-riders", s.adminChangeRiders)
	// asking a friend to pay (docs/PAY_FOR_ME_DESIGN.md DF14, DF15, Q9)
	admin.GET("/pay-ask-settings", s.adminPayAskSettings)
	admin.PUT("/pay-ask-settings", s.adminSavePayAskSettings)
}

func (s *Server) adminPayAskSettings(c *gin.Context) {
	r, err := s.App.PayAskSettingsOf(c)
	reply(c, r, err)
}

func (s *Server) adminSavePayAskSettings(c *gin.Context) {
	var in app.PayAskSettings
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SavePayAskSettings(c, adminActor(c), in)
	reply(c, r, err)
}

func (s *Server) adminCashRules(c *gin.Context) {
	rs, err := s.App.CashRules(c)
	reply(c, gin.H{"rules": rs}, err)
}

// adminChangeRiders lists the riders who gave change into balances in the
// country over the last days (30 unless said), those who did so at the door
// most first (docs/CHANGE_TO_BALANCE_DESIGN.md §4.5, Q6).
func (s *Server) adminChangeRiders(c *gin.Context) {
	days := 30
	if v := c.Query("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			fail(c, app.ErrValidation("days is a number"))
			return
		}
		days = n
	}
	out, err := s.App.ChangeRiders(c, c.Param("country"), days)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"items": out, "days": days})
}

func (s *Server) adminSaveCashRule(c *gin.Context) {
	var in app.CashRuleInput
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveCashRule(c, adminActor(c), c.Param("country"), in)
	reply(c, r, err)
}

// cashRule is what counts for a store's cash: its country's table once the
// platform checked it (the quick amounts of the rider's, the bill's and the
// customer's cash boxes). Nothing in it is private.
func (s *Server) cashRule(c *gin.Context) {
	bid, err := strconv.ParseInt(c.Query("branch_id"), 10, 64)
	if err != nil || bid <= 0 {
		fail(c, app.ErrValidation("branch_id is required"))
		return
	}
	r, err := s.App.BranchCashRule(c, bid)
	reply(c, r, err)
}

func (s *Server) checkoutRoutes(auth *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/pay-options", s.withBranch(pAny, s.payOptions))
	auth.PUT("/merchant/branches/:bid/pay-settings", s.withBranch(pSettings, s.savePaySettings))
	auth.POST("/merchant/orders/:id/adjust-preview", s.previewAdjust)
	auth.PUT("/merchant/orders/:id/adjust", s.setAdjust)
	auth.PUT("/merchant/orders/:id/payment", s.setPayment)
}

func (s *Server) adminPayCountries(c *gin.Context) {
	cs, err := s.App.PayCountries(c)
	reply(c, gin.H{"countries": cs}, err)
}

func (s *Server) adminPayChannels(c *gin.Context) {
	cs, err := s.App.ListPayChannels(c, c.Query("country"))
	reply(c, gin.H{"channels": cs}, err)
}

func (s *Server) adminSavePayChannel(c *gin.Context) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.PayChannelInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SavePayChannel(c, adminActor(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) adminSortPayChannels(c *gin.Context) {
	var in struct {
		Country string  `json:"country"`
		IDs     []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SortPayChannels(c, adminActor(c), in.Country, in.IDs))
}

func (s *Server) payOptions(c *gin.Context, bid int64) {
	o, err := s.App.PayOptions(c, bid)
	reply(c, o, err)
}

func (s *Server) savePaySettings(c *gin.Context, bid int64) {
	var in app.PaySettingsInput
	if !bind(c, &in) {
		return
	}
	if err := s.App.SavePaySettings(c, bid, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	// and the payment methods that step (docs/MERCHANT_SIGNUP_DESIGN.md §7.2)
	if err := s.App.GuideAck(c, bid, "payments"); err != nil {
		fail(c, err)
		return
	}
	s.payOptions(c, bid)
}

// discountOK checks that the person may give a discount at checkout, or
// spends a manager's approval for it (§5.3).
func (s *Server) discountOK(c *gin.Context, bid int64) bool {
	err := permError(c, bid, []string{app.PermCheckoutDiscount})
	if err == errForbidden && c.GetHeader("X-Approval") != "" {
		if aerr := s.useApproval(c, bid, []string{app.PermCheckoutDiscount}); aerr != nil {
			fail(c, aerr)
			return false
		}
		return true
	}
	if err != nil {
		fail(c, err)
		return false
	}
	return true
}

func (s *Server) previewAdjust(c *gin.Context) {
	id, ok := s.orderScope(c, need(app.PermOrderView, app.PermTableUse, app.PermOrderManual))
	var in app.Adjust
	if !ok || !bind(c, &in) {
		return
	}
	t, err := s.App.PreviewOrderAdjust(c, id, in)
	reply(c, t, err)
}

func (s *Server) setAdjust(c *gin.Context) {
	id, ok := s.orderScope(c, pHandle)
	if !ok {
		return
	}
	var in struct {
		ExpectedVersion int        `json:"expected_version"`
		Adjust          app.Adjust `json:"adjust"`
	}
	if !bind(c, &in) {
		return
	}
	bid, err := s.App.OrderBranch(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	if !s.discountOK(c, bid) {
		return
	}
	o, err := s.App.SetOrderAdjust(c, id, in.ExpectedVersion, in.Adjust, staffActor(c))
	reply(c, o, err)
}

func (s *Server) setPayment(c *gin.Context) {
	id, ok := s.orderScope(c, pHandle)
	var in app.PayInput
	if !ok || !bind(c, &in) {
		return
	}
	o, err := s.App.SetOrderPayment(c, id, in, staffActor(c))
	reply(c, o, err)
}
