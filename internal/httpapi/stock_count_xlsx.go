package httpapi

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// A count (盘点单 PD-) downloads as Excel with ?format=xlsx (brian asked
// on 2026-12-13; docs/INVENTORY_DESIGN.md 27.17): its lines as the count
// page shows them to who asks. The books, differences and the line show
// only when the count page shows them (a blind count being counted shows
// what was written, no book); amounts only to who may see costs. Headers
// in Chinese for ?lang=zh / zh-Hant, English otherwise.
func (s *Server) countXLSX(c *gin.Context, bid int64, v *app.StockCount) {
	b, err := s.App.BranchByID(c, bid)
	if err != nil {
		fail(c, err)
		return
	}
	w, loc := words(c), zone(b.Timezone)
	status := map[string]string{"counting": w("盘点中", "Counting"), "submitted": w("待确认", "To check"),
		"posted": w("已生效", "Taken"), "voided": w("已作废", "Dropped")}
	blind := w("不是盲盘", "Not blind")
	if v.Blind {
		blind = w("盲盘", "Blind")
	}
	// the first row is the header (bold, kept in view); what the count is
	// goes under the lines
	info := [][]any{
		{w("盘点单", "Count"), v.No, v.Name},
		{w("门店", "Store"), b.Name},
		{w("状态", "Status"), status[v.Status], blind},
		{w("开始", "Begun"), stamp(&v.CreatedAt, loc), v.By},
		{w("交上", "Handed in"), stamp(v.SubmittedAt, loc)},
		{w("生效", "Taken"), stamp(v.PostedAt, loc)},
		{w("已盘", "Counted"), v.Counted, w("共", "of"), len(v.Lines)},
	}
	amounts := v.Loss != nil || anyAmount(v.Lines)
	parts := false
	for _, l := range v.Lines {
		parts = parts || len(l.Parts) > 0
	}
	head := []any{w("位置", "Place"), w("库存品", "Stock item"), w("单位", "Unit"), w("写的", "Written"), w("实盘", "Counted")}
	if parts {
		head = append(head, w("各处", "In each place"))
	}
	// 27.18: what there should have been = book + not made − wastes waiting
	if v.SeeBook {
		head = append(head, w("写下时账面", "Book then"), w("已下单没出餐", "Ordered, not made"), w("其中在做", "Of it, being made"),
			w("待批报损", "Waste waiting"), w("差", "Off by"), w("差 %", "Off by, %"), w("超线", "Past the line"), w("第一次", "First count"))
	}
	if amounts {
		head = append(head, w("金额", "Amount"))
	}
	head = append(head, w("谁盘的", "Counted by"), w("几点盘的", "Counted at"), w("备注", "Note"))
	rows := [][]any{head}
	place := w("其他", "Elsewhere")
	for _, l := range v.Lines {
		p := l.Place
		if p == "" {
			p = place
		}
		row := []any{p, l.Name, l.Unit, l.Typed, qtyOrNil(l.Qty)}
		if parts {
			var each []string
			for _, x := range l.Parts {
				n := w("没数", "not counted")
				if x.Qty != nil {
					n = strconv.FormatFloat(qtyOf(*x.Qty), 'f', -1, 64)
					if x.Typed != "" {
						n = x.Typed
					}
				}
				each = append(each, x.Place+" "+n)
			}
			row = append(row, strings.Join(each, " + "))
		}
		if v.SeeBook {
			over := ""
			if l.Over {
				over = w("超线", "Past")
			}
			var pct any
			if l.Pct != nil {
				pct = float64(*l.Pct) / 10
			}
			row = append(row, qtyOrNil(l.Book), qtyOrNil(l.Pending), qtyOrNil(l.Making), qtyOrNil(l.Waiting), qtyOrNil(l.Diff), pct, over,
				qtyOrNil(l.FirstQty))
		}
		if amounts {
			row = append(row, amountOrNil(l.Amount))
		}
		note := ""
		switch {
		case l.Overtaken != "" && v.Status == "counting":
			note = w(l.Overtaken+" 刚盘过这一样，再数一次", l.Overtaken+" has just counted this: count it again")
		case l.Overtaken != "":
			note = w("已被 "+l.Overtaken+" 盘过，这一行不改账面", "Counted first by "+l.Overtaken+": this line changes nothing")
		case l.Recount && l.Qty == nil:
			note = w("要复盘", "To count again")
		case l.Recount:
			note = w("复盘", "Counted again")
		}
		// written with no network (G3)
		if l.WrittenAt != nil {
			at := fmt.Sprint(stamp(l.WrittenAt, loc))
			off := w("没网时 "+at+" 写的，按那一刻的账面", "Written with no network at "+at+": the book of then")
			if l.Late {
				off = w("没网时 "+at+" 写的，过了 24 小时才交上，按交上那一刻的账面",
					"Written with no network at "+at+", in a day later: the book of when it came in")
			}
			note = strings.TrimPrefix(note+"；"+off, "；")
		}
		row = append(row, l.CountedBy, stamp(l.CountedAt, loc), note)
		rows = append(rows, row)
	}
	if v.Loss != nil && v.Gain != nil {
		rows = append(rows, []any{}, []any{w("合计盘亏", "Loss in all"), money(*v.Loss)}, []any{w("合计盘盈", "Gain in all"), money(*v.Gain)})
	}
	rows = append(append(rows, []any{}), info...)
	sendXLSX(c, "count-"+v.No, xlsx.Sheet{Name: v.No, Rows: rows})
}

func qtyOrNil(p *int64) any {
	if p == nil {
		return nil
	}
	return qtyOf(*p)
}

func anyAmount(ls []app.StockCountLine) bool {
	for _, l := range ls {
		if l.Amount != nil {
			return true
		}
	}
	return false
}
