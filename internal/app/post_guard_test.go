package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The third part of the heat (docs/PLAZA_HEAT_DESIGN.md §6.5, §9.4, §10; the
// borders as docs/PLAZA_RECO_DESIGN.md RC15, RC16 have them now): posts that
// look made up wait for the platform, a country has its own table of tiers,
// a post read everywhere crosses borders for those who read its language
// unless a country stays out, and a city can take none from afar.

// suspects lists "可疑" and says whether the post is there.
func suspects(t *testing.T, postID int64) (*app.HeatPostList, *app.HeatPostRow) {
	t.Helper()
	list, err := testApp.HeatPosts(context.Background(), app.HeatPostQuery{State: "suspect", Page: app.Page{PageSize: 200}})
	noErr(t, err)
	for i := range list.Posts {
		if list.Posts[i].ID == postID {
			return list, &list.Posts[i]
		}
	}
	return list, nil
}

// flagNote is what the record says the post was found doubtful by.
func flagNote(t *testing.T, postID int64) string {
	t.Helper()
	d, err := testApp.HeatPostOf(context.Background(), postID)
	noErr(t, err)
	for _, l := range d.Log {
		if l.What == "flag" {
			return l.Note
		}
	}
	return ""
}

// A post many people like or comment within an hour, most of whom never
// ordered, waits for the platform; so does one whose writer liked the posts
// of those behind it back, and one whose words ask for likes. Let through,
// it goes by its heat and is not asked about again.
func TestReachGuards(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	p, s, writer := heatCity(t)
	reachCity(t, p, p.cc, 1.35)

	// ---- many within the hour, most of whom never ordered ----
	reachOn(t, func(r *app.HeatRules) { r.SurgePeople, r.SurgeCold = 10, 70 })
	cold := crowd(t, 15, false)
	a, err := customerPost(t, writer, s, "排队三小时的烧鹅 "+word("g"))
	noErr(t, err)
	// 10 people, none of whom ever ordered: 200, the first tier, and all of the hour are cold
	did(t, "comment", a.ID, cold[:10])
	if r := reachOf(t, a.ID); r.heat != 200 || r.tier != 1 || r.km != 0 || r.wait != "suspect" {
		t.Fatalf("a surge: %+v", r)
	}
	if got := heatLogs(t, a.ID); !slices.Equal(got, []string{"up", "flag"}) || flagNote(t, a.ID) != "surge 10 10" {
		t.Fatalf("the record of the surge: %v %q", got, flagNote(t, a.ID))
	}
	list, row := suspects(t, a.ID)
	if row == nil || row.Flag != "surge" || row.FlagOK || row.Wait != "suspect" || list.Suspect < 1 || list.Waiting < 1 {
		t.Fatalf("可疑: suspect %d waiting %d %+v", list.Suspect, list.Waiting, row)
	}
	if o, err := testApp.CommunityOverview(ctx, ""); err != nil || o.Heat.Waiting < 1 {
		t.Fatalf("社区总览: %+v %v", o.Heat, err)
	}
	if mine, err := testApp.MyHeatOf(ctx, writer); err != nil || mine.Posts[0].Stay != "wait" {
		t.Fatalf("社区记录 of a post that waits: %+v %v", mine.Posts[0], err)
	}
	// 10 people, 4 of whom ordered: six in ten cold is not more than seven in ten
	b, err := customerPost(t, writer, s, "第二天的早茶 "+word("g"))
	noErr(t, err)
	var ate []int64
	for range 4 {
		ate = append(ate, eater(t, s))
	}
	did(t, "comment", b.ID, append(slices.Clone(cold[:6]), ate...))
	if r := reachOf(t, b.ID); r.heat != 200 || r.km != 100 || r.wait != "" {
		t.Fatalf("people who ordered: %+v", r)
	}
	if _, row := suspects(t, b.ID); row != nil {
		t.Fatalf("可疑 lists a post that is not: %+v", row)
	}
	// let through: it goes, and more of the same does not hold it again
	noErr(t, testApp.SetPostReach(ctx, admin, a.ID, app.ReachIn{Do: "pass"}))
	if r := reachNow(t, a.ID); r.km != 100 || r.wait != "" {
		t.Fatalf("let through: %+v", r)
	}
	did(t, "comment", a.ID, cold[10:])
	if r := reachOf(t, a.ID); r.heat != 300 || r.tier != 2 || r.km != 300 || r.wait != "" {
		t.Fatalf("let through, hotter: %+v", r)
	}
	if got := heatLogs(t, a.ID); !slices.Equal(got, []string{"up", "flag", "pass", "out", "up"}) {
		t.Fatalf("the record once let through: %v", got)
	}
	if _, row := suspects(t, a.ID); row != nil {
		t.Fatalf("可疑 lists a post the platform looked at: %+v", row)
	}

	// ---- people whose own posts the writer liked back ----
	reachOn(t, func(r *app.HeatRules) { r.MutualPeople, r.MutualShare = 5, 50 })
	friends := crowd(t, 6, false)
	for _, f := range friends {
		_, err := testApp.JoinCommunity(ctx, f, app.CommunityJoin{AgeOK: true, RulesOK: true})
		noErr(t, err)
		fp, err := customerPost(t, f, s, "我家楼下的面馆 "+word("f"))
		noErr(t, err)
		did(t, "like", fp.ID, []int64{writer})
	}
	x, err := customerPost(t, writer, s, "周末去哪吃 "+word("m"))
	noErr(t, err)
	// six behind it, all six liked back: 120, the first tier
	did(t, "comment", x.ID, friends)
	if r := reachOf(t, x.ID); r.heat != 120 || r.km != 0 || r.wait != "suspect" || flagNote(t, x.ID) != "mutual 6 6" {
		t.Fatalf("liked back: %+v %q", r, flagNote(t, x.ID))
	}
	// the same six among fourteen are not more than half
	y, err := customerPost(t, writer, s, "新开的茶餐厅 "+word("m"))
	noErr(t, err)
	did(t, "comment", y.ID, append(slices.Clone(friends), cold[:8]...))
	if r := reachOf(t, y.ID); r.heat != 280 || r.km != 100 || r.wait != "" {
		t.Fatalf("liked back by few of many: %+v", r)
	}
	// 认定刷热度 is the platform having looked too
	noErr(t, testApp.SetPostReach(ctx, admin, x.ID, app.ReachIn{Do: "gamed", Note: "互相点赞的一圈人"}))
	if _, row := suspects(t, x.ID); row != nil {
		t.Fatalf("可疑 lists a post found made up: %+v", row)
	}

	// ---- words that ask for likes (the word list's kind "heat") ----
	reachOn(t, nil)
	bait := word("zan")
	n, err := testApp.AddCommunityWords(ctx, admin, app.WordIn{Words: bait, Kind: "heat", Rule: 3})
	if err != nil || n != 1 {
		t.Fatalf("a word of the kind heat: %d %v", n, err)
	}
	var wordID int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM community_words WHERE word=$1 AND kind='heat' AND rule=0`, bait).Scan(&wordID))
	t.Cleanup(func() { _ = testApp.DeleteCommunityWord(context.Background(), admin, wordID) })
	other := eater(t, s)
	// such a word stops nothing from being written
	z, err := customerPost(t, other, s, "点赞就送奶茶 "+strings.ToUpper(bait)+" "+word("b"))
	noErr(t, err)
	var status string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT status FROM posts WHERE id=$1`, z.ID).Scan(&status))
	if status != "published" {
		t.Fatalf("a post with a heat word is %s", status)
	}
	// 40 is not half way to the first tier: nobody looks yet
	did(t, "comment", z.ID, cold[:2])
	if r := reachOf(t, z.ID); r.heat != 40 || flagNote(t, z.ID) != "" {
		t.Fatalf("far from a tier: %+v %q", r, flagNote(t, z.ID))
	}
	// 60 is: found, with nothing to hold yet
	did(t, "comment", z.ID, cold[2:3])
	if r := reachOf(t, z.ID); r.heat != 60 || r.wait != "" || flagNote(t, z.ID) != "bait "+bait {
		t.Fatalf("half way to a tier: %+v %q", r, flagNote(t, z.ID))
	}
	if _, row := suspects(t, z.ID); row == nil || row.Flag != "bait" {
		t.Fatalf("可疑 with a heat word: %+v", row)
	}
	// at the tier it waits
	did(t, "comment", z.ID, cold[3:6])
	if r := reachOf(t, z.ID); r.heat != 120 || r.tier != 1 || r.km != 0 || r.wait != "suspect" {
		t.Fatalf("a heat word at the tier: %+v", r)
	}
	var hits int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT hits FROM community_words WHERE id=$1`, wordID).Scan(&hits))
	if hits != 1 {
		t.Fatalf("the word was hit %d times", hits)
	}
	// nothing to let through on a post that is not doubtful and does not wait
	wantCode(t, testApp.SetPostReach(ctx, admin, b.ID, app.ReachIn{Do: "pass"}), "HEAT_NOT_WAITING")
	// 不放 keeps it at home, and is the platform having looked
	noErr(t, testApp.SetPostReach(ctx, admin, z.ID, app.ReachIn{Do: "hold", Note: "用奖品换点赞"}))
	if r := reachNow(t, z.ID); r.km != 0 || r.mode != "held" || r.wait != "" {
		t.Fatalf("held: %+v", r)
	}
	if _, row := suspects(t, z.ID); row != nil {
		t.Fatalf("可疑 lists a post the platform held: %+v", row)
	}
}

// cityHeatIn switches whether a city takes hot posts from afar.
func cityHeatIn(t *testing.T, plazaID int64, on bool) {
	t.Helper()
	ctx := context.Background()
	var name, open string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT name, open FROM plazas WHERE id=$1`, plazaID).Scan(&name, &open))
	noErr(t, testApp.SavePlaza(ctx, adminActor(t), plazaID, app.PlazaIn{Name: name, Open: open, HeatIn: &on}))
}

// A post read everywhere (各地) crosses borders (RC15), for those who read
// its language (RC16), unless its country keeps its posts in or the other
// takes none from abroad; nothing else does. The platform's own pick goes
// as far as it says (RC27). A city can take none from afar; a country's own
// table of tiers goes for the posts of its cities.
func TestReachBorders(t *testing.T) {
	need(t)
	ctx := context.Background()
	// 100 km further from a heat of 100, everywhere from 300
	table := func(r *app.HeatRules) {
		r.Tiers = []app.HeatTier{{Scope: "km", Km: 100, Heat: 100, Gate: "auto"}, {Scope: "world", Heat: 300, Gate: "auto"}}
	}
	reachOn(t, table)
	p, s, writer := heatCity(t)
	xx := otherCountry(t, p)
	home := plazaOf(t, s)
	near, _ := reachCity(t, p, p.cc, 1.35)
	mid, _ := reachCity(t, p, p.cc, 3.15)
	abroad, as := reachCity(t, p, xx, -1.35)
	fans := crowd(t, 16, false)
	// written with the pages in 中文
	zh := func(ids ...int64) {
		t.Helper()
		_, err := testApp.DB.Exec(ctx, `UPDATE posts SET lang = 'zh' WHERE id = ANY($1)`, ids)
		noErr(t, err)
	}
	post, err := customerPost(t, writer, s, "排队三小时的烧鹅 "+word("b"))
	noErr(t, err)
	id := post.ID
	zh(id)
	did(t, "comment", id, fans[:6])
	if r := reachOf(t, id); r.heat != 120 || r.km != 100 {
		t.Fatalf("the first tier: %+v", r)
	}
	// reads: a city's list, every page, as someone whose pages are in a language
	reads := func(plazaID, postID int64, v app.PostViewer, lang string) bool {
		t.Helper()
		for off := 0; ; {
			page, err := testApp.PlazaFeed(ctx, v, plazaID, app.PlazaQuery{Tab: "new", Lang: lang, Offset: off})
			noErr(t, err)
			for _, f := range page.Posts {
				if f.ID == postID {
					if !f.Far {
						t.Fatalf("read in city %d, not marked as from afar: %+v", plazaID, f)
					}
					return true
				}
			}
			off += len(page.Posts)
			if !page.More || len(page.Posts) == 0 {
				return false
			}
		}
	}
	anyone := app.PostViewer{}
	my := func() app.MyHeatPost {
		t.Helper()
		mine, err := testApp.MyHeatOf(ctx, writer)
		noErr(t, err)
		for _, mp := range mine.Posts {
			if mp.ID == id {
				return mp
			}
		}
		t.Fatal("社区记录 has not the post")
		return app.MyHeatPost{}
	}
	// by kilometres: its own country only, 150 km off on either side of the border
	if m := my(); !reads(near, id, anyone, "zh") || reads(abroad, id, anyone, "zh") || m.CityN != 1 || m.World || m.All {
		t.Fatalf("to begin with: near %v abroad %v, %+v", reads(near, id, anyone, "zh"), reads(abroad, id, anyone, "zh"), m)
	}

	// 16 comments: 320, read everywhere
	did(t, "comment", id, fans[6:])
	if r := reachOf(t, id); r.heat != 320 || r.tier != 2 || r.km != 40000 || r.wait != "" {
		t.Fatalf("read everywhere: %+v", r)
	}
	var scope string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT reach_scope FROM posts WHERE id=$1`, id).Scan(&scope))
	if scope != "world" {
		t.Fatalf("how far it is read, in a word: %q", scope)
	}
	// abroad by those who read its language: pages in 简体 or 繁體; not in
	// English, and not while nothing says what a reader reads
	for lang, want := range map[string]bool{"zh": true, "zh-Hant": true, "en": false, "": false} {
		if got := reads(abroad, id, anyone, lang); got != want {
			t.Fatalf("read abroad with the pages in %q: %v", lang, got)
		}
	}
	// in its own country whatever the language
	if !reads(near, id, anyone, "en") || !reads(mid, id, anyone, "") {
		t.Fatal("read everywhere, not read in its own country")
	}
	// zed's pages are in English: once he liked three posts in 中文 within
	// the month, he reads what comes from abroad in it too
	zed := app.PostViewer{CustomerID: eater(t, as)}
	var liked []int64
	for range 3 {
		lp, err := customerPost(t, writer, s, "街角的糖水铺 "+word("l"))
		noErr(t, err)
		liked = append(liked, lp.ID)
	}
	zh(liked...)
	did(t, "like", liked[0], []int64{zed.CustomerID})
	did(t, "like", liked[1], []int64{zed.CustomerID})
	if reads(abroad, id, zed, "en") {
		t.Fatal("two posts liked in a language are not three")
	}
	did(t, "like", liked[2], []int64{zed.CustomerID})
	if !reads(abroad, id, zed, "en") {
		t.Fatal("three posts liked in its language, and not read abroad")
	}
	if m := my(); !m.World || !m.All || m.CityN < 3 {
		t.Fatalf("社区记录 of a post read everywhere: %+v", m)
	}
	if d, err := testApp.PostDetailIn(ctx, anyone, id, abroad, nil); err != nil || !d.Far || d.Hot != "hot" {
		t.Fatalf("opened abroad: %+v %v", d, err)
	}
	d, err := testApp.HeatPostOf(ctx, id)
	noErr(t, err)
	now := map[int64]bool{}
	for _, c := range d.CityList {
		now[c.ID] = c.Now
	}
	if !now[near] || !now[mid] || !now[abroad] || d.Cities < 3 || !d.ReachWorld || !d.ReachAll || d.ReachTier != 2 {
		t.Fatalf("明细 of a post read everywhere: cities %d tier %d %+v", d.Cities, d.ReachTier, d.CityList)
	}

	// its country keeps its posts in: not read abroad, in its own as before
	saved := reachOn(t, func(r *app.HeatRules) { table(r); r.Countries = map[string]app.HeatCountry{p.cc: {OutOff: true}} })
	if len(saved.Countries) != 1 || !saved.Countries[p.cc].OutOff || saved.Countries[p.cc].InOff {
		t.Fatalf("the countries as saved: %+v", saved.Countries)
	}
	if reads(abroad, id, anyone, "zh") || !reads(mid, id, anyone, "zh") {
		t.Fatalf("its country keeps its posts in: abroad %v, at home %v", reads(abroad, id, anyone, "zh"), reads(mid, id, anyone, "zh"))
	}
	if d, err := testApp.PostDetailIn(ctx, anyone, id, abroad, nil); err != nil || d.Far {
		t.Fatalf("opened abroad with its country keeping its posts in: far %v %v", d.Far, err)
	}
	if m := my(); m.CityN < 2 || !m.World {
		t.Fatalf("社区记录 with its country keeping its posts in: %+v", m)
	}
	// the other takes none from abroad
	reachOn(t, func(r *app.HeatRules) { table(r); r.Countries = map[string]app.HeatCountry{xx: {InOff: true}} })
	if reads(abroad, id, anyone, "zh") {
		t.Fatal("a country that takes none from abroad reads it")
	}
	// the other way round all the same: a post of the other country read
	// everywhere is read at home, unless that country keeps its posts in
	reachOn(t, table)
	theirs, err := customerPost(t, eater(t, as), as, "对面的海鲜粥 "+word("b"))
	noErr(t, err)
	zh(theirs.ID)
	did(t, "comment", theirs.ID, fans)
	if r := reachOf(t, theirs.ID); r.km != 40000 {
		t.Fatalf("the other country's post: %+v", r)
	}
	if !reads(home, theirs.ID, anyone, "zh") || !reads(abroad, id, anyone, "zh") {
		t.Fatal("open both ways, and not read both ways")
	}
	reachOn(t, func(r *app.HeatRules) { table(r); r.Countries = map[string]app.HeatCountry{xx: {OutOff: true}} })
	if reads(home, theirs.ID, anyone, "zh") || !reads(abroad, id, anyone, "zh") {
		t.Fatal("the other country keeps its posts in: it still takes this one's, and gives none")
	}
	reachOn(t, table)

	// the platform's own pick goes as far as it says: 周边 is the rules' 300
	// km, 全国 its country, 各地 abroad too
	admin := adminActor(t)
	pick, err := customerPost(t, writer, s, "社区义卖周六开始 "+word("p"))
	noErr(t, err)
	zh(pick.ID)
	for _, c := range []struct {
		scope   string
		km      int
		in, out bool
	}{{"near", 300, true, false}, {"country", 20000, true, false}, {"world", 40000, true, true}} {
		noErr(t, testApp.SetPostReach(ctx, admin, pick.ID, app.ReachIn{Do: "manual", Scope: c.scope, Days: 1}))
		if r := reachNow(t, pick.ID); r.km != c.km || r.mode != "manual" {
			t.Fatalf("pushed to %s: %+v", c.scope, r)
		}
		if in, out := reads(mid, pick.ID, anyone, "zh"), reads(abroad, pick.ID, anyone, "zh"); in != c.in || out != c.out {
			t.Fatalf("pushed to %s: read 351 km off %v, abroad %v", c.scope, in, out)
		}
	}
	wantCode(t, testApp.SetPostReach(ctx, admin, pick.ID, app.ReachIn{Do: "manual", Scope: "moon", Days: 1}), "VALIDATION")
	noErr(t, testApp.SetPostReach(ctx, admin, pick.ID, app.ReachIn{Do: "auto"}))

	// a city that takes none from afar: not in its list, not in its "热门", not marked when opened from there
	cityHeatIn(t, abroad, false)
	if reads(abroad, id, anyone, "zh") {
		t.Fatal("a city that takes none reads it")
	}
	if d, err := testApp.PostDetailIn(ctx, anyone, id, abroad, nil); err != nil || d.Far {
		t.Fatalf("opened in a city that takes none: far %v %v", d.Far, err)
	}
	cityHeatIn(t, near, false)
	if reads(near, id, anyone, "zh") {
		t.Fatal("the near city takes none, and reads it")
	}
	if hot, _ := plazaPosts(t, near, "hot"); len(hot) != 0 {
		t.Fatalf("热门 of a city that takes none: %d posts", len(hot))
	}
	cityHeatIn(t, near, true)
	if !reads(near, id, anyone, "zh") {
		t.Fatal("the near city takes them again, and does not read it")
	}

	// the country's own table: a first tier at 50 that reaches 500 km
	// further goes for its posts, not for the other country's
	reachOn(t, func(r *app.HeatRules) {
		table(r)
		r.Countries = map[string]app.HeatCountry{p.cc: {Tiers: []app.HeatTier{{Scope: "km", Km: 500, Heat: 50, Gate: "auto"}}}}
	})
	small, err := customerPost(t, writer, s, "楼下新开的肠粉 "+word("b"))
	noErr(t, err)
	did(t, "comment", small.ID, fans[:3])
	if r := reachOf(t, small.ID); r.heat != 60 || r.tier != 1 || r.km != 500 {
		t.Fatalf("by the country's table: %+v", r)
	}
	if !reads(mid, small.ID, anyone, "") {
		t.Fatal("350 km off, a post 500 km further is not read")
	}
	// (which has no tier that is read everywhere: the first post is back in its country)
	if r := reachNow(t, id); r.heat != 320 || r.tier != 1 || r.km != 500 {
		t.Fatalf("the first post by the country's table: %+v", r)
	}
	sd, err := testApp.HeatPostOf(ctx, small.ID)
	noErr(t, err)
	if len(sd.Rules.Tiers) != 1 || sd.Rules.Tiers[0].Heat != 50 || sd.ReachTier != 1 || !slices.Equal(sd.Cuts, []int{50}) {
		t.Fatalf("明细 by the country's table: %+v tier %d cuts %v", sd.Rules.Tiers, sd.ReachTier, sd.Cuts)
	}
	theirSmall, err := customerPost(t, eater(t, as), as, "对面的烧烤 "+word("b"))
	noErr(t, err)
	did(t, "comment", theirSmall.ID, fans[:3])
	if r := reachOf(t, theirSmall.ID); r.heat != 60 || r.tier != 0 || r.km != 0 {
		t.Fatalf("the other country by the platform's table: %+v", r)
	}
}
