package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// Fixes of review 4985cb9, batch 3: the number of the day and the pickup
// screen (docs/reviews/R10-4985cb9.md).

// zoneAt is a fixed time zone whose clock reads hour now.
func zoneAt(hour int) string {
	k := hour - time.Now().UTC().Hour()
	if k < -12 {
		k += 24
	} else if k > 14 {
		k -= 24
	}
	switch {
	case k > 0:
		return fmt.Sprintf("Etc/GMT-%d", k)
	case k < 0:
		return fmt.Sprintf("Etc/GMT+%d", -k)
	}
	return "Etc/GMT"
}

func sqlBizDay(t *testing.T, branchID int64, at time.Time) string {
	t.Helper()
	var day string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT to_char(branch_biz_day($1, $2), 'YYYY-MM-DD')`, branchID, at).Scan(&day))
	return day
}

// D2-1: a reset moved earlier (04:00 to 01:00) and saved at 02:00, after
// the new time and before the old, waits for the next business day
// (docs/ORDER_SEQ_DESIGN.md §4.3): today's numbers run on until 04:00, the
// next business day runs from 04:00 to 01:00 the day after, and from then
// on the day turns at 01:00.
func TestReview4985ResetMovedEarlierWaits(t *testing.T) {
	ctx, a := context.Background(), need(t)
	s := newStore(t, true)
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone=$2, open_time='00:00', close_time='00:00',
		day_reset_time='04:00', day_reset_next=NULL, day_reset_from=NULL WHERE id=$1`, s.branchID, zoneAt(2))
	noErr(t, err)
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, err := time.LoadLocation(b.Timezone)
	noErr(t, err)
	now := time.Now().In(loc)
	if now.Hour() < 1 || now.Hour() >= 4 {
		t.Fatalf("the store's clock reads %s", now.Format("15:04"))
	}
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	today := midnight.AddDate(0, 0, -1).Format("2006-01-02") // before 04:00: still yesterday's business day
	if b.BizDayOf(now) != today || sqlBizDay(t, s.branchID, now) != today {
		t.Fatalf("business day %s / %s, want %s", b.BizDayOf(now), sqlBizDay(t, s.branchID, now), today)
	}
	accept := func(what string) *app.Order {
		o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}})
		o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
		noErr(t, err)
		checked(t, what, o.ID)
		return o
	}
	first := accept("before the change")
	if first.SeqDay != today {
		t.Fatalf("first order on %q, want %s", first.SeqDay, today)
	}
	n := seqOf(t, first.ID)

	code := fmt.Sprintf("R%07d", time.Now().UnixNano()%1e7)
	b, err = a.SaveOrderNumbering(ctx, s.branchID, app.OrderNumbering{StoreCode: code, DayResetTime: "01:00"})
	noErr(t, err)
	from := midnight.AddDate(0, 0, 1).Format("2006-01-02") // not today's date: its 01:00 has gone by
	if b.DayResetTime != "04:00" || b.DayResetNext != "01:00" || b.DayResetFrom != from {
		t.Fatalf("saved %q next %q from %q, want 04:00 / 01:00 / %s", b.DayResetTime, b.DayResetNext, b.DayResetFrom, from)
	}
	if b.BizDayOf(now) != today || sqlBizDay(t, s.branchID, time.Now()) != today {
		t.Fatalf("after saving: business day %s / %s, want %s", b.BizDayOf(now), sqlBizDay(t, s.branchID, time.Now()), today)
	}
	second := accept("after the change")
	if second.SeqDay != today || seqOf(t, second.ID) != n+1 {
		t.Fatalf("second order on %q #%d, want %s #%d", second.SeqDay, seqOf(t, second.ID), today, n+1)
	}

	// the days after, in Go and SQL alike
	tomorrow := midnight.Format("2006-01-02")
	for _, c := range []struct{ at, want string }{
		{"03:59", today}, {"04:00", tomorrow}, // today ends at the old time
		{"+1 00:59", tomorrow}, {"+1 01:00", from}, // the next one at the new
		{"+2 00:59", from}, {"+2 01:00", midnight.AddDate(0, 0, 2).Format("2006-01-02")},
	} {
		at := midnight
		hhmm := c.at
		if len(hhmm) > 5 {
			var d int
			fmt.Sscanf(hhmm, "+%d %s", &d, &hhmm)
			at = at.AddDate(0, 0, d)
		}
		var h, m int
		fmt.Sscanf(hhmm, "%d:%d", &h, &m)
		at = at.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
		if got, sql := b.BizDayOf(at), sqlBizDay(t, s.branchID, at); got != c.want || sql != c.want {
			t.Fatalf("%s: business day %s / SQL %s, want %s", c.at, got, sql, c.want)
		}
	}
}

// D2-2: a new store copying an old store's settings keeps to its reset
// time: the one it uses (set for later and since begun), and one still
// waiting for its day.
func TestReview4985CopiedResetTime(t *testing.T) {
	ctx, a := context.Background(), need(t)
	c := newChain(t)
	boss := c.scope(t, c.boss)
	open := func(name string) *app.Branch {
		out, err := a.HQOpenStore(ctx, boss, app.HQOpenInput{Name: name, Modes: []string{"pickup"}, Place: manila(),
			From: c.branchID, Copy: app.HQCopy{Settings: true}})
		noErr(t, err)
		b, err := a.BranchByID(ctx, out.BranchID)
		noErr(t, err)
		return b
	}

	// 04:00 changed to 06:00 a week ago, the settings not saved since
	_, err := a.DB.Exec(ctx, `UPDATE branches SET day_reset_time='04:00', day_reset_next='06:00',
		day_reset_from=current_date - 7 WHERE id=$1`, c.branchID)
	noErr(t, err)
	src, err := a.BranchByID(ctx, c.branchID)
	noErr(t, err)
	if src.DayResetTime != "06:00" {
		t.Fatalf("the old store resets at %s", src.DayResetTime)
	}
	nb := open(uniq("BGC"))
	if nb.DayResetTime != "06:00" || nb.DayResetNext != "" {
		t.Fatalf("the new store resets at %s (next %q), want 06:00", nb.DayResetTime, nb.DayResetNext)
	}
	at := time.Now()
	if src.BizDayOf(at) != nb.BizDayOf(at) || sqlBizDay(t, nb.ID, at) != sqlBizDay(t, c.branchID, at) {
		t.Fatalf("business days apart: %s / %s", src.BizDayOf(at), nb.BizDayOf(at))
	}

	// 04:00 to 06:00 from three days on: the new store waits as well
	_, err = a.DB.Exec(ctx, `UPDATE branches SET day_reset_time='04:00', day_reset_next='06:00',
		day_reset_from=current_date + 3 WHERE id=$1`, c.branchID)
	noErr(t, err)
	src, err = a.BranchByID(ctx, c.branchID)
	noErr(t, err)
	nb = open(uniq("Ortigas"))
	if nb.DayResetTime != "04:00" || nb.DayResetNext != "06:00" || nb.DayResetFrom != src.DayResetFrom {
		t.Fatalf("the new store: %s next %q from %q, want 04:00 / 06:00 / %s", nb.DayResetTime, nb.DayResetNext,
			nb.DayResetFrom, src.DayResetFrom)
	}
}

// D2-3: a parcel picked up at the store takes no number of the day and
// stays off the pickup screen; the goods order beside it is on with its
// number.
func TestReview4985ParcelOffPickupScreen(t *testing.T) {
	ctx, a := context.Background(), need(t)
	s := newParcelShop(t)
	c := s.join(t, "Ann")
	p := s.stored(t, c, 2000, 50000, 0)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	parcel := s.shipment(t, placed.AccessToken)
	parcel, err = a.PackShipment(ctx, s.branchID, parcel.ID, app.PackInput{Boxes: []pricing.Box{{WeightG: 2000, L: 30, W: 20, H: 10}}}, s.staff)
	noErr(t, err)
	checked(t, "packed", parcel.ID)
	if parcel.Kind != "parcel" || parcel.ServiceType != "pickup" || parcel.DaySeq != nil || len(parcel.Items) == 0 {
		t.Fatalf("the parcel order: %s %s %v %d lines", parcel.Kind, parcel.ServiceType, parcel.DaySeq, len(parcel.Items))
	}
	goods := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}})
	goods, err = a.Accept(ctx, goods.ID, goods.Version, s.staff)
	noErr(t, err)
	checked(t, "goods accepted", goods.ID)

	for _, items := range []bool{false, true} {
		board, err := a.TeaBoard(ctx, s.branchID, items)
		noErr(t, err)
		var seen bool
		for _, l := range [][]app.PickupNumber{board.Wait, board.Cook, board.Ready} {
			for _, n := range l {
				if n.OrderID == parcel.ID {
					t.Fatalf("the parcel order on the pickup screen: %+v", n)
				}
				if n.Code == "" {
					t.Fatalf("a blank number on the pickup screen: %+v", n)
				}
				if n.OrderID == goods.ID {
					seen = n.Code == fmt.Sprint(*goods.DaySeq)
				}
			}
		}
		if !seen {
			t.Fatalf("the goods order #%d not on the screen: %+v", *goods.DaySeq, board)
		}
	}
}
