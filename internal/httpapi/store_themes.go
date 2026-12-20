package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The store page's templates (docs/STORE_THEME_DESIGN.md §11): the owner's
// look of each channel, for the store or ?brand= one of its brands.

func (s *Server) listStoreThemes(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	list, err := s.App.StoreThemes(c, bid, queryInt(c, "brand"))
	if err != nil {
		fail(c, err)
		return
	}
	// the templates there are, with how many stores show each (the market)
	market, err := s.App.ThemeMarket(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"channels": list, "themes": market})
}

func (s *Server) saveThemeDraft(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	var in app.ThemeLook
	if !bind(c, &in) {
		return
	}
	if err := s.App.SaveThemeDraft(c, bid, queryInt(c, "brand"), c.Param("channel"), in); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// themeAction publishes or discards one channel's draft; check and preview
// take a look (the one being worked on): the check before publishing, and a
// link to look at it for an hour.
func (s *Server) themeAction(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	brand, channel := queryInt(c, "brand"), c.Param("channel")
	switch c.Param("action") {
	case "check", "preview":
		var in app.ThemeLook
		if !bind(c, &in) {
			return
		}
		var out any
		var err error
		if c.Param("action") == "check" {
			out, err = s.App.CheckTheme(c, bid, brand, channel, in)
		} else {
			out, err = s.App.PreviewTheme(c, bid, brand, channel, in, staffActor(c))
		}
		if err != nil {
			fail(c, err)
			return
		}
		c.JSON(200, out)
		return
	}
	var err error
	switch c.Param("action") {
	case "publish":
		err = s.App.PublishTheme(c, bid, brand, channel, staffActor(c))
	case "discard":
		err = s.App.DiscardThemeDraft(c, bid, brand, channel)
	default:
		err = app.ErrNotFound
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// themeHistory are the looks published on a channel before, the live one first.
func (s *Server) themeHistory(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	list, err := s.App.ThemeHistory(c, bid, queryInt(c, "brand"), c.Param("channel"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"history": list})
}

// restoreTheme goes back to a look published before.
func (s *Server) restoreTheme(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	hid, ok := idParam(c, "hid")
	if !ok {
		return
	}
	if err := s.App.RestoreTheme(c, bid, queryInt(c, "brand"), c.Param("channel"), hid, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// themeFit is what the store has that templates are made for ("适合你吗").
func (s *Server) themeFit(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	fit, err := s.App.ThemeFitOf(c, bid, queryInt(c, "brand"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, fit)
}

// saveStorePictures changes the store's picture and cover, which belong to
// the store, not to a template (Q5): whoever looks after its page or its
// settings.
func (s *Server) saveStorePictures(c *gin.Context) {
	bid, ok := branchScope(c, pPictures)
	if !ok {
		return
	}
	var in app.StorePictures
	if !bind(c, &in) {
		return
	}
	out, err := s.App.SaveStorePictures(c, bid, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}
