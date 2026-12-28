package httpapi

// 平台运营接口第四批上① (docs/OPS_API_DESIGN.md §10): the directory's
// entries a key puts in, and the back office's 黄页 › 导入.

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

func (s *Server) opsDirectoryRoutes(g *gin.RouterGroup) {
	s.opsHandle(g, "GET", "/directory/categories", classRead, "directory", "The categories an entry may be put in", s.opsYpCategories)
	s.opsHandle(g, "POST", "/directory/entries", classWrite, "directory",
		"Put a shop or an institution in the directory; one that may be there already waits in the back office (DUPLICATE)", s.opsCreateYp)
	s.opsHandle(g, "GET", "/directory/entries", classRead, "directory", "The entries this key put in, newest first; state= one kind; before= the last one read", s.opsYps)
	s.opsHandle(g, "GET", "/directory/entries/:code", classRead, "directory", "One entry this key put in, and where it stands", s.opsYp)
	s.opsHandle(g, "DELETE", "/directory/entries/:code", classWrite, "directory", "Take back an entry this key put in, while nobody claimed it", s.opsDeleteYp)
}

func (s *Server) opsYpCategories(c *gin.Context) {
	l, err := s.App.OpsYpCategories(c)
	reply(c, gin.H{"categories": l}, err)
}

func (s *Server) opsCreateYp(c *gin.Context) {
	var in app.OpsYpIn
	if !bind(c, &in) {
		return
	}
	saved, err := s.App.OpsCreateYp(c, opsKeyOf(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	status := http.StatusCreated
	if saved.Existing {
		status = http.StatusOK
	}
	c.JSON(status, gin.H{"entry": saved})
}

func (s *Server) opsYps(c *gin.Context) {
	l, more, err := s.App.OpsYps(c, opsKeyOf(c), c.Query("state"), queryInt(c, "before"), int(queryInt(c, "offset")))
	reply(c, gin.H{"entries": l, "more": more}, err)
}

func (s *Server) opsYp(c *gin.Context) {
	e, err := s.App.OpsYpOf(c, opsKeyOf(c), c.Param("code"))
	reply(c, gin.H{"entry": e}, err)
}

func (s *Server) opsDeleteYp(c *gin.Context) {
	reply(c, gin.H{"ok": true}, s.App.OpsDeleteYp(c, opsKeyOf(c), c.Param("code")))
}

// ---- the back office: 黄页 › 导入, 冷启动's list of what was put in ----

func (s *Server) opsDirectoryAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/ops/directory", s.adminOpsYps)
	admin.GET("/community/yp-imports", s.adminOpsYpHeld)
	admin.POST("/community/yp-imports/:id/merge", s.adminOpsYpMerge)
	admin.POST("/community/yp-imports/:id/create", s.adminOpsYpCreate)
	admin.POST("/community/yp-imports/:id/drop", s.adminOpsYpDrop)
}

func (s *Server) adminOpsYps(c *gin.Context) {
	l, more, err := s.App.AdminOpsYps(c, queryInt(c, "key_id"), c.Query("state"), queryInt(c, "before"))
	reply(c, gin.H{"entries": l, "more": more}, err)
}

func (s *Server) adminOpsYpHeld(c *gin.Context) {
	l, more, err := s.App.AdminOpsYpHeld(c, c.Query("status"), int(queryInt(c, "offset")))
	reply(c, gin.H{"held": l, "more": more}, err)
}

type heldDecision struct {
	Code string `json:"code"`
	Note string `json:"note"`
}

func (s *Server) adminOpsYpMerge(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in heldDecision
	if !bind(c, &in) {
		return
	}
	m, err := s.App.AdminOpsYpMerge(c, adminActor(c), id, in.Code, in.Note)
	reply(c, gin.H{"merged": m}, err)
}

func (s *Server) adminOpsYpCreate(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in heldDecision
	if !bind(c, &in) {
		return
	}
	saved, err := s.App.AdminOpsYpCreate(c, adminActor(c), id, in.Note)
	reply(c, gin.H{"entry": saved}, err)
}

func (s *Server) adminOpsYpDrop(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in heldDecision
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminOpsYpDrop(c, adminActor(c), id, in.Note))
}
