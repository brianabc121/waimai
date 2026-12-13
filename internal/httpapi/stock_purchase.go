package httpapi

import (
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// Buying (docs/INVENTORY_DESIGN.md §9): suppliers, purchase orders and the
// suggestions, receipts against an order and their correction, returns to
// a supplier, what the store owes each supplier. 进货付款
// (inventory.purchase) does suppliers, orders, returns and the books;
// 库存日常 takes the goods in (on the workbench too: quantities only);
// 库存管理 corrects a receipt.

var pInvPurchase = need(app.PermInventoryPurchase)

func (s *Server) purchaseRoutes(auth *gin.RouterGroup, b, w string) {
	auth.GET(b+"/stock/suppliers", s.withBranch(pInvDaily, s.suppliers))
	auth.POST(b+"/stock/suppliers", s.withBranch(pInvPurchase, s.saveSupplier))
	auth.PUT(b+"/stock/suppliers/:id", s.withBranch(pInvPurchase, s.saveSupplier))
	auth.DELETE(b+"/stock/suppliers/:id", s.withBranch(pInvPurchase, s.archiveSupplier))
	auth.GET(b+"/stock/suppliers/:id/book", s.withBranch(pInvPurchase, s.supplierBook))
	auth.GET(b+"/stock/suggest", s.withBranch(pInvPurchase, s.orderSuggest))
	auth.GET(b+"/stock/orders", s.withBranch(pInvDaily, s.stockOrders))
	auth.GET(b+"/stock/orders/:id", s.withBranch(pInvDaily, s.stockReceipt))
	auth.POST(b+"/stock/orders", s.withBranch(pInvPurchase, s.saveOrder))
	auth.PUT(b+"/stock/orders/:id", s.withBranch(pInvPurchase, s.saveOrder))
	auth.GET(b+"/stock/orders/:id/text", s.withBranch(pInvPurchase, s.orderText))
	auth.POST(b+"/stock/orders/:id/send", s.withBranch(pInvPurchase, s.orderAct("send")))
	auth.POST(b+"/stock/orders/:id/close", s.withBranch(pInvPurchase, s.orderAct("close")))
	auth.POST(b+"/stock/orders/:id/drop", s.withBranch(pInvPurchase, s.orderAct("drop")))
	auth.POST(b+"/stock/receipts/:id/correct", s.withBranch(pInvManage, s.correctReceipt))
	auth.POST(b+"/stock/photos", s.withBranch(pInvDaily, s.addStockPhoto("staff")))
	auth.GET(b+"/stock/photos/:id", s.withBranch(pInvDaily, s.stockPhoto))
	auth.GET(b+"/stock/returns", s.withBranch(pInvPurchase, s.stockReturns))
	auth.POST(b+"/stock/returns", s.withBranch(pInvPurchase, s.postReturn))
	// paying suppliers (third batch, second part): pay, money given back, a
	// discount; undone within 7 days; a supplier's statement; sending
	// someone to the market
	auth.POST(b+"/stock/suppliers/:id/money", s.withBranch(pInvPurchase, s.supplierMoney))
	auth.POST(b+"/stock/supplier-moves/:id/undo", s.withBranch(pInvPurchase, s.undoSupplierMoney))
	auth.GET(b+"/stock/suppliers/:id/statement", s.withBranch(pInvPurchase, s.supplierStatement))
	auth.GET(b+"/stock/buy-ask", s.withBranch(pInvPurchase, s.buyPeople))
	auth.POST(b+"/stock/buy-ask", s.withBranch(pInvPurchase, s.askToBuy))
	auth.GET(b+"/stock/staff-purchases", s.withBranch(pInvDaily, s.staffPurchases))

	// the workbench: the orders waiting for goods, the suppliers to pick
	auth.GET(w+"/stock/suppliers", s.workStock("receive", s.suppliers))
	auth.GET(w+"/stock/orders", s.workStock("receive", s.stockOrders))
	auth.GET(w+"/stock/staff-purchases", s.workStock("receive", s.staffPurchases))
	auth.POST(w+"/stock/photos", s.workStock("", s.addStockPhoto("rider")))
	auth.GET(w+"/stock/photos/:id", s.workStock("", s.stockPhoto))
	s.returnAskRoutes(auth, b, w)
}

func (s *Server) suppliers(c *gin.Context, bid int64) {
	v, err := s.App.Suppliers(c, currentUser(c), bid, c.Query("all") == "1", time.Now())
	reply(c, gin.H{"suppliers": v}, err)
}

func (s *Server) saveSupplier(c *gin.Context, bid int64) {
	var in app.SupplierInput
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
	id, err := s.App.SaveSupplier(c, bid, id, in, staffActor(c))
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) archiveSupplier(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.ArchiveSupplier(c, bid, id))
}

func (s *Server) supplierBook(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.SupplierBookOf(c, bid, id)
	reply(c, v, err)
}

func (s *Server) orderSuggest(c *gin.Context, bid int64) {
	v, err := s.App.OrderSuggest(c, currentUser(c), bid, time.Now())
	reply(c, gin.H{"groups": v}, err)
}

// stockOrders: ?open=1 the orders waiting for goods (sent, partly in); the
// workbench sees only those
func (s *Server) stockOrders(c *gin.Context, bid int64) {
	u := currentUser(c)
	var status []string
	if c.Query("open") == "1" || u.Entry == app.EntryWork {
		status = []string{"sent", "partial"}
	}
	v, err := s.App.StockDocs(c, u, bid, "order", status...)
	reply(c, gin.H{"docs": v}, err)
}

func (s *Server) saveOrder(c *gin.Context, bid int64) {
	var in app.OrderInput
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
	v, err := s.App.SaveOrder(c, currentUser(c), bid, id, in, staffActor(c))
	reply(c, v, err)
}

func (s *Server) orderAct(act string) func(*gin.Context, int64) {
	return func(c *gin.Context, bid int64) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		v, err := s.App.OrderAct(c, currentUser(c), bid, id, act)
		reply(c, v, err)
	}
}

func (s *Server) orderText(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.OrderText(c, bid, id, c.Query("lang"))
	reply(c, gin.H{"text": v}, err)
}

func (s *Server) correctReceipt(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.ReceiptInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.CorrectReceipt(c, currentUser(c), bid, id, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) stockReturns(c *gin.Context, bid int64) {
	v, err := s.App.StockDocs(c, currentUser(c), bid, "return")
	reply(c, gin.H{"docs": v}, err)
}

func (s *Server) postReturn(c *gin.Context, bid int64) {
	var in app.ReturnInput
	if !bind(c, &in) {
		return
	}
	v, err := s.App.PostReturn(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) supplierMoney(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.SupplierMoveInput
	if !bind(c, &in) {
		return
	}
	in.SupplierID = id
	v, err := s.App.MoveSupplierMoney(c, currentUser(c), bid, in, c.GetHeader("Idempotency-Key"), staffActor(c))
	reply(c, v, err)
}

func (s *Server) undoSupplierMoney(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.UndoSupplierMove(c, currentUser(c), bid, id, staffActor(c))
	reply(c, v, err)
}

// supplierStatement: ?from=&to= store days (both in)
func (s *Server) supplierStatement(c *gin.Context, bid int64) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	v, err := s.App.SupplierStatementOf(c, bid, id, c.Query("from"), c.Query("to"))
	reply(c, v, err)
}

func (s *Server) buyPeople(c *gin.Context, bid int64) {
	v, err := s.App.BuyPeople(c, bid)
	reply(c, gin.H{"people": v}, err)
}

func (s *Server) askToBuy(c *gin.Context, bid int64) {
	var in app.BuyAskInput
	if !bind(c, &in) {
		return
	}
	err := s.App.AskToBuy(c, currentUser(c), bid, in)
	reply(c, gin.H{"ok": err == nil}, err)
}

func (s *Server) staffPurchases(c *gin.Context, bid int64) {
	v, err := s.App.StaffPurchases(c, currentUser(c), bid)
	reply(c, gin.H{"purchases": v}, err)
}
