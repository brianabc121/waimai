package app

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Whom to follow (docs/FOLLOW_DESIGN.md §11): accounts suggested from what
// is public on the platform and from what the reader did here. Never from a
// phone's contacts or another network's friends, and nobody is followed for
// anyone (GS56). A person who wrote nothing public, or who chose not to be
// suggested, is suggested to nobody.

const (
	// followSuggestPage are shown at once, of followSuggestPool to go round
	// with "换一批" (GS57)
	followSuggestPage = 5
	followSuggestPool = 30
	// followSkipDays: "不感兴趣" holds this long (GS58)
	followSkipDays = 90
)

// FollowSuggestion is an account suggested, and why (GS58): fan (they follow
// the reader), ordered (the reader ordered there), group (the reader is in
// its group), liked (the reader liked or answered a post of theirs), new (a
// store open less than 30 days in the city), city (wrote in the city lately,
// with many likes and comments).
type FollowSuggestion struct {
	FollowRow
	Why string `json:"why"`
}

// FollowSuggestions are some accounts to follow. More: "换一批" has others.
type FollowSuggestions struct {
	Rows []FollowSuggestion `json:"rows"`
	More bool               `json:"more"`
}

// cityPostScore is what a post (p) counts for whoever wrote it in the city:
// its likes and its comments, but those an account of the platform's wrote
// (oc). Nothing such an account does makes a suggestion: not what it wrote,
// not whom it follows, not what it said under a post (docs/OPS_API_DESIGN.md
// YY16).
const (
	cityPostScore  = `1 + p.likes + 3 * greatest(p.comments - coalesce(oc.n, 0), 0)`
	opsCommentsSQL = `(SELECT oc.post_id, count(*) AS n FROM post_comments oc JOIN customers ox ON ox.id = oc.customer_id AND ox.ops_at IS NOT NULL
		WHERE oc.status = 'published' GROUP BY oc.post_id) oc ON oc.post_id = p.id`
)

// suggestSkipped: the reader ($1) said "不感兴趣" to the person x, or to the
// store br or one of its chain, in the days that holds.
const (
	personSkippedSQL = `EXISTS (SELECT 1 FROM follow_skips k WHERE k.customer_id = $1 AND k.kind = 'person' AND k.target_id = c.id
		AND k.created_at > now() - make_interval(days => $3))`
	brandSkippedSQL = `EXISTS (SELECT 1 FROM follow_skips k JOIN brands kb ON kb.id = k.target_id WHERE k.customer_id = $1 AND k.kind = 'brand'
		AND k.created_at > now() - make_interval(days => $3)
		AND (kb.id = br.id OR (br.chain_brand_id IS NOT NULL AND kb.chain_brand_id = br.chain_brand_id)))`
)

// cityVoices are who a city's readers alike may be shown, the best first
// (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP13): the people and the stores that
// wrote there lately, with many likes and comments, and its new stores.
// Counting a month of a big city's posts takes long: kept for ten minutes.
type cityVoices struct {
	people, brands           []int64
	peopleScore, brandsScore []float64
	// fresh are the new stores' brands
	fresh      []int64
	freshScore []float64
}

const (
	cityVoicesKeep = 10 * time.Minute
	// cityVoicesMost of each are kept: ten times the most a reader is shown,
	// for some are not for them (followed, blocked, "不感兴趣")
	cityVoicesMost = 10 * followSuggestPool
)

func (a *App) cityVoicesOf(ctx context.Context, plazaID int64) (*cityVoices, error) {
	v, _, err := a.channels.voices.Get(ctx, strconv.FormatInt(plazaID, 10), func(ctx context.Context) (*cityVoices, error) { return a.readCityVoices(ctx, plazaID) })
	return v, err
}

func (a *App) readCityVoices(ctx context.Context, plazaID int64) (*cityVoices, error) {
	stores, _, err := plazaStores(ctx, a.DB, plazaID)
	if err != nil {
		return nil, err
	}
	out := &cityVoices{people: []int64{}, brands: []int64{}, fresh: []int64{}, peopleScore: []float64{}, brandsScore: []float64{}, freshScore: []float64{}}
	read := func(ids *[]int64, scores *[]float64, sql string, args ...any) error {
		return rowsEach(ctx, a.DB, sql+` ORDER BY x.score DESC, x.id LIMIT `+strconv.Itoa(cityVoicesMost), args, func(r pgx.Rows) error {
			var id int64
			var score float64
			err := r.Scan(&id, &score)
			*ids, *scores = append(*ids, id), append(*scores, score)
			return err
		})
	}
	// only what is so for every reader is asked here, and asked again when
	// they are shown: who changed their mind since is not
	if err := read(&out.people, &out.peopleScore, `SELECT x.id, x.score FROM (SELECT p.customer_id AS id, sum(`+cityPostScore+`)::float8 AS score
			FROM posts p LEFT JOIN `+opsCommentsSQL+` WHERE p.plaza_id = $1 AND p.plaza = 'in' AND p.publish_at > now() - interval '30 days' AND `+followPersonPostSQL+`
			GROUP BY p.customer_id) x
		JOIN community_profiles tp ON tp.customer_id = x.id JOIN customers cu ON cu.id = x.id
		WHERE `+suggestedToAnySQL, plazaID); err != nil {
		return nil, err
	}
	if err := read(&out.fresh, &out.freshScore, `SELECT x.id, x.score FROM (SELECT nb.id, extract(epoch FROM b.opened_at)::float8 AS score
			FROM brands nb JOIN branches b ON b.id = nb.branch_id
			WHERE b.id = ANY($1) AND nb.is_main AND nb.status = 'active' AND b.opened_at > now() - interval '30 days') x`, stores); err != nil {
		return nil, err
	}
	return out, read(&out.brands, &out.brandsScore, `SELECT x.id, x.score FROM (SELECT p.brand_id AS id, sum(`+cityPostScore+`)::float8 AS score
			FROM posts p LEFT JOIN `+opsCommentsSQL+` WHERE p.branch_id = ANY($1) AND p.plaza = 'in' AND p.publish_at > now() - interval '30 days' AND `+followBrandPostSQL+`
			GROUP BY p.brand_id) x JOIN brands br ON br.id = x.id WHERE br.status = 'active' AND `+suggestableBrandSQL, stores)
}

// suggestedToAnySQL: the person (their account cu, their page tp) may be
// suggested, whoever reads. An account of the platform is found by its name
// or its posts, never suggested (YY16).
const suggestedToAnySQL = `cu.closed_at IS NULL AND cu.ops_at IS NULL AND tp.off_at IS NULL AND tp.visibility <> 'self' AND tp.follow_ok AND tp.suggest_ok
	AND ` + suggestablePersonSQL + ` `

type suggested struct {
	person, brand, branch int64
	why                   string
	pri                   int
	score                 float64
	row                   FollowRow
}

// FollowSuggest suggests accounts to a reader (0: one not signed in, who
// gets the city's alone) reading a city's plaza (0: none): five a round,
// another five with the next round (GS57). Those the reader follows, blocked
// either way, chose not to see, or said "不感兴趣" to are left out; so are
// those the platform keeps out of it, and for 30 days those it decided
// against (GS59); and the platform's own accounts (docs/OPS_API_DESIGN.md
// YY16).
func (a *App) FollowSuggest(ctx context.Context, v PostViewer, plazaID int64, round int) (*FollowSuggestions, error) {
	if round < 0 || round > 1000 {
		return nil, ErrValidation("round out of range")
	}
	out := &FollowSuggestions{Rows: []FollowSuggestion{}}
	me := v.CustomerID
	city := &cityVoices{}
	if plazaID != 0 {
		p, err := loadPlaza(ctx, a.DB, plazaID)
		if err != nil && err != errPlazaNotFound {
			return nil, err
		}
		if p != nil && p.Mode != "closed" && p.Open != "off" {
			if city, err = a.cityVoicesOf(ctx, plazaID); err != nil {
				return nil, err
			}
		}
	}
	var cs []*suggested
	// people: who follows the reader, whose posts the reader liked or
	// answered, and who wrote in the city lately
	err := rowsEach(ctx, a.DB, `WITH c AS (
			SELECT f.follower_id AS id, 1 AS pri, 'fan' AS why, extract(epoch FROM f.created_at)::float8 AS score
				FROM customer_follows f WHERE f.target_id = $1
			UNION ALL
			SELECT p.customer_id, 3, 'liked', extract(epoch FROM max(l.created_at))::float8 FROM post_likes l JOIN posts p ON p.id = l.post_id
				WHERE l.customer_id = $1 AND l.created_at > now() - interval '90 days' AND p.customer_id IS NOT NULL GROUP BY p.customer_id
			UNION ALL
			SELECT p.customer_id, 3, 'liked', extract(epoch FROM max(m.created_at))::float8 FROM post_comments m JOIN posts p ON p.id = m.post_id
				WHERE m.customer_id = $1 AND m.status = 'published' AND m.created_at > now() - interval '90 days' AND p.customer_id IS NOT NULL
				GROUP BY p.customer_id
			UNION ALL
			SELECT v.id, 5, 'city', v.score FROM unnest($2::bigint[], $4::float8[]) v(id, score)
		)
		SELECT DISTINCT ON (c.id) c.id, c.why, c.pri, c.score, tp.bio, tp.followers,
			EXISTS (SELECT 1 FROM customer_follows y WHERE y.follower_id = c.id AND y.target_id = $1)
		FROM c JOIN community_profiles tp ON tp.customer_id = c.id JOIN customers cu ON cu.id = c.id
		WHERE c.id <> $1 AND `+suggestedToAnySQL+`
			AND NOT EXISTS (SELECT 1 FROM customer_follows y WHERE y.follower_id = $1 AND y.target_id = c.id)
			AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = $1 AND k.blocked_id = c.id) OR (k.customer_id = c.id AND k.blocked_id = $1))
			AND NOT `+personSkippedSQL+`
			AND EXISTS (SELECT 1 FROM posts p WHERE p.customer_id = c.id AND `+followPersonPostSQL+`
				AND (tp.visibility <> 'month' OR p.publish_at > now() - interval '30 days'))
		ORDER BY c.id, c.pri, c.score DESC`, []any{me, city.people, followSkipDays, city.peopleScore}, func(r pgx.Rows) error {
		s := &suggested{}
		cs = append(cs, s)
		s.row.Can = "yes"
		return r.Scan(&s.person, &s.why, &s.pri, &s.score, &s.row.Bio, &s.row.Followers, &s.row.FollowsMe)
	})
	if err != nil {
		return nil, err
	}
	// stores: where the reader ordered, whose group they are in, whose posts
	// they liked, the city's new ones and those that write
	chains := map[int64]bool{}
	var found []*suggested
	err = rowsEach(ctx, a.DB, `WITH c AS (
			SELECT o.brand_id AS id, 2 AS pri, 'ordered' AS why, extract(epoch FROM max(o.created_at))::float8 AS score FROM orders o
				WHERE o.customer_id = $1 AND $1::bigint <> 0 AND o.fulfillment_status IN ('delivered', 'picked_up') AND o.brand_id IS NOT NULL
				GROUP BY o.brand_id
			UNION ALL
			SELECT gm.brand_id, 2, 'group', extract(epoch FROM gm.joined_at)::float8 FROM chat_group_members gm
				WHERE gm.customer_id = $1 AND gm.left_at IS NULL
			UNION ALL
			SELECT p.brand_id, 3, 'liked', extract(epoch FROM max(l.created_at))::float8 FROM post_likes l JOIN posts p ON p.id = l.post_id
				WHERE l.customer_id = $1 AND l.created_at > now() - interval '90 days' AND p.brand_id IS NOT NULL AND p.customer_id IS NULL
				GROUP BY p.brand_id
			UNION ALL
			SELECT v.id, 4, 'new', v.score FROM unnest($4::bigint[], $5::float8[]) v(id, score)
			UNION ALL
			SELECT v.id, 5, 'city', v.score FROM unnest($2::bigint[], $6::float8[]) v(id, score)
		)
		SELECT DISTINCT ON (br.id) br.id, br.branch_id, coalesce(br.chain_brand_id, 0), c.why, c.pri, c.score, `+storeFollowersSQL+`
		FROM c JOIN brands br ON br.id = c.id JOIN branches b ON b.id = br.branch_id
		WHERE br.status = 'active' AND `+plazaStoreSQL+` AND `+suggestableBrandSQL+`
			AND NOT ($1::bigint <> 0 AND `+favKept+`)
			AND NOT EXISTS (SELECT 1 FROM customer_hidden_brands h WHERE h.customer_id = $1 AND h.brand_id = br.id)
			AND NOT `+brandSkippedSQL+`
			AND NOT EXISTS (SELECT 1 FROM moderation_actions ma WHERE ma.kind = 'plaza_pause' AND ma.branch_id = br.branch_id
				AND ma.until > now() AND ma.lifted_at IS NULL AND ma.appeal <> 'overturned')
		ORDER BY br.id, c.pri, c.score DESC`, []any{me, city.brands, followSkipDays, city.fresh, city.freshScore, city.brandsScore}, func(r pgx.Rows) error {
		// person: for now the chain the store is of (below zero), or itself
		s := &suggested{}
		found = append(found, s)
		var chain int64
		if err := r.Scan(&s.brand, &s.branch, &chain, &s.why, &s.pri, &s.score, &s.row.Followers); err != nil {
			return err
		}
		s.row.BrandID, s.row.Can = s.brand, "yes"
		if s.person = s.brand; chain != 0 {
			s.person = -chain
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// a chain is suggested once, by the outlet with the best reason
	sort.SliceStable(found, func(i, j int) bool {
		return found[i].pri < found[j].pri || found[i].pri == found[j].pri && found[i].score > found[j].score
	})
	for _, s := range found {
		if chains[s.person] {
			continue
		}
		chains[s.person] = true
		s.person = 0
		cs = append(cs, s)
	}
	// the best reasons first: what the reader did here. The city's own (new
	// stores, who writes there) follow, a person and a store in turn, so
	// that a reader new here is not shown stores alone
	sort.SliceStable(cs, func(i, j int) bool {
		return cs[i].pri < cs[j].pri || cs[i].pri == cs[j].pri && cs[i].score > cs[j].score
	})
	own := 0
	for own < len(cs) && cs[own].pri < 4 {
		own++
	}
	var folk, shops []*suggested
	for _, s := range cs[own:] {
		if s.person != 0 {
			folk = append(folk, s)
		} else {
			shops = append(shops, s)
		}
	}
	cs = cs[:own]
	for i := 0; i < len(folk) || i < len(shops); i++ {
		if i < len(folk) {
			cs = append(cs, folk[i])
		}
		if i < len(shops) {
			cs = append(cs, shops[i])
		}
	}
	if len(cs) > followSuggestPool {
		cs = cs[:followSuggestPool]
	}
	out.More = len(cs) > followSuggestPage
	if len(cs) == 0 {
		return out, nil
	}
	// few enough for one round are all shown, whichever round is asked: some
	// may have been followed or put away since (review bea0966 B56-8)
	from := 0
	if out.More {
		// the last round is a whole one too
		from = min(round*followSuggestPage%len(cs), len(cs)-followSuggestPage)
	}
	cs = cs[from:min(from+followSuggestPage, len(cs))]
	var people, brands, branches []int64
	for _, s := range cs {
		if s.person != 0 {
			people = append(people, s.person)
		} else {
			brands, branches = append(brands, s.brand), append(branches, s.branch)
		}
	}
	pf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	open, err := a.branchesOpen(ctx, branches)
	if err != nil {
		return nil, err
	}
	for _, s := range cs {
		if s.person != 0 {
			s.row.Face = pf[s.person]
		} else {
			s.row.Face = bf[s.brand]
			o := open[s.branch]
			s.row.Open = &o
		}
		out.Rows = append(out.Rows, FollowSuggestion{FollowRow: s.row, Why: s.why})
	}
	return out, nil
}

// branchesOpen says which of some stores take orders now.
func (a *App) branchesOpen(ctx context.Context, branches []int64) (map[int64]bool, error) {
	open := map[int64]bool{}
	if len(branches) == 0 {
		return open, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT `+branchCols+` FROM branches WHERE id = ANY($1)`, branches)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	for rows.Next() {
		b, err := scanBranch(rows)
		if err != nil {
			return nil, err
		}
		open[b.ID] = b.takesOrders() && b.isOpen(now)
	}
	return open, rows.Err()
}

// FollowSuggestSkip is "不感兴趣" on a suggestion (GS58): a person by their
// page's number, or a store by its address. They are not suggested to this
// customer again for 90 days; following them stays possible.
func (a *App) FollowSuggestSkip(ctx context.Context, customerID int64, kind, id string) error {
	var target int64
	switch kind {
	case "person":
		if err := a.DB.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, id).Scan(&target); err != nil {
			if isNoRows(err) {
				return errPersonNotFound
			}
			return err
		}
	case "store":
		b, err := branchBySlug(ctx, a.DB, id)
		if err != nil {
			return err
		}
		br, err := brandBySlug(ctx, a.DB, b.ID, id)
		if err != nil {
			return err
		}
		kind, target = "brand", br.ID
	default:
		return ErrValidation("unknown kind")
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO follow_skips (customer_id, kind, target_id) VALUES ($1, $2, $3)
		ON CONFLICT (customer_id, kind, target_id) DO UPDATE SET created_at = now()`, customerID, kind, target)
	return err
}

// FollowFound is what a search of the plaza finds besides posts (GS47).
type FollowFound struct {
	People []FollowRow `json:"people"`
	Stores []FollowRow `json:"stores"`
}

// followFoundMax of each kind a search shows
const followFoundMax = 10

// FollowSearch finds people by the name they go by and stores by theirs
// (GS47), those with the most followers first. One whose page is theirs
// alone, or who chose not to be suggested to others, is not found; nor one
// blocked either way, nor a store the reader chose not to see.
func (a *App) FollowSearch(ctx context.Context, v PostViewer, q string) (*FollowFound, error) {
	out := &FollowFound{People: []FollowRow{}, Stores: []FollowRow{}}
	q = strings.TrimSpace(q)
	if q == "" || len([]rune(q)) > 40 {
		return out, nil
	}
	me := v.CustomerID
	type line struct {
		id, branch int64
		row        FollowRow
	}
	var people, stores []line
	var ids []int64
	err := rowsEach(ctx, a.DB, `SELECT tp.customer_id, tp.bio, tp.followers, tp.follow_ok,
			EXISTS (SELECT 1 FROM customer_follows y WHERE y.follower_id = $1 AND y.target_id = tp.customer_id),
			EXISTS (SELECT 1 FROM customer_follows y WHERE y.follower_id = tp.customer_id AND y.target_id = $1)
		FROM community_profiles tp JOIN customers c ON c.id = tp.customer_id
		WHERE c.closed_at IS NULL AND tp.off_at IS NULL AND tp.visibility <> 'self' AND tp.suggest_ok AND tp.handle <> ''
			AND c.nickname <> '' AND strpos(lower(c.nickname), lower($2)) > 0
			AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = $1 AND k.blocked_id = tp.customer_id)
				OR (k.customer_id = tp.customer_id AND k.blocked_id = $1))
		ORDER BY lower(c.nickname) = lower($2) DESC, tp.followers DESC, tp.customer_id LIMIT $3`, []any{me, q, followFoundMax}, func(r pgx.Rows) error {
		var l line
		var ok bool
		if err := r.Scan(&l.id, &l.row.Bio, &l.row.Followers, &ok, &l.row.Followed, &l.row.FollowsMe); err != nil {
			return err
		}
		switch {
		case l.id == me:
		case l.row.Followed || ok:
			l.row.Can = "yes"
		default:
			l.row.Can = "closed"
		}
		people, ids = append(people, l), append(ids, l.id)
		return nil
	})
	if err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for _, l := range people {
		l.row.Face = faces[l.id]
		out.People = append(out.People, l.row)
	}
	// a chain is found once: at its head office's brand where there is one,
	// else at the first outlet
	chains := map[int64]bool{}
	var brands, branches []int64
	err = rowsEach(ctx, a.DB, `SELECT br.id, br.branch_id, coalesce(br.chain_brand_id, 0), `+storeFollowersSQL+` AS fans, $1::bigint <> 0 AND `+favKept+`
		FROM brands br JOIN branches b ON b.id = br.branch_id
		WHERE br.status = 'active' AND `+plazaStoreSQL+`
			AND strpos(lower(CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name || ' ' || b.name_en
				ELSE br.name || ' ' || br.name_en END), lower($2)) > 0
			AND NOT EXISTS (SELECT 1 FROM customer_hidden_brands h WHERE h.customer_id = $1 AND h.brand_id = br.id)
		ORDER BY fans DESC, br.id LIMIT $3`, []any{me, q, followFoundMax * 3}, func(r pgx.Rows) error {
		var l line
		var chain int64
		if err := r.Scan(&l.id, &l.branch, &chain, &l.row.Followers, &l.row.Followed); err != nil {
			return err
		}
		if chain != 0 && chains[chain] || len(stores) >= followFoundMax {
			return nil
		}
		chains[chain] = chain != 0
		l.row.BrandID, l.row.Can = l.id, "yes"
		stores, brands, branches = append(stores, l), append(brands, l.id), append(branches, l.branch)
		return nil
	})
	if err != nil {
		return nil, err
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	open, err := a.branchesOpen(ctx, branches)
	if err != nil {
		return nil, err
	}
	for _, l := range stores {
		l.row.Face = bf[l.id]
		o := open[l.branch]
		l.row.Open = &o
		out.Stores = append(out.Stores, l.row)
	}
	return out, nil
}
