package app_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// noisyJPEG is a picture that weighs what a photo of its size does.
func noisyJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * y), uint8(x ^ y), uint8(x + y), 255})
		}
	}
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, img, &jpeg.Options{Quality: 85}))
	return b.Bytes()
}

func widthOf(t *testing.T, b []byte) int {
	t.Helper()
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	noErr(t, err)
	return c.Width
}

// allSmalls is the worker at it until every picture has its small copy.
func allSmalls(t *testing.T) (made int) {
	t.Helper()
	for {
		n, err := testApp.MakeSmallImages(context.Background())
		noErr(t, err)
		made += n
		if n == 0 {
			return made
		}
	}
}

// The small copies of pictures (docs/PERFORMANCE_DESIGN.md P11), kept in the
// database: made as a picture comes in, by the worker for those there were,
// the picture itself until then, gone when the picture is.
func TestSmallPictures(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	allSmalls(t)
	big := noisyJPEG(t, 800, 600)

	url, err := a.AddImage(ctx, staff, s.branchID, big)
	noErr(t, err)
	f, standIn, err := a.SmallImage(ctx, token(url), false)
	noErr(t, err)
	if standIn || widthOf(t, f.Data) != 320 || len(f.Data)*2 > len(big) {
		t.Fatalf("a new picture's small copy: stand-in %v, %d bytes of %d", standIn, len(f.Data), len(big))
	}
	// and the middle one, for cards (docs/PLAZA_PERF_DESIGN.md PF8)
	mid := func(what string, wide int, stand bool) {
		t.Helper()
		m, standIn, err := a.SmallImage(ctx, token(url), true)
		if err != nil || standIn != stand || widthOf(t, m.Data) != wide {
			t.Fatalf("%s: the middle copy %d wide, stand-in %v, %v", what, widthOf(t, m.Data), standIn, err)
		}
	}
	mid("a new picture", 480, false)
	// the picture itself is as it was
	if full, err := a.Image(ctx, token(url)); err != nil || !bytes.Equal(full.Data, big) {
		t.Fatalf("the picture changed: %v", err)
	}

	// one from before there were small copies
	_, err = a.DB.Exec(ctx, `DELETE FROM image_smalls WHERE token=$1`, token(url))
	noErr(t, err)
	f, standIn, err = a.SmallImage(ctx, token(url), false)
	noErr(t, err)
	if !standIn || !bytes.Equal(f.Data, big) {
		t.Fatal("without a small copy the picture itself should stand in")
	}
	if n := allSmalls(t); n != 1 {
		t.Fatalf("the worker made %d", n)
	}
	if f, standIn, err = a.SmallImage(ctx, token(url), false); err != nil || standIn || widthOf(t, f.Data) != 320 {
		t.Fatalf("the worker's small copy: %v, stand-in %v", err, standIn)
	}

	mid("made by the worker", 480, false)
	// one that has the small copy only, from before there were middle ones
	_, err = a.DB.Exec(ctx, `UPDATE image_smalls SET mid = NULL, mid_made = false WHERE token=$1`, token(url))
	noErr(t, err)
	mid("not made yet", 800, true)
	if n := allSmalls(t); n != 1 {
		t.Fatalf("the worker made %d middle copies", n)
	}
	mid("made after all", 480, false)

	// small already, and one that cannot be drawn: the picture is used, for good
	little, err := a.AddImage(ctx, staff, s.branchID, noisyJPEG(t, 300, 300))
	noErr(t, err)
	broken := append(append([]byte{}, big[:len(big)/3]...), 0xFF, 0xD9)
	bad, err := a.AddImage(ctx, staff, s.branchID, broken)
	noErr(t, err)
	if f, standIn, err = a.SmallImage(ctx, token(little), false); err != nil || standIn || widthOf(t, f.Data) != 300 {
		t.Fatalf("a picture small already: %v, stand-in %v", err, standIn)
	}
	if f, standIn, err = a.SmallImage(ctx, token(bad), false); err != nil || standIn || !bytes.Equal(f.Data, broken) {
		t.Fatalf("a picture that cannot be drawn: %v, stand-in %v", err, standIn)
	}
	if f, standIn, err = a.SmallImage(ctx, token(little), true); err != nil || standIn || widthOf(t, f.Data) != 300 {
		t.Fatalf("the middle copy of a picture small already: %v, stand-in %v", err, standIn)
	}
	if n := allSmalls(t); n != 0 {
		t.Fatalf("the worker went at %d of them again", n)
	}
	_, _, err = a.SmallImage(ctx, strings.Repeat("0", 24), false)
	wantCode(t, err, "NOT_FOUND")

	// a photo of a post, and the picture gone
	me := eater(t, s)
	p, err := a.SavePostPhoto(ctx, me, app.Upload{Data: big}, 800, 600)
	noErr(t, err)
	if f, standIn, err = a.SmallImage(ctx, token(p.URL), false); err != nil || standIn || widthOf(t, f.Data) != 320 {
		t.Fatalf("a post's photo: %v, stand-in %v", err, standIn)
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM post_photos WHERE token=$1`, token(p.URL))
	noErr(t, err)
	noErr(t, a.DropSmalls(ctx))
	var left, kept int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE token=$1), count(*) FILTER (WHERE token=$2) FROM image_smalls`,
		token(p.URL), token(url)).Scan(&left, &kept))
	if left != 0 || kept != 1 {
		t.Fatalf("after the clean-up: %d of the picture that is gone, %d of the one that is not", left, kept)
	}
}

// The same in the object store: the small copy lies beside the picture, where
// a page that knows only the CDN's address of the picture finds it.
func TestSmallPicturesInTheStore(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	allSmalls(t)
	m := useMem(t)
	big := noisyJPEG(t, 800, 600)

	// through this server, and straight to the store with a ticket
	through, err := a.AddImage(ctx, staff, s.branchID, big)
	noErr(t, err)
	tk, err := a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(big)))
	noErr(t, err)
	if put(t, tk, "image/jpeg", big) != 200 {
		t.Fatal("put")
	}
	direct, err := a.CompleteUpload(ctx, staff, tk.Token)
	noErr(t, err)
	little, err := a.AddImage(ctx, staff, s.branchID, noisyJPEG(t, 200, 200))
	noErr(t, err)
	for name, u := range map[string]string{"through": through, "direct": direct, "little": little} {
		for end, wide := range map[string]int{"-s.jpg": 320, "-m.jpg": 480} {
			key := "p/" + token(u) + end
			body, err := m.Get(ctx, storage.Public, key, app.ImageMaxBytes, "")
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if name == "little" {
				wide = 200
			}
			if w := widthOf(t, body); w != wide {
				t.Fatalf("%s: %s is %d wide", name, end, w)
			}
			f, standIn, err := a.SmallImage(ctx, token(u), end == "-m.jpg")
			if err != nil || standIn || f.URL != "https://cdn.test/"+key {
				t.Fatalf("%s: %+v, stand-in %v, %v", name, f, standIn, err)
			}
		}
	}
	if n := allSmalls(t); n != 0 {
		t.Fatalf("the worker made %d more", n)
	}

	// The clean-up leaves the small copy of a picture in place, and takes it
	// with the picture; brought back from the trash, the picture gets another.
	small := func() string {
		var state, mid string
		const of = `SELECT state FROM uploads WHERE key=$1 ORDER BY id DESC LIMIT 1`
		noErr(t, a.DB.QueryRow(ctx, of, "p/"+token(through)+"-s.jpg").Scan(&state))
		noErr(t, a.DB.QueryRow(ctx, of, "p/"+token(through)+"-m.jpg").Scan(&mid))
		if mid != state || m.Has(storage.Public, "p/"+token(through)+"-m.jpg") != (mid == "ready") {
			t.Fatalf("the small copy is %s, the middle one %s", state, mid)
		}
		return state
	}
	noErr(t, a.CleanUploads(ctx))
	noErr(t, a.DropSmalls(ctx))
	if small() != "ready" || !m.Has(storage.Public, "p/"+token(through)+"-s.jpg") {
		t.Fatal("the small copy of a picture in place was removed")
	}
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '8 days' WHERE token=$1`, token(through))
	noErr(t, err)
	noErr(t, a.CleanUploads(ctx))
	noErr(t, a.DropSmalls(ctx))
	if uploadState(t, token(through)) != "trashed" || small() != "deleted" || m.Has(storage.Public, "p/"+token(through)+"-s.jpg") {
		t.Fatalf("the picture is %s, its small copy %s", uploadState(t, token(through)), small())
	}
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM uploads WHERE token=$1`, token(through)).Scan(&id))
	noErr(t, a.RestoreUpload(ctx, id))
	if n := allSmalls(t); n != 1 || small() != "ready" || !m.Has(storage.Public, "p/"+token(through)+"-s.jpg") {
		t.Fatalf("brought back: %d made, the small copy is %s", n, small())
	}
}

// The first screen of a store's page shows its goods small, so it asks for
// the small copies; the page's own list then finds them already there.
func TestFirstScreenAsksForSmallPictures(t *testing.T) {
	a := seoApp(t)
	s := newStore(t, true)
	url, err := a.AddImage(context.Background(), app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}, s.branchID, noisyJPEG(t, 800, 600))
	noErr(t, err)
	_, err = a.DB.Exec(context.Background(), `UPDATE menu_items SET image_url=$2 WHERE branch_id=$1`, s.branchID, url)
	noErr(t, err)
	body := pageAt(t, a, "/mall/s/"+s.slug).Body
	want := `srcset="https://order.test` + url + `/s 320w, https://order.test` + url + `/m 480w" sizes="72px"`
	if !strings.Contains(body, want) {
		t.Fatalf("no %s in %s", want, body)
	}
}

// A city page's pictures are asked for as large as the cards the page then
// shows, the first four at once: a phone does not fetch each twice, once
// small and once large. The page of every city's shows others than those once
// it knows where the reader is, so they are asked for small; and of a home's
// own pictures only the first is asked for large
// (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP16).
func TestFirstScreenAsksForTheCardsPictures(t *testing.T) {
	need(t)
	a := seoApp(t)
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.NewDay = 20 })
	for range 2 {
		h.p.in(t, newStore(t, false), 0.01)
	}
	var last *app.SavedHouse
	for range 6 {
		who := h.lister(t)
		last = h.listHome(t, who, h.homeIn(t, who))
	}
	_, slug := citySlug(t, h.s)
	city := "/homes/rent/" + strings.ToLower(h.p.cc) + "/" + slug
	pics := func(uri string) (out []string) {
		t.Helper()
		for _, x := range strings.SplitAfter(pageAt(t, a, uri).Body, ">") {
			if i := strings.Index(x, "<img"); i >= 0 {
				out = append(out, x[i:])
			}
		}
		return out
	}
	list := pics(city)
	if len(list) != 6 {
		t.Fatalf("%s: %d pictures", city, len(list))
	}
	for i, x := range list {
		if !strings.Contains(x, `sizes="300px"`) || !strings.Contains(x, "/m 480w") || strings.Contains(x, `loading="lazy"`) != (i > 3) {
			t.Fatalf("%s, picture %d: %s", city, i, x)
		}
	}
	for i, x := range pics("/homes") {
		if !strings.Contains(x, `sizes="56px"`) {
			t.Fatalf("every city's, picture %d: %s", i, x)
		}
	}
	one := pics("/homes/" + last.Code)
	if len(one) < 3 || strings.Contains(one[0], "srcset") || strings.Contains(one[0], "lazy") {
		t.Fatalf("a home's own pictures: %v", one)
	}
	for _, x := range one[1:3] {
		if !strings.Contains(x, `sizes="72px"`) || !strings.Contains(x, `loading="lazy"`) {
			t.Fatalf("one turned to later: %s", x)
		}
	}
}
