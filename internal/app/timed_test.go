package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Tables charged by the time (docs/SERVICE_DESIGN.md §5.10, rule G6,
// PRICING_CHECK.md S51): opened, paused, moved, stopped and paid, every
// money step checked.

// venueShop is the sample billiard hall: tables 90.00 a 30-minute block,
// 120.00 at peak, 5 minutes of grace; drinks 60.00. The peak hours are set
// around now, so that a table opened 104 minutes ago crosses into them 40
// minutes after it opened, as in G-S3 (17:20 opened, 18:00 peak, 19:04 bill).
type venueShop struct {
	*svcShop
	kind   int64
	drinks int64
}

// clock is "HH:MM" of t in loc.
func clock(t time.Time, loc *time.Location) string { return t.In(loc).Format("15:04") }

// endClock is clock for where peak hours end: midnight is "24:00", because a
// stretch cannot end at "00:00" (a run of these tests at 22:04 in the store's
// time zone gave peak hours 21:08–00:00 and was turned down).
func endClock(t time.Time, loc *time.Location) string {
	if c := clock(t, loc); c != "00:00" {
		return c
	}
	return "24:00"
}

// tablePlan is the hall's plan with peak hours from peakFrom for 3 hours,
// every day.
func (s *venueShop) tablePlan(peakFrom time.Time) *app.TimedPlan {
	return &app.TimedPlan{BlockMin: 30, Price: 9000, PeakPrice: 12000, GraceMin: 5, MinBlocks: 1,
		Peaks: []app.PeakSpan{{Days: []int{0, 1, 2, 3, 4, 5, 6}, From: clock(peakFrom, s.loc), To: endClock(peakFrom.Add(3*time.Hour), s.loc)}}}
}

// setPlan changes the kind of table's plan (tables opened after see it).
func (s *venueShop) setPlan(t *testing.T, p *app.TimedPlan) {
	t.Helper()
	ctx := context.Background()
	kinds, err := testApp.ResourceKinds(ctx, s.branchID)
	noErr(t, err)
	for _, k := range kinds {
		if k.ID == s.kind {
			k.Timed = p
			_, err := testApp.SaveResourceKind(ctx, s.branchID, k.ID, *k, s.staff0())
			noErr(t, err)
		}
	}
}

func newVenueShop(t *testing.T, peakFrom time.Time) *venueShop {
	t.Helper()
	s := &venueShop{svcShop: newSvcShop(t)}
	ctx := context.Background()
	in := app.ResourceKind{Name: "台球桌", Capacity: 6, TidyMin: 0}
	for _, n := range []string{"台球1", "台球2", "台球3"} {
		in.Resources = append(in.Resources, app.Resource{Name: n, Online: true, Active: true})
	}
	in.Timed = s.tablePlan(peakFrom)
	id, err := testApp.SaveResourceKind(ctx, s.branchID, 0, in, s.staff0())
	noErr(t, err)
	s.kind = id
	kinds, err := testApp.ResourceKinds(ctx, s.branchID)
	noErr(t, err)
	for _, k := range kinds {
		for _, r := range k.Resources {
			s.rooms[r.Name] = r.ID
		}
	}
	s.drinks = s.service(t, 0, app.ItemInput{Name: "饮料", Price: 6000})
	return s
}

// minuteNow is now to the minute. In the last 15 seconds of a minute it
// first waits for the next one: the tests count whole minutes from it, and
// the clock must not roll over into another minute halfway through a test
// (a table opened "104 minutes ago" read as 105 on a slow CI run).
func minuteNow() time.Time {
	now := time.Now()
	if in := now.Sub(now.Truncate(time.Minute)); in > 45*time.Second {
		time.Sleep(time.Minute - in)
	}
	return time.Now().Truncate(time.Minute)
}

// open opens a table for someone who walked in.
func (s *venueShop) open(t *testing.T, table string) *app.Order {
	t.Helper()
	out, err := testApp.OpenVenueTable(context.Background(), s.branchID, uniq("open"), app.OpenVenueInput{ResourceID: s.rooms[table],
		Guests: 2}, s.staff0())
	noErr(t, err)
	return s.order(t, out.OrderID)
}

// backdate makes an order's running stretch have started at from.
func backdate(t *testing.T, orderID int64, from time.Time) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE timed_sessions SET starts_at=$2 WHERE order_id=$1 AND state='running'`,
		orderID, from)
	noErr(t, err)
}

func (s *venueShop) timed(t *testing.T, o *app.Order, action string, table string) error {
	t.Helper()
	o = s.order(t, o.ID)
	in := app.TimedInput{Action: action, ExpectedVersion: o.Version}
	if table != "" {
		in.ResourceID = s.rooms[table]
	}
	return testApp.TimedAction(context.Background(), o.ID, in, s.staff0())
}

// tableLines are the order's lines of blocks, "name×qty@unit".
func tableLines(o *app.Order) []string {
	out := []string{}
	for _, it := range o.Items {
		if it.Svc != nil && it.Svc.TimedID != nil {
			out = append(out, fmt.Sprintf("%s×%d@%d", it.Name, it.Qty, it.UnitPrice))
		}
	}
	return out
}

func eqStrings(a, b []string) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

// What guests are told an hour costs (docs/SERVICE_STORE_STYLE_DESIGN.md
// FD23) is what a table opened now is charged by: three tables, 90.00 a
// half hour, 120.00 in the peak from 40 minutes after opening; 104 minutes
// are 2 of each.
func TestVenuePrices(t *testing.T) {
	now := minuteNow()
	opened := now.Add(-104 * time.Minute)
	s := newVenueShop(t, opened.Add(40*time.Minute))
	ctx := context.Background()
	info := func() *app.StoreBooking {
		t.Helper()
		b, err := testApp.StoreBookingInfo(ctx, s.slug, "zh")
		noErr(t, err)
		return b
	}
	b := info()
	if len(b.Venues) != 1 || b.Venues[0].ID != s.kind || b.Venues[0].Name != "台球桌" || b.Venues[0].Count != 3 || b.Venues[0].Free != 3 {
		t.Fatalf("venues %+v", b.Venues)
	}
	p := b.Venues[0].Plan
	if p.BlockMin != 30 || p.Price != 9000 || p.PeakPrice != 12000 || p.MinBlocks != 1 || p.GraceMin != 5 || len(p.Peaks) != 1 {
		t.Fatalf("the plan told %+v", p)
	}
	o := s.open(t, "台球1")
	if v := info().Venues[0]; v.Count != 3 || v.Free != 2 {
		t.Fatalf("with one table open %+v", v)
	}
	backdate(t, o.ID, opened)
	noErr(t, s.timed(t, o, "stop", ""))
	checked(t, "told and charged", o.ID)
	want := []string{fmt.Sprintf("台费（平时 30 分钟）×2@%d", p.Price), fmt.Sprintf("台费（高峰 30 分钟）×2@%d", p.PeakPrice)}
	if got := tableLines(s.order(t, o.ID)); !eqStrings(got, want) {
		t.Fatalf("charged %v, told %v", got, want)
	}
	// a changed price is told at once; a table taken away is not counted
	s.setPlan(t, &app.TimedPlan{BlockMin: 60, Price: 20000, MinBlocks: 2})
	_, err := testApp.DB.Exec(ctx, `UPDATE resources SET active=false WHERE id=$1`, s.rooms["台球3"])
	noErr(t, err)
	if v := info().Venues; len(v) != 1 || v[0].Count != 2 || v[0].Plan.Price != 20000 || v[0].Plan.BlockMin != 60 || v[0].Plan.MinBlocks != 2 {
		t.Fatalf("after the change %+v", v)
	}
}

// S51 G-S3: a table opened 104 minutes ago, the peak from 40 minutes after
// it opened, two drinks: 2 × 90.00 + 2 × 120.00 + 2 × 60.00 = 540.00, tax
// 57.86 (19.29 / 25.71 / 12.86).
func TestPricingSampleS51_BilliardTable(t *testing.T) {
	now := minuteNow()
	start := now.Add(-104 * time.Minute)
	s := newVenueShop(t, start.Add(40*time.Minute))
	ctx := context.Background()
	o := s.open(t, "台球3")
	checked(t, "G-S3 opened", o.ID)
	if o.Service.Status != app.SvcInService || o.Totals.Total != 0 || len(tableLines(o)) != 0 {
		t.Fatalf("G-S3 opened: %s, totals %+v, lines %v", o.Service.Status, o.Totals, tableLines(o))
	}
	// the hall's other guests cannot have this table now
	_, err := testApp.OpenVenueTable(ctx, s.branchID, uniq("open"), app.OpenVenueInput{ResourceID: s.rooms["台球3"]}, s.staff0())
	wantCode(t, err, "TABLE_BUSY")
	noErr(t, testApp.AddToService(ctx, o.ID, app.ServiceAddInput{Goods: []app.QuoteLineInput{{ItemID: s.drinks, Qty: 2}},
		ExpectedVersion: s.order(t, o.ID).Version}, s.staff0()))
	checked(t, "G-S3 two drinks", o.ID)
	backdate(t, o.ID, start)
	// the tables page bills it as if it stopped now
	board, err := testApp.VenueBoardOf(ctx, s.branchID)
	noErr(t, err)
	var table *app.VenueTable
	for i := range board.Kinds[0].Tables {
		if board.Kinds[0].Tables[i].ID == s.rooms["台球3"] {
			table = &board.Kinds[0].Tables[i]
		}
	}
	if table == nil || table.State != "running" || table.Order == nil || table.Order.Minutes != 104 || len(table.Order.Blocks) != 4 ||
		table.Order.Blocks[1].Peak || !table.Order.Blocks[2].Peak || table.Order.Totals.Total != 54000 || table.Order.Goods != 1 {
		t.Fatalf("G-S3 board: %+v", table)
	}
	// no bill while the clock runs
	o = s.order(t, o.ID)
	total := o.Totals.Total
	err = testApp.PayService(ctx, o.ID, app.ServicePayInput{CloseInput: app.CloseInput{ExpectedManifest: o.ManifestVersion,
		AmountReceived: total, PayType: "cash", ExpectedTotal: &total}}, s.staff0())
	wantCode(t, err, "TIMER_RUNNING")
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "G-S3 stopped", o.ID)
	want := []string{"台费（平时 30 分钟）×2@9000", "台费（高峰 30 分钟）×2@12000"}
	if !eqStrings(tableLines(o), want) || o.Service.Status != app.SvcToPay {
		t.Fatalf("G-S3 lines %v, status %s", tableLines(o), o.Service.Status)
	}
	var plain, peak, drink *app.OrderItem
	for i := range o.Items {
		it := &o.Items[i]
		switch {
		case it.ItemID == s.drinks:
			drink = it
		case it.Svc != nil && it.Svc.TimedID != nil && it.UnitPrice == 9000:
			plain = it
		case it.Svc != nil && it.Svc.TimedID != nil:
			peak = it
		}
	}
	if o.Totals.Subtotal != 54000 || o.Totals.Total != 54000 || o.Totals.TaxAmount != 5786 ||
		plain.TaxShare != 1929 || peak.TaxShare != 2571 || drink.TaxShare != 1286 || *plain.Svc.ResourceID != s.rooms["台球3"] {
		t.Fatalf("G-S3 totals %+v, tax %d / %d / %d", o.Totals, plain.TaxShare, peak.TaxShare, drink.TaxShare)
	}
	o = s.pay(t, o)
	checked(t, "G-S3 paid", o.ID)
	// the table is free again
	o2 := s.open(t, "台球3")
	checked(t, "the table again", o2.ID)
}

// S51 G-S3 (b): the same table billed 94 minutes after it opened: the last
// block's 4 minutes are within the grace: 2 × 90.00 + 1 × 120.00 + drinks
// 120.00 = 420.00, tax 45.00 (19.28 / 12.86 / 12.86).
func TestPricingSampleS51_WithinGrace(t *testing.T) {
	now := minuteNow()
	start := now.Add(-94 * time.Minute)
	s := newVenueShop(t, start.Add(40*time.Minute))
	ctx := context.Background()
	o := s.open(t, "台球1")
	noErr(t, testApp.AddToService(ctx, o.ID, app.ServiceAddInput{Goods: []app.QuoteLineInput{{ItemID: s.drinks, Qty: 2}},
		ExpectedVersion: s.order(t, o.ID).Version}, s.staff0()))
	backdate(t, o.ID, start)
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "G-S3 (b) stopped", o.ID)
	if !eqStrings(tableLines(o), []string{"台费（平时 30 分钟）×2@9000", "台费（高峰 30 分钟）×1@12000"}) ||
		o.Totals.Total != 42000 || o.Totals.TaxAmount != 4500 {
		t.Fatalf("G-S3 (b) lines %v totals %+v", tableLines(o), o.Totals)
	}
	for _, it := range o.Items {
		if (it.ItemID == s.drinks && it.TaxShare != 1286) || (it.UnitPrice == 9000 && it.TaxShare != 1928) ||
			(it.UnitPrice == 12000 && it.TaxShare != 1286) {
			t.Fatalf("G-S3 (b) %s tax %d", it.Name, it.TaxShare)
		}
	}
	o = s.pay(t, o)
	checked(t, "G-S3 (b) paid", o.ID)
}

// A pause and a move to another table cut the time into stretches, each
// cut into blocks by itself (G6); a table paused is kept for its guests.
func TestTimedPauseAndSwitch(t *testing.T) {
	now := minuteNow()
	// no peak hours today: everything at 90.00 a block
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	ctx := context.Background()
	o := s.open(t, "台球1")
	backdate(t, o.ID, now.Add(-40*time.Minute))
	// 40 minutes: a block and 10 more minutes, more than the grace → 2 blocks
	noErr(t, s.timed(t, o, "pause", ""))
	o = s.order(t, o.ID)
	checked(t, "paused", o.ID)
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×2@9000"}) || o.Totals.Total != 18000 {
		t.Fatalf("paused: %v %+v", tableLines(o), o.Totals)
	}
	// kept: nobody else can open it, and it cannot be paused twice
	_, err := testApp.OpenVenueTable(ctx, s.branchID, uniq("open"), app.OpenVenueInput{ResourceID: s.rooms["台球1"]}, s.staff0())
	wantCode(t, err, "TABLE_BUSY")
	wantCode(t, s.timed(t, o, "pause", ""), "INVALID_STATE")
	noErr(t, s.timed(t, o, "resume", ""))
	backdate(t, o.ID, now.Add(-20*time.Minute))
	// moved to table 2 after 20 minutes: 1 block on table 1
	other := s.open(t, "台球3")
	wantCode(t, s.timed(t, o, "switch", "台球3"), "TABLE_BUSY")
	noErr(t, s.timed(t, o, "switch", "台球2"))
	o = s.order(t, o.ID)
	checked(t, "moved to table 2", o.ID)
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×2@9000", "台费（30 分钟）×1@9000"}) || o.Totals.Total != 27000 {
		t.Fatalf("moved: %v %+v", tableLines(o), o.Totals)
	}
	for _, it := range o.Items {
		if it.Svc != nil && it.Svc.Shape == "timed" && *it.Svc.ResourceID != s.rooms["台球2"] {
			t.Fatalf("the booking line stays on table 1: %+v", it.Svc)
		}
	}
	// table 1 is free again
	free := s.open(t, "台球1")
	// table 2 for 3 minutes: the grace is the visit's, given once, on its first
	// stretch, so the table moved to has none: one more block (review 5b80f72
	// B14-9; this was "within the grace, nothing more" before)
	backdate(t, o.ID, now.Add(-3*time.Minute))
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "stopped", o.ID)
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×2@9000", "台费（30 分钟）×1@9000", "台费（30 分钟）×1@9000"}) ||
		o.Totals.Total != 36000 || o.Service.Status != app.SvcToPay {
		t.Fatalf("stopped: %v %+v %s", tableLines(o), o.Totals, o.Service.Status)
	}
	o = s.pay(t, o)
	checked(t, "paid", o.ID)
	// opened by mistake: undone within the grace, the order is cancelled
	noErr(t, s.timed(t, other, "undo", ""))
	other = s.order(t, other.ID)
	if other.Service.Status != app.SvcCancelled || other.Totals.Total != 0 {
		t.Fatalf("undone: %s %+v", other.Service.Status, other.Totals)
	}
	// … but not once it has been used beyond the grace
	backdate(t, free.ID, now.Add(-10*time.Minute))
	wantCode(t, s.timed(t, free, "undo", ""), "TABLE_USED")
	noErr(t, s.timed(t, free, "stop", ""))
	free = s.order(t, free.ID)
	checked(t, "used 10 minutes", free.ID)
	if free.Totals.Total != 9000 {
		t.Fatalf("10 minutes: %v %+v", tableLines(free), free.Totals)
	}
}

// A booked table: the estimate is the booked stretch cut into blocks; it
// keeps the booked plan unless today's is no dearer (K5); a late guest's
// time starts at the booking, or on arrival when the store says so.
func TestTimedBooking(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	ctx := context.Background()
	kinds, err := testApp.ResourceKinds(ctx, s.branchID)
	noErr(t, err)
	_ = kinds
	var item int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT i.id FROM menu_items i JOIN menu_item_resource_kinds x ON x.item_id = i.id
		WHERE x.kind_id=$1 AND i.book_shape='timed'`, s.kind).Scan(&item))
	book := func(start time.Time, table string) *app.Order {
		t.Helper()
		_, phone := customer(t)
		out, err := testApp.StaffBook(ctx, s.branchID, uniq("sb"), app.BookingInput{Start: start, Force: true,
			Member: app.MemberInput{Phone: phone, Name: "Ken", Source: "phone"},
			Lines:  []app.ServiceLineInput{{Guest: 1, ItemID: item, ResourceID: s.rooms[table]}}}, s.staff0())
		noErr(t, err)
		return s.order(t, out.OrderID)
	}
	// booked for an hour (the table's service is an hour): 2 blocks, 180.00
	o := book(now.Add(3*time.Hour), "台球2")
	checked(t, "booked", o.ID)
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×2@9000"}) || o.Totals.Total != 18000 {
		t.Fatalf("booked: %v %+v", tableLines(o), o.Totals)
	}
	// dearer now: the booking keeps 90.00
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 10000, GraceMin: 5, MinBlocks: 1})
	// the guest is 20 minutes late: the time starts at the booking (迟到照算)
	_, err = testApp.DB.Exec(ctx, `UPDATE timed_sessions SET starts_at=$2 WHERE order_id=$1`, o.ID, now.Add(-20*time.Minute))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE order_items SET starts_at=$2, ends_at=$3 WHERE order_id=$1 AND line_kind='service'`,
		o.ID, now.Add(-20*time.Minute), now.Add(40*time.Minute))
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE orders SET starts_at=$2 WHERE id=$1`, o.ID, now.Add(-20*time.Minute))
	noErr(t, err)
	// table 2 is in use by someone who walked in: the booking takes table 1
	walk := s.open(t, "台球2")
	wantCode(t, s.timed(t, o, "start", ""), "TABLE_BUSY")
	noErr(t, s.timed(t, o, "start", "台球1"))
	o = s.order(t, o.ID)
	checked(t, "started late on table 1", o.ID)
	if len(tableLines(o)) != 0 || o.Service.Status != app.SvcInService {
		t.Fatalf("started: %v %s", tableLines(o), o.Service.Status)
	}
	// 20 minutes from the booking: one block at the booked 90.00
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "stopped", o.ID)
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×1@9000"}) || o.Totals.Total != 9000 {
		t.Fatalf("late: %v %+v", tableLines(o), o.Totals)
	}
	s.pay(t, o)
	// cheaper now, and the store counts from arrival
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 8000, GraceMin: 5, MinBlocks: 1})
	set, err := testApp.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	set.Settings.TimedLate = "arrival"
	noErr(t, testApp.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
	o = book(now.Add(4*time.Hour), "台球3")
	_, err = testApp.DB.Exec(ctx, `UPDATE timed_sessions SET plan = plan || '{"price": 9000}' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE timed_sessions SET starts_at=$2 WHERE order_id=$1`, o.ID, now.Add(-50*time.Minute))
	noErr(t, err)
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	checked(t, "arrived, counted from now", o.ID)
	// from arrival, not the booking 50 minutes ago; 36 minutes later: a block and 6 minutes, more
	// than the grace → 2 blocks at today's 80.00
	backdate(t, o.ID, now.Add(-36*time.Minute))
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "stopped at today's price", o.ID)
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×2@8000"}) || o.Totals.Total != 16000 {
		t.Fatalf("arrival: %v %+v", tableLines(o), o.Totals)
	}
	s.pay(t, o)
	// a booking cancelled: its stretch never runs
	o = book(now.Add(5*time.Hour), "台球3")
	noErr(t, testApp.CancelService(ctx, o.ID, "store", "", s.staff0()))
	var state string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT state FROM timed_sessions WHERE order_id=$1`, o.ID).Scan(&state))
	if state != app.TimedCancelled {
		t.Fatalf("cancelled booking's stretch %s", state)
	}
	noErr(t, s.timed(t, walk, "stop", ""))
}

// A room charged 2 blocks at least charges them once a visit: the stretch
// after a pause, or on the table moved to, is charged by the time it took.
func TestTimedMinimumOnce(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 2})
	o := s.open(t, "台球1")
	backdate(t, o.ID, now.Add(-20*time.Minute))
	// 20 minutes: one block used, the second is the least
	noErr(t, s.timed(t, o, "pause", ""))
	noErr(t, s.timed(t, o, "resume", ""))
	backdate(t, o.ID, now.Add(-20*time.Minute))
	noErr(t, s.timed(t, o, "switch", "台球2"))
	backdate(t, o.ID, now.Add(-20*time.Minute))
	noErr(t, s.timed(t, o, "stop", ""))
	o = s.order(t, o.ID)
	checked(t, "at least 2 blocks, once", o.ID)
	want := []string{"台费（30 分钟）×2@9000", "台费（30 分钟）×1@9000", "台费（30 分钟）×1@9000"}
	if !eqStrings(tableLines(o), want) || o.Totals.Total != 36000 {
		t.Fatalf("minimum once: %v %+v", tableLines(o), o.Totals)
	}
}
