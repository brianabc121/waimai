package app

import (
	"context"
	"embed"
	"fmt"
	"log"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
)

// The stickers the system ships (docs/STICKER_DESIGN.md §16, Q16): the 24
// of the pack "河马小胖", drawn for this system. The files are made from the
// mock-ups by docs/mockups/sticker-prototype/render.cjs. They are added once, the
// first time a panel is opened; the platform may then rename them, change
// their tags, switch them or the pack off, but not delete the pack.

//go:embed assets/stickers/hippo/*.webp
var hippoFiles embed.FS

type builtinSticker struct {
	name   string
	tags   []string
	emojis []string
}

var hippoStickers = []builtinSticker{
	{"好的", []string{"好", "好嘞", "ok"}, []string{"👌"}},
	{"谢谢", []string{"感谢", "多谢", "thanks"}, []string{"🙏"}},
	{"收到", []string{"明白", "ok", "好的"}, []string{"✅"}},
	{"稍等", []string{"等一下", "等等", "wait"}, []string{"⏰"}},
	{"马上到", []string{"快到了", "在路上", "配送中"}, []string{"🛵"}},
	{"辛苦了", []string{"感谢", "谢谢"}, []string{"💗"}},
	{"抱歉", []string{"对不起", "不好意思", "sorry"}, []string{"🙇"}},
	{"好吃", []string{"美味", "好香", "yummy"}, []string{"😋"}},
	{"催一下", []string{"催单", "快点", "hurry"}, []string{"❗"}},
	{"赞", []string{"棒", "厉害", "好评"}, []string{"👍"}},
	{"比心", []string{"爱你", "love"}, []string{"❤️"}},
	{"在吗", []string{"你好", "在不在", "hello"}, []string{"👀"}},
	{"早上好", []string{"早安", "早", "morning"}, []string{"☀️"}},
	{"晚安", []string{"睡觉", "goodnight"}, []string{"🌙"}},
	{"加油", []string{"冲", "努力", "fighting"}, []string{"💪"}},
	{"开心", []string{"高兴", "哈哈", "happy"}, []string{"😄"}},
	{"呜呜", []string{"哭", "难过", "伤心"}, []string{"😢"}},
	{"啊？", []string{"什么", "疑问", "啥"}, []string{"❓"}},
	{"拜拜", []string{"再见", "bye"}, []string{"👋"}},
	{"欢迎光临", []string{"欢迎", "welcome"}, []string{"🎉"}},
	{"已送达", []string{"送到了", "到了", "送达"}, []string{"📦"}},
	{"没问题", []string{"可以", "好的", "ok"}, []string{"🆗"}},
	{"饿了", []string{"饿", "干饭", "hungry"}, []string{"🍜"}},
	{"好评", []string{"五星", "满意", "好评五星"}, []string{"⭐"}},
}

// builtinStickersDone: this process has seen the pack in the database.
var builtinStickersDone atomic.Bool

// ensureBuiltinStickers adds the pack the system ships when it is not there.
// A failure is logged: the panel opens without it and the next one tries again.
func (a *App) ensureBuiltinStickers(ctx context.Context) {
	if builtinStickersDone.Load() {
		return
	}
	if err := a.EnsureBuiltinStickers(ctx); err != nil {
		log.Printf("stickers: the built-in pack: %v", err)
		return
	}
	builtinStickersDone.Store(true)
}

// EnsureBuiltinStickers adds the pack "河马小胖" and its 24 stickers, once.
func (a *App) EnsureBuiltinStickers(ctx context.Context) error {
	var have bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sticker_packs WHERE builtin = 'hippo')`).Scan(&have); err != nil {
		return err
	}
	if have {
		return nil
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var pack int64
		err := tx.QueryRow(ctx, `INSERT INTO sticker_packs (name, builtin, sort) VALUES ('河马小胖', 'hippo', 0)
			ON CONFLICT (builtin) DO NOTHING RETURNING id`).Scan(&pack)
		if isNoRows(err) {
			return nil // added by another at the same time
		}
		if err != nil {
			return err
		}
		var first int64
		for i, s := range hippoStickers {
			data, err := hippoFiles.ReadFile(fmt.Sprintf("assets/stickers/hippo/%02d.webp", i+1))
			if err != nil {
				return err
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO stickers (kind, pack_id, builtin, name, tags, emojis, status, sort, width, height, frames,
					orig_name, orig_mime, orig_size)
				VALUES ('static', $1, $2, $3, $4, $5, 'on', $6, $7, $7, 1, $8, 'image/webp', $9) RETURNING id`,
				pack, fmt.Sprintf("hippo:%d", i+1), s.name, s.tags, s.emojis, i+1, stickerStaticSide,
				fmt.Sprintf("hippo-%02d.webp", i+1), len(data)).Scan(&id); err != nil {
				return err
			}
			if first == 0 {
				first = id
			}
			files := []stickerFile{{Role: "send", Mime: "image/webp", Data: data, W: stickerStaticSide, H: stickerStaticSide, Ext: ".webp"}}
			if err := a.keepStickerFiles(ctx, tx, id, files, nil, "", UploadActor{Type: "system"}); err != nil {
				return err
			}
			if err := rebuildStickerTerms(ctx, tx, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE sticker_packs SET icon_id = $2 WHERE id = $1`, pack, first); err != nil {
			return err
		}
		if err := stickersChanged(ctx, tx); err != nil {
			return err
		}
		// the names in the other languages (platform_translate.go)
		return a.queueStickerTranslations(ctx, tx)
	})
}
