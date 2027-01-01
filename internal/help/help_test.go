package help

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestHelpCatalog is `make help-check` items 1–4 (docs/HELPER_DESIGN.md
// §11.3): the catalog well formed, and every page, menu link, place and
// text it names there in the app. A new page or menu item, or a button
// renamed or moved, changes the catalog in the same change (ZS27).
func TestHelpCatalog(t *testing.T) {
	for _, b := range Check() {
		t.Error(b)
	}
	if _, err := os.Stat("../../web/src/router.ts"); err != nil {
		t.Skip("no web app beside")
	}
	for _, b := range WebCheck("../../web") {
		t.Error(b)
	}
}

func TestRoutesOfTheRouter(t *testing.T) {
	src := `export const router = createRouter({
  routes: [
    { path: '/', component: () => import('./views/HomeView.vue') },
    { path: '/mall/:cc([a-z]{2})/:city?', component: () => import('./views/mall/MallCity.vue'), props: true },
    { path: '/me/messages', redirect: to => to.query.tab === 'notices' ? '/messages/notices' : '/messages' },
    {
      path: '/messages', component: () => import('./views/im/MessagesLayout.vue'),
      children: [
        { path: '', component: () => import('./views/im/InboxView.vue'), meta: { inbox: true } },
        { path: 'notices', component: () => import('./views/im/NoticesView.vue') },
        { path: '/me/support/chat', component: () => import('./views/chat/SupportChat.vue') },
      ],
    },
    { path: '/kitchen', component: () => import('./views/StaffLayout.vue'), meta: { staff: true },
      children: [{ path: '', component: () => import('./views/KitchenView.vue') }] },
    { path: '/old', component: () => import('./views/NotFound.vue') },
    { path: '/hq', component: X, children: [
        { path: 'stores', component: Y },
      ] },
  ],
})
const x = { path: '/not/a/route' }`
	got := []string{}
	for _, r := range Routes(src) {
		s := r.Path
		if r.Redirect {
			s += " (away)"
		}
		if r.Layout {
			s += " (frame)"
		}
		got = append(got, s)
	}
	want := []string{"/", "/mall/:cc/:city?", "/me/messages (away)", "/messages (frame)", "/messages", "/messages/notices", "/me/support/chat",
		"/kitchen (frame)", "/kitchen", "/old (away)", "/hq (frame)", "/hq/stores"}
	if !slices.Equal(got, want) {
		t.Fatalf("routes\n got %v\nwant %v", got, want)
	}
	rs := Routes(src)
	for p, ok := range map[string]bool{"/mall/ph": true, "/mall/ph/makati": true, "/mall/phl": false, "/mall/ph/a/b": false} {
		if matchesRoute(rs, p) != ok {
			t.Errorf("%s matches the router: %v, want %v", p, !ok, ok)
		}
	}
}

func TestEverySideLoads(t *testing.T) {
	for _, side := range Sides {
		b, v, err := JSON(side)
		if err != nil || len(b) < 100 || len(v) != 12 || !strings.Contains(string(b), `"side":"`+side+`"`) {
			t.Fatalf("%s: %d bytes, version %q, %v", side, len(b), v, err)
		}
	}
	if Short(`/news/:id(\d+)`) != "/news/:id" || Short("/x/:place(china|[a-z]{2})/:sub([a-z0-9-]+)?") != "/x/:place/:sub?" {
		t.Fatal("short routes")
	}
	if SideOf("/merchant/menu") != "merchant" || SideOf("/kitchen") != "merchant" || SideOf("/hq/stores") != "hq" ||
		SideOf("/work/practice") != "work" || SideOf("/me/help") != "customer" || SideOf("/admin") != "admin" {
		t.Fatal("sides of pages")
	}
}

// The checks catch what they are there for: a test of the test.
// the pages of the advanced features, as web/src/features.ts says them
func TestFeaturePagesRead(t *testing.T) {
	src := "const PAGES: [string, string][] = [\n  ['/merchant/stock', 'stock'], ['/merchant/staff/roles', 'roles'],\n  ['/merchant/queue', 'queue'], ['/merchant/credit', 'stored|store_credit'],\n]\nconst X = [['/merchant/menu', 'menu']]"
	pages := FeaturePages(src)
	if len(pages) != 4 {
		t.Fatalf("pages %v", pages)
	}
	for path, want := range map[string]string{"/merchant/stock": "stock", "/merchant/stock/counts?x=1": "stock", "/merchant/stocks": "",
		"/merchant/staff/roles#a": "roles", "/merchant/staff": "", "/merchant/menu": "", "": "", "/merchant/credit": "stored|store_credit"} {
		if got := PageFeature(pages, path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

func TestCheckCatches(t *testing.T) {
	ok := Entry{ID: "m.p.menu", Kind: KPage, Label: "menu_admin", Page: "/merchant/menu",
		Words: map[string][]string{"zh": {"商品", "上架", "改价格"}, "en": {"items", "publish", "price"}}}
	cases := map[string]Entry{
		"id must be":          {ID: "c.p.menu"},
		"words in zh":         {ID: "m.p.x", Words: map[string][]string{"zh": {"一", "一 "}}},
		"not on the merchant": {ID: "m.p.y", Page: "/me/help"},
		"parts to fill":       {ID: "m.p.z", Page: "/merchant/brand-menu/:id"},
		"needs page or route": {ID: "m.p.w", Kind: KPage, Label: "menu_admin"},
		"no title":            {ID: "m.p.v", Label: "menu_admin", Title: Text{"zh": "商品", "en": "Items"}},
		"1 to 6 steps":        {ID: "m.h.a", Kind: KHowTo, Page: "/merchant/menu"},
		"is not an entry":     {ID: "m.p.u", Related: []string{"m.p.nobody"}},
		"platform's own":      {ID: "m.pf.1"},
	}
	for want, e := range cases {
		var got []string
		checkEntry("merchant", &e, map[string]*Entry{ok.ID: &ok}, func(id, f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) })
		if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("%s: want %q among %q", e.ID, want, got)
		}
	}
	var none []string
	checkEntry("merchant", &ok, map[string]*Entry{ok.ID: &ok}, func(id, f string, a ...any) { none = append(none, fmt.Sprintf(f, a...)) })
	if len(none) > 0 {
		t.Errorf("a good entry: %q", none)
	}
	// the tips' checks (§11.3 item 7)
	tips := map[string]Tip{
		"a tip's id is":        {ID: "m.menu.x", Kind: TTrick, Text: "fh.tip.m.import"},
		"kind":                 {ID: "t.m.a", Kind: "advert", Text: "fh.tip.m.import"},
		"not a page of the":    {ID: "t.m.b", Kind: TTrick, Page: "/me/help", Text: "fh.tip.m.import"},
		"is not one of the":    {ID: "t.m.c", Kind: TTrick, If: []string{"rich"}, Text: "fh.tip.m.import"},
		"not known on the":     {ID: "t.m.d", Kind: TTrick, Unless: []string{"has:orders"}, Text: "fh.tip.m.import"},
		"needs an if todo":     {ID: "t.m.e", Kind: TTodo, Text: "fh.tip.m.import"},
		"is not an entry":      {ID: "t.m.f", Kind: TTrick, Go: "m.p.nobody", Text: "fh.tip.m.import"},
		"is not a day":         {ID: "t.m.g", Kind: TTrick, From: "25/12", Text: "fh.tip.m.import"},
		"a key fh.tip":         {ID: "t.m.h", Kind: TTrick, Text: "og.nav"},
		"not in texts.json":    {ID: "t.m.i", Kind: TTrick, Text: "fh.tip.m.nothing"},
		"only a todo has":      {ID: "t.m.j", Kind: TTrick, Text: "fh.tip.m.todo_requests"},
		"no page to take":      {ID: "t.m.k", Kind: TTrick, Go: "m.f.no_perm", Text: "fh.tip.m.import"},
		"is not a place of":    {ID: "t.m.l", Kind: TTrick, Go: "m.h.import_photo", At: "ord-print", Text: "fh.tip.m.import"},
		"needs a go":           {ID: "t.m.m", Kind: TTrick, At: "ord-print", Text: "fh.tip.m.import"},
		"news needs a from":    {ID: "t.m.n", Kind: TNews, Text: "fh.tip.m.import"},
		"platform's own tips'": {ID: "t.m.pf.2", Kind: TTrick, Text: "fh.tip.m.import"},
		"until and for are":    {ID: "t.m.o", Kind: TTrick, Text: "fh.tip.m.import", Until: "2027-01-01"},
	}
	cat, _ := Catalog("merchant")
	all := map[string]*Entry{}
	for i := range cat.Entries {
		all[cat.Entries[i].ID] = &cat.Entries[i]
	}
	for want, tp := range tips {
		var got []string
		checkTip("merchant", tp, all, func(id, f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) })
		if !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("%s: want %q among %q", tp.ID, want, got)
		}
	}
	none = nil
	checkTip("merchant", Tip{ID: "t.m.menu.y", Page: "/merchant/menu", Kind: TTrick, Unless: []string{"used:menu_import"}, Text: "fh.tip.m.import", Go: "m.h.import_photo"}, all,
		func(id, f string, a ...any) { none = append(none, fmt.Sprintf(f, a...)) })
	if len(none) > 0 {
		t.Errorf("a good tip: %q", none)
	}
	// the holidays' checks: ids, days, greetings
	keep := holidays
	holidays = []Holiday{
		{ID: "christmas", Days: []string{"12-25"}, Hat: "crown", Text: "fh.hol.christmas"},
		{ID: "h.a", Days: []string{"12/25", "02-30"}, Text: "fh.hol.christmas"},
		{ID: "h.b", Text: "fh.tip.m.import"},
		{ID: "h.c", Days: []string{"02-29", "2027-02-06"}, Hat: "party", Text: "fh.hol.nothing"},
		{ID: "h.d", Days: []string{"01-01"}, Hat: "party", Text: "fh.hol.newyear", Countries: []string{"ph"}},
	}
	var hol []string
	checkHolidays(func(id, f string, a ...any) { hol = append(hol, id+": "+fmt.Sprintf(f, a...)) })
	holidays = keep
	for _, want := range []string{"christmas: a holiday's id is", `christmas: hat "crown"`, `h.a: day "12/25"`, `h.a: day "02-30"`, "h.b: a holiday needs its days", "h.b: text", "h.c: text fh.hol.nothing is not in texts.json", `h.d: country "ph"`} {
		if !slices.ContainsFunc(hol, func(s string) bool { return strings.HasPrefix(s, want) }) {
			t.Errorf("holidays: want %q among %q", want, hol)
		}
	}
	if slices.ContainsFunc(hol, func(s string) bool { return strings.Contains(s, "02-29") || strings.Contains(s, "2027-02-06") }) {
		t.Errorf("02-29 and a date are days: %q", hol)
	}
	if !IsTip(StuckTip) || IsTip("t.any.other") {
		t.Errorf("找什么？问我 is a tip, nothing else of t.any is")
	}
	if n := len([]rune(said("经理、接单员各能做什么，可以在{@rp.nav}里勾。"))); n < 20 || n > 30 {
		t.Errorf("said counts a button by its name: %d", n)
	}
	other := Entry{ID: "m.p.promos", Kind: KPage, Page: "/merchant/promos", Words: map[string][]string{"zh": {"上架"}}}
	side := &Side{Side: "merchant", Entries: []Entry{ok, other}}
	if bad := sameWords([]*Side{side}, nil); len(bad) != 1 || !strings.Contains(bad[0], "上架") {
		t.Errorf("one word, two pages: %q", bad)
	}
	side.Entries[1].Related = []string{"m.p.menu"}
	if bad := sameWords([]*Side{side}, nil); len(bad) != 0 {
		t.Errorf("related may share: %q", bad)
	}
}
