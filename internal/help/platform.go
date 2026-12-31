package help

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// What the platform adds in its back office (docs/HELPER_DESIGN.md §11.4,
// ZS28, §12.9 ZS47): its words for the entries of the catalog, its own
// answers and "没有", and the tips it paused. The app reads them from the
// database (internal/app/helper_admin.go) and serves a side's catalog with
// them, and the server's own pick of candidates (Find) knows them too. The
// files stay as they are: make help-check checks the files only, and the
// platform cannot change a page or a step (those go with the code).
type Overlay struct {
	// Version changes with every change the platform makes
	Version string
	// Words: side → entry → language → the platform's words
	Words map[string]map[string]map[string][]string
	// Entries: side → the platform's answers (faq) and "没有" (none), whose
	// ids are PlatformID's
	Entries map[string][]Entry
	// Paused: the tips not said now (ZS47, or by hand)
	Paused map[string]bool
	// Tips: side → the platform's own tips (§12.9), ids PlatformTipID's,
	// their texts in Texts
	Tips map[string][]Tip
	// Holidays: the holidays as served when the platform changed any: the
	// files' it did not turn off, with its countries, then its own (ids
	// h.pf.<n>); nil: the files' as they are
	Holidays []Holiday
	// Texts: what the platform's tips and holidays say, by the keys they name
	// (fh.tip.pf.<n>, fh.hol.pf.<n>), in the languages written
	Texts map[string]Text
	// Order: side → what people pick first for a phrase (docs/HELPER_GROW_DESIGN.md ZS58)
	Order map[string][]Order
	// Trials: side → the answers the night wrote, in trial (ZS74): not
	// served, the server gives them to half the people who ask like them;
	// Wishes: side → what people look for that is not here (ZS63), for the
	// server to say it noted it. Neither changes what is served.
	Trials map[string][]Trial
	Wishes map[string][]Wish

	mu     sync.Mutex
	merged map[string][]Entry
	served map[string][]byte
}

// PlatformID is the id of the platform's own entry n on a side: m.pf.12
// (the files' ids are words: m.p.menu is a page).
func PlatformID(side string, n int64) string { return prefix[side] + "pf." + strconv.FormatInt(n, 10) }

// PlatformN is the number of a platform's own entry by its id, 0 when it is
// not one.
func PlatformN(side, id string) int64 {
	s, ok := strings.CutPrefix(id, prefix[side]+"pf.")
	if !ok {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// PlatformTipID is the id of the platform's own tip n on a side: t.m.pf.3;
// PlatformTipKey the key of what it says.
func PlatformTipID(side string, n int64) string {
	return "t." + prefix[side] + "pf." + strconv.FormatInt(n, 10)
}
func PlatformTipKey(n int64) string { return "fh.tip.pf." + strconv.FormatInt(n, 10) }

// PlatformTipN is the number of a platform's own tip by its id and its side,
// 0 when it is not one.
func PlatformTipN(id string) (string, int64) {
	for _, side := range Sides {
		if s, ok := strings.CutPrefix(id, "t."+prefix[side]+"pf."); ok {
			if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
				return side, n
			}
		}
	}
	return "", 0
}

// PlatformHolidayID, PlatformHolidayKey: the platform's own holiday n.
func PlatformHolidayID(n int64) string  { return "h.pf." + strconv.FormatInt(n, 10) }
func PlatformHolidayKey(n int64) string { return "fh.hol.pf." + strconv.FormatInt(n, 10) }

func (o *Overlay) empty() bool {
	return o == nil || (len(o.Words) == 0 && len(o.Entries) == 0 && len(o.Paused) == 0 && len(o.Tips) == 0 && o.Holidays == nil && len(o.Order) == 0)
}

// EntriesIn is a side's entries as served with what the platform added: its
// words in the entries they are for, then its own entries.
func EntriesIn(o *Overlay, side string) ([]Entry, error) {
	s, err := Catalog(side)
	if err != nil {
		return nil, err
	}
	if o.empty() {
		return s.Entries, nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if m, ok := o.merged[side]; ok {
		return m, nil
	}
	words := o.Words[side]
	out := make([]Entry, 0, len(s.Entries)+len(o.Entries[side]))
	for _, e := range s.Entries {
		if add := words[e.ID]; len(add) > 0 {
			ws := make(map[string][]string, len(e.Words)+len(add))
			for l, x := range e.Words {
				ws[l] = append([]string(nil), x...)
			}
			for l, x := range add {
				for _, w := range x {
					if !containsNorm(ws[l], w) {
						ws[l] = append(ws[l], w)
					}
				}
			}
			e.Words = ws
		}
		out = append(out, e)
	}
	out = append(out, o.Entries[side]...)
	if o.merged == nil {
		o.merged = map[string][]Entry{}
	}
	o.merged[side] = out
	return out, nil
}

func containsNorm(ws []string, w string) bool {
	n := Norm(w)
	for _, x := range ws {
		if Norm(x) == n {
			return true
		}
	}
	return false
}

// EntryIn is a side's entry by its id, the platform's own ones too.
func EntryIn(o *Overlay, side, id string) *Entry {
	es, err := EntriesIn(o, side)
	if err != nil {
		return nil
	}
	for i := range es {
		if es[i].ID == id {
			return &es[i]
		}
	}
	return nil
}

// JSONFor is JSONWith for a page in one language: of the texts of the app the
// catalog names, that language's; the English, which stands in for one not
// there; and the Chinese, which the owners search in whatever language the
// page is in. All twelve are four fifths of the catalog, and a page shows one
// (docs/MERCHANT_PERF_DESIGN.md SD6). What people call things (words) stays in
// every language it is written in. "": all of it.
func JSONFor(o *Overlay, side, lang string) ([]byte, string, error) {
	b, v, err := JSONWith(o, side)
	if err != nil || !oneOf[lang] {
		return b, v, err
	}
	key := side + " " + lang
	if k, ok := inLang.Load(key); ok && k.(langCopy).version == v {
		return k.(langCopy).b, v, nil
	}
	var s Served
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, "", fmt.Errorf("help: served %s: %w", side, err)
	}
	for k, t := range s.Texts {
		s.Texts[k] = t.only(lang)
	}
	if b, err = json.Marshal(s); err != nil {
		return nil, "", err
	}
	inLang.Store(key, langCopy{v, b})
	return b, v, nil
}

// the copies JSONFor made, one for each side and language, the newest version's
type langCopy struct {
	version string
	b       []byte
}

var inLang sync.Map

// oneOf: the languages of the app (web/src/langs.ts)
var oneOf = map[string]bool{"zh": true, "en": true, "zh-Hant": true, "th": true, "vi": true, "fr": true, "ar": true, "es": true, "ru": true, "ja": true, "my": true, "km": true}

// only is the text in one language, the English and the Chinese.
func (t Text) only(lang string) Text {
	out := Text{}
	for _, l := range []string{lang, "en", "zh"} {
		if s, ok := t[l]; ok {
			out[l] = s
		}
	}
	if len(out) == 0 {
		return t
	}
	return out
}

// JSONWith is a side's catalog as served with what the platform added, and
// its version: the files' and the platform's.
func JSONWith(o *Overlay, side string) ([]byte, string, error) {
	b, v, err := JSON(side)
	if err != nil || o.empty() {
		return b, v, err
	}
	v = v + "." + o.Version
	o.mu.Lock()
	cached, ok := o.served[side]
	o.mu.Unlock()
	if ok {
		return cached, v, nil
	}
	es, err := EntriesIn(o, side)
	if err != nil {
		return nil, "", err
	}
	tips := []Tip{}
	if f := tipFiles[side]; f != nil {
		for _, t := range f.Tips {
			if !o.Paused[t.ID] {
				tips = append(tips, t)
			}
		}
	}
	for _, t := range o.Tips[side] {
		if !o.Paused[t.ID] {
			tips = append(tips, t)
		}
	}
	hols := holidays
	if o.Holidays != nil {
		hols = o.Holidays
	}
	// the texts the files' entries name are the same: the platform's entries
	// name none (their words are their own); its tips and holidays name
	// theirs
	var base Served
	if err := json.Unmarshal(b, &base); err != nil {
		return nil, "", fmt.Errorf("help: served %s: %w", side, err)
	}
	named := base.Texts
	if len(o.Texts) > 0 {
		named = make(map[string]Text, len(base.Texts)+len(o.Texts))
		for k, t := range base.Texts {
			named[k] = t
		}
		for _, t := range tips {
			if x, ok := o.Texts[t.Text]; ok {
				named[t.Text] = x
			}
		}
		for _, h := range hols {
			if x, ok := o.Texts[h.Text]; ok {
				named[h.Text] = x
			}
		}
	}
	out, err := json.Marshal(Served{Side: side, Version: v, Entries: es, Tips: tips, Holidays: hols, Texts: named, Order: o.Order[side]})
	if err != nil {
		return nil, "", err
	}
	o.mu.Lock()
	if o.served == nil {
		o.served = map[string][]byte{}
	}
	o.served[side] = out
	o.mu.Unlock()
	return out, v, nil
}
