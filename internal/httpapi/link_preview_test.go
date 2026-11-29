package httpapi_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// What a shared link shows in WhatsApp, LINE or Telegram
// (docs/CARD_MESSAGE_DESIGN.md §13.5): the store, a product with its price.
func TestLinkPreview(t *testing.T) {
	f := newFixture(t)
	c := newClient(t)
	get := func(uri string) string {
		t.Helper()
		st, h, b := c.raw("/link-preview?u=" + url.QueryEscape(uri))
		if st != 200 || !strings.HasPrefix(h.Get("Content-Type"), "text/html") {
			t.Fatalf("%s: %d %s", uri, st, h.Get("Content-Type"))
		}
		return string(b)
	}
	has := func(page string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(page, w) {
				t.Fatalf("want %q in:\n%s", w, page)
			}
		}
	}

	store := get("/mall/s/" + f.slug)
	has(store, `<meta property="og:title" content="H" />`, `<meta property="og:url" content="http://`, "/mall/s/"+f.slug+`" />`)
	item := get(fmt.Sprintf("/mall/s/%s?item=%d&lang=zh", f.slug, f.itemID))
	has(item, `<title>tea</title>`, `<meta property="og:description" content="₱69 · H" />`, `<html lang="zh">`)
	// the old link, and the offers page, are the store
	has(get("/s/"+f.slug), `content="H"`)
	has(get("/mall/s/"+f.slug+"/offers"), `content="H"`)

	// a product of another store is not shown on this one's link
	other := newFixture(t)
	has(get(fmt.Sprintf("/mall/s/%s?item=%d", f.slug, other.itemID)), `<title>H</title>`)
	// not a store's page, or no such store: the site's own title
	for _, u := range []string{"/orders", "/mall/s/no-such-store-" + f.slug, "/o/secret-token"} {
		if p := get(u); !strings.Contains(p, "<title>外卖点餐</title>") || strings.Contains(p, "og:image") {
			t.Fatalf("%s: %s", u, p)
		}
	}

	// the single binary puts the tags in place of the page's title
	p := &app.LinkPreview{Title: `A "&" B`, Description: "d", URL: "https://x/s/a"}
	page := p.InPage("<html><head><meta charset=utf-8><title>外卖点餐</title><script>x</script></head></html>")
	if strings.Contains(page, "外卖点餐") || !strings.Contains(page, "<title>A &#34;&amp;&#34; B</title>") || !strings.Contains(page, "<script>x</script>") {
		t.Fatalf("in page: %s", page)
	}
	if !app.IsLinkPage("/") || !app.IsLinkPage("/offers") || !app.IsLinkPage("/mall/s/x/offers") || app.IsLinkPage("/mall/s/x/checkout") || app.IsLinkPage("/o/x") {
		t.Fatal("which pages have a preview")
	}
}
