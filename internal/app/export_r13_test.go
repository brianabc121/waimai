package app

import (
	"context"
	"time"

	"github.com/brianabc121/waimai/internal/storage"
)

// Shims for the tests of review bea0966.

func (a *App) TasteSearch(ctx context.Context, customerID int64, q, lang string) error {
	return a.tasteSearch(ctx, customerID, q, lang)
}

func (a *App) CloseTrials(ctx context.Context) error { return a.closeTrials(ctx) }

func (a *App) ModelTrialOf(ctx context.Context, id int64) (*AssistModelTrial, error) {
	return a.modelTrial(ctx, id)
}

func (a *App) DropOldRows(ctx context.Context) error { return a.dropOldRows(ctx) }

// ObjectsOffForNew has new files go to the database, the ones in the object
// store staying there: what the settings page's "database" does.
func (a *App) ObjectsOffForNew(s storage.Store) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Objects, a.objectsOn, a.objectsFixed = s, false, true
}

// ThemePresetsReadAt is when the last reading of the colour schemes began.
func ThemePresetsReadAt() time.Time {
	themePresetsMu.Lock()
	defer themePresetsMu.Unlock()
	if themePresetsLast == nil {
		return time.Time{}
	}
	return themePresetsLast.began
}
