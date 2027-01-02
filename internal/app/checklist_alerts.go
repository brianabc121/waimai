package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The reminders of the daily checklists (docs/CHECKLIST_DESIGN.md §8): to the
// people who do them when a time starts, when an item's own time comes, a
// few minutes before it is due and when it is late; to the manager at work
// when it is still late a while after. Each goes once (checklist_alerts),
// only to people at work, and what one person gets in one run of the worker
// is put together into one reminder of each kind.

// ckAlertWindow: a reminder the worker could not send for longer than this
// (the server was down) is not sent late.
const ckAlertWindow = 10 * time.Minute

// ckManualGap: the back office reminds the same time at most this often.
const ckManualGap = 5 * time.Minute

type ckAlertMark struct {
	id     int64
	itemID *int64
	name   string
	at     *time.Time
	due    time.Time
	// retest: a number out of range checked again, reminded at its time
	// whatever the checklist says; redo: sent back, told when it was
	retest, redo bool
	// a count item: its count sheet, and the people the sheet gives
	// places to (docs/INVENTORY_FORM_DESIGN.md §9, Q10), told at its time
	sheetID  int64
	sheet    string
	counters []ckCounter
}

// ckCounter is a place of a count sheet given to someone.
type ckCounter struct {
	user  int64
	place string
}

type ckAlertRun struct {
	id, checklistID, branchID int64
	name                      string
	user                      *int64
	assignees                 []int64
	starts, due               time.Time
	remindStart, remindAt     bool
	remindLate                bool
	remindBefore, escalate    int
	loc                       *time.Location
	marks                     []ckAlertMark
}

// ckAlert is one reminder to one person about a time or an item of it.
type ckAlert struct {
	run  *ckAlertRun
	mark *ckAlertMark // nil: about the whole time
	kind string
	user int64
}

func (x ckAlert) markID() int64 {
	if x.mark == nil {
		return 0
	}
	return x.mark.id
}

// RemindChecklists sends what reminders are due now. It answers how many
// people were reminded.
func (a *App) RemindChecklists(ctx context.Context) (int, error) {
	return a.remindChecklists(ctx, time.Now())
}

func (a *App) remindChecklists(ctx context.Context, now time.Time) (int, error) {
	// none of a store with 每日清单 off (GJ19): what is open closes by itself on time
	runs, err := loadAlertRuns(ctx, a.DB, `r.status='open' AND r.starts_at <= $1 AND r.closes_at > $1 AND feature_on(r.branch_id, 'checklists')`, now)
	if err != nil || len(runs) == 0 {
		return 0, err
	}
	byBranch := map[int64][]*ckAlertRun{}
	for _, r := range runs {
		byBranch[r.branchID] = append(byBranch[r.branchID], r)
	}
	var alerts []ckAlert
	for branchID, list := range byBranch {
		duty, err := ckOnDuty(ctx, a.DB, branchID, now)
		if err != nil {
			return 0, err
		}
		var bosses []int64
		for _, r := range list {
			who := r.doers(duty)
			fresh := func(t time.Time) bool { return !now.Before(t) && now.Sub(t) < ckAlertWindow }
			if r.remindStart && fresh(r.starts) && len(r.marks) > 0 {
				for _, u := range who {
					alerts = append(alerts, ckAlert{run: r, kind: "start", user: u})
				}
			}
			if r.remindBefore > 0 && len(r.marks) > 0 && fresh(r.due.Add(-time.Duration(r.remindBefore)*time.Minute)) && now.Before(r.due) {
				for _, u := range who {
					alerts = append(alerts, ckAlert{run: r, kind: "before", user: u})
				}
			}
			for i := range r.marks {
				m := &r.marks[i]
				// a count item whose sheet gives places to people: they are
				// told their places at its time (its own, else the time's
				// start), in place of the plain reminder
				placed := map[int64]bool{}
				if len(m.counters) > 0 && !m.redo {
					when, on := r.starts, r.remindStart
					if m.at != nil {
						when, on = *m.at, r.remindAt || m.retest
					}
					if on && fresh(when) && now.Before(m.due) {
						for _, c := range m.counters {
							if duty.at(c.user) && !placed[c.user] {
								placed[c.user] = true
								alerts = append(alerts, ckAlert{run: r, mark: m, kind: "count", user: c.user})
							}
						}
					}
				}
				if (r.remindAt || m.retest) && !m.redo && m.at != nil && fresh(*m.at) && now.Before(m.due) {
					for _, u := range who {
						if !placed[u] {
							alerts = append(alerts, ckAlert{run: r, mark: m, kind: "at", user: u})
						}
					}
				}
				if r.remindLate && fresh(m.due) {
					for _, u := range who {
						alerts = append(alerts, ckAlert{run: r, mark: m, kind: "late", user: u})
					}
				}
				if r.escalate > 0 && fresh(m.due.Add(time.Duration(r.escalate)*time.Minute)) {
					if bosses == nil {
						if bosses, err = ckBosses(ctx, a.DB, branchID, duty); err != nil {
							return 0, err
						}
					}
					for _, u := range bosses {
						alerts = append(alerts, ckAlert{run: r, mark: m, kind: "escalate", user: u})
					}
				}
			}
		}
	}
	if len(alerts) == 0 {
		return 0, nil
	}
	var people int
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		sent, err := keepNewAlerts(ctx, tx, alerts, now)
		if err != nil {
			return err
		}
		people, err = a.pushAlerts(ctx, tx, sent, now)
		return err
	})
	return people, err
}

// loadAlertRuns reads times and their items not done.
func loadAlertRuns(ctx context.Context, q Querier, where string, args ...any) ([]*ckAlertRun, error) {
	var runs []*ckAlertRun
	byID := map[int64]*ckAlertRun{}
	err := rowsEach(ctx, q, `SELECT r.id, r.checklist_id, r.branch_id, r.name, r.user_id, r.assignees, r.starts_at, r.due_at,
			c.remind_start, c.remind_at, c.remind_before, c.remind_late, c.escalate_min, b.timezone
		FROM checklist_runs r JOIN checklists c ON c.id = r.checklist_id JOIN branches b ON b.id = r.branch_id
		WHERE `+where+` ORDER BY r.starts_at, r.id`, args, func(row pgx.Rows) error {
		r := &ckAlertRun{}
		var tz string
		if err := row.Scan(&r.id, &r.checklistID, &r.branchID, &r.name, &r.user, &r.assignees, &r.starts, &r.due,
			&r.remindStart, &r.remindAt, &r.remindBefore, &r.remindLate, &r.escalate, &tz); err != nil {
			return err
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			loc = time.UTC
		}
		r.loc = loc
		runs = append(runs, r)
		byID[r.id] = r
		return nil
	})
	if err != nil || len(runs) == 0 {
		return runs, err
	}
	ids := make([]int64, 0, len(runs))
	for _, r := range runs {
		ids = append(ids, r.id)
	}
	sheets := map[int64]bool{}
	err = rowsEach(ctx, q, `SELECT m.run_id, m.id, m.item_id, m.name, m.at_time, m.due_at, m.retest_of IS NOT NULL, m.redo_of IS NOT NULL,
			COALESCE((SELECT cs.id FROM checklist_items i JOIN checklist_runs r ON r.id = m.run_id JOIN count_sheets cs
				ON cs.branch_id = r.branch_id AND cs.name = i.count_sheet AND NOT cs.archived
				WHERE i.id = m.item_id AND m.method = 'count' AND i.count_sheet <> '' ORDER BY cs.id LIMIT 1), 0)
		FROM checklist_marks m WHERE m.run_id = ANY($1) AND m.status IN ('todo', 'redo') ORDER BY m.run_id, m.sort, m.id`, []any{ids},
		func(row pgx.Rows) error {
			var runID int64
			var m ckAlertMark
			if err := row.Scan(&runID, &m.id, &m.itemID, &m.name, &m.at, &m.due, &m.retest, &m.redo, &m.sheetID); err != nil {
				return err
			}
			if m.sheetID != 0 {
				sheets[m.sheetID] = true
			}
			byID[runID].marks = append(byID[runID].marks, m)
			return nil
		})
	if err != nil || len(sheets) == 0 {
		return runs, err
	}
	// the people the count sheets give places to, in the sheets' order
	sheetIDs := make([]int64, 0, len(sheets))
	for id := range sheets {
		sheetIDs = append(sheetIDs, id)
	}
	names := map[int64]string{}
	counters := map[int64][]ckCounter{}
	err = rowsEach(ctx, q, `SELECT cs.id, cs.name, sp.user_id, p.name FROM count_sheet_places sp JOIN count_sheets cs ON cs.id = sp.sheet_id
		JOIN stock_places p ON p.id = sp.place_id WHERE sp.sheet_id = ANY($1)
		ORDER BY cs.id, array_position(cs.place_order, p.id) NULLS LAST, p.sort, p.id`, []any{sheetIDs}, func(row pgx.Rows) error {
		var id int64
		var n string
		var c ckCounter
		if err := row.Scan(&id, &n, &c.user, &c.place); err != nil {
			return err
		}
		names[id] = n
		counters[id] = append(counters[id], c)
		return nil
	})
	for _, r := range runs {
		for i := range r.marks {
			if m := &r.marks[i]; m.sheetID != 0 {
				m.sheet, m.counters = names[m.sheetID], counters[m.sheetID]
			}
		}
	}
	return runs, err
}

// doers is who a time's reminders go to: its person, or the people it was
// sent to who are at work.
func (r *ckAlertRun) doers(duty ckDuty) []int64 {
	if r.user != nil {
		if duty.at(*r.user) {
			return []int64{*r.user}
		}
		return nil
	}
	var out []int64
	for _, u := range r.assignees {
		if duty.at(u) {
			out = append(out, u)
		}
	}
	return out
}

// ckBosses is who hears of a late item (§8.2): the managers at work who see
// the checklists, or the owners when none is.
func ckBosses(ctx context.Context, q Querier, branchID int64, duty ckDuty) ([]int64, error) {
	people, err := ckPeople(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	conf, err := branchPerms(ctx, q, []int64{branchID})
	if err != nil {
		return nil, err
	}
	var managers, owners []int64
	for _, p := range people {
		switch {
		case p.Role == "owner":
			owners = append(owners, p.ID)
		case !duty.off[p.ID] && (duty.on[p.ID] || (duty.all && p.Role == "manager")):
			for _, x := range permsFor(conf, branchID, p.Role) {
				if x == PermChecklistView {
					managers = append(managers, p.ID)
					break
				}
			}
		}
	}
	if len(managers) > 0 {
		return managers, nil
	}
	return owners, nil
}

// keepNewAlerts writes the reminders down and answers those not sent before.
func keepNewAlerts(ctx context.Context, tx pgx.Tx, alerts []ckAlert, now time.Time) ([]ckAlert, error) {
	var out []ckAlert
	for _, x := range alerts {
		tag, err := tx.Exec(ctx, `INSERT INTO checklist_alerts (run_id, mark_id, kind, user_id, at) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT DO NOTHING`, x.run.id, x.markID(), x.kind, x.user, now)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 1 {
			out = append(out, x)
		}
	}
	return out, nil
}

// pushAlerts puts the reminders of each person together, one of each kind,
// and queues them. It answers how many people get one.
func (a *App) pushAlerts(ctx context.Context, tx pgx.Tx, alerts []ckAlert, now time.Time) (int, error) {
	type group struct {
		user int64
		kind string
	}
	groups := map[group][]ckAlert{}
	var order []group
	users := map[int64]bool{}
	for _, x := range alerts {
		g := group{x.user, x.kind}
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], x)
		users[x.user] = true
	}
	ids := make([]int64, 0, len(users))
	for u := range users {
		ids = append(ids, u)
	}
	langs, err := deviceLangs(ctx, tx, ids)
	if err != nil {
		return 0, err
	}
	names, err := ckPeopleNames(ctx, tx, alerts)
	if err != nil {
		return 0, err
	}
	// the names of the checklists and items, in the language of each person's phone
	tr := map[string]map[string]string{}
	for _, g := range order {
		lang := langs[g.user]
		if _, ok := tr[lang]; ok || lang == "" {
			continue
		}
		if tr[lang], err = a.ckAlertNames(ctx, lang, alerts); err != nil {
			return 0, err
		}
	}
	name := func(lang, kind string, id int64, fallback string) string {
		if t, ok := tr[lang][kind+"/"+strconv.FormatInt(id, 10)]; ok {
			return t
		}
		return fallback
	}
	sent := map[int64]bool{}
	for _, g := range order {
		list := groups[g]
		lang := langs[g.user]
		var lists, items []string
		seenRun := map[int64]bool{}
		pending := 0
		var due time.Time
		var loc *time.Location
		lateMin := 0
		for _, x := range list {
			r := x.run
			if !seenRun[r.id] {
				seenRun[r.id] = true
				n := name(lang, "checklist", r.checklistID, r.name)
				if g.kind == "escalate" && r.user != nil {
					n += "（" + names[*r.user] + "）"
				}
				lists = append(lists, n)
				pending += len(r.marks)
				if due.IsZero() || r.due.Before(due) {
					due, loc = r.due, r.loc
				}
			}
			if x.mark != nil {
				n := x.mark.name
				if x.mark.itemID != nil {
					n = name(lang, "checklist_item", *x.mark.itemID, n)
				}
				items = append(items, n)
				if m := lateMinutes(now, x.mark.due); m > lateMin {
					lateMin = m
				}
			}
		}
		msg := PushMessage{Tag: "checklist-" + g.kind, URL: "/work?tab=checklist"}
		if len(seenRun) == 1 {
			msg.URL = fmt.Sprintf("/work?tab=checklist&run=%d", list[0].run.id)
		}
		dueText := ""
		if loc != nil {
			dueText = due.In(loc).Format("15:04")
		}
		switch g.kind {
		case "start":
			msg.TitleKey, msg.BodyKey = "sys.push.ck.start", "sys.push.ck.start_body"
			msg.Args = []string{"list", joinNames(lists, 2), "n", strconv.Itoa(pending), "due", dueText}
		case "before":
			msg.TitleKey, msg.BodyKey = "sys.push.ck.before", "sys.push.ck.before_body"
			msg.Args = []string{"list", joinNames(lists, 2), "n", strconv.Itoa(pending), "due", dueText}
		case "at":
			msg.TitleKey, msg.Body = "sys.push.ck.at", joinNames(items, 3)
		case "late":
			msg.TitleKey, msg.Body = "sys.push.ck.late", joinNames(items, 3)
		case "escalate":
			msg.URL = "/merchant/checklists"
			msg.TitleKey, msg.BodyKey = "sys.push.ck.escalate", "sys.push.ck.escalate_body"
			msg.Args = []string{"min", strconv.Itoa(lateMin), "list", joinNames(lists, 2), "items", joinNames(items, 3)}
		case "manual":
			msg.TitleKey, msg.BodyKey = "sys.push.ck.manual", "sys.push.ck.manual_body"
			msg.Args = []string{"list", joinNames(lists, 2), "n", strconv.Itoa(pending)}
		case "count":
			var sheets, places []string
			var sheetIDs []int64
			for _, x := range list {
				if !slices.Contains(sheetIDs, x.mark.sheetID) {
					sheetIDs, sheets = append(sheetIDs, x.mark.sheetID), append(sheets, x.mark.sheet)
				}
				for _, c := range x.mark.counters {
					if c.user == g.user && !slices.Contains(places, c.place) {
						places = append(places, c.place)
					}
				}
			}
			// one sheet: straight to its count on the workbench
			msg.URL = "/work?tab=me"
			if len(sheetIDs) == 1 {
				msg.URL = fmt.Sprintf("/work?tab=me&stock=count:%d", sheetIDs[0])
			}
			msg.TitleKey, msg.BodyKey = "sys.push.kc.count_place", "sys.push.kc.count_place_body"
			msg.Args = []string{"sheet", joinNames(sheets, 2), "places", joinNames(places, 3)}
		}
		if err := enqueue(ctx, tx, "push", pushJob{UserID: g.user, Message: msg}); err != nil {
			return 0, err
		}
		sent[g.user] = true
	}
	return len(sent), nil
}

// joinNames lists up to max names, and how many more.
func joinNames(names []string, max int) string {
	if len(names) <= max {
		return strings.Join(names, "、")
	}
	return strings.Join(names[:max], "、") + fmt.Sprintf(" +%d", len(names)-max)
}

// deviceLangs is the language of each person's newest phone.
func deviceLangs(ctx context.Context, q Querier, users []int64) (map[int64]string, error) {
	out := map[int64]string{}
	err := rowsEach(ctx, q, `SELECT DISTINCT ON (user_id) user_id, lang FROM rider_devices WHERE user_id = ANY($1) AND lang <> ''
		ORDER BY user_id, id DESC`, []any{users}, func(r pgx.Rows) error {
		var id int64
		var lang string
		if err := r.Scan(&id, &lang); err != nil {
			return err
		}
		out[id] = lang
		return nil
	})
	return out, err
}

// ckPeopleNames is the names of the people of "each" times, for the managers.
func ckPeopleNames(ctx context.Context, q Querier, alerts []ckAlert) (map[int64]string, error) {
	var ids []int64
	for _, x := range alerts {
		if x.kind == "escalate" && x.run.user != nil {
			ids = append(ids, *x.run.user)
		}
	}
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, q, `SELECT id, display_name FROM users WHERE id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var n string
		if err := r.Scan(&id, &n); err != nil {
			return err
		}
		out[id] = n
		return nil
	})
	return out, err
}

// ckAlertNames translates the names of the reminders' checklists and items.
func (a *App) ckAlertNames(ctx context.Context, lang string, alerts []ckAlert) (map[string]string, error) {
	var runs []*CkRun
	seen := map[int64]*CkRun{}
	for _, x := range alerts {
		r, ok := seen[x.run.id]
		if !ok {
			r = &CkRun{ID: x.run.id, ChecklistID: x.run.checklistID, Name: x.run.name}
			for _, m := range x.run.marks {
				r.Marks = append(r.Marks, CkMark{ID: m.id, ItemID: m.itemID, Name: m.name})
			}
			seen[x.run.id] = r
			runs = append(runs, r)
		}
	}
	if err := a.ckTranslate(ctx, lang, runs); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range runs {
		out["checklist/"+strconv.FormatInt(r.ChecklistID, 10)] = r.Name
		for _, m := range r.Marks {
			if m.ItemID != nil {
				out["checklist_item/"+strconv.FormatInt(*m.ItemID, 10)] = m.Name
			}
		}
	}
	return out, nil
}

var errCkRemindSoon = Err(http.StatusTooManyRequests, "REMINDED", "they were reminded a few minutes ago")

// RemindChecklistRun is the back office's "remind them" (§9.1): the people of
// a time not done get a reminder now. It answers how many.
func (a *App) RemindChecklistRun(ctx context.Context, u *User, branchID, runID int64) (int, error) {
	now := time.Now()
	runs, err := loadAlertRuns(ctx, a.DB, `r.id=$1 AND r.branch_id=$2`, runID, branchID)
	if err != nil {
		return 0, err
	}
	if len(runs) == 0 {
		return 0, ErrNotFound
	}
	r := runs[0]
	if len(r.marks) == 0 || now.Before(r.starts) {
		return 0, ErrValidation("there is nothing to do in it now")
	}
	duty, err := ckOnDuty(ctx, a.DB, branchID, now)
	if err != nil {
		return 0, err
	}
	who := r.doers(duty)
	if len(who) == 0 { // nobody of them is at work: all of them
		if r.user != nil {
			who = []int64{*r.user}
		} else {
			who = r.assignees
		}
	}
	if len(who) == 0 {
		return 0, ErrValidation("it is sent to nobody")
	}
	var n int
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var alerts []ckAlert
		for _, id := range who {
			tag, err := tx.Exec(ctx, `INSERT INTO checklist_alerts (run_id, mark_id, kind, user_id, at) VALUES ($1, 0, 'manual', $2, $3)
				ON CONFLICT (run_id, mark_id, kind, user_id) DO UPDATE SET at = EXCLUDED.at
				WHERE checklist_alerts.at < EXCLUDED.at - make_interval(secs => $4)`, r.id, id, now, ckManualGap.Seconds())
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				alerts = append(alerts, ckAlert{run: r, kind: "manual", user: id})
			}
		}
		if len(alerts) == 0 {
			return errCkRemindSoon
		}
		if _, err := a.pushAlerts(ctx, tx, alerts, now); err != nil {
			return err
		}
		n = len(alerts)
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "checklist.remind", map[string]any{"run_id": r.id, "people": len(alerts)})
	})
	return n, err
}

// ChecklistClock is the worker's minute of the daily checklists: the times
// made (and "each" ones for people who came to work), those past their
// closing closed, the reminders sent, and the owners' summaries. It answers how many things it did.
func (a *App) ChecklistClock(ctx context.Context) (int, error) {
	made, err := a.PlanChecklists(ctx)
	if err != nil {
		return made, err
	}
	closed, err := a.CloseChecklists(ctx)
	if err != nil {
		return made + closed, err
	}
	reminded, err := a.RemindChecklists(ctx)
	if err != nil {
		return made + closed + reminded, err
	}
	summed, err := a.SummarizeChecklists(ctx)
	return made + closed + reminded + summed, err
}
