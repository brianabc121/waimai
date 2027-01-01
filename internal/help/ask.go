package help

import (
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// What the server needs to ask a model about a question (docs/HELPER_DESIGN.md
// §10.1): an entry's words in a language, and its own pick of the entries
// that may answer, besides the browser's (web/src/help/search.ts), so that a
// question the browser's search missed can still find its entry.

// EntryOf is a side's entry of the files by its id (EntryIn has the
// platform's own too).
func EntryOf(side, id string) *Entry { return EntryIn(nil, side, id) }

// In is a text in a language: Traditional Chinese reads the Chinese when it
// has none of its own, any other language the English (as the browser's
// txt); a key's text is texts.json's, and the texts it names are filled in.
func In(t Text, lang string) string {
	if k := t.Key(); k != "" {
		return fillIn(pick(texts[k], lang), lang)
	}
	return fillIn(pick(t, lang), lang)
}

// named is an app's text by its key in a language.
func named(key, lang string) string {
	if t, ok := texts[key]; ok {
		return pick(t, lang)
	}
	return key
}

func pick(t Text, lang string) string {
	if t == nil {
		return ""
	}
	if s := t[lang]; s != "" {
		return s
	}
	if lang == "zh-Hant" && t["zh"] != "" {
		return t["zh"]
	}
	if s := t["en"]; s != "" {
		return s
	}
	return t["zh"]
}

func fillIn(s, lang string) string {
	if !strings.Contains(s, "{@") {
		return s
	}
	return refRe.ReplaceAllStringFunc(s, func(m string) string {
		ks := strings.Split(m[2:len(m)-1], ">")
		if len(ks) > 1 {
			parts := make([]string, len(ks))
			for i, k := range ks {
				parts[i] = named(k, lang)
			}
			return strings.Join(parts, " › ")
		}
		return "「" + named(ks[0], lang) + "」"
	})
}

// TitleOf is an entry's title in a language.
func TitleOf(e *Entry, lang string) string {
	if e.Label != "" {
		return named(e.Label, lang)
	}
	return In(e.Title, lang)
}

// WhereOf is where an entry is by the side menu: 商品 › 商品管理.
func WhereOf(e *Entry, lang string) string {
	var out []string
	for _, k := range e.Nav {
		if n := named(k, lang); len(out) == 0 || out[len(out)-1] != n {
			out = append(out, n)
		}
	}
	return strings.Join(out, " › ")
}

// AboutOf says in a line what an entry does: its answer, or its steps, and
// its small print; at most max characters.
func AboutOf(e *Entry, lang string, max int) string {
	var parts []string
	if s := In(e.Say, lang); s != "" {
		parts = append(parts, s)
	}
	for _, st := range e.Steps {
		x := In(st.Text, lang)
		b := ""
		if st.Label != "" {
			b = "「" + named(st.Label, lang) + "」"
		}
		switch {
		case x == "" && b != "":
			x = b
		case b != "":
			x = strings.ReplaceAll(x, "{b}", b)
		}
		if x != "" {
			parts = append(parts, x)
		}
	}
	if s := In(e.Note, lang); s != "" {
		parts = append(parts, s)
	}
	s := strings.Join(parts, " / ")
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max-1]) + "…"
	}
	return s
}

// ---- the server's own pick ----

// Plain is a text as Find compares it: NFKC, lower case, marks and signs as
// spaces.
func Plain(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	}), " ")
}

// wide: a script written without spaces between words (Chinese, Japanese,
// Thai, Burmese, Khmer), compared by pairs of characters.
func wide(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Myanmar, unicode.Khmer)
}

// grams are the pieces Find compares: the words of a spaced script (and of
// a long word its first five letters, so that "refunds" meets "refund"),
// the pairs of characters of the others.
// phraseGrams are the grams of one of the catalog's words or titles, kept:
// a question looks at every one of them in every language, and the night's
// learning tries thousands of questions (ZS68). Only what the catalog and
// the platform say is kept, never a question; the map is not to be changed.
func phraseGrams(s string) map[string]bool {
	if g, ok := gramsOf.Load(s); ok {
		return g.(map[string]bool)
	}
	g := grams(Plain(s))
	gramsOf.Store(s, g)
	return g
}

var gramsOf sync.Map

func grams(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		rs := []rune(w)
		var run []rune
		flush := func() {
			switch len(run) {
			case 0:
			case 1:
				out[string(run)] = true
			default:
				for i := 0; i+1 < len(run); i++ {
					out[string(run[i:i+2])] = true
				}
			}
			run = run[:0]
		}
		var word []rune
		flushWord := func() {
			if len(word) == 0 {
				return
			}
			out[string(word)] = true
			if len(word) > 5 {
				out[string(word[:5])] = true
			}
			word = word[:0]
		}
		for _, r := range rs {
			if wide(r) {
				flushWord()
				run = append(run, r)
			} else {
				flush()
				word = append(word, r)
			}
		}
		flush()
		flushWord()
	}
	return out
}

// little words of a question that say nothing of what is asked
var little = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`怎么 怎样 如何 哪里 在哪 哪儿 什么 为什么 可以 能不能 不能 我的 我们 你们 一下 这个 那个 的话 是不是 吗 呢 了 的 我 要 想
		how do i can to the a an my is it where what why in on of for and or me we`) {
		little[w] = true
	}
	for _, w := range []string{"怎么", "怎样", "如何", "哪里", "在哪", "什么", "为什", "可以", "能不", "不能", "我的", "一下", "这个", "那个", "的话", "是不"} {
		little[w] = true
	}
}

// Found is an entry Find picked, and how well it fits.
type Found struct {
	E     *Entry
	Score float64
}

// Find is the entries of a side that may answer q, best first, at most max:
// how many of the pieces of something the entry is called (its title or one
// of its words, in any language) the question has, and how much of the
// question that says; the person's language first, and the entries often
// asked on the page they are on.
func Find(side, q, lang, page string, max int) []Found { return FindIn(nil, side, q, lang, page, max) }

// FindIn is Find with what the platform added (its words, its own entries).
func FindIn(o *Overlay, side, q, lang, page string, max int) []Found {
	entries, err := EntriesIn(o, side)
	if err != nil {
		return nil
	}
	qg := grams(Plain(q))
	for g := range qg {
		if little[g] {
			delete(qg, g)
		}
	}
	if len(qg) == 0 {
		return nil
	}
	var out []Found
	for i := range entries {
		e := &entries[i]
		best := 0.0
		try := func(phrase string, mine bool) {
			pg := phraseGrams(phrase)
			if len(pg) == 0 {
				return
			}
			got := 0
			for g := range pg {
				if qg[g] {
					got++
				}
			}
			if got == 0 {
				return
			}
			f := 0.7*float64(got)/float64(len(pg)) + 0.3*float64(got)/float64(len(qg))
			if !mine {
				f *= 0.92
			}
			if f > best {
				best = f
			}
		}
		var title Text
		if e.Label != "" {
			title = texts[e.Label]
		} else if e.Title.Key() != "" {
			title = texts[e.Title.Key()]
		} else {
			title = e.Title
		}
		for l, x := range title {
			try(x, l == lang)
		}
		for l, ws := range e.Words {
			for _, w := range ws {
				try(w, l == lang)
			}
		}
		if best < 0.3 {
			continue
		}
		if page != "" {
			for _, r := range e.On {
				if r == page || routeRe(r).MatchString(page) {
					best += 0.08
					break
				}
			}
		}
		out = append(out, Found{E: e, Score: best})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if o != nil {
		ordered(out, q, o.Order[side])
	}
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// PageOf is the title of the page entry a route is, in a language: what
// 「订单详情」 the person asked on, for whoever reads the question later; ""
// when no page entry is it. A page entry is at its page, or at its route
// ("/o/:token"): the one just so, before one it only fits (/homes/:code is
// no /homes/:tab?).
func PageOf(side, path, lang string) string {
	s, err := Catalog(side)
	if err != nil || path == "" {
		return ""
	}
	var best *Entry
	for i := range s.Entries {
		e := &s.Entries[i]
		if e.Kind != "page" {
			continue
		}
		if e.Page == path || e.Route == path {
			return TitleOf(e, lang)
		}
		if best == nil && e.Route != "" && routeRe(e.Route).MatchString(path) {
			best = e
		}
	}
	if best != nil {
		return TitleOf(best, lang)
	}
	return ""
}

// pageWords are the words with a digit in the catalogs' pages (/admin/i18n).
var pageWords = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	for _, side := range Sides {
		s, err := Catalog(side)
		if err != nil {
			continue
		}
		for _, e := range s.Entries {
			for _, p := range strings.Split(e.Page, "/") {
				if strings.ContainsAny(p, "0123456789") {
					out[p] = true
				}
			}
		}
	}
	return out
})

// PageWord: a word with a digit that is a page's own, and no secret of a
// link (review 1184f67 B57a-11).
func PageWord(w string) bool { return pageWords()[w] }

// pieces are a question's grams without its little words.
func pieces(s string) map[string]bool {
	g := grams(Plain(s))
	for k := range g {
		if little[k] {
			delete(g, k)
		}
	}
	return g
}

// Similar is how alike two questions are, from 0 to 1: how many of their
// pieces they have in common, of the pieces of both (Dice; the platform's
// "没找到的问题" puts the alike together).
func Similar(a, b string) float64 {
	ag, bg := pieces(a), pieces(b)
	both := 0
	for g := range ag {
		if bg[g] {
			both++
		}
	}
	return dice(both, len(ag), len(bg))
}

func dice(both, a, b int) float64 {
	if a == 0 || b == 0 {
		return 0
	}
	return 2 * float64(both) / float64(a+b)
}

// Alike puts questions together as they come: each joins the first group
// whose first question says the same (Norm) or is Similar enough, or begins
// one. Asked one by one against every group's first, three thousand
// questions were four and a half million comparisons (review bea0966
// B57b-5): here a question looks only at the groups it shares a piece with.
type Alike struct {
	enough float64
	same   map[string]int   // by Norm, the first group whose first says so
	with   map[string][]int // by piece, the groups whose first has it
	size   []int            // how many pieces a group's first has
}

// NewAlike: enough is the least Similar of two in one group.
func NewAlike(enough float64) *Alike {
	return &Alike{enough: enough, same: map[string]int{}, with: map[string][]int{}}
}

// Of is the group a question is in, from 0; one more than any before when it
// begins a group.
func (a *Alike) Of(q string) int {
	if g := a.Find(q); g >= 0 {
		return g
	}
	n, ps := Norm(q), pieces(q)
	g := len(a.size)
	a.same[n] = g
	a.size = append(a.size, len(ps))
	for p := range ps {
		a.with[p] = append(a.with[p], g)
	}
	return g
}

// Find is the group a question is in, -1 when it is like none of them (and
// begins no group).
func (a *Alike) Find(q string) int {
	n, ps := Norm(q), pieces(q)
	best := -1
	if g, ok := a.same[n]; ok {
		best = g
	}
	both := map[int]int{}
	for p := range ps {
		for _, g := range a.with[p] {
			both[g]++
		}
	}
	for g, k := range both {
		if (best < 0 || g < best) && dice(k, len(ps), a.size[g]) >= a.enough {
			best = g
		}
	}
	return best
}

// IsStoreKind: one of the kinds of store an entry may be for.
func IsStoreKind(k string) bool { return slices.Contains(storeKinds, k) }

// StoreKinds are the kinds of store an entry may be for.
func StoreKinds() []string { return slices.Clone(storeKinds) }
