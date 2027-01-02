package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/config"
)

// docs/SECURITY_DESIGN.md SEC-5: Nginx's own files carry the same headers as
// the api's answers.
func TestSecurityHeadersMatchNginx(t *testing.T) {
	src, err := os.ReadFile("../../deploy/security-headers.conf")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^add_header ([A-Za-z-]+) "([^"]*)" always;$`)
	got := map[string]string{}
	for _, m := range line.FindAllStringSubmatch(string(src), -1) {
		got[m[1]] = m[2]
	}
	if len(got) != len(securityHeaderList) {
		t.Fatalf("deploy/security-headers.conf has %d headers, the api %d", len(got), len(securityHeaderList))
	}
	for _, kv := range securityHeaderList {
		if got[kv[0]] != kv[1] {
			t.Errorf("%s differs:\nnginx %q\napi   %q", kv[0], got[kv[0]], kv[1])
		}
	}
	// every Nginx location that sets headers of its own includes them
	conf, _ := os.ReadFile("../../deploy/nginx.conf")
	for _, loc := range []string{"location /assets/ {", "location = /assets/core.js {", "location @spa {", "location / {"} {
		i := strings.Index(string(conf), loc)
		if i < 0 {
			t.Fatalf("no %s in deploy/nginx.conf", loc)
		}
		body := string(conf)[i:]
		body = body[:strings.Index(body, "}")]
		if !strings.Contains(body, "include /etc/nginx/security-headers.conf;") {
			t.Errorf("%s does not include the security headers", loc)
		}
	}
	docker, _ := os.ReadFile("../../deploy/Dockerfile.web")
	if !strings.Contains(string(docker), "COPY deploy/security-headers.conf /etc/nginx/security-headers.conf") {
		t.Error("Dockerfile.web does not copy the security headers")
	}
}

// The policy lets index.html's one inline script (the language) run by its
// hash: change the script and this tells the new hash.
func TestCSPAllowsIndexScript(t *testing.T) {
	src, err := os.ReadFile("../../web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	inline := regexp.MustCompile(`(?s)<script>(.*?)</script>`)
	ms := inline.FindAllStringSubmatch(string(src), -1)
	if len(ms) == 0 {
		t.Fatal("index.html has no inline script any more: take its hash out of the policy")
	}
	for _, m := range ms {
		sum := sha256.Sum256([]byte(m[1]))
		h := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !strings.Contains(contentSecurityPolicy, h) {
			t.Errorf("index.html's inline script is not allowed: put %s in contentSecurityPolicy and deploy/security-headers.conf", h)
		}
	}
	for _, must := range []string{"object-src 'none'", "base-uri 'self'", "frame-ancestors 'self'", "default-src 'self'"} {
		if !strings.Contains(contentSecurityPolicy, must) {
			t.Errorf("the policy lost %s", must)
		}
	}
	if strings.Contains(contentSecurityPolicy, "'unsafe-inline' https://maps") || regexp.MustCompile(`script-src[^;]*'unsafe-inline'`).MatchString(contentSecurityPolicy) {
		t.Error("inline scripts must stay blocked")
	}
}

// Every answer carries the headers, the pages Go serves as well (STATIC_DIR),
// and a secure site's cookies carry the __Host- prefix (SEC-15).
func TestSecurityHeadersAndHostCookies(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>page</html>"), 0o644)
	gin.SetMode(gin.TestMode)
	for _, secure := range []bool{false, true} {
		s := &Server{Cfg: config.Config{StaticDir: dir, CookieSecure: secure}}
		r := gin.New()
		r.Use(s.securityHeaders)
		r.GET("/set", func(c *gin.Context) { s.setCookie(c, customerCookie, "tok", 60) })
		r.GET("/read", func(c *gin.Context) {
			v, _ := readCookie(c, customerCookie)
			c.String(200, v)
		})
		s.static(r)
		for _, p := range []string{"/set", "/merchant/orders"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
			for _, kv := range securityHeaderList {
				if w.Header().Get(kv[0]) != kv[1] {
					t.Errorf("%s: %s = %q", p, kv[0], w.Header().Get(kv[0]))
				}
			}
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/set", nil))
		set := w.Header().Get("Set-Cookie")
		want := "cs=tok"
		if secure {
			want = "__Host-cs=tok"
		}
		if !strings.HasPrefix(set, want) || strings.Contains(set, "Domain=") || !strings.Contains(set, "Path=/") || strings.Contains(set, "Secure") != secure {
			t.Errorf("secure=%v: Set-Cookie %q", secure, set)
		}
		// a secure site does not read a bare cookie someone else planted
		read := func(name string) string {
			req := httptest.NewRequest("GET", "/read", nil)
			req.AddCookie(&http.Cookie{Name: name, Value: "planted"})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			return w.Body.String()
		}
		if got := read("cs"); (got == "planted") == secure {
			t.Errorf("secure=%v: the bare cookie read: %q", secure, got)
		}
		if secure && read("__Host-cs") != "planted" {
			t.Error("the __Host- cookie is read")
		}
	}
}

// The access log blanks the tokens in addresses (deploy/nginx.conf, map
// $log_uri), with or without a language in front (codex review 08d6ec0 M09):
// the map's patterns, tried in order as Nginx does, on addresses with tokens.
func TestNginxLogMasksTokens(t *testing.T) {
	conf, err := os.ReadFile("../../deploy/nginx.conf")
	if err != nil {
		t.Fatal(err)
	}
	src := string(conf)
	i := strings.Index(src, "map $request_uri $log_uri {")
	if i < 0 {
		t.Fatal("no log_uri map in deploy/nginx.conf")
	}
	body := src[i:]
	body = body[strings.Index(body, "\n")+1 : strings.Index(body, "\n}")]
	line := regexp.MustCompile(`^\s*~(\S+)\s+(\S+);$`)
	type rule struct {
		re  *regexp.Regexp
		out string
	}
	var rules []rule
	for _, l := range strings.Split(body, "\n") {
		m := line.FindStringSubmatch(l)
		if m == nil {
			t.Fatalf("a line of the map not understood: %q", l)
		}
		rules = append(rules, rule{regexp.MustCompile(m[1]), strings.Trim(m[2], `"`)})
	}
	logged := func(uri string) string {
		for _, r := range rules {
			if m := r.re.FindStringSubmatch(uri); m != nil {
				out := r.out
				for k, name := range r.re.SubexpNames() {
					if name != "" {
						out = strings.ReplaceAll(out, "${"+name+"}", m[k])
						if out == "$"+name {
							out = m[k]
						}
					}
				}
				return out
			}
		}
		return uri
	}
	for uri, want := range map[string]string{
		"/o/SECRETTOKEN":                        "/o/-",
		"/th/o/SECRETTOKEN?x=1":                 "/th/o/-",
		"/zh-Hant/o/SECRETTOKEN/chat":           "/zh-Hant/o/-/chat",
		"/en/t/TABLECODE":                       "/en/t/-",
		"/ja/q/t/TICKET":                        "/ja/q/t/-",
		"/api/v1/customer/orders/SECRET/events": "/api/v1/customer/orders/-/events",
		"/news/preview/SECRETTOKEN":             "/news/preview/-",
		"/th/news/preview/SECRETTOKEN?x=1":      "/th/news/preview/-",
		"/api/v1/news/preview/SECRETTOKEN":      "/api/v1/news/preview/-",
		"/api/v1/chat-images/SECRET":            "/api/v1/chat-images/-",
		"/th/merchant/orders?token=x":           "/th/merchant/orders",
		"/thailand/o/x":                         "/thailand/o/x",
		"/api/v1/telegram/HOOKKEY":              "/api/v1/telegram/-",
		"/api/v1/tg-files/SECRET/small":         "/api/v1/tg-files/-/small",
		"/th/tg/link/CODE":                      "/th/tg/link/-",
	} {
		if got := logged(uri); got != want {
			t.Errorf("%s is logged as %s, want %s", uri, got, want)
		}
		if strings.Contains(logged(uri), "SECRET") || strings.Contains(logged(uri), "TABLECODE") || strings.Contains(logged(uri), "TICKET") {
			t.Errorf("%s keeps its token in the log", uri)
		}
	}
}
