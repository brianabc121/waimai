package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The pages' "转人工" button says it in the reader's language (oc.human in
// web/src/opsChat.ts and web/src/locales): each of them hands the
// conversation to the platform's people (docs/OPS_API_DESIGN.md YY50).
func TestOpsHumanWordsEveryLanguage(t *testing.T) {
	root := filepath.Join("..", "..", "web", "src")
	src, err := os.ReadFile(filepath.Join(root, "opsChat.ts"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`'oc\.human': \['([^']+)', '([^']+)'\]`).FindStringSubmatch(string(src))
	if m == nil {
		t.Fatal("oc.human is not in opsChat.ts")
	}
	words := map[string]string{"zh": m[1], "en": m[2]}
	files, err := filepath.Glob(filepath.Join(root, "locales", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("locales: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var d map[string]string
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		words[filepath.Base(f)] = d["oc.human"]
	}
	for lang, w := range words {
		if w == "" || !opsAskedHuman(w) || !opsAskedHuman("  "+w+"  ") {
			t.Errorf("%s: %q does not ask for a person", lang, w)
		}
	}
	if opsAskedHuman("人工智能是什么") || opsAskedHuman("hello") {
		t.Error("other words ask for nobody")
	}
}
