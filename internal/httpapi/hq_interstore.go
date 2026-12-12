package httpapi

import (
	"fmt"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// 店间往来 (docs/CHAIN_DESIGN.md §9.3, §24.19): the report, its Excel, and
// the mark of a month settled.
func (s *Server) hqInterStoreRoutes(auth *gin.RouterGroup) {
	auth.GET("/hq/:mid/interstore", s.withHQ(app.PermHQFinance, s.hqInterStore))
	auth.POST("/hq/:mid/interstore/settled", s.withHQ(app.PermHQFinance, s.hqSettleInterStore))
}

func (s *Server) hqInterStore(c *gin.Context, sc *app.HQScope) {
	out, err := s.App.HQInterStoreOf(c, sc, c.Query("currency"), c.Query("from"), c.Query("to"))
	if err != nil || !wantsXLSX(c) {
		reply(c, out, err)
		return
	}
	w := words(c)
	m := func(v int64) float64 { return float64(v) / 100 }
	rows := [][]any{{w("门店", "Store"), w("本店收进的", "Taken in here"), w("本店用掉的", "Used here"), w("本店退出去的", "Paid out here"),
		w("分给本店的扣回", "Clawback shared to it"), w("往来", "Net"), ""}}
	for _, st := range out.Stores {
		name := st.Name
		if st.Closed {
			name += w("（已关）", " (closed)")
		}
		say := ""
		switch {
		case st.Net > 0:
			say = w("别的店欠本店", "the other stores owe it")
		case st.Net < 0:
			say = w("替别的店拿着", "holds it for the other stores")
		}
		rows = append(rows, []any{name, m(st.In), m(st.Used), m(st.Out), m(st.Clawback), m(st.Net), say})
	}
	if !out.Partial {
		rows = append(rows, []any{w("门店合计", "The stores together"), m(out.Sum.In), m(out.Sum.Used), m(out.Sum.Out), m(out.Sum.Clawback),
			m(out.Sum.Net), ""},
			[]any{},
			[]any{w("顾客手里还有的（本金 + 退款余额）期初", "Customers hold (principal + refund balance) at the start"), m(out.HeldFrom)},
			[]any{w("期末", "At the end"), m(out.HeldTo)},
			[]any{w("本期多了", "More in the period"), m(out.HeldTo - out.HeldFrom)},
			[]any{w("门店往来 + 顾客手里多的", "The stores' net + what customers came to hold"), m(out.Sum.Net + out.HeldTo - out.HeldFrom)})
	}
	name := fmt.Sprintf("hq_interstore_%s_%s_%s", out.Currency, out.From, out.To)
	sendXLSX(c, name, xlsx.Sheet{Name: w("店间往来", "Between stores"), Rows: rows})
}

func (s *Server) hqSettleInterStore(c *gin.Context, sc *app.HQScope) {
	var in struct {
		Currency string `json:"currency"`
		Month    string `json:"month"`
		Settled  bool   `json:"settled"`
	}
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.HQSettleInterStore(c, sc, currentUser(c), in.Currency, in.Month, in.Settled))
}
