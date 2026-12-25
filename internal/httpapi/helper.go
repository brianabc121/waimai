package httpapi

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The helper (internal/app/helper.go, docs/HELPER_DESIGN.md §16.3): the
// catalog of a side, open to everybody, and a person's own switch, place and
// look. Customers keep theirs by their customer account; the back office,
// head office and workbench by the staff account, one row for all three.
// Visitors keep theirs in the browser.

func (s *Server) helperRoutes(api, auth *gin.RouterGroup) {
	api.GET("/help/catalog", s.helperCatalog)
	w := s.limit(s.publicWrites)
	api.GET("/customer/helper", s.customerHelper)
	api.PUT("/customer/helper", w, s.customerSaveHelper)
	auth.GET("/help/me", s.staffHelper)
	auth.PUT("/help/me", s.staffSaveHelper)
}

// helperCatalog: a side's catalog with the platform's switches. It changes
// only with a new build or a switch, so the browser asks with the ETag it
// has and mostly gets 304.
func (s *Server) helperCatalog(c *gin.Context) {
	side := c.Query("side")
	b, version, err := s.App.HelperCatalog(side)
	if err != nil {
		fail(c, err)
		return
	}
	sw := s.App.HelperSwitchesFor(side)
	etag := fmt.Sprintf(`W/"%s-%t-%s"`, version, sw.On, sw.Look)
	c.Header("ETag", etag)
	c.Header("Cache-Control", "no-cache")
	if c.GetHeader("If-None-Match") == etag {
		c.Status(http.StatusNotModified)
		return
	}
	head := fmt.Sprintf(`{"on":%t,"look":%q,`, sw.On, sw.Look)
	c.Data(http.StatusOK, "application/json; charset=utf-8", append([]byte(head), b[1:]...))
}

func (s *Server) customerHelper(c *gin.Context) {
	if cu, ok := s.me(c); ok {
		out, err := s.App.HelperPrefsOf(c, "customer", cu.ID)
		reply(c, out, err)
	}
}

func (s *Server) customerSaveHelper(c *gin.Context) {
	cu, ok := s.me(c)
	var in app.HelperPrefsIn
	if !ok || !bind(c, &in) {
		return
	}
	out, err := s.App.SaveHelperPrefs(c, "customer", cu.ID, in)
	reply(c, out, err)
}

// staffKind: a platform administrator looking at a store keeps their own
// choices, not the store's people's.
func staffKind(u *app.User) string {
	if u.Entry == app.EntryAdmin || u.PlatformView() {
		return "admin"
	}
	return "staff"
}

func (s *Server) staffHelper(c *gin.Context) {
	u := currentUser(c)
	out, err := s.App.HelperPrefsOf(c, staffKind(u), u.ID)
	reply(c, out, err)
}

func (s *Server) staffSaveHelper(c *gin.Context) {
	u := currentUser(c)
	var in app.HelperPrefsIn
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveHelperPrefs(c, staffKind(u), u.ID, in)
	reply(c, out, err)
}
