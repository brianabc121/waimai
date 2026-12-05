package app

import (
	"context"

	"github.com/brianabc121/waimai/internal/media"
)

// sheetRows reads the first sheet of an uploaded workbook in the media
// worker (docs/SECURITY_DESIGN.md SEC-2, Q18): the reader of .xlsx files
// does not run where the keys are. raw leaves numbers and dates as stored.
// A file that is no sheet is the sender's problem (VALIDATION).
func (a *App) sheetRows(ctx context.Context, content []byte, raw bool) ([][]string, error) {
	rows, err := a.media.Sheet(ctx, content, raw)
	if err == nil {
		return rows, nil
	}
	if e := media.AsError(err); e != nil {
		return nil, ErrValidation(e.Msg)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, wrap("read the sheet", err)
}
