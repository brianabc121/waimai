package app

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What the pages read of a store's services (docs/ORDER_KIND_DESIGN.md §7,
// §8.2, docs/BOOKING_DESIGN.md §7, §8): what a guest needs to book, the day's
// service orders, the calendar of people and rooms, and a person's own day.

// StoreBooking is what a guest needs to book at a store besides its
// services (which the storefront lists): who serves, their levels, the kinds
// of room and the rules.
type StoreBooking struct {
	// StaffWord is what the store calls its people ("发型师", "技师").
	StaffWord string `json:"staff_word"`
	// Timezone is the store's: the times offered are its clock.
	Timezone  string        `json:"timezone"`
	Staff     []PublicStaff `json:"staff"`
	Levels    []StaffLevel  `json:"levels"`
	RoomKinds []PublicRoom  `json:"room_kinds"`
	Settings  PublicRules   `json:"settings"`
	// Licensed names the store's licences the platform checked ("已登记执照").
	Licensed []string `json:"licensed"`
	// CardFor is what each service is for when the store keeps cards about
	// pets or cars ("pet", "car"; "" for the guest themselves): the booking
	// page asks which pet (§5.8).
	CardFor string `json:"card_for"`
	// Promotions are the store's offers on bookings running now, as the
	// storefront gives those on goods (docs/SERVICE_STORE_STYLE_DESIGN.md FD2).
	Promotions []Promotion `json:"promotions"`
	// Venues are the tables, rooms and courts charged by the time, with the
	// plan a table opened now is charged by (G6): a guest sees what an hour
	// costs before coming (docs/SERVICE_STORE_STYLE_DESIGN.md FD23).
	Venues []PublicVenue `json:"venues"`
}

// PublicVenue is a kind of table as guests see it: how many there are, how
// many nobody is on now, and how the time is charged.
type PublicVenue struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	NameEn   string     `json:"name_en"`
	Capacity int        `json:"capacity"`
	Count    int        `json:"count"`
	Free     int        `json:"free"`
	Plan     *TimedPlan `json:"plan"`
}

// PublicStaff is a person as guests see them.
type PublicStaff struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Photo     string   `json:"photo"`
	LevelID   *int64   `json:"level_id"`
	LevelName string   `json:"level_name"`
	Bio       string   `json:"bio"`
	Tags      []string `json:"tags"`
	Gender    string   `json:"gender,omitempty"`
	// Certified: the person has a certificate ("持证").
	Certified bool `json:"certified"`
	// HomeOK: they go to homes (§5.9).
	HomeOK bool `json:"home_ok,omitempty"`
	// Stars and Reviews: their stars from guests; Stars is 0 until there are
	// five (docs/BOOKING_DESIGN.md §10.3), so one or two do not tip it.
	Stars   float64 `json:"stars"`
	Reviews int     `json:"reviews"`
}

// PublicRoom is a kind of room as guests see it (G5: its fee).
type PublicRoom struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Capacity int    `json:"capacity"`
	Fee      int64  `json:"fee"`
}

// PublicRules are the booking rules a guest is told.
type PublicRules struct {
	Confirm    bool   `json:"confirm"`
	SlotMin    int    `json:"slot_min"`
	LeadMin    int    `json:"lead_min"`
	AheadDays  int    `json:"ahead_days"`
	ChangeMin  int    `json:"change_min"`
	ChosenFee  int64  `json:"chosen_fee"`
	GenderPick bool   `json:"gender_pick"`
	RoomPick   bool   `json:"room_pick"`
	Notice     string `json:"notice"`
	// MinorsParent: the booking page asks to tick that anyone under 18
	// comes with a parent (§9 of SERVICE_DESIGN).
	MinorsParent bool `json:"minors_parent"`
	// Visit and Home: the guest can book at the store, at their home
	// (§5.9; home also needs the platform's yes where it checks).
	// HomeTrip is the minutes kept for the way, HomeLeadMin how soon a
	// home visit can be booked.
	Visit       bool `json:"visit"`
	Home        bool `json:"home"`
	HomeTrip    int  `json:"home_trip"`
	HomeLeadMin int  `json:"home_lead_min"`
	// HomeFee is the least and the most of the fee for coming, by the store's
	// areas (G7): told before the guest has an address (FD21).
	HomeFee [2]int64 `json:"home_fee"`
}

// staffWord is the store's word for its people in a language.
func staffWord(b *Branch, lang string) string {
	set := b.booking()
	if lang != "zh" && lang != "zh-Hant" && set.StaffWordEn != "" {
		return set.StaffWordEn
	}
	if set.StaffWord != "" && (lang == "zh" || lang == "zh-Hant" || set.StaffWordEn == "") {
		return set.StaffWord
	}
	return industryIn(b.BusinessType, lang).StaffWord
}

// StoreBookingInfo is what the booking pages of a store read (its people
// online, the kinds of room with rooms online, the rules).
func (a *App) StoreBookingInfo(ctx context.Context, slug, lang string) (*StoreBooking, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	set := b.booking()
	out := &StoreBooking{StaffWord: staffWord(b, lang), Timezone: b.Timezone, Staff: []PublicStaff{}, RoomKinds: []PublicRoom{}, Venues: []PublicVenue{},
		Settings: PublicRules{Confirm: set.Confirm, SlotMin: set.SlotMin, LeadMin: set.LeadMin, AheadDays: set.AheadDays,
			ChangeMin: set.ChangeMin, ChosenFee: set.ChosenFee, GenderPick: set.GenderPick, RoomPick: set.RoomPick, Notice: set.Notice,
			MinorsParent: set.MinorsParent, HomeTrip: set.HomeTrip, HomeLeadMin: set.HomeLeadMin}}
	out.Settings.Visit = whereOpen(ctx, a.DB, b, false) == nil
	if err := whereOpen(ctx, a.DB, b, true); err == nil {
		out.Settings.Home = true
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE(min(fee), 0), COALESCE(max(fee), 0) FROM delivery_zones
			WHERE branch_id=$1 AND active AND polygon IS NOT NULL`, b.ID).Scan(&out.Settings.HomeFee[0], &out.Settings.HomeFee[1]); err != nil {
			return nil, err
		}
	} else if !isCode(err, "HOME_UNAVAILABLE") && !isCode(err, "HOME_UNDER_REVIEW") {
		return nil, err
	}
	staff, err := loadStaff(ctx, a.DB, b.ID, false)
	if err != nil {
		return nil, err
	}
	stars, err := staffStars(ctx, a.DB, b.ID)
	if err != nil {
		return nil, err
	}
	for _, s := range staff {
		if !s.Online {
			continue
		}
		p := PublicStaff{ID: s.ID, Name: s.Name, Photo: s.Photo, LevelID: s.LevelID, LevelName: s.LevelName, Bio: s.Bio, Tags: s.Tags,
			Certified: len(s.Certs) > 0, HomeOK: s.HomeOK}
		if st, ok := stars[s.ID]; ok {
			p.Reviews = st.Count
			if st.Count >= staffStarsMin {
				p.Stars = st.Avg
			}
		}
		if set.GenderPick {
			p.Gender = s.Gender
		}
		out.Staff = append(out.Staff, p)
	}
	if out.Levels, err = loadLevels(ctx, a.DB, b.ID); err != nil {
		return nil, err
	}
	if out.Licensed, err = verifiedLicences(ctx, a.DB, b.ID, lang); err != nil {
		return nil, err
	}
	forms, err := loadForms(ctx, a.DB, b.ID)
	if err != nil {
		return nil, err
	}
	for _, s := range []string{"pet", "car"} {
		if f := forms[s]; f != nil && f.On && out.CardFor == "" {
			out.CardFor = s
		}
	}
	brand, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	if out.Promotions, err = livePromotions(ctx, a.DB, b, brand.ID, "service"); err != nil {
		return nil, err
	}
	kinds, err := loadResourceKinds(ctx, a.DB, b.ID)
	if err != nil {
		return nil, err
	}
	timed := []*ResourceKind{}
	for _, k := range kinds {
		online := false
		for _, r := range k.Resources {
			online = online || (r.Online && r.Active)
		}
		if k.Timed != nil && k.activeCount() > 0 {
			timed = append(timed, k)
		}
		if online {
			out.RoomKinds = append(out.RoomKinds, PublicRoom{ID: k.ID, Name: k.Name, NameEn: k.NameEn, Capacity: k.Capacity, Fee: k.Fee})
		}
	}
	if len(timed) == 0 {
		return out, nil
	}
	free, err := a.freeTables(ctx, b.ID, timed, time.Now())
	if err != nil {
		return nil, err
	}
	for _, k := range timed {
		out.Venues = append(out.Venues, PublicVenue{ID: k.ID, Name: k.Name, NameEn: k.NameEn, Capacity: k.Capacity,
			Count: k.activeCount(), Free: free[k.ID], Plan: k.Timed})
	}
	return out, nil
}

// dayIn is the local midnight of day ("" = today) in the store's time zone.
func dayIn(b *Branch, day string) (time.Time, error) {
	loc := b.location()
	if day == "" {
		y, m, d := time.Now().In(loc).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, loc), nil
	}
	t, err := time.ParseInLocation("2006-01-02", day, loc)
	if err != nil {
		return time.Time{}, ErrValidation("the day is YYYY-MM-DD")
	}
	return t, nil
}

// ServiceDay is a day's service orders (the service orders page §8.2).
type ServiceDay struct {
	Day      string   `json:"day"`
	Timezone string   `json:"timezone"`
	Orders   []*Order `json:"orders"`
	// Counts are the day's orders by state, before the filters.
	Counts map[string]int `json:"counts"`
	// Waiting is how many bookings, any day from now on, wait for the store to confirm.
	Waiting int `json:"waiting"`
}

// ServiceDayFilter narrows the list: a state (or "closed" for cancelled and
// missed), a person, and words matching the guest, the phone or the number.
type ServiceDayFilter struct {
	Status  string
	StaffID int64
	Search  string
}

// ServiceDayOf lists a store's service orders starting on a day, by time.
func (a *App) ServiceDayOf(ctx context.Context, branchID int64, day string, f ServiceDayFilter) (*ServiceDay, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	from, err := dayIn(b, day)
	if err != nil {
		return nil, err
	}
	to := from.AddDate(0, 0, 1)
	orders, err := queryOrders(ctx, a.DB, `o.branch_id=$1 AND o.kind='service' AND o.starts_at >= $2 AND o.starts_at < $3
		ORDER BY o.starts_at, o.id`, branchID, from, to)
	if err != nil {
		return nil, err
	}
	out := &ServiceDay{Day: from.Format("2006-01-02"), Timezone: b.Timezone, Orders: []*Order{}, Counts: map[string]int{}}
	search := strings.ToLower(strings.TrimSpace(f.Search))
	for _, o := range orders {
		st := o.Service.Status
		out.Counts[st]++
		switch {
		case f.Status == "closed" && st != SvcCancelled && st != SvcNoShow:
			continue
		case f.Status != "" && f.Status != "closed" && st != f.Status:
			continue
		}
		if f.StaffID != 0 {
			mine := false
			for _, it := range o.Items {
				mine = mine || (it.Svc != nil && it.Svc.StaffID != nil && *it.Svc.StaffID == f.StaffID)
			}
			if !mine {
				continue
			}
		}
		if search != "" && !strings.Contains(strings.ToLower(o.CustomerName), search) &&
			!strings.Contains(o.CustomerPhone, search) && !strings.Contains(strings.ToLower(o.PublicNo), search) {
			continue
		}
		out.Orders = append(out.Orders, o)
	}
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM orders WHERE branch_id=$1 AND kind='service' AND service_status='pending'
		AND starts_at > now()`, branchID).Scan(&out.Waiting)
	return out, err
}

// ServiceBoard is a day of the calendar (docs/BOOKING_DESIGN.md §8.1,
// docs/SERVICE_DESIGN.md §6.1): each person's hours and each room, what
// takes them, and the orders the blocks belong to.
type ServiceBoard struct {
	Day      string `json:"day"`
	Timezone string `json:"timezone"`
	// Open are the store's hours that day, in minutes of the day.
	Open  []Span          `json:"open"`
	Staff []BoardStaff    `json:"staff"`
	Rooms []*ResourceKind `json:"rooms"`
	Busy  []BoardBusy     `json:"busy"`
	// Orders are the day's live service orders (not cancelled or missed).
	Orders []*Order `json:"orders"`
	// StaffWord is what the store calls its people.
	StaffWord string `json:"staff_word"`
}

// BoardStaff is a person on the calendar: their hours that day (none = off).
type BoardStaff struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Photo     string `json:"photo"`
	LevelName string `json:"level_name"`
	Color     string `json:"color"`
	Gender    string `json:"gender"`
	Online    bool   `json:"online"`
	Hours     []Span `json:"hours"`
	// Note is the day's own note ("请假"); Own: the day differs from the week.
	Note string `json:"note"`
	Own  bool   `json:"own"`
}

// BoardBusy is a block on the calendar: a service line's doing, tidying or
// stay, or a lock.
type BoardBusy struct {
	ID         int64     `json:"id"`
	StaffID    *int64    `json:"staff_id"`
	ResourceID *int64    `json:"resource_id"`
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	Kind       string    `json:"kind"`
	OrderID    *int64    `json:"order_id"`
	LineID     *int64    `json:"line_id"`
	Forced     bool      `json:"forced"`
	Note       string    `json:"note"`
	// ClassID: a class session takes its teacher and room (kind class, §5.11)
	ClassID *int64 `json:"class_id,omitempty"`
	// an approved leave (kind leave): its request, and the kind of leave
	// (Note: the merchant's own name, LeaveCode: the platform's kind)
	RequestID *int64 `json:"request_id,omitempty"`
	LeaveCode string `json:"leave_code,omitempty"`
}

// ServiceBoardOf reads one day of a store's calendar.
func (a *App) ServiceBoardOf(ctx context.Context, branchID int64, day, lang string) (*ServiceBoard, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	from, err := dayIn(b, day)
	if err != nil {
		return nil, err
	}
	to := from.AddDate(0, 0, 1)
	bk, err := loadBook(ctx, a.DB, b, from, to, 0)
	if err != nil {
		return nil, err
	}
	key := from.Format("2006-01-02")
	out := &ServiceBoard{Day: key, Timezone: b.Timezone, Open: b.storeSpans(), Staff: []BoardStaff{}, Rooms: bk.kinds, Busy: []BoardBusy{},
		StaffWord: staffWord(b, lang)}
	// the day's own notes ("请假", B14-19)
	notes := map[int64]string{}
	if err := rowsEach(ctx, a.DB, `SELECT n.staff_id, n.note FROM service_staff_day_notes n JOIN service_staff s ON s.id = n.staff_id
		WHERE s.branch_id=$1 AND n.day=$2::date`, []any{b.ID, key}, func(r pgx.Rows) error {
		var id int64
		var note string
		if err := r.Scan(&id, &note); err != nil {
			return err
		}
		notes[id] = note
		return nil
	}); err != nil {
		return nil, err
	}
	for _, s := range bk.staff {
		hours, own := bk.rota.spans(whoServes(s).key(), from)
		out.Staff = append(out.Staff, BoardStaff{ID: s.ID, Name: s.Name, Photo: s.Photo, LevelName: s.LevelName, Color: s.Color,
			Gender: s.Gender, Online: s.Online, Hours: hours, Own: own, Note: notes[s.ID]})
	}
	rows, err := a.DB.Query(ctx, `SELECT sb.id, sb.staff_id, sb.resource_id, lower(sb.during), upper(sb.during), sb.kind,
		oi.order_id, sb.order_item_id, sb.forced,
		CASE WHEN sb.kind = 'class' THEN COALESCE((SELECT m.name FROM class_sessions s JOIN menu_items m ON m.id = s.item_id
			WHERE s.id = sb.class_id), '') ELSE sb.note END, sb.class_id
		FROM service_busy sb LEFT JOIN order_items oi ON oi.id = sb.order_item_id
		WHERE sb.branch_id=$1 AND sb.during && tstzrange($2, $3) ORDER BY lower(sb.during), sb.id`, branchID, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var x BoardBusy
		if err := rows.Scan(&x.ID, &x.StaffID, &x.ResourceID, &x.From, &x.To, &x.Kind, &x.OrderID, &x.LineID, &x.Forced, &x.Note,
			&x.ClassID); err != nil {
			rows.Close()
			return nil, err
		}
		out.Busy = append(out.Busy, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// approved leave, a block of its own on the person (docs/STAFF_REQUEST_DESIGN.md §6.4)
	_, leaves, err := serviceLeaveSpans(ctx, a.DB, branchID, bk.staff, from, to)
	if err != nil {
		return nil, err
	}
	for _, l := range leaves {
		for _, s := range bk.staff {
			if s.UserID != nil && *s.UserID == l.userID {
				sid, rid := s.ID, l.requestID
				out.Busy = append(out.Busy, BoardBusy{ID: -rid, StaffID: &sid, From: l.starts, To: l.ends, Kind: "leave",
					Note: l.typeName, LeaveCode: l.typeCode, RequestID: &rid})
			}
		}
	}
	// a class's seats are on its block, not each on the calendar
	out.Orders, err = queryOrders(ctx, a.DB, `o.branch_id=$1 AND o.kind='service' AND o.starts_at < $3 AND o.ends_at > $2
		AND o.service_status NOT IN ('cancelled', 'no_show') AND o.class_session_id IS NULL ORDER BY o.starts_at, o.id`, branchID, from, to)
	return out, err
}

// MyServiceDay is a person's own day on the staff workbench ("我的今天",
// docs/ORDER_KIND_DESIGN.md §8.5): the orders with their lines, in every
// store they serve in. StaffIDs are the person's own, to tell their lines.
type MyServiceDay struct {
	Day      string   `json:"day"`
	StaffIDs []int64  `json:"staff_ids"`
	Orders   []*Order `json:"orders"`
	// Guests are, by order, the alerts on the guest's cards and their last
	// record here (docs/BOOKING_DESIGN.md §10.1, SERVICE_DESIGN §5.8).
	Guests map[int64]*GuestNotes `json:"guests"`
	// Classes are the sessions the person teaches that day, with their
	// rosters to check guests in (§5.11); their seats are not in Orders.
	Classes []ClassSession `json:"classes"`
}

// MyServiceDayOf reads the day of the person signed in as user.
func (a *App) MyServiceDayOf(ctx context.Context, userID int64, day string) (*MyServiceDay, error) {
	out := &MyServiceDay{StaffIDs: []int64{}, Orders: []*Order{}, Classes: []ClassSession{}}
	rows, err := a.DB.Query(ctx, `SELECT id, branch_id FROM service_staff WHERE user_id=$1 AND active ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	byBranch := map[int64][]int64{}
	branches := []int64{}
	for rows.Next() {
		var id, bid int64
		if err := rows.Scan(&id, &bid); err != nil {
			rows.Close()
			return nil, err
		}
		if byBranch[bid] == nil {
			branches = append(branches, bid)
		}
		byBranch[bid] = append(byBranch[bid], id)
		out.StaffIDs = append(out.StaffIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, bid := range branches {
		b, err := a.BranchByID(ctx, bid)
		if err != nil {
			return nil, err
		}
		from, err := dayIn(b, day)
		if err != nil {
			return nil, err
		}
		out.Day = from.Format("2006-01-02")
		orders, err := queryOrders(ctx, a.DB, `o.branch_id=$1 AND o.kind='service' AND o.service_status NOT IN ('cancelled', 'no_show', 'pending')
			AND o.class_session_id IS NULL AND EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id
				AND (i.staff_id = ANY($2) OR i.staff2_id = ANY($2)) AND i.prep_status <> 'cancelled'
				AND i.starts_at >= $3 AND i.starts_at < $4) ORDER BY o.starts_at, o.id`, bid, byBranch[bid], from, from.AddDate(0, 0, 1))
		if err != nil {
			return nil, err
		}
		out.Orders = append(out.Orders, orders...)
		classes, err := teacherClasses(ctx, a.DB, bid, byBranch[bid], from, from.AddDate(0, 0, 1))
		if err != nil {
			return nil, err
		}
		for i := range classes {
			classes[i].Timezone = b.Timezone
		}
		out.Classes = append(out.Classes, classes...)
	}
	var err2 error
	out.Guests, err2 = a.guestNotes(ctx, a.DB, out.Orders)
	return out, err2
}
