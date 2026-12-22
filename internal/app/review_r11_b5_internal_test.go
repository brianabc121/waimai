package app

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// Code review R11 (main 21f1e0c), batch 5.

// B39-11: a screenshot of the report wider than its widest page (drawn at
// twice the size) is kept that wide, not as large as it came.
func TestReviewR11B5ShotsAreMadeSmall(t *testing.T) {
	shot := func(w, h int) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for x := 0; x < w; x++ {
			img.Set(x, x%h, color.RGBA{200, 30, 30, 255})
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	size := func(b []byte) (int, int) {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Width, cfg.Height
	}
	// 2880 × 1000, twice the widest page: kept 1440 × 500
	small, err := shotJPEG(shot(2880, 1000))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(small); w != 1440 || h != 500 {
		t.Fatalf("a shot 2880 wide is kept %d × %d; want 1440 × 500", w, h)
	}
	// one no wider than the page is kept as it is
	same, err := shotJPEG(shot(390, 844))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(same); w != 390 || h != 844 {
		t.Fatalf("a phone's shot is kept %d × %d; want 390 × 844", w, h)
	}
	// too large to open at all
	if _, err := shotJPEG(shot(4001, 10)); err == nil {
		t.Fatal("a shot 4001 wide is taken")
	}
}
