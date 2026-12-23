package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// What a store that sells services sets up (docs/BOOKING_DESIGN.md §6, §7.3,
// docs/SERVICE_DESIGN.md §5.2, §5.3): its booking rules, the levels and the
// people who serve, their hours, and the rooms and beds a service takes.

// BookingSettings are a store's rules for bookings (§7.3). Zero values are
// the defaults (filled by normalized), except for the minutes where 0 is a
// rule of its own (no way to a home, book right up to the start): those
// left out are unset (-1, see UnmarshalJSON) and get the default, a 0 given
// stays 0 (review 5b80f72 B14-18).
type BookingSettings struct {
	// Confirm: a booking waits for the store to confirm it (Q5: off).
	Confirm bool `json:"confirm"`
	// SlotMin is the step of the start times offered (10, 15, 20, 30, 60).
	SlotMin int `json:"slot_min"`
	// LeadMin is how soon a customer can book; AheadDays how far ahead.
	LeadMin   int `json:"lead_min"`
	AheadDays int `json:"ahead_days"`
	// ChangeMin: a customer changes or cancels up to this many minutes
	// before the start (Q9: 120).
	ChangeMin int `json:"change_min"`
	// MaxFuture is how many bookings ahead one phone may hold (3).
	MaxFuture int `json:"max_future"`
	// NoShows in 90 days after which a customer's bookings wait for the
	// store (Q7: 2).
	NoShows int `json:"no_shows"`
	// StaffWord is what the store calls its people ("发型师"); "" is the
	// industry's word.
	StaffWord   string `json:"staff_word"`
	StaffWordEn string `json:"staff_word_en"`
	// ChosenFee is the store's fee for asking for someone (点钟费, G2); a
	// service may have its own.
	ChosenFee int64 `json:"chosen_fee"`
	// GenderPick lets customers ask for a woman or a man (§5.2).
	GenderPick bool `json:"gender_pick"`
	// RoomPick lets customers pick the kind of room (§5.3).
	RoomPick bool `json:"room_pick"`
	// Notice is what the store tells everyone who books (where to park,
	// how to cancel), shown on the confirmation.
	Notice string `json:"notice"`
	// RemindOff stops the reminders a day and two hours before.
	RemindOff bool `json:"remind_off"`
	// Rotation is who gets a guest nobody asked for (轮钟, docs/SERVICE_DESIGN.md
	// §5.7): free_longest (先下先上), fewest_any (今天接不指定最少), fixed (固定顺序)
	// or off (staff pick); "" is the industry's.
	Rotation string `json:"rotation"`
	// ChosenCounts: a guest who asked for someone counts as their turn too
	// (点钟也算一轮; off: 点钟不占轮).
	ChosenCounts bool `json:"chosen_counts"`
	// MinorsParent: a guest under 18 comes with a parent, ticked when booking
	// (§9; massage and beauty start with it on).
	MinorsParent bool `json:"minors_parent"`
	// ExpiredCard is what a booking for a card with an answer that ran out
	// (a pet's vaccine) does: "" tells the guest, "block" refuses it (§5.8).
	ExpiredCard string `json:"expired_card"`
	// ComebackWeeks: a guest whose last visit was this many weeks ago and
	// who booked nothing since gets one "time for your next visit" message
	// (该来了, docs/BOOKING_DESIGN.md §11; 0: off, the default).
	ComebackWeeks int `json:"comeback_weeks"`
	// TimedLate is where a late guest's table time starts (G6): "" the
	// booked time (迟到照算), "arrival" when the table is opened.
	TimedLate string `json:"timed_late"`
	// HomeTrip is the minutes kept for the way before and after each home
	// visit (路程缓冲, docs/SERVICE_DESIGN.md §5.9; 30); two visits in a row
	// share the way between them. HomeLeadMin is how soon a customer can
	// book a home visit (120).
	HomeTrip    int `json:"home_trip"`
	HomeLeadMin int `json:"home_lead_min"`
	// Classes (课程名额, docs/SERVICE_DESIGN.md §5.11): a waitlist moves up
	// until ClassWaitMin before the start (120); a seat given up later than
	// ClassLateMin before it is a late cancel (240); ClassDeduct takes a use
	// of the guest's card for a late cancel or a missed class (Q36: off).
	ClassWaitMin int  `json:"class_wait_min"`
	ClassLateMin int  `json:"class_late_min"`
	ClassDeduct  bool `json:"class_deduct"`
}

// Rotation rules (§5.7).
const (
	RotFreeLongest = "free_longest"
	RotFewestAny   = "fewest_any"
	RotFixed       = "fixed"
	RotOff         = "off"
)

var rotationRules = []string{RotFreeLongest, RotFewestAny, RotFixed, RotOff}

var slotSteps = []int{10, 15, 20, 30, 60}

// UnmarshalJSON reads settings, the minutes that may be 0 left out being
// unset (-1): the store's settings as first saved ({}), or a page that does
// not send them, get the defaults, and a 0 saved stays 0 (B14-18).
func (s *BookingSettings) UnmarshalJSON(b []byte) error {
	type plain BookingSettings
	p := plain(unsetBooking())
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*s = BookingSettings(p)
	return nil
}

// unsetBooking is settings with nothing set: the minutes that may be 0 are -1.
func unsetBooking() BookingSettings {
	return BookingSettings{LeadMin: -1, ChangeMin: -1, HomeTrip: -1, HomeLeadMin: -1, ClassWaitMin: -1, ClassLateMin: -1}
}

// minutesSet fills in the minutes left unset (-1) with their defaults.
func (s BookingSettings) minutesSet() BookingSettings {
	for _, x := range []struct {
		v   *int
		def int
	}{{&s.LeadMin, 30}, {&s.ChangeMin, 120}, {&s.HomeTrip, 30}, {&s.HomeLeadMin, 120}, {&s.ClassWaitMin, 120},
		{&s.ClassLateMin, 240}} {
		if *x.v < 0 {
			*x.v = x.def
		}
	}
	return s
}

// countsSet fills in the step and the three counts a request left out (0):
// none of them can be 0, so a 0 is "the default" as it was, and a request
// with the minutes only is not refused for them (review 21f1e0c
// B12b…B16-10). What is out of range is still refused (validate).
func (s BookingSettings) countsSet() BookingSettings {
	for _, x := range []struct {
		v   *int
		def int
	}{{&s.SlotMin, 15}, {&s.AheadDays, 30}, {&s.MaxFuture, 3}, {&s.NoShows, 2}} {
		if *x.v == 0 {
			*x.v = x.def
		}
	}
	return s
}

// normalized fills in the defaults.
func (s BookingSettings) normalized() BookingSettings {
	s = s.minutesSet()
	if !slices.Contains(slotSteps, s.SlotMin) {
		s.SlotMin = 15
	}
	if s.AheadDays <= 0 {
		s.AheadDays = 30
	}
	if s.MaxFuture <= 0 {
		s.MaxFuture = 3
	}
	if s.NoShows <= 0 {
		s.NoShows = 2
	}
	if !slices.Contains(rotationRules, s.Rotation) {
		s.Rotation = RotFewestAny
	}
	if s.ExpiredCard != "block" {
		s.ExpiredCard = ""
	}
	if s.TimedLate != "arrival" {
		s.TimedLate = ""
	}
	return s
}

func (s BookingSettings) validate() error {
	switch {
	case !slices.Contains(slotSteps, s.SlotMin):
		return ErrValidation("the step is 10, 15, 20, 30 or 60 minutes")
	case s.LeadMin > 7*24*60:
		return ErrValidation("the earliest booking is at most a week away")
	case s.AheadDays < 1 || s.AheadDays > 180:
		return ErrValidation("bookings are 1 to 180 days ahead")
	case s.ChangeMin > 7*24*60:
		return ErrValidation("changes close at most a week before")
	case s.MaxFuture < 1 || s.MaxFuture > 20:
		return ErrValidation("1 to 20 bookings ahead per customer")
	case s.NoShows < 1 || s.NoShows > 10:
		return ErrValidation("1 to 10 missed bookings")
	case len([]rune(s.StaffWord)) > 10 || len(s.StaffWordEn) > 30:
		return ErrValidation("the word for the staff is too long")
	case s.ChosenFee < 0 || s.ChosenFee > 100000000:
		return ErrValidation("the fee for asking for someone is out of range")
	case len([]rune(s.Notice)) > 500:
		return ErrValidation("the notice is at most 500 characters")
	case s.Rotation != "" && !slices.Contains(rotationRules, s.Rotation):
		return ErrValidation("the rotation is free_longest, fewest_any, fixed or off")
	case s.ExpiredCard != "" && s.ExpiredCard != "block":
		return ErrValidation("an expired card is told or blocked")
	case s.ComebackWeeks < 0 || s.ComebackWeeks > 52:
		return ErrValidation("the reminder is 1 to 52 weeks after a visit, or off")
	case s.TimedLate != "" && s.TimedLate != "arrival":
		return ErrValidation("a late guest's time starts at the booking or on arrival")
	case s.HomeTrip < 0 || s.HomeTrip > 240:
		return ErrValidation("the way to a home is at most 240 minutes")
	case s.HomeLeadMin < 0 || s.HomeLeadMin > 7*24*60:
		return ErrValidation("the earliest home visit is at most a week away")
	case s.ClassWaitMin < 0 || s.ClassWaitMin > 7*24*60 || s.ClassLateMin < 0 || s.ClassLateMin > 7*24*60:
		return ErrValidation("a class's waitlist and late cancel close at most a week before it")
	}
	return nil
}

func (b *Branch) booking() BookingSettings {
	return b.BookingSettings.normalized()
}

// BookingSetup is the store's booking rules as the settings page edits them.
type BookingSetup struct {
	Settings BookingSettings `json:"settings"`
	// ServiceFee: service orders take the service charge (K4, off by default).
	ServiceFee bool `json:"service_fee"`
	// Industry is the store's kind of business and what it suggests.
	Industry *ServiceIndustry `json:"industry"`
}

// BookingSetupOf reads a store's booking rules.
func (a *App) BookingSetupOf(ctx context.Context, branchID int64) (*BookingSetup, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	return &BookingSetup{Settings: b.booking(), ServiceFee: b.ServiceFeeOnService, Industry: industryOf(b.BusinessType)}, nil
}

// SaveBookingSetup saves a store's booking rules.
func (a *App) SaveBookingSetup(ctx context.Context, branchID int64, in BookingSetup, actor Actor) error {
	in.Settings.StaffWord = strings.TrimSpace(in.Settings.StaffWord)
	in.Settings.StaffWordEn = strings.TrimSpace(in.Settings.StaffWordEn)
	in.Settings.Notice = strings.TrimSpace(in.Settings.Notice)
	in.Settings = in.Settings.minutesSet().countsSet()
	if err := in.Settings.validate(); err != nil {
		return err
	}
	raw, _ := json.Marshal(in.Settings)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE branches SET booking_settings=$2, service_fee_on_service=$3 WHERE id=$1`,
			branchID, raw, in.ServiceFee)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := audit(ctx, tx, branchID, 0, actor, "booking.settings", map[string]any{"settings": in.Settings,
			"service_fee": in.ServiceFee}); err != nil {
			return err
		}
		if err := ackGuide(ctx, tx, branchID, "rules"); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// ---- levels (§6.2) ----

type StaffLevel struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Sort   int    `json:"sort"`
}

func loadLevels(ctx context.Context, q Querier, branchID int64) ([]StaffLevel, error) {
	rows, err := q.Query(ctx, `SELECT id, name, name_en, sort FROM staff_levels WHERE branch_id=$1 ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StaffLevel{}
	for rows.Next() {
		var l StaffLevel
		if err := rows.Scan(&l.ID, &l.Name, &l.NameEn, &l.Sort); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// StaffLevels lists a store's levels in their order.
func (a *App) StaffLevels(ctx context.Context, branchID int64) ([]StaffLevel, error) {
	return loadLevels(ctx, a.DB, branchID)
}

// SaveStaffLevels replaces a store's levels with in, in its order: kept ones
// by id, new ones without. A level dropped leaves its people without one and
// its prices go (the services fall back to their base price).
func (a *App) SaveStaffLevels(ctx context.Context, branchID int64, in []StaffLevel, actor Actor) ([]StaffLevel, error) {
	if len(in) > 10 {
		return nil, ErrValidation("at most 10 levels")
	}
	seen := map[string]bool{}
	for i := range in {
		in[i].Name, in[i].NameEn = strings.TrimSpace(in[i].Name), strings.TrimSpace(in[i].NameEn)
		if in[i].Name == "" || len([]rune(in[i].Name)) > 30 || len(in[i].NameEn) > 60 {
			return nil, ErrValidation("every level needs a name of at most 30 characters")
		}
		if seen[in[i].Name] {
			return nil, ErrValidation("two levels have the same name")
		}
		seen[in[i].Name] = true
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		keep := []int64{}
		for i, l := range in {
			if l.ID != 0 {
				tag, err := tx.Exec(ctx, `UPDATE staff_levels SET name=$3, name_en=$4, sort=$5 WHERE id=$1 AND branch_id=$2`,
					l.ID, branchID, l.Name, l.NameEn, i)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return ErrNotFound
				}
			} else if err := tx.QueryRow(ctx, `INSERT INTO staff_levels (branch_id, name, name_en, sort) VALUES ($1,$2,$3,$4)
				RETURNING id`, branchID, l.Name, l.NameEn, i).Scan(&in[i].ID); err != nil {
				return err
			}
			keep = append(keep, in[i].ID)
		}
		if _, err := tx.Exec(ctx, `UPDATE service_staff SET level_id = NULL WHERE branch_id=$1 AND level_id IS NOT NULL
			AND NOT level_id = ANY($2)`, branchID, keep); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM staff_levels WHERE branch_id=$1 AND NOT id = ANY($2)`, branchID, keep); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "booking.levels", map[string]any{"levels": in}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return loadLevels(ctx, a.DB, branchID)
}

// ---- the people who serve (§6.1, docs/SERVICE_DESIGN.md §5.2) ----

// Span is a stretch of a day in minutes from midnight, [from, to).
type Span [2]int

// ServiceStaff is one person who serves.
type ServiceStaff struct {
	ID int64 `json:"id"`
	// UserID is the staff account the person signs in with, if any.
	UserID    *int64   `json:"user_id"`
	UserName  string   `json:"user_name,omitempty"`
	Name      string   `json:"name"`
	Photo     string   `json:"photo"`
	LevelID   *int64   `json:"level_id"`
	LevelName string   `json:"level_name"`
	Bio       string   `json:"bio"`
	Tags      []string `json:"tags"`
	Gender    string   `json:"gender"`
	Online    bool     `json:"online"`
	Color     string   `json:"color"`
	Sort      int      `json:"sort"`
	Active    bool     `json:"active"`
	// Certs are the person's certificates (TESDA NC II): "持证" on the page.
	Certs []string `json:"certs"`
	// HomeOK: sent to customers' homes (§5.9).
	HomeOK bool `json:"home_ok"`
	// Week is the hours of each day of the week, Sunday first.
	Week [7][]Span `json:"week"`
}

const staffCols = `s.id, s.user_id, COALESCE(u.display_name, ''), s.name, s.photo, s.level_id, COALESCE(l.name, ''), s.bio, s.tags,
	s.gender, s.online, s.color, s.sort, s.active, s.certs, s.home_ok`

const staffFrom = `service_staff s LEFT JOIN staff_levels l ON l.id = s.level_id LEFT JOIN users u ON u.id = s.user_id`

func scanStaff(row interface{ Scan(...any) error }) (*ServiceStaff, error) {
	var s ServiceStaff
	err := row.Scan(&s.ID, &s.UserID, &s.UserName, &s.Name, &s.Photo, &s.LevelID, &s.LevelName, &s.Bio, &s.Tags,
		&s.Gender, &s.Online, &s.Color, &s.Sort, &s.Active, &s.Certs, &s.HomeOK)
	if s.Tags == nil {
		s.Tags = []string{}
	}
	if s.Certs == nil {
		s.Certs = []string{}
	}
	for i := range s.Week {
		s.Week[i] = []Span{}
	}
	return &s, err
}

// loadStaff lists a store's people, active ones only unless all, with their week.
func loadStaff(ctx context.Context, q Querier, branchID int64, all bool) ([]*ServiceStaff, error) {
	rows, err := q.Query(ctx, `SELECT `+staffCols+` FROM `+staffFrom+`
		WHERE s.branch_id=$1 AND (s.active OR $2) ORDER BY NOT s.active, s.sort, s.id`, branchID, all)
	if err != nil {
		return nil, err
	}
	out := []*ServiceStaff{}
	for rows.Next() {
		s, err := scanStaff(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the week as it usually is: the rota's template (docs/STAFF_REQUEST_DESIGN.md §6.1)
	tmpl, err := loadRotaTemplates(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	for _, s := range out {
		w := tmpl[whoServes(s).key()]
		for wd := range s.Week {
			for _, sp := range w[wd] {
				s.Week[wd] = append(s.Week[wd], Span{sp.Start, sp.End})
			}
		}
	}
	return out, nil
}

// ServiceStaffOf lists a store's people (all = also those who left).
func (a *App) ServiceStaffOf(ctx context.Context, branchID int64, all bool) ([]*ServiceStaff, error) {
	return loadStaff(ctx, a.DB, branchID, all)
}

// StaffBranch resolves a person to their store for permission checks.
func (a *App) StaffBranch(ctx context.Context, staffID int64) (int64, error) {
	var b int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id FROM service_staff WHERE id=$1`, staffID).Scan(&b)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return b, err
}

// ServiceStaffInput is a person as the form saves them.
type ServiceStaffInput struct {
	UserID  *int64   `json:"user_id"`
	Name    string   `json:"name"`
	Photo   string   `json:"photo"`
	LevelID *int64   `json:"level_id"`
	Bio     string   `json:"bio"`
	Tags    []string `json:"tags"`
	Gender  string   `json:"gender"`
	Online  bool     `json:"online"`
	Color   string   `json:"color"`
	Active  *bool    `json:"active"`
	Certs   []string `json:"certs"`
	// HomeOK: the person is sent to customers' homes (上门, §5.9); only
	// someone with a staff account (who they are is known, and who clocks
	// in on the way) can be.
	HomeOK bool `json:"home_ok"`
	// Week replaces the weekly hours when set; a new person without one
	// works the store's hours.
	Week *[7][]Span `json:"week"`
}

// cleanSpans checks a day's hours: inside the day, each from before to,
// in order and not overlapping.
func cleanSpans(in []Span) ([]Span, error) {
	out := append([]Span{}, in...)
	slices.SortFunc(out, func(a, b Span) int { return a[0] - b[0] })
	if len(out) > 4 {
		return nil, ErrValidation("at most 4 stretches a day")
	}
	for i, s := range out {
		if s[0] < 0 || s[1] > 1440 || s[0] >= s[1] {
			return nil, ErrValidation("hours are within the day, from before to")
		}
		if i > 0 && s[0] < out[i-1][1] {
			return nil, ErrValidation("the hours of a day overlap")
		}
	}
	return out, nil
}

// storeSpans is the store's opening hours as stretches of one day.
func (b *Branch) storeSpans() []Span {
	o, c := clockMin(b.OpenTime), clockMin(b.CloseTime)
	switch {
	case o < 0 || c < 0 || o == c:
		return []Span{{0, 1440}}
	case o < c:
		return []Span{{o, c}}
	}
	return []Span{{0, c}, {o, 1440}}
}

// clockMin is "09:30" in minutes, -1 when it is not a time.
func clockMin(s string) int {
	var h, m int
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil || h < 0 || h > 24 || m < 0 || m > 59 || (h == 24 && m > 0) {
		return -1
	}
	return h*60 + m
}

// SaveServiceStaff creates (id 0) or updates a person.
func (a *App) SaveServiceStaff(ctx context.Context, branchID, id int64, in ServiceStaffInput, actor Actor) (int64, error) {
	in.Name, in.Bio, in.Photo = strings.TrimSpace(in.Name), strings.TrimSpace(in.Bio), strings.TrimSpace(in.Photo)
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 30:
		return 0, ErrValidation("the name is 1 to 30 characters")
	case len([]rune(in.Bio)) > 300:
		return 0, ErrValidation("the introduction is at most 300 characters")
	case !slices.Contains([]string{"", "f", "m"}, in.Gender):
		return 0, ErrValidation("gender is f, m or empty")
	case in.Color != "" && !colorRe.MatchString(in.Color):
		return 0, ErrValidation("the colour is #rrggbb")
	case len(in.Photo) > 500 || in.Photo != "" && !validImageRef(in.Photo):
		return 0, ErrValidation("invalid photo")
	case in.HomeOK && in.UserID == nil:
		return 0, Err(http.StatusUnprocessableEntity, "HOME_NEEDS_ACCOUNT", "someone sent to homes needs a staff account")
	}
	tags := []string{}
	for _, t := range in.Tags {
		if t = strings.TrimSpace(t); t != "" && !slices.Contains(tags, t) {
			if len([]rune(t)) > 12 {
				return 0, ErrValidation("a tag is at most 12 characters")
			}
			tags = append(tags, t)
		}
	}
	if len(tags) > 8 {
		return 0, ErrValidation("at most 8 tags")
	}
	certs := []string{}
	for _, c := range in.Certs {
		if c = strings.TrimSpace(c); c != "" && !slices.Contains(certs, c) {
			if len([]rune(c)) > 40 {
				return 0, ErrValidation("a certificate is at most 40 characters")
			}
			certs = append(certs, c)
		}
	}
	if len(certs) > 5 {
		return 0, ErrValidation("at most 5 certificates")
	}
	if err := a.keepImageLinks(ctx, branchID, []*string{&in.Photo}); err != nil {
		return 0, err
	}
	var week [7][]Span
	if in.Week != nil {
		for i, d := range in.Week {
			s, err := cleanSpans(d)
			if err != nil {
				return 0, err
			}
			week[i] = s
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if in.LevelID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_levels WHERE id=$1 AND branch_id=$2)`,
				*in.LevelID, branchID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("level not found")
			}
		}
		if in.UserID != nil {
			// a staff account of this store
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles WHERE user_id=$1 AND branch_id=$2)`,
				*in.UserID, branchID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("this account is not on the store's staff")
			}
		}
		// who the person was on the rota before (an account given or taken)
		var was *int64
		if id != 0 {
			if err := tx.QueryRow(ctx, `SELECT user_id FROM service_staff WHERE id=$1 AND branch_id=$2`, id, branchID).Scan(&was); err != nil &&
				!isNoRows(err) {
				return err
			}
		}
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO service_staff (branch_id, user_id, name, photo, level_id, bio, tags, gender, online,
				color, sort, active, certs, home_ok) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,
				(SELECT COALESCE(max(sort), 0) + 1 FROM service_staff WHERE branch_id=$1), COALESCE($11, true), $12, $13) RETURNING id`,
				branchID, in.UserID, in.Name, in.Photo, in.LevelID, in.Bio, tags, in.Gender, in.Online, in.Color, in.Active, certs,
				in.HomeOK).Scan(&id)
			if err == nil && in.Week == nil {
				// a new person works the store's hours to start with, unless
				// their account is on the rota already
				var has bool
				if in.UserID != nil {
					if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rota_templates WHERE branch_id=$1 AND user_id=$2)`,
						branchID, *in.UserID).Scan(&has); err != nil {
						return err
					}
				}
				if !has {
					b, err := readBranch(ctx, tx, branchID)
					if err != nil {
						return err
					}
					for i := range week {
						week[i] = b.storeSpans()
					}
					in.Week = &week
				}
			}
		} else {
			err = tx.QueryRow(ctx, `UPDATE service_staff SET user_id=$3, name=$4, photo=$5, level_id=$6, bio=$7, tags=$8,
				gender=$9, online=$10, color=$11, active=COALESCE($12, active), certs=$13, home_ok=$14 WHERE id=$1 AND branch_id=$2 RETURNING id`,
				id, branchID, in.UserID, in.Name, in.Photo, in.LevelID, in.Bio, tags, in.Gender, in.Online, in.Color, in.Active, certs,
				in.HomeOK).Scan(&id)
		}
		if isUnique(err, "service_staff_user") {
			return ErrD(http.StatusConflict, "ACCOUNT_TAKEN", "this account is someone else's already", nil)
		} else if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		// the rota follows the person to their account, or back
		before, after := rotaWho{staff: id}, rotaWho{staff: id}
		if was != nil {
			before = rotaWho{user: *was}
		}
		if in.UserID != nil {
			after = rotaWho{user: *in.UserID}
		}
		if before != after {
			if err := moveRota(ctx, tx, branchID, before, after); err != nil {
				return err
			}
		}
		if in.Week != nil {
			for wd, spans := range week {
				rs := make([]RotaSpan, len(spans))
				for i, sp := range spans {
					rs[i] = RotaSpan{Start: sp[0], End: sp[1]}
				}
				if err := setTemplateDay(ctx, tx, branchID, after, wd, rs); err != nil {
					return err
				}
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "booking.staff_saved", map[string]any{"staff_id": id, "name": in.Name,
			"level_id": in.LevelID, "active": in.Active}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{BranchID: branchID}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	return id, err
}

// SortServiceStaff puts a store's people in the order of ids.
func (a *App) SortServiceStaff(ctx context.Context, branchID int64, ids []int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		for i, id := range ids {
			if _, err := tx.Exec(ctx, `UPDATE service_staff SET sort=$3 WHERE id=$1 AND branch_id=$2`, id, branchID, i+1); err != nil {
				return err
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// ---- a day's hours and time off (§6.3) ----

// StaffDay is one person's own hours on one day ([] = a day off).
// SetStaffDay gives a person their own hours on a day (nil hours = back to
// the week's): their shifts that day on the rota (docs/STAFF_REQUEST_DESIGN.md §6.1).
func (a *App) SetStaffDay(ctx context.Context, branchID, staffID int64, day string, hours *[]Span, note string, actor Actor) error {
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return ErrValidation("day is YYYY-MM-DD")
	}
	// the day's note is kept with it and shown on the calendar (review
	// 5b80f72 B14-19); back to the week, the day has none
	note = strings.TrimSpace(note)
	if hours == nil {
		note = ""
	}
	if len([]rune(note)) > 50 {
		return ErrValidation("the day's note is at most 50 characters")
	}
	var spans []Span
	if hours != nil {
		var err error
		if spans, err = cleanSpans(*hours); err != nil {
			return err
		}
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return err
	}
	loc := b.location()
	d, _ := time.ParseInLocation(dayFmt, day, loc)
	monday := mondayOf(d)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var user *int64
		err := tx.QueryRow(ctx, `SELECT user_id FROM service_staff WHERE id=$1 AND branch_id=$2`, staffID, branchID).Scan(&user)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		who := whoOf(user, &staffID)
		var by *int64
		if actor.Type == "staff" && actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := makeWeek(ctx, tx, branchID, loc, monday, by, true); err != nil {
			return err
		}
		uid, sid := who.args()
		if _, err := tx.Exec(ctx, `DELETE FROM rota_shifts WHERE branch_id=$1 AND day=$2::date AND user_id IS NOT DISTINCT FROM $3
			AND staff_id IS NOT DISTINCT FROM $4`, branchID, day, uid, sid); err != nil {
			return err
		}
		var add []RotaSpan
		if hours == nil {
			tmpl, err := loadRotaTemplates(ctx, tx, branchID)
			if err != nil {
				return err
			}
			add = tmpl[who.key()][int(d.Weekday())]
		} else {
			for _, sp := range spans {
				add = append(add, RotaSpan{Start: sp[0], End: sp[1]})
			}
		}
		for _, sp := range add {
			if err := addRotaShift(ctx, tx, branchID, loc, monday, d, who, sp, "manual"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM service_staff_day_notes WHERE staff_id=$1 AND day=$2::date`, staffID, day); err != nil {
			return err
		}
		if note != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO service_staff_day_notes (staff_id, day, note) VALUES ($1, $2::date, $3)`,
				staffID, day, note); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "booking.staff_day", map[string]any{"staff_id": staffID, "day": day,
			"hours": spans, "back_to_week": hours == nil, "note": note}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}

// moveRota hands a person's rota (the template, the shifts from today) to
// who they now are: someone who serves given an account, or the other way.
func moveRota(ctx context.Context, tx pgx.Tx, branchID int64, from, to rotaWho) error {
	fu, fs := from.args()
	tu, ts := to.args()
	// an account already on the rota keeps its own
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rota_templates WHERE branch_id=$1 AND user_id IS NOT DISTINCT FROM $2
		AND staff_id IS NOT DISTINCT FROM $3)`, branchID, tu, ts).Scan(&has); err != nil {
		return err
	}
	if !has {
		if _, err := tx.Exec(ctx, `UPDATE rota_templates SET user_id=$4, staff_id=$5 WHERE branch_id=$1 AND user_id IS NOT DISTINCT FROM $2
			AND staff_id IS NOT DISTINCT FROM $3`, branchID, fu, fs, tu, ts); err != nil {
			return err
		}
	} else if _, err := tx.Exec(ctx, `DELETE FROM rota_templates WHERE branch_id=$1 AND user_id IS NOT DISTINCT FROM $2
		AND staff_id IS NOT DISTINCT FROM $3`, branchID, fu, fs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE rota_shifts SET user_id=$4, staff_id=$5 WHERE branch_id=$1 AND user_id IS NOT DISTINCT FROM $2
		AND staff_id IS NOT DISTINCT FROM $3 AND NOT open AND ends_at > now()`, branchID, fu, fs, tu, ts)
	return err
}

// ---- rooms and beds (docs/SERVICE_DESIGN.md §5.3) ----

type ResourceKind struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Capacity int    `json:"capacity"`
	TidyMin  int    `json:"tidy_min"`
	Fee      int64  `json:"fee"`
	Sort     int    `json:"sort"`
	// Timed makes the kind tables charged by the time used (G6); nil for
	// rooms booked by the service.
	Timed *TimedPlan `json:"timed"`
	// Resources are the rooms of this kind, in order.
	Resources []Resource `json:"resources"`
}

type Resource struct {
	ID     int64  `json:"id"`
	KindID int64  `json:"kind_id"`
	Name   string `json:"name"`
	Fee    *int64 `json:"fee"`
	Online bool   `json:"online"`
	Active bool   `json:"active"`
	Color  string `json:"color"`
	Sort   int    `json:"sort"`
}

// fee is what the room costs a guest (G5): its own, or its kind's.
func (r *Resource) fee(k *ResourceKind) int64 {
	if r.Fee != nil {
		return *r.Fee
	}
	return k.Fee
}

func loadResourceKinds(ctx context.Context, q Querier, branchID int64) ([]*ResourceKind, error) {
	rows, err := q.Query(ctx, `SELECT id, name, name_en, capacity, tidy_min, fee, sort, timed FROM resource_kinds
		WHERE branch_id=$1 AND NOT archived ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	out := []*ResourceKind{}
	byID := map[int64]*ResourceKind{}
	for rows.Next() {
		k := &ResourceKind{Resources: []Resource{}}
		var timed []byte
		if err := rows.Scan(&k.ID, &k.Name, &k.NameEn, &k.Capacity, &k.TidyMin, &k.Fee, &k.Sort, &timed); err != nil {
			rows.Close()
			return nil, err
		}
		if timed != nil {
			k.Timed = &TimedPlan{}
			if err := json.Unmarshal(timed, k.Timed); err != nil {
				rows.Close()
				return nil, wrap("timed plan", err)
			}
		}
		out = append(out, k)
		byID[k.ID] = k
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT id, kind_id, name, fee, online, active, color, sort FROM resources
		WHERE branch_id=$1 ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Resource
		if err := rows.Scan(&r.ID, &r.KindID, &r.Name, &r.Fee, &r.Online, &r.Active, &r.Color, &r.Sort); err != nil {
			return nil, err
		}
		if k := byID[r.KindID]; k != nil {
			k.Resources = append(k.Resources, r)
		}
	}
	return out, rows.Err()
}

// ResourceKinds lists a store's kinds of room with their rooms.
func (a *App) ResourceKinds(ctx context.Context, branchID int64) ([]*ResourceKind, error) {
	return loadResourceKinds(ctx, a.DB, branchID)
}

// SaveResourceKind creates (id 0) or updates a kind of room and its rooms
// (kept by id, new without; a room left out is switched off, not deleted:
// past orders name it).
func (a *App) SaveResourceKind(ctx context.Context, branchID, id int64, in ResourceKind, actor Actor) (int64, error) {
	in.Name, in.NameEn = strings.TrimSpace(in.Name), strings.TrimSpace(in.NameEn)
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 30 || len(in.NameEn) > 60:
		return 0, ErrValidation("the kind needs a name of at most 30 characters")
	case in.Capacity < 1 || in.Capacity > 10:
		return 0, ErrValidation("a room takes 1 to 10 guests")
	case in.TidyMin < 0 || in.TidyMin > 240:
		return 0, ErrValidation("tidying takes 0 to 240 minutes")
	case in.Fee < 0 || in.Fee > 100000000:
		return 0, ErrValidation("the fee is out of range")
	case len(in.Resources) > 100:
		return 0, ErrValidation("at most 100 rooms of a kind")
	}
	var timed []byte
	if in.Timed != nil {
		// a table is charged by its time, not by a room fee (G6, G5)
		if err := in.Timed.clean(); err != nil {
			return 0, err
		}
		if in.Fee != 0 || slices.ContainsFunc(in.Resources, func(r Resource) bool { return r.Fee != nil && *r.Fee != 0 }) {
			return 0, ErrValidation("a table charged by the time has no room fee")
		}
		timed, _ = json.Marshal(in.Timed)
		for i := range in.Resources {
			in.Resources[i].Fee = nil
		}
	}
	names := map[string]bool{}
	for i := range in.Resources {
		r := &in.Resources[i]
		r.Name = strings.TrimSpace(r.Name)
		if r.Name == "" || len([]rune(r.Name)) > 30 {
			return 0, ErrValidation("every room needs a name of at most 30 characters")
		}
		if names[r.Name] {
			return 0, ErrValidation("two rooms have the same name")
		}
		names[r.Name] = true
		if r.Fee != nil && (*r.Fee < 0 || *r.Fee > 100000000) {
			return 0, ErrValidation("a room's fee is out of range")
		}
		if r.Color != "" && !colorRe.MatchString(r.Color) {
			return 0, ErrValidation("the colour is #rrggbb")
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO resource_kinds (branch_id, name, name_en, capacity, tidy_min, fee, timed, sort)
				VALUES ($1,$2,$3,$4,$5,$6,$7,(SELECT COALESCE(max(sort), 0) + 1 FROM resource_kinds WHERE branch_id=$1)) RETURNING id`,
				branchID, in.Name, in.NameEn, in.Capacity, in.TidyMin, in.Fee, timed).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE resource_kinds SET name=$3, name_en=$4, capacity=$5, tidy_min=$6, fee=$7, timed=$8
				WHERE id=$1 AND branch_id=$2 AND NOT archived RETURNING id`,
				id, branchID, in.Name, in.NameEn, in.Capacity, in.TidyMin, in.Fee, timed).Scan(&id)
		}
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		keep := []int64{}
		for i, r := range in.Resources {
			active := r.Active || r.ID == 0
			if r.ID != 0 {
				tag, err := tx.Exec(ctx, `UPDATE resources SET name=$4, fee=$5, online=$6, active=$7, color=$8, sort=$9
					WHERE id=$1 AND branch_id=$2 AND kind_id=$3`, r.ID, branchID, id, r.Name, r.Fee, r.Online, active, r.Color, i+1)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return ErrNotFound
				}
				keep = append(keep, r.ID)
				continue
			}
			var rid int64
			if err := tx.QueryRow(ctx, `INSERT INTO resources (branch_id, kind_id, name, fee, online, active, color, sort)
				VALUES ($1,$2,$3,$4,$5,true,$6,$7) RETURNING id`, branchID, id, r.Name, r.Fee, r.Online, r.Color, i+1).Scan(&rid); err != nil {
				return err
			}
			keep = append(keep, rid)
		}
		if _, err := tx.Exec(ctx, `UPDATE resources SET active=false WHERE branch_id=$1 AND kind_id=$2 AND NOT id = ANY($3)`,
			branchID, id, keep); err != nil {
			return err
		}
		if in.Timed != nil {
			if err := ensureTableService(ctx, tx, branchID, id, in.Name, in.NameEn, *in.Timed); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "booking.rooms_saved", map[string]any{"kind_id": id, "name": in.Name,
			"fee": in.Fee, "rooms": len(in.Resources), "timed": in.Timed}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{BranchID: branchID}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	return id, err
}

// ArchiveResourceKind takes a kind of room out of use: its rooms are
// switched off and services stop using it.
func (a *App) ArchiveResourceKind(ctx context.Context, branchID, id int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE resource_kinds SET archived=true WHERE id=$1 AND branch_id=$2`, id, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		// bookings on it, or a table of it in use, are moved or finished
		// first: they would have nowhere to go (review 5b80f72 B14-15)
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM order_items i JOIN orders o ON o.id = i.order_id
				WHERE o.branch_id=$2 AND o.kind='service' AND i.line_kind='service' AND i.prep_status <> 'cancelled'
					AND o.service_status IN ('pending', 'booked', 'arrived', 'in_service', 'to_pay')
					AND (i.resource_kind_id = $1 OR i.resource_id IN (SELECT r.id FROM resources r WHERE r.kind_id = $1)))
			OR EXISTS (SELECT 1 FROM timed_sessions t JOIN resources r ON r.id = t.resource_id
				WHERE r.kind_id=$1 AND t.state IN ('planned', 'running'))`, id, branchID).Scan(&used); err != nil {
			return err
		}
		if used {
			return Err(http.StatusConflict, "KIND_IN_USE", "this kind has bookings or tables in use: move or finish them first")
		}
		if _, err := tx.Exec(ctx, `UPDATE resources SET active=false WHERE kind_id=$1`, id); err != nil {
			return err
		}
		// its tables' own service books nothing without it: it goes too
		if _, err := tx.Exec(ctx, `UPDATE menu_items i SET archived=true, published=false
			WHERE i.branch_id=$2 AND i.book_shape='timed' AND NOT i.archived
				AND EXISTS (SELECT 1 FROM menu_item_resource_kinds x WHERE x.item_id = i.id AND x.kind_id = $1)
				AND NOT EXISTS (SELECT 1 FROM menu_item_resource_kinds x WHERE x.item_id = i.id AND x.kind_id <> $1)`,
			id, branchID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM menu_item_resource_kinds WHERE kind_id=$1`, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "booking.rooms_archived", map[string]any{"kind_id": id}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// ---- time off the books (锁定时间, §6.3) ----

// Lock is a stretch a person or a room takes no bookings.
type Lock struct {
	ID         int64     `json:"id"`
	StaffID    *int64    `json:"staff_id"`
	ResourceID *int64    `json:"resource_id"`
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	Note       string    `json:"note"`
}

// AddLock takes a person or a room off the books for a while. It may not
// cover a booking: that is moved first (or forced, which a lock never is).
func (a *App) AddLock(ctx context.Context, branchID int64, in Lock, actor Actor) (int64, error) {
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case (in.StaffID == nil) == (in.ResourceID == nil):
		return 0, ErrValidation("a lock is for one person or one room")
	case !in.To.After(in.From) || in.To.Sub(in.From) > 31*24*time.Hour:
		return 0, ErrValidation("a lock lasts up to 31 days, from before to")
	case len([]rune(in.Note)) > 60:
		return 0, ErrValidation("the note is at most 60 characters")
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if in.StaffID != nil {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_staff WHERE id=$1 AND branch_id=$2)`, *in.StaffID, branchID).Scan(&ok); err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM resources WHERE id=$1 AND branch_id=$2)`, *in.ResourceID, branchID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		err := tx.QueryRow(ctx, `INSERT INTO service_busy (branch_id, staff_id, resource_id, during, kind, note, created_by)
			VALUES ($1,$2,$3,tstzrange($4,$5),'lock',$6,$7) RETURNING id`,
			branchID, in.StaffID, in.ResourceID, in.From, in.To, in.Note, by).Scan(&id)
		if isBusyClash(err) {
			return errSlotTaken
		} else if err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "booking.locked", map[string]any{"lock_id": id, "staff_id": in.StaffID,
			"resource_id": in.ResourceID, "from": in.From, "to": in.To, "note": in.Note}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	return id, err
}

// DeleteLock puts the time back on the books.
func (a *App) DeleteLock(ctx context.Context, branchID, id int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM service_busy WHERE id=$1 AND branch_id=$2 AND kind='lock'`, id, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := audit(ctx, tx, branchID, 0, actor, "booking.unlocked", map[string]any{"lock_id": id}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}

// errSlotTaken: someone else took the time meanwhile (§7.2).
var errSlotTaken = Err(http.StatusConflict, "SLOT_TAKEN", "this time was just taken, please pick another")

// isBusyClash says err is one of service_busy's no-overlap constraints
// (an exclusion violation).
func isBusyClash(err error) bool {
	var pg *pgconn.PgError
	// the way to a home and back is a third (00171; review 5b80f72 B14-6)
	return errors.As(err, &pg) && pg.Code == "23P01" &&
		(pg.ConstraintName == "service_busy_staff" || pg.ConstraintName == "service_busy_resource" ||
			pg.ConstraintName == "service_busy_staff_trip")
}
