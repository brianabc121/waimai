package app_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// phonePhoto is a picture with something on every part of it, as a phone's.
func phonePhoto(t *testing.T, w, h int, seed int64) []byte {
	t.Helper()
	r := rand.New(rand.NewSource(seed))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y += 8 {
		for x := 0; x < w; x += 8 {
			c := color.RGBA{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256)), 255}
			for i := 0; i < 64; i++ {
				img.Set(x+i%8, y+i/8, c)
			}
		}
	}
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, img, &jpeg.Options{Quality: 60}))
	return b.Bytes()
}

func wideOf(t *testing.T, b []byte) int {
	t.Helper()
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	noErr(t, err)
	return c.Width
}

// A photo staff take has a copy 480 wide beside it, read by the same rules as
// the photo; one no wider is shown itself (docs/MERCHANT_PERF_DESIGN.md SD17).
// Kept in the database, then in the object store.
func TestStaffPhotoSmalls(t *testing.T) {
	ctx, a := context.Background(), testApp
	run := func(t *testing.T) {
		s, other := newStore(t, true), newStore(t, true)
		u := userByLogin(t, s.ownerName)
		big := phonePhoto(t, 1200, 900, 1)
		id, err := a.AddStockPhoto(ctx, u, s.branchID, app.Upload{Data: big, By: app.UploadActor{Type: "staff", ID: u.ID}})
		noErr(t, err)
		sm, err := a.StockPhotoFile(ctx, s.branchID, id, true)
		noErr(t, err)
		if !sm.Small || sm.Fresh || wideOf(t, sm.Data) != 480 || len(sm.Data) >= len(big) {
			t.Fatalf("the small copy: %v, %d wide, %d bytes of %d", sm.Small, wideOf(t, sm.Data), len(sm.Data), len(big))
		}
		full, err := a.StockPhotoFile(ctx, s.branchID, id, false)
		noErr(t, err)
		if full.Small || (full.URL == "" && !bytes.Equal(full.Data, big)) {
			t.Fatal("the photo itself is not what came in")
		}
		// another store sees neither
		_, err = a.StockPhotoFile(ctx, other.branchID, id, true)
		wantCode(t, err, "NOT_FOUND")
		// one no wider: asked for its small copy, itself
		tiny := phonePhoto(t, 400, 300, 2)
		id, err = a.AddStockPhoto(ctx, u, s.branchID, app.Upload{Data: tiny, By: app.UploadActor{Type: "staff", ID: u.ID}})
		noErr(t, err)
		f, err := a.StockPhotoFile(ctx, s.branchID, id, true)
		noErr(t, err)
		if f.Small || (f.URL == "" && !bytes.Equal(f.Data, tiny)) {
			t.Fatalf("a photo 400 wide: %v", f.Small)
		}
	}
	t.Run("in the database", run)
	t.Run("in the object store", func(t *testing.T) {
		useMem(t)
		run(t)
		// its small copy's file gone: the photo
		s := newStore(t, true)
		u := userByLogin(t, s.ownerName)
		id, err := a.AddStockPhoto(ctx, u, s.branchID, app.Upload{Data: phonePhoto(t, 1200, 900, 3), By: app.UploadActor{Type: "staff", ID: u.ID}})
		noErr(t, err)
		var token *string
		noErr(t, a.DB.QueryRow(ctx, `SELECT small_object FROM stock_photos WHERE id=$1 AND small IS NULL AND image IS NULL`, id).Scan(&token))
		if token == nil {
			t.Fatal("no file for the small copy")
		}
		if _, err := a.DB.Exec(ctx, `DELETE FROM uploads WHERE token=$1`, *token); err != nil {
			t.Fatal(err)
		}
		f, err := a.StockPhotoFile(ctx, s.branchID, id, true)
		noErr(t, err)
		if f.Small || f.URL == "" {
			t.Fatalf("its small copy is gone: %+v", f)
		}
	})
}

// A checklist's photos: a small copy as well, gone with the photo when its
// time is over; one of the person themself is kept by no browser.
func TestChecklistPhotoSmalls(t *testing.T) {
	ctx, a := context.Background(), testApp
	f := newCkFixture(t)
	_, err := a.SaveChecklist(ctx, f.owner, f.s.branchID, app.Checklist{Name: "开店清单", DaysKind: "daily", Anchor: "fixed", StartAt: "09:00",
		DueMin: 30, CloseMin: 120, Branches: []int64{f.s.branchID}, Targets: []app.ChecklistTarget{{Kind: "custom", Name: "服务员"}},
		Items: []app.ChecklistItem{{Name: "门口拍照", Method: "photo", MinPhotos: 1, MaxPhotos: 2}}})
	noErr(t, err)
	f.plan(t, "08:00")
	r := runOf(t, f.mine(t, f.waiter, "09:00"), "开店清单")
	taken := f.at(t, "09:06")
	id, err := a.AddChecklistPhoto(ctx, f.waiter, r.Marks[0].ID, app.Upload{Data: phonePhoto(t, 1200, 900, 4)}, &taken, false, f.at(t, "09:06"))
	noErr(t, err)
	for _, who := range []struct {
		name string
		read func() (app.File, error)
	}{
		{"who took it", func() (app.File, error) { return a.WorkChecklistPhoto(ctx, f.waiter, id, true) }},
		{"the store", func() (app.File, error) { return a.StoreChecklistPhoto(ctx, f.s.branchID, id, true) }},
	} {
		p, err := who.read()
		noErr(t, err)
		if !p.Small || p.Fresh || wideOf(t, p.Data) != 480 {
			t.Fatalf("%s: %v %v", who.name, p.Small, p.Fresh)
		}
	}
	_, err = a.WorkChecklistPhoto(ctx, f.cook, id, true)
	wantCode(t, err, "NOT_FOUND")
	if _, err := a.DB.Exec(ctx, `UPDATE checklist_marks SET selfie=true WHERE id=$1`, r.Marks[0].ID); err != nil {
		t.Fatal(err)
	}
	p, err := a.WorkChecklistPhoto(ctx, f.waiter, id, true)
	noErr(t, err)
	if !p.Fresh {
		t.Fatal("a photo of the person themself may be kept by the browser")
	}
	if _, err := a.DB.Exec(ctx, `UPDATE checklist_photos SET created_at = now() - interval '400 days' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	_, err = a.PurgeChecklistPhotos(ctx)
	noErr(t, err)
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT num_nonnulls(image, object, small, small_object) FROM checklist_photos WHERE id=$1 AND purged_at IS NOT NULL`, id).Scan(&left))
	if left != 0 {
		t.Fatalf("%d of the photo's files are left after its time", left)
	}
}

// A receipt taken again keeps its number: the address the pages ask by has
// when it came in, so the small copy a browser kept is not the old one.
func TestReceiptPhotoTakenAgain(t *testing.T) {
	ctx, a := context.Background(), testApp
	f := newRqFixture(t)
	now := time.Now()
	r := f.claim(t, f.lin, []app.ReceiptIn{{Amount: 23000, Day: f.day(0), Vendor: "市场", Category: "food"}}, [][]byte{phonePhoto(t, 1200, 900, 5)}, now)
	x := r.Receipts[0]
	one, err := a.ReceiptPhotoOf(ctx, f.lin, x.ID, true)
	noErr(t, err)
	if !one.Small || x.PhotoV == 0 {
		t.Fatalf("small %v, came in %d", one.Small, x.PhotoV)
	}
	noErr(t, a.AddReceiptPhoto(ctx, f.lin, r.ID, x.ID, app.Upload{Data: phonePhoto(t, 1200, 900, 6)}))
	r, err = a.RequestOf(ctx, f.lin, r.ID, "", now)
	noErr(t, err)
	two, err := a.ReceiptPhotoOf(ctx, f.lin, x.ID, true)
	noErr(t, err)
	if r.Receipts[0].PhotoV <= x.PhotoV || bytes.Equal(one.Data, two.Data) {
		t.Fatalf("taken again: %d after %d, the same picture: %v", r.Receipts[0].PhotoV, x.PhotoV, bytes.Equal(one.Data, two.Data))
	}
	// taken again too small to have one: not the old one's
	noErr(t, a.AddReceiptPhoto(ctx, f.lin, r.ID, x.ID, app.Upload{Data: tinyJPEG}))
	three, err := a.ReceiptPhotoOf(ctx, f.lin, x.ID, true)
	noErr(t, err)
	if three.Small || !bytes.Equal(three.Data, tinyJPEG) {
		t.Fatal("the small copy of the photo before is still shown")
	}
}
