package app

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The page "关注" (docs/FOLLOW_DESIGN.md §7, §17.2): the posts of the people
// and the stores a customer follows, the newest first and nothing else
// (GS25), wherever they are (GS31). It is read when the page is opened:
// nothing is copied to each follower when a post is written (§3.7).

const (
	followPageSize = 20
	// followRun: posts of one account in a row before the rest folds (GS28)
	followRun = 3
	// followStripMax: the faces in the row over the page (GS23)
	followStripMax = 30

	// what of a followed person's, and of a followed store's, the page reads
	// (GS26): a person's as their own page shows them, a store's as its own
	// feed does, whether or not they went to a city's plaza. A group's own
	// posts are in neither (postPublicSQL).
	followPersonPostSQL = `p.author = 'customer' AND p.status = 'published' AND ` + postPublicSQL + ` AND ` + meetupOutSQL
	followBrandPostSQL  = `p.author = 'brand' AND p.status = 'published' AND ` + brandPublicSQL
)

// followedAccount is one account a customer follows whose posts they may
// read now: a person, or a store by the brand it was followed at.
type followedAccount struct {
	person, brand int64
	// outlets: the brands whose posts are the store's: itself, and with a
	// head office brand every outlet of it (CHAIN_DESIGN §8.3)
	outlets []int64
	// month: their page shows its last 30 days only
	month   bool
	starred bool
	// tells: a person who lets followers know of the jobs, homes and
	// yellow pages they put up (follow_notes.go)
	tells bool
	at    time.Time
	// last: their newest post in the days the page reads (the row of faces)
	last *time.Time
}

// followedOf reads whose posts a customer's page "关注" has: the people they
// follow whose page others may see, not blocked either way (GS31); the
// stores they follow that are open to the public, not those they chose not
// to see, nor one the platform keeps out of the plaza for now.
func (a *App) followedOf(ctx context.Context, customerID int64) ([]*followedAccount, error) {
	var out []*followedAccount
	b := &pgx.Batch{}
	askFollowed(b, customerID, &out)
	return out, a.DB.SendBatch(ctx, b).Close()
}

// askFollowed asks for them with whatever else is in b, all at once.
func askFollowed(b *pgx.Batch, customerID int64, out *[]*followedAccount) {
	b.Queue(`SELECT f.target_id, tp.visibility = 'month', f.starred, f.created_at, tp.tell_posted FROM customer_follows f
			JOIN community_profiles tp ON tp.customer_id = f.target_id JOIN customers c ON c.id = f.target_id
		WHERE f.follower_id = $1 AND c.closed_at IS NULL AND tp.off_at IS NULL AND tp.visibility <> 'self'
			AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = $1 AND k.blocked_id = f.target_id)
				OR (k.customer_id = f.target_id AND k.blocked_id = $1))`, customerID).Query(func(rows pgx.Rows) error {
		for rows.Next() {
			f := &followedAccount{}
			if err := rows.Scan(&f.person, &f.month, &f.starred, &f.at, &f.tells); err != nil {
				return err
			}
			*out = append(*out, f)
		}
		return rows.Err()
	})
	b.Queue(`SELECT f.brand_id, f.starred, f.created_at, array_agg(ob.id) FROM customer_favorites f
			JOIN brands fb ON fb.id = f.brand_id
			JOIN brands ob ON ob.id = fb.id OR (fb.chain_brand_id IS NOT NULL AND ob.chain_brand_id = fb.chain_brand_id)
			JOIN branches b ON b.id = ob.branch_id
		WHERE f.customer_id = $1 AND ob.status = 'active' AND b.deleted_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM customer_hidden_brands h WHERE h.customer_id = $1 AND h.brand_id = ob.id)
			AND NOT EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.kind = 'plaza_pause' AND ma.branch_id = ob.branch_id
				AND ma.until > now() AND ma.lifted_at IS NULL AND ma.appeal <> 'overturned')
		GROUP BY f.brand_id, f.starred, f.created_at`, customerID).Query(func(rows pgx.Rows) error {
		for rows.Next() {
			f := &followedAccount{}
			if err := rows.Scan(&f.brand, &f.starred, &f.at, &f.outlets); err != nil {
				return err
			}
			*out = append(*out, f)
		}
		return rows.Err()
	})
}

// followedIDs are the people, those of them read 30 days back only, and the
// brands of some accounts.
func followedIDs(fs []*followedAccount) (people, month, brands []int64) {
	people, month, brands = []int64{}, []int64{}, []int64{}
	for _, f := range fs {
		if f.person != 0 {
			people = append(people, f.person)
			if f.month {
				month = append(month, f.person)
			}
		}
		brands = append(brands, f.outlets...)
	}
	return people, month, brands
}

// FollowingQuery is what of the page "关注" is asked for.
type FollowingQuery struct {
	// Filter: "" all, people, stores, starred (GS24)
	Filter string
	// Who: one account's posts alone (GS23): "u:" and a person's page
	// number, or "s:" and a store's brand
	Who string
	// After: the cursor the page before ended with
	After string
	// At: where the reader is, if known: a store that does not bring orders
	// there says so on its posts (GS31)
	At *LatLng
	// NoNotes: without the lines "发布了…" (GS32): the reader turned them off
	NoNotes bool
}

// FollowingPage is a page of "关注".
type FollowingPage struct {
	Posts []FeedPost `json:"posts"`
	// Next is the cursor of the next page; none when the days the page
	// reads are read to their end ("都看完了", GS29)
	Next string `json:"next,omitempty"`
	// SeenAt: when the reader opened the page the last time. What is newer
	// is new to them: the line "上次看到这里" is drawn under it (GS29).
	SeenAt *time.Time `json:"seen_at,omitempty"`
	// NeedLogin: the page is for those signed in (GS30)
	NeedLogin bool `json:"need_login,omitempty"`
	// Following: how many accounts the reader follows; with none the page
	// says how to (GS30)
	Following int `json:"following"`
	// Days the page reads back (GS26)
	Days int `json:"days"`
	// Notes: what the followed put up in the plaza's other channels in the
	// time this page's posts span, the newest first (GS32); the page puts
	// each among the posts by its time
	Notes []FollowNote `json:"notes"`
}

// followCursor is where a page ended: its last post, and how many of that
// post's account were in a row there (GS28).
type followCursor struct {
	at  time.Time
	id  int64
	run int
}

func (c followCursor) String() string {
	return fmt.Sprintf("%d.%d.%d", c.at.UnixMicro(), c.id, c.run)
}

func followCursorOf(s string) (*followCursor, error) {
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return nil, ErrValidation("unknown cursor")
	}
	var n [3]int64
	for i, p := range parts {
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil || v < 0 {
			return nil, ErrValidation("unknown cursor")
		}
		n[i] = v
	}
	return &followCursor{at: time.UnixMicro(n[0]), id: n[1], run: int(min(n[2], 1000))}, nil
}

// followedPosts reads the newest posts of some accounts, back to a moment
// and from a cursor on. The people's and the stores' are read apart, each by
// its own index, and put together.
func (a *App) followedPosts(ctx context.Context, fs []*followedAccount, since time.Time, after *followCursor, limit int) ([]*postRow, error) {
	people, month, brands := followedIDs(fs)
	if len(people)+len(brands) == 0 {
		return nil, nil
	}
	var at *time.Time
	var id int64
	if after != nil {
		at, id = &after.at, after.id
	}
	const page = ` AND p.publish_at > $4 AND ($5::timestamptz IS NULL OR (p.publish_at, p.id) < ($5::timestamptz, $6::bigint))
		ORDER BY p.publish_at DESC, p.id DESC LIMIT $7`
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM (
			(SELECT p.* FROM posts p WHERE p.customer_id = ANY($1) AND `+followPersonPostSQL+`
				AND (NOT p.customer_id = ANY($2) OR p.publish_at > now() - interval '30 days')`+page+`)
			UNION ALL
			(SELECT p.* FROM posts p WHERE p.brand_id = ANY($3) AND `+followBrandPostSQL+page+`)
		) p ORDER BY p.publish_at DESC, p.id DESC LIMIT $7`, people, month, brands, since, at, id, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanPost)
}

// followMixMax: the followed's posts a customer's "推荐" may have at most
// (docs/FOLLOW_DESIGN.md §17.3)
const followMixMax = 20

// followMix reads what "推荐" of a city mixes in for a customer (GS39,
// GS40): the newest posts of the accounts they follow, of the hours the
// rules say, wherever they were written, and how many of any six may be
// theirs. The newest first, so what is new since the customer opened "关注"
// the last time comes before what they have seen there. Each says whether
// it is from past the city (far): one in the city's circle, or of the city
// itself where it has no middle, is not.
func (a *App) followMix(ctx context.Context, customerID int64, p *plazaInfo, stores []int64) ([]*postRow, int, error) {
	rules, err := a.followRules(ctx)
	if err != nil || rules.Mix <= 0 || rules.MixHours <= 0 {
		return nil, 0, err
	}
	fs, err := a.followedOf(ctx, customerID)
	if err != nil || len(fs) == 0 {
		return nil, 0, err
	}
	ps, err := a.followedPosts(ctx, fs, time.Now().Add(-time.Duration(rules.MixHours)*time.Hour), nil, followMixMax)
	if err != nil || len(ps) == 0 {
		return nil, 0, err
	}
	for _, r := range ps {
		r.mix = true
		switch {
		case p.Center != nil && r.lat != nil && r.lng != nil:
			r.far = circleKm(*p.Center, LatLng{*r.lat, *r.lng}) > float64(p.RadiusKm)
		case r.brandID != 0:
			r.far = !slices.Contains(stores, r.branchID)
		default:
			r.far = r.PlazaID != p.ID
		}
	}
	return ps, rules.Mix, nil
}

// markMixPost says on a post opened from a city's plaza that the reader sees
// it there because they follow who wrote it (GS45): one from past that city,
// not there for its heat. A page opened from elsewhere says nothing.
func (a *App) markMixPost(ctx context.Context, r *postRow, plazaID int64, at *LatLng) error {
	if !r.Followed || r.far || r.Status != "published" {
		return nil
	}
	z, err := loadPlaza(ctx, a.DB, plazaID)
	if err == errPlazaNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case z.Center != nil && r.lat != nil && r.lng != nil:
		here := LatLng{*r.lat, *r.lng}
		if circleKm(*z.Center, here) <= float64(z.RadiusKm) {
			return nil
		}
		from := z.Center
		if at != nil && validLatLng(*at) {
			g := plazaGrid(*at)
			from = &g
		}
		km := plazaKm(*from, here)
		r.Km = &km
	case r.brandID != 0:
		stores, _, err := plazaStores(ctx, a.DB, plazaID)
		if err != nil || slices.Contains(stores, r.branchID) {
			return err
		}
	case r.PlazaID == plazaID:
		return nil
	}
	r.far, r.mix, r.Area = true, true, r.area
	r.Far, r.Mix = true, true
	r.placeOff(true)
	return nil
}

// postOthersMax: "TA 的其他动态" under a post (GS45)
const postOthersMax = 3

// PostOthers are a few more posts of who wrote a post, the newest first
// ("TA 的其他动态", GS45): a person's as their page shows them to the reader
// (none of one whose page is not public to them), a store's as its feed does.
func (a *App) PostOthers(ctx context.Context, v PostViewer, id int64) ([]FeedPost, error) {
	p, err := a.visiblePost(ctx, v, id)
	if err != nil {
		return nil, err
	}
	var ps []*postRow
	if p.customerID != 0 {
		var handle string
		if err := a.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, p.customerID).Scan(&handle); err != nil && !isNoRows(err) {
			return nil, err
		}
		s, err := a.seePerson(ctx, v, handle)
		if err == errPersonNotFound || err == nil && s.hidden {
			return []FeedPost{}, nil
		}
		if err != nil {
			return nil, err
		}
		if ps, err = a.personPosts(ctx, s, postOthersMax+1, 0); err != nil {
			return nil, err
		}
	} else {
		rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.brand_id=$1 AND `+followBrandPostSQL+`
			ORDER BY p.publish_at DESC, p.id DESC LIMIT $2`, p.brandID, postOthersMax+1)
		if err != nil {
			return nil, err
		}
		if ps, err = pgx.CollectRows(rows, scanPost); err != nil {
			return nil, err
		}
	}
	ps = slices.DeleteFunc(ps, func(r *postRow) bool { return r.ID == id })
	if len(ps) > postOthersMax {
		ps = ps[:postOthersMax]
	}
	if err := a.dressPosts(ctx, v, ps, false); err != nil {
		return nil, err
	}
	return postsOf(ps), nil
}

const followStateSQL = `SELECT follow_seen_at, following, followers FROM community_profiles WHERE customer_id=$1`

// followState reads when the customer opened "关注" the last time and how
// many accounts they follow.
func (a *App) followState(ctx context.Context, customerID int64) (seen *time.Time, following, fans int, err error) {
	err = a.DB.QueryRow(ctx, followStateSQL, customerID).Scan(&seen, &following, &fans)
	if isNoRows(err) {
		return nil, 0, 0, nil
	}
	return seen, following, fans, err
}

// Following is a page of "关注" (GS21–GS31): the newest first, the days the
// rules say and no further. More than three in a row of one account are
// marked tucked away; the page shows "还有 N 条" in their place (GS28).
func (a *App) Following(ctx context.Context, v PostViewer, q FollowingQuery) (*FollowingPage, error) {
	rules, err := a.followRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &FollowingPage{Posts: []FeedPost{}, Notes: []FollowNote{}, Days: rules.FeedDays}
	if v.CustomerID == 0 {
		out.NeedLogin = true
		return out, nil
	}
	if !slices.Contains([]string{"", "people", "stores", "starred"}, q.Filter) {
		return nil, ErrValidation("unknown filter")
	}
	after, err := followCursorOf(q.After)
	if err != nil {
		return nil, err
	}
	if out.SeenAt, out.Following, _, err = a.followState(ctx, v.CustomerID); err != nil {
		return nil, err
	}
	// the page opened: once a person a day, for the platform's numbers (GS84)
	if q.After == "" {
		if err := followVisit(ctx, a.DB, v.CustomerID); err != nil {
			return nil, err
		}
	}
	fs, err := a.followedOf(ctx, v.CustomerID)
	if err != nil {
		return nil, err
	}
	one := q.Who != ""
	if one {
		var person, brand int64
		kind, name, _ := strings.Cut(q.Who, ":")
		switch kind {
		case "u":
			if err := a.DB.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, name).Scan(&person); err != nil && !isNoRows(err) {
				return nil, err
			}
		case "s":
			brand, _ = strconv.ParseInt(name, 10, 64)
		default:
			return nil, ErrValidation("unknown account")
		}
		fs = slices.DeleteFunc(fs, func(f *followedAccount) bool {
			return person == 0 && brand == 0 || f.person != person || f.brand != brand
		})
	}
	fs = slices.DeleteFunc(fs, func(f *followedAccount) bool {
		return q.Filter == "people" && f.person == 0 || q.Filter == "stores" && f.brand == 0 || q.Filter == "starred" && !f.starred
	})
	since := time.Now().AddDate(0, 0, -rules.FeedDays)
	ps, err := a.followedPosts(ctx, fs, since, after, followPageSize+1)
	if err != nil {
		return nil, err
	}
	more := len(ps) > followPageSize
	if more {
		ps = ps[:followPageSize]
	}
	if !q.NoNotes {
		// the time this page spans: from where the page before ended (now,
		// for the first) back to its last post, or to the end of the days
		from, to := since, time.Now().Add(time.Minute)
		if after != nil {
			to = after.at
		}
		if more {
			from = ps[len(ps)-1].At
		}
		if out.Notes, err = a.followNotes(ctx, fs, from, to); err != nil {
			return nil, err
		}
	}
	if len(ps) == 0 {
		return out, nil
	}
	// the run the page before ended in goes on in this one
	var who [2]int64
	run := 0
	if after != nil && !one {
		run = after.run
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(customer_id, 0), coalesce(brand_id, 0) FROM posts WHERE id=$1`, after.id).
			Scan(&who[0], &who[1]); err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	if err := a.dressPosts(ctx, v, ps, false); err != nil {
		return nil, err
	}
	for _, r := range ps {
		r.Area = r.area
		if k := [2]int64{r.customerID, r.brandID}; k == who {
			run++
		} else {
			who, run = k, 1
		}
		r.Tucked = !one && run > followRun
	}
	if more {
		last := ps[len(ps)-1]
		out.Next = followCursor{at: last.At, id: last.ID, run: run}.String()
	}
	if q.At != nil && validLatLng(*q.At) {
		if err := a.followReach(ctx, *q.At, ps); err != nil {
			return nil, err
		}
	}
	// a post far from the reader does not say where it is (postPlaceKm):
	// from where they are, else from the middle of the city they read
	var from *LatLng
	if q.At != nil && validLatLng(*q.At) {
		g := plazaGrid(*q.At)
		from = &g
	} else {
		var city int64
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(plaza_id, 0) FROM community_profiles WHERE customer_id=$1`, v.CustomerID).Scan(&city); err != nil && !isNoRows(err) {
			return nil, err
		}
		if city != 0 {
			z, err := loadPlaza(ctx, a.DB, city)
			if err != nil && err != errPlazaNotFound {
				return nil, err
			}
			if err == nil {
				from = z.Center
			}
		}
	}
	if from != nil {
		for _, r := range ps {
			if r.lat != nil && r.lng != nil && plazaKm(*from, LatLng{*r.lat, *r.lng}) > postPlaceKm {
				r.Area, r.City = "", ""
			}
		}
	}
	out.Posts = postsOf(ps)
	return out, nil
}

// followReach marks the posts of stores that bring orders, but not to where
// the reader is (GS31): following does not look at places, so a store far
// away shows, and says so before the reader walks in. A store that brings
// nothing anywhere (a salon, one that only hires) says nothing.
func (a *App) followReach(ctx context.Context, at LatLng, ps []*postRow) error {
	ids := []int64{}
	for _, r := range ps {
		if r.brandID != 0 && r.branchID != 0 && !slices.Contains(ids, r.branchID) {
			ids = append(ids, r.branchID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	type store struct {
		at  LatLng
		tol int
	}
	stores := map[int64]store{}
	if err := rowsEach(ctx, a.DB, `SELECT id, lat, lng, zone_tolerance_m FROM branches
		WHERE id = ANY($1) AND delivery_enabled AND lat IS NOT NULL AND lng IS NOT NULL`, []any{ids}, func(row pgx.Rows) error {
		var id int64
		var s store
		if err := row.Scan(&id, &s.at[0], &s.at[1], &s.tol); err != nil {
			return err
		}
		stores[id] = s
		return nil
	}); err != nil {
		return err
	}
	zones, err := a.mallZones(ctx, ids)
	if err != nil {
		return err
	}
	for _, r := range ps {
		s, ok := stores[r.branchID]
		if !ok || r.brandID == 0 {
			continue
		}
		hit, _ := matchZone(zones[r.branchID], at, s.tol)
		r.NoDelivery = hit == nil
	}
	return nil
}

// FollowingSeen notes that the customer has the page "关注" open: what is
// written after it is new to them (GS22, GS29).
func (a *App) FollowingSeen(ctx context.Context, customerID int64) error {
	if _, err := communityProfile(ctx, a.DB, customerID); err != nil {
		return err
	}
	_, err := a.DB.Exec(ctx, `UPDATE community_profiles SET follow_seen_at = now() WHERE customer_id=$1`, customerID)
	return err
}

// FollowStripEntry is one face of the row over "关注" (GS23).
type FollowStripEntry struct {
	Face PostFace `json:"face"`
	// Who is what the page asks this account's posts alone with
	Who string `json:"who"`
	// Fresh: they wrote since the reader last opened the page
	Fresh   bool `json:"fresh,omitempty"`
	Starred bool `json:"starred,omitempty"`
}

// FollowStrip is the row of faces, and whether "关注" has a dot (GS22).
type FollowStrip struct {
	Accounts []FollowStripEntry `json:"accounts"`
	Dot      bool               `json:"dot"`
	// Following: how many accounts the reader follows; Fans: how many
	// follow them (the card "我的关注" beside the page on a computer)
	Following int `json:"following"`
	Fans      int `json:"fans"`
}

// FollowingStrip lists the accounts a customer follows for the row of
// faces: those who wrote since the page was last opened first, the newest
// first; then "特别关注"; then by their last post. The first thirty.
func (a *App) FollowingStrip(ctx context.Context, customerID int64) (*FollowStrip, error) {
	out := &FollowStrip{Accounts: []FollowStripEntry{}}
	if customerID == 0 {
		return out, nil
	}
	rules, err := a.followRules(ctx)
	if err != nil {
		return nil, err
	}
	var seen *time.Time
	var fs []*followedAccount
	b := &pgx.Batch{}
	b.Queue(followStateSQL, customerID).QueryRow(func(r pgx.Row) error {
		err := r.Scan(&seen, &out.Following, &out.Fans)
		if isNoRows(err) {
			return nil
		}
		return err
	})
	askFollowed(b, customerID, &fs)
	if err := a.DB.SendBatch(ctx, b).Close(); err != nil {
		return nil, err
	}
	if len(fs) == 0 {
		return out, nil
	}
	people, month, brands := followedIDs(fs)
	since := time.Now().AddDate(0, 0, -rules.FeedDays)
	lastPerson, lastBrand := map[int64]time.Time{}, map[int64]time.Time{}
	err = rowsEach(ctx, a.DB, `SELECT false, p.customer_id, max(p.publish_at) FROM posts p WHERE p.customer_id = ANY($1) AND `+followPersonPostSQL+`
			AND p.publish_at > $4 AND (NOT p.customer_id = ANY($2) OR p.publish_at > now() - interval '30 days') GROUP BY p.customer_id
		UNION ALL SELECT true, p.brand_id, max(p.publish_at) FROM posts p WHERE p.brand_id = ANY($3) AND `+followBrandPostSQL+`
			AND p.publish_at > $4 GROUP BY p.brand_id`, []any{people, month, brands, since}, func(r pgx.Rows) error {
		var brand bool
		var id int64
		var at time.Time
		if err := r.Scan(&brand, &id, &at); err != nil {
			return err
		}
		if brand {
			lastBrand[id] = at
		} else {
			lastPerson[id] = at
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	fresh := func(f *followedAccount) bool { return f.last != nil && (seen == nil || f.last.After(*seen)) }
	for _, f := range fs {
		if at, ok := lastPerson[f.person]; ok && f.person != 0 {
			f.last = &at
		}
		for _, id := range f.outlets {
			if at, ok := lastBrand[id]; ok && (f.last == nil || at.After(*f.last)) {
				f.last = &at
			}
		}
		out.Dot = out.Dot || fresh(f)
	}
	sort.SliceStable(fs, func(i, j int) bool {
		x, y := fs[i], fs[j]
		if fx, fy := fresh(x), fresh(y); fx != fy {
			return fx
		} else if !fx && x.starred != y.starred {
			return x.starred
		}
		switch {
		case x.last != nil && y.last != nil && !x.last.Equal(*y.last):
			return x.last.After(*y.last)
		case (x.last == nil) != (y.last == nil):
			return x.last != nil
		}
		return x.at.After(y.at)
	})
	if len(fs) > followStripMax {
		fs = fs[:followStripMax]
	}
	people, _, _ = followedIDs(fs)
	brands = brands[:0]
	for _, f := range fs {
		if f.brand != 0 {
			brands = append(brands, f.brand)
		}
	}
	cf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		e := FollowStripEntry{Fresh: fresh(f), Starred: f.starred}
		if f.person != 0 {
			e.Face = cf[f.person]
			e.Who = "u:" + e.Face.Handle
		} else {
			e.Face = bf[f.brand]
			e.Who = "s:" + strconv.FormatInt(f.brand, 10)
		}
		out.Accounts = append(out.Accounts, e)
	}
	return out, nil
}
