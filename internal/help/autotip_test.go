package help

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The tips the helper writes (docs/HELPER_GROW_DESIGN.md ZS61): the
// catalog's own title and place in a pattern, in every language; the
// sentences below are written out by hand from the pattern and the catalog.
func TestAutoTipText(t *testing.T) {
	e := EntryOf("merchant", "m.h.order_print")
	if e == nil {
		t.Fatal("m.h.order_print is not in the catalog")
	}
	say, ok := AutoTipText(e, "")
	if !ok {
		t.Fatal("no tip for m.h.order_print")
	}
	// 找「补打一张小票」？在 订单列表 › 全部订单。: 24 characters, under 40
	if got, want := say["zh"], "找「补打一张小票」？在 订单列表 › 全部订单。"; got != want {
		t.Errorf("zh: %q, want %q", got, want)
	}
	if got, want := say["en"], "Looking for “Print a ticket again”? It is under Order list › All orders."; got != want {
		t.Errorf("en: %q, want %q", got, want)
	}
	for _, l := range Langs {
		if say[l] == "" || strings.Contains(say[l], "{") {
			t.Errorf("%s: %q", l, say[l])
		}
	}
	if len(autoTipSay) != len(Langs) || len(autoTipGo) != len(Langs) {
		t.Errorf("the patterns are in %d and %d languages, want %d", len(autoTipSay), len(autoTipGo), len(Langs))
	}

	// no place in the side menu: the short pattern, its button shows the way
	nowhere := &Entry{ID: "m.x", Title: Text{"zh": "导出发票", "en": "Export invoices"}}
	say, ok = AutoTipText(nowhere, "")
	if !ok || say["zh"] != "找「导出发票」？我带你去。" || say["en"] != "Looking for “Export invoices”? I can show you." {
		t.Errorf("no place: %v %q", ok, say)
	}
	// 找「 and 」？我带你去。 are 9 characters: a title of 32 is 41, over 40
	long := &Entry{ID: "m.y", Title: Text{"zh": strings.Repeat("长", 32), "en": "Long"}}
	if _, ok := AutoTipText(long, ""); ok {
		t.Error("a tip of 41 characters was written")
	}
	// 31: 40, as many as a tip says
	edge := &Entry{ID: "m.z", Title: Text{"zh": strings.Repeat("长", 31), "en": "Long"}}
	if say, ok := AutoTipText(edge, ""); !ok || utf8.RuneCountInString(say["zh"]) != 40 {
		t.Errorf("a tip of 40 characters: %v %q", ok, say["zh"])
	}
	if _, ok := AutoTipText(nil, ""); ok {
		t.Error("a tip of no entry")
	}
}

func TestAutoTipIDs(t *testing.T) {
	if got := AutoTipID("merchant", 12); got != "t.m.auto.12" {
		t.Errorf("id %q", got)
	}
	if got := AutoTipKey(12); got != "fh.tip.auto.12" {
		t.Errorf("key %q", got)
	}
	for id, n := range map[string]int64{"t.m.auto.12": 12, "t.c.auto.3": 3, "t.m.pf.12": 0, "t.m.auto.x": 0, "t.m.auto.0": 0, "m.auto.4": 0} {
		if got := AutoTipN(id); got != n {
			t.Errorf("AutoTipN(%q) = %d, want %d", id, got, n)
		}
	}
}
