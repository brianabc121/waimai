package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Service orders (docs/ORDER_KIND_DESIGN.md §5): a booking is a service order
// from the moment it is made, S-1532, with its lines priced then (the quote,
// K5) and an estimate of what it will come to (K6). At the store it is
// checked in (the prices are checked again, the lower one counts), served,
// added to, and paid like a table's bill. A cancelled or missed one never
// counts as a sale (K7).

// A service order's states (§5.2).
const (
	SvcPending   = "pending"
	SvcBooked    = "booked"
	SvcArrived   = "arrived"
	SvcInService = "in_service"
	SvcToPay     = "to_pay"
	SvcDone      = "done"
	SvcCancelled = "cancelled"
	SvcNoShow    = "no_show"
)

// A service line's states.
const (
	LineWaiting   = "waiting"
	LineInService = "in_service"
	LineDone      = "done"
)

// TypeWalkIn is a service order opened for a guest who came in without one.
const TypeWalkIn = "walk_in"

// svcFees are what a service order is charged besides its lines (K4): no
// packaging fee; the service charge only when the store says so.
func svcFees(b *Branch) TaxConfig {
	c := b.taxConfig()
	c.PackagingFee = 0
	if !b.ServiceFeeOnService {
		c.ServiceChargeBP = 0
	}
	return c
}

// svcLine is a line of a service order about to be written.
type svcLine struct {
	QuoteLine
	kind      string // service or fee
	plan      *planLine
	levelID   *int64
	resKindID *int64 // the kind of room the guest asked for (fee lines: the room's kind)
	resID     *int64
	extends   *int64 // 加钟: the line it makes longer (G3)
	// timed: a line of a booked table's estimate (G6), written with the
	// table's planned stretch (planSeg), not as a line of its own
	timed bool
}

// System options a service line may carry (BK2, G2), as LineOption.System.
const (
	sysLevel  = "level"
	sysChosen = "chosen"
)

// levelOption is what asking for a person of a level adds to a service
// (BK2): their level's price less the base price; nil when the same.
func levelOption(it *Item, s *ServiceStaff, lv map[int64]StaffLevel) *LineOption {
	if s == nil || s.LevelID == nil {
		return nil
	}
	d := it.levelPrice(s.LevelID) - it.Price
	if d == 0 {
		return nil
	}
	l := lv[*s.LevelID]
	return &LineOption{Name: l.Name, NameEn: l.NameEn, PriceDelta: d, System: sysLevel}
}

// chosenOption is the fee for asking for someone (点钟费, G2), nil for none.
func chosenOption(it *Item, set BookingSettings) *LineOption {
	fee := set.ChosenFee
	if it.Service != nil && it.Service.ChosenFee != nil {
		fee = *it.Service.ChosenFee
	}
	if fee <= 0 {
		return nil
	}
	return &LineOption{Name: "点钟", NameEn: "Requested", PriceDelta: fee, System: sysChosen}
}

// withSystem puts the system options on a priced line and prices it again.
func withSystem(ql *QuoteLine, opts ...*LineOption) {
	for _, o := range opts {
		if o == nil {
			continue
		}
		ql.Options = append(ql.Options, *o)
		ql.UnitPrice += o.PriceDelta
	}
	ql.LineTotal = ql.UnitPrice * int64(ql.Qty)
}

// priceRoomFee is the line a room's fee makes (G5).
func roomFeeLine(k *ResourceKind, r *Resource, fee int64) QuoteLine {
	name, en := "房费："+k.Name, "Room: "+k.Name
	if k.NameEn != "" {
		en = "Room: " + k.NameEn
	}
	return QuoteLine{Name: name, NameEn: en, UnitPrice: fee, Qty: 1, LineTotal: fee, Options: []LineOption{},
		NoteTags: []LineNoteTag{}, Basket: 1}
}

// pricePlan prices placed lines: each service with its options, the level
// and the fee for asking for someone, and a line for each room that costs.
func pricePlan(ctx context.Context, q Querier, b *Branch, bk *bookBook, plan []*planLine, lang string, customer bool) ([]svcLine, error) {
	in := make([]QuoteLineInput, len(plan))
	for i, p := range plan {
		in[i] = QuoteLineInput{ItemID: p.in.ItemID, Qty: 1, OptionIDs: p.in.OptionIDs, Note: p.in.Note, NoteTagIDs: p.in.NoteTagIDs}
	}
	priced, _, err := priceLines(ctx, q, b.ID, "visit", in)
	if err != nil {
		return nil, err
	}
	if customer {
		if err := localizeLines(ctx, q, b, lang, priced); err != nil {
			return nil, err
		}
	}
	levels, err := loadLevels(ctx, q, b.ID)
	if err != nil {
		return nil, err
	}
	lv := map[int64]StaffLevel{}
	for _, l := range levels {
		lv[l.ID] = l
	}
	set := b.booking()
	out := []svcLine{}
	for i, p := range plan {
		sl := svcLine{QuoteLine: priced[i], kind: ItemService, plan: p}
		if len(p.staff) > 0 && p.chosen[0] {
			s := bk.byStaff[p.staff[0]]
			sl.levelID = s.LevelID
			withSystem(&sl.QuoteLine, levelOption(p.item, s, lv), chosenOption(p.item, set))
		}
		if p.in.RoomKindID != 0 {
			id := p.in.RoomKindID
			sl.resKindID = &id
		}
		if p.res != nil {
			id := p.res.ID
			sl.resID = &id
		}
		out = append(out, sl)
	}
	for _, p := range plan {
		if p.res != nil && p.sharedWith < 0 && p.fee > 0 {
			rid, kid := p.res.ID, p.kind.ID
			out = append(out, svcLine{QuoteLine: roomFeeLine(p.kind, p.res, p.fee), kind: ItemFee, plan: p, resID: &rid, resKindID: &kid})
		}
	}
	// a booked table: the estimate of its time (G6), the booked stretch cut into blocks
	for _, p := range plan {
		if p.item.Service.BookShape != ShapeTimed {
			continue
		}
		if p.res == nil || p.kind == nil || p.kind.Timed == nil {
			return nil, errNoSuchService
		}
		rid, kid := p.res.ID, p.kind.ID
		_, _, lines := timedQuote(*p.kind.Timed, p.start, p.end, b.location())
		for _, ql := range lines {
			out = append(out, svcLine{QuoteLine: ql, kind: ItemFee, plan: p, resID: &rid, resKindID: &kid, timed: true})
		}
	}
	return out, nil
}

// estimate prices lines as an order would be, without one (K6: the
// service promotion of the day the service is). At a home, the fee for
// coming is the delivery fee (G7).
func estimate(ctx context.Context, q Querier, b *Branch, brandID int64, phone string, start time.Time, lines []svcLine,
	home *homePlace) (*priced, error) {
	m := &orderMoney{BranchID: b.ID, BrandID: brandID, ServiceType: home.serviceType(), Phone: phone, Created: time.Now(),
		Opened: start, Fees: svcFees(b), Lines: []moneyLine{}, DeliveryFee: home.fee()}
	for i, l := range lines {
		m.Lines = append(m.Lines, moneyLine{ID: int64(-1 - i), Amount: l.LineTotal, ItemID: l.ItemID, Unit: l.UnitPrice})
	}
	p, _, err := m.reprice(ctx, q, b, nil, promoPolicy{at: start, pick: true})
	return p, err
}

// BookingInput is a booking: when, and what each guest wants.
type BookingInput struct {
	Start time.Time          `json:"start"`
	Lines []ServiceLineInput `json:"lines"`
	// Note and NoteTagIDs are for the store (整单备注, mode booking).
	Note         string  `json:"note"`
	NoteTagIDs   []int64 `json:"note_tag_ids"`
	CustomerName string  `json:"customer_name"`
	Lang         string  `json:"lang"`
	// ExpectedTotal is the estimate the guest saw; another one means
	// prices moved meanwhile.
	ExpectedTotal *int64 `json:"expected_total"`
	// OwnSite: booked on the store's own page (set by the server).
	OwnSite bool `json:"-"`
	// Try is the owner's try link while the store gets ready.
	Try      string `json:"try"`
	CameFrom string `json:"came_from"`
	CameAI   string `json:"came_ai"`
	// Staff only: who it is for, where they asked, and whether to put it in
	// where it clashes; WalkIn opens it for someone here now.
	BrandID   int64       `json:"brand_id"`
	Member    MemberInput `json:"member"`
	StaffNote string      `json:"staff_note"`
	Force     bool        `json:"force"`
	WalkIn    bool        `json:"walk_in"`
	// Minors: the guest says a parent or guardian comes with anyone under
	// age (stores that ask, §11 of SERVICE_DESIGN).
	Minors bool `json:"minors"`
	// Where is visit (at the store, "") or home (at the customer's, §5.9).
	// The home is one of the customer's saved addresses (AddressID); staff
	// type it or pick one of the member's, with its pin.
	Where       string   `json:"where"`
	AddressID   *int64   `json:"address_id"`
	AddressLine string   `json:"address_line"`
	AddressUnit string   `json:"address_unit"`
	AddressNote string   `json:"address_note"`
	Lat         *float64 `json:"lat"`
	Lng         *float64 `json:"lng"`
	// class: a seat of a class session (§5.11), set by the server; the
	// seat's line is the session's, and takes no time of its own
	class *classPlan
}

// BookingEstimate is what a booking will cost, as the confirmation shows it.
type BookingEstimate struct {
	Start  time.Time        `json:"start"`
	End    time.Time        `json:"end"`
	Lines  []EstimateLine   `json:"lines"`
	Totals Totals           `json:"totals"`
	Status string           `json:"status"` // booked, or pending when the store confirms first
	Notice string           `json:"notice"`
	Dish   []DishDiscount   `json:"dish_discounts"`
	Change BookingChangeWay `json:"change"`
	// Warnings are things the guest should know before booking: a card
	// whose answer ran out (expired_card), and whether the store refuses it.
	Warnings []BookingWarning `json:"warnings"`
	// Home is where a home visit goes and its fee; nil at the store.
	Home *HomeAt `json:"home,omitempty"`
	// Trip is the minutes kept for the way before and after a home visit.
	Trip int `json:"trip,omitempty"`
}

// BookingWarning is one thing to know before booking.
type BookingWarning struct {
	Code  string   `json:"code"`
	Names []string `json:"names,omitempty"`
	Block bool     `json:"block,omitempty"`
}

// BookingChangeWay is how long the guest can change or cancel it themselves.
type BookingChangeWay struct {
	Minutes int `json:"minutes"`
}

// EstimateLine is one line of an estimate.
type EstimateLine struct {
	Kind      string       `json:"kind"`
	ItemID    int64        `json:"item_id"`
	Name      string       `json:"name"`
	NameEn    string       `json:"name_en"`
	NameTr    string       `json:"name_tr,omitempty"`
	Options   []LineOption `json:"options"`
	UnitPrice int64        `json:"unit_price"`
	LineTotal int64        `json:"line_total"`
	Guest     int          `json:"guest"`
	StaffID   int64        `json:"staff_id"`
	StaffName string       `json:"staff_name"`
	Chosen    bool         `json:"chosen"`
	Room      string       `json:"room"`
	StartsAt  time.Time    `json:"starts_at"`
	EndsAt    time.Time    `json:"ends_at"`
}

func estimateOut(bk *bookBook, lines []svcLine, p *priced, start time.Time) *BookingEstimate {
	e := &BookingEstimate{Start: start, End: start, Lines: []EstimateLine{}, Totals: p.Totals, Dish: p.dishDiscounts(),
		Notice: bk.b.booking().Notice, Change: BookingChangeWay{Minutes: bk.b.booking().ChangeMin}, Warnings: []BookingWarning{}}
	for _, l := range lines {
		el := EstimateLine{Kind: l.kind, ItemID: l.ItemID, Name: l.Name, NameEn: l.NameEn, NameTr: l.NameTr, Options: l.Options,
			UnitPrice: l.UnitPrice, LineTotal: l.LineTotal, Guest: l.plan.in.Guest}
		if l.kind == ItemService {
			el.StartsAt, el.EndsAt = l.plan.start, l.plan.end
			e.End = laterOf(e.End, l.plan.end)
			if len(l.plan.staff) > 0 {
				el.StaffID, el.Chosen = l.plan.staff[0], l.plan.chosen[0]
				el.StaffName = bk.byStaff[el.StaffID].Name
			}
		}
		if l.plan.res != nil {
			el.Room = l.plan.res.Name
		}
		e.Lines = append(e.Lines, el)
	}
	return e
}

// prepareBooking places and prices a booking at in.Start.
func prepareBooking(ctx context.Context, q Querier, b *Branch, in *BookingInput, customer bool, skip int64) (*bookBook, []svcLine, *priced, error) {
	if in.Start.IsZero() {
		return nil, nil, nil, ErrValidation("pick a time")
	}
	bk, err := loadBook(ctx, q, b, in.Start, in.Start.Add(24*time.Hour), skip)
	if err != nil {
		return nil, nil, nil, err
	}
	bk.customer, bk.force = customer, !customer && in.Force
	home, err := whereHome(in.Where)
	if err != nil {
		return nil, nil, nil, err
	}
	bk.atHome(home)
	if err := bk.checkLines(in.Lines); err != nil {
		return nil, nil, nil, err
	}
	plan, ok := bk.plan(in.Start, in.Lines)
	if !ok {
		return nil, nil, nil, errNoTime
	}
	lines, err := pricePlan(ctx, q, b, bk, plan, in.Lang, customer)
	if err != nil {
		return nil, nil, nil, err
	}
	return bk, lines, nil, nil
}

// checkCustomerTime checks a guest's own booking against the store's rules.
func checkCustomerTime(b *Branch, start time.Time, home bool) error {
	set := b.booking()
	now := time.Now()
	if start.Before(now.Add(time.Duration(customerLead(set, home)) * time.Minute)) {
		return Err(http.StatusConflict, "TOO_SOON", "this time is too soon to book")
	}
	if start.After(now.AddDate(0, 0, set.AheadDays+1)) {
		return Err(http.StatusConflict, "TOO_FAR", "this time is too far ahead to book")
	}
	return nil
}

// guest drops from a guest's own booking what only staff say (review R6):
// their note, a walk-in, whom it is for, putting it in where it clashes.
func (in *BookingInput) guest() {
	in.StaffNote, in.WalkIn, in.Force, in.BrandID, in.Member = "", false, false, 0, MemberInput{}
}

// EstimateBooking is what a guest's booking would cost, on the store's page.
func (a *App) EstimateBooking(ctx context.Context, slug, phone string, in BookingInput) (*BookingEstimate, error) {
	in.guest()
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	if !b.SellsServices() {
		return nil, ErrNotFound
	}
	home, err := homeOf(ctx, a.DB, b, phone, &in, true)
	if err != nil {
		return nil, err
	}
	if err := checkCustomerTime(b, in.Start, home != nil); err != nil {
		return nil, err
	}
	bk, lines, _, err := prepareBooking(ctx, a.DB, b, &in, true, 0)
	if err != nil {
		return nil, err
	}
	p, err := estimate(ctx, a.DB, b, br.ID, phone, in.Start, lines, home)
	if err != nil {
		return nil, err
	}
	e := estimateOut(bk, lines, p, in.Start)
	e.Home = home.at()
	if home != nil {
		e.Trip = b.booking().HomeTrip
	}
	e.Status = SvcBooked
	if names, err := expiredCards(ctx, a.DB, b, phone, in.Start, in.Lines); err != nil {
		return nil, err
	} else if len(names) > 0 {
		e.Warnings = append(e.Warnings, BookingWarning{Code: "expired_card", Names: names, Block: b.booking().ExpiredCard == "block"})
	}
	if phone != "" {
		if pending, err := mustConfirm(ctx, a.DB, b, phone); err != nil {
			return nil, err
		} else if pending {
			e.Status = SvcPending
		}
	} else if b.booking().Confirm {
		e.Status = SvcPending
	}
	return e, nil
}

// StaffEstimate is what a booking staff are making would cost.
func (a *App) StaffEstimate(ctx context.Context, branchID int64, in BookingInput) (*BookingEstimate, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if in.WalkIn {
		// someone here now is served here
		in.Start, in.Where = time.Now().Truncate(time.Minute), ""
	}
	brand, err := orderBrand(ctx, a.DB, b.ID, in.BrandID)
	if err != nil {
		return nil, err
	}
	home, err := homeOf(ctx, a.DB, b, in.Member.Phone, &in, false)
	if err != nil {
		return nil, err
	}
	bk, lines, _, err := prepareBooking(ctx, a.DB, b, &in, false, 0)
	if err != nil {
		return nil, err
	}
	p, err := estimate(ctx, a.DB, b, brand.ID, in.Member.Phone, in.Start, lines, home)
	if err != nil {
		return nil, err
	}
	e := estimateOut(bk, lines, p, in.Start)
	e.Home = home.at()
	if home != nil {
		e.Trip = b.booking().HomeTrip
	}
	e.Status = SvcBooked
	if in.WalkIn {
		e.Status = SvcArrived
	}
	return e, nil
}

// mustConfirm says a guest's online booking waits for the store: the store
// confirms every booking, or the guest missed too many lately (§7.5).
func mustConfirm(ctx context.Context, q Querier, b *Branch, phone string) (bool, error) {
	if b.booking().Confirm {
		return true, nil
	}
	return missesOften(ctx, q, b, phone)
}

// missesOften is whether the guest missed as many bookings lately as the
// store lets go before it confirms theirs (NoShows in 90 days, since the
// store last trusted them).
func missesOften(ctx context.Context, q Querier, b *Branch, phone string) (bool, error) {
	set := b.booking()
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM orders WHERE branch_id=$1 AND customer_phone=$2 AND kind='service'
		AND service_status='no_show' AND no_show_at > now() - interval '90 days'
		AND no_show_at > COALESCE((SELECT m.trusted_at FROM booking_trust m WHERE m.branch_id=$1 AND m.phone=$2), '-infinity')`,
		b.ID, phone).Scan(&n)
	return n >= set.NoShows, err
}

// feeItem is the store's hidden item that room fees are lines of (G5).
func feeItem(ctx context.Context, tx pgx.Tx, branchID int64) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM menu_items WHERE branch_id=$1 AND kind='fee' ORDER BY id LIMIT 1`, branchID).Scan(&id)
	if err == nil || !isNoRows(err) {
		return id, err
	}
	var cat int64
	if err := tx.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, name_en, sort, archived)
		VALUES ($1, '房费', 'Room fees', 9999, true) RETURNING id`, branchID).Scan(&cat); err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, price, published, archived, kind,
		needs_prep, delivery_available, pickup_available, dine_in_available, staff_need)
		VALUES ($1, $2, '房费', 'Room fee', 0, false, true, 'fee', false, false, false, false, 0) RETURNING id`, branchID, cat).Scan(&id)
	return id, err
}

// insertSvcLines writes lines into an order's batch, with what they take
// (service_busy). It says SLOT_TAKEN when someone took the time meanwhile.
func insertSvcLines(ctx context.Context, tx pgx.Tx, b *Branch, orderID, batchID int64, lines []svcLine, forced, booked bool, actor Actor) ([]int64, error) {
	ids := make([]int64, len(lines))
	byPlan := map[*planLine]int64{}
	var fee int64
	for i, l := range lines {
		if l.timed {
			continue // planSeg writes it with its stretch
		}
		itemID := l.ItemID
		if l.kind == ItemFee {
			if fee == 0 {
				var err error
				if fee, err = feeItem(ctx, tx, b.ID); err != nil {
					return nil, err
				}
			}
			itemID = fee
		}
		opts, _ := json.Marshal(l.Options)
		p := l.plan
		var staffID, staff2 *int64
		chosen := false
		var starts, waitFrom, waitTo, ends, tidy *time.Time
		var status *string
		var bookedUnit *int64
		if booked {
			u := l.UnitPrice
			bookedUnit = &u
		}
		guest, guestName := 1, ""
		if p != nil {
			guest, guestName = p.in.Guest, p.in.GuestName
		}
		if l.kind == ItemService {
			if len(p.staff) > 0 {
				staffID, chosen = &p.staff[0], p.chosen[0]
			}
			if len(p.staff) > 1 {
				staff2 = &p.staff[1] // the second of two (review 5b80f72 B14-11)
			}
			starts, ends, tidy = &p.start, &p.end, &p.tidy
			if !p.waitFrom.IsZero() {
				waitFrom, waitTo = &p.waitFrom, &p.waitTo
			}
			w := LineWaiting
			status = &w
		}
		if err := tx.QueryRow(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name, name_en,
			unit_price, qty, line_total, options, note, needs_prep, prep_status, name_customer, note_tags, line_kind,
			staff_id, staff_chosen, level_id, guest_no, guest_name, resource_id, resource_kind_id, starts_at, wait_from,
			wait_to, ends_at, tidy_to, svc_status, booked_unit, sold_by, staff2_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,false,'ready',$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30)
			RETURNING id`, orderID, b.ID, batchID, itemID, l.Name, l.NameEn, l.UnitPrice, l.Qty, l.LineTotal, opts, l.Note,
			l.NameTr, noteTagsJSON(l.NoteTags), l.kind, staffID, chosen, l.levelID, guest, guestName, l.resID, l.resKindID,
			starts, waitFrom, waitTo, ends, tidy, status, bookedUnit, soldBy(l, actor), staff2).Scan(&ids[i]); err != nil {
			return nil, wrap("insert service line", err)
		}
		if l.kind == ItemService {
			byPlan[p] = ids[i]
		}
	}
	for _, l := range lines {
		if l.kind != ItemService {
			continue
		}
		if err := insertBusy(ctx, tx, b.ID, byPlan[l.plan], l.plan.busy, forced); err != nil {
			return nil, err
		}
		// a table is timed once, whoever came together: the guest whose line holds
		// it has the stretch, for as long as the last of them stays; the others'
		// lines only say they are at it (G6; review 5b80f72 B14-1)
		if p := l.plan; p.item.Service.BookShape == ShapeTimed && p.sharedWith < 0 {
			to := p.end
			for _, o := range lines {
				if q := o.plan; o.kind == ItemService && q != p && q.sharedWith >= 0 && q.res != nil && p.res != nil && q.res.ID == p.res.ID {
					to = laterOf(to, q.end)
				}
			}
			if err := planSeg(ctx, tx, b, orderID, byPlan[p], batchID, p.kind, p.res, p.start, to); err != nil {
				return nil, err
			}
		}
	}
	return ids, nil
}

// soldBy is who sold a goods line in a service order (commission, batch 3).
func soldBy(l svcLine, actor Actor) *int64 {
	if l.kind == ItemGoods && actor.Type == "staff" && actor.ID != 0 {
		return &actor.ID
	}
	return nil
}

// insertBusy writes what a line takes.
func insertBusy(ctx context.Context, tx pgx.Tx, branchID, lineID int64, spans []busySpan, forced bool) error {
	for _, s := range spans {
		var staff, res *int64
		if s.staff != 0 {
			staff = &s.staff
		}
		if s.res != 0 {
			res = &s.res
		}
		_, err := tx.Exec(ctx, `INSERT INTO service_busy (branch_id, order_item_id, staff_id, resource_id, during, kind, forced)
			VALUES ($1,$2,$3,$4,tstzrange($5,$6),$7,$8)`, branchID, lineID, staff, res, s.from, s.to, s.kind, forced)
		if isBusyClash(err) {
			return errSlotTaken
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// keepBusy gives each placed line the spans it takes: the people's, and
// the room's on the line that holds it.
func keepBusy(plan []*planLine) {
	for _, p := range plan {
		p.busy = nil
		for _, id := range p.staff {
			for _, seg := range p.segments() {
				p.busy = append(p.busy, busySpan{staff: id, from: seg[0], to: seg[1], kind: "do"})
			}
			if p.tidy.After(p.end) {
				p.busy = append(p.busy, busySpan{staff: id, from: p.end, to: p.tidy, kind: "tidy"})
			}
			for _, w := range p.trips() {
				p.busy = append(p.busy, busySpan{staff: id, from: w[0], to: w[1], kind: "trip"})
			}
		}
	}
	// rooms: the line holding a room takes it for the stay of every guest in it
	for i, p := range plan {
		if p.res == nil || p.sharedWith >= 0 {
			continue
		}
		to := p.end
		for _, q := range plan {
			if q.sharedWith == i {
				to = laterOf(to, q.end)
			}
		}
		p.busy = append(p.busy, busySpan{res: p.res.ID, from: p.start, to: to, kind: "stay"})
		if p.kind.TidyMin > 0 {
			p.busy = append(p.busy, busySpan{res: p.res.ID, from: to, to: to.Add(time.Duration(p.kind.TidyMin) * time.Minute), kind: "tidy"})
		}
	}
}

// svcPolicy is how a service order's promotion is decided once the guest is
// at the store (K6): the one it has, on its own terms, or a better one of
// the service's day.
func svcPolicy(m *orderMoney) promoPolicy {
	return promoPolicy{at: m.Opened, current: true, pick: true}
}

// repriceService prices a service order again by pol and saves it.
func repriceService(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64, pol func(*orderMoney) promoPolicy, dropPromo bool) (Totals, error) {
	m, err := loadMoney(ctx, tx, orderID)
	if err != nil {
		return Totals{}, err
	}
	if dropPromo {
		m.Promo, m.PromoAmount = nil, 0
	}
	p, _, err := m.reprice(ctx, tx, b, nil, pol(m))
	if err != nil {
		return Totals{}, err
	}
	return p.Totals, saveMoney(ctx, tx, b, orderID, p, true)
}

// bookPolicy is the estimate's: the best service promotion of the day the
// service is.
func bookPolicy(m *orderMoney) promoPolicy { return promoPolicy{at: m.Opened, pick: true} }

// storeMovePolicy keeps what the guest had when the store moved them, or a
// better one of the new day (K6).
func storeMovePolicy(m *orderMoney) promoPolicy {
	return promoPolicy{at: m.Opened, current: true, pick: true}
}

// BookedOrder is a booking just made. The guest gets its order number;
// our running number (OrderID) goes to the store's staff only
// (ForCustomer, docs/ORDER_NO_DESIGN.md §5.2).
type BookedOrder struct {
	OrderID     int64  `json:"order_id,omitempty"`
	OrderNo     string `json:"order_no"`
	PublicNo    string `json:"public_no"`
	AccessToken string `json:"access_token"`
	Status      string `json:"status"`
}

// ForCustomer leaves our running number of the order out.
func (b *BookedOrder) ForCustomer() *BookedOrder {
	if b != nil {
		b.OrderID = 0
	}
	return b
}

type bookedRecord struct {
	OrderID int64 `json:"order_id"`
}

var errTooManyBookings = Err(http.StatusConflict, "TOO_MANY_BOOKINGS", "you have as many bookings ahead at this store as it takes")

// bookingScope is what a guest's own bookings at a store lock, one at a time,
// so the limits on them hold: times and class seats alike (R8).
func bookingScope(branchID int64, phone string) string {
	return fmt.Sprintf("book:%d:%s", branchID, phone)
}

// bookingsAheadOK refuses a guest holding as many bookings ahead as the store
// takes (MaxFuture): times, class seats and places on a class's waitlist.
func bookingsAheadOK(ctx context.Context, q Querier, b *Branch, phone string) error {
	var ahead int
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM orders WHERE branch_id=$1 AND customer_phone=$2 AND kind='service'
			AND service_status IN ('pending', 'booked') AND starts_at > now())
		+ (SELECT count(*) FROM class_seats x JOIN class_sessions c ON c.id = x.session_id
			WHERE x.branch_id=$1 AND x.phone=$2 AND x.status='waitlist' AND c.starts_at > now())`, b.ID, phone).Scan(&ahead); err != nil {
		return err
	}
	if ahead >= b.booking().MaxFuture {
		return errTooManyBookings
	}
	return nil
}

// customerAheadOK refuses a phone holding more than customerAheadMinutes of
// services ahead at a store, waiting to be confirmed or booked
// (docs/SECURITY_REVIEW_NEW_MODULES.md R4).
func customerAheadOK(ctx context.Context, q Querier, branchID int64, phone string) error {
	var minutes float64
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(EXTRACT(EPOCH FROM (i.ends_at - i.starts_at))) / 60, 0)
		FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE o.branch_id=$1 AND o.customer_phone=$2 AND o.kind='service' AND o.service_status IN ('pending', 'booked')
			AND i.line_kind='service' AND i.prep_status <> 'cancelled' AND i.ends_at > now()`, branchID, phone).Scan(&minutes); err != nil {
		return err
	}
	if minutes > customerAheadMinutes {
		return errTooManyBookings
	}
	return nil
}

// Book makes a guest's booking (§5.1): a service order, S-1532. phone comes
// from the signed-in customer. A retry with the same key returns the same
// order.
func (a *App) Book(ctx context.Context, slug, phone, idemKey string, in BookingInput) (*BookedOrder, error) {
	in.guest()
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	in.CustomerName, in.Note = strings.TrimSpace(in.CustomerName), strings.TrimSpace(in.Note)
	if in.CustomerName == "" || len([]rune(in.CustomerName)) > 80 || len([]rune(in.Note)) > 300 {
		return nil, ErrValidation("enter a name of up to 80 characters, and a note of up to 300")
	}
	var out BookedOrder
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := branchBySlug(ctx, tx, slug)
		if err != nil {
			return err
		}
		if !b.SellsServices() {
			return ErrNotFound
		}
		scope := bookingScope(b.ID, phone)
		var rec bookedRecord
		replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &rec)
		if err != nil {
			return err
		}
		if replayed {
			return a.bookedOut(ctx, tx, rec.OrderID, &out)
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
		home, err := whereHome(in.Where)
		if err != nil {
			return err
		}
		if err := checkCustomerTime(b, in.Start, home); err != nil {
			return err
		}
		// one booking at a time per guest at this store, so the limit holds
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, scope); err != nil {
			return err
		}
		if err := bookingsAheadOK(ctx, tx, b, phone); err != nil {
			return err
		}
		status := SvcBooked
		if pending, err := mustConfirm(ctx, tx, b, phone); err != nil {
			return err
		} else if pending {
			status = SvcPending
		}
		typ := TypeMall
		if in.OwnSite {
			typ = TypeWeb
		}
		id, err := a.book(ctx, tx, b, br, &in, phone, typ, status, nil, Actor{Type: "customer"})
		if err != nil {
			return err
		}
		// the hours of service one phone holds ahead, this booking with
		// them: waiting to be confirmed holds people and rooms too (R4)
		if err := customerAheadOK(ctx, tx, b.ID, phone); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, idemKey, bookedRecord{OrderID: id}); err != nil {
			return err
		}
		return a.bookedOut(ctx, tx, id, &out)
	})
	if err != nil {
		return nil, wrap("book", err)
	}
	return &out, nil
}

func (a *App) bookedOut(ctx context.Context, q Querier, orderID int64, out *BookedOrder) error {
	var nonce []byte
	if err := q.QueryRow(ctx, `SELECT order_no, public_no, token_nonce, service_status FROM orders WHERE id=$1`, orderID).
		Scan(&out.OrderNo, &out.PublicNo, &nonce, &out.Status); err != nil {
		return err
	}
	out.OrderID, out.AccessToken = orderID, a.orderToken(nonce)
	return nil
}

// StaffBook makes a booking for a guest who asked by message or phone, or
// opens one for a guest who just came in (WalkIn): no rules for guests
// apply, and with Force it goes in even where it clashes (§8.2).
func (a *App) StaffBook(ctx context.Context, branchID int64, idemKey string, in BookingInput, actor Actor) (*BookedOrder, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	in.Note, in.StaffNote = strings.TrimSpace(in.Note), strings.TrimSpace(in.StaffNote)
	if len([]rune(in.Note)) > 300 || len([]rune(in.StaffNote)) > 300 {
		return nil, ErrValidation("text too long")
	}
	// someone here now may stay a name only; a booking needs a way to reach them
	anon := in.WalkIn && strings.TrimSpace(in.Member.Phone) == ""
	if !anon {
		if err := a.cleanMember(ctx, a.DB, branchID, &in.Member, false); err != nil {
			return nil, err
		}
	}
	var out BookedOrder
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return a.staffBookTx(ctx, tx, branchID, idemKey, &in, anon, actor, &out)
	})
	if err != nil {
		return nil, wrap("staff book", err)
	}
	return &out, nil
}

// staffBookTx is StaffBook inside a transaction.
func (a *App) staffBookTx(ctx context.Context, tx pgx.Tx, branchID int64, idemKey string, inp *BookingInput, anon bool,
	actor Actor, out *BookedOrder) error {
	in := *inp
	b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
	if err != nil {
		return err
	}
	if b.Suspended {
		return errStoreClosed
	}
	// no new booking while the merchant can only look for its fees (FW13)
	if err := feeLockedStore(ctx, tx, b); err != nil {
		return err
	}
	scope := fmt.Sprintf("staff-book:%d", b.ID)
	var rec bookedRecord
	replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &rec)
	if err != nil {
		return err
	}
	if replayed {
		return a.bookedOut(ctx, tx, rec.OrderID, out)
	}
	brand, err := orderBrand(ctx, tx, b.ID, in.BrandID)
	if err != nil {
		return err
	}
	if in.WalkIn {
		in.Start = time.Now().Truncate(time.Minute)
	}
	var member *Member
	phone := ""
	if !anon {
		if member, err = upsertMember(ctx, tx, b.ID, brand.ID, actor.ID, in.Member); err != nil {
			return err
		}
		phone = member.Phone
		if in.CustomerName == "" {
			in.CustomerName = member.Name
		}
	}
	typ, status := TypeStaff, SvcBooked
	if in.WalkIn {
		typ, status = TypeWalkIn, SvcArrived
	}
	id, err := a.book(ctx, tx, b, brand, &in, phone, typ, status, member, actor)
	if err != nil {
		return err
	}
	if err := idemSave(ctx, tx, scope, idemKey, bookedRecord{OrderID: id}); err != nil {
		return err
	}
	return a.bookedOut(ctx, tx, id, out)
}

// book writes a service order: the order, its lines (the quote), what they
// take, and its estimate.
func (a *App) book(ctx context.Context, tx pgx.Tx, b *Branch, br *Brand, in *BookingInput, phone, typ, status string,
	member *Member, actor Actor) (int64, error) {
	customer := actor.Type == "customer"
	if in.WalkIn {
		in.Where, in.AddressID = "", nil // someone here now is at the store
	}
	home, err := homeOf(ctx, tx, b, phone, in, customer)
	if err != nil {
		return 0, err
	}
	var bk *bookBook
	var lines []svcLine
	if in.class != nil {
		bk, lines, err = classLines(ctx, tx, b, in, customer)
	} else {
		bk, lines, _, err = prepareBooking(ctx, tx, b, in, customer, 0)
	}
	if err != nil {
		return 0, err
	}
	est, err := estimate(ctx, tx, b, br.ID, phone, in.Start, lines, home)
	if err != nil {
		return 0, err
	}
	if in.ExpectedTotal != nil && *in.ExpectedTotal != est.Totals.Total {
		return 0, ErrD(http.StatusConflict, "QUOTE_CHANGED", "prices changed, please confirm the new amount",
			map[string]any{"totals": est.Totals})
	}
	mode := "booking"
	if !customer {
		mode = "manual"
	}
	orderTags, err := pickOrderNotes(ctx, tx, b, mode, in.Lang, in.NoteTagIDs)
	if err != nil {
		return 0, err
	}
	seq, err := counter(ctx, tx, b.ID, "service", "2000-01-01")
	if err != nil {
		return 0, err
	}
	publicNo := fmt.Sprintf("S-%d", seq)
	nonce := randomBytes(16)
	fees := svcFees(b)
	ends := in.Start
	var plan []*planLine
	for _, l := range lines {
		if l.kind == ItemService {
			ends = laterOf(ends, l.plan.end)
			plan = append(plan, l.plan)
		}
	}
	if in.class == nil {
		keepBusy(plan)
	}
	channel := "web"
	var placedBy, memberID *int64
	source := ""
	if !customer {
		channel = "staff"
		if actor.ID != 0 {
			placedBy = &actor.ID
		}
	}
	if member != nil {
		memberID, source = &member.ID, member.Source
		if in.WalkIn {
			source = "walk_in"
		}
	}
	var checkedIn *time.Time
	if status == SvcArrived {
		now := time.Now()
		checkedIn = &now
	}
	var orderID int64
	if err := tx.QueryRow(ctx, `INSERT INTO orders (merchant_id, branch_id, public_no, access_token_hash, token_nonce,
		channel, service_type, kind, customer_name, customer_phone, note, currency, subtotal, packaging_fee, delivery_fee,
		service_charge, tax_amount, tax_inclusive, tax_rate_bp, total, payment_method, acceptance_status, accepted_at,
		accept_deadline, service_charge_bp, brand_id, customer_lang, service_status, starts_at, ends_at, guests,
		checked_in_at, member_id, order_source, placed_by, staff_note, dest_lat, dest_lng)
		VALUES ($1,$2,$3,$4,$5,$6,$25,'service',$7,$8,$9,$10,0,0,$26,0,0,$11,$12,0,'pay_at_counter','accepted',now(),
			now(),$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$27,$28) RETURNING id`,
		b.MerchantID, b.ID, publicNo, hashToken(a.orderToken(nonce)), nonce, channel,
		in.CustomerName, phone, in.Note, b.Currency, fees.TaxInclusive, fees.TaxRateBP, fees.ServiceChargeBP, br.ID,
		langOrEmpty(in.Lang), status, in.Start, ends, guestsOf(in.Lines), checkedIn, memberID, source, placedBy,
		in.StaffNote, home.serviceType(), home.fee(), home.lat(), home.lng()).Scan(&orderID); err != nil {
		return 0, wrap("insert service order", err)
	}
	if err := saveHome(ctx, tx, orderID, home); err != nil {
		return 0, err
	}
	if in.class != nil {
		if _, err := tx.Exec(ctx, `UPDATE orders SET class_session_id=$2 WHERE id=$1`, orderID, in.class.ID); err != nil {
			return 0, err
		}
	}
	day := in.Start.In(b.location()).Format("2006-01-02")
	if err := stampOrder(ctx, tx, orderID, orderNo{Type: typ, BizDate: day}, ""); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders o SET customer_id = c.id FROM customers c WHERE o.id=$1 AND c.phone=$2`,
		orderID, phone); err != nil {
		return 0, err
	}
	if err := addOrderNoteTags(ctx, tx, orderID, orderTags); err != nil {
		return 0, err
	}
	if customer {
		if from := cameFrom(in.CameFrom); from != "" {
			ai := ""
			if from == "ai" {
				ai = cameAI(in.CameAI)
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET came_from=$2, came_ai=$3 WHERE id=$1`, orderID, from, ai); err != nil {
				return 0, err
			}
		}
	}
	var batchID int64
	src := "web"
	if !customer {
		src = "staff"
	}
	if err := tx.QueryRow(ctx, `INSERT INTO order_batches (order_id, seq, source, placed_by) VALUES ($1, 1, $2, $3) RETURNING id`,
		orderID, src, placedBy).Scan(&batchID); err != nil {
		return 0, err
	}
	// the lines booked ahead keep their quote (K5); a guest here now pays today's price
	ids, err := insertSvcLines(ctx, tx, b, orderID, batchID, lines, bk.force, !in.WalkIn, actor)
	if err != nil {
		return 0, err
	}
	if err := linkBookingCards(ctx, tx, b, orderID, phone, in.Start, lines, ids); err != nil {
		return 0, err
	}
	// a walk-in's table starts its time now (开台)
	if status == SvcArrived {
		if err := startTimed(ctx, tx, b, orderID, actor); err != nil {
			return 0, err
		}
	}
	if in.Minors && !b.booking().MinorsParent {
		in.Minors = false
	}
	if in.Minors {
		if _, err := tx.Exec(ctx, `UPDATE orders SET svc_minors=true WHERE id=$1`, orderID); err != nil {
			return 0, err
		}
	}
	if err := moneyEvent(ctx, tx, "booked", 0, actor); err != nil {
		return 0, err
	}
	t, err := repriceService(ctx, tx, b, orderID, bookPolicy, false)
	if err != nil {
		return 0, err
	}
	if err := audit(ctx, tx, b.ID, orderID, actor, "service.booked", map[string]any{"start": in.Start, "status": status,
		"type": typ, "lines": len(lines), "estimate": t.Total, "forced": bk.force}); err != nil {
		return 0, err
	}
	if err := a.remindLater(ctx, tx, b, orderID, in.Start); err != nil {
		return 0, err
	}
	if !in.WalkIn {
		event := "svc_" + status
		if in.class != nil && in.class.promoted {
			event = "svc_class_in" // off the waitlist (§5.11)
		}
		if err := a.notifyCustomer(ctx, tx, orderID, event); err != nil {
			return 0, err
		}
		if err := a.pushLineStaff(ctx, tx, orderID, "booked", nil); err != nil {
			return 0, err
		}
	}
	return orderID, notify(ctx, tx, Event{BranchID: b.ID, OrderID: orderID})
}
