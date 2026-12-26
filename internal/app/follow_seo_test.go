package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// What search engines are told about following (docs/FOLLOW_DESIGN.md §18,
// GS86, GS87): a person's page and a store's say how many follow them; 关注,
// its lists and a person's lists are private pages, in no sitemap.
func TestFollowSEO(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	p := newPlace(t)
	s := cityStore(t, p, "chinese")
	cityStore(t, p, "chinese")
	cityStore(t, p, "drinks")
	p.mode(t, "open", "")
	ann := eater(t, s)
	handle := handleOf(t, ann)
	for _, body := range []string{"第一次来这家店，味道很不错", "第二次来，招牌菜还是那么好吃", "第三次来，带朋友一起吃饭"} {
		x, err := customerPost(t, ann, s, body+" "+word("fo"))
		noErr(t, err)
		if x.Status != "published" {
			t.Fatalf("%s: %s", body, x.Status)
		}
	}
	bob, cat := joiner(t), joiner(t)
	follow(t, bob, ann)
	follow(t, cat, ann)
	follow(t, ann, bob)
	for _, who := range []int64{ann, bob} {
		_, err := a.FollowStore(ctx, who, s.slug, "store", true)
		noErr(t, err)
	}

	// the person: two follow them; they follow one person and one store
	h := pageAt(t, a, "/u/"+handle)
	if h.Status != 200 || h.Robots != "" {
		t.Fatalf("person: %d %q", h.Status, h.Robots)
	}
	counts := func(v any) map[string]float64 {
		out := map[string]float64{}
		list, ok := v.([]any)
		if !ok {
			list = []any{v}
		}
		for _, x := range list {
			m := x.(map[string]any)
			if m["@type"] != "InteractionCounter" {
				t.Fatalf("not a counter: %v", m)
			}
			out[strings.TrimPrefix(m["interactionType"].(string), "https://schema.org/")] = m["userInteractionCount"].(float64)
		}
		return out
	}
	person := pageLD(t, h)["mainEntity"].(map[string]any)
	if got := counts(person["interactionStatistic"]); len(got) != 2 || got["FollowAction"] != 2 || got["LikeAction"] != 0 {
		t.Fatalf("what others did: %v", got)
	}
	if did := counts(person["agentInteractionStatistic"]); len(did) != 2 || did["WriteAction"] != 3 || did["FollowAction"] != 2 {
		t.Fatalf("what they did: %v", did)
	}

	// the store: two follow it; a store nobody follows says nothing
	own := func(slug string) map[string]any {
		t.Helper()
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT br.id FROM brands br JOIN branches b ON b.id = br.branch_id WHERE b.slug=$1 AND br.is_main`, slug).Scan(&id))
		home, err := a.StoreHome(ctx, id, "https://order.test")
		noErr(t, err)
		host := strings.TrimSuffix(strings.TrimPrefix(home, "https://"), "/")
		h, err := a.PageHead(ctx, "https://"+host, host, "/", "zh")
		noErr(t, err)
		if h == nil || h.Status != 200 {
			t.Fatalf("own page of %s: %+v", slug, h)
		}
		return ldStore(t, pageLD(t, h))
	}
	if got := counts(own(s.slug)["interactionStatistic"]); len(got) != 1 || got["FollowAction"] != 2 {
		t.Fatalf("the store's followers: %v", got)
	}
	if st := own(newStore(t, false).slug); st["interactionStatistic"] != nil {
		t.Fatalf("a store nobody follows: %v", st["interactionStatistic"])
	}

	// 关注 and the lists: private, in each language; the plaza and a person's page are not
	for _, x := range []string{"/plaza/following", "/plaza/following/list", "/th/plaza/following", "/u/" + handle + "/follows", "/en/u/" + handle + "/follows/"} {
		if !app.PrivatePage(x) {
			t.Fatalf("%s is not private", x)
		}
		if h, err := a.PageHead(ctx, "https://order.test", "order.test", x, "zh"); err != nil || h != nil {
			t.Fatalf("%s has a head for search engines: %+v, %v", x, h, err)
		}
	}
	for _, x := range []string{"/plaza", "/u/" + handle, "/plaza/followings"} {
		if app.PrivatePage(x) {
			t.Fatalf("%s is private", x)
		}
	}
	txt, err := a.Robots(ctx, "order.test", "https://order.test")
	noErr(t, err)
	for _, w := range []string{"Disallow: /plaza/following$\n", "Disallow: /plaza/following/\n", "Disallow: /u/*/follows$\n", "Disallow: /th/u/*/follows/\n"} {
		if !strings.Contains(txt, w) {
			t.Fatalf("robots.txt lacks %q", w)
		}
	}
	for _, name := range []string{"/sitemap.xml", "/sitemap-plaza.xml"} {
		if doc := sitemapDoc(t, a, name); strings.Contains(doc, "following") || strings.Contains(doc, "/follows") {
			t.Fatalf("%s lists a page of following: %s", name, doc)
		}
	}
}
