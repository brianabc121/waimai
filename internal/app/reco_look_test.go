package app_test

import (
	"context"
	"math"
	"slices"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's side of "推荐" against the database (docs/PLAZA_RECO_DESIGN.md
// §12.2, §12.3, §12.5, §25.8): the rules saved and what a saving changes at
// once, "推荐试算" (which keeps nothing), and "查一查" of a reader and of a
// post with the platform's hand on it. What may be saved and what a saving
// changed are worked out by hand in reco_rules_admin_internal_test.go.

// adminLogOf counts what the platform's log has of an action on one thing.
func adminLogOf(t *testing.T, action string, target int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM admin_audit_logs WHERE action=$1 AND target_id=$2`, action, target).Scan(&n))
	return n
}

// aloneIn takes what other tests left in a country out of the plaza: the
// tests share a database and a handful of made-up countries.
func aloneIn(t *testing.T, cc string) {
	t.Helper()
	tamper(t, `UPDATE posts SET plaza = 'out' WHERE plaza = 'in' AND plaza_id IN (SELECT id FROM plazas WHERE country_code = $1)`, cc)
}

func tryRow(page app.RecoTryPage, id int64) (app.RecoTryRow, int) {
	for i, r := range page.Rows {
		if r.ID == id {
			return r, i
		}
	}
	return app.RecoTryRow{}, -1
}

// The rules of "推荐" are saved from the platform's page and count at once
// (RC76: no switch): the next batch anyone is given is of the new size.
// Every saving is kept with who and what from what; one that cannot be is
// refused whole.
func TestRecoRulesSave(t *testing.T) {
	need(t)
	ctx := context.Background()
	recoRulesAs(t, `{}`)
	actor := adminActor(t)
	reachOn(t, nil)
	_, s, _ := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	for i := 0; i < 8; i++ {
		recoPost(t, eater(t, s), s, "本城的第 "+strconv.Itoa(i+1)+" 条", "")
	}
	first := func() *app.PlazaPage {
		t.Helper()
		page, err := testApp.PlazaFeed(ctx, app.PostViewer{Lang: "zh"}, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
		noErr(t, err)
		return page
	}
	if page := first(); len(page.Posts) != 8 || page.More {
		t.Fatalf("by the design's rules: %d posts at once, more %v; want all 8", len(page.Posts), page.More)
	}

	was, err := testApp.RecoRulesOf(ctx)
	noErr(t, err)
	if was.Rules.Batch != 10 || was.Defaults.Batch != 10 || was.Ranges["batch"] != [2]float64{1, 50} || was.Ranges["acts"] != [2]float64{-100, 100} || was.FollowMax <= 0 {
		t.Fatalf("the page: a batch of %d (the design's %d), it may be %v, a thing done %v, %d of the followed",
			was.Rules.Batch, was.Defaults.Batch, was.Ranges["batch"], was.Ranges["acts"], was.FollowMax)
	}
	in := app.RecoRulesIn{RecoRules: was.Rules}
	in.Batch = 6
	in.Acts["like"] = 4
	saved, err := testApp.SaveRecoRules(ctx, actor, in)
	noErr(t, err)
	if saved.Batch != 6 {
		t.Fatalf("saved: a batch of %d", saved.Batch)
	}
	now, err := testApp.RecoRulesOf(ctx)
	noErr(t, err)
	if now.Rules.Batch != 6 || now.Rules.Acts["like"] != 4 || now.Rules.Acts["open"] != 1 || now.Defaults.Batch != 10 || now.Defaults.Acts["like"] != 3 {
		t.Fatalf("read again: a batch of %d, a like %v, an opening %v; the design's %d, %v",
			now.Rules.Batch, now.Rules.Acts["like"], now.Rules.Acts["open"], now.Defaults.Batch, now.Defaults.Acts["like"])
	}
	want := []app.RecoDiff{{K: "acts.like", From: 3, To: 4, Was: true, Is: true}, {K: "batch", From: 10, To: 6, Was: true, Is: true}}
	if len(now.Log) == 0 || now.Log[0].By != "admin-apptest" || !slices.Equal(now.Log[0].Changes, want) {
		t.Fatalf("the log: %+v, want the last by admin-apptest with %+v", now.Log, want)
	}
	// at once: the same reader's next first page is of six, with more to come
	if page := first(); len(page.Posts) != 6 || !page.More {
		t.Fatalf("after the saving: %d posts at once, more %v; want 6 and more", len(page.Posts), page.More)
	}
	// saved again as it is: nothing changed, nothing new in the list
	lines := len(now.Log)
	_, err = testApp.SaveRecoRules(ctx, actor, app.RecoRulesIn{RecoRules: now.Rules})
	noErr(t, err)
	again, err := testApp.RecoRulesOf(ctx)
	noErr(t, err)
	if len(again.Log) != lines || !slices.Equal(again.Log[0].Changes, want) {
		t.Fatalf("saved with nothing changed: %d lines (%d), the last %+v", len(again.Log), lines, again.Log[0].Changes)
	}
	// nine of the city's own to take: refused, and the batch sent with it is not saved either
	bad := app.RecoRulesIn{RecoRules: again.Rules}
	bad.Batch = 9
	bad.Take = map[string]int{"city": 9, "good": 100, "hot": 60, "country": 100, "world": 100, "trial": 20}
	_, err = testApp.SaveRecoRules(ctx, actor, bad)
	wantCode(t, err, "VALIDATION")
	if after, err := testApp.RecoRulesOf(ctx); err != nil || after.Rules.Batch != 6 || after.Rules.Take["city"] != 200 {
		t.Fatalf("after a saving refused: %v, a batch of %d, %d of the city's own", err, after.Rules.Batch, after.Rules.Take["city"])
	}
}

// "推荐试算" (§12.3): the first page of a city by the rules as saved beside
// the same by the numbers on the page, for a reader nothing is known of,
// for one who picked some interests, and for a real account. A reader who
// picked 火锅烧烤 and nothing else has it at a strength of 0.8 (10 points in
// both ledgers, the strongest tag counted as 0.4 of all: (0.4 + 0.4) ÷ 1),
// so a post that is all 火锅烧烤 fits 0.8 and its liking is 0.6 + 1.6 × 0.8 =
// 1.88; one that is all 家常做法 fits 0 and is liked 0.6; to a newcomer every
// post is liked 1. Nothing is kept of any of it.
func TestRecoTry(t *testing.T) {
	need(t)
	ctx := context.Background()
	recoRulesAs(t, `{}`)
	actor := adminActor(t)
	p, s, _ := heatCity(t)
	home := plazaOf(t, s)
	_, fs := reachCity(t, p, p.cc, 9.5)
	// the country is this test's alone: what others left in it is taken
	// out, and nothing comes in from abroad (RC15)
	aloneIn(t, p.cc)
	reachOn(t, func(r *app.HeatRules) { r.Countries = map[string]app.HeatCountry{p.cc: {InOff: true}} })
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
	// from 1058 km away, of use in the whole country, tried and good (RC8)
	far := recoPost(t, eater(t, fs), fs, "全国都用得上的报税日历", `travel='country', heat_views=30, heat_q=100`)
	facets(t, far, map[string]float64{"cooking": 1})
	mine := slices.Concat(hotpots, cookings, []int64{far})
	kept := func() (n int) {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM post_seen WHERE post_id = ANY($1)) + (SELECT count(*) FROM reco_pools WHERE plaza_id = $2)`,
			mine, home).Scan(&n))
		return n
	}
	before := kept()
	rules, err := testApp.RecoRulesOf(ctx)
	noErr(t, err)
	try := func(in app.RecoTryIn) *app.RecoTry {
		t.Helper()
		in.PlazaID = home
		out, err := testApp.TryRecoRules(ctx, actor, in, "zh")
		noErr(t, err)
		return out
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.002 }

	// a newcomer, the numbers on the page as saved: both sides the same
	out := try(app.RecoTryIn{Rules: app.RecoRulesIn{RecoRules: rules.Rules}, Reader: "new"})
	if !out.Same || out.Moved != 0 || out.City != cityName(t, home) || len(out.Now.Rows) != 7 || len(out.Then.Rows) != 7 {
		t.Fatalf("nothing changed: same %v, %d moved, %q, %d and %d posts", out.Same, out.Moved, out.City, len(out.Now.Rows), len(out.Then.Rows))
	}
	if out.Now.Found != 7 || out.Now.Sources["city"] != 6 || out.Now.Sources["country"] != 1 {
		t.Fatalf("found: %d, %v; want 7: 6 of the city, 1 of the country", out.Now.Found, out.Now.Sources)
	}
	for _, id := range mine {
		r, at := tryRow(out.Now, id)
		if at < 0 {
			t.Fatalf("post %d is not on the newcomer's page", id)
		}
		ring, dist, tag := "city", 1.5, "火锅烧烤"
		if id == far {
			ring, dist = "country", 1.0
		}
		if !slices.Contains(hotpots, id) {
			tag = "家常做法"
		}
		if r.Ring != ring || r.Dist != dist || r.Like != 1 || r.Fit != 0 || r.Soon != 1 || !slices.Equal(r.Tags, []string{tag}) || r.Body == "" || r.Author == "" {
			t.Fatalf("post %d for a newcomer: %+v; want ring %s, distance %v, liking 1, tag %s", id, r, ring, dist, tag)
		}
		if want := r.Q * r.Like * r.Fresh * r.Dist; !near(r.Score, want) || r.Fresh <= 0.99 || r.Fresh > 1 {
			t.Fatalf("post %d: score %v, want %v × %v × %v × %v = %v", id, r.Score, r.Q, r.Like, r.Fresh, r.Dist, want)
		}
	}
	if r, _ := tryRow(out.Now, far); r.Src != "country" || r.Views != 30 || r.New {
		t.Fatalf("the post from afar: %+v", r)
	}

	// one who picked 火锅烧烤: the hot pots lead, liked 1.88; the cooking 0.6
	hp := tagID(t, "hotpot")
	out = try(app.RecoTryIn{Rules: app.RecoRulesIn{RecoRules: rules.Rules}, Reader: "tags", Tags: []int64{hp}})
	for i, r := range out.Now.Rows[:2] {
		if !slices.Contains(hotpots, r.ID) {
			t.Fatalf("picked 火锅烧烤: place %d is post %d, not a hot pot", i, r.ID)
		}
	}
	for _, id := range mine {
		r, _ := tryRow(out.Now, id)
		fit, like := 0.0, 0.6
		if slices.Contains(hotpots, id) {
			fit, like = 0.8, 1.88
		}
		if !near(r.Fit, fit) || !near(r.Like, like) || !near(r.Score, r.Q*r.Like*r.Fresh*r.Dist) {
			t.Fatalf("post %d for one who picked 火锅烧烤: fit %v, liking %v, score %v; want %v, %v", id, r.Fit, r.Like, r.Score, fit, like)
		}
	}

	// the numbers on the page changed, not saved: nothing taken from the
	// rest of the country. The left side is as before, the right has lost it
	off := app.RecoRulesIn{RecoRules: rules.Rules}
	off.Take = map[string]int{"city": 200, "good": 100, "hot": 60, "country": 0, "world": 100, "trial": 20}
	out = try(app.RecoTryIn{Rules: off, Reader: "new"})
	if _, at := tryRow(out.Then, far); out.Same || at >= 0 || len(out.Then.Rows) != 6 || out.Then.Sources["country"] != 0 {
		t.Fatalf("nothing from the country: same %v, the post from afar at %d of %d, sources %v", out.Same, at, len(out.Then.Rows), out.Then.Sources)
	}
	if _, at := tryRow(out.Now, far); at < 0 || len(out.Now.Rows) != 7 {
		t.Fatalf("the left side, by the rules as saved: the post from afar at %d of %d", at, len(out.Now.Rows))
	}
	// the rest of the country counted ten times: it leads, and places moved
	up := app.RecoRulesIn{RecoRules: rules.Rules}
	up.Dist = map[string]float64{"city": 1.5, "near": 1.2, "country": 10, "world": 0.8}
	out = try(app.RecoTryIn{Rules: up, Reader: "new"})
	if r := out.Then.Rows[0]; out.Same || r.ID != far || r.Dist != 10 || out.Moved == 0 || out.Now.Rows[0].ID == far {
		t.Fatalf("the country ten times: same %v, first on the right %+v, %d moved, first on the left %d", out.Same, r, out.Moved, out.Now.Rows[0].ID)
	}
	// and nothing of it is saved, nor kept
	if after, err := testApp.RecoRulesOf(ctx); err != nil || after.Rules.Dist["country"] != 1 || after.Rules.Take["country"] != 100 {
		t.Fatalf("tried, not saved: %v, %+v", err, after.Rules)
	}
	if n := kept(); n != before {
		t.Fatalf("a trial keeps nothing: %d marks and pools, %d before", n, before)
	}

	// a real account: read as "推荐" will read them, and written to the log
	jie := eater(t, s)
	_, err = testApp.RecoPick(ctx, jie, []int{int(hp)}, "zh")
	noErr(t, err)
	looks := adminLogOf(t, "community.reco_reader", jie)
	out = try(app.RecoTryIn{Rules: app.RecoRulesIn{RecoRules: rules.Rules}, Reader: "customer", CustomerID: jie})
	if got := adminLogOf(t, "community.reco_reader", jie); got != looks+1 {
		t.Fatalf("tried as a real account: %d lines in the log, want %d", got, looks+1)
	}
	if r, _ := tryRow(out.Now, hotpots[0]); !near(r.Fit, 0.8) || !near(r.Like, 1.88) {
		t.Fatalf("阿杰, who picked 火锅烧烤: the hot pot fits %v, liked %v", r.Fit, r.Like)
	}
	page, err := testApp.PlazaFeed(ctx, app.PostViewer{CustomerID: jie, Lang: "zh"}, home, app.PlazaQuery{Tab: "rec", Lang: "zh"})
	noErr(t, err)
	var tried, given []int64
	for _, r := range out.Now.Rows {
		tried = append(tried, r.ID)
	}
	for _, f := range page.Posts {
		given = append(given, f.ID)
	}
	if !slices.Equal(tried, given) {
		t.Fatalf("what was tried for 阿杰 %v is not what he is given %v", tried, given)
	}

	// what cannot be tried
	for name, in := range map[string]app.RecoTryIn{
		"no tag picked":    {Rules: app.RecoRulesIn{RecoRules: rules.Rules}, PlazaID: home, Reader: "tags"},
		"a tag nobody has": {Rules: app.RecoRulesIn{RecoRules: rules.Rules}, PlazaID: home, Reader: "tags", Tags: []int64{-5}},
		"a kind of reader": {Rules: app.RecoRulesIn{RecoRules: rules.Rules}, PlazaID: home, Reader: "robot"},
		"a batch of none":  {Rules: func() app.RecoRulesIn { r := app.RecoRulesIn{RecoRules: rules.Rules}; r.Batch = 0; return r }(), PlazaID: home, Reader: "new"},
	} {
		if _, err := testApp.TryRecoRules(ctx, actor, in, "zh"); err == nil {
			t.Fatalf("%s: tried", name)
		} else {
			wantCode(t, err, "VALIDATION")
		}
	}
	_, err = testApp.TryRecoRules(ctx, actor, app.RecoTryIn{Rules: app.RecoRulesIn{RecoRules: rules.Rules}, PlazaID: home, Reader: "customer", CustomerID: -1}, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = testApp.TryRecoRules(ctx, actor, app.RecoTryIn{Rules: app.RecoRulesIn{RecoRules: rules.Rules}, PlazaID: -1, Reader: "new"}, "zh")
	wantCode(t, err, "PLAZA_NOT_FOUND")
}

// "查一查" of a reader (§12.5), by hand. 安 picks 火锅烧烤 (10 points in both
// ledgers) and likes a post that is all 家常做法 (3 points, and 1 in "now"):
//
//	the strongest tag counts as 0.4 of all at most: 0.4 × (10 + 3) = 5.2
//	火锅烧烤   10 ÷ 5.2 → 1 in both ledgers        0.4 + 0.4         = 0.8
//	家常做法    3 ÷ 5.2 = 0.577 in both, 1 now      0.231 + 0.231 + 0.2 = 0.662
//
// She follows the writer of the hot pot (6 closer) and liked the cook's
// post (3 closer); asks to see less of 奶茶咖啡甜品 and no more of one writer.
// Every look is written to the platform's log.
func TestRecoReaderLook(t *testing.T) {
	need(t)
	ctx := context.Background()
	recoRulesAs(t, `{}`)
	actor := adminActor(t)
	reachOn(t, nil)
	_, s, _ := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	w1, w2, w3, w4 := eater(t, s), eater(t, s), eater(t, s), eater(t, s)
	hot := recoPost(t, w1, s, "Poblacion 新开的重庆火锅", "")
	facets(t, hot, map[string]float64{"hotpot": 1})
	cook := recoPost(t, w2, s, "红烧肉不放一滴水的做法", "")
	kws := facets(t, cook, map[string]float64{"cooking": 1}, word("hongshao"))
	tea := recoPost(t, w3, s, "新开的奶茶店排队两小时", "")
	facets(t, tea, map[string]float64{"drinks": 1})
	loud := recoPost(t, w4, s, "又是我，今天第五条", "")
	facets(t, loud, map[string]float64{"snacks": 1})
	ann, phone := customer(t)
	hp, ck, dr := tagID(t, "hotpot"), tagID(t, "cooking"), tagID(t, "drinks")
	looks := adminLogOf(t, "community.reco_reader", ann)
	look := func(city int64) *app.RecoReader {
		t.Helper()
		got, err := testApp.RecoReaderOf(ctx, actor, ann, city, "zh")
		noErr(t, err)
		looks++
		if n := adminLogOf(t, "community.reco_reader", ann); n != looks {
			t.Fatalf("a look at a reader: %d lines in the log, want %d", n, looks)
		}
		return got
	}
	// found by her number, by her id; nothing asked finds nobody
	for _, q := range []string{phone, "#" + strconv.FormatInt(ann, 10), strconv.FormatInt(ann, 10)} {
		hits, err := testApp.RecoReaders(ctx, q)
		noErr(t, err)
		if !slices.ContainsFunc(hits, func(h app.RecoReaderHit) bool { return h.ID == ann && h.Phone == phone }) {
			t.Fatalf("looked for %q: %+v", q, hits)
		}
	}
	if hits, err := testApp.RecoReaders(ctx, "  "); err != nil || len(hits) != 0 {
		t.Fatalf("looked for nothing: %v %+v", err, hits)
	}

	// nothing is known of her yet; she read no city, so there is no page to show
	got := look(0)
	if got.ID != ann || !got.On || !got.Orders || got.Mix != "even" || got.AskedAt != nil || got.Form != "" ||
		len(got.Tags)+len(got.Words)+len(got.Close)+len(got.Quiet)+len(got.No) != 0 || got.PlazaID != 0 || got.Page != nil {
		t.Fatalf("a reader nothing is known of: %+v", got)
	}
	// in a city asked for: the page a newcomer is given
	got = look(home)
	if got.PlazaID != home || got.City != cityName(t, home) || got.Page == nil || len(got.Page.Rows) != 4 {
		t.Fatalf("her page in the city: %d %q %+v", got.PlazaID, got.City, got.Page)
	}
	for _, r := range got.Page.Rows {
		if r.Like != 1 || r.Fit != 0 {
			t.Fatalf("a newcomer's page: post %d liked %v, fits %v", r.ID, r.Like, r.Fit)
		}
	}

	_, err := testApp.RecoPick(ctx, ann, []int{int(hp)}, "zh")
	noErr(t, err)
	got = look(home)
	if len(got.Tags) != 1 || got.AskedAt == nil {
		t.Fatalf("picked one: %+v, asked %v", got.Tags, got.AskedAt)
	}
	if l := got.Tags[0]; l.ID != hp || l.Name != "火锅烧烤" || !l.Picked || !about(l.Long, 10) || !about(l.Recent, 10) || l.Now != 0 || !about(l.Strength, 0.8) {
		t.Fatalf("火锅烧烤 picked: %+v; want 10, 10, 0 and a strength of 0.8", l)
	}
	if r, at := tryRow(*got.Page, hot); at != 0 || !about(r.Fit, 0.8) || !about(r.Like, 1.88) {
		t.Fatalf("her page: the hot pot at %d, fits %v, liked %v; want first, 0.8, 1.88", at, r.Fit, r.Like)
	}

	_, err = testApp.LikePost(ctx, ann, cook, true)
	noErr(t, err)
	_, err = testApp.FollowPerson(ctx, ann, handleOf(t, w1), "page", true)
	noErr(t, err)
	noErr(t, testApp.PostFeedback(ctx, ann, tea, "tag", 0, true))
	noErr(t, testApp.PostFeedback(ctx, ann, loud, "author", 0, true))
	got = look(home)
	if len(got.Tags) != 3 {
		t.Fatalf("three kinds are kept of her: %+v", got.Tags)
	}
	for i, want := range []app.RecoLookLine{
		{Kind: "tag", ID: hp, Name: "火锅烧烤", Long: 10, Recent: 10, Strength: 0.8, Picked: true},
		{Kind: "tag", ID: ck, Name: "家常做法", Long: 3, Recent: 3, Now: 1, Strength: 0.662},
		{Kind: "tag", ID: dr, Name: "奶茶咖啡甜品", Muted: true},
	} {
		l := got.Tags[i]
		if l.Kind != want.Kind || l.ID != want.ID || l.Name != want.Name || l.Picked != want.Picked || l.Muted != want.Muted || l.Rest ||
			!about(l.Long, want.Long) || !about(l.Recent, want.Recent) || !about(l.Now, want.Now) || !about(l.Strength, want.Strength) {
			t.Fatalf("her tag %d: %+v, want %+v", i, l, want)
		}
	}
	// the word of the post she liked: alone among her words, so at its full
	// strength in both ledgers and in "now": 0.4 + 0.4 + 0.2
	if len(got.Words) != 1 || got.Words[0].ID != kws[0] || got.Words[0].Name == "" || !about(got.Words[0].Long, 3) || !about(got.Words[0].Strength, 1) {
		t.Fatalf("her words: %+v", got.Words)
	}
	if len(got.Close) != 2 || got.Close[0].Kind != "c" || got.Close[0].ID != w1 || !about(got.Close[0].W, 6) || got.Close[1].ID != w2 || !about(got.Close[1].W, 3) ||
		got.Close[0].Name == "" {
		t.Fatalf("whom she is close to: %+v; want the writer she follows (6), then the one she liked (3)", got.Close)
	}
	if len(got.Quiet) != 1 || got.Quiet[0].ID != w4 || got.Quiet[0].Kind != "c" {
		t.Fatalf("whom she does not want: %+v", got.Quiet)
	}
	if len(got.No) != 2 {
		t.Fatalf("her 不感兴趣: %+v", got.No)
	}
	nos := map[int64]app.RecoLookNo{got.No[0].PostID: got.No[0], got.No[1].PostID: got.No[1]}
	if n := nos[tea]; n.Kind != "tag" || n.Tag != "奶茶咖啡甜品" || n.Body == "" {
		t.Fatalf("less of the kind: %+v", n)
	}
	if n := nos[loud]; n.Kind != "author" || n.Tag != "" {
		t.Fatalf("no more of the writer: %+v", n)
	}
	// her page now: neither the post she turned down nor the writer she
	// does not want; the hot pot of the writer she follows first (liked
	// 0.6 + 1.6 × 0.8 + 0.5 for the follow = 2.38)
	if _, at := tryRow(*got.Page, tea); at >= 0 {
		t.Fatalf("the post she asked to see less of is on her page at %d", at)
	}
	if _, at := tryRow(*got.Page, loud); at >= 0 {
		t.Fatalf("the writer she does not want is on her page at %d", at)
	}
	if r, at := tryRow(*got.Page, hot); at != 0 || !about(r.Like, 2.38) {
		t.Fatalf("the hot pot of the writer she follows: at %d, liked %v (2.38)", at, r.Like)
	}

	// "按我的兴趣推荐" switched off: what is kept is listed, at no strength,
	// and her page is a newcomer's again
	no := false
	_, err = testApp.SaveRecoMine(ctx, ann, app.RecoMineIn{On: &no}, "zh")
	noErr(t, err)
	got = look(home)
	if got.On {
		t.Fatal("switched off, read as on")
	}
	if r, _ := tryRow(*got.Page, hot); r.Fit != 0 {
		t.Fatalf("switched off: the hot pot fits %v", r.Fit)
	}
	for _, l := range got.Tags {
		if l.Strength != 0 {
			t.Fatalf("switched off: %s at a strength of %v", l.Name, l.Strength)
		}
	}
	// nobody of that number
	_, err = testApp.RecoReaderOf(ctx, actor, -1, 0, "zh")
	wantCode(t, err, "NOT_FOUND")
}

// An account of the platform found in "查一查" says it is one, in the list
// and on what is shown of it (docs/OPS_API_DESIGN.md YY12a: the back office
// always says so); a customer's does not.
func TestRecoReaderOps(t *testing.T) {
	need(t)
	ctx := context.Background()
	actor := adminActor(t)
	opsRules(t, nil)
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	ann, _ := customer(t)
	for id, want := range map[int64]bool{o.ID: true, ann: false} {
		hits, err := testApp.RecoReaders(ctx, "#"+strconv.FormatInt(id, 10))
		noErr(t, err)
		if len(hits) == 0 || hits[0].ID != id || hits[0].Ops != want {
			t.Fatalf("looked for #%d: %+v, want ops %v", id, hits, want)
		}
		got, err := testApp.RecoReaderOf(ctx, actor, id, 0, "zh")
		noErr(t, err)
		if got.ID != id || got.Ops != want {
			t.Fatalf("reader #%d: %+v, want ops %v", id, got.RecoReaderHit, want)
		}
	}
}

// "查一查" of a post and the platform's hand on it (§12.5): its tags, how
// far it may travel and how long it stays useful are set by hand and stay
// so when the post is worked out again; given back, the rules say again. A
// post kept out of "推荐" is in nobody's "推荐" nor "更多推荐"; "附近" has it
// as before. Whom "推荐" showed it to: three signed-in readers, one of them
// into 火锅烧烤, and how each came by it.
func TestRecoPostLook(t *testing.T) {
	need(t)
	ctx := context.Background()
	recoRulesAs(t, `{}`)
	actor := adminActor(t)
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	home := plazaOf(t, s)
	ownOnly(t, home)
	aloneIn(t, p.cc)
	post := recoPost(t, writer, s, "周末约了朋友去吃火锅", "")
	sib := recoPost(t, eater(t, s), s, "另一家火锅也不错", "")
	// the rules read its words within the minute (RunPostTags): now
	tagNow(t)
	facets(t, sib, map[string]float64{"hotpot": 1})
	hp, ck, dr := tagID(t, "hotpot"), tagID(t, "cooking"), tagID(t, "drinks")
	look := func() *app.RecoPost {
		t.Helper()
		got, err := testApp.RecoPostOf(ctx, post, "zh")
		noErr(t, err)
		return got
	}
	changes := adminLogOf(t, "community.reco_post", post)
	set := func(in app.RecoPostIn) *app.RecoPost {
		t.Helper()
		got, err := testApp.SaveRecoPost(ctx, actor, post, in, "zh")
		noErr(t, err)
		changes++
		if n := adminLogOf(t, "community.reco_post", post); n != changes {
			t.Fatalf("a change by hand: %d lines in the log, want %d", n, changes)
		}
		return got
	}
	again := func() *app.RecoPost {
		t.Helper()
		tamper(t, `UPDATE posts SET tagged_at = NULL WHERE id=$1`, post)
		tagNow(t)
		return look()
	}
	tagsOf := func(g *app.RecoPost) (ids []int64) {
		for _, x := range g.Tags {
			ids = append(ids, x.ID)
		}
		return ids
	}

	// as it went out: tagged by the rules from its words, of its city, new
	was := look()
	if was.ID != post || !was.In || was.Status != "published" || was.Off || was.TagsBy != "rule" || was.TravelBy != "rule" || was.LifeBy != "rule" ||
		was.Travel != "local" || !slices.Contains(tagsOf(was), hp) || slices.Contains(tagsOf(was), ck) || was.Body == "" || was.Author == "" || was.City != cityName(t, home) {
		t.Fatalf("as it went out: %+v", was)
	}
	if !was.Trial || was.TrialUntil == nil || was.TrialViews != 50 || was.TrialSeen != nil || was.Readers != 0 || len(was.Fans) != 0 || len(was.Rings) != 4 {
		t.Fatalf("a new post: trial %v until %v for %d, %d readers, rings %+v", was.Trial, was.TrialUntil, was.TrialViews, was.Readers, was.Rings)
	}

	// its tags by hand: the first counts most, 3 : 2 of 5
	got := set(app.RecoPostIn{Tags: &[]int64{ck, hp}})
	want := []app.RecoLookTag{{ID: ck, Name: "家常做法", W: 0.6}, {ID: hp, Name: "火锅烧烤", W: 0.4}}
	if got.TagsBy != "admin" || !slices.Equal(got.Tags, want) {
		t.Fatalf("tags by hand: %s %+v, want %+v", got.TagsBy, got.Tags, want)
	}
	// worked out again: they stay
	if got = again(); got.TagsBy != "admin" || !slices.Equal(got.Tags, want) {
		t.Fatalf("worked out again: %s %+v", got.TagsBy, got.Tags)
	}
	// three: 3 : 2 : 1 of 6
	got = set(app.RecoPostIn{Tags: &[]int64{dr, ck, hp}})
	if w := got.Tags; len(w) != 3 || w[0].ID != dr || w[0].W != 0.5 || w[1].ID != ck || w[1].W != 0.333 || w[2].ID != hp || w[2].W != 0.167 {
		t.Fatalf("three tags by hand: %+v", w)
	}
	// given back: the rules say again, as they did
	set(app.RecoPostIn{TagsAuto: true})
	tagNow(t)
	if got = look(); got.TagsBy != "rule" || !slices.Equal(tagsOf(got), tagsOf(was)) {
		t.Fatalf("given back: %s %v, want the rules' %v", got.TagsBy, tagsOf(got), tagsOf(was))
	}
	// none, four, one twice, one nobody has
	for name, ids := range map[string][]int64{"none": {}, "four": {hp, ck, dr, tagID(t, "snacks")}, "twice": {hp, hp}, "unknown": {-3}} {
		_, err := testApp.SaveRecoPost(ctx, actor, post, app.RecoPostIn{Tags: &ids}, "zh")
		if err == nil {
			t.Fatalf("tags %s: saved", name)
		}
		wantCode(t, err, "VALIDATION")
	}

	// how long it stays useful, and how far it travels
	if got = set(app.RecoPostIn{Life: "ever"}); got.Life != "ever" || got.LifeBy != "admin" {
		t.Fatalf("life by hand: %s %s", got.Life, got.LifeBy)
	}
	if got = set(app.RecoPostIn{Travel: "country"}); got.Travel != "country" || got.TravelBy != "admin" {
		t.Fatalf("travel by hand: %s %s", got.Travel, got.TravelBy)
	}
	staysHome(t, []int64{post})
	if got = again(); got.Life != "ever" || got.LifeBy != "admin" || got.Travel != "country" || got.TravelBy != "admin" {
		t.Fatalf("worked out again: life %s by %s, travel %s by %s", got.Life, got.LifeBy, got.Travel, got.TravelBy)
	}
	set(app.RecoPostIn{LifeAuto: true, TravelAuto: true})
	tagNow(t)
	if got = look(); got.Life != was.Life || got.LifeBy != "rule" || got.Travel != "local" || got.TravelBy != "rule" {
		t.Fatalf("given back: life %s by %s (%s), travel %s by %s", got.Life, got.LifeBy, was.Life, got.Travel, got.TravelBy)
	}
	_, err := testApp.SaveRecoPost(ctx, actor, post, app.RecoPostIn{Travel: "moon"}, "zh")
	wantCode(t, err, "VALIDATION")
	_, err = testApp.SaveRecoPost(ctx, actor, post, app.RecoPostIn{Life: "always"}, "zh")
	wantCode(t, err, "VALIDATION")
	// one its writer keeps near is not the platform's to send anywhere
	tamper(t, `UPDATE posts SET travel='local_only', travel_by='author' WHERE id=$1`, post)
	for _, to := range []string{"any", "country", "local"} {
		_, err = testApp.SaveRecoPost(ctx, actor, post, app.RecoPostIn{Travel: to}, "zh")
		wantCode(t, err, "AUTHOR_KEEPS_NEAR")
	}
	if got = look(); got.Travel != "local_only" || got.TravelBy != "author" {
		t.Fatalf("kept near by its writer: %s by %s", got.Travel, got.TravelBy)
	}
	tamper(t, `UPDATE posts SET travel='local', travel_by='rule' WHERE id=$1`, post)
	// nothing asked changes nothing and writes nothing
	if _, err = testApp.SaveRecoPost(ctx, actor, post, app.RecoPostIn{}, "zh"); err != nil || adminLogOf(t, "community.reco_post", post) != changes {
		t.Fatalf("nothing asked: %v, %d lines (%d)", err, adminLogOf(t, "community.reco_post", post), changes)
	}

	// whom "推荐" showed it to
	r := crowd(t, 4, false)
	_, err = testApp.RecoPick(ctx, r[0], []int{int(hp)}, "zh")
	noErr(t, err)
	dev := "dev" + word("d")
	metVia(t, r[0], "", home, "view", "plaza", "rec:city", post)
	metVia(t, r[1], "", home, "view", "plaza", "rec:city", post)
	metVia(t, r[2], "", home, "view", "plaza", "rec:trial", post)
	metVia(t, r[3], "", home, "view", "plaza", "near", post)
	metVia(t, 0, dev, home, "view", "plaza", "rec:city", post)
	did(t, "like", post, r[:2])
	noErr(t, testApp.PostFeedback(ctx, r[1], post, "post", 0, true))
	got = look()
	if got.Readers != 3 || got.NoTaste != 2 || !slices.Equal(got.Fans, []app.RecoLookFan{{Tag: "火锅烧烤", People: 1}}) {
		t.Fatalf("whom it was shown to: %d readers, %d nothing is known of, %+v", got.Readers, got.NoTaste, got.Fans)
	}
	if len(got.Via) != 2 || got.Via["city"] != 3 || got.Via["trial"] != 1 {
		t.Fatalf("how it came to them: %v; want 3 from the city (a browser among them), 1 in a new post's place", got.Via)
	}
	if got.NoCount != 1 {
		t.Fatalf("不感兴趣: %d", got.NoCount)
	}
	// by how far they were: the four signed in met it in its city, two of
	// them liked it; nobody further away
	if c := got.Rings[0]; c.Scope != "city" || c.Views != 4 || c.Q <= 0 {
		t.Fatalf("its city: %+v", c)
	}
	for _, c := range got.Rings[1:] {
		if c.Views != 0 || c.Q != -1 {
			t.Fatalf("further away: %+v", c)
		}
	}

	// kept out of "推荐"
	reader := app.PostViewer{CustomerID: r[3], Lang: "zh"}
	in := func(tab string) bool {
		t.Helper()
		_, by := plazaPostsAs(t, app.PostViewer{Lang: "zh"}, home, app.PlazaQuery{Tab: tab, Lang: "zh"})
		return by[post].ID != 0
	}
	more := func() bool {
		t.Helper()
		page, err := testApp.PostMore(ctx, reader, sib, 0, home, nil)
		noErr(t, err)
		return slices.ContainsFunc(page.Posts, func(f app.FeedPost) bool { return f.ID == post })
	}
	if !in("rec") || !in("new") || !more() {
		t.Fatalf("before: in 推荐 %v, in 附近 %v, in 更多推荐 %v", in("rec"), in("new"), more())
	}
	yes, no := true, false
	if got = set(app.RecoPostIn{Off: &yes}); !got.Off || got.Trial {
		t.Fatalf("kept out: off %v, still waiting for its first readers %v", got.Off, got.Trial)
	}
	if in("rec") || !in("new") || more() {
		t.Fatalf("kept out: in 推荐 %v, in 附近 %v, in 更多推荐 %v", in("rec"), in("new"), more())
	}
	// said again: nothing changes, nothing written
	if _, err = testApp.SaveRecoPost(ctx, actor, post, app.RecoPostIn{Off: &yes}, "zh"); err != nil || adminLogOf(t, "community.reco_post", post) != changes {
		t.Fatalf("kept out twice: %v, %d lines (%d)", err, adminLogOf(t, "community.reco_post", post), changes)
	}
	if got = set(app.RecoPostIn{Off: &no}); got.Off || !in("rec") || !more() {
		t.Fatalf("let in again: off %v, in 推荐 %v, in 更多推荐 %v", got.Off, in("rec"), more())
	}
	// no such post
	_, err = testApp.RecoPostOf(ctx, -1, "zh")
	wantCode(t, err, "NOT_FOUND")
	_, err = testApp.SaveRecoPost(ctx, actor, -1, app.RecoPostIn{Off: &yes}, "zh")
	wantCode(t, err, "NOT_FOUND")
}

// "多少人感兴趣" of a tag and of a keyword (§12.6): the readers whose long
// ledger still has half a point of it, and who did not ask to see less of
// it. By hand, of a post that is all 夜宵小吃 with one word:
//
//	安   opened it       1 point                          counts
//	博   liked it        3 points                         counts
//	陈   liked it 80 days ago: 3 × 0.5^(80 ÷ 30) = 0.47   does not
//
// then 博 asks to see less of the kind: the tag has 安 alone, the word both.
func TestRecoFans(t *testing.T) {
	need(t)
	ctx := context.Background()
	recoRulesAs(t, `{}`)
	reachOn(t, nil)
	_, s, writer := heatCity(t)
	home := plazaOf(t, s)
	post := recoPost(t, writer, s, "半夜的炸鸡摊", "")
	w := word("zhaji")
	kws := facets(t, post, map[string]float64{"snacks": 1}, w)
	fans := func() (tag, kw int) {
		t.Helper()
		page, err := testApp.RecoTagsOf(ctx)
		noErr(t, err)
		for _, x := range page.Tags {
			if x.Code == "snacks" {
				tag = x.Fans
			}
		}
		list, err := testApp.RecoKeywords(ctx, w, "", 1)
		noErr(t, err)
		if len(list.Items) != 1 || int64(list.Items[0].ID) != kws[0] {
			t.Fatalf("the word %s: %+v", w, list.Items)
		}
		return tag, list.Items[0].Fans
	}
	t0, k0 := fans()
	if k0 != 0 {
		t.Fatalf("a new word has %d readers", k0)
	}
	ann, bo, chen := eater(t, s), eater(t, s), eater(t, s)
	noErr(t, testApp.RecordPostEvents(ctx, ann, app.PostEventsIn{City: home, Events: []app.PostEvent{{ID: post, K: "open", Src: "plaza"}}}))
	for _, who := range []int64{bo, chen} {
		_, err := testApp.LikePost(ctx, who, post, true)
		noErr(t, err)
	}
	tamper(t, `UPDATE customer_interests SET updated_at = now() - interval '80 days' WHERE customer_id=$1`, chen)
	if t1, k1 := fans(); t1-t0 != 2 || k1 != 2 {
		t.Fatalf("安 and 博: the tag has %d more readers, the word %d; want 2, 2", t1-t0, k1)
	}
	noErr(t, testApp.PostFeedback(ctx, bo, post, "tag", 0, true))
	if t2, k2 := fans(); t2-t0 != 1 || k2 != 2 {
		t.Fatalf("博 asked to see less of the kind: the tag has %d more readers, the word %d; want 1, 2", t2-t0, k2)
	}
}
