package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The desk of a store that sells services (排钟板, docs/SERVICE_DESIGN.md
// §5.7, §6.3–§6.5, docs/BOOKING_DESIGN.md §9): the rooms and beds as they
// are now, the people in the order of the rotation (轮钟) and the guests
// waiting, booked or not, each with who and which room the system would
// give them. Staff decide: they start the service (上钟) with the person
// suggested or another, skip someone with a reason, or send someone on a
// break. A guest nobody asked for goes to whoever the store's rotation
// says; a guest who asked for someone (点钟) does not use up that person's
// turn unless the store counts it (ChosenCounts), and more time on a
// service (加钟) is never a new turn.

// DeskNext is the next booking a person or a room has today.
type DeskNext struct {
	At      time.Time `json:"at"`
	Guest   string    `json:"guest"`
	Service string    `json:"service"`
	OrderID int64     `json:"order_id"`
}

// DeskStaff is a person on the board.
type DeskStaff struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Photo     string `json:"photo"`
	LevelName string `json:"level_name"`
	Color     string `json:"color"`
	Gender    string `json:"gender"`
	// State: free, serving, held (a booked guest's time, not started yet),
	// break, later (not on yet today), off (done or not working today).
	State string     `json:"state"`
	Since *time.Time `json:"since,omitempty"`
	Until *time.Time `json:"until,omitempty"`
	Guest string     `json:"guest,omitempty"`
	Room  string     `json:"room,omitempty"`
	// OrderID and LineID: the service they are on (serving, held).
	OrderID *int64    `json:"order_id,omitempty"`
	LineID  *int64    `json:"line_id,omitempty"`
	Note    string    `json:"note,omitempty"`
	Next    *DeskNext `json:"next,omitempty"`
	// Today's guests nobody asked for, guests who asked for them, and more time.
	Any    int `json:"any"`
	Chosen int `json:"chosen"`
	Ext    int `json:"ext"`
	// Skips this month.
	Skips int `json:"skips"`
	// Turn is the place in the rotation (1 = the next guest nobody asked
	// for), among those on today; 0 for none (off, or no rotation).
	Turn   int    `json:"turn"`
	UserID *int64 `json:"user_id,omitempty"`

	sort     int
	rotSince time.Time // when they last finished a turn (or came on)
	started  time.Time // when they last started a turn
	hours    []Span
}

// DeskRoom is a room or bed on the board.
type DeskRoom struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	KindID   int64  `json:"kind_id"`
	KindName string `json:"kind_name"`
	Color    string `json:"color"`
	// State: free, serving, held (a booked guest's time, not started),
	// tidy (待清洁), soon (a booking within the hour), off (stopped or locked).
	State   string     `json:"state"`
	Until   *time.Time `json:"until,omitempty"`
	Staff   string     `json:"staff,omitempty"`
	Guest   string     `json:"guest,omitempty"`
	OrderID *int64     `json:"order_id,omitempty"`
	Note    string     `json:"note,omitempty"`
	Next    *DeskNext  `json:"next,omitempty"`
}

// DeskSuggest is who and where the system would put a waiting guest.
type DeskSuggest struct {
	StaffID    int64  `json:"staff_id"`
	StaffName  string `json:"staff_name"`
	ResourceID int64  `json:"resource_id"`
	RoomName   string `json:"room_name"`
	// Rotation: the person is the rotation's, not someone asked for.
	Rotation bool `json:"rotation"`
	// FreeAt: the person (or a room) is busy until then; nil = now.
	FreeAt *time.Time `json:"free_at,omitempty"`
}

// DeskWait is a guest waiting to be served: a service of a booking (here,
// or due within half an hour) or a number taken at the door.
type DeskWait struct {
	// Kind: order (a service order's line) or ticket (a number).
	Kind     string `json:"kind"`
	OrderID  int64  `json:"order_id,omitempty"`
	LineID   int64  `json:"line_id,omitempty"`
	TicketID int64  `json:"ticket_id,omitempty"`
	// Number: S-12 or A012.
	Number  string `json:"number"`
	Guest   string `json:"guest"`
	Phone4  string `json:"phone4,omitempty"`
	ItemID  int64  `json:"item_id"`
	Service string `json:"service"`
	Minutes int    `json:"minutes"`
	// StaffID is who the guest asked for (Chosen), or who the booking was
	// given; nil for anyone.
	StaffID   *int64 `json:"staff_id,omitempty"`
	StaffName string `json:"staff_name,omitempty"`
	Chosen    bool   `json:"chosen"`
	Gender    string `json:"gender,omitempty"`
	People    int    `json:"people"`
	// Status: arrived (here), due (booked, not here yet), waiting or called (a number).
	Status   string     `json:"status"`
	Since    time.Time  `json:"since"`
	Due      *time.Time `json:"due,omitempty"`
	CalledTo string     `json:"called_to,omitempty"`
	// EstMinutes: how long until someone can take them, worked out by the board.
	EstMinutes int          `json:"est_minutes"`
	Suggest    *DeskSuggest `json:"suggest,omitempty"`
	// Alerts are what the person serving should know (a profile card's
	// answers that need care).
	Alerts []string `json:"alerts,omitempty"`

	rank    float64
	roomIDs []int64 // the room kinds the service may use
	lineRes *int64  // the room the booking was given
	tidy    int
}

// ServiceDesk is the board (排钟板).
type ServiceDesk struct {
	Now       time.Time   `json:"now"`
	Timezone  string      `json:"timezone"`
	Rotation  string      `json:"rotation"`
	StaffWord string      `json:"staff_word"`
	Staff     []DeskStaff `json:"staff"`
	Rooms     []DeskRoom  `json:"rooms"`
	Waiting   []DeskWait  `json:"waiting"`
	// Queue: the store gives out numbers for services (排队叫号 到店服务).
	Queue bool `json:"queue"`
	// Items are the services that can be started here (for a new guest).
	Items []DeskItem `json:"items"`
}

// DeskItem is a service as the board offers it.
type DeskItem struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	NameEn   string  `json:"name_en"`
	Minutes  int     `json:"minutes"`
	Price    int64   `json:"price"`
	From     bool    `json:"from"`
	StaffIDs []int64 `json:"staff_ids"`
	Rooms    bool    `json:"rooms"`
	// online: guests may pick it themselves (the number page)
	online bool
}

// deskLine is a service line of today, as the board reads it.
type deskLine struct {
	id, orderID, itemID     int64
	staffID, resID, resKind *int64
	chosen, turnChosen, ext bool
	status                  string
	starts, ends, tidy      time.Time
	started, finished       *time.Time
	name, guest, publicNo   string
	phone, orderStatus      string
	checkedIn               *time.Time
	guestNo                 int
	cardAlerts              []string
	// the line's card, its alerts sealed (openCard)
	cardID     int64
	cardSealed []byte
}

// deskBusy is a stretch someone or something is taken, with its line.
type deskBusy struct {
	staff, res, line int64
	from, to         time.Time
	kind, note       string
	// class: the class's name, for a class's time (kind class)
	class string
}

// deskState is the board worked out, shared by the board, the line's
// numbers (estimates) and the guests' pages.
type deskState struct {
	b       *Branch
	bk      *bookBook
	set     BookingSettings
	now     time.Time
	day     time.Time
	lines   []*deskLine
	busy    []deskBusy
	staff   []*DeskStaff
	byStaff map[int64]*DeskStaff
	rooms   []DeskRoom
	waiting []DeskWait
	skipped map[string][]int64 // "t12" / "l34" -> staff passed over for that guest
}

func (a *App) deskState(ctx context.Context, q Querier, branchID int64) (*deskState, error) {
	b, err := readBranch(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	loc := b.location()
	y, m, d := now.In(loc).Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, loc)
	bk, err := loadBook(ctx, q, b, day, day.AddDate(0, 0, 1), 0)
	if err != nil {
		return nil, err
	}
	st := &deskState{b: b, bk: bk, set: b.booking(), now: now, day: day, byStaff: map[int64]*DeskStaff{}, skipped: map[string][]int64{}}
	if err := st.loadLines(ctx, q); err != nil {
		return nil, err
	}
	for _, l := range st.lines {
		if l.cardID != 0 {
			l.cardAlerts = a.openCard(ctx, l.cardID, l.cardSealed).Alerts
		}
	}
	if err := st.loadBusy(ctx, q); err != nil {
		return nil, err
	}
	if err := st.loadStaff(ctx, q); err != nil {
		return nil, err
	}
	st.loadRooms()
	if err := st.loadWaiting(ctx, q); err != nil {
		return nil, err
	}
	st.suggest()
	return st, nil
}

func (st *deskState) loadLines(ctx context.Context, q Querier) error {
	rows, err := q.Query(ctx, `SELECT i.id, i.order_id, i.item_id, i.staff_id, i.resource_id, i.resource_kind_id, i.staff_chosen,
		COALESCE(p.staff_chosen, i.staff_chosen), i.extends_id IS NOT NULL, i.svc_status, i.starts_at, i.ends_at,
		COALESCE(i.tidy_to, i.ends_at), i.started_at, i.finished_at, i.name, i.guest_name, o.public_no, o.customer_name,
		o.customer_phone, o.service_status, o.checked_in_at, i.guest_no, COALESCE(c.id, 0), c.sealed
		FROM order_items i JOIN orders o ON o.id = i.order_id LEFT JOIN order_items p ON p.id = i.extends_id
		LEFT JOIN profile_cards c ON c.id = i.card_id
		WHERE o.branch_id=$1 AND o.kind='service' AND i.line_kind='service' AND i.prep_status <> 'cancelled'
			AND o.class_session_id IS NULL
			AND o.service_status NOT IN ('cancelled', 'no_show') AND i.starts_at < $3 AND COALESCE(i.finished_at, i.ends_at) > $2
		ORDER BY i.starts_at, i.id`, st.b.ID, st.day, st.day.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		l := &deskLine{}
		var guestName, customer string
		if err := rows.Scan(&l.id, &l.orderID, &l.itemID, &l.staffID, &l.resID, &l.resKind, &l.chosen, &l.turnChosen, &l.ext,
			&l.status, &l.starts, &l.ends, &l.tidy, &l.started, &l.finished, &l.name, &guestName, &l.publicNo, &customer,
			&l.phone, &l.orderStatus, &l.checkedIn, &l.guestNo, &l.cardID, &l.cardSealed); err != nil {
			return err
		}
		l.guest = customer
		if guestName != "" {
			l.guest = guestName
		} else if l.guestNo > 1 && customer != "" {
			l.guest = fmt.Sprintf("%s +%d", customer, l.guestNo-1)
		}
		if l.guest == "" {
			l.guest = l.publicNo
		}
		st.lines = append(st.lines, l)
	}
	return rows.Err()
}

func (st *deskState) loadBusy(ctx context.Context, q Querier) error {
	rows, err := q.Query(ctx, `SELECT COALESCE(x.staff_id, 0), COALESCE(x.resource_id, 0), COALESCE(x.order_item_id, 0),
		lower(x.during), upper(x.during), x.kind, x.note, COALESCE(i.name, '')
		FROM service_busy x LEFT JOIN class_sessions c ON c.id = x.class_id LEFT JOIN menu_items i ON i.id = c.item_id
		WHERE x.branch_id=$1 AND x.during && tstzrange($2, $3) ORDER BY lower(x.during), x.id`, st.b.ID, st.day, st.day.AddDate(0, 0, 2))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var x deskBusy
		if err := rows.Scan(&x.staff, &x.res, &x.line, &x.from, &x.to, &x.kind, &x.note, &x.class); err != nil {
			return err
		}
		st.busy = append(st.busy, x)
	}
	return rows.Err()
}

func (st *deskState) line(id int64) *deskLine {
	for _, l := range st.lines {
		if l.id == id {
			return l
		}
	}
	return nil
}

// expectedEnd is when a started line should finish: as long as planned, from its start.
func (l *deskLine) expectedEnd() time.Time {
	if l.started != nil {
		return l.started.Add(l.ends.Sub(l.starts))
	}
	return l.ends
}

func (st *deskState) loadStaff(ctx context.Context, q Querier) error {
	monthStart := time.Date(st.day.Year(), st.day.Month(), 1, 0, 0, 0, 0, st.day.Location())
	skips := map[int64]int{}
	rows, err := q.Query(ctx, `SELECT staff_id, count(*) FROM rotation_skips WHERE branch_id=$1 AND created_at >= $2 GROUP BY 1`,
		st.b.ID, monthStart)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return err
		}
		skips[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// who was passed over for whom, in the last few hours
	rows, err = q.Query(ctx, `SELECT staff_id, COALESCE(ticket_id, 0), COALESCE(order_item_id, 0) FROM rotation_skips
		WHERE branch_id=$1 AND created_at > now() - interval '4 hours'`, st.b.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var staff, ticket, line int64
		if err := rows.Scan(&staff, &ticket, &line); err != nil {
			rows.Close()
			return err
		}
		if ticket != 0 {
			st.skipped[fmt.Sprintf("t%d", ticket)] = append(st.skipped[fmt.Sprintf("t%d", ticket)], staff)
		}
		if line != 0 {
			st.skipped[fmt.Sprintf("l%d", line)] = append(st.skipped[fmt.Sprintf("l%d", line)], staff)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, s := range st.bk.staff {
		ds := &DeskStaff{ID: s.ID, Name: s.Name, Photo: s.Photo, LevelName: s.LevelName, Color: s.Color, Gender: s.Gender,
			Skips: skips[s.ID], UserID: s.UserID, sort: s.Sort, hours: st.bk.hoursOf(s, st.day)}
		st.place(ds)
		st.staff = append(st.staff, ds)
		st.byStaff[s.ID] = ds
	}
	st.rotate()
	return nil
}

// place works out where a person is now.
func (st *deskState) place(ds *DeskStaff) {
	now := st.now
	var onFrom time.Time
	on, later := false, time.Time{}
	for _, h := range ds.hours {
		from, to := st.bk.at(st.day, h[0]), st.bk.at(st.day, h[1])
		if !now.Before(from) && now.Before(to) {
			on, onFrom = true, from
		}
		if from.After(now) && (later.IsZero() || from.Before(later)) {
			later = from
		}
	}
	// today's lines: counts, the last finish and start of a turn
	first := time.Time{}
	if len(ds.hours) > 0 {
		first = st.bk.at(st.day, ds.hours[0][0])
	}
	ds.rotSince = first
	lastFinish := time.Time{}
	for _, l := range st.lines {
		if l.staffID == nil || *l.staffID != ds.ID {
			continue
		}
		if l.status != LineWaiting {
			switch {
			case l.ext:
				ds.Ext++
			case l.chosen:
				ds.Chosen++
			default:
				ds.Any++
			}
		}
		turn := st.set.ChosenCounts || !l.turnChosen
		if l.started != nil && turn && !l.ext && l.started.After(ds.started) {
			ds.started = *l.started
		}
		if l.finished != nil {
			if l.finished.After(lastFinish) {
				lastFinish = *l.finished
			}
			if turn && l.finished.After(ds.rotSince) {
				ds.rotSince = *l.finished
			}
		}
		if l.status == LineInService {
			end := l.expectedEnd()
			ds.State, ds.Until, ds.Guest = "serving", &end, l.guest
			ds.OrderID, ds.LineID = &l.orderID, &l.id
			if l.resID != nil {
				if r := st.bk.byRes[*l.resID]; r != nil {
					ds.Room = r.Name
				}
			}
		}
	}
	// teaching a class now: the class's lines are not the desk's, but the
	// person is taken all the same (review 5b80f72 B13-6)
	if ds.State == "" {
		for _, x := range st.busy {
			if x.staff == ds.ID && x.kind == "class" && !x.from.After(now) && x.to.After(now) {
				to := x.to
				ds.State, ds.Until, ds.Guest = "serving", &to, x.class
				break
			}
		}
	}
	// the next booking not started, and a booking whose time is now
	for _, l := range st.lines {
		if l.staffID == nil || *l.staffID != ds.ID || l.status != LineWaiting {
			continue
		}
		if !l.starts.After(now) && l.ends.After(now) && ds.State == "" {
			end := l.ends
			ds.State, ds.Until, ds.Guest, ds.OrderID, ds.LineID = "held", &end, l.guest, &l.orderID, &l.id
		}
		if l.starts.After(now) && ds.Next == nil {
			ds.Next = &DeskNext{At: l.starts, Guest: l.guest, Service: l.name, OrderID: l.orderID}
		}
	}
	if ds.State != "" {
		return
	}
	for _, x := range st.busy {
		if x.staff == ds.ID && x.kind == "lock" && !x.from.After(now) && x.to.After(now) {
			to := x.to
			ds.State, ds.Until, ds.Note = "break", &to, x.note
			return
		}
	}
	switch {
	case on:
		since := onFrom
		if lastFinish.After(since) {
			since = lastFinish
		}
		for _, x := range st.busy {
			if x.staff == ds.ID && (x.kind == "lock" || x.kind == "tidy") && x.to.After(since) && !x.to.After(now) {
				since = x.to
			}
		}
		ds.State, ds.Since = "free", &since
		if ds.rotSince.Before(onFrom) && ds.rotSince.Before(first) {
			ds.rotSince = onFrom
		}
	case !later.IsZero():
		ds.State, ds.Until = "later", &later
	default:
		ds.State = "off"
	}
}

// rotate numbers the people on today in the order of the rotation (§5.7).
func (st *deskState) rotate() {
	if st.set.Rotation == RotOff {
		return
	}
	in := []*DeskStaff{}
	for _, s := range st.staff {
		if s.State != "off" && s.State != "later" {
			in = append(in, s)
		}
	}
	count := func(s *DeskStaff) int {
		if st.set.ChosenCounts {
			return s.Any + s.Chosen
		}
		return s.Any
	}
	switch st.set.Rotation {
	case RotFreeLongest:
		sort.SliceStable(in, func(i, j int) bool {
			if !in[i].rotSince.Equal(in[j].rotSince) {
				return in[i].rotSince.Before(in[j].rotSince)
			}
			return in[i].sort < in[j].sort
		})
	case RotFewestAny:
		sort.SliceStable(in, func(i, j int) bool {
			if count(in[i]) != count(in[j]) {
				return count(in[i]) < count(in[j])
			}
			if !in[i].rotSince.Equal(in[j].rotSince) {
				return in[i].rotSince.Before(in[j].rotSince)
			}
			return in[i].sort < in[j].sort
		})
	case RotFixed:
		// the store's order, going on from whoever last started a turn
		sort.SliceStable(in, func(i, j int) bool { return in[i].sort < in[j].sort })
		last := -1
		var at time.Time
		for i, s := range in {
			if s.started.After(at) {
				last, at = i, s.started
			}
		}
		if last >= 0 {
			in = append(in[last+1:], in[:last+1]...)
		}
	}
	// free people first, in that order; then the others as they come free
	busy := []*DeskStaff{}
	free := []*DeskStaff{}
	for _, s := range in {
		if s.State == "free" {
			free = append(free, s)
		} else {
			busy = append(busy, s)
		}
	}
	sort.SliceStable(busy, func(i, j int) bool { return untilOf(busy[i]).Before(untilOf(busy[j])) })
	for i, s := range append(free, busy...) {
		s.Turn = i + 1
	}
}

func untilOf(s *DeskStaff) time.Time {
	if s.Until != nil {
		return *s.Until
	}
	return time.Time{}
}

func (st *deskState) loadRooms() {
	now := st.now
	for _, k := range st.bk.kinds {
		for _, r := range k.Resources {
			dr := DeskRoom{ID: r.ID, Name: r.Name, KindID: k.ID, KindName: k.Name, Color: r.Color, State: "free"}
			if !r.Active {
				dr.State = "off"
				st.rooms = append(st.rooms, dr)
				continue
			}
			for _, l := range st.lines {
				if l.resID == nil || *l.resID != r.ID {
					continue
				}
				if l.status == LineInService && dr.State == "free" {
					end := l.expectedEnd()
					dr.State, dr.Until, dr.Guest, dr.OrderID = "serving", &end, l.guest, &l.orderID
					if l.staffID != nil {
						if s := st.byStaff[*l.staffID]; s != nil {
							dr.Staff = s.Name
						}
					}
				}
			}
			for _, x := range st.busy {
				if x.res != r.ID || x.from.After(now) || !x.to.After(now) || dr.State != "free" {
					continue
				}
				to := x.to
				switch x.kind {
				case "tidy":
					dr.State, dr.Until = "tidy", &to
				case "lock":
					dr.State, dr.Until, dr.Note = "off", &to, x.note
				case "class":
					// a class in the room now (B13-6)
					dr.State, dr.Until, dr.Guest = "serving", &to, x.class
					if s := st.byStaff[x.staff]; s != nil {
						dr.Staff = s.Name
					}
				case "stay":
					if l := st.line(x.line); l != nil && l.status == LineWaiting {
						dr.State, dr.Until, dr.Guest, dr.OrderID = "held", &to, l.guest, &l.orderID
					}
				}
			}
			for _, x := range st.busy {
				if x.res != r.ID || x.kind != "stay" || !x.from.After(now) {
					continue
				}
				if l := st.line(x.line); l != nil && l.status == LineWaiting {
					dr.Next = &DeskNext{At: x.from, Guest: l.guest, Service: l.name, OrderID: l.orderID}
					if dr.State == "free" && x.from.Sub(now) <= time.Hour {
						dr.State = "soon"
					}
					break
				}
			}
			st.rooms = append(st.rooms, dr)
		}
	}
}

// loadWaiting lists who waits: booked guests here or due within half an
// hour, then the numbers in the line.
func (st *deskState) loadWaiting(ctx context.Context, q Querier) error {
	for _, l := range st.lines {
		if l.status != LineWaiting {
			continue
		}
		w := DeskWait{Kind: "order", OrderID: l.orderID, LineID: l.id, Number: l.publicNo, Guest: l.guest, ItemID: l.itemID,
			Service: l.name, Minutes: int(l.ends.Sub(l.starts).Minutes()), StaffID: l.staffID, Chosen: l.chosen, People: 1,
			lineRes: l.resID, tidy: int(l.tidy.Sub(l.ends).Minutes()), Alerts: l.cardAlerts}
		if len(l.phone) >= 4 {
			w.Phone4 = l.phone[len(l.phone)-4:]
		}
		if l.staffID != nil {
			if s := st.byStaff[*l.staffID]; s != nil {
				w.StaffName = s.Name
			}
		}
		if it := st.bk.items[l.itemID]; it != nil && it.Service != nil {
			w.roomIDs = it.Service.RoomKinds
		}
		if l.resKind != nil {
			w.roomIDs = []int64{*l.resKind}
		}
		starts := l.starts
		switch l.orderStatus {
		case SvcArrived, SvcInService:
			w.Status, w.Since = "arrived", starts
			if l.checkedIn != nil {
				w.Since = *l.checkedIn
			}
			w.Due = &starts
			w.rank = float64(starts.Unix())
		case SvcBooked:
			if starts.Sub(st.now) > 30*time.Minute || st.now.Sub(starts) > time.Hour {
				continue
			}
			w.Status, w.Since, w.Due = "due", starts, &starts
			w.rank = float64(starts.Unix())
		default:
			continue
		}
		st.waiting = append(st.waiting, w)
	}
	rows, err := q.Query(ctx, `SELECT t.id, t.letter, t.seq, t.item_id, t.want_staff_id, t.gender, t.people, t.status, t.phone,
		t.created_at, t.rank, COALESCE(s.name, ''), COALESCE(cs.name, ''), t.called_staff_id
		FROM queue_tickets t LEFT JOIN service_staff s ON s.id = t.want_staff_id LEFT JOIN service_staff cs ON cs.id = t.called_staff_id
		WHERE t.branch_id=$1 AND t.biz_date=$2::date AND t.item_id IS NOT NULL AND t.status IN ('waiting', 'called')
		ORDER BY t.rank, t.id`, st.b.ID, st.b.bizDate(st.now))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var w DeskWait
		var letter, phone, calledTo string
		var seq int
		var item int64
		var called *int64
		if err := rows.Scan(&w.TicketID, &letter, &seq, &item, &w.StaffID, &w.Gender, &w.People, &w.Status, &phone, &w.Since,
			&w.rank, &w.StaffName, &calledTo, &called); err != nil {
			return err
		}
		// a number has no name: the board says "walk-in guest"
		w.Kind, w.Number, w.ItemID, w.Chosen, w.CalledTo = "ticket", ticketNumber(letter, seq), item, w.StaffID != nil, calledTo
		if len(phone) >= 4 {
			w.Phone4 = phone[len(phone)-4:]
		}
		if it := st.bk.items[item]; it != nil && it.Service != nil {
			w.Service = it.Name
			w.Minutes = it.Service.length()
			w.tidy = it.Service.Buffer
			w.roomIDs = it.Service.RoomKinds
		}
		// numbers come after the bookings here, in the line's order
		w.rank += 1e12
		st.waiting = append(st.waiting, w)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	sort.SliceStable(st.waiting, func(i, j int) bool { return st.waiting[i].rank < st.waiting[j].rank })
	return nil
}

// freeFor says a person or a room is free in [from, to), not counting what
// line own takes.
func (st *deskState) freeFor(staff, res, own int64, from, to time.Time, taken []deskBusy) bool {
	for _, list := range [][]deskBusy{st.busy, taken} {
		for _, x := range list {
			if own != 0 && x.line == own {
				continue
			}
			if ((staff != 0 && x.staff == staff) || (res != 0 && x.res == res)) && x.from.Before(to) && from.Before(x.to) {
				return false
			}
		}
	}
	if staff != 0 {
		// a line started late runs on past its planned end
		for _, l := range st.lines {
			if l.id != own && l.status == LineInService && l.staffID != nil && *l.staffID == staff && l.expectedEnd().After(from) {
				return false
			}
		}
	}
	return true
}

// onDuty says the person works all of [from, to).
func (st *deskState) onDuty(s *DeskStaff, from, to time.Time) bool {
	return st.bk.within(st.day, s.hours, from, to)
}

// whenFree is the first time from t on a person is free for a stretch of
// length (and tidy after), within their hours today; zero when never.
func (st *deskState) whenFree(s *DeskStaff, own int64, t time.Time, length, tidy time.Duration, taken []deskBusy) time.Time {
	for i := 0; i < 50; i++ {
		if !st.onDuty(s, t, t.Add(length)) {
			// the next stretch of their hours
			next := time.Time{}
			for _, h := range s.hours {
				from := st.bk.at(st.day, h[0])
				if from.After(t) && (next.IsZero() || from.Before(next)) {
					next = from
				}
			}
			if next.IsZero() {
				return time.Time{}
			}
			t = next
			continue
		}
		if st.freeFor(s.ID, 0, own, t, t.Add(length+tidy), taken) {
			return t
		}
		// past whatever is in the way
		later := t.Add(5 * time.Minute)
		for _, list := range [][]deskBusy{st.busy, taken} {
			for _, x := range list {
				if x.staff == s.ID && x.line != own && x.from.Before(t.Add(length+tidy)) && t.Before(x.to) && x.to.After(later) {
					later = x.to
				}
			}
		}
		for _, l := range st.lines {
			if l.id != own && l.status == LineInService && l.staffID != nil && *l.staffID == s.ID && l.expectedEnd().After(t) {
				later = laterOf(later, l.expectedEnd())
			}
		}
		t = later
	}
	return time.Time{}
}

// canServe says person s may take waiting guest w.
func (st *deskState) canServe(s *DeskStaff, w *DeskWait) bool {
	it := st.bk.items[w.ItemID]
	if it == nil || !it.canDo(s.ID) || (w.Gender != "" && s.Gender != w.Gender) {
		return false
	}
	key := fmt.Sprintf("t%d", w.TicketID)
	if w.Kind == "order" {
		key = fmt.Sprintf("l%d", w.LineID)
	}
	return !slices.Contains(st.skipped[key], s.ID)
}

// room finds a room for a guest from t: the booking's own if free, else
// the first free one of a kind the service uses (the ones that cost
// nothing more first).
func (st *deskState) room(w *DeskWait, t time.Time, taken []deskBusy) (*Resource, *ResourceKind) {
	if len(w.roomIDs) == 0 {
		return nil, nil
	}
	length := time.Duration(w.Minutes) * time.Minute
	try := func(r *Resource, k *ResourceKind) bool {
		return r.Active && st.freeFor(0, r.ID, w.LineID, t, t.Add(length+time.Duration(k.TidyMin)*time.Minute), taken)
	}
	if w.lineRes != nil {
		if r := st.bk.byRes[*w.lineRes]; r != nil {
			if k := st.bk.byKind[r.KindID]; k != nil && try(r, k) {
				return r, k
			}
		}
	}
	for i, kid := range w.roomIDs {
		k := st.bk.byKind[kid]
		if k == nil {
			continue
		}
		if i > 0 && k.Fee > st.bk.byKind[w.roomIDs[0]].Fee {
			continue
		}
		for ri := range k.Resources {
			r := &k.Resources[ri]
			if (r.Fee == nil || *r.Fee <= k.Fee) && try(r, k) {
				return r, k
			}
		}
	}
	return nil, nil
}

// suggest gives each waiting guest a person and a room (§6.3 一键派) and
// how long until then: the guests in order, each taking the first who can
// (the one asked for, else the rotation's first who is free long enough —
// someone with a booking soon is not given a guest who would make them
// late for it).
func (st *deskState) suggest() {
	var taken []deskBusy
	order := []*DeskStaff{}
	for _, s := range st.staff {
		if s.Turn > 0 || st.set.Rotation == RotOff {
			order = append(order, s)
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].Turn != order[j].Turn {
			return order[i].Turn < order[j].Turn && order[i].Turn != 0
		}
		return order[i].sort < order[j].sort
	})
	for i := range st.waiting {
		w := &st.waiting[i]
		length := time.Duration(w.Minutes) * time.Minute
		tidy := time.Duration(w.tidy) * time.Minute
		from := st.now
		if w.Status == "due" && w.Due != nil && w.Due.After(from) {
			from = *w.Due
		}
		var pick *DeskStaff
		var at time.Time
		it := st.bk.items[w.ItemID]
		needsStaff := it != nil && it.Service != nil && it.Service.StaffNeed > 0
		switch {
		case !needsStaff:
			at = from
		case w.StaffID != nil && (w.Chosen || w.Kind == "order"):
			// the person asked for, or the one the booking was given
			if s := st.byStaff[*w.StaffID]; s != nil {
				if t := st.whenFree(s, w.LineID, from, length, tidy, taken); !t.IsZero() {
					pick, at = s, t
				}
			}
			if pick == nil && !w.Chosen {
				pick, at = st.firstFree(order, w, from, length, tidy, taken)
			}
		default:
			pick, at = st.firstFree(order, w, from, length, tidy, taken)
		}
		if needsStaff && pick == nil {
			continue
		}
		sg := &DeskSuggest{}
		if pick != nil {
			sg.StaffID, sg.StaffName = pick.ID, pick.Name
			sg.Rotation = !w.Chosen && (w.StaffID == nil || *w.StaffID != pick.ID || w.Kind == "ticket")
			taken = append(taken, deskBusy{staff: pick.ID, from: at, to: at.Add(length + tidy), kind: "do", line: -1})
		}
		if r, k := st.room(w, at, taken); r != nil {
			sg.ResourceID, sg.RoomName = r.ID, r.Name
			taken = append(taken, deskBusy{res: r.ID, from: at, to: at.Add(length + time.Duration(k.TidyMin)*time.Minute), kind: "stay", line: -1})
		}
		if at.After(st.now.Add(time.Minute)) {
			t := at
			sg.FreeAt = &t
		}
		w.EstMinutes = max(0, int(at.Sub(st.now).Minutes()+0.5))
		w.Suggest = sg
	}
}

// firstFree is the first person in the rotation's order who can take w,
// soonest: someone free now in turn first, else whoever comes free first.
func (st *deskState) firstFree(order []*DeskStaff, w *DeskWait, from time.Time, length, tidy time.Duration, taken []deskBusy) (*DeskStaff, time.Time) {
	var best *DeskStaff
	var bestAt time.Time
	for _, s := range order {
		if !st.canServe(s, w) {
			continue
		}
		t := st.whenFree(s, w.LineID, from, length, tidy, taken)
		if t.IsZero() {
			continue
		}
		if best == nil || t.Before(bestAt) {
			best, bestAt = s, t
		}
		if !t.After(from) {
			break // free now and first in turn
		}
	}
	return best, bestAt
}

// ServiceDeskOf is the board.
func (a *App) ServiceDeskOf(ctx context.Context, branchID int64, lang string) (*ServiceDesk, error) {
	st, err := a.deskState(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	qs, err := queueSettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &ServiceDesk{Now: st.now, Timezone: st.b.Timezone, Rotation: st.set.Rotation, StaffWord: staffWord(st.b, lang),
		Staff: []DeskStaff{}, Rooms: st.rooms, Waiting: st.waiting, Queue: qs.Service, Items: []DeskItem{}}
	if out.Rooms == nil {
		out.Rooms = []DeskRoom{}
	}
	if out.Waiting == nil {
		out.Waiting = []DeskWait{}
	}
	for _, s := range st.staff {
		out.Staff = append(out.Staff, *s)
	}
	// the rotation's order first, then the others by the store's order
	sort.SliceStable(out.Staff, func(i, j int) bool {
		ti, tj := out.Staff[i].Turn, out.Staff[j].Turn
		if (ti == 0) != (tj == 0) {
			return ti != 0
		}
		if ti != tj {
			return ti < tj
		}
		return out.Staff[i].sort < out.Staff[j].sort
	})
	out.Items = st.items()
	return out, nil
}

// items are the services the store sells, for a guest at the desk.
func (st *deskState) items() []DeskItem {
	out := []DeskItem{}
	ids := []int64{}
	for id, it := range st.bk.items {
		if it.Kind == ItemService && it.Published && !it.SoldOut && it.Service != nil && it.Service.BookShape != ShapeClass {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := st.bk.items[ids[i]], st.bk.items[ids[j]]
		if a.Sort != b.Sort {
			return a.Sort < b.Sort
		}
		return a.ID < b.ID
	})
	for _, id := range ids {
		it := st.bk.items[id]
		staff := it.Service.StaffIDs
		if staff == nil {
			staff = []int64{}
		}
		out = append(out, DeskItem{ID: it.ID, Name: it.Name, NameEn: it.NameEn, Minutes: it.Service.length(), Price: it.Price, From: it.Service.PriceFrom,
			StaffIDs: staff, Rooms: len(it.Service.RoomKinds) > 0, online: it.Service.OnlineBookable})
	}
	return out
}

// ---- what staff do on the board ----

// DeskStartInput starts a waiting guest's service (上钟): a booked line, or
// a number from the line (a service order is opened for it). StaffID and
// ResourceID are who and where (0 = as suggested / as booked).
type DeskStartInput struct {
	OrderID    int64 `json:"order_id"`
	LineID     int64 `json:"line_id"`
	TicketID   int64 `json:"ticket_id"`
	StaffID    int64 `json:"staff_id"`
	ResourceID int64 `json:"resource_id"`
	// Reprice: the guest asked for this person now (点钟): they pay for it.
	Reprice bool `json:"reprice"`
}

var errDeskGone = Err(http.StatusConflict, "INVALID_STATE", "this guest is no longer waiting")

// DeskStart starts a guest's service and says which order it is.
func (a *App) DeskStart(ctx context.Context, branchID int64, in DeskStartInput, actor Actor) (int64, error) {
	if in.TicketID != 0 {
		return a.startTicket(ctx, branchID, in, actor)
	}
	if in.OrderID == 0 || in.LineID == 0 {
		return 0, ErrValidation("choose a guest")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		s, err := lockService(ctx, tx, in.OrderID)
		if err != nil {
			return err
		}
		if s.BranchID != branchID {
			return ErrNotFound
		}
		var staff, res *int64
		var status *string
		var chosen bool
		if err := tx.QueryRow(ctx, `SELECT staff_id, resource_id, svc_status, staff_chosen FROM order_items WHERE id=$1 AND order_id=$2
			AND line_kind='service' AND prep_status <> 'cancelled'`, in.LineID, s.ID).Scan(&staff, &res, &status, &chosen); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status == nil || *status != LineWaiting {
			return errDeskGone
		}
		move := LineMove{LineID: in.LineID, Reprice: in.Reprice}
		// the guest asking now for the person the booking already gave them is
		// asking too: the line is priced for it (review 5b80f72 B13-7)
		if in.StaffID != 0 && (staff == nil || *staff != in.StaffID || in.Reprice && !chosen) {
			move.StaffID = in.StaffID
		}
		if in.ResourceID != 0 && (res == nil || *res != in.ResourceID) {
			move.ResourceID = in.ResourceID
		}
		if move.StaffID != 0 || move.ResourceID != 0 {
			b, err := readBranch(ctx, tx, branchID)
			if err != nil {
				return err
			}
			// the guest is here now: who is free now takes them, whatever the plan said
			if err := a.moveOrder(ctx, tx, b, s, MoveInput{Lines: []LineMove{move}, Force: true}, false, actor); err != nil {
				return err
			}
			if err := bumpVersion(ctx, tx, s.ID); err != nil {
				return err
			}
		}
		return a.lineAction(ctx, tx, s, in.LineID, "start", 0, actor)
	})
	return in.OrderID, err
}

func bumpVersion(ctx context.Context, tx pgx.Tx, orderID int64) error {
	_, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, orderID)
	return err
}

// startTicket opens a service order for a number and starts it: the
// service, with the person (the one waited for, or the rotation's) and the
// room. More guests on the number get the same service, whoever is free.
func (a *App) startTicket(ctx context.Context, branchID int64, in DeskStartInput, actor Actor) (int64, error) {
	var orderID int64
	var lineIDs []int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := lockTicket(ctx, tx, branchID, in.TicketID)
		if err != nil {
			return err
		}
		var item, want *int64
		var gender string
		var opened *int64
		if err := tx.QueryRow(ctx, `SELECT item_id, want_staff_id, gender, order_id FROM queue_tickets WHERE id=$1`, t.ID).
			Scan(&item, &want, &gender, &opened); err != nil {
			return err
		}
		if item == nil {
			return ErrValidation("this number is for a table")
		}
		if opened != nil {
			orderID = *opened
			return nil
		}
		if t.Status != "waiting" && t.Status != "called" && t.Status != "skipped" {
			return errDeskGone
		}
		staff := in.StaffID
		if staff == 0 && want != nil {
			staff = *want
		}
		chosen := want != nil && staff == *want
		// a number names the service only: its required choices start as the store set them (60 分钟)
		items, err := loadItems(ctx, tx, branchID, true)
		if err != nil {
			return err
		}
		var opts []int64
		for _, it := range items {
			if it.ID == *item {
				opts = presetOptions(it)
			}
		}
		lines := []ServiceLineInput{}
		for g := 1; g <= min(t.People, 9); g++ {
			l := ServiceLineInput{Guest: g, ItemID: *item, Gender: gender, OptionIDs: opts}
			if g == 1 {
				l.StaffID, l.ResourceID, l.ByStore = staff, in.ResourceID, !chosen
			}
			lines = append(lines, l)
		}
		bi := BookingInput{WalkIn: true, CustomerName: t.Number, Lines: lines, Member: MemberInput{Phone: t.Phone}, Force: true}
		var out BookedOrder
		anon := t.Phone == ""
		if !anon {
			if err := a.cleanMember(ctx, tx, branchID, &bi.Member, false); err != nil {
				anon, bi.Member = true, MemberInput{}
			}
		}
		if err := a.staffBookTx(ctx, tx, branchID, fmt.Sprintf("queue-ticket-%d", t.ID), &bi, anon, actor, &out); err != nil {
			return err
		}
		orderID = out.OrderID
		if _, err := tx.Exec(ctx, `UPDATE queue_tickets SET status='seated', seated_at=now(), closed_at=now(), order_id=$2,
			called_staff_id = COALESCE(called_staff_id, $3) WHERE id=$1`, t.ID, orderID, nullID(staff)); err != nil {
			return err
		}
		if err := queueEvent(ctx, tx, branchID, t.ID, actor, "start", map[string]any{"order_id": orderID, "staff_id": staff}); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM order_items WHERE order_id=$1 AND line_kind='service' AND guest_no=1 ORDER BY id`, orderID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		lineIDs = ids
		if len(ids) == 0 {
			return nil
		}
		s, err := lockService(ctx, tx, orderID)
		if err != nil {
			return err
		}
		return a.lineAction(ctx, tx, s, ids[0], "start", 0, actor)
	})
	_ = lineIDs
	return orderID, err
}

// DeskSkip passes someone over for a guest, with the reason (§5.7: 跳过要写原因).
type DeskSkipInput struct {
	StaffID  int64  `json:"staff_id"`
	Reason   string `json:"reason"`
	TicketID int64  `json:"ticket_id"`
	LineID   int64  `json:"line_id"`
}

func (a *App) DeskSkip(ctx context.Context, branchID int64, in DeskSkipInput, actor Actor) error {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || len([]rune(in.Reason)) > 60 {
		return ErrValidation("write why, in up to 60 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_staff WHERE id=$1 AND branch_id=$2)`, in.StaffID, branchID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		var by *int64
		if actor.Type == "staff" && actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO rotation_skips (branch_id, staff_id, reason, ticket_id, order_item_id, created_by)
			VALUES ($1,$2,$3,$4,$5,$6)`, branchID, in.StaffID, in.Reason, nullID(in.TicketID), nullID(in.LineID), by); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}

// SkipCount is how often someone was passed over in a month, and why.
type SkipCount struct {
	StaffID int64          `json:"staff_id"`
	Name    string         `json:"name"`
	Count   int            `json:"count"`
	Reasons map[string]int `json:"reasons"`
}

// DeskSkips counts a month's skips per person (YYYY-MM; "" this month).
func (a *App) DeskSkips(ctx context.Context, branchID int64, month string) ([]SkipCount, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	loc := b.location()
	var from time.Time
	if month == "" {
		y, m, _ := time.Now().In(loc).Date()
		from = time.Date(y, m, 1, 0, 0, 0, 0, loc)
	} else if from, err = time.ParseInLocation("2006-01", month, loc); err != nil {
		return nil, ErrValidation("the month is YYYY-MM")
	}
	rows, err := a.DB.Query(ctx, `SELECT s.id, s.name, k.reason, count(*) FROM rotation_skips k JOIN service_staff s ON s.id = k.staff_id
		WHERE k.branch_id=$1 AND k.created_at >= $2 AND k.created_at < $3 GROUP BY 1, 2, 3 ORDER BY 1`, branchID, from, from.AddDate(0, 1, 0))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SkipCount{}
	for rows.Next() {
		var id int64
		var name, reason string
		var n int
		if err := rows.Scan(&id, &name, &reason, &n); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].StaffID != id {
			out = append(out, SkipCount{StaffID: id, Name: name, Reasons: map[string]int{}})
		}
		out[len(out)-1].Count += n
		out[len(out)-1].Reasons[reason] += n
	}
	return out, rows.Err()
}

// DeskRoomReady marks a room tidied (已打扫): it is free now.
func (a *App) DeskRoomReady(ctx context.Context, branchID, resourceID int64, actor Actor) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM resources WHERE id=$1 AND branch_id=$2)`, resourceID, branchID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM service_busy WHERE resource_id=$1 AND kind='tidy' AND during @> now()
			AND lower(during) > now() - interval '1 second'`, resourceID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE service_busy SET during = tstzrange(lower(during), now())
			WHERE resource_id=$1 AND kind='tidy' AND during @> now()`, resourceID); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "service.room_ready", map[string]any{"resource_id": resourceID}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
}

// DeskBreak takes someone off for a while (休息 30 分钟) from now.
func (a *App) DeskBreak(ctx context.Context, branchID, staffID int64, minutes int, note string, actor Actor) error {
	if minutes < 5 || minutes > 240 {
		return ErrValidation("a break is 5 to 240 minutes")
	}
	// from now, or from when what they are on now ends (tidying up after a guest)
	from := time.Now()
	var busyTo *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT max(upper(during)) FROM service_busy WHERE branch_id=$1 AND staff_id=$2 AND during @> now()`,
		branchID, staffID).Scan(&busyTo); err != nil {
		return err
	}
	if busyTo != nil && busyTo.After(from) {
		from = *busyTo
	}
	_, err := a.AddLock(ctx, branchID, Lock{StaffID: &staffID, From: from, To: from.Add(time.Duration(minutes) * time.Minute), Note: note}, actor)
	return err
}

// MyBreak is a person's own break from the work app (我休息 30 分钟).
func (a *App) MyBreak(ctx context.Context, userID, staffID int64, minutes int) error {
	var branchID int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id FROM service_staff WHERE id=$1 AND user_id=$2 AND active`, staffID, userID).Scan(&branchID)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return a.DeskBreak(ctx, branchID, staffID, minutes, "", Actor{Type: "staff", ID: userID})
}

// presetOptions are the choices a service starts with: in each group that
// must be chosen, the ones the store marked to start with, else the first
// that are not sold out.
func presetOptions(it *Item) []int64 {
	out := []int64{}
	for _, g := range it.Groups {
		if g.MinSelect <= 0 {
			continue
		}
		var picked []int64
		for _, o := range g.Options {
			if o.Preset && !o.SoldOut && len(picked) < max(g.MaxSelect, g.MinSelect) {
				picked = append(picked, o.ID)
			}
		}
		for _, o := range g.Options {
			if len(picked) >= g.MinSelect {
				break
			}
			if !o.SoldOut && !slices.Contains(picked, o.ID) {
				picked = append(picked, o.ID)
			}
		}
		out = append(out, picked...)
	}
	return out
}
