package httpapi

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// The shift report under Finance (docs/SHIFT_DESIGN.md §6): one shift day
// with its shifts side by side, and a period's sales by shift. Who may read
// the reconciliation page may read it.

func (s *Server) shiftReportRoutes(auth *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/shift-report/day", s.withBranch(pReconcile, s.shiftReportDay))
	auth.GET("/merchant/branches/:bid/shift-report/range", s.withBranch(pReconcile, s.shiftReportRange))
	// counting the drawer at the end of a shift (§5.5)
	auth.GET("/merchant/branches/:bid/shift-count", s.withBranch(pShiftCount, s.shiftCountSheet))
	auth.PUT("/merchant/branches/:bid/shift-count", s.withBranch(pShiftCount, s.saveShiftCount))
}

// Who reconciles counts too; the owner may let other roles count.
var pShiftCount = need(app.PermCashCount, app.PermReconcile)

func (s *Server) shiftCountSheet(c *gin.Context, bid int64) {
	if !currentUser(c).AllBrands(bid) {
		fail(c, errNotBrands) // the drawer is every brand's
		return
	}
	r, err := s.App.ShiftCountSheet(c, bid, c.Query("day"))
	if err != nil {
		fail(c, err)
		return
	}
	reply(c, gin.H{"sheet": r, "may_correct": permError(c, bid, pReconcile) == nil}, nil)
}

func (s *Server) saveShiftCount(c *gin.Context, bid int64) {
	var in struct {
		Day     string `json:"day"`
		ShiftID int64  `json:"shift_id"`
		Counted int64  `json:"counted"`
		Note    string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	if !currentUser(c).AllBrands(bid) {
		fail(c, errNotBrands)
		return
	}
	// a count already made is put right only by who reconciles (§8)
	k, err := s.App.SaveShiftCount(c, bid, in.Day, in.ShiftID, in.Counted, in.Note, permError(c, bid, pReconcile) == nil, staffActor(c))
	reply(c, gin.H{"count": k}, err)
}

func (s *Server) shiftReportDay(c *gin.Context, bid int64) {
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	r, err := s.App.ShiftDay(c, bid, brands, c.Query("day"))
	if err != nil || !wantsXLSX(c) {
		reply(c, r, err)
		return
	}
	w := words(c)
	if !r.Enabled || r.Total.Takings == nil {
		// a day without shifts has nothing to put in columns: said so, not a
		// crash (review 58fcf7d M14)
		sendXLSX(c, "shifts_"+r.Day, xlsx.Sheet{Name: w("班次报表", "Shift report"), Rows: [][]any{
			{w("班次日 ", "Shift day ") + r.Day}, {w("这天没有开班次", "There were no shifts on this day")}}})
		return
	}
	m := func(v int64) float64 { return float64(v) / 100 }
	cols := append(append([]app.ShiftColumn{}, r.Shifts...), r.Total)
	name := func(x app.ShiftColumn) string {
		switch x.ID {
		case 0:
			return w("全天", "Whole day")
		case -1:
			return w("班次外", "Outside the shifts")
		}
		return x.Name
	}
	line := func(label string, f func(x app.ShiftColumn) any) []any {
		row := []any{label}
		for _, x := range cols {
			row = append(row, f(x))
		}
		return row
	}
	rows := [][]any{line(w("班次日 ", "Shift day ")+r.Day, func(x app.ShiftColumn) any { return name(x) }),
		line(w("时间", "Time"), func(x app.ShiftColumn) any {
			if x.ID == -1 {
				return ""
			}
			return x.Start + "–" + x.End
		}),
		{},
		{w("销售（按下单时间）", "Sales (by when the order was placed)")},
		line(w("订单数", "Orders"), func(x app.ShiftColumn) any { return x.Sales.Orders }),
		line(w("取消和拒单", "Cancelled and rejected"), func(x app.ShiftColumn) any { return x.Sales.Cancelled }),
		line(w("商品原价", "Goods at full price"), func(x app.ShiftColumn) any { return m(x.Sales.Subtotal) }),
		line(w("优惠合计", "Discounts"), func(x app.ShiftColumn) any { return m(x.Sales.Discount) }),
		line(w("销售额", "Sales"), func(x app.ShiftColumn) any { return m(x.Sales.Total) }),
	}
	otype := map[string]string{"dine_in": w("堂食", "Dine-in"), "staff": w("代客下单", "By staff"), "platform": w("外卖平台", "Delivery platform"),
		"mall": w("商城", "Mall"), "web": w("网店", "Own link")}
	// a service order's type is svc_ and where it came from, as the page
	// writes it; one not known keeps its own name (review 5b80f72 B32-2)
	typeName := func(t string) string {
		if src, ok := strings.CutPrefix(t, "svc_"); ok {
			name := map[string]string{"mall": w("商城预约", "Booked on the marketplace"), "web": w("店铺页预约", "Booked on your page"),
				"staff": w("店员代约", "Booked by staff"), "walk_in": w("直接来", "Walk-in")}[src]
			if name == "" {
				name = src
			}
			return w("服务订单", "Service orders") + " · " + name
		}
		if name := otype[t]; name != "" {
			return name
		}
		return t
	}
	for _, t := range r.Total.Sales.Types {
		rows = append(rows, line("  "+typeName(t.Type), func(x app.ShiftColumn) any {
			for _, y := range x.Sales.Types {
				if y.Type == t.Type {
					return m(y.Total)
				}
			}
			return m(0)
		}))
	}
	rows = append(rows, []any{}, []any{w("收款（按收到钱的时间）", "Takings (by when the money came in)")})
	typ := map[string]string{"cash": w("现金", "Cash"), "card": w("刷卡", "Card"), "online": w("在线支付", "Online"),
		"platform": w("外卖平台", "Delivery platform"), "store_credit": w("店铺余额", "Store balance"), "stored_value": w("储值", "Stored value"),
		"pack": w("次卡", "Session cards")}
	for _, t := range r.Total.Takings.Rows {
		label := typ[t.PayType]
		if t.Name != "" {
			label += " · " + t.Name
		}
		rows = append(rows, line("  "+label, func(x app.ShiftColumn) any {
			for _, y := range x.Takings.Rows {
				if y.PayType == t.PayType && y.ChannelID == t.ChannelID && y.PlatformID == t.PlatformID {
					return m(y.Amount)
				}
			}
			return m(0)
		}))
	}
	rows = append(rows,
		line(w("收款笔数", "Orders paid"), func(x app.ShiftColumn) any { return x.Takings.Count }),
		line(w("收款合计", "Takings in all"), func(x app.ShiftColumn) any { return m(x.Takings.Total) }),
		line(w("退款", "Refunds"), func(x app.ShiftColumn) any { return m(x.Takings.Refunds.Total) }),
		line(w("净收款", "Net takings"), func(x app.ShiftColumn) any { return m(x.Takings.Net) }),
		line(w("储值充值（不算收款）", "Stored value sold (not takings)"), func(x app.ShiftColumn) any { return m(x.Takings.Stored.Paid) }),
		line(w("找零存进余额（不算收款）", "Change put into balances (not takings)"), func(x app.ShiftColumn) any { return m(x.Takings.Stored.ChangeIn) }),
		line(w("卖次卡（不算收款）", "Session cards sold (not takings)"), func(x app.ShiftColumn) any { return m(x.Takings.Packs.SoldPaid) }),
		line(w("代收小费（不算收款）", "Tips held for staff (not takings)"), func(x app.ShiftColumn) any { return m(x.Takings.Tips.Total) }))
	if r.Whole {
		rows = append(rows, []any{}, []any{w("钱箱", "Cash drawer")},
			line(w("店里收的现金", "Cash taken at the store"), func(x app.ShiftColumn) any { return m(x.Takings.Cash.Counter) }),
			line(w("骑手已交回", "Handed in by riders"), func(x app.ShiftColumn) any { return m(x.Takings.Cash.RiderReturned) }),
			line(w("骑手交回的找零存入", "Change stored for customers, handed in"), func(x app.ShiftColumn) any { return m(x.Takings.Cash.ChangeIn) }),
			line(w("现金退款", "Cash refunds"), func(x app.ShiftColumn) any { return m(x.Takings.Cash.Refunded) }),
			line(w("储值收的现金", "Cash for stored value"), func(x app.ShiftColumn) any { return m(x.Takings.Cash.Stored()) }),
			line(w("次卡收的现金", "Cash for session cards"), func(x app.ShiftColumn) any { return m(x.Takings.Cash.Packs()) }),
			line(w("代收小费（现金）", "Cash tips held for staff"), func(x app.ShiftColumn) any { return m(x.Takings.Cash.Tips) }),
			line(w("钱箱应有现金", "Cash the drawer should hold"), func(x app.ShiftColumn) any { return m(x.Takings.Cash.Expected) }))
	}
	rows = append(rows, []any{}, []any{w("货币", "Currency"), r.Currency}, []any{w("时区", "Time zone"), r.Timezone})
	sendXLSX(c, "shifts_"+r.Day, xlsx.Sheet{Name: w("班次报表", "Shift report"), Rows: rows})
}

func (s *Server) shiftReportRange(c *gin.Context, bid int64) {
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	r, err := s.App.ShiftRange(c, bid, brands, c.Query("from"), c.Query("to"))
	if err != nil || !wantsXLSX(c) {
		reply(c, r, err)
		return
	}
	w := words(c)
	m := func(v int64) float64 { return float64(v) / 100 }
	name := func(x app.ShiftRangeShift) string {
		if x.Outside {
			return w("班次外", "Outside the shifts")
		}
		return x.Name
	}
	sum := [][]any{{w("班次", "Shift"), w("订单数", "Orders"), w("销售额", "Sales"), w("占比", "Share"), w("平均每天", "A day")}}
	for _, x := range r.Shifts {
		var share, avg any
		if r.Total > 0 {
			share = fmt.Sprintf("%.1f%%", float64(x.Total)*100/float64(r.Total))
		}
		if r.DaysOn > 0 {
			avg = m(x.Total / int64(r.DaysOn))
		}
		sum = append(sum, []any{name(x), x.Orders, m(x.Total), share, avg})
	}
	sum = append(sum, []any{w("合计", "Total"), r.Orders, m(r.Total)}, []any{},
		[]any{w("期间", "Period"), r.From + " ~ " + r.To}, []any{w("有班次的天数", "Days with shifts"), r.DaysOn},
		[]any{w("货币", "Currency"), r.Currency})
	head := []any{w("班次日", "Shift day")}
	for _, x := range r.Shifts {
		head = append(head, name(x))
	}
	days := [][]any{append(head, w("合计", "Total"), w("订单数", "Orders"))}
	for _, d := range r.Days {
		row := []any{d.Day}
		if !d.Enabled {
			days = append(days, append(row, w("这天没有开启班次", "No shifts that day")))
			continue
		}
		for _, x := range r.Shifts {
			var v int64
			for _, y := range d.Shifts {
				if y.Outside == x.Outside && y.Name == x.Name {
					v = y.Total
				}
			}
			row = append(row, m(v))
		}
		days = append(days, append(row, m(d.Total), d.Orders))
	}
	sendXLSX(c, fmt.Sprintf("shifts_%s_%s", r.From, r.To), xlsx.Sheet{Name: w("按班次", "By shift"), Rows: sum},
		xlsx.Sheet{Name: w("每天", "Days"), Rows: days})
}
