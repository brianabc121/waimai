package app

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// ---- the 规格 cell ----
//
// One option group per line (or separated by ";"), the group name, a colon,
// then the options separated by commas. An extra price follows an option as
// "+5". A tag after the group name says how many may be picked:
//
//	辣度：不辣，小辣，大辣             pick exactly one (the default)
//	加料[多选]：加蛋+10，芝士+15       any number, or none
//	饮料[可选]：可乐+20，雪碧+20       at most one, or none
//	小菜[选1-3]：泡菜，海带，豆芽       one to three

const (
	maxSpecGroups  = 20
	maxSpecOptions = 50
)

var (
	specTagRe    = regexp.MustCompile(`^(.+?)\s*[\[【(（]\s*([^\]】)）]*?)\s*[\]】)）]$`)
	specRangeRe  = regexp.MustCompile(`^(?:选|pick)?\s*(\d+)\s*(?:-|~|～|—|到|至)\s*(\d+)\s*(?:项)?$`)
	specOptionRe = regexp.MustCompile(`^(.+?)\s*[(（]?\s*[+＋]\s*([0-9][0-9,]*(?:\.[0-9]+)?)\s*[)）]?$`)
)

func splitAny(s string, seps string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(seps, r) })
}

// specSeps are the characters that part a 规格 cell: groups, then options. In
// a name they are written with a backslash before them (formatSpecs), so a
// cell written out reads back as it was (review 5b80f72 B11-10).
const (
	specGroupSeps  = "\n\r;；"
	specOptionSeps = ",，、|"
)

// splitEsc is splitAny that leaves a separator with a backslash before it
// alone. With unescape the backslashes before separators (of either kind)
// and before a backslash are taken off the parts.
func splitEsc(s, seps string, unescape bool) []string {
	var out []string
	var cur strings.Builder
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		c := r[i]
		if c == '\\' && i+1 < len(r) && (r[i+1] == '\\' || strings.ContainsRune(specGroupSeps+specOptionSeps, r[i+1])) {
			if !unescape {
				cur.WriteRune(c)
			}
			cur.WriteRune(r[i+1])
			i++
			continue
		}
		if strings.ContainsRune(seps, c) {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(c)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// specName is an option's name as formatSpecs writes it.
func specName(s string) string {
	var b strings.Builder
	for _, c := range strings.NewReplacer("\n", " ", "\r", " ").Replace(s) {
		if c == '\\' || strings.ContainsRune(specGroupSeps+specOptionSeps, c) {
			b.WriteRune('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// parseSpecs reads a 规格 cell. The code is "" or a row error code.
func parseSpecs(s string) ([]OptionGroupInput, string) {
	out := []OptionGroupInput{}
	for _, part := range splitEsc(s, specGroupSeps, false) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		i := strings.IndexAny(part, ":：")
		if i < 0 {
			return nil, "spec_invalid:" + clip(part, 20)
		}
		_, w := utf8.DecodeRuneInString(part[i:])
		head, body := strings.TrimSpace(part[:i]), part[i+w:]
		g := OptionGroupInput{Name: head, MinSelect: 1, MaxSelect: 1}
		tag := ""
		if m := specTagRe.FindStringSubmatch(head); m != nil {
			g.Name, tag = strings.TrimSpace(m[1]), strings.ToLower(strings.TrimSpace(m[2]))
		}
		for _, o := range splitEsc(body, specOptionSeps, true) {
			o = strings.TrimSpace(o)
			if o == "" {
				continue
			}
			opt := OptionInput{Name: o}
			if m := specOptionRe.FindStringSubmatch(o); m != nil {
				p, ok := parsePrice(m[2])
				if !ok {
					return nil, "spec_invalid:" + clip(g.Name, 20)
				}
				opt.Name, opt.PriceDelta = strings.TrimSpace(m[1]), p
			} else if strings.ContainsAny(o, "+＋") {
				return nil, "spec_invalid:" + clip(g.Name, 20) // a price that is not a number
			}
			if opt.Name == "" || utf8.RuneCountInString(opt.Name) > 40 {
				return nil, "spec_invalid:" + clip(g.Name, 20)
			}
			g.Options = append(g.Options, opt)
		}
		if g.Name == "" || utf8.RuneCountInString(g.Name) > 40 || len(g.Options) == 0 || len(g.Options) > maxSpecOptions {
			return nil, "spec_invalid:" + clip(head, 20)
		}
		switch {
		case tag == "" || tag == "必选" || tag == "单选" || tag == "required":
		case tag == "可选" || tag == "optional":
			g.MinSelect = 0
		case tag == "多选" || tag == "multi" || tag == "any":
			g.MinSelect, g.MaxSelect = 0, len(g.Options)
		default:
			m := specRangeRe.FindStringSubmatch(tag)
			if m == nil {
				// "饮料（大杯）" is a name with brackets, not a tag
				if strings.HasSuffix(head, ")") || strings.HasSuffix(head, "）") {
					g.Name = head
					break
				}
				return nil, "spec_invalid:" + clip(g.Name, 20)
			}
			g.MinSelect, _ = strconv.Atoi(m[1])
			g.MaxSelect, _ = strconv.Atoi(m[2])
			if g.MaxSelect > len(g.Options) {
				g.MaxSelect = len(g.Options)
			}
			if g.MaxSelect < 1 || g.MinSelect > g.MaxSelect {
				return nil, "spec_invalid:" + clip(g.Name, 20)
			}
		}
		out = append(out, g)
	}
	if len(out) > maxSpecGroups {
		return nil, "spec_invalid:" + strconv.Itoa(maxSpecGroups)
	}
	return out, ""
}

func clip(s string, n int) string {
	r := []rune(strings.ReplaceAll(s, ":", " "))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}

// majorText shows hundredths as "169", "219.5" or "0.05".
func majorText(minor int64) string {
	return strconv.FormatFloat(float64(minor)/100, 'f', -1, 64)
}

// formatSpecs writes option groups back in the 规格 cell syntax.
func formatSpecs(groups []OptionGroup) string {
	lines := make([]string, 0, len(groups))
	for _, g := range groups {
		if g.TemplateID != nil {
			continue // from an option template: the 选项模板 cell names it
		}
		tag := ""
		n := len(g.Options)
		switch {
		case g.MinSelect == 1 && g.MaxSelect == 1:
		case g.MinSelect == 0 && g.MaxSelect == 1:
			tag = "[可选]"
		case g.MinSelect == 0 && g.MaxSelect >= n:
			tag = "[多选]"
		default:
			tag = fmt.Sprintf("[选%d-%d]", g.MinSelect, g.MaxSelect)
		}
		opts := make([]string, 0, n)
		for _, o := range g.Options {
			s := specName(o.Name)
			if o.PriceDelta > 0 {
				s += "+" + majorText(o.PriceDelta)
			} else if strings.ContainsAny(o.Name, "+＋") {
				// "买5+1" would read back as "买5" at +1: say the price
				s += "+0"
			}
			opts = append(opts, s)
		}
		lines = append(lines, g.Name+tag+"："+strings.Join(opts, "，"))
	}
	return strings.Join(lines, "\n")
}

// ---- the template ----

type templateCol struct {
	head     string
	width    float64
	required bool
	yesNo    bool
	note     string
}

func templateCols(currency string) []templateCol {
	price := "价格"
	if currency != "" {
		price = "价格（" + currency + "）"
	}
	return []templateCol{
		{"分类", 12, true, false, "必填。没有的分类会自动新建。"},
		{"商品名", 18, true, false, "必填。同一分类里商品名相同的商品会被更新，不会重复新建。"},
		{price, 11, true, false, "必填。填数字，例如 169 或 219.5，单位是店铺的货币。"},
		{"英文名", 18, false, false, "选填。不填会自动翻译成英文；填了就按你写的，不会被自动翻译改掉。"},
		{"描述", 24, false, false, "选填，最多 300 字。显示在商品名下面。"},
		{"规格", 30, false, false, "选填。一行一组：组名：选项1，选项2+加价。组名后可加 [可选] [多选] [选1-3]，不加就是必选一项。更新时填“无”清空规格。"},
		{"主图链接", 30, false, false, "选填。图片网址（https:// 开头）。更新时填“无”清空。"},
		{"更多图片链接", 30, false, false, "选填，最多 8 张。每行一个网址，或用逗号隔开。"},
		{"商品详情", 30, false, false, "选填，最多 2000 字。商品详情页里的长介绍。"},
		{"上架", 8, false, true, "是 / 否。新商品不填就是不上架（已下架），老商品不填保持不变。"},
		{"堂食", 8, false, true, "是 / 否。不填：新商品为“是”，老商品不变。"},
		{"外卖", 8, false, true, "是 / 否。不填：新商品为“是”，老商品不变。"},
		{"自取", 8, false, true, "是 / 否。不填：新商品为“是”，老商品不变。"},
		{"需要制作", 10, false, true, "是 / 否。瓶装饮料这类不用后厨做的填“否”。"},
		{"工作台", 12, false, false, "选填。填后厨工作台的名称，要和系统里的一致。"},
		{"限量库存", 10, false, false, "选填。填数字就是按件扣库存、现在还剩这么多份；填“不限”取消。商品“用料”里选了扣库存里哪一样的，改的就是那一样的账面。按配方扣的商品在商品的“用料”里设；要一次给很多商品挂上原料或进货收的库存品，用后台“库存 → 配方 Excel”。"},
		{"选项模板", 16, false, false, "选填。填店里选项模板的名字，多个用逗号隔开，按顾客选的顺序，最多 10 个，例如：杯型，甜度，加料。模板要先在商品页“选项模板”里建好。每件商品都自带“商品备注”，不用填。更新时填“无”去掉。"},
	}
}

// The examples are new dishes, so a template uploaded as it is only adds
// three drafts and never changes a dish the store already has.
var templateExamples = [][]any{
	{"小吃", "椒盐杏鲍菇", 129, "Salt & Pepper Mushroom", "现炸，外酥里嫩", "辣度：不辣，小辣，大辣\n加料[多选]：九层塔+10，蒜片+10", "", "", "选用新鲜杏鲍菇，现点现炸。", "", "是", "是", "是", "是", "", "", ""},
	{"饮品", "柠檬气泡水", 45, "Lemon Soda", "", "", "", "", "", "", "是", "是", "是", "否", "", "", ""},
	{"主食", "招牌鸡腿饭", 219.5, "Chicken Leg Rice", "每日限量", "饮料[可选]：冰红茶+20，柠檬气泡水+30", "", "", "", "", "否", "是", "否", "是", "", 5, ""},
}

// MenuImportTemplate builds the blank template with three example rows.
func MenuImportTemplate() ([]byte, error) {
	return buildTemplate(storeSheet("", nil, nil, nil, nil, nil))
}

// MenuTemplate builds the template for one store: its currency in the price
// header, its categories and stations on the help sheet, and with withMenu
// every current dish filled in, so the file can be edited and imported back.
func (a *App) MenuTemplate(ctx context.Context, branchID int64, withMenu bool) ([]byte, error) {
	m, err := a.AdminMenu(ctx, branchID)
	if err != nil {
		return nil, err
	}
	stationName := map[int64]string{}
	stations := []string{}
	for _, s := range m.Stations {
		stationName[s.ID] = s.Name
		if s.Active {
			stations = append(stations, s.Name)
		}
	}
	tpls, err := loadOptionTemplates(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	tplName := map[int64]string{}
	notes := []string{}
	for _, t := range tpls {
		if t.Purpose == PurposeItemNote {
			continue // every item has it
		}
		tplName[t.ID] = t.Name
		notes = append(notes, t.Name)
	}
	// a 平台价 column for each platform the store sells on (§6 of
	// docs/ORDER_TYPES_DESIGN.md): the hand-set price, blank for the price with the markup
	var extra []templateCol
	for _, p := range m.Platforms {
		extra = append(extra, templateCol{head: "平台价:" + p.Prefix, width: 12,
			note: "选填。这件商品在 " + p.Name + " 上的价格。不填就按店内价加价 " + strconv.FormatFloat(float64(p.Markup)/100, 'f', -1, 64) +
				"% 后取整；更新时填“无”改回自动算。"})
	}
	// 限量库存: how many are left of an item by the piece (docs/INVENTORY_DESIGN.md §6.4)
	limits := map[int64]int64{}
	lrows, err := a.DB.Query(ctx, `SELECT i.id, floor(COALESCE(sl.qty, 0) / 1000.0)::bigint FROM menu_items i
		JOIN menu_item_stock ms ON ms.item_id = i.id AND ms.mode = 'count'
		LEFT JOIN stock_levels sl ON sl.stock_item_id = ms.stock_item_id AND sl.branch_id = i.branch_id
		WHERE i.branch_id=$1`, branchID)
	if err != nil {
		return nil, err
	}
	for lrows.Next() {
		var id, n int64
		if err := lrows.Scan(&id, &n); err != nil {
			lrows.Close()
			return nil, err
		}
		limits[id] = n
	}
	lrows.Close()
	cats := []string{}
	var rows [][]any
	yn := func(b bool) string {
		if b {
			return "是"
		}
		return "否"
	}
	for _, c := range m.Categories {
		cats = append(cats, c.Name)
		if !withMenu {
			continue
		}
		for _, it := range c.Items {
			station, stock := "", any("")
			if it.StationID != nil {
				station = stationName[*it.StationID]
			}
			if n, ok := limits[it.ID]; ok {
				stock = n
			}
			price, _ := strconv.ParseFloat(majorText(it.Price), 64)
			names := []string{}
			for _, id := range it.TemplateIDs {
				names = append(names, tplName[id])
			}
			row := []any{c.Name, it.Name, price, it.NameEn, it.Description, formatSpecs(it.Groups),
				it.ImageURL, strings.Join(it.Photos, "\n"), it.Details, yn(it.Published), yn(it.DineInAvailable),
				yn(it.DeliveryAvailable), yn(it.PickupAvailable), yn(it.NeedsPrep), station, stock, strings.Join(names, "，")}
			for _, p := range m.Platforms {
				if v, ok := it.PlatformPrices[p.ID]; ok {
					pp, _ := strconv.ParseFloat(majorText(v), 64)
					row = append(row, pp)
				} else {
					row = append(row, "")
				}
			}
			rows = append(rows, row)
		}
	}
	if withMenu && rows == nil {
		rows = [][]any{}
	}
	return buildTemplate(storeSheet(m.Branch.Currency, rows, cats, stations, notes, extra))
}

// sheetSpec is what a goods sheet holds: its columns, its rows (nil: the
// examples), the 怎么用 part of the help sheet and the lists of names it ends
// with. A store's sheet and the head office's (hq_import.go) differ only here.
type sheetSpec struct {
	cols     []templateCol
	rows     [][]any
	examples [][]any
	help     [][]any // first cell of a line in titles is shown bold
	titles   []string
	lists    []sheetList
}

type sheetList struct {
	title string
	names []string
}

// storeSheet is a store's goods sheet.
func storeSheet(currency string, rows [][]any, cats, stations, notes []string, extra []templateCol) sheetSpec {
	return sheetSpec{cols: append(templateCols(currency), extra...), rows: rows, examples: templateExamples,
		help: [][]any{
			{"怎么用"},
			{"1. 在“商品”表里一行填一个商品，第一行表头不要改。带 * 的列必填，其余可以留空。"},
			{"2. 保存后回到商品页点“导入 Excel”上传。系统先给出预览，有错的行会标出原因，确认后才会写入。"},
			{"3. 同一分类里商品名相同就更新这个商品，留空的格子保持原样；否则新建。新商品默认不上架，上架列填“是”会直接上架。"},
			{"4. 想批量改价或改图：先点“导出现有商品”，改完再导入。"},
			{""},
		},
		titles: []string{"怎么用"},
		lists:  []sheetList{{"店里现有的分类", cats}, {"店里的工作台", stations}, {"店里现有的选项模板", notes}}}
}

// specHelp is how the 规格 cell and the pictures are written, in every sheet.
var specHelp = [][]any{
	{"规格怎么写"},
	{"一行一组：组名：选项，选项+加价。例如："},
	{"辣度：不辣，小辣，大辣", "必选一项（默认）"},
	{"饮料[可选]：可乐+20，雪碧+20", "最多选一项，可以不选"},
	{"加料[多选]：加蛋+10，芝士+15", "随便选几项，可以不选"},
	{"小菜[选1-3]：泡菜，海带，豆芽", "至少选 1 项，最多 3 项"},
	{"多组用换行（Alt+Enter）或分号隔开。更新时填“无”会清空规格，留空保持原样。"},
	{""},
	{"图片"},
	{"填图片网址（https:// 开头），例如 https://example.com/dish.jpg。更多图片最多 8 张，每行一个或用逗号隔开。"},
	{"图片也可以导入后在商品编辑里上传和裁剪。"},
	{""},
}

// buildTemplate writes the 商品 sheet (rows nil: the examples) and the
// 填写说明 sheet.
func buildTemplate(sp sheetSpec) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	const sheet, help = "商品", "填写说明"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	cols, rows := sp.cols, sp.rows
	if rows == nil {
		rows = sp.examples
	}
	head, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F3EAD8"}},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true}})
	need, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "9B1C1C"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F7DCD4"}},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true}})
	wrap, _ := f.NewStyle(&excelize.Style{Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}})
	last := len(rows) + 1
	if last < 200 {
		last = 200
	}
	for i, c := range cols {
		name, _ := excelize.ColumnNumberToName(i + 1)
		h := c.head
		style := head
		if c.required {
			h += " *"
			style = need
		}
		cell := name + "1"
		if err := f.SetCellValue(sheet, cell, h); err != nil {
			return nil, err
		}
		_ = f.SetCellStyle(sheet, cell, cell, style)
		_ = f.SetColWidth(sheet, name, name, c.width)
		_ = f.SetCellStyle(sheet, name+"2", fmt.Sprintf("%s%d", name, last), wrap)
		_ = f.AddComment(sheet, excelize.Comment{Cell: cell, Author: "说明", Paragraph: []excelize.RichTextRun{{Text: c.note}}})
		if c.yesNo {
			dv := excelize.NewDataValidation(true)
			dv.Sqref = fmt.Sprintf("%s2:%s%d", name, name, last)
			_ = dv.SetDropList([]string{"是", "否"})
			_ = f.AddDataValidation(sheet, dv)
		}
	}
	_ = f.SetRowHeight(sheet, 1, 30)
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		r := r
		if err := f.SetSheetRow(sheet, cell, &r); err != nil {
			return nil, err
		}
	}
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, XSplit: 2, TopLeftCell: "C2", ActivePane: "bottomRight"})

	// the help sheet
	if _, err := f.NewSheet(help); err != nil {
		return nil, err
	}
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 12}})
	lines := append(append(append([][]any{}, sp.help...), specHelp...), []any{"各列说明"})
	for _, c := range cols {
		h := c.head
		if c.required {
			h += " *"
		}
		lines = append(lines, []any{h, c.note})
	}
	titles := map[string]bool{"规格怎么写": true, "图片": true, "各列说明": true}
	for _, t := range sp.titles {
		titles[t] = true
	}
	for _, l := range sp.lists {
		if len(l.names) > 0 {
			lines = append(lines, []any{""}, []any{l.title}, []any{strings.Join(l.names, "、")})
			titles[l.title] = true
		}
	}
	for i, l := range lines {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		l := l
		if err := f.SetSheetRow(help, cell, &l); err != nil {
			return nil, err
		}
		if s, ok := l[0].(string); ok && titles[s] {
			_ = f.SetCellStyle(help, cell, cell, bold)
		}
	}
	_ = f.SetColWidth(help, "A", "A", 46)
	_ = f.SetColWidth(help, "B", "B", 80)
	f.SetActiveSheet(0)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
