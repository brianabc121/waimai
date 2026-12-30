package app

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/jackc/pgx/v5"
)

// Cities that are one place merge by themselves (docs/PLAZA_RADIUS_DESIGN.md
// §5.3, second part): in a country, the cities whose middles are within its
// merge distance (30 km) go into the one of them with the most stores, when
// a city is made and every turn of the worker; a city the platform split
// out or merged by hand is never merged into another by itself. The merged
// ones' addresses lead to the city they went into (301), and the platform
// can split them out again.

// plazaMergeKm is how close two middles are to merge, unless the country says.
const plazaMergeKm = 30

// plazaCircleSQL is every city (z) with its middle, its reach in km and the
// cosine of its latitude; lat is NULL while it has no middle.
const plazaCircleSQL = `SELECT p.id, p.country_code, coalesce(p.center_lat, s.lat) lat, coalesce(p.center_lng, s.lng) lng,
	coalesce(p.radius_km, c.radius_km, 100)::float8 km, greatest(0.1, cos(radians(coalesce(p.center_lat, s.lat)))) cos` + plazaInfoFrom

// circleKm is how far a point is from a circle's middle by the one rule
// every circle test uses, in Go and in SQL alike (review 2e50bcc L04): flat,
// a degree of latitude 111.32 km and one of longitude that times the cosine
// of the middle's latitude (at least 0.1), the difference of longitudes
// taken the short way round, across ±180° too. Fine within some hundred km;
// the distances people are shown are on the sphere (metresBetween).
func circleKm(c, at LatLng) float64 {
	cos := math.Max(0.1, math.Cos(c[0]*math.Pi/180))
	return 111.32 * math.Hypot(at[0]-c[0], math.Remainder(at[1]-c[1], 360)*cos)
}

// wrapLngSQL is a difference of longitudes the short way round, in -180..180.
func wrapLngSQL(d string) string { return `((` + d + `) - 360 * round((` + d + `) / 360))` }

// circleKmSQL is circleKm in SQL: the point's lat and lng columns, the
// middle's lat, lng and cosine.
func circleKmSQL(lat, lng, clat, clng, cos string) string {
	return `(111.32 * sqrt(power(` + lat + ` - ` + clat + `, 2) + power(` + wrapLngSQL(lng+` - `+clng) + ` * ` + cos + `, 2)))`
}

// circleHasSQL is the test that a point (its lat and lng columns) is in the
// circle of the city z of plazaCircleSQL: a box first, for the index.
func circleHasSQL(lat, lng string) string {
	return lat + ` BETWEEN z.lat - z.km / 111.32 AND z.lat + z.km / 111.32
		AND abs(` + wrapLngSQL(lng+` - z.lng`) + `) <= z.km / 111.32 / z.cos
		AND ` + circleKmSQL(lat, lng, "z.lat", "z.lng", "z.cos") + ` <= z.km`
}

// circleDistSQL is how far a point (its lat and lng columns) is from c by
// circleKm's rule; arg adds a parameter and names it.
func circleDistSQL(lat, lng string, c LatLng, arg func(any) string) string {
	cos := math.Max(0.1, math.Cos(c[0]*math.Pi/180))
	return circleKmSQL(lat, lng, arg(c[0])+`::float8`, arg(c[1])+`::float8`, arg(cos)+`::float8`)
}

// circleSQL is the test that a point (its lat and lng columns) is within km
// of c by circleKm's rule: a box first, for the index, in two parts when it
// crosses ±180°.
func circleSQL(lat, lng string, c LatLng, km float64, arg func(any) string) string {
	cos := math.Max(0.1, math.Cos(c[0]*math.Pi/180))
	reach := km / 111.32
	f := func(x float64) string { return arg(x) + `::float8` }
	box := lat + ` BETWEEN ` + f(c[0]-reach) + ` AND ` + f(c[0]+reach)
	switch w, e := c[1]-reach/cos, c[1]+reach/cos; {
	case e-w >= 360:
	case w < -180:
		box += ` AND (` + lng + ` >= ` + f(w+360) + ` OR ` + lng + ` <= ` + f(e) + `)`
	case e > 180:
		box += ` AND (` + lng + ` >= ` + f(w) + ` OR ` + lng + ` <= ` + f(e-360) + `)`
	default:
		box += ` AND ` + lng + ` BETWEEN ` + f(w) + ` AND ` + f(e)
	}
	return `(` + box + ` AND ` + circleDistSQL(lat, lng, c, arg) + ` <= ` + f(km) + `)`
}

// circleWhere is the test that a point (its lat and lng columns) is in the
// city's circle, its arguments numbered from $n. The city has a middle.
func (p *plazaInfo) circleWhere(lat, lng string, n int) (string, []any) {
	var args []any
	arg := func(x any) string { args = append(args, x); return fmt.Sprintf("$%d", n+len(args)-1) }
	return ` AND ` + circleSQL(lat, lng, *p.Center, float64(p.RadiusKm), arg), args
}

// nearRule is where a list of things on the map looks, by circleKm's rule:
// within km of at; with far, past that circle instead, the nearest to from
// first, so that what is in the circle does not crowd it out (review
// 2e50bcc M09). Nil: anywhere, the newest first.
type nearRule struct {
	at   LatLng
	km   int
	far  bool
	from LatLng
	// byDist: within km too, the nearest to from first
	byDist bool
}

func nearOf(at *LatLng, km int) *nearRule {
	if at == nil {
		return nil
	}
	return &nearRule{at: *at, km: km}
}

// nearest has what is within km read the nearest to from first: past the most
// read, the farthest is left out and not the oldest (review bea0966 B51a-15).
func (n *nearRule) nearest(on bool, from *LatLng) *nearRule {
	if n != nil && on && from != nil {
		n.byDist, n.from = true, *from
	}
	return n
}

// sql is the rule for a point's lat and lng columns, and what to order by first.
func (n *nearRule) sql(lat, lng string, arg func(any) string) (where, order string) {
	if n == nil {
		return "", ""
	}
	where = n.whereSQL(lat, lng, arg)
	if !n.far && !n.byDist {
		return where, ""
	}
	return where, circleDistSQL(lat, lng, n.from, arg) + `, `
}

// whereSQL is sql's test alone, for a count that needs no order.
func (n *nearRule) whereSQL(lat, lng string, arg func(any) string) string {
	if n == nil {
		return ""
	}
	in := circleSQL(lat, lng, n.at, float64(n.km), arg)
	if !n.far {
		return ` AND ` + in
	}
	return ` AND ` + lat + ` IS NOT NULL AND ` + lng + ` IS NOT NULL AND NOT ` + in
}

// plazaStateSQL is a city's state (x its alias) as it stands now: a state
// whose time is up is normal again.
func plazaStateSQL(x string) string {
	return `(CASE WHEN ` + x + `.state_until IS NOT NULL AND ` + x + `.state_until <= now() THEN 'normal' ELSE ` + x + `.state END)`
}

// plazaRestrictedSQL says the platform holds a city back (x its alias): its
// customers slowed, held or kept from writing, the city closed, or kept out
// of search engines. Merging would lose that, so such a city is never merged
// by itself (review 2e50bcc M07).
func plazaRestrictedSQL(x string) string {
	return `(` + plazaStateSQL(x) + ` <> 'normal' OR ` + x + `.open = 'off' OR ` + x + `.seo_market_off OR ` + x + `.seo_plaza_off)`
}

// mergeCity is a city as merging sees it.
type mergeCity struct {
	id      int64
	country string
	noAuto  bool
	// restricted: the platform holds the city back (plazaRestrictedSQL), so
	// it is merged by hand only (review 2e50bcc M07)
	restricted bool
	km         int
	// listed: the stores the mall lists; stores: all those on the map
	listed, stores int
	at             *LatLng
}

// mergeCities are the cities of the countries given (nil: every one) that
// merge by themselves, the biggest of each country first.
func mergeCities(ctx context.Context, q Querier, countries []string) ([]mergeCity, error) {
	rows, err := q.Query(ctx, `SELECT p.id, p.country_code, p.no_auto, `+plazaRestrictedSQL("p")+`, coalesce(c.merge_km, $2), coalesce(s.listed, 0), coalesce(s.n, 0),
			coalesce(p.center_lat, s.lat), coalesce(p.center_lng, s.lng)
		FROM plazas p LEFT JOIN plaza_countries c ON c.country_code = p.country_code
		LEFT JOIN LATERAL (SELECT count(*) FILTER (WHERE `+plazaStoreSQL+`) listed, count(*) n, avg(b.lat) lat, avg(b.lng) lng
			FROM branches b JOIN `+plazaCityOf+`
			WHERE pc.plaza_id = p.id AND b.deleted_at IS NULL AND b.lat IS NOT NULL AND b.lng IS NOT NULL) s ON true
		WHERE ($1::text[] IS NULL OR p.country_code = ANY($1))
		ORDER BY p.country_code, coalesce(s.listed, 0) DESC, coalesce(s.n, 0) DESC, p.id`, countries, plazaMergeKm)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (mergeCity, error) {
		var c mergeCity
		var lat, lng *float64
		if err := r.Scan(&c.id, &c.country, &c.noAuto, &c.restricted, &c.km, &c.listed, &c.stores, &lat, &lng); err != nil {
			return c, err
		}
		if lat != nil && lng != nil {
			c.at = &LatLng{*lat, *lng}
		}
		return c, nil
	})
}

// autoMergeTx merges the cities of the countries given (nil: every one)
// whose middles are close (§5.3): each, from the biggest, takes in the
// smaller ones within the country's distance. It says how many went.
func autoMergeTx(ctx context.Context, tx pgx.Tx, countries []string) (int, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('plaza:sync'))`); err != nil {
		return 0, err
	}
	list, err := mergeCities(ctx, tx, countries)
	if err != nil {
		return 0, err
	}
	gone := map[int64]bool{}
	into := map[int64][]int64{}
	var hubs []int64
	for i, hub := range list {
		if gone[hub.id] || hub.at == nil || hub.km <= 0 || hub.restricted {
			continue
		}
		for _, c := range list[i+1:] {
			if c.country != hub.country || gone[c.id] || c.noAuto || c.restricted || c.at == nil || metresBetween(*hub.at, *c.at) > float64(hub.km)*1000 {
				continue
			}
			gone[c.id] = true
			if into[hub.id] == nil {
				hubs = append(hubs, hub.id)
			}
			into[hub.id] = append(into[hub.id], c.id)
		}
	}
	n := 0
	for _, id := range hubs {
		if err := mergePlazasTx(ctx, tx, id, into[id], true); err != nil {
			return n, err
		}
		n += len(into[id])
	}
	return n, nil
}

// AutoMergePlazas is the worker's turn of merging cities (§5.3).
func (a *App) AutoMergePlazas(ctx context.Context) (int, error) {
	defer a.PlazaChanged()
	if err := a.syncPlazas(ctx); err != nil {
		return 0, err
	}
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = autoMergeTx(ctx, tx, nil)
		return err
	})
	return n, err
}

// mergePlazasTx puts the cities from into one: their cities of the
// addresses, posts, listings and people's cities go with them, their
// addresses lead to it (301), and the emptied ones go. auto: done by itself,
// the platform's page says so.
func mergePlazasTx(ctx context.Context, tx pgx.Tx, into int64, from []int64, auto bool) error {
	if _, err := tx.Exec(ctx, `UPDATE plaza_cities SET plaza_id=$1, auto=$3 WHERE plaza_id = ANY($2)`, into, from, auto); err != nil {
		return err
	}
	for _, q := range []string{
		// the merged cities' addresses lead to this one (301)
		`INSERT INTO plaza_slug_history (country_code, slug, plaza_id) SELECT country_code, slug, $1 FROM plazas WHERE id = ANY($2)
			ON CONFLICT (country_code, slug) DO UPDATE SET plaza_id = EXCLUDED.plaza_id, changed_at = now()`,
		`UPDATE plaza_slug_history SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE posts SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE market_listings SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE community_profiles SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE news_articles SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE news_sources SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		// and the rest that name a city, which the delete below would empty:
		// a reader's news city, the pushes, the leads, the AI check's answers
		// (review 5b80f72 B24-7)
		`UPDATE news_prefs SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE news_push_log SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE news_leads SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE geo_check_answers SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		// the searches kept and the city's own numbers would go with the city;
		// homes, buildings, wants, the directory's entries, meetups and the
		// platform's keys would be left without one, and nobody told of new
		// homes any more (review bea0966 M3-5)
		`UPDATE house_alerts SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE house_wants SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE house_listings SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE house_buildings SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE yp_hotlines SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE yp_entries SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE meetups SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE ops_posts SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE ops_yp SET plaza_id=$1 WHERE plaza_id = ANY($2)`,
		`UPDATE ops_keys SET plaza_ids = (SELECT array_agg(DISTINCT CASE WHEN x = ANY($2) THEN $1 ELSE x END) FROM unnest(plaza_ids) x) WHERE plaza_ids && $2`,
	} {
		if _, err := tx.Exec(ctx, q, into, from); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `DELETE FROM plazas WHERE id = ANY($1)`, from)
	return err
}

// PlazaMergeHint is two cities of a country whose middles are close (§11):
// the platform merges the smaller into the bigger with one press.
type PlazaMergeHint struct {
	Into     int64  `json:"into"`
	IntoName string `json:"into_name"`
	From     int64  `json:"from"`
	FromName string `json:"from_name"`
	Km       int    `json:"km"`
	// Restricted: one of them is held back by the platform, so they were
	// not merged by themselves (review 2e50bcc M07)
	Restricted bool `json:"restricted"`
}

// mergeHints are the cities of a country close enough to merge that are not
// merged: those the platform split out or merged by hand, or of a country
// that merges none by itself (then within 30 km), the closest first.
func mergeHints(ctx context.Context, q Querier, names map[int64]string) ([]PlazaMergeHint, error) {
	list, err := mergeCities(ctx, q, nil)
	if err != nil {
		return nil, err
	}
	out := []PlazaMergeHint{}
	for i, x := range list {
		if x.at == nil {
			continue
		}
		km := x.km
		if km <= 0 {
			km = plazaMergeKm
		}
		for _, y := range list[i+1:] {
			if y.country != x.country || y.at == nil {
				continue
			}
			m := metresBetween(*x.at, *y.at)
			if m > float64(km)*1000 {
				continue
			}
			out = append(out, PlazaMergeHint{Into: x.id, IntoName: names[x.id], From: y.id, FromName: names[y.id], Km: int(math.Round(m / 1000)),
				Restricted: x.restricted || y.restricted})
		}
	}
	slices.SortStableFunc(out, func(a, b PlazaMergeHint) int { return a.Km - b.Km })
	if len(out) > 50 {
		out = out[:50]
	}
	return out, nil
}

// PlazaCircleIn is a city's middle and reach as the platform sets them
// (§5.1, §5.2): no middle for the middle of its stores, 0 for the country's reach.
type PlazaCircleIn struct {
	Center   *LatLng `json:"center"`
	RadiusKm int     `json:"radius_km"`
}

// SavePlazaCircle sets where a city's middle is and how far it reaches.
func (a *App) SavePlazaCircle(ctx context.Context, actor AdminActor, id int64, in PlazaCircleIn) error {
	defer a.PlazaChanged()
	if in.Center != nil && !validLatLng(*in.Center) {
		return ErrValidation("a point on the map")
	}
	if in.RadiusKm != 0 && (in.RadiusKm < 5 || in.RadiusKm > 500) {
		return ErrValidation("a reach of 5 to 500 km")
	}
	var lat, lng *float64
	if in.Center != nil {
		lat, lng = &in.Center[0], &in.Center[1]
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE plazas SET center_lat=$2, center_lng=$3, radius_km=nullif($4, 0) WHERE id=$1`, id, lat, lng, in.RadiusKm)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errPlazaNotFound
		}
		return adminAudit(ctx, tx, actor, "plaza.circle", "plaza", id, in)
	})
}

// circleCounts are, for each city with a middle, the stores in its circle
// and the posts of the last 30 days there (§11).
func circleCounts(ctx context.Context, q Querier) (map[int64][2]int, error) {
	rows, err := q.Query(ctx, `WITH z AS (`+plazaCircleSQL+`)
		SELECT z.id,
			(SELECT count(*) FROM branches b WHERE `+plazaStoreSQL+` AND upper(b.country_code) = z.country_code AND `+circleHasSQL("b.lat", "b.lng")+`),
			(SELECT count(*) FROM posts x JOIN plazas xp ON xp.id = x.plaza_id
				WHERE x.status = 'published' AND x.plaza = 'in' AND x.publish_at > now() - interval '30 days'
				AND xp.country_code = z.country_code AND `+circleHasSQL("x.lat", "x.lng")+`)
		FROM z WHERE z.lat IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][2]int{}
	for rows.Next() {
		var id int64
		var s, p int
		if err := rows.Scan(&id, &s, &p); err != nil {
			return nil, err
		}
		out[id] = [2]int{s, p}
	}
	return out, rows.Err()
}
