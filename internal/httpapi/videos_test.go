package httpapi_test

import (
	"bytes"
	"fmt"
	"net/http"
	"testing"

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

	// one that is ready is read by anybody, from the store
	if _, err := a.DB.Exec(t.Context(), `INSERT INTO uploads (token, kind, bucket, key, mime, size, actor_type, direct, state)
		VALUES ('00112233445566778899aabbccddeeff', 'video', 'public', 'v/00112233445566778899aabbccddeeff.mp4', 'video/mp4', 10, 'system', true, 'ready')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(t.Context(), `UPDATE videos SET state='ready', error='', object='00112233445566778899aabbccddeeff', width=1280, height=720 WHERE id=$1`, int64(v["id"].(float64))); err != nil {
		t.Fatal(err)
	}
	url, _ := owner.want(200, "", "GET", one, nil)["url"].(string)
	if len(url) < 20 {
		t.Fatalf("its address: %q", url)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = noFollow.Get(server.URL + url)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") == "" || res.Header.Get("Cache-Control") != "public, max-age=86400" {
		t.Fatalf("read: %d %v", res.StatusCode, res.Header)
	}
	newClient(t).want(404, "VIDEO_NOT_FOUND", "GET", "/videos/00000000000000000000000000000000", nil)

	// the platform's page
	admin := adminClient(t)
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/community/video-rules", nil)
	owner.want(401, "UNAUTHENTICATED", "PUT", "/admin/community/video-rules", map[string]any{})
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
