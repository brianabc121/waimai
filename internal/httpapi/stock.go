package httpapi

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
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
	auth.GET(b+"/stock/items/:id/batches", s.withBranch(pInvDaily, s.stockBatches))
	auth.GET(b+"/stock/barcodes/:code", s.withBranch(pInvDaily, s.stockBarcode))
	auth.POST(b+"/stock/items", s.withBranch(pInvManage, s.saveStockItem))
	auth.PUT(b+"/stock/items/:id", s.withBranch(pInvManage, s.saveStockItem))
	auth.DELETE(b+"/stock/items/:id", s.withBranch(pInvManage, s.archiveStockItem))
	// sold as it is: a good hung on a stock item by the piece (§27.19)
	auth.GET(b+"/stock/sell-goods", s.withBranch(pInvManage, s.sellGoods))
	auth.POST(b+"/stock/items/:id/sell", s.withBranch(pInvManage, s.sellStockItem))
	// 下架用到它们的商品 (docs/INVENTORY_DESIGN.md 27.21): look with stock, 下架 with the menu editor's
	auth.GET(b+"/stock/goods-using", s.withBranch(pInvDaily, s.goodsUsing))
	auth.POST(b+"/stock/goods-off", s.withBranch(pMenuEdit, s.goodsOff))
	auth.POST(b+"/stock/categories", s.withBranch(pInvManage, s.saveStockCategory))
	auth.PUT(b+"/stock/categories/:id", s.withBranch(pInvManage, s.saveStockCategory))
	auth.DELETE(b+"/stock/categories/:id", s.withBranch(pInvManage, s.saveStockCategory))
	auth.POST(b+"/stock/places", s.withBranch(pInvManage, s.saveStockPlace))
	auth.PUT(b+"/stock/places/:id", s.withBranch(pInvManage, s.saveStockPlace))
	auth.DELETE(b+"/stock/places/:id", s.withBranch(pInvManage, s.saveStockPlace))
	auth.GET(b+"/stock/receipts", s.withBranch(pInvDaily, s.stockReceipts))
	auth.GET(b+"/stock/receipts/:id", s.withBranch(pInvDaily, s.stockReceipt))
	auth.POST(b+"/stock/receipts", s.withBranch(pInvDaily, s.postReceipt))
	auth.GET(b+"/stock/last-prices", s.withBranch(pInvDaily, s.lastPrices))
	// 收货入库 (docs/INVENTORY_FORM_DESIGN.md §7)
	auth.POST(b+"/stock/receipts/:id/seen", s.withBranch(pInvManage, s.seeReceipt))
	auth.GET(b+"/stock/receipts/:id/links", s.withBranch(pInvManage, s.receiptLinks))
	auth.GET(b+"/stock/deliveries", s.withBranch(pInvManage, s.supplierDeliveries))
	// the grid on a computer (docs/INVENTORY_FORM_DESIGN.md §14)
	auth.POST(b+"/stock/paste", s.withBranch(pInvDaily, s.pasteRows))
	auth.POST(b+"/stock/paste/names", s.withBranch(pInvDaily, s.rememberPasteNames))
	auth.GET(b+"/stock/items/:id/buying", s.withBranch(pInvDaily, s.stockItemBuying))
	auth.GET(b+"/stock/opening/template", s.withBranch(pInvManage, s.stockOpeningTemplate))
	auth.POST(b+"/stock/opening", s.withBranch(pInvManage, s.importStockOpening))
	auth.GET(b+"/stock/openings", s.withBranch(pInvDaily, s.stockOpenings))
	auth.POST(b+"/stock/openings/:id/undo", s.withBranch(pInvManage, s.undoStockOpening))
	auth.GET(b+"/items/:id/stock", s.withBranch(pInvRecipe, s.itemStock))
	auth.PUT(b+"/items/:id/stock", s.withBranch(pInvRecipe, s.saveItemStock))
	auth.GET(b+"/option-templates/:id/stock", s.withBranch(pInvRecipe, s.templateStock))
	auth.PUT(b+"/option-templates/:id/stock", s.withBranch(pInvRecipe, s.saveTemplateStock))

	// counts (§10)
	auth.GET(b+"/stock/count-sheets", s.withBranch(pInvDaily, s.countSheets(false)))
	auth.POST(b+"/stock/count-sheets", s.withBranch(pInvManage, s.saveCountSheet))
	auth.PUT(b+"/stock/count-sheets/:id", s.withBranch(pInvManage, s.saveCountSheet))
	auth.DELETE(b+"/stock/count-sheets/:id", s.withBranch(pInvManage, s.archiveCountSheet))
	auth.GET(b+"/stock/count-sheets/:id/route", s.withBranch(pInvManage, s.countRoute))
	auth.PUT(b+"/stock/count-sheets/:id/route", s.withBranch(pInvManage, s.saveCountRoute))
	auth.GET(b+"/stock/abc", s.withBranch(pInvManage, s.stockABC))
	auth.GET(b+"/stock/counts", s.withBranch(pInvDaily, s.stockCounts))
	auth.POST(b+"/stock/counts", s.withBranch(pInvDaily, s.startCount))
	auth.GET(b+"/stock/counts/:id", s.withBranch(pInvDaily, s.stockCount))
	auth.PUT(b+"/stock/counts/:id/lines/:item", s.withBranch(pInvDaily, s.countLine))
	auth.POST(b+"/stock/counts/:id/claim", s.withBranch(pInvDaily, s.claimCountPlace))
	auth.PUT(b+"/stock/counts/:id/order", s.withBranch(pInvDaily, s.orderCount))
	auth.POST(b+"/stock/counts/:id/submit", s.withBranch(pInvDaily, s.countAct("submit")))
	auth.POST(b+"/stock/counts/:id/void", s.withBranch(pInvDaily, s.countAct("void")))
	auth.POST(b+"/stock/counts/:id/post", s.withBranch(pInvManage, s.countAct("post")))
	auth.POST(b+"/stock/counts/:id/recount", s.withBranch(pInvManage, s.recountCount))

	// waste (§11)
	auth.GET(b+"/stock/waste-reasons", s.withBranch(pInvDaily, s.wasteReasons))
	auth.POST(b+"/stock/waste-reasons", s.withBranch(pInvManage, s.saveWasteReason))
	auth.PUT(b+"/stock/waste-reasons/:id", s.withBranch(pInvManage, s.saveWasteReason))
	auth.DELETE(b+"/stock/waste-reasons/:id", s.withBranch(pInvManage, s.archiveWasteReason))
	auth.GET(b+"/stock/waste-products", s.withBranch(pInvDaily, s.wasteProducts))
	auth.GET(b+"/stock/waste-report", s.withBranch(pInvDaily, s.wasteReport))
	auth.POST(b+"/stock/waste-photos", s.withBranch(pInvDaily, s.addStockPhoto("staff")))
	auth.GET(b+"/stock/waste-photos/:id", s.withBranch(pInvDaily, s.stockPhoto))
	auth.GET(b+"/stock/wastes", s.withBranch(pInvDaily, s.stockWastes(false)))
	auth.POST(b+"/stock/wastes/preview", s.withBranch(pInvDaily, s.previewWaste))
	auth.POST(b+"/stock/wastes", s.withBranch(pInvDaily, s.createWaste))
	auth.GET(b+"/stock/wastes/:id", s.withBranch(pInvDaily, s.stockWaste))
	auth.POST(b+"/stock/wastes/:id/drop", s.withBranch(pInvDaily, s.wasteAct("drop")))
	auth.POST(b+"/stock/wastes/:id/approve", s.withBranch(pInvManage, s.wasteAct("approve")))
	auth.POST(b+"/stock/wastes/:id/reject", s.withBranch(pInvManage, s.wasteAct("reject")))
	auth.POST(b+"/stock/wastes/:id/undo", s.withBranch(pInvDaily, s.wasteAct("undo")))
	// 常报的 (docs/INVENTORY_FORM_DESIGN.md §8)
	auth.GET(b+"/stock/waste-quick", s.withBranch(pInvDaily, s.wasteQuick))
	auth.PUT(b+"/stock/waste-pins", s.withBranch(pInvManage, s.saveWastePins))
	// batches made (加工单 SC-, §6.3)
	auth.GET(b+"/stock/makes", s.withBranch(pInvDaily, s.stockMakes(false)))
	auth.POST(b+"/stock/makes", s.withBranch(pInvDaily, s.makeBatch))
	auth.GET(b+"/stock/makes/:id", s.withBranch(pInvDaily, s.stockMake))
	auth.POST(b+"/stock/makes/:id/undo", s.withBranch(pInvManage, s.undoMake))
	s.stockReportRoutes(auth, b)

	// the workbench's 库存 (§15): quantities only, goods in, counts
	w := "/work/branches/:bid"
	auth.GET(w+"/stock", s.workStock("", s.stockOverview))
	auth.GET(w+"/stock/barcodes/:code", s.workStock("", s.stockBarcode))
	auth.GET(w+"/stock/items/:id/batches", s.workStock("", s.stockBatches))
	auth.GET(w+"/stock/receipts", s.workStock("receive", s.stockReceipts))
	auth.POST(w+"/stock/receipts", s.workStock("receive", s.postReceipt))
	auth.GET(w+"/stock/last-prices", s.workStock("receive", s.lastPrices))
	auth.GET(w+"/stock/count-sheets", s.workStock("count", s.countSheets(true)))
	auth.POST(w+"/stock/counts", s.workStock("count", s.startCount))
	auth.GET(w+"/stock/counts/:id", s.workStock("count", s.stockCount))
	auth.PUT(w+"/stock/counts/:id/lines/:item", s.workStock("count", s.countLine))
	auth.POST(w+"/stock/counts/:id/claim", s.workStock("count", s.claimCountPlace))
	auth.PUT(w+"/stock/counts/:id/order", s.workStock("count", s.orderCount))
	auth.POST(w+"/stock/counts/:id/submit", s.workStock("count", s.countAct("submit")))
	auth.POST(w+"/stock/counts/:id/void", s.workStock("count", s.countAct("void")))
	auth.GET(w+"/stock/waste-reasons", s.workStock("waste", s.wasteReasons))
	auth.GET(w+"/stock/waste-products", s.workStock("waste", s.wasteProducts))
	auth.POST(w+"/stock/waste-photos", s.workStock("waste", s.addStockPhoto("rider")))
	auth.GET(w+"/stock/waste-photos/:id", s.workStock("waste", s.stockPhoto))
	auth.GET(w+"/stock/wastes", s.workStock("waste", s.stockWastes(true)))
	auth.POST(w+"/stock/wastes/preview", s.workStock("waste", s.previewWaste))
	auth.POST(w+"/stock/wastes", s.workStock("waste", s.createWaste))
	auth.POST(w+"/stock/wastes/:id/drop", s.workStock("waste", s.wasteAct("drop")))
	auth.POST(w+"/stock/wastes/:id/undo", s.workStock("waste", s.wasteAct("undo")))
	auth.GET(w+"/stock/waste-quick", s.workStock("waste", s.wasteQuick))
	auth.GET(w+"/stock/makes", s.workStock("make", s.stockMakes(true)))
	auth.POST(w+"/stock/makes", s.workStock("make", s.makeBatch))
	// 库存待办 on the task page, 已经够了 (docs/INVENTORY_FORM_DESIGN.md §10, §12)
	auth.GET(w+"/stock/todo", s.workStock("", s.stockTodo))
	auth.POST(w+"/stock/makes/enough/:item", s.workStock("make", s.makeEnough))
	s.purchaseRoutes(auth, b, w)
	s.transferRoutes(auth, b, w)
	s.stockTemplateRoutes(auth, b, w)
}

// stockBatches are a stock item's batches with goods left (§13).
func (s *Server) stockBatches(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.StockItemBatches(c, currentUser(c), bid, id)
	reply(c, gin.H{"batches": v}, err)
}

// ---- batches made (§6.3) ----

func (s *Server) stockMakes(mine bool) func(*gin.Context, int64) {
	return func(c *gin.Context, bid int64) {
		v, err := s.App.StockMakes(c, currentUser(c), bid, mine)
		reply(c, v, err)
	}
}

func (s *Server) stockTodo(c *gin.Context, bid int64) {
	v, err := s.App.StockTodo(c, currentUser(c), bid)
	reply(c, v, err)
}

func (s *Server) makeEnough(c *gin.Context, bid int64) {
	id, ok := idParam(c, "item")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.MakeEnough(c, currentUser(c), bid, id))
}

func (s *Server) makeBatch(c *gin.Context, bid int64) {
	var in app.MakeInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.MakeBatch(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) stockMake(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.MakeOne(c, currentUser(c), bid, id)
	reply(c, v, err)
}

func (s *Server) undoMake(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.UndoMake(c, currentUser(c), bid, id, staffActor(c))
	reply(c, v, err)
}

// ---- waste (§11) ----

func (s *Server) wasteReasons(c *gin.Context, bid int64) {
	v, err := s.App.WasteReasons(c, bid, c.Query("all") == "1")
	reply(c, gin.H{"reasons": v}, err)
}

func (s *Server) saveWasteReason(c *gin.Context, bid int64) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.WasteReasonInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveWasteReason(c, bid, id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) archiveWasteReason(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ArchiveWasteReason(c, bid, id))
}

func (s *Server) wasteProducts(c *gin.Context, bid int64) {
	v, err := s.App.WasteProducts(c, bid)
	reply(c, gin.H{"products": v}, err)
}

func (s *Server) wasteReport(c *gin.Context, bid int64) {
	v, err := s.App.WasteReport(c, currentUser(c), bid, time.Now())
	reply(c, v, err)
}

// addStockPhoto keeps a photo for a waste about to be written: the JPEG as
// the body, or ?upload= when it went straight to the object store.
func (s *Server) addStockPhoto(by string) func(*gin.Context, int64) {
	return func(c *gin.Context, bid int64) {
		up, ok := incoming(c, uploadActor(c, by), app.ProofMaxBytes, "the photo is larger than 600 KB")
		if !ok {
			return
		}
		id, err := s.App.AddStockPhoto(c, currentUser(c), bid, up)
		reply(c, gin.H{"id": id}, err)
	}
}

func (s *Server) seeReceipt(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SeeReceipt(c, currentUser(c), bid, id))
}

// receiptLinks: links to the receipt's photos anyone may open for 30 days,
// to send the supplier
func (s *Server) receiptLinks(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.ReceiptPhotoLinks(c, bid, id)
	reply(c, gin.H{"links": v}, err)
}

func (s *Server) supplierDeliveries(c *gin.Context, bid int64) {
	v, month, err := s.App.SupplierDeliveries(c, currentUser(c), bid, c.Query("month"))
	reply(c, gin.H{"month": month, "suppliers": v}, err)
}

func (s *Server) pasteRows(c *gin.Context, bid int64) {
	var in struct {
		SupplierID *int64                `json:"supplier_id"`
		Rows       []app.InvoiceReadLine `json:"rows"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.PasteRows(c, bid, in.SupplierID, in.Rows)
	reply(c, gin.H{"lines": v}, err)
}

func (s *Server) rememberPasteNames(c *gin.Context, bid int64) {
	var in struct {
		SupplierID *int64          `json:"supplier_id"`
		Names      []app.PasteName `json:"names"`
	}
	if !bind(c, &in) {
		return
	}
	err := s.App.RememberPasteNames(c, bid, in.SupplierID, in.Names)
	reply(c, gin.H{"ok": true}, err)
}

func (s *Server) stockItemBuying(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.StockItemBuying(c, currentUser(c), bid, id)
	reply(c, v, err)
}

// sharedStockPhoto is a receipt's photo by a link sent to the supplier.
func (s *Server) sharedStockPhoto(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.SharedStockPhoto(c, id, c.Param("until"), c.Param("sig"))
	sendPhoto(c, f, err)
}

func (s *Server) stockPhoto(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	f, err := s.App.StockPhotoFile(c, bid, id, askSmall(c))
	sendStaffPhoto(c, f, err)
}

// stockWastes: mine, the person's own (the workbench)
func (s *Server) stockWastes(mine bool) func(*gin.Context, int64) {
	return func(c *gin.Context, bid int64) {
		v, err := s.App.StockWastes(c, currentUser(c), bid, mine)
		reply(c, v, err)
	}
}

func (s *Server) previewWaste(c *gin.Context, bid int64) {
	var in app.WasteInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.PreviewWaste(c, currentUser(c), bid, in)
	reply(c, v, err)
}

func (s *Server) createWaste(c *gin.Context, bid int64) {
	var in app.WasteInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.CreateWaste(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) stockWaste(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.WasteOne(c, currentUser(c), bid, id)
	reply(c, v, err)
}

func (s *Server) wasteAct(act string) func(*gin.Context, int64) {
	return func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		u, actor := currentUser(c), staffActor(c)
		var v *app.Waste
		var err error
		switch act {
		case "approve":
			v, err = s.App.ApproveWaste(c, u, bid, id, actor)
		case "reject":
			var in struct {
				Note string `json:"note"`
			}
			if !bind(c, &in) {
				return
			}
			v, err = s.App.RejectWaste(c, u, bid, id, in.Note, actor)
		case "undo":
			v, err = s.App.UndoWaste(c, u, bid, id, actor)
		default:
			v, err = s.App.DropWaste(c, u, bid, id, actor)
		}
		reply(c, v, err)
	}
}

// ---- counts (§10) ----

// countSheets: mine, the ones the person may count (the workbench)
func (s *Server) countSheets(mine bool) func(*gin.Context, int64) {
	return func(c *gin.Context, bid int64) {
		v, err := s.App.CountSheets(c, currentUser(c), bid, mine)
		if err != nil || mine {
			reply(c, gin.H{"sheets": v}, err)
			return
		}
		// who a sheet or a count asked again may go to
		people, err := s.App.CountPeople(c, bid)
		reply(c, gin.H{"sheets": v, "people": people}, err)
	}
}

func (s *Server) saveCountSheet(c *gin.Context, bid int64) {
	var id int64
	if c.Param("id") != "" {
		var ok bool
		if id, ok = idParam(c, "id"); !ok {
			return
		}
	}
	var in app.CountSheetInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveCountSheet(c, bid, id, in, staffActor(c))
	reply(c, v, err)
}

func (s *Server) archiveCountSheet(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ArchiveCountSheet(c, bid, id))
}

func (s *Server) stockABC(c *gin.Context, bid int64) {
	v, err := s.App.StockABC(c, currentUser(c), bid)
	reply(c, gin.H{"items": v}, err)
}

func (s *Server) stockCounts(c *gin.Context, bid int64) {
	v, err := s.App.StockCounts(c, currentUser(c), bid)
	reply(c, gin.H{"counts": v}, err)
}

func (s *Server) startCount(c *gin.Context, bid int64) {
	var in struct {
		SheetID int64 `json:"sheet_id"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.StartCount(c, currentUser(c), bid, in.SheetID, staffActor(c))
	reply(c, v, err)
}

func (s *Server) stockCount(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.StockCountOne(c, currentUser(c), bid, id)
	if err != nil || !wantsXLSX(c) {
		reply(c, v, err)
		return
	}
	s.countXLSX(c, bid, v)
}

func (s *Server) countLine(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	item, ok := idParam(c, "item")
	if !ok {
		return
	}
	var in app.CountLineInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.CountLine(c, currentUser(c), bid, id, item, in, staffActor(c))
	reply(c, v, err)
}

// 盘点的路线和分人 (docs/INVENTORY_FORM_DESIGN.md §9, Q10, Q11)
func (s *Server) countRoute(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.CountSheetRoute(c, bid, id)
	reply(c, v, err)
}

func (s *Server) saveCountRoute(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.CountRouteInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveCountRoute(c, bid, id, in)
	reply(c, v, err)
}

func (s *Server) claimCountPlace(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		PlaceID int64 `json:"place_id"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.ClaimCountPlace(c, currentUser(c), bid, id, in.PlaceID, staffActor(c))
	reply(c, v, err)
}

func (s *Server) orderCount(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Items []int64 `json:"items"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.OrderCountLines(c, currentUser(c), bid, id, in.Items)
	reply(c, v, err)
}

func (s *Server) countAct(act string) func(*gin.Context, int64) {
	return func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		u, actor := currentUser(c), staffActor(c)
		var v *app.StockCount
		var err error
		switch act {
		case "submit":
			v, err = s.App.SubmitCount(c, u, bid, id, actor)
		case "void":
			v, err = s.App.VoidCount(c, u, bid, id, actor)
		case "post":
			v, err = s.App.PostCount(c, u, bid, id, actor)
		}
		reply(c, v, err)
	}
}

func (s *Server) recountCount(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		ItemIDs []int64 `json:"item_ids"`
		UserID  *int64  `json:"user_id"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.RecountCount(c, currentUser(c), bid, id, in.ItemIDs, in.UserID, staffActor(c))
	reply(c, v, err)
}

// workStock lets in whoever may do the store's 库存日常 on the workbench: a
// role with inventory.daily, or a workbench person the owner ticked. No costs
// show there (app.canCost).
// act: what the person must be let do with the stock there (Q15: receive,
// waste, count, make, return); "" anything.
func (s *Server) workStock(act string, h func(*gin.Context, int64)) gin.HandlerFunc {
	return func(c *gin.Context) {
		bid, ok := idParam(c, "bid")
		if !ok {
			return
		}
		u := currentUser(c)
		if u.RoleIn(bid) == "" {
			fail(c, app.ErrNotFound)
			return
		}
		if !u.StockDaily(bid) || act != "" && !u.StockCan(bid, act) {
			fail(c, errForbidden)
			return
		}
		h(c, bid)
	}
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
	// what the request leaves out stays as it is: it is read over the
	// settings there now (review 5b80f72 B06-21: left_hint went to 0 and the
	// takeout extras went away when only {enabled} was sent)
	in, err := s.App.InventorySettings(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	in.EnabledAt = nil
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

func (s *Server) sellGoods(c *gin.Context, bid int64) {
	v, err := s.App.SellGoods(c, bid, c.Query("q"))
	reply(c, gin.H{"goods": v}, err)
}

func (s *Server) sellStockItem(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		ItemID int64 `json:"item_id"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SellStockItem(c, bid, id, in.ItemID, staffActor(c)))
}

// goodsUsing lists the goods that take any of ?ids= (stock items) as sold now.
func (s *Server) goodsUsing(c *gin.Context, bid int64) {
	v, err := s.App.GoodsUsing(c, bid, idList(c.Query("ids")))
	reply(c, v, err)
}

// goodsOff takes the goods ticked off sale, for the stock items named.
func (s *Server) goodsOff(c *gin.Context, bid int64) {
	var in struct {
		ItemIDs  []int64 `json:"item_ids"`
		StockIDs []int64 `json:"stock_item_ids"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.GoodsOff(c, bid, in.ItemIDs, in.StockIDs, staffActor(c))
	reply(c, v, err)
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

// ---- the opening stock from a sheet (§5.6) ----

func (s *Server) stockOpeningTemplate(c *gin.Context, _ int64) {
	out, err := app.StockOpeningTemplate()
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="stock-opening.xlsx"`)
	c.Data(200, xlsx.ContentType, out)
}

// importStockOpening reads the sheet in the body; ?apply=1 takes it.
func (s *Server) importStockOpening(c *gin.Context, bid int64) {
	body, ok := readImportFile(c)
	if !ok {
		return
	}
	v, err := s.App.ImportStockOpening(c, currentUser(c), bid, body, c.Query("apply") == "1", c.GetHeader("Idempotency-Key"),
		staffActor(c))
	reply(c, v, err)
}

func (s *Server) stockOpenings(c *gin.Context, bid int64) {
	v, err := s.App.StockDocs(c, currentUser(c), bid, "opening")
	reply(c, gin.H{"docs": v}, err)
}

func (s *Server) undoStockOpening(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.UndoStockOpening(c, currentUser(c), bid, id, staffActor(c))
	reply(c, v, err)
}

func (s *Server) stockReceipt(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.StockDocOne(c, currentUser(c), bid, id)
	reply(c, v, err)
}

// lastPrices are what a receipt's prices start from (?supplier_id=):
// this supplier's last, else the store's (docs/INVENTORY_FORM_DESIGN.md §6).
func (s *Server) lastPrices(c *gin.Context, bid int64) {
	var sup *int64
	if v := c.Query("supplier_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			fail(c, app.ErrValidation("supplier_id is a supplier"))
			return
		}
		sup = &id
	}
	v, err := s.App.LastPrices(c, bid, sup)
	reply(c, gin.H{"prices": v}, err)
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

// 常报的: the first cells of a write-off and the person's of today
func (s *Server) wasteQuick(c *gin.Context, bid int64) {
	v, err := s.App.WasteQuick(c, currentUser(c), bid)
	reply(c, v, err)
}

// {pins: [{stock_item_id} | {item_id}]}, in order
func (s *Server) saveWastePins(c *gin.Context, bid int64) {
	var in struct {
		Pins []app.WastePin `json:"pins"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SaveWastePins(c, bid, in.Pins))
}
