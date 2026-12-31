package httpapi

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// "正在输入…" (internal/app/typing.go, docs/IM_UX_DESIGN.md §6.14). A page
// says every few seconds that its side is writing; the other side hears it
// on its live stream as an event called typing. Nothing is stored, so the
// answer is always an empty ok, and a page that is told no just stops.

func (s *Server) typingRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.chatLimit)
	api.POST("/customer/typing", w, s.customerTyping)
	// the same, where each conversation's page already writes
	api.POST("/customer/chats/:slug/typing", w, s.customerChatTyping)
	api.POST("/customer/rider-chat/:order/typing", w, s.riderChatTyping)
	api.POST("/customer/deals/:id/typing", w, s.myListingTyping)
	api.POST("/customer/job-applications/:id/typing", w, s.myJobTyping)
	auth.POST("/merchant/branches/:bid/chats/:cid/typing", s.storeTyping)
	auth.POST("/merchant/branches/:bid/support/typing", s.storeSupportTyping)
	auth.POST("/merchant/branches/:bid/hire/applications/:id/typing", s.storeDealTyping)
	// a store's conversation of a home (docs/HOMES_DESIGN.md FY54)
	auth.POST("/merchant/branches/:bid/homes/talks/:id/typing", s.storeHouseTyping)
	auth.POST("/rider/chat/:order/typing", s.riderChatTyping)
	admin.POST("/support/:party/typing", s.adminSupportTyping)
	// the administrators' support desk hears new messages and typing here
	admin.GET("/support/events", s.adminSupportEvents)
}

// typingCtx: ?act=video while a video is on its way (docs/CHAT_VIDEO_DESIGN.md §6.6)
func typingCtx(c *gin.Context) context.Context { return app.WithTypingAct(c, c.Query("act")) }

func (s *Server) customerTyping(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Kind string `json:"kind"`
		ID   int64  `json:"id"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.CustomerTyping(typingCtx(c), cu.ID, in.Kind, in.ID))
}

func (s *Server) customerChatTyping(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		reply(c, gin.H{"ok": true}, s.App.CustomerChatTyping(typingCtx(c), cu.ID, c.Param("slug")))
	}
}

func (s *Server) myListingTyping(c *gin.Context) {
	if cu, id, ok := s.myDealID(c); ok {
		reply(c, gin.H{"ok": true}, s.App.CustomerTyping(typingCtx(c), cu, app.InboxDeal, id))
	}
}

func (s *Server) myJobTyping(c *gin.Context) {
	if p, t, ok := s.myThread(c); ok {
		reply(c, gin.H{"ok": true}, s.App.DealTyping(typingCtx(c), p, t))
	}
}

func (s *Server) storeTyping(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if cid, ok := idParam(c, "cid"); ok && s.chatInView(c, bid, cid) {
		reply(c, gin.H{"ok": true}, s.App.StoreTyping(typingCtx(c), bid, cid))
	}
}

func (s *Server) storeSupportTyping(c *gin.Context) {
	if bid, ok := branchScope(c, pSupport); ok {
		reply(c, gin.H{"ok": true}, s.App.StoreSupportTyping(typingCtx(c), bid))
	}
}

func (s *Server) storeDealTyping(c *gin.Context) {
	if p, t, ok := s.storeThread(c); ok {
		reply(c, gin.H{"ok": true}, s.App.DealTyping(typingCtx(c), p, t))
	}
}

func (s *Server) storeHouseTyping(c *gin.Context) {
	if p, t, ok := s.storeHouseThread(c); ok {
		reply(c, gin.H{"ok": true}, s.App.DealTyping(typingCtx(c), p, t))
	}
}

func (s *Server) riderChatTyping(c *gin.Context) {
	if v, id, ok := s.riderChatAs(c); ok {
		reply(c, gin.H{"ok": true}, s.App.RiderChatTyping(typingCtx(c), v, id))
	}
}

func (s *Server) adminSupportTyping(c *gin.Context) {
	reply(c, gin.H{"ok": true}, s.App.PlatformTyping(typingCtx(c), c.Param("party")))
}

func (s *Server) adminSupportEvents(c *gin.Context) {
	s.Hub.serve(c, &subscription{platform: true, typing: true, page: pageOfUser(c)})
}
