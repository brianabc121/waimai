package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Daily checklists (docs/CHECKLIST_DESIGN.md): what the owner sets the staff
// to do each day, down to the minute. This file is the checklists
// themselves; checklist_run.go makes and does their times, checklist_alerts.go
// reminds.

// Permissions (§11): managing the checklists, and seeing how they are done.
const (
	PermChecklistManage = "checklist.manage"
	PermChecklistView   = "checklist.view"
)

// Limits of a checklist.
const (
	ckItemsMax   = 50
	ckTimesMax   = 12
	ckRefsMax    = 3
	ckTargetsMax = 30
)

// Item methods: how an item is proven (§5.4); scanning a code comes with the
// third batch; a count sheet handed in or goods taken in, with inventory
// (docs/INVENTORY_DESIGN.md §27.7).
var ckMethods = []string{"tick", "photo", "text", "number", "okfail", "scan", "count", "receive", "template"}

// Limits of the second batch's item settings.
const (
	ckFixesMax  = 6
	ckFixMax    = 30
	ckUnitMax   = 10
	ckRetestMax = 240
)

// ChecklistTarget is one "who does it" of a checklist.
type ChecklistTarget struct {
	Kind   string `json:"kind"` // all, user, station, packing, rider, warehouse, pickup_point, custom, manager, cashier
	UserID *int64 `json:"user_id,omitempty"`
	Name   string `json:"name,omitempty"` // a station's or an other post's name
}

// ChecklistItem is one thing of a checklist.
type ChecklistItem struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Note      string  `json:"note"`
	AtMin     *int    `json:"at_min"` // minutes after the checklist's start; nil: due with it
	Method    string  `json:"method"`
	MinPhotos int     `json:"min_photos"`
	MaxPhotos int     `json:"max_photos"`
	Album     bool    `json:"album"`
	Selfie    bool    `json:"selfie"`
	Refs      []int64 `json:"refs"`
	// a number: its unit and normal range (either end may be open); a
	// number out of it or an "abnormal" answer needs one of Fixes or a
	// line, is retested RetestMin minutes after (0: not), and the manager
	// hears of it at once when TellBoss (§7.4)
	Unit      string   `json:"unit"`
	Low       *float64 `json:"low"`
	High      *float64 `json:"high"`
	Fixes     []string `json:"fixes"`
	RetestMin int      `json:"retest_min"`
	TellBoss  bool     `json:"tell_boss"`
	// it may be skipped, for one of these reasons or one written (§5.4)
	Skippable   bool     `json:"skippable"`
	SkipReasons []string `json:"skip_reasons"`
	// ScanCode: a scan item's code, printed and stuck where it is done;
	// made when it is saved (read only)
	ScanCode string `json:"scan_code"`
	// "怎么做" (§5.4, Q20): a training manual of the merchant's, the whole
	// of it or one of its steps
	ManualID   *int64 `json:"manual_id"`
	ManualStep *int64 `json:"manual_step"`
	// CountSheet: a count item's count sheet, by its name in each store
	// ("" any of the store's sheets)
	CountSheet string `json:"count_sheet"`
	// TplKind, TplName: a "按模板做一张单" item's stock template (goods in, a
	// write-off, a transfer), by its name in each store
	// (docs/INVENTORY_FORM_DESIGN.md §13.6)
	TplKind string `json:"tpl_kind"`
	TplName string `json:"tpl_name"`
}

// Checklist is what the owner writes.
type Checklist struct {
	ID       int64  `json:"id"`
	BranchID int64  `json:"branch_id"` // the store it was written in
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	Status   string `json:"status"` // on, off
	Split    string `json:"split"`  // shared, each

	DaysKind  string `json:"days_kind"`
	Weekdays  []int  `json:"weekdays"`
	Monthdays []int  `json:"monthdays"`
	OnceDay   string `json:"once_day"`

	Anchor     string   `json:"start_anchor"`
	StartAt    string   `json:"start_at"`
	Offset     int      `json:"start_offset"`
	Shift      string   `json:"start_shift"`
	Times      []string `json:"times"`
	EveryMin   int      `json:"every_min"`
	EveryUntil string   `json:"every_until"`
	DueMin     int      `json:"due_min"`
	DueAnchor  bool     `json:"due_anchor"`
	CloseMin   int      `json:"close_min"`
	GraceMin   int      `json:"grace_min"`

	RemindStart  bool `json:"remind_start"`
	RemindAt     bool `json:"remind_at"`
	RemindBefore int  `json:"remind_before"`
	RemindLate   bool `json:"remind_late"`
	EscalateMin  int  `json:"escalate_min"`

	Branches []int64           `json:"branches"`
	Targets  []ChecklistTarget `json:"targets"`
	Items    []ChecklistItem   `json:"items"`

	UpdatedAt time.Time  `json:"updated_at"`
	UpdatedBy string     `json:"updated_by"`
	OffAt     *time.Time `json:"off_at"`
	// Editable: the person may change it (they manage every store it is for)
	Editable bool `json:"editable"`
}

func (c *Checklist) rule() ckRule {
	return ckRule{DaysKind: c.DaysKind, Weekdays: c.Weekdays, Monthdays: c.Monthdays, OnceDay: c.OnceDay,
		Anchor: c.Anchor, StartAt: c.StartAt, Offset: c.Offset, Shift: c.Shift, Times: c.Times,
		EveryMin: c.EveryMin, Until: c.EveryUntil, DueMin: c.DueMin, DueAnchor: c.DueAnchor, CloseMin: c.CloseMin}
}

const ckCols = `c.id, c.branch_id, c.name, c.icon, c.status, c.split, c.days_kind, c.weekdays, c.monthdays,
	COALESCE(to_char(c.once_day, 'YYYY-MM-DD'), ''), c.start_anchor, c.start_at, c.start_offset, c.start_shift, c.times,
	c.every_min, c.every_until, c.due_min, c.due_anchor, c.close_min, c.grace_min, c.remind_start, c.remind_at,
	c.remind_before, c.remind_late, c.escalate_min, c.updated_at, COALESCE(u.display_name, ''), c.off_at,
	ARRAY(SELECT cb.branch_id FROM checklist_branches cb WHERE cb.checklist_id = c.id ORDER BY cb.branch_id)`

func scanChecklist(r pgx.Row) (*Checklist, error) {
	c := &Checklist{}
	err := r.Scan(&c.ID, &c.BranchID, &c.Name, &c.Icon, &c.Status, &c.Split, &c.DaysKind, &c.Weekdays, &c.Monthdays,
		&c.OnceDay, &c.Anchor, &c.StartAt, &c.Offset, &c.Shift, &c.Times, &c.EveryMin, &c.EveryUntil, &c.DueMin,
		&c.DueAnchor, &c.CloseMin, &c.GraceMin, &c.RemindStart, &c.RemindAt, &c.RemindBefore, &c.RemindLate,
		&c.EscalateMin, &c.UpdatedAt, &c.UpdatedBy, &c.OffAt, &c.Branches)
	return c, err
}

// loadChecklists reads checklists matching where (alias c) with their
// targets and items.
func loadChecklists(ctx context.Context, q Querier, where string, args ...any) ([]*Checklist, error) {
	rows, err := q.Query(ctx, `SELECT `+ckCols+` FROM checklists c LEFT JOIN users u ON u.id = c.updated_by
		WHERE `+where+` ORDER BY c.status DESC, c.id`, args...) // on before off (B18-16)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*Checklist, error) { return scanChecklist(r) })
	if err != nil || len(list) == 0 {
		return list, err
	}
	byID := map[int64]*Checklist{}
	ids := make([]int64, len(list))
	for i, c := range list {
		byID[c.ID], ids[i] = c, c.ID
		c.Targets, c.Items = []ChecklistTarget{}, []ChecklistItem{}
	}
	if err := rowsEach(ctx, q, `SELECT checklist_id, kind, user_id, name FROM checklist_targets WHERE checklist_id = ANY($1)
		ORDER BY checklist_id, kind, name, user_id`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var t ChecklistTarget
		if err := r.Scan(&id, &t.Kind, &t.UserID, &t.Name); err != nil {
			return err
		}
		byID[id].Targets = append(byID[id].Targets, t)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT i.checklist_id, i.id, i.name, i.note, i.at_min, i.method, i.min_photos, i.max_photos,
			i.album, i.selfie, ARRAY(SELECT r.id FROM checklist_refs r WHERE r.item_id = i.id ORDER BY r.sort, r.id),
			i.unit, i.low, i.high, i.fixes, i.retest_min, i.tell_boss, i.skippable, i.skip_reasons, COALESCE(i.scan_code, ''),
			i.manual_id, i.manual_step, i.count_sheet, i.tpl_kind, i.tpl_name
		FROM checklist_items i WHERE i.checklist_id = ANY($1) AND i.deleted_at IS NULL ORDER BY i.checklist_id, i.sort, i.id`,
		[]any{ids}, func(r pgx.Rows) error {
			var id int64
			var it ChecklistItem
			if err := r.Scan(&id, &it.ID, &it.Name, &it.Note, &it.AtMin, &it.Method, &it.MinPhotos, &it.MaxPhotos,
				&it.Album, &it.Selfie, &it.Refs, &it.Unit, &it.Low, &it.High, &it.Fixes, &it.RetestMin, &it.TellBoss,
				&it.Skippable, &it.SkipReasons, &it.ScanCode, &it.ManualID, &it.ManualStep, &it.CountSheet, &it.TplKind, &it.TplName); err != nil {
				return err
			}
			byID[id].Items = append(byID[id].Items, it)
			return nil
		}); err != nil {
		return nil, err
	}
	return list, nil
}

// ckStoreRef is one store of the merchant on the editor.
type ckStoreRef struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Open     string `json:"open"`
	Close    string `json:"close"`
	Timezone string `json:"timezone"`
	// Manage: the person may put checklists in it
	Manage bool `json:"manage"`
}

// ChecklistPage is what the "checklists" tab reads.
type ChecklistPage struct {
	Lists       []*Checklist  `json:"lists"`
	Stores      []ckStoreRef  `json:"stores"`
	Stations    []string      `json:"stations"`
	CustomPosts []PostName    `json:"custom_posts"`
	Shifts      []string      `json:"shifts"`
	Staff       []ckPersonRef `json:"staff"`
	Manage      bool          `json:"manage"`
}

type ckPersonRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func mayManageChecklists(u *User, branchID int64) bool {
	return u.RoleIn(branchID) == "owner" || u.Can(branchID, PermChecklistManage)
}

// merchantStores lists the merchant's stores the person works in.
func merchantStores(ctx context.Context, q Querier, u *User, branchID int64) ([]ckStoreRef, error) {
	rows, err := q.Query(ctx, `SELECT b.id, b.name, b.open_time, b.close_time, b.timezone FROM branches b
		WHERE b.merchant_id = (SELECT merchant_id FROM branches WHERE id=$1) ORDER BY b.id`, branchID)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ckStoreRef, error) {
		var s ckStoreRef
		return s, r.Scan(&s.ID, &s.Name, &s.Open, &s.Close, &s.Timezone)
	})
	if err != nil {
		return nil, err
	}
	out := []ckStoreRef{}
	for _, s := range all {
		if u.RoleIn(s.ID) == "" && !u.PlatformView() {
			continue
		}
		s.Manage = mayManageChecklists(u, s.ID)
		out = append(out, s)
	}
	return out, nil
}

// ChecklistPage lists the checklists that apply to a store and what the
// editor offers.
func (a *App) ChecklistPage(ctx context.Context, u *User, branchID int64) (*ChecklistPage, error) {
	lists, err := loadChecklists(ctx, a.DB, `EXISTS (SELECT 1 FROM checklist_branches cb WHERE cb.checklist_id = c.id AND cb.branch_id=$1)`, branchID)
	if err != nil {
		return nil, err
	}
	out := &ChecklistPage{Lists: lists, Manage: mayManageChecklists(u, branchID)}
	for _, c := range lists {
		c.Editable = true
		for _, b := range c.Branches {
			if !mayManageChecklists(u, b) {
				c.Editable = false
			}
		}
	}
	if out.Stores, err = merchantStores(ctx, a.DB, u, branchID); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT DISTINCT name FROM kitchen_stations WHERE branch_id=$1 AND active ORDER BY name`, []any{branchID},
		func(r pgx.Rows) error {
			var n string
			if err := r.Scan(&n); err != nil {
				return err
			}
			out.Stations = append(out.Stations, n)
			return nil
		}); err != nil {
		return nil, err
	}
	if out.CustomPosts, err = a.PostNames(ctx, branchID); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT u.id, u.display_name, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL ORDER BY (r.role = 'owner') DESC, u.id`, []any{branchID},
		func(r pgx.Rows) error {
			var p ckPersonRef
			if err := r.Scan(&p.ID, &p.Name, &p.Role); err != nil {
				return err
			}
			out.Staff = append(out.Staff, p)
			return nil
		}); err != nil {
		return nil, err
	}
	plans, err := workShiftPlans(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	for _, p := range plans {
		for _, s := range p.Shifts {
			if !slices.Contains(out.Shifts, s.Name) {
				out.Shifts = append(out.Shifts, s.Name)
			}
		}
	}
	if out.Stations == nil {
		out.Stations = []string{}
	}
	if out.Shifts == nil {
		out.Shifts = []string{}
	}
	return out, nil
}

// Checklist reads one checklist of the store.
func (a *App) Checklist(ctx context.Context, u *User, branchID, id int64) (*Checklist, error) {
	list, err := loadChecklists(ctx, a.DB, `c.id=$1 AND EXISTS (SELECT 1 FROM checklist_branches cb WHERE cb.checklist_id = c.id AND cb.branch_id=$2)`,
		id, branchID)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	c := list[0]
	c.Editable = true
	for _, b := range c.Branches {
		if !mayManageChecklists(u, b) {
			c.Editable = false
		}
	}
	return c, nil
}

var errCkStores = Err(http.StatusForbidden, "CHECKLIST_STORES", "you can only put checklists in stores where you manage them")

// cleanChecklist checks what the editor sends and tidies it.
func cleanChecklist(c *Checklist, stores map[int64]ckStoreRef) error {
	c.Name = strings.TrimSpace(c.Name)
	c.Icon = strings.TrimSpace(c.Icon)
	if c.Name == "" || utf8.RuneCountInString(c.Name) > 40 {
		return ErrValidation("a checklist needs a name of at most 40 characters")
	}
	if utf8.RuneCountInString(c.Icon) > 4 {
		return ErrValidation("the icon is one emoji")
	}
	if c.Split != "each" {
		c.Split = "shared"
	}
	switch c.DaysKind {
	case "daily":
		c.Weekdays, c.Monthdays, c.OnceDay = []int{}, []int{}, ""
	case "weekly":
		c.Monthdays, c.OnceDay = []int{}, ""
		slices.Sort(c.Weekdays)
		c.Weekdays = slices.Compact(c.Weekdays)
		if len(c.Weekdays) == 0 || c.Weekdays[0] < 0 || c.Weekdays[len(c.Weekdays)-1] > 6 {
			return ErrValidation("choose the days of the week")
		}
	case "monthly":
		c.Weekdays, c.OnceDay = []int{}, ""
		slices.Sort(c.Monthdays)
		c.Monthdays = slices.Compact(c.Monthdays)
		if len(c.Monthdays) == 0 || c.Monthdays[0] < 1 || c.Monthdays[len(c.Monthdays)-1] > 31 {
			return ErrValidation("choose the days of the month")
		}
	case "once":
		c.Weekdays, c.Monthdays = []int{}, []int{}
		if _, err := time.Parse("2006-01-02", c.OnceDay); err != nil {
			return ErrValidation("choose the day")
		}
	default:
		return ErrValidation("which days?")
	}
	if c.Times == nil {
		c.Times = []string{}
	}
	switch c.Anchor {
	case "fixed":
		c.Offset, c.Shift = 0, ""
		if len(c.Times) == 0 && !hhmmRe.MatchString(c.StartAt) { // several times: the first is the start
			return ErrValidation("the start is written HH:MM")
		}
	case "open", "close":
		c.Shift, c.StartAt = "", "09:00"
		for _, id := range c.Branches {
			if s := stores[id]; s.Open == s.Close {
				return ErrD(http.StatusUnprocessableEntity, "CHECKLIST_ALL_DAY",
					"a store open all day has no opening to count from; use a clock time", map[string]any{"store": s.Name})
			}
		}
	case "shift_start", "shift_end":
		c.StartAt = "09:00"
		c.Shift = strings.TrimSpace(c.Shift)
		if c.Shift == "" {
			return ErrValidation("choose the work shift")
		}
	default:
		return ErrValidation("when does it start?")
	}
	if c.Offset < -720 || c.Offset > 720 {
		return ErrValidation("at most 12 hours before or after")
	}
	if len(c.Times) > 0 {
		if c.Anchor != "fixed" {
			return ErrValidation("several clock times go with a fixed start")
		}
		if len(c.Times) > ckTimesMax {
			return ErrValidation(fmt.Sprintf("at most %d times a day", ckTimesMax))
		}
		for _, t := range c.Times {
			if !hhmmRe.MatchString(t) {
				return ErrValidation("the times are written HH:MM")
			}
		}
		slices.Sort(c.Times)
		c.Times = slices.Compact(c.Times)
		c.StartAt = c.Times[0]
		c.EveryMin, c.EveryUntil = 0, ""
	}
	if c.EveryMin != 0 {
		if c.EveryMin < 15 || c.EveryMin > 720 || !hhmmRe.MatchString(c.EveryUntil) {
			return ErrValidation("every 15 minutes to 12 hours, until a clock time")
		}
	} else {
		c.EveryUntil = ""
	}
	several := len(c.Times) > 0 || c.EveryMin > 0
	if c.DueAnchor && (several || (c.Anchor != "open" && c.Anchor != "close") || c.Offset >= 0) {
		c.DueAnchor = false
	}
	if c.DueMin < 1 || c.DueMin > 1440 {
		return ErrValidation("due 1 minute to 24 hours after the start")
	}
	if c.CloseMin < 0 || c.CloseMin > 1440 || c.GraceMin < 0 || c.GraceMin > 240 {
		return ErrValidation("check the times for doing it late")
	}
	if c.RemindBefore < 0 || c.RemindBefore > 240 || c.EscalateMin < 0 || c.EscalateMin > 720 {
		return ErrValidation("check the reminders")
	}
	if len(c.Branches) == 0 {
		return ErrValidation("choose at least one store")
	}
	if len(c.Targets) == 0 || len(c.Targets) > ckTargetsMax {
		return ErrValidation("choose who does it")
	}
	seen := map[string]bool{}
	targets := []ChecklistTarget{}
	for _, t := range c.Targets {
		t.Name = strings.TrimSpace(t.Name)
		switch t.Kind {
		case "all", "packing", "rider", "warehouse", "pickup_point", "manager", "cashier":
			t.UserID, t.Name = nil, ""
		case "user":
			t.Name = ""
			if t.UserID == nil {
				return ErrValidation("choose the person")
			}
		case "station", "custom":
			t.UserID = nil
			if t.Name == "" {
				return ErrValidation("choose the post")
			}
		default:
			return ErrValidation("unknown target")
		}
		k := fmt.Sprintf("%s/%v/%s", t.Kind, t.UserID, strings.ToLower(t.Name))
		if t.UserID != nil {
			k = fmt.Sprintf("%s/%d", t.Kind, *t.UserID)
		}
		if !seen[k] {
			seen[k] = true
			targets = append(targets, t)
		}
	}
	c.Targets = targets
	if len(c.Items) == 0 || len(c.Items) > ckItemsMax {
		return ErrValidation(fmt.Sprintf("a checklist has 1 to %d items", ckItemsMax))
	}
	for i := range c.Items {
		it := &c.Items[i]
		it.Name, it.Note = strings.TrimSpace(it.Name), strings.TrimSpace(it.Note)
		if it.Name == "" || utf8.RuneCountInString(it.Name) > 60 {
			return ErrValidation("every item needs a name of at most 60 characters")
		}
		if utf8.RuneCountInString(it.Note) > 300 {
			return ErrValidation("an item's note is at most 300 characters")
		}
		if !slices.Contains(ckMethods, it.Method) {
			return ErrValidation("unknown way of proving an item")
		}
		if it.AtMin != nil && (*it.AtMin < 0 || *it.AtMin > 1440) {
			return ErrValidation("an item's time is within the checklist's")
		}
		if it.Method != "photo" {
			it.MinPhotos, it.MaxPhotos, it.Album, it.Selfie = 1, 3, false, false
		}
		if it.MinPhotos < 1 {
			it.MinPhotos = 1
		}
		if it.MaxPhotos < it.MinPhotos {
			it.MaxPhotos = it.MinPhotos
		}
		if it.MinPhotos > 3 || it.MaxPhotos > 3 {
			return ErrValidation("1 to 3 photos")
		}
		if len(it.Refs) > ckRefsMax {
			return ErrValidation("at most 3 reference photos")
		}
		if it.Refs == nil {
			it.Refs = []int64{}
		}
		if it.ManualID == nil {
			it.ManualStep = nil
		}
		if it.CountSheet = strings.TrimSpace(it.CountSheet); it.Method != "count" {
			it.CountSheet = ""
		}
		if utf8.RuneCountInString(it.CountSheet) > 40 {
			return ErrValidation("a count sheet's name is at most 40 characters")
		}
		if it.TplName = strings.TrimSpace(it.TplName); it.Method != "template" {
			it.TplKind, it.TplName = "", ""
		} else if !slices.Contains(ckTplKinds, it.TplKind) || it.TplName == "" || utf8.RuneCountInString(it.TplName) > 40 {
			return ErrValidation("pick the kind of document and write its template's name")
		}
		if err := cleanItemChecks(it); err != nil {
			return err
		}
	}
	return nil
}

// cleanItemChecks tidies what a number, an ok / abnormal answer and
// skipping take; other items keep none of it.
func cleanItemChecks(it *ChecklistItem) error {
	it.Unit = strings.TrimSpace(it.Unit)
	if it.Method != "number" {
		it.Unit, it.Low, it.High = "", nil, nil
	}
	if it.Method != "number" && it.Method != "okfail" {
		it.Fixes, it.RetestMin, it.TellBoss = nil, 0, false
	}
	if utf8.RuneCountInString(it.Unit) > ckUnitMax {
		return ErrValidation("a unit is at most 10 characters")
	}
	for _, v := range []*float64{it.Low, it.High} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || math.Abs(*v) > 1e9) {
			return ErrValidation("the range is two numbers")
		}
	}
	if it.Low != nil && it.High != nil && *it.Low > *it.High {
		return ErrValidation("the low end of the range is above its high end")
	}
	if it.RetestMin < 0 || it.RetestMin > ckRetestMax {
		return ErrValidation("a retest is 0 to 240 minutes after")
	}
	if it.Method == "number" && it.Low == nil && it.High == nil {
		it.RetestMin = 0 // nothing is ever out of range
	}
	var err error
	if it.Fixes, err = cleanWords(it.Fixes, "what can be done"); err != nil {
		return err
	}
	if !it.Skippable {
		it.SkipReasons = nil
	}
	if it.SkipReasons, err = cleanWords(it.SkipReasons, "the reasons"); err != nil {
		return err
	}
	return nil
}

// cleanWords tidies a short list of choices: trimmed, no blanks, no
// repeats, at most six of at most 30 characters.
func cleanWords(in []string, what string) ([]string, error) {
	out := []string{}
	for _, w := range in {
		w = strings.TrimSpace(w)
		if w == "" || slices.Contains(out, w) {
			continue
		}
		if utf8.RuneCountInString(w) > ckFixMax {
			return nil, ErrValidation(what + ": each at most 30 characters")
		}
		out = append(out, w)
	}
	if len(out) > ckFixesMax {
		return nil, ErrValidation(what + ": at most 6")
	}
	return out, nil
}

// SaveChecklist adds a checklist (id 0) or changes one. branchID is the store
// whose back office it is saved from.
func (a *App) SaveChecklist(ctx context.Context, u *User, branchID int64, in Checklist) (*Checklist, error) {
	stores, err := merchantStores(ctx, a.DB, u, branchID)
	if err != nil {
		return nil, err
	}
	byID := map[int64]ckStoreRef{}
	for _, s := range stores {
		byID[s.ID] = s
	}
	slices.Sort(in.Branches)
	in.Branches = slices.Compact(in.Branches)
	for _, b := range in.Branches {
		if s, ok := byID[b]; !ok || !s.Manage {
			return nil, errCkStores
		}
	}
	if err := cleanChecklist(&in, byID); err != nil {
		return nil, err
	}
	var id int64
	var cur []int64 // the stores it was in before
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		home := branchID
		if in.ID != 0 {
			if err := tx.QueryRow(ctx, `SELECT c.branch_id, ARRAY(SELECT cb.branch_id FROM checklist_branches cb WHERE cb.checklist_id = c.id)
				FROM checklists c WHERE c.id=$1 AND EXISTS (SELECT 1 FROM checklist_branches cb WHERE cb.checklist_id = c.id AND cb.branch_id=$2)
				FOR UPDATE`, in.ID, branchID).Scan(&home, &cur); err != nil {
				if isNoRows(err) {
					return ErrNotFound
				}
				return err
			}
			for _, b := range cur {
				if !mayManageChecklists(u, b) {
					return errCkStores
				}
			}
		}
		if err := checkTargets(ctx, tx, in.Branches, in.Targets); err != nil {
			return err
		}
		args := []any{in.Name, in.Icon, in.Split, in.DaysKind, in.Weekdays, in.Monthdays, nilIfEmpty(in.OnceDay), in.Anchor,
			in.StartAt, in.Offset, in.Shift, in.Times, in.EveryMin, in.EveryUntil, in.DueMin, in.DueAnchor, in.CloseMin,
			in.GraceMin, in.RemindStart, in.RemindAt, in.RemindBefore, in.RemindLate, in.EscalateMin, u.ID}
		if in.ID == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO checklists (merchant_id, branch_id, name, icon, split, days_kind, weekdays,
					monthdays, once_day, start_anchor, start_at, start_offset, start_shift, times, every_min, every_until,
					due_min, due_anchor, close_min, grace_min, remind_start, remind_at, remind_before, remind_late,
					escalate_min, created_by, updated_by)
				VALUES ((SELECT merchant_id FROM branches WHERE id=$25), $25, $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,
					$17,$18,$19,$20,$21,$22,$23,$24,$24) RETURNING id`, append(args, branchID)...).Scan(&id); err != nil {
				return err
			}
		} else {
			id = in.ID
			if _, err := tx.Exec(ctx, `UPDATE checklists SET name=$1, icon=$2, split=$3, days_kind=$4, weekdays=$5, monthdays=$6,
					once_day=$7, start_anchor=$8, start_at=$9, start_offset=$10, start_shift=$11, times=$12, every_min=$13,
					every_until=$14, due_min=$15, due_anchor=$16, close_min=$17, grace_min=$18, remind_start=$19, remind_at=$20,
					remind_before=$21, remind_late=$22, escalate_min=$23, updated_by=$24, updated_at=now()
				WHERE id=$25`, append(args, id)...); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM checklist_branches WHERE checklist_id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO checklist_branches (checklist_id, branch_id) SELECT $1, unnest($2::bigint[])`,
			id, in.Branches); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM checklist_targets WHERE checklist_id=$1`, id); err != nil {
			return err
		}
		for _, t := range in.Targets {
			if _, err := tx.Exec(ctx, `INSERT INTO checklist_targets (checklist_id, kind, user_id, name) VALUES ($1,$2,$3,$4)`,
				id, t.Kind, t.UserID, t.Name); err != nil {
				return err
			}
		}
		if err := checkManuals(ctx, tx, id, in.Items); err != nil {
			return err
		}
		if err := saveChecklistItems(ctx, tx, id, in.Branches, in.Items); err != nil {
			return err
		}
		// the times not yet started follow the new checklist (§5.6)
		if _, err := tx.Exec(ctx, `DELETE FROM checklist_runs WHERE checklist_id=$1 AND status='open' AND starts_at > now()`, id); err != nil {
			return err
		}
		action := "checklist.update"
		if in.ID == 0 {
			action = "checklist.create"
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, action, map[string]any{"checklist_id": id, "name": in.Name}); err != nil {
			return err
		}
		// the stores taken off are told too: their times not started are
		// gone (B18-12)
		for _, b := range union(cur, in.Branches) {
			if err := notify(ctx, tx, Event{BranchID: b}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, b := range in.Branches {
		if err := a.planChecklists(ctx, b, time.Now()); err != nil {
			return nil, err
		}
	}
	var home int64
	if err := a.DB.QueryRow(ctx, `SELECT branch_id FROM checklists WHERE id=$1`, id).Scan(&home); err == nil {
		_ = a.QueueTranslate(ctx, home, false)
	}
	// read back at a store it is in: saved from a store it is not (any
	// more) in, it was saved all the same (B18-1)
	at := branchID
	if !slices.Contains(in.Branches, at) {
		at = in.Branches[0]
	}
	return a.Checklist(ctx, u, at, id)
}

// union is the ids of both lists, each once.
func union(a, b []int64) []int64 {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// checkTargets refuses a person who works in none of the stores.
func checkTargets(ctx context.Context, tx pgx.Tx, branches []int64, targets []ChecklistTarget) error {
	for _, t := range targets {
		if t.Kind != "user" {
			continue
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles r JOIN users u ON u.id = r.user_id
			WHERE r.user_id=$1 AND r.branch_id = ANY($2) AND u.deleted_at IS NULL AND u.active)`, *t.UserID, branches).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("that person does not work in these stores")
		}
	}
	return nil
}

// checkManuals refuses a manual hung on an item that is not one of the
// checklist's merchant's (or is in the trash), and a step not in it.
func checkManuals(ctx context.Context, tx pgx.Tx, checklistID int64, items []ChecklistItem) error {
	for _, it := range items {
		if it.ManualID == nil {
			continue
		}
		var draft, published []byte
		if err := tx.QueryRow(ctx, `SELECT m.draft, m.published FROM training_manuals m JOIN checklists c ON c.merchant_id = m.merchant_id
			WHERE m.id=$1 AND c.id=$2 AND m.deleted_at IS NULL`, *it.ManualID, checklistID).Scan(&draft, &published); err != nil {
			if isNoRows(err) {
				return ErrValidation("that training manual was not found")
			}
			return err
		}
		if it.ManualStep == nil {
			continue
		}
		found := false
		for _, raw := range [][]byte{draft, published} {
			var doc trainingDoc
			if len(raw) == 0 || json.Unmarshal(raw, &doc) != nil {
				continue
			}
			for _, st := range doc.Steps {
				found = found || st.ID == *it.ManualStep
			}
		}
		if !found {
			return ErrValidation("that step is not in the training manual")
		}
	}
	return nil
}

// saveChecklistItems writes the items: those kept keep their ids (and the
// records of them), those taken out are put aside, new ones are added.
func saveChecklistItems(ctx context.Context, tx pgx.Tx, id int64, branches []int64, items []ChecklistItem) error {
	var cur []int64
	if err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT id FROM checklist_items WHERE checklist_id=$1 AND deleted_at IS NULL)`, id).
		Scan(&cur); err != nil {
		return err
	}
	keep := []int64{}
	for i, it := range items {
		itemID := it.ID
		if itemID != 0 && slices.Contains(cur, itemID) {
			if _, err := tx.Exec(ctx, `UPDATE checklist_items SET sort=$2, name=$3, note=$4, at_min=$5, method=$6, min_photos=$7,
				max_photos=$8, album=$9, selfie=$10, unit=$11, low=$12, high=$13, fixes=$14, retest_min=$15, tell_boss=$16,
				skippable=$17, skip_reasons=$18, manual_id=$19, manual_step=$20, count_sheet=$21, tpl_kind=$22, tpl_name=$23 WHERE id=$1`, itemID, i, it.Name, it.Note,
				it.AtMin, it.Method, it.MinPhotos, it.MaxPhotos, it.Album, it.Selfie, it.Unit, it.Low, it.High, it.Fixes, it.RetestMin,
				it.TellBoss, it.Skippable, it.SkipReasons, it.ManualID, it.ManualStep, it.CountSheet, it.TplKind, it.TplName); err != nil {
				return err
			}
		} else {
			if err := tx.QueryRow(ctx, `INSERT INTO checklist_items (checklist_id, sort, name, note, at_min, method, min_photos,
				max_photos, album, selfie, unit, low, high, fixes, retest_min, tell_boss, skippable, skip_reasons, manual_id, manual_step,
				count_sheet, tpl_kind, tpl_name) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)
				RETURNING id`, id, i, it.Name,
				it.Note, it.AtMin, it.Method, it.MinPhotos, it.MaxPhotos, it.Album, it.Selfie, it.Unit, it.Low, it.High, it.Fixes,
				it.RetestMin, it.TellBoss, it.Skippable, it.SkipReasons, it.ManualID, it.ManualStep, it.CountSheet, it.TplKind,
				it.TplName).Scan(&itemID); err != nil {
				return err
			}
		}
		keep = append(keep, itemID)
		// a scan item gets its code once; it keeps it when it changes, so
		// that the code stuck on the wall still works if it comes back
		if it.Method == "scan" {
			if _, err := tx.Exec(ctx, `UPDATE checklist_items SET scan_code=$2 WHERE id=$1 AND scan_code IS NULL`, itemID, newScanCode()); err != nil {
				return err
			}
		}
		// the reference photos: uploaded to one of the checklist's stores,
		// not yet on another item
		if _, err := tx.Exec(ctx, `DELETE FROM checklist_refs WHERE item_id=$1 AND NOT (id = ANY($2))`, itemID, it.Refs); err != nil {
			return err
		}
		for j, ref := range it.Refs {
			// a photo already on the item stays whichever store it came
			// from; a new one is of the checklist's stores (B18-2)
			tag, err := tx.Exec(ctx, `UPDATE checklist_refs SET item_id=$2, sort=$3 WHERE id=$1
				AND (item_id=$2 OR (item_id IS NULL AND branch_id = ANY($4)))`, ref, itemID, j, branches)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrValidation("a reference photo was not found")
			}
		}
	}
	_, err := tx.Exec(ctx, `UPDATE checklist_items SET deleted_at=now() WHERE checklist_id=$1 AND deleted_at IS NULL AND NOT (id = ANY($2))`,
		id, keep)
	return err
}

// SetChecklistStatus switches a checklist on or off. Off, the times not yet
// started are not made; the ones started go on (§5.6).
func (a *App) SetChecklistStatus(ctx context.Context, u *User, branchID, id int64, on bool) (*Checklist, error) {
	c, err := a.Checklist(ctx, u, branchID, id)
	if err != nil {
		return nil, err
	}
	if !c.Editable {
		return nil, errCkStores
	}
	status := "off"
	if on {
		status = "on"
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE checklists SET status=$2, off_at = CASE WHEN $2='off' THEN now() END, updated_by=$3,
			updated_at=now() WHERE id=$1`, id, status, u.ID); err != nil {
			return err
		}
		if !on {
			if _, err := tx.Exec(ctx, `DELETE FROM checklist_runs WHERE checklist_id=$1 AND status='open' AND starts_at > now()`, id); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "checklist."+status, map[string]any{"checklist_id": id}); err != nil {
			return err
		}
		for _, b := range c.Branches {
			if err := notify(ctx, tx, Event{BranchID: b}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if on {
		for _, b := range c.Branches {
			if err := a.planChecklists(ctx, b, time.Now()); err != nil {
				return nil, err
			}
		}
	}
	return a.Checklist(ctx, u, branchID, id)
}

var errCkHasRecords = Err(http.StatusConflict, "HAS_RECORDS", "it has been done before: turn it off instead, so that its records stay")

// DeleteChecklist deletes a checklist nobody has done anything of yet; one
// with records is turned off instead (§5.6).
func (a *App) DeleteChecklist(ctx context.Context, u *User, branchID, id int64) error {
	c, err := a.Checklist(ctx, u, branchID, id)
	if err != nil {
		return err
	}
	if !c.Editable {
		return errCkStores
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var done bool
		// a record of any kind: a time closed (missed ones too, and those
		// "not this time"), or something done in one still open (B18-9)
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM checklist_runs r WHERE r.checklist_id=$1 AND r.status <> 'open')
			OR EXISTS (SELECT 1 FROM checklist_marks m JOIN checklist_runs r ON r.id = m.run_id
			WHERE r.checklist_id=$1 AND m.status IN ('done', 'skipped'))`, id).Scan(&done); err != nil {
			return err
		}
		if done {
			return errCkHasRecords
		}
		if _, err := tx.Exec(ctx, `DELETE FROM content_translations WHERE (entity='checklist' AND entity_id=$1)
			OR (entity='checklist_item' AND entity_id IN (SELECT id FROM checklist_items WHERE checklist_id=$1))`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM checklists WHERE id=$1`, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "checklist.delete", map[string]any{"checklist_id": id, "name": c.Name}); err != nil {
			return err
		}
		for _, b := range c.Branches {
			if err := notify(ctx, tx, Event{BranchID: b}); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---- the store's settings (§14) ----

// ChecklistSettings is a store's own.
type ChecklistSettings struct {
	PhotoDays int `json:"photo_days"`
	// Objects: photos go to the object store (else they are kept in the
	// database, and 30 days is the default)
	Objects bool `json:"objects"`
	// KitchenBar: the kitchen screen shows its items due (§7.6); Summary:
	// the owner gets the day's summary in the evening (§8.2)
	KitchenBar *bool `json:"kitchen_bar"`
	Summary    *bool `json:"summary"`
	// AwayM: done farther than this from the store is "not in the store" (§10)
	AwayM *int `json:"away_m"`
}

func (a *App) checklistPhotoDays(ctx context.Context, q Querier, branchID int64) (int, error) {
	var days int
	err := q.QueryRow(ctx, `SELECT photo_days FROM checklist_settings WHERE branch_id=$1`, branchID).Scan(&days)
	if isNoRows(err) {
		if a.uploadStore() == nil {
			return 30, nil
		}
		return 90, nil
	}
	return days, err
}

func (a *App) ChecklistSettings(ctx context.Context, branchID int64) (*ChecklistSettings, error) {
	days, err := a.checklistPhotoDays(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &ChecklistSettings{PhotoDays: days, Objects: a.uploadStore() != nil}
	bar, sum, away := true, true, ckAwayDefault
	err = a.DB.QueryRow(ctx, `SELECT kitchen_bar, summary, away_m FROM checklist_settings WHERE branch_id=$1`, branchID).Scan(&bar, &sum, &away)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	out.KitchenBar, out.Summary, out.AwayM = &bar, &sum, &away
	return out, nil
}

// SaveChecklistSettings changes what is sent; what is left out stays.
func (a *App) SaveChecklistSettings(ctx context.Context, u *User, branchID int64, in ChecklistSettings) (*ChecklistSettings, error) {
	cur, err := a.ChecklistSettings(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if in.PhotoDays == 0 {
		in.PhotoDays = cur.PhotoDays
	}
	if !slices.Contains([]int{30, 90, 180, 365}, in.PhotoDays) {
		return nil, ErrValidation("photos are kept 30, 90, 180 or 365 days")
	}
	if in.KitchenBar == nil {
		in.KitchenBar = cur.KitchenBar
	}
	if in.Summary == nil {
		in.Summary = cur.Summary
	}
	if in.AwayM == nil {
		in.AwayM = cur.AwayM
	}
	if *in.AwayM < 50 || *in.AwayM > 5000 {
		return nil, ErrValidation("50 to 5000 metres")
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO checklist_settings (branch_id, photo_days, kitchen_bar, summary, away_m, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (branch_id) DO UPDATE SET photo_days=$2, kitchen_bar=$3, summary=$4, away_m=$5,
		updated_by=$6, updated_at=now()`, branchID, in.PhotoDays, *in.KitchenBar, *in.Summary, *in.AwayM, u.ID); err != nil {
		return nil, err
	}
	return a.ChecklistSettings(ctx, branchID)
}
