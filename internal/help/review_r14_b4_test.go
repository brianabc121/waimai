package help

import (
	"strings"
	"testing"
)

// A card of the platform's, or one the helper wrote, that answers what a
// sentence wants is the sentence found, wherever it stands; an entry of the
// files that is only about the same is not (review 1184f67 B57d-19).
func TestR14Wants(t *testing.T) {
	q := Question{Side: "merchant", Lang: "zh", Q: "外卖费", Want: []string{"m.h.fees"}}
	fees, pause := EntryOf("merchant", "m.h.fees"), EntryOf("merchant", "m.h.pause")
	if fees == nil || pause == nil {
		t.Fatal("no such entries")
	}
	near := *pause
	near.Related = []string{"m.h.fees"}
	for _, c := range []struct {
		name string
		e    *Entry
		want bool
	}{
		{"itself", fees, true},
		{"another", pause, false},
		{"another about the same", &near, false},
		{"the platform's answer", &Entry{ID: PlatformID("merchant", 7), Kind: KFAQ, Related: []string{"m.h.fees"}}, true},
		{"the platform's answer of another thing", &Entry{ID: PlatformID("merchant", 8), Kind: KFAQ, Related: []string{"m.h.pause"}}, false},
		{"none", nil, false},
	} {
		if got := q.Wants(c.e); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	// and so for the search's first three
	o := &Overlay{Entries: map[string][]Entry{"merchant": {{ID: PlatformID("merchant", 9), Kind: KFAQ, Title: Text{"zh": "外送费问题"}, Words: map[string][]string{"zh": {"外送费问题"}}, Related: []string{"m.h.nowhere"}}}}}
	x := Question{Side: "merchant", Lang: "zh", Q: "外送费问题", Want: []string{"m.h.nowhere"}}
	if RankOf(nil, x) != 0 || RankOf(o, x) != 1 {
		t.Errorf("the card first: %d, %d without it", RankOf(o, x), RankOf(nil, x))
	}
}

// On an entry's own page its tip does not say where that is (B57d-37), and a
// tip there already about it, of the files or of the platform's, is enough
// (B57d-38).
func TestR14AutoTipHere(t *testing.T) {
	print, fees := EntryOf("merchant", "m.h.order_print"), EntryOf("merchant", "m.h.fees")
	if !print.IsAt(print.Page) || print.IsAt("/merchant/menu") || print.IsAt("") {
		t.Errorf("its page is %s", print.Page)
	}
	if e := EntryOf("customer", "c.p.order"); e == nil || !e.IsAt("/o/:token") {
		t.Errorf("an order's own page: %+v", e)
	}
	away, ok := AutoTipText(fees, "/merchant/orders")
	if !ok {
		t.Fatal("no tip")
	}
	at, ok := AutoTipText(fees, fees.Page)
	if !ok || at["zh"] == away["zh"] || strings.Contains(at["zh"], WhereOf(fees, "zh")) {
		t.Errorf("on its own page: %q, elsewhere %q", at["zh"], away["zh"])
	}
	const day = "2027-01-05"
	if !TipAbout(nil, "merchant", "/merchant/orders", "m.h.order_print", day) || TipAbout(nil, "merchant", "/merchant/menu", "m.h.order_print", day) {
		t.Error("the files' tip about printing is on the orders page")
	}
	own := func(t Tip) *Overlay { return &Overlay{Tips: map[string][]Tip{"merchant": {t}}} }
	for _, c := range []struct {
		name string
		t    Tip
		want bool
	}{
		{"on the page", Tip{ID: "t.m.pf.3", Page: "/merchant/promos", Go: "m.h.fees"}, true},
		{"on every page", Tip{ID: "t.m.pf.3", Go: "m.h.fees"}, true},
		{"on another", Tip{ID: "t.m.pf.3", Page: "/merchant/menu", Go: "m.h.fees"}, false},
		{"over", Tip{ID: "t.m.pf.3", Page: "/merchant/promos", Go: "m.h.fees", Until: "2027-01-04"}, false},
		{"one the helper wrote", Tip{ID: AutoTipID("merchant", 3), Page: "/merchant/promos", Go: "m.h.fees"}, false},
	} {
		if got := TipAbout(own(c.t), "merchant", "/merchant/promos", "m.h.fees", day); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
