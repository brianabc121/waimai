package app

import (
	"math"
	"strings"
	"testing"
	"time"
)

// How strong a reader's interests are and what a post is to them
// (docs/PLAZA_RECO_DESIGN.md §8.2–§8.4), by the design's own numbers,
// worked out by hand.

// §8.4: 阿杰 reads 火锅烧烤 (32 in the long ledger, 12 in the recent one),
// 探店 (30, 10) and 夜宵小吃 (20, 8); the word he reads most has 22 and 9.
// He opens (+1), reads (+2) and likes (+3) a post of 周末去哪 and 育儿上学
// about "Tagaytay" and "一日游": 6 on each, in both ledgers, and the like
// is the heaviest thing of this sitting (1.0).
//
//	周末去哪   long 6 ÷ 32 = 0.1875   recent 6 ÷ 12 = 0.5      now 1.0
//	          0.4 × 0.1875 + 0.4 × 0.5 + 0.2 × 1.0            = 0.475   (the design's 0.48)
//	Tagaytay  long 6 ÷ 22 = 0.2727   recent 6 ÷ 9 = 0.6667    now 1.0
//	          0.4 × 0.2727 + 0.4 × 0.6667 + 0.2 × 1.0         = 0.5758  (0.58)
//	火锅烧烤   0.4 × 1 + 0.4 × 1 + 0                            = 0.8
//	探店      0.4 × 30 ÷ 32 + 0.4 × 10 ÷ 12                    = 0.7083
//
// No tag is past 40% of them all (32 of 94, 12 of 42), so none is capped.
//
// A post of 周末去哪 about "Tagaytay" and "景观餐厅", which 12 of the 45 who
// liked the first one liked too, of 30 who liked it: alike 12 ÷ √(45 × 30)
// = 0.3266.
//
//	fit     0.5 × 0.475 + 0.3 × 0.5758 + 0.2 × 0.3266          = 0.4756  (0.48)
//	liking  0.6 + 1.6 × 0.4756                                 = 1.3609  (1.37 from the rounded 0.48)
//	score   quality 1.3 × 1.3609 × fresh 0.7937 (16 h) × 1.5   = 2.106   (2.11)
//	before  1.3 × 0.6 × 0.7937 × 1.5                           = 0.929   (0.92)
//
// Where nobody alike is known, the tags and the words share its part:
//
//	fit     (0.5 × 0.475 + 0.3 × 0.5758) ÷ 0.8                 = 0.5128
//
// Keywords the rules found add and never take (§25.9); nobody alike known:
//
//	火锅烧烤 about "景观餐厅", which he has not met
//	  the model's words   (0.5 × 0.8 + 0.3 × 0) ÷ 0.8          = 0.5
//	  the rules' words    0 says less than 0.8: left out       = 0.8
//	火锅烧烤 about "Tagaytay"
//	  the model's words   (0.5 × 0.8 + 0.3 × 0.5758) ÷ 0.8     = 0.7159
//	  the rules' words    0.5758 says less than 0.8: left out  = 0.8
//	周末去哪 about "Tagaytay"
//	  either              0.5758 says more than 0.475          = 0.5128
//	火锅烧烤 about "景观餐厅", alike 0.3266
//	  the model's words   0.5 × 0.8 + 0.3 × 0 + 0.2 × 0.3266   = 0.4653
//	  the rules' words    (0.5 × 0.8 + 0.2 × 0.3266) ÷ 0.7     = 0.6647
//	no tag, about "Tagaytay", the rules' words: all there is   = 0.5758
func TestTasteSample(t *testing.T) {
	r := defaultRecoRules()
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.0006 }
	const hotpot, eatout, snacks, weekend, kids = 4, 1, 6, 21, 18
	const topWord, tagaytay, dayTrip, viewDining = 900, 901, 902, 903
	before := []tasteLine{
		{Kind: "tag", Ref: hotpot, Long: 32, Recent: 12}, {Kind: "tag", Ref: eatout, Long: 30, Recent: 10}, {Kind: "tag", Ref: snacks, Long: 20, Recent: 8},
		{Kind: "kw", Ref: topWord, Long: 22, Recent: 9},
	}
	after := append(append([]tasteLine{}, before...),
		tasteLine{Kind: "tag", Ref: weekend, Long: 6, Recent: 6, Now: 1}, tasteLine{Kind: "tag", Ref: kids, Long: 6, Recent: 6, Now: 1},
		tasteLine{Kind: "kw", Ref: tagaytay, Long: 6, Recent: 6, Now: 1}, tasteLine{Kind: "kw", Ref: dayTrip, Long: 6, Recent: 6, Now: 1})
	was, is := r.tasteFrom(before), r.tasteFrom(after)
	if was.Tags[weekend] != 0 || was.Kws[tagaytay] != 0 {
		t.Fatalf("before the like: 周末去哪 %v, Tagaytay %v", was.Tags[weekend], was.Kws[tagaytay])
	}
	for name, c := range map[string][2]float64{"周末去哪": {is.Tags[weekend], 0.475}, "Tagaytay": {is.Kws[tagaytay], 0.5758},
		"火锅烧烤": {is.Tags[hotpot], 0.8}, "探店": {is.Tags[eatout], 0.7083}} {
		if !near(c[0], c[1]) {
			t.Errorf("%s: strength %v, want %v", name, c[0], c[1])
		}
	}
	// his strongest three (RC82): 火锅烧烤, 探店, and 夜宵小吃 (0.4 × 20 ÷ 32 + 0.4 × 8 ÷ 12 = 0.5167) before 周末去哪 (0.475)
	if len(is.Top) < 4 || is.Top[0] != hotpot || is.Top[1] != eatout || is.Top[2] != snacks || is.Top[3] != kids {
		t.Fatalf("his strongest: %v", is.Top)
	}
	post := recoCand{Ring: "city", Q: 1.3, Life: "normal", Km: 12, Tags: []recoTagW{{weekend, 1}}, Kws: []int64{tagaytay, viewDining}}
	fit, best, strength := is.fit(r, post.Tags, post.Kws, false, 12/math.Sqrt(45*30))
	if !near(fit, 0.4756) || best != weekend || !near(strength, 0.475) {
		t.Fatalf("fit %v (0.4756), by tag %d (%d) at %v", fit, best, weekend, strength)
	}
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	post.At = now.Add(-16 * time.Hour).Unix()
	post.Like = r.LikeBase + r.LikeBy*fit
	if !near(post.Like, 1.3609) || !near(r.score(post, now), 2.1063) {
		t.Fatalf("after the like: liking %v (1.3609), score %v (2.106)", post.Like, r.score(post, now))
	}
	post.Like = was.liking(r, post)
	if !near(post.Like, 0.6) || !near(r.score(post, now), 0.9286) {
		t.Fatalf("before the like: liking %v (0.6), score %v (0.929)", post.Like, r.score(post, now))
	}
	// nobody alike known: 0.5128, and liking 0.6 + 1.6 × 0.5128 = 1.4205
	if fit, _, _ := is.fit(r, post.Tags, post.Kws, false, -1); !near(fit, 0.5128) {
		t.Fatalf("fit without people alike: %v (0.5128)", fit)
	}
	if l := is.liking(r, post); !near(l, 1.4205) {
		t.Fatalf("liking without people alike: %v (1.4205)", l)
	}
	// what the rules found adds and never takes
	hot, wk := []recoTagW{{hotpot, 1}}, []recoTagW{{weekend, 1}}
	for _, c := range []struct {
		name  string
		tags  []recoTagW
		kws   []int64
		plus  bool
		alike float64
		want  float64
	}{
		{"火锅烧烤 and a word not met, the model's", hot, []int64{viewDining}, false, -1, 0.5},
		{"火锅烧烤 and a word not met, the rules'", hot, []int64{viewDining}, true, -1, 0.8},
		{"火锅烧烤 and Tagaytay, the model's", hot, []int64{tagaytay}, false, -1, 0.7159},
		{"火锅烧烤 and Tagaytay, the rules'", hot, []int64{tagaytay}, true, -1, 0.8},
		{"周末去哪 and Tagaytay, the model's", wk, []int64{tagaytay}, false, -1, 0.5128},
		{"周末去哪 and Tagaytay, the rules'", wk, []int64{tagaytay}, true, -1, 0.5128},
		{"with people alike, the model's", hot, []int64{viewDining}, false, 0.3266, 0.4653},
		{"with people alike, the rules'", hot, []int64{viewDining}, true, 0.3266, 0.6647},
		{"no tag, the rules'", nil, []int64{tagaytay}, true, -1, 0.5758},
		{"no tag and a word not met, the rules'", nil, []int64{viewDining}, true, -1, 0},
	} {
		if fit, _, _ := is.fit(r, c.tags, c.kws, c.plus, c.alike); !near(fit, c.want) {
			t.Errorf("%s: fit %v, want %v", c.name, fit, c.want)
		}
	}
	// and the liking of a candidate goes by whose words they are
	cand := recoCand{Tags: hot, Kws: []int64{viewDining}}
	if l := is.liking(r, cand); !near(l, 0.6+1.6*0.5) {
		t.Errorf("the model's words: liking %v (1.4)", l)
	}
	cand.KwPlus = true
	if l := is.liking(r, cand); !near(l, 0.6+1.6*0.8) {
		t.Errorf("the rules' words: liking %v (1.88)", l)
	}
	// a post with no tag and no word fits nothing: the least liking; and a
	// reader nothing is known of likes every post the same
	if l := is.liking(r, recoCand{}); !near(l, 0.6) {
		t.Fatalf("a post of no kind: %v (0.6)", l)
	}
	if l := r.tasteFrom(nil).liking(r, post); l != 1 {
		t.Fatalf("a reader nothing is known of: %v (1)", l)
	}
	var nobody *taste
	if l := nobody.liking(r, post); l != 1 {
		t.Fatalf("a reader not signed in: %v (1)", l)
	}
}

// The rest of liking (§8.3), each by hand. The reader's one tag is as
// strong as can be without anything done in this sitting: 0.4 + 0.4 = 0.8.
//
//	a post of the tag alone                 0.6 + 1.6 × 0.8        = 1.88   (the design's 阿杰 and post A)
//	its writer followed                     1.88 + 0.5             = 2.38
//	its writer answered to before           1.88 + 0.3             = 2.18
//	both: the larger one                    1.88 + 0.5             = 2.38
//	a video, for one who likes videos       1.88 + 0.2             = 2.08
//	of a kind asked to see less of: the tag counts for nothing     0.6 × 0.3 = 0.18
//	half of that kind, half of another he likes as much: fit 0.8 × 0.5 = 0.4 → 1.24 × 0.3 = 0.372
//	of a kind passed over in this sitting   1.88 × 0.7             = 1.316
//	a tag half the post's, the other unknown: fit 0.8 × 0.5 = 0.4  → 0.6 + 1.6 × 0.4 = 1.24
//	the most there is: fit 1, followed, the form liked             0.6 + 1.6 + 0.5 + 0.2 = 2.9
func TestTasteLiking(t *testing.T) {
	r := defaultRecoRules()
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.0006 }
	mk := func() *taste { return r.tasteFrom([]tasteLine{{Kind: "tag", Ref: 4, Long: 32, Recent: 12}}) }
	c := recoCand{Who: "c7", Tags: []recoTagW{{4, 1}}}
	ts := mk()
	if l := ts.liking(r, c); !near(l, 1.88) {
		t.Fatalf("of his tag: %v (1.88)", l)
	}
	ts.Follows["c7"] = true
	if l := ts.liking(r, c); !near(l, 2.38) {
		t.Fatalf("followed: %v (2.38)", l)
	}
	ts.Known["c7"] = true
	if l := ts.liking(r, c); !near(l, 2.38) {
		t.Fatalf("followed and known: %v (2.38)", l)
	}
	ts = mk()
	ts.Known["c7"] = true
	if l := ts.liking(r, c); !near(l, 2.18) {
		t.Fatalf("known: %v (2.18)", l)
	}
	ts = mk()
	ts.Video = true
	video := c
	video.Video = true
	if l, plain := ts.liking(r, video), ts.liking(r, c); !near(l, 2.08) || !near(plain, 1.88) {
		t.Fatalf("a video for one who likes them: %v (2.08), a picture %v (1.88)", l, plain)
	}
	ts = mk()
	ts.Muted[4] = true
	if l := ts.liking(r, c); !near(l, 0.18) {
		t.Fatalf("asked to see less of: %v (0.18)", l)
	}
	two := r.tasteFrom([]tasteLine{{Kind: "tag", Ref: 4, Long: 32, Recent: 12, Muted: true}, {Kind: "tag", Ref: 9, Long: 32, Recent: 12}})
	if l := two.liking(r, recoCand{Tags: []recoTagW{{4, 0.5}, {9, 0.5}}}); !near(l, 0.372) {
		t.Fatalf("half of a kind asked to see less of: %v (0.372)", l)
	}
	if _, best, _ := two.fit(r, []recoTagW{{4, 0.5}, {9, 0.5}}, nil, false, -1); best != 9 {
		t.Fatalf("the card does not give a kind asked to see less of as its reason: %d", best)
	}
	ts = mk()
	ts.Slow[4] = true
	if l := ts.liking(r, c); !near(l, 1.316) {
		t.Fatalf("passed over in this sitting: %v (1.316)", l)
	}
	if l := mk().liking(r, recoCand{Tags: []recoTagW{{4, 0.5}, {9, 0.5}}}); !near(l, 1.24) {
		t.Fatalf("half of his tag: %v (1.24)", l)
	}
	ts = r.tasteFrom([]tasteLine{{Kind: "tag", Ref: 4, Long: 32, Recent: 12, Now: 1}})
	ts.Follows["c7"], ts.Picture = true, true
	if l := ts.liking(r, c); !near(l, 2.9) {
		t.Fatalf("the most: %v (2.9)", l)
	}
	// what one asked to see less of holds where nothing else is known of them
	only := r.tasteFrom([]tasteLine{{Kind: "tag", Ref: 4, Muted: true}})
	if l, other := only.liking(r, c), only.liking(r, recoCand{Tags: []recoTagW{{9, 1}}}); !near(l, 0.3) || other != 1 {
		t.Fatalf("less of a kind, nothing else known: %v (0.3), another kind %v (1)", l, other)
	}

	// §8.3's table: post A (of the city, quality 1.4, out 6 hours) and post
	// B (from another country, quality 1.6, out 3 days, of use for ever)
	//	阿杰     A fits 0.8 → 1.88   1.4 × 1.88 × 0.917 × 1.5 = 3.62    B fits 0.1 → 0.76   1.6 × 0.76 × 0.743 × 0.8 = 0.72
	//	陈太太   A fits 0.1 → 0.76   1.4 × 0.76 × 0.917 × 1.5 = 1.46    B fits 0.9 → 2.04   1.6 × 2.04 × 0.743 × 0.8 = 1.94
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	a := recoCand{Ring: "city", Q: 1.4, At: now.Add(-6 * time.Hour).Unix(), Life: "normal", Km: 12}
	b := recoCand{Ring: "world", Q: 1.6, At: now.Add(-72 * time.Hour).Unix(), Life: "ever", Km: -1}
	for _, c := range []struct {
		who        string
		fitA, fitB float64
		a, b       float64
	}{{"阿杰", 0.8, 0.1, 3.62, 0.72}, {"陈太太", 0.1, 0.9, 1.46, 1.94}} {
		a.Like, b.Like = r.LikeBase+r.LikeBy*c.fitA, r.LikeBase+r.LikeBy*c.fitB
		if sa, sb := r.score(a, now), r.score(b, now); math.Abs(sa-c.a) > 0.006 || math.Abs(sb-c.b) > 0.006 || (sa > sb) != (c.a > c.b) {
			t.Fatalf("%s: A %v (%v), B %v (%v)", c.who, sa, c.a, sb, c.b)
		}
	}
}

// One tag is no more than 40% of a reader's interests (RC44). 火锅烧烤 300
// with four others of 25, 20, 10 and 6: 361 in all, of which 40% is 144.4,
// and the others are measured against that, not against 300 (in the long
// ledger alone here, which is 0.4 of a strength):
//
//	火锅烧烤   0.4 × 1                  = 0.4
//	the 25    0.4 × 25 ÷ 144.4         = 0.0693   (not 0.4 × 25 ÷ 300 = 0.0333)
//	the 6     0.4 × 6 ÷ 144.4          = 0.0166
//
// A reader with one tag alone has it whole; and words are never capped.
func TestTasteCap(t *testing.T) {
	r := defaultRecoRules()
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.0006 }
	ts := r.tasteFrom([]tasteLine{{Kind: "tag", Ref: 1, Long: 300}, {Kind: "tag", Ref: 2, Long: 25}, {Kind: "tag", Ref: 3, Long: 20},
		{Kind: "tag", Ref: 4, Long: 10}, {Kind: "tag", Ref: 5, Long: 6}, {Kind: "kw", Ref: 1, Long: 300}, {Kind: "kw", Ref: 2, Long: 25}})
	if !near(ts.Tags[1], 0.4) || !near(ts.Tags[2], 0.0693) || !near(ts.Tags[5], 0.0166) {
		t.Fatalf("capped: %v (0.4), %v (0.0693), %v (0.0166)", ts.Tags[1], ts.Tags[2], ts.Tags[5])
	}
	if !near(ts.Kws[2], 0.0333) {
		t.Fatalf("a word is measured against the strongest word as it is: %v (0.0333)", ts.Kws[2])
	}
	if one := r.tasteFrom([]tasteLine{{Kind: "tag", Ref: 1, Long: 3, Recent: 3}}); !near(one.Tags[1], 0.8) {
		t.Fatalf("one tag alone: %v (0.8)", one.Tags[1])
	}
	// more of the city, or more from everywhere (RC12)
	local, wide := r.forReader(&taste{Mix: "local"}), r.forReader(&taste{Mix: "wide"})
	if local.LocalOf6 != 5 || local.Dist["city"] != 2.0 || local.Dist["world"] != 0.5 || wide.LocalOf6 != 1 || wide.Dist["city"] != 1.2 || wide.Dist["world"] != 1.0 {
		t.Fatalf("local %d %v, wide %d %v", local.LocalOf6, local.Dist, wide.LocalOf6, wide.Dist)
	}
	if even := r.forReader(&taste{Mix: "even"}); even.LocalOf6 != 3 || even.Dist["city"] != 1.5 {
		t.Fatalf("even: %d %v", even.LocalOf6, even.Dist)
	}
}

// "换换口味" (RC63) and a place for each of the reader's strongest tags
// (RC82), in the mixing. All are the city's own and went out now, so the
// score is quality × liking × 1.5.
func TestRecoMixTaste(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	r := defaultRecoRules()
	id := int64(0)
	names := map[int64]string{}
	// n posts of a tag by n writers: name is what the shape shows them as
	list := func(n int, name string, tag int64, q, like float64, out bool) []recoCand {
		var cs []recoCand
		for i := 0; i < n; i++ {
			id++
			names[id] = name
			cs = append(cs, recoCand{ID: id, Who: "c" + name + string(rune('a'+i)), Src: "city", Ring: "city", Q: q, At: now.Unix(), Life: "normal", Km: -1,
				Like: like, Out: out, Tags: []recoTagW{{tag, 1}}})
		}
		return cs
	}
	shape := func(cs []recoCand) string {
		var b strings.Builder
		for _, c := range cs {
			b.WriteString(names[c.ID])
			if c.Fresh {
				b.WriteString("*")
			}
		}
		return b.String()
	}
	// twelve posts he likes (A, liking 1.88), two of a kind he never read
	// and that are good (X, quality 1.4, liking 0.6: 1.26 against 2.82),
	// two of such a kind that are not good enough (Y, quality 1.2)
	cands := append(append(list(12, "A", 1, 1, 1.88, false), list(2, "X", 7, 1.4, 0.6, true)...), list(2, "Y", 8, 1.2, 0.6, true)...)
	opt := recoMixOpt{FarMax: 2, FreshSlots: 1, FreshQ: 1.3}
	// without the place they come last; A is a tag of its own post only
	// here, so that no two of a tag in a row holds them back
	for i := range cands {
		cands[i].Tag = 0
	}
	plain, _ := recoMix(r, cands, nil, 10, now, recoMixOpt{FarMax: 2})
	if shape(plain) != "AAAAAAAAAA" {
		t.Fatalf("no place kept: %s", shape(plain))
	}
	// with it, the fifth of the batch is the better of the two X, and no more than one a batch
	got, _ := recoMix(r, cands, nil, 10, now, opt)
	if shape(got) != "AAAAX*AAAAA" {
		t.Fatalf("换换口味 at the fifth place: %s (AAAAX*AAAAA)", shape(got))
	}
	next, _ := recoMix(r, cands, got, 10, now, opt)
	// the next batch has three A left: then the rest come by their score,
	// like any other post (the place is from the fifth of a batch on)
	if shape(next) != "AAAXYY" {
		t.Fatalf("the next batch: %s (AAAXYY)", shape(next))
	}
	// under a topic or words looked for there is no such place
	if got, _ := recoMix(r, cands, nil, 10, now, recoMixOpt{FarMax: 2, FreshSlots: 1, FreshQ: 1.3, Plain: true}); shape(got) != "AAAAAAAAAA" {
		t.Fatalf("under a topic: %s", shape(got))
	}

	// RC82: his three strongest tags are 1, 2 and 3. Thirty posts of tag 1
	// score most, two of tag 2 and two of tag 3 least: by the score alone
	// the first twenty would all be of tag 1. Each of the three has one in
	// any twenty: the twentieth is of tag 2, the next of tag 3.
	id, names = 0, map[int64]string{}
	cands = append(append(list(30, "A", 1, 1, 1.88, false), list(2, "B", 2, 1, 0.7, false)...), list(2, "C", 3, 1, 0.65, false)...)
	for i := range cands {
		cands[i].Tag = 0
	}
	top := recoMixOpt{FarMax: 2, TopTags: []int64{1, 2, 3}}
	var shown []recoCand
	for len(shown) < 30 {
		got, _ := recoMix(r, cands, shown, 10, now, top)
		shown = append(shown, got...)
	}
	if s := shape(shown); s != strings.Repeat("A", 19)+"BC"+strings.Repeat("A", 9) {
		t.Fatalf("each of the three strongest in any twenty: %s", s)
	}
	none, _ := recoMix(r, cands, nil, 30, now, recoMixOpt{FarMax: 2})
	if shape(none) != strings.Repeat("A", 30) {
		t.Fatalf("by the score alone: %s", shape(none))
	}
}
