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

// noFollow asks for a file and answers where it leads, without going there.
func noFollow(t *testing.T, c *client, path string) (int, string, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", server.URL+"/api/v1"+path, nil)
	req.Header.Set("X-Forwarded-For", c.ip)
	for k, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode, resp.Header.Get("Location"), resp.Header.Get("Cache-Control")
}

func putTicket(t *testing.T, tk map[string]any, mime string, body []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, tk["url"].(string), bytes.NewReader(body))
	req.Header.Set("Content-Type", mime)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode/100 != 2 {
		t.Fatalf("put to the store: %v %v", res, err)
	}
	res.Body.Close()
}

// objectsInUse is the bucket while TestFilesInObjectStore runs the other
// tests with one.
var objectsInUse *storage.Mem

// With an object store in use, every other kind of file goes there too: the
// photos of doors and deliveries, the pictures of conversations, the
// customer's own picture, promotional media and banners. The flows that are
// tested with the files in the database are run again as they are; then the
// uploads straight from the browser (docs/OBJECT_STORAGE_DESIGN.md, second batch).
func TestFilesInObjectStore(t *testing.T) {
	m := storage.NewMem()
	a.UseObjects(m)
	objectsInUse = m
	t.Cleanup(func() { a.UseObjects(nil); objectsInUse = nil; m.Close() })
	ctx := context.Background()
	count := func(q string) (n int) {
		if err := a.DB.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := map[string]int{}
	kinds := []string{"door", "proof", "chat", "support"}
	for _, k := range kinds {
		before[k] = count(`SELECT count(*) FROM uploads WHERE kind='` + k + `' AND state='ready' AND bucket='private'`)
	}
	t.Run("door photo", TestMapZonesOverHTTP)
	t.Run("proof", TestDeliveryProofOverHTTP)
	t.Run("chat", TestChatCards)
	t.Run("support", TestPlatformSupport)
	for _, k := range kinds {
		if n := count(`SELECT count(*) FROM uploads WHERE kind='` + k + `' AND state='ready' AND bucket='private'`); n <= before[k] {
			t.Errorf("no file of kind %s went to the object store", k)
		}
	}
	if n := count(`SELECT count(*) FROM delivery_proofs WHERE object IS NOT NULL AND image IS NULL`); n == 0 {
		t.Error("the photo of a delivery is still kept in the database")
	}

	f := newFixture(t)
	owner, kitchen, rider, admin := login(t, f.owner), login(t, f.kitchen), login(t, f.rider), adminClient(t)
	cust, other := verifiedCustomer(t), verifiedCustomer(t)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 40, 40)), nil); err != nil {
		t.Fatal(err)
	}
	pic := b.Bytes()
	ask := func(kind string) map[string]any {
		return map[string]any{"kind": kind, "mime": "image/jpeg", "size": len(pic)}
	}

	// Who may ask for which ticket.
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/uploads", ask("avatar"))
	cust.want(422, "VALIDATION", "POST", "/customer/uploads", ask("image"))
	cust.want(422, "VALIDATION", "POST", "/customer/uploads", ask("proof"))
	rider.want(422, "VALIDATION", "POST", "/rider/uploads", ask("avatar"))
	admin.want(422, "VALIDATION", "POST", "/admin/uploads", ask("media"))
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	kitchen.want(403, "FORBIDDEN", "POST", base+"/uploads", ask("media"))

	// The customer's own picture, straight from the browser.
	tk := cust.want(200, "", "POST", "/customer/uploads", ask("avatar"))
	token := tk["token"].(string)
	cust.want(409, "UPLOAD_MISSING", "POST", "/customer/avatar?upload="+token, nil)
	putTicket(t, tk, "image/jpeg", pic)
	other.want(404, "NOT_FOUND", "POST", "/customer/avatar?upload="+token, nil)
	if me := cust.want(200, "", "POST", "/customer/avatar?upload="+token, nil); me["avatar_at"] == nil {
		t.Fatalf("profile after the picture: %v", me)
	}
	st, to, cache := noFollow(t, cust, "/customer/avatar")
	if st != 302 || !strings.Contains(to, "/private/f/avatar/"+token+".jpg") || cache != "private, no-store" {
		t.Fatalf("the picture leads to %d %q (%q)", st, to, cache)
	}
	if st, _, body := cust.raw("/customer/avatar"); st != 200 || !bytes.Equal(body, pic) {
		t.Fatalf("the picture read through its address: %d, %d bytes", st, len(body))
	}
	if st, _, _ := other.raw("/customer/avatar"); st != 404 {
		t.Fatalf("another customer's own picture: %d", st)
	}
	// a ticket is for one kind of file
	claim := cust.want(200, "", "POST", "/customer/uploads", ask("parcel_claim"))
	putTicket(t, claim, "image/jpeg", pic)
	cust.want(404, "NOT_FOUND", "POST", "/customer/avatar?upload="+claim["token"].(string), nil)
	// taking the picture away leaves the file to the clean-up
	cust.want(200, "", "DELETE", "/customer/avatar", nil)
	if st, _, _ := cust.raw("/customer/avatar"); st != 404 {
		t.Fatalf("a removed picture: %d", st)
	}

	// A promotional video: its type is told from its first bytes.
	video := append([]byte("\x00\x00\x00\x18ftypmp42"), bytes.Repeat([]byte{1}, 4000)...)
	askVideo := map[string]any{"kind": "media", "mime": "video/mp4", "size": len(video)}
	owner.want(413, "FILE_TOO_LARGE", "POST", base+"/uploads", map[string]any{"kind": "media", "mime": "image/png", "size": 3 << 20})
	tk = owner.want(200, "", "POST", base+"/uploads", askVideo)
	putTicket(t, tk, "video/mp4", video)
	md := owner.want(200, "", "POST", base+"/media?upload="+tk["token"].(string), nil)
	if md["kind"] != "video" || md["size"] != float64(len(video)) {
		t.Fatalf("the video: %v", md)
	}
	st, to, _ = noFollow(t, newClient(t), strings.TrimPrefix(md["url"].(string), "/api/v1"))
	if st != 302 || to != "https://cdn.test/p/"+tk["token"].(string)+".mp4" {
		t.Fatalf("the video leads to %d %q", st, to)
	}
	fake := append([]byte("<html><script>"), bytes.Repeat([]byte{'x'}, 3998)...)
	tk = owner.want(200, "", "POST", base+"/uploads", askVideo)
	putTicket(t, tk, "video/mp4", fake)
	owner.want(422, "UPLOAD_REJECTED", "POST", base+"/media?upload="+tk["token"].(string), nil)
	if m.Has(storage.Private, "tmp/"+tk["token"].(string)) || m.Has(storage.Public, "p/"+tk["token"].(string)+".mp4") {
		t.Fatal("a file that is not what it says stays nowhere")
	}
	// its still, through this server
	if st, out := raw(t, owner, fmt.Sprintf("%s/media/%v/poster", base, md["id"]), pic); st != 200 || out["poster_url"] == "" {
		t.Fatalf("poster: %d %v", st, out)
	}
	st, to, _ = noFollow(t, newClient(t), strings.TrimPrefix(md["url"].(string), "/api/v1")+"/poster")
	if st != 302 || !strings.HasPrefix(to, "https://cdn.test/p/") {
		t.Fatalf("the still leads to %d %q", st, to)
	}

	// A banner of the marketplace.
	bid := admin.want(200, "", "POST", "/admin/mall/banners", map[string]any{"title": "In the store", "active": true})["id"]
	tk = admin.want(200, "", "POST", "/admin/uploads", ask("banner"))
	putTicket(t, tk, "image/jpeg", pic)
	admin.want(200, "", "POST", fmt.Sprintf("/admin/mall/banners/%v/image?upload=%s", bid, tk["token"]), nil)
	shown := ""
	for _, x := range newClient(t).want(200, "", "GET", "/mall/home", nil)["banners"].([]any) {
		if x.(map[string]any)["id"] == bid {
			shown = x.(map[string]any)["image_url"].(string)
		}
	}
	st, to, _ = noFollow(t, newClient(t), strings.TrimPrefix(shown, "/api/v1"))
	if st != 302 || to != "https://cdn.test/p/"+tk["token"].(string)+".jpg" {
		t.Fatalf("the banner %q leads to %d %q", shown, st, to)
	}
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/mall/banners/%v", bid), nil)

	// The back office: what is kept, by use.
	files := admin.want(200, "", "GET", "/admin/storage/files", nil)
	seen := map[string]bool{}
	for _, x := range files["kinds"].([]any) {
		seen[x.(map[string]any)["kind"].(string)] = true
	}
	if !seen["media"] || !seen["proof"] || !seen["chat"] || files["ready"].(float64) < 5 {
		t.Fatalf("files: %v", files)
	}
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/storage/files", nil)

	// The move of the old files: only the platform sees and steers it.
	owner.want(401, "UNAUTHENTICATED", "GET", "/admin/storage/move", nil)
	owner.want(401, "UNAUTHENTICATED", "POST", "/admin/storage/move/start", nil)
	mv := admin.want(200, "", "GET", "/admin/storage/move", nil)
	// 47 kinds of old file: the 29 of PR #468, the fee's two (the photo
	// of a transfer, the code to pay into) and a group order's two (the
	// store's codes to pay into, a customer's photo of a transfer), a photo a
	// customer pays with, the small and the middle copies of pictures, and the papers a
	// flat's lister sends to be checked (house_doc, docs/HOMES_DESIGN.md §23.10),
	// the small copies of five kinds of photo staff take (staff_photos.go), and
	// those of the pictures of four kinds of conversation (file_seal.go)
	if mv["step"] == nil || len(mv["sources"].([]any)) != 47 || mv["observe_days"] != float64(14) {
		t.Fatalf("move: %v", mv)
	}
	admin.want(422, "VALIDATION", "POST", "/admin/storage/move/sideways", nil)
	admin.want(422, "VALIDATION", "POST", "/admin/storage/move/clear", map[string]any{"confirm": "ok"})
}

// keptBy says how long the browser that showed a file of a conversation may
// keep it.
func keptBy(t *testing.T, c *client, path, want string) {
	t.Helper()
	if st, _, cache := noFollow(t, c, path); st != 200 || cache != want {
		t.Fatalf("%s: %d, kept %q, want %q", path, st, cache, want)
	}
}

// The pictures of a rider's chat: a small one is kept a day by the browser of
// its two sides, the picture itself a few minutes, neither by the platform's.
func TestRiderPictureKept(t *testing.T) {
	f, ctx := newFixture(t), context.Background()
	cust, admin := verifiedCustomer(t), adminClient(t)
	id, token := f.order(t, cust)
	staff := app.Actor{Type: "admin"}
	if _, err := a.Accept(ctx, id, 0, staff); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadyAll(ctx, id, 1, staff); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AssignRider(ctx, id, f.riderID, staff); err != nil {
		t.Fatal(err)
	}
	st, up := raw(t, cust, "/customer/rider-chat/"+token+"/images", append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 400)...))
	if st != 200 {
		t.Fatalf("the picture: %d %v", st, up)
	}
	pic := fmt.Sprintf("/rider-media/%s", up["token"])
	keptBy(t, cust, pic, "private, max-age=300")
	keptBy(t, cust, pic+"?small=1", "private, max-age=86400")
	keptBy(t, admin, pic, "private, no-store")
	keptBy(t, admin, pic+"?small=1", "private, no-store")
	if st, _, _ := verifiedCustomer(t).raw(pic + "?small=1"); st != 404 {
		t.Fatalf("another customer: %d", st)
	}
}
