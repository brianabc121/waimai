package app_test

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The lists of 二手, 招聘 and 房屋 read in steps (docs/PLAZA_CHANNELS_PERF_DESIGN.md
// SP8–SP10): by the index first and only as much as a page needs, they say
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
