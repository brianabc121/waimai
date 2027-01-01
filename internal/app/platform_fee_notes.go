package app

import (
	"context"
	"fmt"
	"log"
	"slices"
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

// feeNoteTx queues the note with the change it tells of: it goes when the
// change is there, once, and is tried again when it cannot be sent.
func feeNoteTx(ctx context.Context, tx pgx.Tx, merchantID int64, text string) error {
	var stores []int64
	if err := pgxCollectInt64(ctx, tx, &stores, `SELECT id FROM branches WHERE merchant_id = $1 AND deleted_at IS NULL ORDER BY id`,
		merchantID); err != nil {
		return wrap("platform fee note", err)
	}
	for _, id := range stores {
		if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: id, Text: text}); err != nil {
			return err
		}
	}
	return nil
}

// feeDueText says what a merchant owes, or has paid ahead.
func feeDueText(due int64, currency string) (zh, en string) {
	if due < 0 {
		return "预存还有 " + fmtMoney(-due, currency), "paid ahead: " + fmtMoney(-due, currency)
	}
	return "现在欠平台 " + fmtMoney(due, currency), "owed to the platform now: " + fmtMoney(due, currency)
}

// feePayNote tells the merchant what became of a payment, as the payment is
// once the transaction is in. Asked for again with the same key, the change
// is found done and nothing more is said (review d70f746 B44-7).
func feePayNote(ctx context.Context, tx pgx.Tx, id int64) error {
	p, err := scanFeePayment(tx.QueryRow(ctx, `SELECT `+feePaymentCols+feePaymentFrom+` WHERE p.id = $1`, id), true)
	if err != nil {
		return wrap("platform fee note", err)
	}
	var due int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'fee_due'
		AND w.currency = $2), 0)`, p.MerchantID, p.Currency).Scan(&due); err != nil {
		return wrap("platform fee note", err)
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
		return nil
	}
	return feeNoteTx(ctx, tx, p.MerchantID, zh+"\n"+en)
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
	add(s.Offset, "商家余额充值", "paid in out of your balance")
	add(s.Waived, "减免", "taken off")
	add(s.Adjusted, "更正", "corrected")
	dz, de := "月底欠平台 "+m(s.Closing), "owed at the end of the month: "+m(s.Closing)
	if s.Closing < 0 {
		dz, de = "月底预存还有 "+m(-s.Closing), "paid ahead at the end of the month: "+m(-s.Closing)
	}
	return strings.Join(zh, "，") + "；" + dz + "。在“财务 → 平台服务费 → 月账单”查看。\n" +
		strings.Join(en, ", ") + "; " + de + ". See Finance → Platform service fee → Statements."
}

// feeRateNews is one change upwards the merchants hear of ahead: rates set
// together that begin (or end an own one) at a moment, or an own rate that
// runs out then.
type feeRateNews struct {
	what     string // start, end
	at       time.Time
	merchant int64 // whose own rate it is, 0 for a wider one
	source   string
	ids      []int64
}

// FeeRateNotes tells the merchants a higher rate will count for that it is
// coming (§4.8: a rate that asks more begins at least 7 days after it is
// set, so that they hear of it first), once a rate; also of what is asked
// once a merchant's own rate for a while runs out, 7 days before it does
// (review d70f746 B44-13). The rates set together for several kinds of order
// are told in one note. It answers how many merchants were told.
func (a *App) FeeRateNotes(ctx context.Context) (int, error) {
	var news []*feeRateNews
	byKey := map[string]*feeRateNews{}
	err := rowsEach(ctx, a.DB, `SELECT x.what, x.at, f.id, f.scope, f.country, COALESCE(f.merchant_id, 0), f.source, COALESCE(f.rate_bp, -1),
			f.cap, f.cap_currency
		FROM (SELECT 'start' AS what, f.starts_at AS at, f.id FROM fee_rates f
				WHERE f.raise AND f.cancelled_at IS NULL AND f.starts_at > now()
			UNION ALL SELECT 'end', f.ends_at, f.id FROM fee_rates f
				WHERE f.cancelled_at IS NULL AND f.ends_at > now() AND f.ends_at <= now() + make_interval(secs => $1)) x
			JOIN fee_rates f ON f.id = x.id
		WHERE NOT EXISTS (SELECT 1 FROM fee_rate_notes n WHERE n.rate_id = f.id AND n.what = x.what)
		ORDER BY f.id, x.what DESC`, []any{feeRaiseNotice.Seconds()}, func(r pgx.Rows) error {
		var x feeRateNews
		var id, cap int64
		var scope, country, capCur string
		var bp int
		if err := r.Scan(&x.what, &x.at, &id, &scope, &country, &x.merchant, &x.source, &bp, &cap, &capCur); err != nil {
			return err
		}
		key := fmt.Sprint(x.what, "|", scope, "|", country, "|", x.merchant, "|", x.source, "|", bp, "|", cap, "|", capCur, "|", x.at.UnixNano())
		g := byKey[key]
		if g == nil {
			g = &x
			byKey[key] = g
			news = append(news, g)
		}
		g.ids = append(g.ids, id)
		return nil
	})
	if err != nil {
		return 0, err
	}
	told := 0
	for _, g := range news {
		n, err := a.feeRateNote(ctx, g)
		if told += n; err != nil {
			return told, err
		}
	}
	return told, nil
}

// feeRateNote tells one change of rate to the merchants it reaches: those
// with a store this rate will be the one for when it begins; those whose
// own rate a row without one ends, as of their country (such a row is never
// the one that counts: review d70f746 B44-2), or runs out, when what
// follows asks more. The notes are queued with the mark that says it was
// told, so that none is lost and none goes twice.
func (a *App) feeRateNote(ctx context.Context, g *feeRateNews) (int, error) {
	told := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		told = 0
		type note struct {
			merchant int64
			tz       string
			ended    bool
			to       feeTerms
			// uncapped: there is a most an order now, and none then
			uncapped bool
			// the kinds of order it is for, and the countries it is so in for
			// each: a note names kinds with the same countries alone, or it
			// says 2% of the goods of one country and of the services of
			// another (review 1184f67 B34…-10)
			kinds []string
			in    map[string][]string
			// some: the merchant has a store in another country: then the
			// note names the countries
			some bool
		}
		var notes []*note
		// each country of the merchant's stores by itself: what follows a rate
		// of their own may ask more in one and not in the other (review
		// bea0966 B34…B44-5)
		err := rowsEach(ctx, tx, `SELECT DISTINCT ON (b.merchant_id, f.id, upper(b.country_code)) b.merchant_id, b.timezone, f.kind,
				upper(b.country_code), (SELECT count(DISTINCT upper(x.country_code)) FROM branches x
					WHERE x.merchant_id = b.merchant_id AND x.deleted_at IS NULL) > 1, COALESCE(v.id, 0) = f.id,
				COALESCE(w.rate_bp, 0), COALESCE(w.cap, 0), COALESCE(w.cap_currency, ''),
				COALESCE(v.rate_bp, 0), COALESCE(v.cap, 0), COALESCE(v.cap_currency, '')
			FROM fee_rates f JOIN branches b ON b.deleted_at IS NULL AND ($2::bigint = 0 OR b.merchant_id = $2)
				JOIN merchants m ON m.id = b.merchant_id AND m.deleted_at IS NULL
				LEFT JOIN LATERAL fee_rate_at(b.merchant_id, b.country_code, f.kind, f.source, $3::timestamptz - interval '1 microsecond') w ON true
				LEFT JOIN LATERAL fee_rate_at(b.merchant_id, b.country_code, f.kind, f.source, $3) v ON true
			WHERE f.id = ANY($1) AND CASE WHEN $4 = 'end' THEN w.id = f.id
				WHEN f.rate_bp IS NOT NULL THEN v.id = f.id
				ELSE w.scope = f.scope AND v.scope IS DISTINCT FROM f.scope AND (f.scope = 'merchant' OR f.country = upper(b.country_code)) END
			ORDER BY b.merchant_id, f.id, upper(b.country_code), b.id`, []any{g.ids, g.merchant, g.at, g.what}, func(r pgx.Rows) error {
			var n note
			var kind, country string
			var its bool
			var was feeTerms
			if err := r.Scan(&n.merchant, &n.tz, &kind, &country, &n.some, &its, &was.RateBP, &was.Cap, &was.CapCurrency, &n.to.RateBP, &n.to.Cap,
				&n.to.CapCurrency); err != nil {
				return err
			}
			if !its && !n.to.more(was) {
				return nil
			}
			n.ended, n.uncapped = !its, was.Cap > 0 && n.to.Cap == 0
			if i := slices.IndexFunc(notes, func(o *note) bool {
				return o.merchant == n.merchant && o.ended == n.ended && o.to == n.to && o.uncapped == n.uncapped
			}); i >= 0 {
				if !slices.Contains(notes[i].kinds, kind) {
					notes[i].kinds = append(notes[i].kinds, kind)
				}
				if !slices.Contains(notes[i].in[kind], country) {
					notes[i].in[kind] = append(notes[i].in[kind], country)
				}
				return nil
			}
			n.kinds, n.in = []string{kind}, map[string][]string{kind: {country}}
			notes = append(notes, &n)
			return nil
		})
		if err != nil {
			return err
		}
		whom := map[int64]bool{}
		for _, n := range notes {
			whom[n.merchant] = true
		}
		// two workers do not both send it
		tag, err := tx.Exec(ctx, `INSERT INTO fee_rate_notes (rate_id, what, merchants) SELECT unnest($1::bigint[]), $2, $3 ON CONFLICT DO NOTHING`,
			g.ids, g.what, len(whom))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		for _, n := range notes {
			how := ""
			if n.ended {
				how = g.what
			}
			for _, of := range feeKindsByCountry(n.kinds, n.in) {
				var in []string
				if n.some {
					in = of.countries
				}
				if err := feeNoteTx(ctx, tx, n.merchant, feeRateText(how, g.source, of.kinds, in, n.to, n.uncapped, g.at, n.tz)); err != nil {
					return err
				}
			}
		}
		told = len(whom)
		return nil
	})
	return told, err
}

// feeKinds is some kinds of order and the countries one rate is for.
type feeKinds struct{ kinds, countries []string }

// feeKindsByCountry puts the kinds of order a rate is for together by the
// countries it is so in: kinds with the same countries in one, each other one
// by itself, so that what is said of the kinds and the countries holds of
// every pair of them.
func feeKindsByCountry(kinds []string, in map[string][]string) []feeKinds {
	var out []feeKinds
	for _, k := range kinds {
		at := slices.Sorted(slices.Values(in[k]))
		if i := slices.IndexFunc(out, func(x feeKinds) bool { return slices.Equal(x.countries, at) }); i >= 0 {
			out[i].kinds = append(out[i].kinds, k)
			continue
		}
		out = append(out, feeKinds{kinds: []string{k}, countries: at})
	}
	return out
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
// calendar. ended: the merchant's own rate stops counting then, called off
// (start) or run out (end); "" for a rate set anew. uncapped: orders were
// charged at most so much until then; "a fee of 5%" of the merchant who pays
// 5% now said nothing of it (review bea0966 F18+F19-4). countries: which of
// the merchant's it is so in, nil for a merchant with stores in one alone.
func feeRateText(ended, source string, kinds, countries []string, to feeTerms, uncapped bool, starts time.Time, tz string) string {
	if loc, err := time.LoadLocation(tz); err == nil {
		starts = starts.In(loc)
	}
	day := starts.Format("2006-01-02 15:04")
	var kz, ke []string
	for _, k := range kinds {
		kz, ke = append(kz, feeKindZH[k]), append(ke, feeKindEN[k])
	}
	var iz, ie string
	if len(countries) > 0 {
		var cz, ce []string
		for _, c := range countries {
			cz, ce = append(cz, countryName(c, "zh")), append(ce, countryName(c, "en"))
		}
		iz, ie = strings.Join(cz, "、")+"的店 ", " of the stores in "+strings.Join(ce, ", ")
	}
	rz, re := "平台服务费为 "+feePercent(to.RateBP), "a platform service fee of "+feePercent(to.RateBP)
	if to.Cap > 0 {
		rz += "（每单最多 " + fmtMoney(to.Cap, to.CapCurrency) + "）"
		re += " (at most " + fmtMoney(to.Cap, to.CapCurrency) + " an order)"
	} else if uncapped {
		rz += "（每单不再封顶）"
		re += " (no longer a most an order)"
	}
	hz, he := "费率调整", "A change of rate"
	switch ended {
	case "start":
		hz, he = "费率调整，单独的费率到时停止", "A change of rate: the rate of your own stops then"
	case "end":
		hz, he = "单独的费率快到期了", "The rate of your own runs out"
	}
	return fmt.Sprintf("【平台服务费】%s：%s%s 起下的%s（%s），%s。在这之前下的单按原来的费率。详情见“财务 → 平台服务费”。\n"+
		"[Platform service fee] %s: %s%s placed from %s (%s) are charged %s. Orders placed before keep the rate they were placed under. See Finance → Platform service fee.",
		hz, iz, day, feeSourceZH[source], strings.Join(kz, "、"), rz, he, feeSourceEN[source], ie, day, strings.Join(ke, ", "), re)
}
