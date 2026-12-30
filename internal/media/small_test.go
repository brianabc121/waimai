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
	// two at once: each as it is by itself
	two, err := Copies(ctx, big, SmallWidth, MidWidth)
	if err != nil || !bytes.Equal(two[0], out) {
		t.Fatalf("two copies at once: %v", err)
	}
	if w, h, _ := size(two[1]); w != 480 || h != 360 {
		t.Fatalf("the middle copy is %dx%d", w, h)
	}
	if two, err = Copies(ctx, draw(400, 300), SmallWidth, MidWidth); err != nil || two[0] == nil || two[1] != nil {
		t.Fatalf("a picture 400 wide: %v", err)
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

// A picture as a model is given it (docs/FEED_PLAZA_DESIGN.md §22.4): no
// longer than asked on its longer edge, whichever that is.
func TestFit(t *testing.T) {
	ctx := context.Background()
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
	// a phone's photo as the plaza keeps it, lying and standing
	for _, c := range []struct{ w, h, side, wantW, wantH int }{
		{1600, 1200, 800, 800, 600}, {1200, 1600, 800, 600, 800}, {1600, 900, 800, 800, 450}, {1600, 1200, 1024, 1024, 768},
		{1000, 10, 320, 320, 3},
	} {
		in := draw(c.w, c.h)
		out, err := Fit(ctx, in, c.side)
		if err != nil {
			t.Fatal(err)
		}
		if w, h, _ := size(out); w != c.wantW || h != c.wantH || len(out) >= len(in) {
			t.Fatalf("%dx%d into %d: %dx%d, %d bytes of %d", c.w, c.h, c.side, w, h, len(out), len(in))
		}
	}
	// one that says "turn me": 600 by 800 as it is shown, red on top
	out, err := Fit(ctx, withOrientation(draw(1600, 1200), 6, false), 800)
	if err != nil {
		t.Fatal(err)
	}
	w, h, img := size(out)
	r, _, b, _ := img.At(w/2, 10).RGBA()
	if w != 600 || h != 800 || r < b {
		t.Fatalf("turned: %dx%d, red %d, blue %d at the top", w, h, r, b)
	}
	// nothing to win: as long as asked or shorter, or no length asked
	for _, c := range []struct{ w, h, side int }{{800, 600, 800}, {640, 480, 800}, {300, 800, 800}, {1600, 1200, 1600}, {1600, 1200, 0}} {
		if out, err := Fit(ctx, draw(c.w, c.h), c.side); out != nil || err != nil {
			t.Fatalf("%dx%d into %d: %d bytes, %v", c.w, c.h, c.side, len(out), err)
		}
	}
	big := draw(900, 700)
	for _, in := range [][]byte{nil, []byte("no"), big[:200]} {
		if out, err := Fit(ctx, in, 800); out != nil || err == nil {
			t.Fatalf("a broken picture: %d bytes, %v", len(out), err)
		}
	}
}

// A post's pictures on one sheet (docs/FEED_PLAZA_DESIGN.md §22.5), the
// sizes by hand. A photo of 1600 by 1200 is 400 by 300 in a place of 400,
// one standing 300 by 400; two pixels are between two pictures:
//
//	two                802 × 300    2 × 400 + 2
//	three              1204 × 300   3 × 400 + 2 × 2
//	four               802 × 602    two by two: 2 × 300 + 2
//	five, six          1204 × 602   three in a row, two rows
//	seven to nine      1204 × 904   three rows: 3 × 300 + 2 × 2
//	four standing      602 × 802
//	nine, places of 512: each 512 × 384   1540 × 1156
//
// Lying, standing, 640 by 480 and 300 by 200, two by two: the columns are
// 400 (the lying one over the 640, which is 400 by 300) and 300 (the
// standing one over the little one, which is not drawn larger), the rows 400
// (lying beside standing) and 300: 702 by 702.
func TestGrid(t *testing.T) {
	ctx := context.Background()
	flat := func(w, h int, c color.RGBA) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.Set(x, y, c)
			}
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	inks := []color.RGBA{{200, 30, 30, 255}, {30, 160, 30, 255}, {30, 30, 200, 255}, {200, 160, 30, 255}, {160, 30, 200, 255},
		{30, 160, 200, 255}, {90, 90, 90, 255}, {230, 120, 60, 255}, {60, 20, 20, 255}}
	lying := func(n int) (out [][]byte) {
		for i := 0; i < n; i++ {
			out = append(out, flat(1600, 1200, inks[i]))
		}
		return out
	}
	sheet := func(in [][]byte, cell int) (int, int, image.Image) {
		t.Helper()
		out, err := Grid(ctx, in, cell)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}
		return img.Bounds().Dx(), img.Bounds().Dy(), img
	}
	is := func(img image.Image, x, y int, want color.RGBA) bool {
		r, g, b, _ := img.At(x, y).RGBA()
		near := func(got uint32, want uint8) bool { d := int(got>>8) - int(want); return d > -12 && d < 12 }
		return near(r, want.R) && near(g, want.G) && near(b, want.B)
	}
	white := color.RGBA{255, 255, 255, 255}
	for _, c := range []struct{ n, cols, rows, w, h int }{
		{2, 2, 1, 802, 300}, {3, 3, 1, 1204, 300}, {4, 2, 2, 802, 602}, {5, 3, 2, 1204, 602}, {6, 3, 2, 1204, 602},
		{7, 3, 3, 1204, 904}, {8, 3, 3, 1204, 904}, {9, 3, 3, 1204, 904},
	} {
		if cols, rows := GridOf(c.n); cols != c.cols || rows != c.rows {
			t.Fatalf("%d pictures: %d across, %d down; want %d, %d", c.n, cols, rows, c.cols, c.rows)
		}
		w, h, img := sheet(lying(c.n), 400)
		if w != c.w || h != c.h {
			t.Fatalf("%d pictures: a sheet of %dx%d, want %dx%d", c.n, w, h, c.w, c.h)
		}
		// each in its place, in its order; a place nothing is in is white
		for i := 0; i < c.cols*c.rows; i++ {
			x, y := (i%c.cols)*402+200, (i/c.cols)*302+150
			want := white
			if i < c.n {
				want = inks[i]
			}
			if !is(img, x, y, want) {
				t.Fatalf("%d pictures: place %d at %d,%d is %v, want %v", c.n, i, x, y, img.At(x, y), want)
			}
		}
		// the line between the first two
		if !is(img, 400, 150, white) || !is(img, 401, 150, white) || !is(img, 398, 150, inks[0]) || !is(img, 403, 150, inks[1]) {
			t.Fatalf("%d pictures: the line between the first two: %v %v %v %v", c.n, img.At(398, 150), img.At(400, 150), img.At(401, 150), img.At(403, 150))
		}
	}
	standing := [][]byte{flat(1200, 1600, inks[0]), flat(1200, 1600, inks[1]), flat(1200, 1600, inks[2]), flat(1200, 1600, inks[3])}
	if w, h, _ := sheet(standing, 400); w != 602 || h != 802 {
		t.Fatalf("four standing: %dx%d, want 602x802", w, h)
	}
	if w, h, _ := sheet(lying(9), 512); w != 1540 || h != 1156 {
		t.Fatalf("nine in places of 512: %dx%d, want 1540x1156", w, h)
	}
	// of four kinds: each in the middle of its place
	mixed := [][]byte{flat(1600, 1200, inks[0]), flat(1200, 1600, inks[1]), flat(640, 480, inks[2]), flat(300, 200, inks[3])}
	w, h, img := sheet(mixed, 400)
	if w != 702 || h != 702 {
		t.Fatalf("four of four kinds: %dx%d, want 702x702", w, h)
	}
	for _, c := range []struct {
		x, y int
		want color.RGBA
	}{
		{200, 200, inks[0]}, {200, 30, white}, {200, 370, white}, // the lying one, 300 high in a row of 400
		{552, 200, inks[1]}, {552, 10, inks[1]}, {552, 390, inks[1]}, // the standing one fills its place
		{200, 552, inks[2]}, {10, 410, inks[2]}, // the 640 drawn at 400 by 300 fills its place
		{552, 552, inks[3]}, {552, 420, white}, {410, 552, inks[3]}, {552, 680, white}, // the little one as it is: 300 by 200 in 300 by 300
	} {
		if !is(img, c.x, c.y, c.want) {
			t.Fatalf("four of four kinds: %d,%d is %v, want %v", c.x, c.y, img.At(c.x, c.y), c.want)
		}
	}
	// a photo a phone took standing is the way up it is shown: red on the
	// left as the sensor has it, on top once turned (as TestFit has it)
	half := image.NewRGBA(image.Rect(0, 0, 1600, 1200))
	for y := 0; y < 1200; y++ {
		for x := 0; x < 1600; x++ {
			c := color.RGBA{R: 255, A: 255}
			if x >= 800 {
				c = color.RGBA{B: 255, A: 255}
			}
			half.Set(x, y, c)
		}
	}
	var hb bytes.Buffer
	if err := jpeg.Encode(&hb, half, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	w, h, img = sheet([][]byte{withOrientation(hb.Bytes(), 6, false), flat(1600, 1200, inks[1])}, 400)
	if w != 702 || h != 400 {
		t.Fatalf("a turned photo beside a lying one: %dx%d, want 702x400", w, h)
	}
	if r, _, b, _ := img.At(150, 100).RGBA(); r>>8 < 200 || b>>8 > 60 {
		t.Fatalf("the turned photo's top is %v, want red", img.At(150, 100))
	}
	if r, _, b, _ := img.At(150, 300).RGBA(); b>>8 < 200 || r>>8 > 60 {
		t.Fatalf("the turned photo's bottom is %v, want blue", img.At(150, 300))
	}
	// what cannot be a sheet
	for name, in := range map[string][][]byte{"one": lying(1), "ten": append(lying(9), flat(100, 100, inks[0])), "one unreadable": {flat(100, 100, inks[0]), []byte("no picture")}} {
		if _, err := Grid(ctx, in, 400); err == nil {
			t.Fatalf("%s: a sheet was drawn", name)
		}
	}
	if _, err := Grid(ctx, lying(2), 0); err == nil {
		t.Fatalf("places of no size: a sheet was drawn")
	}
}
