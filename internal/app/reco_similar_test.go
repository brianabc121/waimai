package app_test

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// "喜欢这条的人还喜欢" and 相关追推 against the database
// (docs/PLAZA_RECO_DESIGN.md RC79–RC81, §25.7). The numbers are worked out
// by hand; the formulas alone are in reco_similar_internal_test.go.

// simOf is how alike a post is kept to be to another (0: not at all), and
// by how many people.
func simOf(t *testing.T, a, b int64) (float64, int) {
	t.Helper()
	var s float64
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT coalesce(max(sim), 0), coalesce(max(common), 0) FROM post_similar
		WHERE post_id=$1 AND other_id=$2`, a, b).Scan(&s, &n))
	return s, n
}

// Which posts are alike, counted from who liked both (RC81).
func TestPostSimilar(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	t.Cleanup(func() {
		tamper(t, `DELETE FROM post_similar`)
		tamper(t, `UPDATE post_attribution SET similar_until = NULL`)
	})
	a := recoPost(t, writer, s, "带娃去 Tagaytay 一日游", "")
	b := recoPost(t, eater(t, s), s, "Tagaytay 看火山湖，这三家餐厅景最好", "")
	c := recoPost(t, eater(t, s), s, "红烧肉不放一滴水的做法", "")
	p := crowd(t, 8, false)
	run := func(mode int) {
		t.Helper()
		_, err := testApp.PostSimilarAt(ctx, time.Now(), mode)
		noErr(t, err)
	}
	is := func(what string, x, y int64, want float64, people int) {
		t.Helper()
		for _, pair := range [][2]int64{{x, y}, {y, x}} {
			if got, n := simOf(t, pair[0], pair[1]); math.Abs(got-want) > 0.0006 || n != people {
				t.Fatalf("%s: %d to %d is %.4f by %d people, want %.4f by %d", what, pair[0], pair[1], got, n, want, people)
			}
		}
	}
	// A is liked by 1–5, B by 1, 2, 3 and 6, C by 4 and 5:
	// A and B 3 ÷ √(5 × 4) = 0.6708; A and C share two people, too few
	did(t, "like", a, p[:5])
	did(t, "like", b, []int64{p[0], p[1], p[2], p[5]})
	did(t, "like", c, p[3:5])
	run(1)
	is("three liked both", a, b, 0.6708, 3)
	is("two liked both", a, c, 0, 0)
	is("none liked both", b, c, 0, 0)
	// an account of the platform's likes both: it does not count
	tamper(t, `UPDATE customers SET ops_at = now(), phone = 'ops:' || id WHERE id=$1`, p[6])
	did(t, "like", a, p[6:7])
	did(t, "like", b, p[6:7])
	run(1)
	is("an account of the platform's", a, b, 0.6708, 3)
	// a new customer likes both, half a person: A 5.5, B 4.5, both 3.5:
	// 3.5 ÷ √24.75 = 0.7035, by four
	fresh := crowd(t, 1, true)
	did(t, "like", a, fresh)
	did(t, "like", b, fresh)
	run(1)
	is("with a new customer", a, b, 0.7035, 4)
	// keeping a post and reading one with care count as liking it does:
	// the eighth keeps A and reads B. A 6.5, B 5.5, both 4.5:
	// 4.5 ÷ √35.75 = 4.5 ÷ 5.9791 = 0.7526, by five
	did(t, "save", a, p[7:8])
	did(t, "read", b, p[7:8])
	run(1)
	is("kept and read", a, b, 0.7526, 5)
	// the first two follow each other: half a person each among those who
	// liked both. 0.5 + 0.5 + 1 + 0.5 + 1 = 3.5: 3.5 ÷ 5.9791 = 0.5854
	tamper(t, `INSERT INTO customer_follows (follower_id, target_id) VALUES ($1, $2), ($2, $1)`, p[0], p[1])
	run(1)
	is("two friends among them", a, b, 0.5854, 5)

	// between two days' countings only the posts with something new are
	// counted for. D is liked by the third, the sixth and the eighth: all
	// three liked B (5.5): 3 ÷ √(3 × 5.5) = 3 ÷ 4.0620 = 0.7385; two of
	// them liked A, too few. What A and B were stays
	d := recoPost(t, eater(t, s), s, "Tagaytay 的民宿", "")
	did(t, "like", d, []int64{p[2], p[5], p[7]})
	run(-1)
	is("a new post", d, b, 0.7385, 3)
	is("a new post and A", d, a, 0, 0)
	is("what was counted before", a, b, 0.5854, 5)
	// counted for all posts again: what is the same is not written again (PF16)
	places := func() (all []string) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT array_agg(post_id || '-' || other_id || ' ' || ctid ORDER BY post_id, other_id) FROM post_similar WHERE $1 IN (post_id, other_id)`, b).Scan(&all))
		return all
	}
	run(1)
	was := places()
	run(1)
	if now := places(); len(was) != 4 || !slices.Equal(now, was) {
		t.Fatalf("counted again with nothing new: %v, was %v", now, was)
	}
	did(t, "like", d, p[1:2])
	run(1)
	// four of D's people, all of whom liked B: 4 ÷ √(4 × 5.5) = 0.8528
	is("one more like", d, b, 0.8528, 4)
	if now := places(); slices.Equal(now, was) || !slices.Equal(now[:1], was[:1]) {
		t.Fatalf("one more like: %v, was %v", now, was)
	}
	tamper(t, `DELETE FROM post_likes WHERE post_id=$1 AND customer_id=$2`, d, p[1])
	// a like taken back leaves no mark to count anew by: it has stopped
	// counting by the day's first counting, which is of all posts
	tamper(t, `DELETE FROM post_likes WHERE post_id=$1 AND customer_id=$2`, d, p[5])
	run(1)
	is("a like taken back, the next day", d, b, 0, 0)
	// a post whose heat was made up is alike to none
	tamper(t, `UPDATE posts SET heat_gamed_at = now() WHERE id=$1`, b)
	run(1)
	is("a post with made-up heat", a, b, 0, 0)
}

// feedOf reads a batch of a reader's "推荐": the first of a reading, or the
// next after cursor.
func feedOf(t *testing.T, who, plazaID int64, cursor string) *app.PlazaPage {
	t.Helper()
	page, err := testApp.PlazaFeed(context.Background(), app.PostViewer{CustomerID: who, Lang: "zh"}, plazaID, app.PlazaQuery{Tab: "rec", Lang: "zh", Cursor: cursor})
	noErr(t, err)
	return page
}

// chasedOf are the posts of a batch that are there for being like a post
// the reader just did something with, as their cards say.
func chasedOf(t *testing.T, page *app.PlazaPage, act string) []int64 {
	t.Helper()
	var ids []int64
	for _, f := range page.Posts {
		if f.Reason != "like" {
			continue
		}
		if f.ReasonTag != act || f.Via != "rec:like" {
			t.Fatalf("a card like a post just %s: reason %q %q via %q", act, f.Reason, f.ReasonTag, f.Via)
		}
		ids = append(ids, f.ID)
	}
	return ids
}

// 相关追推 (RC79, RC80): a reader likes a post, and the next batches bring
// posts like it from beyond what was found for them: two a batch, six of
// one post in all; two of them passed over and it brings no more.
func TestRecoChase(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	// a pool takes the city's ten newest (and the best five beside): what
	// is like the post is older than those, and comes by being like it alone
	t.Cleanup(app.SetRecoCity(10, 5))
	seed := recoPost(t, writer, s, "带娃去 Tagaytay 一日游", "")
	tagaytay, daytrip := word("tagaytay"), word("daytrip")
	facets(t, seed, map[string]float64{"weekend": 1}, tagaytay, daytrip)
	var like []int64
	for i := 0; i < 7; i++ {
		id := recoPost(t, eater(t, s), s, "Tagaytay 看火山湖", "publish_at = now() - interval '2 days'")
		facets(t, id, map[string]float64{"weekend": 1}, tagaytay)
		like = append(like, id)
	}
	// and the city writes more than he reads here: none of them comes to
	// him as one of the city's newest
	first := recoPost(t, eater(t, s), s, "今天吃什么", "")
	facets(t, first, nil)
	recoCopies(t, first, crowd(t, 74, false))
	in := func(page *app.PlazaPage, of []int64) []int64 {
		var ids []int64
		for _, f := range page.Posts {
			if slices.Contains(of, f.ID) {
				ids = append(ids, f.ID)
			}
		}
		return ids
	}
	// nothing liked: none of them is among the ten
	jie := eater(t, s)
	page := feedOf(t, jie, home, "")
	if len(page.Posts) != 10 || len(in(page, like)) != 0 || len(chasedOf(t, page, "like")) != 0 {
		t.Fatalf("before the like: %d posts, %v of those like it", len(page.Posts), in(page, like))
	}
	// he likes the post: the next ten have two like it, said to be so
	_, err := testApp.LikePost(ctx, jie, seed, true)
	noErr(t, err)
	var brought []int64
	page = feedOf(t, jie, home, "")
	got := chasedOf(t, page, "like")
	if len(got) != 2 || !slices.Equal(got, in(page, like)) {
		t.Fatalf("after the like: %v said to be like it, %v of those like it in the batch", got, in(page, like))
	}
	brought = append(brought, got...)
	// "为什么推荐这条" says which post, first
	why, err := testApp.PostWhyOf(ctx, app.PostViewer{CustomerID: jie, Lang: "zh"}, got[0], home, nil)
	noErr(t, err)
	if len(why.Reasons) == 0 || why.Reasons[0].K != "like" || why.Reasons[0].Tag != "like" || why.Reasons[0].Word != "带娃去 Tagaytay 一日游…" {
		t.Fatalf("why: %+v", why.Reasons)
	}
	// two more with each batch, six in all: the seventh it does not bring
	for i := 0; i < 5; i++ {
		page = feedOf(t, jie, home, page.Cursor)
		got := chasedOf(t, page, "like")
		if !slices.Equal(got, in(page, like)) || len(got) > 2 {
			t.Fatalf("batch %d: %v said to be like it, %v of those like it", i+2, got, in(page, like))
		}
		brought = append(brought, got...)
	}
	slices.Sort(brought)
	if len(brought) != 6 || len(slices.Compact(slices.Clone(brought))) != 6 {
		t.Fatalf("one post brings six: %v", brought)
	}
	var kept []int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT brought FROM customer_recent_acts WHERE customer_id=$1 AND post_id=$2`, jie, seed).Scan(&kept))
	slices.Sort(kept)
	if !slices.Equal(kept, brought) {
		t.Fatalf("what the post brought is kept: %v, shown %v", kept, brought)
	}

	// 陈太太 keeps the post: two like it, "和你刚收藏的相似". She passes
	// both over, and it brings no more (RC80)
	chen := eater(t, s)
	_, err = testApp.SavePost(ctx, chen, seed, true)
	noErr(t, err)
	page = feedOf(t, chen, home, "")
	got = chasedOf(t, page, "save")
	if len(got) != 2 {
		t.Fatalf("after keeping it: %v", got)
	}
	metVia(t, chen, "", home, "view", "plaza", "rec:like", got...)
	page = feedOf(t, chen, home, page.Cursor)
	if n := in(page, like); len(n) != 0 {
		t.Fatalf("two passed over: the next batch still has %v", n)
	}
	// 小林 reads it with care ("和你刚看的相似"), passes one over and opens
	// the other: it goes on
	lin := eater(t, s)
	metVia(t, lin, "", home, "read", "detail", "", seed)
	page = feedOf(t, lin, home, "")
	got = chasedOf(t, page, "read")
	if len(got) != 2 {
		t.Fatalf("after reading it: %v", got)
	}
	noErr(t, testApp.RecordPostEvents(ctx, lin, app.PostEventsIn{City: home, Events: []app.PostEvent{
		{ID: got[0], K: "view", Src: "plaza", Via: "rec:like"}, {ID: got[1], K: "view", Src: "plaza", Via: "rec:like"},
		{ID: got[1], K: "open", Src: "plaza", Via: "rec:like"}}}))
	page = feedOf(t, lin, home, page.Cursor)
	if n := chasedOf(t, page, "read"); len(n) != 2 {
		t.Fatalf("one passed over, one opened: the next batch has %v", n)
	}
	// half an hour later the post brings nothing
	dan := eater(t, s)
	_, err = testApp.LikePost(ctx, dan, seed, true)
	noErr(t, err)
	tamper(t, `UPDATE customer_recent_acts SET at = now() - interval '31 minutes' WHERE customer_id=$1`, dan)
	if page = feedOf(t, dan, home, ""); len(in(page, like)) != 0 {
		t.Fatalf("31 minutes after the like: %v", in(page, like))
	}
	// nor does a like taken back
	eve := eater(t, s)
	_, err = testApp.LikePost(ctx, eve, seed, true)
	noErr(t, err)
	_, err = testApp.LikePost(ctx, eve, seed, false)
	noErr(t, err)
	if page = feedOf(t, eve, home, ""); len(in(page, like)) != 0 {
		t.Fatalf("a like taken back: %v", in(page, like))
	}
}

// What the pool has anyway and is like the post (of its tag, and good)
// says so as well: two of a batch, the others as they would be.
func TestRecoChasePool(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	seed := recoPost(t, writer, s, "带娃去 Tagaytay 一日游", "")
	facets(t, seed, map[string]float64{"weekend": 1}, word("tagaytay"))
	// three good posts of its tag (30 people met each and it did 1.2 times
	// as well as its kind), one of its tag that did badly (0.8), four of
	// another kind
	var good []int64
	for i := 0; i < 3; i++ {
		id := recoPost(t, eater(t, s), s, "周末去哪玩", "heat_views = 40, heat_q = 120")
		facets(t, id, map[string]float64{"weekend": 1})
		good = append(good, id)
	}
	poor := recoPost(t, eater(t, s), s, "周末哪也没去", "heat_views = 40, heat_q = 80")
	facets(t, poor, map[string]float64{"weekend": 1})
	for i := 0; i < 4; i++ {
		id := recoPost(t, eater(t, s), s, "红烧肉不放一滴水的做法", "heat_views = 40, heat_q = 120")
		facets(t, id, map[string]float64{"cooking": 1})
	}
	jie := eater(t, s)
	// he opened the post before he liked it: it is not shown to him again
	metVia(t, jie, "", home, "open", "plaza", "", seed)
	_, err := testApp.LikePost(ctx, jie, seed, true)
	noErr(t, err)
	page := feedOf(t, jie, home, "")
	if len(page.Posts) != 8 {
		t.Fatalf("eight posts: %d", len(page.Posts))
	}
	got := chasedOf(t, page, "like")
	if len(got) != 2 || !slices.Contains(good, got[0]) || !slices.Contains(good, got[1]) {
		t.Fatalf("two of the three good ones are said to be like it: %v (the good ones %v)", got, good)
	}
	// the third good one and the poor one are of a kind he reads: said as
	// that is said (RC67)
	for _, f := range page.Posts {
		if (f.ID == poor || slices.Contains(good, f.ID) && !slices.Contains(got, f.ID)) && (f.Reason != "tag" || f.ReasonTag != "周末去哪") {
			t.Fatalf("post %d of his kind: reason %q %q", f.ID, f.Reason, f.ReasonTag)
		}
	}
}

// "喜欢这条的人还喜欢" (RC81): what those who liked a post of the reader's
// last few liked as well is found for them, counts in how well it fits
// them, and says so.
func TestRecoAlike(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	t.Cleanup(app.SetRecoCity(10, 5))
	seed := recoPost(t, writer, s, "带娃去 Tagaytay 一日游", "")
	tagaytay := word("tagaytay")
	facets(t, seed, map[string]float64{"weekend": 1}, tagaytay)
	// an old post of a kind she does not read, good where it was read
	// (quality 2.0), of use for a long time: 20 days old, it is not among
	// the city's ten newest nor the best five of two weeks
	other := recoPost(t, eater(t, s), s, "猫咪绝育后的护理", "publish_at = now() - interval '20 days', life = 'ever', heat_views = 40, heat_q = 200")
	facets(t, other, map[string]float64{"pets": 1})
	// the city's newest: twelve of yesterday that are of use for a day,
	// worth little (quality 0.6)
	first := recoPost(t, eater(t, s), s, "今天停水", "publish_at = now() - interval '30 hours', life = 'fast', content_score = 0")
	facets(t, first, nil)
	tamper(t, `UPDATE posts SET life = 'fast', content_score = 0 WHERE id = ANY($1)`, recoCopies(t, first, crowd(t, 11, false)))
	t.Cleanup(func() {
		tamper(t, `DELETE FROM post_similar WHERE post_id = ANY($1) OR other_id = ANY($1)`, []int64{seed, other})
	})

	mei := eater(t, s)
	metVia(t, mei, "", home, "open", "plaza", "", seed)
	_, err := testApp.LikePost(ctx, mei, seed, true)
	noErr(t, err)
	// the half hour in which the post brings others is over: what follows
	// is by who liked it alone
	tamper(t, `UPDATE customer_recent_acts SET at = now() - interval '40 minutes' WHERE customer_id=$1`, mei)
	at := func(page *app.PlazaPage, id int64) int {
		return slices.IndexFunc(page.Posts, func(f app.FeedPost) bool { return f.ID == id })
	}
	if page := feedOf(t, mei, home, ""); at(page, other) >= 0 {
		t.Fatalf("nothing says the old post is alike: it is at place %d", at(page, other)+1)
	}
	// half of those who liked the one liked the other: it is found for
	// her. Its tag says nothing to her (0), it has no keywords, and it is
	// 0.5 alike to her last post: (0.5 × 0 + 0.2 × 0.5) ÷ 0.7 = 0.1429,
	// liking 0.6 + 1.6 × 0.1429 = 0.8286; 2.0 × 0.8286 × 0.138 × 1.5 = 0.34
	// against the newest's 0.6 × 0.6 × 0.177 × 1.5 = 0.10: it leads
	tamper(t, `INSERT INTO post_similar (post_id, other_id, sim, common) VALUES ($1, $2, 0.5, 6), ($2, $1, 0.5, 6)`, seed, other)
	page := feedOf(t, mei, home, "")
	if at(page, other) != 0 {
		t.Fatalf("the post those who liked hers liked: at place %d, want the first", at(page, other)+1)
	}
	if f := page.Posts[0]; f.Reason != "alike" || f.ReasonTag != tagaytay || f.Via != "rec:alike" {
		t.Fatalf("its card: reason %q %q via %q, want alike %q rec:alike", f.Reason, f.ReasonTag, f.Via, tagaytay)
	}
	why, err := testApp.PostWhyOf(ctx, app.PostViewer{CustomerID: mei, Lang: "zh"}, other, home, nil)
	noErr(t, err)
	if !slices.ContainsFunc(why.Reasons, func(l app.WhyLine) bool { return l.K == "alike" && l.Word == tagaytay }) {
		t.Fatalf("why: %+v", why.Reasons)
	}
	// a reader who did nothing with that post is not shown it
	if page := feedOf(t, eater(t, s), home, ""); at(page, other) >= 0 {
		t.Fatalf("another reader is shown it at place %d", at(page, other)+1)
	}
	// less alike than a card says so of (0.1): found all the same, without the words
	tamper(t, `UPDATE post_similar SET sim = 0.1 WHERE post_id = ANY($1)`, []int64{seed, other})
	page = feedOf(t, mei, home, "")
	if i := at(page, other); i < 0 || page.Posts[i].Reason != "" || page.Posts[i].Via != "rec:alike" {
		t.Fatalf("a little alike: place %d, %+v", i+1, page.Posts)
	}
}

// A reader's last few posts: the heavier of what was done with one stays,
// the newest are kept, and what is undone goes.
func TestTasteRecent(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	recoRulesAs(t, `{"alike_recent": 3}`)
	var posts []int64
	for i := 0; i < 4; i++ {
		posts = append(posts, recoPost(t, eater(t, s), s, "周末去哪玩", ""))
	}
	ann := eater(t, s)
	last := func() map[int64]string {
		t.Helper()
		rows, err := testApp.DB.Query(ctx, `SELECT post_id, act FROM customer_recent_acts WHERE customer_id=$1`, ann)
		noErr(t, err)
		defer rows.Close()
		out := map[int64]string{}
		for rows.Next() {
			var id int64
			var act string
			noErr(t, rows.Scan(&id, &act))
			out[id] = act
		}
		noErr(t, rows.Err())
		return out
	}
	want := func(what string, w map[int64]string) {
		t.Helper()
		got := last()
		if len(got) != len(w) {
			t.Fatalf("%s: %v, want %v", what, got, w)
		}
		for id, act := range w {
			if got[id] != act {
				t.Fatalf("%s: %v, want %v", what, got, w)
			}
		}
	}
	// opening a post is not enough; reading it with care is
	metVia(t, ann, "", home, "open", "plaza", "", posts[0])
	want("opened", map[int64]string{})
	metVia(t, ann, "", home, "read", "detail", "", posts[0])
	want("read", map[int64]string{posts[0]: "read"})
	// liked (3 points) outweighs read (2), kept (4) outweighs liked
	_, err := testApp.LikePost(ctx, ann, posts[0], true)
	noErr(t, err)
	want("liked", map[int64]string{posts[0]: "like"})
	_, err = testApp.SavePost(ctx, ann, posts[0], true)
	noErr(t, err)
	want("kept", map[int64]string{posts[0]: "save"})
	// the like taken back: it is still one she kept; no longer kept, it goes
	_, err = testApp.LikePost(ctx, ann, posts[0], false)
	noErr(t, err)
	want("the like taken back", map[int64]string{posts[0]: "save"})
	_, err = testApp.SavePost(ctx, ann, posts[0], false)
	noErr(t, err)
	want("no longer kept", map[int64]string{})
	// her own post is not one of them
	_, err = testApp.LikePost(ctx, writer, recoPost(t, writer, s, "我自己的", ""), true)
	noErr(t, err)
	var own int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM customer_recent_acts WHERE customer_id=$1`, writer).Scan(&own))
	if own != 0 {
		t.Fatalf("a writer's own post is one of their last: %d", own)
	}
	// the newest three are kept (the rules of this test)
	for _, id := range posts {
		_, err := testApp.LikePost(ctx, ann, id, true)
		noErr(t, err)
		tamper(t, `UPDATE customer_recent_acts SET at = at - interval '1 minute' WHERE customer_id=$1`, ann)
	}
	want("four liked", map[int64]string{posts[1]: "like", posts[2]: "like", posts[3]: "like"})
	// "不感兴趣" of one: it goes
	noErr(t, testApp.PostFeedback(ctx, ann, posts[3], "post", 0, true))
	want("one turned down", map[int64]string{posts[1]: "like", posts[2]: "like"})
	// "按我的兴趣推荐" switched off: nothing is kept, and nothing is written
	off := false
	_, err = testApp.SaveRecoMine(ctx, ann, app.RecoMineIn{On: &off}, "zh")
	noErr(t, err)
	want("switched off", map[int64]string{})
	_, err = testApp.LikePost(ctx, ann, posts[0], true)
	noErr(t, err)
	want("liked while off", map[int64]string{})
}

// The board's "相似的人和相似的内容" row: what was shown for being like a
// post the reader just did something with, and what those who liked their
// posts liked, together.
func TestRecoBoardAlike(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	// the country is this test's alone, whatever others left in it
	tamper(t, `UPDATE posts SET plaza = 'out' WHERE plaza = 'in' AND plaza_id IN (SELECT id FROM plazas WHERE country_code = $1)`, p.cc)
	tamper(t, `UPDATE post_seen SET via = '' WHERE via <> '' AND city IN (SELECT id FROM plazas WHERE country_code = $1)`, p.cc)
	a := recoPost(t, writer, s, "带娃去 Tagaytay 一日游", "")
	b := recoPost(t, eater(t, s), s, "Tagaytay 看火山湖", "")
	c := recoPost(t, eater(t, s), s, "Tagaytay 的民宿", "")
	r := crowd(t, 2, false)
	// one reader met A among the city's own and B for being like it; the
	// other met B and C by who liked what they liked: 1 and 3
	metVia(t, r[0], "", home, "view", "plaza", "rec:city", a)
	metVia(t, r[0], "", home, "view", "plaza", "rec:like", b)
	metVia(t, r[1], "", home, "view", "plaza", "rec:alike", b, c)
	got, err := testApp.RecoBoardOf(ctx, p.cc, true)
	noErr(t, err)
	if want := []app.RecoBoardSrc{{Via: "city", Views: 1}, {Via: "follow", Views: 0}, {Via: "country", Views: 0}, {Via: "hot", Views: 0},
		{Via: "world", Views: 0}, {Via: "trial", Views: 0}, {Via: "fresh", Views: 0}, {Via: "alike", Views: 3}}; !slices.Equal(got.Sources, want) {
		t.Fatalf("where it comes from: %+v, want %+v", got.Sources, want)
	}
}
