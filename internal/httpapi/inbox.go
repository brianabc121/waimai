package httpapi

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The customer's inbox (internal/app/inbox.go, docs/IM_UX_DESIGN.md §5): all
// their conversations in one list, and what they set for each.

func (s *Server) inboxRoutes(api *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/customer/inbox", s.customerInbox)
	api.PUT("/customer/inbox/:kind/:id", w, s.customerInboxPref)
}

// customerInbox: ?site=<slug> on a store's own page keeps to that store;
// a change answers with the list as it is now.
func (s *Server) customerInbox(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	s.inbox(c, cu.ID)
}

func (s *Server) inbox(c *gin.Context, customerID int64) {
	var scope *app.InboxScope
	if slug := c.Query("site"); slug != "" {
		var err error
		if scope, err = s.App.InboxScopeOf(c, slug); err != nil {
			fail(c, err)
			return
		}
	}
	in, err := s.App.CustomerInbox(c, customerID, scope)
	reply(c, in, err)
}

func (s *Server) customerInboxPref(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		fail(c, app.ErrValidation("bad id"))
		return
	}
	var in app.InboxPrefIn
	if !bind(c, &in) {
		return
	}
	if err := s.App.SetInboxPref(c, cu.ID, c.Param("kind"), id, in); err != nil {
		fail(c, err)
		return
	}
	s.inbox(c, cu.ID)
}
