package help

import (
	"reflect"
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
