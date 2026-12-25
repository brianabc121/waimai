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

func (o *Overlay) empty() bool {
	return o == nil || (len(o.Words) == 0 && len(o.Entries) == 0 && len(o.Paused) == 0)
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
	var tips []Tip
	if f := tipFiles[side]; f != nil {
		for _, t := range f.Tips {
			if !o.Paused[t.ID] {
				tips = append(tips, t)
			}
		}
	}
	if tips == nil {
		tips = []Tip{}
	}
	// the texts the files' entries name are the same: only the platform's
	// entries are added, and they name none (their words are their own)
	var base Served
	if err := json.Unmarshal(b, &base); err != nil {
		return nil, "", fmt.Errorf("help: served %s: %w", side, err)
	}
	out, err := json.Marshal(Served{Side: side, Version: v, Entries: es, Tips: tips, Holidays: holidays, Texts: base.Texts})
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
