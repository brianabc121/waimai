package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Changing an order's details after it was placed (docs/ORDER_EDIT_DESIGN.md
// §5, §10): the order desk's panel, the change log, the rider's "seen", and
// the same for API keys.

// pEdit is who may change an order's details (Q1).
var pEdit = need(app.PermOrderEdit)

// keyMovesNoMoney: an API key without 动钱 calling the back office's own
// route changes the details without moving money (another area answers
// ZONE_CHANGE); one with it moves the order to another area as staff do,
// what the customer pays less counted against its cap for the day (§10,
// KF6, GZ13).
func keyMovesNoMoney(c *gin.Context) bool {
	oc := openCtx(c)
	return oc != nil && (oc.caller == nil || !oc.caller.Key.Money)
}

func (s *Server) orderEditWindow(c *gin.Context) {
	id, ok := s.orderScope(c, pOrderRead)
	if !ok {
		return
	}
	e, err := s.App.OrderEditWindow(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, e)
}

func (s *Server) editOrderDetails(c *gin.Context) {
	id, ok := s.orderScope(c, pEdit)
	if !ok {
		return
	}
	var in app.OrderDetailsInput
	if !bind(c, &in) {
		return
	}
	in.NoMoney = keyMovesNoMoney(c)
	o, err := s.App.EditOrderDetails(c, id, c.GetHeader("Idempotency-Key"), in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// quoteOrderDetails is what a change would do, the money of a new place
// with it (§6): nothing is kept.
func (s *Server) quoteOrderDetails(c *gin.Context) {
	id, ok := s.orderScope(c, pEdit)
	if !ok {
		return
	}
	var in app.OrderDetailsInput
	if !bind(c, &in) {
		return
	}
	in.NoMoney = keyMovesNoMoney(c)
	q, err := s.App.QuoteOrderDetails(c, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, q)
}

func (s *Server) orderChanges(c *gin.Context) {
	id, ok := s.orderScope(c, pOrderRead)
	if !ok {
		return
	}
	l, err := s.App.OrderChangeLog(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"changes": l})
}

// ---- the customer's own change and the store's answer (§7) ----

func (s *Server) customerEditWindow(c *gin.Context) {
	phone, _ := s.customerPhone(c)
	e, err := s.App.CustomerEditWindow(c, c.Param("token"), phone)
	reply(c, e, err)
}

func (s *Server) customerQuoteDetails(c *gin.Context) {
	phone, _ := s.customerPhone(c)
	var in app.CustomerDetailsInput
	if !bind(c, &in) {
		return
	}
	q, err := s.App.QuoteCustomerDetails(c, c.Param("token"), phone, in)
	if err != nil {
		fail(c, hideZones(err))
		return
	}
	c.JSON(200, q)
}

func (s *Server) customerEditDetails(c *gin.Context) {
	phone, _ := s.customerPhone(c)
	var in app.CustomerDetailsInput
	if !bind(c, &in) {
		return
	}
	r, err := s.App.CustomerEditDetails(c, c.Param("token"), phone, c.GetHeader("Idempotency-Key"), in)
	if err != nil {
		fail(c, hideZones(err))
		return
	}
	s.customerPage(c, r.Order, nil)
}

func (s *Server) customerWithdrawChange(c *gin.Context) {
	phone, _ := s.customerPhone(c)
	o, err := s.App.WithdrawChangeRequest(c, c.Param("token"), phone)
	s.customerPage(c, o, err)
}

func (s *Server) acceptChangeRequest(c *gin.Context) {
	id, ok := s.orderScope(c, pEdit)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	var in struct {
		ExpectedTotal *int64 `json:"expected_total"`
	}
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	o, err := s.App.AcceptChangeRequest(c, id, rid, in.ExpectedTotal, keyMovesNoMoney(c), staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

func (s *Server) rejectChangeRequest(c *gin.Context) {
	id, ok := s.orderScope(c, pEdit)
	if !ok {
		return
	}
	rid, ok := idParam(c, "rid")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
		Note   string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	o, err := s.App.RejectChangeRequest(c, id, rid, in.Reason, in.Note, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, forKitchen(c, o.BranchID, o))
}

// ---- the stable API (§10) ----

func (s *Server) openEditRoutes(g *gin.RouterGroup) {
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	details := map[string]any{
		"customer_name":    str("the contact's name"),
		"contact_phone":    str("the phone the rider calls; the account that ordered and its member stay. Needs the key's customer contacts"),
		"contact_wechat":   str("needs the key's customer contacts"),
		"contact_telegram": str("needs the key's customer contacts"),
		"contact_line":     str("needs the key's customer contacts"),
		"contact_whatsapp": str("needs the key's customer contacts"),
		"address_line":     str("another place, until the rider takes the order; with lat and lng where the store finds its areas on the map. Another delivery area changes the delivery fee and needs the key's 动钱 (without it 409 ZONE_CHANGE; what the customer pays less counts against the key's cap for the day, 403 API_MONEY_CAP). Needs the key's customer contacts"),
		"zone_id":          str("the delivery area, where the store picks its areas from a list; absent keeps the order's"),
		"expected_total":   map[string]any{"type": "integer", "description": "the amount to pay the quote showed; another answers 409 QUOTE_CHANGED and changes nothing"},
		"delivery_fee":     map[string]any{"type": "integer", "description": "the delivery fee you type, in cents, once the rider has set off or where the new address is outside every area (without it 422 FEE_REQUIRED); needs the key's 动钱"},
		"place_name":       str("the place the address names, leading the address line"),
		"place_id":         str("Google's id of that place"),
		"lat":              map[string]any{"type": "number"},
		"lng":              map[string]any{"type": "number"},
		"pin_source":       str("who put the pin: mine, book, store, google, paste, chat, staff, rider or compound"),
		"address_unit":     str("the unit; until delivered. Needs the key's customer contacts"),
		"address_note":     str("how to get there; until delivered. Needs the key's customer contacts"),
		"note":             str("the order's note; until it is packed"),
		"scheduled_for":    str("the time asked for, RFC 3339; \"\" as soon as possible. Until the kitchen starts"),
		"reason":           map[string]any{"type": "string", "enum": app.ChangeReasons, "description": "why: the customer's message, their call, typed wrong, or other (say it in reason_note)"},
		"reason_note":      str("why, in a word; needed for other"),
		"expected_version": map[string]any{"type": "integer", "description": "the order's version you saw; another change since answers 409 VERSION_CONFLICT. 0 or absent skips the check"},
	}
	s.openWrite(g, "POST", "/orders/:order/details", "orders",
		"Change who to reach, the address, the note or the time of an order; another delivery area moves the delivery fee with 动钱",
		pEdit, specObj(details, "reason"), s.openEditDetails)
	s.openWrite(g, "POST", "/orders/:order/details/quote", "orders",
		"What a change of the order's details would do, the money of a new place with it (area, delivery fee, amount to pay, to collect); nothing is kept",
		pEdit, specObj(details, "reason"), s.openQuoteDetails)
	s.openWrite(g, "POST", "/orders/:order/change-requests/:request/accept", "orders",
		"Say yes to the customer's request to change their order (order.change_requested), worked out on the order as it is now; one that moves money needs 动钱 and counts against the key's cap",
		pEdit, specObj(map[string]any{
			"expected_total": map[string]any{"type": "integer", "description": "the amount to pay you agree to; absent takes the one quoted to the customer, and another now answers 409 QUOTE_CHANGED with it"},
		}), s.openAcceptChangeRequest)
	s.openWrite(g, "POST", "/orders/:order/change-requests/:request/reject", "orders",
		"Say no to the customer's request to change their order; the order stays as it is, the customer is told why",
		pEdit, specObj(map[string]any{
			"reason": map[string]any{"type": "string", "enum": []string{"far", "on_way", "other"}, "description": "too far, already on the way, or other (say it in note)"},
			"note":   str("why, in a word; needed for other"),
		}, "reason"), s.openRejectChangeRequest)
	s.openHandle(g, "GET", "/orders/:order/changes", classRead, "orders",
		"What was done to the order, newest first: each change of its details with before and after, and the order's other steps",
		pOrderRead, s.openOrderChanges)
}

func (s *Server) openEditDetails(c *gin.Context) {
	id, ok := s.openOrderScope(c, pEdit)
	if !ok {
		return
	}
	var in app.OrderDetailsInput
	if !bind(c, &in) || !openContactsOK(c, in) {
		return
	}
	k := openCaller(c).Key
	// another delivery area moves money: with the key's 动钱 (§10, GZ13)
	in.NoMoney = !k.Money
	// the door holds the call to its Idempotency-Key
	if _, err := s.App.EditOrderDetails(c, id, "", in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openOrderAnswer(c, id)
}

// openContactsOK: changing the customer's contacts or address needs the
// key's customer contacts (§10); it answers the refusal itself.
func openContactsOK(c *gin.Context, in app.OrderDetailsInput) bool {
	if openCaller(c).Key.PII {
		return true
	}
	var named []string
	for _, f := range in.Fields() {
		if app.ContactField(f) {
			named = append(named, f)
		}
	}
	if len(named) > 0 {
		fail(c, app.ErrD(http.StatusForbidden, "CUSTOMER_CONTACTS_OFF",
			"changing the customer's contacts or address needs the key's customer contacts", map[string]any{"fields": named}))
		return false
	}
	return true
}

// openOrderAnswer answers a write with the order as the key reads it.
func (s *Server) openOrderAnswer(c *gin.Context, id int64) {
	k := openCaller(c).Key
	o, m, err := s.App.OpenOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	if k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "order", []int64{id})
	}
	c.JSON(200, gin.H{"data": openOrderOf(o, m, k.PII)})
}

// openQuoteDetails is what a change would do (§6, §10): nothing is kept.
func (s *Server) openQuoteDetails(c *gin.Context) {
	id, ok := s.openOrderScope(c, pEdit)
	if !ok {
		return
	}
	var in app.OrderDetailsInput
	if !bind(c, &in) || !openContactsOK(c, in) {
		return
	}
	k := openCaller(c).Key
	in.NoMoney = !k.Money
	q, err := s.App.QuoteOrderDetails(c, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	q.Changes = maskChanges(q.Changes, k.PII)
	c.JSON(200, gin.H{"data": q})
}

// openAcceptChangeRequest says yes to the customer's request (§7, GZ10):
// one that moves money needs the key's 动钱 (ZONE_CHANGE without it).
func (s *Server) openAcceptChangeRequest(c *gin.Context) {
	id, ok := s.openOrderScope(c, pEdit)
	if !ok {
		return
	}
	rid, ok := idParam(c, "request")
	if !ok {
		return
	}
	var in struct {
		ExpectedTotal *int64 `json:"expected_total"`
	}
	if !bind(c, &in) {
		return
	}
	if _, err := s.App.AcceptChangeRequest(c, id, rid, in.ExpectedTotal, !openCaller(c).Key.Money, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openOrderAnswer(c, id)
}

// openRejectChangeRequest says no to it, with why.
func (s *Server) openRejectChangeRequest(c *gin.Context) {
	id, ok := s.openOrderScope(c, pEdit)
	if !ok {
		return
	}
	rid, ok := idParam(c, "request")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
		Note   string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	if _, err := s.App.RejectChangeRequest(c, id, rid, in.Reason, in.Note, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openOrderAnswer(c, id)
}

type openChangeView struct {
	At         string            `json:"at"`
	Action     string            `json:"action"`
	By         string            `json:"by"`
	ByName     string            `json:"by_name"`
	Reason     string            `json:"reason,omitempty"`
	ReasonNote string            `json:"reason_note,omitempty"`
	Fields     []app.FieldChange `json:"fields,omitempty"`
	RiderSeen  *string           `json:"rider_seen_at,omitempty"`
}

func (s *Server) openOrderChanges(c *gin.Context) {
	id, ok := s.openOrderScope(c, pOrderRead)
	if !ok {
		return
	}
	o, _, err := s.App.OpenOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	l, err := s.App.OrderChangeLog(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	k := openCaller(c).Key
	loc := storeLoc(o.Timezone)
	out := make([]openChangeView, len(l))
	pii := false
	for i, e := range l {
		v := openChangeView{At: tfmt(loc, e.At), Action: e.Action, By: e.ByType, ByName: e.By}
		if ch := e.Change; ch != nil {
			v.Reason, v.ReasonNote, v.RiderSeen = ch.Reason, ch.ReasonNote, tfmtp(loc, ch.RiderSeenAt)
			v.Fields = maskChanges(ch.Fields, k.PII)
			for _, f := range ch.Fields {
				pii = pii || app.ContactField(f.Field)
			}
		}
		out[i] = v
	}
	if k.PII && pii {
		_ = s.App.NotePIIReads(c, k.ID, "order", []int64{id})
	}
	c.JSON(200, gin.H{"data": out})
}

// maskChanges hides the customer's contacts and address from a key without
// them, as the order's reads do: a phone shows its ends, the rest nothing.
func maskChanges(l []app.FieldChange, pii bool) []app.FieldChange {
	out := make([]app.FieldChange, len(l))
	for i, f := range l {
		if !pii && app.ContactField(f.Field) {
			if f.Field == app.FieldPhone {
				f.From, f.To = app.OpenMaskPhone(f.From), app.OpenMaskPhone(f.To)
			} else {
				f.From, f.To = "", ""
			}
			f.Masked = true
		}
		out[i] = f
	}
	return out
}
