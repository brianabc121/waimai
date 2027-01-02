package app_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// How far a hot post is read (docs/PLAZA_HEAT_DESIGN.md §6–§10, §12.6, as
// docs/PLAZA_RECO_DESIGN.md §7.4 has it now). These tests go by a table
// with heats and kilometres set by hand (RC22: 100 km further from a heat
// of 100, 300 from 300, 1000 from 1000 after a look) and a comment worth 20
// points, so 6 people are the first tier (120), 16 the second (320) and 51
// the third (1020); nobody is marked as having met the posts, so their
// quality is 1 and their heat their points. A degree of latitude is 111.32
// km, so the cities 1.35°, 3.15° and 9.5° north of home are 150, 351 and
// 1058 km off: with their own 100 km, in reach of the tiers' 100, 300 and
// 1000 km. The table the platform starts with (周边 · 全国 · 各地, worked
// out every night) is TestReachScopes'.

// reachOn sets that table, makes a comment worth 20 and lets the tests'
// writers post freely.
func reachOn(t *testing.T, mod func(*app.HeatRules)) app.HeatRules {
	t.Helper()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	return heatRules(t, func(r *app.HeatRules) {
		r.Points["comment"] = 20
		r.Tiers = fixedTiers()
		if mod != nil {
			mod(r)
		}
	})
}

// reachCity opens another city dLat degrees north of p, in country cc, with one store.
func reachCity(t *testing.T, p plazaPlace, cc string, dLat float64) (int64, *store) {
	t.Helper()
	q := p
	q.cc, q.city = cc, uniq("City")
	st := newStore(t, false)
	q.in(t, st, dLat)
	if cc != p.cc {
		q.mode(t, "open", "")
	}
	openCity(t, st, q)
	return plazaOf(t, st), st
}

// otherCountry is another of the tests' fake countries, one with no store
// near p: a city an earlier test left there reads p's hot posts as well once
// the border is open, and was counted (TestReachBorders: 3 cities for 2).
func otherCountry(t *testing.T, p plazaPlace) string {
	t.Helper()
	next := func(n int) string { return "X" + string('A'+(p.cc[1]-'A'+byte(n))%26) }
	for n := 1; n < 26; n++ {
		if cc := next(n); app.CurrencyOf(cc) == "" && !p.storesNear(t, cc) { // not XK, a real country
			return cc
		}
	}
	return next(1)
}

func runHeat(t *testing.T) {
	t.Helper()
	_, err := testApp.RunPostHeat(context.Background())
	noErr(t, err)
}

type reachRow struct {
	heat, tier, km, okKm, setKm int
	mode, wait                  string
	until                       *time.Time
}

// reachOf works the heat out and reads how far the post is read.
func reachOf(t *testing.T, postID int64) reachRow {
	t.Helper()
	runHeat(t)
	return reachNow(t, postID)
}

func reachNow(t *testing.T, postID int64) reachRow {
	t.Helper()
	var r reachRow
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT heat, heat_tier, reach_km, reach_ok_km, reach_set_km, reach_mode, reach_wait, reach_until
		FROM posts WHERE id=$1`, postID).Scan(&r.heat, &r.tier, &r.km, &r.okKm, &r.setKm, &r.mode, &r.wait, &r.until))
	return r
}

// plazaPosts reads a city's list (every page of a tab) as someone not signed in.
func plazaPosts(t *testing.T, plazaID int64, tab string) ([]app.FeedPost, map[int64]app.FeedPost) {
	t.Helper()
	return plazaPostsIn(t, plazaID, tab, "")
}

// plazaPostsIn is plazaPosts as someone whose pages are in a language: what
// comes from abroad is shown to those who read it (RC16). "推荐" (rec) is
// read ten at a time from its pool; the other tabs page by page.
func plazaPostsIn(t *testing.T, plazaID int64, tab, lang string) ([]app.FeedPost, map[int64]app.FeedPost) {
	t.Helper()
	return plazaPostsAs(t, app.PostViewer{}, plazaID, app.PlazaQuery{Tab: tab, Lang: lang})
}

// plazaPostsAs reads all of a list as a reader.
func plazaPostsAs(t *testing.T, v app.PostViewer, plazaID int64, q app.PlazaQuery) ([]app.FeedPost, map[int64]app.FeedPost) {
	t.Helper()
	var all []app.FeedPost
	byID := map[int64]app.FeedPost{}
	for turn := 0; ; turn++ {
		if turn > 200 {
			t.Fatalf("the list of %d never ends", plazaID)
		}
		page, err := testApp.PlazaFeed(context.Background(), v, plazaID, q)
		noErr(t, err)
		for _, p := range page.Posts {
			if _, twice := byID[p.ID]; twice {
				t.Fatalf("post %d is in the list of %d twice", p.ID, plazaID)
			}
			all = append(all, p)
			byID[p.ID] = p
		}
		q.Offset += len(page.Posts)
		q.Cursor = page.Cursor
		if !page.More || len(page.Posts) == 0 {
			return all, byID
		}
	}
}

// recoRead reads all of a city's "推荐" as a reader, ten at a time, and
// where in it the city's own posts ran out (the page's LocalEnd), -1 when
// no page says so.
func recoRead(t *testing.T, v app.PostViewer, plazaID int64, q app.PlazaQuery) ([]app.FeedPost, int) {
	t.Helper()
	q.Tab = "rec"
	var all []app.FeedPost
	seen := map[int64]bool{}
	end := -1
	for turn := 0; ; turn++ {
		if turn > 200 {
			t.Fatalf("推荐 of %d never ends", plazaID)
		}
		page, err := testApp.PlazaFeed(context.Background(), v, plazaID, q)
		noErr(t, err)
		if len(page.Posts) > 10 {
			t.Fatalf("推荐 of %d: %d at a time", plazaID, len(page.Posts))
		}
		if page.LocalEnd != nil {
			if end >= 0 {
				t.Fatalf("推荐 of %d says twice where the city's own end: %d, %d", plazaID, end, len(all)+*page.LocalEnd)
			}
			end = len(all) + *page.LocalEnd
		}
		for _, p := range page.Posts {
			if seen[p.ID] {
				t.Fatalf("post %d is in 推荐 of %d twice", p.ID, plazaID)
			}
			seen[p.ID] = true
			all = append(all, p)
		}
		q.Cursor = page.Cursor
		if !page.More || len(page.Posts) == 0 {
			return all, end
		}
	}
}

func heatLogs(t *testing.T, postID int64) []string {
	t.Helper()
	d, err := testApp.HeatPostOf(context.Background(), postID)
	noErr(t, err)
	var out []string
	for i := len(d.Log) - 1; i >= 0; i-- {
		out = append(out, d.Log[i].What)
	}
	return out
}

func heatTold(t *testing.T, customerID int64, key string) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key LIKE $2`, customerID, key).Scan(&n))
	return n
}

// A post goes as far as the tier its heat reached: the cities whose circle
// it is no further past than the tier's km read it, marked, in its country
// only; the writer is told once for each step; the last tier waits for the
// platform, and goes out when the platform lets it.
func TestReachTiers(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	near, _ := reachCity(t, p, p.cc, 1.35)
	mid, _ := reachCity(t, p, p.cc, 3.15)
	farAway, _ := reachCity(t, p, p.cc, 9.5)
	abroad, _ := reachCity(t, p, otherCountry(t, p), -1.35)
	post, err := customerPost(t, writer, s, "排队三小时的烧鹅 "+word("r"))
	noErr(t, err)
	id := post.ID
	fans := crowd(t, 51, false)
	reads := func(plazaID int64) (app.FeedPost, bool) {
		t.Helper()
		_, byID := plazaPosts(t, plazaID, "rec")
		f, ok := byID[id]
		return f, ok
	}
	wantReads := func(step string, want map[int64]bool) {
		t.Helper()
		for plaza, yes := range want {
			if _, ok := reads(plaza); ok != yes {
				t.Fatalf("%s: city %d reads it: %v, want %v", step, plaza, ok, yes)
			}
		}
	}

	// cold: at home only
	if r := reachOf(t, id); r.km != 0 || r.tier != 0 {
		t.Fatalf("a cold post: %+v", r)
	}
	wantReads("cold", map[int64]bool{home: true, near: false, mid: false, farAway: false, abroad: false})

	// 6 comments: 120, the first tier, 100 km further
	did(t, "comment", id, fans[:6])
	if r := reachOf(t, id); r.heat != 120 || r.tier != 1 || r.km != 100 || r.wait != "" {
		t.Fatalf("the first tier: %+v", r)
	}
	wantReads("the first tier", map[int64]bool{home: true, near: true, mid: false, farAway: false, abroad: false})
	f, _ := reads(near)
	// from afar with nothing that says it is hot (the reader is not to
	// notice: brian 2026-12-27), and at 150 km not where from (postPlaceKm)
	if !f.Far || f.Hot != "" || f.Heat != 0 || f.Km != nil || f.City != "" || f.Area != "" {
		t.Fatalf("its card 150 km away: far %v hot %q heat %d km %v city %q area %q", f.Far, f.Hot, f.Heat, f.Km, f.City, f.Area)
	}
	if f, _ := reads(home); f.Far || f.Hot != "" || f.Heat != 0 {
		t.Fatalf("its card at home: %+v", f)
	}
	// not again under "更远的动态" where it is in the list already; still there where it is not
	// every page of it: the fake countries are shared, and a city another
	// test left nearer by fills the first page (seen in CI, 2026-12-26)
	in := func(plazaID int64) bool {
		t.Helper()
		for off := 0; ; {
			page, err := testApp.PlazaFeed(ctx, app.PostViewer{}, plazaID, app.PlazaQuery{Tab: "new", Far: true, Offset: off})
			noErr(t, err)
			for _, x := range page.Posts {
				if x.ID == id {
					return true
				}
			}
			off += len(page.Posts)
			if !page.More || len(page.Posts) == 0 {
				return false
			}
		}
	}
	if in(near) || !in(mid) {
		t.Fatalf("更远的动态: near %v, mid %v", in(near), in(mid))
	}
	// opened from that city it is from afar, with nothing saying it is hot
	// (at 150 km not where from, postPlaceKm); opened by itself it is not
	d, err := testApp.PostDetailIn(ctx, app.PostViewer{}, id, near, nil)
	noErr(t, err)
	if !d.Far || d.Hot != "" || d.Km != nil || d.City != "" || d.Area != "" || d.Heat != 0 {
		t.Fatalf("opened 150 km away: far %v hot %q km %v city %q area %q heat %d", d.Far, d.Hot, d.Km, d.City, d.Area, d.Heat)
	}
	// opened by a reader 67 km south of that city's middle, 83 km from the
	// post: with its city and how far
	if d, err := testApp.PostDetailIn(ctx, app.PostViewer{}, id, near, &app.LatLng{p.lat + 0.75, p.lng}); err != nil || !d.Far ||
		d.Km == nil || *d.Km < 79 || *d.Km > 87 || d.City == "" {
		t.Fatalf("opened 83 km away: %v far %v km %v city %q", err, d.Far, d.Km, d.City)
	}
	for _, from := range []int64{0, home, mid, abroad} {
		if d, err := testApp.PostDetailIn(ctx, app.PostViewer{}, id, from, nil); err != nil || d.Far || d.Hot != "" {
			t.Fatalf("opened from city %d: %+v %v", from, d, err)
		}
	}
	// the writer is told once
	runHeat(t)
	if n := heatTold(t, writer, "community.heat_up%"); n != 1 {
		t.Fatalf("told %d times of the first tier", n)
	}
	mine, err := testApp.MyHeatOf(ctx, writer)
	noErr(t, err)
	if !mine.FarOK || len(mine.Posts) != 1 || mine.Posts[0].Tier != 1 || mine.Posts[0].Next != 180 || mine.Posts[0].CityN < 1 ||
		len(mine.Posts[0].Cities) < 1 || mine.Posts[0].Home == "" || mine.Posts[0].Stay != "" {
		t.Fatalf("社区记录: %+v", mine)
	}

	// 16 comments: 320, the second tier, 300 km
	did(t, "comment", id, fans[6:16])
	if r := reachOf(t, id); r.heat != 320 || r.tier != 2 || r.km != 300 {
		t.Fatalf("the second tier: %+v", r)
	}
	wantReads("the second tier", map[int64]bool{near: true, mid: true, farAway: false, abroad: false})
	if n := heatTold(t, writer, "community.heat_up%"); n != 2 {
		t.Fatalf("told %d times after the second tier", n)
	}

	// 51 comments: 1020, the third tier asks for a look: it waits where it is
	did(t, "comment", id, fans[16:])
	if r := reachOf(t, id); r.heat != 1020 || r.tier != 3 || r.km != 300 || r.wait != "review" {
		t.Fatalf("the third tier waiting: %+v", r)
	}
	wantReads("waiting", map[int64]bool{mid: true, farAway: false})
	list, err := testApp.HeatPosts(ctx, app.HeatPostQuery{Country: p.cc, State: "wait"})
	noErr(t, err)
	// (the tests' countries are few: another test's post may wait there too)
	row := func(list *app.HeatPostList) *app.HeatPostRow {
		for i := range list.Posts {
			if list.Posts[i].ID == id {
				return &list.Posts[i]
			}
		}
		return nil
	}
	if r := row(list); list.Waiting < 1 || r == nil || r.Wait != "review" || r.ReachTier != 2 || r.Cities < 2 {
		t.Fatalf("等放行: waiting %d, %+v", list.Waiting, list.Posts)
	}
	for _, r := range list.Posts {
		if r.Wait != "review" && r.Wait != "new" && r.Wait != "suspect" {
			t.Fatalf("等放行 lists a post that does not wait: %+v", r)
		}
	}
	// nothing to let through on a post that does not wait
	cold, err := customerPost(t, writer, s, "普通的一天 "+word("c"))
	noErr(t, err)
	admin := adminActor(t)
	wantCode(t, testApp.SetPostReach(ctx, admin, cold.ID, app.ReachIn{Do: "pass"}), "HEAT_NOT_WAITING")
	wantCode(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "dance"}), "VALIDATION")
	// 放行: 1000 km at once, without waiting for the worker
	noErr(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "pass"}))
	if r := reachNow(t, id); r.km != 1000 || r.wait != "" || r.okKm != 1000 || r.mode != "auto" {
		t.Fatalf("let through: %+v", r)
	}
	wantReads("let through", map[int64]bool{near: true, mid: true, farAway: true, abroad: false})
	if n := heatTold(t, writer, "community.heat_up%"); n != 3 {
		t.Fatalf("told %d times after the third tier", n)
	}
	got := heatLogs(t, id)
	want := []string{"up", "up", "up", "pass", "out"}
	if len(got) != len(want) {
		t.Fatalf("the log: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("the log: %v, want %v", got, want)
		}
	}
	dd, err := testApp.HeatPostOf(ctx, id)
	noErr(t, err)
	// its own city first, then those that read it from afar, the nearest
	// first (other tests' cities of the country may be among them)
	now := map[int64]bool{}
	for _, c := range dd.CityList {
		now[c.ID] = c.Now
	}
	if dd.ReachKm != 1000 || dd.ReachTier != 3 || dd.Cities < 3 || !dd.CityList[0].Home || dd.CityList[0].ID != home ||
		dd.CityList[1].ID != near || dd.CityList[1].Km < 149 || dd.CityList[1].Km > 152 || !now[near] || !now[mid] || !now[farAway] || now[abroad] || !dd.FarOK {
		t.Fatalf("明细: reach %d tier %d cities %d %+v", dd.ReachKm, dd.ReachTier, dd.Cities, dd.CityList)
	}

	// "热门": the hottest of what a city reads, with their number
	hot, byID := plazaPosts(t, farAway, "hot")
	if len(hot) == 0 || hot[0].ID != id || byID[id].Hot != "hot" || byID[id].Heat != 1020 || !byID[id].Far {
		t.Fatalf("热门 1058 km away: %+v", hot)
	}
	if _, byID := plazaPosts(t, home, "hot"); byID[id].Hot != "hot" || byID[id].Far || byID[cold.ID].ID != 0 {
		t.Fatalf("热门 at home: %+v", byID)
	}
	page, err := testApp.PlazaFeed(ctx, app.PostViewer{}, home, app.PlazaQuery{})
	noErr(t, err)
	if !page.HotTab {
		t.Fatal("the plaza does not say it has 热门")
	}

	// the tab taken away: the plaza says so, and "热门" lists nothing
	reachOn(t, func(r *app.HeatRules) { r.HotTab = false })
	page, err = testApp.PlazaFeed(ctx, app.PostViewer{}, home, app.PlazaQuery{Tab: "hot"})
	noErr(t, err)
	if page.HotTab || len(page.Posts) != 0 {
		t.Fatalf("热门 with the tab taken away: %+v", page)
	}
	// the rules saved again: what the platform let through still is
	reachOn(t, nil)
	if r := reachOf(t, id); r.km != 1000 {
		t.Fatalf("the rules saved again: %+v", r)
	}
	// and no new message for a reach the writer knows of
	if n := heatTold(t, writer, "community.heat_up%"); n != 3 {
		t.Fatalf("told %d times in the end", n)
	}
}

// A post whose heat falls below its tier keeps its reach for six hours; one
// that is no longer in the plaza loses it at once. Out for 30 days it goes
// on for as long as it has a heat (§7.3).
func TestReachFalls(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	near, _ := reachCity(t, p, p.cc, 1.35)
	post, err := customerPost(t, writer, s, "新开的肠粉店 "+word("f"))
	noErr(t, err)
	id := post.ID
	fans := crowd(t, 6, false)
	did(t, "comment", id, fans)
	if r := reachOf(t, id); r.km != 100 {
		t.Fatalf("the first tier: %+v", r)
	}
	reads := func() bool {
		t.Helper()
		_, byID := plazaPosts(t, near, "rec")
		return byID[id].ID != 0
	}
	// three comments taken away: 60, below the tier; the reach stays
	_, err = testApp.DB.Exec(ctx, `UPDATE post_comments SET status='removed' WHERE post_id=$1 AND customer_id = ANY($2)`, id, fans[:3])
	noErr(t, err)
	if r := reachOf(t, id); r.heat != 60 || r.tier != 0 || r.km != 100 || !reads() {
		t.Fatalf("just fallen: %+v", r)
	}
	var low *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT heat_low_at FROM posts WHERE id=$1`, id).Scan(&low))
	if low == nil {
		t.Fatal("when it fell is not kept")
	}
	// five hours below: still read; back up in between: the wait starts anew
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET heat_low_at = now() - interval '5 hours' WHERE id=$1`, id)
	noErr(t, err)
	if r := reachOf(t, id); r.km != 100 {
		t.Fatalf("five hours below: %+v", r)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE post_comments SET status='published' WHERE post_id=$1`, id)
	noErr(t, err)
	runHeat(t)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT heat_low_at FROM posts WHERE id=$1`, id).Scan(&low))
	if low != nil {
		t.Fatal("back at its tier, the wait goes on")
	}
	// below again, for more than six hours: back to its city
	_, err = testApp.DB.Exec(ctx, `UPDATE post_comments SET status='removed' WHERE post_id=$1 AND customer_id = ANY($2)`, id, fans[:3])
	noErr(t, err)
	runHeat(t)
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET heat_low_at = now() - interval '6 hours 1 minute' WHERE id=$1`, id)
	noErr(t, err)
	if r := reachOf(t, id); r.km != 0 || reads() {
		t.Fatalf("six hours below: %+v", r)
	}
	got := heatLogs(t, id)
	if len(got) != 5 || got[0] != "up" || got[1] != "down" || got[2] != "up" || got[3] != "down" || got[4] != "in" {
		t.Fatalf("the log: %v", got)
	}

	// hot again, then 31 days old: it keeps its heat and its reach for as
	// long as what people did counts (no more back to nothing on the 30th day)
	_, err = testApp.DB.Exec(ctx, `UPDATE post_comments SET status='published' WHERE post_id=$1`, id)
	noErr(t, err)
	if r := reachOf(t, id); r.km != 100 {
		t.Fatalf("hot again: %+v", r)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '31 days' WHERE id=$1`, id)
	noErr(t, err)
	// (read there in "热门"; "推荐" has no post of more than two weeks, §8.3)
	hotThere := func() bool {
		t.Helper()
		_, byID := plazaPosts(t, near, "hot")
		return byID[id].ID != 0
	}
	if r := reachOf(t, id); r.km != 100 || r.heat != 120 || !hotThere() || reads() {
		t.Fatalf("31 days old and hot: %+v, in 热门 there %v, in 推荐 %v", r, hotThere(), reads())
	}
	// its comments older than the fourteen days: no heat; then it is no
	// longer worked out, and read nowhere else from the next run on
	_, err = testApp.DB.Exec(ctx, `UPDATE post_comments SET created_at = now() - interval '15 days' WHERE post_id=$1`, id)
	noErr(t, err)
	if r := reachOf(t, id); r.heat != 0 || r.tier != 0 || r.km != 100 {
		t.Fatalf("31 days old, its heat just gone: %+v", r)
	}
	if r := reachOf(t, id); r.km != 0 || r.heat != 0 || reads() || hotThere() {
		t.Fatalf("31 days old with no heat: %+v", r)
	}
	// and one its writer deleted
	other, err := customerPost(t, writer, s, "夜市的烤串 "+word("g"))
	noErr(t, err)
	did(t, "comment", other.ID, fans)
	if r := reachOf(t, other.ID); r.km != 100 {
		t.Fatalf("the other post: %+v", r)
	}
	noErr(t, testApp.DeleteMyPost(ctx, writer, other.ID))
	if r := reachOf(t, other.ID); r.km != 0 || r.heat != 0 {
		t.Fatalf("deleted: %+v", r)
	}
}

// The platform's hand on a post (§9.3): held it goes no further; kept in
// its city it is read nowhere else until the time is over; pushed it is
// read as far as the platform said, with no mark that says so; found made up, its heat is
// gone and its writer's posts stay in their city. The writer is told why
// and can appeal; an appeal upheld undoes it.
func TestReachHands(t *testing.T) {
	need(t)
	ctx := context.Background()
	rules := reachOn(t, nil)
	admin := adminActor(t)
	p, s, writer := heatCity(t)
	near, _ := reachCity(t, p, p.cc, 1.35)
	mid, _ := reachCity(t, p, p.cc, 3.15)
	fans := crowd(t, 16, false)
	post, err := customerPost(t, writer, s, "老板送的例汤 "+word("h"))
	noErr(t, err)
	id := post.ID
	did(t, "comment", id, fans[:6])
	if r := reachOf(t, id); r.km != 100 {
		t.Fatalf("the first tier: %+v", r)
	}
	reads := func(plazaID, postID int64) (app.FeedPost, bool) {
		t.Helper()
		_, byID := plazaPosts(t, plazaID, "rec")
		f, ok := byID[postID]
		return f, ok
	}
	action := func(who int64, kind string) app.ModAction {
		t.Helper()
		list, err := testApp.MyCommunityActions(ctx, who)
		noErr(t, err)
		for _, a := range list {
			if a.Kind == kind {
				return a
			}
		}
		t.Fatalf("no decision %s in 社区记录: %+v", kind, list)
		return app.ModAction{}
	}

	// 不放 needs a reason; held, more heat takes it no further
	wantCode(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "hold"}), "VALIDATION")
	noErr(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "hold", Note: "评论区在吵架"}))
	did(t, "comment", id, fans[6:])
	if r := reachOf(t, id); r.heat != 320 || r.tier != 2 || r.km != 100 || r.mode != "held" || r.setKm != 100 || r.wait != "" {
		t.Fatalf("held: %+v", r)
	}
	if _, ok := reads(mid, id); ok {
		t.Fatal("held, it is read 350 km away")
	}
	a := action(writer, "reach_hold")
	if a.Note != "评论区在吵架" || a.AppealUntil == nil || heatTold(t, writer, "community.reach_hold") != 1 {
		t.Fatalf("the writer was not told why: %+v", a)
	}
	mine, err := testApp.MyHeatOf(ctx, writer)
	noErr(t, err)
	if mine.Posts[0].Stay != "held" || mine.Posts[0].CityN < 1 {
		t.Fatalf("社区记录 of a held post: %+v", mine.Posts[0])
	}
	// the appeal upheld: it goes as far as its heat says
	noErr(t, testApp.Appeal(ctx, app.Reporter{CustomerID: writer}, a.ID, app.AppealIn{Text: "只是在讨论哪家好吃"}))
	noErr(t, testApp.DecideAppeal(ctx, admin, a.ID, app.AppealDecision{Overturn: true}))
	if r := reachNow(t, id); r.km != 300 || r.mode != "auto" {
		t.Fatalf("after the appeal: %+v", r)
	}
	if _, ok := reads(mid, id); !ok {
		t.Fatal("after the appeal it is not read 350 km away")
	}

	// 限本城 for three days: read at home only; the time over, by its heat again
	noErr(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "local", Days: 3, Note: "和本地活动有关"}))
	if r := reachNow(t, id); r.km != 0 || r.mode != "local" || r.until == nil || time.Until(*r.until) < 71*time.Hour || time.Until(*r.until) > 73*time.Hour {
		t.Fatalf("kept local: %+v", r)
	}
	if _, ok := reads(near, id); ok {
		t.Fatal("kept local, it is read 150 km away")
	}
	if r := reachOf(t, id); r.km != 0 || heatTold(t, writer, "community.reach_local") != 1 {
		t.Fatalf("kept local after a run: %+v", r)
	}
	list, err := testApp.HeatPosts(ctx, app.HeatPostQuery{Country: p.cc, State: "local"})
	noErr(t, err)
	found := false
	for _, r := range list.Posts {
		found = found || r.ID == id
		if r.Mode != "local" {
			t.Fatalf("限本城 lists a post that is not: %+v", r)
		}
	}
	if list.Local < 1 || !found {
		t.Fatalf("限本城 in the list: %+v", list.Posts)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET reach_until = now() - interval '1 minute' WHERE id=$1`, id)
	noErr(t, err)
	if r := reachOf(t, id); r.km != 300 || r.mode != "auto" || r.until != nil {
		t.Fatalf("the three days over: %+v", r)
	}
	// 跟着热度走 ends what the platform set
	noErr(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "local", Note: "先看看"}))
	noErr(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "auto"}))
	if r := reachNow(t, id); r.km != 300 || r.mode != "auto" {
		t.Fatalf("given back to its heat: %+v", r)
	}

	// 推远: a post with no heat, 300 km for a day: there with no mark and no
	// number, as any post is (the reader is not told the platform pushed it)
	cold, err := customerPost(t, writer, s, "社区义卖周六开始 "+word("m"))
	noErr(t, err)
	wantCode(t, testApp.SetPostReach(ctx, admin, cold.ID, app.ReachIn{Do: "manual", Km: 300}), "VALIDATION")
	wantCode(t, testApp.SetPostReach(ctx, admin, cold.ID, app.ReachIn{Do: "manual", Days: 1}), "VALIDATION")
	wantCode(t, testApp.SetPostReach(ctx, admin, cold.ID, app.ReachIn{Do: "manual", Km: 300, Days: 31}), "VALIDATION")
	noErr(t, testApp.SetPostReach(ctx, admin, cold.ID, app.ReachIn{Do: "manual", Km: 300, Days: 1}))
	if r := reachNow(t, cold.ID); r.km != 300 || r.mode != "manual" || r.heat != 0 {
		t.Fatalf("pushed: %+v", r)
	}
	if f, ok := reads(mid, cold.ID); !ok || !f.Far || f.Hot != "" || f.Heat != 0 {
		t.Fatalf("pushed, its card 350 km away: %v %+v", ok, f)
	}
	if n := heatTold(t, writer, "community.heat_up%"); n != 2 {
		t.Fatalf("a push is not the heat's news: told %d times", n)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET reach_until = now() - interval '1 minute' WHERE id=$1`, cold.ID)
	noErr(t, err)
	if r := reachOf(t, cold.ID); r.km != 0 || r.mode != "auto" {
		t.Fatalf("the push over: %+v", r)
	}
	if got := heatLogs(t, cold.ID); len(got) != 4 || got[0] != "manual" || got[1] != "out" || got[2] != "expire" || got[3] != "in" {
		t.Fatalf("the log of the push: %v", got)
	}

	// 认定刷热度: no heat, and for the rules' 30 days nothing of the writer's goes further
	noErr(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "gamed", Note: "评论的人都是今天注册的"}))
	if r := reachNow(t, id); r.heat != 0 || r.tier != 0 || r.km != 0 {
		t.Fatalf("made up: %+v", r)
	}
	wantCode(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "gamed", Note: "再认定一次"}), "HEAT_GAMED")
	next, err := customerPost(t, writer, s, "第二天的早茶 "+word("n"))
	noErr(t, err)
	did(t, "comment", next.ID, fans[:6])
	if r := reachOf(t, next.ID); r.heat != 120 || r.tier != 1 || r.km != 0 {
		t.Fatalf("the writer's next post: %+v", r)
	}
	// and the platform does not push it either while that stands
	wantCode(t, testApp.SetPostReach(ctx, admin, next.ID, app.ReachIn{Do: "manual", Km: 200, Days: 3}), "HEAT_STAYS")
	g := action(writer, "heat_gamed")
	if g.Days != rules.GamedDays || g.Note == "" || heatTold(t, writer, "community.heat_gamed") != 1 {
		t.Fatalf("the writer was not told: %+v", g)
	}
	mine, err = testApp.MyHeatOf(ctx, writer)
	noErr(t, err)
	// both say why they stay at home: the one made up, and the writer's next
	said := 0
	for _, m := range mine.Posts {
		if m.ID == id || m.ID == next.ID {
			if m.Stay != "gamed" {
				t.Fatalf("社区记录 of a post of the writer whose heat was made up: %+v", m)
			}
			said++
		}
	}
	if said != 2 {
		t.Fatalf("社区记录 lists %d of the two posts", said)
	}
	// the appeal upheld: the heat is back, and so is the reach of both
	noErr(t, testApp.Appeal(ctx, app.Reporter{CustomerID: writer}, g.ID, app.AppealIn{Text: "那天店里搞活动，来的都是新客人"}))
	noErr(t, testApp.DecideAppeal(ctx, admin, g.ID, app.AppealDecision{Overturn: true}))
	if r := reachNow(t, id); r.heat != 320 || r.km != 300 {
		t.Fatalf("after the appeal: %+v", r)
	}
	if r := reachOf(t, next.ID); r.km != 100 {
		t.Fatalf("the next post after the appeal: %+v", r)
	}
}

// Who and what does not go further (§6.4, §8, §10): a topic the rules keep
// at home, a writer who switched it off, a post with reports not decided, a
// post mostly new customers stand behind, a post changed while hot.
func TestReachWho(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	admin := adminActor(t)
	p, s, writer := heatCity(t)
	near, _ := reachCity(t, p, p.cc, 1.35)
	fans := crowd(t, 17, false)

	// "求推荐" stays at home whatever its heat
	ask, err := testApp.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "哪里有好吃的火锅 " + word("q"), Topic: "ask", At: &app.LatLng{p.lat, p.lng}}, uniq("k"))
	noErr(t, err)
	did(t, "comment", ask.ID, fans[:6])
	if r := reachOf(t, ask.ID); r.tier != 1 || r.km != 0 {
		t.Fatalf("求推荐: %+v", r)
	}
	mine, err := testApp.MyHeatOf(ctx, writer)
	noErr(t, err)
	if mine.Posts[0].Stay != "topic" {
		t.Fatalf("社区记录 of 求推荐: %+v", mine.Posts[0])
	}
	// the platform's own pick goes whatever its topic, and comes back with it
	noErr(t, testApp.SetPostReach(ctx, admin, ask.ID, app.ReachIn{Do: "manual", Km: 200, Days: 3}))
	if r := reachNow(t, ask.ID); r.km != 200 {
		t.Fatalf("求推荐 pushed by hand: %+v", r)
	}
	if mine, err = testApp.MyHeatOf(ctx, writer); err != nil || mine.Posts[0].Stay != "" || !mine.Posts[0].Pick {
		t.Fatalf("社区记录 of 求推荐 pushed: %+v %v", mine.Posts[0], err)
	}
	noErr(t, testApp.SetPostReach(ctx, admin, ask.ID, app.ReachIn{Do: "auto"}))
	if r := reachNow(t, ask.ID); r.km != 0 {
		t.Fatalf("求推荐 given back to its heat: %+v", r)
	}

	// the writer's switch: off, what was read further away comes back at once
	post, err := customerPost(t, writer, s, "一个人的寿喜烧 "+word("w"))
	noErr(t, err)
	id := post.ID
	did(t, "comment", id, fans[:6])
	if r := reachOf(t, id); r.km != 100 {
		t.Fatalf("the first tier: %+v", r)
	}
	pv, err := testApp.PrivacyOf(ctx, writer)
	noErr(t, err)
	if pv.Far == nil || !*pv.Far {
		t.Fatalf("the switch starts on: %+v", pv)
	}
	off, on := false, true
	pv.Far = &off
	_, err = testApp.SavePrivacy(ctx, writer, *pv)
	noErr(t, err)
	if r := reachNow(t, id); r.km != 0 {
		t.Fatalf("switched off: %+v", r)
	}
	if r := reachOf(t, id); r.km != 0 || r.heat != 120 {
		t.Fatalf("switched off, after a run: %+v", r)
	}
	if mine, err := testApp.MyHeatOf(ctx, writer); err != nil || mine.FarOK || mine.Posts[0].Stay != "off" {
		t.Fatalf("社区记录 with the switch off: %+v %v", mine, err)
	}
	// nor does the platform push what its writer keeps at home
	wantCode(t, testApp.SetPostReach(ctx, admin, id, app.ReachIn{Do: "manual", Km: 200, Days: 3}), "HEAT_FAR_OFF")
	// the post's record says who took it back, once
	if got := heatLogs(t, id); !slices.Equal(got, []string{"up", "far_off"}) {
		t.Fatalf("the record with the switch off: %v", got)
	}
	// a change that leaves the switch out keeps it
	pv.Far = nil
	_, err = testApp.SavePrivacy(ctx, writer, *pv)
	noErr(t, err)
	if got, err := testApp.PrivacyOf(ctx, writer); err != nil || *got.Far {
		t.Fatalf("the switch left out: %+v %v", got, err)
	}
	pv.Far = &on
	_, err = testApp.SavePrivacy(ctx, writer, *pv)
	noErr(t, err)
	if r := reachOf(t, id); r.km != 100 {
		t.Fatalf("switched on again: %+v", r)
	}

	// a report not decided: 17 comments less a report are 330, the second
	// tier, but it goes no further than it is; turned down, it does
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: eater(t, s)}, app.ReportIn{Kind: "post", ID: id, Reason: "spam"}))
	did(t, "comment", id, fans[6:])
	if r := reachOf(t, id); r.heat != 330 || r.tier != 2 || r.km != 100 || r.wait != "reports" {
		t.Fatalf("reported: %+v", r)
	}
	noErr(t, testApp.DecideCase(ctx, admin, openCaseOf(t, "post", id), app.DecideIn{Decision: "keep"}))
	if r := reachOf(t, id); r.heat != 340 || r.km != 300 || r.wait != "" {
		t.Fatalf("the report turned down: %+v", r)
	}

	// 12 new customers are 6 people, 120: more than 60 in a hundred are new, the platform looks first
	young, err := customerPost(t, writer, s, "新店试吃 "+word("y"))
	noErr(t, err)
	did(t, "comment", young.ID, crowd(t, 12, true))
	if r := reachOf(t, young.ID); r.heat != 120 || r.tier != 1 || r.km != 0 || r.wait != "new" {
		t.Fatalf("mostly new customers: %+v", r)
	}
	noErr(t, testApp.SetPostReach(ctx, admin, young.ID, app.ReachIn{Do: "pass"}))
	if r := reachNow(t, young.ID); r.km != 100 || r.wait != "" {
		t.Fatalf("mostly new customers, let through: %+v", r)
	}

	// a store's post changed while hot goes back to its city at once; what
	// the heat gives by itself is back with the next run, what the platform
	// let through is asked again
	sp := storePost(t, s, "周末第二份半价 "+word("s"))
	did(t, "comment", sp, fans[:6])
	if r := reachOf(t, sp); r.km != 100 {
		t.Fatalf("the store's post: %+v", r)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET reach_ok_km = 100 WHERE id=$1`, sp)
	noErr(t, err)
	// the same words: nothing happens
	var body string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT body FROM posts WHERE id=$1`, sp).Scan(&body))
	noErr(t, testApp.EditPost(ctx, s.branchID, sp, app.PostIn{Body: body}))
	if r := reachNow(t, sp); r.km != 100 || r.okKm != 100 {
		t.Fatalf("saved unchanged: %+v", r)
	}
	noErr(t, testApp.EditPost(ctx, s.branchID, sp, app.PostIn{Body: "周末全场第二份半价，欢迎来店 " + word("s")}))
	if r := reachNow(t, sp); r.km != 0 || r.okKm != 0 {
		t.Fatalf("changed while hot: %+v", r)
	}
	if _, byID := plazaPosts(t, near, "rec"); byID[sp].ID != 0 {
		t.Fatal("changed while hot, it is still read 150 km away")
	}
	if r := reachOf(t, sp); r.km != 100 {
		t.Fatalf("after the next run: %+v", r)
	}
	if got := heatLogs(t, sp); len(got) != 3 || got[1] != "edit" || got[2] != "out" {
		t.Fatalf("the log of the change: %v", got)
	}
	// what the platform pushed by hand was its pick of what the post said
	// then: changed, the push is over and the post goes by its heat again
	noErr(t, testApp.SetPostReach(ctx, admin, sp, app.ReachIn{Do: "manual", Km: 500, Days: 3}))
	if r := reachNow(t, sp); r.km != 500 || r.mode != "manual" {
		t.Fatalf("the store's post pushed: %+v", r)
	}
	noErr(t, testApp.EditPost(ctx, s.branchID, sp, app.PostIn{Body: "周末全场第二份半价，欢迎光临 " + word("s")}))
	if r := reachNow(t, sp); r.km != 0 || r.mode != "auto" || r.setKm != 0 || r.until != nil {
		t.Fatalf("pushed, then changed: %+v", r)
	}
	if r := reachOf(t, sp); r.km != 100 || r.mode != "auto" {
		t.Fatalf("pushed, then changed, after the next run: %+v", r)
	}
	// with the rule off a change leaves it where it is
	reachOn(t, func(r *app.HeatRules) { r.EditBack = false })
	noErr(t, testApp.EditPost(ctx, s.branchID, sp, app.PostIn{Body: "周末全场第二份半价 " + word("s")}))
	if r := reachNow(t, sp); r.km != 100 {
		t.Fatalf("changed with the rule off: %+v", r)
	}
}

// What a city reads from afar is mixed into its "推荐": while the city has
// posts of its own at least three of any six in a row are its own and at
// most two are hot from afar; where its own run out the page says so (the
// card "本城的看完了", RC11) and the rest follows. "附近" has the city's own
// alone. What people see is counted city by city, for the store and the
// platform.
func TestReachMix(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	near, ns := reachCity(t, p, p.cc, 1.35)
	fans := crowd(t, 6, false)
	// five hot posts at home, then three of the city 150 km away
	var hot []int64
	for i := range 5 {
		post, err := customerPost(t, writer, s, word("hot")+" 热门 "+string(rune('一'+i)))
		noErr(t, err)
		did(t, "comment", post.ID, fans)
		hot = append(hot, post.ID)
	}
	local := eater(t, ns)
	var own []int64
	for i := range 3 {
		post, err := customerPost(t, local, ns, word("own")+" 本地 "+string(rune('一'+i)))
		noErr(t, err)
		own = append(own, post.ID)
	}
	runHeat(t)
	// "附近": the city's own, none from afar
	_, nearby := plazaPosts(t, near, "new")
	for _, id := range own {
		if nearby[id].ID == 0 {
			t.Fatalf("附近: the city's own post %d is not in the list", id)
		}
	}
	for _, id := range hot {
		if nearby[id].ID != 0 {
			t.Fatalf("附近: post %d from 150 km away is in the list", id)
		}
	}
	// "推荐", all of it, and where the city's own ran out
	list, end := recoRead(t, app.PostViewer{}, near, app.PlazaQuery{})
	at := map[int64]int{}
	lastOwn := -1
	for i, f := range list {
		at[f.ID] = i
		if f.Ring == "" {
			lastOwn = i
		}
	}
	for _, id := range append(append([]int64{}, hot...), own...) {
		if _, ok := at[id]; !ok {
			t.Fatalf("推荐: post %d is not in the list", id)
		}
	}
	for _, id := range hot {
		if f := list[at[id]]; !f.Far || f.Hot != "" || f.Ring != "near" {
			t.Fatalf("推荐: the hot post from 150 km away: far %v hot %q ring %q", f.Far, f.Hot, f.Ring)
		}
	}
	// the five from afar are more than three of the city's own let in: some
	// are left for after them, and the page says where
	if lastOwn < 0 || lastOwn == len(list)-1 || end != lastOwn+1 {
		t.Fatalf("推荐: the city's own end at %d of %d, the page says %d", lastOwn, len(list), end)
	}
	for i := 0; i+6 <= end; i++ {
		away, hots := 0, 0
		for _, x := range list[i : i+6] {
			if x.Ring != "" {
				away++
			}
			// (there by its heat: from afar, and not for whom the reader follows)
			if x.Far && !x.Mix {
				hots++
			}
		}
		if away > 3 || hots > 2 {
			t.Fatalf("推荐: %d from past the circle (%d of them hot) of six at %d", away, hots, i)
		}
	}
	// none mixed in when the platform says 0: all of them after the city's own
	reachOn(t, func(r *app.HeatRules) { r.FarMax = 0 })
	list, end = recoRead(t, app.PostViewer{}, near, app.PlazaQuery{})
	if end < 0 {
		t.Fatal("0 of six: the page does not say where the city's own end")
	}
	for i, f := range list {
		if slices.Contains(hot, f.ID) && i < end {
			t.Fatalf("0 of six: a post from afar at %d, before the city's own end at %d", i, end)
		}
		if slices.Contains(own, f.ID) && i >= end {
			t.Fatalf("0 of six: one of the city's own at %d, after they end at %d", i, end)
		}
	}

	// seen from two cities: counted city by city
	ann, bob := eater(t, s), eater(t, ns)
	noErr(t, testApp.RecordPostEvents(ctx, ann, app.PostEventsIn{City: home, Events: []app.PostEvent{{ID: hot[0], K: "view", Src: "plaza"}, {ID: hot[0], K: "open", Src: "plaza"}}}))
	noErr(t, testApp.RecordPostEvents(ctx, bob, app.PostEventsIn{City: near, Events: []app.PostEvent{{ID: hot[0], K: "view", Src: "plaza"}}}))
	noErr(t, testApp.RecordPostEvents(ctx, bob, app.PostEventsIn{City: near, Events: []app.PostEvent{{ID: hot[0], K: "view", Src: "plaza"}}}))
	noErr(t, testApp.RecordPostEvents(ctx, 0, app.PostEventsIn{Device: "device-" + uniq("d"), City: 1 << 40, Events: []app.PostEvent{{ID: hot[0], K: "view", Src: "plaza"}}}))
	d, err := testApp.HeatPostOf(ctx, hot[0])
	noErr(t, err)
	if len(d.CityList) < 2 || !d.CityList[0].Home || d.CityList[0].Views != 1 || d.CityList[0].Opens != 1 ||
		d.CityList[1].ID != near || d.CityList[1].Views != 1 || d.CityList[1].Opens != 0 || d.FarPct != 0 {
		t.Fatalf("by city: %+v far %d", d.CityList, d.FarPct)
	}

	// a store sees how far its post is read and what each city saw
	sp := storePost(t, s, "招牌叉烧今天出炉 "+word("s"))
	did(t, "comment", sp, fans)
	runHeat(t)
	noErr(t, testApp.RecordPostEvents(ctx, bob, app.PostEventsIn{City: near, Events: []app.PostEvent{{ID: sp, K: "view", Src: "plaza"}, {ID: sp, K: "enter", Src: "plaza"}}}))
	posts, err := testApp.StorePosts(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	var mine *app.FeedPost
	for i := range posts.Posts {
		if posts.Posts[i].ID == sp {
			mine = &posts.Posts[i]
		}
	}
	if mine == nil || mine.Reach == nil || mine.Reach.Tier != 1 || mine.Reach.Next != 180 || mine.Reach.CityN < 1 || len(mine.Reach.Cities) < 2 || mine.HeatAction != nil {
		t.Fatalf("the store's list: %+v", mine)
	}
	var there *app.HeatCity
	for i := range mine.Reach.Cities {
		if mine.Reach.Cities[i].ID == near {
			there = &mine.Reach.Cities[i]
		}
	}
	if there == nil || !there.Now || there.Views != 1 || there.Enters != 1 {
		t.Fatalf("the store's numbers 150 km away: %+v", mine.Reach.Cities)
	}
	// held by the platform: the store sees it, with why, and can appeal
	noErr(t, testApp.SetPostReach(ctx, adminActor(t), sp, app.ReachIn{Do: "hold", Note: "像是广告"}))
	posts, err = testApp.StorePosts(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	for _, f := range posts.Posts {
		if f.ID == sp && (f.HeatAction == nil || f.HeatAction.Kind != "reach_hold" || f.HeatAction.Note != "像是广告" || f.HeatAction.Until == nil || f.Reach.Stay != "held") {
			t.Fatalf("held, the store's list: %+v %+v", f.HeatAction, f.Reach)
		}
	}
}
