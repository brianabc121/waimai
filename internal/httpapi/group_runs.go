package httpapi

import (
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// 商家拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §14.3): the store's runs,
// with the permission of the store's groups (SJ1). A run's page is read by
// its link, /go/<code> (GET /go-links/:code, owngroups.go); its orders are
// quoted and placed on the store's page like any other, with group_run.
func (s *Server) groupRunRoutes(auth *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/group-runs", s.groupRuns)
	auth.POST("/merchant/branches/:bid/group-runs", s.startGroupRun)
	auth.GET("/merchant/branches/:bid/group-runs/:id", s.groupRun)
	auth.PATCH("/merchant/branches/:bid/group-runs/:id", s.editGroupRun)
	auth.GET("/merchant/branches/:bid/group-runs/:id/orders", s.groupRunOrders)
	auth.POST("/merchant/branches/:bid/group-runs/:id/close", s.closeGroupRun)
	auth.POST("/merchant/branches/:bid/group-runs/:id/cancel", s.cancelGroupRun)
	auth.POST("/merchant/branches/:bid/group-runs/:id/postpone", s.postponeGroupRun)
	// the goods a brand's run may name, for the form's search
	auth.GET("/merchant/branches/:bid/run-goods/:brand", s.withBranch(pGroupManage, func(c *gin.Context, bid int64) {
		if brand, ok := idParam(c, "brand"); ok {
			out, err := s.App.RunGoods(c, bid, brand, currentUser(c))
			reply(c, gin.H{"items": out}, err)
		}
	}))
	// posted to the plaza as one of the brand's posts (GC1): the
	// permission to post
	auth.POST("/merchant/branches/:bid/group-runs/:id/plaza", s.groupRunToPlaza)
	// saved places, their codes and their weekly plans (SJ32, SJ33)
	auth.GET("/merchant/branches/:bid/run-places", s.withBranch(pGroupManage, func(c *gin.Context, bid int64) {
		out, err := s.App.RunPlaces(c, bid, currentUser(c))
		reply(c, gin.H{"places": out}, err)
	}))
	auth.POST("/merchant/branches/:bid/run-places", s.withBranch(pGroupManage, func(c *gin.Context, bid int64) {
		var in app.RunPlaceIn
		if bind(c, &in) {
			out, err := s.App.SaveRunPlace(c, bid, 0, currentUser(c), in)
			reply(c, out, err)
		}
	}))
	auth.PUT("/merchant/branches/:bid/run-places/:pid", s.withBranch(pGroupManage, func(c *gin.Context, bid int64) {
		pid, ok := idParam(c, "pid")
		var in app.RunPlaceIn
		if ok && bind(c, &in) {
			out, err := s.App.SaveRunPlace(c, bid, pid, currentUser(c), in)
			reply(c, out, err)
		}
	}))
	auth.DELETE("/merchant/branches/:bid/run-places/:pid", s.withBranch(pGroupManage, func(c *gin.Context, bid int64) {
		if pid, ok := idParam(c, "pid"); ok {
			reply(c, gin.H{"ok": true}, s.App.RemoveRunPlace(c, bid, pid, currentUser(c)))
		}
	}))
	auth.PUT("/merchant/branches/:bid/run-places/:pid/plan", s.withBranch(pGroupManage, func(c *gin.Context, bid int64) {
		pid, ok := idParam(c, "pid")
		var in app.RunPlan
		if ok && bind(c, &in) {
			out, err := s.App.SaveRunPlan(c, bid, pid, currentUser(c), in)
			reply(c, out, err)
		}
	}))
	// 店铺拼单码 (SJ31): one a brand, a new one, printed under receipts; the
	// receipt reads it as the fan group's code, with the orders' permission
	auth.GET("/merchant/branches/:bid/run-codes", s.withBranch(pGroupManage, func(c *gin.Context, bid int64) {
		out, err := s.App.RunCodes(c, bid, currentUser(c))
		reply(c, gin.H{"codes": out}, err)
	}))
	auth.POST("/merchant/branches/:bid/run-codes/:brand/reset", s.withBranch(pGroupManage, func(c *gin.Context, bid int64) {
		if brand, ok := idParam(c, "brand"); ok {
			out, err := s.App.ResetRunCode(c, bid, currentUser(c), brand)
			reply(c, out, err)
		}
	}))
	auth.PUT("/merchant/branches/:bid/run-codes/:brand", s.withBranch(pGroupManage, func(c *gin.Context, bid int64) {
		brand, ok := idParam(c, "brand")
		var in struct {
			Receipt bool `json:"receipt"`
		}
		if ok && bind(c, &in) {
			out, err := s.App.SetRunCodeReceipt(c, bid, currentUser(c), brand, in.Receipt)
			reply(c, out, err)
		}
	}))
	auth.GET("/merchant/branches/:bid/run-code-receipt", s.withBranch(pOrderRead, func(c *gin.Context, bid int64) {
		out, err := s.App.RunCodeReceipt(c, bid, queryInt(c, "brand"))
		reply(c, out, err)
	}))
	// paid first (SJ42–SJ47): the store's codes, the screenshots, saying a
	// transfer came
	auth.POST("/merchant/branches/:bid/group-runs/:id/orders/:oid/pay", s.decideRunPay)
	auth.GET("/merchant/branches/:bid/pay-codes", s.withBranch(pPayCodesRead, func(c *gin.Context, bid int64) {
		out, err := s.App.StorePayCodes(c, bid)
		reply(c, gin.H{"codes": out}, err)
	}))
	auth.POST("/merchant/branches/:bid/pay-codes/files", s.withBranch(pSettings, func(c *gin.Context, bid int64) {
		up, ok := incoming(c, uploadActor(c, "staff"), app.ProofMaxBytes, "the picture is larger than 600 KB")
		if !ok {
			return
		}
		id, err := s.App.AddStorePayFile(c, bid, currentUser(c).ID, 0, up)
		reply(c, gin.H{"id": id}, err)
	}))
	auth.PUT("/merchant/branches/:bid/pay-codes/:cid", s.withBranch(pSettings, func(c *gin.Context, bid int64) {
		cid, ok := idParam(c, "cid")
		var in app.StorePayCodeIn
		if !ok || !bind(c, &in) {
			return
		}
		out, err := s.App.SaveStorePayCode(c, bid, cid, currentUser(c), in)
		reply(c, gin.H{"codes": out}, err)
	}))
	auth.DELETE("/merchant/branches/:bid/pay-codes/:cid", s.withBranch(pSettings, func(c *gin.Context, bid int64) {
		if cid, ok := idParam(c, "cid"); ok {
			out, err := s.App.RemoveStorePayCode(c, bid, cid, currentUser(c))
			reply(c, gin.H{"codes": out}, err)
		}
	}))
	// a code's picture, or a customer's screenshot of a transfer to the store
	auth.GET("/merchant/branches/:bid/pay-files/:id", s.withBranch(pPayCodesRead, func(c *gin.Context, bid int64) {
		if id, ok := idParam(c, "id"); ok {
			f, err := s.App.StorePayFile(c, currentUser(c), bid, id)
			sendFile(c, f, err, "private, max-age=300", "private, no-store")
		}
	}))
}

// pPayCodesRead: the codes and the screenshots are read by who sets the
// store up and who runs its group orders.
var pPayCodesRead = need(app.PermSettings, app.PermGroupManage)

// runPlaceRoutes are a saved place's code as anyone reads it, /go/p/<code>,
// and a customer asking to be told of its runs (SJ32).
func (s *Server) runPlaceRoutes(api *gin.RouterGroup) {
	api.GET("/run-places/:code", s.limit(s.mallLimit), func(c *gin.Context) {
		var cid int64
		if cu, err := s.customer(c); err == nil {
			cid = cu.ID
		}
		out, err := s.App.RunPlaceByCode(c, c.Param("code"), cid)
		reply(c, out, err)
	})
	// a store's 拼单码 scanned (SJ31): counted, and whose it is
	api.POST("/run-codes/:code/scan", s.limit(s.publicWrites), func(c *gin.Context) {
		var in struct {
			Again bool `json:"again"`
		}
		if bind(c, &in) {
			out, err := s.App.ScanRunCode(c, c.Param("code"), in.Again)
			reply(c, out, err)
		}
	})
	api.POST("/customer/run-places/:code/watch", s.limit(s.publicWrites), func(c *gin.Context) {
		var in struct {
			On bool `json:"on"`
		}
		if !bind(c, &in) {
			return
		}
		cu, ok := s.me(c)
		if !ok {
			return
		}
		on, err := s.App.WatchRunPlace(c, c.Param("code"), cu.ID, in.On)
		reply(c, gin.H{"watching": on}, err)
	})
}

// customerRunPayRoutes are the customer's side of a run paid first, under
// the order's link: the store's code to transfer to, the screenshot, and
// saying it was sent (SJ45).
func (s *Server) customerRunPayRoutes(api *gin.RouterGroup) {
	o := "/customer/orders/:token/run-pay"
	api.GET(o+"/codes/:cid", func(c *gin.Context) {
		cu, err := s.customer(c)
		cid, ok := idParam(c, "cid")
		if !ok {
			return
		}
		if err != nil {
			fail(c, err)
			return
		}
		f, err := s.App.RunPayCode(c, c.Param("token"), cu.ID, cid)
		// the store may put up another one at any time, at the same address:
		// money sent to the old one is gone (review d70f746 B43-21)
		sendFile(c, f, err, "private, no-store", "private, no-store")
	})
	api.POST(o+"/proofs", s.limit(s.publicWrites), func(c *gin.Context) {
		cu, err := s.customer(c)
		if err != nil {
			fail(c, err)
			return
		}
		up, ok := incoming(c, app.UploadActor{Type: "customer", ID: cu.ID}, app.ProofMaxBytes, "the screenshot is larger than 600 KB")
		if !ok {
			return
		}
		id, err := s.App.AddRunPayProof(c, c.Param("token"), cu.ID, up)
		reply(c, gin.H{"id": id}, err)
	})
	api.GET(o+"/proofs/:fid", func(c *gin.Context) {
		cu, err := s.customer(c)
		fid, ok := idParam(c, "fid")
		if !ok {
			return
		}
		if err != nil {
			fail(c, err)
			return
		}
		f, err := s.App.RunPayProof(c, c.Param("token"), cu.ID, fid)
		sendFile(c, f, err, "private, max-age=300", "private, no-store")
	})
	api.POST(o, s.limit(s.publicWrites), func(c *gin.Context) {
		var in app.RunPayIn
		if !bind(c, &in) {
			return
		}
		cu, err := s.customer(c)
		if err != nil {
			fail(c, err)
			return
		}
		o, err := s.App.ClaimRunPay(c, c.Param("token"), cu.ID, in)
		s.customerPage(c, o, err)
	})
}

func (s *Server) decideRunPay(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pGroupManage)
	var in app.RunPayDecision
	if !ok || !bind(c, &in) {
		return
	}
	oid, ok := idParam(c, "oid")
	if !ok {
		return
	}
	_, err := s.App.DecideRunPay(c, bid, id, oid, in, currentUser(c))
	if err != nil {
		fail(c, err)
		return
	}
	list, err := s.App.GroupRunOrders(c, bid, id, currentUser(c))
	reply(c, gin.H{"orders": list}, err)
}

func (s *Server) groupRuns(c *gin.Context) {
	if bid, ok := branchScope(c, pGroupManage); ok {
		list, err := s.App.GroupRuns(c, bid, currentUser(c))
		reply(c, gin.H{"runs": list}, err)
	}
}

func (s *Server) startGroupRun(c *gin.Context) {
	bid, ok := branchScope(c, pGroupManage)
	var in app.GroupRunIn
	if !ok || !bind(c, &in) {
		return
	}
	in.Key = c.GetHeader("Idempotency-Key")
	out, err := s.App.StartGroupRun(c, bid, currentUser(c), in)
	reply(c, out, err)
}

func (s *Server) groupRun(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pGroupManage); ok {
		out, err := s.App.StoreGroupRun(c, bid, id, currentUser(c))
		reply(c, out, err)
	}
}

func (s *Server) editGroupRun(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pGroupManage)
	var in app.GroupRunIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.EditGroupRun(c, bid, id, currentUser(c), in)
	reply(c, out, err)
}

func (s *Server) groupRunOrders(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pGroupManage); ok {
		list, err := s.App.GroupRunOrders(c, bid, id, currentUser(c))
		reply(c, gin.H{"orders": list}, err)
	}
}

func (s *Server) closeGroupRun(c *gin.Context) {
	if bid, id, ok := storeGroupScope(c, pGroupManage); ok {
		out, err := s.App.CloseGroupRunNow(c, bid, id, currentUser(c))
		reply(c, out, err)
	}
}

func (s *Server) groupRunToPlaza(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pPost)
	var in app.RunPlazaIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.RunToPlaza(c, bid, currentUser(c), id, in, c.GetHeader("Idempotency-Key"))
	reply(c, out, err)
}

func (s *Server) cancelGroupRun(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pGroupManage)
	var in struct {
		Reason string `json:"reason"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.CancelGroupRun(c, bid, id, currentUser(c), in.Reason)
	reply(c, out, err)
}

func (s *Server) postponeGroupRun(c *gin.Context) {
	bid, id, ok := storeGroupScope(c, pGroupManage)
	var in struct {
		ServeAt time.Time `json:"serve_at"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.PostponeGroupRun(c, bid, id, currentUser(c), in.ServeAt)
	reply(c, out, err)
}

func (s *Server) storeRuns(c *gin.Context) {
	out, err := s.App.StoreRuns(c, c.Param("slug"))
	reply(c, gin.H{"runs": out}, err)
}
