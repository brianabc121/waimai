package app

import (
	"context"
	"time"
)

// ReadImportImage lets the tests run the reading of one picture without the
// job queue around it.
func (a *App) ReadImportImage(ctx context.Context, imageID int64) error {
	return a.readImportImage(ctx, imageID)
}

// SetAIRetryWait shortens the wait before the model gateway sends again.
func SetAIRetryWait(d time.Duration) { aiRetryWait = d }

// StoreTextOK counts one text the store is about to send (newstore.go).
func (a *App) StoreTextOK(ctx context.Context, branchID int64) (bool, error) {
	return storeTextOK(ctx, a.DB, branchID)
}
