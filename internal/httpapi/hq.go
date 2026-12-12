package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// The head office of a chain (docs/CHAIN_DESIGN.md §5, §18.2): /hq/:mid/…,
// for the merchant's head office people; the platform looks, read only.
func (s *Server) hqRoutes(auth *gin.RouterGroup) {
	auth.GET("/hq/:mid/overview", s.withHQ("", s.hqOverview))
	auth.GET("/hq/:mid/stores", s.withHQ("", s.hqStores))
	auth.POST("/hq/:mid/stores", s.withHQ(app.PermHQOpen, s.hqOpenStore))
	auth.GET("/hq/:mid/stores/:bid/copy", s.withHQ(app.PermHQOpen, s.hqCopyPreview))
	auth.GET("/hq/:mid/people", s.withHQ(app.PermHQOpen, s.hqPeople))
	auth.GET("/hq/:mid/stores/:bid/close", s.withHQ(app.PermHQOpen, s.hqCloseCheck))
	auth.POST("/hq/:mid/stores/:bid/close", s.withHQ(app.PermHQOpen, s.hqCloseStore))
	auth.POST("/hq/:mid/groups", s.withHQ(app.PermHQStores, s.hqSaveGroup))
	auth.PUT("/hq/:mid/groups/:gid", s.withHQ(app.PermHQStores, s.hqSaveGroup))
	auth.DELETE("/hq/:mid/groups/:gid", s.withHQ(app.PermHQStores, s.hqDeleteGroup))
	auth.GET("/hq/:mid/staff", s.withHQ(app.PermHQStaff, s.hqStaff))
	auth.POST("/hq/:mid/staff", s.withHQ(app.PermHQStaff, s.hqAddStaff))
	auth.POST("/hq/:mid/staff/:uid/stores", s.withHQ(app.PermHQStaff, s.hqAddStaff))
	auth.GET("/hq/:mid/perms", s.withHQ(app.PermHQPerms, s.hqPerms))
	auth.PUT("/hq/:mid/perms", s.withHQ(app.PermHQPerms, s.hqPushPerms))
	auth.GET("/hq/:mid/finance", s.withHQ(app.PermHQFinance, s.hqFinance))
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
		mid, ok := idParam(c, "mid")
		if !ok {
			return
		}
		u := currentUser(c)
		sc, err := s.App.HQScopeFor(c, u, mid)
		if err != nil {
			fail(c, err)
			return
		}
		if sc.ReadOnly && c.Request.Method != http.MethodGet {
			fail(c, app.Err(http.StatusForbidden, "READ_ONLY", "the platform view of a head office is read-only"))
			return
		}
		if !sc.ReadOnly && u.Entry == app.EntryWork {
			fail(c, app.Err(http.StatusForbidden, "WORK_SESSION", "sign in to the back office for this"))
			return
		}
		switch {
		case perm == "":
		case perm == hqBoss:
			if sc.Role != app.HQBoss {
				fail(c, app.Err(http.StatusForbidden, "BOSS_ONLY", "only the boss can do this"))
				return
			}
		case !sc.Can(perm):
			fail(c, app.Err(http.StatusForbidden, "FORBIDDEN", "your head office role cannot do this"))
			return
		}
		h(c, sc)
	}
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
func (s *Server) hqFinance(c *gin.Context, sc *app.HQScope) {
	group, _ := strconv.ParseInt(c.Query("group"), 10, 64)
	var picked []int64
	for _, x := range strings.Split(c.Query("stores"), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil && id > 0 {
			picked = append(picked, id)
		}
	}
	from, to := c.Query("from"), c.Query("to")
	out, err := s.App.HQFinanceOf(c, sc, group, picked, from, to)
	if err != nil || !wantsXLSX(c) {
		reply(c, out, err)
		return
	}
	w := words(c)
	m := func(v int64) float64 { return float64(v) / 100 }
	head := []any{w("门店", "Store"), w("币种", "Currency"), w("单数", "Orders"), w("收款合计", "Takings"), w("退款", "Refunds"),
		w("净收", "Net"), w("优惠", "Discounts"), w("储值收进", "Stored value in"), w("储值用掉", "Stored value spent"),
		w("平台佣金", "Platform commission"), w("账单完成单数", "Bill: completed"), w("商品原价", "Goods at full price"),
		w("店铺优惠", "Store discounts"), w("平台优惠", "Platform discounts"), w("顾客实付", "Customers paid"), w("实收", "Received")}
	line := func(name, cur string, r app.HQFinRecon, b app.HQFinBill) []any {
		return []any{name, cur, r.Count, m(r.Total), m(r.Refunds), m(r.Net), m(r.Discounts), m(r.StoredIn), m(r.StoredSpent),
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
