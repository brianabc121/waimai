package app

import (
	"context"
	"encoding/json"
	"strconv"
)

// What the message assistant writes of an inquiry is kept sealed
// (docs/SECURITY_DESIGN.md §6.2.3): the need it gathered with the
// customer's own words (fields), what it already told them (answered), the
// card for the staff (summary) and its summary of a long conversation
// (rolling_summary). Each column is sealed on its own, with the month's chat
// key, bound to its row: they go with the conversation's words.

func caseWhat(col string, id int64) string {
	return "assist_cases." + col + ":" + strconv.FormatInt(id, 10)
}

// sealCase seals a value of an inquiry's column: JSON, or a string as it is.
func (a *App) sealCase(ctx context.Context, col string, id int64, v any) ([]byte, error) {
	var raw []byte
	switch x := v.(type) {
	case string:
		raw = []byte(x)
	case json.RawMessage:
		raw = x
	default:
		raw = jsonOf(v)
	}
	return a.seal(ctx, "chat", caseWhat(col, id), raw)
}

// openCase opens an inquiry's column: nil for nothing, or what does not
// open (its key went with the conversation).
func (a *App) openCase(ctx context.Context, col string, id int64, sealed []byte) []byte {
	if len(sealed) == 0 {
		return nil
	}
	s := a.openedOr(ctx, caseWhat(col, id), sealed)
	if s == "" {
		return nil
	}
	return []byte(s)
}

// OpenAssistCase opens a sealed column of an inquiry as the table keeps it
// (tools and tests): fields, answered, summary or rolling_summary.
func (a *App) OpenAssistCase(ctx context.Context, col string, id int64, sealed []byte) []byte {
	return a.openCase(ctx, col, id, sealed)
}
