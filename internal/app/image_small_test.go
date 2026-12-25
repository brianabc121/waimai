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
	f, standIn, err := a.SmallImage(ctx, token(url))
	noErr(t, err)
	if standIn || widthOf(t, f.Data) != 320 || len(f.Data)*2 > len(big) {
		t.Fatalf("a new picture's small copy: stand-in %v, %d bytes of %d", standIn, len(f.Data), len(big))
	}
	// the picture itself is as it was
	if full, err := a.Image(ctx, token(url)); err != nil || !bytes.Equal(full.Data, big) {
		t.Fatalf("the picture changed: %v", err)
	}

	// one from before there were small copies
	_, err = a.DB.Exec(ctx, `DELETE FROM image_smalls WHERE token=$1`, token(url))
	noErr(t, err)
	f, standIn, err = a.SmallImage(ctx, token(url))
	noErr(t, err)
	if !standIn || !bytes.Equal(f.Data, big) {
		t.Fatal("without a small copy the picture itself should stand in")
	}
	if n := allSmalls(t); n != 1 {
		t.Fatalf("the worker made %d", n)
	}
	if f, standIn, err = a.SmallImage(ctx, token(url)); err != nil || standIn || widthOf(t, f.Data) != 320 {
		t.Fatalf("the worker's small copy: %v, stand-in %v", err, standIn)
	}

	// small already, and one that cannot be drawn: the picture is used, for good
	little, err := a.AddImage(ctx, staff, s.branchID, noisyJPEG(t, 300, 300))
	noErr(t, err)
	broken := append(append([]byte{}, big[:len(big)/3]...), 0xFF, 0xD9)
	bad, err := a.AddImage(ctx, staff, s.branchID, broken)
	noErr(t, err)
	if f, standIn, err = a.SmallImage(ctx, token(little)); err != nil || standIn || widthOf(t, f.Data) != 300 {
		t.Fatalf("a picture small already: %v, stand-in %v", err, standIn)
	}
	if f, standIn, err = a.SmallImage(ctx, token(bad)); err != nil || standIn || !bytes.Equal(f.Data, broken) {
		t.Fatalf("a picture that cannot be drawn: %v, stand-in %v", err, standIn)
	}
	if n := allSmalls(t); n != 0 {
		t.Fatalf("the worker went at %d of them again", n)
	}
	_, _, err = a.SmallImage(ctx, strings.Repeat("0", 24))
	wantCode(t, err, "NOT_FOUND")

	// a photo of a post, and the picture gone
	me := eater(t, s)
	p, err := a.SavePostPhoto(ctx, me, app.Upload{Data: big}, 800, 600)
	noErr(t, err)
	if f, standIn, err = a.SmallImage(ctx, token(p.URL)); err != nil || standIn || widthOf(t, f.Data) != 320 {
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
		key := "p/" + token(u) + "-s.jpg"
		body, err := m.Get(ctx, storage.Public, key, app.ImageMaxBytes, "")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if w := widthOf(t, body); (name == "little" && w != 200) || (name != "little" && w != 320) {
			t.Fatalf("%s: %d wide", name, w)
		}
		f, standIn, err := a.SmallImage(ctx, token(u))
		if err != nil || standIn || f.URL != "https://cdn.test/"+key {
			t.Fatalf("%s: %+v, stand-in %v, %v", name, f, standIn, err)
		}
	}
	if n := allSmalls(t); n != 0 {
		t.Fatalf("the worker made %d more", n)
	}

	// The clean-up leaves the small copy of a picture in place, and takes it
	// with the picture; brought back from the trash, the picture gets another.
	small := func() string {
		var state string
		noErr(t, a.DB.QueryRow(ctx, `SELECT state FROM uploads WHERE key=$1 ORDER BY id DESC LIMIT 1`, "p/"+token(through)+"-s.jpg").Scan(&state))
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
	want := `srcset="https://order.test` + url + `/s 320w, https://order.test` + url + ` 800w" sizes="72px"`
	if !strings.Contains(body, want) {
		t.Fatalf("no %s in %s", want, body)
	}
}
