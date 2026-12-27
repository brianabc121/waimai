package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// metVia has a reader meet posts in "推荐", "附近" or "热门" of a city's plaza,
// as the page tells it: src says the plaza or the followed mixed into it,
// via the place the list gave the card.
func metVia(t *testing.T, who int64, device string, city int64, kind, src, via string, ids ...int64) {
	t.Helper()
	ev := make([]app.PostEvent, len(ids))
	for i, id := range ids {
		ev[i] = app.PostEvent{ID: id, K: kind, Src: src, Via: via}
	}
	noErr(t, testApp.RecordPostEvents(context.Background(), who, app.PostEventsIn{Device: device, City: city, Events: ev}))
}

// recoRulesAs sets some of the rules of "推荐" for a test (the rest keep
// their defaults) and puts back what was there.
func recoRulesAs(t *testing.T, raw string) {
	t.Helper()
	ctx := context.Background()
	// the row is made by the first save of any rules: on a database nothing
	// saved to yet (this test alone on a new one) it is not there
	_, err := testApp.DB.Exec(ctx, `INSERT INTO community_settings (id) VALUES (true) ON CONFLICT (id) DO NOTHING`)
	noErr(t, err)
	var was []byte
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT reco_rules FROM community_settings`).Scan(&was))
	_, err = testApp.DB.Exec(ctx, `UPDATE community_settings SET reco_rules = $1::jsonb`, raw)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.DB.Exec(context.Background(), `UPDATE community_settings SET reco_rules = $1`, was)
		noErr(t, err)
	})
}

// marksBack moves all that was kept today about some posts so many days back.
func marksBack(t *testing.T, days int, ids ...int64) {
	t.Helper()
	for _, table := range []string{"post_seen", "post_city_daily", "post_stats_daily", "post_src_daily"} {
		_, err := testApp.DB.Exec(context.Background(), `UPDATE `+table+` SET day = day - $2::int WHERE post_id = ANY($1) AND day = current_date`, ids, days)
		noErr(t, err)
	}
}

// The platform's "总览" (docs/PLAZA_RECO_DESIGN.md §12.1, §25.5), counted by
// hand. A country with two cities 150 km apart, the first with a store. New
// posts need 3 readers (not 50), and a city with fewer than 3 new posts in
// the week is a small one.
//
//	A, B   the first writer's, in the first city
//	C      the second writer's, in the first city, out for 30 hours
//	D      the store's
//	E      a third writer's, in the city 150 km away
//	F      a fourth writer's, in the first city; nobody meets it
//	O      the second writer's, out for 10 days: met once, 8 days ago
//
// Today, who met what (a person, a post, a day; the first place counts):
//
//	reader 1, first city    A, C, D in 推荐 from the city; opened A
//	reader 2, first city    A from the city, E as 全国, D as one he follows
//	reader 3, first city    A, B in a new post's place; C with a place nobody knows
//	reader 4, first city    A in 附近, B in 热门; then A again in 推荐 (still 附近's)
//	reader 5, second city   E from the city, A as 热门, B as 全国; opened E
//	a browser, first city   C from the city
//
// In 推荐: 3 + 3 + 2 + 0 + 3 + 1 = 12 posts seen by 5 readers (reader 4 saw
// none there), 2 opened. From the city 3 + 1 + 1 + 1 = 6, followed 1, 全国
// 1 + 1 = 2, 热门 1, 各地 0, new posts 2: 12.
//
// Reader 1 liked A, reader 2 commented on E, reader 3 kept B, reader 5
// passed A on: 4 of the 12 were answered. Reader 4 liked A (not seen in
// 推荐) and reader 5 liked D (never met): neither counts.
//
// The first city: 4 readers saw 3 + 3 + 2 + 1 = 9, 8 of them its own (all
// but E), and it has 5 new posts: enough of its own. The second: 1 reader
// saw 3, 1 its own (E), with 1 new post: a small city; were 1 post enough,
// too little of its own (1 of 3 is under half).
//
// Signed-in people who met each: A 5, B 3, C 2 (readers 1 and 3), D 2, E 2,
// F 0. A and B have their 3 readers, C's day ran out with 2, D, E and F
// still have theirs: 3 first days over, 2 of them with their readers.
//
// Seen in the plaza, any list: A 5, B 3, C 3, D 2, E 2 = 15 on 5 posts; the
// tenth most seen is 1 post, A, with 5. Five wrote (four customers and the
// store); one of the posts of four of them was seen.
//
// The week before: O, by one writer, seen once by one reader.
func TestRecoBoard(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, w1 := heatCity(t)
	home := plazaOf(t, s)
	near, s2 := reachCity(t, p, p.cc, 1.35)
	// the country is this test's alone, whatever others left in it
	tamper(t, `UPDATE posts SET plaza = 'out' WHERE plaza = 'in' AND plaza_id IN (SELECT id FROM plazas WHERE country_code = $1)`, p.cc)
	tamper(t, `UPDATE post_seen SET via = '' WHERE via <> '' AND city IN (SELECT id FROM plazas WHERE country_code = $1)`, p.cc)
	recoRulesAs(t, `{"trial_views": 3, "small_city": 3}`)
	post := func(who int64, at *store, body string) int64 {
		t.Helper()
		sp, err := customerPost(t, who, at, body+" "+word("b"))
		noErr(t, err)
		return sp.ID
	}
	w2, w3, w4 := eater(t, s), eater(t, s2), eater(t, s)
	a, b := post(w1, s, "第一个人的第一条"), post(w1, s, "第一个人的第二条")
	c := post(w2, s, "第二个人昨天发的")
	d := storePost(t, s, "店里今天的动态 "+uniq("d"))
	e := post(w3, s2, "另一个城市的")
	f := post(w4, s, "没人看到的")
	o := post(w2, s, "十天前的")
	_, err := testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '10 days', created_at = now() - interval '10 days' WHERE id = $1`, o)
	noErr(t, err)

	r := crowd(t, 5, false)
	dev := "dev" + strings.ReplaceAll(uniq("x"), "-", "")
	// the week before
	metVia(t, r[0], "", home, "view", "plaza", "rec:city", o)
	marksBack(t, 8, o)
	// today
	metVia(t, r[0], "", home, "view", "plaza", "rec:city", a, c, d)
	metVia(t, r[0], "", home, "open", "plaza", "rec:city", a)
	metVia(t, r[1], "", home, "view", "plaza", "rec:city", a)
	metVia(t, r[1], "", home, "view", "plaza", "rec:country", e)
	metVia(t, r[1], "", home, "view", "mix", "rec:follow", d)
	metVia(t, r[2], "", home, "view", "plaza", "rec:trial", a, b)
	metVia(t, r[2], "", home, "view", "plaza", "rec:nowhere", c)
	metVia(t, r[3], "", home, "view", "plaza", "near", a)
	metVia(t, r[3], "", home, "view", "plaza", "hot", b)
	metVia(t, r[3], "", home, "view", "plaza", "rec:city", a)
	metVia(t, r[4], "", near, "view", "plaza", "rec:city", e)
	metVia(t, r[4], "", near, "view", "plaza", "rec:hot", a)
	metVia(t, r[4], "", near, "view", "plaza", "rec:country", b)
	metVia(t, r[4], "", near, "open", "plaza", "rec:city", e)
	metVia(t, 0, dev, home, "view", "plaza", "rec:city", c)
	did(t, "like", a, []int64{r[0], r[3]})
	did(t, "comment", e, r[1:2])
	did(t, "save", b, r[2:3])
	did(t, "share", a, r[4:5])
	did(t, "like", d, r[4:5])
	// the worker counts who met each, and closes the first days that are
	// over: A's and B's, who have their readers; then C's, whose day runs out
	runHeat(t)
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '30 hours', created_at = now() - interval '30 hours' WHERE id = $1`, c)
	noErr(t, err)
	runHeat(t)
	seenBy := map[int64]*int{}
	noErr(t, rowsOf(t, `SELECT id, trial_seen FROM posts WHERE id = ANY($1)`, []any{[]int64{a, b, c, d, e, f, o}}, func(scan func(...any) error) error {
		var id int64
		var n *int
		if err := scan(&id, &n); err != nil {
			return err
		}
		seenBy[id] = n
		return nil
	}))
	for id, want := range map[int64]int{a: 5, b: 3, c: 2} {
		if got := seenBy[id]; got == nil || *got != want {
			t.Fatalf("post %d: its first day closed with %v readers, want %d", id, deref(got), want)
		}
	}
	for _, id := range []int64{d, e, f, o} {
		if seenBy[id] != nil {
			t.Fatalf("post %d: its first day is not over (or was long ago), yet closed with %d", id, *seenBy[id])
		}
	}

	got, err := testApp.RecoBoardOf(ctx, p.cc, true)
	noErr(t, err)
	if want := (app.RecoBoardNums{Readers: 5, Views: 12, Opens: 2, Acts: 4, Writers: 5, Trials: 3, TrialsDone: 2}); got.Now != want {
		t.Fatalf("this week: %+v, want %+v", got.Now, want)
	}
	if want := (app.RecoBoardNums{Readers: 1, Views: 1, Writers: 1}); got.Was != want {
		t.Fatalf("the week before: %+v, want %+v", got.Was, want)
	}
	if got.Days != 7 || got.TrialViews != 3 || got.SmallCity != 3 || got.Country != p.cc || !slices.Contains(got.Countries, p.cc) {
		t.Fatalf("the board: %d days, %d readers for a new post, small under %d, %s of %v", got.Days, got.TrialViews, got.SmallCity, got.Country, got.Countries)
	}
	if want := []app.RecoBoardSrc{{Via: "city", Views: 6}, {Via: "follow", Views: 1}, {Via: "country", Views: 2}, {Via: "hot", Views: 1},
		{Via: "world", Views: 0}, {Via: "trial", Views: 2}, {Via: "fresh", Views: 0}, {Via: "alike", Views: 0}}; !slices.Equal(got.Sources, want) {
		t.Fatalf("where it comes from: %+v, want %+v", got.Sources, want)
	}
	cities := []app.RecoBoardCity{
		{ID: home, Name: cityName(t, home), Country: p.cc, Readers: 4, Posts: 5, Views: 9, Local: 8, State: "ok"},
		{ID: near, Name: cityName(t, near), Country: p.cc, Readers: 1, Posts: 1, Views: 3, Local: 1, State: "few"},
	}
	if got.CityCount != 2 || !slices.Equal(got.Cities, cities) {
		t.Fatalf("the cities: %d %+v, want %+v", got.CityCount, got.Cities, cities)
	}
	if want := (app.RecoBoardEven{Writers: 5, Seen: 4, Posts: 5, Views: 15, TopPosts: 1, TopViews: 5}); got.Even != want {
		t.Fatalf("how evenly: %+v, want %+v", got.Even, want)
	}

	// what is kept is read as it is: a new mark shows once it is worked out again
	metVia(t, r[3], "", home, "view", "plaza", "rec:city", f)
	kept, err := testApp.RecoBoardOf(ctx, p.cc, false)
	noErr(t, err)
	if kept.Now.Views != 12 || !kept.At.Equal(got.At) {
		t.Fatalf("read again within the hour: %d seen, worked out at %v (was %v)", kept.Now.Views, kept.At, got.At)
	}
	// were one new post enough for a city, the second has too little of its own
	recoRulesAs(t, `{"trial_views": 3, "small_city": 1}`)
	fresh, err := testApp.RecoBoardOf(ctx, p.cc, true)
	noErr(t, err)
	if fresh.Now.Views != 13 || fresh.Now.Readers != 6 || fresh.Even.Seen != 5 || fresh.Cities[0].State != "ok" || fresh.Cities[1].State != "short" {
		t.Fatalf("worked out again: %+v, seen writers %d, cities %+v", fresh.Now, fresh.Even.Seen, fresh.Cities)
	}
	// the platform's own board has this country in it; no such country
	all, err := testApp.RecoBoardOf(ctx, "", true)
	noErr(t, err)
	if all.Now.Views < 13 || all.CityCount < 2 {
		t.Fatalf("all countries: %+v, %d cities", all.Now, all.CityCount)
	}
	_, err = testApp.RecoBoardOf(ctx, "nowhere", false)
	wantCode(t, err, "VALIDATION")

	// the seventh number (§12.1): "不感兴趣" said of a post its reader met in
	// "推荐" of a city of the country. The first reader of A, the fifth of E
	// (of its writer); the fourth met B in "热门" alone, which is not "推荐"'s
	noErr(t, testApp.PostFeedback(ctx, r[0], a, "post", 0, true))
	noErr(t, testApp.PostFeedback(ctx, r[4], e, "author", 0, true))
	noErr(t, testApp.PostFeedback(ctx, r[3], b, "post", 0, true))
	said, err := testApp.RecoBoardOf(ctx, p.cc, true)
	noErr(t, err)
	if said.Now.No != 2 || said.Was.No != 0 || said.Now.Views != 13 {
		t.Fatalf("不感兴趣: %d this week, %d the week before, of %d seen; want 2, 0, 13", said.Now.No, said.Was.No, said.Now.Views)
	}
	// taken back: not counted any more
	noErr(t, testApp.PostFeedback(ctx, r[0], a, "", 0, false))
	if said, err = testApp.RecoBoardOf(ctx, p.cc, true); err != nil || said.Now.No != 1 {
		t.Fatalf("one taken back: %v, %d", err, said.Now.No)
	}
}

// What a store reads of a post source by source (PLAZA_RECO_DESIGN §11,
// §25.5), by hand. Five customers met the store's post today, each for the
// first time in:
//
//	ann    推荐, from the city; opened it, went to the store, and ordered
//	bob    附近
//	cy     推荐, as one he follows; opened it
//	dee    the store's own page; went to the store, and ordered
//	eve    热门; then 推荐 again (hers stays 热门's)
//	a browser, a link someone sent: opened it
//
//	source    seen   opened   to the store   orders
//	推荐        1       1          1            1
//	附近        1       0          0            0
//	关注        1       1          0            0
//	热门        1       0          0            0
//	店铺页      1       0          1            1
//	其他        1       1          0            0
//	all        6       3          2            2
func TestPostSources(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	id := storePost(t, s, "今天的招牌 "+uniq("s"))
	ann, aphone := customer(t)
	bob, _ := customer(t)
	cy, _ := customer(t)
	dee, dphone := customer(t)
	eve, _ := customer(t)
	dev := "dev" + strings.ReplaceAll(uniq("x"), "-", "")
	ev := func(k, src, via string) app.PostEvent { return app.PostEvent{ID: id, K: k, Src: src, Via: via} }
	events(t, ann, "", ev("view", "plaza", "rec:city"), ev("open", "plaza", "rec:city"), ev("enter", "plaza", "rec:city"))
	events(t, bob, "", ev("view", "plaza", "near"))
	events(t, cy, "", ev("view", "mix", "rec:follow"), ev("open", "mix", "rec:follow"))
	events(t, dee, "", ev("view", "store", ""), ev("enter", "store", ""))
	events(t, eve, "", ev("view", "plaza", "hot"))
	events(t, eve, "", ev("view", "plaza", "rec:city"))
	events(t, 0, dev, ev("view", "detail", "rec:city"), ev("open", "detail", "rec:city"))
	for who, phone := range map[int64]string{ann: aphone, dee: dphone} {
		o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
		noErr(t, err)
		o = finishPickup(t, o, s.staff)
		back(t, who, o.ID, 30*time.Minute, 20*time.Minute)
	}
	_, err := testApp.AttributePostOrders(ctx)
	noErr(t, err)
	st := postStats(t, s, id)
	if st.Views != 6 || st.Opens != 3 || st.Enters != 2 || st.Orders != 2 {
		t.Fatalf("all told: %+v", st)
	}
	want := []app.PostSrcStats{
		{Src: "rec", Views: 1, Opens: 1, Enters: 1, Orders: 1},
		{Src: "near", Views: 1},
		{Src: "follow", Views: 1, Opens: 1},
		{Src: "hot", Views: 1},
		{Src: "store", Views: 1, Enters: 1, Orders: 1},
		{Src: "other", Views: 1, Opens: 1},
	}
	if !slices.Equal(st.BySrc, want) {
		t.Fatalf("source by source: %+v, want %+v", st.BySrc, want)
	}
	// a place is kept only of what was seen in the plaza
	var vias []string
	noErr(t, rowsOf(t, `SELECT who || ' ' || kind || ' ' || via FROM post_seen WHERE post_id = $1 AND via <> '' ORDER BY 1`, []any{id}, func(scan func(...any) error) error {
		var v string
		if err := scan(&v); err != nil {
			return err
		}
		vias = append(vias, v[strings.Index(v, " ")+1:])
		return nil
	}))
	slices.Sort(vias)
	if !slices.Equal(vias, []string{"enter rec:city", "open rec:city", "open rec:follow", "view hot", "view near", "view rec:city", "view rec:follow"}) {
		t.Fatalf("the places kept: %v", vias)
	}
}

// deref is a number that may not be there, to print.
func deref(n *int) any {
	if n == nil {
		return nil
	}
	return *n
}
