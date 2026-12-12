package httpapi

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Importing goods from pictures of a price list
// (docs/MENU_IMAGE_IMPORT_DESIGN.md). A store's staff, the platform's
// administrators and the head office (its goods, docs/CHAIN_DESIGN.md §24.9)
// use the same handlers: importScope tells them apart.

func (s *Server) imageImportRoutes(g *gin.RouterGroup, admin bool) {
	scope := func(c *gin.Context) { c.Set("import_admin", admin) }
	g.GET("/branches/:bid/imports", scope, s.importHistory)
	g.POST("/branches/:bid/image-imports", scope, s.createImageImport)
	g.GET("/branches/:bid/image-imports/:id", scope, s.getImageImport)
	g.POST("/branches/:bid/image-imports/:id/images", scope, s.addImportImage)
	g.GET("/branches/:bid/image-imports/:id/images/:img", scope, s.importImageContent)
	g.POST("/branches/:bid/image-imports/:id/images/:img/retry", scope, s.retryImportImage)
	g.DELETE("/branches/:bid/image-imports/:id/images/:img", scope, s.removeImportImage)
	g.PUT("/branches/:bid/image-imports/:id/rows", scope, s.saveImportRows)
	g.POST("/branches/:bid/image-imports/:id/apply", scope, s.menuChanged, s.applyImageImport)
	g.POST("/branches/:bid/image-imports/:id/cancel", scope, s.cancelImageImport)
	g.GET("/branches/:bid/image-imports/:id/undo", scope, s.undoImagePreview)
	g.POST("/branches/:bid/image-imports/:id/undo", scope, s.menuChanged, s.undoImageImport)
}

// hqImageImportRoutes: the head office's goods from pictures, with the
// head office's goods as the catalogue. Nothing a store sells changes, so
// no store's pages are told.
func (s *Server) hqImageImportRoutes(g *gin.RouterGroup) {
	hq := func(c *gin.Context) { c.Set("import_hq", true) }
	g.GET("/hq/:mid/imports", hq, s.importHistory)
	g.POST("/hq/:mid/image-imports", hq, s.createImageImport)
	g.GET("/hq/:mid/image-imports/:id", hq, s.getImageImport)
	g.POST("/hq/:mid/image-imports/:id/images", hq, s.addImportImage)
	g.GET("/hq/:mid/image-imports/:id/images/:img", hq, s.importImageContent)
	g.POST("/hq/:mid/image-imports/:id/images/:img/retry", hq, s.retryImportImage)
	g.DELETE("/hq/:mid/image-imports/:id/images/:img", hq, s.removeImportImage)
	g.PUT("/hq/:mid/image-imports/:id/rows", hq, s.saveImportRows)
	g.POST("/hq/:mid/image-imports/:id/apply", hq, s.applyImageImport)
	g.POST("/hq/:mid/image-imports/:id/cancel", hq, s.cancelImageImport)
	g.GET("/hq/:mid/image-imports/:id/undo", hq, s.undoImagePreview)
	g.POST("/hq/:mid/image-imports/:id/undo", hq, s.undoImageImport)
}

// importScope reads whose imports they are and who is asking. An
// administrator may work on any live store; staff need the right to edit the
// store's goods; the head office's people the right to its goods (the
// platform looks at those only).
func (s *Server) importScope(c *gin.Context) (own app.ImportOwner, actor app.Actor, admin bool, ok bool) {
	if c.GetBool("import_hq") {
		sc, ok := s.hqScopeOf(c, app.PermHQItems)
		if !ok {
			return own, actor, false, false
		}
		own, err := s.App.HQImports(c, sc)
		if err != nil {
			fail(c, err)
			return own, actor, false, false
		}
		return own, app.Actor{Type: "staff", ID: currentUser(c).ID}, false, true
	}
	if c.GetBool("import_admin") {
		bid, ok := idParam(c, "bid")
		if !ok {
			return own, actor, true, false
		}
		a, err := s.App.AdminImportActor(c, adminActor(c), bid)
		if err != nil {
			fail(c, err)
			return own, app.Actor{}, true, false
		}
		return app.StoreImports(bid), a, true, true
	}
	bid, ok := branchScope(c, pMenuEdit)
	if !ok {
		return own, actor, false, false
	}
	return app.StoreImports(bid), staffActor(c), false, true
}

func (s *Server) importHistory(c *gin.Context) {
	own, _, _, ok := s.importScope(c)
	if !ok {
		return
	}
	list, err := s.App.ImportHistory(c, own)
	if err != nil {
		fail(c, err)
		return
	}
	st, err := s.App.ImageImportStatus(c, own)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"imports": list, "vision": st})
}

func (s *Server) createImageImport(c *gin.Context) {
	own, actor, _, ok := s.importScope(c)
	if !ok {
		return
	}
	id, err := s.App.CreateImageImport(c, own, actor)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

func (s *Server) getImageImport(c *gin.Context) {
	own, _, _, ok := s.importScope(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	m, err := s.App.GetImageImport(c, own, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

// addImportImage takes one picture (or PDF) as the raw request body, capped
// before it is read; the file name comes in the query string.
func (s *Server) addImportImage(c *gin.Context) {
	own, _, _, ok := s.importScope(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	const limit = 5 << 20
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, limit+1))
	if err != nil || len(body) > limit {
		fail(c, app.Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is larger than 5 MB"))
		return
	}
	img, err := s.App.AddImportImage(c, own, id, c.Query("filename"), body)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, img)
}

func (s *Server) importImageIDs(c *gin.Context) (own app.ImportOwner, id, img int64, ok bool) {
	own, _, _, ok = s.importScope(c)
	if !ok {
		return
	}
	if id, ok = idParam(c, "id"); !ok {
		return
	}
	img, ok = idParam(c, "img")
	return
}

func (s *Server) importImageContent(c *gin.Context) {
	own, id, img, ok := s.importImageIDs(c)
	if !ok {
		return
	}
	content, mediaType, err := s.App.ImportImageContent(c, own, id, img)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "private, max-age=3600")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Data(200, mediaType, content)
}

func (s *Server) retryImportImage(c *gin.Context) {
	own, id, img, ok := s.importImageIDs(c)
	if !ok {
		return
	}
	if err := s.App.RetryImportImage(c, own, id, img); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) removeImportImage(c *gin.Context) {
	own, id, img, ok := s.importImageIDs(c)
	if !ok {
		return
	}
	if err := s.App.RemoveImportImage(c, own, id, img); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) saveImportRows(c *gin.Context) {
	own, _, _, ok := s.importScope(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var p app.RowsPatch
	if !bind(c, &p) {
		return
	}
	m, err := s.App.SaveImportRows(c, own, id, p)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

func (s *Server) applyImageImport(c *gin.Context) {
	own, actor, admin, ok := s.importScope(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Publish bool `json:"publish"`
	}
	if !bind(c, &in) {
		return
	}
	var m *app.ImageImport
	var err error
	if admin {
		m, err = s.App.AdminApplyImageImport(c, adminActor(c), own.Branch, id, in.Publish)
	} else {
		m, err = s.App.ApplyImageImport(c, own, id, in.Publish, actor)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

func (s *Server) cancelImageImport(c *gin.Context) {
	own, _, _, ok := s.importScope(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	if err := s.App.CancelImageImport(c, own, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) undoImagePreview(c *gin.Context) {
	own, _, _, ok := s.importScope(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	res, err := s.App.UndoImagePreview(c, own, id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, res)
}

func (s *Server) undoImageImport(c *gin.Context) {
	own, actor, admin, ok := s.importScope(c)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var m *app.ImageImport
	var err error
	if admin {
		m, err = s.App.AdminUndoImageImport(c, adminActor(c), own.Branch, id)
	} else {
		m, err = s.App.UndoImageImport(c, own, id, actor)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, m)
}

func (s *Server) adminVisionUsage(c *gin.Context) {
	u, err := s.App.GetVisionUsage(c)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, u)
}

func (s *Server) adminVisionTest(c *gin.Context) {
	res, err := s.App.TryVision(c, adminActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, res)
}
