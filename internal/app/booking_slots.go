package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

// When a service can be booked (docs/BOOKING_DESIGN.md §7.2,
// docs/SERVICE_DESIGN.md §5.4, §5.5): a start time works when every guest's
// services fit one after another from it, each with the people it takes and
// a room of a kind it can use, all free and on duty for as long as they are
// needed. The person is taken for the doing and the tidying after (not the
// wait between, when they may serve someone else); the room for the guest's
// whole stay and its own tidying. Guests who come together start at the
// same time and may share a room that holds them both.
//
// The plan is worked out again inside the transaction that books it, and the
// database's no-overlap constraints (service_busy) settle a race.

// ServiceLineInput is one service a guest wants.
type ServiceLineInput struct {
	// Guest is which guest (1 for the one booking); GuestName optional ("朋友").
	Guest     int    `json:"guest"`
	GuestName string `json:"guest_name"`
	ItemID    int64  `json:"item_id"`
	// OptionIDs are the chosen specs and add-ons (时长、加项), with their minutes.
	OptionIDs  []int64 `json:"option_ids"`
	NoteTagIDs []int64 `json:"note_tag_ids"`
	Note       string  `json:"note"`
	// StaffID is the person asked for (0 = anyone, the store decides);
	// Staff2ID the second when the service takes two.
	StaffID  int64 `json:"staff_id"`
	Staff2ID int64 `json:"staff2_id"`
	// Gender narrows "anyone" to women (f) or men (m), when the store lets
	// guests ask (§5.2).
	Gender string `json:"gender"`
	// RoomKindID is the kind of room the guest picked (§5.3), 0 for the
	// service's own; ResourceID, staff only, a room itself.
	RoomKindID int64 `json:"room_kind_id"`
	ResourceID int64 `json:"resource_id"`
	// ByStore, staff only: StaffID is who the store gave the guest (the
	// rotation, 轮钟), not someone the guest asked for: no level price and no
	// fee for asking (BK2, G2), as for "anyone".
	ByStore bool `json:"by_store"`
	// CardID is the profile card the service is for (the pet, the car);
	// CardName makes a new card with only a name, filled in later.
	CardID   int64  `json:"card_id"`
	CardName string `json:"card_name"`
	// keepRoom: a line moved on its own to someone else keeps its room.
	keepRoom bool
}

// busySpan is one stretch someone or something is taken.
type busySpan struct {
	staff, res int64
	from, to   time.Time
	kind       string
}

// planLine is one service placed at a time.
type planLine struct {
	in    ServiceLineInput
	item  *Item
	staff []int64
	// chosen: the guest asked for staff[0] (and staff[1] when asked for too)
	chosen []bool
	res    *Resource
	kind   *ResourceKind
	// sharedWith is the line (index) holding the room this guest shares; -1 none
	sharedWith int
	// fee is the room's fee this line brings (G5), 0 for none or shared
	fee                                int64
	start, waitFrom, waitTo, end, tidy time.Time
	busy                               []busySpan
	// way is the time kept for the way to a home and back (§5.9), 0 at the store
	way time.Duration
}

// bookBook is what a store's books look like around some days: who works
// when, the rooms, and what is taken.
type bookBook struct {
	b       *Branch
	loc     *time.Location
	items   map[int64]*Item
	staff   []*ServiceStaff
	byStaff map[int64]*ServiceStaff
	// rota: who works when (docs/STAFF_REQUEST_DESIGN.md §6.1)
	rota     *rotaDays
	kinds    []*ResourceKind
	byKind   map[int64]*ResourceKind
	byRes    map[int64]*Resource
	levelPos map[int64]int
	busy     []busySpan
	// load is how many services each person has on each day (the fairest
	// "anyone" is the one with the fewest)
	load map[int64]map[string]int
	// customer: only what customers may book (online services, people and rooms)
	customer bool
	// force: staff put the booking in even where it clashes
	force bool
	// anyHour: a table charged by the time is added to an order at any hour,
	// as one is opened at the tables page: its stretch is not held to the
	// store's hours nor to one day (G6; review 5b80f72 B14-7)
	anyHour bool
	// home: the booking is at the customer's home (§5.9): the people who
	// go there, no rooms, and the way there and back (trip) kept free
	home bool
	trip time.Duration
}

// loadBook reads a store's books for [from, to), leaving out the lines of
// order skip (being moved).
func loadBook(ctx context.Context, q Querier, b *Branch, from, to time.Time, skip int64) (*bookBook, error) {
	bk := &bookBook{b: b, loc: b.location(), items: map[int64]*Item{}, byStaff: map[int64]*ServiceStaff{},
		byKind: map[int64]*ResourceKind{}, byRes: map[int64]*Resource{}, levelPos: map[int64]int{}, load: map[int64]map[string]int{}}
	items, err := loadItems(ctx, q, b.ID, false)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		bk.items[it.ID] = it
	}
	if bk.staff, err = loadStaff(ctx, q, b.ID, false); err != nil {
		return nil, err
	}
	for _, s := range bk.staff {
		bk.byStaff[s.ID] = s
	}
	f, t := from.In(bk.loc).AddDate(0, 0, -1), to.In(bk.loc).AddDate(0, 0, 1)
	if bk.rota, err = loadRotaDays(ctx, q, b.ID, bk.loc, time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, bk.loc),
		time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, bk.loc)); err != nil {
		return nil, err
	}
	if bk.kinds, err = loadResourceKinds(ctx, q, b.ID); err != nil {
		return nil, err
	}
	for _, k := range bk.kinds {
		bk.byKind[k.ID] = k
		for i := range k.Resources {
			bk.byRes[k.Resources[i].ID] = &k.Resources[i]
		}
	}
	levels, err := loadLevels(ctx, q, b.ID)
	if err != nil {
		return nil, err
	}
	for i, l := range levels {
		bk.levelPos[l.ID] = i
	}
	rows, err := q.Query(ctx, `SELECT COALESCE(sb.staff_id, 0), COALESCE(sb.resource_id, 0), lower(sb.during), upper(sb.during), sb.kind
		FROM service_busy sb LEFT JOIN order_items oi ON oi.id = sb.order_item_id
		WHERE sb.branch_id=$1 AND sb.during && tstzrange($2, $3) AND (oi.order_id IS NULL OR oi.order_id <> $4)`,
		b.ID, from.Add(-24*time.Hour), to.Add(24*time.Hour), skip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s busySpan
		if err := rows.Scan(&s.staff, &s.res, &s.from, &s.to, &s.kind); err != nil {
			return nil, err
		}
		bk.busy = append(bk.busy, s)
		if s.staff != 0 && s.kind == "do" {
			d := s.from.In(bk.loc).Format("2006-01-02")
			if bk.load[s.staff] == nil {
				bk.load[s.staff] = map[string]int{}
			}
			bk.load[s.staff][d]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// a table in use is taken until a block from now, or the end it was booked to
	tables, err := tablesInUse(ctx, q, b.ID, skip)
	if err != nil {
		return nil, err
	}
	bk.busy = append(bk.busy, tables...)
	// approved leave: the person cannot be booked (docs/STAFF_REQUEST_DESIGN.md §6.5)
	leave, _, err := serviceLeaveSpans(ctx, q, b.ID, bk.staff, from.Add(-24*time.Hour), to.Add(24*time.Hour))
	if err != nil {
		return nil, err
	}
	bk.busy = append(bk.busy, leave...)
	return bk, nil
}

// at is minute m of the day day (local), however long the day is.
func (bk *bookBook) at(day time.Time, m int) time.Time {
	y, mo, d := day.Date()
	return time.Date(y, mo, d, 0, m, 0, 0, bk.loc)
}

// dayOf is local midnight of t's day.
func (bk *bookBook) dayOf(t time.Time) time.Time {
	y, m, d := t.In(bk.loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, bk.loc)
}

// within says [from, to) lies inside one of a day's stretches.
func (bk *bookBook) within(day time.Time, spans []Span, from, to time.Time) bool {
	for _, s := range spans {
		if !from.Before(bk.at(day, s[0])) && !to.After(bk.at(day, s[1])) {
			return true
		}
	}
	return false
}

// hoursOf is a person's stretches on a day: their shifts on the rota (the
// template's in a week nobody has made yet).
func (bk *bookBook) hoursOf(s *ServiceStaff, day time.Time) []Span {
	h, _ := bk.rota.spans(whoServes(s).key(), day)
	return h
}

// free says nothing in busy (nor in more, the plan so far) takes the person
// or room in [from, to). Two stretches on the way (trip) may overlap: the
// way from one home to the next is one trip.
func free(busy, more []busySpan, staff, res int64, from, to time.Time, trip ...bool) bool {
	onWay := len(trip) > 0 && trip[0]
	for _, list := range [][]busySpan{busy, more} {
		for _, s := range list {
			if onWay && s.kind == "trip" {
				continue
			}
			if ((staff != 0 && s.staff == staff) || (res != 0 && s.res == res)) && s.from.Before(to) && from.Before(s.to) {
				return false
			}
		}
	}
	return true
}

// extraMin is the minutes a line's chosen options add.
// maxLineOptions is the most options (and note tags) one service line names.
const maxLineOptions = 40

// What one guest books themselves (R4): people in one booking (the page
// offers four), services in it, and the hours of service one phone holds
// ahead at a store; groups larger than that ask the store.
const (
	customerMaxGuests     = 4
	customerMaxLines      = 8
	customerAheadMinutes  = 24 * 60
	customerMovesPerOrder = 3
)

// hasOption is whether id is one of the item's options.
func (it *Item) hasOption(id int64) bool {
	for _, g := range it.Groups {
		for _, o := range g.Options {
			if o.ID == id {
				return true
			}
		}
	}
	return false
}

func extraMin(it *Item, optionIDs []int64) int {
	n := 0
	for _, g := range it.Groups {
		for _, o := range g.Options {
			for _, id := range optionIDs {
				if id == o.ID {
					n += o.ExtraMin
				}
			}
		}
	}
	return n
}

var (
	errNoSuchService = Err(http.StatusConflict, "ITEM_UNAVAILABLE", "this service cannot be booked")
	errNoTime        = Err(http.StatusConflict, "SLOT_TAKEN", "this time is not free, please pick another")
	errNotDoneThere  = Err(http.StatusConflict, "NOT_DONE_THERE", "this service is not done there (at the store or at home)")
	// a class is booked as a seat of one of its sessions (§5.11)
	errClassBySession = Err(http.StatusConflict, "CLASS_BY_SESSION", "a class is booked as a seat of a session on the timetable")
)

// checkLines checks what a booking asks for against the store's books.
func (bk *bookBook) checkLines(lines []ServiceLineInput) error {
	if len(lines) == 0 || len(lines) > 20 {
		return ErrValidation("book 1 to 20 services")
	}
	// A guest's own booking is for a few people with a few services each,
	// as the booking page offers: one phone number does not fill a small
	// store's days with one order (docs/SECURITY_REVIEW_NEW_MODULES.md R4).
	if bk.customer && len(lines) > customerMaxLines {
		return ErrValidation("book up to 8 services at a time; the store takes larger groups")
	}
	guests := map[int]bool{}
	set := bk.b.booking()
	for i := range lines {
		l := &lines[i]
		if l.Guest == 0 {
			l.Guest = 1
		}
		l.GuestName = strings.TrimSpace(l.GuestName)
		switch {
		case l.Guest < 1 || l.Guest > 9:
			return ErrValidation("guests are numbered 1 to 9")
		case len([]rune(l.GuestName)) > 30 || len([]rune(l.Note)) > 200: // characters, as the page counts (B14-21)
			return ErrValidation("text too long")
		case !slices.Contains([]string{"", "f", "m"}, l.Gender):
			return ErrValidation("gender is f, m or empty")
		}
		guests[l.Guest] = true
		it := bk.items[l.ItemID]
		if it == nil || it.Kind != ItemService || !it.Published || it.SoldOut {
			return errNoSuchService
		}
		// A line names a few of the service's own options: the free times
		// are worked out for every start of the days asked, so a long list
		// would take seconds of the server for one request
		// (docs/SECURITY_REVIEW_NEW_MODULES.md R3).
		if len(l.OptionIDs) > maxLineOptions || len(l.NoteTagIDs) > maxLineOptions {
			return ErrValidation("too many options")
		}
		for _, id := range l.OptionIDs {
			if !it.hasOption(id) {
				return ErrD(http.StatusUnprocessableEntity, "OPTIONS_INVALID", "this option is not the service's",
					map[string]any{"item_id": it.ID})
			}
		}
		if it.Service.BookShape == ShapeClass {
			return errClassBySession
		}
		where := WhereVisit
		if bk.home {
			where = WhereHome
			l.RoomKindID, l.ResourceID = 0, 0
		}
		if !it.Service.at(where) {
			return errNotDoneThere
		}
		if bk.customer {
			if !it.Service.OnlineBookable {
				return errNoSuchService
			}
			if l.Gender != "" && !set.GenderPick {
				l.Gender = ""
			}
			if l.RoomKindID != 0 && !set.RoomPick {
				l.RoomKindID = 0
			}
			l.ResourceID, l.ByStore = 0, false
		}
		l.CardName = strings.TrimSpace(l.CardName)
		if len([]rune(l.CardName)) > 30 {
			return ErrValidation("text too long")
		}
		if l.ByStore && l.StaffID == 0 {
			l.ByStore = false
		}
		for _, id := range []int64{l.StaffID, l.Staff2ID} {
			if id == 0 {
				continue
			}
			s := bk.byStaff[id]
			if s == nil || !it.canDo(id) || (bk.customer && !s.Online) || (bk.home && !s.HomeOK) {
				return Err(http.StatusConflict, "STAFF_UNAVAILABLE", "this person does not do this service")
			}
		}
		if l.Staff2ID != 0 && (it.Service.StaffNeed < 2 || l.Staff2ID == l.StaffID) {
			return ErrValidation("a second person is only for a service that takes two")
		}
		if it.Service.StaffNeed == 0 {
			l.StaffID, l.Staff2ID, l.Gender = 0, 0, ""
		}
		if l.RoomKindID != 0 && !slices.Contains(it.Service.RoomKinds, l.RoomKindID) {
			return ErrValidation("this service does not use that kind of room")
		}
		if l.ResourceID != 0 {
			r := bk.byRes[l.ResourceID]
			if r == nil || !r.Active || !slices.Contains(it.Service.RoomKinds, r.KindID) {
				return ErrValidation("this service does not use that room")
			}
		}
	}
	if bk.customer && len(guests) > customerMaxGuests {
		return ErrValidation("book for up to 4 people at a time; the store takes larger groups")
	}
	for g := 1; g <= len(guests); g++ {
		if !guests[g] {
			return ErrValidation("guests are numbered from 1 without gaps")
		}
	}
	return nil
}

// guestsOf is the number of guests in lines.
func guestsOf(lines []ServiceLineInput) int {
	n := 0
	for _, l := range lines {
		n = max(n, l.Guest)
	}
	return n
}

// plan places lines from start t, or says it cannot.
func (bk *bookBook) plan(t time.Time, lines []ServiceLineInput) ([]*planLine, bool) {
	day := bk.dayOf(t)
	store := bk.b.storeSpans()
	out := make([]*planLine, len(lines))
	var taken []busySpan
	// each guest's services one after another from t
	next := map[int]time.Time{}
	for i, l := range lines {
		it := bk.items[l.ItemID]
		sp := it.Service
		s, ok := next[l.Guest]
		if !ok {
			s = t
		}
		do, wait, do2 := sp.DurDo, sp.DurWait, sp.DurDo2
		if x := extraMin(it, l.OptionIDs); do2 > 0 {
			do2 += x
		} else {
			do += x
		}
		p := &planLine{in: l, item: it, start: s, sharedWith: -1}
		if bk.home {
			p.way = bk.trip
		}
		p.end = s.Add(time.Duration(do+wait+do2) * time.Minute)
		if wait > 0 {
			p.waitFrom = s.Add(time.Duration(do) * time.Minute)
			p.waitTo = p.waitFrom.Add(time.Duration(wait) * time.Minute)
		}
		p.tidy = p.end.Add(time.Duration(sp.Buffer) * time.Minute)
		next[l.Guest] = p.end
		// the guest is at the store while it is open, all on one day
		if !bk.force && !(bk.anyHour && sp.BookShape == ShapeTimed) &&
			(!bk.within(day, store, p.start, p.end) || bk.dayOf(p.end.Add(-time.Minute)) != day) {
			return nil, false
		}
		out[i] = p
	}
	// rooms first for guests who come together (a double room), then each
	// line's people and room; a home has none
	if bk.home || !bk.shareRooms(out, &taken) {
		// no shared room: each finds its own below
		for _, p := range out {
			p.sharedWith, p.res, p.kind = -1, nil, nil
		}
		taken = nil
	}
	// those asked for first: "anyone" for one guest must not take the person
	// another guest asked for
	for _, asked := range []bool{true, false} {
		for _, p := range out {
			if (p.in.StaffID != 0) == asked && !bk.placeStaff(p, day, &taken) {
				return nil, false
			}
		}
	}
	for _, p := range out {
		if !bk.home && p.res == nil && p.sharedWith < 0 && !p.in.keepRoom && len(p.item.Service.RoomKinds) > 0 {
			if !bk.placeRoom(p, &taken) {
				return nil, false
			}
		}
	}
	return out, true
}

// segments are the stretches a line's person works: the doing (and doing
// again after the wait) and the tidying after.
func (p *planLine) segments() [][2]time.Time {
	if p.waitFrom.IsZero() {
		return [][2]time.Time{{p.start, p.end}}
	}
	return [][2]time.Time{{p.start, p.waitFrom}, {p.waitTo, p.end}}
}

// staffFits says person s can do line p: on duty for every part, free for
// it and its tidying.
func (bk *bookBook) staffFits(s *ServiceStaff, p *planLine, day time.Time, taken []busySpan) bool {
	if bk.home && !s.HomeOK {
		return false
	}
	if bk.force {
		return true
	}
	hours := bk.hoursOf(s, day)
	for _, seg := range p.segments() {
		if !bk.within(day, hours, seg[0], seg[1]) || !free(bk.busy, taken, s.ID, 0, seg[0], seg[1]) {
			return false
		}
	}
	if !p.tidy.Equal(p.end) && !free(bk.busy, taken, s.ID, 0, p.end, p.tidy) {
		return false
	}
	// the way there before and back after: nothing else then, though it may
	// be the way from or to another home
	for _, w := range p.trips() {
		if !free(bk.busy, taken, s.ID, 0, w[0], w[1], true) {
			return false
		}
	}
	return true
}

// trips are the stretches on the way to a home visit and back from it.
func (p *planLine) trips() [][2]time.Time {
	if p.way <= 0 {
		return nil
	}
	return [][2]time.Time{{p.start.Add(-p.way), p.start}, {p.tidy, p.tidy.Add(p.way)}}
}

// placeStaff finds the people a line takes.
func (bk *bookBook) placeStaff(p *planLine, day time.Time, taken *[]busySpan) bool {
	need := p.item.Service.StaffNeed
	asked := []int64{p.in.StaffID, p.in.Staff2ID}
	for k := 0; k < need; k++ {
		var pick *ServiceStaff
		if asked[k] != 0 {
			if s := bk.byStaff[asked[k]]; s != nil && bk.staffFits(s, p, day, *taken) {
				pick = s
			}
			if pick == nil {
				return false
			}
		} else {
			pick = bk.anyone(p, day, *taken)
			if pick == nil {
				return false
			}
		}
		p.staff = append(p.staff, pick.ID)
		p.chosen = append(p.chosen, asked[k] != 0 && !(k == 0 && p.in.ByStore))
		for _, seg := range p.segments() {
			*taken = append(*taken, busySpan{staff: pick.ID, from: seg[0], to: seg[1], kind: "do"})
		}
		if p.tidy.After(p.end) {
			*taken = append(*taken, busySpan{staff: pick.ID, from: p.end, to: p.tidy, kind: "tidy"})
		}
		for _, w := range p.trips() {
			*taken = append(*taken, busySpan{staff: pick.ID, from: w[0], to: w[1], kind: "trip"})
		}
	}
	return true
}

// anyone is who the store puts on a line nobody was asked for (§7.2): of
// those who do it and are free, the one with the fewest services that day,
// then the lower level (the base price is the lower level's), then the
// store's order.
func (bk *bookBook) anyone(p *planLine, day time.Time, taken []busySpan) *ServiceStaff {
	var best *ServiceStaff
	d := day.Format("2006-01-02")
	pos := func(s *ServiceStaff) int {
		if s.LevelID == nil {
			return -1
		}
		return bk.levelPos[*s.LevelID]
	}
	for _, s := range bk.staff {
		if !p.item.canDo(s.ID) || (bk.customer && !s.Online) || (p.in.Gender != "" && s.Gender != p.in.Gender) ||
			slices.Contains(p.staff, s.ID) || !bk.staffFits(s, p, day, taken) {
			continue
		}
		if bk.force && !free(bk.busy, taken, s.ID, 0, p.start, p.end) {
			continue // even forcing, "anyone" is someone free
		}
		if best == nil || bk.load[s.ID][d] < bk.load[best.ID][d] ||
			(bk.load[s.ID][d] == bk.load[best.ID][d] && pos(s) < pos(best)) {
			best = s
		}
	}
	return best
}

// roomKinds are the kinds of room a line may be given, in order: the one
// asked for; else the service's default, then its other kinds that cost
// nothing (a guest is never put in a room that costs more unasked, §5.3).
func (bk *bookBook) roomKinds(p *planLine) []*ResourceKind {
	var out []*ResourceKind
	if p.in.ResourceID != 0 {
		if r := bk.byRes[p.in.ResourceID]; r != nil {
			if k := bk.byKind[r.KindID]; k != nil {
				out = append(out, k)
			}
		}
		return out
	}
	if p.in.RoomKindID != 0 {
		if k := bk.byKind[p.in.RoomKindID]; k != nil {
			out = append(out, k)
		}
		return out
	}
	for i, id := range p.item.Service.RoomKinds {
		if k := bk.byKind[id]; k != nil && (i == 0 || k.Fee == 0) {
			out = append(out, k)
		}
	}
	return out
}

// roomFits says room r of kind k is free for [from, to) and its tidying.
func (bk *bookBook) roomFits(r *Resource, k *ResourceKind, from, to time.Time, taken []busySpan) bool {
	if !r.Active || (bk.customer && !r.Online) {
		return false
	}
	if bk.force {
		return true
	}
	return free(bk.busy, taken, 0, r.ID, from, to.Add(time.Duration(k.TidyMin)*time.Minute))
}

// rooms lists the rooms of kind k a line may take, the ones that cost no
// more than the kind first (a room with its own higher fee only when asked).
func (bk *bookBook) rooms(p *planLine, k *ResourceKind) []*Resource {
	var out, dear []*Resource
	for i := range k.Resources {
		r := &k.Resources[i]
		if p.in.ResourceID != 0 && r.ID != p.in.ResourceID {
			continue
		}
		if r.fee(k) > k.Fee && p.in.ResourceID == 0 {
			dear = append(dear, r)
			continue
		}
		out = append(out, r)
	}
	if p.in.RoomKindID != 0 || p.in.ResourceID != 0 {
		out = append(out, dear...)
	}
	return out
}

// placeRoom gives a line a room for the guest's stay.
func (bk *bookBook) placeRoom(p *planLine, taken *[]busySpan) bool {
	for _, k := range bk.roomKinds(p) {
		for _, r := range bk.rooms(p, k) {
			if bk.roomFits(r, k, p.start, p.end, *taken) {
				bk.takeRoom(p, r, k, p.start, p.end, taken)
				return true
			}
		}
	}
	return false
}

func (bk *bookBook) takeRoom(p *planLine, r *Resource, k *ResourceKind, from, to time.Time, taken *[]busySpan) {
	p.res, p.kind, p.fee = r, k, r.fee(k)
	*taken = append(*taken, busySpan{res: r.ID, from: from, to: to, kind: "stay"})
	if k.TidyMin > 0 {
		*taken = append(*taken, busySpan{res: r.ID, from: to, to: to.Add(time.Duration(k.TidyMin) * time.Minute), kind: "tidy"})
	}
}

// shareRooms puts guests who come together in one room that holds them all
// (§5.5): the first service of each guest, when they all take a room and a
// kind they can all use holds that many. It says false when it found none
// (the guests then get a room each).
func (bk *bookBook) shareRooms(lines []*planLine, taken *[]busySpan) bool {
	firsts := []*planLine{}
	seen := map[int]bool{}
	for _, p := range lines {
		if !seen[p.in.Guest] {
			seen[p.in.Guest] = true
			firsts = append(firsts, p)
		}
	}
	if len(firsts) < 2 {
		return false
	}
	var kinds []*ResourceKind
	for i, p := range firsts {
		ks := bk.roomKinds(p)
		if len(ks) == 0 {
			return false
		}
		if i == 0 {
			kinds = ks
			continue
		}
		kinds = slices.DeleteFunc(kinds, func(k *ResourceKind) bool {
			return !slices.ContainsFunc(ks, func(x *ResourceKind) bool { return x.ID == k.ID })
		})
	}
	from, to := firsts[0].start, firsts[0].end
	for _, p := range firsts {
		to = laterOf(to, p.end)
	}
	for _, k := range kinds {
		// a room for two that costs is shared only when asked for by kind or by room
		if k.Capacity < len(firsts) || (k.Fee > 0 && firsts[0].in.RoomKindID != k.ID && firsts[0].in.ResourceID == 0) {
			continue
		}
		for _, r := range bk.rooms(firsts[0], k) {
			if bk.roomFits(r, k, from, to, *taken) {
				bk.takeRoom(firsts[0], r, k, from, to, taken)
				for _, p := range firsts[1:] {
					p.res, p.kind, p.sharedWith = r, k, 0
				}
				// the share is held by the first guest's line
				for i, p := range lines {
					if p == firsts[0] {
						for _, q := range firsts[1:] {
							q.sharedWith = i
						}
					}
				}
				return true
			}
		}
	}
	return false
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// ---- what customers and staff see ----

// SlotDay is the times one day offers.
type SlotDay struct {
	Day   string   `json:"day"`
	Times []string `json:"times"`
	// Full: the store works that day, but nothing fits.
	Full bool `json:"full"`
}

// SlotsInput asks for the free times for some services.
type SlotsInput struct {
	From  string             `json:"from"` // YYYY-MM-DD, the first day
	Days  int                `json:"days"` // 1 to 14
	Lines []ServiceLineInput `json:"lines"`
	// Skip is an order being moved: its own time is free for it.
	Skip int64 `json:"skip"`
	// Where is visit or home (the people who go to homes, and the way there
	// and back, §5.9).
	Where string `json:"where"`
	// People, guests only: also the first time each person could take each
	// guest (docs/SERVICE_STORE_STYLE_DESIGN.md FD12).
	People bool `json:"people"`
	// first stops at the first day with times free, at so many of them (0
	// all): what a card says (soonest).
	first int
}

// PersonSlot is the first time a person could take a guest's services, in
// the guest's days; ID 0 is anyone. Next is "2006-01-02 15:04" in the
// store's time, "" when they have none.
type PersonSlot struct {
	Guest int    `json:"guest"`
	ID    int64  `json:"id"`
	Next  string `json:"next"`
}

// Slots is the free times, and each person's first when they were asked for.
type Slots struct {
	Days   []SlotDay    `json:"days"`
	People []PersonSlot `json:"people,omitempty"`
}

// starts lists the start times of a day in the store's steps.
func (bk *bookBook) starts(day time.Time) []time.Time {
	step := bk.b.booking().SlotMin
	var out []time.Time
	for _, s := range bk.b.storeSpans() {
		for m := s[0] + (step-s[0]%step)%step; m < s[1]; m += step {
			out = append(out, bk.at(day, m))
		}
	}
	return out
}

// slots works out the free times of in.Days days from in.From.
func (a *App) slots(ctx context.Context, q Querier, b *Branch, in SlotsInput, customer bool) ([]SlotDay, error) {
	in.People = false
	s, err := a.slotsAnd(ctx, q, b, in, customer)
	if err != nil {
		return nil, err
	}
	return s.Days, nil
}

// slotsAnd is slots, and each person's first when they are asked for.
func (a *App) slotsAnd(ctx context.Context, q Querier, b *Branch, in SlotsInput, customer bool) (*Slots, error) {
	loc := b.location()
	first, err := time.ParseInLocation("2006-01-02", in.From, loc)
	if err != nil {
		return nil, ErrValidation("from is YYYY-MM-DD")
	}
	if in.Days < 1 || in.Days > 14 {
		in.Days = 7
	}
	set := b.booking()
	home, err := whereHome(in.Where)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	earliest, latest := now, now.AddDate(0, 0, set.AheadDays+1)
	if customer {
		earliest = now.Add(time.Duration(customerLead(set, home)) * time.Minute)
	}
	bk, err := loadBook(ctx, q, b, first, first.AddDate(0, 0, in.Days), in.Skip)
	if err != nil {
		return nil, err
	}
	bk.customer = customer
	bk.atHome(home)
	if err := bk.checkLines(in.Lines); err != nil {
		return nil, err
	}
	out := &Slots{Days: []SlotDay{}}
	for d := range in.Days {
		out.Days = append(out.Days, bk.slotDay(first, d, earliest, latest, in.Lines, in.first))
		if in.first > 0 && len(out.Days[d].Times) > 0 {
			break
		}
	}
	if in.People && customer {
		out.People = bk.firstOf(first, in.Days, earliest, latest, in.Lines)
	}
	return out, nil
}

// peopleTries is how many times one request tries a person at a time of day
// while it looks for each person's first (R3: one request never takes
// seconds of the server). Past it the rest are left out: the page then says
// nothing of when they are free.
const peopleTries = 20000

// firstOf finds, for each guest, the first time each person who does one of
// their services could take them, the others' choices as they are. What a
// person does not do is done by anyone.
func (bk *bookBook) firstOf(first time.Time, days int, earliest, latest time.Time, lines []ServiceLineInput) []PersonSlot {
	out, left := []PersonSlot{}, peopleTries
	for g := 1; g <= guestsOf(lines); g++ {
		for _, id := range append([]int64{0}, bk.onlineStaff()...) {
			ls, does, cost := slices.Clone(lines), id == 0, 0
			for i := range ls {
				if ls[i].Guest == g {
					ls[i].StaffID, ls[i].Staff2ID = 0, 0
					if it := bk.items[ls[i].ItemID]; id != 0 && it.Service.StaffNeed > 0 && it.canDo(id) {
						ls[i].StaffID, does = id, true
					}
				}
				if ls[i].StaffID != 0 {
					cost++
				} else {
					cost += len(bk.staff)
				}
			}
			if !does {
				continue
			}
			p := PersonSlot{Guest: g, ID: id}
			for d := 0; d < days && p.Next == ""; d++ {
				if left -= cost * len(bk.starts(bk.dayOf(first.AddDate(0, 0, d).Add(12*time.Hour)))); left < 0 {
					return out
				}
				if sd := bk.slotDay(first, d, earliest, latest, ls, 1); len(sd.Times) > 0 {
					p.Next = sd.Day + " " + sd.Times[0]
				}
			}
			out = append(out, p)
		}
	}
	return out
}

// onlineStaff are the people guests may ask for, in the store's order.
func (bk *bookBook) onlineStaff() []int64 {
	var out []int64
	for _, s := range bk.staff {
		if s.Online && (!bk.home || s.HomeOK) {
			out = append(out, s.ID)
		}
	}
	return out
}

// slotDay is the times the services can start at, d days after first, not
// before earliest (and for customers not after latest); most stops at
// so many of them (0 all).
func (bk *bookBook) slotDay(first time.Time, d int, earliest, latest time.Time, lines []ServiceLineInput, most int) SlotDay {
	day := bk.dayOf(first.AddDate(0, 0, d).Add(12 * time.Hour))
	sd := SlotDay{Day: day.Format("2006-01-02"), Times: []string{}}
	works := false
	for _, t := range bk.starts(day) {
		if t.Before(earliest) || (bk.customer && t.After(latest)) {
			continue
		}
		works = true
		if _, ok := bk.plan(t, lines); ok {
			sd.Times = append(sd.Times, t.In(bk.loc).Format("15:04"))
			if len(sd.Times) == most {
				break
			}
		}
	}
	sd.Full = works && len(sd.Times) == 0
	return sd
}

// BookingSlots is the free times on a store's page, and who is free when.
func (a *App) BookingSlots(ctx context.Context, slug string, in SlotsInput) (*Slots, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	if !b.SellsServices() {
		return nil, ErrNotFound
	}
	in.Skip = 0
	return a.slotsAnd(ctx, a.DB, b, in, true)
}

// StaffSlots is the free times as the store's staff see them (no lead
// time or limit on how far ahead), for moving an order (Skip) too.
func (a *App) StaffSlots(ctx context.Context, branchID int64, in SlotsInput) ([]SlotDay, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	return a.slots(ctx, a.DB, b, in, false)
}
