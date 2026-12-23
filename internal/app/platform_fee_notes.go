package app

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the platform tells a merchant about its fees
// (docs/PLATFORM_FEE_DESIGN.md §4.8, the lines of the second batch): a
// payment confirmed, sent back or taken back; the month's statement; a
// higher rate to come. Each goes to the platform messages of every store
// of the merchant, in Chinese and English as the platform's other notes.
// A note that cannot be sent is logged and never undoes what it tells of.

// feeNote writes to every store of a merchant that is not deleted.
func (a *App) feeNote(ctx context.Context, merchantID int64, text string) int {
	var stores []int64
	if err := pgxCollectInt64(ctx, a.DB, &stores, `SELECT id FROM branches WHERE merchant_id = $1 AND deleted_at IS NULL ORDER BY id`,
		merchantID); err != nil {
		log.Printf("platform fee: note to merchant %d: %v", merchantID, err)
		return 0
	}
	sent := 0
	for _, id := range stores {
		if err := a.sendPlatformNote(ctx, id, text); err != nil {
			log.Printf("platform fee: note to store %d: %v", id, err)
			continue
		}
		sent++
	}
	return sent
}

// feeDueText says what a merchant owes, or has paid ahead.
func feeDueText(due int64, currency string) (zh, en string) {
	if due < 0 {
		return "预存还有 " + fmtMoney(-due, currency), "paid ahead: " + fmtMoney(-due, currency)
	}
	return "现在欠平台 " + fmtMoney(due, currency), "owed to the platform now: " + fmtMoney(due, currency)
}

// feePayNote tells the merchant what became of a payment.
func (a *App) feePayNote(ctx context.Context, p *FeePayment) {
	var due int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'fee_due'
		AND w.currency = $2), 0)`, p.MerchantID, p.Currency).Scan(&due); err != nil {
		log.Printf("platform fee: note of payment %d: %v", p.ID, err)
		return
	}
	dz, de := feeDueText(due, p.Currency)
	var zh, en string
	switch p.Status {
	case "confirmed":
		x := p.Amount
		if p.Confirmed != nil {
			x = *p.Confirmed
		}
		zh = fmt.Sprintf("【平台服务费】平台已确认收到付款 %s，%s。", fmtMoney(x, p.Currency), dz)
		en = fmt.Sprintf("[Platform service fee] The platform confirmed your payment of %s; %s.", fmtMoney(x, p.Currency), de)
		if p.Source == "merchant" && x != p.Amount {
			zh = fmt.Sprintf("【平台服务费】平台已确认收到付款 %s（提交的是 %s：%s），%s。", fmtMoney(x, p.Currency),
				fmtMoney(p.Amount, p.Currency), p.DecideNote, dz)
			en = fmt.Sprintf("[Platform service fee] The platform confirmed a payment of %s (you sent in %s: %s); %s.",
				fmtMoney(x, p.Currency), fmtMoney(p.Amount, p.Currency), p.DecideNote, de)
		}
	case "rejected":
		zh = fmt.Sprintf("【平台服务费】提交的付款 %s 被退回：%s。请在“财务 → 平台服务费”核对后重新提交。%s。", fmtMoney(p.Amount, p.Currency),
			p.DecideNote, dz)
		en = fmt.Sprintf("[Platform service fee] Your payment of %s was sent back: %s. Check it in Finance → Platform service fee and send it again; %s.",
			fmtMoney(p.Amount, p.Currency), p.DecideNote, de)
	case "revoked":
		x := p.Amount
		if p.Confirmed != nil {
			x = *p.Confirmed
		}
		zh = fmt.Sprintf("【平台服务费】之前确认的付款 %s 已撤销：%s。%s。", fmtMoney(x, p.Currency), p.RevokeNote, dz)
		en = fmt.Sprintf("[Platform service fee] The payment of %s confirmed before was taken back: %s; %s.", fmtMoney(x, p.Currency),
			p.RevokeNote, de)
	default:
		return
	}
	a.feeNote(ctx, p.MerchantID, zh+"\n"+en)
}

// FeeNotes is the worker's task for the platform's fees: last month's
// statements and the rates that go up, told to the merchants.
func (a *App) FeeNotes(ctx context.Context) (int, error) {
	n, err := a.FeeStatementNotes(ctx)
	if err != nil {
		return n, err
	}
	m, err := a.FeeRateNotes(ctx)
	return n + m, err
}

// FeeStatementNotes tells every merchant whose fee book moved last month,
// or that still owes, that the month's statement is there (§4.5): once a
// book and month, from the first day of the next month by the book's
// calendar. It answers how many books were told.
func (a *App) FeeStatementNotes(ctx context.Context) (int, error) {
	return a.feeStatementNotesAt(ctx, time.Now(), 0)
}

// feeStatementNotesAt is FeeStatementNotes at a moment, for every merchant
// (only 0) or one.
func (a *App) feeStatementNotesAt(ctx context.Context, now time.Time, only int64) (int, error) {
	type book struct {
		merchant int64
		currency string
		month    time.Time
	}
	var books []book
	// last month in each book's own calendar: it moved then, or closed owing
	err := rowsEach(ctx, a.DB, `SELECT k.merchant_id, k.currency, k.month FROM (
			SELECT w.merchant_id, w.currency, w.id, w.balance,
				(date_trunc('month', $1::timestamptz AT TIME ZONE z.tz) - interval '1 month')::date AS month, z.tz
			FROM wallet_accounts w CROSS JOIN LATERAL (SELECT COALESCE(wallet_book_tz(-w.merchant_id), 'UTC') AS tz) z
			WHERE w.kind = 'fee_due' AND ($2::bigint = 0 OR w.merchant_id = $2)) k
		WHERE (k.balance <> 0 OR EXISTS (SELECT 1 FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id
				WHERE p.account_id = k.id AND j.created_at >= (k.month::timestamp AT TIME ZONE k.tz)
					AND j.created_at < ((k.month + interval '1 month')::timestamp AT TIME ZONE k.tz)))
			AND NOT EXISTS (SELECT 1 FROM fee_statement_notes n WHERE n.merchant_id = k.merchant_id AND n.currency = k.currency
				AND n.month = k.month)
		ORDER BY 1, 2`, []any{now, only}, func(r pgx.Rows) error {
		var b book
		if err := r.Scan(&b.merchant, &b.currency, &b.month); err != nil {
			return err
		}
		books = append(books, b)
		return nil
	})
	if err != nil {
		return 0, err
	}
	told := 0
	for _, b := range books {
		month := b.month.Format("2006-01")
		sts, err := a.feeStatements(ctx, b.merchant, b.currency)
		if err != nil {
			return told, err
		}
		var st *FeeStatement
		for i := range sts {
			if sts[i].Month == month {
				st = &sts[i]
			}
		}
		if st == nil {
			// nothing moved that month: it closed with what it opened with
			var bal int64
			for i := len(sts) - 1; i >= 0; i-- {
				if sts[i].Month < month {
					bal = sts[i].Closing
				}
			}
			if bal == 0 {
				// owes now, but not at the end of that month: next month's statement says so
				if _, err := a.DB.Exec(ctx, `INSERT INTO fee_statement_notes (merchant_id, currency, month) VALUES ($1,$2,$3)
					ON CONFLICT DO NOTHING`, b.merchant, b.currency, b.month); err != nil {
					return told, err
				}
				continue
			}
			st = &FeeStatement{Month: month, Currency: b.currency, Opening: bal, Closing: bal}
		}
		// mark first: two workers do not both send it
		tag, err := a.DB.Exec(ctx, `INSERT INTO fee_statement_notes (merchant_id, currency, month) VALUES ($1,$2,$3)
			ON CONFLICT DO NOTHING`, b.merchant, b.currency, b.month)
		if err != nil {
			return told, err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		if a.feeNote(ctx, b.merchant, feeStatementText(st)) > 0 {
			told++
		}
	}
	return told, nil
}

// feeStatementText is the note of a month's statement.
func feeStatementText(s *FeeStatement) string {
	m := func(v int64) string { return fmtMoney(v, s.Currency) }
	zh := []string{fmt.Sprintf("【平台服务费】%s 月账单：本月记 %s", s.Month, m(s.Charged))}
	en := []string{fmt.Sprintf("[Platform service fee] Statement of %s: charged %s", s.Month, m(s.Charged))}
	add := func(v int64, z, e string) {
		if v != 0 {
			zh, en = append(zh, z+" "+m(v)), append(en, e+" "+m(v))
		}
	}
	add(s.Returned, "退回", "given back")
	add(s.Paid, "付款", "paid")
	add(s.Offset, "平台券月结款抵扣", "set against coupon statements")
	add(s.Waived, "减免", "taken off")
	add(s.Adjusted, "更正", "corrected")
	dz, de := "月底欠平台 "+m(s.Closing), "owed at the end of the month: "+m(s.Closing)
	if s.Closing < 0 {
		dz, de = "月底预存还有 "+m(-s.Closing), "paid ahead at the end of the month: "+m(-s.Closing)
	}
	return strings.Join(zh, "，") + "；" + dz + "。在“财务 → 平台服务费 → 月账单”查看。\n" +
		strings.Join(en, ", ") + "; " + de + ". See Finance → Platform service fee → Statements."
}

// FeeRateNotes tells the merchants a higher rate will count for that it is
// coming (§4.8: a rate that asks more begins at least 7 days after it is
// set, so that they hear of it first), once a rate. The rates set together
// for several kinds of order are told in one note. It answers how many
// merchants were told.
func (a *App) FeeRateNotes(ctx context.Context) (int, error) {
	type rate struct {
		id             int64
		scope, country string
		merchant       int64
		kind, source   string
		bp             *int
		cap            int64
		capCur         string
		starts         time.Time
		key            string
		kinds          []string
		ids            []int64
	}
	var groups []*rate
	byKey := map[string]*rate{}
	err := rowsEach(ctx, a.DB, `SELECT f.id, f.scope, f.country, COALESCE(f.merchant_id, 0), f.kind, f.source, f.rate_bp, f.cap, f.cap_currency,
			f.starts_at
		FROM fee_rates f WHERE f.raise AND f.cancelled_at IS NULL AND f.starts_at > now()
			AND NOT EXISTS (SELECT 1 FROM fee_rate_notes n WHERE n.rate_id = f.id)
		ORDER BY f.id`, nil, func(r pgx.Rows) error {
		var x rate
		if err := r.Scan(&x.id, &x.scope, &x.country, &x.merchant, &x.kind, &x.source, &x.bp, &x.cap, &x.capCur, &x.starts); err != nil {
			return err
		}
		bp := -1
		if x.bp != nil {
			bp = *x.bp
		}
		x.key = fmt.Sprint(x.scope, "|", x.country, "|", x.merchant, "|", x.source, "|", bp, "|", x.cap, "|", x.capCur, "|", x.starts.UnixNano())
		g := byKey[x.key]
		if g == nil {
			g = &x
			byKey[x.key] = g
			groups = append(groups, g)
		}
		g.kinds, g.ids = append(g.kinds, x.kind), append(g.ids, x.id)
		return nil
	})
	if err != nil {
		return 0, err
	}
	told := 0
	for _, g := range groups {
		// the merchants with a store this rate will be the one for when it begins
		type who struct {
			merchant int64
			tz       string
		}
		var whom []who
		err := rowsEach(ctx, a.DB, `SELECT DISTINCT ON (b.merchant_id) b.merchant_id, b.timezone
			FROM branches b JOIN merchants m ON m.id = b.merchant_id AND m.deleted_at IS NULL
			WHERE b.deleted_at IS NULL AND ($2::bigint = 0 OR b.merchant_id = $2)
				AND EXISTS (SELECT 1 FROM fee_rates f CROSS JOIN LATERAL fee_rate_at(b.merchant_id, b.country_code, f.kind, f.source,
					f.starts_at) r WHERE f.id = ANY($1) AND r.id = f.id)
			ORDER BY b.merchant_id, b.id`, []any{g.ids, g.merchant}, func(r pgx.Rows) error {
			var w who
			if err := r.Scan(&w.merchant, &w.tz); err != nil {
				return err
			}
			whom = append(whom, w)
			return nil
		})
		if err != nil {
			return told, err
		}
		// mark first: two workers do not both send it
		tag, err := a.DB.Exec(ctx, `INSERT INTO fee_rate_notes (rate_id, merchants) SELECT unnest($1::bigint[]), $2 ON CONFLICT DO NOTHING`,
			g.ids, len(whom))
		if err != nil {
			return told, err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		for _, w := range whom {
			if a.feeNote(ctx, w.merchant, feeRateText(g.source, g.kinds, g.bp, g.cap, g.capCur, g.starts, w.tz)) > 0 {
				told++
			}
		}
	}
	return told, nil
}

var (
	feeSourceZH = map[string]string{FeeMall: "商城单", FeeWeb: "店铺链接单", FeeDineIn: "堂食", FeeStaff: "店员下的单",
		FeeWalkIn: "直接到店的服务单", FeePlatform: "外卖平台单"}
	feeSourceEN = map[string]string{FeeMall: "mall orders", FeeWeb: "store-link orders", FeeDineIn: "dine-in orders",
		FeeStaff: "orders entered by staff", FeeWalkIn: "walk-in service orders", FeePlatform: "delivery-app orders"}
	feeKindZH = map[string]string{KindGoods: "商品订单", KindService: "服务订单", KindParcel: "集运单"}
	feeKindEN = map[string]string{KindGoods: "goods orders", KindService: "service orders", KindParcel: "shipments"}
)

// feePercent writes a rate in basis points as a percentage: 5%, 0.5%.
func feePercent(bp int) string {
	s := fmt.Sprintf("%d.%02d", bp/100, bp%100)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".") + "%"
}

// feeRateText is the note of a higher rate to come, the day by the store's
// calendar.
func feeRateText(source string, kinds []string, bp *int, cap int64, capCur string, starts time.Time, tz string) string {
	if loc, err := time.LoadLocation(tz); err == nil {
		starts = starts.In(loc)
	}
	day := starts.Format("2006-01-02 15:04")
	var kz, ke []string
	for _, k := range kinds {
		kz, ke = append(kz, feeKindZH[k]), append(ke, feeKindEN[k])
	}
	rz, re := "按平台的通用费率收", "the platform's general rate"
	if bp != nil {
		rz, re = "平台服务费为 "+feePercent(*bp), "a platform service fee of "+feePercent(*bp)
		if cap > 0 {
			rz += "（每单最多 " + fmtMoney(cap, capCur) + "）"
			re += " (at most " + fmtMoney(cap, capCur) + " an order)"
		}
	}
	return fmt.Sprintf("【平台服务费】费率调整：%s 起下的%s（%s），%s。在这之前下的单按原来的费率。详情见“财务 → 平台服务费”。\n"+
		"[Platform service fee] A change of rate: %s placed from %s (%s) are charged %s. Orders placed before keep the rate they were placed under. See Finance → Platform service fee.",
		day, feeSourceZH[source], strings.Join(kz, "、"), rz, feeSourceEN[source], day, strings.Join(ke, ", "), re)
}
