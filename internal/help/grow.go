package help

import (
	"regexp"
	"slices"
	"sort"
)

// What the helper writes and hands on by itself (docs/HELPER_GROW_DESIGN.md
// 第三批): the answers and the "你想做哪个？" it writes for a group of
// questions people later found in a few entries (ZS59), tried on half the
// people who ask like them before everyone sees them (ZS74), and the things
// people look for that the catalog does not have (ZS63). The parts here
// touch no database: the app reads and keeps them (internal/app/helper_answers.go).

// Trial is an answer the night wrote, in trial (ZS74): not served with the
// catalog; the server gives it to half the people who ask like it.
type Trial struct {
	Entry
	// Learned: the helper_learned row it is; Choose: it asks which one
	// (ZS13) rather than answers
	Learned int64
	Choose  bool
}

// Wish is a thing people look for that the catalog does not have (ZS63),
// as its group's phrase.
type Wish struct {
	ID     int64
	Lang   string
	Phrase string
}

// AlikeEnough is how alike two questions of one group are (the platform's
// 没找到的问题 put them together so): a question that alike one of an
// answer's words is one it answers.
const AlikeEnough = 0.5

// asked is what of a question is compared: its core (PhraseOf), and the
// whole of it.
func asked(q string) []string {
	out := []string{Plain(q)}
	if p := PhraseOf(q, nil); p != "" && p != out[0] {
		out = append(out, p)
	}
	return out
}

// alike is how alike a question is to the best of some words.
func alike(q []string, ws ...string) float64 {
	best := 0.0
	for _, w := range ws {
		if w == "" {
			continue
		}
		for _, x := range q {
			if x == "" {
				continue
			}
			if Norm(x) == Norm(w) {
				return 1
			}
			best = max(best, Similar(x, w))
		}
	}
	return best
}

// WordsOf are an entry's words and titles in every language, as compared.
func WordsOf(e *Entry) []string {
	var out []string
	for l, t := range e.Title {
		if l != "key" {
			out = append(out, t)
		}
	}
	for _, ws := range e.Words {
		out = append(out, ws...)
	}
	return out
}

// AlikeOf is how alike a question is to an entry's words and titles.
func AlikeOf(q string, e *Entry) float64 { return alike(asked(q), WordsOf(e)...) }

// TrialFor is the answer in trial a question asks for, nil when none is
// alike enough: the most alike.
func TrialFor(o *Overlay, side, q string) *Trial {
	if o == nil || len(o.Trials[side]) == 0 {
		return nil
	}
	a := asked(q)
	var best *Trial
	top := 0.0
	for i := range o.Trials[side] {
		t := &o.Trials[side][i]
		if s := alike(a, WordsOf(&t.Entry)...); s > top {
			best, top = t, s
		}
	}
	if top+1e-9 < AlikeEnough {
		return nil
	}
	return best
}

// WishFor is the wish a question is alike, nil when none (ZS63: the helper
// says it noted it).
func WishFor(o *Overlay, side, q string) *Wish {
	if o == nil || len(o.Wishes[side]) == 0 {
		return nil
	}
	a := asked(q)
	for i, w := range o.Wishes[side] {
		if alike(a, w.Phrase)+1e-9 >= AlikeEnough {
			return &o.Wishes[side][i]
		}
	}
	return nil
}

// AlikeAny: a question alike enough one of the words.
func AlikeAny(q string, ws ...string) bool { return alike(asked(q), ws...)+1e-9 >= AlikeEnough }

// WithEntry is a copy of what the platform added with one more entry of a
// side (an answer written), to try the test sentences on (ZS68).
func (o *Overlay) WithEntry(side string, e Entry) *Overlay {
	n := o.Within(side, "", "", "", nil)
	es := make(map[string][]Entry, len(n.Entries)+1)
	for s, x := range n.Entries {
		es[s] = x
	}
	es[side] = append(slices.Clone(es[side]), e)
	n.Entries = es
	return n
}

// CardShape is what the answer of a group of questions is (ZS59), by how
// many people later found each entry: the entries a fifth of them or more
// found, the most found first; two to four of them, none found by three in
// five, ask which one ("choose", ZS13); otherwise an "answer" of the first
// three. "" when nobody found anything, or none of it by a fifth of them.
func CardShape(found map[string]float64) (string, []string) {
	total := 0.0
	for _, n := range found {
		if n > 0 {
			total += n
		}
	}
	if total <= 0 {
		return "", nil
	}
	type x struct {
		e string
		n float64
	}
	var xs []x
	for e, n := range found {
		if n > 0 && n/total+1e-9 >= 0.2 {
			xs = append(xs, x{e, n})
		}
	}
	sort.Slice(xs, func(i, j int) bool {
		if xs[i].n != xs[j].n {
			return xs[i].n > xs[j].n
		}
		return xs[i].e < xs[j].e
	})
	if len(xs) == 0 {
		return "", nil // six of them or more, each found by few (review 1184f67 B57c-15)
	}
	kind := "answer"
	if len(xs) >= 2 && len(xs) <= 4 && xs[0].n/total+1e-9 < 0.6 {
		kind = "choose"
	} else if len(xs) > 3 {
		xs = xs[:3]
	}
	out := make([]string, len(xs))
	for i, v := range xs {
		out[i] = v.e
	}
	return kind, out
}

// moneyQ: a question about money, a refund, a compensation or when an
// order arrives (HELPER_DESIGN ZS20): no answer is written for it, only
// words are learned (ZS71).
var moneyQ = regexp.MustCompile(`(?i)退款|退钱|退錢|退费|退費|赔|賠|多少钱|多少錢|几块钱|幾塊錢|送达时间|送達時間|多久到|多久送到|什么时候到|什麼時候到|refund|money back|compensat|how much|when will .* arrive|reembolso|hoàn tiền|คืนเงิน|返金|환불`)

// MoneyQ says whether a question is about money or when an order comes.
func MoneyQ(q string) bool { return moneyQ.MatchString(q) }

// TrialCount is how an answer in trial did (ZS74): the questions it was
// given to (A) and not (B), how many of each found the place (带我去 to its
// end) and how many did badly (👎, 不是这个, taken to a person).
type TrialCount struct {
	A      int `json:"a"`
	B      int `json:"b"`
	AFound int `json:"a_found"`
	BFound int `json:"b_found"`
	ABad   int `json:"a_bad"`
	BBad   int `json:"b_bad"`
	// Round: the first 14 days or the second
	Round int `json:"round"`
}

// Rate is the share of a side's that found the place, 0 of none.
func Rate(n, found int) float64 {
	if n == 0 {
		return 0
	}
	return float64(found) / float64(n)
}

// Verdict is what comes of a trial now (ZS74), "" to go on: two bad ones
// of A take it back ("bad"); after so many of A, found by no fewer than of
// B with at most one bad one it is everyone's ("promote"), found by ten in
// a hundred fewer it goes back ("worse"); when the days are over with fewer
// of A, none bad and at least five found is everyone's, else a second round
// ("again"), and after that back ("few"). A trial that ends with enough of
// A neither better nor ten worse goes back too.
func Verdict(t TrialCount, uses int, over bool) string {
	ra, rb := Rate(t.A, t.AFound), Rate(t.B, t.BFound)
	switch {
	case t.ABad >= 2:
		return "bad"
	case t.A >= uses && ra+1e-9 < rb-0.1:
		return "worse"
	case t.A >= uses && ra+1e-9 >= rb && t.ABad <= 1:
		return "promote"
	case t.A >= uses && over:
		return "worse"
	case over && t.ABad == 0 && t.AFound >= 5:
		return "promote"
	case over && t.Round < 2:
		return "again"
	case over:
		return "few"
	}
	return ""
}
