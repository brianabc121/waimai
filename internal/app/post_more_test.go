package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// "更多推荐" under a post (docs/PLAZA_RECO_DESIGN.md RC70, RC71): what is
// like it comes first, then the rest of its city; ten at a time; without
// signing in the first ten.
//
// By hand. The post is about two things, the tags X (0.8) and Y (0.3), and
// a customer wrote it about a store. In its city there are:
//
//	T1  about X (0.9)                    shares X: least(0.9, 0.8) = 0.8
//	S1  about the same store             0.6
//	T2  about X (0.5)                    0.5
//	W2, W1  the writer's 4th and 5th newest other posts: 0.4 each
//	        (the three newest, W5 W4 W3, are above on the page already)
//	T3  about Y (1.0)                    shares Y: least(1.0, 0.3) = 0.3
//	N1  about nothing in common, heat 50
//	N2 … N7  nothing in common, no heat: the newest first
//
// The order is T1, S1, T2, W2, then T3 before W1 (two of one writer are not
// side by side), N1, and N7 … N2: 13 in all. The first ten end at N5.
func TestPostMore(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	// the tests share a database and a few made-up countries: what an
	// earlier one left within this city's circle would be in this list too.
	// It is taken out of the plaza, as nothing reads it any more
	tamper(t, `UPDATE posts SET plaza = 'out' WHERE plaza = 'in' AND abs(lat - $1) < 3 AND abs(lng - $2) < 6`, p.lat, p.lng)
	var brand int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brand))
	var tags []int32
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT array_agg(id ORDER BY id) FROM (SELECT id FROM reco_tags ORDER BY id LIMIT 2) x`).Scan(&tags))
	x, y := tags[0], tags[1]
	// each is written by the writer, who took the community's rules, and
	// handed to whose it is to be
	post := func(who int64, body string) int64 {
		t.Helper()
		sp, err := customerPost(t, writer, s, body+" "+word("m"))
		noErr(t, err)
		// what the rules made of its words is not this test's
		tamper(t, `DELETE FROM post_tags WHERE post_id=$1`, sp.ID)
		if who != writer {
			tamper(t, `UPDATE posts SET customer_id = $2 WHERE id=$1`, sp.ID, who)
		}
		return sp.ID
	}
	tag := func(id int64, tagID int32, w float64) {
		t.Helper()
		tamper(t, `INSERT INTO post_tags (post_id, tag_id, w) VALUES ($1, $2, $3)`, id, tagID, w)
	}
	others := crowd(t, 11, false)
	// two with a page of their own: one whose card is read, one to block
	others[8], others[9] = eater(t, s), eater(t, s)
	// the oldest first: what is written later is newer
	n := make([]int64, 8)
	for i := 2; i <= 7; i++ {
		n[i] = post(others[i], "别的事")
	}
	n[1] = post(others[1], "别的事，很多人看")
	tamper(t, `UPDATE posts SET heat = 50 WHERE id=$1`, n[1])
	w := make([]int64, 6)
	for i := 1; i <= 5; i++ {
		w[i] = post(writer, "作者的另一条")
	}
	t1, t2, t3, s1 := post(others[8], "同一个话题"), post(others[9], "同一个话题，沾点边"), post(others[10], "第二个话题"), post(others[0], "同一家店")
	base := post(writer, "这一条")
	tag(base, x, 0.8)
	tag(base, y, 0.3)
	tag(t1, x, 0.9)
	tag(t2, x, 0.5)
	tag(t3, y, 1)
	tamper(t, `UPDATE posts SET tag_brand_id = $2 WHERE id = ANY($1)`, []int64{base, s1}, brand)

	ids := func(page *app.PostMorePage) []int64 {
		out := make([]int64, len(page.Posts))
		for i, p := range page.Posts {
			out[i] = p.ID
		}
		return out
	}
	want := []int64{t1, s1, t2, w[2], t3, w[1], n[1], n[7], n[6], n[5], n[4], n[3], n[2]}
	// the page shows the writer's three newest above
	above, err := testApp.PostOthers(ctx, app.PostViewer{}, base)
	noErr(t, err)
	if len(above) != 3 || above[0].ID != w[5] || above[1].ID != w[4] || above[2].ID != w[3] {
		t.Fatalf("TA 的其他动态: %+v", above)
	}

	// not signed in: the first ten, and the rest for those who sign in
	page, err := testApp.PostMore(ctx, app.PostViewer{}, base, 0, 0, nil)
	noErr(t, err)
	if got := ids(page); !slices.Equal(got, want[:10]) || page.More || !page.SignIn {
		t.Fatalf("not signed in: %v more %v sign in %v\nwant %v", got, page.More, page.SignIn, want[:10])
	}
	if page, err = testApp.PostMore(ctx, app.PostViewer{}, base, 10, 0, nil); err != nil || len(page.Posts) != 0 || !page.SignIn {
		t.Fatalf("not signed in, further down: %+v %v", page, err)
	}
	// signed in: ten, then the rest
	reader := app.PostViewer{CustomerID: eater(t, s)}
	page, err = testApp.PostMore(ctx, reader, base, 0, 0, nil)
	noErr(t, err)
	if got := ids(page); !slices.Equal(got, want[:10]) || !page.More || page.SignIn {
		t.Fatalf("signed in: %v more %v sign in %v\nwant %v", got, page.More, page.SignIn, want[:10])
	}
	page, err = testApp.PostMore(ctx, reader, base, 10, 0, nil)
	noErr(t, err)
	if got := ids(page); !slices.Equal(got, want[10:]) || page.More || page.SignIn {
		t.Fatalf("signed in, the next: %v more %v\nwant %v", got, page.More, want[10:])
	}
	if page.Posts[0].Author.Name == "" || len(page.Posts[0].Body) == 0 {
		t.Fatalf("a card of the list: %+v", page.Posts[0])
	}

	// where a card is: said to one who reads it from its own city, and to
	// one within 100 km of it (0.75° north: 83 km); not to one further away
	// (1.35° north: 150 km), nor to one who reads a city that far (brian
	// 2026-12-27: past 100 km a post does not say where it is)
	home := plazaOf(t, s)
	places := func(from int64, at *app.LatLng) (said, not int) {
		t.Helper()
		page, err := testApp.PostMore(ctx, reader, base, 0, from, at)
		noErr(t, err)
		if got := ids(page); !slices.Equal(got, want[:10]) {
			t.Fatalf("read from %d at %v: %v\nwant %v", from, at, got, want[:10])
		}
		for _, c := range page.Posts {
			switch {
			case c.Km != nil:
				t.Fatalf("a card of the list says how far: %+v", c)
			case c.Area != "" && c.City != "":
				said++
			case c.Area == "" && c.City == "":
				not++
			default:
				t.Fatalf("a card of the list says half of where it is: area %q city %q", c.Area, c.City)
			}
		}
		return said, not
	}
	if said, not := places(0, nil); said != 10 || not != 0 {
		t.Fatalf("opened from a link: %d cards say where they are, %d do not", said, not)
	}
	if said, not := places(home, nil); said != 10 || not != 0 {
		t.Fatalf("read from its own city: %d cards say where they are, %d do not", said, not)
	}
	if said, not := places(home, &app.LatLng{p.lat + 0.75, p.lng}); said != 10 || not != 0 {
		t.Fatalf("read 83 km away: %d cards say where they are, %d do not", said, not)
	}
	if said, not := places(home, &app.LatLng{p.lat + 1.35, p.lng}); said != 0 || not != 10 {
		t.Fatalf("read 150 km away: %d cards say where they are, %d do not", said, not)
	}
	fs := newStore(t, false)
	p.cityAt(t, fs, uniq("Far"), 1.35)
	if said, not := places(plazaOf(t, fs), nil); said != 0 || not != 10 {
		t.Fatalf("read from a city 150 km away: %d cards say where they are, %d do not", said, not)
	}

	// what the reader opened is not recommended again (RC52), what was
	// taken down is not there, and whom the reader blocked is not theirs to see
	noErr(t, testApp.RecordPostEvents(ctx, reader.CustomerID, app.PostEventsIn{Events: []app.PostEvent{{ID: t1, K: "open", Src: "plaza"}}}))
	noErr(t, testApp.Block(ctx, reader.CustomerID, handleOf(t, others[9]), true))
	tamper(t, `UPDATE posts SET status = 'removed' WHERE id=$1`, s1)
	page, err = testApp.PostMore(ctx, reader, base, 0, 0, nil)
	noErr(t, err)
	left := []int64{w[2], t3, w[1], n[1], n[7], n[6], n[5], n[4], n[3], n[2]}
	if got := ids(page); !slices.Equal(got, left) || page.More {
		t.Fatalf("opened, blocked and taken down: %v more %v\nwant %v", got, page.More, left)
	}
	// the writer's page closed to others: their other posts are no longer
	// first for being theirs, and none is shown above
	pv, err := testApp.PrivacyOf(ctx, writer)
	noErr(t, err)
	pv.Visibility = "self"
	_, err = testApp.SavePrivacy(ctx, writer, *pv)
	noErr(t, err)
	if above, err = testApp.PostOthers(ctx, reader, base); err != nil || len(above) != 0 {
		t.Fatalf("TA 的其他动态 of a closed page: %+v %v", above, err)
	}
	page, err = testApp.PostMore(ctx, reader, base, 0, 0, nil)
	noErr(t, err)
	if got := ids(page); len(got) != 10 || got[0] != t3 || got[1] != n[1] || !page.More {
		t.Fatalf("the writer's page closed: %v more %v", got, page.More)
	}

	// a post that is a coupon and nothing else is over once none of the
	// coupon is left (RC26): in the list while there is one to be had
	var batch int64
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, kind, source, name, currency, value, valid_days, total_quota)
		VALUES ('platform', 'platform_free', 'manual', '三张券', 'PHP', 100, 7, 3) RETURNING id`).Scan(&batch))
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE coupon_batches SET status = 'ended' WHERE id=$1`, batch)
	})
	deal := post(others[2], "三张券")
	tamper(t, `UPDATE posts SET cards = jsonb_build_array(jsonb_build_object('k', 'coupon', 'id', $2::bigint)), heat = 80 WHERE id=$1`, deal, batch)
	page, err = testApp.PostMore(ctx, reader, base, 0, 0, nil)
	noErr(t, err)
	if got := ids(page); got[0] != t3 || got[1] != deal || got[2] != n[1] {
		t.Fatalf("a coupon to be had: %v, want %d, %d, %d first", got, t3, deal, n[1])
	}
	tamper(t, `UPDATE coupon_batches SET issued_count = 3 WHERE id=$1`, batch)
	page, err = testApp.PostMore(ctx, reader, base, 0, 0, nil)
	noErr(t, err)
	if got := ids(page); got[0] != t3 || got[1] != n[1] || slices.Contains(got, deal) {
		t.Fatalf("none of the coupon left: %v, want %d, %d first and no %d", got, t3, n[1], deal)
	}

	// it is chosen among the city's newest 300 and its hottest 100. With 300
	// newer posts in the city, an old one is found for its heat (N1), not
	// for being there (N2)
	tamper(t, `INSERT INTO posts (author, customer_id, body, lang, status, plaza_id, plaza, lat, lng, area, publish_at, created_at)
		SELECT p.author, ($2::bigint[])[1 + i % 5], p.body || ' ' || i, p.lang, p.status, p.plaza_id, p.plaza, p.lat, p.lng, p.area,
			now() + i * interval '1 second', p.created_at
		FROM posts p, generate_series(1, 300) i WHERE p.id=$1`, n[3], others[3:8])
	all := []int64{}
	for off := 0; off < 400; off += 10 {
		page, err = testApp.PostMore(ctx, reader, base, off, 0, nil)
		noErr(t, err)
		all = append(all, ids(page)...)
		if !page.More {
			break
		}
	}
	if len(all) != 200 || all[0] != n[1] || slices.Contains(all, n[2]) || slices.Contains(all, t3) {
		t.Fatalf("a city with 300 newer posts: %d in the list, the first %d (want the hot one, %d); the old ones %d and %d in it: %v, %v",
			len(all), all[0], n[1], n[2], t3, slices.Contains(all, n[2]), slices.Contains(all, t3))
	}

	// what is about the same things, or was liked by the same people, is
	// found whatever its age (第三批中, RC81). N2 shares a keyword with the
	// post: 0.5. T3 shares a tag with it (0.3), and those who liked the
	// post liked T3 as well (0.6 alike): 0.9. They lead, then the hot one
	var kw int64
	noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO reco_keywords (word, shown) VALUES ($1, $1) RETURNING id`, word("kw")).Scan(&kw))
	tamper(t, `INSERT INTO post_keywords (post_id, kw_id) VALUES ($1, $3), ($2, $3)`, base, n[2], kw)
	tamper(t, `INSERT INTO post_similar (post_id, other_id, sim, common) VALUES ($1, $2, 0.6, 5)`, base, t3)
	t.Cleanup(func() { tamper(t, `DELETE FROM post_similar WHERE post_id=$1`, base) })
	page, err = testApp.PostMore(ctx, reader, base, 0, 0, nil)
	noErr(t, err)
	if got := ids(page); got[0] != t3 || got[1] != n[2] || got[2] != n[1] {
		t.Fatalf("found by what they are about and by who liked them: %v, want %d, %d, %d first", got, t3, n[2], n[1])
	}

	// a post nobody may see has no list; nor is there one past the end
	_, err = testApp.PostMore(ctx, reader, s1, 0, 0, nil)
	wantCode(t, err, "POST_NOT_FOUND")
	_, err = testApp.PostMore(ctx, reader, base, 201, 0, nil)
	wantCode(t, err, "VALIDATION")
}
