package app_test

// Review 5b80f72, batch 12: the files in the object store, the promotional
// media, and the migrations' triggers (docs/DESIGN.md §31).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// hookStore is an object store in memory that fails where a test says, and
// runs a test's step before a file is deleted.
type hookStore struct {
	*storage.Mem
	mu        sync.Mutex
	fail      map[string]bool // "bucket/key" whose deletion fails
	beforeDel func(b storage.Bucket, key string)
}

func (h *hookStore) Delete(ctx context.Context, b storage.Bucket, key string) error {
	h.mu.Lock()
	fail, before := h.fail[string(b)+"/"+key], h.beforeDel
	h.mu.Unlock()
	if before != nil {
		before(b, key)
	}
	if fail {
		return errors.New("the store did not answer")
	}
	return h.Mem.Delete(ctx, b, key)
}

func (h *hookStore) failOn(b storage.Bucket, key string, on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.fail[string(b)+"/"+key] = on
}

func useHook(t *testing.T) *hookStore {
	t.Helper()
	h := &hookStore{Mem: storage.NewMem(), fail: map[string]bool{}}
	testApp.UseObjects(h)
	t.Cleanup(func() { testApp.UseObjects(nil); h.Mem.Close() })
	return h
}

func origLeft(t *testing.T, tok string) bool {
	t.Helper()
	var left bool
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT orig_left FROM uploads WHERE token=$1`, tok).Scan(&left))
	return left
}

// B29-5: a store that fails on one file stops neither the clean-up of the
// others nor the deletion of that file's original the next day; the trash
// is not emptied while the original is still in place.
func TestReviewB12CleanGoesOn(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	h := useHook(t)
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	pic := realJPEG(t, 20, 20)
	var toks []string
	for i := 0; i < 3; i++ {
		url, err := a.AddImage(ctx, staff, s.branchID, pic)
		noErr(t, err)
		toks = append(toks, token(url))
	}
	_, err := a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '8 days' WHERE token = ANY($1)`, toks)
	noErr(t, err)
	bad := toks[0]
	h.failOn(storage.Public, "p/"+bad+".jpg", true)

	if err := a.CleanUploads(ctx); err == nil {
		t.Fatal("a failure is said")
	}
	for _, tok := range toks[1:] {
		if uploadState(t, tok) != "trashed" || h.Has(storage.Public, "p/"+tok+".jpg") {
			t.Fatalf("the other files go to the trash: %s %s", tok, uploadState(t, tok))
		}
	}
	if uploadState(t, bad) != "trashed" || !h.Has(storage.Public, "p/"+bad+".jpg") {
		t.Fatalf("the file the store failed on: %s", uploadState(t, bad))
	}
	// in the trash for a month: emptied only once the original is gone
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET trashed_at = now() - interval '31 days' WHERE token=$1`, bad)
	noErr(t, err)
	_ = a.CleanUploads(ctx)
	if uploadState(t, bad) != "trashed" || !h.Has(storage.Private, "trash/public/p/"+bad+".jpg") {
		t.Fatalf("the trash was emptied with the original in place: %s", uploadState(t, bad))
	}
	// the next day the store answers: the original goes, then the trash
	h.failOn(storage.Public, "p/"+bad+".jpg", false)
	noErr(t, a.CleanUploads(ctx))
	if h.Has(storage.Public, "p/"+bad+".jpg") {
		t.Fatal("the original is still read where it was")
	}
	if origLeft(t, bad) {
		t.Fatal("orig_left stays after the original is gone")
	}
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, bad) != "deleted" || h.Has(storage.Private, "trash/public/p/"+bad+".jpg") {
		t.Fatalf("the trash after the original: %s", uploadState(t, bad))
	}
}

// B29-6: a browser that reports its file while the clean-up takes the old
// ticket away either gets the file in place or is told it expired; never a
// ready file that is gone.
func TestReviewB12ExpireWaitsForTheBrowser(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	h := useHook(t)
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	pic := realJPEG(t, 20, 20)
	tk, err := a.BeginUpload(ctx, staff, s.branchID, "image", "image/jpeg", int64(len(pic)))
	noErr(t, err)
	if code := put(t, tk, "image/jpeg", pic); code/100 != 2 {
		t.Fatalf("upload refused: %d", code)
	}
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET created_at = now() - interval '25 hours' WHERE token=$1`, tk.Token)
	noErr(t, err)
	t.Cleanup(func() { // its file was in this test's store
		_, err := a.DB.Exec(ctx, `UPDATE uploads SET created_at = now() WHERE token=$1`, tk.Token)
		noErr(t, err)
	})
	reported := make(chan error, 1)
	var once sync.Once
	h.beforeDel = func(b storage.Bucket, key string) {
		if key != "tmp/"+tk.Token {
			return
		}
		once.Do(func() {
			go func() { _, err := a.CompleteUpload(ctx, staff, tk.Token); reported <- err }()
			time.Sleep(400 * time.Millisecond)
		})
	}
	_ = a.CleanUploads(ctx)
	h.beforeDel = nil
	var rep error
	select {
	case rep = <-reported:
	case <-time.After(10 * time.Second):
		t.Fatal("the report never came back")
	}
	state := uploadState(t, tk.Token)
	there := h.Has(storage.Public, "p/"+tk.Token+".jpg")
	switch {
	case state == "ready" && there && rep == nil:
	case state == "expired" && !there && rep != nil:
		wantCode(t, rep, "UPLOAD_EXPIRED")
	default:
		t.Fatalf("the upload is %s, its file there: %v, the browser was told %v", state, there, rep)
	}
}

// B29-8: a restore that worked says so, though the copy in the trash stayed.
func TestReviewB12RestoreSaysYes(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	h := useHook(t)
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	url, err := a.AddImage(ctx, staff, s.branchID, realJPEG(t, 20, 20))
	noErr(t, err)
	tok := token(url)
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '8 days' WHERE token=$1`, tok)
	noErr(t, err)
	noErr(t, a.CleanUploads(ctx))
	if uploadState(t, tok) != "trashed" {
		t.Fatal("not in the trash")
	}
	h.failOn(storage.Private, "trash/public/p/"+tok+".jpg", true)
	got, err := a.AdminRestoreUpload(ctx, adminActor(t), list0(t, a, tok))
	noErr(t, err)
	if got == "" || uploadState(t, tok) != "ready" || !h.Has(storage.Public, "p/"+tok+".jpg") {
		t.Fatalf("restored to %q: %s", got, uploadState(t, tok))
	}
}

// B29-3, B29-4: settling what the comparison found looks again first: a copy
// in the trash is a file a row knows, and a file that is there is not lost.
func TestReviewB12StraysLookAgain(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	h := useHook(t)
	admin := adminActor(t)
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	trashed, err := a.AddImage(ctx, staff, s.branchID, realJPEG(t, 20, 20))
	noErr(t, err)
	kept, err := a.AddImage(ctx, staff, s.branchID, realJPEG(t, 22, 22))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET confirmed_at = now() - interval '8 days' WHERE token=$1`, token(trashed))
	noErr(t, err)
	noErr(t, a.CleanUploads(ctx))
	inTrash := "trash/public/p/" + token(trashed) + ".jpg"
	if uploadState(t, token(trashed)) != "trashed" || !h.Has(storage.Private, inTrash) {
		t.Fatal("not in the trash")
	}
	stray := func(problem, bucket, key string) int64 {
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO upload_strays (problem, bucket, key) VALUES ($1, $2, $3) RETURNING id`, problem, bucket, key).Scan(&id))
		return id
	}
	// an old record of an orphan: the same key is now the trash copy of a row
	noErr(t, a.AdminResolveStray(ctx, admin, stray("orphan", "private", inTrash)))
	if !h.Has(storage.Private, inTrash) {
		t.Fatal("the only copy of a file in the trash was deleted")
	}
	// a file said to be missing that is there
	noErr(t, a.AdminResolveStray(ctx, admin, stray("missing", "public", "p/"+token(kept)+".jpg")))
	if uploadState(t, token(kept)) != "ready" {
		t.Fatalf("a file that is there was marked %s", uploadState(t, token(kept)))
	}
	img, err := a.ImageLocation(ctx, token(kept))
	if err != nil || img == "" {
		t.Fatalf("the picture is not found: %q %v", img, err)
	}
	// one really gone is settled as before
	noErr(t, h.Mem.Delete(ctx, storage.Public, "p/"+token(kept)+".jpg"))
	noErr(t, a.AdminResolveStray(ctx, admin, stray("missing", "public", "p/"+token(kept)+".jpg")))
	if uploadState(t, token(kept)) != "deleted" {
		t.Fatal("a file that is gone stays ready")
	}
}

func resetMove(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE file_move SET status='idle', read_from='store', copied=0, copied_bytes=0, cleared=0, started_at=NULL, copied_at=NULL, cleared_at=NULL`)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `DELETE FROM file_move_failures`)
	noErr(t, err)
}

func runMove(t *testing.T) *app.MoveView {
	t.Helper()
	ctx := context.Background()
	_, err := testApp.AdminMoveFiles(ctx, adminActor(t), "start")
	noErr(t, err)
	var v *app.MoveView
	for i := 0; i < 400; i++ {
		_, err := testApp.MoveFilesStep(ctx)
		noErr(t, err)
		if v, err = testApp.AdminStorageMove(ctx); err != nil || v.Step != "copying" {
			noErr(t, err)
			return v
		}
	}
	t.Fatalf("the copy did not end: %+v", v)
	return nil
}

// B29-1, B29-12: a new store's files kept in the database are copied, its
// upload limit is for what it uploads; a start with nothing left to copy
// does not start the watching again.
func TestReviewB12MoveNewStore(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	resetMove(t)
	t.Cleanup(func() { resetMove(t) })
	// what this test copies goes to its own store, which is gone after it:
	// later tests' moves must copy those files again
	var lastUpload int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM uploads`).Scan(&lastUpload))
	t.Cleanup(func() { noErr(t, a.UndoMoveSince(context.Background(), lastUpload)) })
	withSignupSettings(t, func(st *app.SignupSettings) { st.NewUploadMB = 1 })
	_, err := a.DB.Exec(ctx, `UPDATE merchants SET source='self', reviewed_at=NULL, new_until=now() + interval '20 days'
		WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	noErr(t, err)
	// 700 KB of video in the database: under the 1 MB, twice over it once copied
	video := append([]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), bytes.Repeat([]byte{5}, 700<<10)...)
	md, err := a.AddMedia(ctx, s.branchID, app.Upload{Data: video}, app.MediaInput{})
	noErr(t, err)
	useMem(t)
	v := runMove(t)
	for _, f := range v.Failures {
		if f.Source == "media" && f.Key == fmt.Sprint(md.ID) {
			t.Fatalf("the new store's video was refused: %+v", f)
		}
	}
	var object *string
	noErr(t, a.DB.QueryRow(ctx, `SELECT object FROM store_media WHERE id=$1`, md.ID).Scan(&object))
	if object == nil || v.CopiedAt == nil {
		t.Fatalf("the video was not copied: %+v", v)
	}
	// ten days of watching, then a start with nothing to copy
	_, err = a.DB.Exec(ctx, `DELETE FROM file_move_failures`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE file_move SET copied_at = now() - interval '10 days'`)
	noErr(t, err)
	// the copies' rows too, and those of the tests before this one: they took their copies back, but the rows stay
	_, err = a.DB.Exec(ctx, `UPDATE uploads SET created_at = created_at - interval '10 days'
		WHERE actor_type='move' AND created_at > now() - interval '10 days'`)
	noErr(t, err)
	v = runMove(t)
	if v.CopiedAt == nil || time.Since(*v.CopiedAt) < 9*24*time.Hour {
		t.Fatalf("the watching started again: %+v", v.CopiedAt)
	}
}

// B29-11: a switch the move's step does not allow says so and changes nothing.
func TestReviewB12MoveSwitches(t *testing.T) {
	ctx := context.Background()
	a := testApp
	admin := adminActor(t)
	resetMove(t)
	t.Cleanup(func() { resetMove(t) })
	useMem(t)
	audits := func() int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action LIKE 'storage.move_%'`).Scan(&n))
		return n
	}
	had := audits()
	_, err := a.AdminMoveFiles(ctx, admin, "pause")
	wantCode(t, err, "MOVE_STATE")
	_, err = a.DB.Exec(ctx, `UPDATE file_move SET status='clearing'`)
	noErr(t, err)
	_, err = a.AdminMoveFiles(ctx, admin, "read_db")
	wantCode(t, err, "MOVE_STATE")
	_, err = a.AdminMoveFiles(ctx, admin, "start")
	wantCode(t, err, "MOVE_STATE")
	var from string
	noErr(t, a.DB.QueryRow(ctx, `SELECT read_from FROM file_move`).Scan(&from))
	if from != "store" {
		t.Fatalf("read from %s", from)
	}
	if n := audits() - had; n != 0 {
		t.Fatalf("%d audit records of nothing done", n)
	}
	// what the step allows still works
	_, err = a.AdminMoveFiles(ctx, admin, "pause")
	noErr(t, err)
	_, err = a.AdminMoveFiles(ctx, admin, "read_db")
	noErr(t, err)
}

// B29-2: an ISO file that is a picture or sound is not a video.
func TestReviewB12NotEveryFtypIsAVideo(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	ftyp := func(major string, compat ...string) []byte {
		box := []byte(major + "\x00\x00\x00\x00" + strings.Join(compat, ""))
		size := 8 + len(box)
		head := []byte{0, 0, 0, byte(size)}
		return append(append(append(head, "ftyp"...), box...), bytes.Repeat([]byte{1}, 2000)...)
	}
	for name, b := range map[string][]byte{
		"HEIC": ftyp("heic", "mif1", "heic", "mp41"), "AVIF": ftyp("avif", "avif", "mif1", "miaf", "isom"),
		"M4A": ftyp("M4A ", "M4A ", "mp42", "isom"), "unknown": ftyp("zzzz", "zzzz"),
	} {
		_, err := testApp.AddMedia(ctx, s.branchID, app.Upload{Data: b}, app.MediaInput{})
		if err == nil {
			t.Errorf("%s was taken as a video", name)
		} else {
			wantCode(t, err, "VALIDATION")
		}
	}
	for name, b := range map[string][]byte{"mp4": ftyp("isom", "isom", "iso2", "avc1", "mp41"), "3gp": ftyp("3gp5", "3gp5"),
		"other with mp42": ftyp("abcd", "abcd", "mp42")} {
		m, err := testApp.AddMedia(ctx, s.branchID, app.Upload{Data: b}, app.MediaInput{})
		noErr(t, err)
		if m.Kind != "video" {
			t.Errorf("%s: %s", name, m.Kind)
		}
		noErr(t, testApp.DeleteMedia(ctx, s.branchID, m.ID))
	}
}

func f64(v float64) *float64 { return &v }

// B29-10, B29-13: the part of a video that plays is checked as it is kept;
// an empty read is not the end of the file.
func TestReviewB12VideoTrimAndRead(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	video := append([]byte("\x00\x00\x00\x14ftypmp42\x00\x00\x00\x00mp42"), bytes.Repeat([]byte{7}, 5000)...)
	_, err := a.AddMedia(ctx, s.branchID, app.Upload{Data: video}, app.MediaInput{TrimEnd: f64(0.2)})
	wantCode(t, err, "VALIDATION")
	m, err := a.AddMedia(ctx, s.branchID, app.Upload{Data: video}, app.MediaInput{TrimStart: f64(30), TrimEnd: f64(60)})
	noErr(t, err)
	_, err = a.UpdateMedia(ctx, s.branchID, m.ID, app.MediaInput{TrimEnd: f64(10)})
	wantCode(t, err, "VALIDATION")
	_, err = a.UpdateMedia(ctx, s.branchID, m.ID, app.MediaInput{TrimStart: f64(59.8)})
	wantCode(t, err, "VALIDATION")
	got, err := a.UpdateMedia(ctx, s.branchID, m.ID, app.MediaInput{TrimEnd: f64(0)})
	noErr(t, err)
	if got.TrimStart != 30 || got.TrimEnd != 0 {
		t.Fatalf("trim %v %v", got.TrimStart, got.TrimEnd)
	}
	_, err = a.UpdateMedia(ctx, s.branchID, m.ID+1000000, app.MediaInput{TrimEnd: f64(0)})
	wantCode(t, err, "NOT_FOUND")

	f, err := a.OpenMedia(ctx, m.URL[len("/api/v1/media/"):])
	noErr(t, err)
	if n, err := f.Read(nil); n != 0 || err != nil {
		t.Fatalf("an empty read: %d %v", n, err)
	}
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	if n, err := f.Read([]byte{}); n != 0 || err != nil {
		t.Fatalf("an empty read at the end: %d %v", n, err)
	}
	if n, err := f.Read(make([]byte, 4)); n != 0 || err != io.EOF {
		t.Fatalf("a read at the end: %d %v", n, err)
	}
	if _, err := f.Seek(0, 7); err == nil {
		t.Fatal("a seek from nowhere was taken")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	all, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(all, video) {
		t.Fatalf("read back %d bytes: %v", len(all), err)
	}
}

func pgCode(err error) (string, string) {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code, pe.ConstraintName
	}
	return "", ""
}

// M2-3: nothing is booked over a booking that staff forced in; forced ones
// may lie over each other.
func TestReviewB12NothingOverForced(t *testing.T) {
	s := newSvcShop(t)
	ctx := context.Background()
	a := testApp
	who := s.person(t, "强行", "", "f")
	busy := func(kind string, forced bool, from, to int) error {
		_, err := a.DB.Exec(ctx, `INSERT INTO service_busy (branch_id, staff_id, during, kind, forced)
			VALUES ($1, $2, tstzrange(date_trunc('hour', now()) + make_interval(hours => 48 + $3), date_trunc('hour', now()) + make_interval(hours => 48 + $4)), $5, $6)`,
			s.branchID, who, from, to, kind, forced)
		return err
	}
	noErr(t, busy("lock", true, 0, 2))
	noErr(t, busy("lock", true, 1, 3)) // forced over forced
	err := busy("lock", false, 1, 2)
	if code, name := pgCode(err); code != "23P01" || name != "service_busy_staff" {
		t.Fatalf("a booking over a forced one: %v", err)
	}
	noErr(t, busy("lock", false, 4, 5))
	// a forced one moved over it is still allowed; the plain one moved over a forced one is not
	_, err = a.DB.Exec(ctx, `UPDATE service_busy SET during = tstzrange(lower(during) - interval '3 hours', upper(during) - interval '3 hours')
		WHERE branch_id=$1 AND NOT forced`, s.branchID)
	if code, _ := pgCode(err); code != "23P01" {
		t.Fatalf("moved over a forced one: %v", err)
	}
}

// M2-8: changing what a job's public page shows marks the page changed.
func TestReviewB12JobPageChanged(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO hire_posts (branch_id, category, title, kind, headcount, pay_min, pay_max, pay_unit, currency,
			perks, permit, body, lang, status, expires_at, published_at)
		VALUES ($1, 'waiter', '周末帮工', 'gig', 2, 70000, 85000, 'day', 'PHP', '{meals}', 'have', '周末中午帮忙', 'zh',
			'published', now() + interval '30 days', now()) RETURNING id`, s.branchID).Scan(&id))
	for _, change := range []string{
		`gig_dates = '["2027-01-09","2027-01-10"]'::jsonb`, `gig_hours = 6`, `live_in = NOT live_in`, `place_area = 'Binondo'`,
	} {
		_, err := a.DB.Exec(ctx, `UPDATE hire_posts SET seo_at = '2001-01-01' WHERE id=$1`, id)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET `+change+` WHERE id=$1`, id)
		noErr(t, err)
		var at time.Time
		noErr(t, a.DB.QueryRow(ctx, `SELECT seo_at FROM hire_posts WHERE id=$1`, id).Scan(&at))
		if at.Year() < 2020 {
			t.Errorf("%s: the page is not marked changed", change)
		}
	}
	// a store's service changed the same way
	item := s.chicken
	for _, change := range []string{`online_bookable = NOT online_bookable`, `price_from = NOT price_from`, `dur_do = coalesce(dur_do, 0) + 5`} {
		_, err := a.DB.Exec(ctx, `DELETE FROM seo_page_changes WHERE branch_id=$1`, s.branchID)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE menu_items SET `+change+` WHERE id=$1`, item)
		noErr(t, err)
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM seo_page_changes WHERE branch_id=$1`, s.branchID).Scan(&n))
		if n != 1 {
			t.Errorf("%s: the store's pages are not marked changed", change)
		}
	}
}

// M3-2: a store's code is no other merchant's chain brand's, also when the
// store's main brand is an outlet of its own chain brand.
func TestReviewB12StoreCodeNotAnotherChains(t *testing.T) {
	ctx := context.Background()
	a := testApp
	s1, s2 := newStore(t, false), newStore(t, false)
	code := func() string { return strings.ToUpper(fmt.Sprintf("Q%X", time.Now().UnixNano()%0xFFFFFF)) }
	chain := func(branchID int64, c string) int64 {
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chain_brands (merchant_id, name, code, slug) VALUES ($1, $2, $2, lower($2)) RETURNING id`,
			merchantOfBranch(t, branchID), c).Scan(&id))
		return id
	}
	theirs := code()
	chain(s1.branchID, theirs)
	time.Sleep(time.Millisecond)
	own := code()
	ownID := chain(s2.branchID, own)
	_, err := a.DB.Exec(ctx, `UPDATE brands SET chain_brand_id=$2, code=$3 WHERE branch_id=$1 AND is_main`, s2.branchID, ownID, own)
	noErr(t, err)
	_, err = a.SaveOrderNumbering(ctx, s2.branchID, app.OrderNumbering{StoreCode: theirs, DayResetTime: "04:00"})
	wantCode(t, err, "STORE_CODE_TAKEN")
	// its own chain brand's code it may keep
	_, err = a.SaveOrderNumbering(ctx, s2.branchID, app.OrderNumbering{StoreCode: own, DayResetTime: "04:00"})
	noErr(t, err)
}
