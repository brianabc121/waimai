package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// The head office of a chain (docs/CHAIN_DESIGN.md §5, §18.2): /hq/:mid/…,
// for the merchant's head office people; the platform looks, read only.
func (s *Server) hqRoutes(auth *gin.RouterGroup) {
	s.hqBrandRoutes(auth)
	s.hqPromoRoutes(auth)
	s.hqWalletRoutes(auth)
	s.hqStoredRoutes(auth)
	s.hqInterStoreRoutes(auth)
	s.hqSettingsRoutes(auth)
	auth.GET("/hq/:mid/overview", s.withHQ("", s.hqOverview))
	auth.GET("/hq/:mid/stores", s.withHQ("", s.hqStores))
	auth.POST("/hq/:mid/stores", s.withHQ(app.PermHQOpen, s.hqOpenStore))
	auth.GET("/hq/:mid/stores/:bid/copy", s.withHQ(app.PermHQOpen, s.hqCopyPreview))
	auth.GET("/hq/:mid/people", s.withHQ(app.PermHQOpen, s.hqPeople))
	auth.GET("/hq/:mid/stores/:bid/close", s.withHQ(app.PermHQOpen, s.hqCloseCheck))
	auth.POST("/hq/:mid/stores/:bid/close", s.withHQ(app.PermHQOpen, s.hqCloseStore))
	auth.POST("/hq/:mid/stores/:bid/stock-out", s.withHQ(app.PermHQOpen, s.hqStockOut))
	auth.POST("/hq/:mid/groups", s.withHQ(app.PermHQStores, s.hqSaveGroup))
	auth.PUT("/hq/:mid/groups/:gid", s.withHQ(app.PermHQStores, s.hqSaveGroup))
	auth.DELETE("/hq/:mid/groups/:gid", s.withHQ(app.PermHQStores, s.hqDeleteGroup))
	auth.GET("/hq/:mid/staff", s.withHQ(app.PermHQStaff, s.hqStaff))
	auth.POST("/hq/:mid/staff", s.withHQ(app.PermHQStaff, s.hqAddStaff))
	auth.POST("/hq/:mid/staff/:uid/stores", s.withHQ(app.PermHQStaff, s.hqAddStaff))
	auth.GET("/hq/:mid/perms", s.withHQ(app.PermHQPerms, s.hqPerms))
	auth.PUT("/hq/:mid/perms", s.withHQ(app.PermHQPerms, s.hqPushPerms))
	auth.GET("/hq/:mid/finance", s.withHQ(app.PermHQFinance, s.hqFinance))
	auth.GET("/hq/:mid/sales", s.withHQ(app.PermHQFinance, s.hqSales))
	auth.GET("/hq/:mid/items", s.withHQ(app.PermHQItems, s.hqItems))
	auth.POST("/hq/:mid/items", s.withHQ(app.PermHQItems, s.hqSaveItem))
	auth.PUT("/hq/:mid/items/:id", s.withHQ(app.PermHQItems, s.hqSaveItem))
	auth.DELETE("/hq/:mid/items/:id", s.withHQ(app.PermHQItems, s.hqArchiveItem))
	// several at once (docs/BULK_OFFSALE_DESIGN.md §6): 停用, 在门店下架 / 上架
	auth.POST("/hq/:mid/items/stop", s.withHQ(app.PermHQItems, s.hqStopItems))
	auth.POST("/hq/:mid/items/store-off", s.withHQ(app.PermHQItems, s.hqStoreSale(false)))
	auth.POST("/hq/:mid/items/store-on", s.withHQ(app.PermHQItems, s.hqStoreSale(true)))
	auth.PUT("/hq/:mid/items-settings", s.withHQ(app.PermHQItems, s.hqItemsSettings))
	auth.POST("/hq/:mid/item-categories", s.withHQ(app.PermHQItems, s.hqSaveCategory))
	auth.PUT("/hq/:mid/item-categories/:id", s.withHQ(app.PermHQItems, s.hqSaveCategory))
	auth.POST("/hq/:mid/price-plans", s.withHQ(app.PermHQItems, s.hqSavePlan))
	auth.PUT("/hq/:mid/price-plans/:id", s.withHQ(app.PermHQItems, s.hqSavePlan))
	auth.DELETE("/hq/:mid/price-plans/:id", s.withHQ(app.PermHQItems, s.hqDeletePlan))
	auth.PUT("/hq/:mid/price-plans-order", s.withHQ(app.PermHQItems, s.hqSortPlans))
	auth.GET("/hq/:mid/option-templates", s.withHQ(app.PermHQItems, s.hqTemplates))
	auth.POST("/hq/:mid/option-templates", s.withHQ(app.PermHQItems, s.hqSaveTemplate))
	auth.PUT("/hq/:mid/option-templates/:id", s.withHQ(app.PermHQItems, s.hqSaveTemplate))
	auth.DELETE("/hq/:mid/option-templates/:id", s.withHQ(app.PermHQItems, s.hqDeleteTemplate))
	auth.PUT("/hq/:mid/option-template-order", s.withHQ(app.PermHQItems, s.hqSortTemplates))
	auth.PUT("/hq/:mid/option-templates/:id/items", s.withHQ(app.PermHQItems, s.hqTemplateItems))
	auth.GET("/hq/:mid/option-templates/:id/stock", s.withHQ(app.PermHQItems, s.hqTemplateStock))
	auth.PUT("/hq/:mid/option-templates/:id/stock", s.withHQ(app.PermHQItems, s.hqSaveTemplateStock))
	auth.GET("/hq/:mid/stock-picks", s.withHQ(app.PermHQItems, s.hqStockPicks))
	// the head office's goods by Excel (§7.1): the store's import dialog with the head office's base
	auth.GET("/hq/:mid/menu-imports", s.withHQ(app.PermHQItems, s.hqMenuImports))
	auth.GET("/hq/:mid/menu-imports/template", s.withHQ(app.PermHQItems, s.hqMenuTemplate))
	auth.POST("/hq/:mid/menu-imports", s.withHQ(app.PermHQItems, s.hqUploadMenuImport))
	auth.GET("/hq/:mid/menu-imports/:id", s.withHQ(app.PermHQItems, s.hqGetMenuImport))
	auth.POST("/hq/:mid/menu-imports/:id/apply", s.withHQ(app.PermHQItems, s.hqApplyMenuImport))
	// and from pictures of a price list (§24.9): the store's picture import with the head office's goods
	s.hqImageImportRoutes(auth)
	auth.POST("/hq/:mid/publish/preview", s.withHQ(app.PermHQItems, s.hqPublishPreview))
	auth.POST("/hq/:mid/publish", s.withHQ(app.PermHQItems, s.hqPublish))
	auth.GET("/hq/:mid/publishes", s.withHQ(app.PermHQItems, s.hqPublishes))
	auth.GET("/hq/:mid/publishes/:id", s.withHQ(app.PermHQItems, s.hqPublishes))
	auth.POST("/hq/:mid/publishes/:id/cancel", s.withHQ(app.PermHQItems, s.hqCancelPublish))
	auth.POST("/hq/:mid/publishes/:id/rollback/preview", s.withHQ(app.PermHQItems, s.hqRollbackPreview))
	auth.POST("/hq/:mid/publishes/:id/rollback", s.withHQ(app.PermHQItems, s.hqRollback))
	// the head office's pictures are kept with its first store's
	auth.POST("/hq/:mid/images", s.withHQ(app.PermHQItems, s.hqUploadImage))
	auth.POST("/hq/:mid/uploads", s.withHQ(app.PermHQItems, s.hqBeginUpload))
	auth.POST("/hq/:mid/uploads/:token/complete", s.withHQ(app.PermHQItems, s.hqCompleteUpload))
	auth.GET("/hq/:mid/roles", s.withHQ("", s.hqRoles))
	auth.GET("/hq/:mid/roles/candidates", s.withHQ(hqBoss, s.hqCandidates))
	auth.POST("/hq/:mid/roles", s.withHQ(hqBoss, s.hqSaveRole))
	auth.DELETE("/hq/:mid/roles/:uid", s.withHQ(hqBoss, s.hqDeleteRole))
}

// hqBoss is not a permission: the route is the boss's own.
const hqBoss = "boss"

// withHQ resolves the head office the request is about and what the person
// may reach there. Someone with no role there finds nothing; a workbench
// sign-in does not reach the head office; the platform reads only.
func (s *Server) withHQ(perm string, h func(*gin.Context, *app.HQScope)) gin.HandlerFunc {
	return func(c *gin.Context) {
		if sc, ok := s.hqScopeOf(c, perm); ok {
			h(c, sc)
		}
	}
}

// hqScopeOf is withHQ's check, for a handler the stores share (the picture
// import); on false the reply is sent.
func (s *Server) hqScopeOf(c *gin.Context, perm string) (*app.HQScope, bool) {
	mid, ok := idParam(c, "mid")
	if !ok {
		return nil, false
	}
	u := currentUser(c)
	sc, err := s.App.HQScopeFor(c, u, mid)
	if err != nil {
		fail(c, err)
		return nil, false
	}
	if sc.ReadOnly && c.Request.Method != http.MethodGet {
		fail(c, app.Err(http.StatusForbidden, "READ_ONLY", "the platform view of a head office is read-only"))
		return nil, false
	}
	if !sc.ReadOnly && u.Entry == app.EntryWork {
		fail(c, app.Err(http.StatusForbidden, "WORK_SESSION", "sign in to the back office for this"))
		return nil, false
	}
	switch {
	case perm == "":
	case perm == hqBoss:
		if sc.Role != app.HQBoss {
			fail(c, app.Err(http.StatusForbidden, "BOSS_ONLY", "only the boss can do this"))
			return nil, false
		}
	case !sc.Can(perm):
		fail(c, app.Err(http.StatusForbidden, "FORBIDDEN", "your head office role cannot do this"))
		return nil, false
	}
	return sc, true
}

func (s *Server) hqOverview(c *gin.Context, sc *app.HQScope) {
	group, _ := strconv.ParseInt(c.Query("group"), 10, 64)
	out, err := s.App.HQOverviewOf(c, sc, currentUser(c), c.Query("period"), group, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqStores(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQStoreList(c, sc)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqSaveGroup(c *gin.Context, sc *app.HQScope) {
	var id int64
	if c.Param("gid") != "" {
		var ok bool
		if id, ok = idParam(c, "gid"); !ok {
			return
		}
	}
	var in app.StoreGroupInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.SaveStoreGroup(c, sc, id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"id": id})
}

func (s *Server) hqDeleteGroup(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "gid")
	if !ok {
		return
	}
	if err := s.App.DeleteStoreGroup(c, sc, id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) hqRoles(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.ListHQRoles(c, sc)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqCandidates(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQCandidates(c, sc, c.Query("q"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"people": out})
}

func (s *Server) hqSaveRole(c *gin.Context, sc *app.HQScope) {
	var in app.HQRoleInput
	if !bind(c, &in) {
		return
	}
	uid, err := s.App.SaveHQRole(c, sc, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"user_id": uid})
}

func (s *Server) hqDeleteRole(c *gin.Context, sc *app.HQScope) {
	uid, ok := idParam(c, "uid")
	if !ok {
		return
	}
	if uid == currentUser(c).ID {
		fail(c, app.ErrValidation("you cannot take away your own head office role"))
		return
	}
	if err := s.App.DeleteHQRole(c, sc, uid); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

func (s *Server) hqOpenStore(c *gin.Context, sc *app.HQScope) {
	var in app.HQOpenInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQOpenStore(c, sc, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqCopyPreview(c *gin.Context, sc *app.HQScope) {
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	out, err := s.App.HQCopyPreview(c, sc, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

func (s *Server) hqPeople(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQPeople(c, sc, c.Query("q"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"people": out})
}

func (s *Server) hqCloseCheck(c *gin.Context, sc *app.HQScope) {
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	b, err := s.App.HQCloseCheck(c, sc, bid)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, b)
}

func (s *Server) hqCloseStore(c *gin.Context, sc *app.HQScope) {
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	if err := s.App.HQCloseStore(c, sc, bid); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// 剩货全部调到 another store, before a store closes (G2)
func (s *Server) hqStockOut(c *gin.Context, sc *app.HQScope) {
	bid, ok := idParam(c, "bid")
	if !ok {
		return
	}
	var in struct {
		To int64 `json:"to_branch"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQStockOut(c, sc, bid, in.To, c.GetHeader("Idempotency-Key"))
	reply(c, gin.H{"transfers": out}, err)
}

// the people page (§11.1): everyone at the stores in reach
func (s *Server) hqStaff(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQStaff(c, sc, time.Now())
	reply(c, out, err)
}

// 加到别的店 (/staff/:uid/stores) and 新建员工 (/staff, a new account)
func (s *Server) hqAddStaff(c *gin.Context, sc *app.HQScope) {
	var uid int64
	if c.Param("uid") != "" {
		var ok bool
		if uid, ok = idParam(c, "uid"); !ok {
			return
		}
	}
	var in app.HQAddInput
	if !bind(c, &in) {
		return
	}
	if uid != 0 {
		in.New = nil
	} else if in.New == nil {
		fail(c, app.ErrValidation("a new account needs its details"))
		return
	}
	id, err := s.App.HQAddToStore(c, sc, currentUser(c), uid, in, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"user_id": id})
}

// the head office's table of store role permissions (§11.3, Q22)
func (s *Server) hqPerms(c *gin.Context, sc *app.HQScope) {
	from, _ := strconv.ParseInt(c.Query("from"), 10, 64)
	out, err := s.App.HQPermsTable(c, sc, from)
	reply(c, out, err)
}

func (s *Server) hqPushPerms(c *gin.Context, sc *app.HQScope) {
	var in app.HQPermsInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQPushPerms(c, sc, in)
	reply(c, out, err)
}

// reconciliation and bills of one store or several together (§12.3)
// hqStoresPicked reads the group and the stores picked of a head office page.
func hqStoresPicked(c *gin.Context) (int64, []int64) {
	group, _ := strconv.ParseInt(c.Query("group"), 10, 64)
	var picked []int64
	for _, x := range strings.Split(c.Query("stores"), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil && id > 0 {
			picked = append(picked, id)
		}
	}
	return group, picked
}

func (s *Server) hqFinance(c *gin.Context, sc *app.HQScope) {
	group, picked := hqStoresPicked(c)
	from, to := c.Query("from"), c.Query("to")
	out, err := s.App.HQFinanceOf(c, sc, group, picked, from, to)
	if err != nil || !wantsXLSX(c) {
		reply(c, out, err)
		return
	}
	w := words(c)
	m := func(v int64) float64 { return float64(v) / 100 }
	head := []any{w("门店", "Store"), w("币种", "Currency"), w("单数", "Orders"), w("收款合计", "Takings"), w("退款", "Refunds"),
		w("净收", "Net"), w("优惠 · 总部出", "Discounts · HQ"), w("优惠 · 门店出", "Discounts · store"), w("储值收进", "Stored value in"), w("储值用掉", "Stored value spent"),
		w("平台佣金", "Platform commission"), w("账单完成单数", "Bill: completed"), w("商品原价", "Goods at full price"),
		w("店铺优惠", "Store discounts"), w("平台优惠", "Platform discounts"), w("顾客实付", "Customers paid"), w("实收", "Received")}
	line := func(name, cur string, r app.HQFinRecon, b app.HQFinBill) []any {
		return []any{name, cur, r.Count, m(r.Total), m(r.Refunds), m(r.Net), m(r.HQDiscounts), m(r.Discounts - r.HQDiscounts), m(r.StoredIn), m(r.StoredSpent),
			m(r.Commission), b.Orders, m(b.Food), m(b.MerchantDiscount), m(b.PlatformDiscount), m(b.Paid), m(b.Takings)}
	}
	rows := [][]any{head}
	for _, st := range out.Stores {
		rows = append(rows, line(st.Name, st.Currency, st.Recon, st.Bill))
	}
	for _, sum := range out.Sums {
		rows = append(rows, line(fmt.Sprintf(w("%d 家店合计", "%d stores together"), sum.Stores), sum.Currency, sum.Recon, sum.Bill))
	}
	typ := map[string]string{"cash": w("现金", "Cash"), "card": w("刷卡", "Card"), "online": w("在线支付", "Online"),
		"platform": w("外卖平台", "Delivery platform"), "store_credit": w("店铺余额", "Store balance"), "stored_value": w("储值", "Stored value"),
		"pack": w("次卡", "Session cards")}
	pay := [][]any{{w("币种", "Currency"), w("付款方式", "Paid by"), w("名称", "Name"), w("单数", "Orders"), w("金额", "Amount")}}
	for _, sum := range out.Sums {
		for _, x := range sum.Methods {
			pay = append(pay, []any{sum.Currency, typ[x.PayType], x.Name, x.Count, m(x.Amount)})
		}
	}
	sendXLSX(c, fmt.Sprintf("hq_finance_%s_%s", from, to), xlsx.Sheet{Name: w("按店对比", "By store"), Rows: rows},
		xlsx.Sheet{Name: w("按付款方式", "By payment"), Rows: pay})
}

// hqSales is the sales report (docs/CHAIN_DESIGN.md §12.2), or its Excel:
// by store, by good (each store's part in a column), by channel and by hour,
// the same figures as the page.
func (s *Server) hqSales(c *gin.Context, sc *app.HQScope) {
	group, picked := hqStoresPicked(c)
	from, to := c.Query("from"), c.Query("to")
	brand, _ := strconv.ParseInt(c.Query("brand"), 10, 64)
	out, err := s.App.HQSalesOf(c, sc, group, picked, from, to, c.Query("channel"), brand)
	if err != nil || !wantsXLSX(c) {
		reply(c, out, err)
		return
	}
	w := words(c)
	m := func(v int64) float64 { return float64(v) / 100 }
	avg := func(total int64, n int) any {
		if n == 0 {
			return ""
		}
		return m(pricing.MulDivRound(total, 1, int64(n)))
	}
	head := []any{w("门店", "Store"), w("币种", "Currency"), w("营业额", "Takings"), w("单数", "Orders"), w("客单价", "Average"),
		w("优惠 · 总部出", "Discounts · HQ"), w("优惠 · 门店出", "Discounts · store"), w("退款", "Refunds"), w("净收", "Net"), w("平台佣金", "Platform commission"),
		w("储值收进", "Stored value in"), w("储值用掉", "Stored value spent")}
	line := func(name, cur string, r app.HQFinRecon) []any {
		return []any{name, cur, m(r.Total), r.Count, avg(r.Total, r.Count), m(r.HQDiscounts), m(r.Discounts - r.HQDiscounts), m(r.Refunds), m(r.Net), m(r.Commission),
			m(r.StoredIn), m(r.StoredSpent)}
	}
	stores := [][]any{head}
	names := map[int64]string{}
	for _, st := range out.Stores {
		names[st.BranchID] = st.Name
		stores = append(stores, line(st.Name, st.Currency, st.Recon))
	}
	for _, sum := range out.Sums {
		stores = append(stores, line(fmt.Sprintf(w("%d 家店合计", "%d stores together"), sum.Stores), sum.Currency, sum.Recon))
	}
	// a column of each store: its portions, then what they brought in
	cols := []any{}
	for _, st := range out.Stores {
		cols = append(cols, st.Name+w(" 份数", " portions"), st.Name+w(" 销售额", " sales"))
	}
	goods := [][]any{append([]any{w("商品", "Good"), w("编号", "Code"), w("来源", "From"), w("币种", "Currency"), w("份数", "Portions"),
		w("销售额（不含税）", "Sales (before tax)")}, cols...)}
	for _, it := range out.Items {
		from := w("总部", "Head office")
		if it.HQItemID == 0 {
			from = names[it.BranchID] + w(" 本地", " own")
		}
		row := []any{it.Name, it.Code, from, it.Currency, it.Qty, m(it.Amount)}
		for _, st := range out.Stores {
			var q, a int64
			for _, x := range it.Stores {
				if x.BranchID == st.BranchID {
					q, a = int64(x.Qty), x.Amount
				}
			}
			if q == 0 && a == 0 {
				row = append(row, "", "")
				continue
			}
			row = append(row, q, m(a))
		}
		goods = append(goods, row)
	}
	chName := map[string]string{"dine_in": w("堂食", "Dine-in"), "delivery": w("外卖（自己配送）", "Delivery (own riders)"),
		"pickup": w("自取", "Pickup"), "platform": w("外卖平台", "Delivery platforms"), "staff": w("代客下单", "Taken by staff"),
		"service": w("服务订单", "Service orders"), "parcel": w("集运", "Parcels")}
	cells := func(list []app.HQSalesCell) []any {
		row := []any{}
		for _, st := range out.Stores {
			var n int
			var a int64
			for _, x := range list {
				if x.BranchID == st.BranchID {
					n, a = x.Count, x.Amount
				}
			}
			row = append(row, n, m(a))
		}
		return row
	}
	cols = []any{}
	for _, st := range out.Stores {
		cols = append(cols, st.Name+w(" 单数", " orders"), st.Name+w(" 营业额", " takings"))
	}
	chans := [][]any{append([]any{w("渠道", "Channel"), w("币种", "Currency"), w("单数", "Orders"), w("营业额", "Takings")}, cols...)}
	for _, x := range out.Channels {
		chans = append(chans, append([]any{chName[x.Channel], x.Currency, x.Count, m(x.Amount)}, cells(x.Stores)...))
	}
	hours := [][]any{append([]any{w("钟点", "Hour"), w("币种", "Currency"), w("单数", "Orders"), w("营业额", "Takings")}, cols...)}
	for _, x := range out.Hours {
		hours = append(hours, append([]any{fmt.Sprintf("%02d:00", x.Hour), x.Currency, x.Count, m(x.Amount)}, cells(x.Stores)...))
	}
	name := fmt.Sprintf("hq_sales_%s_%s", from, to)
	if out.Channel != "" {
		name += "_" + out.Channel
	}
	if out.Brand != 0 {
		name += fmt.Sprintf("_brand%d", out.Brand)
	}
	sendXLSX(c, name, xlsx.Sheet{Name: w("按店对比", "By store"), Rows: stores}, xlsx.Sheet{Name: w("按商品", "By good"), Rows: goods},
		xlsx.Sheet{Name: w("按渠道", "By channel"), Rows: chans}, xlsx.Sheet{Name: w("按时段", "By hour"), Rows: hours})
}

// ---- the head office's goods and handing them down (docs/CHAIN_DESIGN.md §7) ----

func (s *Server) hqItems(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQItems(c, sc)
	reply(c, out, err)
}

// optID reads an optional id path parameter: 0 when the route has none.
func optID(c *gin.Context, name string) (int64, bool) {
	if c.Param(name) == "" {
		return 0, true
	}
	return idParam(c, name)
}

func (s *Server) hqSaveItem(c *gin.Context, sc *app.HQScope) {
	id, ok := optID(c, "id")
	if !ok {
		return
	}
	var in app.HQItemInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.HQSaveItem(c, sc, currentUser(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) hqArchiveItem(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQArchiveItem(c, sc, currentUser(c), id))
}

func (s *Server) hqStopItems(c *gin.Context, sc *app.HQScope) {
	var in struct {
		ItemIDs []int64 `json:"item_ids"`
	}
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQArchiveItems(c, sc, currentUser(c), in.ItemIDs)
	reply(c, out, err)
}

func (s *Server) hqStoreSale(on bool) func(*gin.Context, *app.HQScope) {
	return func(c *gin.Context, sc *app.HQScope) {
		var in app.HQStoreSaleInput
		if !bind(c, &in) {
			return
		}
		out, err := s.App.HQStoreSale(c, sc, currentUser(c), on, in)
		reply(c, out, err)
	}
}

func (s *Server) hqItemsSettings(c *gin.Context, sc *app.HQScope) {
	var in app.HQItemsSettingsInput
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQSaveItemsSettings(c, sc, currentUser(c), in))
}

func (s *Server) hqSaveCategory(c *gin.Context, sc *app.HQScope) {
	id, ok := optID(c, "id")
	if !ok {
		return
	}
	var in app.HQCategoryInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.HQSaveCategory(c, sc, currentUser(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) hqSavePlan(c *gin.Context, sc *app.HQScope) {
	id, ok := optID(c, "id")
	if !ok {
		return
	}
	var in app.HQPlanInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.HQSavePlan(c, sc, currentUser(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) hqDeletePlan(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQDeletePlan(c, sc, currentUser(c), id))
}

func (s *Server) hqSortPlans(c *gin.Context, sc *app.HQScope) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQSortPlans(c, sc, currentUser(c), in.IDs))
}

// the head office's option templates (§7.6), in the shape of the store's
// template routes so the same page serves both

func (s *Server) hqTemplates(c *gin.Context, sc *app.HQScope) {
	l, err := s.App.HQOptionTemplates(c, sc)
	reply(c, gin.H{"templates": l}, err)
}

func (s *Server) hqSaveTemplate(c *gin.Context, sc *app.HQScope) {
	id, ok := optID(c, "id")
	if !ok {
		return
	}
	var in app.OptionTemplateInput
	if !bind(c, &in) {
		return
	}
	id, err := s.App.HQSaveOptionTemplate(c, sc, currentUser(c), id, in)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) hqDeleteTemplate(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQDeleteOptionTemplate(c, sc, currentUser(c), id))
}

func (s *Server) hqSortTemplates(c *gin.Context, sc *app.HQScope) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQReorderOptionTemplates(c, sc, currentUser(c), in.IDs))
}

func (s *Server) hqTemplateItems(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		ItemIDs []int64 `json:"item_ids"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQSetOptionTemplateItems(c, sc, currentUser(c), id, in.ItemIDs))
}

// what the head office's goods and templates take from stock (§7.7), in the
// shape of the store's 用料 routes

func (s *Server) hqTemplateStock(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	s.replyHQTemplateStock(c, sc, id)
}

func (s *Server) replyHQTemplateStock(c *gin.Context, sc *app.HQScope, id int64) {
	v, err := s.App.HQTemplateStock(c, sc, id)
	if err != nil {
		fail(c, err)
		return
	}
	picks, err := s.App.HQStockPicks(c, sc)
	reply(c, gin.H{"choices": v, "items": picks, "enabled": true}, err)
}

func (s *Server) hqSaveTemplateStock(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		Choices []app.TemplateStockChoice `json:"choices"`
	}
	if !bind(c, &in) {
		return
	}
	if err := s.App.HQSaveTemplateStock(c, sc, currentUser(c), id, in.Choices); err != nil {
		fail(c, err)
		return
	}
	s.replyHQTemplateStock(c, sc, id)
}

func (s *Server) hqStockPicks(c *gin.Context, sc *app.HQScope) {
	l, err := s.App.HQStockPicks(c, sc)
	reply(c, gin.H{"items": l}, err)
}

func (s *Server) hqMenuImports(c *gin.Context, sc *app.HQScope) {
	l, err := s.App.HQListMenuImports(c, sc)
	reply(c, gin.H{"imports": l}, err)
}

// hqMenuTemplate sends the head office's sheet; ?with=menu fills in every good.
func (s *Server) hqMenuTemplate(c *gin.Context, sc *app.HQScope) {
	withMenu := c.Query("with") == "menu"
	b, err := s.App.HQMenuTemplate(c, sc, withMenu)
	if err != nil {
		fail(c, err)
		return
	}
	name := "hq-goods-template.xlsx"
	if withMenu {
		name = "hq-goods-" + time.Now().Format("20060102") + ".xlsx"
	}
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Data(200, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b)
}

func (s *Server) hqUploadMenuImport(c *gin.Context, sc *app.HQScope) {
	body, ok := readImportFile(c)
	if !ok {
		return
	}
	id, err := s.App.HQCreateMenuImport(c, sc, currentUser(c), c.Query("filename"), body)
	reply(c, gin.H{"id": id}, err)
}

func (s *Server) hqGetMenuImport(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	m, err := s.App.HQGetMenuImport(c, sc, id)
	reply(c, m, err)
}

func (s *Server) hqApplyMenuImport(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	m, err := s.App.HQApplyMenuImport(c, sc, currentUser(c), id)
	reply(c, m, err)
}

func (s *Server) hqPublishPreview(c *gin.Context, sc *app.HQScope) {
	var in app.HQPublishInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQPublishPreview(c, sc, in)
	reply(c, out, err)
}

func (s *Server) hqPublish(c *gin.Context, sc *app.HQScope) {
	var in app.HQPublishInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQPublish(c, sc, currentUser(c), c.GetHeader("Idempotency-Key"), in)
	reply(c, out, err)
}

func (s *Server) hqPublishes(c *gin.Context, sc *app.HQScope) {
	id, ok := optID(c, "id")
	if !ok {
		return
	}
	out, err := s.App.HQPublishes(c, sc, id)
	if err == nil && id != 0 {
		reply(c, out[0], nil)
		return
	}
	reply(c, gin.H{"publishes": out}, err)
}

func (s *Server) hqCancelPublish(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQCancelPublish(c, sc, currentUser(c), id))
}

// hqRollbackInput is going back to the version before a hand-down, with the
// stores' own prices to override this once.
type hqRollbackInput struct {
	Overrides []app.HQOverride `json:"overrides"`
}

func (s *Server) hqRollbackPreview(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in hqRollbackInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQRollbackPreview(c, sc, currentUser(c), id, in.Overrides)
	reply(c, out, err)
}

func (s *Server) hqRollback(c *gin.Context, sc *app.HQScope) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in hqRollbackInput
	if !bind(c, &in) {
		return
	}
	out, err := s.App.HQRollback(c, sc, currentUser(c), c.GetHeader("Idempotency-Key"), id, in.Overrides)
	reply(c, out, err)
}

func (s *Server) hqMediaStore(c *gin.Context, sc *app.HQScope) (int64, bool) {
	bid, err := s.App.HQMediaStore(c, sc.MerchantID)
	if err != nil {
		fail(c, err)
		return 0, false
	}
	return bid, true
}

func (s *Server) hqUploadImage(c *gin.Context, sc *app.HQScope) {
	if bid, ok := s.hqMediaStore(c, sc); ok {
		s.saveImage(c, bid, uploadActor(c, "staff"))
	}
}

func (s *Server) hqBeginUpload(c *gin.Context, sc *app.HQScope) {
	if bid, ok := s.hqMediaStore(c, sc); ok {
		s.beginUpload(c, bid, uploadActor(c, "staff"))
	}
}

func (s *Server) hqCompleteUpload(c *gin.Context, sc *app.HQScope) {
	if bid, ok := s.hqMediaStore(c, sc); ok {
		actor := uploadActor(c, "staff")
		actor.Branch = bid
		s.completeUpload(c, actor)
	}
}
