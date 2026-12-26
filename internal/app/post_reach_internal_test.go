package app

import (
	"slices"
	"testing"
	"time"
)

// The order of a city's list with posts from afar (docs/PLAZA_HEAT_DESIGN.md
// §7.1): never more than farMax of six in a row before the line, a longer
// window starts as a shorter one did, and what is left of them follows the
// city's own, the first marked.
func TestPlazaAssembleFar(t *testing.T) {
	var ps []*postRow
	for i := range 60 {
		p := &postRow{far: i%2 == 0, brandID: int64(i % 5 / 4)}
		p.ID = int64(i + 1)
		ps = append(ps, p)
	}
	for _, farMax := range []int{0, 1, 2, 3} {
		short := plazaAssemble(ps[:25], false, farMax, nil, 0)
		long := plazaAssemble(ps, false, farMax, nil, 0)
		for i, p := range short {
			if long[i].ID != p.ID {
				t.Fatalf("farMax %d, place %d: %d in the short window, %d in the long one", farMax, i, p.ID, long[i].ID)
			}
		}
		for i := 0; i+6 <= len(long); i++ {
			far, stores := 0, 0
			for _, p := range long[i : i+6] {
				if p.far {
					far++
				}
				if p.brandID != 0 {
					stores++
				}
			}
			if far > farMax || stores > plazaStoreMax {
				t.Fatalf("farMax %d: %d from afar and %d stores' of six at %d", farMax, far, stores, i)
			}
		}
		for _, p := range ps {
			p.FarHead = false
		}
		all := plazaAssemble(ps, true, farMax, nil, 0)
		if len(all) != len(ps) {
			t.Fatalf("farMax %d: %d of %d shown when all are read", farMax, len(all), len(ps))
		}
		heads, under := 0, false
		for _, p := range all {
			if p.FarHead {
				heads++
				under = true
			}
			if under && !p.far {
				t.Fatalf("farMax %d: a post of the city under the line", farMax)
			}
		}
		// 30 from afar among 30 of the city: with fewer than three of six
		// let in, some are left for under the line; with three, all fit
		if want := map[bool]int{true: 1, false: 0}[farMax < 3]; heads != want {
			t.Fatalf("farMax %d: %d lines, want %d", farMax, heads, want)
		}
		// what is before the line is what the window not all read shows
		for i, p := range long {
			if all[i].ID != p.ID {
				t.Fatalf("farMax %d, place %d: all read changes what came before", farMax, i)
			}
		}
	}
	// nothing from afar: no line, the order as it always was
	var own []*postRow
	for i := range 12 {
		p := &postRow{}
		p.ID = int64(i + 1)
		own = append(own, p)
	}
	for i, p := range plazaAssemble(own, true, 2, nil, 0) {
		if p.ID != int64(i+1) || p.FarHead {
			t.Fatalf("a city's own posts changed place: %d at %d", p.ID, i)
		}
	}
}

// oldTiers is a table of fixed heats and kilometres, as the heat first had
// it (brian's "热度 100 多 100 公里" can still be set up, RC22).
func oldTiers() []HeatTier {
	return []HeatTier{{Scope: "km", Km: 100, Heat: 100, Gate: "auto"}, {Scope: "km", Km: 300, Heat: 300, Gate: "auto"},
		{Scope: "km", Km: 1000, Heat: 1000, Gate: "review"}}
}

// commenters is n people who commented, 3 points each; fresh of them are
// new customers (half a person); views people met the post, far of the
// commenters and farViews of the readers from outside its city.
func commenters(n, fresh int, reports float64) *heatCounts {
	return &heatCounts{kinds: map[string]HeatCount{"comment": {People: n - fresh, New: fresh}},
		w: map[string]*[4]float64{"comment": {float64(n-fresh) + float64(fresh)*0.5}}, reports: reports, people: n, fresh: fresh}
}

// How far a post is read, case by case (PLAZA_HEAT_DESIGN §6, §10;
// PLAZA_RECO_DESIGN §7.4).
func TestHeatReach(t *testing.T) {
	r := defaultHeatRules()
	r.Tiers = oldTiers()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { x := now.Add(-d); return &x }
	counts := commenters
	ok := reachFacts{live: true, takes: true, farOK: true}
	for _, c := range []struct {
		name   string
		rules  func(*HeatRules)
		s      reachState
		f      reachFacts
		c      *heatCounts
		km     int
		sticky int
		wait   string
	}{
		{name: "cold", s: reachState{Mode: "auto"}, f: ok, c: counts(10, 0, 0)},
		{name: "the first tier", s: reachState{Mode: "auto"}, f: ok, c: counts(34, 0, 0), km: 100, sticky: 1},
		{name: "the second tier", s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(100, 0, 0), km: 300, sticky: 2},
		{name: "the third waits", s: reachState{Mode: "auto", Km: 300, Sticky: 2}, f: ok, c: counts(334, 0, 0), km: 300, sticky: 3, wait: "review"},
		{name: "the third let through", s: reachState{Mode: "auto", Km: 300, Sticky: 3, OkKm: 1000}, f: ok, c: counts(334, 0, 0), km: 1000, sticky: 3},
		{name: "just fallen", s: reachState{Mode: "auto", Km: 300, Sticky: 2}, f: ok, c: counts(34, 0, 0), km: 300, sticky: 2},
		{name: "five hours below", s: reachState{Mode: "auto", Km: 300, Sticky: 2, LowAt: ago(5 * time.Hour)}, f: ok, c: counts(34, 0, 0), km: 300, sticky: 2},
		{name: "six hours below", s: reachState{Mode: "auto", Km: 300, Sticky: 2, LowAt: ago(6 * time.Hour)}, f: ok, c: counts(34, 0, 0), km: 100, sticky: 1},
		{name: "not in the plaza", s: reachState{Mode: "auto", Km: 300, Sticky: 2}, f: reachFacts{takes: true, farOK: true}, c: counts(100, 0, 0)},
		{name: "one that stays in its city", s: reachState{Mode: "auto"}, f: reachFacts{live: true, farOK: true}, c: counts(100, 0, 0), sticky: 2},
		{name: "the writer's switch", s: reachState{Mode: "auto", Km: 300, Sticky: 2}, f: reachFacts{live: true, takes: true}, c: counts(100, 0, 0), sticky: 2},
		{name: "the writer's heat made up", s: reachState{Mode: "auto"}, f: reachFacts{live: true, takes: true, farOK: true, gamed: true}, c: counts(100, 0, 0), sticky: 2},
		{name: "its own heat made up", s: reachState{Mode: "manual", SetKm: 500, Km: 500}, f: reachFacts{live: true, takes: true, farOK: true, gamed: true, void: true}, c: counts(100, 0, 0)},
		{name: "held", s: reachState{Mode: "held", SetKm: 100, Km: 100, Sticky: 1}, f: ok, c: counts(100, 0, 0), km: 100, sticky: 2},
		{name: "held at home", s: reachState{Mode: "held"}, f: ok, c: counts(100, 0, 0), sticky: 2},
		{name: "kept local", s: reachState{Mode: "local", Km: 300, Sticky: 2}, f: ok, c: counts(100, 0, 0), sticky: 2},
		{name: "pushed, no heat", s: reachState{Mode: "manual", SetKm: 500}, f: ok, c: counts(0, 0, 0), km: 500},
		{name: "pushed everywhere", s: reachState{Mode: "manual", SetKm: heatWorldKm}, f: ok, c: counts(0, 0, 0), km: heatWorldKm},
		{name: "pushed, the writer says no", s: reachState{Mode: "manual", SetKm: 500}, f: reachFacts{live: true, takes: true}, c: counts(0, 0, 0)},
		{name: "pushed, one that stays in its city", s: reachState{Mode: "manual", SetKm: 500}, f: reachFacts{live: true, farOK: true}, c: counts(0, 0, 0), km: 500},
		{name: "the push over", s: reachState{Mode: "manual", SetKm: 500, Km: 500, Until: ago(time.Minute)}, f: ok, c: counts(34, 0, 0), km: 100, sticky: 1},
		{name: "reported", s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(110, 0, 1), km: 100, sticky: 2, wait: "reports"},
		{name: "reported, the rule off", rules: func(r *HeatRules) { r.HoldReports = false }, s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(110, 0, 1), km: 300, sticky: 2},
		// 80 people, 60 of them new: 20 + 30 = 50 counted, 150: the first tier, three in four new
		{name: "mostly new", s: reachState{Mode: "auto"}, f: ok, c: counts(80, 60, 0), sticky: 1, wait: "new"},
		{name: "mostly new, out already", s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(80, 60, 0), km: 100, sticky: 1},
		{name: "mostly new, out already, a tier more", s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(260, 200, 0), km: 100, sticky: 2, wait: "new"},
		{name: "mostly new, let through", s: reachState{Mode: "auto", OkKm: 100}, f: ok, c: counts(80, 60, 0), km: 100, sticky: 1},
		{name: "mostly new, the rule off", rules: func(r *HeatRules) { r.NewShare = 0 }, s: reachState{Mode: "auto"}, f: ok, c: counts(80, 60, 0), km: 100, sticky: 1},
		{name: "the whole country", rules: func(r *HeatRules) { r.Tiers = []HeatTier{{Scope: "country", Heat: 50, Gate: "auto"}} }, s: reachState{Mode: "auto"}, f: ok, c: counts(34, 0, 0), km: heatAllKm, sticky: 1},
		{name: "everywhere", rules: func(r *HeatRules) { r.Tiers = []HeatTier{{Scope: "world", Heat: 50, Gate: "auto"}} }, s: reachState{Mode: "auto"}, f: ok, c: counts(34, 0, 0), km: heatWorldKm, sticky: 1},
		{name: "a tier taken away", rules: func(r *HeatRules) { r.Tiers = r.Tiers[:1] }, s: reachState{Mode: "auto", Km: 300, Sticky: 2}, f: ok, c: counts(100, 0, 0), km: 100, sticky: 1},
		// a tier moved further out while the post is read: it waits for the
		// new distance and keeps where it is, or what the platform let through
		{name: "mostly new, out already, the tier moved out", rules: func(r *HeatRules) { r.Tiers[0].Km = 150 }, s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(80, 60, 0), km: 100, sticky: 1, wait: "new"},
		{name: "let through, the tier moved out", rules: func(r *HeatRules) { r.Tiers[2].Km = 1500 }, s: reachState{Mode: "auto", Km: 1000, Sticky: 3, OkKm: 1000}, f: ok, c: counts(334, 0, 0), km: 1000, sticky: 3, wait: "review"},
		{name: "let through, the tier moved in", rules: func(r *HeatRules) { r.Tiers[2].Km = 800 }, s: reachState{Mode: "auto", Km: 1000, Sticky: 3, OkKm: 1000}, f: ok, c: counts(334, 0, 0), km: 800, sticky: 3},
		{name: "a tier now waits, never let through", rules: func(r *HeatRules) { r.Tiers[0].Gate = "review" }, s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(34, 0, 0), sticky: 1, wait: "review"},
		// what looks made up waits for the platform, and stays where it is (§10)
		{name: "doubtful", s: reachState{Mode: "auto"}, f: reachFacts{live: true, takes: true, farOK: true, flag: "surge"}, c: counts(34, 0, 0), sticky: 1, wait: "suspect"},
		{name: "doubtful, looked at", s: reachState{Mode: "auto"}, f: reachFacts{live: true, takes: true, farOK: true, flag: "surge", flagOK: true}, c: counts(34, 0, 0), km: 100, sticky: 1},
		{name: "doubtful, out already", s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: reachFacts{live: true, takes: true, farOK: true, flag: "bait"}, c: counts(34, 0, 0), km: 100, sticky: 1},
		{name: "doubtful, out already, a tier more", s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: reachFacts{live: true, takes: true, farOK: true, flag: "mutual"}, c: counts(100, 0, 0), km: 100, sticky: 2, wait: "suspect"},
		{name: "doubtful, out already, the tier moved out", rules: func(r *HeatRules) { r.Tiers[0].Km = 150 }, s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: reachFacts{live: true, takes: true, farOK: true, flag: "bait"}, c: counts(34, 0, 0), km: 100, sticky: 1, wait: "suspect"},
		{name: "doubtful and at a tier that waits", s: reachState{Mode: "auto", Km: 300, Sticky: 2}, f: reachFacts{live: true, takes: true, farOK: true, flag: "surge"}, c: counts(334, 0, 0), km: 300, sticky: 3, wait: "review"},
		// a tier asks for people too (RC23): hot enough for the second with
		// too few behind it, a post stays in the first
		{name: "too few people for the second", rules: func(r *HeatRules) { r.Tiers[1].People = 150 }, s: reachState{Mode: "auto"}, f: ok, c: counts(100, 0, 0), km: 100, sticky: 1},
		{name: "too few people for the first", rules: func(r *HeatRules) { r.Tiers[0].People = 150 }, s: reachState{Mode: "auto"}, f: ok, c: counts(100, 0, 0)},
		// out for the rules' days, it rises no further (RC25), and falls as any other
		{name: "old, hot at last", s: reachState{Mode: "auto"}, f: reachFacts{live: true, takes: true, farOK: true, old: true}, c: counts(100, 0, 0)},
		{name: "old, stays where it is", s: reachState{Mode: "auto", Tier: 1, Km: 100, Sticky: 1}, f: reachFacts{live: true, takes: true, farOK: true, old: true}, c: counts(100, 0, 0), km: 100, sticky: 1},
		{name: "old, falls", s: reachState{Mode: "auto", Tier: 2, Km: 300, Sticky: 2, LowAt: ago(7 * time.Hour)}, f: reachFacts{live: true, takes: true, farOK: true, old: true}, c: counts(34, 0, 0), km: 100, sticky: 1},
		// sent back from a tier by its readers, it does not rise to it again (RC24)
		{name: "sent back before", s: reachState{Mode: "auto", Km: 100, Sticky: 1, Back: 2, Tried: 1}, f: ok, c: counts(334, 0, 0), km: 100, sticky: 1},
		{name: "sent back from the first", s: reachState{Mode: "auto", Back: 1}, f: ok, c: counts(334, 0, 0)},
		{name: "sent back, pushed by hand", s: reachState{Mode: "manual", SetKm: 500, Back: 1}, f: ok, c: counts(0, 0, 0), km: 500},
	} {
		rules := r
		// a case changes its own table, not the next one's
		rules.Tiers = slices.Clone(r.Tiers)
		if c.rules != nil {
			c.rules(&rules)
		}
		c.f.cuts, c.f.base = rules.cutsOf(nil), 0.2
		n, _, _ := rules.reach(c.s, c.f, c.c, now)
		if n.Km != c.km || n.Sticky != c.sticky || n.Wait != c.wait {
			t.Errorf("%s: read %d km further, by tier %d, waiting %q; want %d, %d, %q", c.name, n.Km, n.Sticky, n.Wait, c.km, c.sticky, c.wait)
		}
	}
	ok.cuts, ok.base = r.cutsOf(nil), 0.2
	// the hours below a tier are counted from when it fell, and forgotten when it is back
	n, _, _ := r.reach(reachState{Mode: "auto", Km: 300, Sticky: 2}, ok, counts(34, 0, 0), now)
	if n.LowAt == nil || !n.LowAt.Equal(now) {
		t.Errorf("when it fell: %v", n.LowAt)
	}
	n, _, _ = r.reach(reachState{Mode: "auto", Km: 300, Sticky: 2, LowAt: ago(time.Hour)}, ok, counts(100, 0, 0), now)
	if n.LowAt != nil {
		t.Errorf("back at its tier: %v", n.LowAt)
	}
	if _, expired, _ := r.reach(reachState{Mode: "local", Until: ago(time.Second)}, ok, counts(0, 0, 0), now); !expired {
		t.Error("what the platform set for a time does not end")
	}
	if n, expired, _ := r.reach(reachState{Mode: "local"}, ok, counts(100, 0, 0), now); expired || n.Mode != "local" {
		t.Error("what the platform set for no time ended")
	}
}

// Each step further is asked of the readers there (RC24): once fifty of
// those a tier is new to met the post, what they did with it is held
// against the average; under half of it the post goes back a tier at once
// and stays there, else the tier is its to keep.
func TestHeatStepBack(t *testing.T) {
	r := defaultHeatRules()
	r.Tiers = oldTiers()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	f := reachFacts{live: true, takes: true, farOK: true, cuts: r.cutsOf(nil), base: 0.2}
	// 100 people of its city commented (300 points); far readers from near
	// it met it, some of whom liked it (1 point each)
	with := func(farViews int, farLikes float64) *heatCounts {
		c := commenters(100, 0, 0)
		c.views = [4]int{200, farViews}
		c.w["like"] = &[4]float64{0, farLikes}
		c.kinds["like"] = HeatCount{People: int(farLikes)}
		return c
	}
	at2 := reachState{Mode: "auto", Tier: 2, Km: 300, Sticky: 2}
	for _, c := range []struct {
		name            string
		s               reachState
		c               *heatCounts
		km, back, tried int
		sent            bool
	}{
		// 49 readers: too few to say
		{"too few to say", at2, with(49, 0), 300, 0, 0, false},
		// 50 readers, 5 points: 0.1 a reader, half of 0.2: kept (not under a half)
		{"just enough", at2, with(50, 5), 300, 0, 2, false},
		// 50 readers, 4 points: 0.08 a reader, 0.4 of the average: back to
		// nothing, since both tiers of this table are new to the same readers
		{"too little", at2, with(50, 4), 0, 1, 0, true},
		// the first tier's readers kept it before: the second is asked, and sends it back one
		{"too little for the second", reachState{Mode: "auto", Tier: 2, Km: 300, Sticky: 2, Tried: 1}, with(50, 4), 100, 2, 1, true},
		// asked and kept: not asked again, whatever comes after
		{"kept before", reachState{Mode: "auto", Tier: 2, Km: 300, Sticky: 2, Tried: 2}, with(500, 0), 300, 0, 2, false},
		// only where it is read: at home nobody further away is asked
		{"at home", reachState{Mode: "auto"}, with(500, 0), 300, 0, 0, false},
		// the platform's own push is not the readers' to send back
		{"pushed by hand", reachState{Mode: "manual", SetKm: 300, Km: 300}, with(500, 0), 300, 0, 0, false},
	} {
		n, _, back := r.reach(c.s, f, c.c, now)
		if n.Km != c.km || n.Back != c.back || n.Tried != c.tried || back != c.sent {
			t.Errorf("%s: read %d km further, sent back from %d (just now %v), asked up to %d; want %d, %d (%v), %d",
				c.name, n.Km, n.Back, back, n.Tried, c.km, c.back, c.sent, c.tried)
		}
	}
	// 周边 / 全国 / 各地: each is new to its own readers (near, the country, abroad)
	d := defaultHeatRules()
	for tier, want := range map[int]int{1: 1, 2: 2, 3: 3, 0: 0, 4: 0} {
		if got := d.classOf(tier); got != want {
			t.Errorf("tier %d is new to readers of class %d, want %d", tier, got, want)
		}
	}
	// a tier of kilometres past 周边 is new to those further than near
	d.Tiers = []HeatTier{{Scope: "km", Km: 300, Heat: 10, Gate: "auto"}, {Scope: "km", Km: 800, Heat: 20, Gate: "auto"}}
	if d.classOf(1) != 1 || d.classOf(2) != 2 {
		t.Errorf("classes of 300 and 800 km: %d, %d", d.classOf(1), d.classOf(2))
	}
	for km, want := range map[int]string{0: "", 300: "near", heatAllKm - 1: "near", heatAllKm: "country", heatWorldKm: "world"} {
		if got := scopeOfKm(km); got != want {
			t.Errorf("a reach of %d km is %q, want %q", km, got, want)
		}
	}
}
