package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The stable open API's money writes, batch 4 (docs/OPEN_API_DESIGN.md
// §6.6, rule KF6): refunds by dish or of the whole order (to the store
// balance too), voids, the discount at checkout, the platform's charges and
// what it took back, and a table's checkout. Each calls the function the
// back office's button calls, so the amount is the one the pricing engine
// and the void rules work out; the caller only says what it saw (expect,
// expect_total, expected_version) and gets 409 when it is not so any more.
// Each needs the key's 动钱 switch and counts against its daily cap
// (app.keyMoneyMove): over it, 403 API_MONEY_CAP and nothing stays. A table's
// checkout without a discount takes the guests' payment and needs only
// table.use.

// pDiscount is giving a discount at checkout.
var pDiscount = need(app.PermCheckoutDiscount)

func (s *Server) openMoneyRoutes(g *gin.RouterGroup) {
	obj := func(props map[string]any, required ...string) map[string]any {
		return specObj(props, required...)
	}
	str := map[string]any{"type": "string"}
	integer := map[string]any{"type": "integer"}
	ver := map[string]any{"type": "integer", "description": "the order's version you saw (GET /orders/{order}); another change since answers 409 VERSION_CONFLICT"}
	kind := map[string]any{"type": "string", "enum": []string{"store", "customer"},
		"description": "whose fault: store (the promotion stays) or customer (it is worked out again on what is left); default store"}
	lines := map[string]any{"type": "array", "items": obj(map[string]any{"line_id": str, "qty": integer}, "line_id", "qty")}
	adjust := map[string]any{"percent_bp": map[string]any{"type": "integer", "description": "the share off what the goods still cost, in hundredths of a percent (1000 = 10% off)"},
		"mode":   map[string]any{"type": "string", "enum": []string{"", "round", "set_total"}, "description": "round: take amount off what is to pay; set_total: the amount to pay is amount"},
		"amount": integer, "reason": str}
	refund := map[string]any{"lines": lines, "reason_kind": kind,
		"amount":    map[string]any{"type": "integer", "description": "less than suggested; absent: the suggested amount"},
		"to_credit": map[string]any{"type": "boolean", "description": "into the customer's store balance (needs wallet.refund and consent)"}}

	s.openMoneyWrite(g, "POST", "/orders/:order/refunds/quote", "Work out a refund by dish: what the lines come to and how it splits; nothing is refunded",
		pOrderView, obj(refund, "lines"), s.openRefundQuote)
	full := map[string]any{"expect": map[string]any{"type": "integer", "description": "the amount you expect to give back; another amount answers 409 QUOTE_CHANGED"},
		"reason": str, "pay_type": map[string]any{"type": "string", "enum": []string{"cash", "transfer", "online", "other"},
			"description": "how the money went back; not with to_credit"},
		"method":  map[string]any{"type": "string", "description": "the way as the store names it (GCash, 现金); default the pay_type"},
		"consent": map[string]any{"type": "string", "enum": []string{"in_person", "phone", "chat"}, "description": "how the customer agreed to a store balance (to_credit)"}}
	for k, v := range refund {
		full[k] = v
	}
	s.openMoneyWrite(g, "POST", "/orders/:order/refunds", "Refund lines (or every line: the whole order) once the customer has the goods, back the way they paid or into their store balance",
		pAftersale, obj(full, "lines", "expect", "reason"), s.openRefund)
	void := map[string]any{"qty": map[string]any{"type": "integer", "description": "how many; absent or 0: the whole line"},
		"reason": str, "reason_kind": kind, "expected_version": ver}
	s.openMoneyWrite(g, "POST", "/orders/:order/lines/:line/void/quote", "Work out taking goods off an order before the customer has them; nothing changes",
		need(app.PermOrderHandle, app.PermTableUse), obj(void), s.openVoidQuote)
	s.openMoneyWrite(g, "POST", "/orders/:order/lines/:line/void", "Take goods off an order before the customer has them (退货): the order is priced again",
		need(app.PermOrderHandle, app.PermTableUse), obj(void, "reason", "expected_version"), s.openVoid)
	s.openMoneyWrite(g, "POST", "/orders/:order/checkout-discount/quote", "Price a delivery or pickup order with a discount at checkout; nothing changes",
		pOrderView, obj(adjust), s.openDiscountQuote)
	set := map[string]any{"expected_version": ver,
		"expect_total": map[string]any{"type": "integer", "description": "the amount to pay you expect with the discount; another answers 409 QUOTE_CHANGED"}}
	for k, v := range adjust {
		set[k] = v
	}
	s.openMoneyWrite(g, "PUT", "/orders/:order/checkout-discount", "Give, change or take away a delivery or pickup order's discount at checkout (打折、抹零、改实收): before it leaves the store, "+
		"a delivery also on its way until delivered (with a reason, only lower; 409 COLLECTED once the rider took money at the door, AMOUNT_UP)",
		pDiscount, obj(set, "expect_total"), s.openSetDiscount)
	charge := obj(map[string]any{"amount": integer, "reason": str}, "amount", "reason")
	s.openMoneyWrite(g, "POST", "/orders/:order/platform-fees", "Record another charge of the platform on its order (advertising, packaging)",
		pPlatform, charge, s.openPlatformFee)
	s.openMoneyWrite(g, "POST", "/orders/:order/platform-deductions", "Record money the platform took back from the store for its order",
		pPlatform, charge, s.openPlatformDeduction)
	s.openWrite(g, "POST", "/table-sessions/:session/checkout", "dine_in", "The guests paid: close the table's bill; a discount at checkout (adjust) moves money and needs 动钱 and checkout.discount",
		pTable, obj(map[string]any{"expected_manifest_version": map[string]any{"type": "integer", "description": "the bill's order manifest_version you saw: goods added or taken off since answer 409"},
			"expected_total":  map[string]any{"type": "integer", "description": "the amount to pay you saw, with the discount; another answers 409 VERSION_CONFLICT"},
			"amount_received": integer, "pay_type": map[string]any{"type": "string", "enum": []string{"cash", "card", "online"}},
			"pay_channel_id": str, "note": str, "adjust": obj(adjust)}, "expected_manifest_version", "expected_total", "pay_type"), s.openCheckout)
}

// openMoneyWrite registers a write that moves money (§6.6).
func (s *Server) openMoneyWrite(g *gin.RouterGroup, method, path, summary string, perms []string, schema map[string]any, h gin.HandlerFunc) {
	s.openWrite(g, method, path, "money", summary, perms, schema, h)
	key := method + " /open/v1" + path
	r := s.open.routes[key]
	r.Money = true
	s.open.routes[key] = r
	s.open.list[len(s.open.list)-1] = r
}

// openMoneyOK: a write that moves money needs the key's 动钱 (§6.6).
func openMoneyOK(c *gin.Context) bool {
	if openCaller(c).Key.Money {
		return true
	}
	fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "this moves money: the owner turns on 动钱 on the key",
		map[string]any{"why": keyMoneyOff}))
	return false
}

// ---- refunds ----

type openRefundIn struct {
	Lines []struct {
		LineID int64 `json:"line_id"`
		Qty    int   `json:"qty"`
	} `json:"lines"`
	ReasonKind string `json:"reason_kind"`
	Amount     *int64 `json:"amount"`
	ToCredit   bool   `json:"to_credit"`
	Expect     *int64 `json:"expect"`
	Reason     string `json:"reason"`
	PayType    string `json:"pay_type"`
	Method     string `json:"method"`
	Consent    string `json:"consent"`
}

func (in openRefundIn) app(dry bool) app.RefundInput {
	out := app.RefundInput{ReasonKind: in.ReasonKind, Amount: in.Amount, ToCredit: in.ToCredit, Dry: dry,
		Expect: in.Expect, Reason: in.Reason, PayType: in.PayType, Method: in.Method, Consent: in.Consent}
	for _, l := range in.Lines {
		out.Lines = append(out.Lines, struct {
			ItemID int64 `json:"item_id"`
			Qty    int   `json:"qty"`
		}{l.LineID, l.Qty})
	}
	if !in.ToCredit && out.Method == "" {
		out.Method = in.PayType
	}
	return out
}

type openRefundLine struct {
	LineID string `json:"line_id"`
	Name   string `json:"name"`
	Qty    int    `json:"qty"`
	Amount int64  `json:"amount"`
}

// openRefundQuoteView is a refund worked out, or made (ID set).
type openRefundQuoteView struct {
	ID         string           `json:"id,omitempty"`
	Currency   string           `json:"currency"`
	Lines      []openRefundLine `json:"lines"`
	Goods      int64            `json:"goods"`
	Suggested  int64            `json:"suggested"`
	Left       int64            `json:"left"`
	Received   int64            `json:"received"`
	CashPart   int64            `json:"cash_part"`
	CreditPart int64            `json:"balance_part"`
	StoredPart int64            `json:"stored_part"`
	CanCredit  bool             `json:"can_credit"`
}

func openRefundOf(q *app.RefundQuote, cur string) openRefundQuoteView {
	v := openRefundQuoteView{Currency: cur, Lines: []openRefundLine{}, Goods: q.Dishes, Suggested: q.Suggested, Left: q.Left,
		Received: q.Received, CashPart: q.CashPart, CreditPart: q.CreditPart, StoredPart: q.StoredPart, CanCredit: q.CanCredit}
	if q.RefundID != 0 {
		v.ID = sid(q.RefundID)
	}
	for _, l := range q.Lines {
		v.Lines = append(v.Lines, openRefundLine{LineID: sid(l.ItemID), Name: l.Name, Qty: l.Qty, Amount: l.Amount})
	}
	return v
}

func (s *Server) openRefundQuote(c *gin.Context) {
	id, ok := s.openOrderScope(c, pOrderView)
	var in openRefundIn
	if !ok || !openMoneyOK(c) || !bind(c, &in) {
		return
	}
	q, _, err := s.App.Refund(c, id, in.app(true), staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	bid, _ := c.Get("open_branch")
	c.JSON(200, gin.H{"data": openRefundOf(q, s.storeCurrency(c, bid.(int64)))})
}

func (s *Server) openRefund(c *gin.Context) {
	var in openRefundIn
	if !bind(c, &in) {
		return
	}
	perms := pAftersale
	if in.ToCredit {
		perms = pWalletRefund
	}
	id, ok := s.openOrderScope(c, perms)
	if !ok || !openMoneyOK(c) {
		return
	}
	switch {
	case in.Expect == nil:
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "say the amount you expect to give back",
			map[string]any{"field": "expect"}))
		return
	case !in.ToCredit && in.PayType == "":
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "say how the money went back: cash, transfer, online or other",
			map[string]any{"field": "pay_type"}))
		return
	}
	r := in.app(false)
	r.IdemKey = openAppIdem(c)
	q, o, err := s.App.Refund(c, id, r, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	s.openMoneyBack(c, id, gin.H{"refund": openRefundOf(q, o.Currency)})
}

// openMoneyBack answers a money write with what it did and the order as
// GET /orders/{id} shows it.
func (s *Server) openMoneyBack(c *gin.Context, id int64, out gin.H) {
	o, m, err := s.App.OpenOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	k := openCaller(c).Key
	if k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "order", []int64{id})
	}
	out["order"] = openOrderOf(o, m, k.PII)
	c.JSON(http.StatusCreated, gin.H{"data": out})
}

// ---- voids ----

// openLineScope reads :order and :line, checks the line is the order's and
// says whether the key may void goods the kitchen already made (order.void;
// a key brings no manager's code).
func (s *Server) openLineScope(c *gin.Context) (orderID, lineID int64, canMade, ok bool) {
	orderID, ok = s.openOrderScope(c, need(app.PermOrderHandle, app.PermTableUse))
	if !ok {
		return 0, 0, false, false
	}
	lineID, err := strconv.ParseInt(c.Param("line"), 10, 64)
	var of, bid int64
	if err == nil {
		of, bid, err = s.App.ItemOrder(c, lineID)
	}
	if err != nil || of != orderID {
		fail(c, app.ErrNotFound)
		return 0, 0, false, false
	}
	// a table's goods are the table's people's, the rest the order desk's
	dine, err := s.App.ItemDineIn(c, lineID)
	if err != nil {
		fail(c, err)
		return 0, 0, false, false
	}
	base := pHandle
	if dine {
		base = pTable
	}
	if err := s.openPerm(c, bid, base); err != nil {
		fail(c, err)
		return 0, 0, false, false
	}
	if !openMoneyOK(c) {
		return 0, 0, false, false
	}
	return orderID, lineID, permError(c, bid, pVoid) == nil, true
}

type openVoidView struct {
	Name      string `json:"name"`
	Qty       int    `json:"qty"`
	Currency  string `json:"currency"`
	Amount    int64  `json:"amount"`
	Less      int64  `json:"less"`
	WasStatus string `json:"was_status"`
	Wasted    bool   `json:"wasted"`
	// NeedsVoidPermission: the kitchen made it already; only a key with
	// order.void may take it off
	NeedsVoidPermission bool        `json:"needs_void_permission"`
	PromotionDown       bool        `json:"promotion_down"`
	Before              openAmounts `json:"before"`
	After               openAmounts `json:"after"`
}

func openVoidOf(q *app.VoidQuote, cur string) openVoidView {
	return openVoidView{Name: q.Name, Qty: q.Qty, Currency: cur, Amount: q.Amount, Less: q.Less, WasStatus: q.WasStatus,
		Wasted: q.Wasted, NeedsVoidPermission: q.NeedsApproval, PromotionDown: q.PromoDown,
		Before: openAmountsOf(q.Before, cur), After: openAmountsOf(q.After, cur)}
}

func (s *Server) openVoidQuote(c *gin.Context) {
	_, line, canMade, ok := s.openLineScope(c)
	var in app.VoidInput
	if !ok || (c.Request.ContentLength != 0 && !bind(c, &in)) {
		return
	}
	q, err := s.App.QuoteVoid(c, line, in, canMade)
	if err != nil {
		fail(c, err)
		return
	}
	bid, _ := c.Get("open_branch")
	c.JSON(200, gin.H{"data": openVoidOf(q, s.storeCurrency(c, bid.(int64)))})
}

func (s *Server) openVoid(c *gin.Context) {
	id, line, canMade, ok := s.openLineScope(c)
	var in app.VoidInput
	if !ok || !bind(c, &in) {
		return
	}
	if in.ExpectedVersion <= 0 {
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "say the order's version you saw",
			map[string]any{"field": "expected_version"}))
		return
	}
	r, err := s.App.VoidLine(c, line, in, staffActor(c), canMade)
	if err != nil {
		fail(c, err)
		return
	}
	s.openMoneyBack(c, id, gin.H{"void": openVoidOf(r.Quote, r.Order.Currency)})
}

// ---- the discount at checkout ----

func (s *Server) openDiscountQuote(c *gin.Context) {
	id, ok := s.openOrderScope(c, pOrderView)
	var in app.Adjust
	if !ok || !openMoneyOK(c) || !bind(c, &in) {
		return
	}
	t, err := s.App.PreviewOrderAdjust(c, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	bid, _ := c.Get("open_branch")
	c.JSON(200, gin.H{"data": openAmountsOf(t.Totals, s.storeCurrency(c, bid.(int64)))})
}

func (s *Server) openSetDiscount(c *gin.Context) {
	id, ok := s.openOrderScope(c, pHandle)
	if !ok {
		return
	}
	bid, _ := c.Get("open_branch")
	if err := s.openPerm(c, bid.(int64), pDiscount); err != nil {
		fail(c, err)
		return
	}
	var in struct {
		app.Adjust
		ExpectedVersion int    `json:"expected_version"`
		ExpectTotal     *int64 `json:"expect_total"`
	}
	if !openMoneyOK(c) || !bind(c, &in) {
		return
	}
	if in.ExpectTotal == nil {
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "say the amount to pay you expect",
			map[string]any{"field": "expect_total"}))
		return
	}
	if _, err := s.App.SetOrderAdjustExpect(c, id, in.ExpectedVersion, in.Adjust, in.ExpectTotal, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openOrderBack(c, id, http.StatusOK)
}

// ---- the platform's charges ----

type openChargeIn struct {
	Amount *int64 `json:"amount"`
	Reason string `json:"reason"`
}

func (s *Server) openCharge(c *gin.Context, fn func(id, amount int64, reason, key string, actor app.Actor) error) {
	id, ok := s.openOrderScope(c, pPlatform)
	var in openChargeIn
	if !ok || !openMoneyOK(c) || !bind(c, &in) {
		return
	}
	if in.Amount == nil {
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "amount is required", map[string]any{"field": "amount"}))
		return
	}
	if err := fn(id, *in.Amount, strings.TrimSpace(in.Reason), openAppIdem(c), staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openOrderBack(c, id, http.StatusCreated)
}

func (s *Server) openPlatformFee(c *gin.Context) {
	s.openCharge(c, func(id, amount int64, reason, key string, actor app.Actor) error {
		_, err := s.App.AddPlatformFee(c, id, amount, reason, key, actor)
		return err
	})
}

func (s *Server) openPlatformDeduction(c *gin.Context) {
	s.openCharge(c, func(id, amount int64, reason, key string, actor app.Actor) error {
		_, err := s.App.RecordPlatformDeduction(c, id, amount, reason, key, actor)
		return err
	})
}

// ---- a table's checkout ----

func (s *Server) openCheckout(c *gin.Context) {
	id, ok := s.openSittingScope(c, pTable)
	var in app.CloseInput
	if !ok || !bind(c, &in) {
		return
	}
	switch {
	case in.ExpectedManifest <= 0:
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "say the bill's manifest_version you saw",
			map[string]any{"field": "expected_manifest_version"}))
		return
	case in.ExpectedTotal == nil:
		fail(c, app.ErrD(http.StatusUnprocessableEntity, "VALIDATION", "say the amount to pay you saw",
			map[string]any{"field": "expected_total"}))
		return
	}
	if in.Adjust != nil && (in.Adjust.PercentBP != 0 || in.Adjust.Mode != "") {
		bid, _ := c.Get("open_branch")
		if err := s.openPerm(c, bid.(int64), pDiscount); err != nil {
			fail(c, err)
			return
		}
		if !openMoneyOK(c) {
			return
		}
	}
	if _, err := s.App.CloseTable(c, id, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openBillBack(c, id, false)
}
