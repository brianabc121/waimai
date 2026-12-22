package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif" // the size of an uploaded GIF
	_ "image/png" // and of a PNG
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// The files of training manuals (docs/TRAINING_DESIGN.md §12): pictures are
// kept as they come, a video is turned into a 720p MP4 and a PDF into one
// picture a page by jobs of their own lane (one at a time), and everything is
// private: read through this server, by those who may read the manual.

// Limits of the files (§12.1, Q4).
const (
	TrainingImageMax = 10 << 20
	// TrainingQuotaDefault is a merchant's space with an object store, and
	// trainingQuotaDB its space while files are kept in the database (§12.3),
	// where one video is at most trainingVideoDBMax.
	TrainingQuotaDefault = 10 << 30
	trainingQuotaDB      = 1 << 30
	trainingVideoDBMax   = 50 << 20
	// a file sent through this server (no object store, or the store cannot
	// be reached from the browser) is at most this large
	TrainingProxyMax = 50 << 20
	// the address of a video is good for 2 hours: a player asks for piece
	// after piece of it, and 5 minutes would cut it off (§12.2)
	trainingVideoReadTTL = 2 * time.Hour
)

// TrainingUsage is the space a merchant's manuals take and may take (§12.4).
type TrainingUsage struct {
	Used  int64 `json:"used"`
	Quota int64 `json:"quota"`
	// DB: the files are kept in the database (no object store), with the
	// smaller limits of §12.3
	DB bool `json:"db"`
}

func (a *App) trainingUsage(ctx context.Context, q Querier, merchant int64) (TrainingUsage, error) {
	u := TrainingUsage{DB: a.uploadStore() == nil}
	var quota *int64
	if err := q.QueryRow(ctx, `SELECT coalesce((SELECT sum(size + src_size) FROM training_files WHERE merchant_id=$1), 0)::bigint,
			(SELECT training_quota_bytes FROM merchants WHERE id=$1)`, merchant).Scan(&u.Used, &quota); err != nil {
		return u, err
	}
	switch {
	case quota != nil:
		u.Quota = *quota
	case u.DB:
		u.Quota = trainingQuotaDB
	default:
		u.Quota = TrainingQuotaDefault
	}
	return u, nil
}

var errTrainingFull = Err(http.StatusRequestEntityTooLarge, "TRAINING_FULL", "the space for training videos and documents is full")

// trainingFileInfos describes files of a merchant, with the still of each video.
func (a *App) trainingFileInfos(ctx context.Context, q Querier, merchant int64, ids []int64) (map[int64]TrainingFileInfo, error) {
	out := map[int64]TrainingFileInfo{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT f.id, f.kind, f.state, f.error, f.name, f.size + f.src_size, coalesce(f.seconds, 0), coalesce(f.width, 0),
			coalesce(f.height, 0), coalesce(f.pages, 0), coalesce(f.page_no, 0),
			(SELECT p.id FROM training_files p WHERE p.parent_id = f.id AND p.kind = 'poster' ORDER BY p.id DESC LIMIT 1)
		FROM training_files f WHERE f.merchant_id=$1 AND f.id = ANY($2)`, merchant, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f TrainingFileInfo
		if err := rows.Scan(&f.ID, &f.Kind, &f.State, &f.Error, &f.Name, &f.Size, &f.Seconds, &f.Width, &f.Height, &f.Pages,
			&f.PageNo, &f.Poster); err != nil {
			return nil, err
		}
		out[f.ID] = f
	}
	return out, rows.Err()
}

// TrainingUpload is what an upload made: the file, and the manual when it
// changed (a PDF is a step that becomes its pages).
type TrainingUpload struct {
	File   TrainingFileInfo `json:"file"`
	Manual *TrainingManual  `json:"manual,omitempty"`
}

// trainingUploadKinds are the kinds of upload (uploads.go) of each kind of file.
var trainingUploadKinds = map[string]string{"image": "training_image", "video": "training_video", "pdf": "training_doc"}

// UploadTrainingFile takes a picture, a video or a PDF for a manual (§5.1,
// §5.4, §12). A picture is ready at once; a video and a PDF are turned by a
// job. A PDF is put in the draft as one step after the step after (0: at the
// end), which becomes one step a page when it is turned.
func (a *App) UploadTrainingFile(ctx context.Context, u *User, branchID, manualID int64, kind, name string, after int64, up Upload) (*TrainingUpload, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	m, err := a.manualFor(ctx, a.DB, s, manualID, false)
	if err != nil {
		return nil, err
	}
	if !m.Editable {
		return nil, errForbiddenTraining
	}
	if m.DeletedAt != nil {
		return nil, ErrInvalidState("the manual is in the trash")
	}
	id, err := a.saveTrainingUpload(ctx, u, s, branchID, manualID, kind, name, after, up)
	if err != nil {
		return nil, err
	}
	files, err := a.trainingFileInfos(ctx, a.DB, s.merchant, []int64{id})
	if err != nil {
		return nil, err
	}
	out := &TrainingUpload{File: files[id]}
	if kind == "pdf" {
		if out.Manual, err = a.TrainingManual(ctx, u, branchID, manualID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// saveTrainingUpload keeps an uploaded file of the merchant's: a picture at
// once, a video or a PDF of a manual for its job to turn (manualID is 0 for
// a picture of the question bank).
func (a *App) saveTrainingUpload(ctx context.Context, u *User, s *trainingScope, branchID, manualID int64, kind, name string, after int64, up Upload) (int64, error) {
	upKind, ok := trainingUploadKinds[kind]
	if !ok || (manualID == 0 && kind != "image") {
		return 0, ErrValidation("a manual takes pictures, videos and PDF files")
	}
	name = firstRunes(strings.TrimSpace(strings.ToValidUTF8(name, "")), 120)
	usage, err := a.trainingUsage(ctx, a.DB, s.merchant)
	if err != nil {
		return 0, err
	}
	// what the file is: its first bytes, or what the ticket was for
	var mime string
	var size int64
	if up.Token != "" {
		row, err := a.uploadOf(ctx, up.By, up.Token)
		if err != nil {
			return 0, err
		}
		if row.kind != upKind {
			return 0, ErrNotFound
		}
		mime, size = row.mime, row.size
	} else {
		_, mime = sniffMedia(up.Data)
		if bytes.HasPrefix(up.Data, []byte("%PDF-")) {
			mime = "application/pdf"
		}
		size = int64(len(up.Data))
		if !uploadKinds[upKind].allows(mime) {
			return 0, Err(http.StatusUnsupportedMediaType, "UNSUPPORTED_FILE", trainingKindHint[kind])
		}
	}
	if size > uploadKinds[upKind].maxOf(mime) || (kind == "video" && usage.DB && size > trainingVideoDBMax) {
		return 0, Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "the file is too large")
	}
	if usage.Used+size > usage.Quota {
		return 0, errTrainingFull
	}
	fileKind := kind
	var w, h *int
	// the size of a JPEG, PNG or GIF picture (a WebP one is taken as it is)
	if kind == "image" && up.Data != nil && mime != "image/webp" {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(up.Data))
		if err != nil {
			return 0, ErrValidation("the picture cannot be read")
		}
		if cfg.Width > 8000 || cfg.Height > 8000 {
			return 0, ErrValidation("the picture is larger than 8000 pixels")
		}
		w, h = &cfg.Width, &cfg.Height
	}
	if kind == "image" && mime == "image/gif" {
		fileKind = "gif"
	}
	p, err := a.place(ctx, upKind, branchID, up, mime)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if kind == "image" {
			return tx.QueryRow(ctx, `INSERT INTO training_files (merchant_id, branch_id, kind, name, mime, size, data, object, width, height, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
				s.merchant, branchID, fileKind, name, mime, p.Size, p.Data, p.Object, w, h, u.ID).Scan(&id)
		}
		// a video and a PDF wait for their job, as they came
		if err := tx.QueryRow(ctx, `INSERT INTO training_files (merchant_id, branch_id, kind, name, mime, src_mime, src_size, src_data, src_object,
				state, created_by) VALUES ($1,$2,$3,$4,$5,$5,$6,$7,$8,'processing',$9) RETURNING id`,
			s.merchant, branchID, fileKind, name, mime, p.Size, p.Data, p.Object, u.ID).Scan(&id); err != nil {
			return err
		}
		job := "training_video"
		if kind == "pdf" {
			job = "training_pdf"
			if err := insertPDFStep(ctx, tx, manualID, id, after); err != nil {
				return err
			}
		}
		return enqueue(ctx, tx, job, trainingFileJob{File: id, Manual: manualID})
	})
	if err != nil {
		return 0, err
	}
	return id, err
}

var trainingKindHint = map[string]string{
	"image": "a picture is a JPG, PNG, WebP or GIF file",
	"video": "a video is an MP4, MOV or WebM file",
	"pdf":   "a document is a PDF file: save Word, PowerPoint and Excel files as PDF first",
}

// insertPDFStep puts a step showing a PDF being turned into the draft, after
// the step after (at the end for 0).
func insertPDFStep(ctx context.Context, tx pgx.Tx, manualID, fileID, after int64) error {
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT draft FROM training_manuals WHERE id=$1 FOR UPDATE`, manualID).Scan(&raw); err != nil {
		return err
	}
	var doc trainingDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	var sid int64
	if err := tx.QueryRow(ctx, `SELECT nextval('training_step_ids')`).Scan(&sid); err != nil {
		return err
	}
	st := TrainingStep{ID: sid, Media: &TrainingMedia{File: fileID, Kind: "pdf"}}
	at := len(doc.Steps)
	for i, x := range doc.Steps {
		if x.ID == after {
			at = i + 1
		}
	}
	// a step with nothing in it yet (the first page of a new manual) gives its place
	if at > 0 && at <= len(doc.Steps) && emptyStep(doc.Steps[at-1]) {
		doc.Steps[at-1] = st
	} else {
		doc.Steps = append(doc.Steps[:at], append([]TrainingStep{st}, doc.Steps[at:]...)...)
	}
	if len(doc.Steps) > trainingMaxSteps {
		return ErrValidation("a manual has at most 300 steps")
	}
	b, _ := json.Marshal(doc)
	_, err := tx.Exec(ctx, `UPDATE training_manuals SET draft=$2, draft_changed = (version > 0), updated_at=clock_timestamp() WHERE id=$1`, manualID, b)
	return err
}

func emptyStep(st TrainingStep) bool {
	return st.Title == "" && st.Body == "" && len(st.Points) == 0 && st.Timer == 0 && st.Media == nil && st.Table == nil
}

type trainingFileJob struct {
	File   int64 `json:"file"`
	Manual int64 `json:"manual"`
}

// trainingJobs are the lane of the training files: a video takes minutes,
// and nothing else should wait behind it (§12.4).
var trainingJobs = []string{"training_video", "training_pdf"}

// trainingSource opens the original of a video or a PDF.
func (a *App) trainingSource(ctx context.Context, data []byte, object *string) (io.ReadCloser, error) {
	// one being moved to the object store has both (storage_move.go)
	if object == nil || (data != nil && a.readMovedFromDB(ctx)) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	store := a.objects()
	if store == nil {
		return nil, fmt.Errorf("training file %s: the object store is not set up", *object)
	}
	var bucket, key string
	if err := a.DB.QueryRow(ctx, `SELECT bucket, key FROM uploads WHERE token=$1 AND state='ready'`, *object).Scan(&bucket, &key); err != nil {
		return nil, wrap("training source", err)
	}
	r, err := store.Open(ctx, storage.Bucket(bucket), key)
	return r, wrap("open training source", err)
}

// errTrainingReupload: the job of a training file can't be run again, the
// file is gone or its original is: the editor uploads it again.
var errTrainingReupload = Err(http.StatusConflict, "TRAINING_REUPLOAD", "the file or its original is gone: upload it again in the manual")

// trainingSrcThereSQL: the original of the training file f is still there.
const trainingSrcThereSQL = `(f.src_data IS NOT NULL OR EXISTS (SELECT 1 FROM uploads u WHERE u.token = f.src_object AND u.state='ready'))`

// retryTrainingFile puts the training file of a job run again back to
// processing: on the job's last try it was marked failed ("upload it
// again"), and the job would find nothing to do (codex review 08d6ec0 M18).
// It answers false when the file or its original is gone.
func retryTrainingFile(ctx context.Context, tx pgx.Tx, jobID int64) (bool, error) {
	var state string
	var there bool
	err := tx.QueryRow(ctx, `SELECT f.state, `+trainingSrcThereSQL+` FROM jobs j JOIN training_files f ON f.id = (j.payload->>'file')::bigint
		WHERE j.id=$1 FOR UPDATE OF f`, jobID).Scan(&state, &there)
	switch {
	case isNoRows(err):
		return false, nil
	case err != nil:
		return false, err
	case state == "ready" || state == "processing":
		return true, nil
	case !there:
		return false, nil
	}
	_, err = tx.Exec(ctx, `UPDATE training_files SET state='processing', error='' WHERE id = (SELECT (payload->>'file')::bigint FROM jobs WHERE id=$1)`, jobID)
	return err == nil, err
}

// failTrainingFile says why a file could not be used, for the editor.
func (a *App) failTrainingFile(ctx context.Context, id int64, msg string) error {
	_, err := a.DB.Exec(ctx, `UPDATE training_files SET state='failed', error=$2 WHERE id=$1 AND state='processing'`, id, firstRunes(msg, 300))
	return err
}

// trainingJobError ends a job: a problem with the file is told to the editor
// and not tried again; anything else is, until the last try.
func (a *App) trainingJobError(ctx context.Context, id int64, err error) error {
	if e := media.AsError(err); e != nil {
		return a.failTrainingFile(ctx, id, e.Msg)
	}
	if lastJobTry(ctx) {
		_ = a.failTrainingFile(context.WithoutCancel(ctx), id, "the file could not be processed, upload it again")
	}
	return err
}

// keepTrainingOutput keeps a file the server made: in the object store when
// there is one, else in the database (data).
func (a *App) keepTrainingOutput(ctx context.Context, branchID int64, mime string, r io.Reader, size int64) (data []byte, object *string, err error) {
	store := a.uploadStore()
	if store == nil {
		data, err = io.ReadAll(io.LimitReader(r, size+1))
		return data, nil, err
	}
	k := uploadKinds["training_out"]
	token := newUploadToken()
	key := objectKey("training_out", k, token, mime)
	var id int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO uploads (token, kind, bucket, key, mime, size, branch_id, actor_type, direct, state)
		VALUES ($1,'training_out',$2,$3,$4,$5,$6,'system',false,'pending') RETURNING id`,
		token, string(k.bucket), key, mime, size, branchID).Scan(&id); err != nil {
		return nil, nil, err
	}
	if err := store.PutReader(ctx, k.bucket, key, mime, "", r, size); err != nil {
		return nil, nil, wrap("store training file", err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE uploads SET state='ready', confirmed_at=now() WHERE id=$1`, id); err != nil {
		return nil, nil, err
	}
	return nil, &token, nil
}

type trainingSrc struct {
	merchant, branch int64
	data             []byte
	object           *string
}

func (a *App) trainingSrc(ctx context.Context, id int64, kind string) (*trainingSrc, error) {
	var s trainingSrc
	err := a.DB.QueryRow(ctx, `SELECT merchant_id, branch_id, src_data, src_object FROM training_files
		WHERE id=$1 AND kind=$2 AND state='processing'`, id, kind).Scan(&s.merchant, &s.branch, &s.data, &s.object)
	if isNoRows(err) {
		return nil, nil // deleted, or done already
	}
	return &s, err
}

// runTrainingVideo turns an uploaded video into a 720p MP4 with a still.
func (a *App) runTrainingVideo(ctx context.Context, p trainingFileJob) error {
	src, err := a.trainingSrc(ctx, p.File, "video")
	if err != nil || src == nil {
		return err
	}
	in, err := a.trainingSource(ctx, src.data, src.object)
	if err != nil {
		return a.trainingJobError(ctx, p.File, err)
	}
	v, err := a.media.Video(ctx, in, media.TrainingVideoMaxSec)
	in.Close()
	if err != nil {
		return a.trainingJobError(ctx, p.File, err)
	}
	defer v.Done()
	data, object, err := a.keepTrainingOutput(ctx, src.branch, "video/mp4", v.File, v.Size)
	if err != nil {
		return a.trainingJobError(ctx, p.File, err)
	}
	pdata, pobject, err := a.keepTrainingOutput(ctx, src.branch, jpegOnly, bytes.NewReader(v.Poster), int64(len(v.Poster)))
	if err != nil {
		return a.trainingJobError(ctx, p.File, err)
	}
	pw, ph := 0, 0
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(v.Poster)); err == nil {
		pw, ph = cfg.Width, cfg.Height
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE training_files SET state='ready', mime='video/mp4', size=$2, data=$3, object=$4, seconds=$5,
				width=$6, height=$7, src_data=NULL, src_object=NULL, src_size=0, error=''
			WHERE id=$1 AND state='processing'`, p.File, v.Size, data, object, v.Seconds, v.Width, v.Height)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO training_files (merchant_id, branch_id, kind, mime, size, data, object, width, height, parent_id)
			VALUES ($1,$2,'poster',$3,$4,$5,$6,$7,$8,$9)`, src.merchant, src.branch, jpegOnly, len(v.Poster), pdata, pobject, pw, ph, p.File)
		return err
	})
}

// runTrainingPDF draws each page of an uploaded PDF, and puts the pages in
// the draft where the PDF's step is: one step a page (§5.4).
func (a *App) runTrainingPDF(ctx context.Context, p trainingFileJob) error {
	src, err := a.trainingSrc(ctx, p.File, "pdf")
	if err != nil || src == nil {
		return err
	}
	in, err := a.trainingSource(ctx, src.data, src.object)
	if err != nil {
		return a.trainingJobError(ctx, p.File, err)
	}
	pages, err := a.media.PDF(ctx, in, media.TrainingPDFMaxPages)
	in.Close()
	if err != nil {
		return a.trainingJobError(ctx, p.File, err)
	}
	defer pages.Done()
	type page struct {
		data   []byte
		object *string
		size   int64
		w, h   int
	}
	var kept []page
	for _, f := range pages.Files {
		b, err := os.ReadFile(f)
		if err != nil {
			return a.trainingJobError(ctx, p.File, err)
		}
		pg := page{size: int64(len(b))}
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); err == nil {
			pg.w, pg.h = cfg.Width, cfg.Height
		}
		if pg.data, pg.object, err = a.keepTrainingOutput(ctx, src.branch, jpegOnly, bytes.NewReader(b), pg.size); err != nil {
			return a.trainingJobError(ctx, p.File, err)
		}
		kept = append(kept, pg)
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// the PDF itself is kept as it came (the owner may download it)
		tag, err := tx.Exec(ctx, `UPDATE training_files SET state='ready', mime='application/pdf', size=src_size, data=src_data,
				object=src_object, src_data=NULL, src_object=NULL, src_size=0, pages=$2, error='' WHERE id=$1 AND state='processing'`,
			p.File, pages.Count)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		ids := make([]int64, len(kept))
		for i, pg := range kept {
			if err := tx.QueryRow(ctx, `INSERT INTO training_files (merchant_id, branch_id, kind, mime, size, data, object, width, height,
					parent_id, page_no) VALUES ($1,$2,'page',$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
				src.merchant, src.branch, jpegOnly, pg.size, pg.data, pg.object, pg.w, pg.h, p.File, i+1).Scan(&ids[i]); err != nil {
				return err
			}
		}
		return expandPDFStep(ctx, tx, p.Manual, p.File, ids)
	})
}

// expandPDFStep puts a step a page where the PDF's step is in the draft. A
// step taken out meanwhile is not put back.
func expandPDFStep(ctx context.Context, tx pgx.Tx, manualID, fileID int64, pages []int64) error {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT draft FROM training_manuals WHERE id=$1 FOR UPDATE`, manualID).Scan(&raw)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc trainingDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	// the pages that fit: the steps already written are never the ones
	// cut, the PDF's last pages are (review 5b80f72 B17b-2)
	room := trainingMaxSteps - len(doc.Steps) + 1
	if room < 1 {
		room = 1
	}
	if len(pages) > room {
		pages = pages[:room]
	}
	out := make([]TrainingStep, 0, len(doc.Steps)+len(pages))
	found := false
	for _, st := range doc.Steps {
		if st.Media == nil || st.Media.Kind != "pdf" || st.Media.File != fileID {
			out = append(out, st)
			continue
		}
		if found {
			// the same PDF twice: its pages once. What was written on
			// this step stays, as a step without the file (review 21f1e0c
			// B17a…B22a-13: the step went with its words)
			if st.Title != "" || st.Body != "" || len(st.Points) > 0 || st.Timer != 0 || st.Table != nil {
				st.Media = nil
				out = append(out, st)
			}
			continue
		}
		found = true
		for i, id := range pages {
			ps := TrainingStep{Media: &TrainingMedia{File: id, Kind: "page"}}
			if i == 0 {
				// the first page keeps the step and what was written on it,
				// its table too (review 5b80f72 B17b-1)
				ps.ID, ps.Title, ps.Body, ps.Points, ps.Timer, ps.Table = st.ID, st.Title, st.Body, st.Points, st.Timer, st.Table
			} else if err := tx.QueryRow(ctx, `SELECT nextval('training_step_ids')`).Scan(&ps.ID); err != nil {
				return err
			}
			out = append(out, ps)
		}
	}
	if !found {
		return nil
	}
	// the rest of the draft as it is: its quiz, the trainer's check
	// (review 5b80f72 B17b-1)
	doc.Steps = out
	b, _ := json.Marshal(doc)
	_, err = tx.Exec(ctx, `UPDATE training_manuals SET draft=$2, draft_changed = (version > 0), updated_at=clock_timestamp() WHERE id=$1`, manualID, b)
	return err
}

// ---- reading a file ----

// TrainingFileOut is a file on its way to a reader: its bytes and type, or
// the address to read it from.
type TrainingFileOut struct {
	File
	Mime    string
	Name    string
	ModTime time.Time
}

// TrainingFile answers a file to someone who may see it: who manages manuals
// in a store of the merchant, or who may read a published manual showing it
// (training_read.go). poster asks for a video's still; original for the PDF
// a manual was made from (those who manage only).
func (a *App) TrainingFile(ctx context.Context, u *User, id int64, poster bool) (*TrainingFileOut, error) {
	var merchant int64
	var kind string
	var parent *int64
	err := a.DB.QueryRow(ctx, `SELECT merchant_id, kind, parent_id FROM training_files WHERE id=$1`, id).Scan(&merchant, &kind, &parent)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	shown := id // what a step shows: the file, or the one it belongs to
	if parent != nil {
		shown = *parent
	}
	ok, err := a.mayReadTrainingFile(ctx, u, merchant, id, shown, kind)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	target := id
	if poster {
		if err := a.DB.QueryRow(ctx, `SELECT id FROM training_files WHERE parent_id=$1 AND kind='poster' ORDER BY id DESC LIMIT 1`, id).Scan(&target); err != nil {
			if isNoRows(err) {
				return nil, ErrNotFound
			}
			return nil, err
		}
	}
	out := &TrainingFileOut{}
	var data []byte
	var object *string
	var state string
	if err := a.DB.QueryRow(ctx, `SELECT data, object, mime, name, created_at, state FROM training_files WHERE id=$1`, target).
		Scan(&data, &object, &out.Mime, &out.Name, &out.ModTime, &state); err != nil {
		return nil, err
	}
	if state != "ready" {
		return nil, Err(http.StatusConflict, "TRAINING_PROCESSING", "the file is still being processed")
	}
	// one being moved to the object store has both (storage_move.go)
	if object == nil || (data != nil && a.readMovedFromDB(ctx)) {
		out.Data = data
		return out, nil
	}
	store := a.objects()
	if store == nil {
		return nil, ErrNotFound
	}
	var bucket, key string
	if err := a.DB.QueryRow(ctx, `SELECT bucket, key FROM uploads WHERE token=$1 AND state='ready'`, *object).Scan(&bucket, &key); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	ttl := privateReadTTL
	if strings.HasPrefix(out.Mime, "video/") {
		ttl = trainingVideoReadTTL
	}
	url, err := store.PresignGet(ctx, storage.Bucket(bucket), key, ttl)
	out.URL = url
	return out, wrap("presign training file", err)
}

// mayReadTrainingFile: someone who manages manuals in a store of the
// merchant reads any of its files; anyone else what a published manual they
// may read shows, and never the original of a PDF.
func (a *App) mayReadTrainingFile(ctx context.Context, u *User, merchant, id, shown int64, kind string) (bool, error) {
	var manages bool
	for _, r := range u.Roles {
		if u.Can(r.BranchID, PermTrainingManage) {
			var m int64
			if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, r.BranchID).Scan(&m); err != nil {
				return false, err
			}
			manages = manages || m == merchant
		}
	}
	if manages {
		return true, nil
	}
	if kind == "pdf" {
		return false, nil // the original document is the owner's and the managers'
	}
	ids, err := a.readableManuals(ctx, u, []int64{})
	if err != nil {
		return false, err
	}
	// a step's or a quiz question's of a manual they read, a picture of a
	// question of the bank they practise (docs/TRAINING_EXAM_DESIGN.md §6),
	// or of a question an exam asked them (§7.4)
	var ok bool
	err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM training_manuals m, jsonb_array_elements(m.published->'steps') st
			WHERE m.id = ANY($1) AND ((st->'media'->>'file')::bigint IN ($2, $3) OR (st->'media'->>'wrong')::bigint = $2))
		OR EXISTS (SELECT 1 FROM training_manuals m, jsonb_array_elements(coalesce(m.published->'quiz'->'questions', '[]'::jsonb)) q
			WHERE m.id = ANY($1) AND (q->>'picture')::bigint = $2)
		OR EXISTS (SELECT 1 FROM training_bank_questions b WHERE b.picture = $2 AND b.deleted_at IS NULL AND b.status = 'live'
			AND NOT b.exam_only AND (b.manual_id = ANY($1) OR (b.manual_id IS NULL AND EXISTS (SELECT 1 FROM user_branch_roles r
				JOIN branches br ON br.id = r.branch_id WHERE r.user_id = $4 AND br.merchant_id = b.merchant_id AND br.deleted_at IS NULL))))
		-- a picture of a question an exam asked them (the second batch)
		OR EXISTS (SELECT 1 FROM training_exam_tries x, jsonb_array_elements(x.paper) q
			WHERE x.user_id = $4 AND (q->>'picture')::bigint = $2)`,
		ids, id, shown, u.ID).Scan(&ok)
	return ok, err
}
