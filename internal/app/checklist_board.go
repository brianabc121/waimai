package app

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The back office's "today" of the daily checklists (docs/CHECKLIST_DESIGN.md
// §9.1): every time of today in a store, by checklist or by person, the
// numbers on top, what needs a look, and the photos just taken.

// CkCounts are the numbers at the top of "today", in items.
type CkCounts struct {
	Total    int `json:"total"`   // items of the times started
	Done     int `json:"done"`    // done, on time or late
	OnTime   int `json:"on_time"` // done on time
	Late     int `json:"late"`    // done late
	Overdue  int `json:"overdue"` // open, past due
	Missed   int `json:"missed"`
	Skipped  int `json:"skipped"`
	Photos   int `json:"photos"`   // photos taken today
	Upcoming int `json:"upcoming"` // items of times not started yet
	// Abnormal: answers out of range or "abnormal"; Unseen: of them, not
	// looked at; ToLook: items done with photos no manager looked at
	Abnormal int `json:"abnormal"`
	Unseen   int `json:"unseen"`
	ToLook   int `json:"to_look"`
}

// CkPhotoRef is one photo in "just taken".
type CkPhotoRef struct {
	ID       int64     `json:"id"`
	RunID    int64     `json:"run_id"`
	MarkID   int64     `json:"mark_id"`
	List     string    `json:"list"`
	Item     string    `json:"item"`
	By       string    `json:"by"`
	TakenAt  time.Time `json:"taken_at"`
	Distance *int      `json:"distance_m"`
}

// ChecklistBoard is the "today" page.
type ChecklistBoard struct {
	Now      time.Time     `json:"now"`
	Day      string        `json:"day"`
	Timezone string        `json:"timezone"`
	Open     string        `json:"open"`
	Close    string        `json:"close"`
	Counts   CkCounts      `json:"counts"`
	Runs     []*CkRun      `json:"runs"`
	Lists    []ckListRef   `json:"lists"`
	People   []ckPersonRef `json:"people"`
	Photos   []CkPhotoRef  `json:"photos"`
	// Any: the store has a checklist at all (else the page shows how to start)
	Any bool `json:"any"`
	// DayOff: the store is shut that day (§6.3)
	DayOff *CkDayOff `json:"day_off"`
}

type ckListRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

// ChecklistBoard reads a store's checklists of a day (today when day is "").
func (a *App) ChecklistBoard(ctx context.Context, branchID int64, day string, now time.Time) (*ChecklistBoard, error) {
	b, err := loadCkBranch(ctx, a.DB, branchID)
	if err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	today := b.today(now)
	if day == "" {
		day = today.Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return nil, ErrValidation("day must be a date")
	}
	out := &ChecklistBoard{Now: now, Day: day, Timezone: b.loc.String(), Open: b.open, Close: b.shut,
		Runs: []*CkRun{}, Lists: []ckListRef{}, People: []ckPersonRef{}, Photos: []CkPhotoRef{}}
	lists, err := loadChecklists(ctx, a.DB, `c.status='on' AND EXISTS (SELECT 1 FROM checklist_branches cb
		WHERE cb.checklist_id = c.id AND cb.branch_id=$1)`, branchID)
	if err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM checklist_branches WHERE branch_id=$1)`, branchID).Scan(&out.Any); err != nil {
		return nil, err
	}
	// the day's times; on today, yesterday's still open too
	runs, err := scanRuns(ctx, a.DB, now, `r.branch_id=$1 AND (r.day = $2::date OR ($2::date = $3::date AND r.day = $2::date - 1
		AND r.status='open' AND r.closes_at > $4))`, branchID, day, today.Format("2006-01-02"), now)
	if err != nil {
		return nil, err
	}
	if err := loadMarks(ctx, a.DB, now, 0, runs); err != nil {
		return nil, err
	}
	out.Runs = runs
	seenList := map[int64]bool{}
	for _, c := range lists {
		seenList[c.ID] = true
		out.Lists = append(out.Lists, ckListRef{ID: c.ID, Name: c.Name, Icon: c.Icon})
	}
	for _, r := range runs {
		if !seenList[r.ChecklistID] { // turned off since, or made before a change
			seenList[r.ChecklistID] = true
			out.Lists = append(out.Lists, ckListRef{ID: r.ChecklistID, Name: r.Name, Icon: r.Icon})
		}
		for _, m := range r.Marks {
			if r.State == "upcoming" {
				out.Counts.Upcoming++
				continue
			}
			out.Counts.Total++
			if m.Abnormal {
				out.Counts.Abnormal++
				if m.Review == "" {
					out.Counts.Unseen++
				}
			}
			if m.Status == "done" && m.Review == "" && len(m.Photos) > 0 {
				out.Counts.ToLook++
			}
			switch m.State {
			case "done", "late_done", "abnormal", "returned":
				out.Counts.Done++
				if m.LateMin > 0 {
					out.Counts.Late++
				} else {
					out.Counts.OnTime++
				}
			case "late":
				out.Counts.Overdue++
			case "missed":
				out.Counts.Missed++
			case "skipped":
				out.Counts.Skipped++
			}
		}
	}
	// everyone of the store, for the rows "by person" and the names
	people, err := ckPeople(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	involved := map[int64]bool{}
	for _, r := range runs {
		for _, id := range r.Assignees {
			involved[id] = true
		}
		for _, id := range r.Doers {
			involved[id] = true
		}
	}
	for _, p := range people {
		if p.Role == "owner" && !involved[p.ID] {
			continue
		}
		out.People = append(out.People, ckPersonRef{ID: p.ID, Name: p.Name, Role: p.Role})
	}
	slices.SortStableFunc(out.People, func(x, y ckPersonRef) int {
		if involved[x.ID] != involved[y.ID] {
			if involved[x.ID] {
				return -1
			}
			return 1
		}
		return 0
	})
	// the photos of the day, newest first
	err = rowsEach(ctx, a.DB, `SELECT p.id, r.id, m.id, r.name, m.name, COALESCE(u.display_name, ''), COALESCE(p.taken_at, p.created_at), m.distance_m
		FROM checklist_photos p JOIN checklist_marks m ON m.id = p.mark_id JOIN checklist_runs r ON r.id = m.run_id
		LEFT JOIN users u ON u.id = p.user_id
		WHERE r.branch_id=$1 AND r.day = $2::date AND p.purged_at IS NULL ORDER BY p.id DESC LIMIT 60`,
		[]any{branchID, day}, func(row pgx.Rows) error {
			var p CkPhotoRef
			if err := row.Scan(&p.ID, &p.RunID, &p.MarkID, &p.List, &p.Item, &p.By, &p.TakenAt, &p.Distance); err != nil {
				return err
			}
			out.Photos = append(out.Photos, p)
			return nil
		})
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		out.Counts.Photos += r.Photos
	}
	off, err := daysOff(ctx, a.DB, branchID, []string{day})
	if err != nil {
		return nil, err
	}
	if x, ok := off[day]; ok {
		out.DayOff = &x
	}
	return out, nil
}
