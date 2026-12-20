package app

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/brianabc121/waimai/internal/addrtext"
	"github.com/brianabc121/waimai/internal/phone"
	"golang.org/x/text/unicode/norm"
)

// A pasted message read on the server (docs/ADDRESS_PASTE_DESIGN.md): the
// customer's "paste" on the new-address page and the order desk's paste into
// the address box send what was pasted here, and get back what each part of
// it was taken for. Rules only (a model in the second batch): tidy the text,
// find the labels, the number (by the store's country), the name and title,
// then the address with its building, the unit and the note by the same
// rules as the address box (internal/addrtext), and a map link or
// coordinates. The address book is asked in address_parse_book.go.

// pasteMax: only so much of a paste is read (section 6)
const pasteMax = 1000

type pasteKind uint8

const (
	kNone pasteKind = iota
	kName
	kPhone
	kAddress
	kUnit
	kNote
	kPoint
	kLabel
	kAlt
	kDrop
	kRegion
	kPostcode
	kSep
)

// PasteKinds are the kinds a person can say a part is (section 5.2): the
// field it goes in, or none.
var PasteKinds = map[string]pasteKind{"name": kName, "phone": kPhone, "address": kAddress, "unit": kUnit, "note": kNote, "none": kDrop}

// PasteForce is one part the person said the kind of: where it is (UTF-16,
// as the page counts) and what it is.
type PasteForce struct {
	At   [2]int `json:"at"`
	Kind string `json:"kind"`
}

// PasteField is one thing found: what it says, where it is in the text
// (UTF-16 [from, to) pairs, for the colours), whether the rules are sure of
// it, and who said it ("rule", "you" for a part the person marked, "member").
type PasteField struct {
	V     string   `json:"v"`
	Title string   `json:"title,omitempty"`
	At    [][2]int `json:"at"`
	Sure  bool     `json:"sure"`
	By    string   `json:"by"`
}

// PastePoint is the place a map link, coordinates or a Plus Code says.
type PastePoint struct {
	Lat   *float64 `json:"lat"`
	Lng   *float64 `json:"lng"`
	Name  string   `json:"name,omitempty"`
	Plus  bool     `json:"plus,omitempty"`
	Link  bool     `json:"link,omitempty"`
	Short string   `json:"-"`
	// Failed: a short link that could not be opened
	Failed bool     `json:"failed,omitempty"`
	At     [][2]int `json:"at"`
}

// PasteFields: what the paste gave. Building is part of Address (only its
// words, for the page to show).
type PasteFields struct {
	Name     *PasteField `json:"name"`
	Phone    *PasteField `json:"phone"`
	Address  *PasteField `json:"address"`
	Building *PasteField `json:"building"`
	Unit     *PasteField `json:"unit"`
	Note     *PasteField `json:"note"`
	Point    *PastePoint `json:"point"`
}

// PasteResult is the answer: the fields, the other numbers (Q10), the parts
// used for nothing, the places of the address book that match, the member
// the number is (the order desk), whether the text was cut and how much of
// it was read (UTF-16).
type PasteResult struct {
	Fields PasteFields   `json:"fields"`
	Alt    []PasteField  `json:"alt"`
	Unused [][2]int      `json:"unused"`
	Places []AddressHint `json:"places"`
	Member *PasteMember  `json:"member"`
	Cut    bool          `json:"cut"`
	N      int           `json:"n"`
	// the second batch (address_parse_model.go): the paste's number on the
	// platform's page (for "识别得不对" and what was changed before saving);
	// More: the rules are not sure and the model may be asked (the page asks
	// again with model); Said: the parts the model said the kind of (the page
	// sends them back when it reads the paste again); Model: what came of
	// asking it ("ok", "none", "failed", "limit")
	ParseID int64        `json:"parse_id"`
	More    bool         `json:"more"`
	Said    []PasteForce `json:"said"`
	Model   string       `json:"model"`
	// doubt: why the rules are not sure ("" when they are)
	doubt string
}

// PasteMember: the brand's member with the number pasted (order desk, Q6).
type PasteMember struct {
	No   int    `json:"no"`
	Name string `json:"name"`
	// Saved: the address pasted is one the member has (its place is
	// Places[0], chosen for staff)
	Saved bool `json:"saved"`
}

// pasteIn is what the rules need: the text, the store's country and places
// (city, province, district), where the store is (short Plus Codes), the
// parts the person marked, and names known for the number (the member's,
// the customer's own contacts).
type pasteIn struct {
	Text    string
	Country string
	Places  []string
	Near    *LatLng
	Force   []PasteForce
	Known   []string
	// Said: the parts the model said the kind of (section 8), taken where
	// the person and the numbers have not
	Said []PasteForce
}

type field struct {
	spans [][2]int // runes of the text
	v     string
	title string
	sure  bool
	by    string
}

type paster struct {
	in    pasteIn
	orig  []rune // the text as pasted (cut)
	s     []rune // the same, one for one: NFKC letters and digits, ASCII digits, spaces
	kind  []pasteKind
	lines [][2]int

	name, phone, unit, note, point field
	address                        []field // in the text's order
	alts                           []field
	region                         []field
	at                             *LatLng
	mapFind                        *MapFind
	notes                          []field
	addrLabeled                    bool
	labelHits                      []labelHit
	// byModel: the model gave the address; the rules do not look for one
	byModel bool
}

// normRunes: each letter as NFKC makes it where that is one letter ("５" 5,
// "，" ","), digits of other scripts as ASCII, zero-width and other spaces as
// a space, so that positions stay those of the text.
func normRunes(rs []rune) []rune {
	out := make([]rune, len(rs))
	for i, c := range rs {
		switch {
		case c == '\u200b' || c == '\u200c' || c == '\ufeff' || c == '\r' || c == '\u00a0' || c == '\u3000':
			out[i] = ' '
		case c == '\u2028' || c == '\u2029':
			out[i] = '\n'
		case emojiRune(c):
			out[i] = ' '
		case unicode.IsDigit(c) && (c < '0' || c > '9'):
			out[i] = '0' + rune(digitValue(c))
		default:
			n := norm.NFKC.String(string(c))
			if utf8.RuneCountInString(n) == 1 {
				r, _ := utf8.DecodeRuneInString(n)
				out[i] = r
			} else {
				out[i] = c
			}
		}
	}
	return out
}

// emojiRune: a letter of an emoji ("🏠", "☎️", "🙋‍♀️"): read as a space,
// one at the start of a line as a label (emojiLabels)
func emojiRune(c rune) bool {
	return (c >= 0x1F000 && c <= 0x1FAFF) || (c >= 0x2600 && c <= 0x27BF) || (c >= 0x2B00 && c <= 0x2BFF) ||
		c == 0xFE0F || c == 0x200D || c == 0x20E3
}

// digitValue: the value of a decimal digit of any script. Each range of
// unicode.Nd starts at a zero and its digits come in runs of ten ("９" 9,
// "๙" 9, "٩" 9).
func digitValue(c rune) int {
	for _, r := range unicode.Nd.R16 {
		if c >= rune(r.Lo) && c <= rune(r.Hi) {
			return int(c-rune(r.Lo)) % 10
		}
	}
	for _, r := range unicode.Nd.R32 {
		if c >= rune(r.Lo) && c <= rune(r.Hi) {
			return int(c-rune(r.Lo)) % 10
		}
	}
	return 0
}

func parsePaste(in pasteIn) *PasteResult {
	rs := []rune(in.Text)
	cut := false
	if len(rs) > pasteMax {
		rs, cut = rs[:pasteMax], true
	}
	p := &paster{in: in, orig: rs, s: normRunes(rs), kind: make([]pasteKind, len(rs))}
	p.splitLines()
	p.forced()
	p.findPoint()
	p.findPhones(false)
	p.findLabels()
	p.findPhones(true)
	if len(p.in.Said) > 0 {
		p.labelled()
		p.said()
	}
	p.findName()
	p.findRest()
	r := p.result()
	r.Cut = cut
	r.doubt = p.doubt(r)
	return r
}

func (p *paster) splitLines() {
	a := 0
	for i, c := range p.s {
		if c == '\n' {
			p.lines = append(p.lines, [2]int{a, i})
			a = i + 1
		}
	}
	p.lines = append(p.lines, [2]int{a, len(p.s)})
}

func (p *paster) lineOf(i int) int {
	for n, l := range p.lines {
		if i >= l[0] && i <= l[1] {
			return n
		}
	}
	return len(p.lines) - 1
}

func (p *paster) mark(a, b int, k pasteKind) {
	for i := a; i < b && i < len(p.kind); i++ {
		p.kind[i] = k
	}
}

func (p *paster) free(a, b int) bool {
	for i := a; i < b; i++ {
		if p.kind[i] != kNone {
			return false
		}
	}
	return true
}

// u16At: the rune position of a UTF-16 one in the text
func (p *paster) runeAt(u int) int {
	n := 0
	for i, c := range p.orig {
		if n >= u {
			return i
		}
		n += utf16Len(c)
	}
	return len(p.orig)
}

func utf16Len(c rune) int {
	if c >= 0x10000 {
		return 2
	}
	return 1
}

func (p *paster) text(a, b int) string { return string(p.orig[a:b]) }

// trimSpan: a span without spaces and separators at its ends
func (p *paster) trimSpan(a, b int, seps string) (int, int) {
	for a < b && (unicode.IsSpace(p.s[a]) || strings.ContainsRune(seps, p.s[a])) {
		a++
	}
	for b > a && (unicode.IsSpace(p.s[b-1]) || strings.ContainsRune(seps, p.s[b-1])) {
		b--
	}
	return a, b
}

const edgeSeps = ",，;；、|/／:：·•-–—~*>»\"'“”‘’()（）[]【】「」<>《》،؛၊။"

// pieceSeps: what is left off the ends of a part of the address (not its
// brackets, "#", "-" or "/": "(Tower D, 16F, # 1610)", "#12-03")
const pieceSeps = ",，;；、|:：·•–—~*>»،؛၊"

// ---- the parts the person marked (section 5.2) ----

func (p *paster) forced() {
	for _, f := range p.in.Force {
		k, ok := PasteKinds[f.Kind]
		if !ok {
			continue
		}
		a, b := p.runeAt(f.At[0]), p.runeAt(f.At[1])
		if a >= b || !p.free(a, b) {
			continue
		}
		p.mark(a, b, k)
		t := strings.TrimSpace(p.text(a, b))
		switch k {
		case kName:
			n, title := splitTitle(t)
			p.name = field{spans: [][2]int{{a, b}}, v: n, title: title, sure: true, by: "you"}
		case kPhone:
			if e, ok := pastePhone(string(p.s[a:b]), p.in.Country, false); ok {
				p.phone = field{spans: [][2]int{{a, b}}, v: e, sure: true, by: "you"}
			} else {
				p.phone = field{spans: [][2]int{{a, b}}, v: t, by: "you"}
			}
		case kAddress:
			p.address = append(p.address, field{spans: [][2]int{{a, b}}, v: t, sure: true, by: "you"})
		case kUnit:
			p.unit.spans = append(p.unit.spans, [2]int{a, b})
			p.unit.v = joinText(p.unit.v, t)
			p.unit.sure, p.unit.by = true, "you"
		case kNote:
			p.notes = append(p.notes, field{spans: [][2]int{{a, b}}, v: t, sure: true, by: "you"})
		}
	}
}

// ---- a map link, coordinates, a Plus Code ----

func (p *paster) findPoint() {
	s := string(p.s)
	f, at := FindMapLink(s, p.in.Near)
	if f == nil {
		return
	}
	a, b := utf8.RuneCountInString(s[:at[0]]), utf8.RuneCountInString(s[:at[1]])
	if !p.free(a, b) {
		return
	}
	p.mark(a, b, kPoint)
	p.mapFind = f
	p.point = field{spans: [][2]int{{a, b}}, sure: true, by: "rule"}
}

// ---- phone numbers (step 3) ----

var phoneRunRe = regexp.MustCompile(`\+?\(?[0-9][0-9 \t().\-]{5,40}[0-9]`)

// findPhones: the numbers of the text. Labelled ones (after "电话：") may be a
// landline; elsewhere only a mobile number of its country is one, so that a
// house number or a postcode is never taken. In a run of digits the longest
// number that is one is taken; the digits left stay for the address
// ("09175550123 4001 Trump Tower").
func (p *paster) findPhones(labelled bool) {
	s := string(p.s)
	idx := byteToRune(s)
	for _, m := range phoneRunRe.FindAllStringIndex(s, -1) {
		a, b := idx[m[0]], idx[m[1]]
		if labelled && !p.afterLabel(a, kPhone) {
			continue
		}
		p.phonesIn(a, b, labelled)
	}
}

// afterLabel: the run at a starts right after a label of the kind (on its line)
func (p *paster) afterLabel(a int, k pasteKind) bool {
	i := a - 1
	for i >= 0 && p.kind[i] == kNone && (p.s[i] == ' ' || p.s[i] == '\t') {
		i--
	}
	return i >= 0 && p.kind[i] == kLabel && p.labelAt(i) == k
}

func byteToRune(s string) []int {
	idx := make([]int, len(s)+1)
	n := 0
	for i := range s {
		idx[i] = n
		n++
	}
	// the bytes inside a rune
	last := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) {
			idx[i] = n
			break
		}
		if utf8.RuneStart(s[i]) {
			last = idx[i]
		} else {
			idx[i] = last
		}
	}
	return idx
}

type tokSpan struct{ a, b int }

func (p *paster) phonesIn(a, b int, labelled bool) {
	// the groups of the run, split at spaces
	var toks []tokSpan
	for i := a; i < b; {
		for i < b && (p.s[i] == ' ' || p.s[i] == '\t') {
			i++
		}
		j := i
		for j < b && p.s[j] != ' ' && p.s[j] != '\t' && (j == i || !unicode.IsDigit(p.orig[j]) || !unicode.IsDigit(p.orig[j-1]) || p.digitsGoOn(j)) {
			j++
		}
		if j > i {
			toks = append(toks, tokSpan{i, j})
		}
		i = j
	}
	for {
		best, bi, bj, bd := "", -1, -1, 0
		for i := range toks {
			for j := i; j < len(toks); j++ {
				x, y := toks[i].a, toks[j].b
				if !p.free(x, y) {
					break
				}
				// a number is not part of a word or of a longer number: "Room2306",
				// "4001A"; a mobile number written onto a word is one
				// ("David Nguyen8195552559", "4155562596Room 2410"), and digits of
				// another script are another number ("0824728776๘๕๗")
				if (x > 0 && (p.s[x-1] == '+' || (unicode.IsDigit(p.orig[x-1]) && p.digitsGoOn(x)))) || (y < len(p.s) && unicode.IsDigit(p.orig[y]) && p.digitsGoOn(y)) {
					continue
				}
				stuck := (x > 0 && asciiAlnum(p.s[x-1]) && !unicode.IsDigit(p.s[x-1])) || (y < len(p.s) && asciiAlnum(p.s[y]) && !unicode.IsDigit(p.s[y]))
				raw := string(p.s[x:y])
				if stuck {
					if _, ok := pastePhone(raw, p.in.Country, true); !ok || countDigits(raw) < 9 {
						continue
					}
				}
				if strings.ContainsRune(raw[1:], '+') {
					continue
				}
				d := countDigits(raw)
				if d <= bd {
					continue
				}
				if e, ok := pastePhone(raw, p.in.Country, !labelled); ok {
					best, bi, bj, bd = e, i, j, d
				}
			}
		}
		if bi < 0 {
			return
		}
		x, y := toks[bi].a, toks[bj].b
		// a bracket left open by the run belongs to the number: "(02) 8123"
		f := field{spans: [][2]int{{x, y}}, v: best, sure: true, by: "rule"}
		switch {
		case p.phone.v == "":
			p.phone = f
			p.mark(x, y, kPhone)
		case p.phone.v == best || p.hasAlt(best):
			p.mark(x, y, kAlt)
			p.alts = append(p.alts, field{spans: f.spans, v: "", by: "rule"})
		default:
			p.mark(x, y, kAlt)
			p.alts = append(p.alts, f)
		}
	}
}

// digitsGoOn: the letters at i-1 and i are digits of one script
func (p *paster) digitsGoOn(i int) bool {
	a, b := p.orig[i-1], p.orig[i]
	return unicode.IsDigit(a) && unicode.IsDigit(b) && a-rune(digitValue(a)) == b-rune(digitValue(b))
}

func (p *paster) hasAlt(e string) bool {
	for _, a := range p.alts {
		if a.v == e {
			return true
		}
	}
	return false
}

func countDigits(s string) int {
	n := 0
	for _, c := range s {
		if c >= '0' && c <= '9' {
			n++
		}
	}
	return n
}

// The mobile numbers of the stores' countries and their neighbours, without
// the calling code and the trunk 0: a number of these that is not one is not
// taken from a message unless a label says it is a number. Elsewhere 8 to 12
// digits.
var pasteMobile = map[string]*regexp.Regexp{
	"63": regexp.MustCompile(`^9\d{9}$`), "86": regexp.MustCompile(`^1[3-9]\d{9}$`),
	"66": regexp.MustCompile(`^[689]\d{8}$`), "33": regexp.MustCompile(`^[67]\d{8}$`),
	"971": regexp.MustCompile(`^5\d{8}$`), "95": regexp.MustCompile(`^9\d{7,9}$`),
	"855": regexp.MustCompile(`^[1-9]\d{7,8}$`), "1": regexp.MustCompile(`^[2-9]\d{2}[2-9]\d{6}$`),
	"65": regexp.MustCompile(`^[89]\d{7}$`), "852": regexp.MustCompile(`^[4-9]\d{7}$`),
	"853": regexp.MustCompile(`^6\d{7}$`), "886": regexp.MustCompile(`^9\d{8}$`),
	"60": regexp.MustCompile(`^1\d{8,9}$`), "62": regexp.MustCompile(`^8\d{8,11}$`),
	"84": regexp.MustCompile(`^[35789]\d{8}$`), "856": regexp.MustCompile(`^20\d{8}$`),
	"44": regexp.MustCompile(`^7\d{9}$`), "61": regexp.MustCompile(`^4\d{8}$`),
	"82": regexp.MustCompile(`^10\d{7,8}$`), "81": regexp.MustCompile(`^[789]0\d{8}$`),
	"91": regexp.MustCompile(`^[6-9]\d{9}$`), "39": regexp.MustCompile(`^3\d{8,9}$`),
	"49": regexp.MustCompile(`^1[5-7]\d{8,9}$`), "34": regexp.MustCompile(`^[67]\d{8}$`),
	"7": regexp.MustCompile(`^9\d{9}$`), "64": regexp.MustCompile(`^2\d{7,9}$`),
}

var otherMobile = regexp.MustCompile(`^\d{8,12}$`)

// pastePhone: the number written, as E.164, read as a number of the store's
// country when it has no calling code. mobile: only a mobile number.
func pastePhone(raw, country string, mobile bool) (string, bool) {
	p := strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' || c == '+' {
			return c
		}
		return -1
	}, raw)
	if strings.HasPrefix(p, "00") {
		p = "+" + p[2:]
	}
	home := dialCodes[strings.ToUpper(country)]
	if home == "" {
		home = dialCodes[homeCountry]
	}
	var dial string
	var locals []string
	if strings.HasPrefix(p, "+") {
		d, l := splitDial(p)
		if d == "" {
			return "", false
		}
		dial, locals = d, []string{l}
	} else {
		dial, locals = home, []string{p}
		// the code written without its +: "639175550123", "8613800138000"
		if strings.HasPrefix(p, home) {
			locals = append(locals, p[len(home):])
		}
	}
	for _, l := range locals {
		if dial != "39" {
			l = strings.TrimLeft(l, "0")
		}
		ok := false
		if re := pasteMobile[dial]; re != nil {
			ok = re.MatchString(l)
		} else {
			ok = otherMobile.MatchString(l) && len(dial)+len(l) <= 15
		}
		if !ok && !mobile {
			ok = len(l) >= 5 && len(dial)+len(l) >= 7 && len(dial)+len(l) <= 15
		}
		if !ok {
			continue
		}
		// as numbers are kept (docs/PHONE_CHECK_DESIGN.md); one the number rules
		// say is wrong (a digit too many) is still the number of the message:
		// it goes into the number box as written, which says what is wrong
		if r := phone.Check("+"+dial+l, "", phone.Contact); r.Error == "" {
			return r.E164, true
		}
		return "+" + dial + l, true
	}
	return "", false
}

// ---- labels (step 2) ----

type labelHit struct {
	a, b   int // the label with its colon
	kind   pasteKind
	vEnd   int // where what it labels ends: the next label, or the line's end
	vStart int
}

func (p *paster) labelAt(i int) pasteKind {
	for _, l := range p.labelHits {
		if i >= l.a && i < l.b {
			return l.kind
		}
	}
	return kNone
}

func (p *paster) findLabels() {
	for _, h := range labelRe.All(p.s) {
		if !p.free(h.At, h.End) {
			continue
		}
		k := labelKind(strings.TrimSpace(h.Groups[1]))
		if k == kNone {
			continue
		}
		p.labelHits = append(p.labelHits, labelHit{a: h.At, b: h.End, kind: k, vStart: h.End})
	}
	// an emoji at the start of a line ("👤 陈女士", "📱 +86…", "🏠 成都市…"),
	// unless a label word follows it ("📞 电话：…")
	for _, l := range p.lines {
		i := l[0]
		for i < l[1] && unicode.IsSpace(p.orig[i]) {
			i++
		}
		if i >= l[1] {
			continue
		}
		k, ok := emojiLabels[p.orig[i]]
		if !ok || !p.free(i, i+1) {
			continue
		}
		j := i + 1
		for j < l[1] && (emojiRune(p.orig[j]) || unicode.IsSpace(p.orig[j]) || p.s[j] == ':' || (p.orig[j] >= 0x1F3FB && p.orig[j] <= 0x1F3FF)) {
			j++
		}
		word := false
		for _, h := range p.labelHits {
			word = word || (h.a >= i && h.a <= j)
		}
		if !word {
			p.labelHits = append(p.labelHits, labelHit{a: i, b: j, kind: k, vStart: j})
		}
	}
	sort.Slice(p.labelHits, func(i, j int) bool { return p.labelHits[i].a < p.labelHits[j].a })
	for i := range p.labelHits {
		l := &p.labelHits[i]
		n := p.lineOf(l.a)
		end := p.lines[n][1]
		next := len(p.s)
		if i+1 < len(p.labelHits) {
			next = p.labelHits[i+1].a
		}
		// an address goes on to the lines after it that say where too
		// ("详细地址：…430号\n3幢1627室"), up to the next label
		for l.kind == kAddress || l.kind == kRegion {
			if n+1 >= len(p.lines) || p.lines[n+1][0] >= next {
				break
			}
			x, y := p.trimSpan(p.lines[n+1][0], p.lines[n+1][1], pieceSeps)
			t := p.text(x, y)
			if y <= x || !p.free(x, y) || lineNote(t) || noteLike(t) || notNameRe.Test(t) {
				break
			}
			// a line with no number or word of a place ("Denver, CO", "Lyon")
			// when a line after it says where too, or another label gives the name
			if !addressy(t) && !p.placeAhead(n+2, next) && !p.nameLabel() {
				break
			}
			n++
			end = p.lines[n][1]
		}
		if next < end {
			end = next
		}
		l.vEnd = end
		p.mark(l.a, l.b, kLabel)
	}
}

// placeAhead: a line from n on, before the next label at next, says where
func (p *paster) placeAhead(n, next int) bool {
	for ; n < len(p.lines) && p.lines[n][0] < next; n++ {
		x, y := p.trimSpan(p.lines[n][0], p.lines[n][1], pieceSeps)
		if y > x && p.free(x, y) && addressy(p.text(x, y)) && !lineNote(p.text(x, y)) {
			return true
		}
	}
	return false
}

func (p *paster) nameLabel() bool {
	for _, l := range p.labelHits {
		if l.kind == kName {
			return true
		}
	}
	return false
}

// values of the labels: run after the numbers next to labels are found
func (p *paster) labelled() {
	for _, l := range p.labelHits {
		a, b := l.vStart, l.vEnd
		switch l.kind {
		case kName:
			if p.name.v != "" {
				continue
			}
			// the name runs to a digit, a separator, or a word that is not one
			e := a
			for e < b && p.kind[e] == kNone && !unicode.IsDigit(p.s[e]) && !strings.ContainsRune(",，;；|/、\t،؛၊", p.s[e]) {
				e++
			}
			x, y := p.trimSpan(a, e, edgeSeps)
			for y > x {
				n, title := splitTitle(p.text(x, y))
				if n != "" && nameLike(n, p.in.Places, nameLabelled) {
					p.name = field{spans: [][2]int{{x, y}}, v: n, title: title, sure: true, by: "rule"}
					p.mark(x, y, kName)
					break
				}
				// one word less ("王小姐 深圳市南山区", "Lisa Wong Unit 5")
				k := y - 1
				for k > x && p.s[k] != ' ' {
					k--
				}
				if k <= x {
					break
				}
				_, y = p.trimSpan(x, k, edgeSeps)
			}
		case kRegion, kAddress, kPostcode:
			for _, x := range p.freeParts(a, b) {
				f := field{spans: [][2]int{{x.a, x.b}}, v: p.text(x.a, x.b), sure: true, by: "rule"}
				if l.kind == kPostcode {
					f.title = "postcode"
				}
				p.region = append(p.region, f)
				p.addrLabeled = true
				p.mark(x.a, x.b, kRegion)
			}
		case kUnit:
			for _, x := range p.freeParts(a, b) {
				p.unit.spans = append(p.unit.spans, [2]int{x.a, x.b})
				p.unit.v = joinText(p.unit.v, p.text(x.a, x.b))
				p.unit.sure, p.unit.by = true, "rule"
				p.mark(x.a, x.b, kUnit)
			}
		case kNote:
			for _, x := range p.freeParts(a, b) {
				p.notes = append(p.notes, field{spans: [][2]int{{x.a, x.b}}, v: p.text(x.a, x.b), sure: true, by: "rule"})
				p.mark(x.a, x.b, kNote)
			}
		}
	}
}

// freeParts: the parts of [a, b) not taken for something else, without separators at their ends
func (p *paster) freeParts(a, b int) []piece {
	var out []piece
	x := -1
	for i := a; i <= b; i++ {
		if i < b && p.kind[i] == kNone {
			if x < 0 {
				x = i
			}
			continue
		}
		if x >= 0 {
			u, v := p.trimSpan(x, i, pieceSeps)
			if v > u && hasWord(p.s[u:v]) {
				out = append(out, piece{u, v})
			}
			x = -1
		}
	}
	return out
}

// ---- the name (step 4) ----

// splitTitle: a name and the title written with it ("陈先生" 陈 mr, "Ms Lisa Wong" Lisa Wong ms, "คุณสมชาย" สมชาย)
func splitTitle(raw string) (string, string) {
	n := strings.Join(strings.Fields(raw), " ")
	n = strings.Trim(n, edgeSeps+" ")
	title := ""
	found := false
	for _, t := range titleFront {
		if h := t.re.First([]rune(n)); h != nil && h.End < utf8.RuneCountInString(n) {
			n, title, found = string([]rune(n)[h.End:]), t.title, true
			break
		}
	}
	if !found {
		for _, t := range titleBack {
			if h := t.re.First([]rune(n)); h != nil && h.At > 0 {
				n, title = string([]rune(n)[:h.At]), t.title
				break
			}
		}
	}
	return strings.Trim(n, edgeSeps+" "), title
}

// Where a name is found: after its label, next to the number, alone on its line.
const (
	nameLabelled = iota
	nameBeside
	nameAlone
)

// nameLike: what can only be a person's name (without its title): a few
// letters of one script, no digits, no word of a place or a note, not one
// of the store's places. After a label a name in small letters is one too;
// next to the number a surname that is also a word of a place ("Olivia
// Hall", "Grace Park") is one, alone on a line it is not ("Rose Garden").
func nameLike(n string, places []string, where int) bool {
	labelled := where == nameLabelled
	rs := []rune(n)
	if len(rs) == 0 || len(rs) > 40 || reHasDigit.TestR(rs) || !reHasLetter.TestR(rs) || strings.ContainsAny(n, "@/:：,，;；") {
		return false
	}
	if placeWordRe.TestR(rs) && (where == nameAlone || placeStrongRe.TestR(rs)) {
		return false
	}
	if placeWordOther.TestR(rs) || noteStartRe.TestR(rs) || notePhraseRe.TestR(rs) || notNameRe.TestR(rs) {
		return false
	}
	for _, pl := range places {
		if pl != "" && strings.EqualFold(strings.TrimSpace(pl), n) {
			return false
		}
	}
	switch {
	case reHanName.TestR(rs):
		return true
	case reThaiName.TestR(rs), reArabName.TestR(rs), reMyName.TestR(rs), reKmName.TestR(rs):
		return len(rs) <= 30
	}
	ws := strings.Fields(n)
	if len(ws) > 4 {
		return false
	}
	single := 0
	for i, w := range ws {
		if !reLatinWord.Test(w) {
			return false
		}
		if utf8.RuneCountInString(strings.Trim(w, ".")) == 1 {
			single++
		}
		if i == 0 && !labelled && !reUpper.Test(w) {
			return false
		}
		if i > 0 && !reUpper.Test(w) && !nameSmall[strings.ToLower(w)] && !labelled {
			return false
		}
	}
	return single < len(ws)
}

// segment: a part of a line between separators, with no other kind in it
type segment struct{ a, b, line int }

func (p *paster) segments() []segment {
	var out []segment
	for n, l := range p.lines {
		a := l[0]
		for i := l[0]; i <= l[1]; i++ {
			end := i == l[1] || p.kind[i] != kNone || strings.ContainsRune(",，;；|、\t،؛၊", p.s[i]) ||
				(p.s[i] == ' ' && i+1 < l[1] && p.s[i+1] == ' ')
			if !end {
				continue
			}
			x, y := p.trimSpan(a, i, edgeSeps)
			if y > x {
				out = append(out, segment{x, y, n})
			}
			a = i + 1
		}
	}
	return out
}

// beside: what is between the segment and the run of kind k next to it
// (side -1: before it, 1: after it) is only spaces and separators on the line
func (p *paster) beside(sg segment, k pasteKind, side int) bool {
	i := sg.b
	if side < 0 {
		i = sg.a - 1
	}
	for i >= 0 && i < len(p.s) && p.s[i] != '\n' {
		if p.kind[i] == k {
			return true
		}
		if p.kind[i] != kNone || !(unicode.IsSpace(p.s[i]) || strings.ContainsRune(edgeSeps, p.s[i])) {
			return false
		}
		i += side
	}
	return false
}

func (p *paster) findName() {
	p.labelled()
	if p.name.v != "" {
		return
	}
	segs := p.segments()
	try := func(sg segment, sure bool, where int) bool {
		n, title := splitTitle(p.text(sg.a, sg.b))
		if title != "" {
			where = nameLabelled // "Miss Olivia Hall": a title says it is a person
		}
		if n == "" || !nameLike(n, p.in.Places, where) {
			return false
		}
		p.name = field{spans: [][2]int{{sg.a, sg.b}}, v: n, title: title, sure: sure || title != "" || p.known(n), by: "rule"}
		p.mark(sg.a, sg.b, kName)
		return true
	}
	// a name known for the number, anywhere
	for _, sg := range segs {
		if n, _ := splitTitle(p.text(sg.a, sg.b)); p.known(n) && try(sg, true, nameBeside) {
			return
		}
	}
	// right before the number ("陈志明 0917…", "张三，138…")
	for _, sg := range segs {
		if p.phone.v != "" && p.beside(sg, kPhone, 1) && try(sg, true, nameBeside) {
			return
		}
	}
	// alone on its line, before the address ("Juan dela Cruz\n0917…\nBlk 9 …")
	firstPlace := len(p.lines)
	for _, sg := range segs {
		t := p.text(sg.a, sg.b)
		if n, title := splitTitle(t); title != "" && nameLike(n, p.in.Places, nameLabelled) {
			continue // "Miss Olivia Hall" is a person
		}
		if addressy(t) {
			firstPlace = sg.line
			break
		}
	}
	for i, sg := range segs {
		alone := (i == 0 || segs[i-1].line != sg.line) && (i+1 == len(segs) || segs[i+1].line != sg.line)
		onPhone := p.phone.v != "" && p.lineOf(p.phone.spans[0][0]) == sg.line
		where := nameAlone
		if onPhone {
			where = nameBeside
		}
		if alone && (sg.line < firstPlace || onPhone) && try(sg, false, where) {
			return
		}
	}
	// right after the number ("13800138000 张三")
	for _, sg := range segs {
		if p.phone.v != "" && p.beside(sg, kPhone, -1) && try(sg, false, nameBeside) {
			return
		}
	}
	if p.phone.v == "" {
		return
	}
	// alone on the line before or after the number's, after the address
	// ("…1487室\n188-6557-5542\n李娜", "123 Main St\nLisa Wong\n0917…")
	pl := p.lineOf(p.phone.spans[0][0])
	for i, sg := range segs {
		alone := (i == 0 || segs[i-1].line != sg.line) && (i+1 == len(segs) || segs[i+1].line != sg.line)
		if alone && sg.line > firstPlace && (sg.line == pl+1 || sg.line == pl-1) && try(sg, false, nameAlone) {
			return
		}
	}
	// at the end of the part right before the number, on its line or the
	// line before it ("…5幢3001室 孙先生 138…", "…porte 321 Marie Martin\n+33…")
	for i, sg := range segs {
		next := p.beside(sg, kPhone, 1)
		if !next && (i+1 == len(segs) || segs[i+1].line != sg.line) && sg.line+1 == pl {
			next = p.lineStarts(pl, kPhone)
		}
		if next && p.tailName(sg) {
			return
		}
	}
}

// lineStarts: the first thing on line n is of kind k
func (p *paster) lineStarts(n int, k pasteKind) bool {
	for i := p.lines[n][0]; i < p.lines[n][1]; i++ {
		if p.kind[i] == k {
			return true
		}
		if p.kind[i] != kNone || !(unicode.IsSpace(p.s[i]) || strings.ContainsRune(edgeSeps, p.s[i])) {
			return false
		}
	}
	return false
}

// common Chinese surnames, for a name after an address with no title
const hanSurnames = "王李张張刘劉陈陳杨楊黄黃赵趙吴吳周徐孙孫马馬朱胡郭何林罗羅高郑鄭梁谢謝宋唐许許韩韓冯馮邓鄧曹彭曾肖萧蕭田董潘袁蔡蒋蔣余于杜叶葉程魏苏蘇吕呂丁任卢盧姚沈钟鍾姜崔谭譚陆陸范汪廖石金贾賈韦韋夏付方邹鄒熊白孟秦邱侯江尹薛闫閻段雷龙龍黎史陶贺賀毛郝顾顧龚龔邵万萬覃武钱錢戴严嚴欧歐莫孔向常汤湯康易乔喬赖賴文施洪辛柯庄莊"

// tailName: a name at the end of a part, after what says where ("…3001室
// 孙先生", "…porte 321 Marie Martin", "…กรุงเทพฯ ศิริพร วงศ์ใหญ่"). Only one
// with a title, a known one, or one that cannot be a place's: two or three
// Latin words with capitals, a common Chinese surname and one or two letters,
// two words of Thai, Arabic or Khmer; and after a number or a word of a place.
func (p *paster) tailName(sg segment) bool {
	var ws [][2]int
	for i := sg.a; i < sg.b; {
		for i < sg.b && unicode.IsSpace(p.s[i]) {
			i++
		}
		j := i
		for j < sg.b && !unicode.IsSpace(p.s[j]) {
			j++
		}
		if j > i {
			ws = append(ws, [2]int{i, j})
		}
		i = j
	}
	for k := min(4, len(ws)-1); k >= 1; k-- {
		a := ws[len(ws)-k][0]
		n, title := splitTitle(p.text(a, sg.b))
		if n == "" || !nameLike(n, p.in.Places, nameBeside) || (title == "" && placeWordRe.Test(n)) {
			continue
		}
		rs, words := []rune(n), len(strings.Fields(n))
		ok := title != "" || p.known(n)
		prev := ws[len(ws)-k-1]
		if !ok && !unicode.IsDigit(p.s[prev[1]-1]) && !addressy(p.text(prev[0], prev[1])) {
			continue
		}
		long := false
		for _, w := range strings.Fields(n) {
			long = long || utf8.RuneCountInString(w) > 15
		}
		switch {
		case ok:
		case reHanName.TestR(rs):
			ok = len(rs) >= 2 && len(rs) <= 3 && strings.ContainsRune(hanSurnames, rs[0])
		case reThaiName.TestR(rs), reArabName.TestR(rs), reKmName.TestR(rs):
			ok = words == 2 && !long
		case reMyName.TestR(rs):
			ok = false
		default:
			ok = words >= 2 && words <= 3
		}
		if !ok {
			continue
		}
		p.name = field{spans: [][2]int{{a, sg.b}}, v: n, title: title, sure: title != "" || p.known(n), by: "rule"}
		p.mark(a, sg.b, kName)
		return true
	}
	return false
}

func (p *paster) known(n string) bool {
	if n == "" {
		return false
	}
	for _, k := range p.in.Known {
		if kn, _ := splitTitle(k); kn != "" && strings.EqualFold(kn, n) {
			return true
		}
	}
	return false
}

// addressy: a part that says where (digits, a word of a place, a unit or a building)
func addressy(t string) bool {
	rs := []rune(t)
	return reHasDigit.TestR(rs) || placeWordRe.TestR(rs) || placeWordOther.TestR(rs) ||
		len(addrtext.UnitMarks(t)) > 0 || addrtext.BuildingIn(t) != nil
}

// noteLike: a line said to the rider ("到了打电话", "Please call when you
// arrive", "Leave it with the guard"), not an address
func noteLike(t string) bool {
	rs := []rune(strings.TrimSpace(t))
	if len(rs) == 0 {
		return false
	}
	if noteStartRe.TestR(rs) || notePhraseRe.TestR(rs) {
		return true
	}
	if !reHasDigit.TestR(rs) && reFacility.TestR(rs) && !placeWordRe.TestR(rs) {
		return true
	}
	return addrtext.IsNote(t)
}

// ---- the address, the unit, the note (step 5) ----

// piece: a part of the text that goes into the address
type piece struct{ a, b int }

func (p *paster) linePieces(n int) []piece {
	l := p.lines[n]
	var out []piece
	a := -1
	for i := l[0]; i <= l[1]; i++ {
		if i < l[1] && p.kind[i] == kNone {
			if a < 0 {
				a = i
			}
			continue
		}
		if a >= 0 {
			x, y := p.trimSpan(a, i, pieceSeps)
			if y > x && hasWord(p.s[x:y]) {
				out = append(out, piece{x, y})
			}
			a = -1
		}
	}
	return out
}

func hasWord(rs []rune) bool {
	for _, c := range rs {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			return true
		}
	}
	return false
}

func (p *paster) findRest() {
	type line struct {
		n      int
		pieces []piece
		t      string
	}
	var ls []line
	for n := range p.lines {
		ps := p.linePieces(n)
		if len(ps) == 0 {
			continue
		}
		var ts []string
		for _, x := range ps {
			ts = append(ts, p.text(x.a, x.b))
		}
		ls = append(ls, line{n, ps, strings.Join(ts, " ")})
	}
	// the address: the first line that is not a note (or what a label gave),
	// with the lines right after it that say where too
	start, end := -1, -1
	isNote := lineNote
	if p.byModel {
		// the model said what the address is: what it left is used for nothing
		ls = nil
	}
	if len(p.region) == 0 && !p.byModel {
		// the first line that says where; else the first that is not a note or a greeting
		for pass := 0; pass < 2 && start < 0; pass++ {
			for i, l := range ls {
				if isNote(l.t) || notNameRe.Test(l.t) || (pass == 0 && !addressy(l.t)) {
					continue
				}
				start, end = i, i+1
				// the lines right after it, unless one is a note ("Portland, OR" is the address's)
				for end < len(ls) && ls[end].n == ls[end-1].n+1 && !isNote(ls[end].t) && !notNameRe.Test(ls[end].t) && (addressy(ls[end].t) || !noteLike(ls[end].t)) {
					end++
				}
				// the line right before it, when it can only be the city or the
				// area ("Seattle, WA\nNorthbank Depot Court 67", "សៀមរាប\nផ្លូវ…")
				if start > 0 && ls[start-1].n+1 == ls[start].n && p.areaLine(ls[start-1].n) {
					start--
				}
				break
			}
		}
	}
	var pieces []piece
	if start >= 0 {
		for _, l := range ls[start:end] {
			pieces = append(pieces, l.pieces...)
		}
		// a note said at the end of the address's last line
		if n := len(pieces); n > 0 {
			x := pieces[n-1]
			if k := noteTail(p.s[x.a:x.b]); k > 0 {
				na, nb := p.trimSpan(x.a+k, x.b, pieceSeps)
				pa, pb := p.trimSpan(x.a, x.a+k, pieceSeps)
				if nb > na && pb > pa {
					p.notes = append(p.notes, field{spans: [][2]int{{na, nb}}, v: p.text(na, nb), sure: true, by: "rule"})
					p.mark(na, nb, kNote)
					pieces[n-1] = piece{pa, pb}
				}
			}
		}
	}
	if !p.byModel {
		p.makeAddress(pieces)
	}
	// the other lines are for the rider; a line after the address the rules do
	// not know goes there too, marked; one before it ("Hello po") is left, marked
	for i, l := range ls {
		if i >= start && i < end {
			continue
		}
		for _, x := range l.pieces {
			t := p.text(x.a, x.b)
			sure := noteLike(t)
			if notNameRe.Test(t) || (!sure && i < start) {
				continue // "Hi", "谢谢": left, marked as not used
			}
			p.notes = append(p.notes, field{spans: [][2]int{{x.a, x.b}}, v: t, sure: sure, by: "rule"})
			if sure {
				p.mark(x.a, x.b, kNote)
			}
		}
	}
	sort.SliceStable(p.notes, func(i, j int) bool { return p.notes[i].spans[0][0] < p.notes[j].spans[0][0] })
	for _, f := range p.notes {
		p.note.spans = append(p.note.spans, f.spans...)
		p.note.v = joinText(p.note.v, f.v)
		if p.note.by == "" || f.by == "you" {
			p.note.by = f.by
		}
	}
	p.note.sure = len(p.notes) > 0
	for _, f := range p.notes {
		p.note.sure = p.note.sure && f.sure
	}
}

// areaLine: line n is only a short text that is not a note, a greeting or
// a name ("Seattle, WA", "Marseille 13001", "សៀមរាប")
func (p *paster) areaLine(n int) bool {
	l := p.lines[n]
	x, y := p.trimSpan(l[0], l[1], edgeSeps)
	if y <= x || !p.free(x, y) || y-x > 40 {
		return false
	}
	t := p.text(x, y)
	if strings.ContainsAny(t, "。！!?？") || lineNote(t) {
		return false
	}
	for _, part := range strings.FieldsFunc(t, func(c rune) bool { return strings.ContainsRune(",，;；、|،؛၊", c) }) {
		if noteLike(part) || notNameRe.Test(strings.TrimSpace(part)) {
			return false
		}
	}
	return p.name.v != "" || !nameLike(t, p.in.Places, nameAlone)
}

// lineNote: a whole line said to the rider ("到楼下打电话", "Please call when
// you arrive"): one that starts so. Other lines with a note in them
// ("成都市武侯区云岬广场，电梯左侧前台", "Orchard Gate, Edinburgh, door marked
// Deliveries") are an address with its note at the end, which the address
// box's rules read.
func lineNote(t string) bool {
	rs := []rune(strings.TrimSpace(t))
	return !strongPlace(t) && (noteStartRe.TestR(rs) || notePhraseHead.TestR(rs))
}

// strongPlace: a line that says where for sure: a number with a word of a
// place, not only of a unit ("12 rue de la Paix", not "Digicode 1234A, 3e étage")
func strongPlace(t string) bool {
	rs := []rune(t)
	for _, m := range addrtext.UnitMarks(t) {
		a := m.At
		for i := a; i < a+utf8.RuneCountInString(m.S) && i < len(rs); i++ {
			rs[i] = ' '
		}
	}
	return reHasDigit.TestR(rs) && (placeWordRe.TestR(rs) || placeWordOther.TestR(rs) || addrtext.BuildingIn(string(rs)) != nil)
}

// noteTail: where a note for the rider starts at the end of an address line
// ("…3号楼1单元502 到了打电话", "…, Makati. Please call when you arrive"):
// after a separator (or a space, in Chinese, Thai and the like), with no
// number in it; -1 when there is none.
var (
	noteTailStart = addrtext.JS(`(?:^|[,，;；|。.!！]\s*|(?<=[^\p{Latin}\s])\s+)(?=\S)`, "")
	strongNoteRe  = addrtext.JS(`^(?:please|pls\.?|plz|kindly|thanks|thank\s+you|merci|svp|veuillez)(?![\p{L}])`, "i")
)

func noteTail(t []rune) int {
	for _, h := range noteTailStart.All(t) {
		rest := t[h.End:]
		if h.End == 0 || len(rest) == 0 || reHasDigit.TestR(rest) {
			continue
		}
		// a sentence of where not to go is the unit's (the address box's
		// rules: "တိုက် 48ကို မပို့ပါနဲ့"); one of its own after a comma that says
		// no place ("…, Don't knock, baby sleeping") is said to the rider
		said := h.At < len(t) && strings.ContainsRune(",，;；|。.!！", t[h.At]) && !addressy(string(rest))
		if (avoidHead.TestR(rest) && !said) || !(noteStartRe.TestR(rest) || notePhraseHead.TestR(rest)) {
			continue
		}
		// and only at the end: nothing that says where after it
		after := strings.FieldsFunc(string(rest), func(c rune) bool { return strings.ContainsRune(",，;；|/。،؛၊", c) })
		place := false
		for _, a := range after[1:] {
			place = place || addressy(a)
		}
		if !place {
			return h.End
		}
	}
	// a Latin note after a space: only one that cannot be a street's name ("please call")
	for i := 1; i < len(t); i++ {
		if t[i-1] == ' ' && strongNoteRe.TestR(t[i:]) && !reHasDigit.TestR(t[i:]) {
			return i
		}
	}
	return -1
}

// joinText: two parts of one field, as their letters join ("北京市朝阳区" "建国路" together, others with ", ")
func joinText(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	x, _ := utf8.DecodeLastRuneInString(a)
	y, _ := utf8.DecodeRuneInString(b)
	if unicode.Is(unicode.Han, x) && unicode.Is(unicode.Han, y) || unicode.Is(unicode.Han, x) && unicode.IsDigit(y) {
		return a + b
	}
	if strings.ContainsRune(",，;；、", x) {
		return a + " " + b
	}
	return a + ", " + b
}

// makeAddress: the address from what the labels gave and the pieces found,
// with its unit taken out by the address box's rules (the same building,
// unit, note for the rider and country rules)
func (p *paster) makeAddress(pieces []piece) {
	// the text the rules read: the paste from the first part to the last, as
	// it is written (new lines and all, which the rules read as the end of a
	// part), what is between them that is something else left out; and where
	// each of its letters is in the paste
	var parts []piece
	for _, r := range p.region {
		parts = append(parts, piece{r.spans[0][0], r.spans[0][1]})
	}
	parts = append(parts, pieces...)
	sort.Slice(parts, func(i, j int) bool { return parts[i].a < parts[j].a })
	var vt []rune
	var vmap []int
	if len(parts) > 0 {
		in := func(i int) bool {
			for _, x := range parts {
				if i >= x.a && i < x.b {
					return true
				}
			}
			return false
		}
		for i := parts[0].a; i < parts[len(parts)-1].b; i++ {
			switch {
			case in(i):
				vt, vmap = append(vt, p.orig[i]), append(vmap, i)
			case p.s[i] == '\n':
				vt, vmap = append(vt, '\n'), append(vmap, -1)
			case len(vt) > 0 && vt[len(vt)-1] != ' ' && vt[len(vt)-1] != '\n':
				vt, vmap = append(vt, ' '), append(vmap, -1)
			}
		}
	}
	if len(vt) == 0 {
		p.finishAddress("", nil, false)
		return
	}
	text := string(vt)
	var unitSpans []addrtext.Span
	addr := text
	u := addrtext.SplitUnit(text, addrtext.UnitOpts{Country: p.in.Country, Places: p.in.Places})
	if u == nil && unitOnly(text) {
		// only a unit ("Unit 1203", "12楼1203室"): the address is to be found
		r := []rune(text)
		x, y := 0, len(r)
		for x < y && unicode.IsSpace(r[x]) {
			x++
		}
		for y > x && unicode.IsSpace(r[y-1]) {
			y--
		}
		u = &addrtext.UnitSpan{Unit: string(r[x:y]), From: x, To: y}
	}
	if u != nil {
		addr = u.Address
		unitSpans = u.Spans
		if len(unitSpans) == 0 {
			unitSpans = []addrtext.Span{{From: u.From, To: u.To}}
		}
		var us [][2]int
		for _, sp := range unitSpans {
			us = append(us, p.mapSpans(vmap, sp.From, sp.To)...)
		}
		p.unit.spans = append(p.unit.spans, us...)
		p.unit.v = joinText(p.unit.v, u.Unit)
		if p.unit.by == "" {
			p.unit.by = "rule"
			p.unit.sure = len(addrtext.UnitMarks(u.Unit)) > 0
		}
		for _, x := range us {
			p.mark(x[0], x[1], kUnit)
		}
	}
	// what is left is the address
	var spans [][2]int
	in := func(i int) bool {
		for _, sp := range unitSpans {
			if i >= sp.From && i < sp.To {
				return true
			}
		}
		return false
	}
	a := -1
	for i := 0; i <= len(vt); i++ {
		if i < len(vt) && vmap[i] >= 0 && !in(i) {
			if a < 0 {
				a = i
			}
			continue
		}
		if a >= 0 {
			for _, x := range p.mapSpans(vmap, a, i) {
				x0, x1 := p.trimSpan(x[0], x[1], pieceSeps)
				if x1 > x0 {
					spans = append(spans, [2]int{x0, x1})
					p.mark(x0, x1, kAddress)
				}
			}
			a = -1
		}
	}
	addr = strings.Join(strings.FieldsFunc(addr, func(c rune) bool { return c == '\n' || c == '\r' || c == '\t' || c == ' ' }), " ")
	p.finishAddress(addr, spans, p.addrLabeled || strongPlace(addr))
}

// unitOnly: the text is a unit and nothing else
func unitOnly(t string) bool {
	rs := []rune(t)
	for _, m := range addrtext.UnitMarks(t) {
		for i := m.At; i < m.At+utf8.RuneCountInString(m.S) && i < len(rs); i++ {
			rs[i] = ' '
		}
	}
	return len(addrtext.UnitMarks(t)) > 0 && !hasWord(rs)
}

// mapSpans: the parts of the paste that [a, b) of the rules' text stands for
func (p *paster) mapSpans(vmap []int, a, b int) [][2]int {
	var out [][2]int
	for i := a; i < b; i++ {
		o := vmap[i]
		if o < 0 {
			continue
		}
		if n := len(out); n > 0 && out[n-1][1] == o {
			out[n-1][1] = o + 1
			continue
		}
		out = append(out, [2]int{o, o + 1})
	}
	return out
}

func (p *paster) finishAddress(addr string, spans [][2]int, sure bool) {
	// what the person marked as the address, in its place
	all := []field{}
	if addr != "" {
		all = append(all, field{spans: spans, v: addr, sure: sure, by: "rule"})
	}
	all = append(all, p.address...)
	if len(all) == 0 {
		p.address = nil
		return
	}
	// a part with no place in the text (all of it a unit and separators
	// but for what SplitUnit gave back) is joined first, never read at a
	// place it has not (review 5b80f72 B27-7)
	at := func(x field) int {
		if len(x.spans) == 0 {
			return -1
		}
		return x.spans[0][0]
	}
	sort.SliceStable(all, func(i, j int) bool { return at(all[i]) < at(all[j]) })
	f := field{by: "rule", sure: true}
	last := -1
	for _, x := range all {
		if len(x.spans) == 0 {
			f.v = joinText(f.v, x.v)
			f.sure = f.sure && x.sure
			if x.by == "you" {
				f.by = "you"
			}
			continue
		}
		// parts next to each other are joined as written ("4001" marked by the person, "Trump Tower")
		a := x.spans[0][0]
		if gap := strings.TrimSpace(p.text(min(max(last, 0), a), a)); last >= 0 && last <= a && a-last <= 3 && (gap == "" || strings.Trim(gap, pieceSeps) == "") && f.v != "" {
			sep := " "
			if gap != "" {
				sep = gap + " "
			}
			f.v += sep + x.v
		} else {
			f.v = joinText(f.v, x.v)
		}
		last = x.spans[len(x.spans)-1][1]
		f.spans = append(f.spans, x.spans...)
		f.sure = f.sure && x.sure
		if x.by == "you" {
			f.by = "you"
		}
	}
	p.address = []field{f}
}

// ---- the answer ----

func (p *paster) result() *PasteResult {
	u16 := addrtext.U16(string(p.orig))
	spans := func(ss [][2]int) [][2]int {
		out := make([][2]int, 0, len(ss))
		for _, s := range ss {
			out = append(out, [2]int{u16[s[0]], u16[s[1]]})
		}
		sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
		return out
	}
	out := func(f field) *PasteField {
		if strings.TrimSpace(f.v) == "" {
			return nil
		}
		return &PasteField{V: strings.TrimSpace(f.v), Title: f.title, At: spans(f.spans), Sure: f.sure, By: f.by}
	}
	r := &PasteResult{Alt: []PasteField{}, Unused: [][2]int{}, Places: []AddressHint{}, N: u16[len(p.orig)]}
	r.Fields.Name = out(p.name)
	r.Fields.Phone = out(p.phone)
	if len(p.address) > 0 {
		r.Fields.Address = out(p.address[0])
		if b := addrtext.BuildingIn(p.address[0].v); r.Fields.Address != nil && b != nil {
			r.Fields.Building = &PasteField{V: b.S, At: [][2]int{}, Sure: true, By: "rule"}
		}
	}
	r.Fields.Unit = out(p.unit)
	r.Fields.Note = out(p.note)
	for _, a := range p.alts {
		if a.v != "" {
			r.Alt = append(r.Alt, *out(a))
		}
	}
	if p.mapFind != nil {
		pt := &PastePoint{Name: p.mapFind.Name, Plus: p.mapFind.Plus, Link: p.mapFind.Link, Short: p.mapFind.Short, At: spans(p.point.spans)}
		if p.mapFind.At != nil {
			lat, lng := p.mapFind.At[0], p.mapFind.At[1]
			pt.Lat, pt.Lng = &lat, &lng
		}
		r.Fields.Point = pt
	}
	// the parts used for nothing: words left, and a line the rules put in the note unsure
	a := -1
	for i := 0; i <= len(p.kind); i++ {
		free := i < len(p.kind) && p.kind[i] == kNone && p.s[i] != '\n'
		if free {
			if a < 0 {
				a = i
			}
			continue
		}
		if a >= 0 {
			x, y := p.trimSpan(a, i, edgeSeps)
			if y > x && hasWord(p.s[x:y]) {
				r.Unused = append(r.Unused, [2]int{u16[x], u16[y]})
			}
			a = -1
		}
	}
	return r
}
