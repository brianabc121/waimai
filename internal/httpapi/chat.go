package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Chat between customers and stores (internal/app/chat.go): the lists, the
// unread counts and what the pages start from. The messages themselves go
// through chat_own.go.

func (s *Server) chatRoutes(api *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	// signing in to the chat and "read" come with every message (server.go: chatLimit)
	cw := s.limit(s.chatLimit)
	api.GET("/customer/unread", s.customerUnread)
	api.GET("/customer/chats", s.customerChats)
	api.POST("/customer/chats/login", cw, s.customerChatLogin)
	api.GET("/customer/chats/:slug", s.customerChat)
	api.POST("/customer/chats/:slug/read", cw, s.customerChatRead)
	api.POST("/customer/chats/:slug/images", w, s.customerChatImage)
	api.GET("/chat-images/:token", s.chatImage)
	api.POST("/customer/chats/:slug/quiet", w, s.customerChatQuiet)
	api.POST("/customer/chats/:slug/hide", w, s.customerChatHide)
	api.POST("/customer/chats/:slug/report", w, s.customerChatReport)
	api.POST("/customer/devices", w, s.customerDevice)
	api.DELETE("/customer/devices/:id", w, s.customerDeviceRemove)
	api.GET("/customer/support", s.customerSupport)
	api.POST("/customer/support/read", cw, s.customerSupportRead)
	api.POST("/customer/support/images", w, s.customerSupportImage)
}

func (s *Server) chatAdminRoutes(auth, admin *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/chats", s.storeChats)
	auth.POST("/merchant/branches/:bid/chats/login", s.storeChatLogin)
	auth.GET("/merchant/branches/:bid/chats/:cid", s.looks(app.ViewStoreChat), s.storeChat)
	auth.POST("/merchant/branches/:bid/chats/:cid/read", s.storeChatRead)
	// 标为未读、全部标为已读 (docs/READ_RECEIPT_DESIGN.md §6.3)
	auth.PUT("/merchant/branches/:bid/chats/:cid/mark", s.storeChatMark)
	auth.POST("/merchant/branches/:bid/chats/read-all", s.storeChatReadAll)
	// 已读未回“不用回”、这个会话谁看过 (§6.2, §6.1)
	auth.PUT("/merchant/branches/:bid/chats/:cid/skip", s.storeChatSkip)
	auth.GET("/merchant/branches/:bid/chats/:cid/reads", s.looks(app.ViewStoreChat), s.storeChatReads)
	auth.POST("/merchant/branches/:bid/chats/:cid/images", s.storeChatImage)
	auth.GET("/merchant/branches/:bid/chat-order/:oid", s.chatOrderCustomer)
	auth.GET("/merchant/branches/:bid/chat-setup", s.chatSetup)
	auth.POST("/merchant/branches/:bid/chat-quick-replies", s.addQuickReply)
	auth.DELETE("/merchant/branches/:bid/chat-quick-replies/:id", s.deleteQuickReply)
	auth.PUT("/merchant/branches/:bid/chat-auto-reply", s.setChatAutoReply)

	auth.POST("/merchant/branches/:bid/chats/:cid/block", s.storeChatBlock)
	auth.POST("/merchant/branches/:bid/chats/:cid/report", s.storeChatReport)

	auth.GET("/merchant/branches/:bid/support", s.storeSupport)
	auth.POST("/merchant/branches/:bid/support/login", s.storeSupportLogin)
	auth.POST("/merchant/branches/:bid/support/read", s.storeSupportRead)
	auth.POST("/merchant/branches/:bid/support/images", s.storeSupportImage)

	admin.GET("/support", s.adminSupport)
	admin.GET("/support/unread", s.adminSupportUnread)
	admin.POST("/support/login", s.adminSupportLogin)
	admin.GET("/support/:party", s.supportLook, s.adminSupportChat)
	admin.POST("/support/:party/read", s.adminSupportRead)
	admin.PUT("/support/:party/mark", s.adminSupportMark)
	admin.POST("/support/read-all", s.adminSupportReadAll)
	admin.PUT("/support/:party/skip", s.adminSupportSkip)
	admin.GET("/support/:party/reads", s.supportLook, s.adminSupportReads)
	admin.POST("/support/:party/images", s.adminSupportImage)
	admin.POST("/support/:party/resolve", s.adminSupportResolve)

	admin.GET("/chats", s.adminChats)
	admin.POST("/chats/:id/reports/resolve", s.adminChatResolve)
	admin.GET("/chats/:id", s.looks(app.ViewStoreChat), s.adminChat)
	admin.POST("/chat-customers/:id/mute", s.adminChatMute)
	admin.POST("/chat-stores/:id", s.adminStoreChat)
}

// ---- customer ----

// customerUnread is the number on "messages" and nothing else; ?site=<slug>
// on a store's own page (docs/IM_PERF_DESIGN.md LT9).
func (s *Server) customerUnread(c *gin.Context) {
	cu, err := s.customer(c)
	if err != nil { // nobody is signed in: nothing is unread
		c.JSON(200, app.Unread{})
		return
	}
	scope, ok := s.inboxScope(c)
	if !ok {
		return
	}
	u, err := s.App.CustomerUnread(c, cu.ID, scope)
	reply(c, u, err)
}

func (s *Server) customerChats(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		chats, err := s.App.CustomerChats(c, cu.ID)
		var support *app.ChatThread
		if err == nil {
			support, err = s.App.SupportThreadOf(c, app.CustomerParty(cu.ID))
		}
		reply(c, gin.H{"chats": chats, "support": support}, err)
	}
}

func (s *Server) customerChatLogin(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		c.JSON(200, s.App.CustomerChatLogin(cu.ID))
	}
}

func (s *Server) customerChat(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		chat, err := s.App.CustomerChat(c, cu.ID, c.Param("slug"))
		reply(c, chat, err)
	}
}

// readUpTo is the message a page read up to (docs/READ_RECEIPT_DESIGN.md
// §4): {"to": <its number>}; no body, or 0, is the last one ("mark read").
func readUpTo(c *gin.Context) (int64, bool) {
	if c.Request.ContentLength == 0 {
		return 0, true
	}
	var in struct {
		To int64 `json:"to"`
	}
	if !bind(c, &in) {
		return 0, false
	}
	return max(in.To, 0), true
}

func (s *Server) customerChatRead(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	to, ok := readUpTo(c)
	if !ok {
		return
	}
	chat, err := s.App.CustomerChat(c, cu.ID, c.Param("slug"))
	var r app.ReadResult
	if err == nil {
		r, err = s.App.ReadChat(c, "customer", chat.BranchID, cu.ID, to, 0)
	}
	reply(c, r, err)
}

// ---- store ----

func (s *Server) storeChats(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	f := app.ChatFilter{Q: c.Query("q"), Unread: c.Query("unread") == "1", Active: c.Query("active") == "1",
		Need: c.Query("need") == "1", Bot: c.Query("bot") == "1", Waiting: c.Query("waiting") == "1", Brands: brands}
	// a brand picked: the conversations last written to it, among those the
	// person may open (codex review 08d6ec0 H02)
	if queryInt(c, "brand") != 0 {
		f.Brand, f.Brands = brands[0], myBrands(c, bid)
	}
	// ?c=1,2 and ?o=3,4: only the conversations with these customers, and
	// with whose orders these are, with the numbers of the whole list beside
	// them (docs/IM_PERF_DESIGN.md LT8)
	if f.Customers, ok = numbersParam(c, "c", inboxRowsMost); !ok {
		return
	}
	if f.OfOrders, ok = numbersParam(c, "o", inboxRowsMost); !ok {
		return
	}
	chats, unread, err := s.App.StoreChats(c, bid, f)
	var support int
	if err == nil {
		support, err = s.App.SupportUnread(c, app.StoreParty(bid))
	}
	var needs *app.AssistNeeds
	if err == nil {
		needs, err = s.App.StoreNeeds(c, bid)
	}
	// seen and not answered (已读未回, docs/READ_RECEIPT_DESIGN.md §6.2)
	var waiting int
	if err == nil {
		waiting, err = s.App.StoreWaiting(c, bid, brands)
	}
	reply(c, gin.H{"chats": chats, "unread": unread, "support_unread": support, "needs": needs, "waiting": waiting}, err)
}

func (s *Server) storeChatLogin(c *gin.Context) {
	if bid, ok := branchScope(c, pChat); ok {
		c.JSON(200, s.App.StoreChatLogin(bid))
	}
}

// chatInView answers 403 when the person works on some brands only and the
// conversation is another brand's: the list already leaves it out, and its
// header, "read", blocking, reporting and pictures must not be reachable by
// its number either (CODEX_REVIEW_979ad91 H2).
func (s *Server) chatInView(c *gin.Context, bid, customerID int64) bool {
	brands, ok := s.brandView(c, bid)
	if !ok {
		return false
	}
	if brands == nil {
		return true
	}
	in, err := s.App.ChatInBrands(c, bid, customerID, brands)
	if err != nil {
		fail(c, err)
		return false
	}
	if !in {
		fail(c, app.Err(http.StatusForbidden, "FORBIDDEN", "this conversation belongs to a brand you do not work on"))
	}
	return in
}

func (s *Server) storeChat(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if cid, ok := idParam(c, "cid"); ok && s.chatInView(c, bid, cid) {
		chat, err := s.App.StoreChatWith(c, bid, cid, myBrands(c, bid))
		reply(c, chat, err)
	}
}

func (s *Server) storeChatRead(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if cid, ok := idParam(c, "cid"); ok && s.chatInView(c, bid, cid) {
		if to, ok := readUpTo(c); ok {
			r, err := s.App.ReadChat(c, "store", bid, cid, to, currentUser(c).ID)
			reply(c, r, err)
		}
	}
}

// storeChatMark is "标为未读" on a conversation, {"unread": false} takes it away.
func (s *Server) storeChatMark(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	var in struct {
		Unread bool `json:"unread"`
	}
	if cid, ok := idParam(c, "cid"); ok && s.chatInView(c, bid, cid) && bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.MarkStoreChat(c, bid, cid, currentUser(c).ID, in.Unread))
	}
}

// storeChatSkip is "不用回" on a conversation seen and not answered
// (docs/READ_RECEIPT_DESIGN.md §6.2): anyone at the desk.
func (s *Server) storeChatSkip(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if cid, ok := idParam(c, "cid"); ok && s.chatInView(c, bid, cid) {
		reply(c, gin.H{"ok": true}, s.App.SkipStoreChat(c, bid, cid))
	}
}

// storeChatReads is the panel "这个会话谁看过" beside a conversation (§6.1).
func (s *Server) storeChatReads(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if cid, ok := idParam(c, "cid"); ok && s.chatInView(c, bid, cid) {
		r, err := s.App.StoreChatReads(c, bid, cid)
		reply(c, r, err)
	}
}

// storeChatReadAll is "全部标为已读": those who may set the store's chat
// up, the owner and managers by default, since the customers then see
// "read" on everything (docs/READ_RECEIPT_DESIGN.md §6.3, Q11).
func (s *Server) storeChatReadAll(c *gin.Context) {
	bid, ok := branchScope(c, pChatSettings)
	if !ok {
		return
	}
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	n, err := s.App.ReadAllStoreChats(c, bid, currentUser(c).ID, brands)
	reply(c, gin.H{"read": n}, err)
}

// ---- reminders, blocks and reports (internal/app/chat_alerts.go) ----

func (s *Server) customerDevice(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Token string `json:"token"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	id, err := s.App.AddCustomerDevice(c, cu.ID, in.Token)
	if err == nil {
		err = s.App.SetDeviceLang(c, false, id, reqLang(c))
	}
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) customerDeviceRemove(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.RemoveCustomerDevice(c, cu.ID, id))
	}
}

// customerChatOf finds the store a customer's chat route is about.
func (s *Server) customerChatOf(c *gin.Context) (customerID, branchID int64, ok bool) {
	cu, ok := s.me(c)
	if !ok {
		return 0, 0, false
	}
	bid, err := s.App.ChatBranch(c, c.Param("slug"))
	if err != nil {
		fail(c, err)
		return 0, 0, false
	}
	return cu.ID, bid, true
}

func (s *Server) customerChatQuiet(c *gin.Context) {
	var in struct {
		Quiet bool `json:"quiet"`
	}
	if !bind(c, &in) {
		return
	}
	if cid, bid, ok := s.customerChatOf(c); ok {
		reply(c, gin.H{"ok": true}, s.App.SetChatQuiet(c, cid, bid, in.Quiet))
	}
}

func (s *Server) customerChatHide(c *gin.Context) {
	if cid, bid, ok := s.customerChatOf(c); ok {
		reply(c, gin.H{"ok": true}, s.App.HideChat(c, cid, bid))
	}
}

type chatReportIn struct {
	Reason string `json:"reason"`
	Detail string `json:"detail"`
	// OptOut: the customer also takes no more of the store's offers (docs/CARD_MESSAGE_DESIGN.md §8.3)
	OptOut bool `json:"optout"`
}

func (s *Server) customerChatReport(c *gin.Context) {
	var in chatReportIn
	if !bind(c, &in) {
		return
	}
	if cid, bid, ok := s.customerChatOf(c); ok {
		reply(c, gin.H{"ok": true}, s.App.ReportChat(c, "customer", bid, cid, 0, in.Reason, in.Detail, in.OptOut))
	}
}

func (s *Server) storeChatBlock(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	var in struct {
		Blocked bool `json:"blocked"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	if cid, ok := idParam(c, "cid"); ok && s.chatInView(c, bid, cid) {
		reply(c, gin.H{"ok": true}, s.App.BlockChatCustomer(c, bid, cid, currentUser(c).ID, in.Blocked))
	}
}

func (s *Server) storeChatReport(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	var in chatReportIn
	if !ok || !bind(c, &in) {
		return
	}
	if cid, ok := idParam(c, "cid"); ok && s.chatInView(c, bid, cid) {
		reply(c, gin.H{"ok": true}, s.App.ReportChat(c, "store", bid, cid, currentUser(c).ID, in.Reason, in.Detail, false))
	}
}

func (s *Server) adminChatResolve(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.AdminResolveChatReports(c, adminActor(c), id))
	}
}

// ---- platform ----

func (s *Server) adminChats(c *gin.Context) {
	l, err := s.App.AdminChats(c, app.ChatFilter{Q: c.Query("q"), Today: c.Query("today") == "1",
		Reported: c.Query("reported") == "1", BranchID: queryInt(c, "branch_id"), Page: queryPage(c)})
	reply(c, l, err)
}

func (s *Server) adminChat(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		chat, err := s.App.AdminChat(c, adminActor(c), id, queryInt(c, "before"))
		reply(c, chat, err)
	}
}

func (s *Server) adminChatMute(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Muted bool `json:"muted"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminMuteCustomer(c, adminActor(c), id, in.Muted))
}

func (s *Server) adminStoreChat(c *gin.Context) {
	id, ok := idParam(c, "id")
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminSetStoreChat(c, adminActor(c), id, in.Enabled))
}

// ---- pictures, quick replies, the automatic answer ----

// pictureBody reads an uploaded JPEG (the browser has shrunk it).
func pictureBody(c *gin.Context, by app.UploadActor) (app.Upload, bool) {
	return incoming(c, by, app.ImageMaxBytes, "the picture is larger than 1 MB")
}

// privateRedirect: the way to a private file is good for five minutes.
const privateRedirect = "private, max-age=240"

func (s *Server) customerChatImage(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	if body, ok := pictureBody(c, app.UploadActor{Type: "customer", ID: cu.ID}); ok {
		token, err := s.App.CustomerChatImage(c, cu.ID, c.Param("slug"), body)
		reply(c, gin.H{"token": token}, err)
	}
}

func (s *Server) storeChatImage(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	cid, ok := idParam(c, "cid")
	if !ok || !s.chatInView(c, bid, cid) {
		return
	}
	if body, ok := pictureBody(c, uploadActor(c, "staff")); ok {
		token, err := s.App.AddChatImage(c, "store", bid, cid, body)
		reply(c, gin.H{"token": token}, err)
	}
}

func (s *Server) chatImage(c *gin.Context) {
	image, err := s.App.ChatImageFor(c, c.Param("token"), s.fileViewer(c))
	sendFile(c, image, err, chatFileCache, chatFileCache)
}

func (s *Server) chatSetup(c *gin.Context) {
	if bid, ok := branchScope(c, pChat); ok {
		v, err := s.App.ChatSetup(c, bid)
		reply(c, v, err)
	}
}

func (s *Server) addQuickReply(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if bind(c, &in) {
		v, err := s.App.AddQuickReply(c, bid, in.Body)
		reply(c, v, err)
	}
}

func (s *Server) deleteQuickReply(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteQuickReply(c, bid, id))
	}
}

func (s *Server) setChatAutoReply(c *gin.Context) {
	bid, ok := branchScope(c, pChatSettings)
	if !ok {
		return
	}
	var in struct {
		On        bool   `json:"on"`
		Text      string `json:"text"`
		ReplyTime *bool  `json:"reply_time"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.SetChatAutoReply(c, bid, in.On, in.Text, in.ReplyTime))
	}
}

func (s *Server) chatOrderCustomer(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if oid, ok := idParam(c, "oid"); ok {
		id, err := s.App.ChatCustomerOfOrder(c, bid, oid, myBrands(c, bid))
		reply(c, gin.H{"customer_id": id}, err)
	}
}
