package app_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Training manuals, the first batch (docs/TRAINING_DESIGN.md §16.5).

type trainingStore struct {
	*store
	owner, cook, packer, cashier, manager *app.User
	station                               int64
}

func login(t *testing.T, username string) *app.User {
	t.Helper()
	_, u, err := testApp.Login(context.Background(), username, "password1")
	noErr(t, err)
	return u
}

func newTrainingStore(t *testing.T) *trainingStore {
	t.Helper()
	a := need(t)
	ctx := context.Background()
	ts := &trainingStore{store: newStore(t, true)}
	var err error
	ts.station, err = a.SaveStation(ctx, ts.branchID, 0, app.StationInput{Name: "炒锅", Active: true})
	noErr(t, err)
	mk := func(role string, posts ...app.PostInput) *app.User {
		name := uniq("u")
		_, err := a.CreateStaff(ctx, ts.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: role + "-" + name,
			Phone: "+639170001234", Role: role, Posts: posts})
		noErr(t, err)
		return login(t, name)
	}
	ts.owner = login(t, ts.ownerName)
	ts.cook = mk("staff", app.PostInput{Kind: "station", StationID: &ts.station})
	ts.packer = mk("staff", app.PostInput{Kind: "packing"})
	ts.cashier = mk("cashier")
	ts.manager = mk("manager")
	return ts
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, x%h, color.RGBA{200, 30, 30, 255})
	}
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, img, nil))
	return b.Bytes()
}

func manualIDs(sh *app.TrainingShelf) []int64 {
	out := []int64{}
	for _, m := range sh.Manuals {
		out = append(out, m.ID)
	}
	return out
}

func hasManual(t *testing.T, u *app.User, id int64) bool {
	t.Helper()
	sh, err := testApp.MyTraining(context.Background(), u, "zh")
	noErr(t, err)
	for _, m := range manualIDs(sh) {
		if m == id {
			return true
		}
	}
	return false
}

func TestTrainingManuals(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	bid := ts.branchID

	lib, err := a.TrainingLibrary(ctx, ts.owner, bid, false)
	noErr(t, err)
	if len(lib.Categories) != 7 || lib.Categories[0].Name != "入职必读" || !lib.Watermark || lib.Usage.Quota == 0 {
		t.Fatalf("a new library: %+v", lib)
	}

	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "炒饭做法", Start: "steps", CategoryID: &lib.Categories[3].ID})
	noErr(t, err)
	if m.Status != "draft" || len(m.Steps) != 1 || m.Steps[0].ID == 0 || !m.AllBranches || !m.Editable {
		t.Fatalf("a new manual: %+v", m)
	}
	// an order taker may not write manuals; nor a manager of another merchant
	if _, err := a.TrainingManual(ctx, ts.cashier, bid, m.ID); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("an order taker opened a manual: %v", err)
	}
	other := newTrainingStore(t)
	if _, err := a.TrainingManual(ctx, other.owner, other.branchID, m.ID); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("another merchant opened a manual: %v", err)
	}

	up, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "image", "成品.jpg", 0,
		app.Upload{Data: jpegBytes(t, 64, 48), By: app.UploadActor{Type: "staff", ID: ts.owner.ID}})
	noErr(t, err)
	if up.File.State != "ready" || up.File.Kind != "image" || up.File.Width != 64 {
		t.Fatalf("a picture: %+v", up.File)
	}
	if _, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "image", "x.docx", 0,
		app.Upload{Data: []byte("PK\x03\x04 a word file"), By: app.UploadActor{Type: "staff", ID: ts.owner.ID}}); err == nil {
		t.Fatal("a Word file was taken as a picture")
	}

	in := app.TrainingInput{Title: "炒饭做法", CategoryID: m.CategoryID, AllBranches: true, Rev: m.Rev,
		SeeAll: false, Rules: []app.TrainingRule{{Target: "post", Ref: "station:" + strconv.FormatInt(ts.station, 10)}},
		Steps: []app.TrainingStep{
			{ID: m.Steps[0].ID, Title: "备料", Body: "隔夜饭打散", Points: []string{"米饭要凉", " "}, Media: &app.TrainingMedia{File: up.File.ID, Kind: "image"}},
			{Title: "下锅", Timer: 90},
			{Title: "出锅", Points: []string{"装盘前尝味"}},
		}}
	m2, err := a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if len(m2.Steps) != 3 || m2.Steps[0].ID != m.Steps[0].ID || m2.Steps[1].ID == 0 || len(m2.Steps[0].Points) != 1 ||
		m2.Files[up.File.ID].Kind != "image" || len(m2.Rules) != 1 || m2.Rules[0].Name != "炒锅" {
		t.Fatalf("saved: %+v", m2)
	}
	// a save from an older copy is refused
	if _, err := a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in); err == nil || !strings.Contains(err.Error(), "TRAINING_CHANGED") {
		t.Fatalf("an old copy was saved: %v", err)
	}
	// a step cannot show another merchant's file
	bad := in
	bad.Rev = m2.Rev
	bad.Steps = []app.TrainingStep{{Title: "x", Media: &app.TrainingMedia{File: up.File.ID + 100000, Kind: "image"}}}
	if _, err := a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, bad); err == nil {
		t.Fatal("a step showed a file of no one")
	}

	if hasManual(t, ts.cook, m.ID) {
		t.Fatal("staff read a draft")
	}
	pub, err := a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if pub.Status != "published" || pub.Version != 1 || pub.DraftChanged {
		t.Fatalf("published: %+v", pub)
	}
	// who may read it: the station's cook, the owner and the manager (they
	// manage manuals); not the packer nor the order taker
	for name, c := range map[string]struct {
		u    *app.User
		want bool
	}{"cook": {ts.cook, true}, "packer": {ts.packer, false}, "cashier": {ts.cashier, false}, "manager": {ts.manager, true},
		"owner": {ts.owner, true}, "other merchant": {other.cook, false}} {
		if got := hasManual(t, c.u, m.ID); got != c.want {
			t.Fatalf("%s reads it: %v", name, got)
		}
	}
	if _, err := a.ReadTraining(ctx, ts.packer, m.ID, "zh"); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("the packer opened it: %v", err)
	}
	// the files go with the manual
	if _, err := a.TrainingFile(ctx, ts.cook, up.File.ID, false); err != nil {
		t.Fatalf("the cook reads its picture: %v", err)
	}
	if _, err := a.TrainingFile(ctx, ts.packer, up.File.ID, false); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("the packer read its picture: %v", err)
	}

	r, err := a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	if len(r.Steps) != 3 || r.Steps[1].Timer != 90 || !strings.HasPrefix(r.Watermark, ts.cook.DisplayName) || !strings.HasSuffix(r.Watermark, "1234") ||
		r.Progress != nil {
		t.Fatalf("read: %+v", r)
	}
	if _, err := a.TrainingDone(ctx, ts.cook, m.ID); err == nil || !strings.Contains(err.Error(), "TRAINING_NOT_READ") {
		t.Fatalf("learned without reading: %v", err)
	}
	for _, st := range r.Steps {
		_, err := a.NoteTraining(ctx, ts.cook, m.ID, app.TrainingNote{Step: st.ID, Seconds: 20})
		noErr(t, err)
	}
	p, err := a.TrainingDone(ctx, ts.cook, m.ID)
	noErr(t, err)
	if !p.Done || len(p.Seen) != 3 || p.Version != 1 {
		t.Fatalf("learned: %+v", p)
	}
	views, err := a.TrainingViews(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if len(views) != 1 || views[0].UserID != ts.cook.ID || views[0].Steps != 3 || views[0].Seconds != 60 {
		t.Fatalf("views: %+v", views)
	}
	if _, err := a.NoteTraining(ctx, ts.cook, m.ID, app.TrainingNote{Step: 999999999}); err == nil {
		t.Fatal("a step of no manual was noted")
	}

	// the draft is changed; staff read what was published until it is published again
	m3, err := a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	in.Rev = m3.Rev
	in.Steps = m3.Steps
	in.Steps[1].Title = "大火下锅"
	m3, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, in)
	noErr(t, err)
	if !m3.DraftChanged {
		t.Fatal("the draft does not say it changed")
	}
	r, err = a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	if r.Steps[1].Title != "下锅" || r.Version != 1 {
		t.Fatalf("staff read the draft: %q", r.Steps[1].Title)
	}
	m3, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	r, err = a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	if m3.Version != 2 || r.Steps[1].Title != "大火下锅" || r.Steps[1].ID != m2.Steps[1].ID {
		t.Fatalf("published again: v%d %q", m3.Version, r.Steps[1].Title)
	}

	// switched off, nobody reads it; deleted, it is in the trash; brought back, off
	if _, err := a.SetTrainingManualState(ctx, ts.owner, bid, m.ID, "delete"); err == nil {
		t.Fatal("a published manual was deleted")
	}
	off, err := a.SetTrainingManualState(ctx, ts.owner, bid, m.ID, "off")
	noErr(t, err)
	if off.Status != "off" || hasManual(t, ts.cook, m.ID) {
		t.Fatal("a manual switched off is still read")
	}
	if _, err := a.TrainingFile(ctx, ts.cook, up.File.ID, false); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("the picture of a manual switched off was read: %v", err)
	}
	_, err = a.SetTrainingManualState(ctx, ts.owner, bid, m.ID, "delete")
	noErr(t, err)
	trash, err := a.TrainingLibrary(ctx, ts.owner, bid, true)
	noErr(t, err)
	if len(trash.Manuals) != 1 || trash.Manuals[0].ID != m.ID {
		t.Fatalf("trash: %+v", trash.Manuals)
	}
	back, err := a.SetTrainingManualState(ctx, ts.owner, bid, m.ID, "restore")
	noErr(t, err)
	if back.Status != "off" || back.DeletedAt != nil {
		t.Fatalf("restored: %+v", back)
	}
	cp, err := a.CopyTrainingManual(ctx, ts.manager, bid, m.ID)
	noErr(t, err)
	if cp.Status != "draft" || len(cp.Steps) != 3 || cp.Steps[0].ID == m2.Steps[0].ID || cp.Steps[0].Media.File != up.File.ID {
		t.Fatalf("copy: %+v", cp)
	}
}

// A manual for some stores of a merchant: a manager of one store does not
// change a manual of two (§10).
func TestTrainingStores(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, ts.branchID).Scan(&merchant))
	var second int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO branches (merchant_id, slug, name) VALUES ($1, $2, 'B2') RETURNING id`, merchant, uniq("b")).Scan(&second))
	_, err := a.DB.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1, $2, 'owner')`, ts.owner.ID, second)
	noErr(t, err)
	owner := login(t, ts.ownerName)
	m, err := a.CreateTrainingManual(ctx, owner, ts.branchID, app.NewTrainingInput{Title: "店规", Start: "steps"})
	noErr(t, err)
	if !m.AllBranches {
		t.Fatal("the owner's manual is not for every store")
	}
	mm, err := a.CreateTrainingManual(ctx, ts.manager, ts.branchID, app.NewTrainingInput{Title: "经理的", Start: "steps"})
	noErr(t, err)
	if mm.AllBranches || len(mm.Branches) != 1 || mm.Branches[0] != ts.branchID {
		t.Fatalf("a manager's manual: %+v", mm)
	}
	got, err := a.TrainingManual(ctx, ts.manager, ts.branchID, m.ID)
	noErr(t, err)
	if got.Editable {
		t.Fatal("a manager of one store may change a manual of two")
	}
	in := app.TrainingInput{Title: "店规", AllBranches: true, SeeAll: true, Rev: got.Rev, Steps: got.Steps}
	if _, err := a.SaveTrainingManual(ctx, ts.manager, ts.branchID, m.ID, in); err == nil {
		t.Fatal("a manager of one store changed a manual of two")
	}
	if _, err := a.SaveTrainingManual(ctx, owner, ts.branchID, m.ID, in); err != nil {
		t.Fatal(err)
	}
}

// samplePDF is a PDF of n pages.
func samplePDF(n int) []byte {
	var b bytes.Buffer
	offsets := []int{}
	obj := func(s string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), s)
	}
	b.WriteString("%PDF-1.4\n")
	kids := []string{}
	for i := 0; i < n; i++ {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+2*i))
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i := 0; i < n; i++ {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> >> >>", 5+2*i))
		text := fmt.Sprintf("BT /F1 48 Tf 100 200 Td (%d) Tj ET", i+1)
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return b.Bytes()
}

// A PDF becomes a step a page, a video an MP4 of which 90% is watched (§5.4, Q9).
func TestTrainingDocAndVideo(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("poppler is not installed")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	ts := newTrainingStore(t)
	bid := ts.branchID
	by := app.UploadActor{Type: "staff", ID: ts.owner.ID}
	m, err := a.CreateTrainingManual(ctx, ts.owner, bid, app.NewTrainingInput{Title: "员工守则", Start: "doc"})
	noErr(t, err)
	up, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "pdf", "守则.pdf", 0, app.Upload{Data: samplePDF(3), By: by})
	noErr(t, err)
	if up.File.State != "processing" || up.Manual == nil || len(up.Manual.Steps) != 1 || up.Manual.Steps[0].Media.Kind != "pdf" {
		t.Fatalf("a PDF: %+v", up)
	}
	if _, err := a.PublishTrainingManual(ctx, ts.owner, bid, m.ID); err == nil || !strings.Contains(err.Error(), "TRAINING_PROCESSING") {
		t.Fatalf("published while the PDF was being turned: %v", err)
	}

	dir := t.TempDir()
	src := filepath.Join(dir, "in.mp4")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=640x360:rate=15", "-t", "6",
		"-c:v", "libx264", "-preset", "ultrafast", src).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot make the sample: %v %s", err, b)
	}
	video, err := os.ReadFile(src)
	noErr(t, err)
	vup, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "video", "示范.mp4", 0, app.Upload{Data: video, By: by})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))

	got, err := a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if len(got.Steps) != 3 {
		t.Fatalf("the PDF's pages: %d steps", len(got.Steps))
	}
	for i, st := range got.Steps {
		f := got.Files[st.Media.File]
		if st.Media.Kind != "page" || f.State != "ready" || f.PageNo != i+1 || f.Width == 0 {
			t.Fatalf("page %d: %+v %+v", i+1, st.Media, f)
		}
	}
	if got.Steps[0].ID != up.Manual.Steps[0].ID {
		t.Fatal("the PDF's step lost its id")
	}
	steps := append(got.Steps, app.TrainingStep{Title: "看示范", Media: &app.TrainingMedia{File: vup.File.ID, Kind: "video"}})
	got, err = a.SaveTrainingManual(ctx, ts.owner, bid, m.ID, app.TrainingInput{Title: got.Title, AllBranches: true, SeeAll: true,
		Rev: got.Rev, Steps: steps})
	noErr(t, err)
	vf := got.Files[vup.File.ID]
	if vf.State != "ready" || vf.Seconds != 6 || vf.Width != 640 || vf.Poster == nil {
		t.Fatalf("the video: %+v", vf)
	}
	_, err = a.PublishTrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)

	r, err := a.ReadTraining(ctx, ts.packer, m.ID, "zh")
	noErr(t, err)
	for _, st := range r.Steps[:3] {
		_, err := a.NoteTraining(ctx, ts.packer, m.ID, app.TrainingNote{Step: st.ID})
		noErr(t, err)
	}
	last := r.Steps[3]
	_, err = a.NoteTraining(ctx, ts.packer, m.ID, app.TrainingNote{Step: last.ID, Video: &app.TrainingWatched{File: vup.File.ID, From: 0, To: 3}})
	noErr(t, err)
	if _, err := a.TrainingDone(ctx, ts.packer, m.ID); err == nil || !strings.Contains(err.Error(), "TRAINING_VIDEO") {
		t.Fatalf("learned with half the video: %v", err)
	}
	p, err := a.NoteTraining(ctx, ts.packer, m.ID, app.TrainingNote{Step: last.ID, Video: &app.TrainingWatched{File: vup.File.ID, From: 2.5, To: 5.8}})
	noErr(t, err)
	if w := p.Watched[strconv.FormatInt(vup.File.ID, 10)]; len(w) != 1 || w[0][1] != 5.8 {
		t.Fatalf("watched: %v", p.Watched)
	}
	_, err = a.TrainingDone(ctx, ts.packer, m.ID)
	noErr(t, err)

	// the files: the video and its still, the pages to whoever reads; the
	// original PDF to those who manage only
	f, err := a.TrainingFile(ctx, ts.packer, vup.File.ID, false)
	noErr(t, err)
	if f.Mime != "video/mp4" || len(f.Data) < 1000 {
		t.Fatalf("the video read: %s %d", f.Mime, len(f.Data))
	}
	f, err = a.TrainingFile(ctx, ts.packer, vup.File.ID, true)
	noErr(t, err)
	if f.Mime != "image/jpeg" {
		t.Fatalf("the still: %s", f.Mime)
	}
	if _, err := a.TrainingFile(ctx, ts.packer, got.Steps[1].Media.File, false); err != nil {
		t.Fatalf("a page: %v", err)
	}
	if _, err := a.TrainingFile(ctx, ts.packer, up.File.ID, false); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("staff read the original PDF: %v", err)
	}
	f, err = a.TrainingFile(ctx, ts.owner, up.File.ID, false)
	noErr(t, err)
	if f.Mime != "application/pdf" || !bytes.HasPrefix(f.Data, []byte("%PDF-")) {
		t.Fatalf("the original PDF: %s", f.Mime)
	}
	lib, err := a.TrainingLibrary(ctx, ts.owner, bid, false)
	noErr(t, err)
	if lib.Usage.Used < int64(len(samplePDF(3))) || !lib.Usage.DB {
		t.Fatalf("usage: %+v", lib.Usage)
	}
	for _, it := range lib.Manuals {
		if it.ID == m.ID && (strings.Join(it.Kinds, ",") != "doc,video" || it.Done != 1 || it.Readers != 1) {
			t.Fatalf("in the library: %+v", it)
		}
	}

	// a file that is not what it says is told to the editor
	bad, err := a.UploadTrainingFile(ctx, ts.owner, bid, m.ID, "pdf", "坏.pdf", 0, app.Upload{Data: []byte("%PDF-1.4 broken"), By: by})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	got, err = a.TrainingManual(ctx, ts.owner, bid, m.ID)
	noErr(t, err)
	if f := got.Files[bad.File.ID]; f.State != "failed" || f.Error == "" {
		t.Fatalf("a broken PDF: %+v", f)
	}
}

// The words of a manual are translated with the store's, and read in the
// reader's language (§11).
func TestTrainingTranslated(t *testing.T) {
	need(t)
	ctx := context.Background()
	ts := newTrainingStore(t)
	a := app.New(testApp.DB, "test-secret")
	a.Translator = &markTranslator{}
	m, err := a.CreateTrainingManual(ctx, ts.owner, ts.branchID, app.NewTrainingInput{Title: "洗手", Start: "steps"})
	noErr(t, err)
	_, err = a.SaveTrainingManual(ctx, ts.owner, ts.branchID, m.ID, app.TrainingInput{Title: "洗手", AllBranches: true, SeeAll: true, Rev: m.Rev,
		Steps: []app.TrainingStep{{ID: m.Steps[0].ID, Title: "打湿", Body: "用温水", Points: []string{"二十秒"},
			// an ingredient table: its columns and ingredients too (second batch)
			Table: &app.TrainingTable{Cols: []string{"大杯"}, Rows: []app.TrainingRow{{Name: "洗手液", Qty: []string{"2 ml"}}}}}}})
	noErr(t, err)
	_, err = a.PublishTrainingManual(ctx, ts.owner, ts.branchID, m.ID)
	noErr(t, err)
	noErr(t, a.TranslateMenu(ctx, ts.branchID, false))
	r, err := a.ReadTraining(ctx, ts.cook, m.ID, "th")
	noErr(t, err)
	sid := strconv.FormatInt(r.Steps[0].ID, 10)
	if r.Tr["title"] != "th:洗手" || r.Tr[sid+".title"] != "th:打湿" || r.Tr[sid+".body"] != "th:用温水" || r.Tr[sid+".p0"] != "th:二十秒" ||
		r.Tr[sid+".c0"] != "th:大杯" || r.Tr[sid+".r0"] != "th:洗手液" {
		t.Fatalf("in Thai: %v", r.Tr)
	}
	sh, err := a.MyTraining(ctx, ts.cook, "th")
	noErr(t, err)
	for _, it := range sh.Manuals {
		if it.ID == m.ID && it.TitleTr != "th:洗手" {
			t.Fatalf("the shelf in Thai: %q", it.TitleTr)
		}
	}
	// the store's own language is read as written
	r, err = a.ReadTraining(ctx, ts.cook, m.ID, "zh")
	noErr(t, err)
	if len(r.Tr) != 0 {
		t.Fatalf("in Chinese: %v", r.Tr)
	}
}
