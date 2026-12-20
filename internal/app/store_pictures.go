package app

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// StorePictures are the store's picture (square, in the marketplace, its
// orders and its messages) and its cover (16:9, at the top of its page and
// on its card). They are the store's own, whatever template its page uses
// (docs/STORE_THEME_DESIGN.md Q5); a brand has its own (brands.logo_url).
type StorePictures struct {
	LogoURL  string `json:"logo_url"`
	CoverURL string `json:"cover_url"`
}

// SaveStorePictures changes them. A picture on another site is copied here
// first (keepImageLinks); guests' open pages read the store again.
func (a *App) SaveStorePictures(ctx context.Context, branchID int64, in StorePictures, actor Actor) (*StorePictures, error) {
	in.LogoURL, in.CoverURL = strings.TrimSpace(in.LogoURL), strings.TrimSpace(in.CoverURL)
	for _, u := range []string{in.LogoURL, in.CoverURL} {
		// a path on this site ("/demo/logo.jpg") is as good as an https address
		if u != "" && (len(u) > 500 || !validImageRef(u)) {
			return nil, ErrValidation("image links must be https addresses of at most 500 characters")
		}
	}
	if err := a.keepImageLinks(ctx, branchID, []*string{&in.LogoURL, &in.CoverURL}); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var was StorePictures
		if err := tx.QueryRow(ctx, `SELECT logo_url, cover_url FROM branches WHERE id=$1 FOR UPDATE`, branchID).
			Scan(&was.LogoURL, &was.CoverURL); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if was == in {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE branches SET logo_url=$2, cover_url=$3 WHERE id=$1`,
			branchID, in.LogoURL, in.CoverURL); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "store.pictures",
			map[string]any{"logo": was.LogoURL != in.LogoURL, "cover": was.CoverURL != in.CoverURL}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	if err != nil {
		return nil, err
	}
	return &in, nil
}
