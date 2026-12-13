package httpapi

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Transfers and requests between the stores of one merchant (调拨 DB-,
// 要货 YH-, docs/INVENTORY_DESIGN.md §12) and 全部门店 (§17).
func (s *Server) transferRoutes(auth *gin.RouterGroup, b, w string) {
	auth.GET(b+"/stock/transfers", s.withBranch(pInvDaily, s.stockTransfers))
	auth.GET(b+"/stock/transfers/:id", s.withBranch(pInvDaily, s.stockTransfer))
	auth.POST(b+"/stock/transfers", s.withBranch(pInvManage, s.sendTransfer))
	auth.POST(b+"/stock/transfers/:id/receive", s.withBranch(pInvDaily, s.receiveTransfer))
	auth.POST(b+"/stock/transfers/:id/back", s.withBranch(pInvManage, s.callBackTransfer))
	auth.POST(b+"/stock/requests", s.withBranch(pInvManage, s.askGoods))
	auth.POST(b+"/stock/requests/:id/close", s.withBranch(pInvManage, s.closeRequest))
	auth.GET(b+"/stock/stores", s.withBranch(pInvDaily, s.stockStores))
	// the workbench takes in what another store sent
	auth.GET(w+"/stock/transfers", s.workStock("receive", s.transfersToTake))
	auth.POST(w+"/stock/transfers/:id/receive", s.workStock("receive", s.receiveTransfer))
}

func (s *Server) stockTransfers(c *gin.Context, bid int64) {
	v, err := s.App.StockTransfers(c, currentUser(c), bid)
	reply(c, v, err)
}

func (s *Server) stockTransfer(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.TransferOne(c, currentUser(c), bid, id)
	reply(c, v, err)
}

func (s *Server) transfersToTake(c *gin.Context, bid int64) {
	v, err := s.App.TransfersToTake(c, currentUser(c), bid)
	reply(c, gin.H{"docs": v}, err)
}

func (s *Server) sendTransfer(c *gin.Context, bid int64) {
	var in app.TransferInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SendTransfer(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) receiveTransfer(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.TransferReceiveInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ReceiveTransfer(c, currentUser(c), bid, id, in, staffActor(c))
	reply(c, v, err)
}

func (s *Server) callBackTransfer(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.CallBackTransfer(c, currentUser(c), bid, id, staffActor(c))
	reply(c, v, err)
}

func (s *Server) askGoods(c *gin.Context, bid int64) {
	var in app.GoodsRequestInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AskGoods(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) closeRequest(c *gin.Context, bid int64) {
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
	v, err := s.App.CloseRequest(c, currentUser(c), bid, id, in.Note, staffActor(c))
	reply(c, v, err)
}

func (s *Server) stockStores(c *gin.Context, bid int64) {
	v, err := s.App.StockStores(c, currentUser(c), bid, c.Query("period"), time.Now())
	reply(c, v, err)
}
