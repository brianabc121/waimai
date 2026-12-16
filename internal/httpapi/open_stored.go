package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The stable open API's stored value, batch 4 下 (docs/OPEN_API_DESIGN.md
// §6.6, rule KF6, sample KF-B1): a top-up started for a customer by phone
// (the customer gets a texted code and reads it out, as at the counter),
// confirmed once the money is taken, undone the same day, and stored value
// paid back. Each calls the back office's function; the money taken in or
// paid out counts against the key's daily cap. A key brings no approval:
// a top-up above the store's line needs stored.cashout ticked on the key,
// a payback above the owner's line is held by the cap alone.

func (s *Server) openStoredRoutes(g *gin.RouterGroup) {
	obj := func(props map[string]any, required ...string) map[string]any {
		return specObj(props, required...)
	}
	str := map[string]any{"type": "string"}
	s.openHandle(g, "GET", "/stores/:store/topups", classRead, "money", "Top-ups waiting to be paid (status=pending, or code= the customer's own code) or paid lately",
		need(app.PermStoredTopup, app.PermWalletView), s.openTopups)
	s.openMoneyWrite(g, "POST", "/stores/:store/topups", "Start a top-up for a customer by phone: they get a texted code to read out; nothing is paid yet",
		pStoredTopup, obj(map[string]any{"phone": str, "tier_id": str,
			"amount":   map[string]any{"type": "integer", "description": "a sum of your own when the offer takes one (no tier)"},
			"brand_id": str}, "phone"), s.openStartTopup)
	s.openMoneyWrite(g, "POST", "/stores/:store/topups/:topup/confirm", "The money was taken: book the top-up into the customer's stored value",
		pStoredTopup, obj(map[string]any{"pay_type": map[string]any{"type": "string", "enum": []string{"cash", "card", "online", "transfer", "other"}},
			"pay_channel_id": str,
			"verify": obj(map[string]any{"id": str, "code": map[string]any{"type": "string", "description": "the code the customer read out"}},
				"id", "code")}, "pay_type"), s.openConfirmTopup)
	s.openMoneyWrite(g, "POST", "/stores/:store/topups/:topup/revoke", "Undo a top-up paid today of which nothing was spent: the money goes back out",
		pStoredCashout, obj(map[string]any{"note": str}), s.openRevokeTopup)
	s.openHandle(g, "GET", "/stores/:store/customers/:customer/stored-cashout", classRead, "money", "Work out paying a customer's stored value back (reason=customer or store); nothing is paid",
		pStoredCashout, s.openCashoutQuote)
	s.openMoneyWrite(g, "POST", "/stores/:store/customers/:customer/stored-cashout", "Pay a customer's stored value back: what is left of the principal (less the bonus used, for the customer's own reasons)",
		pStoredCashout, obj(map[string]any{"reason": map[string]any{"type": "string", "enum": []string{"customer", "store"}},
			"expect":   map[string]any{"type": "integer", "description": "the amount you expect to pay back; another answers 409 STORED_CHANGED"},
			"pay_type": map[string]any{"type": "string", "enum": []string{"cash", "transfer", "online", "other"}},
			"consent":  map[string]any{"type": "string", "enum": []string{"in_person", "phone", "chat"}},
			"note":     str}, "reason", "expect", "pay_type", "consent"), s.openCashout)
}

type openTopupView struct {
	ID         string  `json:"id"`
	StoreID    string  `json:"store_id"`
	CustomerID string  `json:"customer_id"`
	Phone      string  `json:"phone"`
	Currency   string  `json:"currency"`
	Pay        int64   `json:"pay"`
	Bonus      int64   `json:"bonus"`
	CouponQty  int     `json:"coupon_qty"`
	Source     string  `json:"source"`
	Status     string  `json:"status"`
	PayType    string  `json:"pay_type"`
	ExpiresAt  string  `json:"expires_at"`
	PaidAt     *string `json:"paid_at"`
	RevokedAt  *string `json:"revoked_at"`
	CreatedAt  string  `json:"created_at"`
	Revocable  bool    `json:"revocable"`
	VerifyID   string  `json:"verify_id,omitempty"`
	DevCode    string  `json:"dev_code,omitempty"`
	CodeSentTo string  `json:"code_sent_to,omitempty"`
}

func openTopupOf(t *app.Topup, loc *time.Location, pii bool) openTopupView {
	v := openTopupView{ID: sid(t.ID), StoreID: sid(t.BranchID), CustomerID: sid(t.CustomerID), Phone: app.OpenMaskPhone(t.Phone),
		Currency: t.Currency, Pay: t.Pay, Bonus: t.Bonus, CouponQty: t.CouponQty, Source: t.Source, Status: t.Status,
		PayType: t.PayType, ExpiresAt: tfmt(loc, t.ExpiresAt), PaidAt: tfmtp(loc, t.PaidAt), RevokedAt: tfmtp(loc, t.RevokedAt),
		CreatedAt: tfmt(loc, t.CreatedAt), Revocable: t.Revocable}
	if pii {
		v.Phone = t.Phone
	}
	return v
}

func (s *Server) openTopups(c *gin.Context) {
	bid, ok := s.openStoreScope(c, need(app.PermStoredTopup, app.PermWalletView))
	if !ok {
		return
	}
	l, err := s.App.BranchTopups(c, bid, c.Query("status"), c.Query("code"))
	if err != nil {
		fail(c, err)
		return
	}
	loc, pii := storeLoc(s.branchTZ(c, bid)), openCaller(c).Key.PII
	out := make([]openTopupView, 0, len(l))
	ids := []int64{}
	for i := range l {
		out = append(out, openTopupOf(&l[i], loc, pii))
		ids = append(ids, l[i].CustomerID)
	}
	if pii {
		s.notedCustomers(c, ids...)
	}
	c.JSON(200, gin.H{"data": out})
}

// notedCustomers leaves the trace of a key with the customers' contacts
// reading their numbers whole (§6.7, Q5; review a8647ba C2-4): one row a
// customer a day.
func (s *Server) notedCustomers(c *gin.Context, ids ...int64) {
	if k := openCaller(c).Key; k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "customer", ids)
	}
}

// openTopupParam is :topup of the store.
func openTopupParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("topup"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, app.ErrNotFound)
		return 0, false
	}
	return id, true
}

func (s *Server) openStartTopup(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pStoredTopup)
	var in app.TopupInput
	if !ok || !openMoneyOK(c) || !bind(c, &in) {
		return
	}
	r, err := s.App.StartStaffTopup(c, bid, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	// the number is the caller's own, sent with the call: nothing new read
	v := openTopupOf(r.Topup, storeLoc(s.branchTZ(c, bid)), openCaller(c).Key.PII)
	v.VerifyID, v.CodeSentTo = sid(r.Verify.ID), r.Verify.Phone
	if s.App.OTPDevEcho {
		v.DevCode = r.Verify.DevCode
	}
	c.JSON(http.StatusCreated, gin.H{"data": v})
}

func (s *Server) openConfirmTopup(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pStoredTopup)
	if !ok || !openMoneyOK(c) {
		return
	}
	id, ok := openTopupParam(c)
	var in app.TopupConfirm
	if !ok || !bind(c, &in) {
		return
	}
	in.IdemKey = openAppIdem(c)
	t, err := s.App.ConfirmTopup(c, bid, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	s.notedCustomers(c, t.CustomerID)
	c.JSON(200, gin.H{"data": openTopupOf(t, storeLoc(s.branchTZ(c, bid)), openCaller(c).Key.PII)})
}

func (s *Server) openRevokeTopup(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pStoredCashout)
	if !ok || !openMoneyOK(c) {
		return
	}
	id, ok := openTopupParam(c)
	var in struct {
		Note string `json:"note"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if err := s.App.RevokeTopupKeyed(c, bid, id, in.Note, openAppIdem(c), staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	t, err := s.App.BranchTopup(c, bid, id)
	if err != nil {
		fail(c, err)
		return
	}
	s.notedCustomers(c, t.CustomerID)
	c.JSON(200, gin.H{"data": openTopupOf(t, storeLoc(s.branchTZ(c, bid)), openCaller(c).Key.PII)})
}

type openCashoutView struct {
	ID         string `json:"id,omitempty"`
	CustomerID string `json:"customer_id"`
	Currency   string `json:"currency"`
	Reason     string `json:"reason"`
	ToppedUp   int64  `json:"topped_up"`
	BonusGiven int64  `json:"bonus_given"`
	Principal  int64  `json:"principal"`
	Bonus      int64  `json:"bonus"`
	BonusUsed  int64  `json:"bonus_used"`
	Clawback   int64  `json:"clawback"`
	PaidOut    int64  `json:"paid_out"`
}

func openCashoutOf(q *app.CashoutQuote) openCashoutView {
	v := openCashoutView{CustomerID: sid(q.CustomerID), Currency: q.Currency, Reason: q.Reason, ToppedUp: q.ToppedUp,
		BonusGiven: q.BonusGiven, Principal: q.Principal, Bonus: q.Bonus, BonusUsed: q.BonusUsed, Clawback: q.Clawback, PaidOut: q.PaidOut}
	if q.CashoutID != 0 {
		v.ID = sid(q.CashoutID)
	}
	return v
}

// openCustomerParam is :customer; a customer who holds no stored value at
// the store is not shown (who else is a customer is not the key's).
func (s *Server) openCustomerParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("customer"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, app.ErrNotFound)
		return 0, false
	}
	return id, true
}

func (s *Server) openCashoutQuote(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pStoredCashout)
	if !ok {
		return
	}
	cust, ok := s.openCustomerParam(c)
	if !ok {
		return
	}
	q, err := s.App.StoredCashoutQuote(c, bid, cust, c.DefaultQuery("reason", "customer"))
	if err == nil && q.Principal+q.Bonus == 0 {
		err = app.Err(http.StatusConflict, "STORED_NONE", "the customer holds no stored value here")
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": openCashoutOf(q)})
}

func (s *Server) openCashout(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pStoredCashout)
	if !ok || !openMoneyOK(c) {
		return
	}
	cust, ok := s.openCustomerParam(c)
	var in app.CashoutInput
	if !ok || !bind(c, &in) {
		return
	}
	if in.Expect == nil {
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "say the amount you expect to pay back",
			map[string]any{"field": "expect"}))
		return
	}
	in.IdemKey = openAppIdem(c)
	q, err := s.App.StoredCashout(c, bid, cust, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": openCashoutOf(q)})
}
