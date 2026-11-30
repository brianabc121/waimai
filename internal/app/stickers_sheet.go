package app

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// The Excel sheet that may come with a batch upload, its template, and the
// export of the list (docs/STICKER_DESIGN.md §9.1, §9.2): a row per file,
// found by the file's name, fills in its name, meaning, tags and categories
// (a GIF) or pack (a sticker). The sheet changes nothing by itself: the page
// fills the rows of the upload from it and the admin uploads them.

const (
	stickerSheetMaxRows   = 1000
	stickerSheetMaxExport = 20000
)

// stickerSheetCols are the headers the sheet may have, Chinese or English,
// compared as normHeader compares them.
var stickerSheetCols = map[string][]string{
	"file":    {"文件名", "文件", "file", "filename"},
	"name":    {"名字", "名称", "name"},
	"meaning": {"意思", "含义", "meaning"},
	"tags":    {"标签", "tags"},
	"group":   {"分类", "表情组", "category", "categories", "pack"},
}

// StickerSheetRow is one row of the sheet: what to fill in for the file of
// that name. Problems are said in Chinese and English, "中文 / English".
type StickerSheetRow struct {
	Line     int      `json:"line"`
	File     string   `json:"file"`
	Name     string   `json:"name,omitempty"`
	Meaning  string   `json:"meaning,omitempty"`
	Tags     []string `json:"tags"`
	CatIDs   []int64  `json:"cats"`
	PackID   int64    `json:"pack_id,omitempty"`
	Problems []string `json:"problems"`
}

// StickerSheet is what was read of a sheet.
type StickerSheet struct {
	Kind string            `json:"kind"`
	Rows []StickerSheetRow `json:"rows"`
}

// splitStickerWords reads a cell of several words: commas, 、, semicolons
// or line breaks between them.
func splitStickerWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(",，、;；\n\r|", r) })
}

// stickerGroupNames are the GIF categories (kind gif) or the sticker packs:
// their numbers by their names lower-cased, their names in their order, and
// their names by their numbers.
func stickerGroupNames(ctx context.Context, q Querier, kind string) (map[string]int64, []string, map[int64]string, error) {
	table := "sticker_categories"
	if kind == "static" {
		table = "sticker_packs"
	}
	rows, err := q.Query(ctx, `SELECT id, name FROM `+table+` ORDER BY sort, id`)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	ids, names, byID := map[string]int64{}, []string{}, map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, nil, nil, err
		}
		byID[id] = name
		k := strings.ToLower(strings.TrimSpace(name))
		if _, ok := ids[k]; !ok {
			ids[k] = id
			names = append(names, name)
		}
	}
	return ids, names, byID, rows.Err()
}

// ReadStickerSheet reads the sheet that came with an upload of GIFs or
// stickers. A file that is no sheet, or one without the 文件名 column, is
// refused; what is wrong with a row is said on the row.
func (a *App) ReadStickerSheet(ctx context.Context, kind string, content []byte) (*StickerSheet, error) {
	if kind != "static" && kind != "gif" {
		return nil, ErrValidation("kind must be static or gif")
	}
	f, err := excelize.OpenReader(bytes.NewReader(content), excelize.Options{RawCellValue: true, UnzipSizeLimit: 32 << 20, UnzipXMLSizeLimit: 16 << 20})
	if err != nil {
		return nil, ErrValidation("the file could not be read as a spreadsheet")
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, ErrValidation("the workbook has no sheets")
	}
	it, err := f.Rows(sheets[0])
	if err != nil {
		return nil, ErrValidation("the first sheet could not be read")
	}
	defer it.Close()
	groups, _, _, err := stickerGroupNames(ctx, a.DB, kind)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for key, list := range stickerSheetCols {
		for _, n := range list {
			names[normHeader(n)] = key
		}
	}
	col := map[string]int{}
	out := &StickerSheet{Kind: kind, Rows: []StickerSheetRow{}}
	seen := map[string]int{}
	line, header := 0, false
	for it.Next() {
		line++
		cells, err := it.Columns()
		if err != nil {
			return nil, ErrValidation(fmt.Sprintf("row %d could not be read", line))
		}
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
				}
			}
			if _, ok := col["file"]; !ok {
				return nil, ErrValidation("the first row must have the column 文件名 (file)")
			}
			header = true
			continue
		}
		get := func(key string) string {
			i, ok := col[key]
			if !ok || i >= len(cells) {
				return ""
			}
			return cells[i]
		}
		file := get("file")
		if file == "" {
			continue // a row of notes
		}
		if len(out.Rows) >= stickerSheetMaxRows {
			return nil, ErrValidation(fmt.Sprintf("the sheet has more than %d rows", stickerSheetMaxRows))
		}
		r := StickerSheetRow{Line: line, File: file, Tags: []string{}, CatIDs: []int64{}, Problems: []string{}}
		bad := func(zh, en string) { r.Problems = append(r.Problems, zh+" / "+en) }
		key := strings.ToLower(stickerNameOfFile(file))
		if first, dup := seen[key]; dup {
			bad(fmt.Sprintf("和第 %d 行的文件名重复", first), fmt.Sprintf("the same file as row %d", first))
		} else {
			seen[key] = line
		}
		if n := get("name"); n != "" {
			if utf8.RuneCountInString(n) > stickerNameMax {
				bad("名字最多 30 个字", "the name is 30 characters at most")
			} else {
				r.Name = n
			}
		}
		if m := get("meaning"); m != "" {
			if utf8.RuneCountInString(m) > stickerNameMax {
				bad("意思最多 30 个字", "the meaning is 30 characters at most")
			} else {
				r.Meaning = m
			}
		}
		if tags, err := cleanStickerWords(splitStickerWords(get("tags")), stickerTagsMax, stickerTagMax); err != nil {
			bad(fmt.Sprintf("标签最多 %d 个，每个最多 %d 个字", stickerTagsMax, stickerTagMax),
				fmt.Sprintf("%d tags at most, %d characters each", stickerTagsMax, stickerTagMax))
		} else {
			r.Tags = tags
		}
		for _, g := range splitStickerWords(get("group")) {
			g = strings.TrimSpace(g)
			if g == "" {
				continue
			}
			id, ok := groups[strings.ToLower(g)]
			switch {
			case !ok && kind == "gif":
				bad("没有这个分类："+g, "no category "+g)
			case !ok:
				bad("没有这个表情组："+g, "no pack "+g)
			case kind == "static" && r.PackID != 0 && r.PackID != id:
				bad("一个表情只能放在一个表情组", "a sticker is in one pack only")
			case kind == "static":
				r.PackID = id
			default:
				if len(r.CatIDs) < stickerFiltersMax && !containsID(r.CatIDs, id) {
					r.CatIDs = append(r.CatIDs, id)
				}
			}
		}
		out.Rows = append(out.Rows, r)
	}
	if err := it.Error(); err != nil {
		return nil, ErrValidation("the sheet could not be read")
	}
	if !header {
		return nil, ErrValidation("the sheet is empty")
	}
	return out, nil
}

// StickerSheetTemplate is the sheet to fill in: the files to be uploaded,
// when they are named, each on its row with the name it would get; or two
// examples. The second tab says how to fill it in and names the categories
// (or packs) there are.
func (a *App) StickerSheetTemplate(ctx context.Context, kind string, files []string, en bool) ([][]any, [][]any, error) {
	if kind != "static" && kind != "gif" {
		return nil, nil, ErrValidation("kind must be static or gif")
	}
	w := func(zh, e string) string {
		if en {
			return e
		}
		return zh
	}
	group := w("分类", "Categories")
	if kind == "static" {
		group = w("表情组", "Pack")
	}
	rows := [][]any{{w("文件名", "File"), w("名字", "Name"), w("意思", "Meaning"), w("标签", "Tags"), group}}
	_, groups, _, err := stickerGroupNames(ctx, a.DB, kind)
	if err != nil {
		return nil, nil, err
	}
	if len(files) > stickerSheetMaxRows {
		files = files[:stickerSheetMaxRows]
	}
	for _, f := range files {
		if f = strings.TrimSpace(f); f != "" {
			rows = append(rows, []any{f, stickerNameOfFile(f), nil, nil, nil})
		}
	}
	if len(files) == 0 {
		ex := ""
		if len(groups) > 0 {
			ex = groups[0]
		}
		rows = append(rows,
			[]any{"thanks.gif", w("谢谢老板", "Thanks boss"), w("谢谢", "Thank you"), w("谢谢、感谢、多谢", "thanks, thank you"), ex},
			[]any{"ok.png", w("好的", "OK"), nil, w("好的、收到、OK", "ok, got it"), nil})
	}
	help := [][]any{{w("怎么填", "How to fill it in")},
		{w("一行一个文件，“文件名”要和上传的文件一样（带不带后缀都行）。", "One row a file. The file name must be the one uploaded, with or without its extension.")},
		{w("名字不填就用文件名；意思不填就和名字一样；名字和意思最多 30 个字。", "No name: the file's name. No meaning: the name. Both 30 characters at most.")},
		{w("标签用逗号或顿号分开，最多 20 个，每个最多 20 个字。", "Tags apart by commas, 20 at most, 20 characters each.")},
		{w("这里填了的会代替上传框里“统一设置”的那一项；没填的照“统一设置”。", "What is filled in here replaces that setting for all files; what is left empty follows it.")},
		{nil}}
	if kind == "gif" {
		help = append(help, []any{w("分类可以填几个，用逗号分开，只能用下面已有的：", "Several categories apart by commas, from these only:")})
	} else {
		help = append(help, []any{w("表情组只能填一个，只能用下面已有的：", "One pack, from these only:")})
	}
	for _, g := range groups {
		help = append(help, []any{g})
	}
	return rows, help, nil
}

// AdminStickersSheet is the platform's list as a sheet (§9.1): the same
// filters, every page.
func (a *App) AdminStickersSheet(ctx context.Context, f StickerAdminFilter, en bool) ([][]any, error) {
	f.All, f.Page = true, 1
	list, err := a.AdminStickers(ctx, f)
	if err != nil {
		return nil, err
	}
	w := func(zh, e string) string {
		if en {
			return e
		}
		return zh
	}
	_, _, nameOf, err := stickerGroupNames(ctx, a.DB, f.Kind)
	if err != nil {
		return nil, err
	}
	state := map[string][2]string{"draft": {"草稿", "Draft"}, "on": {"上架", "On"}, "scheduled": {"定时", "Scheduled"},
		"ended": {"已过期", "Ended"}, "off": {"下架", "Off"}, "deleted": {"已删除", "Deleted"}}
	who := map[string][2]string{"default": {"默认", "Default"}, "yes": {"能", "Yes"}, "no": {"不能", "No"},
		"member": {"只限会员", "Members only"}, "all": {"所有商家", "All stores"}}
	pick := func(m map[string][2]string, k string) string {
		v, ok := m[k]
		if !ok {
			return k
		}
		return w(v[0], v[1])
	}
	loc, _ := time.LoadLocation(usageTZ(f.TZ))
	group := w("分类", "Categories")
	if f.Kind == "static" {
		group = w("表情组", "Pack")
	}
	rows := [][]any{{w("编号", "ID"), w("文件名", "File"), w("名字", "Name"), w("意思", "Meaning"), w("标签", "Tags"), group,
		w("状态", "Status"), w("顾客能发", "Customers"), w("商家", "Stores"), w("近 7 天发送", "Sent, 7 days"),
		w("其中顾客", "By customers"), w("其中商家", "By stores"), w("一共发送", "Sent in all"), w("上传时间", "Uploaded")}}
	for _, s := range list.Items {
		var groups []string
		if s.PackID != nil {
			groups = append(groups, nameOf[*s.PackID])
		}
		for _, c := range s.Cats {
			groups = append(groups, nameOf[c])
		}
		rows = append(rows, []any{s.ID, s.OrigName, s.Name, s.Meaning, strings.Join(s.Tags, "、"), strings.Join(groups, "、"),
			pick(state, s.State), pick(who, s.CustomerSend), pick(who, s.StoreSend), s.Sent7, s.Sent7Cust, s.Sent7Store, s.SentAll,
			s.CreatedAt.In(loc).Format("2006-01-02 15:04")})
	}
	return rows, nil
}
