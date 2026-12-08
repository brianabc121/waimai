package app

import (
	"strings"
	"testing"
)

// docs/ADDRESS_PASTE_DESIGN.md section 8: what the model says is taken only
// where it is in the text as written, and read by the same rules.
func TestSaidSpans(t *testing.T) {
	text := "Hi po! Juan here\n0917 555 0123\n12 Mango St,\nMakati 🏠 call me"
	got := saidSpans(text, pasteSaid{Name: "Juan", Phone: "0917 555 0123",
		// spaces and new lines may differ; a piece not in the text is dropped
		Address: []string{"12 Mango St, Makati", "Fake Avenue 9"}, Unit: []string{}, Note: []string{"call me", "call me"}})
	want := []PasteForce{{At: [2]int{7, 11}, Kind: "name"}, {At: [2]int{17, 30}, Kind: "phone"}, {At: [2]int{31, 50}, Kind: "address"},
		{At: [2]int{54, 61}, Kind: "note"}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%d: %v, want %v", i, got[i], want[i])
		}
	}
	// "５" is 5, a piece is taken once
	if s := saidSpans("Room ５０１ Room 501", pasteSaid{Unit: []string{"Room 501", "Room 501", "Room 501"}}); len(s) != 2 || s[1].At != [2]int{9, 17} {
		t.Fatalf("%v", s)
	}
	if s := saidSpans("abc", pasteSaid{Name: "  "}); len(s) != 0 {
		t.Fatalf("%v", s)
	}
}

func TestSaidMerge(t *testing.T) {
	text := "Hi po! Juan here\n0917 555 0123\nUnit 1203 Asten Residences Tower 2, Makati\npls call"
	in := pasteIn{Text: text, Country: "PH"}
	in.Said = saidSpans(text, pasteSaid{Name: "Juan", Phone: "0917 555 0123", Address: []string{"Unit 1203 Asten Residences Tower 2, Makati"},
		Note: []string{"pls call"}})
	r := parsePaste(in)
	f := r.Fields
	// the unit split off the address by the rules; nothing the model gave is sure
	if fv(f.Name) != "Juan" || f.Name.By != "model" || f.Name.Sure {
		t.Fatalf("name %+v", f.Name)
	}
	if fv(f.Phone) != "+639175550123" || f.Phone.By != "rule" {
		t.Fatalf("phone %+v", f.Phone)
	}
	if fv(f.Address) != "Asten Residences Tower 2, Makati" || f.Address.By != "model" || f.Address.Sure {
		t.Fatalf("address %+v", f.Address)
	}
	if fv(f.Unit) != "Unit 1203" || f.Unit.By != "model" || f.Unit.Sure {
		t.Fatalf("unit %+v", f.Unit)
	}
	if fv(f.Note) != "pls call" || f.Note.Sure {
		t.Fatalf("note %+v", f.Note)
	}
	// "Hi po!" and "here" are used for nothing
	if len(r.Unused) != 2 {
		t.Fatalf("unused %v", r.Unused)
	}
	if r.doubt != "" {
		t.Fatalf("asked again: %q", r.doubt)
	}
	// a part the person said the kind of stays theirs; a name with digits is not one
	in.Force = []PasteForce{{At: [2]int{7, 16}, Kind: "name"}}
	in.Said = append(in.Said, PasteForce{At: [2]int{17, 30}, Kind: "name"})
	r = parsePaste(in)
	if fv(r.Fields.Name) != "Juan here" || r.Fields.Name.By != "you" {
		t.Fatalf("name %+v", r.Fields.Name)
	}
	in.Force = nil
	in.Said = []PasteForce{{At: [2]int{31, 40}, Kind: "name"}}
	if r = parsePaste(in); r.Fields.Name != nil && r.Fields.Name.By == "model" {
		t.Fatalf("name %+v", r.Fields.Name)
	}
}

func TestPasteDoubt(t *testing.T) {
	cust, desk := pasteWho{Source: "customer"}, pasteWho{Source: "desk"}
	for _, c := range []struct {
		text, who, want string
	}{
		// sure
		{"Lisa 0917 555 0123\n4001 IT Park Tower 2, Cebu City\n到了打电话", "customer", ""},
		// greetings and thanks, "or" between two numbers are no reason
		{"你好，麻烦送到这里\n王小姐 136 6650 9984\n臺北市中山區浣溪路13巷351號\n谢谢老板！", "customer", ""},
		// words left
		{"Juan here\n0917 555 0123\n12 Mango Street, Makati", "customer", "left"},
		// no address
		{"pls deliver to Ate Joy, 0917 555 0188, Unit 5 Bldg C Mango Residences", "customer", "address"},
		// a number and an address, no name: a name may be in the address (a customer's paste only)
		{"Hi po! Juan here 0917 555 0123 12 Mango Street Makati", "customer", "name"},
		{"12 Mango Street Makati 0917 555 0123", "desk", ""},
	} {
		w := cust
		if c.who == "desk" {
			w = desk
		}
		r := parsePaste(pasteIn{Text: c.text, Country: "PH"})
		if d := pasteDoubt(r, w); d != c.want {
			t.Errorf("%q: %q, want %q", c.text, d, c.want)
		}
	}
	// asked for a name, only the name is taken
	said := []PasteForce{{At: [2]int{0, 2}, Kind: "name"}, {At: [2]int{3, 9}, Kind: "address"}}
	if s := saidFor("name", said); len(s) != 1 || s[0].Kind != "name" {
		t.Fatalf("%v", s)
	}
	if s := saidFor("name", said[1:]); len(s) != 0 {
		t.Fatalf("%v", s)
	}
	if s := saidFor("left", said); len(s) != 2 {
		t.Fatalf("%v", s)
	}
}

func TestPasteLang(t *testing.T) {
	for text, want := range map[string]string{
		"张伟 13800138000 北京市朝阳区": "zh", "Unit 5 Mango Residences": "en", "東京都渋谷区 ビル3階": "ja",
		"Số 12 đường Lê Lợi": "vi", "12 rue de l'Église, bâtiment B": "fr", "คอนโด ลุมพินี อาคาร B": "th",
		"شارع الملك فهد": "ar", "ရန်ကုန် လမ်း": "my", "ផ្លូវ ២៧១": "km", "서울시 강남구": "ko", "0917 555 0123": "",
		"王小虎 0917 123 4567\nPK1YJKZ Garden, 12楼1203室\n到楼下打电话": "zh", "王小虎 0917 123 4567 Unit 5, Asten Residences Tower 2, Makati City": "en",
	} {
		if got := pasteLang(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// "加进测试集": the numbers of a report are made up before it is kept.
func TestPasteDraft(t *testing.T) {
	text := "Ate Joy 0917 555 0188 / 0918 222 3344\nUnit 5 Bldg C Mango Residences, Makati"
	r := parsePaste(pasteIn{Text: text, Country: "PH"})
	d := pasteDraft(pasteReportData{Text: text, Country: "PH", Fields: r.Fields, Alt: r.Alt, Kinds: []PasteForce{},
		Final: &PasteFinal{Name: "Joy", Unit: "Unit 5"}})
	if strings.Contains(d.Text, "555 0188") || strings.Contains(d.Text, "222 3344") || !strings.HasPrefix(d.Text, "Ate Joy 0917 555 0123 / 0918 555 0123") {
		t.Fatalf("%q", d.Text)
	}
	if d.Want.Phone != "+639175550123" || len(d.Want.Alt) != 1 || d.Want.Alt[0] != "+639185550123" || d.Want.Name != "Joy" || d.Want.Unit != "Unit 5" {
		t.Fatalf("%+v", d.Want)
	}
	if d.Want.Address == "" || strings.Contains(d.Want.Address, "Unit 5") {
		t.Fatalf("%+v", d.Want)
	}
}
