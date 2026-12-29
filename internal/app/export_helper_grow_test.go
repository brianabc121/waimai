package app

import "context"

// What the tests of the helper growing by itself reach inside the package
// (docs/HELPER_GROW_DESIGN.md ZS78): beside export_test.go.

// HelperEvalWeeklyNow compares a weekly check's evaluation, as its end does.
func (a *App) HelperEvalWeeklyNow(ctx context.Context, evalID int64) error {
	return a.helperEvalWeekly(ctx, evalID)
}
