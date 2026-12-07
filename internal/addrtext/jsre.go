// Package addrtext reads addresses and pasted messages as plain text: the
// unit in an address (docs/ADDRESS_UNIT_DESIGN.md) and a whole pasted
// message (docs/ADDRESS_PASTE_DESIGN.md). Its rules are the ones of the
// address box in the browser (web/src/unitSplit.ts), written again here; the
// two are checked against each other, address by address, on the same test
// sets (unit_test.go). The back end's copy is the one that counts (Q1).
package addrtext

import (
	"strings"
	"time"

	"github.com/dlclark/regexp2"
)

// The rules are JavaScript regular expressions, written here as they are in
// unitSplit.ts and turned into ones regexp2 reads the same way: \d, \s and \b
// as JavaScript has them (ASCII digits, its own spaces, ASCII word edges), $
// the end of the text only, \p{Script=Han} as \p{Han}. Text is matched as
// runes; every index here counts runes.

// jsSpace is what \s matches in JavaScript.
const jsSpace = `\t\n\v\f\r \u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000\ufeff`

// jsBoundary is \b of JavaScript: a word edge by ASCII letters, digits and _.
const jsBoundary = `(?:(?<=[A-Za-z0-9_])(?![A-Za-z0-9_])|(?<![A-Za-z0-9_])(?=[A-Za-z0-9_]))`

// translate turns a JavaScript pattern into one regexp2 reads alike.
func translate(p string) string {
	var b strings.Builder
	rs := []rune(p)
	inClass := false
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		if c == '\\' && i+1 < len(rs) {
			n := rs[i+1]
			switch {
			case n == 'd':
				if inClass {
					b.WriteString("0-9")
				} else {
					b.WriteString("[0-9]")
				}
				i++
				continue
			case n == 'D' && !inClass:
				b.WriteString("[^0-9]")
				i++
				continue
			case n == 's':
				if inClass {
					b.WriteString(jsSpace)
				} else {
					b.WriteString("[" + jsSpace + "]")
				}
				i++
				continue
			case n == 'S' && !inClass:
				b.WriteString("[^" + jsSpace + "]")
				i++
				continue
			case n == 'b' && !inClass:
				b.WriteString(jsBoundary)
				i++
				continue
			case n == 'p' || n == 'P':
				// \p{Script=Han} → \p{Han}
				if i+2 < len(rs) && rs[i+2] == '{' {
					end := i + 3
					for end < len(rs) && rs[end] != '}' {
						end++
					}
					name := string(rs[i+3 : end])
					name = strings.TrimPrefix(strings.TrimPrefix(name, "Script="), "sc=")
					b.WriteString(`\` + string(n) + "{" + name + "}")
					i = end
					continue
				}
			}
			b.WriteRune(c)
			b.WriteRune(n)
			i++
			continue
		}
		if inClass {
			if c == ']' {
				inClass = false
			} else if c == '[' {
				// a [ in a class is the character itself
				b.WriteString(`\[`)
				continue
			} else if c == '-' && i+1 < len(rs) && rs[i+1] == '[' {
				// regexp2 reads "-[" as a class taken away
				b.WriteString(`\-`)
				continue
			}
			b.WriteRune(c)
			continue
		}
		switch c {
		case '[':
			inClass = true
			b.WriteRune(c)
			// "[^" and a "]" right after the opening are the class's own
			if i+1 < len(rs) && rs[i+1] == '^' {
				b.WriteRune('^')
				i++
			}
			if i+1 < len(rs) && rs[i+1] == ']' {
				b.WriteString(`\]`)
				i++
			}
		case '$':
			b.WriteString(`\z`)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// re is a JavaScript regular expression (flags: i for case).
type re struct{ r *regexp2.Regexp }

func js(p, flags string) *re {
	o := regexp2.RegexOptions(0)
	if strings.Contains(flags, "i") {
		o |= regexp2.IgnoreCase
	}
	r := regexp2.MustCompile(translate(p), o)
	// a pasted text is anyone's: an expression that would take long gives up (no match)
	r.MatchTimeout = 250 * time.Millisecond
	return &re{r}
}

// hit is one match: where it is (runes) and what it says.
type hit struct {
	at, end int
	s       string
	groups  []string
	idx     [][2]int
}

func toHit(m *regexp2.Match) hit {
	h := hit{at: m.Index, end: m.Index + m.Length, s: m.String()}
	for _, g := range m.Groups() {
		h.groups = append(h.groups, g.String())
		if len(g.Captures) > 0 {
			h.idx = append(h.idx, [2]int{g.Index, g.Index + g.Length})
		} else {
			h.idx = append(h.idx, [2]int{-1, -1})
		}
	}
	return h
}

// all is matchAll: every match, in order.
func (x *re) all(s []rune) []hit {
	var out []hit
	m, _ := x.r.FindRunesMatch(s)
	for m != nil {
		out = append(out, toHit(m))
		m, _ = x.r.FindNextMatch(m)
	}
	return out
}

// first is match: the first match, or nil.
func (x *re) first(s []rune) *hit {
	m, _ := x.r.FindRunesMatch(s)
	if m == nil {
		return nil
	}
	h := toHit(m)
	return &h
}

// test is RegExp.test.
func (x *re) test(s []rune) bool {
	ok, _ := x.r.MatchRunes(s)
	return ok
}

func (x *re) tests(s string) bool { return x.test([]rune(s)) }

// replace is String.replace with a global expression: each match by what f gives.
func (x *re) replace(s []rune, f func(h hit) string) []rune {
	var out []rune
	k := 0
	for _, h := range x.all(s) {
		out = append(out, s[k:h.at]...)
		out = append(out, []rune(f(h))...)
		k = h.end
	}
	return append(out, s[k:]...)
}

func (x *re) replaceStr(s string, f func(h hit) string) string {
	return string(x.replace([]rune(s), f))
}

// with is a replacement that says the same whatever matched.
func with(t string) func(hit) string { return func(hit) string { return t } }

// Re is a JavaScript regular expression for the other packages (the pasted
// text's rules, internal/app/address_parse_words.go): positions in runes.
type Re struct{ x *re }

// JS compiles a JavaScript expression (flags: i for case); it panics on a bad one.
func JS(p, flags string) Re { return Re{js(p, flags)} }

// Hit is one match: where it is (runes), what it says, and its groups.
type Hit struct {
	At, End int
	S       string
	Groups  []string
}

func outHit(h hit) Hit { return Hit{h.at, h.end, h.s, h.groups} }

// Test says whether s has a match.
func (r Re) Test(s string) bool { return r.x.tests(s) }

// TestR is Test for runes.
func (r Re) TestR(s []rune) bool { return r.x.test(s) }

// First is the first match in s, or nil.
func (r Re) First(s []rune) *Hit {
	h := r.x.first(s)
	if h == nil {
		return nil
	}
	o := outHit(*h)
	return &o
}

// All is every match in s, in order.
func (r Re) All(s []rune) []Hit {
	var out []Hit
	for _, h := range r.x.all(s) {
		out = append(out, outHit(h))
	}
	return out
}

// Replace puts t for every match in s.
func (r Re) Replace(s, t string) string { return r.x.replaceStr(s, with(t)) }

// IsNote says whether t, a part of an address, is said for the rider ("behind
// the gate", "前台", "ฝากรปภ.ด้านหน้า"): the rules of section 16.4.
func IsNote(t string) bool { return isNote(trimR([]rune(t))) }
