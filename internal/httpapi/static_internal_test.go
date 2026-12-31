package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/config"
)

// After an update an open page asks for an older build's file name: that
// must be a 404 (so the page knows to reload), not index.html.
func TestStaticCaching(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>page</html>"), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "OrderView-new.js"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "assets", "core.js"), []byte("core"), 0o644)
	os.WriteFile(filepath.Join(dir, "sw.js"), []byte("sw"), 0o644)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	(&Server{Cfg: config.Config{StaticDir: dir}}).static(r)
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w
	}
	for _, c := range []struct {
		path, cache string
		code        int
	}{
		{"/o/abc", "no-cache", 200},
		{"/", "no-cache", 200},
		{"/sw.js", "no-cache", 200},
		{"/assets/core.js", "no-cache", 200}, // the same name in every build (web/scripts/core.mjs)
		{"/assets/OrderView-new.js", "public, max-age=31536000, immutable", 200},
		{"/assets/OrderView-old.js", "", http.StatusNotFound},
	} {
		w := get(c.path)
		if w.Code != c.code || w.Header().Get("Cache-Control") != c.cache {
			t.Errorf("%s: %d %q", c.path, w.Code, w.Header().Get("Cache-Control"))
		}
	}

	// core.js: 304 while it is the same, itself when it is another, also when
	// the other's file has an older time on it
	tag := get("/assets/core.js").Header().Get("ETag")
	again := func() int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/assets/core.js", nil)
		req.Header.Set("If-None-Match", tag)
		req.Header.Set("If-Modified-Since", time.Now().UTC().Format(http.TimeFormat))
		r.ServeHTTP(w, req)
		return w.Code
	}
	if tag == "" || again() != http.StatusNotModified {
		t.Errorf("core.js the same: tag %q, %d", tag, again())
	}
	os.WriteFile(filepath.Join(dir, "assets", "core.js"), []byte("cor2"), 0o644)
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(filepath.Join(dir, "assets", "core.js"), old, old)
	if again() != http.StatusOK {
		t.Errorf("a new core.js with an older time: %d", again())
	}
}
