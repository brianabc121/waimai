package app_test

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The lists of 二手, 招聘, 房屋 and 黄页 read in steps (docs/PLAZA_CHANNELS_PERF_DESIGN.md
// SP8–SP11): by the index first and only as much as a page needs, they say
// what reading the whole circle says.

// copies puts n more rows like one into a table, each with what set says of
// it (jsonb, of the row l and its number n), and takes them away after.
func copies(t *testing.T, table string, id int64, n int, set string) []int64 {
	t.Helper()
	ctx := context.Background()
	var cols string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT string_agg(quote_ident(column_name), ', ' ORDER BY ordinal_position) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND is_generated = 'NEVER'`, table).Scan(&cols))
	var ids []int64
	noErr(t, testApp.DB.QueryRow(ctx, `WITH new AS (INSERT INTO `+table+` (`+cols+`) SELECT `+cols+` FROM (
			SELECT (jsonb_populate_record(l, jsonb_build_object('id', nextval(pg_get_serial_sequence('`+table+`', 'id')), 'idem_key', '') || `+set+`)).*
			FROM `+table+` l, generate_series(1, $2::int) n WHERE l.id = $1) x RETURNING id)
		SELECT array_agg(id) FROM new`, id, n).Scan(&ids))
	t.Cleanup(func() { _, _ = testApp.DB.Exec(context.Background(), `DELETE FROM `+table+` WHERE id = ANY($1)`, ids) })
	return ids
}

// scattered is the point of row n, up to 22 km from the first.
const scattered = `%s + ((n * 37) %% 41 - 20) * 0.01`

// listPages reads a list to its end with the first step as it is, small, and
// left out, and answers what it says (which is the same).
func listPages[T comparable](t *testing.T, what string, page func(offset int) (rows []T, next int, more bool)) []T {
	t.Helper()
	read := func(chunk int) (out []T) {
		defer app.SetListChunk(chunk)()
		for at := 0; ; {
			rows, next, more := page(at)
			out = append(out, rows...)
			if !more {
				return out
			}
			if next <= at || len(out) > 5000 {
				t.Fatalf("%s: page at %d is followed by %d", what, at, next)
			}
			at = next
		}
	}
	whole := read(0)
	for _, chunk := range []int{1, 40, 600} {
		if got := read(chunk); !slices.Equal(got, whole) {
			t.Fatalf("%s, %d at first: %d rows, not the %d of the circle read whole\n%v\n%v", what, chunk, len(got), len(whole), got, whole)
		}
	}
	seen := map[T]bool{}
	for _, x := range whole {
		if seen[x] {
			t.Fatalf("%s: %v twice", what, x)
		}
		seen[x] = true
	}
	return whole
}

func inOrder[T any](t *testing.T, what string, list []T, order func(x, y T) int) {
	t.Helper()
	if !slices.IsSortedFunc(list, order) {
		t.Fatalf("%s: out of order: %+v", what, list)
	}
}

type listRow struct {
	id    int64
	last  bool // reserved, or rented: after the rest
	km    float64
	price int64
	at    int64
}

// what a list orders by, one after another
func by(keys ...func(listRow) float64) func(x, y listRow) int {
	return func(x, y listRow) int {
		for _, k := range append([]func(listRow) float64{func(l listRow) float64 {
			if l.last {
				return 1
			}
			return 0
		}}, keys...) {
			if c := cmp.Compare(k(x), k(y)); c != 0 {
				return c
			}
		}
		return 0
	}
}

func byKm(l listRow) float64    { return l.km }
func byPrice(l listRow) float64 { return float64(l.price) }
func byNew(l listRow) float64   { return -float64(l.at) }

func TestListingsInSteps(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	city := plazaOf(t, m.s)
	ann := m.seller(t)
	first := m.list(t, ann, "沙发 0")
	copies(t, "market_listings", first.ID, 180, `jsonb_build_object('shown_lat', `+fmt.Sprintf(scattered, "l.shown_lat")+`,
		'shown_lng', l.shown_lng + ((n * 17) % 31 - 15) * 0.01, 'title', '沙发 ' || n, 'price', 1000 * (1 + n % 9), 'free', n % 10 = 0,
		'category', CASE WHEN n % 3 = 0 THEN 'phone' ELSE l.category END, 'phase', CASE WHEN n % 12 = 0 THEN 'reserved' ELSE 'selling' END,
		'published_at', now() - make_interval(mins => (n * 7) % 60))`)
	at := m.at(0.05)
	list := func(what string, q app.ListingQuery) []listRow {
		t.Helper()
		q.PlazaID = city
		return listPages(t, what, func(offset int) (out []listRow, next int, more bool) {
			q.Offset = offset
			p, err := testApp.Listings(ctx, q)
			noErr(t, err)
			for _, l := range p.Listings {
				x := listRow{id: l.ID, last: l.Phase == "reserved", price: l.Price, at: l.At.UnixMicro()}
				if l.DistanceKm != nil {
					x.km = *l.DistanceKm
				}
				out = append(out, x)
			}
			return out, p.Next, p.More
		})
	}
	n := func(what string, got []listRow, want int) {
		t.Helper()
		if len(got) != want {
			t.Fatalf("%s: %d, not %d", what, len(got), want)
		}
	}
	// 181 in the city, 15 of them reserved, 60 phones, 18 given away
	near := list("near", app.ListingQuery{At: at, Tab: "near"})
	n("near", near, 181)
	inOrder(t, "near", near, by(byKm, byNew))
	newest := list("newest", app.ListingQuery{At: at, Tab: "new"})
	n("newest", newest, 181)
	inOrder(t, "newest", newest, by(byNew))
	n("no place of the reader's", list("no place", app.ListingQuery{}), 181)
	phones := list("phones", app.ListingQuery{At: at, Tab: "near", Cat: "phone"})
	n("phones", phones, 60)
	inOrder(t, "phones", phones, by(byKm, byNew))
	n("given away", list("given away", app.ListingQuery{At: at, Tab: "free"}), 18)
	n("no such thing", list("no such thing", app.ListingQuery{At: at, Q: "冰箱"}), 0)
	for _, l := range list("a price, within 10 km", app.ListingQuery{At: at, MinPrice: 3000, MaxPrice: 5000, DistKm: 10}) {
		if l.price < 3000 || l.price > 5000 || l.km > 10.1 {
			t.Fatalf("a price, within 10 km: %+v", l)
		}
	}
	// who blocked each other see nothing of each other, but one's own is one's own
	bob := m.seller(t)
	_, err := testApp.DB.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1, $2)`, ann, bob)
	noErr(t, err)
	n("to one she blocked", list("blocked", app.ListingQuery{At: at, Viewer: bob}), 0)
	n("to herself", list("herself", app.ListingQuery{At: at, Viewer: ann}), 181)
	// whoever closed their account sells nothing
	tamper(t, `UPDATE customers SET closed_at = now() WHERE id = $1`, ann)
	n("of one gone", list("gone", app.ListingQuery{At: at}), 0)
	tamper(t, `UPDATE customers SET closed_at = NULL WHERE id = $1`, ann)
	// past the last there is nothing, nor further than the list goes
	if p, err := testApp.Listings(ctx, app.ListingQuery{PlazaID: city, Offset: 500}); err != nil || len(p.Listings) != 0 || p.More {
		t.Fatalf("past the last: %+v %v", p, err)
	}
	_, err = testApp.Listings(ctx, app.ListingQuery{PlazaID: city, Offset: 3001})
	wantCode(t, err, "VALIDATION")
}

func TestHousesInSteps(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	city := plazaOf(t, h.s)
	who := h.lister(t)
	s := h.listHome(t, who, h.homeIn(t, who))
	id, _, _ := houseRow(t, s.Code)
	spread := `'code', upper(substr(md5(l.code || n), 1, 8)), 'shown_lat', ` + fmt.Sprintf(scattered, "l.shown_lat") + `, 'shown_lng', l.shown_lng + ((n * 17) % 31 - 15) * 0.01,
		'price', 1000000 + 100000 * ((n * 13) % 40), 'beds', n % 4, 'first_published_at', now() - make_interval(mins => (n * 7) % 90)`
	copies(t, "house_listings", id, 180, `jsonb_build_object(`+spread+`, 'phase', CASE WHEN n % 20 = 0 THEN 'done' WHEN n % 5 = 0 THEN 'talking' ELSE 'open' END,
		'done_at', CASE WHEN n % 20 = 0 THEN now() END)`)
	at := app.LatLng{h.p.lat + 0.05, h.p.lng}
	total := -1
	list := func(what string, q app.HouseQuery) []listRow {
		t.Helper()
		q.PlazaID = city
		return listPages(t, what, func(offset int) (out []listRow, next int, more bool) {
			q.Offset = offset
			p, err := testApp.Houses(ctx, q)
			noErr(t, err)
			if offset == 0 {
				total = p.Total
			}
			for _, c := range p.Homes {
				var x listRow
				x.id, _, _ = houseRow(t, c.Code)
				x.last, x.price, x.at, x.km = c.Phase == "done", c.Price, c.FirstAt.UnixMicro(), *c.DistanceKm
				out = append(out, x)
			}
			return out, p.Next, p.More
		})
	}
	n := func(what string, got []listRow, want, out int) {
		t.Helper()
		if len(got) != want || total != out {
			t.Fatalf("%s: %d and a total of %d, not %d and %d", what, len(got), total, want, out)
		}
	}
	// 181 to rent, 9 of them rented lately: those are not counted
	got := list("newest", app.HouseQuery{At: &at})
	n("newest", got, 181, 172)
	inOrder(t, "newest", got, by(byNew))
	got = list("near", app.HouseQuery{At: &at, Sort: "near"})
	n("near", got, 181, 172)
	inOrder(t, "near", got, by(byKm, byNew))
	got = list("the cheapest", app.HouseQuery{At: &at, Sort: "price_asc"})
	n("the cheapest", got, 181, 172)
	inOrder(t, "the cheapest", got, by(byPrice, byNew))
	got = list("the dearest", app.HouseQuery{At: &at, Sort: "price_desc"})
	n("the dearest", got, 181, 172)
	inOrder(t, "the dearest", got, by(func(l listRow) float64 { return -byPrice(l) }, byNew))
	// 45 have three rooms, none of them rented
	got = list("three rooms", app.HouseQuery{At: &at, Beds: []int{3}})
	n("three rooms", got, 45, 45)
	got = list("a price", app.HouseQuery{At: &at, MinPrice: 1000000, MaxPrice: 1500000, Sort: "price_asc"})
	if inOrder(t, "a price", got, by(byPrice, byNew)); len(got) == 0 || got[0].price < 1000000 || slices.MaxFunc(got, func(x, y listRow) int { return cmp.Compare(x.price, y.price) }).price > 1500000 {
		t.Fatalf("a price: %+v", got)
	}
	// a part of the map: what it shows, of the same
	box := [4]float64{h.p.lat - 0.05, h.p.lng - 0.05, h.p.lat + 0.05, h.p.lng + 0.05}
	got = list("a part of the map", app.HouseQuery{At: &at, Box: &box})
	if len(got) == 0 || len(got) > 60 {
		t.Fatalf("a part of the map: %d", len(got))
	}
	n("nothing to buy", list("to buy", app.HouseQuery{At: &at, Tab: "sale"}), 0, 0)
	// past the circle in every order (it was refused by all but the default)
	for _, sort := range []string{"", "new", "near", "price_asc", "price_desc"} {
		if _, err := testApp.Houses(ctx, app.HouseQuery{PlazaID: city, At: &at, Far: true, Sort: sort}); err != nil {
			t.Fatalf("past the circle by %q: %v", sort, err)
		}
	}
	// whoever closed their account, or switched the community off, lists nothing
	for _, set := range []string{`UPDATE customers SET closed_at = %s WHERE id = $1`, `UPDATE community_profiles SET off_at = %s WHERE customer_id = $1`} {
		tamper(t, fmt.Sprintf(set, "now()"), who)
		n("of one gone", list("gone", app.HouseQuery{At: &at, Beds: []int{0, 1, 2, 3}}), 0, 0)
		tamper(t, fmt.Sprintf(set, "NULL"), who)
	}
	// more of a search than are counted (Q2): 1,000 and more; of the tab, as
	// the tab says it
	copies(t, "house_listings", id, 1000, `jsonb_build_object(`+spread+`, 'code', upper(substr(md5(l.code || 'more' || n), 1, 8)), 'pets', 'yes')`)
	p, err := testApp.Houses(ctx, app.HouseQuery{PlazaID: city, At: &at, Beds: []int{0, 1, 2, 3}})
	noErr(t, err)
	if p.Total != 1000 || !p.Over {
		t.Fatalf("a search of 1,172: %d %v", p.Total, p.Over)
	}
	if p, err = testApp.Houses(ctx, app.HouseQuery{PlazaID: city, At: &at, Pets: true}); err != nil || p.Total != 1000 || p.Over {
		t.Fatalf("a search of 1,000: %d %v %v", p.Total, p.Over, err)
	}
	if p, err = testApp.Houses(ctx, app.HouseQuery{PlazaID: city, At: &at}); err != nil || p.Total != 1172 || p.Over {
		t.Fatalf("the tab of 1,172: %d %v %v", p.Total, p.Over, err)
	}
}

func TestJobsInSteps(t *testing.T) {
	need(t)
	ctx := context.Background()
	m := newMarket(t)
	city := plazaOf(t, m.s)
	s := cityStore(t, m.p, "chinese")
	other := cityStore(t, m.p, "chinese")
	first := postJob(t, s, waiterJob())
	copies(t, "hire_posts", first.ID, 60, `jsonb_build_object('title', '服务员 ' || n, 'pay_max', 70000 + 1000 * ((n * 7) % 23), 'pay_unit', CASE WHEN n % 4 = 0 THEN 'hour' ELSE 'day' END,
		'published_at', now() - make_interval(mins => (n * 7) % 60))`)
	copies(t, "hire_posts", first.ID, 60, fmt.Sprintf(`jsonb_build_object('branch_id', %d, 'brand_id', NULL, 'title', '厨师 ' || n, 'category', 'cook',
		'published_at', now() - make_interval(mins => (n * 7) %% 60))`, other.branchID))
	move := func(s *store, north float64) {
		t.Helper()
		_, err := testApp.DB.Exec(ctx, `UPDATE branches SET lat = $2, lng = $3 WHERE id = $1`, s.branchID, m.p.lat+north, m.p.lng)
		noErr(t, err)
	}
	move(s, 0.01)
	move(other, 0.03)
	at := m.at(0)
	type job struct {
		id     int64
		branch string
		m      int
		pay    float64
		at     int64
	}
	list := func(what string, q app.JobQuery) []job {
		t.Helper()
		q.PlazaID, q.Lat, q.Lng = city, &at[0], &at[1]
		return listPages(t, what, func(offset int) (out []job, next int, more bool) {
			q.Offset = offset
			p, err := testApp.Jobs(ctx, q)
			noErr(t, err)
			for _, j := range p.Jobs {
				x := job{id: j.ID, m: *j.DistanceM, pay: float64(j.PayMax), at: j.At.UnixMicro(), branch: j.Category}
				if j.PayUnit == "day" {
					x.pay /= 8
				}
				out = append(out, x)
			}
			return out, p.Next, p.More
		})
	}
	jobs := list("near", app.JobQuery{Sort: "near"})
	if len(jobs) != 121 {
		t.Fatalf("near: %d, not 121", len(jobs))
	}
	inOrder(t, "near", jobs, func(x, y job) int { return cmp.Or(cmp.Compare(x.m, y.m), cmp.Compare(y.at, x.at)) })
	jobs = list("newest", app.JobQuery{Sort: "new"})
	inOrder(t, "newest", jobs, func(x, y job) int { return cmp.Compare(y.at, x.at) })
	jobs = list("best paid", app.JobQuery{Sort: "pay"})
	inOrder(t, "best paid", jobs, func(x, y job) int { return cmp.Or(cmp.Compare(y.pay, x.pay), cmp.Compare(y.at, x.at)) })
	if len(jobs) != 121 || jobs[0].pay != 92000 {
		t.Fatalf("best paid: %d, the first %v an hour", len(jobs), jobs[0].pay)
	}
	if jobs = list("cooks", app.JobQuery{Cat: "cook"}); len(jobs) != 60 {
		t.Fatalf("cooks: %d, not 60", len(jobs))
	}
	if jobs = list("by the store's name", app.JobQuery{Q: "厨师"}); len(jobs) != 60 {
		t.Fatalf("a search: %d, not 60", len(jobs))
	}
	// the industries are said with the first page only
	p, err := testApp.Jobs(ctx, app.JobQuery{PlazaID: city})
	noErr(t, err)
	if len(p.Inds) != 1 || p.Inds[0].N != 121 {
		t.Fatalf("the industries: %+v", p.Inds)
	}
	if p, err = testApp.Jobs(ctx, app.JobQuery{PlazaID: city, Offset: p.Next}); err != nil || p.Inds != nil {
		t.Fatalf("the second page says the industries too: %+v %v", p.Inds, err)
	}

	// a store that moved: its jobs with it, to another country too
	move(s, 0.05)
	jobs = list("moved", app.JobQuery{Sort: "near"})
	if len(jobs) != 121 || jobs[0].branch != "cook" || math.Abs(float64(jobs[120].m)-5560) > 60 {
		t.Fatalf("after the first store moved 5.5 km off: %d, first %+v, last %+v", len(jobs), jobs[0], jobs[len(jobs)-1])
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET country_code = 'zz' WHERE id = $1`, s.branchID)
	noErr(t, err)
	if jobs = list("in another country", app.JobQuery{}); len(jobs) != 60 {
		t.Fatalf("after it moved to another country: %d, not 60", len(jobs))
	}
	// stopped from hiring: gone; let again: back
	for _, on := range []bool{false, true} {
		until, want := "now() + interval '1 day'", 0
		if on {
			until, want = "NULL", 60
		}
		_, err = testApp.DB.Exec(ctx, `UPDATE branches SET hire_off_until = `+until+` WHERE id = $1`, other.branchID)
		noErr(t, err)
		if jobs = list("stopped", app.JobQuery{}); len(jobs) != want {
			t.Fatalf("hiring let %v: %d, not %d", on, len(jobs), want)
		}
	}
	// the pay an hour the database works out is Go's (perHour)
	rows, err := testApp.DB.Query(ctx, `SELECT x.unit, x.hours, x.kept FROM (SELECT DISTINCT pay_unit unit, gig_hours hours, pay_hour * 1.0 / nullif(pay_max, 0) kept
		FROM hire_posts WHERE pay_max > 0) x`)
	noErr(t, err)
	defer rows.Close()
	for rows.Next() {
		var unit string
		var hours int
		var kept float64
		noErr(t, rows.Scan(&unit, &hours, &kept))
		if want := app.PerHour(1, unit, hours); math.Abs(kept-want) > 1e-9 {
			t.Fatalf("a %s of %v hours: %v an hour, not %v", unit, hours, kept, want)
		}
	}
}

func TestYpInSteps(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	owner := old(t)
	first, err := c.ypShop(t, owner, nil)
	noErr(t, err)
	var id, extra int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id, (SELECT id FROM yp_categories WHERE slug = 'hotpot-bbq') FROM yp_entries WHERE code = $1`, first.Code).Scan(&id, &extra))
	// 180 more: every third in another category too, every fifth goes to
	// people, every ninth is online, every twelfth not said to be there for
	// two years, recommended 0 to 6 times, every fourth checked
	copies(t, "yp_entries", id, 180, fmt.Sprintf(`jsonb_build_object('code', upper(substr(md5(l.code || n), 1, 8)), 'lat', `+scattered+`, 'lng', l.lng + ((n * 17) %% 31 - 15) * 0.01,
		'name', CASE WHEN n %% 10 = 0 THEN 'Lao WANG ' ELSE '小店 ' END || n, 'price_note', CASE WHEN n %% 15 = 0 THEN 'Set MEAL 350' ELSE '' END, 'langs', CASE WHEN n %% 2 = 0 THEN '{zh}'::text[] ELSE '{en}' END,
		'extra_cats', CASE WHEN n %% 3 = 0 THEN ARRAY[%d]::bigint[] ELSE '{}' END, 'place_mode', CASE WHEN n %% 9 = 0 THEN 'online' WHEN n %% 5 = 0 THEN 'visit' ELSE 'shop' END,
		'confirmed_at', CASE WHEN n %% 12 = 0 THEN now() - interval '2 years' ELSE now() END, 'rec', n %% 7, 'verified', n %% 4 = 0, 'phones', '[]'::jsonb,
		'hours', CASE WHEN n %% 6 = 0 THEN '{"mode": "ask"}'::jsonb ELSE l.hours END, 'created_at', now() - make_interval(mins => (n * 7) %% 181))`, "l.lat", extra))
	at := app.LatLng{c.p.lat + 0.05, c.p.lng}
	type entry struct {
		code                string
		stale, online, shop bool
		rank, near          float64
		made                int64
	}
	all := map[string]entry{}
	rows, err := testApp.DB.Query(ctx, `SELECT e.id, e.code, e.confirmed_at < now() - interval '1 year', e.place_mode = 'online', e.place_mode = 'shop', e.rec * 2 + CASE WHEN e.verified THEN 1 ELSE 0 END,
			e.lat, e.lng, e.created_at FROM yp_entries e WHERE e.post_id = $1`, first.PostID)
	noErr(t, err)
	for rows.Next() {
		var e entry
		var lat, lng float64
		var made time.Time
		var id int64
		noErr(t, rows.Scan(&id, &e.code, &e.stale, &e.online, &e.shop, &e.rank, &lat, &lng, &made))
		if !e.shop {
			// one who goes to people comes by the point their post shows
			lat, lng = testApp.BlurPoint(fmt.Sprintf("yp:%d", id), lat, lng)
		}
		x, y := lat-at[0], (lng-at[1])*math.Cos(at[0]*math.Pi/180)
		e.near, e.made = x*x+y*y, made.UnixMicro()
		all[e.code] = e
	}
	noErr(t, rows.Err())
	last := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	list := func(what string, q app.YpQuery) []entry {
		t.Helper()
		q.PlazaID, q.At = c.plaza, &at
		return listPages(t, what, func(offset int) (out []entry, next int, more bool) {
			q.Offset = offset
			p, err := testApp.YpEntries(ctx, q)
			noErr(t, err)
			for _, x := range p.Entries {
				out = append(out, all[x.Code])
			}
			return out, p.Next, p.More
		})
	}
	n := func(what string, got []entry, want int) {
		t.Helper()
		if len(got) != want {
			t.Fatalf("%s: %d, not %d", what, len(got), want)
		}
	}
	nearest := func(x, y entry) int {
		return cmp.Or(cmp.Compare(last(x.stale), last(y.stale)), cmp.Compare(last(x.online), last(y.online)), cmp.Compare(x.near, y.near))
	}
	newest := func(x, y entry) int {
		return cmp.Or(cmp.Compare(last(x.stale), last(y.stale)), cmp.Compare(y.made, x.made))
	}
	best := func(x, y entry) int {
		return cmp.Or(cmp.Compare(last(x.stale), last(y.stale)), cmp.Compare(y.rank, x.rank))
	}
	for _, cat := range []string{"", "food", "chinese-restaurant"} {
		got := list("near in "+cat, app.YpQuery{Category: cat})
		n("near in "+cat, got, 181)
		inOrder(t, "near in "+cat, got, nearest)
		got = list("newest in "+cat, app.YpQuery{Category: cat, Sort: "new"})
		n("newest in "+cat, got, 181)
		inOrder(t, "newest in "+cat, got, newest)
		got = list("recommended in "+cat, app.YpQuery{Category: cat, Sort: "rec"})
		n("recommended in "+cat, got, 181)
		inOrder(t, "recommended in "+cat, got, best)
	}
	// by hand, of n from 1 to 180: 60 by 3; 20 by 9 online; 36 by 5, 4 of
	// them by 45 and so online; 45 by 4 checked; 90 even (and the first)
	// speak Chinese; 30 by 6 to be asked; 18 by 10 so named; 12 by 15 so priced
	n("another category too", list("another category too", app.YpQuery{Category: "hotpot-bbq"}), 60)
	n("online", list("online", app.YpQuery{Online: true}), 20)
	n("goes to people", list("goes to people", app.YpQuery{Visit: true}), 32)
	n("either", list("either", app.YpQuery{Visit: true, Online: true}), 52)
	n("speaks Chinese", list("speaks Chinese", app.YpQuery{Zh: true}), 91)
	n("with a mark", list("with a mark", app.YpQuery{Marked: true, Sort: "rec"}), 45)
	n("open now", list("open now", app.YpQuery{Open: true}), 151)
	n("a name, whatever its case", list("a name", app.YpQuery{Q: "lao wang"}), 18)
	n("its price note", list("its price note", app.YpQuery{Q: "set meal", Sort: "new"}), 12)
	n("its category's name", list("its category's name", app.YpQuery{Q: "火锅"}), 60)
	n("no such thing", list("no such thing", app.YpQuery{Q: "修钢琴"}), 0)
	// who blocked each other see nothing of each other, but one's own is one's own
	reader := old(t)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1, $2)`, owner, reader)
	noErr(t, err)
	n("to one they blocked", list("blocked", app.YpQuery{Viewer: reader}), 0)
	n("to the keeper", list("the keeper", app.YpQuery{Viewer: owner}), 181)
	// switched off, or its post taken off: gone from every order at once
	for _, off := range []struct {
		sql string
		of  int64
	}{{`UPDATE community_profiles SET off_at = CASE WHEN $2 THEN now() END WHERE customer_id = $1`, owner},
		{`UPDATE posts SET status = CASE WHEN $2 THEN 'removed' ELSE 'published' END WHERE id = $1`, first.PostID}} {
		tamper(t, off.sql, off.of, true)
		for _, sort := range []string{"near", "new", "rec"} {
			n("one gone by "+sort, list("gone", app.YpQuery{Sort: sort}), 0)
		}
		tamper(t, off.sql, off.of, false)
	}
	n("back", list("back", app.YpQuery{Sort: "new"}), 181)
}

// How much an entry is recommended is kept with it: right at once when
// somebody recommends or takes it back, and counted again each day for what
// time alone changes (SP11).
func TestYpRecsKept(t *testing.T) {
	need(t)
	ctx := context.Background()
	c := ypCity(t)
	var shops []*app.SavedYp
	for range 3 {
		s, err := c.ypShop(t, old(t), nil)
		noErr(t, err)
		shops = append(shops, s)
	}
	recs := func() (out []float64) {
		t.Helper()
		for _, s := range shops {
			var rec float64
			noErr(t, testApp.DB.QueryRow(ctx, `SELECT rec FROM yp_entries WHERE code = $1`, s.Code).Scan(&rec))
			out = append(out, rec)
		}
		return out
	}
	best := func() string {
		t.Helper()
		out, err := testApp.YpEntries(ctx, app.YpQuery{PlazaID: c.plaza, Sort: "rec"})
		noErr(t, err)
		return out.Entries[0].Code
	}
	like := func(who int64, i int, on bool) {
		t.Helper()
		_, err := testApp.LikePost(ctx, who, shops[i].PostID, on)
		noErr(t, err)
	}
	want := func(what string, a, b, c float64) {
		t.Helper()
		if got := recs(); !slices.Equal(got, []float64{a, b, c}) {
			t.Fatalf("%s: %v, not %v", what, got, []float64{a, b, c})
		}
	}
	// 30 days with us counts one, one new half
	ann, bob, young := old(t), old(t), pal(t)
	like(ann, 1, true)
	like(young, 2, true)
	want("one, and one new", 0, 1, 0.5)
	if best() != shops[1].Code {
		t.Fatal("the most recommended comes first")
	}
	like(ann, 2, true)
	want("two", 0, 1, 1.5)
	if best() != shops[2].Code {
		t.Fatal("another is the most recommended now")
	}
	like(ann, 2, false)
	like(young, 2, false)
	want("taken back", 0, 1, 0)
	// time alone: a year old, 30 days with us: counted by the next sweep,
	// but not within a day of the last count
	like(bob, 0, true)
	like(young, 0, true)
	want("one, and one new again", 1.5, 1, 0)
	tamper(t, `UPDATE post_likes SET created_at = now() - interval '366 days' WHERE customer_id = $1`, ann)
	tamper(t, `UPDATE customers SET created_at = now() - interval '31 days' WHERE id = $1`, young)
	_, err := testApp.SweepYp(ctx)
	noErr(t, err)
	want("counted today already", 1.5, 1, 0)
	tamper(t, `UPDATE yp_entries SET rec_at = now() - interval '25 hours' WHERE rec_at IS NOT NULL AND post_id = ANY($1)`, []int64{shops[0].PostID, shops[1].PostID, shops[2].PostID})
	_, err = testApp.SweepYp(ctx)
	noErr(t, err)
	want("a day later", 2, 0, 0)
	// one who closed their account recommends nothing any more
	noErr(t, testApp.CloseAccount(ctx, bob, "注销"))
	_, err = testApp.SweepYp(ctx)
	noErr(t, err)
	want("one closed their account", 1, 0, 0)
}
