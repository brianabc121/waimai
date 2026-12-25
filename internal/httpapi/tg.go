package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 推广金, the money a merchant pays ahead for its ads in the mall
// (docs/MALL_ADS_DESIGN.md §9, §10, §12; the first batch). A store's page
// reads it with the bills; paying in and asking back are the owner's, as
// paying the platform's fees is. The platform confirms what arrived, writes
// what it got itself and what it sent back, and takes back what it wrote
// by mistake. A key never calls these (keyNeverParts): the first version
// has no ads in the open API.
func (s *Server) tgRoutes(auth, admin *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/tg/wallet", s.tgWallet)
	auth.POST("/merchant/branches/:bid/tg/topups", s.submitTgTopup)
	auth.POST("/merchant/branches/:bid/tg/topups/:id/withdraw", s.withdrawTgTopup)
	auth.GET("/merchant/branches/:bid/tg/topups/:id/proof", s.tgTopupProof)
	auth.POST("/merchant/branches/:bid/tg/refunds", s.askTgRefund)
	auth.POST("/merchant/branches/:bid/tg/refunds/:id/withdraw", s.withdrawTgRefund)
	admin.GET("/tg/wallets", s.adminTgWallets)
	admin.GET("/tg/topups", s.adminTgTopups)
	admin.POST("/tg/topups/:id/confirm", s.adminConfirmTgTopup)
	admin.POST("/tg/topups/:id/reject", s.adminRejectTgTopup)
	admin.POST("/tg/topups/:id/revoke", s.adminRevokeTgTopup)
	admin.GET("/tg/topups/:id/proof", s.adminTgTopupProof)
	admin.POST("/tg/merchants/:mid/receipt", s.adminTgReceipt)
	admin.GET("/tg/refunds", s.adminTgRefunds)
	admin.POST("/tg/refunds/:id/pay", s.adminPayTgRefund)
	admin.POST("/tg/refunds/:id/reject", s.adminRejectTgRefund)
	admin.POST("/tg/refunds/:id/revoke", s.adminRevokeTgRefund)
}

func (s *Server) tgWallet(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	out, err := s.App.MerchantTg(c, bid, c.Query("currency"))
	reply(c, out, err)
}

func (s *Server) submitTgTopup(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	var in app.TgTopupInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SubmitTgTopup(c, currentUser(c), bid, c.GetHeader("Idempotency-Key"), in)
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) withdrawTgTopup(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.WithdrawTgTopup(c, currentUser(c), bid, id)
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) tgTopupProof(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.TgTopupProof(c, bid, id)
	sendPhoto(c, f, err)
}

func (s *Server) askTgRefund(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	var in app.TgRefundAsk
	if !bind(c, &in) {
		return
	}
	out, err := s.App.AskTgRefund(c, currentUser(c), bid, c.GetHeader("Idempotency-Key"), in)
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) withdrawTgRefund(c *gin.Context) {
	bid, ok := branchScope(c, pOwner)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.WithdrawTgRefund(c, currentUser(c), bid, id)
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) adminTgWallets(c *gin.Context) {
	out, err := s.App.AdminTgWallets(c, c.Query("q"), queryInt(c, "merchant_id"), c.Query("currency"))
	reply(c, out, err)
}

func (s *Server) adminTgTopups(c *gin.Context) {
	out, err := s.App.AdminTgTopups(c, c.Query("status"), queryInt(c, "merchant_id"), queryInt(c, "before"))
	reply(c, out, err)
}

// tgNoteIn is the platform's reason or note on a decision.
type tgNoteIn struct {
	Note string `json:"note"`
}

func (s *Server) adminConfirmTgTopup(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Amount int64  `json:"amount"` // 0: what the merchant said
		Note   string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.ConfirmTgTopup(c, adminActor(c), id, in.Amount, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminRejectTgTopup(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RejectTgTopup(c, adminActor(c), id, in.Note)
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminRevokeTgTopup(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RevokeTgTopup(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminTgTopupProof(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.TgTopupProof(c, 0, id)
	sendPhoto(c, f, err)
}

func (s *Server) adminTgReceipt(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	var in app.TgReceiptInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RecordTgReceipt(c, adminActor(c), mid, in, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminTgRefunds(c *gin.Context) {
	out, err := s.App.AdminTgRefunds(c, c.Query("status"), queryInt(c, "merchant_id"), queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminPayTgRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.TgRefundPay
	if !bind(c, &in) {
		return
	}
	out, err := s.App.PayTgRefund(c, adminActor(c), id, in, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) adminRejectTgRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RejectTgRefund(c, adminActor(c), id, in.Note)
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) adminRevokeTgRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RevokeTgRefund(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"refund": out}, err)
}
