package app

// Search engines (docs/SEO_DESIGN.md). What the server says about a public
// page before the app takes it over: its status (404 for a store that never
// was, 410 for one that is gone, 301 for an old address), the address search
// engines should know it by (canonical) and whether to index it. And, per
// host (the mall, a store's number page, a store's own domain), robots.txt
// and the sitemaps.

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// SiteNoIndex says the whole site keeps out of search engines: SEO_NOINDEX
// is true, or it is not set and the site has no public address (a test or
// demo site, whose data must never be found; §13.2).
func (a *App) SiteNoIndex() bool {
	switch strings.ToLower(strings.TrimSpace(a.SEONoIndex)) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	}
	return a.PublicBaseURL == ""
}

// mallOrigin is the mall's address: PUBLIC_BASE_URL, else the one the
// request came to.
func (a *App) mallOrigin(reqOrigin string) string {
	if a.PublicBaseURL != "" {
		return strings.TrimRight(a.PublicBaseURL, "/")
	}
	return reqOrigin
}

// hostOrigin is the address a page on host is known by: a store's pages are
// always https (Caddy gets their certificates); the mall is PUBLIC_BASE_URL.
// A development machine keeps the request's own.
func (a *App) hostOrigin(site *Site, host, reqOrigin string) string {
	h := normHost(host)
	if strings.HasSuffix(h, ".localhost") || h == "localhost" || h == "127.0.0.1" {
		return reqOrigin
	}
	if site.OwnSite() {
		return "https://" + h
	}
	return a.mallOrigin(reqOrigin)
}

// PrivatePage says whether the path is one search engines must keep out of
// (§5.1, §9.2): ordering, orders, sign-in, the back offices, anything with
// a token in its address. deploy/nginx.conf has the same list.
var privatePage = regexp.MustCompile(`^/(merchant|admin|kitchen|work|rider|login|signup|account|me|orders|checkout|o|t|q|screen|ipad|chat|g|groups|ticket)(/|$)|^/(mall/)?s/[^/]+/checkout|^/market/(new|[0-9]+/edit)(/|$)|^/plaza/(write|edit)(/|$)`)

func PrivatePage(path string) bool { return privatePage.MatchString(path) }

// Robots is robots.txt for a host (§9.2): every crawler may read the public
// pages, none the private ones; the sitemap is the host's own.
func (a *App) Robots(ctx context.Context, host, reqOrigin string) (string, error) {
	if a.SiteNoIndex() {
		return "# This site is not for search engines (SEO_NOINDEX, or no PUBLIC_BASE_URL).\nUser-agent: *\nDisallow: /\n", nil
	}
	site, err := a.SiteFor(ctx, host)
	if err != nil {
		return "", err
	}
	return `User-agent: *
Disallow: /api/
Disallow: /internal/
Disallow: /merchant
Disallow: /admin
Disallow: /kitchen
Disallow: /work
Disallow: /rider
Disallow: /login
Disallow: /signup
Disallow: /account/
Disallow: /me$
Disallow: /me/
Disallow: /orders
Disallow: /checkout
Disallow: /mall/s/*/checkout
Disallow: /s/*/checkout
Disallow: /o/
Disallow: /t/
Disallow: /q/
Disallow: /screen
Disallow: /ipad
Disallow: /chat/
Disallow: /g/
Disallow: /groups/
Disallow: /ticket/
Disallow: /market/new
Disallow: /market/*/edit
Disallow: /plaza/write
Disallow: /plaza/edit/
Allow: /

Sitemap: ` + a.hostOrigin(site, host, reqOrigin) + "/sitemap.xml\n", nil
}

// ---- a store's address ----

// pageBrand is what decides how a brand's page is shown to search engines.
type pageBrand struct {
	ID        int64
	Slug      string
	StoreNo   int
	Main      bool
	Active    bool // the brand is on
	Preparing bool // the store has not opened yet (docs/MERCHANT_SIGNUP_DESIGN.md §6)
	Suspended bool // the platform stopped the merchant
	Domain    string
}

const pageBrandCols = `br.id, br.slug, br.store_no, br.is_main, br.status = 'active', b.opened_at IS NULL, m.status = 'suspended',
	COALESCE((SELECT d.domain FROM branch_domains d WHERE d.branch_id = b.id AND d.status = 'active' AND d.domain <> ''
		ORDER BY d.verified_at NULLS LAST, d.id LIMIT 1), '')
	FROM brands br JOIN branches b ON b.id = br.branch_id AND b.deleted_at IS NULL
	JOIN merchants m ON m.id = b.merchant_id AND m.deleted_at IS NULL`

func scanPageBrand(r interface{ Scan(...any) error }) (*pageBrand, error) {
	var p pageBrand
	if err := r.Scan(&p.ID, &p.Slug, &p.StoreNo, &p.Main, &p.Active, &p.Preparing, &p.Suspended, &p.Domain); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !p.Main {
		p.Domain = "" // a store's own domain shows its main brand (SiteFor)
	}
	return &p, nil
}

// indexable says search engines may list the page: not a store getting
// ready, not a merchant the platform stopped (§5.4). A paused store is
// listed: it is found again when it opens.
func (p *pageBrand) indexable() bool { return p.Active && !p.Preparing && !p.Suspended }

// home is the address search engines should know the brand's page by
// (§5.2): its own domain, else its number page, else its page in the mall.
func (a *App) home(p *pageBrand, reqOrigin string) string {
	if p.Domain != "" {
		return "https://" + p.Domain + "/"
	}
	if u := a.StoreURL(p.StoreNo); u != "" {
		return u + "/"
	}
	return a.mallOrigin(reqOrigin) + "/mall/s/" + url.PathEscape(p.Slug)
}

// StoreHome is home for one brand, for the storefront to point search
// engines at (StoreView sets it as the page's canonical address).
func (a *App) StoreHome(ctx context.Context, brandID int64, reqOrigin string) (string, error) {
	p, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.id=$1`, brandID))
	if err != nil {
		return "", err
	}
	return a.home(p, reqOrigin), nil
}

// slugTarget finds the brand an address names. Not there: the slug it now
// goes by when the platform changed it, or whether it was a store that is
// gone (410) rather than one that never was (404).
func (a *App) slugTarget(ctx context.Context, slug string) (p *pageBrand, moved string, gone bool, err error) {
	p, err = scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.slug=$1`, slug))
	if err != ErrNotFound {
		return p, "", false, err
	}
	err = a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT br.slug FROM slug_history h JOIN brands br ON br.id = h.brand_id
			JOIN branches b ON b.id = br.branch_id AND b.deleted_at IS NULL
			JOIN merchants m ON m.id = b.merchant_id AND m.deleted_at IS NULL
			WHERE h.slug=$1 AND br.status = 'active'), ''),
		EXISTS (SELECT 1 FROM brands WHERE slug=$1) OR EXISTS (SELECT 1 FROM branches WHERE slug=$1)
			OR EXISTS (SELECT 1 FROM slug_history WHERE slug=$1)`, slug).Scan(&moved, &gone)
	return nil, moved, gone && moved == "", err
}

// ---- a page's head ----

// PageHead is what the server says about a public page (§5.4, §5.2).
type PageHead struct {
	Status int
	// Location is where a 301 sends the visitor: a path on this host or
	// another host's address.
	Location string
	// Canonical is the address search engines should know the page by.
	Canonical string
	// Robots is "" (index) or what the page asks of search engines.
	Robots string
	// Preview is what another app shows for a link to the page.
	Preview *LinkPreview
}

const (
	robotsNoIndex       = "noindex"
	robotsNoIndexFollow = "noindex, follow"
)

// PageHead is the head of the public page at uri (a path with its query)
// on host: a store's page, its offers page, the old link /s/<slug>, the mall's
// home; nil for anything else. reqOrigin is the request's scheme and host.
func (a *App) PageHead(ctx context.Context, reqOrigin, host, uri, lang string) (*PageHead, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, nil
	}
	m := linkPagePath.FindStringSubmatch(u.Path)
	if m == nil {
		return nil, nil
	}
	site, err := a.SiteFor(ctx, host)
	if err != nil {
		return nil, err
	}
	h, err := a.pageHead(ctx, site, reqOrigin, host, u, m[1])
	if err != nil || h == nil {
		return h, err
	}
	if h.Status == http.StatusOK && h.Preview == nil {
		if h.Preview, err = a.LinkPreview(ctx, a.hostOrigin(site, host, reqOrigin), host, uri, lang); err != nil {
			return nil, err
		}
	}
	if a.SiteNoIndex() {
		h.Robots = robotsNoIndex
	}
	return h, nil
}

func (a *App) pageHead(ctx context.Context, site *Site, reqOrigin, host string, u *url.URL, slug string) (*PageHead, error) {
	path := strings.TrimSuffix(u.Path, "/")
	offers := strings.HasSuffix(path, "/offers") || path == "/offers"
	old := slug != "" && !strings.HasPrefix(path, "/mall/") // the old link /s/<slug>
	q := ""
	if u.RawQuery != "" {
		q = "?" + u.RawQuery
	}
	tail := "/"
	if offers {
		tail = "/offers"
	}
	gone := func(status int) *PageHead { return &PageHead{Status: status, Robots: robotsNoIndex} }

	if site.OwnSite() {
		if slug != "" {
			// the mall's addresses are not on a store's own page: its home
			if old {
				return &PageHead{Status: http.StatusMovedPermanently, Location: tail + q}, nil
			}
			return &PageHead{Status: http.StatusMovedPermanently, Location: "/"}, nil
		}
		p, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.id=$1`, site.Store.BrandID))
		if err == ErrNotFound {
			return gone(http.StatusGone), nil
		}
		if err != nil {
			return nil, err
		}
		return a.brandHead(p, reqOrigin, u, offers), nil
	}

	if slug == "" {
		// a store's number page whose store is gone shows the mall
		if no, ok := storeNoOf(normHost(host), a.siteDomain()); ok {
			var was bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands WHERE store_no=$1)`, no).Scan(&was); err != nil {
				return nil, err
			}
			if was {
				return gone(http.StatusGone), nil
			}
			return gone(http.StatusNotFound), nil
		}
		if offers {
			// only a store's own page has /offers
			return &PageHead{Status: http.StatusOK, Robots: robotsNoIndexFollow}, nil
		}
		return &PageHead{Status: http.StatusOK, Canonical: a.mallOrigin(reqOrigin) + "/"}, nil
	}

	p, moved, wasThere, err := a.slugTarget(ctx, slug)
	if err != nil {
		return nil, err
	}
	switch {
	case moved != "":
		to := strings.Replace(u.Path, "/s/"+slug, "/s/"+url.PathEscape(moved), 1)
		return &PageHead{Status: http.StatusMovedPermanently, Location: to + q}, nil
	case p == nil && wasThere:
		return gone(http.StatusGone), nil
	case p == nil:
		return gone(http.StatusNotFound), nil
	case !p.Active:
		// a brand the store stopped (§5.4)
		return gone(http.StatusGone), nil
	}
	if old {
		// the link merchants used to share: their own page, or the store in
		// the mall while the platform has no domain for those pages; adding
		// to an order stays in the mall (web/src/router.ts oldStoreLink)
		if !u.Query().Has("append") {
			if home := a.home(p, reqOrigin); !strings.Contains(home, "/mall/s/") {
				return &PageHead{Status: http.StatusMovedPermanently, Location: strings.TrimSuffix(home, "/") + tail + q}, nil
			}
		}
		to := "/mall/s/" + url.PathEscape(p.Slug)
		if offers {
			to += "/offers"
		}
		return &PageHead{Status: http.StatusMovedPermanently, Location: to + q}, nil
	}
	return a.brandHead(p, reqOrigin, u, offers), nil
}

// brandHead is the head of a brand's page or its offers page. The page in the
// mall and the number page of a store with its own domain point at the
// brand's home (§5.2); a product (?item=), a language (?lang=) and the like
// are the same page (§5.5).
func (a *App) brandHead(p *pageBrand, reqOrigin string, u *url.URL, offers bool) *PageHead {
	h := &PageHead{Status: http.StatusOK, Canonical: a.home(p, reqOrigin)}
	switch {
	case offers:
		// changes with the offers and needs signing in to use (§5.1)
		h.Canonical, h.Robots = "", robotsNoIndexFollow
	case !p.indexable() || u.Query().Has("try"):
		h.Robots = robotsNoIndex
	}
	return h
}

// Tags are the head's tags for search engines; data-p marks them as the
// server's, which the app takes out when it goes to another page.
func (h *PageHead) Tags() string {
	var b strings.Builder
	if h.Canonical != "" {
		fmt.Fprintf(&b, "<link rel=\"canonical\" href=\"%s\" data-p />\n", html.EscapeString(h.Canonical))
	}
	if h.Robots != "" {
		fmt.Fprintf(&b, "<meta name=\"robots\" content=\"%s\" data-p />\n", html.EscapeString(h.Robots))
	}
	return b.String()
}

// InPage puts the head into the built index.html: the link preview's tags
// in place of its title, then the tags for search engines.
func (h *PageHead) InPage(index string) string {
	if h.Preview != nil {
		index = h.Preview.InPage(index)
	}
	if t := h.Tags(); t != "" {
		index = strings.Replace(index, "</head>", t+"</head>", 1)
	}
	return index
}

// ---- sitemaps (§9.1) ----

// Sitemap is the sitemap at path on host: on the mall the index of the
// mall's sitemaps, its pages and every store's home that is under the
// platform's domain (a store's own domain has its own); on a store's page
// that page. ok is false for a sitemap the host does not have.
func (a *App) Sitemap(ctx context.Context, host, reqOrigin, path string) (doc string, ok bool, err error) {
	site, err := a.SiteFor(ctx, host)
	if err != nil {
		return "", false, err
	}
	if a.SiteNoIndex() {
		if path != "/sitemap.xml" {
			return "", false, nil
		}
		return urlset(nil), true, nil
	}
	origin := a.hostOrigin(site, host, reqOrigin)
	if site.OwnSite() {
		if path != "/sitemap.xml" {
			return "", false, nil
		}
		p, err := scanPageBrand(a.DB.QueryRow(ctx, `SELECT `+pageBrandCols+` WHERE br.id=$1`, site.Store.BrandID))
		if err == ErrNotFound {
			return urlset(nil), true, nil
		}
		if err != nil {
			return "", false, err
		}
		// a number page whose store has its own domain lists nothing: the
		// domain's sitemap lists the store
		var urls []string
		if home := a.home(p, reqOrigin); p.indexable() && strings.HasPrefix(home, origin+"/") {
			urls = append(urls, home)
		}
		return urlset(urls), true, nil
	}
	switch path {
	case "/sitemap.xml":
		return sitemapIndex(origin, "/sitemap-mall.xml", "/sitemap-stores.xml"), true, nil
	case "/sitemap-mall.xml":
		return urlset([]string{origin + "/"}), true, nil
	case "/sitemap-stores.xml":
		urls, err := a.storeHomes(ctx, reqOrigin)
		if err != nil {
			return "", false, err
		}
		return urlset(urls), true, nil
	}
	return "", false, nil
}

// storeHomes are the homes of every brand search engines may list, except
// those on a store's own domain.
func (a *App) storeHomes(ctx context.Context, reqOrigin string) ([]string, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+pageBrandCols+` ORDER BY br.id LIMIT 50000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var urls []string
	for rows.Next() {
		p, err := scanPageBrand(rows)
		if err != nil {
			return nil, err
		}
		if p.indexable() && p.Domain == "" {
			urls = append(urls, a.home(p, reqOrigin))
		}
	}
	return urls, rows.Err()
}

func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func urlset(urls []string) string {
	var b strings.Builder
	b.WriteString(xml.Header + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, u := range urls {
		fmt.Fprintf(&b, "<url><loc>%s</loc></url>\n", xmlText(u))
	}
	b.WriteString("</urlset>\n")
	return b.String()
}

func sitemapIndex(origin string, paths ...string) string {
	var b strings.Builder
	b.WriteString(xml.Header + `<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, p := range paths {
		fmt.Fprintf(&b, "<sitemap><loc>%s</loc></sitemap>\n", xmlText(origin+p))
	}
	b.WriteString("</sitemapindex>\n")
	return b.String()
}
