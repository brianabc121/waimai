package addrtext

// The unit typed into an address as one line (docs/ADDRESS_UNIT_DESIGN.md),
// written again from web/src/unitSplit.ts, rule for rule, in the same order
// and with the same names, so that a change to one is easy to make to the
// other. unit_test.go runs brian's four test sets (36400 addresses) through
// it and compares it with the browser's, address by address.

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// UnitSpan is what splitUnit finds: the unit, the address without it, where the
// unit starts and ends (runes), the pieces taken together into it, where each
// part is when it is written in more places, and a building of a compound
// found with it (part of the address, section 20).
type UnitSpan struct {
	Unit     string
	Address  string
	From, To int
	Parts    []string
	Spans    []Span
	Building *Found
}

// Span is a stretch of the text, in runes.
type Span struct{ From, To int }

// Found is a piece of the text found, with where it is.
type Found struct {
	S        string
	From, To int
}

// UnitOpts are splitUnit's options (unitSplit.ts UnitOpts).
type UnitOpts struct {
	// Places: the store's city, province and district, to tell a postcode ("Makati 1227")
	Places []string
	// Skip: units said not to be one
	Skip []string
	// Keep: a unit put in front of a place chosen for it
	Keep string
	// Country: the store's (ISO code); "" reads as the Philippines
	Country string
	// Typed: what staff wrote in the unit box themselves
	Typed string
}

const hanN = `一二三四五六七八九十两兩〇零`
const num = `[\d` + hanN + `]{1,3}`

// a building, a block or a stairway: "A座", "5栋", "3号楼", "A梯"
const bld = `(?:[A-Za-z]-\d{1,4}|\d{1,4}\/\d{1,3}|[A-Za-z\d]{1,4}|[` + hanN + `]{1,3})\s*(?:栋|棟|幢|座|梯|[号號]?塔[楼樓]|[号號][楼樓](?![下上顶頂底前后後旁对對门門口边邊梯]))`
const uni = `(?:\d{1,5}\/\d{1,3}|` + num + `)\s*(?:单元|單元)`

// a floor: "3楼", "三樓", "12层", "5F"; below the ground "地下室3楼", "负一楼", "-1楼", "B1层"
const flr = `(?:(?:地下室?|负|負)\s*[-－]?|[-－Bb])?` + num + `(?:\s*(?:楼|层|樓|層)|[Ff](?![A-Za-z号號]))`
const roomEnd = `(?:[号號]?室|[号號]房|房|[号號]?[铺舖鋪]|床位?|[号號]?(?:[办辦]公室|商[铺舖鋪]|店[铺舖面]|[车車]位|[门門](?![市口牌诊診店面])))`
const room = `(?:[A-Za-z]?\d{1,5}(?:\/\d{1,3})?(?:-?[A-Za-z])?|[A-Za-z])\s*` + roomEnd + `(?:-[A-Za-z](?![A-Za-z]))?`
const after = `(?:\s*` + room + `|之[` + hanN + `]{1,3}|(?:[-－之]\s*)?[A-Za-z]?\d{1,5}[A-Za-z]?(?:\/\d{1,3})?(?:\s*(?:` + roomEnd + `|[号號]))?)`

// a floor in Roman numerals, I to XXX
const roman = `(?=[IVX])X{0,3}(?:IX|IV|V?I{0,3})(?![A-Za-z\d])`

var cnUnit = js(`(?:(?=[^\dA-Za-z\-－])|(?<![\dA-Za-z]))(?:`+strings.Join([]string{
	`(?:` + bld + `\s*)?(?:` + uni + `\s*)?` + flr + after + `?`,
	`(?:` + bld + `\s*)?` + uni + after + `?`,
	bld + after + `?`,
	room,
	`(?:房[号號]|房[间間][号號]?|[单單]位)\s*[:：]?\s*[A-Za-z]?\d{1,5}[A-Za-z]?(?:-\d{1,5})?`,
	num + `\s*[号號]\s*(?:入口|[楼樓]梯)`,
	`(?<=[(（]\s*)入口\s*\d{1,3}`,
	`卸[货貨][区區]\s*\d{1,3}\s*[号號]?\s*(?:月[台臺])?`,
	`地下室`,
	`地面[层層楼樓](?=\s*(?:$|[,，;；|/／、]|[A-Za-z]?\d))`,
	`(?<![A-Za-z])` + roman + `\s*[楼樓层層]`,
	`(?<=\p{Script=Han}\s*)[BbLl]\d{1,2}(?:-\d{1,4})?(?![\dA-Za-z])`,
	`(?<=\p{Script=Han}\s*)(?<!(?:电话|電話|手机|手機|[Tt][Ee][Ll])[:：]?\s*)\d{1,3}(?:-\d{1,3})?-\d{2,5}(?![\d-]|\s*[号號弄巷])`,
}, "|")+`)`, "")

var enUnit = js(wrapAll([]string{
	`\b(?:unit|rm|room|flat|apt|apartment|suite|shop|stall|kiosk)\.?\s*#?\s*[A-Za-z\d-]{1,8}(?:\/\d{1,4})?\b`,
	`\b\d{1,3}\s*\/?\s*F\b(?![号號])`,
	`\b(?:G|UG|LG|M|B\d{0,2})\s*\/\s*F\b`,
	`\b\d{1,3}(?:st|nd|rd|th)?\s*(?:floor|flr|fl)\b\.?(?!\s*\.?\s*\d)`,
	`\b(?:level|lvl|floor|flr|fl)\.?\s*\d{1,3}\b`,
	`\bground\s*(?:floor|flr|fl)\b`,
	`\bbasement\s*(?:level\s*)?B?\d{1,2}\b`,
	`#\s*[A-Za-z]?\d{1,3}-\d{1,5}\b`,
	`\b[LB]\d{1,2}-\d{1,4}\b`,
}), "i")

// wrapAll: (?:a)|(?:b)|…
func wrapAll(xs []string) string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = `(?:` + x + `)`
	}
	return strings.Join(out, "|")
}

// L: the words of s as alternatives
func L(s string) string { return strings.Join(strings.Fields(s), "|") }

// a unit's number: "1203", "C12", "2015/8", "2619-C", "# 1610", "-2"
const id = `#?\s*(?:-(?=\d))?[A-Za-z]?\d{1,5}[A-Za-z]?(?:[/-](?:\d{1,5}[A-Za-z]?|[A-Za-z]\d{0,5}))?(?![\p{L}\p{N}])`

// a building's letter: "Building E", "ตึก C"
const letter = `[A-Za-z](?![\p{L}\p{N}])`

// where a part of the address starts
const part = `(?<=(?:^|[,，;；|/／(（[［\n:：—–、،؛၊])\s*|\s{2})`

var latPart = L(`office door gate dock bay bureau local porte quai poste place chambre entrance entry entrée entree
  parking\s+(?:space|slot|bay|lot) place\s+de\s+parking parking car\s*park piso planta unidad depto departamento apto oficina puerta`)
var latAny = L(`ste appt appartement logt logement niveau étage etage sous-sol boutique escalier stairwell staircase`)
var latBld = L(`tower building bldg block bloc wing bâtiment bât bat tour`)
var latNext = L(`room rm unit flat apt appt appartement suite ste office bureau floor level niveau étage fl porte door`)

var intlUnit = js(wrapAll([]string{
	part + `(?:` + latPart + `)\.?\s*` + id,
	`(?<![\p{L}\p{N}])(?:` + latAny + `)\.?\s*` + id,
	part + `(?:` + latBld + `)(?:\.\s*|\s+)` + letter,
	`(?:` + latBld + `)(?:\.\s*|\s+)` + letter + `(?=\s*,?\s*(?:` + latNext + `)(?![\p{L}]))`,
	`(?<!\p{N})\d{1,3}\s*(?:e|è|ème|eme|er|re)\s+étage`,
	`(?:` + L(`ห้อง ชั้นใต้ดิน ชั้น ประตูห้อง ประตู ที่จอดรถ ร้านเลขที่ สำนักงาน ช่องขนถ่าย ล็อก ล็อค แผง บูธ ยูนิต ทางเข้า บันได`) + `)\s*` + id,
	`(?<![\p{L}\p{M}])ช\.\s*` + id,
	`(?:ตึก|อาคาร)\s*` + letter,
	`(?:ชั้นล่าง|မြေညီထပ်|ជាន់ផ្ទាល់ដី)(?![\p{L}\p{M}])`,
	part + `(?:rez-de-chaussée|rez-de-chaussee|rdc)(?![\p{L}])`,
	`(?<![\p{L}\p{M}])(?:ال)?(?:` + L(`شقة غرفة طابق دور باب بوابة قبو موقف وحدة مكتب محل معرض مدخل درج`) + `)\s*` + id,
	`(?<=\p{Script=Arabic})ال(?:طابق|دور)\s*` + id,
	`(?<![\p{L}\p{M}])رصيف(?:\s+تحميل)?\s*` + id,
	`(?<![\p{L}\p{M}])(?:ال)?(?:قبو|طابق|دور)\s+(?:ال)?(?:` + L(`أول اول ثاني ثالث رابع خامس أرضي ارضي`) + `)(?![\p{L}])`,
	`(?:` + L(`مبنى عمارة برج البرج بلوك جناح`) + `)\s*` + letter,
	`(?:` + L(`အခန်းတွဲ အခန်း ရုံးခန်း ဆိုင်ခန်း တံခါး ကားရပ်ရန်အကွက် ကားရပ်နေရာ ကုန်ချနေရာ ဂိတ် ဝင်ပေါက် ယူနစ် လှေကား`) + `)\s*` + id,
	`(?<!\p{N})(?:မြေအောက်\s*)?-?\d{1,3}\s*(?:အ?ထပ်|လွှာ)`,
	`(?:တိုက်|အဆောက်အအုံ)\s*` + letter,
	`(?:` + L(`បន្ទប់ ជាន់ក្រោមដី ជាន់ ការិយាល័យ តូប ចំណត ទ្វារ ច្រកចូល កន្លែងដាក់ទំនិញ ហាង យូនីត ជណ្តើរ ជណ្ដើរ`) + `)(?:ទី|លេខ)?\s*` + id,
	`(?:អគារ|ប្លុក)\s*` + letter,
}), "i")

var cased = js(wrapAll([]string{
	part + `B-?\d{1,2}(?=\s*(?:$|[,;|)]|\s+(?![Ll](?:ot)?\.?\s*\d)\p{Ll}))`,
	`(?<=\p{Ll})(?:Tower|Building|Bldg|Block|Bloc|Wing)\.?\s*[A-Z](?![\p{L}\p{N}])`,
	`(?<=[\p{L}\d])(?:Floor|Level|Room|Unit|Flat|Suite|Apt)\.?\s*\d{1,5}(?![\p{L}\p{N}])`,
	`(?<=\d)(?:appartement|appt|apt|étage|chambre|bureau|porte)\.?\s*\d{1,5}(?![\p{L}\p{N}])`,
	`(?<=\p{Lu}\p{Ll}+\s+)(?:porte|door|appt|bureau|chambre)\.?\s*\d{1,5}[A-Za-z]?(?=\s*$)`,
	`(?<![\p{L}])(?:Floor|FLOOR|floor|Level|LEVEL|level|Flr\.?|Fl\.|étage|niveau|ชั้น|ជាន់(?:ទី)?|(?:ال)?(?:طابق|دور))\s*` + roman,
	`(?<![\p{L}\p{N}])` + roman + `\s*(?:အ?ထပ်|လွှာ|(?:e|è|ème|er)\s+étage)`,
}), "")

var weakRe = js(strings.Join([]string{
	`(?:#\s*\d{1,5}[A-Za-z]?|(?:จุด|موقع|အကွက်|ច្រក)\s*\d{1,5})(?![\p{L}\p{N}])`,
	`(?<=[,，;；|/／\n、،؛၊]\s*)(?:Building|Bldg\.?|bâtiment|bât\.|อาคาร|ตึก|တိုက်|အဆောက်အအုံ|مبنى|عمارة|برج|អគារ|ប្លុក)\s*\d{1,4}[A-Za-z]?(?![\p{L}\p{N}])`,
	`(?<=(?:^|[,，;；|/／\n、])\s*)入口\s*\d{1,3}(?!\d)`,
}, "|"), "")

const nump = `\d{1,5}[A-Za-z]?(?:\s*[/-]\s*\d{1,5}[A-Za-z]?)?`
const streetAhead = `ផ្លូវ|មហាវិថី|ถนน|ถ\.|ซอย|ซ\.|شارع|ش\.|طريق|\S*လမ်း`

var houseMark = js(wrapAll([]string{
	`(?<![\p{L}\p{N}])(?:no|nr|n°|nº)\.?\s*` + nump,
	`(?<!ร้าน)(?:บ้าน)?เลขที่\s*` + nump,
	`(?<![\p{L}\p{M}])(?:منزل\s*)?(?:رقم|منزل)\s*` + nump,
	`(?:အိမ်)?အမှတ်\s*\(?\s*` + nump + `\s*\)?`,
	`ផ្ទះលេខ\s*` + nump,
	`[门門]牌\s*` + nump,
	`(?<![\p{L}\p{N}])#\s*` + nump + `(?=\s*(?:` + streetAhead + `))`,
}), "i")

// Digits of other scripts as plain ones, one for one; "−2" a minus.
var zeros = []rune{0x0660, 0x06F0, 0x0966, 0x09E6, 0x0E50, 0x0ED0, 0x1040, 0x17E0}

func asciiR(s []rune) []rune {
	out := make([]rune, len(s))
	for i, c := range s {
		out[i] = c
		if c == 0x2212 {
			out[i] = '-'
			continue
		}
		for _, z := range zeros {
			if c >= z && c <= z+9 {
				out[i] = '0' + (c - z)
				break
			}
		}
	}
	return out
}

// Section 20: a building of a compound
const bid = `(?:[A-Za-z]-?\d{1,4}|\d{1,4}(?:/\d{1,3})?|[A-Za-z])(?![\p{L}\p{N}])`
const bldgWord = `栋|棟|幢|座|[号號]?塔[楼樓]|[号號][楼樓](?![下上顶頂底前后後旁对對门門口边邊梯])`

var bldgRe = js(wrapAll([]string{
	`(?:[A-Za-z]-\d{1,4}|\d{1,4}/\d{1,3}|[A-Za-z]?\d{1,4}[A-Za-z]?|[A-Za-z]{1,2}|[` + hanN + `]{1,3})\s*(?:` + bldgWord + `)`,
	`(?<![\p{L}])(?:building|block|tower|bâtiment|bloc|tour)\s+` + bid,
	`(?<![\p{L}])(?:bldg|blk|bât)(?:\.\s*|\s+)` + bid,
	`(?:อาคาร|ตึก|ทาวเวอร์|บล็อก|مبنى|بلوك|البرج|برج|عمارة(?:\s*رقم)?|တိုက်(?:အမှတ်)?|ဘလောက်|တာဝါ|အဆောက်အအုံ|អគារ(?:លេខ|ខ្ពស់)?|ប្លុក)\s*` + bid,
}), "i")

var bldgGlued = js(strings.Join([]string{
	`(?<=\p{Ll})(?:Tower|Building|Bldg|Block|Bloc|bâtiment|bloc|tour)\.?\s*[A-Z](?![\p{L}\p{N}])`,
	`(?<=\p{Lu}{2})(?:Tower|Building|Bldg|Block)\.?\s*[A-Z](?![\p{L}\p{N}])`,
	`(?<=\p{Ll})(?:Tower|Building|Bldg|Block|bâtiment)\.?\s*\d{1,4}(?!\p{N})(?=[^\p{L}]|$|` + L(`Room Unit Flat Suite Apt Floor Level appartement appt étage chambre bureau porte`) + `)`,
}, "|"), "")

// piece: a stretch of the text found by a rule. weak: never a unit alone;
// note: what the rider is told; bare: a number without a mark ("4001").
type piece struct {
	from, to         int
	weak, note, bare bool
	parts            []*piece
}

func meets(a, b *piece) bool { return a.from < b.to && b.from < a.to }

// jsTrimEnd and jsTrim: String.trimEnd and trim.
func isJSSpace(c rune) bool {
	switch c {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return c >= 0x2000 && c <= 0x200a
}

func trimEndR(s []rune) []rune {
	e := len(s)
	for e > 0 && isJSSpace(s[e-1]) {
		e--
	}
	return s[:e]
}

func trimR(s []rune) []rune {
	s = trimEndR(s)
	a := 0
	for a < len(s) && isJSSpace(s[a]) {
		a++
	}
	return s[a:]
}

func jsTrim(s string) string { return string(trimR([]rune(s))) }

// hitsOf: the pieces re finds in m, without spaces at their ends.
func hitsOf(x *re, m []rune) []*piece {
	var out []*piece
	for _, h := range x.all(m) {
		out = append(out, &piece{from: h.at, to: h.at + len(trimEndR([]rune(h.s)))})
	}
	return out
}

// buildingAt: the first building in m from `from` to `to`
func buildingAt(m []rune, from, to int) *piece {
	t := m[from:to]
	hs := append(bldgRe.all(t), bldgGlued.all(t)...)
	sort.SliceStable(hs, func(i, j int) bool { return hs[i].at < hs[j].at })
	if len(hs) == 0 {
		return nil
	}
	h := hs[0]
	return &piece{from: from + h.at, to: from + h.at + len(trimEndR([]rune(h.s)))}
}

// BuildingIn: the building said in an address (section 20), not one in a
// street's house number; nil when none.
func BuildingIn(text string) *Found {
	s := plain([]rune(text))
	m := asciiR(s)
	house := hitsOf(houseMark, m)
	not := avoided(m)
	for k := 0; k < len(m); {
		b := buildingAt(m, k, len(m))
		if b == nil {
			return nil
		}
		bad := false
		for _, h := range house {
			if meets(b, h) && !(b.from < h.from && h.to <= b.to) {
				bad = true
			}
		}
		for _, n := range not {
			if n.from <= b.from && b.to <= n.to {
				bad = true
			}
		}
		if !bad {
			return &Found{S: string(s[b.from:b.to]), From: b.from, To: b.to}
		}
		k = b.to
	}
	return nil
}

var hanNum = map[rune]int{'一': 1, '二': 2, '两': 2, '兩': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9, '〇': 0, '零': 0}
var bldgWords = js(`栋|棟|幢|座|[号號]?塔[楼樓]|[号號][楼樓]|building|bldg\.?|block|blk\.?|tower|bâtiment|bât\.?|bloc|tour|อาคาร|ตึก|ทาวเวอร์|บล็อก|مبنى|بلوك|البرج|برج|عمارة|رقم|တိုက်|အမှတ်|ဘလောက်|တာဝါ|အဆောက်အအုံ|អគារ|លេខ|ខ្ពស់|ប្លុក|[\s.]`, "i")
var leadZeros = js(`^0+(?=\d)`, "")
var hanNumOnly = js(`^[一二两兩三四五六七八九十〇零]+$`, "")

// BuildingKey: a building as its number or letter alone ("5棟", "五栋", "Building 5" are "5").
func BuildingKey(b string) string {
	t := strings.ToLower(norm.NFKC.String(string(asciiR(plain([]rune(b))))))
	t = bldgWords.replaceStr(t, with(""))
	t = leadZeros.replaceStr(t, with(""))
	if hanNumOnly.tests(t) {
		if !strings.ContainsRune(t, '十') {
			var sb strings.Builder
			for _, c := range t {
				sb.WriteString(strconv.Itoa(hanNum[c]))
			}
			return sb.String()
		}
		parts := strings.SplitN(t, "十", 2)
		a, b2 := 1, 0
		if parts[0] != "" {
			a = hanNum[[]rune(parts[0])[0]]
		}
		if parts[1] != "" {
			b2 = hanNum[[]rune(parts[1])[0]]
		}
		return strconv.Itoa(a*10 + b2)
	}
	return t
}

// marksOf: the unit pieces with a mark in m (digits made plain), overlapping ones as one,
// none on a street's house number.
var hasDigit = js(`\d`, "")
var cnMarkChar = js(`[楼层室房元栋棟幢座樓層铺舖床]`, "")
var enMarkWords = js(`\/\s*F$|ground`, "i")
var letterOrNum = js(`[\p{L}\p{N}]`, "")
var tallRe = js(`^\d{3}\s*\/?\s*F$`, "i")

func marksOf(m []rune) []*piece {
	house := hitsOf(houseMark, m)
	var all []*piece
	for k, x := range []*re{cnUnit, enUnit} {
		for _, h := range x.all(m) {
			u := trimEndR([]rune(h.s))
			ok := hasDigit.test(u)
			if !ok {
				if k == 0 {
					ok = cnMarkChar.test(u)
				} else {
					ok = enMarkWords.test(u)
				}
			}
			if ok {
				all = append(all, &piece{from: h.at, to: h.at + len(u)})
			}
		}
	}
	all = append(all, hitsOf(intlUnit, m)...)
	all = append(all, hitsOf(cased, m)...)
	for _, p := range hitsOf(weakRe, m) {
		p.weak = true
		all = append(all, p)
	}
	for _, p := range all {
		// a "#" written right before it is its own: "| #1514室"
		if p.from > 0 && m[p.from-1] == '#' && !(p.from >= 2 && letterOrNum.test(m[p.from-2:p.from-1])) {
			p.from--
		}
		// a building by itself goes with a unit next to it, never alone
		if b := buildingAt(m, p.from, p.to); b != nil && b.from == p.from && b.to == p.to {
			p.weak = true
		}
	}
	tall := func(p *piece) bool {
		t := m[p.from:p.to]
		if !tallRe.test(t) {
			return false
		}
		n, _ := strconv.Atoi(string(t[:3]))
		return n >= 200
	}
	var ok []*piece
	for _, p := range all {
		if p.to <= p.from || tall(p) {
			continue
		}
		bad := false
		for _, h := range house {
			if meets(p, h) {
				bad = true
				break
			}
		}
		if !bad {
			ok = append(ok, p)
		}
	}
	sort.SliceStable(ok, func(i, j int) bool {
		if ok[i].from != ok[j].from {
			return ok[i].from < ok[j].from
		}
		return ok[i].to > ok[j].to
	})
	var out []*piece
	for _, p := range ok {
		if n := len(out); n > 0 && p.from < out[n-1].to {
			last := out[n-1]
			if p.to > last.to {
				last.to = p.to
			}
			last.weak = last.weak && p.weak
		} else {
			c := *p
			out = append(out, &c)
		}
	}
	return out
}

// Mark is a unit with a mark in a text: where it starts (runes) and what it says.
type Mark struct {
	At int
	S  string
}

// UnitMarks: every unit with a mark in s, in order.
func UnitMarks(s string) []Mark {
	r := []rune(s)
	var out []Mark
	for _, p := range marksOf(asciiR(r)) {
		if !p.weak {
			out = append(out, Mark{At: p.from, S: string(r[p.from:p.to])})
		}
	}
	return out
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

var street = wordSet(`st street ave avenue av road rd blvd boulevard drive dr lane ln highway hwy ext extension
  close crescent mews way grove terrace
  jalan jln jl lorong lrg persiaran lebuh lebuhraya soi thanon calle kalye
  rue chemin allée allee impasse passage montée montee route cours quai bd
  row wharf quay`)
var streetRe = js(`^(?:`+streetAhead+`)`, "")
var building = wordSet(`tower towers residences residence condo condominium building bldg place plaza suites center centre mall hotel court heights manor mansion gardens garden square park city phase wing menara wisma`)
var tower = wordSet(`tower towers residences residence condo condominium building bldg mansion menara wisma`)
var area = wordSet(`brgy barangay purok zone sitio blk block lot km sector district village subd subdivision`)
var defaultPlaces = []string{"metro manila", "manila", "ncr", "philippines"}
var bareRe = js(`^#?(?:\d{2,5}[a-z]?|\d{1,3}-[a-z\d]{1,4}|[a-z]-\d{1,4})$`, "i")
var cnStreet = js(`(?:[路街道巷弄段里鄰邻村]|大道)$`, "")
var shopRe = js(`^#?7-?11$`, "")

type tok struct {
	s, w     string
	from, to int
	cut      bool
}

var wordEnds = js(`^[("'[]+|[)"'\].:]+$`, "")

func word(s string) string { return wordEnds.replaceStr(strings.ToLower(s), with("")) }

func digits(s string) int {
	n := 0
	for _, c := range s {
		if c >= '0' && c <= '9' {
			n++
		}
	}
	return n
}

var (
	tidy1 = js(`\s+`, "")
	tidy2 = js(`[(（[［]\s*[)）\]］]`, "")
	tidy3 = js(`\s+([,，;；、،؛၊])`, "")
	tidy4 = js(`([,，;；、،؛၊|])(?:\s*[,，;；、،؛၊|—–/／])+`, "")
	tidy5 = js(`^(?:[\s,，;；、.。|/／—–،؛၊:：·•…\u200b]|-(?!\d)|#(?!\s*\p{N}))+|[\s,，;；、\-|/／—–،؛၊(（:：·•…#\u200b]+$`, "")
)

func group1(h hit) string { return h.groups[1] }

// tidy: spaces as one, empty brackets and separators left over gone.
func tidy(s string) string {
	s = tidy1.replaceStr(s, with(" "))
	s = tidy2.replaceStr(s, with(" "))
	s = tidy3.replaceStr(s, group1)
	s = tidy4.replaceStr(s, group1)
	return tidy5.replaceStr(s, with(""))
}

// fullwidth letters and digits (and # - /) as plain ones, one for one
func halfwidth(c rune) rune {
	if (c >= '０' && c <= '９') || (c >= 'Ａ' && c <= 'Ｚ') || (c >= 'ａ' && c <= 'ｚ') || c == '＃' || c == '－' || c == '／' {
		return c - 0xFEE0
	}
	return c
}

// shown: the text as typed with full-width letters and digits made plain; a zero-width space stays
func shown(s []rune) []rune {
	out := make([]rune, len(s))
	for i, c := range s {
		out[i] = halfwidth(c)
		if c == 0x202f {
			out[i] = ' '
		}
	}
	return out
}

// plain: shown, with a zero-width space or a line separator a new line
func plain(s []rune) []rune {
	out := shown(s)
	for i, c := range out {
		if c == 0x200b || c == 0x2028 || c == 0x2029 {
			out[i] = '\n'
		}
	}
	return out
}

var tokRe = js(`[^\s,，;；、،؛၊|]+`, "")
var cutRe = js(`[,，;；、،؛၊|]`, "")

func tokens(s []rune) []tok {
	var out []tok
	for _, h := range tokRe.all(s) {
		out = append(out, tok{s: h.s, w: word(h.s), from: h.at, to: h.end})
	}
	for i := 0; i < len(out)-1; i++ {
		out[i].cut = cutRe.test(s[out[i].to:out[i+1].from])
	}
	return out
}

func tw(ts []tok, i int) (string, bool) {
	if i < 0 || i >= len(ts) {
		return "", false
	}
	return ts[i].w, true
}

var cityEnd = js(`\s+city$`, "")

// placeBy: a place's name right before ts[i] (side -1) or right after it (side 1)
func placeBy(ts []tok, i, side int, places []string) bool {
	one, hasOne := tw(ts, i+side)
	var two string
	if side < 0 {
		w, _ := tw(ts, i-2)
		two = w + " " + one
	} else {
		w, _ := tw(ts, i+2)
		two = one + " " + w
	}
	has := func(x string) bool {
		for _, p := range places {
			if p == x {
				return true
			}
		}
		return false
	}
	for k, x := range []string{one, two} {
		if k == 0 && !hasOne {
			continue
		}
		if x != "" && (has(x) || has(cityEnd.replaceStr(x, with("")))) {
			return true
		}
	}
	return false
}

var allDigits = js(`^\d+$`, "")
var fiveDigits = js(`^\d{5}$`, "")
var fourDigits = js(`^\d{4}$`, "")
var cnStreetHead = js(`^[路街道巷弄号號]`, "")
var phoneWord = js(`(?:电话|電話|手机|手機|tel|phone|mobile|cp|cell)[:：]?$`, "i")

var nameNumber = js(`^\d{2,5}$`, "")
var anyNumber = js(`^\d{1,5}$`, "")

// numberName: a building named by its number ("6789 Tower", brian 2026-12-22): a number right before
// a building's word, where the rest of the address names nothing but that word, the town, and a unit
// ("6789 Tower Makati", "6789 Tower 12F"). Without the number the address is only "tower": the number
// is the building's name, not the unit. marked: the pieces with a mark.
func numberName(ts []tok, i int, places []string, marked []*piece) bool {
	if !nameNumber.tests(ts[i].w) || ts[i].cut || i+1 >= len(ts) || !building[ts[i+1].w] {
		return false
	}
	var rest []string
	for j, t := range ts {
		on := j == i
		for _, p := range marked {
			if t.from < p.to && p.from < t.to {
				on = true
			}
		}
		if !on {
			rest = append(rest, t.w)
		}
	}
	var towns [][]string
	for _, p := range places {
		towns = append(towns, strings.Fields(p))
	}
	for _, p := range places {
		towns = append(towns, strings.Fields(cityEnd.replaceStr(p, with(""))))
	}
	sort.SliceStable(towns, func(a, b int) bool { return len(towns[a]) > len(towns[b]) })
	for k := 0; k < len(rest); {
		w := rest[k]
		if building[w] || bareRe.tests(w) || anyNumber.tests(w) || !strings.ContainsFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			k++
			continue
		}
		n := 0
		for _, p := range towns {
			if len(p) == 0 || k+len(p) > len(rest) {
				continue
			}
			ok := true
			for x, pw := range p {
				if rest[k+x] != pw {
					ok = false
					break
				}
			}
			if ok {
				n = len(p)
				break
			}
		}
		if n == 0 {
			return false
		}
		k += n
	}
	return true
}

// bare: a number standing by itself at ts[i] reads as a unit; ph: the Philippines' way.
func bare(ts []tok, i int, places []string, ph bool) bool {
	t := ts[i]
	if !bareRe.tests(t.w) || shopRe.tests(t.w) {
		return false
	}
	// part of a phone number: numbers next to each other, seven digits or more
	a, b := i, i
	for a > 0 && allDigits.tests(ts[a-1].w) && !ts[a-1].cut {
		a--
	}
	for b < len(ts)-1 && allDigits.tests(ts[b+1].w) && !ts[b].cut {
		b++
	}
	if b > a {
		n := 0
		for _, x := range ts[a : b+1] {
			n += digits(x.w)
		}
		if n >= 7 {
			return false
		}
	}
	isTower := false
	for j := i + 1; j <= i+3 && j < len(ts); j++ {
		if building[ts[j].w] {
			isTower = tower[ts[j].w]
			break
		}
		if street[ts[j].w] || streetRe.tests(ts[j].w) || cnStreetHead.tests(ts[j].w) {
			return false
		}
		if ts[j].cut {
			break
		}
	}
	if fiveDigits.tests(t.w) && i > 0 && !building[ts[i-1].w] {
		return false
	}
	lead := i == 0 || ts[i-1].cut
	if fourDigits.tests(t.w) && (placeBy(ts, i, -1, places) || (lead && placeBy(ts, i, 1, places))) {
		return false
	}
	if lead {
		return ph || isTower
	}
	prev := ts[i-1].w
	if area[prev] || street[prev] || cnStreet.tests(prev) {
		return false
	}
	if phoneWord.tests(prev) {
		return false
	}
	return digits(t.w) >= 3 && (ph || tower[prev])
}

// What the rider is told after the unit (section 16.4).
var cnFac = js(`(?:`+L(`前[台臺] 服[务務][台臺] 收[货貨][台臺] [传傳][达達]室 [门門][卫衛]室? 保安(?:室|亭)? [岗崗]亭
  (?:快[递遞]|外[卖賣]|外送|包裹|[储儲]物|寄存)[柜櫃] 置物架 [货貨]架 [门門]口 入口 出口 月[台臺] [电電]梯[口旁边邊]
  [楼樓]梯口 大[堂厅廳] 信箱 [邮郵]箱 [驿驛]站 [东西南北后後侧側正小大边邊偏][门門]`)+`)$`, "")
var cnNot = js(`[省市区區县縣镇鎮乡鄉路街巷弄号號]|站(?!$)|地[铁鐵]|[车車]站|[机機][场場]|[医醫]院|[学學]校|大[学學]|公[园園]|[广廣][场場]|大[厦廈]|中心|商[场場]|小[区區]|花[园園]`, "")
var latFac = L(`doors? gate gatehouse lift elevator lobby reception concierge desk counter lockers? mailroom mailbox
  bay dock ramp entrance entry exit car\s*park carpark parking garage guard guardhouse security porch stairs?
  staircase stairwell sign booth intercom porte portail entrée accueil loge consigne casier boîte quai ascenseur
  monte-charge escalier rampe gardien conciergerie interphone digicode guichet comptoir réception hall shelf shelves
  puerta portería porteria recepción recepcion conserjería conserjeria buzón buzon casilleros? entrada ascensor`)
var latRel = L(`left right beside behind next near by facing opposite front back rear side marked north south east west
  inside outside across under upstairs downstairs main service loading parcel delivery deliveries
  côté près gauche droite derrière devant marquée marqué latérale latéral arrière face fond nord sud est ouest
  livraisons livraison principale principal junto lado frente detrás detras izquierda derecha`)

func wordRe(x string) *re { return js(`(?<![\p{L}])(?:`+x+`)(?![\p{L}])`, "i") }

var latHas, latHow = wordRe(latFac), wordRe(latRel)
var latHead = js(`^(?:`+latFac+`|`+latRel+`|the|at|use|à|au)(?![\p{L}])`, "i")
var latDo = js(`^(?:`+L(`leave drop deliver hand put bring call ring knock text dejar entregar llamar tocar
  déposer deposer laisser livrer sonner appeler frapper`)+`)(?![\p{L}])`, "i")
var facNo = js(`((?<![\p{L}])(?:`+latFac+`))\s+#?\d{1,4}[A-Za-z]?(?![\p{L}\p{N}])`, "i")
var codeRe = js(`^\s*[(（]\s*[A-Za-z]{1,3}-?\d{1,5}\s*[)）]`, "")
var thHead = js(`^(?:`+L(`ประตู ทางเข้า ทางออก เคาน์เตอร์ ป้อมยาม ตู้ โต๊ะ จุดรับ จุดส่ง ล็อบบี้ ลิฟต์ ลานจอด ฝาก รปภ นิติ แผนกต้อนรับ`)+`)`, "")
var thNot = js(`(?:^|\s)(?:ต\.|อ\.|จ\.|แขวง|เขต|ถ\.|ถนน|ซ\.|ซอย|หมู่|กรุงเทพ)`, "")
var thHow = js(`ข้าง|หน้า|หลัง|ติด|ฝั่ง|ด้าน|ใกล้|ตรงข้าม|ซ้าย|ขวา|รับ|ส่ง|ประชาสัมพันธ์`, "")
var kmHead = js(`^(?:`+L(`ទុក ច្រកចូល ច្រកចេញ ប៉ុស្តិ៍ ទ្វារ តុ ទូ ខាងឆ្វេង ខាងស្តាំ ខាងមុខ ខាងក្រោយ ជណ្តើរ កន្លែងទទួល កន្លែងដាក់ សន្តិសុខ បញ្ជរ`)+`)`, "")
var kmNot = js(`សង្កាត់|ខណ្ឌ|ក្រុង|ខេត្ត|រាជធានី|ស្រុក|ឃុំ|ភូមិ|បុរី|ផ្ទះលេខ`, "")
var kmHow = js(`ក្បែរ|ជិត|ខាង|ទទួល|មុខ|ក្រោយ|ចំហៀង|សន្តិសុខ`, "")
var myHead = js(`^(?:(?:အရှေ့|အနောက်|တောင်|မြောက်)ဘက်|`+L(`ကုန်တင် ကုန်ချ ဓာတ်လှေကား လျှောလမ်း ဆိုင်းဘုတ် ပစ္စည်းလက်ခံ ကားရပ်ကွင်း ပါဆယ် ဧည့်ကြို ကောင်တာ တံခါး ဂိတ် ဝင်ပေါက် လုံခြုံရေး`)+`)`, "")
var myNot = js(`မြို့|ပြည်နယ်|တိုင်း|ရပ်ကွက်|လမ်းသွယ်|အမှတ်|ရွာ`, "")
var myHow = js(`ထား|ဘက်|ဘေး|လက်ခံ|ရှေ့|နောက်|စောင့်|အနီး`, "")
var arHead = js(`^(?:ي\u064F?ترك|اتركه?|ضعه?|على\s+(?:ال)?(?:يسار|يمين)|(?:ال)?(?:مدخل|باب|بوابة|استقبال|خزانة|منصة|مصعد|حارس|صندوق|درج)|مكتب\s+(?:ال)?(?:استقبال|حارس|أمن))(?![\p{L}])`, "")
var arHow = js(`بجوار|جهة|عند|يسار|يمين|المطل|خلف|أمام|قرب|بجانب|الخلفي|الأمامي|الجانبي|التسليم|الاستقبال|الحارس|الطرود|الخدمة|الشمالي|الجنوبي|الشرقي|الغربي|الرئيسي`, "")

// a sentence that tells the rider where not to go (round 4)
var avoidRe = js(strings.Join([]string{
	`(?:请勿|請勿|不要|勿|别|別)(?:送|放|投)`,
	`(?<![\p{L}])(?:do\s+not|don['’]t|never|please\s+do\s+not)\s+(?:deliver|leave|drop|bring|go)(?![\p{L}])`,
	`(?<![\p{L}])(?:ne\s+(?:pas|jamais)\s+(?:déposer|deposer|livrer|laisser|apporter)|no\s+(?:dejar|entregar))(?![\p{L}])`,
	`อย่า(?:ส่ง|วาง|ฝาก|ไป)`, `ห้าม(?:ส่ง|วาง|ฝาก)`,
	`(?<![\p{L}\p{M}])لا\s+(?:تسل\u0651?م|توص\u0651?ل|تترك|تضع)`,
	`မပို့`, `សូមកុំ`, `កុំ(?:យក|ដឹក|ផ្ញើ|ទុក|ដាក់)`,
}, "|"), "i")
var saidRe = js(`[.!。！။។]`, "")
var myanmar = js(`\p{Script=Myanmar}`, "")

// avoidAt: where the sentence of such a note starts in t, -1 when t has none.
func avoidAt(t []rune) int {
	a := avoidRe.first(t)
	if a == nil {
		return -1
	}
	if myanmar.tests(a.s) {
		hs := saidRe.all(t[:a.at])
		if len(hs) == 0 {
			return 0
		}
		return hs[len(hs)-1].end
	}
	return a.at
}

// where parts of an address end
var segRe = js(`[,，;；、|\n،؛၊()（）—–]|\s\/\s|\s{2,}`, "")

// segEnds: where each part of m ends, and where the next starts
func segEnds(m []rune) [][2]int {
	var out [][2]int
	for _, h := range segRe.all(m) {
		out = append(out, [2]int{h.at, h.end})
	}
	return append(out, [2]int{len(m), len(m)})
}

// avoided: where m says where not to go, each to the end of its part
func avoided(m []rune) []*piece {
	var out []*piece
	a := 0
	for _, e := range segEnds(m) {
		if v := avoidAt(m[a:e[0]]); v >= 0 {
			out = append(out, &piece{from: a + v, to: e[0], note: true})
		}
		a = e[1]
	}
	return out
}

var (
	noteTail   = js(`[\s.!。！။។]+$`, "")
	latin      = js(`\p{Script=Latin}`, "")
	han        = js(`\p{Script=Han}`, "")
	thai       = js(`\p{Script=Thai}`, "")
	khmer      = js(`\p{Script=Khmer}`, "")
	arabic     = js(`\p{Script=Arabic}`, "")
	hasL       = js(`\p{L}`, "")
	upperFirst = js(`^\p{Lu}`, "")
	cnGateEnd  = js(`[东西南北后後侧側正小大边邊偏][门門]$`, "")
)

// isNote: t, a part's end, is said for the rider
func isNote(t []rune) bool {
	if len(t) == 0 {
		return false
	}
	if v := avoidAt(t); v >= 0 {
		head := noteTail.replace(t[:v], with(""))
		tail := trimR(t[v:])
		return len(tail) <= 60 && (len(head) == 0 || isNote(head))
	}
	if len(t) > 60 {
		return false
	}
	c, n := t[:1], len(t)
	if latin.test(c) {
		u := facNo.replace(t, group1)
		if hasDigit.test(u) {
			return false
		}
		if latDo.test(u) {
			return latHas.test(u)
		}
		t = u
	} else if hasDigit.test(t) {
		return false
	}
	switch {
	case han.test(c):
		return n <= 16 && cnFac.test(t) && !cnNot.test(t) && !(n < 3 && cnGateEnd.test(t))
	case thai.test(c):
		return thHead.test(t) && thHow.test(t) && !thNot.test(t)
	case khmer.test(c):
		return kmHead.test(t) && kmHow.test(t) && !kmNot.test(t)
	case myanmar.test(c):
		return myHead.test(t) && myHow.test(t) && !myNot.test(t)
	case arabic.test(c):
		return arHead.test(t) && arHow.test(t)
	case !latin.test(c):
		return false
	}
	// a name in capitals ("North Gate") is a place
	var ws []string
	for _, w := range strings.FieldsFunc(string(t), isJSSpace) {
		if hasL.tests(w) {
			ws = append(ws, w)
		}
	}
	if len(ws) > 1 {
		all := true
		for _, w := range ws {
			if !upperFirst.tests(w) {
				all = false
			}
		}
		if all {
			return false
		}
	}
	return latHead.test(t) && latHas.test(t) && latHow.test(t)
}

var spaced = js(`[\p{Script=Thai}\p{Script=Khmer}\p{Script=Myanmar}]`, "")
var scripts = []struct {
	name string
	re   *re
}{{"Latin", latin}, {"Han", han}, {"Thai", thai}, {"Khmer", khmer}, {"Myanmar", myanmar}, {"Arabic", arabic}}

func scriptOf(m []rune, i int) string {
	if i < 0 || i >= len(m) {
		return ""
	}
	for _, s := range scripts {
		if s.re.test(m[i : i+1]) {
			return s.name
		}
	}
	return ""
}

var spacesRe = js(`\s+`, "")
var cnHouseNo = js(`\d{1,5}[A-Za-z]?(?:[-之/]\d{1,5}[A-Za-z]?)?[号號]`, "")
var cnStreetBefore = js(`[路街道巷弄]|[门門]牌`, "")

// notesOf: the notes for the rider in m, by the unit pieces found
func notesOf(m []rune, pieces []*piece) []*piece {
	var out []*piece
	a := 0
	for _, e := range segEnds(m) {
		x, y := a, e[0]
		a = e[1]
		for x < y && isJSSpace(m[x]) {
			x++
		}
		for y > x && isJSSpace(m[y-1]) {
			y--
		}
		if x >= y {
			continue
		}
		starts := map[int]bool{x: true}
		for _, p := range pieces {
			if p.to > x && p.to <= y {
				starts[p.to] = true
			}
		}
		for _, w := range spacesRe.all(m[x:y]) {
			at := x + w.end
			was, now := scriptOf(m, at-(w.end-w.at)-1), scriptOf(m, at)
			if (at < len(m) && spaced.test(m[at:at+1])) || (was != "" && now != "" && was != now) {
				starts[at] = true
			}
		}
		for _, h := range cnHouseNo.all(m[x:y]) {
			at := x + h.at
			lo := at - 8
			if lo < x {
				lo = x
			}
			if cnStreetBefore.test(m[lo:at]) {
				starts[at+(h.end-h.at)] = true
			}
		}
		var order []int
		for st := range starts {
			order = append(order, st)
		}
		sort.Ints(order)
		for _, st := range order {
			b := st
			for b < y && isJSSpace(m[b]) {
				b++
			}
			if b >= y {
				continue
			}
			avoid := avoidAt(m[b:y]) >= 0
			in := false
			for _, p := range pieces {
				if p.from < y && b < p.to && !(avoid && p.weak && p.from >= b && isBuilding(m, p)) {
					in = true
					break
				}
			}
			if in {
				continue
			}
			if isNote(m[b:y]) {
				out = append(out, &piece{from: b, to: y, note: true})
				break
			}
		}
	}
	return out
}

// isBuilding: the piece p of m is a building and nothing else
func isBuilding(m []rune, p *piece) bool {
	b := buildingAt(m, p.from, p.to)
	return b != nil && b.from == p.from && b.to == p.to
}

// what may stand between two pieces of one unit
var gapRe = js(`^[\s,，;；、|/／\-–—()（）:：،؛၊]*$`, "")

func gap(s []rune, a, b int) bool {
	if b < a {
		return true // String.slice with start past end is ""
	}
	return gapRe.test(s[a:b])
}

var (
	openBefore   = js(`[(（]`, "")
	closeAfter   = js(`[)）]`, "")
	openEnd      = js(`[([（［]\s*$`, "")
	closeStart   = js(`^\s*[)\]）］]`, "")
	closeParen   = js(`^\s*[)）]`, "")
	hasLN        = js(`[\p{L}\p{N}]`, "")
	ctl1Spaces   = js(`\s*\u0001\s*`, "")
	sepEnds      = js(`^[\s,，;；、|/／:：·•…—–\-،؛၊\u200b]+|[\s,，;；、|/／:：·•…—–\-،؛၊\u200b]+$`, "")
	looseRe      = js(`[\s\p{P}\p{S}\u200b]+`, "")
	sepChar      = js(`[\s,，;；、|/／:：·•…—–\-،؛၊\u200b]`, "")
	openingBrack = js(`^[(（[［]`, "")
	anyBrack     = js(`[()（）[\]［］]`, "")
	closingEnd   = js(`[)）\]］]$`, "")
)

func count(x *re, s []rune) int { return len(x.all(s)) }

func at(s []rune, i int) []rune {
	if i < 0 || i >= len(s) {
		return nil
	}
	return s[i : i+1]
}

// SplitUnit finds the unit in an address typed as one line; nil when there is
// none, or nothing would be left of the address.
func SplitUnit(text string, o UnitOpts) *UnitSpan {
	if text == "" {
		return nil
	}
	tr := []rune(text)
	s := plain(tr)
	m := asciiR(s)
	out := shown(tr)
	var notes []*piece
	skip := map[string]bool{}
	for _, x := range o.Skip {
		skip[strings.ToLower(x)] = true
	}
	places := append([]string{}, defaultPlaces...)
	for _, x := range o.Places {
		if x != "" {
			places = append(places, jsTrim(strings.ToLower(x)))
		}
	}
	ph := o.Country == "" || strings.ToUpper(o.Country) == "PH"
	done := func(at0 []Span, parts []string) *UnitSpan {
		atx := append([]Span{}, at0...)
		var bl *piece
		for _, x := range atx {
			for k := x.From; k < x.To && bl == nil; {
				b := buildingAt(m, k, x.To)
				if b == nil {
					break
				}
				inNote := false
				for _, n := range notes {
					if n.from <= b.from && b.to <= n.to {
						inNote = true
					}
				}
				if !inNote {
					bl = b
				}
				k = b.to
			}
			if bl != nil {
				break
			}
		}
		first := false
		var around *piece
		opened := -1
		var closed *[2]int
		if bl != nil {
			if openBefore.test(at(s, bl.from-1)) && closeAfter.test(at(s, bl.to)) {
				around = &piece{from: bl.from - 1, to: bl.to + 1}
			} else {
				around = bl
			}
			b := around
			var wrap *Span
			for i := range atx {
				if atx[i].From <= b.from && b.to <= atx[i].To {
					wrap = &atx[i]
					break
				}
			}
			if wrap != nil && b == bl {
				ob := openEnd.first(s[:wrap.From])
				cb := closeStart.first(s[wrap.To:])
				if ob != nil && cb != nil {
					opened = wrap.From - len([]rune(ob.s))
					closed = &[2]int{wrap.To, wrap.To + len([]rune(cb.s))}
				}
			}
			var nx []Span
			for _, x := range atx {
				if x.From < b.to && b.from < x.To {
					nx = append(nx, Span{x.From, b.from}, Span{b.to, x.To})
				} else {
					nx = append(nx, x)
				}
			}
			atx = atx[:0]
			for _, x := range nx {
				x = unwrapped(s, trimmed(s, x))
				if x.To > x.From && hasLN.test(s[x.From:x.To]) {
					atx = append(atx, x)
				}
			}
			if len(atx) == 0 {
				return nil
			}
			var before []rune
			for i := 0; i < b.from; i++ {
				inAt := false
				for _, x := range atx {
					if i >= x.From && i < x.To {
						inAt = true
						break
					}
				}
				if !inAt {
					before = append(before, s[i])
				}
			}
			first = han.test(s) && loose(before) == ""
		}
		var cut [][2]int
		spans := make([]Span, len(atx))
		for i, x := range atx {
			from, to := x.From, x.To
			// a bracket opened in it is closed after it
			if count(openBefore, s[from:to])-count(closeAfter, s[from:to]) > 0 {
				if c := closeParen.first(s[to:]); c != nil {
					to += len([]rune(c.s))
				}
			}
			// a code in brackets after it: "Gate 17 (D-454)"
			if c := codeRe.first(s[to:]); c != nil {
				to += len([]rune(c.s))
			}
			bf, af := openEnd.first(s[:from]), closeStart.first(s[to:])
			if bf != nil && af != nil {
				cut = append(cut, [2]int{from - len([]rune(bf.s)), to + len([]rune(af.s))})
			} else {
				cut = append(cut, [2]int{from, to})
			}
			spans[i] = Span{from, to}
		}
		if bl != nil && first {
			cut = append(cut, [2]int{around.from, around.to})
		}
		if closed != nil {
			cut = append(cut, *closed)
		}
		sort.SliceStable(cut, func(i, j int) bool { return cut[i][0] < cut[j][0] })
		pieceOf := func(a, b int) string {
			if a > b {
				return ""
			}
			if opened >= a && opened < b {
				return string(out[a:opened]) + "\x01" + string(out[opened+1:b])
			}
			return string(out[a:b])
		}
		var addr strings.Builder
		k := 0
		for _, c := range cut {
			addr.WriteString(pieceOf(k, c[0]) + "\x00")
			k = c[1]
		}
		address := tidy(ctl1Spaces.replaceStr(joinCuts(addr.String()+pieceOf(k, len(out))), with(joinerOf(s))))
		if bl != nil && first {
			address = sepEnds.replaceStr(address, with("")) + tidy(string(out[bl.from:bl.to]))
		}
		if !hasL.tests(address) {
			return nil
		}
		units := make([]string, len(spans))
		for i, x := range spans {
			units[i] = tidy(string(out[x.From:x.To]))
		}
		unit := strings.Join(units, joiner(s))
		if unit == "" {
			return nil
		}
		r := &UnitSpan{Unit: unit, Address: address, From: spans[0].From, To: spans[0].To, Parts: parts, Spans: spans}
		if bl == nil {
			return r
		}
		name := tidy(string(out[bl.from:bl.to]))
		var keep []string
		for _, p := range parts {
			pr := asciiR(plain([]rune(p)))
			if BuildingKey(p) != BuildingKey(name) || buildingAt(pr, 0, len(pr)) == nil {
				keep = append(keep, p)
			}
		}
		r.Parts = keep
		r.Building = &Found{S: name, From: bl.from, To: bl.to}
		return r
	}
	if keep := jsTrim(o.Keep); keep != "" && !skip[strings.ToLower(keep)] {
		ls, lk := []rune(strings.ToLower(string(s))), []rune(strings.ToLower(keep))
		kn := len([]rune(keep))
		if len(ls) >= len(lk) && string(ls[:len(lk)]) == string(lk) && kn < len(s) && (isJSSpace(s[kn]) || s[kn] == ',' || s[kn] == '，') {
			return done([]Span{{0, kn}}, nil)
		}
	}
	found := marksOf(m)
	house := hitsOf(houseMark, m)
	ts := tokens(m)
	marked := append([]*piece{}, found...)
	for i, t := range ts {
		p := &piece{from: t.from, to: t.to}
		if !bare(ts, i, places, ph) || numberName(ts, i, places, marked) {
			continue
		}
		onHouse := false
		for _, h := range house {
			if meets(p, h) {
				onHouse = true
			}
		}
		if onHouse {
			continue
		}
		var near []*piece
		for _, f := range found {
			if meets(p, f) {
				near = append(near, f)
			}
		}
		if len(near) == 0 {
			p.bare = true
			found = append(found, p)
		} else {
			for _, f := range near {
				f.weak = false
			}
		}
	}
	for i := len(found) - 1; i >= 0; i-- {
		p := found[i]
		t := m[p.from:p.to]
		if (houseNo.test(t) && streetNext(ts, p)) || (p.weak && len(t) > 0 && t[0] == '#' && letterNext.test(m[p.to:])) {
			found = append(found[:i], found[i+1:]...)
		} else if named.test(t) && nameNext(ts, p) {
			found = append(found[:i], found[i+1:]...)
		}
	}
	notes = notesOf(m, found)
	for i := len(found) - 1; i >= 0; i-- {
		for _, n := range notes {
			if n.from <= found[i].from && found[i].to <= n.to {
				found = append(found[:i], found[i+1:]...)
				break
			}
		}
	}
	found = append(found, notes...)
	said := func(from, to int) bool { return skip[strings.ToLower(tidy(string(s[from:to])))] }
	var left []*piece
	for _, p := range found {
		if !said(p.from, p.to) {
			left = append(left, p)
		}
	}
	sort.SliceStable(left, func(i, j int) bool { return left[i].from < left[j].from })
	var own []*piece
	for _, p := range typedAt(m, ts, o.Typed, house) {
		if !said(p.from, p.to) {
			own = append(own, p)
		}
	}
	for {
		var one *piece
		if len(own) > 0 {
			one = own[0]
		} else {
			for _, p := range left {
				if !p.weak && !p.note {
					one = p
					break
				}
			}
		}
		var a *piece
		if one != nil {
			a = joined(s, left, own, one)
		}
		var note *piece
		for _, p := range left {
			if p.note && !(a != nil && meets(p, a)) {
				note = p
				break
			}
		}
		var b *piece
		if note != nil {
			b = joined(s, left, nil, note)
		}
		if a != nil && b != nil && len(own) == 0 && meets(a, b) {
			var two *piece
			for _, p := range left {
				if !p.weak && !p.note && !meets(p, b) && p.from > b.to {
					two = p
					break
				}
			}
			a = nil
			if two != nil {
				a = joined(s, left, nil, two)
			}
		}
		var no *piece
		for _, g := range []*piece{a, b} {
			if g != nil && said(g.from, g.to) {
				no = g
				break
			}
		}
		if no != nil {
			left = keepNot(left, no)
			own = keepNot(own, no)
			continue
		}
		var gs []*piece
		for _, g := range []*piece{a, b} {
			if g != nil {
				gs = append(gs, g)
			}
		}
		if len(gs) == 0 {
			return nil
		}
		for _, p := range left {
			if p.weak || p.note || p.bare {
				continue
			}
			in := false
			for _, g := range gs {
				if meets(p, g) || (p.from >= g.from && p.to <= g.to) {
					in = true
					break
				}
			}
			if !in {
				gs = append(gs, joined(s, left, nil, p))
			}
		}
		sort.SliceStable(gs, func(i, j int) bool { return gs[i].from < gs[j].from })
		var spans []Span
		for _, g := range gs {
			if n := len(spans); n > 0 && (g.from <= spans[n-1].To || gap(s, spans[n-1].To, g.from)) {
				if g.to > spans[n-1].To {
					spans[n-1].To = g.to
				}
			} else {
				spans = append(spans, Span{g.from, g.to})
			}
		}
		var parts []string
		for _, g := range gs {
			for _, p := range g.parts {
				parts = append(parts, tidy(string(s[p.from:p.to])))
			}
		}
		return done(spans, parts)
	}
}

func keepNot(ps []*piece, no *piece) []*piece {
	var out []*piece
	for _, p := range ps {
		if !meets(p, no) {
			out = append(out, p)
		}
	}
	return out
}

// joinCuts: the address once the unit is out of it (each cut a \0).
const seps = `[\s,，;；、|/／:：·•…—–\-،؛၊\u200b]|\.{3}`

var cutRun = js(`(?:`+seps+`)*\x00(?:`+seps+`|\x00)*`, "")
var sepRe = js(`[^\s\u200b]|[\n\r\u2028\u2029\u200b]`, "")
var spaceZWStart = js(`^[\s\u200b]+`, "")
var spaceZWEnd = js(`[\s\u200b]+$`, "")
var thaiKhmer = js(`[\p{Script=Thai}\p{Script=Khmer}]`, "")
var hanOrN = js(`[\p{Script=Han}\p{N}]`, "")

func joinCuts(t string) string {
	tr := []rune(t)
	return cutRun.replaceStr(t, func(h hit) string {
		left := strings.ReplaceAll(string(tr[:h.at]), "\x00", "")
		right := strings.ReplaceAll(string(tr[h.end:]), "\x00", "")
		if jsTrim(left) == "" || jsTrim(right) == "" {
			return " "
		}
		sep := func(x string) bool { return sepRe.tests(x) }
		bits := strings.Split(h.s, "\x00")
		l, r := bits[0], bits[len(bits)-1]
		if !sep(l) && !sep(r) {
			return " "
		}
		if !sep(l) {
			return " " + spaceZWStart.replaceStr(r, with(""))
		}
		if !sep(r) {
			return spaceZWEnd.replaceStr(l, with("")) + " "
		}
		lt, rt := trimEndR([]rune(left)), trimR([]rune(right))
		var a, b []rune
		if len(lt) > 0 {
			a = lt[len(lt)-1:]
		}
		if len(rt) > 0 {
			b = rt[:1]
		}
		switch {
		case arabic.tests(t):
			return "، "
		case myanmar.tests(t):
			return "၊ "
		case thaiKhmer.tests(t):
			return " "
		case han.tests(t):
			if hanOrN.test(a) && hanOrN.test(b) && (han.test(a) || han.test(b)) {
				return ""
			}
			return " "
		}
		return ", "
	})
}

// how the parts of a unit written in two places are put together
func joiner(s []rune) string {
	switch {
	case han.test(s):
		return "，"
	case arabic.test(s):
		return "، "
	case myanmar.test(s):
		return "၊ "
	case thaiKhmer.test(s):
		return " "
	}
	return ", "
}

func loose(t []rune) string {
	return looseRe.replaceStr(strings.ToLower(norm.NFKC.String(string(t))), with(""))
}

func joinerOf(s []rune) string {
	switch {
	case arabic.test(s):
		return "، "
	case myanmar.test(s):
		return "၊ "
	case thaiKhmer.test(s):
		return " "
	case han.test(s):
		return ""
	}
	return ", "
}

// a span without separators and spaces at its ends
func trimmed(s []rune, x Span) Span {
	from, to := x.From, x.To
	for from < to && sepChar.test(s[from:from+1]) {
		from++
	}
	for to > from && sepChar.test(s[to-1:to]) {
		to--
	}
	return Span{from, to}
}

// what is left of a unit in brackets after its building ("2棟（1943室）")
func unwrapped(s []rune, x Span) Span {
	if x.From >= x.To {
		return x
	}
	t := s[x.From:x.To]
	var inner []rune
	if len(t) > 2 {
		inner = t[1 : len(t)-1]
	}
	if !openingBrack.test(t) || anyBrack.test(inner) {
		return x
	}
	if closingEnd.test(t) {
		return trimmed(s, Span{x.From + 1, x.To - 1})
	}
	if closeStart.test(s[x.To:]) {
		return trimmed(s, Span{x.From + 1, x.To})
	}
	return x
}

// joined: the piece to start from, with the pieces right next to it
func joined(s []rune, left, own []*piece, start *piece) *piece {
	var all []*piece
	for _, p := range append(append([]*piece{}, left...), own...) {
		if p != start {
			all = append(all, p)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].from < all[j].from })
	from, to := start.from, start.to
	parts := []*piece{start}
	for _, p := range all {
		if p.from < start.from {
			continue
		}
		if p.from < to {
			if p.to > to {
				to = p.to
			}
			parts = append(parts, p)
			continue
		}
		if gap(s, to, p.from) {
			to = p.to
			parts = append(parts, p)
		} else {
			break
		}
	}
	for i := len(all) - 1; i >= 0; i-- {
		p := all[i]
		if p.from >= start.from {
			continue
		}
		if len(own) == 0 && !p.weak {
			break
		}
		if p.to > from {
			if p.from < from {
				from = p.from
			}
			parts = append(parts, p)
			continue
		}
		if gap(s, p.to, from) {
			from = p.from
			parts = append(parts, p)
		} else {
			break
		}
	}
	return &piece{from: from, to: to, parts: parts}
}

// Letters and digits that run on into a word
var runsRe = js(`[\p{Script=Latin}\p{Script=Greek}\p{Script=Cyrillic}\p{Script=Arabic}\p{N}]`, "")
var joinMark = js(`[-/.]`, "")

func runsOn(t []rune, side int) bool {
	if side < 0 {
		n := len(t)
		var last, prev []rune
		if n >= 1 {
			last = t[n-1:]
		}
		if n >= 2 {
			prev = t[n-2 : n-1]
		}
		return runsRe.test(last) || (joinMark.test(last) && runsRe.test(prev))
	}
	return runsRe.test(at(t, 0)) || (joinMark.test(at(t, 0)) && runsRe.test(at(t, 1)))
}

var hasSpace = js(`\s`, "")
var typedSplit = js(`[\s,，;；、|]+`, "")

// escRe escapes what is special in a regular expression
func escRe(w string) string {
	var b strings.Builder
	for _, c := range w {
		if strings.ContainsRune(`.*+?^${}()|[]\`, c) {
			b.WriteRune('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// typedAt: where m has, word for word, what staff wrote in the unit box (section 17)
func typedAt(m []rune, ts []tok, typed string, house []*piece) []*piece {
	t := tidy(jsTrim(string(asciiR(plain([]rune(typed))))))
	if utf8.RuneCountInString(t) < 2 {
		return nil
	}
	cn := hitsOf(houseRe, m)
	find := func(w string) *piece {
		one := !hasSpace.tests(w)
		x := js(spacesRe.replaceStr(escRe(w), with(`\s*`)), "i")
		var ok []*piece
		for _, h := range x.all(m) {
			p := &piece{from: h.at, to: h.end}
			lo := p.from - 2
			if lo < 0 {
				lo = 0
			}
			hi := p.to + 2
			if hi > len(m) {
				hi = len(m)
			}
			if runsRe.test(at(m, p.from)) && runsOn(m[lo:p.from], -1) {
				continue
			}
			if runsRe.test(at(m, p.to-1)) && runsOn(m[p.to:hi], 1) {
				continue
			}
			if one {
				bad := false
				for _, h := range append(append([]*piece{}, house...), cn...) {
					if meets(p, h) {
						bad = true
					}
				}
				for i, x := range ts {
					if x.from == p.from && streetNo(ts, i) {
						bad = true
					}
				}
				if bad {
					continue
				}
			}
			ok = append(ok, p)
		}
		if len(ok) == 0 {
			return nil
		}
		return ok[len(ok)-1]
	}
	if whole := find(t); whole != nil {
		return []*piece{whole}
	}
	var out []*piece
	for _, w := range typedSplit.split(t) {
		if hasDigit.tests(w) && utf8.RuneCountInString(w) >= 2 {
			if p := find(w); p != nil {
				out = append(out, p)
			}
		}
	}
	return out
}

// split is String.split by a regular expression
func (x *re) split(s string) []string {
	r := []rune(s)
	var out []string
	k := 0
	for _, h := range x.all(r) {
		out = append(out, string(r[k:h.at]))
		k = h.end
	}
	return append(out, string(r[k:]))
}

var houseNo = js(`^#?\s*\d{1,5}\s?[A-Za-z]?$`, "")
var named = js(`^(?:gate|door|office|bay|dock|local|place|porte|entrance|entry)\.?\s*#?\d{1,5}$`, "i")
var letterNext = js(`^\s*\p{L}`, "")
var dStart = js(`^d`, "")

// nameNext: a street's or a building's word right after p, in its part
func nameNext(ts []tok, p *piece) bool {
	i := -1
	for k, t := range ts {
		if t.from >= p.to {
			i = k
			break
		}
	}
	if i < 1 || ts[i-1].cut {
		return false
	}
	return street[ts[i].w] || building[ts[i].w]
}

// streetNext: a street's name follows p, before any building's name
func streetNext(ts []tok, p *piece) bool {
	last := -1
	for i, t := range ts {
		if t.from < p.to {
			last = i
		}
	}
	if last < 0 || ts[last].cut {
		return false
	}
	for j := last + 1; j <= last+3 && j < len(ts); j++ {
		w := ts[j].w
		nw, _ := tw(ts, j+1)
		if street[w] || streetRe.tests(w) || (w == "place" && dStart.tests(nw)) {
			return true
		}
		if building[w] || ts[j].cut {
			return false
		}
	}
	return false
}

// streetNo: ts[i] is a street's house number
func streetNo(ts []tok, i int) bool {
	for j := i + 1; j <= i+3 && j < len(ts); j++ {
		if building[ts[j].w] {
			break
		}
		if street[ts[j].w] || streetRe.tests(ts[j].w) || cnStreetHead.tests(ts[j].w) {
			return true
		}
		if ts[j].cut {
			break
		}
	}
	prev := ""
	if i > 0 && !ts[i-1].cut {
		prev = ts[i-1].w
	}
	return prev != "" && (area[prev] || street[prev] || cnStreet.tests(prev))
}

// InStreet: the unit's number is in a place's own address ("6750 Ayala Avenue").
func InStreet(unit, place string) bool {
	n := strings.ToLower(strings.TrimPrefix(string(asciiR(plain([]rune(unit)))), "#"))
	if n == "" {
		return false
	}
	for _, t := range tokens(asciiR(plain([]rune(place)))) {
		if strings.TrimPrefix(t.w, "#") == n {
			return true
		}
	}
	return false
}

// A Chinese house number: "65号", "100號", "5之1号" (not "3号楼", or "12号房")
var houseRe = js(`\d+[A-Za-z]?(?:之\d+)?\s*[号號](?![楼樓房])`, "")

// isLetter is unicode's letter test, for callers here.
var isLetter = unicode.IsLetter

// U16 turns rune positions in s into the browser's (UTF-16) ones: at[i] is
// where rune i starts, at[len] the end.
func U16(s string) []int {
	at := make([]int, 0, len(s)+1)
	n := 0
	for _, c := range s {
		at = append(at, n)
		if c >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return append(at, n)
}
