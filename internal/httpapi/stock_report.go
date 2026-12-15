package httpapi

import (
	"fmt"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/xlsx"
)

// The 库存 → 报表 tab (docs/INVENTORY_DESIGN.md §14.2): read only, for who
// manages the stock; amounts only for who may see costs (in app). Each one
// downloads as Excel with ?format=xlsx (headers in Chinese for ?lang=zh /
// zh-Hant, English otherwise).

func (s *Server) stockReportRoutes(auth *gin.RouterGroup, b string) {
	auth.GET(b+"/stock/report/flow", s.withBranch(pInvManage, s.stockFlowReport))
	auth.GET(b+"/stock/report/gap", s.withBranch(pInvManage, s.stockGapReport))
	auth.GET(b+"/stock/report/margin", s.withBranch(pInvManage, s.stockMarginReport))
	auth.GET(b+"/stock/report/waste", s.withBranch(pInvManage, s.stockWasteRange))
	auth.GET(b+"/stock/report/buy", s.withBranch(pInvManage, s.stockBuyReport))
}

// reportDays is the report's store days: from..to, or ?period= (this week
// by default).
func (s *Server) reportDays(c *gin.Context, bid int64) (string, string, bool) {
	from, to, err := s.App.StockReportDays(c, bid, c.Query("from"), c.Query("to"), c.Query("period"), time.Now())
	if err != nil {
		fail(c, err)
		return "", "", false
	}
	return from, to, true
}

func money(v int64) float64 { return float64(v) / 100 }

// qtyOf is a quantity in its base unit (thousandths kept as decimals).
func qtyOf(v int64) float64 { return float64(v) / 1000 }

func amountOrNil(p *int64) any {
	if p == nil {
		return nil
	}
	return money(*p)
}

func pctOrNil(p *int) any {
	if p == nil {
		return nil
	}
	return float64(*p) / 100
}

func (s *Server) stockFlowReport(c *gin.Context, bid int64) {
	from, to, ok := s.reportDays(c, bid)
	if !ok {
		return
	}
	v, err := s.App.StockFlowReport(c, currentUser(c), bid, from, to)
	if err != nil || !wantsXLSX(c) {
		reply(c, v, err)
		return
	}
	w := words(c)
	names := map[string]string{"import": w("期初导入", "Opening import"), "in": w("入库", "Received"),
		"make_in": w("加工入库", "Made"), "make_out": w("加工用掉", "Used to make"), "transfer": w("调入调出", "Transfers"),
		"sale": w("销售出库", "Sold"), "waste": w("损耗", "Waste"), "count": w("盘盈盘亏", "Count gain / loss"),
		"back": w("退回供应商", "Returned to suppliers"), "adjust": w("调整", "Adjusted"), "cost": w("成本补差", "Cost true-up")}
	head := []any{w("库存品", "Stock item"), w("单位", "Unit"), w("期初数量", "Opening qty"), w("期初金额", "Opening amount")}
	for _, k := range v.Cols {
		if k != "cost" {
			head = append(head, names[k]+w("数量", " qty"))
		}
		head = append(head, names[k]+w("金额", " amount"))
	}
	head = append(head, w("期末数量", "Closing qty"), w("期末金额", "Closing amount"))
	rows := [][]any{head}
	for _, r := range v.Rows {
		row := []any{r.Name, r.Unit, qtyOf(r.Open.Qty), amountOrNil(r.Open.Amount)}
		for _, k := range v.Cols {
			if k != "cost" {
				row = append(row, qtyOf(r.Cols[k].Qty))
			}
			row = append(row, amountOrNil(r.Cols[k].Amount))
		}
		rows = append(rows, append(row, qtyOf(r.Close.Qty), amountOrNil(r.Close.Amount)))
	}
	sendXLSX(c, "stock-flow-"+v.From+"-"+v.To, xlsx.Sheet{Name: w("进销存汇总", "Stock flow"), Rows: rows})
}

func (s *Server) stockGapReport(c *gin.Context, bid int64) {
	from, _ := strconv.ParseInt(c.Query("from"), 10, 64)
	to, _ := strconv.ParseInt(c.Query("to"), 10, 64)
	// ?by=item: each stock item between its own last two counts (轮着盘, 27.18)
	v, err := s.App.StockGapReport(c, currentUser(c), bid, from, to, c.Query("by") == "item")
	if err != nil || !wantsXLSX(c) {
		reply(c, v, err)
		return
	}
	w := words(c)
	rows := [][]any{{w("库存品", "Stock item"), w("单位", "Unit"), w("期初", "Opening"), w("进来的", "In"), w("期末", "Closing"),
		w("理论用量", "Should have used"), w("理论金额", "Should have used, amount"), w("实际用量", "Used"), w("实际金额", "Used, amount"),
		w("登记的损耗", "Waste written down"), w("损耗金额", "Waste amount"), w("说不清的", "Unexplained"),
		w("说不清的金额", "Unexplained amount"), w("占该用的 %", "Of what it should have used, %")}}
	if v.ByItem {
		rows[0] = append(rows[0], w("从", "From"), w("到", "To"))
	}
	b, err := s.App.BranchByID(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	loc := zone(b.Timezone)
	for _, r := range v.Rows {
		row := []any{r.Name, r.Unit, qtyOf(r.Open.Qty), qtyOf(r.In.Qty), qtyOf(r.Close.Qty), qtyOf(r.Theory.Qty),
			amountOrNil(r.Theory.Amount), qtyOf(r.Actual.Qty), amountOrNil(r.Actual.Amount), qtyOf(r.Waste.Qty),
			amountOrNil(r.Waste.Amount), qtyOf(r.Unknown.Qty), amountOrNil(r.Unknown.Amount), pctOrNil(r.PctBP)}
		if v.ByItem {
			row = append(row, fmt.Sprint(r.FromNo, " ", stamp(r.FromAt, loc)), fmt.Sprint(r.ToNo, " ", stamp(r.ToAt, loc)))
		}
		rows = append(rows, row)
	}
	name := "stock-gap"
	if v.ByItem {
		name += "-by-item"
	} else if v.From != nil && v.To != nil {
		name += "-" + v.From.No + "-" + v.To.No
	}
	sendXLSX(c, name, xlsx.Sheet{Name: w("理论 vs 实际", "Should vs used"), Rows: rows})
}

func (s *Server) stockMarginReport(c *gin.Context, bid int64) {
	brand, _ := strconv.ParseInt(c.Query("brand"), 10, 64)
	from, to, ok := s.reportDays(c, bid)
	if !ok {
		return
	}
	v, err := s.App.StockMarginReport(c, currentUser(c), bid, from, to, brand)
	if err != nil || !wantsXLSX(c) {
		reply(c, v, err)
		return
	}
	w := words(c)
	rows := [][]any{{w("商品", "Item"), w("售价", "Price"), w("配方成本（现在）", "Recipe cost (now)"), w("成本率 %", "Cost rate %"),
		w("卖了几份", "Sold"), w("销售额（不含税）", "Sales (before tax)"), w("成本", "Cost"), w("毛利", "Margin"),
		w("实际成本率 %", "Cost of sales %")}}
	for _, r := range v.Rows {
		rows = append(rows, []any{r.Name, money(r.Price), amountOrNil(r.Cost), pctOrNil(r.CostBP), r.Qty, money(r.Sales),
			money(r.SoldCost), money(r.Margin), pctOrNil(r.RateBP)})
	}
	if v.Extras != 0 {
		rows = append(rows, []any{w("整单用料（外卖袋等）", "Per order (bags)"), nil, nil, nil, nil, nil, money(v.Extras), money(-v.Extras), nil})
	}
	rows = append(rows, []any{w("合计", "Total"), nil, nil, nil, nil, money(v.Sales), money(v.SoldCost + v.Extras), money(v.Margin),
		pctOrNil(v.RateBP)})
	sendXLSX(c, "stock-margin-"+v.From+"-"+v.To, xlsx.Sheet{Name: w("商品成本和毛利", "Cost and margin"), Rows: rows})
}

func (s *Server) stockWasteRange(c *gin.Context, bid int64) {
	from, to, ok := s.reportDays(c, bid)
	if !ok {
		return
	}
	v, err := s.App.WasteRange(c, currentUser(c), bid, from, to)
	if err != nil || !wantsXLSX(c) {
		reply(c, v, err)
		return
	}
	w := words(c)
	reasons := [][]any{{w("原因", "Reason"), w("几张", "Wastes"), w("金额", "Amount")}}
	for _, r := range v.Reasons {
		name := r.Reason.Name
		if r.Reason.Code == "void" {
			name = w("退货损耗", "Voided after made")
		}
		reasons = append(reasons, []any{name, r.N, amountOrNil(r.Amount)})
	}
	items := [][]any{{w("库存品", "Stock item"), w("单位", "Unit"), w("数量", "Qty"), w("金额", "Amount")}}
	for _, r := range v.Items {
		items = append(items, []any{r.Name, r.Unit, qtyOf(r.Qty), amountOrNil(r.Amount)})
	}
	people := [][]any{{w("谁报的", "By"), w("几张", "Wastes"), w("金额", "Amount")}}
	for _, r := range v.People {
		people = append(people, []any{r.Name, r.N, amountOrNil(r.Amount)})
	}
	sendXLSX(c, "stock-waste-"+from+"-"+to, xlsx.Sheet{Name: w("按原因", "By reason"), Rows: reasons},
		xlsx.Sheet{Name: w("按库存品", "By stock item"), Rows: items}, xlsx.Sheet{Name: w("按人", "By person"), Rows: people})
}

func (s *Server) stockBuyReport(c *gin.Context, bid int64) {
	from, to, ok := s.reportDays(c, bid)
	if !ok {
		return
	}
	v, err := s.App.StockBuyReport(c, currentUser(c), bid, from, to)
	if err != nil || !wantsXLSX(c) {
		reply(c, v, err)
		return
	}
	// the times at the store's clock, as the period is (review 5b80f72 B32-3)
	b, err := s.App.BranchByID(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	loc := zone(b.Timezone)
	w := words(c)
	sups := [][]any{{w("供应商", "Supplier"), w("入库单", "Receipts"), w("货款", "Goods"), w("杂费", "Fees"), w("退回", "Returned"),
		w("退回差价", "Return difference"), w("净进货", "Net")}}
	for _, r := range v.Suppliers {
		name := r.Name
		if r.Market {
			name = w("菜市场", "Market")
		}
		sups = append(sups, []any{name, r.Receipts, money(r.Goods), money(r.Fees), money(r.Returns), money(r.ReturnDiff), money(r.Net)})
	}
	prices := [][]any{{w("库存品", "Stock item"), w("单位", "Unit"), w("日期", "Date"), w("单号", "No."), w("供应商", "Supplier"),
		w("每单位进价", "Price per unit")}}
	for _, r := range v.Items {
		for _, p := range r.Points {
			prices = append(prices, []any{r.Name, r.Unit, p.At.In(loc).Format("2006-01-02 15:04"), p.DocNo, p.Supplier,
				float64(p.Price) / 100000})
		}
	}
	sendXLSX(c, "stock-buy-"+v.From+"-"+v.To, xlsx.Sheet{Name: w("按供应商", "By supplier"), Rows: sups},
		xlsx.Sheet{Name: w("进价", "Prices"), Rows: prices})
}
