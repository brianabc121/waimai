package app_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// smallSides are the four kinds of conversation a picture is sent into, and
// who else may not see it (docs/IM_PERF_DESIGN.md LT12).
type smallSide struct {
	name, table string
	add         func(pic []byte) (string, error)
	open        func(token string, v app.FileViewer, small bool) (app.File, error)
	who         app.FileViewer
}

func smallSides(t *testing.T, s *store) []smallSide {
	t.Helper()
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	cid := eater(t, s)
	o, _ := riderChatOrder(t, s)
	gid, _, code := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	joinGroup(t, cid, code)
	by := app.UploadActor{Type: "customer", ID: cid}
	me := app.FileViewer{CustomerID: cid}
	chat := func(token string, v app.FileViewer, small bool) (app.File, error) {
		return a.ChatImageFor(ctx, token, v, small)
	}
	rider := func(token string, v app.FileViewer, small bool) (app.File, error) {
		if small {
			return a.RiderSmallImageFor(ctx, token, v)
		}
		f, err := a.OpenRiderMediaFor(ctx, token, v)
		if err != nil {
			return app.File{}, err
		}
		var b bytes.Buffer
		_, err = b.ReadFrom(f)
		return app.File{Data: b.Bytes()}, err
	}
	return []smallSide{
		{"the store's chat", "chat_images", func(pic []byte) (string, error) {
			return a.AddChatImage(ctx, "customer", s.branchID, cid, app.Upload{Data: pic, By: by})
		}, chat, me},
		{"the platform's support", "support_images", func(pic []byte) (string, error) {
			return a.AddSupportImage(ctx, fmt.Sprintf("c_%d", cid), false, app.Upload{Data: pic, By: by})
		}, chat, me},
		{"a group", "chat_group_images", func(pic []byte) (string, error) {
			up, err := a.CustomerGroupImage(ctx, cid, gid, app.Upload{Data: pic, By: by})
			if err != nil {
				return "", err
			}
			return up.Token, nil
		}, func(token string, v app.FileViewer, small bool) (app.File, error) {
			return a.GroupImageFor(ctx, token, v, small)
		}, me},
		{"the rider's chat", "rider_media", func(pic []byte) (string, error) {
			return a.AddRiderChatImage(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, pic)
		}, rider, app.FileViewer{Platform: true}},
	}
}

// TestChatSmallPictures: beside a picture of a conversation lies a copy 480
// wide, sealed under a name of its own; it opens for the same people and for
// nobody else, and a picture without one is given itself.
func TestChatSmallPictures(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	stranger := app.FileViewer{CustomerID: eater(t, s)}
	big, little := realJPEG(t, 1600, 1200), realJPEG(t, 300, 200)
	for _, side := range smallSides(t, s) {
		tok, err := side.add(big)
		noErr(t, err)
		var whole, small []byte
		noErr(t, a.DB.QueryRow(ctx, `SELECT content, small FROM `+side.table+` WHERE token=$1 AND sealed_key IS NOT NULL`, tok).Scan(&whole, &small))
		if !app.IsSealedFile(whole) || !app.IsSealedFile(small) || len(small)*2 > len(whole) {
			t.Fatalf("%s: kept as %d and %d bytes", side.name, len(whole), len(small))
		}
		f, err := side.open(tok, side.who, false)
		noErr(t, err)
		if !bytes.Equal(f.Data, big) {
			t.Fatalf("%s: the picture opened as %d bytes", side.name, len(f.Data))
		}
		f, err = side.open(tok, side.who, true)
		noErr(t, err)
		if w := widthOf(t, f.Data); w != 480 {
			t.Fatalf("%s: the small copy is %d wide", side.name, w)
		}
		for _, sm := range []bool{false, true} {
			if _, err := side.open(tok, stranger, sm); err == nil {
				t.Fatalf("%s: opened for someone else (small: %v)", side.name, sm)
			}
		}
		// the small copy's bytes do not open in the picture's place
		_, err = a.DB.Exec(ctx, `UPDATE `+side.table+` SET content = small WHERE token=$1`, tok)
		noErr(t, err)
		if _, err := side.open(tok, side.who, false); err == nil {
			t.Fatalf("%s: the small copy opened as the picture", side.name)
		}

		// a picture no wider than the copy would be has none
		tok, err = side.add(little)
		noErr(t, err)
		noErr(t, a.DB.QueryRow(ctx, `SELECT small FROM `+side.table+` WHERE token=$1`, tok).Scan(&small))
		f, err = side.open(tok, side.who, true)
		noErr(t, err)
		if small != nil || !bytes.Equal(f.Data, little) {
			t.Fatalf("%s: a little picture's copy: %d bytes kept, %d given", side.name, len(small), len(f.Data))
		}
	}
}

// TestChatSmallPicturesKept: in the bucket the small copy is an object of its
// own that the clean-up leaves alone; when the month's key goes it is sealed
// again with the picture; and one kept in the database moves to the bucket.
func TestChatSmallPicturesKept(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	resetMove(t)
	t.Cleanup(func() { resetMove(t) })
	var lastUpload int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM uploads`).Scan(&lastUpload))
	big := realJPEG(t, 1600, 1200)
	sides := smallSides(t, s)
	stay := map[string]string{} // in the database when the move starts
	for _, side := range sides {
		tok, err := side.add(big)
		noErr(t, err)
		stay[side.table] = tok
	}

	m := useMem(t)
	t.Cleanup(func() { noErr(t, a.UndoMoveSince(context.Background(), lastUpload)) })
	object := func(table, tok string) string {
		t.Helper()
		var bucket, key string
		noErr(t, a.DB.QueryRow(ctx, `SELECT u.bucket, u.key FROM `+table+` x JOIN uploads u ON u.token = x.small_object
			WHERE x.token=$1 AND u.state='ready'`, tok).Scan(&bucket, &key))
		if bucket != "private" || !strings.HasSuffix(key, ".bin") {
			t.Fatalf("%s: the small copy lies at %s %s", table, bucket, key)
		}
		return key
	}
	seen := func(side smallSide, tok string) {
		t.Helper()
		f, err := side.open(tok, side.who, true)
		noErr(t, err)
		if w := widthOf(t, f.Data); w != 480 {
			t.Fatalf("%s: %d wide", side.name, w)
		}
	}
	old := time.Now().UTC().AddDate(0, -8, 0)
	key, err := a.OldDataKey(ctx, "chat", time.Date(old.Year(), old.Month(), 1, 0, 0, 0, 0, time.UTC))
	noErr(t, err)
	put := map[string]string{}
	for _, side := range sides {
		tok, err := side.add(big)
		noErr(t, err)
		put[side.table] = tok
		at := object(side.table, tok)
		seen(side, tok)
		_, err = a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '30 days' WHERE key=$1`, at)
		noErr(t, err)
		noErr(t, a.CleanUploads(ctx))
		if !m.Has(storage.Private, at) {
			t.Fatalf("%s: a small copy in use was trashed", side.name)
		}
		// as if sent eight months ago
		f, err := side.open(tok, side.who, true)
		noErr(t, err)
		for col, plain := range map[string][]byte{"file": big, "small": f.Data} {
			b, err := a.SealFileWith(ctx, key, app.FileWhat(side.table, col, tok), plain)
			noErr(t, err)
			ref := map[string]string{"file": "object", "small": "small_object"}[col]
			var k string
			noErr(t, a.DB.QueryRow(ctx, `SELECT u.key FROM `+side.table+` x JOIN uploads u ON u.token = x.`+ref+` WHERE x.token=$1`, tok).Scan(&k))
			noErr(t, m.Put(ctx, storage.Private, k, "application/octet-stream", "", b))
		}
		_, err = a.DB.Exec(ctx, `UPDATE `+side.table+` SET sealed_key=$2 WHERE token=$1`, tok, key)
		noErr(t, err)
	}
	_, err = a.DestroyDataKeys(ctx, time.Now())
	noErr(t, err)
	for _, side := range sides {
		seen(side, put[side.table])
	}

	v := runMove(t)
	for _, f := range v.Failures {
		if f.Key == stay["chat_images"] || f.Key == stay["support_images"] || f.Key == stay["chat_group_images"] || f.Key == stay["rider_media"] {
			t.Fatalf("not copied: %+v", f)
		}
	}
	for _, side := range sides {
		tok := stay[side.table]
		object(side.table, tok)
		_, err := a.DB.Exec(ctx, `UPDATE `+side.table+` SET small = $2 WHERE token=$1`, tok, []byte{2, 0})
		noErr(t, err)
		seen(side, tok) // from the bucket
	}
}
