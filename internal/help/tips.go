package help

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Tip is one thing the hippo says when a person stops on a page
// (docs/HELPER_DESIGN.md §12.5, ZS41): written here, never made up by a
// model, and the same for everybody; the browser picks one (web/src/help/idle.ts)
// by the page, the conditions and what the person has seen already.
type Tip struct {
	ID string `json:"id"`
	// Page: the page it is said on (a route of web/src/router.ts, with its
	// parts: /orders/:id); empty: any page of the side
	Page string `json:"page,omitempty"`
	// Kind: todo (something of the person's own not done yet, said first),
	// trick (something of this page not used yet), news (a new feature)
	Kind string `json:"kind"`
	// If: all of these hold; Unless: none of them (TipConditions)
	If     []string `json:"if,omitempty"`
	Unless []string `json:"unless,omitempty"`
	// Text: the key of what it says (fh.tip.*, web/src/help/tipStrings.ts),
	// one or two sentences, at most 40 characters in Chinese; {n} is the
	// count of a todo, {k} the keys of the search (Ctrl K, ⌘K)
	Text string `json:"text"`
	// Go: the catalog entry its 带我去 / 看看在哪 leads to; the tip is said only
	// to someone who may use it (web/src/help/reach.ts)
	Go string `json:"go,omitempty"`
	// At: a place of Go's steps that must be on the page for the tip to be
	// said (an order that can still be changed has 改地址), and where its
	// 看看在哪 starts
	At string `json:"at,omitempty"`
	// From: the day it may be said from (a new feature's day)
	From string `json:"from,omitempty"`
}

// TipFile is one side's file of tips (tips/<side>.json); a side without one
// has none.
type TipFile struct {
	Side string `json:"side"`
	Tips []Tip  `json:"tips"`
}

const (
	TTodo  = "todo"
	TTrick = "trick"
	TNews  = "news"
)

var tipKinds = []string{TTodo, TTrick, TNews}

// TipConditions are what a tip's if and unless may name, and the sides they
// are known on (§12.5: picked from these, never code). The browser knows the
// first ones itself (web/src/help/idle.ts); has: and used: come from the
// server (internal/app/helper_tips.go); todo: from the counts the pages show.
var TipConditions = map[string][]string{
	"desktop":   {"customer", "merchant", "hq", "work"}, // a wide screen and a mouse
	"phone":     {"customer", "merchant", "hq", "work"}, // a narrow screen
	"installed": {"customer", "merchant", "hq", "work"}, // opened from the home screen
	"push":      {"customer"},                           // notifications allowed
	"signed_in": {"customer"},
	// the customer has ordered before
	"has:orders": {"customer"},
	// the store has imported items, from Excel or a photo
	"used:menu_import": {"merchant"},
	// the opening guide has steps left; staff requests wait for this person;
	// this person's checklists have tasks left today
	"todo:guide":      {"merchant"},
	"todo:requests":   {"merchant"},
	"todo:checklists": {"merchant", "work"},
}

// Langs are the languages every tip is in.
var Langs = []string{"zh", "en", "zh-Hant", "ja", "fr", "es", "ru", "vi", "th", "ar", "my", "km"}

var (
	tipIDRe  = regexp.MustCompile(`^t\.[cmhw]\.[a-z0-9_]+(\.[a-z0-9_]+)*$`)
	holeRe   = regexp.MustCompile(`\{([a-z]+)\}`)
	tipHoles = map[string]bool{"n": true, "k": true}
)

// tipKeys are the texts a side's tips name.
func tipKeys(f *TipFile) []string {
	var out []string
	for _, t := range f.Tips {
		out = append(out, t.Text)
	}
	return out
}

// TipsOf is a side's tips.
func TipsOf(side string) ([]Tip, error) {
	if _, err := Catalog(side); err != nil {
		return nil, err
	}
	if f := tipFiles[side]; f != nil {
		return f.Tips, nil
	}
	return nil, nil
}

// IsTip: a tip of some side.
func IsTip(id string) bool {
	if _, err := Catalog(Sides[0]); err != nil {
		return false
	}
	for _, f := range tipFiles {
		for _, t := range f.Tips {
			if t.ID == id {
				return true
			}
		}
	}
	return false
}

// checkTips finds what is wrong with the tips on their own (§11.3 item 7,
// without the router: WebCheck has that).
func checkTips(ids map[string]*Entry, add func(string, string, ...any)) {
	seen := map[string]bool{}
	for _, side := range Sides {
		f := tipFiles[side]
		if f == nil {
			continue
		}
		for _, t := range f.Tips {
			checkTip(side, t, ids, add)
			if seen[t.ID] {
				add(t.ID, "two tips with this id")
			}
			seen[t.ID] = true
		}
	}
}

func checkTip(side string, t Tip, ids map[string]*Entry, add func(string, string, ...any)) {
	if !tipIDRe.MatchString(t.ID) || !strings.HasPrefix(t.ID, "t."+prefix[side]) {
		add(t.ID, "a tip's id is t.%s<name>, lower case", prefix[side])
	}
	if !slices.Contains(tipKinds, t.Kind) {
		add(t.ID, "kind %q is not one of %v", t.Kind, tipKinds)
	}
	if t.Page != "" && (!strings.HasPrefix(t.Page, "/") || !onSide(t.Page, side)) {
		add(t.ID, "page %s is not a page of the %s side", t.Page, side)
	}
	todo := false
	for _, c := range append(slices.Clone(t.If), t.Unless...) {
		sides, ok := TipConditions[c]
		if !ok {
			add(t.ID, "condition %q is not one of the conditions (help.TipConditions)", c)
		} else if !slices.Contains(sides, side) {
			add(t.ID, "condition %q is not known on the %s side", c, side)
		}
	}
	for _, c := range t.If {
		todo = todo || strings.HasPrefix(c, "todo:")
	}
	if t.Kind == TTodo && !todo {
		add(t.ID, "a todo says something the person has not done: it needs an if todo:…")
	}
	if t.Go != "" {
		e := ids[t.Go]
		if e == nil || !strings.HasPrefix(t.Go, prefix[side]) {
			add(t.ID, "go %s is not an entry of the %s side", t.Go, side)
		} else if e.Page == "" {
			add(t.ID, "go %s has no page to take people to", t.Go)
		} else if t.At != "" && !slices.ContainsFunc(e.Steps, func(st Step) bool { return st.Anchor == t.At }) {
			add(t.ID, "at %s is not a place of %s's steps", t.At, t.Go)
		}
	} else if t.At != "" {
		add(t.ID, "at %s needs a go", t.At)
	}
	if t.From != "" {
		if _, err := time.Parse("2006-01-02", t.From); err != nil {
			add(t.ID, "from %q is not a day (2006-01-02)", t.From)
		}
	}
	if !strings.HasPrefix(t.Text, "fh.tip.") || !keyRe.MatchString(t.Text) {
		add(t.ID, "text %q: a tip's text is a key fh.tip.…", t.Text)
		return
	}
	tx, ok := texts[t.Text]
	if !ok {
		add(t.ID, "text %s is not in texts.json: run cd web && node scripts/i18n.mjs help", t.Text)
		return
	}
	holes := func(s string) []string {
		var out []string
		for _, m := range holeRe.FindAllStringSubmatch(s, -1) {
			out = append(out, m[1])
		}
		slices.Sort(out)
		return out
	}
	want := holes(tx["zh"])
	for _, h := range want {
		if !tipHoles[h] {
			add(t.ID, "text %s: {%s} is not filled in (only {n} and {k})", t.Text, h)
		}
		if h == "n" && t.Kind != TTodo {
			add(t.ID, "text %s: only a todo has a count {n}", t.Text)
		}
	}
	for _, l := range Langs {
		s := strings.TrimSpace(tx[l])
		if s == "" {
			add(t.ID, "text %s has no %s", t.Text, l)
			continue
		}
		if got := holes(s); !slices.Equal(got, want) {
			add(t.ID, "text %s in %s has %v, the Chinese %v", t.Text, l, got, want)
		}
	}
	for _, r := range refsOf(tx) {
		if _, ok := texts[r]; !ok {
			add(t.ID, "text %s names %s, which is not in texts.json: run cd web && node scripts/i18n.mjs help", t.Text, r)
		}
	}
	if n := utf8.RuneCountInString(said(tx["zh"])); n > 40 {
		add(t.ID, "text %s says %d characters in Chinese; at most 40 (ZS41)", t.Text, n)
	}
}

// said is a Chinese text as the bubble shows it: {@key} as the button's name
// in quotes, {a>b} as its menu path, {n} a number.
func said(s string) string {
	s = refRe.ReplaceAllStringFunc(s, func(m string) string {
		ks := strings.Split(refRe.FindStringSubmatch(m)[1], ">")
		var names []string
		for _, k := range ks {
			names = append(names, texts[k]["zh"])
		}
		if len(ks) > 1 {
			return strings.Join(names, " › ")
		}
		return "「" + names[0] + "」"
	})
	return strings.NewReplacer("{n}", "3", "{k}", "Ctrl K").Replace(s)
}

// tipPages are the pages the tips are said on, for WebCheck.
func tipPages() map[string][]string {
	out := map[string][]string{}
	for side, f := range tipFiles {
		for _, t := range f.Tips {
			if t.Page != "" {
				out[t.ID] = []string{side, t.Page}
			}
		}
	}
	return out
}
