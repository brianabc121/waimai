package app

import (
	"bytes"
	"context"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"

	"github.com/brianabc121/waimai/internal/stock"
)

// The opening stock from a sheet (docs/INVENTORY_DESIGN.md §5.6): one row a
// stock item (made when new), what there is of it and what it cost. Read
// first (nothing changes), then taken as one opening document (期初单 QC-)
// whose lines come in like goods bought; the whole document can be undone
// for 7 days, the quantities taken back out at the average cost of the
// moment (new moves, KC1).

const (
	openingRowsMax  = 500
	openingUndoDays = 7
)

// StockOpeningRow is one row of the sheet: what it says, and what it
// becomes (new: a stock item made; exists: one the merchant has) or why
// not (error, Code a key of openingErrors).
type StockOpeningRow struct {
	Row  int    `json:"row"`
	Name string `json:"name"`
	// ItemCode is the stock item's own code (编号): a row is put to the
	// stock item of its code before one of its name
	ItemCode string      `json:"item_code,omitempty"`
	Class    string      `json:"class,omitempty"`
	Category string      `json:"category,omitempty"`
	Unit     string      `json:"unit,omitempty"`
	Units    []StockUnit `json:"units,omitempty"`
	Barcodes []string    `json:"barcodes,omitempty"`
	Place    string      `json:"place,omitempty"`
	// so many of a unit (UnitName, "" the base unit) at Price a unit (in
	// thousandths of a cent): Qty base units worth Amount
	UnitQty  int64  `json:"unit_qty"`
	UnitName string `json:"unit_name,omitempty"`
	Qty      int64  `json:"qty"`
	Amount   *int64 `json:"amount,omitempty"`
	AlertQty *int64 `json:"alert_qty,omitempty"`
	ParQty   *int64 `json:"par_qty,omitempty"`
	// the book now, of a stock item there is already
	Have *int64 `json:"have,omitempty"`

	Result string `json:"result"`
	Code   string `json:"code,omitempty"`
	Error  string `json:"error,omitempty"`

	stockID int64
	unitID  *int64
	price   int64
}

// StockOpening is a sheet read (Done false) or taken (Done true, Doc the
// opening document, nil when no row had a quantity).
type StockOpening struct {
	Rows   []StockOpeningRow `json:"rows"`
	Counts map[string]int    `json:"counts"`
	Total  *int64            `json:"total,omitempty"`
	Done   bool              `json:"done"`
	Doc    *StockDoc         `json:"doc,omitempty"`
}

var openingErrors = map[string]string{
	"name":          "a name of up to 60 characters",
	"same":          "the same stock item as a row above",
	"class":         "kind: 原料, 包材, 半成品, 成品 or 物料",
	"unit":          "a new stock item needs its base unit (g, ml, pc ...)",
	"unit_differs":  "the stock item has another base unit",
	"units":         "packing units: like 盒=1000; 箱=12000 (in base units)",
	"qty":           "the quantity is a number from 0",
	"qty_unit":      "the quantity's unit is the base unit or one of the packing units",
	"price":         "the price is a number from 0",
	"alert":         "the alert level is a number from 0, in base units",
	"par":           "the usual level is a number from 0, in base units",
	"barcode":       "a barcode is 4 to 32 letters and digits",
	"barcode_taken": "another stock item has this barcode",
	"category":      "a category is up to 40 characters",
	"place":         "a place is up to 30 characters",
	"for_item":      "an item sold by the piece: set its quantity on the item",
	"item_code":     "a code is up to 20 letters or digits, without spaces",
	"code_taken":    "the code is another stock item's than the one of this name",
	"code_differs":  "the stock item has another code",
}

func (r *StockOpeningRow) fail(code string) {
	if r.Result == "error" {
		return
	}
	r.Result, r.Code, r.Error = "error", code, openingErrors[code]
}

var stockOpeningCols = map[string][]string{
	"code":     {"编号", "库存品编号", "代码", "code", "item code", "sku"},
	"name":     {"名称", "库存品", "名字", "品名", "name", "item", "stock item"},
	"class":    {"种类", "类", "类别", "class", "kind", "type"},
	"category": {"分类", "category"},
	"unit":     {"基本单位", "unit", "base unit"},
	"units":    {"包装单位", "包装", "packing units", "units", "packs"},
	"barcodes": {"条码", "barcode", "barcodes"},
	"place":    {"存放位置", "位置", "place", "location"},
	"qty":      {"期初数量", "数量", "库存", "qty", "quantity", "opening qty"},
	"qty_unit": {"数量单位", "qty unit"},
	"price":    {"单价", "进价", "price", "unit price"},
	"alert":    {"预警量", "提醒线", "低于多少提醒", "alert", "alert below"},
	"par":      {"标准量", "平时备多少", "par", "usual"},
}

var stockClassWords = map[string]string{
	"原料": "raw", "raw": "raw", "ingredient": "raw",
	"包材": "pack", "pack": "pack", "packaging": "pack",
	"半成品": "semi", "semi": "semi", "prepared": "semi",
	"成品": "product", "商品": "product", "product": "product",
	"物料": "supply", "耗材": "supply", "supply": "supply", "supplies": "supply",
}

// decimalOf reads "1,250.5" as so many scale-ths (rounded half away from
// zero); false for anything else or below zero.
func decimalOf(s string, scale int64) (int64, bool) {
	s = strings.NewReplacer(",", "", "，", "", " ", "", "₱", "", "$", "", "¥", "").Replace(strings.TrimSpace(s))
	if s == "" {
		return 0, false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() < 0 {
		return 0, false
	}
	r.Mul(r, new(big.Rat).SetInt64(scale))
	n, d := r.Num(), r.Denom()
	q, m := new(big.Int).QuoRem(n, d, new(big.Int))
	if m.Lsh(m, 1).Cmp(d) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() || q.Int64() > 1_000_000_000_000 {
		return 0, false
	}
	return q.Int64(), true
}

// packingUnits reads "盒=1000; 箱=12000" (each in base units).
func packingUnits(s string) ([]StockUnit, bool) {
	var out []StockUnit
	for _, part := range splitAny(s, ";；,，\n") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, num, ok := strings.Cut(strings.ReplaceAll(part, "＝", "="), "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" || utf8.RuneCountInString(name) > 12 {
			return nil, false
		}
		// "1000ml": the base unit written after the number is left off
		num = strings.TrimRightFunc(strings.TrimSpace(num), func(r rune) bool { return !(r >= '0' && r <= '9') && r != '.' })
		f, ok := decimalOf(num, stock.Milli)
		if !ok || f <= 0 || f > stockQtyMax {
			return nil, false
		}
		for _, u := range out {
			if u.Name == name {
				return nil, false
			}
		}
		out = append(out, StockUnit{Name: name, Factor: f, BuyDefault: len(out) == 0})
	}
	return out, len(out) <= 6
}

// StockOpeningTemplate is the sheet to fill in, with two example rows.
func StockOpeningTemplate() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	head := []any{"编号 Code", "名称 Name", "种类 Kind", "分类 Category", "基本单位 Base unit", "包装单位 Packing units", "条码 Barcodes",
		"存放位置 Place", "期初数量 Opening qty", "数量单位 Qty unit", "单价 Price", "预警量 Alert below", "标准量 Usual"}
	rows := [][]any{
		{"R001", "鲜奶", "原料", "乳制品", "ml", "盒=1000; 箱=12000", "", "冷藏柜", 24, "盒", 95, 5000, 20000},
		{"", "瓶装水", "成品", "饮料", "pc", "箱=24", "4800016644290", "仓库", 48, "pc", 12, 24, ""},
	}
	if err := f.SetSheetRow(sheet, "A1", &head); err != nil {
		return nil, err
	}
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := f.SetSheetRow(sheet, cell, &r); err != nil {
			return nil, err
		}
	}
	_ = f.SetColWidth(sheet, "A", "M", 16)
	_ = f.SetColWidth(sheet, "F", "F", 22)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ImportStockOpening reads the sheet, and with apply takes it: the new
// stock items made, the store's settings of each written, one opening
// document posted. Nothing is taken while a row is wrong. The same key gives
// back what was taken.
func (a *App) ImportStockOpening(ctx context.Context, u *User, branchID int64, content []byte, apply bool, idemKey string,
	actor Actor) (*StockOpening, error) {
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if !set.Enabled {
		return nil, Err(http.StatusConflict, "INVENTORY_OFF", "inventory is off")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var key *string
	if apply && idemKey != "" {
		k := fmt.Sprintf("%d:opening:%s", branchID, idemKey)
		key = &k
		var done int64
		if err := a.DB.QueryRow(ctx, `SELECT id FROM stock_docs WHERE idem=$1`, k).Scan(&done); err == nil {
			d, err := a.StockDocOne(ctx, u, branchID, done)
			return &StockOpening{Rows: []StockOpeningRow{}, Counts: map[string]int{}, Done: true, Doc: d}, err
		} else if !isNoRows(err) {
			return nil, err
		}
	}
	cells, lines, col, err := a.readSheet(ctx, content, stockOpeningCols, "name")
	if err != nil {
		return nil, err
	}
	if len(cells) > openingRowsMax {
		return nil, ErrValidation(fmt.Sprintf("at most %d rows at a time", openingRowsMax))
	}
	out := &StockOpening{Rows: make([]StockOpeningRow, len(cells))}
	for i, c := range cells {
		out.Rows[i] = readOpeningRow(c, col, lines[i])
	}
	costs := canCost(u, branchID)
	run := func(q Querier) error { return checkOpeningRows(ctx, q, branchID, mid, out.Rows) }
	if !apply {
		if err := run(a.DB); err != nil {
			return nil, err
		}
		out.finish(costs)
		return out, nil
	}
	var docID int64
	var already bool
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		already = false
		if key != nil {
			// the same key sent twice at once: the second waits for the first
			// and finds its goods-in (review 5b80f72 B06-18)
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "stock_doc:"+*key); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT id FROM stock_docs WHERE idem=$1`, *key).Scan(&docID); err == nil {
				already = true
				return nil
			} else if !isNoRows(err) {
				return err
			}
		}
		// a try run again (deadlock, serialization) starts from the sheet:
		// the ids an undone try gave the rows are not theirs (review 5b80f72 B06-10)
		for i, c := range cells {
			out.Rows[i] = readOpeningRow(c, col, lines[i])
		}
		if err := run(tx); err != nil {
			return err
		}
		for _, r := range out.Rows {
			if r.Result == "error" {
				return Err(http.StatusUnprocessableEntity, "OPENING_ROWS", "some rows are wrong: nothing was taken")
			}
		}
		var dl []docLine
		for i := range out.Rows {
			r := &out.Rows[i]
			if err := takeOpeningRow(ctx, tx, branchID, mid, r, actor); err != nil {
				return err
			}
			if r.Qty > 0 {
				// a row of no price (or worth nothing) comes in as given: the
				// last price paid stays what it was (KC16)
				dl = append(dl, docLine{item: r.stockID, unitID: r.unitID, unitName: r.UnitName, unitQty: r.UnitQty, qty: r.Qty,
					amt: *r.Amount, gift: *r.Amount == 0})
			}
		}
		if len(dl) > 0 {
			if docID, _, err = postDoc(ctx, tx, branchID, docHead{kind: "opening", key: key}, dl, actor); err != nil {
				return err
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		if e, ok := err.(*Error); ok && e.Code == "OPENING_ROWS" {
			out.finish(costs)
			return out, nil
		}
		return nil, err
	}
	if already {
		d, err := a.StockDocOne(ctx, u, branchID, docID)
		return &StockOpening{Rows: []StockOpeningRow{}, Counts: map[string]int{}, Done: true, Doc: d}, err
	}
	out.Done = true
	if docID != 0 {
		if out.Doc, err = a.StockDocOne(ctx, u, branchID, docID); err != nil {
			return nil, err
		}
	}
	out.finish(costs)
	return out, nil
}

func (o *StockOpening) finish(costs bool) {
	o.Counts = map[string]int{}
	var total int64
	for i := range o.Rows {
		r := &o.Rows[i]
		o.Counts[r.Result]++
		// a wrong row is not taken: it counts for nothing
		if r.Amount != nil && r.Result != "error" {
			total += *r.Amount
		}
		if !costs {
			r.Amount = nil
		}
	}
	if costs {
		o.Total = &total
	}
}

// readOpeningRow is what a row says, its own mistakes found.
func readOpeningRow(c []string, col map[string]int, line int) StockOpeningRow {
	r := StockOpeningRow{Row: line, Result: "new"}
	r.Name = cellOf(c, col, "name")
	if r.Name == "" || utf8.RuneCountInString(r.Name) > stockNameMax {
		r.fail("name")
	}
	r.ItemCode = cellOf(c, col, "code")
	if utf8.RuneCountInString(r.ItemCode) > stockCodeMax || strings.ContainsFunc(r.ItemCode, unicode.IsSpace) {
		r.fail("item_code")
	}
	if w := cellOf(c, col, "class"); w != "" {
		if r.Class = stockClassWords[strings.ToLower(w)]; r.Class == "" {
			r.fail("class")
		}
	}
	r.Category = cellOf(c, col, "category")
	if utf8.RuneCountInString(r.Category) > 40 {
		r.fail("category")
	}
	r.Unit = cellOf(c, col, "unit")
	if utf8.RuneCountInString(r.Unit) > 12 {
		r.fail("unit")
	}
	if s := cellOf(c, col, "units"); s != "" {
		units, ok := packingUnits(s)
		if !ok {
			r.fail("units")
		}
		r.Units = units
	}
	for _, code := range splitAny(cellOf(c, col, "barcodes"), ",，;； \n") {
		if code = strings.TrimSpace(code); code == "" {
			continue
		}
		if !barcodeRe.MatchString(code) {
			r.fail("barcode")
		}
		if !slices.Contains(r.Barcodes, code) {
			r.Barcodes = append(r.Barcodes, code)
		}
	}
	r.Place = cellOf(c, col, "place")
	if utf8.RuneCountInString(r.Place) > 30 {
		r.fail("place")
	}
	if s := cellOf(c, col, "qty"); s != "" {
		q, ok := decimalOf(s, stock.Milli)
		if !ok || q > stockQtyMax {
			r.fail("qty")
		}
		r.UnitQty = q
	}
	r.UnitName = cellOf(c, col, "qty_unit")
	if s := cellOf(c, col, "price"); s != "" {
		// a price in thousandths of a cent: ₱0.095 a ml is 9500
		p, ok := decimalOf(s, 100*stock.Milli)
		if !ok {
			r.fail("price")
		}
		r.price = p
	}
	for key, dst := range map[string]**int64{"alert": &r.AlertQty, "par": &r.ParQty} {
		if s := cellOf(c, col, key); s != "" {
			v, ok := decimalOf(s, stock.Milli)
			if !ok || v > stockQtyMax {
				r.fail(key)
			}
			*dst = &v
		}
	}
	return r
}

// checkOpeningRows finds each row's stock item, and what is wrong against
// the merchant's: a row twice, a base unit not the item's, a unit of the
// quantity it has not, a barcode of another item. Quantities and amounts
// are worked out.
func checkOpeningRows(ctx context.Context, q Querier, branchID, merchantID int64, rows []StockOpeningRow) error {
	type known struct {
		id      int64
		name    string
		code    string
		unit    string
		forItem bool
		units   []StockUnit
	}
	// by name: of two in use of one name, the one that stands for no good
	// first (a good's own cannot be opened here), then the older, always the
	// same one (as checkRecipeSheet reads them; review 5b80f72 B06-11). By
	// code: that very stock item, whatever else has its name.
	items := map[string]known{}
	byID := map[int64]*known{}
	byCode := map[string]int64{}   // a code (lower case) to its stock item
	takenCode := map[string]bool{} // the codes of archived stock items
	if err := rowsEach(ctx, q, `SELECT id, name, code, unit, for_item IS NOT NULL OR for_hq_item IS NOT NULL, archived FROM stock_items
		WHERE merchant_id=$1 AND (NOT archived OR code <> '') ORDER BY for_item IS NULL AND for_hq_item IS NULL DESC, id`,
		[]any{merchantID}, func(r pgx.Rows) error {
			var k known
			var archived bool
			if err := r.Scan(&k.id, &k.name, &k.code, &k.unit, &k.forItem, &archived); err != nil {
				return err
			}
			if archived {
				takenCode[strings.ToLower(k.code)] = true
				return nil
			}
			byID[k.id] = &k
			if _, has := items[k.name]; !has {
				items[k.name] = k
			}
			if k.code != "" {
				byCode[strings.ToLower(k.code)] = k.id
			}
			return nil
		}); err != nil {
		return err
	}
	if err := rowsEach(ctx, q, `SELECT u.stock_item_id, u.id, u.name, u.factor FROM stock_units u JOIN stock_items s ON s.id = u.stock_item_id
		WHERE s.merchant_id=$1 AND NOT s.archived ORDER BY u.sort, u.id`, []any{merchantID}, func(r pgx.Rows) error {
		var sid int64
		var u StockUnit
		if err := r.Scan(&sid, &u.ID, &u.Name, &u.Factor); err != nil {
			return err
		}
		if k := byID[sid]; k != nil {
			k.units = append(k.units, u)
			if n, has := items[k.name]; has && n.id == sid {
				items[k.name] = *k
			}
		}
		return nil
	}); err != nil {
		return err
	}
	codes := map[string]int64{}
	if err := rowsEach(ctx, q, `SELECT code, stock_item_id FROM stock_barcodes WHERE merchant_id=$1`, []any{merchantID},
		func(r pgx.Rows) error {
			var c string
			var id int64
			err := r.Scan(&c, &id)
			codes[c] = id
			return err
		}); err != nil {
		return err
	}
	seen := map[string]bool{}
	mine := map[string]string{} // a code to the row's name that has it
	ownCodes := map[string]bool{}
	for i := range rows {
		r := &rows[i]
		// a stock item of its code first, then of its name; a code of no
		// stock item goes to the one of the name (or the new one)
		lc := strings.ToLower(r.ItemCode)
		var coded *known // the stock item of the row's code
		if id, ok := byCode[lc]; ok && lc != "" {
			if k, has := items[r.Name]; has && k.name != byID[id].name {
				r.fail("code_taken")
			} else {
				coded = byID[id]
				r.Name = coded.name
			}
		} else if lc != "" && takenCode[lc] {
			r.fail("code_taken")
		}
		if lc != "" && ownCodes[lc] {
			r.fail("same")
		}
		ownCodes[lc] = lc != ""
		if r.Name != "" && seen[r.Name] {
			r.fail("same")
		}
		seen[r.Name] = true
		k, exists := items[r.Name]
		if coded != nil {
			k, exists = *coded, true
		}
		if exists && lc != "" && k.code != "" && strings.ToLower(k.code) != lc {
			r.fail("code_differs")
		}
		units := r.Units
		if exists {
			if r.Result != "error" {
				r.Result = "exists"
			}
			r.stockID = k.id
			if k.forItem {
				r.fail("for_item")
			}
			if r.Unit != "" && r.Unit != k.unit {
				r.fail("unit_differs")
			}
			r.Unit = k.unit
			// its own units, and those the sheet adds; one it has must be the same
			units = slices.Clone(k.units)
			for _, u := range r.Units {
				j := slices.IndexFunc(units, func(x StockUnit) bool { return x.Name == u.Name })
				if j < 0 {
					units = append(units, u)
				} else if units[j].Factor != u.Factor {
					r.fail("units")
				}
			}
		} else {
			if r.Unit == "" {
				r.fail("unit")
			}
			if r.Class == "" {
				r.fail("class")
			}
		}
		for _, c := range r.Barcodes {
			if id, ok := codes[c]; ok && id != k.id {
				r.fail("barcode_taken")
			}
			if n, ok := mine[c]; ok && n != r.Name {
				r.fail("barcode_taken")
			}
			mine[c] = r.Name
		}
		// the quantity, in the unit written
		factor := int64(stock.Milli)
		if r.UnitName != "" && r.UnitName != r.Unit {
			i := slices.IndexFunc(units, func(x StockUnit) bool { return x.Name == r.UnitName })
			if i < 0 {
				r.fail("qty_unit")
			} else {
				factor = units[i].Factor
				if units[i].ID != 0 {
					id := units[i].ID
					r.unitID = &id
				}
			}
		} else {
			r.UnitName = r.Unit
		}
		r.Qty = stock.MulDiv(r.UnitQty, factor, stock.Milli)
		amt := stock.MulDiv(r.UnitQty, r.price, stock.Milli*stock.Milli)
		r.Amount = &amt
		if exists {
			var have int64
			if err := q.QueryRow(ctx, `SELECT COALESCE((SELECT qty FROM stock_levels WHERE stock_item_id=$1 AND branch_id=$2), 0)`,
				k.id, branchID).Scan(&have); err != nil {
				return err
			}
			r.Have = &have
		}
	}
	return nil
}

// takeOpeningRow makes the row's stock item when it is new (its units,
// barcodes, category), adds what the sheet adds to one there is, and
// writes the store's settings of it (place, alert, usual level).
func takeOpeningRow(ctx context.Context, tx pgx.Tx, branchID, merchantID int64, r *StockOpeningRow, actor Actor) error {
	var cat *int64
	if r.Category != "" {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM stock_categories WHERE merchant_id=$1 AND name=$2 AND NOT archived ORDER BY id LIMIT 1`,
			merchantID, r.Category).Scan(&id)
		if isNoRows(err) {
			err = tx.QueryRow(ctx, `INSERT INTO stock_categories (merchant_id, name, sort)
				VALUES ($1, $2, (SELECT COALESCE(max(sort), 0) + 1 FROM stock_categories WHERE merchant_id=$1)) RETURNING id`,
				merchantID, r.Category).Scan(&id)
		}
		if err != nil {
			return err
		}
		cat = &id
	}
	if r.stockID == 0 {
		if err := tx.QueryRow(ctx, `INSERT INTO stock_items (merchant_id, class, name, code, category_id, unit, stop_default, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, merchantID, r.Class, r.Name, r.ItemCode, cat, r.Unit, r.Class == "product",
			nullID(actor.ID)).Scan(&r.stockID); err != nil {
			return err
		}
	} else {
		if cat != nil {
			if _, err := tx.Exec(ctx, `UPDATE stock_items SET category_id=$2, updated_at=now() WHERE id=$1`, r.stockID, cat); err != nil {
				return err
			}
		}
		// the code written for a stock item that has none
		if r.ItemCode != "" {
			if _, err := tx.Exec(ctx, `UPDATE stock_items SET code=$2 WHERE id=$1 AND code=''`, r.stockID, r.ItemCode); err != nil {
				return err
			}
		}
	}
	// the packing units it has not yet; the quantity's unit by its id
	for i, u := range r.Units {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM stock_units WHERE stock_item_id=$1 AND name=$2`, r.stockID, u.Name).Scan(&id)
		if isNoRows(err) {
			err = tx.QueryRow(ctx, `INSERT INTO stock_units (stock_item_id, name, factor, buy_default, sort)
				VALUES ($1, $2, $3, NOT EXISTS (SELECT 1 FROM stock_units WHERE stock_item_id=$1),
					(SELECT COALESCE(max(sort), 0) + 1 FROM stock_units WHERE stock_item_id=$1)) RETURNING id`,
				r.stockID, u.Name, u.Factor).Scan(&id)
		}
		if err != nil {
			return err
		}
		r.Units[i].ID = id
		if u.Name == r.UnitName && r.unitID == nil {
			r.unitID = &id
		}
	}
	for _, c := range r.Barcodes {
		if _, err := tx.Exec(ctx, `INSERT INTO stock_barcodes (merchant_id, code, stock_item_id) VALUES ($1, $2, $3)
			ON CONFLICT (merchant_id, code) DO NOTHING`, merchantID, c, r.stockID); err != nil {
			return err
		}
	}
	var place []int64
	if r.Place != "" {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM stock_places WHERE branch_id=$1 AND name=$2 AND NOT archived ORDER BY id LIMIT 1`,
			branchID, r.Place).Scan(&id)
		if isNoRows(err) {
			err = tx.QueryRow(ctx, `INSERT INTO stock_places (branch_id, name, sort)
				VALUES ($1, $2, (SELECT COALESCE(max(sort), 0) + 1 FROM stock_places WHERE branch_id=$1)) RETURNING id`,
				branchID, r.Place).Scan(&id)
		}
		if err != nil {
			return err
		}
		place = []int64{id}
	}
	_, err := tx.Exec(ctx, `INSERT INTO stock_levels (branch_id, stock_item_id, alert_qty, par_qty, places) VALUES ($1,$2,$3,$4,COALESCE($5::bigint[], '{}'))
		ON CONFLICT (branch_id, stock_item_id) DO UPDATE SET alert_qty=COALESCE($3, stock_levels.alert_qty),
			par_qty=COALESCE($4, stock_levels.par_qty),
			places=CASE WHEN $5::bigint[] IS NULL OR stock_levels.places @> $5::bigint[] THEN stock_levels.places ELSE stock_levels.places || $5::bigint[] END,
			updated_at=now()`, branchID, r.stockID, r.AlertQty, r.ParQty, place)
	return err
}

// UndoStockOpening undoes an opening document as a whole, within 7 days:
// each line's quantity taken back out at the average cost of the moment
// (KC4), the document marked undone. The stock items made stay.
func (a *App) UndoStockOpening(ctx context.Context, u *User, branchID, docID int64, actor Actor) (*StockDoc, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var kind, status string
		var seq int
		var at time.Time
		err := tx.QueryRow(ctx, `SELECT kind, status, seq, created_at FROM stock_docs WHERE id=$1 AND branch_id=$2 FOR UPDATE`,
			docID, branchID).Scan(&kind, &status, &seq, &at)
		if isNoRows(err) || (err == nil && kind != "opening") {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "posted" {
			return Err(http.StatusConflict, "DOC_UNDONE", "the document was undone already")
		}
		if time.Since(at) > openingUndoDays*24*time.Hour {
			return Err(http.StatusConflict, "UNDO_TOO_LATE", "an opening document can be undone for 7 days")
		}
		type line struct {
			id, item, qty int64
		}
		var lines []line
		if err := rowsEach(ctx, tx, `SELECT id, stock_item_id, qty FROM stock_doc_lines WHERE doc_id=$1 ORDER BY sort, id`, []any{docID},
			func(r pgx.Rows) error {
				var l line
				err := r.Scan(&l.id, &l.item, &l.qty)
				lines = append(lines, l)
				return err
			}); err != nil {
			return err
		}
		ids := make([]int64, len(lines))
		for i, l := range lines {
			ids[i] = l.item
		}
		levels, err := lockLevels(ctx, tx, branchID, ids)
		if err != nil {
			return err
		}
		user := moveUser(actor)
		note := "undo " + docNo(kind, seq)
		for _, l := range lines {
			lv := levels[l.item]
			var amt int64
			lv.Level, amt = stock.Out(lv.Level, l.qty)
			levels[l.item] = lv
			doc := docID
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "adjust", qty: -l.qty, amount: -amt,
				docID: &doc, userID: user, note: note, idem: fmt.Sprintf("undo:%d:%d", docID, l.id)}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='voided', voided_at=now(), voided_by=$2 WHERE id=$1`,
			docID, nullID(actor.ID)); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.StockDocOne(ctx, u, branchID, docID)
}
