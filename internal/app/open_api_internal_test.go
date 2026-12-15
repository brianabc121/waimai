package app

import (
	"strings"
	"testing"
)

// The open API's keys and limits without a database (docs/OPEN_API_DESIGN.md §5.2, §8.2).

func TestOpenKeyToken(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		tok := newOpenKeyToken("live")
		if !strings.HasPrefix(tok, "hm_live_") || len(tok) != len("hm_live_")+openKeyBody+openKeyCheck {
			t.Fatalf("shape: %q", tok)
		}
		if mode, ok := OpenKeyShape(tok); !ok || mode != "live" {
			t.Fatalf("not read back: %q", tok)
		}
		if seen[tok] {
			t.Fatal("the same key twice")
		}
		seen[tok] = true
		// one character changed, the check fails
		b := []byte(tok)
		if b[10] == 'A' {
			b[10] = 'B'
		} else {
			b[10] = 'A'
		}
		if _, ok := OpenKeyShape(string(b)); ok {
			t.Fatalf("a changed key passes: %q", b)
		}
	}
	if mode, ok := OpenKeyShape(newOpenKeyToken("test")); !ok || mode != "test" {
		t.Fatal("a test key")
	}
	for _, bad := range []string{"", "hm_live_", "hm_prod_" + strings.Repeat("A", 40), "sk_live_" + strings.Repeat("A", 40),
		"hm_live_" + strings.Repeat("A", 39), "hm_live_" + strings.Repeat("-", 40)} {
		if _, ok := OpenKeyShape(bad); ok {
			t.Errorf("%q passes", bad)
		}
	}
}

func TestOpenMaskPhone(t *testing.T) {
	for in, want := range map[string]string{
		"+639171234567":  "+63••••••4567",
		"+8613800138000": "+86•••••••8000",
		"+12125550123":   "+1••••••0123",
		"":               "",
		"+63912":         "••••",
		"0917":           "••••",
	} {
		if got := OpenMaskPhone(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestOpenLimitTable(t *testing.T) {
	tb := &OpenLimitTable{Defaults: DefaultOpenLimits,
		merchant: map[int64]map[string]OpenLimit{5: {"read": {50, 100}, "write": {9, 9}}},
		key:      map[int64]map[string]OpenLimit{7: {"read": {1, 2}}}}
	if l := tb.For(7, 5); l.Read != (OpenLimit{1, 2}) || l.Write != (OpenLimit{9, 9}) || l.Heavy != DefaultOpenLimits.Heavy {
		t.Fatalf("the key over the merchant over the defaults: %+v", l)
	}
	if l := tb.For(8, 6); l != DefaultOpenLimits {
		t.Fatalf("no rules: %+v", l)
	}
	h := DefaultOpenLimits.Halved()
	if h.Read != (OpenLimit{5, 10}) || h.Write != (OpenLimit{1, 5}) || h.Quarter != (OpenLimit{2500, 0}) || h.Concurrent.Rate != 2 {
		t.Fatalf("a test key's: %+v", h)
	}
	if DefaultOpenLimits.Read != (OpenLimit{10, 20}) {
		t.Fatal("halving changed the defaults")
	}
}
