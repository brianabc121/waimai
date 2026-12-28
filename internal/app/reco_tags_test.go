package app_test

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

type recoRow struct {
	travel, by, life, taggedBy string
	score                      int
	tagged                     bool
	tags                       map[string]float64
	keywords                   []string
}

// recoOf reads what was worked out of a post.
func recoOf(t *testing.T, postID int64) recoRow {
	t.Helper()
	ctx := context.Background()
	r := recoRow{tags: map[string]float64{}}
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT travel, travel_by, life, content_score, tagged_at IS NOT NULL, tagged_by FROM posts WHERE id=$1`, postID).
		Scan(&r.travel, &r.by, &r.life, &r.score, &r.tagged, &r.taggedBy))
	rows, err := testApp.DB.Query(ctx, `SELECT t.code, pt.w FROM post_tags pt JOIN reco_tags t ON t.id = pt.tag_id WHERE pt.post_id=$1`, postID)
	noErr(t, err)
	for rows.Next() {
		var code string
		var w float64
		noErr(t, rows.Scan(&code, &w))
		r.tags[code] = math.Round(w*1000) / 1000
	}
	noErr(t, rows.Err())
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coalesce(array_agg(k.word ORDER BY k.word), '{}') FROM post_keywords pk JOIN reco_keywords k ON k.id = pk.kw_id
		WHERE pk.post_id=$1`, postID).Scan(&r.keywords))
	return r
}

func (r recoRow) is(t *testing.T, what, travel, by, life string, score int, tags map[string]float64, keywords ...string) {
	t.Helper()
	if r.travel != travel || r.by != by || r.life != life || r.score != score {
		t.Fatalf("%s: %s by %s, %s, score %d; want %s by %s, %s, %d", what, r.travel, r.by, r.life, r.score, travel, by, life, score)
	}
	if len(r.tags) != len(tags) {
		t.Fatalf("%s: tags %v, want %v", what, r.tags, tags)
	}
	for c, w := range tags {
		if r.tags[c] != w {
			t.Fatalf("%s: tags %v, want %v", what, r.tags, tags)
		}
	}
	slices.Sort(keywords)
	slices.Sort(r.keywords)
	if strings.Join(r.keywords, ",") != strings.Join(keywords, ",") {
		t.Fatalf("%s: keywords %v, want %v", what, r.keywords, keywords)
	}
}

func tagNow(t *testing.T) {
	t.Helper()
	// other tests' posts wait too: until none is left
	for {
		n, err := testApp.RunPostTags(context.Background())
		noErr(t, err)
		if n == 0 {
			return
		}
	}
}

// A post is worked out by the rules when no model reads it
// (docs/PLAZA_RECO_DESIGN.md RC5, RC39): what it is about, how far it may
// travel, how long it stays useful, how good its content is. The numbers
// are worked out by hand.
func TestRecoTagsByRule(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	_, s, writer := heatCity(t)

	// 晒单 2 + 好吃 1 + 人均 1 = 4, kept as 3; 火锅 1 + 毛肚 1 = 2: 3/5 and 2/5.
	// 20-odd letters and no picture: 30 + 10.
	show, err := customerPost(t, writer, s, "这家火锅店的毛肚真好吃，人均 500 "+word("r"))
	noErr(t, err)
	if r := recoOf(t, show.ID); r.tagged || len(r.tags) != 0 || r.travel != "local" {
		t.Fatalf("before it is worked out: %+v", r)
	}
	// asking for a recommendation never leaves its city, and is soon out of date
	ask, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "求推荐 附近有没有好吃的兰州拉面 " + word("r"), Topic: "ask", PlazaID: plazaOf(t, s)}, uniq("k"))
	noErr(t, err)
	// a tea shop's post: its kind; a parcel agent's is of its country
	_, err = a.DB.Exec(ctx, `UPDATE branches SET business_type='tea' WHERE id=$1`, s.branchID)
	noErr(t, err)
	// ten letters or more whatever the made-up word is (it can be as short as
	// two letters, and under ten the words earn nothing)
	tea := storePost(t, s, "新品上架，欢迎来尝一尝 "+word("r"))
	parcel := newStore(t, false)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET business_type='parcel', service_modes='{parcel}' WHERE id=$1`, parcel.branchID)
	noErr(t, err)
	sent := storePost(t, parcel, "本周集运到马尼拉的时效 "+word("r"))
	tagNow(t)

	// its keywords, no model having read it, are the words of the table
	// found in it (§25.9: the table starts with some three hundred): 火锅店
	// and 毛肚; 火锅 is inside 火锅店 and says nothing more
	recoOf(t, show.ID).is(t, "a customer's 晒单", "local", "rule", "normal", 40, map[string]float64{"eatout": 0.6, "hotpot": 0.4}, "火锅店", "毛肚")
	// 求推荐: the topic 2 + the word 1 = 3; 好吃 1 for 探店: 3/4 and 1/4
	recoOf(t, ask.ID).is(t, "a request", "local_only", "rule", "fast", 40, map[string]float64{"ask": 0.75, "eatout": 0.25}, "兰州拉面")
	recoOf(t, tea).is(t, "a tea shop's", "local", "rule", "normal", 40, map[string]float64{"drinks": 1})
	// 集运 1 + its kind 2
	recoOf(t, sent).is(t, "a parcel agent's", "country", "rule", "normal", 40, map[string]float64{"shipping": 1}, "集运")
	if r := recoOf(t, show.ID); !r.tagged || r.taggedBy != "rule" {
		t.Fatalf("worked out by the rules: %+v", r)
	}

	// changed, it is worked out again; meanwhile it is of its city
	_, err = a.EditCustomerPost(ctx, writer, show.ID, app.CustomerPostIn{Body: "今天自己在家做红烧肉，做法很简单 " + word("r"), Topic: "show"})
	noErr(t, err)
	if r := recoOf(t, show.ID); r.tagged || r.travel != "local" {
		t.Fatalf("after the change: %+v", r)
	}
	tagNow(t)
	// 做法 1 + 红烧 1 = 2 for 家常做法; 晒单 2 for 探店: half each; a recipe stays useful
	recoOf(t, show.ID).is(t, "changed", "local", "rule", "normal", 40, map[string]float64{"eatout": 0.5, "cooking": 0.5}, "红烧肉")
	// another topic alone is worked out again too: asked, it never leaves
	_, err = a.EditCustomerPost(ctx, writer, show.ID, app.CustomerPostIn{Body: "今天自己在家做红烧肉，做法很简单 " + word("r"), Topic: "ask"})
	noErr(t, err)
	tagNow(t)
	if r := recoOf(t, show.ID); r.travel != "local_only" || r.life != "fast" {
		t.Fatalf("asked now: %+v", r)
	}

	// a tag switched off is not given to new posts; the posts that had it keep it
	page, err := a.RecoTagsOf(ctx)
	noErr(t, err)
	var drinks *app.RecoTag
	for _, tg := range page.Tags {
		if tg.Code == "drinks" {
			drinks = tg
		}
	}
	if drinks == nil || drinks.Posts < 1 || len(page.Groups) != 9 || page.Posts < 4 || page.Tagged < 4 {
		t.Fatalf("the page of the tags: %+v %+v", drinks, page)
	}
	admin := adminActor(t)
	off := app.RecoTagIn{Group: drinks.Group, Life: drinks.Life, Sort: drinks.Sort, Names: drinks.Names, Words: drinks.Words, Off: true}
	_, err = a.SaveRecoTag(ctx, admin, drinks.ID, off)
	noErr(t, err)
	t.Cleanup(func() {
		off.Off = false
		_, err := a.SaveRecoTag(context.Background(), admin, drinks.ID, off)
		noErr(t, err)
	})
	tea2 := storePost(t, s, "新品奶茶 "+word("r"))
	tagNow(t)
	if r := recoOf(t, tea2); len(r.tags) != 0 || !r.tagged {
		t.Fatalf("a tag that is off: %+v", r)
	}
	if r := recoOf(t, tea); r.tags["drinks"] != 1 {
		t.Fatalf("the post that had it: %+v", r)
	}
}

// The model says what a post is about in the call that checks it (RC5 ②,
// RC38, RC77): how far it may travel where the rules leave it open, its
// tags, its keywords, kept one way however written.
func TestRecoTagsByModel(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50
		r.AIOn, r.AIModel = true, "stub"
	})
	_, s, writer := heatCity(t)
	k1, k2 := "红烧"+word("肉"), "家常"+word("菜")

	// the stand-in model: "stubany" is of use anywhere, the words after # are keywords
	recipe, err := customerPost(t, writer, s, "分享红烧肉的做法 stubany #"+k1+" #"+k2)
	noErr(t, err)
	// asked for, it stays in its city whatever the model says
	ask, err := a.CreateCustomerPost(ctx, writer, app.CustomerPostIn{Body: "求推荐 stubany #" + k1, Topic: "ask", PlazaID: plazaOf(t, s)}, uniq("k"))
	noErr(t, err)
	// the same word in Traditional Chinese and capitals is the same word
	again, err := customerPost(t, writer, s, "又做了一次 stubcountry #"+strings.ToUpper(k1))
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))

	// 做法 1 + 红烧 1 for 家常做法, alone: a recipe stays useful. 30 + 10 for its 20-odd letters.
	recoOf(t, recipe.ID).is(t, "a recipe", "any", "ai", "ever", 40, map[string]float64{"cooking": 1}, k1, k2)
	// the stand-in finds 求推荐 for one tag and 红烧 (in the keyword) for another: half each
	recoOf(t, ask.ID).is(t, "a request", "local_only", "rule", "fast", 40, map[string]float64{"ask": 0.5, "cooking": 0.5}, k1)
	if r := recoOf(t, again.ID); r.travel != "country" || r.by != "ai" || r.taggedBy != "ai" || strings.Join(r.keywords, ",") != k1 {
		t.Fatalf("the same word written otherwise: %+v", r)
	}
	var posts int
	var shown string
	noErr(t, a.DB.QueryRow(ctx, `SELECT posts, shown FROM reco_keywords WHERE word=$1`, k1).Scan(&posts, &shown))
	if posts != 3 || shown != k1 {
		t.Fatalf("the keyword: %d posts, shown %q", posts, shown)
	}
	// the sweep leaves what the model worked out
	tagNow(t)
	if r := recoOf(t, recipe.ID); r.taggedBy != "ai" || r.travel != "any" {
		t.Fatalf("after the sweep: %+v", r)
	}

	// changed: of its city until the model read it again
	_, err = a.EditCustomerPost(ctx, writer, recipe.ID, app.CustomerPostIn{Body: "分享红烧肉的做法，改了一下 #" + k2, Topic: "show"})
	noErr(t, err)
	if r := recoOf(t, recipe.ID); r.tagged || r.travel != "local" || r.by != "rule" {
		t.Fatalf("after the change: %+v", r)
	}
	noErr(t, a.RunJobs(ctx))
	// the model is not sure this time: its city, as the rules have it (RC5 ③)
	recoOf(t, recipe.ID).is(t, "read again", "local", "rule", "ever", 40, map[string]float64{"cooking": 1}, k2)
	if r := recoOf(t, recipe.ID); r.taggedBy != "ai" {
		t.Fatalf("read again by the model: %+v", r)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT posts FROM reco_keywords WHERE word=$1`, k1).Scan(&posts))
	if posts != 2 {
		t.Fatalf("the keyword it lost: %d posts", posts)
	}

	// the platform's page: merged, the posts of one word have the other
	admin := adminActor(t)
	list, err := a.RecoKeywords(ctx, k1, "", 1)
	noErr(t, err)
	if list.Total != 1 || list.Items[0].Posts != 2 || list.Items[0].Posts30 != 2 {
		t.Fatalf("the list: %+v", list)
	}
	id1 := list.Items[0].ID
	var id2 int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM reco_keywords WHERE word=$1`, k2).Scan(&id2))
	wantCode(t, a.MergeRecoKeyword(ctx, admin, id1, id1), "RECO_MERGE_SELF")
	noErr(t, a.MergeRecoKeyword(ctx, admin, id1, id2))
	if r := recoOf(t, ask.ID); strings.Join(r.keywords, ",") != k2 {
		t.Fatalf("merged: %+v", r)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT posts FROM reco_keywords WHERE id=$1`, id2).Scan(&posts))
	if posts != 3 {
		t.Fatalf("the word that took them: %d posts", posts)
	}
	wantCode(t, a.MergeRecoKeyword(ctx, admin, id2, id1), "RECO_MERGE_SELF") // into one that is off
	// who writes the merged word from now on gets the other
	next, err := customerPost(t, writer, s, "第三次 #"+k1)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if r := recoOf(t, next.ID); strings.Join(r.keywords, ",") != k2 {
		t.Fatalf("the merged word written again: %+v", r)
	}
	// switched off, it comes off the posts and is not found again
	noErr(t, a.SetRecoKeyword(ctx, admin, id2, true))
	if r := recoOf(t, next.ID); len(r.keywords) != 0 {
		t.Fatalf("switched off: %+v", r)
	}
	last, err := customerPost(t, writer, s, "第四次 #"+k2)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if r := recoOf(t, last.ID); len(r.keywords) != 0 || !r.tagged {
		t.Fatalf("a word that is off: %+v", r)
	}
	if list, err = a.RecoKeywords(ctx, k2, "off", 1); err != nil || list.Total != 1 || !list.Items[0].Off {
		t.Fatalf("the list of those off: %+v %v", list, err)
	}

	// no model: the words the table has are found in the text
	noErr(t, a.SetRecoKeyword(ctx, admin, id2, false))
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	plain, err := customerPost(t, writer, s, "今天的"+k2+"不错")
	noErr(t, err)
	tagNow(t)
	if r := recoOf(t, plain.ID); r.taggedBy != "rule" || strings.Join(r.keywords, ",") != k2 {
		t.Fatalf("found by the rules: %+v", r)
	}
}

// The platform adds, changes and merges tags (§12.6).
func TestRecoTagAdmin(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	admin := adminActor(t)
	_, s, writer := heatCity(t)
	w1, w2 := word("甲"), word("乙")
	code := func() string { return word("t") }

	for name, in := range map[string]app.RecoTagIn{
		"no group":         {Code: code(), Group: "nope", Names: map[string]string{"zh": "测试"}},
		"no Chinese name":  {Code: code(), Group: "food", Names: map[string]string{"en": "Test"}},
		"a bad code":       {Code: "Bad Code", Group: "food", Names: map[string]string{"zh": "测试"}},
		"a bad life":       {Code: code(), Group: "food", Life: "forever", Names: map[string]string{"zh": "测试"}},
		"a word too short": {Code: code(), Group: "food", Names: map[string]string{"zh": "测试"}, Words: []string{"a"}},
	} {
		if _, err := a.SaveRecoTag(ctx, admin, 0, in); err == nil {
			t.Fatalf("%s: saved", name)
		}
	}
	one, err := a.SaveRecoTag(ctx, admin, 0, app.RecoTagIn{Code: code(), Group: "food", Names: map[string]string{"zh": "测试甲", "xx": "dropped"}, Words: []string{w1, w1, " "}})
	noErr(t, err)
	two, err := a.SaveRecoTag(ctx, admin, 0, app.RecoTagIn{Code: code(), Group: "fun", Life: "ever", Names: map[string]string{"zh": "测试乙", "en": "Test two"}, Words: []string{w2}})
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM reco_tags WHERE id = ANY($1)`, []int{one.ID, two.ID})
	})
	if one.Life != "normal" || len(one.Words) != 1 || len(one.Names) != 1 || two.Names["en"] != "Test two" {
		t.Fatalf("as saved: %+v %+v", one, two)
	}
	_, err = a.SaveRecoTag(ctx, admin, 0, app.RecoTagIn{Code: one.Code, Group: "food", Names: map[string]string{"zh": "又一个"}})
	wantCode(t, err, "RECO_TAG_TAKEN")

	// a post of both, one of the first alone
	both, err := customerPost(t, writer, s, "写到 "+w1+" 也写到 "+w2+" "+word("r"))
	noErr(t, err)
	first, err := customerPost(t, writer, s, "只写 "+w1+" "+word("r"))
	noErr(t, err)
	tagNow(t)
	// 晒单 2 for 探店, 1 each for the two: 2/4, 1/4, 1/4
	recoOf(t, both.ID).is(t, "both", "local", "rule", "normal", 40, map[string]float64{"eatout": 0.5, one.Code: 0.25, two.Code: 0.25})
	recoOf(t, first.ID).is(t, "the first", "local", "rule", "normal", 40, map[string]float64{"eatout": 0.667, one.Code: 0.333})

	wantCode(t, a.MergeRecoTag(ctx, admin, one.ID, one.ID), "RECO_MERGE_SELF")
	wantCode(t, a.MergeRecoTag(ctx, admin, one.ID, 99999999), "RECO_TAG_NOT_FOUND")
	noErr(t, a.MergeRecoTag(ctx, admin, one.ID, two.ID))
	// the two shares as one; the post of the first alone has the second
	recoOf(t, both.ID).is(t, "both, merged", "local", "rule", "normal", 40, map[string]float64{"eatout": 0.5, two.Code: 0.5})
	recoOf(t, first.ID).is(t, "the first, merged", "local", "rule", "normal", 40, map[string]float64{"eatout": 0.667, two.Code: 0.333})
	page, err := a.RecoTagsOf(ctx)
	noErr(t, err)
	for _, tg := range page.Tags {
		switch tg.ID {
		case one.ID:
			if !tg.Off || tg.MergedInto != two.ID {
				t.Fatalf("the merged tag: %+v", tg)
			}
		case two.ID:
			// its words are the other's now too: a new post of the first's word has it
			if len(tg.Words) != 2 || tg.Posts != 2 {
				t.Fatalf("the tag that took it: %+v", tg)
			}
		}
	}
	// merged away, it stays off and takes no more
	_, err = a.SaveRecoTag(ctx, admin, one.ID, app.RecoTagIn{Group: "food", Names: map[string]string{"zh": "测试甲"}})
	if err == nil {
		t.Fatal("a merged tag switched on again")
	}
	wantCode(t, a.MergeRecoTag(ctx, admin, two.ID, one.ID), "RECO_MERGE_SELF")
	later, err := customerPost(t, writer, s, "后来又写 "+w1+" "+word("r"))
	noErr(t, err)
	tagNow(t)
	recoOf(t, later.ID).is(t, "written after the merge", "local", "rule", "normal", 40, map[string]float64{"eatout": 0.667, two.Code: 0.333})
}
