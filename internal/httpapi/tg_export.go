package httpapi

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// 竞价推广 as Excel (docs/MALL_ADS_DESIGN.md §9.6 TG49, §10 数据): the
// numbers of a stretch of days and the month's bill, each with
// ?format=xlsx on the address the page reads. Every amount is the server's,
// in the units of the currency.

func tgPlaceName(w func(zh, en string) string, kind, term string) string {
	switch kind {
	case "search":
		return w("搜索“", "Search “") + term + w("”", "”")
	case "services":
		return w("到店服务", "In-store services")
	}
	return w("附近的店", "Stores nearby")
}

func optMoney(v *int64) any {
	if v == nil {
		return nil
	}
	return money(*v)
}

func sendTgData(c *gin.Context, d *app.TgData) {
	w := words(c)
	first := w("日期", "Day")
	if d.By == "place" {
		first = w("位置", "Place")
	}
	head := []any{first, w("曝光", "Shows"), w("点击", "Clicks"), w("收费点击", "Paid clicks"), w("花费", "Spent"), w("平均每次", "Per click"),
		w("带来的订单", "Orders brought"), w("订单金额", "Order amount"), w("投入产出比", "Return"), w("货币", "Currency")}
	rows := [][]any{head}
	line := func(name string, r app.TgDataRow) []any {
		var ret any
		if r.Return != nil {
			ret = fmt.Sprintf("%d.%02d", *r.Return/100, *r.Return%100)
		}
		return []any{name, r.Shows, r.Clicks, r.Paid, money(r.Spent), optMoney(r.Avg), r.Orders, money(r.Amount), ret, d.Currency}
	}
	for _, r := range d.Rows {
		name := r.Day
		if d.By == "place" {
			name = tgPlaceName(w, r.Kind, r.Term)
		}
		rows = append(rows, line(name, r))
	}
	rows = append(rows, line(w("合计", "Total"), d.Total))
	sendXLSX(c, fmt.Sprintf("ads_%s_%s", d.From, d.To), xlsx.Sheet{Name: w("推广数据", "Ad numbers"), Rows: rows})
}

func sendTgBill(c *gin.Context, b *app.TgBill) {
	w := words(c)
	head := []any{w("日期", "Day"), w("品牌", "Brand"), w("曝光", "Shows"), w("点击", "Clicks"), w("收费点击", "Paid clicks"),
		w("扣的", "Taken"), w("退回的", "Given back"), w("实际花费", "Spent"), w("货币", "Currency")}
	rows := [][]any{head}
	for _, r := range b.Rows {
		rows = append(rows, []any{r.Day, r.BrandName, r.Shows, r.Clicks, r.Paid, money(r.Taken), money(r.Back), money(r.Spent), b.Currency})
	}
	t := b.Total
	total := []any{w("合计", "Total"), nil, t.Shows, t.Clicks, t.Paid, money(t.Taken), money(t.Back), money(t.Spent), b.Currency}
	rows = append(rows, total)
	if b.Open {
		rows = append(rows, []any{w("本月还没结束", "Month not over yet")})
	}
	sendXLSX(c, "ads_bill_"+b.Month, xlsx.Sheet{Name: w("推广账单", "Ads bill"), Rows: rows})
}
