package httpapi

import (
	"bytes"
	"regexp"
	"strconv"

	"github.com/gin-gonic/gin"
)

// What customers read (a store's page, the marketplace) names pictures kept
// in the object store by their CDN address, so the browser fetches them
// there without asking this server first. Everything else keeps the address
// /api/v1/images/<token>, which leads to the same place and is what a form
// saves back (docs/OBJECT_STORAGE_DESIGN.md §4.4).

// a picture in the object store has a token of 32 characters; one in the
// database has 24 and is served here
var storedImage = regexp.MustCompile(`"/api/v1/images/([0-9a-f]{32})"`)

type bufferedWriter struct {
	gin.ResponseWriter
	buf bytes.Buffer
}

func (w *bufferedWriter) Write(p []byte) (int, error)       { return w.buf.Write(p) }
func (w *bufferedWriter) WriteString(s string) (int, error) { return w.buf.WriteString(s) }

func (s *Server) cdnImages(c *gin.Context) {
	base := s.App.CDNImages()
	if base == "" {
		c.Next()
		return
	}
	w := &bufferedWriter{ResponseWriter: c.Writer}
	c.Writer = w
	c.Next()
	body := w.buf.Bytes()
	if bytes.Contains(body, []byte(`"/api/v1/images/`)) {
		body = storedImage.ReplaceAll(body, []byte(`"`+base+`$1.jpg"`))
	}
	w.ResponseWriter.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.ResponseWriter.Write(body)
}

// cdnToRead is cdnImages for a page its writer also changes from: with
// ?edit=1 the addresses stay as they are saved back.
func (s *Server) cdnToRead(c *gin.Context) {
	if c.Query("edit") != "1" {
		s.cdnImages(c)
	}
}
