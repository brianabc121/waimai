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

// SaveRawSetting saves a setting as an older version did, without the
// checks of the keys page (the relay pool's move of the old settings).
func (a *App) SaveRawSetting(ctx context.Context, key, value string) error {
	sealed, err := a.sealSetting(key, value)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO platform_settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, sealed)
	return err
}

// MigrateRelaySettings runs the move of the old settings again.
func (a *App) MigrateRelaySettings(ctx context.Context) error { return a.migrateRelaySettings(ctx) }

// StoreTextOK counts one text the store is about to send (newstore.go).
func (a *App) StoreTextOK(ctx context.Context, branchID int64) (bool, error) {
	return storeTextOK(ctx, a.DB, branchID)
}
