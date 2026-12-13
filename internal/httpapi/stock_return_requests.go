package httpapi

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 店员申请退货 (docs/INVENTORY_FORM_DESIGN.md §11, Q13): someone at work
// ticked 申请退货 asks, with photos; in the back office whoever may confirm
// it (确认店员的退货申请, managers by default; or who buys) sends it back to
// the supplier, writes it off, or says no.

var pReturnConfirm = need(app.PermInventoryReturnConfirm, app.PermInventoryPurchase)

func (s *Server) returnAskRoutes(auth *gin.RouterGroup, b, w string) {
	auth.GET(b+"/stock/return-requests", s.withBranch(pReturnConfirm, s.returnAsks(false)))
	auth.POST(b+"/stock/return-requests/:id/return", s.withBranch(pReturnConfirm, s.returnAskBack))
	auth.POST(b+"/stock/return-requests/:id/waste", s.withBranch(pReturnConfirm, s.returnAskWaste))
	auth.POST(b+"/stock/return-requests/:id/reject", s.withBranch(pReturnConfirm, s.rejectReturnAsk))

	auth.GET(w+"/stock/return-requests", s.workStock("return", s.returnAsks(true)))
	auth.POST(w+"/stock/return-requests", s.workStock("return", s.askReturn))
}

func (s *Server) returnAsks(mine bool) func(*gin.Context, int64) {
	return func(c *gin.Context, bid int64) {
		v, err := s.App.ReturnAsks(c, currentUser(c), bid, mine, time.Now())
		reply(c, v, err)
	}
}

func (s *Server) askReturn(c *gin.Context, bid int64) {
	var in app.ReturnAskInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AskReturn(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), time.Now())
	reply(c, v, err)
}

func (s *Server) returnAskBack(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.AskBackInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ReturnAskBack(c, currentUser(c), bid, id, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) returnAskWaste(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.AskWasteInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ReturnAskWaste(c, currentUser(c), bid, id, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) rejectReturnAsk(c *gin.Context, bid int64) {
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
	v, err := s.App.RejectReturnAsk(c, currentUser(c), bid, id, in.Note)
	reply(c, v, err)
}
