package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// "附近" of the plaza, the newest first (docs/PLAZA_PERF_DESIGN.md PF5): each
// page goes on from the last post the one before looked at, where every page
// used to read the whole circle again and leave out what was shown. A post
// that goes out while someone reads moves nothing they have yet to see.

// plazaCursorMax: a cursor names forty posts at the most (nearCursor), and
// is never longer than this.
const plazaCursorMax = 640

// nearLook: so many posts are read at a time, for a page of twenty.
const nearLook = 40

// nearCursor is where a page of 附近 ended: the last post looked at; whether
// each of the last few shown was a store's; and the posts looked at and not
// shown yet, those whose turn it is and those that wait for others to come
// between (plazaRun).
type nearCursor struct {
	after          plazaKey
	stores         []bool
	ready, waiting []int64
}

func (c nearCursor) String() string {
	b := strings.Builder{}
	b.WriteString("n" + strconv.FormatInt(c.after.At.UnixMicro(), 36) + "." + strconv.FormatInt(c.after.ID, 36) + ".")
	for _, s := range c.stores {
		if s {
			b.WriteByte('s')
		} else {
			b.WriteByte('c')
		}
	}
	for _, ids := range [][]int64{c.ready, c.waiting} {
		b.WriteByte('.')
		for i, id := range ids {
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteString(strconv.FormatInt(id, 36))
		}
	}
	return b.String()
}

func parseNearCursor(s string) (c nearCursor, err error) {
	bad := ErrValidation("unknown cursor")
	p := strings.Split(strings.TrimPrefix(s, "n"), ".")
	if !strings.HasPrefix(s, "n") || len(p) != 5 || len(p[2]) >= plazaStoreRun {
		return c, bad
	}
	at, err1 := strconv.ParseInt(p[0], 36, 64)
	id, err2 := strconv.ParseInt(p[1], 36, 64)
	if err1 != nil || err2 != nil || at < 0 || id < 0 || at > time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro() {
		return c, bad
	}
	c.after = plazaKey{ID: id, At: time.UnixMicro(at)}
	for _, b := range p[2] {
		c.stores = append(c.stores, b == 's')
	}
	for i, into := range []*[]int64{&c.ready, &c.waiting} {
		if p[3+i] == "" {
			continue
		}
		for _, x := range strings.Split(p[3+i], "-") {
			id, err := strconv.ParseInt(x, 36, 64)
			if err != nil || id <= 0 || len(*into) >= plazaPageSize*2 {
				return c, bad
			}
			*into = append(*into, id)
		}
	}
	return c, nil
}

// plazaNear is a page of 附近. In a city with no middle yet it is what is its
// own (plazaOwnSQL).
func (a *App) plazaNear(ctx context.Context, v PostViewer, p *plazaInfo, stores []int64, hr HeatRules, q PlazaQuery, out *PlazaPage) (*PlazaPage, error) {
	var cur nearCursor
	if q.Cursor != "" {
		var err error
		if cur, err = parseNearCursor(q.Cursor); err != nil {
			return nil, err
		}
	}
	var cs *plazaParts
	if p.Center != nil {
		var err error
		if cs, err = a.plazaClauses(ctx, p, hr, v, q.Lang, nil); err != nil {
			return nil, err
		}
	}
	own := func(arg func(any) string) string {
		if cs == nil {
			return plazaOwnSQL
		}
		c := cs.with(arg)
		return `(` + c.inCircle() + ` AND ` + c.home() + ` AND ` + c.who() + `)`
	}
	none := func(func(any) string) string { return `false` }
	// look reads n posts at the most, the newest first: of these numbers
	// alone, or (nil) of all that come after a post
	look := func(in func(func(any) string) string, mine string, ids []int64, after plazaKey, n int) ([]*postRow, error) {
		args := sqlArgs{p.ID, stores, p.Mode == "open", v.CustomerID, q.Topic, q.Q}
		where := plazaWhere(in(args.add), mine)
		from := `posts p`
		if ids != nil {
			from = plazaAmongSQL(args.add(ids))
		} else if after.ID != 0 {
			at, id := args.add(after.At), args.add(after.ID)
			where += ` AND p.publish_at <= ` + at + ` AND (p.publish_at, p.id) < (` + at + `, ` + id + `)`
		}
		rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM `+from+` WHERE `+where+` ORDER BY p.publish_at DESC, p.id DESC LIMIT `+args.add(n), args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, scanPost)
	}

	run := &plazaRun{before: cur.stores}
	// those looked at before and not shown yet: asked for again, for the
	// reader may have blocked who wrote one, or it was taken down
	if kept := slices.Concat(cur.ready, cur.waiting); len(kept) > 0 {
		ps, err := look(own, plazaMineSQL, kept, plazaKey{}, len(kept))
		if err != nil {
			return nil, err
		}
		for i, id := range kept {
			if j := indexOfPost(ps, id); j < 0 {
				continue
			} else if i < len(cur.ready) {
				run.out = append(run.out, ps[j])
			} else {
				run.waiting = append(run.waiting, ps[j])
			}
		}
	}
	// the customer's own posts waiting for their video, or to be checked,
	// show to them in their city: a few, each at its time among the others
	var mine []*postRow
	if v.CustomerID != 0 {
		var err error
		if mine, err = look(none, plazaMineSQL, nil, cur.after, nearLook); err != nil {
			return nil, err
		}
	}
	newest := &plazaNewest{q: a.DB, p: p, after: cur.after}
	direct := cs == nil
	last := cur.after
	step := func(r *postRow) {
		run.step(r)
		last = plazaKey{ID: r.ID, At: r.At}
	}
	// one more than a page says there is another
	for ended := false; len(run.out) <= plazaPageSize; {
		if ended {
			run.release()
			run.end()
			break
		}
		var ps []*postRow
		if !direct {
			err := newest.take(ctx, nearLook, func(ids []int64, n int) ([]int64, error) {
				list, err := look(own, "", ids, plazaKey{}, n)
				ps = append(ps, list...)
				got := make([]int64, len(list))
				for i, r := range list {
					got[i] = r.ID
				}
				return got, err
			})
			if err != nil && err != errPlazaWindows {
				return nil, err
			}
			direct, ended = err != nil, err == nil && len(ps) < nearLook
		} else {
			var err error
			if ps, err = look(own, "", nil, last, nearLook); err != nil {
				return nil, err
			}
			ended = len(ps) < nearLook
		}
		// theirs show each at its time: those newer than what comes next
		mineTill := func(k plazaKey) {
			for len(mine) > 0 && len(run.out) <= plazaPageSize && (mine[0].At.After(k.At) || mine[0].At.Equal(k.At) && mine[0].ID > k.ID) {
				step(mine[0])
				mine = mine[1:]
			}
		}
		for _, r := range ps {
			if mineTill(plazaKey{ID: r.ID, At: r.At}); len(run.out) > plazaPageSize {
				break
			}
			step(r)
		}
		switch {
		case ended:
			mineTill(plazaKey{})
		case newest.after.ID != 0 && len(newest.left) == 0 && len(run.out) <= plazaPageSize &&
			(last.ID == 0 || newest.after.At.Before(last.At)):
			// all of the window was looked at: go on from where it ended, not
			// from the last of it that the reader may be shown
			if mineTill(newest.after); len(run.out) <= plazaPageSize {
				last = newest.after
			}
		}
	}
	ps := run.out
	if len(ps) > plazaPageSize {
		next := nearCursor{after: last, stores: run.tail(plazaPageSize)}
		for _, r := range ps[plazaPageSize:] {
			next.ready = append(next.ready, r.ID)
		}
		for _, r := range run.waiting {
			next.waiting = append(next.waiting, r.ID)
		}
		ps, out.More, out.Cursor = ps[:plazaPageSize], true, next.String()
	}
	if p.Center != nil {
		if err := markFar(ctx, a.DB, p, ps); err != nil {
			return nil, err
		}
	}
	if err := a.plazaShow(ctx, v, p, hr, q, ps); err != nil {
		return nil, err
	}
	out.Posts = postsOf(ps)
	return out, nil
}
