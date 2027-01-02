package app

import (
	"context"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// 快递集运第二批：在平台挑商家 (docs/PARCEL_DESIGN.md §4.1, §4.2, §6). The
// platform checks a forwarder before the mall and the comparison list it
// (the licence rules, with one for every country), keeps the table of what
// may not be sent (the store may only add to it), refuses grey clearance in
// what a store writes, counts how long each line really takes, and compares
// the lines of the forwarders of a country for one parcel. No amounts change:
// the comparison prices with pricing.Freight as the packing desk does, and
// says it is an estimate.

// ---- what a store writes (§6.3, Q17) ----

// parcelGreyWords are words that sell grey clearance: never on a line's
// name or customs, nor on a forwarder's introduction.
var parcelGreyWords = []string{"灰清", "灰关", "灰色清关", "包过", "包通关", "免查验", "不查验", "免检", "走私", "水客", "不用报关",
	"免报关", "不报关", "逃税", "避税", "偷税", "grey clearance", "gray clearance", "smuggl", "no customs", "customs free"}

// checkParcelWords refuses a text with a grey clearance word or a word the
// platform blocks anywhere (the community's list).
func (a *App) checkParcelWords(ctx context.Context, texts ...string) error {
	text := strings.Join(texts, "\n")
	n := normText(text)
	hits := []string{}
	for _, w := range parcelGreyWords {
		if strings.Contains(n, normText(w)) {
			hits = append(hits, w)
		}
	}
	chk, err := a.checkText(ctx, text, true)
	if err != nil {
		return err
	}
	if chk.Block {
		hits = append(hits, chk.Hits...)
	}
	if len(hits) > 0 {
		return ErrD(http.StatusBadRequest, "PARCEL_WORDS", "a parcel forwarder may not write this", map[string]any{"words": hits})
	}
	return nil
}

// ---- checked before it sells stored value (§6.1, Q15) ----

// checkParcelStored refuses stored value to a store that sends parcels and
// is not checked yet: a forwarder holds its customers' goods and money.
func checkParcelStored(ctx context.Context, q Querier, branchID int64) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT NOT ('parcel' = ANY (b.service_modes)) OR `+parcelCheckedSQL+` FROM branches b WHERE b.id=$1`,
		branchID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return Err(http.StatusConflict, "PARCEL_UNCHECKED", "a parcel forwarder sells stored value once the platform has checked it")
	}
	return nil
}

// parcelChecked says whether the store's parcel side was checked by the
// platform (a verified parcel licence): "平台已核对".
func parcelChecked(ctx context.Context, q Querier, branchID int64) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branch_licences bl JOIN licence_rules lr ON lr.id = bl.rule_id
		WHERE bl.branch_id=$1 AND bl.status='verified' AND lr.industry='parcel' AND lr.active)`, branchID).Scan(&ok)
	return ok, err
}

// ---- the kind of store's examples (§5.1, 行业模板) ----

// planPriced says whether a plan has a price at all.
func planPriced(p pricing.LinePlan) bool {
	switch p.Calc {
	case pricing.CalcFirstExtra:
		return p.FirstPrice > 0 || p.ExtraPrice > 0
	case pricing.CalcTiers:
		for _, t := range p.Tiers {
			if t.PerKg > 0 {
				return true
			}
		}
		return false
	case pricing.CalcVolume:
		return p.CbmPrice > 0
	}
	return false
}

// parcelExampleLines are the usual lines of a forwarder (§10.3): air for
// general goods, sea for general goods and food, sea for bulky goods by
// volume. They come off and without prices: the store fills in its own.
var parcelExampleLines = []ParcelLine{
	{Name: "空运普货", NameEn: "Air, general goods", Mode: "air", DaysMin: 5, DaysMax: 8, DepartDays: []int{2, 5}, CutoffDays: 1,
		CutoffTime: "18:00", TaxIncluded: true, Customs: "包税清关，我们统一报关", Goods: []string{"general"},
		Plan: pricing.LinePlan{Calc: pricing.CalcFirstExtra, Divisor: 6000, StepG: 500, MinG: 1000, FirstG: 1000, ExtraG: 500}},
	{Name: "海运普货", NameEn: "Sea, general goods", Mode: "sea", DaysMin: 15, DaysMax: 25, DepartDays: []int{3}, CutoffDays: 2,
		CutoffTime: "18:00", TaxIncluded: true, Customs: "包税清关，我们统一报关", Goods: []string{"general", "food"},
		Plan: pricing.LinePlan{Calc: pricing.CalcTiers, Divisor: 6000, StepG: 500, MinG: 3000,
			Tiers: []pricing.Tier{{UpToG: 10000}, {UpToG: 30000}, {}}}},
	{Name: "海运大件", NameEn: "Sea, bulky items", Mode: "sea", DaysMin: 20, DaysMax: 30, DepartDays: []int{3}, CutoffDays: 2,
		CutoffTime: "18:00", TaxIncluded: true, Customs: "包税清关，我们统一报关", Goods: []string{"general", "bulky"},
		Plan: pricing.LinePlan{Calc: pricing.CalcVolume, StepG: 500, MinCC: 100000}},
}

// AddParcelExamples adds the example lines the store has none of by name,
// on its first warehouse; it says how many it added.
func (a *App) AddParcelExamples(ctx context.Context, branchID int64, actor Actor) (int, error) {
	whs, err := a.ParcelWarehouses(ctx, branchID)
	if err != nil {
		return 0, err
	}
	var wh int64
	for _, w := range whs {
		if w.Active {
			wh = w.ID
			break
		}
	}
	if wh == 0 {
		return 0, Err(http.StatusConflict, "NO_WAREHOUSE", "add the warehouse in China first")
	}
	have, err := linesOf(ctx, a.DB, branchID, false)
	if err != nil {
		return 0, err
	}
	n := 0
	for i, x := range parcelExampleLines {
		if slices.ContainsFunc(have, func(l *ParcelLine) bool { return l.Name == x.Name }) {
			continue
		}
		x.WarehouseID, x.Sort = wh, len(have)+i
		x.Goods, x.DepartDays = slices.Clone(x.Goods), slices.Clone(x.DepartDays)
		x.Plan.Tiers = slices.Clone(x.Plan.Tiers)
		if _, err := a.SaveParcelLine(ctx, branchID, 0, x, actor); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// ---- what may not be sent (§6.2, Q16) ----

// ParcelRule is one line of the platform's table: banned on every line, or
// limited to the lines that take its kind of goods.
type ParcelRule struct {
	ID          int64  `json:"id"`
	CountryCode string `json:"country_code"`
	Kind        string `json:"kind"`
	Goods       string `json:"goods"`
	Name        string `json:"name"`
	NameEn      string `json:"name_en"`
	Note        string `json:"note"`
	NoteEn      string `json:"note_en"`
	Sort        int    `json:"sort"`
	Active      bool   `json:"active"`
}

const parcelRuleCols = `id, country_code, kind, coalesce(goods, ''), name, name_en, note, note_en, sort, active`

func scanParcelRule(r interface{ Scan(...any) error }) (*ParcelRule, error) {
	x := &ParcelRule{}
	return x, r.Scan(&x.ID, &x.CountryCode, &x.Kind, &x.Goods, &x.Name, &x.NameEn, &x.Note, &x.NoteEn, &x.Sort, &x.Active)
}

// ParcelRules lists the platform's table, every country's or one's ("*" for
// the lines for every country).
func (a *App) ParcelRules(ctx context.Context, country string) ([]*ParcelRule, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	rows, err := a.DB.Query(ctx, `SELECT `+parcelRuleCols+` FROM parcel_rules WHERE $1 = '' OR country_code = $1
		ORDER BY country_code, kind, sort, id`, country)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ParcelRule{}
	for rows.Next() {
		x, err := scanParcelRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SaveParcelRule adds (id 0) or changes a line of the table.
func (a *App) SaveParcelRule(ctx context.Context, id int64, in ParcelRule, actor AdminActor) (*ParcelRule, error) {
	in.CountryCode = strings.ToUpper(strings.TrimSpace(in.CountryCode))
	in.Name, in.NameEn = strings.TrimSpace(in.Name), strings.TrimSpace(in.NameEn)
	in.Note, in.NoteEn = strings.TrimSpace(in.Note), strings.TrimSpace(in.NoteEn)
	if in.Kind == "ban" {
		in.Goods = ""
	}
	switch {
	case !countryRe.MatchString(in.CountryCode) && in.CountryCode != "*":
		return nil, ErrValidation("the country is two letters, or * for every country")
	case in.Kind != "ban" && in.Kind != "limit":
		return nil, ErrValidation("a line is banned or limited")
	case in.Kind == "limit" && (in.Goods == "general" || !slices.Contains(parcelGoods, in.Goods)):
		return nil, ErrValidation("a limited line names the kind of goods a line must take")
	case in.Name == "" || len([]rune(in.Name)) > 40 || len([]rune(in.NameEn)) > 80:
		return nil, ErrValidation("the name is 1 to 40 characters")
	case len([]rune(in.Note)) > 200 || len([]rune(in.NoteEn)) > 300:
		return nil, ErrValidation("the note is at most 200 characters")
	}
	var goods *string
	if in.Kind == "limit" {
		goods = &in.Goods
	}
	var out *ParcelRule
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			out, err = scanParcelRule(tx.QueryRow(ctx, `INSERT INTO parcel_rules (country_code, kind, goods, name, name_en, note, note_en,
				sort, active) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+parcelRuleCols,
				in.CountryCode, in.Kind, goods, in.Name, in.NameEn, in.Note, in.NoteEn, in.Sort, in.Active))
		} else {
			out, err = scanParcelRule(tx.QueryRow(ctx, `UPDATE parcel_rules SET country_code=$2, kind=$3, goods=$4, name=$5, name_en=$6,
				note=$7, note_en=$8, sort=$9, active=$10, updated_at=now() WHERE id=$1 RETURNING `+parcelRuleCols,
				id, in.CountryCode, in.Kind, goods, in.Name, in.NameEn, in.Note, in.NoteEn, in.Sort, in.Active))
		}
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "parcel.rule_saved", "parcel_rule", out.ID, map[string]any{"country": out.CountryCode,
			"kind": out.Kind, "name": out.Name, "active": out.Active})
	})
	return out, err
}

// DeleteParcelRule removes a line of the table.
func (a *App) DeleteParcelRule(ctx context.Context, id int64, actor AdminActor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM parcel_rules WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "parcel.rule_deleted", "parcel_rule", id, nil)
	})
}

// StoreParcelRule is a thing the store will not send on top of the
// platform's table (it may only be stricter).
type StoreParcelRule struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Note string `json:"note"`
	Sort int    `json:"sort"`
}

func storeParcelRules(ctx context.Context, q Querier, branchID int64) ([]*StoreParcelRule, error) {
	rows, err := q.Query(ctx, `SELECT id, name, note, sort FROM parcel_store_rules WHERE branch_id=$1 ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*StoreParcelRule{}
	for rows.Next() {
		x := &StoreParcelRule{}
		if err := rows.Scan(&x.ID, &x.Name, &x.Note, &x.Sort); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// StoreParcelRules is the store's own list.
func (a *App) StoreParcelRules(ctx context.Context, branchID int64) ([]*StoreParcelRule, error) {
	return storeParcelRules(ctx, a.DB, branchID)
}

// SaveStoreParcelRule adds (id 0) or changes one of the store's own.
func (a *App) SaveStoreParcelRule(ctx context.Context, branchID, id int64, in StoreParcelRule, actor Actor) (*StoreParcelRule, error) {
	in.Name, in.Note = strings.TrimSpace(in.Name), strings.TrimSpace(in.Note)
	if in.Name == "" || len([]rune(in.Name)) > 40 || len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("the name is 1 to 40 characters, the note at most 200")
	}
	if err := a.checkParcelWords(ctx, in.Name, in.Note); err != nil {
		return nil, err
	}
	out := &StoreParcelRule{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM parcel_store_rules WHERE branch_id=$1`, branchID).Scan(&n); err != nil {
			return err
		}
		var err error
		if id == 0 {
			if n >= 50 {
				return ErrValidation("at most 50 of your own")
			}
			err = tx.QueryRow(ctx, `INSERT INTO parcel_store_rules (branch_id, name, note, sort) VALUES ($1,$2,$3,$4)
				RETURNING id, name, note, sort`, branchID, in.Name, in.Note, in.Sort).Scan(&out.ID, &out.Name, &out.Note, &out.Sort)
		} else {
			err = tx.QueryRow(ctx, `UPDATE parcel_store_rules SET name=$3, note=$4, sort=$5 WHERE id=$2 AND branch_id=$1
				RETURNING id, name, note, sort`, branchID, id, in.Name, in.Note, in.Sort).Scan(&out.ID, &out.Name, &out.Note, &out.Sort)
		}
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "parcel.store_rule_saved", out)
	})
	return out, err
}

// DeleteStoreParcelRule removes one of the store's own.
func (a *App) DeleteStoreParcelRule(ctx context.Context, branchID, id int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM parcel_store_rules WHERE id=$1 AND branch_id=$2`, id, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit(ctx, tx, branchID, 0, actor, "parcel.store_rule_deleted", map[string]any{"id": id})
	})
}

// ParcelRuleSet is what a store will not send, as its customers read it: the
// platform's table for every country and for the store's, and the store's own.
type ParcelRuleSet struct {
	Ban   []ParcelRuleItem `json:"ban"`
	Limit []ParcelRuleItem `json:"limit"`
	Store []ParcelRuleItem `json:"store"`
}

// ParcelRuleItem is one thing; Goods names the kind a line must take (limited).
type ParcelRuleItem struct {
	Name   string `json:"name"`
	NameEn string `json:"name_en,omitempty"`
	Note   string `json:"note"`
	NoteEn string `json:"note_en,omitempty"`
	Goods  string `json:"goods,omitempty"`
}

// parcelRuleSet is the table for a country, and a store's own (branchID 0: none).
func parcelRuleSet(ctx context.Context, q Querier, country string, branchID int64) (*ParcelRuleSet, error) {
	out := &ParcelRuleSet{Ban: []ParcelRuleItem{}, Limit: []ParcelRuleItem{}, Store: []ParcelRuleItem{}}
	rows, err := q.Query(ctx, `SELECT `+parcelRuleCols+` FROM parcel_rules WHERE active AND country_code IN ('*', upper($1))
		ORDER BY kind, CASE WHEN country_code = '*' THEN 0 ELSE 1 END, sort, id`, country)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		x, err := scanParcelRule(rows)
		if err != nil {
			return nil, err
		}
		it := ParcelRuleItem{Name: x.Name, NameEn: x.NameEn, Note: x.Note, NoteEn: x.NoteEn, Goods: x.Goods}
		if x.Kind == "ban" {
			out.Ban = append(out.Ban, it)
		} else {
			out.Limit = append(out.Limit, it)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if branchID == 0 {
		return out, nil
	}
	own, err := storeParcelRules(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	for _, x := range own {
		out.Store = append(out.Store, ParcelRuleItem{Name: x.Name, Note: x.Note})
	}
	return out, nil
}

// ParcelRuleSetOf is the platform's table for the store's country, for its
// own page in the back office.
func (a *App) ParcelRuleSetOf(ctx context.Context, branchID int64) (*ParcelRuleSet, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	return parcelRuleSet(ctx, a.DB, b.CountryCode, 0)
}

// ---- how long the lines really take (§6.4) ----

// lineStatsMin is how many shipments a line needs before its numbers show.
var lineStatsMin = 20

// ParcelLineStats is a line's last 90 days: the shipments that arrived, and when
// there are enough of them, the middle number of days from leaving to
// arriving and the share that took no longer than the line promised.
type ParcelLineStats struct {
	Count  int      `json:"count"`
	Median *float64 `json:"median,omitempty"`
	OnTime *int     `json:"on_time,omitempty"`
}

// lineStats counts the lines' shipments that arrived the last 90 days, by
// the store's calendar: the days from leaving the warehouse (the batch)
// to arriving at the pickup point or the local hub.
func lineStats(ctx context.Context, q Querier, lineIDs []int64) (map[int64]*ParcelLineStats, error) {
	out := map[int64]*ParcelLineStats{}
	if len(lineIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT x.line_id, count(*)::int, percentile_cont(0.5) WITHIN GROUP (ORDER BY x.d)::float8,
			count(*) FILTER (WHERE x.d <= l.days_max)::int
		FROM (SELECT s.line_id, (s.arrived_at AT TIME ZONE b.timezone)::date - (s.departed_at AT TIME ZONE b.timezone)::date AS d
			FROM parcel_shipments s JOIN branches b ON b.id = s.branch_id
			WHERE s.line_id = ANY($1) AND s.arrived_at > now() - interval '90 days' AND s.departed_at IS NOT NULL) x
		JOIN parcel_lines l ON l.id = x.line_id
		GROUP BY x.line_id, l.days_max`, lineIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n, on int
		var med float64
		if err := rows.Scan(&id, &n, &med, &on); err != nil {
			return nil, err
		}
		st := &ParcelLineStats{Count: n}
		if n >= lineStatsMin {
			m := math.Round(med*10) / 10
			pct := int(math.Round(float64(on) * 100 / float64(n)))
			st.Median, st.OnTime = &m, &pct
		}
		out[id] = st
	}
	return out, rows.Err()
}

// shipped90 counts the store's shipments that left the last 90 days.
func shipped90(ctx context.Context, q Querier, branchIDs []int64) (map[int64]int, error) {
	out := map[int64]int{}
	rows, err := q.Query(ctx, `SELECT branch_id, count(*)::int FROM parcel_shipments
		WHERE branch_id = ANY($1) AND departed_at > now() - interval '90 days' GROUP BY branch_id`, branchIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// Departure is the next time a line leaves that a shipment paid now makes:
// the day it leaves and the time to pay by, on the warehouse's clock.
type Departure struct {
	On    string    `json:"on"`
	PayBy time.Time `json:"pay_by"`
}

// nextDeparture works out the line's next departure from now; nil for a line
// with no set days (it leaves when it is full).
func nextDeparture(l *ParcelLine, tz *time.Location, now time.Time) *Departure {
	if len(l.DepartDays) == 0 {
		return nil
	}
	hh, mm := 18, 0
	if t, err := time.Parse("15:04", l.CutoffTime); err == nil {
		hh, mm = t.Hour(), t.Minute()
	}
	local := now.In(tz)
	for i := 0; i < 15; i++ {
		d := time.Date(local.Year(), local.Month(), local.Day()+i, 0, 0, 0, 0, tz)
		if !slices.Contains(l.DepartDays, int(d.Weekday())) {
			continue
		}
		cut := time.Date(d.Year(), d.Month(), d.Day()-l.CutoffDays, hh, mm, 0, 0, tz)
		if !local.After(cut) {
			return &Departure{On: d.Format("2006-01-02"), PayBy: cut}
		}
	}
	return nil
}

// warehouseZones are the time zones of the merchant's warehouses.
func warehouseZones(ctx context.Context, q Querier, branchID int64) (map[int64]*time.Location, error) {
	rows, err := q.Query(ctx, `SELECT w.id, w.timezone FROM parcel_warehouses w JOIN branches b ON b.merchant_id = w.merchant_id
		WHERE b.id=$1`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*time.Location{}
	for rows.Next() {
		var id int64
		var tz string
		if err := rows.Scan(&id, &tz); err != nil {
			return nil, err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.UTC
		}
		out[id] = loc
	}
	return out, rows.Err()
}

// customerLines adds to the store's lines what customers see: the real
// times and the next departure.
func customerLines(ctx context.Context, q Querier, branchID int64, lines []*ParcelLine, now time.Time) error {
	ids := make([]int64, 0, len(lines))
	for _, l := range lines {
		ids = append(ids, l.ID)
	}
	stats, err := lineStats(ctx, q, ids)
	if err != nil {
		return err
	}
	zones, err := warehouseZones(ctx, q, branchID)
	if err != nil {
		return err
	}
	for _, l := range lines {
		l.Stats = stats[l.ID]
		if l.Stats == nil {
			l.Stats = &ParcelLineStats{}
		}
		tz := zones[l.WarehouseID]
		if tz == nil {
			tz = time.UTC
		}
		l.Next = nextDeparture(l, tz, now)
		l.Refs = lineRefs(l)
	}
	return nil
}

// LineRef is one reference price of a line: a box of G grams, or of CC
// cubic centimetres on a line by volume; Total is the freight, surcharges
// and the line's fixed fee.
type LineRef struct {
	G     int64 `json:"g,omitempty"`
	CC    int64 `json:"cc,omitempty"`
	Total int64 `json:"total"`
}

// lineRefs prices 1, 2, 5 and 10 kg on a line by weight, 0.1, 0.5 and 1 m³
// on a line by volume (one box each, as pricing.Freight prices a box; a box
// by weight is 1 cm a side, so its volume never counts).
func lineRefs(l *ParcelLine) []LineRef {
	boxes := []pricing.Box{{WeightG: 1000, L: 1, W: 1, H: 1}, {WeightG: 2000, L: 1, W: 1, H: 1}, {WeightG: 5000, L: 1, W: 1, H: 1},
		{WeightG: 10000, L: 1, W: 1, H: 1}}
	if l.Plan.Calc == pricing.CalcVolume {
		boxes = []pricing.Box{{WeightG: 1000, L: 50, W: 50, H: 40}, {WeightG: 1000, L: 100, W: 100, H: 50}, {WeightG: 1000, L: 100, W: 100, H: 100}}
	}
	out := []LineRef{}
	for _, b := range boxes {
		r, err := pricing.Freight(l.Plan, []pricing.Box{b})
		if err != nil || r.TooBig {
			continue
		}
		ref := LineRef{G: b.WeightG, Total: r.Freight + r.Surcharge + l.FixedFee}
		if l.Plan.Calc == pricing.CalcVolume {
			ref = LineRef{CC: b.L * b.W * b.H, Total: ref.Total}
		}
		out = append(out, ref)
	}
	return out
}

// ---- the forwarder's page (§4.2) ----

// ParcelDoor is delivery to the door: the lowest fee of the store's areas.
type ParcelDoor struct {
	FeeFrom int64 `json:"fee_from"`
}

// parcelDoor is nil for a store that does not deliver.
func parcelDoor(ctx context.Context, q Querier, b *Branch) (*ParcelDoor, error) {
	if !b.DeliveryEnabled {
		return nil, nil
	}
	var fee *int64
	if err := q.QueryRow(ctx, `SELECT min(fee) FROM delivery_zones WHERE branch_id=$1 AND active AND polygon IS NOT NULL`,
		b.ID).Scan(&fee); err != nil {
		return nil, err
	}
	if fee == nil {
		return nil, nil
	}
	return &ParcelDoor{FeeFrom: *fee}, nil
}

// fillParcelHome adds to the store's parcel page what a customer choosing a
// forwarder reads: checked or not, the table of what may not be sent, the
// real times, door delivery and the reviews.
func fillParcelHome(ctx context.Context, q Querier, b *Branch, brandID int64, out *ParcelStoreInfo) error {
	var err error
	if out.Checked, err = parcelChecked(ctx, q, b.ID); err != nil {
		return err
	}
	if out.Rules, err = parcelRuleSet(ctx, q, b.CountryCode, b.ID); err != nil {
		return err
	}
	if err := customerLines(ctx, q, b.ID, out.Lines, time.Now()); err != nil {
		return err
	}
	n, err := shipped90(ctx, q, []int64{b.ID})
	if err != nil {
		return err
	}
	out.Shipped90 = n[b.ID]
	if out.Door, err = parcelDoor(ctx, q, b); err != nil {
		return err
	}
	out.Reviews, err = reviewSummary(ctx, q, b.ID, brandID)
	return err
}

// ---- choosing a forwarder: the comparison (§4.1, §6.4, Q14) ----

// ShipQuery is what the customer says: where to, what, how heavy or big
// (weight in grams; the sides in cm, all three or none), and how to list.
type ShipQuery struct {
	Country string
	At      *LatLng
	Goods   []string
	WeightG int64
	L, W, H int64
	// Sort: "" (综合), "price", "days", "rating"; Mode "" or a line's way;
	// Tax: only lines that include the duties; Door / Pickup: only stores
	// that deliver / have a pickup point.
	Sort, Mode        string
	Tax, Door, Pickup bool
}

// ShipOffer is one line of one forwarder, priced for the parcel.
type ShipOffer struct {
	Slug     string `json:"slug"`
	Store    string `json:"store"`
	Logo     string `json:"logo"`
	Currency string `json:"currency"`
	// Rating is the forwarder's score under the platform's rules
	// (rating.go); Reviews is every review.
	Rating    float64 `json:"rating"`
	Reviews   int     `json:"reviews"`
	Checked   bool    `json:"checked"`
	New       bool    `json:"new"`
	Shipped90 int     `json:"shipped_90"`
	// The line, with its real times and next departure.
	Line *ParcelLine `json:"line"`
	// The estimate, whole, as the store's own page gets it: the price and how
	// the box was counted (docs/MALL_LISTS_DESIGN.md §4.3).
	LineQuote
	// From: a line by volume, and the customer gave no size. The box is
	// then priced as 1 cm a side (shipBox), which is only the line's least
	// and no estimate of this parcel: the page writes "from", and the line
	// is not ranked by that price (as on a store's own page, StoreQuote
	// Sized; review 21f1e0c, found with F08+F09a+F09b-4: 20 kg of no known
	// size by sea was the cheapest of the whole comparison).
	From bool `json:"from,omitempty"`
	// Door: it delivers, from this fee; Covers says it reaches the place
	// asked about (nil when no place was given).
	Door   *ParcelDoor `json:"door"`
	Covers *bool       `json:"covers,omitempty"`
	// Point is the nearest pickup point (the first one without a place).
	Point *ShipPoint `json:"point"`
	score float64
	days  float64
	id    int64
	// recent is how many reviews of the last months the score is of, 0
	// for the default score
	recent int
}

// ShipPoint is a pickup point and how far it is (metres; nil without a place).
type ShipPoint struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	Hours     string `json:"hours"`
	DistanceM *int   `json:"distance_m"`
}

// ShipList is the comparison: the offers in their order, and the table of
// what may not be sent to the country.
type ShipList struct {
	Country string         `json:"country"`
	Offers  []*ShipOffer   `json:"offers"`
	Rules   *ParcelRuleSet `json:"rules"`
	// The box as priced, in the words of a store's own quote.
	QuotedBox
	// Modes says what each way of sending (air, sea …) offers this parcel,
	// before one of them is picked but after every other filter (LB9).
	Modes []ShipMode `json:"modes"`
	// Countries are where forwarders are listed, with how many, for the
	// page's "send to" (country codes; the page names them).
	Countries []ShipCountry `json:"countries"`
}

// ShipMode is one way of sending for the parcel asked about: how many lines
// go that way, the fewest and the most days they promise, and the least any
// of them costs. Price is nil when none has an estimate: a line that refuses
// the box, or one by volume without a size, is no price to start from (LB8).
type ShipMode struct {
	Mode     string `json:"mode"`
	Lines    int    `json:"lines"`
	DaysMin  int    `json:"days_min"`
	DaysMax  int    `json:"days_max"`
	Price    *int64 `json:"price,omitempty"`
	Currency string `json:"currency,omitempty"`
}

// shipModes sums the offers up by way of sending, in the order air, sea and
// whatever else there is.
func shipModes(offs []*ShipOffer) []ShipMode {
	out := []ShipMode{}
	mixed := map[string]bool{}
	for _, o := range offs {
		i := slices.IndexFunc(out, func(m ShipMode) bool { return m.Mode == o.Line.Mode })
		if i < 0 {
			i, out = len(out), append(out, ShipMode{Mode: o.Line.Mode, DaysMin: o.Line.DaysMin, DaysMax: o.Line.DaysMax})
		}
		m := &out[i]
		m.Lines++
		m.DaysMin, m.DaysMax = min(m.DaysMin, o.Line.DaysMin), max(m.DaysMax, o.Line.DaysMax)
		if o.From || o.TooBig {
			continue
		}
		if m.Currency != "" && m.Currency != o.Currency {
			mixed[m.Mode] = true // two currencies have no least
		}
		if m.Price == nil || o.Total < *m.Price {
			v := o.Total
			m.Price, m.Currency = &v, o.Currency
		}
	}
	for i := range out {
		if mixed[out[i].Mode] {
			out[i].Price, out[i].Currency = nil, ""
		}
	}
	order := func(m string) int {
		if i := slices.Index([]string{"air", "sea"}, m); i >= 0 {
			return i
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b ShipMode) int {
		if d := order(a.Mode) - order(b.Mode); d != 0 {
			return d
		}
		return strings.Compare(a.Mode, b.Mode)
	})
	return out
}

type ShipCountry struct {
	Code   string `json:"code"`
	Stores int    `json:"stores"`
}

// shipCountries are the countries with forwarders in the comparison.
func shipCountries(ctx context.Context, q Querier) ([]ShipCountry, error) {
	rows, err := q.Query(ctx, `SELECT upper(b.country_code), count(*)::int FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.country_code <> '' AND `+parcelListedSQL+` GROUP BY 1 ORDER BY 2 DESC, 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShipCountry{}
	for rows.Next() {
		var c ShipCountry
		if err := rows.Scan(&c.Code, &c.Stores); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// parcelListedSQL is a forwarder (b, of the merchant m) the comparison lists.
const parcelListedSQL = `b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active' AND fee_locked(m.id) IS NULL
	AND b.mall_listed AND NOT b.mall_hidden AND b.opened_at IS NOT NULL AND 'parcel' = ANY (b.service_modes)
	AND ` + licensedSQL + ` AND ` + parcelCheckedSQL

// shipStoreCap is how many forwarders of a country one comparison looks at.
const shipStoreCap = 200

// ShipCompare lists the lines of a country's forwarders for one parcel.
func (a *App) ShipCompare(ctx context.Context, in ShipQuery) (*ShipList, error) {
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	if !countryRe.MatchString(in.Country) {
		return nil, ErrValidation("choose the country to send to")
	}
	goods := []string{}
	for _, g := range in.Goods {
		if slices.Contains(parcelGoods, g) && !slices.Contains(goods, g) {
			goods = append(goods, g)
		}
	}
	if len(goods) == 0 {
		goods = []string{"general"}
	}
	if in.At != nil && !validLatLng(*in.At) {
		in.At = nil
	}
	box, said, err := shipBox(in.WeightG, in.L, in.W, in.H)
	if err != nil {
		return nil, err
	}
	out := &ShipList{Country: in.Country, Offers: []*ShipOffer{}, QuotedBox: said}
	if out.Rules, err = parcelRuleSet(ctx, a.DB, in.Country, 0); err != nil {
		return nil, err
	}
	if out.Countries, err = shipCountries(ctx, a.DB); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.logo_url, b.opened_at > now() - interval '30 days'
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE upper(b.country_code) = $1 AND `+parcelListedSQL+` ORDER BY b.id LIMIT $2`, in.Country, shipStoreCap)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id   int64
		logo string
		new  bool
	}
	cands := []cand{}
	for rows.Next() {
		var c cand
		if err := rows.Scan(&c.id, &c.logo, &c.new); err != nil {
			rows.Close()
			return nil, err
		}
		cands = append(cands, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(cands))
	for _, c := range cands {
		ids = append(ids, c.id)
	}
	sent, err := shipped90(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	for _, c := range cands {
		b, err := readBranch(ctx, a.DB, c.id)
		if err != nil {
			return nil, err
		}
		offers, err := a.storeOffers(ctx, b, in, goods, box, said.Sized, now)
		if err != nil {
			return nil, err
		}
		if len(offers) == 0 {
			continue
		}
		checked, err := parcelChecked(ctx, a.DB, b.ID)
		if err != nil {
			return nil, err
		}
		sum, err := reviewSummary(ctx, a.DB, b.ID, 0)
		if err != nil {
			return nil, err
		}
		for _, o := range offers {
			o.Slug, o.Store, o.Logo, o.Currency, o.New = b.Slug, b.Name, c.logo, b.Currency, c.new
			o.Rating, o.Reviews, o.Checked, o.Shipped90, o.id = sum.Average, sum.Count, checked, sent[b.ID], b.ID
			if !sum.Default {
				o.recent = sum.Recent
			}
		}
		out.Offers = append(out.Offers, offers...)
	}
	// what the ways of sending offer is the same whichever of them is picked
	out.Modes = shipModes(out.Offers)
	if in.Mode != "" {
		out.Offers = slices.DeleteFunc(out.Offers, func(o *ShipOffer) bool { return o.Line.Mode != in.Mode })
	}
	rankOffers(out.Offers, in.Sort)
	return out, nil
}

// QuotedBox is the box a quote is for, as it was priced: the comparison and
// a store's own page say it alike.
type QuotedBox struct {
	// Assumed: no weight nor size was given, so 1 kg is priced.
	Assumed bool `json:"assumed"`
	// Sized: the customer gave the three sides. Without them the box is
	// priced as 1 cm a side (shipBox), which on a line by volume is only the
	// line's least and no estimate of this parcel: the page shows that line's
	// reference price and leaves it out of "cheapest" (review 21f1e0c
	// F08+F09a+F09b-4: 20 kg with no size read "about ₱90, cheapest" by sea).
	Sized bool `json:"sized"`
	// The weight in grams (0: the customer gave none) and, when sized, the
	// sides in whole centimetres, each rounded up, and the volume in cubic
	// centimetres.
	WeightG int64 `json:"weight_g"`
	L       int64 `json:"l,omitempty"`
	W       int64 `json:"w,omitempty"`
	H       int64 `json:"h,omitempty"`
	CC      int64 `json:"cc,omitempty"`
}

// shipBox is the one box the comparison and a store's page price (§4.1):
// the weight given, with the three sides when given (all three, up to 300
// cm); nothing given is 1 kg (assumed), sides without a weight weigh 1 g.
func shipBox(weightG, l, w, h int64) (pricing.Box, QuotedBox, error) {
	sides := l > 0 || w > 0 || h > 0
	switch {
	case weightG < 0 || weightG > 1_000_000:
		return pricing.Box{}, QuotedBox{}, ErrValidation("the weight is up to 1,000 kg")
	case sides && (l <= 0 || w <= 0 || h <= 0 || l > 300 || w > 300 || h > 300):
		return pricing.Box{}, QuotedBox{}, ErrValidation("give all three sides, up to 300 cm")
	}
	box, said := pricing.Box{WeightG: weightG, L: 1, W: 1, H: 1}, QuotedBox{WeightG: weightG, Sized: sides}
	if sides {
		box.L, box.W, box.H = l, w, h
		said.L, said.W, said.H, said.CC = l, w, h, l*w*h
	}
	if box.WeightG == 0 {
		if sides {
			box.WeightG = 1 // nobody's weight: said stays without one
		} else {
			box.WeightG, said.WeightG, said.Assumed = 1000, 1000, true
		}
	}
	return box, said, nil
}

// LineQuote is one line's estimate for a box: the freight with the over-size
// fee (JY1–JY6), the line's fee a shipment and the two added; not the
// extras, storage, insurance or the door.
type LineQuote struct {
	LineID  int64 `json:"line_id"`
	ChargeG int64 `json:"charge_g"`
	CC      int64 `json:"cc,omitempty"`
	// BoxCC is the box's own volume, before a line by volume rounds it up to
	// its step and its least (CC), so the page can say "0.03 m³, counted as 0.1 m³"
	BoxCC int64 `json:"box_cc,omitempty"`
	// VolumeG is the box's volume weight on this line (JY1), before any
	// rounding; 0 on a line without one (no divisor, or by volume). By says
	// which of the two weights the line charges, the greater: "volume" or
	// "weight" (the same counts as the weight); "" on a line by volume.
	// Least says the line's least weight raised it further (JY2). So the page
	// shows how ChargeG came about and works none of it out itself.
	VolumeG int64  `json:"volume_g,omitempty"`
	By      string `json:"by,omitempty"`
	Least   bool   `json:"least,omitempty"`
	Freight int64  `json:"freight"`
	Fixed   int64  `json:"fixed"`
	Total   int64  `json:"total"`
	TooBig  bool   `json:"too_big,omitempty"`
}

// The weight a line charges a box by (LineQuote.By).
const (
	byVolumeWeight = "volume"
	byActualWeight = "weight"
)

// lineQuote prices a box on a line, for the comparison and a store's page
// alike, with pricing.Freight as the packing desk; false when the line's plan
// cannot. sized: the customer gave the sides; 1 cm a side (shipBox) is no
// size, so there is no volume weight to speak of then.
func lineQuote(l *ParcelLine, box pricing.Box, sized bool) (LineQuote, bool) {
	r, err := pricing.Freight(l.Plan, []pricing.Box{box})
	if err != nil {
		return LineQuote{}, false
	}
	q := LineQuote{LineID: l.ID, ChargeG: r.ChargeG, CC: r.CC, Freight: r.Freight + r.Surcharge, Fixed: l.FixedFee, TooBig: r.TooBig}
	if c := r.Boxes[0]; l.Plan.Calc == pricing.CalcVolume {
		q.BoxCC = c.CC
	} else {
		q.VolumeG, q.By, q.Least = c.VolumeG, byActualWeight, r.ChargeG > c.ChargeG
		if c.VolumeG > box.WeightG {
			q.By = byVolumeWeight
		}
		if !sized {
			q.VolumeG = 0
		}
	}
	q.Total = q.Freight + q.Fixed
	return q, true
}

// StoreQuote is a store's lines priced for a parcel the customer describes
// on its page (店铺页“自己填重量尺寸”).
type StoreQuote struct {
	QuotedBox
	Quotes []LineQuote `json:"quotes"`
}

// QuoteParcelStore prices one box on each of the store's open lines, the
// same box and the same function as the comparison (shipBox, lineQuote):
// list prices, no member level, nothing kept.
func (a *App) QuoteParcelStore(ctx context.Context, slug, try string, weightG, l, w, h int64) (*StoreQuote, error) {
	b, _, err := a.parcelStore(ctx, a.DB, slug, try)
	if err != nil {
		return nil, err
	}
	box, said, err := shipBox(weightG, l, w, h)
	if err != nil {
		return nil, err
	}
	lines, err := linesOf(ctx, a.DB, b.ID, true)
	if err != nil {
		return nil, err
	}
	out := &StoreQuote{QuotedBox: said, Quotes: []LineQuote{}}
	for _, ln := range lines {
		if q, ok := lineQuote(ln, box, said.Sized); ok {
			out.Quotes = append(out.Quotes, q)
		}
	}
	return out, nil
}

// storeOffers prices the parcel on each of a forwarder's lines that takes
// it and passes the customer's filters, whichever way it goes: the way is
// picked after the ways are summed up (shipModes).
func (a *App) storeOffers(ctx context.Context, b *Branch, in ShipQuery, goods []string, box pricing.Box, sized bool, now time.Time) ([]*ShipOffer, error) {
	lines, err := linesOf(ctx, a.DB, b.ID, true)
	if err != nil {
		return nil, err
	}
	points, err := pointsOf(ctx, a.DB, b.ID, true)
	if err != nil {
		return nil, err
	}
	door, err := parcelDoor(ctx, a.DB, b)
	if err != nil {
		return nil, err
	}
	if (in.Door && door == nil) || (in.Pickup && len(points) == 0) || (door == nil && len(points) == 0) {
		return nil, nil
	}
	var covers *bool
	if door != nil && in.At != nil {
		zones, err := loadZones(ctx, a.DB, b.ID, true)
		if err != nil {
			return nil, err
		}
		hit, _ := matchZone(zones, *in.At, b.ZoneToleranceM)
		ok := hit != nil
		covers = &ok
	}
	point := nearestPoint(points, in.At)
	kept := []*ParcelLine{}
	for _, l := range lines {
		takes := true
		for _, g := range goods {
			takes = takes && slices.Contains(l.Goods, g)
		}
		if takes && (!in.Tax || l.TaxIncluded) {
			kept = append(kept, l)
		}
	}
	if err := customerLines(ctx, a.DB, b.ID, kept, now); err != nil {
		return nil, err
	}
	out := []*ShipOffer{}
	for _, l := range kept {
		q, ok := lineQuote(l, box, sized)
		if !ok {
			continue
		}
		o := &ShipOffer{Line: l, LineQuote: q, Door: door, Covers: covers, Point: point}
		o.From = l.Plan.Calc == pricing.CalcVolume && !sized
		o.days = float64(l.DaysMin+l.DaysMax) / 2
		if l.Stats != nil && l.Stats.Median != nil {
			o.days = *l.Stats.Median
		}
		out = append(out, o)
	}
	return out, nil
}

// nearestPoint is the pickup point nearest the place, or the first one.
func nearestPoint(points []*ParcelPoint, at *LatLng) *ShipPoint {
	var best *ParcelPoint
	var bestM *int
	for _, p := range points {
		if at == nil || p.Lat == nil || p.Lng == nil {
			if best == nil {
				best = p
			}
			continue
		}
		m := int(math.Round(metresBetween(LatLng{*p.Lat, *p.Lng}, *at)))
		if bestM == nil || m < *bestM {
			best, bestM = p, &m
		}
	}
	if best == nil {
		return nil
	}
	return &ShipPoint{Name: best.Name, Address: best.Address, Hours: best.Hours, DistanceM: bestM}
}

// rankOffers puts the offers in the order asked. "综合" (§6.4): the price,
// the real days, being on time, the stars and the shipments of the last 90
// days each count, a new store is lifted a little for its first 30 days;
// nobody pays to be placed. A line without enough shipments counts as on
// time 80% of the time, a store with few reviews as 4 stars.
func rankOffers(offs []*ShipOffer, by string) {
	tie := func(i, j int) bool {
		// a price that is only a line's least comes after the estimates
		if offs[i].From != offs[j].From {
			return offs[j].From
		}
		if offs[i].Total != offs[j].Total {
			return offs[i].Total < offs[j].Total
		}
		if offs[i].id != offs[j].id {
			return offs[i].id < offs[j].id
		}
		return offs[i].Line.ID < offs[j].Line.ID
	}
	switch by {
	case "price":
		sort.SliceStable(offs, tie)
		return
	case "days":
		sort.SliceStable(offs, func(i, j int) bool {
			if offs[i].days != offs[j].days {
				return offs[i].days < offs[j].days
			}
			return tie(i, j)
		})
		return
	case "rating":
		sort.SliceStable(offs, func(i, j int) bool {
			if offs[i].Rating != offs[j].Rating {
				return offs[i].Rating > offs[j].Rating
			}
			// the same score: the one more customers gave first, a
			// default score last
			if offs[i].recent != offs[j].recent {
				return offs[i].recent > offs[j].recent
			}
			if offs[i].Reviews != offs[j].Reviews {
				return offs[i].Reviews > offs[j].Reviews
			}
			return tie(i, j)
		})
		return
	}
	if len(offs) == 0 {
		return
	}
	// the price is ranked among the estimates only
	lo, hi := math.Inf(1), math.Inf(-1)
	dlo, dhi := offs[0].days, offs[0].days
	most := 0
	for _, o := range offs {
		if !o.From {
			lo, hi = math.Min(lo, float64(o.Total)), math.Max(hi, float64(o.Total))
		}
		dlo, dhi = math.Min(dlo, o.days), math.Max(dhi, o.days)
		most = max(most, o.Shipped90)
	}
	scale := func(v, lo, hi float64) float64 {
		if hi <= lo {
			return 1
		}
		return (hi - v) / (hi - lo)
	}
	for _, o := range offs {
		onTime, stars, volume := 0.8, 0.8, 0.0
		if o.Line.Stats != nil && o.Line.Stats.OnTime != nil {
			onTime = float64(*o.Line.Stats.OnTime) / 100
		}
		// a default score counts as no score: the neutral 0.8
		if o.recent >= 3 {
			stars = o.Rating / 5
		}
		if most > 0 {
			volume = math.Log1p(float64(o.Shipped90)) / math.Log1p(float64(most))
		}
		// a price not known is neither the best nor the worst
		price := 0.5
		if !o.From {
			price = scale(float64(o.Total), lo, hi)
		}
		o.score = 0.35*price + 0.2*scale(o.days, dlo, dhi) + 0.15*onTime + 0.2*stars + 0.1*volume
		if o.New {
			o.score += 0.05
		}
	}
	sort.SliceStable(offs, func(i, j int) bool {
		if math.Abs(offs[i].score-offs[j].score) > 1e-9 {
			return offs[i].score > offs[j].score
		}
		return tie(i, j)
	})
}

// ---- 寄快递 for search engines (docs/PARCEL_DESIGN.md §4.1, docs/SEO_DESIGN.md) ----

// ship is the comparison's first screen: /ship lists the countries with
// forwarders; /ship/ph the lines there for 1 kg of general goods (the
// page's default), each a link to its store. A country with none is not
// worth a search result.
func (p *page) ship(cc string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if p.site.OwnSite() {
		return redirect(p.local("/")), nil
	}
	mall := a.mallOrigin(p.reqOrigin)
	countries, err := shipCountries(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(countries))
	for _, c := range countries {
		codes = append(codes, c.Code)
	}
	path := "/ship"
	if cc != "" {
		path += "/" + cc
	}
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+path, p.urlLang), Lang: p.lang}
	brand := p.t("sys.seo.brand")
	v := fsPlace{Crumbs: []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}}, CitiesLabel: p.t("sys.seo.ship_countries")}
	langs := indexLangs(codes, nil)
	shown := 0
	if cc == "" {
		v.H1, v.Intro = p.t("sys.seo.ship_h1"), p.t("sys.seo.ship_desc")
	} else {
		code := strings.ToUpper(cc)
		name := countryName(code, p.lang)
		v.H1, v.Intro = p.t("sys.seo.ship_h1_in", "country", name), p.t("sys.seo.ship_desc_in", "country", name)
		v.Crumbs = append(v.Crumbs, fsLink{Text: p.t("sys.seo.ship_h1"), Href: p.local("/ship")})
		l, err := a.ShipCompare(ctx, ShipQuery{Country: code})
		if err != nil {
			return nil, err
		}
		for _, o := range l.Offers {
			line := o.Line.Name
			if p.lang != "zh" && p.lang != "zh-Hant" && o.Line.NameEn != "" {
				line = o.Line.NameEn
			}
			// 1 kg on a line by weight; a line by volume says its price a cubic metre
			price := p.t("sys.seo.ship_from", "price", offerMoney(o.Total, o.Currency))
			if o.Line.Plan.Calc == pricing.CalcVolume {
				price = offerMoney(o.Line.Plan.CbmPrice, o.Currency) + "/m³"
			}
			v.Items = append(v.Items, fsPlaceItem{Name: o.Store + " · " + line, Href: p.local("/mall/s/" + o.Slug), Img: o.Logo,
				Line: p.t("sys.seo.ship_days", "a", strconv.Itoa(o.Line.DaysMin), "b", strconv.Itoa(o.Line.DaysMax)), Price: price})
		}
		shown = len(l.Offers)
		if shown > 0 {
			v.Note = p.t("sys.seo.ship_note")
		} else {
			v.None = p.t("sys.seo.ship_none")
		}
		langs = indexLangs([]string{code}, nil)
	}
	for _, c := range countries {
		if strings.EqualFold(c.Code, cc) {
			continue
		}
		v.Cities = append(v.Cities, fsLink{Text: countryName(c.Code, p.lang) + " " + strconv.Itoa(c.Stores),
			Href: p.local("/ship/" + strings.ToLower(c.Code))})
	}
	switch {
	case (cc == "" && len(countries) == 0) || (cc != "" && shown == 0):
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/") {
		h.Alternates = alternates(mall+path, langs)
	}
	h.Title, h.Description = v.H1+" - "+brand, seoClip(v.Intro, p.lang)
	h.SiteName, h.OGTitle, h.OGDescription, h.OGURL = brand, h.Title, h.Description, h.Canonical
	h.Body = render(fsPlaceTpl, v)
	return h, nil
}
