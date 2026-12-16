package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/storage"
)

// The "files and clean-up" part of the back office page of the object store
// (docs/OBJECT_STORAGE_DESIGN.md §8.2): what is kept, what the clean-up did,
// the trash, and what the weekly comparison of the buckets with the uploads
// table found.

type uploadRun struct {
	kind                                        string
	expired, trashed, deleted, orphans, missing int
}

// noteRun writes down what a clean-up did, when it did anything.
func (a *App) noteRun(ctx context.Context, r uploadRun) {
	if r.kind == "clean" && r.expired+r.trashed+r.deleted == 0 {
		return
	}
	_, _ = a.DB.Exec(ctx, `INSERT INTO upload_runs (kind, expired, trashed, deleted, orphans, missing) VALUES ($1,$2,$3,$4,$5,$6)`,
		r.kind, r.expired, r.trashed, r.deleted, r.orphans, r.missing)
}

// reconcileGrace: a file this young may be on its way in, a row this young
// may be waiting for its file.
const reconcileGrace = time.Hour

// storageTestPrefix is where "test connection" writes its file in the public bucket.
const storageTestPrefix = "selftest/"

// reconcileOrphansMax is how many files without a row one comparison notes.
var reconcileOrphansMax = 5000

// ReconcileResult is what a comparison found.
type ReconcileResult struct {
	Orphans int `json:"orphans"`
	Missing int `json:"missing"`
}

// ReconcileUploads compares the two buckets with the uploads table: files
// that no row knows, and rows whose file is gone. Nothing is deleted; what
// is found is listed for an administrator to look at.
func (a *App) ReconcileUploads(ctx context.Context) (*ReconcileResult, error) {
	store := a.objects()
	if store == nil {
		return nil, ErrNotFound
	}
	// every place a file may rightly be at
	known := map[string]int64{} // "bucket/key" -> id of the row, when the file should be there
	rows, err := a.DB.Query(ctx, `SELECT id, bucket, key, state, created_at, orig_left FROM uploads WHERE state IN ('pending','ready','trashed')`)
	if err != nil {
		return nil, err
	}
	type want struct {
		bucket, key string
	}
	wanted := map[int64]want{}
	for rows.Next() {
		var id int64
		var bucket, key, state string
		var at time.Time
		var left bool
		if err := rows.Scan(&id, &bucket, &key, &state, &at, &left); err != nil {
			rows.Close()
			return nil, err
		}
		switch state {
		case "trashed":
			known["private/"+storage.TrashPrefix+bucket+"/"+key] = id
			if left {
				// its original, which the clean-up deletes again each day
				known[bucket+"/"+key] = id
			}
		default:
			known[bucket+"/"+key] = id
			if state == "ready" && time.Since(at) > reconcileGrace {
				wanted[id] = want{bucket, key}
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the database's clock, which stamps what is found: the server's may
	// be ahead and take this run's findings away (review 5b80f72 B29-7)
	var started time.Time
	if err := a.DB.QueryRow(ctx, `SELECT now()`).Scan(&started); err != nil {
		return nil, err
	}
	res := &ReconcileResult{}
	for _, b := range []storage.Bucket{storage.Public, storage.Private} {
		var orphans []storage.Object
		// the whole bucket is listed: a file not reached would be reported
		// "missing", and taken away when the administrator deals with it
		// (review 58fcf7d H4). Only the first ones without a row are noted.
		err := store.List(ctx, b, "", func(o storage.Object) bool {
			if id, ok := known[string(b)+"/"+o.Key]; ok {
				delete(wanted, id)
				return true
			}
			// tickets' files come and go by themselves, and so do the files
			// "test connection" writes
			if strings.HasPrefix(o.Key, storage.TmpPrefix) || strings.HasPrefix(o.Key, storageTestPrefix) || time.Since(o.Modified) < reconcileGrace {
				return true
			}
			if len(orphans) < reconcileOrphansMax {
				orphans = append(orphans, o)
			}
			return true
		})
		if err != nil {
			return nil, wrap("list bucket", err)
		}
		for _, o := range orphans {
			if _, err := a.DB.Exec(ctx, `INSERT INTO upload_strays (problem, bucket, key, size) VALUES ('orphan',$1,$2,$3)
				ON CONFLICT (bucket, key) DO UPDATE SET problem='orphan', size=EXCLUDED.size, seen_at=now()`, string(b), o.Key, o.Size); err != nil {
				return nil, err
			}
			res.Orphans++
		}
	}
	for _, w := range wanted {
		if _, err := a.DB.Exec(ctx, `INSERT INTO upload_strays (problem, bucket, key) VALUES ('missing',$1,$2)
			ON CONFLICT (bucket, key) DO UPDATE SET problem='missing', seen_at=now()`, w.bucket, w.key); err != nil {
			return nil, err
		}
		res.Missing++
	}
	// what was found before and is no longer so
	if _, err := a.DB.Exec(ctx, `DELETE FROM upload_strays WHERE seen_at < $1`, started); err != nil {
		return nil, err
	}
	a.noteRun(ctx, uploadRun{kind: "reconcile", orphans: res.Orphans, missing: res.Missing})
	return res, nil
}

// StorageKindStat counts the files of one use.
type StorageKindStat struct {
	Kind  string `json:"kind"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	InUse int    `json:"in_use"`
}

// StorageStray is a file and a row that do not agree.
type StorageStray struct {
	ID      int64     `json:"id"`
	Problem string    `json:"problem"` // orphan or missing
	Bucket  string    `json:"bucket"`
	Key     string    `json:"key"`
	Size    int64     `json:"size"`
	FoundAt time.Time `json:"found_at"`
}

// StorageFiles is the "files and clean-up" tab.
type StorageFiles struct {
	Ready        int               `json:"ready"`
	ReadyBytes   int64             `json:"ready_bytes"`
	Pending      int               `json:"pending"`
	Trashed      int               `json:"trashed"`
	TrashedBytes int64             `json:"trashed_bytes"`
	Kinds        []StorageKindStat `json:"kinds"`
	// what the clean-up did in the last 7 days
	Expired      int            `json:"expired"`
	MovedToTrash int            `json:"moved_to_trash"`
	Deleted      int            `json:"deleted"`
	ReconciledAt *time.Time     `json:"reconciled_at"`
	Strays       []StorageStray `json:"strays"`
	TrashDays    int            `json:"trash_days"`
	PrivateDays  int            `json:"private_trash_days"`
}

func (a *App) AdminStorageFiles(ctx context.Context) (*StorageFiles, error) {
	v := &StorageFiles{Kinds: []StorageKindStat{}, Strays: []StorageStray{}, TrashDays: storage.TrashDays, PrivateDays: PrivateTrashDays}
	if err := a.DB.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE state='ready'), coalesce(sum(size) FILTER (WHERE state='ready'), 0),
			count(*) FILTER (WHERE state='pending'),
			count(*) FILTER (WHERE state='trashed'), coalesce(sum(size) FILTER (WHERE state='trashed'), 0),
			(SELECT coalesce(sum(expired), 0) FROM upload_runs WHERE at > now() - interval '7 days'),
			(SELECT coalesce(sum(trashed), 0) FROM upload_runs WHERE at > now() - interval '7 days'),
			(SELECT coalesce(sum(deleted), 0) FROM upload_runs WHERE at > now() - interval '7 days'),
			(SELECT max(at) FROM upload_runs WHERE kind='reconcile')
		FROM uploads`).Scan(&v.Ready, &v.ReadyBytes, &v.Pending, &v.Trashed, &v.TrashedBytes,
		&v.Expired, &v.MovedToTrash, &v.Deleted, &v.ReconciledAt); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT kind, count(*), coalesce(sum(size), 0), count(*) FILTER (WHERE refs > 0)
		FROM uploads WHERE state='ready' GROUP BY kind ORDER BY 3 DESC, kind`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k StorageKindStat
		if err := rows.Scan(&k.Kind, &k.Files, &k.Bytes, &k.InUse); err != nil {
			rows.Close()
			return nil, err
		}
		v.Kinds = append(v.Kinds, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT id, problem, bucket, key, size, found_at FROM upload_strays ORDER BY found_at DESC, id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s StorageStray
		if err := rows.Scan(&s.ID, &s.Problem, &s.Bucket, &s.Key, &s.Size, &s.FoundAt); err != nil {
			return nil, err
		}
		v.Strays = append(v.Strays, s)
	}
	return v, rows.Err()
}

// TrashedFile is a file in the trash.
type TrashedFile struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Key       string    `json:"key"`
	Mime      string    `json:"mime"`
	Size      int64     `json:"size"`
	Private   bool      `json:"private"`
	BranchID  *int64    `json:"branch_id"`
	Store     string    `json:"store"`
	TrashedAt time.Time `json:"trashed_at"`
	// GoneAt is when it is deleted for good.
	GoneAt time.Time `json:"gone_at"`
}

const trashPageSize = 50

// AdminStorageTrash lists the trash, newest first; q looks in the key and in
// the name of the store.
func (a *App) AdminStorageTrash(ctx context.Context, q string, page int) ([]TrashedFile, int, error) {
	if page < 1 {
		page = 1
	}
	q = strings.TrimSpace(q)
	const where = ` FROM uploads u LEFT JOIN branches b ON b.id = u.branch_id
		WHERE u.state='trashed' AND ($1 = '' OR u.key ILIKE $2 OR b.name ILIKE $2 OR u.kind = $1)`
	var total int
	if err := a.DB.QueryRow(ctx, `SELECT count(*)`+where, q, like(q)).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := a.DB.Query(ctx, `SELECT u.id, u.kind, u.key, u.mime, u.size, u.bucket='private', u.branch_id, coalesce(b.name, ''), u.trashed_at,
		u.trashed_at + make_interval(days => CASE WHEN u.bucket='private' THEN $5::int ELSE $6::int END)`+where+`
		ORDER BY u.trashed_at DESC, u.id DESC LIMIT $3 OFFSET $4`, q, like(q), trashPageSize, (page-1)*trashPageSize, PrivateTrashDays, storage.TrashDays)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []TrashedFile{}
	for rows.Next() {
		var f TrashedFile
		if err := rows.Scan(&f.ID, &f.Kind, &f.Key, &f.Mime, &f.Size, &f.Private, &f.BranchID, &f.Store, &f.TrashedAt, &f.GoneAt); err != nil {
			return nil, 0, err
		}
		out = append(out, f)
	}
	return out, total, rows.Err()
}

// AdminRestoreUpload brings a file back from the trash. Nothing uses it
// then: it goes back to the trash a day later unless it is put to use.
func (a *App) AdminRestoreUpload(ctx context.Context, actor AdminActor, id int64) (string, error) {
	if err := a.RestoreUpload(ctx, id); err != nil {
		return "", err
	}
	var token, kind, bucket, key string
	if err := a.DB.QueryRow(ctx, `SELECT token, kind, bucket, key FROM uploads WHERE id=$1`, id).Scan(&token, &kind, &bucket, &key); err != nil {
		return "", err
	}
	if err := adminAudit(ctx, a.DB, actor, "storage.restore", "upload", id, map[string]any{"key": key}); err != nil {
		return "", err
	}
	if kind == "image" {
		return imagePath + token, nil
	}
	f, err := a.fileOf(ctx, nil, &token)
	return f.URL, err
}

// AdminReconcileStorage runs the weekly comparison now.
func (a *App) AdminReconcileStorage(ctx context.Context, actor AdminActor) (*ReconcileResult, error) {
	res, err := a.ReconcileUploads(ctx)
	if err != nil {
		if err == ErrNotFound {
			return nil, Err(http.StatusConflict, "STORAGE_OFF", "no object store is set up")
		}
		return nil, err
	}
	return res, adminAudit(ctx, a.DB, actor, "storage.reconcile", "storage", 0, res)
}

// AdminResolveStray settles one finding of the comparison: a file no row
// knows is deleted from the bucket; a row whose file is gone is marked so.
func (a *App) AdminResolveStray(ctx context.Context, actor AdminActor, id int64) error {
	store := a.objects()
	if store == nil {
		return Err(http.StatusConflict, "STORAGE_OFF", "no object store is set up")
	}
	var s StorageStray
	err := a.DB.QueryRow(ctx, `SELECT id, problem, bucket, key FROM upload_strays WHERE id=$1`, id).Scan(&s.ID, &s.Problem, &s.Bucket, &s.Key)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if s.Problem == "orphan" {
		// looked at once more: a row may know the file by now, as its own or
		// as its copy in the trash (review 5b80f72 B29-3)
		var known bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM uploads WHERE bucket=$1 AND key=$2 AND state IN ('pending','ready'))
			OR ($1 = 'private' AND EXISTS (SELECT 1 FROM uploads WHERE state='trashed' AND $3 || bucket || '/' || key = $2))`,
			s.Bucket, s.Key, storage.TrashPrefix).Scan(&known); err != nil {
			return err
		}
		if !known {
			if err := store.Delete(ctx, storage.Bucket(s.Bucket), s.Key); err != nil {
				return wrap("delete stray file", err)
			}
		}
	}
	missing := s.Problem == "missing"
	if missing {
		// looked at once more: a file moved to the trash and back while the
		// buckets were listed was not seen, and is there (review 5b80f72 B29-4)
		_, err := store.Head(ctx, storage.Bucket(s.Bucket), s.Key)
		switch {
		case err == nil:
			missing = false
		case !errors.Is(err, storage.ErrNotFound):
			return wrap("look at missing file", err)
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if missing {
			if _, err := tx.Exec(ctx, `UPDATE uploads SET state='deleted', deleted_at=now() WHERE bucket=$1 AND key=$2 AND state='ready'`, s.Bucket, s.Key); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM upload_strays WHERE id=$1`, id); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "storage.stray", "storage", 0, map[string]any{"problem": s.Problem, "bucket": s.Bucket, "key": s.Key,
			"there": s.Problem == "missing" && !missing})
	})
}
