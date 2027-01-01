package app

import "context"

// What the tests of the helper growing by itself reach inside the package
// (docs/HELPER_GROW_DESIGN.md ZS78): beside export_test.go.

// HelperEvalWeeklyNow compares a weekly check's evaluation, as its end does.
func (a *App) HelperEvalWeeklyNow(ctx context.Context, evalID int64) error {
	return a.helperEvalWeekly(ctx, evalID)
}

// HelperLearnAnswered is the model's answer to a thing the night asked it of,
// as its batch is read, a day later maybe.
func (a *App) HelperLearnAnswered(ctx context.Context, id int64, answer string) error {
	return a.helperLearnChecked(ctx, id, answer)
}

// HelperLearnHeldAs is the night keeping a word as held, by what it read as
// it began.
func (a *App) HelperLearnHeldAs(ctx context.Context, side, lang, phrase, entry, why string) (int64, error) {
	return a.helperLearnedSave(ctx, learnedKey{side, lang, "word", phrase, entry}, []string{entry}, "hold", why, false, learnEvidence{}, learnChecks{})
}
