package app

import (
	"math"
	"strings"
	"testing"
	"time"
)

// The score of a candidate of "推荐" (docs/PLAZA_RECO_DESIGN.md §8.3), by the
// design's own numbers.
func TestRecoScore(t *testing.T) {
	r := defaultRecoRules()
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.0006 }
	// quality: of a post 30 people met, its heat's factor; of one fewer
	// met, 0.6 + its content score ÷ 100 × 0.8; a tier of its heat on top
	for _, c := range []struct {
		views, q100, content, tier int
		want                       float64
	}{
		{40, 140, 50, 0, 1.4},
		{30, 50, 90, 0, 0.5},
		{5, 100, 75, 0, 1.2}, // 0.6 + 0.75 × 0.8
		{0, 100, 0, 0, 0.6},
		{0, 100, 100, 0, 1.4},
		{400, 160, 50, 1, 1.76}, // 1.6 × 1.1
		{400, 160, 50, 2, 1.92}, // 1.6 × 1.2
		{400, 200, 50, 3, 2.6},  // 2.0 × 1.3
		{400, 200, 50, 5, 2.6},  // a tier past the table counts as the last
	} {
		if got := r.quality(c.views, c.q100, c.content, c.tier, r.PassViews); !near(got, c.want) {
			t.Errorf("quality(%d met, q %d, content %d, tier %d) = %v, want %v", c.views, c.q100, c.content, c.tier, got, c.want)
		}
	}
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	ago := func(h float64) time.Time { return now.Add(-time.Duration(h * float64(time.Hour))) }
	// freshness: half gone in 12 hours (fast), 48 (normal), 7 days (ever);
	// none after 3, 14, 90 days
	for _, c := range []struct {
		life string
		h    float64
		want float64
	}{
		{"normal", 0, 1}, {"normal", 6, 0.917}, {"normal", 48, 0.5}, {"normal", 96, 0.25}, {"normal", 14*24 + 1, 0},
		{"fast", 12, 0.5}, {"fast", 24, 0.25}, {"fast", 73, 0},
		{"ever", 72, 0.743}, {"ever", 168, 0.5}, {"ever", 90*24 + 1, 0},
		{"", 48, 0.5}, // not told: as a normal one
	} {
		if got := r.fresh(c.life, ago(c.h), now); !near(got, c.want) {
			t.Errorf("fresh(%s, %v h) = %v, want %v", c.life, c.h, got, c.want)
		}
	}
	// distance: the city's own 1.5, and 1.1 times that within 5 km of the reader
	for _, c := range []struct {
		ring string
		km   float64
		want float64
	}{
		{"city", -1, 1.5}, {"city", 12, 1.5}, {"city", 5, 1.65}, {"city", 0, 1.65},
		{"near", 3, 1.2}, {"country", -1, 1.0}, {"world", -1, 0.8},
	} {
		if got := r.dist(c.ring, c.km); !near(got, c.want) {
			t.Errorf("dist(%s, %v km) = %v, want %v", c.ring, c.km, got, c.want)
		}
	}
	// §8.3's two posts, for a reader whose liking is 1:
	// A, of the city, quality 1.4, out 6 hours: 1.4 × 0.917 × 1.5 = 1.926
	// B, from another country, quality 1.6, out 3 days, of use for ever: 1.6 × 0.743 × 0.8 = 0.951
	a := recoCand{Ring: "city", Q: 1.4, At: ago(6).Unix(), Life: "normal", Km: 12}
	b := recoCand{Ring: "world", Q: 1.6, At: ago(72).Unix(), Life: "ever", Km: -1}
	if sa, sb := r.score(a, now), r.score(b, now); !near(sa, 1.926) || !near(sb, 0.951) {
		t.Fatalf("A %v (1.926), B %v (0.951)", sa, sb)
	}
	// a group order of the city that closes today: 1.3 times
	a.Soon = true
	if s := r.score(a, now); !near(s, 2.504) {
		t.Fatalf("A about to close: %v (2.504)", s)
	}
}

// The mixing of "推荐" (§9.3), rule by rule. Each candidate is a letter and a
// number: L the city's own, O from elsewhere in the country, H hot from
// afar, F of an account the reader follows, T a new post tried in its
// country; all went out now, so the score is the quality times the distance.
func TestRecoMix(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	r := defaultRecoRules()
	id := int64(0)
	mk := func(name string, q float64, mod ...func(*recoCand)) recoCand {
		id++
		c := recoCand{ID: id, Who: "c" + name, Q: q, At: now.Unix(), Life: "normal", Km: -1}
		switch name[0] {
		case 'L':
			c.Src, c.Ring = "city", "city"
		case 'O':
			c.Src, c.Ring = "country", "country"
		case 'H':
			c.Src, c.Ring = "hot", "country"
		case 'F':
			c.Src, c.Ring = "follow", "country"
		case 'T':
			c.Src, c.Ring, c.Trial = "trial", "country", true
		}
		for _, m := range mod {
			m(&c)
		}
		return c
	}
	names := map[int64]string{}
	list := func(n int, name string, q float64, mod ...func(*recoCand)) []recoCand {
		var out []recoCand
		for i := 1; i <= n; i++ {
			c := mk(name+string(rune('0'+i%10)), q, mod...)
			c.Who = "c" + name + "-" + string(rune('a'+i))
			names[c.ID] = name
			out = append(out, c)
		}
		return out
	}
	shape := func(cs []recoCand) string {
		var b strings.Builder
		for _, c := range cs {
			b.WriteString(names[c.ID])
		}
		return b.String()
	}
	opt := recoMixOpt{FarMax: 2}

	// RC55, RC64: the city's own score 1.5, those from elsewhere 3: the best
	// three first, then one of the city's at the fourth place, and three of
	// any six while the city has any
	cands := append(list(4, "L", 1), list(12, "O", 3)...)
	got, end := recoMix(r, cands, nil, 10, now, opt)
	if shape(got) != "OOOLLLOOOL" || end != -1 {
		t.Fatalf("half the city's own: %s (OOOLLLOOOL), end %d", shape(got), end)
	}
	// the next ten follow on: none of the city's is left, said before the first
	more, end := recoMix(r, cands, got, 10, now, opt)
	if shape(more) != "OOOOOO" || end != 10 {
		t.Fatalf("the rest: %s, the city's own ran out before place %d (10)", shape(more), end)
	}
	if _, end := recoMix(r, cands, got, 10, now, recoMixOpt{FarMax: 2, LocalEnded: true}); end != -1 {
		t.Fatalf("said once: %d", end)
	}
	// a reader who wants more of the city (RC12, five of six) and one who wants less (one of six)
	r5 := r
	r5.LocalOf6 = 5
	if got, _ := recoMix(r5, append(list(6, "L", 1), list(12, "O", 3)...), nil, 10, now, opt); shape(got) != "OLLLLLOL"+"OO" {
		t.Fatalf("five of six: %s", shape(got))
	}
	r1 := r
	r1.LocalOf6 = 1
	if got, _ := recoMix(r1, append(list(6, "L", 1), list(12, "O", 3)...), nil, 10, now, opt); shape(got) != "OOOLOOOOOL" {
		t.Fatalf("one of six: %s", shape(got))
	}
	// a city with two posts: they lead (1.5 against 1), and the page is told
	// where they end
	got, end = recoMix(r, append(list(2, "L", 1), list(9, "O", 1)...), nil, 10, now, opt)
	if shape(got) != "LLOOOOOOOO" || end != 2 {
		t.Fatalf("a small city: %s, end %d (2)", shape(got), end)
	}
	// a city with none: said at the top
	if got, end = recoMix(r, list(3, "O", 1), nil, 10, now, opt); shape(got) != "OOO" || end != 0 {
		t.Fatalf("no post of the city: %s, end %d (0)", shape(got), end)
	}
	// nothing at all: nothing said
	if got, end = recoMix(r, nil, nil, 10, now, opt); len(got) != 0 || end != -1 {
		t.Fatalf("empty: %v %d", got, end)
	}

	// RC56: of one account two in any twenty, never side by side
	one := func(c *recoCand) { c.Who = "cA" }
	var a5 []recoCand
	for i := 0; i < 5; i++ {
		c := mk("L", 9, one)
		names[c.ID] = "A"
		a5 = append(a5, c)
	}
	got, _ = recoMix(r, append(a5, list(30, "L", 1)...), nil, 30, now, opt)
	if s := shape(got); s != "ALA"+strings.Repeat("L", 17)+"ALA"+strings.Repeat("L", 7) {
		t.Fatalf("one account: %s", s)
	}
	// with nobody else left they go on all the same
	if got, _ = recoMix(r, a5[:3], nil, 10, now, opt); shape(got) != "AAA" {
		t.Fatalf("one account alone: %s", shape(got))
	}

	// RC57: of one tag two in a row, of videos three
	tagged := list(5, "L", 9, func(c *recoCand) { c.Tag = 7 })
	for _, c := range tagged {
		names[c.ID] = "G"
	}
	got, _ = recoMix(r, append(tagged, list(6, "L", 1)...), nil, 9, now, opt)
	if shape(got) != "GGLGGLGLL" {
		t.Fatalf("a tag: %s", shape(got))
	}
	videos := list(7, "L", 9, func(c *recoCand) { c.Video = true })
	for _, c := range videos {
		names[c.ID] = "V"
	}
	got, _ = recoMix(r, append(videos, list(6, "L", 1)...), nil, 10, now, opt)
	if shape(got) != "VVVLVVVLVL" {
		t.Fatalf("videos: %s", shape(got))
	}

	// RC58, RC64: of any six three are stores', and of the first four one
	stores := list(8, "L", 9, func(c *recoCand) { c.Store = true })
	for _, c := range stores {
		names[c.ID] = "S"
	}
	got, _ = recoMix(r, append(stores, list(10, "L", 1)...), nil, 12, now, opt)
	// the first; three of the city's people (one store among the first four);
	// then stores while fewer than three of the last five were stores'
	if shape(got) != "SLLLSSSLLLSS" {
		t.Fatalf("stores: %s", shape(got))
	}

	// RC61: of the platform's accounts one in any five
	ops := list(3, "L", 9, func(c *recoCand) { c.Ops = true })
	for _, c := range ops {
		names[c.ID] = "P"
	}
	got, _ = recoMix(r, append(ops, list(10, "L", 1)...), nil, 12, now, opt)
	if shape(got) != "PLLLLPLLLLPL" {
		t.Fatalf("the platform's accounts: %s", shape(got))
	}

	// RC60: hot from afar two in any six
	got, _ = recoMix(r, append(list(6, "H", 9), list(10, "L", 1)...), nil, 12, now, opt)
	if shape(got) != "HHLLLLHHLLLL" {
		t.Fatalf("hot from afar: %s", shape(got))
	}
	// where the platform gives them no place among the six, they follow the city's own
	if got, _ = recoMix(r, append(list(2, "H", 9), list(3, "L", 1)...), nil, 5, now, recoMixOpt{}); shape(got) != "LLLHH" {
		t.Fatalf("no place for what is hot from afar: %s", shape(got))
	}

	// RC62: the eighth place of a batch is a new post's: the one fewest met,
	// whatever its score; with two places, the third as well. A new post
	// tried in its country has those places alone.
	fresh := list(3, "L", 0.1, func(c *recoCand) { c.Trial = true })
	fresh[0].Views, fresh[1].Views, fresh[2].Views = 40, 3, 20
	for _, c := range fresh {
		names[c.ID] = "n"
	}
	names[fresh[1].ID], names[fresh[2].ID] = "N", "m"
	wide := list(1, "T", 5)
	wide[0].Views = 10
	crowd := list(30, "L", 1)
	all := append(append(append([]recoCand{}, fresh...), wide...), crowd...)
	got, _ = recoMix(r, all, nil, 20, now, recoMixOpt{FarMax: 2, TrialSlots: 1})
	if shape(got) != "LLLLLLLNLL"+"LLLLLLLTLL" {
		t.Fatalf("a new post's place: %s", shape(got))
	}
	got, _ = recoMix(r, all, nil, 20, now, recoMixOpt{FarMax: 2, TrialSlots: 2})
	if shape(got) != "LLNLLLLTLL"+"LLmLLLLnLL" {
		t.Fatalf("two places: %s", shape(got))
	}
	// the four that have a place kept say so, and no other (what the
	// platform's board counts as "新动态的保底位")
	for i, c := range got {
		if want := i%10 == 2 || i%10 == 7; c.Kept != want {
			t.Fatalf("the card at %d: kept %v, want %v", i, c.Kept, want)
		}
	}
	// a new post that wins a place by its score has no place kept
	if got, _ = recoMix(r, fresh[:1], nil, 5, now, recoMixOpt{FarMax: 2, TrialSlots: 1}); len(got) != 1 || got[0].Kept {
		t.Fatalf("a new post alone: %+v", got)
	}
	// under a topic there is no such place, and what is only tried is left out
	got, _ = recoMix(r, all, nil, 40, now, recoMixOpt{FarMax: 2, TrialSlots: 1, Plain: true})
	if s := shape(got); s != strings.Repeat("L", 30)+"nNm" && s != strings.Repeat("L", 30)+"nmN" && len(got) != 33 {
		t.Fatalf("under a topic: %s", s)
	}
	if strings.Contains(shape(got), "T") {
		t.Fatalf("tried only in a new post's place: %s", shape(got))
	}

	// RC59: the followed's at the third and the sixth of any six, one of an
	// account a batch
	fo := list(3, "F", 1)
	fo[1].Who = fo[0].Who
	names[fo[0].ID], names[fo[1].ID], names[fo[2].ID] = "x", "y", "z"
	got, _ = recoMix(r, append(append([]recoCand{}, fo...), list(30, "L", 1)...), nil, 20, now, recoMixOpt{FarMax: 2, FollowMax: 2})
	// x and y are one account's: y waits for the next batch, whose first
	// place of the followed is the twelfth (the sixth of the second six)
	if shape(got) != "LLxLLzLLLL"+"LyLLLLLLLL" {
		t.Fatalf("the followed: %s", shape(got))
	}
	got, _ = recoMix(r, append(append([]recoCand{}, fo...), list(30, "L", 1)...), nil, 10, now, recoMixOpt{FarMax: 2, FollowMax: 1})
	if shape(got) != "LLxLLLLLzL" {
		t.Fatalf("one of six: %s", shape(got))
	}
	// with nothing else to show they follow one another
	if got, end = recoMix(r, fo, nil, 10, now, recoMixOpt{FarMax: 2, FollowMax: 2}); shape(got) != "xyz" && shape(got) != "xzy" {
		t.Fatalf("the followed alone: %s %d", shape(got), end)
	}

	// GS41: one of the city itself by an account the reader follows is shown
	// once: where its score puts it among the city's own when that is first
	// (2 × 1.5 against 1.5), in the followed's place otherwise (0.5 × 1.5)
	for q, want := range map[float64]string{2: "fLLLLLLLLL", 0.5: "LLfLLLLLLL"} {
		f := mk("F1", q, func(c *recoCand) { c.Ring = "city" })
		names[f.ID] = "f"
		got, _ = recoMix(r, append([]recoCand{f}, list(12, "L", 1)...), nil, 10, now, recoMixOpt{FarMax: 2, FollowMax: 2})
		if shape(got) != want {
			t.Fatalf("a followed account's post of the city, quality %v: %s (%s)", q, shape(got), want)
		}
	}

	// what is too old for its kind is not a candidate
	old := list(2, "L", 9, func(c *recoCand) { c.At = now.Add(-15 * 24 * time.Hour).Unix() })
	for _, c := range old {
		names[c.ID] = "Z"
	}
	if got, _ = recoMix(r, append(old, list(2, "L", 1)...), nil, 10, now, opt); shape(got) != "LL" {
		t.Fatalf("too old: %s", shape(got))
	}
}
