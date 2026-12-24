package app_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// Every column that holds the token of a file in the object store can be
// filled by the move from the bytes kept beside it: the 2026-12-16 check
// found twelve tables the move did not know (docs/OBJECT_STORAGE_DESIGN.md
// §16.7). A new table of files goes into moveSources (storage_move.go).
func TestMoveSourcesComplete(t *testing.T) {
	cols, unknown := app.MoveColumns()
	moved := map[string]bool{}
	for _, c := range cols {
		moved[c] = true
	}
	// only ever in the object store: the long videos of posts, which need the
	// store to be sent at all (a chat's video of a minute is kept in the
	// database without one, its still too)
	storeOnly := map[string]bool{"videos.object": true, "videos.poster_object": true, "videos.small_object": true, "video_sheets.object": true}
	for _, c := range app.ObjectRefColumns() {
		if !moved[c] && !storeOnly[c] {
			t.Errorf("%s holds files the move does not copy: add it to moveSources in internal/app/storage_move.go", c)
		}
	}
	for _, k := range unknown {
		t.Errorf("a source of the move with no kind of upload: %s", k)
	}
	// and every source's columns exist
	ctx := context.Background()
	for _, c := range cols {
		table, col, _ := strings.Cut(c, ".")
		var n int
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_schema='public' AND table_name=$1 AND column_name=$2`, table, col).Scan(&n))
		if n != 1 {
			t.Errorf("the move names %s, which is not a column", c)
		}
	}
}

// The rider chat's files go to the private bucket when there is one, sealed
// as the store chats' are, and open as they were sent.
func TestRiderChatFilesInBucket(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, _ := riderChatOrder(t, s)
	m := useMem(t)
	pic := realJPEG(t, 40, 30)
	tok, err := a.AddRiderChatImage(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, pic)
	noErr(t, err)
	var bucket, key, kind string
	var branch *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT u.bucket, u.key, u.kind, u.branch_id FROM rider_media r JOIN uploads u ON u.token = r.object
		WHERE r.token=$1 AND r.content IS NULL AND r.sealed_key IS NOT NULL AND u.state='ready'`, tok).Scan(&bucket, &key, &kind, &branch))
	held, err := m.Get(ctx, storage.Bucket(bucket), key, 1<<20, "")
	noErr(t, err)
	if bucket != "private" || kind != "rider_media" || branch == nil || *branch != s.branchID ||
		!strings.HasSuffix(key, ".bin") || !app.IsSealedFile(held) || bytes.Contains(held, pic[:64]) {
		t.Fatalf("in the bucket: %s %s %s %v, %d bytes", bucket, kind, key, branch, len(held))
	}
	f, err := a.OpenRiderMedia(ctx, tok)
	noErr(t, err)
	if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, pic) {
		t.Fatalf("opened from the bucket: %d bytes, %v", len(got), err)
	}
	// in use: the clean-up leaves it alone
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '30 days' WHERE key=$1`, key)
	noErr(t, err)
	noErr(t, a.CleanUploads(ctx))
	if !m.Has(storage.Private, key) {
		t.Fatal("a rider chat's picture in use was trashed")
	}
}

// Files kept in the database by the tables the move did not know are copied
// too: a rider chat's picture (sealed, it moves as it is and still opens)
// and a checklist's reference photo.
func TestMoveSealedAndNewSources(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	resetMove(t)
	t.Cleanup(func() { resetMove(t) })
	var lastUpload int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM uploads`).Scan(&lastUpload))
	t.Cleanup(func() { noErr(t, a.UndoMoveSince(context.Background(), lastUpload)) })

	o, _ := riderChatOrder(t, s)
	pic, ref := realJPEG(t, 40, 30), realJPEG(t, 32, 32)
	tok, err := a.AddRiderChatImage(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, pic)
	noErr(t, err)
	var sealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT content FROM rider_media WHERE token=$1 AND object IS NULL`, tok).Scan(&sealed))
	var refID int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO checklist_refs (branch_id, image) VALUES ($1, $2) RETURNING id`, s.branchID, ref).Scan(&refID))

	m := useMem(t)
	v := runMove(t)
	for _, f := range v.Failures {
		if (f.Source == "rider_media" && f.Key == tok) || (f.Source == "checklist_ref" && f.Key == fmt.Sprint(refID)) {
			t.Fatalf("not copied: %+v", f)
		}
	}
	// the sealed bytes as they were, in the private bucket
	var rkey string
	noErr(t, a.DB.QueryRow(ctx, `SELECT u.key FROM rider_media r JOIN uploads u ON u.token = r.object
		WHERE r.token=$1 AND r.content IS NOT NULL AND u.state='ready'`, tok).Scan(&rkey))
	held, err := m.Get(ctx, storage.Private, rkey, 1<<20, "")
	noErr(t, err)
	if !bytes.Equal(held, sealed) || !strings.HasSuffix(rkey, ".bin") {
		t.Fatalf("the rider chat's picture in the bucket: %s, %d bytes", rkey, len(held))
	}
	// read from the bucket while its bytes are still kept here
	_, err = a.DB.Exec(ctx, `UPDATE rider_media SET content = $2 WHERE token=$1`, tok, []byte{2, 0})
	noErr(t, err)
	f, err := a.OpenRiderMedia(ctx, tok)
	noErr(t, err)
	if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, pic) {
		t.Fatalf("the moved picture, read from the bucket: %d bytes, %v", len(got), err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE rider_media SET content = $2 WHERE token=$1`, tok, sealed)
	noErr(t, err)

	var okey string
	noErr(t, a.DB.QueryRow(ctx, `SELECT u.key FROM checklist_refs c JOIN uploads u ON u.token = c.object
		WHERE c.id=$1 AND c.image IS NOT NULL AND u.state='ready'`, refID).Scan(&okey))
	if got, err := m.Get(ctx, storage.Private, okey, 1<<20, ""); err != nil || !bytes.Equal(got, ref) ||
		!strings.Contains(okey, "checklist_ref/") || !strings.HasSuffix(okey, ".jpg") {
		t.Fatalf("the checklist's photo in the bucket: %s %v", okey, err)
	}
}
