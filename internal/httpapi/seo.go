package httpapi

// Search engines (docs/SEO_DESIGN.md): a public page's head and status,
// robots.txt and the sitemaps. In production Nginx sends the public pages
// here as /__page, with the address asked for in X-Original-URI, and serves
// the plain index.html when this fails or takes too long; a single binary
// with STATIC_DIR does the same in static().

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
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
	for _, p := range []string{"/sitemap.xml", "/sitemap-mall.xml", "/sitemap-stores.xml"} {
		both(p, s.sitemap)
	}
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
	h, err := s.App.PageHead(c, pageOrigin(c), c.Request.Host, uri, previewLang(c, uri))
	if err != nil {
		log.Printf("page %s: %v", uri, err)
		return false
	}
	if h != nil && h.Status == http.StatusMovedPermanently {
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
	} else if s.App.SiteNoIndex() {
		robots = "noindex"
	}
	if robots != "" {
		c.Header("X-Robots-Tag", robots)
	}
	pageHeaders(c)
	c.Data(status, "text/html; charset=utf-8", []byte(page))
	return true
}

// pageHeaders are those of every page of the app: never kept (a new build
// names its files anew, PR #66), and no address with a token in it given
// away to other sites.
func pageHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-cache")
	c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
}

func (s *Server) robots(c *gin.Context) {
	txt, err := s.App.Robots(c, c.Request.Host, pageOrigin(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(txt))
}

func (s *Server) sitemap(c *gin.Context) {
	doc, ok, err := s.App.Sitemap(c, c.Request.Host, pageOrigin(c), c.Request.URL.Path)
	if err != nil {
		fail(c, err)
		return
	}
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "application/xml; charset=utf-8", []byte(doc))
}

// ---- the built index.html ----

// pageTemplate keeps the index.html fetched from the web server for a few
// seconds, so that the pages are always of the build Nginx is serving.
type pageTemplate struct {
	mu   sync.Mutex
	body []byte
	etag string
	at   time.Time
}

const (
	templateFresh = 10 * time.Second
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
	defer t.mu.Unlock()
	if t.body != nil && time.Since(t.at) < templateFresh {
		return t.body, nil
	}
	body, etag, err := fetchTemplate(ctx, src, t.etag)
	switch {
	case err == nil && body == nil: // not modified
		t.at = time.Now()
	case err == nil:
		t.body, t.etag, t.at = body, etag, time.Now()
	case t.body != nil && time.Since(t.at) < templateStale:
		log.Printf("index.html from %s: %v (an older copy serves)", src, err)
	default:
		return nil, err
	}
	return t.body, nil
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
