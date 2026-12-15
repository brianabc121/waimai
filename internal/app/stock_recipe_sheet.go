package app

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"

	"github.com/brianabc121/waimai/internal/stock"
)

// Recipes from a sheet (配方 Excel, docs/INVENTORY_DESIGN.md §5.6 and §6,
// the fifth batch): a store's items and what one portion takes, a row a
// stock item. The sheet given out is the store's recipes as they are, and a
// row for every item with none yet, to fill in. Read first (nothing
// changes), then taken: every item in the sheet with a row of a stock item
// is set to take stock by recipe, its recipe (for every spec, or for one)
// replaced by the sheet's rows; what its template choices add stays. An item
// with no row of a stock item is left as it is; an item sold by the piece
// is not changed from the sheet. Nothing is taken while a row is wrong. A
// recipe moves no stock and no money.

const recipeSheetRowsMax = 2000

var recipeSheetCols = map[string][]string{
	"code":  {"商品编号", "编号", "code", "item code"},
	"item":  {"商品", "商品名", "商品名称", "item", "product"},
	"spec":  {"规格", "spec", "size"},
	"stock": {"用料", "库存品", "原料", "stock item", "ingredient"},
	"qty":   {"用量", "数量", "qty", "quantity", "amount"},
	"unit":  {"单位", "unit"},
	"yield": {"出成率%", "出成率", "yield%", "yield"},
	"only":  {"只在", "only"},
	// the stock item's own code (编号, docs/INVENTORY_FORM_DESIGN.md §14.4):
	// found by it before its name
	"stock_code": {"用料编号", "用料编号 stock code", "stock code"},
}

// RecipeSheetRow is one row of the sheet and what becomes of it: ok (a row
// of the item's recipe), skip (an item listed with nothing in it) or error
// (Code a key of recipeSheetErrors).
type RecipeSheetRow struct {
	Row   int    `json:"row"`
	Code  string `json:"code,omitempty"`
	Item  string `json:"item"`
	Spec  string `json:"spec,omitempty"`
	Stock string `json:"stock,omitempty"`
	// StockCode is the stock item's own code
	StockCode string `json:"stock_code,omitempty"`
	Qty       int64  `json:"qty"` // thousandths of the stock item's base unit
	Unit      string `json:"unit,omitempty"`
	// Base: the stock item's base unit, Qty's
	Base   string `json:"base,omitempty"`
	Only   string `json:"only,omitempty"`
	Result string `json:"result"`
	Error  string `json:"error,omitempty"`
	ErrMsg string `json:"error_text,omitempty"`

	itemID int64
	line   RecipeRow
}

// RecipeSheet is a sheet read (Done false) or taken (Done true): its rows,
// and the items whose recipes are (or were) replaced.
type RecipeSheet struct {
	Rows   []RecipeSheetRow `json:"rows"`
	Items  int              `json:"items"`
	Counts map[string]int   `json:"counts"`
	Done   bool             `json:"done"`
}

var recipeSheetErrors = map[string]string{
	"item":            "no item of the store has this code or name",
	"item_same":       "more than one item has this name: write its code",
	"count":           "this item is sold by the piece: change it on the item first",
	"kind":            "only goods, and the consumables of a service, take stock",
	"stock":           "no stock item of this name",
	"spec":            "the item offers no spec of this name",
	"qty":             "how much is a number above 0",
	"unit":            "the unit is the stock item's base unit or one of its packing units",
	"yield":           "the yield is 1 to 100 (%)",
	"only":            "only: 外卖, 堂食 or nothing",
	"same":            "the same stock item for the same spec as a row above",
	"stock_code":      "no stock item has this code",
	"stock_code_name": "the stock item of this code has another name",
	"many":            "at most 40 rows for one item",
	"hq":              "a head office good's recipe is set at the head office",
}

func (r *RecipeSheetRow) fail(code string) {
	if r.Result == "error" {
		return
	}
	r.Result, r.Error, r.ErrMsg = "error", code, recipeSheetErrors[code]
}

// recipeOnly reads 只在: 外卖 (takeout), 堂食 (dine in) or every way.
func recipeOnly(s string) (string, bool) {
	switch strings.ToLower(strings.Join(strings.Fields(s), "")) {
	case "", "全部", "都扣", "all", "any":
		return "", true
	case "外卖", "外卖自取", "外带", "takeout", "take-out", "takeaway":
		return "takeout", true
	case "堂食", "dinein", "dine-in", "dine_in":
		return "dine_in", true
	}
	return "", false
}

// RecipeSheetFile is the store's recipes as a sheet to fill in.
func (a *App) RecipeSheetFile(ctx context.Context, branchID int64) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	head := []any{"商品编号 Code", "商品 Item", "规格 Spec", "用料 Stock item", "用量 Qty", "单位 Unit", "出成率% Yield", "只在 Only",
		"用料编号 Stock code"}
	if err := f.SetSheetRow(sheet, "A1", &head); err != nil {
		return nil, err
	}
	n := 2
	put := func(row []any) error {
		cell, _ := excelize.CoordinatesToCellName(1, n)
		n++
		return f.SetSheetRow(sheet, cell, &row)
	}
	onlyWord := map[string]string{"": "", "takeout": "外卖", "dine_in": "堂食"}
	type item struct {
		id         int64
		code, name string
		rows       [][]any
	}
	var items []*item
	idx := map[int64]*item{}
	if err := rowsEach(ctx, a.DB, `SELECT i.id, i.code, i.name FROM menu_items i LEFT JOIN menu_item_stock m ON m.item_id = i.id
		WHERE i.branch_id=$1 AND NOT i.archived AND COALESCE(m.mode, '') <> 'count'
			-- a head office good's recipe is the head office's: the sheet sent
			-- back as it came is taken (review 5b80f72 B06-9)
			AND i.hq_item_id IS NULL
			AND (i.kind = 'goods' OR EXISTS (SELECT 1 FROM recipe_lines r WHERE r.item_id = i.id))
		ORDER BY i.sort, i.id`, []any{branchID}, func(r pgx.Rows) error {
		it := &item{}
		if err := r.Scan(&it.id, &it.code, &it.name); err != nil {
			return err
		}
		items = append(items, it)
		idx[it.id] = it
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT r.item_id, COALESCE(x.name, ''), s.name, r.qty, s.unit, r.yield_pct, r.channel, s.code
		FROM recipe_lines r JOIN menu_items i ON i.id = r.item_id JOIN stock_items s ON s.id = r.stock_item_id
		LEFT JOIN option_template_items x ON x.id = r.spec_id
		WHERE i.branch_id=$1 AND NOT i.archived AND i.hq_item_id IS NULL ORDER BY r.item_id, r.sort, r.id`, []any{branchID}, func(r pgx.Rows) error {
		var id, qty int64
		var spec, stockName, unit, only, stockCode string
		var yield *int
		if err := r.Scan(&id, &spec, &stockName, &qty, &unit, &yield, &only, &stockCode); err != nil {
			return err
		}
		it := idx[id]
		if it == nil {
			return nil
		}
		y := any("")
		if yield != nil {
			y = *yield
		}
		it.rows = append(it.rows, []any{it.code, it.name, spec, stockName, milliNumber(qty), unit, y, onlyWord[only], stockCode})
		return nil
	}); err != nil {
		return nil, err
	}
	for _, it := range items {
		if len(it.rows) == 0 {
			if err := put([]any{it.code, it.name}); err != nil {
				return nil, err
			}
		}
		for _, row := range it.rows {
			if err := put(row); err != nil {
				return nil, err
			}
		}
	}
	_ = f.SetColWidth(sheet, "A", "I", 14)
	_ = f.SetColWidth(sheet, "B", "B", 24)
	_ = f.SetColWidth(sheet, "D", "D", 22)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// milliNumber is thousandths as a number for a cell: 250000 is 250, 1500 is 1.5.
func milliNumber(v int64) any {
	if v%stock.Milli == 0 {
		return v / stock.Milli
	}
	return float64(v) / float64(stock.Milli)
}

// ImportRecipeSheet reads the sheet, and with apply takes it: every item
// in it with rows of stock items takes stock by recipe, its recipe rows
// those of the sheet. Nothing is taken while a row is wrong; taking the
// same sheet again changes nothing more.
func (a *App) ImportRecipeSheet(ctx context.Context, branchID int64, content []byte, apply bool, actor Actor) (*RecipeSheet, error) {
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
	cells, lines, col, err := a.readSheet(ctx, content, recipeSheetCols, "item", "stock")
	if err != nil {
		return nil, err
	}
	if len(cells) > recipeSheetRowsMax {
		return nil, ErrValidation(fmt.Sprintf("at most %d rows at a time", recipeSheetRowsMax))
	}
	out := &RecipeSheet{Rows: make([]RecipeSheetRow, len(cells))}
	for i, c := range cells {
		out.Rows[i] = RecipeSheetRow{Row: lines[i], Code: cellOf(c, col, "code"), Item: cellOf(c, col, "item"), Spec: cellOf(c, col, "spec"),
			Stock: cellOf(c, col, "stock"), StockCode: cellOf(c, col, "stock_code"), Unit: cellOf(c, col, "unit"), Result: "ok"}
	}
	check := func(q Querier) ([]int64, error) {
		return checkRecipeSheet(ctx, q, branchID, mid, out.Rows, cells, col)
	}
	finish := func(ids []int64) {
		out.Items = len(ids)
		out.Counts = map[string]int{}
		for _, r := range out.Rows {
			out.Counts[r.Result]++
		}
	}
	if !apply {
		ids, err := check(a.DB)
		if err != nil {
			return nil, err
		}
		finish(ids)
		return out, nil
	}
	var ids []int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if ids, err = check(tx); err != nil {
			return err
		}
		for _, r := range out.Rows {
			if r.Result == "error" {
				return Err(http.StatusUnprocessableEntity, "RECIPE_ROWS", "some rows are wrong: nothing was taken")
			}
		}
		for _, id := range ids {
			var rows []RecipeRow
			for _, r := range out.Rows {
				if r.Result == "ok" && r.itemID == id {
					rows = append(rows, r.line)
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO menu_item_stock (item_id, mode, updated_by) VALUES ($1, 'recipe', $2)
				ON CONFLICT (item_id) DO UPDATE SET mode='recipe', stock_item_id=NULL, updated_by=$2, updated_at=now()`,
				id, nullID(actor.ID)); err != nil {
				return err
			}
			if err := saveRecipe(ctx, tx, mid, id, rows); err != nil {
				return err
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		if e, ok := err.(*Error); ok && e.Code == "RECIPE_ROWS" {
			finish(ids)
			return out, nil
		}
		return nil, err
	}
	out.Done = true
	finish(ids)
	return out, nil
}

// checkRecipeSheet finds each row's item, spec and stock item, and the
// items whose recipes the sheet replaces (in the order met).
func checkRecipeSheet(ctx context.Context, q Querier, branchID, merchantID int64, rows []RecipeSheetRow, cells [][]string,
	col map[string]int) ([]int64, error) {
	type item struct {
		id         int64
		kind, mode string
		hq         bool
	}
	byCode := map[string]item{}
	byName := map[string][]item{}
	if err := rowsEach(ctx, q, `SELECT i.id, i.code, i.name, i.kind, COALESCE(m.mode, ''), i.hq_item_id IS NOT NULL FROM menu_items i
		LEFT JOIN menu_item_stock m ON m.item_id = i.id WHERE i.branch_id=$1 AND NOT i.archived`, []any{branchID}, func(r pgx.Rows) error {
		var code, name string
		var it item
		if err := r.Scan(&it.id, &code, &name, &it.kind, &it.mode, &it.hq); err != nil {
			return err
		}
		if code != "" {
			byCode[strings.ToLower(code)] = it
		}
		k := invoiceKey(name)
		byName[k] = append(byName[k], it)
		return nil
	}); err != nil {
		return nil, err
	}
	type stockItem struct {
		id    int64
		unit  string
		units map[string]int64
	}
	stocks := map[string]*stockItem{}
	stockCodes := map[string]*stockItem{}
	byID := map[int64]*stockItem{}
	if err := rowsEach(ctx, q, `SELECT id, name, unit, code FROM stock_items WHERE merchant_id=$1 AND NOT archived ORDER BY for_item IS NULL AND for_hq_item IS NULL DESC, id`,
		[]any{merchantID}, func(r pgx.Rows) error {
			s := &stockItem{units: map[string]int64{}}
			var name, code string
			if err := r.Scan(&s.id, &name, &s.unit, &code); err != nil {
				return err
			}
			if k := invoiceKey(name); stocks[k] == nil {
				stocks[k] = s
			}
			if code != "" {
				stockCodes[strings.ToLower(code)] = s
			}
			byID[s.id] = s
			return nil
		}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT u.stock_item_id, u.name, u.factor FROM stock_units u JOIN stock_items s ON s.id = u.stock_item_id
		WHERE s.merchant_id=$1`, []any{merchantID}, func(r pgx.Rows) error {
		var sid, f int64
		var name string
		if err := r.Scan(&sid, &name, &f); err != nil {
			return err
		}
		if s := byID[sid]; s != nil {
			s.units[strings.ToLower(name)] = f
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// the specs each item offers, by name
	specs := map[int64]map[string]int64{}
	if err := rowsEach(ctx, q, `SELECT l.item_id, x.id, x.name, x.name_en FROM menu_item_option_templates l
		JOIN option_templates t ON t.id = l.template_id AND t.purpose = 'spec' JOIN option_template_items x ON x.template_id = t.id
		JOIN menu_items i ON i.id = l.item_id WHERE i.branch_id=$1`, []any{branchID}, func(r pgx.Rows) error {
		var item, id int64
		var name, en string
		if err := r.Scan(&item, &id, &name, &en); err != nil {
			return err
		}
		if specs[item] == nil {
			specs[item] = map[string]int64{}
		}
		for _, n := range []string{name, en} {
			if k := invoiceKey(n); k != "" {
				if _, ok := specs[item][k]; !ok {
					specs[item][k] = id
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var ids []int64
	seen := map[int64]map[[2]int64]bool{}
	n := map[int64]int{}
	for i := range rows {
		r := &rows[i]
		c := cells[i]
		r.Result, r.Error, r.ErrMsg = "ok", "", ""
		// the item: by its code, else its name
		var it item
		var ok bool
		if r.Code != "" {
			it, ok = byCode[strings.ToLower(r.Code)]
		}
		if !ok {
			list := byName[invoiceKey(r.Item)]
			switch {
			case r.Item == "" || len(list) == 0:
				r.fail("item")
				continue
			case len(list) > 1:
				r.fail("item_same")
				continue
			}
			it = list[0]
		}
		r.itemID = it.id
		qtyCell := cellOf(c, col, "qty")
		if r.Stock == "" && r.StockCode == "" && qtyCell == "" {
			// listed with nothing: left as it is
			r.Result = "skip"
			continue
		}
		switch {
		case it.hq:
			// a head office good's recipe is the head office's (docs/CHAIN_DESIGN.md §7.7)
			r.fail("hq")
			continue
		case it.mode == "count":
			r.fail("count")
			continue
		case it.kind != ItemGoods && it.kind != ItemService:
			r.fail("kind")
			continue
		}
		s := stocks[invoiceKey(r.Stock)]
		if r.StockCode != "" {
			// the code first; a name written as well is the same one's
			byCode := stockCodes[strings.ToLower(r.StockCode)]
			if byCode == nil {
				r.fail("stock_code")
				continue
			}
			if r.Stock != "" && s != byCode {
				r.fail("stock_code_name")
				continue
			}
			s = byCode
		}
		if s == nil {
			r.fail("stock")
			continue
		}
		var factor int64 = stock.Milli
		if u := strings.ToLower(r.Unit); u != "" && u != strings.ToLower(s.unit) {
			f, ok := s.units[u]
			if !ok {
				r.fail("unit")
				continue
			}
			factor = f
		}
		v, ok := decimalOf(qtyCell, stock.Milli)
		if !ok || v <= 0 {
			r.fail("qty")
			continue
		}
		r.Qty = stock.MulDiv(v, factor, stock.Milli)
		if r.Qty <= 0 || r.Qty > 1_000_000_000 {
			r.fail("qty")
			continue
		}
		r.Base = s.unit
		r.line = RecipeRow{StockItemID: s.id, Qty: r.Qty}
		if y := cellOf(c, col, "yield"); y != "" {
			p, ok := decimalOf(strings.TrimSuffix(y, "%"), 1)
			if !ok || p < 1 || p > 100 {
				r.fail("yield")
				continue
			}
			pct := int(p)
			r.line.YieldPct = &pct
		}
		only, ok := recipeOnly(cellOf(c, col, "only"))
		if !ok {
			r.fail("only")
			continue
		}
		r.line.Only, r.Only = only, only
		var spec int64
		if r.Spec != "" {
			id, ok := specs[it.id][invoiceKey(r.Spec)]
			if !ok {
				r.fail("spec")
				continue
			}
			spec = id
			r.line.SpecID = &id
		}
		if seen[it.id] == nil {
			seen[it.id] = map[[2]int64]bool{}
			ids = append(ids, it.id)
		}
		k := [2]int64{s.id, spec}
		if seen[it.id][k] {
			r.fail("same")
			continue
		}
		seen[it.id][k] = true
		if n[it.id]++; n[it.id] > recipeLinesMax {
			r.fail("many")
			continue
		}
	}
	return ids, nil
}
