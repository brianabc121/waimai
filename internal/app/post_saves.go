package app

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// 收藏 (docs/PLAZA_RECO_DESIGN.md Q14): a customer keeps a post to find it
// again. What someone kept only they see; a post says how many kept it.
// Keeping a post is one of the things its heat and the keeper's interests
// are worked out from (§7.1, RC42).

const (
	// postSavesMax: the posts one customer keeps
	postSavesMax = 2000
	// postSavesPage: a page of "我的收藏"
	postSavesPage = 20
)

var errSavesFull = Err(http.StatusConflict, "SAVES_FULL", "too many posts kept")

// SavePost keeps a post for the customer, or lets it go; it answers how
// many keep the post now. Only a post the customer can read is kept; one
// that is gone since can still be let go.
func (a *App) SavePost(ctx context.Context, customerID, postID int64, on bool) (int, error) {
	if on {
		p, err := a.visiblePost(ctx, PostViewer{CustomerID: customerID}, postID)
		if err != nil {
			return 0, err
		}
		// their own, not out yet: nothing to keep
		if p.Status != "published" {
			return 0, errPostNotFound
		}
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM posts WHERE id=$1 FOR UPDATE`, postID).Scan(&status); err != nil {
			if isNoRows(err) {
				if on {
					return errPostNotFound
				}
				return nil
			}
			return err
		}
		if !on {
			var at time.Time
			err := tx.QueryRow(ctx, `DELETE FROM post_saves WHERE post_id=$1 AND customer_id=$2 RETURNING created_at`, postID, customerID).Scan(&at)
			if err != nil && !isNoRows(err) {
				return err
			}
			if err == nil {
				if _, err := tx.Exec(ctx, `UPDATE posts SET saves = greatest(saves - 1, 0) WHERE id=$1`, postID); err != nil {
					return err
				}
				if err := a.tasteBack(ctx, tx, customerID, postID, "save", at); err != nil {
					return err
				}
			}
			return tx.QueryRow(ctx, `SELECT saves FROM posts WHERE id=$1`, postID).Scan(&n)
		}
		if status != "published" {
			return errPostNotFound
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('community:' || $1::bigint::text))`, customerID); err != nil {
			return err
		}
		// kept already: nothing more is kept, so no limit is in the way
		// (review bea0966 B24-9)
		var kept bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_saves WHERE post_id=$1 AND customer_id=$2),
				(SELECT saves FROM posts WHERE id=$1)`, postID, customerID).Scan(&kept, &n); err != nil || kept {
			return err
		}
		var all, minute int
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE created_at > now() - interval '1 minute')
			FROM post_saves WHERE customer_id=$1`, customerID).Scan(&all, &minute); err != nil {
			return err
		}
		if all >= postSavesMax {
			return errSavesFull
		}
		// as fast as liking, no faster
		if minute >= rules.LikesPerMinute {
			return errTooSoon(time.Minute)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO post_saves (post_id, customer_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, postID, customerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			if _, err := tx.Exec(ctx, `UPDATE posts SET saves = saves + 1 WHERE id=$1`, postID); err != nil {
				return err
			}
			// what they like, written with the keeping itself (RC78)
			if err := a.taste(ctx, tx, customerID, postID, "save"); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `SELECT saves FROM posts WHERE id=$1`, postID).Scan(&n)
	})
	return n, err
}

// PostSave is a post the customer kept. Post is nil when it can no longer
// be read (deleted, taken down, its writer blocked): the customer can still
// let it go.
type PostSave struct {
	ID   int64     `json:"id"`
	At   time.Time `json:"at"`
	Post *FeedPost `json:"post"`
}

// PostSaves is a page of "我的收藏", the last kept first.
type PostSaves struct {
	Items []PostSave `json:"items"`
	More  bool       `json:"more"`
	Total int        `json:"total"`
}

// MySaves lists the posts the customer kept.
func (a *App) MySaves(ctx context.Context, v PostViewer, offset int) (*PostSaves, error) {
	if offset < 0 || offset > postSavesMax {
		return nil, ErrValidation("offset out of range")
	}
	out := &PostSaves{Items: []PostSave{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM post_saves WHERE customer_id=$1`, v.CustomerID).Scan(&out.Total); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT post_id, created_at FROM post_saves WHERE customer_id=$1
		ORDER BY created_at DESC, post_id DESC LIMIT $2 OFFSET $3`, v.CustomerID, postSavesPage+1, offset)
	if err != nil {
		return nil, err
	}
	if out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (PostSave, error) {
		var s PostSave
		return s, r.Scan(&s.ID, &s.At)
	}); err != nil {
		return nil, err
	}
	if len(out.Items) > postSavesPage {
		out.Items, out.More = out.Items[:postSavesPage], true
	}
	// each as the customer may read it now: the same door as opening it
	var ps []*postRow
	at := map[int64]*postRow{}
	for _, s := range out.Items {
		p, err := a.visiblePost(ctx, v, s.ID)
		if err == errPostNotFound || err == nil && p.Status != "published" {
			continue
		}
		if err != nil {
			return nil, err
		}
		ps = append(ps, p)
		at[s.ID] = p
	}
	if err := a.dressPosts(ctx, v, ps, false); err != nil {
		return nil, err
	}
	for i := range out.Items {
		if p := at[out.Items[i].ID]; p != nil {
			out.Items[i].Post = &p.FeedPost
		}
	}
	return out, nil
}
