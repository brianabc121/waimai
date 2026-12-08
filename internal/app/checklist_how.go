package app

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// "怎么做" on a checklist item (docs/CHECKLIST_DESIGN.md §5.4, Q20): the
// owner hangs a training manual of the merchant's on an item, the whole of
// it or one of its steps; the person doing the item opens it from the item.
// The manual's own rules say who may read it (docs/TRAINING_DESIGN.md §6.3):
// a person who may not, or a manual not published, shows no "怎么做".

// CkManualStep is a step of a manual, for choosing one.
type CkManualStep struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// CkManualRef is a manual of the merchant's on the editor's "怎么做".
type CkManualRef struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"` // draft, published, off
	// SeeAll: everyone in its stores may read it; else only those its rules name
	SeeAll bool           `json:"see_all"`
	Steps  []CkManualStep `json:"steps"`
}

// ChecklistManuals are the merchant's manuals not in the trash, newest
// first, with the steps of their drafts (a step keeps its id when published).
func (a *App) ChecklistManuals(ctx context.Context, branchID int64) ([]CkManualRef, error) {
	out := []CkManualRef{}
	err := rowsEach(ctx, a.DB, `SELECT m.id, m.title, m.status, m.see_all, m.draft FROM training_manuals m
		WHERE m.merchant_id = (SELECT merchant_id FROM branches WHERE id=$1) AND m.deleted_at IS NULL
		ORDER BY m.updated_at DESC, m.id DESC`, []any{branchID}, func(r pgx.Rows) error {
		var m CkManualRef
		var raw []byte
		if err := r.Scan(&m.ID, &m.Title, &m.Status, &m.SeeAll, &raw); err != nil {
			return err
		}
		var doc trainingDoc
		_ = json.Unmarshal(raw, &doc)
		m.Steps = []CkManualStep{}
		for _, st := range doc.Steps {
			m.Steps = append(m.Steps, CkManualStep{ID: st.ID, Title: st.Title})
		}
		out = append(out, m)
		return nil
	})
	return out, err
}

// CkHow is the "怎么做" of an item as the person doing it gets it.
type CkHow struct {
	Manual int64  `json:"manual_id"`
	Title  string `json:"title"`
	// Step: the step it opens at, its place (from 1) and title; none for the
	// whole manual, or a step taken out of it since
	Step      *int64 `json:"step,omitempty"`
	StepNo    int    `json:"step_no,omitempty"`
	StepTitle string `json:"step_title,omitempty"`
}

// ckHow puts on each item its "怎么做", where the person may read the
// manual, in their language where the store has it translated.
func (a *App) ckHow(ctx context.Context, u *User, lang string, runs []*CkRun) error {
	want := []int64{}
	for _, r := range runs {
		for _, m := range r.Marks {
			if m.manualID != nil {
				want = append(want, *m.manualID)
			}
		}
	}
	if len(want) == 0 {
		return nil
	}
	ids, err := a.readableManuals(ctx, u, want)
	if err != nil || len(ids) == 0 {
		return err
	}
	type manual struct {
		title  string
		branch int64
		steps  []TrainingStep
	}
	manuals := map[int64]*manual{}
	if err := rowsEach(ctx, a.DB, `SELECT id, title, branch_id, published FROM training_manuals WHERE id = ANY($1)`, []any{ids},
		func(r pgx.Rows) error {
			var id int64
			var m manual
			var raw []byte
			if err := r.Scan(&id, &m.title, &m.branch, &raw); err != nil {
				return err
			}
			var doc trainingDoc
			_ = json.Unmarshal(raw, &doc)
			m.steps = doc.Steps
			manuals[id] = &m
			return nil
		}); err != nil {
		return err
	}
	// the titles in the reader's language, store by store
	texts := map[int64]map[trKey]string{}
	for id, m := range manuals {
		if texts[m.branch] == nil {
			texts[m.branch] = map[trKey]string{}
		}
		texts[m.branch][trKey{"training", id, "title"}] = m.title
		for _, st := range m.steps {
			texts[m.branch][trKey{"training_step", st.ID, "title"}] = st.Title
		}
	}
	tr := map[trKey]string{}
	for b, t := range texts {
		got, err := a.trainingTexts(ctx, b, lang, t)
		if err != nil {
			return err
		}
		for k, v := range got {
			tr[k] = v
		}
	}
	text := func(k trKey, s string) string {
		if v, ok := tr[k]; ok && v != "" {
			return v
		}
		return s
	}
	for _, r := range runs {
		for i := range r.Marks {
			mk := &r.Marks[i]
			if mk.manualID == nil {
				continue
			}
			m := manuals[*mk.manualID]
			if m == nil {
				continue
			}
			how := &CkHow{Manual: *mk.manualID, Title: text(trKey{"training", *mk.manualID, "title"}, m.title)}
			if mk.manualStep != nil {
				for n, st := range m.steps {
					if st.ID == *mk.manualStep {
						s := st.ID
						how.Step, how.StepNo, how.StepTitle = &s, n+1, text(trKey{"training_step", st.ID, "title"}, st.Title)
					}
				}
			}
			mk.How = how
		}
	}
	return nil
}
