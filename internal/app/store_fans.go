package app

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// 粉丝 in the store's back office (docs/FOLLOW_DESIGN.md §14): how many
// follow the brand, how many came and went each of the last 30 days and from
// where, how often its posts were seen on the page "关注", and the list of
// who follows it. A store sees a follower's community name, picture and
// level, when they followed and where the button was; never a phone number,
// never what else they follow (GS70, GS74), and nothing to download.
//
// The store's brands are its own rows: a head office brand is followed once,
// at one outlet, so "here" is who followed at this store and the brand's
// number adds every outlet's up (GS78).

const (
	storeFansDays     = 30
	storeFansPage     = 30
	storeFansMax      = 5000
	storeFansFreshDay = 7 // a list never opened: the last week's are new
)

// StoreFan is one line of the store's list of followers.
type StoreFan struct {
	CustomerID int64     `json:"customer_id"`
	Face       PostFace  `json:"face"`
	At         time.Time `json:"at"`
	// Source: where the button was, as the store reads it (fanSource)
	Source string `json:"source"`
	// New: came since the list was last opened (GS63)
	New bool `json:"new,omitempty"`
	// an account of the platform is in the list with its mark (Face.Ops),
	// whatever its label shows, and in none of the page's numbers
	// (docs/OPS_API_DESIGN.md YY12a, YY17)
}

// FanDay is a day of the trend: who followed and who let go.
type FanDay struct {
	Day  string `json:"day"`
	New  int    `json:"new"`
	Gone int    `json:"gone"`
}

// FanSource is how many of the days' new followers came from one place.
type FanSource struct {
	K string `json:"k"`
	N int    `json:"n"`
}

// StoreFans is the page.
type StoreFans struct {
	// Followers of the brand, every outlet's together; Here of them followed
	// at this store
	Followers int  `json:"followers"`
	Here      int  `json:"here"`
	Chain     bool `json:"chain,omitempty"`
	// the last 30 days at this store
	New         int         `json:"new"`
	Gone        int         `json:"gone"`
	FollowViews int         `json:"follow_views"`
	Days        []FanDay    `json:"days"`
	Sources     []FanSource `json:"sources"`
	Rows        []StoreFan  `json:"rows"`
	More        bool        `json:"more"`
	// NewFans since the list was last opened
	NewFans int `json:"new_fans"`
	// Fake: the platform found some followers made up and does not count
	// them (GS82): said on the page, where the store may appeal
	Fake *StoreFansFake `json:"fake,omitempty"`
}

// StoreFansFake is the platform's decision not to count some of a store's
// followers, as the store reads it.
type StoreFansFake struct {
	ActionID int64     `json:"action_id"`
	At       time.Time `json:"at"`
	N        int       `json:"n"`
	Days     int       `json:"days"`
	// Why: surge (Fresh new followers in a day, Hollow of whom never ordered
	// and never wrote) or mutual (followed each other with Fresh accounts
	// within a day): the page says it in the reader's language
	Why    string `json:"why"`
	Fresh  int    `json:"fresh"`
	Hollow int    `json:"hollow"`
	// Appeal: "", open, upheld; AppealUntil: until when one can be made
	Appeal      string     `json:"appeal"`
	AppealUntil *time.Time `json:"appeal_until,omitempty"`
}

// StoreFansNote is what the page of the store's posts says of its
// followers: the number a post is written for (GS75) and the dot on the tab.
type StoreFansNote struct {
	Followers int `json:"followers"`
	New       int `json:"new"`
}

// fanSources are the places a store reads a follow from, in the page's order.
var fanSources = []string{"store", "post", "card", "suggest", "link", "other"}

// fanSourceSQL folds where a follow button was (followSources) into them:
// the store's own pages; a post of its; a card; "推荐关注"; a link passed on.
func fanSourceSQL(col string) string {
	return `CASE WHEN ` + col + ` IN ('store', 'brand', 'mall', 'page') THEN 'store' WHEN ` + col + ` = 'post' THEN 'post'
		WHEN ` + col + ` = 'card' THEN 'card' WHEN ` + col + ` = 'suggest' THEN 'suggest' WHEN ` + col + ` = 'link' THEN 'link' ELSE 'other' END`
}

// fanBrands are the brands of the store the page is about: all of the
// person's, or the one picked.
func (a *App) fanBrands(ctx context.Context, branchID, brandID int64, mine []int64) ([]int64, error) {
	brands, err := shopBrands(ctx, a.DB, branchID, mine)
	if err != nil {
		return nil, err
	}
	if brandID != 0 {
		if !slices.Contains(brands, brandID) {
			return nil, ErrNotFound
		}
		brands = []int64{brandID}
	}
	return brands, nil
}

// fanNumbers counts the followers of some brands of a store: the brands'
// whole (their head office brands' outlets together), who followed here,
// and who came since seen. The platform's accounts are in the list, marked,
// and in none of the numbers (docs/OPS_API_DESIGN.md YY16, YY17).
func fanNumbers(ctx context.Context, q Querier, branchID int64, brands []int64) (whole, here, fresh int, chain bool, err error) {
	err = q.QueryRow(ctx, `SELECT
		(SELECT coalesce(sum(ob.followers), 0)::int FROM brands ob WHERE ob.id = ANY($2)
			OR ob.chain_brand_id IN (SELECT chain_brand_id FROM brands WHERE id = ANY($2) AND chain_brand_id IS NOT NULL)),
		(SELECT coalesce(sum(ob.followers), 0)::int FROM brands ob WHERE ob.id = ANY($2)),
		(SELECT count(*)::int FROM customer_favorites f JOIN brands fb ON fb.id = f.brand_id WHERE f.brand_id = ANY($2) AND NOT f.by_ops AND `+notFakeBrandSQL+`
			AND `+fansNewSQL("$3")+`),
		EXISTS (SELECT 1 FROM brands WHERE id = ANY($2) AND chain_brand_id IS NOT NULL)
		FROM branches b WHERE b.id = $1`, branchID, brands, storeFansFreshDay).Scan(&whole, &here, &fresh, &chain)
	return
}

// storeFansNote is the line of the posts' page, of the brands the person
// works on, as the page of followers that the line leads to and as what it
// marks seen: of the whole store, its dot for a brand that is not theirs
// never went (review 1184f67 B55b-3). None for a brand that is not theirs.
func (a *App) storeFansNote(ctx context.Context, branchID, brandID int64, mine []int64) (*StoreFansNote, error) {
	brands, err := a.fanBrands(ctx, branchID, brandID, mine)
	if err == ErrNotFound {
		return &StoreFansNote{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := &StoreFansNote{}
	out.Followers, _, out.New, _, err = fanNumbers(ctx, a.DB, branchID, brands)
	return out, err
}

// StoreFans reads the page: brandID 0 is every brand of the store the person
// works with (mine: nil for all of them); q looks for a name.
func (a *App) StoreFans(ctx context.Context, branchID, brandID int64, mine []int64, q string, offset int) (*StoreFans, error) {
	if offset < 0 || offset > storeFansMax {
		return nil, ErrValidation("offset out of range")
	}
	if len([]rune(q)) > 40 {
		return nil, ErrValidation("the name looked for is too long")
	}
	brands, err := a.fanBrands(ctx, branchID, brandID, mine)
	if err != nil {
		return nil, err
	}
	out := &StoreFans{Days: []FanDay{}, Sources: []FanSource{}, Rows: []StoreFan{}}
	if out.Followers, out.Here, out.NewFans, out.Chain, err = fanNumbers(ctx, a.DB, branchID, brands); err != nil {
		return nil, err
	}
	type line struct {
		id  int64
		row StoreFan
	}
	var lines []line
	var ids []int64
	if err := rowsEach(ctx, a.DB, `SELECT f.customer_id, f.created_at, `+fanSourceSQL("f.source")+`, `+fansNewSQL("$5")+`
		FROM customer_favorites f JOIN customers c ON c.id = f.customer_id JOIN brands fb ON fb.id = f.brand_id
		WHERE f.brand_id = ANY($1) AND c.closed_at IS NULL AND `+notFakeBrandSQL+`
			AND ($2 = '' OR strpos(lower(coalesce(nullif(c.nickname, ''), '食客')), lower($2)) > 0)
		ORDER BY f.created_at DESC, f.customer_id DESC LIMIT $3 OFFSET $4`, []any{brands, q, storeFansPage + 1, offset, storeFansFreshDay}, func(r pgx.Rows) error {
		var l line
		if err := r.Scan(&l.id, &l.row.At, &l.row.Source, &l.row.New); err != nil {
			return err
		}
		l.row.CustomerID = l.id
		lines = append(lines, l)
		ids = append(ids, l.id)
		return nil
	}); err != nil {
		return nil, err
	}
	if len(lines) > storeFansPage {
		lines, out.More = lines[:storeFansPage], true
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for _, l := range lines {
		// a name, a picture and a level, as on anything they wrote (GS70)
		l.row.Face = faces[l.id]
		out.Rows = append(out.Rows, l.row)
	}
	// only the first page carries the numbers of the days
	if offset > 0 {
		return out, nil
	}
	// each day of the last 30 by the store's own clock; a customer who came
	// and went the same day twice counts once each way
	days := map[string]*FanDay{}
	if err := rowsEach(ctx, a.DB, `SELECT to_char(d.day, 'YYYY-MM-DD'), coalesce(n.new, 0), coalesce(n.gone, 0)
		FROM branches b
		CROSS JOIN LATERAL generate_series((now() AT TIME ZONE b.timezone)::date - ($3::int - 1), (now() AT TIME ZONE b.timezone)::date, interval '1 day') AS d(day)
		LEFT JOIN LATERAL (SELECT count(DISTINCT l.customer_id) FILTER (WHERE l.followed)::int AS new,
				count(DISTINCT l.customer_id) FILTER (WHERE NOT l.followed)::int AS gone
			FROM follow_log l WHERE l.target_brand = ANY($2) AND (l.at AT TIME ZONE b.timezone)::date = d.day::date
				AND `+opsOut("l.customer_id")+`) n ON true
		WHERE b.id = $1 ORDER BY d.day`, []any{branchID, brands, storeFansDays}, func(r pgx.Rows) error {
		var d FanDay
		if err := r.Scan(&d.Day, &d.New, &d.Gone); err != nil {
			return err
		}
		out.Days = append(out.Days, d)
		days[d.Day] = &out.Days[len(out.Days)-1]
		out.New, out.Gone = out.New+d.New, out.Gone+d.Gone
		return nil
	}); err != nil {
		return nil, err
	}
	got := map[string]int{}
	if err := rowsEach(ctx, a.DB, `SELECT s.k, count(*)::int FROM (SELECT DISTINCT l.customer_id, (l.at AT TIME ZONE b.timezone)::date, `+fanSourceSQL("l.source")+` AS k
			FROM follow_log l JOIN branches b ON b.id = $1
			WHERE l.target_brand = ANY($2) AND l.followed AND `+opsOut("l.customer_id")+`
				AND (l.at AT TIME ZONE b.timezone)::date > (now() AT TIME ZONE b.timezone)::date - $3::int) s GROUP BY s.k`,
		[]any{branchID, brands, storeFansDays}, func(r pgx.Rows) error {
			var k string
			var n int
			if err := r.Scan(&k, &n); err != nil {
				return err
			}
			got[k] = n
			return nil
		}); err != nil {
		return nil, err
	}
	for _, k := range fanSources {
		if got[k] > 0 {
			out.Sources = append(out.Sources, FanSource{K: k, N: got[k]})
		}
	}
	slices.SortStableFunc(out.Sources, func(x, y FanSource) int { return y.N - x.N })
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(s.fo_views), 0)::int FROM post_stats_daily s JOIN posts p ON p.id = s.post_id
		WHERE p.branch_id = $1 AND p.author = 'brand' AND p.brand_id = ANY($2) AND s.day > current_date - $3::int`,
		branchID, brands, storeFansDays).Scan(&out.FollowViews); err != nil {
		return nil, err
	}
	// followers the platform does not count, while that stands
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	f := &StoreFansFake{}
	err = a.DB.QueryRow(ctx, `SELECT m.id, m.created_at, m.removed, m.days, coalesce(s.why, 'surge'), coalesce(s.fresh, 0), coalesce(s.hollow, 0), m.appeal
		FROM moderation_actions m LEFT JOIN follow_suspects s ON s.action_id = m.id
		WHERE m.kind = 'fans_fake' AND m.branch_id = $1 AND m.brand_id = ANY($2) AND m.lifted_at IS NULL ORDER BY m.id DESC LIMIT 1`, branchID, brands).
		Scan(&f.ActionID, &f.At, &f.N, &f.Days, &f.Why, &f.Fresh, &f.Hollow, &f.Appeal)
	if isNoRows(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if u := f.At.Add(time.Duration(rules.AppealDays) * 24 * time.Hour); f.Appeal == "" && u.After(time.Now()) {
		f.AppealUntil = &u
	}
	out.Fake = f
	return out, nil
}

// StoreFansSeen notes that the store read its list, of the brands it
// showed: their dot goes, and another brand's new followers stay new
// (review bea0966 F30a-18).
func (a *App) StoreFansSeen(ctx context.Context, branchID, brandID int64, mine []int64) error {
	brands, err := a.fanBrands(ctx, branchID, brandID, mine)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `UPDATE brands SET fans_seen_at = now() WHERE id = ANY($1)`, brands)
	return err
}

// fansNewSQL says a follow (f) of a brand (fb) came since the store last
// read that brand's followers, or, never read, in the last days (days: an argument).
func fansNewSQL(days string) string {
	return `f.created_at > coalesce(fb.fans_seen_at, now() - make_interval(days => ` + days + `))`
}
