package httpapi

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The customer's inbox (internal/app/inbox.go, docs/IM_UX_DESIGN.md §5): all
// their conversations in one list, and what they set for each.

func (s *Server) inboxRoutes(api *gin.RouterGroup) {
	w := s.limit(s.publicWrites)
	api.GET("/customer/inbox", s.customerInbox)
	api.PUT("/customer/inbox/:kind/:id", w, s.customerInboxPref)
	// 全部标为已读 (docs/READ_RECEIPT_DESIGN.md §9)
	api.POST("/customer/inbox/read-all", w, s.customerInboxReadAll)
	// searching all of them, or one (internal/app/conv_find.go)
	api.GET("/customer/inbox/search", s.limit(s.publicWrites), s.inboxSearch)
	api.GET("/customer/inbox/:kind/:id/find", s.limit(s.publicWrites), s.convFind)
	api.GET("/customer/inbox/:kind/:id/media", s.convMedia)
}

func (s *Server) inboxSearch(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	found, err := s.App.FindInConvs(c, cu.ID, app.ConvFind{Q: c.Query("q"), Type: c.Query("type"), Limit: 60})
	reply(c, found, err)
}

// convFind: ?q= in one conversation, or ?type= (photo, link, card) page by
// page from ?before= for its "媒体、链接和卡片"
func (s *Server) convFind(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := s.convParam(c, cu.ID)
	if !ok {
		return
	}
	f := app.ConvFind{Q: c.Query("q"), Type: c.Query("type"), Kind: c.Param("kind"), ID: id, Limit: 300}
	if f.Q == "" {
		f.Limit = 60 // a page of the media
	}
	if b := c.Query("before"); b != "" {
		var err error
		if f.Before, err = time.Parse(time.RFC3339Nano, b); err != nil {
			fail(c, app.ErrValidation("bad time"))
			return
		}
	}
	found, err := s.App.FindInConvs(c, cu.ID, f)
	reply(c, found, err)
}

// convMedia: what the conversation's information page counts and shows
func (s *Server) convMedia(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := s.convParam(c, cu.ID)
	if !ok {
		return
	}
	n, latest, err := s.App.CountInConv(c, cu.ID, c.Param("kind"), id)
	reply(c, gin.H{"count": n, "latest": latest}, err)
}

// customerInbox: ?site=<slug> on a store's own page keeps to that store;
// a change answers with the list as it is now. With ?conv=<kind>:<id>, as
// often as there are any, only those rows and the numbers of the whole list:
// the ones a hint named (docs/IM_PERF_DESIGN.md LT9).
func (s *Server) customerInbox(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	if keys := c.QueryArray("conv"); len(keys) > 0 {
		s.inboxRows(c, cu.ID, keys)
		return
	}
	s.inbox(c, cu.ID)
}

// inboxScope is the store's own page ?site= names, or nil.
func (s *Server) inboxScope(c *gin.Context) (*app.InboxScope, bool) {
	slug := c.Query("site")
	if slug == "" {
		return nil, true
	}
	scope, err := s.App.InboxScopeOf(c, slug)
	if err != nil {
		fail(c, err)
		return nil, false
	}
	return scope, true
}

func (s *Server) inbox(c *gin.Context, customerID int64) {
	scope, ok := s.inboxScope(c)
	if !ok {
		return
	}
	in, err := s.App.CustomerInbox(c, customerID, scope)
	reply(c, in, err)
}

// inboxRowsMost is how many rows are read by name; a page with more to read
// reads the whole list.
const inboxRowsMost = 40

func (s *Server) inboxRows(c *gin.Context, customerID int64, keys []string) {
	if len(keys) > inboxRowsMost {
		fail(c, app.ErrValidation("at most 40 conversations"))
		return
	}
	scope, ok := s.inboxScope(c)
	if !ok {
		return
	}
	convs := make([]app.InboxConv, 0, len(keys))
	for _, k := range keys {
		kind, key, _ := strings.Cut(k, ":")
		conv := app.InboxConv{Kind: kind}
		if kind == app.InboxRider {
			id, err := s.App.CustomerOrderOfNo(c, customerID, key)
			if errors.Is(err, app.ErrNotFound) {
				continue // not theirs, or gone: no row
			}
			if err != nil {
				fail(c, err)
				return
			}
			conv.ID = id
		} else if key != "" {
			id, err := strconv.ParseInt(key, 10, 64)
			if err != nil {
				fail(c, app.ErrValidation("bad id"))
				return
			}
			conv.ID = id
		}
		convs = append(convs, conv)
	}
	in, err := s.App.InboxRowsOf(c, customerID, scope, convs)
	reply(c, in, err)
}

// customerInboxReadAll reads every conversation of the list in view ({"archived": true}: the archive) and answers with the list.
func (s *Server) customerInboxReadAll(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	var in struct {
		Archived bool `json:"archived"`
	}
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	scope, ok := s.inboxScope(c)
	if !ok {
		return
	}
	if _, err := s.App.ReadAllInbox(c, cu.ID, scope, in.Archived); err != nil {
		fail(c, err)
		return
	}
	s.inbox(c, cu.ID)
}

func (s *Server) customerInboxPref(c *gin.Context) {
	cu, ok := s.me(c)
	if !ok {
		return
	}
	id, ok := s.convParam(c, cu.ID)
	if !ok {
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

// convParam is the conversation a customer's page names in :kind/:id: its
// number, or for a rider chat its order's number, the customer knowing no
// internal order ids (docs/ORDER_NO_DESIGN.md §5.2).
func (s *Server) convParam(c *gin.Context, customerID int64) (int64, bool) {
	if c.Param("kind") == app.InboxRider {
		id, err := s.App.CustomerOrderOfNo(c, customerID, c.Param("id"))
		if err != nil {
			fail(c, err)
			return 0, false
		}
		return id, true
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		fail(c, app.ErrValidation("bad id"))
		return 0, false
	}
	return id, true
}
