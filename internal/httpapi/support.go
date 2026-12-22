package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Platform support (internal/app/support.go): customers and stores write to
// the platform, whose administrators answer from /admin/support.

// ---- customer ----

func (s *Server) customerSupport(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		v, err := s.App.SupportOf(c, app.CustomerParty(cu.ID), true)
		reply(c, v, err)
	}
}

func (s *Server) customerSupportRead(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		if to, ok := readUpTo(c); ok {
			r, err := s.App.ReadSupport(c, app.CustomerParty(cu.ID), false, to, 0)
			reply(c, r, err)
		}
	}
}

func (s *Server) customerSupportImage(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	if body, ok := pictureBody(c, app.UploadActor{Type: "customer", ID: cu.ID}); ok {
		token, err := s.App.AddSupportImage(c, app.CustomerParty(cu.ID), false, body)
		reply(c, gin.H{"token": token}, err)
	}
}

// ---- store ----

// storeSupportLogin is the store's page for its messages with the
// platform, as its own account: the chat account answers customers and is
// for those who may (CODEX_REVIEW_979ad91 H2).
func (s *Server) storeSupportLogin(c *gin.Context) {
	if bid, ok := branchScope(c, pSupport); ok {
		c.JSON(200, s.App.StoreDeskLogin(bid))
	}
}

func (s *Server) storeSupport(c *gin.Context) {
	if bid, ok := branchScope(c, pSupport); ok {
		v, err := s.App.SupportOf(c, app.StoreParty(bid), false)
		reply(c, v, err)
	}
}

func (s *Server) storeSupportRead(c *gin.Context) {
	if bid, ok := branchScope(c, pSupport); ok {
		if to, ok := readUpTo(c); ok {
			r, err := s.App.ReadSupport(c, app.StoreParty(bid), false, to, currentUser(c).ID)
			reply(c, r, err)
		}
	}
}

func (s *Server) storeSupportImage(c *gin.Context) {
	bid, ok := branchScope(c, pSupport)
	if !ok {
		return
	}
	if body, ok := pictureBody(c, uploadActor(c, "staff")); ok {
		token, err := s.App.AddSupportImage(c, app.StoreParty(bid), false, body)
		reply(c, gin.H{"token": token}, err)
	}
}

// ---- platform ----

func (s *Server) adminSupport(c *gin.Context) {
	l, err := s.App.AdminSupport(c, app.SupportFilter{Q: c.Query("q"), Who: c.Query("who"), Unread: c.Query("unread") == "1",
		Open: c.Query("open") == "1", Need: c.Query("need") == "1", Bot: c.Query("bot") == "1", Waiting: c.Query("waiting") == "1",
		Page: queryPage(c)})
	reply(c, gin.H{"list": l}, err)
}

func (s *Server) adminSupportUnread(c *gin.Context) {
	n, err := s.App.AdminSupportUnread(c)
	reply(c, gin.H{"unread": n}, err)
}

func (s *Server) adminSupportLogin(c *gin.Context) {
	c.JSON(200, s.App.PlatformChatLogin())
}

func (s *Server) adminSupportChat(c *gin.Context) {
	v, err := s.App.AdminSupportChat(c, c.Param("party"))
	reply(c, v, err)
}

func (s *Server) adminSupportRead(c *gin.Context) {
	if to, ok := readUpTo(c); ok {
		r, err := s.App.ReadSupport(c, c.Param("party"), true, to, currentUser(c).ID)
		reply(c, r, err)
	}
}

// adminSupportMark is the platform's "标为未读" (docs/READ_RECEIPT_DESIGN.md §6.3).
func (s *Server) adminSupportMark(c *gin.Context) {
	var in struct {
		Unread bool `json:"unread"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.MarkSupport(c, c.Param("party"), currentUser(c).ID, in.Unread))
	}
}

// adminSupportSkip is "不用回" at the support desk (docs/READ_RECEIPT_DESIGN.md §6.2).
func (s *Server) adminSupportSkip(c *gin.Context) {
	reply(c, gin.H{"ok": true}, s.App.SkipSupport(c, c.Param("party")))
}

// adminSupportReads is the panel "这个会话谁看过" (§6.1, §10).
func (s *Server) adminSupportReads(c *gin.Context) {
	r, err := s.App.SupportReads(c, c.Param("party"))
	reply(c, r, err)
}

func (s *Server) adminSupportReadAll(c *gin.Context) {
	n, err := s.App.ReadAllSupport(c, currentUser(c).ID)
	reply(c, gin.H{"read": n}, err)
}

func (s *Server) adminSupportImage(c *gin.Context) {
	if body, ok := pictureBody(c, uploadActor(c, "admin")); ok {
		token, err := s.App.AddSupportImage(c, c.Param("party"), true, body)
		reply(c, gin.H{"token": token}, err)
	}
}

func (s *Server) adminSupportResolve(c *gin.Context) {
	var in struct {
		Resolved bool `json:"resolved"`
	}
	if bind(c, &in) {
		reply(c, gin.H{"ok": true}, s.App.AdminResolveSupport(c, adminActor(c), c.Param("party"), in.Resolved))
	}
}
