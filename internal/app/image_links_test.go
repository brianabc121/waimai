package app_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// picServer is another site with pictures: any .png or .jpg is a picture,
// "missing" is not there, "page" is a web page. It counts what is asked.
func picServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(3, 3, color.NRGBA{R: 255, A: 255})
	var b bytes.Buffer
	noErr(t, png.Encode(&b, img))
	pic := b.Bytes()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		switch {
		case strings.Contains(r.URL.Path, "missing"):
			http.NotFound(w, r)
		case strings.Contains(r.URL.Path, "page"):
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>not a picture</body></html>"))
		case strings.Contains(r.URL.Path, "moved"):
			http.Redirect(w, r, "/beef.png", http.StatusFound)
		default:
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pic)
		}
	}))
	t.Cleanup(srv.Close)
	testApp.ImageLinkLocal = true
	t.Cleanup(func() { testApp.ImageLinkLocal = false })
	return srv, &asked
}

func isOwnPicture(u string) bool {
	return strings.HasPrefix(u, "/api/v1/images/") && len(u) > len("/api/v1/images/")+15
}

// A good's picture given as a link to another site is copied here: the
// good keeps the copy's address, and the copy is a JPEG kept like an upload.
func TestImageLinksKeptHere(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	srv, asked := picServer(t)
	cat := mustCategory(t, s.branchID)
	id, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "linked", Price: 100,
		ImageURL: srv.URL + "/beef.png", Photos: []string{srv.URL + "/1.jpg", srv.URL + "/beef.png", srv.URL + "/moved"}})
	noErr(t, err)
	it := itemsByName(t, s.branchID)["linked"]
	if it.ID != id || !isOwnPicture(it.ImageURL) || len(it.Photos) != 3 || it.Photos[1] != it.ImageURL || !isOwnPicture(it.Photos[0]) || !isOwnPicture(it.Photos[2]) {
		t.Fatalf("the good's pictures: %q %q", it.ImageURL, it.Photos)
	}
	// the same link is fetched once
	if n := asked.Load(); n != 4 {
		t.Fatalf("%d requests for 3 links and a redirect", n)
	}
	f, err := a.Image(ctx, it.ImageURL[len("/api/v1/images/"):])
	noErr(t, err)
	if len(f.Data) < 3 || f.Data[0] != 0xFF || f.Data[1] != 0xD8 {
		t.Fatalf("the copy is not a JPEG: %d bytes", len(f.Data))
	}
	// a link already here stays as it is, and nothing is fetched
	before := asked.Load()
	_, err = a.SaveItem(ctx, s.branchID, id, app.ItemInput{CategoryID: cat, Name: "linked", Price: 100, ImageURL: it.ImageURL, Photos: []string{"/demo/x.jpg"}})
	noErr(t, err)
	if asked.Load() != before || itemsByName(t, s.branchID)["linked"].ImageURL != it.ImageURL {
		t.Fatal("a picture already here was fetched again")
	}
	// a link that gives no picture: the save is refused, and says which
	for _, bad := range []string{"/missing.jpg", "/page.png"} {
		_, err = a.SaveItem(ctx, s.branchID, id, app.ItemInput{CategoryID: cat, Name: "linked", Price: 100, ImageURL: srv.URL + bad})
		wantCode(t, err, "IMAGE_LINK")
	}
	// the store's logo and a brand's cover too
	pics, err := a.SaveStorePictures(ctx, s.branchID, app.StorePictures{LogoURL: srv.URL + "/logo.png"}, app.Actor{Type: "staff"})
	noErr(t, err)
	var saved string
	noErr(t, a.DB.QueryRow(ctx, `SELECT logo_url FROM branches WHERE id=$1`, s.branchID).Scan(&saved))
	if !isOwnPicture(pics.LogoURL) || saved != pics.LogoURL {
		t.Fatalf("the store's logo: %+v, saved %q", pics, saved)
	}
	// never this machine or its network on a server
	a.ImageLinkLocal = false
	_, err = a.SaveItem(ctx, s.branchID, id, app.ItemInput{CategoryID: cat, Name: "linked", Price: 100, ImageURL: strings.Replace(srv.URL, "http://", "https://", 1) + "/beef.png"})
	wantCode(t, err, "IMAGE_LINK")
	a.ImageLinkLocal = true
}

// With an object store, the CDN's address of a picture kept here is saved
// back as the address forms use, without fetching it.
func TestImageLinksCDNIsOurs(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	_, asked := picServer(t)
	useMem(t)
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	url, err := a.AddImage(ctx, staff, s.branchID, realJPEG(t, 20, 20))
	noErr(t, err)
	cdn := a.CDNImages() + token(url) + ".jpg"
	if !strings.HasPrefix(cdn, "https://") {
		t.Fatalf("CDN address %q", cdn)
	}
	_, err = a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: mustCategory(t, s.branchID), Name: "cdn", Price: 100, ImageURL: cdn})
	noErr(t, err)
	if got := itemsByName(t, s.branchID)["cdn"].ImageURL; got != url || asked.Load() != 0 {
		t.Fatalf("saved %q (asked %d)", got, asked.Load())
	}
}

// Addresses that are not pictures are refused where they were taken as they came.
func TestImageLinksChecked(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	b, err := a.ListBrands(ctx, s.branchID)
	noErr(t, err)
	in := app.BrandInput{Name: "Pic", Code: "PIC1", Delivery: true, DineIn: true, LogoURL: "javascript:alert(1)"}
	_, err = a.UpdateBrand(ctx, s.branchID, b[0].ID, app.Actor{Type: "staff"}, in)
	wantCode(t, err, "VALIDATION")
	admin := adminActor(t)
	_, err = a.SavePlatform(ctx, admin, 0, app.PlatformInput{Name: "Pic", Prefix: "PIC", LogoURL: "http://example.com/x.png"})
	wantCode(t, err, "VALIDATION")
	_, err = a.SavePayChannel(ctx, admin, 0, app.PayChannelInput{Country: "PH", Name: "Pic", IconURL: "data:image/png;base64,AAAA"})
	wantCode(t, err, "VALIDATION")
}
