package app

import "testing"

// docs/ADDRESS_UNIT_DESIGN.md section 7: the unit never goes into the book.
func TestDropUnit(t *testing.T) {
	for _, c := range []struct{ line, unit, want string }{
		{"4001 Trump Tower", "4001", "Trump Tower"},
		{"4001, Trump Tower Manila", "4001", "Trump Tower Manila"},
		{"Unit 4001 Trump Tower", "Unit 4001", "Trump Tower"},
		{"40F 4001 Trump Tower", "40F 4001", "Trump Tower"},
		{"4001 Trump Tower", "40F 4001", "Trump Tower"},
		{"makati Trump tower 4001", "4001", "makati Trump tower"},
		{"#4001 trump tower", "#4001", "trump tower"},
		// a building's own number, a street's, nothing else left: as it was
		{"Avida Tower 2", "2", "Avida Tower 2"},
		{"Trump Tower 40", "40", "Trump Tower 40"},
		{"6750 Ayala Ave", "12F", "6750 Ayala Ave"},
		{"4001", "4001", "4001"},
		{"Trump Tower", "", "Trump Tower"},
		{"Trump Tower 4001 Makati", "4001", "Trump Tower 4001 Makati"},
	} {
		if got := dropUnit(c.line, c.unit); got != c.want {
			t.Errorf("dropUnit(%q, %q) = %q, want %q", c.line, c.unit, got, c.want)
		}
	}
}
