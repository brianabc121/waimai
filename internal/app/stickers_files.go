package app

import (
	"context"
	"math/bits"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// The files of a sticker (docs/STICKER_DESIGN.md §12): the media worker
// (internal/media, Q18 of docs/SECURITY_DESIGN.md) checks an upload and
// makes every file a sticker is shown with, with ffmpeg; this side keeps them.

const (
	StickerGIFMaxBytes    = media.GIFMaxBytes
	StickerStaticMaxBytes = media.StaticMaxBytes
	stickerStaticSide     = media.StaticSide
	stickerSendSide       = media.SendSide
	stickerSendMax        = media.SendMax
	// files that look alike within this many bits of 64 are pointed out
	stickerLikeBits = 6
	// stickerFilePath is the address of a file kept in the database
	stickerFilePath = "/api/v1/sticker-files/"
)

var errStickerTools = Err(http.StatusServiceUnavailable, "STICKER_NO_TOOLS", "this server has no ffmpeg to make stickers with")

// stickerFile is one file made of an upload; stickerMedia what the worker
// read of an upload, and the files made of it.
type (
	stickerFile  = media.StickerFile
	stickerMedia = media.StickerMedia
)

func fitSide(w, h, side int) (int, int) { return media.FitSide(w, h, side) }

// makeStickerMedia checks an upload and makes its files, in the media
// worker. kind is static or gif; stillMS the moment the still is taken at
// (gif). Problems are said in the back office's words, not returned as
// errors: a batch lists them next to each file.
func (a *App) makeStickerMedia(ctx context.Context, kind string, in []byte, stillMS int) (*stickerMedia, error) {
	m, err := a.media.Sticker(ctx, kind, in, stillMS)
	if err != nil {
		if e := media.AsError(err); e != nil && e.Code == media.CodeNoTools {
			return nil, errStickerTools
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, wrap("sticker files", err)
	}
	return m, nil
}

// likeness of two perceptual hashes, 0 to 100.
func likeness(a, b uint64) int {
	return (64 - bits.OnesCount64(a^b)) * 100 / 64
}

// ---- keeping the files ----

// keepStickerFiles stores a sticker's files: in the public bucket of the
// object store when there is one, else in the database. Files the sticker
// had are replaced; the clean-up takes them away.
func (a *App) keepStickerFiles(ctx context.Context, tx pgx.Tx, stickerID int64, files []stickerFile, orig []byte, origMime string, by UploadActor) error {
	store := a.uploadStore()
	for _, f := range files {
		token := newUploadToken()
		var data []byte
		var object *string
		if store != nil {
			o, err := a.putStickerObject(ctx, store, "sticker", by, f.Mime, f.Data)
			if err != nil {
				return err
			}
			object = &o
		} else {
			data = f.Data
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sticker_files (sticker_id, role, token, mime, size, width, height, data, object)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (sticker_id, role) DO UPDATE SET token=EXCLUDED.token, mime=EXCLUDED.mime, size=EXCLUDED.size,
				width=EXCLUDED.width, height=EXCLUDED.height, data=EXCLUDED.data, object=EXCLUDED.object, created_at=now()`,
			stickerID, f.Role, token+f.Ext, f.Mime, len(f.Data), f.W, f.H, data, object); err != nil {
			return err
		}
	}
	if orig == nil {
		return nil
	}
	var data []byte
	var object *string
	if store != nil {
		o, err := a.putStickerObject(ctx, store, "sticker_orig", by, origMime, orig)
		if err != nil {
			return err
		}
		object = &o
	} else {
		data = orig
	}
	_, err := tx.Exec(ctx, `INSERT INTO sticker_originals (sticker_id, mime, size, data, object) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (sticker_id) DO UPDATE SET mime=EXCLUDED.mime, size=EXCLUDED.size, data=EXCLUDED.data, object=EXCLUDED.object, created_at=now()`,
		stickerID, origMime, len(orig), data, object)
	return err
}

// putStickerObject puts one file in the object store (uploads.go) and
// answers its token.
func (a *App) putStickerObject(ctx context.Context, store storage.Store, kind string, by UploadActor, mime string, body []byte) (string, error) {
	return a.putObject(ctx, store, kind, by, 0, mime, body)
}

// StickerFile answers a sticker's file kept in the database, for its address
// /api/v1/sticker-files/<token>; one in the object store is read from there.
func (a *App) StickerFile(ctx context.Context, token string) (File, string, error) {
	var data []byte
	var object *string
	var mime string
	err := a.DB.QueryRow(ctx, `SELECT data, object, mime FROM sticker_files WHERE token=$1`, token).Scan(&data, &object, &mime)
	if isNoRows(err) {
		return File{}, "", ErrNotFound
	}
	if err != nil {
		return File{}, "", err
	}
	f, err := a.fileOf(ctx, data, object)
	return f, mime, err
}

// stickerFileURLs are the addresses of the files of some stickers: the
// CDN's for a file in the object store, ours for one in the database.
func (a *App) stickerFileURLs(ctx context.Context, q Querier, ids []int64) (map[int64]map[string]string, error) {
	out := map[int64]map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	store := a.objects()
	rows, err := q.Query(ctx, `SELECT f.sticker_id, f.role, f.token, f.object IS NOT NULL AND f.data IS NULL, COALESCE(u.key, '')
		FROM sticker_files f LEFT JOIN uploads u ON u.token = f.object AND u.state = 'ready'
		WHERE f.sticker_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var role, token, key string
		var inStore bool
		if err := rows.Scan(&id, &role, &token, &inStore, &key); err != nil {
			return nil, err
		}
		url := stickerFilePath + token
		if inStore && store != nil && key != "" && !a.readMovedFromDB(ctx) {
			url = store.PublicURL(key)
		}
		if out[id] == nil {
			out[id] = map[string]string{}
		}
		out[id][role] = url
	}
	return out, rows.Err()
}
