package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
)

// The small copy of a public picture (docs/PERFORMANCE_DESIGN.md P11, P12):
// kept for ever by browsers and for a day by Nginx; the picture itself, while
// there is no small one, for ten minutes only.
func TestSmallImageOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{uint8(x * y), uint8(x ^ y), uint8(x + y), 255})
		}
	}
	var pic bytes.Buffer
	if err := jpeg.Encode(&pic, img, nil); err != nil {
		t.Fatal(err)
	}
	st, out := owner.postFile(fmt.Sprintf("/merchant/branches/%d/images", f.branchID), pic.Bytes())
	if st != 200 && st != 201 {
		t.Fatalf("upload: %d %v", st, out)
	}
	path := strings.TrimPrefix(fmt.Sprint(out["url"]), "/api/v1")

	guest := newClient(t)
	want := func(path, cache, accel string, small bool) {
		t.Helper()
		st, h, b := guest.raw(path)
		if st != 200 || h.Get("Content-Type") != "image/jpeg" || h.Get("Cache-Control") != cache || h.Get("X-Accel-Expires") != accel {
			t.Fatalf("%s: %d %v", path, st, h)
		}
		if bytes.Equal(b, pic.Bytes()) == small {
			t.Fatalf("%s: %d bytes, the picture has %d", path, len(b), pic.Len())
		}
	}
	const forever = "public, max-age=31536000, immutable"
	want(path, forever, "86400", false)
	want(path+"/s", forever, "86400", true)
	want(path+"/m", forever, "86400", true)
	token := path[strings.LastIndex(path, "/")+1:]
	if _, err := a.DB.Exec(context.Background(), `DELETE FROM image_smalls WHERE token=$1`, token); err != nil {
		t.Fatal(err)
	}
	want(path+"/s", "public, max-age=600", "", false)
	want(path+"/m", "public, max-age=600", "", false)
	if st, h, _ := guest.raw("/images/" + strings.Repeat("0", 24) + "/s"); st != 404 || strings.HasPrefix(h.Get("Cache-Control"), "public") {
		t.Fatalf("no such picture: %d %v", st, h)
	}
}
