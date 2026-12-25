package app

import (
	"context"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// A video's copy at 480p, for a slow network (docs/PLAZA_VIDEO_DESIGN.md §9,
// §24): some 180 MB for half an hour in place of 470. It is made once the
// post is out, after everything else the media container has to convert, and
// until then, or when it does not come out, the video is watched as it is.

const (
	smallJob  = "video_small"
	smallSide = 480
	smallKbps = 680 // and 128 of sound
	// shorter than this it is small enough as it is
	smallSecs = 60
)

// made is a post's entry of a video that is ready: what it came out as.
func (v *video) made(m PostMedia) PostMedia {
	m.W, m.H, m.Secs, m.Size, m.Small = v.w, v.h, int(v.secs+0.5), v.size, v.small
	return m
}

// askSmall has the copy made, the first time a post with the video is out.
func askSmall(ctx context.Context, tx pgx.Tx, id int64) error {
	r, err := readVideoRules(ctx, tx)
	if err != nil || !r.Small {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE videos SET small_at=now() WHERE id=$1 AND state='ready' AND small_at IS NULL AND secs >= $2 AND least(width, height) > $3`,
		id, smallSecs, smallSide)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return enqueue(ctx, tx, smallJob, videoJob{Video: id})
}

// runVideoSmall makes the copy.
func (a *App) runVideoSmall(ctx context.Context, id int64) error {
	v, err := scanVideo(a.DB.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE id=$1 AND state='ready' AND small_object IS NULL AND object IS NOT NULL
		AND (EXISTS (SELECT 1 FROM posts WHERE `+postVideoID+` = $1 AND status NOT IN ('deleted', 'removed'))
			OR EXISTS (SELECT 1 FROM house_listings h WHERE h.videos @> jsonb_build_array(jsonb_build_object('id', $1::bigint)) AND h.status NOT IN ('deleted', 'removed')))`, id))
	if err == errVideoNotFound {
		return nil // made already, or taken down meanwhile
	}
	if err != nil {
		return err
	}
	store := a.objects()
	if store == nil {
		return fmt.Errorf("video %d: the object store is not set up", id)
	}
	var bucket, key string
	var size int64
	if err := a.DB.QueryRow(ctx, `SELECT bucket, key, size FROM uploads WHERE token=$1 AND state='ready'`, *v.object).Scan(&bucket, &key, &size); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	src, err := store.Open(ctx, storage.Bucket(bucket), key)
	if err != nil {
		return err
	}
	defer src.Close()
	body := media.Pieces(slices32(src, size))
	out, err := a.media.Long(ctx, body, media.LongIn{Render: true, MaxSec: media.LongMaxSec, Side: smallSide, FPS: 30, Kbps: smallKbps})
	body.Close()
	if err != nil {
		return err
	}
	defer out.Close()
	if out.Size > size*4/5 {
		return nil // no lighter to speak of: a still picture with sound, say
	}
	object, err := a.keepVideoFile(ctx, store, "video", v.branchID, "video/mp4", out.Body, out.Size)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE videos SET small_object=$2, small_size=$3 WHERE id=$1 AND small_object IS NULL`, id, object, out.Size)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// the pages read it with the post
		_, err = tx.Exec(ctx, `UPDATE posts SET media = jsonb_set(media, '{0,small}', to_jsonb($2::bigint)) WHERE `+postVideoID+` = $1`, id, out.Size)
		return err
	})
}

// slices32 hands a file over in slices, as the media container takes one:
// each reads on where the one before it stopped.
func slices32(r io.Reader, size int64) []media.Piece {
	var out []media.Piece
	for at := int64(0); at < size; at += media.SliceBytes {
		n := min(media.SliceBytes, size-at)
		out = append(out, media.Piece{Size: n, Open: func() (io.ReadCloser, error) { return io.NopCloser(io.LimitReader(r, n)), nil }})
	}
	return out
}
