package app

// A building of a compound (docs/ADDRESS_UNIT_DESIGN.md section 20): one
// house number of a compound can stand for many buildings, hundreds of
// metres apart ("高雄市左营區雨杉路111號" and its "5棟"). The building is part of
// the address, not the unit: the address book keeps one entry a building,
// each with its own pin. The desk and the customer's pages read it with the
// same rules (web/src/unitSplit.ts BLDG); here it is found again in what is
// sent, so that any order (a staff one, a customer's, one from before) is
// kept by its building.

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// a building's number or letter: "5", "B", "12"; a letter and a number, two
// numbers ("E-23", "12/6", round 4)
const bldgID = `([A-Za-z]-?[0-9]{1,4}|[0-9]{1,4}(?:/[0-9]{1,3})?|[A-Za-z])`

var (
	// "5棟", "B座", "3号楼", "五栋", "A-13棟", "26/5棟", "22号塔楼" (not "65号楼下", "12号楼前": by No. 65 or 12;
	// "6号楼梯" a stairway)
	bldgHan = regexp.MustCompile(`([A-Za-z]-[0-9]{1,4}|[0-9]{1,4}/[0-9]{1,3}|[A-Za-z]?[0-9]{1,4}[A-Za-z]?|[A-Za-z]{1,2}|[一二两兩三四五六七八九十〇零]{1,3})\s*(栋|棟|幢|座|[号號]?塔[楼樓]|[号號][楼樓])`)
	// "Building E", "Tower D", "Block G", "bloc H", "tour C", "bât. F", "Bldg 5"
	bldgLatin = regexp.MustCompile(`(?i)(building|block|tower|bâtiment|bloc|tour)\s+` + bldgID + `|(bldg|blk|bât)(?:\.\s*|\s+)` + bldgID)
	// glued to the town before it: "ManchesterBuilding C", "Strasbourgbâtiment S", "Portland, ORBuilding P"
	bldgGlued = regexp.MustCompile(`(Tower|Building|Bldg|Block|Bloc|bâtiment|bloc|tour)\.?\s*([A-Z])`)
	// … with a number, before the unit glued to it: "DriveBuilding 25Apt 186", "Troènesbâtiment 1appartement 2791"
	bldgGluedN = regexp.MustCompile(`(Tower|Building|Bldg|Block|bâtiment)\.?\s*([0-9]{1,4})`)
	unitNext   = regexp.MustCompile(`^(Room|Unit|Flat|Suite|Apt|Floor|Level|appartement|appt|étage|chambre|bureau|porte)`)
	// Thai, Arabic, Burmese, Khmer: "อาคาร G", "ตึก C", "مبنى B", "البرج R", "တိုက် B", "អគារ F";
	// "ทาวเวอร์ 28", "บล็อก C-20", "عمارة رقم 2", "ဘလောက် C-20", "တိုက်အမှတ် 5", "တာဝါ 24", "អគារលេខ 6", "អគារខ្ពស់ 6"
	bldgOther = regexp.MustCompile(`(อาคาร|ตึก|ทาวเวอร์|บล็อก|مبنى|بلوك|البرج|برج|عمارة(?:\s*رقم)?|တိုက်(?:အမှတ်)?|ဘလောက်|တာဝါ|အဆောက်အအုံ|អគារ(?:លេខ|ខ្ពស់)?|ប្លុក)\s*` + bldgID)
	// where not to go, with the building it names: "请勿送到31栋", "Do not deliver to Building 32.",
	// "တိုက် 48ကို မပို့ပါနဲ့။" (round 4): that building is not the address's (web/src/unitSplit.ts AVOID)
	avoidRe = regexp.MustCompile(`(?i)(请勿|請勿|不要|勿|别|別)(送|放|投)|\b(do\s+not|don['’]t|never)\s+(deliver|leave|drop|bring|go)\b|(^|[^\p{L}])(ne\s+(pas|jamais)\s+(déposer|deposer|livrer|laisser|apporter)|no\s+(dejar|entregar))($|[^\p{L}])|อย่า(ส่ง|วาง|ฝาก|ไป)|ห้าม(ส่ง|วาง|ฝาก)|(^|[^\p{L}\p{M}])لا\s+(تسل\x{0651}?م|توص\x{0651}?ل|تترك|تضع)|မပို့|សូមកុំ|កុំ(យក|ដឹក|ផ្ញើ|ទុក|ដាក់)`)
	// where the parts of an address end (unitSplit.ts SEG)
	partEnd = regexp.MustCompile(`[,，;；、|\n،؛၊()（）—–]|\s/\s|\s{2,}`)
)

// avoided: where s says where not to go, each to the end of its part (bytes).
// Burmese says "do not" last: its sentence starts after the one before.
func avoided(s string) [][2]int {
	var out [][2]int
	a := 0
	ends := append(partEnd.FindAllStringIndex(s, -1), []int{len(s), len(s)})
	for _, e := range ends {
		part := s[a:e[0]]
		if m := avoidRe.FindStringIndex(part); m != nil {
			from := m[0]
			if strings.HasPrefix(part[m[0]:], "မပို့") {
				from = 0
				for _, sep := range []string{"။", ".", "!"} {
					if k := strings.LastIndex(part[:m[0]], sep); k >= 0 && k+len(sep) > from {
						from = k + len(sep)
					}
				}
			}
			out = append(out, [2]int{a + from, e[0]})
		}
		a = e[1]
	}
	return out
}

// plainDigits makes full-width letters and digits and the digits of other
// scripts plain ones, rune for rune, so that places in the text stay.
func plainDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 0xFF01 && r <= 0xFF5E {
			return r - 0xFEE0
		}
		for _, z := range []rune{0x0660, 0x06F0, 0x0966, 0x0E50, 0x1040, 0x17E0} {
			if r >= z && r <= z+9 {
				return '0' + r - z
			}
		}
		return r
	}, s)
}

// building is a building found in an address: as written, and where (bytes of the string given).
type building struct {
	Text       string
	Start, End int
}

// findBuilding: the first building in s.
func findBuilding(s string) (building, bool) {
	p := plainDigits(s)
	// both are the same rune for rune: a place in p is the same rune's in s
	at := func(i int) int { return len(string([]rune(s)[:utf8.RuneCountInString(p[:i])])) }
	runeBefore := func(i int) rune { r, _ := utf8.DecodeLastRuneInString(p[:i]); return r }
	runeAfter := func(i int) rune { r, _ := utf8.DecodeRuneInString(p[i:]); return r }
	letterOrDigit := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) }
	// a building in where not to go is not the address's
	not := avoided(p)
	var best []int
	try := func(m []int) bool {
		for _, n := range not {
			if n[0] <= m[0] && m[1] <= n[1] {
				return false
			}
		}
		if best == nil || m[0] < best[0] {
			best = m
		}
		return true
	}
	for _, m := range bldgHan.FindAllStringIndex(p, -1) {
		w := p[m[0]:m[1]]
		if (strings.HasSuffix(w, "楼") || strings.HasSuffix(w, "樓")) && !strings.ContainsRune(w, '塔') {
			if strings.ContainsRune("下上顶頂底前后後旁对對门門口边邊梯", runeAfter(m[1])) {
				continue
			}
		}
		if try(m) {
			break
		}
	}
	for _, m := range bldgLatin.FindAllStringIndex(p, -1) {
		if m[0] > 0 && unicode.IsLetter(runeBefore(m[0])) || letterOrDigit(runeAfter(m[1])) {
			continue
		}
		if try(m) {
			break
		}
	}
	// glued after a small letter, or after a state's two capitals ("ORBuilding P"; not "bloc", "tour": words end so)
	gluedAfter := func(m []int) bool {
		if m[0] == 0 {
			return false
		}
		if unicode.IsLower(runeBefore(m[0])) {
			return true
		}
		r1, n := utf8.DecodeLastRuneInString(p[:m[0]])
		r2, _ := utf8.DecodeLastRuneInString(p[:m[0]-n])
		return unicode.IsUpper(r1) && unicode.IsUpper(r2) && unicode.IsUpper(rune(p[m[0]]))
	}
	for _, m := range bldgGlued.FindAllStringIndex(p, -1) {
		if !gluedAfter(m) || letterOrDigit(runeAfter(m[1])) {
			continue
		}
		if try(m) {
			break
		}
	}
	for _, m := range bldgGluedN.FindAllStringIndex(p, -1) {
		if m[0] == 0 || !unicode.IsLower(runeBefore(m[0])) || unicode.IsDigit(runeAfter(m[1])) ||
			unicode.IsLetter(runeAfter(m[1])) && !unitNext.MatchString(p[m[1]:]) {
			continue
		}
		if try(m) {
			break
		}
	}
	for _, m := range bldgOther.FindAllStringIndex(p, -1) {
		if letterOrDigit(runeAfter(m[1])) {
			continue
		}
		if try(m) {
			break
		}
	}
	if best == nil {
		return building{}, false
	}
	start, end := at(best[0]), at(best[1])
	return building{Text: strings.TrimSpace(s[start:end]), Start: start, End: end}, true
}

var (
	bldgWords = regexp.MustCompile(`(?i)栋|棟|幢|座|[号號]?塔[楼樓]|[号號][楼樓]|building|bldg\.?|block|blk\.?|tower|bâtiment|bât\.?|bloc|tour|อาคาร|ตึก|ทาวเวอร์|บล็อก|مبنى|بلوك|البرج|برج|عمارة|رقم|တိုက်|အမှတ်|ဘလောက်|တာဝါ|အဆောက်အအုံ|អគារ|លេខ|ខ្ពស់|ប្លុក|[\s.]`)
	hanNum    = map[rune]int{'一': 1, '二': 2, '两': 2, '兩': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9, '〇': 0, '零': 0}
)

// buildingKey is a building as its number or letter alone: "5棟", "5栋",
// "五栋", "5号楼", "Building 5", "อาคาร ๕" are all "5"; "B座" and "Tower B" "b".
func buildingKey(b string) string {
	t := strings.ToLower(bldgWords.ReplaceAllString(plainDigits(b), ""))
	// "Building 016" is 16
	if z := strings.TrimLeft(t, "0"); z != t && (z == "" || z[0] >= '0' && z[0] <= '9') {
		t = z
		if t == "" {
			t = "0"
		}
	}
	if t == "" || strings.IndexFunc(t, func(r rune) bool { _, ok := hanNum[r]; return !ok && r != '十' }) >= 0 {
		return t
	}
	if !strings.ContainsRune(t, '十') {
		var sb strings.Builder
		for _, r := range t {
			sb.WriteByte(byte('0' + hanNum[r]))
		}
		return sb.String()
	}
	a, c, _ := strings.Cut(t, "十")
	n := 10
	if a != "" {
		n = hanNum[[]rune(a)[0]] * 10
	}
	if c != "" {
		n += hanNum[[]rune(c)[0]]
	}
	return strconv.Itoa(n)
}

// withoutBuilding: the address with its building taken out (what is left
// of the compound), separators left over gone.
func withoutBuilding(s string) string {
	b, ok := findBuilding(s)
	if !ok {
		return s
	}
	edge := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.Is(unicode.Cf, r) }
	l, r := strings.TrimFunc(s[:b.Start], edge), strings.TrimFunc(s[b.End:], edge)
	if l == "" || r == "" {
		return l + r
	}
	han := func(x rune) bool { return unicode.Is(unicode.Han, x) || unicode.IsDigit(x) }
	last, _ := utf8.DecodeLastRuneInString(l)
	first, _ := utf8.DecodeRuneInString(r)
	switch {
	case han(last) && han(first) && (unicode.Is(unicode.Han, last) || unicode.Is(unicode.Han, first)):
		return l + r
	case strings.ContainsFunc(s, func(x rune) bool { return unicode.Is(unicode.Arabic, x) }):
		return l + "، " + r
	case strings.ContainsFunc(s, func(x rune) bool { return unicode.Is(unicode.Myanmar, x) }):
		return l + "၊ " + r
	case strings.ContainsFunc(s, func(x rune) bool { return unicode.Is(unicode.Thai, x) || unicode.Is(unicode.Khmer, x) }):
		return l + " " + r
	}
	return l + ", " + r
}

// joinBuilding puts a building said elsewhere (in the unit: "5栋1525室") into
// an address that has none, the way the desk does (withBuilding): after it in
// Chinese, in front of it in the other languages.
func joinBuilding(line, b string) string {
	line = strings.TrimSpace(line)
	if b == "" || line == "" {
		return line
	}
	if has, ok := findBuilding(line); ok && buildingKey(has.Text) == buildingKey(b) {
		return line
	}
	last, _ := utf8.DecodeLastRuneInString(line)
	switch {
	case strings.ContainsFunc(line, func(r rune) bool { return unicode.Is(unicode.Han, r) }):
		if unicode.Is(unicode.Han, last) || unicode.IsDigit(last) {
			return line + b
		}
		return line + " " + b
	case strings.ContainsFunc(line, func(r rune) bool { return unicode.Is(unicode.Arabic, r) }):
		return b + "، " + line
	case strings.ContainsFunc(line, func(r rune) bool { return unicode.Is(unicode.Myanmar, r) }):
		return b + "၊ " + line
	case strings.ContainsFunc(line, func(r rune) bool { return unicode.Is(unicode.Thai, r) || unicode.Is(unicode.Khmer, r) }):
		return b + " " + line
	}
	return b + ", " + line
}
