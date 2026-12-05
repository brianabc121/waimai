package httpapi

import (
	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// The third batch of services (docs/BOOKING_DESIGN.md §11–§12,
// docs/SERVICE_DESIGN.md §5.12): session cards (次卡, also class packs),
// tips, the performance and commission report and a person's own on the
// staff workbench.

func (s *Server) servicePackRoutes(api, auth *gin.RouterGroup) {
	// the customer's cards at a store ("我的 → 店铺余额 → 次卡")
	api.GET("/customer/store-credits/:bid/packs", func(c *gin.Context) {
		cu, ok := s.me(c)
		if !ok {
			return
		}
		if bid, ok := idParam(c, "bid"); ok {
			l, err := s.App.MyPacks(c, cu.ID, bid)
			reply(c, gin.H{"items": l}, err)
		}
	})

	b := "/merchant/branches/:bid"
	// the cards the store sells (市场营销 → 次卡)
	auth.GET(b+"/pack-plans", s.withBranch(need(app.PermPromo, app.PermStoredTopup, app.PermWalletView), func(c *gin.Context, bid int64) {
		l, err := s.App.PackPlans(c, bid)
		if err != nil {
			reply(c, nil, err)
			return
		}
		info, err := s.App.PacksInfoOf(c, bid)
		reply(c, gin.H{"items": l, "info": info}, err)
	}))
	savePlan := func(c *gin.Context, bid int64) {
		var in app.PackPlanInput
		if !bind(c, &in) {
			return
		}
		var id int64
		if c.Param("id") != "" {
			var ok bool
			if id, ok = idParam(c, "id"); !ok {
				return
			}
		}
		id, err := s.App.SavePackPlan(c, bid, id, in, staffActor(c))
		reply(c, gin.H{"id": id}, err)
	}
	auth.POST(b+"/pack-plans", s.withBranch(pPromo, savePlan))
	auth.PUT(b+"/pack-plans/:id", s.withBranch(pPromo, savePlan))

	// the cards sold: the latest, or a customer's by phone; the number goes
	// in the body, out of the addresses access logs keep (review R37)
	auth.GET(b+"/packs", s.withBranch(need(app.PermStoredTopup, app.PermWalletView), func(c *gin.Context, bid int64) {
		l, err := s.App.BranchPacks(c, bid, "")
		reply(c, gin.H{"items": l}, err)
	}))
	auth.POST(b+"/pack-lookup", s.withBranch(need(app.PermStoredTopup, app.PermWalletView), func(c *gin.Context, bid int64) {
		var in struct {
			Phone string `json:"phone"`
		}
		if bind(c, &in) {
			l, err := s.App.BranchPacks(c, bid, in.Phone)
			reply(c, gin.H{"items": l}, err)
		}
	}))
	// selling one: the customer's code, then the money taken
	auth.POST(b+"/packs", s.withBranch(pStoredTopup, func(c *gin.Context, bid int64) {
		var in app.PackSaleInput
		if !bind(c, &in) {
			return
		}
		r, err := s.App.StartPackSale(c, bid, in, staffActor(c))
		if err == nil && !s.App.OTPDevEcho {
			r.Verify.DevCode = ""
		}
		reply(c, r, err)
	}))
	auth.POST(b+"/packs/:id/confirm", func(c *gin.Context) {
		replayable(c)
		bid, ok := s.branchScopeApproving(c, pStoredTopup, pStoredCashout)
		var in app.PackConfirm
		if !ok || !bind(c, &in) {
			return
		}
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		in.IdemKey = c.GetHeader("Idempotency-Key")
		p, err := s.App.ConfirmPackSale(c, bid, id, in, staffActor(c))
		reply(c, p, err)
	})
	auth.POST(b+"/packs/:id/cancel", s.withBranch(pStoredTopup, func(c *gin.Context, bid int64) {
		if id, ok := idParam(c, "id"); ok {
			reply(c, gin.H{"ok": true}, s.App.CancelPackSale(c, bid, id))
		}
	}))
	// giving one back
	auth.GET(b+"/packs/:id/refund", s.withBranch(need(app.PermStoredCashout, app.PermWalletView), func(c *gin.Context, bid int64) {
		if id, ok := idParam(c, "id"); ok {
			q, err := s.App.QuotePackRefund(c, bid, id, c.DefaultQuery("reason", "customer"))
			reply(c, q, err)
		}
	}))
	auth.POST(b+"/packs/:id/refund", func(c *gin.Context) {
		replayable(c)
		bid, ok := s.branchScopeApproving(c, pStoredCashout, pStoredCashout)
		var in app.PackRefundInput
		if !ok || !bind(c, &in) {
			return
		}
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		in.IdemKey = c.GetHeader("Idempotency-Key")
		q, err := s.App.RefundPack(c, bid, id, in, staffActor(c))
		reply(c, q, err)
	})

	// a tip given back (G8): a step of its own, recorded
	auth.POST(b+"/tips/:tid/refund", s.withBranch(pAftersale, func(c *gin.Context, bid int64) {
		var in struct {
			Note string `json:"note"`
		}
		if !bind(c, &in) {
			return
		}
		if id, ok := idParam(c, "tid"); ok {
			reply(c, gin.H{"ok": true}, s.App.RefundTip(c, bid, id, in.Note, staffActor(c)))
		}
	}))

	// performance and commission (财务 → 业绩提成): the owner sets the rates
	auth.GET(b+"/commission/settings", s.withBranch(pBills, func(c *gin.Context, bid int64) {
		out, err := s.App.CommissionSettingsOf(c, bid)
		reply(c, out, err)
	}))
	auth.PUT(b+"/commission/settings", s.withBranch(pOwner, func(c *gin.Context, bid int64) {
		var in app.CommissionSettings
		if !bind(c, &in) {
			return
		}
		reply(c, gin.H{"ok": true}, s.App.SaveCommissionSettings(c, bid, in, staffActor(c)))
	}))
	auth.GET(b+"/commission", s.withBranch(pBills, s.commissionReport))

	// a person's own on the workbench
	auth.GET("/work/commission", s.limit(s.heavyLimit), func(c *gin.Context) {
		out, err := s.App.MyCommissionOf(c, currentUser(c).ID, c.Query("from"), c.Query("to"))
		reply(c, gin.H{"stores": out}, err)
	})
}

func (s *Server) commissionReport(c *gin.Context, bid int64) {
	from, to := c.Query("from"), c.Query("to")
	r, err := s.App.Commission(c, bid, from, to, 0)
	if err != nil || !wantsXLSX(c) {
		reply(c, r, err)
		return
	}
	w := words(c)
	m := func(v int64) float64 { return float64(v) / 100 }
	loc := zone(r.Timezone)
	sum := [][]any{{w("服务人员", "Person"), w("级别", "Level"), w("服务人次", "Guests"), w("服务数", "Services"), w("指定数", "Asked for"),
		w("服务实收（基数）", "Services (base)"), w("卖商品实收", "Goods sold"), w("卖次卡和储值", "Cards and stored value sold"),
		w("退款扣回", "Taken back"), w("小费（不算提成）", "Tips (no commission)"), w("提成合计", "Commission")}}
	for _, x := range append(r.Rows, &r.Total) {
		name := x.Name
		if x == &r.Total {
			name = w("合计", "Total")
		}
		sum = append(sum, []any{name, x.Level, x.Guests, x.Services, x.Chosen, m(x.Service), m(x.Goods), m(x.Sales), m(x.Back),
			m(x.Tips), m(x.Commission)})
	}
	sum = append(sum, []any{}, []any{w("期间", "Period"), r.From + " ~ " + r.To}, []any{w("货币", "Currency"), r.Currency},
		[]any{w("只出报表，不发钱：按实收（扣掉活动、券、打折、抹零和改实收的分摊），不含税", "A report only, nothing is paid: on what each line really brought in, less tax")})
	kinds := map[string]string{"service": w("服务", "Service"), "goods": w("商品", "Goods"), "pack": w("卖次卡", "Card sold"),
		"stored": w("卖储值", "Stored value sold"), "refund": w("退款扣回", "Refund"), "pack_back": w("退卡扣回", "Card given back"),
		"stored_back": w("撤销充值扣回", "Top-up undone")}
	yes := map[bool]string{true: w("是", "Yes"), false: w("否", "No")}
	det := [][]any{{w("服务人员", "Person"), w("时间", "Time"), w("单号", "Order"), w("种类", "Kind"), w("名称", "Name"), w("分类", "Category"),
		w("指定", "Asked for"), w("净额", "Net"), w("税", "Tax"), w("抹零/改实收分摊", "Round-off share"), w("基数", "Base"),
		w("比例 %", "Rate %"), w("提成", "Commission")}}
	for _, x := range r.Rows {
		for _, l := range x.Lines {
			var chosen any
			if l.Kind == "service" || l.Kind == "refund" {
				chosen = yes[l.Chosen]
			}
			det = append(det, []any{x.Name, stamp(&l.At, loc), l.PublicNo, kinds[l.Kind], l.Name, l.Category, chosen, m(l.Net), m(l.Tax),
				m(l.RoundShare), m(l.Base), float64(l.RateBP) / 100, m(l.Amount)})
		}
	}
	sendXLSX(c, "commission_"+from+"_"+to, xlsx.Sheet{Name: w("业绩提成", "Commission"), Rows: sum},
		xlsx.Sheet{Name: w("明细", "Lines"), Rows: det})
}
