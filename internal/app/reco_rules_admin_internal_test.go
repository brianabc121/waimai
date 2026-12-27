package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// What of the rules of "推荐" may be saved (docs/PLAZA_RECO_DESIGN.md §12.2,
// §25.8): the design's own numbers may, a number out of its range may not,
// nor a table with a line too many or too few.
func TestRecoRulesCheck(t *testing.T) {
	if err := defaultRecoRules().check(); err != nil {
		t.Fatalf("the design's own rules: %v", err)
	}
	for _, c := range []struct {
		name, says string
		mod        func(*RecoRules)
	}{
		{"a batch of none", "batch", func(r *RecoRules) { r.Batch = 0 }},
		{"a batch of 51", "batch", func(r *RecoRules) { r.Batch = 51 }},
		{"seen kept 31 days", "seen_days", func(r *RecoRules) { r.SeenDays = 31 }},
		{"a thing done nobody does", "acts.dance", func(r *RecoRules) { r.Acts["dance"] = 1 }},
		{"liking left out", "acts.like", func(r *RecoRules) { delete(r.Acts, "like") }},
		{"a liking of 101 points", "acts.like", func(r *RecoRules) { r.Acts["like"] = 101 }},
		{"nine of the city's own", "take.city", func(r *RecoRules) { r.Take["city"] = 9 }},
		{"fewer than none from afar", "take.hot", func(r *RecoRules) { r.Take["hot"] = -1 }},
		{"a source nobody has", "take.moon", func(r *RecoRules) { r.Take["moon"] = 5 }},
		{"the short-lived kept longer than the normal", "max_days", func(r *RecoRules) { r.MaxDays["fast"] = 20 }},
		{"the normal kept longer than the long-lived", "max_days", func(r *RecoRules) { r.MaxDays["normal"], r.MaxDays["ever"] = 60, 30 }},
		{"tried past its city after its first day", "trial_widen", func(r *RecoRules) { r.TrialWiden = 25 }},
		{"no ledger counts", "books", func(r *RecoRules) { r.Books = [3]float64{} }},
		{"no layer counts", "layers", func(r *RecoRules) { r.Layers = [3]float64{} }},
		{"no tier's factor", "tier_by", func(r *RecoRules) { r.TierBy = nil }},
		{"six tiers' factors", "tier_by", func(r *RecoRules) { r.TierBy = []float64{1, 1, 1, 1, 1, 1} }},
		{"a tier that takes all away", "tier_by.1", func(r *RecoRules) { r.TierBy[1] = 0 }},
		{"a cap of nothing", "tag_cap", func(r *RecoRules) { r.TagCap = 0 }},
		{"a city further than itself", "dist.city", func(r *RecoRules) { r.Dist["city"] = 11 }},
		{"a share of a ledger over the whole", "books.2", func(r *RecoRules) { r.Books[2] = 1.5 }},
	} {
		r := defaultRecoRules()
		c.mod(&r)
		err := r.check()
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want it to name %q", c.name, err, c.says)
		}
	}
	// at the edges: a source switched off (RC76: "把某一路取的条数调成 0"),
	// five tiers, the city's own at its least
	for name, mod := range map[string]func(*RecoRules){
		"nothing hot from afar":   func(r *RecoRules) { r.Take["hot"] = 0 },
		"nothing tried, no trial": func(r *RecoRules) { r.Take["trial"], r.TrialViews, r.TrialADay = 0, 0, 0 },
		"five tiers":              func(r *RecoRules) { r.TierBy = []float64{1.1, 1.2, 1.3, 1.4, 1.5} },
		"ten of the city's own":   func(r *RecoRules) { r.Take["city"] = 10 },
		"all three kinds as long": func(r *RecoRules) { r.MaxDays = map[string]int{"fast": 30, "normal": 30, "ever": 30} },
	} {
		r := defaultRecoRules()
		mod(&r)
		if err := r.check(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The rules as a request has them: all of them, and nothing else. A number
// left out would be read as 0 and saved so.
func TestRecoRulesWhole(t *testing.T) {
	full, _ := json.Marshal(defaultRecoRules())
	var in RecoRulesIn
	if err := json.Unmarshal(full, &in); err != nil || in.whole() != nil {
		t.Fatalf("the design's own, sent whole: %v, %v", err, in.whole())
	}
	if in.Batch != 10 || in.Acts["pick"] != 10 || in.Take["hot"] != recoHotMax {
		t.Fatalf("read: a batch of %d, %v for a pick, %d hot", in.Batch, in.Acts["pick"], in.Take["hot"])
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal(full, &m)
	// like_by left out: it would be 0, and every reader's liking the same
	delete(m, "like_by")
	part, _ := json.Marshal(m)
	in = RecoRulesIn{}
	if err := json.Unmarshal(part, &in); err != nil {
		t.Fatal(err)
	}
	if err := in.whole(); err == nil || !strings.Contains(err.Error(), "like_by is missing") {
		t.Fatalf("like_by left out: %v", err)
	}
	m["like_by"] = json.RawMessage(`1.6`)
	m["master_switch"] = json.RawMessage(`1`)
	more, _ := json.Marshal(m)
	in = RecoRulesIn{}
	_ = json.Unmarshal(more, &in)
	if err := in.whole(); err == nil || !strings.Contains(err.Error(), "unknown number master_switch") {
		t.Fatalf("a number the rules do not have: %v", err)
	}
	// put together in code (a test, a task): only the numbers are looked at
	if err := (RecoRulesIn{RecoRules: defaultRecoRules()}).whole(); err != nil {
		t.Fatalf("made in code: %v", err)
	}
}

// What a saving changed, number by number, as the log keeps it.
func TestRecoDiff(t *testing.T) {
	a, b := defaultRecoRules(), defaultRecoRules()
	if d := recoDiff(a, b); len(d) != 0 {
		t.Fatalf("nothing changed: %+v", d)
	}
	b.Batch = 12
	b.Acts["like"] = 4
	b.Take["hot"] = 0
	b.Books[2] = 0.3
	b.TierBy = []float64{1.1, 1.25, 1.3, 1.5}
	want := []RecoDiff{
		{K: "acts.like", From: 3, To: 4, Was: true, Is: true},
		{K: "batch", From: 10, To: 12, Was: true, Is: true},
		{K: "books.2", From: 0.2, To: 0.3, Was: true, Is: true},
		{K: "take.hot", From: recoHotMax, To: 0, Was: true, Is: true},
		{K: "tier_by.1", From: 1.2, To: 1.25, Was: true, Is: true},
		// a fourth tier's factor: there was none
		{K: "tier_by.3", To: 1.5, Is: true},
	}
	if got := recoDiff(a, b); !slices.Equal(got, want) {
		t.Fatalf("changed: %+v, want %+v", got, want)
	}
	// and back: the fourth is gone
	back := recoDiff(b, a)
	if last := back[len(back)-1]; last != (RecoDiff{K: "tier_by.3", From: 1.5, Was: true}) {
		t.Fatalf("taken away: %+v", last)
	}
}

// What the readers from exactly so far made of a post ("查一查"), by hand
// with the heat's own points (open 0.2, read 0.5, like 1, save 2, 不感兴趣
// −2 capped at 30 in a hundred of the points; the average of its kind 0.25
// a reader):
//
//	its city   40 met it: 20 opened (4), 10 read (5), 6 liked (6), 2 kept (4)   19 points
//	           19 ÷ 40 ÷ 0.25 = 1.90
//	near       10 met it: 5 opened (1), 1 liked (1)                              2 points
//	           3 said 不感兴趣: 6, but 30% of 2 at most = 0.6; 1.4 ÷ 10 ÷ 0.25 = 0.56
//	country    nobody met it
//	abroad     4 met it, nobody did anything: 0
func TestRecoRingOf(t *testing.T) {
	hr := defaultHeatRules()
	c := &heatCounts{views: [4]int{40, 10, 0, 4}, w: map[string]*[4]float64{
		"open": {20, 5, 0, 0}, "read": {10, 0, 0, 0}, "like": {6, 1, 0, 0}, "save": {2, 0, 0, 0}, heatDislike: {0, 3, 0, 0},
	}}
	for i, want := range [][2]int{{40, 190}, {10, 56}, {0, -1}, {4, 0}} {
		if views, q := hr.ringOf(c, i, 0.25); views != want[0] || q != want[1] {
			t.Errorf("ring %d: %d met it, %d; want %d, %d", i, views, q, want[0], want[1])
		}
	}
	// no average to hold it against; nothing counted of the post
	if _, q := hr.ringOf(c, 0, 0); q != -1 {
		t.Errorf("no average: %d", q)
	}
	if views, q := hr.ringOf(nil, 0, 0.25); views != 0 || q != -1 {
		t.Errorf("nothing counted: %d, %d", views, q)
	}
}

// Which rule of the mixing gave each post of a batch its place, as "推荐试
// 算" says it (§12.3). A small city's batch (two places kept for new posts,
// RC62): the best by their score first, the third and seventh places a new
// post's, the second a followed account's.
func TestRecoMixRule(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	r := defaultRecoRules()
	var cands []recoCand
	add := func(n int, who string, q float64, mod func(*recoCand)) {
		for i := 0; i < n; i++ {
			c := recoCand{ID: int64(len(cands) + 1), Who: who + string(rune('a'+i)), Q: q, At: now.Unix(), Life: "normal", Km: -1, Src: "city", Ring: "city"}
			if mod != nil {
				mod(&c)
			}
			cands = append(cands, c)
		}
	}
	add(8, "L", 2, nil)
	add(2, "N", 0.6, func(c *recoCand) { c.Trial = true })
	add(1, "F", 1, func(c *recoCand) { c.Src, c.Ring = "follow", "country" })
	got, _ := recoMix(r, cands, nil, 10, now, recoMixOpt{FarMax: 2, FollowMax: 1, TrialSlots: 2})
	rules := map[string]int{}
	via := map[string]int{}
	for _, c := range got {
		rules[c.Rule]++
		via[c.via()]++
	}
	if len(got) != 10 || rules["new"] != 2 || rules["follow"] != 1 || rules[""] != 7 {
		t.Fatalf("ten posts, two in a new post's place, one in the followed's, seven by their score: %d, %v", len(got), rules)
	}
	if via["trial"] != 2 || via["follow"] != 1 || via["city"] != 7 {
		t.Fatalf("how they came there: %v", via)
	}
	for i, c := range got {
		if (c.Rule == "new") != c.Kept || (c.Rule == "new") != c.Trial {
			t.Fatalf("place %d: rule %q, kept %v, new %v", i, c.Rule, c.Kept, c.Trial)
		}
	}
}
