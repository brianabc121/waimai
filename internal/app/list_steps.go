package app

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The lists of 二手, 招聘 and 房屋 are read in steps
// (docs/PLAZA_CHANNELS_PERF_DESIGN.md §5, SP8–SP10): the first listChunk of
// the order asked for by an index alone, with no test in it; then the tests
// on those; the contents only of the twenty shown. When too few pass (a
// filter few pass, a page far down), the circle is read whole, a few columns
// of each. One query of it all made the database guess how many would pass,
// guess wrong and read the whole city, however few were shown.

// listChunk is how many the first step reads for a list with filters; none
// (0, in tests) and there is no first step.
var listChunk = 600

// listDeepest is how far down a list goes: what is asked for past it is
// refused, and the last page before it says there is no more.
const listDeepest = 3000

// listTable is what one of the lists is read from.
type listTable struct {
	from  string // the table and its alias: "market_listings l"
	alias string
	// phases come one after another in every order; the first has the
	// indexes, of the others there are few
	phases       []string
	lat, lng, at string
	// aux is one more number of a row the order needs (its price, its pay an
	// hour, 1 for a person's job), as float8
	aux string
	// slack: how much nearer than it is, in kilometres, a row may be said to be
	slack float64
	// group, where it is set: which part of its phase a row is in, one after
	// another, told from aux
	group func(p *listPick) int
}

// listArea is where a list looks: near by circleKm's rule, or a part of the
// map (box: south, west, north, east); open, wherever the tests say; none,
// anywhere, among the last candidateCap written.
type listArea struct {
	near *nearRule
	box  *[4]float64
	open bool
}

// listOrder is the order of a list: by key, the smaller first, then the
// newest. byDist: the key is how many kilometres from from the row is; else index is
// the first step's ORDER BY, by the key alone, and only what its index
// begins with; neither, and there is no first step.
type listOrder struct {
	from   LatLng
	byDist bool
	key    func(p *listPick) float64
	index  string
	only   func(arg func(any) string) string
	// all: how many there are is wanted too, so there is no first step
	all bool
}

// listPick is a row of a list before its contents are read.
type listPick struct {
	id       int64
	phase    int
	lat, lng float64
	at       time.Time
	aux      float64
	key      float64
}

func (p *listPick) cmp(q *listPick) int {
	switch {
	case p.phase != q.phase:
		return p.phase - q.phase
	case p.key != q.key:
		if p.key < q.key {
			return -1
		}
		return 1
	case !p.at.Equal(q.at):
		return q.at.Compare(p.at)
	case p.id != q.id:
		if p.id > q.id {
			return -1
		}
		return 1
	}
	return 0
}

// listTests are the tests of a list: its arguments are numbered as they are
// written, each query's from the first.
type listTests func(arg func(any) string) string

// first are the first need of a list. plain: nothing but the place is asked
// for, so that nearly all of the first step pass. all is how many of the
// first phase pass, where they were all read (o.all), else -1.
func (t *listTable) first(ctx context.Context, q Querier, area listArea, o listOrder, tests listTests, plain bool, need int) (out []listPick, all int, err error) {
	all = -1
	for i := range t.phases {
		if len(out) >= need {
			break
		}
		var got []listPick
		var enough bool
		if i == 0 && !o.all && listChunk > 0 && (area.open || area.near != nil && !area.near.far) && (o.byDist || o.index != "") {
			k := max(listChunk, 3*need)
			if plain {
				k = min(k, 2*need+20)
			}
			// again with what that says is enough, or with more where many
			// are as near as each other, while it is less than most
			// circles whole
			for !enough && k <= max(4*listChunk, 3*need) {
				var passed int
				if got, enough, passed, err = t.chunk(ctx, q, area, o, tests, need, k); err != nil {
					return nil, 0, err
				}
				if passed < need {
					k = max(k, k*(need+need/2)/max(passed, 1)) + listChunk/4
				} else {
					k *= 4
				}
			}
		}
		if !enough {
			var n int
			if got, n, err = t.whole(ctx, q, i, area, o, tests, need); err != nil {
				return nil, 0, err
			}
			if i == 0 {
				all = n
			}
		}
		out = append(out, got...)
	}
	return out[:min(need, len(out))], all, nil
}

// chunk is the first k of the order by the index, those of them that pass;
// enough: they are all there are, or need of them come before anything not
// read; passed how many passed.
func (t *listTable) chunk(ctx context.Context, q Querier, area listArea, o listOrder, tests listTests, need, k int) (out []listPick, enough bool, passed int, err error) {
	var args []any
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	src := `SELECT * FROM ` + t.from + ` WHERE ` + t.phases[0]
	if o.byDist {
		src += ` ORDER BY ` + t.point() + ` <-> point(` + arg(o.from[1]) + `::float8, ` + arg(o.from[0]) + `::float8)`
	} else {
		src += ` AND ` + o.only(arg) + ` ORDER BY ` + o.index
	}
	rows, err := q.Query(ctx, `SELECT `+t.cols()+`, (`+t.pass(area, tests, arg)+`) IS TRUE FROM (`+src+` LIMIT `+arg(k)+`) `+t.alias, replan(args)...)
	if err != nil {
		return nil, false, 0, err
	}
	n, far, last := 0, 0.0, math.Inf(-1)
	enough = true
	for rows.Next() {
		var p listPick
		var ok bool
		if err := p.scan(rows, &ok); err != nil {
			rows.Close()
			return nil, false, 0, err
		}
		p.key = o.key(&p)
		n++
		far = max(far, math.Hypot(p.lat-o.from[0], p.lng-o.from[1]))
		last = max(last, p.key)
		if ok {
			out = append(out, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, 0, err
	}
	passed = len(out)
	if n == k {
		if o.byDist {
			// all this near are read for certain; past it some may be missing
			safe := safeKm(o.from, far)
			if area.near == nil || safe <= area.near.reach(o.from) {
				out = slices.DeleteFunc(out, func(p listPick) bool { return p.key >= safe-t.slack })
				enough = len(out) >= need
			}
		} else {
			// so are those before the last one's key
			out = slices.DeleteFunc(out, func(p listPick) bool { return p.key >= last })
			enough = len(out) >= need
		}
		if !enough {
			return nil, false, passed, nil
		}
	}
	slices.SortFunc(out, func(x, y listPick) int { return x.cmp(&y) })
	return out[:min(need, len(out))], true, passed, nil
}

// safeKm is how near everything is read when the nearest by the map's
// degrees are, up to far degrees away: the kilometres of a degree of
// longitude there, the least there are; 0 past ±180°, where what is near is
// far by degrees.
func safeKm(from LatLng, far float64) float64 {
	if math.Abs(from[1])+far >= 180 {
		return 0
	}
	return far * 111 * math.Cos(math.Min(89, math.Abs(from[0])+far)*math.Pi/180)
}

// reach is how far from a point what the rule holds can be.
func (n *nearRule) reach(from LatLng) float64 {
	return metresBetween(from, n.at)/1000 + float64(n.km)*1.01
}

// whole are those of a phase that pass, all of the area read, a few columns
// of each, and how many they are. Past the circle it is the country: with
// the nearest first, so many of the nearest there too, and how many is not
// known (-1); by another order (the dearest first) all of it is read, as
// what is nearest says nothing of what comes first (review 1184f67 B59-1).
func (t *listTable) whole(ctx context.Context, q Querier, phase int, area listArea, o listOrder, tests listTests, need int) ([]listPick, int, error) {
	k := 0 // all
	if area.near != nil && area.near.far && o.byDist {
		k = max(listChunk, 2*need+60)
	}
	for {
		out, more, err := t.read(ctx, q, phase, area, o, tests, k, true)
		if err != nil {
			return nil, 0, err
		}
		if more {
			safe := 0.0
			for _, p := range out {
				safe = max(safe, math.Hypot(p.lat-o.from[0], p.lng-o.from[1]))
			}
			safe = safeKm(o.from, safe) - t.slack
			out = slices.DeleteFunc(out, func(p listPick) bool { return p.key >= safe })
			if len(out) < need {
				// one ring wider than the page, or the last page of all
				if k *= 6; k > 6*listDeepest || safe <= 0 {
					k = 0
				}
				continue
			}
		}
		all := len(out)
		if area.near != nil && area.near.far {
			all = -1
		}
		slices.SortFunc(out, func(x, y listPick) int { return x.cmp(&y) })
		return out[:min(need, len(out))], all, nil
	}
}

// read is one reading of an area: its rows that pass, in no order; with k
// the k nearest of them, more when there may be others. byPlace: found by
// where they are.
func (t *listTable) read(ctx context.Context, q Querier, phase int, area listArea, o listOrder, tests listTests, k int, byPlace bool) (out []listPick, more bool, err error) {
	var args []any
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	sql := `SELECT ` + t.cols() + ` FROM ` + t.from + ` WHERE ` + t.phases[phase]
	if byPlace {
		sql += t.around(area, arg)
	}
	sql += ` AND ` + t.pass(area, tests, arg)
	if area.near == nil && area.box == nil && !area.open {
		sql += ` ORDER BY ` + t.alias + `.id DESC LIMIT ` + arg(candidateCap)
	} else if k > 0 {
		sql += ` ORDER BY ` + t.point() + ` <-> point(` + arg(o.from[1]) + `::float8, ` + arg(o.from[0]) + `::float8) LIMIT ` + arg(k)
	}
	err = rowsEach(ctx, q, sql, replan(args), func(r pgx.Rows) error {
		var p listPick
		if err := p.scan(r); err != nil {
			return err
		}
		p.phase, p.key = phase, o.key(&p)
		if t.group != nil {
			p.phase += t.group(&p)
		}
		out = append(out, p)
		return nil
	})
	return out, k > 0 && len(out) == k, err
}

// after are those of the first phase that pass and come after a pick, in
// order: what is promoted further down the list, at most candidateCap. The
// tests name the few they look for, which are found by that.
func (t *listTable) after(ctx context.Context, q Querier, area listArea, o listOrder, tests listTests, last listPick) ([]listPick, error) {
	if last.phase > 0 {
		return nil, nil
	}
	out, _, err := t.read(ctx, q, 0, area, o, tests, 0, false)
	if err != nil {
		return nil, err
	}
	out = slices.DeleteFunc(out, func(p listPick) bool { return p.cmp(&last) <= 0 })
	slices.SortFunc(out, func(x, y listPick) int { return x.cmp(&y) })
	return out[:min(candidateCap, len(out))], nil
}

func (t *listTable) point() string { return `point(` + t.lng + `, ` + t.lat + `)` }

func (t *listTable) cols() string {
	return strings.Join([]string{t.alias + `.id`, t.lat, t.lng, t.at, t.aux}, `, `)
}

func (p *listPick) scan(r pgx.Rows, more ...any) error {
	var lat, lng *float64
	if err := r.Scan(append([]any{&p.id, &lat, &lng, &p.at, &p.aux}, more...)...); err != nil {
		return err
	}
	if lat != nil && lng != nil {
		p.lat, p.lng = *lat, *lng
	}
	return nil
}

// pass is what a row must pass: the place, and the list's own tests.
func (t *listTable) pass(area listArea, tests listTests, arg func(any) string) string {
	where := ``
	if area.box != nil {
		where = boxSQL(t.lat, t.lng, *area.box, arg)
	} else {
		where = area.near.whereSQL(t.lat, t.lng, arg)
	}
	return strings.TrimPrefix(where+tests(arg), ` AND `)
}

// around has the index of the points find a circle, unless it crosses
// ±180°. Not in the first step nor with an order and a limit: the database
// takes it for far fewer rows than there are.
func (t *listTable) around(area listArea, arg func(any) string) string {
	if area.near == nil || area.near.far {
		return ``
	}
	at, lat := area.near.at, float64(area.near.km)/111.32
	lng := lat / math.Max(0.1, math.Cos(at[0]*math.Pi/180))
	if at[1]-lng < -180 || at[1]+lng > 180 {
		return ``
	}
	f := func(v float64) string { return arg(v) + `::float8` }
	return ` AND ` + t.point() + ` <@ box(point(` + f(at[1]-lng) + `, ` + f(at[0]-lat) + `), point(` + f(at[1]+lng) + `, ` + f(at[0]+lat) + `))`
}

// replan has the database plan a query for the numbers it is asked with,
// each time: after a few times it would take one plan for all, and not see
// that only a few rows are wanted.
func replan(args []any) []any {
	return append([]any{pgx.QueryExecModeCacheDescribe}, args...)
}

// blockedPeopleSQL: the owner (a column) and the reader ($ of their id)
// have not blocked each other; who has is asked once, not of each row.
func blockedPeopleSQL(owner, reader string) string {
	return ` AND (` + owner + ` = ` + reader + ` OR ` + owner + ` <> ALL (ARRAY(SELECT k.blocked_id FROM customer_blocks k WHERE k.customer_id = ` + reader + `
		UNION ALL SELECT k.customer_id FROM customer_blocks k WHERE k.blocked_id = ` + reader + `)))`
}

// pickedIDs are the ids of picks.
func pickedIDs(l []listPick) []int64 {
	out := make([]int64, len(l))
	for i, p := range l {
		out[i] = p.id
	}
	return out
}

// inPicked puts what was read of picks in their order; one gone since is
// left out.
func inPicked[T any](picks []listPick, list []T, id func(T) int64) []T {
	by := map[int64]T{}
	for _, x := range list {
		by[id(x)] = x
	}
	out := make([]T, 0, len(picks))
	for _, p := range picks {
		if x, ok := by[p.id]; ok {
			out = append(out, x)
		}
	}
	return out
}

// newestKey is the key of the newest first.
func newestKey(p *listPick) float64 { return -float64(p.at.UnixMicro()) }
