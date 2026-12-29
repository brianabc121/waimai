package help

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestTally: each person counts once an entry, by their strongest sign, and
// their no wins; three weak ones are one person, and the against are taken
// off (docs/HELPER_GROW_DESIGN.md ZS56).
func TestTally(t *testing.T) {
	got := Tally([]Signal{
		// fees: a, b strong; c mid; d, e, f, g weak (one person); h against
		{"a", "fees", Strong}, {"a", "fees", Weak}, {"b", "fees", Strong}, {"c", "fees", Mid},
		{"d", "fees", Weak}, {"e", "fees", Weak}, {"f", "fees", Weak}, {"g", "fees", Weak}, {"h", "fees", Against},
		// pause: i said yes, then no: their no wins; j weak, k weak: not a person
		{"i", "pause", Strong}, {"i", "pause", Against}, {"j", "pause", Weak}, {"k", "pause", Weak},
		// sms: nothing but against is not listed; the empty are left out
		{"l", "sms", Against}, {"", "fees", Strong}, {"m", "", Strong}, {"n", "fees", 0},
	})
	want := []Taught{
		{Entry: "fees", People: 2 + 1 + 4/3 - 1, Strong: 2, Mid: 1, Weak: 4, Against: 1},
		{Entry: "pause", People: 0, Weak: 2, Against: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if got := Tally(nil); len(got) != 0 || got == nil {
		t.Fatalf("none: %#v", got)
	}
	// the most people first, then the most strong, then by name
	got = Tally([]Signal{{"a", "z", Mid}, {"b", "y", Strong}, {"c", "x", Strong}, {"d", "x", Mid}})
	if got[0].Entry != "x" || got[1].Entry != "y" || got[2].Entry != "z" {
		t.Fatalf("order: %+v", got)
	}
}

func TestAnchorOK(t *testing.T) {
	for _, s := range []string{"set-save", "ord-card", "co-again", "a1", "x.y_z"} {
		if !AnchorOK(s) {
			t.Errorf("%q is a place", s)
		}
	}
	for _, s := range []string{"", "-x", "Set", "a b", "a\"]", "中文", string(make([]byte, 61))} {
		if AnchorOK(s) {
			t.Errorf("%q is no place", s)
		}
	}
}

func TestPhraseOf(t *testing.T) {
	for _, c := range []struct {
		q     string
		names []string
		want  string
	}{
		{"餐盒费在哪改", nil, "餐盒费"},
		{"珍珠奶茶怎么下架", []string{"珍珠奶茶"}, "下架"},
		{"怎么设置营业时间？", nil, "营业时间"},
		{"我想改一下外卖配送费", nil, "外卖配送费"},
		{"How do I change the packaging fee?", nil, "packaging fee"},
		{"where is my store link", nil, "store link"},
		{"桌号 12 怎么换桌", nil, "桌号 换桌"},
		{"马卡蒂小馆的营业时间", []string{"马卡蒂小馆"}, "营业时间"},
		{"商品分组要怎么多加一个", nil, "商品分组 多加"},
		{"怎么退钱给顾客", nil, "退钱给顾客"},
		{"怎么", nil, ""},
	} {
		if got := PhraseOf(c.q, c.names); got != c.want {
			t.Errorf("PhraseOf(%q) = %q, want %q", c.q, got, c.want)
		}
	}
}

func TestLearnWordCheck(t *testing.T) {
	for p, want := range map[string]string{
		"餐盒费":            "",
		"packaging fee":  "",
		"86":             "",
		"[PHONE_1] 改号":   "veiled",
		"www.example 链接": "link",
		"a@b 邮箱":         "link",
		"桌号 123":         "digits",
		"":               "empty",
		"的":              "little",
		"费":              "short",
		"一二三四五六七八九十一二三四五六七八九十一":                   "long",
		"alpha beta gamma delta epsilon zeta eta": "long",
	} {
		if got := PhraseWhy(p); got != want {
			t.Errorf("PhraseWhy(%q) = %q, want %q", p, got, want)
		}
	}
}

func TestLearnConflict(t *testing.T) {
	// 改营业时间 is m.h.hours's (or another entry's) already: not learned for a second
	e := SaysOf(nil, "merchant", "营业时间")
	if e == nil {
		t.Fatal("营业时间 leads somewhere already")
	}
	if SaysOf(nil, "merchant", "餐盒费奇怪说法") != nil {
		t.Fatal("a phrase nobody says leads nowhere")
	}
	// what the platform added counts too
	ov := (&Overlay{}).Within("merchant", "m.h.fees", "zh", "餐盒费奇怪说法", nil)
	if got := SaysOf(ov, "merchant", "餐盒费奇怪说法"); got == nil || got.ID != "m.h.fees" {
		t.Fatalf("the platform's word: %v", got)
	}
	a, b := EntryOf("merchant", "m.h.fees"), EntryOf("merchant", "m.h.store_basics")
	if a == nil || b == nil {
		t.Fatal("entries")
	}
	_ = Related(a, b) // either way: it only says whether a phrase of both is an order
}

func TestLearnRegress(t *testing.T) {
	qs, err := Questions()
	if err != nil {
		t.Fatal(err)
	}
	// a word that keeps every sentence where it was
	safe := (&Overlay{}).Within("merchant", "m.h.fees", "zh", "餐盒费", nil)
	if lost, was, now := Lost(nil, safe, "merchant", qs); len(lost) != 0 || now < was {
		t.Fatalf("餐盒费 loses %d sentences (%d → %d)", len(lost), was, now)
	}
	// a word that takes a common sentence elsewhere: the first merchant
	// question's words, taught to an entry it does not want
	var q Question
	for _, x := range qs {
		if x.Side == "merchant" && x.Lang == "zh" && len(x.Want) == 1 {
			q = x
			break
		}
	}
	other := "m.h.fees"
	if q.Want[0] == other {
		other = "m.h.pause"
	}
	var bad *Overlay
	for i := 0; i < 3; i++ { // three words of it, enough to push the wanted one out of the first three
		bad = bad.Within("merchant", []string{other, "m.h.pause", "m.h.timing"}[i], "zh", q.Q, nil)
	}
	lost, _, _ := Lost(nil, bad, "merchant", qs)
	if !slices.ContainsFunc(lost, func(x Question) bool { return x.Q == q.Q }) {
		t.Fatalf("%q taught to three other entries is lost: %v", q.Q, lost)
	}
}

func TestLearnOrder(t *testing.T) {
	out := []Found{{E: &Entry{ID: "a"}, Score: 0.9}, {E: &Entry{ID: "x"}, Score: 0.8}, {E: &Entry{ID: "b"}, Score: 0.7}, {E: &Entry{ID: "c"}, Score: 0.6}}
	ordered(out, "怎么退钱给顾客", []Order{{Lang: "zh", Phrase: "退钱", Entries: []string{"b", "c", "a", "z"}}})
	got := []string{}
	for _, f := range out {
		got = append(got, f.E.ID)
	}
	// b, c, a take the places a, b, c had; x keeps its own; z was not found and does not come up
	if strings.Join(got, ",") != "b,x,c,a" {
		t.Fatalf("ordered: %v", got)
	}
	if out[0].Score != 0.9 {
		t.Fatal("the places keep their scores")
	}
	ordered(out, "换桌", []Order{{Lang: "zh", Phrase: "退钱", Entries: []string{"a", "b"}}})
	if out[0].E.ID != "b" {
		t.Fatal("a question without the phrase is not reordered")
	}
}

func TestCountVoices(t *testing.T) {
	v := func(who string, s int, m int64) Voice { return Voice{Who: who, Strength: s, Merchant: m} }
	need := Need{People: 3, Stores: 2}
	// 3 people of 3 merchants (one says so twice): enough
	c := CountVoices([]Voice{v("a", Strong, 1), v("a", Mid, 1), v("b", Mid, 2), v("c", Strong, 3)})
	if c.People != 3 || c.Merchants != 3 {
		t.Fatalf("count %+v", c)
	}
	if why, _ := Enough(c, "merchant", need); why != "" {
		t.Fatalf("enough: %s", why)
	}
	// 2 people: not; 3 people of one merchant (a chain is one): not
	if why, _ := Enough(CountVoices([]Voice{v("a", Strong, 1), v("b", Strong, 2)}), "merchant", need); why != "people" {
		t.Fatalf("two people: %s", why)
	}
	if why, _ := Enough(CountVoices([]Voice{v("a", Strong, 1), v("b", Strong, 1), v("c", Mid, 1)}), "merchant", need); why != "stores" {
		t.Fatalf("one merchant: %s", why)
	}
	// weak signs: three are one, alone they do not teach
	if c := CountVoices([]Voice{v("a", Weak, 1), v("b", Weak, 2), v("c", Weak, 3)}); c.People < 0.99 || c.People > 1.01 {
		t.Fatalf("three weak: %+v", c)
	}
	// against: the person's no wins; a third of the for is too many
	c = CountVoices([]Voice{v("a", Strong, 1), v("a", Against, 1), v("b", Strong, 2), v("c", Strong, 3), v("d", Strong, 4)})
	if c.Against != 1 || c.Strong != 3 {
		t.Fatalf("against %+v", c)
	}
	if why, _ := Enough(c, "merchant", need); why != "against" {
		t.Fatalf("one against three: %s", why)
	}
	// signed up a day before: one of them at most, and mostly new is held
	nw := func(who string, m int64) Voice { x := v(who, Strong, m); x.New = true; return x }
	c = CountVoices([]Voice{nw("a", 1), nw("b", 2), nw("c", 3), v("d", Strong, 4)})
	if c.People != 2 {
		t.Fatalf("new accounts count one: %+v", c)
	}
	if why, held := Enough(c, "merchant", need); why != "suspect" || !held {
		t.Fatalf("mostly new: %s %v", why, held)
	}
	// the platform's support alone is enough
	s := v("p", Strong, 0)
	s.Support = true
	if why, _ := Enough(CountVoices([]Voice{s}), "merchant", need); why != "" {
		t.Fatalf("support: %s", why)
	}
	// a store's staff share its network; two stores on one network are held
	sn := func(who string, m int64, net string) Voice { x := v(who, Strong, m); x.Net = net; return x }
	if why, _ := Enough(CountVoices([]Voice{sn("a", 1, "n1"), sn("b", 1, "n1"), sn("c", 2, "n2"), sn("d", 3, "n3")}), "merchant", need); why != "" {
		t.Fatalf("staff of one store on its network: %s", why)
	}
	if why, held := Enough(CountVoices([]Voice{sn("a", 1, "n1"), sn("b", 2, "n1"), sn("c", 3, "n3")}), "merchant", need); why != "suspect" || !held {
		t.Fatalf("two stores on one network: %s", why)
	}
	// customers: devices and networks, visitors half
	cu := func(who, dev, net string, visitor bool) Voice {
		return Voice{Who: who, Strength: Strong, Device: dev, Net: net, Visitor: visitor}
	}
	c = CountVoices([]Voice{cu("c:1", "d1", "n1", false), cu("c:2", "d2", "n2", false), cu("v:3", "d3", "n3", true), cu("v:4", "d4", "n3", true)})
	if c.People != 3 || c.Devices != 4 || c.Nets != 3 {
		t.Fatalf("customers %+v", c)
	}
	if why, _ := Enough(c, "customer", need); why != "" {
		t.Fatalf("customers enough: %s", why)
	}
	if why, held := Enough(CountVoices([]Voice{cu("c:1", "d1", "n1", false), cu("c:2", "d2", "n1", false), cu("c:3", "d3", "n1", false)}), "customer", need); why != "suspect" || !held {
		t.Fatalf("one network: %s", why)
	}
}

// TestLearnTried: running again only the sentences a phrase touches finds
// what running them all finds.
func TestLearnTried(t *testing.T) {
	qs, err := Questions()
	if err != nil {
		t.Fatal(err)
	}
	var q Question
	for _, x := range qs {
		if x.Side == "merchant" && x.Lang == "zh" && len(x.Want) == 1 {
			q = x
			break
		}
	}
	var bad *Overlay
	for _, e := range []string{"m.h.fees", "m.h.pause", "m.h.timing"} {
		if e != q.Want[0] {
			bad = bad.Within("merchant", e, "zh", q.Q, nil)
		}
	}
	tr := Try(nil, "merchant", qs)
	lost, was, now := tr.Lost(bad, q.Q)
	all, was2, now2 := Lost(nil, bad, "merchant", qs)
	if len(lost) != len(all) || was != was2 || now != now2 || len(lost) == 0 {
		t.Fatalf("tried %d %d→%d, all %d %d→%d", len(lost), was, now, len(all), was2, now2)
	}
	if o := bad.Without("merchant", "zh", "x"); len(o.Words["merchant"]) == 0 {
		t.Fatal("without an order keeps the words")
	}
}

func BenchmarkLearnTry(b *testing.B) {
	qs, _ := Questions()
	for i := 0; i < b.N; i++ {
		Try(nil, "merchant", qs)
	}
}
