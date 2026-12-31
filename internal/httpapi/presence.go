package httpapi

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 在线和多久前在线 (internal/app/presence.go, docs/IM_UX_DESIGN.md §6.18). A
// page in view says so, and {"away": true} when it goes out of view, each
// time with its own name ("page"); the answer is always an empty ok. Nothing
// comes back: what the other side of a conversation sees comes with the
// conversation. A request the page makes anyway says so too with its name in
// X-Here (a customer's, and the back office's numbers: storeBadges), and an
// event stream opened with ?page= says it for as long as it is open
// (docs/IM_PERF_DESIGN.md LT11).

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

// customerSays is before the customers' addresses: X-Here on a request says
// that its page is in view.
func (s *Server) customerSays(c *gin.Context) {
	page := c.GetHeader("X-Here")
	if page == "" || !strings.HasPrefix(c.FullPath(), "/api/v1/customer/") {
		return
	}
	if cu, err := s.customer(c); err == nil {
		if err := s.App.HereOn(c, []string{app.CustomerSeat(cu.ID)}, page, false); err != nil && c.Request.Context().Err() == nil {
			log.Printf("presence: customer %d: %v", cu.ID, err)
		}
	}
}

// pageOfCustomer and pageOfUser are the page a stream is of, when it says so and
// somebody is signed in.
func (s *Server) pageOfCustomer(c *gin.Context) string {
	if c.Query("page") == "" {
		return ""
	}
	id := s.customerID(c)
	if id == 0 {
		return ""
	}
	return app.PageKey(app.CustomerSeat(id), c.Query("page"))
}

func pageOfUser(c *gin.Context) string {
	return app.PageKey(app.UserSeat(currentUser(c).ID), c.Query("page"))
}

// KeepPresent says for the pages whose streams this server holds that they
// are still there, until ctx ends.
func (s *Server) KeepPresent(ctx context.Context) {
	t := time.NewTicker(app.PresenceEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.App.StillHere(ctx, s.Hub.Pages()); err != nil && ctx.Err() == nil {
				log.Printf("presence: %v", err)
			}
		}
	}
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
