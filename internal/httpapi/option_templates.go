package httpapi

import (
	"context"
	"log"

	"github.com/brianabc121/waimai/internal/app"

	"github.com/gin-gonic/gin"
)

// Option templates (docs/OPTION_TEMPLATE_DESIGN.md): the store's own routes
// and the platform's, on the same handlers.

func (s *Server) optionTemplateRoutes(auth, admin *gin.RouterGroup) {
	for _, r := range []struct {
		g     *gin.RouterGroup
		base  string
		admin bool
	}{{auth, "/merchant/branches/:bid", false}, {admin, "/branches/:bid", true}} {
		h := tplHandlers{s, r.admin}
		r.g.GET(r.base+"/option-templates", h.list)
		r.g.GET(r.base+"/option-templates/starters", h.starters)
		r.g.POST(r.base+"/option-templates/starters", s.menuChanged, h.addStarters)
		r.g.POST(r.base+"/option-templates", s.menuChanged, h.save)
		r.g.PUT(r.base+"/option-templates/:id", s.menuChanged, h.save)
		r.g.DELETE(r.base+"/option-templates/:id", s.menuChanged, h.remove)
		r.g.PUT(r.base+"/option-template-order", h.reorder)
		r.g.PUT(r.base+"/option-templates/:id/items", s.menuChanged, h.items)
	}
}

type tplHandlers struct {
	s     *Server
	admin bool
}

// scope reads the store and checks who may do this: on the store's side,
// reading needs any back-office role and changing needs menu editing.
func (h tplHandlers) scope(c *gin.Context, write bool) (int64, bool) {
	if !h.admin {
		perms := pAny
		if write {
			perms = pMenuEdit
		}
		return branchScope(c, perms)
	}
	bid, ok := idParam(c, "bid")
	if !ok {
		return 0, false
	}
	var tid int64
	if c.Param("id") != "" {
		if tid, ok = idParam(c, "id"); !ok {
			return 0, false
		}
	}
	// the store is checked here; what was changed is written down once done
	// (done), with the template it was (review 5b80f72 B31-7)
	if err := h.s.App.AdminOptionTemplateChange(c, adminActor(c), bid, tid, ""); err != nil {
		fail(c, err)
		return 0, false
	}
	return bid, true
}

// done answers a change, and on the platform's pages writes it down when it
// was made.
func (h tplHandlers) done(c *gin.Context, bid, tid int64, action string, out any, err error) {
	if err == nil && h.admin {
		// the change is made: it is answered as made whatever becomes of
		// writing it down. Answered with the fault of the writing, the
		// administrator was told "failed" of a template already gone, and
		// trying again was a 404 (review 21f1e0c B31+B32-13). The fault is
		// in the log, with what was not written down.
		if aerr := h.s.App.AdminOptionTemplateChange(context.WithoutCancel(c), adminActor(c), bid, tid, action); aerr != nil {
			log.Printf("option templates: %s of template %d of store %d by administrator %d was not written to the audit log: %v",
				action, tid, bid, adminActor(c).ID, aerr)
		}
	}
	if out == nil {
		ok2(c, err)
		return
	}
	reply(c, out, err)
}

func (h tplHandlers) list(c *gin.Context) {
	bid, ok := h.scope(c, false)
	if !ok {
		return
	}
	l, err := h.s.App.OptionTemplates(c, bid)
	reply(c, gin.H{"templates": l}, err)
}

func (h tplHandlers) starters(c *gin.Context) {
	bid, ok := h.scope(c, false)
	if !ok {
		return
	}
	l, err := h.s.App.StarterOptionTemplates(c, bid)
	reply(c, l, err)
}

func (h tplHandlers) addStarters(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var in struct {
		Keys []string `json:"keys"`
		// Set is an industry whose item note title and tags come too.
		Set string `json:"set"`
	}
	if !bind(c, &in) {
		return
	}
	ids, err := h.s.App.AddStarterTemplates(c, bid, in.Keys, in.Set)
	h.done(c, bid, 0, "option_template.starters", gin.H{"ids": ids}, err)
}

func (h tplHandlers) save(c *gin.Context) {
	action := "option_template.create"
	if c.Param("id") != "" {
		action = "option_template.update"
	}
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	id, ok := optionalID(c)
	if !ok {
		return
	}
	var in app.OptionTemplateInput
	if !bind(c, &in) {
		return
	}
	id, err := h.s.App.SaveOptionTemplate(c, bid, id, in)
	h.done(c, bid, id, action, gin.H{"id": id}, err)
}

func (h tplHandlers) remove(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	h.done(c, bid, id, "option_template.delete", nil, h.s.App.DeleteOptionTemplate(c, bid, id))
}

func (h tplHandlers) reorder(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	h.done(c, bid, 0, "option_template.reorder", nil, h.s.App.ReorderOptionTemplates(c, bid, in.IDs))
}

func (h tplHandlers) items(c *gin.Context) {
	bid, ok := h.scope(c, true)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		ItemIDs []int64 `json:"item_ids"`
	}
	if !bind(c, &in) {
		return
	}
	h.done(c, bid, id, "option_template.items", nil, h.s.App.SetOptionTemplateItems(c, bid, id, in.ItemIDs))
}

// ok2 is ok() for handlers whose own variable is named ok.
func ok2(c *gin.Context, err error) { ok(c, err) }
