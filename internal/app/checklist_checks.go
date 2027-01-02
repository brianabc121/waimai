package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The daily checklists' second batch (docs/CHECKLIST_DESIGN.md §7.4, §9.2,
// §6.3, §8.2): the manager hears of an abnormal answer at once, looks at
// what was done (fine, or do it again), lets an item or a whole time not be
// done, shuts a day; the owner gets a summary in the evening.

const (
	// a manager sends an item back to be done within this (§9.2)
	ckRedoDefault = 15
	ckRedoMax     = 240
	ckReasonMax   = 100
	// the owner's summary comes this long after closing, and not at night
	ckSummaryAfter = 30 * time.Minute
	ckQuietFrom    = 23
	ckQuietTo      = 7
	// days ahead a store can be shut
	ckDayOffAhead = 60
)

// fmtNum writes a number as people write it: 8.5, -18, 3.
func fmtNum(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func withUnit(v float64, unit string) string {
	if unit == "" {
		return fmtNum(v)
	}
	return fmtNum(v) + " " + unit
}

// rangeText writes a normal range: "0–5 °C", "≤ -18 °C", "≥ 3 份".
func rangeText(low, high *float64, unit string) string {
	u := ""
	if unit != "" {
		u = " " + unit
	}
	switch {
	case low != nil && high != nil:
		return fmtNum(*low) + "–" + fmtNum(*high) + u
	case low != nil:
		return "≥ " + fmtNum(*low) + u
	case high != nil:
		return "≤ " + fmtNum(*high) + u
	}
	return ""
}

// tellAbnormal tells the managers at work (or the owners) of an abnormal
// answer as it is given (§7.4, §8.2); a retest still out of range is told
// again, and is not retested again.
func (a *App) tellAbnormal(ctx context.Context, tx pgx.Tx, u *User, m *ckMarkRow, markID int64, value *float64, fix, text string,
	retestAt *time.Time, now time.Time) error {
	duty, err := ckOnDuty(ctx, tx, m.branchID, now)
	if err != nil {
		return err
	}
	bosses, err := ckBosses(ctx, tx, m.branchID, duty)
	if err != nil {
		return err
	}
	bosses = slices.DeleteFunc(bosses, func(id int64) bool { return id == u.ID })
	if len(bosses) == 0 {
		return nil
	}
	loc, err := time.LoadLocation(m.tz)
	if err != nil {
		loc = time.UTC
	}
	what := fix
	if text != "" {
		if what != "" {
			what += "，"
		}
		what += text
	}
	if what == "" {
		what = "📷"
	}
	run := &ckAlertRun{id: m.runID, checklistID: m.checklistID, branchID: m.branchID, name: m.runName, user: m.user, loc: loc,
		marks: []ckAlertMark{{id: markID, itemID: m.itemID, name: m.name, due: m.due}}}
	langs, err := deviceLangs(ctx, tx, bosses)
	if err != nil {
		return err
	}
	for _, boss := range bosses {
		tag, err := tx.Exec(ctx, `INSERT INTO checklist_alerts (run_id, mark_id, kind, user_id, at) VALUES ($1,$2,'abnormal',$3,$4)
			ON CONFLICT DO NOTHING`, m.runID, markID, boss, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		item := m.name
		if lang := langs[boss]; lang != "" && m.itemID != nil {
			names, err := a.ckAlertNames(ctx, lang, []ckAlert{{run: run, mark: &run.marks[0], kind: "abnormal", user: boss}})
			if err != nil {
				return err
			}
			if n, ok := names["checklist_item/"+strconv.FormatInt(*m.itemID, 10)]; ok {
				item = n
			}
		}
		msg := PushMessage{Tag: "checklist-abnormal", URL: "/merchant/checklists", TitleKey: "sys.push.ck.abnormal"}
		if m.retestOf != nil {
			msg.TitleKey = "sys.push.ck.abnormal_again"
		}
		msg.Args = []string{"item", item, "who", u.DisplayName, "fix", what}
		switch {
		case value != nil && retestAt != nil:
			msg.BodyKey = "sys.push.ck.abnormal_retest"
			msg.Args = append(msg.Args, "value", withUnit(*value, m.unit), "range", rangeText(m.low, m.high, m.unit),
				"at", retestAt.In(loc).Format("15:04"))
		case value != nil:
			msg.BodyKey = "sys.push.ck.abnormal_num"
			msg.Args = append(msg.Args, "value", withUnit(*value, m.unit), "range", rangeText(m.low, m.high, m.unit))
		default:
			msg.BodyKey = "sys.push.ck.abnormal_ok"
		}
		if err := enqueue(ctx, tx, "push", pushJob{UserID: boss, Message: msg}); err != nil {
			return err
		}
	}
	return nil
}

// ---- the manager's look (§9.2) ----

// CkReview is what the manager says of an item done: fine (OK), do it again
// (Redo, with a reason and the minutes to do it in), or a line (Note) on one
// missed.
type CkReview struct {
	OK      bool   `json:"ok"`
	Redo    bool   `json:"redo"`
	Reason  string `json:"reason"`
	Minutes int    `json:"minutes"`
	Note    string `json:"note"`
}

var errCkReview = Err(http.StatusConflict, "NOT_DONE", "only an item done can be looked at")

// errCkRunSkipped: the time is "not this time": nobody could redo an item
// of it (B18-8).
var errCkRunSkipped = Err(http.StatusConflict, "RUN_SKIPPED", "this time is marked not to be done: take that back first")

// ReviewChecklistMark is the manager's look at an item. Sent back, it is
// added again to its time, due in so many minutes, even after the time
// closed; the photos taken before stay (§9.2).
func (a *App) ReviewChecklistMark(ctx context.Context, u *User, branchID, markID int64, in CkReview, now time.Time) (int64, error) {
	in.Reason, in.Note = strings.TrimSpace(in.Reason), strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Reason) > ckReasonMax || utf8.RuneCountInString(in.Note) > ckReasonMax {
		return 0, ErrValidation("at most 100 characters")
	}
	if in.Minutes == 0 {
		in.Minutes = ckRedoDefault
	}
	if in.Minutes < 5 || in.Minutes > ckRedoMax {
		return 0, ErrValidation("redo within 5 to 240 minutes")
	}
	var runID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := lockMark(ctx, tx, markID)
		if err != nil {
			return err
		}
		if m.branchID != branchID {
			return ErrNotFound
		}
		runID = m.runID
		switch {
		case in.Redo:
			if m.status != "done" || m.review == "redo" {
				return errCkReview
			}
			if m.runStatus == "skipped" {
				return errCkRunSkipped
			}
			if in.Reason == "" {
				return ErrValidation("say why it is sent back")
			}
			if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET review='redo', review_by=$2, review_at=$3, review_note=$4 WHERE id=$1`,
				markID, u.ID, now, in.Reason); err != nil {
				return err
			}
			due := now.Add(time.Duration(in.Minutes) * time.Minute)
			if err := addFollowUp(ctx, tx, m, markID, "redo", now, due); err != nil {
				return err
			}
			if m.doneBy != nil {
				if err := a.tellRedo(ctx, tx, u, m, markID, *m.doneBy, in.Reason, in.Minutes, now); err != nil {
					return err
				}
			}
		case in.OK:
			if m.status != "done" || m.review == "redo" {
				return errCkReview
			}
			if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET review='ok', review_by=$2, review_at=$3, review_note=$4 WHERE id=$1`,
				markID, u.ID, now, in.Note); err != nil {
				return err
			}
		default:
			if m.status != "missed" || in.Note == "" {
				return ErrValidation("a line goes on an item missed")
			}
			if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET review_by=$2, review_at=$3, review_note=$4 WHERE id=$1`,
				markID, u.ID, now, in.Note); err != nil {
				return err
			}
		}
		action := map[bool]string{true: "checklist.redo", false: "checklist.review"}[in.Redo]
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, action, map[string]any{"mark_id": markID,
			"ok": in.OK, "reason": in.Reason, "note": in.Note}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	return runID, err
}

// tellRedo tells who did an item that it was sent back.
func (a *App) tellRedo(ctx context.Context, tx pgx.Tx, u *User, m *ckMarkRow, markID, to int64, reason string, minutes int, now time.Time) error {
	tag, err := tx.Exec(ctx, `INSERT INTO checklist_alerts (run_id, mark_id, kind, user_id, at) VALUES ($1,$2,'redo',$3,$4)
		ON CONFLICT DO NOTHING`, m.runID, markID, to, now)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	item := m.name
	langs, err := deviceLangs(ctx, tx, []int64{to})
	if err != nil {
		return err
	}
	if lang := langs[to]; lang != "" && m.itemID != nil {
		run := &ckAlertRun{id: m.runID, checklistID: m.checklistID, name: m.runName, marks: []ckAlertMark{{id: markID, itemID: m.itemID, name: m.name}}}
		names, err := a.ckAlertNames(ctx, lang, []ckAlert{{run: run, mark: &run.marks[0], kind: "redo", user: to}})
		if err != nil {
			return err
		}
		if n, ok := names["checklist_item/"+strconv.FormatInt(*m.itemID, 10)]; ok {
			item = n
		}
	}
	msg := PushMessage{Tag: "checklist-redo", URL: fmt.Sprintf("/work?tab=checklist&run=%d", m.runID),
		TitleKey: "sys.push.ck.redo", BodyKey: "sys.push.ck.redo_body",
		Args: []string{"who", u.DisplayName, "item", item, "reason", reason, "min", strconv.Itoa(minutes)}}
	return enqueue(ctx, tx, "push", pushJob{UserID: to, Message: msg})
}

// ---- not done: an item, a time, a day (§5.4, §6.3) ----

// CkSkip is why an item is not done: one of its reasons by its place, or a
// line.
type CkSkip struct {
	Reason *int   `json:"reason"`
	Text   string `json:"text"`
}

// SkipChecklistMark lets the person not do an item that may be skipped,
// for a reason; it is not counted as missed.
func (a *App) SkipChecklistMark(ctx context.Context, u *User, markID int64, in CkSkip, now time.Time) (int64, error) {
	in.Text = strings.TrimSpace(in.Text)
	if utf8.RuneCountInString(in.Text) > ckReasonMax {
		return 0, ErrValidation("at most 100 characters")
	}
	var runID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := lockMark(ctx, tx, markID)
		if err != nil {
			return err
		}
		runID = m.runID
		ok, err := mayDoRun(ctx, tx, u, m.branchID, m.checklistID, m.user)
		if err != nil {
			return err
		}
		if !ok {
			return errCkNotYou
		}
		if err := m.open(now, false); err != nil {
			return err
		}
		if !m.skippable {
			return ErrValidation("this item has to be done")
		}
		if m.status == "done" {
			return ErrInvalidState("this item is done")
		}
		why := in.Text
		if in.Reason != nil {
			if *in.Reason < 0 || *in.Reason >= len(m.skipReasons) {
				return ErrValidation("pick one of the reasons")
			}
			why = m.skipReasons[*in.Reason]
		}
		if why == "" {
			return ErrValidation("say why it is not done")
		}
		if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET status='skipped', done_by=$2, done_at=$3, text=$4 WHERE id=$1`,
			markID, u.ID, now, why); err != nil {
			return err
		}
		if err := settleRun(ctx, tx, m.runID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: m.branchID})
	})
	return runID, err
}

// SkipChecklistRun is the manager's "这次不做": a time open is not done this
// once, for a reason; what was done of it stays.
func (a *App) SkipChecklistRun(ctx context.Context, u *User, branchID, runID int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > ckReasonMax {
		return ErrValidation("say why, in at most 100 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE checklist_runs SET status='skipped', skip_kind='run', skip_by=$3, skip_reason=$4
			WHERE id=$1 AND branch_id=$2 AND status='open'`, runID, branchID, u.ID, reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrInvalidState("only a time not finished can be skipped")
		}
		if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET status='skipped' WHERE run_id=$1 AND status IN ('todo', 'redo')`, runID); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "checklist.skip", map[string]any{"run_id": runID, "reason": reason}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}

// UnskipChecklistRun takes back "这次不做" while the time is not closed.
func (a *App) UnskipChecklistRun(ctx context.Context, u *User, branchID, runID int64, now time.Time) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE checklist_runs SET status='open', skip_kind='', skip_by=NULL, skip_reason=''
			WHERE id=$1 AND branch_id=$2 AND status='skipped' AND skip_kind='run' AND closes_at > $3`, runID, branchID, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrInvalidState("it is closed")
		}
		if err := unskipMarks(ctx, tx, runID); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "checklist.unskip", map[string]any{"run_id": runID}); err != nil {
			return err
		}
		// the phones and the back office see it is to be done again (B18-13)
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}

// unskipMarks puts back the items a skipped time took with it (not those
// skipped by the person, for their reason), and settles the time.
func unskipMarks(ctx context.Context, tx pgx.Tx, runID int64) error {
	if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET status = CASE WHEN redo_of IS NULL THEN 'todo' ELSE 'redo' END
		WHERE run_id=$1 AND status='skipped' AND done_by IS NULL`, runID); err != nil {
		return err
	}
	return settleRun(ctx, tx, runID)
}

// CkDayOff is a day a store is shut.
type CkDayOff struct {
	Day    string `json:"day"`
	Reason string `json:"reason"`
	By     string `json:"by"`
}

// SetChecklistDayOff is "今天店休" (§6.3): the store's times of the day not
// started are not done, and none is made for it; those started go on.
func (a *App) SetChecklistDayOff(ctx context.Context, u *User, branchID int64, day, reason string, now time.Time) error {
	b, err := loadCkBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	today := b.today(now)
	if day == "" {
		day = today.Format("2006-01-02")
	}
	d, err := time.ParseInLocation("2006-01-02", day, b.loc)
	if err != nil {
		return ErrValidation("day must be a date")
	}
	if d.Before(today) || d.After(today.AddDate(0, 0, ckDayOffAhead)) {
		return ErrValidation("today or a day in the next 60 days")
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > ckReasonMax {
		return ErrValidation("at most 100 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO checklist_days_off (branch_id, day, reason, created_by) VALUES ($1,$2,$3,$4)
			ON CONFLICT (branch_id, day) DO UPDATE SET reason=$3, created_by=$4, created_at=now()`, branchID, day, reason, u.ID); err != nil {
			return err
		}
		var runs []int64
		if err := tx.QueryRow(ctx, `WITH s AS (UPDATE checklist_runs SET status='skipped', skip_kind='day', skip_by=$4, skip_reason=$3
				WHERE branch_id=$1 AND day=$2 AND status='open' AND starts_at > $5 RETURNING id)
			SELECT ARRAY(SELECT id FROM s)`, branchID, day, reason, u.ID, now).Scan(&runs); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE checklist_marks SET status='skipped' WHERE run_id = ANY($1) AND status IN ('todo', 'redo')`, runs); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "checklist.day_off", map[string]any{"day": day, "reason": reason}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}

// DropChecklistDayOff opens the day again: its times not started are done
// after all, and the missing ones are made.
func (a *App) DropChecklistDayOff(ctx context.Context, u *User, branchID int64, day string, now time.Time) error {
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return ErrValidation("day must be a date")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM checklist_days_off WHERE branch_id=$1 AND day=$2`, branchID, day)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		var runs []int64
		if err := tx.QueryRow(ctx, `WITH s AS (UPDATE checklist_runs SET status='open', skip_kind='', skip_by=NULL, skip_reason=''
				WHERE branch_id=$1 AND day=$2 AND status='skipped' AND skip_kind='day' AND closes_at > $3 RETURNING id)
			SELECT ARRAY(SELECT id FROM s)`, branchID, day, now).Scan(&runs); err != nil {
			return err
		}
		for _, id := range runs {
			if err := unskipMarks(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "checklist.day_on", map[string]any{"day": day}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	if err != nil {
		return err
	}
	return a.planChecklists(ctx, branchID, now)
}

// daysOff reads a store's days off among some days.
func daysOff(ctx context.Context, q Querier, branchID int64, days []string) (map[string]CkDayOff, error) {
	out := map[string]CkDayOff{}
	err := rowsEach(ctx, q, `SELECT to_char(d.day, 'YYYY-MM-DD'), d.reason, COALESCE(u.display_name, '') FROM checklist_days_off d
		LEFT JOIN users u ON u.id = d.created_by WHERE d.branch_id=$1 AND d.day = ANY($2::date[])`, []any{branchID, days},
		func(r pgx.Rows) error {
			var x CkDayOff
			if err := r.Scan(&x.Day, &x.Reason, &x.By); err != nil {
				return err
			}
			out[x.Day] = x
			return nil
		})
	return out, err
}

// ---- the owner's evening summary (§8.2) ----

// summaryAt is when a store's summary of a day goes: half an hour after it
// closes (a store open all day: after midnight), never at night (it waits
// for the morning).
func (b *ckBranch) summaryAt(day time.Time) time.Time {
	end := atMin(day, b.loc, 1440)
	if _, shut, ok := b.openingOf(day); ok {
		end = shut
	}
	at := end.Add(ckSummaryAfter).In(b.loc)
	if h := at.Hour(); h >= ckQuietFrom {
		at = time.Date(at.Year(), at.Month(), at.Day()+1, ckQuietTo, 0, 0, 0, b.loc)
	} else if h < ckQuietTo {
		at = time.Date(at.Year(), at.Month(), at.Day(), ckQuietTo, 0, 0, 0, b.loc)
	}
	return at
}

// SummarizeChecklists sends each owner the summary of the day just over
// (the worker, every minute). It answers how many stores were summed up.
func (a *App) SummarizeChecklists(ctx context.Context) (int, error) {
	return a.summarizeChecklists(ctx, time.Now())
}

func (a *App) summarizeChecklists(ctx context.Context, now time.Time) (int, error) {
	var branches []int64
	if err := a.DB.QueryRow(ctx, `SELECT ARRAY(SELECT DISTINCT cb.branch_id FROM checklist_branches cb
		JOIN checklists c ON c.id = cb.checklist_id
		WHERE c.status = 'on' AND NOT EXISTS (SELECT 1 FROM checklist_settings s WHERE s.branch_id = cb.branch_id AND NOT s.summary)
			AND feature_on(cb.branch_id, 'checklists'))`).Scan(&branches); err != nil {
		return 0, err
	}
	n := 0
	for _, id := range branches {
		if ctx.Err() != nil {
			break
		}
		b, err := loadCkBranch(ctx, a.DB, id)
		if err != nil {
			return n, err
		}
		today := b.today(now)
		for _, day := range []time.Time{today.AddDate(0, 0, -2), today.AddDate(0, 0, -1), today} {
			at := b.summaryAt(day)
			// a summary the worker could not send for long (the server was down) is not sent late
			if now.Before(at) || now.Sub(at) > 3*time.Hour {
				continue
			}
			sent, err := a.summarizeDay(ctx, b, day.Format("2006-01-02"), now)
			if err != nil {
				return n, err
			}
			if sent {
				n++
			}
		}
	}
	return n, nil
}

func (a *App) summarizeDay(ctx context.Context, b *ckBranch, day string, now time.Time) (bool, error) {
	// sent already: the day's board is not worked out again every minute
	// of the three hours (B18-14)
	var done bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM checklist_summaries WHERE branch_id=$1 AND day=$2)`, b.id, day).Scan(&done); err != nil || done {
		return false, err
	}
	board, err := a.ChecklistBoard(ctx, b.id, day, now)
	if err != nil {
		return false, err
	}
	c := board.Counts
	total := c.Total + c.Upcoming - c.Skipped
	sent := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO checklist_summaries (branch_id, day) VALUES ($1,$2) ON CONFLICT DO NOTHING`, b.id, day)
		if err != nil || tag.RowsAffected() == 0 || total <= 0 {
			return err
		}
		var owners []int64
		if err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT r.user_id FROM user_branch_roles r JOIN users u ON u.id = r.user_id
			WHERE r.branch_id=$1 AND r.role='owner' AND u.active AND u.deleted_at IS NULL)`, b.id).Scan(&owners); err != nil {
			return err
		}
		for _, o := range owners {
			msg := PushMessage{Tag: "checklist-summary", URL: "/merchant/checklists", TitleKey: "sys.push.ck.summary",
				BodyKey: "sys.push.ck.summary_body", Args: []string{"store", b.name, "total", strconv.Itoa(total),
					"ok", strconv.Itoa(c.OnTime), "late", strconv.Itoa(c.Late), "missed", strconv.Itoa(c.Missed),
					"abnormal", strconv.Itoa(c.Abnormal)}}
			if err := enqueue(ctx, tx, "push", pushJob{UserID: o, Message: msg}); err != nil {
				return err
			}
		}
		sent = len(owners) > 0
		return nil
	})
	return sent, err
}

// ---- the kitchen screen's line (§7.6) ----

// KitchenCkItem is one item on the kitchen screen's line.
type KitchenCkItem struct {
	Name string    `json:"name"`
	List string    `json:"list"`
	Post string    `json:"post"`
	At   time.Time `json:"at"`
	// Clock: At in the store's zone ("14:00"); the screen knows no zone
	Clock string `json:"clock"`
	State string `json:"state"` // soon, late
}

// KitchenChecklists are the items sent to the kitchen's posts that are due
// soon or late, late first, at most three (§7.6). Nothing is done there:
// the screen is everyone's, and an item is done by a person on their phone.
func (a *App) KitchenChecklists(ctx context.Context, branchID int64, lang string, now time.Time) ([]KitchenCkItem, error) {
	var off bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM checklist_settings WHERE branch_id=$1 AND NOT kitchen_bar)`, branchID).
		Scan(&off); err != nil || off {
		return []KitchenCkItem{}, err
	}
	runs, err := scanRuns(ctx, a.DB, now, `r.branch_id=$1 AND r.status='open' AND r.starts_at <= $2 AND r.closes_at > $2
		AND EXISTS (SELECT 1 FROM checklist_targets t WHERE t.checklist_id = r.checklist_id AND t.kind IN ('station', 'packing'))`,
		branchID, now)
	if err != nil {
		return nil, err
	}
	if err := loadMarks(ctx, a.DB, now, 0, runs); err != nil {
		return nil, err
	}
	if err := a.ckTranslate(ctx, lang, runs); err != nil {
		return nil, err
	}
	posts := map[int64]string{}
	if err := rowsEach(ctx, a.DB, `SELECT checklist_id, string_agg(CASE kind WHEN 'packing' THEN '📦' ELSE name END, '、' ORDER BY name)
		FROM checklist_targets WHERE kind IN ('station', 'packing') AND checklist_id IN (SELECT checklist_id FROM checklist_runs WHERE id = ANY($1))
		GROUP BY checklist_id`, []any{runIDs(runs)}, func(r pgx.Rows) error {
		var id int64
		var p string
		if err := r.Scan(&id, &p); err != nil {
			return err
		}
		posts[id] = p
		return nil
	}); err != nil {
		return nil, err
	}
	var tz string
	if err := a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, branchID).Scan(&tz); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	out := []KitchenCkItem{}
	for _, r := range runs {
		for _, m := range r.Marks {
			if m.State != "soon" && m.State != "late" {
				continue
			}
			at := m.DueAt
			if m.AtTime != nil {
				at = *m.AtTime
			}
			out = append(out, KitchenCkItem{Name: m.Name, List: r.Name, Post: posts[r.ChecklistID], At: at,
				Clock: at.In(loc).Format("15:04"), State: m.State})
		}
	}
	slices.SortStableFunc(out, func(x, y KitchenCkItem) int {
		if (x.State == "late") != (y.State == "late") {
			if x.State == "late" {
				return -1
			}
			return 1
		}
		return x.At.Compare(y.At)
	})
	if len(out) > 3 {
		out = out[:3]
	}
	return out, nil
}

func runIDs(runs []*CkRun) []int64 {
	out := make([]int64, 0, len(runs))
	for _, r := range runs {
		if r.ID != 0 {
			out = append(out, r.ID)
		}
	}
	return out
}

// ---- the number on the side menu (§8.2) ----

// CkBadge is what the back office's "每日清单" shows in red: items late now,
// and abnormal answers no manager has looked at.
type CkBadge struct {
	Overdue int `json:"overdue"`
	Unseen  int `json:"unseen"`
}

// ckOverdueSQL: the task m of the round r is late at $2.
const ckOverdueSQL = `r.status='open' AND r.starts_at <= $2 AND r.closes_at > $2 AND m.status IN ('todo', 'redo') AND m.due_at <= $2`

func (a *App) ChecklistBadge(ctx context.Context, branchID int64, now time.Time) (*CkBadge, error) {
	out := &CkBadge{}
	err := a.DB.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM checklist_marks m JOIN checklist_runs r ON r.id = m.run_id WHERE r.branch_id=$1 AND `+ckOverdueSQL+`),
		(SELECT count(*) FROM checklist_marks m JOIN checklist_runs r ON r.id = m.run_id WHERE r.branch_id=$1 AND m.abnormal
			AND m.review = '' AND r.day >= ($2::timestamptz - interval '2 days')::date)`, branchID, now).Scan(&out.Overdue, &out.Unseen)
	return out, err
}
