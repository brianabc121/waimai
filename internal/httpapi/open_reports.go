package httpapi

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// The store's money reports in the stable API (docs/OPEN_API_DESIGN.md §6.2,
// §14.1 评估 96a6f25 第 7 批): the reconciliation page, the bill, the shift
// report, and exports of them over more days than a read gives.
//
// Each answers what the back office's page of the same name reads, from the
// same functions (app.Reconciliation, app.Bills, app.BillSummary,
// app.ShiftDay, app.ShiftRange) for the whole store. No sum is worked out
// here: the figures are those functions', written with ids as strings and
// times on the store's clock, so a key and the page cannot read two
// different amounts (docs/PRICING_CHECK.md §3 第 144 格, BALANCE_CHECK.md
// KF-B5). Nothing here moves money or posts to the ledger.

// pExport: who may read the bills or the reconciliation may ask for an
// export; which report it may be of is checked by its kind (exportPerm).
var pExport = need(app.PermBills, app.PermReconcile)

func (s *Server) openReportRoutes(g *gin.RouterGroup) {
	s.openHandle(g, "GET", "/stores/:store/reports/reconciliation", classHeavy, "reports",
		"The reconciliation page: takings by payment method, the cash drawer, discounts, refunds, balances and stored value", pReconcile,
		s.openReconciliation)
	s.openHandle(g, "GET", "/stores/:store/reports/bills", classHeavy, "reports",
		"The bill: delivery, pickup and service orders with what each discount took off", pBills, s.openBills)
	s.openHandle(g, "GET", "/stores/:store/reports/bills/summary", classHeavy, "reports",
		"The bill summed up: by kind of discount, by day, balances, stored value and the platform's statements", pBills, s.openBillSummary)
	s.openHandle(g, "GET", "/stores/:store/reports/shifts", classHeavy, "reports", "Sales by shift over the days asked", pReconcile,
		s.openShiftRange)
	s.openHandle(g, "GET", "/stores/:store/reports/shifts/:day", classHeavy, "reports",
		"One day's shifts side by side, each with its sales, takings, staff and cash count", pReconcile, s.openShiftDay)
	s.openWrite(g, "POST", "/stores/:store/exports", "reports",
		"Ask for a report over up to 366 days; it is made in the background and export.ready says when", pExport, openExportBody(),
		s.openNewExport)
	// asking for an export reads: a read-only key may (openAdmit)
	s.openReads("POST", "/stores/:store/exports")
	s.openHandle(g, "GET", "/stores/:store/exports/:export", classRead, "reports", "An export: whether its file is ready", pExport,
		s.openExport)
	s.openHandle(g, "GET", "/stores/:store/exports/:export/file", classHeavy, "reports",
		"A ready export's file: the report as JSON, kept 24 hours", pExport, s.openExportFile)
}

// openReads marks a route that is no GET and yet changes nothing of the
// store: a key that only reads may call it.
func (s *Server) openReads(method, path string) {
	key := method + " /open/v1" + path
	r := s.open.routes[key]
	r.Reads = true
	s.open.routes[key] = r
	for i := range s.open.list {
		if s.open.list[i].Method == method && s.open.list[i].Path == r.Path {
			s.open.list[i].Reads = true
		}
	}
}

// openExportBody is POST /stores/{store}/exports.
func openExportBody() map[string]any {
	day := func(what string) map[string]any {
		return map[string]any{"type": "string", "format": "date", "description": what}
	}
	out := specObj(map[string]any{
		"kind": map[string]any{"type": "string", "enum": app.OpenExportKinds,
			"description": "the report: bills, reconciliation or shifts, as GET /stores/{store}/reports/{kind} answers it"},
		"from": day("the first day, on the store's clock"),
		"to":   day("the last day; at most 366 days from the first"),
		"filter": map[string]any{"type": "string",
			"description": "bills only: coupon, none, promotion, dish_promotion, store_free, store_threshold, store_delivery or platform_free"},
	}, "kind", "from", "to")
	out["description"] = "A report over more days than a read gives. A read-only key may ask for one: an export changes nothing of the store."
	out["example"] = map[string]any{"kind": "bills", "from": "2026-01-01", "to": "2026-12-31"}
	return out
}

// exportPerm: an export is read by who may read its report.
func exportPerm(kind string) []string {
	if kind == "bills" {
		return pBills
	}
	return pReconcile
}

// openBackView writes what the back office answers as the stable API
// writes (§6.4): "id", "…_id" and "…_ids" become strings of digits (none
// for 0: there is no such thing), and the times ("at", "…_at", a shift's
// "from" and "to") are on the store's clock. Amounts and counts are left
// exactly as they are.
func openBackView(v any, loc *time.Location) any {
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
	id := func(x any) any {
		n, ok := x.(json.Number)
		if !ok || strings.ContainsAny(string(n), ".eE") {
			return x
		}
		if n == "0" {
			return nil
		}
		return string(n)
	}
	var walk func(x any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			for k, y := range t {
				switch {
				case k == "id" || strings.HasSuffix(k, "_id"):
					t[k] = id(y)
				case strings.HasSuffix(k, "_ids"):
					if l, ok := y.([]any); ok {
						for i := range l {
							l[i] = id(l[i])
						}
					}
				case k == "at" || k == "from" || k == "to" || strings.HasSuffix(k, "_at"):
					if str, ok := y.(string); ok && strings.Contains(str, "T") {
						if at, err := time.Parse(time.RFC3339Nano, str); err == nil {
							t[k] = tfmt(loc, at)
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

// ---- the bill ----

// openBillSums are the money columns of a bill's row, and of its total.
type openBillSums struct {
	Food             int64 `json:"food"`
	DeliveryFee      int64 `json:"delivery_fee"`
	Promotion        int64 `json:"promotion"`
	DishPromotion    int64 `json:"dish_promotion"`
	StoreFree        int64 `json:"store_free"`
	StoreThreshold   int64 `json:"store_threshold"`
	StoreDelivery    int64 `json:"store_delivery"`
	PlatformFree     int64 `json:"platform_free"`
	DeliveryPlatform int64 `json:"delivery_platform"`
	Paid             int64 `json:"paid"`
	Takings          int64 `json:"takings"`
	PlatformFee      int64 `json:"platform_fee"`
}

func openBillSumsOf(o *app.BillOrder) openBillSums {
	return openBillSums{Food: o.Food, DeliveryFee: o.DeliveryFee, Promotion: o.Promotion, DishPromotion: o.DishPromotion,
		StoreFree: o.StoreFree, StoreThreshold: o.StoreThreshold, StoreDelivery: o.StoreDelivery, PlatformFree: o.PlatformFree,
		DeliveryPlatform: o.DeliveryPlatform, Paid: o.Paid, Takings: o.Takings, PlatformFee: o.PlatformFee}
}

type openBillDiscount struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	FundedBy string `json:"funded_by"`
	Amount   int64  `json:"amount"`
	// Source is where a coupon came from: repurchase, claim, new_customer,
	// manual; "" for a promotion
	Source string `json:"source"`
}

// openBillRow is one order of the bill. ID is the order number, as every
// order's id in the stable API. State: completed, cancelled, failed (the
// delivery did not happen) or open; only completed orders have amounts
// paid and count in the total.
type openBillRow struct {
	ID          string  `json:"id"`
	Number      string  `json:"number"`
	BrandID     *string `json:"brand_id"`
	Kind        string  `json:"kind"`
	ServiceType string  `json:"service_type"`
	State       string  `json:"state"`
	CreatedAt   string  `json:"created_at"`
	At          string  `json:"at"`
	openBillSums
	Discounts []openBillDiscount `json:"discounts"`
}

func openBillOf(l *app.BillList) gin.H {
	loc := storeLoc(l.Timezone)
	rows := make([]openBillRow, len(l.Orders))
	for i := range l.Orders {
		o := &l.Orders[i]
		r := openBillRow{ID: o.OrderNo, Number: o.PublicNo, Kind: o.Kind, ServiceType: o.ServiceType, State: o.State,
			CreatedAt: tfmt(loc, o.CreatedAt), At: tfmt(loc, o.At), openBillSums: openBillSumsOf(o), Discounts: []openBillDiscount{}}
		if o.BrandID != 0 {
			b := sid(o.BrandID)
			r.BrandID = &b
		}
		for _, d := range o.Discounts {
			r.Discounts = append(r.Discounts, openBillDiscount{Kind: d.Kind, Name: d.Name, NameEn: d.NameEn, FundedBy: d.FundedBy,
				Amount: d.Amount, Source: d.Source})
		}
		rows[i] = r
	}
	return gin.H{"from": l.From, "to": l.To, "currency": l.Currency, "timezone": l.Timezone, "count": l.Count, "shown": l.Shown,
		"total": openBillSumsOf(&l.Sum), "orders": rows}
}

// openBillSummaryOf: the summary as the page reads it; of the platform's
// monthly statements only what is the store's own business, and of the
// merchant's balance with the platform the numbers, not each withdrawal's
// notes.
func openBillSummaryOf(sum *app.BillSummary) any {
	loc := storeLoc(sum.Timezone)
	v, ok := openBackView(sum, loc).(map[string]any)
	if !ok {
		return sum
	}
	list := make([]gin.H, len(sum.Settlements))
	for i, x := range sum.Settlements {
		// a statement is the month's summary: its orders' amounts went into
		// the merchant's balance (balances) as each was completed
		list[i] = gin.H{"id": sid(x.ID), "month": x.Month, "currency": x.Currency, "orders": x.Orders, "amount": x.Amount}
	}
	v["settlements"] = list
	bals := make([]gin.H, len(sum.Balances))
	for i, x := range sum.Balances {
		bals[i] = gin.H{"currency": x.Currency, "balance": x.Balance, "coupon_in": x.CouponIn, "taken_back": x.TakenBack,
			"paid_out": x.PaidOut, "to_fee": x.ToFee}
	}
	v["balances"] = bals
	delete(v, "withdrawals")
	return v
}

// ---- the reports, as a read and as an export ----

// openReport is the report of a kind over the store's days from..to: what
// its read answers under "data". all: every order of a bill, not the
// first 2,000 (an export); the total is of all of them either way. rows counts a bill's orders.
func (s *Server) openReport(ctx context.Context, kind string, bid int64, from, to, filter string, all bool) (data any, rows int, err error) {
	switch kind {
	case "bills":
		var l *app.BillList
		if all {
			l, err = s.App.BillsFile(ctx, bid, nil, from, to, filter)
		} else {
			l, err = s.App.Bills(ctx, bid, nil, from, to, filter)
		}
		if err != nil {
			return nil, 0, err
		}
		return openBillOf(l), l.Shown, nil
	case "reconciliation":
		r, err := s.App.Reconciliation(ctx, bid, nil, from, to)
		if err != nil {
			return nil, 0, err
		}
		return openBackView(r, storeLoc(r.Timezone)), 0, nil
	case "shifts":
		r, err := s.App.ShiftRange(ctx, bid, nil, from, to)
		if err != nil {
			return nil, 0, err
		}
		return openBackView(r, storeLoc(r.Timezone)), len(r.Days), nil
	}
	return nil, 0, fmt.Errorf("no report %q", kind)
}

func (s *Server) openReportRead(c *gin.Context, kind string, perms []string) {
	bid, ok := s.openStoreScope(c, perms)
	if !ok {
		return
	}
	from, to, ok := openDays(c, s.branchTZ(c, bid))
	if !ok {
		return
	}
	filter := ""
	if kind == "bills" {
		if filter = c.Query("filter"); !app.OpenBillFilter(filter) {
			fail(c, app.OpenFieldError("filter", "coupon, none, promotion, dish_promotion, store_free, store_threshold, store_delivery or platform_free"))
			return
		}
	}
	data, _, err := s.openReport(c, kind, bid, from, to, filter, false)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": data})
}

func (s *Server) openReconciliation(c *gin.Context) {
	s.openReportRead(c, "reconciliation", pReconcile)
}
func (s *Server) openBills(c *gin.Context)      { s.openReportRead(c, "bills", pBills) }
func (s *Server) openShiftRange(c *gin.Context) { s.openReportRead(c, "shifts", pReconcile) }

func (s *Server) openBillSummary(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pBills)
	if !ok {
		return
	}
	from, to, ok := openDays(c, s.branchTZ(c, bid))
	if !ok {
		return
	}
	sum, err := s.App.BillSummary(c, bid, nil, from, to)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": openBillSummaryOf(sum)})
}

func (s *Server) openShiftDay(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pReconcile)
	if !ok {
		return
	}
	day := c.Param("day")
	if _, err := time.Parse("2006-01-02", day); err != nil {
		fail(c, app.OpenFieldError("day", "a day like 2026-12-15"))
		return
	}
	r, err := s.App.ShiftDay(c, bid, nil, day)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": openBackView(r, storeLoc(r.Timezone))})
}

// ---- exports ----

func (s *Server) openExportOf(ctx context.Context, e *app.OpenExport) map[string]any {
	return openBriefOf(app.OpenExportBrief(e), storeLoc(s.branchTZ(ctx, e.BranchID)))
}

func (s *Server) openNewExport(c *gin.Context) {
	bid, ok := s.openStoreScope(c, pExport)
	if !ok {
		return
	}
	var in struct {
		Kind   string `json:"kind"`
		From   string `json:"from"`
		To     string `json:"to"`
		Filter string `json:"filter"`
	}
	if !bind(c, &in) {
		return
	}
	// which report: a key that reads the bills is not thereby let into the
	// reconciliation, nor the other way round
	if slices.Contains(app.OpenExportKinds, in.Kind) {
		if err := s.openPerm(c, bid, exportPerm(in.Kind)); err != nil {
			fail(c, err)
			return
		}
	}
	e, err := s.App.NewOpenExport(c, bid, openCaller(c).Key.ID, in.Kind, in.From, in.To, in.Filter)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"data": s.openExportOf(c, e)})
}

// openExportScope reads :export of :store for a key that may read its report.
func (s *Server) openExportScope(c *gin.Context) (bid, id int64, ok bool) {
	if bid, ok = s.openStoreScope(c, pExport); !ok {
		return 0, 0, false
	}
	id, err := strconv.ParseInt(c.Param("export"), 10, 64)
	if err != nil || id <= 0 {
		fail(c, app.ErrNotFound)
		return 0, 0, false
	}
	return bid, id, true
}

func (s *Server) openExport(c *gin.Context) {
	bid, id, ok := s.openExportScope(c)
	if !ok {
		return
	}
	e, err := s.App.OpenExportByID(c, bid, id)
	if err == nil {
		err = s.openPerm(c, bid, exportPerm(e.Kind))
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"data": s.openExportOf(c, e)})
}

func (s *Server) openExportFile(c *gin.Context) {
	bid, id, ok := s.openExportScope(c)
	if !ok {
		return
	}
	// whose report it is first: a key that may not read it learns nothing
	// of its state either
	e, err := s.App.OpenExportByID(c, bid, id)
	if err == nil {
		err = s.openPerm(c, bid, exportPerm(e.Kind))
	}
	var gz []byte
	if err == nil {
		e, gz, err = s.App.OpenExportFile(c, bid, id)
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Content-Type", "application/json; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s_%s_%s.json"`, e.Kind, e.From, e.To))
	c.Header("Vary", "Accept-Encoding")
	if takesGzip(c.GetHeader("Accept-Encoding")) {
		c.Header("Content-Encoding", "gzip")
		c.Header("Content-Length", strconv.Itoa(len(gz)))
		c.Status(200)
		_, _ = c.Writer.Write(gz)
		return
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		fail(c, err)
		return
	}
	defer zr.Close()
	c.Header("Content-Length", strconv.FormatInt(e.Size, 10))
	c.Status(200)
	_, _ = io.Copy(c.Writer, zr)
}

// takesGzip says a caller's Accept-Encoding takes gzip: named, or by "*",
// and not at q=0, which refuses it.
func takesGzip(accept string) bool {
	any := false
	for _, part := range strings.Split(accept, ",") {
		name, params, _ := strings.Cut(part, ";")
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				if x, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = x
				}
			}
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "gzip", "x-gzip":
			return q > 0
		case "*":
			any = q > 0
		}
	}
	return any
}

// exportTimeout: how long one export may take to be made.
const exportTimeout = 5 * time.Minute

type countWriter struct {
	w io.Writer
	n int64
}

func (w *countWriter) Write(p []byte) (int, error) {
	n, err := w.w.Write(p)
	w.n += int64(n)
	return n, err
}

// buildExport makes an export's file: {"export": which one, "data": the
// report as its read answers it}, every order of a bill.
func (s *Server) buildExport(ctx context.Context, e *app.OpenExport) error {
	ctx, cancel := context.WithTimeout(ctx, exportTimeout)
	defer cancel()
	b, err := s.App.BranchByID(ctx, e.BranchID)
	if err != nil {
		return err
	}
	data, rows, err := s.openReport(ctx, e.Kind, e.BranchID, e.From, e.To, e.Filter, true)
	if err != nil {
		return err
	}
	which := gin.H{"id": sid(e.ID), "store_id": sid(e.BranchID), "kind": e.Kind, "from": e.From, "to": e.To,
		"created_at": tfmt(storeLoc(b.Timezone), e.CreatedAt)}
	if e.Filter != "" {
		which["filter"] = e.Filter
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	cw := &countWriter{w: zw}
	if err := json.NewEncoder(cw).Encode(gin.H{"export": which, "data": data}); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return s.App.FinishOpenExport(ctx, e, buf.Bytes(), cw.n, rows)
}

// BuildExports makes the exports waiting, oldest first, and says how many
// it made. One that fails is tried again later, three times in all
// (app.FailOpenExport); why is in the log, not in what the key reads.
func (s *Server) BuildExports(ctx context.Context) (int, error) {
	made := 0
	for ctx.Err() == nil {
		e, err := s.App.ClaimOpenExport(ctx)
		if err != nil || e == nil {
			return made, err
		}
		if err := s.buildExport(ctx, e); err != nil {
			if ctx.Err() != nil {
				// this server is going down: not the export's doing
				return made, s.App.ReleaseOpenExport(context.WithoutCancel(ctx), e)
			}
			log.Printf("export %d (%s %s..%s of store %d), try %d: %v", e.ID, e.Kind, e.From, e.To, e.BranchID, e.Attempts, err)
			if err := s.App.FailOpenExport(context.WithoutCancel(ctx), e); err != nil {
				return made, err
			}
			continue
		}
		made++
	}
	return made, ctx.Err()
}
