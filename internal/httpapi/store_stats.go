package httpapi

import (
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// 店铺统计 (docs/FAIL_WASTE_STATS_DESIGN.md §4): read only, for who may see
// the store's statistics (report.view); costs for who may see them as well,
// takings for who reconciles (in app). Each block downloads as Excel with
// ?format=xlsx (headers in Chinese for ?lang=zh / zh-Hant, English
// otherwise). The period: ?period=today|yesterday|week|month|last_month, or
// custom with from and to.

var pReportView = need(app.PermReportView)

func (s *Server) statsRoutes(auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid"
	auth.GET(b+"/stats/overview", s.withBranch(pReportView, s.statsOverview))
	auth.GET(b+"/stats/waste", s.withBranch(pReportView, s.statsWaste))
	auth.GET(b+"/stats/waste/docs", s.withBranch(pReportView, func(c *gin.Context, bid int64) {
		reason, _ := strconv.ParseInt(c.Query("reason"), 10, 64)
		v, err := s.App.StoreWasteDocs(c, currentUser(c), bid, reason, c.Query("period"), c.Query("from"), c.Query("to"))
		reply(c, v, err)
	}))
	auth.GET(b+"/stats/failed", s.withBranch(pReportView, s.statsFailed))
}

// statsReasonName is a waste reason as the Excel calls it: the merchant's
// own name, else the built-in one's.
func statsReasonName(w func(zh, en string) string, r app.WasteReason) string {
	if r.Name != "" {
		return r.Name
	}
	switch r.Code {
	case "expired":
		return w("过期", "Expired")
	case "spoiled":
		return w("变质", "Gone off")
	case "botched":
		return w("做坏了", "Made wrong")
	case "spilled":
		return w("掉了洒了", "Dropped or spilled")
	case "staff_meal":
		return w("员工餐", "Staff meal")
	case "tasting":
		return w("试吃送人", "Tasting or given away")
	case "use":
		return w("领用", "Used up (supplies)")
	case "other":
		return w("其他", "Other")
	case "failed_delivery":
		return w("送失败带回", "Failed delivery, brought back")
	case "swap_remake":
		// as the stock pages call it (kc.ws.r.swap_remake); the Excel
		// showed the code (review 21f1e0c B37-14)
		return w("换骑手重做", "Made again after a rider broke down")
	case "void":
		return w("退货损耗", "Returned after made")
	case "transit":
		return w("途中损耗", "Lost on the way")
	}
	return r.Code
}

func (s *Server) statsWaste(c *gin.Context, bid int64) {
	v, err := s.App.StoreWasteStats(c, currentUser(c), bid, c.Query("period"), c.Query("from"), c.Query("to"))
	if err != nil || !wantsXLSX(c) {
		reply(c, v, err)
		return
	}
	w := words(c)
	p := v.Period
	sum := [][]any{
		{w("门店日期", "Store days"), p.From + " – " + p.To},
		{w("上一段", "Set against"), p.PrevFrom + " – " + p.PrevTo},
		{w("损耗合计", "Lost in all"), amountOrNil(v.Total)},
		{w("上一段损耗", "Lost before"), amountOrNil(v.PrevTotal)},
		{w("进货", "Bought in"), amountOrNil(v.Purchases)},
		{w("送失败带回 · 报损单", "Failed deliveries · wastes"), v.Fail.N},
		{w("送失败带回 · 报损份数", "Failed deliveries · portions wasted"), v.Fail.Wasted},
		{w("送失败带回 · 放回份数", "Failed deliveries · portions put back"), v.Fail.Back},
		{w("送失败带回 · 金额", "Failed deliveries · amount"), amountOrNil(v.Fail.Amount)},
		{w("退货损耗 · 份数", "Voided after made · portions"), v.Voids.N},
		{w("退货损耗 · 金额", "Voided after made · amount"), amountOrNil(v.Voids.Amount)},
		{w("不算损耗的（员工餐等）", "Not counted (staff meals …)"), amountOrNil(v.Other)},
	}
	if g := v.Goods; g != nil {
		sum = append(sum,
			[]any{w("送失败关闭 · 单数", "Failed deliveries closed · orders"), g.FailOrders},
			[]any{w("送失败关闭 · 商品份数", "Failed deliveries closed · portions"), g.FailPortions},
			[]any{w("送失败关闭 · 售价", "Failed deliveries closed · at price"), amountOrNil(g.FailValue)},
			[]any{w("退货损耗 · 商品份数", "Voided after made · portions"), g.VoidPortions},
			[]any{w("退货损耗 · 售价", "Voided after made · at price"), amountOrNil(g.VoidValue)})
	}
	unit := w("金额", "Amount")
	if !v.Costs {
		unit = w("张数 / 份数", "Wastes / portions")
	}
	days := [][]any{{w("日期", "Day"), w("报损单", "Wastes") + " · " + unit, w("送失败带回", "Failed deliveries") + " · " + unit,
		w("退货损耗", "Voided after made") + " · " + unit, w("途中损耗", "Lost on the way") + " · " + unit}}
	day := func(x int64) any {
		if v.Costs {
			return money(x)
		}
		return x
	}
	for _, d := range v.Days {
		days = append(days, []any{d.Day, day(d.Docs), day(d.Fail), day(d.Void), day(d.Transit)})
	}
	reasons := [][]any{{w("原因", "Reason"), w("算不算损耗", "Counted"), w("几张", "Wastes"), w("金额", "Amount")}}
	for _, list := range [][]app.WasteReportRow{v.Reasons, v.Others} {
		for _, r := range list {
			counted := w("算", "Yes")
			if !r.Reason.Wasted {
				counted = w("不算", "No")
			}
			reasons = append(reasons, []any{statsReasonName(w, r.Reason), counted, r.N, amountOrNil(r.Amount)})
		}
	}
	items := [][]any{{w("库存品", "Stock item"), w("单位", "Unit"), w("数量", "Qty"), w("金额", "Amount")}}
	for _, r := range v.Items {
		items = append(items, []any{r.Name, r.Unit, qtyOf(r.Qty), amountOrNil(r.Amount)})
	}
	people := [][]any{{w("谁报的", "By"), w("几张", "Wastes"), w("金额", "Amount")}}
	for _, r := range v.People {
		people = append(people, []any{r.Name, r.N, amountOrNil(r.Amount)})
	}
	sendXLSX(c, fmt.Sprintf("stats-waste-%s-%s", p.From, p.To), xlsx.Sheet{Name: w("合计", "Summary"), Rows: sum},
		xlsx.Sheet{Name: w("每天", "By day"), Rows: days}, xlsx.Sheet{Name: w("按原因", "By reason"), Rows: reasons},
		xlsx.Sheet{Name: w("按库存品", "By stock item"), Rows: items}, xlsx.Sheet{Name: w("按人", "By person"), Rows: people})
}

func (s *Server) statsFailed(c *gin.Context, bid int64) {
	v, err := s.App.StoreFailedStats(c, currentUser(c), bid, c.Query("period"), c.Query("from"), c.Query("to"))
	if err != nil || !wantsXLSX(c) {
		reply(c, v, err)
		return
	}
	w := words(c)
	p := v.Period
	reason := map[string]string{"unreachable": w("联系不上顾客", "Couldn't reach the customer"), "refused": w("顾客拒收", "Refused"),
		"address": w("地址找不到", "Couldn't find the address"), "vehicle": w("车坏了 / 出事故", "Vehicle trouble / accident"),
		"other": w("其他", "Other")}
	reasonOf := func(code, words string) string {
		if s := reason[code]; s != "" {
			if words != "" {
				return s + " · " + words
			}
			return s
		}
		if words != "" {
			return words
		}
		return code
	}
	result := map[string]string{"delivered": w("最后送到", "Delivered in the end"), "closed": w("关闭", "Closed"),
		"again": w("重新配送中", "Out again"), "open": w("还没处理", "Waiting")}
	fault := map[string]string{"customer": w("顾客原因", "Customer's side"), "store": w("店里原因", "Store's side")}
	sum := [][]any{
		{w("门店日期", "Store days"), p.From + " – " + p.To},
		{w("上一段", "Set against"), p.PrevFrom + " – " + p.PrevTo},
		{w("送失败次数", "Failed deliveries"), v.Fails},
		{w("上一段次数", "Failed before"), v.PrevFails},
		{w("送失败单数", "Orders failed"), v.Orders},
		{w("出门的外卖单", "Delivery orders out"), v.Out},
		{w("最后送到", "Delivered in the end"), v.Delivered},
		{w("关闭", "Closed"), v.Closed},
		{w("关闭 · 顾客原因", "Closed · customer's side"), v.ClosedCustomer},
		{w("关闭 · 店里原因", "Closed · store's side"), v.ClosedStore},
		{w("重新配送中", "Out again"), v.Again},
		{w("还没处理", "Waiting"), v.Open},
		{w("扣下（算营业额）", "Kept (takings)"), amountOrNil(v.Kept)},
		{w("退给顾客", "Given back"), amountOrNil(v.GaveBack)},
		{w("带回报损", "Wasted"), amountOrNil(v.Wasted)},
	}
	byReason := [][]any{{w("原因", "Reason"), w("次数", "Times")}}
	for _, r := range v.Reasons {
		byReason = append(byReason, []any{reasonOf(r.Code, ""), r.N})
	}
	who := [][]any{{w("骑手 / 跑腿", "Rider / courier"), w("送失败次数", "Failed"), w("这段送的单", "Orders taken out")}}
	for _, r := range v.Who {
		who = append(who, []any{r.Name, r.Fails, r.Out})
	}
	rows := [][]any{{w("时间", "Time"), w("订单号", "Order"), w("谁送的", "By"), w("原因", "Reason"), w("结果", "Result"),
		w("谁的原因", "Whose side"), w("扣下", "Kept"), w("报损单", "Waste"), w("带回报损", "Wasted")}}
	loc := zone(p.Timezone)
	for _, r := range v.Rows {
		rows = append(rows, []any{r.At.In(loc).Format("2006-01-02 15:04"), r.No, r.Who, reasonOf(r.Code, r.Words), result[r.Result],
			fault[r.Fault], amountOrNil(r.Kept), r.WasteNo, amountOrNil(r.Waste)})
	}
	sendXLSX(c, fmt.Sprintf("stats-failed-%s-%s", p.From, p.To), xlsx.Sheet{Name: w("合计", "Summary"), Rows: sum},
		xlsx.Sheet{Name: w("按原因", "By reason"), Rows: byReason}, xlsx.Sheet{Name: w("按骑手和跑腿", "By rider"), Rows: who},
		xlsx.Sheet{Name: w("每一次", "Each one"), Rows: rows})
}

func (s *Server) statsOverview(c *gin.Context, bid int64) {
	v, err := s.App.StoreOverview(c, currentUser(c), bid, c.Query("period"), c.Query("from"), c.Query("to"))
	if err != nil || !wantsXLSX(c) {
		reply(c, v, err)
		return
	}
	w := words(c)
	p := v.Period
	serve := map[string]string{"delivery": w("外卖", "Delivery"), "dine_in": w("堂食", "Dine-in"), "pickup": w("自取", "Pickup"),
		"service": w("服务订单", "Service orders"), "parcel": w("集运", "Parcels")}
	channel := map[string]string{"dine_in": w("堂食", "Dine-in"), "delivery": w("外卖（自己配送）", "Delivery (own riders)"),
		"pickup": w("自取", "Pickup"), "platform": w("外卖平台", "Delivery platforms"), "staff": w("代客下单", "Taken by staff"),
		"service": w("服务订单", "Service orders"), "parcel": w("集运", "Parcels")}
	sum := [][]any{
		{w("门店日期", "Store days"), p.From + " – " + p.To},
		{w("上一段", "Set against"), p.PrevFrom + " – " + p.PrevTo},
		{w("营业额（和对账同一个数，按付款那天）", "Takings (as the takings page, by the day paid)"), amountOrNil(v.Total)},
		{w("上一段营业额", "Takings before"), amountOrNil(v.PrevTotal)},
		{w("订单", "Orders"), v.Count},
		{w("上一段订单", "Orders before"), v.PrevCount},
		{w("客单价", "Per order"), amountOrNil(v.Average)},
		{w("退货退款", "Refunds for goods"), amountOrNil(v.Refunds)},
		{w("营业额减退款", "Takings less refunds"), amountOrNil(v.Net)},
		{w("损耗合计（原料成本）", "Lost (stock cost)"), amountOrNil(v.Lost)},
		{w("送失败单数", "Orders failed to deliver"), v.FailOrders},
	}
	for _, x := range v.Serves {
		sum = append(sum, []any{w("订单 · ", "Orders · ") + serve[x.Key], x.Count})
	}
	days := [][]any{{w("日期", "Day"), w("单数", "Orders"), w("营业额", "Takings")}}
	for _, d := range v.Days {
		days = append(days, []any{d.Key, d.Count, amountOrNil(d.Amount)})
	}
	chans := [][]any{{w("渠道", "Channel"), w("单数", "Orders"), w("营业额", "Takings")}}
	for _, x := range v.Channels {
		chans = append(chans, []any{channel[x.Key], x.Count, amountOrNil(x.Amount)})
	}
	items := [][]any{{w("编号", "Code"), w("商品", "Good"), w("份数", "Portions"), w("销售额（不含税）", "Sales (before tax)")}}
	for _, x := range v.Items {
		items = append(items, []any{x.Code, x.Name, x.Qty, amountOrNil(x.Amount)})
	}
	sendXLSX(c, fmt.Sprintf("stats-overview-%s-%s", p.From, p.To), xlsx.Sheet{Name: w("合计", "Summary"), Rows: sum},
		xlsx.Sheet{Name: w("每天", "By day"), Rows: days}, xlsx.Sheet{Name: w("按渠道", "By channel"), Rows: chans},
		xlsx.Sheet{Name: w("商品", "Goods"), Rows: items})
}
