package help

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

// The checks of the catalog against the app's own files (§11.3, `make
// help-check`): every page of the router has its entry, every link of the
// side menus too, every place to light up is marked on a page, every text's
// key is a text of the app. web is the web app's folder (web/ of the
// repository).

// Route is one page of the router.
type Route struct {
	Path     string // with its parts' patterns taken out: /news/:id
	Pattern  string // as the router has it: /news/:id(\d+)
	Redirect bool   // a way to another page, nothing to show
	Layout   bool   // the frame of the pages under it (children), no page itself
}

// WebCheck finds what in the catalog does not match the app in web.
func WebCheck(web string) []string {
	sides, err := All()
	if err != nil {
		return []string{err.Error()}
	}
	src := filepath.Join(web, "src")
	router, err := os.ReadFile(filepath.Join(src, "router.ts"))
	if err != nil {
		return []string{err.Error()}
	}
	routes := Routes(string(router))
	keys, err := textKeys(src)
	if err != nil {
		return []string{err.Error()}
	}
	marks, err := helpMarks(src)
	if err != nil {
		return []string{err.Error()}
	}
	var bad []string
	add := func(f string, a ...any) { bad = append(bad, fmt.Sprintf(f, a...)) }

	bySide := map[string]*Side{}
	for _, s := range sides {
		bySide[s.Side] = s
	}
	// 1. every page of the router
	for _, r := range routes {
		side := SideOf(r.Path)
		s := bySide[side]
		if s == nil || r.Redirect || r.Layout {
			continue
		}
		if _, ok := s.Skip[r.Path]; ok {
			continue
		}
		if !hasPage(s, r.Path) {
			add("route %s (%s side): no page entry has it as page or route, and it is not in skip", r.Path, side)
		}
	}
	for _, s := range sides {
		for p := range s.Skip {
			if !slices.ContainsFunc(routes, func(r Route) bool { return r.Path == p }) {
				add("%s skip %s: no such route", s.Side, p)
			}
		}
	}
	known := map[string]bool{}
	for _, r := range routes {
		known[r.Path] = true
	}
	// 2. every link of the side menus
	for file, side := range map[string]string{"views/StaffLayout.vue": "merchant", "views/hq/HqLayout.vue": "hq", "views/admin/AdminLayout.vue": "admin"} {
		b, err := os.ReadFile(filepath.Join(src, file))
		if err != nil {
			add("%s: %v", file, err)
			continue
		}
		for _, p := range menuLinks(string(b)) {
			if !hasPage(bySide[side], p) && !hasPage(bySide[SideOf(p)], p) {
				add("%s: the menu's link %s has no page entry", file, p)
			}
		}
	}
	// 3. the places, the texts' keys, the permissions
	for _, s := range sides {
		for _, e := range s.Entries {
			for i, st := range e.Steps {
				if !marks[st.Anchor] {
					add("%s step %d: no page has data-help=%q", e.ID, i+1, st.Anchor)
				}
				if st.Label != "" && !keys[st.Label] {
					add("%s step %d: label %q is not a text of the app", e.ID, i+1, st.Label)
				}
				if k := st.Text.Key(); k != "" && !keys[k] {
					add("%s step %d: text %q is not a text of the app", e.ID, i+1, k)
				}
			}
			for _, k := range append(slices.Clone(e.Nav), e.Label, e.Say.Key(), e.Note.Key()) {
				if k != "" && !keys[k] {
					add("%s: %q is not a text of the app", e.ID, k)
				}
			}
			if e.Who != nil {
				for _, p := range e.Who.Perm {
					if !slices.Contains(pseudoPerms, p) && !keys["rp.p."+p] {
						add("%s: permission %q is not on the role permissions page (rp.p.%s)", e.ID, p, p)
					}
				}
			}
			if e.Page != "" && !known[e.Page] && !matchesRoute(routes, e.Page) {
				add("%s: page %s is not a page of the router", e.ID, e.Page)
			}
			if e.Route != "" && !known[e.Route] {
				add("%s: route %s is not a route of the router", e.ID, e.Route)
			}
			for _, p := range e.On {
				if !known[p] && !matchesRoute(routes, p) {
					add("%s: on %s is not a page of the router", e.ID, p)
				}
			}
		}
	}
	// 3b. the pages the hippo's tips are said on (§11.3 item 7), and the pages
	// it says nothing on (web/src/help/quiet.ts, ZS40)
	for id, sp := range tipPages() {
		if !known[sp[1]] && !matchesRoute(routes, sp[1]) {
			add("%s: page %s is not a page of the router", id, sp[1])
		}
	}
	if q, err := os.ReadFile(filepath.Join(src, "help", "quiet.ts")); err != nil {
		add("help/quiet.ts: %v", err)
	} else {
		ps := quietRe.FindAllStringSubmatch(string(q), -1)
		if len(ps) == 0 {
			add("help/quiet.ts: no QUIET pages found")
		}
		for _, m := range ps {
			for _, p := range strings.Split(m[1], ",") {
				p = strings.Trim(strings.TrimSpace(p), "'")
				if p != "" && !known[p] {
					add("help/quiet.ts: %s is not a route of the router", p)
				}
			}
		}
	}
	// 3c. the advanced features (docs/MERCHANT_FEATURES_DESIGN.md §9): every
	// entry on a page of a feature (web/src/features.ts PAGES) says that
	// feature, one on a basic page may name the feature of the part it is
	// about, and every feature named is one of the features page (gj.d.<key>)
	if f, err := os.ReadFile(filepath.Join(src, "features.ts")); err != nil {
		add("features.ts: %v", err)
	} else {
		pages := FeaturePages(string(f))
		if len(pages) == 0 {
			add("features.ts: no PAGES found")
		}
		for _, fp := range pages {
			if !known[fp[0]] {
				add("features.ts: %s is not a route of the router", fp[0])
			}
			for _, k := range strings.Split(fp[1], "|") {
				if !keys["gj.d."+k] {
					add("features.ts %s: %q is not a feature of the features page (gj.d.%s)", fp[0], k, k)
				}
			}
		}
		for _, s := range sides {
			for _, e := range s.Entries {
				if s.Side != "merchant" {
					if e.Feature != "" {
						add("%s: feature %q on the %s side, which has no advanced features", e.ID, e.Feature, s.Side)
					}
					continue
				}
				path := e.Page
				if path == "" {
					path = e.Route
				}
				want := PageFeature(pages, path)
				switch {
				case want != "" && e.Feature != want && !slices.Contains(strings.Split(want, "|"), e.Feature):
					// a page two features share ('stored|packs'): the entry says which of them it is about,
					// or the two when it is about the whole page
					add("%s: page %s belongs to the feature %q: say \"feature\": %q", e.ID, path, want, strings.Split(want, "|")[0])
				case e.Feature != "":
					for _, k := range strings.Split(e.Feature, "|") {
						if !keys["gj.d."+k] {
							add("%s: feature %q is not a feature of the features page (gj.d.%s)", e.ID, k, k)
						}
					}
				}
			}
		}
	}
	// 4. the opening guide's tips are how-tos of the merchant side (web/src/guide.ts)
	if g, err := os.ReadFile(filepath.Join(src, "guide.ts")); err != nil {
		add("guide.ts: %v", err)
	} else {
		for _, m := range guideSetRe.FindAllStringSubmatch(string(g), -1) {
			page, id, set := m[1], m[2], m[0]
			var e *Entry
			for i := range bySide["merchant"].Entries {
				if bySide["merchant"].Entries[i].ID == id {
					e = &bySide["merchant"].Entries[i]
				}
			}
			if e == nil || len(e.Steps) == 0 {
				add("guide.ts %s: %s is not a merchant how-to with steps", page, id)
				continue
			}
			from, to := 0, len(e.Steps)
			if f := guideFromRe.FindStringSubmatch(set); f != nil {
				fmt.Sscan(f[1], &from)
			}
			if t := guideToRe.FindStringSubmatch(set); t != nil {
				fmt.Sscan(t[1], &to)
			}
			if from < 0 || from >= to || to > len(e.Steps) {
				add("guide.ts %s: steps %d..%d of %s, which has %d", page, from, to, id, len(e.Steps))
			}
			for _, sy := range guideSayRe.FindAllStringSubmatch(set, -1) {
				if !slices.ContainsFunc(e.Steps, func(st Step) bool { return st.Anchor == sy[1] }) {
					add("guide.ts %s: says something at %s, which is not a step of %s", page, sy[1], id)
				}
				if !keys[sy[2]] {
					add("guide.ts %s: %q is not a text of the app", page, sy[2])
				}
			}
		}
	}
	sort.Strings(bad)
	return bad
}

// featurePagesRe: web/src/features.ts's PAGES, the pages of the features
var (
	featurePagesRe = regexp.MustCompile(`(?s)const PAGES: \[string, string\]\[\] = \[(.*?)\n\]`)
	featurePageRe  = regexp.MustCompile(`\['(/[^']*)', '([a-z_|]+)'\]`)
)

// FeaturePages reads web/src/features.ts's PAGES: [page, feature key].
func FeaturePages(src string) [][2]string {
	m := featurePagesRe.FindStringSubmatch(src)
	if m == nil {
		return nil
	}
	var out [][2]string
	for _, p := range featurePageRe.FindAllStringSubmatch(m[1], -1) {
		out = append(out, [2]string{p[1], p[2]})
	}
	return out
}

// PageFeature is features.ts's pageFeature: the feature of the page path
// (or a page under it), "" for a basic page.
func PageFeature(pages [][2]string, path string) string {
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	for _, p := range pages {
		if path == p[0] || strings.HasPrefix(path, p[0]+"/") {
			return p[1]
		}
	}
	return ""
}

// quietRe: the routes of web/src/help/quiet.ts's QUIET = [ ... ]
var quietRe = regexp.MustCompile(`(?s)export const QUIET = \[(.*?)\]`)

// guideSetRe: a set of web/src/guide.ts's TIPS, { page: 'map', entry: 'm.h.zone_draw', from: 1, say: { 'set-save': 'gt.set.save' } }
var (
	guideSetRe  = regexp.MustCompile(`\{ page: '([^']+)'[^{}]*?entry: '([^']+)'[^{}]*(?:\{[^{}]*\}[^{}]*)?\}`)
	guideFromRe = regexp.MustCompile(`\bfrom: (\d+)`)
	guideToRe   = regexp.MustCompile(`\bto: (\d+)`)
	guideSayRe  = regexp.MustCompile(`'([a-z0-9-]+)': '([a-z0-9_.]+)'`)
)

// pseudoPerms: what perms.ts names that is not a permission of the role
// page: whoever works a station or the packing counter, holds a post.
var pseudoPerms = []string{"kitchen", "warehouse", "pickup_point"}

func hasPage(s *Side, p string) bool {
	if s == nil {
		return false
	}
	for _, e := range s.Entries {
		if (e.Kind == KPage || e.Kind == KPlace || e.Kind == KHowTo) && (e.Page == p || e.Route == p) {
			return true
		}
	}
	return false
}

// matchesRoute: a path is one of the router's routes with its parts filled
// (/merchant/stock/receive of /merchant/stock/:tab(receive|buy)).
func matchesRoute(routes []Route, p string) bool {
	for _, r := range routes {
		if !strings.Contains(r.Path, ":") {
			continue
		}
		if routeRe(r.Pattern).MatchString(p) {
			return true
		}
	}
	return false
}

var partRe = regexp.MustCompile(`:([A-Za-z_]\w*)(\(((?:[^()]|\([^()]*\))*)\))?([?*]?)`)

// Short is a route without the patterns of its parts (/news/:id(\d+) is
// /news/:id), as the catalog names routes.
func Short(path string) string {
	return partRe.ReplaceAllString(path, ":$1$4")
}

// routeRe is a route as a pattern of the paths it is.
//
// Kept once made: a question for the model matches the page against every
// route its entries name (review bea0966 B57a-15).
func routeRe(path string) *regexp.Regexp {
	if re, ok := routeRes.Load(path); ok {
		return re.(*regexp.Regexp)
	}
	re := makeRouteRe(path)
	routeRes.Store(path, re)
	return re
}

var routeRes sync.Map // by the route; the catalog's and the router's, never a request's

func makeRouteRe(path string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	last := 0
	for _, m := range partRe.FindAllStringSubmatchIndex(path, -1) {
		b.WriteString(regexp.QuoteMeta(path[last:m[0]]))
		pat := `[^/]+`
		if m[6] >= 0 {
			pat = path[m[6]:m[7]]
		}
		opt := m[8] < m[9]
		if opt {
			// "/:city?" — the slash goes with it
			s := b.String()
			if strings.HasSuffix(s, "/") {
				b.Reset()
				b.WriteString(strings.TrimSuffix(s, "/"))
				b.WriteString("(?:/(?:" + pat + "))?")
			} else {
				b.WriteString("(?:" + pat + ")?")
			}
		} else {
			b.WriteString("(?:" + pat + ")")
		}
		last = m[1]
	}
	b.WriteString(regexp.QuoteMeta(path[last:]))
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return regexp.MustCompile(`^$`)
	}
	return re
}

// Routes reads the pages of web/src/router.ts: each `path: '…'` with the
// paths of the routes it is a child of before it.
func Routes(src string) []Route {
	type frame struct {
		children bool
		parent   string
	}
	var out []Route
	stack := []frame{}
	parent := func() string {
		for i := len(stack) - 1; i >= 0; i-- {
			if stack[i].children {
				return stack[i].parent
			}
		}
		return ""
	}
	last := "" // the full path of the route last seen at this level
	i := 0
	start := strings.Index(src, "routes: [")
	if start < 0 {
		return nil
	}
	i = start + len("routes: ")
	for i < len(src) {
		c := src[i]
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			continue
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < len(src) && src[j] != c {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			i = j + 1
			continue
		case c == '[':
			ch := strings.HasSuffix(strings.TrimRight(src[:i], " "), "children:")
			stack = append(stack, frame{children: ch, parent: last})
		case c == ']':
			if len(stack) == 0 {
				return out
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				return out
			}
		case strings.HasPrefix(src[i:], "path: '"):
			j := i + len("path: '")
			k := strings.IndexByte(src[j:], '\'')
			if k < 0 {
				return out // cut off in the middle of it: the router does not build
			}
			// a route's path is what its object begins with, in the list of
			// the routes or of a route's children; any other is where a
			// redirect or a guard goes (review bea0966 B57a-13)
			if !firstOfRoute(src[:i]) {
				i = j + k + 1
				continue
			}
			p := strings.ReplaceAll(src[j:j+k], `\\`, `\`)
			full := p
			if !strings.HasPrefix(p, "/") {
				par := parent()
				if p == "" {
					full = par
				} else {
					full = strings.TrimSuffix(par, "/") + "/" + p
				}
			}
			last = full
			// the rest of this route's object, to its end at this level
			body := objectRest(src[j+k:])
			out = append(out, Route{Path: Short(full), Pattern: full, Redirect: strings.Contains(body, "redirect:") || strings.Contains(body, "NotFound.vue"),
				Layout: strings.HasSuffix(strings.TrimRight(body, " \n"), "children:")})
			i = j + k + 1
			continue
		}
		i++
	}
	return out
}

// firstOfRoute: what comes before is a list's "[" or the route before it in
// the list, and then the "{" of an object: `[ {`, `}, {`.
func firstOfRoute(before string) bool {
	s := noRouteNotes(before)
	s, ok := strings.CutSuffix(s, "{")
	if !ok {
		return false
	}
	s = noRouteNotes(s)
	return strings.HasSuffix(s, "[") || strings.HasSuffix(s, ",")
}

// noRouteNotes takes the spaces and the // notes off the end.
func noRouteNotes(s string) string {
	for {
		s = strings.TrimRight(s, " \t\r\n")
		at := strings.LastIndexByte(s, '\n') + 1
		line := strings.ReplaceAll(s[at:], "\t", " ")
		note := strings.Index(" "+line, " //") // not the // of an address in quotes
		if note < 0 {
			return s
		}
		s = s[:at+note]
	}
}

// objectRest is the text of a route object after its path, up to its
// children or its end.
func objectRest(s string) string {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{', '(':
			depth++
		case '}', ')':
			if depth == 0 {
				return s[:i]
			}
			depth--
		case '[':
			if depth == 0 {
				return s[:i]
			}
		}
	}
	return s
}

var linkRe = regexp.MustCompile(`(?:\bto="(/[^"?#]*)|:to="\{ path: '(/[^']*)')`)

// menuLinks: where the side menu's links go.
func menuLinks(src string) []string {
	var out []string
	for _, m := range linkRe.FindAllStringSubmatch(src, -1) {
		p := m[1] + m[2]
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

var (
	entryRe = regexp.MustCompile(`(?:'([^']+)'|\b([A-Za-z_]\w*))\s*:\s*\[\s*(?:'(?:\\.|[^'\\])*'|"(?:\\.|[^"\\])*")\s*,\s*(?:'(?:\\.|[^'\\])*'|"(?:\\.|[^"\\])*")\s*\]`)
	markRe  = regexp.MustCompile(`(:?)\bdata-help="([^"]+)"`)
	// the names in a bound mark: :data-help="oi === 0 ? 'ord-card' : undefined"
	litRe = regexp.MustCompile(`'([a-z0-9][a-z0-9_. -]*)'`)
)

// textKeys: the keys of the app's texts, in i18n.ts and every file that
// extend()s it (as scripts/i18n.mjs reads them).
func textKeys(src string) (map[string]bool, error) {
	out := map[string]bool{}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".vue")) {
			return err
		}
		if strings.Contains(p, string(filepath.Separator)+"locales"+string(filepath.Separator)) {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		s := string(b)
		if filepath.Base(p) == "i18n.ts" {
			if i, j := strings.Index(s, "const dict"), strings.Index(s, "export function extend"); i >= 0 && j > i {
				s = s[i:j]
			}
		} else if !strings.Contains(s, "extend(") {
			return nil
		}
		for _, m := range entryRe.FindAllStringSubmatch(s, -1) {
			out[m[1]+m[2]] = true
		}
		return nil
	})
	return out, err
}

// helpMarks: the places marked data-help="…" on the pages.
func helpMarks(src string) (map[string]bool, error) {
	out := map[string]bool{}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".vue") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range markRe.FindAllStringSubmatch(string(b), -1) {
			if m[1] == "" {
				for _, n := range strings.Fields(m[2]) {
					out[n] = true
				}
				continue
			}
			for _, l := range litRe.FindAllStringSubmatch(m[2], -1) {
				for _, n := range strings.Fields(l[1]) {
					out[n] = true
				}
			}
		}
		return nil
	})
	return out, err
}
