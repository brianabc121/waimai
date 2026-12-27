package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 个人的月账单 (docs/LISTING_ADS_DESIGN.md §9.2, §20.9): a person's month of
// 个人推广金 in a currency. Two halves, both read only:
//
//   - the book: what the month's journals did to tgc_balance (BALANCE_CHECK
//     W80–W84): what it held before the month, the top-ups confirmed and
//     revoked, the hours of clicks booked (tgc_charge), the clicks given
//     back (tgc_click_back), what went back to the person and its revokes,
//     and what it held after. Before + every line = after, to the cent.
//   - the clicks: a row a day and 推一推 that had any, as the stores' bill
//     (TG49): shown, clicked, paid for, what was taken and what of it was
//     given back. A paid click is booked in the hour after it, so a click
//     of the month's last hour is in the next month's book.
//
// The month's days are those of the person's latest 推一推 in the
// currency (its tz, as its days of spending), UTC without one.

// TgcBillBook is the book's half of a month.
type TgcBillBook struct {
	// Before: tgc_balance when the month began; After: when it ended (now,
	// while it has not)
	Before int64 `json:"before"`
	// the month's journals, each as a sum of its kind, the sign it has on
	// tgc_balance: Paid +, PayRevoked −, Charged −, Back +, Refunded −,
	// RefundRevoked +
	Paid          int64 `json:"paid"`
	PayRevoked    int64 `json:"pay_revoked"`
	Charged       int64 `json:"charged"`
	Back          int64 `json:"back"`
	Refunded      int64 `json:"refunded"`
	RefundRevoked int64 `json:"refund_revoked"`
	After         int64 `json:"after"`
	// Journals: how many the month had
	Journals int `json:"journals"`
}

// TgcBillRow is a day and a 推一推 of the month's clicks.
type TgcBillRow struct {
	Day     string `json:"day"`
	BoostID int64  `json:"boost_id"`
	Channel string `json:"channel"`
	Title   string `json:"title"`
	Shows   int    `json:"shows"`
	Clicks  int    `json:"clicks"`
	Paid    int    `json:"paid"`
	Taken   int64  `json:"taken"`
	Back    int64  `json:"back"`
	Spent   int64  `json:"spent"`
}

// TgcBill is a person's month of 个人推广金.
type TgcBill struct {
	Month    string       `json:"month"`
	Currency string       `json:"currency"`
	Timezone string       `json:"timezone"`
	Open     bool         `json:"open"`
	Book     TgcBillBook  `json:"book"`
	Rows     []TgcBillRow `json:"rows"`
	Total    TgcBillRow   `json:"total"`
}

// MyTgcBill is a person's bill of a month (2026-12) in a currency: this
// month when none, the currency of their 个人推广金 when none.
func (a *App) MyTgcBill(ctx context.Context, customerID int64, currency, month string) (*TgcBill, error) {
	return a.tgcBill(ctx, customerID, currency, month)
}

// AdminTgcBill is the same for the platform.
func (a *App) AdminTgcBill(ctx context.Context, customerID int64, currency, month string) (*TgcBill, error) {
	if customerID <= 0 {
		return nil, ErrValidation("whose bill (customer) is needed")
	}
	return a.tgcBill(ctx, customerID, currency, month)
}

func (a *App) tgcBill(ctx context.Context, customerID int64, currency, month string) (*TgcBill, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" {
		err := a.DB.QueryRow(ctx, `SELECT currency FROM wallet_accounts WHERE customer_id = $1 AND kind = 'tgc_balance'
			ORDER BY balance DESC, id LIMIT 1`, customerID).Scan(&currency)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		if currency == "" {
			currency = "PHP"
		}
	}
	tz := "UTC"
	if err := a.DB.QueryRow(ctx, `SELECT tz FROM tg_boosts WHERE customer_id = $1 AND currency = $2 ORDER BY id DESC LIMIT 1`,
		customerID, currency).Scan(&tz); err != nil && !isNoRows(err) {
		return nil, err
	}
	loc := zoneOf(tz)
	now := time.Now().In(loc)
	if month == "" {
		month = now.Format("2006-01")
	}
	m, err := time.ParseInLocation("2006-01", month, loc)
	if err != nil {
		return nil, ErrValidation("a month is like 2026-12")
	}
	start, end := m, m.AddDate(0, 1, 0)
	out := &TgcBill{Month: month, Currency: currency, Timezone: loc.String(), Open: now.Format("2006-01") <= month, Rows: []TgcBillRow{}}
	// the book: tgc_balance's lines before the month and in it
	err = a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT p.balance_after FROM wallet_accounts w JOIN wallet_postings p ON p.account_id = w.id
			JOIN wallet_journals j ON j.id = p.journal_id
			WHERE w.customer_id = $1 AND w.currency = $2 AND w.kind = 'tgc_balance' AND j.created_at < $3 ORDER BY p.id DESC LIMIT 1), 0)`,
		customerID, currency, start).Scan(&out.Book.Before)
	if err != nil {
		return nil, err
	}
	out.Book.After = out.Book.Before
	err = rowsEach(ctx, a.DB, `SELECT j.kind, p.amount, p.balance_after FROM wallet_accounts w JOIN wallet_postings p ON p.account_id = w.id
			JOIN wallet_journals j ON j.id = p.journal_id
		WHERE w.customer_id = $1 AND w.currency = $2 AND w.kind = 'tgc_balance' AND j.created_at >= $3 AND j.created_at < $4 ORDER BY p.id`,
		[]any{customerID, currency, start, end}, func(r pgx.Rows) error {
			var kind string
			var amount, after int64
			if err := r.Scan(&kind, &amount, &after); err != nil {
				return err
			}
			b := &out.Book
			switch kind {
			case "tgc_pay":
				b.Paid += amount
			case "tgc_pay_revoke":
				b.PayRevoked -= amount
			case "tgc_charge":
				b.Charged -= amount
			case "tgc_click_back":
				b.Back += amount
			case "tgc_refund":
				b.Refunded -= amount
			case "tgc_refund_revoke":
				b.RefundRevoked += amount
			default: // W84: no other journal moves it
				return fmt.Errorf("tgc bill: a %s journal on tgc_balance", kind)
			}
			b.Journals++
			b.After = after
			return nil
		})
	if err != nil {
		return nil, err
	}
	// the clicks: a row a day and 推一推 (its own days)
	first, last := start.Format("2006-01-02"), end.AddDate(0, 0, -1).Format("2006-01-02")
	rows := map[string]*TgcBillRow{}
	row := func(day string, boost int64, channel, title string) *TgcBillRow {
		k := fmt.Sprintf("%s:%d", day, boost)
		if rows[k] == nil {
			rows[k] = &TgcBillRow{Day: day, BoostID: boost, Channel: channel, Title: title}
		}
		return rows[k]
	}
	const title = `COALESCE(h.title, y.name, m.title, j.title, '')`
	const of = ` LEFT JOIN house_listings h ON b.target_kind = 'house' AND h.id = b.target_id
		LEFT JOIN yp_entries y ON b.target_kind = 'yp' AND y.id = b.target_id
		LEFT JOIN market_listings m ON b.target_kind = 'market' AND m.id = b.target_id
		LEFT JOIN hire_posts j ON b.target_kind = 'job' AND j.id = b.target_id`
	err = rowsEach(ctx, a.DB, `SELECT s.day::text, b.id, b.channel, `+title+`, s.shows FROM tgc_shows s JOIN tg_boosts b ON b.id = s.boost_id`+of+`
		WHERE b.customer_id = $1 AND b.currency = $2 AND s.day BETWEEN $3::date AND $4::date`, []any{customerID, currency, first, last},
		func(r pgx.Rows) error {
			var day, channel, name string
			var boost int64
			var n int
			if err := r.Scan(&day, &boost, &channel, &name, &n); err != nil {
				return err
			}
			row(day, boost, channel, name).Shows += n
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT c.day::text, b.id, b.channel, `+title+`, count(*)::int, (count(*) FILTER (WHERE c.charged))::int,
			COALESCE(sum(c.price) FILTER (WHERE c.charged), 0)::bigint, COALESCE(sum(c.price) FILTER (WHERE c.backed_at IS NOT NULL), 0)::bigint
		FROM tgc_clicks c JOIN tg_boosts b ON b.id = c.boost_id`+of+`
		WHERE c.customer_id = $1 AND c.currency = $2 AND c.day BETWEEN $3::date AND $4::date GROUP BY 1, 2, 3, 4`,
		[]any{customerID, currency, first, last}, func(r pgx.Rows) error {
			var day, channel, name string
			var boost, taken, back int64
			var n, paid int
			if err := r.Scan(&day, &boost, &channel, &name, &n, &paid, &taken, &back); err != nil {
				return err
			}
			x := row(day, boost, channel, name)
			x.Clicks += n
			x.Paid += paid
			x.Taken += taken
			x.Back += back
			return nil
		})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		r.Spent = r.Taken - r.Back
		out.Total.Shows += r.Shows
		out.Total.Clicks += r.Clicks
		out.Total.Paid += r.Paid
		out.Total.Taken += r.Taken
		out.Total.Back += r.Back
		out.Total.Spent += r.Spent
		out.Rows = append(out.Rows, *r)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		x, y := out.Rows[i], out.Rows[j]
		if x.Day != y.Day {
			return x.Day < y.Day
		}
		return x.BoostID < y.BoostID
	})
	return out, nil
}
