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
	"strconv"
	"strings"
	"sync"
	"time"
)

// SiteNoIndex says the whole site keeps out of search engines: SEO_NOINDEX
// is true, or it is not set and the site has no public address (a test or
// demo site, whose data must never be found; §13.2), or the platform turned
// the switch on its page.
func (a *App) SiteNoIndex() bool {
	return a.envNoIndex() || a.seoNoIndexSaved()
}

// envNoIndex: the server's own settings keep the site out, whatever the
// platform's switch says (SEO_NOINDEX, or no PUBLIC_BASE_URL when it is
// not set).
func (a *App) envNoIndex() bool {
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
// a token in its address; and whom one follows: 关注, its lists and a
// person's lists (docs/FOLLOW_DESIGN.md GS87). deploy/nginx.conf has the same list.
var privatePage = regexp.MustCompile(`^/(merchant|admin|kitchen|work|rider|login|signup|account|me|messages|orders|checkout|o|t|q|screen|ipad|chat|g|j|groups|ticket|go|group-orders|pay|tg)(/|$)|^/(mall/)?s/[^/]+/checkout|^/market/(new|[0-9]+/edit)(/|$)|^/plaza/(write|edit|following)(/|$)|^/events/(new|[A-Za-z0-9]{8}/(edit|manage))(/|$)|^/homes/(new|wanted|[A-Za-z0-9]{8}/edit)(/|$)|^/u/[^/]+/follows(/|$)|^/news/preview/|^/directory/(new|search|[A-Za-z0-9]{8}/edit)(/|$)`)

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
	rules, err := a.seoRules(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	// the AI crawlers the platform keeps off (§9.5): a crawler named here
	// reads only its own group
	for _, kind := range []string{"search", "training"} {
		if (kind == "search" && rules.AISearch) || (kind == "training" && rules.AITraining) {
			continue
		}
		for _, bot := range aiBots[kind] {
			b.WriteString("User-agent: " + bot + "\n")
		}
		b.WriteString("Disallow: /\n\n")
	}
	// what the pages may be used for (docs/GEO_DESIGN.md §5.5)
	b.WriteString("User-agent: *\n" + contentSignal(rules) + "\nDisallow: /api/\nDisallow: /internal/\n")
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

// robotsPrivate are privatePage as robots.txt writes it. Not /pay/: chat apps
// that obey robots.txt read a payment link for its preview
// (docs/PAY_FOR_ME_DESIGN.md §4); the page itself says noindex.
// A word that is also the start of a public page (/me and /media, /o and
// /orders) is written twice: the page itself ($) and what is under it (/).
var robotsPrivate = []string{"/merchant", "/admin", "/kitchen", "/work", "/rider", "/login", "/signup", "/account$", "/account/", "/me$", "/me/", "/messages",
	"/orders", "/checkout", "/mall/s/*/checkout", "/s/*/checkout", "/o$", "/o/", "/t$", "/t/", "/q$", "/q/", "/screen", "/ipad", "/chat$", "/chat/",
	"/g$", "/g/", "/j$", "/j/", "/groups$", "/groups/", "/ticket$", "/ticket/", "/go$", "/go/", "/group-orders", "/tg$", "/tg/", "/market/new", "/market/*/edit", "/plaza/write", "/plaza/edit$", "/plaza/edit/",
	"/events/new", "/events/*/edit", "/events/*/manage",
	"/plaza/following$", "/plaza/following/", "/u/*/follows$", "/u/*/follows/",
	"/homes/new", "/homes/*/edit", "/homes/wanted",
	"/news/preview/", "/directory/new", "/directory/search", "/directory/*/edit"}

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
	// HireOnly: a merchant who only hires (docs/OPEN_HIRING_DESIGN.md §10):
	// it never opens, and its small page is listed all the same
	HireOnly bool
	// HomesOnly: a real estate agent (docs/HOMES_DESIGN.md FY55, §23.9): it
	// never opens either, and its page of homes is listed
	HomesOnly bool
}

const (
	pageBrandSel = `br.id, br.slug, br.store_no, br.is_main, br.status = 'active', b.opened_at IS NULL, m.status = 'suspended',
	COALESCE((SELECT d.domain FROM branch_domains d WHERE d.branch_id = b.id AND d.status = 'active' AND d.domain <> ''
		ORDER BY d.verified_at NULLS LAST, d.id LIMIT 1), ''), 'hire' = ANY (b.service_modes), 'homes' = ANY (b.service_modes)`
	pageBrandFrom = `FROM brands br JOIN branches b ON b.id = br.branch_id AND b.deleted_at IS NULL
	JOIN merchants m ON m.id = b.merchant_id AND m.deleted_at IS NULL`
	pageBrandCols = pageBrandSel + "\n\t" + pageBrandFrom
)

// dest is where pageBrandSel's columns are read into, then the more.
func (p *pageBrand) dest(more ...any) []any {
	return append([]any{&p.ID, &p.Slug, &p.StoreNo, &p.Main, &p.Active, &p.Preparing, &p.Suspended, &p.Domain, &p.HireOnly, &p.HomesOnly}, more...)
}

func scanPageBrand(r interface{ Scan(...any) error }) (*pageBrand, error) {
	var p pageBrand
	if err := r.Scan(p.dest()...); err != nil {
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
// listed: it is found again when it opens. A merchant who only hires is
// listed (docs/OPEN_HIRING_DESIGN.md §10), and so is a real estate agent
// (docs/HOMES_DESIGN.md §23.9).
func (p *pageBrand) indexable() bool {
	return p.Active && (!p.Preparing || p.HireOnly || p.HomesOnly) && !p.Suspended
}

// sells says the brand sells or books something: it is in the lists of
// stores (a city's, a brand's outlets); one only hiring or listing homes is not.
func (p *pageBrand) sells() bool { return !p.HireOnly && !p.HomesOnly }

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
// engines at (StoreShell sets it as the page's canonical address).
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
// mall's sitemaps, its pages and cities, every store's home that is under
// the platform's domain (a store's own domain has its own) and the jobs; on
// a store's page that page. ok is false for a sitemap the host does not
// have. Each address comes in every language search engines are given,
// with when it last changed.
func (a *App) Sitemap(ctx context.Context, host, reqOrigin, path string) (doc string, ok bool, err error) {
	ctx = withCityMemo(ctx)
	// the news archive is one sitemap a month: ?m=2026-11 (NEWS_DESIGN §10)
	path, query, _ := strings.Cut(path, "?")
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
		if site.Store.BrandID == 0 {
			return urlset(nil), true, nil
		}
		list, err := a.storeHomes(ctx, reqOrigin, site.Store.BrandID)
		if err != nil {
			return "", false, err
		}
		// a number page whose store has its own domain lists nothing: the
		// domain's sitemap lists the store
		var urls []smURL
		for _, u := range list {
			if strings.HasPrefix(u.Loc, origin+"/") {
				urls = append(urls, u)
			}
		}
		return urlset(urls), true, nil
	}
	if strings.HasPrefix(path, "/sitemap-news") {
		q, _ := url.ParseQuery(query)
		return a.newsSitemaps(ctx, origin, path, q.Get("m"))
	}
	if path == "/sitemap.xml" {
		news, err := a.newsSitemapPaths(ctx)
		if err != nil {
			return "", false, err
		}
		// a sitemap of more than 50,000 addresses goes on in ?p=2 and on
		// (review 5b80f72 B28a-9)
		var paths []string
		for _, sp := range mallSitemaps {
			pages, err := a.sitemapPageCount(ctx, sp, origin, reqOrigin)
			if err != nil {
				return "", false, err
			}
			paths = append(paths, sp)
			for n := 2; n <= pages; n++ {
				paths = append(paths, sp+"?p="+strconv.Itoa(n))
			}
		}
		return sitemapIndex(origin, append(paths, news...)...), true, nil
	}
	urls, ok, err := a.mallSitemap(ctx, path, origin, reqOrigin)
	if err != nil || !ok {
		return "", false, err
	}
	q, _ := url.ParseQuery(query)
	n := 1
	if v := q.Get("p"); v != "" {
		if n, err = strconv.Atoi(v); err != nil {
			return "", false, nil
		}
	}
	pages := sitemapPages(urls)
	if n < 1 || n > len(pages) {
		return "", false, nil
	}
	return urlset(pages[n-1]), true, nil
}

// mallSitemaps are the mall's sitemaps but the news's.
var mallSitemaps = []string{"/sitemap-mall.xml", "/sitemap-stores.xml", "/sitemap-jobs.xml", "/sitemap-market.xml", "/sitemap-plaza.xml", "/sitemap-events.xml", "/sitemap-homes.xml", fxSitemapPath, "/sitemap-directory.xml"}

// SitemapPaths are the sitemaps there are: the mall's, the news's, and the
// index of them all. The server answers these; with a list of its own it
// had none at the rates' (review bea0966 B25…B32-2).
func SitemapPaths() []string {
	return append([]string{"/sitemap.xml", "/sitemap-news.xml", "/sitemap-news-archive.xml", "/sitemap-news-pages.xml"}, mallSitemaps...)
}

// mallSitemap is what a sitemap of the mall lists; ok is false for another path.
func (a *App) mallSitemap(ctx context.Context, path, origin, reqOrigin string) ([]smURL, bool, error) {
	var urls []smURL
	var err error
	switch path {
	case "/sitemap-mall.xml":
		urls, err = a.mallURLs(ctx, origin)
	case "/sitemap-stores.xml":
		var list, brands []smURL
		if list, err = a.storeHomes(ctx, reqOrigin, 0); err != nil {
			return nil, true, err
		}
		for _, u := range list {
			if !u.own {
				urls = append(urls, u)
			}
		}
		// the head office brands' pages (docs/CHAIN_DESIGN.md §8.3)
		brands, err = a.brandURLs(ctx, reqOrigin)
		urls = append(urls, brands...)
	case "/sitemap-jobs.xml":
		urls, err = a.jobURLs(ctx, origin)
	case "/sitemap-market.xml":
		urls, err = a.marketURLs(ctx, origin)
	case "/sitemap-plaza.xml":
		urls, err = a.plazaURLs(ctx, origin)
	case "/sitemap-events.xml":
		// 活动召集 (docs/MEETUP_DESIGN.md HZ68)
		urls, err = a.eventURLs(ctx, origin)
	case "/sitemap-homes.xml":
		// 房屋 (docs/HOMES_DESIGN.md FY73)
		urls, err = a.houseURLs(ctx, origin)
	case fxSitemapPath:
		// 汇率 (docs/EXCHANGE_RATE_DESIGN.md §14)
		urls, err = a.fxSitemapURLs(ctx, origin)
	case "/sitemap-directory.xml":
		// 黄页 (docs/YELLOW_PAGES_DESIGN.md HY63)
		urls, err = a.ypURLs(ctx, origin)
	default:
		return nil, false, nil
	}
	return urls, true, err
}

// sitemapMax is the most addresses a sitemap has (sitemaps.org).
var sitemapMax = 50000

// sitemapCounts: how many pages each sitemap had, for the index, which is
// asked for as often as the sitemaps and need not read them all each time
// (a page more or less for ten minutes does no harm).
var sitemapCounts = struct {
	sync.Mutex
	m map[string]sitemapCount
}{m: map[string]sitemapCount{}}

type sitemapCount struct {
	n  int
	at time.Time
}

func (a *App) sitemapPageCount(ctx context.Context, path, origin, reqOrigin string) (int, error) {
	key := origin + path
	sitemapCounts.Lock()
	c, ok := sitemapCounts.m[key]
	sitemapCounts.Unlock()
	if ok && time.Since(c.at) < 10*time.Minute {
		return c.n, nil
	}
	urls, _, err := a.mallSitemap(ctx, path, origin, reqOrigin)
	if err != nil {
		return 0, err
	}
	n := len(sitemapPages(urls))
	sitemapCounts.Lock()
	sitemapCounts.m[key] = sitemapCount{n, time.Now()}
	sitemapCounts.Unlock()
	return n, nil
}

// sitemapPages cuts urls into sitemaps of sitemapMax addresses at most,
// each of an address's languages counted (urlset writes one <url> each);
// one page at least, empty or not.
func sitemapPages(urls []smURL) [][]smURL {
	var pages [][]smURL
	var cur []smURL
	n := 0
	for _, u := range urls {
		k := 1
		for _, x := range u.Alts {
			if x.URL != u.Loc {
				k++
			}
		}
		if n+k > sitemapMax && len(cur) > 0 {
			pages, cur, n = append(pages, cur), nil, 0
		}
		cur, n = append(cur, u), n+k
	}
	if len(cur) > 0 || len(pages) == 0 {
		pages = append(pages, cur)
	}
	return pages
}

// smURL is a page in a sitemap: its address, when it last changed, and
// its addresses in the languages search engines are given.
type smURL struct {
	Loc     string
	LastMod *time.Time
	Alts    []PageAlt
	own     bool // on a store's own domain
}

// storeHomes are the homes of the brands search engines may list (one
// brand, or 0 for all).
func (a *App) storeHomes(ctx context.Context, reqOrigin string, brandID int64) ([]smURL, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+pageBrandSel+`, coalesce(b.country_code, ''), b.menu_langs_off,
			(SELECT c.changed_at FROM seo_page_changes c WHERE c.branch_id = b.id)
		`+pageBrandFrom+` WHERE $1 = 0 OR br.id = $1 ORDER BY br.id LIMIT 50000`, brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var urls []smURL
	for rows.Next() {
		var p pageBrand
		var country string
		var off []string
		var changed *time.Time
		if err := rows.Scan(p.dest(&country, &off, &changed)...); err != nil {
			return nil, err
		}
		if !p.Main {
			p.Domain = "" // as scanPageBrand
		}
		if !p.indexable() {
			continue
		}
		home := a.home(&p, reqOrigin)
		urls = append(urls, smURL{Loc: home, LastMod: changed, Alts: alternates(home, indexLangs([]string{country}, off)), own: p.Domain != ""})
	}
	return urls, rows.Err()
}

// mallURLs are the mall's home, its countries, its cities and its cities'
// kinds of store that search engines are given (§8.3).
func (a *App) mallURLs(ctx context.Context, origin string) ([]smURL, error) {
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	cities, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	kinds, err := a.cityStoreKinds(ctx, 0)
	if err != nil {
		return nil, err
	}
	cats, err := mallCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	later := func(x, y *time.Time) *time.Time {
		if x == nil || (y != nil && y.After(*x)) {
			return y
		}
		return x
	}
	home := smURL{Loc: origin + "/"}
	var countries []string
	var places []smURL
	country := 0 // the country's entry in places, of the cities after it too
	for _, c := range cities {
		if !c.listed(rules) {
			continue
		}
		langs := indexLangs([]string{c.Country}, nil)
		if n := len(countries); n == 0 || countries[n-1] != c.Country {
			countries = append(countries, c.Country)
			u := origin + cityPath("mall", c.Country, "", "")
			country = len(places)
			places = append(places, smURL{Loc: u, Alts: alternates(u, langs)})
		}
		places[country].LastMod = later(places[country].LastMod, c.Changed)
		home.LastMod = later(home.LastMod, c.Changed)
		u := origin + cityPath("mall", c.Country, c.Slug, "")
		places = append(places, smURL{Loc: u, LastMod: c.Changed, Alts: alternates(u, langs)})
		for _, k := range cats {
			if n := kinds[c.ID][k.Code]; n.N >= rules.CityStores {
				u := origin + cityPath("mall", c.Country, c.Slug, k.Code)
				places = append(places, smURL{Loc: u, LastMod: n.Changed, Alts: alternates(u, langs)})
			}
		}
	}
	home.Alts = alternates(home.Loc, indexLangs(countries, nil))
	// 寄快递 (docs/PARCEL_DESIGN.md §4.1): the comparison and each country with forwarders
	ship, err := shipCountries(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if len(ship) > 0 {
		codes := []string{}
		for _, c := range ship {
			codes = append(codes, c.Code)
			u := origin + "/ship/" + strings.ToLower(c.Code)
			places = append(places, smURL{Loc: u, Alts: alternates(u, indexLangs([]string{c.Code}, nil))})
		}
		places = append(places, smURL{Loc: origin + "/ship", Alts: alternates(origin+"/ship", indexLangs(codes, nil))})
	}
	// 到店服务 (seo_services.go), while there is a store to book
	services, in, err := a.serviceStores(ctx, 1, "")
	if err != nil {
		return nil, err
	}
	if len(services) > 0 {
		places = append(places, smURL{Loc: origin + "/services", Alts: alternates(origin+"/services", indexLangs(in, nil))})
	}
	return append([]smURL{home}, places...), nil
}

// jobURLs are the jobs channel, the cities' jobs pages and the open jobs
// (§8.9).
func (a *App) jobURLs(ctx context.Context, origin string) ([]smURL, error) {
	rules, err := a.seoRules(ctx)
	if err != nil {
		return nil, err
	}
	off, err := a.jobsOffCountries(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT j.id, j.lang, j.seo_at, coalesce(b.country_code, '')`+jobFromSQL+`WHERE `+jobLiveSQL+`
		ORDER BY j.id DESC LIMIT 40000`, off)
	if err != nil {
		return nil, err
	}
	var jobs []smURL
	var latest *time.Time
	countries := map[string]bool{}
	for rows.Next() {
		var id int64
		var lang, country string
		var at time.Time
		if err := rows.Scan(&id, &lang, &at, &country); err != nil {
			rows.Close()
			return nil, err
		}
		if !IsLang(lang) {
			lang = ""
		}
		if latest == nil || at.After(*latest) {
			latest = &at
		}
		countries[country] = true
		jobs = append(jobs, smURL{Loc: langURL(origin+fmt.Sprintf("/jobs/%d", id), lang), LastMod: &at})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var urls []smURL
	if len(jobs) >= 3 {
		var cs []string
		for c := range countries {
			cs = append(cs, c)
		}
		u := origin + "/jobs"
		urls = append(urls, smURL{Loc: u, LastMod: latest, Alts: alternates(u, indexLangs(cs, nil))})
	}
	cities, err := a.seoCities(ctx, "")
	if err != nil {
		return nil, err
	}
	kinds, err := a.cityJobKinds(ctx, 0)
	if err != nil {
		return nil, err
	}
	codes, err := a.jobCodes(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range cities {
		if !c.jobsListed(rules) {
			continue
		}
		langs := indexLangs([]string{c.Country}, nil)
		u := origin + cityPath("jobs", c.Country, c.Slug, "")
		var at *time.Time
		for _, n := range kinds[c.ID] {
			if at == nil || (n.Changed != nil && n.Changed.After(*at)) {
				at = n.Changed
			}
		}
		urls = append(urls, smURL{Loc: u, LastMod: at, Alts: alternates(u, langs)})
		for _, code := range codes {
			if n := kinds[c.ID][code]; n.N >= rules.JobsCity {
				u := origin + cityPath("jobs", c.Country, c.Slug, code)
				urls = append(urls, smURL{Loc: u, LastMod: n.Changed, Alts: alternates(u, langs)})
			}
		}
	}
	return append(urls, jobs...), nil
}

func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// urlset is a sitemap. A page in several languages is listed once in
// each, every entry naming all of them (hreflang in sitemaps).
func urlset(urls []smURL) string {
	var b strings.Builder
	b.WriteString(xml.Header + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">` + "\n")
	entry := func(loc string, u smURL) {
		fmt.Fprintf(&b, "<url><loc>%s</loc>", xmlText(loc))
		if u.LastMod != nil {
			fmt.Fprintf(&b, "<lastmod>%s</lastmod>", u.LastMod.UTC().Format(time.RFC3339))
		}
		for _, x := range u.Alts {
			fmt.Fprintf(&b, `<xhtml:link rel="alternate" hreflang="%s" href="%s"/>`, xmlText(x.Lang), xmlText(x.URL))
		}
		b.WriteString("</url>\n")
	}
	for _, u := range urls {
		entry(u.Loc, u)
		for _, x := range u.Alts {
			if x.URL != u.Loc {
				entry(x.URL, u)
			}
		}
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
