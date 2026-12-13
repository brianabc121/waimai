package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// The fifth batch's second half (docs/INVENTORY_DESIGN.md §9.3, §19, Q16):
// supplier notes read off their photos into receipts (now
// docs/INVOICE_SCAN_DESIGN.md), the recipes as a sheet, and the platform's
// starter sets and switch of the reading.
func (s *Server) stockToolRoutes(auth, admin *gin.RouterGroup) {
	b, w := "/merchant/branches/:bid", "/work/branches/:bid"
	for _, at := range []struct {
		base string
		wrap func(func(*gin.Context, int64)) gin.HandlerFunc
	}{{b, func(h func(*gin.Context, int64)) gin.HandlerFunc { return s.withBranch(pInvDaily, h) }},
		{w, func(h func(*gin.Context, int64)) gin.HandlerFunc { return s.workStock("receive", h) }}} {
		auth.POST(at.base+"/stock/notes", at.wrap(s.takeStockNote))
		auth.GET(at.base+"/stock/notes", at.wrap(s.stockNotes))
		auth.GET(at.base+"/stock/notes/:id", at.wrap(s.stockNote))
		auth.POST(at.base+"/stock/notes/:id/drop", at.wrap(s.dropStockNote))
	}
	auth.GET(b+"/stock/recipes/sheet", s.withBranch(pInvManage, s.recipeSheet))
	auth.POST(b+"/stock/recipes/sheet", s.withBranch(pInvManage, s.importRecipeSheet))

	admin.GET("/stock-templates", s.adminStockTemplates)
	admin.POST("/stock-templates", s.adminSaveStockTemplate)
	admin.PUT("/stock-templates/:id", s.adminSaveStockTemplate)
	admin.DELETE("/stock-templates/:id", s.adminDeleteStockTemplate)
	admin.PUT("/stock-platform", s.adminSaveStockPlatform)
}

// takeStockNote keeps a note's photos and reads it on the server; the
// phone asks for the note until it is read.
func (s *Server) takeStockNote(c *gin.Context, bid int64) {
	var in app.NoteInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.TakeStockNote(c, currentUser(c), bid, in)
	if err == nil && v.Status == "reading" {
		s.App.ReadStockNoteLater(bid, v.ID)
	}
	reply(c, v, err)
}

func (s *Server) stockNotes(c *gin.Context, bid int64) {
	v, err := s.App.StockNotes(c, currentUser(c), bid)
	reply(c, v, err)
}

func (s *Server) stockNote(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.StockNoteOne(c, currentUser(c), bid, id)
	reply(c, v, err)
}

func (s *Server) dropStockNote(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DropStockNote(c, currentUser(c), bid, id))
}

func (s *Server) recipeSheet(c *gin.Context, bid int64) {
	out, err := s.App.RecipeSheetFile(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="recipes.xlsx"`)
	c.Data(200, xlsx.ContentType, out)
}

// importRecipeSheet reads the sheet in the body; ?apply=1 takes it.
func (s *Server) importRecipeSheet(c *gin.Context, bid int64) {
	body, ok := readImportFile(c)
	if !ok {
		return
	}
	v, err := s.App.ImportRecipeSheet(c, bid, body, c.Query("apply") == "1", staffActor(c))
	reply(c, v, err)
}

func (s *Server) adminStockTemplates(c *gin.Context) {
	v, err := s.App.AdminStockTemplates(c)
	reply(c, v, err)
}

func (s *Server) adminSaveStockTemplate(c *gin.Context) {
	var in app.StockStarterSet
	if !bind(c, &in) {
		return
	}
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	v, err := s.App.AdminSaveStockTemplate(c, adminActor(c), id, in)
	reply(c, v, err)
}

func (s *Server) adminDeleteStockTemplate(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.AdminDeleteStockTemplate(c, adminActor(c), id))
}

func (s *Server) adminSaveStockPlatform(c *gin.Context) {
	var in app.StockPlatform
	if bind(c, &in) {
		v, err := s.App.AdminSaveStockPlatform(c, adminActor(c), in)
		reply(c, v, err)
	}
}
