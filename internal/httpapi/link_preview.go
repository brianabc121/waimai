package httpapi

// Link previews (docs/CARD_MESSAGE_DESIGN.md §7.3, §13.5). A store's pages
// carry the preview's tags in their head for everyone, people, chat apps and
// search engines alike (servePage in seo.go, docs/SEO_DESIGN.md §6.4);
// /link-preview answers with the tags alone.

import (
	"net/http"
	"net/url"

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
	p, err := s.App.LinkPreview(c, requestOrigin(c), c.Request.Host, uri, lang)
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
		p = &app.LinkPreview{Title: "外卖点餐", URL: requestOrigin(c) + uri}
	}
	c.Header("Cache-Control", "public, max-age=300")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(p.Page(lang)))
}
