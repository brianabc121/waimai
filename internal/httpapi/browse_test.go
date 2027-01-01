package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/httpapi"
)

// The plaza's pages are read so often a minute (docs/PLAZA_CHANNELS_PERF_DESIGN.md
// SP15): one signed in by their account, another by their address. Who is
// over is only written down for the first seven days, then refused; the
// platform sees who, and says from when.
func TestBrowseLimit(t *testing.T) {
	ctx := context.Background()
	admin := adminClient(t)
	put := func(blocking bool) map[string]any {
		t.Helper()
		return admin.want(200, "", "PUT", "/admin/browse-limit", map[string]any{"blocking": blocking})
	}
	stop := writeBrowse(20 * time.Millisecond)
	t.Cleanup(func() { stop(); put(false); _, _ = a.DB.Exec(ctx, `DELETE FROM browse_over`) })
	if out := put(false); out["blocking"] != false {
		t.Fatalf("only written down: %v", out)
	}
	// one account reads on until it is over: still answered, but written down
	cust, other := verifiedCustomer(t), verifiedCustomer(t)
	id := int64(cust.want(200, "", "GET", "/customer/session", nil)["customer_id"].(float64))
	over := func() (n int) {
		t.Helper()
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(n), 0)::int FROM browse_over WHERE who = $1`, fmt.Sprintf("c:%d", id)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i := 0; over() == 0; i++ {
		if i > 1000 {
			t.Fatal("never over")
		}
		for range 20 {
			cust.want(200, "", "GET", "/yp/categories", nil)
		}
		time.Sleep(50 * time.Millisecond)
	}
	out := admin.want(200, "", "GET", "/admin/browse-limit", nil)
	most, _ := out["most"].([]any)
	if out["accounts"] != 1.0 || out["addresses"] != 0.0 || len(most) != 1 || most[0].(map[string]any)["customer_id"] != float64(id) || out["n"] != float64(over()) {
		t.Fatalf("who was over: %v", out)
	}
	// from now on refused, on every page of the plaza's; another account at
	// the same address is not, nor anybody anywhere else
	put(true)
	// (five a second still pass, so ask until one is refused)
	for _, path := range []string{"/yp/categories", "/news/today"} {
		status, out := 0, map[string]any(nil)
		for i := 0; i < 50 && status != http.StatusTooManyRequests; i++ {
			status, out = cust.do("GET", path, nil)
		}
		if status != http.StatusTooManyRequests || errCode(out) != "RATE_LIMITED" {
			t.Fatalf("%s is not refused: %d %v", path, status, out)
		}
	}
	other.want(200, "", "GET", "/yp/categories", nil)
	newClient(t).want(200, "", "GET", "/yp/categories", nil)
	cust.want(200, "", "GET", "/customer/session", nil)
	// written down again for seven days
	if out := put(false); out["blocking"] != false {
		t.Fatalf("only written down again: %v", out)
	}
	cust.want(200, "", "GET", "/yp/categories", nil)
	// the platform's own
	cust.want(401, "UNAUTHENTICATED", "GET", "/admin/browse-limit", nil)
}

// writeBrowse has who was over written down that often, until what it answers
// is called, which waits for the last of them.
func writeBrowse(every time.Duration) (stop func()) {
	back := httpapi.BrowseEvery(every)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); httpSrv.RunBrowse(ctx) }()
	return func() { cancel(); <-done; back() }
}

// B59-2: the last ones over are written down too: by the clock, and as the
// server closes, not only as somebody else is over. B59-7: a search engine
// reads on, when it is at an address it publishes.
func TestBrowseLastOfThem(t *testing.T) {
	ctx := context.Background()
	admin := adminClient(t)
	admin.want(200, "", "PUT", "/admin/browse-limit", map[string]any{"blocking": true})
	geo := httpSrv.Geo
	httpSrv.Geo = a.NewGeoTally(t.Logf)
	t.Cleanup(func() {
		httpSrv.Geo = geo
		admin.want(200, "", "PUT", "/admin/browse-limit", map[string]any{"blocking": false})
		_, _ = a.DB.Exec(ctx, `DELETE FROM browse_over`)
	})
	if err := httpSrv.Geo.Trust("Googlebot", "66.249.64.0/27"); err != nil {
		t.Fatal(err)
	}
	stop := writeBrowse(time.Hour) // nothing by the clock
	read := func(ip, ua string) (refused int) {
		t.Helper()
		for range 400 {
			req, err := http.NewRequest("GET", server.URL+"/api/v1/yp/categories", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-Forwarded-For", ip)
			req.Header.Set("User-Agent", ua)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode == http.StatusTooManyRequests {
				refused++
			} else if res.StatusCode != 200 {
				t.Fatalf("%s: %d", ip, res.StatusCode)
			}
		}
		return refused
	}
	const google = "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
	if n := read("66.249.64.5", google); n != 0 {
		t.Fatalf("the search engine was refused %d times", n)
	}
	n := read("203.0.113.77", google) // its name, from elsewhere
	if n == 0 {
		t.Fatal("anybody with a search engine's name reads without a limit")
	}
	over := func(ip string) (n int) {
		t.Helper()
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(n), 0)::int FROM browse_over WHERE who = $1`, "ip:"+ip).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	stop()
	if got := over("203.0.113.77"); got != n {
		t.Fatalf("written down as the server closed: %d, want %d", got, n)
	}
	if got := over("66.249.64.5"); got != 0 {
		t.Fatalf("the search engine is among those over: %d", got)
	}
}
