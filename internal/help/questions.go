package help

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
)

// The common questions (docs/HELPER_DESIGN.md 11.3 item 6): how people ask,
// each with the entries of the catalog that answer it. The browser's search
// is held to them (web/tests/helpersearch.test.mjs); the platform's
// evaluation runs them through the server's candidates and the model
// (internal/app/helper_eval.go); questions people really asked, once the
// platform mended them, are added from the back office (From "asked").
//
//go:embed testdata/questions.json
var questionsFile []byte

// Question is one of them.
type Question struct {
	Side string   `json:"side"`
	Lang string   `json:"lang"`
	Q    string   `json:"q"`
	Want []string `json:"want"`
	// From: "" written for the set; "asked" a question someone asked,
	// taken from the platform's questions not found once they were mended
	From string `json:"from,omitempty"`
}

var (
	questionsOnce sync.Once
	questions     []Question
	questionsErr  error
)

// Questions is the test set, in its file's order.
func Questions() ([]Question, error) {
	questionsOnce.Do(func() {
		var f struct {
			Questions []Question `json:"questions"`
		}
		if err := json.Unmarshal(questionsFile, &f); err != nil {
			questionsErr = fmt.Errorf("help: testdata/questions.json: %w", err)
			return
		}
		questions = f.Questions
	})
	return questions, questionsErr
}

// HasQuestion: the set has this question on this side already (as the
// search compares words).
func HasQuestion(side, q string) bool {
	qs, err := Questions()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(qs, func(x Question) bool { return x.Side == side && Norm(x.Q) == Norm(q) })
}
