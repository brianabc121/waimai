package app

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Keeping customers' personal details from the models
// (docs/SECURITY_DESIGN.md §6.4, Q12, SEC-9). Before a request of a private
// use (aiPrivate) leaves for a relay, phone numbers, e-mail addresses, ID
// numbers, unit numbers and the customer's own names, phone numbers and
// addresses are put in place of placeholders such as [PHONE_1]; the answer
// gets the details back. A placeholder stands for the same detail
// everywhere in one request; another request numbers its own.

// veilWord is a detail the caller knows of the customer a call is about.
type veilWord struct {
	Text string `json:"t"`
	Kind string `json:"k"` // NAME, ADDR, PHONE
}

type aiVeilKey struct{}

// withAIVeil names the details of the customer the calls are about, to be
// hidden as well as what the patterns find.
func withAIVeil(ctx context.Context, words []veilWord) context.Context {
	return context.WithValue(ctx, aiVeilKey{}, words)
}

func aiVeilWords(ctx context.Context) []veilWord {
	w, _ := ctx.Value(aiVeilKey{}).([]veilWord)
	return w
}

// aiVeilNote is added to the system prompt of every private request, found
// details or not, so that a request's opening stays the same for the cache.
const aiVeilNote = "\n\nPRIVACY: personal details (phone numbers, e-mail addresses, ID numbers, unit numbers, the customer's names and addresses) " +
	"are replaced with placeholders such as [PHONE_1], [EMAIL_1], [ID_1], [ADDR_1] or [NAME_1]. When you need such a detail, " +
	"write its placeholder exactly as it is: the system puts the detail back. Never guess or make up what a placeholder stands for."

var (
	veilMail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+`)
	// a mainland ID card's 18 characters; a passport's letter and 7–8 digits
	// (two letters and digits are left: couriers' tracking numbers look so)
	veilID = regexp.MustCompile(`\b\d{17}[\dXx]\b|\b[A-Z]\d{7,8}[A-Z]?\b`)
	// a run of digits with spaces, dashes and brackets: veilPhoneOK decides
	veilPhone = regexp.MustCompile(`(?:\+|\(\d{1,4}\)\s?)?\d[\d \-()]{5,}\d`)
	veilDate  = regexp.MustCompile(`^(19|20)\d{2}[-/.]\d{1,2}([-/.]\d{1,2})?(\D|$)`)
	veil8     = regexp.MustCompile(`^[3-9]\d{3}[ -]?\d{4}$`)
	// unit numbers: 3栋2单元1203室, 12楼1203室, A座1503
	veilUnitZh   = regexp.MustCompile(`(?:[0-9A-Za-z]{1,6}\s*(?:号楼|号房|号铺|栋|幢|座|单元|楼|层|室)\s*){1,5}`)
	veilUnitOne  = regexp.MustCompile(`室|栋|幢|单元|号楼|号房|号铺`)
	veilUnitPart = regexp.MustCompile(`号楼|号房|号铺|栋|幢|座|单元|楼|层|室`)
	// Unit 12-03, Rm 1203, Blk 123, #12-34
	veilUnitEn = regexp.MustCompile(`(?i)\b(?:unit|rm|room|flat|apt|apartment|suite|ste|blk|block|lot|house\s+no\.?)\s*#?\s*[A-Za-z]?\d+[A-Za-z]?(?:\s*[-/]\s*[A-Za-z]?\d+[A-Za-z]?)?|#\s?\d{1,3}\s?-\s?\d{1,5}\b`)
	veilGroups = regexp.MustCompile(`[ \-()]+`)
)

// aiVeil is one request's placeholders.
type aiVeil struct {
	words []veilWord
	put   map[string]string // detail -> placeholder
	back  map[string]string // placeholder -> detail
	n     map[string]int
}

// newAIVeil starts the placeholders of one request; words are the
// customer's own details.
func newAIVeil(words []veilWord) *aiVeil {
	v := &aiVeil{put: map[string]string{}, back: map[string]string{}, n: map[string]int{}}
	seen := map[string]bool{}
	for _, w := range words {
		w.Text = strings.TrimSpace(w.Text)
		if !veilWordOK(w.Text) || seen[w.Text] {
			continue
		}
		seen[w.Text] = true
		v.words = append(v.words, w)
	}
	// the longest first, so that a name inside an address goes with it
	sort.SliceStable(v.words, func(i, j int) bool { return len(v.words[i].Text) > len(v.words[j].Text) })
	return v
}

// veilWordOK: two characters of Chinese and the like, three of Latin
// letters (shorter ones are inside too many other words).
func veilWordOK(s string) bool {
	n := utf8.RuneCountInString(s)
	if n >= 3 {
		return true
	}
	if n < 2 {
		return false
	}
	for _, r := range s {
		if r < 0x80 {
			return false
		}
	}
	return true
}

// mark is the placeholder of a detail.
func (v *aiVeil) mark(kind, detail string) string {
	if p, ok := v.put[detail]; ok {
		return p
	}
	v.n[kind]++
	p := "[" + kind + "_" + strconv.Itoa(v.n[kind]) + "]"
	v.put[detail], v.back[p] = p, detail
	return p
}

// Hidden reports how many details the request had hidden.
func (v *aiVeil) Hidden() int { return len(v.back) }

// hide puts placeholders in place of the details in s.
func (v *aiVeil) hide(s string) string {
	if s == "" {
		return s
	}
	for _, w := range v.words {
		s = replaceWord(s, w.Text, func() string { return v.mark(w.Kind, w.Text) })
	}
	s = veilMail.ReplaceAllStringFunc(s, func(m string) string { return v.mark("EMAIL", m) })
	s = veilID.ReplaceAllStringFunc(s, func(m string) string { return v.mark("ID", m) })
	s = replaceFound(veilPhone, s, func(m string, before, after rune) string {
		t := strings.TrimRight(m, " -(")
		// a number inside a longer code (SF1234567890) is not a phone
		if !veilPhoneOK(t) || asciiAlnum(before) || asciiAlnum(after) {
			return m
		}
		return v.mark("PHONE", t) + m[len(t):]
	})
	s = veilUnitZh.ReplaceAllStringFunc(s, func(m string) string {
		t := strings.TrimSpace(m)
		if len(veilUnitPart.FindAllString(t, -1)) < 2 && !veilUnitOne.MatchString(t) {
			return m // 5层蛋糕, 3楼: a floor alone says little
		}
		return strings.Replace(m, t, v.mark("ADDR", t), 1)
	})
	s = veilUnitEn.ReplaceAllStringFunc(s, func(m string) string { return v.mark("ADDR", m) })
	return s
}

// veilMax is the longest text hideTo reads.
const veilMax = 2000

// hideTo is hide of a text kept to max characters. The details go first:
// cut first, the half of a number that is left is no number any more (review
// 1184f67 B57c-13); and a placeholder is kept whole or not at all.
func (v *aiVeil) hideTo(s string, max int) string {
	rs := []rune(s)
	long := len(rs) > veilMax
	if long {
		rs = rs[:veilMax]
	}
	out := []rune(v.hide(string(rs)))
	if long && len(out) <= max+60 { // the end may be half of something
		out = out[:len(out)-min(len(out), 60)]
	}
	if len(out) <= max {
		return strings.TrimSpace(string(out))
	}
	cut := string(out[:max])
	if i := strings.LastIndexByte(cut, '['); i >= 0 {
		if m := veilMarkRe.FindString(string(out)[i:]); m != "" && i+len(m) > len(cut) {
			cut = cut[:i]
		}
	}
	return strings.TrimSpace(cut)
}

// veilMarkRe is a placeholder a text starts with.
var veilMarkRe = regexp.MustCompile(`^\[[A-Z]+(?:_[A-Z]+)*_\d+\]`)

// veilPhoneOK says a run of digits is a phone number: 9 to 13 digits in at
// most four groups (15 and five after a +), not a date; or eight digits as
// in Singapore and Hong Kong (9123 4567).
func veilPhoneOK(m string) bool {
	if veilDate.MatchString(m) {
		return false
	}
	n := 0
	for _, r := range m {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	groups := 0
	for _, g := range veilGroups.Split(strings.TrimPrefix(m, "+"), -1) {
		if g != "" {
			groups++
		}
	}
	if strings.HasPrefix(m, "+") {
		return n >= 8 && n <= 15 && groups <= 5
	}
	if n == 8 {
		return veil8.MatchString(m)
	}
	return n >= 9 && n <= 13 && groups <= 4
}

func asciiAlnum(r rune) bool { return r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) }

// replaceFound replaces each match of re in s with what to says, told the
// characters just before and after the match (0 at either end).
func replaceFound(re *regexp.Regexp, s string, to func(m string, before, after rune) string) string {
	var b strings.Builder
	last := 0
	for _, ix := range re.FindAllStringIndex(s, -1) {
		var before, after rune
		if ix[0] > 0 {
			before, _ = utf8.DecodeLastRuneInString(s[:ix[0]])
		}
		if ix[1] < len(s) {
			after, _ = utf8.DecodeRuneInString(s[ix[1]:])
		}
		b.WriteString(s[last:ix[0]])
		b.WriteString(to(s[ix[0]:ix[1]], before, after))
		last = ix[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// replaceWord replaces each whole-word use of w in s. A word of Latin
// letters or digits only counts where it is not part of a longer one.
func replaceWord(s, w string, to func() string) string {
	if !strings.Contains(s, w) {
		return s
	}
	first, _ := utf8.DecodeRuneInString(w)
	last, _ := utf8.DecodeLastRuneInString(w)
	edge := asciiAlnum
	var b strings.Builder
	for {
		i := strings.Index(s, w)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[i+len(w):])
		if (edge(first) && i > 0 && edge(before)) || (edge(last) && i+len(w) < len(s) && edge(after)) {
			b.WriteString(s[:i+len(w)])
		} else {
			b.WriteString(s[:i])
			b.WriteString(to())
		}
		s = s[i+len(w):]
	}
}

// cover hides the details of a request: the system prompt and every text
// part. The parts are copied, the caller's are left as they were.
func (v *aiVeil) cover(req aiRequest) aiRequest {
	req.System = v.hide(req.System) + aiVeilNote
	parts := make([]aiPart, len(req.Parts))
	for i, p := range req.Parts {
		if p.Data == nil {
			p.Text = v.hide(p.Text)
		}
		parts[i] = p
	}
	req.Parts = parts
	return req
}

// show puts the details back in an answer; in a JSON answer each goes in
// as a JSON string's content.
func (v *aiVeil) show(s string, inJSON bool) string {
	if len(v.back) == 0 || !strings.Contains(s, "[") {
		return s
	}
	pairs := make([]string, 0, 2*len(v.back))
	for p, d := range v.back {
		if inJSON {
			b, _ := json.Marshal(d)
			d = string(b[1 : len(b)-1])
		}
		pairs = append(pairs, p, d)
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

// customerVeil is what the calls about a customer hide besides what the
// patterns find: the phone the customer signed in with and the names,
// phones and addresses of the address book.
func (a *App) customerVeil(ctx context.Context, customerID int64) []veilWord {
	if customerID == 0 {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT phone, 'PHONE' FROM customers WHERE id=$1
		UNION SELECT contact_name, 'NAME' FROM customer_addresses WHERE customer_id=$1
		UNION SELECT phone, 'PHONE' FROM customer_addresses WHERE customer_id=$1
		UNION SELECT place_name, 'ADDR' FROM customer_addresses WHERE customer_id=$1
		UNION SELECT place_address, 'ADDR' FROM customer_addresses WHERE customer_id=$1
		UNION SELECT unit, 'ADDR' FROM customer_addresses WHERE customer_id=$1`, customerID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []veilWord
	for rows.Next() {
		var w veilWord
		if rows.Scan(&w.Text, &w.Kind) == nil && strings.TrimSpace(w.Text) != "" {
			out = append(out, w)
		}
	}
	return out
}
