package app

// The head office's goods by Excel (docs/CHAIN_DESIGN.md §7.1, §24.8): the
// same sheet as a store's (imports.go, imports_sheet.go) with the head
// office's columns: 编号, 适用门店, 门店改价, 必卖, 不参加价格方案, and in the
// export 各店价格, what each store sells the good for now (only shown, an
// import does not read it). An import writes the head office's goods through
// the same saveHQItemTx as the goods page, and nothing reaches a store until
// the head office hands the goods down (下发). A store's own sheet can be
// imported here as it is: its store columns (上架, 工作台, 限量库存, 平台价)
// are skipped.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// hqImportColumns are the head office's own columns; the price may also be
// headed 总部价.
var hqImportColumns = map[string][]string{
	"price":        {"总部价", "hqprice"},
	"code":         {"编号", "code"},
	"scope":        {"适用门店", "stores", "scope"},
	"price_rule":   {"门店改价", "storeprice", "pricerule"},
	"must_sell":    {"必卖", "mustsell"},
	"no_plan":      {"不参加价格方案", "noplan"},
	"store_prices": {"各店价格", "storeprices"},
}

// storeOnlyColumns are a store's columns the head office's sheet skips.
var storeOnlyColumns = map[string]bool{"published": true, "station": true, "stock": true}

// allStores are the ways to write 全部门店 in the 适用门店 cell.
var allStores = []string{"全部门店", "全部", "所有门店", "all", "allstores"}

// hqCells reads the head office's cells of a row.
func hqCells(r *ImportRow, get func(string) string) {
	bad := func(code string) {
		if !slices.Contains(r.Errors, code) {
			r.Errors = append(r.Errors, code)
		}
	}
	r.Scope = []string{}
	if c := strings.ToUpper(strings.TrimSpace(get("code"))); c != "" {
		if len([]rune(c)) > 12 || strings.ContainsAny(c, " \t\r\n") {
			bad("code_invalid")
		} else {
			r.Code = c
		}
	}
	if s := get("scope"); s != "" {
		r.ScopeSet = true
		for _, n := range splitAny(s, ",，、;；\n/") {
			n = strings.TrimSpace(n)
			switch {
			case n == "":
			case slices.Contains(allStores, strings.ToLower(strings.ReplaceAll(n, " ", ""))):
				r.ScopeAll = true
			case !slices.Contains(r.Scope, n):
				r.Scope = append(r.Scope, n)
			}
		}
		if r.ScopeAll {
			r.Scope = []string{}
		} else if len(r.Scope) == 0 {
			r.ScopeSet = false
		}
	}
	if s := get("price_rule"); s != "" {
		rule, bp, ok := parsePriceRule(s)
		if !ok {
			bad("price_rule_invalid")
		} else {
			r.PriceRule, r.RangeBP = rule, bp
		}
	}
	for _, c := range []struct {
		key string
		dst **bool
	}{{"must_sell", &r.MustSell}, {"no_plan", &r.NoPlan}} {
		v, ok := parseYesNo(get(c.key))
		if !ok {
			bad("yes_no_invalid")
		}
		*c.dst = v
	}
}

// parsePriceRule reads the 门店改价 cell: 不能改, 随便改, or the range the
// stores may move the price in, "±10%" (0% is 不能改).
func parsePriceRule(s string) (rule string, bp int64, ok bool) {
	n := strings.ToLower(strings.Join(strings.Fields(s), ""))
	switch n {
	case "不能改", "锁定", "不可改", "locked", "no":
		return "locked", 0, true
	case "随便改", "不限", "free", "any":
		return "free", 0, true
	}
	for _, p := range []string{"±", "+/-", "+-", "正负"} {
		n = strings.TrimPrefix(n, p)
	}
	n = strings.TrimSuffix(strings.TrimSuffix(n, "%"), "％")
	v, err := strconv.ParseFloat(n, 64)
	if err != nil || math.IsNaN(v) || v < 0 || v > 90 {
		return "", 0, false
	}
	bp = int64(math.Round(v * 100))
	if math.Abs(v*100-float64(bp)) > 1e-6 {
		return "", 0, false
	}
	if bp == 0 {
		return "locked", 0, true
	}
	return "range", bp, true
}

// priceRuleText writes a good's 门店改价 cell.
func priceRuleText(rule string, bp int64) string {
	switch rule {
	case "locked":
		return "不能改"
	case "free":
		return "随便改"
	}
	return "±" + strconv.FormatFloat(float64(bp)/100, 'f', -1, 64) + "%"
}

// hqImportContext is the head office's goods as they are now, to decide
// whether a row makes a good or changes one.
type hqImportContext struct {
	merchantID int64
	cats       map[string]int64 // category name -> id
	byName     map[string]int64 // category id + name -> good
	byCode     map[string]int64 // code -> good
	items      map[int64]*HQItem
	tpls       map[string]int64 // template name -> id
	groups     map[string]int64 // store group name -> id
	stores     map[string]int64 // store name -> id
}

func nameKey(cat int64, name string) string { return fmt.Sprintf("%d\x00%s", cat, name) }

func loadHQImportContext(ctx context.Context, q Querier, merchantID int64) (*hqImportContext, error) {
	hc := &hqImportContext{merchantID: merchantID, cats: map[string]int64{}, byName: map[string]int64{}, byCode: map[string]int64{},
		items: map[int64]*HQItem{}, tpls: map[string]int64{}, groups: map[string]int64{}, stores: map[string]int64{}}
	names := func(sql string, into map[string]int64) error {
		return rowsEach(ctx, q, sql, []any{merchantID}, func(r pgx.Rows) error {
			var id int64
			var name string
			if err := r.Scan(&id, &name); err != nil {
				return err
			}
			into[name] = id // ordered newest first: the oldest wins when names repeat
			return nil
		})
	}
	if err := names(`SELECT id, name FROM hq_categories WHERE merchant_id=$1 AND NOT archived ORDER BY id DESC`, hc.cats); err != nil {
		return nil, err
	}
	if err := names(`SELECT id, name FROM store_groups WHERE merchant_id=$1 ORDER BY id DESC`, hc.groups); err != nil {
		return nil, err
	}
	if err := names(`SELECT id, name FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id DESC`, hc.stores); err != nil {
		return nil, err
	}
	tpls, err := loadHQTemplates(ctx, q, merchantID)
	if err != nil {
		return nil, err
	}
	for _, t := range tpls {
		if t.Purpose != PurposeItemNote {
			hc.tpls[t.Name] = t.ID
		}
	}
	items, err := hqItemsWhere(ctx, q, merchantID, false, nil)
	if err != nil {
		return nil, err
	}
	for i := range items {
		it := &items[i]
		hc.items[it.ID] = it
		hc.byName[nameKey(it.CategoryID, it.Name)] = it.ID
		if it.Code != "" {
			hc.byCode[strings.ToUpper(it.Code)] = it.ID
		}
	}
	return hc, nil
}

// hqSoftErrors are the errors resolve works out against the goods as they
// are; an apply drops them and decides again.
func hqSoftError(e string) bool {
	return strings.HasPrefix(e, "template_unknown:") || strings.HasPrefix(e, "scope_unknown:") || e == "code_conflict"
}

// resolve fills Action, OldPrice and NewCategory, and adds the errors that
// depend on the goods as they are. A row is the good with its code, or else
// the good with its name in its category; a code that is another good's
// than the name's is an error. It returns the good a row changes.
func (hc *hqImportContext) resolve(r *ImportRow) int64 {
	for _, n := range r.Templates {
		if _, ok := hc.tpls[n]; !ok {
			r.Errors = append(r.Errors, "template_unknown:"+n)
		}
	}
	for _, n := range r.Scope {
		_, g := hc.groups[n]
		_, s := hc.stores[n]
		if !g && !s {
			r.Errors = append(r.Errors, "scope_unknown:"+n)
		}
	}
	r.Action, r.OldPrice, r.NewCategory = "", nil, false
	if len(r.Errors) > 0 {
		return 0
	}
	cat, ok := hc.cats[r.Category]
	r.NewCategory = !ok
	var id int64
	if r.Code != "" {
		id = hc.byCode[r.Code]
	}
	if ok {
		if other, found := hc.byName[nameKey(cat, r.Name)]; found {
			if id != 0 && other != id {
				r.Errors = append(r.Errors, "code_conflict")
				return 0
			}
			id = other
		}
	}
	if id == 0 {
		r.Action = "create"
		return 0
	}
	old := hc.items[id].Price
	r.Action, r.OldPrice = "update", &old
	return id
}

func (hc *hqImportContext) templateIDs(r *ImportRow) []int64 {
	ids := []int64{}
	for _, n := range r.Templates {
		ids = append(ids, hc.tpls[n])
	}
	return ids
}

// scope is the 适用门店 cell: a name is a store group's, else a store's.
func (hc *hqImportContext) scope(r *ImportRow) HQItemScope {
	out := HQItemScope{All: r.ScopeAll, Groups: []int64{}, Stores: []int64{}}
	for _, n := range r.Scope {
		if id, ok := hc.groups[n]; ok {
			out.Groups = append(out.Groups, id)
		} else if id, ok := hc.stores[n]; ok {
			out.Stores = append(out.Stores, id)
		}
	}
	slices.Sort(out.Groups)
	slices.Sort(out.Stores)
	return out
}

func orBool(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// input is the good a row makes (now nil) or makes of a good: a blank cell
// keeps what the good has, on a new good the default of the goods page.
func (hc *hqImportContext) input(r *ImportRow, catID int64, now *HQItem) HQItemInput {
	if now == nil {
		in := HQItemInput{CategoryID: catID, Code: r.Code, Name: r.Name, NameEn: r.NameEn, Description: r.Description,
			ImageURL: r.ImageURL, Photos: r.Photos, Details: r.Details, NeedsPrep: orBool(r.NeedsPrep, true),
			DineInAvailable: orBool(r.DineIn, true), DeliveryAvailable: orBool(r.Delivery, true), PickupAvailable: orBool(r.Pickup, true),
			Groups: r.Specs, Templates: hc.templateIDs(r), OptionPrices: []OptionOverride{}, Price: r.Price,
			NoPlan: orBool(r.NoPlan, false), PriceRule: r.PriceRule, RangeBP: r.RangeBP, MustSell: orBool(r.MustSell, false),
			Scope: HQItemScope{All: true}}
		if r.ScopeSet {
			in.Scope = hc.scope(r)
		}
		return in
	}
	in := now.HQItemInput
	in.PlanPrices = nil // the prices written in price plans stay
	in.CategoryID, in.Name, in.Price = catID, r.Name, r.Price
	if r.Code != "" {
		in.Code = r.Code
	}
	if r.NameEn != "" {
		in.NameEn = r.NameEn
	}
	if r.Description != "" {
		in.Description = r.Description
	}
	if r.ImageSet {
		in.ImageURL = r.ImageURL
	}
	if r.PhotosSet {
		in.Photos = r.Photos
	}
	if r.DetailsSet {
		in.Details = r.Details
	}
	in.NeedsPrep = orBool(r.NeedsPrep, in.NeedsPrep)
	in.DineInAvailable = orBool(r.DineIn, in.DineInAvailable)
	in.DeliveryAvailable = orBool(r.Delivery, in.DeliveryAvailable)
	in.PickupAvailable = orBool(r.Pickup, in.PickupAvailable)
	in.NoPlan = orBool(r.NoPlan, in.NoPlan)
	in.MustSell = orBool(r.MustSell, in.MustSell)
	if r.SpecsSet {
		in.Groups = r.Specs
	}
	if r.TemplatesSet {
		in.Templates = hc.templateIDs(r)
	}
	if r.PriceRule != "" {
		in.PriceRule, in.RangeBP = r.PriceRule, r.RangeBP
	}
	if r.ScopeSet {
		in.Scope = hc.scope(r)
	}
	return in
}

// sameInput: a row that changes nothing of a good leaves it as it is (its
// changed_at too, so that it is not waiting for a hand-down).
func sameInput(a, b HQItemInput) bool {
	norm := func(in HQItemInput) []byte {
		if in.Templates == nil {
			in.Templates = []int64{}
		}
		if in.OptionPrices == nil {
			in.OptionPrices = []OptionOverride{}
		}
		if in.Photos == nil {
			in.Photos = []string{}
		}
		in.PlanPrices = nil
		return jsonOf(in)
	}
	return bytes.Equal(norm(a), norm(b))
}

// ---- the head office's pages ----

// checkXLSX checks an uploaded sheet before it is stored.
func checkXLSX(filename string, content []byte) (string, error) {
	filename = strings.TrimSpace(filename)
	if filename == "" || len(filename) > 200 || !utf8.ValidString(filename) {
		filename = "menu.xlsx"
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".xlsx") {
		return "", ErrValidation("please upload an .xlsx file")
	}
	if len(content) == 0 {
		return "", ErrValidation("the file is empty")
	}
	if len(content) > importMaxBytes {
		return "", ErrValidation("the file is larger than 2 MB")
	}
	// .xlsx is a zip archive; anything else is refused before it is stored.
	if !bytes.HasPrefix(content, []byte("PK\x03\x04")) {
		return "", ErrValidation("this is not an .xlsx file")
	}
	return filename, nil
}

// HQCreateMenuImport stores the head office's uploaded sheet and queues it
// for reading. It is kept with the head office's first store, as its
// pictures are.
func (a *App) HQCreateMenuImport(ctx context.Context, s *HQScope, by *User, filename string, content []byte) (int64, error) {
	if !s.Can(PermHQItems) {
		return 0, errHQForbidden
	}
	filename, err := checkXLSX(filename, content)
	if err != nil {
		return 0, err
	}
	store, err := a.HQMediaStore(ctx, s.MerchantID)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO menu_imports (branch_id, hq_merchant_id, uploaded_by, filename, content)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`, store, s.MerchantID, by.ID, filename, content).Scan(&id); err != nil {
			return err
		}
		return enqueue(ctx, tx, "menu_import", map[string]int64{"id": id})
	})
	return id, err
}

// HQGetMenuImport returns one of the head office's imports with its rows.
func (a *App) HQGetMenuImport(ctx context.Context, s *HQScope, id int64) (*MenuImport, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	return getMenuImport(ctx, a.DB, `hq_merchant_id=$2`, id, s.MerchantID)
}

// HQApplyMenuImport writes the valid rows of the head office's parsed import
// to its goods, in one go: a row with errors is skipped, a row that changes
// nothing leaves its good alone. The stores see the goods when the head
// office hands them down.
func (a *App) HQApplyMenuImport(ctx context.Context, s *HQScope, by *User, id int64) (*MenuImport, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var status string
		var raw []byte
		err := tx.QueryRow(ctx, `SELECT status, rows FROM menu_imports WHERE id=$1 AND hq_merchant_id=$2 AND kind='excel' FOR UPDATE`,
			id, s.MerchantID).Scan(&status, &raw)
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
		// the goods may have changed since the preview: decide again now
		hc, err := loadHQImportContext(ctx, tx, s.MerchantID)
		if err != nil {
			return err
		}
		created, updated, valid, newCats := 0, 0, 0, 0
		for i := range rows {
			r := &rows[i]
			kept := r.Errors[:0]
			for _, e := range r.Errors {
				if !hqSoftError(e) {
					kept = append(kept, e)
				}
			}
			r.Errors = kept
			itemID := hc.resolve(r)
			if len(r.Errors) > 0 {
				continue
			}
			valid++
			catID, ok := hc.cats[r.Category]
			if !ok {
				if err := tx.QueryRow(ctx, `INSERT INTO hq_categories (merchant_id, name, sort)
					VALUES ($1, $2, (SELECT COALESCE(max(sort), -1) + 1 FROM hq_categories WHERE merchant_id=$1 AND NOT archived))
					RETURNING id`, s.MerchantID, r.Category).Scan(&catID); err != nil {
					return err
				}
				hc.cats[r.Category] = catID
				newCats++
			}
			in := hc.input(r, catID, hc.items[itemID])
			if err := in.clean(); err != nil {
				return rowError(r.Line, err)
			}
			if itemID != 0 {
				was := hc.items[itemID].HQItemInput
				if was.clean() == nil && sameInput(was, in) {
					continue
				}
			}
			saved, err := saveHQItemTx(ctx, tx, s.MerchantID, by.ID, itemID, in, false)
			if err != nil {
				return rowError(r.Line, err)
			}
			hc.byName[nameKey(catID, in.Name)] = saved
			if in.Code != "" {
				hc.byCode[in.Code] = saved
			}
			// a later line of the same good starts from what this one wrote,
			// not from the good before the import (review 5b80f72 B09-11)
			now := HQItem{ID: saved}
			if was := hc.items[saved]; was != nil {
				now = *was
			}
			now.HQItemInput = in
			hc.items[saved] = &now
			if itemID == 0 {
				created++
			} else {
				updated++
			}
		}
		b, _ := json.Marshal(rows)
		if _, err := tx.Exec(ctx, `UPDATE menu_imports SET status='applied', applied_at=now(), rows=$2, valid_rows=$3,
			error_rows=$4, created_count=$5, updated_count=$6 WHERE id=$1`, id, b, valid, len(rows)-valid, created, updated); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "items.import", map[string]any{"import_id": id, "created": created,
			"updated": updated, "skipped": len(rows) - valid, "new_categories": newCats})
	})
	if err != nil {
		return nil, err
	}
	return getMenuImport(ctx, a.DB, `hq_merchant_id=$2`, id, s.MerchantID)
}

// rowError says which line of the sheet a good could not be written from;
// nothing of the import is written then.
func rowError(line int, err error) error {
	msg := err.Error()
	if e, ok := err.(*Error); ok {
		return ErrD(e.Status, e.Code, fmt.Sprintf("line %d: %s", line, e.Message), map[string]any{"line": line, "details": e.Details})
	}
	return fmt.Errorf("line %d: %s", line, msg)
}

// ---- the sheet ----

func hqSheetCols(currency string) []templateCol {
	price := "总部价"
	if currency != "" {
		price = "总部价（" + currency + "）"
	}
	return []templateCol{
		{"分类", 12, true, false, "必填。总部商品的分类，没有的会自动新建。"},
		{"商品名", 18, true, false, "必填。编号相同就更新那件商品；没填编号时，同一分类里商品名相同就更新，不会重复新建。"},
		{price, 12, true, false, "必填。填数字，例如 380 或 219.5。门店卖的价按价格方案和门店改价从这个价算。"},
		{"编号", 10, false, false, "选填，最多 12 个字，不能有空格，例如 A01。编号相同就更新那件商品（可以借此改名、换分类）。"},
		{"英文名", 18, false, false, "选填。不填会自动翻译成英文；填了就按你写的。"},
		{"描述", 24, false, false, "选填，最多 300 字。显示在商品名下面。"},
		{"规格", 30, false, false, "选填。这件商品自己的规格，写法见“填写说明”。更新时填“无”清空，留空保持原样。"},
		{"选项模板", 16, false, false, "选填。填总部选项模板的名字，多个用逗号隔开，按顾客选的顺序，最多 10 个。模板要先在总部“选项模板”里建好。更新时填“无”去掉。"},
		{"主图链接", 30, false, false, "选填。图片网址（https:// 开头）。更新时填“无”清空。"},
		{"更多图片链接", 30, false, false, "选填，最多 8 张。每行一个网址，或用逗号隔开。"},
		{"商品详情", 30, false, false, "选填，最多 2000 字。商品详情页里的长介绍。"},
		{"堂食", 8, false, true, "是 / 否。不填：新商品为“是”，老商品不变。"},
		{"外卖", 8, false, true, "是 / 否。不填：新商品为“是”，老商品不变。"},
		{"自取", 8, false, true, "是 / 否。不填：新商品为“是”，老商品不变。"},
		{"需要制作", 10, false, true, "是 / 否。瓶装饮料这类不用后厨做的填“否”。"},
		{"适用门店", 20, false, false, "选填。填“全部门店”，或者门店组、门店的名字，多个用逗号隔开。不填：新商品是全部门店，老商品不变。"},
		{"门店改价", 10, false, false, "选填。门店能不能改这件商品的价：不能改、±10%（在价格方案价上下 10% 以内改，数字可以换）、随便改。不填：新商品是 ±10%，老商品不变。"},
		{"必卖", 8, false, true, "是 / 否。“是”：门店不能下架这件商品。不填：新商品为“否”，老商品不变。"},
		{"不参加价格方案", 12, false, true, "是 / 否。“是”：所有门店都按总部价卖，价格方案不加减（米饭、外卖袋这类）。不填：新商品为“否”，老商品不变。"},
		{"各店价格", 36, false, false, "只是导出给你看的：每家适用门店现在卖多少（门店自己改过的标“本店价”，还没下发的标“没下发”）。导入时不读这一列，想让某些店卖别的价请用“价格方案”。"},
	}
}

// hqExamples are new goods for every store, so that the template uploaded as
// it is only adds three goods and changes none the head office has.
var hqExamples = [][]any{
	{"招牌", "剁椒鱼头", 680, "A01", "Steamed Fish Head with Chopped Chili", "湘菜招牌", "辣度：微辣，中辣，特辣", "", "", "", "", "是", "是", "是", "是", "全部门店", "不能改", "是", "否", ""},
	{"主食", "米饭", 25, "D01", "Steamed Rice", "", "", "", "", "", "", "是", "是", "是", "否", "全部门店", "不能改", "否", "是", ""},
	{"饮品", "酸梅汤", 80, "D02", "Sour Plum Drink", "", "杯型：中杯，大杯+20", "", "", "", "", "是", "是", "是", "是", "全部门店", "±10%", "否", "否", ""},
}

// HQMenuTemplate builds the head office's sheet; withMenu fills in every
// good, with each store's price now, so the file can be edited and imported
// back.
func (a *App) HQMenuTemplate(ctx context.Context, s *HQScope, withMenu bool) ([]byte, error) {
	v, err := a.HQItems(ctx, s)
	if err != nil {
		return nil, err
	}
	tpls, err := loadHQTemplates(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	tplName := map[int64]string{}
	tplNames := []string{}
	for _, t := range tpls {
		if t.Purpose != PurposeItemNote {
			tplName[t.ID] = t.Name
			tplNames = append(tplNames, t.Name)
		}
	}
	catName := map[int64]string{}
	cats := []string{}
	for _, c := range v.Categories {
		catName[c.ID] = c.Name
		cats = append(cats, c.Name)
	}
	groupName := map[int64]string{}
	groups := []string{}
	for _, g := range v.Groups {
		groupName[g.ID] = g.Name
		groups = append(groups, g.Name)
	}
	storeName := map[int64]string{}
	stores := []string{}
	for _, st := range v.Stores {
		storeName[st.ID] = st.Name
		stores = append(stores, st.Name)
	}
	yn := func(b bool) string {
		if b {
			return "是"
		}
		return "否"
	}
	var rows [][]any
	if withMenu {
		rows = [][]any{}
		for _, it := range v.Items {
			price, _ := strconv.ParseFloat(majorText(it.Price), 64)
			names := []string{}
			for _, id := range it.Templates {
				if n, ok := tplName[id]; ok {
					names = append(names, n)
				}
			}
			scope := "全部门店"
			if !it.Scope.All {
				list := []string{}
				for _, g := range it.Scope.Groups {
					list = append(list, groupName[g])
				}
				for _, st := range it.Scope.Stores {
					if n, ok := storeName[st]; ok {
						list = append(list, n)
					}
				}
				scope = strings.Join(list, "，")
			}
			rows = append(rows, []any{catName[it.CategoryID], it.Name, price, it.Code, it.NameEn, it.Description,
				formatSpecs(groupsOf(it.Groups)), strings.Join(names, "，"), it.ImageURL, strings.Join(it.Photos, "\n"), it.Details,
				yn(it.DineInAvailable), yn(it.DeliveryAvailable), yn(it.PickupAvailable), yn(it.NeedsPrep), scope,
				priceRuleText(it.PriceRule, it.RangeBP), yn(it.MustSell), yn(it.NoPlan), storePrices(&it)})
		}
	}
	return buildTemplate(sheetSpec{cols: hqSheetCols(v.Currency), rows: rows, examples: hqExamples,
		help: [][]any{
			{"怎么用"},
			{"1. 在“商品”表里一行填一个总部商品，第一行表头不要改。带 * 的列必填，其余可以留空。"},
			{"2. 保存后回到总部商品页点“Excel”上传。系统先给出预览，有错的行会标出原因，确认后才写进总部商品库。"},
			{"3. 编号相同就更新那件商品；没填编号时，同一分类里商品名相同就更新；否则新建。留空的格子保持原样。"},
			{"4. 导入只改总部商品库，门店要等你点“下发”才会变。"},
			{"5. “各店价格”只是导出给你看的，导入时不读。想让某些店卖别的价，用“价格方案”；门店自己在允许的范围里改价。"},
			{"6. 门店导出的商品表也能直接导进来：上架、工作台、限量库存、平台价这些门店自己的列会跳过。"},
			{""},
		},
		titles: []string{"怎么用"},
		lists:  []sheetList{{"总部现有的分类", cats}, {"总部的选项模板", tplNames}, {"门店组", groups}, {"门店", stores}}})
}

// groupsOf turns a good's own option groups into the form formatSpecs writes.
func groupsOf(in []OptionGroupInput) []OptionGroup {
	out := make([]OptionGroup, 0, len(in))
	for _, g := range in {
		og := OptionGroup{Name: g.Name, NameEn: g.NameEn, MinSelect: g.MinSelect, MaxSelect: g.MaxSelect}
		for _, o := range g.Options {
			og.Options = append(og.Options, Option{Name: o.Name, NameEn: o.NameEn, PriceDelta: o.PriceDelta})
		}
		out = append(out, og)
	}
	return out
}

// storePrices is the 各店价格 cell: what each store the good is for sells it
// for now; a store that has not got it yet, what the next hand-down gives it.
func storePrices(it *HQItem) string {
	parts := []string{}
	for _, st := range it.Stores {
		if !st.In {
			continue
		}
		switch {
		case st.Now != nil && !st.Now.Archived:
			p := st.Name + " " + majorText(st.Now.Price)
			if st.Now.LocalPrice != nil {
				p += "（本店价）"
			}
			parts = append(parts, p)
		default:
			parts = append(parts, st.Name+" "+majorText(st.Price)+"（没下发）")
		}
	}
	return strings.Join(parts, "；")
}

// HQListMenuImports returns the head office's recent imports without their rows.
func (a *App) HQListMenuImports(ctx context.Context, s *HQScope) ([]MenuImport, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	return listMenuImports(ctx, a.DB, `hq_merchant_id=$1`, s.MerchantID)
}
