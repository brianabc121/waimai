package app_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// TestChatFilesSealed: the files of conversations are kept sealed
// (docs/SECURITY_DESIGN.md §6.2.3), in the database and in the bucket
// alike; they come in through this server only and open for the page as
// they were sent. A file is bound to its row.
func TestChatFilesSealed(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid := eater(t, s)
	who := app.UploadActor{Type: "customer", ID: cid}
	pic := realJPEG(t, 40, 30)

	// in the database
	tok, err := a.AddChatImage(ctx, "customer", s.branchID, cid, app.Upload{Data: pic, By: who})
	noErr(t, err)
	var content []byte
	var key *int32
	noErr(t, a.DB.QueryRow(ctx, `SELECT content, sealed_key FROM chat_images WHERE token=$1`, tok).Scan(&content, &key))
	if key == nil || !app.IsSealedFile(content) || bytes.Contains(content, pic[:64]) {
		t.Fatalf("kept as: key %v, %d bytes", key, len(content))
	}
	f, err := a.ChatImage(ctx, tok)
	noErr(t, err)
	if !bytes.Equal(f.Data, pic) || f.URL != "" {
		t.Fatalf("opened: %d bytes, %q", len(f.Data), f.URL)
	}
	// one picture's bytes in another's row do not open
	tok2, err := a.AddChatImage(ctx, "store", s.branchID, cid, app.Upload{Data: realJPEG(t, 20, 20), By: app.UploadActor{Type: "staff"}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE chat_images SET content=$2 WHERE token=$1`, tok2, content)
	noErr(t, err)
	if _, err := a.ChatImage(ctx, tok2); err == nil {
		t.Fatal("a picture opened in another's row")
	}
	// a file the browser put in the bucket is not taken
	_, err = a.AddChatImage(ctx, "customer", s.branchID, cid, app.Upload{Token: "0123456789abcdef0123456789abcdef", By: who})
	wantCode(t, err, "VALIDATION")

	// with a bucket: the browser is told to send the file here (a photo of
	// a door too, sealed here as well), while a customer's own picture still
	// goes straight to the bucket
	m := useMem(t)
	tk, err := a.BeginUpload(ctx, who, 0, "chat", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	door, err := a.BeginUpload(ctx, who, 0, "door", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	avatar, err := a.BeginUpload(ctx, who, 0, "avatar", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	if tk.Mode != "proxy" || tk.URL != "" || door.Mode != "proxy" || avatar.Mode != "direct" {
		t.Fatalf("tickets: chat %+v, door %+v, avatar %+v", tk, door, avatar)
	}
	tok3, err := a.AddChatImage(ctx, "customer", s.branchID, cid, app.Upload{Data: pic, By: who})
	noErr(t, err)
	var bucket, okey string
	noErr(t, a.DB.QueryRow(ctx, `SELECT u.bucket, u.key FROM chat_images i JOIN uploads u ON u.token = i.object
		WHERE i.token=$1 AND i.content IS NULL AND i.sealed_key IS NOT NULL`, tok3).Scan(&bucket, &okey))
	held, err := m.Get(ctx, storage.Bucket(bucket), okey, 1<<20, "")
	noErr(t, err)
	if bucket != "private" || !strings.HasSuffix(okey, ".bin") || !app.IsSealedFile(held) || bytes.Contains(held, pic[:64]) {
		t.Fatalf("in the bucket: %s %s, %d bytes", bucket, okey, len(held))
	}
	f, err = a.ChatImage(ctx, tok3)
	noErr(t, err)
	if !bytes.Equal(f.Data, pic) || f.URL != "" {
		t.Fatalf("opened from the bucket: %d bytes, %q", len(f.Data), f.URL)
	}
}

// TestChatFilesSurvivors: when a month's chat key goes, the files still kept
// under it (a reported conversation) are sealed again with the evidence key,
// in the database and in the bucket; one that does not open goes, and its
// message reads as expired.
func TestChatFilesSurvivors(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	m := useMem(t)
	cid := eater(t, s)
	o, _ := riderChatOrder(t, s)
	pic, other := realJPEG(t, 40, 30), realJPEG(t, 30, 20)

	// as if sent eight months ago, under that month's key
	old := time.Now().UTC().AddDate(0, -8, 0)
	key, err := a.OldDataKey(ctx, "chat", time.Date(old.Year(), old.Month(), 1, 0, 0, 0, 0, time.UTC))
	noErr(t, err)
	reseal := func(table, col, token string, plain []byte) []byte {
		b, err := a.SealFileWith(ctx, key, app.FileWhat(table, col, token), plain)
		noErr(t, err)
		return b
	}
	// a rider's picture, in the database
	rtok, err := a.AddRiderChatImage(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, pic)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_media SET content=$2, object=NULL, sealed_key=$3 WHERE token=$1`, rtok, reseal("rider_media", "file", rtok, pic), key)
	noErr(t, err)
	// a store chat's picture, in the bucket
	ctok, err := a.AddChatImage(ctx, "customer", s.branchID, cid, app.Upload{Data: pic, By: app.UploadActor{Type: "customer", ID: cid}})
	noErr(t, err)
	var object, bucket, okey string
	noErr(t, a.DB.QueryRow(ctx, `SELECT u.token, u.bucket, u.key FROM chat_images i JOIN uploads u ON u.token = i.object WHERE i.token=$1`, ctok).
		Scan(&object, &bucket, &okey))
	noErr(t, m.Put(ctx, storage.Bucket(bucket), okey, "application/octet-stream", "", reseal("chat_images", "file", ctok, pic)))
	_, err = a.DB.Exec(ctx, `UPDATE chat_images SET sealed_key=$2 WHERE token=$1`, ctok, key)
	noErr(t, err)
	// one that does not open: another picture's bytes
	btok, err := a.AddChatImage(ctx, "store", s.branchID, cid, app.Upload{Data: other, By: app.UploadActor{Type: "staff"}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE chat_images SET content=$2, object=NULL, sealed_key=$3 WHERE token=$1`, btok, reseal("chat_images", "file", ctok, other), key)
	noErr(t, err)

	_, err = a.DestroyDataKeys(ctx, time.Now())
	noErr(t, err)
	// read by a server that never had the old key
	fresh := app.New(a.DB, "test-secret")
	fresh.UseObjects(m)
	evidence := func(table, token string) {
		t.Helper()
		var purpose string
		noErr(t, a.DB.QueryRow(ctx, `SELECT k.purpose FROM `+table+` x JOIN data_keys k ON k.id = x.sealed_key WHERE x.token=$1`, token).Scan(&purpose))
		if purpose != "evidence" {
			t.Fatalf("%s %s kept under the %s key", table, token, purpose)
		}
	}
	evidence("rider_media", rtok)
	rf, err := fresh.OpenRiderMedia(ctx, rtok)
	noErr(t, err)
	if got, err := io.ReadAll(rf); err != nil || !bytes.Equal(got, pic) {
		t.Fatalf("the rider's picture after: %d bytes, %v", len(got), err)
	}
	evidence("chat_images", ctok)
	var now string
	noErr(t, a.DB.QueryRow(ctx, `SELECT object FROM chat_images WHERE token=$1`, ctok).Scan(&now))
	if now == object {
		t.Fatal("sealed again into the same object")
	}
	f, err := fresh.ChatImage(ctx, ctok)
	noErr(t, err)
	if !bytes.Equal(f.Data, pic) {
		t.Fatalf("the store chat's picture after: %d bytes", len(f.Data))
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_images WHERE token=$1`, btok).Scan(&n))
	if n != 0 {
		t.Fatal("a picture that does not open is still kept")
	}
}
