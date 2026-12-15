package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The message assistant (internal/app/assist*.go,
// docs/MESSAGE_ASSISTANT_DESIGN.md §12.3). The customer's side has no route
// of its own: a button under the assistant's message is an ordinary message.

var pAssistant = need(app.PermChatAssistant)

func (s *Server) assistantRoutes(auth, admin *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/assistant", s.storeAssistant)
	auth.PUT("/merchant/branches/:bid/assistant", s.saveStoreAssistant)
	auth.GET("/merchant/branches/:bid/assistant/faqs", s.storeAssistFAQs)
	auth.POST("/merchant/branches/:bid/assistant/faqs", s.saveStoreAssistFAQ)
	auth.PUT("/merchant/branches/:bid/assistant/faqs/:id", s.saveStoreAssistFAQ)
	auth.DELETE("/merchant/branches/:bid/assistant/faqs/:id", s.deleteStoreAssistFAQ)
	auth.POST("/merchant/branches/:bid/assistant/try", s.storeAssistTry)
	auth.GET("/merchant/branches/:bid/assistant/stats", s.storeAssistStats)
	auth.GET("/merchant/branches/:bid/chats/:cid/cases", s.looks(app.ViewStoreChat), s.storeChatCases)
	auth.POST("/merchant/branches/:bid/assist-cases/:id", s.storeAssistAct)

	admin.GET("/assistant", s.adminAssistant)
	admin.PUT("/assistant", s.adminSaveAssistant)
	admin.GET("/assistant/faqs", s.adminAssistFAQs)
	admin.POST("/assistant/faqs", s.adminSaveAssistFAQ)
	admin.PUT("/assistant/faqs/:id", s.adminSaveAssistFAQ)
	admin.DELETE("/assistant/faqs/:id", s.adminDeleteAssistFAQ)
	admin.GET("/assistant/stats", s.adminAssistStats)
	admin.GET("/assistant/cases", s.adminAssistCases)
	admin.GET("/assistant/cases/:id", s.looks(app.ViewAssistCase), s.adminAssistCase)
	admin.POST("/assistant/try", s.adminAssistTry)
	s.assistModelRoutes(admin)
	s.assistPlatformRoutes(admin)
	s.assistKBRoutes(auth, admin)
	admin.POST("/support/:party/cases/:id", s.adminSupportAssistAct)
	admin.GET("/support-threads/:id", s.adminSupportThreadRef)
}

// ---- a store's settings ----

func (s *Server) storeAssistant(c *gin.Context) {
	bid, ok := branchScope(c, pAssistant)
	if !ok {
		return
	}
	set, err := s.App.AssistSettingsOf(c, bid)
	var faqs []app.AssistFAQ
	if err == nil {
		faqs, err = s.App.AssistFAQs(c, bid)
	}
	reply(c, gin.H{"settings": set, "faqs": faqs, "platform": s.App.AssistPlatform()}, err)
}

func (s *Server) saveStoreAssistant(c *gin.Context) {
	bid, ok := branchScope(c, pAssistant)
	if !ok {
		return
	}
	// a save from a page that does not know a setting yet keeps it as it is
	var in app.AssistSettings
	cur, err := s.App.AssistSettingsOf(c, bid)
	if err != nil {
		// not read: saving would switch off what the page did not send (B30-11)
		fail(c, err)
		return
	}
	in.Promote, in.LearnReview, in.Remember = cur.Promote, cur.LearnReview, cur.Remember
	if !bind(c, &in) {
		return
	}
	set, err := s.App.SaveAssistSettings(c, bid, currentUser(c).ID, in)
	reply(c, set, err)
}

func (s *Server) storeAssistFAQs(c *gin.Context) {
	if bid, ok := branchScope(c, pAssistant); ok {
		faqs, err := s.App.AssistFAQs(c, bid)
		reply(c, gin.H{"faqs": faqs}, err)
	}
}

func (s *Server) saveStoreAssistFAQ(c *gin.Context) {
	bid, ok := branchScope(c, pAssistant)
	var in app.AssistFAQ
	if !ok || !bind(c, &in) {
		return
	}
	in.ID = 0
	if c.Param("id") != "" {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		in.ID = id
	}
	f, err := s.App.SaveAssistFAQ(c, bid, currentUser(c).ID, in)
	reply(c, f, err)
}

func (s *Server) deleteStoreAssistFAQ(c *gin.Context) {
	bid, ok := branchScope(c, pAssistant)
	if !ok {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteAssistFAQ(c, bid, currentUser(c).ID, id))
	}
}

func (s *Server) storeAssistTry(c *gin.Context) {
	bid, ok := branchScope(c, pAssistant)
	var in app.AssistTryIn
	if !ok || !bind(c, &in) {
		return
	}
	u := currentUser(c)
	name := u.DisplayName
	if name == "" {
		name = u.Username
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.AssistTry(c, bid, u.ID, "staff", name, in)
	reply(c, out, err)
}

func (s *Server) storeAssistStats(c *gin.Context) {
	if bid, ok := branchScope(c, pAssistant); ok {
		st, err := s.App.StoreAssistStats(c, bid)
		reply(c, st, err)
	}
}

// ---- the desk ----

func (s *Server) storeChatCases(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	if cid, ok := idParam(c, "cid"); ok && s.chatInView(c, bid, cid) {
		cases, err := s.App.StoreChatCases(c, bid, cid)
		reply(c, gin.H{"cases": cases}, err)
	}
}

func (s *Server) storeAssistAct(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	var in app.AssistAction
	if !ok || !bind(c, &in) {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	cid, err := s.App.AssistCaseCustomer(c, bid, id)
	if err != nil {
		fail(c, err)
		return
	}
	if !s.chatInView(c, bid, cid) {
		return
	}
	v, err := s.App.ActOnAssistCase(c, "store", bid, id, currentUser(c).ID, in)
	reply(c, v, err)
}

// ---- the platform ----

func (s *Server) adminAssistant(c *gin.Context) {
	v, err := s.App.AdminAssistantSettings(c)
	reply(c, v, err)
}

func (s *Server) adminSaveAssistant(c *gin.Context) {
	var in struct {
		Settings map[string]string `json:"settings"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminSaveAssistant(c, adminActor(c), in.Settings)
	reply(c, v, err)
}

func (s *Server) adminAssistFAQs(c *gin.Context) {
	faqs, err := s.App.AssistFAQs(c, 0)
	reply(c, gin.H{"faqs": faqs}, err)
}

func (s *Server) adminSaveAssistFAQ(c *gin.Context) {
	var in app.AssistFAQ
	if !bind(c, &in) {
		return
	}
	in.ID = 0
	if c.Param("id") != "" {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		in.ID = id
	}
	f, err := s.App.SaveAssistFAQ(c, 0, currentUser(c).ID, in)
	reply(c, f, err)
}

func (s *Server) adminDeleteAssistFAQ(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		reply(c, gin.H{"ok": true}, s.App.DeleteAssistFAQ(c, 0, currentUser(c).ID, id))
	}
}

func (s *Server) adminAssistStats(c *gin.Context) {
	st, err := s.App.AdminAssistStats(c, c.Query("kind"), int(queryInt(c, "days")))
	reply(c, st, err)
}

func (s *Server) adminAssistCases(c *gin.Context) {
	rating := c.DefaultQuery("rating", "bad")
	list, total, err := s.App.AdminAssistCases(c, c.Query("kind"), rating, queryPage(c))
	reply(c, gin.H{"cases": list, "total": total}, err)
}

func (s *Server) adminAssistCase(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		v, err := s.App.AdminAssistCase(c, adminActor(c), id)
		reply(c, v, err)
	}
}

func (s *Server) adminAssistTry(c *gin.Context) {
	var in app.AssistTryIn
	if !bind(c, &in) {
		return
	}
	u := currentUser(c)
	name := u.DisplayName
	if name == "" {
		name = u.Username
	}
	if in.Lang == "" {
		in.Lang = reqLang(c)
	}
	out, err := s.App.AssistTry(c, 0, u.ID, "admin", name, in)
	reply(c, out, err)
}

func (s *Server) adminSupportAssistAct(c *gin.Context) {
	var in app.AssistAction
	if !bind(c, &in) {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		v, err := s.App.ActOnSupportCase(c, c.Param("party"), id, currentUser(c).ID, in)
		reply(c, v, err)
	}
}

func (s *Server) adminSupportThreadRef(c *gin.Context) {
	if id, ok := idParam(c, "id"); ok {
		v, err := s.App.SupportThreadRef(c, id, queryInt(c, "msg"))
		reply(c, v, err)
	}
}
