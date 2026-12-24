package httpapi

// Search engines (docs/SEO_DESIGN.md): a public page's head and status,
// robots.txt and the sitemaps. In production Nginx sends the public pages
// here as /__page, with the address asked for in X-Original-URI, and serves
// the plain index.html when this fails or takes too long; a single binary
// with STATIC_DIR does the same in static().

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

func (s *Server) seoRoutes(r *gin.Engine) {
	// crawlers ask HEAD too
	both := func(path string, h gin.HandlerFunc) { r.GET(path, h); r.HEAD(path, h) }
	both("/__page", s.page)
	both("/robots.txt", s.robots)
	for _, p := range []string{"/sitemap.xml", "/sitemap-mall.xml", "/sitemap-stores.xml", "/sitemap-jobs.xml", "/sitemap-market.xml", "/sitemap-plaza.xml",
		"/sitemap-events.xml", "/sitemap-news.xml", "/sitemap-news-archive.xml", "/sitemap-news-pages.xml"} {
		both(p, s.sitemap)
	}
}

// the city pages (docs/SEO_DESIGN.md §8)
func (s *Server) cityRoutes(api *gin.RouterGroup) {
	api.GET("/mall/city", s.limit(s.mallLimit), s.cdnImages, s.cityPage("mall"))
	api.GET("/jobs/city", s.limit(s.mallLimit), s.cityPage("jobs"))
	// what the store's "商家" tab says first (docs/GEO_DESIGN.md §6.2, §6.3)
	api.GET("/stores/:slug/facts", s.storeFacts)
	api.GET("/market/city", s.limit(s.mallLimit), s.cdnImages, s.cityPage("market"))
	api.GET("/mall/cities", func(c *gin.Context) {
		l, err := s.App.CitiesList(c, c.Query("kind"), reqLang(c))
		reply(c, l, err)
	})
}

// the platform's page of the search engines (§13.2)
func (s *Server) seoAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/seo", s.adminSEO)
	admin.PUT("/seo", s.adminSaveSEO)
	admin.GET("/seo/inspect", s.adminInspectPage)
	admin.PUT("/seo/cities/:id", s.adminSEOCity)
	// the "AI 搜索" tab (docs/GEO_DESIGN.md §10)
	admin.GET("/seo/ai", func(c *gin.Context) {
		s.flushGeo(c)
		st, err := s.App.GeoStatus(c)
		reply(c, st, err)
	})
	// the "AI 抽查" tab (docs/GEO_DESIGN.md §8, §10)
	admin.GET("/seo/check", func(c *gin.Context) {
		v, err := s.App.GeoCheckStatus(c)
		reply(c, v, err)
	})
	admin.PUT("/seo/check", func(c *gin.Context) {
		var in app.GeoCheckSettings
		if !bind(c, &in) {
			return
		}
		v, err := s.App.SaveGeoCheckSettings(c, adminActor(c), in)
		reply(c, v, err)
	})
	admin.POST("/seo/check/run", func(c *gin.Context) {
		v, err := s.App.StartGeoCheck(c, adminActor(c))
		reply(c, v, err)
	})
	saveQuestion := func(c *gin.Context, id int64) {
		var in app.GeoQuestion
		if !bind(c, &in) {
			return
		}
		v, err := s.App.SaveGeoQuestion(c, adminActor(c), id, in)
		reply(c, v, err)
	}
	admin.POST("/seo/check/questions", func(c *gin.Context) { saveQuestion(c, 0) })
	admin.PUT("/seo/check/questions/:id", func(c *gin.Context) {
		if id, ok := idParam(c, "id"); ok {
			saveQuestion(c, id)
		}
	})
	admin.DELETE("/seo/check/questions/:id", func(c *gin.Context) {
		if id, ok := idParam(c, "id"); ok {
			v, err := s.App.DeleteGeoQuestion(c, adminActor(c), id)
			reply(c, v, err)
		}
	})
	admin.GET("/seo/check/answers/:id", func(c *gin.Context) {
		if id, ok := idParam(c, "id"); ok {
			v, err := s.App.GeoCheckAnswerOf(c, id)
			reply(c, v, err)
		}
	})
	admin.PUT("/seo/check/answers/:id/verdict", func(c *gin.Context) {
		id, ok := idParam(c, "id")
		if !ok {
			return
		}
		var in struct {
			Verdict string `json:"verdict"`
			Note    string `json:"note"`
		}
		if !bind(c, &in) {
			return
		}
		v, err := s.App.SetGeoVerdict(c, adminActor(c), id, in.Verdict, in.Note)
		reply(c, v, err)
	})
}

// flushGeo writes this process's latest counts before they are shown.
func (s *Server) flushGeo(c *gin.Context) {
	if err := s.Geo.Flush(c); err != nil {
		log.Printf("geo: flush: %v", err)
	}
}

// the store's "搜索引擎" tab (§13.1)
func (s *Server) merchantSEORoutes(auth *gin.RouterGroup) {
	auth.GET("/merchant/branches/:bid/seo", s.merchantSEO)
	auth.PUT("/merchant/branches/:bid/seo/same-as", s.saveSameAs)
	// the staff's languages and the store's features (docs/GEO_DESIGN.md §6.4)
	auth.GET("/merchant/branches/:bid/facts", s.branchFacts)
	auth.PUT("/merchant/branches/:bid/facts", s.saveBranchFacts)
}

func (s *Server) storeFacts(c *gin.Context) {
	v, err := s.App.StoreFactsOf(c, c.Param("slug"), reqLang(c))
	reply(c, v, err)
}

func (s *Server) branchFacts(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	v, err := s.App.BranchFactsOf(c, bid, reqLang(c))
	reply(c, v, err)
}

func (s *Server) saveBranchFacts(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	var in app.BranchFactsInput
	if !bind(c, &in) {
		return
	}
	if err := s.App.SaveBranchFacts(c, bid, in, staffActor(c)); err != nil {
		fail(c, err)
		return
	}
	v, err := s.App.BranchFactsOf(c, bid, reqLang(c))
	reply(c, v, err)
}

func (s *Server) merchantSEO(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	brand, _ := strconv.ParseInt(c.Query("brand"), 10, 64)
	s.flushGeo(c)
	v, err := s.App.MerchantSEOOf(c, bid, brand, pageOrigin(c))
	reply(c, v, err)
}

func (s *Server) saveSameAs(c *gin.Context) {
	bid, ok := branchScope(c, pSettings)
	if !ok {
		return
	}
	var in struct {
		BrandID int64             `json:"brand_id"`
		SameAs  map[string]string `json:"same_as"`
	}
	if !bind(c, &in) {
		return
	}
	v, err := s.App.SaveSameAs(c, bid, in.BrandID, in.SameAs)
	reply(c, gin.H{"same_as": v}, err)
}

func (s *Server) adminSEOCity(c *gin.Context) {
	id, ok := idParam(c, "id")
	if !ok {
		return
	}
	var in app.SEOCityIn
	if !bind(c, &in) {
		return
	}
	reply(c, gin.H{"ok": true}, s.App.SaveSEOCity(c, adminActor(c), id, in))
}

// cityPage answers a city page for the app: a country's cities, a city's
// stores, jobs or second-hand listings, of one kind.
func (s *Server) cityPage(kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		page := 1
		if v := c.Query("page"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				fail(c, app.ErrValidation("page"))
				return
			}
			page = n
		}
		cc, city, cat := strings.ToLower(c.Query("country")), strings.ToLower(c.Query("city")), strings.ToLower(c.Query("cat"))
		var p *app.CityPage
		var err error
		switch kind {
		case "mall":
			p, err = s.App.MallCityPage(c, cc, city, cat, page, reqLang(c))
		case "market":
			p, err = s.App.MarketCityPage(c, cc, city, cat, page, reqLang(c))
		default:
			p, err = s.App.JobsCityPage(c, cc, city, cat, page, reqLang(c))
		}
		reply(c, p, err)
	}
}

func (s *Server) adminSEO(c *gin.Context) {
	v, err := s.App.SEOStatus(c, pageOrigin(c))
	reply(c, v, err)
}

func (s *Server) adminSaveSEO(c *gin.Context) {
	var in app.SEORules
	if !bind(c, &in) {
		return
	}
	r, err := s.App.SaveSEORules(c, adminActor(c), in)
	reply(c, gin.H{"rules": r}, err)
}

// adminInspectPage shows what the server gives for an address (§13.2 看首屏):
// its status, head, structured data and first screen.
func (s *Server) adminInspectPage(c *gin.Context) {
	raw := strings.TrimSpace(c.Query("url"))
	u, err := url.Parse(raw)
	if raw == "" || err != nil {
		fail(c, app.ErrValidation("an address such as https://order.example.com/mall/ph/makati or /jobs"))
		return
	}
	origin, host := requestOrigin(c), c.Request.Host
	if u.Host != "" {
		scheme := u.Scheme
		if scheme == "" {
			scheme = "https"
		}
		origin, host = scheme+"://"+u.Host, u.Host
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	uri := path
	if u.RawQuery != "" {
		uri += "?" + u.RawQuery
	}
	out := gin.H{"url": origin + uri, "public": app.IsPublicPage(path), "private": app.PrivatePage(path)}
	if !app.IsPublicPage(path) {
		reply(c, out, nil)
		return
	}
	lang := c.Query("lang")
	if !app.IsLang(lang) {
		lang = "en"
	}
	h, err := s.App.PageHead(c, origin, host, uri, lang)
	if err != nil || h == nil {
		reply(c, out, err)
		return
	}
	ld := ""
	if h.JSONLD != nil {
		if b, err := json.MarshalIndent(h.JSONLD, "", "  "); err == nil {
			ld = string(b)
		}
	}
	alts := []gin.H{}
	for _, a := range h.Alternates {
		alts = append(alts, gin.H{"lang": a.Lang, "url": a.URL})
	}
	out["status"], out["location"], out["canonical"], out["robots"], out["lang"] = h.Status, h.Location, h.Canonical, h.Robots, h.Lang
	out["title"], out["description"], out["alternates"], out["jsonld"], out["head"], out["body"] =
		h.Title, h.Description, alts, ld, h.Tags(), h.Body
	reply(c, out, nil)
}

// keyFile is /<key>.txt, which IndexNow reads on each host to see that the
// addresses it was told of come from the site (§9.3).
var keyFile = regexp.MustCompile(`^/([0-9a-f]{32})\.txt$`)

func (s *Server) indexNowKeyFile(c *gin.Context) bool {
	m := keyFile.FindStringSubmatch(c.Request.URL.Path)
	if m == nil || s.App == nil {
		return false
	}
	if key := s.App.IndexNowKey(c); key == "" || key != m[1] {
		c.Status(http.StatusNotFound)
		return true
	}
	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(m[1]))
	return true
}

// page answers Nginx for a public page: 502 sends it back to the plain page.
func (s *Server) page(c *gin.Context) {
	uri := c.GetHeader("X-Original-URI")
	if uri == "" || uri[0] != '/' {
		uri = "/"
	}
	if !s.servePage(c, uri) {
		c.Status(http.StatusBadGateway)
	}
}

// servePage answers a public page: a redirect, or index.html with the page's
// head and status. false when there is nothing to answer with (the caller
// serves the plain page).
func (s *Server) servePage(c *gin.Context, uri string) bool {
	if s.App == nil {
		return false
	}
	origin, lang := requestOrigin(c), visitorLang(c, uri)
	key := origin + "\x00" + c.Request.Host + "\x00" + uri + "\x00" + lang
	h, ok := s.pages.get(key)
	if ok && !s.App.PageCurrent(c, h) {
		ok = false // a person changed who may see their page (review 2e50bcc M06)
	}
	if !ok {
		var err error
		if h, err = s.App.PageHead(c, origin, c.Request.Host, uri, lang); err != nil {
			log.Printf("page %s: %v", uri, err)
			return false
		}
		s.pages.put(key, h)
	}
	if h != nil && h.Status == http.StatusMovedPermanently {
		s.notePage(c, h, uri, http.StatusMovedPermanently)
		c.Header("Cache-Control", "public, max-age=3600")
		c.Redirect(http.StatusMovedPermanently, h.Location)
		return true
	}
	index, err := s.indexHTML(c)
	if err != nil {
		log.Printf("page %s: index.html: %v", uri, err)
		return false
	}
	status, page := http.StatusOK, string(index)
	robots := ""
	if h != nil {
		status, page, robots = h.Status, h.InPage(page), h.Robots
		if h.Canonical != "" {
			c.Header("Link", "<"+h.Canonical+">; rel=\"canonical\"")
		}
		if h.Lang != "" {
			c.Header("Content-Language", app.HTMLLang(h.Lang))
		}
	} else if s.App.SiteNoIndex() {
		robots = "noindex"
	}
	if robots != "" {
		c.Header("X-Robots-Tag", robots)
	}
	page = s.withBoot(c, page)
	pageHeaders(c)
	if !app.LangInPath(uri) {
		// without a language in the address, the page is in the visitor's
		c.Header("Vary", "Accept-Language, Cookie")
	}
	s.notePage(c, h, uri, status)
	c.Data(status, "text/html; charset=utf-8", []byte(page))
	return true
}

// notePage counts a page answered: a crawler's read, or a visit an AI
// assistant sent (docs/GEO_DESIGN.md §5.1, §5.2).
func (s *Server) notePage(c *gin.Context, h *app.PageHead, uri string, status int) {
	if s.Geo == nil {
		return
	}
	kind, brand := "other", int64(0)
	if h != nil {
		kind, brand = h.Kind, h.BrandID
	}
	s.Geo.NotePage(c.Request.Method, kind, brand, status, c.GetHeader("User-Agent"), c.GetHeader("Referer"), uri, c.ClientIP())
}

// withBoot puts what the app asks for before its first page into the page
// (docs/SEO_DESIGN.md §6.2): the site, so that it need not wait for /site.
func (s *Server) withBoot(c *gin.Context, page string) string {
	site, err := s.App.SiteFor(c, c.Request.Host)
	if err != nil {
		return page
	}
	site.NoIndex = s.App.SiteNoIndex()
	raw, err := json.Marshal(map[string]any{"site": site})
	if err != nil {
		return page
	}
	// json.Marshal writes <, > and & as \u003c and so on, so nothing ends the script early
	return strings.Replace(page, "</head>", `<script type="application/json" id="boot">`+string(raw)+"</script></head>", 1)
}

// visitorLang is the language a page without one in its address is shown
// in, by index.html's rules: the link's ?lang=, the cookie the visitor's
// choice is kept in, the browser's languages, else English.
func visitorLang(c *gin.Context, uri string) string {
	if u, err := url.Parse(uri); err == nil {
		if l := u.Query().Get("lang"); app.IsLang(l) {
			return l
		}
	}
	if l, err := c.Cookie("lang"); err == nil && app.IsLang(l) {
		return l
	}
	if l := app.LangFromHeader(c.GetHeader("Accept-Language")); l != "" {
		return l
	}
	return "en"
}

// pageHeaders are those of every page of the app: never kept (a new build
// names its files anew, PR #66), and no address with a token in it given
// away to other sites.
func pageHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-cache")
	c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
}

func (s *Server) robots(c *gin.Context) {
	txt, err := s.App.Robots(c, c.Request.Host, requestOrigin(c))
	if err != nil {
		s.Geo.NoteCrawl("robots", http.StatusInternalServerError, c.GetHeader("User-Agent"))
		fail(c, err)
		return
	}
	s.Geo.NoteCrawl("robots", http.StatusOK, c.GetHeader("User-Agent"))
	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(txt))
}

func (s *Server) sitemap(c *gin.Context) {
	path := c.Request.URL.Path
	if c.Request.URL.RawQuery != "" {
		path += "?" + c.Request.URL.RawQuery
	}
	doc, ok, err := s.App.Sitemap(c, c.Request.Host, requestOrigin(c), path)
	ua := c.GetHeader("User-Agent")
	if err != nil {
		s.Geo.NoteCrawl("sitemap", http.StatusInternalServerError, ua)
		fail(c, err)
		return
	}
	if !ok {
		s.Geo.NoteCrawl("sitemap", http.StatusNotFound, ua)
		c.Status(http.StatusNotFound)
		return
	}
	s.Geo.NoteCrawl("sitemap", http.StatusOK, ua)
	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "application/xml; charset=utf-8", []byte(doc))
}

// ---- what was read for a page ----

// pageCache keeps the head of each public page a minute, so that a crawler
// reading many pages at once, or a link shared in a large group, reads the
// database once a minute per page; a store's change shows within the minute.
// The page is put together with the current index.html every time.
type pageCache struct {
	mu  sync.Mutex
	ttl time.Duration
	m   map[string]cachedPage
}

type cachedPage struct {
	h  *app.PageHead
	at time.Time
}

// pageCacheMax is how many pages are kept; past it the cache starts over.
const pageCacheMax = 5000

// newPageCache keeps pages for PAGE_CACHE_SECONDS; "" (a test's server) keeps none.
func newPageCache(seconds string) *pageCache {
	n, err := strconv.Atoi(strings.TrimSpace(seconds))
	if err != nil || n < 0 {
		n = 0
	}
	return &pageCache{ttl: time.Duration(n) * time.Second, m: map[string]cachedPage{}}
}

func (pc *pageCache) get(key string) (*app.PageHead, bool) {
	if pc == nil || pc.ttl == 0 {
		return nil, false
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	x, ok := pc.m[key]
	if !ok || time.Since(x.at) >= pc.ttl {
		return nil, false
	}
	return x.h, true
}

func (pc *pageCache) put(key string, h *app.PageHead) {
	if pc == nil || pc.ttl == 0 {
		return
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if len(pc.m) >= pageCacheMax {
		pc.m = map[string]cachedPage{}
	}
	pc.m[key] = cachedPage{h: h, at: time.Now()}
}

// ---- the built index.html ----

// pageTemplate keeps the index.html fetched from the web server for a few
// seconds, so that the pages are always of the build Nginx is serving.
// One request fetches at a time, outside the lock; the others serve the copy
// meanwhile, or wait for it when there is none. A fetch that failed is
// tried again a period later, not on every page (review 5b80f72 B32-5).
type pageTemplate struct {
	mu    sync.Mutex
	body  []byte
	etag  string
	at    time.Time     // the copy last confirmed
	tried time.Time     // the last fetch, whatever came of it
	err   error         // what the last fetch failed with
	busy  chan struct{} // closed when the fetch under way is done
}

const (
	// templateFresh is short: after the web server is updated, a page
	// must not point at the scripts of the build before for long (PR #66)
	templateFresh = time.Second
	// templateStale is how long a copy still serves while the web server
	// does not answer.
	templateStale = 10 * time.Minute
)

var templateClient = &http.Client{Timeout: 2 * time.Second}

// indexHTML is the built index.html: STATIC_DIR's, else the web server's
// (PAGE_TEMPLATE_URL, http://web/index.html inside Docker).
func (s *Server) indexHTML(ctx context.Context) ([]byte, error) {
	if dir := s.Cfg.StaticDir; dir != "" {
		return os.ReadFile(filepath.Join(dir, "index.html"))
	}
	src := s.Cfg.PageTemplateURL
	if src == "" {
		src = "http://web/index.html"
	}
	t := s.template
	t.mu.Lock()
	// fetched a moment ago: that answer stands
	if !t.tried.IsZero() && time.Since(t.tried) < templateFresh {
		defer t.mu.Unlock()
		return t.answer()
	}
	if wait := t.busy; wait != nil {
		// another request is fetching: a copy serves, else wait for it
		if body, err := t.answer(); err == nil {
			t.mu.Unlock()
			return body, nil
		}
		t.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.answer()
	}
	done := make(chan struct{})
	t.busy = done
	etag := t.etag
	t.mu.Unlock()
	// the page that fetches may go away; the others still wait for it
	body, newTag, err := fetchTemplate(context.WithoutCancel(ctx), src, etag)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.busy, t.tried, t.err = nil, time.Now(), err
	close(done)
	switch {
	case err == nil && body == nil: // not modified
		t.at = t.tried
	case err == nil:
		t.body, t.etag, t.at = body, newTag, t.tried
	case t.body != nil && time.Since(t.at) < templateStale:
		log.Printf("index.html from %s: %v (an older copy serves)", src, err)
	}
	return t.answer()
}

// answer is what the last fetch left: the copy, while the web server answers
// or it is not too old; else why not.
func (t *pageTemplate) answer() ([]byte, error) {
	if t.body != nil && (t.err == nil || time.Since(t.at) < templateStale) {
		return t.body, nil
	}
	if t.err != nil {
		return nil, t.err
	}
	return nil, errors.New("index.html not fetched yet")
}

// fetchTemplate reads index.html; nil body when it has not changed since etag.
func fetchTemplate(ctx context.Context, src, etag string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return nil, "", err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := templateClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		if etag == "" {
			return nil, "", errors.New("not modified without an etag")
		}
		return nil, etag, nil
	case http.StatusOK:
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return nil, "", err
		}
		return b, resp.Header.Get("ETag"), nil
	}
	return nil, "", fmt.Errorf("status %d", resp.StatusCode)
}

// privateHeaders keep search engines off a private page (docs/SEO_DESIGN.md
// §9.2); robots.txt asks them not to come at all.
func privateHeaders(c *gin.Context) {
	if app.PrivatePage(c.Request.URL.Path) {
		c.Header("X-Robots-Tag", "noindex, nofollow")
	}
}
