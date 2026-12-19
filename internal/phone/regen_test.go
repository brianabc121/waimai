package phone

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestRegenerate writes the countries part of testdata/cases.json again from
// what Check says now, after the metadata is updated: GEN=1 go test
// ./internal/phone -run TestRegenerate. Look at what changed (git diff) and
// run web tests/phone.test.mjs: the pages must say the same.
func TestRegenerate(t *testing.T) {
	if os.Getenv("GEN") == "" {
		t.Skip()
	}
	var f struct {
		About     string      `json:"about"`
		Core      []phoneCase `json:"core"`
		Countries []phoneCase `json:"countries"`
	}
	b, _ := os.ReadFile("testdata/cases.json")
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	for i := range f.Countries {
		c := &f.Countries[i]
		c.Want = project(Check(c.In, c.Region, Use(c.Use)))
	}
	line := func(c phoneCase) string {
		var sb strings.Builder
		enc := json.NewEncoder(&sb)
		enc.SetEscapeHTML(false)
		enc.Encode(c)
		return "  " + strings.TrimSpace(sb.String())
	}
	arr := func(cs []phoneCase) string {
		ls := make([]string, len(cs))
		for i, c := range cs {
			ls[i] = line(c)
		}
		return "[\n" + strings.Join(ls, ",\n") + "\n ]"
	}
	ab, _ := json.Marshal(f.About)
	out := "{\n \"about\": " + string(ab) + ",\n \"core\": " + arr(f.Core) + ",\n \"countries\": " + arr(f.Countries) + "\n}\n"
	os.WriteFile("testdata/cases.json", []byte(out), 0o644)
}
