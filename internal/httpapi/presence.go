package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 在线和多久前在线 (internal/app/presence.go, docs/IM_UX_DESIGN.md §6.18). A
// page in view says so every 45 seconds, and {"away": true} when it goes out
// of view, each time with its own name ("page"); the answer is always an
// empty ok. Nothing comes back: what the
// other side of a conversation sees comes with the conversation.

func (s *Server) presenceRoutes(api, auth, admin *gin.RouterGroup) {
	api.POST("/customer/presence", s.customerHere)
	// the back office of one store: the person, and the store's desks they may answer at
	auth.POST("/merchant/branches/:bid/presence", s.staffHere)
	// the workbench: the rider of an order
	auth.POST("/work/presence", s.workHere)
	// the platform's back office: those who write to the platform see it
	admin.POST("/presence", s.adminHere)
	// the order popup: whether the customer has an account, and online or when
	auth.GET("/merchant/branches/:bid/orders/:oid/presence", s.orderCustomerPresence)
}

func (s *Server) orderCustomerPresence(c *gin.Context) {
	bid, ok := branchScope(c, pOrderView)
	if !ok {
		return
	}
	if oid, ok := idParam(c, "oid"); ok {
		out, err := s.App.OrderCustomerPresence(c, bid, oid, myBrands(c, bid))
		reply(c, out, err)
	}
}

// Page: the page's own name for itself (review 21f1e0c B38-7: one page of
// a person's going away is not the person away).
type hereIn struct {
	Away bool   `json:"away"`
	Page string `json:"page"`
}

func (s *Server) customerHere(c *gin.Context) {
	cu, ok := s.me(c)
	var in hereIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HereOn(c, []string{app.CustomerSeat(cu.ID)}, in.Page, in.Away))
}

func (s *Server) staffHere(c *gin.Context) {
	bid, ok := idParam(c, "bid")
	var in hereIn
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HereOn(c, s.staffSeats(c, bid), in.Page, in.Away))
}

// staffSeats are the seats of someone with a store's back office in view.
func (s *Server) staffSeats(c *gin.Context, bid int64) []string {
	u := currentUser(c)
	// the platform looking at a store's back office is not the store; nor is
	// a workbench sign-in, which answers no messages (permError says no)
	if u.RoleIn(bid) == "" {
		return []string{app.UserSeat(u.ID)}
	}
	may := func(p []string) bool { return permError(c, bid, p) == nil }
	return app.StaffSeats(u.ID, bid, may(pChat), may(pSupport), may(pHire))
}

func (s *Server) workHere(c *gin.Context) {
	var in hereIn
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.HereOn(c, []string{app.UserSeat(currentUser(c).ID)}, in.Page, in.Away))
	}
}

func (s *Server) adminHere(c *gin.Context) {
	var in hereIn
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.HereOn(c, []string{app.UserSeat(currentUser(c).ID), app.PlatformSeat}, in.Page, in.Away))
	}
}
