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

// How far a post is read, case by case (§6, §10).
func TestHeatReach(t *testing.T) {
	r := defaultHeatRules()
	r.Mode = "on"
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { x := now.Add(-d); return &x }
	// n whole people commenting, 3 points each; fresh of them new customers
	counts := func(n, fresh int, reports float64) *heatCounts {
		return &heatCounts{kinds: map[string]HeatCount{"comment": {People: n - fresh, New: fresh}}, reports: reports}
	}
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
		{name: "a topic that stays", s: reachState{Mode: "auto"}, f: reachFacts{live: true, farOK: true}, c: counts(100, 0, 0), sticky: 2},
		{name: "the writer's switch", s: reachState{Mode: "auto", Km: 300, Sticky: 2}, f: reachFacts{live: true, takes: true}, c: counts(100, 0, 0), sticky: 2},
		{name: "the writer's heat made up", s: reachState{Mode: "auto"}, f: reachFacts{live: true, takes: true, farOK: true, gamed: true}, c: counts(100, 0, 0), sticky: 2},
		{name: "its own heat made up", s: reachState{Mode: "manual", SetKm: 500, Km: 500}, f: reachFacts{live: true, takes: true, farOK: true, gamed: true, void: true}, c: counts(100, 0, 0)},
		{name: "held", s: reachState{Mode: "held", SetKm: 100, Km: 100, Sticky: 1}, f: ok, c: counts(100, 0, 0), km: 100, sticky: 2},
		{name: "held at home", s: reachState{Mode: "held"}, f: ok, c: counts(100, 0, 0), sticky: 2},
		{name: "kept local", s: reachState{Mode: "local", Km: 300, Sticky: 2}, f: ok, c: counts(100, 0, 0), sticky: 2},
		{name: "pushed, no heat", s: reachState{Mode: "manual", SetKm: 500}, f: ok, c: counts(0, 0, 0), km: 500},
		{name: "pushed, the writer says no", s: reachState{Mode: "manual", SetKm: 500}, f: reachFacts{live: true, takes: true}, c: counts(0, 0, 0)},
		{name: "pushed, a topic that stays", s: reachState{Mode: "manual", SetKm: 500}, f: reachFacts{live: true, farOK: true}, c: counts(0, 0, 0), km: 500},
		{name: "the push over", s: reachState{Mode: "manual", SetKm: 500, Km: 500, Until: ago(time.Minute)}, f: ok, c: counts(34, 0, 0), km: 100, sticky: 1},
		{name: "reported", s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(110, 0, 1), km: 100, sticky: 2, wait: "reports"},
		{name: "reported, the rule off", rules: func(r *HeatRules) { r.HoldReports = false }, s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(110, 0, 1), km: 300, sticky: 2},
		// 80 people, 60 of them new: 20 + 30 = 50 counted, 150: the first tier, three in four new
		{name: "mostly new", s: reachState{Mode: "auto"}, f: ok, c: counts(80, 60, 0), sticky: 1, wait: "new"},
		{name: "mostly new, out already", s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(80, 60, 0), km: 100, sticky: 1},
		{name: "mostly new, out already, a tier more", s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(260, 200, 0), km: 100, sticky: 2, wait: "new"},
		{name: "mostly new, let through", s: reachState{Mode: "auto", OkKm: 100}, f: ok, c: counts(80, 60, 0), km: 100, sticky: 1},
		{name: "mostly new, the rule off", rules: func(r *HeatRules) { r.NewShare = 0 }, s: reachState{Mode: "auto"}, f: ok, c: counts(80, 60, 0), km: 100, sticky: 1},
		{name: "only watched", rules: func(r *HeatRules) { r.Mode = "watch" }, s: reachState{Mode: "auto", Km: 100, Sticky: 1}, f: ok, c: counts(34, 0, 0), sticky: 1},
		{name: "the whole country", rules: func(r *HeatRules) { r.Tiers = []HeatTier{{Heat: 50, All: true, Gate: "auto"}} }, s: reachState{Mode: "auto"}, f: ok, c: counts(34, 0, 0), km: heatAllKm, sticky: 1},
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
	} {
		rules := r
		// a case changes its own table, not the next one's
		rules.Tiers = slices.Clone(r.Tiers)
		if c.rules != nil {
			c.rules(&rules)
		}
		n, _ := rules.reach(c.s, c.f, c.c, now)
		if n.Km != c.km || n.Sticky != c.sticky || n.Wait != c.wait {
			t.Errorf("%s: read %d km further, by tier %d, waiting %q; want %d, %d, %q", c.name, n.Km, n.Sticky, n.Wait, c.km, c.sticky, c.wait)
		}
	}
	// the hours below a tier are counted from when it fell, and forgotten when it is back
	n, _ := r.reach(reachState{Mode: "auto", Km: 300, Sticky: 2}, ok, counts(34, 0, 0), now)
	if n.LowAt == nil || !n.LowAt.Equal(now) {
		t.Errorf("when it fell: %v", n.LowAt)
	}
	n, _ = r.reach(reachState{Mode: "auto", Km: 300, Sticky: 2, LowAt: ago(time.Hour)}, ok, counts(100, 0, 0), now)
	if n.LowAt != nil {
		t.Errorf("back at its tier: %v", n.LowAt)
	}
	if _, expired := r.reach(reachState{Mode: "local", Until: ago(time.Second)}, ok, counts(0, 0, 0), now); !expired {
		t.Error("what the platform set for a time does not end")
	}
	if n, expired := r.reach(reachState{Mode: "local"}, ok, counts(100, 0, 0), now); expired || n.Mode != "local" {
		t.Error("what the platform set for no time ended")
	}
}
