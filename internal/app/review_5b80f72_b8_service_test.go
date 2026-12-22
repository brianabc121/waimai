package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 审查 5b80f72 第 8 批（服务、计时场地、课程）: each test fails on the code
// before the fix.

// B13-3: goods sold over the counter are goods: a service given there is
// refused, not written as a line nobody does.
func TestReview5b80f72B8AddOnlyGoods(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	_, phone := customer(t)
	o := s.book(t, phone, s.at(1, 11, 0), app.ServiceLineInput{Guest: 1, ItemID: s.cut, StaffID: s.staff["Ken"]})
	noErr(t, a.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	err := a.AddToService(ctx, o.ID, app.ServiceAddInput{Goods: []app.QuoteLineInput{{ItemID: s.scalp, Qty: 1}},
		ExpectedVersion: o.Version}, s.staff0())
	wantCode(t, err, "NOT_GOODS")
	checked(t, "a service refused as goods", o.ID)
}

// B14-18: minutes the store sets to 0 stay 0; ones it never set take the
// defaults.
func TestReview5b80f72B8BookingZeroKept(t *testing.T) {
	s := newSvcShop(t)
	ctx, a := context.Background(), testApp
	set, err := a.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	if set.Settings.LeadMin != 30 || set.Settings.HomeTrip != 30 || set.Settings.ClassLateMin != 240 {
		t.Fatalf("defaults: %+v", set.Settings)
	}
	set.Settings.LeadMin, set.Settings.HomeTrip, set.Settings.ClassWaitMin, set.Settings.ClassLateMin = 0, 0, 0, 0
	noErr(t, a.SaveBookingSetup(ctx, s.branchID, *set, s.staff0()))
	got, err := a.BookingSetupOf(ctx, s.branchID)
	noErr(t, err)
	if g := got.Settings; g.LeadMin != 0 || g.HomeTrip != 0 || g.ClassWaitMin != 0 || g.ClassLateMin != 0 || g.HomeLeadMin != 120 {
		t.Fatalf("saved as 0: %+v", g)
	}
}

// B14-20: one person twice among who can do a service is kept once; one
// level given two prices is refused.
func TestReview5b80f72B8ServiceSpecClean(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	ken := s.staff["Ken"]
	in := app.ItemInput{Name: "洗剪吹", Price: 20000, Service: &app.ServiceSpec{DurDo: 30, StaffNeed: 1, OnlineBookable: true,
		StaffIDs: []int64{ken, ken, s.staff["Mia"]}}}
	id := s.service(t, 0, in)
	menu, err := a.AdminMenu(ctx, s.branchID)
	noErr(t, err)
	for _, c := range menu.Categories {
		for _, it := range c.Items {
			if it.ID == id && (it.Service == nil || len(it.Service.StaffIDs) != 2) {
				t.Fatalf("who can do it: %+v", it.Service)
			}
		}
	}
	in.CategoryID, in.Published = s.cat, true
	in.Service.LevelPrices = []app.LevelPrice{{LevelID: s.levels["首席"], Price: 25000}, {LevelID: s.levels["首席"], Price: 26000}}
	_, err = a.SaveItem(ctx, s.branchID, id, in)
	wantCode(t, err, "VALIDATION")
}

// B14-19: a day's note on the schedule (leave, a half day) is kept and
// shown on the board.
func TestReview5b80f72B8StaffDayNote(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	day := s.day(1).Format("2006-01-02")
	hours := []app.Span{{13 * 60, 20 * 60}}
	err := a.SetStaffDay(ctx, s.branchID, s.staff["Mia"], day, &hours, strings.Repeat("长", 51), s.staff0())
	wantCode(t, err, "VALIDATION")
	noErr(t, a.SetStaffDay(ctx, s.branchID, s.staff["Mia"], day, &hours, "上午请假", s.staff0()))
	board, err := a.ServiceBoardOf(ctx, s.branchID, day, "zh")
	noErr(t, err)
	found := false
	for _, p := range board.Staff {
		if p.ID == s.staff["Mia"] {
			found = true
			if p.Note != "上午请假" {
				t.Fatalf("Mia's note: %q", p.Note)
			}
		}
	}
	if !found {
		t.Fatalf("Mia not on the board: %+v", board.Staff)
	}
	// the day put back to the usual: its note goes with it
	noErr(t, a.SetStaffDay(ctx, s.branchID, s.staff["Mia"], day, nil, "", s.staff0()))
	board, err = a.ServiceBoardOf(ctx, s.branchID, day, "zh")
	noErr(t, err)
	for _, p := range board.Staff {
		if p.ID == s.staff["Mia"] && p.Note != "" {
			t.Fatalf("note kept after the day was cleared: %q", p.Note)
		}
	}
}

// B14-15: a kind of room booked ahead cannot be put away under its
// bookings.
func TestReview5b80f72B8KindInUse(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	vip := s.roomKind(t, "VIP 间", 1, 0, "VIP1")
	spa := s.service(t, 0, app.ItemInput{Name: "头疗", Price: 30000, Service: &app.ServiceSpec{DurDo: 60, StaffNeed: 1,
		OnlineBookable: true, RoomKinds: []int64{vip}}})
	_, phone := customer(t)
	o := s.book(t, phone, s.at(2, 15, 0), app.ServiceLineInput{Guest: 1, ItemID: spa})
	wantCode(t, a.ArchiveResourceKind(ctx, s.branchID, vip, s.staff0()), "KIND_IN_USE")
	noErr(t, a.CancelService(ctx, o.ID, "store", "改天", s.staff0()))
	noErr(t, a.ArchiveResourceKind(ctx, s.branchID, vip, s.staff0()))
	checked(t, "kind put away after the booking went", o.ID)
}

// B14-7, B14-8: an order on two tables has each timed apart: one paused
// stays the order's, the other runs on, and the board shows both.
func TestReview5b80f72B8TwoTables(t *testing.T) {
	s := newVenueShop(t, time.Now().Add(6*time.Hour))
	ctx, a := context.Background(), testApp
	o := s.open(t, "台球1")
	var item int64
	for _, it := range o.Items {
		if it.Svc != nil && it.Svc.ResourceID != nil {
			item = it.ItemID
		}
	}
	noErr(t, a.AddToService(ctx, o.ID, app.ServiceAddInput{Services: []app.ServiceLineInput{{Guest: 1, ItemID: item,
		ResourceID: s.rooms["台球2"]}}, ExpectedVersion: o.Version}, s.staff0()))
	state := func() map[string]string {
		t.Helper()
		board, err := a.VenueBoardOf(ctx, s.branchID)
		noErr(t, err)
		out := map[string]string{}
		for _, k := range board.Kinds {
			for _, x := range k.Tables {
				out[x.Name] = x.State
			}
		}
		return out
	}
	if st := state(); st["台球1"] != "running" || st["台球2"] != "running" {
		t.Fatalf("both timed: %v", st)
	}
	act := func(action, table string) error {
		o := s.order(t, o.ID)
		return a.TimedAction(ctx, o.ID, app.TimedInput{Action: action, TableID: s.rooms[table], ExpectedVersion: o.Version}, s.staff0())
	}
	noErr(t, act("pause", "台球1"))
	if st := state(); st["台球1"] != "paused" || st["台球2"] != "running" {
		t.Fatalf("table 1 paused: %v", st)
	}
	// a paused table is still the order's
	_, err := a.OpenVenueTable(ctx, s.branchID, uniq("open"), app.OpenVenueInput{ResourceID: s.rooms["台球1"], Guests: 2}, s.staff0())
	wantCode(t, err, "TABLE_BUSY")
	noErr(t, act("resume", "台球1"))
	if st := state(); st["台球1"] != "running" || st["台球2"] != "running" {
		t.Fatalf("resumed: %v", st)
	}
	noErr(t, act("stop", ""))
	if st := state(); st["台球1"] != "free" || st["台球2"] != "free" {
		t.Fatalf("stopped: %v", st)
	}
	checked(t, "two tables stopped", o.ID)
}

// B14-7: a table added to an order is timed from the moment it is added,
// beside the order's first table, and at any hour: with the store closing
// in half an hour it is added, where its hour used to be put after the
// first table's and was turned down near closing or midnight (every night
// from 22:00 in Manila). A service of an hour still keeps to the hours.
func TestReview5b80f72B8TableAddedNearClosing(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time=$2, close_time=$3 WHERE id=$1`, s.branchID,
		clock(now.Add(-3*time.Hour), s.loc), clock(now.Add(30*time.Minute), s.loc))
	noErr(t, err)
	lesson := s.service(t, 0, app.ItemInput{Name: "教练课", Price: 20000, Service: &app.ServiceSpec{DurDo: 60}})
	o := s.open(t, "台球1")
	var item int64
	for _, it := range o.Items {
		if it.Svc != nil && it.Svc.ResourceID != nil {
			item = it.ItemID
		}
	}
	from := time.Now()
	noErr(t, a.AddToService(ctx, o.ID, app.ServiceAddInput{Services: []app.ServiceLineInput{{Guest: 1, ItemID: item,
		ResourceID: s.rooms["台球2"]}}, ExpectedVersion: s.order(t, o.ID).Version}, s.staff0()))
	to := time.Now()
	o = s.order(t, o.ID)
	checked(t, "table added near closing", o.ID)
	var line *app.ServiceLine
	for _, it := range o.Items {
		if it.Svc != nil && it.Svc.ResourceID != nil && *it.Svc.ResourceID == s.rooms["台球2"] && it.Svc.TimedID == nil {
			line = it.Svc
		}
	}
	if line == nil || line.StartsAt == nil || line.StartsAt.Before(from.Truncate(time.Second)) || line.StartsAt.After(to) {
		t.Fatalf("台球2 not from when it was added (%s–%s): %+v", from.Format(time.TimeOnly), to.Format(time.TimeOnly), line)
	}
	// timed from that moment, not the minute's start nor an hour on: the
	// money as it was
	var started time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT starts_at FROM timed_sessions WHERE order_id=$1 AND resource_id=$2 AND state='running'`,
		o.ID, s.rooms["台球2"]).Scan(&started))
	if started.Before(from.Truncate(time.Second)) || started.After(to) {
		t.Fatalf("台球2 timed from %s, added %s–%s", started.Format(time.TimeOnly), from.Format(time.TimeOnly), to.Format(time.TimeOnly))
	}
	// an hour's lesson does not fit before closing
	err = a.AddToService(ctx, o.ID, app.ServiceAddInput{Services: []app.ServiceLineInput{{Guest: 1, ItemID: lesson}},
		ExpectedVersion: s.order(t, o.ID).Version}, s.staff0())
	wantCode(t, err, "SLOT_TAKEN")
	noErr(t, s.timed(t, o, "stop", ""))
	checked(t, "both tables stopped", o.ID)
}

// S70 (a), by hand (rule G6, PRICING_CHECK.md; review 5b80f72 B14-7,
// B14-8): one order on two tables, all at the plain price (the peak is 6
// hours on): 30-minute blocks at 90.00, 5 minutes' grace, at least 1.
//
//	台球1 opened 70 minutes ago: 30 + 30 + 10, the 10 past the grace: 3 blocks = 270.00
//	台球2 added, timed for 40 minutes: 30 + 10: 2 blocks = 180.00
//	如果现在结账, on either table: 270.00 + 180.00 = 450.00
//
// 台球1 paused writes its 3 blocks while 台球2 runs on; the bill stops
// 台球2 and writes its 2: 450.00, the 12% tax in it 450.00 × 12 / 112 =
// 48.2142… = 48.21, by line 270.00 → 28.928… and 180.00 → 19.285…: 28.92
// and 19.28 is 48.20, the last cent to the larger remainder: 28.93, 19.28.
func TestPricingSampleS70_TwoTables(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	ctx, a := context.Background(), testApp
	o := s.open(t, "台球1")
	var item int64
	for _, it := range o.Items {
		if it.Svc != nil && it.Svc.ResourceID != nil {
			item = it.ItemID
		}
	}
	noErr(t, a.AddToService(ctx, o.ID, app.ServiceAddInput{Services: []app.ServiceLineInput{{Guest: 1, ItemID: item,
		ResourceID: s.rooms["台球2"]}}, ExpectedVersion: s.order(t, o.ID).Version}, s.staff0()))
	checked(t, "S70 two tables", o.ID)
	for table, ago := range map[string]time.Duration{"台球1": 70 * time.Minute, "台球2": 40 * time.Minute} {
		_, err := a.DB.Exec(ctx, `UPDATE timed_sessions SET starts_at=$3 WHERE order_id=$1 AND resource_id=$2 AND state='running'`,
			o.ID, s.rooms[table], now.Add(-ago))
		noErr(t, err)
	}
	board := func(want map[string]string, minutes map[string]int, blocks map[string]int) {
		t.Helper()
		b, err := a.VenueBoardOf(ctx, s.branchID)
		noErr(t, err)
		for _, k := range b.Kinds {
			for _, x := range k.Tables {
				st, ok := want[x.Name]
				if !ok {
					continue
				}
				if x.State != st || x.Order == nil || x.Order.Totals.Total != 45000 {
					t.Fatalf("S70 %s: %s, %+v", x.Name, x.State, x.Order)
				}
				if m, ok := minutes[x.Name]; ok && (x.Order.Minutes != m || len(x.Order.Blocks) != blocks[x.Name]) {
					t.Fatalf("S70 %s: %d minutes, %d blocks", x.Name, x.Order.Minutes, len(x.Order.Blocks))
				}
			}
		}
	}
	board(map[string]string{"台球1": "running", "台球2": "running"}, map[string]int{"台球1": 70, "台球2": 40}, map[string]int{"台球1": 3, "台球2": 2})
	act := func(action, table string) {
		t.Helper()
		o := s.order(t, o.ID)
		noErr(t, a.TimedAction(ctx, o.ID, app.TimedInput{Action: action, TableID: s.rooms[table], ExpectedVersion: o.Version}, s.staff0()))
	}
	act("pause", "台球1")
	o = s.order(t, o.ID)
	checked(t, "S70 台球1 paused", o.ID)
	if want := []string{"台费（平时 30 分钟）×3@9000"}; !eqStrings(tableLines(o), want) {
		t.Fatalf("S70 台球1 paused: %v", tableLines(o))
	}
	board(map[string]string{"台球1": "paused", "台球2": "running"}, map[string]int{"台球2": 40}, map[string]int{"台球2": 2})
	act("stop", "")
	o = s.order(t, o.ID)
	checked(t, "S70 stopped", o.ID)
	if want := []string{"台费（平时 30 分钟）×3@9000", "台费（平时 30 分钟）×2@9000"}; !eqStrings(tableLines(o), want) {
		t.Fatalf("S70 stopped: %v", tableLines(o))
	}
	var shares []int64
	for _, it := range o.Items {
		if it.Svc != nil && it.Svc.TimedID != nil {
			shares = append(shares, it.TaxShare)
		}
	}
	if o.Totals.Subtotal != 45000 || o.Totals.Total != 45000 || o.Totals.TaxAmount != 4821 || fmt.Sprint(shares) != "[2893 1928]" {
		t.Fatalf("S70 totals %+v, tax by line %v", o.Totals, shares)
	}
	o = s.pay(t, o)
	checked(t, "S70 paid", o.ID)
}
