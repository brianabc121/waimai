package app_test

import (
	"context"
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// What each reader likes, against the database (docs/PLAZA_RECO_DESIGN.md
// §8, §10.3–§10.5): what each thing done writes, that two readers of one
// city are shown its posts in another order, that the next ten go by what
// was done with the last, "不感兴趣" in its three kinds, and the reader's own
// page. The strengths and the liking are worked out by hand in
// reco_taste_internal_test.go.

// facets gives a post its tags (by code, with their shares) and keywords
// by hand: what the tagging would have found.
func facets(t *testing.T, postID int64, tags map[string]float64, words ...string) []int64 {
	t.Helper()
	ctx := context.Background()
	tamper(t, `DELETE FROM post_tags WHERE post_id=$1`, postID)
	tamper(t, `DELETE FROM post_keywords WHERE post_id=$1`, postID)
	for code, w := range tags {
		tamper(t, `INSERT INTO post_tags (post_id, tag_id, w) SELECT $1, id, $3 FROM reco_tags WHERE code=$2`, postID, code, w)
	}
	var ids []int64
	for _, w := range words {
		var id int64
		noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO reco_keywords (word, shown) VALUES ($1, $1)
			ON CONFLICT (word) DO UPDATE SET off = false RETURNING id`, w).Scan(&id))
		tamper(t, `INSERT INTO post_keywords (post_id, kw_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, postID, id)
		ids = append(ids, id)
	}
	return ids
}

func tagID(t *testing.T, code string) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM reco_tags WHERE code=$1`, code).Scan(&id))
	return id
}

// interest is a line of a reader's interests as it is kept.
type interest struct {
	long, recent, now float64
	skips, nowSkips   int
	under             int64
	found             bool
}

func interestOf(t *testing.T, who int64, kind string, ref int64) interest {
	t.Helper()
	var i interest
	err := testApp.DB.QueryRow(context.Background(), `SELECT w_long, w_recent, now_w, skips, now_skips, coalesce(under, 0) FROM customer_interests
		WHERE customer_id=$1 AND kind=$2 AND ref_id=$3`, who, kind, ref).Scan(&i.long, &i.recent, &i.now, &i.skips, &i.nowSkips, &i.under)
	if err != nil && err.Error() != "no rows in result set" {
		noErr(t, err)
	}
	i.found = err == nil
	return i
}

func affinityOf(t *testing.T, who int64, kind string, ref int64) float64 {
	t.Helper()
	var w float64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT coalesce((SELECT w FROM customer_affinity WHERE customer_id=$1 AND kind=$2 AND ref_id=$3), 0)`,
		who, kind, ref).Scan(&w))
	return w
}

func about(got, want float64) bool { return math.Abs(got-want) < 0.01 }

// Each thing a reader does with a post is written to their interests in
// the request it is done in (RC42, RC78): to each tag and each keyword of
// the post, in both ledgers and in "now". The design's own sample (§8.4):
// opening (+1), reading (+2) and liking (+3) a post make 6 on each.
func TestTasteWrites(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	post := recoPost(t, writer, s, "带娃去 Tagaytay 一日游", "")
	kws := facets(t, post, map[string]float64{"weekend": 0.6, "kids": 0.4}, word("tagaytay"), word("daytrip"))
	weekend, kids := tagID(t, "weekend"), tagID(t, "kids")
	ann := eater(t, s)
	met := func(who int64, id int64, k string) {
		t.Helper()
		noErr(t, testApp.RecordPostEvents(ctx, who, app.PostEventsIn{City: home, Events: []app.PostEvent{{ID: id, K: k, Src: "plaza"}}}))
	}
	each := func(what string, long, now float64) {
		t.Helper()
		for name, i := range map[string]interest{"周末去哪": interestOf(t, ann, "tag", weekend), "育儿上学": interestOf(t, ann, "tag", kids),
			"the first word": interestOf(t, ann, "kw", kws[0]), "the second word": interestOf(t, ann, "kw", kws[1])} {
			if !about(i.long, long) || !about(i.recent, long) || !about(i.now, now) {
				t.Fatalf("%s: %s has %v in the long ledger, %v in the recent one, %v now; want %v, %v, %v", what, name, i.long, i.recent, i.now, long, long, now)
			}
		}
	}
	met(ann, post, "view")
	if i := interestOf(t, ann, "tag", weekend); i.found {
		t.Fatalf("met in a list that is not 推荐: nothing is kept, got %+v", i)
	}
	met(ann, post, "open")
	each("opened", 1, 0.3)
	met(ann, post, "read")
	each("read", 3, 0.6)
	_, err := testApp.LikePost(ctx, ann, post, true)
	noErr(t, err)
	each("liked", 6, 1)
	// a word is kept under the heaviest tag of the post it was met on
	if i := interestOf(t, ann, "kw", kws[0]); i.under != weekend {
		t.Fatalf("the word is under tag %d, want 周末去哪 (%d)", i.under, weekend)
	}
	// its writer is closer by the like (3), and pictures by the reading and the like (2 + 3)
	if w, f := affinityOf(t, ann, "c", writer), affinityOf(t, ann, "f", 0); !about(w, 3) || !about(f, 5) {
		t.Fatalf("the writer %v (3), pictures %v (5)", w, f)
	}
	// each thing once a day for a post; a like taken back takes its points back
	met(ann, post, "open")
	met(ann, post, "read")
	each("opened and read again that day", 6, 1)
	_, err = testApp.LikePost(ctx, ann, post, false)
	noErr(t, err)
	each("the like taken back", 3, 1)
	_, err = testApp.LikePost(ctx, ann, post, true)
	noErr(t, err)
	each("liked again", 6, 1)
	// kept (+4), and let go; a comment (+4); passed on (+5); to the store from it (+3)
	_, err = testApp.SavePost(ctx, ann, post, true)
	noErr(t, err)
	each("kept", 10, 1)
	_, err = testApp.SavePost(ctx, ann, post, false)
	noErr(t, err)
	each("let go", 6, 1)
	_, err = testApp.AddComment(ctx, ann, post, app.CommentIn{Body: "路线很清楚，周末就去 " + word("c"), Lang: "zh"})
	noErr(t, err)
	each("commented", 10, 1)
	met(ann, post, "share")
	each("passed on", 15, 1)
	met(ann, post, "enter")
	each("went to the store from it", 18, 1)
	// following its writer from it (+3), who is closer by 6 more (3 the like, 4 the comment, 5 passing it on, 6)
	var handle string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, writer).Scan(&handle))
	_, err = testApp.FollowPerson(ctx, ann, handle, "post:"+strconv.FormatInt(post, 10), true)
	noErr(t, err)
	each("followed the writer from it", 21, 1)
	if w := affinityOf(t, ann, "c", writer); !about(w, 18) {
		t.Fatalf("the writer after a like, a comment, passing it on and following: %v (18)", w)
	}
	// pictures: the reading (2), the like (3), the comment (4), passing it on (5)
	if f := affinityOf(t, ann, "f", 0); !about(f, 14) {
		t.Fatalf("pictures after all of it: %v (14)", f)
	}
	// what the writer does with their own post says nothing of them
	met(writer, post, "open")
	if i := interestOf(t, writer, "tag", weekend); i.found {
		t.Fatalf("the writer's own post: %+v", i)
	}

	// thirty days on the long ledger has half left, the recent one a
	// thousandth (ten halvings): another post of the tag opened then makes
	// 21 ÷ 2 + 1 = 11.5 and 21 ÷ 1024 + 1 = 1.02; "now" starts again at 0.3
	tamper(t, `UPDATE customer_interests SET updated_at = now() - interval '30 days', now_at = now() - interval '30 days' WHERE customer_id=$1`, ann)
	second := recoPost(t, writer, s, "周末去 Tagaytay 看火山湖", "")
	facets(t, second, map[string]float64{"weekend": 1})
	met(ann, second, "open")
	if i := interestOf(t, ann, "tag", weekend); !about(i.long, 11.5) || !about(i.recent, 1.02) || !about(i.now, 0.3) {
		t.Fatalf("thirty days on, one more opened: long %v (11.5), recent %v (1.02), now %v (0.3)", i.long, i.recent, i.now)
	}
	if i := interestOf(t, ann, "tag", kids); !about(i.long, 21) {
		t.Fatalf("a line nothing was done with is kept as it was written: %v (21)", i.long)
	}

	// their own page lists what is kept: 周末去哪 before 育儿上学, the words under the first
	mine, err := testApp.RecoMineOf(ctx, ann, "zh")
	noErr(t, err)
	if !mine.On || len(mine.Tags) != 2 || mine.Tags[0].Name != "周末去哪" || mine.Tags[1].Name != "育儿上学" || len(mine.Tags[0].Words) != 2 || !mine.Tags[0].New {
		t.Fatalf("the reader's page: %+v", mine.Tags)
	}
	// switched off, all of it is thrown away at once, and nothing is kept from then on (RC69)
	off := false
	mine, err = testApp.SaveRecoMine(ctx, ann, app.RecoMineIn{On: &off}, "zh")
	noErr(t, err)
	if mine.On || len(mine.Tags) != 0 || interestOf(t, ann, "tag", weekend).found || affinityOf(t, ann, "c", writer) != 0 {
		t.Fatalf("switched off: %+v", mine)
	}
	third := recoPost(t, writer, s, "周末带娃去动物园", "")
	facets(t, third, map[string]float64{"weekend": 1})
	met(ann, third, "open")
	_, err = testApp.LikePost(ctx, ann, third, true)
	noErr(t, err)
	if interestOf(t, ann, "tag", weekend).found {
		t.Fatal("switched off: a like is kept all the same")
	}
	// on again it starts from nothing
	on := true
	_, err = testApp.SaveRecoMine(ctx, ann, app.RecoMineIn{On: &on}, "zh")
	noErr(t, err)
	_, err = testApp.SavePost(ctx, ann, third, true)
	noErr(t, err)
	if i := interestOf(t, ann, "tag", weekend); !about(i.long, 4) {
		t.Fatalf("on again, one post kept: %v (4)", i.long)
	}
}

// Posts of a tag met in "推荐" and passed over (RC42, RC80): at the third in
// a row the tag loses half a point in both ledgers and the run starts
// again; one opened in between ends the run. Three in one sitting, and the
// rest of the tag counts 0.7 for it in this sitting.
func TestTasteSkips(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	hotpot := tagID(t, "hotpot")
	var posts []int64
	for i := 0; i < 6; i++ {
		id := recoPost(t, writer, s, "毛肚七上八下", "")
		facets(t, id, map[string]float64{"hotpot": 1})
		posts = append(posts, id)
	}
	ann := eater(t, s)
	_, err := testApp.LikePost(ctx, ann, posts[0], true)
	noErr(t, err)
	_, err = testApp.LikePost(ctx, ann, posts[1], true)
	noErr(t, err)
	if i := interestOf(t, ann, "tag", hotpot); !about(i.long, 6) {
		t.Fatalf("two likes: %v (6)", i.long)
	}
	// two met in 推荐 and passed over; one met in 附近 does not count; one
	// opened in the same breath as it is met is not passed over
	metVia(t, ann, "", home, "view", "plaza", "rec:city", posts[2], posts[3])
	metVia(t, ann, "", home, "view", "plaza", "near", posts[4])
	if i := interestOf(t, ann, "tag", hotpot); i.skips != 2 || i.nowSkips != 2 || !about(i.long, 6) {
		t.Fatalf("two passed over: %+v", i)
	}
	noErr(t, testApp.RecordPostEvents(ctx, ann, app.PostEventsIn{City: home, Events: []app.PostEvent{
		{ID: posts[4], K: "open", Src: "plaza", Via: "rec:city"}}}))
	if i := interestOf(t, ann, "tag", hotpot); i.skips != 0 || i.nowSkips != 0 || !about(i.long, 7) {
		t.Fatalf("one opened ends the run: %+v", i)
	}
	// three in a row now: 7 − 0.5 = 6.5, and the run starts again
	tamper(t, `DELETE FROM post_seen WHERE who=$1 AND kind='view'`, "c:"+strconv.FormatInt(ann, 10))
	metVia(t, ann, "", home, "view", "plaza", "rec:city", posts[2], posts[3], posts[5])
	i := interestOf(t, ann, "tag", hotpot)
	if i.skips != 0 || i.nowSkips != 3 || !about(i.long, 6.5) || !about(i.recent, 6.5) {
		t.Fatalf("three passed over: %+v, want 6.5 in both and the run over", i)
	}
}

// 千人千面 (§8.3, §8.4): two readers of one city are shown its posts in
// another order, by what each likes; a reader who is not signed in and one
// who switched it off see the same; a like changes the next ten.
func TestRecoTaste(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, w1 := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	// each post by a writer of its own: no two of one writer follow each other (RC56)
	var hotpots, cookings []int64
	for i := 0; i < 3; i++ {
		id := recoPost(t, eater(t, s), s, "Poblacion 新开的重庆火锅", "")
		facets(t, id, map[string]float64{"hotpot": 1})
		hotpots = append(hotpots, id)
	}
	for i := 0; i < 3; i++ {
		id := recoPost(t, eater(t, s), s, "红烧肉不放一滴水的做法", "")
		facets(t, id, map[string]float64{"cooking": 1})
		cookings = append(cookings, id)
	}
	jie, chen, lin := eater(t, s), eater(t, s), eater(t, s)
	_, err := testApp.RecoPick(ctx, jie, []int{int(tagID(t, "hotpot"))}, "zh")
	noErr(t, err)
	_, err = testApp.RecoPick(ctx, chen, []int{int(tagID(t, "cooking"))}, "zh")
	noErr(t, err)
	first := func(v app.PostViewer) []app.FeedPost {
		t.Helper()
		page, err := testApp.PlazaFeed(ctx, v, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
		noErr(t, err)
		return page.Posts
	}
	lead := func(list []app.FeedPost, n int) []int64 {
		var ids []int64
		for _, f := range list[:min(n, len(list))] {
			ids = append(ids, f.ID)
		}
		return ids
	}
	sorted := func(ids []int64) []int64 { out := slices.Clone(ids); slices.Sort(out); return out }
	a, c := first(app.PostViewer{CustomerID: jie, Lang: "zh"}), first(app.PostViewer{CustomerID: chen, Lang: "zh"})
	if len(a) != 6 || len(c) != 6 {
		t.Fatalf("six posts each: %d, %d", len(a), len(c))
	}
	// the first two are of their kind and the third of it is among the
	// first four: the third place of a batch is a new post's, whatever its
	// kind (RC62: the city has few posts)
	among := func(list []app.FeedPost, n int, of []int64) int {
		c := 0
		for _, f := range list[:n] {
			if slices.Contains(of, f.ID) {
				c++
			}
		}
		return c
	}
	if among(a, 2, hotpots) != 2 || among(a, 4, hotpots) != 3 || among(c, 2, cookings) != 2 || among(c, 4, cookings) != 3 {
		t.Fatalf("阿杰's first four %v (the hot pots %v), 陈太太's %v (the cooking %v)", lead(a, 4), sorted(hotpots), lead(c, 4), sorted(cookings))
	}
	// the cards say why (RC67): the kind they read, in their language; the others say nothing
	for i, f := range a {
		is := slices.Contains(hotpots, f.ID)
		if want := map[bool]string{true: "tag", false: ""}[is]; f.Reason != want || is != (f.ReasonTag == "火锅烧烤") {
			t.Fatalf("阿杰's card %d: reason %q %q", i, f.Reason, f.ReasonTag)
		}
	}
	// nothing is known of the third reader, nor of one not signed in: the
	// same order for both, which is neither of the two above
	n, anon := first(app.PostViewer{CustomerID: lin, Lang: "zh"}), first(app.PostViewer{Lang: "zh"})
	ids := func(list []app.FeedPost) []int64 {
		var out []int64
		for _, f := range list {
			out = append(out, f.ID)
			if f.Reason != "" {
				t.Fatalf("a card of a reader nothing is known of says why: %q", f.Reason)
			}
		}
		return out
	}
	if !slices.Equal(ids(n), ids(anon)) {
		t.Fatalf("a new reader %v, one not signed in %v", ids(n), ids(anon))
	}
	// 阿杰 switches it off: as one nothing is known of
	off := false
	_, err = testApp.SaveRecoMine(ctx, jie, app.RecoMineIn{On: &off}, "zh")
	noErr(t, err)
	if got := ids(first(app.PostViewer{CustomerID: jie, Lang: "zh"})); !slices.Equal(got, ids(anon)) {
		t.Fatalf("switched off: %v, want %v", got, ids(anon))
	}

	// the next ten go by what was done with the last (RC65, RC78): twelve
	// more posts of no kind, and two of 周末去哪 written first, which a
	// reader nothing is known of would get last. 小林 reads ten, likes a
	// third post of 周末去哪 among them, and her next ten begin with the two.
	var weekends []int64
	for i := 0; i < 2; i++ {
		id := recoPost(t, eater(t, s), s, "周末去 Tagaytay 看火山湖", `publish_at = now() - interval '3 hours'`)
		facets(t, id, map[string]float64{"weekend": 1})
		weekends = append(weekends, id)
	}
	for i := 0; i < 12; i++ {
		id := recoPost(t, eater(t, s), s, "今天的晚霞", "")
		facets(t, id, nil)
	}
	liked := recoPost(t, w1, s, "带娃去 Tagaytay 一日游", "")
	facets(t, liked, map[string]float64{"weekend": 1})
	read := func(v app.PostViewer, like bool) []int64 {
		t.Helper()
		page, err := testApp.PlazaFeed(ctx, v, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
		noErr(t, err)
		if len(page.Posts) != 10 || !slices.ContainsFunc(page.Posts, func(f app.FeedPost) bool { return f.ID == liked }) {
			t.Fatalf("the first ten: %d of them, the newest among them %v", len(page.Posts), slices.ContainsFunc(page.Posts, func(f app.FeedPost) bool { return f.ID == liked }))
		}
		for _, f := range page.Posts {
			if slices.Contains(weekends, f.ID) {
				t.Fatalf("an older post of 周末去哪 is among the first ten of a reader nothing is known of")
			}
		}
		if like {
			_, err := testApp.LikePost(ctx, v.CustomerID, liked, true)
			noErr(t, err)
		}
		next, err := testApp.PlazaFeed(ctx, v, home, app.PlazaQuery{Tab: "rec", Lang: "zh", Cursor: page.Cursor})
		noErr(t, err)
		var out []int64
		for _, f := range next.Posts {
			if slices.ContainsFunc(page.Posts, func(p app.FeedPost) bool { return p.ID == f.ID }) {
				t.Fatalf("post %d is shown twice", f.ID)
			}
			out = append(out, f.ID)
		}
		return out
	}
	if next := read(app.PostViewer{CustomerID: chen, Lang: "zh"}, false); len(next) < 4 || slices.Contains(next[:2], weekends[0]) || slices.Contains(next[:2], weekends[1]) {
		t.Fatalf("陈太太 liked nothing new: her next ten begin with %v", next)
	}
	next := read(app.PostViewer{CustomerID: lin, Lang: "zh"}, true)
	if len(next) < 4 || !slices.Equal(sorted(next[:2]), sorted(weekends)) {
		t.Fatalf("小林 liked a post of 周末去哪: her next ten begin with %v, want the two of it %v", next, weekends)
	}
}

// "换换口味" (RC63, RC83): a reader with interests gets one post of a kind
// they never read in a batch, a good one, and its card says so; one nothing
// is known of gets none. A kind shown there three times in a row and never
// opened rests for two weeks.
func TestRecoFresh(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, _ := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	// what he reads, of two kinds by turns: no three of a kind follow each
	// other (RC57), which would let other posts in between of itself
	for i := 0; i < 12; i++ {
		id := recoPost(t, eater(t, s), s, "毛肚七上八下", "")
		facets(t, id, map[string]float64{[]string{"hotpot", "cooking"}[i%2]: 1})
	}
	// good ones of a kind he never read: 30 people met each and did 1.4 times what its kind gets
	var pets []int64
	for i := 0; i < 4; i++ {
		id := recoPost(t, eater(t, s), s, "我家的猫会开门", `heat_views = 30, heat_q = 140, publish_at = now() - interval '2 days'`)
		facets(t, id, map[string]float64{"pets": 1})
		pets = append(pets, id)
	}
	jie, lin := eater(t, s), eater(t, s)
	_, err := testApp.RecoPick(ctx, jie, []int{int(tagID(t, "hotpot")), int(tagID(t, "cooking"))}, "zh")
	noErr(t, err)
	batch := func(v app.PostViewer, cursor string) (*app.PlazaPage, []app.FeedPost) {
		t.Helper()
		page, err := testApp.PlazaFeed(ctx, v, home, app.PlazaQuery{Tab: "rec", Lang: "zh", Cursor: cursor})
		noErr(t, err)
		var fresh []app.FeedPost
		for _, f := range page.Posts {
			if f.Reason == "fresh" {
				fresh = append(fresh, f)
			}
		}
		return page, fresh
	}
	me := app.PostViewer{CustomerID: jie, Lang: "zh"}
	page, fresh := batch(me, "")
	if len(page.Posts) != 10 || len(fresh) != 1 || !slices.Contains(pets, fresh[0].ID) || fresh[0].Via != "rec:fresh" || page.Posts[4].ID != fresh[0].ID {
		var ids []int64
		for _, f := range page.Posts {
			ids = append(ids, f.ID)
		}
		t.Fatalf("阿杰's first ten: %v, %d of them 换换口味; the pets %v", ids, len(fresh), pets)
	}
	if _, fresh := batch(app.PostViewer{CustomerID: lin, Lang: "zh"}, ""); len(fresh) != 0 {
		t.Fatalf("a reader nothing is known of: %d cards say 换换口味", len(fresh))
	}
	// shown there a second and a third time and never opened: 宠物 rests
	pet := tagID(t, "pets")
	var run int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT fresh_run FROM customer_interests WHERE customer_id=$1 AND kind='tag' AND ref_id=$2`, jie, pet).Scan(&run))
	if run != 1 {
		t.Fatalf("shown once: the run is %d", run)
	}
	for i := 2; i <= 3; i++ {
		if _, fresh := batch(me, ""); len(fresh) != 1 {
			t.Fatalf("reading %d: %d cards say 换换口味", i, len(fresh))
		}
	}
	var rests bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT fresh_until > now() + interval '13 days' AND fresh_run = 0 FROM customer_interests
		WHERE customer_id=$1 AND kind='tag' AND ref_id=$2`, jie, pet).Scan(&rests))
	if !rests {
		t.Fatal("three times in a row and never opened: the tag does not rest")
	}
	if _, fresh := batch(me, ""); len(fresh) != 0 {
		t.Fatalf("resting: %d cards say 换换口味", len(fresh))
	}
}

// "不感兴趣" in its three kinds, and taking each back (RC54, RC68).
func TestPostFeedback(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, w1 := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	w2 := eater(t, s)
	one := recoPost(t, w1, s, "毛肚七上八下", "")
	facets(t, one, map[string]float64{"hotpot": 1})
	other := recoPost(t, w1, s, "今天的晚霞", "")
	facets(t, other, nil)
	var hotpots []int64
	for i := 0; i < 2; i++ {
		id := recoPost(t, eater(t, s), s, "鸳鸯锅还是九宫格", "")
		facets(t, id, map[string]float64{"hotpot": 1})
		hotpots = append(hotpots, id)
	}
	var plain []int64
	for i := 0; i < 3; i++ {
		id := recoPost(t, eater(t, s), s, "下班路上", "")
		facets(t, id, nil)
		plain = append(plain, id)
	}
	theirs := recoPost(t, w2, s, "另一位作者的", "")
	facets(t, theirs, nil)
	ann, bob := eater(t, s), eater(t, s)
	me := app.PostViewer{CustomerID: ann, Lang: "zh"}
	rec := func(v app.PostViewer) ([]app.FeedPost, map[int64]app.FeedPost) {
		t.Helper()
		return plazaPostsAs(t, v, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
	}
	hotpot := tagID(t, "hotpot")
	if _, by := rec(me); len(by) != 8 {
		t.Fatalf("eight posts to begin with: %d", len(by))
	}

	// this post: gone from her 推荐, there in 附近 and for another reader;
	// its tag loses 3 of what she had (a like of another: 3 − 3 = 0)
	_, err := testApp.LikePost(ctx, ann, hotpots[0], true)
	noErr(t, err)
	noErr(t, testApp.PostFeedback(ctx, ann, one, "post", 0, true))
	_, by := rec(me)
	if by[one].ID != 0 || len(by) != 7 {
		t.Fatalf("不感兴趣 · 这条: in 推荐 %v, %d left", by[one].ID != 0, len(by))
	}
	if _, by := plazaPostsAs(t, me, home, app.PlazaQuery{Tab: "new"}); by[one].ID == 0 {
		t.Fatal("附近 has it all the same")
	}
	if _, by := rec(app.PostViewer{CustomerID: bob, Lang: "zh"}); by[one].ID == 0 {
		t.Fatal("another reader has it all the same")
	}
	if i := interestOf(t, ann, "tag", hotpot); !about(i.long, 0) {
		t.Fatalf("its tag after a like of another post and 不感兴趣: %v (0)", i.long)
	}
	why, err := testApp.PostWhyOf(ctx, me, one, home, nil)
	noErr(t, err)
	if why.Said != "post" || why.Tag == nil || why.Tag.Name != "火锅烧烤" {
		t.Fatalf("what she said of it: %+v", why)
	}
	// it counts against the post's heat: one who said so, of the last days
	var said int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM post_feedback WHERE post_id=$1 AND kind='post'`, one).Scan(&said))
	if said != 1 {
		t.Fatalf("kept for the heat: %d", said)
	}
	// taken back: there again, and the 3 are back
	noErr(t, testApp.PostFeedback(ctx, ann, one, "", 0, false))
	if _, by := rec(me); by[one].ID == 0 {
		t.Fatal("taken back: not in 推荐")
	}
	if i := interestOf(t, ann, "tag", hotpot); !about(i.long, 3) {
		t.Fatalf("taken back: %v (3)", i.long)
	}

	// this writer: neither of their posts, also for a pool made before; the
	// writer's page and 附近 as before; her page lists the writer
	page, err := testApp.PlazaFeed(ctx, me, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
	noErr(t, err)
	noErr(t, testApp.PostFeedback(ctx, ann, one, "author", 0, true))
	_, by = rec(me)
	if by[one].ID != 0 || by[other].ID != 0 || by[theirs].ID == 0 {
		t.Fatalf("不看这位作者: one %v, their other %v, another writer's %v", by[one].ID != 0, by[other].ID != 0, by[theirs].ID != 0)
	}
	if page.More {
		next, err := testApp.PlazaFeed(ctx, me, home, app.PlazaQuery{Tab: "rec", Lang: "zh", Cursor: page.Cursor})
		noErr(t, err)
		for _, f := range next.Posts {
			if f.ID == one || f.ID == other {
				t.Fatalf("a pool made before still shows the writer's post %d", f.ID)
			}
		}
	}
	if _, by := plazaPostsAs(t, me, home, app.PlazaQuery{Tab: "new"}); by[other].ID == 0 {
		t.Fatal("附近 has the writer's posts all the same")
	}
	mine, err := testApp.RecoMineOf(ctx, ann, "zh")
	noErr(t, err)
	if len(mine.Quiet) != 1 {
		t.Fatalf("her page lists the writer: %+v", mine.Quiet)
	}
	// said in another kind, the first is taken back: 少看这类内容 of the same post
	noErr(t, testApp.PostFeedback(ctx, ann, one, "tag", 0, true))
	list, by := rec(me)
	if by[other].ID == 0 || by[one].ID != 0 {
		t.Fatalf("少看这类: the writer's other post is back %v, the post itself stays away %v", by[other].ID != 0, by[one].ID == 0)
	}
	// the two other hot pots come last: liking 0.3 of what it was
	at := placesOf(list)
	for _, id := range hotpots {
		for _, p := range plain {
			if at[id] < at[p] {
				t.Fatalf("少看这类: a hot pot (place %d) is before a post of no kind (place %d): %v", at[id], at[p], at)
			}
		}
	}
	mine, err = testApp.RecoMineOf(ctx, ann, "zh")
	noErr(t, err)
	if len(mine.Quiet) != 0 || len(mine.Muted) != 1 || mine.Muted[0].Name != "火锅烧烤" || mine.Muted[0].Days != 30 {
		t.Fatalf("her page: quiet %+v, less of %+v", mine.Quiet, mine.Muted)
	}
	// "恢复" on her page: the kind counts as before, and the post may be recommended again
	mine, err = testApp.RecoUnmute(ctx, ann, hotpot, "zh")
	noErr(t, err)
	if _, by := rec(me); len(mine.Muted) != 0 || by[one].ID == 0 {
		t.Fatalf("恢复: less of %+v, the post in 推荐 %v", mine.Muted, by[one].ID != 0)
	}
	// the writer again, and back from her page
	noErr(t, testApp.PostFeedback(ctx, ann, other, "author", 0, true))
	mine, err = testApp.RecoMineOf(ctx, ann, "zh")
	noErr(t, err)
	if len(mine.Quiet) != 1 {
		t.Fatalf("quiet: %+v", mine.Quiet)
	}
	mine, err = testApp.RecoUnquiet(ctx, ann, mine.Quiet[0].ID, "zh")
	noErr(t, err)
	if _, by := rec(me); len(mine.Quiet) != 0 || by[one].ID == 0 || by[other].ID == 0 {
		t.Fatalf("back from her page: quiet %+v, one %v, other %v", mine.Quiet, by[one].ID != 0, by[other].ID != 0)
	}

	// a kind she has nothing of: 不感兴趣 puts it 3 under nothing, and taken
	// back it is at nothing again, not 3 up: it is no interest of hers
	both := recoPost(t, eater(t, s), s, "火锅店里的甜品", "")
	facets(t, both, map[string]float64{"eatout": 0.6, "drinks": 0.4})
	eatout := tagID(t, "eatout")
	noErr(t, testApp.PostFeedback(ctx, ann, both, "post", 0, true))
	if i := interestOf(t, ann, "tag", eatout); !about(i.long, -3) || !about(i.recent, -3) {
		t.Fatalf("不感兴趣 of a kind she has nothing of: %+v (-3)", i)
	}
	noErr(t, testApp.PostFeedback(ctx, ann, both, "", 0, false))
	mine, err = testApp.RecoMineOf(ctx, ann, "zh")
	noErr(t, err)
	if i := interestOf(t, ann, "tag", eatout); !about(i.long, 0) || slices.ContainsFunc(mine.Tags, func(x app.RecoMineTag) bool { return x.Name == "探店" }) {
		t.Fatalf("taken back: %+v (0), her interests %+v", i, mine.Tags)
	}
	// under nothing, a like (−3 + 3 = 0) and its taking back (−3 again) are
	// to the point as well, and so is taking the 不感兴趣 back after them (0)
	noErr(t, testApp.PostFeedback(ctx, ann, both, "post", 0, true))
	_, err = testApp.LikePost(ctx, ann, both, true)
	noErr(t, err)
	if i := interestOf(t, ann, "tag", eatout); !about(i.long, 0) {
		t.Fatalf("a like under nothing: %v (-3 + 3 = 0)", i.long)
	}
	_, err = testApp.LikePost(ctx, ann, both, false)
	noErr(t, err)
	if i := interestOf(t, ann, "tag", eatout); !about(i.long, -3) {
		t.Fatalf("the like taken back: %v (-3)", i.long)
	}
	noErr(t, testApp.PostFeedback(ctx, ann, both, "", 0, false))
	if i := interestOf(t, ann, "tag", eatout); !about(i.long, 0) {
		t.Fatalf("all of it taken back: %v (0)", i.long)
	}
	// the kind may be named: one of the post's, not another
	wantCode(t, testApp.PostFeedback(ctx, ann, both, "tag", hotpot, true), "VALIDATION")
	noErr(t, testApp.PostFeedback(ctx, ann, both, "tag", tagID(t, "drinks"), true))
	mine, err = testApp.RecoMineOf(ctx, ann, "zh")
	noErr(t, err)
	if len(mine.Muted) != 1 || mine.Muted[0].Name != "奶茶咖啡甜品" {
		t.Fatalf("less of the kind named, not the post's heaviest: %+v", mine.Muted)
	}
	// not of one's own post, nor in a kind there is not
	wantCode(t, testApp.PostFeedback(ctx, w1, one, "post", 0, true), "OWN_POST")
	wantCode(t, testApp.PostFeedback(ctx, ann, one, "all", 0, true), "VALIDATION")
	wantCode(t, testApp.PostFeedback(ctx, ann, other, "tag", 0, true), "VALIDATION") // a post of no kind
}

// The reader's own page (RC48, RC69): picking interests, taking one out,
// more of the city or of everywhere, and clearing it all.
func TestRecoMine(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	ann := eater(t, s)
	mine, err := testApp.RecoMineOf(ctx, ann, "zh")
	noErr(t, err)
	if !mine.On || !mine.Orders || mine.Mix != "even" || mine.Asked || len(mine.Tags) != 0 || len(mine.Picks) != 12 || len(mine.All) < 30 {
		t.Fatalf("to begin with: %+v", mine)
	}
	// the first page of 推荐 says she is to be asked, until she was
	asks := func() bool {
		t.Helper()
		page, err := testApp.PlazaFeed(ctx, app.PostViewer{CustomerID: ann, Lang: "zh"}, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
		noErr(t, err)
		return page.Pick
	}
	if anon, err := testApp.PlazaFeed(ctx, app.PostViewer{Lang: "zh"}, home, app.PlazaQuery{Tab: "rec", Lang: "zh"}); err != nil || anon.Pick || !asks() {
		t.Fatalf("to be asked: one not signed in %v (no), she %v (yes); %v", anon != nil && anon.Pick, asks(), err)
	}
	// "跳过": asked, nothing picked
	mine, err = testApp.RecoPick(ctx, ann, nil, "zh")
	noErr(t, err)
	if !mine.Asked || len(mine.Tags) != 0 || asks() {
		t.Fatalf("skipped: %+v; asked again %v", mine, asks())
	}
	hotpot, cooking, kids := int(tagID(t, "hotpot")), int(tagID(t, "cooking")), int(tagID(t, "kids"))
	mine, err = testApp.RecoPick(ctx, ann, []int{hotpot, cooking, kids, 999999}, "zh")
	noErr(t, err)
	if len(mine.Tags) != 3 || !mine.Tags[0].Picked || mine.Tags[0].New || !about(mine.Tags[0].W, 0.8) {
		t.Fatalf("three picked, each as strong as the other (0.4 + 0.4): %+v", mine.Tags)
	}
	// picked again adds nothing
	_, err = testApp.RecoPick(ctx, ann, []int{hotpot}, "zh")
	noErr(t, err)
	if i := interestOf(t, ann, "tag", int64(hotpot)); !about(i.long, 10) {
		t.Fatalf("picked twice: %v (10)", i.long)
	}
	mine, err = testApp.RecoDrop(ctx, ann, "tag", int64(kids), "zh")
	noErr(t, err)
	if len(mine.Tags) != 2 {
		t.Fatalf("one taken out: %+v", mine.Tags)
	}
	wide, bad := "wide", "far"
	mine, err = testApp.SaveRecoMine(ctx, ann, app.RecoMineIn{Mix: &wide}, "zh")
	noErr(t, err)
	if mine.Mix != "wide" || !mine.On {
		t.Fatalf("more from everywhere: %+v", mine)
	}
	_, err = testApp.SaveRecoMine(ctx, ann, app.RecoMineIn{Mix: &bad}, "zh")
	wantCode(t, err, "VALIDATION")

	// clearing: her interests go, and what she saw may be recommended again
	post := recoPost(t, writer, s, "见过两次的", "")
	me := app.PostViewer{CustomerID: ann, Lang: "zh"}
	metVia(t, ann, "", home, "view", "plaza", "rec:city", post)
	metVia(t, ann, "", home, "view", "plaza", "rec:city", post)
	if _, by := plazaPostsAs(t, me, home, app.PlazaQuery{Tab: "rec"}); by[post].ID != 0 {
		t.Fatal("met twice: still in 推荐")
	}
	mine, err = testApp.RecoClear(ctx, ann, "zh")
	noErr(t, err)
	if len(mine.Tags) != 0 || mine.Mix != "wide" || !mine.Asked {
		t.Fatalf("cleared: the interests go, the settings stay: %+v", mine)
	}
	if _, by := plazaPostsAs(t, me, home, app.PlazaQuery{Tab: "rec"}); by[post].ID == 0 {
		t.Fatal("cleared: what she saw is not recommended again")
	}
}

// "为什么推荐这条" (RC68): the reasons in the order they count.
func TestPostWhy(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	post := recoPost(t, writer, s, "红烧肉不放一滴水的做法", `heat_views = 30, heat_q = 160`)
	kws := facets(t, post, map[string]float64{"cooking": 1}, word("hongshaorou"))
	ann := eater(t, s)
	me := app.PostViewer{CustomerID: ann, Lang: "zh"}
	kinds := func(w *app.PostWhy) []string {
		var out []string
		for _, l := range w.Reasons {
			out = append(out, l.K)
		}
		return out
	}
	// nothing known of her: those who met it did 60% more with it than with
	// its kind; it is of her city; it is new
	why, err := testApp.PostWhyOf(ctx, me, post, home, nil)
	noErr(t, err)
	if !slices.Equal(kinds(why), []string{"liked", "near", "new"}) || why.Reasons[0].Pct != 60 || why.Tag == nil || why.Tag.Name != "家常做法" || !why.On {
		t.Fatalf("a reader nothing is known of: %v %+v", kinds(why), why)
	}
	// one not signed in is told the same, without a kind to see less of
	anon, err := testApp.PostWhyOf(ctx, app.PostViewer{Lang: "zh"}, post, home, nil)
	noErr(t, err)
	if !slices.Equal(kinds(anon), []string{"liked", "near", "new"}) || anon.Tag != nil {
		t.Fatalf("not signed in: %v %+v", kinds(anon), anon)
	}
	// she opens it and likes it, and follows the writer: the writer, the
	// kind (one post of it opened), the word; three at most
	noErr(t, testApp.RecordPostEvents(ctx, ann, app.PostEventsIn{City: home, Events: []app.PostEvent{{ID: post, K: "open", Src: "plaza"}}}))
	_, err = testApp.LikePost(ctx, ann, post, true)
	noErr(t, err)
	var handle, shown string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, writer).Scan(&handle))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT shown FROM reco_keywords WHERE id=$1`, kws[0]).Scan(&shown))
	_, err = testApp.FollowPerson(ctx, ann, handle, "profile", true)
	noErr(t, err)
	why, err = testApp.PostWhyOf(ctx, me, post, home, nil)
	noErr(t, err)
	if !slices.Equal(kinds(why), []string{"follow", "tag", "word"}) || why.Reasons[1].Tag != "家常做法" || why.Reasons[1].N != 1 || why.Reasons[2].Word != shown {
		t.Fatalf("after a like and a follow: %v %+v", kinds(why), why.Reasons)
	}
	// the writer is not offered to see less of their own kind
	own, err := testApp.PostWhyOf(ctx, app.PostViewer{CustomerID: writer, Lang: "zh"}, post, home, nil)
	noErr(t, err)
	if own.Tag != nil {
		t.Fatalf("the writer's own: %+v", own.Tag)
	}
	// the platform pushes another post like it (nobody has done anything
	// with this one) 300 km for a day: in a city 150 km away it is read,
	// and nothing there says the platform put it there (the reader is not
	// to know: brian 2026-12-27; "pick" was a line of its own). What is left
	// is what holds of the post itself, as for the first reader above:
	// those who met it did 60% more with it than with its kind, and it is
	// new. Not "near": it is not of that city; not "hot": it is not there
	// by its heat.
	near, _ := reachCity(t, p, p.cc, 1.35)
	pushed := recoPost(t, writer, s, "砂锅粥要熬到米开花", "")
	noErr(t, testApp.SetPostReach(ctx, adminActor(t), pushed, app.ReachIn{Do: "manual", Km: 300, Days: 1}))
	// (the push counts the post's heat again, from what readers did: its
	// numbers are set after it)
	tamper(t, `UPDATE posts SET heat_views = 30, heat_q = 160 WHERE id=$1`, pushed)
	afar, err := testApp.PostWhyOf(ctx, app.PostViewer{Lang: "zh"}, pushed, near, nil)
	noErr(t, err)
	if !slices.Equal(kinds(afar), []string{"liked", "new"}) {
		t.Fatalf("pushed by the platform, read 150 km away: %v %+v", kinds(afar), afar.Reasons)
	}
}

// What a reader orders says what they like, by the kind of the store alone
// (RC42): a point a finished order, three at most for a kind in a week;
// not for one who switched it off (RC69).
func TestTasteOrders(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newStore(t, false)
	tamper(t, `UPDATE branches SET business_type = 'tea' WHERE id=$1`, s.branchID)
	drinks := tagID(t, "drinks")
	order := func(phone string) {
		t.Helper()
		o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
		noErr(t, err)
		finishPickup(t, o, s.staff)
	}
	ann, annPhone := customer(t)
	bob, bobPhone := customer(t)
	_, err := testApp.JoinCommunity(ctx, bob, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	no := false
	_, err = testApp.SaveRecoMine(ctx, bob, app.RecoMineIn{Orders: &no}, "zh")
	noErr(t, err)
	// the run takes what finished up to a minute before it: each run of
	// this test is five minutes after the last, with the orders of this
	// test in between. All of them in one week: the count is by the week
	at := time.Now()
	var turns bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT date_trunc('week', now() + interval '30 minutes') > now()`).Scan(&turns))
	if turns {
		at = at.Add(31 * time.Minute)
	}
	tamper(t, `UPDATE post_attribution SET taste_until = $1`, at)
	run := func() {
		t.Helper()
		at = at.Add(5 * time.Minute)
		// those of them not put at their time yet: the ones that just finished
		tamper(t, `UPDATE orders SET completed_at = $2 WHERE customer_id = ANY($1) AND completed_at BETWEEN now() - interval '1 minute' AND now()`,
			[]int64{ann, bob}, at.Add(-2*time.Minute))
		_, err := testApp.TasteOrdersAt(ctx, at)
		noErr(t, err)
	}
	order(annPhone)
	order(bobPhone)
	run()
	if i := interestOf(t, ann, "tag", drinks); !about(i.long, 1) || !about(i.recent, 1) || i.now != 0 {
		t.Fatalf("one order at a tea shop: %+v, want 1 on 奶茶咖啡甜品", i)
	}
	if i := interestOf(t, bob, "tag", drinks); i.found {
		t.Fatalf("one who does not let their orders say: %+v", i)
	}
	// three more that week: three in all
	for i := 0; i < 3; i++ {
		order(annPhone)
	}
	run()
	if i := interestOf(t, ann, "tag", drinks); !about(i.long, 3) {
		t.Fatalf("four orders in a week: %v (3)", i.long)
	}
	// run again: nothing is counted twice
	run()
	if i := interestOf(t, ann, "tag", drinks); !about(i.long, 3) {
		t.Fatalf("run again: %v (3)", i.long)
	}
	// the clock of the task is put back for the tests after this one
	tamper(t, `UPDATE post_attribution SET taste_until = now()`)
}
