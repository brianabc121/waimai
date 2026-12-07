package addrtext

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// The four rounds of brian's test sets (web/tests/unitset.test.mjs): the same
// 36400 addresses come out as they do in the browser, word for word, the unit
// in the same place. web/tests/fixtures/unit-golden.json.gz keeps what the browser's rules
// (web/src/unitSplit.ts) find for the calls of its tests and where the unit
// of each of the 36400 addresses is; the back end finds the same.

type golden struct {
	Calls [][]json.RawMessage          `json:"calls"`
	Sets  map[string][]json.RawMessage `json:"sets"`
}

type jsSpan struct {
	Unit     string   `json:"unit"`
	Address  string   `json:"address"`
	From     int      `json:"from"`
	To       int      `json:"to"`
	Parts    []string `json:"parts"`
	Spans    []jsAt   `json:"spans"`
	Building *jsFound `json:"building"`
}
type jsAt struct {
	From int `json:"from"`
	To   int `json:"to"`
}
type jsFound struct {
	S    string `json:"s"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

func asJS(text string, u *UnitSpan) *jsSpan {
	if u == nil {
		return nil
	}
	at := U16(text)
	r := &jsSpan{Unit: u.Unit, Address: u.Address, From: at[u.From], To: at[u.To], Parts: u.Parts, Spans: []jsAt{}}
	if r.Parts == nil {
		r.Parts = []string{}
	}
	for _, x := range u.Spans {
		r.Spans = append(r.Spans, jsAt{at[x.From], at[x.To]})
	}
	if u.Building != nil {
		r.Building = &jsFound{u.Building.S, at[u.Building.From], at[u.Building.To]}
	}
	return r
}

// same: what Go found, put as the browser puts it, is what the file keeps
func same(t *testing.T, what string, got any, want json.RawMessage) {
	t.Helper()
	b, _ := json.Marshal(got)
	var g, w any
	_ = json.Unmarshal(b, &g)
	_ = json.Unmarshal(want, &w)
	if !reflect.DeepEqual(g, w) {
		t.Errorf("%s:\n got  %s\n want %s", what, b, want)
	}
}

func TestSameAsBrowser(t *testing.T) {
	if raceOn {
		t.Skip("36400 addresses: run without -race (ci.yml)")
	}
	f, err := os.Open("../../web/tests/fixtures/unit-golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err := json.NewDecoder(z).Decode(&g); err != nil {
		t.Fatal(err)
	}
	if len(g.Calls) < 500 {
		t.Fatalf("%d calls", len(g.Calls))
	}
	for _, c := range g.Calls {
		var fn, a, b string
		_ = json.Unmarshal(c[0], &fn)
		_ = json.Unmarshal(c[1], &a)
		want := c[len(c)-1]
		what := fn + " " + string(c[1])
		switch fn {
		case "splitUnit":
			var o struct {
				Places  []string `json:"places"`
				Skip    []string `json:"skip"`
				Keep    string   `json:"keep"`
				Country string   `json:"country"`
				Typed   string   `json:"typed"`
			}
			if len(c) > 3 {
				_ = json.Unmarshal(c[2], &o)
				what += " " + string(c[2])
			}
			same(t, what, asJS(a, SplitUnit(a, UnitOpts(o))), want)
		case "unitMarks":
			at := U16(a)
			out := []map[string]any{}
			for _, m := range UnitMarks(a) {
				out = append(out, map[string]any{"at": at[m.At], "s": m.S})
			}
			same(t, what, out, want)
		case "buildingIn":
			var r *jsFound
			if x := BuildingIn(a); x != nil {
				at := U16(a)
				r = &jsFound{x.S, at[x.From], at[x.To]}
			}
			same(t, what, r, want)
		case "buildingKey":
			same(t, what, BuildingKey(a), want)
		case "inStreet":
			_ = json.Unmarshal(c[2], &b)
			same(t, what, InStreet(a, b), want)
		default:
			t.Fatalf("call %s", fn)
		}
	}
	n := 0
	for _, set := range []string{"address-units-7lang.json", "address-units-7lang-r2.json.gz", "address-units-7lang-r3.json.gz", "address-units-7lang-r4.json.gz"} {
		rows, want := fixture(t, set), g.Sets[set]
		if len(rows) != len(want) {
			t.Fatalf("%s: %d rows, golden %d", set, len(rows), len(want))
		}
		for i, r := range rows {
			u := safeSplit(t, r[1], country[r[0]])
			unit, addr := "", r[1]
			if u != nil {
				unit, addr = u.Unit, u.Address
			}
			if normT(unit) != normT(r[3]) || normT(addr) != normT(r[2]) {
				t.Errorf("%s %s: %q\n unit %q want %q\n addr %q want %q", set, r[0], r[1], unit, r[3], addr, r[2])
			}
			var got any
			if j := asJS(r[1], u); j != nil {
				got = []any{j.From, j.To, j.Spans, j.Building}
			}
			same(t, set+" "+r[1], got, want[i])
			n++
		}
	}
	if n != 36400 {
		t.Errorf("%d addresses", n)
	}
}
