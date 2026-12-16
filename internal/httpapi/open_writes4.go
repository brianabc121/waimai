package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The stable open API's stock documents, batch 2 下 (docs/OPEN_API_DESIGN.md
// §6.2 库存): goods received, write-offs, counts and transfers, each through
// the function the stock pages call (the same checks: who may hand a count
// in, which write-off waits for a manager, a blind count's numbers). The
// answer is the document as the back office answers it, with its ids as
// strings; paying on the spot moves money and waits for batch 4.

func (s *Server) openStockRoutes(g *gin.RouterGroup) {
	obj := func(props map[string]any, required ...string) map[string]any {
		return specObj(props, required...)
	}
	str := map[string]any{"type": "string"}
	form := func(what string) map[string]any {
		return map[string]any{"type": "object", "description": "as the stock page sends it: " + what}
	}
	s.openWrite(g, "POST", "/stores/:store/stock/receipts", "stock", "Goods received into stock (收货入库)", pInvDaily,
		form("supplier_id or supplier_name, order_id, fee, note, photo_ids, lines, close_order, template_id; pay and staff_request_id move money and are refused"),
		s.openReceive)
	s.openWrite(g, "POST", "/stores/:store/stock/wastes", "stock", "Write stock off (报损); over the store's line it waits for a manager",
		pInvDaily, form("reason_id, lines or item_id with choice_ids and portions, note, photo_ids, template_id"), s.openWaste)
	s.openWrite(g, "POST", "/stores/:store/stock/wastes/:waste/approve", "stock", "A manager agrees to a write-off", pInvManage,
		obj(map[string]any{}), s.openWasteAct("approve"))
	s.openWrite(g, "POST", "/stores/:store/stock/wastes/:waste/reject", "stock", "A manager turns a write-off down", pInvManage,
		obj(map[string]any{"note": str}), s.openWasteAct("reject"))
	s.openWrite(g, "POST", "/stores/:store/stock/counts", "stock", "Start a count (盘点) from a count sheet", pInvDaily,
		obj(map[string]any{"sheet_id": str}, "sheet_id"), s.openStartCount)
	s.openWrite(g, "PUT", "/stores/:store/stock/counts/:count/lines/:stock_item", "stock",
		"What was counted of one stock item, in thousandths of its base unit; null clears it", pInvDaily,
		obj(map[string]any{"qty": map[string]any{"type": "integer"}, "place_id": str}), s.openCountLine)
	s.openWrite(g, "POST", "/stores/:store/stock/counts/:count/submit", "stock", "Hand the count in", pInvDaily,
		obj(map[string]any{}), s.openCountAct("submit"))
	s.openWrite(g, "POST", "/stores/:store/stock/counts/:count/post", "stock", "A manager posts the count: stock becomes what was counted",
		pInvManage, obj(map[string]any{}), s.openCountAct("post"))
	s.openWrite(g, "POST", "/stores/:store/stock/transfers", "stock", "Send stock to another store of the merchant (调拨)", pInvManage,
		form("to_branch, lines, note, template_id"), s.openSendTransfer)
	s.openWrite(g, "POST", "/stores/:store/stock/transfers/:transfer/receive", "stock", "Take a transfer in: what came of each line",
		pInvDaily, form("lines [{line_id, got}], loss_by, photo_ids"), s.openReceiveTransfer)
}

// openIDsAsStrings writes what the back office answers with the ids as the
// open API writes them (§6.4): "id", "…_id", "…_ids" and "corrects" become
// strings of digits.
func openIDsAsStrings(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var out any
	if d.Decode(&out) != nil {
		return v
	}
	var walk func(x any)
	str := func(x any) any {
		if n, ok := x.(json.Number); ok && !strings.ContainsAny(string(n), ".eE") {
			return string(n)
		}
		return x
	}
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			for k, y := range t {
				switch {
				case k == "id" || k == "corrects" || k == "to_branch" || k == "from_branch" || strings.HasSuffix(k, "_id"):
					t[k] = str(y)
				case strings.HasSuffix(k, "_ids") || k == "photos":
					if l, ok := y.([]any); ok {
						for i := range l {
							l[i] = str(l[i])
						}
					}
				default:
					walk(y)
				}
			}
		case []any:
			for _, y := range t {
				walk(y)
			}
		}
	}
	walk(out)
	return out
}

// openStockBack answers with the document; made says it is a new one.
func openStockBack(c *gin.Context, v any, err error, made bool) {
	if err != nil {
		fail(c, err)
		return
	}
	st := http.StatusOK
	if made {
		st = http.StatusCreated
	}
	c.JSON(st, gin.H{"data": openIDsAsStrings(v)})
}

func (s *Server) openReceive(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pInvDaily)
	var in app.ReceiptInput
	if !ok || !bind(c, &in) {
		return
	}
	// paid on the spot, or a staff member's purchase repaid: money (§6.6)
	if in.Pay != nil || in.StaffRequestID != nil {
		fail(c, app.ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "paying for goods moves money; keys cannot do it yet",
			map[string]any{"why": keyMoney, "fields": []string{"pay", "staff_request_id"}}))
		return
	}
	v, err := s.App.PostReceipt(c, currentUser(c), bid, in, openAppIdem(c), staffActor(c))
	openStockBack(c, v, err, true)
}

func (s *Server) openWaste(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pInvDaily)
	var in app.WasteInput
	if !ok || !bind(c, &in) {
		return
	}
	v, err := s.App.CreateWaste(c, currentUser(c), bid, in, openAppIdem(c), staffActor(c))
	openStockBack(c, v, err, true)
}

func (s *Server) openWasteAct(act string) gin.HandlerFunc {
	return func(c *gin.Context) {
		bid, ok := s.openStoreScope(c, pInvManage)
		if !ok {
			return
		}
		id, ok := openParam(c, "waste")
		var in struct {
			Note string `json:"note"`
		}
		if !ok || (c.Request.ContentLength != 0 && !bind(c, &in)) {
			return
		}
		u, actor := currentUser(c), staffActor(c)
		var v *app.Waste
		var err error
		if act == "approve" {
			v, err = s.App.ApproveWaste(c, u, bid, id, actor)
		} else {
			v, err = s.App.RejectWaste(c, u, bid, id, in.Note, actor)
		}
		openStockBack(c, v, err, false)
	}
}

func (s *Server) openStartCount(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pInvDaily)
	var in struct {
		SheetID int64 `json:"sheet_id"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	v, err := s.App.StartCount(c, currentUser(c), bid, in.SheetID, staffActor(c))
	openStockBack(c, v, err, true)
}

func (s *Server) openCountLine(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pInvDaily)
	if !ok {
		return
	}
	id, ok := openParam(c, "count")
	if !ok {
		return
	}
	item, ok := openParam(c, "stock_item")
	var in app.CountLineInput
	// place_id here is ours, the store's place of stock, a string as the
	// reads give it (review a8647ba C2-1)
	openOwnPlaceID(c)
	if !ok || !bind(c, &in) {
		return
	}
	in.Ago = nil // written now: a key is never offline
	v, err := s.App.CountLine(c, currentUser(c), bid, id, item, in, staffActor(c))
	openStockBack(c, v, err, false)
}

func (s *Server) openCountAct(act string) gin.HandlerFunc {
	return func(c *gin.Context) {
		perms := pInvDaily
		if act == "post" {
			perms = pInvManage
		}
		bid, ok := s.openStoreScope(c, perms)
		if !ok {
			return
		}
		id, ok := openParam(c, "count")
		if !ok {
			return
		}
		u, actor := currentUser(c), staffActor(c)
		var v *app.StockCount
		var err error
		if act == "post" {
			v, err = s.App.PostCount(c, u, bid, id, actor)
		} else {
			v, err = s.App.SubmitCount(c, u, bid, id, actor)
		}
		openStockBack(c, v, err, false)
	}
}

func (s *Server) openSendTransfer(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pInvManage)
	var in app.TransferInput
	if !ok || !bind(c, &in) {
		return
	}
	v, err := s.App.SendTransfer(c, currentUser(c), bid, in, openAppIdem(c), staffActor(c))
	openStockBack(c, v, err, true)
}

func (s *Server) openReceiveTransfer(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pInvDaily)
	if !ok {
		return
	}
	id, ok := openParam(c, "transfer")
	var in app.TransferReceiveInput
	if !ok || !bind(c, &in) {
		return
	}
	v, err := s.App.ReceiveTransfer(c, currentUser(c), bid, id, in, staffActor(c))
	openStockBack(c, v, err, false)
}
