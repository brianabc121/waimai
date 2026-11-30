package app_test

import (
	"bytes"
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/xlsx"
)

func sheetOf(t *testing.T, rows ...[]any) []byte {
	t.Helper()
	var b bytes.Buffer
	noErr(t, xlsx.Write(&b, xlsx.Sheet{Name: "素材", Rows: rows}))
	return b.Bytes()
}

// The sheet that comes with an upload, its template, and the list as a
// sheet (docs/STICKER_DESIGN.md §9.1, §9.2).
func TestStickerSheet(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	suffix := strconv.FormatInt(nextSeed()%100000, 10)
	cat, err := a.AdminSaveStickerCat(ctx, admin, 0, app.StickerGroupInput{Name: "表格分类" + suffix})
	noErr(t, err)
	pack, err := a.AdminSaveStickerPack(ctx, admin, 0, app.StickerGroupInput{Name: "表格表情组" + suffix})
	noErr(t, err)
	other, err := a.AdminSaveStickerPack(ctx, admin, 0, app.StickerGroupInput{Name: "另一组" + suffix})
	noErr(t, err)

	// the template: a row for each file to be uploaded, the name it would get; the categories on the second tab
	rows, help, err := a.StickerSheetTemplate(ctx, "gif", []string{"thanks.gif", "dir/谢谢老板.GIF"}, false)
	noErr(t, err)
	if len(rows) != 3 || rows[0][0] != "文件名" || rows[0][4] != "分类" || rows[1][0] != "thanks.gif" || rows[1][1] != "thanks" || rows[2][1] != "谢谢老板" {
		t.Fatalf("template rows: %v", rows)
	}
	if !slices.ContainsFunc(help, func(r []any) bool { return len(r) > 0 && r[0] == "表格分类"+suffix }) {
		t.Fatalf("template help: %v", help)
	}
	rows, _, err = a.StickerSheetTemplate(ctx, "static", nil, true)
	noErr(t, err)
	if len(rows) != 3 || rows[0][0] != "File" || rows[0][4] != "Pack" {
		t.Fatalf("English template with examples: %v", rows)
	}

	// a sheet of GIFs: a category by its name (any case), several words in a cell, what is wrong said on its row
	gif := sheetOf(t,
		[]any{"文件名", "名字", "意思（可不填）", "标签", "分类"},
		[]any{"thanks.gif", "谢谢老板", "谢谢", "感谢、多谢,thank you", "表格分类" + suffix},
		[]any{nil, "备注行", nil, nil, nil},
		[]any{"THANKS", "重复的", nil, nil, nil},
		[]any{"long.gif", strings.Repeat("长", 31), nil, nil, "没有的分类" + suffix},
		[]any{"tags.gif", nil, nil, strings.Repeat("标", 21), nil})
	sh, err := a.ReadStickerSheet(ctx, "gif", gif)
	noErr(t, err)
	if len(sh.Rows) != 4 {
		t.Fatalf("rows: %+v", sh.Rows)
	}
	r := sh.Rows[0]
	if r.Line != 2 || r.File != "thanks.gif" || r.Name != "谢谢老板" || r.Meaning != "谢谢" || !slices.Equal(r.Tags, []string{"感谢", "多谢", "thank you"}) ||
		!slices.Equal(r.CatIDs, []int64{cat}) || len(r.Problems) != 0 {
		t.Fatalf("first row: %+v", r)
	}
	if r := sh.Rows[1]; r.Line != 4 || len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "第 2 行") {
		t.Fatalf("the same file again: %+v", r)
	}
	if r := sh.Rows[2]; r.Name != "" || len(r.CatIDs) != 0 || len(r.Problems) != 2 {
		t.Fatalf("a long name and no such category: %+v", r)
	}
	if r := sh.Rows[3]; len(r.Tags) != 0 || len(r.Problems) != 1 {
		t.Fatalf("a long tag: %+v", r)
	}

	// a sheet of stickers: one pack, by its name
	st, err := a.ReadStickerSheet(ctx, "static", sheetOf(t,
		[]any{"file", "name", "tags", "pack"},
		[]any{"ok.png", "好的", "收到", "表格表情组" + suffix},
		[]any{"two.png", nil, nil, "表格表情组" + suffix + "、另一组" + suffix}))
	noErr(t, err)
	if st.Rows[0].PackID != pack || st.Rows[0].Name != "好的" || len(st.Rows[0].Problems) != 0 {
		t.Fatalf("sticker row: %+v", st.Rows[0])
	}
	if st.Rows[1].PackID != pack || len(st.Rows[1].Problems) != 1 || other == 0 {
		t.Fatalf("two packs: %+v", st.Rows[1])
	}

	// not a sheet, no 文件名
	_, err = a.ReadStickerSheet(ctx, "gif", []byte("name,tags\n"))
	wantCode(t, err, "VALIDATION")
	_, err = a.ReadStickerSheet(ctx, "gif", sheetOf(t, []any{"名字", "标签"}, []any{"a", "b"}))
	wantCode(t, err, "VALIDATION")

	// the list as a sheet, with its filters
	g := addSticker(t, "gif", "表格导出"+suffix, []string{"导出"}, cat)
	out, err := a.AdminStickersSheet(ctx, app.StickerAdminFilter{Kind: "gif", Q: "表格导出" + suffix, Status: "all"}, false)
	noErr(t, err)
	if len(out) != 2 || out[0][0] != "编号" || out[1][0] != g.ID || out[1][2] != g.Name || out[1][4] != "导出" || out[1][5] != "表格分类"+suffix || out[1][6] != "上架" {
		t.Fatalf("export: %v", out)
	}
}

// A model's suggestion for a new sticker (Q18): off until the platform
// turns it on; through the model that reads pictures; put down in the token
// usage against the sticker; only categories there are.
func TestStickerSuggest(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	suffix := strconv.FormatInt(nextSeed()%100000, 10)
	// at least one category to choose from
	_, err := a.AdminSaveStickerCat(ctx, admin, 0, app.StickerGroupInput{Name: "AI建议" + suffix})
	noErr(t, err)
	g := addSticker(t, "gif", "IMG"+suffix, nil)
	bad := addSticker(t, "static", "fail"+suffix, nil)

	_, err = a.AdminSuggestSticker(ctx, admin, g.ID)
	wantCode(t, err, "STICKER_AI_OFF")
	on, off := true, false
	noErr(t, a.AdminSetStickerSettings(ctx, admin, app.StickerSettingsInput{AISuggest: &on}))
	t.Cleanup(func() { _ = a.AdminSetStickerSettings(ctx, admin, app.StickerSettingsInput{AISuggest: &off}) })
	if s, err := a.StickerAIState(ctx); err != nil || !s.On {
		t.Fatalf("state: %+v %v", s, err)
	}
	// no model reads pictures here
	_, err = a.AdminSuggestSticker(ctx, admin, g.ID)
	wantCode(t, err, "STICKER_AI_NONE")

	stub := settingsApp(t, config.Config{MenuVisionModel: "stub"})
	if s, err := stub.StickerAIState(ctx); err != nil || !s.On || !s.Ready {
		t.Fatalf("stub state: %+v %v", s, err)
	}
	sg, err := stub.AdminSuggestSticker(ctx, admin, g.ID)
	noErr(t, err)
	if sg.Name != "好的收到" || sg.Meaning != "好的" || slices.Contains(sg.Tags, sg.Name) || len(sg.Tags) == 0 || sg.Model != "stub" {
		t.Fatalf("suggestion: %+v", sg)
	}
	// the stand-in names the first category and one that is not there: only the first is kept
	var first int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM sticker_categories ORDER BY sort, id LIMIT 1`).Scan(&first))
	if !slices.Equal(sg.CatIDs, []int64{first}) {
		t.Fatalf("categories: %v, want %d", sg.CatIDs, first)
	}
	// nothing was changed
	again, err := a.AdminStickerByID(ctx, g.ID)
	noErr(t, err)
	if again.Name != g.Name || len(again.Cats) != 0 {
		t.Fatalf("the sticker changed: %+v", again)
	}
	// put down against the sticker and the admin
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE feature = 'sticker_suggest' AND ref_kind = 'sticker' AND ref_id = $1
		AND actor_kind = 'admin' AND actor_id = $2`, g.ID, admin.ID).Scan(&n))
	if n != 1 {
		t.Fatalf("calls put down: %d", n)
	}
	// a sticker, no categories; a failure says so
	sg, err = stub.AdminSuggestSticker(ctx, admin, hippo(t, "谢谢"))
	noErr(t, err)
	if len(sg.CatIDs) != 0 {
		t.Fatalf("a sticker's categories: %v", sg.CatIDs)
	}
	_, err = stub.AdminSuggestSticker(ctx, admin, bad.ID)
	wantCode(t, err, "STICKER_AI_FAILED")
	_, err = stub.AdminSuggestSticker(ctx, admin, 1<<40)
	wantCode(t, err, "NOT_FOUND")
}
