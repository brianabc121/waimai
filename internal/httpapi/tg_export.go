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
	case "nearby", "":
		return w("附近的店", "Stores nearby")
	}
	// a channel's list, or its search (docs/LISTING_ADS_DESIGN.md §5.1)
	name := map[string][2]string{"homes_rent": {"房屋 · 租房", "Homes · rent"}, "homes_sale": {"房屋 · 买房", "Homes · buy"},
		"homes_biz": {"房屋 · 商铺写字楼", "Homes · shops and offices"}, "yp": {"黄页", "Directory"}, "jobs": {"招聘", "Jobs"},
		"market": {"二手闲置", "Second-hand"}}[kind]
	out := w(name[0], name[1])
	if out == "" {
		out = kind
	}
	if term != "" {
		out += w(" · 搜索“", " · search “") + term + w("”", "”")
	}
	return out
}

func tgChannelName(w func(zh, en string) string, ch string) string {
	if n, ok := map[string][2]string{"mall": {"商城", "Mall"}, "homes": {"房屋", "Homes"}, "yp": {"黄页", "Directory"}, "jobs": {"招聘", "Jobs"},
		"market": {"二手闲置", "Second-hand"}}[ch]; ok {
		return w(n[0], n[1])
	}
	return ch
}

func optMoney(v *int64) any {
	if v == nil {
		return nil
	}
	return money(*v)
}

// shows is how often an ad was seen, blank for one who reads some of the
// head office's stores (not told apart by store).
func shows(some bool, n int) any {
	if some {
		return nil
	}
	return n
}

func sendTgData(c *gin.Context, d *app.TgData) {
	w := words(c)
	first := map[string]string{"place": w("位置", "Place"), "channel": w("频道", "Channel"), "item": w("条目", "Listing")}[d.By]
	if first == "" {
		first = w("日期", "Day")
	}
	head := []any{first, w("曝光", "Shows"), w("点击", "Clicks"), w("收费点击", "Paid clicks"), w("花费", "Spent"), w("平均每次", "Per click"),
		w("带来的订单", "Orders brought"), w("订单金额", "Order amount"), w("投入产出比", "Return"), w("带来的咨询", "Asks brought"),
		w("每个咨询花了", "Per ask"), w("货币", "Currency")}
	rows := [][]any{head}
	line := func(name string, r app.TgDataRow) []any {
		var ret any
		if r.Return != nil {
			ret = fmt.Sprintf("%d.%02d", *r.Return/100, *r.Return%100)
		}
		return []any{name, shows(d.Some, r.Shows), r.Clicks, r.Paid, money(r.Spent), optMoney(r.Avg), r.Orders, money(r.Amount), ret, r.Asks, optMoney(r.PerAsk),
			d.Currency}
	}
	for _, r := range d.Rows {
		name := r.Day
		switch d.By {
		case "place":
			name = tgPlaceName(w, r.Kind, r.Term)
		case "channel":
			name = tgChannelName(w, r.Channel)
		case "item":
			name = tgChannelName(w, r.Channel)
			if r.Target != "" {
				name += " · " + r.Ref + " " + r.Item
			}
		}
		rows = append(rows, line(name, r))
	}
	rows = append(rows, line(w("合计", "Total"), d.Total))
	sendXLSX(c, fmt.Sprintf("ads_%s_%s", d.From, d.To), xlsx.Sheet{Name: w("推广数据", "Ad numbers"), Rows: rows})
}

func sendTgBill(c *gin.Context, b *app.TgBill) {
	w := words(c)
	head := []any{w("日期", "Day"), w("品牌", "Brand"), w("频道", "Channel"), w("曝光", "Shows"), w("点击", "Clicks"), w("收费点击", "Paid clicks"),
		w("扣的", "Taken"), w("退回的", "Given back"), w("实际花费", "Spent"), w("货币", "Currency")}
	rows := [][]any{head}
	for _, r := range b.Rows {
		rows = append(rows, []any{r.Day, r.BrandName, tgChannelName(w, r.Channel), shows(b.Some, r.Shows), r.Clicks, r.Paid, money(r.Taken), money(r.Back),
			money(r.Spent), b.Currency})
	}
	t := b.Total
	total := []any{w("合计", "Total"), nil, nil, shows(b.Some, t.Shows), t.Clicks, t.Paid, money(t.Taken), money(t.Back), money(t.Spent), b.Currency}
	rows = append(rows, total)
	if b.Open {
		rows = append(rows, []any{w("本月还没结束", "Month not over yet")})
	}
	sendXLSX(c, "ads_bill_"+b.Month, xlsx.Sheet{Name: w("推广账单", "Ads bill"), Rows: rows})
}
