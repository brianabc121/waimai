package app

import (
	"context"
	"time"
)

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

// HelperWeeklyDueAt is the worker coming by at a time.
func (a *App) HelperWeeklyDueAt(ctx context.Context, now time.Time) (int, error) {
	return a.helperWeeklyDue(ctx, now)
}

// HelperLearnWhile does something while a learning is at work elsewhere.
func (a *App) HelperLearnWhile(ctx context.Context, do func()) error {
	conn, err := a.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, helperLearnLock); err != nil {
		return err
	}
	defer conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, helperLearnLock) //nolint:errcheck // a test's
	do()
	return nil
}

// HelperCardWrittenNow is the model's answer read: what it wrote of a card,
// a day later maybe.
func (a *App) HelperCardWrittenNow(ctx context.Context, id int64) error {
	r, err := a.helperCardRowOf(ctx, id)
	if err != nil {
		return err
	}
	return a.helperCardWritten(ctx, id, stubCardSaid(r), "")
}
