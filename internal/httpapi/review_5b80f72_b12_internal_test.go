package httpapi

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// nginxLoc is one location of deploy/nginx.conf: how it matches and the
// largest body it lets through (Nginx's own 1 MB when it sets none).
type nginxLoc struct {
	mod, pattern string
	re           *regexp.Regexp
	body         int64
}

func nginxLocations(t *testing.T, file string) []nginxLoc {
	t.Helper()
	conf, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	head := regexp.MustCompile(`(?m)^\s*location\s+(=|~|~\*|\^~)?\s*("[^"]+"|\S+)\s*\{`)
	size := regexp.MustCompile(`client_max_body_size\s+([0-9]+)([km]?);`)
	s := string(conf)
	var out []nginxLoc
	for _, m := range head.FindAllStringSubmatchIndex(s, -1) {
		l := nginxLoc{pattern: strings.Trim(s[m[4]:m[5]], `"`), body: 1 << 20}
		if m[2] >= 0 {
			l.mod = s[m[2]:m[3]]
		}
		// the block, to its closing brace (none of them nests another)
		block := s[m[1]:]
		block = block[:strings.Index(block, "\n    }")]
		if b := size.FindStringSubmatch(block); b != nil {
			n, _ := strconv.ParseInt(b[1], 10, 64)
			l.body = n << map[string]int{"": 0, "k": 10, "m": 20}[b[2]]
		}
		if l.mod == "~" || l.mod == "~*" {
			l.re = regexp.MustCompile(l.pattern)
		}
		out = append(out, l)
	}
	return out
}

// nginxPick is Nginx's choice: an exact match, else the first regex that
// matches unless the longest prefix says ^~, else the longest prefix.
func nginxPick(locs []nginxLoc, path string) nginxLoc {
	var prefix nginxLoc
	for _, l := range locs {
		if l.mod == "=" && l.pattern == path {
			return l
		}
		if (l.mod == "" || l.mod == "^~") && strings.HasPrefix(path, l.pattern) && len(l.pattern) > len(prefix.pattern) {
			prefix = l
		}
	}
	if prefix.mod == "^~" {
		return prefix
	}
	for _, l := range locs {
		if l.re != nil && l.re.MatchString(path) {
			return l
		}
	}
	return prefix
}

// Every upload the api takes larger than Nginx's 2 MB for /api/ gets through
// Nginx up to the api's own limit (review 5b80f72 B33-2): a 4 MB GIF sticker
// was cut off with Nginx's 413 page, which the page could not read.
func TestNginxLetsTheLargeUploadsThrough(t *testing.T) {
	locs := nginxLocations(t, "../../deploy/nginx.conf")
	for path, want := range map[string]int64{
		"/api/v1/admin/stickers/upload":                                    app.StickerGIFMaxBytes,
		"/api/v1/admin/stickers/sheet":                                     5 << 20,
		"/api/v1/merchant/branches/7/image-imports/3/images":               5 << 20,
		"/api/v1/admin/branches/7/image-imports/3/images":                  5 << 20,
		"/api/v1/hq/5/image-imports/3/images":                              5 << 20,
		"/api/v1/merchant/branches/7/training/manuals/3/files":             app.TrainingProxyMax,
		"/api/v1/merchant/branches/7/training/bank/files":                  app.TrainingProxyMax,
		"/api/v1/merchant/branches/7/media":                                app.MediaVideoMax,
		"/api/v1/merchant/branches/7/post-videos":                          app.MediaVideoMax,
		"/api/v1/merchant/branches/7/videos/3/parts/12":                    app.VideoPartMax,
		"/api/v1/merchant/branches/7/videos/3/parts/12/done":               1,
		"/api/v1/merchant/branches/7/videos/3/parts":                       1,
		"/api/v1/customer/videos/3/parts/12":                               app.VideoPartMax,
		"/api/v1/customer/videos/3/parts/12/done":                          1,
		"/api/v1/customer/im/abc/videos/3/parts/12":                        app.VideoPartMax,
		"/api/v1/merchant/branches/7/im/c_5/videos/3/parts/2":              app.VideoPartMax,
		"/api/v1/merchant/branches/7/support/videos/3/parts/2":             app.VideoPartMax,
		"/api/v1/admin/support/c_5/videos/3/parts/2":                       app.VideoPartMax,
		"/api/v1/customer/rider-chat/abc/videos/3/parts/2":                 app.VideoPartMax,
		"/api/v1/rider/chat/abc/videos/3/parts/2":                          app.VideoPartMax,
		"/api/v1/customer/im/abc/videos/3/parts":                           1,
		"/api/v1/customer/dms/4/videos/3/parts/2":                          app.VideoPartMax,
		"/api/v1/customer/deals/4/videos/3/parts/2":                        app.VideoPartMax,
		"/api/v1/customer/job-applications/4/videos/3/parts/2":             app.VideoPartMax,
		"/api/v1/customer/hire/applications/4/videos/3/parts/2":            app.VideoPartMax,
		"/api/v1/merchant/branches/7/hire/applications/4/videos/3/parts/2": app.VideoPartMax,
		// a store's conversation about a home (review bea0966 B49-1)
		"/api/v1/merchant/branches/7/homes/talks/4/videos/3/parts/2": app.VideoPartMax,
		"/api/v1/customer/dms/4/videos/3/parts":                      1,
		"/api/v1/customer/groups/4/videos/3/parts/2":                 app.VideoPartMax,
		"/api/v1/merchant/branches/7/groups/4/videos/3/parts/2":      app.VideoPartMax,
		"/api/v1/customer/groups/4/videos/3/parts":                   1,
		"/api/v1/merchant/branches/7/support/voice":                  app.RiderVoiceMaxBytes,
		"/api/v1/customer/rider-chat/abc/voice":                      app.RiderVoiceMaxBytes,
		"/api/v1/admin/themes/night/versions/1.0.0/report":           app.ThemeReportMaxBytes,
		"/api/v1/admin/themes/night/versions/1.0.0/shot":             1,
		"/api/v1/merchant/branches/7/image-imports/3/images/9":       1, // the picture read back: /api/
		"/api/v1/merchant/branches/7/training/manuals/3/views":       1,
		"/api/v1/merchant/branches/7/image-imports/3/apply":          1,
		"/api/v1/admin/stickers/sheet-template":                      1,
		"/api/v1/merchant/branches/7/training/bank/template":         1,
		"/api/v1/merchant/branches/7/training/manuals/3/files/":      1,
	} {
		got := nginxPick(locs, path)
		if got.body < want {
			t.Errorf("%s: Nginx takes %d bytes (location %s %s), the api %d", path, got.body, got.mod, got.pattern, want)
		}
		// only the uploads are let through larger than /api/'s 2 MB
		if want == 1 && got.pattern != "/api/" {
			t.Errorf("%s: under %s %s, not /api/", path, got.mod, got.pattern)
		}
	}
}

// The api is told the scheme the visitor used: the TLS proxy's
// X-Forwarded-Proto is passed on, not this server's plain http (review
// 5b80f72 B33-10), in both sites' Nginx.
func TestNginxPassesTheProxysScheme(t *testing.T) {
	for _, file := range []string{"../../deploy/nginx.conf", "../../deploy/nginx.site.conf"} {
		conf, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		s := string(conf)
		if strings.Contains(s, "X-Forwarded-Proto $scheme") {
			t.Errorf("%s sets X-Forwarded-Proto to its own scheme", file)
		}
		for _, want := range []string{"geo $realip_remote_addr $from_proxy {", `map "$from_proxy:$http_x_forwarded_proto" $fwd_proto {`,
			"default   $scheme;", `"1:https" https;`, "proxy_set_header X-Forwarded-Proto $fwd_proto;"} {
			if !strings.Contains(s, want) {
				t.Errorf("%s lacks %s", file, want)
			}
		}
		// the proxies trusted for the scheme are those trusted for the address
		trusted := regexp.MustCompile(`set_real_ip_from\s+(\S+);`).FindAllStringSubmatch(s, -1)
		if len(trusted) == 0 {
			t.Fatalf("%s: no set_real_ip_from", file)
		}
		for _, m := range trusted {
			if !regexp.MustCompile(`(?m)^\s+` + regexp.QuoteMeta(m[1]) + `\s+1;`).MatchString(s) {
				t.Errorf("%s: %s is trusted for the address, not for the scheme", file, m[1])
			}
		}
	}
}
