package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// A store tapping a customer's picture (docs/PROFILE_MOMENTS_DESIGN.md §8):
// the card and the drawer of their posts, opened from a conversation, the
// fans' group, an order or a rider's conversation, with the right of that
// page; the platform's count of how many each store opened.

func (s *Server) customerCardRoutes(auth, admin *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/customer-card/:cid", s.customerCard)
	auth.GET("/merchant/branches/:bid/customer-card/:cid/posts", s.customerMoments)
	// the order popup knows the order, not the customer
	auth.GET("/merchant/branches/:bid/orders/:oid/customer-card", s.orderCustomerCard)
	admin.GET("/community/shop-views", s.shopViews)
}

// cardScope checks the person may open the page the card was opened from.
func (s *Server) cardScope(c *gin.Context) (bid, cid int64, in app.CardFrom, ok bool) {
	in = app.CardFrom{From: c.Query("from"), Ref: queryInt(c, "ref")}
	perms := map[string][]string{"chat": pChat, "group": pGroupDesk, "order": pOrderView, "rider": pRiderChat}[in.From]
	if perms == nil {
		fail(c, app.ErrValidation("from: chat, group, order or rider"))
		return 0, 0, in, false
	}
	if bid, ok = branchScope(c, perms); !ok {
		return 0, 0, in, false
	}
	if cid, ok = idParam(c, "cid"); !ok {
		return 0, 0, in, false
	}
	if in.From == "chat" && !s.chatInView(c, bid, cid) {
		return 0, 0, in, false
	}
	in.Brands = myBrands(c, bid)
	return bid, cid, in, true
}

func (s *Server) customerCard(c *gin.Context) {
	if bid, cid, in, ok := s.cardScope(c); ok {
		out, err := s.App.CustomerCardOf(c, bid, cid, in, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) orderCustomerCard(c *gin.Context) {
	bid, ok := branchScope(c, pOrderView)
	if !ok {
		return
	}
	oid, ok := idParam(c, "oid")
	if !ok {
		return
	}
	brands := myBrands(c, bid)
	cid, err := s.App.ChatCustomerOfOrder(c, bid, oid, brands)
	if err != nil {
		reply(c, nil, err)
		return
	}
	out, err := s.App.CustomerCardOf(c, bid, cid, app.CardFrom{From: "order", Ref: oid, Brands: brands}, reqLang(c))
	reply(c, out, err)
}

func (s *Server) customerMoments(c *gin.Context) {
	if bid, cid, in, ok := s.cardScope(c); ok {
		out, err := s.App.CustomerMomentsOf(c, bid, cid, in, c.Query("only") == "ours", int(queryInt(c, "offset")))
		reply(c, out, err)
	}
}

func (s *Server) shopViews(c *gin.Context) {
	out, err := s.App.ShopViews(c, int(queryInt(c, "days")))
	reply(c, gin.H{"days": out}, err)
}
