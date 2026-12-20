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
	c.JSON(200, gin.H{"channels": list, "themes": app.Themes})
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

// themeAction publishes or discards one channel's draft.
func (s *Server) themeAction(c *gin.Context) {
	bid, ok := branchScope(c, pDesign)
	if !ok {
		return
	}
	var err error
	switch c.Param("action") {
	case "publish":
		err = s.App.PublishTheme(c, bid, queryInt(c, "brand"), c.Param("channel"), staffActor(c))
	case "discard":
		err = s.App.DiscardThemeDraft(c, bid, queryInt(c, "brand"), c.Param("channel"))
	default:
		err = app.ErrNotFound
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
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
