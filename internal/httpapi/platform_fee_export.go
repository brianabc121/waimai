package httpapi

import (
	"fmt"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/xlsx"
)

// The platform fee's lists as Excel (docs/PLATFORM_FEE_DESIGN.md §4.6, §4.12,
// §13.4): the lines of the book, its months, the payments, and the
// platform's list of what the merchants owe, each with ?format=xlsx on the
// address the page reads. The file holds what the page shows: every amount
// is the one the server gave the page (FW10), in the units of the currency.

// feeFileLines is how many lines a file holds at most: the newest.
const feeFileLines = 20000

// feeWords are the names the files share with the pages.
type feeWords struct {
	w              func(zh, en string) string
	kind, source   map[string]string
	order, payment map[string]string
}

func feeWordsOf(c *gin.Context) feeWords {
	w := words(c)
	return feeWords{w: w,
		kind: map[string]string{"fee_charge": w("订单服务费", "Order fee"), "fee_return": w("退款退回", "Given back on a refund"),
			"fee_pay": w("付款", "Payment"), "fee_pay_revoke": w("付款被平台撤销", "Payment taken back by the platform"),
			"fee_offset":        w("商家余额充值", "Paid in out of the merchant's balance"),
			"fee_offset_revoke": w("商家余额充值被平台撤销", "Payment out of the balance taken back by the platform"), "fee_waive": w("平台减免", "Taken off by the platform"),
			"fee_adjust": w("平台更正", "Corrected by the platform"), "fee_refund": w("预存退回", "Paid-ahead money paid back")},
		source: map[string]string{"mall": w("商城单", "Mall order"), "web": w("店铺链接单", "Store-link order"), "dine_in": w("堂食", "Dine-in"),
			"staff": w("店员下的单", "Entered by staff"), "walk_in": w("直接到店的服务单", "Walk-in service order"),
			"platform": w("外卖平台单", "Delivery-app order")},
		order: map[string]string{"goods": w("商品订单", "Goods order"), "service": w("服务订单", "Service order"), "parcel": w("集运单", "Parcel order")},
		payment: map[string]string{"submitted": w("等平台确认", "Waiting for the platform"), "confirmed": w("已确认", "Confirmed"),
			"rejected": w("被退回", "Sent back"), "withdrawn": w("已撤回", "Withdrawn"), "revoked": w("确认后被撤销", "Confirmed, then taken back")},
	}
}

// feeRate writes 500 as 5%, 50 as 0.5%.
func feeRate(bp int) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d%%", bp/100)
	}
	if bp%10 == 0 {
		return fmt.Sprintf("%.1f%%", float64(bp)/100)
	}
	return fmt.Sprintf("%.2f%%", float64(bp)/100)
}

// allFeeLines reads the lines a page at a time, the newest first, up to
// feeFileLines.
func allFeeLines(read func(app.FeeLineFilter) (*app.FeeLineList, error), f app.FeeLineFilter) ([]app.FeeLine, error) {
	var out []app.FeeLine
	f.Limit, f.Before = 1000, 0
	for len(out) < feeFileLines {
		l, err := read(f)
		if err != nil {
			return nil, err
		}
		out = append(out, l.Lines...)
		if !l.More || len(l.Lines) == 0 {
			break
		}
		f.Before = l.Lines[len(l.Lines)-1].ID
	}
	return out, nil
}

// sendFeeLines sends the lines as a file. stores: with the store each fee
// was booked at (the head office, the platform); merchants: with the
// merchant (the platform).
func sendFeeLines(c *gin.Context, lines []app.FeeLine, tz string, stores, merchants bool) {
	fw := feeWordsOf(c)
	w, loc := fw.w, zone(tz)
	head := []any{w("时间", "Time")}
	if merchants {
		head = append(head, w("商户号", "Merchant no."), w("商户", "Merchant"))
	}
	if stores {
		head = append(head, w("门店", "Store"))
	}
	head = append(head, w("种类", "Kind"), w("订单编号", "Order ID"), w("店内单号", "Store order no."), w("订单种类", "Order kind"),
		w("下单来源", "Placed at"), w("计费金额", "Charged on"), w("费率", "Rate"), w("金额（正数是欠的变多）", "Amount (above 0: owes more)"),
		w("之后欠", "Owed after"), w("货币", "Currency"), w("原因", "Reason"))
	rows := [][]any{head}
	for i := range lines {
		l := &lines[i]
		row := []any{stamp(&l.At, loc)}
		if merchants {
			row = append(row, fmt.Sprintf("M-%d", l.MerchantID), l.MerchantName)
		}
		if stores {
			row = append(row, l.BranchName)
		}
		if l.OrderID != 0 {
			row = append(row, fw.kind[l.Kind], l.PublicNo, l.OrderNo, fw.order[l.OrderKind], fw.source[l.Source], money(l.Base), feeRate(l.RateBP))
		} else {
			row = append(row, fw.kind[l.Kind], nil, nil, nil, nil, nil, nil)
		}
		rows = append(rows, append(row, money(l.Amount), money(l.DueAfter), l.Currency, l.Note))
	}
	sendXLSX(c, "platform_fee_lines_"+time.Now().In(loc).Format("20060102"), xlsx.Sheet{Name: w("服务费明细", "Fee lines"), Rows: rows})
}

// sendFeeStatements sends the months as a file: one row a month, the fees
// charged by where the orders were placed after it.
func sendFeeStatements(c *gin.Context, sts []app.FeeStatement) {
	fw := feeWordsOf(c)
	w := fw.w
	sources := []string{"mall", "web", "dine_in", "staff", "walk_in", "platform"}
	head := []any{w("月份", "Month"), w("货币", "Currency"), w("月初欠", "Owed at the start"), w("本月记的", "Charged"),
		w("退款退回", "Given back"), w("付款", "Paid"), w("商家余额充值", "Paid in out of the balance"), w("平台减免", "Taken off"),
		w("平台更正", "Corrected"), w("月底欠", "Owed at the end"), w("说明", "Note")}
	for _, s := range sources {
		head = append(head, fw.source[s]+w(" 单数", ": orders"), fw.source[s]+w(" 服务费", ": fees"))
	}
	rows := [][]any{head}
	for i := range sts {
		s := &sts[i]
		var note any
		if s.Open {
			note = w("本月还没结束", "Month not over yet")
		}
		row := []any{s.Month, s.Currency, money(s.Opening), money(s.Charged), money(s.Returned), money(s.Paid), money(s.Offset),
			money(s.Waived), money(s.Adjusted), money(s.Closing), note}
		for _, src := range sources {
			var n, fee any
			for _, x := range s.Sources {
				if x.Source == src {
					n, fee = x.Orders, money(x.Fee)
				}
			}
			row = append(row, n, fee)
		}
		rows = append(rows, row)
	}
	sendXLSX(c, "platform_fee_statements", xlsx.Sheet{Name: w("月账单", "Statements"), Rows: rows})
}

// sendFeePayments sends payments as a file. platform: with the merchant and
// who decided.
func sendFeePayments(c *gin.Context, ps []*app.FeePayment, tz string, platform bool) {
	fw := feeWordsOf(c)
	w, loc := fw.w, zone(tz)
	head := []any{w("提交时间", "Sent in")}
	if platform {
		head = append(head, w("商户号", "Merchant no."), w("商户", "Merchant"))
	}
	head = append(head, w("门店", "Store"), w("状态", "Status"), w("货币", "Currency"), w("金额", "Amount"),
		w("平台确认到账", "Confirmed by the platform"), w("提交时欠", "Owed when sent in"), w("收款方式", "Paid into"),
		w("转账时间", "Transferred"), w("流水号后几位", "End of the reference"), w("谁提交的", "Sent in by"), w("备注", "Note"),
		w("处理时间", "Decided"), w("平台写的原因", "The platform's reason"), w("撤销时间", "Taken back"), w("撤销原因", "Why taken back"))
	if platform {
		head = append(head, w("处理人", "Decided by"))
	}
	rows := [][]any{head}
	for _, p := range ps {
		row := []any{stamp(&p.CreatedAt, loc)}
		if platform {
			row = append(row, fmt.Sprintf("M-%d", p.MerchantID), p.MerchantName)
		}
		by := p.By
		if p.Source == "platform" {
			by = w("平台记的收款", "Receipt written by the platform")
		}
		var confirmed any
		if p.Confirmed != nil {
			confirmed = money(*p.Confirmed)
		}
		row = append(row, p.BranchName, fw.payment[p.Status], p.Currency, money(p.Amount), confirmed, money(p.DueThen), p.Method,
			stamp(p.PaidAt, loc), p.RefTail, by, p.Note, stamp(p.DecidedAt, loc), p.DecideNote, stamp(p.RevokedAt, loc), p.RevokeNote)
		if platform {
			row = append(row, p.DecidedBy)
		}
		rows = append(rows, row)
	}
	sendXLSX(c, "platform_fee_payments_"+time.Now().In(loc).Format("20060102"), xlsx.Sheet{Name: w("付款记录", "Payments"), Rows: rows})
}

// allFeePayments reads the payments a page at a time, the newest first, up
// to feeFileLines.
func allFeePayments(read func(before int64) (*app.FeePaymentList, error)) ([]*app.FeePayment, error) {
	var out []*app.FeePayment
	var before int64
	for len(out) < feeFileLines {
		l, err := read(before)
		if err != nil {
			return nil, err
		}
		out = append(out, l.Payments...)
		if !l.More || len(l.Payments) == 0 {
			break
		}
		before = l.Payments[len(l.Payments)-1].ID
	}
	return out, nil
}

// sendAdminFees sends the platform's 商户欠费 list as a file: a row a
// merchant and currency as the page lists them, and the sums by currency.
func sendAdminFees(c *gin.Context, board *app.AdminFeeBoard) {
	w := words(c)
	yes := func(b bool) any {
		if b {
			return w("是", "Yes")
		}
		return nil
	}
	rows := [][]any{{w("商户号", "Merchant no."), w("商户", "Merchant"), w("门店数", "Stores"), w("国家", "Country"), w("货币", "Currency"),
		w("欠（负数是预存）", "Owes (below 0: paid ahead)"), w("上限", "Limit"), w("状态", "Status"), w("平台放行到", "Let through until"),
		w("最早一笔欠费", "Oldest unpaid fee"), w("本月服务费", "Fees this month"), w("商城单数", "Mall orders"), w("商城单服务费", "Mall fees"),
		w("店铺链接单数", "Store-link orders"), w("店铺链接单服务费", "Store-link fees"), w("其他服务费", "Other fees"),
		w("商户自己的费率", "A rate of its own"), w("商户自己的上限", "A limit of its own"), w("已删除", "Deleted")}}
	for i := range board.Rows {
		r := &board.Rows[i]
		var limit any
		if r.Limit != nil {
			limit = money(*r.Limit)
		}
		status := w("正常", "In use")
		switch {
		case r.Locked && r.PassUntil != nil:
			status = w("已停用，平台放行中", "Stopped, let through by the platform")
		case r.Locked:
			status = w("已停用", "Stopped")
		case r.Level == 2:
			status = w("第二次提醒", "Second reminder")
		case r.Level == 1:
			status = w("第一次提醒", "First reminder")
		}
		rows = append(rows, []any{fmt.Sprintf("M-%d", r.MerchantID), r.MerchantName, r.Stores, r.Country, r.Currency, money(r.Due), limit, status,
			stamp(r.PassUntil, time.UTC), stamp(r.OldestAt, time.UTC), money(r.MonthFee), r.MallOrders, money(r.MallFee), r.WebOrders,
			money(r.WebFee), money(r.OtherFee), yes(r.OwnRate), yes(r.OwnLimit), yes(r.Deleted)})
	}
	sums := [][]any{{w("货币", "Currency"), w("商户数", "Merchants"), w("本月服务费", "Fees this month"), w("商户欠的", "Owed by merchants"),
		w("商户预存的", "Paid ahead by merchants")}}
	for _, t := range board.Totals {
		sums = append(sums, []any{t.Currency, t.Merchants, money(t.MonthFee), money(t.Owed), money(t.Prepaid)})
	}
	sendXLSX(c, "platform_fee_merchants_"+time.Now().UTC().Format("20060102"),
		xlsx.Sheet{Name: w("商户欠费", "Merchants"), Rows: rows}, xlsx.Sheet{Name: w("合计（时间按 UTC）", "Sums (times in UTC)"), Rows: sums})
}

// sendFeeSources sends the platform's 来源占比 list as a file.
func sendFeeSources(c *gin.Context, b *app.FeeSourceBoard) {
	w := words(c)
	pct := func(p *int) any {
		if p == nil {
			return nil
		}
		return fmt.Sprintf("%d%%", *p)
	}
	head := []any{w("商户号", "Merchant no."), w("商户", "Merchant"), w("门店数", "Stores"), w("货币", "Currency"), w("要看一下", "Look at it"),
		w("商城单占比下降（百分点）", "Mall share fell by (points)")}
	for _, when := range []string{fmt.Sprintf(w("近 %d 天", "Last %d days"), b.Days), fmt.Sprintf(w("再往前 %d 天", "The %d days before"), b.Days)} {
		head = append(head, when+w("：商城单", ": mall orders"), when+w("：商城单金额", ": mall orders' total"), when+w("：店铺链接单", ": store-link orders"),
			when+w("：店铺链接单金额", ": store-link orders' total"), when+w("：店里自己下的单", ": entered by the store"), when+w("：外卖平台单", ": delivery-app orders"),
			when+w("：商城单占比", ": mall share"))
	}
	rows := [][]any{head}
	for i := range b.Rows {
		r := &b.Rows[i]
		var watch, drop any
		if r.Watch {
			watch = w("是", "Yes")
		}
		if r.Drop != nil {
			drop = *r.Drop
		}
		row := []any{fmt.Sprintf("M-%d", r.MerchantID), r.MerchantName, r.Stores, r.Currency, watch, drop}
		for _, n := range []app.FeeSourceCount{r.Now, r.Before} {
			row = append(row, n.Mall, money(n.MallAmount), n.Web, money(n.WebAmount), n.Own, n.Apps, pct(n.MallShare))
		}
		rows = append(rows, row)
	}
	sendXLSX(c, fmt.Sprintf("platform_fee_sources_%dd_%s", b.Days, time.Now().UTC().Format("20060102")), xlsx.Sheet{Name: w("来源占比", "Order sources"), Rows: rows})
}
