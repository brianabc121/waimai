package app_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// seqOf is an order's number of the day, 0 for none.
func seqOf(t *testing.T, id int64) int {
	t.Helper()
	o, err := testApp.GetOrder(context.Background(), id)
	noErr(t, err)
	if o.DaySeq == nil {
		if o.SeqDay != "" {
			t.Fatalf("order %d: a day without a number %q", id, o.SeqDay)
		}
		return 0
	}
	return *o.DaySeq
}

func wantSeq(t *testing.T, what string, id int64, want int) {
	t.Helper()
	if got := seqOf(t, id); got != want {
		t.Fatalf("%s: number of the day %d, want %d", what, got, want)
	}
}

// One number for the whole store (docs/ORDER_SEQ_DESIGN.md §3.1, §3.2, §3.5):
// every brand and type counts on it, taken when the store takes the order
// on; refused, expired and released orders take none, a cancelled one keeps
// its number, and another store counts on its own.
func TestOrderSeqOneCountForTheStore(t *testing.T) {
	ctx, a := context.Background(), testApp
	b := newBrandStore(t)
	other := newStore(t, true)

	// a customer's mall order: none until it is accepted
	mall := b.place(t, "pickup", []app.QuoteLineInput{{ItemID: b.pork, Qty: 1}})
	if mall.DaySeq != nil {
		t.Fatalf("a pending order has number %d", *mall.DaySeq)
	}
	mall, err := a.Accept(ctx, mall.ID, mall.Version, b.staff)
	noErr(t, err)
	if mall.DaySeq == nil || *mall.DaySeq != 1 || !mall.SeqToday || mall.SeqDay == "" {
		t.Fatalf("mall order accepted: %v %q %v", mall.DaySeq, mall.SeqDay, mall.SeqToday)
	}
	checked(t, "mall #1", mall.ID)

	// a staff order of the other brand: accepted as it is placed
	hd := b.staffOrder(t, b.hcd, 801)
	wantSeq(t, "好吃党 staff order", hd.Order.ID, 2)

	// a platform order, typed in at the counter
	var grab int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE prefix='Grab'`).Scan(&grab))
	commission, markup := 3000, 0
	_, err = a.SaveBranchPlatforms(ctx, b.branchID, b.main, []app.BranchPlatformInput{{PlatformID: grab, Enabled: true,
		ShopRef: uniq("shop-"), OwnCommission: &commission, OwnMarkup: &markup, RoundStep: 100}})
	noErr(t, err)
	gf, err := a.PlacePlatformOrder(ctx, b.branchID, b.staff, uniq("k"), app.PlatformOrderInput{PlatformID: grab,
		PlatformNo: uniq("GF-"), CustomerName: "Ann", Items: []app.StaffLine{{ItemID: b.pork, Qty: 1}}})
	noErr(t, err)
	wantSeq(t, "Grab order", gf.ID, 3)

	// a table: none when opened, its number with the first round, kept after
	tbl, _ := b.table(t, uniq("A"))
	bill, err := a.OpenTable(ctx, tbl, 2, nil, b.staff)
	noErr(t, err)
	wantSeq(t, "table opened", bill.Order.ID, 0)
	_, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: b.pork, Qty: 1}), b.staff)
	noErr(t, err)
	wantSeq(t, "table's first round", bill.Order.ID, 4)
	_, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: b.rice, Qty: 1}), b.staff)
	noErr(t, err)
	wantSeq(t, "table's second round", bill.Order.ID, 4)
	checked(t, "table #4", bill.Order.ID)

	// a table released without a round takes none
	tbl2, _ := b.table(t, uniq("B"))
	bill2, err := a.OpenTable(ctx, tbl2, 2, nil, b.staff)
	noErr(t, err)
	_, err = a.ReleaseTable(ctx, bill2.SessionID, b.staff)
	noErr(t, err)
	wantSeq(t, "table released", bill2.Order.ID, 0)

	// refused and expired orders take none
	no := b.place(t, "delivery", []app.QuoteLineInput{{ItemID: b.pork, Qty: 1}})
	_, err = a.Reject(ctx, no.ID, no.Version, "busy", b.staff)
	noErr(t, err)
	wantSeq(t, "refused", no.ID, 0)
	late := b.place(t, "pickup", []app.QuoteLineInput{{ItemID: b.rice, Qty: 1}})
	_, err = a.DB.Exec(ctx, `UPDATE orders SET accept_deadline = now() - interval '1 minute' WHERE id=$1`, late.ID)
	noErr(t, err)
	_, err = a.ExpirePendingOrders(ctx)
	noErr(t, err)
	wantSeq(t, "expired", late.ID, 0)

	// accepted and cancelled: its number stays its own, the next goes on
	c := b.place(t, "pickup", []app.QuoteLineInput{{ItemID: b.rice, Qty: 1}})
	c, err = a.Accept(ctx, c.ID, c.Version, b.staff)
	noErr(t, err)
	wantSeq(t, "accepted", c.ID, 5)
	_, err = a.StaffCancel(ctx, c.ID, c.Version, "out of rice", b.staff)
	noErr(t, err)
	wantSeq(t, "cancelled", c.ID, 5)
	d := b.staffOrder(t, b.main, 802)
	wantSeq(t, "after the cancelled one", d.Order.ID, 6)

	// the other store counts from 1
	x := other.place(t, "pickup", other.cart())
	x, err = a.Accept(ctx, x.ID, x.Version, other.staff)
	noErr(t, err)
	wantSeq(t, "the other store", x.ID, 1)

	// the database has no second #1 for the store and day
	_, err = a.DB.Exec(ctx, `UPDATE orders SET day_seq=1 WHERE id=$1`, hd.Order.ID)
	if err == nil {
		t.Fatal("two orders of a store with #1 on one day")
	}
	// the pickup screen and the open API carry the number
	board, err := a.TeaBoard(ctx, b.branchID, false)
	noErr(t, err)
	codes := []string{}
	for _, l := range [][]app.PickupNumber{board.Wait, board.Cook, board.Ready} {
		for _, n := range l {
			codes = append(codes, n.Code)
			if n.OrderID == gf.ID && n.Platform != gf.PublicNo {
				t.Fatalf("the Grab order on the screen: %+v", n)
			}
		}
	}
	if !slices.Contains(codes, "1") || !slices.Contains(codes, "3") {
		t.Fatalf("pickup screen numbers %v", codes)
	}
}

// Fifty orders accepted at once take #1 to #50, none twice and none missing.
func TestOrderSeqConcurrentAccepts(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newStore(t, true)
	const n = 50
	orders := make([]*app.Order, n)
	for i := range orders {
		orders[i] = s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	}
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for _, o := range orders {
		wg.Add(1)
		go func(o *app.Order) {
			defer wg.Done()
			_, err := a.Accept(ctx, o.ID, o.Version, s.staff)
			errs <- err
		}(o)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		noErr(t, err)
	}
	got := []int{}
	for _, o := range orders {
		got = append(got, seqOf(t, o.ID))
	}
	slices.Sort(got)
	for i, v := range got {
		if v != i+1 {
			t.Fatalf("numbers %v", got)
		}
	}
}

// A pre-order takes the number of the day it starts being made on, when it
// is accepted: tomorrow's two pre-orders are tomorrow's #1 and #2, and
// today's orders count on today's. Moved to today it takes today's next
// number (docs/ORDER_SEQ_DESIGN.md §3.3).
func TestOrderSeqPreOrders(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newStore(t, true)
	setFeature(t, s.branchID, "scheduled", true)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET prep_minutes=30 WHERE id=$1`, s.branchID)
	noErr(t, err)
	br, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, err := time.LoadLocation(br.Timezone)
	noErr(t, err)
	y, m, d := time.Now().In(loc).AddDate(0, 0, 1).Date()
	at := time.Date(y, m, d, 14, 0, 0, 0, loc)
	tomorrow := at.Format("2006-01-02")
	var today string
	noErr(t, a.DB.QueryRow(ctx, `SELECT to_char(branch_biz_day($1, now()), 'YYYY-MM-DD')`, s.branchID).Scan(&today))

	_, phone := customer(t)
	accept := func(o *app.Order) *app.Order {
		t.Helper()
		o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
		noErr(t, err)
		return o
	}
	p1 := accept(s.placeFor(t, phone, "pickup", &at))
	p2 := accept(s.placeFor(t, phone, "delivery", &at))
	now1 := accept(s.place(t, "pickup", s.cart()))
	if p1.SeqDay != tomorrow || *p1.DaySeq != 1 || p1.SeqToday || p2.SeqDay != tomorrow || *p2.DaySeq != 2 {
		t.Fatalf("tomorrow's: %s #%d %v, %s #%d", p1.SeqDay, *p1.DaySeq, p1.SeqToday, p2.SeqDay, *p2.DaySeq)
	}
	if now1.SeqDay != today || *now1.DaySeq != 1 || !now1.SeqToday {
		t.Fatalf("today's: %s #%d %v", now1.SeqDay, *now1.DaySeq, now1.SeqToday)
	}
	checked(t, "pre-order", p1.ID)

	// another time the same day keeps the number
	later := at.Add(time.Hour).Format(time.RFC3339)
	p2, err = a.EditOrderDetails(ctx, p2.ID, "", app.OrderDetailsInput{ScheduledFor: &later, Reason: "call"}, s.staff)
	noErr(t, err)
	if p2.SeqDay != tomorrow || *p2.DaySeq != 2 {
		t.Fatalf("moved within tomorrow: %s #%d", p2.SeqDay, *p2.DaySeq)
	}
	// made now after all: today's next number, tomorrow's #1 stays unused
	asap := ""
	p1, err = a.EditOrderDetails(ctx, p1.ID, "", app.OrderDetailsInput{ScheduledFor: &asap, Reason: "call"}, s.staff)
	noErr(t, err)
	if p1.SeqDay != today || *p1.DaySeq != 2 || !p1.SeqToday {
		t.Fatalf("moved to now: %s #%d %v", p1.SeqDay, *p1.DaySeq, p1.SeqToday)
	}
	p3 := accept(s.placeFor(t, phone, "pickup", &at))
	if p3.SeqDay != tomorrow || *p3.DaySeq != 3 {
		t.Fatalf("tomorrow's third: %s #%d", p3.SeqDay, *p3.DaySeq)
	}
}

// A new reset time waits for the next business day (§4.3), and the
// database's business day is the store's (branch_biz_day = businessDay).
func TestOrderSeqResetTime(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newStore(t, true)
	code := fmt.Sprintf("Q%07d", time.Now().UnixNano()%1e7)
	b, err := a.SaveOrderNumbering(ctx, s.branchID, app.OrderNumbering{StoreCode: code, DayResetTime: "06:00"})
	noErr(t, err)
	if b.DayResetTime != "04:00" || b.DayResetNext != "06:00" {
		t.Fatalf("saved %q next %q from %q", b.DayResetTime, b.DayResetNext, b.DayResetFrom)
	}
	from, err := time.Parse("2006-01-02", b.DayResetFrom)
	noErr(t, err)
	if want := b.BizDayOf(time.Now()); from.AddDate(0, 0, -1).Format("2006-01-02") != want {
		t.Fatalf("from %s, today %s", b.DayResetFrom, want)
	}
	// asked again for today's time: nothing waits
	b, err = a.SaveOrderNumbering(ctx, s.branchID, app.OrderNumbering{StoreCode: code, DayResetTime: "04:00"})
	noErr(t, err)
	if b.DayResetTime != "04:00" || b.DayResetNext != "" || b.DayResetFrom != "" {
		t.Fatalf("back to 04:00: %q %q %q", b.DayResetTime, b.DayResetNext, b.DayResetFrom)
	}

	// SQL and Go agree around the reset times, before and after a change
	loc, err := time.LoadLocation(b.Timezone)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET day_reset_time='04:00', day_reset_next='05:00', day_reset_from='2026-12-18'
		WHERE id=$1`, s.branchID)
	noErr(t, err)
	b.DayResetTime, b.DayResetNext, b.DayResetFrom = "04:00", "05:00", "2026-12-18"
	for _, at := range []string{"2026-12-17 03:59", "2026-12-17 04:00", "2026-12-18 00:30", "2026-12-18 04:30", "2026-12-18 05:00",
		"2026-12-19 04:59", "2026-12-19 05:00", "2026-12-16 23:00"} {
		tm, err := time.ParseInLocation("2006-01-02 15:04", at, loc)
		noErr(t, err)
		var day string
		noErr(t, a.DB.QueryRow(ctx, `SELECT to_char(branch_biz_day($1, $2), 'YYYY-MM-DD')`, s.branchID, tm).Scan(&day))
		if want := b.BizDayOf(tm); day != want {
			t.Fatalf("%s: SQL %s, Go %s", at, day, want)
		}
	}
}

// Bookings and parcels take no number of the day (§3.1).
func TestOrderSeqNotForServices(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newHairShop(t)
	_, phone := customer(t)
	o := s.book(t, phone, s.at(2, 15, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	if o.Kind != app.KindService || o.DaySeq != nil {
		t.Fatalf("booking %s number %v", o.Kind, o.DaySeq)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE orders SET day_seq=1, seq_day=current_date WHERE id=$1`, o.ID); err == nil {
		t.Fatal("a booking took a number of the day")
	}
}
