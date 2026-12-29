package help

import (
	"slices"
	"testing"
)

// The parts of 第三批 that touch no database (docs/HELPER_GROW_DESIGN.md
// ZS59, ZS63, ZS71, ZS74); the numbers are worked out by hand.

func TestCardShape(t *testing.T) {
	for _, c := range []struct {
		name  string
		found map[string]float64
		kind  string
		want  []string
	}{
		// 3 of 5 = 60%: the first is the most, not under 60%: an answer of both
		{"most found one", map[string]float64{"a": 3, "b": 2}, "answer", []string{"a", "b"}},
		// 40%, 40%, 20%: three, none the most: which one (ties by id)
		{"spread", map[string]float64{"b": 2, "a": 2, "c": 1}, "choose", []string{"a", "b", "c"}},
		// 80% and exactly a fifth: both
		{"a fifth", map[string]float64{"a": 4, "b": 1}, "answer", []string{"a", "b"}},
		// 5 of 7 = 71%; 1 of 7 = 14% each, under a fifth: only the first
		{"few others", map[string]float64{"a": 5, "b": 1, "c": 1}, "answer", []string{"a"}},
		// five of a fifth each: too many to ask, an answer of the first three
		{"five", map[string]float64{"e": 1, "d": 1, "c": 1, "b": 1, "a": 1}, "answer", []string{"a", "b", "c"}},
		// 1.5 of 2.5 = 60% (visitors count half): not under 60%
		{"halves", map[string]float64{"a": 1.5, "b": 1}, "answer", []string{"a", "b"}},
		{"nobody", map[string]float64{}, "", nil},
		{"none found", map[string]float64{"a": 0}, "", nil},
	} {
		kind, got := CardShape(c.found)
		if kind != c.kind || !slices.Equal(got, c.want) {
			t.Errorf("%s: %s %v, want %s %v", c.name, kind, got, c.kind, c.want)
		}
	}
}

func TestVerdict(t *testing.T) {
	const uses = 20
	for _, c := range []struct {
		name string
		t    TrialCount
		over bool
		want string
	}{
		// 10/20 = 50% against 10/20 = 50%, one bad: no worse
		{"as good", TrialCount{A: 20, AFound: 10, B: 20, BFound: 10, ABad: 1, Round: 1}, false, "promote"},
		// 9/21 = 42.9% against 50%: under, but not ten points under (40%): on
		{"a bit worse", TrialCount{A: 21, AFound: 9, B: 20, BFound: 10, Round: 1}, false, ""},
		{"a bit worse, over", TrialCount{A: 21, AFound: 9, B: 20, BFound: 10, Round: 1}, true, "worse"},
		// 7/20 = 35% against 50%: fifteen points under
		{"worse", TrialCount{A: 20, AFound: 7, B: 20, BFound: 10, Round: 1}, false, "worse"},
		{"two bad", TrialCount{A: 5, AFound: 3, ABad: 2, Round: 1}, false, "bad"},
		// 14 days over with 8 of A: none bad, 5 found
		{"few but good", TrialCount{A: 8, AFound: 5, B: 9, BFound: 7, Round: 1}, true, "promote"},
		{"few, again", TrialCount{A: 8, AFound: 4, B: 9, BFound: 4, Round: 1}, true, "again"},
		{"few again", TrialCount{A: 8, AFound: 4, B: 9, BFound: 4, Round: 2}, true, "few"},
		{"few, one bad", TrialCount{A: 8, AFound: 6, ABad: 1, Round: 2}, true, "few"},
		{"going on", TrialCount{A: 8, AFound: 4, Round: 1}, false, ""},
	} {
		if got := Verdict(c.t, uses, c.over); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if Rate(0, 0) != 0 || Rate(4, 1) != 0.25 {
		t.Errorf("rate: %v %v", Rate(0, 0), Rate(4, 1))
	}
}

func TestMoneyQ(t *testing.T) {
	for q, want := range map[string]bool{
		"顾客怎么退款":                true,
		"这个多少钱":                 true,
		"外卖什么时候到":               true,
		"How much is delivery":  true,
		"I want a refund":       true,
		"包装费在哪设置":               false, // where to set it: words, and an answer
		"配送范围在哪改":               false,
		"how do I print a menu": false,
	} {
		if MoneyQ(q) != want {
			t.Errorf("%q: %v", q, !want)
		}
	}
}

func TestTrialAndWishFor(t *testing.T) {
	o := &Overlay{
		Trials: map[string][]Trial{"merchant": {{
			Entry:   Entry{ID: "m.pf.9", Kind: KFAQ, Title: Text{"zh": "为什么顾客搜不到我的店"}, Words: map[string][]string{"zh": {"顾客搜不到店"}}, Related: []string{"m.a", "m.b"}},
			Learned: 9, Choose: true,
		}}},
		Wishes: map[string][]Wish{"merchant": {{ID: 4, Lang: "zh", Phrase: "导出发票"}}},
	}
	if x := TrialFor(o, "merchant", "为什么顾客搜不到我的店"); x == nil || x.Learned != 9 || !x.Choose {
		t.Fatalf("the trial's own title: %+v", x)
	}
	if x := TrialFor(o, "merchant", "顾客搜不到店"); x == nil || x.Learned != 9 {
		t.Fatalf("one of its words: %+v", x)
	}
	if x := TrialFor(o, "merchant", "打印机连不上"); x != nil {
		t.Fatalf("another question: %+v", x)
	}
	if x := TrialFor(o, "customer", "为什么顾客搜不到我的店"); x != nil {
		t.Fatalf("another side: %+v", x)
	}
	if w := WishFor(o, "merchant", "导出发票"); w == nil || w.ID != 4 {
		t.Fatalf("the wish: %+v", w)
	}
	if w := WishFor(o, "merchant", "打印机连不上"); w != nil {
		t.Fatalf("not the wish: %+v", w)
	}
	if WishFor(nil, "merchant", "导出发票") != nil || TrialFor(nil, "merchant", "x") != nil {
		t.Fatal("no overlay, nothing")
	}
	// trying an answer on the test sentences: the copy has it, the overlay not
	n := o.WithEntry("merchant", Entry{ID: "m.pf.10", Kind: KFAQ})
	if len(n.Entries["merchant"]) != 1 || len(o.Entries["merchant"]) != 0 {
		t.Fatalf("with an entry: %d, overlay %d", len(n.Entries["merchant"]), len(o.Entries["merchant"]))
	}
}
