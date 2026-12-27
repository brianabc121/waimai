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
	return drawn(ctx, in, func(wide, high int) (int, int) {
		if wide <= SmallWidth {
			return 0, 0
		}
		return SmallWidth, max(1, (high*SmallWidth+wide/2)/wide)
	})
}

// Fit draws a JPEG again no longer than side on its longer edge, the way up
// it is shown: what a model is given to look at, whose price grows with the
// picture's size (docs/FEED_PLAZA_DESIGN.md §22.4). It answers nil when
// there is nothing to win: the picture is no longer, or the copy no lighter.
func Fit(ctx context.Context, in []byte, side int) ([]byte, error) {
	return drawn(ctx, in, func(wide, high int) (int, int) {
		long := max(wide, high)
		if side < 1 || long <= side {
			return 0, 0
		}
		return max(1, (wide*side+long/2)/long), max(1, (high*side+long/2)/long)
	})
}

// drawn draws a JPEG again at the size that size says of it as it is shown
// (0: as it is, nil is answered).
func drawn(ctx context.Context, in []byte, size func(wide, high int) (int, int)) ([]byte, error) {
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
	w, h := size(wide, high)
	if w < 1 || h < 1 {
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
