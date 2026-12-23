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
