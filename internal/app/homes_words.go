package app

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// How the words of a home are read (docs/HOMES_DESIGN.md FY28, FY66): what
// its lister says they do not take is no offer of it, and a day or a price
// is no phone number (review bea0966 B51a-6, B51a-7).

// What says no before a word ("不接日租", "no staycation"), and after it
// ("staycation not allowed", "博彩公司勿扰"). One that may go on ("日租不收
// 押金", "日租 谢绝还价") says no only where it ends. All of it on one line:
// the 无 that ends the line before answers something else (review 1184f67
// B51a-2, B51a-3).
const (
	// a word in Chinese follows at once ("中介费无 日租1500" refuses the
	// fee); one in Latin letters may have a space before it ("不接 POGO")
	refuseBefore = `(?:不接受|不接待|不允许|不可以|不需要|不收取|不租给|不提供|不接|不做|不收|不租|不可|不能|不要|不用|不|禁止|严禁|谢绝|拒绝|没有|无|免)`
	// between the no and the word: "不接任何日租", "不做短期日租"
	refuseAny   = `(?:任何形式的?|任何|任意|一切|所有|各种|短期的?|短租的?)?`
	refuseGap   = `(?:不接受|不接待|不允许|不收取|不提供|不接|不做|不收|不租|不要|禁止|严禁|谢绝|拒绝|没有|无)[ \t]+`
	refuseLatin = `\b(?:strictly[ \t]+)?(?:(?:no|not|non|never|without|cannot)\b|(?:do|does|is|are|ca|wo)n['’]?t\b)(?:[ \t]+|-)` +
		`(?:(?:accept|accepting|allow|allowing|take|taking|offer|offering|do|doing|entertain|entertaining|provide|providing)[ \t]+)?(?:(?:for|to|any|an|a)[ \t]+){0,2}`
	// "不限国籍", "not Chinese only": the only no of what is never written of
	// the people. "Non Chinese only" still chooses them (B51a-5).
	refusePeople = `(?:不|不是|没有)|\bnot[ \t]+(?:for[ \t]+)?`
	refuseStop   = `[ \t]*(?:$|[。，,.;；!！、）)])`
	refuseAfter  = `(?:勿扰|勿来|免谈|除外|谢绝|不接受|不接待|不允许|不可以|不接|不做|不收|不租|不可|不要)` + refuseStop +
		`|(?:(?:is|are)[ \t]+)?(?:strictly[ \t]+)?(?:not[ \t]+(?:allowed|accepted|welcome|permitted)|prohibited)\b`
	refuseAnd = `[ \t]*(?:[、/,，]|和|或者?|及|与|跟|\bor\b|\band\b|\bnor\b)[ \t]*(?:\bor\b[ \t]*|\bnor\b[ \t]*|\bno\b[ \t]*)?`
	// "不接日租，周租，长租优先": what comes after says it is for long stays
	refuseLong = `[ \t]*[,，][ \t]*(?:(?:只|仅|限|只限|仅限)(?:接|做|收|租)?(?:长租|长住|年租)|长租(?:优先|为主|为佳)|` +
		`(?:strictly[ \t]+)?(?:for[ \t]+)?long[ \t-]*(?:term|stay)(?:[ \t]+(?:lease|leases|rent|rental|rentals|stay|stays|tenants?))?[ \t]+(?:only|preferred)\b)`
	// "No POGO or staycation allowed": joined by or, all of them are refused.
	// After a comma alone ("No POGO, staycation allowed") the last is offered.
	refuseOr = `[ \t]*(?:/|\bor\b|\bnor\b|或者?)[ \t]*(?:any[ \t]+)?`
	refuseOK = `[ \t]*(?:(?:is|are|will[ \t]+be)[ \t]+)?(?:allowed|accepted|permitted|welcome|entertained)\b`
	// words refused after them, together: "日租、周租不接", "日租周租勿扰"; after
	// a comma the first may be offered ("可日租，周租不接")
	refuseWith = `[ \t]*(?:[、/]|和|或者?|及|与|跟|\bor\b|\band\b)?[ \t]*`
	refuseEnd  = `[ \t]*(?:勿扰|免谈|谢绝|please\b|pls\b)?[ \t]*(?:$|[。.;；!！）)])`
)

var (
	// a field and its value: the 无 of "中介费：无日租1500", the no of "Pets:
	// no daily rent ok", the 免 of "押金全免日租500" answer the field
	refuseValueRe = regexp.MustCompile(`:[ \t]*$`)
	refuseNoneRe  = regexp.MustCompile(`^(?:无|免|没有)`)
	refuseNoRe    = regexp.MustCompile(`^no\b`)
	// what a list refused at its end cannot come after: "可日租和周租不接"
	// offers the first
	refuseMayRe   = regexp.MustCompile(`(?:可以?|能|接受?|支持|提供|有|做|收|\b(?:ok|okay|for|available|offers?|allow|accept|yes)[ \t:]*)[ \t]*$`)
	refuseOfferRe = regexp.MustCompile(`^[ \t]*(?:(?:is|are)[ \t]+)?(?:(?:ok|okay|available|possible)\b|(?:at|for|from)?[ \t]*[₱$¥p]?[ \t]*\d)`)
)

// answers says the no a match starts with answers the field before it, and
// refuses nothing of what comes after.
func answers(before, match, after string) bool {
	if strings.HasPrefix(match, "免") && (strings.HasSuffix(before, "全") || strings.HasSuffix(before, "减")) {
		return true
	}
	if !refuseValueRe.MatchString(before) {
		return false
	}
	return refuseNoneRe.MatchString(match) || refuseNoRe.MatchString(match) && refuseOfferRe.MatchString(after)
}

// houseAlts is the words as one pattern, and those in Latin letters alone.
func houseAlts(lists ...[]string) (all, latin string) {
	var words []string
	for _, l := range lists {
		for _, w := range l {
			if w = halfWidth(strings.TrimSpace(w)); w != "" {
				words = append(words, w)
			}
		}
	}
	// the longest first: "no filipinos" before "no filipino"
	slices.SortFunc(words, func(a, b string) int { return len(b) - len(a) })
	var alts, lat []string
	for _, w := range words {
		x := strings.Join(mapEach(strings.Fields(w), regexp.QuoteMeta), `[ \t-]*`)
		if listLatin(w) {
			x = `\b` + x + `(?:es|s)?\b`
			lat = append(lat, x)
		}
		alts = append(alts, x)
	}
	// "no daily or weekly rent" names two of the words with their end said
	// once (review 1184f67 B51a-13)
	ends := map[string][]string{}
	var order []string
	for _, w := range words {
		if p := strings.Fields(w); len(p) == 2 && listLatin(w) {
			if ends[p[1]] == nil {
				order = append(order, p[1])
			}
			ends[p[1]] = append(ends[p[1]], regexp.QuoteMeta(p[0]))
		}
	}
	for _, e := range order {
		if len(ends[e]) < 2 {
			continue
		}
		one := `\b(?:` + strings.Join(ends[e], `|`) + `)\b`
		x := one + `(?:` + refuseAnd + one + `)+[ \t-]*` + regexp.QuoteMeta(e) + `(?:es|s)?\b`
		alts, lat = append([]string{x}, alts...), append([]string{x}, lat...)
	}
	return strings.Join(alts, `|`), strings.Join(lat, `|`)
}

// withoutRefused is a text without what its writer refuses of the lists of
// words never listed: "Long-term only. No POGO, no staycation." names two of
// them and offers none. A list after one no ("no POGO, staycation or daily
// rent") is refused to its end; "No POGO, daily rent OK" still offers the
// second. A list holds only what is never listed: "不接日租，只租中国人"
// refuses the first and still chooses the people (review 1184f67 B51a-1).
func (r HouseRules) withoutRefused(text string) string {
	type pat struct {
		re   string
		last bool // the no comes after the words
	}
	var pats []pat
	if all, latin := houseAlts(r.BannedWords); all != "" {
		no := `(?:` + refuseBefore + refuseAny + `|` + refuseLatin + `)(?:` + all + `)`
		if latin != "" {
			no = `(?:` + no + `|` + refuseGap + `(?:` + latin + `))`
		}
		// a list needs its end: what comes after it could be an offer
		pats = append(pats, pat{re: no + `(?:` + refuseAnd + `(?:` + all + `))+(?:` + refuseEnd + `|` + refuseLong + `)`},
			pat{re: no + `(?:` + refuseAnd + `(?:` + all + `))*` + refuseOr + `(?:` + all + `)` + refuseOK},
			pat{re: `(?:` + all + `)(?:` + refuseWith + `(?:` + all + `))+[ \t]*(?:` + refuseAfter + `)`, last: true},
			pat{re: no + `|(?:` + all + `)[ \t]*(?:` + refuseAfter + `)`})
	}
	if all, _ := houseAlts(r.DiscrimWords, r.GenderWords); all != "" {
		pats = append(pats, pat{re: `(?:` + refusePeople + `)(?:` + all + `)`})
	}
	if len(pats) == 0 {
		return text
	}
	res := make([]*regexp.Regexp, len(pats))
	for i, p := range pats {
		var err error
		if res[i], err = regexp.Compile(p.re); err != nil {
			return text
		}
	}
	lines := strings.Split(halfWidth(text), "\n")
	for i, l := range lines {
		for n, re := range res {
			l = cutRefused(re, l, pats[n].last)
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

// cutRefused puts a mark where re finds something refused, so that the
// words on either side do not join. With the no last, the words are not all
// refused when something before them offers the first.
func cutRefused(re *regexp.Regexp, l string, last bool) string {
	var b strings.Builder
	at := 0
	for _, m := range re.FindAllStringIndex(l, -1) {
		if last {
			if refuseMayRe.MatchString(l[:m[0]]) {
				continue
			}
		} else if answers(l[:m[0]], l[m[0]:m[1]], l[m[1]:]) {
			continue
		}
		b.WriteString(l[at:m[0]])
		b.WriteString("\n;\n")
		at = m[1]
	}
	return b.String() + l[at:]
}

func mapEach(l []string, f func(string) string) []string {
	out := make([]string, len(l))
	for i, x := range l {
		out[i] = f(x)
	}
	return out
}

const houseGroups = `[1-9]\d{0,2}(?:\.\d{3}){1,2}\.000|[1-9]\d{0,2}(?: \d{3}){1,2} 000`

var (
	// a day: 2027-01-15, 2027.1.15, 2027 年 1 月 15 日, 15/01/2027
	houseDateRe = regexp.MustCompile(`(?:^|[^\d])(?:19|20)\d{2}\s?[-./年]\s?\d{1,2}\s?[-./月]\s?\d{1,2}(?:\s?日)?(?:$|[^\d])|(?:^|[^\d])\d{1,2}[-./]\d{1,2}[-./](?:19|20)\d{2}(?:$|[^\d])`)
	// the months of a lease: 2027.01-2027.12, 2027-01 至 2027-12
	houseMonthRangeRe = regexp.MustCompile(`(?:^|[^\d])(?:19|20)\d{2}\s?[-./年]\s?(?:0?[1-9]|1[0-2])\s?月?\s?(?:[-~–—至到]|to)\s?(?:19|20)\d{2}\s?[-./年]\s?(?:0?[1-9]|1[0-2])(?:$|[^\d])`)
	// from one round price to another: 25000-30000
	housePriceRangeRe = regexp.MustCompile(`(?:^|[^\d.+-])([1-9]\d{1,6}00)\s?[-~–—]\s?([1-9]\d{1,6}00)(?:$|[^\d-])`)
	// a round sum of seven to nine figures: 1850000 (a phone number starts
	// with 0 or +, or is longer)
	// a round sum of a million and up, its thousands apart by dots (Vietnam,
	// Indonesia) or spaces: 15.000.000, 18 500 000-20 000 000
	houseGroupRe = regexp.MustCompile(`(?:^|[^\d.+()-])(?:` + houseGroups + `)(?:\s?[-~–—]\s?(?:` + houseGroups + `))?(?:$|[^\d(-])`)
	houseSumRe   = regexp.MustCompile(`(?:^|[^\d.+()-])[1-9]\d{3,5}000(?:$|[^\d(-])`)
)

// What comes before a phone number that ends in 000: a word of contact
// ("call 81234000", "电话 8123 4000"), or the start of the number itself
// ("0917 1234000", "+63 917 1234000", "(02) 81234000"); and, before a sum
// only, a word that asks to be reached ("咨询 25000-30000" is a price).
var (
	houseCallRe = regexp.MustCompile(`(?:\b(?:call|text|txt|sms|tel|telephone|phone|mobile|cell|cellphone|hotline|landline|cp|viber|whatsapp|whats app|wechat|weixin|vx|wx|telegram|tg|zalo|kakao|line|qq)` +
		`|电话|手机|座机|号码|热线|致电|拨打|拨|微信|威信|薇信|电报|飞机|扣扣)[ \t]*(?:号码|号|number|no|num|id|us|me|at|is|是|账号)?[ \t]*[:.#=]?[\d\s\-.()+]*$` +
		`|(?:\+[ \t]?\d|(?:^|[^\d])\(?0\d)[\d\s\-.()]*$`)
	houseAskRe = regexp.MustCompile(`(?:\b(?:contact|reach|message|msg|pm)|联系|联络|咨询|找我|打)[ \t]*(?:us|me|at|方式|我|人)?[ \t]*[:.]?[\d\s\-.()+]*$`)
)

// houseContactIn is contactIn over the lines of a home, each on its own: the
// figures at the end of one and the start of the next are no number. Links
// and accounts are read first (an account may be figures: "qq 123456000");
// then days and round prices are left out, but for one that a word of
// contact or the start of a number comes before (review 1184f67 B51a-6).
func houseContactIn(lines ...string) string {
	for _, l := range lines {
		s := halfWidth(l)
		if c := contactIn(s, true); c != "" {
			return c
		}
		// again until nothing more is found: what stands between two days or two
		// prices ("2027-01-15至2028-01-14") is the end of the first and the
		// start of the second (review 1184f67 B51a-7)
		for _, re := range []*regexp.Regexp{houseDateRe, houseMonthRangeRe} {
			for was := ""; was != s; {
				was, s = s, re.ReplaceAllString(s, " ; ")
			}
		}
		s = cutSums(s, housePriceRangeRe, func(before string, m []string) bool {
			lo, _ := strconv.Atoi(m[1])
			hi, _ := strconv.Atoi(m[2])
			return lo < hi && !houseCallRe.MatchString(before)
		})
		for _, re := range []*regexp.Regexp{houseGroupRe, houseSumRe} {
			s = cutSums(s, re, func(before string, _ []string) bool {
				return !houseCallRe.MatchString(before) && !houseAskRe.MatchString(before)
			})
		}
		if c := contactIn(s, false); c != "" {
			return c
		}
	}
	return ""
}

// cutSums puts a mark in place of what re finds and sum says is money,
// given what is written before it: again until nothing more is found.
func cutSums(s string, re *regexp.Regexp, sum func(before string, m []string) bool) string {
	for {
		next := cutSumsOnce(s, re, sum)
		if next == s {
			return s
		}
		s = next
	}
}

func cutSumsOnce(s string, re *regexp.Regexp, sum func(before string, m []string) bool) string {
	var b strings.Builder
	at := 0
	for _, x := range re.FindAllStringSubmatchIndex(s, -1) {
		m := make([]string, len(x)/2)
		for i := range m {
			if x[2*i] >= 0 {
				m[i] = s[x[2*i]:x[2*i+1]]
			}
		}
		// the mark before the figures is part of the match
		first := x[0]
		for first < x[1] && (s[first] < '0' || s[first] > '9') {
			first++
		}
		if !sum(s[:first], m) {
			continue
		}
		b.WriteString(s[at:x[0]])
		b.WriteString(" ; ")
		at = x[1]
	}
	return b.String() + s[at:]
}
