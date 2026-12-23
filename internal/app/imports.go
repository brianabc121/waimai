package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/safeurl"
)

const (
	importMaxBytes = 2 << 20
	importMaxRows  = 2000
)

// ImportRow is one spreadsheet line after parsing. Errors is empty for a row
// that can be written. For an existing dish a blank cell keeps what the dish
// has; the *Set flags say a cell had a value ("无" clears a picture, the
// details or the options).
type ImportRow struct {
	Line        int                `json:"line"` // row number in the sheet, as Excel shows it
	Category    string             `json:"category"`
	Name        string             `json:"name"`
	NameEn      string             `json:"name_en"`
	Description string             `json:"description"`
	Price       int64              `json:"price"`
	Station     string             `json:"station"`
	NeedsPrep   *bool              `json:"needs_prep"`
	Stock       *int64             `json:"stock"`
	StockSet    bool               `json:"stock_set"` // the stock cell had a value ("不限" clears the limit)
	Delivery    *bool              `json:"delivery"`
	Pickup      *bool              `json:"pickup"`
	DineIn      *bool              `json:"dine_in"`
	Published   *bool              `json:"published"`
	ImageURL    string             `json:"image_url"`
	ImageSet    bool               `json:"image_set"`
	Photos      []string           `json:"photos"`
	PhotosSet   bool               `json:"photos_set"`
	Details     string             `json:"details"`
	DetailsSet  bool               `json:"details_set"`
	Specs       []OptionGroupInput `json:"specs"`
	SpecsSet    bool               `json:"specs_set"`
	// Templates are the names in the 选项模板 cell, in order; TemplatesSet
	// says the cell had a value ("无" takes the item's templates off).
	Templates    []string `json:"templates"`
	TemplatesSet bool     `json:"templates_set"`
	// PlatformPrices are the 平台价:Grab cells by platform prefix (lower
	// case): a price, or nil for "无" (back to the price with the markup).
	PlatformPrices map[string]*int64 `json:"platform_prices,omitempty"`
	// The head office's sheet (hq_import.go, docs/CHAIN_DESIGN.md §7.1):
	// a blank cell keeps what the good has, on a new good the default.
	// Scope are the names in the 适用门店 cell (groups or stores), ScopeAll
	// for 全部门店; PriceRule and RangeBP the 门店改价 cell.
	Code        string   `json:"code,omitempty"`
	Scope       []string `json:"scope,omitempty"`
	ScopeAll    bool     `json:"scope_all,omitempty"`
	ScopeSet    bool     `json:"scope_set,omitempty"`
	PriceRule   string   `json:"price_rule,omitempty"`
	RangeBP     int64    `json:"range_bp,omitempty"`
	MustSell    *bool    `json:"must_sell,omitempty"`
	NoPlan      *bool    `json:"no_plan,omitempty"`
	Action      string   `json:"action"` // create or update; empty when the row has errors
	OldPrice    *int64   `json:"old_price,omitempty"`
	NewCategory bool     `json:"new_category,omitempty"` // the category does not exist yet and will be made
	Errors      []string `json:"errors"`
}

// MenuImport is an uploaded spreadsheet and its parse result.
type MenuImport struct {
	ID           int64       `json:"id"`
	Filename     string      `json:"filename"`
	Status       string      `json:"status"` // pending, parsed, failed, applied
	Error        string      `json:"error"`
	TotalRows    int         `json:"total_rows"`
	ValidRows    int         `json:"valid_rows"`
	ErrorRows    int         `json:"error_rows"`
	CreatedCount int         `json:"created_count"`
	UpdatedCount int         `json:"updated_count"`
	CreatedAt    time.Time   `json:"created_at"`
	AppliedAt    *time.Time  `json:"applied_at"`
	Rows         []ImportRow `json:"rows"`
}

// Column headers, Chinese or English. Only the first three are required.
// Headers are compared by normHeader, so "价格（PHP）*" is still 价格.
var importColumns = map[string][]string{
	"category":    {"分类", "category"},
	"name":        {"商品名", "菜名", "中文名", "商品名称", "name"},
	"price":       {"价格", "price"},
	"name_en":     {"英文名", "englishname", "name_en"},
	"description": {"描述", "简介", "description"},
	"specs":       {"规格", "specs", "options"},
	"image":       {"主图", "主图链接", "图片", "image", "imageurl"},
	"photos":      {"更多图片", "更多图片链接", "photos"},
	"details":     {"商品详情", "详情", "details"},
	"published":   {"上架", "published"},
	"dine_in":     {"堂食", "dinein"},
	"delivery":    {"外卖", "delivery"},
	"pickup":      {"自取", "pickup"},
	"needs_prep":  {"需要制作", "needsprep"},
	"station":     {"工作台", "station"},
	"stock":       {"限量库存", "库存", "stock"},
	"templates":   {"选项模板", "optiontemplates", "templates"},
}

// platformHeader reads 平台价:Grab (or "platform price: Grab"): the price of
// the dish on the platform with that prefix (docs/ORDER_TYPES_DESIGN.md §6).
func platformHeader(h string) (string, bool) {
	n := strings.ReplaceAll(normHeader(h), "：", ":")
	for _, p := range []string{"平台价:", "platformprice:"} {
		if strings.HasPrefix(n, p) && len(n) > len(p) {
			return strings.TrimPrefix(n, p), true
		}
	}
	return "", false
}

// normHeader drops spaces, "*" and anything in brackets, and lowercases.
func normHeader(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '(', '（', '[', '【':
			depth++
		case ')', '）', ']', '】':
			if depth > 0 {
				depth--
			}
		case ' ', '*', '＊', '\t', '\n', '\r', '　':
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return strings.ToLower(b.String())
}

// A cell holding one of these clears the picture, details or options of an
// existing dish (a blank cell keeps them).
func isClear(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "无", "-", "none", "清空":
		return true
	}
	return false
}

// CreateMenuImport stores an uploaded .xlsx and queues it for parsing.
func (a *App) CreateMenuImport(ctx context.Context, branchID int64, filename string, content []byte, actor Actor) (int64, error) {
	filename, err := checkXLSX(filename, content)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var uploader *int64
		if actor.ID != 0 {
			uploader = &actor.ID
		}
		if err := tx.QueryRow(ctx, `INSERT INTO menu_imports (branch_id, uploaded_by, filename, content)
			VALUES ($1,$2,$3,$4) RETURNING id`, branchID, uploader, filename, content).Scan(&id); err != nil {
			return err
		}
		return enqueue(ctx, tx, "menu_import", map[string]int64{"id": id})
	})
	return id, err
}

const importCols = `id, filename, status, error, total_rows, valid_rows, error_rows, created_count, updated_count,
	created_at, applied_at`

// GetMenuImport returns one import with its rows.
func (a *App) GetMenuImport(ctx context.Context, branchID, id int64) (*MenuImport, error) {
	return getMenuImport(ctx, a.DB, `branch_id=$2 AND hq_merchant_id IS NULL`, id, branchID)
}

// getMenuImport reads a spreadsheet import whose owner where says ($2: the
// store or, hq_import.go, the head office).
func getMenuImport(ctx context.Context, q Querier, where string, id, owner int64) (*MenuImport, error) {
	var m MenuImport
	var rows []byte
	err := q.QueryRow(ctx, `SELECT `+importCols+`, rows FROM menu_imports WHERE id=$1 AND kind='excel' AND `+where, id, owner).
		Scan(&m.ID, &m.Filename, &m.Status, &m.Error, &m.TotalRows, &m.ValidRows, &m.ErrorRows, &m.CreatedCount,
			&m.UpdatedCount, &m.CreatedAt, &m.AppliedAt, &rows)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rows, &m.Rows); err != nil {
		return nil, err
	}
	for i := range m.Rows {
		if m.Rows[i].Photos == nil {
			m.Rows[i].Photos = []string{}
		}
		if m.Rows[i].Specs == nil {
			m.Rows[i].Specs = []OptionGroupInput{}
		}
	}
	return &m, nil
}

// ListMenuImports returns the branch's recent imports without their rows.
func (a *App) ListMenuImports(ctx context.Context, branchID int64) ([]MenuImport, error) {
	return listMenuImports(ctx, a.DB, `branch_id=$1 AND hq_merchant_id IS NULL`, branchID)
}

func listMenuImports(ctx context.Context, q Querier, where string, owner int64) ([]MenuImport, error) {
	out := []MenuImport{}
	err := rowsEach(ctx, q, `SELECT `+importCols+` FROM menu_imports WHERE kind='excel' AND `+where+` ORDER BY id DESC LIMIT 10`,
		[]any{owner}, func(r pgx.Rows) error {
			m := MenuImport{Rows: []ImportRow{}}
			if err := r.Scan(&m.ID, &m.Filename, &m.Status, &m.Error, &m.TotalRows, &m.ValidRows, &m.ErrorRows,
				&m.CreatedCount, &m.UpdatedCount, &m.CreatedAt, &m.AppliedAt); err != nil {
				return err
			}
			out = append(out, m)
			return nil
		})
	return out, err
}

func parseYesNo(s string) (*bool, bool) {
	t, f := true, false
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return nil, true
	case "是", "y", "yes", "true", "1", "对", "√", "✓":
		return &t, true
	case "否", "n", "no", "false", "0", "不", "×", "✗":
		return &f, true
	}
	return nil, false
}

// parsePrice turns "169", "169.5" or "1,299.00" into minor units. Raw cell
// values of numeric cells can carry float noise (169.90000000000001), so the
// value is rounded to cents and must be within a hair of a whole cent.
func parsePrice(s string) (int64, bool) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 10_000_000 {
		return 0, false
	}
	cents := math.Round(v * 100)
	if math.Abs(v*100-cents) > 1e-6 {
		return 0, false
	}
	return int64(cents), true
}

// validImageRef accepts an https link or a picture already on this site. A
// plain http picture can be read and swapped by anyone on the way and mixes
// plain content into the https page (docs/SECURITY_DESIGN.md SEC-17); http
// is kept for an object store on this machine or network (tests, one host).
func validImageRef(s string) bool {
	if len(s) > 1000 || strings.ContainsAny(s, " \t\r\n\"'<>\\") {
		return false
	}
	if strings.HasPrefix(s, "/") {
		return !strings.HasPrefix(s, "//")
	}
	return len(s) > len("https://") && safeurl.HTTPS(s) == nil
}

// splitPhotos reads the "more pictures" cell: links one per line, or
// separated by commas, semicolons, "|" or spaces.
func splitPhotos(s string) []string {
	out := []string{}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == '，' || r == ';' || r == '；' || r == '|' || r == ' ' || r == '\t'
	}) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseMenuSheet reads the rows of the first sheet (read by the media
// worker, App.sheetRows). A file-level problem (missing header) is returned
// as an error; row problems go into each row's Errors. hq: the head office's
// sheet, which has its own columns and skips a store's (上架, 工作台, 限量库存,
// 平台价), so that a store's export can be imported at the head office.
func parseMenuSheet(sheet [][]string, hq bool) ([]ImportRow, error) {
	names := map[string]string{} // normalised header -> column key
	for key, list := range importColumns {
		if hq && storeOnlyColumns[key] {
			continue
		}
		for _, n := range list {
			names[normHeader(n)] = key
		}
	}
	if hq {
		for key, list := range hqImportColumns {
			for _, n := range list {
				names[normHeader(n)] = key
			}
		}
	}
	col := map[string]int{}
	platCol := map[string]int{} // platform prefix -> column
	out := []ImportRow{}
	seen := map[string]int{}
	line := 0
	header := false
	for _, cells := range sheet {
		line++
		blank := true
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
			if cells[i] != "" {
				blank = false
			}
		}
		if blank {
			continue
		}
		if !header {
			for i, c := range cells {
				if key, ok := names[normHeader(c)]; ok {
					if _, dup := col[key]; !dup {
						col[key] = i
					}
				} else if prefix, ok := platformHeader(c); ok && !hq {
					if _, dup := platCol[prefix]; !dup {
						platCol[prefix] = i
					}
				}
			}
			for _, need := range []string{"category", "name", "price"} {
				if _, ok := col[need]; !ok {
					return nil, fmt.Errorf("the first row must have the columns 分类, 商品名 and 价格")
				}
			}
			header = true
			continue
		}
		if len(out) >= importMaxRows {
			return nil, fmt.Errorf("the sheet has more than %d rows", importMaxRows)
		}
		get := func(key string) string {
			i, ok := col[key]
			if !ok || i >= len(cells) {
				return ""
			}
			return cells[i]
		}
		r := ImportRow{Line: line, Category: get("category"), Name: get("name"), NameEn: get("name_en"),
			Description: get("description"), Station: get("station"), Errors: []string{},
			Photos: []string{}, Specs: []OptionGroupInput{}, Templates: []string{}}
		bad := func(code string) { r.Errors = append(r.Errors, code) }
		if r.Category == "" {
			bad("category_required")
		}
		if r.Name == "" {
			bad("name_required")
		}
		if utf8.RuneCountInString(r.Category) > 40 || utf8.RuneCountInString(r.Name) > 80 ||
			utf8.RuneCountInString(r.NameEn) > 80 || utf8.RuneCountInString(r.Description) > 300 {
			bad("text_too_long")
		}
		if p := get("price"); p == "" {
			bad("price_required")
		} else if v, ok := parsePrice(p); !ok {
			bad("price_invalid")
		} else {
			r.Price = v
		}
		yesNo := false
		for _, c := range []struct {
			key string
			dst **bool
		}{{"needs_prep", &r.NeedsPrep}, {"delivery", &r.Delivery}, {"pickup", &r.Pickup},
			{"dine_in", &r.DineIn}, {"published", &r.Published}} {
			v, ok := parseYesNo(get(c.key))
			if !ok {
				yesNo = true
			}
			*c.dst = v
		}
		if yesNo {
			bad("yes_no_invalid")
		}
		if s := get("stock"); s != "" {
			r.StockSet = true
			if s != "不限" && !strings.EqualFold(s, "unlimited") {
				n, err := strconv.ParseFloat(s, 64)
				if err != nil || n < 0 || n > 100000 || n != math.Trunc(n) {
					bad("stock_invalid")
				} else {
					v := int64(n)
					r.Stock = &v
				}
			}
		}
		if s := get("image"); s != "" {
			r.ImageSet = true
			if !isClear(s) {
				if validImageRef(s) {
					r.ImageURL = s
				} else {
					bad("image_invalid")
				}
			}
		}
		if s := get("photos"); s != "" {
			r.PhotosSet = true
			if !isClear(s) {
				ps := splitPhotos(s)
				for _, p := range ps {
					if !validImageRef(p) {
						bad("image_invalid")
						break
					}
				}
				if len(ps) > maxItemPhotos {
					bad(fmt.Sprintf("photos_too_many:%d", maxItemPhotos))
				}
				r.Photos = ps
			}
		}
		if s := get("details"); s != "" {
			r.DetailsSet = true
			if !isClear(s) {
				r.Details = s
				if utf8.RuneCountInString(s) > maxItemDetails {
					bad(fmt.Sprintf("details_too_long:%d", maxItemDetails))
				}
			}
		}
		if s := get("specs"); s != "" {
			r.SpecsSet = true
			if !isClear(s) {
				groups, code := parseSpecs(s)
				if code != "" {
					bad(code)
				} else {
					r.Specs = groups
				}
			}
		}
		if s := get("templates"); s != "" {
			r.TemplatesSet = true
			if !isClear(s) {
				for _, n := range splitAny(s, ",，、;；\n/") {
					if n = strings.TrimSpace(n); n != "" && !slices.Contains(r.Templates, n) {
						r.Templates = append(r.Templates, n)
					}
				}
				if len(r.Templates) > maxItemOptionTemplates {
					bad(fmt.Sprintf("templates_too_many:%d", maxItemOptionTemplates))
				}
			}
		}
		for prefix, i := range platCol {
			if i >= len(cells) || cells[i] == "" {
				continue
			}
			if r.PlatformPrices == nil {
				r.PlatformPrices = map[string]*int64{}
			}
			if isClear(cells[i]) {
				r.PlatformPrices[prefix] = nil
			} else if v, ok := parsePrice(cells[i]); ok {
				r.PlatformPrices[prefix] = &v
			} else {
				bad("platform_price_invalid")
			}
		}
		if hq {
			hqCells(&r, get)
		}
		keys := []string{}
		if r.Category != "" && r.Name != "" {
			keys = append(keys, r.Category+"\x00"+r.Name)
		}
		if r.Code != "" {
			keys = append(keys, "\x01"+r.Code)
		}
		for _, key := range keys {
			if first, dup := seen[key]; dup {
				r.Errors = append(r.Errors, fmt.Sprintf("duplicate_of_line:%d", first))
				break
			}
		}
		for _, key := range keys {
			if _, dup := seen[key]; !dup {
				seen[key] = line
			}
		}
		out = append(out, r)
	}
	if !header {
		return nil, fmt.Errorf("the sheet is empty")
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the sheet has a header but no rows")
	}
	return out, nil
}

// importContext is the branch's current menu, used to decide create/update
// and to resolve station names.
type importContext struct {
	cats     map[string]int64  // category name -> id
	items    map[string]int64  // category id + name -> item id
	prices   map[int64]int64   // item id -> price
	stations map[string]*int64 // active station name -> id
	notes    map[string]int64  // option template name -> id
	// platforms are the delivery platforms by prefix (lower case)
	platforms map[string]int64
	// hq: the store's goods that come from the head office, which an import
	// does not change; localOff: the store may not add goods of its own
	// (docs/CHAIN_DESIGN.md §7.3, Q6)
	hq       map[int64]bool
	localOff bool
	// timed: the services whose time is charged by a table kind's plan; their
	// own price stays 0 as SaveItem has it (review 5b80f72 B11-9)
	timed map[int64]bool
	// recipe: the goods taken from stock by their recipe, which the quick
	// 限量 leaves alone (review 5b80f72 B06-8)
	recipe map[int64]bool
}

func loadImportContext(ctx context.Context, q Querier, branchID int64) (*importContext, error) {
	ic := &importContext{cats: map[string]int64{}, items: map[string]int64{}, prices: map[int64]int64{}, stations: map[string]*int64{},
		notes: map[string]int64{}, platforms: map[string]int64{}, hq: map[int64]bool{}, timed: map[int64]bool{}, recipe: map[int64]bool{}}
	if err := rowsEach(ctx, q, `SELECT ms.item_id FROM menu_item_stock ms JOIN menu_items i ON i.id = ms.item_id
		WHERE i.branch_id=$1 AND ms.mode='recipe'`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		err := r.Scan(&id)
		ic.recipe[id] = true
		return err
	}); err != nil {
		return nil, err
	}
	if err := q.QueryRow(ctx, `SELECT NOT m.local_items FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`,
		branchID).Scan(&ic.localOff); err != nil && !isNoRows(err) {
		return nil, err
	}
	prows, err := q.Query(ctx, `SELECT id, lower(prefix) FROM delivery_platforms`)
	if err != nil {
		return nil, err
	}
	for prows.Next() {
		var id int64
		var prefix string
		if err := prows.Scan(&id, &prefix); err != nil {
			prows.Close()
			return nil, err
		}
		ic.platforms[prefix] = id
	}
	prows.Close()
	// a read broken off half way is an error, not the end of the list
	// (review 5b80f72 B11-22)
	if err := prows.Err(); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT id, name FROM menu_categories WHERE branch_id=$1 AND NOT archived ORDER BY id DESC`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		ic.cats[name] = id // oldest wins when names repeat
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT id, category_id, name, price, hq_item_id IS NOT NULL, book_shape = 'timed' FROM menu_items WHERE branch_id=$1 AND NOT archived ORDER BY id DESC`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, cat, price int64
		var name string
		var hq, timed bool
		if err := rows.Scan(&id, &cat, &name, &price, &hq, &timed); err != nil {
			rows.Close()
			return nil, err
		}
		ic.items[fmt.Sprintf("%d\x00%s", cat, name)] = id
		ic.prices[id] = price
		ic.hq[id] = hq
		ic.timed[id] = timed
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT id, name FROM kitchen_stations WHERE branch_id=$1 AND active`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		ic.stations[name] = &id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the head office's templates are not the store's to put on its goods:
	// a row naming one is that row's error, not the whole import's
	// (review 5b80f72 B11-7)
	rows, err = q.Query(ctx, `SELECT id, name FROM option_templates WHERE branch_id=$1 AND purpose IN ('spec','addon','flavor')
		AND hq_template_id IS NULL`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		ic.notes[name] = id
	}
	rows.Close()
	return ic, rows.Err()
}

// resolve fills Action and OldPrice and adds errors that depend on the
// current menu. It returns the existing item id for an update.
func (ic *importContext) resolve(r *ImportRow) int64 {
	if r.Station != "" {
		if _, ok := ic.stations[r.Station]; !ok {
			r.Errors = append(r.Errors, "station_unknown")
		}
	}
	for _, n := range r.Templates {
		if _, ok := ic.notes[n]; !ok {
			r.Errors = append(r.Errors, "template_unknown:"+n)
		}
	}
	for _, prefix := range slices.Sorted(maps.Keys(r.PlatformPrices)) {
		if _, ok := ic.platforms[prefix]; !ok {
			r.Errors = append(r.Errors, "platform_unknown:"+prefix)
		}
	}
	r.Action, r.OldPrice, r.NewCategory = "", nil, false
	if len(r.Errors) > 0 {
		return 0
	}
	r.Action = "create"
	cat, ok := ic.cats[r.Category]
	if !ok {
		if ic.localOff {
			r.Action, r.Errors = "", append(r.Errors, "hq_local_off")
			return 0
		}
		r.NewCategory = true
		return 0
	}
	if id, ok := ic.items[fmt.Sprintf("%d\x00%s", cat, r.Name)]; ok {
		if ic.hq[id] {
			r.Action, r.Errors = "", append(r.Errors, "hq_item")
			return 0
		}
		if ic.timed[id] && r.Price != 0 {
			// what a table's time costs is its kind's plan; a price here would be charged on top
			r.Action, r.Errors = "", append(r.Errors, "timed_price")
			return 0
		}
		if ic.recipe[id] && r.Stock != nil {
			// so many left of it is what its recipe makes: a number here would
			// make it sold by the piece and drop the recipe
			r.Action, r.Errors = "", append(r.Errors, "stock_recipe")
			return 0
		}
		old := ic.prices[id]
		r.Action, r.OldPrice = "update", &old
		return id
	}
	if ic.localOff {
		r.Action, r.Errors = "", append(r.Errors, "hq_local_off")
	}
	return 0
}

// writePlatformPrices sets the row's platform prices on the dish; a blank
// cell keeps what the dish has, "无" goes back to the price with the markup.
func (ic *importContext) writePlatformPrices(ctx context.Context, tx pgx.Tx, itemID int64, r *ImportRow) error {
	for prefix, price := range r.PlatformPrices {
		pid := ic.platforms[prefix]
		var err error
		if price == nil {
			_, err = tx.Exec(ctx, `DELETE FROM item_platform_prices WHERE item_id=$1 AND platform_id=$2`, itemID, pid)
		} else {
			_, err = tx.Exec(ctx, `INSERT INTO item_platform_prices (item_id, platform_id, price) VALUES ($1,$2,$3)
				ON CONFLICT (item_id, platform_id) DO UPDATE SET price=$3`, itemID, pid, *price)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// templateIDs are the template ids of a row's 选项模板 cell, in its order.
func (ic *importContext) templateIDs(r *ImportRow) []int64 {
	ids := []int64{}
	for _, n := range r.Templates {
		ids = append(ids, ic.notes[n])
	}
	return ids
}

// parseMenuImport is the background job: parse the stored file and save the
// row-level result for review. Nothing in the menu changes yet.
//
// The file is read and the pictures it links to are fetched before the
// transaction, not in it: a sheet of some hundred links on a slow site held
// a connection and the lock on the import's row for minutes (the owner's
// page waited on it), and fetched them all again when the transaction was
// run again (review 21f1e0c B09…B12a-4).
func (a *App) parseMenuImport(ctx context.Context, id int64) error {
	var branchID int64
	var hq *int64 // the head office's import (hq_import.go)
	var status string
	var content []byte
	err := a.DB.QueryRow(ctx, `SELECT branch_id, hq_merchant_id, status, content FROM menu_imports WHERE id=$1`, id).
		Scan(&branchID, &hq, &status, &content)
	if isNoRows(err) || (err == nil && status != "pending") {
		return nil // gone or already handled: nothing to retry
	} else if err != nil {
		return err
	}
	var rows []ImportRow
	sheet, perr := a.media.Sheet(ctx, content, true)
	switch e := media.AsError(perr); {
	case perr == nil:
		rows, perr = parseMenuSheet(sheet, hq != nil)
	case e != nil:
		perr = errors.New(e.Msg)
	default:
		return perr // the media worker is away: the job tries again
	}
	if perr == nil {
		if err := a.importImageLinks(ctx, branchID, hq, rows); err != nil {
			return err
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// handled meanwhile (another worker, or dropped): this one's result
		// is not written over it
		err := tx.QueryRow(ctx, `SELECT status FROM menu_imports WHERE id=$1 FOR UPDATE`, id).Scan(&status)
		if isNoRows(err) || (err == nil && status != "pending") {
			return nil
		} else if err != nil {
			return err
		}
		changed := func() error {
			if hq != nil {
				return nil // no store's menu is touched
			}
			return branchChanged(ctx, tx, branchID)
		}
		if perr != nil {
			_, err := tx.Exec(ctx, `UPDATE menu_imports SET status='failed', error=$2, content=NULL WHERE id=$1`, id, perr.Error())
			if err != nil {
				return err
			}
			return changed()
		}
		// the rows as read, for a transaction run again: resolve writes on them
		work := make([]ImportRow, len(rows))
		for i := range rows {
			work[i] = rows[i]
			work[i].Errors = slices.Clone(rows[i].Errors)
		}
		var resolve func(*ImportRow)
		if hq != nil {
			hc, err := loadHQImportContext(ctx, tx, *hq)
			if err != nil {
				return err
			}
			resolve = func(r *ImportRow) { hc.resolve(r) }
		} else {
			ic, err := loadImportContext(ctx, tx, branchID)
			if err != nil {
				return err
			}
			resolve = func(r *ImportRow) { ic.resolve(r) }
		}
		valid := 0
		for i := range work {
			resolve(&work[i])
			if len(work[i].Errors) == 0 {
				valid++
			}
		}
		b, _ := json.Marshal(work)
		if _, err := tx.Exec(ctx, `UPDATE menu_imports SET status='parsed', rows=$2, total_rows=$3, valid_rows=$4,
			error_rows=$5, content=NULL WHERE id=$1`, id, b, len(work), valid, len(work)-valid); err != nil {
			return err
		}
		return changed()
	})
}

// writeGroups replaces a dish's option groups: saving a dish, the Excel
// import and the picture import all write them here.
func writeGroups(ctx context.Context, tx pgx.Tx, itemID int64, groups []OptionGroupInput) error {
	before, err := itemOptionNames(ctx, tx, itemID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM option_groups WHERE item_id=$1 AND template_id IS NULL`, itemID); err != nil {
		return err
	}
	for gi, g := range groups {
		var gid int64
		if err := tx.QueryRow(ctx, `INSERT INTO option_groups (item_id, name, name_en, min_select, max_select, sort)
			VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, itemID, g.Name, g.NameEn, g.MinSelect, g.MaxSelect, gi).Scan(&gid); err != nil {
			return err
		}
		for oi, o := range g.Options {
			if _, err := tx.Exec(ctx, `INSERT INTO options (group_id, name, name_en, price_delta, sold_out, sort)
				VALUES ($1,$2,$3,$4,$5,$6)`, gid, o.Name, o.NameEn, o.PriceDelta, o.SoldOut, oi); err != nil {
				return err
			}
		}
	}
	return carryOptionTranslations(ctx, tx, itemID, before)
}

// writeSheetGroups writes the 规格 cell of a sheet over an item's own
// groups. The same as the item has (an exported sheet brought back to change
// prices) leaves them as they are, sold out and all; changed, an option kept
// by its group's and its own name stays sold out: a sheet has no column for
// it (review 5b80f72 B11-4).
func writeSheetGroups(ctx context.Context, tx pgx.Tx, itemID int64, groups []OptionGroupInput) error {
	now, err := ownOptionGroups(ctx, tx, itemID)
	if err != nil {
		return err
	}
	if sameOptionGroups(now, groups) {
		return nil
	}
	soldOut := map[[2]string]bool{}
	for _, g := range now {
		for _, o := range g.Options {
			if o.SoldOut {
				soldOut[[2]string{g.Name, o.Name}] = true
			}
		}
	}
	out := make([]OptionGroupInput, len(groups))
	for i, g := range groups {
		out[i] = g
		out[i].Options = append([]OptionInput(nil), g.Options...)
		for j := range out[i].Options {
			if soldOut[[2]string{g.Name, out[i].Options[j].Name}] {
				out[i].Options[j].SoldOut = true
			}
		}
	}
	return writeGroups(ctx, tx, itemID, out)
}

// ownOptionGroups: an item's groups of its own (not from a template), in order
func ownOptionGroups(ctx context.Context, tx pgx.Tx, itemID int64) ([]OptionGroupInput, error) {
	rows, err := tx.Query(ctx, `SELECT g.id, g.name, g.min_select, g.max_select, o.name, o.price_delta, o.sold_out
		FROM option_groups g LEFT JOIN options o ON o.group_id = g.id
		WHERE g.item_id=$1 AND g.template_id IS NULL ORDER BY g.sort, g.id, o.sort, o.id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OptionGroupInput
	last := int64(0)
	for rows.Next() {
		var gid int64
		var g OptionGroupInput
		var oName *string
		var delta *int64
		var sold *bool
		if err := rows.Scan(&gid, &g.Name, &g.MinSelect, &g.MaxSelect, &oName, &delta, &sold); err != nil {
			return nil, err
		}
		if gid != last {
			out = append(out, g)
			last = gid
		}
		if oName != nil {
			cur := &out[len(out)-1]
			cur.Options = append(cur.Options, OptionInput{Name: *oName, PriceDelta: *delta, SoldOut: *sold})
		}
	}
	return out, rows.Err()
}

// sameOptionGroups: the groups as a sheet writes them (names, how many to
// pick, the options' names and prices) are the same
func sameOptionGroups(a, b []OptionGroupInput) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Name != y.Name || x.MinSelect != y.MinSelect || x.MaxSelect != y.MaxSelect || len(x.Options) != len(y.Options) {
			return false
		}
		for j := range x.Options {
			if x.Options[j].Name != y.Options[j].Name || x.Options[j].PriceDelta != y.Options[j].PriceDelta {
				return false
			}
		}
	}
	return true
}

// ApplyMenuImport writes the valid rows of a parsed import. New dishes are
// created as drafts unless the 上架 column says 是; rows that match an
// existing dish by category and name update it in place, and a blank cell
// keeps what the dish has. Rows with errors are skipped. The import can be
// applied once.
func (a *App) ApplyMenuImport(ctx context.Context, branchID, id int64, actor Actor) (*MenuImport, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := saleMarkAs(ctx, tx, actor, "import"); err != nil {
			return err
		}
		var status string
		var raw []byte
		err := tx.QueryRow(ctx, `SELECT status, rows FROM menu_imports WHERE id=$1 AND branch_id=$2 AND kind='excel' AND hq_merchant_id IS NULL FOR UPDATE`, id, branchID).
			Scan(&status, &raw)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "parsed" {
			return ErrInvalidState("this import cannot be applied (status: " + status + ")")
		}
		var rows []ImportRow
		if err := json.Unmarshal(raw, &rows); err != nil {
			return err
		}
		// The menu may have changed since the preview: decide again now.
		ic, err := loadImportContext(ctx, tx, branchID)
		if err != nil {
			return err
		}
		created, updated, valid, newCats := 0, 0, 0, 0
		for i := range rows {
			r := &rows[i]
			kept := r.Errors[:0]
			for _, e := range r.Errors {
				if e != "station_unknown" && !strings.HasPrefix(e, "template_unknown:") && !strings.HasPrefix(e, "platform_unknown:") {
					kept = append(kept, e)
				}
			}
			r.Errors = kept
			itemID := ic.resolve(r)
			if len(r.Errors) > 0 {
				continue
			}
			valid++
			catID, ok := ic.cats[r.Category]
			if !ok {
				if err := tx.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, sort)
					VALUES ($1, $2, (SELECT COALESCE(max(sort), -1) + 1 FROM menu_categories WHERE branch_id=$1))
					RETURNING id`, branchID, r.Category).Scan(&catID); err != nil {
					return err
				}
				ic.cats[r.Category] = catID
				newCats++
			}
			var station *int64
			if r.Station != "" {
				station = ic.stations[r.Station]
			}
			photos := r.Photos
			if photos == nil {
				photos = []string{}
			}
			if itemID == 0 {
				needsPrep := r.NeedsPrep == nil || *r.NeedsPrep
				if !needsPrep {
					station = nil
				}
				if err := tx.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, description,
					price, published, needs_prep, delivery_available, pickup_available, dine_in_available,
					station_id, image_url, photos, details, sort)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,
						(SELECT COALESCE(max(sort), -1) + 1 FROM menu_items WHERE category_id=$2))
					RETURNING id`, branchID, catID, r.Name, r.NameEn, r.Description, r.Price,
					r.Published != nil && *r.Published, needsPrep,
					r.Delivery == nil || *r.Delivery, r.Pickup == nil || *r.Pickup, r.DineIn == nil || *r.DineIn,
					station, r.ImageURL, photos, r.Details).Scan(&itemID); err != nil {
					return err
				}
				if len(r.Specs) > 0 {
					if err := writeGroups(ctx, tx, itemID, r.Specs); err != nil {
						return err
					}
				}
				if len(r.Templates) > 0 {
					if err := setItemTemplates(ctx, tx, branchID, itemID, ic.templateIDs(r)); err != nil {
						return err
					}
					if err := syncItemTemplates(ctx, tx, itemID); err != nil {
						return err
					}
				}
				if err := ic.writePlatformPrices(ctx, tx, itemID, r); err != nil {
					return err
				}
				if r.Stock != nil {
					if err := setItemLimit(ctx, tx, branchID, itemID, r.Stock, actor); err != nil {
						return err
					}
				}
				ic.items[fmt.Sprintf("%d\x00%s", catID, r.Name)] = itemID
				created++
				continue
			}
			// Update: a blank cell keeps the current value.
			if _, err := tx.Exec(ctx, `UPDATE menu_items SET price=$2,
				name_en = CASE WHEN $3 <> '' THEN $3 ELSE name_en END,
				description = CASE WHEN $4 <> '' THEN $4 ELSE description END,
				needs_prep = COALESCE($5, needs_prep),
				delivery_available = COALESCE($6, delivery_available),
				pickup_available = COALESCE($7, pickup_available),
				station_id = CASE WHEN NOT COALESCE($5::bool, needs_prep) THEN NULL WHEN $8 <> '' THEN $9 ELSE station_id END,
				dine_in_available = COALESCE($11, dine_in_available),
				published = COALESCE($12, published),
				image_url = CASE WHEN $13 THEN $14 ELSE image_url END,
				photos = CASE WHEN $15 THEN $16::jsonb ELSE photos END,
				details = CASE WHEN $17 THEN $18 ELSE details END,
				updated_at = now() WHERE id=$1 AND branch_id=$10`,
				itemID, r.Price, r.NameEn, r.Description, r.NeedsPrep, r.Delivery, r.Pickup,
				r.Station, station, branchID, r.DineIn, r.Published, r.ImageSet, r.ImageURL, r.PhotosSet, photos,
				r.DetailsSet, r.Details); err != nil {
				return err
			}
			if r.StockSet {
				if err := setItemLimit(ctx, tx, branchID, itemID, r.Stock, actor); err != nil {
					return err
				}
			}
			if r.SpecsSet {
				if err := writeSheetGroups(ctx, tx, itemID, r.Specs); err != nil {
					return err
				}
			}
			if r.TemplatesSet {
				if err := setItemTemplates(ctx, tx, branchID, itemID, ic.templateIDs(r)); err != nil {
					return err
				}
				if err := syncItemTemplates(ctx, tx, itemID); err != nil {
					return err
				}
			}
			if err := ic.writePlatformPrices(ctx, tx, itemID, r); err != nil {
				return err
			}
			updated++
		}
		b, _ := json.Marshal(rows)
		if _, err := tx.Exec(ctx, `UPDATE menu_imports SET status='applied', applied_at=now(), rows=$2, valid_rows=$3,
			error_rows=$4, created_count=$5, updated_count=$6 WHERE id=$1`, id, b, valid, len(rows)-valid, created, updated); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "menu.imported",
			map[string]any{"import_id": id, "created": created, "updated": updated, "skipped": len(rows) - valid,
				"new_categories": newCats}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.GetMenuImport(ctx, branchID, id)
}

// ---- platform admins import for a store ----

func (a *App) AdminCreateMenuImport(ctx context.Context, actor AdminActor, branchID int64, filename string, content []byte) (int64, error) {
	if err := a.liveBranch(ctx, branchID); err != nil {
		return 0, err
	}
	return a.CreateMenuImport(ctx, branchID, filename, content, Actor{Type: "admin", ID: actor.ID})
}

func (a *App) AdminApplyMenuImport(ctx context.Context, actor AdminActor, branchID, id int64) (*MenuImport, error) {
	if err := a.liveBranch(ctx, branchID); err != nil {
		return nil, err
	}
	m, err := a.ApplyMenuImport(ctx, branchID, id, Actor{Type: "admin", ID: actor.ID})
	if err != nil {
		return nil, err
	}
	return m, adminAudit(ctx, a.DB, actor, "menu.import", "branch", branchID, map[string]any{
		"import_id": id, "filename": m.Filename, "created": m.CreatedCount, "updated": m.UpdatedCount,
		"skipped": m.TotalRows - m.ValidRows})
}
