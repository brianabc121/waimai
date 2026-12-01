package app

import (
	"strings"
	"testing"
)

// TestPreviewOf: the first 40 characters of a text, in one line; a word for
// everything else (docs/IM_UX_DESIGN.md §7.2).
func TestPreviewOf(t *testing.T) {
	cases := []struct{ kind, body, text, key string }{
		{"text", "好的，马上\n给您换成可乐", "好的，马上 给您换成可乐", ""},
		{"text", strings.Repeat("a", 40), strings.Repeat("a", 40), ""},
		{"text", strings.Repeat("饭", 41), strings.Repeat("饭", 40) + "…", ""},
		{"text", "   ", "", ""},
		{"system", "We are closed until 10:00", "We are closed until 10:00", ""},
		{"image", "tok", "", "sys.push.kind.image"},
		{"voice", "tok", "", "sys.push.kind.voice"},
		{"video", "tok", "", "sys.push.kind.video"},
		{"sticker", "12", "", "sys.push.kind.sticker"},
		{"cards", `[{"k":"item"}]`, "", "sys.push.kind.card"},
		{"order", "", "", "sys.push.kind.order"},
		{"quick", "eta", "", ""},
	}
	for _, c := range cases {
		text, key := previewOf(c.kind, c.body)
		if text != c.text || key != c.key {
			t.Errorf("%s %q: %q %q", c.kind, c.body, text, key)
		}
	}
	for _, k := range pushKindKeys {
		if _, ok := sysTexts[k]; !ok {
			t.Errorf("no words for %s", k)
		}
	}
}
