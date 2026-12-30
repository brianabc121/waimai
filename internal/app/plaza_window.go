package app

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The newest posts of a city's circle, a few hundred at a time
// (docs/PLAZA_PERF_DESIGN.md PF3, PF5). What a reader may be shown of a
// city is a long question, asked of every post it might be about; with a
// hundred thousand of them that took half a second for a page of ten. Here
// the numbers of the newest posts come first, by an index and with no
// regard to who reads, and the question is asked of those alone; when too
// few of them pass, of the next few hundred. What comes of it is what
// asking of all of them came to, in the same order.

// (Variables only so that a test can make them small.)
var (
	// plazaWindow: so many posts are looked at in one go
	plazaWindow = 600
	// plazaWindows: and this many times at most; a reader who has seen or
	// may not be shown nearly all of three thousand posts has the whole
	// question asked of all there are
	plazaWindows = 5
)

// errPlazaWindows: plazaWindows of them were looked at, and there are more.
var errPlazaWindows = errors.New("plaza: looked at enough windows")

// plazaKey is a post's place in a list of the newest first.
type plazaKey struct {
	ID int64
	At time.Time
}

// plazaNewest goes through the posts of a city's circle from the newest on,
// or from after a post on.
type plazaNewest struct {
	q Querier
	p *plazaInfo
	// after: where the last window ended (ID 0: at the newest)
	after plazaKey
	// since: only what went out after that (none: all there are)
	since time.Time
	// left: of the last window, what was not looked at yet; first: all of the first one
	left, first []int64
	reads       int
	ended       bool
}

// plazaSpanSQL is the test that the posts of a city, by their span (s, a
// line of plaza_spans), may lie in the city's circle: the box of the circle
// (circleSQL's) touches the box around all of them.
func plazaSpanSQL(p *plazaInfo, arg func(any) string) string {
	c, reach := *p.Center, float64(p.RadiusKm)/111.32
	cos := math.Max(0.1, math.Cos(c[0]*math.Pi/180))
	f := func(x float64) string { return arg(x) + `::float8` }
	box := `s.lat_max >= ` + f(c[0]-reach) + ` AND s.lat_min <= ` + f(c[0]+reach)
	switch w, e := c[1]-reach/cos, c[1]+reach/cos; {
	case e-w >= 360:
	case w < -180:
		box += ` AND (s.lng_max >= ` + f(w+360) + ` OR s.lng_min <= ` + f(e) + `)`
	case e > 180:
		box += ` AND (s.lng_max >= ` + f(w) + ` OR s.lng_min <= ` + f(e-360) + `)`
	default:
		box += ` AND s.lng_max >= ` + f(w) + ` AND s.lng_min <= ` + f(e)
	}
	return `(` + box + `)`
}

// plazaSpansFrom are the cities whose posts may lie in the city's circle, in
// its country: a row s for each.
func plazaSpansFrom(p *plazaInfo, arg func(any) string) string {
	return `(SELECT s.plaza_id FROM plaza_spans s JOIN plazas z ON z.id = s.plaza_id
		WHERE z.country_code = ` + arg(p.Country) + ` AND ` + plazaSpanSQL(p, arg) + `) s`
}

// read is the next window: the newest posts of each of those cities, and
// the newest of these.
func (w *plazaNewest) read(ctx context.Context) error {
	args := sqlArgs{}
	from := plazaSpansFrom(w.p, args.add)
	then := ``
	if w.after.ID != 0 {
		at, id := args.add(w.after.At), args.add(w.after.ID)
		then = ` AND i.publish_at <= ` + at + ` AND (i.publish_at, i.id) < (` + at + `, ` + id + `)`
	}
	if !w.since.IsZero() {
		then += ` AND i.publish_at > ` + args.add(w.since)
	}
	n := args.add(plazaWindow)
	rows, err := w.q.Query(ctx, `SELECT x.id, x.publish_at FROM `+from+` CROSS JOIN LATERAL (
			SELECT i.id, i.publish_at FROM posts i WHERE i.plaza_id = s.plaza_id AND i.status = 'published' AND i.plaza = 'in'`+then+`
			ORDER BY i.publish_at DESC, i.id DESC LIMIT `+n+`) x
		ORDER BY x.publish_at DESC, x.id DESC LIMIT `+n, args...)
	if err != nil {
		return err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[plazaKey])
	if err != nil {
		return err
	}
	w.left = make([]int64, len(keys))
	for i, k := range keys {
		w.left[i] = k.ID
	}
	if w.reads++; w.reads == 1 {
		w.first = w.left
	}
	if w.ended = len(keys) < plazaWindow; len(keys) > 0 {
		w.after = keys[len(keys)-1]
	}
	return nil
}

// take finds the next n that pass. look is asked of some posts by their
// numbers, and answers with those of them that pass, the newest first and n
// at the most. errPlazaWindows: it stopped short of n with more to look at.
func (w *plazaNewest) take(ctx context.Context, n int, look func(ids []int64, n int) ([]int64, error)) error {
	for n > 0 {
		if len(w.left) == 0 {
			switch {
			case w.ended:
				return nil
			case w.reads >= plazaWindows:
				return errPlazaWindows
			}
			if err := w.read(ctx); err != nil {
				return err
			}
			continue
		}
		got, err := look(w.left, n)
		if err != nil {
			return err
		}
		if len(got) < n {
			w.left = nil
		} else {
			w.left = w.left[slices.Index(w.left, got[len(got)-1])+1:]
		}
		n -= len(got)
	}
	return nil
}

// plazaAmongSQL is the posts p of these numbers and no others: they are
// fetched first, and what else is asked is asked of them (OFFSET 0 keeps
// PostgreSQL from turning the two around, which it did to its loss).
func plazaAmongSQL(ids string) string {
	return `(SELECT * FROM posts WHERE id = ANY(` + ids + `::bigint[]) OFFSET 0) p`
}

// ---- the lists shared by every reader (PF4) ----

// plazaPicksMax: so many posts of a city are kept in a list. A reader is
// shown the first hundred of them they may see and have not seen.
const plazaPicksMax = 400

// plazaGoodDays: the good posts are those of so many days.
const plazaGoodDays = `14`

// plazaGoodOrder puts posts p in the order of how good they are: a post
// fewer than passViews people met stands at the average.
func plazaGoodOrder(passViews string) string {
	return `(CASE WHEN p.heat_views >= ` + passViews + ` THEN p.heat_q ELSE 100 END) DESC, p.heat DESC, p.id DESC`
}

// plazaPicked are the posts of a list of the cities whose posts may lie in
// a city's circle. all: they are all there are, no city having more than its
// list holds; false where no list was made yet.
func plazaPicked(ctx context.Context, q Querier, kind string, p *plazaInfo) (ids []int64, all bool, err error) {
	args := sqlArgs{}
	ids, n, city := []int64{}, map[int64]int{}, int64(0)
	err = rowsEach(ctx, q, `SELECT g.plaza_id, g.post_id FROM `+plazaSpansFrom(p, args.add)+` JOIN plaza_picks g ON g.plaza_id = s.plaza_id AND g.kind = `+args.add(kind),
		args, func(rows pgx.Rows) error {
			var id int64
			if err := rows.Scan(&city, &id); err != nil {
				return err
			}
			n[city]++
			ids = append(ids, id)
			return nil
		})
	for _, k := range n {
		if k >= plazaPicksMax {
			return ids, false, err
		}
	}
	return ids, len(ids) > 0, err
}

// makePlazaPicks makes the lists anew: after the heat was worked out, for
// what is good, and what did well enough at home to travel (kind travel),
// changes with it alone. Only what changed is written.
func (a *App) makePlazaPicks(ctx context.Context, rr RecoRules) error {
	_, err := a.DB.Exec(ctx, `WITH picked AS MATERIALIZED (
			SELECT 'good' AS kind, z.id AS plaza_id, x.id AS post_id FROM plazas z CROSS JOIN LATERAL (
				SELECT p.id FROM posts p WHERE p.plaza_id = z.id AND p.status = 'published' AND p.plaza = 'in'
					AND p.publish_at > now() - interval '`+plazaGoodDays+` days'
				ORDER BY `+plazaGoodOrder(`$1::int`)+` LIMIT $2) x
			UNION ALL
			SELECT 'travel', z.id, x.id FROM plazas z CROSS JOIN LATERAL (
				SELECT p.id FROM posts p WHERE p.plaza_id = z.id AND p.travel IN ('country', 'any') AND p.status = 'published' AND p.plaza = 'in'
					AND p.publish_at > now() - interval '90 days' AND p.heat_views >= $1::int AND p.heat_q >= $3::int
				ORDER BY p.heat_q DESC, p.heat DESC, p.id DESC LIMIT $2) x
		), gone AS (
			DELETE FROM plaza_picks g WHERE NOT EXISTS (SELECT 1 FROM picked n WHERE n.kind = g.kind AND n.plaza_id = g.plaza_id AND n.post_id = g.post_id)
		), made AS (
			INSERT INTO community_settings (id, picks_at, picks_views, picks_q) VALUES (true, now(), $1::int, $3::int)
			ON CONFLICT (id) DO UPDATE SET picks_at = excluded.picks_at, picks_views = excluded.picks_views, picks_q = excluded.picks_q
		)
		INSERT INTO plaza_picks (kind, plaza_id, post_id) SELECT n.kind, n.plaza_id, n.post_id FROM picked n
		ON CONFLICT DO NOTHING`, rr.PassViews, plazaPicksMax, int(rr.PassQ*100))
	return err
}
