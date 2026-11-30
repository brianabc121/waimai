package httpapi

// Link previews (docs/CARD_MESSAGE_DESIGN.md §7.3, §13.5). In production
// Nginx serves the pages and sends only link readers (WhatsApp, LINE,
// Telegram, Messenger, Slack…) of a store's pages here, with the address they
// asked for in X-Original-URI; a single binary with STATIC_DIR puts the tags
// into index.html itself.

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// previewLang is the language of the preview's few words: the link's ?lang=,
// then the reader's languages, else English.
func previewLang(c *gin.Context, uri string) string {
	if u, err := url.Parse(uri); err == nil {
		if l := u.Query().Get("lang"); app.IsLang(l) {
			return l
		}
	}
	if l := app.LangFromHeader(c.GetHeader("Accept-Language")); l != "" {
		return l
	}
	return "en"
}

func (s *Server) preview(c *gin.Context, uri string) (*app.LinkPreview, string) {
	lang := previewLang(c, uri)
	p, err := s.App.LinkPreview(c, pageOrigin(c), c.Request.Host, uri, lang)
	if err != nil {
		return nil, lang
	}
	return p, lang
}

// linkPreview answers a link reader: a page of tags and a link.
func (s *Server) linkPreview(c *gin.Context) {
	uri := c.GetHeader("X-Original-URI")
	if uri == "" {
		uri = c.Query("u")
	}
	if uri == "" || uri[0] != '/' {
		uri = "/"
	}
	p, lang := s.preview(c, uri)
	if p == nil {
		// not a store's page (or one that is gone): the site's own title
		p = &app.LinkPreview{Title: "外卖点餐", URL: pageOrigin(c) + uri}
	}
	c.Header("Cache-Control", "public, max-age=300")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(p.Page(lang)))
}

// indexWithPreview is index.html with a store page's preview in its head;
// false when the page has none.
func (s *Server) indexWithPreview(c *gin.Context, dir string) ([]byte, bool) {
	// a server that only serves the pages (no app behind it) has nothing to add
	if s.App == nil || !app.IsLinkPage(c.Request.URL.Path) {
		return nil, false
	}
	p, _ := s.preview(c, c.Request.URL.RequestURI())
	if p == nil {
		return nil, false
	}
	b, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		return nil, false
	}
	return []byte(p.InPage(string(b))), true
}
