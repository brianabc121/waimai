package addrtext

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

var country = map[string]string{"zh": "CN", "en": "US", "th": "TH", "fr": "FR", "ar": "AE", "my": "MM", "km": "KH"}
var langs = []string{"zh", "en", "th", "fr", "ar", "my", "km"}

var spaces = regexp.MustCompile(`[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]+`)

func normT(s string) string {
	s = norm.NFKC.String(s)
	s = strings.ReplaceAll(s, "\u200b", "")
	return strings.TrimSpace(spaces.ReplaceAllString(s, " "))
}

func fixture(t *testing.T, name string) [][]string {
	t.Helper()
	f, err := os.Open("../../web/tests/fixtures/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows [][]string
	if strings.HasSuffix(name, ".gz") {
		z, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		err = json.NewDecoder(z).Decode(&rows)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if err := json.NewDecoder(f).Decode(&rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

var keyShape = regexp.MustCompile(`^(?:[a-z](?:-?\d{1,4})?|\d{1,4}(?:/\d{1,3})?)$`)

func TestRound4Buildings(t *testing.T) {
	if raceOn {
		t.Skip("run without -race (ci.yml)")
	}
	rows := fixture(t, "address-units-7lang-r4.json.gz")
	for _, lang := range langs {
		found := 0
		for _, r := range rows {
			if r[0] != lang {
				continue
			}
			if b := BuildingIn(r[2]); b != nil {
				found++
				if !keyShape.MatchString(BuildingKey(b.S)) {
					t.Errorf("%s: key %q of %q", lang, BuildingKey(b.S), b.S)
				}
			}
			if b := BuildingIn(r[3]); b != nil {
				t.Errorf("%s: building %q in unit %q", lang, b.S, r[3])
			}
		}
		if found != 1850 {
			t.Errorf("%s: %d buildings, want 1850", lang, found)
		}
	}
	if BuildingKey("Building E-23") == BuildingKey("Building E-24") {
		t.Error("E-23 and E-24 the same")
	}
	if BuildingKey("Building 016") != BuildingKey("16栋") {
		t.Error("016 and 16栋 differ")
	}
}

func safeSplit(t *testing.T, text, c string) (u *UnitSpan) {
	defer func() {
		if e := recover(); e != nil {
			t.Errorf("panic on %q: %v", text, e)
			u = nil
		}
	}()
	return SplitUnit(text, UnitOpts{Country: c})
}
