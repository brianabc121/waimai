package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/fx"
)

// 汇率页: the platform's “系统 → 汇率” (docs/EXCHANGE_RATE_DESIGN.md §12):
// how the reading goes, the prices held back, the reads, the currencies and
// the countries. Platform admins only; each change goes to the audit log.

// FxStatus is the top of the page.
type FxStatus struct {
	Source      string     `json:"source"`
	SourceURL   string     `json:"source_url,omitempty"`
	LastOK      *time.Time `json:"last_ok_at"`
	LastTry     *time.Time `json:"last_try_at"`
	Next        time.Time  `json:"next_at"`
	FailSince   *time.Time `json:"fail_since"`
	Tries       int        `json:"tries"`
	Pending     int        `json:"pending"`
	Day         string     `json:"day"`
	Currencies  int        `json:"currencies"`
	Stale       []string   `json:"stale"`
	StaleMajors []string   `json:"stale_majors"`
	// StalePushed are the currencies set to 接口推送 that went over four
	// trading days without a price (YY85)
	StalePushed  []string     `json:"stale_pushed"`
	BackfillDone bool         `json:"backfill_done"`
	BackfillFrom string       `json:"backfill_from,omitempty"`
	Mismatch     []FxOfficial `json:"mismatch"`
	Webhook      bool         `json:"webhook"`
}

// FxHeld is a price held back (HL43).
type FxHeld struct {
	ID         int64         `json:"id"`
	Ccy        string        `json:"ccy"`
	Day        string        `json:"day"`
	PerUSD     float64       `json:"per_usd"`
	PrevDay    string        `json:"prev_day"`
	PrevPerUSD float64       `json:"prev_per_usd"`
	Jump       float64       `json:"jump"`
	Status     string        `json:"status"`
	CreatedAt  time.Time     `json:"created_at"`
	DecidedAt  *time.Time    `json:"decided_at,omitempty"`
	DecidedBy  string        `json:"decided_by,omitempty"`
	Providers  []fx.Provider `json:"providers,omitempty"`
	// Kind: jump (the source's read jumped too far), push (a key's price
	// that did), fix (a key's report of a wrong price, YY84); Key the key's
	// name, Reason why it is wrong
	Kind   string `json:"kind"`
	Key    string `json:"key,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// FxFetch is one read.
type FxFetch struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Source string    `json:"source"`
	OK     bool      `json:"ok"`
	Rows   int       `json:"rows"`
	Held   int       `json:"held"`
	Note   string    `json:"note"`
	Error  string    `json:"error"`
	TookMS int       `json:"took_ms"`
	// Key is the key's name of a push (YY86)
	Key string `json:"key,omitempty"`
}

// FxCurrencySet is a currency's row of the back office.
type FxCurrencySet struct {
	Code    string            `json:"code"`
	Name    string            `json:"name"`
	Shown   bool              `json:"shown"`
	Major   bool              `json:"major"`
	Unit    int               `json:"unit"`
	Short   map[string]string `json:"short"`
	Note    map[string]string `json:"note"`
	Amounts []float64         `json:"amounts"`
	Day     string            `json:"day,omitempty"`
	PerUSD  float64           `json:"per_usd,omitempty"`
	Stale   bool              `json:"stale,omitempty"`
	// Feed is where its prices come from (YY81): auto (the hourly read) or
	// push (the operations API); saved "" leaves it. PushNote is the page's
	// line of where pushed prices are from; saved nil leaves it.
	Feed     string            `json:"feed"`
	PushNote map[string]string `json:"push_note"`
}

// FxCountryRow is a country's row of the back office.
type FxCountryRow struct {
	Country string   `json:"country"`
	Local   string   `json:"local"`
	Mall    bool     `json:"mall"`
	EntryOn bool     `json:"entry_on"`
	Codes   []string `json:"codes"`
	Custom  bool     `json:"custom"`
	Bank    string   `json:"bank"`
	BankSet bool     `json:"bank_set"`
	// BankDefault is the country's own, what an unset one goes back to
	BankDefault string `json:"bank_default"`
	Consular    string `json:"consular"`
	Checked     string `json:"consular_checked"`
}

// FxCountryIn is a country saved; Codes nil = the default list, Bank nil =
// the country's own bank, "" = none.
type FxCountryIn struct {
	EntryOn  bool     `json:"entry_on"`
	Codes    []string `json:"codes"`
	Bank     *string  `json:"bank"`
	Consular string   `json:"consular"`
	Checked  string   `json:"consular_checked"`
}

// FxBankOption is a bank the back office offers.
type FxBankOption struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// fxMismatchAt is how far a bank's own price may be off the blend before the
// back office marks it (§11.4).
const fxMismatchAt = 0.02

// FxAdminStatus is how the reading goes.
func (a *App) FxAdminStatus(ctx context.Context) (*FxStatus, error) {
	s := &FxStatus{Source: a.fxSourceKind(), Stale: []string{}, StaleMajors: []string{}, Mismatch: []FxOfficial{},
		Webhook: a.fxSetting("FX_ALERT_WEBHOOK") != ""}
	if s.Source == "url" {
		s.SourceURL = a.fxSetting("FX_SOURCE_URL")
	}
	var floor *string
	if err := a.DB.QueryRow(ctx, `SELECT last_ok_at, last_try_at, next_at, fail_since, tries, backfill_done, backfill_floor::text
		FROM fx_meta`).Scan(&s.LastOK, &s.LastTry, &s.Next, &s.FailSince, &s.Tries, &s.BackfillDone, &floor); err != nil {
		return nil, err
	}
	if floor != nil {
		s.BackfillFrom = *floor
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM fx_held WHERE status='pending'`).Scan(&s.Pending); err != nil {
		return nil, err
	}
	curs, err := a.fxCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT ccy, max(day)::text FROM fx_rates WHERE src='blend' GROUP BY ccy ORDER BY ccy`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c, day string
		if err := rows.Scan(&c, &day); err != nil {
			return nil, err
		}
		if day > s.Day {
			s.Day = day
		}
		if cur := curs[c]; cur == nil || !cur.shown {
			continue
		}
		if fxHidden(day) {
			continue
		}
		s.Currencies++
		if fxStale(day) {
			s.Stale = append(s.Stale, c)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if s.StaleMajors, err = a.fxStaleMajors(ctx); err != nil {
		return nil, err
	}
	if s.StaleMajors == nil {
		s.StaleMajors = []string{}
	}
	if s.StalePushed, err = a.fxStalePushed(ctx); err != nil {
		return nil, err
	}
	// a bank's own price far off the blend (§11.4): marked, never stopped
	banks, err := a.fxBanksInUse(ctx)
	if err != nil {
		return nil, err
	}
	for _, b := range banks {
		codes := append([]string{}, b.codes...)
		off, err := a.fxSeries(ctx, b.bank, codes, fxToday().AddDate(0, 0, -fxHiddenDays))
		if err != nil {
			return nil, err
		}
		blend, err := a.fxSeries(ctx, "blend", codes, fxToday().AddDate(0, 0, -fxHiddenDays))
		if err != nil {
			return nil, err
		}
		for _, c := range codes {
			o := off[c]
			if len(o) == 0 {
				continue
			}
			last := o[len(o)-1]
			for _, x := range blend[c] {
				if x.Day == last.Day && fx.Jump(x.PerUSD, last.PerUSD) > fxMismatchAt {
					s.Mismatch = append(s.Mismatch, FxOfficial{Bank: b.bank, BankName: fxBankName(b.bank, "zh"), Base: "USD", Quote: c,
						V: last.PerUSD, Day: last.Day, Blend: x.PerUSD})
				}
			}
		}
	}
	return s, nil
}

// FxFetchNow reads the prices now (the button of §12).
func (a *App) FxFetchNow(ctx context.Context, actor AdminActor) (*FxFetch, error) {
	_, ferr := a.fxFetch(ctx, "manual")
	if err := adminAudit(ctx, a.DB, actor, "fx.fetch", "fx", 0, map[string]any{"ok": ferr == nil}); err != nil {
		return nil, err
	}
	fxForget()
	list, err := a.FxFetches(ctx, 1, 0)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		if ferr != nil {
			return nil, ferr
		}
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// FxFetches is the reads, newest first.
func (a *App) FxFetches(ctx context.Context, limit, offset int) ([]FxFetch, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := a.DB.Query(ctx, `SELECT f.id, f.at, f.kind, f.source, f.ok, f.rows, f.held, f.note, f.error, f.took_ms,
			COALESCE(k.name, '')
		FROM fx_fetches f LEFT JOIN ops_keys k ON k.id = f.ops_key_id
		ORDER BY f.at DESC, f.id DESC LIMIT $1 OFFSET $2`, limit, max(offset, 0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FxFetch{}
	for rows.Next() {
		var f FxFetch
		if err := rows.Scan(&f.ID, &f.At, &f.Kind, &f.Source, &f.OK, &f.Rows, &f.Held, &f.Note, &f.Error, &f.TookMS, &f.Key); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FxHeldList is the prices held back: pending first, then the last 50
// decided.
func (a *App) FxHeldList(ctx context.Context) ([]FxHeld, error) {
	rows, err := a.DB.Query(ctx, `(SELECT `+fxHeldCols+` FROM `+fxHeldFrom+`
			WHERE h.status = 'pending' ORDER BY h.day DESC, h.ccy)
		UNION ALL
		(SELECT `+fxHeldCols+` FROM `+fxHeldFrom+`
			WHERE h.status <> 'pending' ORDER BY h.updated_at DESC LIMIT 50)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FxHeld{}
	for rows.Next() {
		h, err := fxScanHeld(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *h)
	}
	return out, rows.Err()
}

// fxHeldCols are a held price's columns, from fxHeldFrom, as fxScanHeld
// reads them.
const (
	fxHeldCols = `h.id, h.ccy, h.day::text, h.per_usd, COALESCE(h.prev_day::text, ''), COALESCE(h.prev_per_usd, 0), h.jump, h.status,
		h.created_at, h.decided_at, COALESCE(u.username, ''), h.kind, COALESCE(k.name, ''), h.reason`
	fxHeldFrom = `fx_held h LEFT JOIN users u ON u.id = h.decided_by LEFT JOIN ops_keys k ON k.id = h.ops_key_id`
)

func fxScanHeld(row pgx.Row) (*FxHeld, error) {
	var h FxHeld
	err := row.Scan(&h.ID, &h.Ccy, &h.Day, &h.PerUSD, &h.PrevDay, &h.PrevPerUSD, &h.Jump, &h.Status,
		&h.CreatedAt, &h.DecidedAt, &h.DecidedBy, &h.Kind, &h.Key, &h.Reason)
	return &h, err
}

// FxHeldProviders is each bank's price of a held one, when the source tells.
func (a *App) FxHeldProviders(ctx context.Context, id int64) ([]fx.Provider, error) {
	var ccy, day string
	if err := a.DB.QueryRow(ctx, `SELECT ccy, day::text FROM fx_held WHERE id=$1`, id).Scan(&ccy, &day); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	_, arch := a.fxSources()
	bd, ok := arch.(fx.Breakdown)
	if !ok {
		return []fx.Provider{}, nil
	}
	ps, err := bd.Providers(ctx, day, ccy)
	if err != nil {
		return nil, Err(502, "FX_SOURCE", "the source did not answer: "+truncate(err.Error(), 200))
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Key < ps[j].Key })
	if ps == nil {
		ps = []fx.Provider{}
	}
	return ps, nil
}

// FxDecideHeld confirms a held price (it is kept and shown) or discards it
// (the next read brings it again only if the source changed it).
func (a *App) FxDecideHeld(ctx context.Context, actor AdminActor, id int64, confirm bool) error {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var ccy, day string
		var v float64
		err := tx.QueryRow(ctx, `SELECT ccy, day::text, per_usd FROM fx_held WHERE id=$1 AND status='pending' FOR UPDATE`, id).
			Scan(&ccy, &day, &v)
		if isNoRows(err) {
			return ErrInvalidState("this price was already dealt with")
		} else if err != nil {
			return err
		}
		status := "discarded"
		if confirm {
			status = "confirmed"
			if _, err := tx.Exec(ctx, `INSERT INTO fx_rates (src, ccy, day, per_usd) VALUES ('blend',$1,$2,$3)
				ON CONFLICT (src, ccy, day) DO UPDATE SET per_usd=EXCLUDED.per_usd, fetched_at=now()`, ccy, day, v); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE fx_held SET status=$2, decided_at=now(), decided_by=$3, updated_at=now() WHERE id=$1`,
			id, status, actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE fx_meta SET version = version + 1`); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "fx.held."+status[:len(status)-2], "fx_held", id,
			map[string]any{"ccy": ccy, "day": day, "per_usd": v})
	})
	if err == nil {
		fxForget()
	}
	return err
}

// FxCurrencySettings is every currency with its last price.
func (a *App) FxCurrencySettings(ctx context.Context) ([]FxCurrencySet, error) {
	rows, err := a.DB.Query(ctx, `SELECT c.code, c.name, c.shown, c.major, c.unit, c.short, c.note, c.amounts,
			COALESCE(l.day::text, ''), COALESCE(l.per_usd, 0), c.feed, c.push_note
		FROM fx_currencies c LEFT JOIN LATERAL (SELECT day, per_usd FROM fx_rates r
			WHERE r.src='blend' AND r.ccy=c.code ORDER BY day DESC LIMIT 1) l ON true
		ORDER BY c.major DESC, c.code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FxCurrencySet{}
	for rows.Next() {
		var c FxCurrencySet
		var short, note, amounts, pushNote []byte
		if err := rows.Scan(&c.Code, &c.Name, &c.Shown, &c.Major, &c.Unit, &short, &note, &amounts, &c.Day, &c.PerUSD,
			&c.Feed, &pushNote); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(short, &c.Short)
		_ = json.Unmarshal(note, &c.Note)
		_ = json.Unmarshal(pushNote, &c.PushNote)
		if len(amounts) > 0 {
			_ = json.Unmarshal(amounts, &c.Amounts)
		}
		if c.Code == "USD" {
			c.PerUSD = 1
		} else if c.Day != "" {
			c.Stale = fxStale(c.Day)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// fxCleanTexts keeps the languages the site speaks, trimmed, empty ones out.
func fxCleanTexts(m map[string]string, maxLen int, what string) (map[string]string, error) {
	out := map[string]string{}
	for l, t := range m {
		if !IsLang(l) {
			return nil, ErrValidation(what + ": unknown language " + l)
		}
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if utf8.RuneCountInString(t) > maxLen {
			return nil, ErrValidation(fmt.Sprintf("%s: at most %d characters", what, maxLen))
		}
		out[l] = t
	}
	return out, nil
}

// FxSaveCurrency saves a currency's settings.
func (a *App) FxSaveCurrency(ctx context.Context, actor AdminActor, code string, in FxCurrencySet) error {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !fx.ValidUnit(in.Unit) {
		return ErrValidation("unit is 0 (worked out), 1, 100, 10000 or 1000000")
	}
	short, err := fxCleanTexts(in.Short, 20, "short name")
	if err != nil {
		return err
	}
	note, err := fxCleanTexts(in.Note, 200, "note")
	if err != nil {
		return err
	}
	var amounts any
	if len(in.Amounts) > 0 {
		if len(in.Amounts) > 8 {
			return ErrValidation("at most 8 amounts")
		}
		for i, v := range in.Amounts {
			if !(v > 0) || v > 1e12 || math.IsInf(v, 0) || i > 0 && v <= in.Amounts[i-1] {
				return ErrValidation("amounts are positive and go up")
			}
		}
		b, _ := json.Marshal(in.Amounts)
		amounts = b
	}
	if code == "USD" && !in.Shown {
		return ErrValidation("the US dollar cannot be turned off")
	}
	if code == "CNY" && !in.Shown {
		return ErrValidation("the yuan cannot be turned off")
	}
	switch in.Feed {
	case "", "auto":
	case "push":
		if code == "USD" {
			return OpenFieldError("feed", "the US dollar is what the prices are of: it is not pushed")
		}
	default:
		return OpenFieldError("feed", "auto or push")
	}
	var pushNote any
	if in.PushNote != nil {
		pn, err := fxCleanTexts(in.PushNote, 120, "push_note")
		if err != nil {
			return err
		}
		pushNote, _ = json.Marshal(pn)
	}
	sb, _ := json.Marshal(short)
	nb, _ := json.Marshal(note)
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE fx_currencies SET shown=$2, unit=$3, short=$4, note=$5, amounts=$6, updated_at=now(), updated_by=$7,
			feed = COALESCE(nullif($8, ''), feed), push_note = COALESCE($9::jsonb, push_note)
			WHERE code=$1`, code, in.Shown, in.Unit, sb, nb, amounts, actor.ID, in.Feed, pushNote)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `UPDATE fx_meta SET version = version + 1`); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "fx.currency", "fx_currency", 0, map[string]any{"code": code, "shown": in.Shown,
			"unit": in.Unit, "short": short, "note": note, "amounts": in.Amounts, "feed": in.Feed, "push_note": in.PushNote})
	})
	if err == nil {
		fxForget()
	}
	return err
}

// FxCountries is every country the page knows a money of, the mall's first.
func (a *App) FxCountries(ctx context.Context) ([]FxCountryRow, error) {
	sets, err := a.fxCountrySettings(ctx)
	if err != nil {
		return nil, err
	}
	mall, err := a.fxMallCountries(ctx)
	if err != nil {
		return nil, err
	}
	inMall := map[string]bool{}
	for _, c := range mall {
		inMall[c] = true
	}
	out := []FxCountryRow{}
	for cc := range currencyByCountry {
		local := fxLocalOf(cc)
		r := FxCountryRow{Country: cc, Local: local, Mall: inMall[cc], EntryOn: true, Bank: fxBanks[cc], BankDefault: fxBanks[cc]}
		if s, ok := sets[cc]; ok {
			r.EntryOn, r.Consular, r.Checked = s.EntryOn, s.Consular, s.Checked
			if s.Codes != nil {
				r.Codes, r.Custom = s.Codes, true
			}
			if s.Bank != nil {
				r.Bank, r.BankSet = *s.Bank, true
			}
		}
		if !r.Custom {
			// as the page works it out (review bea0966 B53-10)
			majors, near := fxDefaultList(cc, local, fxMoneysOf(mall))
			r.Codes = append(majors, near...)
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Mall != out[j].Mall {
			return out[i].Mall
		}
		return out[i].Country < out[j].Country
	})
	return out, nil
}

// FxBankOptions is the banks the back office offers.
func FxBankOptions() []FxBankOption {
	out := []FxBankOption{}
	for k, n := range fxBankNames {
		out = append(out, FxBankOption{Key: k, Name: n[0]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

var fxBankKey = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,19}$`)

// fxConsularRe is a phone number as written: digits, +, spaces, dashes.
var fxConsularRe = regexp.MustCompile(`^\+?[0-9][0-9 ()-]{3,38}$`)

// FxSaveCountry saves a country's settings.
func (a *App) FxSaveCountry(ctx context.Context, actor AdminActor, country string, in FxCountryIn) error {
	cc := strings.ToUpper(strings.TrimSpace(country))
	if len(cc) != 2 || !fxIsLetters(cc) {
		return ErrValidation("a two-letter country code")
	}
	var codes []string
	if in.Codes != nil {
		curs, err := a.fxCurrencies(ctx)
		if err != nil {
			return err
		}
		codes = []string{}
		seen := map[string]bool{}
		for _, c := range in.Codes {
			c = strings.ToUpper(strings.TrimSpace(c))
			if !fxShownCode(curs, c) {
				return ErrValidation("unknown or hidden currency " + c)
			}
			if !seen[c] {
				seen[c] = true
				codes = append(codes, c)
			}
		}
		if len(codes) > fxListMax {
			return ErrValidation(fmt.Sprintf("at most %d currencies", fxListMax))
		}
	}
	var bank *string
	if in.Bank != nil {
		b := strings.ToUpper(strings.TrimSpace(*in.Bank))
		if b != "" && !fxBankKey.MatchString(b) {
			return ErrValidation("a bank key like BSP")
		}
		bank = &b
	}
	consular := strings.TrimSpace(in.Consular)
	if consular != "" && !fxConsularRe.MatchString(consular) {
		return ErrValidation("a phone number: digits, +, spaces and dashes")
	}
	var checked any
	if c := strings.TrimSpace(in.Checked); c != "" {
		if _, ok := fx.ParseDay(c); !ok {
			return ErrValidation("the day the number was checked, like 2026-12-25")
		}
		checked = c
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO fx_countries (country_code, entry_on, codes, bank, consular, consular_checked, updated_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (country_code) DO UPDATE SET entry_on=EXCLUDED.entry_on, codes=EXCLUDED.codes, bank=EXCLUDED.bank,
				consular=EXCLUDED.consular, consular_checked=EXCLUDED.consular_checked, updated_at=now(), updated_by=EXCLUDED.updated_by`,
			cc, in.EntryOn, codes, bank, consular, checked, actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE fx_meta SET version = version + 1`); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "fx.country", "fx_country", 0, map[string]any{"country": cc, "entry_on": in.EntryOn,
			"codes": codes, "bank": bank, "consular": consular, "consular_checked": checked})
	})
	if err == nil {
		fxForget()
	}
	return err
}
