package httpapi

import (
	"strconv"
	"strings"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// The assistant's knowledge (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7, §13.4;
// docs/MESSAGE_ASSISTANT_COST_DESIGN.md §10.5): the store's knowledge tab and
// weekly report, the line under an assistant's message on the desk, and the
// platform's limits and compressions.
func (s *Server) assistKBRoutes(auth, admin *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/assistant/knowledge", s.storeKnowledge)
	auth.POST("/merchant/branches/:bid/assistant/knowledge/:id", s.storeKnowledgeAct)
	auth.GET("/merchant/branches/:bid/assistant/weekly", s.storeAssistWeekly)
	auth.POST("/merchant/branches/:bid/assistant/kb-runs/:id/undo", s.storeKBUndo)
	auth.GET("/merchant/branches/:bid/assistant/kb-sources", s.storeKBSources)

	admin.GET("/assistant/kb-limits", s.adminKBLimits)
	admin.PUT("/assistant/kb-limits", s.adminSaveKBDefaults)
	admin.PUT("/assistant/kb-limits/:bid", s.adminSaveKBStore)
	admin.POST("/assistant/kb-compress/:bid", s.adminKBCompress)
	admin.GET("/assistant/kb-runs", s.adminKBRuns)
	admin.POST("/assistant/kb-runs/:id/undo", s.adminKBUndo)
}

func (s *Server) storeKnowledge(c *gin.Context) {
	if bid, ok := branchScope(c, pAssistant); ok {
		k, err := s.App.AssistKnowledgeOf(c, bid)
		reply(c, k, err)
	}
}

func (s *Server) storeKnowledgeAct(c *gin.Context) {
	bid, ok := branchScope(c, pAssistant)
	var in app.KBAction
	if !ok || !bind(c, &in) {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	it, err := s.App.ActOnKB(c, bid, id, currentUser(c).ID, in)
	reply(c, gin.H{"item": it}, err)
}

func (s *Server) storeAssistWeekly(c *gin.Context) {
	if bid, ok := branchScope(c, pAssistant); ok {
		w, err := s.App.AssistWeeklyOf(c, bid)
		reply(c, w, err)
	}
}

type kbUndoIn struct {
	Group int `json:"group"` // 0: the whole run
}

func (s *Server) storeKBUndo(c *gin.Context) {
	bid, ok := branchScope(c, pAssistant)
	var in kbUndoIn
	if !ok || !bind(c, &in) {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		r, err := s.App.UndoKBRun(c, bid, id, in.Group, currentUser(c).ID, nil)
		reply(c, r, err)
	}
}

// storeKBSources says where the learnt pieces under the assistant's
// messages came from: "学到的 · 小林 11-28 的回复".
func (s *Server) storeKBSources(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	var ids []int64
	for _, p := range strings.Split(c.Query("ids"), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil && id > 0 && len(ids) < 100 {
			ids = append(ids, id)
		}
	}
	src, err := s.App.KBSources(c, bid, ids)
	reply(c, gin.H{"sources": src}, err)
}

func (s *Server) adminKBLimits(c *gin.Context) {
	v, err := s.App.AdminKBLimits(c)
	reply(c, v, err)
}

func (s *Server) adminSaveKBDefaults(c *gin.Context) {
	var in app.AssistKBLimits
	if !bind(c, &in) {
		return
	}
	v, err := s.App.AdminSaveKBDefaults(c, adminActor(c), in)
	reply(c, v, err)
}

func (s *Server) adminSaveKBStore(c *gin.Context) {
	var in app.KBStoreLimitsIn
	if !bind(c, &in) {
		return
	}
	if bid, ok := idParam(c, "bid"); ok {
		v, err := s.App.AdminSaveKBStore(c, adminActor(c), bid, in)
		reply(c, v, err)
	}
}

func (s *Server) adminKBCompress(c *gin.Context) {
	if bid, ok := idParam(c, "bid"); ok {
		r, err := s.App.AdminCompressKB(c, adminActor(c), bid)
		reply(c, r, err)
	}
}

func (s *Server) adminKBRuns(c *gin.Context) {
	runs, err := s.App.AdminKBRuns(c, queryInt(c, "branch"))
	reply(c, gin.H{"runs": runs}, err)
}

func (s *Server) adminKBUndo(c *gin.Context) {
	var in kbUndoIn
	if !bind(c, &in) {
		return
	}
	if id, ok := idParam(c, "id"); ok {
		actor := adminActor(c)
		r, err := s.App.UndoKBRun(c, 0, id, in.Group, actor.ID, &actor)
		reply(c, r, err)
	}
}
