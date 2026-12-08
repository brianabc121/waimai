package app

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// docs/ADDRESS_PASTE_DESIGN.md section 10: the pasted-message test set (1400
// messages in seven languages, testdata/paste-7lang.mjs), the ways it went
// wrong in the browser (P1–P10) and the cases of the browser's old tests.

func TestPasteSet(t *testing.T) {
	fh, err := os.Open("testdata/paste-7lang.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	z, err := gzip.NewReader(fh)
	if err != nil {
		t.Fatal(err)
	}
	var set []struct {
		Lang    string    `json:"lang"`
		Country string    `json:"country"`
		Text    string    `json:"text"`
		Want    PasteWant `json:"want"`
	}
	if err := json.NewDecoder(z).Decode(&set); err != nil {
		t.Fatal(err)
	}
	if len(set) != 1400 {
		t.Fatalf("%d messages", len(set))
	}
	wrong := map[string]int{}
	for i, c := range set {
		r := parsePaste(pasteIn{Text: c.Text, Country: c.Country, Near: storeNear(c.Country)})
		if w := pasteWrong(r, c.Want); w != "" {
			wrong[c.Lang]++
			if wrong[c.Lang] <= 4 {
				t.Errorf("%s #%d (way %d) %q:\n  %s", c.Lang, i, i%200%10, c.Text, w)
			}
		}
	}
	for l, n := range wrong {
		t.Errorf("%s: %d of 200 wrong", l, n)
	}
}

// The ways the browser's rules went wrong (P1–P10, section 2) and the cases
// of its tests (web/tests/pastetext.test.mjs, now here).
func TestPasteCases(t *testing.T) {
	cases := []struct {
		country, text string
		w             PasteWant
	}{
		// P1: a building of a compound is the address's
		{"CN", "深圳市南山区雨杉路111号5棟1525室", PasteWant{Address: "深圳市南山区雨杉路111号5棟", Unit: "1525室"}},
		// P2: a number before the place is the street's outside the Philippines
		{"TH", "Somchai 0812345678\n272 Sukhumvit Plaza", PasteWant{Name: "Somchai", Phone: "+66812345678", Address: "272 Sukhumvit Plaza"}},
		// P3: 淘宝's four lines
		{"CN", "收货人: 张三\n手机号码: 13800138000\n所在地区: 北京市朝阳区\n详细地址: 建国路93号院3号楼1单元502",
			PasteWant{Name: "张三", Phone: "+8613800138000", Address: "北京市朝阳区 建国路93号院3号楼", Unit: "1单元502"}},
		// P4: one line with commas
		{"CN", "张三，13800138000，北京市朝阳区建国路93号", PasteWant{Name: "张三", Phone: "+8613800138000", Address: "北京市朝阳区建国路93号"}},
		// P5: the label's name is only the name
		{"CN", "收货人：王小姐 13800138000 深圳市南山区雨杉路111号", PasteWant{Name: "王", Title: "ms", Phone: "+8613800138000", Address: "深圳市南山区雨杉路111号"}},
		{"CN", "收货人：王小姐 深圳市南山区雨杉路111号 13800138000", PasteWant{Name: "王", Title: "ms", Phone: "+8613800138000", Address: "深圳市南山区雨杉路111号"}},
		// P6: the number, then a unit by itself
		{"PH", "Lisa 09175550123 4001 Trump Tower Makati", PasteWant{Name: "Lisa", Phone: "+639175550123", Address: "Trump Tower Makati", Unit: "4001"}},
		// P7: an English name on its line
		{"PH", "Juan dela Cruz\n09175550123\nBlk 9 Lot 3 Phase 2 Camella Homes, Bacoor",
			PasteWant{Name: "Juan dela Cruz", Phone: "+639175550123", Address: "Blk 9 Lot 3 Phase 2 Camella Homes, Bacoor"}},
		// P8: คุณ is a title
		{"TH", "คุณสมชาย 081 234 5678\n99/1 ซอยสุขุมวิท 11 แขวงคลองเตยเหนือ เขตวัฒนา กรุงเทพ 10110",
			PasteWant{Name: "สมชาย", Phone: "+66812345678", Address: "99/1 ซอยสุขุมวิท 11 แขวงคลองเตยเหนือ เขตวัฒนา กรุงเทพ 10110"}},
		// P10: a map link sent in WhatsApp
		{"PH", "陈志明 0917 555 0123\nhttps://maps.google.com/?q=14.5547,121.0244", PasteWant{Name: "陈志明", Phone: "+639175550123", Point: []float64{14.5547, 121.0244}}},
		{"PH", "王小姐\n14.55470, 121.02440", PasteWant{Name: "王", Title: "ms", Point: []float64{14.5547, 121.0244}}},

		// web/tests/pastetext.test.mjs
		{"PH", "陈志明 0917 555 0123\nAsten Residences Tower 2, 12楼1203室\n到楼下打电话",
			PasteWant{Name: "陈志明", Phone: "+639175550123", Address: "Asten Residences Tower 2", Unit: "12楼1203室", Note: "到楼下打电话"}},
		{"PH", "收货人：林小姐\n电话：+63 998 210 4567\n地址：Yakal Garden Suites, 45 Yakal St\n备注：放门口",
			PasteWant{Name: "林", Title: "ms", Phone: "+639982104567", Address: "Yakal Garden Suites, 45 Yakal St", Note: "放门口"}},
		{"PH", "Ms Lisa Wong 9178882468 Unit 1203, Salcedo Tower", PasteWant{Name: "Lisa Wong", Title: "ms", Phone: "+639178882468", Address: "Salcedo Tower", Unit: "Unit 1203"}},
		{"CN", "5栋2单元801室 阳光花园", PasteWant{Address: "阳光花园5栋", Unit: "2单元801室"}},
		{"PH", "Greenbelt Tower 12F", PasteWant{Address: "Greenbelt Tower", Unit: "12F"}},
		{"SG", "Blk 5 #12-03 Orchard", PasteWant{Address: "Blk 5 Orchard", Unit: "#12-03"}},
		{"PH", "Asten Residences Tower 2", PasteWant{Address: "Asten Residences Tower 2"}},
		{"CN", "王先生 138 0013 8000", PasteWant{Name: "王", Title: "mr", Phone: "+8613800138000"}},
		{"PH", "Unit 1203", PasteWant{Unit: "Unit 1203"}},
		{"PH", "陈先生\nAyala Tower One\n9175550123", PasteWant{Name: "陈", Title: "mr", Phone: "+639175550123", Address: "Ayala Tower One"}},
		{"PH", "  \n ", PasteWant{}},
		{"PH", "Ayala Tower One 9175550123", PasteWant{Phone: "+639175550123", Address: "Ayala Tower One"}},
		{"PH", "陈小姐 0917 555 9901\n12 Jupiter St", PasteWant{Name: "陈", Title: "ms", Phone: "+639175559901", Address: "12 Jupiter St"}},
		{"PH", "Blk 9 Lot 3 Sampaguita", PasteWant{Address: "Blk 9 Lot 3 Sampaguita"}},
		{"PH", "Rose Garden\n09175550123", PasteWant{Phone: "+639175550123", Address: "Rose Garden"}},
		{"PH", "陈先生 0917 555 0123\n4001 Trump Tower Makati\n到了打电话",
			PasteWant{Name: "陈", Title: "mr", Phone: "+639175550123", Address: "Trump Tower Makati", Unit: "4001", Note: "到了打电话"}},
		{"PH", "6750 Ayala Ave, Makati", PasteWant{Address: "6750 Ayala Ave, Makati"}},
		{"CN", "张三 13800138000\n福原街65号地下室3楼", PasteWant{Name: "张三", Phone: "+8613800138000", Address: "福原街65号", Unit: "地下室3楼"}},
		{"CN", "李四 13800138000\n人民路12号3楼301", PasteWant{Name: "李四", Phone: "+8613800138000", Address: "人民路12号", Unit: "3楼301"}},
		{"CN", "李四 13800138000\n国贸大厦5F-2", PasteWant{Name: "李四", Phone: "+8613800138000", Address: "国贸大厦", Unit: "5F-2"}},
		{"CN", "李四 13800138000\n中山路88号A座1201", PasteWant{Name: "李四", Phone: "+8613800138000", Address: "中山路88号A座", Unit: "1201"}},

		// more
		{"PH", "Hi! here's my address po\nJuan 09175550123 / 09185550124\nUnit 5B Tower 2 Avida, Makati\nPlease call when you arrive",
			PasteWant{Name: "Juan", Phone: "+639175550123", Alt: []string{"+639185550124"}, Address: "Tower 2 Avida, Makati", Unit: "Unit 5B", Note: "Please call when you arrive"}},
		{"PH", "Juan 09175550123 / 0917 555 0123\nUnit 5B Tower 2 Avida", PasteWant{Name: "Juan", Phone: "+639175550123", Address: "Tower 2 Avida", Unit: "Unit 5B"}},
		{"CN", "张三 13800138000 北京市朝阳区建国路93号院3号楼1单元502 到了打电话",
			PasteWant{Name: "张三", Phone: "+8613800138000", Address: "北京市朝阳区建国路93号院3号楼", Unit: "1单元502", Note: "到了打电话"}},
		{"FR", "Mme Claire Dubois\n06 12 34 56 78\n12 rue de la Paix, 75002 Paris\nDigicode 1234A, 3e étage",
			PasteWant{Name: "Claire Dubois", Title: "ms", Phone: "+33612345678", Address: "12 rue de la Paix, 75002 Paris", Note: "Digicode 1234A, 3e étage"}},
		{"AE", "السيد أحمد علي 050 123 4567\nبرج خليفة، شقة 1203، دبي", PasteWant{Name: "أحمد علي", Title: "mr", Phone: "+971501234567", Address: "برج خليفة، دبي", Unit: "شقة 1203"}},
		{"MM", "ဦးအောင်ကျော် 09 450 012 345\nအမှတ် 12၊ ဗိုလ်ချုပ်လမ်း၊ ရန်ကုန်", PasteWant{Name: "အောင်ကျော်", Title: "mr", Phone: "+959450012345", Address: "အမှတ် 12၊ ဗိုလ်ချုပ်လမ်း၊ ရန်ကုန်"}},
		{"KH", "លោក សុខា 012 345 678\nផ្ទះលេខ 12 ផ្លូវ 271 សង្កាត់ទួលទំពូង ភ្នំពេញ", PasteWant{Name: "សុខា", Title: "mr", Phone: "+85512345678", Address: "ផ្ទះលេខ 12 ផ្លូវ 271 សង្កាត់ទួលទំពូង ភ្នំពេញ"}},
		{"PH", "Grace Park 0917 555 0123\nGreenbelt Residences", PasteWant{Name: "Grace Park", Phone: "+639175550123", Address: "Greenbelt Residences"}},
		{"US", "(415) 555-2671 Kevin\n1600 Amphitheatre Pkwy, Mountain View, CA 94043", PasteWant{Name: "Kevin", Phone: "+14155552671", Address: "1600 Amphitheatre Pkwy, Mountain View, CA 94043"}},
		// the second set (section 19): a 9 of every script, emojis as labels, a
		// name after the address, a title with a word of a place, thanks
		{"CN", "林女士\n＋８６ １９７ ６５８０ ５１９３\n杭州市拱墅区木犀西路188号", PasteWant{Name: "林", Title: "ms", Phone: "+8619765805193", Address: "杭州市拱墅区木犀西路188号"}},
		{"AE", "السيدة رنا\n+٩٧١ ٥٠ ٧٥٥ ٦٠٤٩\nشارع مرج الغزلان، دبي", PasteWant{Name: "رنا", Title: "ms", Phone: "+971507556049", Address: "شارع مرج الغزلان، دبي"}},
		{"CN", "🙋 陈女士\n📱 13465464676\n🏠 成都市武侯区松檐街655号", PasteWant{Name: "陈", Title: "ms", Phone: "+8613465464676", Address: "成都市武侯区松檐街655号"}},
		{"CN", "上海市浦东新区泊枫大道401号8栋，1487室\n188-6557-5542\n李娜", PasteWant{Name: "李娜", Phone: "+8618865575542", Address: "上海市浦东新区泊枫大道401号8栋", Unit: "1487室"}},
		{"CN", "深圳市南山区科技园南区10栋 张三 13800138000", PasteWant{Name: "张三", Phone: "+8613800138000", Address: "深圳市南山区科技园南区10栋"}},
		{"FR", "705 impasse des Amandiers, Montpellier, porte 321 Marie Martin\n+33746854462", PasteWant{Name: "Marie Martin", Phone: "+33746854462", Address: "705 impasse des Amandiers, Montpellier", Unit: "porte 321"}},
		{"US", "Miss Olivia Hall\n+18195577184\nNo. 290 Harbour Steps, Boston, MA\nThank you so much", PasteWant{Name: "Olivia Hall", Title: "ms", Phone: "+18195577184", Address: "No. 290 Harbour Steps, Boston, MA"}},
		{"KH", "ឈ្មោះ៖ បុប្ផា\nលេខទំនាក់ទំនង៖ 012 352 385\nខណ្ឌ៖ ភ្នំពេញ\nអាសយដ្ឋាន៖ ផ្ទះលេខ 891 ផ្លូវព្រែកនាគ",
			PasteWant{Name: "បុប្ផា", Phone: "+85512352385", Address: "ភ្នំពេញ ផ្ទះលេខ 891 ផ្លូវព្រែកនាគ"}},
		{"US", "David Nguyen8195552559\n777 Slatewater Close, Portland, OR", PasteWant{Name: "David Nguyen", Phone: "+18195552559", Address: "777 Slatewater Close, Portland, OR"}},
		// a postcode or a house number is never a number to call
		{"FR", "12 rue de la Paix 75002 Paris", PasteWant{Address: "12 rue de la Paix 75002 Paris"}},
		{"TH", "99/1 ซอยสุขุมวิท 11 กรุงเทพ 10110", PasteWant{Address: "99/1 ซอยสุขุมวิท 11 กรุงเทพ 10110"}},
	}
	for _, c := range cases {
		r := parsePaste(pasteIn{Text: c.text, Country: c.country, Near: storeNear(c.country)})
		if w := pasteWrong(r, c.w); w != "" {
			t.Errorf("%s %q:\n  %s", c.country, c.text, w)
		}
	}
}

// Every address of brian's four test sets pasted by itself (36400): its
// address as the set says, its unit and what the rider is told in the unit
// and the note, and no name or number taken from it (a house number, a
// postcode, a building's name).
func TestPasteAddressesAlone(t *testing.T) {
	if raceOn {
		t.Skip("36400 addresses: run without -race (ci.yml)")
	}
	cc := map[string]string{"zh": "CN", "en": "US", "th": "TH", "fr": "FR", "ar": "AE", "my": "MM", "km": "KH"}
	n := 0
	for _, set := range []string{"address-units-7lang.json", "address-units-7lang-r2.json.gz", "address-units-7lang-r3.json.gz", "address-units-7lang-r4.json.gz"} {
		f, err := os.Open("../../web/tests/fixtures/" + set)
		if err != nil {
			t.Fatal(err)
		}
		var rows [][]string
		if strings.HasSuffix(set, ".gz") {
			z, err := gzip.NewReader(f)
			if err != nil {
				t.Fatal(err)
			}
			err = json.NewDecoder(z).Decode(&rows)
			if err != nil {
				t.Fatal(err)
			}
		} else if err := json.NewDecoder(f).Decode(&rows); err != nil {
			t.Fatal(err)
		}
		f.Close()
		bad := 0
		for _, r := range rows {
			n++
			res := parsePaste(pasteIn{Text: r[1], Country: cc[r[0]]})
			if w := pasteWrong(res, PasteWant{Address: r[2], Details: r[3]}); w != "" {
				if bad++; bad <= 5 {
					t.Errorf("%s %s %q:\n  %s", set, r[0], r[1], w)
				}
			}
		}
		if bad > 0 {
			t.Errorf("%s: %d wrong", set, bad)
		}
	}
	if n != 36400 {
		t.Errorf("%d addresses", n)
	}
}
