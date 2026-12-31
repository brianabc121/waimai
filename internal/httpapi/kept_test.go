package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/httpapi"
)

// keepingServer is a server that keeps pages in memory, as in production; the
// other tests' server keeps none.
func keepingServer(t *testing.T) *httptest.Server {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	hub := httpapi.NewHub()
	go hub.Listen(ctx, dbURL)
	srv := httptest.NewServer(httpapi.NewServer(a, config.Config{PageCacheSeconds: "60"}, hub).Router())
	t.Cleanup(func() { stop(); srv.CloseClientConnections(); srv.Close() })
	// what was kept before it listens goes as it begins to: it may have missed a change
	for i := 0; !hub.Listening(); i++ {
		if i == 500 {
			t.Fatal("the server does not listen")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return srv
}

// at makes the tests' clients ask this server.
func at(t *testing.T, srv *httptest.Server) {
	was := server
	server = srv
	t.Cleanup(func() { server = was })
}

// Pages that add up a lot are answered from memory for a while
// (docs/RECOMPUTE_DESIGN.md CF14): with the time, anew when asked for or
// after a change, each person their own.
func TestKeptPages(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	var mid, cashier int64
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id, (SELECT id FROM users WHERE username=$2) FROM branches WHERE id=$1`, f.branchID, f.cashier).Scan(&mid, &cashier); err != nil {
		t.Fatal(err)
	}
	admin := adminClient(t)
	b2 := int64(admin.want(200, "", "POST", fmt.Sprintf("/admin/merchants/%d/branches", mid), map[string]any{"name": "Two", "slug": uniq("two")})["id"].(float64))
	owner := login(t, f.owner)
	base := fmt.Sprintf("/hq/%d", mid)
	gid := owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "二店", "branches": []int64{b2}})["id"]
	owner.want(200, "", "POST", base+"/roles", map[string]any{"user_id": cashier, "role": "area", "group_ids": []any{gid}})
	desk := login(t, f.cashier)

	one, two := keepingServer(t), keepingServer(t)
	at(t, one)
	type page struct {
		At     time.Time
		Stores []struct {
			ID int64 `json:"branch_id"`
		}
		Groups []struct{ Name string }
		Total  int
	}
	read := func(c *client, path string) (page, string) {
		t.Helper()
		st, h, b := c.raw(path)
		var p page
		if err := json.Unmarshal(b, &p); st != http.StatusOK || err != nil {
			t.Fatalf("%s: %d %s", path, st, b)
		}
		when, err := time.Parse(time.RFC3339, h.Get("X-Kept-At"))
		if err != nil || time.Since(when) > time.Minute || time.Since(when) < -time.Second {
			t.Fatalf("%s: worked out at %q", path, h.Get("X-Kept-At"))
		}
		return p, string(b)
	}
	home := base + "/overview?period=today"
	first, _ := read(owner, home)
	if len(first.Stores) != 2 {
		t.Fatalf("the boss sees both stores: %+v", first)
	}
	if again, _ := read(owner, home); !again.At.Equal(first.At) {
		t.Fatalf("asked again: worked out at %v, first %v", again.At, first.At)
	}
	// another person has their own, of the stores they reach
	if theirs, _ := read(desk, home); len(theirs.Stores) != 1 || theirs.Stores[0].ID != b2 {
		t.Fatalf("the area manager sees their store: %+v", theirs)
	}
	// another period is another page; what is refused is not kept
	if y, _ := read(owner, base+"/overview?period=yesterday"); y.At.Equal(first.At) {
		t.Fatal("yesterday is today's page")
	}
	owner.want(422, "VALIDATION", "GET", base+"/overview?period=year", nil)
	// the button asks for it anew, and the page asked for next shows that
	fresh, _ := read(owner, home+"&fresh=1")
	if !fresh.At.After(first.At) {
		t.Fatalf("asked for anew: worked out at %v, first %v", fresh.At, first.At)
	}
	if again, _ := read(owner, home); !again.At.Equal(fresh.At) {
		t.Fatalf("after the button: worked out at %v, not %v", again.At, fresh.At)
	}
	// a change at the head office: everybody there sees it at once
	theirs, _ := read(desk, home)
	owner.want(200, "", "POST", base+"/groups", map[string]any{"name": "机场", "branches": []int64{f.branchID}})
	if after, _ := read(owner, home); len(after.Groups) != 2 {
		t.Fatalf("after a new group: %+v", after)
	}
	if after, _ := read(desk, home); !after.At.After(theirs.At) {
		t.Fatal("the area manager sees the page from before the change")
	}
	// a store's list of addresses: an order placed since shows when asked for
	// anew, or once anybody of the store changed something there
	list := fmt.Sprintf("/merchant/branches/%d/customer-addresses", f.branchID)
	f.order(t, verifiedCustomer(t))
	if l, _ := read(owner, list); l.Total != 1 {
		t.Fatalf("one address, not %d", l.Total)
	}
	f.order(t, verifiedCustomer(t))
	if l, _ := read(owner, list); l.Total != 1 {
		t.Fatalf("the list is kept, but has %d", l.Total)
	}
	if l, _ := read(owner, list+"?fresh=1"); l.Total != 2 {
		t.Fatalf("asked for anew: %d, not 2", l.Total)
	}
	f.order(t, verifiedCustomer(t))
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/items/bulk", f.branchID), map[string]any{"ids": []int64{f.itemID}, "action": "sold_out"})
	if l, _ := read(owner, list); l.Total != 3 {
		t.Fatalf("after a change at the store: %d, not 3", l.Total)
	}

	// what the platform changes is told to the other processes
	at(t, two)
	before, _ := read(owner, home)
	if again, _ := read(owner, home); !again.At.Equal(before.At) {
		t.Fatal("the other process keeps nothing")
	}
	at(t, one)
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/merchants/%d", mid), map[string]any{"name": "H", "status": "active"})
	at(t, two)
	for i := 0; ; i++ {
		if again, _ := read(owner, home); again.At.After(before.At) {
			break
		}
		if i == 100 {
			t.Fatal("the other process did not hear of the platform's change")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// What every reading of the plaza asks for goes with the platform's kept
// pages: whatever the platform changes, here or in another process, the next
// reading asks the database (docs/PLAZA_PERF_DESIGN.md PF15).
func TestPlazaRulesGoWithTheKeptPages(t *testing.T) {
	ctx := context.Background()
	// an app of its own, told to keep before anything reads of it
	was := a
	t.Cleanup(func() { a = was })
	a = app.New(was.DB, "test-secret")
	a.OTPDevEcho = true
	a.KeepPlaza(true)
	newFixture(t)
	at(t, keepingServer(t))
	var id int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO plazas (country_code, name, slug, center_lat, center_lng, open) VALUES ('PH', 'Kept', 'kept-' || extract(epoch FROM clock_timestamp())::bigint, 5, 119, 'on') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DELETE FROM plazas WHERE id = $1`, id) })
	name := func() any {
		return newClient(t).want(200, "", "GET", fmt.Sprintf("/plaza/%d/feed?tab=new", id), nil)["city"].(map[string]any)["name"]
	}
	if n := name(); n != "Kept" {
		t.Fatalf("the city is %v", n)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE plazas SET name = 'Renamed' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if n := name(); n != "Kept" {
		t.Fatalf("nothing is kept: the city is %v", n)
	}
	admin := adminClient(t)
	bid := admin.want(200, "", "POST", "/admin/mall/banners", map[string]any{"title": "Something else", "active": false})["id"]
	if n := name(); n != "Renamed" {
		t.Fatalf("after a change by the platform the city is %v", n)
	}
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/mall/banners/%v", bid), nil)
}

// What the plaza's pages ask for each time and hardly changes, the browser
// keeps for a minute (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP18): the same for
// everyone only, so not the cities nor the news of one signed in; and nothing
// where pages are not kept, as in the other tests.
func TestBrieflyInTheBrowser(t *testing.T) {
	get := func(c *client, path string) (string, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", server.URL+"/api/v1"+path, nil)
		req.Header.Set("X-Requested-With", "test")
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return res.Header.Get("Cache-Control"), res.Header.Get("Vary")
	}
	same := []string{"/plaza/channels?country=PH", "/yp/categories", "/jobs/industries", "/mall/cities"}
	own := []string{"/plaza/cities", "/news/home"}
	anon, cust := newClient(t), verifiedCustomer(t)
	for _, p := range append(own, same...) {
		if cc, _ := get(anon, p); strings.Contains(cc, "max-age") {
			t.Fatalf("%s: %q where nothing is kept", p, cc)
		}
	}
	at(t, keepingServer(t))
	for _, p := range append(own, same...) {
		if cc, vary := get(anon, p); cc != "private, max-age=60" || !strings.Contains(vary, "Accept-Language") || !strings.Contains(vary, "Cookie") {
			t.Fatalf("%s: %q, by %q", p, cc, vary)
		}
	}
	for _, p := range same {
		if cc, _ := get(cust, p); cc != "private, max-age=60" {
			t.Fatalf("%s signed in: %q", p, cc)
		}
	}
	for _, p := range own {
		if cc, _ := get(cust, p); strings.Contains(cc, "max-age") {
			t.Fatalf("%s signed in, which shows what is theirs: %q", p, cc)
		}
	}
}
