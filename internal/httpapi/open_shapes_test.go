package httpapi_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/brianabc121/waimai/internal/httpapi"
)

// The fields the stable API answers with (docs/OPEN_API_DESIGN.md §6.4,
// §14.1 评估 96a6f25 第 3 批): every answer the tests of this package get
// from /open/v1 is taken apart into its fields and their types, and what
// they add up to is compared with open_shapes.txt, the list openapi.json
// and the developers' page show. A field that is gone or of another type
// fails the run (/v1 only gains fields); a new field, or a route no test
// got an answer from, fails it too until the list says so:
//
//	make open-shapes
//
// writes the list again from a whole run of the package.

// shapeNode is a place in an answer: the types seen there and what is
// under it (".name" a field, "[]" each of a list, "{}" each value of a
// table by a key that is data).
type shapeNode struct {
	types map[string]bool
	kids  map[string]*shapeNode
	// ref: at the end of a run, the object this place holds when it is one
	// that several routes answer with ("order")
	ref string
}

func newShapeNode() *shapeNode {
	return &shapeNode{types: map[string]bool{}, kids: map[string]*shapeNode{}}
}

func (n *shapeNode) kid(k string) *shapeNode {
	if n.kids[k] == nil {
		n.kids[k] = newShapeNode()
	}
	return n.kids[k]
}

// add takes a value apart into the node.
func (n *shapeNode) add(v any) {
	switch x := v.(type) {
	case nil:
		n.types["null"] = true
	case bool:
		n.types["boolean"] = true
	case string:
		n.types["string"] = true
	case float64:
		if x == math.Trunc(x) {
			n.types["integer"] = true
		} else {
			n.types["number"] = true
		}
	case []any:
		n.types["array"] = true
		for _, e := range x {
			n.kid("[]").add(e)
		}
	case map[string]any:
		n.types["object"] = true
		keyed := shapeKeyed(x)
		for k, e := range x {
			if keyed {
				n.kid("{}").add(e)
			} else {
				n.kid("." + k).add(e)
			}
		}
	}
}

// merge adds what another node saw.
func (n *shapeNode) merge(o *shapeNode) {
	for t := range o.types {
		n.types[t] = true
	}
	for k, c := range o.kids {
		n.kid(k).merge(c)
	}
}

// answerShapes are the answers seen, by route ("GET /orders/:order"), and
// the statuses a route said yes with (200, 201).
type answerShapes struct {
	mu     sync.Mutex
	routes []string // "METHOD /open/v1/…", as registered
	seen   map[string]*shapeNode
	status map[string]map[int]bool
}

var shapes = &answerShapes{seen: map[string]*shapeNode{}, status: map[string]map[int]bool{}}

// recording wraps the server: a yes (2xx) from /open/v1 in JSON is taken
// apart on its way out. Everything else passes untouched.
func (a *answerShapes) recording(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/open/v1/") {
			h.ServeHTTP(w, r)
			return
		}
		tee := &shapeWriter{ResponseWriter: w}
		h.ServeHTTP(tee, r)
		if tee.status == 0 {
			tee.status = http.StatusOK
		}
		if tee.status < 200 || tee.status > 299 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			return
		}
		route := a.routeOf(r.Method, r.URL.Path)
		var v any
		if route == "" || json.Unmarshal(tee.buf.Bytes(), &v) != nil {
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.seen[route] == nil {
			a.seen[route], a.status[route] = newShapeNode(), map[int]bool{}
		}
		a.status[route][tee.status] = true
		a.seen[route].add(v)
	})
}

type shapeWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (w *shapeWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *shapeWriter) Write(b []byte) (int, error) {
	w.buf.Write(b)
	return w.ResponseWriter.Write(b)
}

// routeOf is the route a path was answered by: the one with the most
// places that are words, of those that fit.
func (a *answerShapes) routeOf(method, path string) string {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	best, bestWords := "", -1
	for _, mr := range a.routes {
		m, p, _ := strings.Cut(mr, " ")
		rs := strings.Split(strings.Trim(p, "/"), "/")
		if m != method || len(rs) != len(segs) {
			continue
		}
		words, fits := 0, true
		for i := range rs {
			switch {
			case strings.HasPrefix(rs[i], ":"):
			case rs[i] == segs[i]:
				words++
			default:
				fits = false
			}
		}
		if fits && words > bestWords {
			best, bestWords = m+" "+strings.TrimPrefix(p, "/open/v1"), words
		}
	}
	return best
}

// shapeKeyed says an object is a table by a key that is data (a currency,
// an id, a day), not a set of fields: its values are one kind of thing.
func shapeKeyed(m map[string]any) bool {
	if len(m) == 0 {
		return false
	}
	for k := range m {
		if !shapeDataKey(k) {
			return false
		}
	}
	return true
}

func shapeDataKey(k string) bool {
	if len(k) == 3 && strings.ToUpper(k) == k && strings.ToLower(k) != k {
		return true // PHP, USD
	}
	if k == "" {
		return false
	}
	for _, r := range k {
		if (r < '0' || r > '9') && r != '-' {
			return false // not an id nor a day
		}
	}
	return true
}

// shapeThing is an object with enough fields to be a thing of its own (an
// order, an item, a member): right under an answer's top (its "data", or
// each of the list there), which is what gives a thing its name, or
// deeper, where an answer holds one inside another (the order of a refund).
type shapeThing struct {
	route, key string // the route and the top field it is under
	top        bool   // right under the answer's top
	own        string // deeper: the field it is in ("amounts"), one of them when it is each of a list ("line")
	node       *shapeNode
}

const shapeThingFields = 6

// shapeOpaque are places that hold whatever the case calls for, which no
// list of fields describes: an event's object is the order, the item or
// the member it is about, its previous what that event changed; an
// export's file holds the report of its kind, as that report's own route
// lists it (GET /stores/:store/reports/bills, …/reconciliation, …/shifts).
var shapeOpaque = map[string][]string{
	"GET /events": {".data[].data.object", ".data[].data.previous"},
	"GET /stores/:store/exports/:export/file": {".data"},
}

// shapeSteps takes a place apart: ".data[].name" is ".data", "[]", ".name".
func shapeSteps(at string) []string {
	var out []string
	for at != "" {
		n := 2 // "[]" or "{}"
		if at[0] == '.' {
			if n = strings.IndexAny(at[1:], ".[{") + 1; n == 0 {
				n = len(at)
			}
		}
		out, at = append(out, at[:n]), at[n:]
	}
	return out
}

// shut cuts an opaque place down to "an object": nothing is said of what
// is in it.
func (a *answerShapes) shut() {
	for route, places := range shapeOpaque {
		for _, at := range places {
			n := a.seen[route]
			for _, k := range shapeSteps(at) {
				if n != nil {
					n = n.kids[k]
				}
			}
			if n != nil {
				n.kids = map[string]*shapeNode{}
			}
		}
	}
}

func (a *answerShapes) things(routes []string) []shapeThing {
	var out []shapeThing
	var walk func(r, key, own string, n *shapeNode, depth int)
	walk = func(r, key, own string, n *shapeNode, depth int) {
		if n.types["object"] && len(n.kids) >= shapeThingFields && n.kids["{}"] == nil && depth > 0 {
			t := shapeThing{route: r, key: key, top: depth == 1, node: n}
			if !t.top {
				t.own = own
			}
			out = append(out, t)
		}
		keys := make([]string, 0, len(n.kids))
		for k := range n.kids {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			switch {
			case k == "[]": // each of a list is where the list is
				walk(r, key, shapeSingular(own), n.kids[k], depth)
			case k == "{}":
				walk(r, key, own, n.kids[k], depth)
			case depth == 0:
				walk(r, k, k[1:], n.kids[k], 1)
			default:
				walk(r, key, k[1:], n.kids[k], depth+1)
			}
		}
	}
	for _, r := range routes {
		walk(r, "", "", a.seen[r], 0)
	}
	return out
}

// shapeAlike says two things have nearly the same fields: the same thing
// as two routes answer it, one with a field the other had no cause to show.
func shapeAlike(x, y *shapeNode) bool {
	both := 0
	for k := range x.kids {
		if y.kids[k] != nil {
			both++
		}
	}
	return both*10 >= (len(x.kids)+len(y.kids)-both)*8
}

// shapeSingular is one of what a path names many of: orders, an order.
func shapeSingular(w string) string {
	switch {
	case strings.HasSuffix(w, "ies"):
		return strings.TrimSuffix(w, "ies") + "y"
	case strings.HasSuffix(w, "ches"), strings.HasSuffix(w, "shes"), strings.HasSuffix(w, "sses"), strings.HasSuffix(w, "xes"):
		return strings.TrimSuffix(w, "es")
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us"):
		return strings.TrimSuffix(w, "s")
	}
	return w
}

// shapeName names a thing after the path that answers it: the last word of
// the path, as one of them (/stores/:store/items lists items and makes an
// item).
func shapeName(t shapeThing) string {
	if t.key != ".data" {
		return strings.ReplaceAll(strings.TrimPrefix(t.key, "."), "-", "_")
	}
	_, path, _ := strings.Cut(t.route, " ")
	word := ""
	for _, s := range strings.Split(strings.Trim(path, "/"), "/") {
		if !strings.HasPrefix(s, ":") {
			word = s
		}
	}
	return strings.ReplaceAll(shapeSingular(word), "-", "_")
}

// named finds the things several routes answer with, makes one of what
// they all saw of each and points the places at it. It answers them by name.
func (a *answerShapes) named(routes []string) map[string]*shapeNode {
	things := a.things(routes)
	group := make([]int, len(things))
	for i := range group {
		group[i] = i
	}
	var find func(i int) int
	find = func(i int) int {
		if group[i] != i {
			group[i] = find(group[i])
		}
		return group[i]
	}
	for i := range things {
		for j := i + 1; j < len(things); j++ {
			if shapeAlike(things[i].node, things[j].node) {
				group[find(j)] = find(i)
			}
		}
	}
	members := map[int][]int{}
	var roots []int
	for i := range things {
		g := find(i)
		if members[g] == nil {
			roots = append(roots, g)
		}
		members[g] = append(members[g], i)
	}
	out := map[string]*shapeNode{}
	kept := map[string][]int{}
	for _, g := range roots {
		m := members[g]
		// a thing is one that some route answers with, right under its top:
		// named after the read with the shortest path among those
		best := -1
		rank := func(i int) string {
			method, path, _ := strings.Cut(things[i].route, " ")
			get := "1"
			if method == "GET" {
				get = "0"
			}
			return get + fmt.Sprintf("%03d", strings.Count(path, "/")) + path
		}
		for _, i := range m {
			if things[i].top && (best < 0 || rank(i) < rank(best)) {
				best = i
			}
		}
		if len(m) < 2 || best < 0 {
			continue
		}
		// a thing no read answers with is named after the field it is
		// mostly found in (an order's "amounts"), not after a write's path
		name := shapeName(things[best])
		if !strings.HasPrefix(things[best].route, "GET ") {
			in := map[string]int{}
			for _, i := range m {
				if things[i].own != "" {
					in[things[i].own]++
				}
			}
			most := ""
			for own, n := range in {
				if most == "" || n > in[most] || n == in[most] && own < most {
					most = own
				}
			}
			if most != "" {
				name = strings.ReplaceAll(most, "-", "_")
			}
		}
		for base, n := name, 2; kept[name] != nil; n++ {
			name = fmt.Sprintf("%s_%d", base, n)
		}
		kept[name] = m
		for _, i := range m {
			things[i].node.ref = name
		}
	}
	// what all of them showed of it; a thing inside it that is another
	// named thing stays a pointer to that one
	for name, m := range kept {
		all := newShapeNode()
		all.types["object"] = true
		for _, i := range m {
			for k, c := range things[i].node.kids {
				all.kid(k).mergeNamed(c)
			}
		}
		out[name] = all
	}
	return out
}

// mergeNamed is merge that keeps a place's pointer to a named thing.
func (n *shapeNode) mergeNamed(o *shapeNode) {
	for t := range o.types {
		n.types[t] = true
	}
	if o.ref != "" {
		n.ref = o.ref
		return
	}
	for k, c := range o.kids {
		n.kid(k).mergeNamed(c)
	}
}

var shapeTypeOrder = []string{"string", "integer", "number", "boolean", "object", "array", "null"}

// lines writes a node and what is under it, a field a line.
func (n *shapeNode) lines(b *strings.Builder, at string, keep map[string]string) {
	types := map[string]bool{}
	for t := range n.types {
		types[t] = true
	}
	// a type the list has and this run did not see stays: what a field
	// that was null in every test is when it is not, written in by hand
	for _, t := range strings.Split(keep[at], "|") {
		if t != "" && !strings.HasPrefix(t, "@") {
			types[t] = true
		}
	}
	var ts []string
	if n.ref != "" {
		ts = append(ts, "@"+n.ref)
	}
	for _, t := range shapeTypeOrder {
		switch {
		case !types[t], t == "integer" && types["number"], t == "object" && n.ref != "":
		default:
			ts = append(ts, t)
		}
	}
	b.WriteString("  " + at + " " + strings.Join(ts, "|") + "\n")
	if n.ref != "" {
		return
	}
	keys := make([]string, 0, len(n.kids))
	for k := range n.kids {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		n.kids[k].lines(b, at+k, keep)
	}
}

// text writes the answers seen as open_shapes.txt holds them: the things
// several routes answer with first, then each route.
func (a *answerShapes) text() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	routes := make([]string, 0, len(a.seen))
	for r := range a.seen {
		routes = append(routes, r)
	}
	sort.Slice(routes, func(i, j int) bool {
		mi, pi, _ := strings.Cut(routes[i], " ")
		mj, pj, _ := strings.Cut(routes[j], " ")
		if pi != pj {
			return pi < pj
		}
		return mi < mj
	})
	a.shut()
	named := a.named(routes)
	names := make([]string, 0, len(named))
	for n := range named {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	was := readShapeList(httpapi.OpenShapesText())
	for _, n := range names {
		b.WriteString("@" + n + "\n")
		named[n].lines(&b, "$", was.named[n])
	}
	for _, r := range routes {
		// the route, and what it says yes with when that is not just 200
		var codes []string
		for code := range a.status[r] {
			codes = append(codes, fmt.Sprint(code))
		}
		sort.Strings(codes)
		if st := strings.Join(codes, ","); st != "200" {
			b.WriteString(r + " = " + st + "\n")
		} else {
			b.WriteString(r + "\n")
		}
		a.seen[r].lines(&b, "$", was.routes[r])
	}
	return b.String()
}

const shapesFile = "open_shapes.txt"

// shapesHead is the list's first lines, kept when it is written again.
const shapesHead = `# The fields the stable API (/open/v1) answers with, by route: where each
# field is in the answer and its type. openapi.json and the developers'
# page show them; the tests of internal/httpapi fail when an answer loses a
# field or one changes its type (/v1 only gains fields), and when a field
# or a route is new until this list says so. Written by "make open-shapes"
# from every answer those tests get; a line the tests name as new can be
# added by hand as they print it. /v1 is frozen (open_retire.go): to take a
# line or a type out of this list is to break it for those who call it.
# $ is the answer, [] each of a list, {} each value of a table by a key
# that is data (a currency, an id, a day). @name is a thing several routes
# answer with (an order, an item), listed once at the top with everything
# any of them showed of it.
`

// shapeList is open_shapes.txt read back: what each route says yes with and
// its fields, and the named things' fields. A field's types are as the
// list writes them, "@name" among them where the place holds a named thing.
type shapeList struct {
	status map[string]string
	routes map[string]map[string]string
	named  map[string]map[string]string
}

func readShapeList(text string) shapeList {
	l := shapeList{status: map[string]string{}, routes: map[string]map[string]string{}, named: map[string]map[string]string{}}
	var fields map[string]string
	for _, line := range strings.Split(text, "\n") {
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "  "):
			if at, types, _ := strings.Cut(strings.TrimSpace(line), " "); fields != nil {
				fields[at] = types
			}
		case strings.HasPrefix(line, "@"):
			fields = map[string]string{}
			l.named[line[1:]] = fields
		default:
			route, st, _ := strings.Cut(line, " = ")
			if st == "" {
				st = "200"
			}
			fields = map[string]string{}
			l.routes[route], l.status[route] = fields, st
		}
	}
	return l
}

// against compares what was seen at a place, and under it, with the list
// of a route or of a named thing (under). A type the list has and this run
// did not see is fine (a field that may be null was not, this time); a
// type it lacks is another type. What a place holds of a named thing is
// added to held, to be compared with the thing's own list in the end.
func (n *shapeNode) against(under, at string, fields map[string]string, held map[string]*shapeNode, seen map[string]bool, bad *[]string) {
	listed, ok := fields[at]
	if !ok {
		var b strings.Builder
		n.lines(&b, at, nil)
		line, _, _ := strings.Cut(b.String(), "\n")
		*bad = append(*bad, fmt.Sprintf("new, not in %s: under %q add %q (and what is under it; or make open-shapes)", shapesFile, under, line))
		return
	}
	seen[at] = true
	may, ref := map[string]bool{}, ""
	for _, t := range strings.Split(listed, "|") {
		if strings.HasPrefix(t, "@") {
			ref, may["object"] = t[1:], true
		} else {
			may[t] = true
		}
	}
	if may["number"] {
		may["integer"] = true
	}
	for t := range n.types {
		if !may[t] {
			*bad = append(*bad, fmt.Sprintf("another type (/v1 does not change a field): %s %s is %s, was %s", under, at, t, listed))
		}
	}
	if ref != "" {
		if held != nil {
			if held[ref] == nil {
				held[ref] = newShapeNode()
			}
			for k, c := range n.kids {
				held[ref].kid(k).merge(c)
			}
		}
		return
	}
	for k, c := range n.kids {
		c.against(under, at+k, fields, held, seen, bad)
	}
}

// shapesGone are the fields of a list that the run did not see: only the
// topmost of each, what is under a field that is gone being gone with it.
func shapesGone(under string, fields map[string]string, seen map[string]bool, bad *[]string) {
	var gone []string
	for at := range fields {
		if !seen[at] {
			gone = append(gone, at)
		}
	}
	sort.Strings(gone)
	var top string
	for _, at := range gone {
		if top != "" && strings.HasPrefix(at, top) && strings.ContainsAny(at[len(top):len(top)+1], ".[{") {
			continue
		}
		top = at
		*bad = append(*bad, fmt.Sprintf("gone from the answer (/v1 only gains fields): %s %s %s", under, at, fields[at]))
	}
}

// check is the end of a whole run: the fields seen against the list. In a
// run of some tests only nothing can be said. It answers what is wrong.
// The list says which places hold a named thing: everything the run saw
// at those places together is compared with the thing's own list, so the
// check does not turn on how a new list would group them.
func (a *answerShapes) check() []string {
	if f := flag.Lookup("test.run"); f != nil && f.Value.String() != "" {
		return nil
	}
	if f := flag.Lookup("test.skip"); f != nil && f.Value.String() != "" {
		return nil
	}
	if os.Getenv("UPDATE_OPEN_SHAPES") != "" {
		if err := os.WriteFile(shapesFile, []byte(shapesHead+a.text()), 0o644); err != nil {
			return []string{err.Error()}
		}
		fmt.Println("wrote", shapesFile)
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.shut()
	want := readShapeList(httpapi.OpenShapesText())
	var bad []string
	held := map[string]*shapeNode{}
	for route, n := range a.seen {
		fields := want.routes[route]
		if fields == nil {
			bad = append(bad, fmt.Sprintf("a route new to %s (make open-shapes): %s", shapesFile, route))
			continue
		}
		var codes []string
		for code := range a.status[route] {
			codes = append(codes, fmt.Sprint(code))
		}
		sort.Strings(codes)
		if st := strings.Join(codes, ","); st != want.status[route] {
			bad = append(bad, fmt.Sprintf("another status: %s answered %s, now %s", route, want.status[route], st))
		}
		seen := map[string]bool{}
		n.against(route, "$", fields, held, seen, &bad)
		shapesGone(route, fields, seen, &bad)
	}
	// a named thing after every thing that holds one of it (a table's
	// sitting holds an order): by then all of it that was seen is in held
	left := map[string]bool{}
	for name := range want.named {
		left[name] = true
	}
	for len(left) > 0 {
		next := ""
		for name := range left {
			inside := false
			for other := range left {
				for _, types := range want.named[other] {
					inside = inside || other != name && slices.Contains(strings.Split(types, "|"), "@"+name)
				}
			}
			if !inside && (next == "" || name < next) {
				next = name
			}
		}
		if next == "" { // they hold each other: any order
			for name := range left {
				if next == "" || name < next {
					next = name
				}
			}
		}
		delete(left, next)
		n, fields := held[next], want.named[next]
		if n == nil {
			bad = append(bad, fmt.Sprintf("no answer held @%s, which %s lists", next, shapesFile))
			continue
		}
		n.types["object"] = true
		seen := map[string]bool{}
		n.against("@"+next, "$", fields, held, seen, &bad)
		shapesGone("@"+next, fields, seen, &bad)
	}
	is := map[string]bool{}
	for _, mr := range a.routes {
		m, p, _ := strings.Cut(mr, " ")
		r := m + " " + strings.TrimPrefix(p, "/open/v1")
		if is[r] = true; a.seen[r] == nil {
			bad = append(bad, "no test got an answer from "+r+": a test must call it (then make open-shapes when it is new)")
		}
	}
	for route := range want.routes {
		if !is[route] {
			bad = append(bad, fmt.Sprintf("%s lists %s, which is no route of the API (any more)", shapesFile, route))
		}
	}
	sort.Strings(bad)
	return bad
}
