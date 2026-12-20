// Package phone checks and tidies the phone numbers people type, everywhere
// the platform asks for one (docs/PHONE_CHECK_DESIGN.md).
//
// A number is kept as E.164 (+639668029171). The rules are Google's
// libphonenumber (the Go port, github.com/nyaruka/phonenumbers); the web
// pages use the JavaScript port (web/src/phone.ts) with the same steps, and
// both run the same cases (testdata/cases.json), so a number the page lets
// through is one the server keeps, and the reason it gives is the same.
//
// Check never calls out: the number does not leave the server.
package phone

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/nyaruka/phonenumbers"
)

// Use is what the number is for (design §5); it decides what is refused and
// what is only pointed out.
type Use string

const (
	// SMS: a number that receives a code (sign-in, sign-up, binding). It
	// must be a mobile number.
	SMS Use = "sms"
	// Contact: a number to reach a customer (address, order, member, booking).
	// A landline is let through with a note.
	Contact Use = "contact"
	// WhatsApp: a number that makes a wa.me link.
	WhatsApp Use = "whatsapp"
	// Business: a store's, supplier's or staff member's number; it may carry
	// an extension (转 12, ext 12).
	Business Use = "business"
)

// Problems (red): the number is not kept.
const (
	Empty     = "EMPTY"
	NotNumber = "NOT_NUMBER"
	NoCountry = "NO_COUNTRY"
	TooShort  = "TOO_SHORT"
	TooLong   = "TOO_LONG"
	BadLength = "BAD_LENGTH"
	NotMobile = "NOT_MOBILE"
)

// Warnings (yellow): the number is kept, the person is asked to look again.
const (
	UnknownRange = "UNKNOWN_RANGE"
	OtherCountry = "OTHER_COUNTRY"
	Landline     = "LANDLINE"
)

// Fixes (grey): what was tidied without asking.
const (
	FixDigits = "DIGITS"      // other scripts' or full-width digits
	FixIntl   = "INTL_PREFIX" // 00 written for +
	FixTrunk  = "TRUNK_ZERO"  // the home 0 written after the code (+63 0966…)
	FixDouble = "DOUBLE_CODE" // the code written twice (+63 63 966…)
)

// Kinds of number.
const (
	KindMobile   = "mobile"
	KindLandline = "landline"
	KindService  = "service" // toll-free, premium, shared cost: not a person's phone
	KindOther    = "other"
)

// Result is what Check found.
type Result struct {
	// E164 is the number as it is kept. Set whenever the digits could be read
	// as a number of a country, also when Error is set (so a page can keep
	// what was typed); only kept when Error is empty.
	E164 string `json:"e164,omitempty"`
	// Ext is the extension (Business only).
	Ext string `json:"ext,omitempty"`
	// Country is the ISO 3166-1 code of the number (of its calling code when
	// the number itself is not known), Dial its calling code.
	Country string `json:"country,omitempty"`
	Dial    string `json:"dial,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Error   string `json:"error,omitempty"`
	Warn    string `json:"warn,omitempty"`
	// Need is how many digits are missing (TooShort) or extra (TooLong), when
	// adding or taking off that many makes a real number; 0 when unknown.
	Need int `json:"need,omitempty"`
	// Suggest is the number read as one of SuggestCountry, when it is not
	// one of the country asked for but is a mobile number there.
	Suggest        string   `json:"suggest,omitempty"`
	SuggestCountry string   `json:"suggest_country,omitempty"`
	Fixes          []string `json:"fixes,omitempty"`
}

// OK says whether the number can be kept.
func (r Result) OK() bool { return r.Error == "" }

// Common are the countries looked at for OTHER_COUNTRY, in this order: the
// first screen of the calling-code picker (web/src/dial.ts COMMON).
var Common = []string{"CN", "HK", "MO", "TW", "SG", "MY", "PH", "TH", "ID", "VN", "MM", "KH", "LA", "BN",
	"US", "CA", "AU", "NZ", "GB", "FR", "DE", "IT", "ES", "NL", "JP", "KR", "AE"}

// zeros are the digit zeros of the scripts people here type in; each is
// followed by 1 to 9. libphonenumber reads full-width and Arabic digits but
// not Thai, Lao, Myanmar or Khmer ones, so all are turned into 0-9 first.
var zeros = []rune{
	0xFF10, // full-width
	0x0660, // Arabic-Indic
	0x06F0, // Persian
	0x0966, // Devanagari
	0x09E6, // Bengali
	0x0BE6, // Tamil
	0x0E50, // Thai
	0x0ED0, // Lao
	0x1040, // Myanmar
	0x1090, // Myanmar Shan
	0x17E0, // Khmer
}

func digitOf(r rune) (rune, bool) {
	if r >= '0' && r <= '9' {
		return r, true
	}
	for _, z := range zeros {
		if r >= z && r <= z+9 {
			return '0' + (r - z), true
		}
	}
	return 0, false
}

// Digits is the digits of raw in 0-9, whatever script they were typed in
// (０９１７, ๐๙๑๗ → 0917); everything else is left out. For search boxes.
func Digits(raw string) string {
	out := make([]rune, 0, len(raw))
	for _, r := range raw {
		if d, ok := digitOf(r); ok {
			out = append(out, d)
		}
	}
	return string(out)
}

// separators people put between digits; anything else (a letter, a word)
// makes the text not a number.
const separators = "-‐‑‒–—―−﹣－()（）[]［］.．/／·・'"

func invisible(r rune) bool {
	switch {
	case r >= 0x200B && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2060 && r <= 0x2069, r == 0xFEFF:
		return true
	}
	return false
}

// extRe finds an extension at the end: "转 12", "ext. 12", "x12", "#12".
var extRe = regexp.MustCompile(`(?i)\s*(?:ext\.?|extension|x|#|转|轉|分机|分機|内线|內線|内線|ต่อ)\s*[:：.]?\s*([0-9]{1,7})\s*$`)

// clean turns what was typed into "+digits" or "digits". ok is false when
// something in it is not part of a number.
func clean(raw string) (out, ext string, fixes []string, ok bool) {
	var b strings.Builder
	other := false
	for _, r := range raw {
		if d, isDigit := digitOf(r); isDigit {
			if d != r {
				other = true
			}
			b.WriteRune(d)
			continue
		}
		switch {
		case r == '＋':
			b.WriteRune('+')
		case invisible(r):
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if m := extRe.FindStringSubmatchIndex(s); m != nil && m[0] > 0 {
		ext, s = s[m[2]:m[3]], s[:m[0]]
	}
	var d strings.Builder
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			d.WriteRune(r)
		case r == '+':
			// the first one is the start of a calling code; another one (pasted
			// twice) is dropped and the digits tell
			if i == 0 {
				d.WriteRune(r)
			}
		case unicode.IsSpace(r), strings.ContainsRune(separators, r):
		default:
			return "", "", nil, false
		}
	}
	out = d.String()
	if other {
		fixes = append(fixes, FixDigits)
	}
	if strings.HasPrefix(out, "00") {
		out = "+" + out[2:]
		fixes = append(fixes, FixIntl)
	}
	return out, ext, fixes, strings.Trim(out, "+") != ""
}

func kindOf(t phonenumbers.PhoneNumberType) string {
	switch t {
	case phonenumbers.MOBILE, phonenumbers.FIXED_LINE_OR_MOBILE:
		return KindMobile
	case phonenumbers.FIXED_LINE:
		return KindLandline
	case phonenumbers.TOLL_FREE, phonenumbers.PREMIUM_RATE, phonenumbers.SHARED_COST, phonenumbers.UAN, phonenumbers.VOICEMAIL:
		return KindService
	}
	return KindOther
}

func known(region string) bool { return phonenumbers.GetSupportedRegions()[region] }

func parse(s, region string) (*phonenumbers.PhoneNumber, error) {
	if !known(region) {
		region = "ZZ"
	}
	return phonenumbers.Parse(s, region)
}

func valid(s, region string) (*phonenumbers.PhoneNumber, bool) {
	n, err := parse(s, region)
	if err != nil || !phonenumbers.IsValidNumber(n) {
		return nil, false
	}
	return n, true
}

func e164(n *phonenumbers.PhoneNumber) string {
	return "+" + strconv.Itoa(int(n.GetCountryCode())) + phonenumbers.GetNationalSignificantNumber(n)
}

// twice: the code is written a second time on its own ("+63 63 966…",
// "+63+63 966…", "0063 (63) 966…").
func twice(raw, cc string) bool {
	var b strings.Builder
	for _, r := range raw {
		if d, ok := digitOf(r); ok {
			b.WriteRune(d)
		} else if r == '＋' {
			b.WriteRune('+')
		} else {
			b.WriteRune(r)
		}
	}
	re := regexp.MustCompile(`^[^0-9+]*(?:\+|00)[^0-9]*` + cc + `[^0-9]+(?:\+|00)?[^0-9]*` + cc + `(?:[^0-9]|$)`)
	return re.MatchString(b.String())
}

// missing finds how many digits are missing or extra: adding k (up to 3) of
// the same digit at the end, or taking the last k off, makes a real number.
// Adding is tried first, and fewer before more. With mobile only a mobile
// number counts: when the length itself is possible, so that a number of a
// range not known yet stays a warning (Q3), unless it is a mobile number a
// digit or two away (a mobile number has one length in most countries).
func missing(s, region string, mobile bool) (string, int) {
	ok := func(c string) bool {
		n, v := valid(c, region)
		return v && (!mobile || kindOf(phonenumbers.GetNumberType(n)) == KindMobile)
	}
	digits := len(strings.TrimPrefix(s, "+"))
	for k := 1; k <= 3; k++ {
		for d := '0'; d <= '9'; d++ {
			if ok(s + strings.Repeat(string(d), k)) {
				return TooShort, k
			}
		}
		if digits-k >= 4 && ok(s[:len(s)-k]) {
			return TooLong, k
		}
	}
	return "", 0
}

func regionOf(n *phonenumbers.PhoneNumber, region string) string {
	cc := int(n.GetCountryCode())
	if phonenumbers.IsValidNumber(n) {
		if r := phonenumbers.GetRegionCodeForNumber(n); r != "" && r != "ZZ" && r != "001" {
			return r
		}
	}
	if known(region) && phonenumbers.GetCountryCodeForRegion(region) == cc {
		return region
	}
	if r := phonenumbers.GetRegionCodeForCountryCode(cc); r != "ZZ" && r != "001" {
		return r
	}
	return ""
}

// lengths are the lengths a number of each calling code can have after the
// code (of the code's main country), shortest first.
var lengths = func() map[int32][]int32 {
	m := map[int32][]int32{}
	coll, err := phonenumbers.MetadataCollection()
	if err != nil {
		return m
	}
	for _, md := range coll.GetMetadata() {
		cc := md.GetCountryCode()
		if md.GetId() != "001" && phonenumbers.GetRegionCodeForCountryCode(int(cc)) != md.GetId() {
			continue
		}
		if l := md.GetGeneralDesc().GetPossibleLength(); len(l) > 0 {
			m[cc] = l
		}
	}
	return m
}()

// lengthOf says what is wrong with the length of a number that is not a real
// one: "" when the length is one the code's numbers have (the same reading
// as libphonenumber-js's validatePhoneNumberLength).
func lengthOf(cc int32, nsn string) string {
	l := lengths[cc]
	if len(l) == 0 {
		return ""
	}
	n := int32(len(nsn))
	switch {
	case n == l[0]:
		return ""
	case n < l[0]:
		return TooShort
	case n > l[len(l)-1]:
		return TooLong
	}
	for _, x := range l[1:] {
		if x == n {
			return ""
		}
	}
	return BadLength
}

// Check reads what someone typed as a phone number for use. A number written
// without + is read as one of region (ISO 3166-1, such as "PH").
func Check(raw, region string, use Use) Result {
	region = strings.ToUpper(strings.TrimSpace(region))
	var r Result
	if strings.TrimSpace(raw) == "" {
		r.Error = Empty
		return r
	}
	s, ext, fixes, ok := clean(raw)
	r.Fixes = fixes
	if !ok {
		r.Error = NotNumber
		return r
	}
	if ext != "" {
		if use != Business {
			r.Error = NotNumber
			return r
		}
		r.Ext = ext
	}
	intl := strings.HasPrefix(s, "+")
	if strings.HasPrefix(s, "+0") {
		r.Error = NoCountry
		return r
	}
	if len(strings.TrimPrefix(s, "+")) < 4 {
		r.Error = TooShort
		if known(region) {
			r.Country = region
		}
		return r
	}
	n, err := parse(s, region)
	if err != nil {
		switch {
		case errors.Is(err, phonenumbers.ErrInvalidCountryCode):
			r.Error = NoCountry
		case errors.Is(err, phonenumbers.ErrNotANumber):
			r.Error = NotNumber
		default: // too short (also after the calling code) or too long
			r.Error, r.Need = missing(s, region, false)
			if r.Error == "" {
				r.Error = TooShort
				if errors.Is(err, phonenumbers.ErrNumTooLong) {
					r.Error = TooLong
				}
			}
		}
		if r.Error != NoCountry && r.Error != NotNumber && known(region) {
			r.Country = region
		}
		if !intl && r.Error != NotNumber {
			r.suggest(s, region)
		}
		return r
	}
	cc := strconv.Itoa(int(n.GetCountryCode()))
	r.Dial = cc
	r.Country = regionOf(n, region)
	r.E164 = e164(n)
	nsn := phonenumbers.GetNationalSignificantNumber(n)
	if intl {
		after := strings.TrimPrefix(s, "+"+cc)
		if strings.HasPrefix(after, "0") && !strings.HasPrefix(nsn, "0") && after != nsn {
			r.Fixes = append(r.Fixes, FixTrunk)
		}
	}
	// "+63 63 966 802 9171": the code written twice, the second on its own. A
	// number may itself start with the code's digits (+95 9595…, Myanmar's
	// 09 595…), so the digits alone do not say it.
	if !phonenumbers.IsValidNumber(n) && intl && strings.HasPrefix(nsn, cc) && twice(raw, cc) {
		if m, ok := valid("+"+cc+nsn[len(cc):], ""); ok {
			n, nsn = m, phonenumbers.GetNationalSignificantNumber(m)
			r.E164, r.Country = e164(n), regionOf(n, region)
			r.Fixes = append(r.Fixes, FixDouble)
		}
	}
	if phonenumbers.IsValidNumber(n) {
		r.Kind = kindOf(phonenumbers.GetNumberType(n))
		switch {
		case use == SMS && (r.Kind == KindLandline || r.Kind == KindService):
			r.Error = NotMobile
		case (use == Contact || use == WhatsApp) && r.Kind == KindLandline:
			r.Warn = Landline
		}
		return r
	}
	reason := lengthOf(n.GetCountryCode(), nsn)
	r.Error, r.Need = missing(s, region, reason == "")
	if r.Error == "" {
		r.Error = reason
		if reason == "" {
			r.Warn = UnknownRange
		}
	}
	if !intl {
		r.suggest(s, region)
	}
	return r
}

// suggest looks for the country the number is a mobile number of, when it is
// not one of the country asked for: a Chinese number typed with +63 picked.
// Not when a digit more or less makes it a number of the country asked for
// (a slip, not another country), nor when it starts with that country's own
// trunk 0 (written as a number at home).
func (r *Result) suggest(s, region string) {
	if r.Need > 0 {
		return
	}
	if p := phonenumbers.GetNddPrefixForRegion(region, true); p != "" && strings.HasPrefix(s, p) {
		return
	}
	home := 0
	if known(region) {
		home = phonenumbers.GetCountryCodeForRegion(region)
	}
	for _, c := range Common {
		if c == region || (home != 0 && phonenumbers.GetCountryCodeForRegion(c) == home) {
			continue
		}
		n, ok := valid(s, c)
		if !ok || kindOf(phonenumbers.GetNumberType(n)) != KindMobile {
			continue
		}
		r.Suggest, r.SuggestCountry = e164(n), c
		if r.Error == "" {
			r.Warn = OtherCountry
		}
		return
	}
}

// Normalize is the number as kept, or "" when it cannot be read as a number
// (warnings and what it is for do not matter). For looking up.
func Normalize(raw, region string) string {
	r := Check(raw, region, Contact)
	if r.Error != "" {
		return ""
	}
	return r.E164
}

// International is a number kept whole (+6621234567) written with its code
// and spaces, as anyone anywhere reads it ("+66 2 123 4567"; pages the server
// writes itself, docs/PHONE_CHECK_DESIGN.md §9). Anything else is as it is.
func International(e164 string) string {
	if !strings.HasPrefix(e164, "+") {
		return e164
	}
	n, err := parse(e164, "ZZ")
	if err != nil {
		return e164
	}
	return phonenumbers.Format(n, phonenumbers.INTERNATIONAL)
}

// Local is a number kept whole as it is dialled at home in its country, the
// digits only ("+8613800000000" → "13800000000", "+639171234567" →
// "09171234567"): for an address a seller's shop reads in that country.
// Anything else is as it is.
func Local(e164 string) string {
	if !strings.HasPrefix(e164, "+") {
		return e164
	}
	n, err := parse(e164, "ZZ")
	if err != nil {
		return e164
	}
	return Digits(phonenumbers.Format(n, phonenumbers.NATIONAL))
}
