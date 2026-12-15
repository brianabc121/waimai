package app

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Daily checklists, the third batch (docs/CHECKLIST_DESIGN.md §9.3–9.5, §10):
// what looks wrong about an item done (flagged, never stopped), items done by
// scanning a code where they are done, items done offline and sent later,
// the records with their export, the numbers, and several stores at once.

const (
	// farther than this from the store is "not in the store", unless the
	// store says otherwise
	ckAwayDefault = 300
	// "太快": this many items done by one person within a minute
	ckFastN = 8
	// "数字一样": the same number this many times running
	ckSameNumberN = 7
	// "不是现拍": the picture was shot this long before it was sent
	ckLiveWindow = 5 * time.Minute
	// "同一张照片": at most this many of the 64 bits differ, among the
	// item's photos of the last 30 days
	ckSamePhotoBits = 3
	// an item done offline is taken up to this long after, with the phone's
	// clock at most this far ahead of the server's (§7.7)
	ckOfflineMax = 2 * time.Hour
	ckClockSkew  = 2 * time.Minute
	// the records and the numbers cover at most this many days
	ckRangeMax = 92
	// the records list at most this many times; the Excel takes more
	// (review 5b80f72 B30-8: 92 days of a busy store are well over 500)
	ckRecordsMax = 500
	ckExportMax  = 20000
	// photos per page of the photo wall
	ckWallPage = 30
)

var errCkOffline = Err(http.StatusUnprocessableEntity, "OFFLINE_TOO_OLD", "done offline too long ago or the phone's clock is off: do it again with signal")

// ckFlagNames are the flags, in the order they are shown.
var ckFlagNames = []string{"away", "no_pos", "fast", "same_photo", "not_live", "same_number", "offline"}

// suspicious says whether some flag is more than "sent later".
func suspicious(flags []string) bool {
	for _, f := range flags {
		if f != "offline" {
			return true
		}
	}
	return false
}

// newScanCode is a scan item's code: eight letters and digits, without the
// ones read wrong (0/O, 1/I).
func newScanCode() string {
	const abc = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = abc[int(b[i])%len(abc)]
	}
	return string(b)
}

// ---- what looks wrong (§10) ----

// flagMark notes what looks wrong about an item just done: away from the
// store, no position, too fast, the same number again, and what its photos
// say. Nothing is stopped; only managers see it.
func flagMark(ctx context.Context, tx pgx.Tx, m *ckMarkRow, markID, userID int64, in CkMarkInput, dist *int, value *float64, when time.Time) error {
	flags := []string{}
	if in.Offline {
		flags = append(flags, "offline")
	}
	if in.Via == "work" {
		if in.Pos == nil {
			flags = append(flags, "no_pos")
		} else if dist != nil {
			var away int
			if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT away_m FROM checklist_settings WHERE branch_id=$1), $2)`,
				m.branchID, ckAwayDefault).Scan(&away); err != nil {
				return err
			}
			if *dist > away {
				flags = append(flags, "away")
			}
		}
	}
	var photo []string
	if err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT DISTINCT f FROM checklist_photos p, unnest(p.flags) f
		WHERE p.mark_id=$1 AND p.purged_at IS NULL ORDER BY 1)`, markID).Scan(&photo); err != nil {
		return err
	}
	flags = append(flags, photo...)
	if value != nil && m.itemID != nil {
		var n, same int
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE value = $3) FROM (SELECT value FROM checklist_marks
			WHERE item_id=$1 AND id <> $2 AND status='done' AND value IS NOT NULL ORDER BY done_at DESC LIMIT $4) x`,
			*m.itemID, markID, *value, ckSameNumberN-1).Scan(&n, &same); err != nil {
			return err
		}
		if n == ckSameNumberN-1 && same == n {
			flags = append(flags, "same_number")
		}
	}
	if !in.Offline {
		// this one and the ones just before it, all of them
		const recent = `FROM checklist_runs r WHERE r.id = m.run_id AND r.branch_id=$1 AND m.done_by=$2 AND m.status='done'
			AND NOT m.offline AND m.done_at > $3::timestamptz - interval '1 minute' AND m.done_at <= $3`
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM checklist_marks m, checklist_runs r WHERE r.id = m.run_id AND r.branch_id=$1
			AND m.done_by=$2 AND m.status='done' AND NOT m.offline AND m.done_at > $3::timestamptz - interval '1 minute' AND m.done_at <= $3`,
			m.branchID, userID, when).Scan(&n); err != nil {
			return err
		}
		if n >= ckFastN {
			flags = append(flags, "fast")
			if _, err := tx.Exec(ctx, `UPDATE checklist_marks m SET flags = array_append(m.flags, 'fast') `+recent+`
				AND m.id <> $4 AND NOT ('fast' = ANY(m.flags))`, m.branchID, userID, when, markID); err != nil {
				return err
			}
		}
	}
	if len(flags) == 0 {
		return nil
	}
	slices.SortFunc(flags, func(a, b string) int { return slices.Index(ckFlagNames, a) - slices.Index(ckFlagNames, b) })
	_, err := tx.Exec(ctx, `UPDATE checklist_marks SET flags=$2 WHERE id=$1`, markID, slices.Compact(flags))
	return err
}

// photoFlags says what looks wrong about a photo: shot well before it was
// sent (and not from an album the item allows), or nearly the same picture
// as one of the item's photos of the last 30 days.
func photoFlags(ctx context.Context, tx pgx.Tx, m *ckMarkRow, markID int64, meta CkPhotoMeta, albumOK bool, now time.Time) ([]string, error) {
	flags := []string{}
	if meta.ShotAt != nil && !(meta.Album && albumOK) && now.Sub(*meta.ShotAt) > ckLiveWindow {
		flags = append(flags, "not_live")
	}
	if meta.PHash != nil && m.itemID != nil {
		var same bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM checklist_photos p JOIN checklist_marks x ON x.id = p.mark_id
			WHERE x.item_id=$1 AND p.mark_id <> $2 AND p.phash IS NOT NULL AND p.created_at > $4::timestamptz - interval '30 days'
			AND bit_count((p.phash # $3)::bit(64)) <= $5)`, *m.itemID, markID, *meta.PHash, now, ckSamePhotoBits).Scan(&same); err != nil {
			return nil, err
		}
		if same {
			flags = append(flags, "same_photo")
		}
	}
	return flags, nil
}

// hideFlags keeps what looks wrong from the people doing the items: they
// see "the manager will look at it", not which rule (§10).
func hideFlags(u *User, branchID int64, runs []*CkRun) {
	if mayManageChecklists(u, branchID) || u.Can(branchID, PermChecklistView) {
		return
	}
	for _, r := range runs {
		for i := range r.Marks {
			m := &r.Marks[i]
			m.Watched = suspicious(m.Flags)
			m.Flags = nil
		}
	}
}

// ---- scanning (§5.4) ----

var errCkScanNothing = Err(http.StatusNotFound, "NOTHING_TO_SCAN", "nothing of this code is to be done now")

// CkScanned is the item a scan did.
type CkScanned struct {
	RunID  int64 `json:"run_id"`
	MarkID int64 `json:"mark_id"`
}

// ScanChecklist does the item whose code was scanned where it is done: the
// first of its items open now that the person may do.
func (a *App) ScanChecklist(ctx context.Context, u *User, branchID int64, code string, pos *LatLng, now time.Time) (*CkScanned, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 8 {
		return nil, ErrNotFound
	}
	var itemID, checklistID int64
	err := a.DB.QueryRow(ctx, `SELECT i.id, i.checklist_id FROM checklist_items i JOIN checklist_branches cb ON cb.checklist_id = i.checklist_id
		WHERE i.scan_code=$1 AND cb.branch_id=$2 AND i.deleted_at IS NULL`, code, branchID).Scan(&itemID, &checklistID)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	type cand struct {
		run, mark int64
		user      *int64
		starts    time.Time
	}
	var cands []cand
	err = rowsEach(ctx, a.DB, `SELECT r.id, m.id, r.user_id, r.starts_at FROM checklist_marks m JOIN checklist_runs r ON r.id = m.run_id
		WHERE m.item_id=$1 AND r.branch_id=$2 AND r.status='open' AND m.status IN ('todo', 'redo') AND r.closes_at > $3
			AND r.starts_at <= $3 + interval '1 day'
		ORDER BY r.starts_at, m.due_at, m.id`, []any{itemID, branchID, now}, func(row pgx.Rows) error {
		var c cand
		if err := row.Scan(&c.run, &c.mark, &c.user, &c.starts); err != nil {
			return err
		}
		cands = append(cands, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	notYet := false
	for _, c := range cands {
		ok, err := mayDoRun(ctx, a.DB, u, branchID, checklistID, c.user)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if c.starts.After(now) {
			notYet = true
			continue
		}
		if _, err := a.DoChecklistMark(ctx, u, c.mark, CkMarkInput{Pos: pos, Via: "work", scanned: true}, now); err != nil {
			return nil, err
		}
		return &CkScanned{RunID: c.run, MarkID: c.mark}, nil
	}
	if notYet {
		return nil, errCkNotYet
	}
	return nil, errCkScanNothing
}

// ---- the records (§9.3) ----

// CkRecordFilter picks the times of the records.
type CkRecordFilter struct {
	From, To string
	ListID   int64
	UserID   int64
	// State: late, missed, abnormal, redo, flagged, skipped, offline
	State string
}

// CkRecord is one time in the records.
type CkRecord struct {
	*CkRun
	// Redo: items sent back; Flagged: items that look wrong; Offline: sent later
	Redo    int `json:"redo"`
	Flagged int `json:"flagged"`
	Offline int `json:"offline"`
	Skipped int `json:"skipped"`
}

// CkRecords is the "records" tab.
type CkRecords struct {
	From     string        `json:"from"`
	To       string        `json:"to"`
	Timezone string        `json:"timezone"`
	Records  []CkRecord    `json:"records"`
	People   []ckPersonRef `json:"people"`
	Lists    []ckListRef   `json:"lists"`
	// More: there were more than could be listed
	More bool `json:"more"`
}

// ckRange reads a range of days: by default the last week up to today.
func ckRange(b *ckBranch, from, to string, now time.Time, defDays int) (string, string, error) {
	today := b.today(now)
	if to == "" {
		to = today.Format("2006-01-02")
	}
	end, err := time.Parse("2006-01-02", to)
	if err != nil {
		return "", "", ErrValidation("to must be a date")
	}
	if from == "" {
		from = end.AddDate(0, 0, -(defDays - 1)).Format("2006-01-02")
	}
	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		return "", "", ErrValidation("from must be a date")
	}
	if start.After(end) {
		return "", "", ErrValidation("from is after to")
	}
	if end.Sub(start) > ckRangeMax*24*time.Hour {
		return "", "", ErrValidation("at most 92 days at a time")
	}
	return from, to, nil
}

// ckRecordWhere is the filter as SQL over checklist_runs r.
func ckRecordWhere(f CkRecordFilter, branchID int64) (string, []any, error) {
	where := `r.branch_id=$1 AND r.day BETWEEN $2::date AND $3::date AND ($4::bigint = 0 OR r.checklist_id=$4)
		AND ($5::bigint = 0 OR r.user_id=$5 OR (r.user_id IS NULL AND $5 = ANY(r.assignees))
			OR EXISTS (SELECT 1 FROM checklist_marks m WHERE m.run_id = r.id AND m.done_by=$5))`
	args := []any{branchID, f.From, f.To, f.ListID, f.UserID}
	has := func(cond string) string {
		return ` AND EXISTS (SELECT 1 FROM checklist_marks m WHERE m.run_id = r.id AND ` + cond + `)`
	}
	switch f.State {
	case "":
	case "late":
		where += ` AND (r.status='late' OR (r.status='open' AND r.due_at < now()))`
	case "missed":
		where += ` AND r.status='missed'`
	case "skipped":
		where += ` AND (r.status='skipped'` + strings.Replace(has(`m.status='skipped'`), " AND", " OR", 1) + `)`
	case "abnormal":
		where += has(`m.abnormal`)
	case "redo":
		where += has(`m.review='redo'`)
	case "flagged":
		where += has(`m.flags <> '{}' AND NOT (m.flags <@ ARRAY['offline'])`)
	case "offline":
		where += has(`m.offline`)
	default:
		return "", nil, ErrValidation("unknown state")
	}
	return where, args, nil
}

// ChecklistRecords lists the times of a range of days, newest first.
func (a *App) ChecklistRecords(ctx context.Context, branchID int64, f CkRecordFilter, now time.Time) (*CkRecords, error) {
	return a.checklistRecords(ctx, branchID, f, now, ckRecordsMax)
}

func (a *App) checklistRecords(ctx context.Context, branchID int64, f CkRecordFilter, now time.Time, max int) (*CkRecords, error) {
	b, err := loadCkBranch(ctx, a.DB, branchID)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if f.From, f.To, err = ckRange(b, f.From, f.To, now, 7); err != nil {
		return nil, err
	}
	where, args, err := ckRecordWhere(f, branchID)
	if err != nil {
		return nil, err
	}
	runs, err := scanRuns(ctx, a.DB, now, where, args...)
	if err != nil {
		return nil, err
	}
	out := &CkRecords{From: f.From, To: f.To, Timezone: b.loc.String(), Records: []CkRecord{}, People: []ckPersonRef{}, Lists: []ckListRef{}}
	slices.Reverse(runs)
	if len(runs) > max {
		runs, out.More = runs[:max], true
	}
	idx := map[int64]int{}
	for i, r := range runs {
		idx[r.ID] = i
		out.Records = append(out.Records, CkRecord{CkRun: r})
	}
	err = rowsEach(ctx, a.DB, `SELECT m.run_id, count(*) FILTER (WHERE m.review='redo'),
			count(*) FILTER (WHERE m.flags <> '{}' AND NOT (m.flags <@ ARRAY['offline'])), count(*) FILTER (WHERE m.offline),
			count(*) FILTER (WHERE m.status='skipped')
		FROM checklist_marks m WHERE m.run_id = ANY($1) GROUP BY m.run_id`, []any{runIDs(runs)}, func(row pgx.Rows) error {
		var id int64
		var redo, flagged, offline, skipped int
		if err := row.Scan(&id, &redo, &flagged, &offline, &skipped); err != nil {
			return err
		}
		if i, ok := idx[id]; ok {
			x := &out.Records[i]
			x.Redo, x.Flagged, x.Offline, x.Skipped = redo, flagged, offline, skipped
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out.People, err = ckNames(ctx, a.DB, branchID, runs); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT c.id, c.name, c.icon FROM checklists c
		WHERE EXISTS (SELECT 1 FROM checklist_branches cb WHERE cb.checklist_id = c.id AND cb.branch_id=$1) ORDER BY c.status DESC, c.id`,
		[]any{branchID}, func(row pgx.Rows) error {
			var l ckListRef
			if err := row.Scan(&l.ID, &l.Name, &l.Icon); err != nil {
				return err
			}
			out.Lists = append(out.Lists, l)
			return nil
		})
	return out, err
}

// ckNames are the names of the people of some times, the store's people
// first and anyone gone since after them.
func ckNames(ctx context.Context, q Querier, branchID int64, runs []*CkRun) ([]ckPersonRef, error) {
	people, err := ckPeople(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	out := []ckPersonRef{}
	seen := map[int64]bool{}
	for _, p := range people {
		seen[p.ID] = true
		out = append(out, ckPersonRef{ID: p.ID, Name: p.Name, Role: p.Role})
	}
	var gone []int64
	for _, r := range runs {
		ids := append(append([]int64{}, r.Assignees...), r.Doers...)
		if r.UserID != nil {
			ids = append(ids, *r.UserID)
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				gone = append(gone, id)
			}
		}
	}
	if len(gone) == 0 {
		return out, nil
	}
	err = rowsEach(ctx, q, `SELECT id, display_name FROM users WHERE id = ANY($1) ORDER BY id`, []any{gone}, func(row pgx.Rows) error {
		var p ckPersonRef
		if err := row.Scan(&p.ID, &p.Name); err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	return out, err
}

// ChecklistRun is one time with its items, for the back office.
func (a *App) ChecklistRun(ctx context.Context, branchID, runID int64, now time.Time) (*CkRun, error) {
	runs, err := scanRuns(ctx, a.DB, now, `r.id=$1 AND r.branch_id=$2`, runID, branchID)
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		return nil, ErrNotFound
	}
	if err := loadMarks(ctx, a.DB, now, 0, runs); err != nil {
		return nil, err
	}
	return runs[0], nil
}

// CkWall is a page of the photo wall.
type CkWall struct {
	Photos []CkWallPhoto `json:"photos"`
	More   bool          `json:"more"`
}

// CkWallPhoto is one photo of the wall, with what its item says.
type CkWallPhoto struct {
	CkPhotoRef
	Day    string   `json:"day"`
	Flags  []string `json:"flags"`
	Review string   `json:"review"`
	Status string   `json:"status"` // the item's
}

// ChecklistWall is the photo wall of a range of days: 30 a page, newest first.
func (a *App) ChecklistWall(ctx context.Context, branchID int64, f CkRecordFilter, page int, now time.Time) (*CkWall, error) {
	b, err := loadCkBranch(ctx, a.DB, branchID)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if f.From, f.To, err = ckRange(b, f.From, f.To, now, 7); err != nil {
		return nil, err
	}
	where, args, err := ckRecordWhere(f, branchID)
	if err != nil {
		return nil, err
	}
	if page < 1 {
		page = 1
	}
	args = append(args, ckWallPage+1, (page-1)*ckWallPage)
	out := &CkWall{Photos: []CkWallPhoto{}}
	err = rowsEach(ctx, a.DB, `SELECT p.id, r.id, m.id, r.name, m.name, COALESCE(u.display_name, ''), COALESCE(p.taken_at, p.created_at),
			m.distance_m, r.day::text, (SELECT ARRAY(SELECT DISTINCT f FROM unnest(m.flags || p.flags) f WHERE f <> 'offline' ORDER BY 1)),
			m.review, m.status
		FROM checklist_photos p JOIN checklist_marks m ON m.id = p.mark_id JOIN checklist_runs r ON r.id = m.run_id
		LEFT JOIN users u ON u.id = p.user_id
		WHERE `+where+` AND ($5 = 0 OR p.user_id=$5) AND p.purged_at IS NULL
		ORDER BY p.id DESC LIMIT $6 OFFSET $7`, args, func(row pgx.Rows) error {
		var p CkWallPhoto
		if err := row.Scan(&p.ID, &p.RunID, &p.MarkID, &p.List, &p.Item, &p.By, &p.TakenAt, &p.Distance, &p.Day, &p.Flags,
			&p.Review, &p.Status); err != nil {
			return err
		}
		out.Photos = append(out.Photos, p)
		return nil
	})
	if len(out.Photos) > ckWallPage {
		out.Photos, out.More = out.Photos[:ckWallPage], true
	}
	return out, err
}

// CkExportRow is one item of the export (§9.3: one item a row).
type CkExportRow struct {
	Day, List, Starts, Item, Status, By, At string
	LateMin                                 int
	Answer, Fix, Text                       string
	Photos                                  int
	Distance                                *int
	Via                                     string
	Flags                                   []string
	Review, ReviewNote                      string
	RunID                                   int64
}

// CkExport is the Excel of the records: the range it covers (the default
// one when none was asked) and whether it stopped short (More, at Max times).
type CkExport struct {
	From, To string
	Rows     []CkExportRow
	More     bool
	Max      int
}

// ChecklistExport is the records of a range, an item a row, for Excel.
func (a *App) ChecklistExport(ctx context.Context, branchID int64, f CkRecordFilter, now time.Time) (*CkExport, error) {
	recs, err := a.checklistRecords(ctx, branchID, f, now, ckExportMax)
	if err != nil {
		return nil, err
	}
	rows, err := a.checklistExportRows(ctx, recs, now)
	if err != nil {
		return nil, err
	}
	return &CkExport{From: recs.From, To: recs.To, Rows: rows, More: recs.More, Max: ckExportMax}, nil
}

func (a *App) checklistExportRows(ctx context.Context, recs *CkRecords, now time.Time) ([]CkExportRow, error) {
	runs := make([]*CkRun, 0, len(recs.Records))
	for _, r := range recs.Records {
		runs = append(runs, r.CkRun)
	}
	if err := loadMarks(ctx, a.DB, now, 0, runs); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(recs.Timezone)
	if err != nil {
		loc = time.UTC
	}
	hm := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.In(loc).Format("15:04")
	}
	out := []CkExportRow{}
	for _, r := range runs {
		for _, m := range r.Marks {
			x := CkExportRow{Day: r.Day, List: r.Name, Starts: hm(&r.StartsAt), Item: m.Name, Status: m.State, By: m.DoneByName,
				At: hm(m.DoneAt), LateMin: m.LateMin, Fix: m.Fix, Text: m.Text, Photos: len(m.Photos) + m.Purged,
				Distance: m.Distance, Via: m.Via, Flags: m.Flags, Review: m.Review, ReviewNote: m.ReviewNote, RunID: r.ID}
			if r.Status == "skipped" {
				x.Status = "skipped"
			}
			switch {
			case m.Value != nil:
				x.Answer = withUnit(*m.Value, m.Unit)
			case m.OK != nil && *m.OK:
				x.Answer = "ok"
			case m.OK != nil:
				x.Answer = "abnormal"
			}
			if m.Offline && !slices.Contains(x.Flags, "offline") {
				x.Flags = append(x.Flags, "offline")
			}
			out = append(out, x)
		}
	}
	return out, nil
}

// ---- the numbers (§9.4) ----

// CkPersonStat is one person's numbers.
type CkPersonStat struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Should: items they did or that were missed in a time sent to them
	Should   int `json:"should"`
	Done     int `json:"done"`
	OnTime   int `json:"on_time"`
	Late     int `json:"late"`
	LateAvg  int `json:"late_avg"` // minutes, of those done late
	Missed   int `json:"missed"`
	Abnormal int `json:"abnormal"`
	Redo     int `json:"redo"`
	Flagged  int `json:"flagged"`
	// Rate: done on time of Should, in per cent (nil: nothing to do)
	Rate *int `json:"rate"`
}

// CkListStat is one checklist's days.
type CkListStat struct {
	ID     int64       `json:"id"`
	Name   string      `json:"name"`
	Icon   string      `json:"icon"`
	Days   []CkDayCell `json:"days"`
	Rate   *int        `json:"rate"`
	Missed int         `json:"missed"` // times missed
}

// CkDayCell is a checklist on a day: items done of those due, in per cent.
type CkDayCell struct {
	Day    string `json:"day"`
	Rate   *int   `json:"rate"`
	Missed int    `json:"missed"` // times missed
	Off    bool   `json:"off"`    // not done that day (skipped, shut)
}

// CkHourStat is an hour of the day, by when the items were due.
type CkHourStat struct {
	Hour   int `json:"hour"`
	Due    int `json:"due"`
	Late   int `json:"late"`
	Missed int `json:"missed"`
}

// CkStats is the "numbers" tab.
type CkStats struct {
	From     string         `json:"from"`
	To       string         `json:"to"`
	Days     []string       `json:"days"`
	Totals   CkPersonStat   `json:"totals"`
	People   []CkPersonStat `json:"people"`
	Lists    []CkListStat   `json:"lists"`
	Hours    []CkHourStat   `json:"hours"`
	Timezone string         `json:"timezone"`
}

func pct(n, of int) *int {
	if of == 0 {
		return nil
	}
	v := (n*100 + of/2) / of
	return &v
}

// ChecklistStats works out the numbers of a range of days. Only the items
// whose time is over count: done (on time or late) or missed; skipped and
// shut days do not. A shared time's item missed counts for everyone it was
// sent to (§9.4). Numbers to look at, not to pay by (§19).
func (a *App) ChecklistStats(ctx context.Context, branchID int64, from, to string, now time.Time) (*CkStats, error) {
	b, err := loadCkBranch(ctx, a.DB, branchID)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if from, to, err = ckRange(b, from, to, now, 7); err != nil {
		return nil, err
	}
	out := &CkStats{From: from, To: to, Days: []string{}, People: []CkPersonStat{}, Lists: []CkListStat{}, Hours: []CkHourStat{},
		Timezone: b.loc.String()}
	start, _ := time.Parse("2006-01-02", from)
	end, _ := time.Parse("2006-01-02", to)
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		out.Days = append(out.Days, d.Format("2006-01-02"))
	}
	type row struct {
		runID, list       int64
		day, name, icon   string
		runStatus, status string
		runUser, doneBy   *int64
		assignees         []int64
		late              int
		abnormal, flagged bool
		review            string
		due               time.Time
	}
	var rows []row
	err = rowsEach(ctx, a.DB, `SELECT r.id, r.checklist_id, r.day::text, r.name, r.icon, r.status, m.status, r.user_id, m.done_by,
			r.assignees, m.late_min, m.abnormal, m.flags <> '{}' AND NOT (m.flags <@ ARRAY['offline']), m.review, m.due_at
		FROM checklist_runs r JOIN checklist_marks m ON m.run_id = r.id
		WHERE r.branch_id=$1 AND r.day BETWEEN $2::date AND $3::date AND r.starts_at <= $4
		ORDER BY r.starts_at, r.id, m.sort, m.id`, []any{branchID, from, to, now}, func(x pgx.Rows) error {
		var r row
		if err := x.Scan(&r.runID, &r.list, &r.day, &r.name, &r.icon, &r.runStatus, &r.status, &r.runUser, &r.doneBy, &r.assignees,
			&r.late, &r.abnormal, &r.flagged, &r.review, &r.due); err != nil {
			return err
		}
		rows = append(rows, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	people := map[int64]*CkPersonStat{}
	person := func(id int64) *CkPersonStat {
		if p := people[id]; p != nil {
			return p
		}
		p := &CkPersonStat{ID: id}
		people[id] = p
		return p
	}
	lateSum := map[int64]int{}
	totLate := 0
	type cellKey struct {
		list int64
		day  string
	}
	cells := map[cellKey]*[3]int{} // done, counted, off
	lists := map[int64]*CkListStat{}
	var listOrder []int64
	runMissed := map[int64]bool{}
	hours := map[int]*CkHourStat{}
	for _, r := range rows {
		if lists[r.list] == nil {
			lists[r.list] = &CkListStat{ID: r.list, Name: r.name, Icon: r.icon, Days: []CkDayCell{}}
			listOrder = append(listOrder, r.list)
		}
		k := cellKey{r.list, r.day}
		if cells[k] == nil {
			cells[k] = &[3]int{}
		}
		if r.runStatus == "skipped" || r.status == "skipped" {
			if r.runStatus == "skipped" {
				cells[k][2]++
			}
			continue
		}
		done, missed := r.status == "done", r.status == "missed" || (r.runStatus == "missed" && r.status != "done")
		if !done && !missed {
			continue // its time is not over yet
		}
		cells[k][1]++
		h := r.due.In(b.loc).Hour()
		if hours[h] == nil {
			hours[h] = &CkHourStat{Hour: h}
		}
		hours[h].Due++
		t := &out.Totals
		t.Should++
		if done {
			cells[k][0]++
			t.Done++
			if r.late > 0 {
				t.Late++
				totLate += r.late
				hours[h].Late++
			} else {
				t.OnTime++
			}
			if r.abnormal {
				t.Abnormal++
			}
			if r.review == "redo" {
				t.Redo++
			}
			if r.flagged {
				t.Flagged++
			}
			if r.doneBy != nil {
				p := person(*r.doneBy)
				p.Should++
				p.Done++
				if r.late > 0 {
					p.Late++
					lateSum[p.ID] += r.late
				} else {
					p.OnTime++
				}
				if r.abnormal {
					p.Abnormal++
				}
				if r.review == "redo" {
					p.Redo++
				}
				if r.flagged {
					p.Flagged++
				}
			}
			continue
		}
		t.Missed++
		hours[h].Missed++
		runMissed[r.runID] = true
		who := r.assignees
		if r.runUser != nil {
			who = []int64{*r.runUser}
		}
		for _, id := range who {
			p := person(id)
			p.Should++
			p.Missed++
		}
	}
	for id := range runMissed {
		for _, r := range rows {
			if r.runID == id {
				lists[r.list].Missed++
				break
			}
		}
	}
	for _, id := range listOrder {
		l := lists[id]
		done, counted := 0, 0
		for _, d := range out.Days {
			c := CkDayCell{Day: d}
			if x := cells[cellKey{id, d}]; x != nil {
				c.Rate = pct(x[0], x[1])
				c.Off = x[1] == 0 && x[2] > 0
				done += x[0]
				counted += x[1]
			}
			l.Days = append(l.Days, c)
		}
		for runID := range runMissed {
			for _, r := range rows {
				if r.runID == runID && r.list == id {
					for i := range l.Days {
						if l.Days[i].Day == r.day {
							l.Days[i].Missed++
						}
					}
					break
				}
			}
		}
		l.Rate = pct(done, counted)
		out.Lists = append(out.Lists, *l)
	}
	names := map[int64]string{}
	ids := make([]int64, 0, len(people))
	for id := range people {
		ids = append(ids, id)
	}
	if len(ids) > 0 {
		if err := rowsEach(ctx, a.DB, `SELECT id, display_name FROM users WHERE id = ANY($1)`, []any{ids}, func(x pgx.Rows) error {
			var id int64
			var n string
			if err := x.Scan(&id, &n); err != nil {
				return err
			}
			names[id] = n
			return nil
		}); err != nil {
			return nil, err
		}
	}
	for _, p := range people {
		p.Name = names[p.ID]
		if p.Late > 0 {
			p.LateAvg = (lateSum[p.ID] + p.Late/2) / p.Late
		}
		p.Rate = pct(p.OnTime, p.Should)
		out.People = append(out.People, *p)
	}
	sort.SliceStable(out.People, func(i, j int) bool {
		x, y := out.People[i], out.People[j]
		if x.Should != y.Should {
			return x.Should > y.Should
		}
		return x.Name < y.Name
	})
	if out.Totals.Late > 0 {
		out.Totals.LateAvg = (totLate + out.Totals.Late/2) / out.Totals.Late
	}
	out.Totals.Rate = pct(out.Totals.OnTime, out.Totals.Should)
	for h := 0; h < 24; h++ {
		if x := hours[h]; x != nil {
			out.Hours = append(out.Hours, *x)
		}
	}
	return out, nil
}

// ---- several stores (§9.5) ----

// CkStoreRow is one store's today.
type CkStoreRow struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Counts   CkCounts `json:"counts"`
	Rate     *int     `json:"rate"` // done of the items started, skipped left out
	Any      bool     `json:"any"`
	DayOff   bool     `json:"day_off"`
	Timezone string   `json:"timezone"`
}

// ChecklistStores is today in every store where the person sees the
// checklists: the owner's stores, or the ones a manager runs.
func (a *App) ChecklistStores(ctx context.Context, u *User, now time.Time) ([]CkStoreRow, error) {
	out := []CkStoreRow{}
	for _, r := range u.Roles {
		if !u.Can(r.BranchID, PermChecklistView) {
			continue
		}
		board, err := a.ChecklistBoard(ctx, r.BranchID, "", now)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
		}
		x := CkStoreRow{ID: r.BranchID, Name: r.BranchName, Counts: board.Counts, Any: board.Any, DayOff: board.DayOff != nil,
			Timezone: board.Timezone}
		x.Rate = pct(board.Counts.Done, board.Counts.Total-board.Counts.Skipped)
		out = append(out, x)
	}
	return out, nil
}
