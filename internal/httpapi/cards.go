package httpapi

import (
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Card messages (internal/app/cards.go, docs/CARD_MESSAGE_DESIGN.md): the
// look-up a page of messages makes, what a customer did with a card, links
// pasted into a conversation, where a copied card can be pasted, and the
// store's card drawer.

func (s *Server) cardRoutes(api *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.POST("/customer/chat-cards", s.customerCards)
	api.POST("/customer/chat-cards/open", w, s.customerCardOpen)
	api.GET("/customer/chat-unfurl", s.customerUnfurl)
	api.POST("/customer/chat-paste-targets", s.customerPasteTargets)
}

func (s *Server) cardAdminRoutes(auth, admin *gin.RouterGroup) {
	auth.POST("/merchant/branches/:bid/chat-cards", s.storeCards(pChat))
	auth.POST("/merchant/branches/:bid/support/cards", s.storeCards(pSupport))
	auth.GET("/merchant/branches/:bid/chat-unfurl", s.storeUnfurl)
	auth.GET("/merchant/branches/:bid/card-picks", s.storeCardPicks)
	admin.POST("/chat-cards", s.adminCards)
	admin.GET("/chat-unfurl", s.adminUnfurl)
}

// ownHosts are the hosts a pasted link may name to be one of ours: the one
// the page is open at, and the customer-facing one.
func (s *Server) ownHosts(c *gin.Context) []string {
	hosts := []string{c.Request.Host}
	if u, err := url.Parse(s.App.PublicBaseURL); err == nil && u.Host != "" {
		hosts = append(hosts, u.Host)
	}
	return hosts
}

func (s *Server) customerCards(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.CardLook
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.LookCards(c, app.CardViewer{Kind: "customer", CustomerID: cu.ID}, in, reqLang(c))
	reply(c, out, err)
}

func (s *Server) customerCardOpen(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.CardEvent
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.NoteCardEvent(c, cu.ID, in, "open"))
}

func (s *Server) customerUnfurl(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	out, err := s.App.UnfurlCard(c, app.CardViewer{Kind: "customer", CustomerID: cu.ID}, c.Query("url"), s.ownHosts(c), reqLang(c))
	reply(c, out, err)
}

func (s *Server) customerPasteTargets(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.CardRef
	if !ok || !bind(c, &in) {
		return
	}
	list, err := s.App.PasteTargets(c, cu.ID, in)
	reply(c, gin.H{"targets": list}, err)
}

// storeCards is the look-up of the store's pages: its customers' chats
// (pChat) or its conversation with the platform (pSupport).
func (s *Server) storeCards(perm []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		bid, ok := branchScope(c, perm)
		var in app.CardLook
		if !ok || !bind(c, &in) {
			return
		}
		out, err := s.App.LookCards(c, app.CardViewer{Kind: "store", BranchID: bid}, in, reqLang(c))
		reply(c, out, err)
	}
}

func (s *Server) storeUnfurl(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	out, err := s.App.UnfurlCard(c, app.CardViewer{Kind: "store", BranchID: bid}, c.Query("url"), s.ownHosts(c), reqLang(c))
	reply(c, out, err)
}

func (s *Server) storeCardPicks(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	brand, _ := strconv.ParseInt(c.Query("brand"), 10, 64)
	customer, _ := strconv.ParseInt(c.Query("customer"), 10, 64)
	if customer != 0 && !s.chatInView(c, bid, customer) {
		return
	}
	list, err := s.App.StoreCardPicks(c, bid, brand, customer, c.DefaultQuery("tab", "item"), reqLang(c))
	reply(c, gin.H{"picks": list}, err)
}

func (s *Server) adminCards(c *gin.Context) {
	var in app.CardLook
	if !bind(c, &in) {
		return
	}
	out, err := s.App.LookCards(c, app.CardViewer{Kind: "platform"}, in, reqLang(c))
	reply(c, out, err)
}

func (s *Server) adminUnfurl(c *gin.Context) {
	out, err := s.App.UnfurlCard(c, app.CardViewer{Kind: "platform"}, c.Query("url"), s.ownHosts(c), reqLang(c))
	reply(c, out, err)
}
