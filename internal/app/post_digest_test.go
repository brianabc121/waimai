package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// met has a reader meet posts in a city's plaza, as the page tells it: a
// customer, or a device when nobody is signed in.
func met(t *testing.T, who int64, device string, city int64, ids ...int64) {
	t.Helper()
	ev := make([]app.PostEvent, len(ids))
	for i, id := range ids {
		ev[i] = app.PostEvent{ID: id, K: "view", Src: "plaza"}
	}
	noErr(t, testApp.RecordPostEvents(context.Background(), who, app.PostEventsIn{Device: device, City: city, Events: ev}))
}

// opsReader is an account of the platform: its looks count for nobody.
func opsReader(t *testing.T) int64 {
	t.Helper()
	id, _ := customer(t)
	_, err := testApp.DB.Exec(context.Background(), `UPDATE customers SET ops_at = now(), phone = 'ops:' || id WHERE id=$1`, id)
	noErr(t, err)
	return id
}

func cityName(t *testing.T, plazaID int64) string {
	t.Helper()
	var name string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT name FROM plazas WHERE id=$1`, plazaID).Scan(&name))
	return name
}

// What a writer is told of who met a post (docs/PLAZA_RECO_DESIGN.md RC73):
// the people signed in, its city's and the others apart, with the cities
// they read in; and while it is new and short of its first readers, how
// many of them it has (RC28, RC31).
//
// By hand, for the first post: 3 readers in its city and 2 in the city 150
// km away met it: 5 people, 2 of them outside, in 1 city. A reader not
// signed in, the writer and an account of the platform looked too: none of
// them is counted. With 45 more it has its 50 and is no longer on trial.
func TestMyHeatSeen(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	near, _ := reachCity(t, p, p.cc, 1.35)
	post := func(body string) int64 {
		t.Helper()
		sp, err := customerPost(t, writer, s, body+" "+word("s"))
		noErr(t, err)
		return sp.ID
	}
	a, b, c, d := post("今天的第一条"), post("今天的第二条"), post("今天的第三条"), post("今天的第四条")
	// the second went out two days ago
	_, err := testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '2 days' WHERE id=$1`, b)
	noErr(t, err)
	readers := crowd(t, 5, false)
	for _, r := range readers[:3] {
		met(t, r, "", home, a)
	}
	for _, r := range readers[3:] {
		met(t, r, "", near, a)
	}
	met(t, 0, "dev"+strings.ReplaceAll(uniq("x"), "-", ""), near, a)
	met(t, writer, "", home, a)
	met(t, opsReader(t), "", near, a)

	read := func() (*app.MyHeat, map[int64]app.MyHeatPost) {
		t.Helper()
		mine, err := testApp.MyHeatOf(ctx, writer)
		noErr(t, err)
		byID := map[int64]app.MyHeatPost{}
		for _, hp := range mine.Posts {
			byID[hp.ID] = hp
		}
		return mine, byID
	}
	mine, by := read()
	if mine.TrialViews != 50 || mine.TrialHours != 24 || len(mine.Posts) != 4 {
		t.Fatalf("the list: %d people in %d hours, %d posts; want 50 in 24, 4", mine.TrialViews, mine.TrialHours, len(mine.Posts))
	}
	if got := by[a]; got.Seen != 5 || got.SeenFar != 2 || got.SeenCityN != 1 || !slices.Equal(got.SeenCities, []string{cityName(t, near)}) || !got.Trial {
		t.Fatalf("the first post: seen %d, far %d, cities %v (%d), trial %v; want 5, 2, the one near, on trial",
			got.Seen, got.SeenFar, got.SeenCities, got.SeenCityN, got.Trial)
	}
	// out for two days: its first day is over; the third of the day has its
	// place, the fourth has not (RC30); nobody met them
	for id, want := range map[int64]bool{b: false, c: true, d: false} {
		if got := by[id]; got.Trial != want || got.Seen != 0 || got.SeenFar != 0 || len(got.SeenCities) != 0 {
			t.Fatalf("post %d: trial %v, want %v; seen %d, far %d, cities %v", id, got.Trial, want, got.Seen, got.SeenFar, got.SeenCities)
		}
	}

	// the worker counts the same people
	runHeat(t)
	var views int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT heat_views FROM posts WHERE id=$1`, a).Scan(&views))
	if views != 5 {
		t.Fatalf("the worker counted %d people, want 5", views)
	}
	// 44 more of its city: 49, one short; the 50th ends the trial, whether
	// the worker has counted them or not
	more := crowd(t, 45, false)
	for _, r := range more[:44] {
		met(t, r, "", home, a)
	}
	if _, by = read(); by[a].Seen != 49 || by[a].SeenFar != 2 || !by[a].Trial {
		t.Fatalf("one short: %+v", by[a])
	}
	met(t, more[44], "", home, a)
	if _, by = read(); by[a].Seen != 50 || by[a].SeenFar != 2 || by[a].Trial {
		t.Fatalf("the 50th: %+v", by[a])
	}
	runHeat(t)
	if _, by = read(); by[a].Seen != 50 || by[a].Trial {
		t.Fatalf("the 50th, after a run: %+v", by[a])
	}
	// seen only by people not signed in elsewhere: no city is named
	met(t, 0, "dev"+strings.ReplaceAll(uniq("y"), "-", ""), near, c)
	if _, by = read(); by[c].Seen != 0 || by[c].SeenCityN != 0 || len(by[c].SeenCities) != 0 {
		t.Fatalf("met by a reader not signed in: %+v", by[c])
	}
}

// yesterday moves all that was kept today about some posts a day back.
func yesterday(t *testing.T, ids ...int64) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`UPDATE post_seen SET day = day - 1 WHERE post_id = ANY($1) AND day = current_date`,
		`UPDATE post_city_daily SET day = day - 1 WHERE post_id = ANY($1) AND day = current_date`,
		`UPDATE post_stats_daily SET day = day - 1 WHERE post_id = ANY($1) AND day = current_date`,
		`UPDATE post_likes SET created_at = created_at - interval '1 day' WHERE post_id = ANY($1)`,
		`UPDATE post_comments SET created_at = created_at - interval '1 day' WHERE post_id = ANY($1)`,
	} {
		_, err := testApp.DB.Exec(ctx, q, ids)
		noErr(t, err)
	}
}

// digests reads what a writer was told of their days: the keys and the
// words, the oldest first.
func digests(t *testing.T, customerID int64) (keys, bodies []string, args []map[string]string) {
	t.Helper()
	noErr(t, rowsOf(t, `SELECT msg_key, body, msg_args FROM customer_messages WHERE customer_id=$1 AND msg_key LIKE 'community.digest%' ORDER BY id`,
		[]any{customerID}, func(scan func(...any) error) error {
			var k, b string
			var a map[string]string
			if err := scan(&k, &b, &a); err != nil {
				return err
			}
			keys, bodies, args = append(keys, k), append(bodies, b), append(args, a)
			return nil
		}))
	return keys, bodies, args
}

// rowsOf runs a query and hands each row to f.
func rowsOf(t *testing.T, q string, args []any, f func(scan func(...any) error) error) error {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}

// A line a day at most tells a writer what the day before brought (RC74),
// and nothing when nobody met their posts.
//
// By hand, for the first writer, yesterday: the post A was met by readers
// 1–5 in its city, the post B by readers 4–7, two of them (6, 7) in the city
// 150 km away: 2 posts, 7 people, 2 cities. A reader not signed in and an
// account of the platform looked at A as well: not counted. A got 3 likes
// and 2 comments from others, a comment of the writer's own and one the
// platform took down (not counted); a fourth like came today (not
// yesterday's): 3 likes, 2 comments.
// The second writer's post was met by 1 reader in its city, who did nothing
// more: 1 post, 1 person, no word of likes. The third writer's post was met
// by nobody yesterday (one reader today): nothing is said.
//
// The store is told of its own posts the same way (§25.5), in the
// platform's notes to it. Its post was met yesterday by readers 1 and 2 in
// its city and reader 7 in the other: 1 post, 3 people, 2 cities (an account
// of the platform looked too: not counted). Readers 1 and 2 liked it and
// reader 1 commented; the store answered him, which is not a comment it
// received: 2 likes, 1 comment.
func TestPostDigest(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	near, _ := reachCity(t, p, p.cc, 1.35)
	post := func(who int64, body string) int64 {
		t.Helper()
		sp, err := customerPost(t, who, s, body+" "+word("d"))
		noErr(t, err)
		return sp.ID
	}
	second, third := eater(t, s), eater(t, s)
	a, b := post(writer, "昨天的第一条"), post(writer, "昨天的第二条")
	one, none := post(second, "只有一个人看到"), post(third, "昨天没人看到")
	r := crowd(t, 7, false)
	for _, who := range r[:5] {
		met(t, who, "", home, a)
	}
	for _, who := range r[3:5] {
		met(t, who, "", home, b)
	}
	for _, who := range r[5:] {
		met(t, who, "", near, b)
	}
	met(t, 0, "dev"+strings.ReplaceAll(uniq("x"), "-", ""), home, a)
	met(t, opsReader(t), "", home, a)
	met(t, r[0], "", home, one)
	did(t, "like", a, r[:3])
	did(t, "comment", a, r[:3])
	did(t, "comment", a, []int64{writer})
	_, err := testApp.DB.Exec(ctx, `UPDATE post_comments SET status = 'removed' WHERE post_id=$1 AND customer_id=$2`, a, r[2])
	noErr(t, err)
	shop := storePost(t, s, "店里昨天的动态 "+uniq("d"))
	for _, who := range r[:2] {
		met(t, who, "", home, shop)
	}
	met(t, r[6], "", near, shop)
	met(t, opsReader(t), "", home, shop)
	did(t, "like", shop, r[:2])
	did(t, "comment", shop, r[:1])
	_, err = testApp.DB.Exec(ctx, `INSERT INTO post_comments (post_id, author, brand_id, body, status, chars)
		SELECT id, 'brand', brand_id, '谢谢喜欢，欢迎再来', 'published', 9 FROM posts WHERE id = $1`, shop)
	noErr(t, err)
	yesterday(t, a, b, one, shop)
	// today's: a like, and the one reader of the third writer
	did(t, "like", a, r[3:4])
	met(t, r[1], "", home, none)

	// the day is not told yet, whatever other tests left
	_, err = testApp.DB.Exec(ctx, `DELETE FROM post_digest_days WHERE day = current_date - 1`)
	noErr(t, err)
	n, err := testApp.RunPostDigest(ctx)
	noErr(t, err)
	if n < 2 {
		t.Fatalf("told %d writers, want the two of this test at least", n)
	}
	keys, bodies, args := digests(t, writer)
	if !slices.Equal(keys, []string{"community.digest_c"}) || bodies[0] != "昨天你的 2 条动态被 2 个城市的 7 人看到，收到 3 个赞、2 条评论。" {
		t.Fatalf("the first writer was told: %v %v", keys, bodies)
	}
	if got := args[0]; got["posts"] != "2" || got["people"] != "7" || got["cities"] != "2" || got["likes"] != "3" || got["comments"] != "2" {
		t.Fatalf("the first writer's numbers: %v", got)
	}
	if keys, bodies, _ = digests(t, second); !slices.Equal(keys, []string{"community.digest_v"}) || bodies[0] != "昨天你的 1 条动态被 1 人看到。" {
		t.Fatalf("the second writer was told: %v %v", keys, bodies)
	}
	if keys, _, _ = digests(t, third); len(keys) != 0 {
		t.Fatalf("the third writer was told: %v", keys)
	}
	// it is a message of theirs, with no push, that leads to their record
	var kind, link string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT kind, link FROM customer_messages WHERE customer_id=$1 AND msg_key = 'community.digest_c'`, writer).Scan(&kind, &link))
	if kind != "community" || link != "/me/community" {
		t.Fatalf("the message: %s %s", kind, link)
	}
	// once a day: a second look tells nobody
	if n, err = testApp.RunPostDigest(ctx); err != nil || n != 0 {
		t.Fatalf("a second look: %d %v", n, err)
	}
	if keys, _, _ = digests(t, writer); len(keys) != 1 {
		t.Fatalf("the first writer was told %d times", len(keys))
	}
	var told, stores int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT told, stores FROM post_digest_days WHERE day = current_date - 1`).Scan(&told, &stores))
	if told < 2 || stores < 1 {
		t.Fatalf("the day says %d writers and %d stores were told", told, stores)
	}
	// the store's line, once
	if notes := storeNotes(t, s); !slices.Equal(notes, []string{"昨天店铺的 1 条动态被 2 个城市的 3 人看到，收到 2 个赞、1 条评论。在“店铺动态”里能看到每条动态是从哪里被看到的。"}) {
		t.Fatalf("the store was told: %v", notes)
	}
}
