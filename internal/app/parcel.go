package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Consolidated parcels from China (集运, docs/PARCEL_DESIGN.md): a store's
// customers have what they buy sent to the store's warehouse in China under
// their mark (唛头: the brand's code and their member number); the warehouse
// weighs and photographs each parcel; the customer asks for some to be
// packed and sent on a line; the boxes are measured and the order (kind
// parcel, P-1024) gets its fee lines; it is paid, goes out in a batch, and is
// picked up at a pickup point with a code or brought to the door.
//
// This file holds the store's set-up: its settings, warehouses (the
// merchant's, shared by its stores), lines and their prices, extras and
// pickup points.

// ParcelSettings is a store's settings for parcels (§5.1).
type ParcelSettings struct {
	// FreeDays a parcel is kept for free; PerDay what each day past them
	// costs a parcel (JY7); MaxDays the longest a parcel is kept.
	FreeDays int   `json:"free_days"`
	PerDay   int64 `json:"per_day"`
	MaxDays  int   `json:"max_days"`
	// QuoteDays a quote holds (JY9).
	QuoteDays int `json:"quote_days"`
	// CnyRate is how much of the store's currency one yuan is, in
	// thousandths (7.5 = 7500): declared values are in yuan (JY8). 0 = not
	// set, and nothing can be insured.
	CnyRate int64 `json:"cny_rate"`
	// COD lets the members the store trusts pay when they get their boxes
	// (到付, Q9); each member is let separately (store_members.parcel_cod).
	COD bool `json:"cod"`
	// MinParcels and MinWeightG: the least a customer may ask to have
	// packed (0 = no least).
	MinParcels int   `json:"min_parcels"`
	MinWeightG int64 `json:"min_weight_g"`
	// ProblemDefault is what becomes of a problem parcel its customer did
	// not decide on in problemDays: dispose (the default) or ship; a banned
	// one is disposed of either way (§4.9).
	ProblemDefault string `json:"problem_default"`
	// ReturnFee is what sending a parcel back to its seller costs a parcel
	// (退回卖家, JY6); 0 = free.
	ReturnFee int64 `json:"return_fee"`
	// ClaimDays a customer may ask for a claim after getting the boxes (§5.7).
	ClaimDays int `json:"claim_days"`
	// LabelSize is the thermal paper the store's labels are printed on,
	// width × height in millimetres (标签模板, 第四批 §19); LabelName prints
	// the customer's name on them too (off: the mark only, as the parcel is
	// handled by many hands).
	LabelSize string `json:"label_size"`
	LabelName bool   `json:"label_name"`
	// Levels are up to three member levels of the store's own, each with
	// its price for freight (会员等级价, JY13, 第四批 §20); the store puts a
	// member on one by its number (store_members.parcel_level; 0 is none).
	Levels []ParcelLevel `json:"levels"`
}

// ParcelLevel is a member level and its freight price: RateBP of the line's
// freight (9500 = 95%, 5000–9999). No is its number (1–3), kept when the
// store renames it or takes away another; a new one gets a free number.
type ParcelLevel struct {
	No     int    `json:"no"`
	Name   string `json:"name"`
	RateBP int    `json:"rate_bp"`
}

// level is the store's level numbered n, nil for none or one taken away.
func (s ParcelSettings) level(n int) *ParcelLevel {
	for _, l := range s.Levels {
		if n != 0 && l.No == n {
			return &l
		}
	}
	return nil
}

// LabelSizes are the label papers a store can print on (§19).
var LabelSizes = []string{"100x100", "100x150", "75x50", "60x40"}

var defaultParcelSettings = ParcelSettings{FreeDays: 30, MaxDays: 90, QuoteDays: 7, ProblemDefault: "dispose", ClaimDays: 7,
	LabelSize: "100x100"}

func (s *ParcelSettings) valid() error {
	switch {
	case s.FreeDays < 0 || s.FreeDays > 365, s.MaxDays < 1 || s.MaxDays > 730, s.MaxDays < s.FreeDays:
		return ErrValidation("free days 0–365, keep at most 730 days and not less than the free days")
	case s.PerDay < 0 || s.PerDay > 100_000_00:
		return ErrValidation("invalid fee per day")
	case s.QuoteDays < 1 || s.QuoteDays > 30:
		return ErrValidation("a quote holds 1 to 30 days")
	case s.CnyRate < 0 || s.CnyRate > 100_000_000:
		return ErrValidation("invalid exchange rate")
	case s.MinParcels < 0 || s.MinParcels > 100, s.MinWeightG < 0 || s.MinWeightG > 1_000_000:
		return ErrValidation("invalid least to pack")
	case s.ReturnFee < 0 || s.ReturnFee > 100_000_00:
		return ErrValidation("invalid fee to send a parcel back")
	case s.ClaimDays < 0 || s.ClaimDays > 90:
		return ErrValidation("claims may be asked for 1 to 90 days")
	}
	if s.ProblemDefault == "" {
		s.ProblemDefault = defaultParcelSettings.ProblemDefault
	}
	if s.ProblemDefault != "dispose" && s.ProblemDefault != "ship" {
		return ErrValidation("a problem parcel nobody decided on is disposed of or shipped")
	}
	if s.ClaimDays == 0 {
		s.ClaimDays = defaultParcelSettings.ClaimDays
	}
	if s.LabelSize == "" {
		s.LabelSize = defaultParcelSettings.LabelSize
	}
	if !slices.Contains(LabelSizes, s.LabelSize) {
		return ErrValidation("labels are 100x100, 100x150, 75x50 or 60x40")
	}
	if len(s.Levels) > 3 {
		return ErrValidation("at most three member levels")
	}
	seen, nos := map[string]bool{}, map[int]bool{}
	for _, l := range s.Levels {
		if l.No < 0 || l.No > 3 || (l.No != 0 && nos[l.No]) {
			return ErrValidation("invalid member level")
		}
		nos[l.No] = l.No != 0
	}
	for i := range s.Levels {
		l := &s.Levels[i]
		for n := 1; l.No == 0; n++ {
			if !nos[n] {
				l.No, nos[n] = n, true
			}
		}
		l.Name = strings.TrimSpace(l.Name)
		if n := len([]rune(l.Name)); n < 1 || n > 12 || seen[l.Name] {
			return ErrValidation("each member level needs its own name of up to 12 characters")
		}
		seen[l.Name] = true
		if l.RateBP < 5000 || l.RateBP > 9999 {
			return ErrValidation("a member level pays 50% to 99.99% of the freight")
		}
	}
	if s.Levels == nil {
		s.Levels = []ParcelLevel{}
	}
	return nil
}

// parcelSettings reads a store's parcel settings, the defaults filled in.
func parcelSettings(ctx context.Context, q Querier, branchID int64) (ParcelSettings, error) {
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT parcel_settings FROM branches WHERE id=$1`, branchID).Scan(&raw); err != nil {
		if isNoRows(err) {
			return ParcelSettings{}, ErrNotFound
		}
		return ParcelSettings{}, err
	}
	s := defaultParcelSettings
	_ = json.Unmarshal(raw, &s)
	if s.Levels == nil {
		s.Levels = []ParcelLevel{}
	}
	return s, nil
}

// ParcelSettingsOf is a store's parcel settings.
func (a *App) ParcelSettingsOf(ctx context.Context, branchID int64) (ParcelSettings, error) {
	return parcelSettings(ctx, a.DB, branchID)
}

// SaveParcelSettings changes a store's parcel settings.
func (a *App) SaveParcelSettings(ctx context.Context, branchID int64, in ParcelSettings, actor Actor) (ParcelSettings, error) {
	// the levels that came with their number are the store's levels kept; one
	// that came with none is new, and valid gives it a free number
	given := map[int]bool{}
	for _, l := range in.Levels {
		given[l.No] = l.No != 0
	}
	if err := in.valid(); err != nil {
		return in, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		was, err := parcelSettings(ctx, tx, branchID)
		if err != nil {
			return err
		}
		// insured shipments not quoted for good yet need the rate to be
		// quoted (review 5b80f72 B15a-8)
		if in.CnyRate == 0 {
			if err := noInsuredWaiting(ctx, tx, branchID, 0); err != nil {
				return err
			}
		}
		raw, _ := json.Marshal(in)
		if _, err := tx.Exec(ctx, `UPDATE branches SET parcel_settings=$2 WHERE id=$1`, branchID, raw); err != nil {
			return err
		}
		// a level taken away is no level for its members (JY13). Its number may
		// be a new level's, in this very save too (one level deleted and another
		// added, which takes the number just freed): the members of the level
		// that was are not the new level's, so only the levels kept, the store's
		// own that came back with their number, keep their members (review
		// 5b80f72 B15a-2).
		kept := []int{}
		for _, l := range was.Levels {
			if given[l.No] {
				kept = append(kept, l.No)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE store_members SET parcel_level=0, updated_at=now()
			WHERE branch_id=$1 AND parcel_level <> 0 AND NOT parcel_level = ANY($2)`, branchID, kept); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "parcel.settings_saved", in)
	})
	return in, err
}

// ---- warehouses ----

// ParcelWarehouse is one of the merchant's warehouses in China.
type ParcelWarehouse struct {
	ID int64 `json:"id"`
	// Name is the warehouse's (广州白云仓); Contact how the customer writes
	// the name of who gets it, {store} and {mark} filled in.
	Name     string `json:"name"`
	Contact  string `json:"contact"`
	Phone    string `json:"phone"`
	PhoneExt string `json:"phone_ext"`
	Region   string `json:"region"`
	Address  string `json:"address"`
	Postcode string `json:"postcode"`
	Timezone string `json:"timezone"`
	Active   bool   `json:"active"`
	Sort     int    `json:"sort"`
}

const warehouseCols = `id, name, contact, phone, phone_ext, region, address, postcode, timezone, active, sort`

func scanWarehouse(row interface{ Scan(...any) error }) (*ParcelWarehouse, error) {
	w := &ParcelWarehouse{}
	err := row.Scan(&w.ID, &w.Name, &w.Contact, &w.Phone, &w.PhoneExt, &w.Region, &w.Address, &w.Postcode, &w.Timezone, &w.Active, &w.Sort)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return w, err
}

func (w *ParcelWarehouse) clean() error {
	w.Name, w.Contact, w.Phone = strings.TrimSpace(w.Name), strings.TrimSpace(w.Contact), strings.TrimSpace(w.Phone)
	w.Region, w.Address, w.Postcode = strings.TrimSpace(w.Region), strings.TrimSpace(w.Address), strings.TrimSpace(w.Postcode)
	if w.Contact == "" {
		w.Contact = "{store} {mark}"
	}
	if w.Timezone == "" {
		w.Timezone = "Asia/Shanghai"
	}
	switch {
	case w.Name == "" || len([]rune(w.Name)) > 30:
		return ErrValidation("a warehouse needs a name of up to 30 characters")
	case !strings.Contains(w.Contact, "{mark}") || len([]rune(w.Contact)) > 60:
		return Err(http.StatusUnprocessableEntity, "MARK_MISSING", "the name to write must hold the mark ({mark})")
	case w.Phone == "":
		return ErrValidation("a warehouse needs a phone number")
	case w.Region == "" || len([]rune(w.Region)) > 60 || w.Address == "" || len([]rune(w.Address)) > 200:
		return ErrValidation("a warehouse needs its province, city and district and its address")
	case len(w.Postcode) > 12:
		return ErrValidation("invalid postcode")
	}
	if _, err := time.LoadLocation(w.Timezone); err != nil {
		return ErrValidation("invalid time zone")
	}
	// the warehouse is at home in China (国内仓): a number without its code is Chinese
	var err error
	w.Phone, w.PhoneExt, err = bizPhone(w.Phone, w.PhoneExt, "CN")
	return err
}

// ParcelWarehouses lists the warehouses of the store's merchant.
func (a *App) ParcelWarehouses(ctx context.Context, branchID int64) ([]*ParcelWarehouse, error) {
	return warehousesOf(ctx, a.DB, branchID, false)
}

func warehousesOf(ctx context.Context, q Querier, branchID int64, activeOnly bool) ([]*ParcelWarehouse, error) {
	cond := ""
	if activeOnly {
		cond = " AND active"
	}
	rows, err := q.Query(ctx, `SELECT `+warehouseCols+` FROM parcel_warehouses
		WHERE merchant_id = (SELECT merchant_id FROM branches WHERE id=$1)`+cond+` ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ParcelWarehouse{}
	for rows.Next() {
		w, err := scanWarehouse(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// SaveParcelWarehouse adds (id 0) or changes a warehouse of the store's merchant.
func (a *App) SaveParcelWarehouse(ctx context.Context, branchID, id int64, in ParcelWarehouse, actor Actor) (*ParcelWarehouse, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	var out *ParcelWarehouse
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			out, err = scanWarehouse(tx.QueryRow(ctx, `INSERT INTO parcel_warehouses (merchant_id, name, contact, phone, region,
				address, postcode, timezone, active, sort, phone_ext) SELECT merchant_id, $2,$3,$4,$5,$6,$7,$8,$9,$10,$11 FROM branches WHERE id=$1
				RETURNING `+warehouseCols, branchID, in.Name, in.Contact, in.Phone, in.Region, in.Address, in.Postcode, in.Timezone,
				in.Active, in.Sort, in.PhoneExt))
		} else {
			out, err = scanWarehouse(tx.QueryRow(ctx, `UPDATE parcel_warehouses SET name=$3, contact=$4, phone=$5, region=$6,
				address=$7, postcode=$8, timezone=$9, active=$10, sort=$11, phone_ext=$12
				WHERE id=$2 AND merchant_id = (SELECT merchant_id FROM branches WHERE id=$1) RETURNING `+warehouseCols,
				branchID, id, in.Name, in.Contact, in.Phone, in.Region, in.Address, in.Postcode, in.Timezone, in.Active, in.Sort, in.PhoneExt))
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "parcel.warehouse_saved", out)
	})
	return out, err
}

// warehouseOf reads a warehouse of the store's merchant.
func warehouseOf(ctx context.Context, q Querier, branchID, id int64) (*ParcelWarehouse, error) {
	return scanWarehouse(q.QueryRow(ctx, `SELECT `+warehouseCols+` FROM parcel_warehouses
		WHERE id=$2 AND merchant_id = (SELECT merchant_id FROM branches WHERE id=$1)`, branchID, id))
}

// ---- lines ----

// The kinds of goods a line takes (§2.5): general goods, with a battery,
// liquids and cosmetics, powders, food, large items, brands, medicine.
var parcelGoods = []string{"general", "battery", "liquid", "powder", "food", "bulky", "brand", "medicine"}

// The ways a line goes.
var parcelModes2 = []string{"air", "sea", "land", "express"}

// ParcelLine is a way from one of the warehouses to the store, and its prices (§5.2).
type ParcelLine struct {
	ID            int64  `json:"id"`
	WarehouseID   int64  `json:"warehouse_id"`
	WarehouseName string `json:"warehouse_name"`
	Name          string `json:"name"`
	NameEn        string `json:"name_en"`
	Mode          string `json:"mode"`
	// DaysMin–DaysMax is the time the store promises; DepartDays the days
	// of the week it leaves (0 = Sunday), taking what is paid by CutoffTime
	// CutoffDays before, on the warehouse's clock.
	DaysMin     int    `json:"days_min"`
	DaysMax     int    `json:"days_max"`
	DepartDays  []int  `json:"depart_days"`
	CutoffDays  int    `json:"cutoff_days"`
	CutoffTime  string `json:"cutoff_time"`
	TaxIncluded bool   `json:"tax_included"`
	// Customs says how the goods are cleared, in a sentence.
	Customs string   `json:"customs"`
	NeedsID bool     `json:"needs_id"`
	Goods   []string `json:"goods"`
	// Plan is how the freight is worked out (pricing.LinePlan).
	Plan pricing.LinePlan `json:"plan"`
	// FixedFee is charged once a shipment, as FixedName.
	FixedFee  int64  `json:"fixed_fee"`
	FixedName string `json:"fixed_name"`
	// InsureBP of the declared value insures it, at least InsureMin; 0 =
	// the line does not insure. LostTimes the freight a lost shipment not
	// insured is paid back (JY12).
	InsureBP  int   `json:"insure_bp"`
	InsureMin int64 `json:"insure_min"`
	LostTimes int   `json:"lost_times"`
	Active    bool  `json:"active"`
	Sort      int   `json:"sort"`
	Version   int   `json:"version"`
	// Dips are the tier ends past which a little more weight costs less
	// (JY4): the store is warned, nothing is refused.
	Dips []int64 `json:"dips"`
	// For customers (docs/PARCEL_DESIGN.md §4.1, §4.2): how it really went
	// the last 90 days, and the next time it leaves.
	Stats *ParcelLineStats `json:"stats,omitempty"`
	Next  *Departure       `json:"next,omitempty"`
	// Refs are what a few weights (or sizes, by volume) come to on the line,
	// priced as the packing desk does (the store's page, §4.2).
	Refs []LineRef `json:"refs,omitempty"`
}

const lineCols = `l.id, l.warehouse_id, w.name, l.name, l.name_en, l.mode, l.days_min, l.days_max, l.depart_days,
	l.cutoff_days, l.cutoff_time, l.tax_included, l.customs, l.needs_id, l.goods, l.plan, l.fixed_fee, l.fixed_name,
	l.insure_bp, l.insure_min, l.lost_times, l.active, l.sort, l.version`

const lineFrom = ` FROM parcel_lines l JOIN parcel_warehouses w ON w.id = l.warehouse_id`

func scanLine(row interface{ Scan(...any) error }) (*ParcelLine, error) {
	l := &ParcelLine{}
	var plan []byte
	var days []int16
	err := row.Scan(&l.ID, &l.WarehouseID, &l.WarehouseName, &l.Name, &l.NameEn, &l.Mode, &l.DaysMin, &l.DaysMax, &days,
		&l.CutoffDays, &l.CutoffTime, &l.TaxIncluded, &l.Customs, &l.NeedsID, &l.Goods, &plan, &l.FixedFee, &l.FixedName,
		&l.InsureBP, &l.InsureMin, &l.LostTimes, &l.Active, &l.Sort, &l.Version)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	for _, d := range days {
		l.DepartDays = append(l.DepartDays, int(d))
	}
	if l.DepartDays == nil {
		l.DepartDays = []int{}
	}
	if err := json.Unmarshal(plan, &l.Plan); err != nil {
		return nil, err
	}
	l.Dips = l.Plan.TierDips()
	return l, nil
}

func (l *ParcelLine) clean() error {
	l.Name, l.NameEn, l.Customs = strings.TrimSpace(l.Name), strings.TrimSpace(l.NameEn), strings.TrimSpace(l.Customs)
	l.FixedName = strings.TrimSpace(l.FixedName)
	if l.CutoffTime == "" {
		l.CutoffTime = "18:00"
	}
	slices.Sort(l.DepartDays)
	l.DepartDays = slices.Compact(l.DepartDays)
	goods := []string{}
	for _, g := range parcelGoods {
		if slices.Contains(l.Goods, g) {
			goods = append(goods, g)
		}
	}
	if len(goods) != len(slices.Compact(slices.Sorted(slices.Values(l.Goods)))) || len(goods) == 0 {
		return ErrValidation("choose the kinds of goods the line takes")
	}
	l.Goods = goods
	switch {
	case l.Name == "" || len([]rune(l.Name)) > 30 || len([]rune(l.NameEn)) > 60:
		return ErrValidation("a line needs a name of up to 30 characters")
	case !slices.Contains(parcelModes2, l.Mode):
		return ErrValidation("a line goes by air, sea, land or express")
	case l.DaysMin < 1 || l.DaysMax > 180 || l.DaysMax < l.DaysMin || l.DaysMin > 120:
		return ErrValidation("the days a line takes are 1–180, the most not less than the least")
	case l.CutoffDays < 0 || l.CutoffDays > 7 || !hhmmRe.MatchString(l.CutoffTime):
		return ErrValidation("invalid cut-off")
	case len([]rune(l.Customs)) < 2 || len([]rune(l.Customs)) > 100:
		return ErrValidation("say in a sentence how the goods are cleared")
	case l.FixedFee < 0 || l.FixedFee > 100_000_000 || len([]rune(l.FixedName)) > 30:
		return ErrValidation("invalid fixed fee")
	case l.InsureBP < 0 || l.InsureBP > 3000 || l.InsureMin < 0 || l.InsureMin > 100_000_000:
		return ErrValidation("insurance is 0–30% of the declared value")
	case l.LostTimes < 0 || l.LostTimes > 20:
		return ErrValidation("invalid times the freight")
	}
	for _, d := range l.DepartDays {
		if d < 0 || d > 6 {
			return ErrValidation("invalid day of the week")
		}
	}
	// an example line comes without prices: it is turned on once priced
	if l.Active && !planPriced(l.Plan) {
		return Err(http.StatusUnprocessableEntity, "LINE_UNPRICED", "fill in the prices before turning the line on")
	}
	if l.FixedFee > 0 && l.FixedName == "" {
		l.FixedName = "清关操作费"
	}
	if err := l.Plan.Valid(); err != nil {
		return Err(http.StatusUnprocessableEntity, "PLAN_INCOMPLETE", "the line's prices are incomplete")
	}
	p := &l.Plan
	if p.StepG > 10_000 || p.Divisor > 100_000 || p.MinG > 1_000_000 || p.FirstG > 1_000_000 || p.ExtraG > 1_000_000 ||
		p.OverG > 10_000_000 || p.OverCm > 1000 || p.MaxG > 10_000_000 || p.MaxCm > 1000 || len(p.Tiers) > 10 ||
		p.MinCC > 100_000_000 {
		return ErrValidation("the line's numbers are out of range")
	}
	for _, price := range []int64{p.FirstPrice, p.ExtraPrice, p.CbmPrice, p.OverFee} {
		if price > 100_000_000 {
			return ErrValidation("the line's prices are out of range")
		}
	}
	for _, t := range p.Tiers {
		if t.PerKg > 100_000_000 || t.UpToG > 10_000_000 {
			return ErrValidation("the line's prices are out of range")
		}
	}
	// keep only what the way of charging uses
	switch p.Calc {
	case pricing.CalcFirstExtra:
		p.Tiers, p.CbmPrice, p.MinCC = nil, 0, 0
	case pricing.CalcTiers:
		p.FirstG, p.FirstPrice, p.ExtraG, p.ExtraPrice, p.CbmPrice, p.MinCC = 0, 0, 0, 0, 0, 0
	case pricing.CalcVolume:
		p.Tiers, p.FirstG, p.FirstPrice, p.ExtraG, p.ExtraPrice, p.Divisor = nil, 0, 0, 0, 0, 0
	}
	return nil
}

// ParcelLines lists the store's lines.
func (a *App) ParcelLines(ctx context.Context, branchID int64) ([]*ParcelLine, error) {
	return linesOf(ctx, a.DB, branchID, false)
}

func linesOf(ctx context.Context, q Querier, branchID int64, activeOnly bool) ([]*ParcelLine, error) {
	cond := ""
	if activeOnly {
		cond = " AND l.active AND w.active"
	}
	rows, err := q.Query(ctx, `SELECT `+lineCols+lineFrom+` WHERE l.branch_id=$1`+cond+` ORDER BY l.sort, l.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ParcelLine{}
	for rows.Next() {
		l, err := scanLine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func lineOf(ctx context.Context, q Querier, branchID, id int64) (*ParcelLine, error) {
	return scanLine(q.QueryRow(ctx, `SELECT `+lineCols+lineFrom+` WHERE l.branch_id=$1 AND l.id=$2`, branchID, id))
}

// SaveParcelLine adds (id 0) or changes a line. A change counts for quotes
// from now on: a shipment already quoted keeps its own (JY9).
func (a *App) SaveParcelLine(ctx context.Context, branchID, id int64, in ParcelLine, actor Actor) (*ParcelLine, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	// no grey clearance on the platform (§6.3, Q17)
	if err := a.checkParcelWords(ctx, in.Name, in.NameEn, in.Customs, in.FixedName); err != nil {
		return nil, err
	}
	var out *ParcelLine
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := warehouseOf(ctx, tx, branchID, in.WarehouseID); err != nil {
			if err == ErrNotFound {
				return ErrValidation("choose one of the warehouses")
			}
			return err
		}
		plan, _ := json.Marshal(in.Plan)
		days := make([]int16, 0, len(in.DepartDays))
		for _, d := range in.DepartDays {
			days = append(days, int16(d))
		}
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO parcel_lines (branch_id, warehouse_id, name, name_en, mode, days_min, days_max,
				depart_days, cutoff_days, cutoff_time, tax_included, customs, needs_id, goods, plan, fixed_fee, fixed_name,
				insure_bp, insure_min, lost_times, active, sort)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22) RETURNING id`,
				branchID, in.WarehouseID, in.Name, in.NameEn, in.Mode, in.DaysMin, in.DaysMax, days, in.CutoffDays, in.CutoffTime,
				in.TaxIncluded, in.Customs, in.NeedsID, in.Goods, plan, in.FixedFee, in.FixedName, in.InsureBP, in.InsureMin,
				in.LostTimes, in.Active, in.Sort).Scan(&id); err != nil {
				return err
			}
		} else {
			if in.InsureBP == 0 {
				if err := noInsuredWaiting(ctx, tx, branchID, id); err != nil {
					return err
				}
			}
			tag, err := tx.Exec(ctx, `UPDATE parcel_lines SET warehouse_id=$3, name=$4, name_en=$5, mode=$6, days_min=$7,
				days_max=$8, depart_days=$9, cutoff_days=$10, cutoff_time=$11, tax_included=$12, customs=$13, needs_id=$14,
				goods=$15, plan=$16, fixed_fee=$17, fixed_name=$18, insure_bp=$19, insure_min=$20, lost_times=$21, active=$22,
				sort=$23, version=version+1, updated_at=now() WHERE id=$2 AND branch_id=$1`,
				branchID, id, in.WarehouseID, in.Name, in.NameEn, in.Mode, in.DaysMin, in.DaysMax, days, in.CutoffDays,
				in.CutoffTime, in.TaxIncluded, in.Customs, in.NeedsID, in.Goods, plan, in.FixedFee, in.FixedName, in.InsureBP,
				in.InsureMin, in.LostTimes, in.Active, in.Sort)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		var err error
		if out, err = lineOf(ctx, tx, branchID, id); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "parcel.line_saved", out)
	})
	return out, err
}

// noInsuredWaiting refuses to stop insuring (a line's rate, or the store's
// yuan rate, set to 0) while a shipment asked insured is still to be
// packed or quoted on it (lineID 0: any line of the store): it could be
// neither packed nor quoted again, and nobody can take its insurance off
// (review 5b80f72 B15a-8).
func noInsuredWaiting(ctx context.Context, tx pgx.Tx, branchID, lineID int64) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM parcel_shipments s JOIN orders o ON o.id = s.order_id
		WHERE s.branch_id=$1 AND ($2 = 0 OR s.line_id = $2) AND s.insure AND o.acceptance_status = 'accepted'
			AND (s.status = 'requested' OR (s.status = 'quoted' AND s.committed_at IS NULL))`, branchID, lineID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrD(http.StatusConflict, "INSURED_WAITING", "insured shipments are waiting to be packed or paid: pack them first",
			map[string]any{"shipments": n})
	}
	return nil
}

// FreightTrial is what boxes would cost on a plan, for the line's page (§5.2).
type FreightTrial struct {
	pricing.FreightResult
	Dips []int64 `json:"dips"`
}

// TrialFreight prices boxes on a plan the store is filling in. Nothing is kept.
func (a *App) TrialFreight(plan pricing.LinePlan, boxes []pricing.Box) (*FreightTrial, error) {
	r, err := pricing.Freight(plan, boxes)
	if err != nil {
		return nil, freightErr(err)
	}
	return &FreightTrial{FreightResult: r, Dips: plan.TierDips()}, nil
}

// freightErr is a pricing error as the pages say it.
func freightErr(err error) error {
	switch err {
	case pricing.ErrNoBoxes:
		return ErrValidation("enter at least one box")
	case pricing.ErrBadBox:
		return Err(http.StatusUnprocessableEntity, "BAD_BOX", "each box needs its weight and three sides (1–1000 cm)")
	case pricing.ErrBadPlan:
		return Err(http.StatusUnprocessableEntity, "PLAN_INCOMPLETE", "the line's prices are incomplete")
	case pricing.ErrTooLarge:
		return ErrValidation("the numbers are too large")
	}
	return err
}

// ---- extras ----

// ParcelExtra is an extra service the warehouse does for a price: per
// shipment, per box or per parcel (JY6).
type ParcelExtra struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	NameEn  string  `json:"name_en"`
	Price   int64   `json:"price"`
	Per     string  `json:"per"`
	LineIDs []int64 `json:"line_ids"`
	Active  bool    `json:"active"`
	Sort    int     `json:"sort"`
}

const extraCols = `id, name, name_en, price, per, line_ids, active, sort`

func scanExtra(row interface{ Scan(...any) error }) (*ParcelExtra, error) {
	x := &ParcelExtra{}
	err := row.Scan(&x.ID, &x.Name, &x.NameEn, &x.Price, &x.Per, &x.LineIDs, &x.Active, &x.Sort)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if x.LineIDs == nil {
		x.LineIDs = []int64{}
	}
	return x, err
}

// ParcelExtras lists the store's extras.
func (a *App) ParcelExtras(ctx context.Context, branchID int64) ([]*ParcelExtra, error) {
	return extrasOf(ctx, a.DB, branchID, false)
}

func extrasOf(ctx context.Context, q Querier, branchID int64, activeOnly bool) ([]*ParcelExtra, error) {
	cond := ""
	if activeOnly {
		cond = " AND active"
	}
	rows, err := q.Query(ctx, `SELECT `+extraCols+` FROM parcel_extras WHERE branch_id=$1`+cond+` ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ParcelExtra{}
	for rows.Next() {
		x, err := scanExtra(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// SaveParcelExtra adds (id 0) or changes an extra.
func (a *App) SaveParcelExtra(ctx context.Context, branchID, id int64, in ParcelExtra, actor Actor) (*ParcelExtra, error) {
	in.Name, in.NameEn = strings.TrimSpace(in.Name), strings.TrimSpace(in.NameEn)
	if in.Name == "" || len([]rune(in.Name)) > 30 || len([]rune(in.NameEn)) > 60 {
		return nil, ErrValidation("an extra needs a name of up to 30 characters")
	}
	if in.Price < 0 || in.Price > 100_000_000 || (in.Per != "order" && in.Per != "box" && in.Per != "parcel") {
		return nil, ErrValidation("an extra is priced per shipment, box or parcel")
	}
	if in.LineIDs == nil {
		in.LineIDs = []int64{}
	}
	var out *ParcelExtra
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM parcel_lines WHERE branch_id=$1 AND id = ANY($2)`, branchID, in.LineIDs).Scan(&n); err != nil {
			return err
		}
		if n != len(slices.Compact(slices.Sorted(slices.Values(in.LineIDs)))) {
			return ErrValidation("choose the store's own lines")
		}
		var err error
		if id == 0 {
			out, err = scanExtra(tx.QueryRow(ctx, `INSERT INTO parcel_extras (branch_id, name, name_en, price, per, line_ids, active, sort)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+extraCols, branchID, in.Name, in.NameEn, in.Price, in.Per, in.LineIDs,
				in.Active, in.Sort))
		} else {
			out, err = scanExtra(tx.QueryRow(ctx, `UPDATE parcel_extras SET name=$3, name_en=$4, price=$5, per=$6, line_ids=$7,
				active=$8, sort=$9 WHERE id=$2 AND branch_id=$1 RETURNING `+extraCols, branchID, id, in.Name, in.NameEn, in.Price,
				in.Per, in.LineIDs, in.Active, in.Sort))
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "parcel.extra_saved", out)
	})
	return out, err
}

// ---- pickup points ----

// ParcelPoint is where customers fetch their boxes in the store's country.
type ParcelPoint struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Address  string   `json:"address"`
	Lat      *float64 `json:"lat"`
	Lng      *float64 `json:"lng"`
	Hours    string   `json:"hours"`
	Phone    string   `json:"phone"`
	PhoneExt string   `json:"phone_ext"`
	KeepDays int      `json:"keep_days"`
	Active   bool     `json:"active"`
	Sort     int      `json:"sort"`
}

const pointCols = `id, name, address, lat, lng, hours, phone, phone_ext, keep_days, active, sort`

func scanPoint(row interface{ Scan(...any) error }) (*ParcelPoint, error) {
	p := &ParcelPoint{}
	err := row.Scan(&p.ID, &p.Name, &p.Address, &p.Lat, &p.Lng, &p.Hours, &p.Phone, &p.PhoneExt, &p.KeepDays, &p.Active, &p.Sort)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return p, err
}

// ParcelPoints lists the store's pickup points.
func (a *App) ParcelPoints(ctx context.Context, branchID int64) ([]*ParcelPoint, error) {
	return pointsOf(ctx, a.DB, branchID, false)
}

func pointsOf(ctx context.Context, q Querier, branchID int64, activeOnly bool) ([]*ParcelPoint, error) {
	cond := ""
	if activeOnly {
		cond = " AND active"
	}
	rows, err := q.Query(ctx, `SELECT `+pointCols+` FROM parcel_points WHERE branch_id=$1`+cond+` ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ParcelPoint{}
	for rows.Next() {
		p, err := scanPoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SaveParcelPoint adds (id 0) or changes a pickup point.
func (a *App) SaveParcelPoint(ctx context.Context, branchID, id int64, in ParcelPoint, actor Actor) (*ParcelPoint, error) {
	in.Name, in.Address, in.Hours, in.Phone = strings.TrimSpace(in.Name), strings.TrimSpace(in.Address), strings.TrimSpace(in.Hours), strings.TrimSpace(in.Phone)
	if in.KeepDays == 0 {
		in.KeepDays = 7
	}
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 30 || in.Address == "" || len([]rune(in.Address)) > 200:
		return nil, ErrValidation("a pickup point needs a name and an address")
	case len([]rune(in.Hours)) > 60 || in.KeepDays < 1 || in.KeepDays > 60:
		return nil, ErrValidation("invalid hours or days kept")
	case (in.Lat == nil) != (in.Lng == nil) || (in.Lat != nil && !validLatLng(LatLng{*in.Lat, *in.Lng})):
		return nil, ErrValidation("invalid coordinates")
	}
	// the point's number, one without its code of the store's country
	cc, err := storeCountry(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if in.Phone, in.PhoneExt, err = bizPhone(in.Phone, in.PhoneExt, cc); err != nil {
		return nil, err
	}
	var out *ParcelPoint
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			out, err = scanPoint(tx.QueryRow(ctx, `INSERT INTO parcel_points (branch_id, name, address, lat, lng, hours, phone,
				keep_days, active, sort, phone_ext) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING `+pointCols, branchID, in.Name,
				in.Address, in.Lat, in.Lng, in.Hours, in.Phone, in.KeepDays, in.Active, in.Sort, in.PhoneExt))
		} else {
			out, err = scanPoint(tx.QueryRow(ctx, `UPDATE parcel_points SET name=$3, address=$4, lat=$5, lng=$6, hours=$7,
				phone=$8, keep_days=$9, active=$10, sort=$11, phone_ext=$12 WHERE id=$2 AND branch_id=$1 RETURNING `+pointCols, branchID, id,
				in.Name, in.Address, in.Lat, in.Lng, in.Hours, in.Phone, in.KeepDays, in.Active, in.Sort, in.PhoneExt))
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "parcel.point_saved", out)
	})
	return out, err
}

// ---- marks ----

// markCode is the code a brand's marks start with: the store code for the
// main brand.
func markCode(ctx context.Context, tx pgx.Tx, b *Branch, br *Brand) (string, error) {
	if br.IsMain {
		return ensureStoreCode(ctx, tx, b)
	}
	return br.Code, nil
}

// markOf is a member's mark: the brand's code and the member number, six
// digits at least (PCJ000231).
func markOf(code string, memberNo int) string { return fmt.Sprintf("%s%06d", code, memberNo) }

var markRe = regexp.MustCompile(`^([A-Z0-9]*?)([0-9]{1,8})$`)

// findMark finds the live member of the store a mark names, trying the
// store's brands' codes. A bare number is a member of the main brand.
func findMark(ctx context.Context, q Querier, branchID int64, mark string) (*Member, error) {
	mark = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(mark)))
	if mark == "" || len(mark) > 20 {
		return nil, ErrNotFound
	}
	rows, err := q.Query(ctx, `SELECT br.id, CASE WHEN br.is_main THEN b.store_code ELSE br.code END
		FROM brands br JOIN branches b ON b.id = br.branch_id WHERE br.branch_id=$1 ORDER BY br.is_main DESC, br.id`, branchID)
	if err != nil {
		return nil, err
	}
	type cand struct {
		brand int64
		no    string
	}
	var cands []cand
	var main int64
	for rows.Next() {
		var id int64
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			rows.Close()
			return nil, err
		}
		if main == 0 {
			main = id
		}
		if code != "" && strings.HasPrefix(mark, code) {
			if rest := mark[len(code):]; rest != "" && len(rest) <= 8 && strings.Trim(rest, "0123456789") == "" {
				cands = append(cands, cand{id, rest})
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if strings.Trim(mark, "0123456789") == "" && len(mark) <= 8 && main != 0 {
		cands = append(cands, cand{main, mark})
	}
	for _, c := range cands {
		var no int
		fmt.Sscan(c.no, &no)
		if no <= 0 {
			continue
		}
		m, err := scanMember(q.QueryRow(ctx, `SELECT `+memberCols+` FROM store_members
			WHERE branch_id=$1 AND brand_id=$2 AND member_no=$3 AND `+liveMember, branchID, c.brand, no))
		if err == nil {
			return m, nil
		}
		if err != ErrNotFound {
			return nil, err
		}
	}
	return nil, ErrNotFound
}

// memberMark is a member's mark.
func memberMark(ctx context.Context, tx pgx.Tx, b *Branch, m *Member) (string, error) {
	br, err := loadBrand(ctx, tx, b.ID, m.BrandID)
	if err != nil {
		return "", err
	}
	code, err := markCode(ctx, tx, b, br)
	if err != nil {
		return "", err
	}
	return markOf(code, m.No), nil
}

// marksOf reads the marks of members (no store code made here: a member's
// store has one already, made when the member joined).
func marksOf(ctx context.Context, q Querier, memberIDs []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(memberIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT m.id, CASE WHEN br.is_main THEN b.store_code ELSE br.code END, m.member_no
		FROM store_members m JOIN brands br ON br.id = m.brand_id JOIN branches b ON b.id = m.branch_id
		WHERE m.id = ANY($1)`, memberIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var code string
		var no int
		if err := rows.Scan(&id, &code, &no); err != nil {
			return nil, err
		}
		out[id] = markOf(code, no)
	}
	return out, rows.Err()
}

// warehouseDay is the calendar day at t on the warehouse's clock (JY7).
func warehouseDay(tz string, t time.Time) time.Time {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// parcelStarterExtras are the extras a new parcel store starts with
// (docs/PARCEL_DESIGN.md §5.1): off, at 0, for the owner to price.
var parcelStarterExtras = []struct{ name, nameEn, per string }{
	{"加固", "Extra padding", "order"},
	{"打木架", "Wooden crate", "box"},
	{"开箱拍照", "Open and photograph", "parcel"},
	{"去鞋盒", "Remove shoe boxes", "parcel"},
}

// seedParcelStore gives a new parcel store its starter extras.
func seedParcelStore(ctx context.Context, tx pgx.Tx, branchID int64) error {
	for i, e := range parcelStarterExtras {
		if _, err := tx.Exec(ctx, `INSERT INTO parcel_extras (branch_id, name, name_en, price, per, active, sort)
			VALUES ($1, $2, $3, 0, $4, false, $5)`, branchID, e.name, e.nameEn, e.per, i); err != nil {
			return err
		}
	}
	return nil
}
