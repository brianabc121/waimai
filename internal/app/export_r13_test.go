package app

import "context"

// Shims for the tests of review bea0966.

func (a *App) TasteSearch(ctx context.Context, customerID int64, q, lang string) error {
	return a.tasteSearch(ctx, customerID, q, lang)
}

func (a *App) CloseTrials(ctx context.Context) error { return a.closeTrials(ctx) }

func (a *App) ModelTrialOf(ctx context.Context, id int64) (*AssistModelTrial, error) {
	return a.modelTrial(ctx, id)
}

func (a *App) DropOldRows(ctx context.Context) error { return a.dropOldRows(ctx) }
