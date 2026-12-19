package phone

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

type phoneCase struct {
	Note   string         `json:"note"`
	In     string         `json:"in"`
	Region string         `json:"region"`
	Use    string         `json:"use"`
	Want   map[string]any `json:"want"`
}

func loadCases(t *testing.T) (core, countries []phoneCase) {
	t.Helper()
	b, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Core      []phoneCase `json:"core"`
		Countries []phoneCase `json:"countries"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f.Core, f.Countries
}

// project is what a case compares: the number only when it can be kept.
func project(r Result) map[string]any {
	m := map[string]any{}
	if r.Error == "" && r.E164 != "" {
		m["e164"] = r.E164
	}
	for k, v := range map[string]string{"ext": r.Ext, "country": r.Country, "kind": r.Kind, "error": r.Error,
		"warn": r.Warn, "suggest": r.Suggest, "suggest_country": r.SuggestCountry} {
		if v != "" {
			m[k] = v
		}
	}
	if r.Need != 0 {
		m["need"] = float64(r.Need)
	}
	if len(r.Fixes) > 0 {
		f := make([]any, len(r.Fixes))
		for i, x := range r.Fixes {
			f[i] = x
		}
		m["fixes"] = f
	}
	return m
}

func TestCoreCases(t *testing.T) {
	core, _ := loadCases(t)
	if len(core) < 40 {
		t.Fatalf("only %d core cases", len(core))
	}
	for _, c := range core {
		got := project(Check(c.In, c.Region, Use(c.Use)))
		for _, k := range []string{"error", "warn"} {
			if got[k] != c.Want[k] && !(got[k] == nil && c.Want[k] == "") {
				t.Errorf("%s: %q %s %s: %s = %v, want %v (got %v)", c.Note, c.In, c.Region, c.Use, k, got[k], c.Want[k], got)
			}
		}
		for k, w := range c.Want {
			if !reflect.DeepEqual(got[k], w) {
				t.Errorf("%s: %q %s %s: %s = %v, want %v (got %v)", c.Note, c.In, c.Region, c.Use, k, got[k], w, got)
			}
		}
	}
}

func TestCountryCases(t *testing.T) {
	_, countries := loadCases(t)
	if len(countries) < 27*30 {
		t.Fatalf("only %d country cases", len(countries))
	}
	for _, c := range countries {
		got := project(Check(c.In, c.Region, Use(c.Use)))
		if !reflect.DeepEqual(got, c.Want) {
			t.Errorf("%s: %q %s %s: got %v, want %v", c.Note, c.In, c.Region, c.Use, got, c.Want)
		}
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"0966 802 9171":     "+639668029171",
		"+63 0966 802 9171": "+639668029171",
		"639668029171":      "+639668029171",
		"0901 802 9171":     "+639018029171", // a range not known yet is still a number
		"(02) 8123 4567":    "+63281234567",
		"0966 802 917":      "",
		"9171":              "",
		"abc":               "",
		"":                  "",
	} {
		if got := Normalize(in, "PH"); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestShown(t *testing.T) {
	for in, want := range map[string][2]string{
		"+6621234567":    {"+66 2 123 4567", "021234567"},
		"+639171234567":  {"+63 917 123 4567", "09171234567"},
		"+8613800000000": {"+86 138 0000 0000", "13800000000"},
		"+862012345678":  {"+86 20 1234 5678", "02012345678"},
		"J*** 4567":      {"J*** 4567", "J*** 4567"},
		"":               {"", ""},
	} {
		if got := International(in); got != want[0] {
			t.Errorf("International(%q) = %q, want %q", in, got, want[0])
		}
		if got := Local(in); got != want[1] {
			t.Errorf("Local(%q) = %q, want %q", in, got, want[1])
		}
	}
}
