package app

import (
	"context"
	"sort"
	"time"

	"github.com/brianabc121/waimai/internal/help"
)

// Experience (docs/HELPER_GROW_DESIGN.md §7.4, ZS60): when the model is
// asked, the server gives it at most three phrases most like the question
// that people asked before, and the entry each wanted in the end, and puts
// those entries with the candidates. Only the strong signs and the words in
// use are experience (helper_learn.go); the model still only picks (ZS21) and
// what it says is still checked (ZS22).

// helperExp is one phrase and the entry it wanted.
type helperExp struct {
	id       int64
	lang     string
	phrase   string
	entry    string
	strength int
}

const (
	// helperExpLook: how often a process reads the experience again
	helperExpLook = 10 * time.Minute
	// helperExpAlike: how alike a phrase is to the question's core to be
	// given (help.Similar)
	helperExpAlike = 0.5
	helperExpGiven = 3
)

func (a *App) helperExps(ctx context.Context) map[string][]helperExp {
	p := a.helper
	p.expMu.Lock()
	defer p.expMu.Unlock()
	if p.exp != nil && time.Since(p.expAt) < helperExpLook {
		return p.exp
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), helperReadFor)
	defer cancel()
	rows, err := a.DB.Query(ctx, `SELECT id, side, lang, phrase, entry_id, strength FROM helper_exp`)
	if err != nil {
		return p.exp
	}
	defer rows.Close()
	out := map[string][]helperExp{}
	for rows.Next() {
		var x helperExp
		var side string
		if err := rows.Scan(&x.id, &side, &x.lang, &x.phrase, &x.entry, &x.strength); err != nil {
			return p.exp
		}
		out[side] = append(out[side], x)
	}
	if rows.Err() != nil {
		return p.exp
	}
	p.exp, p.expAt = out, time.Now()
	return out
}

// helperExpStale: read the experience again at the next ask.
func (a *App) helperExpStale() {
	a.helper.expMu.Lock()
	a.helper.expAt = time.Time{}
	a.helper.expMu.Unlock()
}

// helperExpFor is the experience most like a question, of its side: the
// question's language first, then the more alike, then the stronger; the
// entries that are no longer the side's left out.
func (a *App) helperExpFor(ctx context.Context, ov *help.Overlay, side, lang, q string) []helperExp {
	core := help.PhraseOf(q, nil)
	if core == "" {
		return nil
	}
	type scored struct {
		x helperExp
		f float64
	}
	var got []scored
	for _, x := range a.helperExps(ctx)[side] {
		if f := help.Similar(core, x.phrase); f >= helperExpAlike && help.EntryIn(ov, side, x.entry) != nil {
			got = append(got, scored{x, f})
		}
	}
	sort.SliceStable(got, func(i, j int) bool {
		if (got[i].x.lang == lang) != (got[j].x.lang == lang) {
			return got[i].x.lang == lang
		}
		if got[i].f != got[j].f {
			return got[i].f > got[j].f
		}
		return got[i].x.strength > got[j].x.strength
	})
	var out []helperExp
	for _, s := range got {
		if len(out) >= helperExpGiven {
			break
		}
		out = append(out, s.x)
	}
	return out
}

// helperExpUsed: those given were picked now (90 days unpicked, they go).
func (a *App) helperExpUsed(ctx context.Context, xs []helperExp) error {
	if len(xs) == 0 {
		return nil
	}
	ids := make([]int64, len(xs))
	for i, x := range xs {
		ids[i] = x.id
	}
	_, err := a.DB.Exec(ctx, `UPDATE helper_exp SET last_used_at = now() WHERE id = ANY($1)`, ids)
	return err
}
