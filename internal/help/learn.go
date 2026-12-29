package help

import "sort"

// How the helper learns from people (docs/HELPER_GROW_DESIGN.md): the parts
// that need no database. The first batch only keeps the signals and counts
// them for the platform's page; the nights that learn from them come later.

// Strengths of a signal that a question meant an entry (ZS56).
const (
	// Against: said 不是, 👎 不是这个, asked again in other words at once, went to a person
	Against = -1
	// Weak: found it on their own after nothing was found, and was not asked
	// (or did not answer); typed and pressed it but did not walk there.
	// Three of them are one person, and they never teach alone.
	Weak = 1
	// Mid: pressed it and walked there to its end; pressed it, no 👎, and
	// asked nothing more for ten minutes
	Mid = 2
	// Strong: 是 to "刚才问的是这个吗？"; the platform's support said so;
	// picked it from 你想做哪个？ and walked there; walked there and 👍
	Strong = 3
)

// Signal is one person's sign that what they asked meant an entry.
type Signal struct {
	Who      string
	Entry    string
	Strength int
}

// Taught is how many people an entry has from the signals of one question
// (or a group of alike ones): People counts the strong and the mid ones, a
// third of the weak, less the against.
type Taught struct {
	Entry   string `json:"entry"`
	People  int    `json:"people"`
	Strong  int    `json:"strong"`
	Mid     int    `json:"mid"`
	Weak    int    `json:"weak"`
	Against int    `json:"against"`
}

// Tally counts each person once an entry: by their strongest sign, unless
// they also said it was not (宁可少学: their no wins). Entries the most
// people taught come first; none with nothing but against.
func Tally(ss []Signal) []Taught {
	type key struct{ who, entry string }
	best := map[key]int{}
	var order []key
	for _, s := range ss {
		if s.Who == "" || s.Entry == "" || s.Strength == 0 {
			continue
		}
		k := key{s.Who, s.Entry}
		was, ok := best[k]
		switch {
		case !ok:
			order = append(order, k)
			best[k] = s.Strength
		case was == Against:
		case s.Strength == Against || s.Strength > was:
			best[k] = s.Strength
		}
	}
	by := map[string]*Taught{}
	var entries []string
	for _, k := range order {
		t := by[k.entry]
		if t == nil {
			t = &Taught{Entry: k.entry}
			by[k.entry] = t
			entries = append(entries, k.entry)
		}
		switch best[k] {
		case Strong:
			t.Strong++
		case Mid:
			t.Mid++
		case Weak:
			t.Weak++
		case Against:
			t.Against++
		}
	}
	out := []Taught{}
	for _, e := range entries {
		t := by[e]
		t.People = max(0, t.Strong+t.Mid+t.Weak/3-t.Against)
		if t.Strong+t.Mid+t.Weak > 0 {
			out = append(out, *t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].People != out[j].People {
			return out[i].People > out[j].People
		}
		if out[i].Strong != out[j].Strong {
			return out[i].Strong > out[j].Strong
		}
		return out[i].Entry < out[j].Entry
	})
	return out
}

// Walk ends (ZS52) and the answers to "刚才问的是这个吗？" (ZS53) and to 👎
// (ZS54), as they are kept.
var (
	WalkCame  = []string{"ask", "pick", "tip", "other"}
	WalkEnded = []string{"done", "left", "esc", "timeout", "missing"}
	TaughtAs  = []string{"yes", "no", "seen"}
	WrongAs   = []string{"not_this", "no_button", "unclear", "other"}
)

const maxAnchor = 60

// AnchorOK: a place of a step as data-help names it (set-save, ord-card).
func AnchorOK(s string) bool {
	if s == "" || len(s) > maxAnchor {
		return false
	}
	for i, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || i > 0 && (r == '-' || r == '_' || r == '.')
		if !ok {
			return false
		}
	}
	return true
}
