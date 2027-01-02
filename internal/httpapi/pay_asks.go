package httpapi

import (
	"strconv"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// 让 TA 帮忙付款 (docs/PAY_FOR_ME_DESIGN.md §4–§6, §11): what the one who
// placed an order does, under the order's link; what their friend does, under
// the request's. Anyone with that link sees who asks, for what and how much;
// everything else needs them signed in.

// payAskRoutes are the customers' side of it.
func (s *Server) payAskRoutes(api *gin.RouterGroup) {
	o := "/customer/orders/:token/pay-ask"
	// as the signed-in customer, with the order's page for an answer
	mine := func(fn func(c *gin.Context, customerID int64) error) gin.HandlerFunc {
		return func(c *gin.Context) {
			cu, err := s.customer(c)
			if err == nil {
				err = fn(c, cu.ID)
			}
			if err != nil {
				fail(c, err)
				return
			}
			if !c.Writer.Written() && !c.IsAborted() {
				s.customerOrder(c)
			}
		}
	}
	api.POST(o, s.limit(s.publicWrites), mine(func(c *gin.Context, id int64) error {
		var in app.PayAskIn
		if !bind(c, &in) {
			return nil
		}
		_, err := s.App.AskPay(c, c.Param("token"), id, in)
		return err
	}))
	api.POST(o+"/send", s.limit(s.publicWrites), mine(func(c *gin.Context, id int64) error {
		var in app.PayAskSendIn
		if !bind(c, &in) {
			return nil
		}
		sent, err := s.App.SendPayAsk(c, c.Param("token"), id, in)
		if err == nil {
			c.JSON(200, sent)
		}
		return err
	}))
	api.POST(o+"/link", s.limit(s.publicWrites), mine(func(c *gin.Context, id int64) error {
		code, err := s.App.NewPayAskLink(c, c.Param("token"), id)
		if err == nil {
			c.JSON(200, gin.H{"code": code})
		}
		return err
	}))
	api.POST(o+"/end", s.limit(s.publicWrites), mine(func(c *gin.Context, id int64) error {
		var in struct {
			How string `json:"how"` // self, withdrawn
		}
		if !bind(c, &in) {
			return nil
		}
		_, err := s.App.EndPayAsk(c, c.Param("token"), id, in.How)
		return err
	}))
	api.POST(o+"/thank", s.limit(s.publicWrites), mine(func(c *gin.Context, id int64) error {
		var in struct {
			Words string `json:"words"`
		}
		if !bind(c, &in) {
			return nil
		}
		return s.App.ThankPayer(c, c.Param("token"), id, in.Words)
	}))
	api.GET("/customer/pay-ask/people", mine(func(c *gin.Context, id int64) error {
		out, err := s.App.PayAskPeopleOf(c, id)
		if err == nil {
			c.JSON(200, out)
		}
		return err
	}))
	api.GET("/customer/pay-ask/orders", mine(func(c *gin.Context, id int64) error {
		out, err := s.App.PayAskables(c, id)
		if err == nil {
			c.JSON(200, gin.H{"orders": out})
		}
		return err
	}))
	api.GET("/customer/paid-for", mine(func(c *gin.Context, id int64) error {
		before, _ := strconv.ParseInt(c.Query("before"), 10, 64)
		out, err := s.App.PaidForOthers(c, id, before)
		if err == nil {
			c.JSON(200, out)
		}
		return err
	}))

	p := "/pay/:code"
	page := func(c *gin.Context) {
		out, err := s.App.PayAskPageOf(c, c.Param("code"), s.customerID(c))
		c.Header("Cache-Control", "private, no-store")
		reply(c, out, err)
	}
	// as the signed-in friend, with the page as it is then for an answer
	friend := func(fn func(c *gin.Context, customerID int64) error) gin.HandlerFunc {
		return func(c *gin.Context) {
			cu, err := s.customer(c)
			if err == nil {
				err = fn(c, cu.ID)
			}
			if err != nil {
				fail(c, err)
				return
			}
			if !c.Writer.Written() && !c.IsAborted() {
				page(c)
			}
		}
	}
	api.GET(p, page)
	api.POST(p+"/take", s.limit(s.publicWrites), friend(func(c *gin.Context, id int64) error {
		_, err := s.App.TakePayAsk(c, c.Param("code"), id)
		return err
	}))
	api.POST(p+"/leave", s.limit(s.publicWrites), friend(func(c *gin.Context, id int64) error {
		_, err := s.App.LeavePayAsk(c, c.Param("code"), id)
		return err
	}))
	api.POST(p+"/no", s.limit(s.publicWrites), friend(func(c *gin.Context, id int64) error {
		return s.App.DeclinePayAsk(c, c.Param("code"), id)
	}))
	api.POST(p+"/balance", s.limit(s.publicWrites), friend(func(c *gin.Context, id int64) error {
		var in app.PayAskPayIn
		if !bind(c, &in) {
			return nil
		}
		_, err := s.App.PayFromBalance(c, c.Param("code"), id, c.GetHeader("Idempotency-Key"), in)
		return err
	}))
	api.POST(p+"/claim", s.limit(s.publicWrites), friend(func(c *gin.Context, id int64) error {
		var in app.RunPayIn
		if !bind(c, &in) {
			return nil
		}
		_, err := s.App.ClaimPayAsk(c, c.Param("code"), id, in)
		return err
	}))
	api.POST(p+"/proofs", s.limit(s.publicWrites), friend(func(c *gin.Context, id int64) error {
		up, ok := incoming(c, app.UploadActor{Type: "customer", ID: id}, app.ProofMaxBytes, "the screenshot is larger than 600 KB")
		if !ok {
			return nil
		}
		fid, err := s.App.AddPayAskProof(c, c.Param("code"), id, up)
		if err == nil {
			c.JSON(200, gin.H{"id": fid})
		}
		return err
	}))
	api.GET(p+"/codes/:cid", friend(func(c *gin.Context, id int64) error {
		cid, ok := idParam(c, "cid")
		if !ok {
			return nil
		}
		f, err := s.App.PayAskCodePic(c, c.Param("code"), id, cid)
		// the store may put up another one at any time, at the same address
		sendFile(c, f, err, "private, no-store", "private, no-store")
		return nil
	}))
	api.POST(p+"/report", s.limit(s.publicWrites), friend(func(c *gin.Context, id int64) error {
		var in app.ReportIn
		if !bind(c, &in) {
			return nil
		}
		err := s.App.ReportPayAsk(c, c.Param("code"), id, in)
		if err == nil {
			c.JSON(200, gin.H{"ok": true})
		}
		return err
	}))
}
