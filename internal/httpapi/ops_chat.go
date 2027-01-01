package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// 运营号私聊 (app/ops_chat.go, docs/OPS_API_DESIGN.md YY51–YY60): the key's
// side under /ops/v1/chats, the person's under /customer/ops-chats (as a
// 黄页 entry's conversation, yp.go), the back office's under /admin/ops/chats.

func (s *Server) opsChatRoutes(g *gin.RouterGroup) {
	s.opsHandle(g, "GET", "/chats", classRead, "chat", "The accounts' private chats someone wrote in, newest first; unread=1, account_id=, human=yes|no; before_at= and before_id= the last one read", s.opsChats)
	s.opsHandle(g, "POST", "/chats", classWrite, "chat", "Write to a person as an account (as, handle, body; ai=true when a model wrote it): begins the chat of the two", s.opsStartChat)
	s.opsHandle(g, "GET", "/chats/:id/messages", classRead, "chat", "A chat and its messages (before= older ones); reading it reads what the person wrote", s.opsChatMessages)
	s.opsHandle(g, "POST", "/chats/:id/messages", classWrite, "chat", "Write in a chat as its account (body; ai=true when a model wrote it)", s.opsSendChat)
	s.opsHandle(g, "POST", "/chats/:id/handoff", classWrite, "chat", "Give a chat to a person of the platform: the key reads it only from then on", s.opsChatHandoff)
	// with stores, in the store's chat (YY51, YY52)
	s.opsHandle(g, "GET", "/store-chats", classRead, "chat", "The accounts' chats with stores, newest first; unread=1, account_id=", s.opsStoreChats)
	s.opsHandle(g, "POST", "/store-chats", classWrite, "chat", "Write to a store as an account (as, store: its page, body; ai=true when a model wrote it)", s.opsStartStoreChat)
	s.opsHandle(g, "GET", "/store-chats/:id/messages", classRead, "chat", "A chat with a store and its messages (before= older ones); reading it reads what the store wrote", s.opsStoreChatMessages)
	s.opsHandle(g, "POST", "/store-chats/:id/messages", classWrite, "chat", "Write in a chat with a store as its account", s.opsSendStoreChat)
	s.opsSupportRoutes(g)
}

func (s *Server) opsStoreChats(c *gin.Context) {
	f, err := opsChatFilter(c)
	if err != nil {
		fail(c, err)
		return
	}
	l, more, err := s.App.OpsStoreChats(c, opsKeyOf(c), f)
	reply(c, gin.H{"chats": l, "more": more}, err)
}

func (s *Server) opsStartStoreChat(c *gin.Context) {
	var in app.OpsStoreChatIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.OpsStartStoreChat(c, opsKeyOf(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (s *Server) opsStoreChatMessages(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.OpsStoreChatOf(c, opsKeyOf(c), id, queryInt(c, "before"))
	reply(c, v, err)
}

func (s *Server) opsSendStoreChat(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.OpsChatMsgIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.OpsSendStoreChat(c, opsKeyOf(c), id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

// opsChatFilter reads what a list of chats asks for. Where a page ends is two
// together, the time and the chat: one that cannot be read, or one alone, is
// said so, not left out (review 1184f67 B52b-9: a "+" in the time not
// escaped gave the first page over and over).
func opsChatFilter(c *gin.Context) (app.OpsChatFilter, error) {
	f := app.OpsChatFilter{AccountID: queryInt(c, "account_id"), Unread: c.Query("unread") == "1" || c.Query("unread") == "true",
		Human: c.Query("human"), Offset: int(queryInt(c, "offset")), BeforeID: queryInt(c, "before_id")}
	at, id := c.Query("before_at"), c.Query("before_id")
	if at == "" && id == "" {
		return f, nil
	}
	var err error
	if f.Before, err = time.Parse(time.RFC3339Nano, at); err != nil {
		return f, app.OpenFieldError("before_at", "the last chat's last_at, such as 2027-01-01T10:00:00Z (a + in it is written %2B), together with before_id")
	}
	if f.BeforeID <= 0 {
		return f, app.OpenFieldError("before_id", "the last chat's id, together with before_at")
	}
	return f, nil
}

func (s *Server) opsChats(c *gin.Context) {
	f, err := opsChatFilter(c)
	if err != nil {
		fail(c, err)
		return
	}
	l, more, err := s.App.OpsChats(c, opsKeyOf(c), f)
	reply(c, gin.H{"chats": l, "more": more}, err)
}

func (s *Server) opsStartChat(c *gin.Context) {
	var in app.OpsChatIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.OpsStartChat(c, opsKeyOf(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (s *Server) opsChatMessages(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.OpsChatOf(c, opsKeyOf(c), id, queryInt(c, "before"))
	reply(c, v, err)
}

func (s *Server) opsSendChat(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.OpsChatMsgIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.OpsSendChat(c, opsKeyOf(c), id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (s *Server) opsChatHandoff(c *gin.Context) {
	id, found := idParam(c, "id")
	if !found {
		return
	}
	ok(c, s.App.OpsChatHandoff(c, opsKeyOf(c), id))
}

// ---- the person's side ----

func (s *Server) opsChatPersonRoutes(api *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.POST("/customer/ops-chats", w, s.startOpsChat)
	api.GET("/customer/ops-chats/:id", s.opsChatView)
	api.POST("/customer/ops-chats/:id/messages", w, s.opsChatSend)
	api.POST("/customer/ops-chats/:id/messages/:mid/recall", w, s.dealRecallBy(s.opsChatThread))
	api.PUT("/customer/ops-chats/:id/messages/:mid/reaction", w, s.dealReactBy(s.opsChatThread))
	api.GET("/customer/ops-chats/:id/messages/:mid/receipt", s.dealReceipt(s.opsChatThread))
	api.POST("/customer/ops-chats/:id/reacts-seen", s.dealReactsSeen(s.opsChatThread))
	api.POST("/customer/ops-chats/:id/photo", w, s.opsChatPhoto)
	api.POST("/customer/ops-chats/:id/read", s.opsChatRead)
	api.POST("/customer/ops-chats/:id/block", w, s.opsChatBlock)
	api.POST("/customer/ops-chats/:id/report", s.limit(s.reportLimit), s.opsChatReport)
	api.POST("/customer/ops-chats/:id/typing", w, s.opsChatTyping)
}

func (s *Server) startOpsChat(c *gin.Context) {
	cu, ok := s.me(c)
	var in struct {
		Handle string `json:"handle"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.StartOpsChat(c, cu.ID, in.Handle)
	reply(c, out, err)
}

// opsChatThread is the customer and their conversation with an account of the path.
func (s *Server) opsChatThread(c *gin.Context) (app.DealParty, int64, bool) {
	cu, id, ok := s.myDealID(c)
	if !ok {
		return app.DealParty{}, 0, false
	}
	if _, err := s.App.MyOpsChatThread(c, cu, id); err != nil {
		fail(c, err)
		return app.DealParty{}, 0, false
	}
	return app.DealParty{CustomerID: cu}, id, true
}

func (s *Server) opsChatView(c *gin.Context) {
	if cu, id, ok := s.myDealID(c); ok {
		out, err := s.App.PersonOpsChatOf(c, cu, id, queryInt(c, "before"))
		reply(c, out, err)
	}
}

func (s *Server) opsChatSend(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in app.DealIn
	if !ok || !bind(c, &in) {
		return
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.SendOpsChat(c, cu, id, in)
	reply(c, out, err)
}

func (s *Server) opsChatPhoto(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in app.DealPhotoIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SendOpsChatPhoto(c, cu, id, in)
	reply(c, out, err)
}

func (s *Server) opsChatRead(c *gin.Context) {
	p, id, ok := s.opsChatThread(c)
	if !ok {
		return
	}
	if to, ok := readUpTo(c); ok {
		r, err := s.App.ReadDeal(c, p, id, to)
		reply(c, r, err)
	}
}

func (s *Server) opsChatBlock(c *gin.Context) {
	cu, id, ok := s.myDealID(c)
	var in struct {
		On bool `json:"on"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.BlockOpsChat(c, cu, id, in.On))
}

func (s *Server) opsChatReport(c *gin.Context) {
	p, _, ok := s.opsChatThread(c)
	var in dealReport
	if !ok || !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ReportHire(c, app.Reporter{CustomerID: p.CustomerID},
		app.ReportIn{Kind: "deal", ID: in.MessageID, Reason: in.Reason, Note: in.Note}))
}

func (s *Server) opsChatTyping(c *gin.Context) {
	if cu, id, ok := s.myDealID(c); ok {
		reply(c, gin.H{"ok": true}, s.App.CustomerTyping(typingCtx(c), cu, app.InboxOps, id))
	}
}

// ---- the back office: 社区 → 冷启动 → 私聊 ----

func (s *Server) opsChatAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/ops/chats", s.adminOpsChats)
	admin.GET("/ops/chats/:tid", s.adminOpsChat)
	admin.POST("/ops/chats/:tid/messages", s.adminOpsChatSend)
	admin.POST("/ops/chats/:tid/handback", s.adminOpsChatHandback)
	admin.POST("/ops/support/:tid/handback", s.adminSupportHandback)
}

func (s *Server) adminOpsChats(c *gin.Context) {
	f, err := opsChatFilter(c)
	if err != nil {
		fail(c, err)
		return
	}
	l, more, err := s.App.AdminOpsChats(c, f)
	reply(c, gin.H{"chats": l, "more": more}, err)
}

func (s *Server) adminOpsChat(c *gin.Context) {
	id, ok := idParam(c, "tid")
	if !ok {
		return
	}
	v, err := s.App.AdminOpsChat(c, id, queryInt(c, "before"))
	reply(c, v, err)
}

func (s *Server) adminOpsChatSend(c *gin.Context) {
	id, ok := idParam(c, "tid")
	if !ok {
		return
	}
	var in app.OpsChatMsgIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.AdminOpsChatSend(c, adminActor(c), id, in)
	reply(c, out, err)
}

func (s *Server) adminOpsChatHandback(c *gin.Context) {
	id, found := idParam(c, "tid")
	if !found {
		return
	}
	ok(c, s.App.AdminOpsChatHandback(c, adminActor(c), id))
}

// ---- 平台客服由程序接着回 (app/ops_support.go, YY49, YY50) ----

func (s *Server) opsSupportRoutes(g *gin.RouterGroup) {
	s.opsHandle(g, "GET", "/support/threads", classRead, "support", "The platform's support conversations, newest first; status=open|resolved|all, unread=1, human=yes|no", s.opsSupportThreads)
	s.opsHandle(g, "GET", "/support/threads/:id/messages", classRead, "support", "A support conversation and its messages (before= older ones); reading it reads them while the key has it", s.opsSupportMessages)
	s.opsHandle(g, "POST", "/support/threads/:id/messages", classWrite, "support", "Answer as the platform (body; ai=true when a model wrote it)", s.opsSupportSend)
	s.opsHandle(g, "POST", "/support/threads/:id/handoff", classWrite, "support", "Give a support conversation to the platform's people: the key reads it only from then on", s.opsSupportHandoff)
}

func (s *Server) opsSupportThreads(c *gin.Context) {
	l, more, err := s.App.OpsSupportThreads(c, app.OpsSupportFilter{Status: c.Query("status"), Unread: c.Query("unread") == "1" || c.Query("unread") == "true",
		Human: c.Query("human"), Offset: int(queryInt(c, "offset"))})
	reply(c, gin.H{"threads": l, "more": more}, err)
}

func (s *Server) opsSupportMessages(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.OpsSupportOf(c, id, queryInt(c, "before"))
	reply(c, v, err)
}

func (s *Server) opsSupportSend(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.OpsSupportIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.OpsSupportSend(c, opsKeyOf(c), id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, out)
}

func (s *Server) opsSupportHandoff(c *gin.Context) {
	id, found := idParam(c, "id")
	if !found {
		return
	}
	ok(c, s.App.OpsSupportHandoff(c, opsKeyOf(c), id))
}

func (s *Server) adminSupportHandback(c *gin.Context) {
	id, found := idParam(c, "tid")
	if !found {
		return
	}
	ok(c, s.App.AdminSupportHandback(c, adminActor(c), id))
}
