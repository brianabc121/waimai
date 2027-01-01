package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 热度 2.0 (docs/PLAZA_RECO_DESIGN.md §7, §12.2–12.4): a post's heat is what
// people did with it, each person by three factors, times how it does
// against its kind. The numbers of the design's two samples are checked
// where the heat is worked out (post_heat_internal_test.go); here against
// the database: who counts and as what, the rules, "试算", the night.

// heatRules saves the heat's rules as the platform's defaults, changed by
// mod, and puts the defaults back afterwards.
func heatRules(t *testing.T, mod func(*app.HeatRules)) app.HeatRules {
	t.Helper()
	ctx := context.Background()
	admin := adminActor(t)
	page, err := testApp.HeatRulesOf(ctx)
	noErr(t, err)
	r := page.Defaults
	// the crowds of these tests never ordered and all do their thing within
	// the hour: what looks made up is looked for where a test asks for it
	// (TestReachGuards), not everywhere
	r.SurgePeople, r.MutualPeople = 0, 0
	// the database is full of other tests' posts: none of them says where a
	// tier starts or what the average is. The tiers start at their floors
	// (30 · 80 · 200) and a reader brings 0.2 points, unless a test says so
	r.RankMin = 10000000
	if mod != nil {
		mod(&r)
	}
	_, err = testApp.DB.Exec(ctx, `DELETE FROM heat_cutoffs`)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `DELETE FROM reco_baselines`)
	noErr(t, err)
	r, err = testApp.SaveHeatRules(ctx, admin, r)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveHeatRules(context.Background(), admin, page.Defaults)
		noErr(t, err)
	})
	return r
}

// fixedTiers is a table with heats and kilometres set by hand (RC22), as
// the platform had it before: 100 km further from a heat of 100, 300 from
// 300, and 1000 from 1000 once the platform looked.
func fixedTiers() []app.HeatTier {
	return []app.HeatTier{{Scope: "km", Km: 100, Heat: 100, Gate: "auto"}, {Scope: "km", Km: 300, Heat: 300, Gate: "auto"},
		{Scope: "km", Km: 1000, Heat: 1000, Gate: "review"}}
}

// crowd makes n customers: old hands who signed up 40 days ago, or (fresh)
// customers of today who never ordered.
func crowd(t *testing.T, n int, fresh bool) []int64 {
	t.Helper()
	ids := make([]int64, n)
	for i := range ids {
		ids[i], _ = customer(t)
	}
	if !fresh {
		_, err := testApp.DB.Exec(context.Background(), `UPDATE customers SET created_at = now() - interval '40 days' WHERE id = ANY($1)`, ids)
		noErr(t, err)
	}
	return ids
}

// all puts some crowds together.
func all(crowds ...[]int64) []int64 {
	return slices.Concat(crowds...)
}

// seen marks that each of the customers met the post today (view), opened
// it (open), read it with care (read) or passed it on (share), from a city
// so far from the post's: "" its own, near, country, world.
func seen(t *testing.T, kind, scope string, postID int64, who []int64) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `INSERT INTO post_seen (post_id, kind, who, day, scope)
		SELECT $1, $2, 'c:' || x, current_date, $3 FROM unnest($4::bigint[]) x ON CONFLICT DO NOTHING`, postID, kind, scope, who)
	noErr(t, err)
}

// did has each of the customers do a thing with the post once: like it,
// keep it, comment on it (comment: some words; comment_short: fewer than
// five letters), or one of the marks of seen, in the post's city.
func did(t *testing.T, kind string, postID int64, who []int64) {
	t.Helper()
	ctx := context.Background()
	var err error
	switch kind {
	case "like":
		_, err = testApp.DB.Exec(ctx, `INSERT INTO post_likes (post_id, customer_id) SELECT $1, unnest($2::bigint[])`, postID, who)
	case "save":
		_, err = testApp.DB.Exec(ctx, `INSERT INTO post_saves (post_id, customer_id) SELECT $1, unnest($2::bigint[])`, postID, who)
	case "comment":
		_, err = testApp.DB.Exec(ctx, `INSERT INTO post_comments (post_id, author, customer_id, body, status, chars)
			SELECT $1, 'customer', unnest($2::bigint[]), '看着真的很不错', 'published', 7`, postID, who)
	case "comment_short":
		_, err = testApp.DB.Exec(ctx, `INSERT INTO post_comments (post_id, author, customer_id, body, status, chars)
			SELECT $1, 'customer', unnest($2::bigint[]), '好', 'published', 1`, postID, who)
	default:
		seen(t, kind, "", postID, who)
		return
	}
	noErr(t, err)
}

func heatOf(t *testing.T, postID int64) (heat, tier int) {
	t.Helper()
	_, err := testApp.RunPostHeat(context.Background())
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT heat, heat_tier FROM posts WHERE id=$1`, postID).Scan(&heat, &tier))
	return heat, tier
}

// heatCity is a city customers see with one store, and a customer of it
// whose posts go straight into the plaza.
func heatCity(t *testing.T) (plazaPlace, *store, int64) {
	t.Helper()
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	p.mode(t, "open", "")
	openCity(t, s, p)
	return p, s, eater(t, s)
}

// A sample that uses every kind and every factor, worked out by hand
// (docs/PLAZA_RECO_DESIGN.md §25.2). The post is out for three days; 400
// people met it:
//
//	L  320 customers of its city, old hands
//	N   20 new customers of its city           each counts as 0.5
//	F   10 who follow the writer               each counts as 0.7
//	X   50 readers from a city near by         each counts as 1.2
//
//	kind           who                                          counted   points   heat
//	open           60 L, 10 N, 10 F, 10 X     60 + 5 + 7 + 12 =  84     × 0.2  =  16.8
//	read           20 L, 4 F                  20 + 2.8        =  22.8   × 0.5  =  11.4
//	like           30 L (8 of them two days ago: half), 10 N, 10 F, 5 X
//	                                          22 + 4 + 5 + 7 + 6 = 44   × 1    =  44
//	save           6 L, 5 X                   6 + 6           =  12     × 2    =  24
//	comment        8 L, 2 F                   8 + 1.4         =   9.4   × 3    =  28.2
//	comment_short  4 L, 2 N                   4 + 1           =   5     × 1    =   5
//	replied        the writer answered 3 L                    =   3     × 1    =   3
//	share          4 L                                        =   4     × 2    =   8
//	follow         2 L, from this post                        =   2     × 4    =   8
//	points                                                                        148.4
//
// A reader of its kind brings 0.2 points: (148.4 + 0.2 × 50) ÷ (400 + 50) =
// 158.4 ÷ 450 = 0.352, which is 1.76 times that. Heat = 148.4 × 1.76 =
// 261.18: 261.
//
// 55 people did more than look (30 L, 10 N, 10 F, 5 X; all the others are
// among them), 10 of them new: 18 in a hundred. With the tiers at 30 · 80 ·
// 200 and 10 · 30 · 100 people, 261 with 55 people is the second tier, 全国:
// the third is 45 people short. The 50 readers from near by brought
// 10 × 1.2 × 0.2 + 5 × 1.2 × 1 + 5 × 1.2 × 2 = 20.4 points, 0.408 each, 2.04
// times the average: the step to 周边 is kept (RC24).
func TestHeatSample(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	rules := heatRules(t, nil)
	_, s, writer := heatCity(t)
	post, err := customerPost(t, writer, s, "今天的烧鹅饭 "+word("h"))
	noErr(t, err)
	id := post.ID
	if st := plazaState(t, id); st != "in" {
		t.Fatalf("the post is not in the plaza: %s", st)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '3 days' WHERE id=$1`, id)
	noErr(t, err)
	L, N, F, X := crowd(t, 320, false), crowd(t, 20, true), crowd(t, 10, false), crowd(t, 50, false)
	for _, f := range F {
		_, err := testApp.JoinCommunity(ctx, f, app.CommunityJoin{AgeOK: true, RulesOK: true})
		noErr(t, err)
		follow(t, f, writer)
	}
	seen(t, "view", "", id, all(L, N, F))
	seen(t, "view", "near", id, X)
	seen(t, "open", "", id, all(L[:60], N[:10], F))
	seen(t, "open", "near", id, X[:10])
	seen(t, "read", "", id, all(L[:20], F[:4]))
	did(t, "like", id, all(L[:30], N[:10], F, X[:5]))
	_, err = testApp.DB.Exec(ctx, `UPDATE post_likes SET created_at = now() - interval '48 hours' WHERE post_id=$1 AND customer_id = ANY($2)`, id, L[:8])
	noErr(t, err)
	did(t, "save", id, all(L[:6], X[:5]))
	did(t, "comment", id, all(L[:8], F[:2]))
	did(t, "comment_short", id, all(L[8:12], N[:2]))
	for _, c := range L[:3] {
		var cid int64
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT id FROM post_comments WHERE post_id=$1 AND customer_id=$2`, id, c).Scan(&cid))
		_, err := testApp.AddComment(ctx, writer, id, app.CommentIn{Body: "谢谢，下次再来 " + word("r"), ReplyTo: cid, Anyway: true})
		noErr(t, err)
	}
	seen(t, "share", "", id, L[:4])
	for _, c := range L[12:14] {
		_, err := testApp.JoinCommunity(ctx, c, app.CommunityJoin{AgeOK: true, RulesOK: true})
		noErr(t, err)
		_, err = testApp.FollowPerson(ctx, c, handleOf(t, writer), fmt.Sprintf("post:%d", id), true)
		noErr(t, err)
	}

	heat, tier := heatOf(t, id)
	if heat != 261 || tier != 2 {
		t.Fatalf("heat %d tier %d, want 261 and 2", heat, tier)
	}
	var base10, q100, people, views, km, top, tried int
	var scope string
	kept := func() {
		t.Helper()
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT heat_base, heat_q, heat_people, heat_views, reach_km, reach_scope, heat_top, reach_tried
			FROM posts WHERE id=$1`, id).Scan(&base10, &q100, &people, &views, &km, &scope, &top, &tried))
	}
	// 全国, which nobody needs to look at first (10 of 55 are new, far from the 60 in a hundred that wait)
	if kept(); base10 != 1484 || q100 != 176 || people != 55 || views != 400 || km != 20000 || scope != "country" || top != 261 || tried != 0 {
		t.Fatalf("kept on the post: points×10 %d q×100 %d people %d views %d reach %d %s top %d tried %d", base10, q100, people, views, km, scope, top, tried)
	}
	// taken apart for the platform
	d, err := testApp.HeatPostOf(ctx, id)
	noErr(t, err)
	want := []app.HeatLine{
		{Kind: "open", People: 90, New: 10, Counted: 84, Points: 0.2, Heat: 16.8},
		{Kind: "read", People: 24, New: 0, Counted: 22.8, Points: 0.5, Heat: 11.4},
		{Kind: "like", People: 55, New: 10, Counted: 44, Points: 1, Heat: 44},
		{Kind: "save", People: 11, New: 0, Counted: 12, Points: 2, Heat: 24},
		{Kind: "comment", People: 10, New: 0, Counted: 9.4, Points: 3, Heat: 28.2},
		{Kind: "comment_short", People: 6, New: 2, Counted: 5, Points: 1, Heat: 5},
		{Kind: "replied", People: 3, New: 0, Counted: 3, Points: 1, Heat: 3},
		{Kind: "share", People: 4, New: 0, Counted: 4, Points: 2, Heat: 8},
		{Kind: "follow", People: 2, New: 0, Counted: 2, Points: 4, Heat: 8},
		{Kind: "dislike", People: 0, New: 0, Counted: 0, Points: -2, Heat: 0},
	}
	if len(d.Lines) != len(want) {
		t.Fatalf("lines: %+v", d.Lines)
	}
	for i, w := range want {
		if d.Lines[i] != w {
			t.Fatalf("line %d: %+v, want %+v", i, d.Lines[i], w)
		}
	}
	if d.Heat != 261 || d.Tier != 2 || d.Base != 148.4 || d.Q != 176 || d.People != 55 || d.Views != 400 || d.FarViews != 50 || d.FarQ != 204 ||
		d.NewPct != 18 || d.Form != "note" || !d.Live || !d.Takes || d.Topic != "show" || d.Today <= 0 || d.Today > 261 ||
		d.ReachKm != 20000 || !d.ReachAll || d.ReachWorld || d.ReachTier != 2 || d.Back != 0 {
		t.Fatalf("the post's heat: %+v", d.HeatPostRow)
	}
	// against its kind, and what it is missing to the third tier: no heat, 45 people
	if d.Avg != 0.2 || !slices.Equal(d.Cuts, []int{30, 80, 200}) || d.Next != 0 || d.NextPeople != 45 {
		t.Fatalf("against its kind: avg %v cuts %v next %d and %d people", d.Avg, d.Cuts, d.Next, d.NextPeople)
	}
	if n := len(d.Curve); n != 4 || d.Curve[n-1].Heat != 261 {
		t.Fatalf("the curve: %+v", d.Curve)
	}
	// reaching a tier is noted, once
	if len(d.Log) != 1 || d.Log[0].What != "up" || d.Log[0].Tier != 2 || d.Log[0].Heat != 261 || d.Log[0].ReachKm != 20000 {
		t.Fatalf("the log: %+v", d.Log)
	}
	// the next run asks the readers near by, who are enough to say (50) and
	// did well by it (2.04 times the average): kept, and nothing noted
	runHeat(t)
	if kept(); tried != 1 || km != 20000 {
		t.Fatalf("after its readers near by were asked: tried %d reach %d", tried, km)
	}
	if d2, err := testApp.HeatPostOf(ctx, id); err != nil || len(d2.Log) != 1 || d2.Back != 0 {
		t.Fatalf("a step that was kept is noted: %+v %v", d2.Log, err)
	}

	// the platform's list has it
	list, err := testApp.HeatPosts(ctx, app.HeatPostQuery{Tier: 2, Page: app.Page{PageSize: 100}})
	noErr(t, err)
	found := false
	for _, p := range list.Posts {
		if p.ID == id {
			found = p.Heat == 261 && p.Tier == 2 && p.Q == 176 && p.People == 55 && p.Views == 400 && p.City != "" && !p.Store
		}
		if p.Tier < 2 {
			t.Fatalf("a post below the tier asked for: %+v", p)
		}
	}
	if !found || list.Total < 1 || list.Tiered < list.Total || list.All < list.Tiered {
		t.Fatalf("the list: total %d tiered %d found %v", list.Total, list.Tiered, found)
	}
	// its writer sees the same in "社区记录": in three words how it does
	// against its kind, never the number (RC73)
	mine, err := testApp.MyHeatOf(ctx, writer)
	noErr(t, err)
	if len(mine.Posts) != 1 || mine.Posts[0].Heat != 261 || mine.Posts[0].Tier != 2 || mine.Posts[0].Vs != "more" || mine.Posts[0].People != 55 ||
		mine.Posts[0].Next != 0 || mine.Posts[0].NextPeople != 45 || !mine.Posts[0].All || mine.Posts[0].World || mine.Posts[0].Back ||
		len(mine.Posts[0].Lines) != 9 || mine.Posts[0].Lines[2] != want[2] || mine.Days != 14 || mine.HalfHours != 48 || mine.Points["follow"] != 4 {
		t.Fatalf("社区记录: %+v", mine)
	}

	// "试算" by the same rules says the same number, and nothing moves
	try, err := testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	in := func(list []app.HeatTryPost) *app.HeatTryPost {
		for i := range list {
			if list[i].ID == id {
				return &list[i]
			}
		}
		return nil
	}
	if p := in(try.Top); p == nil || p.Peak != 261 || p.Tier != 2 || p.People != 55 || p.WasPeak != 261 || p.WasTier != 2 {
		t.Fatalf("试算 says %+v, the worker 261 and the second tier", p)
	}
	sum := 0
	for _, b := range try.Bands {
		sum += b.Posts
	}
	if sum != try.Posts || try.Far < 1 || !slices.Equal(try.Cuts, []int{30, 80, 200}) || len(try.Bands) != 6 || try.Bands[3].Tier != 1 || try.Bands[3].From != 30 ||
		len(try.Alts) != 3 || try.Alts[0].Heat != 15 || try.Alts[2].Heat != 60 || try.Alts[0].Posts < try.Alts[1].Posts || try.Alts[1].Posts < try.Alts[2].Posts ||
		try.Up != 0 || try.Down != 0 || len(try.Moves) != 0 {
		t.Fatalf("试算: %d posts, cuts %v, bands %+v, far %d, alts %+v, up %d down %d", try.Posts, try.Cuts, try.Bands, try.Far, try.Alts, try.Up, try.Down)
	}
	// how many reach each tier are those who have its people too, not the
	// heat alone: with a thousand asked for, the heat is what it was and
	// nobody is there (review bea0966 F30b-10)
	if len(try.Tiers) != 3 || try.Tiers[1] < 1 {
		t.Fatalf("试算: reached by tier %v, want this post at least in the second", try.Tiers)
	}
	many := rules
	many.Tiers = slices.Clone(rules.Tiers)
	for i := range many.Tiers {
		many.Tiers[i].People = 1000
	}
	none, err := testApp.TryHeatRules(ctx, many)
	noErr(t, err)
	if none.Tiers[0]+none.Tiers[1]+none.Tiers[2] != 0 || none.Bands[4].Posts != try.Bands[4].Posts {
		t.Fatalf("试算 with a thousand people asked for: by tier %v, by heat %+v (%+v)", none.Tiers, none.Bands, try.Bands)
	}
	// likes at 2 points: 44 more, 192.4; (192.4 + 10) ÷ 450 ÷ 0.2 = 2.25,
	// over the top: 192.4 × 2 = 384.8, 385. With the third tier asking for 50
	// people, it gets there: one tier up from what is saved
	other := rules
	other.Points = map[string]float64{}
	for k, v := range rules.Points {
		other.Points[k] = v
	}
	other.Points["like"] = 2
	other.Tiers = slices.Clone(rules.Tiers)
	other.Tiers[2].People = 50
	try, err = testApp.TryHeatRules(ctx, other)
	noErr(t, err)
	if p := in(try.Top); p == nil || p.Peak != 385 || p.Tier != 3 || p.WasPeak != 261 || p.WasTier != 2 {
		t.Fatalf("试算 with likes at 2: %+v, want 385 and the third tier", p)
	}
	if p := in(try.Moves); try.Up < 1 || try.Review < 1 || (p == nil && len(try.Moves) < 30) || (p != nil && (p.Tier != 3 || p.WasTier != 2)) {
		t.Fatalf("试算 against what is saved: up %d review %d, %+v", try.Up, try.Review, try.Moves)
	}
	// nothing was written
	if h, _ := heatOf(t, id); h != 261 {
		t.Fatalf("试算 changed the heat: %d", h)
	}
}

// Who counts and as what (§7.1): each person once for a kind, by the last
// time they did it; never the writer, people signed out, accounts closed or
// kept from writing; a new customer for half, one who follows the writer
// for 0.7, a reader from another city for 1.2; half after two days and not
// at all after fourteen; a report not yet decided takes 10 off. Few people
// met this post: its quality is 1, its heat its points.
func TestHeatWhoCounts(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.Normal.Posts, r.New.Posts = 0, 0, 50, 50 })
	heatRules(t, nil)
	p, s, writer := heatCity(t)
	near, ns := reachCity(t, p, p.cc, 1.35)
	post, err := customerPost(t, writer, s, "新开的奶茶店 "+word("w"))
	noErr(t, err)
	id := post.ID
	want := func(step string, heat int) {
		t.Helper()
		if h, _ := heatOf(t, id); h != heat {
			t.Fatalf("%s: heat %d, want %d", step, h, heat)
		}
	}
	want("nobody yet", 0)

	// the writer's own like and opening: nothing
	_, err = testApp.LikePost(ctx, writer, id, true)
	noErr(t, err)
	events(t, writer, "", app.PostEvent{ID: id, K: "open", Src: "plaza"}, app.PostEvent{ID: id, K: "share", Src: "plaza"})
	want("the writer", 0)

	// ann, a customer of a month who ordered: a like 1, two comments 3 (one person)
	ann := eater(t, s)
	_, err = testApp.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '40 days' WHERE id=$1`, ann)
	noErr(t, err)
	_, err = testApp.LikePost(ctx, ann, id, true)
	noErr(t, err)
	want("a like", 1)
	_, err = testApp.LikePost(ctx, ann, id, false)
	noErr(t, err)
	_, err = testApp.LikePost(ctx, ann, id, true)
	noErr(t, err)
	want("the like again", 1)
	for _, body := range []string{"看着真不错 " + word("a"), "明天就去 " + word("b")} {
		_, err = testApp.AddComment(ctx, ann, id, app.CommentIn{Body: body, Anyway: true})
		noErr(t, err)
	}
	want("two comments of one person", 4)

	// she shares it, twice, and opens it: 2 and 0.2; someone signed out opens it: nothing
	events(t, ann, "", app.PostEvent{ID: id, K: "share", Src: "plaza"})
	events(t, ann, "", app.PostEvent{ID: id, K: "share", Src: "detail"}, app.PostEvent{ID: id, K: "open", Src: "plaza"})
	events(t, 0, "device-"+uniq("d"), app.PostEvent{ID: id, K: "open", Src: "plaza"}, app.PostEvent{ID: id, K: "share", Src: "plaza"})
	want("a share and an open", 6) // 1 + 3 + 2 + 0.2 = 6.2
	// a share is no number of the store's
	// ann and the device shared it and opened it
	var shares, opens, views, enters int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM post_seen WHERE post_id=$1 AND kind='share'),
		coalesce(sum(opens), 0), coalesce(sum(views), 0), coalesce(sum(enters), 0) FROM post_stats_daily WHERE post_id=$1`, id).
		Scan(&shares, &opens, &views, &enters))
	if shares != 2 || opens != 2 || views != 0 || enters != 0 {
		t.Fatalf("shares kept %d; the store's numbers: %d opens, %d views, %d enters", shares, opens, views, enters)
	}

	// bob, new today and never ordered: half a person. A like 0.5 and a comment 1.5
	bob, _ := customer(t)
	_, err = testApp.JoinCommunity(ctx, bob, app.CommunityJoin{AgeOK: true, RulesOK: true})
	noErr(t, err)
	did(t, "like", id, []int64{bob})
	did(t, "comment", id, []int64{bob})
	want("a new customer", 8) // 6.2 + 0.5 + 1.5 = 8.2
	// after his first week he is a whole person: 1 + 3
	_, err = testApp.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '8 days' WHERE id=$1`, bob)
	noErr(t, err)
	want("no longer new", 10) // 6.2 + 1 + 3 = 10.2

	// cat may not write for now, dan closed his account, eve was decided against this month: none counts
	cat, dan, eve := eater(t, s), eater(t, s), eater(t, s)
	did(t, "like", id, []int64{cat, dan, eve})
	want("three more likes", 13)
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET muted_until = now() + interval '1 day' WHERE customer_id=$1`, cat)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE customers SET closed_at = now() WHERE id=$1`, dan)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE community_profiles SET struck_at = now() - interval '3 days' WHERE customer_id=$1`, eve)
	noErr(t, err)
	want("muted, closed, struck", 10)

	// a comment the platform took away counts no more
	_, err = testApp.DB.Exec(ctx, `UPDATE post_comments SET status='removed' WHERE post_id=$1 AND customer_id=$2`, id, bob)
	noErr(t, err)
	want("a comment removed", 7) // 6.2 + 1

	// a report by someone who ordered: 10 off, never below 0; kept by the platform: back
	fay := eater(t, s)
	noErr(t, testApp.Report(ctx, app.Reporter{CustomerID: fay}, app.ReportIn{Kind: "post", ID: id, Reason: "spam"}))
	want("a report", 0)
	d, err := testApp.HeatPostOf(ctx, id)
	noErr(t, err)
	if d.Reports != 1 || d.ReportHeat != -10 {
		t.Fatalf("the report on the post: %v points, %v heat", d.Reports, d.ReportHeat)
	}
	noErr(t, testApp.DecideCase(ctx, adminActor(t), openCaseOf(t, "post", id), app.DecideIn{Decision: "keep"}))
	want("the report turned down", 7)

	// ---- the kinds of 热度 2.0 ----
	// ann keeps it: 2
	_, err = testApp.SavePost(ctx, ann, id, true)
	noErr(t, err)
	want("kept", 9) // 7.2 + 2
	// gil writes two letters: a short comment, 1; then some words too: one
	// person, whose comment counts 3
	gil := eater(t, s)
	short, err := testApp.AddComment(ctx, gil, id, app.CommentIn{Body: "好吃", Anyway: true})
	noErr(t, err)
	want("a short comment", 10) // 9.2 + 1
	_, err = testApp.AddComment(ctx, gil, id, app.CommentIn{Body: "明天带朋友一起去 " + word("c"), Anyway: true})
	noErr(t, err)
	want("and a longer one", 12) // 9.2 + 3
	// the writer answers gil: 1 more, and nothing for the writer's own comment
	_, err = testApp.AddComment(ctx, writer, id, app.CommentIn{Body: "谢谢，欢迎再来 " + word("d"), ReplyTo: short.ID, Anyway: true})
	noErr(t, err)
	want("answered by the writer", 13) // 12.2 + 1
	// ann reads it with care: 0.5
	events(t, ann, "", app.PostEvent{ID: id, K: "read", Src: "detail"})
	want("read with care", 14) // 13.7
	// hal follows the writer from the post: 4. He is no follower as far as
	// this post goes: his like is a whole one
	hal := eater(t, s)
	_, err = testApp.FollowPerson(ctx, hal, handleOf(t, writer), fmt.Sprintf("post:%d", id), true)
	noErr(t, err)
	var src *int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT src_post_id FROM customer_follows WHERE follower_id=$1`, hal).Scan(&src))
	if src == nil || *src != id {
		t.Fatalf("the post a follow was pressed on: %v", src)
	}
	want("followed from the post", 18) // 17.7
	did(t, "like", id, []int64{hal})
	want("and liked by him", 19) // 18.7
	// ivy followed the writer before (from another post of theirs, which is
	// kept on the follow, not on this post): her like is 0.7, her comment 2.1
	ivy := eater(t, s)
	earlier, err := customerPost(t, writer, s, "上周的早茶 "+word("e"))
	noErr(t, err)
	_, err = testApp.FollowPerson(ctx, ivy, handleOf(t, writer), fmt.Sprintf("post:%d", earlier.ID), true)
	noErr(t, err)
	did(t, "like", id, []int64{ivy})
	want("liked by a follower", 19) // 19.4
	did(t, "comment", id, []int64{ivy})
	want("and commented", 22) // 21.5: 215 tenths, 22
	// a post of somebody else's is not the post a follow of the writer came from
	stranger, err := customerPost(t, eater(t, s), s, "别人的动态 "+word("f"))
	noErr(t, err)
	kim := eater(t, s)
	_, err = testApp.FollowPerson(ctx, kim, handleOf(t, writer), fmt.Sprintf("post:%d", stranger.ID), true)
	noErr(t, err)
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT src_post_id FROM customer_follows WHERE follower_id=$1`, kim).Scan(&src))
	if src != nil {
		t.Fatalf("a follow kept on a post of somebody else: %d", *src)
	}
	want("a follow from elsewhere", 22)
	// jay reads the plaza of a city 150 km away: he opens it there (0.2 × 1.2) and likes it (1.2)
	jay := eater(t, ns)
	noErr(t, testApp.RecordPostEvents(ctx, jay, app.PostEventsIn{City: near, Events: []app.PostEvent{{ID: id, K: "open", Src: "plaza"}}}))
	did(t, "like", id, []int64{jay})
	want("a reader from another city", 23) // 21.5 + 1.44 = 22.94
	var scope string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT scope FROM post_seen WHERE post_id=$1 AND who=$2 AND kind='open'`, id, fmt.Sprintf("c:%d", jay)).Scan(&scope))
	if scope != "near" {
		t.Fatalf("where he read it from: %q", scope)
	}
	// hal's follow is two days old: half, 2; four days: a quarter; fifteen: out of the fourteen days
	age := func(days string) {
		t.Helper()
		_, err := testApp.DB.Exec(ctx, `UPDATE customer_follows SET created_at = now() - $2::interval WHERE follower_id=$1`, hal, days)
		noErr(t, err)
	}
	age("48 hours")
	want("two days later", 21) // 22.94 − 2 = 20.94
	age("96 hours")
	want("four days later", 20) // 22.94 − 3 = 19.94
	age("15 days")
	want("after the fourteen days", 19) // 18.94
	// the half at 30 days, the same fourteen: still nothing of it; over 30
	// days: 4 × 0.5^(15 ÷ 30) = 2.83 of it
	heatRules(t, func(r *app.HeatRules) { r.HalfHours = 720 })
	want("a longer half-life", 19)
	heatRules(t, func(r *app.HeatRules) { r.HalfHours, r.WindowDays = 720, 30 })
	want("a longer window", 22) // 18.94 + 2.83 = 21.77
	heatRules(t, nil)
	want("the platform's numbers again", 19)

	// the writer sees it in "社区记录": too few met it to say how it does against its kind
	mine, err := testApp.MyHeatOf(ctx, writer)
	noErr(t, err)
	var my *app.MyHeatPost
	for i := range mine.Posts {
		if mine.Posts[i].ID == id {
			my = &mine.Posts[i]
		}
	}
	// ann, bob, gil, hal, ivy and jay did more than look
	if my == nil || my.Heat != 19 || my.People != 6 || my.Vs != "" || my.Tier != 0 || my.Next != 11 || my.NextPeople != 4 || len(my.Lines) == 0 ||
		mine.Days != 14 || mine.Points["comment"] != 3 {
		t.Fatalf("my heat: %+v of %+v", my, mine)
	}
	if other, err := testApp.MyHeatOf(ctx, ann); err != nil || len(other.Posts) != 0 {
		t.Fatalf("someone else's list: %+v %v", other, err)
	}

	// a store's post has a heat too, shown in its own list. Who follows the
	// store counts 0.7; who does so from this post brings 4 and counts whole
	sp := storePost(t, s, "本周新品 "+word("s"))
	if st := plazaState(t, sp); st != "in" {
		t.Fatalf("the store's post is not in the plaza: %s", st)
	}
	did(t, "like", sp, []int64{ann, fay})
	if h, _ := heatOf(t, sp); h != 2 {
		t.Fatalf("the store's post: %d", h)
	}
	for _, c := range []int64{gil, ivy} {
		_, err = testApp.FollowStore(ctx, c, s.slug, "store", true)
		noErr(t, err)
	}
	did(t, "like", sp, []int64{gil, ivy})
	if h, _ := heatOf(t, sp); h != 3 { // 2 + 2 × 0.7 = 3.4
		t.Fatalf("the store's post liked by two followers: %d", h)
	}
	_, err = testApp.FollowStore(ctx, hal, s.slug, fmt.Sprintf("post:%d", sp), true)
	noErr(t, err)
	did(t, "like", sp, []int64{hal})
	if h, _ := heatOf(t, sp); h != 8 { // 3.4 + 4 + 1 = 8.4
		t.Fatalf("the store followed from its post: %d", h)
	}
	list, err := testApp.StorePosts(ctx, s.branchID, 0, nil, "", 0)
	noErr(t, err)
	if len(list.Posts) != 1 || list.Posts[0].Heat != 8 {
		t.Fatalf("the store's list: %+v", list.Posts)
	}
	if d, err := testApp.HeatPostOf(ctx, sp); err != nil || d.Form != "store" || d.People != 5 {
		t.Fatalf("the store's post taken apart: %+v %v", d, err)
	}

	// 31 days after it went out a post still has its heat (§7.3: no more
	// back to nothing on the 30th day); one with none is no longer worked out
	cold, err := customerPost(t, writer, s, "普通的一天 "+word("n"))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '31 days' WHERE id = ANY($1)`, []int64{id, cold.ID})
	noErr(t, err)
	want("after 30 days", 19)
	if d, err := testApp.HeatPostOf(ctx, id); err != nil || !d.Live {
		t.Fatalf("an old post with a heat is no longer live: %+v %v", d, err)
	}
	did(t, "like", cold.ID, []int64{ann})
	if h, _ := heatOf(t, cold.ID); h != 0 {
		t.Fatalf("an old post with no heat got one: %d", h)
	}
	if d, err := testApp.HeatPostOf(ctx, cold.ID); err != nil || d.Live {
		t.Fatalf("an old post with no heat still live: %+v %v", d, err)
	}
}

// The platform's rules (§12.2): checked, saved with who changed what.
func TestHeatRules(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	rules := heatRules(t, nil)
	if len(rules.Tiers) != 3 || rules.Tiers[0] != (app.HeatTier{Scope: "km", Km: 300, Auto: true, Pct: 15, Floor: 30, People: 10, Gate: "auto"}) ||
		rules.Tiers[1] != (app.HeatTier{Scope: "country", Auto: true, Pct: 5, Floor: 80, People: 30, Gate: "auto"}) ||
		rules.Tiers[2] != (app.HeatTier{Scope: "world", Auto: true, Pct: 1, Floor: 200, People: 100, Gate: "review"}) {
		t.Fatalf("the tiers to begin with: %+v", rules.Tiers)
	}
	pts := map[string]float64{"open": 0.2, "read": 0.5, "like": 1, "save": 2, "comment": 3, "comment_short": 1, "replied": 1, "share": 2, "follow": 4,
		"dislike": -2, "report": -10}
	if len(rules.Points) != len(pts) {
		t.Fatalf("the points to begin with: %+v", rules.Points)
	}
	for k, v := range pts {
		if rules.Points[k] != v {
			t.Fatalf("the points to begin with: %s %v, want %v", k, rules.Points[k], v)
		}
	}
	if rules.HalfHours != 48 || rules.WindowDays != 14 || rules.NewFactor != 0.5 || rules.FanFactor != 0.7 || rules.FarFactor != 1.2 ||
		rules.QMin != 0.5 || rules.QMax != 2 || rules.QPad != 50 || rules.QViews != 30 || rules.BaseDefault != 0.2 || rules.NegCap != 30 ||
		rules.NearKm != 300 || rules.StepViews != 50 || rules.StepMin != 0.5 || rules.StopDays != 90 || len(rules.Countries) != 0 {
		t.Fatalf("the numbers to begin with: %+v", rules)
	}
	page, err := testApp.HeatRulesOf(ctx)
	noErr(t, err)
	if page.Defaults.RankMin != 200 || page.Defaults.SurgePeople != 20 {
		t.Fatalf("the platform's own numbers: %+v", page.Defaults)
	}
	// each on its own copy: a test changes a map or a table of the rules it was given
	clone := func() app.HeatRules {
		r := rules
		r.Points = map[string]float64{}
		for k, v := range rules.Points {
			r.Points[k] = v
		}
		r.Tiers = slices.Clone(rules.Tiers)
		r.Countries = map[string]app.HeatCountry{}
		return r
	}
	bad := func(name string, mod func(*app.HeatRules)) {
		t.Helper()
		r := clone()
		mod(&r)
		if _, err := testApp.SaveHeatRules(ctx, admin, r); err == nil {
			t.Fatalf("%s was saved", name)
		} else {
			wantCode(t, err, "VALIDATION")
		}
		if _, err := testApp.TryHeatRules(ctx, r); err == nil {
			t.Fatalf("%s was tried", name)
		}
	}
	bad("four of six from afar", func(r *app.HeatRules) { r.FarMax = 4 })
	bad("more new customers than people", func(r *app.HeatRules) { r.NewShare = 101 })
	bad("no day in the city", func(r *app.HeatRules) { r.GamedDays = 0 })
	bad("points below 0", func(r *app.HeatRules) { r.Points["like"] = -1 })
	bad("a report that adds", func(r *app.HeatRules) { r.Points["report"] = 5 })
	bad("不感兴趣 that adds", func(r *app.HeatRules) { r.Points["dislike"] = 1 })
	bad("an unknown kind", func(r *app.HeatRules) { r.Points["poke"] = 1 })
	bad("a kind missing", func(r *app.HeatRules) { delete(r.Points, "save") })
	bad("no half-life", func(r *app.HeatRules) { r.HalfHours = 0 })
	bad("no days", func(r *app.HeatRules) { r.WindowDays = 0 })
	bad("too many days", func(r *app.HeatRules) { r.WindowDays = 31 })
	bad("a new customer worth two", func(r *app.HeatRules) { r.NewFactor = 2 })
	bad("a follower worth more than anyone", func(r *app.HeatRules) { r.FanFactor = 1.5 })
	bad("a reader from afar worth less", func(r *app.HeatRules) { r.FarFactor = 0.5 })
	bad("a quality that starts above 1", func(r *app.HeatRules) { r.QMin = 2 })
	bad("a quality that ends below 1", func(r *app.HeatRules) { r.QMax = 0.5 })
	bad("readers who bring nothing on average", func(r *app.HeatRules) { r.BaseDefault = 0 })
	bad("more than all the points taken off", func(r *app.HeatRules) { r.NegCap = 101 })
	bad("周边 of no kilometres", func(r *app.HeatRules) { r.NearKm = 0 })
	bad("a step kept above the average", func(r *app.HeatRules) { r.StepMin = 2 })
	bad("no day to rise", func(r *app.HeatRules) { r.StopDays = 0 })
	bad("no post to go by", func(r *app.HeatRules) { r.RankMin = 0 })
	bad("tiers the wrong way", func(r *app.HeatRules) { r.Tiers[1].Pct = 20 })
	bad("a tier that reaches less", func(r *app.HeatRules) {
		r.Tiers[1] = app.HeatTier{Scope: "km", Km: 100, Auto: true, Pct: 5, Floor: 80, Gate: "auto"}
	})
	bad("a tier after everywhere", func(r *app.HeatRules) { r.Tiers[1].Scope = "world" })
	bad("a tier of kilometres with none", func(r *app.HeatRules) { r.Tiers[0].Km = 0 })
	bad("an unknown gate", func(r *app.HeatRules) { r.Tiers[0].Gate = "later" })
	bad("fewer people further out", func(r *app.HeatRules) { r.Tiers[2].People = 5 })
	bad("seven tiers", func(r *app.HeatRules) {
		r.Tiers = nil
		for i := 1; i <= 7; i++ {
			r.Tiers = append(r.Tiers, app.HeatTier{Scope: "km", Heat: i * 100, Km: i * 100, Gate: "auto"})
		}
	})
	bad("a country's code", func(r *app.HeatRules) { r.Countries = map[string]app.HeatCountry{"ph": {OutOff: true}} })
	bad("a country's tiers", func(r *app.HeatRules) {
		r.Countries = map[string]app.HeatCountry{"PH": {Tiers: []app.HeatTier{{Scope: "km", Heat: 0, Km: 10, Gate: "auto"}}}}
	})
	bad("people below nothing", func(r *app.HeatRules) { r.SurgePeople = -1 })
	bad("more than all of them", func(r *app.HeatRules) { r.MutualShare = 101 })

	// heats and kilometres set by hand, with a tier for the whole country
	// and a country that keeps its posts in: fine
	next := heatRules(t, func(r *app.HeatRules) {
		r.Points["comment"] = 4
		r.WindowDays, r.FanFactor = 10, 0.5
		r.Tiers = []app.HeatTier{{Scope: "km", Km: 60, Heat: 50, Gate: "auto"}, {Scope: "country", Heat: 500, People: 20, Gate: "review"}}
		r.Countries = map[string]app.HeatCountry{"PH": {OutOff: true}, "TH": {}}
	})
	page, err = testApp.HeatRulesOf(ctx)
	noErr(t, err)
	// a country that sets nothing apart is not kept
	if page.Rules.Points["comment"] != 4 || page.Rules.WindowDays != 10 || page.Rules.FanFactor != 0.5 || len(page.Rules.Tiers) != 2 ||
		page.Rules.Tiers[1] != (app.HeatTier{Scope: "country", Heat: 500, People: 20, Gate: "review"}) || page.Defaults.Points["comment"] != 3 ||
		len(next.Tiers) != 2 || len(page.Rules.Countries) != 1 || !page.Rules.Countries["PH"].OutOff {
		t.Fatalf("saved: %+v", page.Rules)
	}
	// who changed what, the newest first
	if len(page.Log) == 0 || page.Log[0].By == "" {
		t.Fatalf("the log: %+v", page.Log)
	}
	changed := map[string]bool{}
	for _, c := range page.Log[0].Changes {
		changed[c.K] = true
	}
	if len(changed) != 5 || !changed["points.comment"] || !changed["window_days"] || !changed["fan_factor"] || !changed["tiers"] || !changed["countries.PH"] {
		t.Fatalf("what changed: %+v", page.Log[0].Changes)
	}
	// where the tiers start today and what a reader brings, with no night yet:
	// what the table says itself, and the rules' own average
	if len(page.Today) == 0 || page.Today[0].Country != "" || !slices.Equal(page.Today[0].Cuts, []int{50, 500}) || page.Today[0].Src != "none" ||
		page.Today[0].Bases["note"] != 0.2 || page.Today[0].Bases["video"] != 0.2 || page.Today[0].Bases["store"] != 0.2 || page.NightAt != nil {
		t.Fatalf("today: %+v night %v", page.Today, page.NightAt)
	}
	// no tiers at all: nothing is read further away
	none := heatRules(t, func(r *app.HeatRules) { r.Tiers = nil })
	if try, err := testApp.TryHeatRules(ctx, none); err != nil || try.Far != 0 || len(try.Alts) != 0 || len(try.Cuts) != 0 || len(try.Bands) != 3 {
		t.Fatalf("试算 with no tiers: %+v %v", try, err)
	}
}

// What a night works out (RC21, §7.1), written once a day: where each
// country's tiers start, no more than a fifth from the day before, and what
// a reader of each kind of post brings.
func TestHeatNight(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	// a country says for itself from its first post on
	heatRules(t, func(r *app.HeatRules) { r.RankMin = 1 })
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM heat_cutoffs`)
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM reco_baselines`)
	})
	p, s, writer := heatCity(t)
	post, err := customerPost(t, writer, s, "夜里的砂锅粥 "+word("n"))
	noErr(t, err)
	// 40 people met it and 10 liked it: 10 points; with no night yet a reader
	// brings 0.2: (10 + 10) ÷ 90 ÷ 0.2 = 1.11; 10 × 1.11 = 11.1
	fans := crowd(t, 40, false)
	seen(t, "view", "", post.ID, fans)
	did(t, "like", post.ID, fans[:10])
	if h, _ := heatOf(t, post.ID); h != 11 {
		t.Fatalf("before the first night: %d", h)
	}
	n, err := testApp.RunHeatNight(ctx)
	noErr(t, err)
	if n < 2 {
		t.Fatalf("the first night wrote %d countries", n)
	}
	type cut struct {
		tops  []int32
		posts int
		src   string
	}
	cutOf := func(cc string) cut {
		t.Helper()
		var c cut
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT tops, posts, src FROM heat_cutoffs WHERE country=$1 AND day = current_date`, cc).Scan(&c.tops, &c.posts, &c.src))
		return c
	}
	everywhere, here := cutOf(""), cutOf(p.cc)
	for _, c := range []cut{everywhere, here} {
		if c.src != "own" || c.posts < 1 || len(c.tops) != 100 || !slices.IsSortedFunc(c.tops, func(a, b int32) int { return int(b - a) }) || c.tops[0] < 11 {
			t.Fatalf("where the tiers start: %+v", c)
		}
	}
	if everywhere.posts < here.posts {
		t.Fatalf("%d posts everywhere, %d in the country", everywhere.posts, here.posts)
	}
	var base float64
	var posts, views int
	var src string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT base, posts, views, src FROM reco_baselines WHERE country=$1 AND form='note' AND day = current_date`, p.cc).
		Scan(&base, &posts, &views, &src))
	if src != "own" || posts < 1 || views < 40 || base <= 0 {
		t.Fatalf("what a reader of the country's notes brings: %v from %d posts and %d readers (%s)", base, posts, views, src)
	}
	// the platform sees it, the platform's first
	page, err := testApp.HeatRulesOf(ctx)
	noErr(t, err)
	var mine *app.HeatToday
	for i := range page.Today {
		if page.Today[i].Country == p.cc {
			mine = &page.Today[i]
		}
	}
	if page.NightAt == nil || page.Today[0].Country != "" || page.Today[0].Src != "own" || len(page.Today[0].Cuts) != 3 ||
		mine == nil || mine.Src != "own" || mine.Posts != here.posts || mine.Bases["note"] != base || mine.Cuts[0] < 30 {
		t.Fatalf("today: %+v", page.Today)
	}
	// the same day again: nothing
	if n, err := testApp.RunHeatNight(ctx); err != nil || n != 0 {
		t.Fatalf("the night ran twice in a day: %d %v", n, err)
	}

	// a day's start moves a fifth at most: with every start at 1000 the day
	// before, today's are between 800 and 1200, and 800 where the posts say less
	_, err = testApp.DB.Exec(ctx, `DELETE FROM heat_cutoffs WHERE day = current_date`)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO heat_cutoffs (country, day, tops, posts, src) VALUES ('', current_date - 1, array_fill(1000, ARRAY[100]), 500, 'own'),
		('ZZ', current_date - 91, '{}', 0, 'none')`)
	noErr(t, err)
	_, err = testApp.RunHeatNight(ctx)
	noErr(t, err)
	everywhere = cutOf("")
	for _, v := range everywhere.tops {
		if v < 800 || v > 1200 {
			t.Fatalf("a start more than a fifth from the day before: %v", everywhere.tops)
		}
	}
	if everywhere.tops[99] != 800 {
		t.Fatalf("the lowest start: %d, want 800", everywhere.tops[99])
	}
	// a country with no day before starts where its posts say
	if here = cutOf(p.cc); here.tops[99] >= 800 {
		t.Fatalf("a country with no day before: %v", here.tops)
	}
	// what is older than 90 days is dropped
	var old int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM heat_cutoffs WHERE day < current_date - 90`).Scan(&old))
	if old != 0 {
		t.Fatalf("%d old days kept", old)
	}

	// too few posts anywhere: the night says nothing, the tiers start at
	// their floors and a reader brings the rules' own number
	heatRules(t, nil)
	_, err = testApp.RunHeatNight(ctx)
	noErr(t, err)
	if c := cutOf(""); c.src != "none" || len(c.tops) != 0 || c.posts < 1 {
		t.Fatalf("too few posts: %+v", c)
	}
	page, err = testApp.HeatRulesOf(ctx)
	noErr(t, err)
	if page.Today[0].Src != "none" || !slices.Equal(page.Today[0].Cuts, []int{30, 80, 200}) || page.Today[0].Bases["note"] != 0.2 {
		t.Fatalf("today with too few posts: %+v", page.Today[0])
	}
	if h, _ := heatOf(t, post.ID); h != 11 {
		t.Fatalf("with nothing said by the night: %d", h)
	}
}

// placeAbroad is a city of another of the tests' countries, dLat degrees north
// of the place, with none of that country's stores around it: newPlace keeps a
// new place away from the stores of its own country only, and what an earlier
// test left there would be counted as the city's own.
func placeAbroad(t *testing.T, p plazaPlace, dLat float64) plazaPlace {
	t.Helper()
	for try := 0; ; try++ {
		a := newPlace(t)
		a.lat, a.lng = p.lat+dLat, p.lng
		var near bool
		noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM branches WHERE country_code=$1
			AND abs(lat - $2) < 4 AND abs(lng - $3) < 6)`, a.cc, a.lat, a.lng).Scan(&near))
		if a.cc != p.cc && (!near || try == 30) {
			return a
		}
	}
}

// "试算" says what each city would read from further away (§12.3): a post
// past a tier reaches the cities whose circle, grown by the tier's km, holds
// it; of its own country, and abroad only by a tier that is read everywhere
// (RC15); "求推荐" stays at home; a tier asks for its people.
func TestHeatTryCities(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	saved := heatRules(t, nil)
	p, s, writer := heatCity(t)
	// a second city 150 km to the north (1.35° of latitude), of the same country
	q := p
	q.city = uniq("City")
	far := newStore(t, false)
	q.in(t, far, 1.35)
	openCity(t, far, q)
	home, away := plazaOf(t, s), plazaOf(t, far)

	hot, err := customerPost(t, writer, s, "排队两小时的拉面 "+word("m"))
	noErr(t, err)
	ask, err := testApp.CreateCustomerPost(ctx, eater(t, s), app.CustomerPostIn{Body: "哪里有好吃的火锅 " + word("q"), Topic: "ask", At: &app.LatLng{p.lat, p.lng}}, uniq("k"))
	noErr(t, err)
	quiet, err := customerPost(t, eater(t, s), s, "普通的一天 "+word("n"))
	noErr(t, err)
	fans := crowd(t, 6, false)
	did(t, "comment", hot.ID, fans)
	did(t, "comment", ask.ID, fans)
	did(t, "like", quiet.ID, fans[:1])

	// a comment 20 points: 120 for the two; the first tier at 100 reaches 100 km further
	rules := saved
	rules.Points = map[string]float64{}
	for k, v := range saved.Points {
		rules.Points[k] = v
	}
	rules.Points["comment"] = 20
	rules.Tiers = []app.HeatTier{{Scope: "km", Km: 100, Heat: 100, Gate: "auto"}}
	rules.Countries = map[string]app.HeatCountry{}
	city := func(out *app.HeatTry, id int64) app.HeatTryCity {
		t.Helper()
		for _, c := range out.Cities {
			if c.ID == id {
				return c
			}
		}
		t.Fatalf("city %d is not in 试算", id)
		return app.HeatTryCity{}
	}
	try := func() *app.HeatTry {
		t.Helper()
		out, err := testApp.TryHeatRules(ctx, rules)
		noErr(t, err)
		return out
	}
	out := try()
	// at home all three are the city's own; 150 km away, past the circle of
	// 100 km, only the hot one is read: the one that asks stays at home
	if c := city(out, home); c.Own != 3 || c.Gain != 0 {
		t.Fatalf("home: %+v", c)
	}
	c := city(out, away)
	if c.Own != 0 || c.Gain != 1 || len(c.From) != 1 || c.From[0].Name != p.city || c.From[0].Posts != 1 {
		t.Fatalf("away: %+v", c)
	}
	if out.Far < 1 || out.Review != 0 || !slices.Equal(out.Cuts, []int{100}) {
		t.Fatalf("far %d review %d cuts %v", out.Far, out.Review, out.Cuts)
	}
	// by the rules as they are saved (a comment 3 points: 18) it reaches no
	// tier: one of the posts that would stand higher
	moved := false
	for _, m := range out.Moves {
		moved = moved || (m.ID == hot.ID && m.Tier == 1 && m.WasTier == 0 && m.Peak == 120 && m.WasPeak == 18 && m.People == 6)
	}
	if out.Up < 1 || (!moved && len(out.Moves) < 30) {
		t.Fatalf("against what is saved: up %d, %+v", out.Up, out.Moves)
	}
	// a tier that asks for seven people: the six are not enough
	rules.Tiers = []app.HeatTier{{Scope: "km", Km: 100, Heat: 100, People: 7, Gate: "auto"}}
	if c := city(try(), away); c.Gain != 0 {
		t.Fatalf("too few people: %+v", c)
	}
	// 30 km further is not enough for 150 km
	rules.Tiers = []app.HeatTier{{Scope: "km", Km: 30, Heat: 100, Gate: "review"}}
	out = try()
	if c := city(out, away); c.Gain != 0 {
		t.Fatalf("30 km further: %+v", c)
	}
	if out.Review < 1 {
		t.Fatalf("a tier the platform looks at first: %d", out.Review)
	}
	// the whole country is (the country is one other tests use: their hot
	// posts are read there as well)
	rules.Tiers = []app.HeatTier{{Scope: "country", Heat: 100, Gate: "auto"}}
	out = try()
	whole := city(out, away).Gain
	if whole < 1 {
		t.Fatalf("the whole country: %+v", city(out, away))
	}
	// another country's city reads none of it by 全国
	abroad := placeAbroad(t, p, 0.5)
	other := newStore(t, false)
	abroad.in(t, other, 0)
	abroad.mode(t, "open", "")
	openCity(t, other, abroad)
	there := plazaOf(t, other)
	fromHome := func(out *app.HeatTry) int {
		t.Helper()
		n := 0
		for _, f := range city(out, there).From {
			if f.Name == p.city {
				n += f.Posts
			}
		}
		return n
	}
	out = try()
	if c := city(out, there); c.Own != 0 || fromHome(out) != 0 {
		t.Fatalf("another country by 全国: %+v", c)
	}
	// by 各地 it does (RC15): one post more than without the post's country,
	// which keeps its posts in, or with this one taking none from abroad
	// (the cities named are the three that give the most: other tests' hot
	// posts are read there too, so the posts are counted)
	rules.Tiers = []app.HeatTier{{Scope: "world", Heat: 100, Gate: "auto"}}
	open := city(try(), there)
	rules.Countries = map[string]app.HeatCountry{p.cc: {OutOff: true}}
	kept := city(try(), there)
	rules.Countries = map[string]app.HeatCountry{abroad.cc: {InOff: true}}
	shut := city(try(), there)
	if open.Own != 0 || open.Gain < 1 || kept.Gain > open.Gain-1 || shut.Gain > kept.Gain || shut.Gain > open.Gain-1 {
		t.Fatalf("各地: read abroad %d; with its country keeping its posts in %d; with the other taking none %d", open.Gain, kept.Gain, shut.Gain)
	}
	// a country's own table goes for the posts of its cities: with a first
	// tier nothing of the test reaches, its other city reads none of them
	rules.Tiers = []app.HeatTier{{Scope: "km", Km: 100, Heat: 100, Gate: "auto"}}
	rules.Countries = map[string]app.HeatCountry{p.cc: {Tiers: []app.HeatTier{{Scope: "km", Km: 50, Heat: 100000, Gate: "auto"}}}}
	if c := city(try(), away); c.Gain != 0 {
		t.Fatalf("the country's own table: %+v", c)
	}
}
