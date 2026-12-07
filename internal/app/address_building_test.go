package app

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// The same three rounds of brian's test set as the desk's (web/tests/unitset.test.mjs):
// a Location with a building has it found, one without has none (section 20).
func TestBuildingOfTestSet(t *testing.T) {
	var rows [][4]string
	read := func(name string, gz bool) {
		b, err := os.ReadFile("../../web/tests/fixtures/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if gz {
			r, err := gzip.NewReader(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			if b, err = io.ReadAll(r); err != nil {
				t.Fatal(err)
			}
		}
		var x [][4]string
		if err := json.Unmarshal(b, &x); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, x...)
	}
	read("address-units-7lang.json", false)
	read("address-units-7lang-r2.json.gz", true)
	read("address-units-7lang-r3.json.gz", true)
	found := 0
	for _, r := range rows {
		b, ok := findBuilding(r[2])
		if !ok {
			continue
		}
		found++
		if b.Text == "" || buildingKey(b.Text) == "" {
			t.Errorf("%q: building %q", r[2], b.Text)
		}
		// never in the unit any more
		if d, ok := findBuilding(r[3]); ok {
			t.Errorf("%q: a building %q left in the unit %q", r[1], d.Text, r[3])
		}
		if base := withoutBuilding(r[2]); addrKeyGo(base) == "" || addrKeyGo(base) == addrKeyGo(r[2]) {
			t.Errorf("%q: without the building %q", r[2], base)
		}
	}
	if len(rows) != 22400 || found != 4590 {
		t.Fatalf("%d rows, %d with a building; want 22400, 4590", len(rows), found)
	}
}

// addrKeyGo is addr_key (migration 00051) in Go, for tests without a database.
func addrKeyGo(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFKC.String(s))
}

func TestBuildingKey(t *testing.T) {
	for _, c := range [][2]string{{"5棟", "5栋"}, {"五栋", "5号楼"}, {"Building 5", "อาคาร ๕"}, {"B座", "Tower B"},
		{"十二幢", "12栋"}, {"二十栋", "20座"}, {"５棟", "5棟"}, {"bât. F", "bloc F"}, {"مبنى ٣", "Block 3"}} {
		if buildingKey(c[0]) != buildingKey(c[1]) {
			t.Errorf("%s %s: %q %q", c[0], c[1], buildingKey(c[0]), buildingKey(c[1]))
		}
	}
	if buildingKey("5栋") == buildingKey("6栋") {
		t.Error("5栋 is 6栋")
	}
}

func TestFindBuilding(t *testing.T) {
	for _, c := range [][3]string{
		{"高雄市左营區雨杉路111號5棟", "5棟", "高雄市左营區雨杉路111號"},
		{"高雄市左营區雨杉路111號​５棟", "５棟", "高雄市左营區雨杉路111號"},
		{"深圳市南山区白鹭桥路423号B栋", "B栋", "深圳市南山区白鹭桥路423号"},
		{"万达广场3号楼", "3号楼", "万达广场"},
		{"Building E, 324 Cinder Brook Ct", "Building E", "324 Cinder Brook Ct"},
		{"245 Slatewater Close, Tower R, Denver", "Tower R", "245 Slatewater Close, Denver"},
		{"124 Alder Finch Lane, Manchester, Building C", "Building C", "124 Alder Finch Lane, Manchester"},
		{"124 Alder Finch Lane, ManchesterBuilding C", "Building C", "124 Alder Finch Lane, Manchester"},
		{"64 montée de la Prairie Haute, Grenoble, tour C", "tour C", "64 montée de la Prairie Haute, Grenoble"},
		{"รุงเทพมหานคร ตึก M", "ตึก M", "รุงเทพมหานคร"},
		{"شارع عين الورد، القاهرة، مبنى B", "مبنى B", "شارع عين الورد، القاهرة"},
		{"Salcedo Park, Building 5, Makati", "Building 5", "Salcedo Park, Makati"},
	} {
		b, ok := findBuilding(c[0])
		if !ok || b.Text != c[1] || withoutBuilding(c[0]) != c[2] {
			t.Errorf("%q: %q %v, without %q; want %q, %q", c[0], b.Text, ok, withoutBuilding(c[0]), c[1], c[2])
		}
	}
	for _, s := range []string{"Henry Tower Road", "Block Party Hall", "Clock Tower 5th Ave", "人民路65号楼下", "12号楼前",
		"星座广场", "Trump Tower Makati", "人民路12号", "อาคารลานโมก แขวงบางรัก", "Tower2"} {
		if b, ok := findBuilding(s); ok {
			t.Errorf("%q: building %q", s, b.Text)
		}
	}
	for _, c := range [][3]string{
		{"高雄市左營區雨杉路111號", "5棟", "高雄市左營區雨杉路111號5棟"},
		{"324 Cinder Brook Ct, Denver", "Building E", "Building E, 324 Cinder Brook Ct, Denver"},
		{"Avida Tower 2, Makati", "Tower 2", "Avida Tower 2, Makati"},
		{"شارع عين الورد", "مبنى B", "مبنى B، شارع عين الورد"},
	} {
		if got := joinBuilding(c[0], c[1]); got != c[2] {
			t.Errorf("joinBuilding(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
