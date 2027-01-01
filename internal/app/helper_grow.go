package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/brianabc121/waimai/internal/help"
)

// The 成长 tab of the platform's page of the helper (docs/HELPER_GROW_DESIGN.md
// 第 12 节, 18 节 1.): twelve weeks of how the helper did and of the signals
// kept for it to learn from, the walks that found no place to light up and
// 👎 按钮不在那. The first batch only keeps and counts: nothing is learned
// yet, and the weekly report has only its numbers.

// HelperGrowWeek is one week from its Monday: the questions (as the 概况 tab
// counts them) and the signals of ZS51–ZS55.
type HelperGrowWeek struct {
	Week string `json:"week"`
	// Asks, Sure (the browser opened its card at once), Found (带我去 walked
	// to its end), Model (the model was asked), Card (an answer the helper
	// wrote, in trial, was given), Missed (not found, as the 没找到的问题 tab
	// has them)
	Asks   int `json:"asks"`
	Sure   int `json:"sure"`
	Found  int `json:"found"`
	Model  int `json:"model"`
	Card   int `json:"card"`
	Missed int `json:"missed"`
	// "刚才问的是这个吗？" of the questions and of the look-ups
	TaughtYes  int `json:"taught_yes"`
	TaughtNo   int `json:"taught_no"`
	TaughtSeen int `json:"taught_seen"`
	Wrong      int `json:"wrong"`
	Support    int `json:"support"`
	// typed in the panel, and of those with nothing pressed
	Picks    int `json:"picks"`
	Unpicked int `json:"unpicked"`
	// 带我去: all, walked to the end, a place not on the page
	Walks       int `json:"walks"`
	WalkDone    int `json:"walk_done"`
	WalkMissing int `json:"walk_missing"`
	// what the model cost, of all sides (null with a side picked)
	CostUSD *float64 `json:"cost_usd"`
	// what the nights learned (第三批下, the report of ZS79), of all sides:
	// things learned, things everyone's now (out of a trial, a watch),
	// taken back (did badly, or gone from the catalog), held
	Learned   int `json:"learned"`
	Promoted  int `json:"promoted"`
	Withdrawn int `json:"withdrawn"`
	Held      int `json:"held"`
}

// HelperGrowRef is an entry (and a place of its steps) of a list of the tab.
type HelperGrowRef struct {
	Side   string `json:"side"`
	Entry  string `json:"entry"`
	Title  string `json:"title"`
	Anchor string `json:"anchor,omitempty"`
	N      int    `json:"n"`
	People int    `json:"people"`
}

// HelperGrow is the tab. The maps and lists are of the last 30 days.
type HelperGrow struct {
	Weeks    []HelperGrowWeek `json:"weeks"`
	Ended    map[string]int   `json:"ended"`
	Wrong    map[string]int   `json:"wrong"`
	Taught   map[string]int   `json:"taught"`
	Broken   []HelperGrowRef  `json:"broken"`
	NoButton []HelperGrowRef  `json:"no_button"`
	// Since: the first signal kept; Learning: whether the helper learns
	// from them (HELPER_LEARN_ON), at LearnAt in Manila; LastRun: the last
	// night's learning
	Since    *time.Time      `json:"since"`
	Learning bool            `json:"learning"`
	LearnAt  string          `json:"learn_at"`
	LastRun  *HelperLearnRun `json:"last_run"`
	// the weekly check (ZS78): the last, and whether the learning stopped
	// for a while (until the platform's 看过了，继续学), and what came out worse
	// in the checks that stopped it: the last one may have been fine (review
	// 1184f67 F31-18); the report's (ZS79) wishes most wanted and how many the
	// week's list put down new
	Weekly    *HelperWeekly `json:"weekly"`
	Frozen    bool          `json:"frozen"`
	FrozenWhy []string      `json:"frozen_why"`
	TopWishes []*HelperWish `json:"top_wishes"`
	FixesNew  int           `json:"fixes_new"`
}

const (
	helperGrowWeeks = 12
	helperGrowList  = 10
)

// HelperGrowOf reads the tab, of one side or all ("").
func (a *App) HelperGrowOf(ctx context.Context, side string) (*HelperGrow, error) {
	if side != "" && !slices.Contains(help.Sides, side) {
		return nil, ErrValidation("side is one of customer, merchant, hq, work, admin")
	}
	// the weeks are Manila's, as the nights' days are (review 1184f67 B57c-24)
	now := time.Now().In(manilaZone())
	monday := time.Date(now.Year(), now.Month(), now.Day()-(int(now.Weekday())+6)%7, 0, 0, 0, 0, manilaZone())
	from := monday.AddDate(0, 0, -7*(helperGrowWeeks-1))
	out := &HelperGrow{Ended: map[string]int{}, Wrong: map[string]int{}, Taught: map[string]int{}, Broken: []HelperGrowRef{}, NoButton: []HelperGrowRef{}}
	at := map[string]*HelperGrowWeek{}
	for i := 0; i < helperGrowWeeks; i++ {
		k := from.AddDate(0, 0, 7*i).Format(time.DateOnly)
		out.Weeks = append(out.Weeks, HelperGrowWeek{Week: k})
	}
	for i := range out.Weeks {
		at[out.Weeks[i].Week] = &out.Weeks[i]
	}
	each := func(sql string, scan func(w *HelperGrowWeek) []any) error {
		rows, err := a.DB.Query(ctx, sql, from, side)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var wk time.Time
			var into HelperGrowWeek
			if err := rows.Scan(append([]any{&wk}, scan(&into)...)...); err != nil {
				return err
			}
			w := at[wk.Format(time.DateOnly)]
			if w == nil {
				continue
			}
			dst, src := scan(w), scan(&into)
			for i := range dst {
				*dst[i].(*int) += *src[i].(*int)
			}
		}
		return rows.Err()
	}
	if err := each(`SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Manila')::date, count(*), count(*) FILTER (WHERE local_why = 'sure'),
			count(*) FILTER (WHERE result = 'found'), count(*) FILTER (WHERE via = 'model'), count(*) FILTER (WHERE via = 'card'), count(*) FILTER (WHERE `+helperMissed+`),
			count(*) FILTER (WHERE taught = 'yes'), count(*) FILTER (WHERE taught = 'no'), count(*) FILTER (WHERE taught = 'seen'),
			count(*) FILTER (WHERE wrong <> ''), count(*) FILTER (WHERE support_as <> '')
		FROM helper_asks WHERE created_at >= $1 AND ($2 = '' OR side = $2) GROUP BY 1`,
		func(w *HelperGrowWeek) []any {
			return []any{&w.Asks, &w.Sure, &w.Found, &w.Model, &w.Card, &w.Missed, &w.TaughtYes, &w.TaughtNo, &w.TaughtSeen, &w.Wrong, &w.Support}
		}); err != nil {
		return nil, err
	}
	if err := each(`SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Manila')::date, count(*) FILTER (WHERE taught = ''), count(*) FILTER (WHERE taught = '' AND entry_id = ''),
			count(*) FILTER (WHERE taught = 'yes'), count(*) FILTER (WHERE taught = 'no'), count(*) FILTER (WHERE taught = 'seen')
		FROM helper_picks WHERE created_at >= $1 AND ($2 = '' OR side = $2) GROUP BY 1`,
		func(w *HelperGrowWeek) []any {
			return []any{&w.Picks, &w.Unpicked, &w.TaughtYes, &w.TaughtNo, &w.TaughtSeen}
		}); err != nil {
		return nil, err
	}
	if err := each(`SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Manila')::date, count(*), count(*) FILTER (WHERE ended = 'done'), count(*) FILTER (WHERE ended = 'missing')
		FROM helper_walks WHERE created_at >= $1 AND ($2 = '' OR side = $2) GROUP BY 1`,
		func(w *HelperGrowWeek) []any { return []any{&w.Walks, &w.WalkDone, &w.WalkMissing} }); err != nil {
		return nil, err
	}
	// the cost is the model's of every side: a call knows no side
	if side == "" {
		for i := range out.Weeks {
			out.Weeks[i].CostUSD = new(float64)
		}
		rows, err := a.DB.Query(ctx, `SELECT date_trunc('week', created_at AT TIME ZONE 'Asia/Manila')::date, COALESCE(sum(cost_usd), 0)::float8
			FROM ai_calls WHERE feature = 'helper' AND ref_kind <> 'helper_eval' AND created_at >= $1 GROUP BY 1`, from)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var wk time.Time
			var c float64
			if err := rows.Scan(&wk, &c); err != nil {
				rows.Close()
				return nil, err
			}
			if w := at[wk.Format(time.DateOnly)]; w != nil {
				*w.CostUSD += c
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	// the last 30 days: how walks ended, what was wrong, "是这里吗"
	counts := func(m map[string]int, sql string) error {
		rows, err := a.DB.Query(ctx, sql, side)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var n int
			if err := rows.Scan(&k, &n); err != nil {
				return err
			}
			m[k] += n
		}
		return rows.Err()
	}
	for _, x := range []struct {
		m   map[string]int
		sql string
	}{
		{out.Ended, `SELECT ended, count(*) FROM helper_walks WHERE created_at >= current_date - 29 AND ($1 = '' OR side = $1) GROUP BY 1`},
		{out.Wrong, `SELECT wrong, count(*) FROM helper_asks WHERE created_at >= current_date - 29 AND wrong <> '' AND ($1 = '' OR side = $1) GROUP BY 1`},
		{out.Taught, `SELECT taught, count(*) FROM helper_asks WHERE created_at >= current_date - 29 AND taught <> '' AND ($1 = '' OR side = $1) GROUP BY 1`},
		{out.Taught, `SELECT taught, count(*) FROM helper_picks WHERE created_at >= current_date - 29 AND taught <> '' AND ($1 = '' OR side = $1) GROUP BY 1`},
	} {
		if err := counts(x.m, x.sql); err != nil {
			return nil, err
		}
	}
	// the walks that found no place to light up, and 👎 按钮不在那: for the
	// people who write the code (the improvement list of the third batch)
	list := func(sql string) ([]HelperGrowRef, error) {
		rows, err := a.DB.Query(ctx, sql, side, helperGrowList)
		if err != nil {
			return nil, err
		}
		out := []HelperGrowRef{}
		for rows.Next() {
			var r HelperGrowRef
			if err := rows.Scan(&r.Side, &r.Entry, &r.Anchor, &r.N, &r.People); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for i := range out {
			out[i].Title = a.helperRef(ctx, out[i].Side, out[i].Entry).Title
		}
		return out, nil
	}
	var err error
	if out.Broken, err = list(`SELECT side, entry_id, anchor, count(*), count(DISTINCT COALESCE(account_kind || ':' || account_id, 'd:' || NULLIF(device, ''), 'w:' || id))
		FROM helper_walks WHERE created_at >= current_date - 29 AND ended = 'missing' AND ($1 = '' OR side = $1)
		GROUP BY 1, 2, 3 ORDER BY 4 DESC, 2, 3 LIMIT $2`); err != nil {
		return nil, err
	}
	if out.NoButton, err = list(`SELECT side, entries[1], '', count(*), count(DISTINCT COALESCE(account_kind || ':' || account_id, 'd:' || NULLIF(device, ''), 'a:' || id))
		FROM helper_asks WHERE created_at >= current_date - 29 AND wrong = 'no_button' AND COALESCE(entries[1], '') <> '' AND ($1 = '' OR side = $1)
		GROUP BY 1, 2 ORDER BY 4 DESC, 2 LIMIT $2`); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT LEAST((SELECT min(created_at) FROM helper_picks), (SELECT min(created_at) FROM helper_walks),
			(SELECT min(created_at) FROM helper_asks WHERE taught <> '' OR wrong <> '' OR support_as <> ''))`).Scan(&out.Since); err != nil {
		return nil, err
	}
	cfg := a.helperCfg()
	out.Learning = cfg.HelperLearnOn != "false"
	learnAt, _ := parseHelperLearnAt(cfg.HelperLearnAt)
	out.LearnAt = fmt.Sprintf("%02d:%02d", learnAt/60, learnAt%60)
	if out.LastRun, err = a.helperLastRun(ctx); err != nil {
		return nil, err
	}
	if err := a.helperGrowLearned(ctx, from, at); err != nil {
		return nil, err
	}
	if out.Weekly, err = a.helperLastWeekly(ctx); err != nil {
		return nil, err
	}
	if out.Frozen, out.FrozenWhy, err = a.helperFrozenFor(ctx); err != nil {
		return nil, err
	}
	wishes, err := a.HelperWishesOf(ctx, side, "")
	if err != nil {
		return nil, err
	}
	out.TopWishes = []*HelperWish{}
	for _, w := range wishes {
		if (w.Status == "new" || w.Status == "planned") && len(out.TopWishes) < 5 {
			w.Asked = nil
			out.TopWishes = append(out.TopWishes, w)
		}
	}
	if out.Weekly != nil {
		out.FixesNew = out.Weekly.Check.Fixes
	}
	return out, nil
}

// helperGrowLearned adds what each night learned to its week.
func (a *App) helperGrowLearned(ctx context.Context, from time.Time, at map[string]*HelperGrowWeek) error {
	rows, err := a.DB.Query(ctx, `SELECT date_trunc('week', day)::date, counts FROM helper_learn_runs WHERE kind = 'night' AND day >= $1`, from.Format(time.DateOnly))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var wk time.Time
		var cb []byte
		if err := rows.Scan(&wk, &cb); err != nil {
			return err
		}
		w := at[wk.Format(time.DateOnly)]
		if w == nil {
			continue
		}
		var c map[string]int
		_ = json.Unmarshal(cb, &c)
		w.Learned += c["word"] + c["order"] + c["card"] + c["tip"]
		w.Promoted += c["promoted"] + c["live"]
		w.Withdrawn += c["withdrawn"] + c["gone"]
		// each thing held once, the night it was first: it is tried again every
		// night (review 1184f67 B57c-25)
		w.Held += c["held_new"]
	}
	return rows.Err()
}
