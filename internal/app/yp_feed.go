package app

// 同时发到动态 (docs/YELLOW_PAGES_DESIGN.md HY26, §22.8): an entry's post
// goes to the plaza's feed too, with its card, the same post the entry's
// page shows (its recommendations and comments one). A customer's is the
// day's post; a store's, its one plaza post of the day. Not as it is
// listed, it is sent later, once.

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

var (
	errYpFed = Err(http.StatusConflict, "YP_FED", "it went to the feed once already")
	// errYpNotLive: only an entry that is out goes to the feed
	errYpNotLive = Err(http.StatusConflict, "YP_NOT_LIVE", "only an entry that is out goes to the feed")
	// errYpFeedFull: the store's plaza post of the day is out already
	errYpFeedFull = Err(http.StatusConflict, "YP_FEED_FULL", "the store's plaza post of the day is out already; send it tomorrow")
	// errYpFeedOut: the store is not in the plaza now (kept out, not on the map)
	errYpFeedOut = Err(http.StatusConflict, "YP_FEED_OUT", "the store is not in the plaza now")
)

// ypFeedOK: a customer's entry may go to the feed now, as a post of the day
// in a city customers see; strict, the platform looks first.
func (a *App) ypFeedOK(ctx context.Context, tx pgx.Tx, rules CommunityRules, w *writerState, customerID, plazaID int64) (bool, error) {
	if plazaID == 0 {
		return false, errPlazaClosedOut
	}
	if _, _, err := a.mayWrite(ctx, tx, customerID, "post", 0); err != nil {
		return false, err
	}
	return a.feedPlace(ctx, tx, rules, w, customerID, plazaID)
}

// YpFed says where an entry's post went in the feed.
type YpFed struct {
	// Feed: in, held (the platform looks first)
	Feed string `json:"feed"`
}

// YpToFeed sends a customer's entry to the feed after it was listed (HY26):
// once, an entry that is out, its post theirs (one they recommended and
// someone claimed stays the recommender's post, so the keeper does not).
func (a *App) YpToFeed(ctx context.Context, customerID int64, code string) (*YpFed, error) {
	out := &YpFed{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := myYp(ctx, tx, customerID, code)
		if err != nil {
			return err
		}
		if e.PostBy != customerID || e.PostID == 0 {
			return errYpNotFound
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM posts WHERE id=$1 FOR UPDATE`, e.PostID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT plaza, status FROM posts WHERE id=$1`, e.PostID).Scan(&e.PostPlaza, &e.PostStatus); err != nil {
			return err
		}
		switch {
		case e.PostPlaza != "":
			return errYpFed
		case e.state() != "live":
			return errYpNotLive
		}
		w, rules, err := a.mayWrite(ctx, tx, customerID, "yp", 0)
		if err != nil {
			return err
		}
		strict, err := a.ypFeedOK(ctx, tx, rules, w, customerID, e.PlazaID)
		if err != nil {
			return err
		}
		// a strict city's waits for the platform, out on its page meanwhile
		out.Feed = "in"
		if strict {
			out.Feed = "held"
			if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: e.PostID, CustomerID: customerID, Source: "plaza", Priority: 2}); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE posts SET plaza=$2, feed_at=now() WHERE id=$1`, e.PostID, out.Feed)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ypStoreFeed sends a store's entry to the feed as the store's one plaza
// post of the day (HY26, FEED_PLAZA_DESIGN §7.5): full when the day's is
// out already, out while the store cannot be in the plaza; then the post is
// left as it was, to be sent another day. Else in, or held for the
// platform first (a new store, one decided against lately).
func (a *App) ypStoreFeed(ctx context.Context, tx pgx.Tx, rules CommunityRules, postID, branchID int64) (string, error) {
	plazaID, err := branchPlaza(ctx, tx, branchID)
	if err != nil {
		return "", err
	}
	var taken, paused, here bool
	if err := tx.QueryRow(ctx, `SELECT b.lat IS NOT NULL AND b.lng IS NOT NULL,
			EXISTS (SELECT 1 FROM posts x WHERE x.branch_id = b.id AND x.id <> $3 AND x.plaza IN ('in', 'held') AND x.status NOT IN ('deleted', 'removed')
				AND x.meetup_id IS NULL AND x.run_id IS NULL AND x.plaza_day = `+plazaDaySQL+`),
			EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.kind = 'plaza_pause' AND ma.branch_id = b.id AND ma.until > now()
				AND ma.lifted_at IS NULL AND ma.appeal <> 'overturned')
		FROM branches b WHERE b.id = $1`, branchID, rules.PlazaDayHour, postID).Scan(&here, &taken, &paused); err != nil {
		return "", err
	}
	switch {
	case plazaID == 0 || paused || !here:
		return "out", nil
	case taken:
		return "full", nil
	}
	if err := a.storeToPlaza(ctx, tx, rules, postID, branchID); err != nil {
		return "", err
	}
	var state string
	err = tx.QueryRow(ctx, `SELECT plaza FROM posts WHERE id=$1`, postID).Scan(&state)
	return state, err
}

// StoreYpToFeed sends a store's entry to the feed after it was listed
// (HY26): once, an entry that is out, as the store's plaza post of the day.
func (a *App) StoreYpToFeed(ctx context.Context, branchID, userID int64, code string) (*YpFed, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &YpFed{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := storeYp(ctx, tx, branchID, code)
		if err != nil {
			return err
		}
		if e.PostID == 0 {
			return errYpNotLive
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM posts WHERE id=$1 FOR UPDATE`, e.PostID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT plaza, status FROM posts WHERE id=$1`, e.PostID).Scan(&e.PostPlaza, &e.PostStatus); err != nil {
			return err
		}
		switch {
		case e.PostPlaza != "":
			return errYpFed
		case e.state() != "live" || e.StorePaused:
			return errYpNotLive
		}
		if out.Feed, err = a.ypStoreFeed(ctx, tx, rules, e.PostID, branchID); err != nil {
			return err
		}
		switch out.Feed {
		case "full":
			return errYpFeedFull
		case "out":
			return errYpFeedOut
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET feed_at=now() WHERE id=$1`, e.PostID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: userID}, "yp.feed", map[string]any{"code": e.Code, "feed": out.Feed})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
