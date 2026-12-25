package media

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"

	xdraw "golang.org/x/image/draw"
)

// The small copy of a picture, for lists (docs/PERFORMANCE_DESIGN.md P11): a
// phone shows a good about 100 points wide, 320 pixels at three to a point.

const (
	// SmallWidth is how wide the copy is.
	SmallWidth   = 320
	smallQuality = 75
)

// Small draws a JPEG again SmallWidth wide, the way up it is shown. It
// answers nil when there is nothing to win: the picture is no wider, or the
// copy is no lighter.
func Small(ctx context.Context, in []byte) ([]byte, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(in))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, fail(CodeBad, "the picture cannot be read")
	}
	if cfg.Width*cfg.Height > pictureMaxPixels {
		return nil, fail(CodeBig, "the picture has too many pixels")
	}
	turn := jpegOrientation(in)
	wide, high := cfg.Width, cfg.Height
	if turn >= 5 { // shown on its side
		wide, high = high, wide
	}
	if wide <= SmallWidth {
		return nil, nil
	}
	select {
	case pictures <- struct{}{}:
		defer func() { <-pictures }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	img, err := jpeg.Decode(bytes.NewReader(in))
	if err != nil {
		return nil, fail(CodeBad, "the picture cannot be read")
	}
	w, h := SmallWidth, max(1, (high*SmallWidth+wide/2)/wide)
	if turn >= 5 {
		w, h = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), xdraw.Src, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, turned(dst, turn), &jpeg.Options{Quality: smallQuality}); err != nil {
		return nil, err
	}
	if out.Len() >= len(in) {
		return nil, nil
	}
	return out.Bytes(), nil
}
