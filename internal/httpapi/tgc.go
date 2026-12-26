package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 个人推广金 (docs/LISTING_ADS_DESIGN.md §8.2, §9.2, §9.4; the second
// batch): what a person pays ahead for their 推一推. The person reads it on
// 我的推广, says what they transferred (with the photo and the account they
// paid from) and asks what is left back; the platform confirms what
// arrived, pays back to that account only and takes back what it wrote by
// mistake. Every write a button makes carries an Idempotency-Key.
func (s *Server) tgcRoutes(api, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/customer/tg/wallet", s.myTgc)
	api.POST("/customer/tg/files", w, s.addTgcProof)
	api.POST("/customer/tg/topups", w, s.submitTgcTopup)
	api.POST("/customer/tg/topups/:id/withdraw", w, s.withdrawTgcTopup)
	api.GET("/customer/tg/topups/:id/proof", s.tgcTopupProof)
	api.GET("/customer/tg/accounts/:id/qr", s.tgcAccountQR)
	api.POST("/customer/tg/refunds", w, s.askTgcRefund)
	api.POST("/customer/tg/refunds/:id/withdraw", w, s.withdrawTgcRefund)
	admin.GET("/tgc/wallets", s.adminTgcWallets)
	admin.PUT("/tgc/limits", s.adminSetTgcLimits)
	admin.GET("/tgc/topups", s.adminTgcTopups)
	admin.POST("/tgc/topups/:id/confirm", s.adminConfirmTgcTopup)
	admin.POST("/tgc/topups/:id/reject", s.adminRejectTgcTopup)
	admin.POST("/tgc/topups/:id/revoke", s.adminRevokeTgcTopup)
	admin.GET("/tgc/topups/:id/proof", s.adminTgcTopupProof)
	admin.GET("/tgc/topups/:id/payer", s.adminTgcPayer)
	admin.GET("/tgc/refunds", s.adminTgcRefunds)
	admin.POST("/tgc/refunds/:id/pay", s.adminPayTgcRefund)
	admin.POST("/tgc/refunds/:id/reject", s.adminRejectTgcRefund)
	admin.POST("/tgc/refunds/:id/revoke", s.adminRevokeTgcRefund)
}

func (s *Server) myTgc(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.MyTgc(c, cu.ID, c.Query("currency"))
		reply(c, out, err)
	}
}

// addTgcProof keeps the photo of a transfer before the top-up is sent: the
// JPEG as the body, or ?upload= when it went straight to the object store.
func (s *Server) addTgcProof(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	up, ok := incoming(c, app.UploadActor{Type: "customer", ID: cu.ID}, app.ProofMaxBytes, "the photo is larger than 600 KB")
	if !ok {
		return
	}
	id, err := s.App.AddTgcProof(c, cu.ID, up)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) submitTgcTopup(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.TgcTopupInput
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SubmitTgcTopup(c, cu.ID, c.GetHeader("Idempotency-Key"), in)
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) withdrawTgcTopup(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.WithdrawTgcTopup(c, cu.ID, id)
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) tgcTopupProof(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.TgcTopupProof(c, cu.ID, id)
	sendPhoto(c, f, err)
}

func (s *Server) tgcAccountQR(c *gin.Context) {
	if _, ok := s.me(c); !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.TgcPayAccountQR(c, id)
	sendPhoto(c, f, err)
}

func (s *Server) askTgcRefund(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.TgcRefundAsk
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.AskTgcRefund(c, cu.ID, c.GetHeader("Idempotency-Key"), in)
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) withdrawTgcRefund(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.WithdrawTgcRefund(c, cu.ID, id)
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) adminTgcWallets(c *gin.Context) {
	out, err := s.App.AdminTgcWallets(c, c.Query("q"), queryInt(c, "customer_id"), c.Query("currency"))
	reply(c, out, err)
}

func (s *Server) adminSetTgcLimits(c *gin.Context) {
	var in app.TgcLimits
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SetTgcLimits(c, adminActor(c), in)
	reply(c, gin.H{"limits": out}, err)
}

func (s *Server) adminTgcTopups(c *gin.Context) {
	out, err := s.App.AdminTgcTopups(c, c.Query("status"), queryInt(c, "customer_id"), queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminConfirmTgcTopup(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Amount int64  `json:"amount"` // 0: what the person said
		Note   string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.ConfirmTgcTopup(c, adminActor(c), id, in.Amount, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminRejectTgcTopup(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RejectTgcTopup(c, adminActor(c), id, in.Note)
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminRevokeTgcTopup(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RevokeTgcTopup(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"topup": out}, err)
}

func (s *Server) adminTgcTopupProof(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.TgcTopupProof(c, 0, id)
	sendPhoto(c, f, err)
}

// adminTgcPayer opens the whole account a top-up was sent from, to pay
// back to it; each look is in the platform's log.
func (s *Server) adminTgcPayer(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	out, err := s.App.AdminTgcPayer(c, adminActor(c), id)
	reply(c, out, err)
}

func (s *Server) adminTgcRefunds(c *gin.Context) {
	out, err := s.App.AdminTgcRefunds(c, c.Query("status"), queryInt(c, "customer_id"), queryInt(c, "before"))
	reply(c, out, err)
}

func (s *Server) adminPayTgcRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.TgRefundPay
	if !bind(c, &in) {
		return
	}
	out, err := s.App.PayTgcRefund(c, adminActor(c), id, in, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) adminRejectTgcRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RejectTgcRefund(c, adminActor(c), id, in.Note)
	reply(c, gin.H{"refund": out}, err)
}

func (s *Server) adminRevokeTgcRefund(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in tgNoteIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RevokeTgcRefund(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"refund": out}, err)
}
