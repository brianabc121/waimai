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
	turn := 1
	if kind == "jpeg" {
		turn = jpegOrientation(in)
	}
	return drawPicture(ctx, img, turn)
}

// jpegOrientation reads which way up a JPEG is to be shown (the EXIF
// Orientation of its first image, 1 to 8; 1 when it says nothing): a phone
// held upright keeps the pixels as the sensor has them, lying down, and
// says "turn me" here. The decoder does not look at it, and the copy kept
// of such a photo lay on its side (review 21f1e0c B28…B30-1).
func jpegOrientation(in []byte) int {
	// the segments before the picture's data: APP1 "Exif" holds a TIFF
	for i := 2; i+4 <= len(in) && in[i] == 0xFF; {
		marker, size := in[i+1], int(in[i+2])<<8|int(in[i+3])
		if marker == 0xDA || size < 2 || i+2+size > len(in) {
			return 1
		}
		seg := in[i+4 : i+2+size]
		i += 2 + size
		if marker != 0xE1 || len(seg) < 14 || string(seg[:6]) != "Exif\x00\x00" {
			continue
		}
		tiff := seg[6:]
		var u16 func([]byte) int
		var u32 func([]byte) int
		switch string(tiff[:2]) {
		case "II":
			u16 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 }
			u32 = func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 | int(b[3])<<24 }
		case "MM":
			u16 = func(b []byte) int { return int(b[0])<<8 | int(b[1]) }
			u32 = func(b []byte) int { return int(b[0])<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3]) }
		default:
			return 1
		}
		at := u32(tiff[4:8])
		if at < 8 || at+2 > len(tiff) {
			return 1
		}
		n := u16(tiff[at:])
		for e := at + 2; n > 0 && e+12 <= len(tiff); e, n = e+12, n-1 {
			if u16(tiff[e:]) == 0x0112 {
				if v := u16(tiff[e+8:]); u16(tiff[e+2:]) == 3 && v >= 1 && v <= 8 {
					return v
				}
				return 1
			}
		}
		return 1
	}
	return 1
}

// turned is a picture drawn the way up it is to be shown (turn: an EXIF
// Orientation).
func turned(src *image.RGBA, turn int) *image.RGBA {
	if turn < 2 || turn > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if turn >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch turn {
			case 2: // mirrored
				dx, dy = w-1-x, y
			case 3: // upside down
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6: // a quarter turn to the right
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8: // a quarter turn to the left
				dx, dy = y, w-1-x
			}
			copy(dst.Pix[dy*dst.Stride+dx*4:dy*dst.Stride+dx*4+4], src.Pix[y*src.Stride+x*4:y*src.Stride+x*4+4])
		}
	}
	return dst
}

// drawPicture draws img on white (a transparent background stays light),
// no larger than PictureMaxSide and the way up it is shown (turn, an EXIF
// Orientation), and makes a JPEG of at most PictureMaxBytes of it, smaller
// and smaller until it fits.
func drawPicture(ctx context.Context, img image.Image, turn int) (*Picture, error) {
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
		// the way up it is shown, once it is small
		dst = turned(dst, turn)
		for _, q := range []int{85, 75, 65} {
			var out bytes.Buffer
			if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: q}); err != nil {
				return nil, err
			}
			if out.Len() <= PictureMaxBytes {
				return &Picture{Data: out.Bytes(), W: dst.Rect.Dx(), H: dst.Rect.Dy()}, nil
			}
		}
		// still too large: three quarters of the size, and again
		if w < 200 && h < 200 {
			return nil, fail(CodeBig, "the picture cannot be made small enough")
		}
		w, h = max(1, w*3/4), max(1, h*3/4)
	}
}
