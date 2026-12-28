package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Review bea0966, batch 8, what needs no database: the order of "推荐"
// (docs/PLAZA_RECO_DESIGN.md §8.3, §9.3), its rules, and names with emoji.

// B55a-2: with a factor of nothing the least liked stands last, and is not
// taken for a post whose liking was not worked out.
func TestR13LikedLeast(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	for name, mod := range map[string]func(*RecoRules, *taste){
		"see less of it, by 0": func(r *RecoRules, x *taste) { r.MutedBy = 0; x.Muted[4] = true },
		"passed over, by 0":    func(r *RecoRules, x *taste) { r.SkipBy = 0; x.Slow[4] = true },
	} {
		r := defaultRecoRules()
		x := r.tasteFrom([]tasteLine{{Kind: "tag", Ref: 9, Long: 32, Recent: 12}})
		mod(&r, x)
		less := recoCand{ID: 1, Who: "c1", Ring: "city", Q: 1, At: now.Unix(), Life: "normal", Km: -1, Tags: []recoTagW{{4, 1}}}
		plain := recoCand{ID: 2, Who: "c2", Ring: "city", Q: 1, At: now.Unix(), Life: "normal", Km: -1}
		less.Like, plain.Like = x.liking(r, less), x.liking(r, plain)
		if less.Like <= 0 || less.Like > 0.001 {
			t.Fatalf("%s: liked %v, want 0.001", name, less.Like)
		}
		if a, b := r.score(less, now), r.score(plain, now); a >= b/100 {
			t.Fatalf("%s: %v, and a plain one %v; want it far behind", name, a, b)
		}
	}
}

// B55a-4, B55a-9: a post like one just liked has the second place of a
// batch and the sixth, however high it scores; and what is too old for its
// kind, there for being followed alone, is none of the city's own left.
func TestR13MixPlaces(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	r := defaultRecoRules()
	names := map[int64]string{}
	var id int64
	mk := func(name string, q float64, mod func(*recoCand)) recoCand {
		id++
		c := recoCand{ID: id, Who: "c" + name + string(rune('a'+id)), Q: q, At: now.Unix(), Life: "normal", Km: -1, Src: "city", Ring: "city"}
		if mod != nil {
			mod(&c)
		}
		names[c.ID] = name
		return c
	}
	shape := func(cs []recoCand) string {
		var b strings.Builder
		for _, c := range cs {
			b.WriteString(names[c.ID])
		}
		return b.String()
	}
	var cands []recoCand
	for range 8 {
		cands = append(cands, mk("A", 1, nil))
	}
	for range 3 {
		cands = append(cands, mk("L", 3, func(c *recoCand) { c.By, c.Seed = "like", 900 }))
	}
	got, _ := recoMix(r, cands, nil, 10, now, recoMixOpt{FarMax: 2, ChaseSlots: 2, Chase: map[int64]int{900: 2}})
	if s := shape(got); s != "ALAAALAAAA" {
		t.Fatalf("those like the one just liked score three times the others: %s (ALAAALAAAA)", s)
	}

	// two of the city's own, one of four days ago by an account followed (a
	// kind that lives three), and six from elsewhere
	id = 0
	cands = []recoCand{mk("A", 1, nil), mk("A", 1, nil)}
	for i := range 4 {
		cands = append(cands, mk("F", 1, func(c *recoCand) {
			c.Src, c.Life, c.At = "follow", "fast", now.Add(-time.Duration(96+i)*time.Hour).Unix()
		}))
	}
	for range 6 {
		cands = append(cands, mk("O", 1, func(c *recoCand) { c.Src, c.Ring = "country", "country" }))
	}
	got, end := recoMix(r, cands, nil, 8, now, recoMixOpt{FarMax: 2})
	for i, c := range got {
		if c.Rule == "left" {
			t.Fatalf("place %d of %s by what is left, with %d of elsewhere waiting", i+1, shape(got), 6)
		}
	}
	if n := strings.Count(shape(got), "O"); n < 4 || end < 0 {
		t.Fatalf("the city's own ran out: %s, end %d; want those of elsewhere to follow", shape(got), end)
	}
}

// B55b-14, B55b-15, F30b-5, F30b-13: a list of the rules with a number too
// few is not saved with nothing in its place, a thing liked does not count
// against, nor one turned down for; the page is told which are whole
// numbers, and what its rules were.
func TestR13RecoRules(t *testing.T) {
	full, _ := json.Marshal(defaultRecoRules())
	for _, k := range []string{"books", "layers"} {
		var m map[string]json.RawMessage
		_ = json.Unmarshal(full, &m)
		m[k] = json.RawMessage(`[0.4]`)
		b, _ := json.Marshal(m)
		var in RecoRulesIn
		if err := json.Unmarshal(b, &in); err != nil {
			t.Fatal(err)
		}
		if err := in.whole(); err == nil || !strings.Contains(err.Error(), k) {
			t.Errorf("%s with one number: %v", k, err)
		}
	}
	for k, v := range map[string]float64{"dislike": 3, "skip": 0.5, "like": -3, "open": -1, "pick": -10} {
		r := defaultRecoRules()
		r.Acts[k] = v
		if err := r.check(); err == nil || !strings.Contains(err.Error(), "acts."+k) {
			t.Errorf("acts.%s of %v: %v", k, v, err)
		}
	}
	whole := map[string]bool{}
	for _, k := range recoRuleWhole() {
		whole[k] = true
	}
	for k, want := range map[string]bool{"batch": true, "take": true, "max_days": true, "acts": false, "like_by": false, "books": false} {
		if whole[k] != want {
			t.Errorf("%s is a whole number: %v, want %v", k, whole[k], want)
		}
	}
	a, b := defaultRecoRules(), defaultRecoRules()
	if a.version() != b.version() {
		t.Fatal("the same rules, two versions")
	}
	if b.Acts["like"] = 4; a.version() == b.version() {
		t.Fatal("other rules, the same version")
	}
}

// B24-7: an emoji put together of several stays one; what cannot be seen
// between letters goes all the same.
func TestR13JoinedEmoji(t *testing.T) {
	for _, s := range []string{"Sam 🏳️‍🌈", "❤️‍🔥", "👁️‍🗨️", "👨‍👩‍👧", "👩🏽‍❤️‍👨🏽", "می‌خواهم"} {
		if got := noInvisible(s); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
	for in, want := range map[string]string{"a\u200bb": "ab", "\u200dSam": "Sam", "Sam\u200d": "Sam", "Sam \u200d x": "Sam  x", "\ufe0f\u200dx": "x"} {
		if got := noInvisible(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}
