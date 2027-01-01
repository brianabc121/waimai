package app

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/fx"
)

// 汇率页: reading the prices (docs/EXCHANGE_RATE_DESIGN.md §11.1, §11.4).
// Every hour at five past, the last ten days of every currency are read
// again (late and corrected prices come in), checked against the trading
// day before and kept; the country's central banks' prices too. A price
// that jumped more than 3% (majors) or 8% is held back for the platform.
// After a failure the read is tried again 5 and 15 minutes later, then the
// next hour; 6 hours without a read alert the platform. On the first days
// the five years before are read back, a year each minute.

// fxCheckEvery is how often the worker looks whether a read is due.
const fxCheckEvery = time.Minute

// fxRecentDays is how many days back each hourly read goes.
const fxRecentDays = 10

// fxHistoryYears is how far back the history is read (HL18: five years).
const fxHistoryYears = 5

// fxNextHour is five past the next hour (or this one, before five past).
func fxNextHour(now time.Time) time.Time {
	t := now.Truncate(time.Hour).Add(5 * time.Minute)
	if !t.After(now) {
		t = t.Add(time.Hour)
	}
	return t
}

// fxToday is the day the sources' dates are compared with.
func fxToday() time.Time { return time.Now().UTC().Truncate(24 * time.Hour) }

// FxFetchDue reads the prices when the hour (or a retry) came: the worker
// calls it each minute. Of two workers only one claims the read.
func (a *App) FxFetchDue(ctx context.Context) (int, error) {
	var claimed bool
	err := a.DB.QueryRow(ctx, `UPDATE fx_meta SET next_at = now() + interval '10 minutes'
		WHERE next_at <= now() RETURNING true`).Scan(&claimed)
	if isNoRows(err) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	return a.fxFetch(ctx, "hourly")
}

// fxFetchResult is what one read did.
type fxFetchResult struct {
	rows, changed, held int
	notes               []string
}

// fxFetch reads the latest prices, the banks' and (once a day) the list of
// currencies, records the read and moves the next one.
func (a *App) fxFetch(ctx context.Context, kind string) (int, error) {
	start := time.Now()
	live, arch := a.fxSources()
	res, err := a.fxFetchOnce(ctx, live, arch)
	took := int(time.Since(start).Milliseconds())
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err != nil {
		var tries int
		var failSince time.Time
		if e := a.DB.QueryRow(ctx, `UPDATE fx_meta SET tries = tries + 1, last_try_at = now(),
				fail_since = COALESCE(fail_since, now()) RETURNING tries, fail_since`).Scan(&tries, &failSince); e != nil {
			return 0, e
		}
		next := fxNextHour(time.Now())
		switch tries {
		case 1:
			next = time.Now().Add(5 * time.Minute)
		case 2:
			next = time.Now().Add(15 * time.Minute)
		}
		if _, e := a.DB.Exec(ctx, `UPDATE fx_meta SET next_at=$1`, next); e != nil {
			return 0, e
		}
		a.fxRecordFetch(ctx, kind, live.Kind(), false, 0, 0, "", err.Error(), took)
		if time.Since(failSince) >= 6*time.Hour {
			a.fxAlert(ctx, "fail", fmt.Sprintf("汇率页：已经 %d 小时取不到汇率（%s）：%s",
				int(time.Since(failSince).Hours()), live.Kind(), truncate(err.Error(), 300)))
		}
		return 0, err
	}
	if _, err := a.DB.Exec(ctx, `UPDATE fx_meta SET tries = 0, last_try_at = now(), last_ok_at = now(), fail_since = NULL,
			next_at = $1`, fxNextHour(time.Now())); err != nil {
		return 0, err
	}
	a.fxRecordFetch(ctx, kind, live.Kind(), true, res.rows, res.held, strings.Join(res.notes, "; "), "", took)
	if _, err := a.DB.Exec(ctx, `DELETE FROM fx_fetches WHERE at < now() - interval '90 days'`); err != nil {
		return res.changed, err
	}
	a.fxTellHeld(ctx, false)
	a.fxTellHeld(ctx, true)
	a.fxAlertStale(ctx)
	return res.changed, nil
}

func (a *App) fxRecordFetch(ctx context.Context, kind, source string, ok bool, rows, held int, note, errText string, took int) {
	if _, err := a.DB.Exec(ctx, `INSERT INTO fx_fetches (kind, source, ok, rows, held, note, error, took_ms)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, kind, source, ok, rows, held, truncate(note, 1000), truncate(errText, 1000), took); err != nil {
		log.Printf("fx: record the read: %v", err)
	}
}

func (a *App) fxFetchOnce(ctx context.Context, live fx.Live, arch fx.Archive) (*fxFetchResult, error) {
	from := fxToday().AddDate(0, 0, -fxRecentDays)
	res := &fxFetchResult{}
	rows, err := live.Recent(ctx, from)
	switch {
	case errors.Is(err, fx.ErrNoTrading):
		// read, with nothing to keep: not a failure to tell of
		res.notes = append(res.notes, err.Error())
	case err != nil:
		return nil, err
	case len(rows) == 0:
		return nil, fmt.Errorf("%s: no prices", live.Kind())
	}
	res.rows = len(rows)
	if res.changed, res.held, err = a.fxIngest(ctx, rows); err != nil {
		return nil, err
	}
	// the central banks' own prices (HL36): a bank that fails is noted,
	// the read still counts
	banks, err := a.fxBanksInUse(ctx)
	if err != nil {
		return nil, err
	}
	for _, b := range banks {
		got, err := arch.Official(ctx, b.bank, from, b.codes)
		if err != nil {
			res.notes = append(res.notes, b.bank+": "+truncate(err.Error(), 120))
			continue
		}
		n, err := a.fxKeepOfficial(ctx, b.bank, got)
		if err != nil {
			return nil, err
		}
		res.changed += n
	}
	// the list of currencies, once a day
	var listDue bool
	if err := a.DB.QueryRow(ctx, `SELECT currencies_at IS NULL OR currencies_at < now() - interval '1 day' FROM fx_meta`).
		Scan(&listDue); err != nil {
		return nil, err
	}
	if listDue {
		if note := a.fxRefreshCurrencies(ctx, arch); note != "" {
			res.notes = append(res.notes, note)
		}
	}
	return res, nil
}

// fxIngest keeps the blend's prices: one the same as kept is skipped, one
// that jumped too far from the trading day before is held back (HL43),
// the rest are kept, replacing a different price of the same day. The
// source's reads leave the currencies a key pushes (YY81) and the days a
// person fixed or is asked to fix (YY84).
func (a *App) fxIngest(ctx context.Context, rows []fx.Rate) (changed, held int, err error) {
	return a.fxIngestBy(ctx, rows, nil)
}

// fxPusher is the key whose prices fxIngestBy takes (YY82, YY83): only of
// the currencies set to 接口推送, what jumped too far held as the key's;
// out is what came of each currency (saved, held, same, fixed).
type fxPusher struct {
	keyID int64
	out   map[string]string
}

func (a *App) fxIngestBy(ctx context.Context, rows []fx.Rate, by *fxPusher) (changed, held int, err error) {
	rows = fx.Clean(rows)
	if len(rows) == 0 {
		return 0, 0, nil
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var e error
		changed, held, e = a.fxIngestTx(ctx, tx, rows, by)
		if e != nil || changed == 0 {
			return e
		}
		// with the prices: a read that fails after this has still changed
		// what the pages show (review bea0966 B53-7)
		_, e = tx.Exec(ctx, `UPDATE fx_meta SET version = version + 1`)
		return e
	})
	return changed, held, err
}

// fxIngestLock lets one at a time keep prices, or a report of one: two that
// found nothing waiting for a day both put one in (review bea0966 B53-4).
func fxIngestLock(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('fx_ingest'))`)
	return err
}

// fxIngestTx is fxIngestBy's work, in the caller's transaction, of rows
// fx.Clean made.
func (a *App) fxIngestTx(ctx context.Context, tx pgx.Tx, rows []fx.Rate, by *fxPusher) (changed, held int, err error) {
	if len(rows) == 0 {
		return 0, 0, nil
	}
	if err := fxIngestLock(ctx, tx); err != nil {
		return 0, 0, err
	}
	heldKind, heldKey := "jump", int64(0)
	if by != nil {
		heldKind, heldKey = "push", by.keyID
	}
	told := func(ccy, what string) {
		if by != nil {
			by.out[ccy] = what
		}
	}
	majors := map[string]bool{}
	known := map[string]bool{}
	r, err := tx.Query(ctx, `SELECT code, major, feed FROM fx_currencies`)
	if err != nil {
		return 0, 0, err
	}
	for r.Next() {
		var code, feed string
		var major bool
		if err := r.Scan(&code, &major, &feed); err != nil {
			r.Close()
			return 0, 0, err
		}
		known[code], majors[code] = (feed == "push") == (by != nil), major
	}
	r.Close()
	if err := r.Err(); err != nil {
		return 0, 0, err
	}
	minDay := rows[0].Day
	first := map[string]string{} // each money's first day
	for _, x := range rows {
		if x.Day < minDay {
			minDay = x.Day
		}
		if d, ok := first[x.Ccy]; !ok || x.Day < d {
			first[x.Ccy] = x.Day
		}
	}
	// what is kept from a month before the first day on
	kept := map[string]map[string]float64{}
	r, err = tx.Query(ctx, `SELECT ccy, day::text, per_usd FROM fx_rates WHERE src='blend' AND day >= $1::date - 31`, minDay)
	if err != nil {
		return 0, 0, err
	}
	for r.Next() {
		var ccy, day string
		var v float64
		if err := r.Scan(&ccy, &day, &v); err != nil {
			r.Close()
			return 0, 0, err
		}
		if kept[ccy] == nil {
			kept[ccy] = map[string]float64{}
		}
		kept[ccy][day] = v
	}
	r.Close()
	if err := r.Err(); err != nil {
		return 0, 0, err
	}
	// one that stopped for longer is told against its last price, however old
	// it is (review bea0966 B53-11)
	var far []string
	for ccy, from := range first {
		near := false
		for d := range kept[ccy] {
			near = near || d < from
		}
		if !near {
			far = append(far, ccy)
		}
	}
	if len(far) > 0 {
		r, err = tx.Query(ctx, `SELECT DISTINCT ON (ccy) ccy, day::text, per_usd FROM fx_rates
			WHERE src='blend' AND ccy = ANY($1) AND day < $2::date - 31 ORDER BY ccy, day DESC`, far, minDay)
		if err != nil {
			return 0, 0, err
		}
		for r.Next() {
			var ccy, day string
			var v float64
			if err := r.Scan(&ccy, &day, &v); err != nil {
				r.Close()
				return 0, 0, err
			}
			if kept[ccy] == nil {
				kept[ccy] = map[string]float64{}
			}
			kept[ccy][day] = v
		}
		r.Close()
		if err := r.Err(); err != nil {
			return 0, 0, err
		}
	}
	type heldRow struct {
		id     int64
		status string
		v      float64
	}
	// a fix a person confirmed, or is asked to: theirs, not the reads'
	fixed := map[[2]string]bool{}
	r, err = tx.Query(ctx, `SELECT ccy, day::text FROM fx_held
		WHERE day >= $1::date AND kind = 'fix' AND status IN ('pending', 'confirmed')`, minDay)
	if err != nil {
		return 0, 0, err
	}
	for r.Next() {
		var ccy, day string
		if err := r.Scan(&ccy, &day); err != nil {
			r.Close()
			return 0, 0, err
		}
		fixed[[2]string{ccy, day}] = true
	}
	r.Close()
	if err := r.Err(); err != nil {
		return 0, 0, err
	}
	heldOf := map[[2]string][]heldRow{}
	r, err = tx.Query(ctx, `SELECT id, ccy, day::text, status, per_usd FROM fx_held
		WHERE day >= $1::date AND status IN ('pending', 'discarded') AND kind <> 'fix'`, minDay)
	if err != nil {
		return 0, 0, err
	}
	for r.Next() {
		var h heldRow
		var ccy, day string
		if err := r.Scan(&h.id, &ccy, &day, &h.status, &h.v); err != nil {
			r.Close()
			return 0, 0, err
		}
		heldOf[[2]string{ccy, day}] = append(heldOf[[2]string{ccy, day}], h)
	}
	r.Close()
	if err := r.Err(); err != nil {
		return 0, 0, err
	}
	for _, x := range rows { // by code, then day
		if !known[x.Ccy] {
			continue
		}
		days := kept[x.Ccy]
		if days == nil {
			days = map[string]float64{}
			kept[x.Ccy] = days
		}
		key := [2]string{x.Ccy, x.Day}
		if fixed[key] {
			told(x.Ccy, "fixed")
			continue
		}
		var pending *heldRow
		discardedSame := false
		for i := range heldOf[key] {
			h := &heldOf[key][i]
			if h.status == "pending" {
				pending = h
			} else if fx.Same(h.v, x.PerUSD) {
				discardedSame = true
			}
		}
		if v, ok := days[x.Day]; ok && fx.Same(v, x.PerUSD) {
			// the source went back to the price kept: nothing to confirm
			if pending != nil {
				if _, err := tx.Exec(ctx, `UPDATE fx_held SET status='replaced', updated_at=now() WHERE id=$1`, pending.id); err != nil {
					return 0, 0, err
				}
				pending.status = "replaced"
			}
			told(x.Ccy, "same")
			continue
		}
		prevDay, prevV := "", 0.0
		for d, v := range days {
			if d < x.Day && d > prevDay {
				prevDay, prevV = d, v
			}
		}
		if jump := fx.Jump(prevV, x.PerUSD); prevDay != "" && jump > fx.JumpLimit(majors[x.Ccy]) {
			switch {
			case discardedSame:
				// thrown out already
				told(x.Ccy, "discarded")
				continue
			case pending != nil && fx.Same(pending.v, x.PerUSD):
				// already waiting
			case pending != nil:
				if _, err := tx.Exec(ctx, `UPDATE fx_held SET per_usd=$2, prev_day=$3, prev_per_usd=$4, jump=$5, kind=$6,
					ops_key_id=nullif($7::bigint, 0), told = told AND $6 <> 'push', updated_at=now()
					WHERE id=$1`, pending.id, x.PerUSD, prevDay, prevV, jump, heldKind, heldKey); err != nil {
					return 0, 0, err
				}
				pending.v = x.PerUSD
			default:
				var id int64
				if err := tx.QueryRow(ctx, `INSERT INTO fx_held (ccy, day, per_usd, prev_day, prev_per_usd, jump, kind, ops_key_id)
					VALUES ($1,$2,$3,$4,$5,$6,$7,nullif($8::bigint, 0)) RETURNING id`, x.Ccy, x.Day, x.PerUSD, prevDay, prevV, jump,
					heldKind, heldKey).Scan(&id); err != nil {
					return 0, 0, err
				}
				heldOf[key] = append(heldOf[key], heldRow{id: id, status: "pending", v: x.PerUSD})
				held++
			}
			told(x.Ccy, "held")
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fx_rates (src, ccy, day, per_usd) VALUES ('blend',$1,$2,$3)
			ON CONFLICT (src, ccy, day) DO UPDATE SET per_usd=EXCLUDED.per_usd, fetched_at=now()`, x.Ccy, x.Day, x.PerUSD); err != nil {
			return 0, 0, err
		}
		days[x.Day] = x.PerUSD
		changed++
		told(x.Ccy, "saved")
		if pending != nil {
			if _, err := tx.Exec(ctx, `UPDATE fx_held SET status='replaced', updated_at=now() WHERE id=$1`, pending.id); err != nil {
				return 0, 0, err
			}
			pending.status = "replaced"
		}
	}
	return changed, held, nil
}

// fxKeepOfficial keeps a central bank's prices as they are: they are shown
// beside the blend, never instead of it.
func (a *App) fxKeepOfficial(ctx context.Context, bank string, rows []fx.Rate) (n int, err error) {
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		n = 0
		for _, x := range fx.Clean(rows) {
			tag, err := tx.Exec(ctx, `INSERT INTO fx_rates (src, ccy, day, per_usd) VALUES ($1,$2,$3,$4)
				ON CONFLICT (src, ccy, day) DO UPDATE SET per_usd=EXCLUDED.per_usd, fetched_at=now()
				WHERE fx_rates.per_usd <> EXCLUDED.per_usd`, bank, x.Ccy, x.Day, x.PerUSD)
			if err != nil {
				return err
			}
			n += int(tag.RowsAffected())
		}
		if n == 0 {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE fx_meta SET version = version + 1`)
		return err
	})
	return n, err
}

// fxBank is a central bank and the moneys read of it.
type fxBank struct {
	bank  string
	codes []string
}

// fxBanksInUse is the banks of the countries with the mall's stores or set
// in the back office, each with its countries' moneys and the yuan.
func (a *App) fxBanksInUse(ctx context.Context) ([]fxBank, error) {
	countries, err := a.fxMallCountries(ctx)
	if err != nil {
		return nil, err
	}
	set, err := a.fxCountrySettings(ctx)
	if err != nil {
		return nil, err
	}
	countries = append(countries, fxMainCountry) // the page's default
	for cc := range set {
		countries = append(countries, cc)
	}
	byBank := map[string]map[string]bool{}
	for _, cc := range countries {
		bank := fxBanks[cc]
		if s, ok := set[cc]; ok && s.Bank != nil {
			bank = *s.Bank
		}
		local := fxLocalOf(cc)
		if bank == "" || local == "USD" {
			continue
		}
		if byBank[bank] == nil {
			byBank[bank] = map[string]bool{}
		}
		byBank[bank][local] = true
		if local != "CNY" {
			byBank[bank]["CNY"] = true
		}
	}
	var out []fxBank
	for bank, codes := range byBank {
		b := fxBank{bank: bank}
		for c := range codes {
			b.codes = append(b.codes, c)
		}
		sort.Strings(b.codes)
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].bank < out[j].bank })
	return out, nil
}

// fxRefreshCurrencies adds the moneys the source has newly (shown at once);
// their five years are read after (FxBackfillDue), until they are there.
func (a *App) fxRefreshCurrencies(ctx context.Context, arch fx.Archive) string {
	list, err := arch.Currencies(ctx)
	if err != nil {
		a.fxRecordFetch(ctx, "currencies", arch.Kind(), false, 0, 0, "", err.Error(), 0)
		return "currencies: " + truncate(err.Error(), 120)
	}
	var added []string
	for _, c := range list {
		var isNew bool
		err := a.DB.QueryRow(ctx, `INSERT INTO fx_currencies (code, name, start_day, history_due) VALUES ($1,$2,NULLIF($3,'')::date, true)
			ON CONFLICT (code) DO UPDATE SET name=COALESCE(NULLIF(EXCLUDED.name, ''), fx_currencies.name),
				start_day=COALESCE(EXCLUDED.start_day, fx_currencies.start_day)
			RETURNING xmax = 0`, c.Code, truncate(c.Name, 80), c.Start).Scan(&isNew)
		if err != nil {
			return "currencies: " + truncate(err.Error(), 120)
		}
		if isNew {
			added = append(added, c.Code)
		}
	}
	if _, err := a.DB.Exec(ctx, `UPDATE fx_meta SET currencies_at = now()`); err != nil {
		return "currencies: " + truncate(err.Error(), 120)
	}
	a.fxRecordFetch(ctx, "currencies", arch.Kind(), true, len(list), 0, strings.Join(added, ","), "", 0)
	return fmt.Sprintf("%d currencies", len(list))
}

// fxKeepHistory keeps the history as it came, never over a price kept.
func (a *App) fxKeepHistory(ctx context.Context, rows []fx.Rate) (int, error) {
	rows = fx.Clean(rows)
	n := 0
	for i := 0; i < len(rows); i += 2000 {
		part := rows[i:min(i+2000, len(rows))]
		ccys, days, vals := make([]string, len(part)), make([]string, len(part)), make([]float64, len(part))
		for j, x := range part {
			ccys[j], days[j], vals[j] = x.Ccy, x.Day, x.PerUSD
		}
		tag, err := a.DB.Exec(ctx, `INSERT INTO fx_rates (src, ccy, day, per_usd)
			SELECT 'blend', c, d::date, v FROM unnest($1::text[], $2::text[], $3::float8[]) AS t(c, d, v)
			WHERE c IN (SELECT code FROM fx_currencies WHERE feed = 'auto')
			ON CONFLICT (src, ccy, day) DO NOTHING`, ccys, days, vals)
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}

// fxBackfillLock keeps two workers from reading the same year.
func fxBackfillLock() int64 {
	h := fnv.New64a()
	h.Write([]byte("fx_backfill"))
	return int64(h.Sum64() >> 1)
}

// fxBackfillFailed puts the next turn off as the hourly read's: 5 and 15
// minutes, then an hour. A source that is down is not asked each minute,
// nor its failures written over the reads' (review bea0966 B53-9).
func (a *App) fxBackfillFailed(ctx context.Context, arch fx.Archive, note string, err error, took int) error {
	a.fxRecordFetch(ctx, "backfill", arch.Kind(), false, 0, 0, note, err.Error(), took)
	if _, e := a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_tries = backfill_tries + 1,
		backfill_next = now() + CASE backfill_tries WHEN 0 THEN interval '5 minutes' WHEN 1 THEN interval '15 minutes'
			ELSE interval '1 hour' END`); e != nil {
		return e
	}
	return err
}

// FxBackfillDue reads back the history, a year each turn, until five years
// are kept or the source has nothing earlier (§11.1), then the five years of
// each money added since, one a turn, until it has them (review bea0966
// B53-2): the worker calls it each minute; once done it does nothing.
func (a *App) FxBackfillDue(ctx context.Context) (int, error) {
	var done, wait bool
	var floor *time.Time
	var lastOK *time.Time
	var added string
	if err := a.DB.QueryRow(ctx, `SELECT backfill_done, backfill_floor, last_ok_at, backfill_next > now(),
			COALESCE((SELECT code FROM fx_currencies WHERE history_due AND feed = 'auto' ORDER BY history_tries, code LIMIT 1), '')
		FROM fx_meta`).Scan(&done, &floor, &lastOK, &wait, &added); err != nil {
		return 0, err
	}
	if wait || done && added == "" || lastOK == nil { // the first hourly read comes first
		return 0, nil
	}
	conn, err := a.DB.Acquire(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, fxBackfillLock()).Scan(&got); err != nil || !got {
		return 0, err
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, fxBackfillLock()) //nolint:errcheck
	start := time.Now()
	_, arch := a.fxSources()
	if done {
		to := fxToday()
		rows, err := arch.Range(ctx, to.AddDate(-fxHistoryYears, 0, 0), to, []string{added})
		took := int(time.Since(start).Milliseconds())
		if err != nil {
			// the others have their turn before it is asked again (review
			// 1184f67 B52b-7: one the source kept refusing held up the rest)
			if _, e := a.DB.Exec(ctx, `UPDATE fx_currencies SET history_tries = history_tries + 1 WHERE code = $1`, added); e != nil {
				return 0, e
			}
			return 0, a.fxBackfillFailed(ctx, arch, added, err, took)
		}
		n, err := a.fxKeepHistory(ctx, rows)
		if err != nil {
			return n, err
		}
		a.fxRecordFetch(ctx, "backfill", arch.Kind(), true, len(rows), 0, added, "", took)
		if _, err := a.DB.Exec(ctx, `UPDATE fx_currencies SET history_due = false, history_tries = 0 WHERE code = $1`, added); err != nil {
			return n, err
		}
		_, err = a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_tries = 0, version = version + 1`)
		return n, err
	}
	if floor == nil {
		var low *time.Time
		if err := a.DB.QueryRow(ctx, `SELECT min(day) FROM fx_rates WHERE src='blend'`).Scan(&low); err != nil {
			return 0, err
		}
		if low == nil {
			return 0, nil
		}
		floor = low
	}
	target := fxToday().AddDate(-fxHistoryYears, 0, -7)
	if !floor.After(target) {
		_, err := a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_done = true, backfill_floor = $1`, *floor)
		return 0, err
	}
	to := floor.AddDate(0, 0, -1)
	from := to.AddDate(-1, 0, 1)
	if from.Before(target) {
		from = target
	}
	rows, err := arch.Range(ctx, from, to, nil)
	took := int(time.Since(start).Milliseconds())
	if err != nil {
		return 0, a.fxBackfillFailed(ctx, arch, fx.Day(from)+"–"+fx.Day(to), err, took)
	}
	n, err := a.fxKeepHistory(ctx, rows)
	if err != nil {
		return n, err
	}
	a.fxRecordFetch(ctx, "backfill", arch.Kind(), true, len(rows), 0, fx.Day(from)+"–"+fx.Day(to), "", took)
	// nothing earlier: the source starts there
	_, err = a.DB.Exec(ctx, `UPDATE fx_meta SET backfill_floor = $1::date, backfill_done = $2 OR $1::date <= $3::date,
		backfill_tries = 0, version = version + 1`, from, len(rows) == 0, target)
	return n, err
}
