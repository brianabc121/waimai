package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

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
	if mod != nil {
		mod(&r)
	}
	r, err = testApp.SaveHeatRules(ctx, admin, r)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := testApp.SaveHeatRules(context.Background(), admin, page.Defaults)
		noErr(t, err)
	})
	return r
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

// did has each of the customers do a thing with the post once: like it,
// comment on it, share it or open it.
func did(t *testing.T, kind string, postID int64, who []int64) {
	t.Helper()
	ctx := context.Background()
	var err error
	switch kind {
	case "like":
		_, err = testApp.DB.Exec(ctx, `INSERT INTO post_likes (post_id, customer_id) SELECT $1, unnest($2::bigint[])`, postID, who)
	case "comment":
		_, err = testApp.DB.Exec(ctx, `INSERT INTO post_comments (post_id, author, customer_id, body, status)
			SELECT $1, 'customer', unnest($2::bigint[]), '好', 'published'`, postID, who)
	default:
		_, err = testApp.DB.Exec(ctx, `INSERT INTO post_seen (post_id, kind, who, day) SELECT $1, $2, 'c:' || x, current_date FROM unnest($3::bigint[]) x`,
			postID, kind, who)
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

// The sample of docs/PLAZA_HEAT_DESIGN.md §5.1, worked out by hand:
//
//	likes     128 people, 16 of them new: 112 + 16 × 0.5 = 120, × 1   = 120
//	comments   41 people,  4 of them new:  37 +  4 × 0.5 =  39, × 3   = 117
//	shares     18 people, none new:                         18, × 2   =  36
//	opens     472 people, 24 of them new: 448 + 24 × 0.5 = 460, × 0.2 =  92
//	reports     0
//	heat = 120 + 117 + 36 + 92 = 365: past 300, the second tier.
func TestHeatSample(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	rules := heatRules(t, nil)
	_, s, writer := heatCity(t)
	post, err := customerPost(t, writer, s, "今天的烧鹅饭 "+word("h"))
	noErr(t, err)
	if st := plazaState(t, post.ID); st != "in" {
		t.Fatalf("the post is not in the plaza: %s", st)
	}
	old, fresh := crowd(t, 448, false), crowd(t, 24, true)
	did(t, "open", post.ID, append(append([]int64{}, old...), fresh...))
	did(t, "like", post.ID, append(append([]int64{}, old[:112]...), fresh[:16]...))
	did(t, "comment", post.ID, append(append([]int64{}, old[:37]...), fresh[:4]...))
	did(t, "share", post.ID, old[:18])

	heat, tier := heatOf(t, post.ID)
	if heat != 365 || tier != 2 {
		t.Fatalf("heat %d tier %d, want 365 and 2", heat, tier)
	}
	// taken apart for the platform
	d, err := testApp.HeatPostOf(ctx, post.ID)
	noErr(t, err)
	want := []app.HeatLine{
		{Kind: "like", People: 128, New: 16, Counted: 120, Points: 1, Heat: 120},
		{Kind: "comment", People: 41, New: 4, Counted: 39, Points: 3, Heat: 117},
		{Kind: "share", People: 18, New: 0, Counted: 18, Points: 2, Heat: 36},
		{Kind: "open", People: 472, New: 24, Counted: 460, Points: 0.2, Heat: 92},
	}
	if len(d.Lines) != len(want) {
		t.Fatalf("lines: %+v", d.Lines)
	}
	for i, w := range want {
		if d.Lines[i] != w {
			t.Fatalf("line %d: %+v, want %+v", i, d.Lines[i], w)
		}
	}
	// today brought all of it; 44 of the 659 people are new: 7%
	if d.Heat != 365 || d.Tier != 2 || d.Today != 365 || d.NewPct != 7 || !d.Live || !d.Takes || d.Topic != "show" {
		t.Fatalf("the post's heat: %+v", d.HeatPostRow)
	}
	if n := len(d.Curve); n == 0 || d.Curve[n-1].Heat != 365 {
		t.Fatalf("the curve: %+v", d.Curve)
	}
	// reaching a tier is noted, once
	if len(d.Log) != 1 || d.Log[0].What != "up" || d.Log[0].Tier != 2 || d.Log[0].Heat != 365 {
		t.Fatalf("the log: %+v", d.Log)
	}
	if n, err := testApp.RunPostHeat(ctx); err != nil {
		t.Fatal(err)
	} else if d2, _ := testApp.HeatPostOf(ctx, post.ID); len(d2.Log) != 1 {
		t.Fatalf("a run that changed nothing (%d) noted a tier again: %+v", n, d2.Log)
	}
	// nothing is read further away yet
	var reach int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT reach_km FROM posts WHERE id=$1`, post.ID).Scan(&reach))
	if reach != 0 {
		t.Fatalf("reach %d before reading further away is there", reach)
	}

	// the platform's list has it
	list, err := testApp.HeatPosts(ctx, app.HeatPostQuery{Tier: 2, Page: app.Page{PageSize: 100}})
	noErr(t, err)
	found := false
	for _, p := range list.Posts {
		if p.ID == post.ID {
			found = p.Heat == 365 && p.Tier == 2 && p.Today == 365 && p.City != "" && !p.Store
		}
		if p.Tier < 2 {
			t.Fatalf("a post below the tier asked for: %+v", p)
		}
	}
	if !found || list.Total < 1 || list.Tiered < list.Total || list.All < list.Tiered {
		t.Fatalf("the list: total %d tiered %d found %v", list.Total, list.Tiered, found)
	}

	// "试算" by the same rules says the same number, and by others what they would give
	try, err := testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	peak := func(out *app.HeatTry) (int, int) {
		for _, p := range out.Top {
			if p.ID == post.ID {
				return p.Peak, p.Tier
			}
		}
		t.Fatalf("the post is not among the hottest: %+v", out.Top)
		return 0, 0
	}
	if h, tr := peak(try); h != heat || tr != 2 {
		t.Fatalf("试算 says %d (tier %d), the worker %d", h, tr, heat)
	}
	sum := 0
	for _, b := range try.Bands {
		sum += b.Posts
	}
	if sum != try.Posts || try.Far < 1 || len(try.Alts) != 3 || try.Alts[0].Heat != 50 || try.Alts[2].Heat != 200 ||
		try.Alts[0].Posts < try.Alts[1].Posts || try.Alts[1].Posts < try.Alts[2].Posts {
		t.Fatalf("试算: %d posts, bands %+v, far %d, alts %+v", try.Posts, try.Bands, try.Far, try.Alts)
	}
	// likes at 2 points: 120 more, 485; nothing was written
	other := rules
	other.Points = map[string]float64{"like": 2, "comment": 3, "share": 2, "open": 0.2, "report": -10}
	try, err = testApp.TryHeatRules(ctx, other)
	noErr(t, err)
	if h, _ := peak(try); h != 485 {
		t.Fatalf("试算 with likes at 2: %d, want 485", h)
	}
	if h, _ := heatOf(t, post.ID); h != 365 {
		t.Fatalf("试算 changed the heat: %d", h)
	}
}

// Who counts (§5.2): each person once for a kind, a new customer for half,
// never the writer, people signed out, accounts closed or kept from
// writing; a report not yet decided takes 10 off; what is older than the
// window, and a post older than 30 days, counts for nothing.
func TestHeatWhoCounts(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	heatRules(t, nil)
	_, s, writer := heatCity(t)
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
	for _, body := range []string{"看着不错 " + word("a"), "明天去 " + word("b")} {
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

	// the writer sees it in "社区记录"
	mine, err := testApp.MyHeatOf(ctx, writer)
	noErr(t, err)
	if !mine.On || len(mine.Posts) != 1 || mine.Posts[0].ID != id || mine.Posts[0].Heat != 7 || mine.Days != 7 || mine.Points["comment"] != 3 {
		t.Fatalf("my heat: %+v", mine)
	}
	if other, err := testApp.MyHeatOf(ctx, ann); err != nil || len(other.Posts) != 0 {
		t.Fatalf("someone else's list: %+v %v", other, err)
	}

	// ann's like is 8 days old: out of the 7 days
	_, err = testApp.DB.Exec(ctx, `UPDATE post_likes SET created_at = now() - interval '8 days' WHERE post_id=$1 AND customer_id=$2`, id, ann)
	noErr(t, err)
	want("an old like", 6) // 3 + 2 + 0.2 + bob's like 1
	// the window at 30 days: it counts again
	heatRules(t, func(r *app.HeatRules) { r.WindowDays = 30 })
	want("a longer window", 7)

	// a store's post has a heat too, shown in its own list
	sp := storePost(t, s, "本周新品 "+word("s"))
	if st := plazaState(t, sp); st != "in" {
		t.Fatalf("the store's post is not in the plaza: %s", st)
	}
	did(t, "like", sp, []int64{ann, fay})
	if h, _ := heatOf(t, sp); h != 2 {
		t.Fatalf("the store's post: %d", h)
	}
	list, err := testApp.StorePosts(ctx, s.branchID, 0, "", 0)
	noErr(t, err)
	if !list.Heat || len(list.Posts) != 1 || list.Posts[0].Heat != 2 {
		t.Fatalf("the store's list: %+v", list.Posts)
	}

	// 31 days after it went out a post has no heat
	_, err = testApp.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '31 days' WHERE id=$1`, id)
	noErr(t, err)
	want("after 30 days", 0)
	if d, err := testApp.HeatPostOf(ctx, id); err != nil || d.Live {
		t.Fatalf("an old post still live: %+v %v", d, err)
	}

	// switched off: no post keeps a heat, nobody is shown one
	heatRules(t, func(r *app.HeatRules) { r.Mode = "off" })
	if h, _ := heatOf(t, sp); h != 0 {
		t.Fatalf("switched off, the store's post kept %d", h)
	}
	if mine, err := testApp.MyHeatOf(ctx, writer); err != nil || mine.On {
		t.Fatalf("switched off: %+v %v", mine, err)
	}
	if list, err := testApp.StorePosts(ctx, s.branchID, 0, "", 0); err != nil || list.Heat || list.Posts[0].Heat != 0 {
		t.Fatalf("switched off, the store's list: %+v %v", list, err)
	}
}

// The platform's rules (§9.1): checked, saved with who changed what.
func TestHeatRules(t *testing.T) {
	need(t)
	ctx := context.Background()
	admin := adminActor(t)
	rules := heatRules(t, nil)
	if rules.Mode != "watch" || len(rules.Tiers) != 3 || rules.Tiers[0] != (app.HeatTier{Heat: 100, Km: 100, Gate: "auto"}) ||
		rules.Tiers[2] != (app.HeatTier{Heat: 1000, Km: 1000, Gate: "review"}) || rules.WindowDays != 7 || rules.NewFactor != 0.5 ||
		rules.Points["like"] != 1 || rules.Points["comment"] != 3 || rules.Points["share"] != 2 || rules.Points["open"] != 0.2 || rules.Points["report"] != -10 {
		t.Fatalf("the defaults: %+v", rules)
	}
	bad := func(name string, mod func(*app.HeatRules)) {
		t.Helper()
		r := rules
		r.Points = map[string]float64{}
		for k, v := range rules.Points {
			r.Points[k] = v
		}
		r.Tiers = append([]app.HeatTier{}, rules.Tiers...)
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
	bad("an unknown switch", func(r *app.HeatRules) { r.Mode = "maybe" })
	bad("four of six from afar", func(r *app.HeatRules) { r.FarMax = 4 })
	bad("more new customers than people", func(r *app.HeatRules) { r.NewShare = 101 })
	bad("no day in the city", func(r *app.HeatRules) { r.GamedDays = 0 })
	bad("points below 0", func(r *app.HeatRules) { r.Points["like"] = -1 })
	bad("a report that adds", func(r *app.HeatRules) { r.Points["report"] = 5 })
	bad("an unknown kind", func(r *app.HeatRules) { r.Points["poke"] = 1 })
	bad("a kind missing", func(r *app.HeatRules) { delete(r.Points, "share") })
	bad("no days", func(r *app.HeatRules) { r.WindowDays = 0 })
	bad("too many days", func(r *app.HeatRules) { r.WindowDays = 31 })
	bad("a new customer worth two", func(r *app.HeatRules) { r.NewFactor = 2 })
	bad("tiers the wrong way", func(r *app.HeatRules) { r.Tiers[1].Heat = 50 })
	bad("a tier that reaches less", func(r *app.HeatRules) { r.Tiers[1].Km = 80 })
	bad("a tier after the whole country", func(r *app.HeatRules) { r.Tiers[1] = app.HeatTier{Heat: 300, All: true, Gate: "auto"} })
	bad("a tier with no reach", func(r *app.HeatRules) { r.Tiers[0].Km = 0 })
	bad("an unknown gate", func(r *app.HeatRules) { r.Tiers[0].Gate = "later" })
	bad("seven tiers", func(r *app.HeatRules) {
		r.Tiers = nil
		for i := 1; i <= 7; i++ {
			r.Tiers = append(r.Tiers, app.HeatTier{Heat: i * 100, Km: i * 100, Gate: "auto"})
		}
	})
	bad("an unknown topic", func(r *app.HeatRules) { r.Topics = []string{"show", "gossip"} })

	// the whole country as the last tier, six tiers, no tiers at all: fine
	next := heatRules(t, func(r *app.HeatRules) {
		r.Points["comment"] = 4
		r.WindowDays = 10
		r.Tiers = []app.HeatTier{{Heat: 50, Km: 60, Gate: "auto"}, {Heat: 500, All: true, Gate: "review"}}
		r.Topics = []string{"show"}
	})
	page, err := testApp.HeatRulesOf(ctx)
	noErr(t, err)
	if page.Rules.Points["comment"] != 4 || page.Rules.WindowDays != 10 || len(page.Rules.Tiers) != 2 || !page.Rules.Tiers[1].All ||
		len(page.Rules.Topics) != 1 || page.Defaults.Points["comment"] != 3 || len(next.Tiers) != 2 {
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
	if len(changed) != 4 || !changed["points.comment"] || !changed["window_days"] || !changed["tiers"] || !changed["topics"] {
		t.Fatalf("what changed: %+v", page.Log[0].Changes)
	}
	heatRules(t, func(r *app.HeatRules) { r.Tiers = nil })
	if try, err := testApp.TryHeatRules(ctx, app.HeatRules{Mode: "on", Points: rules.Points, WindowDays: 7, NewFactor: 0.5, GamedDays: 30}); err != nil || try.Far != 0 || len(try.Alts) != 0 {
		t.Fatalf("试算 with no tiers: %+v %v", try, err)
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

// "试算" says what each city would read from further away (§9.2): a post
// past a tier reaches the cities whose circle, grown by the tier's km, holds
// it; of its own country only; "求推荐" stays at home.
func TestHeatTryCities(t *testing.T) {
	need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	heatRules(t, nil)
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
	rules := app.HeatRules{Mode: "watch", Points: map[string]float64{"like": 1, "comment": 20, "share": 2, "open": 0.2, "report": -10},
		WindowDays: 7, NewFactor: 0.5, Tiers: []app.HeatTier{{Heat: 100, Km: 100, Gate: "auto"}}, Topics: []string{"show", "new", "deal", "store"},
		FarMax: 2, GamedDays: 30}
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
	out, err := testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	// at home all three are the city's own; 150 km away, past the circle of 100 km, only the hot one is read
	if c := city(out, home); c.Own != 3 || c.Gain != 0 {
		t.Fatalf("home: %+v", c)
	}
	c := city(out, away)
	if c.Own != 0 || c.Gain != 1 || len(c.From) != 1 || c.From[0].Name != p.city || c.From[0].Posts != 1 {
		t.Fatalf("away: %+v", c)
	}
	if out.Far < 1 || out.Review != 0 {
		t.Fatalf("far %d review %d", out.Far, out.Review)
	}
	// 30 km further is not enough for 150 km
	rules.Tiers = []app.HeatTier{{Heat: 100, Km: 30, Gate: "review"}}
	out, err = testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	if c := city(out, away); c.Gain != 0 {
		t.Fatalf("30 km further: %+v", c)
	}
	if out.Review < 1 {
		t.Fatalf("a tier the platform looks at first: %d", out.Review)
	}
	// the whole country is; with "求推荐" taking part, that one too (the
	// country is one other tests use: their hot posts are read there as well)
	rules.Tiers = []app.HeatTier{{Heat: 100, All: true, Gate: "auto"}}
	out, err = testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	whole := city(out, away).Gain
	rules.Topics = append(rules.Topics, "ask")
	out, err = testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	if c := city(out, away); whole < 1 || c.Gain <= whole {
		t.Fatalf("the whole country: %d, with 求推荐 %+v", whole, c)
	}
	// another country's city reads none of it (what other tests left hot in
	// that country is read there, by "全国": only this test's city is looked for)
	abroad := placeAbroad(t, p, 0.5)
	other := newStore(t, false)
	abroad.in(t, other, 0)
	abroad.mode(t, "open", "")
	openCity(t, other, abroad)
	fromHere := func(c app.HeatTryCity) int {
		for _, f := range c.From {
			if f.Name == p.city {
				return f.Posts
			}
		}
		return 0
	}
	out, err = testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	if c := city(out, plazaOf(t, other)); c.Own != 0 || fromHere(c) != 0 {
		t.Fatalf("another country: %+v", c)
	}
	// unless the one country lets its hot posts out and the other lets them in
	// (§6.5). By a tier of kilometres, which only this test's city is within:
	// with "全国" the other tests' cities of the country are read there too,
	// and only the three with the most posts are named
	rules.Tiers = []app.HeatTier{{Heat: 100, Km: 100, Gate: "auto"}}
	rules.Countries = map[string]app.HeatCountry{p.cc: {Out: true}}
	out, err = testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	if c := city(out, plazaOf(t, other)); fromHere(c) != 0 {
		t.Fatalf("let out, not let in: %+v", c)
	}
	rules.Countries[abroad.cc] = app.HeatCountry{In: true}
	out, err = testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	near := city(out, plazaOf(t, other))
	if near.Own != 0 || fromHere(near) != 2 {
		t.Fatalf("the border open both ways: %+v", near)
	}
	// "全国" over the open border is every city there: no fewer than by kilometres
	rules.Tiers = []app.HeatTier{{Heat: 100, All: true, Gate: "auto"}}
	out, err = testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	if c := city(out, plazaOf(t, other)); c.Gain < near.Gain || c.Gain < 2 {
		t.Fatalf("the whole country over the border: %+v, by kilometres %+v", c, near)
	}
	// a country's own table: with a first tier nothing of the test reaches, its city gives none
	rules.Countries[p.cc] = app.HeatCountry{Out: true, Tiers: []app.HeatTier{{Heat: 100000, Km: 50, Gate: "auto"}}}
	out, err = testApp.TryHeatRules(ctx, rules)
	noErr(t, err)
	if c := city(out, away); fromHere(c) != 0 {
		t.Fatalf("the country's own table: %+v", c)
	}
}
