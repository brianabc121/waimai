package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// A picture uploaded straight to the object store, over HTTP: who may ask
// for a ticket, where the picture's address leads, and what a customer's
// page names it as (docs/OBJECT_STORAGE_DESIGN.md).
func TestDirectUploadOverHTTP(t *testing.T) {
	f := newFixture(t)
	m := storage.NewMem()
	a.UseObjects(m)
	t.Cleanup(func() { a.UseObjects(nil); m.Close() })
	owner, kitchen, other := login(t, f.owner), login(t, f.kitchen), login(t, newFixture(t).owner)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 32, 24)), nil); err != nil {
		t.Fatal(err)
	}
	pic := b.Bytes()
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	ask := map[string]any{"kind": "image", "mime": "image/jpeg", "size": len(pic)}

	// Only staff who may change pictures of this store get a ticket.
	newClient(t).want(401, "UNAUTHENTICATED", "POST", base+"/uploads", ask)
	kitchen.want(403, "FORBIDDEN", "POST", base+"/uploads", ask)
	other.want(404, "NOT_FOUND", "POST", base+"/uploads", ask)
	owner.want(413, "FILE_TOO_LARGE", "POST", base+"/uploads", map[string]any{"kind": "image", "mime": "image/jpeg", "size": 5 << 20})
	owner.want(422, "VALIDATION", "POST", base+"/uploads", map[string]any{"kind": "image", "mime": "text/html", "size": 10})

	tk := owner.want(200, "", "POST", base+"/uploads", ask)
	if tk["mode"] != "direct" {
		t.Fatalf("ticket %v", tk)
	}
	token := tk["token"].(string)
	owner.want(409, "UPLOAD_MISSING", "POST", base+"/uploads/"+token+"/complete", nil)
	req, _ := http.NewRequest(http.MethodPut, tk["url"].(string), bytes.NewReader(pic))
	req.Header.Set("Content-Type", "image/jpeg")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode/100 != 2 {
		t.Fatalf("put to the store: %v %v", res, err)
	}
	// Another store's staff cannot claim it, though they may upload to their own.
	other.want(404, "NOT_FOUND", "POST", base+"/uploads/"+token+"/complete", nil)
	done := owner.want(200, "", "POST", base+"/uploads/"+token+"/complete", nil)
	url := "/api/v1/images/" + token
	if done["url"] != url {
		t.Fatalf("completed: %v", done)
	}

	// The address leads to the CDN.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = noFollow.Get(server.URL + url)
	if err != nil || res.StatusCode != 302 || res.Header.Get("Location") != "https://cdn.test/p/"+token+".jpg" {
		t.Fatalf("the picture's address: %v %v", res, err)
	}
	res, _ = noFollow.Get(server.URL + "/api/v1/images/" + strings.Repeat("0", 32))
	if res.StatusCode != 404 {
		t.Fatalf("an unknown picture: %d", res.StatusCode)
	}

	// On a product, the merchant's pages keep the address a form saves back;
	// the customer's page names the CDN.
	if _, err := a.DB.Exec(context.Background(), `UPDATE menu_items SET image_url=$2 WHERE id=$1`, f.itemID, url); err != nil {
		t.Fatal(err)
	}
	read := func(c *client, path string) string {
		req, _ := http.NewRequest("GET", server.URL+"/api/v1"+path, nil)
		req.Header.Set("X-Forwarded-For", c.ip)
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, res.StatusCode, b.String())
		}
		return b.String()
	}
	if page := read(newClient(t), "/stores/"+f.slug); !strings.Contains(page, `"https://cdn.test/p/`+token+`.jpg"`) || strings.Contains(page, url) {
		t.Fatalf("the customer's page should name the CDN: %s", page)
	}
	if menu := read(owner, base+"/menu"); !strings.Contains(menu, `"`+url+`"`) {
		t.Fatal("the merchant's menu should keep the address that is saved")
	}

	// So do a store's posts and each of them opened (docs/PLAZA_PERF_DESIGN.md
	// PF9); asked for to be changed, a post has the address that is saved.
	posts, err := a.CreatePosts(context.Background(), f.branchID, 0, app.PostIn{Body: "新到的茶", Media: []app.PostMedia{{T: "image", URL: url, W: 32, H: 24}}}, uniq("k"))
	if err != nil {
		t.Fatal(err)
	}
	post := fmt.Sprintf("/posts/%d", posts.IDs[0])
	for _, path := range []string{"/stores/" + f.slug + "/posts", post, post + "?plaza=1"} {
		if page := read(newClient(t), path); !strings.Contains(page, `"https://cdn.test/p/`+token+`.jpg"`) || strings.Contains(page, url) {
			t.Fatalf("%s should name the CDN: %s", path, page)
		}
	}
	if page := read(newClient(t), post+"?edit=1"); !strings.Contains(page, `"`+url+`"`) || strings.Contains(page, "cdn.test") {
		t.Fatalf("a post to be changed keeps its addresses: %s", page)
	}

	// Through the server, as before, the picture lands in the store too.
	st, up := raw(t, owner, base+"/images", pic)
	if st != 200 || len(up["url"].(string)) != len(url) {
		t.Fatalf("proxied upload: %d %v", st, up)
	}
	// The platform's back office uploads for any store.
	admin := adminClient(t)
	tk = admin.want(200, "", "POST", fmt.Sprintf("/admin/branches/%d/uploads", f.branchID), ask)
	if tk["mode"] != "direct" {
		t.Fatalf("admin ticket %v", tk)
	}
	owner.want(404, "NOT_FOUND", "POST", base+"/uploads/"+tk["token"].(string)+"/complete", nil)

	// The storage page is the platform's only.
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/storage", nil)
	v := admin.want(200, "", "GET", "/admin/storage", nil)
	if v["driver"] != "db" || v["secret_hint"] != "" {
		t.Fatalf("storage page: %v", v)
	}
	admin.want(422, "STORAGE_INCOMPLETE", "PUT", "/admin/storage", app.StorageInput{Driver: "s3", Provider: "r2"})
	admin.want(422, "STORAGE_INCOMPLETE", "POST", "/admin/storage/test", app.StorageInput{Provider: "r2"})
}
