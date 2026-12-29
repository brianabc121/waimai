package httpapi_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/config"
)

// Review bea0966 (docs/reviews/R13-bea0966.md §7.10), 第 10 批.

// B25…B32-2: every sitemap the index names is answered, the rates' too.
func TestR13B10EverySitemapIsThere(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(seoIndex), 0o644); err != nil {
		t.Fatal(err)
	}
	_, base := seoSite(t, config.Config{StaticDir: dir})
	const mall = "order.test"
	index := seoGet(t, base, mall, "/sitemap.xml")
	named := regexp.MustCompile(`<loc>https://order\.test(/[^<]+)</loc>`).FindAllStringSubmatch(index.body, -1)
	paths := map[string]bool{}
	for _, m := range named {
		paths[m[1]] = true
	}
	if !paths["/sitemap-rates.xml"] {
		t.Fatalf("the index: %s", index.body)
	}
	for p := range paths {
		if got := seoGet(t, base, mall, p); got.status != 200 || !strings.Contains(got.h.Get("Content-Type"), "xml") || !strings.Contains(got.body, "<") ||
			strings.Contains(got.body, "<html") {
			t.Errorf("%s: %d %s", p, got.status, got.h.Get("Content-Type"))
		}
	}
}

// F06…F11a-13: a slow query has the database's name for it, so that the page
// tells two that read the same apart.
func TestR13B10SlowQueriesAreNamed(t *testing.T) {
	newFixture(t)
	out := adminClient(t).want(200, "", "GET", "/admin/slow-queries", nil)
	seen := map[any]bool{}
	for _, it := range out["items"].([]any) {
		id := it.(map[string]any)["id"]
		if id == nil || id == "" || seen[id] {
			t.Fatalf("named %v", id)
		}
		seen[id] = true
	}
}

// B01…B08-4: a page may ask for any number of days.
func TestR13B10AddressListOfManyDays(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	for _, days := range []string{"30", "3000000", "999999999999"} {
		owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/customer-addresses?days=%s", f.branchID, days), nil)
	}
}
