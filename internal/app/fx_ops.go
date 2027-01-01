package app

// 平台运营接口第四批上③ (docs/OPS_API_DESIGN.md §12, YY80–YY88): a key
// pushes the prices of the currencies the back office set to 接口推送 and
// reports a wrong price of any currency. The checks are the reads' own
// (fxIngestTx); what jumped too far, and every report, waits for a person in
// 系统 › 汇率 › 待确认: the API confirms nothing. Only the rates page shows
// these prices (HL45), so everything here is named fx….

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/fx"
)

const (
	// FxOpsPerMinute and FxOpsPerDay are a key's pushes and reports
	// together (YY88)
	FxOpsPerMinute = 2
	FxOpsPerDay    = 200
	// FxOpsRatesMax currencies are pushed in one call
	FxOpsRatesMax = 50
	// fxOpsBackDays: a push is of a day at most so many days back (YY82)
	fxOpsBackDays = 10
	// fxOpsPage of a key's held prices
	fxOpsPage = 50
)

var (
	fxErrSame = Err(http.StatusConflict, "NO_CHANGE", "that is the price kept for that day already")
	fxCcyRe   = regexp.MustCompile(`^[A-Z]{3}$`)
	// the platform's day (Manila's), for "not a day to come"
	fxOpsZone = time.FixedZone("PHT", 8*3600)
)

func fxErrNotPush(ccy string) error {
	return ErrD(http.StatusConflict, "FX_NOT_PUSH", ccy+" is read by the hour: only a currency the back office set to 接口推送 is pushed "+
		"(a wrong price of it is reported with POST /fx/corrections)", map[string]any{"ccy": ccy})
}

// FxOpsCurrency is a currency as a key reads it: where its prices come
// from, its last one.
type FxOpsCurrency struct {
	Code   string  `json:"code"`
	Name   string  `json:"name"`
	Major  bool    `json:"major"`
	Feed   string  `json:"feed"`
	Day    string  `json:"day,omitempty"`
	PerUSD float64 `json:"per_usd,omitempty"`
	Stale  bool    `json:"stale,omitempty"`
}

// FxOpsCurrencies is every currency the page knows, those pushed first.
func (a *App) FxOpsCurrencies(ctx context.Context) ([]FxOpsCurrency, error) {
	all, err := a.FxCurrencySettings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]FxOpsCurrency, 0, len(all))
	for _, c := range all {
		out = append(out, FxOpsCurrency{Code: c.Code, Name: c.Name, Major: c.Major, Feed: c.Feed, Day: c.Day, PerUSD: c.PerUSD, Stale: c.Stale})
	}
	slices.SortStableFunc(out, func(x, y FxOpsCurrency) int {
		return cmp.Compare(fxPushedFirst(x.Feed), fxPushedFirst(y.Feed))
	})
	return out, nil
}

func fxPushedFirst(feed string) int {
	if feed == "push" {
		return 0
	}
	return 1
}

// fxOpsDay is a day a key names: a weekday (HL19), not a day to come, and
// at most back days ago (0: any).
func fxOpsDay(field, s string, back int) (string, error) {
	t, ok := fx.ParseDay(strings.TrimSpace(s))
	if !ok {
		return "", OpenFieldError(field, "a date, YYYY-MM-DD")
	}
	day := fx.Day(t)
	if fx.Weekend(day) {
		return "", OpenFieldError(field, "a weekday: a Saturday or a Sunday has no prices")
	}
	now := time.Now().In(fxOpsZone)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if t.After(today) {
		return "", OpenFieldError(field, "not a day to come")
	}
	if back > 0 && t.Before(today.AddDate(0, 0, -back)) {
		return "", OpenFieldError(field, fmt.Sprintf("at most %d days ago", back))
	}
	return day, nil
}

func fxOpsPrice(field string, v float64) error {
	if !(v > 0) || v > 1e12 || math.IsInf(v, 0) {
		return OpenFieldError(field, "how much of the currency one US dollar is: above 0")
	}
	return nil
}

// fxOpsRoom is a key's room for one more push or report (YY88), the key
// held while it is told.
func fxOpsRoom(ctx context.Context, tx pgx.Tx, key *OpsKey) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_fx'), $1::int)`, key.ID); err != nil {
		return err
	}
	var minute, day int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE at > now() - interval '1 minute'), count(*)
		FROM ops_actions WHERE key_id = $1 AND action IN ('fx.push', 'fx.fix') AND at >= `+opsDayStart, key.ID).Scan(&minute, &day); err != nil {
		return err
	}
	if minute >= FxOpsPerMinute {
		return ErrD(http.StatusTooManyRequests, "OPS_LIMIT", fmt.Sprintf("at most %d pushes and reports a minute", FxOpsPerMinute),
			map[string]any{"limit": "fx_minute", "max": FxOpsPerMinute, "retry_after": 60})
	}
	if day >= FxOpsPerDay {
		return errOpsLimit("fx_day", FxOpsPerDay)
	}
	return nil
}

// FxPushIn is a push: a day's prices of the currencies the back office set
// to 接口推送 (YY82).
type FxPushIn struct {
	Day        string       `json:"day"`
	Rates      []FxPushRate `json:"rates"`
	SourceNote string       `json:"source_note"`
}

// FxPushRate is how much of a currency one US dollar is.
type FxPushRate struct {
	Ccy    string  `json:"ccy"`
	PerUSD float64 `json:"per_usd"`
}

// FxPushOut is what came of a push: each currency saved, held (it jumped
// too far: 待确认), same (the price kept), fixed (a person fixed that day,
// or is asked to) or discarded (a person threw that price out already).
type FxPushOut struct {
	Day   string       `json:"day"`
	Rates []FxPushDone `json:"rates"`
	Saved int          `json:"saved"`
	Held  int          `json:"held"`
}

// FxPushDone is one currency of a push.
type FxPushDone struct {
	Ccy    string  `json:"ccy"`
	PerUSD float64 `json:"per_usd"`
	Status string  `json:"status"`
}

// FxOpsPush keeps a day's pushed prices as the hourly read keeps the
// source's (YY82, YY83, YY86).
func (a *App) FxOpsPush(ctx context.Context, key *OpsKey, in FxPushIn) (*FxPushOut, error) {
	day, err := fxOpsDay("day", in.Day, fxOpsBackDays)
	if err != nil {
		return nil, err
	}
	if len(in.Rates) == 0 || len(in.Rates) > FxOpsRatesMax {
		return nil, OpenFieldError("rates", fmt.Sprintf("1 to %d currencies", FxOpsRatesMax))
	}
	note := strings.TrimSpace(in.SourceNote)
	if utf8.RuneCountInString(note) > 200 {
		return nil, OpenFieldError("source_note", "at most 200 characters")
	}
	codes := make([]string, 0, len(in.Rates))
	rows := make([]fx.Rate, 0, len(in.Rates))
	seen := map[string]bool{}
	for i, r := range in.Rates {
		c := strings.ToUpper(strings.TrimSpace(r.Ccy))
		if !fxCcyRe.MatchString(c) {
			return nil, OpenFieldError(fmt.Sprintf("rates[%d].ccy", i), "a currency's three letters")
		}
		if seen[c] {
			return nil, OpenFieldError(fmt.Sprintf("rates[%d].ccy", i), c+" twice")
		}
		seen[c] = true
		if err := fxOpsPrice(fmt.Sprintf("rates[%d].per_usd", i), r.PerUSD); err != nil {
			return nil, err
		}
		codes = append(codes, c)
		rows = append(rows, fx.Rate{Ccy: c, Day: day, PerUSD: r.PerUSD})
	}
	by := &fxPusher{keyID: key.ID, out: map[string]string{}}
	out := &FxPushOut{Day: day, Rates: []FxPushDone{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := fxOpsRoom(ctx, tx, key); err != nil {
			return err
		}
		feeds := map[string]string{}
		r, err := tx.Query(ctx, `SELECT code, feed FROM fx_currencies WHERE code = ANY($1)`, codes)
		if err != nil {
			return err
		}
		for r.Next() {
			var c, f string
			if err := r.Scan(&c, &f); err != nil {
				r.Close()
				return err
			}
			feeds[c] = f
		}
		r.Close()
		if err := r.Err(); err != nil {
			return err
		}
		for i, c := range codes {
			switch feeds[c] {
			case "push":
			case "":
				return OpenFieldError(fmt.Sprintf("rates[%d].ccy", i), "no such currency on the rates page")
			default:
				return fxErrNotPush(c)
			}
		}
		saved, _, err := a.fxIngestTx(ctx, tx, fx.Clean(rows), by)
		if err != nil {
			return err
		}
		// what waits for a person, also one that waited already at another
		// price (review bea0966 B53-14)
		held := 0
		for _, st := range by.out {
			if st == "held" {
				held++
			}
		}
		out.Saved, out.Held = saved, held
		if saved > 0 {
			if _, err := tx.Exec(ctx, `UPDATE fx_meta SET version = version + 1`); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fx_fetches (kind, source, ok, rows, held, note, ops_key_id)
			VALUES ('push', $1, true, $2, $3, $4, $5)`, truncate(key.Name, 100), saved, held, note, key.ID); err != nil {
			return err
		}
		if held > 0 {
			if err := a.fxTellSoon(ctx, tx, false); err != nil {
				return err
			}
		}
		return opsLog(ctx, tx, opsAct{KeyID: key.ID, Action: "fx.push", Kind: "fx",
			Detail: map[string]any{"day": day, "codes": codes, "saved": saved, "held": held, "note": note}})
	})
	if err != nil {
		return nil, err
	}
	for _, x := range rows {
		st := by.out[x.Ccy]
		if st == "" {
			st = "same"
		}
		out.Rates = append(out.Rates, FxPushDone{Ccy: x.Ccy, PerUSD: x.PerUSD, Status: st})
	}
	if out.Saved > 0 {
		fxForget()
	}
	return out, nil
}

// FxFixIn is a report that a day's price of a currency is wrong (YY84).
type FxFixIn struct {
	Ccy    string  `json:"ccy"`
	Day    string  `json:"day"`
	PerUSD float64 `json:"per_usd"`
	Reason string  `json:"reason"`
}

// FxOpsFix holds a report of a wrong price, of any currency, for a person
// to confirm or throw out: once confirmed, that day is the person's and
// the reads leave it (YY84). A report replaces what waited for that day.
func (a *App) FxOpsFix(ctx context.Context, key *OpsKey, in FxFixIn) (*FxHeld, error) {
	c := strings.ToUpper(strings.TrimSpace(in.Ccy))
	if !fxCcyRe.MatchString(c) {
		return nil, OpenFieldError("ccy", "a currency's three letters")
	}
	if c == "USD" {
		return nil, OpenFieldError("ccy", "the US dollar is what the prices are of")
	}
	day, err := fxOpsDay("day", in.Day, fxHistoryYears*366)
	if err != nil {
		return nil, err
	}
	if err := fxOpsPrice("per_usd", in.PerUSD); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if n := utf8.RuneCountInString(reason); n == 0 || n > 300 {
		return nil, OpenFieldError("reason", "why it is wrong, and where the right one is from: 1 to 300 characters")
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := fxOpsRoom(ctx, tx, key); err != nil {
			return err
		}
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fx_currencies WHERE code=$1)`, c).Scan(&known); err != nil {
			return err
		} else if !known {
			return OpenFieldError("ccy", "no such currency on the rates page")
		}
		if err := fxIngestLock(ctx, tx); err != nil {
			return err
		}
		// told against the day's own price, else the trading day before
		var prevDay *string
		var prev *float64
		err := tx.QueryRow(ctx, `SELECT day::text, per_usd FROM fx_rates WHERE src='blend' AND ccy=$1 AND day <= $2::date
			ORDER BY day DESC LIMIT 1`, c, day).Scan(&prevDay, &prev)
		if err != nil && !isNoRows(err) {
			return err
		}
		if prevDay != nil && *prevDay == day && fx.Same(*prev, in.PerUSD) {
			return fxErrSame
		}
		jump := 0.0
		if prev != nil {
			jump = fx.Jump(*prev, in.PerUSD)
		}
		if _, err := tx.Exec(ctx, `UPDATE fx_held SET status='replaced', updated_at=now()
			WHERE ccy=$1 AND day=$2 AND status='pending'`, c, day); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO fx_held (ccy, day, per_usd, prev_day, prev_per_usd, jump, kind, ops_key_id, reason)
			VALUES ($1, $2, $3, $4, $5, $6, 'fix', $7, $8) RETURNING id`, c, day, in.PerUSD, prevDay, prev, jump, key.ID, reason).
			Scan(&id); err != nil {
			return err
		}
		if err := a.fxTellSoon(ctx, tx, true); err != nil {
			return err
		}
		return opsLog(ctx, tx, opsAct{KeyID: key.ID, Action: "fx.fix", Kind: "fx_held", ObjectID: id,
			Detail: map[string]any{"ccy": c, "day": day, "per_usd": in.PerUSD, "reason": reason}})
	})
	if err != nil {
		return nil, err
	}
	return fxScanHeld(a.DB.QueryRow(ctx, `SELECT `+fxHeldCols+` FROM `+fxHeldFrom+` WHERE h.id=$1`, id))
}

// FxOpsHeld is what of a key's pushes and reports waited or waits for a
// person, newest first; status= one state (pending, confirmed, discarded,
// replaced).
func (a *App) FxOpsHeld(ctx context.Context, key *OpsKey, status string, offset int) ([]FxHeld, bool, error) {
	switch status {
	case "", "pending", "confirmed", "discarded", "replaced":
	default:
		return nil, false, OpenFieldError("status", "pending, confirmed, discarded or replaced")
	}
	rows, err := a.DB.Query(ctx, `SELECT `+fxHeldCols+` FROM `+fxHeldFrom+`
		WHERE h.ops_key_id = $1 AND ($2 = '' OR h.status = $2) ORDER BY h.created_at DESC, h.id DESC LIMIT $3 OFFSET $4`,
		key.ID, status, fxOpsPage+1, max(offset, 0))
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []FxHeld{}
	for rows.Next() {
		h, err := fxScanHeld(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, *h)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(out) > fxOpsPage
	if more {
		out = out[:fxOpsPage]
	}
	return out, more, nil
}

// fxStalePushed are the shown currencies set to 接口推送 without a price
// for over four trading days (YY85).
func (a *App) fxStalePushed(ctx context.Context) ([]string, error) {
	rows, err := a.DB.Query(ctx, `SELECT c.code, (SELECT max(day)::text FROM fx_rates r WHERE r.src='blend' AND r.ccy=c.code)
		FROM fx_currencies c WHERE c.feed = 'push' AND c.shown ORDER BY c.code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var code string
		var day *string
		if err := rows.Scan(&code, &day); err != nil {
			return nil, err
		}
		if day == nil || fxStale(*day) {
			out = append(out, code)
		}
	}
	return out, rows.Err()
}
