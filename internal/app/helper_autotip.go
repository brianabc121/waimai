package app

import (
	"context"
	"log"
	"slices"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/help"
)

// The tips the helper writes by itself (docs/HELPER_GROW_DESIGN.md 7.5,
// ZS61, 第三批下): of the entries people had to ask for most in the last 30
// days (最难找的地方, the first ten), one asked for mostly on one page gets a
// tip there: "找「补打小票」？在 订单 › 订单详情。〔带我去〕", the catalog's own words
// in a pattern (help.AutoTipText), one tip a page. It is said by every rule
// of the hippo's tips (HELPER_DESIGN §12: a day's few, the times it keeps
// quiet, paused when nobody hears it, ZS47); a tip paused so is taken back,
// and one in use 30 days whose entry is no longer asked for there is put
// away. It is a helper_learned row: kind tip, its phrase the page, its thing
// and entry the entry. Nothing here is money (§15).

const (
	// helperTipHard: the hardest entries looked at; helperTipShare: of the
	// people who asked for one, more than this share asked on the one page
	helperTipHard  = 10
	helperTipShare = 0.5
	// helperTipDays: a tip in use so long is put away once its page no
	// longer asks for its entry so much
	helperTipDays = 30
)

// tipPage is a page an entry was asked for on, and who asked there.
type tipPage struct {
	page string
	vs   []help.Voice
	asks []int64
}

// helperTipPages are the pages a side's entry was asked for on in the last
// 30 days (the questions whose answer was it, as 最难找的地方 counts them),
// with the people who asked there; the platform's own are not counted.
func (a *App) helperTipPages(ctx context.Context, side, entry string) ([]*tipPage, error) {
	const who = `CASE WHEN account_id IS NOT NULL THEN account_kind || ':' || account_id ELSE 'd:' || device END`
	rows, err := a.DB.Query(ctx, `SELECT id, page, `+who+`, device, net, account_id IS NULL, COALESCE(merchant_id, 0), created_at,
			CASE account_kind WHEN 'staff' THEN (SELECT u.created_at FROM users u WHERE u.id = account_id)
				WHEN 'customer' THEN (SELECT c.created_at FROM customers c WHERE c.id = account_id) END
		FROM helper_asks
		WHERE created_at >= now() - $1::interval AND side = $2 AND `+helperAbout+` = $3 AND page <> ''
			AND account_kind IS DISTINCT FROM 'admin' AND (account_id IS NOT NULL OR device <> '')
		ORDER BY id`, helperLearnBack.String(), side, entry)
	if err != nil {
		return nil, err
	}
	at := map[string]*tipPage{}
	var out []*tipPage
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var id, merchant int64
		var page, w, device, net string
		var visitor bool
		var t time.Time
		var joined *time.Time
		if err := r.Scan(&id, &page, &w, &device, &net, &visitor, &merchant, &t, &joined); err != nil {
			return struct{}{}, err
		}
		page = helperPage(page)
		if page == "" {
			return struct{}{}, nil
		}
		p := at[page]
		if p == nil {
			p = &tipPage{page: page}
			at[page] = p
			out = append(out, p)
		}
		v := helperVoice(side, w, device, net, visitor, merchant, t, joined)
		v.Strength = help.Mid
		p.vs = append(p.vs, v)
		if len(p.asks) < helperLearnExamples {
			p.asks = append(p.asks, id)
		}
		return struct{}{}, nil
	})
	return out, err
}

// tips writes tonight's tips (ZS61).
func (l *learner) tips(ctx context.Context) error {
	if !l.kinds["tip"] {
		return nil
	}
	a := l.a
	hard, err := a.HelperHardest(ctx, 30, "")
	if err != nil {
		return err
	}
	// one tip a page: the pages that have one in use, or on its way
	taken := map[string]bool{}
	for k, r := range l.had {
		if k.kind == "tip" && (r.status == "watch" || r.status == "live" || r.status == "waiting" || r.status == "checking") {
			taken[k.side+" "+k.phrase] = true
		}
	}
	need := help.Need{People: l.lim.CardPeople, Stores: l.lim.CardStores}
	// one tip that cannot be kept is one tip less, not the end of the night
	failed := func(entry string, err error) { log.Printf("helper learn: a tip of %s: %v", entry, err) }
	looked, wrote := 0, 0
	for _, h := range hard {
		if looked >= helperTipHard {
			break
		}
		e := help.EntryIn(l.ov, h.Side, h.Entry)
		if e == nil || !slices.Contains(help.TipSides, h.Side) {
			continue
		}
		looked++
		if e.Page == "" || e.Kind == "none" || help.PlatformN(h.Side, e.ID) > 0 {
			continue // nowhere to go: an answer of the platform's, a "没有"
		}
		pages, err := a.helperTipPages(ctx, h.Side, h.Entry)
		if err != nil {
			return err
		}
		var all []help.Voice
		for _, p := range pages {
			all = append(all, p.vs...)
		}
		total := help.CountVoices(all)
		sort.SliceStable(pages, func(i, j int) bool {
			return help.CountVoices(pages[i].vs).People > help.CountVoices(pages[j].vs).People
		})
		if len(pages) == 0 || total.People == 0 {
			continue
		}
		top := pages[0]
		// a page somebody made up, or none the catalog tells of: nowhere to
		// say it (review 1184f67 B57d-23)
		if utf8.RuneCountInString(top.page) > 60 || help.PageOf(h.Side, top.page, "zh") == "" {
			continue
		}
		c := help.CountVoices(top.vs)
		if c.People <= helperTipShare*total.People {
			continue // asked on many pages: no one page to say it on
		}
		// the page itself, or a place of it, asked for on it: they are there
		// (B57d-37); and a tip there is that says it already (B57d-38)
		if e.Kind != help.KHowTo && e.IsAt(top.page) || help.TipAbout(l.ov, h.Side, top.page, e.ID, time.Now().In(manilaZone()).Format(time.DateOnly)) {
			continue
		}
		k := learnedKey{side: h.Side, lang: "", kind: "tip", phrase: top.page, thing: e.ID}
		if taken[k.side+" "+k.phrase] || !l.mayLearn(k) {
			continue
		}
		ev := learnEvidence{Count: c, Asks: top.asks}
		ch := learnChecks{People: "ok", Phrase: "ok", Name: "ok", Banned: "ok", Conflict: "ok", Regress: "ok", Model: "none"}
		if why, red := help.Enough(c, h.Side, need); why != "" {
			if why == "people" || why == "stores" || why == "devices" {
				continue // not yet: nothing to keep
			}
			ch.People = why
			if err := l.hold(ctx, k, []string{e.ID}, why, red, ev, ch); err != nil {
				failed(h.Entry, err)
			}
			continue
		}
		if _, ok := help.AutoTipText(e, top.page); !ok {
			ch.Phrase = "long"
			if err := l.hold(ctx, k, []string{e.ID}, "long", false, ev, ch); err != nil {
				failed(h.Entry, err)
			}
			continue
		}
		if wrote >= l.lim.Tips {
			l.run.Held["limit"]++
			continue
		}
		id, err := a.helperLearnedSave(ctx, k, []string{e.ID}, "checking", "", false, ev, ch)
		if err == nil && id > 0 {
			err = a.helperPassed(ctx, id)
		}
		if err != nil {
			failed(h.Entry, err)
			continue
		}
		if id == 0 {
			continue
		}
		taken[k.side+" "+k.phrase] = true
		wrote++
	}
	return nil
}

// helperTipWatch watches the tips in use: one paused because nobody heard
// it (ZS47) is taken back; one watched long enough is in use; one in use 30
// days whose page no longer asks for its entry so much is put away (ZS61).
func (a *App) helperTipWatch(ctx context.Context, lim HelperLearnLimits, run *HelperLearnRun) error {
	rows, err := a.DB.Query(ctx, `SELECT id, side, phrase, entries, status, locked, live_at, COALESCE(watch_until, now())
		FROM helper_learned WHERE kind = 'tip' AND status IN ('watch', 'live') AND live_at IS NOT NULL`)
	if err != nil {
		return err
	}
	type row struct {
		id                 int64
		side, page, status string
		entries            []string
		locked, paused     bool
		live, until        time.Time
		shown              int
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.side, &x.page, &x.entries, &x.status, &x.locked, &x.live, &x.until)
	})
	if err != nil || len(list) == 0 {
		return err
	}
	ids := make([]string, len(list))
	for i, x := range list {
		ids[i] = help.AutoTipID(x.side, x.id)
	}
	paused, shown := map[string]bool{}, map[string]int{}
	prows, err := a.DB.Query(ctx, `SELECT tip_id FROM helper_tip_paused WHERE auto AND tip_id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	ps, err := pgx.CollectRows(prows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ps {
		paused[id] = true
	}
	// shown since it was put in use (a tip learned again counts afresh)
	since := map[string]time.Time{}
	for i, x := range list {
		l := x.live.In(manilaZone())
		since[ids[i]] = time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	}
	srows, err := a.DB.Query(ctx, `SELECT tip_id, day, shown FROM helper_tip_daily WHERE tip_id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	for srows.Next() {
		var id string
		var day time.Time
		var n int
		if err := srows.Scan(&id, &day, &n); err != nil {
			srows.Close()
			return err
		}
		if !day.Before(since[id].AddDate(0, 0, -1)) {
			shown[id] += n
		}
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return err
	}
	for i := range list {
		list[i].paused, list[i].shown = paused[ids[i]], shown[ids[i]]
	}
	now := time.Now()
	for _, x := range list {
		if _, err := a.DB.Exec(ctx, `UPDATE helper_learned SET uses = $2 WHERE id = $1`, x.id, x.shown); err != nil {
			return err
		}
		switch {
		case x.locked:
		case x.paused:
			if err := a.helperWithdraw(ctx, x.id, "tip_paused", true, 0); err != nil {
				return err
			}
			run.Counts["withdrawn"]++
			continue
		case x.status == "live" && now.Sub(x.live) >= helperTipDays*24*time.Hour && len(x.entries) > 0:
			pages, err := a.helperTipPages(ctx, x.side, x.entries[0])
			if err != nil {
				return err
			}
			var c help.Count
			for _, p := range pages {
				if p.page == x.page {
					c = help.CountVoices(p.vs)
				}
			}
			if why, _ := help.Enough(c, x.side, help.Need{People: lim.CardPeople, Stores: lim.CardStores}); why != "" {
				// found now: put away, not a bad one (it may come again)
				if err := a.helperWithdraw(ctx, x.id, "tip_done", false, 0); err != nil {
					return err
				}
				run.Counts["faded"]++
			}
			continue
		}
		if x.status == "watch" && (now.After(x.until) || x.shown >= lim.WatchUses) {
			if _, err := a.DB.Exec(ctx, `UPDATE helper_learned SET status = 'live', watch_until = LEAST(watch_until, now()), updated_at = now() WHERE id = $1 AND status = 'watch'`, x.id); err != nil {
				return err
			}
			run.Counts["live"]++
		}
	}
	return nil
}

// helperAutoTips are the tips the helper wrote that are in use, as the
// catalog serves them, and what they say; skip leaves one out (the weekly
// check's, ZS78).
func (a *App) helperAutoTips(ctx context.Context, ov *help.Overlay, skip int64) error {
	rows, err := a.DB.Query(ctx, `SELECT id, side, phrase, entries FROM helper_learned
		WHERE kind = 'tip' AND status IN ('watch', 'live') AND cardinality(entries) > 0 AND id <> $1 ORDER BY id`, skip)
	if err != nil {
		return err
	}
	type row struct {
		id         int64
		side, page string
		entries    []string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.side, &x.page, &x.entries)
	})
	if err != nil {
		return err
	}
	for _, x := range list {
		e := help.EntryOf(x.side, x.entries[0])
		say, ok := help.AutoTipText(e, x.page)
		if !ok {
			continue
		}
		ov.Tips[x.side] = append(ov.Tips[x.side], help.Tip{ID: help.AutoTipID(x.side, x.id), Page: x.page, Kind: "trick", Text: help.AutoTipKey(x.id), Go: e.ID})
		ov.Texts[help.AutoTipKey(x.id)] = say
	}
	return nil
}
