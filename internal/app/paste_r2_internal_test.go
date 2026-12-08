package app

import (
	"compress/gzip"
	"encoding/json"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"unicode"
)

// The second pasted-message test set (testdata/paste-r2.mjs): 7000 messages
// in 35 ways of writing them, 1000 a language. PASTE_R2_OUT=file writes what
// was read for each, for the table of results.

type pasteR2Case struct {
	ID      string       `json:"id"`
	Lang    string       `json:"lang"`
	Country string       `json:"country"`
	Way     string       `json:"way"`
	Family  string       `json:"family"`
	Text    string       `json:"text"`
	Kinds   []PasteForce `json:"kinds"`
	Want    struct {
		PasteWant
		Cut bool `json:"cut"`
	} `json:"want"`
}

// pasteR2Wrong is pasteWrong with the unit and the note taken in any order
// (each piece there once, nothing else), points within about 10 m (Plus
// Codes and degrees are rounded) and whether the text was cut. Each reason
// is one field.
func pasteR2Wrong(r *PasteResult, c pasteR2Case) []string {
	var bad []string
	f, w := r.Fields, c.Want
	if fv(f.Name) != w.Name {
		bad = append(bad, "name")
	} else if f.Name != nil && f.Name.Title != w.Title {
		bad = append(bad, "title")
	}
	if fv(f.Phone) != w.Phone {
		bad = append(bad, "phone")
	}
	var alt []string
	for _, a := range r.Alt {
		alt = append(alt, a.V)
	}
	if strings.Join(alt, " ") != strings.Join(w.Alt, " ") {
		bad = append(bad, "alt")
	}
	if noJoin(fv(f.Address)) != noJoin(w.Address) {
		bad = append(bad, "address")
	}
	got := lettersOf(fv(f.Unit)) + "\x00" + lettersOf(fv(f.Note))
	n := 0
	ok := true
	for _, p := range []string{w.Details, w.Note} {
		if l := lettersOf(p); l != "" {
			n += len(l)
			if !strings.Contains(strings.ReplaceAll(got, "\x00", ""), l) && !strings.Contains(got, l) {
				ok = false
			}
		}
	}
	if !ok || len(strings.ReplaceAll(got, "\x00", "")) != n {
		bad = append(bad, "unit/note")
	}
	switch {
	case len(w.Point) == 2 && (f.Point == nil || f.Point.Lat == nil || math.Abs(*f.Point.Lat-w.Point[0]) > 1e-4 || math.Abs(*f.Point.Lng-w.Point[1]) > 1e-4):
		bad = append(bad, "point")
	case len(w.Point) == 0 && f.Point != nil:
		bad = append(bad, "point")
	}
	if r.Cut != w.Cut {
		bad = append(bad, "cut")
	}
	return bad
}

// noJoin: noSpace without the commas where two parts were joined ("Paris
// 75011, 314 passage…" and "Paris 75011 314 passage…" say the same)
func noJoin(s string) string {
	return strings.Map(func(c rune) rune {
		if strings.ContainsRune(",，、،၊", c) {
			return -1
		}
		return c
	}, noSpace(s))
}

// digits of every script, 0 to 9 (a run of ten starts each range of Nd)
func TestDigitValue(t *testing.T) {
	for _, r := range unicode.Nd.R16 {
		if r.Stride != 1 || (r.Hi-r.Lo+1)%10 != 0 {
			t.Fatalf("Nd range %x-%x", r.Lo, r.Hi)
		}
	}
	for _, r := range unicode.Nd.R32 {
		if r.Stride != 1 || (r.Hi-r.Lo+1)%10 != 0 {
			t.Fatalf("Nd range %x-%x", r.Lo, r.Hi)
		}
	}
	for _, z := range "0٠۰०০๐໐၀០０𝟎" {
		for d := 0; d < 10; d++ {
			if got := digitValue(z + rune(d)); got != d {
				t.Errorf("%q: %d, want %d", z+rune(d), got, d)
			}
		}
	}
}

// TestPasteSetR2: every message read right but those of
// testdata/paste-r2-known.json, which the rules cannot tell (docs/
// ADDRESS_PASTE_DESIGN.md section 19): a name written right after the
// address with one space and no title ("…Room 0116 Kevin", "…จ.นนทบุรี ห้อง
// 2121 ธนพล") is as much a place's name.
func TestPasteSetR2(t *testing.T) {
	if raceOn {
		t.Skip("7000 messages: run without -race (ci.yml)")
	}
	known := map[string]bool{}
	if os.Getenv("PASTE_R2_FILE") == "" {
		b, err := os.ReadFile("testdata/paste-r2-known.json")
		if err != nil {
			t.Fatal(err)
		}
		var ks []struct{ ID string }
		if err := json.Unmarshal(b, &ks); err != nil {
			t.Fatal(err)
		}
		for _, k := range ks {
			known[k.ID] = true
		}
	}
	file := "testdata/paste-r2.json.gz"
	if f := os.Getenv("PASTE_R2_FILE"); f != "" {
		file = f // another set made by paste-r2.mjs with another seed
	}
	fh, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	z, err := gzip.NewReader(fh)
	if err != nil {
		t.Fatal(err)
	}
	var set []pasteR2Case
	if err := json.NewDecoder(z).Decode(&set); err != nil {
		t.Fatal(err)
	}
	type row struct {
		ID, Lang, Way, Family, Text string
		Kinds                       []PasteForce
		Want                        any
		Got                         map[string]any
		Wrong                       []string
	}
	var rows []row
	byWay, byLang, byWhy := map[string]int{}, map[string]int{}, map[string]int{}
	wrong := 0
	for _, c := range set {
		r := parsePaste(pasteIn{Text: c.Text, Country: c.Country, Near: storeNear(c.Country), Force: c.Kinds})
		bad := pasteR2Wrong(r, c)
		switch {
		case len(bad) > 0 && !known[c.ID]:
			t.Errorf("%s %s %q: %v", c.ID, c.Way, c.Text, bad)
		case len(bad) == 0 && known[c.ID]:
			t.Errorf("%s is read right now: take it out of testdata/paste-r2-known.json", c.ID)
		}
		if len(bad) > 0 {
			wrong++
			byWay[c.Way]++
			byLang[c.Lang]++
			for _, b := range bad {
				byWhy[b]++
			}
		}
		got := map[string]any{"name": fv(r.Fields.Name), "phone": fv(r.Fields.Phone), "address": fv(r.Fields.Address), "unit": fv(r.Fields.Unit),
			"note": fv(r.Fields.Note), "cut": r.Cut}
		if r.Fields.Name != nil {
			got["title"] = r.Fields.Name.Title
		}
		var alt []string
		for _, a := range r.Alt {
			alt = append(alt, a.V)
		}
		got["alt"] = alt
		if p := r.Fields.Point; p != nil && p.Lat != nil {
			got["point"] = []float64{*p.Lat, *p.Lng}
		}
		rows = append(rows, row{c.ID, c.Lang, c.Way, c.Family, c.Text, c.Kinds, c.Want, got, bad})
	}
	if out := os.Getenv("PASTE_R2_OUT"); out != "" {
		b, _ := json.Marshal(rows)
		if err := os.WriteFile(out, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keys := func(m map[string]int) []string {
		var k []string
		for x := range m {
			k = append(k, x)
		}
		sort.Strings(k)
		return k
	}
	for _, k := range keys(byWay) {
		t.Logf("way %s: %d wrong", k, byWay[k])
	}
	for _, k := range keys(byLang) {
		t.Logf("lang %s: %d wrong", k, byLang[k])
	}
	for _, k := range keys(byWhy) {
		t.Logf("field %s: %d wrong", k, byWhy[k])
	}
	t.Logf("%d of %d wrong, %d of them known", wrong, len(set), len(known))
}

// The model asked when the rules are not sure (docs/ADDRESS_PASTE_DESIGN.md
// section 8), on the 7000 messages: it is asked about few of them, and a
// model that answers right fixes the names written right after the address
// (paste-r2-known.json) and breaks none of the messages read right.
func TestPasteModelR2(t *testing.T) {
	if raceOn {
		t.Skip("7000 messages: run without -race (ci.yml)")
	}
	fh, err := os.Open("testdata/paste-r2.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	z, err := gzip.NewReader(fh)
	if err != nil {
		t.Fatal(err)
	}
	var set []pasteR2Case
	if err := json.NewDecoder(z).Decode(&set); err != nil {
		t.Fatal(err)
	}
	asked, fixed, wrong := 0, 0, 0
	for _, c := range set {
		in := pasteIn{Text: c.Text, Country: c.Country, Near: storeNear(c.Country), Force: c.Kinds}
		r := parsePaste(in)
		ok := len(pasteR2Wrong(r, c)) == 0
		if !ok {
			wrong++
		}
		d := pasteDoubt(r, pasteWho{Source: "customer"})
		if d == "" {
			continue
		}
		asked++
		// a model that answers right: the pieces of the right reading
		// (a name with a title is left out: the answer has it with its title)
		s := pasteSaid{Address: []string{c.Want.Address}, Unit: []string{c.Want.Details, c.Want.Unit}, Note: []string{c.Want.Note}}
		if c.Want.Title == "" {
			s.Name = c.Want.Name
		}
		said := saidFor(d, saidSpans(c.Text, s))
		if len(said) == 0 {
			continue
		}
		in.Said = said
		r2 := parsePaste(in)
		bad := pasteR2Wrong(r2, c)
		switch {
		case ok && len(bad) > 0:
			t.Errorf("%s read right, wrong with the model's %v: %v", c.ID, said, bad)
		case !ok && len(bad) == 0:
			fixed++
		}
	}
	t.Logf("asked about %d of %d; %d of %d read wrong fixed", asked, len(set), fixed, wrong)
	if asked > len(set)*8/100 {
		t.Errorf("the model is asked about %d of %d", asked, len(set))
	}
	if fixed < 60 {
		t.Errorf("only %d of %d fixed", fixed, wrong)
	}
}
