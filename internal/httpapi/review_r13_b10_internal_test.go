package httpapi

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/db"
)

// nginxWaits is how long Nginx waits for the answer under l.
func nginxWaits(t *testing.T, conf string, l nginxLoc) time.Duration {
	t.Helper()
	head := "location " + strings.TrimLeft(l.mod+" ", " ") + l.pattern + " {"
	i := strings.Index(conf, head)
	if i < 0 {
		t.Fatalf("no %s", head)
	}
	block := conf[i:]
	block = block[:strings.Index(block, "\n    }")]
	m := regexp.MustCompile(`proxy_read_timeout ([0-9]+)s;`).FindStringSubmatch(block)
	if m == nil {
		return time.Minute // Nginx's own
	}
	n, _ := strconv.Atoi(m[1])
	return time.Duration(n) * time.Second
}

// Review 1184f67 B33-1: what may take ExportLimit in the database gets that
// long from Nginx too, whichever location it is under.
func TestR14NginxWaitsForExports(t *testing.T) {
	const file = "../../deploy/nginx.conf"
	locs := nginxLocations(t, file)
	conf, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/merchant/branches/3/orders", "/api/v1/merchant/branches/3/members/export", "/api/v1/merchant/branches/3/menu/template",
		"/api/v1/merchant/branches/3/menu-imports/5/apply", "/api/v1/merchant/branches/3/stock/opening", "/api/v1/admin/wallet/checks",
		"/api/v1/admin/themes/night/report"} {
		if l := nginxPick(locs, path); nginxWaits(t, string(conf), l) < db.ExportLimit {
			t.Errorf("%s: Nginx waits %s (location %s %s), the database works up to %s", path, nginxWaits(t, string(conf), l), l.mod, l.pattern, db.ExportLimit)
		}
	}
}

// B33-1: what the operations' API takes larger than 1 MB, or works on longer
// than its other calls, gets through Nginx as large and as long.
func TestR13B10NginxLetsTheBigOpsCallsThrough(t *testing.T) {
	const file = "../../deploy/nginx.conf"
	locs := nginxLocations(t, file)
	conf, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	wait := func(l nginxLoc) time.Duration { return nginxWaits(t, string(conf), l) }
	for _, c := range [][3]string{
		{"POST", "/ops/v1/jobs", "/ops/v1/jobs"},
		{"POST", "/ops/v1/photos", "/ops/v1/photos"},
		{"POST", "/ops/v1/news/images", "/ops/v1/news/images"},
		{"PUT", "/ops/v1/accounts/:id/avatar", "/ops/v1/accounts/12/avatar"},
		{"PUT", "/ops/v1/videos/:id/parts/:n", "/ops/v1/videos/3/parts/12"},
		{"POST", "/ops/v1/posts", "/ops/v1/posts"},
		{"GET", "/ops/v1/posts/:id", "/ops/v1/posts/9"},
		{"POST", "/ops/v1/videos/:id/done", "/ops/v1/videos/3/done"},
	} {
		big, l := opsBigOf(c[0], c[1]), nginxPick(locs, c[2])
		if l.body < big.bytes || wait(l) <= big.wait {
			t.Errorf("%s %s: Nginx takes %d bytes and waits %s (location %s %s), the api %d and %s", c[0], c[2], l.body, wait(l), l.mod, l.pattern,
				big.bytes, big.wait)
		}
		if big.wait == 0 && l.body > 1<<20 {
			t.Errorf("%s %s: under %s %s, which takes %d bytes", c[0], c[2], l.mod, l.pattern, l.body)
		}
	}
}

// What readers saw of the plaza is reported at an address that ends as the
// live streams' do, and does not take one of their places at Nginx
// (docs/PLAZA_PERF_DESIGN.md PF16).
func TestPlazaPerfNginxReportsApartFromStreams(t *testing.T) {
	const file = "../../deploy/nginx.conf"
	locs := nginxLocations(t, file)
	conf, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for path, stream := range map[string]bool{"/api/v1/posts/events": false, "/api/v1/customer/events": true, "/api/v1/merchant/branches/3/events": true} {
		l := nginxPick(locs, path)
		block := string(conf)[strings.Index(string(conf), "location "+strings.TrimLeft(l.mod+" ", " ")+l.pattern+" {"):]
		block = block[:strings.Index(block, "\n    }")]
		if got := strings.Contains(block, "limit_conn sse"); got != stream {
			t.Errorf("%s is under %s %s: counted among the live streams %v", path, l.mod, l.pattern, got)
		}
		if !stream && l.body < 10<<10 {
			t.Errorf("%s takes %d bytes at most", path, l.body)
		}
	}
}
