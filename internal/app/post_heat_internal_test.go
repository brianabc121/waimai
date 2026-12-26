package app

import (
	"slices"
	"strings"
	"testing"
)

// weighed is a post's counts given as the design's tables give them
// (docs/PLAZA_RECO_DESIGN.md §7.2): for each kind the people as the heat
// counts them (折算后), all of them in the post's city.
func weighed(views int, people int, w map[string]float64) *heatCounts {
	c := &heatCounts{kinds: map[string]HeatCount{}, w: map[string]*[4]float64{}, views: [4]int{views}, people: people}
	for k, v := range w {
		c.w[k] = &[4]float64{v}
	}
	return c
}

// The two samples of the design, worked out by hand (§7.2).
//
// 例一, Maria's "剁椒鱼头真的绝了", out for three days:
//
//	open           310 × 0.2 =  62
//	read           180 × 0.5 =  90
//	like            96 × 1   =  96
//	save            30 × 2   =  60
//	comment         33 × 3   =  99
//	share           15 × 2   =  30
//	follow           5 × 4   =  20
//	dislike          4 × −2  =  −8
//	points                     449
//	1,480 people met it; a reader of its kind brings 0.20 points:
//	(449 + 0.20 × 50) ÷ (1,480 + 50) = 459 ÷ 1,530 = 0.30; 0.30 ÷ 0.20 = 1.5
//	heat = 449 × 1.5 = 673.5, rounded 674
//
// 例二, 小林's "这家潮汕砂锅粥，半夜也开" in Davao, out for a day:
//
//	open  38 × 0.2 = 7.6, read 30 × 0.5 = 15, like 13, save 5 × 2 = 10,
//	comment 6 × 3 = 18, share 3 × 2 = 6, follow 1 × 4 = 4: points 73.6
//	120 people met it: (73.6 + 10) ÷ 170 = 0.49; ÷ 0.20 = 2.46, over the top: 2.0
//	heat = 73.6 × 2.0 = 147.2, rounded 147
//
// With the tiers starting at 46 · 118 · 310 that day, 147 is past the second;
// but the second asks for 30 people and 19 did more than look: it stays in
// the first.
func TestHeatSamples(t *testing.T) {
	r := defaultHeatRules()
	maria := weighed(1480, 180, map[string]float64{"open": 310, "read": 180, "like": 96, "save": 30, "comment": 33, "share": 15, "follow": 5, "dislike": 4})
	if got := r.points(maria, 0); got < 448.999 || got > 449.001 {
		t.Fatalf("例一: %v points, want 449", got)
	}
	if got := r.score(maria, 0.20); got != (heatScore{Heat: 674, Base10: 4490, Q100: 150}) {
		t.Fatalf("例一: %+v, want heat 674 = 449.0 × 1.50", got)
	}
	lin := weighed(120, 19, map[string]float64{"open": 38, "read": 30, "like": 13, "save": 5, "comment": 6, "share": 3, "follow": 1})
	if got := r.score(lin, 0.20); got != (heatScore{Heat: 147, Base10: 736, Q100: 200}) {
		t.Fatalf("例二: %+v, want heat 147 = 73.6 × 2.00", got)
	}
	cuts := []int{46, 118, 310}
	if tier := r.tierOf(147, 19, cuts); tier != 1 {
		t.Fatalf("例二 with 19 people: tier %d, want 1", tier)
	}
	if tier := r.tierOf(147, 30, cuts); tier != 2 {
		t.Fatalf("例二 with 30 people: tier %d, want 2", tier)
	}
	if tier := r.tierOf(674, 180, cuts); tier != 3 {
		t.Fatalf("例一: tier %d, want 3", tier)
	}
	// nine people: not even the first, however hot
	if tier := r.tierOf(674, 9, cuts); tier != 0 {
		t.Fatalf("nine people: tier %d", tier)
	}
}

// The quality factor and what takes points off (§7.1).
func TestHeatQuality(t *testing.T) {
	r := defaultHeatRules()
	for _, c := range []struct {
		name   string
		points float64
		views  int
		base   float64
		want   float64
	}{
		// fewer than 30 people met it: 1, neither more nor less
		{"3 readers, 3 likes", 3, 3, 0.2, 1},
		{"29 readers", 100, 29, 0.2, 1},
		// 30 readers, nothing: (0 + 10) ÷ 80 = 0.125 a reader, 0.625 of the average
		{"30 readers, nothing", 0, 30, 0.2, 0.625},
		// 450 readers, nothing: 10 ÷ 500 = 0.02, a tenth: the bottom
		{"450 readers, nothing", 0, 450, 0.2, 0.5},
		// exactly the average: 100 readers, 20 points: 30 ÷ 150 = 0.2: 1
		{"the average", 20, 100, 0.2, 1},
		// 100 readers, 80 points: 90 ÷ 150 = 0.6: 3 times, the top
		{"far above", 80, 100, 0.2, 2},
		// no average known: 1
		{"no average", 80, 100, 0, 1},
	} {
		if got := r.quality(c.points, c.views, c.base); got < c.want-1e-9 || got > c.want+1e-9 {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// 不感兴趣 takes no more than 30 in a hundred of the rest: 10 likes, 2
	// people at −2 take 4 of 10 → 3; with 100 likes they take their 4
	few := weighed(0, 0, map[string]float64{"like": 10, "dislike": 2})
	if got := r.points(few, 0); got != 7 {
		t.Errorf("a few against it: %v, want 7", got)
	}
	many := weighed(0, 0, map[string]float64{"like": 100, "dislike": 2})
	if got := r.points(many, 0); got != 96 {
		t.Errorf("two of a hundred against it: %v, want 96", got)
	}
	// a report is not capped: 10 likes and a report of weight 1.5 leave nothing
	few.reports = 1.5
	if got := r.score(few, 0.2); got.Heat != 0 || got.Base10 != 0 {
		t.Errorf("reported: %+v", got)
	}
	// only the readers from further away: 12 of them liked it (1.2 each
	// counted in already), 60 met it: 12 ÷ 60 = 0.2 a reader, the average
	far := weighed(300, 40, map[string]float64{"like": 30})
	far.w["like"] = &[4]float64{30, 12}
	far.views = [4]int{300, 60}
	if q, ok := r.stepQ(far, 1, 0.2); !ok || q < 0.999 || q > 1.001 {
		t.Errorf("the readers near it: %v %v, want 1", q, ok)
	}
	if _, ok := r.stepQ(far, 2, 0.2); ok {
		t.Error("nobody further away, yet they were asked")
	}
	if r.score(nil, 0.2) != (heatScore{Q100: 100}) {
		t.Error("nobody at all has a heat")
	}
}

// Where the tiers start (RC21, RC22): a tier worked out every night starts
// at the heat of the post at its top part of the country's posts, never
// below its floor; no tier starts below the one before.
func TestHeatCuts(t *testing.T) {
	r := defaultHeatRules()
	if got := r.cutsOf(nil); !slices.Equal(got, []int{30, 80, 200}) {
		t.Fatalf("no night yet: %v, want the floors", got)
	}
	// 1,000 posts whose highest heats are 1 to 1,000: the top 15 in a
	// hundred starts at the 150th from the top, 851; the top 5 at 951, the
	// top 1 at 991
	heats := make([]int, 1000)
	for i := range heats {
		heats[i] = i + 1
	}
	tops := topsOf(heats)
	if tops[0] != 991 || tops[4] != 951 || tops[14] != 851 || tops[99] != 1 {
		t.Fatalf("tops: 1%% %d, 5%% %d, 15%% %d, 100%% %d", tops[0], tops[4], tops[14], tops[99])
	}
	if got := r.cutsOf(tops); !slices.Equal(got, []int{851, 951, 991}) {
		t.Fatalf("cuts: %v", got)
	}
	// most posts cold: the floors hold. 300 posts, 3 of them at 500, 20 at 60, the rest at 2
	heats = heats[:0]
	for i := range 300 {
		switch {
		case i < 3:
			heats = append(heats, 500)
		case i < 23:
			heats = append(heats, 60)
		default:
			heats = append(heats, 2)
		}
	}
	tops = topsOf(heats)
	// the top 1 in a hundred is the 3rd (500), the top 5 the 15th (60), the top 15 the 45th (2)
	if tops[0] != 500 || tops[4] != 60 || tops[14] != 2 {
		t.Fatalf("tops of a quiet country: %d %d %d", tops[0], tops[4], tops[14])
	}
	if got := r.cutsOf(tops); !slices.Equal(got, []int{30, 80, 500}) {
		t.Fatalf("cuts of a quiet country: %v, want the floors and 500", got)
	}
	// one post: it is the top of everything
	if tops = topsOf([]int{7}); tops[0] != 7 || tops[99] != 7 {
		t.Fatalf("tops of one post: %v", tops[:3])
	}
	// fixed heats and kilometres, as before (brian's "热度 100 多 100 公里")
	r.Tiers = oldTiers()
	if got := r.cutsOf(tops); !slices.Equal(got, []int{100, 300, 1000}) {
		t.Fatalf("fixed tiers: %v", got)
	}
	if r.kmOf(1) != 100 || r.kmOf(3) != 1000 || r.kmOf(4) != 0 || r.tierOfKm(300) != 2 || r.tierOfKm(99) != 0 {
		t.Fatal("the kilometres of fixed tiers")
	}
	d := defaultHeatRules()
	if d.kmOf(1) != 300 || d.kmOf(2) != heatAllKm || d.kmOf(3) != heatWorldKm || d.tierOfKm(heatAllKm) != 2 || d.tierOfKm(heatWorldKm) != 3 {
		t.Fatal("the reach of 周边 / 全国 / 各地")
	}
	// a table that mixes both: a fixed tier never starts below the one before
	r.Tiers = []HeatTier{{Scope: "km", Km: 300, Auto: true, Pct: 15, Floor: 30, Gate: "auto"}, {Scope: "country", Heat: 80, Gate: "auto"}}
	hot := make([]int, 100)
	for i := range hot {
		hot[i] = 1000 - i
	}
	if got := r.cutsOf(topsOf(hot)); !slices.Equal(got, []int{986, 986}) {
		t.Fatalf("a fixed tier under one worked out: %v", got)
	}
}

// What a night works out (RC21, §7.1): a country with enough posts goes by
// its own, one with too few by all of them, and with too few anywhere
// nothing is said.
func TestHeatNightOf(t *testing.T) {
	var samples []heatSample
	// PH: 6 notes (600 readers, 150 points: 0.25 a reader) and 2 store posts
	for i := range 6 {
		samples = append(samples, heatSample{country: "PH", form: "note", top: 10 * (i + 1), points: 25, views: 100})
	}
	for range 2 {
		samples = append(samples, heatSample{country: "PH", form: "store", top: 5, points: 10, views: 100})
	}
	// TH: 2 notes (400 readers, 20 points), one of them with points below nothing
	samples = append(samples, heatSample{country: "TH", form: "note", top: 100, points: 20, views: 200},
		heatSample{country: "TH", form: "note", top: 0, points: -5, views: 200})
	n := heatNightOf(samples, 6)
	// PH has 8 posts: its own tops; TH has 2: all 10 posts'
	if n.src["PH"] != "own" || n.posts["PH"] != 8 || n.tops["PH"][0] != 60 || n.tops["PH"][99] != 5 {
		t.Fatalf("PH: %s %d %v", n.src["PH"], n.posts["PH"], n.tops["PH"][:2])
	}
	if n.src["TH"] != "all" || n.posts["TH"] != 2 || n.tops["TH"][0] != 100 || n.src[""] != "own" || n.posts[""] != 10 {
		t.Fatalf("TH: %s %d; all: %s %d", n.src["TH"], n.posts["TH"], n.src[""], n.posts[""])
	}
	// notes: PH 150 ÷ 600 = 0.25 of its own 6; TH has 2, all 8 notes: 170 ÷ 1,000 = 0.17
	if b := n.bases[[2]string{"PH", "note"}]; b.src != "own" || b.base != 0.25 || b.posts != 6 || b.views != 600 {
		t.Fatalf("PH notes: %+v", b)
	}
	if b := n.bases[[2]string{"TH", "note"}]; b.src != "all" || b.base != 0.17 || b.posts != 2 {
		t.Fatalf("TH notes: %+v", b)
	}
	// store posts: 2 anywhere, too few: nothing said; videos: none
	if b := n.bases[[2]string{"PH", "store"}]; b.src != "none" || b.base != 0 {
		t.Fatalf("PH stores: %+v", b)
	}
	if b := n.bases[[2]string{"", "video"}]; b.src != "none" {
		t.Fatalf("videos: %+v", b)
	}
	// read back as the worker does: PH's own, TH by all, a country never
	// seen by all, and what was not said by the rules' own number
	r := defaultHeatRules()
	e := n.env(r)
	if e.base("PH", "note") != 0.25 || e.base("TH", "note") != 0.17 || e.base("VN", "note") != 0.17 || e.base("PH", "store") != r.BaseDefault {
		t.Fatalf("read back: %v %v %v %v", e.base("PH", "note"), e.base("TH", "note"), e.base("VN", "note"), e.base("PH", "store"))
	}
	// PH's top 15 in a hundred of 8 posts is the 2nd, 50; top 5 and 1 the first, 60: under the floors of 80 and 200
	if got := e.cuts("PH"); !slices.Equal(got, []int{50, 80, 200}) {
		t.Fatalf("PH's tiers: %v", got)
	}
	// with too few posts everywhere: floors and the rules' average
	n = heatNightOf(samples, 200)
	e = n.env(r)
	if n.src["PH"] != "none" || n.src[""] != "none" || len(n.tops["PH"]) != 0 || !slices.Equal(e.cuts("PH"), []int{30, 80, 200}) || e.base("PH", "note") != 0.2 {
		t.Fatalf("too few posts: %v %v %v", n.src, e.cuts("PH"), e.base("PH", "note"))
	}
	// nothing at all: the platform's line is still there
	if n = heatNightOf(nil, 200); n.src[""] != "none" || n.posts[""] != 0 {
		t.Fatalf("no posts: %+v", n)
	}
}

// Which tables of tiers can be saved (RC22).
func TestHeatTierCheck(t *testing.T) {
	auto := func(scope string, km, pct, floor, people int) HeatTier {
		return HeatTier{Scope: scope, Km: km, Auto: true, Pct: pct, Floor: floor, People: people, Gate: "auto"}
	}
	fixed := func(scope string, km, heat, people int) HeatTier {
		return HeatTier{Scope: scope, Km: km, Heat: heat, People: people, Gate: "auto"}
	}
	for _, c := range []struct {
		name  string
		tiers []HeatTier
		ok    bool
	}{
		{"the defaults", defaultHeatRules().Tiers, true},
		{"none", nil, true},
		{"fixed heats and kilometres", oldTiers(), true},
		{"six tiers", []HeatTier{fixed("km", 50, 10, 0), fixed("km", 100, 20, 0), fixed("km", 300, 30, 0), fixed("km", 1000, 40, 0),
			fixed("country", 0, 50, 0), fixed("world", 0, 60, 0)}, true},
		{"seven tiers", []HeatTier{fixed("km", 50, 10, 0), fixed("km", 100, 20, 0), fixed("km", 300, 30, 0), fixed("km", 1000, 40, 0),
			fixed("km", 2000, 45, 0), fixed("country", 0, 50, 0), fixed("world", 0, 60, 0)}, false},
		{"both kinds", []HeatTier{auto("km", 300, 15, 30, 10), fixed("country", 0, 80, 30)}, true},
		{"a tier after everywhere", []HeatTier{fixed("world", 0, 10, 0), fixed("country", 0, 20, 0)}, false},
		{"two tiers of the whole country", []HeatTier{fixed("country", 0, 10, 0), fixed("country", 0, 20, 0)}, false},
		{"a tier that reaches less", []HeatTier{fixed("km", 300, 10, 0), fixed("km", 100, 20, 0)}, false},
		{"heats the wrong way", []HeatTier{fixed("km", 100, 20, 0), fixed("km", 300, 10, 0)}, false},
		{"parts the wrong way", []HeatTier{auto("km", 300, 5, 30, 0), auto("country", 0, 15, 80, 0)}, false},
		{"floors the wrong way", []HeatTier{auto("km", 300, 15, 80, 0), auto("country", 0, 5, 30, 0)}, false},
		{"fewer people further out", []HeatTier{fixed("km", 100, 10, 30), fixed("km", 300, 20, 10)}, false},
		{"kilometres with no number", []HeatTier{fixed("km", 0, 10, 0)}, false},
		{"the whole country with kilometres", []HeatTier{fixed("country", 100, 10, 0)}, false},
		{"an unknown scope", []HeatTier{fixed("moon", 0, 10, 0)}, false},
		{"worked out, with a fixed heat too", []HeatTier{{Scope: "km", Km: 100, Auto: true, Pct: 15, Floor: 30, Heat: 50, Gate: "auto"}}, false},
		{"worked out from no part", []HeatTier{auto("km", 100, 0, 30, 0)}, false},
		{"fixed at nothing", []HeatTier{fixed("km", 100, 0, 0)}, false},
		{"an unknown gate", []HeatTier{{Scope: "km", Km: 100, Heat: 10, Gate: "later"}}, false},
	} {
		if err := checkHeatTiers(c.tiers); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if err := defaultHeatRules().check(); err != nil {
		t.Fatalf("the defaults cannot be saved: %v", err)
	}
	// 简体 and 繁体 cross borders as one; a country can stay out either way
	r := defaultHeatRules()
	r.Countries = map[string]HeatCountry{"AA": {OutOff: true}, "BB": {InOff: true}}
	for _, c := range []struct {
		from, to string
		want     bool
	}{{"PH", "TH", true}, {"AA", "TH", false}, {"TH", "AA", true}, {"TH", "BB", false}, {"BB", "TH", true}, {"AA", "AA", true}, {"", "TH", false}} {
		if got := r.crosses(c.from, c.to); got != c.want {
			t.Errorf("%s to %s: %v", c.from, c.to, got)
		}
	}
	if !slices.Equal(r.outOff(), []string{"AA"}) {
		t.Errorf("who keeps their posts in: %v", r.outOff())
	}
}

// A comment's letters (§7.1): emoji and marks are none.
func TestCommentChars(t *testing.T) {
	for body, want := range map[string]int{"好": 1, "好吃！！！": 2, "👍👍👍👍👍👍": 0, "看着不错，明天去": 7, "ok!!": 2, "nice place 123": 12, "": 0, "。。。。。。": 0} {
		if got := commentChars(body); got != want {
			t.Errorf("%q: %d letters, want %d", body, got, want)
		}
	}
	if got := commentChars("好" + strings.Repeat("字", 300)); got != 100 {
		t.Errorf("a long comment: %d", got)
	}
	// where a follow button was pressed
	for src, want := range map[string]int64{"post:12": 12, "post": 0, "post:x": 0, "card:12": 0, "post:-3": 0, "": 0} {
		if got := followPost(src); got != want {
			t.Errorf("followPost(%q) = %d, want %d", src, got, want)
		}
	}
	if followSource("post:12") != "post" || followSource("poke:1") != "" || followSource("card") != "card" {
		t.Error("followSource")
	}
}
