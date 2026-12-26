package app_test

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// "推荐" of a city's plaza against the database (docs/PLAZA_RECO_DESIGN.md
// §5, §6, §9, §10): where its posts are found, what is left out, where new
// posts are put, and how a reading goes on ten after ten. The score and the
// mixing are worked out by hand in reco_mix_internal_test.go.

// recoPost writes a customer's post at a store and sets columns of it by
// hand: what the heat or the tagging would have found.
func recoPost(t *testing.T, who int64, at *store, body, set string, args ...any) int64 {
	t.Helper()
	post, err := customerPost(t, who, at, body+" "+word("rc"))
	noErr(t, err)
	if post.Status != "published" {
		t.Fatalf("the post went out: %+v", post)
	}
	if set != "" {
		tamper(t, `UPDATE posts SET `+set+` WHERE id=$1`, append([]any{post.ID}, args...)...)
	}
	staysHome(t, []int64{post.ID})
	return post.ID
}

// staysHome has posts a test let travel stay in their city once it is over:
// the tests share a database and a handful of made-up countries, and a post
// left to be read by its whole country would be in the "推荐" of whatever
// city a later test makes there.
func staysHome(t *testing.T, ids []int64) {
	t.Helper()
	t.Cleanup(func() {
		if _, err := testApp.DB.Exec(context.Background(), `UPDATE posts SET travel='local' WHERE id = ANY($1) AND travel IN ('country', 'any')`, ids); err != nil {
			t.Errorf("posts back home: %v", err)
		}
	})
}

// recoCopies writes a copy of a post for each of the customers: theirs, as
// the post is now.
func recoCopies(t *testing.T, postID int64, who []int64) []int64 {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `INSERT INTO posts (author, customer_id, body, lang, media, status, plaza_id, plaza, topic, tag_items,
			lat, lng, area, publish_at, created_at, heat_views, heat_q, travel)
		SELECT p.author, c, p.body || ' ' || c, p.lang, p.media, p.status, p.plaza_id, p.plaza, p.topic, p.tag_items,
			p.lat, p.lng, p.area, p.publish_at, p.created_at, p.heat_views, p.heat_q, p.travel
		FROM posts p, unnest($2::bigint[]) c WHERE p.id=$1 RETURNING id`, postID, who)
	noErr(t, err)
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	noErr(t, rows.Err())
	staysHome(t, ids)
	return ids
}

// ownOnly has a city take nothing from past its circle: its "推荐" is of its
// own posts alone, whatever other tests left for its whole country to read.
func ownOnly(t *testing.T, plazaID int64) {
	t.Helper()
	ctx := context.Background()
	off := false
	var name string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT name FROM plazas WHERE id=$1`, plazaID).Scan(&name))
	noErr(t, testApp.SavePlaza(ctx, adminActor(t), plazaID, app.PlazaIn{Name: name, Names: map[string]string{}, Open: "on", HeatIn: &off}))
}

// placesOf is where each post is in a list.
func placesOf(list []app.FeedPost) map[int64]int {
	at := map[int64]int{}
	for i, f := range list {
		at[f.ID] = i
	}
	return at
}

// Three rings (§5, §6): the city's own; from the rest of the country what is
// of use anywhere in it, once enough people met it where it was written and
// it did no worse than its kind (RC8); from other countries what is of use
// anywhere, in a language the reader reads (RC15, RC16). Each says where it
// is from and why it is there. A city with few posts of its own is filled up
// from outside, and the page says where its own end (RC11).
func TestRecoRings(t *testing.T) {
	need(t)
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	_, ns := reachCity(t, p, p.cc, 1.35)
	_, fs := reachCity(t, p, p.cc, 9.5)
	_, xs := reachCity(t, p, otherCountry(t, p), -1.35)
	nearby, faraway, foreign, homebody := eater(t, ns), eater(t, fs), eater(t, xs), eater(t, fs)

	mine := []int64{recoPost(t, writer, s, "本城的早茶", ""), recoPost(t, writer, s, "本城的夜宵", "")}
	// 30 people met it and it did as well as its kind: tried and good
	const passed = `travel='country', heat_views=30, heat_q=100`
	nearOK := recoPost(t, nearby, ns, "全国通用的签证攻略", passed)
	farOK := recoPost(t, faraway, fs, "全国都用得上的报税日历", passed)
	few := recoPost(t, faraway, fs, "还没什么人看过", `travel='country', heat_views=29, heat_q=300`)
	weak := recoPost(t, faraway, fs, "看的人不少但不如同类", `travel='country', heat_views=40, heat_q=99`)
	stay := recoPost(t, faraway, fs, "只和那座城有关", `travel='local', heat_views=40, heat_q=300`)
	never := recoPost(t, faraway, fs, "求推荐，只在本城", `travel='local_only', heat_views=40, heat_q=300`)
	kept := recoPost(t, faraway, fs, "平台让它留在本城", passed+`, reach_mode='local'`)
	shy := recoPost(t, homebody, fs, "作者只给附近的人看", passed)
	tamper(t, `UPDATE community_profiles SET far_ok = false WHERE customer_id=$1`, homebody)
	anyZh := recoPost(t, foreign, xs, "哪里都用得上的收纳办法", `travel='any', lang='zh', heat_views=30, heat_q=100`)
	theirs := recoPost(t, foreign, xs, "只在那个国家有用", `travel='country', lang='zh', heat_views=30, heat_q=100`)

	list, by := plazaPostsIn(t, home, "rec", "zh")
	for name, id := range map[string]int64{"the city's first": mine[0], "the city's second": mine[1], "150 km away": nearOK, "1058 km away": farOK, "abroad": anyZh} {
		if by[id].ID == 0 {
			t.Fatalf("推荐: the post %s (%d) is not in the list of %d", name, id, len(list))
		}
	}
	for name, id := range map[string]int64{"met by 29": few, "worse than its kind": weak, "of its city": stay, "asking its city": never,
		"kept in its city by the platform": kept, "of a writer who keeps theirs at home": shy, "of use in another country only": theirs} {
		if by[id].ID != 0 {
			t.Fatalf("推荐: the post %s (%d) is in the list", name, id)
		}
	}
	// where each is from, and why it is there
	for _, id := range mine {
		if f := by[id]; f.Ring != "" || f.Why != "" || f.Far {
			t.Fatalf("the city's own: ring %q why %q far %v", f.Ring, f.Why, f.Far)
		}
	}
	// all three are more than 100 km away: their cards do not say where
	// they are from, nor how far (postPlaceKm)
	for id, ring := range map[int64]string{nearOK: "near", farOK: "country", anyZh: "world"} {
		if f := by[id]; f.Ring != ring || f.Why != "travel" || f.Far || f.Hot != "" || f.Km != nil || f.City != "" || f.Area != "" {
			t.Fatalf("from the ring %s: ring %q why %q far %v hot %q km %v city %q area %q", ring, f.Ring, f.Why, f.Far, f.Hot, f.Km, f.City, f.Area)
		}
	}
	// read from 67 km north of the middle, the one 150 km north is 83 km
	// away: with its city and how far
	_, from67 := plazaPostsAs(t, app.PostViewer{}, home, app.PlazaQuery{Tab: "rec", At: &app.LatLng{p.lat + 0.6, p.lng}})
	if f := from67[nearOK]; f.Ring != "near" || f.Km == nil || *f.Km < 79 || *f.Km > 87 || f.City == "" {
		t.Fatalf("83 km from the reader: ring %q km %v city %q", f.Ring, f.Km, f.City)
	}
	// one who does not read Chinese has nothing in it from abroad
	if _, by := plazaPostsIn(t, home, "rec", "en"); by[anyZh].ID != 0 || by[farOK].ID == 0 {
		t.Fatalf("read in English: from abroad in Chinese %v, of the country %v", by[anyZh].ID != 0, by[farOK].ID != 0)
	}
	// "附近" has the city's own alone
	if _, by := plazaPosts(t, home, "new"); len(by) != 2 || by[mine[0]].ID == 0 || by[mine[1]].ID == 0 {
		t.Fatalf("附近: %d posts; want the city's 2", len(by))
	}

	// twelve more of the country: two of the city's own are not half of
	// anything. They come among the first six, the page says where they end
	// (RC11), and the rest follows
	more := recoCopies(t, farOK, crowd(t, 12, false))
	// (other tests' posts that the whole country reads may be among them)
	list, end := recoRead(t, app.PostViewer{}, home, app.PlazaQuery{Lang: "zh"})
	at := placesOf(list)
	if len(list) < 17 {
		t.Fatalf("推荐 filled up: %d posts; want the city's 2, the 3 and the 12 at the least", len(list))
	}
	last := max(at[mine[0]], at[mine[1]])
	if last > 5 || end != last+1 {
		t.Fatalf("the city's own are at %d and %d, the page says they end at %d", at[mine[0]], at[mine[1]], end)
	}
	for _, f := range list[end:] {
		if f.Ring == "" {
			t.Fatalf("after the city's own ended: %d is one of them", f.ID)
		}
	}
	for _, id := range more {
		if _, ok := at[id]; !ok {
			t.Fatalf("post %d of the country is not in the list", id)
		}
	}
}

// What a reader has seen is not recommended again (RC52): met twice, or
// opened, a post is out of their "推荐" for 14 days; not out of "附近", nor
// of anyone else's list.
func TestRecoSeen(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	once, twice, opened, untouched := recoPost(t, writer, s, "见过一次", ""), recoPost(t, writer, s, "见过两次", ""),
		recoPost(t, writer, s, "点开过", ""), recoPost(t, writer, s, "没见过", "")
	ann, bob := eater(t, s), eater(t, s)
	me := app.PostViewer{CustomerID: ann}
	rec := func(v app.PostViewer) map[int64]app.FeedPost {
		t.Helper()
		_, by := plazaPostsAs(t, v, home, app.PlazaQuery{Tab: "rec"})
		return by
	}
	met := func(id int64, k string) {
		t.Helper()
		noErr(t, testApp.RecordPostEvents(ctx, ann, app.PostEventsIn{City: home, Events: []app.PostEvent{{ID: id, K: k, Src: "plaza"}}}))
	}
	met(once, "view")
	met(twice, "view")
	if by := rec(me); len(by) != 4 {
		t.Fatalf("each met once at the most: %d of 4 in 推荐", len(by))
	}
	met(twice, "view")
	met(opened, "open")
	by := rec(me)
	if by[once].ID == 0 || by[untouched].ID == 0 || by[twice].ID != 0 || by[opened].ID != 0 {
		t.Fatalf("推荐 after meeting one twice and opening one: once %v, untouched %v, twice %v, opened %v",
			by[once].ID != 0, by[untouched].ID != 0, by[twice].ID != 0, by[opened].ID != 0)
	}
	// 附近 has all four, and so has 推荐 of another reader and of one not signed in
	if _, by := plazaPostsAs(t, me, home, app.PlazaQuery{Tab: "new"}); len(by) != 4 {
		t.Fatalf("附近: %d of 4", len(by))
	}
	if by := rec(app.PostViewer{CustomerID: bob}); len(by) != 4 {
		t.Fatalf("another reader's 推荐: %d of 4", len(by))
	}
	if by := rec(app.PostViewer{}); len(by) != 4 {
		t.Fatalf("推荐 of one not signed in: %d of 4", len(by))
	}
	// fifteen days on they may be shown again
	tamper(t, `UPDATE post_seen SET day = current_date - 15 WHERE who = $1`, "c:"+strconv.FormatInt(ann, 10))
	if by := rec(me); len(by) != 4 {
		t.Fatalf("fifteen days on: %d of 4 in 推荐", len(by))
	}
}

// New posts are given readers (RC28–RC31, RC62): a place of every ten is a
// new post's, the eighth, and in a city with few posts the third as well,
// whatever its score; the first three of a customer's day, until 50 people
// met it. One that may travel and found too few readers at home in six hours
// is tried in the rest of the country, in those places alone (RC29).
func TestRecoTrial(t *testing.T) {
	need(t)
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	near, ns := reachCity(t, p, p.cc, 1.35)
	// fourteen posts of two days ago that many met and liked, of fourteen
	// writers: each scores 3 × 0.5 × 1.5 = 2.25
	const liked = `publish_at = now() - interval '2 days', created_at = now() - interval '2 days', heat_views = 60, heat_q = 300`
	writers := append([]int64{eater(t, s)}, crowd(t, 13, false)...)
	first := recoPost(t, writers[0], s, "两天前的好帖", liked)
	recoCopies(t, first, writers[1:])
	// a new one, met by nobody, its content given the middle mark:
	// (0.6 + 0.5 × 0.8) × 1 × 1.5 = 1.5, the last by its score
	fresh := recoPost(t, writer, s, "刚发的第一条", "")
	read := func(plaza int64) ([]app.FeedPost, map[int64]int) {
		t.Helper()
		list, _ := recoRead(t, app.PostViewer{}, plaza, app.PlazaQuery{})
		return list, placesOf(list)
	}
	list, at := read(home)
	if len(list) != 15 || at[fresh] != 2 {
		t.Fatalf("a city with few posts: the new post is at place %d of %d; want the third", at[fresh]+1, len(list))
	}
	// with 55 posts in a week the city is no longer short: the eighth alone
	recoCopies(t, first, slices.Concat(writers, writers, writers[:12]))
	list, at = read(home)
	if len(list) != 55 || at[fresh] != 7 {
		t.Fatalf("a city with posts enough: the new post is at place %d of %d; want the eighth", at[fresh]+1, len(list))
	}
	// the first three of a customer's day: the newest first, one in each ten;
	// the fourth is where its score puts it, after all that score more
	second, third, fourth := recoPost(t, writer, s, "刚发的第二条", ""), recoPost(t, writer, s, "刚发的第三条", ""), recoPost(t, writer, s, "刚发的第四条", "")
	list, at = read(home)
	if at[third] != 7 || at[second] != 17 || at[fresh] != 27 || at[fourth] < 54 {
		t.Fatalf("four of a day: the third at %d, the second at %d, the first at %d (the eighth of each ten), the fourth at %d of %d",
			at[third]+1, at[second]+1, at[fresh]+1, at[fourth]+1, len(list))
	}
	// met by 50 it has had its share: its place is the next one's
	tamper(t, `UPDATE posts SET heat_views = 50 WHERE id=$1`, third)
	if _, at = read(home); at[second] != 7 || at[fresh] != 17 {
		t.Fatalf("the third met by 50: the second at %d, the first at %d", at[second]+1, at[fresh]+1)
	}

	// 150 km away: twelve of that city's own, liked as above
	there := append([]int64{eater(t, ns)}, crowd(t, 11, false)...)
	recoCopies(t, recoPost(t, there[0], ns, "那座城两天前的好帖", liked), there[1:])
	// of use anywhere in the country, seven hours out and met by ten: tried
	// there, in a new post's place (the third: that city is short of posts)
	// (of another writer: these are the first three of their day)
	other := eater(t, s)
	tried := recoPost(t, other, s, "全国通用，七小时了没几个人看", `travel='country', publish_at = now() - interval '7 hours', heat_views = 10`)
	early := recoPost(t, other, s, "全国通用，才发一小时", `travel='country', publish_at = now() - interval '1 hour', heat_views = 10`)
	local := recoPost(t, other, s, "只和本城有关，七小时了", `publish_at = now() - interval '7 hours', heat_views = 10`)
	list, at = read(near)
	if f := list[2]; f.ID != tried || f.Ring != "near" || f.Why != "travel" {
		t.Fatalf("tried 150 km away: place 3 has %d (ring %q, why %q); want %d", f.ID, f.Ring, f.Why, tried)
	}
	if _, ok := at[early]; ok {
		t.Fatal("an hour out, it is tried past its city already")
	}
	if _, ok := at[local]; ok {
		t.Fatal("a post of its city alone is tried past it")
	}
	// met by 50 and no better than four in five of its kind: not shown there
	tamper(t, `UPDATE posts SET heat_views = 50, heat_q = 80 WHERE id=$1`, tried)
	if _, at = read(near); at[tried] != 0 {
		t.Fatalf("tried and found wanting, it is shown there, at place %d", at[tried]+1)
	}
	// as good as its kind: one of that city's list by its score (1 × 0.9 ×
	// 1.2 = 1.08, under the twelve at 2.25), no longer in a new post's place
	tamper(t, `UPDATE posts SET heat_q = 100 WHERE id=$1`, tried)
	// (other tests' posts that the whole country reads may be among them)
	if list, at = read(near); at[tried] < 12 || list[at[tried]].Why != "travel" || list[2].ID == tried || list[7].ID == tried {
		t.Fatalf("tried and good: at place %d of %d there; want it after that city's twelve", at[tried]+1, len(list))
	}
}

// A reading goes on from what was found when it began (RC65): ten after
// ten, none twice, nothing new in between; what was taken down since is
// left out. The pool is its reader's alone, and after half an hour it is
// made again without what the reading showed.
func TestRecoPool(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	// 25 posts of 25 writers
	writers := append([]int64{eater(t, s)}, crowd(t, 24, false)...)
	one0 := recoPost(t, writers[0], s, "城里的动态", "")
	all := append([]int64{one0}, recoCopies(t, one0, writers[1:])...)
	if len(all) != 25 {
		t.Fatalf("%d posts written", len(all))
	}
	ann, bob := eater(t, s), eater(t, s)
	me := app.PostViewer{CustomerID: ann}
	batch := func(v app.PostViewer, cursor string) *app.PlazaPage {
		t.Helper()
		page, err := a.PlazaFeed(ctx, v, home, app.PlazaQuery{Cursor: cursor})
		noErr(t, err)
		return page
	}
	ids := func(page *app.PlazaPage) []int64 {
		var out []int64
		for _, f := range page.Posts {
			out = append(out, f.ID)
		}
		return out
	}
	one := batch(me, "")
	if len(one.Posts) != 10 || !one.More || one.Cursor == "" {
		t.Fatalf("the first ten: %d, more %v, cursor %q", len(one.Posts), one.More, one.Cursor)
	}
	// a post that goes out now is not of this reading
	late := recoPost(t, writer, s, "读到一半才发的", "")
	two := batch(me, one.Cursor)
	if len(two.Posts) != 10 || !two.More || two.Cursor != one.Cursor {
		t.Fatalf("the next ten: %d, more %v, the same reading %v", len(two.Posts), two.More, two.Cursor == one.Cursor)
	}
	shown := append(ids(one), ids(two)...)
	var left []int64
	for _, id := range all {
		if !slices.Contains(shown, id) {
			left = append(left, id)
		}
	}
	if len(left) != 5 || slices.Contains(shown, late) {
		t.Fatalf("twenty shown, each once: %d of the 25 left; the late one among those shown %v", len(left), slices.Contains(shown, late))
	}
	// one of the five left is taken down: the last batch has four
	tamper(t, `UPDATE posts SET status = 'removed' WHERE id=$1`, left[0])
	three := batch(me, one.Cursor)
	if got := ids(three); len(got) != 4 || three.More || slices.Contains(got, left[0]) || slices.Contains(got, late) {
		t.Fatalf("the last of the reading: %v, more %v; want the four of %v still out", got, three.More, left[1:])
	}
	// a new reading has the late one
	if _, by := plazaPostsAs(t, me, home, app.PlazaQuery{Tab: "rec"}); by[late].ID == 0 || len(by) != 25 {
		t.Fatalf("a new reading: %d posts, the late one %v", len(by), by[late].ID != 0)
	}
	// another reader with ann's cursor starts a reading of their own
	if page := batch(app.PostViewer{CustomerID: bob}, one.Cursor); page.Cursor == one.Cursor || len(page.Posts) != 10 {
		t.Fatalf("bob with ann's cursor: the same reading %v, %d posts", page.Cursor == one.Cursor, len(page.Posts))
	}
	// half an hour on the pool is made again, without what the reading showed
	again := batch(me, "")
	tamper(t, `UPDATE reco_pools SET made_at = now() - interval '31 minutes' WHERE token=$1`, again.Cursor)
	next := batch(me, again.Cursor)
	if next.Cursor == again.Cursor || len(next.Posts) != 10 {
		t.Fatalf("half an hour on: the same pool %v, %d posts", next.Cursor == again.Cursor, len(next.Posts))
	}
	for _, id := range ids(next) {
		if slices.Contains(ids(again), id) {
			t.Fatalf("half an hour on: post %d is shown again", id)
		}
	}
	rest := batch(me, next.Cursor)
	if len(rest.Posts) != 5 || rest.More {
		t.Fatalf("the rest of it: %d, more %v; want the 5 of 25 not shown", len(rest.Posts), rest.More)
	}
}

// What is over is not recommended, nor among what is hot (RC26): a meetup
// held is still in "附近", where the newest come first whatever they are.
func TestRecoOver(t *testing.T) {
	need(t)
	c := newMeetupCity(t)
	heatRules(t, nil)
	m, err := c.start(t, meetupHost(t), nil)
	noErr(t, err)
	if m.PostID == 0 {
		t.Fatalf("the meetup's post: %+v", m)
	}
	tamper(t, `UPDATE posts SET heat = 50 WHERE id=$1`, m.PostID)
	in := func(tab string) bool {
		t.Helper()
		_, by := plazaPosts(t, c.plaza, tab)
		return by[m.PostID].ID != 0
	}
	if !in("rec") || !in("hot") || !in("new") {
		t.Fatalf("a meetup to come: in 推荐 %v, 热门 %v, 附近 %v", in("rec"), in("hot"), in("new"))
	}
	tamper(t, `UPDATE meetups SET closes_at = now() - interval '4 hours', starts_at = now() - interval '3 hours', ends_at = now() - interval '1 hour' WHERE id=$1`, m.ID)
	if in("rec") || in("hot") || !in("new") {
		t.Fatalf("a meetup held: in 推荐 %v, 热门 %v, 附近 %v", in("rec"), in("hot"), in("new"))
	}
}

// A post with coupons and nothing else is over once none of them is left
// (RC26): no longer recommended nor among what is hot, still in "附近". One
// with something else on it stays. Where the newest of a city are mostly
// such posts (its stores post a coupon a day), what was written before them
// is recommended all the same.
func TestRecoSpent(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	var batch int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, kind, source, name, currency, value, valid_days, total_quota)
		VALUES ('platform', 'platform_free', 'manual', '三张券', 'PHP', 100, 7, 3) RETURNING id`).Scan(&batch))
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE coupon_batches SET status = 'ended' WHERE id=$1`, batch)
	})
	before := recoPost(t, writer, s, "十天前写的", `publish_at = now() - interval '10 days'`)
	dealer := eater(t, s)
	deal := recoPost(t, dealer, s, "三张券", `cards = jsonb_build_array(jsonb_build_object('k', 'coupon', 'id', $2::bigint)), heat = 50`, batch)
	both := recoPost(t, eater(t, s), s, "券和商品", `cards = jsonb_build_array(jsonb_build_object('k', 'coupon', 'id', $2::bigint),
		jsonb_build_object('k', 'item', 'id', 1)), heat = 50`, batch)
	in := func(tab string) [3]bool {
		t.Helper()
		_, by := plazaPosts(t, home, tab)
		return [3]bool{by[before].ID != 0, by[deal].ID != 0, by[both].ID != 0}
	}
	if rec, hot, near := in("rec"), in("hot"), in("new"); rec != [3]bool{true, true, true} || hot != [3]bool{false, true, true} || near != [3]bool{true, true, true} {
		t.Fatalf("a coupon to be had (the old post, the coupon, the coupon with an item): 推荐 %v, 热门 %v, 附近 %v", rec, hot, near)
	}
	tamper(t, `UPDATE coupon_batches SET issued_count = 3 WHERE id=$1`, batch)
	if rec, hot, near := in("rec"), in("hot"), in("new"); rec != [3]bool{true, false, true} || hot != [3]bool{false, false, true} || near != [3]bool{true, true, true} {
		t.Fatalf("none of the coupon left: 推荐 %v, 热门 %v, 附近 %v", rec, hot, near)
	}
	// 450 more of them, all newer than the post of ten days ago: more than
	// two readings of the newest hold
	tamper(t, `INSERT INTO posts (author, customer_id, body, lang, status, plaza_id, plaza, lat, lng, area, publish_at, created_at, cards)
		SELECT p.author, p.customer_id, p.body || ' ' || i, p.lang, p.status, p.plaza_id, p.plaza, p.lat, p.lng, p.area,
			p.publish_at - i * interval '1 minute', p.created_at, p.cards
		FROM posts p, generate_series(1, 450) i WHERE p.id=$1`, deal)
	var gone []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_agg(id) FROM posts WHERE customer_id=$1`, dealer).Scan(&gone))
	if len(gone) != 451 {
		t.Fatalf("%d posts with the coupon", len(gone))
	}
	_, by := plazaPosts(t, home, "rec")
	if by[before].ID == 0 || by[both].ID == 0 {
		t.Fatalf("推荐 of a city with 451 coupons gone and two other posts: the post of ten days ago in it %v, the one with an item %v",
			by[before].ID != 0, by[both].ID != 0)
	}
	for _, id := range gone {
		if by[id].ID != 0 {
			t.Fatalf("post %d, a coupon none of which is left, is recommended", id)
		}
	}
}

// "热门" has three lists (RC33): the city's (with what is hot enough to be
// read there), the whole country's, and what is read everywhere, from abroad
// too in a language the reader reads. A city that takes nothing from afar
// has its own alone. "附近" may be read the nearest first.
func TestHotScopes(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	far, fs := reachCity(t, p, p.cc, 9.5)
	abroad, _ := reachCity(t, p, otherCountry(t, p), -1.35)
	fans := crowd(t, 6, false)
	hot := func(body string) int64 {
		t.Helper()
		id := recoPost(t, writer, s, body, `lang='zh'`)
		did(t, "comment", id, fans)
		return id
	}
	// 6 comments of 20: 120, the first tier, 100 km further
	around, country, world := hot("周边热门"), hot("全国热门"), hot("各地热门")
	theirs := recoPost(t, eater(t, fs), fs, "那座城自己的热门", "")
	did(t, "comment", theirs, fans)
	runHeat(t)
	noErr(t, a.SetPostReach(ctx, admin, country, app.ReachIn{Do: "manual", Scope: "country", Days: 1}))
	noErr(t, a.SetPostReach(ctx, admin, world, app.ReachIn{Do: "manual", Scope: "world", Days: 1}))
	// pushed for a day: taken back with the test, or every city another test
	// makes meanwhile would have them among what is hot
	t.Cleanup(func() {
		for _, id := range []int64{country, world} {
			if err := a.SetPostReach(context.Background(), admin, id, app.ReachIn{Do: "auto"}); err != nil {
				t.Errorf("post %d back to where its heat takes it: %v", id, err)
			}
		}
	})
	list := func(plaza int64, scope, lang string) map[int64]app.FeedPost {
		t.Helper()
		_, by := plazaPostsAs(t, app.PostViewer{}, plaza, app.PlazaQuery{Tab: "hot", Scope: scope, Lang: lang})
		return by
	}
	want := func(what string, by map[int64]app.FeedPost, in ...int64) {
		t.Helper()
		for _, id := range []int64{around, country, world, theirs} {
			if got := by[id].ID != 0; got != slices.Contains(in, id) {
				t.Fatalf("%s: post %d there %v, want %v", what, id, got, !got)
			}
		}
	}
	// at home all three are the city's own
	want("at home, 本城", list(home, "city", "zh"), around, country, world)
	want("at home, 全国", list(home, "country", "zh"), country, world)
	want("at home, 各地", list(home, "world", "zh"), world)
	// 1058 km away in the country
	page, err := a.PlazaFeed(ctx, app.PostViewer{}, far, app.PlazaQuery{Tab: "hot"})
	noErr(t, err)
	if !slices.Equal(page.HotScopes, []string{"city", "country", "world"}) {
		t.Fatalf("the lists of 热门: %v", page.HotScopes)
	}
	want("1058 km away, 本城", list(far, "city", "zh"), theirs, country, world)
	want("1058 km away, 全国", list(far, "country", "zh"), country, world)
	want("1058 km away, 各地", list(far, "world", "zh"), world)
	// across the border: what is read everywhere, by those who read it
	want("abroad, 本城", list(abroad, "city", "zh"), world)
	want("abroad, 全国", list(abroad, "country", "zh"))
	want("abroad, 各地", list(abroad, "world", "zh"), world)
	want("abroad, 各地, read in English", list(abroad, "world", "en"))
	// a city that takes nothing from afar
	ownOnly(t, far)
	page, err = a.PlazaFeed(ctx, app.PostViewer{}, far, app.PlazaQuery{Tab: "hot", Scope: "country"})
	noErr(t, err)
	if !slices.Equal(page.HotScopes, []string{"city"}) || len(page.Posts) != 0 {
		t.Fatalf("a city that takes nothing from afar: lists %v, %d posts of the country", page.HotScopes, len(page.Posts))
	}
	want("a city that takes nothing from afar, 本城", list(far, "city", "zh"), theirs)

	// "附近" the nearest first: from where the reader is
	north := newStore(t, false)
	p.in(t, north, 0.3)
	nearer, further := recoPost(t, eater(t, north), north, "北边 33 公里", ""), recoPost(t, eater(t, s), s, "市中心", "")
	from := app.LatLng{p.lat + 0.35, p.lng}
	sorted, _ := plazaPostsAs(t, app.PostViewer{}, home, app.PlazaQuery{Tab: "new", Sort: "near", At: &from})
	at := placesOf(sorted)
	if at[nearer] != 0 || at[further] == 0 {
		t.Fatalf("附近, the nearest first, read 39 km north: the post 33 km north at %d, one of the middle at %d", at[nearer]+1, at[further]+1)
	}
	newest, _ := plazaPostsAs(t, app.PostViewer{}, home, app.PlazaQuery{Tab: "new", At: &from})
	if newest[0].ID != further {
		t.Fatalf("附近, the newest first: %d leads; want the last written %d", newest[0].ID, further)
	}
}
