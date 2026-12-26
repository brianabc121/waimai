package app

import (
	"context"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The second part of the heat (docs/PLAZA_HEAT_DESIGN.md §6–§10): a post
// whose heat passed a tier of the platform's table is read in the cities
// whose circle it is no further past than the tier's kilometres
// (posts.reach_km). The heat's tier counts at once when it rises and after
// six hours below when it falls; a tier the platform wants to look at waits
// for it; the platform can hold a post, keep it in its city, push it by
// hand, or find its heat made up; the writer can keep what they write
// around their own city. One function works a post's reach out (reach), for
// the worker and for what the platform does by hand. No money, no balance.

const (
	// heatAllKm stands for "全国": further than any two places of a country
	heatAllKm = 20000
	// heatDownWait: a heat below its tier for this long takes the post back (§6.3)
	heatDownWait = 6 * time.Hour
	// heatHotMin: a post is in the tab "热门" from this heat, heatHotMax of them (§7.2)
	heatHotMin = 20
	heatHotMax = 50
	// heatHandDays: what the platform sets by hand lasts this long at most
	heatHandDays = 30
)

// kmOf is how far past a city's circle a tier is read, counted from 1.
func (r HeatRules) kmOf(tier int) int {
	if tier < 1 || tier > len(r.Tiers) {
		return 0
	}
	if t := r.Tiers[tier-1]; !t.All {
		return t.Km
	}
	return heatAllKm
}

// tierOfKm is the furthest tier read no further than km: what a reach is called.
func (r HeatRules) tierOfKm(km int) int {
	n := 0
	for i := range r.Tiers {
		if km > 0 && r.kmOf(i+1) <= km {
			n = i + 1
		}
	}
	return n
}

// newPct is the part of the people behind a heat who are new customers, in a hundred.
func (c *heatCounts) newPct() int {
	if c == nil {
		return 0
	}
	people, fresh := 0, 0
	for _, k := range heatKinds {
		people, fresh = people+c.kinds[k].People+c.kinds[k].New, fresh+c.kinds[k].New
	}
	if people == 0 {
		return 0
	}
	return (fresh*200 + people) / (2 * people) // rounded
}

// reachState is a post's heat and reach as kept on it.
type reachState struct {
	Heat, Tier int
	// Km: how far past a city's circle it is read now; Sticky: the tier
	// that goes by (the heat's, kept for a while when the heat falls)
	Km, Sticky int
	Mode       string // auto, held, manual, local
	SetKm      int
	Until      *time.Time
	// OkKm: how far the platform let it go where a tier waits for a look
	OkKm int
	Wait string // "", review, new, reports, suspect
	// LowAt: since when the heat is below Sticky
	LowAt *time.Time
	// Flag: why it looks made up, as first found: surge, mutual, bait (§10)
	Flag string
}

func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// offHand is how far a post is read by itself once the platform no longer
// pushes it: what it let through, not where the push had it. A tier past
// that which waits for a look waits for it (review d70f746 B24-7).
func (s reachState) offHand() int { return min(s.Km, s.OkKm) }

func (s reachState) same(o reachState) bool {
	return s.Heat == o.Heat && s.Tier == o.Tier && s.Km == o.Km && s.Sticky == o.Sticky && s.Mode == o.Mode && s.SetKm == o.SetKm &&
		s.OkKm == o.OkKm && s.Wait == o.Wait && sameTime(s.Until, o.Until) && sameTime(s.LowAt, o.LowAt) && s.Flag == o.Flag
}

// reachFacts is what else a post's reach goes by.
type reachFacts struct {
	// live: out in the plaza for everyone, 30 days at most
	live bool
	// takes: its topic is one that may be read further away (§6.4)
	takes bool
	// farOK: its writer lets it (我的 → 隐私设置; a store always does)
	farOK bool
	// void: its own heat was found made up: it has none
	void bool
	// gamed: that, or another post of its writer in the rules' last days
	gamed bool
	// flag: what it looks made up by now, if anything (heatFlags);
	// flagOK: the platform looked at it since
	flag   string
	flagOK bool
}

// reach works out a post's heat and reach at a time from what is kept on it
// (s), what is known of it (f) and the people behind its heat (c). The one
// place that decides how far a post is read:
//   - what the platform set by hand for a time is over once that time is;
//   - the tier that goes by rises with the heat at once and falls after
//     heatDownWait below it (§6.3);
//   - tier by tier it goes as far as the platform's table lets it by itself:
//     a tier that asks for a look, and every tier further than it is while
//     new customers are more than the rules' part of the people behind it,
//     waits until the platform let it that far (§6.1, §10); so does one
//     that looks made up, until the platform looked at it;
//   - held, it goes no further than where the platform stopped it; by hand,
//     as far as the platform said; kept local, nowhere;
//   - with reports not decided it goes no further than it is (§10);
//   - and nowhere at all while the switch is not on, once it is not in the
//     plaza, when its writer does not take part, when the heat of its
//     writer was found made up, or, unless the platform pushed it by hand,
//     when its topic does not take part.
func (r HeatRules) reach(s reachState, f reachFacts, c *heatCounts, now time.Time) (n reachState, expired bool) {
	n = s
	if (s.Mode == "manual" || s.Mode == "local") && s.Until != nil && !s.Until.After(now) {
		if s.Mode == "manual" {
			s.Km = s.offHand()
		}
		n.Mode, n.SetKm, n.Until, expired = "auto", 0, nil, true
	}
	n.Heat = 0
	if f.live && !f.void {
		n.Heat = r.score(c)
	}
	n.Tier = r.tierOf(n.Heat)
	st := min(s.Sticky, len(r.Tiers))
	switch {
	case !f.live:
		st, n.LowAt = 0, nil
	case n.Tier >= st:
		st, n.LowAt = n.Tier, nil
	case s.LowAt == nil:
		n.LowAt = &now
	case now.Sub(*s.LowAt) >= heatDownWait:
		st, n.LowAt = n.Tier, nil
	}
	n.Sticky, n.Wait, n.Km = st, "", 0
	// what looks made up stays marked; it holds the post until the platform looked
	if n.Flag == "" && f.live && !f.flagOK {
		n.Flag = f.flag
	}
	suspect := n.Flag != "" && !f.flagOK
	if r.Mode != "on" || !f.live || !f.farOK || f.gamed || f.void || n.Mode == "local" {
		return n, expired
	}
	// the platform's own pick goes whatever its heat and its topic
	if n.Mode == "manual" {
		n.Km = n.SetKm
		return n, expired
	}
	if !f.takes {
		return n, expired
	}
	// mostly new customers behind it: no further than it is without a look
	// (where it is already, it stays: no more is taken back than for reports)
	look := r.NewShare > 0 && c.newPct() > r.NewShare
	for i := 1; i <= st; i++ {
		km := r.kmOf(i)
		if review := r.Tiers[i-1].Gate == "review"; km > n.OkKm && (review || ((look || suspect) && km > s.Km)) {
			switch n.Wait = "new"; {
			case review:
				n.Wait = "review"
			case suspect:
				n.Wait = "suspect"
			}
			// a tier moved further out while the post is read (the platform
			// changed the table, or its country got its own): it waits for
			// the new distance, and keeps what the platform let through
			// and, where only a look is asked, where it is
			n.Km = max(n.Km, n.OkKm)
			if !review {
				n.Km = max(n.Km, s.Km)
			}
			break
		}
		n.Km = km
	}
	if n.Mode == "held" {
		n.Km, n.Wait = min(n.Km, n.SetKm), ""
	}
	if r.HoldReports && c != nil && c.reports > 0 && n.Km > s.Km {
		n.Km, n.Wait = s.Km, "reports"
	}
	return n, expired
}

// heatPost is a post as the worker reads it.
type heatPost struct {
	id     int64
	was    reachState
	toldKm int
	facts  reachFacts
	// who wrote it, where it is (country: of its city)
	customerID, branchID, plazaID int64
	at                            *LatLng
	country                       string
}

// heatStateSQL reads what a post's reach goes by; $1: the days a writer
// whose heat was found made up stays in their city.
const heatStateSQL = `SELECT p.id, p.heat, p.heat_tier, p.reach_km, p.reach_tier, p.reach_mode, p.reach_set_km, p.reach_until, p.reach_ok_km,
		p.reach_wait, p.heat_low_at, p.reach_told_km, (` + heatLiveSQL + `), CASE WHEN p.author = 'brand' THEN 'store' ELSE p.topic END,
		coalesce(cp.far_ok, true), p.heat_gamed_at IS NOT NULL,
		EXISTS (SELECT 1 FROM posts g WHERE g.heat_gamed_at > now() - make_interval(days => $1)
			AND ((p.customer_id IS NOT NULL AND g.customer_id = p.customer_id) OR (p.author = 'brand' AND g.author = 'brand' AND g.brand_id = p.brand_id))),
		coalesce(p.customer_id, 0), coalesce(p.branch_id, 0), coalesce(p.plaza_id, 0), p.lat, p.lng,
		coalesce((SELECT z.country_code FROM plazas z WHERE z.id = p.plaza_id), ''), p.heat_flag, p.heat_flag_ok
	FROM posts p LEFT JOIN community_profiles cp ON cp.customer_id = p.customer_id`

func scanHeatState(rows pgx.Rows, topics []string) (*heatPost, error) {
	p := &heatPost{}
	var topic string
	var lat, lng *float64
	if err := rows.Scan(&p.id, &p.was.Heat, &p.was.Tier, &p.was.Km, &p.was.Sticky, &p.was.Mode, &p.was.SetKm, &p.was.Until, &p.was.OkKm,
		&p.was.Wait, &p.was.LowAt, &p.toldKm, &p.facts.live, &topic, &p.facts.farOK, &p.facts.void, &p.facts.gamed,
		&p.customerID, &p.branchID, &p.plazaID, &lat, &lng, &p.country, &p.was.Flag, &p.facts.flagOK); err != nil {
		return nil, err
	}
	p.facts.takes = slices.Contains(topics, topic)
	if lat != nil && lng != nil {
		p.at = &LatLng{*lat, *lng}
	}
	return p, nil
}

// RunPostHeat works out the heat of every post in the plaza again (§5.4),
// and with it how far each is read (§6): those out for 30 days at most by
// what people did in the rules' last days, and back to nothing those that
// are no longer there. Only what changed is written; what happened to a
// post's tier and reach is noted, and a writer is told when their post is
// read in more cities than before. Answers how many posts changed. Run by
// the worker every five minutes.
func (a *App) RunPostHeat(ctx context.Context) (int, error) { return a.runHeat(ctx, nil) }

// runHeat is RunPostHeat for every post, or for only some (after the
// platform did something to them by hand: they do not wait for the worker).
func (a *App) runHeat(ctx context.Context, only []int64) (int, error) {
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return 0, err
	}
	if rules.Mode == "off" {
		// switched off: no post keeps a heat, none is read further away
		tag, err := a.DB.Exec(ctx, `UPDATE posts SET heat=0, heat_tier=0, heat_at=now(), reach_km=0, reach_tier=0, reach_wait='', heat_low_at=NULL
			WHERE heat > 0 OR heat_tier > 0 OR reach_km > 0 OR reach_tier > 0 OR reach_wait <> ''`)
		return int(tag.RowsAffected()), err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	where, args := ` WHERE (`+heatLiveSQL+`) OR p.heat > 0 OR p.heat_tier > 0 OR p.reach_km > 0 OR p.reach_tier > 0 OR p.reach_wait <> ''
		OR (p.reach_until IS NOT NULL AND p.reach_until <= now()) ORDER BY p.id`, []any{rules.GamedDays}
	if only != nil {
		where, args = ` WHERE p.id = ANY($2) ORDER BY p.id`, append(args, only)
	}
	var posts []*heatPost
	var live []int64
	err = rowsEach(ctx, a.DB, heatStateSQL+where, args, func(rows pgx.Rows) error {
		p, err := scanHeatState(rows, rules.Topics)
		if err != nil {
			return err
		}
		posts = append(posts, p)
		if p.facts.live {
			live = append(live, p.id)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	now := time.Now()
	counts, err := heatCountsAt(ctx, a.DB, live, []time.Time{now}, rules, cr)
	if err != nil {
		return 0, err
	}
	flags, err := a.heatFlags(ctx, rules, posts, counts, now)
	if err != nil {
		return 0, err
	}
	var book *cityBook
	changed := 0
	for _, p := range posts {
		p.facts.flag = flags[p.id].kind
		// by the table of its country where it has one (§6.5)
		next, expired := rules.in(p.country).reach(p.was, p.facts, counts[heatKey{p.id, 0}], now)
		if next.same(p.was) {
			continue
		}
		// told: a post read further than its writer was told of, by its heat
		told := next.Km > p.was.Km && next.Mode != "manual" && next.Km > p.toldKm
		if told && book == nil {
			if book, err = a.cityBook(ctx, cr, rules); err != nil {
				return changed, err
			}
		}
		wrote := false
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			// only over what was read: what the platform did meanwhile stands, the next run goes by it
			tag, err := tx.Exec(ctx, `UPDATE posts SET heat=$2, heat_tier=$3, heat_at = CASE WHEN heat <> $2 THEN now() ELSE heat_at END,
					reach_km=$4, reach_tier=$5, reach_mode=$6, reach_set_km=$7, reach_until=$8, reach_wait=$9, heat_low_at=$10,
					heat_flag=$17, heat_flag_at = CASE WHEN heat_flag = $17 THEN heat_flag_at ELSE now() END
				WHERE id=$1 AND heat=$11 AND heat_tier=$12 AND reach_km=$13 AND reach_mode=$14 AND reach_set_km=$15 AND reach_ok_km=$16
					AND heat_flag_ok = $18`,
				p.id, next.Heat, next.Tier, next.Km, next.Sticky, next.Mode, next.SetKm, next.Until, next.Wait, next.LowAt,
				p.was.Heat, p.was.Tier, p.was.Km, p.was.Mode, p.was.SetKm, p.was.OkKm, next.Flag, p.facts.flagOK)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			wrote = true
			var whats []string
			if expired {
				whats = append(whats, "expire")
			}
			switch {
			case next.Tier > p.was.Tier:
				whats = append(whats, "up")
			case next.Tier < p.was.Tier:
				whats = append(whats, "down")
			case next.Km > p.was.Km:
				whats = append(whats, "out")
			case next.Km < p.was.Km:
				whats = append(whats, "in")
			}
			for _, w := range whats {
				if err := heatLog(ctx, tx, p.id, next, w, 0, ""); err != nil {
					return err
				}
			}
			// found doubtful: the record says by what
			if next.Flag != p.was.Flag {
				if err := heatLog(ctx, tx, p.id, next, "flag", 0, flags[p.id].note); err != nil {
					return err
				}
				if id := flags[p.id].wordID; id != 0 {
					if _, err := tx.Exec(ctx, `UPDATE community_words SET hits = hits + 1 WHERE id=$1`, id); err != nil {
						return err
					}
				}
			}
			if !told {
				return nil
			}
			// no city reads it from afar yet: nothing to tell (review d70f746 B24-15)
			cities := book.far(p.plazaID, p.at, next.Km)
			if len(cities) == 0 {
				return nil
			}
			if _, err := tx.Exec(ctx, `UPDATE posts SET reach_told_km=$2 WHERE id=$1`, p.id, next.Km); err != nil {
				return err
			}
			return a.tellHeatUp(ctx, tx, p, next, cities)
		})
		if err != nil {
			return changed, err
		}
		if wrote {
			changed++
		}
	}
	return changed, nil
}

// heatFlag is why a post looks made up, with the numbers that say so (the
// record's note: "surge 23 20", "mutual 6 9", "bait 点赞抽奖").
type heatFlag struct {
	kind, note string
	wordID     int64
}

// heatFlagSQL counts, for each post of $1 at $2: the people other than its
// writer who liked it or commented in the last $3 days, those of them who
// did within the last hour, those of the hour who never finished an order,
// and those whose own posts its writer liked or commented in those days.
const heatFlagSQL = `WITH ev AS (
		SELECT p.id, p.customer_id AS writer, l.customer_id AS who, l.created_at AS at
		FROM posts p JOIN post_likes l ON l.post_id = p.id AND l.created_at <= $2 AND l.created_at > $2::timestamptz - make_interval(days => $3)
		WHERE p.id = ANY($1::bigint[])
		UNION ALL
		SELECT p.id, p.customer_id, c.customer_id, c.created_at
		FROM posts p JOIN post_comments c ON c.post_id = p.id AND c.author = 'customer' AND c.status = 'published' AND c.store_folded_at IS NULL
			AND c.created_at <= $2 AND c.created_at > $2::timestamptz - make_interval(days => $3)
		WHERE p.id = ANY($1::bigint[])
	), who AS (
		SELECT ev.id, ev.writer, ev.who, max(ev.at) AS last
		FROM ev JOIN customers c ON c.id = ev.who AND c.closed_at IS NULL
		WHERE ev.who IS DISTINCT FROM ev.writer GROUP BY 1, 2, 3
	)
	SELECT w.id, count(*)::int,
		count(*) FILTER (WHERE w.last > $2::timestamptz - interval '1 hour')::int,
		count(*) FILTER (WHERE w.last > $2::timestamptz - interval '1 hour'
			AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = w.who AND o.completed_at IS NOT NULL))::int,
		count(*) FILTER (WHERE w.writer IS NOT NULL AND (
			EXISTS (SELECT 1 FROM post_likes l JOIN posts q ON q.id = l.post_id
				WHERE l.customer_id = w.writer AND q.customer_id = w.who AND l.created_at > $2::timestamptz - make_interval(days => $3))
			OR EXISTS (SELECT 1 FROM post_comments c JOIN posts q ON q.id = c.post_id
				WHERE c.customer_id = w.writer AND c.author = 'customer' AND q.customer_id = w.who
					AND c.created_at > $2::timestamptz - make_interval(days => $3))))::int
	FROM who w GROUP BY 1`

// heatFlags looks for what makes a post's heat doubtful (§10), among the
// posts that are half way to their first tier and were not found doubtful
// or looked at yet: words that trade something for likes and comments (the
// word list's kind "heat"), people who like each other's posts back, many
// people within an hour most of whom never ordered. The most telling first.
func (a *App) heatFlags(ctx context.Context, rules HeatRules, posts []*heatPost, counts map[heatKey]*heatCounts, now time.Time) (map[int64]heatFlag, error) {
	out := map[int64]heatFlag{}
	var ids []int64
	for _, p := range posts {
		rc := rules.in(p.country)
		if !p.facts.live || p.facts.void || p.facts.flagOK || p.was.Flag != "" || len(rc.Tiers) == 0 {
			continue
		}
		if rc.score(counts[heatKey{p.id, 0}])*2 >= rc.Tiers[0].Heat {
			ids = append(ids, p.id)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	words, err := a.communityWords(ctx)
	if err != nil {
		return nil, err
	}
	var bait []communityWord
	for _, w := range words {
		if w.Kind == "heat" && w.norm != "" {
			bait = append(bait, w)
		}
	}
	for i := 0; i < len(ids); i += heatBatch {
		part := ids[i:min(i+heatBatch, len(ids))]
		if len(bait) > 0 {
			err := rowsEach(ctx, a.DB, `SELECT id, body FROM posts WHERE id = ANY($1)`, []any{part}, func(rows pgx.Rows) error {
				var id int64
				var body string
				if err := rows.Scan(&id, &body); err != nil {
					return err
				}
				n := normText(body)
				for _, w := range bait {
					if strings.Contains(n, w.norm) {
						out[id] = heatFlag{kind: "bait", note: "bait " + w.Word, wordID: w.ID}
						break
					}
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
		if rules.SurgePeople == 0 && rules.MutualPeople == 0 {
			continue
		}
		err := rowsEach(ctx, a.DB, heatFlagSQL, []any{part, now, rules.WindowDays}, func(rows pgx.Rows) error {
			var id int64
			var people, hour, cold, mutual int
			if err := rows.Scan(&id, &people, &hour, &cold, &mutual); err != nil {
				return err
			}
			if _, ok := out[id]; ok {
				return nil
			}
			switch {
			case rules.MutualPeople > 0 && mutual >= rules.MutualPeople && mutual*100 > rules.MutualShare*people:
				out[id] = heatFlag{kind: "mutual", note: fmt.Sprintf("mutual %d %d", mutual, people)}
			case rules.SurgePeople > 0 && hour >= rules.SurgePeople && cold*100 > rules.SurgeCold*hour:
				out[id] = heatFlag{kind: "surge", note: fmt.Sprintf("surge %d %d", hour, cold)}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// heatLog notes what happened to a post's tier or reach.
func heatLog(ctx context.Context, q Querier, postID int64, s reachState, what string, adminID int64, note string) error {
	_, err := q.Exec(ctx, `INSERT INTO post_heat_log (post_id, heat, tier, reach_km, what, admin_id, note) VALUES ($1, $2, $3, $4, $5, nullif($6, 0), $7)`,
		postID, s.Heat, s.Tier, s.Km, what, adminID, cutText(note, 500))
	return err
}

// ---- the cities a post is read in ----

// cityBook is every city customers see, to tell which read a post from afar.
type cityBook struct {
	all   []*plazaInfo
	byID  map[int64]*plazaInfo
	rules HeatRules
}

func (a *App) cityBook(ctx context.Context, cr CommunityRules, rules HeatRules) (*cityBook, error) {
	all, err := allPlazas(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	b := &cityBook{byID: map[int64]*plazaInfo{}, rules: rules}
	for _, p := range all {
		b.byID[p.ID] = p
		if p.shown(cr) && p.Center != nil {
			b.all = append(b.all, p)
		}
	}
	return b, nil
}

// farCity is a city that reads a post from past its circle.
type farCity struct {
	*plazaInfo
	km float64
}

// far lists the cities that read a post from afar: those whose circle it
// is outside of, by no more than km (§6.2), that take posts from afar, in
// its country or across a border open both ways (§6.5); the nearest first.
// Across a border it is from afar however near it is: a city's own list is
// of its own country (review d70f746 B24-8). The same rule as the plaza's
// list (PlazaFeed).
func (b *cityBook) far(plazaID int64, at *LatLng, km int) []farCity {
	home := b.byID[plazaID]
	if home == nil || at == nil || km <= 0 {
		return nil
	}
	var out []farCity
	for _, z := range b.all {
		if !z.HeatIn || !b.rules.crosses(home.Country, z.Country) {
			continue
		}
		if d := circleKm(*z.Center, *at); (d > float64(z.RadiusKm) || z.Country != home.Country) && d <= float64(z.RadiusKm+km) {
			out = append(out, farCity{z, d})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].km < out[j].km })
	return out
}

// names is the first few of the cities, for a line of text.
func cityNames(list []farCity, lang string, n int) []string {
	out := []string{}
	for _, c := range list[:min(n, len(list))] {
		out = append(out, c.nameIn(lang))
	}
	return out
}

// tellHeatUp tells a post's writer it is read in more cities now (§8):
// a customer in their messages, a store in the platform's notes. cities are
// those that read it from afar, one at least.
func (a *App) tellHeatUp(ctx context.Context, tx pgx.Tx, p *heatPost, s reachState, cities []farCity) error {
	if p.customerID == 0 {
		if p.branchID == 0 {
			return nil
		}
		names := strings.Join(cityNames(cities, "zh", 3), "、")
		text := fmt.Sprintf("你的一条动态上热门了：热度 %d，%s的广场也能看到。", s.Heat, names)
		if len(cities) > 3 {
			text = fmt.Sprintf("你的一条动态上热门了：热度 %d，%s等 %d 个城市的广场也能看到。", s.Heat, names, len(cities))
		}
		return enqueue(ctx, tx, "community_store_note", &storeNoteJob{BranchID: p.branchID, Text: text + "在“店铺动态”里能看到每个城市有多少人看过。"})
	}
	var lang string
	if err := tx.QueryRow(ctx, `SELECT lang FROM customers WHERE id=$1`, p.customerID).Scan(&lang); err != nil && !isNoRows(err) {
		return err
	}
	zh, en := cityNames(cities, "zh", 3), cityNames(cities, "en", 3)
	m := Message{Kind: "community", Link: fmt.Sprintf("/p/%d", p.id), Title: "你的动态上热门了", TitleEn: "Your post is trending",
		Args: map[string]string{"heat": fmt.Sprint(s.Heat), "n": fmt.Sprint(len(cities)), "cities": strings.Join(cityNames(cities, lang, 3), cityJoin(lang))}}
	if len(cities) > 3 {
		m.Key = "community.heat_up_n"
		m.Body = fmt.Sprintf("热度 %d，%s等 %d 个城市的广场也能看到。", s.Heat, strings.Join(zh, "、"), len(cities))
		m.BodyEn = fmt.Sprintf("Heat %d: people in %s and %d more cities can see it in their plaza too.", s.Heat, strings.Join(en, ", "), len(cities)-3)
		m.Args["more"] = fmt.Sprint(len(cities) - 3)
	} else {
		m.Key = "community.heat_up"
		m.Body = fmt.Sprintf("热度 %d，%s的广场也能看到。", s.Heat, strings.Join(zh, "、"))
		m.BodyEn = fmt.Sprintf("Heat %d: people in %s can see it in their plaza too.", s.Heat, strings.Join(en, ", "))
	}
	return tell(ctx, tx, p.customerID, m)
}

// cityJoin is what goes between the names of cities in a language.
func cityJoin(lang string) string {
	if lang == "" || strings.HasPrefix(lang, "zh") || lang == "ja" {
		return "、"
	}
	return ", "
}

// ---- what the platform does by hand (§9.3) ----

// ReachIn is what the platform does to a post's reach.
type ReachIn struct {
	// Do: pass (放行: as far as its tier says), hold (不放: no further than
	// it is), auto (跟着热度走), local (只在本城), manual (推远: Km or All),
	// gamed (认定刷热度)
	Do  string `json:"do"`
	Km  int    `json:"km"`
	All bool   `json:"all"`
	// Days: manual and local last this long (local: 0 until the platform
	// changes it); Until: or until this time
	Days  int        `json:"days"`
	Until *time.Time `json:"until"`
	// Note: why, for hold, local and gamed: the writer is told
	Note string `json:"note"`
}

var (
	errHeatNotWaiting = Err(409, "HEAT_NOT_WAITING", "this post is not waiting for the platform")
	errHeatNotLive    = Err(409, "HEAT_NOT_LIVE", "this post is not in the plaza, or went out more than 30 days ago")
	errHeatGamed      = Err(409, "HEAT_GAMED", "the heat of this post was found made up already")
	errHeatFarOff     = Err(409, "HEAT_FAR_OFF", "its writer does not let cities further away read their posts")
	errHeatOff        = Err(409, "HEAT_OFF", "posts are not taken further now: turn the heat on first (it is off, or only watched)")
	errHeatStays      = Err(409, "HEAT_STAYS", "the posts of this writer stay in their city for now: a heat of theirs was found made up")
)

// heatActionKinds are the decisions about a post's reach its writer may appeal.
var heatActionKinds = []string{"reach_hold", "reach_local", "heat_gamed"}

// SetPostReach is the platform's hand on one post (§9.3): letting it through
// a tier that waits, holding it where it is, keeping it in its city, pushing
// it further for a time ("平台推荐"), giving it back to its heat, or finding
// its heat made up. The post's reach is worked out again at once. Holding,
// keeping local and "made up" are decisions the writer is told of with the
// reason, and may appeal.
func (a *App) SetPostReach(ctx context.Context, actor AdminActor, id int64, in ReachIn) error {
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 300 {
		return ErrValidation("the reason is at most 300 characters")
	}
	told := in.Do == "hold" || in.Do == "local" || in.Do == "gamed"
	if told && len([]rune(in.Note)) < 2 {
		return ErrValidation("say why: the writer is told")
	}
	now := time.Now()
	var until *time.Time
	switch {
	case in.Do != "manual" && in.Do != "local":
	case in.Until != nil:
		if !in.Until.After(now) || in.Until.After(now.AddDate(0, 0, heatHandDays)) {
			return ErrValidation(fmt.Sprintf("it lasts until a time in the next %d days", heatHandDays))
		}
		until = in.Until
	case in.Days < 0 || in.Days > heatHandDays || (in.Do == "manual" && in.Days == 0):
		return ErrValidation(fmt.Sprintf("it lasts 1 to %d days", heatHandDays))
	case in.Days > 0:
		u := now.AddDate(0, 0, in.Days)
		until = &u
	}
	km := in.Km
	if in.Do == "manual" {
		if in.All {
			km = heatAllKm
		} else if km < 1 || km > 5000 {
			return ErrValidation("a post is pushed 1 to 5000 km further, or to the whole country")
		}
	}
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var p *heatPost
		err := rowsEach(ctx, tx, heatStateSQL+` WHERE p.id=$2 AND p.status NOT IN ('deleted', 'removed') FOR UPDATE OF p`, []any{rules.GamedDays, id},
			func(rows pgx.Rows) (err error) { p, err = scanHeatState(rows, rules.Topics); return })
		if err != nil {
			return err
		}
		if p == nil {
			return ErrNotFound
		}
		s := p.was
		action := ""
		switch in.Do {
		case "pass":
			if s.Wait != "review" && s.Wait != "new" && s.Wait != "suspect" && s.Mode != "held" && (s.Flag == "" || p.facts.flagOK) {
				return errHeatNotWaiting
			}
			// through every tier it has reached; a higher one that asks for a look waits again
			rc := rules.in(p.country)
			s.OkKm = max(s.OkKm, rc.kmOf(min(s.Sticky, len(rc.Tiers))))
			s.Mode, s.SetKm, s.Until = "auto", 0, nil
		case "hold":
			s.Mode, s.SetKm, s.Until, action = "held", s.Km, nil, "reach_hold"
		case "auto":
			if s.Mode == "manual" {
				s.Km = s.offHand()
			}
			s.Mode, s.SetKm, s.Until = "auto", 0, nil
		case "local":
			s.Mode, s.SetKm, s.Until, s.Km, action = "local", 0, until, 0, "reach_local"
		case "manual":
			// said here, not left to do nothing: a post that cannot go anywhere
			switch {
			case rules.Mode != "on":
				return errHeatOff // reach() takes none anywhere (review d70f746 B28a…B32-9)
			case !p.facts.live:
				return errHeatNotLive
			case !p.facts.farOK:
				return errHeatFarOff
			case p.facts.void || p.facts.gamed:
				return errHeatStays
			}
			s.Mode, s.SetKm, s.Until = "manual", km, until
		case "gamed":
			if p.facts.void {
				return errHeatGamed
			}
			s.Heat, s.Tier, s.Km, action = 0, 0, 0, "heat_gamed"
		default:
			return ErrValidation("unknown thing to do")
		}
		// whatever the platform does but giving it back to its heat, it has looked
		if _, err := tx.Exec(ctx, `UPDATE posts SET reach_mode=$2, reach_set_km=$3, reach_until=$4, reach_ok_km=$5, reach_km=$6, reach_by=$7,
				heat=$8, heat_tier=$9, heat_gamed_at = CASE WHEN $10 THEN now() ELSE heat_gamed_at END,
				heat_flag_ok = heat_flag_ok OR ($11 AND heat_flag <> '') WHERE id=$1`,
			id, s.Mode, s.SetKm, s.Until, s.OkKm, s.Km, actor.ID, s.Heat, s.Tier, in.Do == "gamed", in.Do != "auto"); err != nil {
			return err
		}
		if err := heatLog(ctx, tx, id, s, in.Do, actor.ID, in.Note); err != nil {
			return err
		}
		// what was decided before and no longer holds is over
		if in.Do == "pass" || in.Do == "auto" || in.Do == "manual" {
			if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE target_kind='post' AND target_id=$1
				AND kind IN ('reach_hold', 'reach_local') AND lifted_at IS NULL`, id); err != nil {
				return err
			}
		}
		if action != "" {
			t, err := a.loadTarget(ctx, tx, "post", id, false)
			if err != nil {
				return err
			}
			ai := actionIn{Kind: action, Target: t, Note: in.Note, By: actor.ID}
			switch action {
			case "reach_local":
				ai.Until, ai.Days = until, in.Days
			case "heat_gamed":
				u := now.AddDate(0, 0, rules.GamedDays)
				ai.Until, ai.Days = &u, rules.GamedDays
			}
			act, err := a.recordAction(ctx, tx, ai)
			if err != nil {
				return err
			}
			if t.CustomerID != 0 {
				if err := a.noticeAction(ctx, tx, cr, act); err != nil {
					return err
				}
			} else if t.BranchID != 0 {
				if err := enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: t.BranchID, Text: storeReachText(t, action, in.Note, rules.GamedDays, cr.AppealDays)}); err != nil {
					return err
				}
			}
		}
		return adminAudit(ctx, tx, actor, "community.heat_reach", "post", id,
			map[string]any{"do": in.Do, "km": km, "days": in.Days, "until": until, "note": in.Note})
	})
	if err != nil {
		return err
	}
	a.reheat(ctx, id)
	return nil
}

// reheat works one post out again after what was decided about it was
// saved: the decision stands whatever comes of it, the worker does it again
// within five minutes (review d70f746 B24-14: the platform read "failed").
func (a *App) reheat(ctx context.Context, id int64) {
	if _, err := a.runHeat(ctx, []int64{id}); err != nil {
		log.Printf("post %d: heat not worked out after a decision, the worker does: %v", id, err)
	}
}

// storeReachText tells a store what the platform decided about a post's reach.
func storeReachText(t *modTarget, action, why string, gamedDays, appealDays int) string {
	body := cutText(strings.Join(strings.Fields(t.Body), " "), 40)
	what := fmt.Sprintf("你的一条动态暂时不再往更远的城市展示：“%s”。", body)
	switch action {
	case "reach_local":
		what = fmt.Sprintf("你的一条动态现在只在本城的广场展示：“%s”。", body)
	case "heat_gamed":
		what = fmt.Sprintf("你的一条动态被平台认定刷热度：“%s”。它的热度已清零，%d 天内你的动态只在本城的广场展示。", body, gamedDays)
	}
	return fmt.Sprintf("%s原因：%s。觉得处理错了，可以在 %d 天内到“店铺动态”里点“申诉”。", what, why, appealDays)
}

// heatAppealWon undoes a decision about a post's reach whose appeal was
// upheld: the post goes by its heat again; one held is let through the tier
// it waited at; one whose heat was "made up" has its heat back.
func heatAppealWon(ctx context.Context, tx pgx.Tx, kind string, postID int64) error {
	switch kind {
	case "reach_hold":
		rules, err := readHeatRules(ctx, tx)
		if err != nil {
			return err
		}
		var sticky int
		var country string
		if err := tx.QueryRow(ctx, `SELECT p.reach_tier, coalesce((SELECT z.country_code FROM plazas z WHERE z.id = p.plaza_id), '')
			FROM posts p WHERE p.id=$1`, postID).Scan(&sticky, &country); err != nil && !isNoRows(err) {
			return err
		}
		rules = rules.in(country)
		_, err = tx.Exec(ctx, `UPDATE posts SET reach_mode='auto', reach_set_km=0, reach_until=NULL, reach_ok_km=greatest(reach_ok_km, $2)
			WHERE id=$1 AND reach_mode='held'`, postID, rules.kmOf(min(sticky, len(rules.Tiers))))
		return err
	case "reach_local":
		_, err := tx.Exec(ctx, `UPDATE posts SET reach_mode='auto', reach_set_km=0, reach_until=NULL WHERE id=$1 AND reach_mode='local'`, postID)
		return err
	case "heat_gamed":
		_, err := tx.Exec(ctx, `UPDATE posts SET heat_gamed_at=NULL WHERE id=$1`, postID)
		return err
	}
	return nil
}

// heatEdited takes a post that is hot back to its city when what it says
// changed (§10: a post that went far as one thing must not stay there as
// another): the next run works its reach out again, and a tier the platform
// let it through is asked again. What the platform pushed by hand was its
// pick of what the post said then: that push is over too. Called where a
// post's words or pictures are changed, inside that change.
func heatEdited(ctx context.Context, tx pgx.Tx, postID int64) error {
	// the platform let what was suspect of it through as it was then: changed,
	// it is looked at again like any other, whatever the rules say of where it
	// is shown meanwhile (review d70f746 B24-4: rewritten as a "like to win"
	// it went on to other cities unseen)
	if _, err := tx.Exec(ctx, `UPDATE posts SET heat_flag='', heat_flag_at=NULL, heat_flag_ok=false WHERE id=$1 AND heat_flag_ok`, postID); err != nil {
		return err
	}
	rules, err := readHeatRules(ctx, tx)
	if err != nil || !rules.EditBack || rules.Mode == "off" {
		return err
	}
	var heat, tier int
	err = tx.QueryRow(ctx, `UPDATE posts SET reach_km=0, reach_ok_km=0, reach_wait='',
			reach_mode = CASE WHEN reach_mode = 'manual' THEN 'auto' ELSE reach_mode END,
			reach_set_km = CASE WHEN reach_mode = 'manual' THEN 0 ELSE reach_set_km END,
			reach_until = CASE WHEN reach_mode = 'manual' THEN NULL ELSE reach_until END
		WHERE id=$1 AND (reach_km > 0 OR reach_ok_km > 0 OR reach_wait <> '' OR reach_mode = 'manual') RETURNING heat, heat_tier`, postID).Scan(&heat, &tier)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return heatLog(ctx, tx, postID, reachState{Heat: heat, Tier: tier}, "edit", 0, "")
}

// ---- what readers see ----

// markFarPost says on a post opened from a city's plaza that it is there
// from afar (§7.3): out in the plaza, past the city's circle by no more
// than its reach, in the city's country. Where it is and how far, from the
// reader when known, else from the city's middle.
func (a *App) markFarPost(ctx context.Context, r *postRow, plazaID int64, at *LatLng) error {
	if r.Status != "published" || r.lat == nil || r.lng == nil || r.reachKm <= 0 || r.PlazaID == 0 {
		return nil
	}
	hr, err := readHeatRules(ctx, a.DB)
	if err != nil || hr.Mode != "on" {
		return err
	}
	z, err := loadPlaza(ctx, a.DB, plazaID)
	if err == errPlazaNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	// a city that takes none from afar; one of a country the post does not cross into (§6.5)
	var in, abroad bool
	if err := a.DB.QueryRow(ctx, `SELECT p.plaza = 'in' AND z.country_code = ANY($2), z.country_code <> $3
		FROM posts p JOIN plazas z ON z.id = p.plaza_id WHERE p.id=$1`, r.ID, hr.sources(z.Country), z.Country).Scan(&in, &abroad); err != nil || !in || !z.HeatIn || z.Center == nil {
		return err
	}
	here := LatLng{*r.lat, *r.lng}
	if d := circleKm(*z.Center, here); d <= float64(z.RadiusKm) && !abroad || d > float64(z.RadiusKm+r.reachKm) {
		return nil
	}
	r.far, r.Area = true, r.area
	from := z.Center
	if at != nil && validLatLng(*at) {
		g := plazaGrid(*at)
		from = &g
	}
	km := plazaKm(*from, here)
	r.Km = &km
	hr.mark(r, false)
	return nil
}

// ---- what a store sees of its posts' reach (§8) ----

// PostReach is how far a store's post is read: the tier its heat reached
// and what is missing to the next (Next; 0 at the last), in how many cities
// from afar (All: its whole country; Pick: by the platform's hand), why it
// stays in its city when it does (Stay: topic, wait, reports, held, local,
// gamed), and what each city saw of it.
type PostReach struct {
	Tier   int        `json:"tier"`
	Next   int        `json:"next,omitempty"`
	CityN  int        `json:"city_n"`
	All    bool       `json:"all,omitempty"`
	Pick   bool       `json:"pick,omitempty"`
	Stay   string     `json:"stay,omitempty"`
	Cities []HeatCity `json:"cities"`
}

// storeReach fills in, on a store's own list, how far each post in the
// plaza is read with the numbers city by city, and what the platform last
// decided about its reach (to appeal). Nothing while hot posts are not read
// further away.
func (a *App) storeReach(ctx context.Context, branchID int64, cr CommunityRules, ps []*postRow, out []FeedPost) error {
	rules, err := readHeatRules(ctx, a.DB)
	if err != nil || rules.Mode != "on" || len(ps) == 0 {
		return err
	}
	book, err := a.cityBook(ctx, cr, rules)
	if err != nil {
		return err
	}
	var ids []int64
	for _, p := range ps {
		ids = append(ids, p.ID)
	}
	type state struct {
		wait  string
		gamed bool
	}
	states := map[int64]state{}
	// gamed: its own heat was found made up, or that of another post of
	// its brand in the rules' last days (as reach goes by)
	if err := rowsEach(ctx, a.DB, `SELECT p.id, p.reach_wait, p.heat_gamed_at IS NOT NULL OR EXISTS (SELECT 1 FROM posts g
			WHERE g.heat_gamed_at > now() - make_interval(days => $2) AND g.author = 'brand' AND g.brand_id = p.brand_id)
		FROM posts p WHERE p.id = ANY($1)`, []any{ids, rules.GamedDays}, func(rows pgx.Rows) error {
		var id int64
		var s state
		if err := rows.Scan(&id, &s.wait, &s.gamed); err != nil {
			return err
		}
		states[id] = s
		return nil
	}); err != nil {
		return err
	}
	for i, p := range ps {
		if p.Status != "published" || p.Plaza != "in" || p.Audience == "groups" {
			continue
		}
		r := &PostReach{Tier: p.heatTier, All: p.reachKm >= heatAllKm, Pick: p.reachMode == "manual"}
		tiers := rules.Tiers
		if z := book.byID[p.PlazaID]; z != nil {
			tiers = rules.in(z.Country).Tiers
		}
		if p.heatTier < len(tiers) {
			r.Next = tiers[p.heatTier].Heat - p.heatNow
		}
		var at *LatLng
		if p.lat != nil && p.lng != nil {
			at = &LatLng{*p.lat, *p.lng}
		}
		if r.Cities, err = a.postCities(ctx, book, p.ID, p.PlazaID, at, p.reachKm, "zh"); err != nil {
			return err
		}
		for _, c := range r.Cities {
			if c.Now {
				r.CityN++
			}
		}
		switch s := states[p.ID]; {
		case s.gamed:
			r.Stay = "gamed"
		case p.reachMode == "local" || p.reachMode == "held":
			r.Stay = p.reachMode
		case p.reachMode != "manual" && !slices.Contains(rules.Topics, "store"):
			r.Stay = "topic"
		case s.wait == "review" || s.wait == "new" || s.wait == "suspect":
			r.Stay = "wait"
		case s.wait == "reports":
			r.Stay = "reports"
		}
		out[i].Reach = r
	}
	// what the platform decided about a post's reach and still stands: kept
	// in its city for a time, not once that is over (review d70f746 B24-6)
	return rowsEach(ctx, a.DB, `SELECT DISTINCT ON (target_id) target_id, id, kind, created_at, appeal, note FROM moderation_actions
		WHERE branch_id=$1 AND target_kind='post' AND target_id = ANY($2) AND kind = ANY($3) AND lifted_at IS NULL AND appeal <> 'overturned'
			AND (kind <> 'reach_local' OR until IS NULL OR until > now())
		ORDER BY target_id, id DESC`, []any{branchID, ids, heatActionKinds}, func(rows pgx.Rows) error {
		var postID int64
		var act PostAction
		if err := rows.Scan(&postID, &act.ID, &act.Kind, &act.At, &act.Appeal, &act.Note); err != nil {
			return err
		}
		if act.Appeal == "" {
			if until := act.At.Add(time.Duration(cr.AppealDays) * 24 * time.Hour); until.After(time.Now()) {
				act.Until = &until
			}
		}
		for i := range out {
			if out[i].ID == postID {
				out[i].HeatAction = &act
			}
		}
		return nil
	})
}
