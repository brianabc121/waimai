package httpapi

import (
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/xlsx"

	"github.com/brianabc121/waimai/internal/app"
)

// Bills: the store's orders with their discounts, sums per kind of discount,
// the platform's monthly coupon statements (docs/COUPON_DESIGN.md §8, §9)
// and the merchants' balances they go into (docs/PLATFORM_FEE_DESIGN.md
// §13.6): what the platform owes each merchant for its coupons, and what an
// administrator took out of it.

func (s *Server) billRoutes(auth, admin *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/bills", s.bills)
	auth.GET("/merchant/branches/:bid/bills/summary", s.billSummary)
	auth.GET("/merchant/branches/:bid/bills/withdrawals", s.billWithdrawals)
	auth.GET("/merchant/branches/:bid/settlements/:id/orders", s.settlementOrders)
	admin.GET("/bills", s.adminBills)
	admin.GET("/settlements", s.adminSettlements)
	admin.GET("/settlements/:id/orders", s.adminSettlementOrders)
	admin.GET("/merchant-balances", s.adminMerchantBalances)
	admin.POST("/merchant-balances/:mid/withdraw", s.adminMerchantWithdraw)
	admin.POST("/merchant-withdrawals/:id/revoke", s.adminRevokeMerchantWithdrawal)
}

func (s *Server) bills(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	from, to := c.Query("from"), c.Query("to")
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	if !wantsXLSX(c) {
		page, _ := strconv.Atoi(c.Query("page"))
		l, err := s.App.BillsPage(c, bid, brands, from, to, c.Query("filter"), page)
		reply(c, l, err)
		return
	}
	// the file has every order, not a page of them
	l, err := s.App.BillsFile(c, bid, brands, from, to, c.Query("filter"))
	if err != nil {
		fail(c, err)
		return
	}
	sum, err := s.App.BillSummary(c, bid, brands, from, to)
	if err != nil {
		fail(c, err)
		return
	}
	b, err := s.App.BranchByID(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	w := words(c)
	loc := zone(b.Timezone)
	m := func(v int64) float64 { return float64(v) / 100 }
	kind := map[string]string{"delivery": w("外卖", "delivery"), "pickup": w("自取", "pickup"),
		"visit": w("到店服务", "in-store service"), "home": w("上门服务", "home service")}
	state := map[string]string{"completed": w("已完成", "completed"), "cancelled": w("已取消", "cancelled"),
		"failed": w("配送异常", "not delivered"), "open": w("进行中", "in progress")}
	kindName := map[string]string{"promotion": w("门店活动", "Store promotion"), "dish_promotion": w("商品活动", "Item promotion"),
		app.CouponStoreFree:      w("商家无门槛券", "Store coupon"),
		app.CouponStoreThreshold: w("商家满减券", "Spend-and-save coupon"), app.CouponStoreDelivery: w("满减配送费券", "Delivery fee coupon"),
		app.CouponPlatformFree: w("平台无门槛券", "Platform coupon")}
	payer := map[string]string{"store": w("商家", "store"), "platform": w("平台", "platform")}
	// the platform-wide order number first, as text (docs/ORDER_NO_DESIGN.md §6.2)
	head := []any{w("订单编号", "Order ID"), w("店内单号", "Store order no."), w("下单时间（服务订单为预约时间）", "Placed (a service: booked for)"), w("方式", "Type"), w("状态", "Status"), w("商品原价", "Food"),
		w("配送费", "Delivery fee"), w("门店活动和商品活动", "Promotions"), w("商家无门槛券", "Store coupon"), w("商家满减券", "Spend-and-save"),
		w("满减配送费券", "Delivery coupon"), w("平台券", "Platform coupon"), w("外卖平台优惠", "Delivery app's discount"), w("顾客实付", "Customer paid"),
		w("商家应收", "Store takings"), w("用了哪些券", "Coupons used"), w("平台服务费（欠平台，不从应收里扣）", "Platform service fee (owed to the platform, not taken off the takings)")}
	rows := [][]any{head}
	for _, o := range l.Orders {
		used := ""
		for _, d := range o.Discounts {
			n := w(d.Name, d.NameEn)
			if n == "" {
				n = d.Name
			}
			if used != "" {
				used += "; "
			}
			if n == "" || n == kindName[d.Kind] {
				// no name of its own: the kind once (review 5b80f72 B30-13)
				used += fmt.Sprintf("%s %.2f", kindName[d.Kind], m(d.Amount))
			} else {
				used += fmt.Sprintf("%s %s %.2f", kindName[d.Kind], n, m(d.Amount))
			}
		}
		rows = append(rows, []any{o.OrderNo, o.PublicNo, stamp(&o.At, loc), kind[o.ServiceType], state[o.State], m(o.Food), m(o.DeliveryFee),
			m(o.Promotion + o.DishPromotion), m(o.StoreFree), m(o.StoreThreshold), m(o.StoreDelivery), m(o.PlatformFree), m(o.DeliveryPlatform), m(o.Paid), m(o.Takings), used, m(o.PlatformFee)})
	}
	t := l.Sum
	rows = append(rows, []any{w("合计（已完成）", "Total (completed)"), nil, nil, nil, nil, m(t.Food), m(t.DeliveryFee), m(t.Promotion + t.DishPromotion),
		m(t.StoreFree), m(t.StoreThreshold), m(t.StoreDelivery), m(t.PlatformFree), m(t.DeliveryPlatform), m(t.Paid), m(t.Takings), nil, m(t.PlatformFee)})
	sums := [][]any{
		{w("期间", "Period"), sum.From + " ~ " + sum.To},
		{w("货币", "Currency"), sum.Currency},
		{w("完成订单", "Completed orders"), sum.Orders},
		{w("取消订单", "Cancelled orders"), sum.Cancelled},
		{w("商品原价合计", "Food at full price"), m(sum.Food)},
		{w("商家承担的优惠", "Discounts paid by the store"), m(sum.MerchantDiscount)},
		{w("平台承担的优惠", "Discounts paid by the platform"), m(sum.PlatformDiscount)},
		{w("外卖平台自己出的优惠", "Discounts paid by delivery apps"), m(sum.DeliveryPlatform)},
		{w("顾客实付合计", "Customers paid"), m(sum.Paid)},
		{w("商家实际收入", "Store takings"), m(sum.Takings)},
		{},
		{w("优惠种类", "Discount"), w("谁承担", "Paid by"), w("用了多少单", "Orders"), w("合计减了", "Amount"), w("平均每单", "Per order")},
	}
	for _, k := range sum.Kinds {
		var avg any
		if k.Orders > 0 {
			avg = m(k.Amount) / float64(k.Orders)
		}
		sums = append(sums, []any{kindName[k.Kind], payer[k.FundedBy], k.Orders, m(k.Amount), avg})
	}
	sendXLSX(c, fmt.Sprintf("bills_%s_%s", from, to),
		xlsx.Sheet{Name: w("订单明细", "Orders"), Rows: rows}, xlsx.Sheet{Name: w("汇总", "Summary"), Rows: sums})
}

func (s *Server) billSummary(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	r, err := s.App.BillSummary(c, bid, brands, c.Query("from"), c.Query("to"))
	reply(c, r, err)
}

// billWithdrawals: what was taken out of the merchant's balance before one
// the bill page shows (?before=).
func (s *Server) billWithdrawals(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	if brands != nil {
		// the balance is the merchant's, not a brand's (BillSummary)
		reply(c, gin.H{"withdrawals": []*app.MerchantWithdrawal{}, "more": false}, nil)
		return
	}
	l, more, err := s.App.StoreWithdrawals(c, bid, queryInt(c, "before"))
	reply(c, gin.H{"withdrawals": l, "more": more}, err)
}

func (s *Server) settlementOrders(c *gin.Context) {
	bid, ok := branchScope(c, pBills)
	if !ok {
		return
	}
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	// a person working on some brands sees their brands' orders only
	brands, ok := s.brandView(c, bid)
	if !ok {
		return
	}
	l, err := s.App.SettlementOrders(c, bid, id, brands)
	reply(c, gin.H{"orders": l}, err)
}

func (s *Server) adminBills(c *gin.Context) {
	l, err := s.App.StoreBills(c, c.Query("from"), c.Query("to"))
	reply(c, gin.H{"stores": l}, err)
}

func (s *Server) adminSettlements(c *gin.Context) {
	l, more, err := s.App.ListSettlements(c, c.Query("q"))
	reply(c, gin.H{"settlements": l, "more": more}, err)
}

func (s *Server) adminSettlementOrders(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	l, err := s.App.SettlementOrders(c, 0, id, nil)
	reply(c, gin.H{"orders": l}, err)
}

// adminMerchantBalances: every merchant's balance and what was taken out
// of them; ?q= a name, ?merchant= one merchant, ?before= the next page of
// what was taken out.
func (s *Server) adminMerchantBalances(c *gin.Context) {
	out, err := s.App.AdminMerchantBalances(c, c.Query("q"), queryInt(c, "merchant"), queryInt(c, "before"))
	reply(c, out, err)
}

// adminMerchantWithdraw takes money out of a merchant's balance: a transfer
// to the merchant, or a move to pay its platform fees. Done once per key.
func (s *Server) adminMerchantWithdraw(c *gin.Context) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return
	}
	var in app.MBWithdrawInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.WithdrawMerchantBalance(c, adminActor(c), mid, in, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"withdrawal": out}, err)
}

func (s *Server) adminRevokeMerchantWithdrawal(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.RevokeMerchantWithdrawal(c, adminActor(c), id, in.Note, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"withdrawal": out}, err)
}
