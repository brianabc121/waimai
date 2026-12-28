package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// The interest tags grow by themselves (docs/PLAZA_RECO_DESIGN.md §25.11).

// growTag reads a tag by its code from the platform's page.
func growTag(t *testing.T, a *app.App, code string) *app.RecoTag {
	t.Helper()
	page, err := a.RecoTagsOf(context.Background())
	noErr(t, err)
	for _, tag := range page.Tags {
		if tag.Code == code {
			return tag
		}
	}
	return nil
}

// growClean takes away the tags a test had grow, and the day's look.
func growClean(t *testing.T, codes ...string) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM reco_tags WHERE code = ANY($1) AND id >= 100`, codes)
		_, _ = testApp.DB.Exec(ctx, `DELETE FROM reco_tag_grows WHERE day = current_date`)
	})
}

// The model proposes, the posts decide. Three kinds of posts no tag fits,
// each by enough people; the numbers by hand:
//
//	kind A  c1 新鲜事 "A"            本地新鲜事 2 + A 1   → 0.667 / 0.333
//	        c2 新鲜事 "A"            the same
//	        c3 新鲜事 "A"            the same
//	        c4 晒单 "A … A2"         探店 2 + A 2        → 0.5 / 0.5
//	        the store "A"           nothing + A 1       → 1
//	        c1 晒单 "A"              探店 2 + A 1        → 0.667 / 0.333
//	        6 posts by 5 writers (four customers and the store)
//	kind B  c1–c4 新鲜事, c1 and c2 晒单: 6 posts by 4 writers
//	kind C  the same with its own word
//	kind T  c3 晒单 twice, c4 once: 3 posts by 2 writers, too few
//
// One look makes two tags at most: A and B are made, C waits ("night").
func TestRecoTagsGrow(t *testing.T) {
	need(t)
	ctx := context.Background()
	answer := `{"tags":[]}`
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		anthropicStream(w, fmt.Sprintf("msg_grow_%d", n), "claude-haiku-5-5", answer, 5200, 600, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-grow"})
	admin := adminActor(t)
	quiet := func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 }
	// no model reads as the posts are written: the rules work them out
	communityRules(t, quiet)
	_, s, c1 := heatCity(t)
	plaza := plazaOf(t, s)
	c2, c3, c4 := eater(t, s), eater(t, s), eater(t, s)
	news := func(who int64, body string) int64 {
		t.Helper()
		p, err := testApp.CreateCustomerPost(ctx, who, app.CustomerPostIn{Body: body + " " + wordOf("zq", 8), Topic: "new", PlazaID: plaza, Lang: "zh"}, uniq("k"))
		noErr(t, err)
		if p.Status != "published" {
			t.Fatalf("the post is %s", p.Status)
		}
		return p.ID
	}
	show := func(who int64, body string) int64 {
		t.Helper()
		p, err := customerPost(t, who, s, body+" "+wordOf("zq", 8))
		noErr(t, err)
		if p.Status != "published" {
			t.Fatalf("the post is %s", p.Status)
		}
		return p.ID
	}
	// words of 12 letters, so that the rules' score of each post is known:
	// 30, and 10 for 10 letters or more (20 for 40)
	wa, wa2, wb, wc, wt := wordOf("growa", 12), wordOf("growaa", 12), wordOf("growb", 12), wordOf("growc", 12), wordOf("growt", 12)
	a1 := news(c1, "这周大家都在说 "+wa)
	news(c2, "我也去看了 "+wa)
	news(c3, wa+" 真的火了")
	a4 := show(c4, wa+" 和 "+wa2+" 一起，"+wa+" 更好")
	a5 := storePost(t, s, "本店也有 "+wa+" 了 "+wordOf("zq", 8))
	a6 := show(c1, "又去了一次 "+wa)
	var bs, cs []int64
	for _, c := range []int64{c1, c2, c3, c4} {
		bs = append(bs, news(c, "说说 "+wb))
		cs = append(cs, news(c, "聊聊 "+wc))
	}
	for _, c := range []int64{c1, c2} {
		bs = append(bs, show(c, "顺便 "+wb))
		cs = append(cs, show(c, "顺便 "+wc))
	}
	t1 := show(c3, "只有两个人在说 "+wt)
	show(c3, "还是 "+wt)
	show(c4, "我也说一次 "+wt)
	tagNow(t)
	recoOf(t, a1).is(t, "a 新鲜事 no tag's word is in", "local", "rule", "fast", 40, map[string]float64{"local_news": 1})
	// 50 letters: 30 + 20
	recoOf(t, a4).is(t, "a 晒单 no tag's word is in", "local", "rule", "normal", 50, map[string]float64{"eatout": 1})
	recoOf(t, a5).is(t, "a store's post the rules find nothing in", "local", "rule", "normal", 40, map[string]float64{})

	code := func() string { return word("g") }
	ca, cb, cc, ct := code(), code(), code(), code()
	growClean(t, ca, cb, cc, ct)
	proposal := func(code, group, zh, en, why string, words ...string) string {
		raw, err := json.Marshal(map[string]any{"code": code, "group": group, "life": "normal", "why": why,
			"names": map[string]string{"zh": zh, "en": en, "th": en + " th"}, "words": words})
		noErr(t, err)
		return string(raw)
	}
	na, nb, nc := "测试"+ca, "测试"+cb, "测试"+cc

	// ---- no model reads posts: nothing is made, none is asked ----
	run, err := a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	if run.Asked || run.Note != "no_model" || len(run.Made) != 0 || relay.count() != 0 || run.Loose < 21 || run.Posts < run.Loose {
		t.Fatalf("with no model: %+v", run)
	}

	// ---- with a model: A and B are made, C waits for the next look ----
	communityRules(t, func(r *app.CommunityRules) { quiet(r); r.AIOn, r.AIModel = true, "claude-haiku-5-5" })
	answer = `{"tags":[` + strings.Join([]string{
		// of A's words: 火锅 is a tag's, 减肥 is of what no tag is about, 的 too short
		proposal(ca, "fun", na, "Test "+ca, "好几个人在发这类内容", wa, wa2, "火锅", "减肥", "的"),
		proposal(cb, "life", nb, "Test "+cb, "B", wb),
		proposal(cc, "fun", nc, "Test "+cc, "C", wc),
		proposal(code(), "fun", "第四个", "A fourth", "cut: three are read", wt),
	}, ",") + `]}`
	var topFun int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT max(sort) FROM reco_tags WHERE grp = 'fun'`).Scan(&topFun))
	run, err = a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	if !run.Asked || run.Model != "claude-haiku-5-5" || run.Note != "" || relay.count() != 1 {
		t.Fatalf("the model was asked once: %+v, %d calls", run, relay.count())
	}
	if len(run.Made) != 2 || run.Made[0].Code != ca || run.Made[0].Name != na || run.Made[0].Posts != 6 || run.Made[0].Writers != 5 ||
		run.Made[1].Code != cb || run.Made[1].Posts != 6 || run.Made[1].Writers != 4 {
		t.Fatalf("made: %+v", run.Made)
	}
	if len(run.Dropped) != 1 || run.Dropped[0].Code != cc || run.Dropped[0].Why != "night" || run.Dropped[0].Posts != 6 || run.Dropped[0].Writers != 4 {
		t.Fatalf("not made: %+v", run.Dropped)
	}
	// what the model was shown: the tags in use, posts with no tag (not who
	// wrote them), and what no tag is about
	req := relay.req(1)
	for _, want := range []string{"eatout: 探店 (Restaurant finds)", "news: 时事新闻", wa, "Posts that fit no tag", "political views"} {
		if !strings.Contains(req.RawBody, want) {
			t.Fatalf("the model was not shown %q", want)
		}
	}
	if req.Body["max_tokens"] != float64(4000) || strings.Contains(req.RawBody, "customer:") {
		t.Fatalf("as asked: %v tokens", req.Body["max_tokens"])
	}
	var calls int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE feature = 'reco_grow' AND actor_kind = 'system'`).Scan(&calls))
	if calls < 1 {
		t.Fatal("the call is not in the usage")
	}

	// the tag as made: last of its group, the words that passed, by itself
	ta := growTag(t, a, ca)
	if ta == nil || ta.Off || ta.Group != "fun" || ta.Sort != topFun+10 || ta.MadeBy != "auto" || ta.Kept || ta.Retired ||
		strings.Join(ta.Words, ",") != wa+","+wa2 || ta.Names["zh"] != na || ta.Names["th"] == "" || ta.Posts != 6 {
		t.Fatalf("the tag made: %+v", ta)
	}
	if ta.MadeOf == nil || ta.MadeOf.Posts != 6 || ta.MadeOf.Writers != 5 || ta.MadeOf.Why != "好几个人在发这类内容" || ta.MadeOf.Day == "" {
		t.Fatalf("what it was made on: %+v", ta.MadeOf)
	}
	if seed := growTag(t, a, "eatout"); seed.MadeBy != "seed" || seed.MadeOf != nil {
		t.Fatalf("a tag that came with the system: %s", seed.MadeBy)
	}
	// its posts have it, beside what their topic says (the table above)
	recoOf(t, a1).is(t, "A, a 新鲜事", "local", "rule", "fast", 40, map[string]float64{"local_news": 0.667, ca: 0.333})
	recoOf(t, a4).is(t, "A, a 晒单 with two of its words", "local", "rule", "normal", 50, map[string]float64{"eatout": 0.5, ca: 0.5})
	recoOf(t, a5).is(t, "A, the store's", "local", "rule", "normal", 40, map[string]float64{ca: 1})
	recoOf(t, a6).is(t, "A, a 晒单", "local", "rule", "normal", 40, map[string]float64{"eatout": 0.667, ca: 0.333})
	recoOf(t, bs[0]).is(t, "B, a 新鲜事", "local", "rule", "fast", 40, map[string]float64{"local_news": 0.667, cb: 0.333})
	recoOf(t, cs[0]).is(t, "C is not made yet", "local", "rule", "fast", 40, map[string]float64{"local_news": 1})
	// a post written from now on gets it by the rules
	later := news(c2, "新的一条 "+wa)
	tagNow(t)
	recoOf(t, later).is(t, "a later post", "local", "rule", "fast", 40, map[string]float64{"local_news": 0.667, ca: 0.333})
	// the look is on the page, and in the platform's record
	page, err := a.RecoTagsOf(ctx)
	noErr(t, err)
	if g := page.Grow; g == nil || !g.ModelOn || g.Last == nil || len(g.Last.Made) != 2 || g.Last.Made[0].ID != ta.ID || g.MinPosts != 6 || g.MinWriters != 4 || g.NightMax != 2 {
		t.Fatalf("on the page: %+v", page.Grow)
	}
	var audits int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action = 'community.reco_grow' AND detail->'made' ? $1`, ca).Scan(&audits))
	if audits != 1 {
		t.Fatalf("%d records of the look", audits)
	}

	// ---- proposals the posts or the rules turn down ----
	answer = `{"tags":[` + strings.Join([]string{
		proposal(ca, "fun", "又一个", "Another", "its code is A's", wc),
		proposal(code(), "news", "政治讨论", "Talk", "of what no tag is about", wc),
		proposal(ct, "fun", "测试"+ct, "Test "+ct, "two people write it", wt),
	}, ",") + `]}`
	run, err = a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	if !run.Asked || len(run.Made) != 0 || len(run.Dropped) != 3 || run.Dropped[0].Why != "taken" || run.Dropped[1].Why != "sensitive" ||
		run.Dropped[2].Code != ct || run.Dropped[2].Why != "thin" || run.Dropped[2].Posts != 3 || run.Dropped[2].Writers != 2 {
		t.Fatalf("turned down: %+v", run)
	}
	if growTag(t, a, ct) != nil {
		t.Fatal("a tag two people write about was made")
	}
	recoOf(t, t1).is(t, "a post of the kind not made", "local", "rule", "normal", 40, map[string]float64{"eatout": 1})

	// ---- C at the next look; an answer that cannot be read makes nothing ----
	answer = `{"tags":[` + proposal(cc, "fun", nc, "Test "+cc, "C", wc) + `]}`
	run, err = a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	if len(run.Made) != 1 || run.Made[0].Code != cc || run.Made[0].Posts != 6 || run.Made[0].Writers != 4 {
		t.Fatalf("C at the next look: %+v", run)
	}
	recoOf(t, cs[0]).is(t, "C, a 新鲜事", "local", "rule", "fast", 40, map[string]float64{"local_news": 0.667, cc: 0.333})
	recoOf(t, cs[4]).is(t, "C, a 晒单", "local", "rule", "normal", 40, map[string]float64{"eatout": 0.667, cc: 0.333})
	answer = `not json`
	run, err = a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	if !run.Asked || run.Note != "unread" || len(run.Made) != 0 {
		t.Fatalf("an answer that cannot be read: %+v", run)
	}

	// ---- once a day: the worker's second look of the day does nothing ----
	tamper(t, `DELETE FROM reco_tag_grows WHERE day = current_date`)
	answer = `{"tags":[]}`
	was := relay.count()
	n, err := a.RunTagGrow(ctx)
	noErr(t, err)
	if n != 0 || relay.count() != was+1 {
		t.Fatalf("the day's look: %d made, %d calls", n, relay.count()-was)
	}
	n, err = a.RunTagGrow(ctx)
	noErr(t, err)
	if n != 0 || relay.count() != was+1 {
		t.Fatalf("a second look the same day: %d made, %d calls", n, relay.count()-was)
	}

	// ---- enough tags in use: none is asked for ----
	var live int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM reco_tags WHERE NOT off`).Scan(&live))
	back := app.SetRecoGrowLiveMax(live)
	run, err = a.RecoGrowNow(ctx, admin)
	back()
	noErr(t, err)
	if run.Asked || run.Note != "full" || relay.count() != was+1 {
		t.Fatalf("with enough tags in use: %+v", run)
	}
}

// A tag that grew and went cold is switched off by itself; one the platform
// saved is the platform's, and one not a month old is left alone.
func TestRecoTagsGrowCold(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	_, s, c1 := heatCity(t)
	cold, kept, young, busy, liked, mine := word("gc"), word("gk"), word("gy"), word("gb"), word("gl"), word("gm")
	growClean(t, cold, kept, young, busy, liked, mine)
	wbusy := word("growbusy")
	mk := func(code, by string, days int, words ...string) int {
		t.Helper()
		var id int
		noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO reco_tags (code, grp, life, sort, names, words, made_by, made_of, created_at)
			VALUES ($1, 'fun', 'normal', 9000, jsonb_build_object('zh', '测试' || $1), coalesce($2::text[], '{}'), $3, '{"posts": 6, "writers": 4}', now() - make_interval(days => $4))
			RETURNING id`, code, words, by, days).Scan(&id))
		return id
	}
	idCold := mk(cold, "auto", 31)
	idKept := mk(kept, "auto", 31)
	mk(young, "auto", 29)
	mk(busy, "auto", 31, wbusy)
	idLiked := mk(liked, "auto", 31)
	mk(mine, "platform", 31)
	// the platform saves one: it is the platform's from then on
	saved, err := a.SaveRecoTag(ctx, admin, idKept, app.RecoTagIn{Group: "fun", Life: "normal", Sort: 9000, Names: map[string]string{"zh": "测试" + kept}})
	noErr(t, err)
	if !saved.Kept || saved.MadeBy != "auto" {
		t.Fatalf("saved by the platform: %+v", saved)
	}
	// three posts of the month carry one
	for i := 0; i < 3; i++ {
		_, err := customerPost(t, c1, s, "还有人在发 "+wbusy+" "+wordOf("zq", 8))
		noErr(t, err)
	}
	tagNow(t)
	// three readers like one (a point each in the long ledger)
	for i := 0; i < 3; i++ {
		reader := eater(t, s)
		tamper(t, `INSERT INTO customer_interests (customer_id, kind, ref_id, w_long) VALUES ($1, 'tag', $2, 1)`, reader, idLiked)
	}

	run, err := a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	if len(run.Retired) != 1 || run.Retired[0].ID != idCold || run.Retired[0].Code != cold || run.Asked || run.Note != "no_model" {
		t.Fatalf("switched off: %+v", run)
	}
	for code, want := range map[string][2]bool{cold: {true, true}, kept: {false, false}, young: {false, false}, busy: {false, false}, liked: {false, false}, mine: {false, false}} {
		if tag := growTag(t, a, code); tag == nil || tag.Off != want[0] || tag.Retired != want[1] {
			t.Fatalf("%s: %+v", code, tag)
		}
	}
	// the page says what the last look switched off
	page, err := a.RecoTagsOf(ctx)
	noErr(t, err)
	if g := page.Grow; g.ModelOn || g.Last == nil || len(g.Last.Retired) != 1 || g.Last.Retired[0].Code != cold || g.KeepDays != 30 {
		t.Fatalf("on the page: %+v", page.Grow)
	}
	// switched on again by the platform, it stays
	back, err := a.SaveRecoTag(ctx, admin, idCold, app.RecoTagIn{Group: "fun", Life: "normal", Sort: 9000, Names: map[string]string{"zh": "测试" + cold}})
	noErr(t, err)
	if back.Off || back.Retired || !back.Kept {
		t.Fatalf("switched on again: %+v", back)
	}
	run, err = a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	if len(run.Retired) != 0 {
		t.Fatalf("switched off again: %+v", run.Retired)
	}
}

// Without a model the page lists the keywords busy among posts no tag fits;
// the model's stand-in makes a tag of one marked for it.
//
//	the keyword  6 posts by 4 writers (c1 twice, c2 twice, c3, c4), none with a tag's word
//	another      4 posts by 4 writers: too few to be busy
func TestRecoTagsGrowKeywords(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	quiet := func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 }
	communityRules(t, quiet)
	_, s, c1 := heatCity(t)
	c2, c3, c4 := eater(t, s), eater(t, s), eater(t, s)
	hot, few := word("stubtag"), word("stubtag")
	var hots, fews []int64
	for i, c := range []int64{c1, c2, c3, c4, c1, c2} {
		p, err := customerPost(t, c, s, "大家都在玩 "+hot+" "+wordOf("zq", 8))
		noErr(t, err)
		if hots = append(hots, p.ID); i < 4 {
			q, err := customerPost(t, c, s, "偶尔有人说 "+few+" "+wordOf("zq", 8))
			noErr(t, err)
			fews = append(fews, q.ID)
		}
	}
	// worked out by the rules (探店, for a 晒单), then given their keyword as
	// a model would have
	tagNow(t)
	var hotID int64
	for _, id := range hots {
		hotID = facets(t, id, map[string]float64{"eatout": 1}, hot)[0]
	}
	for _, id := range fews {
		facets(t, id, map[string]float64{"eatout": 1}, few)
	}
	kw := fmt.Sprintf("kw%d", hotID)
	growClean(t, kw)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM reco_keywords WHERE word = ANY($1)`, []string{hot, few})
	})

	hotOf := func(run *app.RecoGrowRun, word string) *app.RecoGrowHot {
		for i := range run.Hot {
			if run.Hot[i].Word == word {
				return &run.Hot[i]
			}
		}
		return nil
	}
	run, err := a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	if run.Asked || run.Note != "no_model" || len(run.Made) != 0 {
		t.Fatalf("with no model: %+v", run)
	}
	if k := hotOf(run, hot); k == nil || k.ID != hotID || k.Posts != 6 || k.Writers != 4 {
		t.Fatalf("the busy keyword: %+v of %+v", k, run.Hot)
	}
	if hotOf(run, few) != nil {
		t.Fatalf("a keyword of four posts is listed: %+v", run.Hot)
	}

	// the stand-in proposes it; six posts by four writers have the word
	communityRules(t, func(r *app.CommunityRules) { quiet(r); r.AIOn, r.AIModel = true, "stub" })
	run, err = a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	var made *app.RecoGrowMade
	for i := range run.Made {
		if run.Made[i].Code == kw {
			made = &run.Made[i]
		}
	}
	if !run.Asked || run.Model != "stub" || made == nil || made.Name != hot || made.Posts != 6 || made.Writers != 4 {
		t.Fatalf("made of the keyword: %+v", run)
	}
	tag := growTag(t, a, kw)
	if tag == nil || tag.MadeBy != "auto" || strings.Join(tag.Words, ",") != hot || tag.Posts != 6 {
		t.Fatalf("the tag: %+v", tag)
	}
	// a tag has the word now: it is no longer listed, on the page or at the next look
	page, err := a.RecoTagsOf(ctx)
	noErr(t, err)
	if page.Grow.Last == nil || hotOf(page.Grow.Last, hot) != nil {
		t.Fatalf("still listed on the page: %+v", page.Grow.Last)
	}
	run, err = a.RecoGrowNow(ctx, admin)
	noErr(t, err)
	if hotOf(run, hot) != nil || len(run.Made) != 0 {
		t.Fatalf("at the next look: %+v", run)
	}
}
