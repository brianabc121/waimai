package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/fx"
	"github.com/brianabc121/waimai/internal/keep"
)

// 汇率页: what the pages read (docs/EXCHANGE_RATE_DESIGN.md §11.3). Every
// "A = B" is a foreign money on the left and the local one on the right
// (HL17): V is what one of Base buys of Quote, Unit how many of Base the
// page writes so the right side is at least 1 (HL15). The numbers are only
// shown: none of these reaches an order, a price or a balance (HL45).

// FxRow is one pair as the page lists it.
type FxRow struct {
	Base    string  `json:"base"`
	Quote   string  `json:"quote"`
	V       float64 `json:"v"`
	Day     string  `json:"day"`
	Prev    float64 `json:"prev,omitempty"`
	PrevDay string  `json:"prev_day,omitempty"`
	// Change is the percent from the trading day before (HL30)
	Change  float64   `json:"change"`
	YearAgo float64   `json:"year_ago,omitempty"`
	YearDay string    `json:"year_day,omitempty"`
	Spark   []float64 `json:"spark,omitempty"`
	Unit    int       `json:"unit"`
	RevUnit int       `json:"rev_unit"`
	Stale   bool      `json:"stale,omitempty"`
	Group   string    `json:"group,omitempty"`
}

// FxOfficial is a central bank's own price beside the blend (HL36).
type FxOfficial struct {
	Bank     string  `json:"bank"`
	BankName string  `json:"bank_name"`
	Base     string  `json:"base"`
	Quote    string  `json:"quote"`
	V        float64 `json:"v"`
	Day      string  `json:"day"`
	// Blend is the blend's price of the same day, 0 when it has none
	Blend float64 `json:"blend,omitempty"`
}

// FxBoard is the rates page: the big card and the list (HL4, HL5).
type FxBoard struct {
	Country string `json:"country"`
	Local   string `json:"local"`
	// From says how the country was known: asked (the page sent it), ip
	// (Cloudflare's country of the visit) or default (the main market,
	// with the red dot of HL2 ⑤)
	From      string            `json:"from"`
	Day       string            `json:"day"`
	UpdatedAt *time.Time        `json:"updated_at"`
	Hero      *FxRow            `json:"hero"`
	Rows      []FxRow           `json:"rows"`
	Hidden    []string          `json:"hidden,omitempty"`
	Official  []FxOfficial      `json:"official"`
	Notes     map[string]string `json:"notes"`
	Short     map[string]string `json:"short"`
	Consular  string            `json:"consular,omitempty"`
	Checked   string            `json:"consular_checked,omitempty"`
	EntryOn   bool              `json:"entry_on"`
	Source    string            `json:"source"`
	// Pushed are the currencies on the board whose prices the platform
	// pushes (YY81), each with the line of where they are from ("" = the
	// page's own words)
	Pushed map[string]string `json:"pushed,omitempty"`
}

// FxBoardIn is what the page asks with.
type FxBoardIn struct {
	Country   string // what the page sent: the one picked, or the mall's
	Plaza     int64  // else the plaza city the customer reads (HL2 ③)
	IPCountry string // Cloudflare's, only when the site is behind it
	List      string // the customer's own list, "CNY,USD,…"
	Lang      string
}

// FxHistory is a pair's line over a range (§6).
type FxHistory struct {
	Row    *FxRow            `json:"row"`
	Range  string            `json:"range"`
	Points []fx.Point        `json:"points"`
	Stats  fx.Stats          `json:"stats"`
	Weekly bool              `json:"weekly"`
	NoData bool              `json:"no_data,omitempty"`
	Notes  map[string]string `json:"notes"`
	Pushed map[string]string `json:"pushed,omitempty"`
}

// FxCurrency is one money the customer can pick (HL14, §7).
type FxCurrency struct {
	Code   string    `json:"code"`
	Short  string    `json:"short,omitempty"`
	Note   string    `json:"note,omitempty"`
	Unit   int       `json:"unit"`
	Major  bool      `json:"major"`
	Day    string    `json:"day"`
	Stale  bool      `json:"stale,omitempty"`
	Out    []float64 `json:"out"` // the table "this money → the local one"
	In     []float64 `json:"in"`  // the table when it is the local money
	Digits int       `json:"digits"`
}

// fxRanges are the ranges of the chart (HL18) and the days each goes back.
var fxRanges = map[string]int{"1w": 7, "1m": 31, "3m": 92, "1y": 366, "5y": 5*366 + 7}

// fxStaleWeekdays and fxHiddenDays are HL31's limits.
const (
	fxStaleWeekdays = 4
	fxHiddenDays    = 15
	fxSparkPoints   = 22
	fxListMax       = 15
)

// fxNoDecimals are the moneys written without decimals (§7).
var fxNoDecimals = map[string]bool{"JPY": true, "VND": true, "KRW": true, "IDR": true, "KHR": true, "LAK": true,
	"MMK": true, "CLP": true, "ISK": true, "PYG": true, "UGX": true, "XAF": true, "XOF": true, "IQD": true, "IRR": true}

// fxCur is a money's settings as the pages use them.
type fxCur struct {
	code    string
	shown   bool
	major   bool
	unit    int
	short   map[string]string
	note    map[string]string
	amounts []float64
	// pushed: its prices come from the operations API (YY81), pushNote
	// the page's line of where they are from
	pushed   bool
	pushNote map[string]string
}

// fxCountrySet is a country's settings (§12).
type fxCountrySet struct {
	EntryOn  bool
	Codes    []string
	Bank     *string
	Consular string
	Checked  string
}

// The answers are kept 10 minutes, or until a price changes: fx_meta.version,
// read at most every 15 seconds, is part of the key.
var (
	fxKept = keep.New[any](10*time.Minute, 2000)
	// what a visitor chooses (their list, a country we have no money of, a
	// pair and its range) is kept apart: made up over and over it filled the
	// one store, and emptied it for everyone (review bea0966 B53-5)
	fxKeptOwn  = keep.New[any](10*time.Minute, 2000)
	fxVersions = keep.New[int64](15*time.Second, 1)
)

// fxForget drops the kept answers: the back office changed something.
func fxForget() {
	fxVersions.Forget(nil)
	fxKept.Forget(nil)
	fxKeptOwn.Forget(nil)
}

func fxCached[T any](a *App, ctx context.Context, key string, work func(context.Context) (T, error)) (T, error) {
	return fxCachedIn(a, ctx, fxKept, key, work)
}

func fxCachedIn[T any](a *App, ctx context.Context, kept *keep.Store[any], key string, work func(context.Context) (T, error)) (T, error) {
	v, _, err := fxVersions.Get(ctx, "", func(ctx context.Context) (v int64, err error) {
		err = a.DB.QueryRow(ctx, `SELECT version FROM fx_meta`).Scan(&v)
		return v, err
	})
	if err != nil {
		return work(ctx)
	}
	out, _, err := kept.Get(ctx, strconv.FormatInt(v, 10)+"|"+key, func(ctx context.Context) (any, error) { return work(ctx) })
	if err != nil {
		var none T
		return none, err
	}
	return out.(T), nil
}

// fxCurrencies reads every money's settings.
func (a *App) fxCurrencies(ctx context.Context) (map[string]*fxCur, error) {
	rows, err := a.DB.Query(ctx, `SELECT code, shown, major, unit, short, note, amounts, feed = 'push', push_note FROM fx_currencies`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*fxCur{}
	for rows.Next() {
		c := &fxCur{}
		var short, note, amounts, pushNote []byte
		if err := rows.Scan(&c.code, &c.shown, &c.major, &c.unit, &short, &note, &amounts, &c.pushed, &pushNote); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(short, &c.short)
		_ = json.Unmarshal(note, &c.note)
		_ = json.Unmarshal(pushNote, &c.pushNote)
		if len(amounts) > 0 {
			_ = json.Unmarshal(amounts, &c.amounts)
		}
		out[c.code] = c
	}
	return out, rows.Err()
}

// fxCountrySettings is what the back office set by country.
func (a *App) fxCountrySettings(ctx context.Context) (map[string]fxCountrySet, error) {
	rows, err := a.DB.Query(ctx, `SELECT country_code, entry_on, codes, bank, consular, COALESCE(consular_checked::text, '')
		FROM fx_countries`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]fxCountrySet{}
	for rows.Next() {
		var cc string
		var s fxCountrySet
		if err := rows.Scan(&cc, &s.EntryOn, &s.Codes, &s.Bank, &s.Consular, &s.Checked); err != nil {
			return nil, err
		}
		out[cc] = s
	}
	return out, rows.Err()
}

// fxMallCountries are the countries with the platform's stores.
func (a *App) fxMallCountries(ctx context.Context) ([]string, error) {
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT upper(country_code) FROM branches WHERE country_code ~* '^[a-z]{2}$' ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// fxMoneysOf is the moneys of the countries, in their order.
func fxMoneysOf(countries []string) []string {
	var out []string
	for _, c := range countries {
		if m := CurrencyOf(c); m != "" {
			out = append(out, m)
		}
	}
	return out
}

// fxSeries reads the prices of the moneys from a day on: by money, sorted
// by day. USD is never kept (it is 1).
func (a *App) fxSeries(ctx context.Context, src string, codes []string, from time.Time) (map[string][]fx.Rate, error) {
	rows, err := a.DB.Query(ctx, `SELECT ccy, day::text, per_usd FROM fx_rates
		WHERE src=$1 AND ccy = ANY($2) AND day >= $3 ORDER BY ccy, day`, src, codes, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]fx.Rate{}
	for rows.Next() {
		var r fx.Rate
		if err := rows.Scan(&r.Ccy, &r.Day, &r.PerUSD); err != nil {
			return nil, err
		}
		out[r.Ccy] = append(out[r.Ccy], r)
	}
	return out, rows.Err()
}

// fxStale and fxHidden are HL31 against today.
func fxStale(day string) bool {
	return day == "" || fx.Weekdays(day, fx.Day(fxToday())) > fxStaleWeekdays
}

func fxHidden(day string) bool {
	d, ok := fx.ParseDay(day)
	return !ok || fxToday().Sub(d) > fxHiddenDays*24*time.Hour
}

// fxPoints is the pair's line from the series (nil for USD).
func fxPoints(series map[string][]fx.Rate, base, quote string) []fx.Point {
	var b, q []fx.Rate
	if base != "USD" {
		b = series[base]
		if b == nil {
			return nil
		}
	}
	if quote != "USD" {
		q = series[quote]
		if q == nil {
			return nil
		}
	}
	if b == nil && q == nil {
		return nil
	}
	return fx.Pair(b, q)
}

// fxRowOf is the pair's row from its line; nil without a price.
func fxRowOf(points []fx.Point, base, quote string, curs map[string]*fxCur) *FxRow {
	if len(points) == 0 {
		return nil
	}
	last := points[len(points)-1]
	r := &FxRow{Base: base, Quote: quote, V: last.V, Day: last.Day}
	if len(points) > 1 {
		p := points[len(points)-2]
		r.Prev, r.PrevDay = p.V, p.Day
		r.Change = (last.V/p.V - 1) * 100
	}
	if d, ok := fx.ParseDay(last.Day); ok {
		target := fx.Day(d.AddDate(-1, 0, 0))
		floor := fx.Day(d.AddDate(-1, 0, -7))
		for i := len(points) - 1; i >= 0; i-- {
			if points[i].Day <= target {
				if points[i].Day >= floor {
					r.YearAgo, r.YearDay = points[i].V, points[i].Day
				}
				break
			}
		}
	}
	from := max(0, len(points)-fxSparkPoints)
	for _, p := range points[from:] {
		r.Spark = append(r.Spark, p.V)
	}
	r.Unit = fx.Unit(last.V, fxUnitOf(curs, base))
	r.RevUnit = fx.Unit(1/last.V, fxUnitOf(curs, quote))
	r.Stale = fxStale(last.Day)
	return r
}

func fxUnitOf(curs map[string]*fxCur, code string) int {
	if c := curs[code]; c != nil {
		return c.unit
	}
	return 0
}

// fxShownCode is a money the pages may show: known, and not turned off.
func fxShownCode(curs map[string]*fxCur, code string) bool {
	c := curs[code]
	return c != nil && c.shown
}

// fxParseList is the customer's own list: known codes, each once, at most 15.
func fxParseList(s string, curs map[string]*fxCur) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range strings.SplitN(s, ",", fxListMax*4) {
		c := strings.ToUpper(strings.TrimSpace(p))
		if len(out) >= fxListMax {
			break
		}
		if fxShownCode(curs, c) && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// fxCountryOf is the country the page is for (HL2): the one it sent, else
// Cloudflare's, else the main market.
func fxCountryOf(asked, ip string) (string, string) {
	if c := strings.ToUpper(strings.TrimSpace(asked)); len(c) == 2 && fxIsLetters(c) {
		return c, "asked"
	}
	if c := strings.ToUpper(strings.TrimSpace(ip)); len(c) == 2 && fxIsLetters(c) && c != "XX" && c != "T1" {
		return c, "ip"
	}
	return fxMainCountry, "default"
}

func fxIsLetters(s string) bool {
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

// fxLangText is a text in the language; "" when the platform wrote none.
func fxLangText(m map[string]string, lang string) string {
	if m == nil {
		return ""
	}
	return m[lang]
}

// FxBoardOf is the rates page for a country (HL1–HL13, HL36–HL38).
func (a *App) FxBoardOf(ctx context.Context, in FxBoardIn) (*FxBoard, error) {
	if strings.TrimSpace(in.Country) == "" && in.Plaza > 0 {
		var cc string
		if err := a.DB.QueryRow(ctx, `SELECT country_code FROM plazas WHERE id=$1`, in.Plaza).Scan(&cc); err != nil && !isNoRows(err) {
			return nil, err
		}
		in.Country = cc
	}
	country, from := fxCountryOf(in.Country, in.IPCountry)
	lang := langOrEmpty(in.Lang)
	if lang == "" {
		lang = "zh"
	}
	kept, list := fxKept, ""
	if strings.TrimSpace(in.List) != "" {
		// the money we know in it, in its order: letters that are none make no
		// answer of their own
		curs, err := fxCached(a, ctx, "curs", a.fxCurrencies)
		if err != nil {
			return nil, err
		}
		list = strings.Join(fxParseList(in.List, curs), ",")
	}
	if list != "" || CurrencyOf(country) == "" {
		kept = fxKeptOwn
	}
	key := fmt.Sprintf("board|%s|%s|%s|%s", country, from, list, lang)
	return fxCachedIn(a, ctx, kept, key, func(ctx context.Context) (*FxBoard, error) { return a.fxBoard(ctx, country, from, list, lang) })
}

func (a *App) fxBoard(ctx context.Context, country, from, list, lang string) (*FxBoard, error) {
	curs, err := a.fxCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	sets, err := a.fxCountrySettings(ctx)
	if err != nil {
		return nil, err
	}
	set, hasSet := sets[country]
	local := fxLocalOf(country)
	if !fxShownCode(curs, local) {
		local = "USD"
	}
	hero := fxHeroOf(local)
	b := &FxBoard{Country: country, Local: local, From: from, EntryOn: !hasSet || set.EntryOn, Source: a.fxSourceKind(),
		Notes: map[string]string{}, Short: map[string]string{}, Official: []FxOfficial{}, Rows: []FxRow{}}
	if hasSet {
		b.Consular, b.Checked = set.Consular, set.Checked
	}
	// the list: the customer's own, else the country's set, else the default
	type item struct{ code, group string }
	var items []item
	seen := map[string]bool{local: true, hero: true}
	add := func(code, group string) {
		if !seen[code] && fxShownCode(curs, code) && len(items) < fxListMax {
			seen[code] = true
			items = append(items, item{code, group})
		}
	}
	if own := fxParseList(list, curs); len(own) > 0 {
		for _, c := range own {
			add(c, "")
		}
	} else if hasSet && set.Codes != nil {
		for _, c := range set.Codes {
			add(c, "")
		}
	} else {
		var mall []string
		if country == "CN" {
			cs, err := a.fxMallCountries(ctx)
			if err != nil {
				return nil, err
			}
			mall = fxMoneysOf(cs)
		}
		majors, near := fxDefaultList(country, local, mall)
		for _, c := range majors {
			add(c, "major")
		}
		for _, c := range near {
			add(c, "near")
		}
	}
	codes := []string{local, hero}
	for _, it := range items {
		codes = append(codes, it.code)
	}
	series, err := a.fxSeries(ctx, "blend", codes, fxToday().AddDate(-1, 0, -45))
	if err != nil {
		return nil, err
	}
	b.Hero = fxRowOf(fxPoints(series, hero, local), hero, local, curs)
	if b.Hero != nil && fxHidden(b.Hero.Day) {
		// HL31 is the big card's too: no price for over 15 days is no price
		// (review bea0966 F28-1)
		b.Hero = nil
	}
	if b.Hero != nil {
		b.Day = b.Hero.Day
	}
	for _, it := range items {
		r := fxRowOf(fxPoints(series, it.code, local), it.code, local, curs)
		if r == nil || fxHidden(r.Day) {
			b.Hidden = append(b.Hidden, it.code)
			continue
		}
		r.Group = it.group
		b.Rows = append(b.Rows, *r)
		if b.Day == "" || r.Day > b.Day && b.Hero == nil {
			b.Day = r.Day
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT last_ok_at FROM fx_meta`).Scan(&b.UpdatedAt); err != nil {
		return nil, err
	}
	for _, c := range codes {
		if cur := curs[c]; cur != nil {
			if t := fxLangText(cur.note, lang); t != "" && (c == local || c == hero) {
				b.Notes[c] = t
			}
			if cur.pushed {
				if b.Pushed == nil {
					b.Pushed = map[string]string{}
				}
				b.Pushed[c] = fxLangText(cur.pushNote, lang)
			}
			if t := fxLangText(cur.short, lang); t != "" {
				b.Short[c] = t
			}
		}
	}
	// the country's central bank (HL36): its local/USD and local/CNY
	bank := fxBanks[country]
	if hasSet && set.Bank != nil {
		bank = *set.Bank
	}
	if bank != "" && local != "USD" {
		off, err := a.fxSeries(ctx, bank, []string{local, "CNY"}, fxToday().AddDate(0, 0, -fxHiddenDays))
		if err != nil {
			return nil, err
		}
		bases := []string{"USD"}
		if local != "CNY" {
			bases = append(bases, "CNY")
		}
		for _, base := range bases {
			pts := fxPoints(off, base, local)
			if len(pts) == 0 {
				continue
			}
			last := pts[len(pts)-1]
			o := FxOfficial{Bank: bank, BankName: fxBankName(bank, lang), Base: base, Quote: local, V: last.V, Day: last.Day}
			for _, p := range fxPoints(series, base, local) {
				if p.Day == last.Day {
					o.Blend = p.V
				}
			}
			b.Official = append(b.Official, o)
		}
	}
	return b, nil
}

// fxBankName is the bank's name in Chinese for Chinese, else in English.
func fxBankName(bank, lang string) string {
	n, ok := fxBankNames[bank]
	if !ok {
		return bank
	}
	if lang == "zh" || lang == "zh-Hant" {
		return n[0]
	}
	return n[1]
}

// FxHistoryOf is a pair's line over a range: every trading day, each week
// for five years (HL18, HL19), and the range's highest, lowest, average and
// change (HL22).
func (a *App) FxHistoryOf(ctx context.Context, base, quote, rng, lang string) (*FxHistory, error) {
	base, quote = strings.ToUpper(strings.TrimSpace(base)), strings.ToUpper(strings.TrimSpace(quote))
	if rng == "" {
		rng = "1m"
	}
	if _, ok := fxRanges[rng]; !ok {
		return nil, ErrValidation("range is one of 1w, 1m, 3m, 1y, 5y")
	}
	if base == quote || len(base) != 3 || len(quote) != 3 {
		return nil, ErrValidation("two different currencies")
	}
	lang = langOrEmpty(lang)
	if lang == "" {
		lang = "zh"
	}
	key := fmt.Sprintf("history|%s|%s|%s|%s", base, quote, rng, lang)
	return fxCachedIn(a, ctx, fxKeptOwn, key, func(ctx context.Context) (*FxHistory, error) { return a.fxHistory(ctx, base, quote, rng, lang) })
}

func (a *App) fxHistory(ctx context.Context, base, quote, rng, lang string) (*FxHistory, error) {
	curs, err := a.fxCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	if !fxShownCode(curs, base) || !fxShownCode(curs, quote) {
		return nil, ErrNotFound
	}
	days := fxRanges[rng]
	back := max(days, 400)
	series, err := a.fxSeries(ctx, "blend", []string{base, quote}, fxToday().AddDate(0, 0, -back-14))
	if err != nil {
		return nil, err
	}
	all := fxPoints(series, base, quote)
	h := &FxHistory{Range: rng, Points: []fx.Point{}, Notes: map[string]string{}}
	for _, c := range []string{base, quote} {
		if t := fxLangText(curs[c].note, lang); t != "" {
			h.Notes[c] = t
		}
		if curs[c].pushed {
			if h.Pushed == nil {
				h.Pushed = map[string]string{}
			}
			h.Pushed[c] = fxLangText(curs[c].pushNote, lang)
		}
	}
	h.Row = fxRowOf(all, base, quote, curs)
	if h.Row == nil || fxHidden(h.Row.Day) {
		h.NoData = true
		return h, nil
	}
	h.Row.Spark = nil
	last, _ := fx.ParseDay(h.Row.Day)
	from := fx.Day(last.AddDate(0, 0, -days))
	for i, p := range all {
		if p.Day > from {
			h.Points = all[i:]
			break
		}
	}
	if len(h.Points) > 0 {
		h.Points[0].Gap = false
	}
	if rng == "5y" {
		h.Points, h.Weekly = fx.Weekly(h.Points), true
	}
	h.Stats = fx.StatsOf(h.Points)
	return h, nil
}

// FxCurrencyList is the moneys the customer can pick: shown, with a price
// in the last 15 days (HL14, HL31), and the dollar.
func (a *App) FxCurrencyList(ctx context.Context, lang string) ([]FxCurrency, error) {
	lang = langOrEmpty(lang)
	if lang == "" {
		lang = "zh"
	}
	return fxCached(a, ctx, "currencies|"+lang, func(ctx context.Context) ([]FxCurrency, error) { return a.fxCurrencyList(ctx, lang) })
}

func (a *App) fxCurrencyList(ctx context.Context, lang string) ([]FxCurrency, error) {
	curs, err := a.fxCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT ON (ccy) ccy, day::text, per_usd FROM fx_rates
		WHERE src='blend' AND day >= $1 ORDER BY ccy, day DESC`, fxToday().AddDate(0, 0, -fxHiddenDays))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type last struct {
		day string
		v   float64
	}
	lasts := map[string]last{"USD": {fx.Day(fxToday()), 1}}
	for rows.Next() {
		var c string
		var l last
		if err := rows.Scan(&c, &l.day, &l.v); err != nil {
			return nil, err
		}
		lasts[c] = l
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []FxCurrency{}
	for code, l := range lasts {
		cur := curs[code]
		if cur == nil || !cur.shown || fxHidden(l.day) {
			continue
		}
		c := FxCurrency{Code: code, Short: fxLangText(cur.short, lang), Note: fxLangText(cur.note, lang), Unit: cur.unit,
			Major: cur.major, Day: l.day, Digits: 2}
		if code != "USD" {
			c.Stale = fxStale(l.day)
		} else {
			c.Day = ""
		}
		if fxNoDecimals[code] {
			c.Digits = 0
		}
		if len(cur.amounts) > 0 {
			c.Out, c.In = cur.amounts, cur.amounts
		} else {
			c.Out, c.In = fx.DefaultAmounts(l.v, false), fx.DefaultAmounts(l.v, true)
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Major != out[j].Major {
			return out[i].Major
		}
		return out[i].Code < out[j].Code
	})
	return out, nil
}

// fxStaleMajors are the majors without a price for over four trading days.
func (a *App) fxStaleMajors(ctx context.Context) ([]string, error) {
	var out []string
	for _, c := range fx.Majors {
		if c == "USD" {
			continue
		}
		var day *string
		if err := a.DB.QueryRow(ctx, `SELECT max(day)::text FROM fx_rates WHERE src='blend' AND ccy=$1`, c).Scan(&day); err != nil {
			return nil, err
		}
		if day == nil || fxStale(*day) {
			out = append(out, c)
		}
	}
	return out, nil
}

// fxRound is a number cut to n significant digits, for the back office.
func fxRound(v float64, n int) float64 {
	if v == 0 {
		return 0
	}
	p := math.Pow(10, float64(n)-math.Ceil(math.Log10(math.Abs(v))))
	return math.Round(v*p) / p
}

// FxCountryOption is a country the customer can pick (HL10): its money, and
// whether the platform's mall is there (those are listed first).
type FxCountryOption struct {
	Country string `json:"country"`
	Local   string `json:"local"`
	Mall    bool   `json:"mall,omitempty"`
}

// FxCountryOptions is every country whose money the page shows.
func (a *App) FxCountryOptions(ctx context.Context) ([]FxCountryOption, error) {
	return fxCached(a, ctx, "countries", func(ctx context.Context) ([]FxCountryOption, error) {
		curs, err := a.fxCurrencies(ctx)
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
		out := []FxCountryOption{}
		for cc := range currencyByCountry {
			if local := fxLocalOf(cc); fxShownCode(curs, local) {
				out = append(out, FxCountryOption{Country: cc, Local: local, Mall: inMall[cc]})
			}
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Mall != out[j].Mall {
				return out[i].Mall
			}
			return out[i].Country < out[j].Country
		})
		return out, nil
	})
}
