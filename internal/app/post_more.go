package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

// "更多推荐" under a post's comments (docs/PLAZA_RECO_DESIGN.md §10.7, RC70,
// RC71): what is like it. Of the plaza of the post's own city: first what
// is about the same things (its tags and its keywords), what those who
// liked it liked as well (RC81), of the same store, or by who wrote it;
// then the rest of the city, the hottest first. Read ten at a time for
// as long as there is more; one not signed in reads the first ten and is
// asked to sign in for the rest.
//
// It is chosen among a few hundred of the city's posts and no more: its
// newest, its hottest, the newest few of the same store and of the same
// writer, and the few that share its keywords or were liked by the same
// people (found by those, whatever their age). A city has ten thousand posts, and to tell of each how like this
// one it is would be to read them all for a page of ten (PERFORMANCE_DESIGN
// P18, TestQueryCosts).
//
// What the list leaves out: the post itself, the writer's few other posts
// the page shows above it already ("TA 的其他动态"), what is over (RC26) and,
// for a reader signed in, what they opened in the last days (RC52). Whom
// the plaza does not show a reader (blocked, hidden, kept out) is not here
// either: it is the plaza's own rule (plazaWhere).

const (
	// postMorePage: so many at a time
	postMorePage = 10
	// postMoreMax: the list goes no further
	postMoreMax = 200
	// postMoreSame: so many of the same store, and of the same writer, come
	// first for being that: the rest of theirs is ranked as anyone's
	postMoreSame = 6
	// what being of the same store, or by the same writer, counts for
	// beside the tags, which count for 1 at the most each
	postMoreStore, postMoreWriter = 0.6, 0.4
	// postMoreNew, postMoreHot: so many of the city's newest and of its
	// hottest are what it is chosen among
	postMoreNew, postMoreHot = 300, 100
	// postMoreLike: so many that share its keywords, and so many liked by
	// the same people, are found besides; postMoreWord: what each keyword
	// they share counts for, postMoreWords of them at most; being liked by
	// the same people counts for how alike that makes them (0–1)
	postMoreLike  = 30
	postMoreWord  = 0.5
	postMoreWords = 2
)

// PostMorePage is a page of "更多推荐".
type PostMorePage struct {
	Posts []FeedPost `json:"posts"`
	More  bool       `json:"more"`
	// SignIn: there is more, for those who sign in (RC71)
	SignIn bool `json:"sign_in,omitempty"`
}

// PostMore reads "更多推荐" of a post from offset on; or, told which posts
// the reader was shown of it already (shown), what comes after those: one of
// them opened in between is still counted among them, and nothing slips past
// between two pages (review bea0966 B24-8).
//
// from is the city whose plaza the reader reads, at where they are when
// that is known: a post more than postPlaceKm from the reader (from the
// middle of the city they read, when it is another and where they are is
// not known) does not say where it is.
func (a *App) PostMore(ctx context.Context, v PostViewer, id int64, offset int, from int64, at *LatLng, shown ...int64) (*PostMorePage, error) {
	if len(shown) > 0 {
		offset = len(shown)
	}
	if offset < 0 || offset > postMoreMax {
		return nil, ErrValidation("offset out of range")
	}
	out := &PostMorePage{Posts: []FeedPost{}}
	base, err := a.visiblePost(ctx, v, id)
	if err != nil {
		return nil, err
	}
	// not signed in: the first ten and no more
	if v.CustomerID == 0 && !v.Platform && offset > 0 {
		out.SignIn = true
		return out, nil
	}
	// a post of no city's plaza has nothing beside it
	if base.PlazaID == 0 || base.Status != "published" {
		return out, nil
	}
	p, err := loadPlaza(ctx, a.DB, base.PlazaID)
	if err == errPlazaNotFound || err == nil && (p.Mode == "closed" || p.Open == "off") && !v.Platform {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	hr, err := readHeatRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	rr, err := readRecoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	stores, _, err := plazaStores(ctx, a.DB, p.ID)
	if err != nil {
		return nil, err
	}
	// the writer's other posts the page shows above: not twice. A full row
	// of them says there may be more, which come first here; none says the
	// writer's page is not the reader's to see, or has no more
	above, err := a.PostOthers(ctx, v, id)
	if err != nil {
		return nil, err
	}
	skip := []int64{id}
	for _, o := range above {
		skip = append(skip, o.ID)
	}
	// the store it is of: its own, or the one a customer wrote about
	store := base.brandID
	if base.customerID != 0 {
		store = base.tagBrandID
	}
	args := []any{p.ID, stores, p.Mode == "open", v.CustomerID, "", ""}
	arg := func(x any) string { args = append(args, x); return fmt.Sprintf("$%d", len(args)) }
	// the city's own, as its tab 附近 has them
	in := plazaOwnSQL
	if p.Center != nil {
		cs, err := a.plazaClauses(ctx, p, hr, v, v.Lang, arg)
		if err != nil {
			return nil, err
		}
		in = `(` + cs.inCircle() + ` AND ` + cs.home() + ` AND ` + cs.who() + `)`
	}
	// not one the platform keeps out of what is recommended (§12.5)
	in = `(` + in + ` AND p.reco_off_at IS NULL AND p.id <> ALL(` + arg(skip) + `::bigint[]) AND NOT ` + postClosedSQL
	if v.CustomerID != 0 {
		in += ` AND (p.id = ANY(` + arg(append([]int64{}, shown...)) + `::bigint[]) OR p.id NOT IN (SELECT s.post_id FROM post_seen s
			WHERE s.who = ` + arg(fmt.Sprintf("c:%d", v.CustomerID)) + ` AND s.kind = 'open' AND s.day > current_date - ` + arg(rr.SeenDays) + `::int))`
	}
	in += `)`
	// foundIn: the first few, in an order, of what the reader may be shown,
	// of all there are or (ids) of these alone; cond narrows it, with val as its $%d
	foundIn := func(ids []int64, order string, limit int, cond string, val ...any) ([]int64, error) {
		ar := append(sqlArgs{}, args...)
		from := `posts p`
		if ids != nil {
			from = plazaAmongSQL(ar.add(ids))
		}
		where := plazaWhere(in, "")
		if len(val) > 0 {
			ar = append(ar, val[0])
			cond = fmt.Sprintf(cond, len(ar))
		}
		if cond != "" {
			where += ` AND ` + cond
		}
		limitAt := ar.add(limit)
		rows, err := a.DB.Query(ctx, `SELECT p.id FROM `+from+` WHERE `+where+` ORDER BY `+order+` LIMIT `+limitAt, ar...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[int64])
	}
	found := func(order string, limit int, cond string, val ...any) ([]int64, error) {
		return foundIn(nil, order, limit, cond, val...)
	}
	const newest = `p.publish_at DESC, p.id DESC`
	// the newest few of the same store and of the same writer: they come
	// first for being that
	var ofStore, ofWriter []int64
	if store != 0 {
		if ofStore, err = found(newest, postMoreSame, `((p.author = 'brand' AND p.brand_id = $%[1]d) OR p.tag_brand_id = $%[1]d)`, store); err != nil {
			return nil, err
		}
	}
	if base.customerID != 0 && len(above) >= postOthersMax {
		if ofWriter, err = found(newest, postMoreSame, `p.author = 'customer' AND p.customer_id = $%d`, base.customerID); err != nil {
			return nil, err
		}
	}
	// and the city's newest and hottest; the newest by windows of the
	// newest there are whoever reads (PLAZA_PERF_DESIGN PF3)
	var ofNew []int64
	err = errPlazaWindows
	if p.Center != nil {
		err = (&plazaNewest{q: a.DB, p: p}).take(ctx, postMoreNew, func(ids []int64, n int) ([]int64, error) {
			got, err := foundIn(ids, newest, n, "")
			ofNew = append(ofNew, got...)
			return got, err
		})
	}
	if err == errPlazaWindows {
		ofNew, err = found(newest, postMoreNew, "")
	}
	if err != nil {
		return nil, err
	}
	ofHot, err := found(`p.heat DESC, p.id DESC`, postMoreHot, `p.heat > 0`)
	if err != nil {
		return nil, err
	}
	// what shares its keywords, and what those who liked it liked as well:
	// found by that, then asked whether the reader may be shown them here
	var ofWords, ofAlike []int64
	for _, x := range []struct {
		into *[]int64
		sql  string
	}{{&ofWords, recoWordsSQL}, {&ofAlike, `SELECT s.other_id FROM post_similar s WHERE s.post_id = $1 ORDER BY s.sim DESC, s.other_id DESC LIMIT $2`}} {
		rows, err := a.DB.Query(ctx, x.sql, id, postMoreLike)
		if err != nil {
			return nil, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			continue
		}
		if *x.into, err = found(newest, len(ids), `p.id = ANY($%d::bigint[])`, ids); err != nil {
			return nil, err
		}
	}
	among := []int64{}
	have := map[int64]bool{}
	for _, ids := range [][]int64{ofStore, ofWriter, ofWords, ofAlike, ofNew, ofHot} {
		for _, x := range ids {
			if !have[x] {
				have[x] = true
				among = append(among, x)
			}
		}
	}
	// like it: the tags they share, each for the smaller of its two weights;
	// the keywords they share; how alike those who liked them make them;
	// of the coupons none of which is left (RC26) the rows found are told
	var order []int64
	if err := rowsEach(ctx, a.DB, `SELECT p.id, `+postSpentSQL+` FROM posts p WHERE p.id = ANY($1::bigint[])
		ORDER BY coalesce((SELECT sum(least(pt.w, bt.w)) FROM post_tags pt JOIN post_tags bt ON bt.tag_id = pt.tag_id AND bt.post_id = $2
				WHERE pt.post_id = p.id), 0)
			+ CASE WHEN p.id = ANY($3::bigint[]) THEN $4::float8 ELSE 0 END
			+ CASE WHEN p.id = ANY($5::bigint[]) THEN $6::float8 ELSE 0 END
			+ CASE WHEN p.id = ANY($7::bigint[]) THEN least((SELECT count(*) FROM post_keywords pk JOIN post_keywords bk ON bk.kw_id = pk.kw_id AND bk.post_id = $2
				JOIN reco_keywords k ON k.id = pk.kw_id AND NOT k.off WHERE pk.post_id = p.id), $8::int) * $9::float8 ELSE 0 END
			+ CASE WHEN p.id = ANY($10::bigint[]) THEN coalesce((SELECT s.sim FROM post_similar s WHERE s.post_id = $2 AND s.other_id = p.id), 0) ELSE 0 END
			DESC, p.heat DESC, p.publish_at DESC, p.id DESC`,
		[]any{among, id, ofStore, postMoreStore, ofWriter, postMoreWriter, ofWords, postMoreWords, postMoreWord, ofAlike}, func(rows pgx.Rows) error {
			var x int64
			var spent bool
			if err := rows.Scan(&x, &spent); err != nil {
				return err
			}
			if !spent {
				order = append(order, x)
			}
			return nil
		}); err != nil {
		return nil, err
	}
	if len(shown) > 0 {
		order = slices.DeleteFunc(order, func(x int64) bool { return slices.Contains(shown, x) })
	} else {
		order = order[min(offset, len(order)):]
	}
	if len(order) > postMorePage {
		order = order[:postMorePage]
		switch {
		case v.CustomerID == 0 && !v.Platform:
			out.SignIn = true
		case offset+postMorePage < postMoreMax:
			out.More = true
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.id = ANY($1::bigint[]) ORDER BY array_position($1::bigint[], p.id)`, order)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, scanPost)
	if err != nil {
		return nil, err
	}
	apart(ps)
	if err := a.dressPosts(ctx, v, ps, false); err != nil {
		return nil, err
	}
	// where the reader is, as the plaza's lists have it: there, or, of one
	// who reads another city, in its middle
	var reader *LatLng
	switch {
	case at != nil && validLatLng(*at):
		g := plazaGrid(*at)
		reader = &g
	case from != 0 && from != p.ID:
		z, err := loadPlaza(ctx, a.DB, from)
		if err != nil && err != errPlazaNotFound {
			return nil, err
		}
		if err == nil {
			reader = z.Center
		}
	}
	for _, r := range ps {
		// more than 100 km from the reader, a post does not say where it is (postPlaceKm)
		r.Via = "more"
		if r.Area = r.area; reader != nil && r.lat != nil && r.lng != nil && plazaKm(*reader, LatLng{*r.lat, *r.lng}) > postPlaceKm {
			r.Area, r.City = "", ""
		}
	}
	out.Posts = postsOf(ps)
	return out, nil
}

// apart moves a post that follows another of the same writer (or the same
// store) behind the next that is of someone else, where there is one: two
// of one writer are not side by side (RC56). The order is kept otherwise.
func apart(ps []*postRow) {
	by := func(r *postRow) [2]int64 { return [2]int64{r.customerID, r.brandID} }
	for i := 1; i < len(ps); i++ {
		if by(ps[i]) != by(ps[i-1]) {
			continue
		}
		for j := i + 1; j < len(ps); j++ {
			if by(ps[j]) != by(ps[i-1]) {
				r := ps[j]
				copy(ps[i+1:j+1], ps[i:j])
				ps[i] = r
				break
			}
		}
	}
}
