package httpapi

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// whoever writes any stock document: the templates and 照上次 are narrowed
// to the kinds the person writes, in app
var pInvAny = need(app.PermInventoryDaily, app.PermInventoryManage, app.PermInventoryPurchase)

// Templates of the documents a store writes again and again and 照上次
// (docs/INVENTORY_FORM_DESIGN.md §13): kept by who manages the stock, used
// by whoever writes that kind of document, on the workbench goods in and
// write-offs.
func (s *Server) stockTemplateRoutes(auth *gin.RouterGroup, b, w string) {
	auth.GET(b+"/stock/templates", s.withBranch(pInvAny, s.stockTemplates))
	auth.POST(b+"/stock/templates", s.withBranch(pInvManage, s.saveStockTemplate))
	auth.PUT(b+"/stock/templates/:id", s.withBranch(pInvManage, s.saveStockTemplate))
	auth.DELETE(b+"/stock/templates/:id", s.withBranch(pInvManage, s.archiveStockTemplate))
	auth.GET(b+"/stock/templates/:id/fill", s.withBranch(pInvAny, s.fillStockTemplate))
	auth.GET(b+"/stock/last", s.withBranch(pInvAny, s.lastStockDoc))
	auth.POST(b+"/stock/templates/:id/copy", s.withBranch(pInvManage, s.copyStockTemplate))
	auth.GET(b+"/stock/template-suggestions", s.withBranch(pInvManage, s.templateSuggestions))
	auth.POST(b+"/stock/template-suggestions/dismiss", s.withBranch(pInvManage, s.dismissTemplateSuggestion))
	auth.GET(b+"/stock/order-dues", s.withBranch(need(app.PermInventoryPurchase), s.orderDues))
	auth.GET(w+"/stock/templates", s.workStock("", s.stockTemplates))
	auth.GET(w+"/stock/templates/:id/fill", s.workStock("", s.fillStockTemplate))
	auth.GET(w+"/stock/last", s.workStock("", s.lastStockDoc))
}

// ?kind=; ?manage=1 (库存 → 模板): the head office's templates all, to
// who keeps them, with the stores and groups they can be for
func (s *Server) stockTemplates(c *gin.Context, bid int64) {
	u := currentUser(c)
	manage := c.Query("manage") == "1"
	v, err := s.App.StockTemplates(c, u, bid, c.Query("kind"), manage)
	if err != nil || !manage {
		reply(c, gin.H{"templates": v}, err)
		return
	}
	hq, err := s.App.TemplateHQOf(c, u, bid)
	reply(c, gin.H{"templates": v, "hq": hq}, err)
}

func (s *Server) saveStockTemplate(c *gin.Context, bid int64) {
	id, ok := optID(c, "id")
	if !ok {
		return
	}
	var in app.StockTemplateInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveStockTemplate(c, currentUser(c), bid, id, in, staffActor(c))
	reply(c, v, err)
}

func (s *Server) archiveStockTemplate(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ArchiveStockTemplate(c, currentUser(c), bid, id))
}

func (s *Server) fillStockTemplate(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.FillStockTemplate(c, currentUser(c), bid, id)
	reply(c, v, err)
}

// lastStockDoc is 照上次: ?kind= and the supplier (supplier_id or
// supplier, a name), or the other store (branch)
func (s *Server) lastStockDoc(c *gin.Context, bid int64) {
	num := func(k string) *int64 {
		if n, err := strconv.ParseInt(c.Query(k), 10, 64); err == nil && n > 0 {
			return &n
		}
		return nil
	}
	v, err := s.App.LastStockDoc(c, currentUser(c), bid, c.Query("kind"), num("supplier_id"), c.Query("supplier"), num("branch"))
	reply(c, v, err)
}

// the drafts written from order templates for the next delivery days, not
// sent yet (§13.6)
func (s *Server) orderDues(c *gin.Context, bid int64) {
	v, err := s.App.OrderDues(c, bid, time.Now())
	reply(c, gin.H{"dues": v}, err)
}

// 复制到别的店 (§13.7): {branches: [...]}, each store done on its own
func (s *Server) copyStockTemplate(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Branches []int64 `json:"branches"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.CopyStockTemplate(c, currentUser(c), bid, id, in.Branches, staffActor(c))
	reply(c, gin.H{"copies": v}, err)
}

// 存成模板？ (§13.4): documents written again and again with no template yet
func (s *Server) templateSuggestions(c *gin.Context, bid int64) {
	v, err := s.App.TemplateSuggestions(c, currentUser(c), bid, time.Now())
	reply(c, gin.H{"suggestions": v}, err)
}

// 不用: {kind, target}
func (s *Server) dismissTemplateSuggestion(c *gin.Context, bid int64) {
	var in struct {
		Kind   string `json:"kind"`
		Target string `json:"target"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.DismissTemplateSuggestion(c, currentUser(c), bid, in.Kind, in.Target))
}
