package app

import (
	"context"
	"errors"
	"log"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// The small copies of public pictures (docs/PERFORMANCE_DESIGN.md P11): the
// goods, logos and covers of a store, the photos of posts, the news's
// pictures. One is made as a picture comes in; the worker makes those of the
// pictures that were there before, and any that failed. Its address is the
// picture's with /s after it, or beside the picture in the object store
// (p/<token>-s.jpg), so a page works it out by itself (web/src/pics.ts); as
// long as there is none the picture itself is answered.

// The addresses of the pictures that have a small copy; the same two are in
// web/src/pics.ts.
var (
	pictureHere = regexp.MustCompile(`^(?:https?://[^/?#]+)?/api/v1/images/[0-9a-f]{16,64}$`)
	pictureCDN  = regexp.MustCompile(`^(https://[^?#]+/p/[0-9a-f]{32})\.jpg$`)
)

// smallSet is the srcset of a picture that the first screen shows small, ""
// for one that has no small copy.
func smallSet(url string) string {
	small := ""
	if pictureHere.MatchString(url) {
		small = url + "/s"
	} else if m := pictureCDN.FindStringSubmatch(url); m != nil {
		small = m[1] + "-s.jpg"
	} else {
		return ""
	}
	return small + " 320w, " + url + " 800w"
}

// smallAsked is where a page asks the object store for a small copy.
var smallAsked = regexp.MustCompile(` srcset="https://[^"?#]+/p/([0-9a-f]{32})-s\.jpg 320w, [^"]*" sizes="[^"]*"`)

// onlyMadeSmalls takes out of a page's first screen the small copies in the
// object store that are not made yet: it is asked for them directly, and the
// page showed a broken picture until its script ran (review bea0966
// B25…B32-6). Those on this server are answered with the picture itself.
func (a *App) onlyMadeSmalls(ctx context.Context, body string) (string, error) {
	var asked []string
	for _, m := range smallAsked.FindAllStringSubmatch(body, -1) {
		asked = append(asked, m[1])
	}
	if len(asked) == 0 {
		return body, nil
	}
	made := map[string]bool{}
	if err := rowsEach(ctx, a.DB, `SELECT token FROM image_smalls WHERE token = ANY($1) AND object IS NOT NULL`, []any{asked}, func(r pgx.Rows) error {
		var token string
		err := r.Scan(&token)
		made[token] = true
		return err
	}); err != nil {
		return "", err
	}
	return smallAsked.ReplaceAllStringFunc(body, func(s string) string {
		if made[smallAsked.FindStringSubmatch(s)[1]] {
			return s
		}
		return ""
	}), nil
}

// SmallImage answers the small copy of a public picture. standIn: there is
// none yet and this is the picture itself, for now.
func (a *App) SmallImage(ctx context.Context, token string) (f File, standIn bool, err error) {
	var data []byte
	var object *string
	err = a.DB.QueryRow(ctx, `SELECT content, object FROM image_smalls WHERE token=$1`, token).Scan(&data, &object)
	if err != nil && !isNoRows(err) {
		return File{}, false, err
	}
	standIn = err != nil
	if data != nil || object != nil {
		f, err = a.fileOf(ctx, data, object)
		if err == nil {
			return f, false, nil
		}
		standIn = true // its file is gone from the store: the picture is there
	}
	f, err = a.publicImage(ctx, token)
	return f, standIn, err
}

// publicImage answers a public picture by the token in its address.
func (a *App) publicImage(ctx context.Context, token string) (File, error) {
	if len(token) == 32 { // in the object store
		url, err := a.ImageLocation(ctx, token)
		return File{URL: url}, err
	}
	return a.Image(ctx, token)
}

// makeSmallNow makes the small copy of a picture that just came in. What
// goes wrong is left to the worker: the picture itself is in.
func (a *App) makeSmallNow(ctx context.Context, token string, body []byte) {
	if err := a.makeSmall(ctx, token, body); err != nil && ctx.Err() == nil {
		log.Printf("small picture %s: %v", token, err)
	}
}

// makeSmall makes the small copy of one picture; body is its bytes, nil to
// read them. A picture that cannot be drawn is marked to be used itself.
func (a *App) makeSmall(ctx context.Context, token string, body []byte) error {
	if body == nil {
		var err error
		if body, err = a.publicImageBytes(ctx, token); err != nil {
			return err
		}
	}
	small, err := media.Small(ctx, body)
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		small = nil
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time for one picture: two copies would share one place in
		// the object store, and the clean-up of the one would take the other
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('image_small:' || $1::text))`, token); err != nil {
			return err
		}
		var there bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM image_smalls WHERE token=$1)`, token).Scan(&there); err != nil || there {
			return err
		}
		// Beside a picture in the object store, wherever new ones go now: a
		// page that has the CDN's address of it asks there (review bea0966
		// B38…B36-3).
		store := a.objects()
		if store == nil || len(token) != 32 {
			_, err := tx.Exec(ctx, `INSERT INTO image_smalls (token, content) VALUES ($1, $2)`, token, small)
			return err
		}
		// Beside the picture in the object store, for a page that has the
		// CDN's address of it; the picture itself where there is no smaller one.
		if small == nil {
			small = body
		}
		k := uploadKinds["small"]
		object, key := newUploadToken(), "p/"+token+"-s.jpg"
		if err := store.Put(ctx, k.bucket, key, jpegOnly, cacheOf(k.bucket), small); err != nil {
			return wrap("store small picture", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO uploads (token, kind, bucket, key, mime, size, actor_type, direct, state, confirmed_at)
			VALUES ($1,'small',$2,$3,$4,$5,'system',false,'ready',now())`, object, string(k.bucket), key, jpegOnly, len(small)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO image_smalls (token, object) VALUES ($1, $2)`, token, object)
		return err
	})
}

// errNoObjects: the picture is in the object store, and none is set up now.
var errNoObjects = errors.New("no object store is set up")

// publicImageBytes reads a public picture, wherever it is kept.
func (a *App) publicImageBytes(ctx context.Context, token string) ([]byte, error) {
	var data []byte
	object := &token
	if len(token) != 32 {
		if err := a.DB.QueryRow(ctx, imageByToken, token).Scan(&data, &object); err != nil {
			return nil, err
		}
	}
	if data != nil || object == nil {
		return data, nil
	}
	store := a.objects()
	if store == nil {
		return nil, errNoObjects
	}
	var bucket, key string
	if err := a.DB.QueryRow(ctx, `SELECT bucket, key FROM uploads WHERE token=$1 AND state='ready'`, *object).Scan(&bucket, &key); err != nil {
		return nil, err
	}
	return store.Get(ctx, storage.Bucket(bucket), key, ImageMaxBytes, "")
}

// publicImageTokens is a query of the token of every public picture there is.
// A file the move copied from the database (actor_type) goes by the token it
// had there.
const (
	publicImageTokens = `SELECT token FROM store_images UNION ALL SELECT token FROM post_photos UNION ALL SELECT token FROM news_images
	UNION ALL SELECT token FROM uploads WHERE kind = 'image' AND state = 'ready' AND actor_type <> 'move'`
	// those whose file is in this database
	publicImageTokensHere = `SELECT token FROM store_images WHERE object IS NULL UNION ALL SELECT token FROM post_photos WHERE object IS NULL
	UNION ALL SELECT token FROM news_images WHERE object IS NULL`
)

const (
	smallTurn    = 4 * time.Second
	smallTurnMax = 200
	// smallInterval: a picture that comes in has its copy at once, the worker
	// only looks for those that failed
	smallInterval = 5 * time.Minute
)

// MakeSmallImages is a turn of the worker: small copies of the pictures that
// have none. It answers how many it made; none, and there are no more.
func (a *App) MakeSmallImages(ctx context.Context) (int, error) {
	// With no object store set up those in it wait: marked as having none,
	// they never got one once it was back (review bea0966 B38…B36-2).
	of := publicImageTokens
	if a.objects() == nil {
		of = publicImageTokensHere
	}
	// One that failed waits, longer each time: a few that always fail took
	// every turn, and the others never had their copy (review bea0966 B38…B36-9).
	rows, err := a.DB.Query(ctx, `SELECT t.token FROM (`+of+`) t
		WHERE NOT EXISTS (SELECT 1 FROM image_smalls s WHERE s.token = t.token)
			AND NOT EXISTS (SELECT 1 FROM image_small_failures f WHERE f.token = t.token AND f.next_at > now()) LIMIT $1`, smallTurnMax)
	if err != nil {
		return 0, err
	}
	tokens, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	until, n := time.Now().Add(smallTurn), 0
	var failed error
	for _, token := range tokens {
		if time.Now().After(until) {
			break
		}
		err := a.makeSmall(ctx, token, nil)
		switch {
		case err == nil:
			n++
		case isNoRows(err), errors.Is(err, errNoObjects):
			// deleted meanwhile, or the store was taken off just now
		case errors.Is(err, storage.ErrNotFound):
			// its file is missing: nothing to draw
			if _, err := a.DB.Exec(ctx, `INSERT INTO image_smalls (token) VALUES ($1) ON CONFLICT DO NOTHING`, token); err != nil {
				return n, err
			}
		case ctx.Err() != nil:
			return n, ctx.Err()
		default:
			// the others go on; this one is tried again later
			log.Printf("small picture %s: %v", token, err)
			failed = err
			if _, err := a.DB.Exec(ctx, `INSERT INTO image_small_failures (token, next_at) VALUES ($1, now() + interval '10 minutes')
				ON CONFLICT (token) DO UPDATE SET attempts = image_small_failures.attempts + 1,
					next_at = now() + least(interval '10 minutes' * image_small_failures.attempts * image_small_failures.attempts * 4, interval '1 day')`, token); err != nil {
				return n, err
			}
		}
	}
	return n, failed
}

// dropSmalls is part of the daily clean-up: the small copies of pictures
// that are gone. They are not kept in the trash: a picture brought back gets
// another.
func (a *App) dropSmalls(ctx context.Context) error {
	const gone = `NOT EXISTS (SELECT 1 FROM (` + publicImageTokens + `) t WHERE t.token = s.token)`
	if _, err := a.DB.Exec(ctx, `DELETE FROM image_smalls s WHERE s.object IS NULL AND `+gone); err != nil {
		return err
	}
	if _, err := a.DB.Exec(ctx, `DELETE FROM image_small_failures s WHERE `+gone+` OR EXISTS (SELECT 1 FROM image_smalls i WHERE i.token = s.token)`); err != nil {
		return err
	}
	store := a.objects()
	if store == nil {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT s.token, u.id, u.bucket, u.key FROM image_smalls s JOIN uploads u ON u.token = s.object
		WHERE `+gone+` ORDER BY u.id LIMIT 5000`)
	if err != nil {
		return err
	}
	type small struct {
		Token       string
		ID          int64
		Bucket, Key string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[small])
	if err != nil {
		return err
	}
	// one the store does not let go is left for tomorrow, the others go
	// (review bea0966 B38…B36-10: it stopped at that one every day)
	var failed error
	for _, s := range list {
		if err := store.Delete(ctx, storage.Bucket(s.Bucket), s.Key); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if failed == nil {
				failed = wrap("delete small picture "+s.Token, err)
			}
			continue
		}
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE uploads SET state='deleted', deleted_at=now() WHERE id=$1`, s.ID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM image_smalls WHERE token=$1`, s.Token)
			return err
		}); err != nil {
			return err
		}
		a.purgeCDN(ctx, store.PublicURL(s.Key))
	}
	return failed
}
