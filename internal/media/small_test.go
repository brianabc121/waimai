package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// The small copy of a picture for lists (docs/PERFORMANCE_DESIGN.md P11).
func TestSmall(t *testing.T) {
	ctx := context.Background()
	// red on the left, blue on the right, some lines so that it weighs something
	draw := func(w, h int) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := color.RGBA{R: 255, G: uint8(x * y), A: 255}
				if x >= w/2 {
					c = color.RGBA{B: 255, G: uint8(x * y), A: 255}
				}
				img.Set(x, y, c)
			}
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	size := func(b []byte) (int, int, image.Image) {
		t.Helper()
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return img.Bounds().Dx(), img.Bounds().Dy(), img
	}
	big := draw(800, 600)
	out, err := Small(ctx, big)
	if err != nil {
		t.Fatal(err)
	}
	if w, h, _ := size(out); w != 320 || h != 240 || len(out)*2 > len(big) {
		t.Fatalf("small is %dx%d, %d bytes of %d", w, h, len(out), len(big))
	}
	// a phone's photo that says "turn me": 320 wide as it is shown, red on top
	out, err = Small(ctx, withOrientation(big, 6, false))
	if err != nil {
		t.Fatal(err)
	}
	w, h, img := size(out)
	r, _, b, _ := img.At(w/2, 10).RGBA()
	if w != 320 || h != 427 || r < b {
		t.Fatalf("turned small is %dx%d, red %d, blue %d at the top", w, h, r, b)
	}
	// nothing to win, or nothing to draw
	for _, in := range [][]byte{draw(320, 240), draw(200, 900)} {
		if out, err := Small(ctx, in); out != nil || err != nil {
			t.Fatalf("a picture small already: %d bytes, %v", len(out), err)
		}
	}
	for _, in := range [][]byte{nil, []byte("no"), big[:200]} {
		if out, err := Small(ctx, in); out != nil || err == nil {
			t.Fatalf("a broken picture: %d bytes, %v", len(out), err)
		}
	}
}
