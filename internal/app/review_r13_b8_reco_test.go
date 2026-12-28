package app_test

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review bea0966, batch 8 (docs/PLAZA_RECO_DESIGN.md): what "推荐" keeps of a
// reader and of a post. The points are the design's own (§8): opening 1,
// liking 3, keeping 4, following 3 (and 6 to its writer), picking 10,
// "不感兴趣" −3; the long ledger loses half in 30 days, the recent one in 3.

// recoTalk is a city with a writer and room to post in.
func recoTalk(t *testing.T) (s *store, home, writer int64) {
	t.Helper()
	reachOn(t, nil)
	_, s, writer = heatCity(t)
	return s, plazaOf(t, s), writer
}

func tasteAge(t *testing.T, who int64, days int) {
	t.Helper()
	tamper(t, `UPDATE customer_interests SET updated_at = updated_at - make_interval(days => $2), created_at = created_at - make_interval(days => $2) WHERE customer_id=$1`, who, days)
	tamper(t, `UPDATE customer_affinity SET updated_at = updated_at - make_interval(days => $2), created_at = created_at - make_interval(days => $2) WHERE customer_id=$1`, who, days)
}

// B55b-4: a keeping let go of after ten days takes back what is left of its
// 4 points, not the whole of them; one from before the interests were kept
// takes nothing.
func TestR13TasteTakenBack(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, home, writer := recoTalk(t)
	post := recoPost(t, writer, s, "周末去哪", "")
	facets(t, post, map[string]float64{"weekend": 1})
	weekend := tagID(t, "weekend")
	ann := eater(t, s)
	_, err := a.SavePost(ctx, ann, post, true)
	noErr(t, err)
	tasteAge(t, ann, 10)
	tamper(t, `UPDATE post_saves SET created_at = created_at - interval '10 days' WHERE customer_id=$1`, ann)
	_, err = a.SavePost(ctx, ann, post, false)
	noErr(t, err)
	// 4 ÷ 2^(10/30) = 3.17 and 4 ÷ 2^(10/3) = 0.40 were left, and all of it goes
	if i := interestOf(t, ann, "tag", weekend); !about(i.long, 0) || !about(i.recent, 0) {
		t.Fatalf("kept ten days, let go: %v, %v (0, 0)", i.long, i.recent)
	}
	// with a like of another day on top, that like stays: 3 ÷ 2^(10/30) = 2.38
	second := recoPost(t, writer, s, "周末再去哪", "")
	facets(t, second, map[string]float64{"weekend": 1})
	_, err = a.LikePost(ctx, ann, second, true)
	noErr(t, err)
	_, err = a.SavePost(ctx, ann, post, true)
	noErr(t, err)
	_, err = a.SavePost(ctx, ann, post, false)
	noErr(t, err)
	if i := interestOf(t, ann, "tag", weekend); !about(i.long, 3) || !about(i.recent, 3) {
		t.Fatalf("the other post's like after it: %v, %v (3, 3)", i.long, i.recent)
	}
	// passed over until nothing is left of it, a like let go takes no more off
	tamper(t, `UPDATE customer_interests SET w_long = 0, w_recent = 0 WHERE customer_id=$1`, ann)
	_, err = a.LikePost(ctx, ann, second, false)
	noErr(t, err)
	if i := interestOf(t, ann, "tag", weekend); !about(i.long, 0) || !about(i.recent, 0) {
		t.Fatalf("a like of which nothing is left let go: %v, %v (0, 0)", i.long, i.recent)
	}
	// liked with the interests off, let go once they are on: nothing was
	// added then, nothing is taken now
	bob := eater(t, s)
	_, err = a.JoinCommunity(ctx, bob, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	off, on := false, true
	_, err = a.SaveRecoMine(ctx, bob, app.RecoMineIn{On: &off}, "zh")
	noErr(t, err)
	_, err = a.LikePost(ctx, bob, post, true)
	noErr(t, err)
	_, err = a.SaveRecoMine(ctx, bob, app.RecoMineIn{On: &on}, "zh")
	noErr(t, err)
	noErr(t, a.RecordPostEvents(ctx, bob, app.PostEventsIn{City: home, Events: []app.PostEvent{{ID: second, K: "open", Src: "plaza"}}}))
	tamper(t, `UPDATE post_likes SET created_at = created_at - interval '1 hour' WHERE customer_id=$1`, bob)
	_, err = a.LikePost(ctx, bob, post, false)
	noErr(t, err)
	if i := interestOf(t, bob, "tag", weekend); !about(i.long, 1) || !about(i.recent, 1) {
		t.Fatalf("a like from before its time let go: %v, %v (1, 1)", i.long, i.recent)
	}
}

// B55b-3: "不感兴趣 · 这条" said with the interests off and taken back with
// them on adds nothing to what the post is about.
func TestR13UndislikeAddsNothing(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	post := recoPost(t, writer, s, "不想看的", "")
	kws := facets(t, post, map[string]float64{"kids": 1}, word("nowant"))
	kids := tagID(t, "kids")
	ann := eater(t, s)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	off, on := false, true
	_, err = a.SaveRecoMine(ctx, ann, app.RecoMineIn{On: &off}, "zh")
	noErr(t, err)
	noErr(t, a.PostFeedback(ctx, ann, post, "post", 0, true))
	_, err = a.SaveRecoMine(ctx, ann, app.RecoMineIn{On: &on}, "zh")
	noErr(t, err)
	noErr(t, a.PostFeedback(ctx, ann, post, "", 0, false))
	for name, i := range map[string]interest{"its tag": interestOf(t, ann, "tag", kids), "its word": interestOf(t, ann, "kw", kws[0])} {
		if i.long != 0 || i.recent != 0 {
			t.Fatalf("taken back, %s: %+v; nothing was taken off, nothing comes back", name, i)
		}
	}
	// said with them on, −3, and taken back: as it was
	noErr(t, a.PostFeedback(ctx, ann, post, "post", 0, true))
	if i := interestOf(t, ann, "tag", kids); !about(i.long, -3) {
		t.Fatalf("said with the interests on: %v (-3)", i.long)
	}
	noErr(t, a.PostFeedback(ctx, ann, post, "", 0, false))
	if i := interestOf(t, ann, "tag", kids); !about(i.long, 0) || !about(i.recent, 0) {
		t.Fatalf("and taken back: %v, %v (0, 0)", i.long, i.recent)
	}
}

// B55b-25, B55b-21: a following undone takes back what it added, so that
// pressing it on and off adds nothing; and where following says nothing of
// the post's kinds (acts.follow is 0) its writer is closer all the same.
func TestR13FollowTakenBack(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	post := recoPost(t, writer, s, "从这条关注的", "")
	facets(t, post, map[string]float64{"travel": 1})
	travel := tagID(t, "travel")
	var handle string
	noErr(t, a.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, writer).Scan(&handle))
	from := "post:" + strconv.FormatInt(post, 10)
	ann := eater(t, s)
	for i := 0; i < 3; i++ {
		_, err := a.FollowPerson(ctx, ann, handle, from, true)
		noErr(t, err)
		if w, i := affinityOf(t, ann, "c", writer), interestOf(t, ann, "tag", travel); !about(w, 6) || !about(i.long, 3) {
			t.Fatalf("followed from the post: %v (6) to the writer, %v (3) of its tag", w, i.long)
		}
		_, err = a.FollowPerson(ctx, ann, handle, from, false)
		noErr(t, err)
		if w, i := affinityOf(t, ann, "c", writer), interestOf(t, ann, "tag", travel); !about(w, 0) || !about(i.long, 0) {
			t.Fatalf("let go: %v (0) to the writer, %v (0) of its tag", w, i.long)
		}
	}
	// from the writer's page, the same without a post
	bob := eater(t, s)
	_, err := a.FollowPerson(ctx, bob, handle, "page", true)
	noErr(t, err)
	if w := affinityOf(t, bob, "c", writer); !about(w, 6) {
		t.Fatalf("followed from the page: %v (6)", w)
	}
	_, err = a.FollowPerson(ctx, bob, handle, "", false)
	noErr(t, err)
	if w := affinityOf(t, bob, "c", writer); !about(w, 0) {
		t.Fatalf("let go from the page: %v (0)", w)
	}
	recoRulesAs(t, `{"acts":{"open":1,"read":2,"like":3,"save":4,"comment":4,"share":5,"enter":3,"follow":0,"search":2,"order":1,"pick":10,"skip":-0.5,"dislike":-3}}`)
	cat := eater(t, s)
	_, err = a.FollowPerson(ctx, cat, handle, from, true)
	noErr(t, err)
	if w, i := affinityOf(t, cat, "c", writer), interestOf(t, cat, "tag", travel); !about(w, 6) || i.long != 0 {
		t.Fatalf("where a following says nothing of the kinds: %v (6) to the writer, %+v of its tag", w, i)
	}
}

// B55b-6, B55b-9, B55b-10: a tag merged into another takes what readers
// said and kept of it along: each line as what is left of it now, "少看这类
// 内容" with the longer time, the words under it, and what is to be taken
// back of a post later.
func TestR13MergeTagsKeepsReaders(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	admin := adminActor(t)
	mk := func() int {
		t.Helper()
		tag, err := a.SaveRecoTag(ctx, admin, 0, app.RecoTagIn{Code: word("mg"), Group: "fun", Life: "normal", Sort: 900, Names: map[string]string{"zh": "合并" + word("m")}})
		noErr(t, err)
		return tag.ID
	}
	from, into := mk(), mk()
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `UPDATE reco_tags SET off = true WHERE id = ANY($1)`, []int{from, into})
	})
	ann, bob := eater(t, s), eater(t, s)
	line := func(who int64, tag int, w float64, days int, muted string) {
		t.Helper()
		tamper(t, `INSERT INTO customer_interests (customer_id, kind, ref_id, w_long, w_recent, updated_at, created_at, muted_until)
			VALUES ($1, 'tag', $2, $3, 0, now() - make_interval(days => $4), now() - make_interval(days => $4), `+muted+`)`, who, tag, w, days)
	}
	line(ann, from, 48, 120, `NULL`) // 48 ÷ 2^4 = 3 by now
	line(ann, into, 2, 30, `NULL`)   // 2 ÷ 2 = 1
	line(bob, from, 0, 0, `now() + interval '20 days'`)
	line(bob, into, 5, 0, `NULL`)
	post := recoPost(t, writer, s, "合并之前说过少看的", "")
	facets(t, post, nil)
	tamper(t, `INSERT INTO post_tags (post_id, tag_id, w) VALUES ($1, $2, 1)`, post, from)
	cat := eater(t, s)
	noErr(t, a.PostFeedback(ctx, cat, post, "tag", int64(from), true))
	kw := facets(t, recoPost(t, writer, s, "别的", ""), nil, word("under"))[0]
	tamper(t, `INSERT INTO customer_interests (customer_id, kind, ref_id, w_long, under) VALUES ($1, 'kw', $2, 4, $3)`, ann, kw, from)

	noErr(t, a.MergeRecoTag(ctx, admin, from, into))
	if i := interestOf(t, ann, "tag", int64(into)); !about(i.long, 4) {
		t.Fatalf("48 of four months ago and 2 of last month: %v (3 + 1)", i.long)
	}
	muted := func(who int64) (until *time.Time) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT muted_until FROM customer_interests WHERE customer_id=$1 AND kind='tag' AND ref_id=$2`, who, into).Scan(&until))
		return until
	}
	if u := muted(bob); u == nil || time.Until(*u) < 19*24*time.Hour {
		t.Fatalf("what they asked to see less of: until %v, want 20 days", u)
	}
	if i := interestOf(t, ann, "kw", kw); i.under != int64(into) {
		t.Fatalf("the word is under %d, want %d", i.under, into)
	}
	// said of a post before the merging, taken back after it
	if muted(cat) == nil {
		t.Fatal("see less of it: not of the one merged into")
	}
	noErr(t, a.PostFeedback(ctx, cat, post, "", 0, false))
	if u := muted(cat); u != nil {
		t.Fatalf("taken back after the merging: still until %v", u)
	}
}

// B55b-9: a kind of store points to its tag by a code; merged, the store's
// posts and the orders there go to the tag it became.
func TestR13MergedCodeIsFollowed(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, _ := recoTalk(t)
	admin := adminActor(t)
	drinks := int(tagID(t, "drinks"))
	tag, err := a.SaveRecoTag(ctx, admin, 0, app.RecoTagIn{Code: word("dr"), Group: "food", Life: "normal", Sort: 901, Names: map[string]string{"zh": "喝的" + word("m")}})
	noErr(t, err)
	// what the merging changes of the seed tag is put back
	t.Cleanup(func() {
		ctx := context.Background()
		_, err := testApp.DB.Exec(ctx, `UPDATE reco_tags SET off = false, merged_into = NULL WHERE id=$1`, drinks)
		noErr(t, err)
		_, err = testApp.DB.Exec(ctx, `INSERT INTO post_tags (post_id, tag_id, w) SELECT post_id, $1, w FROM post_tags WHERE tag_id=$2 ON CONFLICT DO NOTHING`, drinks, tag.ID)
		noErr(t, err)
		_, err = testApp.DB.Exec(ctx, `DELETE FROM post_tags WHERE tag_id=$1`, tag.ID)
		noErr(t, err)
		_, err = testApp.DB.Exec(ctx, `UPDATE reco_tags SET off = true WHERE id=$1`, tag.ID)
		noErr(t, err)
	})
	noErr(t, a.MergeRecoTag(ctx, admin, drinks, tag.ID))
	tamper(t, `UPDATE branches SET business_type='tea' WHERE id=$1`, s.branchID)
	post := storePost(t, s, "新品上架，欢迎来尝一尝 "+word("r"))
	tagNow(t)
	var got int
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce((SELECT tag_id FROM post_tags WHERE post_id=$1 ORDER BY w DESC LIMIT 1), 0)`, post).Scan(&got))
	if got != tag.ID {
		t.Fatalf("a tea shop's post is of tag %d, want %d, which 奶茶咖啡甜品 was merged into", got, tag.ID)
	}
}

// B55b-19: two tags with more words together than one may have are not
// merged, for the one left could not be saved again; the words keep their order.
func TestR13MergeTagsWords(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := adminActor(t)
	mk := func(pre string, n int) int {
		t.Helper()
		var words []string
		for i := range n {
			words = append(words, fmt.Sprintf("%s%d", pre, 900-i))
		}
		tag, err := a.SaveRecoTag(ctx, admin, 0, app.RecoTagIn{Code: word("mw"), Group: "fun", Life: "normal", Sort: 902, Names: map[string]string{"zh": "词" + word("m")}, Words: words})
		noErr(t, err)
		return tag.ID
	}
	p1, p2, p3 := word("wa"), word("wb"), word("wc")
	one, two, big := mk(p1, 3), mk(p2, 2), mk(p3, 199)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM reco_tags WHERE id = ANY($1)`, []int{one, two})
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM reco_tags WHERE id = $1`, big)
	})
	wantCode(t, a.MergeRecoTag(ctx, admin, one, big), "RECO_MERGE_WORDS")
	noErr(t, a.MergeRecoTag(ctx, admin, one, two))
	var words []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT words FROM reco_tags WHERE id=$1`, two).Scan(&words))
	if want := []string{p2 + "900", p2 + "899", p1 + "900", p1 + "899", p1 + "898"}; !slices.Equal(words, want) {
		t.Fatalf("the words: %v, want %v", words, want)
	}
}

// B55b-7: a word that was merged into another counts as that one when it is
// looked for.
func TestR13SearchMergedWord(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	old, now := word("oldvisa"), word("newvisa")
	post := recoPost(t, writer, s, "签证的事", "")
	kws := facets(t, post, nil, old, now)
	noErr(t, a.MergeRecoKeyword(ctx, adminActor(t), kws[0], kws[1]))
	ann := eater(t, s)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	noErr(t, a.TasteSearch(ctx, ann, old, "zh"))
	if i := interestOf(t, ann, "kw", kws[1]); !about(i.long, 2) {
		t.Fatalf("the merged word looked for: %+v, want 2 on the one it is now", i)
	}
}

// B55b-8: a week of orders adds so much to a tag, whatever kinds of store
// they were at: a quick one and a full one are both 探店.
func TestR13OrderWeekByTag(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	quick, full := newStore(t, false), newStore(t, false)
	tamper(t, `UPDATE branches SET business_type = 'quick' WHERE id=$1`, quick.branchID)
	tamper(t, `UPDATE branches SET business_type = 'full' WHERE id=$1`, full.branchID)
	ann, phone := customer(t)
	at := time.Now()
	var turns bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT date_trunc('week', now() + interval '30 minutes') > now()`).Scan(&turns))
	if turns {
		at = at.Add(31 * time.Minute)
	}
	tamper(t, `UPDATE post_attribution SET taste_until = $1`, at)
	at = at.Add(5 * time.Minute)
	for i := 0; i < 2; i++ {
		for _, s := range []*store{quick, full} {
			o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}}, false, nil)
			noErr(t, err)
			finishPickup(t, o, s.staff)
		}
	}
	tamper(t, `UPDATE orders SET completed_at = $2 WHERE customer_id = $1`, ann, at.Add(-2*time.Minute))
	_, err := a.TasteOrdersAt(ctx, at)
	noErr(t, err)
	if i := interestOf(t, ann, "tag", tagID(t, "eatout")); !about(i.long, 3) {
		t.Fatalf("two orders at each of two kinds of one tag in a week: %v (3)", i.long)
	}
	tamper(t, `UPDATE post_attribution SET taste_until = now()`)
}

// B55b-13: a tag picked twice at once, or picked, muted, let be and picked
// again, is worth one picking.
func TestR13PickOnce(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	ann := eater(t, s)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	hot := tagID(t, "hotpot")
	for _, err := range atOnce(4, func(int) error {
		_, err := a.RecoPick(ctx, ann, []int{int(hot)}, "zh")
		return err
	}) {
		noErr(t, err)
	}
	if i := interestOf(t, ann, "tag", hot); !about(i.long, 10) {
		t.Fatalf("picked by four presses at once: %v (10)", i.long)
	}
	post := recoPost(t, writer, s, "火锅", "")
	facets(t, post, map[string]float64{"hotpot": 1})
	noErr(t, a.PostFeedback(ctx, ann, post, "tag", hot, true))
	noErr(t, a.PostFeedback(ctx, ann, post, "", 0, false))
	_, err = a.RecoPick(ctx, ann, []int{int(hot)}, "zh")
	noErr(t, err)
	if i := interestOf(t, ann, "tag", hot); !about(i.long, 10) {
		t.Fatalf("muted, let be, picked again: %v (10)", i.long)
	}
}

// B55b-11: "少看这类内容" holds with the interests switched off too, and is
// listed on the reader's page to be taken back.
func TestR13MutedWithInterestsOff(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, home, writer := recoTalk(t)
	ownOnly(t, home)
	ann := eater(t, s)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	off := false
	_, err = a.SaveRecoMine(ctx, ann, app.RecoMineIn{On: &off}, "zh")
	noErr(t, err)
	said := recoPost(t, writer, s, "说少看的那条火锅", "")
	facets(t, said, map[string]float64{"hotpot": 1})
	pot := recoPost(t, eater(t, s), s, "另一条火锅", "")
	facets(t, pot, map[string]float64{"hotpot": 1})
	plain := recoPost(t, eater(t, s), s, "下班路上", "publish_at = publish_at - interval '3 hours'")
	facets(t, plain, nil)
	me := app.PostViewer{CustomerID: ann, Lang: "zh"}
	rec := func() map[int64]int {
		t.Helper()
		list, _ := plazaPostsAs(t, me, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
		return placesOf(list)
	}
	if at := rec(); at[pot] > at[plain] {
		t.Fatalf("before it is said, the newer one is first: %v", at)
	}
	noErr(t, a.PostFeedback(ctx, ann, said, "tag", 0, true))
	if at := rec(); at[pot] < at[plain] {
		t.Fatalf("see less of 火锅 with the interests off: %v, want the plain one (%d) before %d", at, plain, pot)
	}
	mine, err := a.RecoMineOf(ctx, ann, "zh")
	noErr(t, err)
	if mine.On || len(mine.Tags) != 0 || len(mine.Muted) != 1 || int64(mine.Muted[0].ID) != tagID(t, "hotpot") {
		t.Fatalf("the reader's page: %+v", mine)
	}
}

// B55b-16: where one showing is enough (fresh_run 1), a kind the reader has
// nothing of rests from "换换口味" after the first.
func TestR13FreshRunOfOne(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, home, _ := recoTalk(t)
	ownOnly(t, home)
	recoRulesAs(t, `{"fresh_run":1}`)
	for i := 0; i < 12; i++ {
		facets(t, recoPost(t, eater(t, s), s, "毛肚七上八下", ""), map[string]float64{[]string{"hotpot", "cooking"}[i%2]: 1})
	}
	for i := 0; i < 4; i++ {
		facets(t, recoPost(t, eater(t, s), s, "我家的猫会开门", `heat_views = 30, heat_q = 140, publish_at = now() - interval '2 days'`), map[string]float64{"pets": 1})
	}
	ann := eater(t, s)
	_, err := a.RecoPick(ctx, ann, []int{int(tagID(t, "hotpot")), int(tagID(t, "cooking"))}, "zh")
	noErr(t, err)
	fresh := func() (n int) {
		t.Helper()
		page, err := a.PlazaFeed(ctx, app.PostViewer{CustomerID: ann, Lang: "zh"}, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
		noErr(t, err)
		for _, f := range page.Posts {
			if f.Reason == "fresh" {
				n++
			}
		}
		return n
	}
	if n := fresh(); n != 1 {
		t.Fatalf("the first batch: %d cards say 换换口味", n)
	}
	var until *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT fresh_until FROM customer_interests WHERE customer_id=$1 AND kind='tag' AND ref_id=$2`, ann, tagID(t, "pets")).Scan(&until))
	if until == nil || time.Until(*until) < 13*24*time.Hour {
		t.Fatalf("shown once where once is enough: rests until %v, want 14 days", until)
	}
	if n := fresh(); n != 0 {
		t.Fatalf("resting: %d cards say 换换口味", n)
	}
}

// B55a-6, B55b-17: cleared in the middle of a day, "推荐" forgets what was
// met before that and goes by what is met after it: a post opened after is
// not recommended again, and the count of "为什么推荐这条" begins there.
func TestR13ClearedThatDay(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, home, writer := recoTalk(t)
	ownOnly(t, home)
	ann := eater(t, s)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	var ids []int64
	for i := 0; i < 5; i++ {
		id := recoPost(t, eater(t, s), s, "火锅第几家", "")
		facets(t, id, map[string]float64{"hotpot": 1})
		ids = append(ids, id)
	}
	why := recoPost(t, writer, s, "还没看过的火锅", "")
	facets(t, why, map[string]float64{"hotpot": 1})
	me := app.PostViewer{CustomerID: ann, Lang: "zh"}
	open := func(ids ...int64) { t.Helper(); metVia(t, ann, "", home, "open", "plaza", "city", ids...) }
	rec := func() map[int64]int {
		t.Helper()
		list, _ := plazaPostsAs(t, me, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
		return placesOf(list)
	}
	open(ids[0], ids[1], ids[2])
	if at := rec(); len(at) != 3 {
		t.Fatalf("three opened of six: %v", at)
	}
	_, err = a.RecoClear(ctx, ann, "zh")
	noErr(t, err)
	if at := rec(); len(at) != 6 {
		t.Fatalf("cleared, all may be recommended again: %v", at)
	}
	// opened after it: one seen before and one not
	open(ids[0], ids[3])
	at := rec()
	if _, in := at[ids[0]]; in {
		t.Fatalf("opened again after the clearing, and recommended all the same: %v", at)
	}
	if _, in := at[ids[3]]; in || len(at) != 4 {
		t.Fatalf("opened after the clearing, that day: %v", at)
	}
	// strong enough to say so: opened 5 in these 30 days, 2 since
	tamper(t, `UPDATE customer_interests SET w_long = 30, w_recent = 30 WHERE customer_id=$1`, ann)
	w, err := a.PostWhyOf(ctx, me, why, home, nil)
	noErr(t, err)
	i := slices.IndexFunc(w.Reasons, func(l app.WhyLine) bool { return l.K == "tag" })
	if i < 0 || w.Reasons[i].N != 2 {
		t.Fatalf("why: %+v, want the tag with 2 opened", w.Reasons)
	}
}

// B55b-18: an interest is new from when it began to count, not from when a
// line of nothing was kept for it.
func TestR13NewByWhenItGrew(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	ann := eater(t, s)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	kids := tagID(t, "kids")
	// passed over two weeks ago: a line, with nothing in it
	tamper(t, `INSERT INTO customer_interests (customer_id, kind, ref_id, skips, created_at, updated_at)
		VALUES ($1, 'tag', $2, 2, now() - interval '14 days', now() - interval '14 days')`, ann, kids)
	for i := 0; i < 2; i++ {
		post := recoPost(t, writer, s, "育儿", "")
		facets(t, post, map[string]float64{"kids": 1})
		_, err := a.LikePost(ctx, ann, post, true)
		noErr(t, err)
	}
	mine := func() app.RecoMineTag {
		t.Helper()
		m, err := a.RecoMineOf(ctx, ann, "zh")
		noErr(t, err)
		if len(m.Tags) != 1 {
			t.Fatalf("her interests: %+v", m.Tags)
		}
		return m.Tags[0]
	}
	if x := mine(); !x.New {
		t.Fatalf("liked twice today: %+v, want it new", x)
	}
	tasteAge(t, ann, 4)
	tamper(t, `UPDATE customer_interests SET grew_at = grew_at - interval '4 days' WHERE customer_id=$1`, ann)
	if x := mine(); x.New {
		t.Fatalf("four days on: %+v", x)
	}
}

// B55b-24 and F30a-22: a tag taken out goes with the words that stood under
// it; and one the reader picked is listed however many stronger ones there are.
func TestR13MineTags(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	ann := eater(t, s)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	post := recoPost(t, writer, s, "毛肚", "")
	kws := facets(t, post, map[string]float64{"hotpot": 1}, word("maodu"))
	_, err = a.LikePost(ctx, ann, post, true)
	noErr(t, err)
	hot := tagID(t, "hotpot")
	_, err = a.RecoDrop(ctx, ann, "tag", hot, "zh")
	noErr(t, err)
	if i, w := interestOf(t, ann, "tag", hot), interestOf(t, ann, "kw", kws[0]); i.found || w.found {
		t.Fatalf("taken out: the tag %+v, its word %+v", i, w)
	}
	// thirteen strong ones, and one just picked
	tamper(t, `INSERT INTO customer_interests (customer_id, kind, ref_id, w_long, w_recent) SELECT $1, 'tag', id, 40, 40 FROM reco_tags
		WHERE NOT off AND code <> 'visa' ORDER BY id LIMIT 13`, ann)
	m, err := a.RecoPick(ctx, ann, []int{int(tagID(t, "visa"))}, "zh")
	noErr(t, err)
	i := slices.IndexFunc(m.Tags, func(x app.RecoMineTag) bool { return int64(x.ID) == tagID(t, "visa") })
	if len(m.Tags) != 13 || i != 12 || !m.Tags[i].Picked {
		t.Fatalf("%d listed, the picked one at %d: want the twelve strongest and it", len(m.Tags), i)
	}
}

// B55b-5, B55b-20: a word merged into one that is off is not put on a new
// post, and of more words than a post has room for the first the model gave
// stay, none kept that is on no post.
func TestR13KeywordsGiven(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50
		r.AIOn, r.AIModel = true, "stub"
	})
	_, s, writer := heatCity(t)
	admin := adminActor(t)
	old, off := word("maocai"), word("malatang")
	seed, err := customerPost(t, writer, s, "先有这两个词 "+word("r"))
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	kws := facets(t, seed.ID, nil, old, off)
	noErr(t, a.MergeRecoKeyword(ctx, admin, kws[0], kws[1]))
	noErr(t, a.SetRecoKeyword(ctx, admin, kws[1], true))
	post, err := customerPost(t, writer, s, "stubany 吃这个 #"+old)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if r := recoOf(t, post.ID); !r.tagged || slices.Contains(r.keywords, off) || slices.Contains(r.keywords, old) {
		t.Fatalf("a word merged into one that is off: %+v", r)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT posts FROM reco_keywords WHERE id=$1`, kws[1]).Scan(&n))
	if n != 0 {
		t.Fatalf("the word that is off is on %d posts", n)
	}
	// eight words, the first six by the model's order, which is not the letters'
	var given []string
	for _, l := range "zyxwvuts" {
		given = append(given, string(l)+word("kw"))
	}
	many, err := customerPost(t, writer, s, "stubany #"+strings.Join(given, " #"))
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	got := recoOf(t, many.ID).keywords
	want := slices.Clone(given[:6])
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("the words: %v, want the first six given %v", got, want)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM reco_keywords WHERE word = ANY($1)`, given).Scan(&n))
	if n != 6 {
		t.Fatalf("%d of the eight are kept, want the six on the post", n)
	}
}

// B55a-7, B55a-16: one thing of a post given back to be worked out by
// itself leaves the rest as the model had it, and a request never leaves
// its city, not for the minute until it is worked out.
func TestR13GivenBack(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50
		r.AIOn, r.AIModel = true, "stub"
	})
	_, s, writer := heatCity(t)
	admin := adminActor(t)
	k := word("kept")
	post, err := customerPost(t, writer, s, "分享红烧肉的做法 stubcountry #"+k)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	was := recoOf(t, post.ID)
	if was.travel != "country" || was.taggedBy != "ai" || !slices.Contains(was.keywords, k) {
		t.Fatalf("as the model had it: %+v", was)
	}
	staysHome(t, []int64{post.ID})
	_, err = a.SaveRecoPost(ctx, admin, post.ID, app.RecoPostIn{Life: "fast"}, "zh")
	noErr(t, err)
	_, err = a.SaveRecoPost(ctx, admin, post.ID, app.RecoPostIn{LifeAuto: true}, "zh")
	noErr(t, err)
	tagNow(t)
	recoOf(t, post.ID).is(t, "the life given back", was.travel, was.by, was.life, was.score, was.tags, was.keywords...)
	if r := recoOf(t, post.ID); r.taggedBy != "ai" {
		t.Fatalf("worked out again from what the model said: %+v", r)
	}
	ask, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "求推荐 附近有没有好吃的 " + word("r"), Topic: "ask", PlazaID: plazaOf(t, s)}, uniq("k"))
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	_, err = a.SaveRecoPost(ctx, admin, ask.ID, app.RecoPostIn{Travel: "any"}, "zh")
	noErr(t, err)
	_, err = a.SaveRecoPost(ctx, admin, ask.ID, app.RecoPostIn{TravelAuto: true}, "zh")
	noErr(t, err)
	if r := recoOf(t, ask.ID); r.travel != "local_only" {
		t.Fatalf("a request given back, before it is worked out: %s, want local_only", r.travel)
	}
	tagNow(t)
}

// B55b-12: a post whose working out goes wrong does not hold up those after it.
func TestR13TagsGoOn(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, _, writer := recoTalk(t)
	bad := recoPost(t, writer, s, "这一条会出错", "")
	next := recoPost(t, eater(t, s), s, "这一条在后面，火锅真好吃", "")
	tagNow(t)
	tamper(t, `UPDATE posts SET tagged_at = NULL WHERE id = ANY($1)`, []int64{bad, next})
	name := "r13_bad_" + strconv.FormatInt(bad, 10)
	tamper(t, `CREATE FUNCTION `+name+`() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.id = `+strconv.FormatInt(bad, 10)+` AND NEW.tagged_at IS NOT NULL THEN RAISE EXCEPTION 'broken on purpose'; END IF; RETURN NEW; END $$`)
	tamper(t, `CREATE TRIGGER `+name+` BEFORE UPDATE ON posts FOR EACH ROW EXECUTE FUNCTION `+name+`()`)
	drop := func() {
		_, _ = testApp.DB.Exec(context.Background(), `DROP FUNCTION IF EXISTS `+name+`() CASCADE`)
	}
	t.Cleanup(drop)
	_, _ = a.RunPostTags(ctx)
	if r := recoOf(t, next); !r.tagged || len(r.tags) == 0 {
		t.Fatalf("the one behind it: %+v", r)
	}
	if r := recoOf(t, bad); r.tagged {
		t.Fatalf("the one that goes wrong: %+v", r)
	}
	drop()
	tagNow(t)
	if r := recoOf(t, bad); !r.tagged {
		t.Fatalf("once it does not: %+v", r)
	}
}

// B55a-3: what those one follows post on their own page only (not in the
// plaza) takes no place of the followed in "推荐": it was picked, not found
// again when the page was put together, and the batch was short.
func TestR13FollowedOutsidePlaza(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s, home, _ := recoTalk(t)
	ownOnly(t, home)
	ann := eater(t, s)
	_, err := a.JoinCommunity(ctx, ann, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	_, err = a.FollowStore(ctx, ann, s.slug, "store", true)
	noErr(t, err)
	var out []int64
	for i := 0; i < 3; i++ {
		id := storePost(t, s, "只在店里的动态 "+word("r"))
		tamper(t, `UPDATE posts SET plaza = '', plaza_id = NULL WHERE id=$1`, id)
		out = append(out, id)
	}
	for i := 0; i < 11; i++ {
		recoPost(t, eater(t, s), s, "本城的", "")
	}
	page, err := a.PlazaFeed(ctx, app.PostViewer{CustomerID: ann, Lang: "zh"}, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
	noErr(t, err)
	at := placesOf(page.Posts)
	if len(page.Posts) != 10 {
		t.Fatalf("a batch of %d, want 10", len(page.Posts))
	}
	for _, id := range out {
		if _, in := at[id]; in {
			t.Fatalf("a post kept to the store's page is in 推荐: %v", at)
		}
	}
}

// B55a-5: with four days for a new post's first readers, one that did not
// find them is counted once the four days are over.
func TestR13TrialsOfFourDays(t *testing.T) {
	a := need(t)
	s, _, writer := recoTalk(t)
	recoRulesAs(t, `{"trial_hours":96,"trial_views":50}`)
	post := recoPost(t, writer, s, "四天没人看", "publish_at = now() - interval '97 hours'")
	young := recoPost(t, eater(t, s), s, "才两天", "publish_at = now() - interval '48 hours'")
	noErr(t, a.CloseTrials(context.Background()))
	n := func(id int64) *int {
		t.Helper()
		var n *int
		noErr(t, a.DB.QueryRow(context.Background(), `SELECT trial_seen FROM posts WHERE id=$1`, id).Scan(&n))
		return n
	}
	if x := n(post); x == nil || *x != 0 {
		t.Fatalf("four days over: %v, want 0 readers written down", deref(x))
	}
	if x := n(young); x != nil {
		t.Fatalf("two days in: %v, want nothing yet", *x)
	}
}

// B55a-8: a like given this week to a post met last week is this week's.
func TestR13BoardActsByPeriod(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	aloneIn(t, p.cc)
	home := plazaOf(t, s)
	post := recoPost(t, writer, s, "上周看过的", "publish_at = now() - interval '9 days'")
	ann, bob := eater(t, s), eater(t, s)
	metVia(t, ann, "", home, "view", "plaza", "rec:city", post)
	metVia(t, bob, "", home, "view", "plaza", "rec:city", post)
	marksBack(t, 9, post)
	_, err := a.LikePost(ctx, ann, post, true)
	noErr(t, err)
	tamper(t, `UPDATE post_likes SET created_at = now() - interval '9 days' WHERE post_id=$1 AND customer_id=$2`, post, ann)
	_, err = a.LikePost(ctx, bob, post, true)
	noErr(t, err)
	b, err := a.RecoBoardOf(ctx, p.cc, true)
	noErr(t, err)
	if b.Was.Views != 2 || b.Was.Acts != 1 {
		t.Fatalf("the week before: met %d, answered %d; want 2 and 1, whoever comes back to it later", b.Was.Views, b.Was.Acts)
	}
}
