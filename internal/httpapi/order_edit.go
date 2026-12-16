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

// keyMovesNoMoney: an API key calling the back office's own route changes
// the details as /open/v1 does, without moving money (§10: another area
// for a key with 动钱 comes in batch 2 below).
func keyMovesNoMoney(c *gin.Context) bool { return openCtx(c) != nil }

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
	s.openWrite(g, "POST", "/orders/:order/details", "orders",
		"Change who to reach, the address within its delivery area, the note or the time of an order; nothing of the money moves",
		pEdit, specObj(map[string]any{
			"customer_name":    str("the contact's name"),
			"contact_phone":    str("the phone the rider calls; the account that ordered and its member stay. Needs the key's customer contacts"),
			"contact_wechat":   str("needs the key's customer contacts"),
			"contact_telegram": str("needs the key's customer contacts"),
			"contact_line":     str("needs the key's customer contacts"),
			"contact_whatsapp": str("needs the key's customer contacts"),
			"address_line":     str("another place in the order's delivery area, until the rider takes the order; with lat and lng where the store finds its areas on the map. Another area answers 409 ZONE_CHANGE. Needs the key's customer contacts"),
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
		}, "reason"), s.openEditDetails)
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
	if !bind(c, &in) {
		return
	}
	k := openCaller(c).Key
	if !k.PII {
		var named []string
		for _, f := range in.Fields() {
			if app.ContactField(f) {
				named = append(named, f)
			}
		}
		if len(named) > 0 {
			fail(c, app.ErrD(http.StatusForbidden, "CUSTOMER_CONTACTS_OFF",
				"changing the customer's contacts or address needs the key's customer contacts", map[string]any{"fields": named}))
			return
		}
	}
	// another delivery area moves money: not for a key yet (§10, batch 2)
	in.NoMoney = true
	// the door holds the call to its Idempotency-Key
	if _, err := s.App.EditOrderDetails(c, id, "", in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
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
