package media

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// A picture someone linked from another site (商品图的外部网址), copied here
// so that pages never load it from there: it is read and drawn again as a
// JPEG, which also drops whatever the file carried besides the picture.
// The api fetches it (it has the internet); the drawing is done here, with
// the other files people bring in.

const (
	// PictureInMax is the largest file taken in.
	PictureInMax = 10 << 20
	// PictureMaxBytes is the largest JPEG made: what a picture uploaded
	// here may be (app.ImageMaxBytes).
	PictureMaxBytes = 1 << 20
	// PictureMaxSide is the longest side of what is made.
	PictureMaxSide = 1600
	// pictureMaxPixels: a picture larger than this is not drawn at all
	// (a small file can say it is huge and take all the memory).
	pictureMaxPixels = 30_000_000
	pictureMinSide   = 16
)

// Picture is a picture drawn again as a JPEG.
type Picture struct {
	Data []byte
	W, H int
}

// pictures: a few drawn at a time
var pictures = make(chan struct{}, 2)

// pictureSniff names a picture's type by its first bytes; anything else
// (an SVG, a page) is none of them.
func pictureSniff(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "jpeg"
	case len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}):
		return "png"
	case len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return "gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp"
	}
	return ""
}

func (Local) Picture(ctx context.Context, in []byte) (*Picture, error) {
	if len(in) > PictureInMax {
		return nil, fail(CodeBig, "the picture is too large")
	}
	kind := pictureSniff(in)
	if kind == "" {
		return nil, fail(CodeBad, "not a picture (JPEG, PNG, GIF or WebP)")
	}
	var cfg image.Config
	var err error
	switch kind {
	case "jpeg":
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(in))
	case "png":
		cfg, err = png.DecodeConfig(bytes.NewReader(in))
	case "gif":
		cfg, err = gif.DecodeConfig(bytes.NewReader(in))
	case "webp":
		cfg, err = webp.DecodeConfig(bytes.NewReader(in))
	}
	switch {
	case err != nil:
		return nil, fail(CodeBad, "the picture cannot be read")
	case cfg.Width < pictureMinSide || cfg.Height < pictureMinSide:
		return nil, fail(CodeBad, "the picture is too small")
	case cfg.Width*cfg.Height > pictureMaxPixels || cfg.Width > 20000 || cfg.Height > 20000:
		return nil, fail(CodeBig, "the picture has too many pixels")
	}
	select {
	case pictures <- struct{}{}:
		defer func() { <-pictures }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	var img image.Image
	switch kind {
	case "jpeg":
		img, err = jpeg.Decode(bytes.NewReader(in))
	case "png":
		img, err = png.Decode(bytes.NewReader(in))
	case "gif":
		img, err = gif.Decode(bytes.NewReader(in)) // the first frame
	case "webp":
		img, err = webp.Decode(bytes.NewReader(in))
	}
	if err != nil {
		return nil, fail(CodeBad, "the picture cannot be read")
	}
	return drawPicture(ctx, img)
}

// drawPicture draws img on white (a transparent background stays light),
// no larger than PictureMaxSide, and makes a JPEG of at most
// PictureMaxBytes of it, smaller and smaller until it fits.
func drawPicture(ctx context.Context, img image.Image) (*Picture, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if m := max(w, h); m > PictureMaxSide {
		w, h = max(1, w*PictureMaxSide/m), max(1, h*PictureMaxSide/m)
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		if w == b.Dx() && h == b.Dy() {
			draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
		} else {
			xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
		}
		for _, q := range []int{85, 75, 65} {
			var out bytes.Buffer
			if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: q}); err != nil {
				return nil, err
			}
			if out.Len() <= PictureMaxBytes {
				return &Picture{Data: out.Bytes(), W: w, H: h}, nil
			}
		}
		// still too large: three quarters of the size, and again
		if w < 200 && h < 200 {
			return nil, fail(CodeBig, "the picture cannot be made small enough")
		}
		w, h = max(1, w*3/4), max(1, h*3/4)
	}
}
