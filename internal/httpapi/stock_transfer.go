package httpapi

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Transfers between the stores of one merchant (调拨 DB-,
// docs/INVENTORY_DESIGN.md §12) and 全部门店 (§17).
func (s *Server) transferRoutes(auth *gin.RouterGroup, b, w string) {
	auth.GET(b+"/stock/transfers", s.withBranch(pInvDaily, s.stockTransfers))
	auth.GET(b+"/stock/transfers/:id", s.withBranch(pInvDaily, s.stockTransfer))
	auth.POST(b+"/stock/transfers", s.withBranch(pInvManage, s.sendTransfer))
	auth.POST(b+"/stock/transfers/:id/receive", s.withBranch(pInvDaily, s.receiveTransfer))
	auth.POST(b+"/stock/transfers/:id/back", s.withBranch(pInvManage, s.callBackTransfer))
	// what came short: the sending store agrees or not, the head office decides
	auth.POST(b+"/stock/transfers/:id/loss", s.withBranch(pInvManage, s.answerTransferLoss))
	auth.POST(b+"/stock/transfers/:id/loss-decide", s.withBranch(pInvDaily, s.decideTransferLoss))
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

func (s *Server) answerTransferLoss(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.TransferLossAnswer
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AnswerTransferLoss(c, currentUser(c), bid, id, in, staffActor(c))
	reply(c, v, err)
}

func (s *Server) decideTransferLoss(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		By string `json:"by"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.DecideTransferLoss(c, currentUser(c), bid, id, in.By, staffActor(c))
	reply(c, v, err)
}

func (s *Server) stockStores(c *gin.Context, bid int64) {
	v, err := s.App.StockStores(c, currentUser(c), bid, c.Query("period"), time.Now())
	reply(c, v, err)
}
