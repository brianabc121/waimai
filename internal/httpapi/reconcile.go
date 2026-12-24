package httpapi

import (
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// The store's reconciliation page (docs/CHECKOUT_DISCOUNT_DESIGN.md §8).

var pReconcile = need(app.PermReconcile)

func (s *Server) reconcileRoutes(auth *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/reconcile", s.withBranch(pReconcile, s.reconcileSummary))
	auth.GET("/merchant/branches/:bid/reconcile/online", s.withBranch(pReconcile, s.reconcileOnline))
	auth.GET("/merchant/branches/:bid/reconcile/discounts", s.withBranch(pReconcile, s.reconcileDiscounts))
	auth.PUT("/merchant/branches/:bid/reconcile/checks", s.withBranch(pReconcile, s.reconcileChecks))
	auth.PUT("/merchant/branches/:bid/reconcile/cash-count", s.withBranch(pReconcile, s.cashCount))
	// delivery platforms (docs/ORDER_TYPES_DESIGN.md §9.5)
	auth.GET("/merchant/branches/:bid/reconcile/platform-orders", s.withBranch(pReconcile, s.reconcilePlatformOrders))
	auth.PUT("/merchant/branches/:bid/reconcile/platform-payouts", s.withBranch(pReconcile, s.savePlatformPayout))
	auth.DELETE("/merchant/branches/:bid/reconcile/platform-payouts/:pid", s.withBranch(pReconcile, s.deletePlatformPayout))
}

func (s *Server) reconcilePlatformOrders(c *gin.Context, bid int64) {
	pid, _ := strconv.ParseInt(c.Query("platform"), 10, 64)
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	l, err := s.App.PlatformReconOrders(c, bid, brands, c.Query("from"), c.Query("to"), pid)
	reply(c, gin.H{"orders": l}, err)
}

func (s *Server) savePlatformPayout(c *gin.Context, bid int64) {
	var in app.PlatformPayoutInput
	if !bind(c, &in) || !s.mayUseBrand(c, bid, in.BrandID) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SavePlatformPayout(c, bid, in, staffActor(c)))
}

func (s *Server) deletePlatformPayout(c *gin.Context, bid int64) {
	if id, ok := idParam(c, "pid"); ok {
		reply(c, gin.H{"ok": true}, s.App.DeletePlatformPayout(c, bid, id, staffActor(c), myBrands(c, bid)))
	}
}

func (s *Server) reconcileSummary(c *gin.Context, bid int64) {
	from, to := c.Query("from"), c.Query("to")
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	r, err := s.App.Reconciliation(c, bid, brands, from, to)
	if err != nil || !wantsXLSX(c) {
		reply(c, r, err)
		return
	}
	online, err := s.App.OnlinePayments(c, bid, brands, from, to, 0, "")
	if err != nil {
		fail(c, err)
		return
	}
	disc, err := s.App.Discounts(c, bid, brands, from, to)
	if err != nil {
		fail(c, err)
		return
	}
	w := words(c)
	loc := zone(r.Timezone)
	m := func(v int64) float64 { return float64(v) / 100 }
	typ := map[string]string{"cash": w("现金", "Cash"), "card": w("刷卡", "Card"), "online": w("在线支付", "Online"),
		"platform": w("外卖平台", "Delivery platform"), "store_credit": w("店铺余额", "Store balance"), "stored_value": w("储值", "Stored value"),
		"pack": w("次卡", "Session cards")}
	svc := map[string]string{"dine_in": w("堂食", "Dine-in"), "delivery": w("外卖", "Delivery"), "pickup": w("自取", "Pickup")}
	check := map[string]string{"": w("未核对", "Not checked"), "ok": w("已到账", "Arrived"), "problem": w("有问题", "Problem")}
	sum := [][]any{{w("付款方式", "Method"), w("笔数", "Orders"), w("金额", "Amount"), w("堂食", "Dine-in"), w("外卖和自取", "Delivery and pickup"),
		w("已到账", "Arrived"), w("有问题", "Problem"), w("未核对", "Not checked")}}
	for _, row := range r.Rows {
		name := typ[row.PayType]
		if row.PayType == "online" || row.PayType == "platform" {
			name += " · " + row.Name
		}
		var ok, bad, un any
		if row.PayType == "online" {
			ok, bad, un = row.OK, row.Problem, row.Unchecked
		}
		sum = append(sum, []any{name, row.Count, m(row.Amount), m(row.Dine), m(row.Takeaway), ok, bad, un})
	}
	sum = append(sum, []any{w("合计", "Total"), r.Count, m(r.Total)}, []any{},
		[]any{w("期间", "Period"), r.From + " ~ " + r.To}, []any{w("货币", "Currency"), r.Currency},
		[]any{w("店里收的现金", "Cash taken at the store"), m(r.Cash.Counter)},
		[]any{w("骑手收的现金", "Cash riders collected"), m(r.Cash.RiderCollected)},
		[]any{w("骑手未交回", "Not yet handed in"), m(r.Cash.RiderPending)},
		[]any{w("骑手已交回（按交回那天）", "Handed in by riders (on the day handed in)"), m(r.Cash.RiderReturned)},
		[]any{w("其中是之前收的", "Of which collected before this period"), m(r.Cash.RiderEarlier)},
		[]any{w("骑手交回的找零存入（顾客的余额，不算营业额）", "Change stored for customers, handed in by riders (their balances, not takings)"),
			m(r.Cash.ChangeIn)},
		[]any{w("找零存入未交回", "Change stored, not yet handed in"), m(r.Cash.ChangePending)},
		[]any{w("找零存进余额（按送达那天）", "Change put into balances (on the day delivered)"), r.Stored.ChangeCount, m(r.Stored.ChangeIn)},
		[]any{w("次卡收的现金（减退卡付的现金）", "Cash for session cards (less cards given back in cash)"), m(r.Cash.Packs())},
		[]any{w("代收小费（现金）", "Cash tips held for staff"), m(r.Cash.Tips)},
		[]any{w("钱箱应有现金", "Cash the drawer should hold"), m(r.Cash.Expected)},
		[]any{w("活动让利", "Promotions"), m(r.Discounts.Promotion)}, []any{w("商家券", "Store coupons"), m(r.Discounts.Coupon)},
		[]any{w("结账打折", "Percentage off at checkout"), m(r.Discounts.Staff)},
		[]any{w("抹零和改实收", "Round-offs and typed amounts"), m(r.Discounts.RoundOff)},
		[]any{w("平台活动（商家出资）", "Platform offers (store-funded)"), m(r.Discounts.PlatformMerchant)},
		[]any{w("让利合计", "Discounts in all"), m(r.Discounts.Total)},
		[]any{w("平台补贴（平台出资，不算让利）", "Platform-funded discounts (not the store's)"), m(r.Discounts.PlatformSubsidy)})
	if p := r.Packs; p.Sold > 0 || p.Orders > 0 || p.Refunds > 0 {
		sum = append(sum, []any{}, []any{w("次卡（预收，不算收款）", "Session cards (paid in advance, not takings)")},
			[]any{w("卖出", "Sold"), p.Sold, m(p.SoldPaid)},
			[]any{w("结账用卡抵扣", "Used at checkout"), p.Orders, m(p.Paid)},
			[]any{w("其中本金", "Of which principal"), m(p.Principal)}, []any{w("其中次卡优惠", "Of which card discount"), m(p.Discount)},
			[]any{w("退卡", "Given back"), p.Refunds, m(p.PaidOut)}, []any{w("退卡扣回的优惠", "Discount kept back"), m(p.Kept)})
	}
	if t := r.Tips; t.Count > 0 || t.Refunded > 0 {
		sum = append(sum, []any{}, []any{w("代收小费（不算营业额，店里转给服务人员）", "Tips held for staff (not takings)"), t.Count, m(t.Total)},
			[]any{w("现金", "Cash"), m(t.Cash)}, []any{w("刷卡", "Card"), m(t.Card)}, []any{w("在线支付", "Online"), m(t.Online)},
			[]any{w("退回的小费", "Tips given back"), m(t.Refunded)})
		for _, x := range t.ByStaff {
			sum = append(sum, []any{"  " + x.Name, x.Count, m(x.Amount)})
		}
	}
	otype := map[string]string{"dine_in": w("堂食", "Dine-in"), "staff": w("代客", "By staff"), "platform": w("平台", "Platform"),
		"mall": w("商城", "Mall"), "web": w("网店", "Own link")}
	dsrc := map[string]string{"staff": w("店员", "staff"), "self": w("扫码", "scan")}
	sum = append(sum, []any{}, []any{w("营业额按类型", "Takings by order type"), w("笔数", "Orders"), w("金额", "Amount")})
	for _, x := range r.Types {
		name := otype[x.Type]
		if x.Source != "" {
			name += " · " + dsrc[x.Source]
		}
		if x.Name != "" {
			name += " · " + x.Name
		}
		sum = append(sum, []any{name, x.Count, m(x.Amount)})
	}
	if len(r.Brands) > 1 {
		sum = append(sum, []any{}, []any{w("营业额按品牌", "Takings by brand"), w("笔数", "Orders"), w("金额", "Amount"), w("退款", "Refunds"),
			w("平台应收", "Platforms owe"), w("佣金", "Commission")})
		for _, x := range r.Brands {
			sum = append(sum, []any{x.Name, x.Count, m(x.Amount), m(x.Refunds), m(x.Platform), m(x.Commission)})
		}
	}
	if k := r.CashCount; k != nil {
		sum = append(sum, []any{w("现金盘点", "Cash count"), m(k.Counted), w("应有", "Expected"), m(k.Expected), w("差额", "Difference"), m(k.Diff()), k.Note, k.CountedBy})
	}
	on := [][]any{{w("付款时间", "Paid at"), w("订单编号", "Order ID"), w("店内单号", "Store order no."), w("类型", "Type"), w("桌号", "Table"), w("方式", "Method"), w("金额", "Amount"),
		w("骑手或下单店员", "Rider or staff"), w("核对", "Check"), w("备注", "Note"), w("核对人", "Checked by")}}
	for _, p := range online {
		on = append(on, []any{stamp(&p.PaidAt, loc), p.OrderNo, p.PublicNo, svc[p.ServiceType], p.TableName, p.Method, m(p.Amount), p.Staff, check[p.Status], p.Note, p.CheckedBy})
	}
	mode := map[string]string{"": "", "round": w("抹零", "Round-off"), "set_total": w("改实收", "Amount set")}
	dl := [][]any{{w("时间", "Time"), w("订单编号", "Order ID"), w("店内单号", "Store order no."), w("类型", "Type"), w("打折", "Percentage"), w("打折金额", "Percentage off"),
		w("抹零/改实收", "Round-off / set"), w("金额", "Amount"), w("实付", "Paid"), w("原因", "Reason"), w("谁设的", "By"), w("谁授权", "Approved by")}}
	for _, e := range disc.Entries {
		var pct any
		if e.PercentBP > 0 {
			pct = strconv.FormatFloat(float64(10000-e.PercentBP)/100, 'f', -1, 64) + "%"
		}
		dl = append(dl, []any{stamp(&e.At, loc), e.OrderNo, e.PublicNo, svc[e.ServiceType], pct, m(e.Staff), mode[e.Mode], m(e.RoundOff), m(e.Total), e.Reason, e.By, e.ApprovedBy})
	}
	dl = append(dl, []any{}, []any{w("员工", "Staff"), w("笔数", "Orders"), w("让利", "Amount")})
	for _, x := range disc.ByStaff {
		dl = append(dl, []any{x.Name, x.Count, m(x.Amount)})
	}
	dl = append(dl, []any{}, []any{w("活动", "Promotion"), w("范围", "For"), w("笔数", "Orders"), w("让利", "Amount")})
	for _, x := range disc.ByPromo {
		name := w(x.Name, x.NameEn)
		if name == "" {
			name = x.Name
		}
		sc := w("外卖", "Delivery")
		switch x.Scope {
		case "dine_in":
			sc = w("堂食", "Dine-in")
		case "service":
			sc = w("服务", "Service")
		}
		dl = append(dl, []any{name, sc, x.Count, m(x.Amount)})
	}
	porders, err := s.App.PlatformReconOrders(c, bid, brands, from, to, 0)
	if err != nil {
		fail(c, err)
		return
	}
	head := []any{w("平台", "Platform"), w("单数", "Orders"), w("平台价营业额", "Dishes at platform prices"), w("商家出资", "Store-funded"),
		w("平台出资", "Platform-funded"), w("顾客实付", "Customers paid"), w("商家应收", "Store receives"), w("佣金", "Commission"),
		w("其他扣费", "Other charges"), w("平台扣款", "Taken back"), w("平台补款", "Added by the platform"), w("预计到账", "Expected payout"),
		w("实际到账", "Actual payout"), w("差额", "Difference")}
	pl := [][]any{head}
	// a brand's shop on a platform: "一品湘 Grab" once the store has several brands
	type shop struct{ brand, platform int64 }
	pname := map[shop]string{}
	several := len(r.Brands) > 1
	for _, p := range r.Platforms {
		name := p.Name
		if several {
			name = p.BrandName + " " + p.Name
		}
		pname[shop{p.BrandID, p.PlatformID}] = name
		var actual, diff any
		if p.Actual != nil {
			actual, diff = m(*p.Actual), m(*p.Diff)
		}
		pl = append(pl, []any{name, p.Count, m(p.Subtotal), m(p.Merchant), m(p.Subsidy), m(p.Paid), m(p.Receivable), m(p.Commission),
			m(p.OtherFees), m(p.Deducted), m(p.Credited), m(p.Payout), actual, diff})
	}
	pl = append(pl, []any{}, []any{w("付款时间", "Paid at"), w("订单编号", "Order ID"), w("店内单号", "Store order no."), w("平台", "Platform"), w("平台价营业额", "Dishes at platform prices"),
		w("商家出资", "Store-funded"), w("平台出资", "Platform-funded"), w("顾客实付", "Customers paid"), w("商家应收", "Store receives"),
		w("佣金", "Commission"), w("其他扣费", "Other charges"), w("平台扣款", "Taken back"), w("平台补款", "Added by the platform"),
		w("预计到账", "Expected payout")})
	for _, o := range porders {
		pl = append(pl, []any{stamp(&o.PaidAt, loc), o.OrderNo, o.PublicNo, pname[shop{o.BrandID, o.PlatformID}], m(o.Subtotal), m(o.Merchant), m(o.Subsidy), m(o.Paid),
			m(o.Receivable), m(o.Commission), m(o.OtherFees), m(o.Deducted), m(o.Credited), m(o.Payout)})
	}
	sendXLSX(c, fmt.Sprintf("reconcile_%s_%s", from, to), xlsx.Sheet{Name: w("收款汇总", "Takings"), Rows: sum},
		xlsx.Sheet{Name: w("在线支付核对", "Online payments"), Rows: on}, xlsx.Sheet{Name: w("让利记录", "Discounts"), Rows: dl},
		xlsx.Sheet{Name: w("平台订单", "Platform orders"), Rows: pl})
}

func (s *Server) reconcileOnline(c *gin.Context, bid int64) {
	ch, _ := strconv.ParseInt(c.Query("channel"), 10, 64)
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	l, err := s.App.OnlinePayments(c, bid, brands, c.Query("from"), c.Query("to"), ch, c.Query("status"))
	reply(c, gin.H{"payments": l}, err)
}

func (s *Server) reconcileDiscounts(c *gin.Context, bid int64) {
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	l, err := s.App.Discounts(c, bid, brands, c.Query("from"), c.Query("to"))
	reply(c, l, err)
}

func (s *Server) reconcileChecks(c *gin.Context, bid int64) {
	var in struct {
		OrderIDs []int64 `json:"order_ids"`
		Status   string  `json:"status"`
		Note     string  `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SetPaymentChecks(c, bid, in.OrderIDs, in.Status, in.Note, staffActor(c), myBrands(c, bid)))
}

func (s *Server) cashCount(c *gin.Context, bid int64) {
	var in struct {
		Day     string `json:"day"`
		Counted int64  `json:"counted"`
		Note    string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	if !currentUser(c).AllBrands(bid) {
		fail(c, errNotBrands) // the drawer is every brand's
		return
	}
	k, err := s.App.SaveCashCount(c, bid, in.Day, in.Counted, in.Note, staffActor(c))
	reply(c, gin.H{"cash_count": k}, err)
}
