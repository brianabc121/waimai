package httpapi

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The store chats and platform support with this system as the chat engine
// (docs/IM_UX_DESIGN.md §11.4): each side reads and sends its messages here.
// Who is writing comes from the sign-in, the conversation from the address;
// the rules are the same as with OpenIM (app.ChatBeforeSend).

func (s *Server) chatOwnRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/customer/im/:peer/messages", s.customerIMMessages)
	api.POST("/customer/im/:peer/messages", w, s.customerIMSend)
	auth.GET("/merchant/branches/:bid/im/:peer/messages", s.storeIMMessages)
	auth.POST("/merchant/branches/:bid/im/:peer/messages", s.storeIMSend)
	auth.GET("/merchant/branches/:bid/support/messages", s.deskIMMessages)
	auth.POST("/merchant/branches/:bid/support/messages", s.deskIMSend)
	admin.GET("/support/:party/messages", s.platformIMMessages)
	admin.POST("/support/:party/messages", s.platformIMSend)
}

func (s *Server) imMessages(c *gin.Context, self, peer string) {
	after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
	list, end, err := s.App.ChatMessages(c, self, peer, c.Query("before"), after)
	reply(c, gin.H{"list": list, "end": end}, err)
}

func (s *Server) imSend(c *gin.Context, self, peer string, staff *app.ChatStaff) {
	var in app.ChatSendIn
	if !bind(c, &in) {
		return
	}
	m, err := s.App.ChatSend(c, self, peer, staff, in)
	reply(c, m, err)
}

func (s *Server) customerIMMessages(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		s.imMessages(c, app.CustomerParty(cu.ID), c.Param("peer"))
	}
}

func (s *Server) customerIMSend(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		s.imSend(c, app.CustomerParty(cu.ID), c.Param("peer"), nil)
	}
}

// storeIMPeer is the customer a store's page talks to, when the person may.
func (s *Server) storeIMPeer(c *gin.Context) (bid int64, peer string, ok bool) {
	bid, ok = branchScope(c, pChat)
	if !ok {
		return 0, "", false
	}
	peer = c.Param("peer")
	cid, isCustomer := app.CustomerOfParty(peer)
	if !isCustomer {
		fail(c, app.ErrNotFound)
		return 0, "", false
	}
	return bid, peer, s.chatInView(c, bid, cid)
}

func (s *Server) storeIMMessages(c *gin.Context) {
	if bid, peer, ok := s.storeIMPeer(c); ok {
		s.imMessages(c, app.StoreChatParty(bid), peer)
	}
}

func (s *Server) storeIMSend(c *gin.Context) {
	if bid, peer, ok := s.storeIMPeer(c); ok {
		s.imSend(c, app.StoreChatParty(bid), peer, app.ChatStaffOf(currentUser(c)))
	}
}

func (s *Server) deskIMMessages(c *gin.Context) {
	if bid, ok := branchScope(c, pSupport); ok {
		s.imMessages(c, app.StoreParty(bid), app.PlatformParty)
	}
}

func (s *Server) deskIMSend(c *gin.Context) {
	if bid, ok := branchScope(c, pSupport); ok {
		s.imSend(c, app.StoreParty(bid), app.PlatformParty, app.ChatStaffOf(currentUser(c)))
	}
}

func (s *Server) platformIMMessages(c *gin.Context) {
	s.imMessages(c, app.PlatformParty, c.Param("party"))
}

func (s *Server) platformIMSend(c *gin.Context) {
	s.imSend(c, app.PlatformParty, c.Param("party"), app.ChatStaffOf(currentUser(c)))
}
