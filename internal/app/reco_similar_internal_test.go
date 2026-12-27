package app

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

// "喜欢这条的人还喜欢" and 相关追推 (docs/PLAZA_RECO_DESIGN.md RC79–RC81),
// by numbers worked out by hand (the table of §25.7).

// How alike two posts are: the people who liked both ÷ √(who liked the one
// × who liked the other).
func TestAlikeSample(t *testing.T) {
	r := defaultRecoRules()
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.00006 }
	whole := func(n int) []simBoth { return make([]simBoth, n) }
	// §8.4's two posts: of the 45 who liked "一日游" 12 liked "火山湖" as
	// well, which 30 liked: 12 ÷ √(45 × 30) = 12 ÷ 36.7423 = 0.3266
	if got := r.alikeOf(45, 30, whole(12)); !near(got, 0.3266) {
		t.Fatalf("12 of 45 and 30: %v, want 0.3266", got)
	}
	// fewer than three who liked both say nothing
	if got := r.alikeOf(45, 30, whole(2)); got != 0 {
		t.Fatalf("two who liked both: %v, want nothing", got)
	}
	// five liked both, three of whom follow each other: 3 × 0.5 + 2 = 3.5
	// of 10 and 14: 3.5 ÷ √140 = 3.5 ÷ 11.8322 = 0.2958
	circle := []simBoth{{Circle: true}, {Circle: true}, {Circle: true}, {}, {}}
	if got := r.alikeOf(10, 14, circle); !near(got, 0.2958) {
		t.Fatalf("three friends and two others: %v, want 0.2958", got)
	}
	// four friends alone: 4 × 0.5 = 2, fewer than three
	if got := r.alikeOf(10, 14, []simBoth{{Circle: true}, {Circle: true}, {Circle: true}, {Circle: true}}); got != 0 {
		t.Fatalf("four friends: %v, want nothing", got)
	}
	// six liked both, four of them new customers: 4 × 0.5 + 2 = 4. The one
	// post was liked by 20 people of whom those four are new: 16 + 4 × 0.5
	// = 18; the other by 9: 5 + 2 = 7. 4 ÷ √(18 × 7) = 4 ÷ 11.2250 = 0.3563
	fresh := []simBoth{{New: true}, {New: true}, {New: true}, {New: true}, {}, {}}
	if got := r.alikeOf(18, 7, fresh); !near(got, 0.3563) {
		t.Fatalf("four new customers and two others: %v, want 0.3563", got)
	}
	// new and of a circle: a quarter each; eight of them are two people
	var both []simBoth
	for i := 0; i < 8; i++ {
		both = append(both, simBoth{New: true, Circle: true})
	}
	if got := r.alikeOf(4, 4, both); got != 0 {
		t.Fatalf("eight new friends: %v, want nothing", got)
	}
	// the same three people liked both and no one else: as alike as can be
	if got := r.alikeOf(3, 3, whole(3)); got != 1 {
		t.Fatalf("the same three: %v, want 1", got)
	}
}

// Who of some people is of a circle among them.
func TestSimCircles(t *testing.T) {
	// 1 and 2 follow each other; 3 and 4 are in group 7; 5 is in group 6,
	// which none of the others is in, and follows 9 (who follows back but
	// is not one of them); 6 knows no one
	mutual := map[int64][]int64{1: {2}, 2: {1}, 5: {9}}
	groups := map[int64][]int64{3: {7}, 4: {7, 8}, 5: {6}}
	got := simCircles([]int64{1, 2, 3, 4, 5, 6}, mutual, groups)
	for who, want := range map[int64]bool{1: true, 2: true, 3: true, 4: true, 5: false, 6: false} {
		if got[who] != want {
			t.Fatalf("%d of a circle: %v, want %v (%v)", who, got[who], want, got)
		}
	}
	// without the other of a pair, one is of no circle
	if got := simCircles([]int64{1, 3, 6}, mutual, groups); len(got) != 0 {
		t.Fatalf("1, 3 and 6 alone: %v", got)
	}
}

// The posts counted against each other from who liked what.
func TestSimPairs(t *testing.T) {
	r := defaultRecoRules()
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.00006 }
	like := func(post int64, who ...int64) []simLike {
		var out []simLike
		for _, w := range who {
			out = append(out, simLike{Post: post, Who: w})
		}
		return out
	}
	find := func(ps []simPair, a, b int64) *simPair {
		for i := range ps {
			if ps[i].Post == a && ps[i].Other == b {
				return &ps[i]
			}
		}
		return nil
	}
	// A (101) was liked by 1–5, B (102) by 1, 2, 3 and 6, C (103) by 4 and 5.
	// A and B: 3 ÷ √(5 × 4) = 3 ÷ 4.4721 = 0.6708, both ways. A and C share
	// two people, B and C none.
	likes := slices.Concat(like(101, 1, 2, 3, 4, 5), like(102, 1, 2, 3, 6), like(103, 4, 5))
	got := r.simPairs(likes, nil, nil, nil)
	ab, ba := find(got, 101, 102), find(got, 102, 101)
	if len(got) != 2 || ab == nil || ba == nil || !near(ab.Sim, 0.6708) || !near(ba.Sim, 0.6708) || ab.Common != 3 {
		t.Fatalf("A and B: %+v, want 0.6708 both ways by 3 people and nothing else", got)
	}
	// 1 and 2 follow each other: 0.5 + 0.5 + 1 = 2, fewer than three
	if got := r.simPairs(likes, nil, map[int64][]int64{1: {2}, 2: {1}}, nil); len(got) != 0 {
		t.Fatalf("two of the three are friends: %+v", got)
	}
	// 3 is a new customer: 2.5 people liked both, fewer than three
	fresh := slices.Clone(likes)
	for i := range fresh {
		fresh[i].New = fresh[i].Who == 3
	}
	if got := r.simPairs(fresh, nil, nil, nil); len(got) != 0 {
		t.Fatalf("one of the three is new: %+v", got)
	}
	// and 7 likes both as well: A has 4 + 0.5 + 1 = 5.5, B 3 + 0.5 + 1 =
	// 4.5, both 2 + 0.5 + 1 = 3.5: 3.5 ÷ √24.75 = 3.5 ÷ 4.9749 = 0.7035,
	// by four people
	fresh = append(fresh, simLike{Post: 101, Who: 7}, simLike{Post: 102, Who: 7})
	got = r.simPairs(fresh, nil, nil, nil)
	if ab := find(got, 101, 102); len(got) != 2 || ab == nil || !near(ab.Sim, 0.7035) || ab.Common != 4 {
		t.Fatalf("with a seventh: %+v, want 0.7035 by 4 people", got)
	}
	// counted for B alone: its pair with A, and the same the other way
	// round for A, which is not counted for anew itself
	got = r.simPairs(likes, map[int64]bool{102: true}, nil, nil)
	if len(got) != 2 || find(got, 102, 101) == nil || find(got, 101, 102) == nil {
		t.Fatalf("for B alone: %+v", got)
	}
	// the most alike are kept: D (104) is liked by 1–4, E (105) by 1–3 and
	// 8, 9, 10. D and A: 4 ÷ √(4 × 5) = 0.8944; D and B: 3 ÷ √(4 × 4) = 0.75;
	// D and E: 3 ÷ √(4 × 6) = 0.6124. With one kept of each, D keeps A.
	more := slices.Concat(likes, like(104, 1, 2, 3, 4), like(105, 1, 2, 3, 8, 9, 10))
	one := r
	one.AlikeTop = 1
	got = one.simPairs(more, nil, nil, nil)
	da := find(got, 104, 101)
	if da == nil || !near(da.Sim, 0.8944) || find(got, 104, 102) != nil || find(got, 104, 105) != nil {
		t.Fatalf("D keeps the most alike: %+v, want A at 0.8944 alone", got)
	}
	// E's most alike: A 3 ÷ √30 = 0.5477, B 3 ÷ √24 = 0.6124, D 0.6124:
	// of the two that tie, the newer
	if eb, ed := find(got, 105, 102), find(got, 105, 104); eb != nil || ed == nil || !near(ed.Sim, 0.6124) {
		t.Fatalf("E keeps D: %+v", got)
	}
}

// The places kept for what is like a post the reader just did something
// with (RC79): two of every batch, the second place and the sixth; of one
// post six in all.
func TestRecoMixChase(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	r := defaultRecoRules()
	id := int64(0)
	names := map[int64]string{}
	list := func(n int, name, src, ring string, like float64, by string, seed int64) []recoCand {
		var cs []recoCand
		for i := 0; i < n; i++ {
			id++
			names[id] = name
			cs = append(cs, recoCand{ID: id, Who: "c" + name + string(rune('a'+i)), Src: src, Ring: ring, Q: 1, At: now.Unix(), Life: "normal", Km: -1,
				Like: like, By: by, Seed: seed})
		}
		return cs
	}
	shape := func(cs []recoCand) string {
		var b strings.Builder
		for _, c := range cs {
			b.WriteString(names[c.ID])
			if c.Chased {
				b.WriteString("*")
			}
		}
		return b.String()
	}
	// fourteen posts of the city he likes well enough (A: 1 × 1.5 × 1 × 1.5
	// = 2.25) and three that are there for being like the post he just
	// liked (L, post 900: 1 × 1 × 1 × 1.5 = 1.5, which alone would put them last)
	cands := append(list(14, "A", "city", "city", 1.5, "", 0), list(3, "L", "city", "city", 1, "like", 900)...)
	opt := recoMixOpt{FarMax: 2, ChaseSlots: 2, Chase: map[int64]int{900: 6}}
	got, _ := recoMix(r, cands, nil, 10, now, opt)
	if shape(got) != "AL*AAAL*AAAA" {
		t.Fatalf("the second and the sixth: %s (AL*AAAL*AAAA)", shape(got))
	}
	// the next batch has the third at its second place
	opt.Chase = map[int64]int{900: 4}
	next, _ := recoMix(r, cands, got, 10, now, opt)
	if shape(next) != "AL*AAAAA" {
		t.Fatalf("the next batch: %s (AL*AAAAA)", shape(next))
	}
	// a post that may bring one more brings one, and the others are never
	// shown: they are there for that alone
	one, _ := recoMix(r, cands, nil, 10, now, recoMixOpt{FarMax: 2, ChaseSlots: 2, Chase: map[int64]int{900: 1}})
	if shape(one) != "AL*AAAAAAAA" {
		t.Fatalf("one more: %s (AL*AAAAAAAA)", shape(one))
	}
	none, _ := recoMix(r, cands, one, 10, now, recoMixOpt{FarMax: 2, ChaseSlots: 2, Chase: map[int64]int{900: 0}})
	if shape(none) != "AAAAA" {
		t.Fatalf("none left to bring: %s (AAAAA)", shape(none))
	}
	// a post that brings no more (two of its own were passed over, RC80)
	// is not in what the mixing is told: nothing of it is shown
	if got, _ := recoMix(r, cands, nil, 10, now, recoMixOpt{FarMax: 2}); shape(got) != "AAAAAAAAAA" {
		t.Fatalf("no post brings any: %s", shape(got))
	}
	// nor under a topic or words looked for
	plain := recoMixOpt{FarMax: 2, ChaseSlots: 2, Chase: map[int64]int{900: 6}, Plain: true}
	if got, _ := recoMix(r, cands, nil, 10, now, plain); shape(got) != "AAAAAAAAAA" {
		t.Fatalf("under a topic: %s", shape(got))
	}
	// one the pool had anyway that is like the post (M: liking 2, score 3)
	// leads by its score and says so; that is one of the batch's two, and
	// the other is the sixth place's
	id, names = 0, map[int64]string{}
	cands = append(append(list(1, "M", "city", "city", 2, "", 900), list(12, "A", "city", "city", 1.5, "", 0)...), list(3, "L", "city", "city", 1, "like", 900)...)
	got, _ = recoMix(r, cands, nil, 10, now, recoMixOpt{FarMax: 2, ChaseSlots: 2, Chase: map[int64]int{900: 6}})
	if shape(got) != "M*AAAAL*AAAA" {
		t.Fatalf("one of the pool's own that is like it: %s (M*AAAAL*AAAA)", shape(got))
	}
	// with nothing for its post to bring it is a post like any other
	got, _ = recoMix(r, cands, nil, 10, now, recoMixOpt{FarMax: 2})
	if shape(got) != "MAAAAAAAAA" {
		t.Fatalf("its post brings none: %s (MAAAAAAAAA)", shape(got))
	}
	// those that are there for being like a post are not the city's own
	// that the others wait for: three of the city (A: 1.5), six from the
	// rest of the country (F: 1 × 1 × 1 × 1.0 = 1.0) and two L whose post
	// brings no more. The city's own are told to have run out after the
	// third, and the L are not shown
	id, names = 0, map[int64]string{}
	cands = append(append(list(3, "A", "city", "city", 1, "", 0), list(6, "F", "country", "country", 1, "", 0)...), list(2, "L", "city", "city", 1, "like", 900)...)
	got, end := recoMix(r, cands, nil, 10, now, recoMixOpt{FarMax: 2})
	if shape(got) != "AAAFFFFFF" || end != 3 {
		t.Fatalf("the city's own ran out: %s, told before place %d (AAAFFFFFF, 3)", shape(got), end)
	}
}
