package app

import "context"

// ReadImportImage lets the tests run the reading of one picture without the
// job queue around it.
func (a *App) ReadImportImage(ctx context.Context, imageID int64) error {
	return a.readImportImage(ctx, imageID)
}
