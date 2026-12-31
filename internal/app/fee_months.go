package app

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// The months of the merchants' fee books that are over, added up once and
// kept (docs/RECOMPUTE_DESIGN.md CF9). A fee book is only added to and its
// entries are of the month they were written in, so that a month that is
// over does not change; a refund of last month's order is an entry of this
// month. The statements read the kept months and add up what came after
// them. The nightly check adds every month up again from the book's first
// posting (rule W79, docs/BALANCE_CHECK.md): a book with a month that is
// not the same is read live until the platform looked.

const faultFeeMonth = "fee_month"

// feeMonthGrace is how long after its last moment a month is over, like a
// day (walletDayGrace): an entry is dated when its transaction began. A
// variable for the tests, which run in a month's first hour too.
var feeMonthGrace = walletDayGrace

// feeMonthLock keeps two workers, and the platform's putting right, from
// writing the kept months at once.
const feeMonthLock = `SELECT pg_advisory_xact_lock(hashtext('fee_months'))`

// feeBookZone is the zone a merchant's fee book counts its days and months
// in (its stores' when it has no book yet). merchant is SQL.
func feeBookZone(merchant string) string {
	return `COALESCE(wallet_book_tz(-` + merchant + `), (SELECT b.timezone FROM branches b WHERE b.merchant_id = ` + merchant + `
		ORDER BY b.deleted_at IS NOT NULL, b.id LIMIT 1), 'UTC')`
}

// feeMonthStart is the first moment of this month in a merchant's fee book.
func feeMonthStart(merchant string) string {
	tz := feeBookZone(merchant)
	return `(date_trunc('month', now() AT TIME ZONE ` + tz + `) AT TIME ZONE ` + tz + `)`
}

// feeMonthLines are the lines of the months of the books k (id, merchant_id,
// tz, and after: the last month not wanted, or none) as the book has them:
// month, kind, source, lines, amount. Only the journals written since then
// are read.
const feeMonthLines = `SELECT k.id AS account_id, date_trunc('month', j.created_at AT TIME ZONE k.tz)::date AS month, j.kind,
		COALESCE(f.source, '') AS source, count(*)::int AS lines, sum(p.amount)::bigint AS amount
	FROM k CROSS JOIN LATERAL (SELECT x.id, x.kind, x.order_id, x.created_at FROM wallet_journals x WHERE x.merchant_id = k.merchant_id
			AND x.created_at >= COALESCE((k.after + interval '1 month' - interval '1 day') AT TIME ZONE 'UTC', '-infinity')
			AND (k.after IS NULL OR date_trunc('month', x.created_at AT TIME ZONE k.tz)::date > k.after) OFFSET 0) j
		CROSS JOIN LATERAL (SELECT x.amount FROM wallet_postings x WHERE x.journal_id = j.id AND x.account_id = k.id OFFSET 0) p
		LEFT JOIN order_fees f ON f.order_id = j.order_id AND j.kind = 'fee_charge'
	GROUP BY 1, 2, 3, 4`

// CloseFeeMonths keeps every month that is over and not kept yet, book by
// book, and answers how many books it wrote.
func (a *App) CloseFeeMonths(ctx context.Context) (int, error) {
	type book struct {
		account int64
		month   time.Time
	}
	var due []book
	if err := rowsEach(ctx, a.DB, `SELECT k.id, k.over FROM (
			SELECT w.id, (date_trunc('month', (now() - make_interval(secs => $1)) AT TIME ZONE z.tz) - interval '1 month')::date AS over
			FROM wallet_accounts w CROSS JOIN LATERAL (SELECT `+feeBookZone("w.merchant_id")+` AS tz OFFSET 0) z
			WHERE w.kind = 'fee_due') k LEFT JOIN fee_months_closed c ON c.account_id = k.id
		WHERE c.month IS NULL OR c.month < k.over ORDER BY 1`, []any{feeMonthGrace.Seconds()}, func(r pgx.Rows) error {
		var b book
		if err := r.Scan(&b.account, &b.month); err != nil {
			return err
		}
		due = append(due, b)
		return nil
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, b := range due {
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, feeMonthLock); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `WITH k AS (SELECT w.id, w.merchant_id, `+feeBookZone("w.merchant_id")+` AS tz, c.month AS after
					FROM wallet_accounts w LEFT JOIN fee_months_closed c ON c.account_id = w.id
					WHERE w.id = $1 AND (c.month IS NULL OR c.month < $2::date)),
				kept AS (INSERT INTO fee_months (account_id, month, kind, source, lines, amount)
					SELECT l.* FROM (`+feeMonthLines+`) l WHERE l.month <= $2::date)
				INSERT INTO fee_months_closed (account_id, month) SELECT k.id, $2::date FROM k
					ON CONFLICT (account_id) DO UPDATE SET month = EXCLUDED.month, closed_at = now()`, b.account, b.month)
			if err == nil {
				n += int(tag.RowsAffected())
			}
			return err
		}); err != nil {
			return n, wrap("keep fee months", err)
		}
	}
	return n, nil
}

// checkFeeMonths adds the kept months up again from each book's first
// posting: of the books written since a moment and of one part in thirty of
// the others (all of them when part is negative).
func (a *App) checkFeeMonths(ctx context.Context, since time.Time, part int) (int, []storedFault, error) {
	const books = `SELECT c.account_id AS id, c.month, w.merchant_id FROM fee_months_closed c JOIN wallet_accounts w ON w.id = c.account_id
		WHERE $2 < 0 OR c.account_id % $3 = $2 OR c.closed_at >= $1`
	args := []any{since, part, storedCheckParts}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*)::int FROM (`+books+`) k`, args...).Scan(&n); err != nil {
		return 0, nil, err
	}
	var faults []storedFault
	err := rowsEach(ctx, a.DB, `WITH k AS MATERIALIZED (SELECT b.*, `+feeBookZone("b.merchant_id")+` AS tz FROM (`+books+`) b),
			live AS (SELECT * FROM (SELECT k.id AS account_id, date_trunc('month', j.created_at AT TIME ZONE k.tz)::date AS month, j.kind,
					COALESCE(f.source, '') AS source, count(*)::int AS lines, sum(p.amount)::bigint AS amount
				FROM k JOIN wallet_postings p ON p.account_id = k.id JOIN wallet_journals j ON j.id = p.journal_id
					LEFT JOIN order_fees f ON f.order_id = j.order_id AND j.kind = 'fee_charge'
				GROUP BY 1, 2, 3, 4) l WHERE l.month <= (SELECT k.month FROM k WHERE k.id = l.account_id)),
			kept AS (SELECT m.* FROM fee_months m JOIN k ON k.id = m.account_id)
		SELECT account_id, (SELECT k.merchant_id FROM k WHERE k.id = account_id), to_char(month, 'YYYY-MM'), kind, source,
			COALESCE(kept.lines, 0), COALESCE(kept.amount, 0), COALESCE(live.lines, 0), COALESCE(live.amount, 0)
		FROM live FULL JOIN kept USING (account_id, month, kind, source)
		WHERE (kept.lines, kept.amount) IS DISTINCT FROM (live.lines, live.amount) ORDER BY 1, 3, 4, 5`, args, func(r pgx.Rows) error {
		var f storedFault
		var month, kind, source string
		var had, has int
		var kept, live int64
		if err := r.Scan(&f.RefID, &f.ScopeID, &month, &kind, &source, &had, &kept, &has, &live); err != nil {
			return err
		}
		f.Kind, f.Part = faultFeeMonth, month+" "+kind
		if source != "" {
			f.Part += " " + source
		}
		f.Stored, f.Live = fmt.Sprint(kept), fmt.Sprint(live)
		if kept == live {
			f.Stored, f.Live = fmt.Sprintf("× %d", had), fmt.Sprintf("× %d", has) // the lines counted, not what they come to
		}
		faults = append(faults, f)
		return nil
	})
	return n, faults, err
}

// forgetFeeMonths drops the kept months of these books: they are added up
// again from the first by the next CloseFeeMonths, and live until then.
func forgetFeeMonths(ctx context.Context, tx pgx.Tx, accounts []int64) error {
	if len(accounts) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, feeMonthLock); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM fee_months WHERE account_id = ANY($1)`, accounts); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM fee_months_closed WHERE account_id = ANY($1)`, accounts)
	return err
}
