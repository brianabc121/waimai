package httpapi

import (
	"context"
	"encoding/base64"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The rest of batch 1's reads (docs/OPEN_API_DESIGN.md §6.2): members,
// balances, stock, promotions and coupons, staff and attendance, reports.

// pOpenStock is who may read stock in the back office; the reports are the
// takings page's (pReconcile).
var pOpenStock = need(app.PermInventoryDaily, app.PermInventoryManage)

func (s *Server) openMoreRoutes(g *gin.RouterGroup) {
	s.openHandle(g, "GET", "/stores/:store/members", classRead, "members", "Members of a brand of the store", pMemberView, s.openMembers)
	s.openHandle(g, "GET", "/stores/:store/members/:no", classRead, "members", "One member with addresses", pMemberView, s.openMember)
	s.openHandle(g, "GET", "/stores/:store/members/:no/orders", classRead, "members", "A member's orders", pMemberView, s.openMemberOrders)
	s.openHandle(g, "GET", "/stores/:store/balances", classRead, "balances", "Customers' store balance and stored value", pWalletView, s.openBalances)
	s.openHandle(g, "GET", "/stores/:store/stock", classRead, "stock", "Stock items and levels", pOpenStock, s.openStock)
	s.openHandle(g, "GET", "/stores/:store/stock/moves", classRead, "stock", "Stock moves, newest first", pOpenStock, s.openStockMoves)
	s.openHandle(g, "GET", "/stores/:store/stock/receipts", classRead, "stock", "Goods received", pOpenStock, s.openStockReceipts)
	s.openHandle(g, "GET", "/stores/:store/promotions", classRead, "promotions", "Promotions", pPromo, s.openPromotions)
	s.openHandle(g, "GET", "/stores/:store/coupon-batches", classRead, "promotions", "Coupon batches and how they are used", pPromo, s.openCouponBatches)
	s.openHandle(g, "GET", "/stores/:store/staff", classRead, "staff", "Staff, without phones", pStaffView, s.openStaff)
	s.openHandle(g, "GET", "/stores/:store/attendance", classHeavy, "staff", "Clock-ins and leave", pAttend, s.openAttendance)
	s.openHandle(g, "GET", "/stores/:store/reports/daily", classHeavy, "reports", "Sales by business day", pReconcile, s.openDailyReport)
	s.openHandle(g, "GET", "/stores/:store/reports/items", classHeavy, "reports", "Sales by item", pReconcile, s.openItemReport)
}

// ---- pages by number ----

// A list that pages by number has a cursor of its own kind: "p", the list
// and the page.
func encodePage(list string, page int) *string {
	s := base64.RawURLEncoding.EncodeToString([]byte("p:" + list + ":" + strconv.Itoa(page)))
	return &s
}

func decodePage(list, s string) (int, error) {
	if s == "" {
		return 1, nil
	}
	bad := app.OpenFieldError("cursor", "not a cursor of this list; start again without it")
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return 0, bad
	}
	parts := strings.Split(string(b), ":")
	if len(parts) != 3 || parts[0] != "p" || parts[1] != list {
		return 0, bad
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil || n < 1 {
		return 0, bad
	}
	return n, nil
}

// openPage reads limit and cursor of a list that pages by number.
func openPage(c *gin.Context, list string) (app.Page, bool) {
	size, err := openLimitParam(c)
	if err != nil {
		fail(c, err)
		return app.Page{}, false
	}
	page, err := decodePage(list, c.Query("cursor"))
	if err != nil {
		fail(c, err)
		return app.Page{}, false
	}
	return app.Page{Page: page, PageSize: size}, true
}

func nextPage(list string, p app.Page, total int) *string {
	if p.Page*p.PageSize >= total {
		return nil
	}
	return encodePage(list, p.Page+1)
}

// ---- members ----

// openBrand is ?brand_id= of the store, its main brand when not given.
func (s *Server) openBrand(c *gin.Context, bid int64) (int64, bool) {
	b, err := s.App.BrandOf(c, bid, queryInt(c, "brand_id"))
	if err != nil {
		fail(c, err)
		return 0, false
	}
	return b.ID, true
}

type openMemberView struct {
	ID          string         `json:"id"`
	No          int            `json:"no"`
	BrandID     string         `json:"brand_id"`
	Status      string         `json:"status"`
	Name        string         `json:"name"`
	Phone       string         `json:"phone"`
	Source      string         `json:"source"`
	Currency    string         `json:"currency"`
	Orders      int            `json:"orders"`
	Spent       int64          `json:"spent"`
	LastOrderAt *string        `json:"last_order_at"`
	CreatedAt   string         `json:"created_at"`
	Note        string         `json:"note,omitempty"`
	Addresses   []openAddress  `json:"addresses,omitempty"`
	Masked      bool           `json:"masked"`
	Contact     map[string]any `json:"contact,omitempty"`
}

func openMemberOf(r *app.MemberRow, pii, detail bool) openMemberView {
	loc := storeLoc(r.Timezone)
	m := r.Member
	v := openMemberView{ID: sid(m.ID), No: m.No, BrandID: sid(m.BrandID), Status: m.Status, Name: m.Name, Source: m.Source,
		Currency: r.Currency, Orders: r.Orders, Spent: r.Spent, LastOrderAt: tfmtp(loc, r.LastAt),
		CreatedAt: tfmt(loc, m.CreatedAt), Masked: !pii}
	if pii {
		v.Phone, v.Note = m.Phone, m.Note
		if m.Contact != "" {
			v.Contact = map[string]any{"preferred": m.Contact}
		}
	} else {
		v.Phone = app.OpenMaskPhone(m.Phone)
	}
	if !detail {
		return v
	}
	v.Addresses = []openAddress{}
	for _, ad := range r.Addresses {
		x := openAddress{PlaceName: ad.PlaceName, Lat: ad.Lat, Lng: ad.Lng}
		if pii {
			x.Line, x.Unit, x.Note = ad.Line, ad.Unit, ad.Note
		} else {
			x.Lat, x.Lng = roundCoord(ad.Lat), roundCoord(ad.Lng)
		}
		v.Addresses = append(v.Addresses, x)
	}
	return v
}

var phoneLike = regexp.MustCompile(`[0-9].*[0-9].*[0-9].*[0-9].*[0-9]`)

func (s *Server) openMembers(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pMemberView)
	if !ok {
		return
	}
	brand, ok := s.openBrand(c, bid)
	if !ok {
		return
	}
	p, ok := openPage(c, "members")
	if !ok {
		return
	}
	k := openCaller(c).Key
	q := strings.TrimSpace(c.Query("q"))
	// without the customers' contacts a phone number cannot be looked up
	if !k.PII && phoneLike.MatchString(q) {
		fail(c, app.ErrD(http.StatusForbidden, "CUSTOMER_CONTACTS_OFF", "finding members by phone needs the key's customer contacts",
			map[string]any{"field": "q"}))
		return
	}
	sort := c.DefaultQuery("sort", "new")
	if sort != "new" && sort != "recent" && sort != "orders" && sort != "spent" {
		fail(c, app.OpenFieldError("sort", "new, recent, orders or spent"))
		return
	}
	l, err := s.App.ListMembers(c, app.MemberFilter{BranchID: bid, BrandID: brand, Q: q, NameOnly: !k.PII, Status: c.Query("status"),
		Sort: sort, Page: p})
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]openMemberView, len(l.Items))
	ids := make([]int64, len(l.Items))
	for i := range l.Items {
		out[i] = openMemberOf(&l.Items[i], k.PII, false)
		ids[i] = l.Items[i].ID
	}
	if k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "member", ids)
	}
	c.JSON(200, gin.H{"data": out, "total": l.Total, "next_cursor": nextPage("members", p, l.Total)})
}

func (s *Server) openMemberNo(c *gin.Context) (bid, brand int64, no int, ok bool) {
	if bid, ok = s.openStoreScope(c, pMemberView); !ok {
		return
	}
	if brand, ok = s.openBrand(c, bid); !ok {
		return
	}
	n, err := strconv.Atoi(c.Param("no"))
	if err != nil || n < 0 {
		fail(c, app.ErrNotFound)
		return 0, 0, 0, false
	}
	return bid, brand, n, true
}

func (s *Server) openMember(c *gin.Context) {
	bid, brand, no, ok := s.openMemberNo(c)
	if !ok {
		return
	}
	r, err := s.App.MemberByNo(c, bid, brand, no)
	if err != nil {
		fail(c, err)
		return
	}
	k := openCaller(c).Key
	if k.PII {
		_ = s.App.NotePIIReads(c, k.ID, "member", []int64{r.ID})
	}
	c.JSON(200, gin.H{"data": openMemberOf(r, k.PII, true)})
}

type openMemberOrder struct {
	ID          string `json:"id"`
	StoreID     string `json:"store_id"`
	Number      string `json:"number"`
	ServiceType string `json:"service_type"`
	Status      string `json:"status"`
	Currency    string `json:"currency"`
	Total       int64  `json:"total"`
	Items       string `json:"items"`
	CreatedAt   string `json:"created_at"`
}

func (s *Server) openMemberOrders(c *gin.Context) {
	bid, brand, no, ok := s.openMemberNo(c)
	if !ok {
		return
	}
	p, ok := openPage(c, "member_orders")
	if !ok {
		return
	}
	id, err := s.App.MemberIDByNo(c, bid, brand, no)
	if err != nil {
		fail(c, err)
		return
	}
	l, err := s.App.MemberOrderHistoryIn(c, id, keyReach(openCaller(c).User), p)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]openMemberOrder, len(l.Items))
	for i, o := range l.Items {
		out[i] = openMemberOrder{ID: o.OrderNo, StoreID: sid(o.BranchID), Number: o.PublicNo, ServiceType: o.ServiceType,
			Status: app.DisplayStatus(o.AcceptanceStatus, o.FulfillmentStatus), Currency: o.Currency, Total: o.Total,
			Items: o.Items, CreatedAt: tfmt(storeLoc(o.Timezone), o.CreatedAt)}
	}
	c.JSON(200, gin.H{"data": out, "total": l.Total, "next_cursor": nextPage("member_orders", p, l.Total)})
}

// ---- balances ----

type openBalanceView struct {
	CustomerID string  `json:"customer_id"`
	Phone      string  `json:"phone"`
	Balance    int64   `json:"balance"`
	Principal  int64   `json:"stored_principal"`
	Bonus      int64   `json:"stored_bonus"`
	Frozen     bool    `json:"frozen"`
	LastTopup  *string `json:"last_topup_at"`
}

// openBalances is what customers hold at the store: refunds kept as store
// balance and stored value (principal and bonus), one row a customer.
func (s *Server) openBalances(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pWalletView)
	if !ok {
		return
	}
	k := openCaller(c).Key
	credit, stored, out, err := s.openBalanceRows(c, bid, queryInt(c, "customer_id"), k.PII)
	if err != nil {
		fail(c, err)
		return
	}
	if k.PII {
		// the numbers read whole leave a trace (review a8647ba B-8)
		ids := make([]int64, 0, len(out))
		for _, r := range out {
			if id, err := strconv.ParseInt(r.CustomerID, 10, 64); err == nil {
				ids = append(ids, id)
			}
		}
		_ = s.App.NotePIIReads(c, k.ID, "customer", ids)
	}
	c.JSON(200, gin.H{"data": gin.H{"currency": credit.Currency, "balance_owed": credit.Owed,
		"stored_principal": stored.Principal, "stored_bonus": stored.Bonus, "customers": out}})
}

// openBalanceRows is the store's customers' balances and stored value, one
// row a customer (cust: only that one).
func (s *Server) openBalanceRows(ctx context.Context, bid, cust int64, pii bool) (*app.BranchCredit, *app.BranchStored, []openBalanceView, error) {
	credit, err := s.App.BranchCredit(ctx, bid, app.CreditFilter{Customer: cust})
	if err != nil {
		return nil, nil, nil, err
	}
	if cust != 0 {
		// the store's page lists the 500 who hold the most; one customer is
		// looked up by itself (review a8647ba B-6)
		credit.Holders = []app.CreditHolder{}
		h, err := s.App.StoreCreditOf(ctx, bid, cust)
		if err != nil {
			return nil, nil, nil, err
		}
		if h != nil {
			credit.Holders = append(credit.Holders, *h)
		}
	}
	stored, err := s.App.BranchStored(ctx, bid, cust)
	if err != nil {
		return nil, nil, nil, err
	}
	// the back office's lists mask the numbers already: the open API reads
	// them as stored and masks them once, its own way (review a8647ba B-4)
	ids := []int64{}
	for _, h := range credit.Holders {
		ids = append(ids, h.CustomerID)
	}
	for _, h := range stored.Holders {
		ids = append(ids, h.CustomerID)
	}
	phones, err := s.App.CustomerPhones(ctx, ids)
	if err != nil {
		return nil, nil, nil, err
	}
	loc := storeLoc(s.branchTZ(ctx, bid))
	rows := map[int64]*openBalanceView{}
	order := []int64{}
	row := func(id int64) *openBalanceView {
		if r := rows[id]; r != nil {
			return r
		}
		r := &openBalanceView{CustomerID: sid(id), Phone: app.OpenMaskPhone(phones[id])}
		if pii {
			r.Phone = phones[id]
		}
		rows[id] = r
		order = append(order, id)
		return r
	}
	for _, h := range credit.Holders {
		r := row(h.CustomerID)
		r.Balance, r.Frozen = h.Balance, r.Frozen || h.Frozen
	}
	for _, h := range stored.Holders {
		r := row(h.CustomerID)
		r.Principal, r.Bonus, r.Frozen = h.Principal, h.Bonus, r.Frozen || h.Frozen
		r.LastTopup = tfmtp(loc, h.LastTopup)
	}
	out := make([]openBalanceView, 0, len(order))
	for _, id := range order {
		out = append(out, *rows[id])
	}
	return credit, stored, out, nil
}

// openWalletOf is what wallet.changed carries: one customer's balance and
// stored value at the store, without the phone (§6.8).
func (s *Server) openWalletOf(ctx context.Context, bid, cust int64) (map[string]any, error) {
	credit, _, rows, err := s.openBalanceRows(ctx, bid, cust, false)
	if err != nil {
		return nil, err
	}
	v := map[string]any{"customer_id": sid(cust), "currency": credit.Currency, "balance": int64(0), "stored_principal": int64(0),
		"stored_bonus": int64(0), "frozen": false, "last_topup_at": nil}
	for _, r := range rows {
		if r.CustomerID == sid(cust) {
			v["balance"], v["stored_principal"], v["stored_bonus"], v["frozen"], v["last_topup_at"] =
				r.Balance, r.Principal, r.Bonus, r.Frozen, r.LastTopup
		}
	}
	return v, nil
}

// branchTZ is the store's time zone.
func (s *Server) branchTZ(c context.Context, bid int64) string {
	b, err := s.App.BranchByID(c, bid)
	if err != nil {
		return "UTC"
	}
	return b.Timezone
}

// ---- stock ----

func (s *Server) openStock(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pOpenStock)
	if !ok {
		return
	}
	v, err := s.App.StockOverview(c, currentUser(c), bid)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]gin.H, 0, len(v.Items))
	for _, it := range v.Items {
		var cat *string
		if it.CategoryID != nil {
			x := sid(*it.CategoryID)
			cat = &x
		}
		bc := it.Barcodes
		if bc == nil {
			bc = []string{}
		}
		out = append(out, gin.H{"id": sid(it.ID), "code": it.Code, "name": it.Name, "class": it.Class, "category_id": cat,
			"unit": it.Unit, "barcodes": bc, "archived": it.Archived, "expiry": it.Expiry, "level": it.Level})
	}
	cats := make([]gin.H, 0, len(v.Categories))
	for _, ct := range v.Categories {
		cats = append(cats, gin.H{"id": sid(ct.ID), "name": ct.Name})
	}
	c.JSON(200, gin.H{"data": gin.H{"items": out, "categories": cats, "costs_shown": v.CanCost, "quantities_shown": v.SeeQty}})
}

func (s *Server) openStockMoves(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pOpenStock)
	if !ok {
		return
	}
	limit, err := openLimitParam(c)
	if err != nil {
		fail(c, err)
		return
	}
	f := app.StockMoveFilter{Kind: c.Query("kind"), StockItemID: queryInt(c, "stock_item_id"), Limit: limit}
	if cur := c.Query("cursor"); cur != "" {
		n, err := decodePage("moves", cur)
		if err != nil {
			fail(c, err)
			return
		}
		f.Before = int64(n)
	}
	l, err := s.App.StockMoves(c, currentUser(c), bid, f)
	if err != nil {
		fail(c, err)
		return
	}
	loc := storeLoc(s.branchTZ(c, bid))
	out := make([]gin.H, len(l))
	for i, m := range l {
		// the order as GET /orders/{order} names it (its 订单编号) and the
		// store's own number of it (Hippo-5), as an order's id and number
		var order, number *string
		if m.OrderSerial != "" {
			order, number = &m.OrderSerial, &m.OrderNo
		}
		out[i] = gin.H{"id": sid(m.ID), "at": tfmt(loc, m.At), "kind": m.Kind, "stock_item_id": sid(m.StockItemID),
			"name": m.Name, "unit": m.Unit, "qty": m.Qty, "amount": m.Amount, "order_id": order, "order_number": number,
			"doc_no": m.DocNo, "by": m.By, "note": m.Note}
	}
	var next *string
	if len(l) == limit && len(l) > 0 {
		next = encodePage("moves", int(l[len(l)-1].ID))
	}
	c.JSON(200, gin.H{"data": out, "next_cursor": next})
}

func (s *Server) openStockReceipts(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pOpenStock)
	if !ok {
		return
	}
	l, err := s.App.StockDocs(c, currentUser(c), bid, "receive")
	if err != nil {
		fail(c, err)
		return
	}
	loc := storeLoc(s.branchTZ(c, bid))
	out := make([]gin.H, len(l))
	for i, d := range l {
		lines := make([]gin.H, len(d.Lines))
		for j, ln := range d.Lines {
			lines[j] = gin.H{"stock_item_id": sid(ln.StockItemID), "name": ln.Name, "unit": ln.Unit, "qty": ln.Qty,
				"amount": ln.Amount}
		}
		out[i] = gin.H{"id": sid(d.ID), "no": d.No, "status": d.Status, "supplier": d.SupplierName, "total": d.Total,
			"note": d.Note, "by": d.By, "created_at": tfmt(loc, d.CreatedAt), "voided_at": tfmtp(loc, d.VoidedAt), "lines": lines}
	}
	c.JSON(200, gin.H{"data": out})
}

// ---- promotions and coupons ----

func (s *Server) openPromotions(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pPromo)
	if !ok {
		return
	}
	l, err := s.App.ListPromotions(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	loc := storeLoc(s.branchTZ(c, bid))
	cur := s.storeCurrency(c, bid)
	out := make([]gin.H, len(l))
	for i := range l {
		out[i] = openPromotionOf(&l[i], loc, cur)
	}
	c.JSON(200, gin.H{"data": out})
}

func openPromotionOf(p *app.Promotion, loc *time.Location, cur string) gin.H {
	return gin.H{"id": sid(p.ID), "name": p.Name, "name_en": p.NameEn, "kind": p.Kind, "status": p.Status,
		"live_now": p.LiveNow, "scope": p.Scope, "currency": cur, "threshold": p.Threshold, "value": p.Value,
		"max_discount": p.MaxDiscount, "delivery": p.AppliesDelivery, "pickup": p.AppliesPickup,
		"starts_at": tfmtp(loc, p.StartsAt), "ends_at": tfmtp(loc, p.EndsAt), "daily_start": p.DailyStart,
		"daily_end": p.DailyEnd, "total_quota": p.TotalQuota, "per_phone_limit": p.PerPhoneLimit, "used": p.UsedCount,
		"item_ids": sids(p.ItemIDs), "brand_ids": sids(p.BrandIDs), "head_office": p.HQPromotionID != nil}
}

func (s *Server) openCouponBatches(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pPromo)
	if !ok {
		return
	}
	l, err := s.App.ListStoreBatches(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]gin.H, len(l))
	for i := range l {
		out[i] = openBatchOf(&l[i])
	}
	c.JSON(200, gin.H{"data": out})
}

func openBatchOf(b *app.BatchRow) gin.H {
	var brand *string
	if b.BrandID != nil {
		x := sid(*b.BrandID)
		brand = &x
	}
	return gin.H{"id": sid(b.ID), "name": b.Name, "name_en": b.NameEn, "kind": b.Kind, "source": b.Source,
		"status": b.Status, "brand_id": brand, "currency": b.Currency, "value": b.Value, "threshold": b.Threshold,
		"valid_days": b.ValidDays, "total_quota": b.TotalQuota, "per_customer": b.PerCustomer,
		"order_kinds": b.OrderKinds, "issued": b.Stats.Issued, "used": b.Stats.Used, "open": b.Stats.Open,
		"discount_given": b.Stats.Spent}
}

// ---- staff ----

func (s *Server) openStaff(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pStaffView)
	if !ok {
		return
	}
	l, err := s.App.ListStaff(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]gin.H, 0, len(l))
	for _, m := range l {
		posts := make([]string, 0, len(m.Posts))
		for _, p := range m.Posts {
			posts = append(posts, p.Kind)
		}
		// never the phone, nor the sign-in name (§6.2)
		out = append(out, gin.H{"id": sid(m.ID), "name": m.DisplayName, "role": m.Role, "active": m.Active,
			"on_duty": m.OnDuty, "posts": posts, "hired_on": m.HiredOn, "brand_ids": sids(m.BrandIDs)})
	}
	c.JSON(200, gin.H{"data": out})
}

// openDays reads from and to (YYYY-MM-DD) on the store's clock, at most 31
// days; both default to today.
func openDays(c *gin.Context, tz string) (string, string, bool) {
	today := time.Now().In(storeLoc(tz)).Format("2006-01-02")
	from, to := c.DefaultQuery("from", today), c.DefaultQuery("to", today)
	if err := app.OpenDays(from, to); err != nil {
		fail(c, err)
		return "", "", false
	}
	return from, to, true
}

func (s *Server) openAttendance(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pAttend)
	if !ok {
		return
	}
	tz := s.branchTZ(c, bid)
	from, to, ok := openDays(c, tz)
	if !ok {
		return
	}
	v, err := s.App.Attendance(c, bid, from, to)
	if err != nil {
		fail(c, err)
		return
	}
	loc := storeLoc(v.Timezone)
	staff := make([]gin.H, len(v.Staff))
	for i, m := range v.Staff {
		staff[i] = gin.H{"id": sid(m.ID), "name": m.DisplayName, "role": m.Role, "active": m.Active, "left": m.Gone}
	}
	shifts := make([]gin.H, 0, len(v.Shifts))
	for _, sh := range v.Shifts {
		shifts = append(shifts, gin.H{"id": sid(sh.ID), "staff_id": sid(sh.UserID), "day": sh.Day,
			"started_at": tfmt(loc, sh.StartedAt), "ended_at": tfmtp(loc, sh.EndedAt), "minutes": sh.Minutes,
			"edited": sh.Edited, "voided": sh.Voided})
	}
	leaves := make([]gin.H, len(v.Leaves))
	for i, l := range v.Leaves {
		leaves[i] = gin.H{"staff_id": sid(l.UserID), "type": l.TypeCode, "type_name": l.TypeName,
			"starts_at": tfmt(loc, l.StartsAt), "ends_at": tfmt(loc, l.EndsAt)}
	}
	c.JSON(200, gin.H{"data": gin.H{"from": v.From, "to": v.To, "timezone": v.Timezone, "staff": staff,
		"clock_ins": shifts, "leaves": leaves}})
}

// ---- reports ----

// openDailyReport is the takings page over the days asked: what came in by
// payment method and order type, the discounts and refunds, and day by day.
func (s *Server) openDailyReport(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pReconcile)
	if !ok {
		return
	}
	from, to, ok := openDays(c, s.branchTZ(c, bid))
	if !ok {
		return
	}
	r, err := s.App.OpenDailySales(c, bid, from, to)
	if err != nil {
		fail(c, err)
		return
	}
	pays := make([]gin.H, len(r.Rows))
	for i, x := range r.Rows {
		var platform *string
		if x.PlatformID != 0 {
			p := sid(x.PlatformID)
			platform = &p
		}
		pays[i] = gin.H{"pay_type": x.PayType, "name": x.Name, "platform_id": platform, "orders": x.Count, "amount": x.Amount}
	}
	types := make([]gin.H, len(r.Types))
	for i, x := range r.Types {
		types[i] = gin.H{"kind": x.Kind, "type": x.Type, "source": x.Source, "name": x.Name, "orders": x.Count, "amount": x.Amount}
	}
	d := r.Discounts
	c.JSON(200, gin.H{"data": gin.H{"from": r.From, "to": r.To, "currency": r.Currency, "timezone": r.Timezone,
		"orders": r.Count, "takings": r.Total, "refunds": r.Refunds.Total, "net": r.Net,
		"refunds_to_balance": r.Refunds.ToCredit, "payments": pays, "order_types": types,
		"discounts": gin.H{"promotion": d.Promotion, "coupon": d.Coupon, "checkout": d.Staff, "round_off": d.RoundOff,
			"platform_merchant": d.PlatformMerchant, "platform_subsidy": d.PlatformSubsidy, "total": d.Total},
		"days": r.Days}})
}

func (s *Server) openItemReport(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pReconcile)
	if !ok {
		return
	}
	from, to, ok := openDays(c, s.branchTZ(c, bid))
	if !ok {
		return
	}
	l, err := s.App.OpenItemSales(c, bid, from, to)
	if err != nil {
		fail(c, err)
		return
	}
	cur := s.storeCurrency(c, bid)
	out := make([]gin.H, len(l))
	for i, x := range l {
		var item *string
		if x.ItemID != 0 {
			id := sid(x.ItemID)
			item = &id
		}
		out[i] = gin.H{"item_id": item, "code": x.Code, "name": x.Name, "qty": x.Qty, "amount": x.Amount}
	}
	c.JSON(200, gin.H{"data": gin.H{"from": from, "to": to, "currency": cur, "items": out}})
}
