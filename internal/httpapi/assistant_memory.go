package httpapi

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// What the message assistant remembers of the customers
// (internal/app/assist_memory.go, docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6.4):
// the staff who answer messages see it beside the conversation and may
// delete it; the customer sees and deletes it on their own page.

func (s *Server) assistMemoryRoutes(api, auth, admin *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/customer/assistant-memories", s.myMemories)
	api.DELETE("/customer/assistant-memories", w, s.forgetMyMemories)
	api.DELETE("/customer/assistant-memories/:id", w, s.forgetMyMemories)

	auth.GET("/merchant/branches/:bid/chats/:cid/memories", s.looks(app.ViewStoreChat), s.storeMemories)
	auth.DELETE("/merchant/branches/:bid/chats/:cid/memories", s.deleteStoreMemory)
	auth.DELETE("/merchant/branches/:bid/chats/:cid/memories/:id", s.deleteStoreMemory)
	auth.GET("/merchant/branches/:bid/assistant/memory-people", s.storeMemoryPeople)

	admin.GET("/support/:party/memories", s.supportLook, s.adminSupportMemories)
	admin.DELETE("/support/:party/memories", s.adminDeleteSupportMemory)
	admin.DELETE("/support/:party/memories/:id", s.adminDeleteSupportMemory)
}

// ---- the store ----

func (s *Server) storeMemories(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	cid, ok := idParam(c, "cid")
	if !ok || !s.chatInView(c, bid, cid) {
		return
	}
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	list, err := s.App.StoreMemories(c, bid, cid, brands)
	if err != nil {
		fail(c, err)
		return
	}
	set, err := s.App.AssistSettingsOf(c, bid)
	reply(c, gin.H{"memories": list, "on": err == nil && set.Remember && s.App.AssistPlatform().Memory}, err)
}

func (s *Server) deleteStoreMemory(c *gin.Context) {
	bid, ok := branchScope(c, pChat)
	if !ok {
		return
	}
	cid, ok := idParam(c, "cid")
	if !ok || !s.chatInView(c, bid, cid) {
		return
	}
	var id int64
	if c.Param("id") != "" {
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteStoreMemory(c, bid, cid, id, currentUser(c).ID, brands))
}

func (s *Server) storeMemoryPeople(c *gin.Context) {
	if bid, ok := branchScope(c, pAssistant); ok {
		list, err := s.App.MemoryPeople(c, bid)
		reply(c, gin.H{"people": list}, err)
	}
}

// ---- the customer ----

func (s *Server) myMemories(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		list, err := s.App.MyMemories(c, cu.ID)
		reply(c, gin.H{"stores": list}, err)
	}
}

// forgetMyMemories deletes one memory (/:id), or all one store remembers
// (?branch=, 0 for the platform's support).
func (s *Server) forgetMyMemories(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	var id, branch int64
	if c.Param("id") != "" {
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	} else {
		// 0 is the platform's support: a branch that is not a number is not
		// taken for it (review 5b80f72 B30-10)
		var err error
		if branch, err = strconv.ParseInt(c.Query("branch"), 10, 64); err != nil || branch < 0 {
			fail(c, app.ErrValidation("branch is required"))
			return
		}
	}
	reply(c, gin.H{"ok": true}, s.App.ForgetMyMemory(c, cu.ID, id, branch))
}

// ---- the platform's support ----

// supportCustomer is the customer a support conversation is with.
func supportCustomer(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimPrefix(c.Param("party"), "c_"), 10, 64)
	if !strings.HasPrefix(c.Param("party"), "c_") || err != nil || id <= 0 {
		fail(c, app.ErrNotFound)
		return 0, false
	}
	return id, true
}

func (s *Server) adminSupportMemories(c *gin.Context) {
	if cid, ok := supportCustomer(c); ok {
		list, err := s.App.SupportMemories(c, cid)
		reply(c, gin.H{"memories": list, "on": s.App.AssistPlatform().Memory}, err)
	}
}

func (s *Server) adminDeleteSupportMemory(c *gin.Context) {
	cid, ok := supportCustomer(c)
	if !ok {
		return
	}
	var id int64
	if c.Param("id") != "" {
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	reply(c, gin.H{"ok": true}, s.App.DeleteSupportMemory(c, adminActor(c), cid, id))
}
