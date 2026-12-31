package app

import (
	"context"
	"fmt"

	"github.com/brianabc121/waimai/internal/media"
)

// The photos staff take (docs/MERCHANT_PERF_DESIGN.md SD17): of a checklist,
// a stock document, a parcel, a receipt. Beside each lies a copy 480 wide,
// made as it comes in, and the lists show that one: 24 photos on the wall of
// a checklist were 4 MB. Private as the photo is, read by the same rules.
// One without a small copy (no wider than it, or in before there were any) is
// shown itself.

// placedPhoto is a photo on its way into a table: the photo, its small copy.
type placedPhoto struct {
	placed
	Small       []byte
	SmallObject *string
	body        []byte // the photo's bytes
}

// placePhoto is place for a photo of a kind that has a small copy.
func (a *App) placePhoto(ctx context.Context, kind string, branchID int64, up Upload) (*placedPhoto, error) {
	f, err := a.place(ctx, kind, branchID, up, jpegOnly)
	if err != nil {
		return nil, err
	}
	p := &placedPhoto{placed: *f, body: up.Data}
	if up.Token != "" {
		p.body = a.objectBytes(ctx, *f.Object)
	}
	// What goes wrong from here on is no reason to refuse the photo: it is
	// shown itself.
	out, err := media.Copies(ctx, p.body, media.MidWidth)
	if err != nil || out[0] == nil {
		return p, nil
	}
	if f.Object == nil {
		p.Small = out[0]
	} else if store := a.uploadStore(); store != nil {
		if token, err := a.putObject(ctx, store, kind, up.By, branchID, jpegOnly, out[0]); err == nil {
			p.SmallObject = &token
		}
	}
	return p, nil
}

// photoBy reads one photo, or (small) its small copy when there is one. The
// query names the table p and has %s where the columns go: a photo not to be
// kept by a browser, its bytes, its file. own is an SQL condition for the
// former, "" for none.
func (a *App) photoBy(ctx context.Context, missing error, small bool, own, query string, args ...any) (File, error) {
	if own == "" {
		own = "false"
	}
	cols := own + `, false, p.image, p.object`
	if small {
		const has = `(p.small IS NOT NULL OR p.small_object IS NOT NULL)`
		cols = own + `, ` + has + `, CASE WHEN ` + has + ` THEN p.small ELSE p.image END, CASE WHEN ` + has + ` THEN p.small_object ELSE p.object END`
	}
	var data []byte
	var object *string
	var mine, isSmall bool
	err := a.DB.QueryRow(ctx, fmt.Sprintf(query, cols), args...).Scan(&mine, &isSmall, &data, &object)
	if isNoRows(err) {
		return File{}, missing
	} else if err != nil {
		return File{}, err
	}
	f, err := a.fileOf(ctx, data, object)
	if isSmall && err == nil && f.URL != "" {
		// The address of a private file changes with each asking, so a
		// browser could not keep what it answers: a small copy goes by here.
		if f = (File{Data: a.objectBytes(ctx, *object)}); f.Data == nil {
			err = ErrNotFound
		}
	}
	if isSmall && err != nil && ctx.Err() == nil { // its file is gone from the store: the photo is there
		return a.photoBy(ctx, missing, false, own, query, args...)
	}
	f.Small, f.Fresh = isSmall, mine
	return f, err
}
