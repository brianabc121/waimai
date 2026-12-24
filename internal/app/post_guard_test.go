package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The third part of the heat (docs/PLAZA_HEAT_DESIGN.md §6.5, §9.4, §10):
// posts that look made up wait for the platform, a country has its own
// table of tiers, hot posts cross a border only where both countries have
// it open, and a city can take none from afar.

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
	if o, err := testApp.CommunityOverview(ctx, ""); err != nil || !o.Heat.On || o.Heat.Waiting < 1 {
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

// A hot post crosses a border only where its country lets hot posts out
// and the other lets them in; a city can take none from afar; a country's
// own table of tiers goes for the posts of its cities.
func TestReachBorders(t *testing.T) {
	need(t)
	ctx := context.Background()
	reachOn(t, nil)
	p, s, writer := heatCity(t)
	xx := otherCountry(p.cc)
	near, _ := reachCity(t, p, p.cc, 1.35)
	mid, _ := reachCity(t, p, p.cc, 3.15)
	abroad, as := reachCity(t, p, xx, -1.35)
	fans := crowd(t, 6, false)
	post, err := customerPost(t, writer, s, "排队三小时的烧鹅 "+word("b"))
	noErr(t, err)
	id := post.ID
	did(t, "comment", id, fans)
	if r := reachOf(t, id); r.heat != 120 || r.km != 100 {
		t.Fatalf("the first tier: %+v", r)
	}
	reads := func(plazaID int64) bool {
		t.Helper()
		_, byID := plazaPosts(t, plazaID, "new")
		f, ok := byID[id]
		if ok && !f.Far {
			t.Fatalf("read in city %d, not marked as from afar: %+v", plazaID, f)
		}
		return ok
	}
	cityN := func() int {
		t.Helper()
		mine, err := testApp.MyHeatOf(ctx, writer)
		noErr(t, err)
		for _, mp := range mine.Posts {
			if mp.ID == id {
				return mp.CityN
			}
		}
		t.Fatal("社区记录 has not the post")
		return 0
	}
	if !reads(near) || reads(abroad) || cityN() != 1 {
		t.Fatalf("to begin with: near %v abroad %v cities %d", reads(near), reads(abroad), cityN())
	}

	// let out by the one country only: not read across the border
	reachOn(t, func(r *app.HeatRules) { r.Countries = map[string]app.HeatCountry{p.cc: {Out: true}} })
	if r := reachOf(t, id); r.km != 100 || reads(abroad) {
		t.Fatalf("let out, not let in: %+v, abroad %v", r, reads(abroad))
	}
	// let in by the other only: neither
	reachOn(t, func(r *app.HeatRules) { r.Countries = map[string]app.HeatCountry{xx: {In: true}} })
	if reachOf(t, id); reads(abroad) {
		t.Fatal("let in, not let out: read abroad")
	}
	// open both ways: read there, 150 km off, and the writer is shown one city more
	open := map[string]app.HeatCountry{p.cc: {Out: true}, xx: {In: true}}
	saved := reachOn(t, func(r *app.HeatRules) { r.Countries = open })
	if len(saved.Countries) != 2 || !saved.Countries[p.cc].Out || !saved.Countries[xx].In {
		t.Fatalf("the countries as saved: %+v", saved.Countries)
	}
	if reachOf(t, id); !reads(abroad) || !reads(near) || cityN() != 2 {
		t.Fatalf("the border open both ways: abroad %v near %v cities %d", reads(abroad), reads(near), cityN())
	}
	if d, err := testApp.PostDetailIn(ctx, app.PostViewer{}, id, abroad, nil); err != nil || !d.Far || d.Hot != "hot" {
		t.Fatalf("opened abroad: %+v %v", d, err)
	}
	d, err := testApp.HeatPostOf(ctx, id)
	noErr(t, err)
	now := map[int64]bool{}
	for _, c := range d.CityList {
		now[c.ID] = c.Now
	}
	if !now[near] || !now[abroad] || now[mid] || d.Cities != 2 {
		t.Fatalf("明细 with the border open: cities %d %+v", d.Cities, d.CityList)
	}
	// not the other way round: a hot post of the other country stays there
	theirs, err := customerPost(t, eater(t, as), as, "对面的海鲜粥 "+word("b"))
	noErr(t, err)
	did(t, "comment", theirs.ID, fans)
	if r := reachOf(t, theirs.ID); r.km != 100 {
		t.Fatalf("the other country's post: %+v", r)
	}
	if _, byID := plazaPosts(t, plazaOf(t, s), "new"); byID[theirs.ID].ID != 0 {
		t.Fatal("a country that lets none in reads the other's hot post")
	}

	// a city that takes none from afar: not in its list, not in its "热门", not marked when opened from there
	cityHeatIn(t, abroad, false)
	if reads(abroad) || cityN() != 1 {
		t.Fatalf("a city that takes none: abroad %v cities %d", reads(abroad), cityN())
	}
	if d, err := testApp.PostDetailIn(ctx, app.PostViewer{}, id, abroad, nil); err != nil || d.Far {
		t.Fatalf("opened in a city that takes none: far %v %v", d.Far, err)
	}
	cityHeatIn(t, near, false)
	if reads(near) || cityN() != 0 {
		t.Fatalf("the near city takes none: near %v cities %d", reads(near), cityN())
	}
	if hot, _ := plazaPosts(t, near, "hot"); len(hot) != 0 {
		t.Fatalf("热门 of a city that takes none: %d posts", len(hot))
	}
	cityHeatIn(t, near, true)
	if !reads(near) || cityN() != 1 {
		t.Fatalf("the near city takes them again: near %v cities %d", reads(near), cityN())
	}

	// the country's own table: a first tier at 50 that reaches 500 km
	// further goes for its posts, not for the other country's
	open[p.cc] = app.HeatCountry{Out: true, Tiers: []app.HeatTier{{Heat: 50, Km: 500, Gate: "auto"}}}
	reachOn(t, func(r *app.HeatRules) { r.Countries = open })
	small, err := customerPost(t, writer, s, "楼下新开的肠粉 "+word("b"))
	noErr(t, err)
	did(t, "comment", small.ID, fans[:3])
	if r := reachOf(t, small.ID); r.heat != 60 || r.tier != 1 || r.km != 500 {
		t.Fatalf("by the country's table: %+v", r)
	}
	if _, byID := plazaPosts(t, mid, "new"); !byID[small.ID].Far {
		t.Fatal("350 km off, a post 500 km further is not read")
	}
	if r := reachNow(t, id); r.heat != 120 || r.tier != 1 || r.km != 500 {
		t.Fatalf("the first post by the country's table: %+v", r)
	}
	sd, err := testApp.HeatPostOf(ctx, small.ID)
	noErr(t, err)
	if len(sd.Rules.Tiers) != 1 || sd.Rules.Tiers[0].Heat != 50 || sd.ReachTier != 1 {
		t.Fatalf("明细 by the country's table: %+v tier %d", sd.Rules.Tiers, sd.ReachTier)
	}
	theirSmall, err := customerPost(t, eater(t, as), as, "对面的烧烤 "+word("b"))
	noErr(t, err)
	did(t, "comment", theirSmall.ID, fans[:3])
	if r := reachOf(t, theirSmall.ID); r.heat != 60 || r.tier != 0 || r.km != 0 {
		t.Fatalf("the other country by the platform's table: %+v", r)
	}

	// what cannot be saved
	page, err := testApp.HeatRulesOf(ctx)
	noErr(t, err)
	for name, mod := range map[string]func(*app.HeatRules){
		"a country's code": func(r *app.HeatRules) { r.Countries = map[string]app.HeatCountry{"ph": {Out: true}} },
		"a country's tiers": func(r *app.HeatRules) {
			r.Countries = map[string]app.HeatCountry{"PH": {Tiers: []app.HeatTier{{Heat: 0, Km: 10, Gate: "auto"}}}}
		},
		"people below nothing":  func(r *app.HeatRules) { r.SurgePeople = -1 },
		"more than all of them": func(r *app.HeatRules) { r.MutualShare = 101 },
	} {
		r := page.Rules
		mod(&r)
		if _, err := testApp.SaveHeatRules(ctx, adminActor(t), r); err == nil {
			t.Fatalf("%s was saved", name)
		}
	}
	// a country that sets nothing apart is not kept
	kept := reachOn(t, func(r *app.HeatRules) { r.Countries = map[string]app.HeatCountry{"PH": {}} })
	if len(kept.Countries) != 0 {
		t.Fatalf("a country with nothing of its own was kept: %+v", kept.Countries)
	}
}
