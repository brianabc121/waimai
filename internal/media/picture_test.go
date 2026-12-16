package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"testing"
)

func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A picture from a link is drawn again as a JPEG: on white, no larger than
// the limits, here and behind the container's server.
func TestPicture(t *testing.T) {
	ctx := context.Background()
	for _, w := range []Worker{Local{}, remote(t)} {
		// a transparent PNG comes out white, not black
		p, err := w.Picture(ctx, pngOf(t, 40, 30, color.NRGBA{}))
		if err != nil {
			t.Fatal(err)
		}
		if pictureSniff(p.Data) != "jpeg" || p.W != 40 || p.H != 30 {
			t.Fatalf("a small PNG: %s %dx%d", pictureSniff(p.Data), p.W, p.H)
		}
		img, err := jpeg.Decode(bytes.NewReader(p.Data))
		if err != nil {
			t.Fatal(err)
		}
		if r, g, b, _ := img.At(10, 10).RGBA(); r < 0xf000 || g < 0xf000 || b < 0xf000 {
			t.Fatalf("a transparent picture drawn as %v", img.At(10, 10))
		}
		// a large one is made smaller, and a JPEG of noise within the bytes
		noise := image.NewRGBA(image.Rect(0, 0, 2400, 1800))
		rnd := rand.New(rand.NewSource(1))
		rnd.Read(noise.Pix)
		var big bytes.Buffer
		if err := jpeg.Encode(&big, noise, &jpeg.Options{Quality: 95}); err != nil {
			t.Fatal(err)
		}
		p, err = w.Picture(ctx, big.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if p.W > PictureMaxSide || p.H > PictureMaxSide || p.W < 200 || len(p.Data) > PictureMaxBytes {
			t.Fatalf("a large picture came out %dx%d, %d bytes", p.W, p.H, len(p.Data))
		}
		// a GIF: its first frame
		var g bytes.Buffer
		pal := image.NewPaletted(image.Rect(0, 0, 20, 20), []color.Color{color.Black, color.White})
		if err := gif.Encode(&g, pal, nil); err != nil {
			t.Fatal(err)
		}
		if p, err = w.Picture(ctx, g.Bytes()); err != nil || p.W != 20 {
			t.Fatalf("a GIF: %+v %v", p, err)
		}
		// what is not a picture, or claims too many pixels, is refused as the file's problem
		for name, in := range map[string][]byte{
			"page":  []byte("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>"),
			"tiny":  pngOf(t, 4, 4, color.White),
			"huge":  hugePNGHeader(),
			"empty": {},
		} {
			if _, err := w.Picture(ctx, in); AsError(err) == nil || name == "huge" && AsError(err).Code != CodeBig {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

// hugePNGHeader is the start of a PNG that says it is 30000×30000.
func hugePNGHeader() []byte {
	var b bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 1, 1))
	_ = png.Encode(&b, img)
	out := b.Bytes()
	// IHDR: width and height right after "IHDR"
	i := bytes.Index(out, []byte("IHDR")) + 4
	for _, at := range []int{i, i + 4} {
		out[at], out[at+1], out[at+2], out[at+3] = 0, 0, 0x75, 0x30
	}
	binary.BigEndian.PutUint32(out[i+13:], crc32.ChecksumIEEE(out[i-4:i+13]))
	return out
}

func TestRemotePictureChecked(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Media-Width", "10")
		w.Header().Set("X-Media-Height", "10")
		_, _ = w.Write([]byte("<html><script>alert(1)</script>"))
	}))
	t.Cleanup(bad.Close)
	if _, err := NewRemote(bad.URL).Picture(context.Background(), []byte{0xFF, 0xD8, 0xFF}); err == nil || AsError(err) != nil {
		t.Fatalf("a page as a picture: %v", err)
	}
}
