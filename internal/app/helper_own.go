package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/help"
)

// The platform's own tips and its holiday calendar (docs/HELPER_DESIGN.md
// §12.9, §11.4 新功能公告): written in the back office's 提示 tab, served
// with the catalog through the overlay (helper_admin.go), counted and
// paused like the files' tips. A tip is picked from what is there: a page of
// the side, the conditions the browser knows, an entry of the catalog; it
// never says money (§15) and is not made up by a model (ZS41).

// HelperOwnTip is a tip the platform wrote.
type HelperOwnTip struct {
	ID        int64             `json:"id"`
	TipID     string            `json:"tip_id"`
	Side      string            `json:"side"`
	Kind      string            `json:"kind"`
	Page      string            `json:"page"`
	If        []string          `json:"if"`
	Unless    []string          `json:"unless"`
	Text      map[string]string `json:"text"`
	Go        string            `json:"go"`
	GoTo      string            `json:"go_title"`
	Kinds     []string          `json:"kinds"`
	From      string            `json:"from"`
	Until     string            `json:"until"`
	By        string            `json:"by"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// tip is the tip as the catalog serves it.
func (t *HelperOwnTip) tip() help.Tip {
	out := help.Tip{ID: t.TipID, Page: t.Page, Kind: t.Kind, If: t.If, Unless: t.Unless, Text: help.PlatformTipKey(t.ID), Go: t.Go, From: t.From, Until: t.Until}
	if len(t.Kinds) > 0 {
		out.For = &help.For{Kinds: t.Kinds}
	}
	return out
}

func (a *App) helperOwnTips(ctx context.Context, side string) ([]*HelperOwnTip, error) {
	rows, err := a.DB.Query(ctx, `SELECT t.id, t.side, t.kind, t.page, t.if_all, t.unless_any, t.text, t.go, t.kinds,
			COALESCE(to_char(t.day_from, 'YYYY-MM-DD'), ''), COALESCE(to_char(t.day_until, 'YYYY-MM-DD'), ''),
			COALESCE(u.display_name, ''), t.updated_at
		FROM helper_tips t LEFT JOIN users u ON u.id = t.by_admin WHERE $1 = '' OR t.side = $1 ORDER BY t.id DESC`, side)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*HelperOwnTip{}
	for rows.Next() {
		t := &HelperOwnTip{}
		if err := rows.Scan(&t.ID, &t.Side, &t.Kind, &t.Page, &t.If, &t.Unless, &t.Text, &t.Go, &t.Kinds, &t.From, &t.Until, &t.By, &t.UpdatedAt); err != nil {
			return nil, err
		}
		t.TipID = help.PlatformTipID(t.Side, t.ID)
		if e := help.EntryOf(t.Side, t.Go); e != nil {
			t.GoTo = help.TitleOf(e, "zh")
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// HelperOwnTipIn is a tip as the platform writes it.
type HelperOwnTipIn struct {
	Side   string            `json:"side"`
	Kind   string            `json:"kind"`
	Page   string            `json:"page"`
	If     []string          `json:"if"`
	Unless []string          `json:"unless"`
	Text   map[string]string `json:"text"`
	Go     string            `json:"go"`
	Kinds  []string          `json:"kinds"`
	From   string            `json:"from"`
	Until  string            `json:"until"`
}

// ZS41: a tip is one or two sentences, at most 40 characters in Chinese;
// the other languages may be longer.
const (
	helperTipZh    = 40
	helperTipOther = 160
)

// only {k} (the search's keys) is filled in a platform's tip: a count needs
// a todo of the code's
var helperHoleRe = regexp.MustCompile(`\{[^}]*\}`)

// HelperPage is a page a tip can be said on.
type HelperPage struct {
	Page  string `json:"page"`
	Title string `json:"title"`
}

// helperPages are a side's pages in the catalog, as a tip names them (the
// route when it has parts: /o/:token).
func helperPages(side string) ([]HelperPage, error) {
	s, err := help.Catalog(side)
	if err != nil {
		return nil, err
	}
	var out []HelperPage
	for i := range s.Entries {
		e := &s.Entries[i]
		if e.Kind != "page" {
			continue
		}
		p := e.Route
		if p == "" {
			p = e.Page
		}
		if p != "" && !slices.ContainsFunc(out, func(x HelperPage) bool { return x.Page == p }) {
			out = append(out, HelperPage{Page: p, Title: help.TitleOf(e, "zh")})
		}
	}
	return out, nil
}

func cleanOwnTip(in *HelperOwnTipIn) error {
	if !slices.Contains(help.TipSides, in.Side) {
		return ErrValidation("side is one of customer, merchant, hq, work")
	}
	if in.Kind != help.TTrick && in.Kind != help.TNews {
		return ErrValidation("kind is trick or news")
	}
	if in.Page != "" {
		pages, err := helperPages(in.Side)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(pages, func(p HelperPage) bool { return p.Page == in.Page }) {
			return ErrValidation("page is a page of that side's catalog")
		}
	}
	conds := func(cs []string) ([]string, error) {
		out := []string{}
		for _, c := range cs {
			sides, ok := help.TipConditions[c]
			if !ok || !slices.Contains(sides, in.Side) || strings.HasPrefix(c, "todo:") {
				return nil, ErrValidation("a condition is one of that side's (not a todo: those are the code's)")
			}
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
		return out, nil
	}
	var err error
	if in.If, err = conds(in.If); err != nil {
		return err
	}
	if in.Unless, err = conds(in.Unless); err != nil {
		return err
	}
	for _, c := range in.If {
		if slices.Contains(in.Unless, c) {
			return ErrValidation("a condition is in if or in unless, not both")
		}
	}
	if in.Text, err = cleanLangs(in.Text, helperTipOther, helperTipOther, "what it says"); err != nil {
		return err
	}
	if in.Text["zh"] == "" {
		return ErrValidation("a tip says something in Chinese")
	}
	if utf8.RuneCountInString(in.Text["zh"]) > helperTipZh {
		return ErrValidation("a tip is at most 40 characters in Chinese (ZS41)")
	}
	for l, s := range in.Text {
		for _, h := range helperHoleRe.FindAllString(s, -1) {
			if h != "{k}" || !strings.Contains(in.Text["zh"], "{k}") {
				return ErrValidation("only {k} (the search's keys) is filled in, in every language as in Chinese: " + l)
			}
		}
		if strings.Contains(in.Text["zh"], "{k}") && !strings.Contains(s, "{k}") {
			return ErrValidation("{k} is in every language as in Chinese: " + l)
		}
	}
	if in.Go != "" {
		e := help.EntryOf(in.Side, in.Go)
		if e == nil || e.Page == "" {
			return ErrValidation("go is an entry of that side's catalog that has a page")
		}
	}
	var kinds []string
	for _, k := range in.Kinds {
		if !help.IsStoreKind(k) || (in.Side != "merchant" && in.Side != "hq") {
			return ErrValidation("kinds are kinds of store, on the back office's sides")
		}
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	in.Kinds = kinds
	if in.Kinds == nil {
		in.Kinds = []string{}
	}
	for _, d := range []string{in.From, in.Until} {
		if d == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", d); err != nil {
			return ErrValidation("from and until are days (2006-01-02)")
		}
	}
	if in.Kind == help.TNews && in.From == "" {
		return ErrValidation("news has its day: it is news for 60 days from it (ZS30)")
	}
	if in.From != "" && in.Until != "" && in.Until < in.From {
		return ErrValidation("until is not before from")
	}
	return nil
}

func nullDay(d string) *string {
	if d == "" {
		return nil
	}
	return &d
}

// HelperSaveOwnTip writes a tip (id 0) or changes one; the side stays.
func (a *App) HelperSaveOwnTip(ctx context.Context, by, id int64, in HelperOwnTipIn) (*HelperOwnTip, error) {
	var made []string
	var before []map[string]string
	if id > 0 {
		var side string
		before = make([]map[string]string, 1)
		err := a.DB.QueryRow(ctx, `SELECT side, text, made FROM helper_tips WHERE id = $1`, id).Scan(&side, &before[0], &made)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		in.Side = side
	}
	if err := cleanOwnTip(&in); err != nil {
		return nil, err
	}
	made = a.helperFill(ctx, before, made, helperText{"text", in.Text, helperTipOther})
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if id == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO helper_tips (side, kind, page, if_all, unless_any, text, go, kinds, day_from, day_until, by_admin, made)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id`,
			in.Side, in.Kind, in.Page, in.If, in.Unless, in.Text, in.Go, in.Kinds, nullDay(in.From), nullDay(in.Until), nullID(by), made).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE helper_tips SET kind = $2, page = $3, if_all = $4, unless_any = $5, text = $6, go = $7, kinds = $8,
			day_from = $9, day_until = $10, by_admin = $11, made = $12, updated_at = now() WHERE id = $1`,
			id, in.Kind, in.Page, in.If, in.Unless, in.Text, in.Go, in.Kinds, nullDay(in.From), nullDay(in.Until), nullID(by), made)
	}
	if err != nil {
		return nil, err
	}
	if err := a.helperSaved(ctx, tx); err != nil {
		return nil, err
	}
	if err := a.helperCommit(ctx, tx); err != nil {
		return nil, err
	}
	ts, err := a.helperOwnTips(ctx, in.Side)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		if t.ID == id {
			return t, nil
		}
	}
	return nil, ErrNotFound
}

// HelperDropOwnTip takes a tip away, with its numbers.
func (a *App) HelperDropOwnTip(ctx context.Context, id int64) error {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var side string
	err = tx.QueryRow(ctx, `DELETE FROM helper_tips WHERE id = $1 RETURNING side`, id).Scan(&side)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	tip := help.PlatformTipID(side, id)
	for _, q := range []string{`DELETE FROM helper_tip_daily WHERE tip_id = $1`, `DELETE FROM helper_tip_paused WHERE tip_id = $1`, `DELETE FROM helper_tip_counted WHERE tip_id = $1`} {
		if _, err := tx.Exec(ctx, q, tip); err != nil {
			return err
		}
	}
	if err := a.helperSaved(ctx, tx); err != nil {
		return err
	}
	return a.helperCommit(ctx, tx)
}

// HelperOwnTips is the form's: a side's own tips and what a tip can pick.
type HelperOwnTips struct {
	Tips    []*HelperOwnTip `json:"tips"`
	Pages   []HelperPage    `json:"pages"`
	Conds   []string        `json:"conds"`
	Entries []HelperPickRow `json:"entries"`
	Kinds   []string        `json:"kinds"`
	Langs   []string        `json:"langs"`
}

// HelperOwnTipsOf is a side's own tips and what a tip there can pick.
func (a *App) HelperOwnTipsOf(ctx context.Context, side string) (*HelperOwnTips, error) {
	if !slices.Contains(help.TipSides, side) {
		return nil, ErrValidation("side is one of customer, merchant, hq, work")
	}
	out := &HelperOwnTips{Conds: []string{}, Entries: []HelperPickRow{}, Langs: help.Langs, Kinds: []string{}}
	var err error
	if out.Tips, err = a.helperOwnTips(ctx, side); err != nil {
		return nil, err
	}
	if out.Pages, err = helperPages(side); err != nil {
		return nil, err
	}
	for c, sides := range help.TipConditions {
		if slices.Contains(sides, side) && !strings.HasPrefix(c, "todo:") {
			out.Conds = append(out.Conds, c)
		}
	}
	sort.Strings(out.Conds)
	s, err := help.Catalog(side)
	if err != nil {
		return nil, err
	}
	for i := range s.Entries {
		if e := &s.Entries[i]; e.Page != "" {
			out.Entries = append(out.Entries, HelperPickRow{ID: e.ID, Kind: e.Kind, Title: help.TitleOf(e, "zh"), Where: help.WhereOf(e, "zh")})
		}
	}
	if side == "merchant" || side == "hq" {
		out.Kinds = help.StoreKinds()
	}
	return out, nil
}

// ---- 节日日历 (§12.9) ----

// HelperHoliday is a holiday of the calendar: one of the files' (the
// platform may turn it off and say which countries), or its own.
type HelperHoliday struct {
	ID        string            `json:"id"`
	N         int64             `json:"n,omitempty"`
	Own       bool              `json:"own"`
	Days      []string          `json:"days"`
	Hat       string            `json:"hat"`
	Text      map[string]string `json:"text"`
	Countries []string          `json:"countries"`
	// FileCountries: the file's, when the platform changed them (Set)
	FileCountries []string   `json:"file_countries"`
	Set           bool       `json:"set"`
	Off           bool       `json:"off"`
	Next          string     `json:"next"`
	By            string     `json:"by"`
	UpdatedAt     *time.Time `json:"updated_at,omitempty"`
}

// helperToday is the platform's day, as its calendar counts: the server's
// own clock is on another (review bea0966 B57b-14).
func helperToday() time.Time {
	loc, err := time.LoadLocation(opsZone)
	if err != nil {
		loc = time.UTC
	}
	return time.Now().In(loc)
}

// nextDay is the next of the days from today on, "" when none comes again.
// 02-29 comes in a leap year only.
func nextDay(days []string, today time.Time) string {
	t := today.Format("2006-01-02")
	best := ""
	for _, d := range days {
		x := d
		if len(d) == 5 {
			x = ""
			for y := today.Year(); y <= today.Year()+8; y++ {
				at := fmt.Sprintf("%04d-%s", y, d)
				if _, err := time.Parse("2006-01-02", at); err == nil && at >= t {
					x = at
					break
				}
			}
		}
		if x >= t && (best == "" || x < best) {
			best = x
		}
	}
	return best
}

type helperHolidaySet struct {
	off       bool
	countries []string
	by        string
	at        time.Time
}

func (a *App) helperHolidaySets(ctx context.Context) (map[string]helperHolidaySet, error) {
	rows, err := a.DB.Query(ctx, `SELECT s.holiday_id, s.off, s.countries, COALESCE(u.display_name, ''), s.updated_at
		FROM helper_holiday_set s LEFT JOIN users u ON u.id = s.by_admin`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]helperHolidaySet{}
	for rows.Next() {
		var id string
		var s helperHolidaySet
		if err := rows.Scan(&id, &s.off, &s.countries, &s.by, &s.at); err != nil {
			return nil, err
		}
		out[id] = s
	}
	return out, rows.Err()
}

func (a *App) helperOwnHolidays(ctx context.Context) ([]HelperHoliday, error) {
	rows, err := a.DB.Query(ctx, `SELECT h.id, h.days, h.hat, h.text, h.countries, COALESCE(u.display_name, ''), h.updated_at
		FROM helper_holidays h LEFT JOIN users u ON u.id = h.by_admin ORDER BY h.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HelperHoliday
	for rows.Next() {
		h := HelperHoliday{Own: true, FileCountries: []string{}}
		var at time.Time
		if err := rows.Scan(&h.N, &h.Days, &h.Hat, &h.Text, &h.Countries, &h.By, &at); err != nil {
			return nil, err
		}
		h.ID, h.UpdatedAt = help.PlatformHolidayID(h.N), &at
		out = append(out, h)
	}
	return out, rows.Err()
}

// helperHolidaysServed is the calendar as the catalog serves it, with the
// texts of the platform's own; nil when the platform changed nothing.
func (a *App) helperHolidaysServed(ctx context.Context) ([]help.Holiday, map[string]help.Text, error) {
	sets, err := a.helperHolidaySets(ctx)
	if err != nil {
		return nil, nil, err
	}
	own, err := a.helperOwnHolidays(ctx)
	if err != nil {
		return nil, nil, err
	}
	if len(sets) == 0 && len(own) == 0 {
		return nil, nil, nil
	}
	files, err := help.Holidays()
	if err != nil {
		return nil, nil, err
	}
	out := []help.Holiday{}
	for _, h := range files {
		s, ok := sets[h.ID]
		if ok && s.off {
			continue
		}
		if ok && s.countries != nil {
			h.Countries = s.countries
		}
		out = append(out, h)
	}
	texts := map[string]help.Text{}
	for _, h := range own {
		key := help.PlatformHolidayKey(h.N)
		out = append(out, help.Holiday{ID: h.ID, Days: h.Days, Hat: h.Hat, Text: key, Countries: h.Countries})
		texts[key] = help.Text(h.Text)
	}
	return out, texts, nil
}

// HelperHolidaysOf is the calendar for the 提示 tab: the files' and the
// platform's own, the next to come first.
type HelperHolidaysOf struct {
	Holidays []HelperHoliday `json:"holidays"`
	Hats     []string        `json:"hats"`
	Langs    []string        `json:"langs"`
}

func (a *App) HelperHolidays(ctx context.Context) (*HelperHolidaysOf, error) {
	files, err := help.Holidays()
	if err != nil {
		return nil, err
	}
	sets, err := a.helperHolidaySets(ctx)
	if err != nil {
		return nil, err
	}
	today := helperToday()
	out := &HelperHolidaysOf{Holidays: []HelperHoliday{}, Hats: help.Hats(), Langs: help.Langs}
	for _, f := range files {
		key := help.Text{"key": f.Text}
		h := HelperHoliday{ID: f.ID, Days: f.Days, Hat: f.Hat, Text: map[string]string{"zh": help.In(key, "zh"), "en": help.In(key, "en")},
			Countries: f.Countries, FileCountries: f.Countries}
		if s, ok := sets[f.ID]; ok {
			h.Off, h.By, h.UpdatedAt = s.off, s.by, &s.at
			if s.countries != nil {
				h.Countries, h.Set = s.countries, true
			}
		}
		if h.Countries == nil {
			h.Countries = []string{}
		}
		if h.FileCountries == nil {
			h.FileCountries = []string{}
		}
		out.Holidays = append(out.Holidays, h)
	}
	own, err := a.helperOwnHolidays(ctx)
	if err != nil {
		return nil, err
	}
	out.Holidays = append(out.Holidays, own...)
	for i := range out.Holidays {
		out.Holidays[i].Next = nextDay(out.Holidays[i].Days, today)
	}
	sort.SliceStable(out.Holidays, func(i, j int) bool {
		a, b := out.Holidays[i].Next, out.Holidays[j].Next
		if (a == "") != (b == "") {
			return b == ""
		}
		return a < b
	})
	return out, nil
}

func cleanCountries(cs []string) ([]string, error) {
	out := []string{}
	for _, c := range cs {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" {
			continue
		}
		if !help.CountryRe.MatchString(c) {
			return nil, ErrValidation("a country is its two letters (PH)")
		}
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out, nil
}

// HelperHolidaySetIn: a file's holiday off, or greeted in these countries
// (nil: the file's; empty: every country).
type HelperHolidaySetIn struct {
	Off       bool      `json:"off"`
	Countries *[]string `json:"countries"`
}

// HelperSetHoliday turns a holiday of the files off or on and says where it
// is greeted.
func (a *App) HelperSetHoliday(ctx context.Context, by int64, id string, in HelperHolidaySetIn) error {
	files, err := help.Holidays()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(files, func(h help.Holiday) bool { return h.ID == id }) {
		return ErrNotFound
	}
	var cs []string
	if in.Countries != nil {
		if cs, err = cleanCountries(*in.Countries); err != nil {
			return err
		}
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if !in.Off && in.Countries == nil {
		_, err = tx.Exec(ctx, `DELETE FROM helper_holiday_set WHERE holiday_id = $1`, id)
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO helper_holiday_set (holiday_id, off, countries, by_admin) VALUES ($1, $2, $3, $4)
			ON CONFLICT (holiday_id) DO UPDATE SET off = $2, countries = $3, by_admin = $4, updated_at = now()`, id, in.Off, cs, nullID(by))
	}
	if err != nil {
		return err
	}
	if err := a.helperSaved(ctx, tx); err != nil {
		return err
	}
	return a.helperCommit(ctx, tx)
}

// HelperHolidayIn is a holiday the platform adds.
type HelperHolidayIn struct {
	Days      []string          `json:"days"`
	Hat       string            `json:"hat"`
	Text      map[string]string `json:"text"`
	Countries []string          `json:"countries"`
}

func cleanHoliday(in *HelperHolidayIn) error {
	var days []string
	for _, d := range in.Days {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if !help.HolidayDay(d) {
			return ErrValidation("a day is MM-DD (every year) or 2006-01-02")
		}
		if !slices.Contains(days, d) {
			days = append(days, d)
		}
	}
	if len(days) == 0 || len(days) > 20 {
		return ErrValidation("a holiday has 1 to 20 days")
	}
	in.Days = days
	if !slices.Contains(help.Hats(), in.Hat) {
		return ErrValidation("hat is one of " + strings.Join(help.Hats(), ", "))
	}
	var err error
	if in.Text, err = cleanLangs(in.Text, helperTipOther, helperTipOther, "the greeting"); err != nil {
		return err
	}
	if in.Text["zh"] == "" {
		return ErrValidation("a holiday greets in Chinese")
	}
	if utf8.RuneCountInString(in.Text["zh"]) > helperTipZh {
		return ErrValidation("a greeting is at most 40 characters in Chinese (ZS41)")
	}
	for _, s := range in.Text {
		if helperHoleRe.MatchString(s) {
			return ErrValidation("a greeting fills nothing in")
		}
	}
	in.Countries, err = cleanCountries(in.Countries)
	return err
}

// HelperSaveHoliday writes the platform's own holiday (n 0) or changes one.
func (a *App) HelperSaveHoliday(ctx context.Context, by, n int64, in HelperHolidayIn) (*HelperHoliday, error) {
	if err := cleanHoliday(&in); err != nil {
		return nil, err
	}
	var made []string
	var before []map[string]string
	if n != 0 {
		before = make([]map[string]string, 1)
		err := a.DB.QueryRow(ctx, `SELECT text, made FROM helper_holidays WHERE id = $1`, n).Scan(&before[0], &made)
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
	}
	made = a.helperFill(ctx, before, made, helperText{"text", in.Text, helperTipOther})
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if n == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO helper_holidays (days, hat, text, countries, by_admin, made) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			in.Days, in.Hat, in.Text, in.Countries, nullID(by), made).Scan(&n)
	} else {
		var tag interface{ RowsAffected() int64 }
		tag, err = tx.Exec(ctx, `UPDATE helper_holidays SET days = $2, hat = $3, text = $4, countries = $5, by_admin = $6, made = $7, updated_at = now() WHERE id = $1`,
			n, in.Days, in.Hat, in.Text, in.Countries, nullID(by), made)
		if err == nil && tag.RowsAffected() == 0 {
			return nil, ErrNotFound
		}
	}
	if err != nil {
		return nil, err
	}
	if err := a.helperSaved(ctx, tx); err != nil {
		return nil, err
	}
	if err := a.helperCommit(ctx, tx); err != nil {
		return nil, err
	}
	own, err := a.helperOwnHolidays(ctx)
	if err != nil {
		return nil, err
	}
	for i := range own {
		if own[i].N == n {
			own[i].Next = nextDay(own[i].Days, helperToday())
			return &own[i], nil
		}
	}
	return nil, ErrNotFound
}

// HelperDropHoliday takes the platform's own holiday away.
func (a *App) HelperDropHoliday(ctx context.Context, n int64) error {
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM helper_holidays WHERE id = $1`, n)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := a.helperSaved(ctx, tx); err != nil {
		return err
	}
	return a.helperCommit(ctx, tx)
}
