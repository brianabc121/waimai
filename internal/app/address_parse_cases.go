package app

import (
	"math"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// What a paste should be read as, and whether a reading is that: the test
// sets' answers (testdata/paste-*.json.gz) and the platform's own cases
// (address_parse_stats.go, "加进测试集") are compared the same way.

// PasteWant is the right reading of a paste: Details is what the rider is
// told inside the building (the unit, a note with it), compared with the
// unit and the note together; Unit, where Details is "", is the unit alone.
type PasteWant struct {
	Name    string    `json:"name"`
	Title   string    `json:"title"`
	Phone   string    `json:"phone"`
	Alt     []string  `json:"alt"`
	Address string    `json:"address"`
	Details string    `json:"details"`
	Unit    string    `json:"unit"`
	Note    string    `json:"note"`
	Point   []float64 `json:"point"`
}

func fv(f *PasteField) string {
	if f == nil {
		return ""
	}
	return f.V
}

// the same letters and digits, spaces aside ("５" is 5)
func noSpace(s string) string {
	return strings.Join(strings.FieldsFunc(norm.NFKC.String(s), func(c rune) bool { return unicode.IsSpace(c) || c == '\u200b' }), "")
}

func lettersOf(s string) string {
	var b strings.Builder
	for _, c := range norm.NFKC.String(s) {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || unicode.IsMark(c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// pasteWrong says what is wrong with r for w ("" when all is right). The unit
// and the note are compared together: what the rider is told is in one or the
// other (the address box's rules keep it with the unit; a line of its own is
// the note).
func pasteWrong(r *PasteResult, w PasteWant) string {
	var bad []string
	f := r.Fields
	if fv(f.Name) != w.Name || (f.Name != nil && f.Name.Title != w.Title) {
		t := ""
		if f.Name != nil {
			t = f.Name.Title
		}
		bad = append(bad, "name "+fv(f.Name)+"/"+t)
	}
	if fv(f.Phone) != w.Phone {
		bad = append(bad, "phone "+fv(f.Phone))
	}
	var alt []string
	for _, a := range r.Alt {
		alt = append(alt, a.V)
	}
	if strings.Join(alt, " ") != strings.Join(w.Alt, " ") {
		bad = append(bad, "alt "+strings.Join(alt, " "))
	}
	if noSpace(fv(f.Address)) != noSpace(w.Address) {
		bad = append(bad, "address "+fv(f.Address))
	}
	if w.Details != "" || w.Unit == "" {
		if lettersOf(fv(f.Unit)+fv(f.Note)) != lettersOf(w.Details+w.Note) {
			bad = append(bad, "unit "+fv(f.Unit)+" note "+fv(f.Note))
		}
	} else if fv(f.Unit) != w.Unit || fv(f.Note) != w.Note {
		bad = append(bad, "unit "+fv(f.Unit)+" note "+fv(f.Note))
	}
	switch {
	case len(w.Point) == 2 && (f.Point == nil || f.Point.Lat == nil || math.Abs(*f.Point.Lat-w.Point[0]) > 1e-6 || math.Abs(*f.Point.Lng-w.Point[1]) > 1e-6):
		bad = append(bad, "point")
	case len(w.Point) == 0 && f.Point != nil:
		bad = append(bad, "a point")
	}
	return strings.Join(bad, "; ")
}
