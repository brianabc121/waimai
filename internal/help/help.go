// Package help holds the 功能助手's catalog (docs/HELPER_DESIGN.md §11): the
// pages, the places on them and the how-tos of each side of the app (the
// customer's pages, the store's back office, the head office, the
// workbench), kept beside the code they describe. The helper answers from
// here only (ZS21): a page, a button, a step that is not in the catalog is
// never offered.
//
// The catalog is plain JSON, one file a side, read into the server once.
// Browsers ask for their side's file (GET /help/catalog) and search it
// themselves; whether an entry is open to the person (a permission, what the
// store sells, the head office) is worked out where the side menu works it
// out, from the same rules (web/src/help/reach.ts).
//
// Nothing here touches money: no price, amount, rate or balance is in the
// catalog (§15, ZS20).
package help

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

//go:embed catalog/*.json texts.json tips/*.json
var files embed.FS

// Sides are the sides of the app that have a helper: four from its first
// batch, and the platform's back office from the fourth (Q4).
var Sides = []string{"customer", "merchant", "hq", "work", "admin"}

// Kinds of entries (§4).
const (
	KPage  = "page"  // a page: 订单列表
	KPlace = "place" // a place on a page: 「标记售罄」
	KHowTo = "howto" // how to do one thing, in 1–6 steps
	KFAQ   = "faq"   // a question answered in a line or two
	KNone  = "none"  // something often asked for that the app has not got
)

var kinds = []string{KPage, KPlace, KHowTo, KFAQ, KNone}

// What a store is, for For.Kinds: the side menu shows the pages of each
// (web/src/views/StaffLayout.vue).
var storeKinds = []string{"goods", "services", "parcel", "home", "classes", "tables", "hire", "nohire"}

// Text is one text: written in the catalog in zh and en (other languages
// may be added, and fall back to English), or the key of a text of the app
// ("hc.m.sold_out" in web/src/help/catalogStrings.ts), which has all twelve
// languages (§10.3). In the file a key is a plain string; it is kept here as
// {"key": …} and served as the string again.
type Text map[string]string

// Key is the text's key, when it is one.
func (t Text) Key() string { return t["key"] }

func (t *Text) UnmarshalJSON(b []byte) error {
	var k string
	if json.Unmarshal(b, &k) == nil {
		// null or "": no text, not a text without a key
		*t = nil
		if k != "" {
			*t = Text{"key": k}
		}
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*t = m
	return nil
}

func (t Text) MarshalJSON() ([]byte, error) {
	if k := t.Key(); k != "" {
		return json.Marshal(k)
	}
	return json.Marshal(map[string]string(t))
}

// Step is one place to light up on "带我去" (§8): the page marks it with
// data-help="<Anchor>". Label is the key of the button's own text in the app
// (web/src/i18n.ts and the files that extend it), so the card names it as
// the screen does in every language (ZS12); {b} in Text stands for it, and a
// step with a label and no text says "点「…」" (fh.s.tap). Wait: the place
// shows up only after something is picked (an order opened); the guide
// waits for it.
type Step struct {
	Anchor string `json:"anchor"`
	Label  string `json:"label,omitempty"`
	Text   Text   `json:"text,omitempty"`
	Wait   bool   `json:"wait,omitempty"`
}

// Who may use it (ZS19): any one of the permissions (web/src/perms.ts), the
// owner only, or a signed-in customer.
type Who struct {
	Perm  []string `json:"perm,omitempty"`
	Owner bool     `json:"owner,omitempty"`
	Login bool     `json:"login,omitempty"`
}

// For: the stores it is for, any one of Kinds ("tables": the store has
// tables; "nohire": not a business that only hires).
type For struct {
	Kinds []string `json:"kinds,omitempty"`
}

// Entry is one entry of the catalog (§11.1).
type Entry struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Label: the key of a text of the app that is the entry's title in every
	// language (a page's name in the side menu); otherwise Title.
	Label string `json:"label,omitempty"`
	Title Text   `json:"title,omitempty"`
	// Words: what people call it, by language (at least three in zh and en)
	Words map[string][]string `json:"words"`
	// Page: where "带我去" goes; Route: the page's route in web/src/router.ts
	// when that has a part to fill (/mall/s/:slug), for the checks
	Page  string            `json:"page,omitempty"`
	Route string            `json:"route,omitempty"`
	Query map[string]string `json:"query,omitempty"`
	Hash  string            `json:"hash,omitempty"`
	// Nav: the keys of the side menu's group and item it is under, for
	// "在哪" and "看看在哪" (ZS16)
	Nav   []string `json:"nav,omitempty"`
	Steps []Step   `json:"steps,omitempty"`
	// Say: the answer of a question (faq) or the "not here" of a none
	Say Text `json:"say,omitempty"`
	Who *Who `json:"who,omitempty"`
	For *For `json:"for,omitempty"`
	// HQ: hq when the head office decides it for its stores (§9)
	HQ string `json:"hq,omitempty"`
	// Member: needs the store membership (商家会员)
	Member bool `json:"member,omitempty"`
	// Note: the small print of a card ("顾客已经下单的不受影响")
	Note    Text     `json:"note,omitempty"`
	Related []string `json:"related,omitempty"`
	// On: the pages it is often asked on, for "本页常被问" before there are
	// numbers (ZS10)
	On []string `json:"on,omitempty"`
	// Own: answered on a store's own site too (ZS33)
	Own bool `json:"own,omitempty"`
	// Feature: the advanced feature (进阶功能) it belongs to, the key of
	// internal/app/features.go: the feature of its page (web/src/features.ts
	// PAGES), or of the part of a basic page it is about; while that is off
	// the helper says "没打开" (docs/MERCHANT_FEATURES_DESIGN.md §9, GJ13)
	Feature string `json:"feature,omitempty"`
}

// Side is one side's catalog file.
type Side struct {
	Side    string  `json:"side"`
	Entries []Entry `json:"entries"`
	// Skip: the side's routes that have no page of their own in the catalog,
	// and why (a sign-in's way back, a preview, a page opened from another)
	Skip map[string]string `json:"skip,omitempty"`
}

// Served is a side's catalog as the browser gets it. Texts: the app's texts
// that its entries name by key (Label, Nav, a step's Label), in every
// language, from texts.json (written by `cd web && node scripts/i18n.mjs
// help`): the helper names a page or a button as the screen does, on any page.
type Served struct {
	Side     string          `json:"side"`
	Version  string          `json:"version"`
	Entries  []Entry         `json:"entries"`
	Tips     []Tip           `json:"tips"`
	Holidays []Holiday       `json:"holidays"`
	Texts    map[string]Text `json:"texts"`
	// Order: what people pick first for a phrase, as learned (docs/HELPER_GROW_DESIGN.md ZS58)
	Order []Order `json:"order,omitempty"`
}

// keysOf are the app's texts an entry names by key.
func keysOf(e *Entry) []string {
	var out []string
	if e.Label != "" {
		out = append(out, e.Label)
	}
	out = append(out, e.Nav...)
	for _, st := range e.Steps {
		if st.Label != "" {
			out = append(out, st.Label)
		}
		if k := st.Text.Key(); k != "" {
			out = append(out, k)
		}
	}
	for _, t := range []Text{e.Title, e.Say, e.Note} {
		if k := t.Key(); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// refRe: a text naming another, {@mx.restore} (a button, in quotes) or
// {@settings>stations} (where it is in the side menu); web/src/help/catalog.ts
// fill() writes them as the screen says them.
var refRe = regexp.MustCompile(`\{@([\w.>-]+)\}`)

// refsOf are the texts a text names.
func refsOf(t Text) []string {
	var out []string
	for _, m := range refRe.FindAllStringSubmatch(t["zh"], -1) {
		out = append(out, strings.Split(m[1], ">")...)
	}
	return out
}

// texts is texts.json.
var texts map[string]Text

var (
	loadOnce sync.Once
	loaded   map[string]*Side
	tipFiles map[string]*TipFile
	holidays []Holiday
	served   map[string][]byte
	versions map[string]string
	loadErr  error
)

func load() {
	loaded, tipFiles, served, versions = map[string]*Side{}, map[string]*TipFile{}, map[string][]byte{}, map[string]string{}
	tb, err := files.ReadFile("texts.json")
	if err == nil {
		err = json.Unmarshal(tb, &texts)
	}
	if err != nil {
		loadErr = fmt.Errorf("help: texts.json: %w", err)
		return
	}
	// the holidays (§12.5 ZS42 4.), the same on every side
	var hf struct {
		Holidays []Holiday `json:"holidays"`
	}
	hb, err := files.ReadFile("tips/holidays.json")
	if err == nil {
		err = json.Unmarshal(hb, &hf)
	}
	if err != nil {
		loadErr = fmt.Errorf("help: tips/holidays.json: %w", err)
		return
	}
	holidays = hf.Holidays
	for _, side := range Sides {
		b, err := files.ReadFile("catalog/" + side + ".json")
		if err != nil {
			loadErr = fmt.Errorf("help: %s: %w", side, err)
			return
		}
		var s Side
		if err := json.Unmarshal(b, &s); err != nil {
			loadErr = fmt.Errorf("help: %s.json: %w", side, err)
			return
		}
		if s.Side != side {
			loadErr = fmt.Errorf("help: %s.json says it is the %q side", side, s.Side)
			return
		}
		// the side's tips (§12.5): none when it has no file
		tf := &TipFile{Side: side, Tips: []Tip{}}
		pb, err := files.ReadFile("tips/" + side + ".json")
		if err == nil {
			if err := json.Unmarshal(pb, tf); err != nil {
				loadErr = fmt.Errorf("help: tips/%s.json: %w", side, err)
				return
			}
			if tf.Side != side {
				loadErr = fmt.Errorf("help: tips/%s.json says it is the %q side", side, tf.Side)
				return
			}
			tipFiles[side] = tf
		}
		named := map[string]Text{}
		var keys []string
		for i := range s.Entries {
			keys = append(keys, keysOf(&s.Entries[i])...)
		}
		for _, h := range holidays {
			keys = append(keys, h.Text)
		}
		for _, k := range append(keys, tipKeys(tf)...) {
			if t, ok := texts[k]; ok {
				named[k] = t
				for _, r := range refsOf(t) {
					if rt, ok := texts[r]; ok {
						named[r] = rt
					}
				}
			}
		}
		h := sha256.New()
		h.Write(b)
		h.Write(pb)
		h.Write(hb)
		nb, _ := json.Marshal(named) // map keys come sorted
		h.Write(nb)
		v := hex.EncodeToString(h.Sum(nil)[:6])
		out, err := json.Marshal(Served{Side: s.Side, Version: v, Entries: s.Entries, Tips: tf.Tips, Holidays: holidays, Texts: named})
		if err != nil {
			loadErr = err
			return
		}
		loaded[side], served[side], versions[side] = &s, out, v
	}
}

// ErrNoSide: the catalog has no such side.
var ErrNoSide = errors.New("help: no side")

// Catalog is a side's catalog, read once.
func Catalog(side string) (*Side, error) {
	loadOnce.Do(load)
	if loadErr != nil {
		return nil, loadErr
	}
	s := loaded[side]
	if s == nil {
		return nil, fmt.Errorf("%w %q", ErrNoSide, side)
	}
	return s, nil
}

// JSON is a side's catalog as served, and its version (for the browser's
// cache).
func JSON(side string) ([]byte, string, error) {
	if _, err := Catalog(side); err != nil {
		return nil, "", err
	}
	return served[side], versions[side], nil
}

// All is every side's catalog, in the order of Sides.
func All() ([]*Side, error) {
	out := []*Side{}
	for _, side := range Sides {
		s, err := Catalog(side)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

var (
	idRe     = regexp.MustCompile(`^[a-z]\.[a-z0-9_]+(\.[a-z0-9_]+)*$`)
	anchorRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)
	keyRe    = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// prefix: an entry's id starts with its side's letter.
var prefix = map[string]string{"customer": "c.", "merchant": "m.", "hq": "h.", "work": "w.", "admin": "a."}

// SideOf is the side a page of the app belongs to.
// shared: pages every back office may send people to (they sit with the
// customer's routes, because one has to sign in there first).
var shared = map[string]bool{"/login/pick": true}

func onSide(path, side string) bool {
	return SideOf(path) == side || side != "customer" && shared[path]
}

func SideOf(path string) string {
	switch {
	case path == "/merchant" || strings.HasPrefix(path, "/merchant/") || path == "/kitchen" ||
		strings.HasPrefix(path, "/ticket/") || strings.HasPrefix(path, "/run-print/"):
		return "merchant"
	case path == "/hq" || strings.HasPrefix(path, "/hq/"):
		return "hq"
	case path == "/work" || strings.HasPrefix(path, "/work/"):
		return "work"
	case path == "/admin" || strings.HasPrefix(path, "/admin/"):
		return "admin"
	}
	return "customer"
}

// Check finds what is wrong with the catalog on its own (§11.3, items 3 and
// 4 without the app's files): every entry well formed, every related entry
// there, at least three words in Chinese and English, and no word that
// leads to two entries that have nothing to do with each other.
func Check() []string {
	sides, err := All()
	if err != nil {
		return []string{err.Error()}
	}
	var bad []string
	add := func(id, f string, a ...any) { bad = append(bad, id+": "+fmt.Sprintf(f, a...)) }
	ids := map[string]*Entry{}
	for _, s := range sides {
		for i := range s.Entries {
			e := &s.Entries[i]
			if ids[e.ID] != nil {
				add(e.ID, "two entries with this id")
			}
			ids[e.ID] = e
		}
	}
	for _, s := range sides {
		for i := range s.Entries {
			e := &s.Entries[i]
			checkEntry(s.Side, e, ids, add)
			for _, k := range keysOf(e) {
				t, ok := texts[k]
				if !ok {
					add(e.ID, "text %s is not in texts.json: run cd web && node scripts/i18n.mjs help", k)
				}
				for _, r := range refsOf(t) {
					if _, ok := texts[r]; !ok {
						add(e.ID, "text %s names %s, which is not in texts.json: run cd web && node scripts/i18n.mjs help", k, r)
					}
				}
			}
		}
		for r, why := range s.Skip {
			if !strings.HasPrefix(r, "/") || strings.TrimSpace(why) == "" {
				add(s.Side, "skip %q needs a route and a reason", r)
			}
		}
	}
	bad = append(bad, sameWords(sides, ids)...)
	checkTips(ids, add)
	checkHolidays(add)
	sort.Strings(bad)
	return bad
}

func checkEntry(side string, e *Entry, ids map[string]*Entry, add func(string, string, ...any)) {
	if !idRe.MatchString(e.ID) || !strings.HasPrefix(e.ID, prefix[side]) {
		add(e.ID, "id must be %s<name>, lower case", prefix[side])
	}
	if strings.HasPrefix(e.ID, prefix[side]+"pf.") {
		add(e.ID, "%spf. is the platform's own entries' (platform.go)", prefix[side])
	}
	if !slices.Contains(kinds, e.Kind) {
		add(e.ID, "kind %q is not one of %v", e.Kind, kinds)
	}
	if e.Label == "" && !full(e.Title) {
		add(e.ID, "a title in zh and en, or a label")
	}
	if e.Title.Key() != "" {
		add(e.ID, "a title that is a text's key is a label")
	}
	if e.Label != "" && (!keyRe.MatchString(e.Label) || len(e.Title) > 0) {
		add(e.ID, "a label is a text's key, and then no title")
	}
	for _, l := range []string{"zh", "en"} {
		if n := len(clean(e.Words[l])); n < 3 {
			add(e.ID, "%d words in %s, at least 3", n, l)
		}
	}
	if e.Page != "" {
		if !strings.HasPrefix(e.Page, "/") || strings.ContainsAny(e.Page, "?#: ") {
			add(e.ID, "page %q: a path, without ?, # or parts to fill (put the route in route)", e.Page)
		} else if !onSide(e.Page, side) {
			add(e.ID, "page %q is not on the %s side", e.Page, side)
		}
	}
	if e.Route != "" && (!strings.HasPrefix(e.Route, "/") || !onSide(e.Route, side)) {
		add(e.ID, "route %q is not on the %s side", e.Route, side)
	}
	switch e.Kind {
	case KPage, KPlace, KHowTo:
		if e.Page == "" && e.Route == "" {
			add(e.ID, "a %s needs page or route", e.Kind)
		}
	case KFAQ, KNone:
		if !full(e.Say) {
			add(e.ID, "a %s says something, in zh and en", e.Kind)
		}
	}
	if e.Kind == KHowTo && (len(e.Steps) == 0 || len(e.Steps) > 6) {
		add(e.ID, "a how-to has 1 to 6 steps, not %d", len(e.Steps))
	}
	if e.Kind == KPlace && len(e.Steps) != 1 {
		add(e.ID, "a place is one step: the place")
	}
	for i, st := range e.Steps {
		if !anchorRe.MatchString(st.Anchor) {
			add(e.ID, "step %d: anchor %q", i+1, st.Anchor)
		}
		if st.Label != "" && !keyRe.MatchString(st.Label) {
			add(e.ID, "step %d: label %q is not a text's key", i+1, st.Label)
		}
		if !full(st.Text) && (st.Label == "" || len(st.Text) > 0) {
			add(e.ID, "step %d says what to do, in zh and en or by a text's key (or names its button by label alone)", i+1)
		}
	}
	if (e.Page == "" && e.Route == "") && len(e.Steps) > 0 {
		add(e.ID, "steps without a page")
	}
	for _, k := range e.Nav {
		if !keyRe.MatchString(k) {
			add(e.ID, "nav %q is not a text's key", k)
		}
	}
	if e.Note != nil && !full(e.Note) {
		add(e.ID, "the note in zh and en")
	}
	if e.For != nil {
		for _, k := range e.For.Kinds {
			if !slices.Contains(storeKinds, k) {
				add(e.ID, "for %q is not one of %v", k, storeKinds)
			}
		}
	}
	if e.HQ != "" && e.HQ != "hq" {
		add(e.ID, "hq is \"hq\" or nothing")
	}
	for _, r := range e.Related {
		if ids[r] == nil || r == e.ID {
			add(e.ID, "related %q is not an entry", r)
		}
	}
	for _, p := range e.On {
		if !strings.HasPrefix(p, "/") || !onSide(p, side) {
			add(e.ID, "on %q is not a page of the %s side", p, side)
		}
	}
	if e.Own && side != "customer" {
		add(e.ID, "own is for the customer's side")
	}
}

// full: a text in zh and en, or a text's key.
func full(t Text) bool {
	if k := t.Key(); k != "" {
		return keyRe.MatchString(k) && len(t) == 1
	}
	return strings.TrimSpace(t["zh"]) != "" && strings.TrimSpace(t["en"]) != ""
}

// Norm is a word as searches compare it: lower case, the spaces trimmed.
func Norm(w string) string { return strings.ToLower(strings.Join(strings.Fields(w), " ")) }

func clean(ws []string) []string {
	out := []string{}
	for _, w := range ws {
		if w = Norm(w); w != "" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// sameWords: one word must not lead to two entries of a side that have
// nothing to do with each other: they are merged, or one names the other in
// related, or they are on the same page (§11.3 item 4).
func sameWords(sides []*Side, ids map[string]*Entry) []string {
	var bad []string
	for _, s := range sides {
		by := map[string][]*Entry{}
		for i := range s.Entries {
			e := &s.Entries[i]
			for l, ws := range e.Words {
				for _, w := range clean(ws) {
					by[l+":"+w] = append(by[l+":"+w], e)
				}
			}
		}
		keys := make([]string, 0, len(by))
		for k := range by {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			es := by[k]
			for i := 0; i < len(es); i++ {
				for j := i + 1; j < len(es); j++ {
					if !near(es[i], es[j]) {
						bad = append(bad, fmt.Sprintf("%s, %s: the same word %q; merge them, name one in the other's related, or say it another way", es[i].ID, es[j].ID, k))
					}
				}
			}
		}
	}
	return bad
}

// near: two entries that may share a word.
func near(a, b *Entry) bool {
	if slices.Contains(a.Related, b.ID) || slices.Contains(b.Related, a.ID) {
		return true
	}
	pa, pb := a.Page+a.Route, b.Page+b.Route
	return pa != "" && pa == pb
}
