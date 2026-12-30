package app_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/storage"
)

func realJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, h/2, color.RGBA{200, 30, 30, 255})
	}
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, img, &jpeg.Options{Quality: 60}))
	return b.Bytes()
}

// useMem puts an object store in memory in use for one test.
func useMem(t *testing.T) *storage.Mem {
	t.Helper()
	m := storage.NewMem()
	testApp.UseObjects(m)
	t.Cleanup(func() { testApp.UseObjects(nil); m.Close() })
	return m
}

// put sends a file to a ticket's address the way a browser does.
func put(t *testing.T, tk *app.UploadTicket, mime string, body []byte) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, tk.URL, bytes.NewReader(body))
	noErr(t, err)
	req.Header.Set("Content-Type", mime)
	res, err := http.DefaultClient.Do(req)
	noErr(t, err)
	res.Body.Close()
	return res.StatusCode
}

func token(url string) string { return url[len("/api/v1/images/"):] }

func uploadState(t *testing.T, tok string) string {
	t.Helper()
	var state string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT state FROM uploads WHERE token=$1`, tok).Scan(&state))
	return state
}

func TestDirectUpload(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	owner := ownerOf(t, s.branchID).ID
	staff := app.UploadActor{Type: "staff", ID: owner}
	pic := realJPEG(t, 40, 30)

	// Without an object store the browser is told to send the file here.
	tk, err := a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	if tk.Mode != "proxy" || tk.URL != "" {
		t.Fatalf("no store: ticket %+v", tk)
	}

	m := useMem(t)
	_, err = a.BeginUpload(ctx, staff, s.branchID, "video", "image/jpeg", 10)
	wantCode(t, err, "VALIDATION")
	_, err = a.BeginUpload(ctx, staff, s.branchID, "image", "image/svg+xml", 10)
	wantCode(t, err, "VALIDATION")
	_, err = a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", app.ImageMaxBytes+1)
	wantCode(t, err, "FILE_TOO_LARGE")
	_, err = a.BeginUpload(ctx, staff, 0, "image", "image/jpeg", 10)
	wantCode(t, err, "VALIDATION") // a picture of goods belongs to a store
	_, err = a.BeginUpload(ctx, staff, 1<<40, "image", "image/jpeg", 10)
	wantCode(t, err, "NOT_FOUND")

	tk, err = a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	if tk.Mode != "direct" || len(tk.Token) != 32 || tk.Headers["Content-Type"] != "image/jpeg" {
		t.Fatalf("ticket %+v", tk)
	}
	// Not uploaded yet.
	_, err = a.CompleteUpload(ctx, staff, tk.Token)
	wantCode(t, err, "UPLOAD_MISSING")
	// The ticket is for this size and this type only.
	if code := put(t, tk, "image/jpeg", append(pic, 0)); code/100 == 2 {
		t.Fatal("a larger file was accepted")
	}
	if code := put(t, tk, "text/html", pic); code/100 == 2 {
		t.Fatal("another type was accepted")
	}
	if code := put(t, tk, "image/jpeg", pic); code/100 != 2 {
		t.Fatalf("upload refused: %d", code)
	}
	// What was uploaded is not public before it is checked.
	if m.Len(storage.Public) != 0 || !m.Has(storage.Private, "tmp/"+tk.Token) {
		t.Fatal("the upload should wait in the private bucket")
	}
	// Somebody else cannot claim it.
	_, err = a.CompleteUpload(ctx, app.UploadActor{Type: "staff", ID: owner + 1000}, tk.Token)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.CompleteUpload(ctx, app.UploadActor{Type: "admin", ID: owner}, tk.Token)
	wantCode(t, err, "NOT_FOUND")

	url, err := a.CompleteUpload(ctx, staff, tk.Token)
	noErr(t, err)
	if url != "/api/v1/images/"+tk.Token {
		t.Fatalf("url %q", url)
	}
	if !m.Has(storage.Public, "p/"+tk.Token+".jpg") || m.Has(storage.Private, "tmp/"+tk.Token) {
		t.Fatal("the file should have moved to its place")
	}
	again, err := a.CompleteUpload(ctx, staff, tk.Token)
	noErr(t, err)
	if again != url {
		t.Fatal("completing twice should answer the same")
	}
	to, err := a.ImageLocation(ctx, tk.Token)
	noErr(t, err)
	if to != "https://cdn.test/p/"+tk.Token+".jpg" {
		t.Fatalf("location %q", to)
	}
	// Sending to the ticket's address again changes nothing that was placed.
	put(t, tk, "image/jpeg", bytes.Repeat([]byte{1}, len(pic)))
	got, err := m.Get(ctx, storage.Public, "p/"+tk.Token+".jpg", 0, "")
	noErr(t, err)
	if !bytes.Equal(got, pic) {
		t.Fatal("the placed file changed")
	}

	// A file that is not what it says it is: deleted at once.
	junk := []byte(strings.Repeat("<script>", 20))
	tk, err = a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(junk)))
	noErr(t, err)
	if code := put(t, tk, "image/jpeg", junk); code/100 != 2 {
		t.Fatalf("upload refused: %d", code)
	}
	_, err = a.CompleteUpload(ctx, staff, tk.Token)
	wantCode(t, err, "UPLOAD_REJECTED")
	_, err = a.CompleteUpload(ctx, staff, tk.Token)
	wantCode(t, err, "UPLOAD_REJECTED")
	if m.Has(storage.Private, "tmp/"+tk.Token) || m.Len(storage.Public) != 3 /* the picture and its two smaller copies */ || uploadState(t, tk.Token) != "rejected" {
		t.Fatal("a rejected upload should be gone")
	}
	_, err = a.ImageLocation(ctx, tk.Token)
	wantCode(t, err, "NOT_FOUND")

	// Put again between the check and the copy: what was checked is not
	// what would be placed, so it is refused (codex review 979ad91 M9).
	tk, err = a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	put(t, tk, "image/jpeg", pic)
	swapped := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{7}, len(pic)-4)...)
	m.BeforeCopy = func(storage.Bucket, string) { m.BeforeCopy = nil; put(t, tk, "image/jpeg", swapped) }
	_, err = a.CompleteUpload(ctx, staff, tk.Token)
	wantCode(t, err, "UPLOAD_REJECTED")
	if m.Has(storage.Public, "p/"+tk.Token+".jpg") || m.Has(storage.Private, "tmp/"+tk.Token) || uploadState(t, tk.Token) != "rejected" {
		t.Fatal("a file put again while it was checked should not be placed")
	}

	// A JPEG header on something that is not a picture.
	fake := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{7}, 64)...)
	tk, err = a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(fake)))
	noErr(t, err)
	put(t, tk, "image/jpeg", fake)
	_, err = a.CompleteUpload(ctx, staff, tk.Token)
	wantCode(t, err, "UPLOAD_REJECTED")

	// A picture sent through this server lands in the store too.
	url, err = a.AddImage(ctx, staff, s.branchID, pic)
	noErr(t, err)
	if len(token(url)) != 32 || !m.Has(storage.Public, "p/"+token(url)+".jpg") || uploadState(t, token(url)) != "ready" {
		t.Fatalf("proxied picture %q is not in the store", url)
	}
	_, err = a.AddImage(ctx, staff, s.branchID, fake)
	wantCode(t, err, "VALIDATION")

	// With direct uploads switched off everything goes through the server.
	// (covered by the settings: UPLOAD_DIRECT=off answers "proxy")

	// No more than twenty tickets wait at a time.
	for i := 0; ; i++ {
		_, err = a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", 100)
		if err != nil {
			wantCode(t, err, "UPLOAD_LIMIT")
			if i != 20 {
				t.Fatalf("limit after %d tickets, want 20", i)
			}
			break
		}
	}
}

func TestUploadCleanup(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	m := useMem(t)
	owner := ownerOf(t, s.branchID).ID
	staff := app.UploadActor{Type: "staff", ID: owner}
	pic := realJPEG(t, 20, 20)
	add := func() string {
		url, err := a.AddImage(ctx, staff, s.branchID, pic)
		noErr(t, err)
		return url
	}
	age := func(url, col string, days int) {
		_, err := a.DB.Exec(ctx, `UPDATE uploads SET `+col+` = now() - make_interval(days => $2) WHERE token=$1`, token(url), days)
		noErr(t, err)
	}
	inPlace := func(url string) bool { return m.Has(storage.Public, "p/"+token(url)+".jpg") }
	inTrash := func(url string) bool { return m.Has(storage.Private, "trash/public/p/"+token(url)+".jpg") }

	// 1. a ticket nobody used; 2. a file nobody reported
	unused, err := a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	silent, err := a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	put(t, silent, "image/jpeg", pic)
	fresh, err := a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	put(t, fresh, "image/jpeg", pic)
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET created_at = now() - interval '25 hours' WHERE token = ANY($1)`, []string{unused.Token, silent.Token})
	noErr(t, err)

	// 4. checked, never used; in use five ways; used once, then replaced
	never, neverYoung := add(), add()
	onItem, onPhotos, onBrand, onBrandItem, onStore := add(), add(), add(), add(), add()
	replaced := add()
	cat, err := a.SaveCategory(ctx, s.branchID, 0, app.CategoryInput{Name: "P"})
	noErr(t, err)
	item, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "pictured", Price: 100, ImageURL: replaced})
	noErr(t, err)
	// the CDN's address of a picture counts as a use too
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET photos = jsonb_build_array($2::text) WHERE id=$1`, item, "https://cdn.test/p/"+token(onPhotos)+".jpg")
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE brands SET logo_url=$2 WHERE branch_id=$1 AND is_main`, s.branchID, onBrand)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO brand_items (brand_id, item_id, image_url) SELECT b.id, $2, $3 FROM brands b WHERE b.branch_id=$1 AND b.is_main`,
		s.branchID, item, onBrandItem)
	noErr(t, err)
	_, err = a.SaveStorePictures(ctx, s.branchID, app.StorePictures{LogoURL: onStore}, app.Actor{Type: "staff"})
	noErr(t, err)

	noErr(t, a.CleanUploads(ctx)) // counts "replaced" as in use
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET image_url=$2 WHERE id=$1`, item, onItem)
	noErr(t, err)
	for _, u := range []string{never, onItem, onPhotos, onBrand, onBrandItem, onStore} {
		age(u, "confirmed_at", 8)
	}
	noErr(t, a.CleanUploads(ctx))

	if uploadState(t, unused.Token) != "expired" || uploadState(t, silent.Token) != "expired" || m.Has(storage.Private, "tmp/"+silent.Token) {
		t.Fatal("old tickets should have expired and their files gone")
	}
	if uploadState(t, fresh.Token) != "pending" || !m.Has(storage.Private, "tmp/"+fresh.Token) {
		t.Fatal("a ticket of today should wait")
	}
	if uploadState(t, token(never)) != "trashed" || inPlace(never) || !inTrash(never) {
		t.Fatal("a picture never used should be in the trash after a week")
	}
	if uploadState(t, token(neverYoung)) != "ready" || !inPlace(neverYoung) {
		t.Fatal("a picture uploaded today should stay")
	}
	for name, u := range map[string]string{"item": onItem, "photos": onPhotos, "brand": onBrand, "brand item": onBrandItem, "store": onStore} {
		if uploadState(t, token(u)) != "ready" || !inPlace(u) {
			t.Fatalf("the picture in use on the %s was removed", name)
		}
	}
	// 5. replaced a moment ago: stays for a day, then goes
	if uploadState(t, token(replaced)) != "ready" {
		t.Fatal("a picture replaced just now should stay for a day")
	}
	age(replaced, "used_at", 2)
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, token(replaced)) != "trashed" || !inTrash(replaced) {
		t.Fatal("a replaced picture should be in the trash after a day")
	}
	_, err = a.ImageLocation(ctx, token(replaced))
	wantCode(t, err, "NOT_FOUND")

	// The trash gives back for 30 days.
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM uploads WHERE token=$1`, token(replaced)).Scan(&id))
	noErr(t, a.RestoreUpload(ctx, id))
	if uploadState(t, token(replaced)) != "ready" || !inPlace(replaced) || inTrash(replaced) {
		t.Fatal("restore should put the picture back")
	}
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, token(replaced)) != "ready" {
		t.Fatal("a restored picture gets a day to be used again")
	}
	age(never, "trashed_at", 31)
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, token(never)) != "deleted" || inTrash(never) {
		t.Fatal("the trash should be emptied after 30 days")
	}
	wantCode(t, a.RestoreUpload(ctx, id+100000), "NOT_FOUND")
}

// Every column that looks like it holds a picture's address must be listed
// in imageRefs, or pictures used only there are deleted by the clean-up
// (docs/CODE_REVIEW_FIX_PLAN.md M13).
func TestImageRefsComplete(t *testing.T) {
	ctx := context.Background()
	listed := map[string]bool{}
	for _, c := range app.ImageRefColumns() {
		listed[c] = true
	}
	// Columns that match the pattern and never hold an uploaded picture.
	notPictures := map[string]bool{
		"option_templates.icon":    true, // an emoji
		"hq_option_templates.icon": true, // an emoji
		"store_categories.icon":    true, // an emoji
		"yp_categories.icon":       true, // an emoji (docs/YELLOW_PAGES_DESIGN.md)
		"hire_industries.icon":     true, // the name of a drawn icon (docs/OPEN_HIRING_DESIGN.md §3)
		"hire_posts.poster":        true, // store or person (docs/OPEN_HIRING_DESIGN.md §4)
		"hire_posts.poster_name":   true, // what a person posting a job goes by
		// the token of a group's picture, kept in chat_group_images (docs/CUSTOMER_GROUP_DESIGN.md §17.1)
		"chat_group_messages.image": true,
		// the same kind of token: the picture the owner gave a group customers
		// made, which the groups' clean-up keeps while it is the group's
		// (docs/USER_GROUP_DESIGN.md §4, groupCleanup)
		"chat_groups.avatar": true,
		// an http(s) link to a photo a partner warehouse keeps on its own
		// site, never one of ours (docs/PARCEL_DESIGN.md §19)
		"parcels.photo_link": true,
		// an emoji (docs/CHECKLIST_DESIGN.md §6.1)
		"checklists.icon":     true,
		"checklist_runs.icon": true,
		// an emoji (docs/TRAINING_DESIGN.md §15)
		"training_templates.icon": true,
	}
	rows, err := testApp.DB.Query(ctx, `SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND data_type IN ('text', 'character varying', 'jsonb', 'json', 'ARRAY')
		AND column_name ~ '(image|logo|cover|icon|photo|avatar|picture|banner|poster)' AND column_name !~ '(_at|_token)$'
		ORDER BY 1`)
	noErr(t, err)
	defer rows.Close()
	n := 0
	for rows.Next() {
		var col string
		noErr(t, rows.Scan(&col))
		n++
		if !listed[col] && !notPictures[col] {
			t.Errorf("%s looks like it holds a picture's address: add it to imageRefs in internal/app/uploads.go, or to notPictures here if it never does", col)
		}
	}
	if n < 5 {
		t.Fatalf("only %d candidate columns found: the query is broken", n)
	}
	// A column named "object" holds the token of a file in the object store.
	objs, err := testApp.DB.Query(ctx, `SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name ~ '(^|_)object$' ORDER BY 1`)
	noErr(t, err)
	defer objs.Close()
	n = 0
	for objs.Next() {
		var col string
		noErr(t, objs.Scan(&col))
		n++
		if !listed[col] {
			t.Errorf("%s holds a file of the object store: add it to objectRefs in internal/app/uploads.go", col)
		}
	}
	if n < 8 {
		t.Fatalf("only %d object columns found: the query is broken", n)
	}
	for c := range listed {
		var ok bool
		tc := strings.SplitN(c, ".", 2)
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name=$2)`, tc[0], tc[1]).Scan(&ok))
		if !ok {
			t.Errorf("imageRefs lists %s, which does not exist", c)
		}
	}
}

func checkOf(t *testing.T, checks []app.StorageCheck, id string) app.StorageCheck {
	t.Helper()
	for _, c := range checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no check %s in %+v", id, checks)
	return app.StorageCheck{}
}

// The back office page: saving, the test and the bucket set-up.
func TestAdminStorage(t *testing.T) {
	need(t)
	ctx := context.Background()
	actor := adminActor(t)
	clear := func() { _, _ = testApp.DB.Exec(ctx, `DELETE FROM platform_settings`) }
	clear()
	t.Cleanup(clear)
	a := settingsApp(t, config.Config{PublicBaseURL: "https://order.example.com", StoreSiteDomain: "example.com"})
	const origin = "https://admin.example.com"

	v, err := a.AdminStorage(ctx, origin)
	noErr(t, err)
	if v.Driver != "db" || v.Provider != "r2" || v.SecretHint != "" || !v.Direct {
		t.Fatalf("before anything is saved: %+v", v)
	}
	if got := strings.Join(v.Origins, " "); got != "https://order.example.com https://admin.example.com https://example.com https://*.example.com" {
		t.Fatalf("origins %q", got)
	}

	// Switching to a store that is not filled in, or cannot be reached, is refused.
	_, _, err = a.AdminSaveStorage(ctx, actor, app.StorageInput{Driver: "s3", Provider: "r2"}, origin)
	wantCode(t, err, "STORAGE_INCOMPLETE")
	_, _, err = a.AdminSaveStorage(ctx, actor, app.StorageInput{Driver: "s3", Provider: "minio", Endpoint: "http://127.0.0.1:1",
		AccessKeyID: "k", Secret: "secret-secret-1234", PublicBucket: "a", PrivateBucket: "a", CDNBase: "https://img.example.com"}, origin)
	wantCode(t, err, "STORAGE_INCOMPLETE") // one bucket for both
	_, checks, err := a.AdminSaveStorage(ctx, actor, app.StorageInput{Driver: "s3", Provider: "minio", Endpoint: "http://127.0.0.1:1",
		AccessKeyID: "k", Secret: "secret-secret-1234", PublicBucket: "a", PrivateBucket: "b", CDNBase: "https://img.example.com"}, origin)
	wantCode(t, err, "STORAGE_TEST_FAILED")
	if checkOf(t, checks, "connect").State != "bad" {
		t.Fatalf("checks %+v", checks)
	}
	_, _, err = a.AdminSaveStorage(ctx, actor, app.StorageInput{Driver: "ftp"}, origin)
	wantCode(t, err, "VALIDATION")
	v, err = a.AdminStorage(ctx, origin)
	noErr(t, err)
	if v.Driver != "db" || v.AccessKeyID != "" {
		t.Fatalf("a refused save left something behind: %+v", v)
	}
	// The values can be kept while files stay in the database.
	off := false
	v, _, err = a.AdminSaveStorage(ctx, actor, app.StorageInput{Driver: "db", Provider: "r2", Endpoint: "8f3c21d0a7b94e6f9d2a5c1e7b604a13",
		AccessKeyID: "k", Secret: "secret-secret-1234", PublicBucket: "a", PrivateBucket: "b", CDNBase: "https://img.example.com/", Direct: &off}, origin)
	noErr(t, err)
	if v.Driver != "db" || v.SecretHint != "••••••••1234" || v.EndpointURL != "https://8f3c21d0a7b94e6f9d2a5c1e7b604a13.r2.cloudflarestorage.com" ||
		v.CDNBase != "https://img.example.com" || v.Direct || v.UpdatedAt == nil {
		t.Fatalf("saved: %+v", v)
	}
	s := newStore(t, false)
	if tk, err := a.BeginUpload(ctx, app.UploadActor{Type: "staff", ID: 1}, s.branchID, "image", "image/jpeg", 10); err != nil || tk.Mode != "proxy" {
		t.Fatalf("files stay in the database: %+v %v", tk, err)
	}

	// The rest needs a real S3-compatible server.
	real := storage.ForTest(t)
	rc := real.Config()
	in := app.StorageInput{Driver: "s3", Provider: "minio", Endpoint: rc.Endpoint, AccessKeyID: rc.AccessKeyID, Secret: rc.SecretKey,
		PublicBucket: rc.PublicBucket, PrivateBucket: rc.PrivateBucket, CDNBase: rc.CDNBase, Direct: &off}
	checks, err = a.AdminTestStorage(ctx, &in, origin)
	noErr(t, err)
	for _, id := range []string{"connect", "readwrite", "ticket", "private", "cdn"} {
		if c := checkOf(t, checks, id); c.State != "ok" {
			t.Fatalf("check %s: %+v", id, c)
		}
	}
	if c := checkOf(t, checks, "lifecycle_tmp"); c.State != "warn" {
		t.Fatalf("no lifetime is set yet: %+v", c)
	}
	v, _, err = a.AdminSaveStorage(ctx, actor, in, origin)
	noErr(t, err)
	if v.Driver != "s3" {
		t.Fatalf("saved: %+v", v)
	}
	checks, err = a.AdminSetupStorage(ctx, actor, origin)
	noErr(t, err)
	if checkOf(t, checks, "lifecycle_tmp").State != "ok" || checkOf(t, checks, "lifecycle_trash").State != "ok" {
		t.Fatalf("after the set-up: %+v", checks)
	}

	// Uploads now go to the store: through the server while direct is off...
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	pic := realJPEG(t, 30, 30)
	tk, err := a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	if tk.Mode != "proxy" {
		t.Fatalf("direct is off: %+v", tk)
	}
	url, err := a.AddImage(ctx, staff, s.branchID, pic)
	noErr(t, err)
	to, err := a.ImageLocation(ctx, token(url))
	noErr(t, err)
	res, err := http.Get(to)
	noErr(t, err)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("the picture at %s: %d %v", to, res.StatusCode, res.Header)
	}
	// ...and straight from the browser once it is on. The secret is kept when left empty.
	on := true
	in.Secret, in.Direct = "", &on
	_, _, err = a.AdminSaveStorage(ctx, actor, in, origin)
	noErr(t, err)
	tk, err = a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	if tk.Mode != "direct" {
		t.Fatalf("direct is on: %+v", tk)
	}
	if code := put(t, tk, "image/jpeg", append(pic, 0)); code/100 == 2 {
		t.Fatal("a larger file was accepted by the store")
	}
	if code := put(t, tk, "image/jpeg", pic); code/100 != 2 {
		t.Fatalf("upload refused: %d", code)
	}
	url, err = a.CompleteUpload(ctx, staff, tk.Token)
	noErr(t, err)
	to, err = a.ImageLocation(ctx, token(url))
	noErr(t, err)
	if res, err := http.Get(to); err != nil || res.StatusCode != 200 {
		t.Fatalf("the uploaded picture at %s: %v", to, err)
	}
	// Another process picks the store up from the saved settings.
	b := settingsApp(t, config.Config{})
	if _, err := b.ImageLocation(ctx, token(url)); err != nil {
		t.Fatalf("a second process: %v", err)
	}
	// Back to the database: new pictures go there, and the ones in the store
	// are still found and still looked after.
	in.Driver = "db"
	_, _, err = a.AdminSaveStorage(ctx, actor, in, origin)
	noErr(t, err)
	inStore := url
	url, err = a.AddImage(ctx, staff, s.branchID, pic)
	noErr(t, err)
	if len(token(url)) != 24 {
		t.Fatalf("back in the database: %q", url)
	}
	if tk, err := a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", 10); err != nil || tk.Mode != "proxy" {
		t.Fatalf("back in the database: %+v %v", tk, err)
	}
	if _, err := a.ImageLocation(ctx, token(inStore)); err != nil {
		t.Fatalf("a picture in the store after switching back: %v", err)
	}
	noErr(t, a.CleanUploads(ctx))
}

// Files other than pictures of goods: a file is in use while the row that
// names it is there; private files leave the trash after a week; and the
// comparison of the buckets with the table finds what the rest missed.
func TestObjectFilesCleanup(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	m := useMem(t)
	admin := adminActor(t)
	_, err := a.DB.Exec(ctx, `DELETE FROM upload_strays`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `DELETE FROM upload_runs`)
	noErr(t, err)
	pic := realJPEG(t, 16, 16)
	objectOf := func(q string, args ...any) string {
		var o string
		noErr(t, a.DB.QueryRow(ctx, q, args...).Scan(&o))
		return o
	}
	age := func(tok, col string, days int) {
		_, err := a.DB.Exec(ctx, `UPDATE uploads SET `+col+` = now() - make_interval(days => $2) WHERE token=$1`, tok, days)
		noErr(t, err)
	}

	// promotional media: public, in use while its row is there
	md, err := a.AddMedia(ctx, s.branchID, app.Upload{Data: pic}, app.MediaInput{})
	noErr(t, err)
	mediaTok := objectOf(`SELECT object FROM store_media WHERE id=$1`, md.ID)
	f, err := a.OpenMedia(ctx, md.URL[len("/api/v1/media/"):])
	noErr(t, err)
	if f.URL != "https://cdn.test/p/"+mediaTok+".jpg" || !m.Has(storage.Public, "p/"+mediaTok+".jpg") {
		t.Fatalf("media is read from %q", f.URL)
	}
	// a picture of a conversation with the platform: private, sealed, and
	// opened by this server (file_seal.go)
	tok, err := a.AddSupportImage(ctx, app.StoreParty(s.branchID), false, app.Upload{Data: pic})
	noErr(t, err)
	chatTok := objectOf(`SELECT object FROM support_images WHERE token=$1`, tok)
	file, err := a.ChatImage(ctx, tok)
	noErr(t, err)
	if !bytes.Equal(file.Data, pic) || file.URL != "" || !m.Has(storage.Private, "f/support/"+chatTok+".bin") {
		t.Fatalf("the picture of a conversation: %d bytes, %q", len(file.Data), file.URL)
	}
	// a customer's own picture: private, read through an address good for five minutes
	cid := eater(t, s)
	_, err = a.SaveAvatar(ctx, cid, &app.Upload{Data: pic})
	noErr(t, err)
	file, err = a.Avatar(ctx, cid)
	noErr(t, err)
	if file.Data != nil || file.URL == "" {
		t.Fatalf("a customer's own picture: %+v", file)
	}
	res, err := http.Get(file.URL)
	noErr(t, err)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("its address answers %d", res.StatusCode)
	}
	m.Now = func() time.Time { return time.Now().Add(6 * time.Minute) }
	res, err = http.Get(file.URL)
	noErr(t, err)
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("the address still works after its five minutes: %d", res.StatusCode)
	}
	m.Now = time.Now

	// In use: both stay, however old.
	age(mediaTok, "confirmed_at", 30)
	age(chatTok, "confirmed_at", 30)
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, mediaTok) != "ready" || uploadState(t, chatTok) != "ready" {
		t.Fatal("files in use were removed")
	}
	// Their rows go: a day later the files are in the trash.
	noErr(t, a.DeleteMedia(ctx, s.branchID, md.ID))
	_, err = a.DB.Exec(ctx, `DELETE FROM support_images WHERE token=$1`, tok)
	noErr(t, err)
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, mediaTok) != "ready" {
		t.Fatal("a file let go just now waits a day")
	}
	age(mediaTok, "used_at", 2)
	age(chatTok, "used_at", 2)
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, mediaTok) != "trashed" || uploadState(t, chatTok) != "trashed" ||
		!m.Has(storage.Private, "trash/private/f/support/"+chatTok+".bin") || m.Has(storage.Private, "f/support/"+chatTok+".bin") {
		t.Fatal("files nothing names should be in the trash")
	}
	// the trash, as the back office lists it
	list, total, err := a.AdminStorageTrash(ctx, chatTok, 1)
	noErr(t, err)
	if total != 1 || len(list) != 1 || !list[0].Private || list[0].Kind != "support" || list[0].GoneAt.Sub(list[0].TrashedAt) > 8*24*time.Hour {
		t.Fatalf("trash: %+v", list)
	}
	// private files are gone for good after a week, public ones after a month
	age(mediaTok, "trashed_at", 8)
	age(chatTok, "trashed_at", 8)
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, chatTok) != "deleted" || uploadState(t, mediaTok) != "trashed" {
		t.Fatalf("after 8 days in the trash: private %s, public %s", uploadState(t, chatTok), uploadState(t, mediaTok))
	}
	// brought back, the public one is where it was
	url, err := a.AdminRestoreUpload(ctx, admin, list0(t, a, mediaTok))
	noErr(t, err)
	if url != "https://cdn.test/p/"+mediaTok+".jpg" || !m.Has(storage.Public, "p/"+mediaTok+".jpg") {
		t.Fatalf("restored to %q", url)
	}
	files, err := a.AdminStorageFiles(ctx)
	noErr(t, err)
	if files.MovedToTrash < 2 || files.Deleted < 1 || files.ReconciledAt == nil {
		t.Fatalf("what the clean-up did: %+v", files)
	}

	// The comparison: a file no row knows, and a row whose file is gone.
	noErr(t, m.Put(ctx, storage.Public, "p/stranger.jpg", "image/jpeg", "", pic))
	noErr(t, m.Put(ctx, storage.Public, "selftest/x.txt", "text/plain", "", []byte("x")))
	lost, err := a.AddImage(ctx, app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}, s.branchID, pic)
	noErr(t, err)
	noErr(t, m.Delete(ctx, storage.Public, "p/"+token(lost)+".jpg"))
	found, err := a.ReconcileUploads(ctx)
	noErr(t, err)
	if found.Orphans != 0 || found.Missing != 0 {
		t.Fatalf("what is an hour young is left alone: %+v", found)
	}
	m.Now = func() time.Time { return time.Now().Add(-2 * time.Hour) } // the stranger has been there a while
	noErr(t, m.Put(ctx, storage.Public, "p/stranger.jpg", "image/jpeg", "", pic))
	m.Now = time.Now
	age(token(lost), "created_at", 1)
	found, err = a.AdminReconcileStorage(ctx, admin)
	noErr(t, err)
	if found.Orphans != 1 || found.Missing != 1 {
		t.Fatalf("the comparison found %+v", found)
	}
	files, err = a.AdminStorageFiles(ctx)
	noErr(t, err)
	if len(files.Strays) != 2 {
		t.Fatalf("strays: %+v", files.Strays)
	}
	// nothing was deleted by the comparison; the administrator settles each
	if !m.Has(storage.Public, "p/stranger.jpg") || uploadState(t, token(lost)) != "ready" {
		t.Fatal("the comparison must not delete anything")
	}
	for _, st := range files.Strays {
		noErr(t, a.AdminResolveStray(ctx, admin, st.ID))
	}
	if m.Has(storage.Public, "p/stranger.jpg") || uploadState(t, token(lost)) != "deleted" {
		t.Fatal("settled strays should be gone")
	}
	found, err = a.ReconcileUploads(ctx)
	noErr(t, err)
	if found.Orphans != 0 || found.Missing != 0 {
		t.Fatalf("after settling: %+v", found)
	}
}

func list0(t *testing.T, a *app.App, tok string) int64 {
	t.Helper()
	var id int64
	noErr(t, a.DB.QueryRow(context.Background(), `SELECT id FROM uploads WHERE token=$1`, tok).Scan(&id))
	return id
}

// Moving the files kept in the database to the object store: copied and
// compared, read from the store while the bytes are still kept, back from
// the database with one switch, and the bytes cleared only on a say-so.
func TestMoveFilesToObjectStore(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	reset := func() {
		_, err := a.DB.Exec(ctx, `UPDATE file_move SET status='idle', read_from='store', copied=0, copied_bytes=0, cleared=0, started_at=NULL, copied_at=NULL, cleared_at=NULL`)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `DELETE FROM file_move_failures`)
		noErr(t, err)
	}
	reset()
	t.Cleanup(reset)
	// Files from before the object store: in the database.
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	pic, pic2 := realJPEG(t, 24, 24), realJPEG(t, 30, 30)
	url, err := a.AddImage(ctx, staff, s.branchID, pic)
	noErr(t, err)
	if len(token(url)) != 24 {
		t.Fatalf("without an object store a picture is kept in the database: %s", url)
	}
	video := append([]byte("\x00\x00\x00\x18ftypmp42"), bytes.Repeat([]byte{3}, 3000)...)
	md, err := a.AddMedia(ctx, s.branchID, app.Upload{Data: video}, app.MediaInput{})
	noErr(t, err)
	_, err = a.SetMediaPoster(ctx, s.branchID, md.ID, app.Upload{Data: pic2})
	noErr(t, err)
	chat, err := a.AddSupportImage(ctx, app.StoreParty(s.branchID), false, app.Upload{Data: pic2})
	noErr(t, err)
	mediaTok := md.URL[len("/api/v1/media/"):]

	_, err = a.AdminMoveFiles(ctx, admin, "start")
	wantCode(t, err, "STORAGE_OFF")
	m := useMem(t)
	before, err := a.AdminStorageMove(ctx)
	noErr(t, err)
	if before.Step != "ready" || before.ToCopy < 4 {
		t.Fatalf("before the move: %+v", before)
	}
	if n, err := a.MoveFilesStep(ctx); err != nil || n != 0 {
		t.Fatalf("nothing moves until it is started: %d %v", n, err)
	}
	_, err = a.AdminClearMoved(ctx, admin, "CLEAR")
	wantCode(t, err, "MOVE_NOT_DONE")

	// 1. copy
	v, err := a.AdminMoveFiles(ctx, admin, "start")
	noErr(t, err)
	if v.Step != "copying" {
		t.Fatalf("started: %+v", v)
	}
	for i := 0; i < 200; i++ {
		_, err := a.MoveFilesStep(ctx)
		noErr(t, err)
		if v, err = a.AdminStorageMove(ctx); err != nil || v.Step != "copying" {
			break
		}
	}
	noErr(t, err)
	if v.Step != "observing" || v.ToCopy != 0 || v.Both < 4 || v.CopiedAt == nil || len(v.Failures) != 0 || v.Copied < 4 {
		t.Fatalf("after the copy: %+v", v)
	}
	var object string
	var kept bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT object, content IS NOT NULL FROM store_images WHERE token=$1`, token(url)).Scan(&object, &kept))
	if !kept || !m.Has(storage.Public, "p/"+object+".jpg") || uploadState(t, object) != "ready" {
		t.Fatal("the picture should be in the store, with its bytes still in the database")
	}
	// a second turn copies nothing twice
	had := m.Len(storage.Public) + m.Len(storage.Private)
	_, err = a.AdminMoveFiles(ctx, admin, "start")
	noErr(t, err)
	_, err = a.MoveFilesStep(ctx)
	noErr(t, err)
	if m.Len(storage.Public)+m.Len(storage.Private) != had {
		t.Fatal("files were copied twice")
	}

	// 2. observe: read from the store; the address of the picture is the same
	img, err := a.Image(ctx, token(url))
	noErr(t, err)
	if img.URL != "https://cdn.test/p/"+object+".jpg" || img.Data != nil {
		t.Fatalf("a moved picture is read from %+v", img.URL)
	}
	f, err := a.OpenMedia(ctx, mediaTok)
	noErr(t, err)
	if !strings.HasPrefix(f.URL, "https://cdn.test/p/") || !strings.HasSuffix(f.URL, ".mp4") {
		t.Fatalf("the moved video is read from %q", f.URL)
	}
	if p, err := a.MediaPoster(ctx, mediaTok); err != nil || p.URL == "" {
		t.Fatalf("the moved still: %+v %v", p, err)
	}
	// the picture of a conversation was sealed in the database: it moves as it is, and still opens
	var moved string
	noErr(t, a.DB.QueryRow(ctx, `SELECT u.key FROM support_images i JOIN uploads u ON u.token = i.object WHERE i.token=$1`, chat).Scan(&moved))
	if c, err := a.ChatImage(ctx, chat); err != nil || !bytes.Equal(c.Data, pic2) || c.URL != "" || !strings.HasSuffix(moved, ".bin") {
		t.Fatalf("the moved picture of a conversation: %q %v", moved, err)
	}
	// in use: the clean-up leaves the moved files alone
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '30 days' WHERE token=$1`, object)
	noErr(t, err)
	item, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: mustCategory(t, s.branchID), Name: "moved", Price: 100, ImageURL: url})
	noErr(t, err)
	_ = item
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, object) != "ready" {
		t.Fatal("a moved picture in use was trashed")
	}
	// the way back: one switch, and they are read from the database again
	_, err = a.AdminMoveFiles(ctx, admin, "read_db")
	noErr(t, err)
	if img, err = a.Image(ctx, token(url)); err != nil || !bytes.Equal(img.Data, pic) || img.URL != "" {
		t.Fatalf("switched back, the picture comes from %q", img.URL)
	}
	if f, err = a.OpenMedia(ctx, mediaTok); err != nil || f.URL != "" {
		t.Fatalf("switched back, the video comes from %q", f.URL)
	}
	_, err = a.AdminClearMoved(ctx, admin, "CLEAR")
	wantCode(t, err, "MOVE_READS_DB")
	_, err = a.AdminMoveFiles(ctx, admin, "read_store")
	noErr(t, err)

	// 3. clear: only on a say-so, and a file that is not in the store keeps its bytes
	_, err = a.AdminClearMoved(ctx, admin, "yes")
	wantCode(t, err, "VALIDATION")
	var posterObj string
	noErr(t, a.DB.QueryRow(ctx, `SELECT poster_object FROM store_media WHERE id=$1`, md.ID).Scan(&posterObj))
	noErr(t, m.Delete(ctx, storage.Public, "p/"+posterObj+".jpg")) // lost from the bucket
	v, err = a.AdminClearMoved(ctx, admin, "CLEAR")
	noErr(t, err)
	if v.Step != "clearing" {
		t.Fatalf("clearing: %+v", v)
	}
	for i := 0; i < 50 && v.Step == "clearing"; i++ {
		_, err := a.MoveFilesStep(ctx)
		noErr(t, err)
		v, err = a.AdminStorageMove(ctx)
		noErr(t, err)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT content IS NOT NULL FROM store_images WHERE token=$1`, token(url)).Scan(&kept))
	var posterKept bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT poster IS NOT NULL FROM store_media WHERE id=$1`, md.ID).Scan(&posterKept))
	failed := false
	for _, f := range v.Failures {
		failed = failed || (f.Source == "poster" && f.Key == fmt.Sprint(md.ID))
	}
	if kept || !posterKept || v.Cleared < 3 || !failed || v.ClearedAt == nil {
		t.Fatalf("after clearing: picture kept=%v, lost still kept=%v, %+v", kept, posterKept, v)
	}
	if img, err = a.Image(ctx, token(url)); err != nil || img.URL == "" {
		t.Fatalf("a cleared picture is read from the store: %+v %v", img, err)
	}
}

func mustCategory(t *testing.T, branchID int64) int64 {
	t.Helper()
	id, err := testApp.SaveCategory(context.Background(), branchID, 0, app.CategoryInput{Name: "moved"})
	noErr(t, err)
	return id
}

// A public file that goes to the trash is cleared from the CDN too, when a
// Cloudflare zone and token are set (design Q15).
func TestTrashClearsCDN(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	var mu sync.Mutex
	var asked []string
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer cf.Close()
	defer app.SetCloudflareAPI(cf.URL)()
	a := settingsApp(t, config.Config{CFZoneID: "zone1", CFPurgeToken: "purge-token"})
	m := storage.NewMem()
	defer m.Close()
	a.UseObjects(m)
	url, err := a.AddImage(ctx, app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}, s.branchID, realJPEG(t, 12, 12))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '8 days' WHERE token=$1`, token(url))
	noErr(t, err)
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, token(url)) != "trashed" {
		t.Fatal("the unused picture should be in the trash")
	}
	mu.Lock()
	defer mu.Unlock()
	want := `POST /zones/zone1/purge_cache Bearer purge-token {"files":["https://cdn.test/p/` + token(url) + `.jpg"]}`
	found := false
	for _, x := range asked {
		found = found || x == want
	}
	if !found {
		t.Fatalf("the CDN was asked %q, want %q", asked, want)
	}
}
