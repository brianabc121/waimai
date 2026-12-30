package app_test

import (
	"context"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"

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
