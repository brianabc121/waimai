package app

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/storage"
)

// Moving the files that are kept in the database to the object store
// (docs/OBJECT_STORAGE_DESIGN.md §10), in four steps:
//
//  1. copy: the worker puts each file in the store, reads it back, compares,
//     and writes the file's token next to the bytes. Stopped and started at
//     will; a file is never copied twice.
//  2. observe: a row with both is read from the store; with one switch, from
//     the database again.
//  3. clear: an administrator says so, and the worker empties the bytes of
//     every moved row, looking at each file in the store once more first.
//
// The addresses of the files do not change.

// moveSource is one place files are kept in the database.
type moveSource struct {
	name    string // also what the back office shows
	table   string
	key     string // the column that names a row
	content string
	object  string
	kind    string // of upload
	mime    string // an SQL expression
	branch  string // an SQL expression, 0 for none
	where   string // which rows, an SQL condition on t; "" for all
}

// rows is the condition on the source's rows (t) besides the columns'.
func (s moveSource) rows() string {
	if s.where == "" {
		return "true"
	}
	return "(" + s.where + ")"
}

var moveSources = []moveSource{
	{"image", "store_images", "token", "content", "object", "image", "'image/jpeg'", "branch_id", ""},
	{"media", "store_media", "id", "content", "object", "media", "mime", "branch_id", ""},
	{"poster", "store_media", "id", "poster", "poster_object", "poster", "'image/jpeg'", "branch_id", ""},
	{"banner", "mall_banners", "id", "image", "object", "banner", "'image/jpeg'", "0", ""},
	{"chat", "chat_images", "token", "content", "object", "chat", "'" + sealedMime + "'", "branch_id", ""},
	{"group", "chat_group_images", "token", "content", "object", "chat", "'" + sealedMime + "'", "(SELECT g.branch_id FROM chat_groups g WHERE g.id = t.group_id)", ""},
	{"support", "support_images", "token", "content", "object", "support", "'" + sealedMime + "'", "0", ""},
	{"proof", "delivery_proofs", "task_id", "image", "object", "proof", "'image/jpeg'", "branch_id", ""},
	{"door", "customer_address_photos", "address_id", "image", "object", "door", "'" + sealedMime + "'", "0", ""},
	{"house_doc", "house_check_files", "token", "image", "object", "house_doc", "'" + sealedMime + "'",
		"coalesce((SELECT c.branch_id FROM house_checks c WHERE c.id = t.check_id), 0)", ""},
	{"avatar", "customer_avatars", "customer_id", "image", "object", "avatar", "'image/jpeg'", "0", ""},
	{"post_photo", "post_photos", "token", "image", "object", "post_photo", "'image/jpeg'", "0", ""},
	{"sticker", "sticker_files", "id", "data", "object", "sticker", "mime", "0", ""},
	{"sticker_orig", "sticker_originals", "sticker_id", "data", "object", "sticker_orig", "mime", "0", ""},
	// the conversations' recordings and videos (a video of a minute is kept
	// here without an object store: docs/CHAT_VIDEO_DESIGN.md Q10) and the
	// rider chat's files, sealed as they are
	{"chat_voice", "chat_media", "token", "content", "object", "chat_voice", "'" + sealedMime + "'", "0", "t.kind = 'voice'"},
	{"chat_video", "chat_media", "token", "content", "object", "chat_video", "'" + sealedMime + "'", "0", "t.kind = 'video'"},
	{"chat_poster", "chat_media", "token", "poster", "poster_object", "chat_video", "'" + sealedMime + "'", "0", ""},
	// and those of the conversations with Telegram users (telegram_in.go)
	{"telegram_file", "telegram_files", "token", "content", "object", "chat_video", "'" + sealedMime + "'", "0", ""},
	{"telegram_small", "telegram_files", "token", "small", "small_object", "chat_video", "'" + sealedMime + "'", "0", ""},
	{"rider_media", "rider_media", "token", "content", "object", "rider_media", "'" + sealedMime + "'",
		"(SELECT o.branch_id FROM orders o WHERE o.id = t.order_id)", ""},
	{"rider_poster", "rider_media", "token", "poster", "poster_object", "rider_media", "'" + sealedMime + "'",
		"(SELECT o.branch_id FROM orders o WHERE o.id = t.order_id)", ""},
	{"news", "news_images", "token", "image", "object", "news", "'image/jpeg'", "0", ""},
	{"news_doc", "news_licenses", "id", "file_data", "file_object", "news_doc", "'image/jpeg'", "0", ""},
	{"svc_photo", "service_record_photos", "id", "image", "object", "svc_photo", "'image/jpeg'",
		"(SELECT r.branch_id FROM service_records r WHERE r.id = t.record_id)", ""},
	{"licence", "branch_licences", "id", "photo_image", "photo_object", "licence", "'image/jpeg'", "branch_id", ""},
	{"parcel_photo", "parcel_photos", "id", "image", "object", "parcel_photo", "'image/jpeg'", "branch_id", ""},
	// a training file being made is left to its job
	{"training", "training_files", "id", "data", "object", "training_out", "mime", "branch_id", "t.state <> 'processing'"},
	{"training_src", "training_files", "id", "src_data", "src_object", "training_out", "src_mime", "branch_id", "t.state <> 'processing'"},
	{"checklist_ref", "checklist_refs", "id", "image", "object", "checklist_ref", "'image/jpeg'", "branch_id", ""},
	{"checklist_photo", "checklist_photos", "id", "image", "object", "checklist_photo", "'image/jpeg'", "branch_id", ""},
	{"staff_proof", "staff_request_files", "id", "image", "object", "staff_proof", "'image/jpeg'", "branch_id", ""},
	{"staff_receipt", "staff_receipts", "id", "image", "object", "staff_receipt", "'image/jpeg'", "branch_id", ""},
	{"staff_action", "staff_action_files", "id", "image", "object", "staff_action", "'image/jpeg'", "branch_id", ""},
	{"stock_photo", "stock_photos", "id", "image", "object", "stock_photo", "'image/jpeg'", "branch_id", ""},
	{"fee_proof", "fee_files", "id", "image", "object", "fee_proof", "'image/jpeg'", "COALESCE(branch_id, 0)", "t.kind = 'proof'"},
	{"fee_qr", "fee_files", "id", "image", "object", "fee_qr", "'image/jpeg'", "0", "t.kind = 'qr'"},
	{"pay_code", "store_pay_files", "id", "image", "object", "pay_code", "'image/jpeg'", "branch_id", "t.kind = 'code'"},
	{"small", "image_smalls", "token", "content", "object", "small", "'image/jpeg'", "0", ""},
	{"mid", "image_smalls", "token", "mid", "mid_object", "small", "'image/jpeg'", "0", ""},
	// the small copies of the pictures of conversations (file_seal.go)
	{"chat_small", "chat_images", "token", "small", "small_object", "chat", "'" + sealedMime + "'", "branch_id", ""},
	{"group_small", "chat_group_images", "token", "small", "small_object", "chat", "'" + sealedMime + "'", "(SELECT g.branch_id FROM chat_groups g WHERE g.id = t.group_id)", ""},
	{"support_small", "support_images", "token", "small", "small_object", "support", "'" + sealedMime + "'", "0", ""},
	{"rider_media_small", "rider_media", "token", "small", "small_object", "rider_media", "'" + sealedMime + "'",
		"(SELECT o.branch_id FROM orders o WHERE o.id = t.order_id)", ""},
	// the small copies of what staff photograph (staff_photos.go)
	{"parcel_photo_small", "parcel_photos", "id", "small", "small_object", "parcel_photo", "'image/jpeg'", "branch_id", ""},
	{"checklist_ref_small", "checklist_refs", "id", "small", "small_object", "checklist_ref", "'image/jpeg'", "branch_id", ""},
	{"checklist_photo_small", "checklist_photos", "id", "small", "small_object", "checklist_photo", "'image/jpeg'", "branch_id", ""},
	{"staff_receipt_small", "staff_receipts", "id", "small", "small_object", "staff_receipt", "'image/jpeg'", "branch_id", ""},
	{"stock_photo_small", "stock_photos", "id", "small", "small_object", "stock_photo", "'image/jpeg'", "branch_id", ""},
	{"pay_proof", "store_pay_files", "id", "image", "object", "pay_proof", "'image/jpeg'", "0", "t.kind = 'proof'"},
}

const (
	moveAttempts = 3
	// a turn of the worker moves files for this long, at most this many: about ten a second
	moveTurn     = 4 * time.Second
	moveTurnMax  = 50
	clearTurnMax = 500
	// MoveObserveDays is how long the bytes are best kept after the copy (design §10).
	MoveObserveDays = 14
)

func (s moveSource) notFailed() string {
	return fmt.Sprintf(`NOT EXISTS (SELECT 1 FROM file_move_failures f WHERE f.source='%s' AND f.row_key = t.%s::text AND f.attempts >= %d)`,
		s.name, s.key, moveAttempts)
}

func (a *App) moveFailed(ctx context.Context, s moveSource, key string, err error) {
	_, _ = a.DB.Exec(ctx, `INSERT INTO file_move_failures (source, row_key, error) VALUES ($1,$2,$3)
		ON CONFLICT (source, row_key) DO UPDATE SET attempts = file_move_failures.attempts + 1, error = EXCLUDED.error, at = now()`,
		s.name, key, truncate(err.Error(), 300))
}

// readMovedFromDB reports whether rows that have both their bytes and an
// object are read from the database (the way back during the observation).
func (a *App) readMovedFromDB(ctx context.Context) bool {
	var from string
	if err := a.DB.QueryRow(ctx, `SELECT read_from FROM file_move WHERE id=1`).Scan(&from); err != nil {
		return false
	}
	return from == "db"
}

// copyOne moves the next file of a source; false when there is none left.
func (a *App) copyOne(ctx context.Context, store storage.Store, s moveSource) (bool, error) {
	var key, mime string
	var body []byte
	var branch int64
	err := a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT t.%s::text, t.%s, %s, COALESCE(%s, 0) FROM %s t
		WHERE t.%s IS NOT NULL AND t.%s IS NULL AND %s AND %s ORDER BY t.%s LIMIT 1`,
		s.key, s.content, s.mime, s.branch, s.table, s.content, s.object, s.rows(), s.notFailed(), s.key)).Scan(&key, &body, &mime, &branch)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fail := func(err error) (bool, error) {
		a.moveFailed(ctx, s, key, err)
		return true, nil
	}
	if len(body) == 0 || mimeExt[mime] == "" {
		return fail(fmt.Errorf("an empty file, or one of an unknown type %q", mime))
	}
	if branch != 0 {
		// a store that was deleted keeps its files without a store
		var live bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches WHERE id=$1)`, branch).Scan(&live); err != nil {
			return false, err
		}
		if !live {
			branch = 0
		}
	}
	token, err := a.putObject(ctx, store, s.kind, UploadActor{Type: "move"}, branch, mime, body)
	if err != nil {
		return fail(err)
	}
	// read back and compared, byte for byte
	k := uploadKinds[s.kind]
	back, err := store.Get(ctx, k.bucket, objectKey(s.kind, k, token, mime), int64(len(body))+1, "")
	if err != nil {
		return fail(fmt.Errorf("read back: %w", err))
	}
	if !bytes.Equal(back, body) {
		return fail(fmt.Errorf("what the store holds is not what was sent"))
	}
	sum := md5.Sum(body)
	// only if the row still holds the same file: one replaced meanwhile is
	// copied on a later turn, and this copy is left to the clean-up
	tag, err := a.DB.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s=$1 WHERE %s::text=$2 AND %s IS NULL AND md5(%s)=$3`,
		s.table, s.object, s.key, s.object, s.content), token, key, hex.EncodeToString(sum[:]))
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 1 {
		if _, err := a.DB.Exec(ctx, `UPDATE file_move SET copied = copied + 1, copied_bytes = copied_bytes + $1, updated_at = now() WHERE id=1`, len(body)); err != nil {
			return false, err
		}
	}
	return true, nil
}

// clearSome empties the bytes of moved rows of a source, each after one more
// look at its file in the store. It answers how many it looked at.
func (a *App) clearSome(ctx context.Context, store storage.Store, s moveSource, max int) (int, error) {
	rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT t.%s::text, octet_length(t.%s), u.bucket, u.key, u.state FROM %s t
		LEFT JOIN uploads u ON u.token = t.%s
		WHERE t.%s IS NOT NULL AND t.%s IS NOT NULL AND %s AND %s ORDER BY t.%s LIMIT %d`,
		s.key, s.content, s.table, s.object, s.content, s.object, s.rows(), s.notFailed(), s.key, max))
	if err != nil {
		return 0, err
	}
	type row struct {
		key          string
		size         int64
		bucket, path *string
		state        *string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.key, &x.size, &x.bucket, &x.path, &x.state)
	})
	if err != nil {
		return 0, err
	}
	for _, x := range list {
		if x.state == nil || *x.state != "ready" {
			a.moveFailed(ctx, s, x.key, fmt.Errorf("its file in the object store is not on record as kept"))
			continue
		}
		info, err := store.Head(ctx, storage.Bucket(*x.bucket), *x.path)
		if err != nil || info.Size != x.size {
			if err == nil {
				err = fmt.Errorf("the file in the store is %d bytes, the one in the database %d", info.Size, x.size)
			}
			a.moveFailed(ctx, s, x.key, err)
			continue
		}
		tag, err := a.DB.Exec(ctx, fmt.Sprintf(`UPDATE %s SET %s=NULL WHERE %s::text=$1 AND %s IS NOT NULL AND octet_length(%s)=$2`,
			s.table, s.content, s.key, s.object, s.content), x.key, x.size)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() == 1 {
			if _, err := a.DB.Exec(ctx, `UPDATE file_move SET cleared = cleared + 1, updated_at = now() WHERE id=1`); err != nil {
				return 0, err
			}
		}
	}
	return len(list), nil
}

// MoveFilesStep is a turn of the worker at the move: nothing unless an
// administrator started it. It answers how many files it handled.
func (a *App) MoveFilesStep(ctx context.Context) (int, error) {
	var status string
	if err := a.DB.QueryRow(ctx, `SELECT status FROM file_move WHERE id=1`).Scan(&status); err != nil {
		return 0, err
	}
	if status != "running" && status != "clearing" {
		return 0, nil
	}
	store := a.uploadStore()
	if store == nil {
		// files do not go to the object store any more: nothing is moved there
		_, err := a.DB.Exec(ctx, `UPDATE file_move SET status='paused', updated_at=now() WHERE id=1`)
		return 0, err
	}
	// one worker at a time
	conn, err := a.DB.Acquire(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Release()
	var mine bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext('file_move'))`).Scan(&mine); err != nil || !mine {
		return 0, err
	}
	defer func() { _, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock(hashtext('file_move'))`) }()

	n, start := 0, time.Now()
	for _, s := range moveSources {
		for {
			if time.Since(start) > moveTurn || n >= moveTurnMax && status == "running" || n >= clearTurnMax {
				return n, nil
			}
			if status == "clearing" {
				k, err := a.clearSome(ctx, store, s, clearTurnMax-n)
				n += k
				if err != nil {
					return n, err
				}
				if k == 0 {
					break
				}
				continue
			}
			more, err := a.copyOne(ctx, store, s)
			if err != nil {
				return n, err
			}
			if !more {
				break
			}
			n++
		}
	}
	// every source came to its end. The copy is done when nothing failed;
	// the watching starts again only when a file was copied since (review
	// 5b80f72 B29-12): a start with nothing left to copy leaves it.
	if status == "running" {
		_, err = a.DB.Exec(ctx, `UPDATE file_move SET status='paused', updated_at=now(),
			copied_at = CASE WHEN EXISTS (SELECT 1 FROM file_move_failures) THEN copied_at
				WHEN copied_at IS NULL OR EXISTS (SELECT 1 FROM uploads WHERE actor_type='move' AND created_at > file_move.copied_at) THEN now()
				ELSE copied_at END
			WHERE id=1 AND status='running'`)
	} else {
		_, err = a.DB.Exec(ctx, `UPDATE file_move SET status='paused', cleared_at=now(), updated_at=now() WHERE id=1 AND status='clearing'`)
	}
	return n, err
}

// ---- the back office ----

// MoveSourceStat counts the files of one kind kept in the database.
type MoveSourceStat struct {
	Name string `json:"name"`
	// ToCopy: only in the database. Both: copied, the bytes still kept.
	ToCopy      int   `json:"to_copy"`
	ToCopyBytes int64 `json:"to_copy_bytes"`
	Both        int   `json:"both"`
	BothBytes   int64 `json:"both_bytes"`
}

// MoveFailure is a file that could not be moved.
type MoveFailure struct {
	Source   string    `json:"source"`
	Key      string    `json:"key"`
	Attempts int       `json:"attempts"`
	Error    string    `json:"error"`
	At       time.Time `json:"at"`
}

// MoveView is the "move the old files" tab.
type MoveView struct {
	// Step: off (no object store in use), ready, copying, paused, observing, clearing, done.
	Step        string           `json:"step"`
	ReadFrom    string           `json:"read_from"`
	Sources     []MoveSourceStat `json:"sources"`
	ToCopy      int              `json:"to_copy"`
	ToCopyBytes int64            `json:"to_copy_bytes"`
	Both        int              `json:"both"`
	BothBytes   int64            `json:"both_bytes"`
	Copied      int              `json:"copied"`
	CopiedBytes int64            `json:"copied_bytes"`
	Cleared     int              `json:"cleared"`
	StartedAt   *time.Time       `json:"started_at"`
	CopiedAt    *time.Time       `json:"copied_at"`
	ClearedAt   *time.Time       `json:"cleared_at"`
	// ObservedDays since the copy ended; ObserveDays is what is advised.
	ObservedDays int           `json:"observed_days"`
	ObserveDays  int           `json:"observe_days"`
	Failures     []MoveFailure `json:"failures"`
}

func (a *App) AdminStorageMove(ctx context.Context) (*MoveView, error) {
	v := &MoveView{Sources: []MoveSourceStat{}, Failures: []MoveFailure{}, ObserveDays: MoveObserveDays}
	var status string
	if err := a.DB.QueryRow(ctx, `SELECT status, read_from, copied, copied_bytes, cleared, started_at, copied_at, cleared_at FROM file_move WHERE id=1`).
		Scan(&status, &v.ReadFrom, &v.Copied, &v.CopiedBytes, &v.Cleared, &v.StartedAt, &v.CopiedAt, &v.ClearedAt); err != nil {
		return nil, err
	}
	for _, s := range moveSources {
		st := MoveSourceStat{Name: s.name}
		if err := a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT
				count(*) FILTER (WHERE %[2]s IS NULL), coalesce(sum(octet_length(%[1]s)) FILTER (WHERE %[2]s IS NULL), 0),
				count(*) FILTER (WHERE %[2]s IS NOT NULL), coalesce(sum(octet_length(%[1]s)) FILTER (WHERE %[2]s IS NOT NULL), 0)
			FROM %[3]s t WHERE %[1]s IS NOT NULL AND %[4]s`, s.content, s.object, s.table, s.rows())).Scan(&st.ToCopy, &st.ToCopyBytes, &st.Both, &st.BothBytes); err != nil {
			return nil, err
		}
		v.Sources = append(v.Sources, st)
		v.ToCopy += st.ToCopy
		v.ToCopyBytes += st.ToCopyBytes
		v.Both += st.Both
		v.BothBytes += st.BothBytes
	}
	rows, err := a.DB.Query(ctx, `SELECT source, row_key, attempts, error, at FROM file_move_failures ORDER BY at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	v.Failures, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (MoveFailure, error) {
		var f MoveFailure
		return f, r.Scan(&f.Source, &f.Key, &f.Attempts, &f.Error, &f.At)
	})
	if err != nil {
		return nil, err
	}
	if v.Failures == nil {
		v.Failures = []MoveFailure{}
	}
	if v.CopiedAt != nil {
		v.ObservedDays = int(time.Since(*v.CopiedAt).Hours() / 24)
	}
	switch {
	case status == "running":
		v.Step = "copying"
	case status == "clearing":
		v.Step = "clearing"
	case a.uploadStore() == nil:
		v.Step = "off"
	case v.ToCopy > 0 && v.StartedAt == nil:
		v.Step = "ready"
	case v.ToCopy > 0:
		v.Step = "paused"
	case v.Both > 0:
		v.Step = "observing"
	default:
		v.Step = "done"
	}
	return v, nil
}

var errStorageOff = Err(http.StatusConflict, "STORAGE_OFF", "files do not go to an object store: switch to it first")

var errMoveState = Err(http.StatusConflict, "MOVE_STATE", "the move is at another step now: nothing was changed")

// AdminMoveFiles starts, pauses or goes on with the copy ("start", "pause"),
// forgets the failures so that those files are tried again ("retry"), or
// says where moved files are read from ("read_store", "read_db").
func (a *App) AdminMoveFiles(ctx context.Context, actor AdminActor, action string) (*MoveView, error) {
	var q string
	switch action {
	case "start":
		if a.uploadStore() == nil {
			return nil, errStorageOff
		}
		q = `UPDATE file_move SET status='running', started_at=coalesce(started_at, now()), updated_at=now() WHERE id=1 AND status IN ('idle','paused')`
	case "pause":
		q = `UPDATE file_move SET status='paused', updated_at=now() WHERE id=1 AND status IN ('running','clearing')`
	case "retry":
		q = `DELETE FROM file_move_failures`
	case "read_store":
		q = `UPDATE file_move SET read_from='store', updated_at=now() WHERE id=1`
	case "read_db":
		q = `UPDATE file_move SET read_from='db', updated_at=now() WHERE id=1 AND status <> 'clearing'`
	default:
		return nil, ErrValidation("unknown action")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, q)
		if err != nil {
			return err
		}
		// a switch the move's step does not allow changes nothing, and says
		// so (review 5b80f72 B29-11): reading from the database while it is
		// being emptied, starting what runs, pausing what does not
		if tag.RowsAffected() == 0 && action != "retry" && action != "read_store" {
			return errMoveState
		}
		return adminAudit(ctx, tx, actor, "storage.move_"+action, "storage", 0, nil)
	})
	if err != nil {
		return nil, err
	}
	return a.AdminStorageMove(ctx)
}

// AdminClearMoved starts emptying the bytes of the moved files out of the
// database. It cannot be undone: after it the files are in the object store
// only. confirm must be "CLEAR".
func (a *App) AdminClearMoved(ctx context.Context, actor AdminActor, confirm string) (*MoveView, error) {
	if confirm != "CLEAR" {
		return nil, ErrValidation("confirm by sending CLEAR")
	}
	if a.uploadStore() == nil {
		return nil, errStorageOff
	}
	v, err := a.AdminStorageMove(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case v.Step != "observing":
		return nil, Err(http.StatusConflict, "MOVE_NOT_DONE", "every file must be copied first")
	case v.ReadFrom != "store":
		return nil, Err(http.StatusConflict, "MOVE_READS_DB", "moved files are read from the database: switch to the object store first")
	case len(v.Failures) > 0:
		return nil, Err(http.StatusConflict, "MOVE_FAILURES", "some files could not be moved: try them again first")
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE file_move SET status='clearing', updated_at=now() WHERE id=1 AND status IN ('idle','paused')`)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "MOVE_BUSY", "the move is at work")
		}
		return adminAudit(ctx, tx, actor, "storage.move_clear", "storage", 0,
			map[string]any{"files": v.Both, "bytes": v.BothBytes, "observed_days": v.ObservedDays})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminStorageMove(ctx)
}

// moveAtWork reports whether the worker has files to move.
func (a *App) moveAtWork(ctx context.Context) bool {
	var on bool
	_ = a.DB.QueryRow(ctx, `SELECT status IN ('running','clearing') FROM file_move WHERE id=1`).Scan(&on)
	return on
}
