package app

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the pages show of the limits and of who is stopped
// (docs/PLATFORM_FEE_DESIGN.md §4.6, §4.8, §4.12). Nothing here changes
// anything.

// FeeEventRow is one thing that happened to a merchant for what it owes.
type FeeEventRow struct {
	ID       int64      `json:"id"`
	Currency string     `json:"currency,omitempty"`
	Kind     string     `json:"kind"` // warn1, warn2, late1, late2, locked, unlocked, pass, pass_off, pass_end, limit_down
	Why      string     `json:"why,omitempty"`
	Due      int64      `json:"due"`
	Limit    int64      `json:"limit"`
	Until    *time.Time `json:"until,omitempty"`
	// Note and By: why and which administrator, on the platform's page only.
	Note string    `json:"note,omitempty"`
	By   string    `json:"by,omitempty"`
	At   time.Time `json:"at"`
}

// feeLockView fills where each of the summary's books stands against its
// limit, whether the merchant is stopped or let through, and what happened.
// admin: for the platform's page, with the notes and names the merchant
// does not see.
func (a *App) feeLockView(ctx context.Context, out *FeeSummary, admin bool) error {
	out.Events = []FeeEventRow{}
	var now time.Time
	for i := range out.Books {
		k := &out.Books[i]
		var own *int64
		var lockedAt, grace *time.Time
		err := a.DB.QueryRow(ctx, `SELECT fee_limit_of($1, $2), x.limit_amount, x.until, COALESCE(x.note, ''), COALESCE(l.warn1_pct, 70),
				COALESCE(l.warn2_pct, 90), COALESCE(l.overdue_days, 0), COALESCE(l.small_amount, 0), s.locked_at, COALESCE(s.lock_why, ''),
				s.grace_until, (SELECT fee_oldest_unpaid(w.id) FROM wallet_accounts w WHERE w.merchant_id = $1 AND w.kind = 'fee_due'
					AND w.currency = $2), now()
			FROM (SELECT 1) one
			LEFT JOIN fee_limits l ON l.currency = $2
			LEFT JOIN fee_merchant_limits x ON x.merchant_id = $1 AND x.currency = $2 AND (x.until IS NULL OR x.until > now())
			LEFT JOIN fee_book_states s ON s.merchant_id = $1 AND s.currency = $2`, out.MerchantID, k.Currency).
			Scan(&k.Limit, &own, &k.OwnUntil, &k.OwnNote, &k.Warn1, &k.Warn2, &k.OverdueDays, &k.Small, &lockedAt, &k.LockWhy, &grace,
				&k.OldestAt, &now)
		if err != nil {
			return wrap("fee book limit", err)
		}
		k.Own = own != nil
		if !admin {
			k.OwnNote = ""
		}
		if k.Limit == nil {
			// no limit: nothing to be reminded of or stopped for
			k.Warn1, k.Warn2, k.OverdueDays, k.Small = 0, 0, 0, 0
		} else {
			k.Level = (&feeLimit{Limit: *k.Limit, Warn1: k.Warn1, Warn2: k.Warn2}).warnLevel(k.Due)
		}
		k.Locked, k.LockedAt = lockedAt != nil, lockedAt
		if grace != nil && grace.After(now) {
			k.GraceUntil = grace
		}
		out.Stopped = out.Stopped || k.Locked
	}
	var pass *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT fee_locked(m.id) IS NOT NULL, CASE WHEN m.fee_pass_until > now() THEN m.fee_pass_until END,
			m.fee_pass_note, COALESCE((SELECT COALESCE(NULLIF(u.display_name, ''), u.username) FROM users u WHERE u.id = m.fee_pass_by), '')
		FROM merchants m WHERE m.id = $1`, out.MerchantID).Scan(&out.Locked, &pass, &out.PassNote, &out.PassBy); err != nil {
		return wrap("fee pass", err)
	}
	if out.PassUntil = pass; pass == nil || !admin {
		out.PassNote, out.PassBy = "", ""
	}
	return rowsEach(ctx, a.DB, `SELECT id, currency, kind, why, due, limit_amount, until, note, by_name, at FROM fee_events
		WHERE merchant_id = $1 ORDER BY id DESC LIMIT 30`, []any{out.MerchantID}, func(r pgx.Rows) error {
		var e FeeEventRow
		if err := r.Scan(&e.ID, &e.Currency, &e.Kind, &e.Why, &e.Due, &e.Limit, &e.Until, &e.Note, &e.By, &e.At); err != nil {
			return err
		}
		if !admin {
			e.Note, e.By = "", ""
		}
		out.Events = append(out.Events, e)
		return nil
	})
}

// FeeState is what every page of a merchant's people shows at its top: is
// it stopped, let through, or near a limit (§4.8, §4.9). It is read often,
// so it is only the books' balances and their limits.
type FeeState struct {
	MerchantID int64 `json:"merchant_id"`
	// Locked: it can only look now. Stopped: a book stopped it (Locked
	// unless the platform lets it through until PassUntil).
	Locked    bool       `json:"locked"`
	Stopped   bool       `json:"stopped"`
	PassUntil *time.Time `json:"pass_until,omitempty"`
	// Timezone is the one the merchant's fee book counts its days in: the
	// bar writes until when by it, as the fee page does (review d70f746 F18-24).
	Timezone string         `json:"timezone"`
	Books    []FeeStateBook `json:"books"`
}

// FeeStateBook is one book of a FeeState: only those that say something
// (stopped, near the limit, a limit that went down, standing long).
type FeeStateBook struct {
	Currency string `json:"currency"`
	Due      int64  `json:"due"`
	Limit    int64  `json:"limit"`
	// Level: the first or the second reminder was reached (1, 2).
	Level      int        `json:"level"`
	Locked     bool       `json:"locked"`
	LockWhy    string     `json:"lock_why,omitempty"`
	GraceUntil *time.Time `json:"grace_until,omitempty"`
	// LateLeft: days until its oldest unpaid fee has stood too long, when
	// that is within the reminders (15 days or fewer); nil otherwise.
	LateLeft *int `json:"late_left,omitempty"`
}

// FeeStateOf is the state of a store's merchant for the top of the pages.
func (a *App) FeeStateOf(ctx context.Context, branchID int64) (*FeeState, error) {
	var merchantID int64
	err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id = $1`, branchID).Scan(&merchantID)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return a.feeState(ctx, merchantID)
}

// HQFeeState is FeeStateOf for the head office.
func (a *App) HQFeeState(ctx context.Context, merchantID int64) (*FeeState, error) {
	return a.feeState(ctx, merchantID)
}

func (a *App) feeState(ctx context.Context, merchantID int64) (*FeeState, error) {
	out := &FeeState{MerchantID: merchantID, Books: []FeeStateBook{}}
	if err := a.DB.QueryRow(ctx, `SELECT fee_locked(m.id) IS NOT NULL, CASE WHEN m.fee_pass_until > now() THEN m.fee_pass_until END,
		COALESCE(wallet_book_tz(-m.id), 'UTC')
		FROM merchants m WHERE m.id = $1`, merchantID).Scan(&out.Locked, &out.PassUntil, &out.Timezone); isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	err := rowsEach(ctx, a.DB, `SELECT w.currency, w.balance, fee_limit_of($1, w.currency), COALESCE(l.warn1_pct, 70), COALESCE(l.warn2_pct, 90),
			COALESCE(l.overdue_days, 0), COALESCE(l.small_amount, 0), s.locked_at IS NOT NULL, COALESCE(s.lock_why, ''),
			CASE WHEN s.grace_until > now() THEN s.grace_until END,
			CASE WHEN COALESCE(l.overdue_days, 0) > 0 AND w.balance > COALESCE(l.small_amount, 0)
				THEN floor(extract(epoch FROM now() - fee_oldest_unpaid(w.id)) / 86400)::int END
		FROM wallet_accounts w
		LEFT JOIN fee_limits l ON l.currency = w.currency
		LEFT JOIN fee_book_states s ON s.merchant_id = w.merchant_id AND s.currency = w.currency
		WHERE w.merchant_id = $1 AND w.kind = 'fee_due' AND (w.balance > 0 OR s.locked_at IS NOT NULL) ORDER BY w.currency`,
		[]any{merchantID}, func(r pgx.Rows) error {
			var k FeeStateBook
			var lim *int64
			var l feeLimit
			var age *int
			if err := r.Scan(&k.Currency, &k.Due, &lim, &l.Warn1, &l.Warn2, &l.OverdueDays, &l.Small, &k.Locked, &k.LockWhy, &k.GraceUntil,
				&age); err != nil {
				return err
			}
			out.Stopped = out.Stopped || k.Locked
			if lim != nil {
				l.Limit, k.Limit = *lim, *lim
				k.Level = l.warnLevel(k.Due)
				if age != nil {
					if left := max(l.OverdueDays-*age, 0); left <= feeLateFirst {
						k.LateLeft = &left
					}
				}
			}
			if k.Locked || k.Level > 0 || k.GraceUntil != nil || k.LateLeft != nil {
				out.Books = append(out.Books, k)
			}
			return nil
		})
	return out, err
}
