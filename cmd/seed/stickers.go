package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"

	"github.com/brianabc121/waimai/internal/app"
)

// The demo GIFs (assets/stickers, drawn by docs/mockups/sticker-prototype/render.cjs):
// the categories of each and its search words.
var demoGIFs = map[string]struct {
	cats []string
	tags []string
}{
	"谢谢老板":  {[]string{"感谢"}, []string{"谢谢", "感谢"}},
	"催单中":   {[]string{"催单"}, []string{"催单", "快点"}},
	"马上就到":  {[]string{"催单"}, []string{"马上", "快到了"}},
	"干饭啦":   {[]string{"吃饭"}, []string{"吃饭", "干饭"}},
	"收到收到":  {[]string{"问候"}, []string{"收到", "好的"}},
	"等等我":   {[]string{"催单"}, []string{"稍等", "等等"}},
	"开心到飞起": {[]string{"开心"}, []string{"开心", "高兴"}},
	"抱抱":    {[]string{"开心"}, []string{"抱抱"}},
	"对不起嘛":  {[]string{"问候"}, []string{"对不起", "抱歉"}},
	"好评五星":  {[]string{"感谢"}, []string{"好评", "五星"}},
	"饿饿":    {[]string{"吃饭"}, []string{"饿了", "饿"}},
	"晚安啦":   {[]string{"问候"}, []string{"晚安"}},
	"冲鸭":    {[]string{"开心"}, []string{"加油", "冲"}},
	"在吗在吗":  {[]string{"问候"}, []string{"在吗", "你好"}},
	"比心心":   {[]string{"感谢", "开心"}, []string{"比心", "爱你"}},
	"圣诞快乐":  {[]string{"节日"}, []string{"圣诞", "圣诞节"}},
	"吃饱了":   {[]string{"吃饭"}, []string{"吃饱", "好吃"}},
	"快了快了":  {[]string{"催单"}, []string{"快了", "马上"}},
	"别催啦":   {[]string{"催单"}, []string{"别催", "催单"}},
	"好香":    {[]string{"吃饭"}, []string{"好香", "好吃"}},
	"新年快乐":  {[]string{"节日"}, []string{"新年", "过年"}},
	"到啦":    {[]string{"催单"}, []string{"到了", "送达"}},
}

// The GIF categories, in panel order, with the tag chips of each.
var demoCats = []struct {
	name    string
	filters []string
}{
	{"问候", []string{"你好", "收到", "晚安"}},
	{"感谢", []string{"谢谢", "好评"}},
	{"催单", []string{"催单", "快了", "别催"}},
	{"吃饭", []string{"好吃", "饿了"}},
	{"开心", nil},
	{"节日", nil},
}

// seedStickers fills the sticker panel of the demo: the built-in pack, the
// demo GIFs in a few categories, and a store membership for makati so that
// its staff can send GIFs (bgc has none, to show the lock). GIFs are made with
// ffmpeg; without it they are skipped and the rest goes on. The GIFs come
// back when seed runs again after the platform deleted all of them.
func seedStickers(ctx context.Context, a *app.App) {
	must(a.EnsureBuiltinStickers(ctx))
	var adminID int64
	must(a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username='admin'`).Scan(&adminID))
	actor := app.AdminActor{ID: adminID, IP: "127.0.0.1"}
	seedGIFs(ctx, a, actor)

	var bid int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM branches WHERE slug='makati' AND deleted_at IS NULL`).Scan(&bid); err != nil {
		return
	}
	had, err := a.AdminMembershipRecords(ctx, bid)
	must(err)
	if len(had) == 0 {
		_, err := a.AdminOpenMembership(ctx, actor, app.MembershipOpen{BranchIDs: []int64{bid}, Kind: "gift", Months: 12, Note: "演示数据"})
		must(err)
	}
}

func seedGIFs(ctx context.Context, a *app.App, actor app.AdminActor) {
	var n int
	must(a.DB.QueryRow(ctx, `SELECT count(*) FROM stickers WHERE kind='gif' AND status <> 'deleted'`).Scan(&n))
	if n > 0 {
		return
	}
	cats := map[string]int64{}
	for _, c := range demoCats {
		var id int64
		err := a.DB.QueryRow(ctx, `SELECT id FROM sticker_categories WHERE name=$1`, c.name).Scan(&id)
		if err != nil {
			id, err = a.AdminSaveStickerCat(ctx, actor, 0, app.StickerGroupInput{Name: c.name, Filters: c.filters})
			must(err)
		}
		cats[c.name] = id
	}
	raw, err := assets.ReadFile("assets/stickers/list.json")
	must(err)
	var list []struct{ File, Name string }
	must(json.Unmarshal(raw, &list))
	added := 0
	for _, g := range list {
		body, err := assets.ReadFile("assets/stickers/" + g.File)
		must(err)
		in := app.StickerUpload{Kind: "gif", FileName: g.File, Name: g.Name, Status: "on", Tags: demoGIFs[g.Name].tags}
		for _, c := range demoGIFs[g.Name].cats {
			in.CatIDs = append(in.CatIDs, cats[c])
		}
		r, err := a.AdminUploadSticker(ctx, actor, in, body)
		var e *app.Error
		if errors.As(err, &e) && e.Code == "STICKER_NO_TOOLS" {
			log.Print("stickers: no ffmpeg here, the demo GIFs are skipped")
			return
		}
		must(err)
		if !r.OK {
			log.Printf("stickers: %s not added: %v", g.File, r.Problems)
			continue
		}
		added++
	}
	log.Printf("stickers: %d demo GIFs added", added)
}
