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
