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
var privatePage = regexp.MustCompile(`^/(merchant|admin|kitchen|work|rider|login|signup|account|me|messages|orders|checkout|o|t|q|screen|ipad|chat|g|groups|ticket)(/|$)|^/(mall/)?s/[^/]+/checkout|^/market/(new|[0-9]+/edit)(/|$)|^/plaza/(write|edit)(/|$)`)

func PrivatePage(path string) bool {
	_, rest := splitLang(path)
	return privatePage.MatchString(rest)
}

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
	var b strings.Builder
	b.WriteString("User-agent: *\nDisallow: /api/\nDisallow: /internal/\n")
	// the private pages, also under a language (/th/checkout): a page opened
	// in a language keeps it as the visitor goes on
	for _, l := range append([]string{""}, pageLangs...) {
		for _, x := range robotsPrivate {
			if l != "" {
				x = "/" + l + x
			}
			b.WriteString("Disallow: " + x + "\n")
		}
	}
	b.WriteString("Allow: /\n\nSitemap: " + a.hostOrigin(site, host, reqOrigin) + "/sitemap.xml\n")
	return b.String(), nil
}

// robotsPrivate are privatePage as robots.txt writes it.
var robotsPrivate = []string{"/merchant", "/admin", "/kitchen", "/work", "/rider", "/login", "/signup", "/account/", "/me$", "/me/", "/messages",
	"/orders", "/checkout", "/mall/s/*/checkout", "/s/*/checkout", "/o/", "/t/", "/q/", "/screen", "/ipad", "/chat/", "/g/", "/groups/",
	"/ticket/", "/market/new", "/market/*/edit", "/plaza/write", "/plaza/edit/"}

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

const (
	pageBrandSel = `br.id, br.slug, br.store_no, br.is_main, br.status = 'active', b.opened_at IS NULL, m.status = 'suspended',
	COALESCE((SELECT d.domain FROM branch_domains d WHERE d.branch_id = b.id AND d.status = 'active' AND d.domain <> ''
		ORDER BY d.verified_at NULLS LAST, d.id LIMIT 1), '')`
	pageBrandFrom = `FROM brands br JOIN branches b ON b.id = br.branch_id AND b.deleted_at IS NULL
	JOIN merchants m ON m.id = b.merchant_id AND m.deleted_at IS NULL`
	pageBrandCols = pageBrandSel + "\n\t" + pageBrandFrom
)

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
