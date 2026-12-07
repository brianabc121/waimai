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

// The same four rounds of brian's test set as the desk's (web/tests/unitset.test.mjs):
// a Location with a building has it found, one without has none (section 20); a
// building the rider is told to avoid ("请勿送到31栋", round 4) is not found in the unit.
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
	read("address-units-7lang-r4.json.gz", true)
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
	// round 4: 1900 of each language's 2000 have a building, 50 of them one with a name ("Aster House")
	if len(rows) != 36400 || found != 4590+12950 {
		t.Fatalf("%d rows, %d with a building; want 36400, %d", len(rows), found, 4590+12950)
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
		{"十二幢", "12栋"}, {"二十栋", "20座"}, {"５棟", "5棟"}, {"bât. F", "bloc F"}, {"مبنى ٣", "Block 3"},
		{"22号塔楼", "22栋"}, {"Building 016", "Tower 16"}, {"A-13棟", "Block A-13"}, {"26/5棟", "อาคาร 26/5"},
		{"عمارة رقم 2", "ทาวเวอร์ 2"}, {"တိုက်အမှတ် 5", "တာဝါ 5"}, {"អគារលេខ 6", "អគារខ្ពស់ 6"}, {"ဘလောက် C-20", "บล็อก C-20"}} {
		if buildingKey(c[0]) != buildingKey(c[1]) {
			t.Errorf("%s %s: %q %q", c[0], c[1], buildingKey(c[0]), buildingKey(c[1]))
		}
	}
	for _, c := range [][2]string{{"5栋", "6栋"}, {"Building E-23", "Building E-24"}, {"Building E-23", "Building E"}, {"12/6棟", "12棟"}} {
		if buildingKey(c[0]) == buildingKey(c[1]) {
			t.Errorf("%s is %s", c[0], c[1])
		}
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
		// round 4
		{"广州市番禺区晚枫路门牌704号22号塔楼", "22号塔楼", "广州市番禺区晚枫路门牌704号"},
		{"新北市板橋區青硯東路766/3號26/5棟", "26/5棟", "新北市板橋區青硯東路766/3號"},
		{"高雄市左營區松徑街12巷815-4號A-13棟", "A-13棟", "高雄市左營區松徑街12巷815-4號"},
		{"759-1 Long Alder Walk, Building E-23, Manchester", "Building E-23", "759-1 Long Alder Walk, Manchester"},
		{"186/7 Silver Reed Crescent, Building 12/6, Boston, MA", "Building 12/6", "186/7 Silver Reed Crescent, Boston, MA"},
		{"426 Golden Shrub DriveBuilding 25, Austin, TX", "Building 25", "426 Golden Shrub Drive, Austin, TX"},
		{"970 rue des Troènesbâtiment 1, Grenoble", "bâtiment 1", "970 rue des Troènes, Grenoble"},
		{"12 Ash Way, Portland, ORBuilding P", "Building P", "12 Ash Way, Portland, OR"},
		{"682 ถ.ร่มพุดซ้อน ทาวเวอร์ 28 แขวงห้วยขวาง", "ทาวเวอร์ 28", "682 ถ.ร่มพุดซ้อน แขวงห้วยขวาง"},
		{"หมู่บ้านแก้วอินทร์ บล็อก C-20 ต.วิชิต", "บล็อก C-20", "หมู่บ้านแก้วอินทร์ ต.วิชิต"},
		{"حارة تلة الياقوت، منزل 840، عمارة رقم 2، دبي", "عمارة رقم 2", "حارة تلة الياقوت، منزل 840، دبي"},
		{"အမှတ်(410) သဇင်ဝါလမ်း၊ တိုက်အမှတ် 5၊ မန္တလေး", "တိုက်အမှတ် 5", "အမှတ်(410) သဇင်ဝါလမ်း၊ မန္တလေး"},
		{"မိုးစက်အိမ်ရာ၊ ဘလောက် C-20၊ ရန်ကုန်", "ဘလောက် C-20", "မိုးစက်အိမ်ရာ၊ ရန်ကုန်"},
		{"ရပ်ကွက် 11၊ တာဝါ 24၊ ရန်ကုန်", "တာဝါ 24", "ရပ်ကွက် 11၊ ရန်ကုန်"},
		{"ផ្ទះលេខ 806 អគារខ្ពស់ 6 សង្កាត់ស្លក្រាម", "អគារខ្ពស់ 6", "ផ្ទះលេខ 806 សង្កាត់ស្លក្រាម"},
		{"ផ្លូវលេខ 3A អគារលេខ 24 សង្កាត់ទួលទំពូងទី១", "អគារលេខ 24", "ផ្លូវលេខ 3A សង្កាត់ទួលទំពូងទី១"},
		// a building to avoid is not the address's; the one before it is
		{"玉兰花园1栋，331室，放前台，请勿送到31栋", "1栋", "玉兰花园331室，放前台，请勿送到31栋"},
	} {
		b, ok := findBuilding(c[0])
		if !ok || b.Text != c[1] || withoutBuilding(c[0]) != c[2] {
			t.Errorf("%q: %q %v, without %q; want %q, %q", c[0], b.Text, ok, withoutBuilding(c[0]), c[1], c[2])
		}
	}
	for _, s := range []string{"Henry Tower Road", "Block Party Hall", "Clock Tower 5th Ave", "人民路65号楼下", "12号楼前",
		"星座广场", "Trump Tower Makati", "人民路12号", "อาคารลานโมก แขวงบางรัก", "Tower2", "detour 5 road",
		"331室，放前台，请勿送到31栋", "Apt 1567, Leave at reception. Do not deliver to Building 32.",
		"appartement 638, Laisser à l’accueil. Ne pas déposer au bâtiment 58.", "ห้อง 2522 ฝากที่ประชาสัมพันธ์ อย่าส่งไปที่อาคาร 46",
		"شقة 1123، يُترك عند الاستقبال. لا تسلّم إلى مبنى 53.", "အခန်း 345၊ ဧည့်ကြိုကောင်တာမှာထားပါ။ တိုက် 48ကို မပို့ပါနဲ့။",
		"បន្ទប់ 2629 ទុកនៅតុទទួលភ្ញៀវ។ សូមកុំយកទៅអគារ 44។"} {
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
