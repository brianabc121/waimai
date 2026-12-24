package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Classes (课程名额, docs/SERVICE_DESIGN.md §5.11, G9, Q36): a class is a
// service booked as a seat of one of its sessions. The store puts sessions
// on its timetable (the day and time, the teacher, the room, the seats and
// how many of them guests can book online); the teacher and the room are
// taken once per session (service_busy kind class), not per seat.
//
// A seat booked is a service order of one line, quantity 1, at the class's
// price (G9), paid at the store like any service order, mostly with a card
// (次卡, BK6). A full session takes a waitlist: when a seat frees up before
// the store's cut (two hours before by default), the first one waiting gets
// it and is told. A seat given up after the store's late cut (four hours
// before by default), or missed, can take one use of the guest's card when
// the store says so (Q36, off by default): no order, a journal pack_forfeit
// (docs/BALANCE_CHECK.md W25), given back if the store takes the miss back.

// Seat states.
const (
	SeatBooked      = "booked"
	SeatWaitlist    = "waitlist"
	SeatAttended    = "attended"
	SeatCancelled   = "cancelled"
	SeatLateCancel  = "late_cancel"
	SeatNoShow      = "no_show"
	SeatWaitExpired = "wait_expired"
)

var (
	errClassNoMove    = Err(http.StatusConflict, "CLASS_NO_MOVE", "a class seat does not move: give it up and book another session")
	errClassGone      = Err(http.StatusConflict, "CLASS_CANCELLED", "this class was cancelled")
	errClassStarted   = Err(http.StatusConflict, "CLASS_STARTED", "this class has started")
	errClassAlready   = Err(http.StatusConflict, "CLASS_ALREADY", "you have a seat or a place on the waitlist of this class already")
	errClassWaitShut  = Err(http.StatusConflict, "CLASS_WAIT_CLOSED", "the waitlist of this class is closed")
	errClassNotOnline = Err(http.StatusConflict, "ITEM_UNAVAILABLE", "this class cannot be booked online")
	// a guest who often missed books a seat through the store (R8)
	errClassAskStore = Err(http.StatusConflict, "CLASS_ASK_STORE", "please ask the store to book this class for you")
)

// ClassSession is a session on the timetable with how full it is.
type ClassSession struct {
	ID          int64     `json:"id"`
	ItemID      int64     `json:"item_id"`
	Name        string    `json:"name"`
	NameEn      string    `json:"name_en"`
	Price       int64     `json:"price"`
	StaffID     *int64    `json:"staff_id"`
	StaffName   string    `json:"staff_name"`
	ResourceID  *int64    `json:"resource_id"`
	RoomName    string    `json:"room_name"`
	StartsAt    time.Time `json:"starts_at"`
	EndsAt      time.Time `json:"ends_at"`
	Seats       int       `json:"seats"`
	OnlineSeats int       `json:"online_seats"`
	// Booked are the seats taken (booked and here), Online the ones of them
	// guests booked online, Attended the ones here, Waiting the waitlist.
	Booked       int    `json:"booked"`
	Online       int    `json:"online"`
	Attended     int    `json:"attended"`
	Waiting      int    `json:"waiting"`
	SeriesID     *int64 `json:"series_id"`
	Note         string `json:"note"`
	Cancelled    bool   `json:"cancelled"`
	CancelReason string `json:"cancel_reason"`
	// For guests: the seats they can still book online, whether the
	// waitlist takes them, and their own seat.
	Left     int     `json:"left"`
	WaitOpen bool    `json:"wait_open"`
	Mine     *MySeat `json:"mine,omitempty"`
	// Roster is the seats (the store's and the teacher's views); Branch
	// the store, on the teacher's day across stores.
	Roster   []Seat `json:"roster,omitempty"`
	Branch   int64  `json:"branch_id,omitempty"`
	Timezone string `json:"timezone,omitempty"`
}

// MySeat is a guest's own seat in a session.
type MySeat struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	// WaitPos is the place on the waitlist, 1 first.
	WaitPos    int    `json:"wait_pos,omitempty"`
	PublicNo   string `json:"public_no,omitempty"`
	OrderToken string `json:"order_token,omitempty"`
}

// Seat is a seat as the store sees it (the roster).
type Seat struct {
	ID          int64     `json:"id"`
	Phone       string    `json:"phone"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	WaitNo      *int      `json:"wait_no"`
	Online      bool      `json:"online"`
	ByStore     bool      `json:"by_store"`
	OrderID     *int64    `json:"order_id"`
	PublicNo    string    `json:"public_no"`
	OrderStatus string    `json:"order_status"`
	Total       int64     `json:"total"`
	Paid        bool      `json:"paid"`
	PackPaid    int64     `json:"pack_paid"`
	PayType     string    `json:"pay_type"`
	CreatedAt   time.Time `json:"created_at"`
	// Card is the guest's card this class can be paid with ("课包 6/10").
	Card      string `json:"card"`
	CardLeft  int    `json:"card_left"`
	CardUses  int    `json:"card_uses"`
	Forfeited int64  `json:"forfeited"`
}

// classRow is a session read under its lock.
type classRow struct {
	ClassSession
	BranchID    int64
	CancelledAt *time.Time
	item        *Item
}

// classPlan is the session a seat's order is written for (book).
type classPlan struct {
	*classRow
	promoted bool
}

const classCols = `s.id, s.branch_id, s.item_id, m.name, m.name_en, m.price, s.staff_id, COALESCE(st.name, ''), s.resource_id,
	COALESCE(r.name, ''), s.starts_at, s.ends_at, s.seats, s.online_seats, s.series_id, s.note, s.cancelled_at, s.cancel_reason,
	(SELECT count(*)::int FROM class_seats x WHERE x.session_id = s.id AND x.status IN ('booked', 'attended')),
	(SELECT count(*)::int FROM class_seats x WHERE x.session_id = s.id AND x.status IN ('booked', 'attended') AND x.online),
	(SELECT count(*)::int FROM class_seats x WHERE x.session_id = s.id AND x.status = 'attended'),
	(SELECT count(*)::int FROM class_seats x WHERE x.session_id = s.id AND x.status = 'waitlist')`

const classFrom = `class_sessions s JOIN menu_items m ON m.id = s.item_id
	LEFT JOIN service_staff st ON st.id = s.staff_id LEFT JOIN resources r ON r.id = s.resource_id`

func scanClass(row interface{ Scan(...any) error }) (*classRow, error) {
	c := &classRow{}
	err := row.Scan(&c.ID, &c.BranchID, &c.ItemID, &c.Name, &c.NameEn, &c.Price, &c.StaffID, &c.StaffName, &c.ResourceID,
		&c.RoomName, &c.StartsAt, &c.EndsAt, &c.Seats, &c.OnlineSeats, &c.SeriesID, &c.Note, &c.CancelledAt, &c.CancelReason,
		&c.Booked, &c.Online, &c.Attended, &c.Waiting)
	c.Cancelled = c.CancelledAt != nil
	return c, err
}

// lockClass reads a session of the store under its row lock.
func lockClass(ctx context.Context, tx pgx.Tx, branchID, id int64) (*classRow, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM class_sessions WHERE id=$1 AND branch_id=$2 FOR UPDATE`, id, branchID); err != nil {
		return nil, err
	}
	return readClass(ctx, tx, branchID, id)
}

func readClass(ctx context.Context, q Querier, branchID, id int64) (*classRow, error) {
	c, err := scanClass(q.QueryRow(ctx, `SELECT `+classCols+` FROM `+classFrom+` WHERE s.id=$1 AND s.branch_id=$2`, id, branchID))
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return c, err
}

// full says no seat is left: for guests online, none of the online seats.
func (c *classRow) full(online bool) bool {
	return c.Booked >= c.Seats || (online && c.Online >= c.OnlineSeats)
}

// waitOpen says the waitlist still takes guests and moves up.
func (c *classRow) waitOpen(set BookingSettings, now time.Time) bool {
	return c.CancelledAt == nil && now.Before(c.StartsAt.Add(-time.Duration(set.ClassWaitMin)*time.Minute))
}

// lateFrom is when giving a seat up becomes a late cancel.
func (c *classRow) lateFrom(set BookingSettings) time.Time {
	return c.StartsAt.Add(-time.Duration(set.ClassLateMin) * time.Minute)
}

// classItem is the class a session is of, as the store sells it now.
func classItem(ctx context.Context, q Querier, branchID, itemID int64) (*Item, error) {
	items, err := loadItems(ctx, q, branchID, false)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.ID == itemID && it.Kind == ItemService && it.Service != nil && it.Service.BookShape == ShapeClass {
			return it, nil
		}
	}
	return nil, Err(http.StatusUnprocessableEntity, "VALIDATION", "pick a class (a service booked as seats)")
}

// classLines prices the seat's line: the class at its price, with the
// session's teacher and room, taking no time of its own (book).
func classLines(ctx context.Context, q Querier, b *Branch, in *BookingInput, customer bool) (*bookBook, []svcLine, error) {
	c := in.class
	if c.item == nil {
		it, err := classItem(ctx, q, b.ID, c.ItemID)
		if err != nil {
			return nil, nil, err
		}
		c.item = it
	}
	p := &planLine{in: ServiceLineInput{ItemID: c.ItemID, Guest: 1}, item: c.item, sharedWith: -1,
		start: c.StartsAt, end: c.EndsAt, tidy: c.EndsAt}
	if c.StaffID != nil {
		p.staff, p.chosen = []int64{*c.StaffID}, []bool{false}
	}
	bk := &bookBook{b: b, loc: b.location(), byStaff: map[int64]*ServiceStaff{}}
	lines, err := pricePlan(ctx, q, b, bk, []*planLine{p}, in.Lang, customer)
	if err != nil {
		return nil, nil, err
	}
	if c.ResourceID != nil {
		id := *c.ResourceID
		lines[0].resID = &id
	}
	return bk, lines, nil
}

// ---- the timetable ----

// ClassWeek is the store's timetable for some days, with what can be put
// on it.
type ClassWeek struct {
	From     string         `json:"from"`
	Days     int            `json:"days"`
	Timezone string         `json:"timezone"`
	Sessions []ClassSession `json:"sessions"`
	Items    []ClassItem    `json:"items"`
	Rules    ClassRules     `json:"rules"`
}

// ClassItem is a class the store sells.
type ClassItem struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	NameEn    string  `json:"name_en"`
	Price     int64   `json:"price"`
	Minutes   int     `json:"minutes"`
	StaffNeed int     `json:"staff_need"`
	StaffIDs  []int64 `json:"staff_ids"`
	RoomKinds []int64 `json:"room_kinds"`
	Online    bool    `json:"online"`
	Published bool    `json:"published"`
}

// ClassRules are the store's rules for classes as guests and staff see them.
type ClassRules struct {
	WaitMin int  `json:"wait_min"`
	LateMin int  `json:"late_min"`
	Deduct  bool `json:"deduct"`
}

func classRules(b *Branch) ClassRules {
	set := b.booking()
	return ClassRules{WaitMin: set.ClassWaitMin, LateMin: set.ClassLateMin, Deduct: set.ClassDeduct}
}

// ClassWeekOf reads the store's sessions from day ("" today) for days days.
func (a *App) ClassWeekOf(ctx context.Context, branchID int64, day string, days int) (*ClassWeek, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	from, err := dayIn(b, day)
	if err != nil {
		return nil, err
	}
	if days < 1 || days > 31 {
		days = 7
	}
	out := &ClassWeek{From: from.Format("2006-01-02"), Days: days, Timezone: b.Timezone, Sessions: []ClassSession{},
		Items: []ClassItem{}, Rules: classRules(b)}
	if out.Sessions, err = listClasses(ctx, a.DB, `s.branch_id=$1 AND s.starts_at >= $2 AND s.starts_at < $3`, branchID, from,
		from.AddDate(0, 0, days)); err != nil {
		return nil, err
	}
	items, err := loadItems(ctx, a.DB, branchID, false)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.Kind != ItemService || it.Service == nil || it.Service.BookShape != ShapeClass {
			continue
		}
		ci := ClassItem{ID: it.ID, Name: it.Name, NameEn: it.NameEn, Price: it.Price, Minutes: it.Service.length(),
			StaffNeed: it.Service.StaffNeed, StaffIDs: it.Service.StaffIDs, RoomKinds: it.Service.RoomKinds,
			Online: it.Service.OnlineBookable, Published: it.Published}
		if ci.StaffIDs == nil {
			ci.StaffIDs = []int64{}
		}
		if ci.RoomKinds == nil {
			ci.RoomKinds = []int64{}
		}
		out.Items = append(out.Items, ci)
	}
	return out, nil
}

func listClasses(ctx context.Context, q Querier, where string, args ...any) ([]ClassSession, error) {
	out := []ClassSession{}
	err := rowsEach(ctx, q, `SELECT `+classCols+` FROM `+classFrom+` WHERE `+where+` ORDER BY s.starts_at, s.id`, args,
		func(r pgx.Rows) error {
			c, err := scanClass(r)
			if err != nil {
				return err
			}
			out = append(out, c.ClassSession)
			return nil
		})
	return out, err
}

// ClassOf is one session with its roster.
func (a *App) ClassOf(ctx context.Context, branchID, id int64) (*ClassSession, error) {
	c, err := readClass(ctx, a.DB, branchID, id)
	if err != nil {
		return nil, err
	}
	out := c.ClassSession
	if out.Roster, err = classRoster(ctx, a.DB, c); err != nil {
		return nil, err
	}
	return &out, nil
}

// classRoster lists a session's seats: the seats taken first, then the
// waitlist, then the ones given up.
func classRoster(ctx context.Context, q Querier, c *classRow) ([]Seat, error) {
	out := []Seat{}
	err := rowsEach(ctx, q, `SELECT x.id, x.phone, x.name, x.status, x.wait_no, x.online, x.by_store, x.order_id,
			COALESCE(o.public_no, ''), COALESCE(o.service_status, ''), COALESCE(o.total, 0), COALESCE(o.payment_status = 'paid', false),
			COALESCE(o.pack_paid, 0), COALESCE(o.pay_type, ''), x.created_at,
			COALESCE(k.name, ''), COALESCE(k.uses_left, 0), COALESCE(k.uses, 0),
			COALESCE((SELECT sum(f.principal) FROM pack_forfeits f WHERE f.seat_id = x.id AND f.returned_at IS NULL), 0)
		FROM class_seats x LEFT JOIN orders o ON o.id = x.order_id
		LEFT JOIN LATERAL (SELECT p.name, p.uses_left, p.uses FROM customer_packs p JOIN customers cu ON cu.id = p.customer_id
			WHERE p.branch_id = x.branch_id AND cu.phone = x.phone AND p.status = 'active' AND p.uses_left > 0
				AND (p.expires_at IS NULL OR p.expires_at > now()) AND $2 = ANY(p.item_ids)
			ORDER BY p.expires_at NULLS LAST, p.id LIMIT 1) k ON true
		WHERE x.session_id = $1
		ORDER BY CASE x.status WHEN 'attended' THEN 0 WHEN 'booked' THEN 0 WHEN 'waitlist' THEN 1 ELSE 2 END,
			x.wait_no NULLS FIRST, x.id`, []any{c.ID, c.ItemID}, func(r pgx.Rows) error {
		var s Seat
		if err := r.Scan(&s.ID, &s.Phone, &s.Name, &s.Status, &s.WaitNo, &s.Online, &s.ByStore, &s.OrderID, &s.PublicNo,
			&s.OrderStatus, &s.Total, &s.Paid, &s.PackPaid, &s.PayType, &s.CreatedAt, &s.Card, &s.CardLeft, &s.CardUses,
			&s.Forfeited); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// ClassInput puts a session on the timetable (Weeks: the same time each
// week, 1 to 12 sessions) or changes one (the teacher, the room, the seats
// and the note; not the class or the time).
type ClassInput struct {
	ItemID      int64     `json:"item_id"`
	StaffID     *int64    `json:"staff_id"`
	ResourceID  *int64    `json:"resource_id"`
	Start       time.Time `json:"start"`
	Seats       int       `json:"seats"`
	OnlineSeats int       `json:"online_seats"`
	Weeks       int       `json:"weeks"`
	Note        string    `json:"note"`
	// Force puts it in where the teacher or the room is taken.
	Force bool `json:"force"`
}

// classTaken says which of the stretches find the teacher or the room taken
// (skipping session skip's own).
func classTaken(ctx context.Context, q Querier, branchID int64, staff, room *int64, spans [][2]time.Time, skip int64) ([]time.Time, error) {
	var out []time.Time
	for _, sp := range spans {
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_busy WHERE branch_id=$1 AND NOT forced
			AND during && tstzrange($2, $3) AND COALESCE(class_id, 0) <> $6
			AND ((staff_id = $4 AND kind <> 'trip') OR resource_id = $5))`, branchID, sp[0], sp[1], staff, room, skip).Scan(&taken); err != nil {
			return nil, err
		}
		if taken {
			out = append(out, sp[0])
		}
	}
	return out, nil
}

// takeClass writes what a session takes: its teacher and its room.
func takeClass(ctx context.Context, tx pgx.Tx, branchID, id int64, staff, room *int64, from, to time.Time, forced bool) error {
	for _, who := range [][2]*int64{{staff, nil}, {nil, room}} {
		if who[0] == nil && who[1] == nil {
			continue
		}
		_, err := tx.Exec(ctx, `INSERT INTO service_busy (branch_id, class_id, staff_id, resource_id, during, kind, forced)
			VALUES ($1,$2,$3,$4,tstzrange($5,$6),'class',$7)`, branchID, id, who[0], who[1], from, to, forced)
		if isBusyClash(err) {
			return errSlotTaken
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// checkClassWho checks the teacher and the room of a class.
func checkClassWho(ctx context.Context, q Querier, b *Branch, it *Item, staff, room *int64) error {
	if it.Service.StaffNeed > 0 && staff == nil {
		return ErrValidation("pick who teaches it")
	}
	if staff != nil {
		people, err := loadStaff(ctx, q, b.ID, false)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(people, func(s *ServiceStaff) bool { return s.ID == *staff }) ||
			(len(it.Service.StaffIDs) > 0 && !slices.Contains(it.Service.StaffIDs, *staff)) {
			return ErrValidation("this person does not teach this class")
		}
	}
	if len(it.Service.RoomKinds) > 0 && room == nil {
		return ErrValidation("pick the room")
	}
	if room != nil {
		kinds, err := loadResourceKinds(ctx, q, b.ID)
		if err != nil {
			return err
		}
		ok := false
		for _, k := range kinds {
			for _, r := range k.Resources {
				if r.ID == *room && r.Active && (len(it.Service.RoomKinds) == 0 || slices.Contains(it.Service.RoomKinds, k.ID)) {
					ok = true
				}
			}
		}
		if !ok {
			return ErrValidation("this class is not held in this room")
		}
	}
	return nil
}

func (in *ClassInput) clean() error {
	in.Note = strings.TrimSpace(in.Note)
	if in.Weeks == 0 {
		in.Weeks = 1
	}
	switch {
	case in.Seats < 1 || in.Seats > 500:
		return ErrValidation("a class has 1 to 500 seats")
	case in.OnlineSeats < 0 || in.OnlineSeats > in.Seats:
		return ErrValidation("the seats booked online are at most all the seats")
	case in.Weeks < 1 || in.Weeks > 12:
		return ErrValidation("repeat it for 1 to 12 weeks")
	case len([]rune(in.Note)) > 200:
		return ErrValidation("the note is at most 200 characters")
	}
	return nil
}

// errClassClash says which dates find the teacher or the room taken.
func errClassClash(b *Branch, at []time.Time) error {
	days := make([]string, len(at))
	for i, t := range at {
		days[i] = t.In(b.location()).Format("2006-01-02 15:04")
	}
	return ErrD(http.StatusConflict, "SLOT_TAKEN", "the teacher or the room is taken then", map[string]any{"dates": days})
}

// SaveClass puts sessions on the timetable (id 0) or changes one. It
// returns the session (the first of them).
func (a *App) SaveClass(ctx context.Context, branchID, id int64, in ClassInput, actor Actor) (int64, error) {
	if err := in.clean(); err != nil {
		return 0, err
	}
	var out int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		if id != 0 {
			out = id
			return a.editClass(ctx, tx, b, id, in, actor)
		}
		it, err := classItem(ctx, tx, b.ID, in.ItemID)
		if err != nil {
			return err
		}
		if in.Start.IsZero() {
			return ErrValidation("pick a time")
		}
		if err := checkClassWho(ctx, tx, b, it, in.StaffID, in.ResourceID); err != nil {
			return err
		}
		loc := b.location()
		start := in.Start.In(loc)
		length := time.Duration(it.Service.length()) * time.Minute
		var spans [][2]time.Time
		for w := 0; w < in.Weeks; w++ {
			// the same time of day each week, whatever the clocks do
			s := time.Date(start.Year(), start.Month(), start.Day()+7*w, start.Hour(), start.Minute(), 0, 0, loc)
			spans = append(spans, [2]time.Time{s, s.Add(length)})
		}
		if !in.Force {
			taken, err := classTaken(ctx, tx, b.ID, in.StaffID, in.ResourceID, spans, 0)
			if err != nil {
				return err
			}
			if len(taken) > 0 {
				return errClassClash(b, taken)
			}
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		var series *int64
		for i, sp := range spans {
			var sid int64
			if err := tx.QueryRow(ctx, `INSERT INTO class_sessions (branch_id, item_id, staff_id, resource_id, starts_at, ends_at,
				seats, online_seats, series_id, note, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
				b.ID, it.ID, in.StaffID, in.ResourceID, sp[0], sp[1], in.Seats, in.OnlineSeats, series, in.Note, by).Scan(&sid); err != nil {
				return err
			}
			if i == 0 {
				out = sid
				if in.Weeks > 1 {
					series = &sid
					if _, err := tx.Exec(ctx, `UPDATE class_sessions SET series_id=id WHERE id=$1`, sid); err != nil {
						return err
					}
				}
			}
			if err := takeClass(ctx, tx, b.ID, sid, in.StaffID, in.ResourceID, sp[0], sp[1], in.Force); err != nil {
				return err
			}
		}
		return audit(ctx, tx, b.ID, 0, actor, "class.scheduled", map[string]any{"session": out, "item": it.ID,
			"start": spans[0][0], "weeks": in.Weeks, "seats": in.Seats, "online": in.OnlineSeats, "forced": in.Force})
	})
	return out, err
}

// editClass changes a session's teacher, room, seats and note. Seats never
// go below the seats taken; more seats let the waitlist in.
func (a *App) editClass(ctx context.Context, tx pgx.Tx, b *Branch, id int64, in ClassInput, actor Actor) error {
	c, err := lockClass(ctx, tx, b.ID, id)
	if err != nil {
		return err
	}
	if c.Cancelled {
		return errClassGone
	}
	if !time.Now().Before(c.EndsAt) {
		return errServiceState("this class is over")
	}
	if in.Seats < c.Booked {
		return ErrD(http.StatusConflict, "CLASS_SEATS", "more seats are taken than that", map[string]any{"booked": c.Booked})
	}
	it, err := classItem(ctx, tx, b.ID, c.ItemID)
	if err != nil {
		return err
	}
	if err := checkClassWho(ctx, tx, b, it, in.StaffID, in.ResourceID); err != nil {
		return err
	}
	moved := !samePtr(in.StaffID, c.StaffID) || !samePtr(in.ResourceID, c.ResourceID)
	if moved {
		if _, err := tx.Exec(ctx, `DELETE FROM service_busy WHERE class_id=$1`, c.ID); err != nil {
			return err
		}
		if !in.Force {
			taken, err := classTaken(ctx, tx, b.ID, in.StaffID, in.ResourceID, [][2]time.Time{{c.StartsAt, c.EndsAt}}, c.ID)
			if err != nil {
				return err
			}
			if len(taken) > 0 {
				return errClassClash(b, taken)
			}
		}
		if err := takeClass(ctx, tx, b.ID, c.ID, in.StaffID, in.ResourceID, c.StartsAt, c.EndsAt, in.Force); err != nil {
			return err
		}
		// the seats not paid yet are the new teacher's and room's: the
		// seat's own line only, not a service the guest added after (review
		// 5b80f72 B13-8)
		if _, err := tx.Exec(ctx, `UPDATE order_items i SET staff_id=$2, resource_id=$3 FROM orders o
			WHERE o.id = i.order_id AND o.class_session_id=$1 AND i.line_kind='service' AND i.item_id=$4
				AND o.service_status IN ('pending', 'booked', 'arrived', 'in_service', 'to_pay')`, c.ID, in.StaffID, in.ResourceID, c.ItemID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE class_sessions SET staff_id=$2, resource_id=$3, seats=$4, online_seats=$5, note=$6 WHERE id=$1`,
		c.ID, in.StaffID, in.ResourceID, in.Seats, in.OnlineSeats, in.Note); err != nil {
		return err
	}
	if err := classMeetupSeats(ctx, tx, c.ID, in.OnlineSeats); err != nil {
		return err
	}
	if err := audit(ctx, tx, b.ID, 0, actor, "class.changed", map[string]any{"session": c.ID, "staff": in.StaffID,
		"room": in.ResourceID, "seats": in.Seats, "online": in.OnlineSeats}); err != nil {
		return err
	}
	if c, err = readClass(ctx, tx, b.ID, c.ID); err != nil {
		return err
	}
	return a.promoteWait(ctx, tx, b, c, actor)
}

func samePtr(a, b *int64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// CancelClass takes a session off (the store's reason): every seat is
// cancelled by the store, no card is touched, and everyone is told.
func (a *App) CancelClass(ctx context.Context, branchID, id int64, reason string, actor Actor) error {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		return ErrValidation("the reason is at most 200 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// the seats' orders first, then the session: the order a guest
		// giving up their seat takes them in
		var orders []int64
		if err := rowsEach(ctx, tx, `SELECT x.order_id FROM class_seats x JOIN class_sessions s ON s.id = x.session_id
			WHERE x.session_id=$1 AND s.branch_id=$2 AND x.status IN ('booked', 'attended') ORDER BY x.order_id`,
			[]any{id, branchID}, func(r pgx.Rows) error {
				var o int64
				if err := r.Scan(&o); err != nil {
					return err
				}
				orders = append(orders, o)
				return nil
			}); err != nil {
			return err
		}
		locked := map[int64]*lockedService{}
		for _, o := range orders {
			s, err := lockService(ctx, tx, o)
			if err != nil {
				return err
			}
			locked[o] = s
		}
		c, err := lockClass(ctx, tx, branchID, id)
		if err != nil {
			return err
		}
		if c.Cancelled {
			return nil
		}
		if !time.Now().Before(c.StartsAt) {
			return errClassStarted
		}
		if c.Attended > 0 {
			return errServiceState("someone is checked in for this class")
		}
		if _, err := tx.Exec(ctx, `UPDATE class_sessions SET cancelled_at=now(), cancel_reason=$2 WHERE id=$1`, c.ID, reason); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM service_busy WHERE class_id=$1`, c.ID); err != nil {
			return err
		}
		// seats booked meanwhile are cancelled too
		if err := rowsEach(ctx, tx, `SELECT order_id FROM class_seats WHERE session_id=$1 AND status IN ('booked', 'attended')
			ORDER BY order_id`, []any{c.ID}, func(r pgx.Rows) error {
			var o int64
			if err := r.Scan(&o); err != nil {
				return err
			}
			if locked[o] == nil {
				locked[o] = nil
				orders = append(orders, o)
			}
			return nil
		}); err != nil {
			return err
		}
		for _, o := range orders {
			s := locked[o]
			if s == nil {
				if s, err = lockService(ctx, tx, o); err != nil {
					return err
				}
			}
			if s.Status != SvcBooked && s.Status != SvcPending {
				continue
			}
			if err := a.cancelService(ctx, tx, s, SvcCancelled, "store", reason, actor); err != nil {
				return err
			}
			if err := a.notifyCustomer(ctx, tx, o, "svc_class_cancelled"); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{BranchID: branchID, OrderID: o}); err != nil {
				return err
			}
		}
		// the waitlist: told the class is off
		var waiting []int64
		if err := rowsEach(ctx, tx, `UPDATE class_seats SET status='cancelled', changed_at=now() WHERE session_id=$1 AND status='waitlist'
			RETURNING COALESCE(customer_id, 0)`, []any{c.ID}, func(r pgx.Rows) error {
			var cust int64
			if err := r.Scan(&cust); err != nil {
				return err
			}
			if cust != 0 {
				waiting = append(waiting, cust)
			}
			return nil
		}); err != nil {
			return err
		}
		if err := a.tellClass(ctx, tx, c, waiting, "class_cancelled", "这节课取消了", "This class was cancelled"); err != nil {
			return err
		}
		// a meetup of the session is called off with it (docs/MEETUP_DESIGN.md HZ52)
		if err := a.classMeetupOff(ctx, tx, c.ID, reason); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, actor, "class.cancelled", map[string]any{"session": c.ID, "reason": reason,
			"seats": len(orders), "waiting": len(waiting)})
	})
}

// tellClass leaves guests a message about a session (no order: a waitlist).
func (a *App) tellClass(ctx context.Context, tx pgx.Tx, c *classRow, customers []int64, key, zh, en string) error {
	if len(customers) == 0 {
		return nil
	}
	var store, slug, tz string
	if err := tx.QueryRow(ctx, `SELECT name, slug, timezone FROM branches WHERE id=$1`, c.BranchID).Scan(&store, &slug, &tz); err != nil {
		return err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	when := c.StartsAt.In(loc).Format("2006-01-02 15:04")
	body := store + " · " + c.Name + " · " + when
	for _, cust := range customers {
		if err := tell(ctx, tx, cust, Message{Kind: "order", Title: zh, TitleEn: en, Body: body, BodyEn: body,
			Link: "/mall/s/" + slug + "?tab=classes", Key: key,
			Args: map[string]string{"store": store, "class": c.Name, "time": when}}); err != nil {
			return err
		}
	}
	return nil
}

// ---- seats ----

// SeatInput is a seat asked for: by a guest online (their name, and
// Waitlist when they would wait for a seat), or by staff for a member
// (Force: past the seats).
type SeatInput struct {
	CustomerName string `json:"customer_name"`
	Lang         string `json:"lang"`
	Waitlist     bool   `json:"waitlist"`
	Try          string `json:"try"`
	CameFrom     string `json:"came_from"`
	CameAI       string `json:"came_ai"`
	OwnSite      bool   `json:"-"`
	// staff
	BrandID int64       `json:"brand_id"`
	Member  MemberInput `json:"member"`
	Force   bool        `json:"force"`
}

// SeatResult is a seat just asked for: booked (with its order) or waiting.
type SeatResult struct {
	SeatID  int64        `json:"seat_id"`
	Status  string       `json:"status"`
	WaitPos int          `json:"wait_pos,omitempty"`
	Order   *BookedOrder `json:"order,omitempty"`
}

// BookClass is a guest booking a seat of a session on the store's page.
func (a *App) BookClass(ctx context.Context, slug, phone, idemKey string, sessionID int64, in SeatInput) (*SeatResult, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	in.CustomerName = strings.TrimSpace(in.CustomerName)
	if in.CustomerName == "" || len([]rune(in.CustomerName)) > 80 {
		return nil, ErrValidation("enter a name of up to 80 characters")
	}
	var out SeatResult
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := branchBySlug(ctx, tx, slug)
		if err != nil {
			return err
		}
		if !b.SellsServices() {
			return ErrNotFound
		}
		scope := fmt.Sprintf("class-seat:%d:%s", b.ID, phone)
		replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(struct {
			Session int64
			In      SeatInput
		}{sessionID, in}), &out)
		if err != nil || replayed {
			return err
		}
		if err := a.forCustomers(b, in.Try); err != nil {
			return err
		}
		if !b.takesOrders() {
			return errStoreClosed
		}
		br, err := brandBySlug(ctx, tx, b.ID, slug)
		if err != nil {
			return err
		}
		if err := a.bookSeat(ctx, tx, b, br, sessionID, phone, in, &out); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, wrap("book class", err)
	}
	return &out, nil
}

// bookSeat is a guest asking online for a seat of a session: booked while
// one is left online, else on the waitlist when they said they would wait.
// The store's page books so, and a meetup of the class (docs/MEETUP_DESIGN.md
// HZ51); the store says it takes orders before.
func (a *App) bookSeat(ctx context.Context, tx pgx.Tx, b *Branch, br *Brand, sessionID int64, phone string, in SeatInput,
	out *SeatResult) error {
	// a seat is a booking: one at a time per guest, as many ahead as the
	// store takes, and a guest who often missed asks the store, so one
	// number does not take a seat of every class
	// (docs/SECURITY_REVIEW_NEW_MODULES.md R8)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, bookingScope(b.ID, phone)); err != nil {
		return err
	}
	c, err := lockClass(ctx, tx, b.ID, sessionID)
	if err != nil {
		return err
	}
	it, err := classItem(ctx, tx, b.ID, c.ItemID)
	if err != nil {
		return err
	}
	if !it.Published || it.SoldOut || !it.Service.OnlineBookable || c.OnlineSeats == 0 {
		return errClassNotOnline
	}
	if err := bookingsAheadOK(ctx, tx, b, phone); err != nil {
		return err
	}
	if ask, err := missesOften(ctx, tx, b, phone); err != nil {
		return err
	} else if ask {
		// a seat is not held for the store to confirm: the store books it
		return errClassAskStore
	}
	c.item = it
	set := b.booking()
	now := time.Now()
	switch {
	case c.Cancelled:
		return errClassGone
	case !now.Before(c.StartsAt):
		return errClassStarted
	case c.StartsAt.After(now.AddDate(0, 0, set.AheadDays+1)):
		return Err(http.StatusConflict, "TOO_FAR", "this time is too far ahead to book")
	}
	if err := noSeatYet(ctx, tx, c.ID, phone); err != nil {
		return err
	}
	typ := TypeMall
	if in.OwnSite {
		typ = TypeWeb
	}
	switch {
	case !c.full(true):
		if err := a.takeSeat(ctx, tx, b, br, c, phone, in.CustomerName, nil, typ, in.Lang, true, false,
			Actor{Type: "customer"}, out); err != nil {
			return err
		}
		if from := cameFrom(in.CameFrom); from != "" && out.Order != nil {
			ai := ""
			if from == "ai" {
				ai = cameAI(in.CameAI)
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET came_from=$2, came_ai=$3 WHERE id=$1`, out.Order.OrderID, from, ai); err != nil {
				return err
			}
		}
		return nil
	case !in.Waitlist:
		return ErrD(http.StatusConflict, "CLASS_FULL", "this class is full", map[string]any{"wait_open": c.waitOpen(set, now)})
	case !c.waitOpen(set, now):
		return errClassWaitShut
	}
	return a.waitSeat(ctx, tx, b, br, c, phone, in.CustomerName, nil, in.Lang, true, false, out)
}

// noSeatYet refuses a second seat of the same guest in a session.
func noSeatYet(ctx context.Context, q Querier, sessionID int64, phone string) error {
	var has bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM class_seats WHERE session_id=$1 AND phone=$2
		AND status IN ('booked', 'waitlist', 'attended'))`, sessionID, phone).Scan(&has); err != nil {
		return err
	}
	if has {
		return errClassAlready
	}
	return nil
}

// takeSeat books a seat: its service order, then the seat.
func (a *App) takeSeat(ctx context.Context, tx pgx.Tx, b *Branch, br *Brand, c *classRow, phone, name string, member *Member,
	typ, lang string, online, byStore bool, actor Actor, out *SeatResult) error {
	in := BookingInput{Start: c.StartsAt, Lines: []ServiceLineInput{{ItemID: c.ItemID, Guest: 1}}, CustomerName: name, Lang: lang,
		class: &classPlan{classRow: c}}
	orderID, err := a.book(ctx, tx, b, br, &in, phone, typ, SvcBooked, member, actor)
	if err != nil {
		return err
	}
	var memberID *int64
	if member != nil {
		memberID = &member.ID
	}
	var seatID int64
	err = tx.QueryRow(ctx, `INSERT INTO class_seats (session_id, branch_id, phone, name, customer_id, member_id, order_id, status,
		online, by_store) VALUES ($1,$2,$3,$4,(SELECT id FROM customers WHERE phone=$3),$5,$6,'booked',$7,$8) RETURNING id`,
		c.ID, b.ID, phone, name, memberID, orderID, online, byStore).Scan(&seatID)
	if isUnique(err, "class_seats_one") {
		return errClassAlready
	}
	if err != nil {
		return err
	}
	out.SeatID, out.Status, out.Order = seatID, SeatBooked, &BookedOrder{}
	return a.bookedOut(ctx, tx, orderID, out.Order)
}

// waitSeat puts a guest on a session's waitlist.
// The brand they joined at and their language are kept for the order made
// when a seat comes free (review 5b80f72 B13-10).
func (a *App) waitSeat(ctx context.Context, tx pgx.Tx, b *Branch, br *Brand, c *classRow, phone, name string, member *Member,
	lang string, online, byStore bool, out *SeatResult) error {
	var memberID, brandID *int64
	if member != nil {
		memberID = &member.ID
	}
	if br != nil {
		brandID = &br.ID
	}
	if len(lang) > 20 {
		lang = ""
	}
	var seatID int64
	var no int
	err := tx.QueryRow(ctx, `INSERT INTO class_seats (session_id, branch_id, phone, name, customer_id, member_id, status, wait_no,
		online, by_store, brand_id, lang) VALUES ($1,$2,$3,$4,(SELECT id FROM customers WHERE phone=$3),$5,'waitlist',
			(SELECT COALESCE(max(wait_no), 0) + 1 FROM class_seats WHERE session_id=$1),$6,$7,$8,$9) RETURNING id, wait_no`,
		c.ID, b.ID, phone, name, memberID, online, byStore, brandID, lang).Scan(&seatID, &no)
	if isUnique(err, "class_seats_one") {
		return errClassAlready
	}
	if err != nil {
		return err
	}
	out.SeatID, out.Status = seatID, SeatWaitlist
	return tx.QueryRow(ctx, `SELECT count(*)::int FROM class_seats WHERE session_id=$1 AND status='waitlist' AND wait_no <= $2`,
		c.ID, no).Scan(&out.WaitPos)
}

// StaffAddSeat books a seat for a member (加人), past the seats with Force,
// or puts them on the waitlist (Waitlist).
func (a *App) StaffAddSeat(ctx context.Context, branchID, sessionID int64, idemKey string, in SeatInput, actor Actor) (*SeatResult, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	if err := a.cleanMember(ctx, a.DB, branchID, &in.Member, false); err != nil {
		return nil, err
	}
	var out SeatResult
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("staff-seat:%d", b.ID)
		replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(struct {
			Session int64
			In      SeatInput
		}{sessionID, in}), &out)
		if err != nil || replayed {
			return err
		}
		brand, err := orderBrand(ctx, tx, b.ID, in.BrandID)
		if err != nil {
			return err
		}
		c, err := lockClass(ctx, tx, b.ID, sessionID)
		if err != nil {
			return err
		}
		now := time.Now()
		if c.Cancelled {
			return errClassGone
		}
		if !now.Before(c.EndsAt) {
			return errServiceState("this class is over")
		}
		member, err := upsertMember(ctx, tx, b.ID, brand.ID, actor.ID, in.Member)
		if err != nil {
			return err
		}
		if err := noSeatYet(ctx, tx, c.ID, member.Phone); err != nil {
			return err
		}
		name := member.Name
		if !c.full(false) || in.Force {
			if err := a.takeSeat(ctx, tx, b, brand, c, member.Phone, name, member, TypeStaff, "", false, true, actor, &out); err != nil {
				return err
			}
		} else if !in.Waitlist {
			return ErrD(http.StatusConflict, "CLASS_FULL", "this class is full", map[string]any{"wait_open": c.waitOpen(b.booking(), now)})
		} else if !c.waitOpen(b.booking(), now) {
			return errClassWaitShut
		} else if err := a.waitSeat(ctx, tx, b, brand, c, member.Phone, name, member, "", false, true, &out); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, 0, actor, "class.seat_added", map[string]any{"session": c.ID, "seat": out.SeatID,
			"status": out.Status, "forced": in.Force}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, wrap("add seat", err)
	}
	return &out, nil
}

// seatOf reads a seat of a session of the store.
func seatOf(ctx context.Context, q Querier, branchID, sessionID, seatID int64) (status string, orderID *int64, err error) {
	err = q.QueryRow(ctx, `SELECT x.status, x.order_id FROM class_seats x JOIN class_sessions s ON s.id = x.session_id
		WHERE x.id=$1 AND x.session_id=$2 AND s.branch_id=$3`, seatID, sessionID, branchID).Scan(&status, &orderID)
	if isNoRows(err) {
		err = ErrNotFound
	}
	return
}

// StaffCancelSeat gives up a seat for the guest (byGuest: they asked; late
// after the cut) or for the store, or takes them off the waitlist.
func (a *App) StaffCancelSeat(ctx context.Context, branchID, sessionID, seatID int64, byGuest bool, reason string, actor Actor) error {
	status, orderID, err := seatOf(ctx, a.DB, branchID, sessionID, seatID)
	if err != nil {
		return err
	}
	if status == SeatWaitlist {
		return a.leaveWait(ctx, branchID, seatID, actor)
	}
	if orderID == nil || status != SeatBooked {
		return errServiceState("only a booked seat or a place on the waitlist can be given up")
	}
	by := "store"
	if byGuest {
		by = "customer"
	}
	return a.CancelService(ctx, *orderID, by, reason, actor)
}

// leaveWait takes a guest off a waitlist.
func (a *App) leaveWait(ctx context.Context, branchID, seatID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE class_seats SET status='cancelled', changed_at=now() WHERE id=$1 AND branch_id=$2
			AND status='waitlist'`, seatID, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errServiceState("this guest is no longer waiting")
		}
		return audit(ctx, tx, branchID, 0, actor, "class.wait_left", map[string]any{"seat": seatID})
	})
}

// CancelMySeat is a guest giving up their seat (late after the store's cut)
// or leaving the waitlist, before the class starts.
func (a *App) CancelMySeat(ctx context.Context, slug, phone string, sessionID int64) error {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return err
	}
	var seatID int64
	var status string
	var orderID *int64
	var starts time.Time
	err = a.DB.QueryRow(ctx, `SELECT x.id, x.status, x.order_id, s.starts_at FROM class_seats x
		JOIN class_sessions s ON s.id = x.session_id
		WHERE x.session_id=$1 AND s.branch_id=$2 AND x.phone=$3 AND x.status IN ('booked', 'waitlist')`, sessionID, b.ID, phone).
		Scan(&seatID, &status, &orderID, &starts)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if !time.Now().Before(starts) {
		return errClassStarted
	}
	if status == SeatWaitlist {
		return a.leaveWait(ctx, b.ID, seatID, Actor{Type: "customer"})
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, *orderID)
		if err != nil {
			return err
		}
		if !changeOpen(b, s) {
			return errChangeClosed
		}
		if err := a.cancelService(ctx, tx, s, SvcCancelled, "customer", "", Actor{Type: "customer"}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: s.ID})
	})
}

// seatClosed follows a seat's order closing (cancelService): given up in
// time, late (the guest gave it up after the store's cut) or missed; a
// late or missed seat takes a use of the guest's card where the store says
// so; a seat freed lets the waitlist in.
func (a *App) seatClosed(ctx context.Context, tx pgx.Tx, s *lockedService, status, by string, actor Actor) error {
	var seatID int64
	var was string
	err := tx.QueryRow(ctx, `SELECT id, status FROM class_seats WHERE order_id=$1 FOR UPDATE`, s.ID).Scan(&seatID, &was)
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	b, err := readBranch(ctx, tx, s.BranchID)
	if err != nil {
		return err
	}
	c, err := lockClass(ctx, tx, b.ID, *s.ClassID)
	if err != nil {
		return err
	}
	set := b.booking()
	next := SeatCancelled
	switch {
	case status == SvcNoShow:
		next = SeatNoShow
	case by == "customer" && !c.Cancelled && !time.Now().Before(c.lateFrom(set)):
		next = SeatLateCancel
	}
	if _, err := tx.Exec(ctx, `UPDATE class_seats SET status=$2, changed_at=now() WHERE id=$1`, seatID, next); err != nil {
		return err
	}
	if (next == SeatLateCancel || next == SeatNoShow) && set.ClassDeduct {
		if err := a.forfeitPack(ctx, tx, b, c, seatID, s.Phone, next, actor); err != nil {
			return err
		}
	}
	if next == SeatNoShow || (was != SeatBooked && was != SeatAttended) {
		return nil
	}
	if c, err = readClass(ctx, tx, b.ID, c.ID); err != nil {
		return err
	}
	return a.promoteWait(ctx, tx, b, c, actor)
}

// seatBack books a missed seat again (the store took the miss back), and
// gives back the use of the card it took.
func (a *App) seatBack(ctx context.Context, tx pgx.Tx, s *lockedService, actor Actor) error {
	var seatID int64
	var status string
	err := tx.QueryRow(ctx, `SELECT id, status FROM class_seats WHERE order_id=$1 FOR UPDATE`, s.ID).Scan(&seatID, &status)
	if isNoRows(err) || (err == nil && status != SeatNoShow) {
		return nil
	} else if err != nil {
		return err
	}
	if err := a.returnForfeit(ctx, tx, seatID, actor); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE class_seats SET status='booked', changed_at=now() WHERE id=$1`, seatID)
	if isUnique(err, "class_seats_one") {
		return errClassAlready
	}
	return err
}

// promoteWait gives the seats free to the waitlist, first come first, until
// the store's cut: each gets their order and is told. A guest waiting
// online needs one of the online seats too.
func (a *App) promoteWait(ctx context.Context, tx pgx.Tx, b *Branch, c *classRow, actor Actor) error {
	set := b.booking()
	if !c.waitOpen(set, time.Now()) {
		return nil
	}
	for {
		if c.Booked >= c.Seats {
			return nil
		}
		var seatID int64
		var phone, name, lang string
		var memberID, brandID *int64
		var online bool
		err := tx.QueryRow(ctx, `SELECT id, phone, name, member_id, online, brand_id, lang FROM class_seats WHERE session_id=$1 AND status='waitlist'
			AND (NOT online OR $2) ORDER BY wait_no LIMIT 1 FOR UPDATE`, c.ID, c.Online < c.OnlineSeats).
			Scan(&seatID, &phone, &name, &memberID, &online, &brandID, &lang)
		if isNoRows(err) {
			return nil
		} else if err != nil {
			return err
		}
		// the brand they joined at, the member as kept and their language
		// (review 5b80f72 B13-10); the store's main brand when that brand
		// is gone
		var br *Brand
		if brandID != nil {
			if x, err := loadBrand(ctx, tx, b.ID, *brandID); err == nil && x.Status == "active" {
				br = x
			} else if err != nil && err != ErrNotFound {
				return err
			}
		}
		if br == nil {
			if br, err = orderBrand(ctx, tx, b.ID, 0); err != nil {
				return err
			}
		}
		var member *Member
		if memberID != nil {
			m, err := scanMember(tx.QueryRow(ctx, `SELECT `+memberCols+` FROM store_members WHERE id=$1`, *memberID))
			switch {
			case err == nil:
				member = m
			case err != ErrNotFound:
				return err
			}
		}
		typ, who := TypeStaff, actor
		if online {
			typ, who = TypeMall, Actor{Type: "customer"}
		}
		in := BookingInput{Start: c.StartsAt, Lines: []ServiceLineInput{{ItemID: c.ItemID, Guest: 1}}, CustomerName: name,
			Lang: lang, class: &classPlan{classRow: c, promoted: true}}
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		orderID, err := a.book(ctx, sp, b, br, &in, phone, typ, SvcBooked, member, who)
		if err != nil {
			_ = sp.Rollback(ctx)
			var ae *Error
			if !errors.As(err, &ae) {
				return err
			}
			// the class cannot be sold as it is now: nobody moves up
			return nil
		}
		if err := sp.Commit(ctx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE class_seats SET status='booked', order_id=$2, changed_at=now() WHERE id=$1`,
			seatID, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, orderID, actor, "class.wait_moved_up", map[string]any{"session": c.ID, "seat": seatID}); err != nil {
			return err
		}
		if err := notify(ctx, tx, Event{BranchID: b.ID, OrderID: orderID}); err != nil {
			return err
		}
		c.Booked++
		if online {
			c.Online++
		}
	}
}

// ExpireClassWaits closes the waitlists past the stores' cuts and tells
// the guests still waiting (the worker, every ten minutes). It returns how
// many it closed.
func (a *App) ExpireClassWaits(ctx context.Context) (int, error) {
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		type wait struct {
			branch, session, cust int64
		}
		var waits []wait
		if err := rowsEach(ctx, tx, `UPDATE class_seats x SET status='wait_expired', changed_at=now()
			FROM class_sessions s JOIN branches b ON b.id = s.branch_id
			WHERE x.session_id = s.id AND x.status = 'waitlist'
				AND s.starts_at <= now() + make_interval(mins => CASE WHEN COALESCE((b.booking_settings->>'class_wait_min')::int, -1) >= 0
					THEN (b.booking_settings->>'class_wait_min')::int ELSE 120 END)
			RETURNING s.branch_id, s.id, COALESCE(x.customer_id, 0)`, nil, func(r pgx.Rows) error {
			var w wait
			if err := r.Scan(&w.branch, &w.session, &w.cust); err != nil {
				return err
			}
			waits = append(waits, w)
			return nil
		}); err != nil {
			return err
		}
		n = len(waits)
		for _, w := range waits {
			if w.cust == 0 {
				continue
			}
			c, err := readClass(ctx, tx, w.branch, w.session)
			if err != nil {
				return err
			}
			if err := a.tellClass(ctx, tx, c, []int64{w.cust}, "class_wait_expired", "候补没有补上",
				"No seat came free for you"); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

// MarkClassNoShows marks every seat not checked in as missed (15 minutes
// after the start), as NoShowService does one by one.
func (a *App) MarkClassNoShows(ctx context.Context, branchID, sessionID int64, actor Actor) (int, error) {
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var orders []int64
		if err := rowsEach(ctx, tx, `SELECT x.order_id FROM class_seats x JOIN class_sessions s ON s.id = x.session_id
			WHERE x.session_id=$1 AND s.branch_id=$2 AND x.status='booked' ORDER BY x.order_id`, []any{sessionID, branchID},
			func(r pgx.Rows) error {
				var o int64
				if err := r.Scan(&o); err != nil {
					return err
				}
				orders = append(orders, o)
				return nil
			}); err != nil {
			return err
		}
		for _, o := range orders {
			s, err := lockService(ctx, tx, o)
			if err != nil {
				return err
			}
			if s.Status != SvcBooked && s.Status != SvcPending {
				continue
			}
			if time.Now().Before(s.StartsAt.Add(15 * time.Minute)) {
				return Err(http.StatusConflict, "TOO_EARLY", "a guest is missed 15 minutes after the start")
			}
			if err := a.cancelService(ctx, tx, s, SvcNoShow, "", "", actor); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{BranchID: branchID, OrderID: o}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// ClassCardPay pays every seat checked in whose guest's card pays all of
// it (课包结账): a use of the card each, nothing left to pay. It says how
// many it paid and the seats it left for the desk.
func (a *App) ClassCardPay(ctx context.Context, branchID, sessionID int64, actor Actor) (paid int, left []string, err error) {
	left = []string{}
	type seat struct {
		order int64
		name  string
	}
	var seats []seat
	if err = rowsEach(ctx, a.DB, `SELECT x.order_id, x.name FROM class_seats x JOIN class_sessions s ON s.id = x.session_id
		JOIN orders o ON o.id = x.order_id
		WHERE x.session_id=$1 AND s.branch_id=$2 AND x.status='attended' AND o.service_status IN ('arrived', 'in_service', 'to_pay')
		ORDER BY x.id`, []any{sessionID, branchID}, func(r pgx.Rows) error {
		var s seat
		if err := r.Scan(&s.order, &s.name); err != nil {
			return err
		}
		seats = append(seats, s)
		return nil
	}); err != nil {
		return 0, nil, err
	}
	for _, s := range seats {
		var total, credit int64
		var manifest int
		if err := a.DB.QueryRow(ctx, `SELECT total, credit_paid, manifest_version FROM orders WHERE id=$1`, s.order).
			Scan(&total, &credit, &manifest); err != nil {
			return paid, left, err
		}
		choices, err := packChoices(ctx, a.DB, s.order)
		if err != nil {
			return paid, left, err
		}
		i := slices.IndexFunc(choices, func(ch PackChoice) bool { return ch.Value == total })
		if i < 0 || credit != 0 {
			left = append(left, s.name)
			continue
		}
		err = a.PayService(ctx, s.order, ServicePayInput{CloseInput: CloseInput{ExpectedManifest: manifest},
			Packs: []PackUseInput{{PackID: choices[i].PackID, LineID: choices[i].LineID}}}, actor)
		if err != nil {
			var ae *Error
			if !errors.As(err, &ae) {
				return paid, left, err
			}
			left = append(left, s.name)
			continue
		}
		paid++
	}
	return paid, left, nil
}

// ---- guests ----

// StoreClasses is the store's timetable as guests see it.
type StoreClasses struct {
	From     string         `json:"from"`
	Days     int            `json:"days"`
	Timezone string         `json:"timezone"`
	Sessions []ClassSession `json:"sessions"`
	Rules    ClassRules     `json:"rules"`
}

// StoreClassesOf reads the sessions guests can book from day ("" today),
// with phone's own seats (signed in).
func (a *App) StoreClassesOf(ctx context.Context, slug, phone, day string, days int) (*StoreClasses, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	if !b.SellsServices() {
		return nil, ErrNotFound
	}
	from, err := dayIn(b, day)
	if err != nil {
		return nil, err
	}
	if days < 1 || days > 14 {
		days = 7
	}
	out := &StoreClasses{From: from.Format("2006-01-02"), Days: days, Timezone: b.Timezone, Sessions: []ClassSession{}, Rules: classRules(b)}
	all, err := listClasses(ctx, a.DB, `s.branch_id=$1 AND s.starts_at >= $2 AND s.starts_at < $3 AND s.online_seats > 0
		AND m.published AND NOT m.archived AND m.online_bookable AND s.ends_at > now()`, b.ID, from, from.AddDate(0, 0, days))
	if err != nil {
		return nil, err
	}
	set := b.booking()
	now := time.Now()
	mine := map[int64]*MySeat{}
	if phone != "" {
		if err := rowsEach(ctx, a.DB, `SELECT x.session_id, x.id, x.status, COALESCE(o.public_no, ''), o.token_nonce,
				CASE WHEN x.status = 'waitlist' THEN (SELECT count(*)::int FROM class_seats y WHERE y.session_id = x.session_id
					AND y.status = 'waitlist' AND y.wait_no <= x.wait_no) ELSE 0 END
			FROM class_seats x JOIN class_sessions s ON s.id = x.session_id LEFT JOIN orders o ON o.id = x.order_id
			WHERE s.branch_id=$1 AND x.phone=$2 AND s.starts_at >= $3 AND s.starts_at < $4
			ORDER BY x.id`, []any{b.ID, phone, from, from.AddDate(0, 0, days)}, func(r pgx.Rows) error {
			var session int64
			var m MySeat
			var nonce []byte
			if err := r.Scan(&session, &m.ID, &m.Status, &m.PublicNo, &nonce, &m.WaitPos); err != nil {
				return err
			}
			if nonce != nil {
				m.OrderToken = a.orderToken(nonce)
			}
			mine[session] = &m
			return nil
		}); err != nil {
			return nil, err
		}
	}
	for _, c := range all {
		row := classRow{ClassSession: c}
		if c.Cancelled {
			row.CancelledAt = &now
		}
		c.Left = max(0, min(c.Seats-c.Booked, c.OnlineSeats-c.Online))
		c.WaitOpen = row.waitOpen(set, now)
		if !c.WaitOpen {
			c.Waiting = 0
		}
		if m := mine[c.ID]; m != nil {
			if m.Status == SeatWaitlist && !c.WaitOpen {
				m.Status, m.WaitPos = SeatWaitExpired, 0
			}
			c.Mine = m
		}
		out.Sessions = append(out.Sessions, c)
	}
	return out, nil
}

// teacherClasses are a person's sessions on a day, with their rosters (the
// staff workbench: "我的今天").
func teacherClasses(ctx context.Context, q Querier, branchID int64, staff []int64, from, to time.Time) ([]ClassSession, error) {
	list, err := listClasses(ctx, q, `s.branch_id=$1 AND s.staff_id = ANY($2) AND s.cancelled_at IS NULL
		AND s.starts_at >= $3 AND s.starts_at < $4`, branchID, staff, from, to)
	if err != nil {
		return nil, err
	}
	for i := range list {
		c := &classRow{ClassSession: list[i]}
		roster, err := classRoster(ctx, q, c)
		if err != nil {
			return nil, err
		}
		// the workbench shows names, not numbers
		for j := range roster {
			roster[j].Phone = ""
		}
		list[i].Roster = roster
		list[i].Branch = branchID
	}
	return list, nil
}

// MyClassSeat checks a guest in (arrive) or marks them missed (no_show) in
// a session the person signed in teaches.
func (a *App) MyClassSeat(ctx context.Context, userID, sessionID, seatID int64, action string, actor Actor) error {
	var orderID *int64
	var status string
	err := a.DB.QueryRow(ctx, `SELECT x.order_id, x.status FROM class_seats x JOIN class_sessions s ON s.id = x.session_id
		JOIN service_staff st ON st.id = s.staff_id
		WHERE x.id=$1 AND x.session_id=$2 AND st.user_id=$3 AND st.active`, seatID, sessionID, userID).Scan(&orderID, &status)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if orderID == nil {
		return errServiceState("this guest has no seat")
	}
	switch action {
	case "arrive":
		return a.ArriveService(ctx, *orderID, actor)
	case "no_show":
		return a.NoShowService(ctx, *orderID, actor)
	case "undo_no_show":
		return a.UndoNoShow(ctx, *orderID, actor)
	}
	return ErrValidation("arrive, no_show or undo_no_show")
}
