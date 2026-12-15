package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The stable open API's order writes of batch 2 (docs/OPEN_API_DESIGN.md
// §6.2, §6.5): accept, reject, ready, hand over, cancel. Each calls the
// function the order desk's button calls, so the amounts, the stock and the
// balances move exactly as they do there; the door has already held the
// call to its Idempotency-Key.

// pReady is who may say an order is ready: whoever handles orders at the
// desk, or works the kitchen screen.
var pReady = need(app.PermOrderHandle, app.PermKitchenScreen)

func (s *Server) openWriteRoutes(g *gin.RouterGroup) {
	body := func(props map[string]any, required ...string) map[string]any {
		return map[string]any{"type": "object", "properties": props, "required": required}
	}
	ver := map[string]any{"type": "integer", "description": "the order's version you saw; another change since answers 409 VERSION_CONFLICT. 0 or absent skips the check"}
	reason := map[string]any{"type": "string", "description": "why, shown to the customer"}
	s.openWrite(g, "POST", "/orders/:order/accept", "orders", "Accept a pending order: it goes to the kitchen",
		pHandle, body(map[string]any{"expected_version": ver}), s.openAccept)
	s.openWrite(g, "POST", "/orders/:order/reject", "orders", "Reject a pending order; what it was paid from the store's balance goes back",
		pHandle, body(map[string]any{"expected_version": ver, "reason": reason}, "reason"), s.openReject)
	s.openWrite(g, "POST", "/orders/:order/ready", "orders", "Every dish is made and the order is packed in its bags",
		pReady, body(map[string]any{"bags": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 1}}), s.openReady)
	s.openWrite(g, "POST", "/orders/:order/handoff", "orders", "Handed to the rider (delivery) or picked up and paid at the counter (pickup)",
		pHandle, body(map[string]any{}), s.openHandoff)
	s.openWrite(g, "POST", "/orders/:order/cancel", "orders", "Cancel an accepted order before it left the store; what it was paid from the store's balance goes back",
		pCancel, body(map[string]any{"expected_version": ver, "reason": reason}, "reason"), s.openCancel)
}

// openWrite registers a write of the stable API with its body for the
// description.
func (s *Server) openWrite(g *gin.RouterGroup, method, path, tag, summary string, perms []string, schema map[string]any, h gin.HandlerFunc) {
	s.openHandle(g, method, path, classWrite, tag, summary, perms, h)
	key := method + " /open/v1" + path
	r := s.open.routes[key]
	r.Body = schema
	s.open.routes[key] = r
	s.open.list[len(s.open.list)-1] = r
}

type openOrderIn struct {
	ExpectedVersion int    `json:"expected_version"`
	Reason          string `json:"reason"`
	Bags            int    `json:"bags"`
}

// openOrderWrite reads the body, runs fn as the key, and answers with the
// order as the reads show it.
func (s *Server) openOrderWrite(c *gin.Context, perms []string, fn func(id int64, in openOrderIn, actor app.Actor) error) {
	id, ok := s.openOrderScope(c, perms)
	if !ok {
		return
	}
	var in openOrderIn
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	if err := fn(id, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	o, m, err := s.App.OpenOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	k := openCaller(c).Key
	if k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "order", []int64{id})
	}
	c.JSON(200, gin.H{"data": openOrderOf(o, m, k.PII)})
}

func (s *Server) openAccept(c *gin.Context) {
	s.openOrderWrite(c, pHandle, func(id int64, in openOrderIn, actor app.Actor) error {
		_, err := s.App.Accept(c, id, in.ExpectedVersion, actor)
		return err
	})
}

func (s *Server) openReject(c *gin.Context) {
	s.openOrderWrite(c, pHandle, func(id int64, in openOrderIn, actor app.Actor) error {
		_, err := s.App.Reject(c, id, in.ExpectedVersion, in.Reason, actor)
		return err
	})
}

func (s *Server) openReady(c *gin.Context) {
	s.openOrderWrite(c, pReady, func(id int64, in openOrderIn, actor app.Actor) error {
		if in.Bags == 0 {
			in.Bags = 1
		}
		_, err := s.App.ReadyAll(c, id, in.Bags, actor)
		return err
	})
}

func (s *Server) openHandoff(c *gin.Context) {
	s.openOrderWrite(c, pHandle, func(id int64, _ openOrderIn, actor app.Actor) error {
		_, err := s.App.StaffHandoff(c, id, actor)
		return err
	})
}

func (s *Server) openCancel(c *gin.Context) {
	s.openOrderWrite(c, pCancel, func(id int64, in openOrderIn, actor app.Actor) error {
		_, err := s.App.StaffCancel(c, id, in.ExpectedVersion, in.Reason, actor)
		return err
	})
}
