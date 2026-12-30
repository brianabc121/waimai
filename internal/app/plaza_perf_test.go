package app_test

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/app"
)

// The plaza kept quick (docs/PLAZA_PERF_DESIGN.md): what is written and read
// by a whole batch at once comes to the same as one by one.

// dayOf reads a post's numbers of today in one of the tables of them.
func dayOf(t *testing.T, sql string, args ...any) []int {
	t.Helper()
	var out []int
	noErr(t, testApp.DB.QueryRow(context.Background(), sql, args...).Scan(&out))
	return out
}

// One batch with everything in it counts as its marks one by one would:
// each kind once, the plaza's and the follows' part, source by source, city
// by city; the same again counts nothing, but how often it was seen (PF1).
func TestPostEventsBatch(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	p := newPlace(t)
	p.in(t, s, 0)
	p.mode(t, "open", "")
	openCity(t, s, p)
	city := plazaOf(t, s)
	a, b, c := storePost(t, s, "第一条 "+uniq("e")), storePost(t, s, "第二条 "+uniq("e")), storePost(t, s, "第三条 "+uniq("e"))
	ann := eater(t, s)
	mix := func() []int {
		return dayOf(t, `SELECT ARRAY[coalesce(sum(mix_views), 0), coalesce(sum(mix_opens), 0)]::int[] FROM follow_days WHERE day = current_date`)
	}
	was := mix()
	batch := app.PostEventsIn{City: city, Events: []app.PostEvent{
		{ID: c, K: "view", Src: "plaza", Via: "rec:city"}, {ID: a, K: "view", Src: "mix", Via: "rec:follow"}, {ID: b, K: "view", Src: "follow"},
		{ID: a, K: "open", Src: "mix", Via: "rec:follow"}, {ID: a, K: "read", Src: "plaza"}, {ID: a, K: "share", Src: "plaza"},
		{ID: c, K: "enter", Src: "store"}, {ID: a, K: "view", Src: "store"}, // a second view in the batch: left out
	}}
	noErr(t, testApp.RecordPostEvents(ctx, ann, batch))
	noErr(t, testApp.RecordPostEvents(ctx, ann, batch))
	check := func(what string, got, want []int) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	const daily = `SELECT ARRAY[views, opens, enters, pz_views, pz_opens, pz_enters, fo_views] FROM post_stats_daily WHERE post_id = $1 AND day = current_date`
	check("a", dayOf(t, daily, a), []int{1, 1, 0, 1, 1, 0, 0})
	check("b, read on 关注", dayOf(t, daily, b), []int{1, 0, 0, 0, 0, 0, 1})
	check("c, entered from the store's page", dayOf(t, daily, c), []int{1, 0, 1, 1, 0, 0, 0})
	const bySrc = `SELECT ARRAY[views, opens, enters] FROM post_src_daily WHERE post_id = $1 AND src = $2 AND day = current_date`
	check("a from 关注", dayOf(t, bySrc, a, "follow"), []int{1, 1, 0})
	check("c from 推荐", dayOf(t, bySrc, c, "rec"), []int{1, 0, 0})
	check("c from the store", dayOf(t, bySrc, c, "store"), []int{0, 0, 1})
	const byCity = `SELECT coalesce((SELECT ARRAY[views, opens, enters] FROM post_city_daily WHERE post_id = $1 AND plaza_id = $2 AND day = current_date), '{}')`
	check("a in the city", dayOf(t, byCity, a, city), []int{1, 1, 0})
	check("b: no city's", dayOf(t, byCity, b, city), []int{})
	check("c in the city", dayOf(t, byCity, c, city), []int{1, 0, 1})
	now := mix()
	check("mixed in for a follow", []int{now[0] - was[0], now[1] - was[1]}, []int{1, 1})
	// what is kept of the reader: seen twice, opened, read and shared once
	check("a's marks", dayOf(t, `SELECT array_agg(n ORDER BY kind)::int[] FROM post_seen WHERE post_id = $1 AND who = 'c:' || $2::bigint::text`, a, ann), []int{1, 1, 1, 2})
	// the touches of the day: the first one's source, through the plaza if any was
	var src string
	var plaza bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT src, plaza FROM post_touches WHERE post_id = $1 AND customer_id = $2`, c, ann).Scan(&src, &plaza))
	if src != "rec" || !plaza {
		t.Errorf("c's touch: %q %v", src, plaza)
	}
}

// Many people meet the same new posts in the same minute, each batch in an
// order of its own: nobody's fails, and every one of them is counted. One by
// one the batches waited for each other both ways, and PostgreSQL ended them
// (docs/PLAZA_PERF_DESIGN.md PF1).
func TestPostEventsTogether(t *testing.T) {
	need(t)
	communityRules(t, func(r *app.CommunityRules) { r.BrandPostsDay = 50 })
	s := newStore(t, false)
	p := newPlace(t)
	p.in(t, s, 0)
	p.mode(t, "open", "")
	openCity(t, s, p)
	city := plazaOf(t, s)
	var posts []int64
	for range 12 {
		posts = append(posts, storePost(t, s, "同一分钟的热门 "+uniq("e")))
	}
	const people = 24
	dev := strings.ReplaceAll(uniq("dev"), "-", "")
	errs := make([]error, people)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range people {
		wg.Go(func() {
			in := app.PostEventsIn{Device: dev + "x" + strings.Repeat("a", i+1), City: city}
			for _, j := range rand.Perm(len(posts)) {
				in.Events = append(in.Events, app.PostEvent{ID: posts[j], K: "view", Src: "mix", Via: "rec:follow"}, app.PostEvent{ID: posts[j], K: "open", Src: "mix", Via: "rec:follow"})
			}
			<-start
			errs[i] = testApp.RecordPostEvents(context.Background(), 0, in)
		})
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("reader %d: %v", i, err)
		}
	}
	for _, id := range posts {
		if n := dayOf(t, `SELECT ARRAY[views, opens] FROM post_stats_daily WHERE post_id = $1 AND day = current_date`, id); !slices.Equal(n, []int{people, people}) {
			t.Errorf("post %d: %v", id, n)
		}
	}
}

// The daily look for pictures nobody uses keeps those of posts, listings,
// homes and their plans, messages and pages, and any younger than a week;
// of the stores' videos, those of posts and those on the store's page (PF2).
func TestPostPicturesClean(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	ann, bob, carl := h.seller(t), h.seller(t), h.lister(t)
	token := func(url string) string { return url[strings.LastIndex(url, "/")+1:] }
	keep, gone := map[string]string{}, map[string]string{}

	in := h.listingIn(t, ann, "实木书桌")
	keep["listing"] = token(in.Photos[0].URL)
	l, err := testApp.CreateListing(ctx, ann, in, uniq("k"))
	noErr(t, err)
	st, err := testApp.StartListingDeal(ctx, bob, l.ID, app.DealIn{Body: "还在吗？", ClientID: "c1"})
	noErr(t, err)
	ph := upload(t, bob, marketPic(t))
	_, err = testApp.SendDealPhoto(ctx, bob, st.ID, app.DealPhotoIn{Photo: ph})
	noErr(t, err)
	keep["message"] = token(ph.URL)
	home := h.homeIn(t, carl)
	home.Plans = []app.PostPhoto{upload(t, carl, marketPic(t))}
	h.listHome(t, carl, home)
	keep["home"], keep["plan"] = token(home.Photos[2].URL), token(home.Plans[0].URL)
	cover := upload(t, ann, marketPic(t))
	_, err = testApp.SaveLook(ctx, ann, app.Look{Cover: &cover.URL})
	noErr(t, err)
	keep["cover"] = token(cover.URL)
	h.p.mode(t, "open", "")
	openCity(t, h.s, h.p)
	_, url := photoPost(t, bob, h.s, "晒一张 "+word(""))
	keep["post"] = token(url)
	gone["never used"] = token(upload(t, bob, marketPic(t)).URL)
	young := token(upload(t, bob, marketPic(t)).URL)

	video := func(purpose string) (id int64) {
		noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO store_media (branch_id, token, kind, mime, content, size, purpose, created_at)
			VALUES ($1, $2, 'video', 'video/mp4', 'x', 1, $3, now() - interval '8 days') RETURNING id`, h.s.branchID, uniq("v"), purpose).Scan(&id))
		return id
	}
	used, unused, page := video("post"), video("post"), video("carousel")
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET media = jsonb_build_array(jsonb_build_object('t', 'video', 'media', $2::bigint)) WHERE id = $1`,
		storePost(t, h.s, "一段视频 "+uniq("e")), used)
	noErr(t, err)

	_, err = testApp.DB.Exec(ctx, `UPDATE post_photos SET created_at = now() - interval '8 days' WHERE customer_id = ANY($1) AND token <> $2`, []int64{ann, bob, carl}, young)
	noErr(t, err)
	n, err := testApp.PostPicturesClean(ctx)
	noErr(t, err)
	if n < 2 {
		t.Errorf("deleted %d", n)
	}
	there := func(tok string) (ok bool) {
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_photos WHERE token = $1)`, tok).Scan(&ok))
		return ok
	}
	keep["of this week"] = young
	for what, tok := range keep {
		if !there(tok) {
			t.Errorf("the picture of the %s was deleted", what)
		}
	}
	for what, tok := range gone {
		if there(tok) {
			t.Errorf("the picture %s is still there", what)
		}
	}
	left := dayOf(t, `SELECT array_agg(array_position($1::bigint[], id) ORDER BY id)::int[] FROM store_media WHERE id = ANY($1)`, []int64{used, unused, page})
	if !slices.Equal(left, []int{1, 3}) {
		t.Errorf("videos left: %v", left)
	}
}

// busyCity is a city with a store, its neighbour (some 30 km off, in its
// circle) with another, and one 300 km off, with so many posts over the last
// days: stores' and customers' in turn, some at the very same time. ann's
// are among them, some waiting to be checked; carl's too, whom ann blocked.
type busyCity struct {
	home           int64
	ann, bob, carl int64
	s              *store
}

func newBusyCity(t *testing.T, posts int) *busyCity {
	t.Helper()
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.NewHeld, r.PostGapMinutes, r.BrandPostsDay = 0, 0, 100 })
	p := newPlace(t)
	b := &busyCity{s: newStore(t, false)}
	p.in(t, b.s, 0)
	p.mode(t, "open", "")
	openCity(t, b.s, p)
	b.home = plazaOf(t, b.s)
	near, away := p, p
	near.city, away.city = uniq("Near"), uniq("Away")
	s2, s3 := newStore(t, false), newStore(t, false)
	near.in(t, s2, 0.3)
	away.in(t, s3, 3)
	openCity(t, s2, near)
	openCity(t, s3, away)
	b.ann, b.bob, b.carl = eater(t, b.s), eater(t, b.s), eater(t, b.s)
	noErr(t, testApp.Block(ctx, b.ann, handleOf(t, b.carl), true))
	// they go with the test: hundreds of posts next to nobody read would move
	// where the tiers of a night start (TestHeatNight)
	t.Cleanup(func() {
		if _, err := testApp.DB.Exec(context.Background(), `DELETE FROM posts WHERE body LIKE '热闹 %'
			AND (branch_id = ANY($1) OR customer_id = ANY($2))`, []int64{b.s.branchID, s2.branchID, s3.branchID}, []int64{b.ann, b.bob, b.carl}); err != nil {
			t.Errorf("the busy city's posts: %v", err)
		}
	})
	_, err := testApp.DB.Exec(ctx, `INSERT INTO posts (author, customer_id, branch_id, brand_id, body, status, plaza, plaza_id, topic, lat, lng, publish_at, created_at,
			heat, heat_views, heat_q)
		SELECT CASE WHEN x.w = 0 THEN 'brand' ELSE 'customer' END, CASE x.w WHEN 1 THEN $1::bigint WHEN 2 THEN $2 WHEN 3 THEN $3 END,
			CASE WHEN x.w = 0 THEN b.id END, CASE WHEN x.w = 0 THEN (SELECT br.id FROM brands br WHERE br.branch_id = b.id AND br.is_main) END,
			'热闹 ' || g, CASE WHEN x.w = 1 AND g % 7 = 0 THEN 'pending' ELSE 'published' END, 'in', pc.id, CASE WHEN x.w > 0 AND g % 5 = 0 THEN 'show' ELSE '' END,
			b.lat + (g % 10) * 0.001, b.lng, x.at, x.at, g % 13, g % 90, 50 + (g * 37) % 150
		FROM generate_series(1, $4::int) g
			CROSS JOIN LATERAL (SELECT CASE WHEN g % 2 = 0 OR g % 31 < 8 THEN 0 ELSE 1 + g % 3 END AS w, now() - (g / 3) * interval '40 minutes' AS at) x
			JOIN branches b ON b.id = CASE WHEN g % 9 = 0 THEN $7::bigint WHEN g % 4 = 0 THEN $6 ELSE $5 END
			JOIN LATERAL (SELECT $8::bigint AS id WHERE b.id = $5 UNION ALL SELECT $9::bigint WHERE b.id = $6 UNION ALL SELECT $10::bigint WHERE b.id = $7) pc ON true`,
		b.ann, b.bob, b.carl, posts, b.s.branchID, s2.branchID, s3.branchID, b.home, plazaOf(t, s2), plazaOf(t, s3))
	noErr(t, err)
	return b
}

// "附近" read page after page from where the last ended has the same posts in
// the same order as the whole list cut into pages: signed in or not, under a
// topic, whatever the windows are, down to asking of all at once (PF3, PF5).
func TestPlazaNearPages(t *testing.T) {
	need(t)
	ctx := context.Background()
	b := newBusyCity(t, 330)
	read := func(v app.PostViewer, topic string, byOffset bool) (ids []int64, pages int) {
		t.Helper()
		cursor := ""
		for {
			q := app.PlazaQuery{Tab: "new", Topic: topic}
			if byOffset {
				q.Offset = len(ids)
			} else {
				q.Cursor = cursor
			}
			page, err := testApp.PlazaFeed(ctx, v, b.home, q)
			noErr(t, err)
			for _, p := range page.Posts {
				ids = append(ids, p.ID)
			}
			if pages++; !page.More || pages > 40 {
				return ids, pages
			}
			if cursor = page.Cursor; !byOffset && cursor == "" {
				t.Fatal("more, and no cursor")
			}
		}
	}
	for _, v := range []app.PostViewer{{}, {CustomerID: b.ann}, {CustomerID: b.bob}} {
		for _, topic := range []string{"", "show", "store"} {
			// the first page by offset is the cursor's: the old way begins at the second
			want, _ := read(v, topic, true)
			if topic == "" && len(want) < 200 {
				t.Fatalf("the city has %d posts for %d", len(want), v.CustomerID)
			}
			for _, w := range [][2]int{{600, 5}, {50, 100}, {37, 2}, {30, 0}} {
				back := app.SetPlazaWindowForTest(w[0], w[1])
				got, _ := read(v, topic, false)
				back()
				if !slices.Equal(got, want) {
					t.Errorf("reader %d topic %q windows %v: %d posts, want %d\n%v\n%v", v.CustomerID, topic, w, len(got), len(want), got, want)
				}
			}
		}
	}
	// a post that goes out while they read moves nothing they have yet to see
	first, err := testApp.PlazaFeed(ctx, app.PostViewer{CustomerID: b.bob}, b.home, app.PlazaQuery{Tab: "new"})
	noErr(t, err)
	fresh := storePost(t, b.s, "刚发的 "+uniq("e"))
	second, err := testApp.PlazaFeed(ctx, app.PostViewer{CustomerID: b.bob}, b.home, app.PlazaQuery{Tab: "new", Cursor: first.Cursor})
	noErr(t, err)
	for _, p := range second.Posts {
		if p.ID == fresh || slices.ContainsFunc(first.Posts, func(x app.FeedPost) bool { return x.ID == p.ID }) {
			t.Errorf("post %d again on the second page", p.ID)
		}
	}
	// what waits to be shown is asked for again: bob blocked its writer in between
	for _, bad := range []string{"x", "n1.2.3", "nzzzzzzzzzzzzz.1...", "n1.1.ssssss..", "n1.1.s.-1.", "n1.1.s.0.", strings.Repeat("n", 700)} {
		_, err := testApp.PlazaFeed(ctx, app.PostViewer{}, b.home, app.PlazaQuery{Tab: "new", Cursor: bad})
		wantCode(t, err, "VALIDATION")
	}
}

// "推荐" finds the same posts, in the same order, in the windows of the newest
// and the lists made with the heat as when it asked of all there are, also
// for a reader who has seen most of them (PF3, PF4).
func TestRecoFoundByWindows(t *testing.T) {
	need(t)
	ctx := context.Background()
	b := newBusyCity(t, 900)
	recoRulesAs(t, `{"take":{"city":60,"good":40}}`)
	check := func(what string) {
		t.Helper()
		for _, v := range []app.PostViewer{{}, {CustomerID: b.ann}, {CustomerID: b.bob}} {
			for _, q := range []app.PlazaQuery{{}, {Topic: "show"}, {Q: "热闹 1"}} {
				back := app.SetPlazaWindowForTest(600, 0)
				want, wantMore, err := testApp.RecoFoundForTest(ctx, v, b.home, q)
				back()
				noErr(t, err)
				if len(want) < 3 && q == (app.PlazaQuery{}) {
					t.Fatalf("%s: found %d for %d", what, len(want), v.CustomerID)
				}
				for _, w := range [][2]int{{600, 5}, {45, 100}, {45, 3}} {
					back := app.SetPlazaWindowForTest(w[0], w[1])
					got, more, err := testApp.RecoFoundForTest(ctx, v, b.home, q)
					back()
					noErr(t, err)
					if !slices.Equal(got, want) || more != wantMore {
						i := 0
						for i < min(len(got), len(want)) && got[i] == want[i] {
							i++
						}
						t.Errorf("%s: reader %d %+v windows %v: %d found, more %v; want %d, %v; from the %d-th on %v, want %v", what, v.CustomerID, q, w,
							len(got), more, len(want), wantMore, i, got[i:min(i+3, len(got))], want[i:min(i+3, len(want))])
					}
				}
			}
		}
	}
	check("before the lists were made")
	noErr(t, testApp.MakePlazaPicksForTest(ctx))
	check("with the lists")
	// bob saw all but every ninth of them
	_, err := testApp.DB.Exec(ctx, `INSERT INTO post_seen (post_id, kind, who, day) SELECT id, 'open', 'c:' || $2::bigint::text, current_date FROM posts
		WHERE plaza_id = $1 AND body LIKE '热闹 %' AND id % 9 <> 0`, b.home, b.bob)
	noErr(t, err)
	check("most of them seen")
}

// "推荐" finds the same posts in the same places and order asking of the
// heads of all its places at once as asking each place of all there are: of
// the city, hot from afar, of the country and the world, on trial, of the
// followed, like what the reader liked; also where a head is too short for
// a reader who has seen or blocked most of it (PF13).
func TestRecoFoundTogether(t *testing.T) {
	need(t)
	ctx := context.Background()
	b := newBusyCity(t, 700)
	recoRulesAs(t, `{"take":{"city":60,"good":40,"hot":20,"country":25,"world":15,"trial":10}}`)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := testApp.DB.Exec(ctx, sql, args...)
		noErr(t, err)
	}
	// a city of another country, whose posts a reader of Chinese may read
	far, fs := newPlace(t), newStore(t, false)
	far.in(t, fs, 0)
	far.mode(t, "open", "")
	openCity(t, fs, far)
	t.Cleanup(func() {
		if _, err := testApp.DB.Exec(context.Background(), `DELETE FROM posts WHERE branch_id = $1 AND body LIKE '热闹 %'`, fs.branchID); err != nil {
			t.Error(err)
		}
	})
	exec(`INSERT INTO posts (author, branch_id, brand_id, body, status, plaza, plaza_id, lat, lng, lang, publish_at, created_at, heat, heat_views, heat_q, travel, reach_km)
		SELECT 'brand', b.id, br.id, '热闹 外国 ' || g, 'published', 'in', $2, b.lat, b.lng, CASE WHEN g % 5 = 0 THEN 'fr' ELSE 'zh' END,
			now() - g * interval '3 hours', now() - g * interval '3 hours', g % 11, 20 + (g * 13) % 60, 80 + (g * 41) % 160,
			CASE WHEN g % 3 = 0 THEN 'country' ELSE 'any' END, CASE WHEN g % 10 = 0 THEN 20000 ELSE 0 END
		FROM generate_series(1, 120) g, branches b JOIN brands br ON br.branch_id = b.id AND br.is_main WHERE b.id = $1`, fs.branchID, plazaOf(t, fs))
	// in the country's cities: some hot, some that may travel, some on trial
	exec(`UPDATE posts p SET lang = 'zh', travel = (ARRAY['local', 'country', 'any'])[1 + x.k % 3], reach_km = CASE x.k % 8 WHEN 0 THEN 400 WHEN 1 THEN 60 ELSE 0 END,
			heat_views = CASE WHEN x.k % 4 = 0 THEN x.k % 25 ELSE p.heat_views END, publish_at = CASE WHEN x.k % 4 = 0 THEN now() - (x.k % 40) * interval '1 hour' ELSE p.publish_at END
		FROM (SELECT o.id, substring(o.body FROM '[0-9]+')::int / 9 AS k FROM posts o JOIN plazas z ON z.id = o.plaza_id
			WHERE o.body LIKE '热闹 %' AND z.country_code = (SELECT country_code FROM plazas WHERE id = $1)) x WHERE p.id = x.id`, b.home)
	// bob follows a store and carl, and liked what others who liked posts of
	// every place liked
	_, err := testApp.FollowStore(ctx, b.bob, b.s.slug, "post", true)
	noErr(t, err)
	_, err = testApp.FollowPerson(ctx, b.bob, handleOf(t, b.carl), "post", true)
	noErr(t, err)
	exec(`WITH mine AS (INSERT INTO customer_recent_acts (customer_id, post_id, act) SELECT $1, max(id), 'like' FROM posts WHERE plaza_id = $2 AND status = 'published' RETURNING post_id)
		INSERT INTO post_similar (post_id, other_id, sim, common) SELECT m.post_id, p.id, 0.1 + (p.id % 7) * 0.05, 3 FROM mine m, posts p
		WHERE p.body LIKE '热闹 %' AND p.id % 13 = 0 AND p.id <> m.post_id AND p.status = 'published' AND p.publish_at > now() - interval '20 days'`, b.bob, b.home)
	compare := func(what string, want []string, wantMore bool, got []string, more bool) {
		t.Helper()
		if slices.Equal(got, want) && more == wantMore {
			return
		}
		i := 0
		for i < min(len(got), len(want)) && got[i] == want[i] {
			i++
		}
		t.Errorf("%s: %d found, more %v; want %d, %v; from the %d-th on %v, want %v", what, len(got), more, len(want), wantMore, i, got[i:min(i+3, len(got))], want[i:min(i+3, len(want))])
	}
	check := func(what string, lists, every bool) {
		t.Helper()
		for _, v := range []app.PostViewer{{}, {CustomerID: b.ann}, {CustomerID: b.bob}} {
			for _, q := range []app.PlazaQuery{{Lang: "zh"}, {Lang: "zh", Topic: "show"}, {Lang: "zh", Q: "热闹 1"}} {
				back := app.SetRecoTogetherForTest(0, false)
				want, wantMore, err := testApp.RecoFoundForTest(ctx, v, b.home, q)
				back()
				noErr(t, err)
				if every && v.CustomerID == b.bob && q.Topic+q.Q == "" {
					for _, src := range []string{"city", "hot", "country", "world", "trial", "follow"} {
						if !slices.ContainsFunc(want, func(s string) bool { return strings.HasPrefix(s, src+" ") }) {
							t.Errorf("%s: nothing found of %q", what, src)
						}
					}
					if !slices.ContainsFunc(want, func(s string) bool { return strings.HasSuffix(s, "alike") }) {
						t.Errorf("%s: nothing found like what the reader liked", what)
					}
				}
				for _, lead := range []int{600, 40, 7} {
					back := app.SetRecoTogetherForTest(lead, lists)
					got, more, err := testApp.RecoFoundForTest(ctx, v, b.home, q)
					back()
					noErr(t, err)
					compare(fmt.Sprintf("%s: reader %d %+v, %d of each", what, v.CustomerID, q, lead), want, wantMore, got, more)
				}
			}
		}
	}
	check("without the lists", false, true)
	noErr(t, testApp.MakePlazaPicksForTest(ctx))
	check("with the lists", true, true)
	// bob saw all but every ninth of them
	exec(`INSERT INTO post_seen (post_id, kind, who, day) SELECT id, 'open', 'c:' || $1::bigint::text, current_date FROM posts WHERE body LIKE '热闹 %' AND id % 9 <> 0
		ON CONFLICT DO NOTHING`, b.bob)
	check("most of them seen", true, false)
	// none is taken from afar, nothing is found by its heat
	recoRulesAs(t, `{"take":{"city":60,"good":0,"hot":0,"country":25,"world":0,"trial":10}}`)
	check("some places closed", true, false)
}

// "更多推荐" under a post is the same list by the windows of the newest as
// asked of all there are (PF3).
func TestPostMoreByWindows(t *testing.T) {
	need(t)
	ctx := context.Background()
	b := newBusyCity(t, 420)
	base := storePost(t, b.s, "看看这一条 "+uniq("m"))
	list := func(v app.PostViewer) (out []int64) {
		for off := 0; ; off = len(out) {
			page, err := testApp.PostMore(ctx, v, base, off, 0, nil)
			noErr(t, err)
			for _, p := range page.Posts {
				out = append(out, p.ID)
			}
			if !page.More {
				return out
			}
		}
	}
	for _, v := range []app.PostViewer{{}, {CustomerID: b.ann}, {CustomerID: b.bob}} {
		back := app.SetPlazaWindowForTest(600, 0)
		want := list(v)
		back()
		if len(want) == 0 {
			t.Fatalf("nothing more for %d", v.CustomerID)
		}
		for _, w := range [][2]int{{600, 5}, {45, 100}, {45, 3}} {
			back := app.SetPlazaWindowForTest(w[0], w[1])
			got := list(v)
			back()
			if !slices.Equal(got, want) {
				t.Errorf("reader %d windows %v: %v, want %v", v.CustomerID, w, got, want)
			}
		}
	}
}

// Which cities' posts may lie in a circle is told by the box around each
// city's posts, which the table of posts keeps itself: it grows with a post
// further out, and with one moved there (PF3).
func TestPlazaSpans(t *testing.T) {
	need(t)
	ctx := context.Background()
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	p.mode(t, "open", "")
	openCity(t, s, p)
	home := plazaOf(t, s)
	span := func() (b [4]float64) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT lat_min, lat_max, lng_min, lng_max FROM plaza_spans WHERE plaza_id=$1`, home).Scan(&b[0], &b[1], &b[2], &b[3]))
		return b
	}
	id := storePost(t, s, "第一条 "+uniq("s"))
	var lat, lng float64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT lat, lng FROM posts WHERE id=$1`, id).Scan(&lat, &lng))
	if got := span(); got != [4]float64{lat, lat, lng, lng} {
		t.Fatalf("the box of one post at %v, %v: %v", lat, lng, got)
	}
	// (not tamper: that keeps the table's own rules from running)
	move := func(north, west float64) {
		_, err := testApp.DB.Exec(ctx, `UPDATE posts SET lat = lat + $2, lng = lng - $3 WHERE id=$1`, id, north, west)
		noErr(t, err)
	}
	move(1, 2)
	if got := span(); got != [4]float64{lat, lat + 1, lng - 2, lng} {
		t.Errorf("the box after the post moved from %v, %v: %v", lat, lng, got)
	}
	move(-1, -2)
	if got := span(); got != [4]float64{lat, lat + 1, lng - 2, lng} {
		t.Errorf("the box after it moved back: %v", got)
	}
}

// The heat worked out again of the posts something happened to alone comes
// to what working out every post does (PF6): whatever a heat is made of
// marks its post, in the same moment, and a run takes the marks.
func TestPostHeatDirty(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	posts := make([]int64, 4)
	for i := range posts {
		sp, err := customerPost(t, writer, s, "动静 "+word("h"))
		noErr(t, err)
		posts[i] = sp.ID
	}
	old := posts[3] // past its trial: that it is met does not mark it
	tamper(t, `UPDATE posts SET trial_seen = 0 WHERE id = $1`, old)
	runHeat(t)
	marked := func() []int64 {
		t.Helper()
		rows, err := testApp.DB.Query(ctx, `SELECT DISTINCT post_id FROM post_dirty WHERE post_id = ANY($1) ORDER BY 1`, posts)
		noErr(t, err)
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		noErr(t, err)
		return ids
	}
	state := func() string {
		t.Helper()
		var out string
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT string_agg(concat_ws(' ', id, heat, heat_tier, heat_base, heat_q, heat_people, heat_views, reach_km, reach_tier, reach_wait), E'\n' ORDER BY id)
			FROM posts WHERE id = ANY($1)`, posts).Scan(&out))
		return out
	}
	if got := marked(); len(got) != 0 {
		t.Fatalf("after a full run %v are still marked", got)
	}
	who := crowd(t, 30, false)
	post := posts[1]
	exec := func(sql string, args ...any) error {
		_, err := testApp.DB.Exec(ctx, sql, args...)
		return err
	}
	event := func(kind string, id int64) func() error {
		return func() error {
			return testApp.RecordPostEvents(ctx, who[0], app.PostEventsIn{Events: []app.PostEvent{{ID: id, K: kind, Src: "plaza"}}})
		}
	}
	var comment int64
	for _, x := range []struct {
		what  string
		do    func() error
		marks int64
	}{
		{"a new post is met", event("view", post), post},
		{"an old one is met", event("view", old), 0},
		{"opened", event("open", post), post},
		{"opened by the same again", event("open", post), 0},
		{"read", event("read", old), old},
		{"passed on", event("share", post), post},
		{"liked", func() error { _, err := testApp.LikePost(ctx, who[1], post, true); return err }, post},
		{"liked again", func() error { _, err := testApp.LikePost(ctx, who[1], post, true); return err }, 0},
		{"no longer liked", func() error { _, err := testApp.LikePost(ctx, who[1], post, false); return err }, post},
		{"kept", func() error { _, err := testApp.SavePost(ctx, who[2], post, true); return err }, post},
		{"no longer kept", func() error { _, err := testApp.SavePost(ctx, who[2], post, false); return err }, post},
		{"a comment", func() error {
			return testApp.DB.QueryRow(ctx, `INSERT INTO post_comments (post_id, author, customer_id, body, status) VALUES ($1, 'customer', $2, '味道很不错啊', 'published') RETURNING id`,
				post, who[3]).Scan(&comment)
		}, post},
		{"taken down", func() error { return exec(`UPDATE post_comments SET status = 'removed' WHERE id = $1`, comment) }, post},
		{"put back", func() error { return exec(`UPDATE post_comments SET status = 'published' WHERE id = $1`, comment) }, post},
		{"folded by the store", func() error { return exec(`UPDATE post_comments SET store_folded_at = now() WHERE id = $1`, comment) }, post},
		{"written as it was", func() error { return exec(`UPDATE post_comments SET status = status WHERE id = $1`, comment) }, 0},
		{"its writer followed from it", func() error {
			return exec(`INSERT INTO customer_follows (follower_id, target_id, src_post_id) VALUES ($1, $2, $3)`, who[4], writer, post)
		}, post},
		{"followed from their page", func() error {
			return exec(`INSERT INTO customer_follows (follower_id, target_id) VALUES ($1, $2)`, who[5], writer)
		}, 0},
		{"no longer followed", func() error { return exec(`DELETE FROM customer_follows WHERE target_id = $1`, writer) }, post},
		{"not for me", func() error { return testApp.PostFeedback(ctx, who[6], post, "post", 0, true) }, post},
		{"for me after all", func() error { return testApp.PostFeedback(ctx, who[6], post, "post", 0, false) }, post},
		{"reported", func() error {
			return testApp.Report(ctx, app.Reporter{CustomerID: who[7]}, app.ReportIn{Kind: "post", ID: post, Reason: "spam"})
		}, post},
		{"the report decided", func() error {
			return exec(`UPDATE content_reports SET outcome = 'kept' WHERE target_kind = 'post' AND target_id = $1`, post)
		}, post},
		{"written over", func() error { return exec(`UPDATE posts SET body = body || '。' WHERE id = $1`, post) }, post},
		{"out of the plaza", func() error { return exec(`UPDATE posts SET plaza = 'out' WHERE id = $1`, post) }, post},
		{"in it again", func() error { return exec(`UPDATE posts SET plaza = 'in' WHERE id = $1`, post) }, post},
	} {
		if err := x.do(); err != nil {
			t.Fatalf("%s: %v", x.what, err)
		}
		if got := marked(); x.marks == 0 && len(got) != 0 || x.marks != 0 && !slices.Equal(got, []int64{x.marks}) {
			t.Errorf("%s: marks %v, want %d", x.what, got, x.marks)
		}
		_, err := testApp.HeatOfDirtyForTest(ctx)
		noErr(t, err)
		if got := marked(); len(got) != 0 {
			t.Fatalf("%s: a run left the marks %v", x.what, got)
		}
		part := state()
		runHeat(t)
		// (who only met an old one is counted by the hour's full run)
		if full := state(); part != full && x.marks != 0 {
			t.Errorf("%s: worked out by the marks\n%s\nand all of them\n%s", x.what, part, full)
		}
	}
	// many like one, keep it and pass it on: it is hot, and read further at once
	for _, id := range who[8:] {
		_, err := testApp.LikePost(ctx, id, posts[0], true)
		noErr(t, err)
		_, err = testApp.SavePost(ctx, id, posts[0], true)
		noErr(t, err)
		metVia(t, id, "", 0, "share", "plaza", "", posts[0])
	}
	quiet := func() (h int) {
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT heat FROM posts WHERE id = $1`, posts[2]).Scan(&h))
		return h
	}
	tamper(t, `UPDATE posts SET heat = 7 WHERE id = $1`, posts[2]) // one nothing happened to: left as it is
	n, err := testApp.HeatOfDirtyForTest(ctx)
	noErr(t, err)
	if got := reachNow(t, posts[0]); n == 0 || got.heat == 0 || got.km == 0 {
		t.Errorf("%d changed; the one many liked: %+v", n, got)
	}
	if h := quiet(); h != 7 {
		t.Errorf("the post nothing happened to was worked out: %d", h)
	}
	// the worker's turns: all of them at the start, then the marked ones,
	// and all again once the rules changed
	turn := testApp.HeatRoundsForTest()
	for i, want := range []int{0, 7, 0} {
		if i == 2 {
			heatRules(t, func(r *app.HeatRules) { r.HalfHours++ })
		}
		_, err := turn(ctx)
		noErr(t, err)
		if h := quiet(); h != want {
			t.Errorf("turn %d of the worker: a heat of %d, want %d", i+1, h, want)
		}
		tamper(t, `UPDATE posts SET heat = 7 WHERE id = $1`, posts[2])
	}
}
