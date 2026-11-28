package app_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The shift report (docs/SHIFT_DESIGN.md §6, docs/PRICING_CHECK.md sample
// S20): sales by the shift an order was placed in, takings by the shift the
// money came in, and the rule that the shifts add up to the day.

// shiftStory is five pickups of a tax-inclusive store (service 5%,
// packaging 10.00), set at fixed times around the shift day three days ago.
// Each amount is worked out by hand:
//
//	tea     69.00 + 10.00 + 3.45 =  82.45
//	chicken 169.00 + 10.00 + 8.45 = 187.45
//	water   30.00 + 10.00 + 1.50 =  41.50
type shiftStory struct {
	*store
	day, next, before string // the shift day, the day after, the day before
}

func newShiftStory(t *testing.T, shifts []app.WorkShiftEntry) *shiftStory {
	t.Helper()
	s := &shiftStory{store: newStore(t, true)}
	ctx, a := context.Background(), testApp
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	loc, err := time.LoadLocation(b.Timezone)
	noErr(t, err)
	d := time.Now().In(loc).AddDate(0, 0, -3)
	s.day, s.next, s.before = d.Format("2006-01-02"), d.AddDate(0, 0, 1).Format("2006-01-02"), d.AddDate(0, 0, -1).Format("2006-01-02")
	ws, err := a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{On: true, Shifts: shifts}, s.staff)
	noErr(t, err)
	movePlan(t, ws.Current.ID, d.AddDate(0, 0, -10).Format("2006-01-02"))

	owner := ownerOf(t, s.branchID)
	// at sets when an order was placed and paid, in the store's clock
	at := func(o *app.Order, placed, paid string) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE orders o SET created_at = $2::timestamp AT TIME ZONE b.timezone,
			paid_at = CASE WHEN o.paid_at IS NULL THEN NULL ELSE $3::timestamp AT TIME ZONE b.timezone END
			FROM branches b WHERE b.id = o.branch_id AND o.id = $1`, o.ID, placed, paid)
		noErr(t, err)
	}
	pickup := func(item int64, opts ...int64) *app.Order {
		t.Helper()
		_, phone := customer(t)
		o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: item, Qty: 1, OptionIDs: opts}}, false, nil)
		noErr(t, err)
		return o
	}
	// A: tea, placed 09:00 and paid 09:30
	oa := finishPickup(t, pickup(s.tea), s.staff)
	at(oa, s.day+" 09:00", s.day+" 09:30")
	checked(t, "S20 A", oa.ID)
	// B: chicken, placed 16:50 and paid 17:10: sold in one shift, paid in the next
	ob := finishPickup(t, pickup(s.chicken, s.spiceMild), s.staff)
	at(ob, s.day+" 16:50", s.day+" 17:10")
	checked(t, "S20 B", ob.ID)
	// C: water, placed 23:00 and paid 01:00 after midnight
	oc := finishPickup(t, pickup(s.water), s.staff)
	at(oc, s.day+" 23:00", s.next+" 01:00")
	checked(t, "S20 C", oc.ID)
	// D: tea, placed 02:00 after midnight and turned down
	od := pickup(s.tea)
	_, err = a.Reject(ctx, od.ID, 0, "sold out", s.staff)
	noErr(t, err)
	at(od, s.next+" 02:00", s.next+" 02:00")
	checked(t, "S20 D", od.ID)
	// E: tea, placed 07:00 and paid 07:05
	oe := finishPickup(t, pickup(s.tea), s.staff)
	at(oe, s.day+" 07:00", s.day+" 07:05")
	checked(t, "S20 E", oe.ID)
	// 20.00 of A given back in cash at 18:00
	rq, _, err := a.Refund(ctx, oa.ID, app.RefundInput{Lines: refundLines(itemByName(oa, "tea").ID, 1), Reason: "x",
		Method: "cash", Amount: i64(2000)}, owner)
	noErr(t, err)
	tamper(t, `UPDATE order_refunds r SET created_at = $2::timestamp AT TIME ZONE b.timezone FROM branches b
		WHERE b.id = r.branch_id AND r.id = $1`, rq.RefundID, s.day+" 18:00")
	checked(t, "S20 A refunded", oa.ID)
	return s
}

// shiftsAddUp checks the rule of §5.1: the shifts of a day (with the time
// outside them) add up to the day, in sales and in every block of takings.
func shiftsAddUp(t *testing.T, r *app.ShiftDayReport) {
	t.Helper()
	var sales app.ShiftSales
	var sum app.Reconcile
	rows := map[[3]any]int64{}
	types := map[string]int64{}
	for _, c := range r.Shifts {
		sales.Orders += c.Sales.Orders
		sales.Cancelled += c.Sales.Cancelled
		sales.Subtotal += c.Sales.Subtotal
		sales.Discount += c.Sales.Discount
		sales.Total += c.Sales.Total
		for _, x := range c.Sales.Types {
			types[x.Type] += x.Total
		}
		k := c.Takings
		sum.Count += k.Count
		sum.Total += k.Total
		sum.Net += k.Net
		sum.Refunds.Count += k.Refunds.Count
		sum.Refunds.Total += k.Refunds.Total
		sum.Refunds.Cash += k.Refunds.Cash
		sum.Refunds.ToCredit += k.Refunds.ToCredit
		sum.Refunds.ToStored += k.Refunds.ToStored
		sum.Cash.Counter += k.Cash.Counter
		sum.Cash.RiderCollected += k.Cash.RiderCollected
		sum.Cash.RiderReturned += k.Cash.RiderReturned
		sum.Cash.Refunded += k.Cash.Refunded
		sum.Cash.StoredIn += k.Cash.StoredIn
		sum.Cash.StoredOut += k.Cash.StoredOut
		sum.Cash.Expected += k.Cash.Expected
		sum.Discounts.Total += k.Discounts.Total
		sum.Stored.Paid += k.Stored.Paid
		sum.Stored.Bonus += k.Stored.Bonus
		sum.Stored.Revoked += k.Stored.Revoked
		sum.Stored.PaidOut += k.Stored.PaidOut
		for _, row := range k.Rows {
			rows[[3]any{row.PayType, row.ChannelID, row.PlatformID}] += row.Amount
		}
	}
	w, k := r.Total.Sales, r.Total.Takings
	if sales.Orders != w.Orders || sales.Cancelled != w.Cancelled || sales.Subtotal != w.Subtotal || sales.Discount != w.Discount ||
		sales.Total != w.Total {
		t.Fatalf("the shifts' sales %+v do not add up to the day's %+v", sales, w)
	}
	for _, x := range w.Types {
		if types[x.Type] != x.Total {
			t.Fatalf("sales of %s: shifts %d, day %d", x.Type, types[x.Type], x.Total)
		}
	}
	if sum.Count != k.Count || sum.Total != k.Total || sum.Net != k.Net || sum.Refunds != k.Refunds ||
		sum.Discounts.Total != k.Discounts.Total || sum.Stored.Paid != k.Stored.Paid || sum.Stored.Bonus != k.Stored.Bonus ||
		sum.Stored.Revoked != k.Stored.Revoked || sum.Stored.PaidOut != k.Stored.PaidOut {
		t.Fatalf("the shifts' takings do not add up to the day's:\n shifts %+v\n day    %+v", sum, *k)
	}
	if sum.Cash.Counter != k.Cash.Counter || sum.Cash.RiderCollected != k.Cash.RiderCollected || sum.Cash.RiderReturned != k.Cash.RiderReturned ||
		sum.Cash.Refunded != k.Cash.Refunded || sum.Cash.StoredIn != k.Cash.StoredIn || sum.Cash.StoredOut != k.Cash.StoredOut ||
		sum.Cash.Expected != k.Cash.Expected {
		t.Fatalf("the shifts' drawers %+v do not add up to the day's %+v", sum.Cash, k.Cash)
	}
	var total int64
	for _, row := range k.Rows {
		if rows[[3]any{row.PayType, row.ChannelID, row.PlatformID}] != row.Amount {
			t.Fatalf("takings in %s: shifts %d, day %d", row.PayType, rows[[3]any{row.PayType, row.ChannelID, row.PlatformID}], row.Amount)
		}
		total += row.Amount
	}
	if total != k.Total {
		t.Fatalf("the day's rows %d are not its total %d", total, k.Total)
	}
}

// what one column of the report should say
type shiftWant struct {
	name                          string
	orders, cancelled             int
	sales                         int64
	paidOrders                    int
	takings, refunds, net, drawer int64
}

func wantShiftColumn(t *testing.T, c app.ShiftColumn, w shiftWant) {
	t.Helper()
	k := c.Takings
	got := shiftWant{c.Name, c.Sales.Orders, c.Sales.Cancelled, c.Sales.Total, k.Count, k.Total, k.Refunds.Total, k.Net, k.Cash.Expected}
	if got != w {
		t.Fatalf("shift %q:\n got  %+v\n want %+v", w.name, got, w)
	}
}

// Sample S20: three shifts from 08:00, so the shift day is not the calendar day.
func TestPricingSampleS20_ShiftReport(t *testing.T) {
	s := newShiftStory(t, threeShifts)
	ctx, a := context.Background(), testApp
	r, err := a.ShiftDay(ctx, s.branchID, nil, s.day)
	noErr(t, err)
	if !r.Enabled || !r.Whole || len(r.Shifts) != 3 {
		t.Fatalf("the day: %+v", r)
	}
	if r.Total.Start != "08:00" || r.Total.End != "08:00" || r.Total.To.Sub(r.Total.From) != 24*time.Hour {
		t.Fatalf("the day's stretch: %s to %s", r.Total.From, r.Total.To)
	}
	// 早班 08:00–17:00: A and B were placed (82.45 + 187.45 = 269.90); only A was paid
	wantShiftColumn(t, r.Shifts[0], shiftWant{"早班", 2, 0, 26990, 1, 8245, 0, 8245, 8245})
	// 中班 17:00–00:00: C was placed (41.50); B was paid (187.45); 20.00 went back in cash
	wantShiftColumn(t, r.Shifts[1], shiftWant{"中班", 1, 0, 4150, 1, 18745, 2000, 16745, 16745})
	// 晚班 00:00–08:00: D was placed and turned down; C was paid (41.50)
	wantShiftColumn(t, r.Shifts[2], shiftWant{"晚班", 0, 1, 0, 1, 4150, 0, 4150, 4150})
	// the day: sales 269.90 + 41.50 = 311.40; takings 82.45 + 187.45 + 41.50 = 311.40, less 20.00 = 291.40
	wantShiftColumn(t, r.Total, shiftWant{"", 3, 1, 31140, 3, 31140, 2000, 29140, 29140})
	shiftsAddUp(t, r)
	if x := r.Shifts[0].Sales; x.Subtotal != 6900+16900 || x.Discount != 0 || len(x.Types) != 1 || x.Types[0].Orders != 2 {
		t.Fatalf("早班 sales: %+v", x)
	}
	if rows := r.Shifts[1].Takings.Rows; len(rows) != 1 || rows[0].PayType != "cash" || rows[0].Amount != 18745 {
		t.Fatalf("中班 takings by method: %+v", rows)
	}

	// E was placed at 07:00, before the day began: it is the day before's 晚班
	y, err := a.ShiftDay(ctx, s.branchID, nil, s.before)
	noErr(t, err)
	wantShiftColumn(t, y.Shifts[2], shiftWant{"晚班", 1, 0, 8245, 1, 8245, 0, 8245, 8245})
	wantShiftColumn(t, y.Total, shiftWant{"", 1, 0, 8245, 1, 8245, 0, 8245, 8245})
	shiftsAddUp(t, y)

	// The reconciliation page keeps calendar days: on the day A, B and E were
	// paid (82.45 + 187.45 + 82.45 = 352.35), C the day after (41.50). The
	// two calendar days and the two shift days are the same money: 393.85.
	d1, err := a.Reconciliation(ctx, s.branchID, nil, s.day, s.day)
	noErr(t, err)
	d2, err := a.Reconciliation(ctx, s.branchID, nil, s.next, s.next)
	noErr(t, err)
	if d1.Total != 35235 || d2.Total != 4150 || d1.Refunds.Total != 2000 {
		t.Fatalf("calendar days: %d %d, refunds %d", d1.Total, d2.Total, d1.Refunds.Total)
	}
	if got := y.Total.Takings.Total + r.Total.Takings.Total; got != 39385 || got != d1.Total+d2.Total {
		t.Fatalf("shift days %d, calendar days %d", got, d1.Total+d2.Total)
	}

	// the period: the names in the order of the day, each day's shifts
	p, err := a.ShiftRange(ctx, s.branchID, nil, s.before, s.next)
	noErr(t, err)
	if p.DaysOn != 3 || p.Orders != 4 || p.Total != 8245+31140 || len(p.Days) != 3 || len(p.Shifts) != 3 {
		t.Fatalf("period: %+v", p)
	}
	for i, w := range []app.ShiftRangeShift{{Name: "早班", Orders: 2, Total: 26990}, {Name: "中班", Orders: 1, Total: 4150}, {Name: "晚班", Orders: 1, Total: 8245}} {
		if g := p.Shifts[i]; g.Name != w.Name || g.Orders != w.Orders || g.Total != w.Total {
			t.Fatalf("period shift %d: %+v, want %+v", i, g, w)
		}
	}
	if p.Days[1].Day != s.day || p.Days[1].Total != 31140 || p.Days[1].Orders != 3 || p.Days[2].Total != 0 {
		t.Fatalf("period days: %+v", p.Days)
	}

	// a day before the store had shifts has nothing to show
	old, err := a.ShiftDay(ctx, s.branchID, nil, "2020-01-01")
	noErr(t, err)
	if old.Enabled || len(old.Shifts) != 0 || old.FirstDay == "" {
		t.Fatalf("a day without shifts: %+v", old)
	}
	// a brand's view has no drawer, as on the reconciliation page
	var brand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 ORDER BY id LIMIT 1`, s.branchID).Scan(&brand))
	br, err := a.ShiftDay(ctx, s.branchID, []int64{brand}, s.day)
	noErr(t, err)
	if br.Whole || br.Total.Takings.Total != 31140 || br.Total.Takings.Cash != (app.ReconCash{}) || br.Total.Sales.Total != 31140 {
		t.Fatalf("a brand's view: %+v %+v", br.Total.Sales, br.Total.Takings.Cash)
	}
	shiftsAddUp(t, br)
	walletClean(t)
}

// With shifts from 00:00 the shift day is the calendar day, and the day's
// column must be the reconciliation page's figures to the cent: both are
// the same queries.
func TestShiftReportMatchesReconciliation(t *testing.T) {
	s := newShiftStory(t, []app.WorkShiftEntry{{Name: "上午", Start: "00:00", End: "12:00"}, {Name: "下午", Start: "12:00", End: "22:00"}})
	ctx, a := context.Background(), testApp
	for _, day := range []string{s.day, s.next} {
		r, err := a.ShiftDay(ctx, s.branchID, nil, day)
		noErr(t, err)
		rc, err := a.Reconciliation(ctx, s.branchID, nil, day, day)
		noErr(t, err)
		k := r.Total.Takings
		if k.Count != rc.Count || k.Total != rc.Total || k.Net != rc.Net || !reflect.DeepEqual(k.Rows, rc.Rows) || k.Cash != rc.Cash ||
			k.Refunds != rc.Refunds || k.Stored != rc.Stored || k.Discounts != rc.Discounts {
			t.Fatalf("%s: the shift day\n %+v\nis not the calendar day\n %+v", day, *k, *rc)
		}
		// 22:00–00:00 has no shift: a third column, and still nothing is lost
		if len(r.Shifts) != 3 || r.Shifts[2].ID != -1 {
			t.Fatalf("%s: columns %+v", day, r.Shifts)
		}
		shiftsAddUp(t, r)
	}
	r, err := a.ShiftDay(ctx, s.branchID, nil, s.day)
	noErr(t, err)
	// 上午: E and A placed and paid (82.45 × 2). 下午: B placed and paid
	// (187.45), 20.00 back. Outside (22:00–00:00): C placed (41.50), paid the
	// day after.
	wantShiftColumn(t, r.Shifts[0], shiftWant{"上午", 2, 0, 16490, 2, 16490, 0, 16490, 16490})
	wantShiftColumn(t, r.Shifts[1], shiftWant{"下午", 1, 0, 18745, 1, 18745, 2000, 16745, 16745})
	wantShiftColumn(t, r.Shifts[2], shiftWant{"", 1, 0, 4150, 0, 0, 0, 0, 0})
	wantShiftColumn(t, r.Total, shiftWant{"", 4, 0, 39385, 3, 35235, 2000, 33235, 33235})
	walletClean(t)
}
