package app

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/help"
)

// What the helper learned, on the 成长 tab (docs/HELPER_GROW_DESIGN.md 第 12
// 节 1., 效果图 04、05): every thing learned, held or taken back, where it came
// from and each check's answer; the platform withdraws (not learned again
// for 90 days), locks (never withdrawn by itself) and restores (in use, as
// the platform says) them (ZS72).

// HelperLearned is one thing of the list.
type HelperLearned struct {
	ID      int64            `json:"id"`
	Side    string           `json:"side"`
	Lang    string           `json:"lang"`
	Kind    string           `json:"kind"`
	Phrase  string           `json:"phrase"`
	Entries []HelperEntryRef `json:"entries"`
	// Status: checking, hold, watch, live, withdrawn, merged; Why: what held
	// it or took it back; Red: held as suspect (ZS70)
	Status string `json:"status"`
	Why    string `json:"why"`
	// WhyEntry: held for leading to another entry already, that one; for
	// saying what a card says already, that card
	WhyEntry    *HelperEntryRef `json:"why_entry,omitempty"`
	Red         bool            `json:"red"`
	Locked      bool            `json:"locked"`
	People      float64         `json:"people"`
	Stores      int             `json:"stores"`
	Uses        int             `json:"uses"`
	Good        int             `json:"good"`
	Bad         int             `json:"bad"`
	Withdrawals int             `json:"withdrawals"`
	LiveAt      *time.Time      `json:"live_at"`
	WatchUntil  *time.Time      `json:"watch_until"`
	CoolUntil   *time.Time      `json:"cool_until"`
	By          string          `json:"by"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
	// of an answer (第三批, ZS59): the card the helper wrote; Trial how its
	// trial goes (ZS74), till TrialUntil; WaitUntil: waiting for the
	// platform's 用上 till then (ZS80)
	Card       *HelperLearnedCard `json:"card,omitempty"`
	Trial      *help.TrialCount   `json:"trial,omitempty"`
	TrialUntil *time.Time         `json:"trial_until,omitempty"`
	WaitUntil  *time.Time         `json:"wait_until,omitempty"`
	// of a tip (第三批下, ZS61): what it says on its page (the phrase), in
	// Chinese, and its id among the tips
	Tip   string `json:"tip,omitempty"`
	TipID string `json:"tip_id,omitempty"`
}

// HelperLearnedCard is the card of an answer learned, as it reads.
type HelperLearnedCard struct {
	ID      int64             `json:"id"`
	EntryID string            `json:"entry_id"`
	Title   map[string]string `json:"title"`
	Say     map[string]string `json:"say"`
}

// HelperLearnedList is the list, and how many there are of each status.
type HelperLearnedList struct {
	Items  []HelperLearned `json:"items"`
	Counts map[string]int  `json:"counts"`
}

// HelperLearnedOf is one with where it came from (效果图 05).
type HelperLearnedOf struct {
	HelperLearned
	Count help.Count `json:"count"`
	// Chose: of an order, how many people chose each entry last
	Chose  map[string]float64 `json:"chose"`
	Checks learnChecks        `json:"checks"`
	// Asked: a few of the questions it came from, as kept (their words go
	// after 30 days)
	Asked []HelperLearnedAsk `json:"asked"`
}

// HelperLearnedAsk is one of the questions a thing came from.
type HelperLearnedAsk struct {
	Text string    `json:"text"`
	Page string    `json:"page"`
	At   time.Time `json:"at"`
}

const helperLearnedRows = 300

const helperLearnedCols = `l.id, l.side, l.lang, l.kind, l.phrase, l.entries, l.status, l.why, l.red, l.locked, l.evidence, l.uses, l.good, l.bad, l.withdrawals,
	l.live_at, l.watch_until, l.cool_until, COALESCE(u.display_name, ''), l.created_at, l.updated_at, l.checks, l.trial, l.trial_until, l.wait_until,
	COALESCE(c.id, 0), COALESCE(c.title, '{}'), COALESCE(c.say, '{}')`

const helperLearnedFrom = ` FROM helper_learned l LEFT JOIN users u ON u.id = l.by_admin LEFT JOIN helper_cards c ON c.learned_id = l.id`

// learnedRead is a thing learned as read, before what it refers to is looked up.
type learnedRead struct {
	HelperLearnedOf
	entries []string
}

func scanLearned(r interface{ Scan(...any) error }) (*learnedRead, error) {
	var x learnedRead
	var ev, ch, trial, title, say []byte
	var card int64
	if err := r.Scan(&x.ID, &x.Side, &x.Lang, &x.Kind, &x.Phrase, &x.entries, &x.Status, &x.Why, &x.Red, &x.Locked, &ev, &x.Uses, &x.Good, &x.Bad, &x.Withdrawals,
		&x.LiveAt, &x.WatchUntil, &x.CoolUntil, &x.By, &x.CreatedAt, &x.UpdatedAt, &ch, &trial, &x.TrialUntil, &x.WaitUntil, &card, &title, &say); err != nil {
		return nil, err
	}
	if card > 0 {
		x.Card = &HelperLearnedCard{ID: card, EntryID: help.PlatformID(x.Side, card)}
		_ = json.Unmarshal(title, &x.Card.Title)
		_ = json.Unmarshal(say, &x.Card.Say)
	}
	if x.Kind == "card" || x.Kind == "choose" {
		var t help.TrialCount
		if json.Unmarshal(trial, &t) == nil && t.Round > 0 {
			x.Trial = &t
		}
	}
	var e learnEvidence
	_ = json.Unmarshal(ev, &e)
	_ = json.Unmarshal(ch, &x.Checks)
	x.Count, x.Chose, x.Asked = e.Count, e.Chose, []HelperLearnedAsk{}
	x.People = e.Count.People
	x.Stores = e.Count.Merchants
	if x.Side == "customer" {
		x.Stores = e.Count.Devices
	}
	if x.Chose == nil {
		x.Chose = map[string]float64{}
	}
	return &x, nil
}

// learnedRefs fills in what a thing learned refers to, by its name: after the
// rows are read, with their connection given back. What an entry is called is
// read from the base now and then, and each page of the list held one
// connection and wanted a second (review 1184f67 B57a-9).
func (a *App) learnedRefs(ctx context.Context, x *learnedRead) *HelperLearnedOf {
	if x.Why != "" && x.Why == x.Checks.Conflict {
		r := a.helperRef(ctx, x.Side, x.Why)
		x.WhyEntry = &r
	} else if x.Why == "same" && x.Checks.Same != "" && x.Checks.Same != "ok" {
		// the card that says it already, by its title (review 1184f67 F31-17)
		r := a.helperRef(ctx, x.Side, x.Checks.Same)
		x.WhyEntry = &r
	}
	x.Entries = []HelperEntryRef{}
	for _, id := range x.entries {
		x.Entries = append(x.Entries, a.helperRef(ctx, x.Side, id))
	}
	if x.Kind == "tip" && len(x.entries) > 0 {
		if say, ok := help.AutoTipText(help.EntryOf(x.Side, x.entries[0]), x.Phrase); ok {
			x.Tip, x.TipID = say["zh"], help.AutoTipID(x.Side, x.ID)
		}
	}
	return &x.HelperLearnedOf
}

// HelperLearnedOfAll lists what was learned, the latest first: of a side,
// a status, a language and a kind ("" any).
func (a *App) HelperLearnedOfAll(ctx context.Context, side, status, lang, kind string) (*HelperLearnedList, error) {
	if side != "" && !slices.Contains(help.Sides, side) {
		return nil, ErrValidation("side is one of customer, merchant, hq, work, admin")
	}
	out := &HelperLearnedList{Items: []HelperLearned{}, Counts: map[string]int{}}
	rows, err := a.DB.Query(ctx, `SELECT `+helperLearnedCols+helperLearnedFrom+`
		WHERE ($1 = '' OR l.side = $1) AND ($2 = '' OR l.status = $2) AND ($3 = '' OR l.lang = $3) AND ($4 = '' OR l.kind = $4)
		ORDER BY l.updated_at DESC, l.id DESC LIMIT $5`, side, status, lang, kind, helperLearnedRows)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*learnedRead, error) { return scanLearned(r) })
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		out.Items = append(out.Items, a.learnedRefs(ctx, x).HelperLearned)
	}
	crow, err := a.DB.Query(ctx, `SELECT status, count(*)::int FROM helper_learned WHERE ($1 = '' OR side = $1) AND ($2 = '' OR lang = $2) AND ($3 = '' OR kind = $3) GROUP BY 1`,
		side, lang, kind)
	if err != nil {
		return nil, err
	}
	defer crow.Close()
	for crow.Next() {
		var s string
		var n int
		if err := crow.Scan(&s, &n); err != nil {
			return nil, err
		}
		out.Counts[s] = n
	}
	return out, crow.Err()
}

// HelperLearnedOne is one thing with where it came from.
func (a *App) HelperLearnedOne(ctx context.Context, id int64) (*HelperLearnedOf, error) {
	row, err := scanLearned(a.DB.QueryRow(ctx, `SELECT `+helperLearnedCols+helperLearnedFrom+` WHERE l.id = $1`, id))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x := a.learnedRefs(ctx, row)
	var ev learnEvidence
	var raw []byte
	if err := a.DB.QueryRow(ctx, `SELECT evidence FROM helper_learned WHERE id = $1`, id).Scan(&raw); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(raw, &ev)
	rows, err := a.DB.Query(ctx, `SELECT text_veiled, page, created_at FROM helper_asks WHERE id = ANY($1) AND text_veiled <> ''
		UNION ALL SELECT q_veiled, page, created_at FROM helper_picks WHERE id = ANY($2) AND q_veiled <> '' ORDER BY 3 DESC`, ev.Asks, ev.Picks)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var q HelperLearnedAsk
		if err := rows.Scan(&q.Text, &q.Page, &q.At); err != nil {
			return nil, err
		}
		if !seen[q.Text] { // the same words asked again are one example
			seen[q.Text] = true
			x.Asked = append(x.Asked, q)
		}
	}
	return x, rows.Err()
}

// HelperLearnedAct is what the platform does to a thing learned: withdraw,
// lock, unlock, restore, or use (what waits for the platform's 用上, ZS80).
func (a *App) HelperLearnedAct(ctx context.Context, by, id int64, act string) (*HelperLearnedOf, error) {
	var status string
	var locked bool
	if err := a.DB.QueryRow(ctx, `SELECT status, locked FROM helper_learned WHERE id = $1`, id).Scan(&status, &locked); isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	bad := ErrValidation("it cannot be done to this one now")
	switch act {
	case "withdraw":
		if status == "withdrawn" || status == "merged" {
			return nil, bad
		}
		if err := a.helperWithdraw(ctx, id, "admin", false, by); err != nil {
			return nil, err
		}
	case "lock", "unlock":
		if status != "watch" && status != "live" {
			return nil, bad
		}
		if _, err := a.DB.Exec(ctx, `UPDATE helper_learned SET locked = $2, by_admin = $3, updated_at = now() WHERE id = $1`, id, act == "lock", nullID(by)); err != nil {
			return nil, err
		}
	case "use":
		if status != "waiting" {
			return nil, bad
		}
		if _, err := a.DB.Exec(ctx, `UPDATE helper_learned SET by_admin = $2 WHERE id = $1`, id, nullID(by)); err != nil {
			return nil, err
		}
		if _, err := a.helperLearnApply(ctx, id, nil); err != nil {
			return nil, err
		}
	case "restore":
		if status != "withdrawn" && status != "hold" {
			return nil, bad
		}
		if _, err := a.helperLearnApply(ctx, id, &by); err != nil {
			return nil, err
		}
	default:
		return nil, ErrValidation("act is withdraw, lock, unlock, restore or use")
	}
	return a.HelperLearnedOne(ctx, id)
}

// helperLastRun is the last learning's.
func (a *App) helperLastRun(ctx context.Context) (*HelperLearnRun, error) {
	var r HelperLearnRun
	var counts, held []byte
	err := a.DB.QueryRow(ctx, `SELECT id, day::text, started_at, ended_at, counts, held FROM helper_learn_runs WHERE kind = 'night' ORDER BY day DESC, id DESC LIMIT 1`).
		Scan(&r.ID, &r.Day, &r.Started, &r.Ended, &counts, &held)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(counts, &r.Counts)
	_ = json.Unmarshal(held, &r.Held)
	return &r, nil
}

// HelperMissLearn is what the learning made of a group of questions not
// found (第 12 节 2. “小河马在学”): the thing learned of its phrase, or how many
// more people it wants.
type HelperMissLearn struct {
	ID     int64           `json:"id,omitempty"`
	Kind   string          `json:"kind,omitempty"`
	Status string          `json:"status,omitempty"`
	Why    string          `json:"why,omitempty"`
	Entry  *HelperEntryRef `json:"entry,omitempty"`
	Short  float64         `json:"short"`
	Phrase string          `json:"phrase"`
}

// helperMissLearn fills in each group's.
func (a *App) helperMissLearn(ctx context.Context, ms []*HelperMiss) error {
	if len(ms) == 0 {
		return nil
	}
	need := helperLearnLimitsFor(a.helperCfg().HelperLearnLimits).People
	phrases := make([]string, len(ms))
	for i, m := range ms {
		phrases[i] = help.PhraseOf(m.Text, nil)
	}
	type got struct {
		id                int64
		kind, status, why string
		entries           []string
	}
	byKey := map[[2]string]got{}
	rows, err := a.DB.Query(ctx, `SELECT side, phrase, id, kind, status, why, entries FROM helper_learned WHERE phrase = ANY($1) AND kind IN ('word', 'order', 'card', 'choose')
		ORDER BY (status IN ('watch', 'live')) , updated_at`, phrases)
	if err != nil {
		return err
	}
	for rows.Next() {
		var side, phrase string
		var g got
		if err := rows.Scan(&side, &phrase, &g.id, &g.kind, &g.status, &g.why, &g.entries); err != nil {
			rows.Close()
			return err
		}
		byKey[[2]string{side, phrase}] = g // the one in use last, so it wins
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// an answer the night wrote of a group alike, or a wish (第三批): by the
	// words, as the night puts questions together
	type alikeRow struct {
		got
		side, phrase string
	}
	var alikes []alikeRow
	arows, err := a.DB.Query(ctx, `SELECT side, phrase, id, kind, status, why, entries FROM helper_learned WHERE kind IN ('card', 'choose') AND status NOT IN ('merged')
		UNION ALL SELECT side, phrase, id, 'wish', status, '', '{}' FROM helper_wishes ORDER BY 4 DESC, 3 DESC LIMIT 1000`)
	if err != nil {
		return err
	}
	for arows.Next() {
		var x alikeRow
		if err := arows.Scan(&x.side, &x.phrase, &x.id, &x.kind, &x.status, &x.why, &x.entries); err != nil {
			arows.Close()
			return err
		}
		alikes = append(alikes, x)
	}
	arows.Close()
	if err := arows.Err(); err != nil {
		return err
	}
	for i, m := range ms {
		l := &HelperMissLearn{Phrase: phrases[i]}
		g, ok := byKey[[2]string{m.Side, phrases[i]}]
		if !ok || phrases[i] == "" {
			for _, x := range alikes {
				if x.side == m.Side && help.AlikeAny(m.Text, x.phrase) {
					g, ok = x.got, true
					break
				}
			}
			if ok && phrases[i] == "" {
				l.Phrase = m.Text
			}
		}
		if ok {
			l.ID, l.Kind, l.Status, l.Why = g.id, g.kind, g.status, g.why
			if len(g.entries) > 0 {
				r := a.helperRef(ctx, m.Side, g.entries[0])
				l.Entry = &r
			}
		} else {
			best := 0.0
			for _, t := range m.Taught {
				best = max(best, float64(t.People))
			}
			l.Short = max(0, float64(need)-best)
		}
		m.Learn = l
	}
	return nil
}
