package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// Review 21f1e0c (R11), batch 7.

// withOrientation is a JPEG that says which way up it is shown: an EXIF
// segment (TIFF in the byte order given) put after its first two bytes.
func withOrientation(jpg []byte, o byte, big bool) []byte {
	tiff := []byte{'I', 'I', 0x2A, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, o, 0, 0, 0, 0, 0, 0, 0}
	if big {
		tiff = []byte{'M', 'M', 0, 0x2A, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, o, 0, 0, 0, 0, 0, 0}
	}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, 0xFF, 0xE1, byte((len(seg)+2)>>8), byte(len(seg)+2))
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

// B28…B30-1: a photo taken with the phone upright keeps its pixels lying
// down and says "turn me" (EXIF Orientation). The copy kept of a picture
// from a link is drawn the way up it is shown; it lay on its side.
func TestReviewR11B7PictureTheRightWayUp(t *testing.T) {
	ctx := context.Background()
	// 60 wide, 40 high: red on the left, blue on the right
	src := image.NewRGBA(image.Rect(0, 0, 60, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 60; x++ {
			c := color.RGBA{R: 255, A: 255}
			if x >= 30 {
				c = color.RGBA{B: 255, A: 255}
			}
			src.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, src, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	plain := b.Bytes()
	if got := jpegOrientation(plain); got != 1 {
		t.Fatalf("a JPEG that says nothing: orientation %d", got)
	}
	red := func(img image.Image, x, y int) bool {
		r, _, bl, _ := img.At(x, y).RGBA()
		return r > 0xc000 && bl < 0x4000
	}
	blue := func(img image.Image, x, y int) bool {
		r, _, bl, _ := img.At(x, y).RGBA()
		return bl > 0xc000 && r < 0x4000
	}
	for _, w := range []Worker{Local{}, remote(t)} {
		for _, c := range []struct {
			o      byte
			big    bool
			w, h   int
			rx, ry int // where the red is, and the blue
			bx, by int
		}{
			{1, false, 60, 40, 10, 20, 50, 20},
			{6, false, 40, 60, 20, 10, 20, 50}, // a quarter turn to the right: red on top
			{6, true, 40, 60, 20, 10, 20, 50},
			{8, false, 40, 60, 20, 50, 20, 10}, // to the left: red at the bottom
			{3, true, 60, 40, 50, 20, 10, 20},  // upside down: red on the right
			{2, false, 60, 40, 50, 20, 10, 20}, // mirrored
			{4, false, 60, 40, 10, 20, 50, 20}, // top to bottom: the halves stay
			{5, false, 40, 60, 20, 10, 20, 50},
			{7, true, 40, 60, 20, 50, 20, 10},
		} {
			in := withOrientation(plain, c.o, c.big)
			if got := jpegOrientation(in); got != int(c.o) {
				t.Fatalf("orientation %d (big %v) read as %d", c.o, c.big, got)
			}
			p, err := w.Picture(ctx, in)
			if err != nil {
				t.Fatalf("orientation %d: %v", c.o, err)
			}
			if p.W != c.w || p.H != c.h {
				t.Fatalf("orientation %d: drawn %dx%d, want %dx%d", c.o, p.W, p.H, c.w, c.h)
			}
			img, err := jpeg.Decode(bytes.NewReader(p.Data))
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds().Dx() != c.w || img.Bounds().Dy() != c.h {
				t.Fatalf("orientation %d: the JPEG is %v", c.o, img.Bounds())
			}
			if !red(img, c.rx, c.ry) || !blue(img, c.bx, c.by) {
				t.Fatalf("orientation %d: red at (%d,%d) is %v, blue at (%d,%d) is %v", c.o, c.rx, c.ry, img.At(c.rx, c.ry),
					c.bx, c.by, img.At(c.bx, c.by))
			}
		}
	}
	// an EXIF cut short, or of nonsense, is a picture that says nothing
	for _, bad := range [][]byte{
		append(append([]byte{}, plain[:2]...), 0xFF, 0xE1, 0, 8, 'E', 'x', 'i', 'f', 0, 0),
		append(append([]byte{}, plain[:2]...), 0xFF, 0xE1, 0xFF, 0xFF, 'E', 'x'),
		withOrientation(plain, 9, false),
	} {
		if got := jpegOrientation(bad); got != 1 {
			t.Fatalf("a broken EXIF read as orientation %d", got)
		}
	}
}
