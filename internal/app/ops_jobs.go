package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Batches (docs/OPS_API_DESIGN.md YY34, YY40, YY41): up to 100 items in the
// request, or 2,000 in a JSONL file, answered at once with the batch's
// number; the worker writes them item by item as single posts are written,
// spread over a time when asked, put off to the next day when the day is
// full ("顺延"), the first ten and one in twenty after looked at first. Its
// progress and each item's result are read back; the key's address hears
// when it is done.

const (
	OpsJobItemsMax = 100
	OpsJobFileMax  = 2000
	// OpsJobFileBytes: a JSONL file is at most so large
	OpsJobFileBytes = 20 << 20
	// opsJobsAtWork: a key's batches waiting or at work at once
	opsJobsAtWork = 2
	// opsJobTurn: items a turn of the worker writes of a batch
	opsJobTurn = 25
	// opsRollDays: a full day puts an item off by a day, at most so many times
	opsRollDays = 7
)

var (
	errOpsJobBusy = ErrD(http.StatusTooManyRequests, "JOBS_BUSY", "this key has two batches at work: wait for one to finish",
		map[string]any{"max": opsJobsAtWork})
	errOpsJobNotFound = Err(http.StatusNotFound, "JOB_NOT_FOUND", "no such batch of this key")
)

// OpsJobKinds are what a batch writes: posts, the directory's entries
// (ops_directory.go), the news's leads (ops_news.go).
var OpsJobKinds = []string{"posts", "directory", "news_leads"}

// opsJobPerms: what a key may do to start a batch of a kind
var opsJobPerms = map[string]string{"posts": "post", "directory": "directory", "news_leads": "news"}

// OpsSpread lays a batch's items out evenly between two times (YY40).
type OpsSpread struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// OpsJobIn is a batch as asked for: its items posts, the directory's
// entries (Entries) for kind directory, the news's leads (Leads) for kind
// news_leads.
type OpsJobIn struct {
	Kind         string          `json:"kind"`
	Items        []OpsPostIn     `json:"items"`
	Entries      []OpsYpIn       `json:"-"`
	Leads        []OpsNewsLeadIn `json:"-"`
	ValidateOnly bool            `json:"validate_only"`
	// PublishAt: every item at that time, but one that names its own
	PublishAt *time.Time `json:"publish_at"`
	Spread    *OpsSpread `json:"spread"`
	Note      string     `json:"note"`
}

// UnmarshalJSON reads the items as the kind says.
func (in *OpsJobIn) UnmarshalJSON(b []byte) error {
	type plain OpsJobIn
	var raw struct {
		plain
		Items json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*in = OpsJobIn(raw.plain)
	if len(raw.Items) == 0 || string(raw.Items) == "null" {
		return nil
	}
	switch in.Kind {
	case "directory":
		return json.Unmarshal(raw.Items, &in.Entries)
	case "news_leads":
		return json.Unmarshal(raw.Items, &in.Leads)
	}
	return json.Unmarshal(raw.Items, &in.Items)
}

// ParseOpsJobFile reads a JSONL file of posts: one item a line, blank
// lines left out. A line that is not an item refuses the file, naming it.
func ParseOpsJobFile(r io.Reader) ([]OpsPostIn, error) { return parseOpsLines[OpsPostIn](r) }

// ParseOpsYpFile reads a JSONL file of the directory's entries.
func ParseOpsYpFile(r io.Reader) ([]OpsYpIn, error) { return parseOpsLines[OpsYpIn](r) }

// ParseOpsLeadFile reads a JSONL file of the news's leads.
func ParseOpsLeadFile(r io.Reader) ([]OpsNewsLeadIn, error) { return parseOpsLines[OpsNewsLeadIn](r) }

func parseOpsLines[T any](r io.Reader) ([]T, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	out := []T{}
	line := 0
	for sc.Scan() {
		line++
		b := bytes.TrimSpace(sc.Bytes())
		if len(b) == 0 {
			continue
		}
		if len(out) == OpsJobFileMax {
			return nil, OpenFieldError("file", "at most 2000 items")
		}
		var it T
		dec := json.NewDecoder(bytes.NewReader(b))
		if err := dec.Decode(&it); err != nil || dec.More() {
			return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", fmt.Sprintf("line %d is not an item", line),
				map[string]any{"field": "file", "line": line})
		}
		out = append(out, it)
	}
	if err := sc.Err(); err != nil {
		return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", fmt.Sprintf("line %d could not be read (at most 1 MB a line)", line+1),
			map[string]any{"field": "file", "line": line + 1})
	}
	return out, nil
}

// OpsJob is a batch and how far it is.
type OpsJob struct {
	ID           int64          `json:"id"`
	Kind         string         `json:"kind"`
	Status       string         `json:"status"`
	ValidateOnly bool           `json:"validate_only"`
	Spread       *OpsSpread     `json:"spread,omitempty"`
	Total        int            `json:"total"`
	Done         int            `json:"done"`
	Counts       map[string]int `json:"counts"`
	Note         string         `json:"note,omitempty"`
	KeyID        int64          `json:"key_id"`
	CreatedAt    time.Time      `json:"created_at"`
	StartedAt    *time.Time     `json:"started_at,omitempty"`
	FinishedAt   *time.Time     `json:"finished_at,omitempty"`
	// pool: the leads of the last two days, for a turn of a batch of leads
	pool *newsLeadPool
	// turn: which turn of the worker has it (runOpsJob)
	turn int64
}

// OpsJobItem is one item and what came of it.
type OpsJobItem struct {
	Seq    int    `json:"seq"`
	Ref    string `json:"ref,omitempty"`
	Status string `json:"status"`
	PostID *int64 `json:"post_id,omitempty"`
	// EntryID, Code: the directory's entry an item put in; LeadID: the
	// inbox's lead a lead went in, Code new or joined (one it had)
	EntryID   *int64         `json:"entry_id,omitempty"`
	LeadID    *int64         `json:"lead_id,omitempty"`
	Code      string         `json:"code,omitempty"`
	PublishAt *time.Time     `json:"publish_at,omitempty"`
	Error     map[string]any `json:"error,omitempty"`
	At        *time.Time     `json:"at,omitempty"`
}

// OpsJobItemStatuses are the results an item comes to.
var OpsJobItemStatuses = []string{"queued", "ok", "checking", "scheduled", "rolled", "duplicate", "refused", "valid", "cancelled"}

const opsJobCols = `j.id, j.kind, j.status, j.validate_only, j.spread_from, j.spread_to, j.total, j.done, j.counts, j.note, j.key_id,
	j.created_at, j.started_at, j.finished_at, j.turn`

func scanOpsJob(row pgx.Row) (*OpsJob, error) {
	var j OpsJob
	var from, to *time.Time
	if err := row.Scan(&j.ID, &j.Kind, &j.Status, &j.ValidateOnly, &from, &to, &j.Total, &j.Done, &j.Counts, &j.Note, &j.KeyID,
		&j.CreatedAt, &j.StartedAt, &j.FinishedAt, &j.turn); err != nil {
		return nil, err
	}
	if from != nil && to != nil {
		j.Spread = &OpsSpread{From: *from, To: *to}
	}
	if j.Counts == nil {
		j.Counts = map[string]int{}
	}
	return &j, nil
}

// OpsCreateJob takes a batch: checked as a whole now, its items one by one
// by the worker. fromFile: the items came as a JSONL file, up to 2,000.
func (a *App) OpsCreateJob(ctx context.Context, key *OpsKey, in OpsJobIn, fromFile bool) (*OpsJob, error) {
	if in.Kind == "" {
		in.Kind = "posts"
	}
	if !slices.Contains(OpsJobKinds, in.Kind) {
		return nil, OpenFieldError("kind", "posts, directory or news_leads")
	}
	if p := opsJobPerms[in.Kind]; !key.Can(p) {
		return nil, ErrD(http.StatusForbidden, "KEY_NOT_ALLOWED", "this key may not do this", map[string]any{"perm": p})
	}
	most := OpsJobItemsMax
	if fromFile {
		most = OpsJobFileMax
	}
	n := len(in.Items)
	if in.Kind == "directory" || in.Kind == "news_leads" {
		n = len(in.Entries) + len(in.Leads)
		if len(in.Items) > 0 {
			return nil, OpenFieldError("items", "the items of the kind")
		}
		// put in as the worker comes to them: never at a time (YY61, YY71)
		if in.PublishAt != nil || in.Spread != nil {
			return nil, OpenFieldError("spread", "the entries and the leads go in as the batch goes")
		}
	}
	if n == 0 || n > most {
		if fromFile {
			return nil, OpenFieldError("file", "1 to 2000 lines, one item a line")
		}
		return nil, OpenFieldError("items", "1 to 100 items; more in a JSONL file")
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 200 {
		return nil, OpenFieldError("note", "at most 200 characters")
	}
	now := time.Now()
	if in.PublishAt != nil && in.Spread != nil {
		return nil, OpenFieldError("spread", "publish_at or spread, not both")
	}
	if in.PublishAt != nil {
		if in.PublishAt.After(now.Add(opsPublishMax)) {
			return nil, OpenFieldError("publish_at", "within 30 days")
		}
		for i := range in.Items {
			if in.Items[i].PublishAt == nil {
				in.Items[i].PublishAt = in.PublishAt
			}
		}
	}
	if s := in.Spread; s != nil {
		if s.From.Before(now) {
			s.From = now
		}
		if !s.To.After(s.From) || s.To.After(now.Add(opsPublishMax)) {
			return nil, OpenFieldError("spread", "from before to, to within 30 days")
		}
	}
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if rules.Off && !in.ValidateOnly {
		return nil, errOpsOff
	}
	var j *OpsJob
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one key's batches one at a time: two at work at most
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_jobs'), $1::int)`, key.ID); err != nil {
			return err
		}
		var busy int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ops_jobs WHERE key_id=$1 AND status IN ('queued', 'running')`, key.ID).Scan(&busy); err != nil {
			return err
		}
		if busy >= opsJobsAtWork {
			return errOpsJobBusy
		}
		var from, to *time.Time
		if in.Spread != nil {
			from, to = &in.Spread.From, &in.Spread.To
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO ops_jobs (key_id, kind, validate_only, spread_from, spread_to, total, note)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, key.ID, in.Kind, in.ValidateOnly, from, to, n, in.Note).Scan(&id); err != nil {
			return err
		}
		rows := make([][]any, 0, n)
		for i, it := range in.Items {
			b, _ := json.Marshal(it)
			rows = append(rows, []any{id, i, strings.TrimSpace(it.Ref), b})
		}
		for i, it := range in.Entries {
			b, _ := json.Marshal(it)
			rows = append(rows, []any{id, i, strings.TrimSpace(it.Ref), b})
		}
		for i, it := range in.Leads {
			b, _ := json.Marshal(it)
			rows = append(rows, []any{id, i, "", b})
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"ops_job_items"}, []string{"job_id", "seq", "ref", "input"}, pgx.CopyFromRows(rows)); err != nil {
			return err
		}
		if err := opsLog(ctx, tx, opsAct{KeyID: key.ID, Action: "job.create", Kind: "job", ObjectID: id,
			Detail: map[string]any{"kind": in.Kind, "total": n, "validate_only": in.ValidateOnly}}); err != nil {
			return err
		}
		j, err = scanOpsJob(tx.QueryRow(ctx, `SELECT `+opsJobCols+` FROM ops_jobs j WHERE j.id=$1`, id))
		return err
	})
	return j, err
}

// OpsJobOf is one of the key's batches (key nil: the back office's, any).
func (a *App) OpsJobOf(ctx context.Context, key *OpsKey, id int64) (*OpsJob, error) {
	j, err := scanOpsJob(a.DB.QueryRow(ctx, `SELECT `+opsJobCols+` FROM ops_jobs j WHERE j.id=$1`, id))
	if isNoRows(err) || err == nil && key != nil && j.KeyID != key.ID {
		return nil, errOpsJobNotFound
	}
	return j, err
}

// OpsJobs lists batches, newest first: a key's, or every one; before: the
// last one read, for the next page.
func (a *App) OpsJobs(ctx context.Context, key *OpsKey, before int64, offset int) ([]*OpsJob, bool, error) {
	const page = 50
	var keyID int64
	if key != nil {
		keyID = key.ID
	}
	out := []*OpsJob{}
	err := rowsEach(ctx, a.DB, `SELECT `+opsJobCols+` FROM ops_jobs j WHERE ($1::bigint = 0 OR j.key_id = $1) AND ($4::bigint = 0 OR j.id < $4)
		ORDER BY j.id DESC LIMIT $2 OFFSET $3`, []any{keyID, page + 1, max(offset, 0), before}, func(r pgx.Rows) error {
		j, err := scanOpsJob(r)
		if err == nil {
			out = append(out, j)
		}
		return err
	})
	if err != nil {
		return nil, false, err
	}
	more := len(out) > page
	if more {
		out = out[:page]
	}
	return out, more, nil
}

// OpsJobItems lists a batch's items in order, of one result when asked.
func (a *App) OpsJobItems(ctx context.Context, key *OpsKey, id int64, status string, offset int) ([]OpsJobItem, bool, error) {
	j, err := a.OpsJobOf(ctx, key, id)
	if err != nil {
		return nil, false, err
	}
	if status != "" && !slices.Contains(OpsJobItemStatuses, status) {
		return nil, false, OpenFieldError("status", strings.Join(OpsJobItemStatuses, ", "))
	}
	const page = 200
	out := []OpsJobItem{}
	err = rowsEach(ctx, a.DB, `SELECT seq, ref, status, post_id, object_id, code, publish_at, error, at FROM ops_job_items
		WHERE job_id=$1 AND ($2 = '' OR status = $2) ORDER BY seq LIMIT $3 OFFSET $4`, []any{id, status, page + 1, max(offset, 0)},
		func(r pgx.Rows) error {
			var x OpsJobItem
			err := r.Scan(&x.Seq, &x.Ref, &x.Status, &x.PostID, &x.EntryID, &x.Code, &x.PublishAt, &x.Error, &x.At)
			if j.Kind == "news_leads" {
				x.LeadID, x.EntryID = x.EntryID, nil
			}
			out = append(out, x)
			return err
		})
	if err != nil {
		return nil, false, err
	}
	more := len(out) > page
	if more {
		out = out[:page]
	}
	return out, more, nil
}

// OpsCancelJob stops a batch: what is not written yet is not; what is stays.
func (a *App) OpsCancelJob(ctx context.Context, key *OpsKey, id int64) (*OpsJob, error) {
	return a.opsCancelJob(ctx, key, nil, id)
}

// AdminOpsCancelJob is the back office stopping any key's batch.
func (a *App) AdminOpsCancelJob(ctx context.Context, actor AdminActor, id int64) (*OpsJob, error) {
	return a.opsCancelJob(ctx, nil, &actor, id)
}

func (a *App) opsCancelJob(ctx context.Context, key *OpsKey, actor *AdminActor, id int64) (*OpsJob, error) {
	if _, err := a.OpsJobOf(ctx, key, id); err != nil {
		return nil, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if actor != nil {
			if err := adminAudit(ctx, tx, *actor, "ops_job.cancel", "ops_job", id, nil); err != nil {
				return err
			}
		}
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM ops_jobs WHERE id=$1 FOR UPDATE`, id).Scan(&status); err != nil {
			return err
		}
		if status != "queued" && status != "running" {
			return Err(http.StatusConflict, "JOB_DONE", "the batch is over")
		}
		if _, err := tx.Exec(ctx, `UPDATE ops_job_items SET status='cancelled', at=now() WHERE job_id=$1 AND status='queued'`, id); err != nil {
			return err
		}
		return a.opsJobFinish(ctx, tx, id, "cancelled")
	})
	if err != nil {
		return nil, err
	}
	return a.OpsJobOf(ctx, key, id)
}

// opsJobCounts is a batch's results counted ($1 its number).
const opsJobCounts = `counts = (SELECT coalesce(jsonb_object_agg(s, n), '{}') FROM (SELECT status s, count(*) n FROM ops_job_items WHERE job_id=$1 GROUP BY 1) c),
	done = (SELECT count(*) FROM ops_job_items WHERE job_id=$1 AND status <> 'queued')`

// opsJobFinish counts a batch's results, closes it and tells the key.
func (a *App) opsJobFinish(ctx context.Context, tx pgx.Tx, id int64, status string) error {
	var keyID int64
	var counts map[string]int
	var total int
	var validate bool
	if err := tx.QueryRow(ctx, `UPDATE ops_jobs j SET status=$2, finished_at=now(), locked_until=NULL,
			`+opsJobCounts+`
		WHERE j.id=$1 RETURNING key_id, counts, total, validate_only`, id, status).Scan(&keyID, &counts, &total, &validate); err != nil {
		return err
	}
	if err := opsLog(ctx, tx, opsAct{KeyID: keyID, Action: "job." + map[bool]string{true: "cancel", false: "finish"}[status == "cancelled"],
		Kind: "job", ObjectID: id, Detail: map[string]any{"counts": counts}}); err != nil {
		return err
	}
	return opsTell(ctx, tx, keyID, "ops.job.finished", map[string]any{"job_id": id, "status": status, "total": total, "counts": counts,
		"validate_only": validate})
}

// RunOpsJobs is the worker's turn: a batch at a time, so many items of it,
// until there are none or 20 seconds are gone. It answers how many items it did.
func (a *App) RunOpsJobs(ctx context.Context) (int, error) {
	done := 0
	until := time.Now().Add(20 * time.Second)
	for time.Now().Before(until) {
		n, more, err := a.runOpsJob(ctx)
		done += n
		if err != nil || !more {
			return done, err
		}
	}
	return done, nil
}

type opsJobItemRow struct {
	seq   int
	input []byte
}

// opsJobHold: how long a turn has a batch without saying it still does; it
// says so before each item, and gives an item no longer than opsJobItemWait.
const (
	opsJobHold     = "5 minutes"
	opsJobItemWait = 4 * time.Minute
)

// opsJobMine says whether the turn still has its batch, and holds it on: not
// once it was stopped, nor when another turn took it (review bea0966 B54b-1,
// B54b-6: what was read before it was stopped went out all the same, and the
// batch was "done" again).
func opsJobMine(ctx context.Context, q Querier, j *OpsJob) (bool, error) {
	tag, err := q.Exec(ctx, `UPDATE ops_jobs SET locked_until = now() + interval '`+opsJobHold+`' WHERE id=$1 AND turn=$2 AND status='running'`, j.ID, j.turn)
	return err == nil && tag.RowsAffected() > 0, err
}

// runOpsJob takes the next batch for a few items; more: there may be more to do.
func (a *App) runOpsJob(ctx context.Context) (int, bool, error) {
	var j *OpsJob
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		j, err = scanOpsJob(tx.QueryRow(ctx, `UPDATE ops_jobs j SET status='running', started_at=coalesce(started_at, now()), turn = turn + 1,
				locked_until=now() + interval '`+opsJobHold+`'
			WHERE j.id = (SELECT id FROM ops_jobs WHERE status IN ('queued', 'running') AND (locked_until IS NULL OR locked_until < now())
				-- in turns: the one waited longest first
				ORDER BY locked_until NULLS FIRST, id LIMIT 1 FOR UPDATE SKIP LOCKED)
			RETURNING `+opsJobCols))
		return err
	})
	if isNoRows(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	key, err := opsKeyByID(ctx, a.DB, j.KeyID)
	if err != nil {
		return 0, false, err
	}
	// a paused key's batches wait; one that stopped working stops them
	st := key.state(time.Now())
	if st == KeyPaused {
		_, err := a.DB.Exec(ctx, `UPDATE ops_jobs SET locked_until = now() + interval '5 minutes' WHERE id=$1`, j.ID)
		return 0, true, err
	}
	if st != KeyActive {
		return 0, true, a.inTx(ctx, func(tx pgx.Tx) error {
			if mine, err := opsJobMine(ctx, tx, j); err != nil || !mine {
				return err
			}
			b, _ := json.Marshal(map[string]any{"code": "KEY_" + strings.ToUpper(st), "message": "the key stopped working"})
			if _, err := tx.Exec(ctx, `UPDATE ops_job_items SET status='cancelled', error=$2, at=now() WHERE job_id=$1 AND status='queued'`, j.ID, b); err != nil {
				return err
			}
			return a.opsJobFinish(ctx, tx, j.ID, "cancelled")
		})
	}
	// the platform's switch (YY102): what is queued waits as a paused key's
	// does, it is not written, nor refused (review bea0966 B54b-8, B54b-19)
	if !j.ValidateOnly {
		rules, err := readOpsRules(ctx, a.DB)
		if err != nil {
			return 0, false, err
		}
		if rules.Off {
			_, err := a.DB.Exec(ctx, `UPDATE ops_jobs SET locked_until = now() + interval '1 minute' WHERE id=$1`, j.ID)
			return 0, true, err
		}
	}
	var items []opsJobItemRow
	if err := rowsEach(ctx, a.DB, `SELECT seq, input FROM ops_job_items WHERE job_id=$1 AND status='queued' ORDER BY seq LIMIT $2`,
		[]any{j.ID, opsJobTurn}, func(r pgx.Rows) error {
			var x opsJobItemRow
			err := r.Scan(&x.seq, &x.input)
			items = append(items, x)
			return err
		}); err != nil {
		return 0, false, err
	}
	for n, it := range items {
		mine, err := opsJobMine(ctx, a.DB, j)
		if err != nil {
			return n, false, err
		}
		if !mine {
			// stopped: the one under way then was written, and is counted
			_, err := a.DB.Exec(ctx, `UPDATE ops_jobs SET `+opsJobCounts+` WHERE id=$1 AND status='cancelled'`, j.ID)
			return n, true, err
		}
		if err := a.opsJobItemIn(ctx, key, j, it); err != nil {
			// our own trouble: the batch waits for the next turn
			_, _ = a.DB.Exec(context.WithoutCancel(ctx), `UPDATE ops_jobs SET locked_until = now() + interval '30 seconds' WHERE id=$1 AND turn=$2`, j.ID, j.turn)
			return 0, false, err
		}
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		mine, err := opsJobMine(ctx, tx, j)
		switch {
		case err != nil:
			return err
		case !mine:
			_, err := tx.Exec(ctx, `UPDATE ops_jobs SET `+opsJobCounts+` WHERE id=$1 AND status='cancelled'`, j.ID)
			return err
		case len(items) < opsJobTurn:
			return a.opsJobFinish(ctx, tx, j.ID, "done")
		}
		_, err = tx.Exec(ctx, `UPDATE ops_jobs SET locked_until=now(), `+opsJobCounts+` WHERE id=$1`, j.ID)
		return err
	})
	return len(items), true, err
}

// opsJobItemIn does an item within the time a turn has for one, so that
// another turn never takes it while this one writes it. One that takes
// longer (a source's site that hangs) is refused, and the rest go on.
func (a *App) opsJobItemIn(ctx context.Context, key *OpsKey, j *OpsJob, it opsJobItemRow) error {
	in, cancel := context.WithTimeout(ctx, opsJobItemWait)
	defer cancel()
	err := a.opsJobItem(in, key, j, it)
	var lost *opsNotKept
	if errors.As(err, &lost) {
		// written or refused, and only what came of it is not kept: never
		// "too long", which says it was not written
		return err
	}
	if err != nil && in.Err() != nil && ctx.Err() == nil {
		return a.opsItemDone(ctx, j.ID, it.seq, "refused", nil, nil,
			opsErrJSON(Err(http.StatusGatewayTimeout, "ITEM_SLOW", "the item took too long; send it again")), "", "")
	}
	return err
}

// spreadAt is when an item of a spread batch goes out.
func (j *OpsJob) spreadAt(seq int) *time.Time {
	if j.Spread == nil {
		return nil
	}
	at := j.Spread.From
	if j.Total > 1 {
		at = at.Add(time.Duration(float64(j.Spread.To.Sub(j.Spread.From)) * float64(seq) / float64(j.Total-1)))
	}
	return &at
}

// opsErrJSON is an error as an item keeps it.
func opsErrJSON(e *Error) []byte {
	b, _ := json.Marshal(map[string]any{"code": e.Code, "message": e.Message, "details": e.Details})
	return b
}

// opsJobItem writes one item, or checks it, and keeps what came of it. Only
// our own trouble (the database) is returned.
func (a *App) opsJobItem(ctx context.Context, key *OpsKey, j *OpsJob, it opsJobItemRow) error {
	switch j.Kind {
	case "directory":
		return a.opsJobYpItem(ctx, key, j, it)
	case "news_leads":
		return a.opsJobLeadItem(ctx, key, j, it)
	}
	var in OpsPostIn
	if err := json.Unmarshal(it.input, &in); err != nil {
		return a.opsItemDone(ctx, j.ID, it.seq, "refused", nil, nil, opsErrJSON(ErrValidation("the item is not a post")), "", "")
	}
	if in.PublishAt == nil {
		if at := j.spreadAt(it.seq); at != nil && at.After(time.Now().Add(time.Minute)) {
			in.PublishAt = at
		}
	}
	// the same as an earlier item of the batch
	link := ""
	if in.Source.URL != "" {
		link, _ = opsNormURL(in.Source.URL)
	}
	text := sameKey(strings.TrimSpace(in.Body), postSameLeast)
	if link != "" || text != "" {
		var seq int
		var sameLink bool
		err := a.DB.QueryRow(ctx, `SELECT seq, url_print = $3 AND $3 <> '' FROM ops_job_items WHERE job_id=$1 AND seq < $2
			AND status IN ('ok', 'checking', 'scheduled', 'rolled', 'valid')
			AND ((url_print = $3 AND $3 <> '') OR (text_key = $4 AND $4 <> '')) ORDER BY seq LIMIT 1`, j.ID, it.seq, link, text).Scan(&seq, &sameLink)
		if err == nil {
			by := "text" // the address may differ (review bea0966 B54b-18)
			if sameLink {
				by = "url"
			}
			return a.opsItemDone(ctx, j.ID, it.seq, "duplicate", nil, nil,
				opsErrJSON(ErrD(http.StatusConflict, "DUPLICATE", "the same as an earlier item of the batch", map[string]any{"by": by, "kind": "job_item", "seq": seq})), "", "")
		}
		if !isNoRows(err) {
			return err
		}
	}
	if j.ValidateOnly {
		err := a.opsCheckPost(ctx, key, in)
		return a.opsItemResult(ctx, j.ID, it.seq, err, "valid", nil, nil, link, text)
	}
	rolled := false
	for range opsRollDays + 1 {
		saved, err := a.opsCreatePost(ctx, key, in, j.ID)
		var no *Error
		if errors.As(err, &no) && no.Code == "OPS_LIMIT" && opsDayFull(no) {
			// the day is full: the next one, at the same time (YY40)
			base := time.Now()
			if in.PublishAt != nil {
				base = *in.PublishAt
			}
			next := base.Add(24 * time.Hour)
			if next.After(time.Now().Add(opsPublishMax)) {
				return a.opsItemResult(ctx, j.ID, it.seq, err, "", nil, nil, link, text)
			}
			in.PublishAt, rolled = &next, true
			continue
		}
		if err != nil {
			return a.opsItemResult(ctx, j.ID, it.seq, err, "", nil, nil, link, text)
		}
		status := "ok"
		switch saved.Status {
		case "scheduled":
			status = map[bool]string{true: "rolled", false: "scheduled"}[rolled]
		case "pending", "checking", "preparing":
			status = "checking"
		}
		id := saved.ID
		return a.opsItemDone(ctx, j.ID, it.seq, status, &id, in.PublishAt, nil, link, text)
	}
	return a.opsItemResult(ctx, j.ID, it.seq, errOpsLimit("city_post_day", 0), "", nil, nil, link, text)
}

// opsDayFull: a refusal because the day is full, which a later day takes.
func opsDayFull(e *Error) bool {
	d, _ := e.Details.(map[string]any)
	l, _ := d["limit"].(string)
	return l == "account_post_day" || l == "city_post_day"
}

// opsItemResult keeps an item's result from what writing it answered.
func (a *App) opsItemResult(ctx context.Context, jobID int64, seq int, err error, okStatus string, postID *int64, at *time.Time, link, text string) error {
	var no *Error
	switch {
	case err == nil:
		return a.opsItemDone(ctx, jobID, seq, okStatus, postID, at, nil, link, text)
	case errors.As(err, &no) && no.Code == errOpsOff.Code:
		// switched off in the middle: this one waits with the rest
		return err
	case errors.As(err, &no) && no.Code == "DUPLICATE":
		return a.opsItemDone(ctx, jobID, seq, "duplicate", nil, nil, opsErrJSON(no), "", "")
	case errors.As(err, &no):
		return a.opsItemDone(ctx, jobID, seq, "refused", nil, nil, opsErrJSON(no), "", "")
	}
	return err
}

// opsJobYpItem puts one of the directory's entries in, or checks it: the
// same as one there waits in 黄页 › 导入 (duplicate), one whose category is
// looked at first waits for a person (checking).
func (a *App) opsJobYpItem(ctx context.Context, key *OpsKey, j *OpsJob, it opsJobItemRow) error {
	var in OpsYpIn
	if err := json.Unmarshal(it.input, &in); err != nil {
		return a.opsItemDone(ctx, j.ID, it.seq, "refused", nil, nil, opsErrJSON(ErrValidation("the item is not an entry")), "", "")
	}
	if j.ValidateOnly {
		return a.opsItemResult(ctx, j.ID, it.seq, a.opsCheckYp(ctx, key, in), "valid", nil, nil, "", "")
	}
	seq := it.seq
	saved, err := a.opsCreateYp(ctx, key, in, j.ID, &seq)
	if err != nil {
		return a.opsItemResult(ctx, j.ID, it.seq, err, "", nil, nil, "", "")
	}
	status := "ok"
	if saved.Status == "review" {
		status = "checking"
	}
	return a.opsItemKeep(ctx, `UPDATE ops_job_items SET status=$3, object_id=$4, code=$5, at=now() WHERE job_id=$1 AND seq=$2`,
		j.ID, it.seq, status, saved.ID, saved.Code)
}

// opsJobLeadItem pushes one of the news's leads, or checks it: one whose
// address the inbox has is a duplicate.
func (a *App) opsJobLeadItem(ctx context.Context, key *OpsKey, j *OpsJob, it opsJobItemRow) error {
	var in OpsNewsLeadIn
	if err := json.Unmarshal(it.input, &in); err != nil {
		return a.opsItemDone(ctx, j.ID, it.seq, "refused", nil, nil, opsErrJSON(ErrValidation("the item is not a lead")), "", "")
	}
	if j.ValidateOnly {
		return a.opsItemResult(ctx, j.ID, it.seq, a.opsCheckLead(ctx, in), "valid", nil, nil, "", "")
	}
	if j.pool == nil {
		var err error
		if j.pool, err = a.newsLeadPool(ctx, a.DB); err != nil {
			return err
		}
	}
	out, err := a.opsPushLead(ctx, key, in, j.pool)
	if err != nil {
		return a.opsItemResult(ctx, j.ID, it.seq, err, "", nil, nil, "", "")
	}
	return a.opsItemKeep(ctx, `UPDATE ops_job_items SET status='ok', object_id=$3, code=$4, at=now() WHERE job_id=$1 AND seq=$2`,
		j.ID, it.seq, out.LeadID, out.Status)
}

func (a *App) opsItemDone(ctx context.Context, jobID int64, seq int, status string, postID *int64, at *time.Time, errJSON []byte, link, text string) error {
	return a.opsItemKeep(ctx, `UPDATE ops_job_items SET status=$3, post_id=$4, publish_at=$5, error=$6, at=now(), url_print=$7, text_key=$8
		WHERE job_id=$1 AND seq=$2`, jobID, seq, status, postID, at, errJSON, link, text)
}

// opsNotKept: what came of an item could not be kept.
type opsNotKept struct{ error }

func (e *opsNotKept) Unwrap() error { return e.error }

// opsItemKeep keeps what came of an item, in a time of its own: the item
// may have used all of its four minutes, and one written is not to be said
// refused (review 1184f67 B52b-5).
func (a *App) opsItemKeep(ctx context.Context, sql string, args ...any) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if _, err := a.DB.Exec(ctx, sql, args...); err != nil {
		return &opsNotKept{err}
	}
	return nil
}
