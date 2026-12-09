package httpapi

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Inventory (docs/INVENTORY_DESIGN.md §21.2): the back office's 库存 pages,
// an item's 用料 tab and a template's stock rows. Amounts are left out for
// whoever may not see costs (inventory.cost), in app.

var (
	pInvDaily  = need(app.PermInventoryDaily, app.PermInventoryManage)
	pInvManage = need(app.PermInventoryManage)
	// an item's 用料: whoever edits the menu or manages the stock
	pInvRecipe = need(app.PermMenuEdit, app.PermInventoryManage)
)

func (s *Server) stockRoutes(auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid"
	auth.GET(b+"/stock", s.withBranch(pInvDaily, s.stockOverview))
	auth.GET(b+"/stock/moves", s.withBranch(pInvDaily, s.stockMoves))
	auth.GET(b+"/stock/settings", s.withBranch(pInvDaily, s.stockSettings))
	auth.PUT(b+"/stock/settings", s.withBranch(pInvManage, s.saveStockSettings))
	auth.GET(b+"/stock/items/:id", s.withBranch(pInvDaily, s.stockItem))
	auth.GET(b+"/stock/barcodes/:code", s.withBranch(pInvDaily, s.stockBarcode))
	auth.POST(b+"/stock/items", s.withBranch(pInvManage, s.saveStockItem))
	auth.PUT(b+"/stock/items/:id", s.withBranch(pInvManage, s.saveStockItem))
	auth.DELETE(b+"/stock/items/:id", s.withBranch(pInvManage, s.archiveStockItem))
	auth.POST(b+"/stock/categories", s.withBranch(pInvManage, s.saveStockCategory))
	auth.PUT(b+"/stock/categories/:id", s.withBranch(pInvManage, s.saveStockCategory))
	auth.DELETE(b+"/stock/categories/:id", s.withBranch(pInvManage, s.saveStockCategory))
	auth.POST(b+"/stock/places", s.withBranch(pInvManage, s.saveStockPlace))
	auth.PUT(b+"/stock/places/:id", s.withBranch(pInvManage, s.saveStockPlace))
	auth.DELETE(b+"/stock/places/:id", s.withBranch(pInvManage, s.saveStockPlace))
	auth.GET(b+"/stock/receipts", s.withBranch(pInvDaily, s.stockReceipts))
	auth.GET(b+"/stock/receipts/:id", s.withBranch(pInvDaily, s.stockReceipt))
	auth.POST(b+"/stock/receipts", s.withBranch(pInvDaily, s.postReceipt))
	auth.GET(b+"/items/:id/stock", s.withBranch(pInvRecipe, s.itemStock))
	auth.PUT(b+"/items/:id/stock", s.withBranch(pInvRecipe, s.saveItemStock))
	auth.GET(b+"/option-templates/:id/stock", s.withBranch(pInvRecipe, s.templateStock))
	auth.PUT(b+"/option-templates/:id/stock", s.withBranch(pInvRecipe, s.saveTemplateStock))
}

func (s *Server) stockOverview(c *gin.Context, bid int64) {
	v, err := s.App.StockOverview(c, currentUser(c), bid)
	reply(c, v, err)
}

// stockBarcode is what a scanned code names (§5.5).
func (s *Server) stockBarcode(c *gin.Context, bid int64) {
	v, err := s.App.StockBarcode(c, bid, c.Param("code"))
	reply(c, v, err)
}

func (s *Server) stockMoves(c *gin.Context, bid int64) {
	f := app.StockMoveFilter{Kind: c.Query("kind")}
	f.StockItemID, _ = strconv.ParseInt(c.Query("item"), 10, 64)
	f.Before, _ = strconv.ParseInt(c.Query("before"), 10, 64)
	f.Limit, _ = strconv.Atoi(c.Query("limit"))
	v, err := s.App.StockMoves(c, currentUser(c), bid, f)
	reply(c, gin.H{"moves": v}, err)
}

func (s *Server) stockSettings(c *gin.Context, bid int64) {
	v, err := s.App.InventorySettings(c, bid)
	reply(c, v, err)
}

func (s *Server) saveStockSettings(c *gin.Context, bid int64) {
	var in app.InventorySettings
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveInventorySettings(c, bid, in, staffActor(c))
	reply(c, v, err)
}

func (s *Server) stockItem(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.StockItemOne(c, currentUser(c), bid, id)
	reply(c, v, err)
}

func (s *Server) saveStockItem(c *gin.Context, bid int64) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.StockItemInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveStockItem(c, bid, id, in, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	v, err := s.App.StockItemOne(c, currentUser(c), bid, id)
	reply(c, v, err)
}

func (s *Server) archiveStockItem(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ArchiveStockItem(c, bid, id))
}

func (s *Server) saveStockCategory(c *gin.Context, bid int64) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in struct {
		Name string `json:"name"`
	}
	drop := c.Request.Method == "DELETE"
	if !drop && !bind(c, &in) {
		return
	}
	id, err := s.App.SaveStockCategory(c, bid, id, in.Name, drop)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) saveStockPlace(c *gin.Context, bid int64) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in struct {
		Name string `json:"name"`
	}
	drop := c.Request.Method == "DELETE"
	if !drop && !bind(c, &in) {
		return
	}
	id, err := s.App.SaveStockPlace(c, bid, id, in.Name, drop)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) stockReceipts(c *gin.Context, bid int64) {
	v, err := s.App.StockDocs(c, currentUser(c), bid, "receive")
	reply(c, gin.H{"docs": v}, err)
}

func (s *Server) stockReceipt(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.StockDocOne(c, currentUser(c), bid, id)
	reply(c, v, err)
}

func (s *Server) postReceipt(c *gin.Context, bid int64) {
	var in app.ReceiptInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.PostReceipt(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) itemStock(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.ItemStockTab(c, currentUser(c), bid, id)
	reply(c, v, err)
}

func (s *Server) saveItemStock(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.ItemStockInput
	if !bind(c, &in) {
		return
	}
	if err := s.App.SaveItemStock(c, bid, id, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	v, err := s.App.ItemStockTab(c, currentUser(c), bid, id)
	reply(c, v, err)
}

func (s *Server) templateStock(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.TemplateStock(c, bid, id)
	if err != nil {
		fail(c, err)
		return
	}
	picks, err := app.StockPicks(c, s.App.DB, bid)
	if err != nil {
		fail(c, err)
		return
	}
	set, err := s.App.InventorySettings(c, bid)
	reply(c, gin.H{"choices": v, "items": picks, "enabled": set.Enabled}, err)
}

func (s *Server) saveTemplateStock(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Choices []app.TemplateStockChoice `json:"choices"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.SaveTemplateStock(c, bid, id, in.Choices); err != nil {
		fail(c, err)
		return
	}
	v, err := s.App.TemplateStock(c, bid, id)
	if err != nil {
		fail(c, err)
		return
	}
	picks, err := app.StockPicks(c, s.App.DB, bid)
	if err != nil {
		fail(c, err)
		return
	}
	set, err := s.App.InventorySettings(c, bid)
	reply(c, gin.H{"choices": v, "items": picks, "enabled": set.Enabled}, err)
}

// forceStockOK: selling what sold out by its stock anyway (仍然卖) takes the
// permission to set items sold out (docs/INVENTORY_DESIGN.md §7.3).
func forceStockOK(c *gin.Context, bid int64, force bool) bool {
	if !force {
		return true
	}
	if err := permError(c, bid, []string{app.PermMenuSoldOut}); err != nil {
		fail(c, err)
		return false
	}
	return true
}

// forceStockOrder is forceStockOK for an order's add-on.
func (s *Server) forceStockOrder(c *gin.Context, orderID int64, force bool) bool {
	if !force {
		return true
	}
	bid, err := s.App.OrderBranch(c, orderID)
	if err != nil {
		fail(c, err)
		return false
	}
	return forceStockOK(c, bid, force)
}
