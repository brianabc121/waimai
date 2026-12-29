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
	out, err := drawn(ctx, in, func(wide, high int) (int, int) {
		if wide <= SmallWidth {
			return 0, 0
		}
		return SmallWidth, max(1, (high*SmallWidth+wide/2)/wide)
	})
	if len(out) >= len(in) {
		return nil, err
	}
	return out, err
}

// Fit draws a JPEG again no longer than side on its longer edge, the way up
// it is shown: what a model is given to look at, whose price grows with the
// picture's size (docs/FEED_PLAZA_DESIGN.md §22.4). It answers nil when
// the picture is no longer. One smaller in pixels but no lighter in bytes (a
// picture pressed hard) is what was asked for: it went as it was, larger
// than the rules say (review bea0966 B25…B32-5).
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
	return out.Bytes(), nil
}

// A post's pictures on one sheet, for a model to look at
// (docs/FEED_PLAZA_DESIGN.md §22.5). What a picture costs a model grows with
// its size, 28 by 28 pixels a token, so the sheet is no cheaper than its
// pictures given one by one at the size they have on it; it is the way to
// give all of them, small, for what four cost before.

const (
	// GridMax is how many pictures a sheet holds; GridGap the white line
	// between two of them, in pixels.
	GridMax, GridGap = 9, 2
	gridQuality      = 85
)

// GridOf says how the pictures of a sheet are laid: up to three in one row,
// four two by two, more three in a row.
func GridOf(n int) (cols, rows int) {
	switch {
	case n < 1:
		return 0, 0
	case n <= 3:
		cols = n
	case n == 4:
		cols = 2
	default:
		cols = 3
	}
	return cols, (n + cols - 1) / cols
}

// Grid draws JPEGs (two to GridMax of them) on one sheet, in their order
// from left to right and top to bottom, each the way up it is shown and no
// longer than cell on its longer edge; a smaller one is not drawn larger. A
// column is as wide as its widest picture and a row as high as its highest,
// a picture in the middle of its place; GridGap is between two.
func Grid(ctx context.Context, in [][]byte, cell int) ([]byte, error) {
	n := len(in)
	if n < 2 || n > GridMax || cell < 1 {
		return nil, fail(CodeBad, "a sheet is of two to nine pictures")
	}
	type shot struct{ w, h, turn int }
	shots := make([]shot, n)
	cols, rows := GridOf(n)
	colW, rowH := make([]int, cols), make([]int, rows)
	for i, b := range in {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 {
			return nil, fail(CodeBad, "a picture cannot be read")
		}
		if cfg.Width*cfg.Height > pictureMaxPixels {
			return nil, fail(CodeBig, "a picture has too many pixels")
		}
		s := shot{w: cfg.Width, h: cfg.Height, turn: jpegOrientation(b)}
		if s.turn >= 5 { // shown on its side
			s.w, s.h = s.h, s.w
		}
		if long := max(s.w, s.h); long > cell {
			s.w, s.h = max(1, (s.w*cell+long/2)/long), max(1, (s.h*cell+long/2)/long)
		}
		shots[i] = s
		colW[i%cols], rowH[i/cols] = max(colW[i%cols], s.w), max(rowH[i/cols], s.h)
	}
	wide, high := GridGap*(cols-1), GridGap*(rows-1)
	for _, w := range colW {
		wide += w
	}
	for _, h := range rowH {
		high += h
	}
	select {
	case pictures <- struct{}{}:
		defer func() { <-pictures }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	dst := image.NewRGBA(image.Rect(0, 0, wide, high))
	xdraw.Draw(dst, dst.Bounds(), image.White, image.Point{}, xdraw.Src)
	y := 0
	for r := 0; r < rows; r++ {
		x := 0
		for c := 0; c < cols && r*cols+c < n; c++ {
			i := r*cols + c
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			img, err := jpeg.Decode(bytes.NewReader(in[i]))
			if err != nil {
				return nil, fail(CodeBad, "a picture cannot be read")
			}
			s := shots[i]
			w, h := s.w, s.h
			if s.turn >= 5 {
				w, h = h, w
			}
			one := image.NewRGBA(image.Rect(0, 0, w, h))
			xdraw.CatmullRom.Scale(one, one.Bounds(), img, img.Bounds(), xdraw.Src, nil)
			one = turned(one, s.turn)
			at := image.Pt(x+(colW[c]-s.w)/2, y+(rowH[r]-s.h)/2)
			xdraw.Draw(dst, image.Rectangle{Min: at, Max: at.Add(image.Pt(s.w, s.h))}, one, image.Point{}, xdraw.Src)
			x += colW[c] + GridGap
		}
		y += rowH[r] + GridGap
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: gridQuality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
