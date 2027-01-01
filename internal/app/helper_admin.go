package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/help"
)

// The platform's page of the helper, "系统 → 功能助手" (docs/HELPER_DESIGN.md
// §13, 第四批上): how it is used (概况), the questions it did not find
// (没找到的问题), the entries people had to ask for most (最难找的地方), the
// platform's own words, answers and "没有" (同义词和答案, §11.4 ZS28), the
// switches (设置) and how the tips do (提示, §12.9 ZS47). Nothing here is
// money (§15).

// helperPlatform keeps what the platform added, as the catalog is served
// with it: read again when the version in helper_platform moved (another
// process saved something), looked at once in a while.
type helperPlatform struct {
	mu sync.Mutex
	v  int64
	ov *help.Overlay
	at time.Time
	// failed: when it could not be read last: everybody asking waited for a
	// read of their own, one after the other (review 1184f67 B57a-4)
	failed time.Time
	// the experience the model is given (helper_exp.go), read once in a while
	expMu sync.Mutex
	exp   map[string][]helperExp
	expAt time.Time
}

// helperLook is how often a process looks whether the platform changed
// something; the one that saved reads it at once.
const helperLook = 15 * time.Second

// helperReadFor is how long reading it may take.
const helperReadFor = 5 * time.Second

// helperOverlay is what the platform added, nil when nothing.
func (a *App) helperOverlay(ctx context.Context) *help.Overlay {
	p := a.helper
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ov != nil && time.Since(p.at) < helperLook || time.Since(p.failed) < helperLook {
		return p.ov
	}
	// read for everybody, not for the request that happens to come first: it
	// may go away in the middle (review bea0966 B57b-11)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), helperReadFor)
	defer cancel()
	var v int64
	if err := a.DB.QueryRow(ctx, `SELECT v FROM helper_platform WHERE id = 1`).Scan(&v); err != nil {
		p.failed = time.Now()
		return p.ov
	}
	at := time.Now()
	if p.ov != nil && v == p.v {
		p.at = at
		return p.ov
	}
	ov, err := a.readHelperOverlay(ctx)
	if err != nil {
		p.failed = time.Now()
		return p.ov // read again in a while, or once something is saved
	}
	ov.Version = strconv.FormatInt(v, 10)
	p.v, p.ov, p.at = v, ov, at
	return ov
}

// helperSaved: the platform changed something; every process reads it again
// (this one at once, by helperCommit).
func (a *App) helperSaved(ctx context.Context, q Querier) error {
	_, err := q.Exec(ctx, `UPDATE helper_platform SET v = v + 1 WHERE id = 1`)
	return err
}

// helperCommit commits a change of the platform's and has this process
// read it at the next ask.
func (a *App) helperCommit(ctx context.Context, tx pgx.Tx) error {
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	a.helperStale()
	return nil
}

// helperStale: this process reads what the platform added at the next ask.
func (a *App) helperStale() {
	a.helper.mu.Lock()
	a.helper.at, a.helper.failed = time.Time{}, time.Time{}
	a.helper.mu.Unlock()
}

func (a *App) readHelperOverlay(ctx context.Context) (*help.Overlay, error) {
	return a.readHelperOverlaySkip(ctx, 0)
}

// readHelperOverlaySkip is what the platform added without one thing
// learned (its helper_learned row skip): what the weekly check tries, to
// see which thing learned lost a test sentence (docs/HELPER_GROW_DESIGN.md ZS78).
func (a *App) readHelperOverlaySkip(ctx context.Context, skip int64) (*help.Overlay, error) {
	ov := &help.Overlay{Words: map[string]map[string]map[string][]string{}, Entries: map[string][]help.Entry{}, Paused: map[string]bool{},
		Tips: map[string][]help.Tip{}, Texts: map[string]help.Text{}, Order: map[string][]help.Order{}}
	rows, err := a.DB.Query(ctx, `SELECT side, entry_id, lang, word FROM helper_words WHERE learned_id IS DISTINCT FROM $1 ORDER BY id`, skip)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var side, entry, lang, word string
		if err := rows.Scan(&side, &entry, &lang, &word); err != nil {
			rows.Close()
			return nil, err
		}
		if ov.Words[side] == nil {
			ov.Words[side] = map[string]map[string][]string{}
		}
		if ov.Words[side][entry] == nil {
			ov.Words[side][entry] = map[string][]string{}
		}
		ov.Words[side][entry][lang] = append(ov.Words[side][entry][lang], word)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the orders learned (docs/HELPER_GROW_DESIGN.md ZS58)
	orows, err := a.DB.Query(ctx, `SELECT side, lang, phrase, entries FROM helper_learned WHERE kind = 'order' AND status IN ('watch', 'live') AND id <> $1 ORDER BY id`, skip)
	if err != nil {
		return nil, err
	}
	for orows.Next() {
		var side string
		var o help.Order
		if err := orows.Scan(&side, &o.Lang, &o.Phrase, &o.Entries); err != nil {
			orows.Close()
			return nil, err
		}
		ov.Order[side] = append(ov.Order[side], o)
	}
	orows.Close()
	if err := orows.Err(); err != nil {
		return nil, err
	}
	cards, err := a.helperCards(ctx, "")
	if err != nil {
		return nil, err
	}
	ov.Trials, ov.Wishes = map[string][]help.Trial{}, map[string][]help.Wish{}
	for _, c := range cards {
		switch {
		case skip > 0 && c.LearnedID == skip:
		case c.Src != "auto" || c.LearnedStatus == "watch" || c.LearnedStatus == "live":
			ov.Entries[c.Side] = append(ov.Entries[c.Side], c.entry())
		case c.LearnedStatus == "trial":
			// the answers in trial are not served: the server gives them to
			// half the people who ask like them (docs/HELPER_GROW_DESIGN.md ZS74)
			ov.Trials[c.Side] = append(ov.Trials[c.Side], help.Trial{Entry: c.entry(), Learned: c.LearnedID, Choose: c.LearnedKind == "choose"})
		}
	}
	// what people look for that is not here (ZS63): the helper says it noted it
	wrows, err := a.DB.Query(ctx, `SELECT id, side, lang, phrase FROM helper_wishes WHERE status IN ('new', 'planned') ORDER BY id`)
	if err != nil {
		return nil, err
	}
	for wrows.Next() {
		var w help.Wish
		var side string
		if err := wrows.Scan(&w.ID, &side, &w.Lang, &w.Phrase); err != nil {
			wrows.Close()
			return nil, err
		}
		ov.Wishes[side] = append(ov.Wishes[side], w)
	}
	wrows.Close()
	if err := wrows.Err(); err != nil {
		return nil, err
	}
	tips, err := a.helperOwnTips(ctx, "")
	if err != nil {
		return nil, err
	}
	for i := len(tips) - 1; i >= 0; i-- { // the oldest first
		t := tips[i]
		ov.Tips[t.Side] = append(ov.Tips[t.Side], t.tip())
		ov.Texts[help.PlatformTipKey(t.ID)] = help.Text(t.Text)
	}
	// and the tips the helper wrote (docs/HELPER_GROW_DESIGN.md ZS61)
	if err := a.helperAutoTips(ctx, ov, skip); err != nil {
		return nil, err
	}
	hols, htexts, err := a.helperHolidaysServed(ctx)
	if err != nil {
		return nil, err
	}
	ov.Holidays = hols
	for k, t := range htexts {
		ov.Texts[k] = t
	}
	prow, err := a.DB.Query(ctx, `SELECT tip_id FROM helper_tip_paused`)
	if err != nil {
		return nil, err
	}
	defer prow.Close()
	for prow.Next() {
		var id string
		if err := prow.Scan(&id); err != nil {
			return nil, err
		}
		ov.Paused[id] = true
	}
	return ov, prow.Err()
}

// helperEntry is a side's entry by its id, the platform's own ones too.
func (a *App) helperEntry(ctx context.Context, side, id string) *help.Entry {
	return help.EntryIn(a.helperOverlay(ctx), side, id)
}

// ---- 概况 ----

// HelperCounts: what came of the questions (§13 item 1).
type HelperCounts struct {
	Asks int `json:"asks"`
	// Sure: the browser's first hit answered it and opened at once; Model:
	// the model answered; Card: an answer the helper wrote, in trial, did
	// (review 1184f67 B57a-10); Local: the model was not asked (off, the limit,
	// the budget, it failed or what it said was dropped)
	Sure  int `json:"sure"`
	Model int `json:"model"`
	Card  int `json:"card"`
	Local int `json:"local"`
	// None: the model found nothing among the candidates; Choose: it asked
	// "你想做哪个？"
	None   int `json:"none"`
	Choose int `json:"choose"`
	// Clicked: 带我去 pressed; Found: the way walked to its end (找到率)
	Clicked int `json:"clicked"`
	Found   int `json:"found"`
	Support int `json:"support"`
	Up      int `json:"up"`
	Down    int `json:"down"`
}

func (c *HelperCounts) add(o HelperCounts) {
	c.Asks += o.Asks
	c.Sure += o.Sure
	c.Model += o.Model
	c.Card += o.Card
	c.Local += o.Local
	c.None += o.None
	c.Choose += o.Choose
	c.Clicked += o.Clicked
	c.Found += o.Found
	c.Support += o.Support
	c.Up += o.Up
	c.Down += o.Down
}

// HelperPeriod is one of today, 7 days, 30 days.
type HelperPeriod struct {
	Days int `json:"days"`
	HelperCounts
	CostUSD float64 `json:"cost_usd"`
}

// HelperRow is the counts of one side or one language.
type HelperRow struct {
	Key string `json:"key"`
	HelperCounts
}

// HelperOverview is the 概况 tab.
type HelperOverview struct {
	Periods []HelperPeriod `json:"periods"`
	// of the days asked for: by side, by language, and why the model was not
	// asked
	Days   int            `json:"days"`
	Sides  []HelperRow    `json:"sides"`
	Langs  []HelperRow    `json:"langs"`
	Why    map[string]int `json:"why"`
	Model  bool           `json:"model"`
	Tips   bool           `json:"tips"`
	Budget float64        `json:"budget_usd"`
}

func helperDays(d int) int {
	switch d {
	case 1, 7, 30:
		return d
	}
	return 7
}

// HelperOverview counts the questions of today, 7 and 30 days, and of the
// days asked for by side and language.
func (a *App) HelperOverview(ctx context.Context, days int) (*HelperOverview, error) {
	days = helperDays(days)
	rows, err := a.DB.Query(ctx, `SELECT side, lang, local_why,
			CASE WHEN created_at >= current_date THEN 1 WHEN created_at >= current_date - 6 THEN 7 ELSE 30 END,
			count(*), count(*) FILTER (WHERE local_why = 'sure'), count(*) FILTER (WHERE via = 'model'), count(*) FILTER (WHERE via = 'card'),
			count(*) FILTER (WHERE via = 'local' AND local_why IN ('off', 'limit', 'budget', 'failed', 'dropped')),
			count(*) FILTER (WHERE kind = 'none'), count(*) FILTER (WHERE kind = 'choose'),
			count(*) FILTER (WHERE result IN ('clicked', 'found')), count(*) FILTER (WHERE result = 'found'),
			count(*) FILTER (WHERE result = 'support'), count(*) FILTER (WHERE feedback = 'up'), count(*) FILTER (WHERE feedback = 'down')
		FROM helper_asks WHERE created_at >= current_date - 29 GROUP BY 1, 2, 3, 4`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &HelperOverview{Days: days, Why: map[string]int{}, Periods: []HelperPeriod{{Days: 1}, {Days: 7}, {Days: 30}}}
	sides, langs := map[string]*HelperRow{}, map[string]*HelperRow{}
	for rows.Next() {
		var side, lang, why string
		var bucket int
		var c HelperCounts
		if err := rows.Scan(&side, &lang, &why, &bucket, &c.Asks, &c.Sure, &c.Model, &c.Card, &c.Local, &c.None, &c.Choose, &c.Clicked, &c.Found, &c.Support, &c.Up, &c.Down); err != nil {
			return nil, err
		}
		for i := range out.Periods {
			if bucket <= out.Periods[i].Days {
				out.Periods[i].add(c)
			}
		}
		if bucket > days {
			continue
		}
		for _, x := range []struct {
			m map[string]*HelperRow
			k string
		}{{sides, side}, {langs, lang}} {
			if x.m[x.k] == nil {
				x.m[x.k] = &HelperRow{Key: x.k}
			}
			x.m[x.k].add(c)
		}
		if why != "" && why != "sure" {
			out.Why[why] += c.Asks
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, x := range []struct {
		m   map[string]*HelperRow
		out *[]HelperRow
	}{{sides, &out.Sides}, {langs, &out.Langs}} {
		*x.out = []HelperRow{}
		for _, r := range x.m {
			*x.out = append(*x.out, *r)
		}
		sort.Slice(*x.out, func(i, j int) bool {
			if (*x.out)[i].Asks != (*x.out)[j].Asks {
				return (*x.out)[i].Asks > (*x.out)[j].Asks
			}
			return (*x.out)[i].Key < (*x.out)[j].Key
		})
	}
	// the people's questions, as the day's budget counts them
	// (helperSpentToday): an evaluation says what it cost on its own page, the
	// night's learning in the weekly report
	var c1, c7, c30 float64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(cost_usd) FILTER (WHERE created_at >= current_date), 0)::float8,
			COALESCE(sum(cost_usd) FILTER (WHERE created_at >= current_date - 6), 0)::float8, COALESCE(sum(cost_usd), 0)::float8
		FROM ai_calls WHERE feature = 'helper' AND `+helperPeoplesCalls+` AND created_at >= current_date - 29`).Scan(&c1, &c7, &c30); err != nil {
		return nil, err
	}
	out.Periods[0].CostUSD, out.Periods[1].CostUSD, out.Periods[2].CostUSD = c1, c7, c30
	cfg := a.helperCfg()
	out.Model = cfg.HelperModelOn != "false"
	out.Tips = cfg.HelperTipsOn != "false"
	out.Budget = helperBudget(cfg.HelperDayBudget)
	return out, nil
}

// ---- 没找到的问题 ----

// HelperMiss is a group of alike questions the helper did not find (§13
// item 2): the model found nothing, a 👎, taken to a person, or nothing of
// what was shown pressed. Their words are the veiled ones, and go after 30
// days (ZS26).
type HelperMiss struct {
	Side  string `json:"side"`
	Lang  string `json:"lang"`
	Text  string `json:"text"`
	N     int    `json:"n"`
	Whose int    `json:"people"`
	// Why: none, down, support, unclicked, and how many of each
	Why   map[string]int `json:"why"`
	Pages []string       `json:"pages"`
	// Gave: the entries the helper gave them, most often first
	Gave []HelperEntryRef `json:"gave"`
	// Related: what an answer written from them points to at first: the
	// entries of the side's files among Gave, and in place of a card of the
	// platform's those it points to (cleanCard takes no other)
	Related []HelperEntryRef `json:"related"`
	Notes   []string         `json:"notes"`
	Also    []string         `json:"also"`
	Asks    []int64          `json:"asks"`
	Last    time.Time        `json:"last"`
	// Taught: what people showed it meant (docs/HELPER_GROW_DESIGN.md ZS56,
	// 第 12 节 2.): "刚才问的是这个吗？", the platform's support, 不是这个;
	// the entries the most people taught first. Nothing is learned from it
	// yet (第一批 only counts them).
	Taught []HelperMissTaught `json:"taught"`
	// Learn: what the learning made of it (第二批)
	Learn *HelperMissLearn `json:"learn"`
}

// HelperMissTaught is an entry people showed a group of questions meant.
type HelperMissTaught struct {
	HelperEntryRef
	help.Taught
}

const (
	helperMissAlike = 0.5
	helperMissRows  = 3000
	helperMissMax   = 100
)

type helperMissRow struct {
	id                                       int64
	side, lang, page, text, why, note, whose string
	gave                                     []string
	at                                       time.Time
	// what came after (ZS53–ZS55)
	taught, taughtEntry, supportAs, wrong string
	support                               []string
}

// helperMissed: a question the helper did not find (§13 item 2): the model
// found nothing, a 👎, taken to a person, or nothing of what was shown
// pressed. One the platform's own card answered is not one of them for want
// of a press: such a card says it, and has nothing to press (review bea0966
// B57b-6).
const helperMissed = `(kind = 'none' OR feedback = 'down' OR result = 'support'
	OR (result = '' AND feedback = '' AND NOT (via = 'model' AND COALESCE(entries[1], '') LIKE '%.pf.%') AND (via IN ('model', 'card') OR local_why IN ('off', 'limit', 'budget', 'failed', 'dropped'))))`

// HelperMisses are the questions not found of the days asked for, the alike
// together, the most asked first. One the platform's own card answered is
// not one of them for want of a press: such a card says it, and has nothing
// to press (review bea0966 B57b-6).
func (a *App) HelperMisses(ctx context.Context, days int, side, lang string) ([]*HelperMiss, error) {
	days = helperDays(days)
	rows, err := a.DB.Query(ctx, `SELECT id, side, lang, page, text_veiled, feedback_note,
			CASE WHEN kind = 'none' THEN 'none' WHEN feedback = 'down' THEN 'down' WHEN result = 'support' THEN 'support' ELSE 'unclicked' END,
			COALESCE(account_kind || ':' || account_id, 'd:' || device),
			CASE WHEN via IN ('model', 'card') THEN entries ELSE local[1:3] END, created_at,
			taught, taught_entry, support_as, support_entries, wrong
		FROM helper_asks
		WHERE created_at >= current_date - ($1::int - 1) AND handled = '' AND text_veiled <> ''
			AND ($2 = '' OR side = $2) AND ($3 = '' OR lang = $3) AND `+helperMissed+`
		ORDER BY created_at DESC LIMIT $4`, days, side, lang, helperMissRows)
	if err != nil {
		return nil, err
	}
	var all []helperMissRow
	for rows.Next() {
		var r helperMissRow
		if err := rows.Scan(&r.id, &r.side, &r.lang, &r.page, &r.text, &r.note, &r.why, &r.whose, &r.gave, &r.at,
			&r.taught, &r.taughtEntry, &r.supportAs, &r.support, &r.wrong); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the alike together: each question joins the first group (the newest
	// first) whose first question it is like
	type group struct {
		rows    []helperMissRow
		signals []help.Signal
	}
	var groups []*group
	alike, bySide := map[string]*help.Alike{}, map[string][]*group{}
	for _, r := range all {
		if alike[r.side] == nil {
			alike[r.side] = help.NewAlike(helperMissAlike)
		}
		n := alike[r.side].Of(r.text)
		if n == len(bySide[r.side]) {
			g := &group{}
			bySide[r.side] = append(bySide[r.side], g)
			groups = append(groups, g)
		}
		to := bySide[r.side][n]
		to.rows = append(to.rows, r)
		to.signals = append(to.signals, r.signals()...)
	}
	// and the look-ups with nothing pressed that were found later, alike
	// one of the groups (ZS53)
	picks, err := a.DB.Query(ctx, `SELECT side, q_veiled, entry_id, taught, COALESCE(account_kind || ':' || account_id, 'd:' || device)
		FROM helper_picks WHERE created_at >= current_date - ($1::int - 1) AND taught <> '' AND q_veiled <> ''
			AND ($2 = '' OR side = $2) AND ($3 = '' OR lang = $3) ORDER BY created_at DESC LIMIT $4`, days, side, lang, helperMissRows)
	if err != nil {
		return nil, err
	}
	for picks.Next() {
		var s, q, e, taught, whose string
		if err := picks.Scan(&s, &q, &e, &taught, &whose); err != nil {
			picks.Close()
			return nil, err
		}
		if alike[s] == nil {
			continue
		}
		if n := alike[s].Find(q); n >= 0 && n < len(bySide[s]) {
			bySide[s][n].signals = append(bySide[s][n].signals, help.Signal{Who: whose, Entry: e, Strength: taughtStrength(taught)})
		}
	}
	picks.Close()
	if err := picks.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(groups, func(i, j int) bool { return len(groups[i].rows) > len(groups[j].rows) })
	if len(groups) > helperMissMax {
		groups = groups[:helperMissMax]
	}
	out := []*HelperMiss{}
	for _, g := range groups {
		m := &HelperMiss{Side: g.rows[0].side, Text: g.rows[0].text, N: len(g.rows), Why: map[string]int{}, Last: g.rows[0].at,
			Pages: []string{}, Gave: []HelperEntryRef{}, Related: []HelperEntryRef{}, Notes: []string{}, Also: []string{}, Asks: []int64{},
			Taught: []HelperMissTaught{}}
		for _, t := range help.Tally(g.signals) {
			if len(m.Taught) < 3 {
				m.Taught = append(m.Taught, HelperMissTaught{HelperEntryRef: a.helperRef(ctx, m.Side, t.Entry), Taught: t})
			}
		}
		whose, langs, pages, gave := map[string]bool{}, map[string]int{}, map[string]int{}, map[string]int{}
		texts := map[string]bool{help.Norm(m.Text): true}
		for _, r := range g.rows {
			m.Asks = append(m.Asks, r.id)
			m.Why[r.why]++
			whose[r.whose] = true
			langs[r.lang]++
			if r.page != "" {
				pages[r.page]++
			}
			for _, e := range r.gave {
				gave[e]++
			}
			if r.note != "" && len(m.Notes) < 5 {
				m.Notes = append(m.Notes, r.note)
			}
			if n := help.Norm(r.text); !texts[n] && len(m.Also) < 5 {
				texts[n] = true
				m.Also = append(m.Also, r.text)
			}
		}
		m.Whose = len(whose)
		m.Lang = mostOf(langs)
		for _, p := range topOf(pages, 3) {
			if t := help.PageOf(m.Side, p, "zh"); t != "" {
				p = t + " (" + p + ")"
			}
			m.Pages = append(m.Pages, p)
		}
		for _, e := range topOf(gave, 3) {
			m.Gave = append(m.Gave, a.helperRef(ctx, m.Side, e))
			for _, x := range a.helperFileEntries(ctx, m.Side, e) {
				if len(m.Related) < helperMaxRelated && !slices.ContainsFunc(m.Related, func(r HelperEntryRef) bool { return r.ID == x }) {
					m.Related = append(m.Related, a.helperRef(ctx, m.Side, x))
				}
			}
		}
		out = append(out, m)
	}
	return out, a.helperMissLearn(ctx, out)
}

// signals: what came after a question that was not found, as the nights
// will weigh it (ZS56): 是 and the platform's support are strong, a place
// reached without a word weak, 不是 and 👎 不是这个 against.
func (r helperMissRow) signals() []help.Signal {
	var out []help.Signal
	if r.taughtEntry != "" {
		out = append(out, help.Signal{Who: r.whose, Entry: r.taughtEntry, Strength: taughtStrength(r.taught)})
	}
	if r.supportAs == "entries" {
		for _, e := range r.support {
			out = append(out, help.Signal{Who: r.whose, Entry: e, Strength: help.Strong})
		}
	}
	if r.wrong == "not_this" {
		for _, e := range r.gave {
			out = append(out, help.Signal{Who: r.whose, Entry: e, Strength: help.Against})
		}
	}
	return out
}

func taughtStrength(t string) int {
	switch t {
	case "yes":
		return help.Strong
	case "seen":
		return help.Weak
	case "no":
		return help.Against
	}
	return 0
}

func mostOf(m map[string]int) string {
	if t := topOf(m, 1); len(t) > 0 {
		return t[0]
	}
	return ""
}

func topOf(m map[string]int, n int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if len(keys) > n {
		keys = keys[:n]
	}
	return keys
}

// helperRef is an entry as the platform's page names it, in Chinese.
func (a *App) helperRef(ctx context.Context, side, id string) HelperEntryRef {
	r := HelperEntryRef{ID: id, Title: id}
	if e := a.helperEntry(ctx, side, id); e != nil {
		r.Title = help.TitleOf(e, "zh")
	}
	return r
}

// helperFileEntries are the entries of the side's files an entry is: itself,
// or those a card of the platform's points to.
func (a *App) helperFileEntries(ctx context.Context, side, id string) []string {
	return fileEntriesIn(a.helperOverlay(ctx), side, id)
}

func fileEntriesIn(ov *help.Overlay, side, id string) []string {
	if help.EntryOf(side, id) != nil {
		return []string{id}
	}
	var out []string
	if e := help.EntryIn(ov, side, id); e != nil {
		for _, r := range e.Related {
			if help.EntryOf(side, r) != nil {
				out = append(out, r)
			}
		}
	}
	return out
}

// HelperIgnoreMisses: the platform looked at these and there is nothing to
// do.
func (a *App) HelperIgnoreMisses(ctx context.Context, asks []int64) (int, error) {
	if len(asks) == 0 || len(asks) > helperMissRows {
		return 0, ErrValidation("say which questions")
	}
	tag, err := a.DB.Exec(ctx, `UPDATE helper_asks SET handled = 'ignored' WHERE id = ANY($1) AND handled = ''`, asks)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// ---- 最难找的地方 ----

// HelperHard is an entry people asked for (§13 item 3): how many asked and
// what came of it. The more people had to ask, the more likely its button is
// in a poor place.
type HelperHard struct {
	Side    string `json:"side"`
	Entry   string `json:"entry"`
	Title   string `json:"title"`
	Where   string `json:"where"`
	Kind    string `json:"kind"`
	Asks    int    `json:"asks"`
	People  int    `json:"people"`
	Clicked int    `json:"clicked"`
	Found   int    `json:"found"`
	Down    int    `json:"down"`
	Support int    `json:"support"`
}

// helperAbout: the entry a question was about, when it is known: the
// model's first card, or the hit the browser opened at once.
const helperAbout = `CASE WHEN via IN ('model', 'card') AND kind = 'answer' THEN entries[1] WHEN local_why = 'sure' THEN local[1] END`

// HelperHardest are the entries of the days asked for that the most people
// had to ask for.
func (a *App) HelperHardest(ctx context.Context, days int, side string) ([]HelperHard, error) {
	days = helperDays(days)
	rows, err := a.DB.Query(ctx, `SELECT side, about, count(*), count(DISTINCT COALESCE(account_kind || ':' || account_id, 'd:' || device)),
			count(*) FILTER (WHERE result IN ('clicked', 'found')), count(*) FILTER (WHERE result = 'found'),
			count(*) FILTER (WHERE feedback = 'down'), count(*) FILTER (WHERE result = 'support')
		FROM (SELECT *, `+helperAbout+` AS about FROM helper_asks
			WHERE created_at >= current_date - ($1::int - 1) AND ($2 = '' OR side = $2)) x
		WHERE about IS NOT NULL GROUP BY 1, 2 ORDER BY 4 DESC, 3 DESC, 2 LIMIT 50`, days, side)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HelperHard{}
	for rows.Next() {
		var h HelperHard
		if err := rows.Scan(&h.Side, &h.Entry, &h.Asks, &h.People, &h.Clicked, &h.Found, &h.Down, &h.Support); err != nil {
			return nil, err
		}
		h.Title = h.Entry
		out = append(out, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// what they are called, once the connection is given back: it may want
	// one of its own (review bea0966 B57b-10)
	ov := a.helperOverlay(ctx)
	for i := range out {
		h := &out[i]
		if e := help.EntryIn(ov, h.Side, h.Entry); e != nil {
			h.Title, h.Where, h.Kind = help.TitleOf(e, "zh"), help.WhereOf(e, "zh"), e.Kind
		}
	}
	return out, nil
}

// HelperAsked is how people asked for an entry (the veiled words, the
// newest first, while they are kept).
func (a *App) HelperAsked(ctx context.Context, days int, side, entry string) ([]string, error) {
	days = helperDays(days)
	rows, err := a.DB.Query(ctx, `SELECT text_veiled FROM helper_asks
		WHERE created_at >= current_date - ($1::int - 1) AND side = $2 AND `+helperAbout+` = $3 AND text_veiled <> ''
		ORDER BY created_at DESC LIMIT 200`, days, side, entry)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, seen := []string{}, map[string]bool{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		if n := help.Norm(s); !seen[n] && len(out) < 20 {
			seen[n] = true
			out = append(out, s)
		}
	}
	return out, rows.Err()
}

// ---- 同义词和答案 (§11.4, ZS28) ----

// HelperWord is a word the platform added to an entry.
type HelperWord struct {
	ID        int64     `json:"id"`
	Side      string    `json:"side"`
	Entry     string    `json:"entry"`
	Title     string    `json:"title"`
	Lang      string    `json:"lang"`
	Word      string    `json:"word"`
	By        string    `json:"by"`
	CreatedAt time.Time `json:"created_at"`
	// Src: admin the platform's, auto learned (LearnedID, its helper_learned
	// row: docs/HELPER_GROW_DESIGN.md §12 item 3)
	Src       string `json:"src"`
	LearnedID int64  `json:"learned_id,omitempty"`
}

// HelperWordIn is a word to add; Asks: the questions it came from (没找到的
// 问题), done with by it.
type HelperWordIn struct {
	Side  string  `json:"side"`
	Entry string  `json:"entry"`
	Lang  string  `json:"lang"`
	Word  string  `json:"word"`
	Asks  []int64 `json:"asks"`
}

const helperMaxWord = 60

var errHelperWordThere = Err(http.StatusConflict, "HELPER_WORD_THERE", "that entry has this word already")

// HelperAddWord adds a word to an entry of the files (the platform's own
// entries have their words on them).
func (a *App) HelperAddWord(ctx context.Context, by int64, in HelperWordIn) (*HelperWord, error) {
	word := strings.Join(strings.Fields(strings.ToValidUTF8(in.Word, "")), " ")
	if word == "" || utf8.RuneCountInString(word) > helperMaxWord {
		return nil, ErrValidation("a word is 1 to 60 characters")
	}
	if !slices.Contains(help.Langs, in.Lang) {
		return nil, ErrValidation("lang is one of the app's languages")
	}
	e := help.EntryOf(in.Side, in.Entry)
	if e == nil {
		return nil, ErrValidation("entry is one of that side's catalog")
	}
	for _, w := range e.Words[in.Lang] {
		if help.Norm(w) == help.Norm(word) {
			return nil, errHelperWordThere
		}
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	out := &HelperWord{Side: in.Side, Entry: in.Entry, Lang: in.Lang, Word: word, Title: help.TitleOf(e, "zh"), Src: "admin"}
	err = tx.QueryRow(ctx, `INSERT INTO helper_words (side, entry_id, lang, word, by_admin) VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, COALESCE((SELECT display_name FROM users WHERE id = $5), '')`, in.Side, in.Entry, in.Lang, word, nullID(by)).Scan(&out.ID, &out.CreatedAt, &out.By)
	if isUnique(err, "") {
		return nil, errHelperWordThere
	}
	if err != nil {
		return nil, err
	}
	if err := helperHandled(ctx, tx, in.Asks, "word", []string{in.Entry}); err != nil {
		return nil, err
	}
	if err := a.helperSaved(ctx, tx); err != nil {
		return nil, err
	}
	return out, a.helperCommit(ctx, tx)
}

// helperHandled marks the questions not found as mended: how, and the
// entries of the catalog they were mended with (to: the word's entry, the
// answer's; none for a card that says the app has not got it), which make
// them questions for the test set (HelperRealQuestions).
func helperHandled(ctx context.Context, q Querier, asks []int64, how string, to []string) error {
	if len(asks) == 0 {
		return nil
	}
	if len(asks) > helperMissRows {
		return ErrValidation("too many questions")
	}
	if to == nil {
		to = []string{}
	}
	_, err := q.Exec(ctx, `UPDATE helper_asks SET handled = $2, handled_to = $3 WHERE id = ANY($1) AND handled = ''`, asks, how, to)
	return err
}

// HelperDropWord takes a word away; one learned is withdrawn by the platform
// (not learned again for 90 days, docs/HELPER_GROW_DESIGN.md ZS72).
func (a *App) HelperDropWord(ctx context.Context, by, id int64) error {
	var learned int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(learned_id, 0) FROM helper_words WHERE id = $1`, id).Scan(&learned); isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if learned > 0 {
		return a.helperWithdraw(ctx, learned, "admin", false, by)
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM helper_words WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := a.helperSaved(ctx, tx); err != nil {
		return err
	}
	return a.helperCommit(ctx, tx)
}

// HelperCard is one of the platform's answers or "没有" (§11.4): a title
// and a sentence by language, its words, the entries it points to.
type HelperCard struct {
	ID      int64               `json:"id"`
	EntryID string              `json:"entry_id"`
	Side    string              `json:"side"`
	Kind    string              `json:"kind"` // answer, none
	Title   map[string]string   `json:"title"`
	Say     map[string]string   `json:"say"`
	Words   map[string][]string `json:"words"`
	Related []HelperEntryRef    `json:"related"`
	Kinds   []string            `json:"kinds"`
	By      string              `json:"by"`
	// Asked: how many questions of the last 30 days it answered
	Asked int `json:"asked"`
	// Src: admin (the platform's) or auto (the helper wrote it, ZS59);
	// LearnedID, LearnedStatus: what it was learned as, and how it is now
	Src           string    `json:"src"`
	LearnedID     int64     `json:"learned_id,omitempty"`
	LearnedStatus string    `json:"learned_status,omitempty"`
	LearnedKind   string    `json:"learned_kind,omitempty"` // card, choose
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (c *HelperCard) entry() help.Entry {
	e := help.Entry{ID: c.EntryID, Kind: help.KFAQ, Title: help.Text(c.Title), Words: c.Words}
	if c.Kind == "none" {
		e.Kind = help.KNone
	}
	if len(c.Say) > 0 {
		e.Say = help.Text(c.Say)
	}
	for _, r := range c.Related {
		e.Related = append(e.Related, r.ID)
	}
	if len(c.Kinds) > 0 {
		e.For = &help.For{Kinds: c.Kinds}
	}
	if e.Words == nil {
		e.Words = map[string][]string{}
	}
	return e
}

// helperCards are the platform's cards, of one side or all.
func (a *App) helperCards(ctx context.Context, side string) ([]*HelperCard, error) {
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.side, c.kind, c.title, c.say, c.words, c.related, c.kinds, COALESCE(u.display_name, ''), c.src,
			COALESCE(c.learned_id, 0), COALESCE(l.status, ''), COALESCE(l.kind, ''), c.created_at, c.updated_at
		FROM helper_cards c LEFT JOIN users u ON u.id = c.by_admin LEFT JOIN helper_learned l ON l.id = c.learned_id
		WHERE $1 = '' OR c.side = $1 ORDER BY c.side, c.id`, side)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*HelperCard{}
	for rows.Next() {
		c := &HelperCard{}
		var title, say, words []byte
		var related []string
		if err := rows.Scan(&c.ID, &c.Side, &c.Kind, &title, &say, &words, &related, &c.Kinds, &c.By, &c.Src, &c.LearnedID, &c.LearnedStatus, &c.LearnedKind, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(title, &c.Title)
		_ = json.Unmarshal(say, &c.Say)
		_ = json.Unmarshal(words, &c.Words)
		c.EntryID = help.PlatformID(c.Side, c.ID)
		c.Related = []HelperEntryRef{}
		for _, r := range related {
			ref := HelperEntryRef{ID: r, Title: r}
			if e := help.EntryOf(c.Side, r); e != nil {
				ref.Title = help.TitleOf(e, "zh")
			}
			c.Related = append(c.Related, ref)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// HelperCardIn is a card to write or change. Related are entries of the
// side's files; Asks: the questions it came from (没找到的问题).
type HelperCardIn struct {
	Side    string              `json:"side"`
	Kind    string              `json:"kind"`
	Title   map[string]string   `json:"title"`
	Say     map[string]string   `json:"say"`
	Words   map[string][]string `json:"words"`
	Related []string            `json:"related"`
	Kinds   []string            `json:"kinds"`
	Asks    []int64             `json:"asks"`
}

const (
	// a title and what a card says: in Chinese, and in the other languages,
	// which take about twice as many characters for the same
	helperMaxTitle      = 40
	helperMaxTitleOther = 80
	helperMaxSay        = 200
	helperMaxSayOther   = 400
	helperMaxRelated    = 5
	helperMaxWords      = 30
)

// cleanCard checks a card and puts it in order.
func cleanCard(in *HelperCardIn) error {
	if !slices.Contains(help.Sides, in.Side) {
		return ErrValidation("side is one of customer, merchant, hq, work, admin")
	}
	if in.Kind != "answer" && in.Kind != "none" {
		return ErrValidation("kind is answer or none")
	}
	clean := cleanLangs
	var err error
	if in.Title, err = clean(in.Title, helperMaxTitle, helperMaxTitleOther, "the title"); err != nil {
		return err
	}
	if in.Title["zh"] == "" {
		return ErrValidation("a card has its title in Chinese")
	}
	if in.Say, err = clean(in.Say, helperMaxSay, helperMaxSayOther, "what it says"); err != nil {
		return err
	}
	if in.Say["zh"] == "" {
		return ErrValidation("a card says something in Chinese")
	}
	words, n := map[string][]string{}, 0
	for l, ws := range in.Words {
		if !slices.Contains(help.Langs, l) {
			return ErrValidation("words are by the app's languages")
		}
		for _, w := range ws {
			w = strings.Join(strings.Fields(strings.ToValidUTF8(w, "")), " ")
			if w == "" || sameWordIn(words[l], w) {
				continue
			}
			if utf8.RuneCountInString(w) > helperMaxWord {
				return ErrValidation("a word is at most 60 characters")
			}
			words[l] = append(words[l], w)
			n++
		}
	}
	if n > helperMaxWords {
		return ErrValidation("a card has at most 30 words")
	}
	in.Words = words
	var related []string
	for _, r := range in.Related {
		if help.EntryOf(in.Side, r) == nil {
			return ErrValidation("related are entries of that side's catalog")
		}
		if !slices.Contains(related, r) {
			related = append(related, r)
		}
	}
	if len(related) > helperMaxRelated {
		return ErrValidation("a card points to at most 5 entries")
	}
	if in.Kind == "answer" && len(related) == 0 {
		return ErrValidation("an answer points to at least one entry")
	}
	in.Related = related
	if in.Related == nil {
		in.Related = []string{}
	}
	var kinds []string
	for _, k := range in.Kinds {
		if !help.IsStoreKind(k) || (in.Side != "merchant" && in.Side != "hq") {
			return ErrValidation("kinds are kinds of store, on the back office's sides")
		}
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	in.Kinds = kinds
	if in.Kinds == nil {
		in.Kinds = []string{}
	}
	return nil
}

// cleanLangs: a text the platform writes, by the app's languages, at most zh
// characters in Chinese and other in the rest; empty ones left out.
func cleanLangs(m map[string]string, zh, other int, what string) (map[string]string, error) {
	out := map[string]string{}
	for l, s := range m {
		max := other
		if l == "zh" {
			max = zh
		}
		s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
		if s == "" {
			continue
		}
		if !slices.Contains(help.Langs, l) {
			return nil, ErrValidation(what + " is by the app's languages")
		}
		if utf8.RuneCountInString(s) > max {
			return nil, ErrValidation(what + " is at most " + strconv.Itoa(max) + " characters")
		}
		out[l] = s
	}
	return out, nil
}

func sameWordIn(ws []string, w string) bool {
	for _, x := range ws {
		if help.Norm(x) == help.Norm(w) {
			return true
		}
	}
	return false
}

// helperText is a text the platform writes, on its way to be kept: its
// languages and the most characters of one that is not Chinese.
type helperText struct {
	name string // in made: "title:en"
	m    map[string]string
	max  int
}

// holds says whether a translation is one the platform could have written
// itself: no longer than it may be, with what the Chinese has in
// braces ({k}) and nothing else. Kept unchecked, it was said to people with the
// brace broken, and the form, which sends it back, could not be saved again
// (review bea0966 B57b-1, -2).
func (t helperText) holds(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > t.max {
		return false
	}
	holes := func(s string) []string {
		hs := helperHoleRe.FindAllString(s, -1)
		sort.Strings(hs)
		return slices.Compact(hs)
	}
	return slices.Equal(holes(s), holes(t.m["zh"]))
}

// helperFill fills the languages the texts left empty, from their Chinese,
// when the platform has a translation service; what it cannot, or what does
// not hold, is left to the browser (English, else Chinese). before is what
// is kept of them now, and made which of its languages this filled: the
// form sends those back as they were, and when the Chinese is another they
// are filled anew, or left empty, rather than say what it said before
// (review bea0966 B57b-8). It answers made as it is now.
func (a *App) helperFill(ctx context.Context, before []map[string]string, made []string, ts ...helperText) []string {
	out := []string{}
	for i, t := range ts {
		if i >= len(before) {
			break
		}
		for l, s := range t.m {
			if k := t.name + ":" + l; l == "zh" || !slices.Contains(made, k) || s != before[i][l] {
				continue // written by hand
			} else if t.m["zh"] == before[i]["zh"] {
				out = append(out, k)
			} else {
				delete(t.m, l)
			}
		}
	}
	defer func() { sort.Strings(out) }()
	tr := a.translator()
	if tr == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	zh := make([]string, len(ts))
	for i, t := range ts {
		zh[i] = t.m["zh"]
	}
	for _, l := range help.Langs {
		if l == "zh" || !slices.ContainsFunc(ts, func(t helperText) bool { return t.m[l] == "" }) {
			continue
		}
		got, err := tr.Translate(ctx, "zh", l, zh)
		if err != nil || len(got) != len(ts) {
			continue
		}
		for i, t := range ts {
			if s := strings.TrimSpace(got[i]); t.m[l] == "" && t.holds(s) {
				t.m[l] = s
				out = append(out, t.name+":"+l)
			}
		}
	}
	return out
}

// helperCardReady is a card checked and translated, to be put in a
// transaction (helperCardPut).
type helperCardReady struct {
	in      HelperCardIn
	made    []string
	learned int64
}

// helperCardReady checks a card to write (id 0) or to change, and fills its
// languages: before the transaction, a translation may take 20 seconds.
func (a *App) helperCardReady(ctx context.Context, id int64, in HelperCardIn) (*helperCardReady, error) {
	if err := cleanCard(&in); err != nil {
		return nil, err
	}
	c := &helperCardReady{}
	var before []map[string]string
	if id != 0 {
		was := [2]map[string]string{}
		err := a.DB.QueryRow(ctx, `SELECT title, say, made, COALESCE(learned_id, 0) FROM helper_cards WHERE id=$1 AND side=$2`, id, in.Side).Scan(&was[0], &was[1], &c.made, &c.learned)
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		before = was[:]
	}
	c.made = a.helperFill(ctx, before, c.made, helperText{"title", in.Title, helperMaxTitleOther}, helperText{"say", in.Say, helperMaxSayOther})
	c.in = in
	return c, nil
}

// helperCardPut writes a card that is ready (id 0), or changes one, and
// answers its id.
func (a *App) helperCardPut(ctx context.Context, tx pgx.Tx, by, id int64, c *helperCardReady) (int64, error) {
	in := c.in
	title, _ := json.Marshal(in.Title)
	say, _ := json.Marshal(in.Say)
	words, _ := json.Marshal(in.Words)
	if id == 0 {
		if err := tx.QueryRow(ctx, `INSERT INTO helper_cards (side, kind, title, say, words, related, kinds, by_admin, made) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
			in.Side, in.Kind, title, say, words, in.Related, in.Kinds, nullID(by), c.made).Scan(&id); err != nil {
			return 0, err
		}
	} else {
		// a card keeps its side: its id is in people's browsers by it. One the
		// helper wrote that the platform changes is the platform's from now
		// on, and what it was learned as is done (docs/HELPER_GROW_DESIGN.md ZS59)
		tag, err := tx.Exec(ctx, `UPDATE helper_cards SET kind=$3, title=$4, say=$5, words=$6, related=$7, kinds=$8, by_admin=$9, made=$10, src='admin', learned_id=NULL,
			updated_at=now() WHERE id=$1 AND side=$2`, id, in.Side, in.Kind, title, say, words, in.Related, in.Kinds, nullID(by), c.made)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() == 0 {
			return 0, ErrNotFound
		}
		if c.learned > 0 {
			if _, err := tx.Exec(ctx, `UPDATE helper_learned SET status='merged', why='admin', locked=false, trial_until=NULL, wait_until=NULL, by_admin=$2, updated_at=now()
				WHERE id=$1`, c.learned, nullID(by)); err != nil {
				return 0, err
			}
		}
	}
	var to []string
	if in.Kind == "answer" {
		to = in.Related
	}
	if err := helperHandled(ctx, tx, in.Asks, "card", to); err != nil {
		return 0, err
	}
	return id, a.helperSaved(ctx, tx)
}

// HelperSaveCard writes a card (id 0) or changes one.
func (a *App) HelperSaveCard(ctx context.Context, by, id int64, in HelperCardIn) (*HelperCard, error) {
	ready, err := a.helperCardReady(ctx, id, in)
	if err != nil {
		return nil, err
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if id, err = a.helperCardPut(ctx, tx, by, id, ready); err != nil {
		return nil, err
	}
	if err := a.helperCommit(ctx, tx); err != nil {
		return nil, err
	}
	cards, err := a.helperCards(ctx, ready.in.Side)
	if err != nil {
		return nil, err
	}
	for _, c := range cards {
		if c.ID == id {
			return c, nil
		}
	}
	return nil, ErrNotFound
}

// HelperDropCard takes a card away. One the helper wrote is taken back as
// the platform takes back what was learned (ZS76: not again for 90 days),
// and kept to be put back.
func (a *App) HelperDropCard(ctx context.Context, by, id int64) error {
	var learned int64
	err := a.DB.QueryRow(ctx, `SELECT COALESCE(learned_id, 0) FROM helper_cards WHERE id = $1`, id).Scan(&learned)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if learned > 0 {
		return a.helperWithdraw(ctx, learned, "admin", false, by)
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// a thing people want that it said 没有 of is new again: it stayed marked
	// so without a card, and nobody was told it is noted any more (review
	// 1184f67 B57a-12)
	if _, err := tx.Exec(ctx, `UPDATE helper_wishes SET status = 'new', card_id = NULL, updated_at = now() WHERE card_id = $1 AND status = 'none_card'`, id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM helper_cards WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := a.helperSaved(ctx, tx); err != nil {
		return err
	}
	return a.helperCommit(ctx, tx)
}

// HelperPlatformAdded is the 同义词和答案 tab: the platform's words and cards.
type HelperPlatformAdded struct {
	Words []HelperWord    `json:"words"`
	Cards []*HelperCard   `json:"cards"`
	Kinds []string        `json:"kinds"`
	Langs []string        `json:"langs"`
	Pick  []HelperPickRow `json:"entries"`
}

// HelperPickRow is an entry the platform can point to.
type HelperPickRow struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Where string `json:"where"`
}

// HelperAdded is what the platform added on a side (all sides when "").
func (a *App) HelperAdded(ctx context.Context, side string) (*HelperPlatformAdded, error) {
	if side != "" && !slices.Contains(help.Sides, side) {
		return nil, ErrValidation("side is one of customer, merchant, hq, work, admin")
	}
	out := &HelperPlatformAdded{Words: []HelperWord{}, Langs: help.Langs, Kinds: help.StoreKinds(), Pick: []HelperPickRow{}}
	rows, err := a.DB.Query(ctx, `SELECT w.id, w.side, w.entry_id, w.lang, w.word, COALESCE(u.display_name, ''), w.created_at, w.src, COALESCE(w.learned_id, 0)
		FROM helper_words w LEFT JOIN users u ON u.id = w.by_admin WHERE $1 = '' OR w.side = $1 ORDER BY w.created_at DESC, w.id DESC`, side)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var w HelperWord
		if err := rows.Scan(&w.ID, &w.Side, &w.Entry, &w.Lang, &w.Word, &w.By, &w.CreatedAt, &w.Src, &w.LearnedID); err != nil {
			rows.Close()
			return nil, err
		}
		w.Title = w.Entry
		if e := help.EntryOf(w.Side, w.Entry); e != nil {
			w.Title = help.TitleOf(e, "zh")
		}
		out.Words = append(out.Words, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.Cards, err = a.helperCards(ctx, side); err != nil {
		return nil, err
	}
	// the helper's own cards once in use (those on their way are on 学到的,
	// docs/HELPER_GROW_DESIGN.md ZS59)
	out.Cards = slices.DeleteFunc(out.Cards, func(c *HelperCard) bool {
		return c.Src == "auto" && c.LearnedStatus != "watch" && c.LearnedStatus != "live"
	})
	// how many questions each card answered: the browser opened it at once,
	// or the model gave it
	asked := map[string]int{}
	crow, err := a.DB.Query(ctx, `SELECT side, about, count(*) FROM (SELECT side, `+helperAbout+` AS about FROM helper_asks
		WHERE created_at >= current_date - 29) x WHERE about LIKE '_.pf.%' GROUP BY 1, 2`)
	if err != nil {
		return nil, err
	}
	for crow.Next() {
		var s, e string
		var n int
		if err := crow.Scan(&s, &e, &n); err != nil {
			crow.Close()
			return nil, err
		}
		asked[s+" "+e] = n
	}
	crow.Close()
	for _, c := range out.Cards {
		c.Asked = asked[c.Side+" "+c.EntryID]
	}
	if side != "" {
		s, err := help.Catalog(side)
		if err != nil {
			return nil, err
		}
		for i := range s.Entries {
			e := &s.Entries[i]
			out.Pick = append(out.Pick, HelperPickRow{ID: e.ID, Kind: e.Kind, Title: help.TitleOf(e, "zh"), Where: help.WhereOf(e, "zh")})
		}
	}
	return out, nil
}

// ---- 提示 (§12.9, ZS47) ----

// HelperTipStats is a tip of the files and how it did.
type HelperTipStats struct {
	ID   string `json:"id"`
	Side string `json:"side"`
	Page string `json:"page"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	Go   string `json:"go"`
	GoTo string `json:"go_title"`
	From string `json:"from"`
	// Own: the platform wrote it (N its number in helper_tips), Until its
	// last day
	Own   bool   `json:"own"`
	N     int64  `json:"n,omitempty"`
	Until string `json:"until,omitempty"`
	// Learned: the helper wrote it (docs/HELPER_GROW_DESIGN.md ZS61), its
	// helper_learned row
	Learned int64 `json:"learned,omitempty"`
	Shown   int   `json:"shown"`
	// clicked: its button; ok: 知道了; ignored: nobody answered; never: ×
	Clicked int `json:"clicked"`
	OK      int `json:"ok"`
	Ignored int `json:"ignored"`
	Never   int `json:"never"`
	Quieted int `json:"quieted"`
	// Paused: by ZS47 (auto) or by hand, and the counts that paused it
	Paused   bool       `json:"paused"`
	Auto     bool       `json:"auto"`
	PausedAt *time.Time `json:"paused_at,omitempty"`
	PausedBy string     `json:"paused_by,omitempty"`
}

// HelperTipRules: ZS47's numbers, for the page to say.
type HelperTipRules struct {
	Shown   int     `json:"shown"`
	Ignored float64 `json:"ignored"`
}

// HelperTips is every tip of the files and of the platform's own (of a side,
// or all) with what came of it in the days asked for, the least heard first.
func (a *App) HelperTips(ctx context.Context, days int, side string) ([]HelperTipStats, error) {
	days = helperDays(days)
	got := map[string]*HelperTipStats{}
	var out []HelperTipStats
	sides := help.TipSides
	if side != "" {
		if !slices.Contains(sides, side) {
			return nil, ErrValidation("side is one of customer, merchant, hq, work")
		}
		sides = []string{side}
	}
	for _, s := range sides {
		tips, err := help.TipsOf(s)
		if err != nil {
			return nil, err
		}
		for _, t := range tips {
			st := HelperTipStats{ID: t.ID, Side: s, Page: t.Page, Kind: t.Kind, Text: help.In(help.Text{"key": t.Text}, "zh"), Go: t.Go, From: t.From}
			if e := help.EntryOf(s, t.Go); e != nil {
				st.GoTo = help.TitleOf(e, "zh")
			}
			out = append(out, st)
		}
	}
	own, err := a.helperOwnTips(ctx, side)
	if err != nil {
		return nil, err
	}
	for _, t := range own {
		out = append(out, HelperTipStats{ID: t.TipID, Side: t.Side, Page: t.Page, Kind: t.Kind, Text: t.Text["zh"], Go: t.Go, GoTo: t.GoTo,
			From: t.From, Own: true, N: t.ID, Until: t.Until})
	}
	auto := &help.Overlay{Tips: map[string][]help.Tip{}, Texts: map[string]help.Text{}}
	if err := a.helperAutoTips(ctx, auto, 0); err != nil {
		return nil, err
	}
	for _, s := range sides {
		for _, t := range auto.Tips[s] {
			st := HelperTipStats{ID: t.ID, Side: s, Page: t.Page, Kind: t.Kind, Text: auto.Texts[t.Text]["zh"], Go: t.Go, Learned: help.AutoTipN(t.ID)}
			if e := help.EntryOf(s, t.Go); e != nil {
				st.GoTo = help.TitleOf(e, "zh")
			}
			out = append(out, st)
		}
	}
	for i := range out {
		got[out[i].ID] = &out[i]
	}
	rows, err := a.DB.Query(ctx, `SELECT tip_id, sum(shown), sum(clicked), sum(ok), sum(ignored), sum(never), sum(quieted)
		FROM helper_tip_daily WHERE day >= current_date - ($1::int - 1) GROUP BY 1`, days)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var x HelperTipStats
		if err := rows.Scan(&id, &x.Shown, &x.Clicked, &x.OK, &x.Ignored, &x.Never, &x.Quieted); err != nil {
			rows.Close()
			return nil, err
		}
		if t := got[id]; t != nil {
			t.Shown, t.Clicked, t.OK, t.Ignored, t.Never, t.Quieted = x.Shown, x.Clicked, x.OK, x.Ignored, x.Never, x.Quieted
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	prow, err := a.DB.Query(ctx, `SELECT p.tip_id, p.auto, p.created_at, COALESCE(u.display_name, '') FROM helper_tip_paused p LEFT JOIN users u ON u.id = p.by_admin`)
	if err != nil {
		return nil, err
	}
	defer prow.Close()
	for prow.Next() {
		var id, by string
		var auto bool
		var at time.Time
		if err := prow.Scan(&id, &auto, &at, &by); err != nil {
			return nil, err
		}
		if t := got[id]; t != nil {
			t.Paused, t.Auto, t.PausedAt, t.PausedBy = true, auto, &at, by
		}
	}
	if err := prow.Err(); err != nil {
		return nil, err
	}
	rate := func(t HelperTipStats) float64 {
		if t.Shown == 0 {
			return -1
		}
		return float64(t.Ignored) / float64(t.Shown)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Auto != out[j].Auto {
			return out[i].Auto
		}
		if ri, rj := rate(out[i]), rate(out[j]); ri != rj {
			return ri > rj
		}
		return out[i].Shown > out[j].Shown
	})
	if out == nil {
		out = []HelperTipStats{}
	}
	return out, nil
}

// HelperPauseTip pauses a tip by hand, or (paused false) says it again:
// ZS47 then counts from that moment.
func (a *App) HelperPauseTip(ctx context.Context, by int64, tip string, paused bool) error {
	if !help.IsTipIn(a.helperOverlay(ctx), tip) || tip == help.StuckTip {
		return ErrValidation("no such tip")
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if paused {
		_, err = tx.Exec(ctx, `INSERT INTO helper_tip_paused (tip_id, auto, by_admin) VALUES ($1, false, $2)
			ON CONFLICT (tip_id) DO UPDATE SET auto = false, by_admin = $2, created_at = now()`, tip, nullID(by))
	} else {
		var tag interface{ RowsAffected() int64 }
		tag, err = tx.Exec(ctx, `DELETE FROM helper_tip_paused WHERE tip_id = $1`, tip)
		if err == nil && tag.RowsAffected() > 0 {
			// what the day counted up to now is taken off again: a tip paused
			// today and let go today was paused by the next one who did not
			// hear it (review bea0966 B57b-3)
			_, err = tx.Exec(ctx, `INSERT INTO helper_tip_counted (tip_id, since, shown_before, ignored_before)
				SELECT $1, current_date, COALESCE(sum(shown), 0), COALESCE(sum(ignored), 0) FROM helper_tip_daily WHERE tip_id = $1 AND day = current_date
				ON CONFLICT (tip_id) DO UPDATE SET since = EXCLUDED.since, shown_before = EXCLUDED.shown_before, ignored_before = EXCLUDED.ignored_before`, tip)
		}
	}
	if err != nil {
		return err
	}
	if err := a.helperSaved(ctx, tx); err != nil {
		return err
	}
	return a.helperCommit(ctx, tx)
}

// ZS47: a tip shown more than this many times since it was last let go,
// more than this share of them heard by nobody, is paused.
const (
	TipPauseShown   = 200
	TipPauseIgnored = 0.8
)

// countTip adds a tip's outcome to its day, and pauses it by ZS47 when
// nobody heard it once too often.
// It says whether it paused it.
func (a *App) countTip(ctx context.Context, tx pgx.Tx, tip, outcome string, quieted bool) (bool, error) {
	col := map[string]string{"shown": "shown", "clicked": "clicked", "ok": "ok", "ignored": "ignored", "never": "never"}[outcome]
	if col == "" {
		return false, nil
	}
	q := 0
	if quieted {
		q = 1
	}
	if _, err := tx.Exec(ctx, `INSERT INTO helper_tip_daily (day, tip_id, `+col+`, quieted) VALUES (current_date, $1, 1, $2)
		ON CONFLICT (day, tip_id) DO UPDATE SET `+col+` = helper_tip_daily.`+col+` + 1, quieted = helper_tip_daily.quieted + $2`, tip, q); err != nil {
		return false, err
	}
	if outcome != "ignored" || tip == help.StuckTip {
		return false, nil
	}
	var shown, ignored int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(d.shown), 0) - COALESCE(max(c.shown_before), 0), COALESCE(sum(d.ignored), 0) - COALESCE(max(c.ignored_before), 0)
		FROM helper_tip_daily d LEFT JOIN helper_tip_counted c ON c.tip_id = d.tip_id
		WHERE d.tip_id = $1 AND (c.since IS NULL OR d.day >= c.since)`, tip).Scan(&shown, &ignored); err != nil {
		return false, err
	}
	if shown <= TipPauseShown || float64(ignored) <= TipPauseIgnored*float64(shown) {
		return false, nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO helper_tip_paused (tip_id, auto, shown, ignored) VALUES ($1, true, $2, $3) ON CONFLICT DO NOTHING`, tip, shown, ignored)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	return true, a.helperSaved(ctx, tx)
}
