package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The stable open API, batch 2 下 (docs/OPEN_API_DESIGN.md §6.2): dine-in
// (the tables, a table's bill, seating, rounds, moving, freeing), orders the
// store takes for a customer (代客下单) and add-ons to an order (加单). Each
// calls the function the order desk calls, so the amounts come from the
// pricing engine as they do there; a discount at checkout moves money and
// needs the key's 动钱 (batch 4, open_money.go).

func (s *Server) openWriteRoutes3(g *gin.RouterGroup) {
	obj := func(props map[string]any, required ...string) map[string]any {
		return specObj(props, required...)
	}
	str := map[string]any{"type": "string"}
	integer := map[string]any{"type": "integer"}
	tags := map[string]any{"type": "array", "items": str}
	line := obj(map[string]any{"item_id": str, "qty": integer, "option_ids": map[string]any{"type": "array", "items": str},
		"note": str, "note_tag_ids": map[string]any{"type": "array", "items": str}}, "item_id", "qty")
	lines := map[string]any{"type": "array", "items": line}
	free := map[string]any{"type": "object", "description": "as the order desk sends it: brand_id, member, service_type, zone_id, items, scheduled_for, delivery_fee, note, note_tag_ids, staff_note, accept, force_stock, pay, expected_total; adjust (a discount at checkout) moves money: it needs checkout.discount and 动钱 on the key, and counts against its daily cap; credit (paid from the customer's balance at the store) moves money too and needs 动钱 on the key"}

	s.openHandle(g, "GET", "/stores/:store/tables", classRead, "dine_in", "The tables and who sits at each", pTable, s.openTables)
	s.openHandle(g, "GET", "/table-sessions/:session", classRead, "dine_in", "A table's bill", pTable, s.openBill)
	s.openWrite(g, "POST", "/stores/:store/tables/:table/open", "dine_in", "Seat guests at a free table",
		pTable, obj(map[string]any{"guests": integer, "tags": tags}), s.openSeat)
	s.openWrite(g, "POST", "/table-sessions/:session/rounds", "dine_in", "Send a round of goods to the kitchen and onto the bill",
		pTable, obj(map[string]any{"items": lines, "round_tags": tags, "expected_total": integer, "force_stock": map[string]any{"type": "boolean"}}, "items"),
		s.openRound)
	s.openWrite(g, "PATCH", "/table-sessions/:session", "dine_in", "The number of guests or the sitting's notes",
		pTable, obj(map[string]any{"guests": integer, "tags": tags}), s.openPatchSitting)
	s.openWrite(g, "POST", "/table-sessions/:session/move", "dine_in", "Move the sitting to another free table",
		pTable, obj(map[string]any{"table_id": str}, "table_id"), s.openMoveSitting)
	s.openWrite(g, "POST", "/table-sessions/:session/release", "dine_in", "Free a table nothing was ordered at",
		pTable, obj(map[string]any{}), s.openReleaseSitting)

	s.openWrite(g, "POST", "/stores/:store/manual-orders/quote", "orders", "Price an order the store takes for a customer, without placing it",
		pManual, free, s.openManualQuote)
	s.openWrite(g, "POST", "/stores/:store/manual-orders", "orders", "Place an order the store takes for a customer (代客下单)",
		pManual, free, s.openManualOrder)
	addon := obj(map[string]any{"items": lines, "round_tags": tags, "expected_total": integer, "force_stock": map[string]any{"type": "boolean"}}, "items")
	s.openWrite(g, "POST", "/orders/:order/add-on/quote", "orders", "Price goods added to an order, without adding them", pManual, addon, s.openAddonQuote)
	s.openWrite(g, "POST", "/orders/:order/add-on", "orders", "Add goods to an order (加单): no second delivery fee", pManual, addon, s.openAddon)
	s.openWrite(g, "POST", "/orders/:order/add-ons/:seq/accept", "orders", "Accept what the customer added", pHandle, obj(map[string]any{}), s.openAcceptAddon)
	s.openWrite(g, "POST", "/orders/:order/add-ons/:seq/reject", "orders", "Turn down what the customer added",
		pHandle, obj(map[string]any{"reason": str}), s.openRejectAddon)
}

// openAppIdem is the Idempotency-Key as the functions that keep their own
// take it: of this key, and short enough for them whatever the caller sent.
func openAppIdem(c *gin.Context) string {
	h := sha256.Sum256([]byte(c.GetHeader("Idempotency-Key")))
	return "open:" + sid(openCaller(c).Key.ID) + ":" + hex.EncodeToString(h[:16])
}

// ---- dine-in ----

type openSittingView struct {
	ID        string   `json:"id"`
	OrderID   string   `json:"order_id"`
	Number    string   `json:"number"`
	Guests    int      `json:"guests"`
	OpenedAt  string   `json:"opened_at"`
	Currency  string   `json:"currency"`
	Total     int64    `json:"total"`
	Lines     int      `json:"lines"`
	Unserved  int      `json:"unserved"`
	Rounds    int      `json:"rounds"`
	Tags      []string `json:"tags"`
	UnservedQ int      `json:"unserved_qty"`
}

type openTableView struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Area    string           `json:"area"`
	Seats   int              `json:"seats"`
	Active  bool             `json:"active"`
	Sitting *openSittingView `json:"sitting"`
}

func (s *Server) openTables(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pTable)
	if !ok {
		return
	}
	l, err := s.App.ListTables(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	loc, cur := storeLoc(s.branchTZ(c, bid)), s.storeCurrency(c, bid)
	out := make([]openTableView, 0, len(l))
	for _, t := range l {
		// never the table's QR token: whoever has it orders at the table
		v := openTableView{ID: sid(t.ID), Name: t.Name, Area: t.Area, Seats: t.Seats, Active: t.Active}
		if x := t.Session; x != nil {
			v.Sitting = &openSittingView{ID: sid(x.ID), OrderID: x.OrderNo, Number: x.PublicNo, Guests: x.Guests,
				OpenedAt: tfmt(loc, x.OpenedAt), Currency: cur, Total: x.Total, Lines: x.ItemCount, Unserved: x.Unserved,
				UnservedQ: x.UnservedQty, Rounds: x.Rounds, Tags: x.Tags}
		}
		out = append(out, v)
	}
	c.JSON(200, gin.H{"data": out})
}

// openSittingScope reads :session and checks its store.
func (s *Server) openSittingScope(c *gin.Context, perms []string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("session"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, app.ErrNotFound)
		return 0, false
	}
	bid, err := s.App.SessionBranch(c, id)
	if err == nil {
		err = s.openPerm(c, bid, perms)
	}
	if err != nil {
		fail(c, err)
		return 0, false
	}
	c.Set("open_branch", bid)
	return id, true
}

type openBillView struct {
	ID        string         `json:"id"`
	TableID   string         `json:"table_id"`
	Table     string         `json:"table"`
	Area      string         `json:"area"`
	Seats     int            `json:"seats"`
	Status    string         `json:"status"`
	Guests    int            `json:"guests"`
	Tags      []string       `json:"tags"`
	MovedFrom string         `json:"moved_from"`
	OpenedAt  string         `json:"opened_at"`
	ClosedAt  *string        `json:"closed_at"`
	Order     *openOrderView `json:"order"`
}

// openBillOf shapes a table's bill as GET /table-sessions/{id} shows it.
func (s *Server) openBillOf(ctx context.Context, b *app.Bill, tz string, pii bool) (openBillView, error) {
	loc := storeLoc(tz)
	v := openBillView{ID: sid(b.SessionID), TableID: sid(b.TableID), Table: b.TableName, Area: b.Area, Seats: b.Seats,
		Status: b.Status, Guests: b.Guests, Tags: b.Tags, MovedFrom: b.MovedFrom, OpenedAt: tfmt(loc, b.OpenedAt),
		ClosedAt: tfmtp(loc, b.ClosedAt)}
	if v.Tags == nil {
		v.Tags = []string{}
	}
	if b.Order != nil {
		o, m, err := s.App.OpenOrder(ctx, b.Order.ID)
		if err != nil {
			return v, err
		}
		ov := openOrderOf(o, m, pii)
		v.Order = &ov
	}
	return v, nil
}

// openBillBack answers with a table's bill; created is a sitting just begun.
func (s *Server) openBillBack(c *gin.Context, id int64, created bool) {
	b, err := s.App.GetBill(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	bid, _ := c.Get("open_branch")
	k := openCaller(c).Key
	v, err := s.openBillOf(c, b, s.branchTZ(c, bid.(int64)), k.PII)
	if err != nil {
		fail(c, err)
		return
	}
	if k.PII && b.Order != nil {
		// the table's order carries the customer's contacts (review a8647ba C2-4)
		_ = s.App.NotePIIReads(c, k.ID, "order", []int64{b.Order.ID})
	}
	st := http.StatusOK
	if created {
		st = http.StatusCreated
	}
	c.JSON(st, gin.H{"data": v})
}

func (s *Server) openBill(c *gin.Context) {
	if id, ok := s.openSittingScope(c, pTable); ok {
		s.openBillBack(c, id, false)
	}
}

func (s *Server) openSeat(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pTable)
	if !ok {
		return
	}
	tid, ok := openParam(c, "table")
	var in struct {
		Guests int      `json:"guests"`
		Tags   []string `json:"tags"`
	}
	if !ok || (c.Request.ContentLength != 0 && !bind(c, &in)) {
		return
	}
	if tb, err := s.App.TableBranch(c, tid); err != nil || tb != bid {
		fail(c, app.ErrNotFound)
		return
	}
	b, err := s.App.OpenTable(c, tid, in.Guests, in.Tags, staffActor(c))
	if err != nil {
		fail(c, err)
		return
	}
	s.openBillBack(c, b.SessionID, true)
}

func (s *Server) openRound(c *gin.Context) {
	id, ok := s.openSittingScope(c, pTable)
	var in app.BatchInput
	if !ok || !bind(c, &in) {
		return
	}
	bid, _ := c.Get("open_branch")
	if !forceStockOK(c, bid.(int64), in.ForceStock) {
		return
	}
	in.Lang = ""
	if _, err := s.App.AddBatch(c, id, "staff", openAppIdem(c), in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openBillBack(c, id, false)
}

func (s *Server) openPatchSitting(c *gin.Context) {
	id, ok := s.openSittingScope(c, pTable)
	var in app.SessionPatch
	if !ok || !bind(c, &in) {
		return
	}
	if _, err := s.App.UpdateSession(c, id, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openBillBack(c, id, false)
}

func (s *Server) openMoveSitting(c *gin.Context) {
	id, ok := s.openSittingScope(c, pTable)
	var in struct {
		TableID int64 `json:"table_id"`
	}
	if !ok || !bind(c, &in) {
		return
	}
	bid, _ := c.Get("open_branch")
	if tb, err := s.App.TableBranch(c, in.TableID); err != nil || tb != bid.(int64) {
		fail(c, app.OpenFieldError("table_id", "no such table at this store"))
		return
	}
	if _, err := s.App.MoveTable(c, id, in.TableID, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openBillBack(c, id, false)
}

func (s *Server) openReleaseSitting(c *gin.Context) {
	id, ok := s.openSittingScope(c, pTable)
	if !ok {
		return
	}
	if _, err := s.App.ReleaseTable(c, id, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openBillBack(c, id, false)
}

// ---- orders the store takes, and add-ons ----

type openQuoteLine struct {
	ItemID    string           `json:"item_id"`
	Name      string           `json:"name"`
	NameEn    string           `json:"name_en"`
	Qty       int              `json:"qty"`
	Currency  string           `json:"currency"`
	UnitPrice int64            `json:"unit_price"`
	LineTotal int64            `json:"line_total"`
	Gift      bool             `json:"gift"`
	Options   []openLineOption `json:"options"`
	Note      string           `json:"note"`
}

func openQuoteLines(l []app.QuoteLine, cur string) []openQuoteLine {
	out := make([]openQuoteLine, 0, len(l))
	for _, x := range l {
		v := openQuoteLine{ItemID: sid(x.ItemID), Name: x.Name, NameEn: x.NameEn, Qty: x.Qty, Currency: cur,
			UnitPrice: x.UnitPrice, LineTotal: x.LineTotal, Gift: x.Gift, Options: []openLineOption{}, Note: x.Note}
		for _, op := range x.Options {
			v.Options = append(v.Options, openLineOption{Group: op.Group, Name: op.Name, NameEn: op.NameEn,
				PriceDelta: op.PriceDelta, Qty: max(1, op.Qty)})
		}
		out = append(out, v)
	}
	return out
}

func openAmountsOf(t app.Totals, cur string) openAmounts {
	return openAmounts{Currency: cur, Subtotal: t.Subtotal, PackagingFee: t.PackagingFee, DeliveryFee: t.DeliveryFee,
		ServiceCharge: t.ServiceCharge, Tax: t.TaxAmount, TaxInclusive: t.TaxInclusive, TaxRateBP: t.TaxRateBP,
		Discount: t.Discount, MerchantDiscount: t.MerchantDiscount, PlatformSubsidy: t.PlatformSubsidy,
		StaffDiscount: t.StaffDiscount, RoundOff: t.RoundOff, Total: t.Total}
}

// openManualIn reads the order desk's form; a discount at checkout moves
// money (§6.6): it needs checkout.discount and the key's 动钱, and counts
// against its daily cap when the order is placed.
func (s *Server) openManualIn(c *gin.Context) (int64, app.StaffOrderInput, bool) {
	var in app.StaffOrderInput
	bid, ok := s.openStoreScope(c, pManual)
	if !ok || !bind(c, &in) || !s.mayUseBrand(c, bid, in.BrandID) || !forceStockOK(c, bid, in.ForceStock) {
		return 0, in, false
	}
	if in.HasAdjust() {
		if err := s.openPerm(c, bid, pDiscount); err != nil {
			fail(c, err)
			return 0, in, false
		}
		if !openMoneyOK(c) {
			return 0, in, false
		}
	}
	return bid, in, true
}

func (s *Server) openManualQuote(c *gin.Context) {
	bid, in, ok := s.openManualIn(c)
	if !ok {
		return
	}
	q, err := s.App.StaffQuote(c, bid, in)
	if err != nil {
		fail(c, err)
		return
	}
	var zone *string
	if q.ZoneID != nil {
		z := sid(*q.ZoneID)
		zone = &z
	}
	c.JSON(200, gin.H{"data": gin.H{"currency": q.Currency, "service_type": q.ServiceType, "zone_id": zone,
		"zone_name": q.ZoneName, "scheduled_for": tfmtp(storeLoc(s.branchTZ(c, bid)), q.ScheduledFor),
		"lines": openQuoteLines(q.Lines, q.Currency), "amounts": openAmountsOf(q.Totals, q.Currency)}})
}

// openOrderBack answers with an order as GET /orders/{id} shows it.
func (s *Server) openOrderBack(c *gin.Context, id int64, status int) {
	o, m, err := s.App.OpenOrder(c, id)
	if err != nil {
		fail(c, err)
		return
	}
	k := openCaller(c).Key
	if k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "order", []int64{id})
	}
	c.JSON(status, gin.H{"data": openOrderOf(o, m, k.PII)})
}

func (s *Server) openManualOrder(c *gin.Context) {
	bid, in, ok := s.openManualIn(c)
	if !ok {
		return
	}
	// paid from the customer's balance at the store (credit) it moves
	// money, as the same field does at the back office's route
	// (keyMoneyFields): 动钱 on the key (§6.6; 评估 96a6f25 第 2 批).
	// credit_later moves none: the customer says yes themselves.
	if in.Credit != nil && !openMoneyOK(c) {
		return
	}
	out, err := s.App.PlaceStaffOrder(c, bid, staffActor(c), openAppIdem(c), in)
	if err != nil {
		fail(c, err)
		return
	}
	s.openOrderBack(c, out.Order.ID, http.StatusCreated)
}

func (s *Server) openAddonIn(c *gin.Context) (int64, app.StaffAddonInput, bool) {
	var in app.StaffAddonInput
	id, ok := s.openOrderScope(c, pManual)
	if !ok || !bind(c, &in) {
		return 0, in, false
	}
	bid, _ := c.Get("open_branch")
	return id, in, forceStockOK(c, bid.(int64), in.ForceStock)
}

func (s *Server) openAddonQuote(c *gin.Context) {
	id, in, ok := s.openAddonIn(c)
	if !ok {
		return
	}
	q, err := s.App.StaffAddonQuote(c, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": gin.H{"currency": q.Currency, "lines": openQuoteLines(q.Lines, q.Currency),
		"subtotal": q.Subtotal, "before": openAmountsOf(q.Before, q.Currency), "after": openAmountsOf(q.After, q.Currency),
		"extra": q.Extra, "promotion_up": q.PromoUp}})
}

func (s *Server) openAddon(c *gin.Context) {
	id, in, ok := s.openAddonIn(c)
	if !ok {
		return
	}
	if _, err := s.App.StaffAddon(c, id, openAppIdem(c), in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	s.openOrderBack(c, id, http.StatusOK)
}

func (s *Server) openAddonDecide(c *gin.Context, accept bool) {
	id, ok := s.openOrderScope(c, pHandle)
	if !ok {
		return
	}
	seq, err := strconv.Atoi(c.Param("seq"))
	if err != nil || seq <= 0 {
		fail(c, app.ErrNotFound)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	if accept {
		_, err = s.App.AcceptAddon(c, id, seq, staffActor(c))
	} else {
		_, err = s.App.RejectAddon(c, id, seq, in.Reason, staffActor(c))
	}
	if err != nil {
		fail(c, err)
		return
	}
	s.openOrderBack(c, id, http.StatusOK)
}

func (s *Server) openAcceptAddon(c *gin.Context) { s.openAddonDecide(c, true) }
func (s *Server) openRejectAddon(c *gin.Context) { s.openAddonDecide(c, false) }
