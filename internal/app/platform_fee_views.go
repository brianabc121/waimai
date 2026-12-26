package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// What the platform and the stores read of the platform's fees, and the
// platform's rates (docs/PLATFORM_FEE_DESIGN.md §4.4, §4.6, §4.12). Every
// figure of a fee shown anywhere is one of these (FW10): the pages work
// nothing out.

// ---- the rates ----

// FeeRate is one rate the platform set.
type FeeRate struct {
	ID           int64      `json:"id"`
	Scope        string     `json:"scope"` // default, country, merchant
	Country      string     `json:"country,omitempty"`
	MerchantID   int64      `json:"merchant_id,omitempty"`
	MerchantName string     `json:"merchant_name,omitempty"`
	Kind         string     `json:"kind"`
	Source       string     `json:"source"`
	RateBP       *int       `json:"rate_bp"` // none: the wider rate counts again from then on
	Cap          int64      `json:"cap"`
	CapCurrency  string     `json:"cap_currency,omitempty"`
	StartsAt     time.Time  `json:"starts_at"`
	EndsAt       *time.Time `json:"ends_at,omitempty"`
	Note         string     `json:"note"`
	By           string     `json:"by"`
	CreatedAt    time.Time  `json:"created_at"`
	// State: now (it counts), wait (one that runs out sooner counts for a
	// while: then this one again), next (not begun yet), over (another
	// began after it, or it ran out), off (called off before it began).
	State string `json:"state"`
	// AfterBP: what counts once a merchant's rate runs out, as set today,
	// and whose it is (AfterScope: merchant, its own from before; country;
	// default; '' for none)
	AfterBP    *int   `json:"after_bp,omitempty"`
	AfterScope string `json:"after_scope,omitempty"`
}

const feeRateCols = `f.id, f.scope, f.country, COALESCE(f.merchant_id, 0) AS merchant_id, COALESCE(m.name, '') AS merchant_name,
	f.kind, f.source, f.rate_bp, f.cap, f.cap_currency, f.starts_at, f.ends_at, f.note, COALESCE(u.username, '') AS by_name, f.created_at,
	CASE WHEN f.cancelled_at IS NOT NULL THEN 'off' WHEN f.starts_at > now() THEN 'next'
		WHEN f.ends_at <= now() OR n.outlasts THEN 'over' WHEN n.counts THEN 'wait' ELSE 'now' END AS state,
	CASE WHEN f.ends_at IS NOT NULL THEN COALESCE(z.rate_bp, 0) END AS after_bp, COALESCE(z.scope, '') AS after_scope`

// n: those of the same merchant, country or platform that began after it:
// one that counts now, and one that goes on at least as long as it does.
// z: what counts once it runs out, for the merchant's first store.
const feeRateFrom = ` FROM fee_rates f LEFT JOIN merchants m ON m.id = f.merchant_id LEFT JOIN users u ON u.id = f.created_by
	LEFT JOIN LATERAL (SELECT COALESCE(bool_or(x.ends_at IS NULL OR x.ends_at > now()), false) AS counts,
			COALESCE(bool_or(x.ends_at IS NULL OR x.ends_at >= f.ends_at), false) AS outlasts
		FROM fee_rates x WHERE x.scope = f.scope AND x.country = f.country AND x.merchant_id IS NOT DISTINCT FROM f.merchant_id
			AND x.kind = f.kind AND x.source = f.source AND x.cancelled_at IS NULL AND x.starts_at <= now()
			AND (x.starts_at, x.id) > (f.starts_at, f.id)) n ON true
	LEFT JOIN LATERAL (SELECT r.rate_bp, r.scope FROM fee_rate_at(f.merchant_id, (SELECT b.country_code FROM branches b
			WHERE b.merchant_id = f.merchant_id AND b.deleted_at IS NULL ORDER BY b.id LIMIT 1), f.kind, f.source, f.ends_at) r
		WHERE f.ends_at IS NOT NULL) z ON true`

func scanFeeRate(r pgx.Row) (*FeeRate, error) {
	var f FeeRate
	err := r.Scan(&f.ID, &f.Scope, &f.Country, &f.MerchantID, &f.MerchantName, &f.Kind, &f.Source, &f.RateBP, &f.Cap,
		&f.CapCurrency, &f.StartsAt, &f.EndsAt, &f.Note, &f.By, &f.CreatedAt, &f.State, &f.AfterBP, &f.AfterScope)
	return &f, err
}

// FeeRateBoard is the platform's rates page: the rates that count now and
// those to come, the platform's own first, then the countries', then the
// merchants'; and the last ones that are over.
type FeeRateBoard struct {
	Rates []*FeeRate `json:"rates"`
	Past  []*FeeRate `json:"past"`
	// RaiseDays is how many days ahead a higher rate begins at the earliest.
	RaiseDays int `json:"raise_days"`
}

// feeRaiseNotice is how long before it begins a higher rate is set (§4.4, Q16).
const feeRaiseNotice = 7 * 24 * time.Hour

// FeeRates lists the platform's rates.
func (a *App) FeeRates(ctx context.Context) (*FeeRateBoard, error) {
	out := &FeeRateBoard{Rates: []*FeeRate{}, Past: []*FeeRate{}, RaiseDays: int(feeRaiseNotice / (24 * time.Hour))}
	// what counts now and what is to come; a row that only ended an own
	// rate is history once it began
	err := rowsEach(ctx, a.DB, `SELECT * FROM (SELECT `+feeRateCols+feeRateFrom+`) x
		WHERE x.state IN ('now', 'wait', 'next') AND NOT (x.state <> 'next' AND x.rate_bp IS NULL)
		ORDER BY array_position(ARRAY['default', 'country', 'merchant'], x.scope), x.country, x.merchant_name, x.merchant_id,
			array_position(ARRAY['mall', 'web', 'dine_in', 'staff', 'walk_in', 'platform'], x.source),
			array_position(ARRAY['goods', 'service', 'parcel'], x.kind), x.starts_at, x.id`, nil, func(r pgx.Rows) error {
		f, err := scanFeeRate(r)
		if err == nil {
			out.Rates = append(out.Rates, f)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT * FROM (SELECT `+feeRateCols+feeRateFrom+`) x
		WHERE x.state IN ('over', 'off') OR (x.state IN ('now', 'wait') AND x.rate_bp IS NULL) ORDER BY x.created_at DESC, x.id DESC LIMIT 100`,
		nil, func(r pgx.Rows) error {
			f, err := scanFeeRate(r)
			if err == nil {
				out.Past = append(out.Past, f)
			}
			return err
		})
	return out, err
}

// FeeRateInput is a rate the platform sets: for the platform (default), a
// country or a merchant; one source, one or more kinds of order.
type FeeRateInput struct {
	Scope      string   `json:"scope"`
	Country    string   `json:"country"`
	MerchantID int64    `json:"merchant_id"`
	Kinds      []string `json:"kinds"`
	Source     string   `json:"source"`
	// RateBP: 500 is 5%. None ends a country's or a merchant's own rate:
	// the wider one counts again.
	RateBP *int `json:"rate_bp"`
	// Cap is the most one order is charged, in CapCurrency's money (0: none).
	Cap         int64  `json:"cap"`
	CapCurrency string `json:"cap_currency"`
	// StartsAt: when it begins (none: now). A higher rate begins 7 days
	// from now at the earliest.
	StartsAt *time.Time `json:"starts_at"`
	// EndsAt: a merchant's own rate may run out: its own from before
	// counts again, and without one the wider (brian, 2026-12-25, M3-5).
	EndsAt *time.Time `json:"ends_at"`
	Note   string     `json:"note"`
}

// SaveFeeRate sets a rate (§4.4). Rates are only added: what was set before
// stays as it was, and an order keeps the rate it was placed under (FW2). A
// rate higher than what the stores it is for are charged now, or would be
// when it begins, begins at least 7 days from now; a lower one may begin at
// once (Q16).
func (a *App) SaveFeeRate(ctx context.Context, actor AdminActor, idemKey string, in FeeRateInput) ([]*FeeRate, error) {
	in.Country, in.Note, in.CapCurrency = strings.ToUpper(strings.TrimSpace(in.Country)), strings.TrimSpace(in.Note),
		strings.ToUpper(strings.TrimSpace(in.CapCurrency))
	switch in.Scope {
	case "default":
		if in.Country != "" || in.MerchantID != 0 {
			return nil, ErrValidation("the platform's own rate is for no country or merchant")
		}
		if in.RateBP == nil {
			return nil, ErrValidation("the platform's own rate is a rate: 0 for none")
		}
	case "country":
		if CurrencyOf(in.Country) == "" || in.MerchantID != 0 {
			return nil, ErrValidation("country must be a country stores are in")
		}
	case "merchant":
		if in.MerchantID <= 0 || in.Country != "" {
			return nil, ErrValidation("merchant_id is required")
		}
	default:
		return nil, ErrValidation("scope is default, country or merchant")
	}
	slices.Sort(in.Kinds)
	in.Kinds = slices.Compact(in.Kinds)
	if len(in.Kinds) == 0 {
		return nil, ErrValidation("say which kinds of order the rate is for")
	}
	for _, k := range in.Kinds {
		if !slices.Contains(FeeKinds, k) {
			return nil, ErrValidation("kinds are goods, service and parcel")
		}
	}
	if !slices.Contains(FeeSources, in.Source) {
		return nil, ErrValidation("source is mall, web, dine_in, staff or platform")
	}
	if in.RateBP != nil && (*in.RateBP < 0 || *in.RateBP > 10000) {
		return nil, ErrValidation("the rate is between 0 and 100%")
	}
	if in.Cap < 0 || (in.Cap > 0) != (in.CapCurrency != "") || (in.Cap > 0 && (in.RateBP == nil || *in.RateBP == 0)) {
		return nil, ErrValidation("a cap is an amount and its currency, on a rate above 0")
	}
	if in.Cap > 0 && !knownCurrency(in.CapCurrency) {
		return nil, ErrValidation("the cap's currency is not one stores keep")
	}
	if len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if in.EndsAt != nil && (in.Scope != "merchant" || in.RateBP == nil) {
		return nil, ErrValidation("only a merchant's own rate runs out")
	}
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	var ids []int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		ids = nil // a second try after a deadlock wrote the first one's too (review d70f746 B44-16)
		const scope = "admin-fee-rate"
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &ids); err != nil || replayed {
			return err
		}
		// one rate is set at a time: what "now" is does not move under it
		if _, err := tx.Exec(ctx, `LOCK TABLE fee_rates IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
			return err
		}
		start := now
		if in.StartsAt != nil && in.StartsAt.After(now) {
			start = *in.StartsAt
		}
		if in.EndsAt != nil && !in.EndsAt.After(start) {
			return ErrValidation("it runs out after it begins")
		}
		if in.Scope == "merchant" {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM merchants WHERE id=$1 AND deleted_at IS NULL)`, in.MerchantID).
				Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrNotFound
			}
		}
		for _, kind := range in.Kinds {
			// a rate that asks more of some store is told 7 days ahead: the
			// stores it is for hear of it (FeeRateNotes)
			from, to, err := feeRateRaise(ctx, tx, in, kind, start)
			if err != nil {
				return err
			}
			raise := from != to
			if raise && start.Before(now.Add(feeRaiseNotice)) {
				return errFeeRaise(kind, from, to, now)
			}
			var merchant *int64
			if in.MerchantID != 0 {
				merchant = &in.MerchantID
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO fee_rates (scope, country, merchant_id, kind, source, rate_bp, cap, cap_currency,
				starts_at, ends_at, note, created_by, raise) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
				in.Scope, in.Country, merchant, kind, in.Source, in.RateBP, in.Cap, in.CapCurrency, start, in.EndsAt, in.Note, actor.ID,
				raise).Scan(&id); err != nil {
				return wrap("save fee rate", err)
			}
			ids = append(ids, id)
			if err := feeRaiseLater(ctx, tx, kind, in.Source, start, now); err != nil {
				return err
			}
		}
		if err := adminAudit(ctx, tx, actor, "fee_rate.saved", "fee_rate", ids[0], map[string]any{"rate": in, "ids": ids,
			"starts_at": start}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, ids)
	})
	if err != nil {
		return nil, err
	}
	out := []*FeeRate{}
	err = rowsEach(ctx, a.DB, `SELECT `+feeRateCols+feeRateFrom+` WHERE f.id = ANY($1) ORDER BY f.id`, []any{ids}, func(r pgx.Rows) error {
		f, err := scanFeeRate(r)
		if err == nil {
			out = append(out, f)
		}
		return err
	})
	return out, err
}

// knownCurrency says whether some country's stores keep the currency.
func knownCurrency(cur string) bool {
	for _, c := range currencyByCountry {
		if c == cur {
			return true
		}
	}
	return false
}

// feeTerms is a rate with its cap: what orders in one currency are asked.
type feeTerms struct {
	RateBP      int    `json:"rate_bp"`
	Cap         int64  `json:"cap"`
	CapCurrency string `json:"cap_currency,omitempty"`
}

// more says whether t asks more of some order than was does: a higher
// rate, or a cap that is gone, higher, or in another currency's money.
func (t feeTerms) more(was feeTerms) bool {
	if t.RateBP == 0 {
		return false
	}
	return t.RateBP > was.RateBP || (was.Cap > 0 && (t.Cap == 0 || t.Cap > was.Cap || t.CapCurrency != was.CapCurrency))
}

// feeRateRaise finds a store the new rate, beginning at start, asks more of
// for orders of kind from the rate's source, than it is asked now or would
// be asked by then without it (a lower rate already set to come: review
// d70f746 B44-8): from is what that store is asked, to what it would be.
// from and to are the same when no store is asked more. When a rate runs
// out, what follows is what would have counted then without it
// (fee_rate_at), so that asks nobody more.
func feeRateRaise(ctx context.Context, tx pgx.Tx, in FeeRateInput, kind string, start time.Time) (from, to feeTerms, err error) {
	// whom it reaches: a country's stores; a merchant's, by the countries
	// they stand in; with the platform's own rate, everyone without a
	// narrower one
	var reach string
	switch in.Scope {
	case "country":
		reach = `SELECT $3::text AS c, NULL::bigint AS m`
	case "merchant":
		reach = `SELECT DISTINCT upper(b.country_code) AS c, b.merchant_id AS m FROM branches b
				WHERE b.merchant_id = $4 AND b.deleted_at IS NULL
			UNION ALL SELECT '', $4::bigint WHERE NOT EXISTS (SELECT 1 FROM branches b WHERE b.merchant_id = $4 AND b.deleted_at IS NULL)`
	default:
		reach = `SELECT ''::text AS c, NULL::bigint AS m`
	}
	// the wider setting, as if the rate's own scope had none: what counts
	// when the row sets no rate
	wider := map[string]string{"merchant": `fee_rate_at(NULL, x.c, $1, $2, $5)`, "country": `fee_rate_at(NULL, '', $1, $2, $5)`,
		"default": `(SELECT NULL::int AS rate_bp, 0::bigint AS cap, ''::text AS cap_currency WHERE false)`}[in.Scope]
	err = rowsEach(ctx, tx, `SELECT COALESCE(w.rate_bp, 0), COALESCE(w.cap, 0), COALESCE(w.cap_currency, ''),
			COALESCE(v.rate_bp, 0), COALESCE(v.cap, 0), COALESCE(v.cap_currency, '')
		FROM (`+reach+`) x CROSS JOIN (VALUES (1, $5::timestamptz), (2, now())) at(n, t)
			LEFT JOIN LATERAL fee_rate_at(x.m, x.c, $1, $2, at.t) w ON true
			LEFT JOIN LATERAL (SELECT r.rate_bp, r.cap, r.cap_currency FROM `+wider+` r) v ON true
		WHERE $3::text IS NOT NULL AND $4::bigint IS NOT NULL -- every variant names both
		ORDER BY at.n, x.c`, []any{kind, in.Source, in.Country, in.MerchantID, start}, func(r pgx.Rows) error {
		var was, will feeTerms
		if err := r.Scan(&was.RateBP, &was.Cap, &was.CapCurrency, &will.RateBP, &will.Cap, &will.CapCurrency); err != nil {
			return err
		}
		if in.RateBP != nil {
			will = feeTerms{RateBP: *in.RateBP, Cap: in.Cap, CapCurrency: in.CapCurrency}
		}
		if will.RateBP == 0 {
			will = feeTerms{}
		}
		if was.RateBP == 0 {
			was = feeTerms{}
		}
		if will.more(was) && from == to {
			from, to = was, will
		}
		return nil
	})
	return from, to, err
}

// feeRaiseLater looks at the rates to come after one just saved: 4% from
// the day after tomorrow was no higher than today's 5%, and is once 1%
// begins tomorrow. Such a one is higher from its first day like any other:
// told, and refused when it begins within the 7 days.
func feeRaiseLater(ctx context.Context, tx pgx.Tx, kind, source string, start, now time.Time) error {
	var ids []int64
	err := rowsEach(ctx, tx, `SELECT f.id, f.starts_at, b.rate_bp, b.cap, b.cap_currency, COALESCE(v.rate_bp, 0), COALESCE(v.cap, 0),
			COALESCE(v.cap_currency, '')
		FROM fee_rates f CROSS JOIN LATERAL (SELECT DISTINCT upper(s.country_code) AS c, s.merchant_id AS m FROM branches s
				WHERE f.scope = 'merchant' AND s.merchant_id = f.merchant_id AND s.deleted_at IS NULL
			UNION ALL SELECT f.country, NULL WHERE f.scope <> 'merchant') x
			CROSS JOIN LATERAL fee_rate_at(x.m, x.c, $1, $2, f.starts_at - interval '1 microsecond') b
			LEFT JOIN LATERAL fee_rate_at(x.m, x.c, $1, $2, f.starts_at) v ON true
		WHERE f.kind = $1 AND f.source = $2 AND f.cancelled_at IS NULL AND NOT f.raise AND f.starts_at > $3
			AND (b.ends_at IS NULL OR b.ends_at > f.starts_at)
		ORDER BY f.starts_at, f.id`, []any{kind, source, start}, func(r pgx.Rows) error {
		var id int64
		var from time.Time
		var was, will feeTerms
		if err := r.Scan(&id, &from, &was.RateBP, &was.Cap, &was.CapCurrency, &will.RateBP, &will.Cap, &will.CapCurrency); err != nil {
			return err
		}
		if !will.more(was) {
			return nil
		}
		if from.Before(now.Add(feeRaiseNotice)) {
			return errFeeRaise(kind, was, will, now)
		}
		ids = append(ids, id)
		return nil
	})
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE fee_rates SET raise = true WHERE id = ANY($1)`, ids)
	return err
}

// errFeeRaise: a higher rate would begin before the stores heard of it.
func errFeeRaise(kind string, from, to feeTerms, now time.Time) error {
	return ErrD(http.StatusUnprocessableEntity, "FEE_RAISE_NOTICE",
		"a higher rate begins at least 7 days from now, so that the stores hear of it first",
		map[string]any{"kind": kind, "from": from, "to": to, "earliest": now.Add(feeRaiseNotice)})
}

// CancelFeeRate calls off a rate that has not begun.
func (a *App) CancelFeeRate(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var begun, off bool
		err := tx.QueryRow(ctx, `SELECT starts_at <= now(), cancelled_at IS NOT NULL FROM fee_rates WHERE id=$1 FOR UPDATE`, id).
			Scan(&begun, &off)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if off {
			return nil
		}
		if begun {
			return Err(http.StatusConflict, "FEE_RATE_BEGUN", "this rate counts already: set another instead")
		}
		if _, err := tx.Exec(ctx, `UPDATE fee_rates SET cancelled_at=now(), cancelled_by=$2 WHERE id=$1`, id, actor.ID); err != nil {
			return wrap("call off fee rate", err)
		}
		return adminAudit(ctx, tx, actor, "fee_rate.cancelled", "fee_rate", id, nil)
	})
}

// ---- a merchant's fees ----

// FeeBySource is the fees of orders from one source in a period.
type FeeBySource struct {
	Source string `json:"source"`
	Orders int    `json:"orders"`
	Fee    int64  `json:"fee"`
}

// FeeBook is a merchant's platform fees in one currency.
type FeeBook struct {
	Currency string `json:"currency"`
	// Due is what the merchant owes the platform now; below 0, what it
	// paid ahead.
	Due int64 `json:"due"`
	// Month: the fees booked this month (charged less given back), all
	// together and by where the orders were placed.
	MonthFee int64         `json:"month_fee"`
	Month    []FeeBySource `json:"month"`
	// Waiting: the payments the merchant sent that the platform has not
	// decided yet, and what they come to. They are not booked: Due does
	// not count them.
	Waiting       int   `json:"waiting"`
	WaitingAmount int64 `json:"waiting_amount"`
	// LastPaid is the last payment the platform confirmed.
	LastPaid   int64      `json:"last_paid,omitempty"`
	LastPaidAt *time.Time `json:"last_paid_at,omitempty"`
	FeeBookLimit
}

// FeeBookLimit is where a book stands against its limit (FW12–FW14).
type FeeBookLimit struct {
	// Limit: what the merchant may owe in this currency before it can only
	// look; nil when the platform set none. Own: it is a limit of this
	// merchant's own, until OwnUntil when that is set.
	Limit    *int64     `json:"limit,omitempty"`
	Own      bool       `json:"own,omitempty"`
	OwnUntil *time.Time `json:"own_until,omitempty"`
	OwnNote  string     `json:"own_note,omitempty"` // the platform's page only
	// Warn1 and Warn2: the two reminders, in percent of the limit; Level is
	// which of them what is owed has reached (0, 1, 2).
	Warn1 int `json:"warn1,omitempty"`
	Warn2 int `json:"warn2,omitempty"`
	Level int `json:"level"`
	// OverdueDays: how long the oldest unpaid fee may stand (0: no such
	// rule), Small: what is too little to be stopped for that. OldestAt is
	// when the oldest part of what is owed was booked.
	OverdueDays int        `json:"overdue_days,omitempty"`
	Small       int64      `json:"small,omitempty"`
	OldestAt    *time.Time `json:"oldest_at,omitempty"`
	// Locked: this book stopped the merchant, for LockWhy (limit, overdue),
	// at LockedAt. It ends when the book is paid off.
	Locked   bool       `json:"locked"`
	LockWhy  string     `json:"lock_why,omitempty"`
	LockedAt *time.Time `json:"locked_at,omitempty"`
	// GraceUntil: the limit went down below what is owed; the book is not
	// stopped for it before then.
	GraceUntil *time.Time `json:"grace_until,omitempty"`
}

// FeeRateNow is what a store's orders of a kind from a source are charged now.
type FeeRateNow struct {
	Kind   string     `json:"kind"`
	Source string     `json:"source"`
	RateBP int        `json:"rate_bp"`
	Cap    int64      `json:"cap"`
	Scope  string     `json:"scope"` // whose rate it is: default, country, merchant
	EndsAt *time.Time `json:"ends_at,omitempty"`
	// NextBP and NextCap: what is asked from NextFrom on, the first time it
	// is something else than now, whatever changes it.
	NextBP   *int       `json:"next_bp,omitempty"`
	NextCap  int64      `json:"next_cap,omitempty"`
	NextFrom *time.Time `json:"next_from,omitempty"`
}

// FeeSummary is the store's 平台服务费 page: its merchant's books (one for
// the whole merchant, all its stores), and the rates that count for this
// store's orders now.
type FeeSummary struct {
	MerchantID   int64        `json:"merchant_id"`
	MerchantName string       `json:"merchant_name"`
	Stores       int          `json:"stores"`
	Currency     string       `json:"currency"` // the store's
	Timezone     string       `json:"timezone"`
	Books        []FeeBook    `json:"books"`
	Rates        []FeeRateNow `json:"rates"`
	// Stopped: one of the books stopped the merchant. Locked: it can only
	// look now, which is Stopped unless the platform lets it through until
	// PassUntil (PassNote and PassBy: why and who, the platform's page only).
	Stopped   bool       `json:"stopped"`
	Locked    bool       `json:"locked"`
	PassUntil *time.Time `json:"pass_until,omitempty"`
	PassNote  string     `json:"pass_note,omitempty"`
	PassBy    string     `json:"pass_by,omitempty"`
	// Events: what happened for what it owes, the newest first (the
	// reminders, stopped, working again, let through).
	Events []FeeEventRow `json:"events"`
}

// FeeSummary is what a store sees of its merchant's platform fees.
func (a *App) FeeSummary(ctx context.Context, branchID int64) (*FeeSummary, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out, err := a.feeSummary(ctx, b.MerchantID)
	if err != nil {
		return nil, err
	}
	out.Currency, out.Timezone = b.Currency, b.Timezone
	if !slices.ContainsFunc(out.Books, func(k FeeBook) bool { return k.Currency == b.Currency }) {
		out.Books = append([]FeeBook{{Currency: b.Currency, Month: []FeeBySource{}}}, out.Books...)
	}
	if err := a.feeLockView(ctx, out, false); err != nil {
		return nil, err
	}
	// the rates for this store's orders, the kinds it takes
	err = rowsEach(ctx, a.DB, `SELECT k.kind, s.source, COALESCE(r.rate_bp, 0),
			CASE WHEN r.rate_bp > 0 AND r.cap_currency = b.currency THEN r.cap ELSE 0 END, COALESCE(r.scope, 'default'), r.ends_at,
			n.rate_bp, n.cap, n.at
		FROM branches b CROSS JOIN unnest(ARRAY['goods', 'service', 'parcel']) WITH ORDINALITY k(kind, kn)
			CROSS JOIN unnest(ARRAY['mall', 'web', 'dine_in', 'staff', 'walk_in', 'platform']) WITH ORDINALITY s(source, sn)
			LEFT JOIN LATERAL fee_rate_at(b.merchant_id, b.country_code, k.kind, s.source, now()) r ON true
			-- a rate to come may change nothing for this store, and what does
			-- change it may be an own rate running out
			LEFT JOIN LATERAL (SELECT c.at, COALESCE(y.rate_bp, 0) AS rate_bp,
					CASE WHEN y.rate_bp > 0 AND y.cap_currency = b.currency THEN y.cap ELSE 0 END AS cap
				FROM (SELECT x.starts_at AS at FROM fee_rates x WHERE x.kind = k.kind AND x.source = s.source AND x.cancelled_at IS NULL
						AND (x.scope = 'default' OR (x.scope = 'country' AND x.country = upper(b.country_code))
							OR (x.scope = 'merchant' AND x.merchant_id = b.merchant_id))
					UNION SELECT x.ends_at FROM fee_rates x WHERE x.kind = k.kind AND x.source = s.source AND x.cancelled_at IS NULL
						AND x.scope = 'merchant' AND x.merchant_id = b.merchant_id) c
					LEFT JOIN LATERAL fee_rate_at(b.merchant_id, b.country_code, k.kind, s.source, c.at) y ON true
				WHERE c.at > now() AND (COALESCE(y.rate_bp, 0), CASE WHEN y.rate_bp > 0 AND y.cap_currency = b.currency THEN y.cap ELSE 0 END)
					IS DISTINCT FROM (COALESCE(r.rate_bp, 0), CASE WHEN r.rate_bp > 0 AND r.cap_currency = b.currency THEN r.cap ELSE 0 END)
				ORDER BY c.at LIMIT 1) n ON true
		WHERE b.id = $1 ORDER BY k.kn, s.sn`, []any{branchID}, func(r pgx.Rows) error {
		var x FeeRateNow
		var cap *int64
		if err := r.Scan(&x.Kind, &x.Source, &x.RateBP, &x.Cap, &x.Scope, &x.EndsAt, &x.NextBP, &cap, &x.NextFrom); err != nil {
			return err
		}
		if cap != nil {
			x.NextCap = *cap
		}
		out.Rates = append(out.Rates, x)
		return nil
	})
	return out, err
}

// AdminFeeMerchant is a merchant's platform fees as the platform sees them.
func (a *App) AdminFeeMerchant(ctx context.Context, merchantID int64) (*FeeSummary, error) {
	out, err := a.feeSummary(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	return out, a.feeLockView(ctx, out, true)
}

func (a *App) feeSummary(ctx context.Context, merchantID int64) (*FeeSummary, error) {
	out := &FeeSummary{MerchantID: merchantID, Books: []FeeBook{}, Rates: []FeeRateNow{}}
	var month time.Time // when this month began for the book
	err := a.DB.QueryRow(ctx, `SELECT m.name, (SELECT count(*) FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL)::int,
		COALESCE(wallet_book_tz(-m.id), 'UTC'), `+feeMonthStart("m.id")+` FROM merchants m WHERE m.id = $1`, merchantID).
		Scan(&out.MerchantName, &out.Stores, &out.Timezone, &month)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	byCur := map[string]int{}
	if err := rowsEach(ctx, a.DB, `SELECT w.currency, w.balance FROM wallet_accounts w WHERE w.kind = 'fee_due' AND w.merchant_id = $1
		ORDER BY w.currency`, []any{merchantID}, func(r pgx.Rows) error {
		k := FeeBook{Month: []FeeBySource{}}
		if err := r.Scan(&k.Currency, &k.Due); err != nil {
			return err
		}
		byCur[k.Currency] = len(out.Books)
		out.Books = append(out.Books, k)
		return nil
	}); err != nil {
		return nil, err
	}
	// the payments: those that wait for the platform, and the last one booked
	if err := rowsEach(ctx, a.DB, `SELECT p.currency, count(*) FILTER (WHERE p.status = 'submitted')::int,
			COALESCE(sum(p.amount) FILTER (WHERE p.status = 'submitted'), 0)::bigint,
			(array_agg(p.confirmed ORDER BY p.decided_at DESC) FILTER (WHERE p.status = 'confirmed'))[1],
			max(p.decided_at) FILTER (WHERE p.status = 'confirmed')
		FROM fee_payments p WHERE p.merchant_id = $1 GROUP BY 1`, []any{merchantID}, func(r pgx.Rows) error {
		var cur string
		var n int
		var sum int64
		var last *int64
		var at *time.Time
		if err := r.Scan(&cur, &n, &sum, &last, &at); err != nil {
			return err
		}
		if i, ok := byCur[cur]; ok {
			k := &out.Books[i]
			k.Waiting, k.WaitingAmount, k.LastPaidAt = n, sum, at
			if last != nil {
				k.LastPaid = *last
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// this month, from the books: what was charged less what went back
	err = rowsEach(ctx, a.DB, `SELECT j.currency, f.source, count(*) FILTER (WHERE j.kind = 'fee_charge')::int, sum(p.amount)::bigint
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id AND w.kind = 'fee_due'
			JOIN order_fees f ON f.order_id = j.order_id
		WHERE j.merchant_id = $1 AND j.kind IN ('fee_charge', 'fee_return') AND j.created_at >= $2
		GROUP BY 1, 2 ORDER BY 1, array_position(ARRAY['mall', 'web', 'dine_in', 'staff', 'walk_in', 'platform'], f.source)`,
		[]any{merchantID, month}, func(r pgx.Rows) error {
			var cur string
			var s FeeBySource
			if err := r.Scan(&cur, &s.Source, &s.Orders, &s.Fee); err != nil {
				return err
			}
			i, ok := byCur[cur]
			if !ok {
				return nil
			}
			out.Books[i].Month = append(out.Books[i].Month, s)
			out.Books[i].MonthFee += s.Fee
			return nil
		})
	return out, err
}

// ---- the lines ----

// FeeLine is one line of a merchant's fee book: a completed order's fee,
// what a refund took off one, a payment, or one of the platform's own
// changes (docs/PLATFORM_FEE_DESIGN.md §6).
type FeeLine struct {
	ID        int64     `json:"id"`
	JournalID int64     `json:"journal_id"`
	Kind      string    `json:"kind"` // one of feeLineKinds
	At        time.Time `json:"at"`
	// Amount is what the line did to what the merchant owes: above 0 it
	// owes more (a fee, a payment taken back, a correction up, paid ahead
	// paid back), below 0 less.
	Amount       int64  `json:"amount"`
	DueAfter     int64  `json:"due_after"` // what the merchant owed after it
	Currency     string `json:"currency"`
	MerchantID   int64  `json:"merchant_id"`
	MerchantName string `json:"merchant_name,omitempty"`
	BranchID     int64  `json:"branch_id"`
	BranchName   string `json:"branch_name"`
	OrderID      int64  `json:"order_id"`
	OrderNo      string `json:"order_no"`
	PublicNo     string `json:"public_no"`
	OrderKind    string `json:"order_kind"`
	Source       string `json:"source"`
	RateBP       int    `json:"rate_bp"`
	// Base is what the fee was worked out on: at the charge, the order as
	// completed; at a return, what was left of it after the refund.
	Base     int64 `json:"base"`
	RefundID int64 `json:"refund_id,omitempty"`
	// Note is what was written with a payment or a change of the platform's.
	Note string `json:"note,omitempty"`
}

// feeLineKinds are the kinds of journal that move what a merchant owes.
var feeLineKinds = []string{"fee_charge", "fee_return", "fee_pay", "fee_pay_revoke", "fee_offset", "fee_offset_revoke", "fee_waive",
	"fee_adjust", "fee_refund"}

// FeeLineFilter says which lines: a merchant's (0: every merchant's, for the
// platform), those booked at one store, one currency, one kind, between two
// days (in tz), before a line (to page).
type FeeLineFilter struct {
	MerchantID, BranchID int64
	// Branches: the fees of the orders of these stores only (a head office
	// that does not reach every store), and everything else of the book.
	Branches       []int64
	Currency, Kind string
	From, To       string
	Before         int64
	Limit          int
	tz             string
}

// FeeLineList is a page of lines, newest first.
type FeeLineList struct {
	Lines []FeeLine `json:"lines"`
	More  bool      `json:"more"`
}

const feeLinePage = 100

func (a *App) feeLines(ctx context.Context, f FeeLineFilter) (*FeeLineList, error) {
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	books := []string{`w.kind = 'fee_due'`} // whose books
	var which []string                      // which of their journals
	if f.MerchantID != 0 {
		books = append(books, `w.merchant_id = `+arg(f.MerchantID))
	}
	if f.Currency != "" {
		books = append(books, `w.currency = `+arg(f.Currency))
	}
	if f.BranchID != 0 {
		// a store reads the fees of its own orders and what was corrected on
		// them, and everything else of the book (payments, what the platform
		// changed on no order): that is the merchant's, whichever store is
		// named on it
		which = append(which, `(j.branch_id = `+arg(f.BranchID)+` OR j.order_id IS NULL)`)
	} else if f.Branches != nil {
		which = append(which, `(j.branch_id = ANY(`+arg(f.Branches)+`) OR j.order_id IS NULL)`)
	}
	if f.Kind != "" {
		if !slices.Contains(feeLineKinds, f.Kind) {
			return nil, ErrValidation("kind is one of " + strings.Join(feeLineKinds, ", "))
		}
		which = append(which, `j.kind = `+arg(f.Kind))
	}
	days := f.From != "" || f.To != ""
	if days {
		// one of the two alone is every day from it on, or up to it: the page
		// and the file said nothing of a day alone and gave every line
		// (review d70f746 F18-13)
		if f.From != "" && f.To != "" {
			if err := billDays(f.From, f.To); err != nil {
				return nil, err
			}
		} else if err := billDays(f.From+f.To, f.From+f.To); err != nil {
			return nil, err
		} else if f.From == "" {
			f.From = "2000-01-01"
		} else {
			f.To = "9999-12-31"
		}
		tz := f.tz
		if tz == "" {
			tz = "UTC"
		}
		which = append(which, onDays("j.created_at", arg(tz), arg(f.From), arg(f.To)))
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = feeLinePage
	}
	before := ""
	if f.Before > 0 {
		before = ` AND p.id < ` + arg(f.Before)
	}
	most := arg(limit + 1)
	// The page's lines are found first, then what they say is read. Of some
	// days, or of a kind there are few of: among the merchants' journals.
	// Otherwise the newest of each book, put together: a book's lines are in
	// order in its index, so that a page does not go over everything it ever
	// held (docs/RECOMPUTE_DESIGN.md CF5).
	page := `SELECT x.id FROM wallet_accounts w CROSS JOIN LATERAL (SELECT p.id FROM wallet_postings p`
	if len(which) > 0 {
		page += ` JOIN wallet_journals j ON j.id = p.journal_id`
	}
	page += ` WHERE ` + strings.Join(append([]string{`p.account_id = w.id` + before}, which...), " AND ") + ` ORDER BY p.id DESC LIMIT ` + most + `) x
		WHERE ` + strings.Join(books, " AND ") + ` ORDER BY x.id DESC LIMIT ` + most
	if days || (f.Kind != "" && f.Kind != "fee_charge") {
		page = `SELECT p.id FROM wallet_accounts w JOIN wallet_journals j ON j.merchant_id = w.merchant_id
			JOIN wallet_postings p ON p.journal_id = j.id AND p.account_id = w.id` + before + `
			WHERE ` + strings.Join(append(books, which...), " AND ") + ` ORDER BY p.id DESC LIMIT ` + most
	}
	out := &FeeLineList{Lines: []FeeLine{}}
	err := rowsEach(ctx, a.DB, `SELECT p.id, j.id, j.kind, j.created_at, p.amount, p.balance_after, w.currency, w.merchant_id, m.name,
			COALESCE(j.branch_id, 0), COALESCE(b.name, ''), COALESCE(j.order_id, 0), COALESCE(o.order_no, ''), COALESCE(o.public_no, ''),
			COALESCE(f.kind, ''), COALESCE(f.source, ''), COALESCE(f.rate_bp, 0),
			CASE WHEN j.kind = 'fee_return' THEN COALESCE(r.base, 0) ELSE COALESCE(f.base, 0) END, COALESCE(j.refund_id, 0),
			CASE WHEN j.kind IN ('fee_charge', 'fee_return') THEN '' ELSE COALESCE(j.note, '') END
		FROM (`+page+`) q JOIN wallet_postings p ON p.id = q.id
			JOIN wallet_accounts w ON w.id = p.account_id JOIN wallet_journals j ON j.id = p.journal_id
			JOIN merchants m ON m.id = w.merchant_id LEFT JOIN branches b ON b.id = j.branch_id
			LEFT JOIN orders o ON o.id = j.order_id LEFT JOIN order_fees f ON f.order_id = j.order_id
			LEFT JOIN order_fee_returns r ON r.refund_id = j.refund_id
		ORDER BY p.id DESC`, args, func(r pgx.Rows) error {
		var l FeeLine
		if err := r.Scan(&l.ID, &l.JournalID, &l.Kind, &l.At, &l.Amount, &l.DueAfter, &l.Currency, &l.MerchantID, &l.MerchantName,
			&l.BranchID, &l.BranchName, &l.OrderID, &l.OrderNo, &l.PublicNo, &l.OrderKind, &l.Source, &l.RateBP, &l.Base,
			&l.RefundID, &l.Note); err != nil {
			return err
		}
		out.Lines = append(out.Lines, l)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out.Lines) > limit {
		out.Lines, out.More = out.Lines[:limit], true
	}
	return out, nil
}

// FeeLines lists the lines of the store's merchant's fee book that were
// booked at this store, days in the store's time zone.
func (a *App) FeeLines(ctx context.Context, branchID int64, f FeeLineFilter) (*FeeLineList, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	f.MerchantID, f.BranchID, f.tz = b.MerchantID, b.ID, b.Timezone
	l, err := a.feeLines(ctx, f)
	if err != nil {
		return nil, err
	}
	for i := range l.Lines {
		l.Lines[i].MerchantName = "" // the store's own
	}
	return l, nil
}

// AdminFeeLines lists fee lines for the platform: every merchant's, or one's.
func (a *App) AdminFeeLines(ctx context.Context, f FeeLineFilter) (*FeeLineList, error) {
	f.BranchID = 0
	if f.MerchantID != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE(wallet_book_tz(-$1::bigint), 'UTC')`, f.MerchantID).Scan(&f.tz); err != nil {
			return nil, err
		}
	}
	return a.feeLines(ctx, f)
}

// ---- the platform's list of merchants ----

// AdminFeeRow is a merchant's fee book of one currency on the platform's page.
type AdminFeeRow struct {
	MerchantID   int64  `json:"merchant_id"`
	MerchantName string `json:"merchant_name"`
	Deleted      bool   `json:"deleted"`
	Stores       int    `json:"stores"`
	Country      string `json:"country"`
	Currency     string `json:"currency"`
	Due          int64  `json:"due"`
	MonthFee     int64  `json:"month_fee"`
	MallOrders   int    `json:"mall_orders"`
	MallFee      int64  `json:"mall_fee"`
	WebOrders    int    `json:"web_orders"`
	WebFee       int64  `json:"web_fee"`
	OtherFee     int64  `json:"other_fee"`
	// OwnRate: the platform set this merchant a rate of its own that counts now.
	OwnRate bool `json:"own_rate"`
	// Limit: what it may owe in this currency (nil: none set), OwnLimit: a
	// limit of its own; Level: the first or second reminder was reached.
	// Locked: this book stopped the merchant; PassUntil: the platform lets
	// the merchant through until then. OldestAt: when the oldest part of
	// what it owes was booked.
	Limit     *int64     `json:"limit,omitempty"`
	OwnLimit  bool       `json:"own_limit,omitempty"`
	Level     int        `json:"level"`
	Locked    bool       `json:"locked"`
	PassUntil *time.Time `json:"pass_until,omitempty"`
	OldestAt  *time.Time `json:"oldest_at,omitempty"`
}

// AdminFeeTotal adds the rows of one currency up.
type AdminFeeTotal struct {
	Currency  string `json:"currency"`
	Merchants int    `json:"merchants"`
	MonthFee  int64  `json:"month_fee"`
	Owed      int64  `json:"owed"`    // what merchants owe
	Prepaid   int64  `json:"prepaid"` // what merchants paid ahead
}

// AdminFeeBoard is the platform's 商户欠费 list.
type AdminFeeBoard struct {
	Rows   []AdminFeeRow   `json:"rows"`
	Totals []AdminFeeTotal `json:"totals"`
	// Stopped: how many merchants a book has stopped (those let through
	// included); Near: how many others reached a reminder. Of all the
	// merchants, whatever was searched for.
	Stopped int `json:"stopped"`
	Near    int `json:"near"`
}

// AdminFees lists every merchant that has a fee book, those owing most
// first; q finds a merchant by its name.
func (a *App) AdminFees(ctx context.Context, q string) (*AdminFeeBoard, error) {
	out := &AdminFeeBoard{Rows: []AdminFeeRow{}, Totals: []AdminFeeTotal{}}
	q = strings.TrimSpace(q)
	byCur := map[string]int{}
	err := rowsEach(ctx, a.DB, `SELECT m.id, m.name, m.deleted_at IS NOT NULL,
			(SELECT count(*) FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL)::int,
			COALESCE((SELECT upper(b.country_code) FROM branches b WHERE b.merchant_id = m.id AND b.currency = w.currency
				ORDER BY b.deleted_at IS NOT NULL, b.id LIMIT 1), ''),
			w.currency, w.balance, COALESCE(mon.fee, 0), COALESCE(mon.mall_n, 0), COALESCE(mon.mall_fee, 0),
			COALESCE(mon.web_n, 0), COALESCE(mon.web_fee, 0), COALESCE(mon.other_fee, 0),
			EXISTS (SELECT 1 FROM fee_rates r WHERE r.scope = 'merchant' AND r.merchant_id = m.id AND r.cancelled_at IS NULL
				AND r.starts_at <= now() AND r.rate_bp IS NOT NULL AND (r.ends_at IS NULL OR r.ends_at > now())
				AND NOT EXISTS (SELECT 1 FROM fee_rates x WHERE x.scope = 'merchant' AND x.merchant_id = m.id AND x.kind = r.kind
					AND x.source = r.source AND x.cancelled_at IS NULL AND x.starts_at <= now()
					AND (x.starts_at, x.id) > (r.starts_at, r.id))),
			fee_limit_of(m.id, w.currency), EXISTS (SELECT 1 FROM fee_merchant_limits ml WHERE ml.merchant_id = m.id
				AND ml.currency = w.currency AND (ml.until IS NULL OR ml.until > now())),
			COALESCE(fl.warn1_pct, 70), COALESCE(fl.warn2_pct, 90), fs.locked_at IS NOT NULL,
			CASE WHEN m.fee_pass_until > now() THEN m.fee_pass_until END, CASE WHEN w.balance > 0 THEN fee_oldest_unpaid(w.id) END
		FROM wallet_accounts w JOIN merchants m ON m.id = w.merchant_id
		LEFT JOIN fee_limits fl ON fl.currency = w.currency
		LEFT JOIN fee_book_states fs ON fs.merchant_id = m.id AND fs.currency = w.currency
		-- when each book's month began is worked out once, and only that
		-- month's journals are read (docs/RECOMPUTE_DESIGN.md CF5)
		CROSS JOIN LATERAL (SELECT `+feeMonthStart("m.id")+` AS start OFFSET 0) month
		LEFT JOIN LATERAL (SELECT sum(j.amount)::bigint AS fee,
				count(*) FILTER (WHERE j.kind = 'fee_charge' AND f.source = 'mall')::int AS mall_n,
				COALESCE(sum(j.amount) FILTER (WHERE f.source = 'mall'), 0)::bigint AS mall_fee,
				count(*) FILTER (WHERE j.kind = 'fee_charge' AND f.source = 'web')::int AS web_n,
				COALESCE(sum(j.amount) FILTER (WHERE f.source = 'web'), 0)::bigint AS web_fee,
				COALESCE(sum(j.amount) FILTER (WHERE f.source NOT IN ('mall', 'web')), 0)::bigint AS other_fee
			FROM (SELECT x.kind, x.order_id, (SELECT sum(p.amount) FROM wallet_postings p WHERE p.journal_id = x.id AND p.account_id = w.id) AS amount
					FROM wallet_journals x WHERE x.merchant_id = w.merchant_id AND x.currency = w.currency
						AND x.kind IN ('fee_charge', 'fee_return') AND x.created_at >= month.start OFFSET 0) j
				JOIN order_fees f ON f.order_id = j.order_id) mon ON true
		WHERE w.kind = 'fee_due' AND ($1 = '' OR m.name ILIKE '%' || $1 || '%')
		ORDER BY w.balance DESC, m.id, w.currency`, []any{q}, func(r pgx.Rows) error {
		var x AdminFeeRow
		var l feeLimit
		if err := r.Scan(&x.MerchantID, &x.MerchantName, &x.Deleted, &x.Stores, &x.Country, &x.Currency, &x.Due, &x.MonthFee,
			&x.MallOrders, &x.MallFee, &x.WebOrders, &x.WebFee, &x.OtherFee, &x.OwnRate, &x.Limit, &x.OwnLimit, &l.Warn1, &l.Warn2,
			&x.Locked, &x.PassUntil, &x.OldestAt); err != nil {
			return err
		}
		if x.Limit != nil {
			l.Limit = *x.Limit
			x.Level = l.warnLevel(x.Due)
		}
		out.Rows = append(out.Rows, x)
		i, ok := byCur[x.Currency]
		if !ok {
			i = len(out.Totals)
			byCur[x.Currency] = i
			out.Totals = append(out.Totals, AdminFeeTotal{Currency: x.Currency})
		}
		t := &out.Totals[i]
		t.Merchants++
		t.MonthFee += x.MonthFee
		if x.Due > 0 {
			t.Owed += x.Due
		} else {
			t.Prepaid -= x.Due
		}
		return nil
	})
	slices.SortFunc(out.Totals, func(x, y AdminFeeTotal) int { return strings.Compare(x.Currency, y.Currency) })
	if err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT (SELECT count(DISTINCT s.merchant_id) FROM fee_book_states s WHERE s.locked_at IS NOT NULL)::int,
		(SELECT count(DISTINCT w.merchant_id) FROM wallet_accounts w LEFT JOIN fee_limits l ON l.currency = w.currency
			WHERE w.kind = 'fee_due' AND w.balance > 0 AND w.balance * 100 >= fee_limit_of(w.merchant_id, w.currency) * COALESCE(l.warn1_pct, 70)
				AND NOT EXISTS (SELECT 1 FROM fee_book_states s WHERE s.merchant_id = w.merchant_id AND s.locked_at IS NOT NULL))::int`).
		Scan(&out.Stopped, &out.Near)
	return out, err
}

// ---- one order, a period ----

// OrderFee is the platform's fee of one order as its store sees it.
type OrderFee struct {
	Source string `json:"source"`
	RateBP int    `json:"rate_bp"`
	Cap    int64  `json:"cap"`
	// State: charged (the order was completed: Fee is what it owes now,
	// Charged and Returned how that came about), estimate (not completed
	// yet: Base and Fee are what it would be charged as it is now), none
	// (cancelled, or completed and charged nothing).
	State    string `json:"state"`
	Base     int64  `json:"base"`
	Fee      int64  `json:"fee"`
	Charged  int64  `json:"charged"`
	Returned int64  `json:"returned"`
	// Adjusted is what the platform corrected on it (below 0: less).
	Adjusted  int64      `json:"adjusted"`
	ChargedAt *time.Time `json:"charged_at,omitempty"`
	Currency  string     `json:"currency"`
}

// OrderFeeOf is the platform's fee of the store's order; nil when the
// order has none (no rate when it was placed, or placed before fees).
func (a *App) OrderFeeOf(ctx context.Context, branchID, orderID int64) (*OrderFee, error) {
	var mine bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE id = $1 AND branch_id = $2)`, orderID, branchID).Scan(&mine); err != nil {
		return nil, err
	}
	if !mine {
		return nil, nil
	}
	m, err := a.orderFees(ctx, []int64{orderID})
	return m[orderID], err
}

// orderFees reads the platform's fee of each of these orders that has one
// (a rate when it was placed). One still to be charged is worked out as
// the order stands now, the way it will be when it is completed (FW6).
func (a *App) orderFees(ctx context.Context, ids []int64) (map[int64]*OrderFee, error) {
	out := map[int64]*OrderFee{}
	refundBase := map[int64]*int64{}
	var estimates []int64
	err := rowsEach(ctx, a.DB, `SELECT f.order_id, f.source, f.rate_bp, f.cap, COALESCE(f.refund_base, f.base), f.fee, f.charged, f.returned, f.adjusted, f.charged_at,
			f.currency, f.refund_base, o.acceptance_status IN ('rejected', 'cancelled')
		FROM order_fees f JOIN orders o ON o.id = f.order_id WHERE f.order_id = ANY($1) AND f.rate_bp <> 0 ORDER BY f.order_id`,
		[]any{ids}, func(r pgx.Rows) error {
			var f OrderFee
			var id int64
			var rb *int64
			var closed bool
			if err := r.Scan(&id, &f.Source, &f.RateBP, &f.Cap, &f.Base, &f.Fee, &f.Charged, &f.Returned, &f.Adjusted, &f.ChargedAt, &f.Currency, &rb, &closed); err != nil {
				return err
			}
			switch {
			case f.ChargedAt != nil && f.Charged > 0:
				f.State = "charged"
			case f.ChargedAt != nil || closed:
				f.State = "none"
			default:
				f.State = "estimate"
				estimates = append(estimates, id)
				refundBase[id] = rb
			}
			out[id] = &f
			return nil
		})
	if err != nil {
		return nil, err
	}
	for _, id := range estimates {
		base, _, err := storedFeeBase(ctx, a.DB, id)
		if err != nil {
			return nil, err
		}
		if rb := refundBase[id]; rb != nil {
			base = *rb
		}
		f := out[id]
		f.Base, f.Fee = base, pricing.PlatformFee(base, f.RateBP, f.Cap)
	}
	return out, nil
}

// FeePeriod is the store's part of its merchant's platform fees between two
// days, for the takings page (FW11): what was booked at the store, and what
// the merchant owes now.
type FeePeriod struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Currency string `json:"currency"`
	Orders   int    `json:"orders"`   // orders charged in the period
	Charged  int64  `json:"charged"`  // booked for them
	Returns  int    `json:"returns"`  // refunds that took something off a fee
	Returned int64  `json:"returned"` // given back
	// Corrections the platform made on the store's orders: how many, what
	// they come to (above 0: more owed).
	Adjusts  int   `json:"adjusts"`
	Adjusted int64 `json:"adjusted"`
	Net      int64 `json:"net"` // Charged − Returned + Adjusted
	// Due is what the whole merchant owes now in the store's currency
	// (below 0: paid ahead); Stores how many stores that is for.
	Due    int64 `json:"due"`
	Stores int   `json:"stores"`
}

// FeePeriod adds up the fee lines booked at the store between two of its days.
func (a *App) FeePeriod(ctx context.Context, branchID int64, from, to string) (*FeePeriod, error) {
	if err := billDays(from, to); err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out := &FeePeriod{From: from, To: to, Currency: b.Currency}
	err = a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE j.kind = 'fee_charge')::int,
			COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'fee_charge'), 0)::bigint,
			count(*) FILTER (WHERE j.kind = 'fee_return')::int,
			-COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'fee_return'), 0)::bigint,
			count(*) FILTER (WHERE j.kind = 'fee_adjust')::int,
			COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'fee_adjust'), 0)::bigint,
			COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.kind = 'fee_due' AND w.merchant_id = $2 AND w.currency = $3), 0),
			(SELECT count(*) FROM branches x WHERE x.merchant_id = $2 AND x.deleted_at IS NULL)::int
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			JOIN wallet_accounts w ON w.id = p.account_id AND w.kind = 'fee_due'
		WHERE j.branch_id = $1 AND j.merchant_id = $2 AND j.currency = $3
			AND (j.kind IN ('fee_charge', 'fee_return') OR (j.kind = 'fee_adjust' AND j.order_id IS NOT NULL))
			AND `+onDays("j.created_at", "$6", "$4", "$5"),
		b.ID, b.MerchantID, b.Currency, from, to, b.Timezone).
		Scan(&out.Orders, &out.Charged, &out.Returns, &out.Returned, &out.Adjusts, &out.Adjusted, &out.Due, &out.Stores)
	out.Net = out.Charged - out.Returned + out.Adjusted
	return out, err
}
