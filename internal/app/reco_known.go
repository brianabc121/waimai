package app

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Finding what "推荐" may show a reader, asked once (docs/PLAZA_PERF_DESIGN.md
// PF13). The places its candidates come from (the city's newest, its good
// ones, hot from afar, of the country, of the world, new posts on trial, the
// followed's, those like the last few the reader liked) each used to ask of
// every post there is the same long question of what this reader may be
// shown. Now each place names its best few hundred posts by an index or by a
// list made with the heat, with no regard to who reads; the question is
// asked of all of these together, once; and each place takes its own from
// the answer. Where too few of a place's few hundred pass, that place is
// asked of all there are, as before.

// (Variables only so that a test can make them small.)
var (
	// recoLead: so many posts at the head of a place are asked of, three
	// times and more what a place gives a reading
	recoLead = 300
	// recoTogether: false has every place asked by itself, of all there are
	recoTogether = true
	// plazaPicksFor: a list made longer ago is not gone by (the worker stands still)
	plazaPicksFor = 15 * time.Minute
)

// recoPlace is one of the places candidates come from: its condition over
// posts p, and its order, for the database and for what is known already.
type recoPlace struct {
	flag  int
	in    func(cs *plazaParts, arg func(any) string) string
	order string
	cmp   func(a, b *recoFact) int
}

// The places a fact speaks of, as the bits of recoFact.in.
const (
	recoAtCity = iota
	recoAtGood
	recoAtHot
	recoAtCountry
	recoAtWorld
	recoAtTrial
	recoPlaces
)

// recoFact is what was found out of a post the reader may be shown: which
// places have it, and what these go by.
type recoFact struct {
	id                      int64
	at                      time.Time
	heat, q, views, passing int
	in                      [recoPlaces]bool
}

func newestFact(a, b *recoFact) int {
	if c := b.at.Compare(a.at); c != 0 {
		return c
	}
	return cmp.Compare(b.id, a.id)
}

func hotFact(a, b *recoFact) int {
	return cmp.Or(cmp.Compare(b.heat, a.heat), cmp.Compare(b.id, a.id))
}

func bestFact(a, b *recoFact) int {
	return cmp.Or(cmp.Compare(b.q, a.q), hotFact(a, b))
}

// goodFact is plazaGoodOrder.
func goodFact(a, b *recoFact) int {
	return cmp.Or(cmp.Compare(b.passing, a.passing), hotFact(a, b))
}

func freshFact(a, b *recoFact) int {
	return cmp.Or(cmp.Compare(a.views, b.views), cmp.Compare(b.id, a.id))
}

// recoKnown is what one reading of "推荐" found out so far: R is what is read
// of a candidate.
type recoKnown[R any] struct {
	asked map[int64]bool
	facts map[int64]*recoFact
	rows  map[int64]R
	// read reads the candidates of these numbers
	read func(ids []int64) (map[int64]R, error)
}

func newRecoKnown[R any](read func(ids []int64) (map[int64]R, error)) *recoKnown[R] {
	return &recoKnown[R]{asked: map[int64]bool{}, facts: map[int64]*recoFact{}, rows: map[int64]R{}, read: read}
}

// all says whether every one of these was asked of.
func (k *recoKnown[R]) all(ids []int64) bool {
	return !slices.ContainsFunc(ids, func(id int64) bool { return !k.asked[id] })
}

// of are those of the posts a place has, in its order.
func (k *recoKnown[R]) of(pl *recoPlace, ids []int64) []int64 {
	var fs []*recoFact
	had := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if f := k.facts[id]; f != nil && f.in[pl.flag] && !had[id] {
			had[id] = true
			fs = append(fs, f)
		}
	}
	slices.SortFunc(fs, pl.cmp)
	out := make([]int64, len(fs))
	for i, f := range fs {
		out[i] = f.id
	}
	return out
}

// take are the candidates of these numbers, in the order given.
func (k *recoKnown[R]) take(ids []int64) ([]R, error) {
	var more []int64
	for _, id := range ids {
		if _, ok := k.rows[id]; !ok {
			more = append(more, id)
		}
	}
	if len(more) > 0 {
		got, err := k.read(more)
		if err != nil {
			return nil, err
		}
		for id, r := range got {
			k.rows[id] = r
		}
	}
	out := make([]R, 0, len(ids))
	for _, id := range ids {
		if r, ok := k.rows[id]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// recoLeads are the heads of the places past the city's circle: the posts
// each of them would have first, whoever reads. nil: not known, the place is
// to be asked of all there are; whole: that is all it has.
type recoLeads struct {
	ids   [recoPlaces][]int64
	whole [recoPlaces]bool
}

// readRecoLeads reads them for a city that takes posts from afar: what is
// read far away (all of it is hot, and there are few), what the lists made
// with the heat say may travel, and the new posts of the country that may.
func readRecoLeads(ctx context.Context, q Querier, cs *plazaParts, rr RecoRules) (*recoLeads, error) {
	args := sqlArgs{}
	n := args.add(recoLead + 1)
	home := `(SELECT z.id FROM plazas z WHERE z.country_code = ` + args.add(cs.p.Country) + `)`
	const best = ` ORDER BY p.heat_q DESC, p.heat DESC, p.id DESC LIMIT `
	picked := `SELECT p.id FROM plaza_picks g JOIN posts p ON p.id = g.post_id WHERE g.kind = 'travel' AND g.plaza_id IN `
	world := `'{}'::bigint[]`
	if cs.abroadOK {
		world = `ARRAY(` + picked + `(SELECT z.id FROM plazas z WHERE z.country_code <> ` + args.add(cs.p.Country) + ` AND NOT z.country_code = ANY(` + args.add(cs.hr.outOff()) + `))
			AND p.travel = 'any' AND p.lang = ANY(` + args.add(cs.langs) + `)` + best + n + `)`
	}
	var hot, country, abroad, trial []int64
	var made bool
	if err := q.QueryRow(ctx, `SELECT
		ARRAY(SELECT p.id FROM posts p WHERE p.reach_km > 0 AND p.status = 'published' AND p.plaza = 'in'
			AND (p.reach_km >= `+args.add(heatWorldKm)+` OR p.plaza_id IN `+home+`) ORDER BY p.heat DESC, p.id DESC LIMIT `+n+`),
		ARRAY(`+picked+home+best+n+`),
		`+world+`,
		ARRAY(SELECT p.id FROM posts p WHERE p.plaza_id IN `+home+` AND p.travel IN ('country', 'any') AND p.status = 'published' AND p.plaza = 'in'
			AND p.publish_at > now() - make_interval(hours => `+args.add(rr.TrialHours)+`::int) AND p.publish_at < now() - make_interval(hours => `+args.add(rr.TrialWiden)+`::int)
			AND p.heat_views < `+args.add(rr.TrialViews)+`::int ORDER BY p.heat_views, p.id DESC LIMIT `+n+`),
		coalesce((SELECT s.picks_at > now() - make_interval(secs => `+args.add(plazaPicksFor.Seconds())+`)
			AND s.picks_views <= `+args.add(rr.PassViews)+`::int AND s.picks_q <= `+args.add(int(rr.PassQ*100))+`::int FROM community_settings s), false)`,
		args...).Scan(&hot, &country, &abroad, &trial, &made); err != nil {
		return nil, err
	}
	l := &recoLeads{}
	set := func(at int, ids []int64) {
		if l.whole[at] = len(ids) <= recoLead; !l.whole[at] {
			ids = ids[:recoLead]
		}
		l.ids[at] = append([]int64{}, ids...)
	}
	set(recoAtHot, hot)
	set(recoAtTrial, trial)
	if made {
		set(recoAtCountry, country)
		set(recoAtWorld, abroad)
	}
	return l, nil
}

// ask asks of some posts what the reader may be shown of them, and which
// places have them. base is what every place leaves out (over p); each place
// is asked with the pieces of cs worked out once a post. trial: those of
// them that may be on trial; that takes a look at what else their writers
// wrote, and none of the others is asked for it.
func (k *recoKnown[R]) ask(ctx context.Context, q Querier, cs *plazaParts, args sqlArgs, base func(arg func(any) string) string, places [recoPlaces]*recoPlace, passViews int, ids, trial []int64) error {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return k.asked[id] })
	if len(ids) == 0 {
		return nil
	}
	c := cs.with(args.add)
	c.trial = args.add(append([]int64{}, trial...))
	from := plazaAmongSQL(args.add(ids)) + ` WHERE ` + plazaWhere(base(args.add), "")
	facts := c.inCircle() + ` AS in_circle, ` + c.home() + ` AS at_home, ` + c.who() + ` AS who_ok, ` + c.abroad() + ` AS from_abroad`
	c.asked = true
	sel := `p.id, p.publish_at, p.heat, p.heat_q, p.heat_views`
	for _, pl := range places {
		sel += `, coalesce(` + pl.in(c, args.add) + `, false)`
	}
	rows, err := q.Query(ctx, `SELECT `+sel+` FROM (SELECT p.*, `+facts+` FROM `+from+` OFFSET 0) p`, args...)
	if err != nil {
		return err
	}
	fs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*recoFact, error) {
		f := &recoFact{}
		to := []any{&f.id, &f.at, &f.heat, &f.q, &f.views}
		for i := range f.in {
			to = append(to, &f.in[i])
		}
		return f, row.Scan(to...)
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		k.asked[id] = true
	}
	for _, f := range fs {
		if f.passing = 100; f.views >= passViews {
			f.passing = f.q
		}
		k.facts[f.id] = f
	}
	return nil
}
