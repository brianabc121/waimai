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
// 押金") says no only where it ends.
const (
	refuseBefore = `(?:不接受|不接待|不允许|不可以|不需要|不收取|不租给|不提供|不接|不做|不收|不租|不可|不能|不要|不用|不|禁止|严禁|谢绝|拒绝|没有|无|免)\s*` +
		`|\b(?:strictly\s+)?(?:no|not|non|never|without)\b[\s-]*(?:(?:for|to|any|an|a)\s+)?`
	refuseAfter = `(?:勿扰|勿来|免谈|除外|谢绝)` +
		`|(?:不接受|不接待|不允许|不可以|不接|不做|不收|不租|不可|不要)(?:\s*$|\s*[。，,.;；!！、）)\n])` +
		`|(?:(?:is|are)\s+)?(?:strictly\s+)?(?:not\s+(?:allowed|accepted|welcome|permitted)|prohibited)\b`
	refuseAnd = `\s*(?:[、/,，]|和|或者?|及|与|跟|\bor\b|\band\b|\bnor\b)\s*(?:\bor\b\s*|\bnor\b\s*|\bno\b\s*)?`
	refuseEnd = `(?:\s*$|\s*[。.;；!！）)\n]|\s*(?:勿扰|免谈|谢绝|please\b|pls\b))`
)

// withoutRefused is a text without what its writer refuses of the lists of
// words never listed: "Long-term only. No POGO, no staycation." names two of
// them and offers none. A list after one no ("no POGO, staycation or daily
// rent") is refused to its end; "No POGO, daily rent OK" still offers the
// second.
func (r HouseRules) withoutRefused(text string) string {
	var words []string
	for _, l := range [][]string{r.BannedWords, r.DiscrimWords, r.GenderWords} {
		for _, w := range l {
			if w = halfWidth(strings.TrimSpace(w)); w != "" {
				words = append(words, w)
			}
		}
	}
	if len(words) == 0 {
		return text
	}
	// the longest first: "no filipinos" before "no filipino"
	slices.SortFunc(words, func(a, b string) int { return len(b) - len(a) })
	alts := make([]string, len(words))
	for i, w := range words {
		alts[i] = strings.Join(mapEach(strings.Fields(w), regexp.QuoteMeta), `[\s-]*`)
		if listLatin(w) {
			alts[i] = `\b` + alts[i] + `(?:es|s)?\b`
		}
	}
	word := `(?:` + strings.Join(alts, `|`) + `)`
	// a list needs its end: what comes after it could be an offer
	list, err := regexp.Compile(`(?:` + refuseBefore + `)` + word + `(?:` + refuseAnd + word + `)+` + refuseEnd)
	if err != nil {
		return text
	}
	one, err := regexp.Compile(`(?:` + refuseBefore + `)` + word + `|` + word + `\s*(?:` + refuseAfter + `)`)
	if err != nil {
		return text
	}
	// a mark in its place, so that the words on either side do not join
	return one.ReplaceAllString(list.ReplaceAllString(halfWidth(text), "\n;\n"), "\n;\n")
}

func mapEach(l []string, f func(string) string) []string {
	out := make([]string, len(l))
	for i, x := range l {
		out[i] = f(x)
	}
	return out
}

var (
	// a day: 2027-01-15, 2027.1.15, 2027 年 1 月 15 日, 15/01/2027
	houseDateRe = regexp.MustCompile(`(?:^|[^\d])(?:19|20)\d{2}\s?[-./年]\s?\d{1,2}\s?[-./月]\s?\d{1,2}(?:\s?日)?(?:$|[^\d])|(?:^|[^\d])\d{1,2}[-./]\d{1,2}[-./](?:19|20)\d{2}(?:$|[^\d])`)
	// from one round price to another: 25000-30000
	housePriceRangeRe = regexp.MustCompile(`(?:^|[^\d.+-])([1-9]\d{1,6}00)\s?[-~–—]\s?([1-9]\d{1,6}00)(?:$|[^\d-])`)
	// a round sum of seven to nine figures: 1850000 (a phone number starts
	// with 0 or +, or is longer)
	houseSumRe = regexp.MustCompile(`(?:^|[^\d.+()-])[1-9]\d{3,5}000(?:$|[^\d(-])`)
)

// houseContactIn is contactIn over the lines of a home, each on its own: the
// figures at the end of one and the start of the next are no number. Days
// and round prices are left out first.
func houseContactIn(lines ...string) string {
	for _, l := range lines {
		s := halfWidth(l)
		s = houseDateRe.ReplaceAllString(s, " ; ")
		s = housePriceRangeRe.ReplaceAllStringFunc(s, func(m string) string {
			x := housePriceRangeRe.FindStringSubmatch(m)
			lo, _ := strconv.Atoi(x[1])
			hi, _ := strconv.Atoi(x[2])
			if lo >= hi {
				return m
			}
			return " ; "
		})
		s = houseSumRe.ReplaceAllString(s, " ; ")
		if c := contactIn(s, false); c != "" {
			return c
		}
	}
	return ""
}
