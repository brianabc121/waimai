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

// a building's number or letter: "5", "B", "12"
const bldgID = `([A-Za-z]|[0-9]{1,4})`

var (
	// "5棟", "B座", "3号楼", "五栋" (not "65号楼下", "12号楼前": by No. 65 or 12)
	bldgHan = regexp.MustCompile(`([A-Za-z]?[0-9]{1,4}[A-Za-z]?|[A-Za-z]{1,2}|[一二两兩三四五六七八九十〇零]{1,3})\s*(栋|棟|幢|座|[号號][楼樓])`)
	// "Building E", "Tower D", "Block G", "bloc H", "tour C", "bât. F", "Bldg 5"
	bldgLatin = regexp.MustCompile(`(?i)(building|block|tower|bâtiment|bloc|tour)\s+` + bldgID + `|(bldg|blk|bât)(?:\.\s*|\s+)` + bldgID)
	// glued to the town before it: "ManchesterBuilding C", "Strasbourgbâtiment S"
	bldgGlued = regexp.MustCompile(`(Tower|Building|Bldg|Block|Bloc|bâtiment|bloc|tour)\.?\s*([A-Z])`)
	// Thai, Arabic, Burmese, Khmer: "อาคาร G", "ตึก C", "مبنى B", "البرج R", "တိုက် B", "អគារ F"
	bldgOther = regexp.MustCompile(`(อาคาร|ตึก|مبنى|بلوك|البرج|برج|عمارة|တိုက်|အဆောက်အအုံ|អគារ|ប្លុក)\s*` + bldgID)
)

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
	var best []int
	try := func(m []int) {
		if m != nil && (best == nil || m[0] < best[0]) {
			best = m
		}
	}
	for _, m := range bldgHan.FindAllStringIndex(p, -1) {
		w := p[m[0]:m[1]]
		if strings.HasSuffix(w, "楼") || strings.HasSuffix(w, "樓") {
			if strings.ContainsRune("下上顶頂底前后後旁对對门門口边邊", runeAfter(m[1])) {
				continue
			}
		}
		try(m)
		break
	}
	for _, m := range bldgLatin.FindAllStringIndex(p, -1) {
		if m[0] > 0 && unicode.IsLetter(runeBefore(m[0])) || letterOrDigit(runeAfter(m[1])) {
			continue
		}
		try(m)
		break
	}
	for _, m := range bldgGlued.FindAllStringIndex(p, -1) {
		if m[0] == 0 || !unicode.IsLower(runeBefore(m[0])) || letterOrDigit(runeAfter(m[1])) {
			continue
		}
		try(m)
		break
	}
	for _, m := range bldgOther.FindAllStringIndex(p, -1) {
		if letterOrDigit(runeAfter(m[1])) {
			continue
		}
		try(m)
		break
	}
	if best == nil {
		return building{}, false
	}
	start, end := at(best[0]), at(best[1])
	return building{Text: strings.TrimSpace(s[start:end]), Start: start, End: end}, true
}

var (
	bldgWords = regexp.MustCompile(`(?i)栋|棟|幢|座|[号號][楼樓]|building|bldg\.?|block|blk\.?|tower|bâtiment|bât\.?|bloc|tour|อาคาร|ตึก|مبنى|بلوك|البرج|برج|عمارة|တိုက်|အဆောက်အအုံ|អគារ|ប្លុក|[\s.]`)
	hanNum    = map[rune]int{'一': 1, '二': 2, '两': 2, '兩': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9, '〇': 0, '零': 0}
)

// buildingKey is a building as its number or letter alone: "5棟", "5栋",
// "五栋", "5号楼", "Building 5", "อาคาร ๕" are all "5"; "B座" and "Tower B" "b".
func buildingKey(b string) string {
	t := strings.ToLower(bldgWords.ReplaceAllString(plainDigits(b), ""))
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
