package httpapi

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Store credit (docs/REFUND_BALANCE_DESIGN.md): the customer's balances, the
// store's page of them, the texted code for orders the staff entered, and
// the platform's freeze.

var (
	pWalletRefund = need(app.PermWalletRefund)
	pWalletView   = need(app.PermWalletView)
)

func (s *Server) walletRoutes(api, auth, admin *gin.RouterGroup) {
	api.GET("/customer/store-credits", s.myStoreCredits)
	api.GET("/customer/store-credits/:bid", s.myStoreCreditEntries)

	auth.GET("/merchant/branches/:bid/credit", s.branchCredit)
	auth.PUT("/merchant/branches/:bid/credit-limits", s.saveCreditLimits)
	auth.POST("/merchant/refunds/:id/revoke-credit", s.revokeCreditRefund)
	auth.POST("/merchant/orders/:id/credit-code", s.requestCreditCode)
	auth.POST("/merchant/orders/:id/credit", s.spendCreditByCode)
	// 付款时优先用余额第二批 (docs/BALANCE_FIRST_DESIGN.md §4.5, §4.6, §7)
	// the number goes in the body, not in the address: every access log on
	// the way kept it (review 21f1e0c B31+B32-9)
	auth.POST("/merchant/branches/:bid/customer-balance", s.deskBalance)
	auth.POST("/merchant/branches/:bid/credit-code", s.deskCreditCode)
	auth.GET("/merchant/table-sessions/:id/credit-guests", s.tableCreditGuests)
	// 第三批: the balance pay code and the customer's standing yes (§4.7, Q7, Q8)
	api.POST("/customer/store-credits/:bid/pay-code", s.limit(s.publicWrites), s.myPayCode)
	api.GET("/customer/store-credits/:bid/auto", s.myAutoSpend)
	api.PUT("/customer/store-credits/:bid/auto", s.limit(s.publicWrites), s.setMyAutoSpend)
	auth.POST("/merchant/branches/:bid/customer-auto/close", s.closeAutoSpend)

	admin.GET("/customers/:id/store-credits", s.adminStoreCredits)
	admin.POST("/store-credits/:id/freeze", s.adminFreezeCredit)
	admin.POST("/branches/:bid/freeze-credits", s.adminFreezeBranchCredits)
	admin.GET("/wallet-check", s.adminWalletCheck)

	// the balance ledger and the closed days (docs/BALANCE_CHECK.md §5)
	auth.GET("/merchant/branches/:bid/wallet-ledger", s.branchWalletLedger)
	auth.GET("/merchant/branches/:bid/wallet-days", s.branchWalletDays)
	admin.GET("/wallet-ledger", s.adminWalletLedger)
	admin.GET("/wallet-days", s.adminWalletDays)
}

func ledgerFilter(c *gin.Context) app.LedgerFilter {
	f := app.LedgerFilter{Phone: c.Query("phone"), Order: c.Query("order"), Kind: c.Query("kind"),
		Account: c.Query("account"), From: c.Query("from"), To: c.Query("to")}
	f.Staff, _ = strconv.ParseInt(c.Query("staff"), 10, 64)
	f.Before, _ = strconv.ParseInt(c.Query("before"), 10, 64)
	return f
}

func (s *Server) branchWalletLedger(c *gin.Context) {
	bid, ok := branchScope(c, pWalletView)
	if !ok {
		return
	}
	f := ledgerFilter(c)
	f.BranchID, f.Mask = bid, true
	l, err := s.App.WalletLedger(c, f)
	reply(c, l, err)
}

func (s *Server) branchWalletDays(c *gin.Context) {
	bid, ok := branchScope(c, pWalletView)
	if !ok {
		return
	}
	t, err := s.App.WalletTrialBalance(c, bid, false, c.Query("day"))
	reply(c, t, err)
}

func (s *Server) adminWalletLedger(c *gin.Context) {
	f := ledgerFilter(c)
	f.BranchID, _ = strconv.ParseInt(c.Query("branch"), 10, 64)
	f.Platform = c.Query("platform") == "1"
	l, err := s.App.WalletLedger(c, f)
	if err == nil {
		l.Check, err = s.App.LastWalletCheck(c)
	}
	reply(c, l, err)
}

func (s *Server) adminWalletDays(c *gin.Context) {
	bid, _ := strconv.ParseInt(c.Query("branch"), 10, 64)
	t, err := s.App.WalletTrialBalance(c, bid, c.Query("all") == "1", c.Query("day"))
	reply(c, t, err)
}

func (s *Server) myStoreCredits(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	l, err := s.App.MyStoreCredits(c, cu.ID)
	reply(c, gin.H{"items": l}, err)
}

func (s *Server) myStoreCreditEntries(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	l, err := s.App.MyStoreCreditEntries(c, cu.ID, bid)
	reply(c, gin.H{"items": l}, err)
}

func (s *Server) branchCredit(c *gin.Context) {
	bid, ok := branchScope(c, pWalletView)
	if !ok {
		return
	}
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	staff, _ := strconv.ParseInt(c.Query("staff"), 10, 64)
	cust, _ := strconv.ParseInt(c.Query("customer"), 10, 64)
	r, err := s.App.BranchCredit(c, bid, app.CreditFilter{From: c.Query("from"), To: c.Query("to"), Brands: brands,
		StaffID: staff, Customer: cust})
	reply(c, r, err)
}

func (s *Server) saveCreditLimits(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	// Both limits are sent, as numbers: a limit left out, or null (what a
	// page made of "5oo"), was read as 0, every refund then needing a
	// manager and the owner (review 5b80f72 F01-10).
	// AutoMax (the most a customer lets the store take an order without a
	// code) was not read here at all: the page sent it, this answered 200 and
	// the store kept 2,000.00, with no way to lower it or turn it off (review
	// 21f1e0c B02+B03+B04-1). Left out, it stays as it is.
	var in struct {
		ApproveOver *int64 `json:"approve_over"`
		DailyLimit  *int64 `json:"daily_limit"`
		AutoMax     *int64 `json:"auto_max"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if in.ApproveOver == nil || in.DailyLimit == nil {
		fail(c, app.ErrValidation("approve_over and daily_limit are both required, as numbers"))
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SaveCreditLimits(c, bid, app.CreditLimits{ApproveOver: *in.ApproveOver, DailyLimit: *in.DailyLimit,
		AutoMax: in.AutoMax}, staffActor(c)))
}

func (s *Server) revokeCreditRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	bid, err := s.App.RefundBranch(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	if !allowed(c, bid, pWalletRefund) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.RevokeCreditRefund(c, id, c.GetHeader("Idempotency-Key"), staffActor(c)))
}

// requestCreditCode texts the customer of an order the staff entered a code
// for their store balance. Whoever may handle the order or its refunds asks.
func (s *Server) requestCreditCode(c *gin.Context) {
	var in struct {
		Phone   string `json:"phone"`
		Purpose string `json:"purpose"`
		// GuestID is a guest at the table who ordered from their phone, to
		// pay its bill from their balance (docs/BALANCE_FIRST_DESIGN.md §4.5)
		GuestID int64 `json:"guest_id"`
	}
	if !bind(c, &in) {
		return
	}
	perms := need(app.PermOrderHandle, app.PermTableUse, app.PermOrderManual)
	if in.Purpose == "refund" {
		perms = pWalletRefund
	}
	id, ok := s.orderScope(c, perms)
	if !ok {
		return
	}
	var out *app.CreditCodeSent
	var err error
	if in.GuestID > 0 && in.Purpose == "spend" {
		out, err = s.App.RequestGuestCreditCode(c, id, in.GuestID, staffActor(c))
	} else {
		out, err = s.App.RequestCreditCode(c, id, in.Phone, in.Purpose, staffActor(c))
	}
	if err == nil && !s.App.OTPDevEcho {
		out.DevCode = ""
	}
	reply(c, out, err)
}

func (s *Server) spendCreditByCode(c *gin.Context) {
	var in app.CreditVerify
	if !bind(c, &in) {
		return
	}
	id, ok := s.orderScope(c, need(app.PermOrderHandle, app.PermTableUse, app.PermOrderManual))
	if !ok {
		return
	}
	o, err := s.App.SpendCreditByCode(c, id, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, o, err)
}

// pDeskCredit: who takes orders at the desk or the table sees a customer's
// store balance and pays from it with their code (Q2).
var pDeskCredit = need(app.PermOrderHandle, app.PermTableUse, app.PermOrderManual)

// balanceAsked counts a number asked about at the desk (its balance, its
// standing yes closed) against the person asking: an order typed asks a
// few times, a list of numbers gone down is stopped (review 21f1e0c
// B31+B32-10, -15; the same count as deskPhoneAccount's, kept apart so that
// an order desk asking both of every number is not stopped at half).
func (s *Server) balanceAsked(c *gin.Context) bool {
	if s.balanceAskLimit.allow(strconv.FormatInt(currentUser(c).ID, 10)) {
		return true
	}
	fail(c, app.Err(http.StatusTooManyRequests, "RATE_LIMITED", "too many numbers asked, wait a moment"))
	return false
}

// deskBalance is the store balance of the number the staff typed; every
// look is audited.
func (s *Server) deskBalance(c *gin.Context) {
	var in struct {
		Phone string `json:"phone"`
	}
	if !bind(c, &in) {
		return
	}
	bid, ok := branchScope(c, pDeskCredit)
	if !ok || !s.balanceAsked(c) {
		return
	}
	out, err := s.App.DeskBalance(c, bid, in.Phone, staffActor(c))
	reply(c, out, err)
}

// deskCreditCode texts a customer a code to pay an order not placed yet
// from their store balance (Q3).
func (s *Server) deskCreditCode(c *gin.Context) {
	var in struct {
		Phone string `json:"phone"`
	}
	if !bind(c, &in) {
		return
	}
	bid, ok := branchScope(c, pDeskCredit)
	if !ok {
		return
	}
	out, err := s.App.RequestDeskCreditCode(c, bid, in.Phone, staffActor(c))
	if err == nil && !s.App.OTPDevEcho {
		out.DevCode = ""
	}
	reply(c, out, err)
}

// tableCreditGuests lists the guests at a table who ordered from their
// phone, with their store balance, for the checkout panel (§4.5).
func (s *Server) tableCreditGuests(c *gin.Context) {
	id, ok := s.sessionScope(c, pDeskCredit)
	if !ok {
		return
	}
	out, err := s.App.TableCreditGuests(c, id)
	reply(c, out, err)
}

func (s *Server) adminStoreCredits(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	l, err := s.App.AdminStoreCredits(c, id)
	reply(c, gin.H{"items": l}, err)
}

func (s *Server) adminFreezeCredit(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Frozen bool   `json:"frozen"`
		Note   string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminFreezeCredit(c, adminActor(c), id, in.Frozen, in.Note))
}

func (s *Server) adminFreezeBranchCredits(c *gin.Context) {
	id, ok := idParam(c, "bid")
	var in struct {
		Frozen bool   `json:"frozen"`
		Note   string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	n, err := s.App.AdminFreezeBranchCredits(c, adminActor(c), id, in.Frozen, in.Note)
	reply(c, gin.H{"accounts": n}, err)
}

func (s *Server) adminWalletCheck(c *gin.Context) {
	r, err := s.App.LastWalletCheck(c)
	reply(c, gin.H{"last": r}, err)
}

// myPayCode gives the signed-in customer a new balance pay code for the
// store (第三批 Q7): six digits, a minute, one use.
func (s *Server) myPayCode(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	out, err := s.App.MyPayCode(c, cu.ID, bid)
	reply(c, out, err)
}

// myAutoSpend is the signed-in customer's standing yes at the store (Q8).
func (s *Server) myAutoSpend(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	out, err := s.App.MyAutoSpend(c, cu.ID, bid)
	reply(c, out, err)
}

// setMyAutoSpend opens or closes it: only the customer opens it.
func (s *Server) setMyAutoSpend(c *gin.Context) {
	var in struct {
		On  bool  `json:"on"`
		Cap int64 `json:"cap"`
	}
	if !bind(c, &in) {
		return
	}
	cu, ok := s.me(c)
	if !ok {
		return
	}
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	out, err := s.App.SetMyAutoSpend(c, cu.ID, bid, in.On, in.Cap)
	reply(c, out, err)
}

// closeAutoSpend closes a customer's standing yes on their word: the staff
// who take orders close it, never open it.
func (s *Server) closeAutoSpend(c *gin.Context) {
	var in struct {
		Phone string `json:"phone"`
	}
	if !bind(c, &in) {
		return
	}
	bid, ok := branchScope(c, pDeskCredit)
	if !ok || !s.balanceAsked(c) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.CloseAutoSpend(c, bid, in.Phone, staffActor(c)))
}
