// Package newsstyle is the style check of the news desk
// (docs/NEWS_DESK_DESIGN.md §6.3): rules written here, each with its tests,
// and the words the platform's administrators list. Like the Guardian's
// Typerighter it only points: each place is marked on its own, the editor
// changes it or lets it be, nothing is changed for them all at once, and
// nothing here keeps a story from going out.
package newsstyle

import (
	"sort"
	"strings"
	"unicode"
)

// Mark is one place a rule points at in a piece of text; From and To count
// the runes of the text.
type Mark struct {
	From, To int
	// Rule is one of Codes, or "word": a word of the list
	Rule string
	Text string
	// Fix is what to put instead; nil when the rule only says what is wrong
	Fix *string
	// Hint: the word list's reason, or the way a currency was written first
	Hint string
	// Word is the list's word
	Word int64
}

// Word is a word of the list: Suggest is how to write it instead.
type Word struct {
	ID      int64
	Word    string
	Suggest string
	Note    string
}

// Rules is what the check uses: the rules turned off, and the list's words
// in use.
type Rules struct {
	Off   map[string]bool
	Words []Word
}

// Codes are the rules written here, in the order the desk lists them:
// a space between Chinese and Latin letters or digits, a day said as
// "today", a word that shouts, one currency written two ways, "it is said"
// with no one saying it, a word written twice, Latin punctuation in Chinese,
// a sentence too long to read.
var Codes = []string{"space", "date", "bait", "money", "vague", "twice", "punct", "long"}

// LongSentence is the most runes a sentence has before it is too long.
const LongSentence = 80

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }

func isLatin(r rune) bool { return r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) }

func ptr(s string) *string { return &s }

// Check checks a story's pieces of text (the title, the lead, each
// paragraph): a mark list for each, in its order. Most rules look at a piece
// alone; a currency is written one way in all of them.
func Check(texts []string, r Rules) [][]Mark {
	out := make([][]Mark, len(texts))
	for i, s := range texts {
		rs := []rune(s)
		var ms []Mark
		for _, rule := range []struct {
			code string
			find func([]rune) []Mark
		}{{"space", spaces}, {"date", dates}, {"bait", baits}, {"vague", vagues}, {"twice", twice}, {"punct", puncts}, {"long", longs}} {
			if r.Off[rule.code] {
				continue
			}
			for _, m := range rule.find(rs) {
				m.Rule = rule.code
				ms = append(ms, m)
			}
		}
		ms = append(ms, words(rs, r.Words)...)
		out[i] = ms
	}
	if !r.Off["money"] {
		for i, ms := range money(texts) {
			out[i] = append(out[i], ms...)
		}
	}
	for i := range out {
		for j := range out[i] {
			m := &out[i][j]
			m.Text = string([]rune(texts[i])[m.From:m.To])
		}
		sort.SliceStable(out[i], func(a, b int) bool { return out[i][a].From < out[i][b].From })
	}
	return out
}

// spaces: Chinese right next to Latin letters or digits, "官网和App上" →
// "官网和 App 上": the Latin word with the Chinese on its two sides is one
// mark, and two such marks sharing a Chinese character are one,
// "12月23日" → "12 月 23 日".
func spaces(s []rune) []Mark {
	type span struct {
		from, to int
		cut      []int
	} // a space goes after each cut
	var spans []span
	for a := 0; a < len(s); {
		if !isLatin(s[a]) {
			a++
			continue
		}
		b := a
		for b < len(s) && isLatin(s[b]) {
			b++
		}
		x := span{from: a, to: b}
		if a > 0 && isHan(s[a-1]) {
			x.from = a - 1
			x.cut = append(x.cut, a-1)
		}
		if b < len(s) && isHan(s[b]) {
			x.to = b + 1
			x.cut = append(x.cut, b-1)
		}
		if len(x.cut) > 0 {
			if n := len(spans); n > 0 && spans[n-1].to > x.from {
				spans[n-1].to = x.to
				spans[n-1].cut = append(spans[n-1].cut, x.cut...)
			} else {
				spans = append(spans, x)
			}
		}
		a = b
	}
	var out []Mark
	for _, x := range spans {
		var b strings.Builder
		cut := x.cut
		for i := x.from; i < x.to; i++ {
			b.WriteRune(s[i])
			if len(cut) > 0 && i == cut[0] {
				b.WriteRune(' ')
				cut = cut[1:]
			}
		}
		out = append(out, Mark{From: x.from, To: x.to, Fix: ptr(b.String())})
	}
	return out
}

func hasHan(s []rune) bool {
	for _, r := range s {
		if isHan(r) {
			return true
		}
	}
	return false
}

// find is every place one of the words is, the longest first where two
// begin at the same place; a word inside one found before is not again.
func find(s []rune, list []string) []Mark {
	var out []Mark
	for i := 0; i < len(s); {
		hit := ""
		for _, w := range list {
			wr := []rune(w)
			if len(wr) > len([]rune(hit)) && i+len(wr) <= len(s) && string(s[i:i+len(wr)]) == w {
				hit = w
			}
		}
		if hit == "" {
			i++
			continue
		}
		n := len([]rune(hit))
		out = append(out, Mark{From: i, To: i + n})
		i += n
	}
	return out
}

// dates: a day said from when it was written — a reader may read it the
// next day; write the date (12 月 23 日).
var relDays = func() []string {
	l := []string{"今天", "明天", "昨天", "前天", "后天", "今晚", "明晚", "昨晚", "今早", "明早", "本月", "下个月", "上个月", "这个月", "下星期", "上星期"}
	for _, w := range []string{"本周", "这周", "下周", "上周"} {
		l = append(l, w)
		for _, d := range "一二三四五六日天末" {
			l = append(l, w+string(d))
		}
	}
	return l
}()

func dates(s []rune) []Mark {
	var out []Mark
	for _, m := range find(s, relDays) {
		// "三天后天气转晴" is no 后天: 天后, 日后, 周后 and then 天 (review
		// d70f746 B25…-26)
		if string(s[m.From:m.To]) == "后天" && m.From > 0 && strings.ContainsRune("天日周月年", s[m.From-1]) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// baits: the words of a headline that shouts.
var baitWords = []string{"震惊", "速看", "紧急扩散", "转发扩散", "全网疯传", "疯传", "惊呆", "吓尿", "重磅", "必看", "速转", "不看后悔", "炸锅"}

func baits(s []rune) []Mark { return find(s, baitWords) }

// vagues: "it is said" — say who said it.
var vagueWords = []string{"据悉", "据了解", "有消息称", "据称", "据传", "网传", "有网友称", "有人称"}

func vagues(s []rune) []Mark { return find(s, vagueWords) }

// twice: a little word written twice, "的的", "了了"; not "不了了之",
// "受不了了", "是是非非", "的的确确".
func twice(s []rune) []Mark {
	var out []Mark
	for i := 0; i+1 < len(s); i++ {
		c := s[i]
		if c != s[i+1] || !strings.ContainsRune("的了在就也被把将是", c) {
			continue
		}
		next := rune(0)
		if i+2 < len(s) {
			next = s[i+2]
		}
		switch {
		case c == '了' && i > 0 && s[i-1] == '不',
			c == '是' && next == '非',
			c == '的' && next == '确',
			// the end of a word and the beginning of the next: "为了了解",
			// "我的的士" (review d70f746 B25…-24)
			c == '了' && next == '解',
			c == '的' && next == '士':
			continue
		}
		out = append(out, Mark{From: i, To: i + 2, Fix: ptr(string(c))})
		i++
	}
	return out
}

// brackets are the pairs of Latin brackets, each side by its place: marked
// together when Chinese stands by either, or neither is. By itself each,
// "移民局(BI)。" became "移民局（BI)。" (review d70f746 B25…-25).
func brackets(s []rune) map[int]bool {
	out := map[int]bool{}
	var open []int
	at := func(i int) rune {
		if i < 0 || i >= len(s) {
			return 0
		}
		return s[i]
	}
	for i, c := range s {
		switch {
		case c == '(':
			open = append(open, i)
		case c == ')' && len(open) > 0:
			from := open[len(open)-1]
			open = open[:len(open)-1]
			hit := isHan(at(from-1)) || isHan(at(from+1)) || isHan(at(i-1)) || isHan(at(i+1))
			out[from], out[i] = hit, hit
		}
	}
	return out
}

// puncts: Latin punctuation in Chinese, "停电,影响" → "停电，影响".
var fullPunct = map[rune]string{',': "，", ';': "；", ':': "：", '!': "！", '?': "？", '.': "。", '(': "（", ')': "）"}

func puncts(s []rune) []Mark {
	var out []Mark
	both := brackets(s)
	for i, c := range s {
		full, ok := fullPunct[c]
		if !ok {
			continue
		}
		if hit, ok := both[i]; ok {
			if hit {
				to := i + 1
				if c == ')' && to < len(s) && s[to] == ' ' {
					to++
				}
				out = append(out, Mark{From: i, To: to, Fix: ptr(full)})
			}
			continue
		}
		var prev, next rune
		if i > 0 {
			prev = s[i-1]
		}
		if i+1 < len(s) {
			next = s[i+1]
		}
		hit := false
		switch c {
		case '.':
			// a full stop after Chinese, not a decimal point or an address
			hit = isHan(prev) && (next == 0 || next == ' ' || isHan(next))
		case '(':
			hit = isHan(next) || isHan(prev)
		case ')':
			hit = isHan(prev) || isHan(next)
		default:
			hit = isHan(prev) || isHan(next) && !unicode.IsDigit(prev)
		}
		if !hit {
			continue
		}
		to := i + 1
		if c != '(' && next == ' ' {
			to++ // ", " goes as one: the full-width one has its own room
		}
		out = append(out, Mark{From: i, To: to, Fix: ptr(full)})
	}
	return out
}

// longs: a Chinese sentence of more than LongSentence runes: say it in two.
func longs(s []rune) []Mark {
	var out []Mark
	start := 0
	for i := 0; i <= len(s); i++ {
		if i < len(s) && !strings.ContainsRune("。！？!?；;\n", s[i]) {
			continue
		}
		from := start
		for from < i && unicode.IsSpace(s[from]) {
			from++
		}
		if i-from > LongSentence && hasHan(s[from:i]) {
			out = append(out, Mark{From: from, To: i})
		}
		start = i + 1
	}
	return out
}

// money: one currency written two ways in a story (₱ and 比索); the way it
// was written first is the one, the others are marked.
var currencies = [][]string{
	{"₱", "PHP", "Php", "比索", "披索"},
	{"US$", "USD", "美元", "美金"},
}

func money(texts []string) [][]Mark {
	out := make([][]Mark, len(texts))
	for _, forms := range currencies {
		first := ""
		for i, t := range texts {
			s := []rune(t)
			for _, m := range find(s, forms) {
				form := string(s[m.From:m.To])
				// PHP inside a longer Latin word is not the peso
				if isLatin([]rune(form)[0]) && (m.From > 0 && isLatin(s[m.From-1]) || m.To < len(s) && unicode.IsLetter(s[m.To]) && s[m.To] < 128) {
					continue
				}
				if first == "" {
					first = form
					continue
				}
				if form != first {
					out[i] = append(out[i], Mark{From: m.From, To: m.To, Rule: "money", Hint: first})
				}
			}
		}
	}
	return out
}

// words: the list's words, a Latin one whole and in any case; where the
// suggestion holds the word ("岷伦洛（Binondo）"), the word inside it is
// written right already.
func words(s []rune, list []Word) []Mark {
	var out []Mark
	low := []rune(strings.ToLower(string(s)))
	if len(low) != len(s) {
		low = s
	}
	for _, w := range list {
		wr := []rune(w.Word)
		if len(wr) == 0 || w.Word == w.Suggest {
			continue
		}
		latin := isLatin(wr[0])
		pat := wr
		hay := s
		if latin {
			pat, hay = []rune(strings.ToLower(w.Word)), low
		}
		var good [][2]int
		if sr := []rune(w.Suggest); len(sr) > 0 {
			for i := 0; i+len(sr) <= len(s); i++ {
				if string(s[i:i+len(sr)]) == w.Suggest {
					good = append(good, [2]int{i, i + len(sr)})
				}
			}
		}
		for i := 0; i+len(pat) <= len(hay); i++ {
			if string(hay[i:i+len(pat)]) != string(pat) {
				continue
			}
			to := i + len(pat)
			if latin && (i > 0 && isLatin(s[i-1]) || to < len(s) && isLatin(s[to])) {
				continue
			}
			inside := false
			for _, g := range good {
				inside = inside || i >= g[0] && to <= g[1]
			}
			if inside {
				continue
			}
			m := Mark{From: i, To: to, Rule: "word", Hint: w.Note, Word: w.ID}
			if w.Suggest != "" {
				m.Fix = ptr(w.Suggest)
			}
			out = append(out, m)
			i = to - 1
		}
	}
	return out
}
