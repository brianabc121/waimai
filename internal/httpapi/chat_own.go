package httpapi

import (
	"errors"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The store chats and platform support with this system as the chat engine
// (docs/IM_UX_DESIGN.md §11.4): each side reads and sends its messages here.
// Who is writing comes from the sign-in, the conversation from the address;
// the rules are the same as with OpenIM (app.ChatBeforeSend).

func (s *Server) chatOwnRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.chatLimit)
	api.GET("/customer/im/:peer/messages", s.customerIMMessages)
	api.POST("/customer/im/:peer/messages", w, s.customerIMSend)
	auth.GET("/merchant/branches/:bid/im/:peer/messages", s.storeIMMessages)
	auth.POST("/merchant/branches/:bid/im/:peer/messages", s.storeIMSend)
	auth.GET("/merchant/branches/:bid/support/messages", s.deskIMMessages)
	auth.POST("/merchant/branches/:bid/support/messages", s.deskIMSend)
	admin.GET("/support/:party/messages", s.platformIMMessages)
	admin.POST("/support/:party/messages", s.platformIMSend)

	// recall one's own message, react to one (docs/IM_UX_DESIGN.md §6.8, §6.9)
	api.POST("/customer/im/:peer/messages/:mid/recall", w, s.imAct(s.customerIMSides, recallAct))
	api.PUT("/customer/im/:peer/messages/:mid/reaction", w, s.imAct(s.customerIMSides, reactAct))
	auth.POST("/merchant/branches/:bid/im/:peer/messages/:mid/recall", s.imAct(s.storeIMSides, recallAct))
	auth.PUT("/merchant/branches/:bid/im/:peer/messages/:mid/reaction", s.imAct(s.storeIMSides, reactAct))
	auth.POST("/merchant/branches/:bid/support/messages/:mid/recall", s.imAct(s.deskIMSides, recallAct))
	auth.PUT("/merchant/branches/:bid/support/messages/:mid/reaction", s.imAct(s.deskIMSides, reactAct))
	admin.POST("/support/:party/messages/:mid/recall", s.imAct(platformIMSides, recallAct))
	admin.PUT("/support/:party/messages/:mid/reaction", s.imAct(platformIMSides, reactAct))
}

// imSides works out, from the address and the sign-in, who is acting in
// which conversation; false when it answered already.
type imSides func(c *gin.Context) (self, peer string, ok bool)

func (s *Server) customerIMSides(c *gin.Context) (string, string, bool) {
	cu, ok := s.me(c)
	if !ok {
		return "", "", false
	}
	return app.CustomerParty(cu.ID), c.Param("peer"), true
}

func (s *Server) storeIMSides(c *gin.Context) (string, string, bool) {
	bid, peer, ok := s.storeIMPeer(c)
	return app.StoreChatParty(bid), peer, ok
}

func (s *Server) deskIMSides(c *gin.Context) (string, string, bool) {
	bid, ok := branchScope(c, pSupport)
	return app.StoreParty(bid), app.PlatformParty, ok
}

func platformIMSides(c *gin.Context) (string, string, bool) {
	return app.PlatformParty, c.Param("party"), true
}

type imActFn func(s *Server, c *gin.Context, self, peer, mid string) error

func recallAct(s *Server, c *gin.Context, self, peer, mid string) error {
	return s.App.ChatRecall(c, self, peer, mid)
}

func reactAct(s *Server, c *gin.Context, self, peer, mid string) error {
	var in struct {
		Emoji string `json:"emoji"`
	}
	if !bind(c, &in) {
		return errAnswered
	}
	return s.App.ChatReact(c, self, peer, mid, in.Emoji)
}

func (s *Server) imAct(sides imSides, act imActFn) gin.HandlerFunc {
	return func(c *gin.Context) {
		self, peer, ok := sides(c)
		if !ok {
			return
		}
		if err := act(s, c, self, peer, c.Param("mid")); err != errAnswered {
			reply(c, gin.H{"ok": true}, err)
		}
	}
}

// errAnswered: the handler already answered (a body it could not read).
var errAnswered = errors.New("answered")

func (s *Server) imMessages(c *gin.Context, self, peer string) {
	after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
	list, end, err := s.App.ChatMessages(c, self, peer, app.ChatQuery{Before: c.Query("before"), After: after, ID: c.Query("id")})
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
