package httpapi_test

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/storage"
)

// A store's long video over HTTP (docs/PLAZA_VIDEO_DESIGN.md §14.2): who may
// send one, a piece straight to the object store and one through this server,
// where the finished one is read from; the platform's numbers of them.
func TestStoreVideoOverHTTP(t *testing.T) {
	f := newFixture(t)
	m := storage.NewMem()
	a.UseObjects(m)
	t.Cleanup(func() { a.UseObjects(nil); m.Close() })
	owner, kitchen, other := login(t, f.owner), login(t, f.kitchen), login(t, newFixture(t).owner)
	base := fmt.Sprintf("/merchant/branches/%d/videos", f.branchID)
	first := bytes.Repeat([]byte("a"), 64)
	in := map[string]any{"route": "local", "start": 0, "end": 90, "parts": 2, "source": map[string]any{"name": "clip.mov", "size": 9 << 20, "secs": 90,
		"w": 1920, "h": 1080, "codec": "hevc", "print": "00112233445566778899"}}

	newClient(t).want(401, "UNAUTHENTICATED", "GET", base, nil)
	newClient(t).want(401, "UNAUTHENTICATED", "POST", base, in)
	kitchen.want(403, "FORBIDDEN", "GET", base, nil)
	kitchen.want(403, "FORBIDDEN", "POST", base, in)
	other.want(404, "NOT_FOUND", "POST", base, in)

	if room := owner.want(200, "", "GET", base, nil); room["on"] != true || room["max_secs"].(float64) != 1800 || room["seg_secs"].(float64) != 60 {
		t.Fatalf("what a store may send: %v", room)
	}
	v := owner.want(200, "", "POST", base, in)
	one := fmt.Sprintf("%s/%.0f", base, v["id"])
	for _, r := range [][2]string{{"GET", one}, {"DELETE", one}, {"POST", one + "/parts"}, {"POST", one + "/parts/1/done"}, {"POST", one + "/finish"}, {"POST", one + "/raw"}} {
		newClient(t).want(401, "UNAUTHENTICATED", r[0], r[1], map[string]any{})
		kitchen.want(403, "FORBIDDEN", r[0], r[1], map[string]any{})
		other.want(404, "NOT_FOUND", r[0], r[1], map[string]any{})
	}

	parts := owner.want(200, "", "POST", one+"/parts", map[string]any{"parts": []map[string]any{{"n": 1, "size": len(first)}}})["parts"].([]any)
	tk := parts[0].(map[string]any)
	req, _ := http.NewRequest(http.MethodPut, tk["url"].(string), bytes.NewReader(first))
	req.Header.Set("Content-Type", "application/octet-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode/100 != 2 {
		t.Fatalf("put to the store: %v %v", res, err)
	}
	owner.want(200, "", "POST", one+"/parts/1/done", nil)
	owner.want(409, "VIDEO_MISSING", "POST", one+"/finish", map[string]any{})

	// the second through this server
	if st := owner.putRaw(one+"/parts/2", first); st != 200 {
		t.Fatalf("a piece through the server: %d", st)
	}
	if st := owner.putRaw(one+"/parts/2", nil); st != 413 {
		t.Fatalf("a piece of nothing: %d", st)
	}
	if st := kitchen.putRaw(one+"/parts/2", first); st != 403 {
		t.Fatalf("a piece from one who may not post: %d", st)
	}
	if v := owner.want(200, "", "GET", one, nil); len(v["got"].([]any)) != 2 {
		t.Fatalf("both are here: %v", v)
	}
	if v := owner.want(200, "", "POST", one+"/finish", map[string]any{"client": map[string]any{"fps": 90}}); v["state"] != "joining" {
		t.Fatalf("handed over: %v", v)
	}
	owner.want(200, "", "DELETE", one, nil)

	// one that is ready is read from the store: by those of the store until
	// a post with it is out, then by anybody (review d70f746 B49-1)
	object := fmt.Sprintf("%032x", time.Now().UnixNano())
	if _, err := a.DB.Exec(t.Context(), `INSERT INTO uploads (token, kind, bucket, key, mime, size, actor_type, direct, state)
		VALUES ($1, 'video', 'public', 'v/' || $1 || '.mp4', 'video/mp4', 10, 'system', true, 'ready')`, object); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(t.Context(), `UPDATE videos SET state='ready', error='', object=$2, width=1280, height=720 WHERE id=$1`, int64(v["id"].(float64)), object); err != nil {
		t.Fatal(err)
	}
	url, _ := owner.want(200, "", "GET", one, nil)["url"].(string)
	if len(url) < 20 {
		t.Fatalf("its address: %q", url)
	}
	short := strings.TrimPrefix(url, "/api/v1")
	newClient(t).want(404, "VIDEO_NOT_FOUND", "GET", short, nil)
	other.want(404, "VIDEO_NOT_FOUND", "GET", short, nil)
	kitchen.want(404, "VIDEO_NOT_FOUND", "GET", short, nil)
	if loc := owner.redirect(short); !strings.HasSuffix(loc, ".mp4") {
		t.Fatalf("its store reads it before it is posted: %q", loc)
	}
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/posts", f.branchID), map[string]any{"body": "看一下这条",
		"media": []map[string]any{{"t": "video", "video": v["id"]}}})
	// its first video waits for the platform: nobody else reads it yet
	newClient(t).want(404, "VIDEO_NOT_FOUND", "GET", short, nil)
	if _, err := a.DB.Exec(t.Context(), `UPDATE posts SET status='published' WHERE branch_id=$1 AND status='pending'`, f.branchID); err != nil {
		t.Fatal(err)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = noFollow.Get(server.URL + url)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") == "" || res.Header.Get("Cache-Control") != "private, max-age=300" {
		t.Fatalf("read: %d %v", res.StatusCode, res.Header)
	}
	newClient(t).want(404, "VIDEO_NOT_FOUND", "GET", "/videos/00000000000000000000000000000000", nil)
	// its copy at 480p, once there is one
	small := strings.TrimPrefix(url, "/api/v1") + "/small"
	newClient(t).want(404, "VIDEO_NOT_FOUND", "GET", small, nil)
	if _, err := a.DB.Exec(t.Context(), `UPDATE videos SET small_object=object, small_size=5 WHERE id=$1`, int64(v["id"].(float64))); err != nil {
		t.Fatal(err)
	}
	if res, err = noFollow.Get(server.URL + "/api/v1" + small); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || !strings.HasSuffix(res.Header.Get("Location"), ".mp4") {
		t.Fatalf("read at 480p: %d %v", res.StatusCode, res.Header)
	}

	// the platform's page
	admin := adminClient(t)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/community/video-rules", nil)
	owner.want(401, "UNAUTHENTICATED", "PUT", "/admin/community/video-rules", map[string]any{})
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/community/video-use", nil)
	if u := admin.want(200, "", "GET", "/admin/community/video-use?days=7&tz=Asia/Manila", nil); u["days"] != 7.0 || u["store"].(float64) < 1 || u["kept"] == nil {
		t.Fatalf("how much is used: %v", u)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/community/video-use?days=x", nil)
	page := admin.want(200, "", "GET", "/admin/community/video-rules", nil)
	rules := page["defaults"].(map[string]any)
	t.Cleanup(func() {
		rules["max_mins"] = 30
		admin.want(200, "", "PUT", "/admin/community/video-rules", rules)
	})
	rules["max_mins"] = 10
	admin.want(200, "", "PUT", "/admin/community/video-rules", rules)
	if room := owner.want(200, "", "GET", base, nil); room["max_secs"].(float64) != 600 {
		t.Fatalf("ten minutes now: %v", room)
	}
	rules["max_mins"] = 500
	admin.want(422, "VALIDATION", "PUT", "/admin/community/video-rules", rules)
}

// putRaw sends a body as it is.
// redirect is where a path sends the signed-in client, "" when it answers otherwise.
func (c *client) redirect(path string) string {
	c.t.Helper()
	req, _ := http.NewRequest("GET", server.URL+"/api/v1"+path, nil)
	req.Header.Set("X-Forwarded-For", c.ip)
	for k, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	res.Body.Close()
	return res.Header.Get("Location")
}

func (c *client) putRaw(path string, body []byte) int {
	c.t.Helper()
	req, err := http.NewRequest(http.MethodPut, server.URL+"/api/v1"+path, bytes.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Requested-With", "test")
	req.Header.Set("X-Forwarded-For", c.ip)
	for k, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// A customer's over HTTP: their own alone, and the platform looks at a post
// by its link.
func TestCustomerVideoOverHTTP(t *testing.T) {
	f := newFixture(t)
	m := storage.NewMem()
	a.UseObjects(m)
	t.Cleanup(func() { a.UseObjects(nil); m.Close() })
	ann, bob := verifiedCustomer(t), verifiedCustomer(t)
	const base = "/customer/videos"
	in := map[string]any{"route": "local", "start": 0, "end": 40, "parts": 1, "source": map[string]any{"name": "clip.mov", "size": 9 << 20, "secs": 40,
		"w": 1080, "h": 1920, "codec": "hevc", "print": "99112233445566778899"}}
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", base, nil)
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "POST", base, in)
	ann.want(403, "COMMUNITY_GATE", "POST", base, in)
	ann.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	if room := ann.want(200, "", "GET", base+"?plaza_id=x", nil); room["on"] != true || room["day"].(float64) != 1 || room["first"].(float64) != 3 {
		t.Fatalf("what a new customer may send: %v", room)
	}
	v := ann.want(200, "", "POST", base, in)
	one := fmt.Sprintf("%s/%.0f", base, v["id"])
	for _, r := range [][2]string{{"GET", one}, {"DELETE", one}, {"POST", one + "/parts"}, {"POST", one + "/parts/1/done"}, {"POST", one + "/finish"}, {"POST", one + "/raw"}} {
		newClient(t).want(403, "PHONE_NOT_VERIFIED", r[0], r[1], map[string]any{})
		bob.want(404, "VIDEO_NOT_FOUND", r[0], r[1], map[string]any{"parts": []map[string]any{{"n": 1, "size": 64}}})
	}
	if st := ann.putRaw(one+"/parts/1", bytes.Repeat([]byte("a"), 64)); st != 200 {
		t.Fatalf("a piece through the server: %d", st)
	}
	if v := ann.want(200, "", "POST", one+"/finish", map[string]any{}); v["state"] != "joining" {
		t.Fatalf("handed over: %v", v)
	}
	ann.want(200, "", "DELETE", one, nil)

	// a post of the store's, by its link
	owner, admin := login(t, f.owner), adminClient(t)
	ids := owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/posts", f.branchID), map[string]any{"body": "看一下这条"})["ids"].([]any)
	link := map[string]any{"link": fmt.Sprintf("https://example.test/p/%.0f", ids[0])}
	owner.want(401, "UNAUTHENTICATED", "POST", "/admin/community/cases", link)
	c := admin.want(200, "", "POST", "/admin/community/cases", link)
	if d := admin.want(200, "", "GET", fmt.Sprintf("/admin/community/cases/%.0f", c["id"]), nil); d["priority"].(float64) != 1 {
		t.Fatalf("its case: %v", d)
	}
	admin.want(422, "VALIDATION", "POST", "/admin/community/cases", map[string]any{"link": "nothing"})
}
